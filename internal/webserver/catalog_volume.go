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

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/util/naming"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// maxCatalogVolumeBody caps the create body, which is one short field.
const maxCatalogVolumeBody = 1 << 10

// volumeCreateRequest creates a Volume. The scope comes from the query, the
// name from the path. There is no connector or method: they make the Volume a
// login identity, which the identity routes create.
type volumeCreateRequest struct {
	// ReclaimPolicy is Delete, also when empty, or Retain.
	ReclaimPolicy v1beta1.ReclaimPolicy `json:"reclaimPolicy,omitempty"`
}

// volumeCreateResult is the route's response.
type volumeCreateResult struct {
	Name          string                `json:"name"`
	Scope         [4]string             `json:"scope"`
	ReclaimPolicy v1beta1.ReclaimPolicy `json:"reclaimPolicy"`
	// Action is created, or updated when a concurrent write stored the name first.
	Action string `json:"action"`
}

// registerCatalogVolumeRoute serves New volume (issue #1856). The shared
// access policy guards Host/Origin and the login gate the session; the JSON
// content type keeps the write out of reach of plain cross-site form posts.
func registerCatalogVolumeRoute(mux *http.ServeMux, dial Dial) {
	mux.HandleFunc("POST /api/catalog/volumes/{name}", resourceRoute(dial, createCatalogVolume))
}

// createCatalogVolume stores the document `kuke create volume` builds. The
// daemon's create also updates a stored Volume, so a stored name is refused
// here first. As for a new Secret, that read is not atomic with the write.
func createCatalogVolume(ctx context.Context, c kukeonv1.Client, r *http.Request) (any, error) {
	var input volumeCreateRequest
	if err := decodeJSONBody(r, maxCatalogVolumeBody, &input); err != nil {
		return nil, err
	}
	policy := input.ReclaimPolicy
	switch policy {
	case "":
		policy = v1beta1.ReclaimDelete
	case v1beta1.ReclaimDelete, v1beta1.ReclaimRetain:
	default:
		return nil, fmt.Errorf("%w: %w (got %q)", errdefs.ErrConfig, errdefs.ErrVolumeReclaimPolicyInvalid, policy)
	}
	scope, err := catalogScope(r, false, true)
	if err != nil {
		return nil, err
	}
	name := r.PathValue("name")
	// Guarded inline so the check dominates the name for static
	// path-injection analysis: see checkScope.
	if !filepath.IsLocal(name) || !safePathSegment(name) {
		return nil, fmt.Errorf("%w: unsafe volume name", errdefs.ErrConfig)
	}
	// The daemon trims a name before checking it; this checks it as given.
	if !naming.IsValidName(name) {
		return nil, fmt.Errorf(
			"%w: a volume name is lower-case letters and digits, with '.' and '-' only between them",
			errdefs.ErrConfig)
	}
	_, err = getCatalog(ctx, c, catalogVolumes, scope, name)
	if err == nil {
		return nil, fmt.Errorf("%w: %s", errdefs.ErrVolumeAlreadyExists, documentPath(name, scope))
	}
	if !errors.Is(err, errdefs.ErrVolumeNotFound) {
		return nil, err
	}
	created, err := c.CreateVolume(ctx, v1beta1.VolumeDoc{
		APIVersion: v1beta1.APIVersionV1Beta1,
		Kind:       v1beta1.KindVolume,
		Metadata:   v1beta1.VolumeMetadata{Name: name, Realm: scope[0], Space: scope[1], Stack: scope[2]},
		Spec:       v1beta1.VolumeSpec{ReclaimPolicy: policy},
	})
	if err != nil {
		return nil, err
	}
	return volumeCreateResult{
		Name: name, Scope: scope, ReclaimPolicy: policy, Action: secretWriteAction(created.Created),
	}, nil
}
