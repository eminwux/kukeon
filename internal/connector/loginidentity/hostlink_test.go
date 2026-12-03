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

package loginidentity_test

import (
	"context"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/eminwux/kukeon/internal/connector/hostlogin"
	"github.com/eminwux/kukeon/internal/connector/loginidentity"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/connector"
)

// hostCatalog is a catalog whose `agent` connector allows a host login
// folder and whose `forge` connector keeps no login.
func hostCatalog(t *testing.T) *connector.Catalog {
	t.Helper()
	catalog, err := connector.Load(fstest.MapFS{
		"agent/connector.yaml": {Data: []byte(`apiVersion: v1beta1
kind: Connector
metadata:
  name: agent
spec:
  title: Agent
  harness: agent
  identity:
    secretTypes: [opaque]
  methods:
    - name: manual
      default: true
      delivery: stateVolume
      login:
        marker: auth.json
        command: [agent, login]
      host:
        dir: .agent
        title: an agent login
        requires: [tokens.refresh]
`)},
		"plain/connector.yaml": {Data: []byte(`apiVersion: v1beta1
kind: Connector
metadata:
  name: plain
spec:
  title: Plain
  identity:
    secretTypes: [opaque]
  methods:
    - name: manual
      default: true
      delivery: stateVolume
      login:
        marker: auth.json
        command: [plain, login]
`)},
	})
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	return catalog
}

// hostClient is a HostClient over an in-memory volume store.
type hostClient struct {
	notSame  bool
	stored   *v1beta1.VolumeDoc
	created  []v1beta1.VolumeDoc
	sameErr  error
	getCalls int
}

func (c *hostClient) SameHost(context.Context) (bool, error) { return !c.notSame, c.sameErr }

func (c *hostClient) GetVolume(_ context.Context, doc v1beta1.VolumeDoc) (kukeonv1.GetVolumeResult, error) {
	c.getCalls++
	if c.stored == nil || c.stored.Metadata.Name != doc.Metadata.Name {
		return kukeonv1.GetVolumeResult{}, errdefs.ErrVolumeNotFound
	}
	return kukeonv1.GetVolumeResult{Volume: *c.stored, MetadataExists: true}, nil
}

func (c *hostClient) CreateVolume(_ context.Context, doc v1beta1.VolumeDoc) (kukeonv1.CreateVolumeResult, error) {
	c.created = append(c.created, doc)
	return kukeonv1.CreateVolumeResult{Volume: doc}, nil
}

// loginFolder makes a home with a login folder `.agent` holding a login, and
// an Env whose invoking user owns that home.
func loginFolder(t *testing.T, login string) (string, hostlogin.Env) {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, ".agent")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if login != "" {
		if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(login), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	u := user.User{Uid: "1000", Username: "u", HomeDir: home}
	env := hostlogin.Env{
		Getenv: func(k string) string {
			return map[string]string{"SUDO_UID": "1000", "SUDO_USER": "u"}[k]
		},
		Getuid:     func() int { return 0 },
		LookupUID:  func(string) (*user.User, error) { return &u, nil },
		LookupName: func(string) (*user.User, error) { return &u, nil },
	}
	return dir, env
}

// ownFolder gives dir the owner a real login folder has and returns it: the
// user running the test, or user ID 1000 when the test runs as root, since a
// root-owned folder is refused. The tests run either way, with or without
// root.
func ownFolder(t *testing.T, dir string) int {
	t.Helper()
	if uid := os.Getuid(); uid != 0 {
		return uid
	}
	if err := os.Chown(dir, 1000, 1000); err != nil {
		t.Fatalf("chown the fixture folder: %v", err)
	}
	return 1000
}

const agentLogin = `{"tokens":{"refresh":"sk-SECRET-value"}}`

