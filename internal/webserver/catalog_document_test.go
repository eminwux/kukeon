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
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"gopkg.in/yaml.v3"
)

const (
	testBlueprintYAML = `apiVersion: v1beta1
kind: CellBlueprint
metadata:
  name: item
  realm: r
  space: s
  stack: t
spec:
  cell:
    containers:
      - id: work
        image: example/work:v1
`
	testConfigYAML = `apiVersion: v1beta1
kind: CellConfig
metadata:
  name: item
  realm: r
  space: s
  stack: t
spec:
  blueprint:
    name: template
    realm: r
`
	testVolumeYAML = `apiVersion: v1beta1
kind: Volume
metadata:
  name: item
  realm: r
  space: s
  stack: t
spec:
  reclaimPolicy: Retain
`
	testDocumentQuery = "?realm=r&space=s&stack=t"
)

// documentClient is a daemon holding at most one Blueprint, one Config and one
// Volume. It records the documents it is asked to apply.
type documentClient struct {
	kukeonv1.FakeClient

	blueprint *v1beta1.CellBlueprintDoc
	config    *v1beta1.CellConfigDoc
	volume    *v1beta1.VolumeDoc
	getErr    error

	applied  []string
	resource kukeonv1.ApplyResourceResult
	applyErr error
}

func (c *documentClient) Close() error { return nil }

func (c *documentClient) GetBlueprint(
	_ context.Context, doc v1beta1.CellBlueprintDoc,
) (kukeonv1.GetBlueprintResult, error) {
	if c.getErr != nil || c.blueprint == nil || c.blueprint.Metadata.Name != doc.Metadata.Name {
		return kukeonv1.GetBlueprintResult{}, c.getErr
	}
	return kukeonv1.GetBlueprintResult{Blueprint: *c.blueprint, MetadataExists: true}, nil
}

func (c *documentClient) GetConfig(
	_ context.Context, doc v1beta1.CellConfigDoc,
) (kukeonv1.GetConfigResult, error) {
	if c.getErr != nil || c.config == nil || c.config.Metadata.Name != doc.Metadata.Name {
		return kukeonv1.GetConfigResult{}, c.getErr
	}
	return kukeonv1.GetConfigResult{Config: *c.config, MetadataExists: true}, nil
}

func (c *documentClient) GetVolume(
	_ context.Context, doc v1beta1.VolumeDoc,
) (kukeonv1.GetVolumeResult, error) {
	if c.getErr != nil || c.volume == nil || c.volume.Metadata.Name != doc.Metadata.Name {
		return kukeonv1.GetVolumeResult{}, c.getErr
	}
	return kukeonv1.GetVolumeResult{Volume: *c.volume, MetadataExists: true}, nil
}

func (c *documentClient) ApplyDocuments(
	_ context.Context, raw []byte,
) (kukeonv1.ApplyDocumentsResult, error) {
	c.applied = append(c.applied, string(raw))
	if c.applyErr != nil {
		return kukeonv1.ApplyDocumentsResult{}, c.applyErr
	}
	return kukeonv1.ApplyDocumentsResult{Resources: []kukeonv1.ApplyResourceResult{c.resource}}, nil
}

// newDocumentClient stores the three test documents and accepts an apply of kind.
func newDocumentClient(t *testing.T, kind string) *documentClient {
	t.Helper()
	c := &documentClient{
		blueprint: &v1beta1.CellBlueprintDoc{}, config: &v1beta1.CellConfigDoc{}, volume: &v1beta1.VolumeDoc{},
	}
	if err := yaml.Unmarshal([]byte(testBlueprintYAML), c.blueprint); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal([]byte(testConfigYAML), c.config); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal([]byte(testVolumeYAML), c.volume); err != nil {
		t.Fatal(err)
	}
	c.resource = kukeonv1.ApplyResourceResult{
		Kind: string(documentKinds()[kind].kind), Name: "item", Action: "updated",
	}
	return c
}

func documentYAML(kind string) string {
	switch kind {
	case catalogConfigs:
		return testConfigYAML
	case catalogVolumes:
		return testVolumeYAML
	default:
		return testBlueprintYAML
	}
}

