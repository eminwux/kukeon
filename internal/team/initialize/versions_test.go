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
	"bytes"
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/team/gitremote"
	"github.com/eminwux/kukeon/internal/team/teamtest"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/config"
)

const (
	gitKukeonURL  = "https://example.test/owner/kukeon"
	gitProjectURL = "https://example.test/owner/acme"
	codexHarness  = "team/harnesses/codex/harness.yaml"
	// codexLine is a line of the codex harness that its blueprint carries.
	codexLine = "Attachable session; the login persists in the state volume."
)

// gitTeams are two real repositories behind https addresses: the definitions
// team sources read (kukeon) and a project (acme). Nothing is injected, so
// every commit is really fetched.
type gitTeams struct {
	t *testing.T
	// ctx runs git with env: the code under test reads it through
	// gitremote.WithEnv, so the test needs no t.Setenv and runs in parallel.
	ctx             context.Context
	env             []string
	f               *fakeClient
	opts            Options
	kukeon, project string
	// harnesses are the installed harness Blueprints.
	harnesses []RenderedHarness
}

// render renders the shipped harnesses at commit of the kukeon repository.
func (g *gitTeams) render(commit string) []RenderedHarness {
	g.t.Helper()
	dir := g.t.TempDir()
	fixtureGit(g.t, g.kukeon, "worktree", "add", "--detach", dir, commit)
	rendered, err := RenderHarnesses(os.DirFS(dir), config.KukeonSourceName, commit, nil)
	if err != nil {
		g.t.Fatal(err)
	}
	return rendered
}

func setupGitTeams(t *testing.T) *gitTeams {
	t.Helper()
	g := &gitTeams{t: t, f: newFake(), kukeon: t.TempDir(), project: t.TempDir()}
	g.f.prune = true
	global := filepath.Join(t.TempDir(), "gitconfig")
	writeFixture(t, global, "[url \""+g.kukeon+"\"]\n\tinsteadOf = "+gitKukeonURL+"\n"+
		"[url \""+g.project+"\"]\n\tinsteadOf = "+gitProjectURL+"\n"+fixtureQuietGitConfig)
	g.env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+global)
	g.ctx = gitremote.WithEnv(t.Context(), g.env)
	tree, err := teamtest.PlainSource("../../..")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for name, file := range tree {
		files[name] = string(file.Data)
	}
	for _, dir := range []string{g.kukeon, g.project} {
		fixtureGit(t, dir, "init", "--initial-branch=main")
	}
	installedAt := g.write(g.kukeon, files)
	g.write(g.project, map[string]string{"README": "acme"})
	// The installed harnesses were rendered from the kukeon repository's
	// first commit, as kuke team init leaves them (issue #1731).
	g.harnesses = g.render(installedAt)
	for _, h := range g.harnesses {
		g.f.blueprints[blueprintKey(h.Blueprint.Metadata)] = *h.Blueprint
	}
	storeDefaults(t, g.f, addDefaults())
	g.f.storeSource(config.KukeonSourceName, config.SourceSpec{URL: gitKukeonURL, Branch: "main"})
	g.opts = Options{Client: g.f}
	return g
}

// write commits files to the repository in dir and returns the new commit.
func (g *gitTeams) write(dir string, files map[string]string) string {
	g.t.Helper()
	for _, name := range slices.Sorted(maps.Keys(files)) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			g.t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(files[name]), 0o600); err != nil {
			g.t.Fatal(err)
		}
	}
	fixtureGit(g.t, dir, "add", "--all")
	fixtureGit(g.t, dir, "-c", "commit.gpgsign=false", "-c", "user.name=Fixture",
		"-c", "user.email=fixture@example.test", "commit", "--allow-empty", "-m", "fixture")
	return fixtureGit(g.t, dir, "rev-parse", "HEAD")
}

// moveHarness commits a codex harness whose blueprint says marker.
func (g *gitTeams) moveHarness(marker string) string {
	g.t.Helper()
	raw, err := os.ReadFile(filepath.Join("../../..", codexHarness))
	if err != nil {
		g.t.Fatal(err)
	}
	edited := strings.Replace(string(raw), codexLine, marker, 1)
	if edited == string(raw) {
		g.t.Fatal("the codex harness no longer has the line the tests change")
	}
	return g.write(g.kukeon, map[string]string{codexHarness: edited})
}