func TestPlanLink(t *testing.T) {
	catalog := hostCatalog(t)
	ctx := context.Background()

	t.Run("links the folder of a non-root user", func(t *testing.T) {
		dir, env := loginFolder(t, agentLogin)
		owner := ownFolder(t, dir)
		client := &hostClient{}
		plan, err := loginidentity.PlanLink(
			ctx,
			client,
			catalog,
			loginidentity.LinkRequest{Connector: "agent", Env: env},
		)
		if err != nil {
			t.Fatalf("PlanLink: %v", err)
		}
		spec := plan.Volume.Spec
		if plan.Volume.Metadata.Name != "host-agent" || plan.Volume.Metadata.Realm != "default" {
			t.Errorf("metadata = %+v, want host-agent in default", plan.Volume.Metadata)
		}
		if spec.HostPath != dir || spec.HostUID != owner || spec.Connector != "agent" || spec.Method != "manual" ||
			spec.ReclaimPolicy != v1beta1.ReclaimRetain || spec.LoginMarker != "auth.json" {
			t.Errorf("spec = %+v", spec)
		}
		if plan.Exists || len(client.created) != 0 {
			t.Errorf("planning wrote: exists=%v created=%v", plan.Exists, client.created)
		}
		doc, created, err := loginidentity.Link(ctx, client, plan)
		if err != nil || !created || doc.Spec.HostPath != dir || len(client.created) != 1 {
			t.Errorf("Link = %+v, %v, %v; created %v", doc, created, err, client.created)
		}
	})

	t.Run("linking the same folder again changes nothing", func(t *testing.T) {
		dir, env := loginFolder(t, agentLogin)
		ownFolder(t, dir)
		client := &hostClient{}
		plan, err := loginidentity.PlanLink(
			ctx,
			client,
			catalog,
			loginidentity.LinkRequest{Connector: "agent", Env: env},
		)
		if err != nil {
			t.Fatal(err)
		}
		stored := plan.Volume
		client.stored = &stored
		again, err := loginidentity.PlanLink(
			ctx,
			client,
			catalog,
			loginidentity.LinkRequest{Connector: "agent", Env: env},
		)
		if err != nil || !again.Exists {
			t.Fatalf("second plan = %+v, %v; want Exists", again, err)
		}
		if _, created, _ := loginidentity.Link(ctx, client, again); created || len(client.created) != 0 {
			t.Errorf("relink created a volume: %v", client.created)
		}
	})

	t.Run("a name taken by another volume is refused", func(t *testing.T) {
		dir, env := loginFolder(t, agentLogin)
		ownFolder(t, dir)
		client := &hostClient{stored: &v1beta1.VolumeDoc{
			Metadata: v1beta1.VolumeMetadata{Name: "host-agent", Realm: "default"},
			Spec:     v1beta1.VolumeSpec{Connector: "agent", Method: "manual"},
		}}
		_, err := loginidentity.PlanLink(ctx, client, catalog, loginidentity.LinkRequest{Connector: "agent", Env: env})
		if !errors.Is(err, errdefs.ErrVolumeAlreadyExists) {
			t.Errorf("err = %v, want ErrVolumeAlreadyExists", err)
		}
	})

	t.Run("explicit name, path and scope", func(t *testing.T) {
		dir, _ := loginFolder(t, agentLogin)
		ownFolder(t, dir)
		plan, err := loginidentity.PlanLink(ctx, &hostClient{}, catalog, loginidentity.LinkRequest{
			Connector: "agent", Path: dir, Env: hostlogin.Env{Getuid: func() int { return 0 }},
			Volume: v1beta1.VolumeRef{Name: "mine", Realm: "r", Space: "s"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if m := plan.Volume.Metadata; m.Name != "mine" || m.Realm != "r" || m.Space != "s" {
			t.Errorf("metadata = %+v", m)
		}
	})
}

// TestPlanLink_Refusals: every refused link writes nothing and leaves the
// folder as it was.
func TestPlanLink_Refusals(t *testing.T) {
	catalog := hostCatalog(t)
	ctx := context.Background()
	refusals := []struct {
		name      string
		conn      string
		login     string
		rootOwned bool
		path      func(dir string) string
		cli       *hostClient
		want      error
	}{
		{
			name: "unknown connector", conn: "nope", login: agentLogin, cli: &hostClient{},
			want: errdefs.ErrConnectorUnknown,
		},
		{
			name: "connector without host block", conn: "plain", login: agentLogin, cli: &hostClient{},
			want: errdefs.ErrHostLinkNotAllowed,
		},
		{
			name: "folder without login", conn: "agent", cli: &hostClient{},
			want: errdefs.ErrHostLoginNotFound,
		},
		{
			name: "folder with another credential", conn: "agent", login: `{"api_key":"sk-SECRET-value"}`,
			cli: &hostClient{}, want: errdefs.ErrHostLoginNotFound,
		},
		{
			name: "root-owned folder", conn: "agent", login: agentLogin, rootOwned: true, cli: &hostClient{},
			want: errdefs.ErrVolumeHostUID,
		},
		{
			name: "another host", conn: "agent", login: agentLogin, cli: &hostClient{notSame: true},
			want: errdefs.ErrNotSameHost,
		},
		{
			name: "host check fails", conn: "agent", login: agentLogin,
			cli: &hostClient{sameErr: errors.New("boom")}, want: errdefs.ErrNotSameHost,
		},
		{
			name: "missing path", conn: "agent", login: agentLogin, cli: &hostClient{},
			path: func(dir string) string { return dir + "-missing" }, want: errdefs.ErrHostLoginFolder,
		},
	}
	for _, tc := range refusals {
		t.Run(tc.name, func(t *testing.T) {
			dir, env := loginFolder(t, tc.login)
			if !tc.rootOwned {
				ownFolder(t, dir)
			} else if os.Getuid() != 0 {
				// A folder made by the test is root-owned only when the
				// test runs as root.
				t.Skip("only root can make a root-owned folder")
			}
			req := loginidentity.LinkRequest{Connector: tc.conn, Env: env}
			if tc.path != nil {
				req.Path = tc.path(dir)
			}
			_, err := loginidentity.PlanLink(ctx, tc.cli, catalog, req)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if strings.Contains(err.Error(), "SECRET") {
				t.Errorf("error %q leaks the credential", err)
			}
			if len(tc.cli.created) != 0 {
				t.Errorf("a refused link created %v", tc.cli.created)
			}
			info, statErr := os.Stat(dir)
			if statErr != nil || info.Mode().Perm() != 0o700 {
				t.Errorf("the host folder changed: %v, %v", info, statErr)
			}
		})
	}
}

func TestHostLoginStatus(t *testing.T) {
	catalog := hostCatalog(t)
	dir, _ := loginFolder(t, agentLogin)
	empty, _ := loginFolder(t, "")
	// A folder this process cannot read (another user's, as when `kuke
	// serve` runs as another user) is unknown, not empty. Root reads any
	// folder, so as root the case reads the login.
	unreadable, _ := loginFolder(t, agentLogin)
	if err := os.Chmod(unreadable, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(unreadable, 0o700) })
	unreadableWant := v1beta1.LoginStateUnknown
	if os.Getuid() == 0 {
		unreadableWant = v1beta1.LoginStateLoggedIn
	}
	host := func(path string) v1beta1.VolumeDoc {
		return v1beta1.VolumeDoc{
			Metadata: v1beta1.VolumeMetadata{Name: "host-agent", Realm: "default"},
			Spec: v1beta1.VolumeSpec{
				Connector: "agent", Method: "manual", LoginMarker: "auth.json",
				HostPath: path, HostUID: 1000,
			},
		}
	}
	cases := []struct {
		name string
		vol  v1beta1.VolumeDoc
		same bool
		want string
	}{
		{name: "logged in", vol: host(dir), same: true, want: v1beta1.LoginStateLoggedIn},
		{name: "empty", vol: host(empty), same: true, want: v1beta1.LoginStateEmpty},
		{name: "another host", vol: host(dir), same: false, want: v1beta1.LoginStateUnknown},
		{name: "folder this process cannot read", vol: host(unreadable), same: true, want: unreadableWant},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := loginidentity.HostLoginStatus(catalog, tc.vol, tc.same)
			if got == nil || got.State != tc.want {
				t.Errorf("status = %+v, want %s", got, tc.want)
			}
		})
	}

	standalone := v1beta1.VolumeDoc{Status: v1beta1.VolumeStatus{Login: &v1beta1.LoginStatus{State: "x"}}}
	if got := loginidentity.HostLoginStatus(catalog, standalone, false); got == nil || got.State != "x" {
		t.Errorf("standalone status = %+v, want kukeond's", got)
	}
}

