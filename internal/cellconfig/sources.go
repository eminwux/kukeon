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

package cellconfig

import (
	"fmt"
	"path"
	"strings"

	"github.com/eminwux/kukeon/internal/apischeme"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/util/naming"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/config"
)

// RoleSourceDirParameter is the blueprint parameter a harness reads its role
// from. When a blueprint with a sources list declares it, its value must lie
// inside the target of one of the Config's sources (issue #1910).
const RoleSourceDirParameter = "ROLE_SOURCE_DIR"

// ValidateSources checks the parts of a Config's spec.sources that need no
// blueprint (issue #1910): every entry has a name that is one path segment, a
// url, at most one of branch and ref, a well-formed git identity, and a name
// no other entry has. Each error names the entry. The checks that need the
// blueprint's sources root (targets) are SourceRepos'.
func ValidateSources(sources []v1beta1.CellConfigSource) error {
	names := make(map[string]bool, len(sources))
	for i, src := range sources {
		name := strings.TrimSpace(src.Name)
		if name == "" {
			return fmt.Errorf("%w: spec.sources[%d]: name is required", errdefs.ErrConfigSource, i)
		}
		if !naming.IsValidName(name) {
			return fmt.Errorf("%w: spec.sources[%d] %q: name must be one path segment (%s)",
				errdefs.ErrConfigSource, i, name, naming.NamePattern)
		}
		if names[name] {
			return fmt.Errorf("%w: spec.sources[%d] %q: duplicate name", errdefs.ErrConfigSource, i, name)
		}
		names[name] = true
		if strings.TrimSpace(src.URL) == "" {
			return fmt.Errorf("%w: spec.sources[%d] %q: url is required", errdefs.ErrConfigSource, i, name)
		}
		if strings.TrimSpace(src.Branch) != "" && strings.TrimSpace(src.Ref) != "" {
			return fmt.Errorf(
				"%w: spec.sources[%d] %q: %w",
				errdefs.ErrConfigSource,
				i,
				name,
				errdefs.ErrRepoBranchRefMutex,
			)
		}
		if !config.ValidTransport(src.Transport) {
			return fmt.Errorf("%w: spec.sources[%d] %q: %w (transport %q)",
				errdefs.ErrConfigSource, i, name, errdefs.ErrRepoTransportInvalid, src.Transport)
		}
		if err := apischeme.ValidateRepoGit(src.Git); err != nil {
			return fmt.Errorf("%w: spec.sources[%d] %q: %w", errdefs.ErrConfigSource, i, name, err)
		}
	}
	return nil
}

// SourceTarget resolves where one source is cloned under root: <root>/<name>
// without a target, the target joined to root when it is relative, and the
// target itself when it is absolute. The result must lie strictly inside
// root.
func SourceTarget(root string, src v1beta1.CellConfigSource) (string, error) {
	root = path.Clean(strings.TrimSpace(root))
	name := strings.TrimSpace(src.Name)
	target := strings.TrimSpace(src.Target)
	switch {
	case target == "":
		target = path.Join(root, name)
	case path.IsAbs(target):
		target = path.Clean(target)
	default:
		target = path.Join(root, target)
	}
	if !strictlyInside(target, root) {
		return "", fmt.Errorf("%w: spec.sources %q: target %q is outside the sources root %q",
			errdefs.ErrConfigSource, name, target, root)
	}
	return target, nil
}

// SourceRepos turns a Config's spec.sources into the repos a container with
// the given sources root clones, in the Config's order (issue #1910). It
// refuses an entry ValidateSources refuses, a target outside the root, and two
// entries with the same target. An entry with the name of one of the
// container's own repos (taken) is refused too: the repo status could not tell
// the two apart.
func SourceRepos(
	root string, sources []v1beta1.CellConfigSource, taken []v1beta1.ContainerRepo,
) ([]v1beta1.ContainerRepo, error) {
	if err := ValidateSources(sources); err != nil {
		return nil, err
	}
	if !path.IsAbs(strings.TrimSpace(root)) {
		return nil, fmt.Errorf("%w (root %q)", errdefs.ErrBlueprintSourcesRoot, root)
	}
	reserved := make(map[string]bool, len(taken))
	for _, r := range taken {
		reserved[strings.TrimSpace(r.Name)] = true
	}
	targets := make(map[string]string, len(sources))
	repos := make([]v1beta1.ContainerRepo, 0, len(sources))
	for _, src := range sources {
		name := strings.TrimSpace(src.Name)
		if reserved[name] {
			return nil, fmt.Errorf("%w: spec.sources %q: the blueprint already declares a repo with this name",
				errdefs.ErrConfigSource, name)
		}
		target, err := SourceTarget(root, src)
		if err != nil {
			return nil, err
		}
		if other, dup := targets[target]; dup {
			return nil, fmt.Errorf("%w: spec.sources %q: target %q is also the target of %q",
				errdefs.ErrConfigSource, name, target, other)
		}
		targets[target] = name
		repos = append(repos, v1beta1.ContainerRepo{
			Name:      name,
			Target:    target,
			URL:       strings.TrimSpace(src.URL),
			Branch:    strings.TrimSpace(src.Branch),
			Ref:       strings.TrimSpace(src.Ref),
			Required:  src.Required,
			Git:       src.Git,
			Transport: src.Transport,
		})
	}
	return repos, nil
}

