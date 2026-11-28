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

import "testing"

func TestParseIdentity(t *testing.T) {
	for value, want := range map[string]SecretRef{
		"a":                   {Name: "a", Realm: "default"},
		"a.b":                 {Name: "a.b", Realm: "default"},
		"a.b@other":           {Name: "a.b", Realm: "other"},
		"a@default/team":      {Name: "a", Realm: "default", Space: "team"},
		"a@default/team/kuke": {Name: "a", Realm: "default", Space: "team", Stack: "kuke"},
	} {
		got, err := ParseIdentity(value, "default")
		if err != nil {
			t.Errorf("ParseIdentity(%q): %v", value, err)
			continue
		}
		if got != want {
			t.Errorf("ParseIdentity(%q) = %+v, want %+v", value, got, want)
		}
	}
}

func TestParseIdentity_RejectsDottedScopeCoordinates(t *testing.T) {
	for _, value := range []string{
		"a@a.b",
		"a@default.dev",
		"a@default/a.b",
		"a@default/team/a.b",
		"a@memory.max/team/kuke",
	} {
		if ref, err := ParseIdentity(value, "default"); err == nil {
			t.Errorf("ParseIdentity(%q) = %+v, want error", value, ref)
		}
	}
	// Without a scope the caller's realm is the coordinate.
	if ref, err := ParseIdentity("a", "a.b"); err == nil {
		t.Errorf("ParseIdentity(%q, %q) = %+v, want error", "a", "a.b", ref)
	}
}

func TestParseIdentity_RejectsMalformed(t *testing.T) {
	for _, value := range []string{
		"",
		"@default",
		"a@",
		"a@default//kuke",
		"a@default/team/kuke/extra",
		"a/b",
		"a@../x",
	} {
		if ref, err := ParseIdentity(value, "default"); err == nil {
			t.Errorf("ParseIdentity(%q) = %+v, want error", value, ref)
		}
	}
}
