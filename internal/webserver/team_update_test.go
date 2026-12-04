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

package webserver

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/team/initialize"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/config"
)

const (
	updatePath        = "/api/teams/proj/update"
	updatePreviewPath = updatePath + "/preview"
)

// TestTeamUpdatePreviewThenApply is #1849 over HTTP: the preview writes
// nothing and its token applies exactly it; a used or stale token is a 409
// that writes nothing.
func TestTeamUpdatePreviewThenApply(t *testing.T) {
	c, h := teamFixture(t)
	c.putProj(t)
	preview := func(body string) initialize.UpdatePreview {
		t.Helper()
		w := connectorRequest(t, h, http.MethodPost, updatePreviewPath, body)
		if w.Code != http.StatusOK {
			t.Fatalf("preview: %d %s", w.Code, w.Body)
		}
		return decodeBody[initialize.UpdatePreview](t, w)
	}
	// Nothing is recorded: the file is found, and not used until chosen.
	got := preview("{}")
	if got.File.Recorded || got.File.Used || !got.File.Found || got.File.Edited != initialize.EditedUnknown {
		t.Fatalf("file = %+v", got.File)
	}
	for _, doc := range got.Documents {
		if doc.Kind == "Team" {
			t.Fatalf("the file was imported without a choice:\n%s", doc.After)
		}
	}
	got = preview(`{"repositoryFile": true}`)
	if !got.File.Used || got.UpToDate || got.Documents[0].Kind != "Team" ||
		!strings.Contains(got.Documents[0].Before, "name: old") ||
		!strings.Contains(got.Documents[0].After, "name: lead") || got.Token.Result == "" {
		t.Fatalf("preview = %+v", got)
	}
	if c.writes != 0 {
		t.Fatalf("the previews wrote %d times", c.writes)
	}

	apply := func(token initialize.UpdateToken) *httptest.ResponseRecorder {
		t.Helper()
		return connectorRequest(t, h, http.MethodPost, updatePath, jsonBody(t, map[string]any{"token": token}))
	}
	forged := got.Token
	forged.Result = strings.Repeat("0", len(forged.Result))
	w := apply(forged)
	expectError(t, w, w.Body.Bytes(), http.StatusConflict, "out_of_date")
	if c.writes != 0 {
		t.Fatal("a refused update wrote something")
	}
	w = apply(got.Token)
	if w.Code != http.StatusOK {
		t.Fatalf("apply: %d %s", w.Code, w.Body)
	}
	applied := decodeBody[updateResultView](t, w)
	if applied.Result.Team != "proj" || applied.Cells == nil || c.writes != 1 ||
		!strings.Contains(string(c.teams["proj"]), "name: lead") ||
		!strings.Contains(string(c.statuses["proj"]), "used: true") {
		t.Fatalf("applied = %+v\n%s\n%s", applied, c.teams["proj"], c.statuses["proj"])
	}
	w = apply(got.Token)
	expectError(t, w, w.Body.Bytes(), http.StatusConflict, "out_of_date")
	if c.writes != 1 {
		t.Fatal("a used preview was applied again")
	}
}

// TestTeamUpdatePreviewListsAreNeverNull checks the JSON itself, since a
// decoded null and [] look alike in Go: the page reads the length of every
// list, and a null one blanks it.
func TestTeamUpdatePreviewListsAreNeverNull(t *testing.T) {
	c, h := teamFixture(t)
	c.putProj(t)
	for _, body := range []string{"{}", `{"repositoryFile": true}`} {
		w := connectorRequest(t, h, http.MethodPost, updatePreviewPath, body)
		if w.Code != http.StatusOK {
			t.Fatalf("preview %s: %d %s", body, w.Code, w.Body)
		}
		got := decodeBody[map[string]any](t, w)
		for _, field := range []string{
			"sources", "documents", "sharedBlueprints", "missingSecrets", "createSecrets", "notes",
		} {
			if _, ok := got[field].([]any); !ok {
				t.Errorf("preview %s: %s = %v, want a list", body, field, got[field])
			}
		}
	}
}

func TestTeamUpdateRefusals(t *testing.T) {
	c, h := teamFixture(t)
	c.putTeam(t, config.Majordomo())
	c.putProj(t)
	for _, tc := range []struct {
		name, path, body string
		status           int
		code             string
	}{
		{"system team", "/api/teams/kuke/update/preview", "{}", http.StatusConflict, "reserved"},
		{"missing team", "/api/teams/nope/update/preview", "{}", http.StatusNotFound, "not_found"},
		{"no token", updatePath, "{}", http.StatusBadRequest, codeInvalidRequest},
		{
			"not a commit", updatePath,
			`{"token": {"revision": "r", "result": "x", "sources": [{"name": "kukeon", "commit": "--upload-pack=x"}]}}`,
			http.StatusBadRequest, codeInvalidRequest,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := connectorRequest(t, h, http.MethodPost, tc.path, tc.body)
			expectError(t, w, w.Body.Bytes(), tc.status, tc.code)
		})
	}
	// A cross-site form cannot send JSON, so it can neither fetch nor apply.
	for _, path := range []string{updatePath, updatePreviewPath} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "text/plain")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code == http.StatusOK {
			t.Errorf("%s accepted a text/plain body", path)
		}
	}
	if c.writes != 0 {
		t.Fatalf("a refusal wrote %d times", c.writes)
	}
}

