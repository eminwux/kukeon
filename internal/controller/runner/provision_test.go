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

//nolint:testpackage // tests exercise private methods on *Exec
package runner

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/eminwux/kukeon/internal/cni"
	"github.com/eminwux/kukeon/internal/ctr/ctrtest"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/metadata"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// newProvisionTestExec builds a minimal *Exec suitable for exercising
// provision-path helpers that touch the filesystem but not containerd.
func newProvisionTestExec(t *testing.T, runPath string, forceRegenerateCNI bool) *Exec {
	t.Helper()
	opts := Options{
		RunPath: runPath,
		CniConf: cni.Conf{
			CniConfigDir: filepath.Join(runPath, "cni", "config"),
			CniCacheDir:  filepath.Join(runPath, "cni", "cache"),
			CniBinDir:    filepath.Join(runPath, "cni", "bin"),
		},
		ForceRegenerateCNI: forceRegenerateCNI,
	}
	return &Exec{
		ctx:             context.Background(),
		logger:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		opts:            opts,
		cniConf:         &opts.CniConf,
		subnetAllocator: cni.NewDefaultSubnetAllocator(runPath),
	}
}

// writeStaleConflist writes a pre-SafeBridgeName conflist at the expected
// space-network-config path so ensureSpaceCNIConfig has something to self-heal.
// The realm/space name pair chosen by the caller must be long enough to force
// SafeBridgeName to truncate, so the "stale" bridge can differ from the fixed one.
func writeStaleConflist(t *testing.T, runPath, realmName, spaceName, staleBridge string) string {
	t.Helper()
	confPath, err := fs.SpaceNetworkConfigPath(runPath, realmName, spaceName)
	if err != nil {
		t.Fatalf("SpaceNetworkConfigPath: %v", err)
	}
	if mkErr := os.MkdirAll(filepath.Dir(confPath), 0o750); mkErr != nil {
		t.Fatalf("mkdir conflist parent: %v", mkErr)
	}
	// Deliberately hand-rolled to mirror what a pre-fix release wrote: the
	// bridge field carries the raw network name, which exceeds IFNAMSIZ-1.
	contents := `{
  "cniVersion": "0.4.0",
  "name": "` + realmName + `_` + spaceName + `",
  "plugins": [
    {
      "type": "bridge",
      "bridge": "` + staleBridge + `",
      "isGateway": true,
      "ipMasq": true,
      "ipam": {
        "type": "host-local",
        "ranges": [[{"subnet": "10.22.0.0/16"}]],
        "routes": [{"dst": "0.0.0.0/0"}]
      }
    },
    {"type": "loopback"}
  ]
}`
	if wErr := os.WriteFile(confPath, []byte(contents), 0o600); wErr != nil {
		t.Fatalf("write stale conflist: %v", wErr)
	}
	return confPath
}

func TestEnsureSpaceCNIConfig_HealsStaleBridgeName(t *testing.T) {
	runPath := t.TempDir()
	r := newProvisionTestExec(t, runPath, false)

	// Pick names whose concatenation exceeds IFNAMSIZ so SafeBridgeName will
	// produce a hashed bridge, making the stale → fresh transition observable.
	const realmName = "kuke-system"
	const spaceName = "kukeon"
	staleBridge := realmName + "-" + spaceName // 18 chars — the pre-fix bug
	confPath := writeStaleConflist(t, runPath, realmName, spaceName, staleBridge)

	mgr, err := cni.NewManager(r.cniConf.CniBinDir, r.cniConf.CniConfigDir, r.cniConf.CniCacheDir)
	if err != nil {
		t.Fatalf("cni.NewManager: %v", err)
	}
	if got, rErr := mgr.ReadBridgeName(confPath); rErr != nil || got != staleBridge {
		t.Fatalf("precondition: expected stale bridge %q on disk, got %q (err=%v)", staleBridge, got, rErr)
	}

	space := intmodel.Space{
		Metadata: intmodel.SpaceMetadata{Name: spaceName},
		Spec:     intmodel.SpaceSpec{RealmName: realmName},
	}
	if _, err = r.ensureSpaceCNIConfig(space); err != nil {
		t.Fatalf("ensureSpaceCNIConfig: %v", err)
	}

	got, err := mgr.ReadBridgeName(confPath)
	if err != nil {
		t.Fatalf("ReadBridgeName after ensure: %v", err)
	}
	want := cni.SafeBridgeName(realmName + "_" + spaceName)
	if got != want {
		t.Errorf("bridge after self-heal = %q, want %q", got, want)
	}
	if len(got) > 15 {
		t.Errorf("bridge after self-heal is %d chars, exceeds IFNAMSIZ-1", len(got))
	}
}

