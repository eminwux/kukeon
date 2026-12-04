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

package parser_test

import (
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/apply/parser"
	"github.com/eminwux/kukeon/internal/errdefs"
)

// A blueprint container declares a sources list with a root (#1910).
func TestValidateDocument_Blueprint_SourcesList(t *testing.T) {
	for root, valid := range map[string]bool{"/home/user": true, "${HOME_DIR}": true, "home": false, `""`: false} {
		doc := parseBlueprint(t, `apiVersion: v1beta1
kind: CellBlueprint
metadata:
  name: harness
  realm: default
spec:
  cell:
    containers:
      - id: work
        image: alpine:latest
        sources:
          root: `+root+"\n")
		err := parser.ValidateDocument(doc)
		if valid && err != nil {
			t.Fatalf("root %s: %v", root, err)
		}
		if !valid {
			requireValidationErr(t, err, errdefs.ErrBlueprintSourcesRoot)
		}
	}
}

const sourcesConfig = `apiVersion: v1beta1
kind: CellConfig
metadata:
  name: agent
  realm: default
spec:
  blueprint:
    name: harness
    realm: default
  sources:
    - name: agents
      url: git@github.com:eminwux/agents.git
      branch: main
      required: true
    - name: project
      url: https://github.com/eminwux/kukeon.git
      ref: v1.2.3
      target: /home/user/kukeon
`

func TestValidateDocument_Config_Sources(t *testing.T) {
	doc := parseConfig(t, sourcesConfig)
	if err := parser.ValidateDocument(doc); err != nil {
		t.Fatalf("valid sources: %v", err)
	}
	if got := doc.CellConfigDoc.Spec.Sources; len(got) != 2 || got[1].Target != "/home/user/kukeon" ||
		!got[0].Required {
		t.Fatalf("sources = %+v", got)
	}
}

// An entry kukeon cannot clone is refused before the daemon is reached, and
// the error names it.
func TestValidateDocument_Config_SourceErrors(t *testing.T) {
	for _, tc := range []struct{ name, from, to, names string }{
		{"duplicate name", "name: project", "name: agents", `"agents"`},
		{"missing url", "      url: https://github.com/eminwux/kukeon.git\n", "", `"project"`},
		{"branch and ref", "ref: v1.2.3", "ref: v1.2.3\n      branch: main", `"project"`},
		{"name not a path segment", "name: project", "name: ../project", `"../project"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := parseConfig(t, strings.Replace(sourcesConfig, tc.from, tc.to, 1))
			err := parser.ValidateDocument(doc)
			requireValidationErr(t, err, errdefs.ErrConfigSource)
			if !strings.Contains(err.Error(), tc.names) {
				t.Fatalf("err = %v, want it to name %s", err, tc.names)
			}
		})
	}
}
