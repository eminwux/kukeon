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
	"github.com/eminwux/kukeon/internal/ctr"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
	"github.com/eminwux/kukeon/internal/util/naming"
)

// PurgeStack performs comprehensive cleanup of a stack, including CNI resources and orphaned containers.
func (r *Exec) PurgeStack(stack intmodel.Stack) error {
	err := requireStackNames(stack)
	if err != nil {
		return err
	}

	// First, perform standard delete
	if err = r.DeleteStack(stack); err != nil {
		r.logger.WarnContext(r.ctx, "delete failed, continuing with purge", "error", err)
	}

	// Get stack via internal model to ensure metadata accuracy, falling back
	// to the provided stack when its metadata is gone.
	stackForOps, err := getForPurge(r.GetStack, stack, errdefs.ErrStackNotFound, errdefs.ErrGetStack)
	if err != nil {
		return err
	}

	r.purgeScopeResources(scopePurge{
		kind:      "stack",
		realmName: stackForOps.Spec.RealmName,
		// The stack's containers joined its space's network.
		network: func() (string, bool) {
			internalSpace, spaceErr := r.spaceByName(stackForOps.Spec.RealmName, stackForOps.Spec.SpaceName)
			if spaceErr != nil {
				r.logger.WarnContext(r.ctx, "failed to get space for purge", "error", spaceErr)
				return "", false
			}
			networkName, _ := r.getSpaceNetworkName(internalSpace)
			return networkName, true
		},
		idPrefix: func() (string, error) {
			return naming.BuildStackContainerdIDPrefix(stackForOps.Spec.SpaceName, stackForOps.Metadata.Name)
		},
		cgroupGroup: ctr.DefaultStackSpec(stackForOps).Group,
		metadataDir: fs.StackMetadataDir(
			r.opts.RunPath, stackForOps.Spec.RealmName, stackForOps.Spec.SpaceName, stackForOps.Metadata.Name),
		depth: fs.StackDepth,
	})
	return nil
}
