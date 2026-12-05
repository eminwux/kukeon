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

package cellconfig

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/eminwux/kukeon/internal/errdefs"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// envNameRE is the shape of an environment variable a Config names: in a
// spec.env entry or as a secret fill's envName.
var envNameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ValidateEnv checks the parts of a Config that set the attachable container's
// environment (issue #1911): every spec.env entry is a `KEY=VALUE` pair with a
// valid name, no name repeats, and each secret fill's envName is a valid name
// that neither another fill nor spec.env uses. Whether a fill may state an
// envName at all depends on the blueprint (ValidateSlotFill).
func ValidateEnv(cfg v1beta1.CellConfigDoc) error {
	keys := map[string]struct{}{}
	for i, entry := range cfg.Spec.Env {
		key, _, ok := strings.Cut(entry, "=")
		if !ok || !envNameRE.MatchString(key) {
			return fmt.Errorf("%w: spec.env[%d] %q: want KEY=VALUE", errdefs.ErrConfigEnv, i, entry)
		}
		if _, dup := keys[key]; dup {
			return fmt.Errorf("%w: spec.env sets %q twice", errdefs.ErrConfigEnv, key)
		}
		keys[key] = struct{}{}
	}
	owners := map[string]string{}
	for _, slot := range slices.Sorted(maps.Keys(cfg.Spec.Secrets)) {
		envName := strings.TrimSpace(cfg.Spec.Secrets[slot].EnvName)
		if envName == "" {
			continue
		}
		if !envNameRE.MatchString(envName) {
			return fmt.Errorf("%w: secrets[%q].envName %q is not an environment variable name",
				errdefs.ErrConfigSecretFillEnvName, slot, envName)
		}
		if other, dup := owners[envName]; dup {
			return fmt.Errorf("%w: secrets[%q] and secrets[%q] both deliver %s",
				errdefs.ErrConfigSecretFillEnvName, other, slot, envName)
		}
		if _, set := keys[envName]; set {
			return fmt.Errorf("%w: secrets[%q] delivers %s, which spec.env also sets",
				errdefs.ErrConfigSecretFillEnvName, slot, envName)
		}
		owners[envName] = slot
	}
	return nil
}

// applyConfigEnv layers the Config's spec.env over the attachable container's
// environment (issue #1911). It runs after the blueprint's environment is in
// place and before a cell's own `--env` (ApplyEnvOverrides), so the order is
// blueprint, then Config, then cell, a later one winning for the same name.
// The other containers are left as they are. With no attachable container
// there is nowhere to set them.
func applyConfigEnv(spec *v1beta1.CellSpec, env []string) {
	if len(env) == 0 {
		return
	}
	if idx := ResolveAttachableContainerIndex(*spec); idx >= 0 {
		spec.Containers[idx].Env = MergeEnv(spec.Containers[idx].Env, env)
	}
}

// addConfigSecrets delivers the Config's fills for slots the blueprint does not
// declare (issue #1911) to the attachable container, each as the environment
// variable its envName names. ValidateSlotFill has already checked that every
// such fill states an envName. A destination the container already uses is a
// conflict.
func addConfigSecrets(spec *v1beta1.CellSpec, cfg v1beta1.CellConfigDoc, declared map[string]struct{}) error {
	var names []string
	for name := range cfg.Spec.Secrets {
		if _, ok := declared[strings.TrimSpace(name)]; !ok {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	slices.Sort(names)
	idx := ResolveAttachableContainerIndex(*spec)
	if idx < 0 {
		return fmt.Errorf("%w: secret slot %q: the cell has no attachable container to deliver %s to",
			errdefs.ErrConfigSecretFillEnvName, names[0], cfg.Spec.Secrets[names[0]].EnvName)
	}
	c := &spec.Containers[idx]
	secrets := slices.Clone(c.Secrets)
	for _, name := range names {
		fill := cfg.Spec.Secrets[name]
		if fill.SecretRef == nil {
			return fmt.Errorf("%w: container %q secret slot %q (fill has no secretRef)",
				errdefs.ErrConfigRequiredSlotUnfilled, c.ID, name)
		}
		envName := strings.TrimSpace(fill.EnvName)
		for _, existing := range secrets {
			if strings.TrimSpace(existing.MountPath) == "" && strings.TrimSpace(existing.Name) == envName {
				return fmt.Errorf("%w: secret slot %q: container %q already receives a secret as %s",
					errdefs.ErrConfigSecretFillEnvName, name, c.ID, envName)
			}
		}
		for _, entry := range c.Env {
			if key, _, _ := strings.Cut(entry, "="); key == envName {
				return fmt.Errorf("%w: secret slot %q: container %q already sets %s",
					errdefs.ErrConfigSecretFillEnvName, name, c.ID, envName)
			}
		}
		ref := *fill.SecretRef
		secrets = append(secrets, v1beta1.ContainerSecret{Name: envName, SecretRef: &ref})
	}
	c.Secrets = secrets
	return nil
}