// moveRole commits a majordomo role whose Config carries marker, a change a
// team's update writes (a harness change is not, issue #1731).
func (g *gitTeams) moveRole(marker string) string {
	g.t.Helper()
	raw, err := os.ReadFile(filepath.Join("../../..", teamtest.MajordomoRole))
	if err != nil {
		g.t.Fatal(err)
	}
	edited := strings.Replace(string(raw), "  needs:\n",
		"  needs:\n    params: [{name: MOVED_MARKER, default: "+marker+"}]\n", 1)
	if edited == string(raw) {
		g.t.Fatal("the majordomo role no longer has the needs the tests extend")
	}
	return g.write(g.kukeon, map[string]string{teamtest.MajordomoRole: edited})
}

func (g *gitTeams) add() Outcome {
	g.t.Helper()
	out, err := Add(g.ctx, AddOptions{Options: g.opts, Name: "acme", Source: gitProjectURL, Branch: "main"})
	if err != nil {
		g.t.Fatal(err)
	}
	return out
}

func (g *gitTeams) status(team string) *api.TeamStatus {
	g.t.Helper()
	stored, err := readStored(g.ctx, g.f, team)
	if err != nil {
		g.t.Fatal(err)
	}
	if stored == nil {
		g.t.Fatalf("team %s is not stored", team)
	}
	return stored.status
}

// commit is the commit recorded for a source of team acme.
func (g *gitTeams) commit(source string) string {
	g.t.Helper()
	for _, s := range g.status("acme").Sources {
		if s.Name == source {
			return s.Commit
		}
	}
	return ""
}

func (g *gitTeams) head(dir string) string { return fixtureGit(g.t, dir, "rev-parse", "HEAD") }

// TestRecordedVersions is #1849: create records the commit of every source,
// and every way to recompose the stored team reads those after the branches
// moved, while the Configs' repos still name the branch.
func TestRecordedVersions(t *testing.T) {
	t.Parallel()
	g := setupGitTeams(t)
	kukeon, project := g.head(g.kukeon), g.head(g.project)
	g.add()
	want := []api.TeamSourceStatus{
		{Name: "kukeon", URL: gitKukeonURL, Ref: "branch main", Commit: kukeon},
		{Name: "project", URL: gitProjectURL, Ref: "branch main", Commit: project},
	}
	status := g.status("acme")
	if !sameVersions(status.Sources, want) {
		t.Fatalf("recorded = %+v, want %+v", status.Sources, want)
	}
	if status.RepositoryFile == nil || status.RepositoryFile.Used {
		t.Fatalf("repository file = %+v, want recorded as not used", status.RepositoryFile)
	}
	g.moveRole("MOVED")
	g.write(g.project, map[string]string{"README": "moved"})

	stored := slices.Clone(g.f.teams["acme"])
	for name, recompose := range map[string]func() (Outcome, error){
		"reapply": func() (Outcome, error) { return ApplyStored(g.ctx, g.opts, "acme", "") },
		"edit":    func() (Outcome, error) { return ApplyFile(g.ctx, g.opts, stored, "acme.yaml") },
		"connector": func() (Outcome, error) {
			return SetRoleConnector(g.ctx, g.opts, ConnectorChange{
				Team: "acme", Connector: "github", Roles: []string{"majordomo"}, Enable: true,
			})
		},
	} {
		if name == "connector" {
			editTeam(t, g.f, "acme", func(team *config.Team) {
				team.Spec.Roles = config.Majordomo().Spec.Roles
			})
		}
		out, err := recompose()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if bytes.Contains(g.f.raw, []byte("MOVED")) || !sameVersions(g.status("acme").Sources, want) {
			t.Errorf("%s moved the team: %+v", name, g.status("acme").Sources)
		}
		if hasNote(out.Result.Notes, "resolved now") {
			t.Errorf("%s reports a moved source: %v", name, out.Result.Notes)
		}
		// Only the definitions are fixed: new cells clone the branch.
		if composed := composedStream(t, g.f.raw); strings.Contains(composed, kukeon) ||
			strings.Contains(composed, project) || !strings.Contains(composed, "branch: main") {
			t.Errorf("%s: a recorded commit reached the Configs", name)
		}
		if bytes.Contains(g.f.teams["acme"], []byte(kukeon)) {
			t.Errorf("%s: a recorded commit reached the Team's sources", name)
		}
	}
}

