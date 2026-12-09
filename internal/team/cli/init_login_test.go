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

package cli_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/team/config"
)

// withClaudeLogin gives the harness's invoking user a ~/.claude holding a
// Claude subscription login, owned by that user (user ID 1000 when the test
// runs as root), and returns the folder.
func withClaudeLogin(t *testing.T, h *harness, sudo bool) string {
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
	h.hostEnv = userEnv(home)
	if sudo {
		env := h.hostEnv
		env.Getuid = func() int { return 0 }
		env.Getenv = func(k string) string {
			return map[string]string{"SUDO_UID": "1000", "SUDO_USER": "me"}[k]
		}
		h.hostEnv = env
	}
	return dir
}

// claudeChoice is a stored team's role entry choice for claude.
func claudeChoice(t *testing.T, h *harness, team, role string) (config.ConnectorChoice, bool) {
	t.Helper()
	stored, err := config.DecodeTeam(bytes.NewReader(h.store.teams[team]))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range stored.Spec.Roles {
		if entry.Name == role {
			choice, ok := entry.Connectors["claude"]
			return choice, ok
		}
	}
	t.Fatalf("team %s has no role %s", team, role)
	return config.ConnectorChoice{}, false
}

// TestInitReportsHostLogins is issue #1878: init reports a login it finds in
// the invoking user's home, also under sudo, with the command that selects
// it, and chooses nothing: both teams keep their own logins and no host login
// identity is created.
func TestInitReportsHostLogins(t *testing.T) {
	for name, sudo := range map[string]bool{"user": false, "sudo": true} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			dir := withClaudeLogin(t, h, sudo)
			out, err := h.run(t, "init")
			if err != nil {
				t.Fatal(err)
			}
			command := "kuke team init --identity claude=host"
			if sudo {
				command = "sudo " + command
			}
			if !strings.Contains(out, "found a Claude subscription login in "+dir) ||
				!strings.Contains(out, "instead of logging in to kukeon: "+command+"\n") {
				t.Fatalf("output does not report the login:\n%s", out)
			}
			if strings.Contains(out, "SECRET") || strings.Contains(out, "found a Codex") {
				t.Fatalf("output reports more than the claude login:\n%s", out)
			}
			if len(h.store.volumes) != 0 {
				t.Fatalf("init created volumes %v", h.store.volumes)
			}
			for _, team := range []string{"default", "kuke"} {
				role := map[string]string{"default": "agent", "kuke": "majordomo"}[team]
				if choice, ok := claudeChoice(t, h, team, role); ok {
					t.Fatalf("team %s chose %+v without --identity", team, choice)
				}
			}
		})
	}
	t.Run("nothing found", func(t *testing.T) {
		h := newHarness(t)
		out, err := h.run(t, "init")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out, "--identity") {
			t.Fatalf("output suggests a login that does not exist:\n%s", out)
		}
	})
}

