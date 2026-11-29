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

// spaceNetworkSeparator joins realm and space in a space network name. No
// realm or space name may contain '_' (ValidateRealmName /
// ValidateHierarchyName), so the join is unambiguous and reversible; CNI
// accepts '_' in network names.
const spaceNetworkSeparator = "_"

// BuildSpaceNetworkName constructs the canonical network name for a space:
// "<realm>_<space>". The same name keys the space's CNI conflist, its IPAM
// lease folder under /var/lib/cni/networks and its libcni cache files, all of
// which are host-wide, so it must be unique across realms.
func BuildSpaceNetworkName(realmName, spaceName string) (string, error) {
	spaceName = strings.TrimSpace(spaceName)
	if spaceName == "" {
		return "", errdefs.ErrSpaceNameRequired
	}
	realmName = strings.TrimSpace(realmName)
	if realmName == "" {
		return "", errdefs.ErrRealmNameRequired
	}
	return realmName + spaceNetworkSeparator + spaceName, nil
}

// ParseSpaceNetworkName splits a space network name built by
// BuildSpaceNetworkName back into its realm and space. It returns ok=false for
// any name that is not exactly one non-empty realm and one non-empty space
// joined by a single '_' (no '_', more than one, or an empty side).
func ParseSpaceNetworkName(name string) (string, string, bool) {
	realmName, spaceName, found := strings.Cut(name, spaceNetworkSeparator)
	if !found || realmName == "" || spaceName == "" ||
		strings.Contains(spaceName, spaceNetworkSeparator) {
		return "", "", false
	}
	return realmName, spaceName, true
}

// BuildSpaceContainerdIDPrefix returns the prefix every containerd ID of a
// space's containers starts with: "<space>_". Containerd IDs are
// "<space>_<stack>_<cell>_<container>" inside the realm's namespace, and no
// name contains '_', so the prefix matches the space's own containers and no
// sibling space's.
func BuildSpaceContainerdIDPrefix(spaceName string) (string, error) {
	spaceName = strings.TrimSpace(spaceName)
	if spaceName == "" {
		return "", errdefs.ErrSpaceNameRequired
	}
	return spaceName + "_", nil
}

// BuildStackContainerdIDPrefix returns the prefix every containerd ID of a
// stack's containers starts with: "<space>_<stack>_".
func BuildStackContainerdIDPrefix(spaceName, stackName string) (string, error) {
	spacePrefix, err := BuildSpaceContainerdIDPrefix(spaceName)
	if err != nil {
		return "", err
	}
	stackName = strings.TrimSpace(stackName)
	if stackName == "" {
		return "", errdefs.ErrStackNameRequired
	}
	return spacePrefix + stackName + "_", nil
}

// SpaceFromContainerdID returns the space segment of a containerd ID built by
// BuildContainerdID / BuildRootContainerdID, or "" when the ID has no '_'
// separator (not a kukeon cell container).
func SpaceFromContainerdID(containerdID string) string {
	spaceName, _, found := strings.Cut(containerdID, "_")
	if !found {
		return ""
	}
	return spaceName
}

// BuildRootContainerdID constructs a root container containerd ID using hierarchical format.
// Format: {spaceName}__{stackName}__{cellName}__root
// Validates that all parameters are non-empty.
func BuildRootContainerdID(spaceName, stackName, cellName string) (string, error) {
	spaceName = strings.TrimSpace(spaceName)
	stackName = strings.TrimSpace(stackName)
	cellName = strings.TrimSpace(cellName)

	if spaceName == "" {
		return "", errors.New("space name cannot be empty")
	}
	if stackName == "" {
		return "", errors.New("stack name cannot be empty")
	}
	if cellName == "" {
		return "", errors.New("cell name cannot be empty")
	}

	return fmt.Sprintf("%s_%s_%s_root", spaceName, stackName, cellName), nil
}

// BuildContainerdID constructs a container containerd ID using hierarchical format.
// Format: {spaceName}__{stackName}__{cellName}__{containerName}
// Validates that all parameters are non-empty.
func BuildContainerdID(spaceName, stackName, cellName, containerName string) (string, error) {
	spaceName = strings.TrimSpace(spaceName)
	stackName = strings.TrimSpace(stackName)
	cellName = strings.TrimSpace(cellName)
	containerName = strings.TrimSpace(containerName)

	if spaceName == "" {
		return "", errors.New("space name cannot be empty")
	}
	if stackName == "" {
		return "", errors.New("stack name cannot be empty")
	}
	if cellName == "" {
		return "", errors.New("cell name cannot be empty")
	}
	if containerName == "" {
		return "", errors.New("container name cannot be empty")
	}

	return fmt.Sprintf("%s_%s_%s_%s", spaceName, stackName, cellName, containerName), nil
}
