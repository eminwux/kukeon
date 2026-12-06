// Copyright 2025 Emiliano Spinella (eminwux)
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//
// SPDX-License-Identifier: Apache-2.0

package runner

// Regression tests for issue #1724: space network names must be unique across
// realms, and every lookup or cleanup that matches a network name, a CNI cache
// file or a scope's containers must match exactly, never by prefix or
// substring.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	containerd "github.com/containerd/containerd/v2/client"
	"github.com/eminwux/kukeon/internal/cni"
	"github.com/eminwux/kukeon/internal/ctr/ctrtest"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
	"github.com/eminwux/kukeon/internal/util/naming"
)

// mustNetworkName is naming.BuildSpaceNetworkName for valid test input.
func mustNetworkName(t *testing.T, realmName, spaceName string) string {
	t.Helper()
	name, err := naming.BuildSpaceNetworkName(realmName, spaceName)
	if err != nil {
		t.Fatalf("BuildSpaceNetworkName(%q, %q): %v", realmName, spaceName, err)
	}
	return name
}

// redirectCNINetworksDir points the host-local IPAM lease root at a temp dir.
func redirectCNINetworksDir(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	prev := cni.CNINetworksDir
	cni.CNINetworksDir = root                       //nolint:reassign // test seam; production never reassigns it
	t.Cleanup(func() { cni.CNINetworksDir = prev }) //nolint:reassign // restore the test seam
	return root
}

// seedLeaseFolder writes a lease folder with one lease file for containerID.
func seedLeaseFolder(t *testing.T, root, networkName, containerID string) string {
	t.Helper()
	dir := filepath.Join(root, networkName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir lease folder: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "10.88.0.2"), []byte(containerID+"\neth0"), 0o644); err != nil {
		t.Fatalf("write lease: %v", err)
	}
	return dir
}

// seedCacheFile writes a libcni cache file the way libcni names and fills it
// ("<network>-<container id>-<ifname>", JSON carrying networkName).
func seedCacheFile(t *testing.T, cacheDir, networkName, containerID string) string {
	t.Helper()
	resultsDir := filepath.Join(cacheDir, "results")
	if err := os.MkdirAll(resultsDir, 0o755); err != nil {
		t.Fatalf("mkdir cache results: %v", err)
	}
	data, err := json.Marshal(map[string]string{
		"kind":        "cniCacheV1",
		"containerId": containerID,
		"ifName":      "eth0",
		"networkName": networkName,
	})
	if err != nil {
		t.Fatalf("marshal cache file: %v", err)
	}
	path := filepath.Join(resultsDir, networkName+"-"+containerID+"-eth0")
	if err = os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write cache file: %v", err)
	}
	return path
}

func assertPathKept(t *testing.T, path, why string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Errorf("%s must survive (%s): %v", path, why, err)
	}
}

func assertPathRemoved(t *testing.T, path, why string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("%s must be removed (%s); stat err=%v", path, why, err)
	}
}

func TestSpaceNetworkNames_DistinctAcrossRealms(t *testing.T) {
	r, bridge := newTeardownRetryTestExec(t)
	bridge.fail = false

	spaces := [][2]string{{"team-a", "web"}, {"team", "a-web"}}
	type created struct{ name, bridge string }
	var got []created
	for _, rs := range spaces {
		seedDeleteCellRealm(t, r, rs[0])
		space := intmodel.Space{
			Metadata: intmodel.SpaceMetadata{Name: rs[1]},
			Spec:     intmodel.SpaceSpec{RealmName: rs[0]},
		}
		if _, err := r.CreateSpace(space); err != nil {
			t.Fatalf("CreateSpace(%v): %v", rs, err)
		}
		confPath, err := fs.SpaceNetworkConfigPath(r.opts.RunPath, rs[0], rs[1])
		if err != nil {
			t.Fatalf("SpaceNetworkConfigPath: %v", err)
		}
		data, err := os.ReadFile(confPath)
		if err != nil {
			t.Fatalf("read conflist for %v: %v", rs, err)
		}
		var conf struct {
			Name    string `json:"name"`
			Plugins []struct {
				Bridge string `json:"bridge"`
			} `json:"plugins"`
		}
		if err = json.Unmarshal(data, &conf); err != nil {
			t.Fatalf("decode conflist: %v", err)
		}
		if want := mustNetworkName(t, rs[0], rs[1]); conf.Name != want {
			t.Errorf("conflist name for %v = %q, want %q", rs, conf.Name, want)
		}
		if len(conf.Plugins) == 0 {
			t.Fatalf("conflist for %v has no plugins", rs)
		}
		got = append(got, created{name: conf.Name, bridge: conf.Plugins[0].Bridge})
	}
	if got[0].name == got[1].name {
		t.Errorf("both spaces got network %q", got[0].name)
	}
	if got[0].bridge == got[1].bridge {
		t.Errorf("both spaces got bridge %q", got[0].bridge)
	}
}

