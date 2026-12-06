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

package naming

import (
	"regexp"
	"strings"
)

// NamePattern is the general rule for every name kukeon joins into a path
// segment under <RunPath>/data (issue #1719). Secret, CellBlueprint, CellConfig,
// Volume, Team and Source names use it as is; realm, space, stack, cell and
// container names use the stricter ScopeNamePattern (issue #1739).
//
// Lower-case letters and digits, with '.' and '-' allowed only between them.
// That excludes ".", "..", a leading dot (so a name can never shadow the
// secrets sidecars .types/, .meta/ or .secret-*.tmp), '_' (the containerd ID
// separator, and what keeps kukeon's own scope entries apart from child scopes),
// '/', '\', whitespace, NUL and upper case.
const NamePattern = `^[a-z0-9]+([a-z0-9.-]*[a-z0-9])?$`

var nameRE = regexp.MustCompile(NamePattern)

// IsValidName reports whether value satisfies NamePattern. The value is
// checked as given: callers that trim input trim it first.
func IsValidName(value string) bool {
	return nameRE.MatchString(value)
}

// ValidSecretName reports whether name, as given, is a name the daemon stores
// a secret under: NamePattern, which the daemon enforces with
// errdefs.ErrSecretCoordUnsafe. kuke serve and the connectors check a secret
// name with it before any work, so they refuse up front what the daemon
// would refuse later (issue #1979).
func ValidSecretName(name string) bool {
	return IsValidName(name)
}

// SecretNameRule describes ValidSecretName's rule for error messages.
const SecretNameRule = "a secret name is lower-case letters and digits, with '.' and '-' only between them"

// IsValidSegment is IsValidName for an optional name segment: an empty value
// is legal (the segment is unset), anything else must be a valid name.
func IsValidSegment(value string) bool {
	return value == "" || IsValidName(value)
}

// IsValidScopeSegment is IsValidSegment for an optional scope coordinate
// (realm, space, stack, cell) of a stored resource: it names a scope, so a set
// value must satisfy ScopeNamePattern (issue #1739).
func IsValidScopeSegment(value string) bool {
	return value == "" || IsValidScopeName(value)
}

// ScopeNamePattern is the rule for realm, space, stack, cell and container
// names: NamePattern without '.' (issue #1739). A scope name becomes part of a
// containerd namespace (<realm> + the instance suffix, e.g. ".kukeon.io") and of
// a cgroup directory. With '.' allowed, realm "default.dev" on the "kukeon.io"
// instance would share the namespace of realm "default" on the "dev.kukeon.io"
// instance, and a scope named "memory.max" or "cgroup.procs" would be the name
// of a kernel control file in its parent cgroup.
const ScopeNamePattern = `^[a-z0-9]+([a-z0-9-]*[a-z0-9])?$`

var scopeNameRE = regexp.MustCompile(ScopeNamePattern)

// IsValidScopeName reports whether value satisfies ScopeNamePattern. The value
// is checked as given: callers that trim input trim it first.
func IsValidScopeName(value string) bool {
	return scopeNameRE.MatchString(value)
}

// ScopeNameFrom maps a name that satisfies NamePattern (a CellConfig or
// CellBlueprint name, say) onto ScopeNamePattern by replacing each '.' with
// '-', for a scope name derived from a non-scope name (issue #1739). Other
// characters are left alone, so an invalid input stays invalid.
func ScopeNameFrom(name string) string {
	return strings.ReplaceAll(name, ".", "-")
}

// nameRuleHint is appended to invalid-name errors so the operator sees the rule.
const nameRuleHint = "must be lower-case letters and digits, with '.' or '-' only between them"

// scopeNameRuleHint is nameRuleHint for ScopeNamePattern.
const scopeNameRuleHint = "must be lower-case letters and digits, with '-' only between them"
