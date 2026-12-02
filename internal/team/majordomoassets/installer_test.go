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

package majordomoassets_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// installerFixture holds two roles that share one Claude login folder.
type installerFixture struct {
	source, home, skills string
}

func newInstallerFixture(t *testing.T) installerFixture {
	t.Helper()
	source := copyMaterializationSource(t)
	copyAsset(t, "testdata/inspector", filepath.Join(source, "team/roles/inspector"))
	home := filepath.Join(t.TempDir(), "login home")
	return installerFixture{source: source, home: home, skills: filepath.Join(home, ".claude/skills")}
}

// install runs the installer script for one role under the Claude harness.
func (f installerFixture) install(t *testing.T, role string, env ...string) ([]byte, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "sh", filepath.Join(f.source, "team/scripts/materialize-role.sh"),
		filepath.Join(f.source, "team/roles", role), "claude")
	cmd.Env = append(os.Environ(), "HOME="+f.home, "CLAUDE_CONFIG_DIR=", "CLEAN_SKILLS=")
	cmd.Env = append(cmd.Env, env...)
	return cmd.CombinedOutput()
}

func (f installerFixture) mustInstall(t *testing.T, role string, env ...string) {
	t.Helper()
	if output, err := f.install(t, role, env...); err != nil {
		t.Fatalf("install %s: %s: %v", role, output, err)
	}
}

func roleSkills(t *testing.T, source, role string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(source, "team/roles", role, "skills"))
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

// assertInstalled checks each skill of a role is a complete copy.
func (f installerFixture) assertInstalled(t *testing.T, role string) {
	t.Helper()
	for _, name := range roleSkills(t, f.source, role) {
		installed := filepath.Join(f.skills, name)
		if info, err := os.Lstat(installed); err != nil || !info.IsDir() {
			t.Fatalf("%s is not an installed directory: %v", name, err)
		}
		diff := exec.CommandContext(
			t.Context(),
			"diff",
			"-r",
			filepath.Join(f.source, "team/roles", role, "skills", name),
			installed,
		)
		if output, err := diff.CombinedOutput(); err != nil {
			t.Fatalf("%s differs from its source: %s", name, output)
		}
	}
}

// assertNoTemporaries checks no partial copy or moved-aside skill is left.
func (f installerFixture) assertNoTemporaries(t *testing.T) {
	t.Helper()
	entries, err := os.ReadDir(f.skills)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".kuke-new.") || strings.HasPrefix(entry.Name(), ".kuke-old.") {
			t.Fatalf("leftover %s", entry.Name())
		}
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestInstallerKeepsOtherRolesWithoutClean(t *testing.T) {
	f := newInstallerFixture(t)
	f.mustInstall(t, "majordomo", "CLEAN_SKILLS=false")
	f.mustInstall(t, "inspector", "CLEAN_SKILLS=false")
	// Change a majordomo skill so the second install has something to update.
	changed := filepath.Join(f.source, "team/roles/majordomo/skills/kuke-majordomo-create-cell-config/SKILL.md")
	updated := string(read(t, changed)) + "\nUpdated for the reinstall.\n"
	writeFile(t, changed, updated)
	f.mustInstall(t, "majordomo", "CLEAN_SKILLS=false")
	f.assertInstalled(t, "majordomo")
	f.assertInstalled(t, "inspector")
	if got := string(read(t, filepath.Join(f.skills, "kuke-majordomo-create-cell-config/SKILL.md"))); got != updated {
		t.Fatal("majordomo skill was not updated")
	}
}

func TestInstallerCleanDeletesOnlyPrefixedEntries(t *testing.T) {
	f := newInstallerFixture(t)
	f.mustInstall(t, "inspector", "CLEAN_SKILLS=false")
	personal := filepath.Join(f.skills, "personal/SKILL.md")
	writeFile(t, personal, "personal skill\n")
	personalFile := filepath.Join(f.skills, "notes.txt")
	writeFile(t, personalFile, "notes\n")
	// An unset value means true.
	for _, env := range [][]string{{"CLEAN_SKILLS=true"}, nil} {
		f.mustInstall(t, "majordomo", env...)
		f.assertInstalled(t, "majordomo")
		for _, name := range roleSkills(t, f.source, "inspector") {
			if _, err := os.Lstat(filepath.Join(f.skills, name)); !os.IsNotExist(err) {
				t.Fatalf("%s survived a clean install: %v", name, err)
			}
		}
		if string(read(t, personal)) != "personal skill\n" || string(read(t, personalFile)) != "notes\n" {
			t.Fatal("entry without the kuke- prefix changed")
		}
		got := visibleEntries(t, f.skills)
		want := append(roleSkills(t, f.source, "majordomo"), "notes.txt", "personal")
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("skills folder = %v, want %v", got, want)
		}
		f.mustInstall(t, "inspector", "CLEAN_SKILLS=false")
	}
}

