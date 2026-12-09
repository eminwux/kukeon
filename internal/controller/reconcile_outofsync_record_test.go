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

// Tests for issue #2006: a Config-lineage cell is OutOfSync only when the next
// start would change its running workload. Provenance-only drift back-fills the
// render record on the Synced cell, and Config labels are applied in place.

package controller_test

import (
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/cellconfig"
	"github.com/eminwux/kukeon/internal/controller/runner/runnertest"
	"github.com/eminwux/kukeon/internal/ctr"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	ext "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// mutableRender is a render fixture whose Config and Blueprint a test can
// edit between ticks, beside the Realm/Space/Stack state renderScope holds.
type mutableRender struct {
	scope renderScope
	cfg   ext.CellConfigDoc
	bp    ext.CellBlueprintDoc
}

func newMutableRender() *mutableRender {
	return &mutableRender{cfg: renderConfig(), bp: renderBlueprint()}
}

// runner builds the render runner over m, with the tick's list scaffolding.
// A tick must never stop, start, recreate or update the cell: those hooks
// fail the test.
func (m *mutableRender) runner(t *testing.T) *fakeRunner {
	t.Helper()
	noLifecycle := func(verb string) func(intmodel.Cell) (intmodel.Cell, error) {
		return func(c intmodel.Cell) (intmodel.Cell, error) {
			t.Errorf("tick called %s on cell %q", verb, c.Metadata.Name)
			return c, nil
		}
	}
	mock := newFakeRunnerWithStore(runnertest.Fake{
		GetRealmFn: func(r intmodel.Realm) (intmodel.Realm, error) {
			r.Spec.Namespace = "kuke-system.kukeon.io"
			r.Spec.Defaults = m.scope.realmDefaults
			r.Spec.Images = m.scope.images
			r.Metadata.Generation = 3
			return r, nil
		},
		GetSpaceFn: func(s intmodel.Space) (intmodel.Space, error) {
			s.Spec.Defaults = m.scope.spaceDefaults
			return s, nil
		},
		GetStackFn: func(st intmodel.Stack) (intmodel.Stack, error) {
			st.Spec.Defaults = m.scope.stackDefaults
			return st, nil
		},
		GetImageFn: func(_, ref string) (ctr.ImageInfo, error) {
			if m.scope.digest == "" {
				return ctr.ImageInfo{}, errdefs.ErrImageNotFound
			}
			return ctr.ImageInfo{Name: ref, Digest: m.scope.digest}, nil
		},
		GetCellFn: func(intmodel.Cell) (intmodel.Cell, error) {
			return intmodel.Cell{}, errdefs.ErrCellNotFound
		},
		ResolveSpaceCNIConfigPathFn: func(string, string) (string, error) { return "", nil },
		ListRealmsFn: func() ([]intmodel.Realm, error) {
			return []intmodel.Realm{buildTestRealm("kuke-system", "")}, nil
		},
		ListSpacesFn: func(string) ([]intmodel.Space, error) {
			return []intmodel.Space{buildTestSpace("default", "kuke-system")}, nil
		},
		ListStacksFn: func(string, string) ([]intmodel.Stack, error) {
			return []intmodel.Stack{buildTestStack("default", "kuke-system", "default")}, nil
		},
		ReconcileCellFn: passthroughReconcile,
		StartCellFn:     noLifecycle("StartCell"),
		StopCellFn:      noLifecycle("StopCell"),
		RecreateCellFn:  noLifecycle("RecreateCell"),
		UpdateCellFn:    noLifecycle("UpdateCell"),
	}, runnertest.FakeStore{
		GetConfigFn: func(intmodel.CellConfig) (intmodel.CellConfig, error) {
			return configCarrier(t, m.cfg), nil
		},
		GetBlueprintFn: func(intmodel.CellBlueprint) (intmodel.CellBlueprint, error) {
			return blueprintCarrier(t, m.bp), nil
		},
	})
	return mock
}

// render renders the cell from the fixture's current state, as a create
// would persist it.
func (m *mutableRender) render(t *testing.T) intmodel.Cell {
	t.Helper()
	return renderLiveCell(t, setupTestController(t, m.runner(t)))
}

// tick runs one reconcile pass over live and returns the cell it persisted,
// or nil when it wrote nothing.
func (m *mutableRender) tick(t *testing.T, live intmodel.Cell) *intmodel.Cell {
	t.Helper()
	_, captured := runOutOfSyncHarness(t, live, m.runner(t))
	return captured
}

// renderRecord is the part of a cell a provenance-only start records: its
// `kukeon.io/render-*` annotations and its provenance.
func renderRecord(t *testing.T, cell intmodel.Cell) (map[string]string, *intmodel.CellProvenance) {
	t.Helper()
	cell = cloneCellForTest(t, cell)
	annotations := map[string]string{}
	for k, v := range cell.Metadata.Annotations {
		if strings.HasPrefix(k, cellconfig.AnnotationRenderPrefix) {
			annotations[k] = v
		}
	}
	return annotations, cell.Spec.Provenance
}

// assertRecordedRender checks that got is Synced and carries fresh's render
// record, and that a second tick over got writes nothing.
func assertRecordedRender(t *testing.T, m *mutableRender, got *intmodel.Cell, fresh intmodel.Cell) {
	t.Helper()
	if got == nil {
		t.Fatal("the tick wrote nothing; want the render record back-filled")
	}
	if got.Status.OutOfSync || got.Status.OutOfSyncReason != "" || got.Status.OutOfSyncError != "" {
		t.Errorf("status = %+v, want Synced", got.Status)
	}
	gotAnn, gotProv := renderRecord(t, *got)
	wantAnn, wantProv := renderRecord(t, fresh)
	if !maps.Equal(gotAnn, wantAnn) {
		t.Errorf("render annotations = %v, want the fresh render's %v", gotAnn, wantAnn)
	}
	if !reflect.DeepEqual(gotProv, wantProv) {
		t.Errorf("provenance = %+v, want the fresh render's %+v", gotProv, wantProv)
	}
	if again := m.tick(t, *got); again != nil {
		t.Errorf("second tick wrote %+v; want no write", again.Status)
	}
}

// TestReconcileCells_OutOfSync_ProvenanceOnlyEditsStaySynced: an edit that
// moves the render digest but would not change the running workload leaves the
// cell Synced, back-fills its stamps, render-digest and provenance, and a
// second tick writes nothing (issue #2006).
func TestReconcileCells_OutOfSync_ProvenanceOnlyEditsStaySynced(t *testing.T) {
	for _, tc := range []struct {
		name   string
		before func(*mutableRender)
		edit   func(*mutableRender)
	}{
		{
			name: "unused realm default",
			edit: func(m *mutableRender) {
				m.scope.realmDefaults = &intmodel.ScopeDefaults{Values: map[string]string{"UNUSED": "x"}}
			},
		},
		{
			name: "unused space default",
			edit: func(m *mutableRender) {
				m.scope.spaceDefaults = &intmodel.SpaceDefaults{Values: map[string]string{"UNUSED": "x"}}
			},
		},
		{
			name: "unused stack default",
			edit: func(m *mutableRender) {
				m.scope.stackDefaults = &intmodel.ScopeDefaults{Values: map[string]string{"UNUSED": "x"}}
			},
		},
		{
			name: "unused config value",
			edit: func(m *mutableRender) { m.cfg.Spec.Values["UNUSED"] = "x" },
		},
		{
			name: "blueprint requires",
			edit: func(m *mutableRender) { m.bp.Spec.Requires = []string{"git"} },
		},
		{
			name: "no-op blueprint edit after the realm image was pulled",
			before: func(m *mutableRender) {
				m.scope.images = []intmodel.RealmImage{{Name: "agent", Ref: "docker.io/library/agent:1"}}
				m.cfg.Spec.Values["IMAGE"] = "agent"
			},
			edit: func(m *mutableRender) {
				m.scope.digest = "sha256:aaa"
				m.bp.Spec.Parameters[0].Description = "the region"
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newMutableRender()
			if tc.before != nil {
				tc.before(m)
			}
			live := m.render(t)

			tc.edit(m)
			fresh := m.render(t)
			if live.Metadata.Annotations[cellconfig.AnnotationRenderDigest] ==
				fresh.Metadata.Annotations[cellconfig.AnnotationRenderDigest] {
				t.Fatal("the edit left the render digest as it was; the case pins nothing")
			}
			assertRecordedRender(t, m, m.tick(t, live), fresh)
		})
	}
}

// TestReconcileCells_OutOfSync_BackfillsStaleRenderDigest: a Synced cell whose
// stored render-digest differs from the fresh render's, with no other drift,
// gets the fresh digest in one tick (issue #2006).
func TestReconcileCells_OutOfSync_BackfillsStaleRenderDigest(t *testing.T) {
	m := newMutableRender()
	fresh := m.render(t)
	live := cloneCellForTest(t, fresh)
	live.Metadata.Annotations[cellconfig.AnnotationRenderDigest] = "sha256:stale"

	got := m.tick(t, live)
	assertRecordedRender(t, m, got, fresh)
}

// TestReconcileCells_OutOfSync_ConfigLabelsApplyInPlace: a Config label added,
// changed or removed reaches the cell within one tick; the cell stays Synced,
// keeps its `.kukeon.io` labels, and a second tick writes nothing (issue #2006).
func TestReconcileCells_OutOfSync_ConfigLabelsApplyInPlace(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(labels map[string]string)
	}{
		{name: "added", edit: func(l map[string]string) { l["kukeon.io/role"] = "dev" }},
		{name: "changed", edit: func(l map[string]string) { l["kukeon.io/team"] = "blue" }},
		{name: "removed", edit: func(l map[string]string) { delete(l, "tier") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newMutableRender()
			m.cfg.Metadata.Labels = map[string]string{"kukeon.io/team": "red", "tier": "gold"}
			live := m.render(t)
			// The runner stamps controller-managed labels on create.
			live.Metadata.Labels["cell.kukeon.io"] = live.Metadata.Name

			tc.edit(m.cfg.Metadata.Labels)
			fresh := m.render(t)
			want := maps.Clone(fresh.Metadata.Labels)
			want["cell.kukeon.io"] = live.Metadata.Name

			got := m.tick(t, live)
			if got == nil {
				t.Fatal("the tick wrote nothing; want the Config label applied")
			}
			if !maps.Equal(got.Metadata.Labels, want) {
				t.Errorf("labels = %v, want %v", got.Metadata.Labels, want)
			}
			if got.Status.OutOfSync || got.Status.OutOfSyncReason != "" {
				t.Errorf("status = %+v, want Synced", got.Status)
			}
			if again := m.tick(t, *got); again != nil {
				t.Errorf("second tick wrote labels %v status %+v; want no write",
					again.Metadata.Labels, again.Status)
			}
		})
	}
}

