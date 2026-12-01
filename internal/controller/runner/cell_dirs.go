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
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/eminwux/kukeon/internal/consts"
	"github.com/eminwux/kukeon/internal/ctr"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
	"github.com/eminwux/kukeon/internal/util/naming"
)

// Before issue #1851 a cell whose spec.id differed from its name kept its
// containers' files (log, tty directory, kuketty document) in a directory
// named after the ID, beside the cell's own directory. Such a directory holds
// nothing but per-container directories. Cells created since keep everything
// under their name; the helpers below remove what older ones left.

// containerCellName returns the CellName of a container of cell, which places
// its files on the host. An existing container (existing is its persisted
// spec) keeps its own, because its files, mounts and socket link are there. A
// new one (existing is nil) uses the cell's name, whatever its manifest says.
func containerCellName(cell intmodel.Cell, existing *intmodel.ContainerSpec) string {
	if existing != nil && existing.CellName != "" {
		return existing.CellName
	}
	return strings.TrimSpace(cell.Metadata.Name)
}

// removeStrayCellDirs removes the files cell's containers kept outside its own
// directory: in directories named after its spec.id or after a container's
// CellName. It removes only the directories of cell's own containers, then
// each parent left empty, since manifests could give two cells the same
// cellId. A directory isContainerFilesDir rejects, such as another cell's, is
// left alone.
func (r *Exec) removeStrayCellDirs(cell intmodel.Cell) error {
	seen := map[string]bool{"": true, strings.TrimSpace(cell.Metadata.Name): true}
	names := []string{cell.Spec.ID}
	for i := range cell.Spec.Containers {
		names = append(names, cell.Spec.Containers[i].CellName)
	}
	var errs []error
	for _, name := range names {
		name = strings.TrimSpace(name)
		if seen[name] {
			continue
		}
		seen[name] = true
		// spec.id and cellId come from the manifest, unchecked.
		if naming.ValidateHierarchyName("cell", name) != nil {
			continue
		}
		dir := fs.CellMetadataDir(
			r.opts.RunPath, cell.Spec.RealmName, cell.Spec.SpaceName, cell.Spec.StackName, name)
		if err := r.removeStrayContainerDirs(dir, cell.Spec.Containers); err != nil {
			errs = append(errs, fmt.Errorf("remove container files in %s: %w", dir, err))
		}
	}
	return errors.Join(errs...)
}

// removeStrayContainerDirs removes the directories of containers from dir,
// then dir itself if that leaves it empty.
func (r *Exec) removeStrayContainerDirs(dir string, containers []intmodel.ContainerSpec) error {
	if err := fs.EnsureContained(fs.MetadataRoot(r.opts.RunPath), dir, fs.CellDepth); err != nil {
		return err
	}
	if only, err := isContainerFilesDir(dir); err != nil || !only {
		return err
	}
	for i := range containers {
		target := filepath.Join(dir, containers[i].ID)
		if err := fs.EnsureContained(dir, target, 1); err != nil {
			return err
		}
		if err := os.RemoveAll(target); err != nil {
			return err
		}
	}
	left, err := os.ReadDir(dir)
	if err != nil || len(left) > 0 {
		return err
	}
	return os.Remove(dir)
}

// removeStackStrayCellDirs removes the directories in residue, entries of
// stackDir that belong to no listed cell, that hold only container files, and
// returns the others. Cells deleted before issue #1851 left them behind. A
// directory stays while containerd has a container named after it, or when
// that cannot be checked: it may be all that points at a half-deleted cell
// (issue #905).
func (r *Exec) removeStackStrayCellDirs(
	stack intmodel.Stack, namespace, stackDir string, residue []string,
) ([]string, error) {
	var kept []string
	for _, name := range residue {
		dir := filepath.Join(stackDir, name)
		if !r.isStrayCellDir(stack, namespace, name, dir) {
			kept = append(kept, name)
			continue
		}
		if err := r.removeCellDir(dir); err != nil {
			return nil, fmt.Errorf("remove directory %s: %w", dir, err)
		}
		r.logger.InfoContext(r.ctx, "removed container files left by a deleted cell", "dir", dir)
	}
	return kept, nil
}

// isStrayCellDir reports whether dir, the entry name of stack's directory,
// holds only container files and no container in containerd is named after
// it.
func (r *Exec) isStrayCellDir(stack intmodel.Stack, namespace, name, dir string) bool {
	if namespace == "" || naming.ValidateHierarchyName("cell", name) != nil {
		return false
	}
	if only, err := isContainerFilesDir(dir); err != nil || !only {
		return false
	}
	prefix := fmt.Sprintf("%s_%s_%s_", stack.Spec.SpaceName, stack.Metadata.Name, name)
	live, err := r.findOrphanContainerIDs(namespace, prefix)
	if err != nil {
		r.logger.WarnContext(r.ctx, "keeping leftover directory: containers could not be listed",
			"dir", dir, "error", err)
		return false
	}
	return len(live) == 0
}

// isContainerFilesDir reports whether dir holds at least one container
// directory and nothing else, each with only the files kukeon keeps for a
// container. A cell's directory never qualifies, even one whose metadata is
// gone (issue #905): it also holds the cell's hosts and hostname files. An
// empty directory, or one with an empty or unknown entry, does not qualify
// either, so whatever put it there can be inspected. A missing dir, a file
// and a symlink are false with no error.
func isContainerFilesDir(dir string) (bool, error) {
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, nil
	}
	containers, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	for _, container := range containers {
		if !fs.IsChildScope(container) {
			return false, nil
		}
		files, readErr := os.ReadDir(filepath.Join(dir, container.Name()))
		if readErr != nil {
			return false, readErr
		}
		if len(files) == 0 {
			return false, nil
		}
		for _, file := range files {
			if !isContainerFile(file) {
				return false, nil
			}
		}
	}
	return len(containers) > 0, nil
}

// isContainerFile reports whether entry, read from a container's directory,
// is one kukeon creates there: the runtime log, the tty directory, or the
// kuketty document.
func isContainerFile(entry os.DirEntry) bool {
	switch entry.Name() {
	case consts.KukeonContainerTTYDir:
		return entry.IsDir()
	case consts.KukeonContainerLogFile, ctr.AttachableMetadataFile:
		return entry.Type().IsRegular()
	default:
		return false
	}
}