func TestInstallerOverwritesOlderSkill(t *testing.T) {
	f := newInstallerFixture(t)
	older := filepath.Join(f.skills, "kuke-majordomo-create-cell-config")
	writeFile(t, filepath.Join(older, "SKILL.md"), "older\n")
	writeFile(t, filepath.Join(older, "removed-reference.md"), "gone after the update\n")
	f.mustInstall(t, "majordomo", "CLEAN_SKILLS=false")
	f.assertInstalled(t, "majordomo")
	if _, err := os.Lstat(filepath.Join(older, "removed-reference.md")); !os.IsNotExist(err) {
		t.Fatalf("older skill content survived: %v", err)
	}
}

func TestInstallerReplacesSymlinkWithoutTouchingTarget(t *testing.T) {
	for _, clean := range []string{"true", "false"} {
		t.Run(clean, func(t *testing.T) {
			f := newInstallerFixture(t)
			target := filepath.Join(t.TempDir(), "linked skill")
			writeFile(t, filepath.Join(target, "SKILL.md"), "link target\n")
			// The old installer linked skills straight into the role checkout.
			link := filepath.Join(f.skills, "kuke-majordomo-create-cell-config")
			if err := os.MkdirAll(f.skills, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
			f.mustInstall(t, "majordomo", "CLEAN_SKILLS="+clean)
			f.assertInstalled(t, "majordomo")
			entries, err := os.ReadDir(target)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 1 || string(read(t, filepath.Join(target, "SKILL.md"))) != "link target\n" {
				t.Fatalf("symlink target changed: %v", entries)
			}
		})
	}
}

func TestInstallerConcurrentInstalls(t *testing.T) {
	f := newInstallerFixture(t)
	var wg sync.WaitGroup
	errs := make(chan string, 8)
	for i := range 8 {
		wg.Go(func() {
			role := []string{"majordomo", "inspector"}[i%2]
			if output, err := f.install(t, role, "CLEAN_SKILLS=false"); err != nil {
				errs <- string(output) + err.Error()
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	f.assertInstalled(t, "majordomo")
	f.assertInstalled(t, "inspector")
	f.assertNoTemporaries(t)
}

func TestInstallerRecoversFromInterruptedRun(t *testing.T) {
	f := newInstallerFixture(t)
	f.mustInstall(t, "majordomo", "CLEAN_SKILLS=false")
	// A cp that copies part of a skill, then hangs until it is killed.
	shims := t.TempDir()
	started := filepath.Join(t.TempDir(), "started")
	writeFile(t, filepath.Join(shims, "cp"),
		"#!/bin/sh\nfor last; do :; done\nmkdir -p \"$last\"\necho partial > \"$last/SKILL.md\"\n"+
			"touch '"+started+"'\nexec sleep 60\n")
	if err := os.Chmod(filepath.Join(shims, "cp"), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "sh", filepath.Join(f.source, "team/scripts/materialize-role.sh"),
		filepath.Join(f.source, "team/roles/majordomo"), "claude")
	cmd.Env = append(os.Environ(), "HOME="+f.home, "CLAUDE_CONFIG_DIR=", "CLEAN_SKILLS=true",
		"PATH="+shims+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			t.Fatal("interrupted install never reached its copy")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	f.mustInstall(t, "majordomo", "CLEAN_SKILLS=false")
	f.assertInstalled(t, "majordomo")
	f.assertNoTemporaries(t)
}

func TestInstallerRejectsInvalidCleanSkills(t *testing.T) {
	f := newInstallerFixture(t)
	f.mustInstall(t, "inspector", "CLEAN_SKILLS=false")
	for _, value := range []string{"yes", "TRUE", "0", " true"} {
		output, err := f.install(t, "majordomo", "CLEAN_SKILLS="+value)
		if err == nil || !bytes.Contains(output, []byte("CLEAN_SKILLS")) {
			t.Fatalf("CLEAN_SKILLS=%q: err=%v output=%s", value, err, output)
		}
	}
	f.assertInstalled(t, "inspector")
	for _, name := range roleSkills(t, f.source, "majordomo") {
		if _, err := os.Lstat(filepath.Join(f.skills, name)); !os.IsNotExist(err) {
			t.Fatalf("%s installed despite an invalid value: %v", name, err)
		}
	}
}

func TestInstallerLeavesInstructionFiles(t *testing.T) {
	for _, harness := range []string{"claude", "codex"} {
		t.Run(harness, func(t *testing.T) {
			f := newInstallerFixture(t)
			var userFiles []string
			if harness == "claude" {
				userFiles = []string{".claude/CLAUDE.md"}
			} else {
				userFiles = []string{".codex/AGENTS.md", ".codex/AGENTS.override.md"}
			}
			for _, name := range userFiles {
				writeFile(t, filepath.Join(f.home, name), "the user's own "+name+"\n")
			}
			cmd := exec.CommandContext(t.Context(), "sh", filepath.Join(f.source, "team/scripts/materialize-role.sh"),
				filepath.Join(f.source, "team/roles/majordomo"), harness)
			cmd.Env = append(os.Environ(), "HOME="+f.home, "CLAUDE_CONFIG_DIR=", "CODEX_HOME=", "CLEAN_SKILLS=")
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("user instructions blocked the install: %s: %v", output, err)
			}
			for _, name := range userFiles {
				if got := string(read(t, filepath.Join(f.home, name))); got != "the user's own "+name+"\n" {
					t.Fatalf("%s changed: %q", name, got)
				}
			}
		})
	}
}