// TestTaskChangeReadsRecordedVersions: switching a task plans twice, both
// times at the recorded commits.
func TestTaskChangeReadsRecordedVersions(t *testing.T) {
	t.Parallel()
	g := setupGitTeams(t)
	raw, err := os.ReadFile(filepath.Join("../../..", teamtest.MajordomoRole))
	if err != nil {
		t.Fatal(err)
	}
	first := g.write(g.kukeon, map[string]string{teamtest.MajordomoRole: string(raw)})
	g.add()
	editTeam(t, g.f, "acme", func(team *config.Team) { team.Spec.Roles = config.Majordomo().Spec.Roles })
	g.moveRole("MOVED")
	if _, err = SetTaskSchedule(g.ctx, g.opts, TaskChange{
		Team: "acme", Role: "majordomo", Task: "health-sweep", Enable: true,
	}); err != nil {
		t.Fatal(err)
	}
	if g.commit("kukeon") != first || bytes.Contains(g.f.raw, []byte("MOVED")) {
		t.Fatalf("the task change moved the team to %s", g.commit("kukeon"))
	}
}

// TestEditMovesOnlyChangedSources: an edit resolves the sources that are new
// or whose ref changed, says so, and keeps the others.
func TestEditMovesOnlyChangedSources(t *testing.T) {
	t.Parallel()
	g := setupGitTeams(t)
	g.add()
	kukeon := g.commit("kukeon")
	g.moveRole("MOVED")
	fixtureGit(t, g.project, "checkout", "-q", "-b", "next")
	next := g.write(g.project, map[string]string{"README": "next"})

	edited := strings.Replace(string(g.f.teams["acme"]), "branch: main", "branch: next", 1)
	out, err := ApplyFile(g.ctx, g.opts, []byte(edited), "acme.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if g.commit("project") != next || g.commit("kukeon") != kukeon || bytes.Contains(g.f.raw, []byte("MOVED")) {
		t.Fatalf("recorded = %+v", g.status("acme").Sources)
	}
	if !hasNote(out.Result.Notes, "project (branch next at "+next[:12]+")") ||
		hasNote(out.Result.Notes, "kukeon (branch") {
		t.Fatalf("notes = %v", out.Result.Notes)
	}
	// A re-pinned stored Source is a changed ref too, which is what
	// init --upgrade tells the teams that inherit it.
	tip := g.head(g.kukeon)
	g.f.storeSource(config.KukeonSourceName, config.SourceSpec{URL: gitKukeonURL, Commit: tip})
	if _, err = ApplyStored(g.ctx, g.opts, "acme", ""); err != nil {
		t.Fatal(err)
	}
	if g.commit("kukeon") != tip || !bytes.Contains(g.f.raw, []byte("MOVED")) {
		t.Fatalf("after a re-pin: %+v", g.status("acme").Sources)
	}
}

// TestNothingRecorded: the first recomposition of a team with no recorded
// versions resolves its refs and says so; the next one reads those commits.
func TestNothingRecorded(t *testing.T) {
	t.Parallel()
	g := setupGitTeams(t)
	g.add()
	g.f.statuses = map[string][]byte{}
	first := g.moveRole("FIRST")
	out, err := ApplyStored(g.ctx, g.opts, "acme", "")
	if err != nil {
		t.Fatal(err)
	}
	if g.commit("kukeon") != first || !hasNote(out.Result.Notes, "no recorded source versions") ||
		!hasNote(out.Result.Notes, first[:12]) {
		t.Fatalf("recorded %s, notes = %v", g.commit("kukeon"), out.Result.Notes)
	}
	// Whether the team uses the repository file is still not recorded.
	if file := g.status("acme").RepositoryFile; file != nil {
		t.Fatalf("repository file = %+v, want not recorded", file)
	}
	g.moveRole("SECOND")
	if out, err = ApplyStored(g.ctx, g.opts, "acme", ""); err != nil {
		t.Fatal(err)
	}
	if g.commit("kukeon") != first || hasNote(out.Result.Notes, "recorded") {
		t.Fatalf("recorded %s, notes = %v", g.commit("kukeon"), out.Result.Notes)
	}
}

