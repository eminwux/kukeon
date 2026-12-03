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
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/cellconfig"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/util/naming"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

type creationClient struct {
	catalogClient

	created            int
	existing           bool
	materializeErr     error
	materializeCreated bool
	unsafeBlueprintRef bool
	getBlueprintCalls  int
	getConfigCalls     int
	previewCalls       int
	createCalls        int
	lastRequest        kukeonv1.CellFromConfigRequest
	doc                v1beta1.CellDoc
	materializedCell   v1beta1.CellDoc
	connectors         []v1beta1.ConnectorStatus
}

func (c *creationClient) GetConfig(ctx context.Context, doc v1beta1.CellConfigDoc) (kukeonv1.GetConfigResult, error) {
	c.getConfigCalls++
	result, err := c.catalogClient.GetConfig(ctx, doc)
	if c.unsafeBlueprintRef {
		result.Config.Spec.Blueprint.Name = ".."
	}
	return result, err
}

func (c *creationClient) GetBlueprint(
	ctx context.Context,
	doc v1beta1.CellBlueprintDoc,
) (kukeonv1.GetBlueprintResult, error) {
	c.getBlueprintCalls++
	return c.catalogClient.GetBlueprint(ctx, doc)
}

func (c *creationClient) GetStack(_ context.Context, doc v1beta1.StackDoc) (kukeonv1.GetStackResult, error) {
	return kukeonv1.GetStackResult{Stack: doc, MetadataExists: true}, nil
}

func (c *creationClient) GetCell(_ context.Context, doc v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
	return kukeonv1.GetCellResult{Cell: doc, MetadataExists: c.existing}, nil
}

func (c *creationClient) MaterializeCell(_ context.Context, doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
	c.created++
	c.doc = doc
	if c.materializeErr != nil {
		return kukeonv1.CreateCellResult{}, c.materializeErr
	}
	materialized := c.materializedCell
	if materialized.Metadata.Name == "" {
		materialized = doc
	}
	return kukeonv1.CreateCellResult{Created: c.materializeCreated, Cell: materialized}, nil
}

// renderFromConfig stands in for kukeond's CellConfig render (#1418): it reads
// the Config and Blueprint through the fake's hooks, materializes, and reports
// a digest over the rendered document so changed inputs change the digest.
func (c *creationClient) renderFromConfig(
	ctx context.Context, req kukeonv1.CellFromConfigRequest,
) (kukeonv1.PreviewCellFromConfigResult, error) {
	cfg, err := c.GetConfig(ctx, v1beta1.CellConfigDoc{Metadata: req.Config})
	if err != nil {
		return kukeonv1.PreviewCellFromConfigResult{}, err
	}
	if !cfg.MetadataExists {
		return kukeonv1.PreviewCellFromConfigResult{}, errdefs.ErrConfigNotFound
	}
	ref := cfg.Config.Spec.Blueprint
	bp, err := c.GetBlueprint(ctx, v1beta1.CellBlueprintDoc{Metadata: v1beta1.CellBlueprintMetadata{
		Name: ref.Name, Realm: ref.Realm, Space: ref.Space, Stack: ref.Stack,
	}})
	if err != nil {
		return kukeonv1.PreviewCellFromConfigResult{}, err
	}
	name := req.Name
	if name == "" {
		name, err = naming.AllocCellName("", cellconfig.Prefix(cfg.Config), nil)
		if err != nil {
			return kukeonv1.PreviewCellFromConfigResult{}, err
		}
	}
	doc, err := cellconfig.MaterializeWithName(cfg.Config, bp.Blueprint, name)
	if err != nil {
		return kukeonv1.PreviewCellFromConfigResult{}, err
	}
	cellconfig.ApplyEnvOverrides(&doc, req.EnvOverrides)
	if req.TargetSpace != "" {
		doc.Spec.SpaceID = req.TargetSpace
	}
	if req.TargetStack != "" {
		doc.Spec.StackID = req.TargetStack
	}
	data, _ := json.Marshal(doc)
	return kukeonv1.PreviewCellFromConfigResult{
		Cell:   doc,
		Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(data)),
		Values: []v1beta1.RenderedValue{
			{Kind: v1beta1.RenderKindValue, Key: "TAG", Value: "secret", Origin: "realm"},
		},
		Connectors: c.connectors,
	}, nil
}

