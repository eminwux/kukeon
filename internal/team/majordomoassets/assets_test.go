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

// Package majordomoassets_test checks the shipped role and native harness layouts.
package majordomoassets_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/pkg/team/config"
	"gopkg.in/yaml.v3"
)

func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

type definition struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
	Metadata   struct {
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Spec struct {
		HostIdentity bool     `yaml:"hostIdentity"`
		Skills       []string `yaml:"skills"`
		Harnesses    map[string]struct {
			Settings    string   `yaml:"settings"`
			Sandbox     string   `yaml:"sandbox"`
			Approval    string   `yaml:"approval"`
			Permissions string   `yaml:"permissions"`
			Secrets     []string `yaml:"secrets"`
		} `yaml:"harnesses"`
		Needs struct {
			Image   []string `yaml:"image"`
			Repos   []string `yaml:"repos"`
			Mounts  []string `yaml:"mounts"`
			Params  []string `yaml:"params"`
			Secrets []string `yaml:"secrets"`
		} `yaml:"needs"`
		Tasks []struct {
			Name     string `yaml:"name"`
			Skill    string `yaml:"skill"`
			Args     string `yaml:"args"`
			Schedule string `yaml:"schedule"`
			Suspend  bool   `yaml:"suspend"`
		} `yaml:"tasks"`
	} `yaml:"spec"`
}

func TestDefaultRoleAssets(t *testing.T) {
	// Resolve the actual initial majordomo selection, rather than duplicating its path
	// in a fixture that could pass while init points at a different role.
	roles := config.Majordomo().Spec.Roles
	if len(roles) != 1 {
		t.Fatalf("default roles: %+v", roles)
	}
	selection := roles[0]
	if selection.Name != "majordomo" || selection.Source != "kukeon" {
		t.Fatalf("selection: %+v", selection)
	}
	root := repoRoot(t)
	roleDir := filepath.Join(root, selection.Path)
	var role definition
	decoder := yaml.NewDecoder(bytes.NewReader(read(t, filepath.Join(roleDir, "role.yaml"))))
	decoder.KnownFields(true)
	if decodeErr := decoder.Decode(&role); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if role.APIVersion != "v1beta1" || role.Kind != "Role" || role.Metadata.Name != selection.Name {
		t.Fatalf("invalid role identity: %+v", role)
	}
	if !reflect.DeepEqual(role.Spec.Needs.Image, selection.Needs.Image) {
		t.Fatalf("role capabilities %v differ from the init selection %v", role.Spec.Needs.Image, selection.Needs.Image)
	}
	if len(role.Spec.Needs.Repos)+len(role.Spec.Needs.Secrets) != 0 {
		t.Fatal("majordomo should not require project repos or non-provider secrets")
	}
	// Daemon access comes from the socket and client mounts alone (issue
	// #1509); the host's /opt/kukeon is not mounted (issue #1537).
	if want := []string{"kukeond-socket", "kuke-binary"}; !reflect.DeepEqual(
		role.Spec.Needs.Mounts,
		want,
	) {
		t.Fatalf("mounts = %v, want %v", role.Spec.Needs.Mounts, want)
	}
	if !role.Spec.HostIdentity {
		t.Fatal("majordomo must declare spec.hostIdentity")
	}
	if len(role.Spec.Skills) != 5 {
		t.Fatalf("skills: %v", role.Spec.Skills)
	}
	// The health sweep ships scheduled but switched off, so no install spends
	// model credits until its user turns it on.
	if len(role.Spec.Tasks) != 1 || role.Spec.Tasks[0].Name != "health-sweep" ||
		role.Spec.Tasks[0].Skill != "kuke-majordomo-health-sweep" || role.Spec.Tasks[0].Schedule != "@hourly" ||
		!role.Spec.Tasks[0].Suspend || role.Spec.Tasks[0].Args != "" {
		t.Fatalf("tasks: %+v", role.Spec.Tasks)
	}
	for _, path := range role.Spec.Skills {
		if filepath.IsAbs(path) || !filepath.IsLocal(path) {
			t.Fatalf("nonlocal skill: %s", path)
		}
		skillDir := filepath.Join(root, path)
		rel, relErr := filepath.Rel(roleDir, skillDir)
		if relErr != nil || !filepath.IsLocal(rel) {
			t.Fatalf("skill outside role: %s", path)
		}
		skill := read(t, filepath.Join(skillDir, "SKILL.md"))
		parts := bytes.SplitN(skill, []byte("---\n"), 3)
		if len(parts) != 3 || len(parts[0]) != 0 {
			t.Fatal("missing frontmatter")
		}
		var front struct {
			Name        string `yaml:"name"`
			Description string `yaml:"description"`
		}
		if frontErr := yaml.Unmarshal(parts[1], &front); frontErr != nil {
			t.Fatal(frontErr)
		}
		if front.Name != filepath.Base(skillDir) || len(front.Description) == 0 {
			t.Fatalf("frontmatter: %+v", front)
		}
		links := regexp.MustCompile(`\]\(([^)]+)\)`).FindAllSubmatch(parts[2], -1)
		if len(links) == 0 {
			t.Fatal("missing grounding reference")
		}
		for _, link := range links {
			target := string(link[1])
			if !filepath.IsLocal(target) {
				t.Fatalf("nonlocal skill reference: %s", target)
			}
			_ = read(t, filepath.Join(skillDir, target))
		}
	}
	if !bytes.Equal(read(t, filepath.Join(roleDir, "AGENTS.md")), read(t, filepath.Join(roleDir, "CLAUDE.md"))) {
		t.Fatal("Claude adapter differs from canonical instructions")
	}
	checkHarnessSettings(t, role, roleDir)
}

