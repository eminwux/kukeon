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
	"os"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/connector/hostlogin"
	"github.com/eminwux/kukeon/internal/connector/loginidentity"
)

// TestDetectHostLogins is issue #1878: init and Getting started report a
// usable login only. An empty folder, an invalid login file, another kind of
// credential, an unclear user and a root-owned folder are reported with a
// reason and never as found; the result never carries credential contents.
func TestDetectHostLogins(t *testing.T) {
	catalog := hostCatalog(t)
	detect := func(t *testing.T, env hostlogin.Env) loginidentity.HostLogin {
		t.Helper()
		got := loginidentity.DetectHostLogins(catalog, env)
		// Only the agent connector allows a host login folder.
		if len(got) != 1 || got[0].Connector != "agent" || got[0].Identity != "host-agent" {
			t.Fatalf("detected = %+v, want the agent connector only", got)
		}
		if strings.Contains(got[0].Reason+got[0].Login+got[0].Path, "SECRET") {
			t.Fatalf("the result carries credential contents: %+v", got[0])
		}
		return got[0]
	}

	t.Run("a usable login", func(t *testing.T) {
		dir, env := loginFolder(t, agentLogin)
		ownFolder(t, dir)
		got := detect(t, env)
		if !got.Found || got.Path != dir || got.Login != "an agent login" || got.Reason != "" {
			t.Fatalf("got %+v, want the login in %s", got, dir)
		}
	})
	for name, login := range map[string]string{
		"an empty folder":         "",
		"an invalid file":         "{not json",
		"another kind of content": `{"apiKey":"sk-SECRET-value"}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir, env := loginFolder(t, login)
			ownFolder(t, dir)
			if got := detect(t, env); got.Found || got.Reason == "" || got.Path != dir {
				t.Fatalf("got %+v, want no usable login with a reason", got)
			}
		})
	}
	t.Run("no folder", func(t *testing.T) {
		dir, env := loginFolder(t, agentLogin)
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		if got := detect(t, env); got.Found || !strings.Contains(got.Reason, "does not exist") {
			t.Fatalf("got %+v, want a missing folder", got)
		}
	})
	t.Run("an unclear user", func(t *testing.T) {
		_, env := loginFolder(t, agentLogin)
		env.Getenv = func(string) string { return "" }
		if got := detect(t, env); got.Found || !strings.Contains(got.Reason, "whose home") || got.Path != "" {
			t.Fatalf("got %+v, want an unclear home", got)
		}
	})
	t.Run("a root-owned folder", func(t *testing.T) {
		if os.Getuid() != 0 {
			t.Skip("only root can make a root-owned folder")
		}
		_, env := loginFolder(t, agentLogin)
		if got := detect(t, env); got.Found || !strings.Contains(got.Reason, "owned by root") {
			t.Fatalf("got %+v, want a root-owned folder refused", got)
		}
	})
	t.Run("no catalog", func(t *testing.T) {
		if got := loginidentity.DetectHostLogins(nil, hostlogin.Env{}); got != nil {
			t.Fatalf("got %+v", got)
		}
	})
}
