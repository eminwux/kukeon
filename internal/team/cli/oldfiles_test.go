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

package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/pkg/team/config"
)

// oldTeamFiles writes the per-user team files kuke read before kukeond
// stored teams (issue #1618): ~/.kuke/kuketeams.yaml and ~/.kuke/kuketeam.d/.
func oldTeamFiles(t *testing.T, home string) {
	t.Helper()
	root := filepath.Join(home, ".kuke")
	if err := os.MkdirAll(filepath.Join(root, "kuketeam.d"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "kuketeams.yaml"), []byte("not: [a team"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "kuketeam.d", "kuke.yaml"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestOldTeamFilesAreIgnored pins that the per-user team files of before
// #1618 are neither read nor mentioned: init, create team and apply print no
// note about them and leave them as they are.
func TestOldTeamFilesAreIgnored(t *testing.T) {
	verbs := map[string][]string{
		"init":   {"init"},
		"create": {"create", "team", "proj", "--source", projectURL, "--branch", "main", "--dry-run"},
		"apply":  {"apply", "kuke"},
	}
	for name, args := range verbs {
		t.Run(name, func(t *testing.T) {
			h := projectHarness(t, repoTeam)
			if name == "apply" {
				h.store.putTeam(t, config.Majordomo())
			}
			oldTeamFiles(t, h.home)
			before := snapshot(t, filepath.Join(h.home, ".kuke"))
			out, err := h.run(t, args...)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if strings.Contains(out, "kuketeams.yaml") || strings.Contains(out, "kuketeam.d") {
				t.Fatalf("output mentions the old team files:\n%s", out)
			}
			if after := snapshot(t, filepath.Join(h.home, ".kuke")); after != before {
				t.Fatalf("the old files changed:\nbefore %s\nafter  %s", before, after)
			}
		})
	}
}

// snapshot lists every path under root with its content.
func snapshot(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		b.WriteString(path + "\n")
		if !d.IsDir() {
			raw, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			b.Write(raw)
			b.WriteString("\n")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}
