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
	"bytes"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const tmpfsTeam = `apiVersion: v1beta1
kind: Team
metadata: {name: kukeon, realm: default}
spec:
  roles:
    - name: dev
      source: agents
      path: dev
      needs: { image: [go, root] }
      tmpfs:
        - { path: /var/lib/containerd, size: 8Gi }
        - { path: /scratch, size: "1048576" }
    - name: rev
      source: agents
      path: rev
`

// TestRoleTmpfsRoundTrip: a role entry's tmpfs decodes, survives Declaration
// and marshals back as written (issue #1717).
func TestRoleTmpfsRoundTrip(t *testing.T) {
	team, err := DecodeTeam(strings.NewReader(tmpfsTeam))
	if err != nil {
		t.Fatal(err)
	}
	want := []RoleTmpfs{{Path: "/var/lib/containerd", Size: "8Gi"}, {Path: "/scratch", Size: "1048576"}}
	if !reflect.DeepEqual(team.Spec.Roles[0].Tmpfs, want) || team.Spec.Roles[1].Tmpfs != nil {
		t.Fatalf("tmpfs = %+v", team.Spec.Roles)
	}
	stored, err := Declaration(team)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := yaml.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte("size: 8Gi")) || bytes.Count(raw, []byte("tmpfs:")) != 1 {
		t.Fatalf("marshalled team:\n%s", raw)
	}
	again, err := DecodeTeam(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(again.Spec.Roles, stored.Spec.Roles) {
		t.Fatalf("round trip:\n%s", raw)
	}
	if err = ValidateTeam(again); err != nil {
		t.Fatal(err)
	}
}

// TestRoleTmpfsValidation: a relative path, a missing, zero, negative or
// unparseable size and a duplicate path are rejected naming the team, the
// role entry and the path.
func TestRoleTmpfsValidation(t *testing.T) {
	const field = `team "kukeon": spec.roles[0] (dev).tmpfs[0]`
	for _, tc := range []struct{ name, from, to, want string }{
		{"relative", "path: /var/lib/containerd,", "path: var/lib/containerd,", field + `.path: path "var/lib/containerd"`},
		{"unclean", "path: /var/lib/containerd,", "path: /var/lib/containerd/,", field + `.path: path "/var/lib/containerd/"`},
		{"no size", "/var/lib/containerd, size: 8Gi }", "/var/lib/containerd }", field + `.size: path "/var/lib/containerd": a size is required`},
		{"zero", "size: 8Gi", "size: 0Gi", field + `.size: path "/var/lib/containerd": size "0Gi"`},
		{"negative", "size: 8Gi", "size: -8Gi", field + `.size: path "/var/lib/containerd": size "-8Gi"`},
		{"unit", "size: 8Gi", "size: 8GB", field + `.size: path "/var/lib/containerd": size "8GB"`},
		{"overflow", "size: 8Gi", "size: 9999999999999Ti", field + `.size: path "/var/lib/containerd": size "9999999999999Ti" is too large`},
		{
			"duplicate", "path: /scratch,", "path: /var/lib/containerd,",
			`team "kukeon": spec.roles[0] (dev).tmpfs[1].path: path "/var/lib/containerd" is listed twice`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := strings.Replace(tmpfsTeam, tc.from, tc.to, 1)
			if doc == tmpfsTeam {
				t.Fatal("the replacement did not apply")
			}
			if _, err := DecodeTeam(strings.NewReader(doc)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{
		"1": 1, "8589934592": 8 << 30, "512Ki": 512 << 10, "512Mi": 512 << 20, "4Gi": 4 << 30,
		"8Gi": 8589934592, "1Ti": 1 << 40,
	} {
		got, err := ParseSize(in)
		if err != nil || got != want {
			t.Errorf("ParseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "0", "0Mi", "-1", "Gi", "1.5Gi", "8G", "8gi", "8 Gi", "9223372036854775808", "8388608Ti"} {
		if got, err := ParseSize(in); err == nil {
			t.Errorf("ParseSize(%q) = %d, want an error", in, got)
		}
	}
}

// TestDefaultsRoleTmpfsRejected: a TeamDefaults role declares no tmpfs, as
// the authored and the stored check both say.
func TestDefaultsRoleTmpfsRejected(t *testing.T) {
	cfg := EmptyDefaults(DefaultRealm)
	cfg.Spec.Defaults = Defaults{
		Sources:   []Source{{Name: "agents", URL: "https://example.test/agents", Branch: "main"}},
		Harnesses: []Harness{{Name: "claude"}},
		Roles: []Role{
			{
				Name: "dev", Source: "agents", Path: "dev",
				Tmpfs: []RoleTmpfs{{Path: "/var/lib/containerd", Size: "8Gi"}},
			},
		},
	}
	const want = "spec.defaults.roles[0] (dev).tmpfs: a TeamDefaults role declares no tmpfs"
	if err := Validate(cfg); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Validate: %v", err)
	}
	cfg.Spec.Defaults.Sources = nil
	if err := ValidateStoredDefaults(cfg); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("ValidateStoredDefaults: %v", err)
	}
	cfg.Spec.Defaults.Roles[0].Tmpfs = nil
	if err := ValidateStoredDefaults(cfg); err != nil {
		t.Fatal(err)
	}
}
