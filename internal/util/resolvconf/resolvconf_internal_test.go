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

package resolvconf

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// hostTree builds a fake host root in a temporary directory: files maps a
// root-relative path to its content, links maps one to a symlink target.
func hostTree(t *testing.T, files, links map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for rel, target := range links {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, full); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// TestReadHostFileUnderFollowsSymlinksInsideRoot is #1908: every symlink
// target, absolute or relative, resolves under the host root, never in the
// reading process's own filesystem.
func TestReadHostFileUnderFollowsSymlinksInsideRoot(t *testing.T) {
	const stub = "run/systemd/resolve/stub-resolv.conf"
	for name, tc := range map[string]struct {
		files, links map[string]string
		want         string
	}{
		"regular file": {
			files: map[string]string{"etc/resolv.conf": "nameserver 10.0.0.2\n"},
			want:  "nameserver 10.0.0.2\n",
		},
		// The systemd-resolved layout. Followed by the kernel, the target
		// would resolve against the reading process's root, not this one.
		"absolute symlink": {
			files: map[string]string{stub: "nameserver 10.0.0.3\n"},
			links: map[string]string{"etc/resolv.conf": "/" + stub},
			want:  "nameserver 10.0.0.3\n",
		},
		"relative symlink": {
			files: map[string]string{stub: "nameserver 10.0.0.4\n"},
			links: map[string]string{"etc/resolv.conf": "../" + stub},
			want:  "nameserver 10.0.0.4\n",
		},
		"chained symlinks": {
			files: map[string]string{"run/resolvconf/resolv.conf": "nameserver 10.0.0.5\n"},
			links: map[string]string{
				"etc/resolv.conf":        "/run/resolv.conf",
				"run/resolv.conf":        "resolvconf/current",
				"run/resolvconf/current": "/run/resolvconf/resolv.conf",
			},
			want: "nameserver 10.0.0.5\n",
		},
		// A relative target that climbs past "/" stops at the root, as it
		// does on the host.
		"relative symlink above root": {
			files: map[string]string{"resolv.conf": "nameserver 10.0.0.6\n"},
			links: map[string]string{"etc/resolv.conf": "../../../resolv.conf"},
			want:  "nameserver 10.0.0.6\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := hostTree(t, tc.files, tc.links)
			got, err := readHostFileUnder(root, root+"/etc/resolv.conf")
			if err != nil {
				t.Fatalf("readHostFileUnder() error: %v", err)
			}
			if string(got) != tc.want {
				t.Fatalf("readHostFileUnder() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestReadHostFileUnderBoundsTheWalk is #1908: a symlink loop, or a chain
// longer than maxSymlinkHops, ends in ELOOP naming the requested path.
func TestReadHostFileUnderBoundsTheWalk(t *testing.T) {
	t.Run("loop", func(t *testing.T) {
		root := hostTree(t, nil, map[string]string{
			"etc/resolv.conf": "/run/a",
			"run/a":           "/etc/resolv.conf",
		})
		path := root + "/etc/resolv.conf"
		_, err := readHostFileUnder(root, path)
		var pathErr *os.PathError
		if !errors.Is(err, syscall.ELOOP) || !errors.As(err, &pathErr) || pathErr.Path != path {
			t.Fatalf("readHostFileUnder() error = %v, want ELOOP for %s", err, path)
		}
	})

	// A chain of exactly maxSymlinkHops links ends one hop short of its
	// file; one link fewer reaches it.
	chain := func(t *testing.T, links int) string {
		t.Helper()
		tree := map[string]string{"etc/resolv.conf": "/run/l1"}
		for i := 1; i < links; i++ {
			tree[fmt.Sprintf("run/l%d", i)] = fmt.Sprintf("l%d", i+1)
		}
		root := hostTree(t, map[string]string{fmt.Sprintf("run/l%d", links): "nameserver 10.0.0.7\n"}, tree)
		return root
	}
	t.Run("longest chain", func(t *testing.T) {
		root := chain(t, maxSymlinkHops-1)
		if _, err := readHostFileUnder(root, root+"/etc/resolv.conf"); err != nil {
			t.Fatalf("a chain of %d links: %v", maxSymlinkHops-1, err)
		}
	})
	t.Run("chain too long", func(t *testing.T) {
		root := chain(t, maxSymlinkHops)
		if _, err := readHostFileUnder(root, root+"/etc/resolv.conf"); !errors.Is(err, syscall.ELOOP) {
			t.Fatalf("a chain of %d links: error = %v, want ELOOP", maxSymlinkHops, err)
		}
	})
}

// TestReadHostFileUnderOutsideRoot reads a path outside the root as it is,
// and reports a missing file under it as not found.
func TestReadHostFileUnderOutsideRoot(t *testing.T) {
	root := hostTree(t, nil, nil)
	other := hostTree(t, map[string]string{"resolv.conf": "nameserver 10.0.0.8\n"}, nil)
	got, err := readHostFileUnder(root, other+"/resolv.conf")
	if err != nil || string(got) != "nameserver 10.0.0.8\n" {
		t.Fatalf("readHostFileUnder() = %q, %v; want the file read as it is", got, err)
	}
	if _, err = readHostFileUnder(root, root+"/etc/resolv.conf"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("readHostFileUnder() error = %v, want not found", err)
	}
}
