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
	"errors"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// shellClient stands in for kukeond behind New Shell (issue #1917): the
// shell harness Blueprint is stored, and a create answers with a cell of the
// requested name that carries the request's ID, or another client's.
type shellClient struct {
	*agentClient

	noBlueprint  bool
	otherRequest string
	taken        bool
}

func (c *shellClient) GetCell(_ context.Context, doc v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
	if !c.taken {
		return kukeonv1.GetCellResult{}, errdefs.ErrCellNotFound
	}
	return kukeonv1.GetCellResult{Cell: doc, MetadataExists: true}, nil
}

func newShellClient() *shellClient { return &shellClient{agentClient: newAgentClient()} }

func (c *shellClient) GetBlueprint(
	_ context.Context, doc v1beta1.CellBlueprintDoc,
) (kukeonv1.GetBlueprintResult, error) {
	if c.noBlueprint || doc.Metadata.Name != "shell" || doc.Metadata.Realm != "default" {
		return kukeonv1.GetBlueprintResult{}, nil
	}
	return kukeonv1.GetBlueprintResult{MetadataExists: true, Blueprint: v1beta1.CellBlueprintDoc{
		Metadata: doc.Metadata,
		Spec: v1beta1.CellBlueprintSpec{Cell: v1beta1.BlueprintCellSpec{Containers: []v1beta1.BlueprintContainer{
			{ID: "shell", Attachable: true, Sources: &v1beta1.BlueprintSources{Root: "/home/user"}},
		}}},
	}}, nil
}

func (c *shellClient) CreateCellFromConfig(
	_ context.Context, req kukeonv1.CellFromConfigRequest,
) (kukeonv1.CreateCellFromConfigResult, error) {
	c.cells = append(c.cells, req)
	id := req.CreateRequest
	if c.otherRequest != "" {
		id = c.otherRequest
	}
	return kukeonv1.CreateCellFromConfigResult{
		CreateCellResult: kukeonv1.CreateCellResult{Created: true, Cell: v1beta1.CellDoc{
			Metadata: v1beta1.CellMetadata{
				Name: req.Name, Annotations: map[string]string{v1beta1.AnnotationCreateRequest: id},
			},
			Spec: v1beta1.CellSpec{RealmID: req.Config.Realm, SpaceID: req.Config.Space, StackID: req.Config.Stack},
		}},
	}, nil
}

