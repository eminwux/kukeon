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

package initialize

import (
	"context"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/connector/hostlogin"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/config"
)

// hostFake is the test daemon with the Volume calls linking a host login
// folder makes (issue #1878).
type hostFake struct {
	*fakeClient

	volumes  map[string]api.VolumeDoc
	created  int
	notSame  bool
	volumeOf []string
}

func newHostFake(f *fakeClient) *hostFake {
	return &hostFake{fakeClient: f, volumes: map[string]api.VolumeDoc{}}
}

func (h *hostFake) SameHost(context.Context) (bool, error) { return !h.notSame, nil }

func (h *hostFake) GetVolume(_ context.Context, doc api.VolumeDoc) (kukeonv1.GetVolumeResult, error) {
	h.volumeOf = append(h.volumeOf, doc.Metadata.Name)
	got, ok := h.volumes[doc.Metadata.Name]
	if !ok {
		return kukeonv1.GetVolumeResult{}, errdefs.ErrVolumeNotFound
	}
	return kukeonv1.GetVolumeResult{Volume: got, MetadataExists: true}, nil
}

func (h *hostFake) CreateVolume(_ context.Context, doc api.VolumeDoc) (kukeonv1.CreateVolumeResult, error) {
	h.created++
	h.volumes[doc.Metadata.Name] = doc
	return kukeonv1.CreateVolumeResult{Volume: doc}, nil
}

// claudeHome makes a home whose ~/.claude holds a Claude subscription login,
// owned by user ID 1000 when the test runs as root, and the Env of `sudo kuke`
// run by that user.
func claudeHome(t *testing.T) (string, hostlogin.Env) {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, ".claude")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	login := `{"claudeAiOauth":{"refreshToken":"r-SECRET","accessToken":"a-SECRET"}}`
	if err := os.WriteFile(filepath.Join(dir, ".credentials.json"), []byte(login), 0o600); err != nil {
		t.Fatal(err)
	}
	if os.Getuid() == 0 {
		if err := os.Chown(dir, 1000, 1000); err != nil {
			t.Fatal(err)
		}
	}
	u := user.User{Uid: "1000", Username: "me", HomeDir: home}
	return dir, hostlogin.Env{
		Getenv: func(k string) string {
			return map[string]string{"SUDO_UID": "1000", "SUDO_USER": "me"}[k]
		},
		Getuid:     func() int { return 0 },
		LookupUID:  func(string) (*user.User, error) { return &u, nil },
		LookupName: func(string) (*user.User, error) { return &u, nil },
	}
}

