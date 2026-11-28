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
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/eminwux/kukeon/internal/consts"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/secretstore"
)

// DefaultSecretsStagingDir is the host directory the daemon uses to stage
// file-mounted secrets before bind-mounting them into containers. The
// directory lives under /run so contents are ephemeral across reboots on
// typical deployments.
const DefaultSecretsStagingDir = "/run/kukeon/" + consts.KukeonSecretsStagingSubdir

// dotDotElement matches a ".." element of a slash-separated path, and not a
// name that merely contains two dots.
var dotDotElement = regexp.MustCompile(`(^|/)\.\.(/|$)`)

// SecretsStagingDir returns the staging directory of a daemon serving on
// socketPath: the secrets directory beside its socket. kukeond runs in a cell
// that bind-mounts only its socket directory from the host, and containerd
// resolves a container's bind-mount sources on the host, so a staging
// directory anywhere else exists only inside the daemon's own container and
// every cell with a file-mounted secret or a git block fails to start. On a
// standard host the socket is /run/kukeon/kukeond.sock and the result is
// DefaultSecretsStagingDir, which is also the result for an empty socketPath
// (a process that does not know the daemon's socket).
func SecretsStagingDir(socketPath string) string {
	if strings.TrimSpace(socketPath) == "" {
		return DefaultSecretsStagingDir
	}
	return filepath.Join(filepath.Dir(socketPath), consts.KukeonSecretsStagingSubdir)
}

// secretFileMode is the mode applied to staged secret files that are bind-
// mounted into containers. Fixed at 0400 per the Container-secret contract.
const secretFileMode os.FileMode = 0o400

// resolvedSecrets captures the side effects produced by resolveSecrets —
// environment-variable entries ("NAME=value") to append to the container env
// and bind mounts that expose file-mounted secrets at their declared mount
// path.
type resolvedSecrets struct {
	EnvAdds   []string
	MountAdds []intmodel.VolumeMount
}

// resolveSecrets reads each declared ContainerSecret from its source — a host
// file (fromFile), a daemon-host env var (fromEnv), or a daemon-managed
// kind: Secret (secretRef, issue #623) — and returns env-var strings plus bind
// mounts for file mode. Resolved values never appear in the returned strings
// beyond the env entries themselves; callers must not log EnvAdds.
//
// stagingDir is the host directory under which per-container secret files
// are written (mode 0400). The directory is created on demand. runPath is the
// daemon's RunPath, used to locate secretRef material under the referenced
// scope's secrets tree (the same <RunPath>/data/<scope>/_secrets/<name> layout
// the storage primitive writes — issue #619); callers that declare no
// secretRef may pass "".
func resolveSecrets(
	containerdID string,
	secrets []intmodel.ContainerSecret,
	stagingDir string,
	runPath string,
) (resolvedSecrets, error) {
	var out resolvedSecrets
	if len(secrets) == 0 {
		return out, nil
	}
	if strings.TrimSpace(stagingDir) == "" {
		stagingDir = DefaultSecretsStagingDir
	}

	var perContainerDir string
	for i, s := range secrets {
		name := strings.TrimSpace(s.Name)
		fromFile := strings.TrimSpace(s.FromFile)
		fromEnv := strings.TrimSpace(s.FromEnv)
		mountPath := strings.TrimSpace(s.MountPath)

		if name == "" {
			return resolvedSecrets{}, fmt.Errorf("%w (secrets[%d])", errdefs.ErrSecretNameRequired, i)
		}
		// Exactly one of fromFile / fromEnv / secretRef must be set. This is
		// already enforced by the apply parser, but the runner is reachable
		// from reconcile paths that bypass apply, so re-check defensively.
		sources := 0
		if fromFile != "" {
			sources++
		}
		if fromEnv != "" {
			sources++
		}
		if s.SecretRef != nil {
			sources++
		}
		switch {
		case sources == 0:
			return resolvedSecrets{}, fmt.Errorf(
				"%w (secrets[%d] %q)", errdefs.ErrSecretSourceRequired, i, name,
			)
		case sources > 1:
			return resolvedSecrets{}, fmt.Errorf(
				"%w (secrets[%d] %q)", errdefs.ErrSecretMultipleSources, i, name,
			)
		}
		if mountPath != "" && !filepath.IsAbs(mountPath) {
			return resolvedSecrets{}, fmt.Errorf(
				"%w (secrets[%d] %q mountPath %q)",
				errdefs.ErrSecretMountPathNotAbsolute, i, name, mountPath,
			)
		}

		value, err := readSecretValue(s, runPath)
		if err != nil {
			return resolvedSecrets{}, err
		}

		if mountPath == "" {
			out.EnvAdds = append(out.EnvAdds, name+"="+value)
			continue
		}

		if perContainerDir == "" {
			perContainerDir = filepath.Join(stagingDir, containerdID)
			if mkErr := os.MkdirAll(perContainerDir, 0o700); mkErr != nil {
				return resolvedSecrets{}, fmt.Errorf(
					"%w (secrets[%d] %q): %w",
					errdefs.ErrSecretStagingFailed, i, name, mkErr,
				)
			}
		}

		stagedPath := filepath.Join(perContainerDir, name)
		if writeErr := writeSecretFile(stagedPath, value); writeErr != nil {
			return resolvedSecrets{}, fmt.Errorf(
				"%w (secrets[%d] %q): %w",
				errdefs.ErrSecretStagingFailed, i, name, writeErr,
			)
		}

		out.MountAdds = append(out.MountAdds, intmodel.VolumeMount{
			Source:   stagedPath,
			Target:   mountPath,
			ReadOnly: true,
		})
	}

	return out, nil
}

