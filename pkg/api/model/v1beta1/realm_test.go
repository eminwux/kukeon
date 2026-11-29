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

package v1beta1

import (
	"encoding/json"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestRegistryCredentials_InlineLoginRejected pins that a registry entry with
// a username or password is refused when decoded, from YAML (kuke apply -f)
// and JSON (the stored realm metadata), with an error naming secretRef; an
// entry naming a Secret decodes.
func TestRegistryCredentials_InlineLoginRejected(t *testing.T) {
	for _, key := range []string{"username", "password"} {
		yamlDoc := "kind: Realm\nmetadata: {name: ops}\nspec:\n  registryCredentials:\n" +
			"    - {serverAddress: ghcr.io, " + key + ": x}\n"
		var doc RealmDoc
		err := yaml.Unmarshal([]byte(yamlDoc), &doc)
		if err == nil || !strings.Contains(err.Error(), `"`+key+`" is not accepted`) ||
			!strings.Contains(err.Error(), "secretRef") {
			t.Errorf("yaml %s: err = %v, want a rejection naming secretRef", key, err)
		}
		jsonDoc := `{"kind":"Realm","metadata":{"name":"ops"},"spec":{"registryCredentials":[` +
			`{"serverAddress":"ghcr.io","` + key + `":"x"}]}}`
		err = json.Unmarshal([]byte(jsonDoc), &doc)
		if err == nil || !strings.Contains(err.Error(), `"`+key+`" is not accepted`) ||
			!strings.Contains(err.Error(), "secretRef") {
			t.Errorf("json %s: err = %v, want a rejection naming secretRef", key, err)
		}
	}

	var doc RealmDoc
	ok := "kind: Realm\nmetadata: {name: ops}\nspec:\n  registryCredentials:\n" +
		"    - {serverAddress: ghcr.io, secretRef: {name: registry-ghcr-io}}\n"
	if err := yaml.Unmarshal([]byte(ok), &doc); err != nil {
		t.Fatalf("yaml secretRef entry: %v", err)
	}
	if got := doc.Spec.RegistryCredentials; len(got) != 1 || got[0].ServerAddress != "ghcr.io" ||
		got[0].SecretRef == nil || got[0].SecretRef.Name != "registry-ghcr-io" {
		t.Fatalf("yaml decoded %+v", got)
	}
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var back RealmDoc
	if err = json.Unmarshal(out, &back); err != nil {
		t.Fatalf("json round trip: %v\n%s", err, out)
	}
	if got := back.Spec.RegistryCredentials; len(got) != 1 || got[0].SecretRef == nil ||
		got[0].SecretRef.Name != "registry-ghcr-io" {
		t.Fatalf("json round trip decoded %+v", got)
	}
}
