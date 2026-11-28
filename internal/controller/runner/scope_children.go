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

package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/eminwux/kukeon/internal/util/fs"
)

// childScopeNames returns the child-scope subdirectory names directly under
// dir, skipping kukeon's own entries (fs.IsChildScope: the metadata file, the
// per-scope resource directories, the space's network files, all starting
// with "_") so none is mistaken for a child space, stack, or cell. When want
// is non-empty it is treated as a filter: only that child is returned, and
// only if it exists as a directory. A missing dir yields no children
// (graceful, matching the list verbs' "no filter match ⇒ empty" contract).
//
// The resource-subtree walkers (ListSecrets, ListBlueprints, ListConfigs,
// ListVolumes) share this implementation. Scope names reject "_", so a want
// filter always names a child scope, never one of kukeon's entries.
func (r *Exec) childScopeNames(dir, want string) ([]string, error) {
	if strings.TrimSpace(want) != "" {
		child := filepath.Join(dir, want)
		info, err := os.Stat(child)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, nil
			}
			return nil, fmt.Errorf("failed to stat scope dir %q: %w", child, err)
		}
		if !info.IsDir() {
			return nil, nil
		}
		return []string{want}, nil
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to read scope dir %q: %w", dir, err)
	}
	var names []string
	for _, entry := range entries {
		if !fs.IsChildScope(entry) {
			continue
		}
		names = append(names, entry.Name())
	}
	return names, nil
}
