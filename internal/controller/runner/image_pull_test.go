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

//nolint:testpackage // exercises unexported status population and metadata writes against an in-package ctr.Client fake
package runner

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eminwux/kukeon/internal/ctr"
	"github.com/eminwux/kukeon/internal/ctr/ctrtest"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// pullingCell is a cell whose containers are not created yet, with a spec.id
// that differs from its name.
func pullingCell() intmodel.Cell {
	return intmodel.Cell{
		Metadata: intmodel.CellMetadata{Name: "web"},
		Spec: intmodel.CellSpec{
			ID: "web-id", RealmName: "default", SpaceName: "sp", StackName: "st",
			RootContainerID: "root",
			Containers: []intmodel.ContainerSpec{
				{ID: "root", Root: true, CellName: "web"},
				{ID: "app", CellName: "web"},
				{ID: "sidecar", CellName: "web"},
			},
		},
	}
}

func TestPopulateCellContainerStatuses_ImagePull(t *testing.T) {
	started := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	pull := ctr.PullProgress{
		Ref: "docker.io/library/app:1", BytesDone: 171, BytesTotal: 327, LayersDone: 2, LayersTotal: 5,
		BytesPerSecond: 12, StartedAt: started, LastProgress: started.Add(time.Minute),
	}
	pulling := true
	fake := noTaskHost(ctrtest.FakeClient{
		ExistsContainerFn: func(_, _ string) (bool, error) { return false, nil },
		ImagePullStatusFn: func(namespace, id string) (ctr.PullProgress, bool) {
			if !pulling || namespace != "default.kukeon.io" {
				return ctr.PullProgress{}, false
			}
			switch id {
			case "sp_st_web-id_app":
				return pull, true
			case "sp_st_web-id_sidecar":
				return ctr.PullProgress{Ref: "sidecar", Unpacking: true, StartedAt: started}, true
			}
			return ctr.PullProgress{}, false
		},
	})
	r := newDeleteCellTestExec(t, fake)
	seedDeleteCellRealm(t, r, "default")

	cell := pullingCell()
	if err := r.populateCellContainerStatuses(&cell); err != nil {
		t.Fatalf("populateCellContainerStatuses: %v", err)
	}
	if got := cell.Status.Containers[0].ImagePull; got != nil {
		t.Errorf("root: ImagePull = %+v, want nil", got)
	}
	want := v1beta1.ImagePullStatus{
		Ref: pull.Ref, State: v1beta1.ImagePullPulling, BytesDone: 171, BytesTotal: 327,
		LayersDone: 2, LayersTotal: 5, BytesPerSecond: 12,
		StartedAt: pull.StartedAt, LastProgress: pull.LastProgress,
	}
	if got := cell.Status.Containers[1].ImagePull; got == nil || *got != want {
		t.Errorf("app: ImagePull = %+v, want %+v", got, want)
	}
	if got := cell.Status.Containers[2].ImagePull; got == nil || got.State != v1beta1.ImagePullUnpacking {
		t.Errorf("sidecar: ImagePull = %+v, want Unpacking", got)
	}

	// Once the pull ends, the previous status does not bring it back.
	pulling = false
	if err := r.populateCellContainerStatuses(&cell); err != nil {
		t.Fatalf("populateCellContainerStatuses: %v", err)
	}
	for _, c := range cell.Status.Containers {
		if c.ImagePull != nil {
			t.Errorf("%s: ImagePull = %+v after the pull, want nil", c.ID, c.ImagePull)
		}
	}
}

// TestContainerdIDOf pins that a container without a persisted containerd ID
// resolves to the one provisioning gives it, also when spec.id is not the
// cell's name.
func TestContainerdIDOf(t *testing.T) {
	cell := pullingCell()
	cases := []struct {
		name string
		spec intmodel.ContainerSpec
		want string
	}{
		{"persisted", intmodel.ContainerSpec{ID: "app", CellName: "web", ContainerdID: "kept"}, "kept"},
		{"root uses the cell ID", cell.Spec.Containers[0], "sp_st_web-id_root"},
		{"workload uses the cell ID, not its cell name", cell.Spec.Containers[1], "sp_st_web-id_app"},
		{"workload without a cell name", intmodel.ContainerSpec{ID: "app"}, "sp_st_web-id_app"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := containerdIDOf(cell, cell.Spec.ID, c.spec)
			if err != nil || got != c.want {
				t.Errorf("got %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

// TestWriteCellMetadata_DropsImagePull pins that a live pull is never
// persisted, and that the write leaves the caller's cell alone.
func TestWriteCellMetadata_DropsImagePull(t *testing.T) {
	r := newGenerationTestExec(t, t.TempDir())
	cell := seedCell(t, r)
	cell.Status.Containers = []intmodel.ContainerStatus{{
		ID: "app", ImagePull: &v1beta1.ImagePullStatus{Ref: "img", State: v1beta1.ImagePullPulling},
	}}
	if err := r.UpdateCellMetadata(cell); err != nil {
		t.Fatalf("UpdateCellMetadata: %v", err)
	}
	raw, err := os.ReadFile(fs.CellMetadataPath(r.opts.RunPath, "r1", "s1", "st1", "c1"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "imagePull") {
		t.Errorf("metadata holds the pull:\n%s", raw)
	}
	if got := readCell(t, r); len(got.Status.Containers) != 1 || got.Status.Containers[0].ImagePull != nil {
		t.Errorf("read back %+v", got.Status.Containers)
	}
	if cell.Status.Containers[0].ImagePull == nil {
		t.Error("the write cleared the caller's status")
	}
}
