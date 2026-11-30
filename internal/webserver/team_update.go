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

// updatePreviewRequest is kuke team update NAME --dry-run (issue #1849).
type updatePreviewRequest struct {
	// RepositoryFile is --repo-file. Omitted makes no choice.
	RepositoryFile *bool `json:"repositoryFile"`
}

// updateRequest applies one preview, which its token identifies.
type updateRequest struct {
	Token initialize.UpdateToken `json:"token"`
}

// updateResultView is an applied update.
type updateResultView struct {
	Result teamResultView `json:"result"`
	// Cells are the running cells that do not have the update yet.
	Cells []initialize.CellUpdate `json:"cells"`
}

// previewUpdate returns what an update would change, masked, and writes
// nothing. It is a POST because it fetches the team's sources.
func (a *teamAPI) previewUpdate(ctx context.Context, client kukeonv1.Client, r *http.Request) (any, error) {
	var req updatePreviewRequest
	if err := decodeJSONBody(r, maxTeamBody, &req); err != nil {
		return nil, err
	}
	return initialize.PreviewUpdate(ctx, initialize.UpdateOptions{
		Options: a.options(client, true), Name: r.PathValue("name"), RepositoryFile: req.RepositoryFile,
	})
}

// applyUpdate applies a preview. One that is out of date is a 409
// out_of_date, and nothing is written.
func (a *teamAPI) applyUpdate(ctx context.Context, client kukeonv1.Client, r *http.Request) (any, error) {
	var req updateRequest
	if err := decodeJSONBody(r, maxTeamBody, &req); err != nil {
		return nil, err
	}
	out, err := initialize.ApplyUpdate(ctx, initialize.UpdateOptions{
		Options: a.options(client, false), Name: r.PathValue("name"),
	}, req.Token)
	if err != nil {
		return nil, err
	}
	return updateResultView{
		Result: teamResultView{
			Team: out.Result.Team, Resources: out.Result.Resources, Pruned: nonNil(out.Result.Pruned),
			MissingSecrets: nonNil(out.Result.MissingSecrets), Notes: nonNil(out.Result.Notes),
			Warnings: out.Result.Warnings,
		},
		Cells: append([]initialize.CellUpdate{}, out.Cells...),
	}, nil
}