func TestEnsureSpaceCNIConfig_LeavesMatchingConflistAlone(t *testing.T) {
	runPath := t.TempDir()
	r := newProvisionTestExec(t, runPath, false)

	const realmName = "kuke-system"
	const spaceName = "kukeon"
	correctBridge := cni.SafeBridgeName(realmName + "_" + spaceName)
	confPath := writeStaleConflist(t, runPath, realmName, spaceName, correctBridge)
	recordSubnet(t, runPath, realmName, spaceName, "10.22.0.0/16")

	before, err := os.ReadFile(confPath)
	if err != nil {
		t.Fatalf("read before: %v", err)
	}

	space := intmodel.Space{
		Metadata: intmodel.SpaceMetadata{Name: spaceName},
		Spec:     intmodel.SpaceSpec{RealmName: realmName},
	}
	if _, err = r.ensureSpaceCNIConfig(space); err != nil {
		t.Fatalf("ensureSpaceCNIConfig: %v", err)
	}

	after, err := os.ReadFile(confPath)
	if err != nil {
		t.Fatalf("read after: %v", err)
	}
	if string(before) != string(after) {
		t.Errorf("conflist was rewritten despite matching bridge name\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func TestEnsureSpaceCNIConfig_ForceRegenerateCNIOverwrites(t *testing.T) {
	runPath := t.TempDir()
	r := newProvisionTestExec(t, runPath, true)

	const realmName = "kuke-system"
	const spaceName = "kukeon"
	correctBridge := cni.SafeBridgeName(realmName + "_" + spaceName)
	confPath := writeStaleConflist(t, runPath, realmName, spaceName, correctBridge)
	recordSubnet(t, runPath, realmName, spaceName, "10.22.0.0/16")

	before, err := os.ReadFile(confPath)
	if err != nil {
		t.Fatalf("read before: %v", err)
	}

	space := intmodel.Space{
		Metadata: intmodel.SpaceMetadata{Name: spaceName},
		Spec:     intmodel.SpaceSpec{RealmName: realmName},
	}
	if _, err = r.ensureSpaceCNIConfig(space); err != nil {
		t.Fatalf("ensureSpaceCNIConfig: %v", err)
	}

	after, err := os.ReadFile(confPath)
	if err != nil {
		t.Fatalf("read after: %v", err)
	}
	// The rewritten conflist uses BuildDefaultConflist, which emits pretty-printed
	// JSON different from our hand-rolled test fixture — so forcing a regenerate
	// must change the bytes on disk even though the bridge name already matched.
	if string(before) == string(after) {
		t.Error("ForceRegenerateCNI did not rewrite conflist when bridge name matched")
	}
}

func TestEnsureSpaceCNIConfig_CreatesWhenMissing(t *testing.T) {
	runPath := t.TempDir()
	r := newProvisionTestExec(t, runPath, false)

	const realmName = "kuke-system"
	const spaceName = "kukeon"

	space := intmodel.Space{
		Metadata: intmodel.SpaceMetadata{Name: spaceName},
		Spec:     intmodel.SpaceSpec{RealmName: realmName},
	}
	if _, err := r.ensureSpaceCNIConfig(space); err != nil {
		t.Fatalf("ensureSpaceCNIConfig: %v", err)
	}

	confPath, err := fs.SpaceNetworkConfigPath(runPath, realmName, spaceName)
	if err != nil {
		t.Fatalf("SpaceNetworkConfigPath: %v", err)
	}
	mgr, err := cni.NewManager(r.cniConf.CniBinDir, r.cniConf.CniConfigDir, r.cniConf.CniCacheDir)
	if err != nil {
		t.Fatalf("cni.NewManager: %v", err)
	}
	got, err := mgr.ReadBridgeName(confPath)
	if err != nil {
		t.Fatalf("ReadBridgeName: %v", err)
	}
	if want := cni.SafeBridgeName(realmName + "_" + spaceName); got != want {
		t.Errorf("bridge on created conflist = %q, want %q", got, want)
	}
}

// TestCreateSpaceCNIConfig_TwoSpacesGetDistinctSubnets covers AC items 3 and 4
// from #131: two spaces created back-to-back must land on different /24
// chunks of the parent CIDR. Drives createSpaceCNIConfig directly because
// the higher-level CreateSpace path requires a containerd connection.
func TestCreateSpaceCNIConfig_TwoSpacesGetDistinctSubnets(t *testing.T) {
	runPath := t.TempDir()
	r := newProvisionTestExec(t, runPath, false)

	const realmName = "default"
	spaces := []string{"alpha", "beta"}
	subnets := make(map[string]string, len(spaces))

	mgr, err := cni.NewManager(r.cniConf.CniBinDir, r.cniConf.CniConfigDir, r.cniConf.CniCacheDir)
	if err != nil {
		t.Fatalf("cni.NewManager: %v", err)
	}

	for _, name := range spaces {
		space := intmodel.Space{
			Metadata: intmodel.SpaceMetadata{Name: name},
			Spec:     intmodel.SpaceSpec{RealmName: realmName},
		}
		confPath, ccErr := r.createSpaceCNIConfig(space)
		if ccErr != nil {
			t.Fatalf("createSpaceCNIConfig %q: %v", name, ccErr)
		}
		subnet, rsErr := mgr.ReadSubnetCIDR(confPath)
		if rsErr != nil {
			t.Fatalf("ReadSubnetCIDR %q: %v", name, rsErr)
		}
		if subnet == "" {
			t.Fatalf("conflist %q has empty subnet", name)
		}
		subnets[name] = subnet
	}

	if subnets["alpha"] == subnets["beta"] {
		t.Errorf("two spaces collided on subnet %q (alpha=%q, beta=%q) — phase 2 allocator regressed",
			subnets["alpha"], subnets["alpha"], subnets["beta"])
	}

	// Each per-space network.json should hold the same subnet that was
	// written into the conflist — the two files are the allocator's
	// bidirectional contract with the runner.
	alloc := cni.NewDefaultSubnetAllocator(runPath)
	for _, name := range spaces {
		assigned, lErr := alloc.LoadAssigned(realmName, name)
		if lErr != nil {
			t.Fatalf("LoadAssigned %q: %v", name, lErr)
		}
		if assigned != subnets[name] {
			t.Errorf("space %q: network.json subnet = %q, conflist subnet = %q (must match)",
				name, assigned, subnets[name])
		}
	}
}

// TestRunnerSubnetAlloc_ReleasedSubnetIsReusedByNextCreate is the
// runner-level integration counterpart to the allocator's Release/reuse
// unit test: it proves that the same allocator instance the runner uses
// (built once and cached on *Exec) actually frees subnets back into the
// pool when DeleteSpace's release call fires. Drives the file system
// directly to avoid the containerd dependency in DeleteSpace itself.
func TestRunnerSubnetAlloc_ReleasedSubnetIsReusedByNextCreate(t *testing.T) {
	runPath := t.TempDir()
	r := newProvisionTestExec(t, runPath, false)

	const realmName = "default"

	mgr, err := cni.NewManager(r.cniConf.CniBinDir, r.cniConf.CniConfigDir, r.cniConf.CniCacheDir)
	if err != nil {
		t.Fatalf("cni.NewManager: %v", err)
	}

	createAndRead := func(name string) string {
		t.Helper()
		space := intmodel.Space{
			Metadata: intmodel.SpaceMetadata{Name: name},
			Spec:     intmodel.SpaceSpec{RealmName: realmName},
		}
		confPath, ccErr := r.createSpaceCNIConfig(space)
		if ccErr != nil {
			t.Fatalf("createSpaceCNIConfig %q: %v", name, ccErr)
		}
		subnet, rsErr := mgr.ReadSubnetCIDR(confPath)
		if rsErr != nil {
			t.Fatalf("ReadSubnetCIDR %q: %v", name, rsErr)
		}
		return subnet
	}

	first := createAndRead("alpha")
	second := createAndRead("beta")

	// DeleteSpace's runner code calls r.subnetAlloc().Release. Mirror
	// just that call here so we can validate reuse without standing up
	// containerd. The conflist on disk for "alpha" can stay — what
	// matters for the next allocation is whether network.json is gone.
	if relErr := r.subnetAllocator.Release(realmName, "alpha"); relErr != nil {
		t.Fatalf("Release alpha: %v", relErr)
	}

	third := createAndRead("gamma")
	if third != first {
		t.Errorf("released subnet %q was not reused by the next create — got %q (beta still owns %q)",
			first, third, second)
	}
}

// recordSubnet writes the space's allocator state file naming subnet, as
// Allocate would have.
func recordSubnet(t *testing.T, runPath, realmName, spaceName, subnet string) {
	t.Helper()
	path := fs.SpaceSubnetStatePath(runPath, realmName, spaceName)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir subnet state parent: %v", err)
	}
	data := `{"version":"` + cni.SubnetStateVersion + `","subnetCIDR":"` + subnet + `"}`
	if err := os.WriteFile(path, []byte(data), 0o640); err != nil {
		t.Fatalf("write subnet state: %v", err)
	}
}

// writeConflistWithSubnet writes a current-shape conflist for the space that
// names subnet, without recording it with the allocator: the state a space
// is in after losing its _network.json.
func writeConflistWithSubnet(t *testing.T, runPath, realmName, spaceName, subnet string) string {
	t.Helper()
	confPath, err := fs.SpaceNetworkConfigPath(runPath, realmName, spaceName)
	if err != nil {
		t.Fatalf("SpaceNetworkConfigPath: %v", err)
	}
	if mkErr := os.MkdirAll(filepath.Dir(confPath), 0o750); mkErr != nil {
		t.Fatalf("mkdir conflist parent: %v", mkErr)
	}
	if wErr := cni.WriteSpaceNetworkConfig(confPath, realmName+"_"+spaceName, subnet); wErr != nil {
		t.Fatalf("WriteSpaceNetworkConfig: %v", wErr)
	}
	return confPath
}

// TestEnsureSpaceCNIConfig_MissingSubnetStateNeverShares covers a space whose
// _network.json is missing while its conflist still names a subnet. The
// allocator doesn't know that subnet is in use, so the runner allocates the
// space a subnet, records it and rewrites the conflist with it: whichever
// order the spaces are ensured in, no two of them end up on one subnet.
func TestEnsureSpaceCNIConfig_MissingSubnetStateNeverShares(t *testing.T) {
	const realmName = "default"
	const lowest = "10.88.0.0/24"

	for _, tc := range []struct {
		name       string
		otherFirst bool
		wantSubnet string
	}{
		// Another space already holds the conflist's subnet: the space with
		// the missing state file moves to a free one.
		{name: "subnet taken by another space", otherFirst: true, wantSubnet: "10.88.1.0/24"},
		// The conflist's subnet is free: the allocator hands out that same
		// lowest free chunk and records it, so the next space can't get it.
		{name: "subnet free", otherFirst: false, wantSubnet: lowest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runPath := t.TempDir()
			r := newProvisionTestExec(t, runPath, false)
			mgr, err := cni.NewManager(r.cniConf.CniBinDir, r.cniConf.CniConfigDir, r.cniConf.CniCacheDir)
			if err != nil {
				t.Fatalf("cni.NewManager: %v", err)
			}
			createOther := func() string {
				t.Helper()
				confPath, ccErr := r.createSpaceCNIConfig(intmodel.Space{
					Metadata: intmodel.SpaceMetadata{Name: "other"},
					Spec:     intmodel.SpaceSpec{RealmName: realmName},
				})
				if ccErr != nil {
					t.Fatalf("createSpaceCNIConfig other: %v", ccErr)
				}
				subnet, rsErr := mgr.ReadSubnetCIDR(confPath)
				if rsErr != nil {
					t.Fatalf("ReadSubnetCIDR other: %v", rsErr)
				}
				return subnet
			}

			var other string
			if tc.otherFirst {
				other = createOther()
				if other != lowest {
					t.Fatalf("other space subnet = %q, want %q", other, lowest)
				}
			}
			confPath := writeConflistWithSubnet(t, runPath, realmName, "alpha", lowest)

			if _, err = r.ensureSpaceCNIConfig(intmodel.Space{
				Metadata: intmodel.SpaceMetadata{Name: "alpha"},
				Spec:     intmodel.SpaceSpec{RealmName: realmName},
			}); err != nil {
				t.Fatalf("ensureSpaceCNIConfig: %v", err)
			}
			if !tc.otherFirst {
				other = createOther()
			}

			got, err := mgr.ReadSubnetCIDR(confPath)
			if err != nil {
				t.Fatalf("ReadSubnetCIDR: %v", err)
			}
			if got != tc.wantSubnet {
				t.Errorf("alpha conflist subnet = %q, want %q", got, tc.wantSubnet)
			}
			if got == other {
				t.Errorf("alpha and other share subnet %q", got)
			}
			recorded, err := r.subnetAllocator.LoadAssigned(realmName, "alpha")
			if err != nil {
				t.Fatalf("LoadAssigned: %v", err)
			}
			if recorded != got {
				t.Errorf("recorded subnet = %q, conflist subnet = %q (must match)", recorded, got)
			}
		})
	}
}

