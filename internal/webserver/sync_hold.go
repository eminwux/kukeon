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
	"net/http"

	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

// The sync hold of a Config-lineage cell (issue #2003).
//
//	POST /api/realms/{realm}/spaces/{space}/stacks/{stack}/cells/{cell}/sync-hold
//	                                           set ({"hold": true}) or clear the hold
func registerSyncHoldRoutes(mux *http.ServeMux, dial Dial) {
	mux.HandleFunc(
		"POST /api/realms/{realm}/spaces/{space}/stacks/{stack}/cells/{cell}/sync-hold",
		resourceRoute(dial, setCellSyncHold),
	)
}

type syncHoldRequest struct {
	Hold bool `json:"hold"`
}

type syncHoldResponse struct {
	Held    bool `json:"held"`
	Changed bool `json:"changed"`
}

func setCellSyncHold(ctx context.Context, c kukeonv1.Client, r *http.Request) (any, error) {
	doc, _, err := lifecycleCellDoc(r)
	if err != nil {
		return nil, err
	}
	var input syncHoldRequest
	if err = decodeJSON(r, &input); err != nil {
		return nil, err
	}
	res, err := c.SetSyncHold(ctx, kukeonv1.SetSyncHoldRequest{
		Target: kukeonv1.SyncHoldTarget{
			Name: doc.Metadata.Name, Realm: doc.Spec.RealmID, Space: doc.Spec.SpaceID, Stack: doc.Spec.StackID,
		},
		Hold: input.Hold,
	})
	if err != nil {
		return nil, err
	}
	return syncHoldResponse{Held: res.Held, Changed: res.Changed}, nil
}