func (c *creationClient) PreviewCellFromConfig(
	ctx context.Context, req kukeonv1.CellFromConfigRequest,
) (kukeonv1.PreviewCellFromConfigResult, error) {
	c.previewCalls++
	c.lastRequest = req
	return c.renderFromConfig(ctx, req)
}

func (c *creationClient) CreateCellFromConfig(
	ctx context.Context, req kukeonv1.CellFromConfigRequest,
) (kukeonv1.CreateCellFromConfigResult, error) {
	c.createCalls++
	c.lastRequest = req
	preview, err := c.renderFromConfig(ctx, req)
	if err != nil {
		return kukeonv1.CreateCellFromConfigResult{}, err
	}
	if req.ExpectedDigest != "" && req.ExpectedDigest != preview.Digest {
		return kukeonv1.CreateCellFromConfigResult{}, errdefs.ErrRenderDigestMismatch
	}
	doc := preview.Cell
	doc.Spec.IgnoreDiskPressure = req.IgnoreDiskPressure
	created, err := c.MaterializeCell(ctx, doc)
	if err != nil {
		return kukeonv1.CreateCellFromConfigResult{}, err
	}
	return kukeonv1.CreateCellFromConfigResult{
		CreateCellResult: created, Digest: preview.Digest, Connectors: preview.Connectors,
	}, nil
}

func TestConfigCreation(t *testing.T) {
	c := &creationClient{}
	handler, err := newHandler(
		"http://localhost:5129",
		"test",
		func(context.Context) (kukeonv1.Client, error) { return c, nil },
	)
	if err != nil {
		t.Fatal(err)
	}
	input := createConfigRequest{
		Config: v1beta1.CellConfigMetadata{Name: "config", Realm: "r"},
		Name:   "new-cell",
		Env:    []string{"APP=value"},
	}
	request := func(action, origin string) *httptest.ResponseRecorder {
		data, _ := json.Marshal(input)
		r := httptest.NewRequest(
			http.MethodPost,
			"http://localhost:5129/api/cells/from-config/"+action,
			strings.NewReader(string(data)),
		)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	w := request("preview", "http://localhost:5129")
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	var preview struct {
		Preview  string          `json:"preview"`
		Document v1beta1.CellDoc `json:"document"`
	}
	if err = json.Unmarshal(w.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if c.created != 0 || preview.Document.Spec.Provenance == nil || preview.Document.Spec.RealmID != "r" {
		t.Fatal("preview must materialize lineage without mutation")
	}
	input.Preview = preview.Preview
	if w = request("create", "http://evil.example"); w.Code != 403 {
		t.Fatal("foreign origin accepted")
	}
	c.materializeCreated = true
	if w = request("create", "http://localhost:5129"); w.Code != 200 || c.created != 1 ||
		c.doc.Metadata.Name != "new-cell" {
		t.Fatalf("create: %s", w.Body.String())
	}
	input.Name = "changed"
	if w = request("create", "http://localhost:5129"); w.Code != 400 || c.created != 1 {
		t.Fatal("changed inputs accepted")
	}
	c.existing = true
	if w = request("preview", "http://localhost:5129"); w.Code < 400 {
		t.Fatal("existing cell accepted")
	}
}

func TestConfigCreationValidation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		input   createConfigRequest
		missing bool
	}{
		{name: "scope gap", input: createConfigRequest{Name: "cell", Config: v1beta1.CellConfigMetadata{Name: "cfg", Realm: "r", Stack: "s"}}},
		{name: "unsafe cell name", input: createConfigRequest{Name: "../cell", Config: v1beta1.CellConfigMetadata{Name: "cfg", Realm: "r"}}},
		{name: "unsafe config realm", input: createConfigRequest{Name: "cell", Config: v1beta1.CellConfigMetadata{Name: "cfg", Realm: ".."}}},
		{name: "unsafe config name", input: createConfigRequest{Name: "cell", Config: v1beta1.CellConfigMetadata{Name: "nested/name", Realm: "r"}}},
		{name: "unsafe config space", input: createConfigRequest{Name: "cell", Config: v1beta1.CellConfigMetadata{Name: "cfg", Realm: "r", Space: `..\nested`}}},
		{name: "invalid env", input: createConfigRequest{Name: "cell", Config: v1beta1.CellConfigMetadata{Name: "cfg", Realm: "r"}, Env: []string{"bad"}}},
		{name: "conflicting env", input: createConfigRequest{Name: "cell", Config: v1beta1.CellConfigMetadata{Name: "cfg", Realm: "r"}, Env: []string{"A=one", "A=two"}}},
		{name: "missing config", input: createConfigRequest{Name: "cell", Config: v1beta1.CellConfigMetadata{Name: "cfg", Realm: "r"}}, missing: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &creationClient{}
			c.missing = tc.missing
			if _, err := configCell(context.Background(), c, tc.input); err == nil {
				t.Fatal("expected validation failure")
			}
			if c.created != 0 {
				t.Fatal("validation mutated daemon")
			}
			if strings.HasPrefix(tc.name, "unsafe ") && c.getConfigCalls != 0 {
				t.Fatalf("unsafe input reached daemon lookup: %d calls", c.getConfigCalls)
			}
		})
	}
}

