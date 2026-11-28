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

package ctr

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/gitcred/gitplan"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
)

// writeScopedSecret stages a daemon-managed Secret's bytes at the #619 storage
// layout under runPath so a secretRef resolution test can read them back.
func writeScopedSecret(t *testing.T, runPath, realm, space, stack, cell, name, value string) {
	t.Helper()
	dir := fs.SecretsDir(runPath, realm, space, stack, cell)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir secrets dir: %v", err)
	}
	path := fs.SecretPath(runPath, realm, space, stack, cell, name)
	if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
		t.Fatalf("write scoped secret: %v", err)
	}
}

func TestResolveSecretsFromFileEnvInjection(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	secretPath := filepath.Join(dir, "anthropic.key")
	if err := os.WriteFile(secretPath, []byte("sk-ant-xyz"), 0o600); err != nil {
		t.Fatalf("write source file: %v", err)
	}

	secrets := []intmodel.ContainerSecret{
		{Name: "ANTHROPIC_API_KEY", FromFile: secretPath},
	}

	got, err := resolveSecrets(secrets, filepath.Join(dir, "staging"), "")
	if err != nil {
		t.Fatalf("resolveSecrets: %v", err)
	}
	if len(got.MountAdds) != 0 {
		t.Fatalf("expected no mount adds, got %d", len(got.MountAdds))
	}
	if len(got.EnvAdds) != 1 || got.EnvAdds[0] != "ANTHROPIC_API_KEY=sk-ant-xyz" {
		t.Fatalf("unexpected env adds: %#v", got.EnvAdds)
	}
}

func TestResolveSecretsFromEnvInjection(t *testing.T) {
	t.Setenv("KUKEON_TEST_SCOPED_TOKEN", "ghp_scoped") // not parallel: t.Setenv forbids it

	secrets := []intmodel.ContainerSecret{
		{Name: "GITHUB_TOKEN", FromEnv: "KUKEON_TEST_SCOPED_TOKEN"},
	}

	got, err := resolveSecrets(secrets, t.TempDir(), "")
	if err != nil {
		t.Fatalf("resolveSecrets: %v", err)
	}
	if len(got.EnvAdds) != 1 || got.EnvAdds[0] != "GITHUB_TOKEN=ghp_scoped" {
		t.Fatalf("unexpected env adds: %#v", got.EnvAdds)
	}
}

func TestResolveSecretsFileMountMode(t *testing.T) {
	t.Parallel()

	sourceDir := t.TempDir()
	stagingDir := t.TempDir()
	sourcePath := filepath.Join(sourceDir, "tls.crt")
	if err := os.WriteFile(sourcePath, []byte("-----BEGIN CERT-----"), 0o600); err != nil {
		t.Fatalf("write source file: %v", err)
	}

	secrets := []intmodel.ContainerSecret{
		{
			Name:      "tls.crt",
			FromFile:  sourcePath,
			MountPath: "/etc/secrets/tls.crt",
		},
	}

	got, err := resolveSecrets(secrets, stagingDir, "")
	if err != nil {
		t.Fatalf("resolveSecrets: %v", err)
	}
	if len(got.EnvAdds) != 0 {
		t.Fatalf("expected no env adds, got %#v", got.EnvAdds)
	}
	if len(got.MountAdds) != 1 {
		t.Fatalf("expected 1 mount add, got %d", len(got.MountAdds))
	}
	mount := got.MountAdds[0]
	wantSource := filepath.Join(stagingDir, "tls.crt")
	if mount.Source != wantSource {
		t.Fatalf("mount source = %q want %q", mount.Source, wantSource)
	}
	if mount.Target != "/etc/secrets/tls.crt" {
		t.Fatalf("mount target = %q", mount.Target)
	}
	if !mount.ReadOnly {
		t.Fatalf("mount should be read-only")
	}

	info, err := os.Stat(wantSource)
	if err != nil {
		t.Fatalf("stat staged file: %v", err)
	}
	if info.Mode().Perm() != 0o400 {
		t.Fatalf("staged file perms = %o want 0400", info.Mode().Perm())
	}
	data, err := os.ReadFile(wantSource)
	if err != nil {
		t.Fatalf("read staged file: %v", err)
	}
	if string(data) != "-----BEGIN CERT-----" {
		t.Fatalf("staged contents = %q", data)
	}
}

