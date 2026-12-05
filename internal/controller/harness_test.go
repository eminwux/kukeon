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

package controller_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/apply/parser"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// harnessBlueprint is an installed harness Blueprint as kuke team init renders
// it (issue #1731): shared, with the origin it was rendered from.
func harnessBlueprint(name string) v1beta1.CellBlueprintDoc {
	doc := sharedBlueprint(name)
	doc.Metadata.Origin = &v1beta1.CellBlueprintOrigin{
		Source: "kukeon", Path: "team/harnesses/" + name, Commit: strings.Repeat("a", 40), KukeVersion: "v0.0.0-dev",
	}
	return doc
}

// TestHarnessBlueprintWrites: a harness Blueprint is written only through
// ApplyHarnesses, which writes nothing else, and neither kind of Blueprint
// replaces the other (issue #1731). A refused write writes nothing.
func TestHarnessBlueprintWrites(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stored *v1beta1.CellBlueprintDoc
		write  func(*testing.T, *teamStore) error
		want   string
	}{
		{
			name: "applying a document with an origin",
			write: func(t *testing.T, s *teamStore) error {
				_, err := setupTestController(t, s.runner()).ApplyDocuments(
					[]parser.Document{blueprintDocument(harnessBlueprint("codex"))}, "")
				return err
			},
			want: "kuke harness update codex",
		},
		{
			name: "a team carrying one",
			write: func(t *testing.T, s *teamStore) error {
				_, err := setupTestController(t, s.runner()).ApplyDocuments(
					[]parser.Document{blueprintDocument(harnessBlueprint("codex"))}, "alpha")
				return err
			},
			want: "carries metadata.origin",
		},
		{
			name:   "a plain document over an installed harness",
			stored: ptr(harnessBlueprint("codex")),
			write: func(t *testing.T, s *teamStore) error {
				_, err := setupTestController(t, s.runner()).ApplyDocuments(
					[]parser.Document{blueprintDocument(sharedBlueprint("codex"))}, "")
				return err
			},
			want: "is the installed harness codex; change it with kuke harness update codex",
		},
		{
			name:   "a harness over a hand-written Blueprint",
			stored: ptr(sharedBlueprint("codex")),
			write: func(t *testing.T, s *teamStore) error {
				_, err := setupTestController(t, s.runner()).ApplyHarnesses(
					[]parser.Document{blueprintDocument(harnessBlueprint("codex"))})
				return err
			},
			want: "is not a harness Blueprint",
		},
		{
			name: "a harness write carrying another document",
			write: func(t *testing.T, s *teamStore) error {
				_, err := setupTestController(t, s.runner()).ApplyHarnesses([]parser.Document{
					blueprintDocument(harnessBlueprint("codex")), blueprintDocument(sharedBlueprint("other")),
				})
				return err
			},
			want: "carries only CellBlueprints with metadata.origin",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newTeamStore(t)
			if tc.stored != nil {
				store.storeBlueprint(*tc.stored)
			}
			before := store.blueprintNames()
			err := tc.write(t, store)
			if !errors.Is(err, errdefs.ErrHarnessBlueprint) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if after := store.blueprintNames(); !slices.Equal(after, before) || len(store.deleted) != 0 {
				t.Fatalf("a refused write changed the store: %v → %v", before, after)
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

// TestApplyHarnessesInstallsAndReplaces: ApplyHarnesses stores a harness
// Blueprint with its origin, replaces an installed one, and the stored
// origin is what a listing reports.
func TestApplyHarnessesInstallsAndReplaces(t *testing.T) {
	store := newTeamStore(t)
	exec := setupTestController(t, store.runner())
	for _, commit := range []string{strings.Repeat("a", 40), strings.Repeat("b", 40)} {
		doc := harnessBlueprint("codex")
		doc.Metadata.Origin.Commit = commit
		result, err := exec.ApplyHarnesses([]parser.Document{
			blueprintDocument(doc), blueprintDocument(harnessBlueprint("claude")),
		})
		if err != nil || len(failedResources(result)) != 0 ||
			!slices.Equal(store.blueprintNames(), []string{"claude", "codex"}) {
			t.Fatalf("apply harnesses: %v %v %v", err, failedResources(result), store.blueprintNames())
		}
		stored := store.blueprints["default///codex"]
		if stored.Metadata.Origin == nil || stored.Metadata.Origin.Commit != commit ||
			!strings.Contains(string(stored.Document), "commit: "+commit) {
			t.Fatalf("stored origin = %+v\n%s", stored.Metadata.Origin, stored.Document)
		}
	}
}

// TestHarnessBlueprintDeleteAndPrune: an installed harness Blueprint is
// refused deletion while Configs use it, naming them, and goes once none
// does; a team apply that stops using it never prunes it.
func TestHarnessBlueprintDeleteAndPrune(t *testing.T) {
	store := newTeamStore(t)
	exec := setupTestController(t, store.runner())
	store.storeBlueprint(harnessBlueprint("codex"))
	if _, err := exec.ApplyDocuments([]parser.Document{
		configDocument(teamConfig("alpha-dev-codex", "", sharedRef("codex"))),
	}, "alpha"); err != nil {
		t.Fatal(err)
	}
	store.storeConfig(teamConfig("handmade", "", sharedRef("codex")))
	codex := intmodel.CellBlueprint{Metadata: intmodel.CellBlueprintMetadata{Name: "codex", Realm: "default"}}
	_, err := exec.DeleteBlueprint(codex)
	if !errors.Is(err, errdefs.ErrHarnessBlueprint) ||
		!strings.Contains(err.Error(), "configs alpha-dev-codex, handmade use it") {
		t.Fatalf("delete while used: %v", err)
	}
	// The team drops its Config: the harness Blueprint stays installed.
	delete(store.configs, "default/default/default/handmade")
	result, err := exec.ApplyDocuments([]parser.Document{
		blueprintDocument(*blueprintDoc(0, "alpha-other", "default").CellBlueprintDoc),
	}, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if pruned := prunedResources(result); slices.Contains(pruned, "CellBlueprint/codex") ||
		!slices.Contains(store.blueprintNames(), "codex") {
		t.Fatalf("pruned %v, stored %v", pruned, store.blueprintNames())
	}
	if _, err = exec.DeleteBlueprint(codex); err != nil {
		t.Fatalf("delete unused: %v", err)
	}
	if slices.Contains(store.blueprintNames(), "codex") {
		t.Fatal("the unused harness Blueprint was not deleted")
	}
}
