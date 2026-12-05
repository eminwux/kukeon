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

package compose_test

import (
	"os"
	"slices"
	"testing"

	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/compose"
)

// TestShellHarnessBlueprint is #1731's shell harness: no role, so of the role
// parameters only INITIAL_PATH and PROJECT_DIR; no capability or git
// requirement, so any image starts; no posture component; the container runs
// COMMAND, which empty leaves to the image's own command; and the sources
// list a Config fills.
func TestShellHarnessBlueprint(t *testing.T) {
	bp, err := compose.RenderHarness(os.DirFS("../../.."), harnessesDir+"/shell", compose.RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range bp.Spec.Parameters {
		names = append(names, p.Name)
	}
	if want := []string{"IMAGE", "INITIAL_PATH", "PROJECT_DIR", "COMMAND"}; !slices.Equal(names, want) {
		t.Fatalf("parameters = %v, want %v", names, want)
	}
	if len(bp.Spec.Requires) != 0 {
		t.Fatalf("requires = %v", bp.Spec.Requires)
	}
	for _, c := range bp.Spec.Components {
		if c.Kind == api.ComponentKindPosture || c.Privileged || slices.Contains(c.Requires, "root") {
			t.Errorf("posture component %s", c.Name)
		}
		if c.Name == "shell" && len(c.Requires) != 0 {
			t.Errorf("the harness component requires %v", c.Requires)
		}
	}
	work := bp.Spec.Cell.Containers[0]
	if work.Command != "${COMMAND}" || !work.Attachable || work.Sources == nil || work.Sources.Root != "/home/user" {
		t.Fatalf("container = %+v", work)
	}
	if !slices.Equal(work.Env, []string{"INITIAL_PATH=${INITIAL_PATH}", "PROJECT_DIR=${PROJECT_DIR}"}) {
		t.Fatalf("env = %v", work.Env)
	}
}
