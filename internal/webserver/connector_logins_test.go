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
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eminwux/kukeon/internal/connector/loginidentity"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/connector/connectortest"
)

// loginClient stands in for kukeond behind the login-identity routes: the
// Volumes, Configs and cells it serves, and the cells it was asked to create.
type loginClient struct {
	connectorClient

	// mu guards the maps: the web server starts a login cell in the
	// background, while the test reads them.
	mu      sync.Mutex
	volumes map[string]v1beta1.VolumeDoc // "realm/space/stack/name"
	cells   map[string]v1beta1.CellDoc   // "realm/space/stack/name"
	started []v1beta1.CellDoc
	// startErr, when set, is the error a create returns after storing the
	// cell, as a start whose container exits at once does.
	startErr func(cell string) error
	// hold, when set, keeps a create from answering until it is closed —
	// after storing the cell, as a start pulling its image does.
	hold chan struct{}
}

// startedCells returns the cells the client was asked to create so far.
func (c *loginClient) startedCells() []v1beta1.CellDoc {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]v1beta1.CellDoc{}, c.started...)
}

// cellCount returns how many cells the client holds.
func (c *loginClient) cellCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.cells)
}

// waitFor polls cond until it holds: a login cell starts after the request
// that started it answered.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func volumeDocKey(md v1beta1.VolumeMetadata) string {
	return md.Realm + "/" + md.Space + "/" + md.Stack + "/" + md.Name
}

func cellDocKey(doc v1beta1.CellDoc) string {
	return doc.Spec.RealmID + "/" + doc.Spec.SpaceID + "/" + doc.Spec.StackID + "/" + doc.Metadata.Name
}

func (c *loginClient) ListVolumes(context.Context, string, string, string) ([]v1beta1.VolumeDoc, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]v1beta1.VolumeDoc, 0, len(c.volumes))
	for _, volume := range c.volumes {
		out = append(out, volume)
	}
	return out, nil
}

func (c *loginClient) GetVolume(_ context.Context, doc v1beta1.VolumeDoc) (kukeonv1.GetVolumeResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	volume, ok := c.volumes[volumeDocKey(doc.Metadata)]
	return kukeonv1.GetVolumeResult{Volume: volume, MetadataExists: ok}, nil
}

func (c *loginClient) CreateVolume(_ context.Context, doc v1beta1.VolumeDoc) (kukeonv1.CreateVolumeResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.volumes == nil {
		c.volumes = map[string]v1beta1.VolumeDoc{}
	}
	if doc.Spec.LoginMarker != "" {
		doc.Status.Login = &v1beta1.LoginStatus{State: v1beta1.LoginStateEmpty}
	}
	c.volumes[volumeDocKey(doc.Metadata)] = doc
	return kukeonv1.CreateVolumeResult{Volume: doc, Created: true}, nil
}

func (c *loginClient) ListRealms(context.Context) ([]v1beta1.RealmDoc, error) {
	return []v1beta1.RealmDoc{c.realm}, nil
}

func (c *loginClient) GetCell(_ context.Context, doc v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cell, ok := c.cells[cellDocKey(doc)]
	if !ok {
		return kukeonv1.GetCellResult{}, errdefs.ErrCellNotFound
	}
	return kukeonv1.GetCellResult{Cell: cell, MetadataExists: true, RootContainerTaskRunning: true}, nil
}

func (c *loginClient) CreateCell(_ context.Context, doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
	c.mu.Lock()
	if c.cells == nil {
		c.cells = map[string]v1beta1.CellDoc{}
	}
	c.cells[cellDocKey(doc)] = doc
	c.started = append(c.started, doc)
	hold := c.hold
	c.mu.Unlock()
	if hold != nil {
		<-hold
	}
	if c.startErr != nil {
		return kukeonv1.CreateCellResult{}, c.startErr(doc.Metadata.Name)
	}
	return kukeonv1.CreateCellResult{Cell: doc}, nil
}

func (c *loginClient) DeleteCell(_ context.Context, doc v1beta1.CellDoc) (kukeonv1.DeleteCellResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.cells, cellDocKey(doc))
	return kukeonv1.DeleteCellResult{}, nil
}