func shellHandler(t *testing.T, c *shellClient) http.Handler {
	t.Helper()
	handler, err := newHandler("http://localhost:5129", "test",
		func(context.Context) (kukeonv1.Client, error) { return c, nil })
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

func shellBody() map[string]any {
	return map[string]any{
		"image": "docker.io/library/debian:stable-slim", "command": "/bin/bash", "name": "debian-1",
		"realm": "default", "space": "default", "stack": "default", "createRequest": "1a2b",
	}
}

func TestCreateShellHappyPath(t *testing.T) {
	c := newShellClient()
	w := postCreate(t, shellHandler(t, c), "/api/shells", shellBody())
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var got struct {
		Config agentRef        `json:"config"`
		Cell   v1beta1.CellDoc `json:"cell"`
	}
	decodeAgentBody(t, w, &got)
	if !regexp.MustCompile(`^shell-[0-9a-f]{6}$`).MatchString(got.Config.Name) ||
		got.Config.Annotations[v1beta1.AnnotationDisplayName] != "debian-1" {
		t.Fatalf("config = %+v", got.Config)
	}
	stored := c.configs[got.Config.Name]
	if stored.Spec.Blueprint.Name != "shell" || stored.Spec.Values["IMAGE"] != "docker.io/library/debian:stable-slim" ||
		stored.Spec.Values["COMMAND"] != "/bin/bash" {
		t.Fatalf("stored config = %+v", stored)
	}
	if got.Cell.Metadata.Name != "debian-1" || got.Cell.Spec.StackID != "default" ||
		got.Cell.Metadata.Annotations[v1beta1.AnnotationCreateRequest] != "1a2b" {
		t.Fatalf("cell = %+v", got.Cell)
	}
	if len(c.cells) != 1 || c.cells[0].Name != "debian-1" || c.cells[0].CreateRequest != "1a2b" || len(c.started) != 1 {
		t.Fatalf("cell requests %+v, starts %d", c.cells, len(c.started))
	}
}

func TestCreateShellRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(map[string]any, *shellClient)
		status int
		code   string
	}{
		"no request ID": {
			func(b map[string]any, _ *shellClient) { delete(b, "createRequest") },
			http.StatusBadRequest, codeInvalidRequest,
		},
		"bad request ID": {
			func(b map[string]any, _ *shellClient) { b["createRequest"] = "a b" },
			http.StatusBadRequest, codeInvalidRequest,
		},
		"no image":       {func(b map[string]any, _ *shellClient) { b["image"] = "" }, http.StatusBadRequest, codeInvalidRequest},
		"bad name":       {func(b map[string]any, _ *shellClient) { b["name"] = "Debian" }, http.StatusBadRequest, codeInvalidRequest},
		"unknown field":  {func(b map[string]any, _ *shellClient) { b["team"] = "x" }, http.StatusBadRequest, codeInvalidRequest},
		"unknown source": {func(b map[string]any, _ *shellClient) { b["sources"] = []string{"sbsh"} }, http.StatusNotFound, "not_found"},
		"no blueprint":   {func(_ map[string]any, c *shellClient) { c.noBlueprint = true }, http.StatusNotFound, "not_found"},
		"taken name":     {func(_ map[string]any, c *shellClient) { c.taken = true }, http.StatusConflict, "already_exists"},
	} {
		t.Run(name, func(t *testing.T) {
			c := newShellClient()
			body := shellBody()
			tc.change(body, c)
			w := postCreate(t, shellHandler(t, c), "/api/shells", body)
			var got agentErrorBody
			decodeAgentBody(t, w, &got)
			if w.Code != tc.status || got.Error.Code != tc.code {
				t.Fatalf("status %d code %q: %s", w.Code, got.Error.Code, w.Body)
			}
			if len(c.configs) != 0 || len(c.cells) != 0 {
				t.Fatalf("stored %+v, cells %+v", c.configs, c.cells)
			}
		})
	}
}

// A failed start keeps the Config and the cell, and names both and the step.
func TestCreateShellStartFails(t *testing.T) {
	c := newShellClient()
	c.startErr = errors.New("boom")
	w := postCreate(t, shellHandler(t, c), "/api/shells", shellBody())
	var got agentErrorBody
	decodeAgentBody(t, w, &got)
	if got.Error.Step != "start-cell" || got.Error.Config.Name == "" || got.Error.Cell.Name != "debian-1" {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if len(c.configs) != 1 {
		t.Fatalf("configs = %+v", c.configs)
	}
}

// Another client's cell of the same name is reported, never started.
func TestCreateShellAnotherClientsCell(t *testing.T) {
	c := newShellClient()
	c.otherRequest = "3c4d"
	w := postCreate(t, shellHandler(t, c), "/api/shells", shellBody())
	var got agentErrorBody
	decodeAgentBody(t, w, &got)
	if w.Code != http.StatusConflict || got.Error.Step != "create-cell" || got.Error.Config.Name == "" {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if len(c.started) != 0 {
		t.Fatalf("started %+v", c.started)
	}
}

// The from-config create passes the create request's ID to kukeond, which
// stamps it on the cell, and refuses one that is not an ID (issue #1917).
func TestCreateFromConfigRequestID(t *testing.T) {
	client := &creationClient{materializeCreated: true}
	handler := testCreateHandler(t, client)
	input := createConfigRequest{
		Config: v1beta1.CellConfigMetadata{Name: "cfg", Realm: "realm"}, Name: "plain",
		CreateRequest: "0123456789abcdef0123456789abcdef",
	}
	if w := postCreate(t, handler, "/api/cells/from-config/create", input); w.Code != http.StatusOK {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if client.lastRequest.CreateRequest != input.CreateRequest {
		t.Fatalf("daemon request = %+v", client.lastRequest)
	}
	for _, bad := range []string{"a b", "x\n", strings.Repeat("a", 129)} {
		calls := client.createCalls
		input.CreateRequest = bad
		if w := postCreate(t, handler, "/api/cells/from-config/create", input); w.Code != http.StatusBadRequest ||
			client.createCalls != calls {
			t.Errorf("%q: %d %s", bad, w.Code, w.Body)
		}
	}
}
