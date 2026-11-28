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

package fs

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/eminwux/kukeon/internal/consts"
)

// IsKukeonEntry reports whether name, a directory entry inside a realm,
// space, stack or cell directory of the metadata tree, is one kukeon itself
// created (its metadata file and lock sidecar, a per-scope resource
// directory, a space's network files, a cell's hosts and hostname files)
// rather than a child scope. Every such entry starts with
// consts.KukeonOwnedEntryPrefix, which no scope name may contain (issue
// #1720), so the two can never share a name. Every walker that enumerates
// child scopes skips the entries this reports.
func IsKukeonEntry(name string) bool {
	return strings.HasPrefix(name, consts.KukeonOwnedEntryPrefix)
}

// IsChildScope reports whether entry, read from a realm, space, stack or cell
// directory of the metadata tree, is a child scope: a directory that is not
// one of kukeon's own entries (IsKukeonEntry).
func IsChildScope(entry os.DirEntry) bool {
	return entry.IsDir() && !IsKukeonEntry(entry.Name())
}

// ScopeMetadataPath returns the metadata file inside a realm, space, stack or
// cell directory, for walkers that hold the directory rather than its
// coordinates.
func ScopeMetadataPath(scopeDir string) string {
	return filepath.Join(scopeDir, consts.KukeonMetadataFile)
}

// ScopeVolumesDir and ScopeVolumeMetaDir return a scope directory's volumes
// and volume-meta directories, for walkers that hold the directory rather
// than its coordinates.
func ScopeVolumesDir(scopeDir string) string {
	return filepath.Join(scopeDir, consts.KukeonVolumesSubdir)
}

// ScopeVolumeMetaDir returns a scope directory's volume-meta directory.
func ScopeVolumeMetaDir(scopeDir string) string {
	return filepath.Join(scopeDir, consts.KukeonVolumeMetaSubdir)
}

// writeTempFile writes a ReplaceFileAtomic temp file's contents. Tests replace
// it to fail a write part-way.
//
//nolint:gochecknoglobals // test seam
var writeTempFile = func(f *os.File, data []byte) error {
	_, err := f.Write(data)
	return err
}

// ReplaceFileAtomic writes data to path through a uniquely named temp file in
// the same directory followed by a rename, so a reader, or a crash mid-write,
// sees either the previous file or the complete new one, never a truncated
// file.
// The temp file is created from pattern (an os.CreateTemp pattern) and
// chmod'd to mode before the rename, so the umask doesn't apply.
func ReplaceFileAtomic(path, pattern string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), pattern)
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()

	if writeErr := writeTempFile(tmp, data); writeErr != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", writeErr)
	}
	if syncErr := tmp.Sync(); syncErr != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file: %w", syncErr)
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