// TestEnsureSpaceCNIConfig_RewritesConflistOffRecordedSubnet covers a conflist
// that names a subnet other than the one recorded for the space: the
// recorded subnet wins and the conflist is rewritten with it.
func TestEnsureSpaceCNIConfig_RewritesConflistOffRecordedSubnet(t *testing.T) {
	runPath := t.TempDir()
	r := newProvisionTestExec(t, runPath, false)

	const realmName = "default"
	const spaceName = "alpha"
	confPath := writeConflistWithSubnet(t, runPath, realmName, spaceName, "10.88.7.0/24")
	recordSubnet(t, runPath, realmName, spaceName, "10.88.3.0/24")

	if _, err := r.ensureSpaceCNIConfig(intmodel.Space{
		Metadata: intmodel.SpaceMetadata{Name: spaceName},
		Spec:     intmodel.SpaceSpec{RealmName: realmName},
	}); err != nil {
		t.Fatalf("ensureSpaceCNIConfig: %v", err)
	}
	mgr, err := cni.NewManager(r.cniConf.CniBinDir, r.cniConf.CniConfigDir, r.cniConf.CniCacheDir)
	if err != nil {
		t.Fatalf("cni.NewManager: %v", err)
	}
	if got, _ := mgr.ReadSubnetCIDR(confPath); got != "10.88.3.0/24" {
		t.Errorf("conflist subnet = %q, want the recorded 10.88.3.0/24", got)
	}
}