func readSecretValue(s intmodel.ContainerSecret, runPath string) (string, error) {
	name := strings.TrimSpace(s.Name)
	fromFile := strings.TrimSpace(s.FromFile)
	fromEnv := strings.TrimSpace(s.FromEnv)

	switch {
	case s.SecretRef != nil:
		return readSecretRefValue(*s.SecretRef, runPath, name)
	case fromFile != "":
		data, err := os.ReadFile(fromFile)
		if err != nil {
			if os.IsNotExist(err) {
				return "", fmt.Errorf(
					"%w (secret %q path %q)",
					errdefs.ErrSecretFromFileNotFound, name, fromFile,
				)
			}
			return "", fmt.Errorf("failed to read secret %q from %q: %w", name, fromFile, err)
		}
		return string(data), nil
	default:
		value, ok := os.LookupEnv(fromEnv)
		if !ok {
			return "", fmt.Errorf(
				"%w (secret %q env %q)",
				errdefs.ErrSecretFromEnvNotSet, name, fromEnv,
			)
		}
		return value, nil
	}
}

// readSecretRefValue reads a daemon-managed kind: Secret's bytes from its
// scope's storage tree (issue #619 layout, fs.SecretPath). A missing file
// surfaces ErrSecretRefNotFound naming the referenced secret and its expected
// scope path; the path lets the operator confirm the scope, but the bytes are
// never logged. Issue #623.
func readSecretRefValue(ref intmodel.ContainerSecretRef, runPath, name string) (string, error) {
	spec, err := secretstore.Read(runPath, ref)
	if err != nil {
		return "", fmt.Errorf("secret %q: %w", name, err)
	}
	if spec.EffectiveType() != intmodel.SecretTypeOpaque {
		return "", fmt.Errorf(
			"%w (secret %q ref %q is %s)", errdefs.ErrSecretTypedRef, name, ref.Name, spec.Type)
	}
	return spec.Data, nil
}

// writeSecretFile writes the secret value atomically with 0400 perms so the
// final file is never briefly world-readable. The caller is responsible for
// the parent directory's creation and permissions.
//
// The caller builds path with filepath.Join, which leaves no ".." element in
// an absolute path. A path with one is refused anyway, inline so the check
// dominates the temp and target paths, both for defense in depth and for
// static path-injection analysis (CodeQL go/path-injection).
func writeSecretFile(path, value string) error {
	if dotDotElement.MatchString(path) {
		return fmt.Errorf("%w: %q has a \"..\" element", errdefs.ErrPathEscapesScope, path)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".secret-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() {
		// Best-effort cleanup if rename didn't succeed.
		_ = os.Remove(tmpPath)
	}()
	if _, writeErr := tmp.WriteString(value); writeErr != nil {
		_ = tmp.Close()
		return writeErr
	}
	if chmodErr := tmp.Chmod(secretFileMode); chmodErr != nil {
		_ = tmp.Close()
		return chmodErr
	}
	if closeErr := tmp.Close(); closeErr != nil {
		return closeErr
	}
	return os.Rename(tmpPath, path)
}
