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
	"reflect"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/pkg/team/config"
	"gopkg.in/yaml.v3"
)

const agentsURL = "git@github.com:eminwux/agents"

// resolveTeam is a team named name that runs role dev from source alias.
func resolveTeam(name, alias string, sources ...config.Source) *config.Team {
	team := inheritingTeam(name)
	team.Spec.Sources = sources
	team.Spec.Roles = []config.Role{{Name: "dev", Source: alias, Path: "dev"}}
	team.Spec.Harnesses = []config.Harness{{Name: "codex"}}
	return team
}

func storedKukeon() map[string]config.SourceSpec {
	return map[string]config.SourceSpec{config.KukeonSourceName: config.KukeonSourceSpec()}
}

func findSource(t *testing.T, sources []config.Source, name string) config.Source {
	t.Helper()
	for _, source := range sources {
		if source.Name == name {
			return source
		}
	}
	t.Fatalf("no source %s in %+v", name, sources)
	return config.Source{}
}

// TestNormalize is the definition half of #1643 Step 4's table.
//
//nolint:gocyclo,cyclop // one subtest per row of the table
func TestNormalize(t *testing.T) {
	definition := config.Source{Name: "agents", URL: agentsURL, Branch: "main", ClonePath: "/home/user/agents"}

	t.Run("a definition with no Source stores one", func(t *testing.T) {
		team, created, notes, err := normalize(resolveTeam("app", "agents", definition), storedKukeon())
		if err != nil {
			t.Fatal(err)
		}
		if len(created) != 1 || created[0].name != "agents" ||
			!reflect.DeepEqual(created[0].spec, config.SourceSpec{URL: agentsURL, Branch: "main"}) {
			t.Fatalf("created = %+v", created)
		}
		want := config.Source{Name: "agents", Branch: "main", ClonePath: "/home/user/agents"}
		if team.Spec.Sources[0] != want {
			t.Fatalf("stored entry = %+v, want %+v", team.Spec.Sources[0], want)
		}
		if len(notes) != 1 || !strings.Contains(notes[0], "stores Source agents (github.com/eminwux/agents") {
			t.Fatalf("notes = %v", notes)
		}
	})

	t.Run("the same repository over another transport is a reference", func(t *testing.T) {
		stored := storedKukeon()
		stored["agents"] = config.SourceSpec{URL: "https://github.com/eminwux/agents.git", Tag: "v1"}
		team, created, _, err := normalize(resolveTeam("app", "agents", definition), stored)
		if err != nil || len(created) != 0 {
			t.Fatalf("created = %+v, err = %v", created, err)
		}
		if team.Spec.Sources[0].URL != "" || team.Spec.Sources[0].Branch != "main" {
			t.Fatalf("stored entry = %+v", team.Spec.Sources[0])
		}
	})

	t.Run("another repository is AC6's error", func(t *testing.T) {
		stored := storedKukeon()
		stored["agents"] = config.SourceSpec{URL: "github.com/someone/agents", Branch: "main"}
		_, _, _, err := normalize(resolveTeam("app", "agents", definition), stored)
		if err == nil || !strings.Contains(err.Error(), agentsURL) ||
			!strings.Contains(
				err.Error(),
				"github.com/someone/agents",
			) || !strings.Contains(err.Error(), "source: NAME") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("source: stores it under another name", func(t *testing.T) {
		fork := definition
		fork.Stored = "agents-fork"
		stored := storedKukeon()
		stored["agents"] = config.SourceSpec{URL: "github.com/someone/agents", Branch: "main"}
		team, created, _, err := normalize(resolveTeam("app", "agents", fork), stored)
		if err != nil {
			t.Fatal(err)
		}
		if len(created) != 1 || created[0].name != "agents-fork" {
			t.Fatalf("created = %+v", created)
		}
		if entry := team.Spec.Sources[0]; entry.Name != "agents" || entry.Stored != "agents-fork" ||
			team.Spec.Roles[0].Source != "agents" {
			t.Fatalf("stored team = %+v", team.Spec)
		}
	})

	t.Run("project and entry of one repository are one Source", func(t *testing.T) {
		team := resolveTeam("agents", "agents", definition)
		team.Spec.ProjectSource = &config.Source{
			Name: "project", URL: "github.com/eminwux/agents", Branch: "main", ClonePath: "/home/user/agents0",
		}
		normalized, created, _, err := normalize(team, storedKukeon())
		if err != nil {
			t.Fatal(err)
		}
		if len(created) != 1 || created[0].name != "agents" {
			t.Fatalf("created = %+v", created)
		}
		project := normalized.Spec.ProjectSource
		if project.Stored != "agents" || project.URL != "" || project.ClonePath != "/home/user/agents0" {
			t.Fatalf("project = %+v", project)
		}
		_, hydrated, err := hydrate(config.EmptyDefaults(config.DefaultRealm), team, storedKukeon())
		if err != nil {
			t.Fatal(err)
		}
		if got := findSource(t, hydrated.Spec.Sources, "agents"); got.ClonePath != "/home/user/agents" {
			t.Fatalf("agents = %+v", got)
		}
		if hydrated.Spec.ProjectSource.ClonePath != "/home/user/agents0" {
			t.Fatalf("project = %+v", hydrated.Spec.ProjectSource)
		}
	})

	t.Run("git without an address belongs to the Source", func(t *testing.T) {
		entry := config.Source{Name: "agents", Git: &config.SourceGit{IdentityRef: &config.SecretRef{Name: "x"}}}
		if _, _, _, err := normalize(resolveTeam("app", "agents", entry), storedKukeon()); err == nil ||
			!strings.Contains(err.Error(), "kuke create source agents") {
			t.Fatalf("err = %v", err)
		}
	})

	// A definition that becomes a reference drops its git block; a note says so when the
	// dropped block differs from the one used (#1654).
	identity := func(name string) *config.SourceGit {
		return &config.SourceGit{IdentityRef: &config.SecretRef{Name: name}}
	}
	gitNotes := func(notes []string) []string {
		var out []string
		for _, note := range notes {
			if strings.Contains(note, "git block") {
				out = append(out, note)
			}
		}
		return out
	}

	t.Run("a stored Source's git is used, not another one in the entry", func(t *testing.T) {
		stored := storedKukeon()
		stored["agents"] = config.SourceSpec{URL: agentsURL, Branch: "main"}
		entry := definition
		entry.Git = identity("x")
		team, created, notes, err := normalize(resolveTeam("app", "agents", entry), stored)
		if err != nil || len(created) != 0 {
			t.Fatalf("created = %+v, err = %v", created, err)
		}
		if team.Spec.Sources[0].Git != nil {
			t.Fatalf("stored entry git = %+v, want none", team.Spec.Sources[0].Git)
		}
		got := gitNotes(notes)
		if len(got) != 1 || !strings.Contains(got[0], "spec.sources[0]") ||
			!strings.Contains(got[0], "Source agents is already stored") ||
			!strings.Contains(got[0], "kuke create source agents") {
			t.Fatalf("notes = %v", notes)
		}
	})

	t.Run("the same git as the stored Source adds no note", func(t *testing.T) {
		stored := storedKukeon()
		stored["agents"] = config.SourceSpec{URL: agentsURL, Branch: "main", Git: identity("x")}
		entry := definition
		entry.Git = identity("x")
		_, _, notes, err := normalize(resolveTeam("app", "agents", entry), stored)
		if err != nil {
			t.Fatal(err)
		}
		if got := gitNotes(notes); len(got) != 0 {
			t.Fatalf("git notes = %v, want none", got)
		}
	})

	t.Run("an entry without git adds no note", func(t *testing.T) {
		stored := storedKukeon()
		stored["agents"] = config.SourceSpec{URL: agentsURL, Branch: "main", Git: identity("x")}
		_, _, notes, err := normalize(resolveTeam("app", "agents", definition), stored)
		if err != nil {
			t.Fatal(err)
		}
		if got := gitNotes(notes); len(got) != 0 {
			t.Fatalf("git notes = %v, want none", got)
		}
	})

	t.Run("the first definition's git is used, not a later one's", func(t *testing.T) {
		first := definition
		first.Git = identity("x")
		team := resolveTeam("agents", "agents", first)
		team.Spec.ProjectSource = &config.Source{
			Name: "project", URL: "github.com/eminwux/agents", Branch: "main", ClonePath: "/home/user/agents0",
			Git: identity("y"),
		}
		_, created, notes, err := normalize(team, storedKukeon())
		if err != nil {
			t.Fatal(err)
		}
		if len(created) != 1 || created[0].name != "agents" || !reflect.DeepEqual(created[0].spec.Git, identity("x")) {
			t.Fatalf("created = %+v", created)
		}
		got := gitNotes(notes)
		if len(got) != 1 || !strings.Contains(got[0], "spec.projectSource") ||
			!strings.Contains(got[0], "is defined by spec.sources[0]") ||
			strings.Contains(got[0], "kuke create source") {
			t.Fatalf("notes = %v", notes)
		}
		if !strings.HasPrefix(notes[0], "stores Source agents") {
			t.Fatalf("notes = %v, want the stores note first", notes)
		}
	})
}

// TestNormalizeTransport is #1998's AC2: a definition's transport is its
// Source's, a reference cannot state one, and a definition whose transport
// differs from the stored Source's gets a note while the stored one is used.
func TestNormalizeTransport(t *testing.T) {
	definition := config.Source{
		Name: "agents", URL: agentsURL, Branch: "main", ClonePath: "/home/user/agents",
		Transport: config.SourceTransportHTTPS,
	}
	transportNotes := func(notes []string) []string {
		var out []string
		for _, note := range notes {
			if strings.Contains(note, "transport") && !strings.HasPrefix(note, "stores Source") {
				out = append(out, note)
			}
		}
		return out
	}

	t.Run("a definition stores its transport", func(t *testing.T) {
		team, created, notes, err := normalize(resolveTeam("app", "agents", definition), storedKukeon())
		if err != nil || len(created) != 1 || created[0].spec.Transport != config.SourceTransportHTTPS {
			t.Fatalf("created = %+v, err = %v", created, err)
		}
		if team.Spec.Sources[0].Transport != "" {
			t.Fatalf("the stored entry keeps transport %q", team.Spec.Sources[0].Transport)
		}
		if len(notes) == 0 || !strings.Contains(notes[0], "over https") {
			t.Fatalf("notes = %v, want the transport next to the short address", notes)
		}
	})

	t.Run("a reference cannot state a transport", func(t *testing.T) {
		entry := config.Source{Name: "agents", Transport: config.SourceTransportSSH}
		_, _, _, err := normalize(resolveTeam("app", "agents", entry), storedKukeon())
		if err == nil || !strings.Contains(err.Error(), "stored Source agents") ||
			!strings.Contains(err.Error(), "kuke create source agents --url ADDRESS --transport ssh --force") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("a differing transport is noted and the stored one used", func(t *testing.T) {
		stored := storedKukeon()
		stored["agents"] = config.SourceSpec{URL: agentsURL, Branch: "main", Transport: config.SourceTransportSSH}
		_, created, notes, err := normalize(resolveTeam("app", "agents", definition), stored)
		if err != nil || len(created) != 0 {
			t.Fatalf("created = %+v, err = %v", created, err)
		}
		got := transportNotes(notes)
		if len(got) != 1 || !strings.Contains(got[0], "Source agents is already stored") ||
			!strings.Contains(got[0], "transport (ssh) is used") ||
			!strings.Contains(got[0], "kuke create source agents --url ADDRESS --transport https --force") {
			t.Fatalf("notes = %v", notes)
		}
		hydrated := hydrateOne(t, stored)
		if got := findSource(t, hydrated, "agents"); got.Transport != config.SourceTransportSSH {
			t.Fatalf("hydrated agents = %+v, want the stored transport", got)
		}
	})

	t.Run("the same transport adds no note", func(t *testing.T) {
		stored := storedKukeon()
		stored["agents"] = config.SourceSpec{URL: agentsURL, Branch: "main", Transport: config.SourceTransportHTTPS}
		_, _, notes, err := normalize(resolveTeam("app", "agents", definition), stored)
		if err != nil {
			t.Fatal(err)
		}
		if got := transportNotes(notes); len(got) != 0 {
			t.Fatalf("transport notes = %v, want none", got)
		}
	})
}

// hydrateOne hydrates a team that reads source agents from stored.
func hydrateOne(t *testing.T, stored map[string]config.SourceSpec) []config.Source {
	t.Helper()
	team := resolveTeam("app", "agents", config.Source{Name: "agents"})
	_, out, err := hydrate(InitialDefaults(config.DefaultRealm), team, stored)
	if err != nil {
		t.Fatal(err)
	}
	return out.Spec.Sources
}

// TestHydrate is the resolution half of #1643 Step 4's table.
func TestHydrate(t *testing.T) {
	defaults := InitialDefaults(config.DefaultRealm)

	t.Run("the ref is the entry's, else the Source's", func(t *testing.T) {
		stored := storedKukeon()
		stored["agents"] = config.SourceSpec{URL: agentsURL, Tag: "v1"}
		stored["pinned"] = config.SourceSpec{URL: "github.com/eminwux/pinned", Commit: strings.Repeat("c", 40)}
		team := resolveTeam("app", "agents", config.Source{Name: "agents"},
			config.Source{Name: "pinned", Branch: "main"})
		_, hydrated, err := hydrate(defaults, team, stored)
		if err != nil {
			t.Fatal(err)
		}
		if got := findSource(t, hydrated.Spec.Sources, "agents"); got.Tag != "v1" || got.URL != agentsURL {
			t.Fatalf("agents = %+v", got)
		}
		if got := findSource(t, hydrated.Spec.Sources, "pinned"); got.Branch != "main" || got.Commit != "" {
			t.Fatalf("pinned = %+v", got)
		}
	})

	t.Run("a role reads a stored Source the team does not list", func(t *testing.T) {
		stored := storedKukeon()
		stored["agents"] = config.SourceSpec{URL: agentsURL, Branch: "main"}
		_, hydrated, err := hydrate(defaults, resolveTeam("app", "agents"), stored)
		if err != nil {
			t.Fatal(err)
		}
		if got := findSource(t, hydrated.Spec.Sources, "agents"); got.ClonePath != "/home/user/agents" {
			t.Fatalf("agents = %+v, want it cloned at /home/user/agents", got)
		}
		if got := findSource(t, hydrated.Spec.Sources, "kukeon"); got.ClonePath != "" {
			t.Fatalf("kukeon = %+v; only a role's source is cloned by default", got)
		}
	})

	t.Run("an unknown source names the role and kuke create source", func(t *testing.T) {
		_, _, err := hydrate(defaults, resolveTeam("app", "agents"), storedKukeon())
		if err == nil || !strings.Contains(err.Error(), "role dev") ||
			!strings.Contains(err.Error(), "kuke create source agents") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("the project resolves to the Source of the team's name", func(t *testing.T) {
		stored := storedKukeon()
		stored["app"] = config.SourceSpec{URL: "github.com/acme/app", Branch: "trunk"}
		team := resolveTeam("app", "project")
		team.Spec.ProjectSource = &config.Source{Name: "project"}
		_, hydrated, err := hydrate(defaults, team, stored)
		if err != nil {
			t.Fatal(err)
		}
		want := config.Source{Name: "project", URL: "github.com/acme/app", Branch: "trunk", ClonePath: "/home/user/app"}
		if *hydrated.Spec.ProjectSource != want {
			t.Fatalf("project = %+v, want %+v", *hydrated.Spec.ProjectSource, want)
		}
		delete(stored, "app")
		if _, _, err = hydrate(defaults, team, stored); err == nil || !strings.Contains(err.Error(), "--source") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("the stored documents are not changed", func(t *testing.T) {
		stored := storedKukeon()
		stored["agents"] = config.SourceSpec{URL: agentsURL, Branch: "main"}
		team := resolveTeam("app", "agents", config.Source{Name: "agents"})
		team.Spec.ProjectSource = &config.Source{Name: "project", Stored: "kukeon"}
		before, err := yaml.Marshal(team)
		if err != nil {
			t.Fatal(err)
		}
		defaultsBefore, err := yaml.Marshal(defaults)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err = hydrate(defaults, team, stored); err != nil {
			t.Fatal(err)
		}
		after, _ := yaml.Marshal(team)
		defaultsAfter, _ := yaml.Marshal(defaults)
		if string(before) != string(after) || string(defaultsBefore) != string(defaultsAfter) {
			t.Fatal("hydrate changed its input")
		}
	})

	t.Run("a role's default clone path taken by another source", func(t *testing.T) {
		stored := storedKukeon()
		stored["agents"] = config.SourceSpec{URL: agentsURL, Branch: "main"}
		stored["other"] = config.SourceSpec{URL: "github.com/eminwux/other", Branch: "main"}
		team := resolveTeam("app", "agents", config.Source{Name: "other", ClonePath: "/home/user/agents"})
		_, _, err := hydrate(defaults, team, stored)
		if err == nil || !strings.Contains(err.Error(), "would be cloned at /home/user/agents") {
			t.Fatalf("err = %v, want the clone path collision", err)
		}
	})
}
