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
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/eminwux/kukeon/internal/apply/parser"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"gopkg.in/yaml.v3"
)

// maxCatalogDocumentBody caps an edited document with its JSON escaping.
const maxCatalogDocumentBody = 1 << 20

// errDocumentRefused marks a document kukeond could not apply.
var errDocumentRefused = errors.New("document refused")

// documentRefusedError is kukeond's refusal, verbatim: its text has no prefix.
type documentRefusedError struct{ message string }

func (e documentRefusedError) Error() string { return e.message }

func (e documentRefusedError) Unwrap() error { return errDocumentRefused }

// documentKind is what the document routes need to know about one catalog
// kind. A kind without an entry in documentKinds has no document routes.
type documentKind struct {
	kind v1beta1.Kind
	// A kind created from a document names the error for a name that is free
	// (missing) and for one already stored (taken). Nil taken: no create route.
	missing, taken error
	// coordinates reads a parsed document's name and scope.
	coordinates func(doc *parser.Document) (string, [4]string)
	// stored prepares the document getCatalog returned for the editor: with
	// its apiVersion and kind, and without the status kukeond owns.
	stored func(doc any) (any, error)
	// editable refuses a stored document that is edited somewhere else. Nil
	// allows every document.
	editable func(doc any) error
}

// documentKinds are the kinds the document routes accept, by route segment.
// Secrets are left out: a Secret's value must not reach the browser.
func documentKinds() map[string]documentKind {
	return map[string]documentKind{
		catalogBlueprints: {
			kind:    v1beta1.KindCellBlueprint,
			missing: errdefs.ErrBlueprintNotFound,
			taken:   errdefs.ErrBlueprintAlreadyExists,
			coordinates: func(doc *parser.Document) (string, [4]string) {
				md := doc.CellBlueprintDoc.Metadata
				return md.Name, [4]string{md.Realm, md.Space, md.Stack}
			},
			stored: func(stored any) (any, error) {
				doc, ok := stored.(v1beta1.CellBlueprintDoc)
				if !ok {
					return nil, fmt.Errorf("unexpected blueprint document %T", stored)
				}
				doc.APIVersion, doc.Kind = v1beta1.APIVersionV1Beta1, v1beta1.KindCellBlueprint
				return doc, nil
			},
		},
		catalogConfigs: {
			kind: v1beta1.KindCellConfig,
			coordinates: func(doc *parser.Document) (string, [4]string) {
				md := doc.CellConfigDoc.Metadata
				return md.Name, [4]string{md.Realm, md.Space, md.Stack}
			},
			stored: func(stored any) (any, error) {
				doc, ok := stored.(v1beta1.CellConfigDoc)
				if !ok {
					return nil, fmt.Errorf("unexpected config document %T", stored)
				}
				doc.APIVersion, doc.Kind = v1beta1.APIVersionV1Beta1, v1beta1.KindCellConfig
				doc.Status = nil
				return doc, nil
			},
			editable: func(stored any) error {
				doc, ok := stored.(v1beta1.CellConfigDoc)
				if !ok {
					return fmt.Errorf("unexpected config document %T", stored)
				}
				// The team's next apply replaces an edit made here.
				if team := doc.Metadata.Labels[v1beta1.LabelTeam]; team != "" {
					return fmt.Errorf("%w: config %q belongs to team %q; edit the team instead",
						errdefs.ErrConfigTeamOwned, doc.Metadata.Name, team)
				}
				return nil
			},
		},
		catalogVolumes: {
			kind: v1beta1.KindVolume,
			coordinates: func(doc *parser.Document) (string, [4]string) {
				md := doc.VolumeDoc.Metadata
				return md.Name, [4]string{md.Realm, md.Space, md.Stack}
			},
			stored: func(stored any) (any, error) {
				doc, ok := stored.(v1beta1.VolumeDoc)
				if !ok {
					return nil, fmt.Errorf("unexpected volume document %T", stored)
				}
				doc.APIVersion, doc.Kind = v1beta1.APIVersionV1Beta1, v1beta1.KindVolume
				doc.Status = v1beta1.VolumeStatus{}
				// kukeond stores Delete as no policy. Written out, the
				// Volume's own setting is there to edit.
				if doc.Spec.ReclaimPolicy == "" {
					doc.Spec.ReclaimPolicy = v1beta1.ReclaimDelete
				}
				return doc, nil
			},
		},
	}
}

