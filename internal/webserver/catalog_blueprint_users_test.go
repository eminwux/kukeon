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
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// TestConfigBlueprints: the route lists every stored Config with its
// Blueprint reference, read from each Config's document since the list is
// metadata-only, and nothing else of the Config (issue #1733).
func TestConfigBlueprints(t *testing.T) {
	for _, tc := range []struct {
		name   string
		client *catalogClient
		status int
		body   string
	}{
		{
			name: "a Config", status: http.StatusOK,
			client: &catalogClient{sources: []v1beta1.CellConfigSource{
				{Name: "agents", URL: "https://example.com/a.git", Target: "/home/user/a"},
			}},
			body: `[{"apiVersion":"v1beta1","kind":"CellConfig","metadata":{"name":"item","realm":"r"},` +
				`"spec":{"blueprint":{"name":"template","realm":"cross-realm"}}}]` + "\n",
		},
		{name: "none", client: &catalogClient{empty: true}, status: http.StatusOK, body: "[]\n"},
		{name: "deleted since the list", client: &catalogClient{missing: true}, status: http.StatusOK, body: "[]\n"},
		{name: "unavailable", client: &catalogClient{err: io.EOF}, status: http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler, err := newHandler("http://localhost:5129", "unix:///test",
				func(context.Context) (kukeonv1.Client, error) { return tc.client, nil })
			if err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet,
				"http://localhost:5129/api/catalog/config-blueprints", nil))
			if w.Code != tc.status || !tc.client.closed {
				t.Fatalf("status=%d closed=%v body=%s", w.Code, tc.client.closed, w.Body)
			}
			if tc.body != "" && w.Body.String() != tc.body {
				t.Fatalf("body = %s, want %s", w.Body, tc.body)
			}
			if strings.Contains(w.Body.String(), "example.com") {
				t.Fatal("the route returned a Config's sources")
			}
		})
	}
}
