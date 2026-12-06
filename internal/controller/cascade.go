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

package controller

import (
	"errors"
	"fmt"
	"strings"

	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
)

// The verbs of a cascade, as its error messages spell them.
const (
	verbDelete = "delete"
	verbPurge  = "purge"
)

// PurgeOutcome is the part of a realm, space or stack purge result that every
// kind reports the same way.
type PurgeOutcome struct {
	MetadataDeleted bool     // Whether the metadata was deleted
	CgroupDeleted   bool     // Whether the cgroup was deleted
	PurgeSucceeded  bool     // Whether comprehensive purge succeeded
	Force           bool     // Force flag that was used
	Cascade         bool     // Cascade flag that was used
	Deleted         []string // Resources that were deleted (standard cleanup)
	Purged          []string // Additional resources purged (CNI, orphaned containers, etc.)
}

// scopeChildren is the per-kind hook of the cascade a realm, space or stack
// delete or purge runs over its children: the parent's kind and name, the
// children's kind, and how to list and name them.
type scopeChildren[C any] struct {
	parentKind string
	parentName string
	kind       string
	list       func() ([]C, error)
	name       func(C) string
}

// spacesOf returns the children of a realm: its spaces.
func (b *Exec) spacesOf(realmName string) scopeChildren[intmodel.Space] {
	realmName = strings.TrimSpace(realmName)
	return scopeChildren[intmodel.Space]{
		parentKind: "realm",
		parentName: realmName,
		kind:       "space",
		list:       func() ([]intmodel.Space, error) { return b.runner.ListSpaces(realmName) },
		name:       func(space intmodel.Space) string { return space.Metadata.Name },
	}
}

// stacksOf returns the children of a space: its stacks.
func (b *Exec) stacksOf(realmName, spaceName string) scopeChildren[intmodel.Stack] {
	realmName, spaceName = strings.TrimSpace(realmName), strings.TrimSpace(spaceName)
	return scopeChildren[intmodel.Stack]{
		parentKind: "space",
		parentName: spaceName,
		kind:       "stack",
		list:       func() ([]intmodel.Stack, error) { return b.runner.ListStacks(realmName, spaceName) },
		name:       func(stack intmodel.Stack) string { return stack.Metadata.Name },
	}
}

// cellsOf returns the children of a stack: its cells.
func (b *Exec) cellsOf(realmName, spaceName, stackName string) scopeChildren[intmodel.Cell] {
	realmName, spaceName = strings.TrimSpace(realmName), strings.TrimSpace(spaceName)
	stackName = strings.TrimSpace(stackName)
	return scopeChildren[intmodel.Cell]{
		parentKind: "stack",
		parentName: stackName,
		kind:       "cell",
		list:       func() ([]intmodel.Cell, error) { return b.runner.ListCells(realmName, spaceName, stackName) },
		name:       func(cell intmodel.Cell) string { return cell.Metadata.Name },
	}
}

// cascade lists the children, applies each to every child when cascade is
// set, then removes the parent itself with self. Without cascade it refuses a
// parent that still has children, unless force skips that check. verb names
// the operation in the error messages.
func (c scopeChildren[C]) cascade(verb string, force, cascade bool, each func(C) error, self func() error) error {
	if cascade || !force {
		children, err := c.list()
		if err != nil {
			return fmt.Errorf("failed to list %ss: %w", c.kind, err)
		}
		if !cascade && len(children) > 0 {
			return fmt.Errorf("%w: %s %q has %d %s(s). Use --cascade to %s them or --force to skip validation",
				errdefs.ErrResourceHasDependencies, c.parentKind, c.parentName, len(children), c.kind, verb)
		}
		for _, child := range children {
			if err = each(child); err != nil {
				return fmt.Errorf("failed to %s %s %q: %w", verb, c.kind, c.name(child), err)
			}
		}
	}
	return self()
}

// names returns "<kind>:<name>" for every child a cascade will remove, listed
// before the removal so the result can report them. Without cascade it is
// empty.
func (c scopeChildren[C]) names(cascade bool) ([]string, error) {
	names := []string{}
	if !cascade {
		return names, nil
	}
	children, err := c.list()
	if err != nil {
		return names, fmt.Errorf("failed to list %ss: %w", c.kind, err)
	}
	for _, child := range children {
		names = append(names, c.kind+":"+c.name(child))
	}
	return names, nil
}

