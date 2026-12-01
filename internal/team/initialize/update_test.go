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
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/cellconfig"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/team/teamtest"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/config"
)

// rootFile is a kuketeam.yaml whose role needs the root image.
const rootFile = `apiVersion: v1beta1
kind: Team
metadata: {name: authored}
spec:
  projectSource: {url: "https://example.test/owner/acme", branch: main}
  sources:
    - {name: kukeon, url: "https://example.test/owner/kukeon", branch: main, clonePath: /home/user/kukeon-src}
  roles:
    - {name: dev, source: kukeon, path: team/roles/majordomo, harness: codex, needs: {image: [go, root]}}
`

// addFile makes rootFile the project's kuketeam.yaml and creates team acme
// from it.
func (g *gitTeams) addFile() {
	g.t.Helper()
	g.write(g.project, map[string]string{teamFileName: rootFile})
	g.add()
}

func (g *gitTeams) update() UpdateOptions { return UpdateOptions{Options: g.opts, Name: "acme"} }

func (g *gitTeams) preview(opts UpdateOptions) *UpdatePreview {
	g.t.Helper()
	teams, status, writes := slices.Clone(g.f.teams["acme"]), slices.Clone(g.f.statuses["acme"]), len(g.f.writes)
	out, err := PreviewUpdate(g.t.Context(), opts)
	if err != nil {
		g.t.Fatal(err)
	}
	if len(g.f.writes) != writes || !bytes.Equal(teams, g.f.teams["acme"]) ||
		!bytes.Equal(status, g.f.statuses["acme"]) {
		g.t.Fatalf("a preview wrote something: %v", g.f.writes[writes:])
	}
	return out
}

func (g *gitTeams) apply(p *UpdatePreview) UpdateOutcome {
	g.t.Helper()
	out, err := ApplyUpdate(g.t.Context(), g.update(), p.Token)
	if err != nil {
		g.t.Fatal(err)
	}
	return out
}

// dropNeeds removes the role's needs from the stored team: the state #1849
// started from.
func (g *gitTeams) dropNeeds() {
	g.t.Helper()
	editTeam(g.t, g.f, "acme", func(team *config.Team) { team.Spec.Roles[0].Needs = nil })
	if _, err := ApplyStored(g.t.Context(), g.opts, "acme", ""); err != nil {
		g.t.Fatal(err)
	}
}

func documentOf(t *testing.T, p *UpdatePreview, kind, name string) UpdateDocument {
	t.Helper()
	for _, doc := range p.Documents {
		if doc.Kind == kind && doc.Name == name {
			return doc
		}
	}
	t.Fatalf("no %s %s among the documents: %v", kind, name, documentNames(p))
	return UpdateDocument{}
}

func documentNames(p *UpdatePreview) []string {
	out := make([]string, 0, len(p.Documents))
	for _, doc := range p.Documents {
		out = append(out, doc.Action+" "+doc.Kind+" "+doc.Name)
	}
	return out
}