// TestRealmTeardown_SweepsOnlyOwnNetworks covers DeleteRealm("team") and
// PurgeRealm("kuke"): each sweeps its own leftover lease folders and cache
// files and leaves those of realms "team-a" and "kuke-system", whose names
// start with "<realm>-".
func TestRealmTeardown_SweepsOnlyOwnNetworks(t *testing.T) {
	tests := []struct {
		name    string
		realm   string
		sibling [2]string
		call    func(*Exec, intmodel.Realm) error
	}{
		{
			name:    "delete",
			realm:   "team",
			sibling: [2]string{"team-a", "web"},
			call:    (*Exec).DeleteRealm,
		},
		{
			name:    "purge",
			realm:   "kuke",
			sibling: [2]string{"kuke-system", "kukeon"},
			call: func(r *Exec, realm intmodel.Realm) error {
				_, err := r.PurgeRealm(realm)
				return err
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, bridge := newTeardownRetryTestExec(t)
			bridge.fail = false
			leases := redirectCNINetworksDir(t)
			seedDeleteCellRealm(t, r, tt.realm)

			ownNet := mustNetworkName(t, tt.realm, "b")
			siblingNet := mustNetworkName(t, tt.sibling[0], tt.sibling[1])
			ownLeases := seedLeaseFolder(t, leases, ownNet, "b_s_c_root")
			siblingLeases := seedLeaseFolder(t, leases, siblingNet, "x_s_c_root")
			ownCache := seedCacheFile(t, r.cniConf.CniCacheDir, ownNet, "b_s_c_root")
			siblingCache := seedCacheFile(t, r.cniConf.CniCacheDir, siblingNet, "x_s_c_root")

			if err := tt.call(r, intmodel.Realm{Metadata: intmodel.RealmMetadata{Name: tt.realm}}); err != nil {
				t.Fatalf("%s realm %q: %v", tt.name, tt.realm, err)
			}

			assertPathRemoved(t, ownLeases, "leftover network of the realm being removed")
			assertPathRemoved(t, ownCache, "cache file of the realm being removed")
			assertPathKept(t, siblingLeases, "lease folder of realm "+tt.sibling[0])
			assertPathKept(t, siblingCache, "cache file of realm "+tt.sibling[0])
		})
	}
}

func TestPurgeCNIForNetwork_MatchesCacheFilesByNetworkName(t *testing.T) {
	r := newDeleteCellTestExec(t, noTaskHost(ctrtest.FakeClient{}))
	redirectCNINetworksDir(t)
	cacheDir := r.cniConf.CniCacheDir

	own := seedCacheFile(t, cacheDir, "a_web", "web_s_c_root")
	// The file name of team-a_web's cache entry contains "a_web": the old
	// substring match removed it.
	sibling := seedCacheFile(t, cacheDir, "team-a_web", "web_s_c_root")
	garbage := filepath.Join(cacheDir, "results", "a_web-not-json-eth0")
	if err := os.WriteFile(garbage, []byte("not json"), 0o600); err != nil {
		t.Fatalf("write garbage cache file: %v", err)
	}

	if err := r.purgeCNIForNetwork("a_web"); err != nil {
		t.Fatalf("purgeCNIForNetwork: %v", err)
	}

	assertPathRemoved(t, own, "its networkName is the target")
	assertPathKept(t, sibling, "its networkName is team-a_web")
	assertPathKept(t, garbage, "a file that does not parse is left alone")
}