// TestReconcileCells_OutOfSync_LabelAndWorkloadChange: an edit that changes a
// Config label and the render applies the label in place and marks the cell
// OutOfSync for the workload change alone (issue #2006).
func TestReconcileCells_OutOfSync_LabelAndWorkloadChange(t *testing.T) {
	m := newMutableRender()
	m.cfg.Metadata.Labels = map[string]string{"kukeon.io/team": "red"}
	live := m.render(t)

	m.cfg.Metadata.Labels["kukeon.io/team"] = "blue"
	m.cfg.Spec.Values["REGION"] = "eu"

	got := m.tick(t, live)
	if got == nil {
		t.Fatal("the tick wrote nothing")
	}
	if got.Metadata.Labels["kukeon.io/team"] != "blue" {
		t.Errorf("team label = %q, want blue applied in place", got.Metadata.Labels["kukeon.io/team"])
	}
	if !got.Status.OutOfSync {
		t.Fatalf("status = %+v, want OutOfSync for the env change", got.Status)
	}
	reason := got.Status.OutOfSyncReason
	if !strings.Contains(reason, "spec differs at containers[main].env") {
		t.Errorf("reason = %q, want the container env path", reason)
	}
	if strings.Contains(reason, "metadata.labels") {
		t.Errorf("reason = %q names metadata.labels", reason)
	}
}