// loginConnectorName is a connector of the catalog with a login method, so no
// test names one.
func loginConnectorName(t *testing.T) string {
	t.Helper()
	for _, conn := range connectortest.Catalog(t).Connectors {
		if _, ok := conn.LoginMethod(""); ok {
			return conn.Metadata.Name
		}
	}
	t.Fatal("the catalog has no connector with a login method")
	return ""
}

func loginHandler(t *testing.T, c *loginClient) http.Handler {
	t.Helper()
	policy, err := parseAccessPolicy("http://localhost:5129")
	if err != nil {
		t.Fatal(err)
	}
	handler, err := newHandlerWithCatalog(
		policy, "test", func(context.Context) (kukeonv1.Client, error) { return c, nil }, connectortest.Catalog(t))
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

// TestLoginIdentitiesList: the list carries every login identity — a tagged
// Volume, and the untagged state volume a Config logs in through — with its
// login state and the Configs using it; a plain Volume is not one. The catalog
// marks the methods the browser can log in to.
func TestLoginIdentitiesList(t *testing.T) {
	name := loginConnectorName(t)
	team := v1beta1.VolumeRef{Name: "kukeon-dev-state", Realm: "dev", Space: "teams", Stack: "kukeon"}
	c := &loginClient{connectorClient: *devScopes()}
	c.volumes = map[string]v1beta1.VolumeDoc{
		"dev///personal": {
			Metadata: v1beta1.VolumeMetadata{Name: "personal", Realm: "dev"},
			Spec:     v1beta1.VolumeSpec{Connector: name, Method: "login", LoginMarker: "marker"},
			Status:   v1beta1.VolumeStatus{Login: &v1beta1.LoginStatus{State: v1beta1.LoginStateEmpty}},
		},
		"dev/teams/kukeon/kukeon-dev-state": {
			Metadata: v1beta1.VolumeMetadata{Name: team.Name, Realm: "dev", Space: "teams", Stack: "kukeon"},
		},
		"dev///scratch": {Metadata: v1beta1.VolumeMetadata{Name: "scratch", Realm: "dev"}},
	}
	c.configs = []v1beta1.CellConfigDoc{{
		Metadata: v1beta1.CellConfigMetadata{Name: "kukeon-dev", Realm: "dev", Space: "teams", Stack: "kukeon"},
		Status: &v1beta1.CellConfigStatus{Connectors: []v1beta1.ConnectorStatus{{
			Connector: name, Method: "login", Delivery: v1beta1.ConnectorDeliveryStateVolume,
			State: v1beta1.ConnectorResolved, Volume: team.Name, VolumeRef: &team,
			Login: &v1beta1.LoginStatus{State: v1beta1.LoginStateLoggedIn},
		}}},
	}}
	handler := loginHandler(t, c)

	w := connectorRequest(t, handler, http.MethodGet, "/api/connectors/logins", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body)
	}
	got := decodeBody[[]loginIdentityView](t, w)
	if len(got) != 2 {
		t.Fatalf("identities = %+v, want the tagged volume and the team state volume", got)
	}
	byName := map[string]loginIdentityView{}
	for _, id := range got {
		byName[id.Volume.Name] = id
	}
	personal, teamID := byName["personal"], byName[team.Name]
	if personal.Connector != name || !personal.Tagged || personal.Login == nil ||
		personal.Login.State != v1beta1.LoginStateEmpty || len(personal.UsedBy) != 0 {
		t.Errorf("personal = %+v, want a tagged, empty identity nothing uses", personal)
	}
	if teamID.Connector != name || teamID.Tagged || !teamID.Exists || teamID.Login == nil ||
		teamID.Login.State != v1beta1.LoginStateLoggedIn ||
		len(teamID.UsedBy) != 1 || teamID.UsedBy[0].Name != "kukeon-dev" {
		t.Errorf("team volume = %+v, want an untagged, logged-in identity used by kukeon-dev", teamID)
	}
	if personal.Session != nil || teamID.Session != nil {
		t.Errorf("no login runs, but a session is reported: %+v / %+v", personal.Session, teamID.Session)
	}

	catalog := decodeBody[[]connectorView](t, connectorRequest(t, handler, http.MethodGet, "/api/connectors", ""))
	logins := 0
	for _, conn := range catalog {
		for _, method := range conn.Methods {
			if method.Login {
				logins++
				if method.Delivery != v1beta1.ConnectorDeliveryStateVolume {
					t.Errorf("%s/%s is marked a login without stateVolume delivery", conn.Name, method.Name)
				}
			}
		}
	}
	if logins == 0 {
		t.Error("the catalog marks no method as a login")
	}
}

