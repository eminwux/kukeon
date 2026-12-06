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
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/team/teamtest"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/config"
)

// fooHarness is the codex harness renamed foo: a harness kuke does not
// ship, defined in dir.
func fooHarness(t *testing.T, dir string) map[string]string {
	t.Helper()
	word := regexp.MustCompile(`\bcodex\b`)
	out := map[string]string{}
	for _, file := range []string{"harness.yaml", "images.yaml"} {
		raw, err := os.ReadFile(filepath.Join("../../../team/harnesses/codex", file))
		if err != nil {
			t.Fatal(err)
		}
		out[dir+"/"+file] = word.ReplaceAllString(string(raw), "foo")
	}
	return out
}

// defineFoo commits, in the kukeon repository, the foo harness at
// harnesses/foo and a majordomo role that declares it with definition, a
// harness entry written after `harnesses:`.
func (g *gitTeams) defineFoo(entry string) string {
	g.t.Helper()
	raw, err := os.ReadFile(filepath.Join("../../..", teamtest.MajordomoRole))
	if err != nil {
		g.t.Fatal(err)
	}
	role := strings.Replace(string(raw), "  harnesses:\n", "  harnesses:\n"+entry, 1)
	if role == string(raw) {
		g.t.Fatal("the majordomo role no longer has the harnesses the test extends")
	}
	files := fooHarness(g.t, "harnesses/foo")
	files[teamtest.MajordomoRole] = role
	return g.write(g.kukeon, files)
}

const fooDefined = "    foo:\n      approval: on-request\n      definition:\n        path: harnesses/foo\n"

// teamFile is a team of the majordomo role from Source kukeon on harnesses.
func teamFile(name string, harnesses ...string) []byte {
	return []byte("apiVersion: v1beta1\nkind: Team\nmetadata:\n  name: " + name + "\nspec:\n" +
		"  roles:\n    - name: majordomo\n      source: kukeon\n      path: team/roles/majordomo\n" +
		"  harnesses: [" + strings.Join(harnesses, ", ") + "]\n")
}

func (g *gitTeams) applyFile(raw []byte, dryRun bool) (Outcome, error) {
	g.t.Helper()
	opts := g.opts
	opts.DryRun = dryRun
	return ApplyFile(g.ctx, opts, raw, "team.yaml")
}

