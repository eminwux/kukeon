//go:build !integration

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
	"bytes"
	"log/slog"
	"os"
	"strings"
	"testing"

	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	utilfs "github.com/eminwux/kukeon/internal/util/fs"
	"github.com/eminwux/kukeon/internal/util/resolvconf"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// newCellForEtcFilesTest builds a minimally-populated Cell suitable for
// exercising the cell_etc_files helpers. The container layout is what
// cellRootHostNetwork inspects to decide whether /etc/hosts should be
// suppressed.
func newCellForEtcFilesTest(rootHostNetwork bool) *intmodel.Cell {
	return &intmodel.Cell{
		Metadata: intmodel.CellMetadata{Name: "kukeond"},
		Spec: intmodel.CellSpec{
			RealmName:       "kuke-system",
			SpaceName:       "kukeon",
			StackName:       "kukeon",
			RootContainerID: "kukeond",
			Containers: []intmodel.ContainerSpec{
				{ID: "kukeond", Root: true, HostNetwork: rootHostNetwork},
			},
		},
	}
}

// TestEnsureCellEtcFilesExistPreCNI_PreservesIPLine is the regression guard
// for the /etc/hosts clobber bug the reviewer flagged on PR #352: a prior
// StartCell tick has already rewritten /etc/hosts with the CNI-assigned IP
// line, and a subsequent ensureCellContainers tick (driven by update_cell
// or update_container on a running cell) must not truncate that file back
// to the localhost-only block — doing so regresses the DNS-lookup fix
// issue #345 ships.
func TestEnsureCellEtcFilesExistPreCNI_PreservesIPLine(t *testing.T) {
	runPath := t.TempDir()
	r := newProvisionTestExec(t, runPath, false)
	cell := newCellForEtcFilesTest(false)

	// Simulate the post-StartCell state: /etc/hosts has the cell IP line.
	if err := r.renderCellEtcFilesPreCNI(cell); err != nil {
		t.Fatalf("seed pre-CNI render: %v", err)
	}
	hostsPath := utilfs.CellEtcHostsPath(
		runPath,
		cell.Spec.RealmName,
		cell.Spec.SpaceName,
		cell.Spec.StackName,
		cell.Metadata.Name,
	)
	withIP := etcHostsLocalhostBlock + "10.22.0.5\tkukeond\n"
	if err := os.WriteFile(hostsPath, []byte(withIP), 0o644); err != nil {
		t.Fatalf("seed /etc/hosts with IP: %v", err)
	}

	// The fix: ensure-only path must not rewrite content when the file
	// already exists.
	if err := r.ensureCellEtcFilesExistPreCNI(cell); err != nil {
		t.Fatalf("ensureCellEtcFilesExistPreCNI: %v", err)
	}

	got, err := os.ReadFile(hostsPath)
	if err != nil {
		t.Fatalf("read /etc/hosts: %v", err)
	}
	if string(got) != withIP {
		t.Errorf("/etc/hosts was clobbered by ensure helper:\n--- got ---\n%s\n--- want ---\n%s", got, withIP)
	}
	if !strings.Contains(string(got), "10.22.0.5\tkukeond") {
		t.Errorf("/etc/hosts lost cell IP entry after ensure: %q", got)
	}
}

