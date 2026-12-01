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

	intconnector "github.com/eminwux/kukeon/internal/connector"
	"github.com/eminwux/kukeon/internal/connector/githubtoken"
	"github.com/eminwux/kukeon/internal/errdefs"
)

// The account a GitHub token belongs to (POST /api/connectors/{connector}/account):
// the identity form fills a git identity's commit author from it, and storing
// a token records the login it was checked against. The token is sent in the
// body, goes only to GitHub, and is never stored, logged or echoed by this
// route.

// githubAPI is where token accounts are looked up.
type githubAPI struct {
	base   string
	client *http.Client
}

// defaultGitHubAPI is the GitHub API every handler looks accounts up on; the
// package's tests point it at a fake (TestMain) so none reaches GitHub.
//
//nolint:gochecknoglobals // process-wide endpoint, replaced only by tests.
var defaultGitHubAPI = githubAPI{base: intconnector.GitHubAPI}

type accountRequest struct {
	Value string `json:"value"`
}

// accountHandler answers the account of a token of the github connector.
func (a connectorAPI) accountHandler(w http.ResponseWriter, r *http.Request) {
	conn, err := a.find(r)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if conn.Metadata.Name != intconnector.GitHubIdentityTag {
		writeAPIError(w, fmt.Errorf("%w: connector %q has no account lookup", errdefs.ErrConfig, conn.Metadata.Name))
		return
	}
	var input accountRequest
	if err = decodeJSONBody(r, maxConnectorBody, &input); err != nil {
		writeAPIError(w, err)
		return
	}
	account, err := githubtoken.LookupAccount(r.Context(), a.github.client, a.github.base, input.Value)
	if err != nil {
		writeAPIError(w, redactCreationError(err, []string{input.Value}))
		return
	}
	writeJSON(w, http.StatusOK, account)
}

// tokenAccount is the login a token belongs to, for the identity that stores
// it; empty when the lookup fails — the token is stored either way.
func (a connectorAPI) tokenAccount(ctx context.Context, token string) string {
	account, err := githubtoken.LookupAccount(ctx, a.github.client, a.github.base, token)
	if err != nil {
		return ""
	}
	return account.Login
}

// accountErrorStatus maps a lookup failure to its HTTP status and code.
func accountErrorStatus(err error) (int, string, bool) {
	switch {
	case errors.Is(err, errdefs.ErrGitHubTokenRefused):
		return http.StatusUnprocessableEntity, "token_refused", true
	case errors.Is(err, errdefs.ErrGitHubUnavailable):
		return http.StatusBadGateway, "github_unavailable", true
	}
	return 0, "", false
}
