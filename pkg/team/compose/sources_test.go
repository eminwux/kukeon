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

package compose_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/cellblueprint"
	"github.com/eminwux/kukeon/internal/cellconfig"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/team/compose"
	"github.com/eminwux/kukeon/pkg/team/config"
)

// assertSourcesPair checks one composed pair the way kukeond takes it (issue
// #1910): the shared blueprint declares the sources list at /home/user and no
// named repo slot, the Config lists every source in spec.sources and passes
// the apply-time gate, and its cell clones each source at want (name →
// target).
func assertSourcesPair(t *testing.T, pair compose.Pair, mode string, want map[string]string) {
	t.Helper()
	for _, c := range pair.Blueprint.Spec.Cell.Containers {
		if len(c.Repos) != 0 || c.Sources == nil || c.Sources.Root != "/home/user" {
			t.Fatalf("%s: container %s repos=%+v sources=%+v", pair.Blueprint.Metadata.Name, c.ID, c.Repos, c.Sources)
		}
	}
	if len(pair.Config.Spec.Repos) != 0 {
		t.Fatalf("%s fills named slots: %+v", pair.Config.Metadata.Name, pair.Config.Spec.Repos)
	}
	view, err := cellblueprint.Flatten(*pair.Blueprint, cellblueprint.FlattenOptions{All: true})
	if err != nil {
		t.Fatal(err)
	}
	if err = cellconfig.ValidateSlotFill(*pair.Config, view.Doc); err != nil {
		t.Fatalf("kukeond refuses %s: %v", pair.Config.Metadata.Name, err)
	}
	cell := renderCell(t, pair, mode, map[string]string{"PROMPT": "p"})
	got := map[string]string{}
	for _, c := range cell.Spec.Containers {
		for _, repo := range c.Repos {
			got[repo.Name] = repo.Target
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s clones %v, want %v", pair.Config.Metadata.Name, got, want)
	}
}

// TestKukeonTeamSources: kukeon's own kuketeam.yaml composes, and its cells
// clone the same checkouts at the same directories as the role-source and
// project slots did, under the same names: the agents repository
// (role-source) at /home/user/agents and the project at /home/user/kukeon.
func TestKukeonTeamSources(t *testing.T) {
	result := composeKukeonTeam(t)
	want := map[string]string{"role-source": "/home/user/agents", "project": "/home/user/kukeon"}
	for _, pair := range result.Pairs {
		mode := interactive
		if pair.Harness == "script" {
			mode = ""
		}
		assertSourcesPair(t, pair, mode, want)
		agents, _ := sourceOf(pair.Config, "role-source")
		if !agents.Required || agents.URL == "" {
			t.Fatalf("%s role source = %+v", pair.Config.Metadata.Name, agents)
		}
		if pair.Config.Spec.Values["ROLE_SOURCE_DIR"] != "/home/user/agents" ||
			pair.Config.Spec.Values["PROJECT_DIR"] != "/home/user/kukeon" {
			t.Fatalf("%s points its parameters elsewhere: %v", pair.Config.Metadata.Name, pair.Config.Spec.Values)
		}
		for _, task := range pair.Tasks {
			if !reflect.DeepEqual(task.Spec.Sources, pair.Config.Spec.Sources) {
				t.Fatalf("task %s sources = %+v", task.Metadata.Name, task.Spec.Sources)
			}
		}
	}
}

// TestAgentTemplateSources: the agent templates kuke team init writes
// (default-agent-<harness>) carry spec.sources, which kukeond accepts and
// clones: the kukeon source, the role's own, as role-source at
// /home/user/kukeon-src.
func TestAgentTemplateSources(t *testing.T) {
	result, err := composeInstalled(t, emptyConfig(), defaultTeam(), compose.Options{Sources: shippedSource()})
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range result.Pairs {
		if pair.Config.Metadata.Name != "default-agent-"+pair.Harness {
			t.Fatalf("pair config %s", pair.Config.Metadata.Name)
		}
		assertSourcesPair(t, pair, interactive, map[string]string{"role-source": "/home/user/kukeon-src"})
		// An agent copied from the template that lost its sources would read
		// its role from a directory nothing clones: kukeond refuses it.
		agent := *pair.Config
		agent.Spec.Sources = nil
		view, flattenErr := cellblueprint.Flatten(*pair.Blueprint, cellblueprint.FlattenOptions{All: true})
		if flattenErr != nil {
			t.Fatal(flattenErr)
		}
		if err = cellconfig.ValidateSlotFill(agent, view.Doc); !errors.Is(err, errdefs.ErrConfigRoleSourceDir) {
			t.Fatalf("%s without sources: %v", pair.Config.Metadata.Name, err)
		}
	}
}

// A clone path outside /home/user composes, and kukeond refuses the Config
// on apply, naming the source's entry.
func TestSourceOutsideHomeRefusedOnApply(t *testing.T) {
	cfg, opts := fixture(t)
	team := selectedTeam(cfg)
	team.Spec.Sources = []config.Source{
		{Name: "kukeon", URL: "https://example.test/roles", Branch: "main", ClonePath: "/opt/roles"},
	}
	result, err := composeInstalled(t, cfg, team, opts)
	if err != nil {
		t.Fatal(err)
	}
	pair := result.Pairs[0]
	view, err := cellblueprint.Flatten(*pair.Blueprint, cellblueprint.FlattenOptions{All: true})
	if err != nil {
		t.Fatal(err)
	}
	err = cellconfig.ValidateSlotFill(*pair.Config, view.Doc)
	if !errors.Is(err, errdefs.ErrConfigSource) || !strings.Contains(err.Error(), `"role-source"`) ||
		!strings.Contains(err.Error(), "/opt/roles") {
		t.Fatalf("err = %v", err)
	}
}

// TestStoredSourceEntryTransport: a stored Source's transport reaches the
// Config's entry, with its address over it (#1998, D4); unset keeps the
// clone URL as before.
func TestStoredSourceEntryTransport(t *testing.T) {
	spec := config.SourceSpec{URL: "git@github.com:o/r", Branch: "main", Transport: config.SourceTransportHTTPS}
	if got := compose.StoredSourceEntry("r", spec); got.URL != "https://github.com/o/r" || got.Transport != "https" {
		t.Fatalf("entry = %+v", got)
	}
	spec.Transport = ""
	if got := compose.StoredSourceEntry("r", spec); got.URL != "git@github.com:o/r" || got.Transport != "" {
		t.Fatalf("entry without transport = %+v", got)
	}
}