// TestLoginIdentityRolesInUsedBy: each Config in usedBy names the team role
// it runs (issue #1790), `<team>/<role>` from its labels, or from the
// kukeon.io/agent-team annotation of a New agent copy, so the Identities page
// needs no second read per row. A Volume two roles share names both; a Config
// outside a team names none.
func TestLoginIdentityRolesInUsedBy(t *testing.T) {
	name := loginConnectorName(t)
	shared := v1beta1.VolumeRef{Name: "work-max", Realm: "dev"}
	uses := func(cfg string, labels, annotations map[string]string) v1beta1.CellConfigDoc {
		return v1beta1.CellConfigDoc{
			Metadata: v1beta1.CellConfigMetadata{
				Name: cfg, Realm: "dev", Labels: labels, Annotations: annotations,
			},
			Status: &v1beta1.CellConfigStatus{Connectors: []v1beta1.ConnectorStatus{{
				Connector: name, Method: "login", Delivery: v1beta1.ConnectorDeliveryStateVolume,
				State: v1beta1.ConnectorResolved, Volume: shared.Name, VolumeRef: &shared,
			}}},
		}
	}
	c := &loginClient{connectorClient: *devScopes()}
	c.volumes = map[string]v1beta1.VolumeDoc{
		"dev///work-max": {
			Metadata: v1beta1.VolumeMetadata{Name: shared.Name, Realm: "dev"},
			Spec:     v1beta1.VolumeSpec{Connector: name, Method: "login", LoginMarker: "marker"},
		},
	}
	c.configs = []v1beta1.CellConfigDoc{
		uses("kukeon-dev", map[string]string{v1beta1.LabelTeam: "kukeon", v1beta1.LabelRole: "dev"}, nil),
		uses("kuke-majordomo", map[string]string{v1beta1.LabelTeam: "kuke", v1beta1.LabelRole: "majordomo"}, nil),
		uses("my-agent", map[string]string{v1beta1.LabelRole: "agent"},
			map[string]string{v1beta1.AnnotationAgentTeam: "default"}),
		uses("plain", nil, nil),
	}
	w := connectorRequest(t, loginHandler(t, c), http.MethodGet, "/api/connectors/logins", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body)
	}
	got := decodeBody[[]loginIdentityView](t, w)
	if len(got) != 1 {
		t.Fatalf("identities = %+v, want the one shared Volume", got)
	}
	roles := map[string]string{}
	for _, user := range got[0].UsedBy {
		roles[user.Name] = user.Role
	}
	want := map[string]string{
		"kukeon-dev": "kukeon/dev", "kuke-majordomo": "kuke/majordomo", "my-agent": "default/agent", "plain": "",
	}
	if !reflect.DeepEqual(roles, want) {
		t.Errorf("usedBy roles = %v, want %v", roles, want)
	}
	if body := w.Body.String(); strings.Count(body, `"role":`) != 3 {
		t.Errorf("a Config outside a team carries a role in %s", body)
	}
}