// TestEnsureCellEtcFilesExistPreCNI_FillsInMissingFiles verifies the helper
// still creates the per-cell source files when they are absent — the
// existing-root branch can race a stale or partial prior run that left a
// file missing, and the bind-mount source must exist before the OCI specs
// reference it.
func TestEnsureCellEtcFilesExistPreCNI_FillsInMissingFiles(t *testing.T) {
	runPath := t.TempDir()
	r := newProvisionTestExec(t, runPath, false)
	cell := newCellForEtcFilesTest(false)

	if err := r.ensureCellEtcFilesExistPreCNI(cell); err != nil {
		t.Fatalf("ensureCellEtcFilesExistPreCNI: %v", err)
	}

	hostnamePath := utilfs.CellEtcHostnamePath(
		runPath,
		cell.Spec.RealmName,
		cell.Spec.SpaceName,
		cell.Spec.StackName,
		cell.Metadata.Name,
	)
	hostsPath := utilfs.CellEtcHostsPath(
		runPath,
		cell.Spec.RealmName,
		cell.Spec.SpaceName,
		cell.Spec.StackName,
		cell.Metadata.Name,
	)

	hn, err := os.ReadFile(hostnamePath)
	if err != nil {
		t.Fatalf("read /etc/hostname: %v", err)
	}
	if string(hn) != "kukeond\n" {
		t.Errorf("/etc/hostname = %q, want %q", hn, "kukeond\n")
	}

	hosts, err := os.ReadFile(hostsPath)
	if err != nil {
		t.Fatalf("read /etc/hosts: %v", err)
	}
	if string(hosts) != etcHostsLocalhostBlock {
		t.Errorf("/etc/hosts = %q, want pre-CNI localhost block", hosts)
	}
}

// TestStampContainerRecreateRuntimeFields is the regression guard for
// issue #354: the StartContainer single-container recreate path was the
// only BuildContainerSpec call site that did not apply the per-cell
// /etc/hosts + /etc/hostname bind-mount stamps. The helper applies the
// per-spec stamps so the recreate path produces a spec consistent with
// every other recreate path.
func TestStampContainerRecreateRuntimeFields(t *testing.T) {
	runPath := t.TempDir()
	r := newProvisionTestExec(t, runPath, false)
	cell := &intmodel.Cell{
		Metadata: intmodel.CellMetadata{Name: "work-cell"},
		Spec: intmodel.CellSpec{
			RealmName:       "default",
			SpaceName:       "team-a",
			StackName:       "web",
			RootContainerID: "root",
			Containers: []intmodel.ContainerSpec{
				{ID: "root", Root: true},
				{ID: "work"},
			},
		},
	}
	work := &cell.Spec.Containers[1]

	r.stampContainerRecreateRuntimeFields(work, cell)

	wantHostname := utilfs.CellEtcHostnamePath(
		runPath,
		cell.Spec.RealmName,
		cell.Spec.SpaceName,
		cell.Spec.StackName,
		cell.Metadata.Name,
	)
	wantHosts := utilfs.CellEtcHostsPath(
		runPath,
		cell.Spec.RealmName,
		cell.Spec.SpaceName,
		cell.Spec.StackName,
		cell.Metadata.Name,
	)
	if work.EtcHostnamePath != wantHostname {
		t.Errorf("EtcHostnamePath = %q, want %q", work.EtcHostnamePath, wantHostname)
	}
	if work.EtcHostsPath != wantHosts {
		t.Errorf("EtcHostsPath = %q, want %q", work.EtcHostsPath, wantHosts)
	}
	// Issue #1249: the recreate path stamps /etc/resolv.conf too, and renders
	// the source when it is missing (a cell created before kukeon managed it).
	wantResolv := utilfs.CellEtcResolvConfPath(
		runPath,
		cell.Spec.RealmName,
		cell.Spec.SpaceName,
		cell.Spec.StackName,
		cell.Metadata.Name,
	)
	if work.EtcResolvConfPath != wantResolv {
		t.Errorf("EtcResolvConfPath = %q, want %q", work.EtcResolvConfPath, wantResolv)
	}
	if _, err := os.Stat(wantResolv); err != nil {
		t.Errorf("recreate path did not render %s: %v", wantResolv, err)
	}
}