// skillNameProblems reports every skill under the given role directories that
// is not named kuke-<role>-<skill> (folder and SKILL.md name alike, <role>
// being the role's metadata.name), and every name two skills share, whether
// in two roles or listed twice in one role's spec.skills. Installers link
// skills of every role into one directory, so a name has to be unique across
// roles.
func skillNameProblems(roleDirs []string) []string {
	var problems []string
	seen := map[string]string{}
	for _, roleDir := range roleDirs {
		raw, err := os.ReadFile(filepath.Join(roleDir, "role.yaml"))
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		var role definition
		if err = yaml.Unmarshal(raw, &role); err != nil || role.Metadata.Name == "" {
			problems = append(problems, roleDir+": role.yaml has no metadata.name")
			continue
		}
		prefix := "kuke-" + role.Metadata.Name + "-"
		listed := map[string]bool{}
		for _, path := range role.Spec.Skills {
			name := filepath.Base(path)
			if listed[name] {
				problems = append(problems, roleDir+": spec.skills lists "+name+" twice")
			}
			listed[name] = true
		}
		entries, err := os.ReadDir(filepath.Join(roleDir, "skills"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if !strings.HasPrefix(name, prefix) || len(name) == len(prefix) {
				problems = append(problems, roleDir+": skill "+name+" does not start with "+prefix)
			}
			front := skillFrontName(filepath.Join(roleDir, "skills", name, "SKILL.md"))
			if front != name {
				problems = append(problems, roleDir+": skill "+name+" has SKILL.md name "+strconv.Quote(front))
			}
			if other, dup := seen[name]; dup {
				problems = append(problems, "skill "+name+" is in both "+other+" and "+roleDir)
			}
			seen[name] = roleDir
		}
	}
	return problems
}

// skillFrontName returns the name in a SKILL.md frontmatter, or "" when the
// file or its frontmatter is missing.
func skillFrontName(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	parts := bytes.SplitN(raw, []byte("---\n"), 3)
	if len(parts) != 3 || len(parts[0]) != 0 {
		return ""
	}
	var front struct {
		Name string `yaml:"name"`
	}
	if yaml.Unmarshal(parts[1], &front) != nil {
		return ""
	}
	return front.Name
}

// TestSkillNamesArePrefixed checks every shipped role and the multi-role
// fixture. team/roles/operator is a compatibility symlink to majordomo
// (TestLegacyOperatorPathResolves), not a second role, so symlinks are
// skipped.
func TestSkillNamesArePrefixed(t *testing.T) {
	rolesDir := filepath.Join(repoRoot(t), "team/roles")
	entries, err := os.ReadDir(rolesDir)
	if err != nil {
		t.Fatal(err)
	}
	var roleDirs []string
	for _, entry := range entries {
		if entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
			roleDirs = append(roleDirs, filepath.Join(rolesDir, entry.Name()))
		}
	}
	if !slices.Contains(roleDirs, filepath.Join(rolesDir, "majordomo")) {
		t.Fatalf("majordomo missing from %v", roleDirs)
	}
	roleDirs = append(roleDirs, "testdata/inspector")
	if problems := skillNameProblems(roleDirs); len(problems) != 0 {
		t.Fatal(strings.Join(problems, "\n"))
	}
}