// TestLoginIdentityCreateAndLogin: "New login identity" creates the tagged,
// retained Volume and no cell; "Log in" starts the identity cell — mounting
// only that Volume — and returns its coordinates; a second "Log in" while the
// session runs returns the same cell instead of starting another.
//
//nolint:gocyclo,cyclop // one identity followed through create, login and a second login.
func TestLoginIdentityCreateAndLogin(t *testing.T) {
	name := loginConnectorName(t)
	c := &loginClient{connectorClient: *devScopes()}
	handler := loginHandler(t, c)
	body := `{"name":"personal-max","scope":{"realm":"dev"}}`

	w := connectorRequest(t, handler, http.MethodPost, "/api/connectors/"+name+"/logins", body)
	if w.Code != http.StatusOK {
		t.Fatalf("create status=%d body=%s", w.Code, w.Body)
	}
	created := decodeBody[loginResult](t, w)
	volume, ok := c.volumes["dev///personal-max"]
	if !ok || !created.Created || created.Identity.Session != nil || len(c.started) != 0 {
		t.Fatalf("create = %+v, volumes = %+v, started = %d; want the volume and no cell",
			created, c.volumes, len(c.started))
	}
	if volume.Spec.Connector != name || volume.Spec.LoginMarker == "" ||
		volume.Spec.ReclaimPolicy != v1beta1.ReclaimRetain {
		t.Errorf("volume spec = %+v, want the tag, the marker and Retain", volume.Spec)
	}

	w = connectorRequest(t, handler, http.MethodPost, "/api/connectors/"+name+"/login", body)
	if w.Code != http.StatusOK {
		t.Fatalf("login status=%d body=%s", w.Code, w.Body)
	}
	first := decodeBody[loginResult](t, w)
	waitFor(t, "the identity cell to start", func() bool { return len(c.startedCells()) == 1 })
	if first.Created || first.Attached || first.Identity.Session == nil {
		t.Fatalf("login = %+v; want one new session on the existing volume", first)
	}
	cell := c.startedCells()[0]
	session := first.Identity.Session
	if session.Cell != cell.Metadata.Name || session.Realm != "dev" || session.Container == "" {
		t.Errorf("session = %+v, want the coordinates of cell %q", session, cell.Metadata.Name)
	}
	container := cell.Spec.Containers[0]
	want := v1beta1.VolumeRef{Name: "personal-max", Realm: "dev"}
	if !cell.Spec.AutoDelete || len(cell.Spec.Containers) != 1 || len(container.Volumes) != 1 ||
		container.Volumes[0].VolumeRef == nil || *container.Volumes[0].VolumeRef != want ||
		len(container.Secrets) != 0 || len(container.Repos) != 0 || cell.Spec.Provenance != nil {
		t.Errorf("identity cell = %+v, want a self-deleting cell with only the identity volume", cell.Spec)
	}

	w = connectorRequest(t, handler, http.MethodPost, "/api/connectors/"+name+"/login", body)
	second := decodeBody[loginResult](t, w)
	if w.Code != http.StatusOK || !second.Attached || len(c.startedCells()) != 1 ||
		second.Identity.Session == nil || second.Identity.Session.Cell != session.Cell {
		t.Fatalf(
			"second login = %+v (status %d), started = %d; want the running session",
			second,
			w.Code,
			len(c.startedCells()),
		)
	}

	listed := decodeBody[[]loginIdentityView](t,
		connectorRequest(t, handler, http.MethodGet, "/api/connectors/logins", ""))
	if len(listed) != 1 || listed[0].Session == nil || listed[0].Session.Cell != session.Cell {
		t.Errorf("list = %+v, want the identity with its running session", listed)
	}
}

// TestLoginIdentityImmediateExit: a login whose identity cell's container
// exits within the startup grace window still answers with the session — the
// start runs after the answer — and the identity list then reports the
// container's last output, with no `kuke log` pointer at the cell the failed
// start removed (issue #1825). A new login clears the reported failure.
func TestLoginIdentityImmediateExit(t *testing.T) {
	const exitLine = "error: this CPU is missing SSE4.2 support, which Bun requires."
	name := loginConnectorName(t)
	c := &loginClient{connectorClient: *devScopes()}
	c.startErr = func(cell string) error {
		return kukeonv1.FromAPIError(&kukeonv1.APIError{
			Kind: "CreateCell",
			Message: "failed to start cell containers: cell wound down immediately after start: cell \"" + cell +
				"\": container \"login\" exited within startup grace window (task status=stopped); run `kuke log " +
				cell + " --container login` for details; last output:\n  " + exitLine,
		})
	}
	handler := loginHandler(t, c)
	body := `{"name":"personal","scope":{"realm":"dev"}}`

	w := connectorRequest(t, handler, http.MethodPost, "/api/connectors/"+name+"/login", body)
	if w.Code != http.StatusOK || decodeBody[loginResult](t, w).Identity.Session == nil {
		t.Fatalf("login status=%d body=%s, want the session", w.Code, w.Body)
	}
	var failure string
	waitFor(t, "the start failure", func() bool {
		listed := decodeBody[[]loginIdentityView](t,
			connectorRequest(t, handler, http.MethodGet, "/api/connectors/logins", ""))
		if len(listed) == 1 {
			failure = listed[0].StartError
		}
		return failure != ""
	})
	if !strings.HasSuffix(failure, "; last output:\n  "+exitLine) {
		t.Errorf("start error %q does not end with the container's output", failure)
	}
	if strings.Contains(failure, "kuke log") {
		t.Errorf("start error %q points at kuke log for the removed cell", failure)
	}
	if n := c.cellCount(); n != 0 {
		t.Errorf("%d cells left, want the failed identity cell removed", n)
	}

	c.mu.Lock()
	c.startErr, c.hold = nil, make(chan struct{})
	c.mu.Unlock()
	connectorRequest(t, handler, http.MethodPost, "/api/connectors/"+name+"/login", body)
	listed := decodeBody[[]loginIdentityView](t,
		connectorRequest(t, handler, http.MethodGet, "/api/connectors/logins", ""))
	close(c.hold)
	if len(listed) != 1 || listed[0].StartError != "" {
		t.Errorf("list after a new login = %+v, want no start error", listed)
	}
}