// TestStampContainerRecreateRuntimeFields_HostNetworkSuppressesHosts pins the
// host-network carve-out for the recreate path: a host-network cell still
// gets /etc/hostname but must leave EtcHostsPath empty so the host's
// /etc/hosts remains authoritative — same rule the cell-wide stamp applies.
func TestStampContainerRecreateRuntimeFields_HostNetworkSuppressesHosts(t *testing.T) {
	runPath := t.TempDir()
	r := newProvisionTestExec(t, runPath, false)
	cell := &intmodel.Cell{
		Metadata: intmodel.CellMetadata{Name: "kukeond"},
		Spec: intmodel.CellSpec{
			RealmName:       "kuke-system",
			SpaceName:       "kukeon",
			StackName:       "kukeon",
			RootContainerID: "kukeond",
			Containers: []intmodel.ContainerSpec{
				{ID: "kukeond", Root: true, HostNetwork: true},
				{ID: "sidecar"},
			},
		},
	}
	side := &cell.Spec.Containers[1]

	r.stampContainerRecreateRuntimeFields(side, cell)

	wantHostname := utilfs.CellEtcHostnamePath(
		runPath,
		cell.Spec.RealmName,
		cell.Spec.SpaceName,
		cell.Spec.StackName,
		cell.Metadata.Name,
	)
	if side.EtcHostnamePath != wantHostname {
		t.Errorf("EtcHostnamePath = %q, want %q", side.EtcHostnamePath, wantHostname)
	}
	if side.EtcHostsPath != "" {
		t.Errorf("EtcHostsPath = %q, want empty (host-network suppresses /etc/hosts)", side.EtcHostsPath)
	}
}

// TestEnsureCellEtcFilesExistPreCNI_HostNetworkSkipsHosts confirms the
// host-network carve-out: the kukeond cell's root runs HostNetwork=true,
// so /etc/hosts must not be rendered (the host's /etc/hosts is the right
// view) — but /etc/hostname is still produced.
func TestEnsureCellEtcFilesExistPreCNI_HostNetworkSkipsHosts(t *testing.T) {
	runPath := t.TempDir()
	r := newProvisionTestExec(t, runPath, false)
	cell := newCellForEtcFilesTest(true)

	if err := r.ensureCellEtcFilesExistPreCNI(cell); err != nil {
		t.Fatalf("ensureCellEtcFilesExistPreCNI: %v", err)
	}

	hostnamePath := utilfs.CellEtcHostnamePath(
		runPath,
		cell.Spec.RealmName,
		cell.Spec.SpaceName,
		cell.Spec.StackName,
		cell.Metadata.Name,
	)
	hostsPath := utilfs.CellEtcHostsPath(
		runPath,
		cell.Spec.RealmName,
		cell.Spec.SpaceName,
		cell.Spec.StackName,
		cell.Metadata.Name,
	)

	if _, err := os.Stat(hostnamePath); err != nil {
		t.Errorf("/etc/hostname should exist on host-network cells: %v", err)
	}
	if _, err := os.Stat(hostsPath); !os.IsNotExist(err) {
		t.Errorf("/etc/hosts should be suppressed on host-network cells; stat err = %v", err)
	}
}

// fakeResolvConfReader serves host resolver files from a map keyed on the
// candidate path.
func fakeResolvConfReader(files map[string]string) *resolvconf.Reader {
	return &resolvconf.Reader{
		ReadFile: func(p string) ([]byte, error) {
			if c, ok := files[p]; ok {
				return []byte(c), nil
			}
			return nil, os.ErrNotExist
		},
	}
}

// systemdResolvedHost is a host whose /etc/resolv.conf lists only the
// systemd-resolved stub, with the real upstream in the systemd file.
func systemdResolvedHost() *resolvconf.Reader {
	return fakeResolvConfReader(map[string]string{
		"/proc/1/root/etc/resolv.conf":                 "nameserver 127.0.0.53\noptions edns0 trust-ad\nsearch lan\n",
		"/proc/1/root/run/systemd/resolve/resolv.conf": "nameserver 10.0.0.2\nsearch lan\n",
	})
}

