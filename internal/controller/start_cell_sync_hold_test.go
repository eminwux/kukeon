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

// Tests for the sync hold (issue #2003) and for starting a cell whose Config
// cannot be rendered (issue #2007).

package controller_test

import (
	"errors"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/cellconfig"
	"github.com/eminwux/kukeon/internal/controller"
	"github.com/eminwux/kukeon/internal/controller/runner/runnertest"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	ext "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// TestStartCell_SyncHold: a held cell's start skips the lineage reapply on both
// branches of StartCell. The Stopped branch starts the on-disk spec and the
// Error branch recreates from it; the cell keeps its OutOfSync record. Without
// the hold the same start applies the Config as before (issue #2003).
func TestStartCell_SyncHold(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state intmodel.CellState
		held  bool
	}{
		{name: "Stopped held", state: intmodel.CellStateStopped, held: true},
		{name: "Stopped not held", state: intmodel.CellStateStopped},
		{name: "Error held", state: intmodel.CellStateError, held: true},
		{name: "Error not held", state: intmodel.CellStateError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			live := reapplyLineageCell("test-realm", "test-space", "test-stack")
			live.Status.State = tc.state
			if tc.held {
				live.Metadata.Annotations = map[string]string{ext.AnnotationSyncHold: "true"}
			}
			calls := &lineageCalls{}
			f := newLineageStartRunner(t, live, calls, sampleConfigLookup, sampleBlueprintLookup)

			res, err := setupTestController(t, f).StartCell(
				buildTestCell("prod", "test-realm", "test-space", "test-stack"))
			if err != nil {
				t.Fatalf("StartCell: %v", err)
			}
			if !res.Started {
				t.Error("Started = false")
			}

			if !tc.held {
				if len(calls.lookups) == 0 {
					t.Fatal("the lineage Config was not read on a start without a hold")
				}
				assertReapplyRecorded(t, calls)
				return
			}

			if len(calls.lookups) != 0 {
				t.Errorf("a held start read the lineage Config %d times", len(calls.lookups))
			}
			if calls.patches != 0 {
				t.Errorf("a held start patched the cell %d times; want its OutOfSync record kept", calls.patches)
			}
			if len(calls.updated) != 0 {
				t.Errorf("a held start ran UpdateCell %d times", len(calls.updated))
			}
			// The Stopped branch starts the on-disk spec; the Error branch recreates from it.
			ran, other := calls.started, calls.recreated
			if tc.state == intmodel.CellStateError {
				ran, other = calls.recreated, calls.started
			}
			if len(other) != 0 {
				t.Errorf("a held %s start took the other branch too", tc.name)
			}
			if len(ran) != 1 || reapplyContainerImage(ran[0], "main") != "nginx:1.0" {
				t.Fatalf("held start ran %d cells, want one on the on-disk nginx:1.0", len(ran))
			}
			if !res.Cell.Status.OutOfSync || res.Cell.Status.OutOfSyncReason == "" {
				t.Errorf("result status = %+v, want the OutOfSync record kept", res.Cell.Status)
			}
		})
	}
}

// TestStartCell_StoppedRenderFailureStartsOnDiskSpec: a Stopped Config-lineage
// cell whose Config cannot be rendered starts on its on-disk spec. It is not
// recreated and its spec is unchanged (issue #2007). The returned cell carries
// the error of the start's own render, not the one the tick stored (issue
// #2011).
func TestStartCell_StoppedRenderFailureStartsOnDiskSpec(t *testing.T) {
	const renderErr = `config contains unknown repo slot: repo slot "project"`
	live := reapplyLineageCell("test-realm", "test-space", "test-stack")
	live.Status.OutOfSync, live.Status.OutOfSyncReason = false, ""
	live.Status.OutOfSyncError = renderErr
	calls := &lineageCalls{}
	f := newLineageStartRunner(t, live, calls, sampleConfigLookup,
		func(intmodel.CellBlueprint) (intmodel.CellBlueprint, error) {
			return intmodel.CellBlueprint{}, errdefs.ErrBlueprintNotFound
		})

	res, err := setupTestController(t, f).StartCell(
		buildTestCell("prod", "test-realm", "test-space", "test-stack"))
	if err != nil {
		t.Fatalf("StartCell: %v", err)
	}
	if len(calls.recreated) != 0 || len(calls.updated) != 0 {
		t.Errorf("RecreateCell/UpdateCell calls = %d/%d, want none", len(calls.recreated), len(calls.updated))
	}
	if len(calls.started) != 1 {
		t.Fatalf("runner.StartCell calls = %d, want 1", len(calls.started))
	}
	if !reflect.DeepEqual(calls.started[0].Spec.Containers, live.Spec.Containers) {
		t.Errorf("started spec = %+v, want the on-disk %+v", calls.started[0].Spec.Containers, live.Spec.Containers)
	}
	if calls.patches != 0 {
		t.Errorf("PatchCellMetadata calls = %d, want 0", calls.patches)
	}
	if !res.Started || !strings.Contains(res.Cell.Status.OutOfSyncError, `blueprint "web" not found`) {
		t.Errorf(
			"result = started %v status %+v, want started with the start's render error",
			res.Started,
			res.Cell.Status,
		)
	}
}