// TestUpdateComparesWithTheStoredTeam is the case #1849 comes from: the file
// has needs and always had, the stored role does not. Nothing in the
// repositories changed, yet the preview shows the Team, the Config moving to
// the root image and blueprint, and the blueprints that come and go.
func TestUpdateComparesWithTheStoredTeam(t *testing.T) {
	g := setupGitTeams(t)
	g.addFile()
	g.dropNeeds()
	p := g.preview(g.update())
	team := documentOf(t, p, "Team", "acme")
	if strings.Contains(team.Before, "root") || !strings.Contains(team.After, "- root") {
		t.Fatalf("Team:\n%s\n---\n%s", team.Before, team.After)
	}
	cfg := documentOf(t, p, "CellConfig", "acme-dev-codex")
	if !strings.Contains(cfg.Before, "/codex:") || !strings.Contains(cfg.After, "/codex-root:") ||
		!strings.Contains(cfg.Before, "name: codex\n") || !strings.Contains(cfg.After, "name: codex-root") {
		t.Fatalf("Config:\n%s\n---\n%s", cfg.Before, cfg.After)
	}
	if created := documentOf(t, p, "CellBlueprint", "codex-root"); created.Action != DocumentCreate ||
		created.Before != "" {
		t.Fatalf("new blueprint = %+v", created)
	}
	if pruned := documentOf(t, p, "CellBlueprint", "codex"); pruned.Action != DocumentDelete || pruned.After != "" {
		t.Fatalf("pruned blueprint = %+v", pruned)
	}
	if p.CommitsChanged || p.UpToDate || !p.SourcesRecorded || p.File.Edited != EditedYes ||
		!p.File.Recorded || !p.File.Used || !p.File.Found {
		t.Fatalf("preview = %+v", p)
	}

	out := g.apply(p)
	if needs := storedTeam(t, g.f, "acme").Spec.Roles[0].Needs; needs == nil || len(needs.Image) != 2 {
		t.Fatalf("needs = %+v", needs)
	}
	if out.Result == nil || out.Plan.Origin.Kind != OriginRepository {
		t.Fatalf("outcome = %+v", out)
	}
	// What was shown is what is stored: nothing is left to update.
	after := g.preview(g.update())
	if !after.UpToDate || after.File.Edited != EditedNo {
		t.Fatalf("after the update: %v, %+v", documentNames(after), after.File)
	}
}

// TestUpdateShowsDefinitionChanges: a harness that changed shows as a moved
// commit and a changed blueprint while the Team stays the same, with the
// other teams' Configs that use it.
func TestUpdateShowsDefinitionChanges(t *testing.T) {
	g := setupGitTeams(t)
	g.addFile()
	old := g.commit("kukeon")
	for _, cfg := range []struct{ name, team string }{{"beta-dev", "beta"}, {"handmade", ""}} {
		doc := api.CellConfigDoc{
			APIVersion: api.APIVersionV1Beta1, Kind: api.KindCellConfig,
			Metadata: api.CellConfigMetadata{Name: cfg.name, Realm: "default"},
			Spec:     api.CellConfigSpec{Blueprint: api.CellConfigBlueprintRef{Name: "codex-root", Realm: "default"}},
		}
		if cfg.team != "" {
			doc.Metadata.Labels = map[string]string{api.LabelTeam: cfg.team}
		}
		g.f.configs = append(g.f.configs, doc)
	}
	moved := g.moveHarness("MOVED")
	p := g.preview(g.update())
	if got := documentNames(p); !slices.Equal(got, []string{"update CellBlueprint codex-root"}) {
		t.Fatalf("documents = %v", got)
	}
	if doc := p.Documents[0]; strings.Contains(doc.Before, "MOVED") || !strings.Contains(doc.After, "MOVED") {
		t.Fatal("the blueprint's change is not shown")
	}
	i := slices.IndexFunc(p.Sources, func(s UpdateSource) bool { return s.Name == "kukeon" })
	if len(p.Sources) != 2 || !p.CommitsChanged || p.Sources[i].Before.Commit != old ||
		p.Sources[i].After.Commit != moved {
		t.Fatalf("sources = %+v", p.Sources)
	}
	if len(p.SharedBlueprint) != 2 || p.SharedBlueprint[0].Team != "" ||
		!slices.Equal(p.SharedBlueprint[1].Configs, []string{"beta-dev"}) ||
		p.SharedBlueprint[1].Blueprint != "codex-root" {
		t.Fatalf("shared blueprints = %+v", p.SharedBlueprint)
	}
}

