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

package cellconfig

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// envBlueprint is a two-container cell: an attachable work container that
// sets FOO and BAR itself, and a sidecar.
func envBlueprint() v1beta1.CellBlueprintDoc {
	return v1beta1.CellBlueprintDoc{
		APIVersion: v1beta1.APIVersionV1Beta1,
		Kind:       v1beta1.KindCellBlueprint,
		Metadata:   v1beta1.CellBlueprintMetadata{Name: "harness", Realm: "default"},
		Spec: v1beta1.CellBlueprintSpec{Cell: v1beta1.BlueprintCellSpec{
			Tty: &v1beta1.CellTty{Default: "work"},
			Containers: []v1beta1.BlueprintContainer{
				{ID: "sidecar", Image: "img", Env: []string{"FOO=sidecar"}},
				{ID: "work", Image: "img", Attachable: true, Env: []string{"FOO=blueprint", "BAR=blueprint"}},
			},
		}},
	}
}

func envConfig() v1beta1.CellConfigDoc {
	return v1beta1.CellConfigDoc{
		APIVersion: v1beta1.APIVersionV1Beta1,
		Kind:       v1beta1.KindCellConfig,
		Metadata:   v1beta1.CellConfigMetadata{Name: "team-dev-claude", Realm: "default"},
		Spec: v1beta1.CellConfigSpec{
			Blueprint: v1beta1.CellConfigBlueprintRef{Name: "harness", Realm: "default"},
			Env:       []string{"FOO=config", "ROLE_ONLY=yes"},
		},
	}
}

func containerEnv(t *testing.T, doc v1beta1.CellDoc, id string) map[string]string {
	t.Helper()
	for _, c := range doc.Spec.Containers {
		if c.ID != id {
			continue
		}
		out := map[string]string{}
		for _, entry := range c.Env {
			key, value, _ := strings.Cut(entry, "=")
			out[key] = value
		}
		return out
	}
	t.Fatalf("no container %q", id)
	return nil
}

// spec.env reaches the attachable container only, wins over the blueprint's
// value, and a cell's own --env wins over both (#1911).
func TestConfigEnvPrecedenceAndTarget(t *testing.T) {
	doc, err := MaterializeWithName(envConfig(), envBlueprint(), "cell")
	if err != nil {
		t.Fatal(err)
	}
	work := containerEnv(t, doc, "work")
	if work["FOO"] != "config" || work["BAR"] != "blueprint" || work["ROLE_ONLY"] != "yes" {
		t.Fatalf("work env = %v", work)
	}
	sidecar := containerEnv(t, doc, "sidecar")
	if sidecar["FOO"] != "sidecar" {
		t.Fatalf("sidecar env = %v", sidecar)
	}
	if _, set := sidecar["ROLE_ONLY"]; set {
		t.Fatal("spec.env reached a non-attachable container")
	}
	ApplyEnvOverrides(&doc, []string{"FOO=x"})
	if got := containerEnv(t, doc, "work")["FOO"]; got != "x" {
		t.Fatalf("FOO after --env = %q, want x", got)
	}
}