// TestInitIdentityHost is issue #1878: --identity claude=host needs --yes,
// then links the host login and points the default agent template and
// majordomo at it, on a fresh host and on an initialized one; a rerun changes
// nothing.
func TestInitIdentityHost(t *testing.T) {
	t.Run("needs --yes", func(t *testing.T) {
		h := newHarness(t)
		withClaudeLogin(t, h, true)
		out, err := h.run(t, "init", "--identity", "claude=host")
		if !errors.Is(err, errdefs.ErrHostLinkUnconfirmed) || !strings.Contains(err.Error(), "--yes") {
			t.Fatalf("err = %v", err)
		}
		if !strings.Contains(out, "can read and change this folder") {
			t.Fatalf("output does not show the access warning:\n%s", out)
		}
		if h.store.writes != 0 {
			t.Fatalf("writes = %d, want none", h.store.writes)
		}
	})
	t.Run("invalid value", func(t *testing.T) {
		h := newHarness(t)
		for _, value := range []string{"claude", "claude=shared", "=host"} {
			if _, err := h.run(t, "init", "--identity", value); !errors.Is(err, errdefs.ErrHostLoginChoice) {
				t.Fatalf("--identity %s: err = %v", value, err)
			}
		}
		if h.store.writes != 0 {
			t.Fatalf("writes = %d, want none", h.store.writes)
		}
	})
	t.Run("fresh host, then initialized host", func(t *testing.T) {
		h := newHarness(t)
		dir := withClaudeLogin(t, h, true)
		out, err := h.run(t, "init", "--identity", "claude=host", "--yes")
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		for _, want := range []string{
			"stored team kuke", "stored team default",
			"Linked " + dir + " as login identity host-claude.",
			"default-agent-claude: changed", "kuke-majordomo-claude: changed",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("output lacks %q:\n%s", want, out)
			}
		}
		if strings.Contains(out, "instead of logging in to kukeon") {
			t.Fatalf("output suggests the login it just chose:\n%s", out)
		}
		if vol, ok := h.store.volumes["host-claude"]; !ok || vol.Spec.HostPath != dir {
			t.Fatalf("host volume = %+v", h.store.volumes)
		}
		want := config.ConnectorChoice{Method: "manual", Identity: "host-claude"}
		if got, _ := claudeChoice(t, h, "default", "agent"); got != want {
			t.Fatalf("default agent choice = %+v", got)
		}
		if got, _ := claudeChoice(t, h, "kuke", "majordomo"); got != want {
			t.Fatalf("kuke majordomo choice = %+v", got)
		}

		writes := h.store.writes
		out, err = h.run(t, "init", "--identity", "claude=host", "--yes")
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if !strings.Contains(out, "applying the login choice only") ||
			!strings.Contains(out, "default-agent-claude: unchanged") ||
			!strings.Contains(out, "kuke-majordomo-claude: unchanged") || h.store.writes != writes {
			t.Fatalf("rerun wrote %d:\n%s", h.store.writes-writes, out)
		}
		// A plain rerun still refuses an initialized host, and keeps the
		// choice.
		if _, err = h.run(t, "init"); !errors.Is(err, errdefs.ErrTeamInitialized) {
			t.Fatalf("plain rerun: %v", err)
		}
		if got, _ := claudeChoice(t, h, "kuke", "majordomo"); got != want {
			t.Fatalf("plain rerun dropped the choice: %+v", got)
		}
		// --reapply keeps it too.
		if out, err = h.run(t, "init", "--reapply"); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if got, _ := claudeChoice(t, h, "default", "agent"); got != want {
			t.Fatalf("--reapply dropped the choice: %+v", got)
		}
	})
	t.Run("kukeon shares the agent template's login with majordomo (#2008)", func(t *testing.T) {
		h := newHarness(t)
		h.hostEnv = userEnv(t.TempDir())
		out, err := h.run(t, "init", "--identity", "claude=kukeon")
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		for _, want := range []string{
			"default-agent-claude: unchanged; it already uses the kukeon login (default-agent-claude-state).",
			"kuke-majordomo-claude: changed; team kuke, role majordomo now uses the kukeon login (default-agent-claude-state).",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("output lacks %q:\n%s", want, out)
			}
		}
		if strings.Contains(out, "can read and change this folder") || len(h.store.volumes) != 0 {
			t.Fatalf("kukeon warned or linked a folder: %v\n%s", h.store.volumes, out)
		}
		if got, ok := claudeChoice(t, h, "default", "agent"); ok && got.Identity != "" {
			t.Fatalf("default agent choice = %+v, want its own login", got)
		}
		want := config.ConnectorChoice{Method: "manual", Identity: "default-agent-claude-state@default/default/default"}
		if got, _ := claudeChoice(t, h, "kuke", "majordomo"); got != want {
			t.Fatalf("kuke majordomo choice = %+v, want %+v", got, want)
		}
		if out, err = h.run(t, "init", "--reapply"); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if got, _ := claudeChoice(t, h, "kuke", "majordomo"); got != want {
			t.Fatalf("--reapply dropped the choice: %+v", got)
		}
		if out, err = h.run(t, "init", "--identity", "claude=standalone"); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if got, _ := claudeChoice(t, h, "kuke", "majordomo"); got.Identity != "" {
			t.Fatalf("standalone kept the kukeon login: %+v", got)
		}
	})
	t.Run("no login found", func(t *testing.T) {
		h := newHarness(t)
		h.hostEnv = userEnv(t.TempDir())
		_, err := h.run(t, "init", "--identity", "claude=host", "--yes")
		if err == nil || !strings.Contains(err.Error(), "does not exist") {
			t.Fatalf("err = %v", err)
		}
		if len(h.store.volumes) != 0 {
			t.Fatalf("volumes = %v", h.store.volumes)
		}
	})
}
