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

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/eminwux/kukeon/internal/cni"
	"github.com/eminwux/kukeon/internal/ctr/ctrtest"
	"github.com/eminwux/kukeon/internal/util/fs"
)

// TestEnsureSpace_RecoversHalfProvisionedSpace reproduces the document a
// first provisionNewSpace leaves behind when it fails after its first
// persist (e.g. applySpaceEgressPolicy without iptables): generation 1, an
// empty Spec.CNIConfigPath and an empty Status.CgroupPath, while the conflist
// and the cgroup already exist. EnsureSpace must converge it in one call
// instead of reverting CNIConfigPath and then failing with ErrStaleResource.
func TestEnsureSpace_RecoversHalfProvisionedSpace(t *testing.T) {
	fake := noTaskHost(ctrtest.FakeClient{
		ExistsNamespaceFn: func(string) (bool, error) { return true, nil },
	})
	r := newHealthTestExec(t, fake)
	r.cniConf = &cni.Conf{
		CniConfigDir: filepath.Join(r.opts.RunPath, "cni", "config"),
		CniCacheDir:  filepath.Join(r.opts.RunPath, "cni", "cache"),
		CniBinDir:    filepath.Join(r.opts.RunPath, "cni", "bin"),
	}
	r.subnetAllocator = cni.NewDefaultSubnetAllocator(r.opts.RunPath)
	enforcer := &recordingEnforcer{}
	r.netPolicy = enforcer

	spacePath := fs.SpaceMetadataPath(r.opts.RunPath, healthTestRealm, healthTestSpace)
	for _, dir := range []string{
		filepath.Dir(fs.RealmMetadataPath(r.opts.RunPath, healthTestRealm)),
		filepath.Dir(spacePath),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	if err := r.UpdateRealmMetadata(healthRealm()); err != nil {
		t.Fatalf("seed realm: %v", err)
	}

	// provisionNewSpace's first persist, then the conflist it writes; the
	// cgroup "exists" because the fake's LoadCgroup succeeds.
	if err := r.UpdateSpaceMetadata(healthSpace()); err != nil {
		t.Fatalf("seed space: %v", err)
	}
	confPath, err := r.createSpaceCNIConfig(healthSpace())
	if err != nil {
		t.Fatalf("createSpaceCNIConfig: %v", err)
	}

	seeded, err := r.readSpaceInternal(spacePath)
	if err != nil {
		t.Fatalf("read seeded space: %v", err)
	}
	if seeded.Metadata.Generation != 1 || seeded.Spec.CNIConfigPath != "" || seeded.Status.CgroupPath != "" {
		t.Fatalf("precondition: seeded generation=%d cniConfigPath=%q cgroupPath=%q, want 1/empty/empty",
			seeded.Metadata.Generation, seeded.Spec.CNIConfigPath, seeded.Status.CgroupPath)
	}

	if _, err = r.EnsureSpace(seeded); err != nil {
		t.Fatalf("EnsureSpace on a half-provisioned space: %v", err)
	}

	got, err := r.readSpaceInternal(spacePath)
	if err != nil {
		t.Fatalf("read space after ensure: %v", err)
	}
	if got.Spec.CNIConfigPath != confPath {
		t.Errorf("on-disk CNIConfigPath = %q, want %q", got.Spec.CNIConfigPath, confPath)
	}
	if got.Status.CgroupPath == "" {
		t.Error("on-disk CgroupPath is empty after ensure, want it set")
	}
	if !got.Status.CgroupReady {
		t.Error("on-disk CgroupReady = false after ensure, want true")
	}
	if got.Metadata.Generation != seeded.Metadata.Generation+1 {
		t.Errorf("generation = %d after ensure, want %d (advanced exactly once)",
			got.Metadata.Generation, seeded.Metadata.Generation+1)
	}
	if !slices.Equal(enforcer.applied, []string{healthTestRealm + "/" + healthTestSpace}) {
		t.Errorf("applied egress = %v, want one apply for the space", enforcer.applied)
	}

	// A second pass on the converged document changes nothing in the spec.
	if _, err = r.EnsureSpace(got); err != nil {
		t.Fatalf("second EnsureSpace: %v", err)
	}
	again, err := r.readSpaceInternal(spacePath)
	if err != nil {
		t.Fatalf("read space after second ensure: %v", err)
	}
	if again.Metadata.Generation != got.Metadata.Generation || again.Spec.CNIConfigPath != confPath {
		t.Errorf("second ensure: generation=%d cniConfigPath=%q, want %d/%q",
			again.Metadata.Generation, again.Spec.CNIConfigPath, got.Metadata.Generation, confPath)
	}
}
