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

package naming_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/util/naming"
)

func TestValidateHierarchyName(t *testing.T) {
	kinds := []string{"space", "stack", "cell", "container"}

	tests := []struct {
		name      string
		input     string
		wantErr   error
		wantValid bool
	}{
		{name: "alphanumeric legal", input: "alpha-1", wantValid: true},
		{name: "single char legal", input: "a", wantValid: true},
		{name: "dashes legal", input: "team-alpha-1", wantValid: true},
		{name: "empty rejected", input: "", wantErr: errdefs.ErrInvalidName},
		{name: "whitespace-only rejected", input: "   ", wantErr: errdefs.ErrInvalidName},
		{
			name:    "underscore rejected (containerd ID parser collision)",
			input:   "team_alpha",
			wantErr: errdefs.ErrInvalidName,
		},
		{
			name:    "underscore in middle rejected",
			input:   "a_b",
			wantErr: errdefs.ErrInvalidName,
		},
		{
			name:    "underscore alone rejected",
			input:   "_",
			wantErr: errdefs.ErrInvalidName,
		},
		{
			name:    "slash rejected (cgroup path injection)",
			input:   "team/alpha",
			wantErr: errdefs.ErrInvalidName,
		},
		{
			name:    "leading slash rejected",
			input:   "/team",
			wantErr: errdefs.ErrInvalidName,
		},
		{
			name:    "slash alone rejected",
			input:   "/",
			wantErr: errdefs.ErrInvalidName,
		},
		// Issue #1719: the shared name rule.
		{name: "dot rejected", input: ".", wantErr: errdefs.ErrInvalidName},
		{name: "dot-dot rejected", input: "..", wantErr: errdefs.ErrInvalidName},
		{name: "leading dot rejected", input: ".x", wantErr: errdefs.ErrInvalidName},
		{name: "upper case rejected", input: "A", wantErr: errdefs.ErrInvalidName},
		{name: "inner space rejected", input: "a b", wantErr: errdefs.ErrInvalidName},
		{name: "backslash rejected", input: `a\b`, wantErr: errdefs.ErrInvalidName},
		{name: "NUL rejected", input: "a\x00b", wantErr: errdefs.ErrInvalidName},
		// Issue #1739: the scope rule refuses '.'.
		{name: "inner dot rejected", input: "a.b", wantErr: errdefs.ErrInvalidName},
		{name: "instance-suffix dot rejected", input: "default.dev", wantErr: errdefs.ErrInvalidName},
		{name: "cgroup control file rejected", input: "memory.max", wantErr: errdefs.ErrInvalidName},
		{name: "double dash legal", input: "a--b", wantValid: true},
	}

	for _, kind := range kinds {
		for _, tt := range tests {
			t.Run(kind+"/"+tt.name, func(t *testing.T) {
				err := naming.ValidateHierarchyName(kind, tt.input)
				if tt.wantValid {
					if err != nil {
						t.Errorf("ValidateHierarchyName(%q, %q) = %v, want nil", kind, tt.input, err)
					}
					return
				}
				if err == nil {
					t.Fatalf("ValidateHierarchyName(%q, %q) = nil, want error %v", kind, tt.input, tt.wantErr)
				}
				if !errors.Is(err, tt.wantErr) {
					t.Errorf(
						"ValidateHierarchyName(%q, %q) = %v, want errors.Is(_, %v)",
						kind,
						tt.input,
						err,
						tt.wantErr,
					)
				}
				// Error message must name the kind so the operator knows which
				// input was rejected.
				if !strings.Contains(err.Error(), kind) {
					t.Errorf("ValidateHierarchyName(%q, %q) = %q, want error containing kind %q",
						kind, tt.input, err.Error(), kind)
				}
			})
		}
	}
}

func TestValidateHierarchyName_RejectsEmptyKind(t *testing.T) {
	if err := naming.ValidateHierarchyName("", "foo"); err == nil {
		t.Fatal("ValidateHierarchyName(\"\", \"foo\") = nil, want error")
	}
	if err := naming.ValidateHierarchyName("   ", "foo"); err == nil {
		t.Fatal("ValidateHierarchyName(\"   \", \"foo\") = nil, want error")
	}
}

// TestValidateName pins the general rule for kinds that keep '.' (issue #1739):
// Secret, Volume, CellConfig, CellBlueprint, Team and Source names.
func TestValidateName(t *testing.T) {
	for _, input := range []string{"a.b", "default.dev", "memory.max", "my.app", "alpha-1"} {
		if err := naming.ValidateName("config", input); err != nil {
			t.Errorf("ValidateName(config, %q) = %v, want nil", input, err)
		}
	}
	for _, input := range []string{"", " ", ".", "..", ".x", "a_b", "a/b", "A", "a."} {
		err := naming.ValidateName("config", input)
		if !errors.Is(err, errdefs.ErrInvalidName) {
			t.Errorf("ValidateName(config, %q) = %v, want errors.Is(_, ErrInvalidName)", input, err)
		}
	}
}

// TestValidateContainerName pins the reserved root container name (issue
// #1739): a workload container named "root" is refused, the cell's root
// container keeps it, and the scope rule still applies to both.
func TestValidateContainerName(t *testing.T) {
	tests := []struct {
		id        string
		root      bool
		wantValid bool
	}{
		{id: "root", root: false},
		{id: " root ", root: false},
		{id: "root", root: true, wantValid: true},
		{id: "work", root: false, wantValid: true},
		{id: "work", root: true, wantValid: true},
		{id: "rooted", root: false, wantValid: true},
		{id: "a.b", root: false},
		{id: "a.b", root: true},
	}
	for _, tt := range tests {
		err := naming.ValidateContainerName(tt.id, tt.root)
		if tt.wantValid {
			if err != nil {
				t.Errorf("ValidateContainerName(%q, %v) = %v, want nil", tt.id, tt.root, err)
			}
			continue
		}
		if !errors.Is(err, errdefs.ErrInvalidName) {
			t.Errorf("ValidateContainerName(%q, %v) = %v, want errors.Is(_, ErrInvalidName)", tt.id, tt.root, err)
		}
	}
}
