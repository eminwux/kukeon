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

	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
	"gopkg.in/yaml.v3"
)

// blueprintsDirMode is the mode of the per-scope blueprints/ directory. Unlike
// the root-only secrets/ directory, a blueprint carries no credential bytes —
// only template references — so the directory is world-readable (issue #620).
const blueprintsDirMode os.FileMode = 0o755

// blueprintFileMode is the mode of an individual blueprint document file:
// root-owned, world-readable. References only, no secret material.
const blueprintFileMode os.FileMode = 0o644

// WriteBlueprint persists a CellBlueprint's serialized document to
// <RunPath>/data/<scope>/_blueprints/<name>.yaml, root-owned and world-readable
// (issue #620). The document is written atomically via a temp file + rename so
// a reader never observes a partially-written blueprint. Returns whether the
// file was newly created (vs. overwritten). The caller (ReconcileBlueprint) is
// responsible for having verified the scope exists.
func (r *Exec) WriteBlueprint(blueprint intmodel.CellBlueprint) (bool, error) {
	md := blueprint.Metadata
	dir := fs.BlueprintsDir(r.opts.RunPath, md.Realm, md.Space, md.Stack)
	path := fs.BlueprintPath(r.opts.RunPath, md.Realm, md.Space, md.Stack, md.Name)

	if err := os.MkdirAll(dir, blueprintsDirMode); err != nil {
		return false, fmt.Errorf("%w: create blueprints dir: %w", errdefs.ErrWriteBlueprint, err)
	}
	// MkdirAll honors only the rwx bits and leaves a pre-existing directory's
	// mode intact; chmod unconditionally so the world-readable contract holds
	// even when a parent created the dir with tighter bits or the umask
	// stripped them.
	if err := os.Chmod(dir, blueprintsDirMode); err != nil {
		return false, fmt.Errorf("%w: chmod blueprints dir: %w", errdefs.ErrWriteBlueprint, err)
	}

	_, statErr := os.Stat(path)
	created := errors.Is(statErr, os.ErrNotExist)
	if statErr != nil && !created {
		return false, fmt.Errorf("%w: stat blueprint: %w", errdefs.ErrWriteBlueprint, statErr)
	}

	if err := atomicWriteFileMode(dir, path, ".blueprint-*.tmp", blueprint.Document, blueprintFileMode); err != nil {
		return false, fmt.Errorf("%w: %w", errdefs.ErrWriteBlueprint, err)
	}

	action := writeAction(created)
	r.logger.InfoContext(r.ctx, "blueprint "+action,
		"name", md.Name,
		"realm", md.Realm,
		"space", md.Space,
		"stack", md.Stack,
	)
	return created, nil
}

// GetBlueprint reads a single named, scoped CellBlueprint's document off disk
// (issue #620). Unlike GetSecret — which is metadata-only because secret bytes
// must never round-trip — a blueprint carries only template references, so the
// full document is read back and returned for `kuke run -b` to materialize.
// Returns errdefs.ErrBlueprintNotFound when the file is absent.
func (r *Exec) GetBlueprint(blueprint intmodel.CellBlueprint) (intmodel.CellBlueprint, error) {
	md := blueprint.Metadata
	path := fs.BlueprintPath(r.opts.RunPath, md.Realm, md.Space, md.Stack, md.Name)

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return intmodel.CellBlueprint{}, errdefs.ErrBlueprintNotFound
		}
		return intmodel.CellBlueprint{}, fmt.Errorf("%w: %w", errdefs.ErrGetBlueprint, err)
	}

	return intmodel.CellBlueprint{Metadata: md, Document: data}, nil
}

// ListBlueprints enumerates the metadata of every CellBlueprint bound to the
// scope identified by the filter coordinates, plus every Blueprint bound to a
// deeper scope nested within it (issue #643). The filter is a prefix: an empty
// realmName lists across all realms; a set realmName with an empty spaceName
// lists realm-scoped blueprints and everything under that realm; and so on.
// This mirrors the subtree-filter semantics of ListSecrets, but bounded at
// stack depth — a Blueprint is never cell-scoped (#620). The returned carriers
// are metadata-only (Document nil): the scope coordinates come from the path
// and the name from the file basename, so a list never parses every document.
func (r *Exec) ListBlueprints(realmName, spaceName, stackName string) ([]intmodel.CellBlueprint, error) {
	realmDirs, err := r.resolveRealmDirs(realmName)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errdefs.ErrListBlueprints, err)
	}

	var out []intmodel.CellBlueprint
	for _, realmDir := range realmDirs {
		realm := filepath.Base(realmDir)
		if walkErr := r.collectBlueprintSubtree(&out, realm, spaceName, stackName); walkErr != nil {
			return nil, fmt.Errorf("%w: %w", errdefs.ErrListBlueprints, walkErr)
		}
	}
	return out, nil
}

