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
	"fmt"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/controller/apply"
	"github.com/eminwux/kukeon/internal/controller/runner"
	"github.com/eminwux/kukeon/internal/controller/runner/runnertest"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
)

// failedRetryFakeRunner serves a stored cell and records the lifecycle calls
// ReconcileCell makes when it retries a failed bring-up (#1839). After
// DeleteCell the cell is gone (GetCell is not called again on that path), and
// CreateCell fails with createErr when set, the way a still-missing Secret
// makes it fail.
type failedRetryFakeRunner struct {
	runnertest.Fake

	stored    intmodel.Cell
	createErr error
	startErr  error

	calls []string
}

func (f *failedRetryFakeRunner) GetRealm(realm intmodel.Realm) (intmodel.Realm, error) {
	return realm, nil
}

func (f *failedRetryFakeRunner) GetSpace(space intmodel.Space) (intmodel.Space, error) {
	return space, nil
}

func (f *failedRetryFakeRunner) GetStack(stack intmodel.Stack) (intmodel.Stack, error) {
	return stack, nil
}

func (f *failedRetryFakeRunner) GetCell(_ intmodel.Cell) (intmodel.Cell, error) {
	return f.stored, nil
}

func (f *failedRetryFakeRunner) DeleteCell(_ intmodel.Cell) error {
	f.calls = append(f.calls, "DeleteCell")
	return nil
}

func (f *failedRetryFakeRunner) CreateCell(cell intmodel.Cell) (intmodel.Cell, error) {
	f.calls = append(f.calls, "CreateCell")
	if f.createErr != nil {
		return intmodel.Cell{}, f.createErr
	}
	cell.Status.State = intmodel.CellStateStopped
	return cell, nil
}

// CreateAndStartCell runs the fake's two steps as the real runner does.
func (f *failedRetryFakeRunner) CreateAndStartCell(cell intmodel.Cell) (intmodel.Cell, error) {
	created, err := f.CreateCell(cell)
	if err != nil {
		return intmodel.Cell{}, err
	}
	created.Spec.RuntimeEnv = cell.Spec.RuntimeEnv
	started, err := f.StartCell(created)
	if err != nil {
		return intmodel.Cell{}, fmt.Errorf("%w: %w", errdefs.ErrStartNewCell, err)
	}
	return started, nil
}

func (f *failedRetryFakeRunner) StartCell(cell intmodel.Cell) (intmodel.Cell, error) {
	f.calls = append(f.calls, "StartCell")
	if f.startErr != nil {
		return intmodel.Cell{}, f.startErr
	}
	cell.Status.State = intmodel.CellStateReady
	cell.Status.Reason = ""
	cell.Status.Message = ""
	return cell, nil
}

func (f *failedRetryFakeRunner) UpdateCellMetadata(_ intmodel.Cell) error {
	return nil
}

func failedRetryCell(reason string) (intmodel.Cell, intmodel.Cell) {
	desired := intmodel.Cell{
		Metadata: intmodel.CellMetadata{Name: "smoke"},
		Spec: intmodel.CellSpec{
			RealmName: "default",
			SpaceName: "default",
			StackName: "default",
			Containers: []intmodel.ContainerSpec{
				{ID: "root", Root: true, Image: "busybox:latest"},
			},
		},
	}
	actual := desired
	actual.Status.State = intmodel.CellStateFailed
	actual.Status.Reason = reason
	actual.Status.Message = `secret "token" not found`
	return desired, actual
}

// TestReconcileCell_CreateCellFailed_RetriesOnReapply is #1839's repro: a
// cell whose CreateCell failed (a secretRef that did not resolve yet) is
// stored Failed / CreateCellFailed. Once the cause is fixed, re-applying the
// unchanged spec deletes the half-provisioned cell and creates and starts it
// again, so apply reports `updated` and the cell is Ready.
func TestReconcileCell_CreateCellFailed_RetriesOnReapply(t *testing.T) {
	desired, actual := failedRetryCell(runner.ReasonCreateCellFailed)
	r := &failedRetryFakeRunner{stored: actual}

	result, err := apply.ReconcileCell(r, desired)
	if err != nil {
		t.Fatalf("ReconcileCell returned unexpected error: %v", err)
	}

	if got, want := strings.Join(r.calls, ","), "DeleteCell,CreateCell,StartCell"; got != want {
		t.Errorf("runner calls = %q, want %q", got, want)
	}
	if result.Action != "updated" {
		t.Errorf("result.Action = %q, want %q", result.Action, "updated")
	}
	cell, ok := result.Resource.(intmodel.Cell)
	if !ok {
		t.Fatalf("result.Resource is %T, want intmodel.Cell", result.Resource)
	}
	if cell.Status.State != intmodel.CellStateReady {
		t.Errorf("cell state = %v, want Ready", cell.Status.State)
	}
	if joined := strings.Join(result.Changes, "\n"); !strings.Contains(joined, "CreateCellFailed: cell re-created") {
		t.Errorf("result.Changes = %q, want it to name the re-create", joined)
	}
}