// TestUpdateUpToDateAndCommitsOnly: nothing changed is up to date; a commit
// that changes no document can still be applied, which records it.
func TestUpdateUpToDateAndCommitsOnly(t *testing.T) {
	g := setupGitTeams(t)
	g.addFile()
	if p := g.preview(g.update()); !p.UpToDate || p.CommitsChanged || len(p.Documents) != 0 {
		t.Fatalf("a new team: %v %+v", documentNames(p), p)
	}
	moved := g.write(g.kukeon, map[string]string{"README": "unrelated"})
	p := g.preview(g.update())
	if p.UpToDate || !p.CommitsChanged || len(p.Documents) != 0 {
		t.Fatalf("a commit that changes nothing: %v %+v", documentNames(p), p)
	}
	g.apply(p)
	if g.commit("kukeon") != moved {
		t.Fatalf("recorded %s, want %s", g.commit("kukeon"), moved)
	}
}

// TestUpdateEquivalentReferences: the file's url and the stored Source it
// resolves to are no difference; the stored ref, clone path and bindings are
// kept in place, and another ref or repository in the file is reported.
func TestUpdateEquivalentReferences(t *testing.T) {
	g := setupGitTeams(t)
	g.addFile()
	fixtureGit(t, g.project, "branch", "release")
	first := binding(nil)
	second := first
	second.Name, second.EnvName = "other-key", "OTHER_KEY"
	if got := keepBindings([]config.SecretBinding{first, second}, []config.SecretBinding{second}); len(got) != 2 ||
		got[0].Name != first.Name || got[1].Name != second.Name {
		t.Fatalf("bindings reordered: %+v", got)
	}
	editTeam(t, g.f, "acme", func(team *config.Team) {
		team.Spec.ProjectSource.Branch = "release"
		team.Spec.ProjectSource.ClonePath = ""
	})
	if _, err := ApplyStored(t.Context(), g.opts, "acme", ""); err != nil {
		t.Fatal(err)
	}
	p := g.preview(g.update())
	if !p.UpToDate || p.File.Edited != EditedNo {
		t.Fatalf("documents = %v, file = %+v\n%+v", documentNames(p), p.File, p.Documents)
	}
	if !hasNote(p.Notes, "declares the project at branch main; the team keeps branch release") {
		t.Fatalf("notes = %v", p.Notes)
	}
	// The team reads the file at its own ref: main moving changes nothing.
	g.write(g.project, map[string]string{teamFileName: strings.Replace(rootFile, "name: dev", "name: ops", 1)})
	if p = g.preview(g.update()); !p.UpToDate {
		t.Fatalf("documents = %v", documentNames(p))
	}
	fixtureGit(t, g.project, "checkout", "-q", "release")
	g.write(g.project, map[string]string{
		teamFileName: strings.Replace(rootFile, "owner/acme", "owner/elsewhere", 1),
	})
	if p = g.preview(g.update()); !hasNote(p.Notes, "the team keeps example.test/owner/acme") {
		t.Fatalf("notes = %v", p.Notes)
	}
	g.apply(p)
	team := storedTeam(t, g.f, "acme")
	if team.Spec.ProjectSource.Branch != "release" || projectURL(t, g.f, team) != gitProjectURL {
		t.Fatalf("project = %+v", team.Spec.ProjectSource)
	}
}

// TestUpdateKeepsRecordedBindings: a binding recorded on this host survives
// an update from a file that does not mention it.
func TestUpdateKeepsRecordedBindings(t *testing.T) {
	g := setupGitTeams(t)
	file := strings.Replace(rootFile, "harness: codex, needs: {image: [go, root]}", "harness: opencode", 1) +
		"  harnesses:\n    - {name: opencode, source: kukeon, path: team/harnesses/opencode}\n"
	g.write(g.project, map[string]string{teamFileName: file})
	g.add()
	editTeam(t, g.f, "acme", func(team *config.Team) { team.Spec.Secrets = []config.SecretBinding{binding(nil)} })
	if _, err := ApplyStored(t.Context(), g.opts, "acme", ""); err != nil {
		t.Fatal(err)
	}
	before := storedTeam(t, g.f, "acme").Spec.Secrets
	p := g.preview(g.update())
	if !p.UpToDate || p.File.Edited != EditedNo {
		t.Fatalf("documents = %v %+v", documentNames(p), p.Documents)
	}
	g.apply(p)
	if got := storedTeam(t, g.f, "acme").Spec.Secrets; len(got) == 0 || !slices.Equal(got, before) {
		t.Fatalf("bindings = %+v, want %+v", got, before)
	}
}

