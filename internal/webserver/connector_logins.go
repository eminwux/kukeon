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
	"sync"
	"time"

	"github.com/eminwux/kukeon/internal/connector/loginidentity"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/connector"
)

// Login identities (issue #1685). A connector method that keeps its login in
// the harness state volume has identities too: Volumes tagged with the
// connector. These routes list them, create one, and start the identity cell
// that logs in to one — a short-lived cell that mounts only that Volume and
// runs the harness login, which the browser then opens in the cell terminal.
// Like the rest of the connectors routes they name no connector: everything
// comes from the catalog and from the Volume's own tag. A login file is never
// read — the daemon only reports whether its marker exists.

// loginIdentityView is one login identity as the browser sees it.
type loginIdentityView struct {
	Connector string            `json:"connector"`
	Method    string            `json:"method,omitempty"`
	Volume    v1beta1.VolumeRef `json:"volume"`
	// Exists reports the Volume is on disk; Tagged that it carries the
	// connector tag (a team state volume gets it at its next cell start).
	Exists bool `json:"exists"`
	Tagged bool `json:"tagged"`
	// Login is `logged in`, `empty` or `unknown` (a host identity seen from
	// another host); absent when the connector declares no marker.
	Login *v1beta1.LoginStatus `json:"login,omitempty"`
	// Host marks a host login identity: the harness's own login folder on
	// the host, at HostPath (issue #1877).
	Host     bool   `json:"host,omitempty"`
	HostPath string `json:"hostPath,omitempty"`
	// UsedBy are the Configs whose status names the Volume.
	UsedBy []loginidentity.ConfigRef `json:"usedBy"`
	// Session is the identity cell logging in to the Volume right now, if
	// one is running.
	Session *loginSessionCell `json:"session,omitempty"`
	// StartError is why the last login session the web UI started for the
	// Volume failed to start; the start runs after the login request
	// answered, so this is where its failure is reported.
	StartError string `json:"startError,omitempty"`
}

// loginSessionCell locates an identity cell and its attachable container.
type loginSessionCell struct {
	Realm     string `json:"realm"`
	Space     string `json:"space"`
	Stack     string `json:"stack"`
	Cell      string `json:"cell"`
	Container string `json:"container"`
}

// loginRequest names a login identity of the {connector} in the path.
type loginRequest struct {
	Name   string   `json:"name"`
	Scope  scopeRef `json:"scope"`
	Method string   `json:"method,omitempty"`
}

// loginResult is what creating an identity, or starting its login, returns.
type loginResult struct {
	Identity loginIdentityView `json:"identity"`
	// Created reports that the request created the Volume.
	Created bool `json:"created"`
	// Attached reports that a login session was already running and no
	// second one was started.
	Attached bool `json:"attached,omitempty"`
	// Warning says that the login changes a host folder (issue #1877).
	Warning string `json:"warning,omitempty"`
}

func registerLoginIdentityRoutes(mux *http.ServeMux, dial Dial, api connectorAPI) {
	mux.HandleFunc("GET /api/connectors/logins", resourceRoute(dial, api.loginIdentities))
	mux.HandleFunc("POST /api/connectors/{connector}/logins", resourceRoute(dial, api.createLoginIdentity))
	mux.HandleFunc("POST /api/connectors/{connector}/login", resourceRoute(dial, api.startLogin))
}

// loginIdentities lists every login identity: the tagged Volumes and the
// state volumes Configs log in through, with their login state, the Configs
// using them, and the login session running on each, if any.
func (a connectorAPI) loginIdentities(ctx context.Context, c kukeonv1.Client, _ *http.Request) (any, error) {
	volumes, err := c.ListVolumes(ctx, "", "", "")
	if err != nil {
		return nil, err
	}
	configs, err := c.ListConfigs(ctx, "", "", "")
	if err != nil {
		return nil, err
	}
	identities := loginidentity.Collect(volumes, configs)
	fillHostLogins(ctx, c, a.catalog, identities)
	out := make([]loginIdentityView, 0, len(identities))
	for _, id := range identities {
		view := viewLoginIdentity(id)
		view.Session = runningLoginSession(ctx, c, id.Volume)
		view.StartError = a.starts.failure(id.Volume)
		out = append(out, view)
	}
	return out, nil
}

func viewLoginIdentity(id loginidentity.Identity) loginIdentityView {
	users := id.UsedBy
	if users == nil {
		users = []loginidentity.ConfigRef{}
	}
	return loginIdentityView{
		Connector: id.Connector, Method: id.Method, Volume: id.Volume,
		Exists: id.Exists, Tagged: id.Tagged, Login: id.Login, UsedBy: users,
		Host: id.IsHost(), HostPath: id.HostPath,
	}
}

