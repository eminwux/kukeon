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

package cli_test

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/eminwux/kukeon/pkg/team/config"
)

const updateFile = `apiVersion: v1beta1
kind: Team
metadata: {name: authored}
spec:
  roles:
    - {name: worker, source: kukeon, path: team/roles/majordomo, harness: codex}
`

// updateHarness is a stored team acme whose project has a kuketeam.yaml it
// does not record using.
func updateHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	h.sources["project"] = fstest.MapFS{"kuketeam.yaml": {Data: []byte(updateFile)}}
	defaults := config.EmptyDefaults(config.DefaultRealm)
	defaults.Metadata = config.Metadata{Name: config.DefaultsName, Realm: config.DefaultRealm}
	defaults.Spec.Defaults.Harnesses = config.MajordomoHarnesses()
	defaults.Spec.Defaults.Roles = config.Majordomo().Spec.Roles
	h.store.putDefaults(t, defaults)
	h.store.storeSource(t, "acme", config.SourceSpec{URL: "https://example.test/owner/acme", Branch: "main"})
	h.store.putTeam(t, &config.Team{
		APIVersion: config.APIVersion, Kind: config.KindTeam,
		Metadata: config.Metadata{Name: "acme", Realm: config.DefaultRealm},
		Spec: config.TeamSpec{ProjectSource: &config.Source{
			Name: config.ProjectSourceName, Stored: "acme", Branch: "main",
		}},
	})
	return h
}

// TestTeamUpdateDryRunThenApply is #1849 through the CLI: --dry-run prints
// the preview and writes nothing; without it the same preview is printed,
// then applied.
func TestTeamUpdateDryRunThenApply(t *testing.T) {
	h := updateHarness(t)
	before := string(h.store.teams["acme"])
	out, err := h.run(t, "update", "acme", "--repo-file", "--dry-run")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{
		"Update of team acme", "kuketeam.yaml: used", "update Team acme (default)", "+     - name: worker",
		"Local edits can't be determined", "create CellConfig acme-worker-codex", "Dry run: nothing was applied",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("preview lacks %q:\n%s", want, out)
		}
	}
	if h.store.writes != 0 || string(h.store.teams["acme"]) != before {
		t.Fatalf("--dry-run wrote %d times", h.store.writes)
	}

	applied, err := h.run(t, "update", "acme", "--repo-file")
	if err != nil {
		t.Fatalf("%v\n%s", err, applied)
	}
	shown, _, _ := strings.Cut(out, "\nDry run")
	if !strings.HasPrefix(applied, shown) || !strings.Contains(applied, "stored team acme") {
		t.Fatalf("the applied preview differs from the dry run:\n%s", applied)
	}
	if h.store.writes != 1 || !strings.Contains(string(h.store.teams["acme"]), "name: worker") ||
		!strings.Contains(string(h.store.statuses["acme"]), "used: true") {
		t.Fatalf("writes = %d\n%s\n%s", h.store.writes, h.store.teams["acme"], h.store.statuses["acme"])
	}
	// The choice is recorded now: the other one is refused.
	if out, err = h.run(t, "update", "acme", "--repo-file=false"); err == nil ||
		!strings.Contains(err.Error(), "recorded as using") {
		t.Fatalf("err = %v\n%s", err, out)
	}
}

// TestTeamUpdateDoesNotChooseTheFile: without --repo-file, a team that does
// not record using the file is told it exists and does not import it.
func TestTeamUpdateDoesNotChooseTheFile(t *testing.T) {
	h := updateHarness(t)
	out, err := h.run(t, "update", "acme", "--dry-run")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, "found, not used") || !strings.Contains(out, "--repo-file") ||
		strings.Contains(out, "worker") {
		t.Fatalf("output:\n%s", out)
	}
}

func TestTeamUpdateRefusesASystemTeam(t *testing.T) {
	h := updateHarness(t)
	h.store.putTeam(t, config.Majordomo())
	if out, err := h.run(t, "update", "kuke"); err == nil ||
		!strings.Contains(err.Error(), "kuke team init --upgrade") || h.store.writes != 0 {
		t.Fatalf("err = %v\n%s", err, out)
	}
}
