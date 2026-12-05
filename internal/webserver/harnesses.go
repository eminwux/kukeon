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
	"net/http"

	"github.com/eminwux/kukeon/internal/team/initialize"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

// The harness routes (#1733): the Blueprints page's Update of a harness
// Blueprint is kuke harness update NAME [--ref REF]. The preview is its dry
// run: the commit it would render and the Configs that would go OutOfSync.

func (a *teamAPI) registerHarnesses(mux *http.ServeMux, op routeWrap) {
	mux.HandleFunc("POST /api/harnesses/{name}/update/preview", op(
		func(ctx context.Context, c kukeonv1.Client, r *http.Request) (any, error) {
			return a.updateHarness(ctx, c, r, true)
		}))
	mux.HandleFunc("POST /api/harnesses/{name}/update", op(
		func(ctx context.Context, c kukeonv1.Client, r *http.Request) (any, error) {
			return a.updateHarness(ctx, c, r, false)
		}))
}

// harnessUpdateRequest is an Update's body: the ref to render the harness
// at, empty for its Source's stored ref (or, for a harness kukeon ships, the
// running kuke's revision).
type harnessUpdateRequest struct {
	Ref string `json:"ref"`
}

func (a *teamAPI) updateHarness(
	ctx context.Context, client kukeonv1.Client, r *http.Request, dryRun bool,
) (initialize.HarnessUpdate, error) {
	var req harnessUpdateRequest
	if err := decodeJSONBody(r, maxTeamBody, &req); err != nil {
		return initialize.HarnessUpdate{}, err
	}
	return initialize.UpdateHarness(ctx, initialize.HarnessUpdateOptions{
		Options: a.options(client, dryRun),
		Name:    r.PathValue("name"),
		Ref:     req.Ref,
	})
}
