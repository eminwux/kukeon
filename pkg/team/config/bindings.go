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

package config

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/eminwux/kukeon/internal/util/naming"
)

// ValidName reports whether a name can safely identify a resource and appear in
// copied launch templates. Shell metacharacters and path traversal are excluded.
// It is kukeon's one name rule for every path segment under the metadata tree
// (naming.NamePattern, issue #1719).
func ValidName(value string) bool {
	return naming.IsValidName(value)
}

// ValidScopeName is ValidName for a realm, space, stack or cell coordinate:
// it names a scope, so '.' is refused (naming.ScopeNamePattern, issue #1739).
func ValidScopeName(value string) bool {
	return naming.IsValidScopeName(value)
}

// SafePath permits absolute Unix paths suitable for unquoted template paths.
func SafePath(value string) bool {
	return path.IsAbs(value) && path.Clean(value) == value &&
		regexp.MustCompile(`^/[A-Za-z0-9_./-]+$`).MatchString(value)
}

func validateBindings(s *Spec) error {
	if err := ValidateSecrets("spec.secrets", s.Secrets); err != nil {
		return err
	}
	return validateParameters(s)
}

// ValidateSecrets checks a binding list reported under field, e.g. spec.secrets.
func ValidateSecrets(field string, bindings []SecretBinding) error {
	secrets := map[string]bool{}
	for i, binding := range bindings {
		item := fmt.Sprintf("%s[%d]", field, i)
		if err := unique(item+".name", binding.Name, secrets); err != nil {
			return err
		}
		if err := validateSecret(item, binding); err != nil {
			return err
		}
	}
	return nil
}

// DefaultSecretBinding binds a requirement to a same-named runtime secret in
// realm, exposed as the upper-snake-cased requirement (gh-token -> GH_TOKEN).
func DefaultSecretBinding(name, realm string) (SecretBinding, error) {
	env := strings.ToUpper(strings.NewReplacer("-", "_", ".", "_").Replace(name))
	binding := SecretBinding{Name: name, SecretRef: SecretRef{Name: name, Realm: realm}, EnvName: env}
	if err := validateSecret("secret "+name, binding); err != nil {
		return SecretBinding{}, fmt.Errorf("%w; bind it explicitly in spec.secrets", err)
	}
	return binding, nil
}

func validateSecret(field string, binding SecretBinding) error {
	ref := binding.SecretRef
	if !ValidName(binding.Name) || !ValidName(ref.Name) || !ValidScopeName(ref.Realm) ||
		(ref.Space != "" && !ValidScopeName(ref.Space)) || (ref.Stack != "" && !ValidScopeName(ref.Stack)) ||
		(ref.Cell != "" && !ValidScopeName(ref.Cell)) {
		return fmt.Errorf("%s: require valid requirement, secret name, and scope", field)
	}
	if (ref.Stack != "" && ref.Space == "") || (ref.Cell != "" && ref.Stack == "") {
		return fmt.Errorf("%s.secretRef: deeper scope requires all parent coordinates", field)
	}
	if !validEnv(binding.EnvName) {
		return fmt.Errorf("%s.envName: require an environment variable identifier", field)
	}
	if src := binding.Source; src != nil {
		if (src.Env == "") == (src.File == "") {
			return fmt.Errorf("%s.source: require exactly one env or file declaration", field)
		}
		if src.Env != "" && !validEnv(src.Env) {
			return fmt.Errorf("%s.source.env: require an environment variable identifier", field)
		}
		if src.File != "" && !path.IsAbs(src.File) {
			return fmt.Errorf("%s.source.file: require an absolute path", field)
		}
	}
	return nil
}

func validateParameters(s *Spec) error {
	for name := range s.Parameters {
		if !validEnv(name) {
			return errors.New("spec.parameters: require environment variable identifiers")
		}
		for _, secret := range s.Secrets {
			if strings.EqualFold(name, secret.EnvName) {
				return errors.New("spec.parameters: secret destinations must use structural secret bindings")
			}
		}
	}
	// The role installer accepts only true or false (#1876); empty is unset.
	if value := s.Parameters[ParamCleanSkills]; value != "" && !ValidCleanSkills(value) {
		return fmt.Errorf("spec.parameters: %s must be true or false, got %q", ParamCleanSkills, value)
	}
	return nil
}

func validEnv(value string) bool {
	return regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`).MatchString(value)
}