// TestUpdateNeverImportsAnUnusedFile: a team recorded as not using the file never
// imports it, whatever it says.
func TestUpdateNeverImportsAnUnusedFile(t *testing.T) {
	yes := true
	g := setupGitTeams(t)
	g.add()
	moved := g.write(g.project, map[string]string{teamFileName: "not: [a team"})
	p := g.preview(g.update())
	if len(p.Documents) != 0 || !p.CommitsChanged || p.File.Used || !p.File.Recorded || !p.File.Found ||
		p.File.Edited != "" {
		t.Fatalf("preview = %v %+v", documentNames(p), p.File)
	}
	g.apply(p)
	if g.commit("project") != moved {
		t.Fatal("the project commit was not recorded")
	}
	opts := g.update()
	opts.RepositoryFile = &yes
	if _, err := PreviewUpdate(t.Context(), opts); !errors.Is(err, errdefs.ErrInvalidTeam) ||
		!strings.Contains(err.Error(), "--source ADDRESS --force") {
		t.Fatalf("err = %v", err)
	}
}

// TestUpdateImportsTheFileOnlyWhenChosen: a team that does not record whether it
// uses the file imports it only when the operator says so, which is recorded.
func TestUpdateImportsTheFileOnlyWhenChosen(t *testing.T) {
	yes := true
	g := setupGitTeams(t)
	g.addFile()
	g.dropNeeds()
	g.f.statuses = map[string][]byte{}
	p := g.preview(g.update())
	if len(p.Documents) != 0 || p.File.Recorded || p.File.Used || !p.File.Found ||
		p.File.Edited != EditedUnknown || p.SourcesRecorded || p.UpToDate {
		t.Fatalf("no choice: %v %+v", documentNames(p), p)
	}
	for _, source := range p.Sources {
		if source.Before != nil || source.After == nil {
			t.Fatalf("source = %+v, want nothing recorded before", source)
		}
	}
	// Applying without a choice records versions, and the choice is
	// still open.
	g.apply(p)
	if status := g.status("acme"); status.RepositoryFile != nil || len(status.Sources) != 2 {
		t.Fatalf("status = %+v", status)
	}
	opts := g.update()
	opts.RepositoryFile = &yes
	p = g.preview(opts)
	documentOf(t, p, "Team", "acme")
	if !p.File.Used || p.CommitsChanged {
		t.Fatalf("with the file: %+v", p)
	}
	g.apply(p)
	if file := g.status("acme").RepositoryFile; file == nil || !file.Used || file.Imported == nil {
		t.Fatalf("recorded = %+v", file)
	}
}

// TestUpdateRecordsADeclinedFile: choosing not to use the file is recorded, even
// when nothing else changes.
func TestUpdateRecordsADeclinedFile(t *testing.T) {
	no := false
	g := setupGitTeams(t)
	g.addFile()
	sources, _, _ := strings.Cut(string(g.f.statuses["acme"]), "repositoryFile:")
	g.f.statuses["acme"] = []byte(sources)
	opts := g.update()
	opts.RepositoryFile = &no
	p := g.preview(opts)
	// The choice is all there is to apply.
	if p.UpToDate || p.CommitsChanged || len(p.Documents) != 0 || p.File.Used {
		t.Fatalf("preview = %v %+v", documentNames(p), p)
	}
	g.apply(p)
	if file := g.status("acme").RepositoryFile; file == nil || file.Used {
		t.Fatalf("recorded = %+v", file)
	}
}