// TestStartCell_ResultCarriesStartRenderOutcome: the cell StartCell returns
// carries the Unsyncable outcome of the render the start did, on the Stopped
// and the recovery branch, so `kuke start` / `kuke restart` base their notice
// on it (issue #2011). A Config fixed since the last tick drops the stored
// error, one broken since then reports its own, and a held cell, which skips
// the render, keeps the stored field.
func TestStartCell_ResultCarriesStartRenderOutcome(t *testing.T) {
	const stale = `config contains unknown repo slot: repo slot "project"`
	brokenBlueprint := func(intmodel.CellBlueprint) (intmodel.CellBlueprint, error) {
		return intmodel.CellBlueprint{}, errdefs.ErrBlueprintNotFound
	}
	for _, tc := range []struct {
		name         string
		state        intmodel.CellState
		stored       string
		held         bool
		liveImage    string
		getConfig    func(intmodel.CellConfig) (intmodel.CellConfig, error)
		getBlueprint func(intmodel.CellBlueprint) (intmodel.CellBlueprint, error)
		want         string // a substring of the result's OutOfSyncError; "" wants it empty
	}{
		// The render equals the live spec: a pure bounce that patches nothing.
		{
			name: "Stopped, fixed since the tick", state: intmodel.CellStateStopped, stored: stale, liveImage: "nginx:2.0",
			getConfig: sampleConfigLookup, getBlueprint: sampleBlueprintLookup,
		},
		{
			name: "Stopped, fixed and reapplied", state: intmodel.CellStateStopped, stored: stale,
			getConfig: sampleConfigLookup, getBlueprint: sampleBlueprintLookup,
		},
		{
			name: "Stopped, broken since the tick", state: intmodel.CellStateStopped,
			getConfig: sampleConfigLookup, getBlueprint: brokenBlueprint, want: `blueprint "web" not found`,
		},
		{
			name: "Stopped, Config unreadable", state: intmodel.CellStateStopped,
			getConfig: func(intmodel.CellConfig) (intmodel.CellConfig, error) {
				return intmodel.CellConfig{}, errors.New("disk read failed")
			}, getBlueprint: sampleBlueprintLookup, want: `read lineage config "prod": disk read failed`,
		},
		{
			name: "Stopped, Config deleted", state: intmodel.CellStateStopped, stored: stale,
			getConfig: func(intmodel.CellConfig) (intmodel.CellConfig, error) {
				return intmodel.CellConfig{}, errdefs.ErrConfigNotFound
			}, getBlueprint: sampleBlueprintLookup,
		},
		{
			name: "Stopped, held", state: intmodel.CellStateStopped, stored: stale, held: true,
			getConfig: sampleConfigLookup, getBlueprint: sampleBlueprintLookup, want: stale,
		},
		{
			name: "Error, fixed since the tick", state: intmodel.CellStateError, stored: stale, liveImage: "nginx:2.0",
			getConfig: sampleConfigLookup, getBlueprint: sampleBlueprintLookup,
		},
		{
			name: "Error, broken since the tick", state: intmodel.CellStateError,
			getConfig: sampleConfigLookup, getBlueprint: brokenBlueprint, want: `blueprint "web" not found`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			live := reapplyLineageCell("test-realm", "test-space", "test-stack")
			live.Status.State = tc.state
			live.Status.OutOfSyncError = tc.stored
			if tc.liveImage != "" {
				live.Spec.Containers[0].Image = tc.liveImage
			}
			if tc.held {
				live.Metadata.Annotations = map[string]string{ext.AnnotationSyncHold: "true"}
			}
			calls := &lineageCalls{}
			f := newLineageStartRunner(t, live, calls, tc.getConfig, tc.getBlueprint)

			res, err := setupTestController(t, f).StartCell(
				buildTestCell("prod", "test-realm", "test-space", "test-stack"))
			if err != nil {
				t.Fatalf("StartCell: %v", err)
			}
			got := res.Cell.Status.OutOfSyncError
			if tc.want == "" && got != "" {
				t.Errorf("OutOfSyncError = %q, want empty after the start's render", got)
			}
			if tc.want != "" && !strings.Contains(got, tc.want) {
				t.Errorf("OutOfSyncError = %q, want it to contain %q", got, tc.want)
			}
		})
	}
}

