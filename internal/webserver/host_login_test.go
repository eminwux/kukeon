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
	"bytes"
	"context"
	"io/fs"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/connector/hostlogin"
	"github.com/eminwux/kukeon/internal/connector/loginidentity"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/config"
	"github.com/eminwux/kukeon/pkg/team/connector/connectortest"
)

// hostTeamClient is the teams test daemon with the Volume calls linking a
// host login folder makes (issue #1878).
type hostTeamClient struct {
	*teamClient

	volumes map[string]v1beta1.VolumeDoc
}

func (c *hostTeamClient) SameHost(context.Context) (bool, error) { return true, nil }

func (c *hostTeamClient) GetVolume(_ context.Context, doc v1beta1.VolumeDoc) (kukeonv1.GetVolumeResult, error) {
	got, ok := c.volumes[doc.Metadata.Name]
	if !ok {
		return kukeonv1.GetVolumeResult{}, errdefs.ErrVolumeNotFound
	}
	return kukeonv1.GetVolumeResult{Volume: got, MetadataExists: true}, nil
}

func (c *hostTeamClient) CreateVolume(_ context.Context, doc v1beta1.VolumeDoc) (kukeonv1.CreateVolumeResult, error) {
	c.writes++
	c.volumes[doc.Metadata.Name] = doc
	return kukeonv1.CreateVolumeResult{Volume: doc}, nil
}

// hostHome is the home of the account running kuke serve, user ID 1000: with
// a Claude subscription login in ~/.claude when login, empty otherwise.
func hostHome(t *testing.T, login bool) (string, hostlogin.Env) {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, ".claude")
	if login {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		raw := `{"claudeAiOauth":{"refreshToken":"r-SECRET","accessToken":"a-SECRET"}}`
		if err := os.WriteFile(filepath.Join(dir, ".credentials.json"), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		if os.Getuid() == 0 {
			if err := os.Chown(dir, 1000, 1000); err != nil {
				t.Fatal(err)
			}
		}
	}
	u := user.User{Uid: "1000", Username: "me", HomeDir: home}
	return dir, hostlogin.Env{
		Getenv:     func(string) string { return "" },
		Getuid:     func() int { return 1000 },
		LookupUID:  func(string) (*user.User, error) { return &u, nil },
		LookupName: func(string) (*user.User, error) { return &u, nil },
	}
}

// hostLoginFixture is an installed host — both system teams stored — behind
// the teams routes, with env as the account running kuke serve.
func hostLoginFixture(t *testing.T, env hostlogin.Env) (*hostTeamClient, http.Handler) {
	t.Helper()
	c := &hostTeamClient{teamClient: newTeamClient(), volumes: map[string]v1beta1.VolumeDoc{}}
	api := &teamAPI{
		catalog: connectortest.Catalog(t), hostEnv: env,
		sources: map[string]fs.FS{config.KukeonSourceName: os.DirFS("../..")},
	}
	mux := http.NewServeMux()
	api.register(mux, func(context.Context) (kukeonv1.Client, error) { return c, nil })
	if w := postInit(t, mux); w.Code != http.StatusOK {
		t.Fatalf("init: %d %s", w.Code, w.Body)
	}
	return c, mux
}

func storedRole(t *testing.T, c *hostTeamClient, team, role string) config.Role {
	t.Helper()
	stored, err := config.DecodeTeam(bytes.NewReader(c.teams[team]))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range stored.Spec.Roles {
		if entry.Name == role {
			return entry
		}
	}
	t.Fatalf("team %s has no role %s", team, role)
	return config.Role{}
}

func teamStatesOf(result hostLoginResponse) string {
	var out []string
	for _, team := range result.Teams {
		out = append(out, team.Team+"="+team.State)
	}
	return strings.Join(out, " ")
}

