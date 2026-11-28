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

package naming

import (
	"errors"
	"fmt"
	"strings"

	"github.com/eminwux/kukeon/internal/errdefs"
)

// ValidateHierarchyName rejects space, stack, cell, and container names that
// would corrupt downstream resources or escape the metadata tree, the same way
// ValidateRealmName guards realm names. The name must satisfy ScopeNamePattern
// (issues #1719, #1739). Among other things that blocks:
//
//   - "." and "..", which filepath.Join resolves out of the scope directory,
//     and any other ".", so a scope can never be named after a cgroup control
//     file ("memory.max", "cgroup.procs").
//   - "_", which collides with the containerd container-ID separator
//     ({space}_{stack}_{cell}_{container}) built by BuildContainerdID. A name
//     containing "_" produces an ambiguous ID that the inverse parser cannot
//     round-trip back to its hierarchy components.
//   - "/", which injects extra path components into the cgroup path
//     (/kukeon/{realm}/{space}/{stack}/{cell}/...).
//
// Empty / whitespace-only names are also rejected so callers have a single
// entrypoint. Callers that need to surface a "required" error per kind
// should check emptiness and return their own sentinel before invoking this.
//
// The kind argument ("space", "stack", "cell", "container") is included in
// the error message so the operator knows which input was rejected.
func ValidateHierarchyName(kind, name string) error {
	if strings.TrimSpace(kind) == "" {
		return errors.New("hierarchy kind is required")
	}
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return fmt.Errorf("%w: %s name is required", errdefs.ErrInvalidName, kind)
	}
	if !IsValidScopeName(trimmed) {
		return fmt.Errorf("%w: %s name %q %s", errdefs.ErrInvalidName, kind, trimmed, scopeNameRuleHint)
	}
	return nil
}

// ValidateName is ValidateHierarchyName for a kind that keeps the general
// NamePattern (Secret, Volume, CellConfig, CellBlueprint, Team, Source), so
// "a.b" passes. It fails with errdefs.ErrInvalidName.
func ValidateName(kind, name string) error {
	if strings.TrimSpace(kind) == "" {
		return errors.New("name kind is required")
	}
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return fmt.Errorf("%w: %s name is required", errdefs.ErrInvalidName, kind)
	}
	if !IsValidName(trimmed) {
		return fmt.Errorf("%w: %s name %q %s", errdefs.ErrInvalidName, kind, trimmed, nameRuleHint)
	}
	return nil
}

// RootContainerName is the container name reserved for a cell's root
// container (issue #1739). The root's containerd ID is
// <space>_<stack>_<cell>_root (BuildRootContainerdID), so a workload container
// named "root" would get the same ID from BuildContainerdID and its spec would
// be replaced by the root's.
const RootContainerName = "root"

// ValidateContainerName is ValidateHierarchyName("container", id) for a
// container in a user-supplied cell spec, and also rejects the reserved
// RootContainerName unless the container is the cell's root (root: true, or
// the one spec.rootContainerId names). It fails with errdefs.ErrInvalidName.
func ValidateContainerName(id string, root bool) error {
	if err := ValidateHierarchyName("container", id); err != nil {
		return err
	}
	if !root && strings.TrimSpace(id) == RootContainerName {
		return fmt.Errorf("%w: container name %q is reserved for the cell's root container",
			errdefs.ErrInvalidName, RootContainerName)
	}
	return nil
}
