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

package cellconfig_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/cellconfig"
	"github.com/eminwux/kukeon/internal/errdefs"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// TestPrefix_DefaultsToName pins the epic:cell-identity #1022 prefix-default
// helper: with no Spec.Prefix, the cell-name prefix is the config's
// metadata.name (trimmed).
func TestPrefix_DefaultsToName(t *testing.T) {
	cases := map[string]string{
		"kukeon-dev":   "kukeon-dev",
		"  spaced  ":   "spaced",
		"team-a-build": "team-a-build",
	}
	for in, want := range cases {
		cfg := v1beta1.CellConfigDoc{Metadata: v1beta1.CellConfigMetadata{Name: in}}
		if got := cellconfig.Prefix(cfg); got != want {
			t.Errorf("Prefix(name=%q) = %q, want %q", in, got, want)
		}
	}
}

// TestPrefix_SpecPrefixWins pins that an explicit Spec.Prefix overrides the
// metadata.name fallback (and is trimmed).
func TestPrefix_SpecPrefixWins(t *testing.T) {
	cfg := v1beta1.CellConfigDoc{
		Metadata: v1beta1.CellConfigMetadata{Name: "team-a-build"},
		Spec:     v1beta1.CellConfigSpec{Prefix: "  agent  "},
	}
	if got, want := cellconfig.Prefix(cfg), "agent"; got != want {
		t.Errorf("Prefix(Spec.Prefix=%q) = %q, want %q", "agent", got, want)
	}
}

// blueprintWithSlots builds a one-container blueprint declaring the given repo
// slots (name→required, all url-empty/structural) and secret slots.
func blueprintWithSlots(repos, secrets map[string]bool) v1beta1.CellBlueprintDoc {
	var repoSlots []v1beta1.ContainerRepo
	for name, required := range repos {
		repoSlots = append(repoSlots, v1beta1.ContainerRepo{
			Name: name, Target: "/work/" + name, Required: required,
		})
	}
	var secretSlots []v1beta1.BlueprintSecretSlot
	for name, required := range secrets {
		secretSlots = append(secretSlots, v1beta1.BlueprintSecretSlot{
			Name: name, Mode: v1beta1.BlueprintSecretModeEnv, EnvName: "E_" + name, Required: required,
		})
	}
	return v1beta1.CellBlueprintDoc{
		Spec: v1beta1.CellBlueprintSpec{
			Cell: v1beta1.BlueprintCellSpec{
				Containers: []v1beta1.BlueprintContainer{
					{ID: "main", Image: "img", Repos: repoSlots, Secrets: secretSlots},
				},
			},
		},
	}
}

func TestValidateSlotFill_AllFilled(t *testing.T) {
	bp := blueprintWithSlots(
		map[string]bool{"project": true},
		map[string]bool{"token": true},
	)
	cfg := v1beta1.CellConfigDoc{
		Spec: v1beta1.CellConfigSpec{
			Repos: map[string]v1beta1.CellConfigRepoFill{"project": {URL: "git@x:y.git"}},
			Secrets: map[string]v1beta1.CellConfigSecretFill{
				"token": {SecretRef: &v1beta1.ContainerSecretRef{Name: "t", Realm: "r"}},
			},
		},
	}
	if err := cellconfig.ValidateSlotFill(cfg, bp); err != nil {
		t.Fatalf("ValidateSlotFill() error = %v, want nil", err)
	}
}

func TestValidateSlotFill_RequiredRepoUnfilled(t *testing.T) {
	bp := blueprintWithSlots(map[string]bool{"project": true}, nil)
	cfg := v1beta1.CellConfigDoc{} // no fills
	err := cellconfig.ValidateSlotFill(cfg, bp)
	if !errors.Is(err, errdefs.ErrConfigRequiredSlotUnfilled) {
		t.Fatalf("err = %v, want ErrConfigRequiredSlotUnfilled", err)
	}
}

func TestValidateSlotFill_RequiredSecretUnfilled(t *testing.T) {
	bp := blueprintWithSlots(nil, map[string]bool{"token": true})
	cfg := v1beta1.CellConfigDoc{}
	err := cellconfig.ValidateSlotFill(cfg, bp)
	if !errors.Is(err, errdefs.ErrConfigRequiredSlotUnfilled) {
		t.Fatalf("err = %v, want ErrConfigRequiredSlotUnfilled", err)
	}
}

func TestValidateSlotFill_OptionalUnfilledOK(t *testing.T) {
	bp := blueprintWithSlots(
		map[string]bool{"project": false},
		map[string]bool{"token": false},
	)
	if err := cellconfig.ValidateSlotFill(v1beta1.CellConfigDoc{}, bp); err != nil {
		t.Fatalf("ValidateSlotFill() error = %v, want nil for optional unfilled slots", err)
	}
}

