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

package init_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/eminwux/kukeon/internal/util/fs"
)

// TestInitSweepSkip_FollowsRunnerLayout builds the runner-owned per-scope
// subdirs with the internal/util/fs path builders the runner writes them
// through, at every scope each can sit at, and checks that the init ownership
// sweep prunes each one. initSweepSkip finds them by name and depth under the
// metadata root, not through the builders, so if a builder moves _secrets/,
// _volumes/ or _volume-meta/ the sweep would set root-only data to
// root:kukeon 2750/0640, the exposure #1416 fixed. This test fails first.
func TestInitSweepSkip_FollowsRunnerLayout(t *testing.T) {
	runPath := t.TempDir()
	const realm, space, stack, cell = "realm", "space", "stack", "cell"
	type scope struct{ realm, space, stack, cell string }
	volumeScopes := []scope{{realm, "", "", ""}, {realm, space, "", ""}, {realm, space, stack, ""}}
	secretScopes := append(slices.Clone(volumeScopes), scope{realm, space, stack, cell})

	var dirs []string
	for _, s := range secretScopes {
		dirs = append(dirs, fs.SecretsDir(runPath, s.realm, s.space, s.stack, s.cell))
	}
	for _, s := range volumeScopes {
		dirs = append(dirs,
			fs.VolumesDir(runPath, s.realm, s.space, s.stack),
			fs.VolumeMetaDir(runPath, s.realm, s.space, s.stack),
		)
	}

	skip := initSweepSkip(runPath)
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		info, err := os.Lstat(dir)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(runPath, dir)
		if !skip(dir, info) {
			t.Errorf("the init sweep would reset the runner-owned %s; "+
				"update runnerOwnedScopeSubdirMaxDepth and the scope depths in init.go", rel)
		}
	}
}