func TestConfigCellAutomaticNameUsesConfigPrefix(t *testing.T) {
	c := &creationClient{}
	rendered, err := configCell(context.Background(), c, createConfigRequest{
		Config: v1beta1.CellConfigMetadata{Name: "cfg", Realm: "r"},
	})
	if err != nil {
		t.Fatal(err)
	}
	doc := rendered.Doc
	if !strings.HasPrefix(doc.Metadata.Name, "cfg-") || doc.Spec.ID != doc.Metadata.Name {
		t.Fatalf("automatic name = %q (id %q), want cfg-<suffix> and matching ID", doc.Metadata.Name, doc.Spec.ID)
	}
	if doc.Spec.Provenance == nil || doc.Spec.Provenance.BindingKind != v1beta1.BindingKindConfig {
		t.Fatalf("automatic-name materialization lost Config lineage: %+v", doc.Spec.Provenance)
	}

	previewName := doc.Metadata.Name
	created, err := configCell(context.Background(), c, createConfigRequest{
		Config:       v1beta1.CellConfigMetadata{Name: "cfg", Realm: "r"},
		ResolvedName: previewName,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Doc.Metadata.Name != previewName {
		t.Fatalf("create name = %q, want reviewed generated name %q", created.Doc.Metadata.Name, previewName)
	}
}

func TestConfigCreationAutomaticNamePreviewMatchesCreatedCell(t *testing.T) {
	client := &creationClient{materializeCreated: true}
	handler := testCreateHandler(t, client)
	input := createConfigRequest{Config: v1beta1.CellConfigMetadata{Name: "cfg", Realm: "realm"}}
	previewResponse := postCreate(t, handler, "/api/cells/from-config/preview", input)
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", previewResponse.Code, previewResponse.Body.String())
	}
	var preview struct {
		Preview  string          `json:"preview"`
		Document v1beta1.CellDoc `json:"document"`
	}
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(preview.Document.Metadata.Name, "cfg-") {
		t.Fatalf("automatic preview name = %q, want cfg- prefix", preview.Document.Metadata.Name)
	}

	input.ResolvedName = preview.Document.Metadata.Name
	input.Preview = preview.Preview
	createdResponse := postCreate(t, handler, "/api/cells/from-config/create", input)
	if createdResponse.Code != http.StatusOK || client.created != 1 {
		t.Fatalf("create: %d %s", createdResponse.Code, createdResponse.Body.String())
	}
	var created v1beta1.CellDoc
	if err := json.Unmarshal(createdResponse.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Metadata.Name != preview.Document.Metadata.Name ||
		client.doc.Metadata.Name != preview.Document.Metadata.Name {
		t.Fatalf(
			"created name %q and materialized name %q differ from preview %q",
			created.Metadata.Name,
			client.doc.Metadata.Name,
			preview.Document.Metadata.Name,
		)
	}
}

// TestConfigCreationReturnsConnectorWarnings pins issue #1791: a cell that
// picked a login identity another role uses is still created, and both the
// preview (per connector) and the create response (as warnings beside the
// document) carry the daemon's warning so the web UI can show it.
func TestConfigCreationReturnsConnectorWarnings(t *testing.T) {
	const warning = `volume team-dev-claude@default is also the login identity of role dev; ` +
		`role kuke/majordomo shares it at the operator's risk`
	client := &creationClient{materializeCreated: true, connectors: []v1beta1.ConnectorStatus{
		{Connector: "claude", Component: "claude-manual", State: v1beta1.ConnectorResolved, Warning: warning},
		{Connector: "github", Component: "github", State: v1beta1.ConnectorResolved},
	}}
	handler := testCreateHandler(t, client)
	input := createConfigRequest{Config: v1beta1.CellConfigMetadata{Name: "cfg", Realm: "realm"}, Name: "shared"}

	previewResponse := postCreate(t, handler, "/api/cells/from-config/preview", input)
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", previewResponse.Code, previewResponse.Body.String())
	}
	var preview struct {
		Preview    string                    `json:"preview"`
		Connectors []v1beta1.ConnectorStatus `json:"connectors"`
	}
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if len(preview.Connectors) != 2 || preview.Connectors[0].Warning != warning {
		t.Fatalf("preview connectors = %+v, want the claude warning", preview.Connectors)
	}

	input.ResolvedName, input.Preview = "shared", preview.Preview
	createdResponse := postCreate(t, handler, "/api/cells/from-config/create", input)
	if createdResponse.Code != http.StatusOK || client.created != 1 {
		t.Fatalf("create: %d %s", createdResponse.Code, createdResponse.Body.String())
	}
	var created struct {
		v1beta1.CellDoc

		Warnings []string `json:"warnings"`
	}
	if err := json.Unmarshal(createdResponse.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Metadata.Name != "shared" {
		t.Fatalf("created name = %q, want the document beside the warnings", created.Metadata.Name)
	}
	if len(created.Warnings) != 1 || created.Warnings[0] != warning {
		t.Fatalf("create warnings = %q, want [%q]", created.Warnings, warning)
	}
}

// TestConfigCreationOmitsWarningsWithoutOne keeps the create response the
// plain cell document when no connector warned.
func TestConfigCreationOmitsWarningsWithoutOne(t *testing.T) {
	client := &creationClient{materializeCreated: true}
	handler := testCreateHandler(t, client)
	input := createConfigRequest{Config: v1beta1.CellConfigMetadata{Name: "cfg", Realm: "realm"}, Name: "plain"}
	w := postCreate(t, handler, "/api/cells/from-config/create", input)
	if w.Code != http.StatusOK {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["warnings"]; ok {
		t.Fatalf("create response = %s, want no warnings key", w.Body.String())
	}
}

func TestSafePathSegment(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  bool
	}{
		{value: "", want: true},
		{value: "resource-name", want: true},
		{value: "foo..bar", want: true},
		{value: "..", want: false},
		{value: "../outside", want: false},
		{value: "nested/name", want: false},
		{value: `nested\\name`, want: false},
		{value: "bad\x00name", want: false},
	} {
		t.Run(tc.value, func(t *testing.T) {
			if got := safePathSegment(tc.value); got != tc.want {
				t.Fatalf("safePathSegment(%q) = %v, want %v", tc.value, got, tc.want)
			}
		})
	}

	t.Run("unsafe persisted blueprint ref", func(t *testing.T) {
		c := &creationClient{unsafeBlueprintRef: true}
		_, err := configCell(context.Background(), c, createConfigRequest{
			Config: v1beta1.CellConfigMetadata{Name: "cfg", Realm: "r"},
			Name:   "cell",
		})
		if err == nil || c.previewCalls != 0 {
			t.Fatalf("unsafe blueprint reference accepted: err=%v render calls=%d", err, c.previewCalls)
		}
	})
}

// TestConfigCreationWithoutPreview (#1603): a create with no preview token
// renders and creates in one request; a wrong token is still refused.
func TestConfigCreationWithoutPreview(t *testing.T) {
	c := &creationClient{materializeCreated: true}
	handler := testCreateHandler(t, c)
	input := createConfigRequest{Config: v1beta1.CellConfigMetadata{Name: "cfg", Realm: "r"}}

	w := postCreate(t, handler, "/api/cells/from-config/create", input)
	if w.Code != http.StatusOK || c.created != 1 || c.createCalls != 1 {
		t.Fatalf("create without preview: %d %s (created %d)", w.Code, w.Body.String(), c.created)
	}
	if c.lastRequest.ExpectedDigest == "" {
		t.Error("create without preview did not pin the server's own render digest")
	}
	if !strings.HasPrefix(c.doc.Metadata.Name, "cfg-") {
		t.Errorf("created name = %q, want an allocated cfg-<suffix>", c.doc.Metadata.Name)
	}

	input.Preview = "stale"
	w = postCreate(t, handler, "/api/cells/from-config/create", input)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "preview again") || c.created != 1 {
		t.Fatalf("create with a wrong token: %d %s", w.Code, w.Body.String())
	}
}

// TestConfigCreationTarget (#1603): the target space and stack reach the
// daemon render on preview and create; an unsafe one never reaches it.
func TestConfigCreationTarget(t *testing.T) {
	c := &creationClient{materializeCreated: true}
	handler := testCreateHandler(t, c)
	input := createConfigRequest{
		Config:      v1beta1.CellConfigMetadata{Name: "cfg", Realm: "r"},
		TargetSpace: "a",
		TargetStack: "b",
	}
	w := postCreate(t, handler, "/api/cells/from-config/preview", input)
	if w.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", w.Code, w.Body.String())
	}
	if c.lastRequest.TargetSpace != "a" || c.lastRequest.TargetStack != "b" {
		t.Fatalf("preview request target = %q/%q, want a/b", c.lastRequest.TargetSpace, c.lastRequest.TargetStack)
	}
	var preview struct {
		Document v1beta1.CellDoc `json:"document"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Document.Spec.SpaceID != "a" || preview.Document.Spec.StackID != "b" {
		t.Errorf("preview scope = %s/%s, want a/b", preview.Document.Spec.SpaceID, preview.Document.Spec.StackID)
	}
	w = postCreate(t, handler, "/api/cells/from-config/create", input)
	if w.Code != http.StatusOK || c.lastRequest.TargetSpace != "a" || c.lastRequest.TargetStack != "b" {
		t.Fatalf("create: %d %s, request %+v", w.Code, w.Body.String(), c.lastRequest)
	}

	for _, unsafe := range []createConfigRequest{
		{Config: input.Config, TargetSpace: "../a"},
		{Config: input.Config, TargetStack: "a/b"},
	} {
		previews := c.previewCalls
		w = postCreate(t, handler, "/api/cells/from-config/preview", unsafe)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "unsafe target") {
			t.Errorf("unsafe target %+v: %d %s", unsafe, w.Code, w.Body.String())
		}
		if c.previewCalls != previews {
			t.Errorf("unsafe target %+v reached the daemon render", unsafe)
		}
	}
}

// TestConfigCreationCleanSkills is CLEAN_SKILLS for one cell from the web UI
// (issue #1878): true or false reaches kukeond as the cell's parameter; empty
// sends none, and any other value is refused before the render.
func TestConfigCreationCleanSkills(t *testing.T) {
	c := &creationClient{materializeCreated: true}
	handler := testCreateHandler(t, c)
	config := v1beta1.CellConfigMetadata{Name: "cfg", Realm: "r"}
	for _, value := range []string{"true", "false"} {
		w := postCreate(
			t,
			handler,
			"/api/cells/from-config/preview",
			createConfigRequest{Config: config, CleanSkills: value},
		)
		if w.Code != http.StatusOK || c.lastRequest.Params["CLEAN_SKILLS"] != value || len(c.lastRequest.Params) != 1 {
			t.Fatalf("cleanSkills %s: %d %s, params %v", value, w.Code, w.Body.String(), c.lastRequest.Params)
		}
	}
	if w := postCreate(t, handler, "/api/cells/from-config/preview", createConfigRequest{Config: config}); w.Code != http.StatusOK ||
		c.lastRequest.Params != nil {
		t.Fatalf("no cleanSkills: %d, params %v", w.Code, c.lastRequest.Params)
	}
	previews := c.previewCalls
	w := postCreate(
		t,
		handler,
		"/api/cells/from-config/preview",
		createConfigRequest{Config: config, CleanSkills: "yes"},
	)
	if w.Code != http.StatusBadRequest || c.previewCalls != previews {
		t.Fatalf("cleanSkills yes: %d %s", w.Code, w.Body.String())
	}
}
