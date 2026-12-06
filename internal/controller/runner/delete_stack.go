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
	"os"
	"sort"
	"strings"

	"github.com/eminwux/kukeon/internal/ctr"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
	"github.com/eminwux/kukeon/internal/util/naming"
)

func (r *Exec) DeleteStack(stack intmodel.Stack) error {
	if err := requireStackNames(stack); err != nil {
		return err
	}

	// Get the stack document
	internalStack, found, err := getForDelete(r, r.GetStack, stack, errdefs.ErrStackNotFound, errdefs.ErrGetStack)
	if err != nil || !found {
		// Idempotent: a stack that doesn't exist is considered deleted
		return err
	}

	// Get realm and space for namespace and network access, then find the
	// stack's own containers by containerd ID prefix and purge CNI for each.
	internalRealm, realmErr := r.realmByName(internalStack.Spec.RealmName)
	if realmErr == nil {
		internalSpace, spaceErr := r.spaceByName(internalStack.Spec.RealmName, internalStack.Spec.SpaceName)
		if spaceErr == nil {
			networkName, _ := r.getSpaceNetworkName(internalSpace)
			prefix, prefixErr := naming.BuildStackContainerdIDPrefix(
				internalStack.Spec.SpaceName, internalStack.Metadata.Name)
			if prefixErr == nil {
				r.purgeContainersCNI(internalRealm.Spec.Namespace, prefix, networkName)
			}
		}
	}

	// Delete stack cgroup
	// Use the stored CgroupPath from stack status (includes full hierarchy path)
	// instead of rebuilding from DefaultStackSpec which only has the relative path
	cgroupGroup, err := r.deleteScopeCgroup(internalStack.Status.CgroupPath, ctr.DefaultStackSpec(internalStack).Group)
	if err != nil {
		r.logger.WarnContext(r.ctx, "failed to delete stack cgroup", "cgroup", cgroupGroup, "error", err)
		// Continue with metadata deletion
	}

	// Refuse to remove the stack while cell subdirectories survive under the
	// stack metadata dir. ListCells silently skips a cell whose _metadata.json
	// is missing or unreadable (controller/runner/get.go), so the cascade
	// loop in controller.deleteStackCascade can complete with zero handled
	// cells while a partial cell subdir remains on disk. Removing the
	// stack's own metadata here would orphan that subdir behind a stack the
	// operator can no longer list — the failure surfaced as residue under
	// /opt/kukeon/data/<realm>/<space>/<stack>/ after `kuke del stack
	// --cascade` exited 0. Issue #905.
	metadataRunPath := fs.StackMetadataDir(
		r.opts.RunPath,
		internalStack.Spec.RealmName,
		internalStack.Spec.SpaceName,
		internalStack.Metadata.Name,
	)
	residue, residueErr := scanStackDirCellResidue(metadataRunPath)
	if residueErr != nil {
		return fmt.Errorf("%w: scan stack dir %q: %w", errdefs.ErrDeleteStack, metadataRunPath, residueErr)
	}
	// Container files a deleted cell left outside its own directory (issue
	// #1851) are removed here, so they cannot block this delete or an
	// uninstall. Without the realm's namespace nothing is removed.
	residue, residueErr = r.removeStackStrayCellDirs(
		internalStack, internalRealm.Spec.Namespace, metadataRunPath, residue)
	if residueErr != nil {
		return fmt.Errorf("%w: %w", errdefs.ErrDeleteStack, residueErr)
	}
	if len(residue) > 0 {
		return fmt.Errorf(
			"%w: cell subdirectory residue under %s — cascade did not remove %s; inspect and remove by hand before re-running",
			errdefs.ErrDeleteStack,
			metadataRunPath,
			strings.Join(residue, ", "),
		)
	}

	// Delete stack metadata file
	metadataFilePath := fs.StackMetadataPath(
		r.opts.RunPath,
		internalStack.Spec.RealmName,
		internalStack.Spec.SpaceName,
		internalStack.Metadata.Name,
	)
	if err = r.deleteScopeMetadata("stack", metadataFilePath, errdefs.ErrDeleteStack); err != nil {
		return err
	}

	// Remove the now-residue-free stack metadata directory. metadata.DeleteMetadata
	// above removes the dir when empty, so this typically no-ops; surface any
	// error so the half-deleted state (_metadata.json gone, dir surviving)
	// reported in issue #905 can never again be silently swallowed. The
	// reclaim honors stack-scoped volumes' reclaimPolicy (#1237): default-policy
	// volumes go with the stack, a Retain volume survives at its coordinates.
	if err = r.reclaimScopeMetadata(metadataRunPath, fs.StackDepth); err != nil {
		return fmt.Errorf("%w: failed to remove stack directory %s: %w", errdefs.ErrDeleteStack, metadataRunPath, err)
	}

	return nil
}

// scanStackDirCellResidue returns the names of any entries under stackDir
// that look like surviving cells — anything that isn't one of the stack's
// own kukeon entries (its metadata file and lock sidecar, its per-scope
// resource directories; see fs.IsKukeonEntry). The names are sorted for
// stable error messages. A missing stackDir returns nil, nil.
func scanStackDirCellResidue(stackDir string) ([]string, error) {
	entries, err := os.ReadDir(stackDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var residue []string
	for _, entry := range entries {
		if fs.IsKukeonEntry(entry.Name()) {
			continue
		}
		residue = append(residue, entry.Name())
	}
	sort.Strings(residue)
	return residue, nil
}
