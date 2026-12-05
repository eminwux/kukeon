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

	"github.com/eminwux/kukeon/internal/agent"
	"github.com/eminwux/kukeon/internal/errdefs"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// New Shell (issue #1917).
//
//	POST /api/shells   store a Config against the shell harness Blueprint,
//	                   create its first cell and start it
func registerShellRoutes(mux *http.ServeMux, dial Dial) {
	mux.HandleFunc("POST /api/shells", createShellHandler(dial))
}

type createShellRequest struct {
	Image   string   `json:"image"`
	Command string   `json:"command"`
	Name    string   `json:"name"`
	Realm   string   `json:"realm"`
	Space   string   `json:"space,omitempty"`
	Stack   string   `json:"stack,omitempty"`
	Sources []string `json:"sources,omitempty"`
	Project string   `json:"project,omitempty"`
	// CreateRequest is the ID of this create request, stamped on the cell
	// as kukeon.io/create-request. Required: the page follows the cell by it
	// while kukeond pulls the image.
	CreateRequest string `json:"createRequest"`
}

// createShellHandler is New Shell: the Config and the cell are made under
// creationTimeout, during which kukeond pulls an image that is not stored,
// and the cell is then started under the lifecycle timeout. A failure after
// the Config is stored keeps it and reports the step (agent.StepError), and
// the cell the step left when there is one.
func createShellHandler(dial Dial) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input createShellRequest
		if err := decodeJSON(r, &input); err != nil {
			writeAPIError(w, err)
			return
		}
		if input.CreateRequest == "" {
			writeAPIError(w, fmt.Errorf("%w: createRequest is required", errdefs.ErrConfig))
			return
		}
		if err := checkCreateRequest(input.CreateRequest); err != nil {
			writeAPIError(w, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), lifecycleTimeout)
		defer cancel()
		client, err := dial(ctx)
		if err != nil {
			writeAPIError(w, err)
			return
		}
		defer func() { _ = client.Close() }()

		createCtx, cancelCreate := context.WithTimeout(ctx, creationTimeout)
		cfg, err := agent.StoreShellConfig(createCtx, client, agent.ShellRequest{
			Image: input.Image, Command: input.Command, Name: input.Name,
			Realm: input.Realm, Space: input.Space, Stack: input.Stack,
			Sources: input.Sources, Project: input.Project,
		}, agent.Options{})
		var cell v1beta1.CellDoc
		if err == nil {
			cell, err = agent.CreateShellCell(createCtx, client, cfg.Metadata, input.Name, input.CreateRequest)
		}
		cancelCreate()
		if err == nil {
			cell, err = agent.StartCell(ctx, client, cfg.Metadata, cell)
		}
		if err != nil {
			writeAPIError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"config": configRef(cfg.Metadata), "cell": redactCell(cell)})
	}
}
