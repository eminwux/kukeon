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

//nolint:testpackage // drives the unexported start path against a fake containerd client
package runner

import (
	"errors"
	"testing"

	containerd "github.com/containerd/containerd/v2/client"
	"github.com/eminwux/kukeon/internal/ctr"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
)

// hostStartFakeClient reports a container as absent until the start creates
// it, then as present, so StartCell takes the fresh-create path for the
// workload and volumePostCreateChown finds it. It records the deletes.
type hostStartFakeClient struct {
	*recreateCellFakeClient

	created map[string]bool
	deleted []string
}

func (c *hostStartFakeClient) CreateContainerFromSpec(
	_ string, spec intmodel.ContainerSpec, _ []ctr.RegistryCredentials, _ ...ctr.BuildOption,
) (containerd.Container, error) {
	c.created[spec.ContainerdID] = true
	return stubLabeledContainer{id: spec.ContainerdID}, nil
}

func (c *hostStartFakeClient) GetContainer(_, id string) (containerd.Container, error) {
	if c.created[id] {
		return stubLabeledContainer{id: id}, nil
	}
	return nil, errdefs.ErrContainerNotFound
}

func (c *hostStartFakeClient) DeleteContainer(_, id string, _ ctr.ContainerDeleteOptions) error {
	c.deleted = append(c.deleted, id)
	delete(c.created, id)
	return nil
}

var _ ctr.Client = (*hostStartFakeClient)(nil)

// TestStartCell_RemovesContainerRefusedByHostVolume: a workload container a
// start creates and a host Volume then refuses (here: the cell runs as root,
// issue #1877) is removed, as on the create path, and the start fails with
// ErrVolumeHostUID.
func TestStartCell_RemovesContainerRefusedByHostVolume(t *testing.T) {
	const (
		realm = "default"
		space = "default"
		stack = "default"
		cell  = "web"
	)
	fake := &hostStartFakeClient{
		recreateCellFakeClient: &recreateCellFakeClient{
			deleteCellFakeClient: &deleteCellFakeClient{},
			startContainerFn: func(string, ctr.ContainerSpec, ctr.TaskSpec) (containerd.Task, error) {
				return recreateCellTask{pid: 4242}, nil
			},
		},
		created: map[string]bool{},
	}
	r := newRecreateCellTestExec(t, fake.recreateCellFakeClient)
	r.ctrClient = fake
	seedDeleteCellRealm(t, r, realm)
	seedRecreateCellSpace(t, r, realm, space)

	host := newHostFolder(t)
	if _, err := r.WriteVolume(hostVolume(intmodel.VolumeMetadata{Name: "host-agent", Realm: realm},
		host.dir)); err != nil {
		t.Fatal(err)
	}

	_, desired, _, workloadID := recreateCellMultiContainerCell(t, realm, space, stack, cell, "alpine", "alpine")
	desired.Spec.Containers[1].Volumes = []intmodel.VolumeMount{{
		Kind: intmodel.VolumeKindVolume, Source: "host-agent", Target: "/home/u/.agent",
	}}
	desired.Spec.Containers[1].RealmName = realm
	if err := r.UpdateCellMetadata(desired); err != nil {
		t.Fatalf("seed cell: %v", err)
	}

	_, err := r.StartCell(desired)
	if !errors.Is(err, errdefs.ErrVolumeHostUID) {
		t.Fatalf("StartCell err = %v, want ErrVolumeHostUID", err)
	}
	removed := false
	for _, id := range fake.deleted {
		if id == workloadID {
			removed = true
		}
	}
	if !removed || fake.created[workloadID] {
		t.Errorf("refused workload container %q was kept; deleted = %v", workloadID, fake.deleted)
	}
	host.assertUntouched(t)
}