// TestUpdateNeedsTheFileItUses: a team that uses the file fails when it is gone.
func TestUpdateNeedsTheFileItUses(t *testing.T) {
	g := setupGitTeams(t)
	g.addFile()
	if err := os.Remove(filepath.Join(g.project, teamFileName)); err != nil {
		t.Fatal(err)
	}
	g.write(g.project, nil)
	if _, err := PreviewUpdate(t.Context(), g.update()); !errors.Is(err, errdefs.ErrInvalidTeam) ||
		!strings.Contains(err.Error(), "there is none at branch main") {
		t.Fatalf("err = %v", err)
	}
}

// TestUpdateAppliesThePreviewedCommits: branches that move after the preview
// change nothing: its commits are applied and recorded.
func TestUpdateAppliesThePreviewedCommits(t *testing.T) {
	g := setupGitTeams(t)
	g.addFile()
	previewed := g.moveHarness("PREVIEWED")
	project := g.write(g.project, map[string]string{"README": "previewed"})
	p := g.preview(g.update())
	g.moveHarness("LATER")
	g.write(g.project, map[string]string{teamFileName: strings.Replace(rootFile, "name: dev", "name: ops", 1)})
	g.apply(p)
	if g.commit("kukeon") != previewed || g.commit("project") != project {
		t.Fatalf("recorded = %+v", g.status("acme").Sources)
	}
	if !bytes.Contains(g.f.raw, []byte("PREVIEWED")) || bytes.Contains(g.f.raw, []byte("LATER")) ||
		storedTeam(t, g.f, "acme").Spec.Roles[0].Name != "dev" {
		t.Fatal("the update applied commits it did not preview")
	}
}

// refusesAfter previews an update that moves the harness, makes change, and
// expects the apply of that preview to be out of date and write nothing.
func (g *gitTeams) refusesAfter(opts UpdateOptions, change func(*gitTeams)) {
	g.t.Helper()
	g.moveHarness("MOVED")
	p := g.preview(opts)
	change(g)
	writes := len(g.f.writes)
	out, err := ApplyUpdate(g.t.Context(), g.update(), p.Token)
	if !errors.Is(err, errdefs.ErrTeamChanged) || out.Result != nil {
		g.t.Fatalf("err = %v, want ErrTeamChanged", err)
	}
	if len(g.f.writes) != writes || bytes.Contains(g.f.raw, []byte("MOVED")) {
		g.t.Fatalf("an out of date apply wrote %v", g.f.writes[writes:])
	}
}

// config is the stored Config of name, to change in place.
func (g *gitTeams) config(name string) *api.CellConfigDoc {
	g.t.Helper()
	for i := range g.f.configs {
		if g.f.configs[i].Metadata.Name == name {
			return &g.f.configs[i]
		}
	}
	g.t.Fatalf("config %s is not stored", name)
	return nil
}

// otherOwners are the labels of a Config that is not team acme's.
func otherOwners() map[string]map[string]string {
	return map[string]map[string]string{
		"without a team":  nil,
		"of another team": {api.LabelTeam: "beta"},
	}
}

// TestUpdateShowsAnOverwrittenConfig: kukeond overwrites a Config by scope and
// name, whoever owns it, so the preview shows what the update replaces.
func TestUpdateShowsAnOverwrittenConfig(t *testing.T) {
	for owner, labels := range otherOwners() {
		t.Run(owner, func(t *testing.T) {
			g := setupGitTeams(t)
			g.addFile()
			cfg := g.config("acme-dev-codex")
			cfg.Metadata.Labels = labels
			cfg.Spec.Values["IMAGE"] = "example.test/theirs:v1"
			doc := documentOf(t, g.preview(g.update()), "CellConfig", "acme-dev-codex")
			if doc.Action != DocumentUpdate || !strings.Contains(doc.Before, "example.test/theirs:v1") ||
				strings.Contains(doc.After, "example.test/theirs:v1") {
				t.Fatalf("%s\n%s\n---\n%s", doc.Action, doc.Before, doc.After)
			}
		})
	}
}