func TestResolveSecretsMissingFileErrors(t *testing.T) {
	t.Parallel()

	secrets := []intmodel.ContainerSecret{
		{Name: "MISSING", FromFile: "/nonexistent/path/secret"},
	}

	_, err := resolveSecrets(secrets, t.TempDir(), "")
	if err == nil {
		t.Fatalf("expected error for missing file")
	}
	if !errors.Is(err, errdefs.ErrSecretFromFileNotFound) {
		t.Fatalf("want ErrSecretFromFileNotFound, got %v", err)
	}
}

func TestResolveSecretsMissingEnvErrors(t *testing.T) {
	t.Parallel()

	// Ensure the env var is not set.
	_ = os.Unsetenv("KUKEON_TEST_MISSING_SECRET_VAR")

	secrets := []intmodel.ContainerSecret{
		{Name: "MISSING", FromEnv: "KUKEON_TEST_MISSING_SECRET_VAR"},
	}

	_, err := resolveSecrets(secrets, t.TempDir(), "")
	if err == nil {
		t.Fatalf("expected error for missing env var")
	}
	if !errors.Is(err, errdefs.ErrSecretFromEnvNotSet) {
		t.Fatalf("want ErrSecretFromEnvNotSet, got %v", err)
	}
}

func TestResolveSecretsRejectsMultipleSources(t *testing.T) {
	t.Parallel()

	secrets := []intmodel.ContainerSecret{
		{Name: "BOTH", FromFile: "/tmp/x", FromEnv: "Y"},
	}

	_, err := resolveSecrets(secrets, t.TempDir(), "")
	if !errors.Is(err, errdefs.ErrSecretMultipleSources) {
		t.Fatalf("want ErrSecretMultipleSources, got %v", err)
	}
}

func TestResolveSecretsRejectsMissingSource(t *testing.T) {
	t.Parallel()

	secrets := []intmodel.ContainerSecret{{Name: "NOSRC"}}

	_, err := resolveSecrets(secrets, t.TempDir(), "")
	if !errors.Is(err, errdefs.ErrSecretSourceRequired) {
		t.Fatalf("want ErrSecretSourceRequired, got %v", err)
	}
}

func TestResolveSecretsRejectsRelativeMountPath(t *testing.T) {
	t.Parallel()

	secrets := []intmodel.ContainerSecret{
		{Name: "X", FromEnv: "HOME", MountPath: "relative/path"},
	}

	_, err := resolveSecrets(secrets, t.TempDir(), "")
	if !errors.Is(err, errdefs.ErrSecretMountPathNotAbsolute) {
		t.Fatalf("want ErrSecretMountPathNotAbsolute, got %v", err)
	}
}

func TestResolveSecretsEmptySliceIsNoop(t *testing.T) {
	t.Parallel()

	got, err := resolveSecrets(nil, "", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got.EnvAdds) != 0 || len(got.MountAdds) != 0 {
		t.Fatalf("expected empty result, got %#v", got)
	}
}

