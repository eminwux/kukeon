// Copyright 2025 Emiliano Spinella (eminwux)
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

package ctr

import (
	"context"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/gitcred/gitplan"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	runtimespec "github.com/opencontainers/runtime-spec/specs-go"
)

// fullGitSpec mirrors the canonical pre-#1472 team blueprint git block: author
// + committer identity, an SSH signing key path, commit + tag signing, and an
// allowed-signers file.
func fullGitSpec() *intmodel.ContainerGit {
	return &intmodel.ContainerGit{
		Author:         &intmodel.GitIdentity{Name: "Emiliano Spinella", Email: "dev@eminwux.com"},
		Committer:      &intmodel.GitIdentity{Name: "Emiliano Spinella", Email: "dev@eminwux.com"},
		SigningKey:     "/home/claude/.ssh/id_ed25519.pub",
		Sign:           []string{intmodel.GitSignCommits, intmodel.GitSignTags},
		AllowedSigners: "/home/claude/.ssh/allowed_signers",
	}
}

func gitEnvMap(env []string) map[string]string {
	out := make(map[string]string, len(env))
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		out[k] = v
	}
	return out
}

// TestKukeonContainerEnv_GitPointsAtStagedConfig locks the #1472 rendering: a
// git block no longer expands to GIT_AUTHOR_* / GIT_CONFIG_* env (which would
// outrank a repo's local config and so defeat per-repo identity). The only git
// entry is GIT_CONFIG_SYSTEM naming the staged cell-global gitconfig.
func TestKukeonContainerEnv_GitPointsAtStagedConfig(t *testing.T) {
	env := kukeonContainerEnv(intmodel.ContainerSpec{ID: "work", Git: fullGitSpec()})
	got := gitEnvMap(env)
	if got[gitplan.ConfigEnv] != gitplan.ConfigPath() {
		t.Errorf("%s = %q, want %q (env: %v)", gitplan.ConfigEnv, got[gitplan.ConfigEnv], gitplan.ConfigPath(), env)
	}
	for k := range got {
		if strings.HasPrefix(k, "GIT_AUTHOR_") || strings.HasPrefix(k, "GIT_COMMITTER_") ||
			strings.HasPrefix(k, "GIT_CONFIG_KEY_") || k == "GIT_CONFIG_COUNT" {
			t.Errorf("env carries %q; identity must live in the gitconfig file, not env", k)
		}
	}
}

// TestKukeonContainerEnv_RepoGitAloneNeedsConfig asserts a container whose only
// git declaration is on a repo still gets the staged config wired.
func TestKukeonContainerEnv_RepoGitAloneNeedsConfig(t *testing.T) {
	env := kukeonContainerEnv(intmodel.ContainerSpec{
		ID: "work",
		Repos: []intmodel.ContainerRepo{{
			Name: "r", URL: "https://example.com/o/r.git",
			Git: &intmodel.RepoGit{Author: &intmodel.GitIdentity{Name: "A", Email: "a@example.com"}},
		}},
	})
	if gitEnvMap(env)[gitplan.ConfigEnv] != gitplan.ConfigPath() {
		t.Errorf("repo-scoped git did not wire %s (env: %v)", gitplan.ConfigEnv, env)
	}
}

// TestKukeonContainerEnv_UserEnvWinsOverGitConfig asserts an explicit env entry
// overrides the kukeon-provided config pointer, with no duplicate left behind.
func TestKukeonContainerEnv_UserEnvWinsOverGitConfig(t *testing.T) {
	env := kukeonContainerEnv(intmodel.ContainerSpec{
		ID:  "work",
		Git: fullGitSpec(),
		Env: []string{gitplan.ConfigEnv + "=/custom"},
	})
	n := 0
	for _, kv := range env {
		if strings.HasPrefix(kv, gitplan.ConfigEnv+"=") {
			n++
		}
	}
	if n != 1 || gitEnvMap(env)[gitplan.ConfigEnv] != "/custom" {
		t.Errorf("explicit env should win exactly once, got %v", env)
	}
}

// TestKukeonContainerEnv_NoGitNoEntries locks that a spec without any git
// declaration emits no GIT_* entries at all.
func TestKukeonContainerEnv_NoGitNoEntries(t *testing.T) {
	for _, kv := range kukeonContainerEnv(intmodel.ContainerSpec{ID: "work"}) {
		if strings.HasPrefix(kv, "GIT_") {
			t.Errorf("env carries unexpected git entry %q with no git block", kv)
		}
	}
}

// TestFreshProcessEnv_GitPointsAtStagedConfig pins that a reused container's
// refreshed env points git at the staged gitconfig and carries no
// GIT_AUTHOR_* block. The pointer doesn't depend on the mounts the existing
// OCI spec lists: every container is created with the staged git mount.
func TestFreshProcessEnv_GitPointsAtStagedConfig(t *testing.T) {
	ctx := context.Background()
	in := intmodel.ContainerSpec{ID: "work", Git: fullGitSpec()}
	spec := &runtimespec.Spec{
		Process: &runtimespec.Process{Env: []string{"PATH=/bin"}},
		Mounts:  []runtimespec.Mount{{Destination: "/kept"}},
	}
	if err := withOriginalImageEnv(ctx, nil, nil, spec); err != nil {
		t.Fatal(err)
	}
	if err := WithFreshProcessEnv(in, "")(ctx, nil, nil, spec); err != nil {
		t.Fatal(err)
	}
	got := gitEnvMap(spec.Process.Env)
	if got[gitplan.ConfigEnv] != gitplan.ConfigPath() {
		t.Errorf(
			"%s = %q, want %q (env: %v)",
			gitplan.ConfigEnv,
			got[gitplan.ConfigEnv],
			gitplan.ConfigPath(),
			spec.Process.Env,
		)
	}
	if _, ok := got["GIT_AUTHOR_NAME"]; ok {
		t.Errorf("refreshed env carries GIT_AUTHOR_NAME: %v", spec.Process.Env)
	}
}
