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
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/util/buildinfo"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/config"
)

// renderedBy marks every installed harness Blueprint as rendered by another
// kuke version, as an upgrade of kuke leaves them, and returns them.
func (g *gitTeams) renderedBy(version string) map[string]api.CellBlueprintDoc {
	g.t.Helper()
	out := map[string]api.CellBlueprintDoc{}
	for key, bp := range g.f.blueprints {
		if bp.Metadata.Origin == nil {
			continue
		}
		origin := *bp.Metadata.Origin
		origin.KukeVersion = version
		bp.Metadata.Origin = &origin
		g.f.blueprints[key] = bp
		out[key] = bp
	}
	return out
}

func (g *gitTeams) upgrade() (Outcome, error) {
	g.t.Helper()
	pin := config.Source{Name: config.KukeonSourceName, URL: gitKukeonURL, Branch: "main"}
	return Init(g.ctx, InitOptions{Options: g.opts, Upgrade: true, Pin: &pin})
}

// TestStaleHarnessStopsATeamApply is #1731 AC 13: a team apply that selects a
// harness Blueprint another kuke version rendered stops before writing and
// names kuke harness update NAME.
func TestStaleHarnessStopsATeamApply(t *testing.T) {
	t.Parallel()
	g := setupGitTeams(t)
	g.add()
	g.renderedBy("v0.0.1-old")
	writes := len(g.f.writes)
	_, err := ApplyStored(g.ctx, g.opts, "acme", "")
	if !errors.Is(err, errdefs.ErrHarnessStale) || !strings.Contains(err.Error(), "run kuke harness update codex") ||
		!strings.Contains(err.Error(), "rendered by kuke v0.0.1-old") || len(g.f.writes) != writes {
		t.Fatalf("err = %v, writes = %v", err, g.f.writes[writes:])
	}
	// kuke harness update moves it, and the team applies.
	if _, err = g.updateHarness("codex", "", false); err != nil {
		t.Fatal(err)
	}
	if _, err = ApplyStored(g.ctx, g.opts, "acme", ""); err != nil {
		t.Fatal(err)
	}
}

// TestUpgradeRendersEveryHarnessAgain is #1731 AC 10: after a kuke version
// change, kuke team init --upgrade renders every harness Blueprint again
// before it recomposes the kuke team, and each records this kuke's version.
// A second upgrade has nothing to render.
func TestUpgradeRendersEveryHarnessAgain(t *testing.T) {
	t.Parallel()
	g := setupGitTeams(t)
	if _, err := Init(g.ctx, InitOptions{Options: g.opts}); err != nil {
		t.Fatal(err)
	}
	g.renderedBy("v0.0.1-old")
	g.f.writes = nil
	out, err := g.upgrade()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"claude", "codex", "opencode", "script", "shell"} {
		origin := g.f.blueprints["default/"+name].Metadata.Origin
		if origin == nil || origin.KukeVersion != buildinfo.Version() || origin.Commit != g.head(g.kukeon) {
			t.Fatalf("%s origin = %+v", name, origin)
		}
	}
	if len(g.f.writes) == 0 || g.f.writes[0] != "apply-harnesses" {
		t.Fatalf("writes = %v, want the harnesses first", g.f.writes)
	}
	notes := out.Notes
	if out.Result != nil {
		notes = out.Result.Notes
	}
	if !hasNote(notes, "harnesses rendered again: claude, codex, opencode, script, shell") {
		t.Fatalf("notes = %v", notes)
	}
	g.f.writes = nil
	if _, err = g.upgrade(); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(g.f.writes, "apply-harnesses") {
		t.Fatalf("an upgrade with nothing to render wrote %v", g.f.writes)
	}
}

// TestUpgradeWithTheSourceUnreachable is #1731 AC 12 and 13: with Source
// kukeon unreachable, --upgrade fails naming each harness and kuke harness
// update NAME, and leaves the Blueprints as they are; a team apply then stops
// on the stale harness.
func TestUpgradeWithTheSourceUnreachable(t *testing.T) {
	t.Parallel()
	g := setupGitTeams(t)
	if _, err := Init(g.ctx, InitOptions{Options: g.opts}); err != nil {
		t.Fatal(err)
	}
	g.add()
	stale := g.renderedBy("v0.0.1-old")
	moved := g.kukeon + "-moved"
	if err := os.Rename(g.kukeon, moved); err != nil {
		t.Fatal(err)
	}
	_, err := g.upgrade()
	if err == nil {
		t.Fatal("upgrade succeeded with the source unreachable")
	}
	for _, name := range []string{"claude", "codex", "opencode", "script", "shell"} {
		if !strings.Contains(err.Error(), "harness "+name+" was not rendered again") ||
			!strings.Contains(err.Error(), "run kuke harness update "+name) {
			t.Errorf("err %q does not name harness %s", err, name)
		}
	}
	for key, bp := range stale {
		if !reflect.DeepEqual(g.f.blueprints[key], bp) {
			t.Fatalf("blueprint %s changed", key)
		}
	}
	if err = os.Rename(moved, g.kukeon); err != nil {
		t.Fatal(err)
	}
	writes := len(g.f.writes)
	if _, err = ApplyStored(g.ctx, g.opts, "acme", ""); !errors.Is(err, errdefs.ErrHarnessStale) ||
		len(g.f.writes) != writes {
		t.Fatalf("err = %v, writes = %v", err, g.f.writes[writes:])
	}
}

// TestInitNamesTheInstalledHarnesses: kuke team init says which harness
// Blueprints it installed, from which commit, and how to render one again.
func TestInitNamesTheInstalledHarnesses(t *testing.T) {
	t.Parallel()
	g := setupGitTeams(t)
	out, err := Init(g.ctx, InitOptions{Options: g.opts})
	if err != nil {
		t.Fatal(err)
	}
	want := "installed harnesses claude, codex, opencode, script, shell from Source kukeon at " +
		g.head(g.kukeon)[:12] + "; kuke harness update NAME renders one again"
	if out.Result == nil || !slices.Contains(out.Result.Notes, want) {
		t.Fatalf("notes = %v", out.Result)
	}
}

// TestUpgradeRefreshFetchesKukeonOverHTTPS is #1999 AC4 for --upgrade: the
// harness refresh fetches Source kukeon as the upgrade leaves it, over HTTPS,
// even when the stored Source had no transport and the pin has none.
func TestUpgradeRefreshFetchesKukeonOverHTTPS(t *testing.T) {
	a := kukeonAt(commitA, "")
	opts, f := setupUpgrade(t, true, &a)
	opts.Sources = nil
	refuseFetches(f)
	// Every fetch is refused, so the upgrade fails; what it asked for is
	// the point.
	_, _ = Init(t.Context(), opts)
	if len(f.staged) == 0 {
		t.Fatal("the upgrade fetched nothing")
	}
	first := f.staged[0]
	if first.Address != kukeonHTTPS || first.Transport != config.SourceTransportHTTPS {
		t.Fatalf("harness refresh fetch = %+v, want %s over https", first, kukeonHTTPS)
	}
	for _, req := range f.staged {
		if strings.Contains(req.Address, "eminwux/kukeon") && req.Address != kukeonHTTPS {
			t.Fatalf("fetch of %s, want only %s", req.Address, kukeonHTTPS)
		}
	}
}
