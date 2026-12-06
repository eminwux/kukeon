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

package connector_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/cmd/kuke/connector"
	kukeshared "github.com/eminwux/kukeon/cmd/kuke/shared"
	"github.com/eminwux/kukeon/internal/connector/hostlogin"
	"github.com/eminwux/kukeon/internal/errdefs"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/connector/connectortest"
)

const hostSecret = "sk-HOST-SECRET-value"

// hostHome makes a home whose .claude folder holds a subscription login, and
// the Env of a sudo user owning it. It returns the folder, its owner's user
// ID and the Env. The folder belongs to the user running the test, or to user
// ID 1000 when the test runs as root, since a root-owned folder is refused:
// the tests run either way.
func hostHome(t *testing.T) (string, int, hostlogin.Env) {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, ".claude")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, ".credentials.json"),
		`{"claudeAiOauth":{"accessToken":"`+hostSecret+`","refreshToken":"`+hostSecret+`"}}`)
	owner := os.Getuid()
	if owner == 0 {
		owner = 1000
		if err := os.Chown(dir, owner, owner); err != nil {
			t.Fatalf("chown the fixture folder: %v", err)
		}
	}
	u := user.User{Uid: "1000", Username: "u", HomeDir: home}
	return dir, owner, hostlogin.Env{
		Getenv:     func(k string) string { return map[string]string{"SUDO_UID": "1000", "SUDO_USER": "u"}[k] },
		Getuid:     func() int { return 0 },
		LookupUID:  func(string) (*user.User, error) { return &u, nil },
		LookupName: func(string) (*user.User, error) { return &u, nil },
	}
}