func TestFillHostLogins(t *testing.T) {
	catalog := hostCatalog(t)
	dir, _ := loginFolder(t, agentLogin)
	kept := &v1beta1.LoginStatus{State: v1beta1.LoginStateLoggedIn}
	ids := []loginidentity.Identity{
		{Connector: "agent", Method: "manual", HostPath: dir, LoginMarker: "auth.json"},
		{Connector: "agent", Method: "manual", Login: kept},
	}
	if !loginidentity.HasHost(ids) || loginidentity.HasHost(ids[1:]) {
		t.Fatal("HasHost does not tell host identities apart")
	}
	loginidentity.FillHostLogins(catalog, ids, false)
	if ids[0].Login == nil || ids[0].Login.State != v1beta1.LoginStateUnknown || ids[1].Login != kept {
		t.Errorf("not same host: %+v / %+v", ids[0].Login, ids[1].Login)
	}
	loginidentity.FillHostLogins(catalog, ids, true)
	if ids[0].Login.State != v1beta1.LoginStateLoggedIn {
		t.Errorf("same host: %+v", ids[0].Login)
	}
}

func TestHostLoginWarning(t *testing.T) {
	if w := loginidentity.HostLoginWarning(v1beta1.VolumeDoc{}); w != "" {
		t.Errorf("standalone warning = %q", w)
	}
	w := loginidentity.HostLoginWarning(v1beta1.VolumeDoc{
		Metadata: v1beta1.VolumeMetadata{Name: "host-agent", Realm: "default"},
		Spec:     v1beta1.VolumeSpec{HostPath: "/home/u/.agent"},
	})
	if !strings.Contains(w, "/home/u/.agent") || !strings.Contains(w, "host-agent") {
		t.Errorf("warning = %q", w)
	}
}
