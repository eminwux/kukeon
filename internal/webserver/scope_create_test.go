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
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"gopkg.in/yaml.v3"
)

const (
	testRealmYAML = `apiVersion: v1beta1
kind: Realm
metadata:
  name: r
  labels:
    owner: ops
spec:
  namespace: r.kukeon.io
  registryCredentials:
    - serverAddress: ghcr.io
      secretRef:
        name: ghcr
        realm: r
`
	testSpaceYAML = `apiVersion: v1beta1
kind: Space
metadata:
  name: s
  labels: {}
spec:
  realmId: r
  network:
    egress:
      default: deny
      allow:
        - host: example.com
          ports: [443]
`
	testStackYAML = `apiVersion: v1beta1
kind: Stack
metadata:
  name: t
  labels: {}
spec:
  id: t
  realmId: r
  spaceId: s
`
)

// scopeClient is a daemon holding scopes by their parentScope path. It records
// the documents it is asked to create and apply.
type scopeClient struct {
	kukeonv1.FakeClient

	realms map[string]v1beta1.RealmDoc
	spaces map[string]v1beta1.SpaceDoc
	stacks map[string]v1beta1.StackDoc
	getErr error

	created   []any
	createErr error
	// creating, when set, runs inside a create call.
	creating func()

	applied  []string
	resource kukeonv1.ApplyResourceResult
}

func (c *scopeClient) Close() error { return nil }

func (c *scopeClient) GetRealm(_ context.Context, doc v1beta1.RealmDoc) (kukeonv1.GetRealmResult, error) {
	stored, ok := c.realms[doc.Metadata.Name]
	return kukeonv1.GetRealmResult{Realm: stored, MetadataExists: ok}, c.getErr
}

func (c *scopeClient) GetSpace(_ context.Context, doc v1beta1.SpaceDoc) (kukeonv1.GetSpaceResult, error) {
	stored, ok := c.spaces[doc.Spec.RealmID+"/"+doc.Metadata.Name]
	return kukeonv1.GetSpaceResult{Space: stored, MetadataExists: ok}, c.getErr
}

func (c *scopeClient) GetStack(_ context.Context, doc v1beta1.StackDoc) (kukeonv1.GetStackResult, error) {
	stored, ok := c.stacks[doc.Spec.RealmID+"/"+doc.Spec.SpaceID+"/"+doc.Metadata.Name]
	return kukeonv1.GetStackResult{Stack: stored, MetadataExists: ok}, c.getErr
}

func (c *scopeClient) create(doc any) (bool, error) {
	c.created = append(c.created, doc)
	if c.creating != nil {
		c.creating()
	}
	return c.createErr == nil, c.createErr
}

func (c *scopeClient) CreateRealm(_ context.Context, doc v1beta1.RealmDoc) (kukeonv1.CreateRealmResult, error) {
	created, err := c.create(doc)
	return kukeonv1.CreateRealmResult{Realm: doc, Created: created}, err
}

func (c *scopeClient) CreateSpace(_ context.Context, doc v1beta1.SpaceDoc) (kukeonv1.CreateSpaceResult, error) {
	created, err := c.create(doc)
	return kukeonv1.CreateSpaceResult{Space: doc, Created: created}, err
}

func (c *scopeClient) CreateStack(_ context.Context, doc v1beta1.StackDoc) (kukeonv1.CreateStackResult, error) {
	created, err := c.create(doc)
	return kukeonv1.CreateStackResult{Stack: doc, Created: created}, err
}

func (c *scopeClient) ApplyDocuments(_ context.Context, raw []byte) (kukeonv1.ApplyDocumentsResult, error) {
	c.applied = append(c.applied, string(raw))
	return kukeonv1.ApplyDocumentsResult{Resources: []kukeonv1.ApplyResourceResult{c.resource}}, nil
}

// newScopeClient stores Realm r, Space r/s and Stack r/s/t.
func newScopeClient(t *testing.T) *scopeClient {
	t.Helper()
	var (
		realm v1beta1.RealmDoc
		space v1beta1.SpaceDoc
		stack v1beta1.StackDoc
	)
	for document, out := range map[string]any{
		testRealmYAML: &realm, testSpaceYAML: &space, testStackYAML: &stack,
	} {
		if err := yaml.Unmarshal([]byte(document), out); err != nil {
			t.Fatal(err)
		}
	}
	return &scopeClient{
		realms: map[string]v1beta1.RealmDoc{"r": realm},
		spaces: map[string]v1beta1.SpaceDoc{"r/s": space},
		stacks: map[string]v1beta1.StackDoc{"r/s/t": stack},
	}
}

