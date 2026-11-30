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

package initialize

import (
	"strings"
	"testing"
)

// TestMaskPair: credentials never leave on either side, an unchanged value
// reads the same on both, and a changed one differs even though it is masked.
func TestMaskPair(t *testing.T) {
	before := `kind: CellConfig
spec:
  values:
    IMAGE: claude:v1
    ROLE_PATH: team/roles/dev
    API_TOKEN: secret-old
    SAME: secret-same
    COMMAND: run --token secret-command
    COUNT: 42
  repos:
    project: {url: "https://secret-user:secret-pass@example.test/a"}
    other: {url: "ssh://git@example.test/b"}
  modes: {default: interactive}
components:
  - name: first
    env: [KEY=secret-old, SAME=secret-same, secret-bare, DUP=secret-1, DUP=secret-2]
    parameters:
      - {name: IMAGE, default: "base:v1"}
      - {name: TOKEN, default: secret-default}
      - {name: EMPTY, default: ""}
  - name: second
    modes:
      headless: {env: [PROMPT=secret-prompt]}
`
	// The components swap places, which changes no value.
	after := `kind: CellConfig
spec:
  values:
    IMAGE: claude-root:v1
    ROLE_PATH: team/roles/dev
    API_TOKEN: secret-new-and-longer
    SAME: secret-same
    COMMAND: run --token secret-command
    COUNT: 43
  repos:
    project: {url: "https://secret-user:secret-new@example.test/a"}
    other: {url: "ssh://git@example.test/b"}
  modes: {default: interactive}
components:
  - name: second
    modes:
      headless: {env: [PROMPT=secret-prompt]}
  - name: first
    env: [SAME=secret-same, KEY=secret-new, secret-bare2, DUP=secret-1, DUP=secret-3]
    parameters:
      - {name: IMAGE, default: "base:v2"}
      - {name: TOKEN, default: secret-default}
      - {name: EMPTY, default: ""}
`
	left, right, err := maskPair([]byte(before), []byte(after))
	if err != nil {
		t.Fatal(err)
	}
	for side, text := range map[string]string{"before": left, "after": right} {
		if strings.Contains(text, "secret") || strings.Contains(text, "42") || strings.Contains(text, "43") {
			t.Errorf("%s shows a masked value:\n%s", side, text)
		}
	}
	flat := func(text string) string { return strings.NewReplacer("\"", "", "'", "").Replace(text) }
	left, right = flat(left), flat(right)
	for _, want := range []string{
		"IMAGE: claude:v1\n", "ROLE_PATH: team/roles/dev", "API_TOKEN: " + valueMask + "\n",
		"SAME: " + valueMask + "\n", "KEY=" + valueMask + ",", "default: base:v1", "default: interactive",
		"https://" + valueMask + "@example.test/a", "ssh://git@example.test/b",
	} {
		if !strings.Contains(left, want) {
			t.Errorf("before lacks %q:\n%s", want, left)
		}
	}
	for _, want := range []string{
		"IMAGE: claude-root:v1\n", "API_TOKEN: " + valueMaskChanged + "\n", "SAME: " + valueMask + "\n",
		"COMMAND: " + valueMask + "\n", "COUNT: " + valueMaskChanged + "\n",
		"SAME=" + valueMask + ", KEY=" + valueMaskChanged + ", " + valueMaskChanged +
			", DUP=" + valueMask + ", DUP=" + valueMaskChanged,
		"name: TOKEN, default: " + valueMask + "}", "PROMPT=" + valueMask + "]",
		"https://" + valueMaskChanged + "@example.test/a",
	} {
		if !strings.Contains(right, want) {
			t.Errorf("after lacks %q:\n%s", want, right)
		}
	}
	// A document on one side only is masked too.
	for _, pair := range [][2]string{{before, ""}, {"", after}} {
		l, r, maskErr := maskPair([]byte(pair[0]), []byte(pair[1]))
		if maskErr != nil || strings.Contains(l+r, "secret") || (l == "") != (pair[0] == "") {
			t.Errorf("one-sided: %v\n%s%s", maskErr, l, r)
		}
	}
}