// TestHostLoginDetection is GET /api/connectors/host-logins (issue #1878):
// per harness, found or not, the folder and the reason, never credential
// contents, and the access warning to accept.
func TestHostLoginDetection(t *testing.T) {
	t.Run("found", func(t *testing.T) {
		dir, env := hostHome(t, true)
		_, h := hostLoginFixture(t, env)
		w := connectorRequest(t, h, http.MethodGet, "/api/connectors/host-logins", "")
		if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "SECRET") {
			t.Fatalf("detect: %d %s", w.Code, w.Body)
		}
		got := decodeBody[hostLoginsView](t, w)
		if got.Warning != loginidentity.HostAccessWarning || len(got.Logins) != 2 {
			t.Fatalf("view = %+v", got)
		}
		byName := map[string]loginidentity.HostLogin{}
		for _, login := range got.Logins {
			byName[login.Connector] = login
		}
		if claude := byName["claude"]; !claude.Found || claude.Path != dir || claude.Identity != "host-claude" {
			t.Fatalf("claude = %+v", claude)
		}
		if codex := byName["codex"]; codex.Found || codex.Reason == "" {
			t.Fatalf("codex = %+v, want not found with a reason", codex)
		}
	})
	t.Run("nothing found", func(t *testing.T) {
		_, env := hostHome(t, false)
		_, h := hostLoginFixture(t, env)
		got := decodeBody[hostLoginsView](t,
			connectorRequest(t, h, http.MethodGet, "/api/connectors/host-logins", ""))
		for _, login := range got.Logins {
			if login.Found || !strings.Contains(login.Reason, "does not exist") {
				t.Fatalf("login = %+v", login)
			}
		}
	})
}

// TestHostLoginChoice is POST /api/teams/host-login (issue #1878): the access
// warning must be accepted, then the default agent template and majordomo use
// the host login; a partly failed choice reports what changed and a retry
// completes it.
func TestHostLoginChoice(t *testing.T) {
	post := func(t *testing.T, h http.Handler, body string) (int, hostLoginResponse, string) {
		t.Helper()
		w := connectorRequest(t, h, http.MethodPost, "/api/teams/host-login", body)
		raw := w.Body.String()
		if w.Code != http.StatusOK {
			return w.Code, hostLoginResponse{}, raw
		}
		return w.Code, decodeBody[hostLoginResponse](t, w), raw
	}
	t.Run("needs the warning accepted", func(t *testing.T) {
		_, env := hostHome(t, true)
		c, h := hostLoginFixture(t, env)
		writes := c.writes
		w := connectorRequest(t, h, http.MethodPost, "/api/teams/host-login",
			`{"connector":"claude","mode":"host"}`)
		expectError(t, w, w.Body.Bytes(), http.StatusBadRequest, "host_unconfirmed")
		if c.writes != writes || len(c.volumes) != 0 {
			t.Fatal("an unaccepted choice wrote something")
		}
		w = connectorRequest(t, h, http.MethodPost, "/api/teams/host-login",
			`{"connector":"claude","mode":"shared","accept":true}`)
		expectError(t, w, w.Body.Bytes(), http.StatusBadRequest, codeInvalidRequest)
	})
	t.Run("host, then a retry, then standalone", func(t *testing.T) {
		dir, env := hostHome(t, true)
		c, h := hostLoginFixture(t, env)
		code, got, raw := post(t, h, `{"connector":"claude","mode":"host","accept":true}`)
		if code != http.StatusOK || got.Error != "" || !got.Linked || got.Path != dir ||
			teamStatesOf(got) != "default=changed kuke=changed" {
			t.Fatalf("choice: %d %s", code, raw)
		}
		want := config.ConnectorChoice{Method: "manual", Identity: "host-claude"}
		if role := storedRole(t, c, "default", "agent"); role.Connectors["claude"] != want {
			t.Fatalf("default agent = %+v", role.Connectors)
		}
		if role := storedRole(t, c, "kuke", "majordomo"); role.Connectors["claude"] != want {
			t.Fatalf("kuke majordomo = %+v", role.Connectors)
		}
		if _, got, _ = post(t, h, `{"connector":"claude","mode":"host","accept":true}`); got.Linked ||
			teamStatesOf(got) != "default=unchanged kuke=unchanged" {
			t.Fatalf("retry = %+v", got)
		}
		if _, got, raw = post(t, h, `{"connector":"claude","mode":"standalone"}`); got.Error != "" ||
			teamStatesOf(got) != "default=changed kuke=changed" {
			t.Fatalf("standalone: %s", raw)
		}
		if role := storedRole(t, c, "kuke", "majordomo"); role.Connectors["claude"].Identity != "" {
			t.Fatalf("standalone kept the host identity: %+v", role.Connectors)
		}
	})
	t.Run("kukeon points majordomo at the agent template's login (#2008)", func(t *testing.T) {
		_, env := hostHome(t, true)
		c, h := hostLoginFixture(t, env)
		// The agent template Config an install stores; this fake keeps no applied Configs.
		c.configs = append(c.configs, v1beta1.CellConfigDoc{Metadata: v1beta1.CellConfigMetadata{
			Name: "default-agent-claude", Realm: "default", Space: "default", Stack: "default",
			Labels: map[string]string{v1beta1.LabelTeam: "default", v1beta1.LabelRole: "agent"},
		}})
		if _, got, raw := post(t, h, `{"connector":"claude","mode":"host","accept":true}`); got.Error != "" {
			t.Fatalf("host: %s", raw)
		}
		code, got, raw := post(t, h, `{"connector":"claude","mode":"kukeon"}`)
		if code != http.StatusOK || got.Error != "" || got.Linked || got.Identity != "default-agent-claude-state" ||
			teamStatesOf(got) != "default=changed kuke=changed" {
			t.Fatalf("kukeon: %d %s", code, raw)
		}
		if role := storedRole(t, c, "default", "agent"); role.Connectors["claude"].Identity != "" {
			t.Fatalf("default agent kept an identity: %+v", role.Connectors)
		}
		if role := storedRole(t, c, "kuke", "majordomo"); role.Connectors["claude"].Identity != "default-agent-claude-state@default/default/default" {
			t.Fatalf("kuke majordomo = %+v", role.Connectors)
		}
	})
	t.Run("a partly failed choice", func(t *testing.T) {
		_, env := hostHome(t, true)
		c, h := hostLoginFixture(t, env)
		saved := c.teams["kuke"]
		stored, err := config.DecodeTeam(bytes.NewReader(saved))
		if err != nil {
			t.Fatal(err)
		}
		stored.Spec.Roles = nil
		c.putTeam(t, stored)
		code, got, raw := post(t, h, `{"connector":"claude","mode":"host","accept":true}`)
		if code != http.StatusOK || teamStatesOf(got) != "default=changed kuke=failed" ||
			!strings.Contains(got.Error, "kuke:") {
			t.Fatalf("partly failed: %d %s", code, raw)
		}
		c.teams["kuke"] = saved
		if _, got, raw = post(t, h, `{"connector":"claude","mode":"host","accept":true}`); got.Error != "" ||
			teamStatesOf(got) != "default=unchanged kuke=changed" {
			t.Fatalf("retry: %s", raw)
		}
	})
	t.Run("no login found", func(t *testing.T) {
		_, env := hostHome(t, false)
		c, h := hostLoginFixture(t, env)
		writes := c.writes
		w := connectorRequest(t, h, http.MethodPost, "/api/teams/host-login",
			`{"connector":"claude","mode":"host","accept":true}`)
		expectError(t, w, w.Body.Bytes(), http.StatusConflict, "host_login_unavailable")
		if c.writes != writes {
			t.Fatal("a refused choice wrote something")
		}
	})
}

