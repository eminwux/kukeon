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
	"fmt"
	"strings"
)

// diffContext is how many unchanged lines a diff shows around a change.
const diffContext = 3

// diffText compares two documents line by line: "- " lines are only in
// before, "+ " lines only in after, and longer unchanged runs are folded. It
// is the text form of the web UI's two-column diff (manifest-diff.mjs).
func diffText(before, after string) []string {
	lines := diffLines(splitLines(before), splitLines(after))
	var out []string
	for start := 0; start < len(lines); {
		if lines[start][0] != ' ' {
			out = append(out, lines[start])
			start++
			continue
		}
		end := start
		for end < len(lines) && lines[end][0] == ' ' {
			end++
		}
		head, tail := diffContext, diffContext
		if start == 0 {
			head = 0
		}
		if end == len(lines) {
			tail = 0
		}
		if hidden := end - start - head - tail; hidden > 1 {
			out = append(out, lines[start:start+head]...)
			out = append(out, fmt.Sprintf("... %d unchanged lines", hidden))
			out = append(out, lines[end-tail:end]...)
		} else {
			out = append(out, lines[start:end]...)
		}
		start = end
	}
	return out
}

func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// diffLines aligns a and b on a longest common subsequence. Documents are a
// few hundred lines, so the plain table is fast enough.
func diffLines(a, b []string) []string {
	lcs := make([][]int, len(a))
	for i := range lcs {
		lcs[i] = make([]int, len(b))
	}
	// common is the length of the longest common subsequence of a[i:] and
	// b[j:], which is 0 once either side has run out.
	common := func(i, j int) int {
		if i >= len(a) || j >= len(b) {
			return 0
		}
		return lcs[i][j]
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = common(i+1, j+1) + 1
			} else {
				lcs[i][j] = max(common(i+1, j), common(i, j+1))
			}
		}
	}
	var out []string
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			out = append(out, "  "+a[i])
			i++
			j++
		case j == len(b) || (i < len(a) && common(i+1, j) >= common(i, j+1)):
			out = append(out, "- "+a[i])
			i++
		default:
			out = append(out, "+ "+b[j])
			j++
		}
	}
	return out
}
