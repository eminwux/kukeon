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

package hostlogin_test

import (
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/connector/hostlogin"
	"github.com/eminwux/kukeon/internal/errdefs"
)

// secret is the credential value every fixture carries: no Result may echo
// it.
const secret = "sk-SECRET-must-not-leak-0123456789"

// claudeRule and codexRule mirror the host blocks of the shipped connector
// definitions.
func claudeRule() hostlogin.Rule {
	return hostlogin.Rule{
		Title:    "a Claude subscription login",
		Requires: []string{"claudeAiOauth.refreshToken", "claudeAiOauth.accessToken"},
	}
}

func codexRule() hostlogin.Rule {
	return hostlogin.Rule{
		Title:         "a ChatGPT login",
		Requires:      []string{"tokens.refresh_token", "tokens.access_token"},
		Unless:        []string{"auth_mode=apikey"},
		KeyringFile:   "config.toml",
		KeyringKey:    "cli_auth_credentials_store",
		KeyringValues: []string{"keyring", "auto"},
		// Codex never reads auth.json under `keyring`; under `auto` it falls
		// back to it.
		KeyringExclusive: []string{"keyring"},
	}
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestInspect(t *testing.T) {
	cases := []struct {
		name    string
		marker  string
		rule    hostlogin.Rule
		files   map[string]string
		found   bool
		reason  string
		symlink bool
		// unreadable: Check reports Unreadable rather than NoLogin.
		unreadable bool
	}{
		{
			name:   "empty folder",
			marker: ".credentials.json",
			rule:   claudeRule(),
			reason: "missing",
		},
		{
			name:   "invalid file",
			marker: ".credentials.json",
			rule:   claudeRule(),
			files:  map[string]string{".credentials.json": "{not json " + secret},
			reason: "not a valid login file",
		},
		{
			name:   "subscription login",
			marker: ".credentials.json",
			rule:   claudeRule(),
			files: map[string]string{".credentials.json": `{"claudeAiOauth":{"accessToken":"` + secret +
				`","refreshToken":"` + secret + `"}}`},
			found:  true,
			reason: "a Claude subscription login",
		},
		{
			name:   "login object without tokens",
			marker: ".credentials.json",
			rule:   claudeRule(),
			files:  map[string]string{".credentials.json": `{"claudeAiOauth":{"accessToken":"","refreshToken":null}}`},
			reason: "holds no Claude subscription login",
		},
		{
			name:   "API-key-only auth.json",
			marker: "auth.json",
			rule:   codexRule(),
			files:  map[string]string{"auth.json": `{"auth_mode":"apikey","OPENAI_API_KEY":"` + secret + `"}`},
			reason: "another kind of credential",
		},
		{
			name:   "API key with leftover tokens is still an API key",
			marker: "auth.json",
			rule:   codexRule(),
			files: map[string]string{"auth.json": `{"auth_mode":"ApiKey","tokens":{"refresh_token":"` + secret +
				`"}}`},
			reason: "another kind of credential",
		},
		{
			name:   "ChatGPT login",
			marker: "auth.json",
			rule:   codexRule(),
			files: map[string]string{"auth.json": `{"auth_mode":"chatgpt","tokens":{"access_token":"` + secret +
				`","refresh_token":"` + secret + `"}}`},
			found:  true,
			reason: "a ChatGPT login",
		},
		{
			name:   "keyring store",
			marker: "auth.json",
			rule:   codexRule(),
			files:  map[string]string{"config.toml": "model = \"x\"\ncli_auth_credentials_store = \"keyring\"\n"},
			reason: "system keyring",
		},
		{
			name:   "keyring store with a leftover login file is no login",
			marker: "auth.json",
			rule:   codexRule(),
			files: map[string]string{
				"config.toml": "cli_auth_credentials_store = \"keyring\"\n",
				"auth.json": `{"auth_mode":"chatgpt","tokens":{"access_token":"` + secret +
					`","refresh_token":"` + secret + `"}}`,
			},
			reason: "system keyring",
		},
		{
			name:   "auto store with a login file is a login",
			marker: "auth.json",
			rule:   codexRule(),
			files: map[string]string{
				"config.toml": "cli_auth_credentials_store = \"auto\"\n",
				"auth.json": `{"auth_mode":"chatgpt","tokens":{"access_token":"` + secret +
					`","refresh_token":"` + secret + `"}}`,
			},
			found:  true,
			reason: "a ChatGPT login",
		},
		{
			name:   "auto store without a login file",
			marker: "auth.json",
			rule:   codexRule(),
			files:  map[string]string{"config.toml": "cli_auth_credentials_store = \"auto\"\n"},
			reason: "system keyring",
		},
		{
			name:   "file store is not a keyring",
			marker: "auth.json",
			rule:   codexRule(),
			files:  map[string]string{"config.toml": "cli_auth_credentials_store = \"file\"\n"},
			reason: "missing",
		},
		{
			name:   "no rule: the file is enough",
			marker: "login",
			files:  map[string]string{"login": secret},
			found:  true,
			reason: "a login",
		},
		{
			name:       "symlink out of the folder is not followed",
			marker:     ".credentials.json",
			rule:       claudeRule(),
			symlink:    true,
			reason:     "cannot be read",
			unreadable: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, content := range tc.files {
				writeFile(t, dir, name, content)
			}
			if tc.symlink {
				outside := t.TempDir()
				writeFile(t, outside, "creds.json", `{"claudeAiOauth":{"accessToken":"`+secret+`"}}`)
				if err := os.Symlink(filepath.Join(outside, "creds.json"), filepath.Join(dir, tc.marker)); err != nil {
					t.Fatal(err)
				}
			}
			found, reason := hostlogin.Inspect(dir, tc.marker, tc.rule)
			if found != tc.found {
				t.Errorf("found = %v, want %v (reason %q)", found, tc.found, reason)
			}
			want := hostlogin.NoLogin
			switch {
			case tc.found:
				want = hostlogin.LoggedIn
			case tc.unreadable:
				want = hostlogin.Unreadable
			}
			if state, _ := hostlogin.Check(dir, tc.marker, tc.rule); state != want {
				t.Errorf("Check state = %v, want %v", state, want)
			}
			if !strings.Contains(reason, tc.reason) {
				t.Errorf("reason = %q, want it to mention %q", reason, tc.reason)
			}
			if strings.Contains(reason, secret) || strings.Contains(reason, "SECRET") {
				t.Errorf("reason %q leaks the credential", reason)
			}
		})
	}
}

