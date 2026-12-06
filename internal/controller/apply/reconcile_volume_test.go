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

package apply_test

import (
	"errors"
	"testing"

	"github.com/eminwux/kukeon/internal/controller/apply"
	"github.com/eminwux/kukeon/internal/controller/runner/runnertest"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
)

// volumeFakeRunner satisfies runner.Runner and runner.Store via the embedded
// runnertest.Fake and runnertest.FakeStore and overrides only the methods
// ReconcileVolume exercises: the scope Gets, GetVolume and WriteVolume.
// realmErr/spaceErr/stackErr gate the scope lookups so a test can simulate a
// missing scope; writeCreated drives the create-vs-update branch.
type volumeFakeRunner struct {
	runnertest.Fake
	runnertest.FakeStore

	realmErr error
	spaceErr error
	stackErr error

	writeCreated bool
	writeErr     error
	writeCalled  bool
	wrote        intmodel.Volume

	// stored is the Volume GetVolume returns; nil reads as not found.
	stored *intmodel.Volume
}

func (f *volumeFakeRunner) GetVolume(intmodel.Volume) (intmodel.Volume, error) {
	if f.stored == nil {
		return intmodel.Volume{}, errdefs.ErrVolumeNotFound
	}
	return *f.stored, nil
}

func (f *volumeFakeRunner) GetRealm(realm intmodel.Realm) (intmodel.Realm, error) {
	return realm, f.realmErr
}

func (f *volumeFakeRunner) GetSpace(space intmodel.Space) (intmodel.Space, error) {
	return space, f.spaceErr
}

func (f *volumeFakeRunner) GetStack(stack intmodel.Stack) (intmodel.Stack, error) {
	return stack, f.stackErr
}

func (f *volumeFakeRunner) WriteVolume(volume intmodel.Volume) (bool, error) {
	f.writeCalled = true
	f.wrote = volume
	return f.writeCreated, f.writeErr
}

// TestReconcileVolume_CreateReportsCreated confirms a first apply provisions the
// volume and reports "created".
func TestReconcileVolume_CreateReportsCreated(t *testing.T) {
	f := &volumeFakeRunner{writeCreated: true}
	desired := intmodel.Volume{Metadata: intmodel.VolumeMetadata{Name: "data", Realm: "r1", Space: "s1"}}

	res, err := apply.ReconcileVolume(f, f, desired)
	if err != nil {
		t.Fatalf("ReconcileVolume() error = %v", err)
	}
	if !f.writeCalled {
		t.Errorf("WriteVolume was not called")
	}
	if res.Action != "created" {
		t.Errorf("Action = %q, want created", res.Action)
	}
	if res.Kind != "Volume" {
		t.Errorf("Kind = %q, want Volume", res.Kind)
	}
}

// TestReconcileVolume_ReapplyReportsUpdated confirms a re-apply (WriteVolume
// returns created=false) reports "updated" — the idempotency contract.
func TestReconcileVolume_ReapplyReportsUpdated(t *testing.T) {
	f := &volumeFakeRunner{writeCreated: false}
	desired := intmodel.Volume{Metadata: intmodel.VolumeMetadata{Name: "data", Realm: "r1"}}

	res, err := apply.ReconcileVolume(f, f, desired)
	if err != nil {
		t.Fatalf("ReconcileVolume() error = %v", err)
	}
	if res.Action != "updated" {
		t.Errorf("Action = %q, want updated", res.Action)
	}
}

// TestReconcileVolume_MissingScopeRejected confirms an unreachable scope is an
// apply-time error and WriteVolume is never called — a Volume never auto-creates
// its scope.
func TestReconcileVolume_MissingScopeRejected(t *testing.T) {
	f := &volumeFakeRunner{spaceErr: errdefs.ErrSpaceNotFound}
	desired := intmodel.Volume{Metadata: intmodel.VolumeMetadata{Name: "data", Realm: "r1", Space: "missing"}}

	_, err := apply.ReconcileVolume(f, f, desired)
	if !errors.Is(err, errdefs.ErrVolumeScopeNotFound) {
		t.Fatalf("ReconcileVolume() error = %v, want ErrVolumeScopeNotFound", err)
	}
	if f.writeCalled {
		t.Errorf("WriteVolume must not be called when the scope is missing")
	}
}

// TestReconcileVolume_HostPathImmutable pins issue #1877: re-applying a host
// Volume with the same folder is an update, while changing its folder or
// owner, turning a standalone Volume into a host one, or a host one into a
// standalone one is refused before anything is written.
func TestReconcileVolume_HostPathImmutable(t *testing.T) {
	md := intmodel.VolumeMetadata{Name: "host-agent", Realm: "r1"}
	host := func(path string, uid int) intmodel.Volume {
		return intmodel.Volume{Metadata: md, Spec: intmodel.VolumeSpec{
			ReclaimPolicy: intmodel.ReclaimRetain, Connector: "agent", Method: "manual",
			HostPath: path, HostUID: uid,
		}}
	}
	standalone := intmodel.Volume{Metadata: md}

	same := host("/home/a/.agent", 1000)
	f := &volumeFakeRunner{stored: &same}
	if _, err := apply.ReconcileVolume(f, f, host("/home/a/.agent", 1000)); err != nil || !f.writeCalled {
		t.Errorf("same host Volume: err = %v, written = %v", err, f.writeCalled)
	}

	cases := []struct {
		name    string
		stored  intmodel.Volume
		desired intmodel.Volume
	}{
		{name: "another folder", stored: same, desired: host("/home/b/.agent", 1000)},
		{name: "another owner", stored: same, desired: host("/home/a/.agent", 1001)},
		{name: "standalone to host", stored: standalone, desired: host("/home/a/.agent", 1000)},
		{name: "host to standalone", stored: same, desired: standalone},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stored := tc.stored
			fr := &volumeFakeRunner{stored: &stored}
			_, err := apply.ReconcileVolume(fr, fr, tc.desired)
			if !errors.Is(err, errdefs.ErrVolumeHostImmutable) {
				t.Errorf("err = %v, want ErrVolumeHostImmutable", err)
			}
			if fr.writeCalled {
				t.Errorf("a refused change wrote the volume")
			}
		})
	}
}