func TestResolveSecretsMixesEnvAndMountModes(t *testing.T) {
	sourceDir := t.TempDir()
	stagingDir := t.TempDir()
	certPath := filepath.Join(sourceDir, "tls.crt")
	if err := os.WriteFile(certPath, []byte("cert-bytes"), 0o600); err != nil {
		t.Fatalf("write cert: %v", err)
	}
	t.Setenv("KUKEON_TEST_API_KEY", "api-value")

	secrets := []intmodel.ContainerSecret{
		{Name: "API_KEY", FromEnv: "KUKEON_TEST_API_KEY"},
		{Name: "tls.crt", FromFile: certPath, MountPath: "/run/secrets/tls.crt"},
	}

	got, err := resolveSecrets(secrets, stagingDir, "")
	if err != nil {
		t.Fatalf("resolveSecrets: %v", err)
	}
	if len(got.EnvAdds) != 1 || got.EnvAdds[0] != "API_KEY=api-value" {
		t.Fatalf("env adds = %#v", got.EnvAdds)
	}
	if len(got.MountAdds) != 1 || got.MountAdds[0].Target != "/run/secrets/tls.crt" {
		t.Fatalf("mount adds = %#v", got.MountAdds)
	}
}

func TestResolveSecretsFromSecretRefEnvInjection(t *testing.T) {
	t.Parallel()

	runPath := t.TempDir()
	// Stage a kuke-system-realm-scoped Secret; the referencing container need
	// not live in that scope — the ref names its own scope coordinates.
	writeScopedSecret(t, runPath, "kuke-system", "", "", "", "anthropic-token", "sk-ant-ref")

	secrets := []intmodel.ContainerSecret{
		{
			Name:      "ANTHROPIC_AUTH_TOKEN",
			SecretRef: &intmodel.ContainerSecretRef{Name: "anthropic-token", Realm: "kuke-system"},
		},
	}

	got, err := resolveSecrets(secrets, t.TempDir(), runPath)
	if err != nil {
		t.Fatalf("resolveSecrets: %v", err)
	}
	if len(got.MountAdds) != 0 {
		t.Fatalf("expected no mount adds, got %d", len(got.MountAdds))
	}
	if len(got.EnvAdds) != 1 || got.EnvAdds[0] != "ANTHROPIC_AUTH_TOKEN=sk-ant-ref" {
		t.Fatalf("unexpected env adds: %#v", got.EnvAdds)
	}
}

func TestResolveSecretsFromSecretRefMountMode(t *testing.T) {
	t.Parallel()

	runPath := t.TempDir()
	stagingDir := t.TempDir()
	writeScopedSecret(t, runPath, "default", "ai", "agents", "claude", "tls.crt", "-----BEGIN CERT-----")

	secrets := []intmodel.ContainerSecret{
		{
			Name: "tls.crt",
			SecretRef: &intmodel.ContainerSecretRef{
				Name:  "tls.crt",
				Realm: "default",
				Space: "ai",
				Stack: "agents",
				Cell:  "claude",
			},
			MountPath: "/etc/secrets/tls.crt",
		},
	}

	got, err := resolveSecrets(secrets, stagingDir, runPath)
	if err != nil {
		t.Fatalf("resolveSecrets: %v", err)
	}
	if len(got.EnvAdds) != 0 {
		t.Fatalf("expected no env adds, got %#v", got.EnvAdds)
	}
	if len(got.MountAdds) != 1 {
		t.Fatalf("expected 1 mount add, got %d", len(got.MountAdds))
	}
	wantSource := filepath.Join(stagingDir, "tls.crt")
	if got.MountAdds[0].Source != wantSource {
		t.Fatalf("mount source = %q want %q", got.MountAdds[0].Source, wantSource)
	}
	data, err := os.ReadFile(wantSource)
	if err != nil {
		t.Fatalf("read staged file: %v", err)
	}
	if string(data) != "-----BEGIN CERT-----" {
		t.Fatalf("staged contents = %q", data)
	}
}

func TestResolveSecretsSecretRefMissingErrors(t *testing.T) {
	t.Parallel()

	secrets := []intmodel.ContainerSecret{
		{
			Name:      "ABSENT",
			SecretRef: &intmodel.ContainerSecretRef{Name: "no-such-secret", Realm: "kuke-system"},
		},
	}

	_, err := resolveSecrets(secrets, t.TempDir(), t.TempDir())
	if !errors.Is(err, errdefs.ErrSecretRefNotFound) {
		t.Fatalf("want ErrSecretRefNotFound, got %v", err)
	}
}