// TestCheck_UnreadableFolder: a folder this process cannot read (another
// user's, say) is Unreadable, not NoLogin: whether it holds a login is not
// known. Root reads any folder, so the case needs a non-root test user, as
// CI runs.
func TestCheck_UnreadableFolder(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads any folder")
	}
	dir := t.TempDir()
	writeFile(t, dir, "auth.json", `{"tokens":{"access_token":"`+secret+`"}}`)
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	state, reason := hostlogin.Check(dir, "auth.json", codexRule())
	if state != hostlogin.Unreadable || !strings.Contains(reason, "cannot be read") {
		t.Errorf("Check = %v, %q; want Unreadable", state, reason)
	}
	if strings.Contains(reason, secret) {
		t.Errorf("reason %q leaks the credential", reason)
	}
}

func TestInspect_NoMarker(t *testing.T) {
	for _, marker := range []string{"", "../escape.json", "/abs/path"} {
		if found, _ := hostlogin.Inspect(t.TempDir(), marker, claudeRule()); found {
			t.Errorf("marker %q: found a login", marker)
		}
	}
}

// fakeEnv is an Env over a fixed user table.
func fakeEnv(uid int, vars map[string]string, users ...user.User) hostlogin.Env {
	return hostlogin.Env{
		Getenv: func(k string) string { return vars[k] },
		Getuid: func() int { return uid },
		LookupUID: func(id string) (*user.User, error) {
			for i := range users {
				if users[i].Uid == id {
					return &users[i], nil
				}
			}
			return nil, errors.New("unknown user")
		},
		LookupName: func(name string) (*user.User, error) {
			for i := range users {
				if users[i].Username == name {
					return &users[i], nil
				}
			}
			return nil, errors.New("unknown user")
		},
	}
}