func documentBody(t *testing.T, document string) string {
	t.Helper()
	body, err := json.Marshal(catalogDocumentRequest{Document: document})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func serveDocument(
	t *testing.T, c kukeonv1.Client, method, path, body string, edits ...func(*http.Request),
) *httptest.ResponseRecorder {
	t.Helper()
	handler, err := newHandler("http://localhost:5129", "unix:///test",
		func(context.Context) (kukeonv1.Client, error) { return c, nil })
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, "http://localhost:5129/api/catalog/"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", jsonContentType)
	for _, edit := range edits {
		edit(req)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w
}

// wantAPIError checks an error response and returns its message.
func wantAPIError(t *testing.T, w *httptest.ResponseRecorder, status int, code string) string {
	t.Helper()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("status=%d body=%s: %v", w.Code, w.Body, err)
	}
	if w.Code != status || body.Error.Code != code {
		t.Fatalf("got %d %q (%s), want %d %q", w.Code, body.Error.Code, body.Error.Message, status, code)
	}
	return body.Error.Message
}

func TestCatalogDocumentRead(t *testing.T) {
	t.Run("a Blueprint keeps every field", func(t *testing.T) {
		c := newDocumentClient(t, catalogBlueprints)
		empty := ""
		// An explicit empty default is not the same as no default.
		c.blueprint.Spec.Parameters = []v1beta1.CellBlueprintParameter{
			{Name: "EMPTY", Default: &empty},
			{Name: "UNSET"},
		}
		want := *c.blueprint
		// kukeond may leave these out of its answer.
		c.blueprint.APIVersion, c.blueprint.Kind = "", ""
		w := serveDocument(t, c, http.MethodGet, "blueprints/item/document"+testDocumentQuery, "")
		var result catalogDocumentResult
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s err=%v", w.Code, w.Body, err)
		}
		var got v1beta1.CellBlueprintDoc
		if err := yaml.Unmarshal([]byte(result.Document), &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("document = %+v, want %+v", got, want)
		}
	})
	t.Run("a Config has no status", func(t *testing.T) {
		c := newDocumentClient(t, catalogConfigs)
		c.config.Status = &v1beta1.CellConfigStatus{}
		w := serveDocument(t, c, http.MethodGet, "configs/item/document"+testDocumentQuery, "")
		var result catalogDocumentResult
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s err=%v", w.Code, w.Body, err)
		}
		if !strings.Contains(result.Document, "kind: CellConfig") || strings.Contains(result.Document, "status:") {
			t.Fatalf("document = %s", result.Document)
		}
		if c.config.Status == nil {
			t.Fatal("the stored document was changed")
		}
	})
	t.Run("a Volume has its policy and no status", func(t *testing.T) {
		for stored, want := range map[v1beta1.ReclaimPolicy]string{
			"":                    "reclaimPolicy: Delete",
			v1beta1.ReclaimDelete: "reclaimPolicy: Delete",
			v1beta1.ReclaimRetain: "reclaimPolicy: Retain",
		} {
			c := newDocumentClient(t, catalogVolumes)
			// kukeond leaves these out of its answer.
			c.volume.APIVersion, c.volume.Kind = "", ""
			c.volume.Spec = v1beta1.VolumeSpec{ReclaimPolicy: stored, Connector: "demo", LoginMarker: "login.json"}
			c.volume.Status.Login = &v1beta1.LoginStatus{State: v1beta1.LoginStateLoggedIn}
			w := serveDocument(t, c, http.MethodGet, "volumes/item/document"+testDocumentQuery, "")
			var result catalogDocumentResult
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s err=%v", w.Code, w.Body, err)
			}
			for _, line := range []string{
				"apiVersion: v1beta1", "kind: Volume", want, "connector: demo", "loginMarker: login.json",
			} {
				if !strings.Contains(result.Document, line) {
					t.Fatalf("no %q in document %s", line, result.Document)
				}
			}
			if strings.Contains(result.Document, "status:") {
				t.Fatalf("document = %s", result.Document)
			}
		}
	})
	t.Run("missing", func(t *testing.T) {
		w := serveDocument(t, &documentClient{}, http.MethodGet, "configs/item/document"+testDocumentQuery, "")
		wantAPIError(t, w, http.StatusNotFound, "not_found")
	})
	t.Run("Secrets have no document routes", func(t *testing.T) {
		c := newDocumentClient(t, catalogVolumes)
		w := serveDocument(t, c, http.MethodGet, "secrets/item/document"+testDocumentQuery, "")
		if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "document:") {
			t.Fatalf("document: status=%d body=%s", w.Code, w.Body)
		}
		body := documentBody(t, testVolumeYAML)
		w = serveDocument(t, c, http.MethodPost, "secrets/item/apply"+testDocumentQuery, body)
		// The web UI's files are served at "GET /", so the mux answers a POST
		// without a route with 405.
		if w.Code != http.StatusMethodNotAllowed || len(c.applied) != 0 {
			t.Fatalf("apply: status=%d body=%s applied=%q", w.Code, w.Body, c.applied)
		}
	})
}