// HasSourcesList reports whether any container of the blueprint declares a
// sources list.
func HasSourcesList(bp v1beta1.CellBlueprintDoc) bool {
	for _, c := range bp.Spec.Cell.Containers {
		if c.Sources != nil {
			return true
		}
	}
	return false
}

// validateSourcesAgainst is ValidateSlotFill's sources gate (issue #1910). A
// Config with spec.sources needs a blueprint with a sources list. With one,
// every container's list is checked as SourceRepos would place it, and
// ROLE_SOURCE_DIR, when the blueprint declares it, must lie inside one entry's
// target. A root or ROLE_SOURCE_DIR still holding a ${PARAM} is left to
// materialization, which checks them again once they are resolved.
func validateSourcesAgainst(cfg v1beta1.CellConfigDoc, bp v1beta1.CellBlueprintDoc) error {
	if !HasSourcesList(bp) {
		if len(cfg.Spec.Sources) > 0 {
			return fmt.Errorf("%w: blueprint %q", errdefs.ErrConfigSourcesUndeclared, bp.Metadata.Name)
		}
		return nil
	}
	if err := ValidateSources(cfg.Spec.Sources); err != nil {
		return err
	}
	var repos []v1beta1.ContainerRepo
	for _, c := range bp.Spec.Cell.Containers {
		if c.Sources == nil || unresolved(c.Sources.Root) {
			continue
		}
		placed, err := SourceRepos(c.Sources.Root, cfg.Spec.Sources, c.Repos)
		if err != nil {
			return fmt.Errorf("container %q: %w", c.ID, err)
		}
		repos = append(repos, placed...)
	}
	if len(repos) == 0 && len(cfg.Spec.Sources) > 0 {
		return nil // every root is still a ${PARAM}
	}
	return CheckRoleSourceDir(bp, cfg.Spec.Values, repos)
}

// CheckRoleSourceDir refuses a ROLE_SOURCE_DIR that no source clones (issue
// #1910). It applies only when the blueprint declares a sources list and the
// ROLE_SOURCE_DIR parameter; the value is the Config's, else the parameter's
// default. A value still holding a ${PARAM} is not judged.
func CheckRoleSourceDir(bp v1beta1.CellBlueprintDoc, values map[string]string, repos []v1beta1.ContainerRepo) error {
	if !HasSourcesList(bp) {
		return nil
	}
	param, declared := declaredParameter(bp, RoleSourceDirParameter)
	if !declared {
		return nil
	}
	value, set := values[RoleSourceDirParameter]
	if !set && param.Default != nil {
		value, set = *param.Default, true
	}
	value = strings.TrimSpace(value)
	if !set || value == "" || unresolved(value) {
		return nil
	}
	dir := path.Clean(value)
	for _, r := range repos {
		target := path.Clean(r.Target)
		if dir == target || strictlyInside(dir, target) {
			return nil
		}
	}
	return fmt.Errorf("%w: blueprint %q parameter %s is %q",
		errdefs.ErrConfigRoleSourceDir, bp.Metadata.Name, RoleSourceDirParameter, value)
}

// declaredParameter finds a parameter the blueprint declares at the top level
// or in any of its components or component modes.
func declaredParameter(bp v1beta1.CellBlueprintDoc, name string) (v1beta1.CellBlueprintParameter, bool) {
	for _, p := range bp.Spec.Parameters {
		if p.Name == name {
			return p, true
		}
	}
	for _, c := range bp.Spec.Components {
		for _, p := range c.Parameters {
			if p.Name == name {
				return p, true
			}
		}
		for _, mode := range c.Modes {
			for _, p := range mode.Parameters {
				if p.Name == name {
					return p, true
				}
			}
		}
	}
	return v1beta1.CellBlueprintParameter{}, false
}

// strictlyInside reports whether p lies below dir (not dir itself). Both are
// clean absolute paths.
func strictlyInside(p, dir string) bool {
	if dir == "/" {
		return p != "/" && path.IsAbs(p)
	}
	return strings.HasPrefix(p, dir+"/")
}

func unresolved(value string) bool { return strings.Contains(value, "${") }