func TestSkillNameProblems(t *testing.T) {
	writeRole := func(t *testing.T, dir, name string, skills map[string]string, listed ...string) {
		t.Helper()
		var doc strings.Builder
		doc.WriteString("metadata:\n  name: " + name + "\nspec:\n  skills:\n")
		for _, skill := range listed {
			doc.WriteString("    - team/roles/" + name + "/skills/" + skill + "\n")
		}
		for folder, front := range skills {
			path := filepath.Join(dir, "skills", folder, "SKILL.md")
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			body := "---\nname: " + front + "\ndescription: fixture\n---\n"
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, "role.yaml"), []byte(doc.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tests := map[string]struct {
		setup func(t *testing.T, base string) []string
		want  []string
	}{
		"prefixed": {
			setup: func(t *testing.T, base string) []string {
				dir := filepath.Join(base, "a")
				writeRole(t, dir, "a", map[string]string{"kuke-a-x": "kuke-a-x"}, "kuke-a-x")
				return []string{dir}
			},
		},
		"missing prefix": {
			setup: func(t *testing.T, base string) []string {
				dir := filepath.Join(base, "a")
				writeRole(t, dir, "a", map[string]string{"x": "x"}, "x")
				return []string{dir}
			},
			want: []string{"skill x does not start with kuke-a-"},
		},
		"another role's prefix": {
			setup: func(t *testing.T, base string) []string {
				dir := filepath.Join(base, "a")
				writeRole(t, dir, "a", map[string]string{"kuke-b-x": "kuke-b-x"})
				return []string{dir}
			},
			want: []string{"skill kuke-b-x does not start with kuke-a-"},
		},
		"bare prefix": {
			setup: func(t *testing.T, base string) []string {
				dir := filepath.Join(base, "a")
				writeRole(t, dir, "a", map[string]string{"kuke-a-": "kuke-a-"})
				return []string{dir}
			},
			want: []string{"skill kuke-a- does not start with kuke-a-"},
		},
		"name differs from folder": {
			setup: func(t *testing.T, base string) []string {
				dir := filepath.Join(base, "a")
				writeRole(t, dir, "a", map[string]string{"kuke-a-x": "x"})
				return []string{dir}
			},
			want: []string{`skill kuke-a-x has SKILL.md name "x"`},
		},
		"duplicate across roles": {
			setup: func(t *testing.T, base string) []string {
				one, two := filepath.Join(base, "one"), filepath.Join(base, "two")
				writeRole(t, one, "a", map[string]string{"kuke-a-x": "kuke-a-x"})
				writeRole(t, two, "a", map[string]string{"kuke-a-x": "kuke-a-x"})
				return []string{one, two}
			},
			want: []string{"skill kuke-a-x is in both"},
		},
		"listed twice": {
			setup: func(t *testing.T, base string) []string {
				dir := filepath.Join(base, "a")
				writeRole(t, dir, "a", map[string]string{"kuke-a-x": "kuke-a-x"}, "kuke-a-x", "kuke-a-x")
				return []string{dir}
			},
			want: []string{"spec.skills lists kuke-a-x twice"},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			problems := skillNameProblems(tc.setup(t, t.TempDir()))
			if len(problems) != len(tc.want) {
				t.Fatalf("problems = %q, want %d matching %q", problems, len(tc.want), tc.want)
			}
			for i, want := range tc.want {
				if !strings.Contains(problems[i], want) {
					t.Fatalf("problem %d = %q, want it to contain %q", i, problems[i], want)
				}
			}
		})
	}
}

func checkHarnessSettings(t *testing.T, role definition, roleDir string) {
	t.Helper()
	wantSecrets := map[string][]string{
		"claude":   nil,
		"codex":    nil,
		"opencode": {"openrouter-api-key"},
	}
	if len(role.Spec.Harnesses) != len(wantSecrets) {
		t.Fatal("unexpected harness selection")
	}
	for name, secret := range wantSecrets {
		h, ok := role.Spec.Harnesses[name]
		if !ok || !reflect.DeepEqual(h.Secrets, secret) {
			t.Fatalf("%s provider secrets: %v", name, h.Secrets)
		}
	}
	var settings struct {
		Permissions struct {
			DefaultMode string   `json:"defaultMode"`
			Allow       []string `json:"allow"`
		} `json:"permissions"`
	}
	settingsPath := role.Spec.Harnesses["claude"].Settings
	if !filepath.IsLocal(settingsPath) {
		t.Fatal("Claude settings must be role-relative")
	}
	if err := json.Unmarshal(read(t, filepath.Join(roleDir, settingsPath)), &settings); err != nil {
		t.Fatal(err)
	}
	if settings.Permissions.DefaultMode != "default" {
		t.Fatal("Claude settings bypass permissions")
	}
	// Reading a cell's screen is pre-approved; typing into one is not, so
	// Claude asks for every kuke write and the unattended sweep is denied
	// (issue #1538).
	if !slices.Contains(settings.Permissions.Allow, "Bash(kuke screenshot:*)") {
		t.Fatalf("Claude settings do not allow kuke screenshot: %v", settings.Permissions.Allow)
	}
	for _, rule := range settings.Permissions.Allow {
		if strings.Contains(rule, "kuke write") || rule == "Bash" || rule == "Bash(*)" ||
			rule == "Bash(kuke:*)" || rule == "Bash(kuke *)" {
			t.Fatalf("Claude settings allow kuke write: %q", rule)
		}
	}
	// No Codex sandbox override: every majordomo session dials the kukeond
	// socket, which workspace-write denies, so Codex falls back to the
	// codex-host default, danger-full-access (issue #1628).
	codex := role.Spec.Harnesses["codex"]
	if codex.Sandbox != "" || codex.Approval != "on-request" {
		t.Fatal("unexpected Codex permissions")
	}
	if role.Spec.Harnesses["opencode"].Permissions != "ask" {
		t.Fatal("OpenCode permissions should ask")
	}
	var oc struct {
		Permission string `json:"permission"`
		Model      string `json:"model"`
		Provider   map[string]struct {
			Options struct {
				APIKey string `json:"apiKey"`
			} `json:"options"`
		} `json:"provider"`
	}
	if err := json.Unmarshal(read(t, filepath.Join(roleDir, "config/opencode.json")), &oc); err != nil {
		t.Fatal(err)
	}
	if oc.Permission != "ask" || oc.Model != "{env:OPENROUTER_MODEL}" ||
		oc.Provider["openrouter"].Options.APIKey != "{env:OPENROUTER_API_KEY}" {
		t.Fatal("OpenCode config should use permission checks and environment credential references")
	}
}

func runMake(t *testing.T, dir, home, target string, overrides ...string) ([]byte, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "make", "-C", dir, target)
	cmd.Env = append(
		os.Environ(),
		"HOME="+home,
		"ROLE=team/roles/majordomo",
		"CODEX_HOME=",
		"CLAUDE_CONFIG_DIR=",
		"XDG_CONFIG_HOME=",
		"OPENCODE_CONFIG=",
	)
	cmd.Env = append(cmd.Env, overrides...)
	return cmd.CombinedOutput()
}

