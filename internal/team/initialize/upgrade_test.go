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

package initialize

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/pkg/team/config"
)

var (
	commitA = strings.Repeat("a", 40)
	commitB = strings.Repeat("b", 40)
)

// kukeonAt is the kukeon Source a kuke from before #1999 stored: no
// transport.
func kukeonAt(commit, tag string) config.Source {
	return config.Source{Name: config.KukeonSourceName, URL: config.KukeonSourceURL, Commit: commit, Tag: tag}
}

// kukeonHTTPSAt is the kukeon Source as kuke team init stores it since
// #1999: read over HTTPS.
func kukeonHTTPSAt(commit, tag string) config.Source {
	source := kukeonAt(commit, tag)
	source.Transport = config.SourceTransportHTTPS
	return source
}

// setupUpgrade stores the state --upgrade starts from, in the shape kukeond
// stores since #1643: the kuke team (when withTeam) refers to the kukeon
// Source, stored at sourcePin (nil: not stored), and the TeamDefaults lists
// no sources. A sourcePin with a transport is a realm a kuke since #1999
// initialized, which also stores kukeon-dev. It returns --upgrade options
// pinned to commit B.
func setupUpgrade(t *testing.T, withTeam bool, sourcePin *config.Source) (InitOptions, *fakeClient) {
	t.Helper()
	opts, f := setupInit(t)
	if sourcePin != nil {
		f.storeSource(config.KukeonSourceName, specOf(*sourcePin))
		if sourcePin.Transport != "" {
			f.storeSource(config.KukeonDevSourceName, config.KukeonDevSourceSpec())
		}
	}
	storeRawDefaults(t, f, InitialDefaults(config.DefaultRealm))
	if withTeam {
		storeRawTeam(t, f, config.Majordomo())
		// An install of this release stores the default team beside it
		// (issue #1692).
		storeTeam(t, f, config.DefaultTeam())
	}
	return upgradeTo(opts), f
}

func upgradeTo(opts InitOptions) InitOptions {
	pin := kukeonAt(commitB, "")
	opts.Upgrade = true
	opts.Pin = &pin
	return opts
}

func hasNote(notes []string, sub string) bool {
	return slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, sub) })
}

// TestUpgradeRepinsTheKukeonSource: --upgrade moves the stored kukeon Source
// to the build's revision and recomposes the kuke team in the same apply;
// the kuke team reads the Source, so the Team document keeps its shape.
func TestUpgradeRepinsTheKukeonSource(t *testing.T) {
	a := kukeonAt(commitA, "")
	opts, f := setupUpgrade(t, true, &a)
	// The opencode harness consumes the binding, so composition keeps it.
	editTeam(t, f, "kuke", func(team *config.Team) {
		team.Spec.Harnesses = append(team.Spec.Harnesses,
			config.Harness{Name: "opencode"})
		team.Spec.Secrets = []config.SecretBinding{binding(nil)}
	})
	before := storedTeam(t, f, "kuke")
	defaults := slices.Clone(f.defaults)

	out, err := Init(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.writes, []string{"apply-team kuke", "apply-team default"}) {
		t.Fatalf("writes = %v, want the kuke team, then the default team", f.writes)
	}
	kinds, _ := appliedDocs(t, f.byTeam["kuke"])
	if kinds[0] != "Source" || kinds[len(kinds)-1] != "Team" || slices.Contains(kinds, "TeamDefaults") {
		t.Fatalf("apply stream kinds = %v", kinds)
	}
	if got := storedSource(t, f, config.KukeonSourceName); got.Commit != commitB || got.Tag != "" || got.Branch != "" {
		t.Fatalf("kukeon Source = %+v", got)
	}
	after := storedTeam(t, f, "kuke")
	if after.Spec.Sources[0] != before.Spec.Sources[0] {
		t.Fatalf("team kukeon entry = %+v, want it unchanged", after.Spec.Sources[0])
	}
	if !slices.Equal(after.Spec.Secrets, before.Spec.Secrets) || len(after.Spec.Secrets) != 1 {
		t.Fatalf("spec.secrets = %+v, want %+v", after.Spec.Secrets, before.Spec.Secrets)
	}
	if !slices.EqualFunc(after.Spec.Roles, before.Spec.Roles, func(x, y config.Role) bool {
		return x.Name == y.Name && x.Path == y.Path && x.InitialPath == y.InitialPath
	}) || !slices.Equal(after.Spec.Harnesses, before.Spec.Harnesses) {
		t.Fatalf("roles or harnesses changed: %+v", after.Spec)
	}
	if !bytes.Equal(defaults, f.defaults) {
		t.Fatal("the TeamDefaults changed")
	}
	if !hasNote(out.Result.Notes, "Source kukeon: commit "+commitA+" -> commit "+commitB) {
		t.Fatalf("notes = %v", out.Result.Notes)
	}
	if out.Plan.Command != "kuke team init --upgrade" || out.Plan.Origin.Kind != OriginStored {
		t.Fatalf("plan = %+v", out.Plan)
	}
}