// TestReconcileCell_CreateCellFailed_DeterministicFaultStillFails pins the
// other half of #1839's AC: when the fault is still there the retry fails
// again and apply exits non-zero with the new cause, not `unchanged`.
func TestReconcileCell_CreateCellFailed_DeterministicFaultStillFails(t *testing.T) {
	desired, actual := failedRetryCell(runner.ReasonCreateCellFailed)
	cause := errors.New(`secret "token" not found`)
	r := &failedRetryFakeRunner{stored: actual, createErr: cause}

	_, err := apply.ReconcileCell(r, desired)
	if err == nil {
		t.Fatal("expected an error when the retried CreateCell fails again, got nil")
	}
	if !errors.Is(err, cause) {
		t.Errorf("error = %v, want it to wrap the retry's cause", err)
	}
	if !strings.Contains(err.Error(), "CreateCellFailed") {
		t.Errorf("error = %v, want it to name the CreateCellFailed retry", err)
	}
	if got, want := strings.Join(r.calls, ","), "DeleteCell,CreateCell"; got != want {
		t.Errorf("runner calls = %q, want %q", got, want)
	}
}

// TestReconcileCell_StartCellFailed_RestartsOnReapply covers the other
// bring-up reason: the cell was fully provisioned, so the retry is StartCell
// alone, as for a Stopped cell. Nothing is deleted.
func TestReconcileCell_StartCellFailed_RestartsOnReapply(t *testing.T) {
	desired, actual := failedRetryCell(runner.ReasonStartCellFailed)
	r := &failedRetryFakeRunner{stored: actual}

	result, err := apply.ReconcileCell(r, desired)
	if err != nil {
		t.Fatalf("ReconcileCell returned unexpected error: %v", err)
	}
	if got, want := strings.Join(r.calls, ","), "StartCell"; got != want {
		t.Errorf("runner calls = %q, want %q", got, want)
	}
	if result.Action != "updated" {
		t.Errorf("result.Action = %q, want %q", result.Action, "updated")
	}
}

// TestReconcileCell_StartCellFailed_DeterministicFaultStillFails: a StartCell
// that fails again surfaces its error.
func TestReconcileCell_StartCellFailed_DeterministicFaultStillFails(t *testing.T) {
	desired, actual := failedRetryCell(runner.ReasonStartCellFailed)
	cause := errors.New("image pull failed")
	r := &failedRetryFakeRunner{stored: actual, startErr: cause}

	_, err := apply.ReconcileCell(r, desired)
	if !errors.Is(err, cause) {
		t.Fatalf("error = %v, want it to wrap the retry's cause", err)
	}
}

// TestReconcileCell_StickyFailures_NotRetried: Failed with any other reason
// (here a workload exit) and Error (a workload crash, #1267) are not kukeon
// bring-up faults. Apply does not touch the cell and still fails with
// ErrCellReconcileFailed.
func TestReconcileCell_StickyFailures_NotRetried(t *testing.T) {
	cases := []struct {
		name   string
		state  intmodel.CellState
		reason string
	}{
		{name: "failed-other-reason", state: intmodel.CellStateFailed, reason: "WorkloadFailed"},
		{name: "failed-no-reason", state: intmodel.CellStateFailed, reason: ""},
		{name: "error-create-reason", state: intmodel.CellStateError, reason: runner.ReasonCreateCellFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			desired, actual := failedRetryCell(tc.reason)
			actual.Status.State = tc.state
			r := &failedRetryFakeRunner{stored: actual}

			_, err := apply.ReconcileCell(r, desired)
			if !errors.Is(err, errdefs.ErrCellReconcileFailed) {
				t.Fatalf("error = %v, want ErrCellReconcileFailed", err)
			}
			if len(r.calls) != 0 {
				t.Errorf("runner calls = %v, want none", r.calls)
			}
		})
	}
}