func TestFindCNIConfigPath_ExactRealmAndSpace(t *testing.T) {
	r := newProvisionTestExec(t, t.TempDir(), false)
	pairs := [][2]string{{"team-a", "web"}, {"team", "a-web"}}
	paths := map[string]string{}
	for _, rs := range pairs {
		paths[mustNetworkName(t, rs[0], rs[1])] = writeStaleConflist(t, r.opts.RunPath, rs[0], rs[1], "k-test")
	}
	for networkName, want := range paths {
		got, err := r.findCNIConfigPath(networkName)
		if err != nil {
			t.Fatalf("findCNIConfigPath(%q): %v", networkName, err)
		}
		if got != want {
			t.Errorf("findCNIConfigPath(%q) = %q, want %q", networkName, got, want)
		}
	}
	for _, bad := range []string{"team-a-web", "team_a_web", "team_missing"} {
		if got, err := r.findCNIConfigPath(bad); err == nil {
			t.Errorf("findCNIConfigPath(%q) = %q, want an error", bad, got)
		}
	}
}

// TestCNIPerContainerNames_DistinctAcrossRealms pins the two per-container
// names derived from the network name plus the realm-free containerd ID: the
// bridge plugin's masquerade chain and libcni's cache file name. With the old
// "-" join (realm "r", space "x-xx") and (realm "r-x-xxx", space "x") produced
// the same string for both.
func TestCNIPerContainerNames_DistinctAcrossRealms(t *testing.T) {
	const stack, cell = "s", "c"
	type scope struct{ realm, space string }
	a, b := scope{"r", "x-xx"}, scope{"r-x-xxx", "x"}

	names := func(sc scope) (string, string) {
		t.Helper()
		containerID, err := naming.BuildRootContainerdID(sc.space, stack, cell)
		if err != nil {
			t.Fatalf("BuildRootContainerdID: %v", err)
		}
		networkName := mustNetworkName(t, sc.realm, sc.space)
		return cniMasqChainName(networkName, containerID), networkName + "-" + containerID + "-eth0"
	}
	chainA, cacheA := names(a)
	chainB, cacheB := names(b)
	if chainA == chainB {
		t.Errorf("masquerade chain collides: %q", chainA)
	}
	if cacheA == cacheB {
		t.Errorf("cache file name collides: %q", cacheA)
	}
}

// cniDelRecorder installs a CNI plugin that logs every invocation and an
// iptables stub that records the masquerade sweep's calls, so a test can tell
// which containers a scope teardown targeted. The stub's nat table declares
// the chains in declared, so the sweep flushes (and names) each one it is
// asked to remove.
type cniDelRecorder struct {
	t      *testing.T
	log    string
	mu     sync.Mutex
	chains []string
}

func newCNIDelRecorder(t *testing.T, r *Exec, declared ...string) *cniDelRecorder {
	t.Helper()
	binDir := t.TempDir()
	rec := &cniDelRecorder{t: t, log: filepath.Join(t.TempDir(), "cni.log")}
	var natTable strings.Builder
	natTable.WriteString("-P POSTROUTING ACCEPT\n")
	for _, chain := range declared {
		natTable.WriteString("-N " + chain + "\n")
	}
	script := "#!/bin/sh\necho \"$CNI_COMMAND $CNI_CONTAINERID\" >> " + rec.log + "\nexit 0\n"
	if err := os.WriteFile(filepath.Join(binDir, "recorder"), []byte(script), 0o755); err != nil {
		t.Fatalf("write recorder plugin: %v", err)
	}
	r.cniConf.CniBinDir = binDir

	prev := cniIptablesRun
	cniIptablesRun = func(_ context.Context, args ...string) ([]byte, error) {
		rec.mu.Lock()
		defer rec.mu.Unlock()
		rec.chains = append(rec.chains, strings.Join(args, " "))
		if len(args) == 3 && args[2] == "-S" {
			return []byte(natTable.String()), nil
		}
		return nil, nil
	}
	t.Cleanup(func() { cniIptablesRun = prev })
	return rec
}

// writeConflist writes the space's run-path conflist pointing at the recorder.
func (rec *cniDelRecorder) writeConflist(r *Exec, realmName, spaceName string) {
	rec.t.Helper()
	confPath, err := fs.SpaceNetworkConfigPath(r.opts.RunPath, realmName, spaceName)
	if err != nil {
		rec.t.Fatalf("SpaceNetworkConfigPath: %v", err)
	}
	if err = os.MkdirAll(filepath.Dir(confPath), 0o750); err != nil {
		rec.t.Fatalf("mkdir conflist dir: %v", err)
	}
	conflist := `{"cniVersion": "0.4.0", "name": "` + mustNetworkName(rec.t, realmName, spaceName) +
		`", "plugins": [{"type": "recorder"}]}`
	if err = os.WriteFile(confPath, []byte(conflist), 0o600); err != nil {
		rec.t.Fatalf("write conflist: %v", err)
	}
}