// TestUpgradeKeepsConnectorPicks: a pick the Identities page's Assignments
// tab stored for the system teams (issue #1790) — a team's connectors and a
// role's — is in their stored declarations after kuke team init --upgrade:
// the upgrade recomposes the stored teams, it does not reset them.
func TestUpgradeKeepsConnectorPicks(t *testing.T) {
	a := kukeonAt(commitA, "")
	opts, f := setupUpgrade(t, true, &a)
	shared := config.ConnectorChoice{Method: "manual", Identity: "work-max@default"}
	own := config.ConnectorChoice{Method: "manual"}
	for _, name := range []string{"kuke", "default"} {
		editTeam(t, f, name, func(team *config.Team) {
			team.Spec.Connectors = map[string]config.ConnectorChoice{"claude": shared}
			if len(team.Spec.Roles) > 0 {
				team.Spec.Roles[0].Connectors = map[string]config.ConnectorChoice{"codex": own}
			}
		})
	}
	if _, err := Init(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"kuke", "default"} {
		after := storedTeam(t, f, name)
		if after.Spec.Connectors["claude"] != shared {
			t.Errorf("team %s connectors = %+v, want claude %+v", name, after.Spec.Connectors, shared)
		}
		if len(after.Spec.Roles) > 0 && after.Spec.Roles[0].Connectors["codex"] != own {
			t.Errorf("team %s role %s connectors = %+v, want codex %+v",
				name, after.Spec.Roles[0].Name, after.Spec.Roles[0].Connectors, own)
		}
	}
}

// TestUpgradeRejectsStoredSourcesList pins that --upgrade refuses a stored
// TeamDefaults listing spec.defaults.sources instead of converting it, and
// writes nothing.
func TestUpgradeRejectsStoredSourcesList(t *testing.T) {
	opts, f := setupInit(t)
	a := kukeonAt(commitA, "")
	defaults := InitialDefaults(config.DefaultRealm)
	defaults.Spec.Defaults.Sources = []config.Source{a}
	storeRawDefaults(t, f, defaults)
	_, err := Init(t.Context(), upgradeTo(opts))
	if err == nil || !strings.Contains(err.Error(), "spec.defaults.sources") {
		t.Fatalf("err = %v, want the spec.defaults.sources rejection", err)
	}
	if len(f.writes) != 0 {
		t.Fatalf("writes = %v, want none", f.writes)
	}
}

