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

package compose

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/eminwux/kukeon/internal/errdefs"
	model "github.com/eminwux/kukeon/pkg/api/model/kuketeams"
	"github.com/eminwux/kukeon/pkg/api/version"
	"github.com/eminwux/kukeon/pkg/team/config"
)

// RoleHarnesses is one role entry of a team and the harnesses it composes
// with (issue #1733).
type RoleHarnesses struct {
	// Role is the team's role entry.
	Role config.Role
	// Harnesses are the names the entry selects, in selection order.
	Harnesses []string
	// Definitions are the definitions the role gives for selected harnesses,
	// by name. A harness kuke ships has none.
	Definitions map[string]model.HarnessDefinition
}

// SelectHarnesses reads the role.yaml of every role entry of effective from
// sources and lists the harnesses each entry selects: the entry's own list
// (harnesses, or the harness shorthand), each of which the role must declare,
// else the team's effective list intersected with what the role declares. A
// harness the role declares but the entry does not select is not read. Task
// overrides are checked against the entry's selected list.
func SelectHarnesses(effective config.Defaults, sources map[string]fs.FS) ([]RoleHarnesses, error) {
	out := make([]RoleHarnesses, 0, len(effective.Roles))
	for _, entry := range effective.Roles {
		if !config.ValidName(entry.Name) {
			return nil, errors.New("role: invalid selection name")
		}
		rfs := sources[entry.Source]
		if rfs == nil {
			return nil, fmt.Errorf("compose %s: missing materialized role source %q", entry.Name, entry.Source)
		}
		role, err := readRole(rfs, entry.Path)
		if err != nil {
			return nil, fmt.Errorf("compose %s: %w", entry.Name, err)
		}
		selected := RoleHarnesses{Role: entry}
		if picks := entry.Picks(); picks != nil {
			for _, name := range picks {
				if _, ok := role.Spec.Harnesses[name]; !ok {
					return nil, fmt.Errorf("compose %s/%s: %w: role %s does not declare harness %s",
						entry.Name, name, errHarnessNotDeclared, entry.Name, name)
				}
			}
			selected.Harnesses = slices.Clone(picks)
		} else {
			for _, h := range effective.Harnesses {
				if _, ok := role.Spec.Harnesses[h.Name]; ok {
					selected.Harnesses = append(selected.Harnesses, h.Name)
				}
			}
		}
		if len(selected.Harnesses) == 0 {
			return nil, fmt.Errorf("compose %s: role %q declares none of the team's harnesses", entry.Name, entry.Name)
		}
		if err = checkTaskHarnesses(entry, selected.Harnesses, effective.Harnesses); err != nil {
			return nil, err
		}
		for _, name := range selected.Harnesses {
			if def := role.Spec.Harnesses[name].Definition; def != nil {
				if selected.Definitions == nil {
					selected.Definitions = map[string]model.HarnessDefinition{}
				}
				selected.Definitions[name] = *def
			}
		}
		out = append(out, selected)
	}
	return out, nil
}

// readRole reads and checks the role.yaml in dir of source.
func readRole(source fs.FS, dir string) (*model.Role, error) {
	var role model.Role
	if err := load(source, path.Join(dir, "role.yaml"), &role); err != nil {
		return nil, err
	}
	if version.Check(role.APIVersion) != nil || role.Kind != "Role" || !config.ValidName(role.Metadata.Name) {
		return nil, errors.New("role.yaml: require v1beta1 Role and valid metadata.name")
	}
	for _, name := range slices.Sorted(maps.Keys(role.Spec.Harnesses)) {
		if def := role.Spec.Harnesses[name].Definition; def != nil {
			if err := checkDefinition(name, *def); err != nil {
				return nil, fmt.Errorf("role.yaml: %w", err)
			}
		}
	}
	return &role, nil
}

// checkDefinition checks a role's harness definition when the role is read:
// source names a stored Source, never a URL, and path is a source-relative
// directory.
func checkDefinition(name string, def model.HarnessDefinition) error {
	field := "spec.harnesses." + name + ".definition"
	if def.Source != "" && !config.ValidName(def.Source) {
		if strings.Contains(def.Source, ":") || strings.Contains(def.Source, "/") ||
			strings.Contains(def.Source, "@") {
			return fmt.Errorf("%s.source: %q is a URL; name a Source stored with kuke create source, "+
				"or leave source out for the role's own source", field, def.Source)
		}
		return fmt.Errorf("%s.source: invalid source name %q", field, def.Source)
	}
	if def.Path == "" || !fs.ValidPath(def.Path) || def.Path == "." {
		return fmt.Errorf("%s.path: require a source-relative directory", field)
	}
	return nil
}

// NoDefinition is the error for a harness a role declares with no
// definition that is not installed: it names the role, the harness and the
// installed ones, and says a harness kuke does not ship needs a definition.
func NoDefinition(role, harness string, installed []string) error {
	list := "none"
	if len(installed) > 0 {
		list = strings.Join(installed, ", ")
	}
	return fmt.Errorf("%w: role %s declares harness %q, which is not installed (installed: %s) and which "+
		"the role gives no definition; kuke team init installs the harnesses kuke ships, and the role must "+
		"add definition: { source, path } to spec.harnesses.%s for one it does not",
		errdefs.ErrHarnessNotInstalled, role, harness, list, harness)
}

// checkSelected fails when a harness a role entry selects has no installed
// Blueprint, naming the role, and when a harness of the team's list that no
// role selects is not installed, as a team names only installed harnesses.
func checkSelected(
	selections []RoleHarnesses, harnesses []config.Harness, installed map[string]Installed,
) error {
	selected := map[string]bool{}
	for _, s := range selections {
		for _, name := range s.Harnesses {
			selected[name] = true
			if got, ok := installed[name]; ok && got.Blueprint != nil {
				continue
			}
			if _, defined := s.Definitions[name]; !defined {
				return NoDefinition(s.Role.Name, name, slices.Sorted(maps.Keys(installed)))
			}
			return NotInstalled(name, slices.Sorted(maps.Keys(installed)))
		}
	}
	var unselected []config.Harness
	for _, h := range harnesses {
		if !selected[h.Name] {
			unselected = append(unselected, h)
		}
	}
	return checkInstalled(unselected, installed)
}
