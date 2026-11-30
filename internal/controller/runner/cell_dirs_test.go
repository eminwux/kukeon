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

//nolint:testpackage // tests drive runner internals with a fake containerd client
package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	containerd "github.com/containerd/containerd/v2/client"
	"github.com/eminwux/kukeon/internal/ctr"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
)

const (
	strayRealm = "default"
	straySpace = "sp"
	strayStack = "st"
)

// startableClient is a fake whose started tasks read back as running.
func startableClient() *recreateCellFakeClient {
	started := map[string]bool{}
	return &recreateCellFakeClient{
		deleteCellFakeClient: &deleteCellFakeClient{
			taskStatusFn: func(_, id string) (containerd.Status, error) {
				if started[id] {
					return containerd.Status{Status: containerd.Running}, nil
				}
				return containerd.Status{}, nil
			},
		},
		startContainerFn: func(_ string, spec ctr.ContainerSpec, _ ctr.TaskSpec) (containerd.Task, error) {
			started[spec.ID] = true
			return recreateCellTask{pid: 4242}, nil
		},
	}
}

// mismatchedCell is a cell as `kuke apply` hands it to the runner when
// metadata.name and spec.id differ: no container names its cell, or one names
// a wrong cell.
func mismatchedCell() intmodel.Cell {
	return intmodel.Cell{
		Metadata: intmodel.CellMetadata{Name: "app1"},
		Spec: intmodel.CellSpec{
			ID: "app1-id", RealmName: strayRealm, SpaceName: straySpace, StackName: strayStack,
			RootContainerID: "root",
			Containers: []intmodel.ContainerSpec{
				{ID: "root", Root: true, HostNetwork: true, Image: "alpine:3.19"},
				{ID: "one", Image: "alpine:3.19"},
				{ID: "two", Image: "alpine:3.19", CellName: "elsewhere"},
			},
		},
	}
}

func strayDir(r *Exec, cell string) string {
	return fs.CellMetadataDir(r.opts.RunPath, strayRealm, straySpace, strayStack, cell)
}