func TestResolveSecretsRejectsRefPlusOtherSource(t *testing.T) {
	t.Parallel()

	secrets := []intmodel.ContainerSecret{
		{
			Name:      "BOTH",
			FromEnv:   "HOME",
			SecretRef: &intmodel.ContainerSecretRef{Name: "x", Realm: "kuke-system"},
		},
	}

	_, err := resolveSecrets(secrets, t.TempDir(), t.TempDir())
	if !errors.Is(err, errdefs.ErrSecretMultipleSources) {
		t.Fatalf("want ErrSecretMultipleSources, got %v", err)
	}
}

// TestWriteSecretFileRefusesDotDotElement locks the inline guard in the secret
// staging writer: a path with a ".." element is refused with
// ErrPathEscapesScope before any temp file is created, while a directory name
// that only contains two dots is written as usual.
func TestWriteSecretFileRefusesDotDotElement(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "a..b")
	if err := os.MkdirAll(filepath.Join(parent, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}

	refused := parent + "/sub/../token"
	err := writeSecretFile(refused, "value")
	if !errors.Is(err, errdefs.ErrPathEscapesScope) {
		t.Fatalf("writeSecretFile(%q) = %v, want ErrPathEscapesScope", refused, err)
	}
	entries, readErr := os.ReadDir(parent)
	if readErr != nil {
		t.Fatal(readErr)
	}
	for _, e := range entries {
		if e.Name() != "sub" {
			t.Errorf("unexpected entry %q written under the refused path's parent", e.Name())
		}
	}

	accepted := filepath.Join(parent, "token")
	if writeErr := writeSecretFile(accepted, "value"); writeErr != nil {
		t.Fatalf("writeSecretFile(%q) = %v, want nil", accepted, writeErr)
	}
	if got, gotErr := os.ReadFile(accepted); gotErr != nil || string(got) != "value" {
		t.Fatalf("read %q = %q, %v; want \"value\"", accepted, got, gotErr)
	}
}

// realmPairSpecs returns two container specs that differ only in RealmName:
// the same space, stack, cell and container in realms prod and dev, which is
// the normal shape of a host whose realms run copies of the same cells.
func realmPairSpecs() (intmodel.ContainerSpec, intmodel.ContainerSpec) {
	base := intmodel.ContainerSpec{
		ID:           "main",
		ContainerdID: "default_app_api_main",
		SpaceName:    "default",
		StackName:    "app",
		CellName:     "api",
	}
	prod, dev := base, base
	prod.RealmName = "prod"
	dev.RealmName = "dev"
	return prod, dev
}

func TestContainerStagingDir(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	prod, dev := realmPairSpecs()

	got, err := ContainerStagingDir(prod, root)
	if err != nil {
		t.Fatalf("ContainerStagingDir: %v", err)
	}
	if want := filepath.Join(root, "prod_default_app_api_main"); got != want {
		t.Errorf("ContainerStagingDir = %q, want %q", got, want)
	}
	devDir, err := ContainerStagingDir(dev, root)
	if err != nil {
		t.Fatalf("ContainerStagingDir(dev): %v", err)
	}
	if devDir == got {
		t.Errorf("realms prod and dev share staging folder %q", got)
	}

	// An empty root means the daemon's default staging root.
	got, err = ContainerStagingDir(prod, " ")
	if err != nil {
		t.Fatalf("ContainerStagingDir (default root): %v", err)
	}
	if want := filepath.Join(DefaultSecretsStagingDir, "prod_default_app_api_main"); got != want {
		t.Errorf("ContainerStagingDir (default root) = %q, want %q", got, want)
	}

	// Falls back to the container ID when no containerd ID is assigned yet.
	noCtrdID := prod
	noCtrdID.ContainerdID = ""
	got, err = ContainerStagingDir(noCtrdID, root)
	if err != nil {
		t.Fatalf("ContainerStagingDir (no containerd id): %v", err)
	}
	if want := filepath.Join(root, "prod_main"); got != want {
		t.Errorf("ContainerStagingDir (no containerd id) = %q, want %q", got, want)
	}

	noID := noCtrdID
	noID.ID = ""
	if _, err = ContainerStagingDir(noID, root); !errors.Is(err, errdefs.ErrEmptyContainerID) {
		t.Errorf("ContainerStagingDir (no id) err = %v, want ErrEmptyContainerID", err)
	}
}