// TestEnsureSpaceCNIConfig_ForceRegenerateAllocatesWhenNothingOnDisk covers
// the recovery path: a force-regenerate request against a space whose
// conflist and network.json are both absent must mint a fresh per-space
// subnet rather than crashing.
func TestEnsureSpaceCNIConfig_ForceRegenerateAllocatesWhenNothingOnDisk(t *testing.T) {
	runPath := t.TempDir()
	r := newProvisionTestExec(t, runPath, true)

	const realmName = "default"
	const spaceName = "recovered"

	space := intmodel.Space{
		Metadata: intmodel.SpaceMetadata{Name: spaceName},
		Spec:     intmodel.SpaceSpec{RealmName: realmName},
	}
	if _, err := r.ensureSpaceCNIConfig(space); err != nil {
		t.Fatalf("ensureSpaceCNIConfig: %v", err)
	}

	confPath, err := fs.SpaceNetworkConfigPath(runPath, realmName, spaceName)
	if err != nil {
		t.Fatalf("SpaceNetworkConfigPath: %v", err)
	}
	mgr, err := cni.NewManager(r.cniConf.CniBinDir, r.cniConf.CniConfigDir, r.cniConf.CniCacheDir)
	if err != nil {
		t.Fatalf("cni.NewManager: %v", err)
	}
	subnet, err := mgr.ReadSubnetCIDR(confPath)
	if err != nil {
		t.Fatalf("ReadSubnetCIDR: %v", err)
	}
	// Recovery should land on the lowest free /24.
	if subnet != "10.88.0.0/24" {
		t.Errorf("recovered space subnet = %q, want 10.88.0.0/24", subnet)
	}
	alloc := cni.NewDefaultSubnetAllocator(runPath)
	if got, _ := alloc.LoadAssigned(realmName, spaceName); got != subnet {
		t.Errorf("recovery did not persist allocator state: got %q, want %q", got, subnet)
	}
}

