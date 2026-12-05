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

package compose_test

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/team/config"
	"gopkg.in/yaml.v3"
)

// majordomoAs is a role entry of the majordomo role (which declares claude,
// codex and opencode) under name, with its own harness list.
func majordomoAs(name string, harnesses ...string) config.Role {
	role := majordomo().Spec.Roles[0]
	role.Name = name
	role.Tasks = &[]config.TaskSelection{}
	role.Harnesses = harnesses
	return role
}

// TestPerRoleHarnesses is #1733's per-role picks: each role entry composes
// with its own list, which need not be a subset of the team's.
func TestPerRoleHarnesses(t *testing.T) {
	cfg, opts := fixture(t)
	team := inheritingTeam()
	team.Spec.Harnesses = []config.Harness{claudeSelection()}
	team.Spec.Roles = []config.Role{majordomoAs("dev", "claude", "codex"), majordomoAs("pm", "claude")}
	result, err := composeInstalled(t, cfg, team, opts)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := pairList(result), []string{"dev/claude", "dev/codex", "pm/claude"}; !slices.Equal(got, want) {
		t.Fatalf("pairs = %v, want %v", got, want)
	}

	// The YAML form of the same declaration composes the same.
	raw := []byte(`apiVersion: v1beta1
kind: Team
metadata:
  name: root
spec:
  harnesses: [claude]
  roles:
    - { name: dev, source: kukeon, path: team/roles/majordomo, needs: { image: [go] }, tasks: [], harnesses: [claude, codex] }
    - { name: pm, source: kukeon, path: team/roles/majordomo, needs: { image: [go] }, tasks: [], harnesses: [claude] }
`)
	decoded, err := config.DecodeTeam(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	again, err := composeInstalled(t, cfg, decoded, opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := pairList(again); !slices.Equal(got, pairList(result)) {
		t.Fatalf("decoded pairs = %v", got)
	}

	// A role entry without a list composes with the team's list as before.
	team.Spec.Roles = []config.Role{majordomoAs("dev"), majordomoAs("pm", "codex")}
	result, err = composeInstalled(t, cfg, team, opts)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := pairList(result), []string{"dev/claude", "pm/codex"}; !slices.Equal(got, want) {
		t.Fatalf("inheriting pairs = %v, want %v", got, want)
	}
}

// TestPerRoleHarnessRefusals: a role entry naming a harness the role does
// not declare fails, naming the role and the harness.
func TestPerRoleHarnessRefusals(t *testing.T) {
	cfg, opts := fixture(t)
	team := inheritingTeam()
	team.Spec.Harnesses = []config.Harness{claudeSelection()}
	team.Spec.Roles = []config.Role{majordomoAs("dev", "claude", "script")}
	_, err := composeInstalled(t, cfg, team, opts)
	if err == nil || !strings.Contains(err.Error(), "role dev does not declare harness script") {
		t.Fatalf("err = %v", err)
	}
}

// TestHarnessShorthand: `harness: script` composes the same as
// `harnesses: [script]`.
func TestHarnessShorthand(t *testing.T) {
	render := func(role config.Role) []byte {
		t.Helper()
		cfg, opts, _ := scriptFixture(t, []config.Harness{claudeSelection()}, role)
		out, err := composeInstalled(t, cfg, scriptTeam(cfg), opts)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := out.MarshalYAML()
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	pinned := tickerSelection()
	pinned.Harness = scriptHarness
	listed := tickerSelection()
	listed.Harnesses = []string{scriptHarness}
	if a, b := render(pinned), render(listed); !bytes.Equal(a, b) || !bytes.Contains(a, []byte("-ticker-script")) {
		t.Fatalf("shorthand differs:\n%s\n---\n%s", a, b)
	}
}

// TestRoleDefinitionIsRead: a definition naming a URL is refused when the
// role is read; a selected harness with a definition that is not installed
// is reported as such, and one with none names definition.
func TestRoleDefinitionIsRead(t *testing.T) {
	for _, tc := range []struct{ name, entry, harness, want string }{
		{
			"url", "    foo:\n      definition:\n        source: git@example.test:x/y\n        path: foo\n", "claude",
			"spec.harnesses.foo.definition.source: \"git@example.test:x/y\" is a URL",
		},
		{"no path", "    foo:\n      definition:\n        source: extras\n", "claude", "definition.path"},
		{"no definition", "    foo: {}\n", "foo", "add definition: { source, path } to spec.harnesses.foo"},
		{"definition", "    foo:\n      definition:\n        path: harnesses/foo\n", "foo", `harness "foo" is not installed`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, opts := fixture(t)
			source := opts.Sources["kukeon"].(fstest.MapFS)
			editRole(source, "  harnesses:\n", "  harnesses:\n"+tc.entry)
			team := inheritingTeam()
			team.Spec.Harnesses = []config.Harness{{Name: tc.harness}}
			team.Spec.Roles = []config.Role{majordomoAs("dev")}
			_, err := composeInstalled(t, cfg, team, opts)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if tc.harness == "foo" && !errors.Is(err, errdefs.ErrHarnessNotInstalled) {
				t.Fatalf("err = %v, want ErrHarnessNotInstalled", err)
			}
		})
	}
}

// TestRoleHarnessesMarshal: an entry's list round-trips through YAML.
func TestRoleHarnessesMarshal(t *testing.T) {
	raw, err := yaml.Marshal(majordomoAs("dev", "claude", "codex"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "harnesses:\n    - claude\n    - codex\n") {
		t.Fatalf("marshaled:\n%s", raw)
	}
}
