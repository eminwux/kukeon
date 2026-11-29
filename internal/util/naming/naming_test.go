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

// TestSpaceNetworkName_UniqueAndReversible pins issue #1724: names may contain
// '-', so the old "<realm>-<space>" join gave realm "team-a" space "web" and
// realm "team" space "a-web" the same network.
func TestSpaceNetworkName_UniqueAndReversible(t *testing.T) {
	pairs := [][2]string{{"team-a", "web"}, {"team", "a-web"}, {"kuke-system", "kukeon"}}
	seen := map[string][2]string{}
	for _, pair := range pairs {
		name, err := naming.BuildSpaceNetworkName(pair[0], pair[1])
		if err != nil {
			t.Fatalf("BuildSpaceNetworkName(%q, %q): %v", pair[0], pair[1], err)
		}
		if other, dup := seen[name]; dup {
			t.Errorf("%v and %v share network name %q", other, pair, name)
		}
		seen[name] = pair
		realmName, spaceName, ok := naming.ParseSpaceNetworkName(name)
		if !ok || realmName != pair[0] || spaceName != pair[1] {
			t.Errorf("ParseSpaceNetworkName(%q) = (%q, %q, %v), want (%q, %q, true)",
				name, realmName, spaceName, ok, pair[0], pair[1])
		}
	}
	if got, _ := naming.BuildSpaceNetworkName("team-a", "web"); got != "team-a_web" {
		t.Errorf("BuildSpaceNetworkName(team-a, web) = %q, want team-a_web", got)
	}
}

func TestParseSpaceNetworkName_Rejects(t *testing.T) {
	for _, name := range []string{"", "team-a-web", "a_b_c", "_b", "a_", "_"} {
		if realmName, spaceName, ok := naming.ParseSpaceNetworkName(name); ok {
			t.Errorf("ParseSpaceNetworkName(%q) = (%q, %q, true), want ok=false", name, realmName, spaceName)
		}
	}
}

func TestBuildSpaceNetworkName_RequiresBothNames(t *testing.T) {
	if _, err := naming.BuildSpaceNetworkName("", "web"); !errors.Is(err, errdefs.ErrRealmNameRequired) {
		t.Errorf("empty realm: err = %v, want ErrRealmNameRequired", err)
	}
	if _, err := naming.BuildSpaceNetworkName("team", " "); !errors.Is(err, errdefs.ErrSpaceNameRequired) {
		t.Errorf("empty space: err = %v, want ErrSpaceNameRequired", err)
	}
}

// TestScopeContainerdIDPrefixes pins the delete/purge container match: a
// prefix matches the scope's own containerd IDs and never a sibling space
// whose name starts with the scope's name.
func TestScopeContainerdIDPrefixes(t *testing.T) {
	own, err := naming.BuildRootContainerdID("b", "c", "cell")
	if err != nil {
		t.Fatalf("BuildRootContainerdID: %v", err)
	}
	siblings := []string{"a-b_c_cell_root", "b-x_c_cell_root", "bb_c_cell_root"}

	spacePrefix, err := naming.BuildSpaceContainerdIDPrefix("b")
	if err != nil {
		t.Fatalf("BuildSpaceContainerdIDPrefix: %v", err)
	}
	stackPrefix, err := naming.BuildStackContainerdIDPrefix("b", "c")
	if err != nil {
		t.Fatalf("BuildStackContainerdIDPrefix: %v", err)
	}
	if spacePrefix != "b_" || stackPrefix != "b_c_" {
		t.Fatalf("prefixes = %q, %q, want b_, b_c_", spacePrefix, stackPrefix)
	}
	for _, prefix := range []string{spacePrefix, stackPrefix} {
		if !strings.HasPrefix(own, prefix) {
			t.Errorf("%q does not match its own container %q", prefix, own)
		}
		for _, sibling := range siblings {
			if strings.HasPrefix(sibling, prefix) {
				t.Errorf("%q matches sibling container %q", prefix, sibling)
			}
		}
	}
	otherStack := "b_cd_cell_root"
	if strings.HasPrefix(otherStack, stackPrefix) {
		t.Errorf("stack prefix %q matches stack cd's container %q", stackPrefix, otherStack)
	}

	if _, err = naming.BuildSpaceContainerdIDPrefix(""); !errors.Is(err, errdefs.ErrSpaceNameRequired) {
		t.Errorf("empty space: err = %v, want ErrSpaceNameRequired", err)
	}
	if _, err = naming.BuildStackContainerdIDPrefix("b", ""); !errors.Is(err, errdefs.ErrStackNameRequired) {
		t.Errorf("empty stack: err = %v, want ErrStackNameRequired", err)
	}
}

func TestSpaceFromContainerdID(t *testing.T) {
	cases := map[string]string{
		"a-b_c_cell_root":               "a-b",
		"kukeon_kukeon_kukeond_kukeond": "kukeon",
		"no-separator":                  "",
		"":                              "",
	}
	for id, want := range cases {
		if got := naming.SpaceFromContainerdID(id); got != want {
			t.Errorf("SpaceFromContainerdID(%q) = %q, want %q", id, got, want)
		}
	}
}
