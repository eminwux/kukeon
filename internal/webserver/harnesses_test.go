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
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/team/initialize"
	"github.com/eminwux/kukeon/internal/util/buildinfo"
)

// TestHarnessUpdateRoutes is #1733's Update of a harness Blueprint: the
// preview writes nothing and names the commit; the update writes; a failure
// reaches the browser verbatim.
func TestHarnessUpdateRoutes(t *testing.T) {
	_, h := teamFixture(t)
	w := connectorRequest(t, h, http.MethodGet, "/api/sources", "")
	if list := decodeBody[sourcesListView](t, w); list.KukeVersion != buildinfo.Version() {
		t.Fatalf("kukeVersion = %q, want %q", list.KukeVersion, buildinfo.Version())
	}

	w = connectorRequest(t, h, http.MethodPost, "/api/harnesses/claude/update/preview", "{}")
	preview := decodeBody[initialize.HarnessUpdate](t, w)
	if w.Code != http.StatusOK || preview.Name != "claude" || preview.Written || preview.After == nil ||
		preview.Users == nil {
		t.Fatalf("preview: %d %s", w.Code, w.Body)
	}
	w = connectorRequest(t, h, http.MethodPost, "/api/harnesses/claude/update", `{"ref":""}`)
	if done := decodeBody[initialize.HarnessUpdate](t, w); w.Code != http.StatusOK || !done.Written {
		t.Fatalf("update: %d %s", w.Code, w.Body)
	}

	w = connectorRequest(t, h, http.MethodPost, "/api/harnesses/claude/update", `{"ref":"-x"}`)
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), `--ref \"-x\": name a branch`) {
		t.Fatalf("bad ref: %d %s", w.Code, w.Body)
	}
	w = connectorRequest(t, h, http.MethodPost, "/api/harnesses/nope/update/preview", "{}")
	if w.Code == http.StatusOK || !strings.Contains(w.Body.String(), "nope") {
		t.Fatalf("not installed: %d %s", w.Code, w.Body)
	}
	w = connectorRequest(t, h, http.MethodPost, "/api/harnesses/claude/update", `{"other":1}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("unknown field: %d %s", w.Code, w.Body)
	}
}