// TestUnreadableRecordedVersions: a recorded commit that cannot be fetched,
// or whose definitions this kuke cannot read, writes nothing and names the
// command that moves the team.
func TestUnreadableRecordedVersions(t *testing.T) {
	t.Parallel()
	t.Run("gone", func(t *testing.T) {
		t.Parallel()
		g := setupGitTeams(t)
		g.add()
		status := strings.ReplaceAll(string(g.f.statuses["acme"]), g.commit("kukeon"), strings.Repeat("d", 40))
		g.f.statuses["acme"] = []byte(status)
		writes := len(g.f.writes)
		_, err := ApplyStored(g.ctx, g.opts, "acme", "")
		if err == nil || !strings.Contains(err.Error(), "kuke team update acme") ||
			strings.Contains(err.Error(), "rerun kuke team apply") || len(g.f.writes) != writes {
			t.Fatalf("err = %v, writes = %v", err, g.f.writes[writes:])
		}
	})
	for _, tc := range []struct{ team, want, role string }{
		{"acme", "kuke team update acme", teamtest.MajordomoRole},
		{"kuke", upgradeCommand, teamtest.MajordomoRole},
		{"default", upgradeCommand, "team/roles/agent/role.yaml"},
	} {
		t.Run("unreadable "+tc.team, func(t *testing.T) {
			t.Parallel()
			g := setupGitTeams(t)
			// A role is read at the team's recorded commit; a harness at its
			// installed Blueprint's origin (issue #1731).
			raw, err := os.ReadFile(filepath.Join(g.kukeon, tc.role))
			if err != nil {
				t.Fatal(err)
			}
			old := g.write(g.kukeon, map[string]string{
				tc.role: strings.Replace(string(raw), "apiVersion: v1beta1", "apiVersion: v0", 1),
			})
			fixed := g.write(g.kukeon, map[string]string{tc.role: string(raw)})
			switch tc.team {
			case "acme":
				g.add()
			case "kuke":
				storeRawTeam(t, g.f, config.Majordomo())
			case "default":
				storeRawTeam(t, g.f, config.DefaultTeam())
			}
			g.f.statuses[tc.team] = []byte("sources:\n    - {name: kukeon, url: '" + gitKukeonURL +
				"', ref: branch main, commit: " + old + "}\n")
			writes := len(g.f.writes)
			_, err = ApplyStored(g.ctx, g.opts, tc.team, "")
			if err == nil || !strings.Contains(err.Error(), tc.want) || len(g.f.writes) != writes {
				t.Fatalf("err = %v, writes = %v", err, g.f.writes[writes:])
			}
			if strings.Contains(err.Error(), fixed) {
				t.Fatal("the team moved to the fixed commit")
			}
		})
	}
}

// TestUpgradeMovesSystemTeamsAlongABranch: --reapply stays at the recorded
// commits, so --upgrade moves the system teams along a branch even when the
// Source's ref is already right, and applies nothing when it did not move.
func TestUpgradeMovesSystemTeamsAlongABranch(t *testing.T) {
	t.Parallel()
	g := setupGitTeams(t)
	pin := config.Source{Name: config.KukeonSourceName, URL: gitKukeonURL, Branch: "main"}
	if _, err := Init(g.ctx, InitOptions{Options: g.opts}); err != nil {
		t.Fatal(err)
	}
	first := g.head(g.kukeon)
	at := func(step, want string) {
		t.Helper()
		for _, team := range []string{"kuke", "default"} {
			sources := g.status(team).Sources
			if len(sources) != 1 || sources[0].Commit != want {
				t.Fatalf("%s: team %s is at %+v, want %s", step, team, sources, want)
			}
		}
	}
	at("init", first)
	second := g.moveRole("MOVED")
	if _, err := Init(g.ctx, InitOptions{Options: g.opts, Reapply: true}); err != nil {
		t.Fatal(err)
	}
	at("reapply", first)
	if _, err := Init(g.ctx, InitOptions{Options: g.opts, Upgrade: true, Pin: &pin}); err != nil {
		t.Fatal(err)
	}
	at("upgrade", second)
	g.f.writes = nil
	out, err := Init(g.ctx, InitOptions{Options: g.opts, Upgrade: true, Pin: &pin})
	if err != nil {
		t.Fatal(err)
	}
	if len(g.f.writes) != 0 || out.Plan != nil || !hasNote(out.Notes, "already at") {
		t.Fatalf("writes = %v, outcome = %+v", g.f.writes, out)
	}
}

