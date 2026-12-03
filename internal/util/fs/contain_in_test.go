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

package fs_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/util/fs"
)

func TestReadFileInAndLstatIn(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "data")
	if err := os.MkdirAll(filepath.Join(dir, "realm"), 0o700); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(dir, "realm", "v.json")
	if err := os.WriteFile(inside, []byte("in"), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(base, "secret")
	if err := os.WriteFile(outside, []byte("out"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(base, filepath.Join(dir, "realm", "up")); err != nil {
		t.Fatal(err)
	}

	data, err := fs.ReadFileIn(dir, inside)
	if err != nil || string(data) != "in" {
		t.Fatalf("ReadFileIn(inside) = %q, %v; want \"in\", nil", data, err)
	}
	if info, statErr := fs.LstatIn(dir, inside); statErr != nil || info.IsDir() {
		t.Fatalf("LstatIn(inside) = %v, %v", info, statErr)
	}

	for _, target := range []string{
		outside,
		filepath.Join(dir, "..", "secret"),
		dir,
		"relative/v.json",
	} {
		if _, err = fs.ReadFileIn(dir, target); !errors.Is(err, errdefs.ErrPathEscapesScope) {
			t.Errorf("ReadFileIn(%q) err = %v; want ErrPathEscapesScope", target, err)
		}
		if _, err = fs.LstatIn(dir, target); !errors.Is(err, errdefs.ErrPathEscapesScope) {
			t.Errorf("LstatIn(%q) err = %v; want ErrPathEscapesScope", target, err)
		}
	}

	// A symlink inside dir that points out of it is refused by the os.Root.
	if data, err = fs.ReadFileIn(dir, filepath.Join(dir, "realm", "up", "secret")); err == nil {
		t.Fatalf("ReadFileIn through an escaping symlink read %q", data)
	}

	missing := filepath.Join(dir, "realm", "missing.json")
	if _, err = fs.ReadFileIn(dir, missing); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("ReadFileIn(missing) err = %v; want os.ErrNotExist", err)
	}
	if _, err = fs.LstatIn(dir, missing); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("LstatIn(missing) err = %v; want os.ErrNotExist", err)
	}
	noData := filepath.Join(base, "nodata")
	if _, err = fs.ReadFileIn(noData, filepath.Join(noData, "x")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("ReadFileIn(missing dir) err = %v; want os.ErrNotExist", err)
	}
}