// TestReconcileCells_OutOfSync_RenderChangeKeepsProvenanceReasons: an edit that
// changes the render still lists its provenance reasons plus the spec path.
func TestReconcileCells_OutOfSync_RenderChangeKeepsProvenanceReasons(t *testing.T) {
	m := newMutableRender()
	live := m.render(t)
	m.scope.realmDefaults = &intmodel.ScopeDefaults{Values: map[string]string{"REGION": "eu"}}

	got := m.tick(t, live)
	if got == nil || !got.Status.OutOfSync {
		t.Fatalf("tick = %+v, want OutOfSync", got)
	}
	for _, want := range []string{"values changed", "realm defaults changed", "spec differs at containers[main].env"} {
		if !strings.Contains(got.Status.OutOfSyncReason, want) {
			t.Errorf("reason = %q, want it to contain %q", got.Status.OutOfSyncReason, want)
		}
	}
}

// TestDiffCellFromConfig_ListsNoLabelPath: the web UI's drift diff agrees with
// the drift check, so a Config label edit lists no metadata.labels path and no
// reason (issue #2006).
func TestDiffCellFromConfig_ListsNoLabelPath(t *testing.T) {
	m := newMutableRender()
	m.cfg.Metadata.Labels = map[string]string{"kukeon.io/team": "red"}
	live := m.render(t)
	m.cfg.Metadata.Labels["kukeon.io/team"] = "blue"

	mock := m.runner(t)
	mock.GetCellFn = func(intmodel.Cell) (intmodel.Cell, error) { return live, nil }
	diff, err := setupTestController(t, mock).DiffCellFromConfig(live)
	if err != nil {
		t.Fatalf("DiffCellFromConfig: %v", err)
	}
	for _, p := range diff.Paths {
		if strings.HasPrefix(p, "metadata.labels") {
			t.Errorf("paths = %v, want no metadata.labels", diff.Paths)
		}
	}
	if len(diff.Reasons) != 0 {
		t.Errorf("reasons = %v, want none for a label-only edit", diff.Reasons)
	}
}