type failingTeardownBridge struct{ fail bool }

var errInjectedBridgeDeletion = errors.New("injected bridge deletion failure")

func (b *failingTeardownBridge) DeleteBridge(context.Context, string) error {
	if b.fail {
		return errInjectedBridgeDeletion
	}
	return nil
}

// A failed link deletion must reach the caller without discarding the conflist.
func TestTeardownRealmCNI_RetainsFailedBridgeForRetry(t *testing.T) {
	runPath := t.TempDir()
	r := newProvisionTestExec(t, runPath, false)
	bridge := &failingTeardownBridge{fail: true}
	r.bridgeRunner = bridge
	confPath := writeStaleConflist(t, runPath, "test-realm", "test-space", "k-test")
	if err := r.teardownRealmCNI("test-realm"); err == nil {
		t.Fatal("bridge failure was swallowed")
	}
	if _, err := os.Stat(confPath); err != nil {
		t.Fatalf("lost retry state: %v", err)
	}
	bridge.fail = false
	if err := r.teardownRealmCNI("test-realm"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(confPath); !os.IsNotExist(err) {
		t.Fatalf("conflist remains: %v", err)
	}
	bridge.fail = true
	if err := r.teardownRealmCNI("test-realm"); err == nil {
		t.Fatal("missing conflist suppressed retry")
	}
}

func newTeardownRetryTestExec(t *testing.T) (*Exec, *failingTeardownBridge) {
	t.Helper()
	r := newDeleteCellTestExec(t, noTaskHost(ctrtest.FakeClient{}))
	r.cniConf = &cni.Conf{
		CniConfigDir: filepath.Join(r.opts.RunPath, "cni", "config"),
		CniCacheDir:  filepath.Join(r.opts.RunPath, "cni", "cache"),
		CniBinDir:    filepath.Join(r.opts.RunPath, "cni", "bin"),
	}
	r.subnetAllocator = cni.NewDefaultSubnetAllocator(r.opts.RunPath)
	bridge := &failingTeardownBridge{fail: true}
	r.bridgeRunner = bridge
	return r, bridge
}

func seedTeardownRetrySpace(t *testing.T, r *Exec, realmName, spaceName string) {
	t.Helper()
	doc := v1beta1.SpaceDoc{
		APIVersion: v1beta1.APIVersionV1Beta1,
		Kind:       v1beta1.KindSpace,
		Metadata:   v1beta1.SpaceMetadata{Name: spaceName},
		Spec:       v1beta1.SpaceSpec{RealmID: realmName},
	}
	path := fs.SpaceMetadataPath(r.opts.RunPath, realmName, spaceName)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir space metadata dir: %v", err)
	}
	if err := metadata.WriteMetadata(r.ctx, r.logger, doc, path); err != nil {
		t.Fatalf("write space metadata: %v", err)
	}
}