// setupHostLogin stores both system teams, as an install does.
func setupHostLogin(t *testing.T) (InitOptions, *hostFake) {
	t.Helper()
	opts, f := setupInit(t)
	host := newHostFake(f)
	opts.Client = host
	if _, err := Init(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	return opts, host
}

func hostRequest(env hostlogin.Env, mode string) HostLoginRequest {
	return HostLoginRequest{Connector: "claude", Mode: mode, Env: env}
}

// roleChoice is a stored team's role entry choice for claude.
func roleChoice(t *testing.T, f *fakeClient, team, role string) (config.ConnectorChoice, bool) {
	t.Helper()
	stored := storedTeam(t, f, team)
	for _, entry := range stored.Spec.Roles {
		if entry.Name == role {
			choice, ok := entry.Connectors["claude"]
			return choice, ok
		}
	}
	t.Fatalf("team %s has no role %s", team, role)
	return config.ConnectorChoice{}, false
}

// stateVolume is the STATE_VOLUME a Config of the last apply of its team
// renders.
func stateVolume(t *testing.T, f *fakeClient, team, name string) string {
	t.Helper()
	for _, node := range decodeStream(f.byTeam[team]) {
		if kind, docName := docHeader(&node); kind != string(api.KindCellConfig) || docName != name {
			continue
		}
		var doc api.CellConfigDoc
		if err := node.Decode(&doc); err != nil {
			t.Fatal(err)
		}
		return doc.Spec.Values["STATE_VOLUME"]
	}
	t.Fatalf("config %s is not in team %s's last apply", name, team)
	return ""
}

func assertHostChoice(t *testing.T, f *fakeClient) {
	t.Helper()
	want := config.ConnectorChoice{Method: "manual", Identity: "host-claude"}
	for _, target := range HostLoginTargets() {
		if got, _ := roleChoice(t, f, target.Team, target.Role); got != want {
			t.Fatalf("team %s role %s: choice = %+v, want %+v", target.Team, target.Role, got, want)
		}
	}
	for team, name := range map[string]string{"default": "default-agent-claude", "kuke": "kuke-majordomo-claude"} {
		if got := stateVolume(t, f, team, name); got != "host-claude" {
			t.Fatalf("%s: STATE_VOLUME = %q, want host-claude", name, got)
		}
	}
}

func teamStates(result HostLoginResult) string {
	var out []string
	for _, team := range result.Teams {
		out = append(out, team.Team+"="+team.State)
	}
	return strings.Join(out, " ")
}

func TestSetHostLogin(t *testing.T) {
	t.Run("host links the folder and points both teams at it", func(t *testing.T) {
		opts, host := setupHostLogin(t)
		dir, env := claudeHome(t)
		result, err := SetHostLogin(t.Context(), opts.Options, hostRequest(env, LoginHost))
		if err != nil {
			t.Fatal(err)
		}
		if !result.Linked || host.created != 1 || result.Path != dir || result.Identity != "host-claude" {
			t.Fatalf("result = %+v, created %d", result, host.created)
		}
		vol := host.volumes["host-claude"]
		if vol.Spec.HostPath != dir || vol.Spec.Connector != "claude" {
			t.Fatalf("host volume = %+v", vol.Spec)
		}
		if got := teamStates(result); got != "default=changed kuke=changed" {
			t.Fatalf("teams = %s", got)
		}
		assertHostChoice(t, host.fakeClient)
		// The codex Configs keep their own logins.
		if got := stateVolume(t, host.fakeClient, "default", "default-agent-codex"); got == "host-claude" {
			t.Fatalf("default-agent-codex uses the claude host login")
		}

		// A rerun changes nothing and applies nothing.
		applies := host.applies
		again, err := SetHostLogin(t.Context(), opts.Options, hostRequest(env, LoginHost))
		if err != nil {
			t.Fatal(err)
		}
		if again.Linked || again.Changed() || host.created != 1 || host.applies != applies {
			t.Fatalf("rerun = %+v, created %d, applies %d->%d", again, host.created, applies, host.applies)
		}
		if got := teamStates(again); got != "default=unchanged kuke=unchanged" {
			t.Fatalf("rerun teams = %s", got)
		}
		if !HostLoginInUse(t.Context(), host, "claude") || HostLoginInUse(t.Context(), host, "codex") {
			t.Fatal("HostLoginInUse does not report the choice")
		}
	})
}

// TestSetHostLoginPartial is issue #1878: a choice that reaches one team
// reports it, and a rerun completes it; a user's own team default is left
// alone; standalone points both teams back at their own logins.
func TestSetHostLoginPartial(t *testing.T) {
	t.Run("a failed team is reported and a rerun completes it", func(t *testing.T) {
		opts, host := setupHostLogin(t)
		_, env := claudeHome(t)
		// The kuke team inherits its roles, so it has no entry to change.
		saved := storedTeam(t, host.fakeClient, "kuke")
		editTeam(t, host.fakeClient, "kuke", func(team *config.Team) { team.Spec.Roles = nil })
		result, err := SetHostLogin(t.Context(), opts.Options, hostRequest(env, LoginHost))
		if !errors.Is(err, errdefs.ErrHostLoginChoice) || !strings.Contains(err.Error(), "kuke:") ||
			!strings.Contains(err.Error(), "rerun kuke team init --identity claude=host") {
			t.Fatalf("err = %v", err)
		}
		if got := teamStates(result); got != "default=changed kuke=failed" {
			t.Fatalf("teams = %s", got)
		}
		storeTeam(t, host.fakeClient, saved)
		result, err = SetHostLogin(t.Context(), opts.Options, hostRequest(env, LoginHost))
		if err != nil {
			t.Fatal(err)
		}
		if got := teamStates(result); got != "default=unchanged kuke=changed" || result.Linked {
			t.Fatalf("rerun teams = %s, linked %v", got, result.Linked)
		}
		assertHostChoice(t, host.fakeClient)
	})

	t.Run("a user's team default is left alone", func(t *testing.T) {
		opts, host := setupHostLogin(t)
		_, env := claudeHome(t)
		editTeam(t, host.fakeClient, "default", func(team *config.Team) { team.Spec.Configs = "" })
		result, err := SetHostLogin(t.Context(), opts.Options, hostRequest(env, LoginHost))
		if err != nil {
			t.Fatal(err)
		}
		if got := teamStates(result); got != "default=skipped kuke=changed" ||
			!strings.Contains(result.Teams[0].Detail, "before default became a system team") {
			t.Fatalf("teams = %s: %+v", got, result.Teams)
		}
		if _, ok := roleChoice(t, host.fakeClient, "default", "agent"); ok {
			t.Fatal("the user's team default was changed")
		}
	})

	t.Run("standalone points both teams back at their own logins", func(t *testing.T) {
		opts, host := setupHostLogin(t)
		_, env := claudeHome(t)
		if _, err := SetHostLogin(t.Context(), opts.Options, hostRequest(env, LoginHost)); err != nil {
			t.Fatal(err)
		}
		result, err := SetHostLogin(t.Context(), opts.Options, hostRequest(hostlogin.Env{}, LoginStandalone))
		if err != nil {
			t.Fatal(err)
		}
		if got := teamStates(result); got != "default=changed kuke=changed" {
			t.Fatalf("teams = %s", got)
		}
		if got, _ := roleChoice(t, host.fakeClient, "kuke", "majordomo"); got.Identity != "" {
			t.Fatalf("majordomo choice = %+v, want no identity", got)
		}
		if got := stateVolume(t, host.fakeClient, "kuke", "kuke-majordomo-claude"); got == "host-claude" {
			t.Fatal("kuke-majordomo-claude still uses the host login")
		}
		again, err := SetHostLogin(t.Context(), opts.Options, hostRequest(hostlogin.Env{}, LoginStandalone))
		if err != nil || again.Changed() {
			t.Fatalf("standalone rerun = %+v, %v", again, err)
		}
	})
}

// TestSetHostLoginRefusals is issue #1878: a refused choice changes nothing.
func TestSetHostLoginRefusals(t *testing.T) {
	t.Run("refusals change nothing", func(t *testing.T) {
		for name, tc := range map[string]struct {
			req     func(env hostlogin.Env) HostLoginRequest
			notSame bool
			want    error
		}{
			"unknown connector": {
				req: func(env hostlogin.Env) HostLoginRequest {
					return HostLoginRequest{Connector: "nope", Mode: LoginHost, Env: env}
				},
				want: errdefs.ErrConnectorUnknown,
			},
			"unknown mode": {
				req:  func(env hostlogin.Env) HostLoginRequest { return hostRequest(env, "shared") },
				want: errdefs.ErrHostLoginChoice,
			},
			"another host": {
				req:     func(env hostlogin.Env) HostLoginRequest { return hostRequest(env, LoginHost) },
				notSame: true,
				want:    errdefs.ErrNotSameHost,
			},
		} {
			t.Run(name, func(t *testing.T) {
				opts, host := setupHostLogin(t)
				host.notSame = tc.notSame
				_, env := claudeHome(t)
				applies := host.applies
				_, err := SetHostLogin(t.Context(), opts.Options, tc.req(env))
				if !errors.Is(err, tc.want) {
					t.Fatalf("err = %v, want %v", err, tc.want)
				}
				if host.applies != applies || host.created != 0 {
					t.Fatal("a refused choice wrote something")
				}
			})
		}
	})
}

// TestHostLoginSurvivesReapplyAndUpgrade is issue #1878: the choice is part of
// the stored Teams, so --reapply and --upgrade, which recompose from them,
// keep it.
func TestHostLoginSurvivesReapplyAndUpgrade(t *testing.T) {
	t.Run("reapply", func(t *testing.T) {
		opts, host := setupHostLogin(t)
		_, env := claudeHome(t)
		if _, err := SetHostLogin(t.Context(), opts.Options, hostRequest(env, LoginHost)); err != nil {
			t.Fatal(err)
		}
		applies := host.applies
		opts.Reapply = true
		if _, err := Init(t.Context(), opts); err != nil {
			t.Fatal(err)
		}
		if host.applies != applies+2 {
			t.Fatalf("applies = %d, want both teams recomposed", host.applies-applies)
		}
		assertHostChoice(t, host.fakeClient)
	})
	t.Run("upgrade", func(t *testing.T) {
		a := kukeonAt(commitA, "")
		opts, f := setupUpgrade(t, true, &a)
		host := newHostFake(f)
		opts.Client = host
		_, env := claudeHome(t)
		if _, err := SetHostLogin(t.Context(), opts.Options, hostRequest(env, LoginHost)); err != nil {
			t.Fatal(err)
		}
		f.writes = nil
		if _, err := Init(t.Context(), opts); err != nil {
			t.Fatal(err)
		}
		if len(f.writes) != 2 {
			t.Fatalf("writes = %v, want both teams recomposed", f.writes)
		}
		assertHostChoice(t, f)
	})
}

// stateVolumeRef is the STATE_VOLUME and its scope a Config of the last apply
// of its team renders, as name@realm/space/stack.
func stateVolumeRef(t *testing.T, f *fakeClient, team, name string) string {
	t.Helper()
	for _, node := range decodeStream(f.byTeam[team]) {
		if kind, docName := docHeader(&node); kind != string(api.KindCellConfig) || docName != name {
			continue
		}
		var doc api.CellConfigDoc
		if err := node.Decode(&doc); err != nil {
			t.Fatal(err)
		}
		v := doc.Spec.Values
		return v["STATE_VOLUME"] + "@" + v["STATE_VOLUME_REALM"] + "/" + v["STATE_VOLUME_SPACE"] + "/" + v["STATE_VOLUME_STACK"]
	}
	t.Fatalf("config %s is not in team %s's last apply", name, team)
	return ""
}

// assertKukeonChoice checks the kukeon login choice (issue #2008): the agent
// template keeps its own state volume, and majordomo names it, scope
// included.
func assertKukeonChoice(t *testing.T, f *fakeClient) {
	t.Helper()
	template := stateVolumeRef(t, f, "default", "default-agent-claude")
	if !strings.HasPrefix(template, "default-agent-claude-state@") {
		t.Fatalf("default-agent-claude state volume = %s, want its own", template)
	}
	if got, ok := roleChoice(t, f, "default", "agent"); ok && got.Identity != "" {
		t.Fatalf("agent choice = %+v, want no identity", got)
	}
	want := config.ConnectorChoice{Method: "manual", Identity: template}
	if got, _ := roleChoice(t, f, "kuke", "majordomo"); got != want {
		t.Fatalf("majordomo choice = %+v, want %+v", got, want)
	}
	if got := stateVolumeRef(t, f, "kuke", "kuke-majordomo-claude"); got != template {
		t.Fatalf("kuke-majordomo-claude state volume = %s, want %s", got, template)
	}
}

// TestSetKukeonLogin is issue #2008: the kukeon choice points majordomo at
// the agent template's login, a rerun changes nothing, host and standalone
// replace it, and it survives --reapply and --upgrade.
func TestSetKukeonLogin(t *testing.T) {
	t.Run("set, unchanged, back to standalone", func(t *testing.T) {
		opts, host := setupHostLogin(t)
		result, err := SetHostLogin(t.Context(), opts.Options, hostRequest(hostlogin.Env{}, LoginKukeon))
		if err != nil {
			t.Fatal(err)
		}
		if result.Linked || host.created != 0 || result.Identity != "default-agent-claude-state" {
			t.Fatalf("result = %+v, created %d", result, host.created)
		}
		// The agent template already keeps its own login: only majordomo changes.
		if got := teamStates(result); got != "default=unchanged kuke=changed" {
			t.Fatalf("teams = %s", got)
		}
		assertKukeonChoice(t, host.fakeClient)
		// The codex Configs keep their own logins.
		if got := stateVolume(t, host.fakeClient, "kuke", "kuke-majordomo-codex"); got != "kuke-majordomo-codex-state" {
			t.Fatalf("kuke-majordomo-codex uses %s", got)
		}

		applies := host.applies
		again, err := SetHostLogin(t.Context(), opts.Options, hostRequest(hostlogin.Env{}, LoginKukeon))
		if err != nil || again.Changed() || host.applies != applies {
			t.Fatalf("rerun = %+v, %v, applies %d->%d", again, err, applies, host.applies)
		}

		back, err := SetHostLogin(t.Context(), opts.Options, hostRequest(hostlogin.Env{}, LoginStandalone))
		if err != nil {
			t.Fatal(err)
		}
		if got := teamStates(back); got != "default=unchanged kuke=changed" {
			t.Fatalf("standalone teams = %s", got)
		}
		if got, ok := roleChoice(t, host.fakeClient, "kuke", "majordomo"); ok && got.Identity != "" {
			t.Fatalf("majordomo choice = %+v, want no identity", got)
		}
		if got := stateVolume(t, host.fakeClient, "kuke", "kuke-majordomo-claude"); got != "kuke-majordomo-claude-state" {
			t.Fatalf("kuke-majordomo-claude uses %s, want its own login", got)
		}
	})
}

// TestKukeonAndHostLoginReplaceEachOther is issue #2008: a host choice
// replaces the kukeon one and back.
func TestKukeonAndHostLoginReplaceEachOther(t *testing.T) {
	t.Run("host and kukeon replace each other", func(t *testing.T) {
		opts, host := setupHostLogin(t)
		_, env := claudeHome(t)
		if _, err := SetHostLogin(t.Context(), opts.Options, hostRequest(env, LoginHost)); err != nil {
			t.Fatal(err)
		}
		result, err := SetHostLogin(t.Context(), opts.Options, hostRequest(env, LoginKukeon))
		if err != nil {
			t.Fatal(err)
		}
		if got := teamStates(result); got != "default=changed kuke=changed" {
			t.Fatalf("teams = %s", got)
		}
		assertKukeonChoice(t, host.fakeClient)
		if _, err = SetHostLogin(t.Context(), opts.Options, hostRequest(env, LoginHost)); err != nil {
			t.Fatal(err)
		}
		assertHostChoice(t, host.fakeClient)
	})
}

// TestKukeonLoginKeepsOtherChoices is issue #2008: the kukeon choice leaves
// alone an identity the operator chose, and is refused while the agent
// template it shares is not stored.
func TestKukeonLoginKeepsOtherChoices(t *testing.T) {
	t.Run("an identity the operator chose is left alone", func(t *testing.T) {
		opts, host := setupHostLogin(t)
		editTeam(t, host.fakeClient, "kuke", func(team *config.Team) {
			for i := range team.Spec.Roles {
				if team.Spec.Roles[i].Name == "majordomo" {
					team.Spec.Roles[i].Connectors = map[string]config.ConnectorChoice{
						"claude": {Method: "manual", Identity: "personal-max"},
					}
				}
			}
		})
		result, err := SetHostLogin(t.Context(), opts.Options, hostRequest(hostlogin.Env{}, LoginStandalone))
		if err != nil || result.Changed() {
			t.Fatalf("standalone = %+v, %v", result, err)
		}
		if got, _ := roleChoice(t, host.fakeClient, "kuke", "majordomo"); got.Identity != "personal-max" {
			t.Fatalf("majordomo choice = %+v", got)
		}
	})

	t.Run("without the agent template it is refused", func(t *testing.T) {
		opts, host := setupHostLogin(t)
		host.configs = nil
		applies := host.applies
		_, err := SetHostLogin(t.Context(), opts.Options, hostRequest(hostlogin.Env{}, LoginKukeon))
		if !errors.Is(err, errdefs.ErrHostLoginChoice) ||
			!strings.Contains(err.Error(), "default-agent-claude is not stored") {
			t.Fatalf("err = %v", err)
		}
		if host.applies != applies {
			t.Fatal("a refused choice applied a team")
		}
	})
}

// TestKukeonLoginSurvivesReapplyAndUpgrade is issue #2008: the choice is
// stored on the Teams, so --reapply and --upgrade keep it.
func TestKukeonLoginSurvivesReapplyAndUpgrade(t *testing.T) {
	t.Run("reapply", func(t *testing.T) {
		opts, host := setupHostLogin(t)
		if _, err := SetHostLogin(t.Context(), opts.Options, hostRequest(hostlogin.Env{}, LoginKukeon)); err != nil {
			t.Fatal(err)
		}
		opts.Reapply = true
		if _, err := Init(t.Context(), opts); err != nil {
			t.Fatal(err)
		}
		assertKukeonChoice(t, host.fakeClient)
	})

	t.Run("upgrade", func(t *testing.T) {
		a := kukeonAt(commitA, "")
		opts, f := setupUpgrade(t, true, &a)
		host := newHostFake(f)
		opts.Client = host
		// The fixture stores the teams without their Configs; an install stores both.
		f.configs = append(f.configs, api.CellConfigDoc{Metadata: api.CellConfigMetadata{
			Name: "default-agent-claude", Realm: "default", Space: "default", Stack: "default",
			Labels: map[string]string{api.LabelTeam: "default", api.LabelRole: "agent"},
		}})
		if _, err := SetHostLogin(t.Context(), opts.Options, hostRequest(hostlogin.Env{}, LoginKukeon)); err != nil {
			t.Fatal(err)
		}
		f.writes = nil
		if _, err := Init(t.Context(), opts); err != nil {
			t.Fatal(err)
		}
		if len(f.writes) != 2 {
			t.Fatalf("writes = %v, want both teams recomposed", f.writes)
		}
		assertKukeonChoice(t, f)
	})
}