// A fill for a slot the blueprint does not declare, with its own envName, is
// delivered to the attachable container; without one it is refused, and a
// fill for a declared slot may not set one.
func TestConfigSecretFillWithEnvName(t *testing.T) {
	bp := envBlueprint()
	bp.Spec.Cell.Containers[1].Env = nil
	cfg := envConfig()
	cfg.Spec.Env = nil
	ref := &v1beta1.ContainerSecretRef{Name: "service-account", Realm: "auth"}
	cfg.Spec.Secrets = map[string]v1beta1.CellConfigSecretFill{
		"service-auth": {SecretRef: ref, EnvName: "SERVICE_TOKEN"},
	}
	doc, err := MaterializeWithName(cfg, bp, "cell")
	if err != nil {
		t.Fatal(err)
	}
	work := doc.Spec.Containers[1]
	if len(work.Secrets) != 1 || work.Secrets[0].Name != "SERVICE_TOKEN" ||
		work.Secrets[0].SecretRef.Name != "service-account" {
		t.Fatalf("work secrets = %+v", work.Secrets)
	}
	if len(doc.Spec.Containers[0].Secrets) != 0 {
		t.Fatal("the secret reached the sidecar")
	}

	cfg.Spec.Secrets["service-auth"] = v1beta1.CellConfigSecretFill{SecretRef: ref}
	if _, err = MaterializeWithName(cfg, bp, "cell"); !errors.Is(err, errdefs.ErrConfigUnknownSecretSlot) {
		t.Fatalf("undeclared fill without envName: err = %v", err)
	}

	bp.Spec.Cell.Containers[1].Secrets = []v1beta1.BlueprintSecretSlot{{Name: "service-auth", EnvName: "TOKEN"}}
	cfg.Spec.Secrets["service-auth"] = v1beta1.CellConfigSecretFill{SecretRef: ref, EnvName: "OTHER"}
	if err = ValidateSlotFill(cfg, bp); !errors.Is(err, errdefs.ErrConfigSecretFillEnvName) {
		t.Fatalf("declared slot with envName: err = %v", err)
	}

	// A destination the container already sets is a conflict.
	bp.Spec.Cell.Containers[1].Secrets = nil
	bp.Spec.Cell.Containers[1].Env = []string{"OTHER=1"}
	if _, err = MaterializeWithName(cfg, bp, "cell"); !errors.Is(err, errdefs.ErrConfigSecretFillEnvName) {
		t.Fatalf("colliding destination: err = %v", err)
	}
}

func TestValidateEnv(t *testing.T) {
	ref := &v1beta1.ContainerSecretRef{Name: "s", Realm: "r"}
	for _, tc := range []struct {
		name    string
		env     []string
		secrets map[string]v1beta1.CellConfigSecretFill
		want    error
	}{
		{"ok", []string{"FOO=1", "EMPTY="}, map[string]v1beta1.CellConfigSecretFill{"a": {SecretRef: ref, EnvName: "A"}}, nil},
		{"no-equals", []string{"FOO"}, nil, errdefs.ErrConfigEnv},
		{"bad-name", []string{"1FOO=x"}, nil, errdefs.ErrConfigEnv},
		{"duplicate", []string{"FOO=1", "FOO=2"}, nil, errdefs.ErrConfigEnv},
		{"bad-env-name", nil, map[string]v1beta1.CellConfigSecretFill{"a": {SecretRef: ref, EnvName: "A-B"}}, errdefs.ErrConfigSecretFillEnvName},
		{"shared-env-name", nil, map[string]v1beta1.CellConfigSecretFill{
			"a": {SecretRef: ref, EnvName: "A"}, "b": {SecretRef: ref, EnvName: "A"},
		}, errdefs.ErrConfigSecretFillEnvName},
		{"env-and-secret", []string{"A=1"}, map[string]v1beta1.CellConfigSecretFill{"a": {SecretRef: ref, EnvName: "A"}}, errdefs.ErrConfigSecretFillEnvName},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := envConfig()
			cfg.Spec.Env, cfg.Spec.Secrets = tc.env, tc.secrets
			err := ValidateEnv(cfg)
			if (tc.want == nil) != (err == nil) || (tc.want != nil && !errors.Is(err, tc.want)) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

// The order of spec.env is kept after the blueprint's own entries.
func TestConfigEnvKeepsOrder(t *testing.T) {
	cfg := envConfig()
	cfg.Spec.Env = []string{"Z=1", "A=2"}
	doc, err := MaterializeWithName(cfg, envBlueprint(), "cell")
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.Spec.Containers[1].Env; !slices.Equal(got, []string{"FOO=blueprint", "BAR=blueprint", "Z=1", "A=2"}) {
		t.Fatalf("env = %v", got)
	}
}