// TestUpdateOutOfDatePreview: anything that changes the stored Team, the
// result, or what it was compared with refuses the apply and writes nothing.
func TestUpdateOutOfDatePreview(t *testing.T) {
	for name, change := range map[string]func(*gitTeams){
		"stored team": func(g *gitTeams) {
			editTeam(g.t, g.f, "acme", func(team *config.Team) { team.Spec.Roles[0].Name = "ops" })
		},
		"recorded commits only": func(g *gitTeams) {
			g.f.statuses["acme"] = bytes.Replace(
				g.f.statuses["acme"], []byte(g.commit("kukeon")), []byte(strings.Repeat("e", 40)), 1)
		},
		"another writer during the apply": func(g *gitTeams) {
			g.f.beforeApply = func() {
				editTeam(g.t, g.f, "acme", func(team *config.Team) { team.Spec.Roles[0].Name = "ops" })
			}
		},
		"a source's ref": func(g *gitTeams) {
			g.f.storeSource("acme", config.SourceSpec{URL: gitProjectURL + "-renamed", Branch: "main"})
		},
		"a config": func(g *gitTeams) {
			for i := range g.f.configs {
				if g.f.configs[i].Metadata.Name == "acme-dev-codex" {
					g.f.configs[i].Spec.Values["HAND_EDITED"] = "secret"
				}
			}
		},
		"a blueprint": func(g *gitTeams) {
			bp := g.f.blueprints["default/codex-root"]
			bp.Spec.Prefix = "edited"
			g.f.blueprints["default/codex-root"] = bp
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := setupGitTeams(t)
			g.addFile()
			g.refusesAfter(g.update(), change)
		})
	}
	// These leave a team that can't be composed, or none. That must not hide
	// that the preview is out of date.
	t.Run("a role path missing at the previewed commits", func(t *testing.T) {
		g := setupGitTeams(t)
		g.add()
		g.refusesAfter(g.update(), func(g *gitTeams) {
			editTeam(g.t, g.f, "acme", func(team *config.Team) {
				team.Spec.Roles = []config.Role{{Name: "dev", Source: "kukeon", Path: "team/roles/absent"}}
			})
		})
	})
	t.Run("a file choice recorded elsewhere", func(t *testing.T) {
		g := setupGitTeams(t)
		g.addFile()
		sources, _, _ := strings.Cut(string(g.f.statuses["acme"]), "repositoryFile:")
		g.f.statuses["acme"] = []byte(sources)
		yes := true
		opts := g.update()
		opts.RepositoryFile = &yes
		g.refusesAfter(opts, func(g *gitTeams) {
			g.f.statuses["acme"] = []byte(sources + "repositoryFile: {used: false}\n")
		})
	})
	t.Run("a deleted team", func(t *testing.T) {
		g := setupGitTeams(t)
		g.addFile()
		g.refusesAfter(g.update(), func(g *gitTeams) {
			delete(g.f.teams, "acme")
			delete(g.f.statuses, "acme")
		})
	})
	for owner, labels := range otherOwners() {
		t.Run("a same-named config "+owner, func(t *testing.T) {
			g := setupGitTeams(t)
			g.addFile()
			cfg := g.config("acme-dev-codex")
			cfg.Metadata.Labels = labels
			g.refusesAfter(g.update(), func(*gitTeams) { cfg.Spec.Values["HAND_EDITED"] = "secret" })
		})
	}
	t.Run("defaults the team inherits", func(t *testing.T) {
		g := setupGitTeams(t)
		g.add()
		g.moveHarness("MOVED")
		p := g.preview(g.update())
		defaults := storedDefaults(t, g.f)
		defaults.Spec.Defaults.Harnesses = append(defaults.Spec.Defaults.Harnesses,
			config.Harness{Name: "claude", Source: "kukeon", Path: "team/harnesses/claude"})
		storeRawDefaults(t, g.f, defaults)
		if _, err := ApplyUpdate(t.Context(), g.update(), p.Token); !errors.Is(err, errdefs.ErrTeamChanged) {
			t.Fatalf("err = %v, want ErrTeamChanged", err)
		}
	})
}