// collectBlueprintSubtree appends the metadata of every CellBlueprint bound to
// scope (realm, space, stack) — where a trailing coordinate that is "" marks
// the filter floor — and every Blueprint in scopes nested within it. The rule
// mirrors collectSecretSubtree: collect a level's own blueprints only when the
// next-deeper filter coordinate is empty, and descend into a child only when it
// matches a set filter coordinate or the filter is empty at that level. The
// walk is bounded at stack depth, so cell directories are never descended.
func (r *Exec) collectBlueprintSubtree(out *[]intmodel.CellBlueprint, realm, space, stack string) error {
	if space == "" {
		if err := r.collectBlueprintsInScope(out, realm, "", ""); err != nil {
			return err
		}
	}

	spaces, err := r.childScopeNames(fs.RealmMetadataDir(r.opts.RunPath, realm), space)
	if err != nil {
		return err
	}
	for _, sp := range spaces {
		if stack == "" {
			if err = r.collectBlueprintsInScope(out, realm, sp, ""); err != nil {
				return err
			}
		}

		stacks, stErr := r.childScopeNames(fs.SpaceMetadataDir(r.opts.RunPath, realm, sp), stack)
		if stErr != nil {
			return stErr
		}
		for _, st := range stacks {
			if err = r.collectBlueprintsInScope(out, realm, sp, st); err != nil {
				return err
			}
		}
	}
	return nil
}

// collectBlueprintsInScope appends the metadata of every CellBlueprint stored
// directly at the given scope (realm, space, stack). Each document is stored as
// <name>.yaml (fs.DocumentFileName); any other file, such as the in-flight
// ".blueprint-*.tmp" temp files WriteBlueprint creates, is skipped so a
// concurrent apply never surfaces a half-written name. Each carrier's
// Metadata.Labels is populated by parsing the document's `metadata.labels`
// (issue #1027) — `kukeon.io/team=<team>` is the prune-apply discriminator,
// so callers can filter without re-reading every document themselves. A
// document that fails to parse contributes an entry with nil Labels and is
// logged at debug — the list call is best-effort metadata, not strict.
func (r *Exec) collectBlueprintsInScope(out *[]intmodel.CellBlueprint, realm, space, stack string) error {
	dir := fs.BlueprintsDir(r.opts.RunPath, realm, space, stack)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("failed to read blueprints dir %q: %w", dir, err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name, ok := fs.DocumentName(entry.Name())
		if !ok {
			continue
		}
		labels, origin := r.readBlueprintMetadata(fs.BlueprintPath(r.opts.RunPath, realm, space, stack, name))
		*out = append(*out, intmodel.CellBlueprint{
			Metadata: intmodel.CellBlueprintMetadata{
				Name:   name,
				Realm:  realm,
				Space:  space,
				Stack:  stack,
				Labels: labels,
				Origin: origin,
			},
		})
	}
	return nil
}

// labelsOnlyDoc is the minimum YAML structure needed to extract a daemon-
// stored document's labels without parsing the full spec. Shared between
// blueprint and config list paths (issue #1027).
type labelsOnlyDoc struct {
	Metadata struct {
		Labels map[string]string `yaml:"labels"`
	} `yaml:"metadata"`
}

