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
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

func parseConfig(t *testing.T, yaml string) *parser.Document {
	t.Helper()
	doc, err := parser.ParseDocument(0, []byte(yaml))
	if err != nil {
		t.Fatalf("ParseDocument failed: %v", err)
	}
	if doc.Kind != v1beta1.KindCellConfig {
		t.Fatalf("kind = %q, want CellConfig", doc.Kind)
	}
	return doc
}

const validConfig = `apiVersion: v1beta1
kind: CellConfig
metadata:
  name: kukeon-dev
  realm: kuke-system
  space: default
spec:
  blueprint:
    name: dev
    realm: kuke-system
  values:
    PROJECT_DIR: kukeon
  repos:
    project:
      url: git@github.com:eminwux/kukeon.git
      branch: main
  secrets:
    anthropic-token:
      secretRef:
        name: anthropic
        realm: kuke-system
`

func TestValidateDocument_Config_Valid(t *testing.T) {
	doc := parseConfig(t, validConfig)
	if err := parser.ValidateDocument(doc); err != nil {
		t.Fatalf("expected valid config, got: %v", err)
	}
}

func TestValidateDocument_Config_MissingName(t *testing.T) {
	yaml := `apiVersion: v1beta1
kind: CellConfig
metadata:
  realm: kuke-system
spec:
  blueprint:
    name: dev
    realm: kuke-system
`
	doc := parseConfig(t, yaml)
	requireValidationErr(t, parser.ValidateDocument(doc), errdefs.ErrConfigNameRequired)
}

func TestValidateDocument_Config_MissingRealm(t *testing.T) {
	yaml := `apiVersion: v1beta1
kind: CellConfig
metadata:
  name: kukeon-dev
spec:
  blueprint:
    name: dev
    realm: kuke-system
`
	doc := parseConfig(t, yaml)
	requireValidationErr(t, parser.ValidateDocument(doc), errdefs.ErrConfigRealmRequired)
}

func TestValidateDocument_Config_StackWithoutSpace(t *testing.T) {
	yaml := `apiVersion: v1beta1
kind: CellConfig
metadata:
  name: kukeon-dev
  realm: kuke-system
  stack: claude
spec:
  blueprint:
    name: dev
    realm: kuke-system
`
	doc := parseConfig(t, yaml)
	requireValidationErr(t, parser.ValidateDocument(doc), errdefs.ErrConfigScopeIncomplete)
}

func TestValidateDocument_Config_MissingBlueprintRef(t *testing.T) {
	yaml := `apiVersion: v1beta1
kind: CellConfig
metadata:
  name: kukeon-dev
  realm: kuke-system
spec:
  blueprint:
    name: dev
`
	doc := parseConfig(t, yaml)
	requireValidationErr(t, parser.ValidateDocument(doc), errdefs.ErrConfigBlueprintRefRequired)
}

func TestValidateDocument_Config_RepoFillMissingURL(t *testing.T) {
	yaml := `apiVersion: v1beta1
kind: CellConfig
metadata:
  name: kukeon-dev
  realm: kuke-system
spec:
  blueprint:
    name: dev
    realm: kuke-system
  repos:
    project:
      branch: main
`
	doc := parseConfig(t, yaml)
	requireValidationErr(t, parser.ValidateDocument(doc), errdefs.ErrConfigRepoFillURLRequired)
}

func TestValidateDocument_Config_SecretFillMissingRef(t *testing.T) {
	yaml := `apiVersion: v1beta1
kind: CellConfig
metadata:
  name: kukeon-dev
  realm: kuke-system
spec:
  blueprint:
    name: dev
    realm: kuke-system
  secrets:
    anthropic-token: {}
`
	doc := parseConfig(t, yaml)
	requireValidationErr(t, parser.ValidateDocument(doc), errdefs.ErrConfigSecretFillRefRequired)
}

// spec.env and a secret fill's envName are checked without the blueprint
// (#1911).
func TestValidateDocument_Config_Env(t *testing.T) {
	const head = `apiVersion: v1beta1
kind: CellConfig
metadata:
  name: kukeon-dev
  realm: kuke-system
spec:
  blueprint:
    name: claude
    realm: kuke-system
`
	doc := parseConfig(t, head+`  env: [REGION=eu, "EMPTY="]
  secrets:
    service-auth:
      secretRef: { name: service-account, realm: auth }
      envName: SERVICE_TOKEN
`)
	if err := parser.ValidateDocument(doc); err != nil {
		t.Fatalf("valid env: %v", err)
	}
	if got := doc.CellConfigDoc.Spec.Env; len(got) != 2 || got[0] != "REGION=eu" {
		t.Fatalf("spec.env = %v", got)
	}
	doc = parseConfig(t, head+"  env: [REGION]\n")
	requireValidationErr(t, parser.ValidateDocument(doc), errdefs.ErrConfigEnv)
	doc = parseConfig(t, head+`  env: [SERVICE_TOKEN=x]
  secrets:
    service-auth:
      secretRef: { name: service-account, realm: auth }
      envName: SERVICE_TOKEN
`)
	requireValidationErr(t, parser.ValidateDocument(doc), errdefs.ErrConfigSecretFillEnvName)
}

// spec.tmpfs is checked without the blueprint (#1717): a hand-written Config
// with a bad entry fails at apply.
func TestValidateDocument_Config_Tmpfs(t *testing.T) {
	const head = `apiVersion: v1beta1
kind: CellConfig
metadata:
  name: kukeon-dev
  realm: kuke-system
spec:
  blueprint:
    name: claude
    realm: kuke-system
`
	doc := parseConfig(t, head+"  tmpfs:\n    - { path: /var/lib/containerd, sizeBytes: 8589934592 }\n")
	if err := parser.ValidateDocument(doc); err != nil {
		t.Fatalf("valid tmpfs: %v", err)
	}
	if got := doc.CellConfigDoc.Spec.Tmpfs; len(got) != 1 || got[0].SizeBytes != 8<<30 {
		t.Fatalf("spec.tmpfs = %+v", got)
	}
	for name, body := range map[string]string{
		"relative":  "    - { path: var/lib/containerd, sizeBytes: 1 }\n",
		"no size":   "    - { path: /var/lib/containerd }\n",
		"zero":      "    - { path: /var/lib/containerd, sizeBytes: 0 }\n",
		"negative":  "    - { path: /var/lib/containerd, sizeBytes: -1 }\n",
		"duplicate": "    - { path: /var/lib/containerd, sizeBytes: 1 }\n    - { path: /var/lib/containerd, sizeBytes: 2 }\n",
	} {
		t.Run(name, func(t *testing.T) {
			err := parser.ValidateDocument(parseConfig(t, head+"  tmpfs:\n"+body))
			requireValidationErr(t, err, errdefs.ErrConfigTmpfs)
			if !strings.Contains(err.Error(), "var/lib/containerd") {
				t.Fatalf("err = %v, want it to name the path", err)
			}
		})
	}
}