// TestUpdateRefusals: no system team, no unknown team, no forged token, and
// no kukeond that cannot check what it would replace.
func TestUpdateRefusals(t *testing.T) {
	g := setupGitTeams(t)
	g.addFile()
	storeRawTeam(t, g.f, config.Majordomo())
	storeRawTeam(t, g.f, config.DefaultTeam())
	for _, name := range []string{"kuke", "default"} {
		_, err := PreviewUpdate(t.Context(), UpdateOptions{Options: g.opts, Name: name})
		if !errors.Is(err, errdefs.ErrTeamUpdateSystem) || !strings.Contains(err.Error(), upgradeCommand) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := PreviewUpdate(t.Context(), UpdateOptions{Options: g.opts, Name: "nobody"}); !errors.Is(
		err, errdefs.ErrTeamNotFound) {
		t.Errorf("unknown team: %v", err)
	}
	good := g.preview(g.update()).Token
	for name, forge := range map[string]func(*UpdateToken){
		"no revision": func(token *UpdateToken) { token.Revision = "" },
		"no result":   func(token *UpdateToken) { token.Result = "" },
		"git option": func(token *UpdateToken) {
			token.Sources = []kukeonv1.TeamSourceVersion{{Name: "kukeon", Commit: "--upload-pack=touch"}}
		},
	} {
		token := good
		forge(&token)
		if _, err := ApplyUpdate(t.Context(), g.update(), token); !errors.Is(err, errdefs.ErrInvalidTeam) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	token := good
	token.Result = strings.Repeat("0", len(token.Result))
	if _, err := ApplyUpdate(t.Context(), g.update(), token); !errors.Is(err, errdefs.ErrTeamChanged) {
		t.Errorf("forged result: %v", err)
	}
}

// TestUpdateMasksTheWholePreview: no credential of either side is anywhere in
// what a preview returns, its token included.
func TestUpdateMasksTheWholePreview(t *testing.T) {
	g := setupGitTeams(t)
	raw, err := os.ReadFile(filepath.Join(g.kukeon, teamtest.MajordomoRole))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte("  needs:\n")) {
		t.Fatal("the majordomo role no longer has the needs the test extends")
	}
	withParam := func(value string) {
		g.write(g.kukeon, map[string]string{teamtest.MajordomoRole: strings.Replace(string(raw), "  needs:\n",
			"  needs:\n    params: [{name: SERVICE_TOKEN, default: "+value+"}]\n", 1)})
	}
	withParam("secret-old")
	g.addFile()
	if !bytes.Contains(g.f.raw, []byte("secret-old")) {
		t.Fatal("the fixture's value does not reach the Config")
	}
	withParam("secret-new")
	p := g.preview(g.update())
	cfg := documentOf(t, p, "CellConfig", "acme-dev-codex")
	if !strings.Contains(cfg.Before, "SERVICE_TOKEN: "+valueMask) ||
		!strings.Contains(cfg.After, "SERVICE_TOKEN: "+valueMaskChanged) {
		t.Fatalf("Config:\n%s\n---\n%s", cfg.Before, cfg.After)
	}
	out, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("secret-old")) || bytes.Contains(out, []byte("secret-new")) {
		t.Fatalf("the preview holds a credential:\n%s", out)
	}
}

