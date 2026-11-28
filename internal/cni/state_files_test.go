// Copyright 2026 Emiliano Spinella (eminwux)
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

package cni_test

import (
	"os"
	"path/filepath"
	"testing"

	cni "github.com/eminwux/kukeon/internal/cni"
	"github.com/eminwux/kukeon/internal/util/fs"
)

// TestWriteSpaceNetworkConfig_ReplacesThroughTempFile: the conflist is written
// to a temp file and renamed over the previous one (issue #1720), so a crash
// mid-write never leaves a truncated conflist. A rewrite therefore replaces
// the file's inode (os.WriteFile would truncate it in place), keeps mode 0600
// and leaves no temp file behind. fs.ReplaceFileAtomic's own test shows a
// failed write leaves the previous file intact.
func TestWriteSpaceNetworkConfig_ReplacesThroughTempFile(t *testing.T) {
	runPath := t.TempDir()
	conf, err := fs.SpaceNetworkConfigPath(runPath, "default", "web")
	if err != nil {
		t.Fatal(err)
	}
	if err = cni.WriteSpaceNetworkConfig(conf, "default-web", "10.88.1.0/24"); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(conf)
	if err != nil {
		t.Fatal(err)
	}
	if err = cni.WriteSpaceNetworkConfig(conf, "default-web", "10.88.2.0/24"); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(conf)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(before, after) {
		t.Error("rewrite kept the conflist's inode: it was written in place, not renamed over")
	}
	if after.Mode().Perm() != 0o600 {
		t.Errorf("conflist mode = %v, want 0600", after.Mode().Perm())
	}
	var mgr cni.Manager
	if subnet, readErr := mgr.ReadSubnetCIDR(conf); readErr != nil || subnet != "10.88.2.0/24" {
		t.Errorf("conflist subnet = %q, %v; want 10.88.2.0/24", subnet, readErr)
	}
	assertOnlyEntries(t, filepath.Dir(conf), filepath.Base(conf))
}

// TestSubnetAllocator_WritesStateThroughTempFile: the allocator's state file
// is written through a temp file (issue #1720): after an allocation the space
// directory holds only _network.json, mode 0600, and a temp file a crash left
// behind is neither read as state nor in the way.
func TestSubnetAllocator_WritesStateThroughTempFile(t *testing.T) {
	runPath := t.TempDir()
	a, err := cni.NewSubnetAllocator(runPath, "10.88.0.0/16", 24)
	if err != nil {
		t.Fatal(err)
	}
	spaceDir := fs.SpaceMetadataDir(runPath, "default", "web")
	if err = os.MkdirAll(spaceDir, 0o750); err != nil {
		t.Fatal(err)
	}
	leftover := filepath.Join(spaceDir, cni.SubnetStateFileName+".1.tmp")
	if err = os.WriteFile(leftover, []byte(`{"version":"v1","subnetCIDR":"10.88.0.0/24"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	subnet, err := a.Allocate("default", "web")
	if err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	if subnet != "10.88.0.0/24" {
		t.Errorf("Allocate = %s, want 10.88.0.0/24: a leftover temp file must not hold a subnet", subnet)
	}
	if err = os.Remove(leftover); err != nil {
		t.Fatal(err)
	}
	state := fs.SpaceSubnetStatePath(runPath, "default", "web")
	info, err := os.Stat(state)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("state file = %v, %v; want mode 0600", info, err)
	}
	assertOnlyEntries(t, spaceDir, filepath.Base(state))
}

func assertOnlyEntries(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if len(got) != len(want) {
		t.Fatalf("entries of %s = %v, want %v", dir, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("entries of %s = %v, want %v", dir, got, want)
		}
	}
}
