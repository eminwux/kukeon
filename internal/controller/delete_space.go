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

// DeleteSpaceResult reports what was deleted during space deletion.
type DeleteSpaceResult struct {
	SpaceName string
	RealmName string
	Space     intmodel.Space

	MetadataDeleted   bool
	CgroupDeleted     bool
	CNINetworkDeleted bool

	Deleted []string // Resources that were deleted (metadata, cgroup, network, cascaded resources)
}

// DeleteSpace deletes a space. If cascade is true, deletes all stacks first.
// If force is true, skips validation of child resources.
func (b *Exec) DeleteSpace(space intmodel.Space, force, cascade bool) (DeleteSpaceResult, error) {
	var res DeleteSpaceResult

	realmName, name, err := spaceNames(space)
	if err != nil {
		return res, err
	}

	internalSpace, err := b.runner.GetSpace(space)
	if err != nil {
		if errors.Is(err, errdefs.ErrSpaceNotFound) {
			return res, fmt.Errorf("space %q not found in realm %q", name, realmName)
		}
		return res, err
	}

	res = DeleteSpaceResult{
		SpaceName: name,
		RealmName: realmName,
		Space:     internalSpace,
	}

	// The private cascade method deletes the stacks and the space itself.
	res.Deleted, err = deleteScope(b.stacksOf(realmName, name), cascade,
		func() error { return b.deleteSpaceCascade(internalSpace, force, cascade) },
		errdefs.ErrDeleteSpace, "metadata", "cgroup", "network")
	if err != nil {
		return res, err
	}

	res.MetadataDeleted = true
	res.CgroupDeleted = true
	res.CNINetworkDeleted = true
	return res, nil
}

// deleteSpaceCascade deletes the space's stacks when cascade is set, then the
// space itself through the runner.
func (b *Exec) deleteSpaceCascade(space intmodel.Space, force, cascade bool) error {
	return b.stacksOf(space.Spec.RealmName, space.Metadata.Name).cascade(verbDelete, force, cascade,
		func(stack intmodel.Stack) error { return b.deleteStackCascade(stack, force, cascade) },
		func() error { return b.runner.DeleteSpace(space) })
}
