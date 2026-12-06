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

// PurgeSpace performs comprehensive cleanup of a space, including CNI resources and orphaned containers.
func (r *Exec) PurgeSpace(space intmodel.Space) error {
	realmName, spaceName, err := requireSpaceNames(space)
	if err != nil {
		return err
	}

	// First, perform standard delete
	if err = r.DeleteSpace(space); err != nil {
		r.logger.WarnContext(r.ctx, "delete failed, continuing with purge", "error", err)
	}

	// Get space via internal model to ensure metadata accuracy, falling back
	// to the provided space when its metadata is gone.
	spaceForOps, err := getForPurge(r.GetSpace, space, errdefs.ErrSpaceNotFound, errdefs.ErrGetSpace)
	if err != nil {
		return err
	}

	// Recover the bridge and its egress chain even when metadata or the
	// conflist is already gone (DeleteSpace skips both for a missing space).
	networkName, err := naming.BuildSpaceNetworkName(realmName, spaceName)
	if err != nil {
		return err
	}
	confPath, err := fs.SpaceNetworkConfigPath(r.opts.RunPath, realmName, spaceName)
	if err != nil {
		return err
	}
	r.removeSpaceEgressPolicyByName(realmName, spaceName)
	if teardownErr := r.teardownSpaceCNI(networkName, confPath); teardownErr != nil {
		return teardownErr
	}
	_ = r.purgeCNIForNetwork(networkName)

	r.purgeScopeResources(scopePurge{
		kind:      "space",
		realmName: spaceForOps.Spec.RealmName,
		network:   func() (string, bool) { return networkName, true },
		idPrefix: func() (string, error) {
			return naming.BuildSpaceContainerdIDPrefix(spaceForOps.Metadata.Name)
		},
		cgroupGroup: ctr.DefaultSpaceSpec(spaceForOps).Group,
		metadataDir: fs.SpaceMetadataDir(r.opts.RunPath, spaceForOps.Spec.RealmName, spaceForOps.Metadata.Name),
		depth:       fs.SpaceDepth,
	})
	return nil
}