// runLink runs `kuke connector` with a host Env, an input and whether that
// input is a terminal.
func runLink(
	t *testing.T, daemon *fakeDaemon, env hostlogin.Env, terminal bool, input string, args ...string,
) (string, error) {
	t.Helper()
	cmd := connector.NewConnectorCmdWithCatalog(connectortest.Catalog(t))
	out := &bytes.Buffer{}
	cmd.SetOut(out)
	cmd.SetErr(out)
	cmd.SetIn(strings.NewReader(input))
	ctx := context.WithValue(context.Background(), kukeshared.MockControllerKey{}, connector.Client(daemon))
	ctx = context.WithValue(ctx, connector.MockHostEnvKey{}, env)
	cmd.SetContext(context.WithValue(ctx, connector.MockInteractiveKey{}, terminal))
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

// TestConnectorLink pins `kuke connector link` (issue #1877): it finds the
// login in the invoking user's folder, shows the access warning, asks — or
// needs --yes when the input is no terminal — and creates a host Volume
// pointing at the folder. It never prints the credential.
func TestConnectorLink(t *testing.T) {
	dir, owner, env := hostHome(t)

	t.Run("--yes links without a prompt", func(t *testing.T) {
		daemon := newFakeDaemon()
		out, err := runLink(t, daemon, env, false, "", "link", "claude", "--yes")
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		vol, ok := daemon.volumes["default///host-claude"]
		if !ok {
			t.Fatalf("no host-claude volume created: %v\n%s", daemon.volumes, out)
		}
		if vol.Spec.HostPath != dir || vol.Spec.HostUID != owner || vol.Spec.Connector != "claude" ||
			vol.Spec.Method != "manual" || vol.Spec.ReclaimPolicy != v1beta1.ReclaimRetain {
			t.Errorf("volume spec = %+v", vol.Spec)
		}
		for _, want := range []string{"Agents that use this login can read and change this folder", dir, "Linked"} {
			if !strings.Contains(out, want) {
				t.Errorf("output lacks %q:\n%s", want, out)
			}
		}
		if strings.Contains(out, hostSecret) {
			t.Errorf("output leaks the credential:\n%s", out)
		}

		again, err := runLink(t, daemon, env, false, "", "link", "claude", "--yes")
		if err != nil || !strings.Contains(again, "already points at") {
			t.Errorf("relink = %v\n%s", err, again)
		}
	})

	t.Run("no terminal and no --yes", func(t *testing.T) {
		daemon := newFakeDaemon()
		out, err := runLink(t, daemon, env, false, "yes\n", "link", "claude")
		if !errors.Is(err, errdefs.ErrHostLinkUnconfirmed) || len(daemon.volumes) != 0 {
			t.Errorf("err = %v, volumes %v\n%s", err, daemon.volumes, out)
		}
	})

	t.Run("prompt answered no", func(t *testing.T) {
		daemon := newFakeDaemon()
		out, err := runLink(t, daemon, env, true, "no\n", "link", "claude")
		if !errors.Is(err, errdefs.ErrHostLinkUnconfirmed) || len(daemon.volumes) != 0 {
			t.Errorf("err = %v, volumes %v\n%s", err, daemon.volumes, out)
		}
	})

	t.Run("prompt answered yes, named and scoped", func(t *testing.T) {
		daemon := newFakeDaemon()
		out, err := runLink(t, daemon, env, true, "maybe\nyes\n", "link", "claude", "mine", "--space", "dev")
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if _, ok := daemon.volumes["default/dev//mine"]; !ok {
			t.Errorf("volumes = %v, want default/dev//mine", daemon.volumes)
		}
	})

	t.Run("another host", func(t *testing.T) {
		daemon := newFakeDaemon()
		daemon.notSameHost = true
		_, err := runLink(t, daemon, env, false, "", "link", "claude", "--yes")
		if !errors.Is(err, errdefs.ErrNotSameHost) || len(daemon.volumes) != 0 {
			t.Errorf("err = %v, volumes %v", err, daemon.volumes)
		}
	})

	t.Run("folder without a login", func(t *testing.T) {
		empty := t.TempDir()
		daemon := newFakeDaemon()
		_, err := runLink(t, daemon, env, false, "", "link", "claude", "--yes", "--path", empty)
		if !errors.Is(err, errdefs.ErrHostLoginNotFound) || len(daemon.volumes) != 0 {
			t.Errorf("err = %v, volumes %v", err, daemon.volumes)
		}
	})

	t.Run("connector without a host folder", func(t *testing.T) {
		_, err := runLink(t, newFakeDaemon(), env, false, "", "link", "git", "--yes")
		if !errors.Is(err, errdefs.ErrHostLinkNotAllowed) {
			t.Errorf("err = %v, want ErrHostLinkNotAllowed", err)
		}
	})
}

// TestConnectorListHostLogin: a host login identity lists as TYPE host-login
// with its folder; its status is read from the folder on the daemon's host
// and is unknown elsewhere.
func TestConnectorListHostLogin(t *testing.T) {
	dir, owner, _ := hostHome(t)
	daemon := newFakeDaemon()
	daemon.volumes = map[string]v1beta1.VolumeDoc{
		"default///host-claude": {
			Metadata: v1beta1.VolumeMetadata{Name: "host-claude", Realm: "default"},
			Spec: v1beta1.VolumeSpec{
				Connector: "claude", Method: "manual", LoginMarker: ".credentials.json",
				ReclaimPolicy: v1beta1.ReclaimRetain, HostPath: dir, HostUID: owner,
			},
		},
	}
	out, err := run(t, daemon, "", nil, "list")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !hasRow(out, []string{"claude", "host-claude", "default", "host-login", "logged", "in", "-"}) {
		t.Errorf("no logged-in host-login row:\n%s", out)
	}
	if !strings.Contains(out, "HOST LOGIN FOLDERS") || !strings.Contains(out, dir) {
		t.Errorf("no host folder table:\n%s", out)
	}

	daemon.notSameHost = true
	out, err = run(t, daemon, "", nil, "list")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !hasRow(out, []string{"claude", "host-claude", "default", "host-login", "unknown", "-"}) {
		t.Errorf("no unknown host-login row on another host:\n%s", out)
	}
}
