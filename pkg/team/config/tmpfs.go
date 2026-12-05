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
	"errors"
	"fmt"
	"math"
	"path"
	"strconv"
	"strings"
)

// ParseSize reads a tmpfs size (issue #1717): a byte count such as
// 8589934592, or a whole number followed by Ki, Mi, Gi or Ti (512Mi, 8Gi).
// The result is greater than 0.
func ParseSize(s string) (int64, error) {
	text := strings.TrimSpace(s)
	if text == "" {
		return 0, errors.New("a size is required")
	}
	units := []struct {
		suffix string
		shift  uint
	}{{"Ki", 10}, {"Mi", 20}, {"Gi", 30}, {"Ti", 40}}
	digits, shift := text, uint(0)
	for _, unit := range units {
		if before, ok := strings.CutSuffix(text, unit.suffix); ok {
			digits, shift = before, unit.shift
			break
		}
	}
	if digits == "" || strings.TrimLeft(digits, "0123456789") != "" {
		return 0, fmt.Errorf("size %q: want a byte count or a whole number of Ki, Mi, Gi or Ti", s)
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || n > math.MaxInt64>>shift {
		return 0, fmt.Errorf("size %q is too large", s)
	}
	if n == 0 {
		return 0, fmt.Errorf("size %q: want a size greater than 0", s)
	}
	return n << shift, nil
}

// validateRoleTmpfs checks the tmpfs mounts a team's role entries declare
// (issue #1717) as the document is decoded: an absolute, clean path, unique
// within the entry, and a size ParseSize reads. Whether the harness blueprint
// already mounts a path is checked when the team composes.
func validateRoleTmpfs(team *Team) error {
	for i, role := range team.Spec.Roles {
		seen := map[string]struct{}{}
		for j, mount := range role.Tmpfs {
			field := fmt.Sprintf("%sspec.roles[%d] (%s).tmpfs[%d]", teamPrefix(team), i, role.Name, j)
			p := mount.Path
			if p == "" || !path.IsAbs(p) || path.Clean(p) != p || p == "/" {
				return fmt.Errorf("%s.path: path %q: want an absolute, clean path other than /", field, p)
			}
			if _, dup := seen[p]; dup {
				return fmt.Errorf("%s.path: path %q is listed twice", field, p)
			}
			seen[p] = struct{}{}
			if _, err := ParseSize(mount.Size); err != nil {
				return fmt.Errorf("%s.size: path %q: %w", field, p, err)
			}
		}
	}
	return nil
}

// teamPrefix names the team in an error, when the document names one.
func teamPrefix(team *Team) string {
	if team.Metadata.Name == "" {
		return ""
	}
	return fmt.Sprintf("team %q: ", team.Metadata.Name)
}

// noDefaultTmpfs rejects tmpfs on a TeamDefaults role (issue #1717): a
// runtime store is a need of one project, not of every team that inherits
// the role.
func noDefaultTmpfs(d *Defaults) error {
	for i, role := range d.Roles {
		if len(role.Tmpfs) > 0 {
			return fmt.Errorf("spec.defaults.roles[%d] (%s).tmpfs: a TeamDefaults role declares no tmpfs, "+
				"as a tmpfs is a need of one project; declare it in the team's spec.roles", i, role.Name)
		}
	}
	return nil
}

// cloneRoleTmpfs copies a role entry's tmpfs list, keeping nil as nil.
func cloneRoleTmpfs(in []RoleTmpfs) []RoleTmpfs {
	if in == nil {
		return nil
	}
	return append([]RoleTmpfs{}, in...)
}
