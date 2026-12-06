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

// PurgeStackResult reports what was purged during stack purging.
type PurgeStackResult struct {
	PurgeOutcome

	Stack intmodel.Stack
}

// PurgeStack purges a stack with comprehensive cleanup. If cascade is true, purges all cells first.
// If force is true, skips validation of child resources.
func (b *Exec) PurgeStack(stack intmodel.Stack, force, cascade bool) (PurgeStackResult, error) {
	var result PurgeStackResult

	realmName, spaceName, name, err := stackNames(stack)
	if err != nil {
		return result, err
	}

	internalStack, err := b.runner.GetStack(stack)
	if err != nil {
		if errors.Is(err, errdefs.ErrStackNotFound) {
			return result, fmt.Errorf("stack %q not found in realm %q, space %q", name, realmName, spaceName)
		}
		return result, err
	}
	result.Stack = internalStack

	// A failure is returned alongside the partial result (matching PurgeRealm)
	// so the CLI exits non-zero instead of printing a success verdict for a
	// stack that is still present.
	result.PurgeOutcome, err = purgeScope(b.cellsOf(realmName, spaceName, name), force, cascade, true,
		func() error { return b.purgeStackCascade(internalStack, force, cascade) },
		[]string{"metadata", "cgroup"},
		[]string{"cni-resources", "orphaned-containers", "all-metadata"})
	return result, err
}

// purgeStackCascade purges the stack's cells when cascade is set, deletes the
// stack, then runs the runner's comprehensive purge.
func (b *Exec) purgeStackCascade(stack intmodel.Stack, force, cascade bool) error {
	cells := b.cellsOf(stack.Spec.RealmName, stack.Spec.SpaceName, stack.Metadata.Name)
	return cells.cascade(verbPurge, force, cascade,
		// Cells don't cascade, so pass cascade=false.
		func(cell intmodel.Cell) error { return b.purgeCellCascade(cell, force, false) },
		func() error {
			if err := b.deleteStackCascade(stack, force, cascade); err != nil {
				return fmt.Errorf("failed to delete stack: %w", err)
			}
			return b.runner.PurgeStack(stack)
		})
}