func TestInvokingHome(t *testing.T) {
	alice := user.User{Uid: "1000", Username: "alice", HomeDir: "/home/alice"}
	bob := user.User{Uid: "1001", Username: "bob", HomeDir: "/home/bob"}
	root := user.User{Uid: "0", Username: "root", HomeDir: "/root"}
	cases := []struct {
		name    string
		env     hostlogin.Env
		home    string
		unclear bool
	}{
		{name: "non-root user", env: fakeEnv(1000, nil, alice), home: "/home/alice"},
		{
			name: "non-root ignores HOME",
			env:  fakeEnv(1000, map[string]string{"HOME": "/elsewhere"}, alice),
			home: "/home/alice",
		},
		{name: "unknown non-root user", env: fakeEnv(1234, nil, alice), unclear: true},
		{
			name: "sudo by alice",
			env:  fakeEnv(0, map[string]string{"SUDO_UID": "1000", "SUDO_USER": "alice"}, alice, root),
			home: "/home/alice",
		},
		{name: "root without sudo", env: fakeEnv(0, nil, root), unclear: true},
		{
			name:    "sudo by root",
			env:     fakeEnv(0, map[string]string{"SUDO_UID": "0", "SUDO_USER": "root"}, root),
			unclear: true,
		},
		{
			name:    "ambiguous sudo variables",
			env:     fakeEnv(0, map[string]string{"SUDO_UID": "1000", "SUDO_USER": "bob"}, alice, bob),
			unclear: true,
		},
		{
			name:    "sudo user unknown",
			env:     fakeEnv(0, map[string]string{"SUDO_UID": "1500", "SUDO_USER": "carol"}, alice),
			unclear: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home, err := hostlogin.InvokingHome(tc.env)
			if tc.unclear {
				if !errors.Is(err, errdefs.ErrHostHomeUnclear) {
					t.Fatalf("err = %v, want ErrHostHomeUnclear", err)
				}
				return
			}
			if err != nil || home != tc.home {
				t.Fatalf("home = %q, %v; want %q", home, err, tc.home)
			}
		})
	}
}

func TestDetect(t *testing.T) {
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(home, ".claude"), ".credentials.json",
		`{"claudeAiOauth":{"refreshToken":"`+secret+`"}}`)
	env := fakeEnv(os.Getuid()+1000, nil, user.User{Uid: itoa(os.Getuid() + 1000), Username: "u", HomeDir: home})
	if os.Getuid() == 0 {
		// Root runs the test suite in CI: InvokingHome needs a sudo user.
		env = fakeEnv(0, map[string]string{"SUDO_UID": "1000", "SUDO_USER": "u"},
			user.User{Uid: "1000", Username: "u", HomeDir: home})
	}
	req := hostlogin.Request{Connector: "claude", Marker: ".credentials.json", Dir: ".claude", Rule: claudeRule()}

	res, err := hostlogin.Detect(req, env)
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if !res.Found || res.Dir != filepath.Join(home, ".claude") {
		t.Errorf("result = %+v, want a login in %s", res, filepath.Join(home, ".claude"))
	}
	if res.UID != os.Getuid() {
		t.Errorf("UID = %d, want the folder owner %d", res.UID, os.Getuid())
	}

	t.Run("explicit path wins over home", func(t *testing.T) {
		other := t.TempDir()
		link := filepath.Join(t.TempDir(), "link")
		if linkErr := os.Symlink(other, link); linkErr != nil {
			t.Fatal(linkErr)
		}
		r := req
		r.Path = link
		got, detectErr := hostlogin.Detect(r, env)
		if detectErr != nil {
			t.Fatal(detectErr)
		}
		if got.Found || got.Dir != other {
			t.Errorf("result = %+v, want no login in the resolved %s", got, other)
		}
	})

	t.Run("missing path", func(t *testing.T) {
		r := req
		r.Path = filepath.Join(home, "nope")
		if _, detectErr := hostlogin.Detect(r, env); !errors.Is(detectErr, errdefs.ErrHostLoginFolder) {
			t.Errorf("err = %v, want ErrHostLoginFolder", detectErr)
		}
	})

	t.Run("path is a file", func(t *testing.T) {
		r := req
		r.Path = filepath.Join(home, ".claude", ".credentials.json")
		if _, detectErr := hostlogin.Detect(r, env); !errors.Is(detectErr, errdefs.ErrHostLoginFolder) {
			t.Errorf("err = %v, want ErrHostLoginFolder", detectErr)
		}
	})

	t.Run("missing home folder", func(t *testing.T) {
		r := req
		r.Dir = ".codex"
		if _, detectErr := hostlogin.Detect(r, env); !errors.Is(detectErr, errdefs.ErrHostLoginFolder) {
			t.Errorf("err = %v, want ErrHostLoginFolder", detectErr)
		}
	})

	t.Run("unclear home asks for --path", func(t *testing.T) {
		if _, detectErr := hostlogin.Detect(req, fakeEnv(0, nil)); !errors.Is(detectErr, errdefs.ErrHostHomeUnclear) {
			t.Errorf("err = %v, want ErrHostHomeUnclear", detectErr)
		}
	})
}

func itoa(n int) string { return strconv.Itoa(n) }