// writeStrayLog writes a container log under the cell directory named cell.
func writeStrayLog(t *testing.T, r *Exec, cell, container string) string {
	t.Helper()
	path := fs.ContainerLogPath(r.opts.RunPath, strayRealm, straySpace, strayStack, cell, container)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("out\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func assertPresence(t *testing.T, path string, want bool) {
	t.Helper()
	_, err := os.Lstat(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if got := err == nil; got != want {
		t.Errorf("%s exists = %v, want %v", path, got, want)
	}
}

// TestCreateThenDeleteCell_IDDiffersFromName is issue #1851: every file of a
// cell goes under its name, its containerd IDs keep using spec.id, and a
// delete leaves neither directory.
func TestCreateThenDeleteCell_IDDiffersFromName(t *testing.T) {
	r := newRecreateCellTestExec(t, startableClient())
	seedDeleteCellRealm(t, r, strayRealm)
	seedRecreateCellSpace(t, r, strayRealm, straySpace)

	created, err := r.CreateCell(mismatchedCell())
	if err != nil {
		t.Fatalf("CreateCell: %v", err)
	}
	for _, c := range created.Spec.Containers {
		if c.CellName != "app1" {
			t.Errorf("container %q: CellName = %q, want the cell's name", c.ID, c.CellName)
		}
		if want := "sp_st_app1-id_" + c.ID; c.ContainerdID != want {
			t.Errorf("container %q: ContainerdID = %q, want %q", c.ID, c.ContainerdID, want)
		}
		if c.Root {
			continue
		}
		log := r.containerLogTaskSpec(c).IO.LogFilePath
		if !strings.HasPrefix(log, strayDir(r, "app1")+string(filepath.Separator)) {
			t.Errorf("container %q logs to %s, outside the cell's directory", c.ID, log)
		}
		if err = os.MkdirAll(filepath.Dir(log), 0o755); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(log, []byte("out\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err = r.DeleteCell(created); err != nil {
		t.Fatalf("DeleteCell: %v", err)
	}
	for _, name := range []string{"app1", "app1-id", "elsewhere"} {
		assertPresence(t, strayDir(r, name), false)
	}
}

// TestRemoveCell_LegacyDirs pins that deleting or purging a cell created
// before issue #1851 removes its own containers' files outside its directory,
// and nothing else.
func TestRemoveCell_LegacyDirs(t *testing.T) {
	ops := map[string]func(*Exec, intmodel.Cell) error{
		"delete": func(r *Exec, c intmodel.Cell) error { return r.DeleteCell(c) },
		"purge": func(r *Exec, c intmodel.Cell) error {
			_, err := r.PurgeCell(c)
			return err
		},
	}
	for name, remove := range ops {
		t.Run(name, func(t *testing.T) {
			r := newRecreateCellTestExec(t, startableClient())
			seedDeleteCellRealm(t, r, strayRealm)
			writePurgeCellConflist(t, r, strayRealm, straySpace)
			cell := mismatchedCell()
			cell.Spec.Containers[1].CellName = "app1-id"
			cell.Spec.Containers = append(cell.Spec.Containers,
				intmodel.ContainerSpec{ID: "three", Image: "alpine:3.19", CellName: "other-cell"},
				intmodel.ContainerSpec{ID: "four", Image: "alpine:3.19", CellName: "../.."},
			)
			for i := range cell.Spec.Containers {
				cell.Spec.Containers[i].ContainerdID = "sp_st_app1-id_" + cell.Spec.Containers[i].ID
			}
			if err := r.UpdateCellMetadata(cell); err != nil {
				t.Fatal(err)
			}
			writeStrayLog(t, r, "app1-id", "one")
			writeStrayLog(t, r, "elsewhere", "two")
			shared := writeStrayLog(t, r, "elsewhere", "of-another-cell")
			// A real cell that has the name another container used.
			seedDeleteCellCell(t, r, strayRealm, straySpace, strayStack, "other-cell")
			otherLog := writeStrayLog(t, r, "other-cell", "three")

			if err := remove(r, cell); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			assertPresence(t, strayDir(r, "app1"), false)
			assertPresence(t, strayDir(r, "app1-id"), false)
			assertPresence(t, filepath.Join(strayDir(r, "elsewhere"), "two"), false)
			assertPresence(t, shared, true)
			assertPresence(t, otherLog, true)
		})
	}
}

// TestRecreateThenDeleteCell_LegacyDirs pins that recreating a cell created
// before issue #1851 removes its old containers' files. The recreate replaces
// the CellName that says where they are, so a later delete can't find them.
// The files of a container that could not be deleted stay.
func TestRecreateThenDeleteCell_LegacyDirs(t *testing.T) {
	const twoID = "sp_st_elsewhere_two"
	for name, deleteErr := range map[string]error{
		"old containers deleted":        nil,
		"an old container stays behind": os.ErrPermission,
	} {
		t.Run(name, func(t *testing.T) {
			fake := startableClient()
			fake.deleteContainerFn = func(_, id string, _ ctr.ContainerDeleteOptions) error {
				if id == twoID {
					return deleteErr
				}
				return nil
			}
			r := newRecreateCellTestExec(t, fake)
			seedDeleteCellRealm(t, r, strayRealm)
			seedRecreateCellSpace(t, r, strayRealm, straySpace)
			legacy := mismatchedCell()
			legacy.Spec.Containers[0].ContainerdID = "sp_st_app1-id_root"
			legacy.Spec.Containers[1].CellName = "app1-id"
			legacy.Spec.Containers[1].ContainerdID = "sp_st_app1-id_one"
			legacy.Spec.Containers[2].ContainerdID = twoID
			if err := r.UpdateCellMetadata(legacy); err != nil {
				t.Fatal(err)
			}
			writeStrayLog(t, r, "app1-id", "one")
			two := writeStrayLog(t, r, "elsewhere", "two")
			shared := writeStrayLog(t, r, "elsewhere", "of-another-cell")

			recreated, err := r.RecreateCell(mismatchedCell())
			if err != nil {
				t.Fatalf("RecreateCell: %v", err)
			}
			assertPresence(t, strayDir(r, "app1-id"), false)
			assertPresence(t, two, deleteErr != nil)
			assertPresence(t, shared, true)

			if err = r.DeleteCell(recreated); err != nil {
				t.Fatalf("DeleteCell: %v", err)
			}
			assertPresence(t, strayDir(r, "app1"), false)
			assertPresence(t, strayDir(r, "app1-id"), false)
			assertPresence(t, two, deleteErr != nil)
			assertPresence(t, shared, true)
		})
	}
}

// TestContainerCellName pins that an existing container keeps the CellName its
// files are under, and a new one uses the cell's name.
func TestContainerCellName(t *testing.T) {
	cell := mismatchedCell()
	if got := containerCellName(cell, &intmodel.ContainerSpec{CellName: "app1-id"}); got != "app1-id" {
		t.Errorf("existing container: %q, want app1-id", got)
	}
	if got := containerCellName(cell, &intmodel.ContainerSpec{}); got != "app1" {
		t.Errorf("existing container without one: %q, want app1", got)
	}
	if got := containerCellName(cell, nil); got != "app1" {
		t.Errorf("new container: %q, want app1", got)
	}
}

// TestDeleteStack_LeftoverContainerFiles pins that container files a deleted
// cell left behind don't block deleting the stack, while anything that may
// belong to a half-deleted cell (issue #905) still does.
func TestDeleteStack_LeftoverContainerFiles(t *testing.T) {
	logOnly := func(t *testing.T, r *Exec) { writeStrayLog(t, r, "app1-id", "one") }
	cases := []struct {
		name    string
		seed    func(t *testing.T, r *Exec)
		live    []string
		listErr error
		removed bool
	}{
		{name: "container files only", seed: logOnly, removed: true},
		{name: "another cell's container is live", seed: logOnly, live: []string{"sp_st_app1_one"}, removed: true},
		{name: "its container is live", seed: logOnly, live: []string{"sp_st_app1-id_one"}},
		{name: "containers cannot be listed", seed: logOnly, listErr: os.ErrPermission},
		{name: "cell hosts file", seed: func(t *testing.T, r *Exec) {
			logOnly(t, r)
			hosts := fs.CellEtcHostsPath(r.opts.RunPath, strayRealm, straySpace, strayStack, "app1-id")
			if err := os.WriteFile(hosts, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "unknown file", seed: func(t *testing.T, r *Exec) {
			path := writeStrayLog(t, r, "app1-id", "one")
			if err := os.WriteFile(filepath.Join(filepath.Dir(path), "notes"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "symlink", seed: func(t *testing.T, r *Exec) {
			target := filepath.Join(t.TempDir(), "target")
			if err := os.MkdirAll(filepath.Join(target, "one", "tty"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, strayDir(r, "app1-id")); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &deleteCellFakeClient{
				listContainersFn: func(string, ...string) ([]containerd.Container, error) {
					var out []containerd.Container
					for _, id := range tc.live {
						out = append(out, stubContainer{id: id})
					}
					return out, tc.listErr
				},
			}
			r := newDeleteCellTestExec(t, fake)
			seedDeleteCellRealm(t, r, strayRealm)
			stackDir := filepath.Dir(seedDeleteStackStack(t, r, strayRealm, straySpace, strayStack))
			tc.seed(t, r)

			err := r.DeleteStack(buildDeleteStackRequest(strayRealm, straySpace, strayStack))
			if (err == nil) != tc.removed {
				t.Fatalf("DeleteStack error = %v, want success %v", err, tc.removed)
			}
			assertPresence(t, stackDir, !tc.removed)
			assertPresence(t, strayDir(r, "app1-id"), !tc.removed)
		})
	}
}
