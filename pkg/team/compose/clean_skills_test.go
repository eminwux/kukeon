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

package compose_test

import (
	"strings"
	"testing"

	"github.com/eminwux/kukeon/pkg/team/compose"
	"github.com/eminwux/kukeon/pkg/team/config"
)

// TestCleanSkillsParameter: every model harness blueprint declares
// CLEAN_SKILLS with no fixed default and exports it to the cell; a Config
// carries a value only when TeamDefaults spec.parameters sets one (#1876).
func TestCleanSkillsParameter(t *testing.T) {
	for _, set := range []string{"", "false", "true"} {
		t.Run("set="+set, func(t *testing.T) {
			cfg, opts := fixture(t)
			allHarnesses(cfg)
			if set != "" {
				cfg.Spec.Parameters = map[string]string{"CLEAN_SKILLS": set}
			}
			result, err := compose.Compose(cfg, selectedTeam(cfg), opts)
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Pairs) < 3 {
				t.Fatalf("pairs = %d, want one per model harness", len(result.Pairs))
			}
			for _, pair := range result.Pairs {
				var declared bool
				for _, p := range pair.Blueprint.Spec.Parameters {
					if p.Name == "CLEAN_SKILLS" {
						declared = true
						if p.Required || p.Default == nil || *p.Default != "" || p.Group != "role" {
							t.Fatalf("%s: CLEAN_SKILLS = %+v, want optional with an empty default", pair.Harness, p)
						}
					}
				}
				if !declared {
					t.Fatalf("%s blueprint does not declare CLEAN_SKILLS", pair.Harness)
				}
				value, carried := pair.Config.Spec.Values["CLEAN_SKILLS"]
				if carried != (set != "") || value != set {
					t.Fatalf("%s Config CLEAN_SKILLS = %q (carried=%v), want %q", pair.Harness, value, carried, set)
				}
				env, exported := envOf(work(t, pair, interactive))["CLEAN_SKILLS"]
				if !exported || env != set {
					t.Fatalf("%s cell CLEAN_SKILLS = %q (exported=%v), want %q", pair.Harness, env, exported, set)
				}
				for _, task := range pair.Tasks {
					if task.Spec.Values["CLEAN_SKILLS"] != set {
						t.Fatalf(
							"task %s CLEAN_SKILLS = %q, want %q",
							task.Metadata.Name,
							task.Spec.Values["CLEAN_SKILLS"],
							set,
						)
					}
				}
			}
		})
	}
}

// The script harness installs no skills, so its blueprint has no CLEAN_SKILLS.
func TestCleanSkillsSkipsScript(t *testing.T) {
	cfg, opts, _ := scriptFixture(t, []config.Harness{scriptSelection()}, tickerSelection())
	result, err := compose.Compose(cfg, scriptTeam(cfg), opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range result.Pairs {
		for _, p := range pair.Blueprint.Spec.Parameters {
			if p.Name == "CLEAN_SKILLS" {
				t.Fatalf("%s blueprint declares CLEAN_SKILLS", pair.Harness)
			}
		}
	}
}

func TestCleanSkillsRefusesOtherValues(t *testing.T) {
	for _, value := range []string{"yes", "TRUE", "0"} {
		cfg, opts := fixture(t)
		cfg.Spec.Parameters = map[string]string{"CLEAN_SKILLS": value}
		if err := config.Validate(cfg); err == nil ||
			!strings.Contains(err.Error(), "CLEAN_SKILLS must be true or false") {
			t.Fatalf("Validate(CLEAN_SKILLS=%q) = %v", value, err)
		}
		if _, err := compose.Compose(cfg, selectedTeam(cfg), opts); err == nil ||
			!strings.Contains(err.Error(), "CLEAN_SKILLS") {
			t.Fatalf("Compose(CLEAN_SKILLS=%q) = %v", value, err)
		}
	}
}
