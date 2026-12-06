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

package controller

import (
	"errors"
	"fmt"

	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
)

// PurgeSpaceResult reports what was purged during space purging.
type PurgeSpaceResult struct {
	PurgeOutcome

	Space             intmodel.Space
	CNINetworkDeleted bool // Whether the space's CNI network was deleted
}

// PurgeSpace purges a space with comprehensive cleanup. If cascade is true, purges all stacks first.
// If force is true, skips validation of child resources.
func (b *Exec) PurgeSpace(space intmodel.Space, force, cascade bool) (PurgeSpaceResult, error) {
	var result PurgeSpaceResult

	realmName, name, err := spaceNames(space)
	if err != nil {
		return result, err
	}

	internalSpace, err := b.runner.GetSpace(space)
	if err != nil {
		if errors.Is(err, errdefs.ErrSpaceNotFound) {
			return result, fmt.Errorf("space %q not found in realm %q", name, realmName)
		}
		return result, err
	}
	result.Space = internalSpace

	// A failure is returned alongside the partial result (matching PurgeRealm)
	// so the CLI exits non-zero instead of printing a success verdict for a
	// space that is still present.
	result.PurgeOutcome, err = purgeScope(b.stacksOf(realmName, name), force, cascade, true,
		func() error { return b.purgeSpaceCascade(internalSpace, force, cascade) },
		[]string{"metadata", "cgroup", "network"},
		[]string{"cni-network", "cni-cache", "orphaned-containers", "all-metadata"})
	result.CNINetworkDeleted = err == nil
	return result, err
}

// purgeSpaceCascade purges the space's stacks when cascade is set, deletes the
// space, then runs the runner's comprehensive purge.
func (b *Exec) purgeSpaceCascade(space intmodel.Space, force, cascade bool) error {
	return b.stacksOf(space.Spec.RealmName, space.Metadata.Name).cascade(verbPurge, force, cascade,
		func(stack intmodel.Stack) error { return b.purgeStackCascade(stack, force, cascade) },
		func() error {
			if err := b.deleteSpaceCascade(space, force, cascade); err != nil {
				return fmt.Errorf("failed to delete space: %w", err)
			}
			return b.runner.PurgeSpace(space)
		})
}