func TestCatalogDocumentApply(t *testing.T) {
	for _, kind := range []string{catalogBlueprints, catalogConfigs, catalogVolumes} {
		document := documentYAML(kind)
		header, _, _ := strings.Cut(document, "spec:")
		invalidSpec := "spec: {}\n"
		if kind == catalogVolumes {
			invalidSpec = "spec:\n  reclaimPolicy: Keep\n"
		}
		apply := func(t *testing.T, c *documentClient, document string) *httptest.ResponseRecorder {
			t.Helper()
			return serveDocument(t, c, http.MethodPost, kind+"/item/apply"+testDocumentQuery, documentBody(t, document))
		}
		t.Run(kind+"/applies the document", func(t *testing.T) {
			c := newDocumentClient(t, kind)
			c.resource.Changes = []string{"spec"}
			c.resource.Warnings = []string{"shared login"}
			w := apply(t, c, document)
			var got catalogApplyResult
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s err=%v", w.Code, w.Body, err)
			}
			want := catalogApplyResult{
				Name: "item", Scope: [4]string{"r", "s", "t"},
				Action: "updated", Changes: []string{"spec"}, Warnings: []string{"shared login"},
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("result = %+v, want %+v", got, want)
			}
			if len(c.applied) != 1 || c.applied[0] != strings.TrimSpace(document) {
				t.Fatalf("applied = %q", c.applied)
			}
		})

		other := testConfigYAML
		if kind == catalogConfigs {
			other = testBlueprintYAML
		}
		for name, refused := range map[string]string{
			"another kind":      other,
			"another name":      strings.Replace(document, "name: item", "name: other", 1),
			"a padded name":     strings.Replace(document, "name: item", `name: " item "`, 1),
			"another realm":     strings.Replace(document, "realm: r\n", "realm: other\n", 1),
			"another space":     strings.Replace(document, "space: s", "space: other", 1),
			"a shallower scope": strings.Replace(document, "  stack: t\n", "", 1),
			"two documents":     document + "---\n" + document,
			"no document":       "",
			"broken YAML":       "kind: [",
			"an invalid spec":   header + invalidSpec,
		} {
			t.Run(kind+"/refuses "+name, func(t *testing.T) {
				c := newDocumentClient(t, kind)
				wantAPIError(t, apply(t, c, refused), http.StatusBadRequest, codeInvalidRequest)
				if len(c.applied) != 0 {
					t.Fatalf("applied = %q", c.applied)
				}
			})
		}

		t.Run(kind+"/missing entity", func(t *testing.T) {
			c := &documentClient{}
			wantAPIError(t, apply(t, c, document), http.StatusNotFound, "not_found")
			if len(c.applied) != 0 {
				t.Fatalf("applied = %q", c.applied)
			}
		})
		t.Run(kind+"/daemon refusal is verbatim", func(t *testing.T) {
			c := newDocumentClient(t, kind)
			c.resource.Action = applyActionFailed
			c.resource.Error = `config references a blueprint that does not exist: "template" (realm "r")`
			message := wantAPIError(t, apply(t, c, document), http.StatusUnprocessableEntity, "document_refused")
			if message != c.resource.Error {
				t.Fatalf("message = %q, want %q", message, c.resource.Error)
			}
		})
		t.Run(kind+"/daemon refusal without a name is verbatim", func(t *testing.T) {
			c := newDocumentClient(t, kind)
			c.resource.Name = ""
			c.resource.Action = applyActionFailed
			c.resource.Error = "conversion failed: an invalid field"
			message := wantAPIError(t, apply(t, c, document), http.StatusUnprocessableEntity, "document_refused")
			if message != c.resource.Error {
				t.Fatalf("message = %q, want %q", message, c.resource.Error)
			}
		})
		t.Run(kind+"/failed call", func(t *testing.T) {
			c := newDocumentClient(t, kind)
			c.applyErr = errors.New("connection lost")
			if message := wantAPIError(
				t, apply(t, c, document), http.StatusServiceUnavailable, codeUnavailable,
			); message != "connection lost" {
				t.Fatalf("message = %q", message)
			}
		})
		t.Run(kind+"/no result for the document", func(t *testing.T) {
			c := newDocumentClient(t, kind)
			c.resource.Name = "other"
			wantAPIError(t, apply(t, c, document), http.StatusServiceUnavailable, codeUnavailable)
		})
	}
}