func scopeHandler(t *testing.T, c kukeonv1.Client) http.Handler {
	t.Helper()
	handler, err := newHandler("http://localhost:5129", "unix:///test",
		func(context.Context) (kukeonv1.Client, error) { return c, nil })
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

func serveScope(
	t *testing.T, handler http.Handler, method, path, body string, edits ...func(*http.Request),
) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "http://localhost:5129"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", jsonContentType)
	for _, edit := range edits {
		edit(req)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w
}

func TestScopeCreate(t *testing.T) {
	for _, tc := range []struct {
		name, path, body string
		scope            []string
		want             any
	}{
		{
			"realm", "/api/realms", `{"name":"new"}`,
			[]string{"new"},
			v1beta1.RealmDoc{Metadata: v1beta1.RealmMetadata{Name: "new"}},
		},
		{
			"realm with a namespace", "/api/realms", `{"name":"new","namespace":"new.example"}`,
			[]string{"new"},
			v1beta1.RealmDoc{
				Metadata: v1beta1.RealmMetadata{Name: "new"},
				Spec:     v1beta1.RealmSpec{Namespace: "new.example"},
			},
		},
		{
			"space", "/api/realms/r/spaces", `{"name":"new"}`,
			[]string{"r", "new"},
			v1beta1.SpaceDoc{
				Metadata: v1beta1.SpaceMetadata{Name: "new"},
				Spec:     v1beta1.SpaceSpec{RealmID: "r"},
			},
		},
		{
			"stack", "/api/realms/r/spaces/s/stacks", `{"name":"new"}`,
			[]string{"r", "s", "new"},
			v1beta1.StackDoc{
				Metadata: v1beta1.StackMetadata{Name: "new"},
				Spec:     v1beta1.StackSpec{ID: "new", RealmID: "r", SpaceID: "s"},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newScopeClient(t)
			w := serveScope(t, scopeHandler(t, c), http.MethodPost, tc.path, tc.body)
			var got scopeCreateResult
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s err=%v", w.Code, w.Body, err)
			}
			if want := (scopeCreateResult{Scope: tc.scope, Created: true}); !reflect.DeepEqual(got, want) {
				t.Fatalf("result = %+v, want %+v", got, want)
			}
			if !reflect.DeepEqual(c.created, []any{tc.want}) {
				t.Fatalf("created = %+v, want %+v", c.created, tc.want)
			}
		})
	}
}

func TestScopeCreateRefusals(t *testing.T) {
	const spaces, stacks = "/api/realms/r/spaces", "/api/realms/r/spaces/s/stacks"
	for _, tc := range []struct {
		name, path, body string
		status           int
		code             string
	}{
		{"duplicate realm", "/api/realms", `{"name":"r"}`, http.StatusConflict, "already_exists"},
		{"duplicate space", spaces, `{"name":"s"}`, http.StatusConflict, "already_exists"},
		{"duplicate stack", stacks, `{"name":"t"}`, http.StatusConflict, "already_exists"},
		{"space without its realm", "/api/realms/gone/spaces", `{"name":"new"}`, http.StatusNotFound, "not_found"},
		{
			"stack without its realm", "/api/realms/gone/spaces/s/stacks", `{"name":"new"}`,
			http.StatusNotFound, "not_found",
		},
		{
			"stack without its space", "/api/realms/r/spaces/gone/stacks", `{"name":"new"}`,
			http.StatusNotFound, "not_found",
		},
		{"no realm name", "/api/realms", `{}`, http.StatusBadRequest, codeInvalidRequest},
		{"unsafe realm name", "/api/realms", `{"name":"../r"}`, http.StatusBadRequest, codeInvalidRequest},
		{"unsafe space name", spaces, `{"name":"a/b"}`, http.StatusBadRequest, codeInvalidRequest},
		{"unsafe stack name", stacks, `{"name":".."}`, http.StatusBadRequest, codeInvalidRequest},
		{"dotted name", stacks, `{"name":"cgroup.procs"}`, http.StatusBadRequest, codeInvalidRequest},
		{"padded name", spaces, `{"name":" s "}`, http.StatusBadRequest, codeInvalidRequest},
		{"unsafe parent", "/api/realms/..%2Fr/spaces", `{"name":"new"}`, http.StatusBadRequest, codeInvalidRequest},
		{"unknown field", spaces, `{"name":"new","namespace":"x"}`, http.StatusBadRequest, codeInvalidRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newScopeClient(t)
			wantAPIError(t, serveScope(t, scopeHandler(t, c), http.MethodPost, tc.path, tc.body), tc.status, tc.code)
			if len(c.created) != 0 {
				t.Fatalf("created = %+v", c.created)
			}
		})
	}
	t.Run("a failed read is not a free name", func(t *testing.T) {
		c := newScopeClient(t)
		c.getErr = errors.New("connection lost")
		w := serveScope(t, scopeHandler(t, c), http.MethodPost, "/api/realms", `{"name":"new"}`)
		wantAPIError(t, w, http.StatusServiceUnavailable, codeUnavailable)
		if len(c.created) != 0 {
			t.Fatalf("created = %+v", c.created)
		}
	})
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{errdefs.ErrRealmNamespaceInUse, http.StatusConflict, "in_use"},
		{errdefs.ErrInvalidRealmNamespace, http.StatusBadRequest, codeInvalidRequest},
	} {
		t.Run(tc.err.Error(), func(t *testing.T) {
			c := newScopeClient(t)
			// As it comes off the daemon's socket.
			c.createErr = kukeonv1.FromAPIError(kukeonv1.ToAPIError(fmt.Errorf("%w: detail", tc.err)))
			w := serveScope(t, scopeHandler(t, c), http.MethodPost, "/api/realms", `{"name":"new","namespace":"x"}`)
			if message := wantAPIError(t, w, tc.status, tc.code); message != tc.err.Error()+": detail" {
				t.Fatalf("message = %q", message)
			}
		})
	}
}