func TestUpgradeTagPinBecomesCommit(t *testing.T) {
	tag := kukeonAt("", "v0.10.0")
	opts, f := setupUpgrade(t, true, &tag)
	out, err := Init(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := storedSource(t, f, config.KukeonSourceName); got.Tag != "" || got.Commit != commitB {
		t.Fatalf("kukeon Source = %+v", got)
	}
	if !hasNote(out.Result.Notes, "Source kukeon: tag v0.10.0 -> commit "+commitB) {
		t.Fatalf("notes = %v", out.Result.Notes)
	}
}

func TestUpgradeAlreadyAtPinChangesNothing(t *testing.T) {
	b := kukeonHTTPSAt(commitB, "")
	opts, f := setupUpgrade(t, true, &b)
	out, err := Init(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.writes) != 0 || out.Plan != nil || out.Result != nil {
		t.Fatalf("writes=%v plan=%v result=%v", f.writes, out.Plan, out.Result)
	}
	if want := []string{"Source kukeon already at commit " + commitB}; !slices.Equal(out.Notes, want) {
		t.Fatalf("notes = %v, want %v", out.Notes, want)
	}
}

func TestUpgradeNeverCreatesTheKukeTeam(t *testing.T) {
	t.Run("source behind", func(t *testing.T) {
		a := kukeonAt(commitA, "")
		opts, f := setupUpgrade(t, false, &a)
		out, err := Init(t.Context(), opts)
		if err != nil {
			t.Fatal(err)
		}
		if _, stored := f.teams["kuke"]; stored || f.applies != 0 {
			t.Fatalf("a Team was applied: writes=%v", f.writes)
		}
		if !slices.Equal(f.writes, []string{"apply"}) {
			t.Fatalf("writes = %v, want the Source write", f.writes)
		}
		if got := storedSource(t, f, config.KukeonSourceName); got.Commit != commitB {
			t.Fatalf("kukeon Source = %+v", got)
		}
		if !hasNote(out.Notes, "team kuke is not stored; run kuke team init to create it") {
			t.Fatalf("notes = %v", out.Notes)
		}
	})
	t.Run("nothing stored", func(t *testing.T) {
		opts, f := setupInit(t)
		out, err := Init(t.Context(), upgradeTo(opts))
		if err != nil {
			t.Fatal(err)
		}
		if len(f.writes) != 0 || f.defaults != nil || f.sources != nil {
			t.Fatalf("writes = %v", f.writes)
		}
		if want := []string{
			"Source kukeon already at commit " + commitB, "team kuke is not stored; run kuke team init to create it",
		}; !slices.Equal(out.Notes, want) {
			t.Fatalf("notes = %v", out.Notes)
		}
	})
}

func TestUpgradeLeavesAForeignKukeonSource(t *testing.T) {
	foreign := config.Source{Name: config.KukeonSourceName, URL: "github.com/someone/kukeon-fork", Commit: commitA}
	opts, f := setupUpgrade(t, true, &foreign)
	f.storeSource(config.KukeonDevSourceName, config.KukeonDevSourceSpec())
	original := slices.Clone(f.sources[config.KukeonSourceName])
	out, err := Init(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original, f.sources[config.KukeonSourceName]) {
		t.Fatal("the foreign kukeon Source was changed")
	}
	if len(f.writes) != 0 || !hasNote(out.Notes, "github.com/someone/kukeon-fork") {
		t.Fatalf("writes = %v notes = %v", f.writes, out.Notes)
	}
}

func TestUpgradeNamesInheritingTeamsWithoutRecomposingThem(t *testing.T) {
	a := kukeonAt(commitA, "")
	opts, f := setupUpgrade(t, true, &a)
	project := inheritingTeam("project")
	storeTeam(t, f, project)
	out, err := Init(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.writes, []string{"apply-team kuke", "apply-team default"}) {
		t.Fatalf("writes = %v, the inheriting team must not be applied", f.writes)
	}
	if bytes.Contains(f.raw, []byte("project-")) {
		t.Fatal("the inheriting team's configs were rendered")
	}
	if !hasNote(out.Result.Notes, "run kuke team apply project") {
		t.Fatalf("notes = %v", out.Result.Notes)
	}
	if hasNote(out.Result.Notes, "kuke team apply kuke") {
		t.Fatalf("kuke is recomposed by --upgrade itself: %v", out.Result.Notes)
	}
}

func TestUpgradeExcludesForceAndReapply(t *testing.T) {
	for _, mode := range []string{"force", "reapply"} {
		a := kukeonAt(commitA, "")
		opts, f := setupUpgrade(t, true, &a)
		opts.Force, opts.Reapply = mode == "force", mode == "reapply"
		if _, err := Init(t.Context(), opts); err == nil || !strings.Contains(err.Error(), "--upgrade") {
			t.Fatalf("%s: err = %v", mode, err)
		}
		if len(f.writes) != 0 {
			t.Fatalf("%s: writes = %v", mode, f.writes)
		}
	}
}

// TestUpgradeMovesKukeonToHTTPS is #1999 AC6: a kukeon Source with no
// transport and no git identity is set to https in the re-pin's write, a
// missing kukeon-dev is stored, and a second run applies nothing.
func TestUpgradeMovesKukeonToHTTPS(t *testing.T) {
	a := kukeonAt(commitA, "")
	opts, f := setupUpgrade(t, true, &a)
	out, err := Init(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	got := storedSource(t, f, config.KukeonSourceName)
	if got.Commit != commitB || got.Transport != config.SourceTransportHTTPS {
		t.Fatalf("kukeon Source = %+v, want commit B over https", got)
	}
	_, names := appliedDocs(t, f.byTeam["kuke"])
	if !slices.Equal(names["Source"], []string{config.KukeonSourceName, config.KukeonDevSourceName}) {
		t.Fatalf("the kuke team's apply stores Sources %v, want kukeon and kukeon-dev", names["Source"])
	}
	if dev := storedSource(t, f, config.KukeonDevSourceName); dev != config.KukeonDevSourceSpec() {
		t.Fatalf("kukeon-dev Source = %+v", dev)
	}
	for _, note := range []string{
		"Source kukeon: commit " + commitA + " -> commit " + commitB,
		"Source kukeon: transport https", "Source kukeon-dev: stored",
	} {
		if !hasNote(out.Result.Notes, note) {
			t.Fatalf("notes = %v, want %q", out.Result.Notes, note)
		}
	}

	f.writes = nil
	out, err = Init(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.writes) != 0 || out.Plan != nil {
		t.Fatalf("a second upgrade wrote %v", f.writes)
	}
	if want := []string{"Source kukeon already at commit " + commitB}; !slices.Equal(out.Notes, want) {
		t.Fatalf("notes = %v, want %v", out.Notes, want)
	}
}

// TestUpgradeSetsTransportAtThePin: a kukeon Source already at the pin but
// with no transport still gets https, so the early "already at" return
// cannot skip it (#1999 D4).
func TestUpgradeSetsTransportAtThePin(t *testing.T) {
	b := kukeonAt(commitB, "")
	opts, f := setupUpgrade(t, true, &b)
	out, err := Init(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := storedSource(t, f, config.KukeonSourceName); got.Commit != commitB ||
		got.Transport != config.SourceTransportHTTPS {
		t.Fatalf("kukeon Source = %+v", got)
	}
	if out.Result == nil || !hasNote(out.Result.Notes, "Source kukeon: transport https") ||
		hasNote(out.Result.Notes, "already at") {
		t.Fatalf("outcome = %+v", out)
	}
}

// TestUpgradeKeepsAnOperatorsKukeonTransport is #1999 AC6: a kukeon Source
// with a transport or a git identity of its own keeps it, with a note.
func TestUpgradeKeepsAnOperatorsKukeonTransport(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*config.Source)
		note string
	}{
		{"ssh", func(s *config.Source) { s.Transport = config.SourceTransportSSH }, "Source kukeon keeps transport ssh"},
		{"git identity", func(s *config.Source) {
			s.Git = &config.SourceGit{IdentityRef: &config.SecretRef{Name: "git-ssh", Realm: "default"}}
		}, "Source kukeon has its own git identity; its transport is left as it is"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := kukeonAt(commitB, "")
			tc.edit(&b)
			opts, f := setupUpgrade(t, true, &b)
			f.storeSource(config.KukeonDevSourceName, config.KukeonDevSourceSpec())
			before := slices.Clone(f.sources[config.KukeonSourceName])
			out, err := Init(t.Context(), opts)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, f.sources[config.KukeonSourceName]) || len(f.writes) != 0 {
				t.Fatalf(
					"kukeon Source changed or written: writes=%v\n%s",
					f.writes,
					f.sources[config.KukeonSourceName],
				)
			}
			if !hasNote(out.Notes, tc.note) || !hasNote(out.Notes, "Source kukeon already at commit "+commitB) {
				t.Fatalf("notes = %v, want %q", out.Notes, tc.note)
			}
		})
	}
}