// TestLoginJoinClearsStartError: a login that joins a session started
// elsewhere — here by another server, as by the CLI — drops the failure of an
// earlier start: the session it joined did start.
func TestLoginJoinClearsStartError(t *testing.T) {
	name := loginConnectorName(t)
	c := &loginClient{connectorClient: *devScopes()}
	c.startErr = func(string) error { return errors.New("image pull failed") }
	handler := loginHandler(t, c)
	login := func(h http.Handler) loginResult {
		t.Helper()
		w := connectorRequest(t, h, http.MethodPost, "/api/connectors/"+name+"/login",
			`{"name":"personal","scope":{"realm":"dev"}}`)
		if w.Code != http.StatusOK {
			t.Fatalf("login status=%d body=%s", w.Code, w.Body)
		}
		return decodeBody[loginResult](t, w)
	}
	startError := func() string {
		t.Helper()
		listed := decodeBody[[]loginIdentityView](t,
			connectorRequest(t, handler, http.MethodGet, "/api/connectors/logins", ""))
		if len(listed) != 1 {
			t.Fatalf("list = %+v, want the identity", listed)
		}
		return listed[0].StartError
	}

	login(handler)
	waitFor(t, "the start failure", func() bool { return startError() != "" })

	c.mu.Lock()
	c.startErr = nil
	c.mu.Unlock()
	if other := login(loginHandler(t, c)); other.Attached {
		t.Fatalf("login elsewhere = %+v, want a new session", other)
	}
	waitFor(t, "the session started elsewhere", func() bool { return c.cellCount() == 1 })
	if startError() == "" {
		t.Fatal("the failure is gone before the join, so the join is not what clears it")
	}
	if joined := login(handler); !joined.Attached {
		t.Fatalf("login = %+v, want the running session joined", joined)
	}
	if got := startError(); got != "" {
		t.Errorf("start error after the join = %q, want none", got)
	}
}

// TestLoginStartsJoinedKeepsOtherEntries: a join drops only a failure from
// before it. A start still running keeps its entry, so its failure is still
// reported, and so does a failure recorded while the join was under way.
func TestLoginStartsJoinedKeepsOtherEntries(t *testing.T) {
	ref := v1beta1.VolumeRef{Name: "personal", Realm: "dev"}
	key := loginidentity.IdentityKey(ref)
	asked := time.Now()
	for name, tc := range map[string]struct {
		start loginStart
		kept  bool
	}{
		"an earlier failure":        {loginStart{nonce: "a", err: "failed", at: asked.Add(-time.Minute)}, false},
		"a start still running":     {loginStart{nonce: "a", at: asked.Add(-time.Minute)}, true},
		"a failure during the join": {loginStart{nonce: "a", err: "failed", at: asked.Add(time.Millisecond)}, true},
	} {
		t.Run(name, func(t *testing.T) {
			starts := newLoginStarts()
			starts.last[key] = tc.start
			starts.joined(ref, asked)
			if _, kept := starts.last[key]; kept != tc.kept {
				t.Errorf("entry kept = %v, want %v", kept, tc.kept)
			}
		})
	}
}

