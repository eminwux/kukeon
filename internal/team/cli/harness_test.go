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

package cli_test

import (
	"strings"
	"testing"
)

// TestHarnessUpdate: kuke harness update renders an installed harness again
// and says where from, and which Configs use it; --dry-run writes nothing,
// and a harness that is not installed is named with the installed ones
// (issue #1731).
func TestHarnessUpdate(t *testing.T) {
	h := newHarness(t)
	out, err := h.run(t, "harness", "update", "claude", "--dry-run")
	if err != nil || h.store.writes != 0 ||
		!strings.Contains(out, "harness claude would be rendered (dry run; nothing was written) from kukeon "+
			"team/harnesses/claude") || !strings.Contains(out, "No Config uses it.") {
		t.Fatalf("dry run: %v writes=%d\n%s", err, h.store.writes, out)
	}
	out, err = h.run(t, "harness", "update", "claude")
	if err != nil || h.store.writes != 1 || !strings.HasPrefix(out, "harness claude rendered from kukeon") {
		t.Fatalf("update: %v writes=%d\n%s", err, h.store.writes, out)
	}
	if _, err = h.run(t, "harness", "update", "ghost"); err == nil ||
		!strings.Contains(err.Error(), `harness "ghost" is not installed`) {
		t.Fatalf("ghost: %v", err)
	}
}