// TestRoleDefinedHarnessInstalls is #1733's role-defined harness ACs: a
// harness a role defines is installed by the first team that selects it,
// with its origin; a dry run only says so; a second team references it.
func TestRoleDefinedHarnessInstalls(t *testing.T) {
	t.Parallel()
	g := setupGitTeams(t)
	commit := g.defineFoo(fooDefined)

	writes := len(g.f.writes)
	out, err := g.applyFile(teamFile("acme", "foo"), true)
	if err != nil {
		t.Fatal(err)
	}
	note := "installs harness foo (kukeon, harnesses/foo), defined by role majordomo (kukeon:team/roles/majordomo)"
	if !slices.Contains(out.Plan.Notes, note) {
		t.Fatalf("dry run notes = %q, want %q", out.Plan.Notes, note)
	}
	if len(g.f.writes) != writes {
		t.Fatalf("a dry run wrote %v", g.f.writes[writes:])
	}
	if _, ok := g.f.blueprints["default/foo"]; ok {
		t.Fatal("a dry run stored the foo Blueprint")
	}

	if _, err = g.applyFile(teamFile("acme", "foo"), false); err != nil {
		t.Fatal(err)
	}
	stored, ok := g.f.blueprints["default/foo"]
	if !ok || stored.Metadata.Origin == nil {
		t.Fatal("the foo Blueprint was not installed")
	}
	if o := stored.Metadata.Origin; o.Source != config.KukeonSourceName || o.Path != "harnesses/foo" ||
		o.Commit != commit {
		t.Fatalf("origin = %+v, want kukeon harnesses/foo at %s", o, commit)
	}
	if g.config("acme-majordomo-foo") == nil {
		t.Fatal("no Config for majordomo on foo")
	}

	// A second team composes against the installed harness: no note, no
	// Blueprint write.
	harnessWrites := g.f.harnessWrites
	out, err = g.applyFile(teamFile("beta", "foo"), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range out.Plan.Notes {
		if strings.Contains(n, "installs harness") {
			t.Fatalf("second team notes %q", n)
		}
	}
	if g.f.harnessWrites != harnessWrites {
		t.Fatal("the second team wrote a harness Blueprint")
	}
	if g.f.blueprints["default/foo"].Metadata.Origin.Commit != commit {
		t.Fatal("the second team moved the installed harness")
	}
}

// TestRoleDefinedHarnessInstallIsAtomic: the harness a role defines goes in
// the team's one apply call, so an apply kukeond refuses installs nothing
// (issue #1733). A harness another writer installed since the plan with
// another origin refuses the apply; one with the same origin is kept.
func TestRoleDefinedHarnessInstallIsAtomic(t *testing.T) {
	t.Parallel()
	g := setupGitTeams(t)
	g.defineFoo(fooDefined)
	nothingWritten := func(t *testing.T, writes int) {
		t.Helper()
		if len(g.f.writes) != writes {
			t.Fatalf("a refused apply wrote %v", g.f.writes[writes:])
		}
		if g.f.teams["acme"] != nil {
			t.Fatal("a refused apply stored the Team")
		}
	}

	t.Run("precondition refused", func(t *testing.T) {
		out, err := g.applyFile(teamFile("acme", "foo"), true)
		if err != nil {
			t.Fatal(err)
		}
		out.Plan.ifRevision = "stale"
		writes := len(g.f.writes)
		if _, err = commit(g.ctx, g.f, out.Plan); !errors.Is(err, errdefs.ErrTeamChanged) {
			t.Fatalf("err = %v, want ErrTeamChanged", err)
		}
		req := g.f.requests[len(g.f.requests)-1]
		if !slices.Equal(req.Harnesses, []string{"foo"}) {
			t.Fatalf("request harnesses = %v, want [foo]", req.Harnesses)
		}
		if _, ok := g.f.blueprints["default/foo"]; ok {
			t.Fatal("a refused apply installed foo")
		}
		nothingWritten(t, writes)
	})

	other := func(source, path string) func() {
		return func() {
			g.f.blueprints["default/foo"] = api.CellBlueprintDoc{
				APIVersion: api.APIVersionV1Beta1, Kind: api.KindCellBlueprint,
				Metadata: api.CellBlueprintMetadata{
					Name: "foo", Realm: config.DefaultRealm,
					Origin: &api.CellBlueprintOrigin{Source: source, Path: path, Commit: "concurrent"},
				},
			}
		}
	}

	t.Run("installed since the plan with another origin", func(t *testing.T) {
		t.Cleanup(func() { delete(g.f.blueprints, "default/foo") })
		g.f.beforeApply = other("extras", "harnesses/foo")
		writes := len(g.f.writes)
		if _, err := g.applyFile(teamFile("acme", "foo"), false); !errors.Is(err, errdefs.ErrHarnessBlueprint) {
			t.Fatalf("err = %v, want ErrHarnessBlueprint", err)
		}
		if g.f.blueprints["default/foo"].Metadata.Origin.Commit != "concurrent" {
			t.Fatal("the apply replaced the harness installed since the plan")
		}
		nothingWritten(t, writes)
	})

	t.Run("installed since the plan with the same origin", func(t *testing.T) {
		g.f.beforeApply = other(config.KukeonSourceName, "harnesses/foo")
		if _, err := g.applyFile(teamFile("acme", "foo"), false); err != nil {
			t.Fatal(err)
		}
		if g.f.blueprints["default/foo"].Metadata.Origin.Commit != "concurrent" {
			t.Fatal("the apply replaced the harness installed since the plan")
		}
		if g.config("acme-majordomo-foo") == nil {
			t.Fatal("no Config for majordomo on foo")
		}
	})
}

// TestRoleDefinedHarnessFromAnotherSource: a definition naming another
// stored Source installs from it; one naming a Source that is not stored
// fails, naming the role and kuke create source.
func TestRoleDefinedHarnessFromAnotherSource(t *testing.T) {
	t.Parallel()
	g := setupGitTeams(t)
	g.defineFoo("    foo:\n      definition:\n        source: extras\n        path: lib/foo\n")

	_, err := g.applyFile(teamFile("acme", "foo"), false)
	if err == nil || !strings.Contains(err.Error(), "role majordomo") ||
		!strings.Contains(err.Error(), "kuke create source extras") || !errors.Is(err, errdefs.ErrSourceNotFound) {
		t.Fatalf("unstored source: err = %v", err)
	}
	if _, ok := g.f.blueprints["default/foo"]; ok {
		t.Fatal("a failed compose installed foo")
	}

	at := g.write(g.project, fooHarness(t, "lib/foo"))
	g.f.storeSource("extras", config.SourceSpec{URL: gitProjectURL, Branch: "main"})
	if _, err = g.applyFile(teamFile("acme", "foo"), false); err != nil {
		t.Fatal(err)
	}
	o := g.f.blueprints["default/foo"].Metadata.Origin
	if o == nil || o.Source != "extras" || o.Path != "lib/foo" || o.Commit != at {
		t.Fatalf("origin = %+v, want extras lib/foo at %s", o, at)
	}
}

// TestRoleDefinedHarnessRefusals: a definition that differs from the
// installed harness, and a harness kuke does not ship with no definition,
// fail before anything is written; a shipped harness needs none.
func TestRoleDefinedHarnessRefusals(t *testing.T) {
	t.Parallel()
	g := setupGitTeams(t)
	g.defineFoo(fooDefined)
	if _, err := g.applyFile(teamFile("acme", "foo"), false); err != nil {
		t.Fatal(err)
	}

	// Another path than the installed one.
	g.defineFoo("    foo:\n      definition:\n        path: harnesses/foo-next\n")
	g.write(g.kukeon, fooHarness(t, "harnesses/foo-next"))
	writes := len(g.f.writes)
	_, err := g.applyFile(teamFile("beta", "foo"), false)
	if err == nil || !errors.Is(err, errdefs.ErrHarnessDefinition) ||
		!strings.Contains(err.Error(), "role majordomo") ||
		!strings.Contains(err.Error(), "source kukeon, path harnesses/foo-next") ||
		!strings.Contains(err.Error(), "source kukeon, path harnesses/foo;") {
		t.Fatalf("conflict: err = %v", err)
	}
	if len(g.f.writes) != writes {
		t.Fatalf("a conflict wrote %v", g.f.writes[writes:])
	}

	// Another repository, same path.
	g.defineFoo("    foo:\n      definition:\n        source: extras\n        path: harnesses/foo\n")
	g.write(g.project, fooHarness(t, "harnesses/foo"))
	g.f.storeSource("extras", config.SourceSpec{URL: gitProjectURL, Branch: "main"})
	if _, err = g.applyFile(teamFile("beta", "foo"), false); err == nil ||
		!strings.Contains(err.Error(), "source extras, path harnesses/foo") {
		t.Fatalf("other repository: err = %v", err)
	}

	// A harness kuke does not ship, declared with no definition, on a realm
	// without it.
	g.defineFoo("    bar:\n      approval: on-request\n")
	_, err = g.applyFile(teamFile("gamma", "bar"), false)
	if err == nil || !errors.Is(err, errdefs.ErrHarnessNotInstalled) ||
		!strings.Contains(err.Error(), "role majordomo") || !strings.Contains(err.Error(), `harness "bar"`) ||
		!strings.Contains(err.Error(), "definition") {
		t.Fatalf("no definition: err = %v", err)
	}

	// A shipped harness is named only.
	if _, err = g.applyFile(teamFile("delta", "codex"), false); err != nil {
		t.Fatalf("shipped harness: %v", err)
	}
	// A role declaring an uninstalled harness the team does not select
	// composes on the ones it does.
	out, err := g.applyFile(teamFile("epsilon", "codex"), true)
	if err != nil || len(out.Plan.Pairs) != 1 || out.Plan.Pairs[0].Harness != "codex" {
		t.Fatalf("unselected harness: %v %+v", err, out.Plan)
	}
}

// TestRoleDefinitionURLRefused: a definition whose source is a URL is
// refused when the role is read.
func TestRoleDefinitionURLRefused(t *testing.T) {
	t.Parallel()
	g := setupGitTeams(t)
	g.defineFoo("    foo:\n      definition:\n        source: https://example.test/x/y\n        path: foo\n")
	_, err := g.applyFile(teamFile("acme", "codex"), false)
	if err == nil || !strings.Contains(err.Error(), "spec.harnesses.foo.definition.source") ||
		!strings.Contains(err.Error(), "is a URL") {
		t.Fatalf("err = %v", err)
	}
}
