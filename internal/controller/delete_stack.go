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

// DeleteStackResult reports what was deleted during stack deletion.
type DeleteStackResult struct {
	StackName string
	RealmName string
	SpaceName string
	Stack     intmodel.Stack

	MetadataDeleted bool
	CgroupDeleted   bool

	Deleted []string // Resources that were deleted (metadata, cgroup, cascaded resources)
}

// DeleteStack deletes a stack. If cascade is true, deletes all cells first.
// If force is true, skips validation of child resources.
func (b *Exec) DeleteStack(stack intmodel.Stack, force, cascade bool) (DeleteStackResult, error) {
	var res DeleteStackResult

	realmName, spaceName, name, err := stackNames(stack)
	if err != nil {
		return res, err
	}

	internalStack, err := b.runner.GetStack(stack)
	if err != nil {
		if errors.Is(err, errdefs.ErrStackNotFound) {
			return res, fmt.Errorf("stack %q not found in realm %q, space %q", name, realmName, spaceName)
		}
		return res, err
	}

	res = DeleteStackResult{
		StackName: name,
		RealmName: realmName,
		SpaceName: spaceName,
		Stack:     internalStack,
	}

	// The private cascade method deletes the cells and the stack itself.
	res.Deleted, err = deleteScope(b.cellsOf(realmName, spaceName, name), cascade,
		func() error { return b.deleteStackCascade(internalStack, force, cascade) },
		errdefs.ErrDeleteStack, "metadata", "cgroup")
	if err != nil {
		return res, err
	}

	res.MetadataDeleted = true
	res.CgroupDeleted = true
	return res, nil
}

// deleteStackCascade deletes the stack's cells when cascade is set, then the
// stack itself through the runner.
func (b *Exec) deleteStackCascade(stack intmodel.Stack, force, cascade bool) error {
	cells := b.cellsOf(stack.Spec.RealmName, stack.Spec.SpaceName, stack.Metadata.Name)
	return cells.cascade(verbDelete, force, cascade,
		func(cell intmodel.Cell) error { return b.deleteCellInternal(cell) },
		func() error { return b.runner.DeleteStack(stack) })
}