func TestRealmTeardownEntryPoints_RetainMetadataAndConflistOnBridgeFailure(t *testing.T) {
	tests := []struct {
		name string
		call func(*Exec, intmodel.Realm) (bool, error)
	}{
		{
			name: "delete",
			call: func(r *Exec, realm intmodel.Realm) (bool, error) {
				return false, r.DeleteRealm(realm)
			},
		},
		{name: "purge", call: (*Exec).PurgeRealm},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, bridge := newTeardownRetryTestExec(t)
			realmName := "retry-realm-" + tt.name
			spaceName := "retry-space"
			seedDeleteCellRealm(t, r, realmName)
			seedTeardownRetrySpace(t, r, realmName, spaceName)
			confPath := writeStaleConflist(t, r.opts.RunPath, realmName, spaceName, "k-retry")
			realm := intmodel.Realm{Metadata: intmodel.RealmMetadata{Name: realmName}}

			removed, err := tt.call(r, realm)
			if !errors.Is(err, errInjectedBridgeDeletion) {
				t.Fatalf("first teardown error = %v, want injected bridge deletion failure", err)
			}
			if removed {
				t.Fatal("reported realm namespace removed after bridge teardown failed")
			}
			if _, err = r.GetRealm(realm); err != nil {
				t.Fatalf("realm metadata was not retained for retry: %v", err)
			}
			if _, err = os.Stat(confPath); err != nil {
				t.Fatalf("realm conflist was not retained for retry: %v", err)
			}

			bridge.fail = false
			removed, err = tt.call(r, realm)
			if err != nil {
				t.Fatalf("retry teardown: %v", err)
			}
			if tt.name == "purge" && !removed {
				t.Fatal("successful realm purge did not remove its namespace")
			}
			if _, err = r.GetRealm(realm); !errors.Is(err, errdefs.ErrRealmNotFound) {
				t.Errorf("realm metadata after retry = %v, want ErrRealmNotFound", err)
			}
			if _, err = os.Stat(confPath); !os.IsNotExist(err) {
				t.Errorf("realm conflist after retry still exists (stat error: %v)", err)
			}
		})
	}
}