// TestUpgradeKeepsAStoredKukeonDev is #1999 AC5 for --upgrade.
func TestUpgradeKeepsAStoredKukeonDev(t *testing.T) {
	a := kukeonAt(commitA, "")
	opts, f := setupUpgrade(t, true, &a)
	f.storeSource(config.KukeonDevSourceName, config.SourceSpec{URL: "git@github.com:me/kukeon", Tag: "v1.0.0"})
	before := slices.Clone(f.sources[config.KukeonDevSourceName])
	out, err := Init(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, f.sources[config.KukeonDevSourceName]) {
		t.Fatalf("kukeon-dev changed:\n%s", f.sources[config.KukeonDevSourceName])
	}
	if _, names := appliedDocs(t, f.byTeam["kuke"]); slices.Contains(names["Source"], config.KukeonDevSourceName) {
		t.Fatalf("the kuke team's apply re-sent kukeon-dev: %v", names["Source"])
	}
	if hasNote(out.Result.Notes, "Source kukeon-dev") {
		t.Fatalf("notes = %v", out.Result.Notes)
	}
}

// TestUpgradeNotesDeveloperTeams is #1999 AC7: a stored team other than kuke
// and default whose project is Source kukeon is told to move to kukeon-dev
// on every --upgrade, and is not changed; a team already on kukeon-dev is
// not named.
func TestUpgradeNotesDeveloperTeams(t *testing.T) {
	a := kukeonAt(commitA, "")
	opts, f := setupUpgrade(t, true, &a)
	developer := inheritingTeam("kukeon")
	developer.Spec.ProjectSource = &config.Source{Name: config.ProjectSourceName}
	storeRawTeam(t, f, developer)
	moved := inheritingTeam("kukeon2")
	moved.Spec.ProjectSource = &config.Source{Name: config.ProjectSourceName, Stored: config.KukeonDevSourceName}
	storeRawTeam(t, f, moved)
	before := map[string][]byte{"kukeon": f.teams["kukeon"], "kukeon2": f.teams["kukeon2"]}

	const note = "team kukeon clones its project from Source kukeon, which is read over HTTPS; " +
		"to push over SSH set spec.projectSource.source: kukeon-dev and apply the team again"
	out, err := Init(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !hasNote(out.Result.Notes, note) || hasNote(out.Result.Notes, "team kukeon2 clones") ||
		hasNote(out.Result.Notes, "team kuke clones") || hasNote(out.Result.Notes, "team default clones") {
		t.Fatalf("notes = %v", out.Result.Notes)
	}
	// The note stays until the team moves, also when nothing is applied.
	out, err = Init(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !hasNote(out.Notes, note) {
		t.Fatalf("second upgrade notes = %v", out.Notes)
	}
	for name, raw := range before {
		if !bytes.Equal(raw, f.teams[name]) {
			t.Fatalf("team %s changed:\n%s", name, f.teams[name])
		}
	}
}

// TestUpgradeNotesNoDeveloperTeamOverSSH: a kukeon Source the operator keeps
// on ssh still serves a developer team, so it gets no note.
func TestUpgradeNotesNoDeveloperTeamOverSSH(t *testing.T) {
	b := kukeonAt(commitB, "")
	b.Transport = config.SourceTransportSSH
	opts, f := setupUpgrade(t, true, &b)
	developer := inheritingTeam("kukeon")
	developer.Spec.ProjectSource = &config.Source{Name: config.ProjectSourceName}
	storeRawTeam(t, f, developer)
	out, err := Init(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if hasNote(out.Notes, "clones its project") {
		t.Fatalf("notes = %v", out.Notes)
	}
}