// catalogDocumentRequest carries the edited YAML. The browser treats it as
// text; only the server and kukeond parse it.
type catalogDocumentRequest struct {
	Document string `json:"document"`
}

// catalogDocumentResult is a stored document as YAML.
type catalogDocumentResult struct {
	Document string `json:"document"`
}

// catalogApplyResult is what kukeond reports for the applied document, and
// the name and scope the document gave it: on create only the document has them.
type catalogApplyResult struct {
	Name     string    `json:"name"`
	Scope    [4]string `json:"scope"`
	Action   string    `json:"action"`
	Changes  []string  `json:"changes,omitempty"`
	Warnings []string  `json:"warnings,omitempty"`
}

// registerCatalogDocumentRoutes serves Edit document (issue #1855): read a
// stored document as YAML, apply an edited one, and create one of a kind that
// is created from a document. The shared access policy guards Host/Origin and
// the login gate the session; the JSON content type keeps the writes out of
// reach of plain cross-site form posts.
func registerCatalogDocumentRoutes(mux *http.ServeMux, dial Dial) {
	for segment, kind := range documentKinds() {
		mux.HandleFunc("GET /api/catalog/"+segment+"/{name}/document",
			resourceRoute(dial, readCatalogDocument(segment, kind)))
		mux.HandleFunc("POST /api/catalog/"+segment+"/{name}/apply",
			resourceRoute(dial, applyCatalogDocument(segment, kind)))
		if kind.taken != nil {
			mux.HandleFunc("POST /api/catalog/"+segment,
				resourceRoute(dial, createCatalogDocument(segment, kind)))
		}
	}
}

type catalogRoute = func(context.Context, kukeonv1.Client, *http.Request) (any, error)

func readCatalogDocument(segment string, kind documentKind) catalogRoute {
	return func(ctx context.Context, c kukeonv1.Client, r *http.Request) (any, error) {
		name, scope, err := catalogTarget(r)
		if err != nil {
			return nil, err
		}
		stored, err := getCatalog(ctx, c, segment, scope, name)
		if err != nil {
			return nil, err
		}
		doc, err := kind.stored(stored)
		if err != nil {
			return nil, err
		}
		raw, err := yaml.Marshal(doc)
		if err != nil {
			return nil, fmt.Errorf("marshal %s document: %w", kind.kind, err)
		}
		return catalogDocumentResult{Document: string(raw)}, nil
	}
}

// applyCatalogDocument replaces one stored document. The document must name
// the entity of the route, so an edit never creates or changes another one.
// The checks read before the write and are not atomic with it.
func applyCatalogDocument(segment string, kind documentKind) catalogRoute {
	return func(ctx context.Context, c kukeonv1.Client, r *http.Request) (any, error) {
		name, scope, err := catalogTarget(r)
		if err != nil {
			return nil, err
		}
		raw, docName, docScope, err := decodeCatalogDocument(r, kind)
		if err != nil {
			return nil, err
		}
		if err = checkDocumentTarget(docName, docScope, name, scope); err != nil {
			return nil, err
		}
		stored, err := getCatalog(ctx, c, segment, scope, name)
		if err != nil {
			return nil, err
		}
		if kind.editable != nil {
			if err = kind.editable(stored); err != nil {
				return nil, err
			}
		}
		return applyOneDocument(ctx, c, kind.kind, name, scope, raw)
	}
}

// createCatalogDocument stores a new document; apply is the daemon's create
// path for these kinds. As for a new Secret, the name is checked before the
// write and not atomically with it.
func createCatalogDocument(segment string, kind documentKind) catalogRoute {
	return func(ctx context.Context, c kukeonv1.Client, r *http.Request) (any, error) {
		raw, name, scope, err := decodeCatalogDocument(r, kind)
		if err != nil {
			return nil, err
		}
		_, err = getCatalog(ctx, c, segment, scope, name)
		if err == nil {
			return nil, fmt.Errorf("%w: %s", kind.taken, documentPath(name, scope))
		}
		if !errors.Is(err, kind.missing) {
			return nil, err
		}
		return applyOneDocument(ctx, c, kind.kind, name, scope, raw)
	}
}

