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
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestReplaceFileAtomic_FailedWriteKeepsPreviousFile: a write that fails
// part-way leaves the previous file whole and no temp file behind (issue
// #1720), where os.WriteFile would have truncated it.
func TestReplaceFileAtomic_FailedWriteKeepsPreviousFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "_network.json")
	if err := ReplaceFileAtomic(path, "_network.json.*.tmp", []byte("previous"), 0o600); err != nil {
		t.Fatal(err)
	}

	errDiskFull := errors.New("no space left on device")
	orig := writeTempFile
	t.Cleanup(func() { writeTempFile = orig })
	writeTempFile = func(f *os.File, data []byte) error {
		if _, err := f.Write(data[:len(data)/2]); err != nil {
			return err
		}
		return errDiskFull
	}

	err := ReplaceFileAtomic(path, "_network.json.*.tmp", []byte("replacement"), 0o600)
	if !errors.Is(err, errDiskFull) {
		t.Fatalf("ReplaceFileAtomic error = %v, want the write failure", err)
	}
	got, readErr := os.ReadFile(path)
	if readErr != nil || string(got) != "previous" {
		t.Fatalf("file after failed write = %q, %v; want previous", got, readErr)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("entries after failed write = %v, want only %s", entries, filepath.Base(path))
	}

	writeTempFile = orig
	if err = ReplaceFileAtomic(path, "_network.json.*.tmp", []byte("replacement"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, statErr := os.Stat(path)
	if statErr != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode after write = %v, %v; want 0600", info, statErr)
	}
	if got, _ = os.ReadFile(path); string(got) != "replacement" {
		t.Errorf("file after write = %q", got)
	}
}