// TestContainerStagingDir_RefusesNonLocalName locks that a realm or container
// ID that would put the staging folder outside the staging root, or inside
// another container's folder, is refused rather than joined.
func TestContainerStagingDir_RefusesNonLocalName(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	base, _ := realmPairSpecs()
	cases := map[string]func(*intmodel.ContainerSpec){
		"realm with dotdot":       func(s *intmodel.ContainerSpec) { s.RealmName = "../../etc" },
		"containerd id dotdot":    func(s *intmodel.ContainerSpec) { s.ContainerdID = "x/../../../etc" },
		"containerd id separator": func(s *intmodel.ContainerSpec) { s.ContainerdID = "a/git" },
		"realm backslash":         func(s *intmodel.ContainerSpec) { s.RealmName = `prod\x` },
		"id fallback dotdot": func(s *intmodel.ContainerSpec) {
			s.ContainerdID = ""
			s.ID = "../x"
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			spec := base
			mutate(&spec)
			got, err := ContainerStagingDir(spec, root)
			if !errors.Is(err, errdefs.ErrPathEscapesScope) {
				t.Fatalf("ContainerStagingDir = (%q, %v), want ErrPathEscapesScope", got, err)
			}
			if _, gitErr := ContainerGitStagingDir(spec, root); !errors.Is(gitErr, errdefs.ErrPathEscapesScope) {
				t.Errorf("ContainerGitStagingDir err = %v, want ErrPathEscapesScope", gitErr)
			}
		})
	}
}

// TestContainerStagingDir_EmptyRealm locks that a spec with no realm never
// falls back to a realm-free (shared) folder: the builder errors, and neither
// staging path writes anything under the staging root.
func TestContainerStagingDir_EmptyRealm(t *testing.T) {
	t.Parallel()

	root := filepath.Join(t.TempDir(), "secrets")
	spec, _ := realmPairSpecs()
	spec.RealmName = ""

	if _, err := ContainerStagingDir(spec, root); !errors.Is(err, errdefs.ErrEmptyRealmID) {
		t.Fatalf("ContainerStagingDir err = %v, want ErrEmptyRealmID", err)
	}
	if _, err := ContainerGitStagingDir(spec, root); !errors.Is(err, errdefs.ErrEmptyRealmID) {
		t.Fatalf("ContainerGitStagingDir err = %v, want ErrEmptyRealmID", err)
	}
	spec.Git = &intmodel.ContainerGit{Author: &intmodel.GitIdentity{Name: "Dev", Email: "dev@example.com"}}
	mount, err := StageContainerGit(spec, t.TempDir(), root)
	if !errors.Is(err, errdefs.ErrEmptyRealmID) {
		t.Fatalf("StageContainerGit err = %v, want ErrEmptyRealmID", err)
	}
	if mount != nil {
		t.Errorf("StageContainerGit mount = %+v, want nil", mount)
	}
	if _, statErr := os.Stat(root); !os.IsNotExist(statErr) {
		t.Errorf("staging root %s was written for a realm-less spec (err=%v)", root, statErr)
	}
}