// catalogTarget reads the route's name and scope.
func catalogTarget(r *http.Request) (string, [4]string, error) {
	scope, err := catalogScope(r, false, true)
	if err != nil {
		return "", scope, err
	}
	name := r.PathValue("name")
	if !filepath.IsLocal(name) || !safePathSegment(name) {
		return "", scope, fmt.Errorf("%w: unsafe resource name", errdefs.ErrConfig)
	}
	return name, scope, nil
}

// checkDocumentTarget refuses a document that names another entity than the
// route's.
func checkDocumentTarget(docName string, docScope [4]string, name string, scope [4]string) error {
	if docName == name && docScope == scope {
		return nil
	}
	return fmt.Errorf("%w: the document is %s, not %s; its name and scope cannot be changed",
		errdefs.ErrConfig, documentPath(docName, docScope), documentPath(name, scope))
}

// decodeCatalogDocument reads the request's one document, validates it with
// the parser kukeond uses, and returns it with its name and scope. Validation
// trims the name and the scope but kukeond stores them as they are, so
// surrounding whitespace is refused: it would name another entity.
func decodeCatalogDocument(r *http.Request, kind documentKind) ([]byte, string, [4]string, error) {
	fail := func(err error) ([]byte, string, [4]string, error) {
		return nil, "", [4]string{}, fmt.Errorf("%w: %w", errdefs.ErrConfig, err)
	}
	var input catalogDocumentRequest
	if err := decodeJSONBody(r, maxCatalogDocumentBody, &input); err != nil {
		return nil, "", [4]string{}, err
	}
	docs, err := parser.ParseDocuments(strings.NewReader(input.Document))
	if err != nil {
		return fail(err)
	}
	if len(docs) != 1 {
		return fail(fmt.Errorf("expected one document, got %d", len(docs)))
	}
	found, err := parser.DetectKind(docs[0])
	if err != nil {
		return fail(err)
	}
	if found != kind.kind {
		return fail(fmt.Errorf("the document's kind is %q, not %q", found, kind.kind))
	}
	doc, err := parser.ParseDocument(0, docs[0])
	if err != nil {
		return fail(err)
	}
	if invalid := parser.ValidateDocument(doc); invalid != nil {
		return fail(invalid)
	}
	name, scope := kind.coordinates(doc)
	for _, value := range append([]string{name}, scope[:]...) {
		if strings.TrimSpace(value) != value {
			return fail(errors.New("the name and scope cannot have surrounding whitespace"))
		}
	}
	return docs[0], name, scope, nil
}

// applyOneDocument applies raw and returns what kukeond reports for it. A
// document kukeond could not convert, such as one with an invalid default, is
// reported as failed without its name; raw is the only document it can be.
func applyOneDocument(
	ctx context.Context, c kukeonv1.Client, kind v1beta1.Kind, name string, scope [4]string, raw []byte,
) (any, error) {
	result, err := c.ApplyDocuments(ctx, raw)
	if err != nil {
		return nil, err
	}
	for _, resource := range result.Resources {
		unnamed := resource.Name == "" && resource.Action == applyActionFailed
		if resource.Kind != string(kind) || (resource.Name != name && !unnamed) {
			continue
		}
		if resource.Action != applyActionFailed {
			return catalogApplyResult{
				Name: name, Scope: scope,
				Action: resource.Action, Changes: resource.Changes, Warnings: resource.Warnings,
			}, nil
		}
		if resource.Error == "" {
			return nil, documentRefusedError{fmt.Sprintf("kukeond could not apply %s %q", kind, name)}
		}
		return nil, documentRefusedError{resource.Error}
	}
	return nil, fmt.Errorf("kukeond reported no result for %s %q", kind, name)
}

// documentPath names a document by its scope path, for messages.
func documentPath(name string, scope [4]string) string {
	parts := []string{}
	for _, part := range append(scope[:], name) {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, " / ")
}
