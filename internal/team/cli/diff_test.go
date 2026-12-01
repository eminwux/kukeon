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

package cli

import (
	"slices"
	"testing"
)

func TestDiffText(t *testing.T) {
	for name, tc := range map[string]struct {
		before, after string
		want          []string
	}{
		"changed line":   {"a\nb\nc\n", "a\nB\nc\n", []string{"  a", "- b", "+ B", "  c"}},
		"created":        {"", "a\nb\n", []string{"+ a", "+ b"}},
		"deleted":        {"a\n", "", []string{"- a"}},
		"same":           {"a\n", "a\n", []string{"  a"}},
		"blank lines":    {"a\n\nb\n", "a\nb\n", []string{"  a", "- ", "  b"}},
		"nothing at all": {"", "", nil},
		"folded ends": {
			"1\n2\n3\n4\n5\n6\nx\n1\n2\n3\n4\n5\n", "1\n2\n3\n4\n5\n6\ny\n1\n2\n3\n4\n5\n",
			[]string{
				"... 3 unchanged lines", "  4", "  5", "  6", "- x", "+ y", "  1", "  2", "  3",
				"... 2 unchanged lines",
			},
		},
		"one hidden line is shown": {
			"1\n2\n3\n4\nx\n", "1\n2\n3\n4\ny\n", []string{"  1", "  2", "  3", "  4", "- x", "+ y"},
		},
	} {
		if got := diffText(tc.before, tc.after); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
