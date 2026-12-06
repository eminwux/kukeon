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
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/team/gitremote"
)

// testGit is the git environment of one test. The code under test reads it
// through gitremote.WithEnv (ctx) and the fixture commands through run, so
// the test needs no t.Setenv and can run in parallel. It starts from the
// process environment with no system or global git configuration.
type testGit struct {
	t   *testing.T
	env []string
}

func newTestGit(t *testing.T) *testGit {
	t.Helper()
	return &testGit{t: t, env: append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)}
}

// set sets key in the environment, as t.Setenv would for the process.
func (g *testGit) set(key, value string) {
	g.unset(key)
	g.env = append(g.env, key+"="+value)
}

// unset removes key from the environment.
func (g *testGit) unset(key string) {
	g.env = slices.DeleteFunc(g.env, func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return k == key
	})
}

// get returns the value of key in the environment.
func (g *testGit) get(key string) string {
	for _, kv := range slices.Backward(g.env) {
		if k, v, ok := strings.Cut(kv, "="); ok && k == key {
			return v
		}
	}
	return ""
}

// ctx is the test's context, with the environment the code under test runs
// git with.
func (g *testGit) ctx() context.Context {
	return gitremote.WithEnv(g.t.Context(), g.env)
}

// run is fixtureGit under the environment.
func (g *testGit) run(dir string, args ...string) string {
	g.t.Helper()
	argv := append(append([]string{"-C", dir}, fixtureQuietGit()...), args...)
	cmd := exec.CommandContext(g.t.Context(), "git", argv...)
	cmd.Env = g.env
	raw, err := cmd.CombinedOutput()
	if err != nil {
		g.t.Fatalf("fixture Git failed: %v %s", err, raw)
	}
	return strings.TrimSpace(string(raw))
}