// Copy only the installer and role assets so the test cannot accidentally
// depend on unrelated files in the rest of the checkout.
func copyMaterializationSource(t *testing.T) string {
	t.Helper()
	sourceDir := filepath.Join(t.TempDir(), "source with spaces")
	root := repoRoot(t)
	for _, path := range []string{"Makefile", "team/team.mk", "team/scripts/materialize-role.sh", "team/roles/majordomo"} {
		copyAsset(t, filepath.Join(root, path), filepath.Join(sourceDir, path))
	}
	return sourceDir
}

func copyAsset(t *testing.T, source, destination string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		t.Fatal(err)
	}
	copyCmd := exec.CommandContext(t.Context(), "cp", "-a", source, destination)
	if output, err := copyCmd.CombinedOutput(); err != nil {
		t.Fatalf("copy: %s: %v", output, err)
	}
}

func TestMaterialization(t *testing.T) {
	for _, harness := range []string{"claude", "codex", "opencode-openrouter"} {
		t.Run(harness, func(t *testing.T) {
			// A copied source with the shared installer must work offline,
			// independently of any agents checkout, harness catalog, or daemon.
			sourceDir := copyMaterializationSource(t)
			roleDir := filepath.Join(sourceDir, "team/roles/majordomo")
			for _, custom := range []bool{false, true} {
				t.Run(map[bool]string{false: "native", true: "overrides"}[custom], func(t *testing.T) {
					home := filepath.Join(t.TempDir(), "cell home")
					configDir := filepath.Join(home, ".claude")
					policyName := "CLAUDE.md"
					skills := filepath.Join(configDir, "skills")
					var overrides []string
					switch harness {
					case "claude":
						if custom {
							configDir = filepath.Join(home, "custom claude")
							overrides = []string{"CLAUDE_CONFIG_DIR=" + configDir}
							skills = filepath.Join(configDir, "skills")
						}
					case "codex":
						configDir = filepath.Join(home, ".codex")
						if custom {
							configDir = filepath.Join(home, "custom codex")
							overrides = []string{"CODEX_HOME=" + configDir}
						}
						policyName = "AGENTS.md"
						skills = filepath.Join(home, ".agents/skills")
					case "opencode-openrouter":
						configDir = filepath.Join(home, ".config/opencode")
						if custom {
							configDir = filepath.Join(home, "custom xdg/opencode")
							overrides = []string{
								"XDG_CONFIG_HOME=" + filepath.Dir(configDir),
								"OPENCODE_CONFIG=" + filepath.Join(home, "custom settings.json"),
							}
						}
						policyName = "AGENTS.md"
						skills = filepath.Join(home, ".agents/skills")
					}
					for _, makeDir := range []string{roleDir, sourceDir} {
						if output, err := runMake(t, makeDir, home, harness, overrides...); err != nil {
							t.Fatalf("install: %s: %v", output, err)
						}
					}
					policy := filepath.Join(configDir, policyName)
					if harness == "opencode-openrouter" {
						if !bytes.Equal(read(t, policy), read(t, filepath.Join(roleDir, "AGENTS.md"))) {
							t.Fatal("native policy differs")
						}
					} else if _, err := os.Lstat(policy); !os.IsNotExist(err) {
						// Claude and Codex get role instructions at launch.
						t.Fatalf("installer wrote %s: %v", policy, err)
					}
					installed := filepath.Join(skills, "kuke-majordomo-create-cell-config")
					if info, err := os.Lstat(installed); err != nil || !info.IsDir() {
						t.Fatalf("skill is not a copied directory: %v", err)
					}
					if !bytes.Equal(
						read(t, filepath.Join(installed, "SKILL.md")),
						read(t, filepath.Join(roleDir, "skills/kuke-majordomo-create-cell-config/SKILL.md")),
					) {
						t.Fatal("skill differs")
					}
					_ = read(t, filepath.Join(installed, "references/kukeon.md"))
					if harness == "opencode-openrouter" {
						settings := filepath.Join(configDir, "opencode.json")
						if custom {
							settings = filepath.Join(home, "custom settings.json")
						}
						if !bytes.Equal(read(t, settings), read(t, filepath.Join(roleDir, "config/opencode.json"))) {
							t.Fatal("OpenCode settings differ")
						}
					}
				})
			}
		})
	}
}