// TestHostLink is POST /api/connectors/{connector}/host-link (issue #1878):
// New identity links this host's login folder as host-CONNECTOR, assigned to
// nothing, once the access warning is accepted; a second link finds it.
func TestHostLink(t *testing.T) {
	dir, env := hostHome(t, true)
	c, h := hostLoginFixture(t, env)
	writes := c.writes
	w := connectorRequest(t, h, http.MethodPost, "/api/connectors/claude/host-link", `{}`)
	expectError(t, w, w.Body.Bytes(), http.StatusBadRequest, "host_unconfirmed")
	if c.writes != writes {
		t.Fatal("an unaccepted link wrote something")
	}
	w = connectorRequest(t, h, http.MethodPost, "/api/connectors/claude/host-link", `{"accept":true}`)
	got := decodeBody[hostLinkResponse](t, w)
	if w.Code != http.StatusOK || !got.Created || got.Name != "host-claude" || got.Realm != "default" ||
		got.Path != dir {
		t.Fatalf("link: %d %+v", w.Code, got)
	}
	if role := storedRole(t, c, "default", "agent"); role.Connectors != nil {
		t.Fatalf("a link assigned the identity: %+v", role.Connectors)
	}
	w = connectorRequest(t, h, http.MethodPost, "/api/connectors/claude/host-link", `{"accept":true}`)
	if got = decodeBody[hostLinkResponse](t, w); w.Code != http.StatusOK || got.Created {
		t.Fatalf("second link: %d %+v", w.Code, got)
	}
	w = connectorRequest(t, h, http.MethodPost, "/api/connectors/codex/host-link", `{"accept":true}`)
	expectError(t, w, w.Body.Bytes(), http.StatusConflict, "host_login_unavailable")
}