// readBlueprintMetadata reads a stored Blueprint's metadata.labels and
// metadata.origin (issue #1731), best-effort like readLabelsFromDoc: a
// document that does not parse contributes neither.
func (r *Exec) readBlueprintMetadata(path string) (map[string]string, *intmodel.CellBlueprintOrigin) {
	data, err := os.ReadFile(path)
	if err != nil {
		r.logger.DebugContext(r.ctx, "read blueprint metadata: read file", "path", path, "error", err)
		return nil, nil
	}
	var doc struct {
		Metadata struct {
			Labels map[string]string `yaml:"labels"`
			Origin *struct {
				Source      string `yaml:"source"`
				Path        string `yaml:"path"`
				Commit      string `yaml:"commit"`
				KukeVersion string `yaml:"kukeVersion"`
			} `yaml:"origin"`
		} `yaml:"metadata"`
	}
	if err = yaml.Unmarshal(data, &doc); err != nil {
		r.logger.DebugContext(r.ctx, "read blueprint metadata: parse yaml", "path", path, "error", err)
		return nil, nil
	}
	labels := doc.Metadata.Labels
	if len(labels) == 0 {
		labels = nil
	}
	if doc.Metadata.Origin == nil {
		return labels, nil
	}
	origin := intmodel.CellBlueprintOrigin(*doc.Metadata.Origin)
	return labels, &origin
}

// readLabelsFromDoc reads path and returns the parsed metadata.labels map,
// or nil on any failure. Errors are logged at debug rather than propagated —
// the list call's contract is best-effort metadata: a half-written or
// corrupt document should not fail the whole list (issue #1027).
func (r *Exec) readLabelsFromDoc(path string) map[string]string {
	data, err := os.ReadFile(path)
	if err != nil {
		r.logger.DebugContext(r.ctx, "read labels: read file", "path", path, "error", err)
		return nil
	}
	var doc labelsOnlyDoc
	if err := yaml.Unmarshal(data, &doc); err != nil {
		r.logger.DebugContext(r.ctx, "read labels: parse yaml", "path", path, "error", err)
		return nil
	}
	if len(doc.Metadata.Labels) == 0 {
		return nil
	}
	return doc.Metadata.Labels
}

// DeleteBlueprint removes the daemon-stored document file for a single named,
// scoped CellBlueprint (issue #643). Returns errdefs.ErrBlueprintNotFound when
// the file is absent so the caller can report a clear "not found" instead of a
// silent success. Unlike DeleteSecret there is no live-reference gate: a cell
// materialized by `kuke run -b` is a fresh, independent copy (#620), so
// removing the blueprint never breaks a running cell.
func (r *Exec) DeleteBlueprint(blueprint intmodel.CellBlueprint) error {
	md := blueprint.Metadata
	path := fs.BlueprintPath(r.opts.RunPath, md.Realm, md.Space, md.Stack, md.Name)
	dir := fs.BlueprintsDir(r.opts.RunPath, md.Realm, md.Space, md.Stack)
	if err := r.guardKindRemove(dir, kindDirDepth(md.Space, md.Stack, ""), path); err != nil {
		return fmt.Errorf("%w: %w", errdefs.ErrDeleteBlueprint, err)
	}

	if err := os.Remove(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errdefs.ErrBlueprintNotFound
		}
		return fmt.Errorf("%w: %w", errdefs.ErrDeleteBlueprint, err)
	}

	r.logger.InfoContext(r.ctx, "blueprint deleted",
		"name", md.Name,
		"realm", md.Realm,
		"space", md.Space,
		"stack", md.Stack,
	)
	return nil
}

// writeAction names what a document write did, for its log line.
func writeAction(created bool) string {
	if created {
		return "created"
	}
	return "updated"
}

// atomicWriteFileMode writes data to path via a temp file in the same
// directory followed by a rename, so a concurrent reader sees either the old
// inode or the fully-written new one — never a torn write. The temp file is
// chmod'd to mode (stripping the umask) before the rename. Pattern is the
// CreateTemp prefix glob used for the in-flight temp file.
func atomicWriteFileMode(dir, path, pattern string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()

	if _, writeErr := tmp.Write(data); writeErr != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", writeErr)
	}
	if closeErr := tmp.Close(); closeErr != nil {
		return fmt.Errorf("close temp file: %w", closeErr)
	}
	if chmodErr := os.Chmod(tmpName, mode); chmodErr != nil {
		return fmt.Errorf("chmod temp file: %w", chmodErr)
	}
	if renameErr := os.Rename(tmpName, path); renameErr != nil {
		return fmt.Errorf("rename file into place: %w", renameErr)
	}
	return nil
}