// User files in the login folder never block an install and are never
// changed. OpenCode still links its instructions and settings, so a
// conflicting file there still refuses before anything is installed.
func TestConflictsPreserveHome(t *testing.T) {
	sourceDir := repoRoot(t)
	for _, tc := range []struct {
		target, userFile, absent string
		refuse                   bool
	}{
		{target: "claude", userFile: ".claude/CLAUDE.md"},
		{target: "codex", userFile: ".codex/AGENTS.md"},
		{target: "codex", userFile: ".codex/AGENTS.override.md"},
		{
			target: "opencode-openrouter", userFile: ".config/opencode/opencode.json",
			absent: ".config/opencode/AGENTS.md", refuse: true,
		},
		{
			target: "opencode-openrouter", userFile: ".config/opencode/AGENTS.md",
			absent: ".agents/skills/kuke-majordomo-create-cell-config", refuse: true,
		},
	} {
		t.Run(tc.target+"/"+tc.userFile, func(t *testing.T) {
			home := t.TempDir()
			userFile := filepath.Join(home, tc.userFile)
			if err := os.MkdirAll(filepath.Dir(userFile), 0o700); err != nil {
				t.Fatal(err)
			}
			original := []byte("user-owned content\n")
			if err := os.WriteFile(userFile, original, 0o600); err != nil {
				t.Fatal(err)
			}
			output, err := runMake(t, sourceDir, home, tc.target)
			switch {
			case tc.refuse && err == nil:
				t.Fatalf("expected conflict, got %s", output)
			case !tc.refuse && err != nil:
				t.Fatalf("user file blocked the install: %s: %v", output, err)
			}
			if !bytes.Equal(read(t, userFile), original) {
				t.Fatal("user asset changed")
			}
			if tc.absent != "" {
				if _, statErr := os.Lstat(filepath.Join(home, tc.absent)); !os.IsNotExist(statErr) {
					t.Fatalf("partial install before conflict: %v", statErr)
				}
			}
		})
	}
}

