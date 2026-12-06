// Copyright 2026 Emiliano Spinella (eminwux)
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
	"errors"
	"fmt"
	"strings"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/metadata"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
)

// The delete and purge of a realm, space and stack share the helpers below;
// each kind keeps its own steps (a space's network, a stack's cell residue,
// a realm's namespace) in its own file.

// requireSpaceNames trims a space's realm name and name, requires both and
// validates them.
func requireSpaceNames(space intmodel.Space) (string, string, error) {
	spaceName := strings.TrimSpace(space.Metadata.Name)
	if spaceName == "" {
		return "", "", errdefs.ErrSpaceNameRequired
	}
	realmName := strings.TrimSpace(space.Spec.RealmName)
	if realmName == "" {
		return "", "", errdefs.ErrRealmNameRequired
	}
	if err := validateScopeNames(realmName, spaceName, "", ""); err != nil {
		return "", "", err
	}
	return realmName, spaceName, nil
}

// requireStackNames requires a stack's name, realm name and space name, and
// validates them. The stack's delete and purge read everything else from the
// stored stack, so only the check is returned.
func requireStackNames(stack intmodel.Stack) error {
	stackName := strings.TrimSpace(stack.Metadata.Name)
	if stackName == "" {
		return errdefs.ErrStackNameRequired
	}
	realmName := strings.TrimSpace(stack.Spec.RealmName)
	if realmName == "" {
		return errdefs.ErrRealmNameRequired
	}
	spaceName := strings.TrimSpace(stack.Spec.SpaceName)
	if spaceName == "" {
		return errdefs.ErrSpaceNameRequired
	}
	return validateScopeNames(realmName, spaceName, stackName, "")
}

// getForDelete reads a realm, space or stack before its delete, then connects
// to containerd. A missing one counts as deleted already: found is false and
// the error nil. A read error is wrapped in errGet.
func getForDelete[T any](r *Exec, get func(T) (T, error), doc T, errNotFound, errGet error) (T, bool, error) {
	var zero T
	stored, err := get(doc)
	if err != nil {
		if errors.Is(err, errNotFound) {
			return zero, false, nil
		}
		return zero, false, fmt.Errorf("%w: %w", errGet, err)
	}
	if err = r.ensureClientConnected(); err != nil {
		return zero, false, fmt.Errorf("%w: %w", errdefs.ErrConnectContainerd, err)
	}
	return stored, true, nil
}

// getForPurge reads a realm, space or stack for its purge: the stored
// document when it exists, else doc itself, since a purge also cleans up
// after a scope whose metadata is gone. A read error other than errNotFound
// is wrapped in errGet.
func getForPurge[T any](get func(T) (T, error), doc T, errNotFound, errGet error) (T, error) {
	stored, err := get(doc)
	if err != nil {
		if errors.Is(err, errNotFound) {
			return doc, nil
		}
		return doc, fmt.Errorf("%w: %w", errGet, err)
	}
	return stored, nil
}

// realmByName reads the realm a space or stack belongs to.
func (r *Exec) realmByName(realmName string) (intmodel.Realm, error) {
	return r.GetRealm(intmodel.Realm{Metadata: intmodel.RealmMetadata{Name: realmName}})
}

// spaceByName reads the space a stack belongs to.
func (r *Exec) spaceByName(realmName, spaceName string) (intmodel.Space, error) {
	return r.GetSpace(intmodel.Space{
		Metadata: intmodel.SpaceMetadata{Name: spaceName},
		Spec:     intmodel.SpaceSpec{RealmName: realmName},
	})
}

// purgeContainersCNI purges, best-effort, the CNI state that the containers
// of a space or stack hold on networkName: the containers in namespace whose
// containerd ID starts with the scope's prefix.
func (r *Exec) purgeContainersCNI(namespace, prefix, networkName string) {
	containers, err := r.findContainersByPrefix(namespace, prefix)
	if err != nil {
		return
	}
	for _, containerID := range containers {
		netnsPath, _ := r.getContainerNetnsPath(namespace, containerID)
		_ = r.purgeCNIForContainer(containerID, netnsPath, networkName)
	}
}

// deleteScopeCgroup deletes the cgroup of a realm, space or stack. It uses
// storedPath, the full hierarchy path stored in the scope's status, and falls
// back to defaultGroup, the relative path of the default spec, for metadata
// written before the path was stored. It returns the group it deleted.
func (r *Exec) deleteScopeCgroup(storedPath, defaultGroup string) (string, error) {
	mountpoint := r.ctrClient.GetCgroupMountpoint()
	group := storedPath
	if group == "" {
		group = defaultGroup
	}
	return group, r.ctrClient.DeleteCgroup(group, mountpoint)
}

// deleteScopeMetadata deletes the metadata file of a realm, space or stack,
// wrapping a failure in errDelete.
func (r *Exec) deleteScopeMetadata(kind, path string, errDelete error) error {
	if err := metadata.DeleteMetadata(r.ctx, r.logger, path); err != nil {
		return fmt.Errorf("%w: failed to delete %s metadata: %w", errDelete, kind, err)
	}
	return nil
}

// scopePurge is the per-kind hook of purgeScopeResources: what a space or a
// stack purge removes once its standard delete has run.
type scopePurge struct {
	kind        string                 // "space" or "stack", for log messages
	realmName   string                 // realm whose namespace holds the scope's containers
	network     func() (string, bool)  // network the containers joined; false ends the purge
	idPrefix    func() (string, error) // containerd ID prefix of the scope's own containers
	cgroupGroup string                 // cgroup to force-remove
	metadataDir string                 // metadata directory to reclaim
	depth       int                    // depth of metadataDir, for the reclaim
}

// purgeScopeResources is the shared tail of a space or stack purge. All of it
// is best-effort: it purges the CNI state of the scope's containers,
// force-removes its cgroup and reclaims its metadata directory, preserving
// any reclaimPolicy: Retain volume in the subtree (step 3, #1237). Without
// the realm, or without the network the hook resolves, it stops early.
func (r *Exec) purgeScopeResources(p scopePurge) {
	internalRealm, err := r.realmByName(p.realmName)
	if err != nil {
		r.logger.WarnContext(r.ctx, "failed to get realm for purge", "error", err)
		return
	}
	networkName, ok := p.network()
	if !ok {
		return
	}

	if r.ensureClientConnected() == nil {
		if prefix, prefixErr := p.idPrefix(); prefixErr == nil {
			r.purgeContainersCNI(internalRealm.Spec.Namespace, prefix, networkName)
		}
	}

	if r.ctrClient != nil {
		_ = r.ctrClient.DeleteCgroup(p.cgroupGroup, r.ctrClient.GetCgroupMountpoint())
	}

	if reclaimErr := r.reclaimScopeMetadata(p.metadataDir, p.depth); reclaimErr != nil {
		r.logger.WarnContext(r.ctx, "selective scope reclaim failed during "+p.kind+" purge",
			"path", p.metadataDir, "error", reclaimErr)
	}
}