func readCellResolvConf(t *testing.T, runPath string, cell *intmodel.Cell) string {
	t.Helper()
	b, err := os.ReadFile(utilfs.CellEtcResolvConfPath(
		runPath, cell.Spec.RealmName, cell.Spec.SpaceName, cell.Spec.StackName, cell.Metadata.Name,
	))
	if err != nil {
		t.Fatalf("read rendered /etc/resolv.conf: %v", err)
	}
	return string(b)
}

// TestRenderCellEtcFilesPreCNI_ResolvConf pins the per-mode content of issue
// #1249: the file lives in the cell metadata directory for both modes; a
// bridge cell gets the usable upstream and no options, a host-network cell
// (kukeond) gets the host's file verbatim.
func TestRenderCellEtcFilesPreCNI_ResolvConf(t *testing.T) {
	t.Run("bridge", func(t *testing.T) {
		runPath := t.TempDir()
		r := newProvisionTestExec(t, runPath, false)
		r.resolvConfReader = systemdResolvedHost()
		cell := newCellForEtcFilesTest(false)
		if err := r.renderCellEtcFilesPreCNI(cell); err != nil {
			t.Fatalf("render: %v", err)
		}
		got := readCellResolvConf(t, runPath, cell)
		if !strings.Contains(got, "nameserver 10.0.0.2\n") || !strings.Contains(got, "search lan\n") {
			t.Errorf("bridge file = %q, want nameserver 10.0.0.2 and search lan", got)
		}
		for _, bad := range []string{"127.0.0.53", "options"} {
			if strings.Contains(got, bad) {
				t.Errorf("bridge file = %q carries %q", got, bad)
			}
		}
	})

	t.Run("host network", func(t *testing.T) {
		runPath := t.TempDir()
		r := newProvisionTestExec(t, runPath, false)
		r.resolvConfReader = systemdResolvedHost()
		cell := newCellForEtcFilesTest(true)
		if err := r.renderCellEtcFilesPreCNI(cell); err != nil {
			t.Fatalf("render: %v", err)
		}
		got := readCellResolvConf(t, runPath, cell)
		want := "nameserver 127.0.0.53\noptions edns0 trust-ad\nsearch lan\n"
		if got != want {
			t.Errorf("host-network file = %q, want the host file verbatim %q", got, want)
		}
	})

	t.Run("override", func(t *testing.T) {
		runPath := t.TempDir()
		r := newProvisionTestExec(t, runPath, false)
		r.resolvConfReader = systemdResolvedHost()
		r.opts.DNS = &v1beta1.ServerDNSSpec{Nameservers: []string{"10.7.7.7"}, Search: []string{"corp.lan"}}
		for _, hostNet := range []bool{false, true} {
			cell := newCellForEtcFilesTest(hostNet)
			if err := r.renderCellEtcFilesPreCNI(cell); err != nil {
				t.Fatalf("render: %v", err)
			}
			got := readCellResolvConf(t, runPath, cell)
			if !strings.Contains(got, "nameserver 10.7.7.7\n") || !strings.Contains(got, "search corp.lan\n") ||
				strings.Contains(got, "10.0.0.2") || strings.Contains(got, "127.0.0.53") {
				t.Errorf("hostNetwork=%v file = %q, want only the override", hostNet, got)
			}
		}
	})
}

