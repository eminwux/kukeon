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
	"errors"
	"os"
	"testing"
	"time"

	cgroup2 "github.com/containerd/cgroups/v3/cgroup2"
	containerd "github.com/containerd/containerd/v2/client"
	"github.com/eminwux/kukeon/internal/apischeme"
	"github.com/eminwux/kukeon/internal/attachscreen"
	"github.com/eminwux/kukeon/internal/ctr"
	"github.com/eminwux/kukeon/internal/ctr/ctrtest"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

// newCreateStartExec returns a runner whose fake client can create and start
// the cell newCreateStartCell returns.
func newCreateStartExec(t *testing.T, fake *ctrtest.FakeClient) *Exec {
	t.Helper()
	fake.LoadCgroupFn = func(string, string) (*cgroup2.Manager, error) { return &cgroup2.Manager{}, nil }
	r := newRecreateCellTestExec(t, fake)
	seedDeleteCellRealm(t, r, strayRealm)
	seedRecreateCellSpace(t, r, strayRealm, straySpace)
	return r
}

func newCreateStartCell() intmodel.Cell {
	cell := recreateCellHostNetworkCell(strayRealm, straySpace, strayStack, "web", "alpine:3.19")
	cell.Spec.AutoDelete = true
	return cell
}

// assess reads the cell as a waiting `kuke attach` does.
func assess(t *testing.T, r *Exec, cell intmodel.Cell) (intmodel.Cell, attachscreen.Readiness) {
	t.Helper()
	got, err := r.GetCell(cell)
	if err != nil {
		t.Errorf("GetCell: %v", err)
		return intmodel.Cell{}, attachscreen.Refused
	}
	doc, err := apischeme.BuildCellExternalFromInternal(got, apischeme.VersionV1Beta1)
	if err != nil {
		t.Errorf("convert cell: %v", err)
		return intmodel.Cell{}, attachscreen.Refused
	}
	return got, attachscreen.Assess(
		kukeonv1.GetCellResult{Cell: doc, MetadataExists: true, RootContainerTaskRunning: true}, "", false)
}

// TestCreateAndStartCell_PendingUntilStarted is issue #1850: an attach that
// reads a new cell after it is provisioned and before it is Ready keeps
// waiting, also when a reconcile tick that listed the cell mid-create is
// waiting for its lock.
func TestCreateAndStartCell_PendingUntilStarted(t *testing.T) {
	fake := startableClient()
	start := fake.StartContainerFn
	r := newCreateStartExec(t, fake)

	// The container reads back as existing once its task starts. The tick
	// reads this only after it gets the cell's lock.
	exists := false
	fake.ExistsContainerFn = func(string, string) (bool, error) { return exists, nil }

	tickDone := make(chan error, 1)
	reads := 0
	fake.StartContainerFn = func(ns string, spec ctr.ContainerSpec, ts ctr.TaskSpec) (containerd.Task, error) {
		reads++
		got, readiness := assess(t, r, newCreateStartCell())
		if got.Status.State != intmodel.CellStatePending || readiness != attachscreen.Waiting {
			t.Errorf("before the start: state %v, attach %v; want Pending, Waiting", got.Status.State, readiness)
		}
		if got.Status.ReadyObserved || !got.Status.ReadyAt.IsZero() {
			t.Errorf("before the start: ReadyObserved=%v ReadyAt=%v, want false and zero (#1371)",
				got.Status.ReadyObserved, got.Status.ReadyAt)
		}
		go func() {
			_, _, err := r.ReconcileCell(got)
			tickDone <- err
		}()
		select {
		case <-tickDone:
			t.Error("a reconcile tick ran between the create and the start")
		case <-time.After(100 * time.Millisecond):
		}
		exists = true
		return start(ns, spec, ts)
	}

	started, err := r.CreateAndStartCell(newCreateStartCell())
	if err != nil {
		t.Fatalf("CreateAndStartCell: %v", err)
	}
	if reads != 1 {
		t.Fatalf("the cell was read %d times before its start, want 1", reads)
	}
	if started.Status.State != intmodel.CellStateReady || !started.Status.ReadyObserved {
		t.Errorf("started: state %v, ReadyObserved %v; want Ready, true",
			started.Status.State, started.Status.ReadyObserved)
	}
	if err = <-tickDone; err != nil {
		t.Fatalf("ReconcileCell: %v", err)
	}
	got, readiness := assess(t, r, started)
	if got.Status.State != intmodel.CellStateReady || readiness != attachscreen.Attachable {
		t.Errorf("after the tick: state %v, attach %v; want Ready, Attachable", got.Status.State, readiness)
	}
}