// deleteScope runs the shared body of a realm, space or stack delete: it
// records the children a cascade will delete, runs del and wraps its error in
// errDelete. On success it returns the children followed by deleted.
func deleteScope[C any](
	children scopeChildren[C],
	cascade bool,
	del func() error,
	errDelete error,
	deleted ...string,
) ([]string, error) {
	names, err := children.names(cascade)
	if err != nil {
		return names, err
	}
	if err = del(); err != nil {
		return names, fmt.Errorf("%w: %w", errDelete, err)
	}
	return append(names, deleted...), nil
}

// purgeScope runs the shared body of a realm, space or stack purge: it records
// the children a cascade will purge, runs purge and reports the outcome.
// exists says whether the scope's metadata exists; without it no child is
// listed and nothing is reported deleted.
func purgeScope[C any](
	children scopeChildren[C],
	force, cascade, exists bool,
	purge func() error,
	deleted, purged []string,
) (PurgeOutcome, error) {
	out := PurgeOutcome{Force: force, Cascade: cascade, Deleted: []string{}, Purged: []string{}}
	if exists {
		names, err := children.names(cascade)
		if err != nil {
			return out, err
		}
		out.Deleted = names
	}
	if err := purge(); err != nil {
		out.Purged = append(out.Purged, fmt.Sprintf("purge-error:%v", err))
		return out, err
	}
	if exists {
		out.MetadataDeleted, out.CgroupDeleted = true, true
		out.Deleted = append(out.Deleted, deleted...)
	}
	out.Purged = append(out.Purged, purged...)
	out.PurgeSucceeded = true
	return out, nil
}

// findScope gets a realm, space or stack by lookup. A missing one is not an
// error: found is false. Any other error is wrapped in errGet.
func findScope[T any](get func(T) (T, error), lookup T, errNotFound, errGet error) (T, bool, error) {
	var zero T
	doc, err := get(lookup)
	if err != nil {
		if errors.Is(err, errNotFound) {
			return zero, false, nil
		}
		return zero, false, fmt.Errorf("%w: %w", errGet, err)
	}
	return doc, true, nil
}

// scopeState gets a realm, space or stack by lookup and reports whether its
// metadata exists and, when it does, whether its cgroup exists. kind names
// the scope in the error messages.
func scopeState[T any](
	b *Exec,
	kind string,
	get func(T) (T, error),
	lookup T,
	errNotFound, errGet error,
) (T, bool, bool, error) {
	doc, found, err := findScope(get, lookup, errNotFound, errGet)
	if err != nil || !found {
		return doc, found, false, err
	}
	cgroupExists, err := b.cgroupExists(kind, doc)
	if err != nil {
		var zero T
		return zero, true, false, err
	}
	return doc, true, cgroupExists, nil
}

// cgroupExists reports whether the cgroup of a realm, space or stack exists.
func (b *Exec) cgroupExists(kind string, doc any) (bool, error) {
	exists, err := b.runner.ExistsCgroup(doc)
	if err != nil {
		return false, fmt.Errorf("failed to check if %s cgroup exists: %w", kind, err)
	}
	return exists, nil
}

// spaceNames trims a space's realm name and name, and requires both.
func spaceNames(space intmodel.Space) (string, string, error) {
	name := strings.TrimSpace(space.Metadata.Name)
	if name == "" {
		return "", "", errdefs.ErrSpaceNameRequired
	}
	realmName := strings.TrimSpace(space.Spec.RealmName)
	if realmName == "" {
		return "", "", errdefs.ErrRealmNameRequired
	}
	return realmName, name, nil
}

// stackNames trims a stack's realm name, space name and name, and requires
// all three.
func stackNames(stack intmodel.Stack) (string, string, string, error) {
	name := strings.TrimSpace(stack.Metadata.Name)
	if name == "" {
		return "", "", "", errdefs.ErrStackNameRequired
	}
	realmName := strings.TrimSpace(stack.Spec.RealmName)
	if realmName == "" {
		return "", "", "", errdefs.ErrRealmNameRequired
	}
	spaceName := strings.TrimSpace(stack.Spec.SpaceName)
	if spaceName == "" {
		return "", "", "", errdefs.ErrSpaceNameRequired
	}
	return realmName, spaceName, name, nil
}

// withDefaultLabels returns labels with each key, value pair of pairs set
// where the key is missing.
func withDefaultLabels(labels map[string]string, pairs ...string) map[string]string {
	if labels == nil {
		labels = make(map[string]string)
	}
	for i := 0; i+1 < len(pairs); i += 2 {
		if _, exists := labels[pairs[i]]; !exists {
			labels[pairs[i]] = pairs[i+1]
		}
	}
	return labels
}
