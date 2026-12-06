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
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
)

func (g *gitTeams) updateHarness(name, ref string, dryRun bool) (HarnessUpdate, error) {
	g.t.Helper()
	opts := g.opts
	opts.DryRun = dryRun
	return UpdateHarness(g.ctx, HarnessUpdateOptions{Options: opts, Name: name, Ref: ref})
}

// TestUpdateHarnessAtARef is #1731 AC 9 and 11: kuke harness update NAME
// --ref REF renders the harness at REF and records the new commit; it names
// the Configs that use it and lists the ones the new Blueprint no longer
// fits, changing none of them. A dry run writes nothing.
func TestUpdateHarnessAtARef(t *testing.T) {
	t.Parallel()
	g := setupGitTeams(t)
	g.add()
	installed := g.f.blueprints["default/codex"]
	configs := slices.Clone(g.f.configs)

	// The same commit: the team's Config fits.
	at := installed.Metadata.Origin.Commit
	out, err := g.updateHarness("codex", at, false)
	if err != nil {
		t.Fatal(err)
	}
	if out.After.Commit != at || !slices.Equal(out.Users, []string{"acme-majordomo-codex"}) || len(out.Misfits) != 0 {
		t.Fatalf("update at the installed commit = %+v", out)
	}

	// A commit that changes the harness, and adds a required parameter.
	raw, err := os.ReadFile(filepath.Join("../../..", codexHarness))
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(strings.Replace(string(raw), codexLine, "MOVED", 1),
		"  statePath: $HOME/.codex\n",
		"  statePath: $HOME/.codex\n  parameters:\n    - name: NEW_REQUIRED\n      required: true\n", 1)
	moved := g.write(g.kukeon, map[string]string{codexHarness: edited})

	writes := len(g.f.writes)
	out, err = g.updateHarness("codex", moved, true)
	if err != nil || out.Written || len(g.f.writes) != writes ||
		!reflect.DeepEqual(g.f.blueprints["default/codex"], installed) {
		t.Fatalf("a dry run wrote: %v %+v %v", err, out, g.f.writes[writes:])
	}
	out, err = g.updateHarness("codex", moved, false)
	if err != nil {
		t.Fatal(err)
	}
	stored := g.f.blueprints["default/codex"]
	if !out.Written || out.Before.Commit != at || out.After.Commit != moved ||
		stored.Metadata.Origin.Commit != moved || stored.Metadata.Origin.Path != "team/harnesses/codex" {
		t.Fatalf("update = %+v, stored origin = %+v", out, stored.Metadata.Origin)
	}
	if len(out.Misfits) != 1 || out.Misfits[0].Config != "acme-majordomo-codex" ||
		!strings.Contains(out.Misfits[0].Reason, `required parameter "NEW_REQUIRED" is not set`) {
		t.Fatalf("misfits = %+v", out.Misfits)
	}
	if !reflect.DeepEqual(g.f.configs, configs) {
		t.Fatal("the update changed a Config")
	}
	// Other harnesses are left as they are.
	if g.f.blueprints["default/claude"].Metadata.Origin.Commit != at {
		t.Fatal("the update moved another harness")
	}

	// A branch and an annotated tag render at the commit they name, also
	// when spelled as full refs.
	branched := g.moveHarness("BRANCHED")
	fixtureGit(t, g.kukeon, "branch", "harness-next", branched)
	tagged := g.moveHarness("TAGGED")
	fixtureGit(t, g.kukeon, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.test",
		"tag", "-a", "-m", "fixture", "harness-v1", tagged)
	for _, tc := range []struct{ ref, want string }{
		{"harness-next", branched},
		{"harness-v1", tagged},
		{"refs/heads/harness-next", branched},
		{"refs/tags/harness-v1", tagged},
	} {
		out, err = g.updateHarness("codex", tc.ref, false)
		if err != nil {
			t.Fatalf("--ref %s: %v", tc.ref, err)
		}
		if out.After.Commit != tc.want || g.f.blueprints["default/codex"].Metadata.Origin.Commit != tc.want {
			t.Fatalf("--ref %s: update = %+v, want commit %s", tc.ref, out, tc.want)
		}
	}
}

// TestUpdateHarnessRefusals: a harness that is not installed, a ref git would
// read as an option, and a ref the Source does not have write nothing.
func TestUpdateHarnessRefusals(t *testing.T) {
	t.Parallel()
	g := setupGitTeams(t)
	for _, tc := range []struct{ name, ref, want string }{
		{"ghost", "", `harness "ghost" is not installed (installed: claude, codex, opencode, script, shell)`},
		{"codex", "--upload-pack=x", "name a branch, tag or commit"},
		{"codex", "no-such-branch", "nothing was written"},
	} {
		writes := len(g.f.writes)
		_, err := g.updateHarness(tc.name, tc.ref, false)
		if err == nil || !strings.Contains(err.Error(), tc.want) || len(g.f.writes) != writes {
			t.Errorf("%s --ref %q: err = %v, writes = %v", tc.name, tc.ref, err, g.f.writes[writes:])
		}
		if tc.name == "ghost" && !errors.Is(err, errdefs.ErrHarnessNotInstalled) {
			t.Errorf("err = %v, want ErrHarnessNotInstalled", err)
		}
	}
}
