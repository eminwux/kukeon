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
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/compose"
	"github.com/eminwux/kukeon/pkg/team/config"
	"gopkg.in/yaml.v3"
)

// composeTeam composes the majordomo role on codex and claude for the team
// "root", after change adjusts the global configuration.
func composeTeam(t *testing.T, change func(*config.TeamDefaults)) *compose.Result {
	t.Helper()
	const name = "root"
	cfg := &config.TeamDefaults{APIVersion: config.APIVersion, Kind: config.KindTeamDefaults, Spec: config.Spec{
		Defaults: config.Defaults{
			Sources: []config.Source{{
				Name: "kukeon", URL: "github.com/eminwux/kukeon", Branch: "main", ClonePath: "/home/user/kukeon-src",
			}},
			Roles: []config.Role{{Name: "majordomo", Source: "kukeon", Path: "team/roles/majordomo"}},
			Harnesses: []config.Harness{
				{Name: "codex"},
				{Name: "claude"},
			},
		},
	}}
	if change != nil {
		change(cfg)
	}
	team := inheritingTeam(name)
	result, err := composeT(t, cfg, team, compose.Options{Sources: sourceFS()})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// appliedDocs decodes the document stream the fake daemon received.
func appliedDocs(t *testing.T, raw []byte) ([]string, map[string][]string) {
	t.Helper()
	var kinds []string
	names := map[string][]string{}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	for {
		var doc struct {
			Kind     string `yaml:"kind"`
			Metadata struct {
				Name string `yaml:"name"`
			} `yaml:"metadata"`
		}
		if err := decoder.Decode(&doc); errors.Is(err, io.EOF) {
			return kinds, names
		} else if err != nil {
			t.Fatal(err)
		}
		kinds = append(kinds, doc.Kind)
		names[doc.Kind] = append(names[doc.Kind], doc.Metadata.Name)
	}
}

func storedShared(name, digest string) api.CellBlueprintDoc {
	return api.CellBlueprintDoc{
		APIVersion: api.APIVersionV1Beta1, Kind: api.KindCellBlueprint,
		Metadata: api.CellBlueprintMetadata{
			Name: name, Realm: "default",
			Labels: map[string]string{api.LabelShared: "true", api.LabelContentDigest: digest},
		},
	}
}

func configReferencing(name, team string, ref api.CellConfigBlueprintRef) api.CellConfigDoc {
	labels := map[string]string{}
	if team != "" {
		labels[api.LabelTeam] = team
	}
	return api.CellConfigDoc{
		APIVersion: api.APIVersionV1Beta1, Kind: api.KindCellConfig,
		Metadata: api.CellConfigMetadata{
			Name:   name,
			Realm:  "default",
			Space:  "default",
			Stack:  "default",
			Labels: labels,
		},
		Spec: api.CellConfigSpec{Blueprint: ref},
	}
}

// Resources are counted per document applied: each config once. Two roles on
// one harness share its installed blueprint, which the apply does not write
// (issue #1731).
func TestResourceAccountingCountsConfigsOnly(t *testing.T) {
	f := newFake()
	result := composeTeam(t, func(cfg *config.TeamDefaults) {
		cfg.Spec.Defaults.Roles = append(cfg.Spec.Defaults.Roles,
			config.Role{Name: "second", Source: "kukeon", Path: "team/roles/majordomo"})
	})
	if len(result.Pairs) != 4 || len(result.Blueprints) != 2 {
		t.Fatalf("pairs=%d blueprints=%d", len(result.Pairs), len(result.Blueprints))
	}
	done, err := apply(t.Context(), f, result)
	if err != nil {
		t.Fatal(err)
	}
	kinds, names := appliedDocs(t, f.raw)
	// Four configs and the Team; no blueprint.
	if done.resources != 5 || len(kinds) != 5 || kinds[4] != "Team" ||
		len(names["CellBlueprint"]) != 0 || len(names["CellConfig"]) != 4 {
		t.Fatalf("resources=%d docs=%v", done.resources, names)
	}
	if len(done.notes) != 0 || len(done.missing) != 0 {
		t.Fatalf("notes=%v missing=%v", done.notes, done.missing)
	}
	// A daemon that accepts fewer documents than were sent is an incomplete apply.
	f.resources = []kukeonv1.ApplyResourceResult{
		{Action: "created"},
		{Action: "created"},
		{Action: "created"},
		{Action: "created"},
	}
	if _, err = apply(t.Context(), f, result); err == nil ||
		!strings.Contains(err.Error(), "4 of 5 resources accepted") {
		t.Fatalf("err=%v", err)
	}
}

// TestApplyLeavesTheStackGitAlone: kuke team writes no git defaults (issue
// #1591): a stack's git block is the operator's, and no Stack document is sent.
func TestApplyLeavesTheStackGitAlone(t *testing.T) {
	f := newFake()
	f.stackDefaults = &api.ScopeDefaults{
		Git: &api.ContainerGit{Author: &api.GitIdentity{Name: "Kept", Email: "k@example.com"}},
	}
	done, err := apply(t.Context(), f, composeTeam(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	if kinds, _ := appliedDocs(t, f.raw); done.resources != 3 || slices.Contains(kinds, "Stack") ||
		f.stackDefaults.Git.Author.Name != "Kept" {
		t.Fatalf("resources=%d kinds=%v", done.resources, kinds)
	}
}

// Git credential and signing secrets a source names that do not exist are
// reported with the typed-secret command, once each, without blocking
// application.
func TestMissingGitSecretsAreReported(t *testing.T) {
	deploy := config.SecretRef{Name: "deploy-key", Realm: "default"}
	signers := config.SecretRef{Name: "signers", Realm: "default"}
	withSecrets := func(cfg *config.TeamDefaults) {
		cfg.Spec.Defaults.Sources[0].Git = &config.SourceGit{
			Credential: &config.SourceCredential{SecretRef: deploy},
			Signing:    &config.GitSigning{SecretRef: deploy, AllowedSignersRef: &signers},
		}
	}
	f := newFake()
	f.secrets[api.SecretMetadata{Name: "signers", Realm: "default"}] = "present"
	done, err := apply(t.Context(), f, composeTeam(t, withSecrets))
	if err != nil || f.applies != 1 || f.creates != 0 {
		t.Fatalf("err=%v applies=%d creates=%d", err, f.applies, f.creates)
	}
	if len(done.missing) != 1 ||
		!strings.HasPrefix(
			done.missing[0],
			"deploy-key  →  kuke create secret deploy-key --realm default --type ssh-key",
		) {
		t.Fatalf("missing = %q", done.missing)
	}
	// Existing secrets are neither recreated nor reported.
	f = newFake()
	for _, name := range []string{"signers", "deploy-key"} {
		f.secrets[api.SecretMetadata{Name: name, Realm: "default"}] = "present"
	}
	done, err = apply(t.Context(), f, composeTeam(t, withSecrets))
	if err != nil || len(done.missing) != 0 || f.creates != 0 || len(done.notes) != 0 {
		t.Fatalf("missing=%q creates=%d notes=%q err=%v", done.missing, f.creates, done.notes, err)
	}
	// A failed lookup gates the apply and reports no daemon text.
	f = newFake()
	f.lookupErr = errors.New("denied: sensitive-detail")
	if _, err = apply(t.Context(), f, composeTeam(t, withSecrets)); err == nil ||
		f.applies != 0 || strings.Contains(err.Error(), "sensitive-detail") {
		t.Fatalf("err=%v applies=%d", err, f.applies)
	}
}

// TestAddHintsAtAMissingGitIdentity is AC13 through `kuke create team`: the
// project clones over SSH and nothing names a git identity, so the result says
// once how to store one; with a Realm default it says nothing.
func TestAddHintsAtAMissingGitIdentity(t *testing.T) {
	const hint = "no git identity is set; run kuke connector import git --default"
	for _, withDefault := range []bool{false, true} {
		opts, _ := setupAdd(t)
		fake := opts.Client.(*fakeClient)
		if withDefault {
			fake.realmDefaults = &api.ScopeDefaults{Git: &api.ContainerGit{
				IdentityRef: &api.ContainerSecretRef{Name: "git-ssh", Realm: "default"},
			}}
		}
		out, err := Add(t.Context(), opts)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, note := range out.Result.Notes {
			if note == hint {
				count++
			}
		}
		if want := map[bool]int{false: 1, true: 0}[withDefault]; count != want {
			t.Fatalf("default=%v: notes = %v, want the hint %d time(s)", withDefault, out.Result.Notes, want)
		}
		if bytes.Contains(fake.raw, []byte("kind: Stack")) {
			t.Fatal("add wrote stack git defaults")
		}
	}
}
