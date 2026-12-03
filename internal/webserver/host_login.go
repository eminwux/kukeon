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
	"strings"

	"github.com/eminwux/kukeon/internal/connector/loginidentity"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/team/initialize"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

// The host login routes of Getting started (issue #1878). Detection reads the
// home of the account running kuke serve (the installing user: the service
// unit runs as $SUDO_USER), as the git import does; it never returns
// credential contents. The choice runs the operation `kuke team init
// --identity CONNECTOR=host|standalone` runs (initialize.SetHostLogin) on the
// system teams default and kuke, whose Configs POST /api/configs/connector
// refuses to change by design.

// maxHostLoginBody bounds a host login choice: three short fields.
const maxHostLoginBody = 1 << 10

// hostLoginsView is the detection result Getting started loads.
type hostLoginsView struct {
	Logins []loginidentity.HostLogin `json:"logins"`
	// Warning is the access warning to accept before choosing host.
	Warning string `json:"warning"`
}

// hostLoginRequest is a choice for one harness. Accept confirms the access
// warning; a host choice without it is refused.
type hostLoginRequest struct {
	Connector string `json:"connector"`
	Mode      string `json:"mode"`
	Accept    bool   `json:"accept"`
}

// hostLoginResponse is what a choice did to each team. Error is set when one
// team failed and the others may have changed: the browser shows both, and a
// retry completes the choice.
type hostLoginResponse struct {
	initialize.HostLoginResult

	Error string `json:"error,omitempty"`
}

// hostLogins serves GET /api/connectors/host-logins.
func (a *teamAPI) hostLogins(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, hostLoginsView{
		Logins:  nonNilLogins(loginidentity.DetectHostLogins(a.catalog, a.hostEnv)),
		Warning: loginidentity.HostAccessWarning,
	})
}

func nonNilLogins(in []loginidentity.HostLogin) []loginidentity.HostLogin {
	if in == nil {
		return []loginidentity.HostLogin{}
	}
	return in
}

// setHostLogin serves POST /api/teams/host-login.
func (a *teamAPI) setHostLogin(ctx context.Context, client kukeonv1.Client, r *http.Request) (any, error) {
	var input hostLoginRequest
	if err := decodeJSONBody(r, maxHostLoginBody, &input); err != nil {
		return nil, err
	}
	mode := strings.TrimSpace(input.Mode)
	if mode != initialize.LoginHost && mode != initialize.LoginStandalone {
		return nil, fmt.Errorf("%w: mode must be %s or %s", errdefs.ErrHostLoginChoice,
			initialize.LoginHost, initialize.LoginStandalone)
	}
	if mode == initialize.LoginHost && !input.Accept {
		return nil, fmt.Errorf("%w: accept the access warning first", errdefs.ErrHostLinkUnconfirmed)
	}
	result, err := initialize.SetHostLogin(ctx, a.options(client, false), initialize.HostLoginRequest{
		Connector: input.Connector, Mode: mode, Env: a.hostEnv, Catalog: a.catalog,
		Command: "the choice from Getting started",
	})
	if err != nil {
		if len(result.Teams) == 0 {
			return nil, err
		}
		// Some team failed after the choice started: report what changed.
		return hostLoginResponse{HostLoginResult: result, Error: err.Error()}, nil
	}
	return hostLoginResponse{HostLoginResult: result}, nil
}

// hostLinkRequest links this host's login folder of a connector as its host
// login identity, assigned to nothing (New identity, #1878). Accept confirms
// the access warning.
type hostLinkRequest struct {
	Accept bool `json:"accept"`
}

// hostLinkResponse names the host login identity a link created or found.
type hostLinkResponse struct {
	Name    string `json:"name"`
	Realm   string `json:"realm"`
	Path    string `json:"path"`
	Created bool   `json:"created"`
}

// linkHostLogin serves POST /api/connectors/{connector}/host-link: `kuke
// connector link CONNECTOR` from the browser, for the account running kuke
// serve.
func (a *teamAPI) linkHostLogin(ctx context.Context, client kukeonv1.Client, r *http.Request) (any, error) {
	var input hostLinkRequest
	if err := decodeJSONBody(r, maxHostLoginBody, &input); err != nil {
		return nil, err
	}
	if !input.Accept {
		return nil, fmt.Errorf("%w: accept the access warning first", errdefs.ErrHostLinkUnconfirmed)
	}
	plan, err := loginidentity.PlanLink(ctx, client, a.catalog, loginidentity.LinkRequest{
		Connector: r.PathValue("connector"), Env: a.hostEnv,
	})
	if err != nil {
		return nil, err
	}
	doc, created, err := loginidentity.Link(ctx, client, plan)
	if err != nil {
		return nil, err
	}
	return hostLinkResponse{
		Name:    doc.Metadata.Name,
		Realm:   doc.Metadata.Realm,
		Path:    plan.Found.Dir,
		Created: created,
	}, nil
}

// hostLoginErrorStatus classifies a refused host login choice.
func hostLoginErrorStatus(err error) (int, string, bool) {
	switch {
	case errors.Is(err, errdefs.ErrHostLinkUnconfirmed):
		return http.StatusBadRequest, "host_unconfirmed", true
	case errors.Is(err, errdefs.ErrHostLoginChoice),
		errors.Is(err, errdefs.ErrHostLinkNotAllowed):
		return http.StatusBadRequest, codeInvalidRequest, true
	case errors.Is(err, errdefs.ErrHostLoginNotFound),
		errors.Is(err, errdefs.ErrHostLoginFolder),
		errors.Is(err, errdefs.ErrHostHomeUnclear),
		errors.Is(err, errdefs.ErrVolumeHostUID),
		errors.Is(err, errdefs.ErrNotSameHost):
		return http.StatusConflict, "host_login_unavailable", true
	}
	return 0, "", false
}