// TestCellEtcResolvConfPath_RejectsNonLocalNames pins the write-site guard:
// a scope name that is not a local path component yields no path, so the
// render writes nothing outside the cell metadata directory.
func TestCellEtcResolvConfPath_RejectsNonLocalNames(t *testing.T) {
	runPath := t.TempDir()
	r := newProvisionTestExec(t, runPath, false)
	if got := r.cellEtcResolvConfPath(newCellForEtcFilesTest(false)); got == "" {
		t.Fatalf("valid cell: path is empty")
	}
	for name, mutate := range map[string]func(c *intmodel.Cell){
		"cell ..":       func(c *intmodel.Cell) { c.Metadata.Name = ".." },
		"realm ../x":    func(c *intmodel.Cell) { c.Spec.RealmName = "../x" },
		"space /abs":    func(c *intmodel.Cell) { c.Spec.SpaceName = "/abs" },
		"stack empty":   func(c *intmodel.Cell) { c.Spec.StackName = " " },
		"cell a/../../": func(c *intmodel.Cell) { c.Metadata.Name = "a/../../b" },
	} {
		t.Run(name, func(t *testing.T) {
			cell := newCellForEtcFilesTest(false)
			mutate(cell)
			if got := r.cellEtcResolvConfPath(cell); got != "" {
				t.Errorf("path = %q, want empty", got)
			}
			if err := r.renderCellEtcResolvConf(cell); err != nil {
				t.Errorf("render: %v, want a no-op", err)
			}
		})
	}
}

// TestRenderCellEtcResolvConf_FallbackWarnsOnce pins the fallback WARN: one
// line that names the files read and the dns fields to set.
func TestRenderCellEtcResolvConf_FallbackWarnsOnce(t *testing.T) {
	runPath := t.TempDir()
	r := newProvisionTestExec(t, runPath, false)
	var logs bytes.Buffer
	r.logger = slog.New(slog.NewTextHandler(&logs, nil))
	r.resolvConfReader = fakeResolvConfReader(map[string]string{
		"/proc/1/root/etc/resolv.conf": "nameserver 127.0.0.53\n",
	})
	cell := newCellForEtcFilesTest(false)
	if err := r.renderCellEtcResolvConf(cell); err != nil {
		t.Fatalf("render: %v", err)
	}
	got := readCellResolvConf(t, runPath, cell)
	if !strings.Contains(got, "nameserver 1.1.1.1\n") || !strings.Contains(got, "nameserver 8.8.8.8\n") {
		t.Errorf("file = %q, want the default fallback", got)
	}
	out := logs.String()
	if n := strings.Count(out, "level=WARN"); n != 1 {
		t.Fatalf("WARN lines = %d, want 1:\n%s", n, out)
	}
	for _, want := range []string{"/proc/1/root/etc/resolv.conf", "dns.nameservers", "dns.fallbackNameservers"} {
		if !strings.Contains(out, want) {
			t.Errorf("WARN %q lacks %q", out, want)
		}
	}
}

// TestStampCellEtcFilePaths_ResolvConfVolumeOptOut pins the opt-out: a
// container that declares a volume at /etc/resolv.conf gets no managed
// mount; its sibling without the volume does.
func TestStampCellEtcFilePaths_ResolvConfVolumeOptOut(t *testing.T) {
	runPath := t.TempDir()
	r := newProvisionTestExec(t, runPath, false)
	cell := &intmodel.Cell{
		Metadata: intmodel.CellMetadata{Name: "c"},
		Spec: intmodel.CellSpec{
			RealmName: "default", SpaceName: "sp", StackName: "st",
			RootContainerID: "root",
			Containers: []intmodel.ContainerSpec{
				{ID: "root", Root: true},
				{ID: "own", Volumes: []intmodel.VolumeMount{{Source: "/srv/resolv.conf", Target: "/etc/resolv.conf"}}},
				{ID: "plain"},
			},
		},
	}
	r.stampCellEtcFilePathsOnContainers(cell)
	want := utilfs.CellEtcResolvConfPath(runPath, "default", "sp", "st", "c")
	if got := cell.Spec.Containers[1].EtcResolvConfPath; got != "" {
		t.Errorf("opted-out container EtcResolvConfPath = %q, want empty", got)
	}
	for _, i := range []int{0, 2} {
		if got := cell.Spec.Containers[i].EtcResolvConfPath; got != want {
			t.Errorf("%s EtcResolvConfPath = %q, want %q", cell.Spec.Containers[i].ID, got, want)
		}
	}
}