// TestNewTeamFormRecordsItsRepositoryFile: the wizard sends the form over the
// draft's declaration. When the draft read the repository's file, the team
// records using it, and what the form changed counts as a local edit. A
// pasted file is no repository file.
func TestNewTeamFormRecordsItsRepositoryFile(t *testing.T) {
	for _, fromRepository := range []bool{true, false} {
		c, h := teamFixture(t)
		w := connectorRequest(t, h, http.MethodPost, "/api/teams/draft",
			jsonBody(t, map[string]any{"name": "proj", "source": teamProjectURL, "branch": "main"}))
		if w.Code != http.StatusOK {
			t.Fatalf("draft: %d %s", w.Code, w.Body)
		}
		draft := decodeBody[draftView](t, w)
		draft.Form.Roles.Items[0].Image = []string{"go"}
		// The test catalog's connectors are not composition's.
		draft.Form.Roles.Items[0].Connectors = nil
		w = connectorRequest(t, h, http.MethodPost, "/api/teams", jsonBody(t, map[string]any{
			"name": "proj", "source": teamProjectURL, "branch": "main",
			"declaration": draft.Declaration, "form": draft.Form, "fromRepository": fromRepository,
		}))
		if w.Code != http.StatusOK {
			t.Fatalf("create: %d %s", w.Code, w.Body)
		}
		var status v1beta1.TeamStatus
		if err := config.DecodeStrict(strings.NewReader(string(c.statuses["proj"])), &status); err != nil {
			t.Fatal(err)
		}
		file := status.RepositoryFile
		if file == nil || file.Used != fromRepository || (file.Imported != nil) != fromRepository {
			t.Fatalf("fromRepository=%v recorded %+v", fromRepository, file)
		}
		if !fromRepository {
			continue
		}
		if file.Imported.Roles[0].Needs != nil {
			t.Fatalf("the form's change is recorded as imported: %+v", file.Imported.Roles[0])
		}
		w = connectorRequest(t, h, http.MethodPost, updatePreviewPath, "{}")
		if preview := decodeBody[initialize.UpdatePreview](t, w); preview.File.Edited != initialize.EditedYes ||
			!preview.File.Used {
			t.Fatalf("file = %+v", preview.File)
		}
	}
}

// TestTeamResultViewReportsDeclaredCells is #1897: the result the browser
// gets lists every declared cell with what the apply did, and carries the
// failure the CLI reports (Outcome.CellsErr) when a declared cell failed, also
// in a team the apply applied alongside.
func TestTeamResultViewReportsDeclaredCells(t *testing.T) {
	cells := []initialize.DeclaredCell{
		{Name: "proj-dev-0", Config: "proj-dev-claude", Action: initialize.DeclaredExists},
		{Name: "proj-dev-1", Config: "proj-dev-claude", Action: initialize.DeclaredFailed, Detail: "connector github"},
	}
	out := initialize.Outcome{
		Plan:   &initialize.Plan{Command: "kuke team update proj"},
		Result: &initialize.Result{Team: "proj", Cells: cells},
	}
	view := newTeamResultView(out)
	if len(view.Cells) != 2 || view.Cells[1].Detail != "connector github" {
		t.Fatalf("cells = %+v", view.Cells)
	}
	if !strings.Contains(view.CellsError, "proj-dev-1") || !strings.Contains(view.CellsError, "kuke team update proj") {
		t.Fatalf("cellsError = %q", view.CellsError)
	}

	out.Result = &initialize.Result{Team: "proj"}
	out.Also = []initialize.Outcome{{Result: &initialize.Result{Team: "base", Cells: cells[1:]}}}
	if view = newTeamResultView(out); !strings.Contains(view.CellsError, "proj-dev-1") {
		t.Fatalf("a failure in a team applied alongside is not reported: %q", view.CellsError)
	}

	out.Also = nil
	view = newTeamResultView(out)
	if view.CellsError != "" || view.Cells == nil {
		t.Fatalf("no declared cell: cellsError = %q, cells = %v (want empty, non-nil)", view.CellsError, view.Cells)
	}
}
