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
	"fmt"
	"net/http"
	"path/filepath"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/util/naming"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

// How many names the path of a Realm, a Space and a Stack has.
const (
	realmDepth = iota + 1
	spaceDepth
	stackDepth
)

// maxScopeCreateBody caps the create body, which is two short fields.
const maxScopeCreateBody = 1 << 10

// realmCreateRequest creates a Realm. An empty Namespace leaves the containerd
// namespace to kukeond: the realm name plus the instance suffix.
type realmCreateRequest struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace,omitempty"`
}

// scopeCreateRequest creates a Space or a Stack in the route's parent.
type scopeCreateRequest struct {
	Name string `json:"name"`
}

// scopeCreateResult is the create routes' response.
type scopeCreateResult struct {
	// Scope is the new scope's path: the realm, the space and the stack.
	Scope []string `json:"scope"`
	// Created is false when a concurrent write stored the name first.
	Created bool `json:"created"`
}

// registerScopeCreateRoutes serves New realm, New space and New stack (issue
// #1857). The shared access policy guards Host/Origin and the login gate the
// session; the JSON content type keeps the writes out of reach of plain
// cross-site form posts.
func registerScopeCreateRoutes(mux *http.ServeMux, dial Dial, locks *parentOperationLocks) {
	mux.HandleFunc("POST /api/realms", resourceRoute(dial,
		func(ctx context.Context, c kukeonv1.Client, r *http.Request) (any, error) {
			var input realmCreateRequest
			if err := decodeJSONBody(r, maxScopeCreateBody, &input); err != nil {
				return nil, err
			}
			return createScope(ctx, c, locks, parentScope{}, input.Name,
				func(scope parentScope) (bool, error) {
					doc := realmDoc(scope)
					doc.Spec.Namespace = input.Namespace
					result, err := c.CreateRealm(ctx, doc)
					return result.Created, err
				})
		}))
	mux.HandleFunc("POST /api/realms/{realm}/spaces", resourceRoute(dial,
		func(ctx context.Context, c kukeonv1.Client, r *http.Request) (any, error) {
			name, parent, err := decodeChildScope(r, realmDepth)
			if err != nil {
				return nil, err
			}
			return createScope(ctx, c, locks, parent, name, func(scope parentScope) (bool, error) {
				result, createErr := c.CreateSpace(ctx, spaceDoc(scope))
				return result.Created, createErr
			})
		}))
	mux.HandleFunc("POST /api/realms/{realm}/spaces/{space}/stacks", resourceRoute(dial,
		func(ctx context.Context, c kukeonv1.Client, r *http.Request) (any, error) {
			name, parent, err := decodeChildScope(r, spaceDepth)
			if err != nil {
				return nil, err
			}
			return createScope(ctx, c, locks, parent, name, func(scope parentScope) (bool, error) {
				doc := stackDoc(scope)
				doc.Spec.ID = scope.stack
				result, createErr := c.CreateStack(ctx, doc)
				return result.Created, createErr
			})
		}))
}

// decodeChildScope reads a Space's or a Stack's name from the body and its
// parent, depth segments long, from the route.
func decodeChildScope(r *http.Request, depth int) (string, parentScope, error) {
	var input scopeCreateRequest
	if err := decodeJSONBody(r, maxScopeCreateBody, &input); err != nil {
		return "", parentScope{}, err
	}
	parent, err := requestParentScope(r, depth)
	return input.Name, parent, err
}

// createScope creates name in parent with the document `kuke create` sends.
// The daemon's create also reconciles a stored scope, so a stored name is
// refused here first; that read is not atomic with the write. The lock is the
// new scope's own: it overlaps a delete or purge of the parent and a second
// create of the name, but not the create of a sibling.
func createScope(
	ctx context.Context, c kukeonv1.Client, locks *parentOperationLocks,
	parent parentScope, name string, create func(parentScope) (bool, error),
) (any, error) {
	// Guarded inline so the check dominates the name for static
	// path-injection analysis: see checkScope.
	if !filepath.IsLocal(name) || !safePathSegment(name) {
		return nil, fmt.Errorf("%w: unsafe scope name", errdefs.ErrConfig)
	}
	// The daemon trims a name before checking it; this checks it as given.
	if !naming.IsValidScopeName(name) {
		return nil, fmt.Errorf(
			"%w: a realm, space or stack name is lower-case letters and digits, with '-' only between them",
			errdefs.ErrConfig)
	}
	scope := parent.child(name)
	release, acquired := locks.tryAcquire(scope)
	if !acquired {
		return nil, errdefs.ErrCellOperationInProgress
	}
	defer release()

	if parent != (parentScope{}) {
		if _, err := getScope(ctx, c, parent); err != nil {
			return nil, err
		}
	}
	missing, taken := scope.sentinels()
	_, err := getScope(ctx, c, scope)
	if err == nil {
		return nil, fmt.Errorf("%w: %s", taken, scope)
	}
	if !errors.Is(err, missing) {
		return nil, err
	}
	created, err := create(scope)
	if err != nil {
		return nil, err
	}
	return scopeCreateResult{Scope: scope.path(), Created: created}, nil
}

// child is the scope called name directly beneath s.
func (s parentScope) child(name string) parentScope {
	switch {
	case s.realm == "":
		s.realm = name
	case s.space == "":
		s.space = name
	default:
		s.stack = name
	}
	return s
}

// path lists the scope's set fields, outermost first.
func (s parentScope) path() []string {
	path := []string{}
	for _, part := range []string{s.realm, s.space, s.stack} {
		if part != "" {
			path = append(path, part)
		}
	}
	return path
}

// String names the scope by its path, for messages.
func (s parentScope) String() string {
	name, scope := s.target()
	return documentPath(name, scope)
}

// target splits the scope into its name and the scope it is in, the way a
// document's coordinates are compared.
func (s parentScope) target() (string, [4]string) {
	path := s.path()
	if len(path) == 0 {
		return "", [4]string{}
	}
	var scope [4]string
	copy(scope[:], path[:len(path)-1])
	return path[len(path)-1], scope
}

// sentinels are the errors for a scope of this kind that does not exist and
// for one that already does.
func (s parentScope) sentinels() (error, error) {
	switch len(s.path()) {
	case realmDepth:
		return errdefs.ErrRealmNotFound, errdefs.ErrRealmAlreadyExists
	case spaceDepth:
		return errdefs.ErrSpaceNotFound, errdefs.ErrSpaceAlreadyExists
	default:
		return errdefs.ErrStackNotFound, errdefs.ErrStackAlreadyExists
	}
}

// getScope reads a stored Realm, Space or Stack document.
func getScope(ctx context.Context, c kukeonv1.Client, scope parentScope) (any, error) {
	var (
		doc    any
		exists bool
		err    error
	)
	switch len(scope.path()) {
	case realmDepth:
		var result kukeonv1.GetRealmResult
		result, err = c.GetRealm(ctx, realmDoc(scope))
		doc, exists = result.Realm, result.MetadataExists
	case spaceDepth:
		var result kukeonv1.GetSpaceResult
		result, err = c.GetSpace(ctx, spaceDoc(scope))
		doc, exists = result.Space, result.MetadataExists
	default:
		var result kukeonv1.GetStackResult
		result, err = c.GetStack(ctx, stackDoc(scope))
		doc, exists = result.Stack, result.MetadataExists
	}
	if err != nil {
		return nil, err
	}
	if !exists {
		missing, _ := scope.sentinels()
		return nil, fmt.Errorf("%w: %s", missing, scope)
	}
	return doc, nil
}