// TestExportAndApplyIgnoreTheStatus: an export has no status, and a document
// that carries one keeps the recorded commits and the team's refs.
func TestExportAndApplyIgnoreTheStatus(t *testing.T) {
	t.Parallel()
	g := setupGitTeams(t)
	g.add()
	for _, host := range []bool{false, true} {
		raw, err := Export(g.ctx, g.f, "acme", ExportOptions{HostFields: host})
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte("status")) || bytes.Contains(raw, []byte(g.commit("kukeon"))) {
			t.Fatalf("export (host fields %v) carries the status:\n%s", host, raw)
		}
	}
	before, status := slices.Clone(g.f.teams["acme"]), slices.Clone(g.f.statuses["acme"])
	g.moveRole("MOVED")
	printed := string(before) + "status:\n    sources:\n        - {name: kukeon, url: '" + gitKukeonURL +
		"', ref: branch main, commit: " + g.head(g.kukeon) + "}\n"
	if _, err := ApplyFile(g.ctx, g.opts, []byte(printed), "acme.yaml"); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(g.f.statuses["acme"], status) || !bytes.Equal(g.f.teams["acme"], before) {
		t.Fatalf("team:\n%s\nstatus:\n%s", g.f.teams["acme"], g.f.statuses["acme"])
	}
}

// TestRepositoryFileRecord: create records the declaration it imported, with
// --role and --harness left out because those are local edits.
func TestRepositoryFileRecord(t *testing.T) {
	t.Parallel()
	g := setupGitTeams(t)
	g.write(g.project, map[string]string{"kuketeam.yaml": workerFile})
	edited := func() bool {
		t.Helper()
		record, err := readStored(g.ctx, g.f, "acme")
		if err != nil {
			t.Fatal(err)
		}
		if file := record.status.RepositoryFile; file == nil || !file.Used || file.Imported == nil ||
			len(file.Imported.Roles) != 1 || file.Imported.Roles[0].Name != "worker" {
			t.Fatalf("repository file = %+v", file)
		}
		out, err := editedSince(record.team, record.status.RepositoryFile)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	g.add()
	if edited() {
		t.Fatal("a team just imported counts as edited")
	}
	// The project's ref is kept by an update, so changing it is no edit; nor
	// are bindings the file does not declare.
	editTeam(t, g.f, "acme", func(team *config.Team) {
		team.Spec.ProjectSource.Branch, team.Spec.ProjectSource.Tag = "", "v1"
		team.Spec.Secrets = append(team.Spec.Secrets, binding(nil))
	})
	if edited() {
		t.Fatal("the project ref or a recorded binding counts as an edit")
	}
	editTeam(t, g.f, "acme", func(team *config.Team) { team.Spec.Harnesses = []config.Harness{} })
	if !edited() {
		t.Fatal("an explicit empty list in place of an inherited one is no edit")
	}
	if _, err := Add(g.ctx, AddOptions{
		Options: g.opts, Name: "acme", Source: gitProjectURL, Branch: "main", Force: true,
		Roles: []string{"helper=kukeon:team/roles/majordomo"},
	}); err != nil {
		t.Fatal(err)
	}
	if !edited() {
		t.Fatal("--role is not a local edit")
	}
}

// TestExactVersionsNeedEveryCommit: a composition at given commits fails for
// a source it has none for instead of resolving it.
func TestExactVersionsNeedEveryCommit(t *testing.T) {
	t.Parallel()
	g := setupGitTeams(t)
	g.add()
	record, err := readStored(g.ctx, g.f, "acme")
	if err != nil {
		t.Fatal(err)
	}
	_, err = plan(g.ctx, g.f, request{
		command: "test", team: record.team, defaults: storedDefaults(t, g.f), stored: record,
		versions: versions{policy: versionsExact, sources: record.status.Sources[:1]},
	})
	if !errors.Is(err, errdefs.ErrTeamChanged) {
		t.Fatalf("err = %v, want ErrTeamChanged", err)
	}
}

func TestIsCommitID(t *testing.T) {
	for commit, want := range map[string]bool{
		strings.Repeat("a", 40): true, strings.Repeat("0", 64): true,
		"": false, "main": false, "--upload-pack=x": false,
		strings.Repeat("A", 40): false, strings.Repeat("a", 41): false,
	} {
		if isCommitID(commit) != want {
			t.Errorf("isCommitID(%q) = %v", commit, !want)
		}
	}
}