// TestCreateCell_CreateOnlyIsStopped pins that a cell created without a start
// is still Stopped, so an attach to it is refused rather than left waiting.
func TestCreateCell_CreateOnlyIsStopped(t *testing.T) {
	r := newCreateStartExec(t, startableClient())
	if _, err := r.CreateCell(newCreateStartCell()); err != nil {
		t.Fatalf("CreateCell: %v", err)
	}
	got, readiness := assess(t, r, newCreateStartCell())
	if got.Status.State != intmodel.CellStateStopped || readiness != attachscreen.Refused {
		t.Errorf("state %v, attach %v; want Stopped, Refused", got.Status.State, readiness)
	}
}

// TestCreateAndStartCell_FailedStartIsNotPending pins that no failed start
// leaves the cell Pending, which an attach would wait on forever.
func TestCreateAndStartCell_FailedStartIsNotPending(t *testing.T) {
	boom := errors.New("task start refused")
	t.Run("while starting", func(t *testing.T) {
		fake := startableClient()
		fake.StartContainerFn = func(string, ctr.ContainerSpec, ctr.TaskSpec) (containerd.Task, error) {
			return nil, boom
		}
		r := newCreateStartExec(t, fake)
		assertFailedStart(t, r, boom, intmodel.CellStateFailed)
	})
	t.Run("before anything is started", func(t *testing.T) {
		fake := startableClient()
		r := newCreateStartExec(t, fake)
		// Provisioning ends by reading the container statuses; the space is
		// unreadable from then on, so the start fails its first checks.
		fake.ExistsContainerFn = func(string, string) (bool, error) {
			cell, err := os.ReadFile(fs.CellMetadataPath(
				r.opts.RunPath, strayRealm, straySpace, strayStack, "web"))
			if err == nil && len(cell) > 0 {
				_ = os.Remove(fs.SpaceMetadataPath(r.opts.RunPath, strayRealm, straySpace))
			}
			return true, nil
		}
		assertFailedStart(t, r, errdefs.ErrSpaceNotFound, intmodel.CellStateStopped)
	})
}

func assertFailedStart(t *testing.T, r *Exec, cause error, want intmodel.CellState) {
	t.Helper()
	_, err := r.CreateAndStartCell(newCreateStartCell())
	if !errors.Is(err, errdefs.ErrStartNewCell) || !errors.Is(err, cause) {
		t.Fatalf("error = %v, want ErrStartNewCell wrapping %v", err, cause)
	}
	got, readiness := assess(t, r, newCreateStartCell())
	if got.Status.State != want || readiness != attachscreen.Refused {
		t.Errorf("state %v, attach %v; want %v, Refused", got.Status.State, readiness, want)
	}
	if got.Status.ReadyObserved || !got.Status.ReadyAt.IsZero() {
		t.Errorf("ReadyObserved=%v ReadyAt=%v, want false and zero (#1371)",
			got.Status.ReadyObserved, got.Status.ReadyAt)
	}
}

// TestInterruptedCreateSettlesStopped pins that a cell a daemon restart left
// Pending becomes Stopped on the next tick or refresh, not Exited: it never
// ran. It is not auto-deleted. One whose workload is running becomes Ready.
func TestInterruptedCreateSettlesStopped(t *testing.T) {
	running := func(string) (containerd.Status, error) {
		return containerd.Status{Status: containerd.Running}, nil
	}
	cases := []struct {
		name       string
		taskStatus func(string) (containerd.Status, error)
		want       intmodel.CellState
	}{
		{"never started", taskNotFound, intmodel.CellStateStopped},
		{"workload running", running, intmodel.CellStateReady},
	}
	ops := map[string]func(*Exec, intmodel.Cell) error{
		"reconcile": func(r *Exec, c intmodel.Cell) error { _, _, err := r.ReconcileCell(c); return err },
		"refresh":   func(r *Exec, c intmodel.Cell) error { _, _, err := r.RefreshCell(c); return err },
	}
	for op, run := range ops {
		for _, tc := range cases {
			t.Run(op+"/"+tc.name, func(t *testing.T) {
				r, cell := durableStoppedFixture(t, false, tc.taskStatus,
					intmodel.CellStatus{State: intmodel.CellStatePending})
				cell.Spec.AutoDelete = true
				persistForTick(t, r, cell)
				if err := run(r, cell); err != nil {
					t.Fatal(err)
				}
				got, err := r.GetCell(cell)
				if err != nil {
					t.Fatalf("GetCell: %v", err)
				}
				if got.Status.State != tc.want {
					t.Errorf("state = %v, want %v", got.Status.State, tc.want)
				}
			})
		}
	}
}
