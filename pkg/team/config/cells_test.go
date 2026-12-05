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

package config

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const cellsTeam = `apiVersion: v1beta1
kind: Team
metadata: {name: crew, realm: default}
spec:
  roles:
    - name: dev
      source: agents
      path: dev
      cells:
        - {name: crew-dev-0, harness: claude}
        - {name: crew-dev-1, harness: codex, start: true}
    - name: rev
      source: agents
      path: rev
      harness: claude
      cells:
        - {name: crew-rev-1}
`

// TestRoleCellsRoundTrip: a role entry's cells decode, survive Declaration
// and marshal back as written (issue #1888).
func TestRoleCellsRoundTrip(t *testing.T) {
	team, err := DecodeTeam(strings.NewReader(cellsTeam))
	if err != nil {
		t.Fatal(err)
	}
	want := []RoleCell{{Name: "crew-dev-0", Harness: "claude"}, {Name: "crew-dev-1", Harness: "codex", Start: true}}
	if !reflect.DeepEqual(team.Spec.Roles[0].Cells, want) || len(team.Spec.Roles[1].Cells) != 1 {
		t.Fatalf("cells = %+v", team.Spec.Roles)
	}
	stored, err := Declaration(team)
	if err != nil {
		t.Fatal(err)
	}
	stored.Spec.Roles[0].Cells[0].Name = "changed"
	if team.Spec.Roles[0].Cells[0].Name != "crew-dev-0" {
		t.Fatal("Declaration shares the cells list")
	}
	stored.Spec.Roles[0].Cells[0].Name = "crew-dev-0"
	raw, err := yaml.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("start: false")) {
		t.Fatalf("an unset start is written:\n%s", raw)
	}
	again, err := DecodeTeam(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(again.Spec.Roles, stored.Spec.Roles) {
		t.Fatalf("round trip:\n%s", raw)
	}
	if err = ValidateTeam(again); err != nil {
		t.Fatal(err)
	}
}

// TestRoleCellsValidation: an invalid or duplicate name, an invalid harness
// name and cells on a template team are rejected naming the field.
func TestRoleCellsValidation(t *testing.T) {
	for _, tc := range []struct{ name, from, to, want string }{
		{"invalid name", "crew-rev-1}", "Crew_Rev}", `spec.roles[1].cells[0].name: invalid cell name "Crew_Rev"`},
		{"dotted name", "crew-rev-1}", "crew.rev}", `spec.roles[1].cells[0].name: invalid cell name "crew.rev"`},
		{
			"duplicate", "crew-rev-1}", "crew-dev-0}",
			`spec.roles[1].cells[0].name: duplicate cell name "crew-dev-0" (also spec.roles[0].cells[0])`,
		},
		{"harness", "harness: codex, start", "harness: Co dex, start", `spec.roles[0].cells[1].harness: invalid harness name`},
		{
			"shell harness", "harness: codex, start", "harness: shell, start",
			`spec.roles[0].cells[1].harness: shell is not a role harness`,
		},
		{"template", "spec:\n", "spec:\n  configs: template\n", "spec.roles[0].cells[0]: a template team"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := strings.Replace(cellsTeam, tc.from, tc.to, 1)
			if doc == cellsTeam {
				t.Fatal("the replacement did not apply")
			}
			if _, err := DecodeTeam(strings.NewReader(doc)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

// TestDefaultsRoleCellsRejected: a TeamDefaults role declares no cells, as
// the authored and the stored check both say.
func TestDefaultsRoleCellsRejected(t *testing.T) {
	cfg := EmptyDefaults(DefaultRealm)
	cfg.Spec.Defaults = Defaults{
		Sources:   []Source{{Name: "agents", URL: "https://example.test/agents", Branch: "main"}},
		Harnesses: []Harness{{Name: "claude"}},
		Roles: []Role{
			{Name: "dev", Source: "agents", Path: "dev"},
			{Name: "rev", Source: "agents", Path: "rev", Cells: []RoleCell{{Name: "x"}}},
		},
	}
	const want = "spec.defaults.roles[1].cells: a TeamDefaults role declares no cells"
	if err := Validate(cfg); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Validate: %v", err)
	}
	cfg.Spec.Defaults.Sources = nil
	if err := ValidateStoredDefaults(cfg); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("ValidateStoredDefaults: %v", err)
	}
	cfg.Spec.Defaults.Roles[1].Cells = nil
	if err := ValidateStoredDefaults(cfg); err != nil {
		t.Fatal(err)
	}
}