// deleted reports whether the plugin saw a CNI DEL for containerID.
func (rec *cniDelRecorder) deleted(containerID string) bool {
	rec.t.Helper()
	data, err := os.ReadFile(rec.log)
	if err != nil && !os.IsNotExist(err) {
		rec.t.Fatalf("read plugin log: %v", err)
	}
	return slices.Contains(strings.Split(string(data), "\n"), "DEL "+containerID)
}

// swept reports whether the masquerade sweep looked for the chain of
// containerID on networkName.
func (rec *cniDelRecorder) swept(networkName, containerID string) bool {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	chain := cniMasqChainName(networkName, containerID)
	for _, call := range rec.chains {
		if strings.Contains(call, chain) {
			return true
		}
	}
	return false
}

func listing(ids ...string) func(string, ...string) ([]containerd.Container, error) {
	return func(string, ...string) ([]containerd.Container, error) {
		out := make([]containerd.Container, 0, len(ids))
		for _, id := range ids {
			out = append(out, stubContainer{id: id})
		}
		return out, nil
	}
}

// TestScopeTeardown_TargetsOnlyOwnContainers covers the space and stack
// delete/purge paths (#1740 folded into #1724). In realm "a", deleting or
// purging space "b" must not touch the cell of sibling space "a-b", and
// deleting or purging stack "c" in "a"/"b" must not touch the cell of space
// "a-b-c": the old "<realm>-<space>[-<stack>]" pattern matched exactly those.
func TestScopeTeardown_TargetsOnlyOwnContainers(t *testing.T) {
	const realm = "a"
	ownCell := "b_c_cell_root"

	tests := []struct {
		name     string
		sibling  string
		teardown func(*Exec) error
	}{
		{
			name:    "delete space",
			sibling: "a-b_c_cell_root",
			teardown: func(r *Exec) error {
				return r.DeleteSpace(intmodel.Space{
					Metadata: intmodel.SpaceMetadata{Name: "b"},
					Spec:     intmodel.SpaceSpec{RealmName: realm},
				})
			},
		},
		{
			name:    "purge space",
			sibling: "a-b_c_cell_root",
			teardown: func(r *Exec) error {
				return r.PurgeSpace(intmodel.Space{
					Metadata: intmodel.SpaceMetadata{Name: "b"},
					Spec:     intmodel.SpaceSpec{RealmName: realm},
				})
			},
		},
		{
			name:    "delete stack",
			sibling: "a-b-c_s_cell_root",
			teardown: func(r *Exec) error {
				return r.DeleteStack(buildDeleteStackRequest(realm, "b", "c"))
			},
		},
		{
			name:    "purge stack",
			sibling: "a-b-c_s_cell_root",
			teardown: func(r *Exec) error {
				return r.PurgeStack(buildDeleteStackRequest(realm, "b", "c"))
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, bridge := newTeardownRetryTestExec(t)
			bridge.fail = false
			redirectCNINetworksDir(t)
			r.ctrClient = noTaskHost(ctrtest.FakeClient{ListContainersFn: listing(ownCell, tt.sibling)})
			netB := mustNetworkName(t, realm, "b")
			rec := newCNIDelRecorder(t, r, cniMasqChainName(netB, ownCell), cniMasqChainName(netB, tt.sibling))

			seedDeleteCellRealm(t, r, realm)
			seedTeardownRetrySpace(t, r, realm, "b")
			seedDeleteStackStack(t, r, realm, "b", "c")
			rec.writeConflist(r, realm, "b")

			if err := tt.teardown(r); err != nil {
				t.Fatalf("%s: %v", tt.name, err)
			}

			if !rec.deleted(ownCell) {
				t.Errorf("no CNI DEL for the scope's own cell %q", ownCell)
			}
			if !rec.swept(netB, ownCell) {
				t.Errorf("no masquerade sweep for the scope's own cell %q", ownCell)
			}
			if rec.deleted(tt.sibling) {
				t.Errorf("CNI DEL ran for %q, which belongs to another space", tt.sibling)
			}
			if rec.swept(netB, tt.sibling) {
				t.Errorf("masquerade sweep ran for %q, which belongs to another space", tt.sibling)
			}
		})
	}
}
