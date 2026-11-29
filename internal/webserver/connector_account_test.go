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

package webserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// fakeGitHub stands in for the GitHub API in every test of the package, so no
// test reaches api.github.com: tokenCanary is the account "octocat" with no
// public email and a primary one; "refused" is answered 401; anything else is
// an account with a public email.
func fakeGitHub() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		switch {
		case token == "refused":
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/user" && strings.HasPrefix(token, tokenCanary):
			_ = json.NewEncoder(w).Encode(map[string]any{"login": "octocat", "id": 583231, "name": "The Octocat"})
		case r.URL.Path == "/user/emails":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"email": "other@example.com", "primary": false, "verified": true},
				{"email": "octocat@example.com", "primary": true, "verified": true},
			})
		case r.URL.Path == "/user":
			_ = json.NewEncoder(w).
				Encode(map[string]any{"login": "dev", "id": 7, "name": "", "email": "dev@example.com"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func TestMain(m *testing.M) {
	github := fakeGitHub()
	defaultGitHubAPI = githubAPI{base: github.URL, client: github.Client()}
	code := m.Run()
	github.Close()
	os.Exit(code)
}

// TestConnectorAccountLookup: the route answers the account a token belongs
// to, never echoes the token, refuses a connector without a lookup, and maps
// GitHub's 401.
func TestConnectorAccountLookup(t *testing.T) {
	handler := connectorHandler(t, devScopes())
	w := connectorRequest(t, handler, http.MethodPost, "/api/connectors/github/account", `{"value":"`+tokenCanary+`"}`)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), tokenCanary) {
		t.Fatalf("status=%d body=%s", w.Code, w.Body)
	}
	got := decodeBody[map[string]string](t, w)
	want := map[string]string{
		"login":       "octocat",
		"name":        "The Octocat",
		"email":       "octocat@example.com",
		"emailSource": "primary",
	}
	for key, value := range want {
		if got[key] != value {
			t.Errorf("%s = %q, want %q (%+v)", key, got[key], value, got)
		}
	}
	w = connectorRequest(t, handler, http.MethodPost, "/api/connectors/github/account", `{"value":"refused"}`)
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "token_refused") {
		t.Errorf("refused: status=%d body=%s", w.Code, w.Body)
	}
	w = connectorRequest(t, handler, http.MethodPost, "/api/connectors/git/account", `{"value":"x"}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("git: status=%d body=%s, want 400", w.Code, w.Body)
	}
}

// TestConnectorTokenRecordsAccount: storing a token records the login it was
// checked against on both identities; a token GitHub refuses is stored without.
func TestConnectorTokenRecordsAccount(t *testing.T) {
	c := devScopes()
	if w, _ := postToken(t, c, tokenBody(tokenCanary, `,"git":{}`)); w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body)
	}
	for _, doc := range c.created {
		if doc.Spec.Identity["kukeon.io/account"] != "octocat" {
			t.Errorf("%s identity = %+v, want the account", doc.Metadata.Name, doc.Spec.Identity)
		}
	}
	refused := devScopes()
	w := connectorRequest(t, connectorHandler(t, refused), http.MethodPost, githubIdentities,
		`{"scope":{"realm":"dev"},"name":"plain","value":"refused"}`)
	if w.Code != http.StatusOK || len(refused.created) != 1 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body)
	}
	if _, ok := refused.created[0].Spec.Identity["kukeon.io/account"]; ok {
		t.Errorf("identity = %+v, want no account for a refused token", refused.created[0].Spec.Identity)
	}
}