func TestValidateSlotFill_UnknownRepoSlot(t *testing.T) {
	bp := blueprintWithSlots(map[string]bool{"project": false}, nil)
	cfg := v1beta1.CellConfigDoc{
		Spec: v1beta1.CellConfigSpec{
			Repos: map[string]v1beta1.CellConfigRepoFill{"typo": {URL: "git@x:y.git"}},
		},
	}
	err := cellconfig.ValidateSlotFill(cfg, bp)
	if !errors.Is(err, errdefs.ErrConfigUnknownRepoSlot) {
		t.Fatalf("err = %v, want ErrConfigUnknownRepoSlot", err)
	}
}

func TestValidateSlotFill_UnknownSecretSlot(t *testing.T) {
	bp := blueprintWithSlots(nil, map[string]bool{"token": false})
	cfg := v1beta1.CellConfigDoc{
		Spec: v1beta1.CellConfigSpec{
			Secrets: map[string]v1beta1.CellConfigSecretFill{
				"typo": {SecretRef: &v1beta1.ContainerSecretRef{Name: "t", Realm: "r"}},
			},
		},
	}
	err := cellconfig.ValidateSlotFill(cfg, bp)
	if !errors.Is(err, errdefs.ErrConfigUnknownSecretSlot) {
		t.Fatalf("err = %v, want ErrConfigUnknownSecretSlot", err)
	}
}

// TestValidateSlotFill_InlineRepoNotASlot confirms a blueprint repo with an
// inline url is scalar-mode, not a fillable slot: a config that names it is an
// unknown-slot error, not a match.
func TestValidateSlotFill_InlineRepoNotASlot(t *testing.T) {
	bp := v1beta1.CellBlueprintDoc{
		Spec: v1beta1.CellBlueprintSpec{
			Cell: v1beta1.BlueprintCellSpec{
				Containers: []v1beta1.BlueprintContainer{
					{ID: "main", Image: "img", Repos: []v1beta1.ContainerRepo{
						{Name: "inlined", Target: "/work", URL: "git@x:y.git"},
					}},
				},
			},
		},
	}
	cfg := v1beta1.CellConfigDoc{
		Spec: v1beta1.CellConfigSpec{
			Repos: map[string]v1beta1.CellConfigRepoFill{"inlined": {URL: "git@a:b.git"}},
		},
	}
	if err := cellconfig.ValidateSlotFill(cfg, bp); !errors.Is(err, errdefs.ErrConfigUnknownRepoSlot) {
		t.Fatalf("err = %v, want ErrConfigUnknownRepoSlot (inline-url repo is not a slot)", err)
	}
}

// TestValidateSlotFill_UnknownSlotsReportedInSortedOrder: a Config that fills
// several slots the blueprint does not declare always reports the first one by
// name, so the drift check's OutOfSyncError text is the same on every tick
// (issue #2007).
func TestValidateSlotFill_UnknownSlotsReportedInSortedOrder(t *testing.T) {
	bp := blueprintWithSlots(nil, nil)
	ref := &v1beta1.ContainerSecretRef{Name: "t", Realm: "r"}
	cfg := v1beta1.CellConfigDoc{
		Spec: v1beta1.CellConfigSpec{
			Repos: map[string]v1beta1.CellConfigRepoFill{
				"role-source": {URL: "git@x:a.git"},
				"project":     {URL: "git@x:b.git"},
				"zeta":        {URL: "git@x:c.git"},
				"alpha":       {URL: "git@x:d.git"},
			},
			Secrets: map[string]v1beta1.CellConfigSecretFill{
				"z-token": {SecretRef: ref},
				"a-token": {SecretRef: ref},
			},
		},
	}
	first := cellconfig.ValidateSlotFill(cfg, bp)
	if first == nil || !strings.Contains(first.Error(), `repo slot "alpha"`) {
		t.Fatalf("err = %v, want the first repo slot by name", first)
	}
	for range 50 {
		if err := cellconfig.ValidateSlotFill(cfg, bp); err == nil || err.Error() != first.Error() {
			t.Fatalf("err = %v, want the same text every call: %v", err, first)
		}
	}

	cfg.Spec.Repos = nil
	if err := cellconfig.ValidateSlotFill(cfg, bp); err == nil ||
		!strings.Contains(err.Error(), `secret slot "a-token"`) {
		t.Fatalf("err = %v, want the first secret slot by name", err)
	}
}

// TestValidateSlotFill_RequiredSlotsReportedInSortedOrder: several unfilled
// required slots report the first one by name.
func TestValidateSlotFill_RequiredSlotsReportedInSortedOrder(t *testing.T) {
	bp := blueprintWithSlots(map[string]bool{"zeta": true, "beta": true, "mid": true}, nil)
	for range 50 {
		err := cellconfig.ValidateSlotFill(v1beta1.CellConfigDoc{}, bp)
		if err == nil || !strings.Contains(err.Error(), `repo slot "beta"`) {
			t.Fatalf("err = %v, want the first required slot by name", err)
		}
	}
}