func TestSpaceTeardownEntryPoints_RetainMetadataAndConflistOnBridgeFailure(t *testing.T) {
	tests := []struct {
		name string
		call func(*Exec, intmodel.Space) error
	}{
		{name: "delete", call: (*Exec).DeleteSpace},
		{name: "purge", call: (*Exec).PurgeSpace},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, bridge := newTeardownRetryTestExec(t)
			realmName := "retry-realm-" + tt.name
			spaceName := "retry-space"
			seedDeleteCellRealm(t, r, realmName)
			seedTeardownRetrySpace(t, r, realmName, spaceName)
			confPath := writeStaleConflist(t, r.opts.RunPath, realmName, spaceName, "k-retry")
			space := intmodel.Space{
				Metadata: intmodel.SpaceMetadata{Name: spaceName},
				Spec:     intmodel.SpaceSpec{RealmName: realmName},
			}

			if err := tt.call(r, space); !errors.Is(err, errInjectedBridgeDeletion) {
				t.Fatalf("first teardown error = %v, want injected bridge deletion failure", err)
			}
			if _, err := r.GetSpace(space); err != nil {
				t.Fatalf("space metadata was not retained for retry: %v", err)
			}
			if _, err := os.Stat(confPath); err != nil {
				t.Fatalf("space conflist was not retained for retry: %v", err)
			}

			bridge.fail = false
			if err := tt.call(r, space); err != nil {
				t.Fatalf("retry teardown: %v", err)
			}
			if _, err := r.GetSpace(space); !errors.Is(err, errdefs.ErrSpaceNotFound) {
				t.Errorf("space metadata after retry = %v, want ErrSpaceNotFound", err)
			}
			if _, err := os.Stat(confPath); !os.IsNotExist(err) {
				t.Errorf("space conflist after retry still exists (stat error: %v)", err)
			}
			if tt.name == "purge" {
				metadataDir := fs.SpaceMetadataDir(r.opts.RunPath, realmName, spaceName)
				if _, err := os.Stat(metadataDir); !os.IsNotExist(err) {
					t.Errorf("purged space metadata directory still exists (stat error: %v)", err)
				}
			}
		})
	}
}