// fillHostLogins reads the login of every host identity from the folder when
// `kuke serve` runs on kukeond's host, and reports `unknown` otherwise (issue
// #1877).
func fillHostLogins(
	ctx context.Context, c kukeonv1.Client, catalog *connector.Catalog, ids []loginidentity.Identity,
) {
	if !loginidentity.HasHost(ids) {
		return
	}
	same, err := c.SameHost(ctx)
	loginidentity.FillHostLogins(catalog, ids, err == nil && same)
}

// runningLoginSession returns the identity cell of a Volume when it exists and
// is live. A lookup failure reads as "no session": the list is still useful.
func runningLoginSession(ctx context.Context, c kukeonv1.Client, ref v1beta1.VolumeRef) *loginSessionCell {
	realm, space, stack := loginidentity.CellScope(ref)
	name := loginidentity.CellName(ref)
	got, err := c.GetCell(ctx, v1beta1.CellDoc{
		Metadata: v1beta1.CellMetadata{Name: name},
		Spec:     v1beta1.CellSpec{ID: name, RealmID: realm, SpaceID: space, StackID: stack},
	})
	if err != nil || !loginidentity.SessionLive(got) || !loginidentity.IsIdentityCellOf(got.Cell, ref) {
		return nil
	}
	return sessionCell(got.Cell)
}

func sessionCell(cell v1beta1.CellDoc) *loginSessionCell {
	out := &loginSessionCell{
		Realm: cell.Spec.RealmID, Space: cell.Spec.SpaceID, Stack: cell.Spec.StackID, Cell: cell.Metadata.Name,
	}
	if cell.Spec.Tty != nil {
		out.Container = cell.Spec.Tty.Default
	}
	if out.Container == "" {
		for _, container := range cell.Spec.Containers {
			if container.Attachable {
				out.Container = container.ID
				break
			}
		}
	}
	return out
}

// loginInput decodes and checks the body of a login-identity request.
func (a connectorAPI) loginInput(r *http.Request) (loginidentity.Request, error) {
	conn, err := a.find(r)
	if err != nil {
		return loginidentity.Request{}, err
	}
	var input loginRequest
	if err = decodeJSONBody(r, maxConnectorBody, &input); err != nil {
		return loginidentity.Request{}, err
	}
	scope, err := checkScope(input.Scope)
	if err != nil {
		return loginidentity.Request{}, err
	}
	if !safeSegment(input.Name) {
		return loginidentity.Request{}, fmt.Errorf("%w: a login identity needs a safe name", errdefs.ErrConfig)
	}
	if input.Method != "" && !safeSegment(input.Method) {
		return loginidentity.Request{}, fmt.Errorf("%w: unsafe method name", errdefs.ErrConfig)
	}
	return loginidentity.Request{
		Connector: conn.Metadata.Name, Method: input.Method,
		Volume: v1beta1.VolumeRef{Name: input.Name, Realm: scope.Realm, Space: scope.Space, Stack: scope.Stack},
	}, nil
}

// createLoginIdentity creates a login identity — the tagged, retained Volume
// — without logging in ("New login identity").
func (a connectorAPI) createLoginIdentity(ctx context.Context, c kukeonv1.Client, r *http.Request) (any, error) {
	req, err := a.loginInput(r)
	if err != nil {
		return nil, err
	}
	volume, created, err := loginidentity.Ensure(ctx, c, a.catalog, req)
	if err != nil {
		return nil, loginError(err)
	}
	return loginResult{Identity: a.identityOf(ctx, c, volume), Created: created}, nil
}

// startLogin makes sure the identity exists and an identity cell is logging
// in to it, and returns the cell's coordinates for the browser to attach to
// ("Log in" / "Log in again"). A session already running is returned as it
// is, so a second click attaches instead of starting another.
//
// The answer does not wait for the cell to start: starting it includes the
// image pull, and the browser shows the cell's starting screen meanwhile
// instead of a busy button. The start runs in the background with its own
// client and deadline, and a failure is reported in the identity list
// (StartError).
func (a connectorAPI) startLogin(ctx context.Context, c kukeonv1.Client, r *http.Request) (any, error) {
	req, err := a.loginInput(r)
	if err != nil {
		return nil, err
	}
	asked := time.Now()
	prepared, err := loginidentity.Prepare(ctx, c, a.catalog, req)
	if err != nil {
		return nil, loginError(err)
	}
	session := prepared.Session
	ref := v1beta1.VolumeRef(session.Volume.Metadata)
	if session.Attached {
		a.starts.joined(ref, asked)
	} else {
		a.starts.launch(context.WithoutCancel(ctx), a.dial, ref, prepared)
	}
	identity := a.identityOf(ctx, c, session.Volume)
	identity.Session = sessionCell(session.Cell)
	return loginResult{
		Identity: identity, Created: session.VolumeCreated, Attached: session.Attached,
		Warning: loginidentity.HostLoginWarning(session.Volume),
	}, nil
}