// Native installation targets must agree with the packaged Harness skill paths.
func TestHarnessContracts(t *testing.T) {
	root := repoRoot(t)
	for _, name := range []string{"claude", "codex", "opencode"} {
		t.Run(name, func(t *testing.T) {
			manifest := filepath.Join(root, "team", "harnesses", name, "harness.yaml")
			var harness struct {
				Spec struct {
					SkillPath string `yaml:"skillPath"`
				} `yaml:"spec"`
			}
			if err := yaml.Unmarshal(read(t, manifest), &harness); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(harness.Spec.SkillPath, "$HOME/") {
				t.Fatalf("unexpected skill path: %s", harness.Spec.SkillPath)
			}
			home := t.TempDir()
			if output, err := runMake(t, root, home, map[string]string{"claude": "claude", "codex": "codex", "opencode": "opencode-openrouter"}[name]); err != nil {
				t.Fatalf("root make target: %s: %v", output, err)
			}
			installed := filepath.Join(
				home,
				strings.TrimPrefix(harness.Spec.SkillPath, "$HOME/"),
				"kuke-majordomo-create-cell-config/SKILL.md",
			)
			source := filepath.Join(root, "team/roles/majordomo/skills/kuke-majordomo-create-cell-config/SKILL.md")
			if !bytes.Equal(read(t, installed), read(t, source)) {
				t.Fatal("skill not installed at harness-declared path")
			}
		})
	}
}