func TestCatalogDocumentApplyRefusesTeamConfig(t *testing.T) {
	c := newDocumentClient(t, catalogConfigs)
	c.config.Metadata.Labels = map[string]string{v1beta1.LabelTeam: "web"}
	// The stored label decides, so leaving it out of the edit does not help.
	w := serveDocument(t, c, http.MethodPost, "configs/item/apply"+testDocumentQuery, documentBody(t, testConfigYAML))
	message := wantAPIError(t, w, http.StatusConflict, "team_owned")
	if !strings.Contains(message, `team "web"`) || len(c.applied) != 0 {
		t.Fatalf("message = %q, applied = %q", message, c.applied)
	}
}

func TestCatalogDocumentCreateBlueprint(t *testing.T) {
	create := func(t *testing.T, c *documentClient, document string) *httptest.ResponseRecorder {
		t.Helper()
		return serveDocument(t, c, http.MethodPost, catalogBlueprints, documentBody(t, document))
	}
	t.Run("creates", func(t *testing.T) {
		c := newDocumentClient(t, catalogBlueprints)
		c.blueprint = nil
		c.resource.Action = "created"
		w := create(t, c, testBlueprintYAML)
		var got catalogApplyResult
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s err=%v", w.Code, w.Body, err)
		}
		want := catalogApplyResult{Name: "item", Scope: [4]string{"r", "s", "t"}, Action: "created"}
		if !reflect.DeepEqual(got, want) || len(c.applied) != 1 {
			t.Fatalf("result = %+v, applied = %q", got, c.applied)
		}
	})
	for _, tc := range []struct {
		name, document string
		status         int
		code           string
	}{
		{"a stored name", testBlueprintYAML, http.StatusConflict, "already_exists"},
		{
			"a padded stored name", strings.Replace(testBlueprintYAML, "name: item", `name: " item "`, 1),
			http.StatusBadRequest, codeInvalidRequest,
		},
		{"another kind", testConfigYAML, http.StatusBadRequest, codeInvalidRequest},
		{"two documents", testBlueprintYAML + "---\n" + testBlueprintYAML, http.StatusBadRequest, codeInvalidRequest},
	} {
		t.Run("refuses "+tc.name, func(t *testing.T) {
			c := newDocumentClient(t, catalogBlueprints)
			wantAPIError(t, create(t, c, tc.document), tc.status, tc.code)
			if len(c.applied) != 0 {
				t.Fatalf("applied = %q", c.applied)
			}
		})
	}
	t.Run("a failed read is not a free name", func(t *testing.T) {
		c := newDocumentClient(t, catalogBlueprints)
		c.getErr = errors.New("connection lost")
		wantAPIError(t, create(t, c, testBlueprintYAML), http.StatusServiceUnavailable, codeUnavailable)
		if len(c.applied) != 0 {
			t.Fatalf("applied = %q", c.applied)
		}
	})
	t.Run("Configs are not created here", func(t *testing.T) {
		c := newDocumentClient(t, catalogConfigs)
		w := serveDocument(t, c, http.MethodPost, catalogConfigs, documentBody(t, testConfigYAML))
		if w.Code != http.StatusMethodNotAllowed || len(c.applied) != 0 {
			t.Fatalf("status=%d applied=%q", w.Code, c.applied)
		}
	})
}

func TestCatalogDocumentWriteProtections(t *testing.T) {
	for path, document := range map[string]string{
		"blueprints/item/apply" + testDocumentQuery: testBlueprintYAML,
		"configs/item/apply" + testDocumentQuery:    testConfigYAML,
		"volumes/item/apply" + testDocumentQuery:    testVolumeYAML,
		catalogBlueprints:                           testBlueprintYAML,
	} {
		t.Run(path, func(t *testing.T) {
			c := newDocumentClient(t, catalogBlueprints)
			body := documentBody(t, document)
			w := serveDocument(t, c, http.MethodPost, path, body, func(r *http.Request) {
				r.Header.Set("Origin", "http://evil.example")
			})
			if w.Code != http.StatusForbidden {
				t.Fatalf("foreign Origin = %d", w.Code)
			}
			w = serveDocument(t, c, http.MethodPost, path, body, func(r *http.Request) {
				r.Header.Set("Content-Type", "text/plain")
			})
			wantAPIError(t, w, http.StatusBadRequest, codeInvalidRequest)
			w = serveDocument(t, c, http.MethodPost, path,
				documentBody(t, document+"# "+strings.Repeat("x", maxCatalogDocumentBody)))
			wantAPIError(t, w, http.StatusBadRequest, codeInvalidRequest)
			f := newAuthFixture(t, "http://localhost:5129")
			if resp := f.do(
				f.handler, http.MethodPost, "/api/catalog/"+path, body, nil,
			); resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("without a session = %d", resp.StatusCode)
			}
			if len(c.applied) != 0 {
				t.Fatalf("applied = %q", c.applied)
			}
		})
	}
}