// TestUpdateListsCells: the update changes no cell. It lists the running ones
// that need a restart or a recreate, other teams' included, and a failure to
// list them does not fail the update.
func TestUpdateListsCells(t *testing.T) {
	cell := func(name, cfg string, state api.CellState) api.CellDoc {
		return api.CellDoc{
			Metadata: api.CellMetadata{Name: name, Labels: map[string]string{cellconfig.LabelConfig: cfg}},
			Spec:     api.CellSpec{RealmID: "default", SpaceID: "default", StackID: "default"},
			Status:   api.CellStatus{State: state},
		}
	}
	setup := func(t *testing.T) (*gitTeams, *UpdatePreview) {
		g := setupGitTeams(t)
		g.addFile()
		g.f.configs = append(g.f.configs, api.CellConfigDoc{
			APIVersion: api.APIVersionV1Beta1, Kind: api.KindCellConfig,
			Metadata: api.CellConfigMetadata{
				Name: "beta-dev", Realm: "default", Labels: map[string]string{api.LabelTeam: "beta"},
			},
			Spec: api.CellConfigSpec{Blueprint: api.CellConfigBlueprintRef{Name: "codex-root", Realm: "default"}},
		})
		g.f.cells = []api.CellDoc{
			cell("c-restart", "acme-dev-codex", api.CellStateReady),
			cell("b-recreate", "beta-dev", api.CellStateDegraded),
			cell("a-orphaned", "acme-dev-codex", api.CellStateReady),
			cell("in-sync", "acme-dev-codex", api.CellStateReady),
			cell("stopped", "acme-dev-codex", api.CellStateStopped),
			cell("unrelated", "gamma", api.CellStateReady),
			cell("no-lineage", "acme-dev-codex", api.CellStateReady),
		}
		drift := []string{"image changed"}
		g.f.diffs = map[string]kukeonv1.DiffCellFromConfigResult{
			"c-restart":  {ConfigFound: true, Reasons: drift, ChangeType: "compatible"},
			"b-recreate": {ConfigFound: true, Reasons: drift, ChangeType: "breaking"},
			"a-orphaned": {Reasons: []string{"lineage Config deleted"}},
			"in-sync":    {ConfigFound: true, ChangeType: "none"},
			"stopped":    {ConfigFound: true, Reasons: drift, ChangeType: "breaking"},
			"unrelated":  {ConfigFound: true, Reasons: drift, ChangeType: "breaking"},
		}
		g.moveHarness("MOVED")
		return g, g.preview(g.update())
	}
	g, p := setup(t)
	want := []CellUpdate{
		{Cell: "default/default/default/a-orphaned", Config: "acme-dev-codex", Action: CellOrphaned},
		{Cell: "default/default/default/b-recreate", Config: "beta-dev", Action: CellRecreate},
		{Cell: "default/default/default/c-restart", Config: "acme-dev-codex", Action: CellRestart},
	}
	if out := g.apply(p); !slices.Equal(out.Cells, want) {
		t.Fatalf("cells = %+v, want %+v", out.Cells, want)
	}
	if last := g.f.writes[len(g.f.writes)-1]; last != "apply-team acme" {
		t.Fatalf("writes = %v", g.f.writes)
	}

	g, p = setup(t)
	g.f.diffErr = io.EOF
	if out := g.apply(p); out.Result == nil || !hasNote(out.Result.Notes, "could not be listed") {
		t.Fatalf("outcome = %+v", out)
	}
}

// TestUpdateWithoutAProject: a team with no project only moves its versions.
func TestUpdateWithoutAProject(t *testing.T) {
	g := setupGitTeams(t)
	if _, err := ApplyFile(t.Context(), g.opts,
		[]byte("apiVersion: v1beta1\nkind: Team\nmetadata: {name: acme}\nspec: {}\n"), "acme.yaml"); err != nil {
		t.Fatal(err)
	}
	moved := g.moveHarness("MOVED")
	p := g.preview(g.update())
	if p.File.Found || p.File.Used || !p.CommitsChanged {
		t.Fatalf("preview = %+v", p)
	}
	g.apply(p)
	if g.commit("kukeon") != moved {
		t.Fatal("the commit was not recorded")
	}
}