// TestReconcileCells_OutOfSync_RenderErrorTextIsStable: a Config that fills
// several slots the Blueprint does not declare yields the same OutOfSyncError
// on every tick, so later ticks write nothing; fixing the Config clears the
// error on the next tick (issue #2007).
func TestReconcileCells_OutOfSync_RenderErrorTextIsStable(t *testing.T) {
	m := newMutableRender()
	live := m.render(t)

	m.cfg.Spec.Repos["role-source"] = ext.CellConfigRepoFill{URL: "git@x:a.git"}
	m.cfg.Spec.Repos["another"] = ext.CellConfigRepoFill{URL: "git@x:b.git"}
	m.cfg.Spec.Repos["zeta"] = ext.CellConfigRepoFill{URL: "git@x:c.git"}

	got := m.tick(t, live)
	if got == nil || got.Status.OutOfSyncError == "" || got.Status.OutOfSync {
		t.Fatalf("tick = %+v, want OutOfSyncError set and OutOfSync false", got)
	}
	if !strings.Contains(got.Status.OutOfSyncError, `repo slot "another"`) {
		t.Errorf("error = %q, want the first undeclared slot by name", got.Status.OutOfSyncError)
	}
	for i := range 10 {
		if again := m.tick(t, *got); again != nil {
			t.Fatalf("tick %d rewrote the error: %q", i+2, again.Status.OutOfSyncError)
		}
	}

	delete(m.cfg.Spec.Repos, "role-source")
	delete(m.cfg.Spec.Repos, "another")
	delete(m.cfg.Spec.Repos, "zeta")
	fixed := m.tick(t, *got)
	if fixed == nil {
		t.Fatal("fixing the Config wrote nothing; want the error cleared")
	}
	if fixed.Status.OutOfSyncError != "" || fixed.Status.OutOfSync {
		t.Errorf("status = %+v, want Synced", fixed.Status)
	}
}