// loginStartTimeout bounds a login session start run in the background: long
// enough for a first pull of a harness image.
const loginStartTimeout = 10 * time.Minute

// loginFailureTTL is how long a start failure stays reported.
const loginFailureTTL = time.Hour

// loginStarts tracks the login sessions startLogin starts in the background:
// the last start of each identity, and why it failed, if it did.
type loginStarts struct {
	mu   sync.Mutex
	last map[string]loginStart
}

type loginStart struct {
	nonce string
	err   string
	at    time.Time
}

func newLoginStarts() *loginStarts { return &loginStarts{last: map[string]loginStart{}} }

// launch starts the prepared identity cell in the background. It replaces
// the identity's last start, so an earlier failure is no longer reported.
func (s *loginStarts) launch(ctx context.Context, dial Dial, ref v1beta1.VolumeRef, prepared loginidentity.Prepared) {
	key := loginidentity.IdentityKey(ref)
	s.mu.Lock()
	s.last[key] = loginStart{nonce: prepared.Nonce, at: time.Now()}
	s.mu.Unlock()
	go func() {
		startCtx, cancel := context.WithTimeout(ctx, loginStartTimeout)
		defer cancel()
		err := startPrepared(startCtx, dial, prepared)
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.last[key].nonce != prepared.Nonce {
			return // a newer start owns the identity
		}
		if err == nil {
			delete(s.last, key)
			return
		}
		s.last[key] = loginStart{nonce: prepared.Nonce, err: loginError(err).Error(), at: time.Now()}
		for other, start := range s.last {
			if time.Since(start.at) > loginFailureTTL {
				delete(s.last, other)
			}
		}
	}()
}

// joined drops the start failure an identity had when a login joined a
// session already running for it (one the CLI started, say): that session
// did start. A start still running keeps its entry, and a failure recorded
// after asked — when the join began — may be the joined session's own.
func (s *loginStarts) joined(ref v1beta1.VolumeRef, asked time.Time) {
	key := loginidentity.IdentityKey(ref)
	s.mu.Lock()
	defer s.mu.Unlock()
	if start, ok := s.last[key]; ok && start.err != "" && start.at.Before(asked) {
		delete(s.last, key)
	}
}

func startPrepared(ctx context.Context, dial Dial, prepared loginidentity.Prepared) error {
	client, err := dial(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	_, err = loginidentity.Launch(ctx, client, prepared)
	return err
}

// failure is the last start failure of an identity; empty when its last
// start succeeded, is still running, or failed too long ago, or when a login
// has joined a running session since.
func (s *loginStarts) failure(ref v1beta1.VolumeRef) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	start := s.last[loginidentity.IdentityKey(ref)]
	if start.err == "" || time.Since(start.at) > loginFailureTTL {
		return ""
	}
	return start.err
}

// identityOf describes one Volume as a login identity, with the Configs using
// it. Listing the Configs is best-effort: the identity is what was asked for.
func (a connectorAPI) identityOf(ctx context.Context, c kukeonv1.Client, volume v1beta1.VolumeDoc) loginIdentityView {
	md := volume.Metadata
	ref := v1beta1.VolumeRef(md)
	configs, _ := c.ListConfigs(ctx, md.Realm, "", "")
	ids := loginidentity.Collect([]v1beta1.VolumeDoc{volume}, configs)
	fillHostLogins(ctx, c, a.catalog, ids)
	for _, id := range ids {
		if id.Volume == ref {
			return viewLoginIdentity(id)
		}
	}
	return loginIdentityView{
		Connector: volume.Spec.Connector, Method: volume.Spec.Method, Volume: ref,
		Exists: true, Tagged: volume.Spec.IsLoginIdentity(), Login: volume.Status.Login,
		UsedBy: []loginidentity.ConfigRef{},
	}
}

// loginError classifies a login-identity failure as a config error unless it
// is one the UI already knows how to show.
func loginError(err error) error { return renderError(err) }