// visibleEntries lists a skills folder without the installer's dot-named lock.
func visibleEntries(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".") {
			names = append(names, entry.Name())
		}
	}
	return names
}

func TestMultipleRoles(t *testing.T) {
	sourceDir := copyMaterializationSource(t)
	copyAsset(t, "testdata/inspector", filepath.Join(sourceDir, "team/roles/inspector"))
	for _, harness := range []string{"claude", "codex", "opencode-openrouter"} {
		t.Run(harness, func(t *testing.T) {
			for _, role := range []string{"majordomo", "inspector"} {
				t.Run(role, func(t *testing.T) {
					home := t.TempDir()
					configDir := filepath.Join(home, ".claude")
					policy := filepath.Join(configDir, "CLAUDE.md")
					skills := filepath.Join(configDir, "skills")
					switch harness {
					case "codex":
						policy = filepath.Join(home, ".codex/AGENTS.md")
						skills = filepath.Join(home, ".agents/skills")
					case "opencode-openrouter":
						configDir = filepath.Join(home, ".config/opencode")
						policy = filepath.Join(configDir, "AGENTS.md")
						skills = filepath.Join(home, ".agents/skills")
					}
					other := filepath.Join(skills, "user-skill/SKILL.md")
					if err := os.MkdirAll(filepath.Dir(other), 0o700); err != nil {
						t.Fatal(err)
					}
					original := []byte("user skill\n")
					if err := os.WriteFile(other, original, 0o600); err != nil {
						t.Fatal(err)
					}
					for range 2 {
						if output, err := runMake(t, sourceDir, home, harness, "ROLE=team/roles/"+role); err != nil {
							t.Fatalf("install: %s: %v", output, err)
						}
					}
					roleDir := filepath.Join(sourceDir, "team/roles", role)
					if harness == "opencode-openrouter" {
						if !bytes.Equal(read(t, policy), read(t, filepath.Join(roleDir, "AGENTS.md"))) {
							t.Fatal("wrong role policy")
						}
					} else if _, err := os.Lstat(policy); !os.IsNotExist(err) {
						t.Fatalf("installer wrote %s: %v", policy, err)
					}
					entries, err := os.ReadDir(filepath.Join(roleDir, "skills"))
					if err != nil {
						t.Fatal(err)
					}
					for _, entry := range entries {
						path := filepath.Join(entry.Name(), "SKILL.md")
						if !bytes.Equal(
							read(t, filepath.Join(skills, path)),
							read(t, filepath.Join(roleDir, "skills", path)),
						) {
							t.Fatalf("wrong skill: %s", entry.Name())
						}
					}
					if installed := visibleEntries(t, skills); len(installed) != len(entries)+1 {
						t.Fatalf("unexpected skills: %v", installed)
					}
					if !bytes.Equal(read(t, other), original) {
						t.Fatal("unrelated user skill changed")
					}
					if harness == "opencode-openrouter" && role == "inspector" {
						if _, statErr := os.Lstat(filepath.Join(configDir, "opencode.json")); !os.IsNotExist(statErr) {
							t.Fatalf("config installed for role without config: %v", statErr)
						}
					}
				})
			}
		})
	}
}

// TestLegacyOperatorPathResolves keeps team/roles/operator readable. Releases
// up to v0.10.0 select that path on the main branch from `kuke team init`, and
// their kukeon-operator-* cells materialize the role from it at start, so
// removing it would break installs that have not upgraded.
func TestLegacyOperatorPathResolves(t *testing.T) {
	root := repoRoot(t)
	legacy := read(t, filepath.Join(root, "team/roles/operator/role.yaml"))
	current := read(t, filepath.Join(root, "team/roles/majordomo/role.yaml"))
	if !bytes.Equal(legacy, current) {
		t.Fatal("team/roles/operator must resolve to the majordomo role")
	}
}