// TestResolveSecrets_NoContainerDirRefusesFileMount locks that a file-mounted
// secret with no container staging directory fails rather than being written
// somewhere shared (the env-only reuse path passes "").
func TestResolveSecrets_NoContainerDirRefusesFileMount(t *testing.T) {
	t.Parallel()

	source := filepath.Join(t.TempDir(), "tok")
	if err := os.WriteFile(source, []byte("v"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := resolveSecrets([]intmodel.ContainerSecret{
		{Name: "TOKEN", FromFile: source, MountPath: "/run/secrets/token"},
	}, "", "")
	if !errors.Is(err, errdefs.ErrSecretStagingFailed) {
		t.Fatalf("err = %v, want ErrSecretStagingFailed", err)
	}
}

// TestStaging_RealmsDoNotShare is the #1723 regression: two containers that
// differ only in realm get different file-secret mount sources and different
// git staging folders, and staging one leaves the other's files untouched.
func TestStaging_RealmsDoNotShare(t *testing.T) {
	t.Parallel()

	root := filepath.Join(t.TempDir(), "secrets")
	runPath := t.TempDir()
	sources := t.TempDir()
	prod, dev := realmPairSpecs()

	stage := func(spec intmodel.ContainerSpec, value, email string) (string, string) {
		t.Helper()
		source := filepath.Join(sources, spec.RealmName)
		if err := os.WriteFile(source, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
		dir, err := ContainerStagingDir(spec, root)
		if err != nil {
			t.Fatalf("ContainerStagingDir(%s): %v", spec.RealmName, err)
		}
		resolved, err := resolveSecrets([]intmodel.ContainerSecret{
			{Name: "TOKEN", FromFile: source, MountPath: "/run/secrets/token"},
		}, dir, "")
		if err != nil {
			t.Fatalf("resolveSecrets(%s): %v", spec.RealmName, err)
		}
		if len(resolved.MountAdds) != 1 {
			t.Fatalf("resolveSecrets(%s) mounts = %+v, want 1", spec.RealmName, resolved.MountAdds)
		}
		spec.Git = &intmodel.ContainerGit{Author: &intmodel.GitIdentity{Name: spec.RealmName, Email: email}}
		gitMount, err := StageContainerGit(spec, runPath, root)
		if err != nil {
			t.Fatalf("StageContainerGit(%s): %v", spec.RealmName, err)
		}
		if gitMount == nil {
			t.Fatalf("StageContainerGit(%s) returned no mount", spec.RealmName)
		}
		return resolved.MountAdds[0].Source, gitMount.Source
	}
	read := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		return string(data)
	}

	prodSecret, prodGit := stage(prod, "prod-value", "prod@example.com")
	prodConfig := read(filepath.Join(prodGit, gitplan.ConfigFile))
	devSecret, devGit := stage(dev, "dev-value", "dev@example.com")

	if prodSecret == devSecret {
		t.Errorf("file-secret mount source shared across realms: %s", prodSecret)
	}
	if prodGit == devGit {
		t.Errorf("git staging folder shared across realms: %s", prodGit)
	}
	if got := read(prodSecret); got != "prod-value" {
		t.Errorf("prod file secret = %q after staging dev, want %q", got, "prod-value")
	}
	if got := read(devSecret); got != "dev-value" {
		t.Errorf("dev file secret = %q, want %q", got, "dev-value")
	}
	if got := read(filepath.Join(prodGit, gitplan.ConfigFile)); got != prodConfig {
		t.Errorf("prod gitconfig changed after staging dev:\n%s", got)
	}
	if strings.Contains(prodConfig, "dev@example.com") || !strings.Contains(prodConfig, "prod@example.com") {
		t.Errorf("prod gitconfig carries the wrong identity:\n%s", prodConfig)
	}
	if got := read(filepath.Join(devGit, gitplan.ConfigFile)); !strings.Contains(got, "dev@example.com") {
		t.Errorf("dev gitconfig lacks its identity:\n%s", got)
	}

	// File secrets and the git bundle of one container share one folder.
	for _, pair := range [][2]string{{prodSecret, prodGit}, {devSecret, devGit}} {
		if filepath.Dir(pair[0]) != filepath.Dir(pair[1]) {
			t.Errorf("file secret %s and git bundle %s are in different container folders", pair[0], pair[1])
		}
	}
}