// A create holds its own scope's lock: the parent cannot be removed and the
// name cannot be created twice meanwhile, and a sibling can be created.
func TestScopeCreateLocksOutParentRemoval(t *testing.T) {
	c := newScopeClient(t)
	handler := scopeHandler(t, c)
	c.creating = func() {
		c.creating = nil
		for _, blocked := range []struct{ path, body string }{
			{"/api/realms/r/purge", ""},
			{"/api/realms/r/delete", ""},
			{"/api/realms/r/spaces", `{"name":"new"}`},
			{"/api/realms/r/apply", documentBody(t, testRealmYAML)},
		} {
			w := postParent(handler, blocked.path, blocked.body)
			wantAPIError(t, w, http.StatusConflict, "operation_in_progress")
		}
		if w := postParent(handler, "/api/realms/r/spaces", `{"name":"sibling"}`); w.Code != http.StatusOK {
			t.Errorf("sibling: status=%d body=%s", w.Code, w.Body)
		}
	}
	if w := postParent(handler, "/api/realms/r/spaces", `{"name":"new"}`); w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body)
	}
	if len(c.created) != 2 || len(c.applied) != 0 {
		t.Fatalf("created = %+v, applied = %q", c.created, c.applied)
	}
	// The lock is released after the create.
	if w := postParent(handler, "/api/realms/r/spaces", `{"name":"new"}`); w.Code != http.StatusOK {
		t.Fatalf("after release: status=%d body=%s", w.Code, w.Body)
	}
}

// scopeDocumentCases are the three kinds' document routes and documents.
func scopeDocumentCases() []struct {
	path, document, kind, name string
	scope                      [4]string
} {
	return []struct {
		path, document, kind, name string
		scope                      [4]string
	}{
		{"/api/realms/r", testRealmYAML, "Realm", "r", [4]string{}},
		{"/api/realms/r/spaces/s", testSpaceYAML, "Space", "s", [4]string{"r"}},
		{"/api/realms/r/spaces/s/stacks/t", testStackYAML, "Stack", "t", [4]string{"r", "s"}},
	}
}

func TestScopeDocumentRead(t *testing.T) {
	for _, tc := range scopeDocumentCases() {
		t.Run(tc.kind, func(t *testing.T) {
			c := newScopeClient(t)
			// kukeond may leave the header out, and it owns the rest.
			realm, space, stack := c.realms["r"], c.spaces["r/s"], c.stacks["r/s/t"]
			realm.APIVersion, realm.Kind = "", ""
			space.APIVersion, space.Kind = "", ""
			stack.APIVersion, stack.Kind = "", ""
			realm.Metadata.Generation, space.Metadata.Generation, stack.Metadata.Generation = 3, 3, 3
			realm.Status.CgroupPath, space.Status.CgroupPath, stack.Status.CgroupPath = "/c", "/c", "/c"
			c.realms["r"], c.spaces["r/s"], c.stacks["r/s/t"] = realm, space, stack

			w := serveScope(t, scopeHandler(t, c), http.MethodGet, tc.path+"/document", "")
			var result catalogDocumentResult
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s err=%v", w.Code, w.Body, err)
			}
			var got, want map[string]any
			if err := yaml.Unmarshal([]byte(result.Document), &got); err != nil {
				t.Fatal(err)
			}
			if err := yaml.Unmarshal([]byte(tc.document), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("document = %s\nwant %s", result.Document, tc.document)
			}
		})
		t.Run(tc.kind+" missing", func(t *testing.T) {
			w := serveScope(t, scopeHandler(t, &scopeClient{}), http.MethodGet, tc.path+"/document", "")
			wantAPIError(t, w, http.StatusNotFound, "not_found")
		})
	}
}