// TestLoginAnswersBeforeTheCellStarts: the login answers with the session
// while the identity cell is still starting (an image pull), so the browser
// can open the cell's starting screen at once.
func TestLoginAnswersBeforeTheCellStarts(t *testing.T) {
	name := loginConnectorName(t)
	c := &loginClient{connectorClient: *devScopes(), hold: make(chan struct{})}
	defer close(c.hold)
	handler := loginHandler(t, c)

	done := make(chan *loginResult, 1)
	go func() {
		w := connectorRequest(t, handler, http.MethodPost, "/api/connectors/"+name+"/login",
			`{"name":"personal","scope":{"realm":"dev"}}`)
		if w.Code != http.StatusOK {
			t.Errorf("login status=%d body=%s", w.Code, w.Body)
			done <- nil
			return
		}
		result := decodeBody[loginResult](t, w)
		done <- &result
	}()
	select {
	case result := <-done:
		if result == nil || result.Identity.Session == nil || result.Identity.Session.Cell == "" {
			t.Fatalf("login = %+v, want the session's coordinates", result)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the login waited for the identity cell to start")
	}
	waitFor(t, "the identity cell to be created", func() bool { return len(c.startedCells()) == 1 })
}

// TestLoginIdentityRejections: a connector without a login method, an unknown
// connector, an unsafe name or scope, and a Volume that is another connector's
// are refused, and no cell is started.
func TestLoginIdentityRejections(t *testing.T) {
	name := loginConnectorName(t)
	c := &loginClient{connectorClient: *devScopes()}
	c.volumes = map[string]v1beta1.VolumeDoc{"dev///taken": {
		Metadata: v1beta1.VolumeMetadata{Name: "taken", Realm: "dev"},
		Spec:     v1beta1.VolumeSpec{Connector: "something-else", Method: "login"},
	}}
	handler := loginHandler(t, c)
	for label, tc := range map[string]struct{ connector, body, want string }{
		"no login method":   {connectortest.Name, `{"name":"x","scope":{"realm":"dev"}}`, "no method that keeps a login"},
		"unknown connector": {"nope", `{"name":"x","scope":{"realm":"dev"}}`, "unknown connector"},
		"unsafe name":       {name, `{"name":"../x","scope":{"realm":"dev"}}`, "safe name"},
		"no name":           {name, `{"name":"","scope":{"realm":"dev"}}`, "safe name"},
		"unsafe scope":      {name, `{"name":"x","scope":{"realm":"../dev"}}`, ""},
		"another connector": {name, `{"name":"taken","scope":{"realm":"dev"}}`, "something-else"},
	} {
		t.Run(label, func(t *testing.T) {
			for _, action := range []string{"logins", "login"} {
				w := connectorRequest(t, handler, http.MethodPost,
					"/api/connectors/"+tc.connector+"/"+action, tc.body)
				if w.Code != http.StatusBadRequest {
					t.Fatalf("%s: status=%d body=%s, want 400", action, w.Code, w.Body)
				}
				if !strings.Contains(w.Body.String(), tc.want) {
					t.Errorf("%s: body %s does not mention %q", action, w.Body, tc.want)
				}
			}
			if started := c.startedCells(); len(started) != 0 {
				t.Errorf("a cell was started: %+v", started)
			}
		})
	}
}

// TestPickLoginIdentityForConfig: picking a login identity for a Config
// writes it as the Config's state volume, scope included, and leaves the
// other values alone; a Volume of another connector, one that does not exist,
// and clearing the pick are refused.
func TestPickLoginIdentityForConfig(t *testing.T) {
	name := loginConnectorName(t)
	c := &loginClient{connectorClient: *devScopes()}
	own := v1beta1.VolumeRef{Name: "mine-state", Realm: "dev", Space: "default", Stack: "default"}
	c.configs = []v1beta1.CellConfigDoc{{
		APIVersion: v1beta1.APIVersionV1Beta1, Kind: v1beta1.KindCellConfig,
		Metadata: v1beta1.CellConfigMetadata{Name: "mine", Realm: "dev"},
		Spec: v1beta1.CellConfigSpec{
			Blueprint: v1beta1.CellConfigBlueprintRef{Name: "bp", Realm: "dev"},
			Values: map[string]string{
				"KEEP": "me", "STATE_VOLUME": own.Name, "STATE_VOLUME_REALM": own.Realm,
				"STATE_VOLUME_SPACE": own.Space, "STATE_VOLUME_STACK": own.Stack,
			},
		},
		Status: &v1beta1.CellConfigStatus{Connectors: []v1beta1.ConnectorStatus{{
			Connector: name, Method: "login", Delivery: v1beta1.ConnectorDeliveryStateVolume,
			State: v1beta1.ConnectorResolved, Volume: own.Name, VolumeRef: &own,
		}}},
	}}
	c.volumes = map[string]v1beta1.VolumeDoc{
		"dev///personal-max": {
			Metadata: v1beta1.VolumeMetadata{Name: "personal-max", Realm: "dev"},
			Spec:     v1beta1.VolumeSpec{Connector: name, Method: "login"},
		},
		"dev///taken": {
			Metadata: v1beta1.VolumeMetadata{Name: "taken", Realm: "dev"},
			Spec:     v1beta1.VolumeSpec{Connector: "something-else", Method: "login"},
		},
	}
	handler := loginHandler(t, c)
	pick := func(identity string) int {
		w := connectorRequest(t, handler, http.MethodPost, "/api/configs/connector",
			`{"config":{"name":"mine","realm":"dev"},"connector":"`+name+`","identity":`+identity+`}`)
		return w.Code
	}

	// The daemon stores a pick another role uses, with a warning (#1789); the
	// warning comes back beside the saved Config for the web UI to show.
	const warning = `config "mine": volume "personal-max" is also the login identity of role dev`
	c.applyWarnings = map[string][]string{string(v1beta1.KindCellConfig): {warning}}
	w := connectorRequest(
		t,
		handler,
		http.MethodPost,
		"/api/configs/connector",
		`{"config":{"name":"mine","realm":"dev"},"connector":"`+name+`","identity":{"name":"personal-max","realm":"dev"}}`,
	)
	if w.Code != http.StatusOK {
		t.Fatalf("pick status=%d %s", w.Code, w.Body)
	}
	var saved struct {
		v1beta1.CellConfigDoc

		Warnings []string `json:"warnings"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Metadata.Name != "mine" || len(saved.Warnings) != 1 || saved.Warnings[0] != warning {
		t.Fatalf("pick response = %s, want the Config and [%q]", w.Body, warning)
	}
	c.applyWarnings = nil
	values := c.configs[0].Spec.Values
	want := map[string]string{
		"KEEP": "me", "STATE_VOLUME": "personal-max", "STATE_VOLUME_REALM": "dev",
		"STATE_VOLUME_SPACE": "", "STATE_VOLUME_STACK": "",
	}
	for key, value := range want {
		if values[key] != value {
			t.Errorf("values[%s] = %q, want %q (values %+v)", key, values[key], value, values)
		}
	}
	applied := len(c.applied)
	for label, identity := range map[string]string{
		"another connector": `{"name":"taken","realm":"dev"}`,
		"missing volume":    `{"name":"nope","realm":"dev"}`,
		"clearing":          `null`,
	} {
		if code := pick(identity); code != http.StatusBadRequest {
			t.Errorf("%s: status=%d, want 400", label, code)
		}
	}
	if len(c.applied) != applied {
		t.Errorf("a refused pick was applied")
	}
}

// TestCreateFromConfigSendsState: the harness state picked for one cell
// reaches the daemon's render request; anything but persistent or ephemeral is
// refused.
func TestCreateFromConfigSendsState(t *testing.T) {
	c := devScopes()
	c.configs = []v1beta1.CellConfigDoc{exampleConfig("mine", "", v1beta1.ConnectorResolved)}
	handler := connectorHandler(t, c)
	preview := func(extra string) int {
		w := connectorRequest(t, handler, http.MethodPost, "/api/cells/from-config/preview",
			`{"config":{"name":"mine","realm":"dev"},"name":"cell-1","env":[]`+extra+`}`)
		return w.Code
	}
	if code := preview(""); code != http.StatusOK || c.previews[0].State != "" {
		t.Fatalf("status=%d state=%q, want no state sent", code, c.previews[0].State)
	}
	if code := preview(`,"state":"ephemeral"`); code != http.StatusOK ||
		c.previews[1].State != v1beta1.HarnessStateEphemeral {
		t.Fatalf("status=%d state=%q, want ephemeral", code, c.previews[1].State)
	}
	if code := preview(`,"state":"sometimes"`); code != http.StatusBadRequest {
		t.Errorf("unknown state: status=%d, want 400", code)
	}
}
