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
	"strings"

	"github.com/eminwux/kukeon/internal/consts"
	"github.com/eminwux/kukeon/internal/ctr"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
	"github.com/eminwux/kukeon/internal/util/naming"
)

func (r *Exec) DeleteSpace(space intmodel.Space) error {
	realmName, spaceName, err := requireSpaceNames(space)
	if err != nil {
		return err
	}

	// Hold the space lock until the metadata is gone so a concurrent
	// EnsureSpace — in this process or another sharing the RunPath —
	// cannot re-install the egress chain removed below. Once the space is
	// gone its lock file goes with it.
	release := r.lockSpaceRemovable(realmName, spaceName)
	spaceGone := false
	defer func() { release(spaceGone) }()

	// Get the space document
	internalSpace, found, err := getForDelete(r, r.GetSpace, space, errdefs.ErrSpaceNotFound, errdefs.ErrGetSpace)
	if err != nil {
		return err
	}
	if !found {
		// Idempotent: space doesn't exist, consider it deleted
		spaceGone = true
		return nil
	}

	// Get realm to build cgroup spec and for namespace access
	realmName = internalSpace.Spec.RealmName
	if realmName == "" && internalSpace.Metadata.Labels != nil {
		if realmLabel, ok := internalSpace.Metadata.Labels[consts.KukeonRealmLabelKey]; ok &&
			strings.TrimSpace(realmLabel) != "" {
			realmName = strings.TrimSpace(realmLabel)
		}
	}

	// Get realm for namespace access, then find the space's own containers by
	// containerd ID prefix and purge CNI for each.
	internalRealm, realmErr := r.realmByName(realmName)
	if realmErr != nil {
		r.logger.WarnContext(r.ctx, "failed to get realm for CNI cleanup", "error", realmErr)
	} else if prefix, prefixErr := naming.BuildSpaceContainerdIDPrefix(internalSpace.Metadata.Name); prefixErr == nil {
		networkName, _ := r.getSpaceNetworkName(internalSpace)
		r.purgeContainersCNI(internalRealm.Spec.Namespace, prefix, networkName)
	}

	// Remove egress policy (iptables chain + dispatch) before tearing
	// down the bridge itself. Idempotent: safe when no policy was ever
	// applied.
	if policyErr := r.removeSpaceEgressPolicy(internalSpace); policyErr != nil {
		r.logger.WarnContext(r.ctx, "failed to remove space egress policy", "error", policyErr)
		// Continue teardown even if policy removal fails.
	}

	// Delete CNI network config (and the bridge link it references) and
	// perform comprehensive CNI cleanup.
	var networkName string
	networkName, err = naming.BuildSpaceNetworkName(realmName, internalSpace.Metadata.Name)
	if err != nil {
		r.logger.WarnContext(r.ctx, "failed to build network name, skipping CNI config deletion", "error", err)
	} else {
		confPath, _ := r.ResolveSpaceCNIConfigPath(realmName, internalSpace.Metadata.Name)
		// Preserve metadata and subnet ownership if bridge deletion fails.
		if teardownErr := r.teardownSpaceCNI(networkName, confPath); teardownErr != nil {
			return fmt.Errorf("%w: %w", errdefs.ErrDeleteSpace, teardownErr)
		}
		// Perform comprehensive CNI network cleanup (IPAM, cache entries, network directory)
		_ = r.purgeCNIForNetwork(networkName)
	}

	// Release the subnet allocation so the /24 becomes available for the
	// next space create. Best-effort: a leftover _network.json blocks future
	// reuse but does not break the running daemon, so log and continue.
	if relErr := r.subnetAllocator.Release(realmName, internalSpace.Metadata.Name); relErr != nil {
		r.logger.WarnContext(r.ctx, "failed to release space subnet allocation",
			"realm", realmName, "space", internalSpace.Metadata.Name, "error", relErr)
	}

	// Delete space cgroup
	// Use the stored CgroupPath from space status (includes full hierarchy path)
	// instead of rebuilding from DefaultSpaceSpec which only has the relative path
	cgroupGroup, err := r.deleteScopeCgroup(internalSpace.Status.CgroupPath, ctr.DefaultSpaceSpec(internalSpace).Group)
	if err != nil {
		r.logger.WarnContext(r.ctx, "failed to delete space cgroup", "cgroup", cgroupGroup, "error", err)
		// Continue with metadata deletion
	}

	// Delete space metadata file
	metadataFilePath := fs.SpaceMetadataPath(r.opts.RunPath, internalSpace.Spec.RealmName, internalSpace.Metadata.Name)
	if err = r.deleteScopeMetadata("space", metadataFilePath, errdefs.ErrDeleteSpace); err != nil {
		return err
	}

	// Remove metadata directory, preserving any reclaimPolicy: Retain volume in
	// the space subtree (#1237) — including a stack-scoped one a preceding stack
	// cascade left in place — instead of a blunt RemoveAll that would wipe it.
	metadataRunPath := fs.SpaceMetadataDir(
		r.opts.RunPath,
		internalSpace.Spec.RealmName,
		internalSpace.Metadata.Name,
	)
	_ = r.reclaimScopeMetadata(metadataRunPath, fs.SpaceDepth)

	spaceGone = true
	return nil
}