// syncHoldStore is a one-cell PatchCellMetadata double: the stored cell, or
// none.
type syncHoldStore struct {
	cell   *intmodel.Cell
	writes int
}

func (s *syncHoldStore) runner(t *testing.T) *fakeRunner {
	t.Helper()
	return newFakeRunnerWithStore(runnertest.Fake{
		PatchCellMetadataFn: func(_ intmodel.Cell, mutate func(*intmodel.Cell) bool) error {
			if s.cell == nil {
				return errdefs.ErrCellNotFound
			}
			fresh := cloneCellForTest(t, *s.cell)
			if mutate(&fresh) {
				s.cell = &fresh
				s.writes++
			}
			return nil
		},
	}, runnertest.FakeStore{})
}

func syncHoldTarget() controller.SyncHoldTarget {
	return controller.SyncHoldTarget{Name: "prod", Realm: "test-realm", Space: "test-space", Stack: "test-stack"}
}

// TestSetSyncHold_SetsAndClearsAnnotation: hold sets kukeon.io/sync-hold and
// unhold removes it; neither changes the cell's state, spec or OutOfSync
// fields, and both are idempotent (issue #2003).
func TestSetSyncHold_SetsAndClearsAnnotation(t *testing.T) {
	live := reapplyLineageCell("test-realm", "test-space", "test-stack")
	live.Metadata.Annotations = map[string]string{ext.AnnotationDisplayName: "Prod"}
	store := &syncHoldStore{cell: &live}
	ctrl := setupTestController(t, store.runner(t))
	// The stored cell round-trips through the external document, as on disk.
	baseline := cloneCellForTest(t, live)

	assertUntouched := func(t *testing.T) {
		t.Helper()
		got := *store.cell
		if !reflect.DeepEqual(got.Status, baseline.Status) || !reflect.DeepEqual(got.Spec, baseline.Spec) ||
			!maps.Equal(got.Metadata.Labels, baseline.Metadata.Labels) {
			t.Errorf("hold changed more than the annotation: %+v", got)
		}
		if got.Metadata.Annotations[ext.AnnotationDisplayName] != "Prod" {
			t.Errorf("annotations = %v, want the display name kept", got.Metadata.Annotations)
		}
	}

	for i, want := range []controller.SetSyncHoldResult{{Held: true, Changed: true}, {Held: true}} {
		res, err := ctrl.SetSyncHold(syncHoldTarget(), true)
		if err != nil {
			t.Fatalf("hold #%d: %v", i+1, err)
		}
		if res != want {
			t.Errorf("hold #%d = %+v, want %+v", i+1, res, want)
		}
		if store.cell.Metadata.Annotations[ext.AnnotationSyncHold] != "true" {
			t.Errorf("annotations = %v, want %s=true", store.cell.Metadata.Annotations, ext.AnnotationSyncHold)
		}
		assertUntouched(t)
	}
	for i, want := range []controller.SetSyncHoldResult{{Changed: true}, {}} {
		res, err := ctrl.SetSyncHold(syncHoldTarget(), false)
		if err != nil {
			t.Fatalf("unhold #%d: %v", i+1, err)
		}
		if res != want {
			t.Errorf("unhold #%d = %+v, want %+v", i+1, res, want)
		}
		if _, ok := store.cell.Metadata.Annotations[ext.AnnotationSyncHold]; ok {
			t.Errorf("annotations = %v, want no %s", store.cell.Metadata.Annotations, ext.AnnotationSyncHold)
		}
		assertUntouched(t)
	}
	if store.writes != 2 {
		t.Errorf("writes = %d, want 2 (the repeated calls write nothing)", store.writes)
	}
}

// TestSetSyncHold_Refusals: a cell without a kukeon.io/config label, or a
// missing cell, fails with a clear error and writes nothing.
func TestSetSyncHold_Refusals(t *testing.T) {
	handBuilt := reapplyLineageCell("test-realm", "test-space", "test-stack")
	delete(handBuilt.Metadata.Labels, cellconfig.LabelConfig)
	for _, tc := range []struct {
		name string
		cell *intmodel.Cell
		want error
	}{
		{name: "no lineage label", cell: &handBuilt, want: errdefs.ErrCellNotFromConfig},
		{name: "missing cell", want: errdefs.ErrCellNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &syncHoldStore{cell: tc.cell}
			_, err := setupTestController(t, store.runner(t)).SetSyncHold(syncHoldTarget(), true)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if store.writes != 0 {
				t.Errorf("writes = %d, want 0", store.writes)
			}
		})
	}
}
