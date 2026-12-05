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

package cellconfig

import (
	"fmt"
	"path"
	"strings"

	"github.com/eminwux/kukeon/internal/errdefs"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// ValidateTmpfs checks the shape of a Config's spec.tmpfs (issue #1717): every
// path is absolute and clean, every size is greater than 0, no path repeats,
// and no entry sets options. Whether the blueprint already mounts a path is
// checked against the blueprint (CheckTmpfsAgainstBlueprint) and again when a
// cell is materialized.
func ValidateTmpfs(mounts []v1beta1.ContainerTmpfsMount) error {
	seen := map[string]struct{}{}
	for i, mount := range mounts {
		p := mount.Path
		if p == "" || !path.IsAbs(p) || path.Clean(p) != p || p == "/" {
			return fmt.Errorf("%w: spec.tmpfs[%d] path %q: want an absolute, clean path other than /",
				errdefs.ErrConfigTmpfs, i, p)
		}
		if mount.SizeBytes <= 0 {
			return fmt.Errorf("%w: spec.tmpfs[%d] path %q: sizeBytes %d: want a size greater than 0",
				errdefs.ErrConfigTmpfs, i, p, mount.SizeBytes)
		}
		if len(mount.Options) > 0 {
			return fmt.Errorf("%w: spec.tmpfs[%d] path %q: options are not supported",
				errdefs.ErrConfigTmpfs, i, p)
		}
		if _, dup := seen[p]; dup {
			return fmt.Errorf("%w: spec.tmpfs lists path %q twice", errdefs.ErrConfigTmpfs, p)
		}
		seen[p] = struct{}{}
	}
	return nil
}

// CheckTmpfsAgainstBlueprint refuses a spec.tmpfs path the attachable
// container of bp already mounts, as a volume or a tmpfs (issue #1717). bp is
// the blueprint flattened with the Config's enabled components, so a mount an
// enabled component adds counts and one a disabled component would add does
// not. The attachable container is picked as ResolveAttachableContainerIndex
// picks it in the materialized cell.
func CheckTmpfsAgainstBlueprint(mounts []v1beta1.ContainerTmpfsMount, bp v1beta1.CellBlueprintDoc) error {
	if len(mounts) == 0 {
		return nil
	}
	cell := bp.Spec.Cell
	idx := blueprintAttachableIndex(cell)
	if idx < 0 {
		return fmt.Errorf("%w: spec.tmpfs path %q: blueprint %q has no attachable container to mount it on",
			errdefs.ErrConfigTmpfs, mounts[0].Path, bp.Metadata.Name)
	}
	c := cell.Containers[idx]
	return checkTmpfsFree(mounts, c.ID, c.Volumes, c.Tmpfs)
}

// blueprintAttachableIndex mirrors ResolveAttachableContainerIndex over a
// blueprint's containers: the cell's default attach container, else the
// first attachable non-root one.
func blueprintAttachableIndex(cell v1beta1.BlueprintCellSpec) int {
	if cell.Tty != nil {
		if pref := strings.TrimSpace(cell.Tty.Default); pref != "" {
			for i, c := range cell.Containers {
				if !c.Root && c.ID == pref {
					return i
				}
			}
		}
	}
	for i, c := range cell.Containers {
		if !c.Root && c.Attachable {
			return i
		}
	}
	return -1
}

// checkTmpfsFree refuses a mount whose path the container already mounts.
// Targets are compared cleaned, as the blueprint's own component check does.
func checkTmpfsFree(
	mounts []v1beta1.ContainerTmpfsMount, container string,
	volumes []v1beta1.VolumeMount, tmpfs []v1beta1.ContainerTmpfsMount,
) error {
	taken := map[string]string{}
	for _, v := range volumes {
		taken[path.Clean(strings.TrimSpace(v.Target))] = "a volume"
	}
	for _, t := range tmpfs {
		taken[path.Clean(strings.TrimSpace(t.Path))] = "a tmpfs"
	}
	for _, mount := range mounts {
		if what, ok := taken[path.Clean(mount.Path)]; ok {
			return fmt.Errorf("%w: spec.tmpfs path %q: container %q already mounts %s there",
				errdefs.ErrConfigTmpfs, mount.Path, container, what)
		}
	}
	return nil
}

// addConfigTmpfs adds the Config's spec.tmpfs to the cell's attachable
// container and to no other (issue #1717). A Config without spec.tmpfs leaves
// the cell exactly as the blueprint renders it.
func addConfigTmpfs(spec *v1beta1.CellSpec, mounts []v1beta1.ContainerTmpfsMount) error {
	if len(mounts) == 0 {
		return nil
	}
	if err := ValidateTmpfs(mounts); err != nil {
		return err
	}
	idx := ResolveAttachableContainerIndex(*spec)
	if idx < 0 {
		return fmt.Errorf("%w: spec.tmpfs path %q: the cell has no attachable container to mount it on",
			errdefs.ErrConfigTmpfs, mounts[0].Path)
	}
	c := &spec.Containers[idx]
	if err := checkTmpfsFree(mounts, c.ID, c.Volumes, c.Tmpfs); err != nil {
		return err
	}
	out := make([]v1beta1.ContainerTmpfsMount, 0, len(c.Tmpfs)+len(mounts))
	out = append(out, c.Tmpfs...)
	for _, mount := range mounts {
		out = append(out, v1beta1.ContainerTmpfsMount{Path: mount.Path, SizeBytes: mount.SizeBytes})
	}
	c.Tmpfs = out
	return nil
}