func TestScopeDocumentApply(t *testing.T) {
	for _, tc := range scopeDocumentCases() {
		newClient := func(t *testing.T) *scopeClient {
			t.Helper()
			c := newScopeClient(t)
			c.resource = kukeonv1.ApplyResourceResult{Kind: tc.kind, Name: tc.name, Action: "updated"}
			return c
		}
		apply := func(t *testing.T, c *scopeClient, document string) *httptest.ResponseRecorder {
			t.Helper()
			return serveScope(t, scopeHandler(t, c), http.MethodPost, tc.path+"/apply", documentBody(t, document))
		}
		t.Run(tc.kind+"/applies the document", func(t *testing.T) {
			c := newClient(t)
			c.resource.Changes = []string{"metadata.labels"}
			w := apply(t, c, tc.document)
			var got catalogApplyResult
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s err=%v", w.Code, w.Body, err)
			}
			want := catalogApplyResult{
				Name: tc.name, Scope: tc.scope, Action: "updated", Changes: []string{"metadata.labels"},
			}
			if !reflect.DeepEqual(got, want) || len(c.applied) != 1 ||
				c.applied[0] != strings.TrimSpace(tc.document) {
				t.Fatalf("result = %+v, applied = %q", got, c.applied)
			}
		})

		refused := map[string]string{
			"another name":  strings.Replace(tc.document, "  name: "+tc.name+"\n", "  name: other\n", 1),
			"another kind":  testVolumeYAML,
			"two documents": tc.document + "---\n" + tc.document,
		}
		if tc.scope[0] != "" {
			refused["another realm"] = strings.Replace(tc.document, "realmId: r", "realmId: other", 1)
		}
		if tc.scope[1] != "" {
			refused["another space"] = strings.Replace(tc.document, "spaceId: s", "spaceId: other", 1)
		}
		for name, document := range refused {
			t.Run(tc.kind+"/refuses "+name, func(t *testing.T) {
				c := newClient(t)
				wantAPIError(t, apply(t, c, document), http.StatusBadRequest, codeInvalidRequest)
				if len(c.applied) != 0 {
					t.Fatalf("applied = %q", c.applied)
				}
			})
		}

		// Apply would create the scope and its parents.
		t.Run(tc.kind+"/missing", func(t *testing.T) {
			c := &scopeClient{}
			wantAPIError(t, apply(t, c, tc.document), http.StatusNotFound, "not_found")
			if len(c.applied) != 0 {
				t.Fatalf("applied = %q", c.applied)
			}
		})
		t.Run(tc.kind+"/daemon refusal is verbatim", func(t *testing.T) {
			c := newClient(t)
			c.resource.Action = applyActionFailed
			c.resource.Error = `it has breaking changes: [spec.namespace]. Delete it and recreate it with the new spec`
			// kukeond leaves the name out when it cannot convert the document.
			for _, name := range []string{tc.name, ""} {
				c.resource.Name = name
				message := wantAPIError(t, apply(t, c, tc.document), http.StatusUnprocessableEntity, "document_refused")
				if message != c.resource.Error {
					t.Fatalf("name %q: message = %q, want %q", name, message, c.resource.Error)
				}
			}
		})
	}
}

func TestScopeWriteProtections(t *testing.T) {
	writes := map[string]string{
		"/api/realms":                   `{"name":"new"}`,
		"/api/realms/r/spaces":          `{"name":"new"}`,
		"/api/realms/r/spaces/s/stacks": `{"name":"new"}`,
	}
	for _, tc := range scopeDocumentCases() {
		writes[tc.path+"/apply"] = documentBody(t, tc.document)
	}
	for path, body := range writes {
		t.Run(path, func(t *testing.T) {
			c := newScopeClient(t)
			handler := scopeHandler(t, c)
			w := serveScope(t, handler, http.MethodPost, path, body, func(r *http.Request) {
				r.Header.Set("Origin", "http://evil.example")
			})
			if w.Code != http.StatusForbidden {
				t.Fatalf("foreign Origin = %d", w.Code)
			}
			w = serveScope(t, handler, http.MethodPost, path, body, func(r *http.Request) {
				r.Header.Set("Content-Type", "text/plain")
			})
			wantAPIError(t, w, http.StatusBadRequest, codeInvalidRequest)
			f := newAuthFixture(t, "http://localhost:5129")
			if resp := f.do(f.handler, http.MethodPost, path, body, nil); resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("without a session = %d", resp.StatusCode)
			}
			if len(c.created) != 0 || len(c.applied) != 0 {
				t.Fatalf("created = %+v, applied = %q", c.created, c.applied)
			}
		})
	}
}
