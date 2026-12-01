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
	"fmt"
	"net/http"

	"github.com/eminwux/kukeon/internal/apply/parser"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"gopkg.in/yaml.v3"
)

// scopeDocument is a Realm, Space or Stack document without its status, which
// kukeond owns and whose fields are not all omitted when empty.
type scopeDocument struct {
	APIVersion v1beta1.Version `yaml:"apiVersion"`
	Kind       v1beta1.Kind    `yaml:"kind"`
	Metadata   any             `yaml:"metadata"`
	Spec       any             `yaml:"spec"`
}

// scopeDocumentKinds are the documentKinds of the scopes, by depth. They are
// addressed by path instead of by scope query, and what an edit may change is
// up to kukeond (internal/controller/apply/diff.go).
func scopeDocumentKinds() map[int]documentKind {
	return map[int]documentKind{
		realmDepth: {
			kind: v1beta1.KindRealm,
			coordinates: func(doc *parser.Document) (string, [4]string) {
				return doc.RealmDoc.Metadata.Name, [4]string{}
			},
			stored: func(stored any) (any, error) {
				doc, ok := stored.(v1beta1.RealmDoc)
				if !ok {
					return nil, fmt.Errorf("unexpected realm document %T", stored)
				}
				// kukeond counts generations itself.
				doc.Metadata.Generation = 0
				return scopeDocument{v1beta1.APIVersionV1Beta1, v1beta1.KindRealm, doc.Metadata, doc.Spec}, nil
			},
		},
		spaceDepth: {
			kind: v1beta1.KindSpace,
			coordinates: func(doc *parser.Document) (string, [4]string) {
				return doc.SpaceDoc.Metadata.Name, [4]string{doc.SpaceDoc.Spec.RealmID}
			},
			stored: func(stored any) (any, error) {
				doc, ok := stored.(v1beta1.SpaceDoc)
				if !ok {
					return nil, fmt.Errorf("unexpected space document %T", stored)
				}
				doc.Metadata.Generation = 0
				return scopeDocument{v1beta1.APIVersionV1Beta1, v1beta1.KindSpace, doc.Metadata, doc.Spec}, nil
			},
		},
		stackDepth: {
			kind: v1beta1.KindStack,
			coordinates: func(doc *parser.Document) (string, [4]string) {
				spec := doc.StackDoc.Spec
				return doc.StackDoc.Metadata.Name, [4]string{spec.RealmID, spec.SpaceID}
			},
			stored: func(stored any) (any, error) {
				doc, ok := stored.(v1beta1.StackDoc)
				if !ok {
					return nil, fmt.Errorf("unexpected stack document %T", stored)
				}
				doc.Metadata.Generation = 0
				return scopeDocument{v1beta1.APIVersionV1Beta1, v1beta1.KindStack, doc.Metadata, doc.Spec}, nil
			},
		},
	}
}

// registerScopeDocumentRoutes serves Edit document for Realms, Spaces and
// Stacks (issue #1857), with the protections of the catalog document routes.
func registerScopeDocumentRoutes(mux *http.ServeMux, dial Dial, locks *parentOperationLocks) {
	paths := map[int]string{
		realmDepth: "/api/realms/{realm}",
		spaceDepth: "/api/realms/{realm}/spaces/{space}",
		stackDepth: "/api/realms/{realm}/spaces/{space}/stacks/{stack}",
	}
	for depth, kind := range scopeDocumentKinds() {
		mux.HandleFunc("GET "+paths[depth]+"/document", resourceRoute(dial, readScopeDocument(depth, kind)))
		mux.HandleFunc("POST "+paths[depth]+"/apply", resourceRoute(dial, applyScopeDocument(depth, kind, locks)))
	}
}

func readScopeDocument(depth int, kind documentKind) catalogRoute {
	return func(ctx context.Context, c kukeonv1.Client, r *http.Request) (any, error) {
		scope, err := requestParentScope(r, depth)
		if err != nil {
			return nil, err
		}
		stored, err := getScope(ctx, c, scope)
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

// applyScopeDocument replaces one stored scope document, which must name the
// scope of the route. Apply creates a missing scope and its missing parents,
// so the scope must exist, and the lock keeps a delete or purge of it or of a
// parent from running in between.
func applyScopeDocument(depth int, kind documentKind, locks *parentOperationLocks) catalogRoute {
	return func(ctx context.Context, c kukeonv1.Client, r *http.Request) (any, error) {
		target, err := requestParentScope(r, depth)
		if err != nil {
			return nil, err
		}
		raw, docName, docScope, err := decodeCatalogDocument(r, kind)
		if err != nil {
			return nil, err
		}
		name, scope := target.target()
		if err = checkDocumentTarget(docName, docScope, name, scope); err != nil {
			return nil, err
		}
		release, acquired := locks.tryAcquire(target)
		if !acquired {
			return nil, errdefs.ErrCellOperationInProgress
		}
		defer release()
		if _, err = getScope(ctx, c, target); err != nil {
			return nil, err
		}
		return applyOneDocument(ctx, c, kind.kind, name, scope, raw)
	}
}
