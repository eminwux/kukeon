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

package gitremote

import (
	"os"
	"path/filepath"
	"testing"
)

// WithEnv replaces the process environment for git commands, so a test can
// point git at its own configuration without t.Setenv and run in parallel.
func TestWithEnvReplacesProcessEnvironment(t *testing.T) {
	t.Parallel()
	global := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(global, []byte("[kukeon]\n\tmarker = from-context\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+global)
	ctx := WithEnv(t.Context(), env)
	output, err := Run(ctx, "config", "--global", "--get", "kukeon.marker")
	if err != nil || string(output) != "from-context\n" {
		t.Fatalf("Run under WithEnv read %q, %v; want the context's global configuration", output, err)
	}
	// The context keeps its own copy: a later change to the caller's slice
	// doesn't reach it.
	env[len(env)-1] = "GIT_CONFIG_GLOBAL=" + os.DevNull
	if output, err = Run(ctx, "config", "--global", "--get", "kukeon.marker"); err != nil ||
		string(output) != "from-context\n" {
		t.Fatalf("WithEnv shares the caller's slice: read %q, %v", output, err)
	}
}

// The ssh command comes from the context's environment, as git would read it.
func TestWithEnvSSHCommand(t *testing.T) {
	t.Parallel()
	env := append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_SSH_COMMAND=first", "GIT_SSH_COMMAND=from-context")
	ctx := WithEnv(t.Context(), env)
	got, err := sshCommand(ctx, environ(ctx))
	if err != nil || got != "from-context" {
		t.Fatalf("sshCommand = %q, %v; want the last GIT_SSH_COMMAND of the context", got, err)
	}
}
