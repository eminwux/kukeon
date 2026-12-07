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

package cellconfig

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// sourcesBlueprint is a harness-shaped blueprint: one container with a
// sources list at root and the ROLE_SOURCE_DIR parameter, no named repo slots.
func sourcesBlueprint(root string) v1beta1.CellBlueprintDoc {
	return v1beta1.CellBlueprintDoc{
		APIVersion: v1beta1.APIVersionV1Beta1,
		Kind:       v1beta1.KindCellBlueprint,
		Metadata:   v1beta1.CellBlueprintMetadata{Name: "harness", Realm: "default"},
		Spec: v1beta1.CellBlueprintSpec{
			Parameters: []v1beta1.CellBlueprintParameter{
				{Name: RoleSourceDirParameter, Type: v1beta1.ParameterTypePath, Required: true},
			},
			Cell: v1beta1.BlueprintCellSpec{Containers: []v1beta1.BlueprintContainer{{
				ID:      "work",
				Image:   "img",
				Env:     []string{"ROLE_SOURCE_DIR=${ROLE_SOURCE_DIR}"},
				Sources: &v1beta1.BlueprintSources{Root: root},
			}}},
		},
	}
}

func sourcesConfig(roleDir string, sources ...v1beta1.CellConfigSource) v1beta1.CellConfigDoc {
	return v1beta1.CellConfigDoc{
		APIVersion: v1beta1.APIVersionV1Beta1,
		Kind:       v1beta1.KindCellConfig,
		Metadata:   v1beta1.CellConfigMetadata{Name: "agent", Realm: "default"},
		Spec: v1beta1.CellConfigSpec{
			Blueprint: v1beta1.CellConfigBlueprintRef{Name: "harness", Realm: "default"},
			Values:    map[string]string{RoleSourceDirParameter: roleDir},
			Sources:   sources,
		},
	}
}

// Three entries are cloned at their targets, in the Config's order: one
// without a target at <root>/<name>, one relative to the root, one absolute.
func TestMaterialize_SourcesListClonesEveryEntry(t *testing.T) {
	git := &v1beta1.RepoGit{Author: &v1beta1.GitIdentity{Name: "bot", Email: "bot@example.com"}}
	cfg := sourcesConfig("/home/user/agents/team",
		v1beta1.CellConfigSource{
			Name: "agents", URL: "https://example.com/agents.git", Branch: "main", Required: true, Git: git,
		},
		v1beta1.CellConfigSource{Name: "project", URL: "https://example.com/p.git", Ref: "v1", Target: "work/p"},
		v1beta1.CellConfigSource{Name: "docs", URL: "https://example.com/d.git", Target: "/home/user/docs-src"},
	)
	cell, err := MaterializeWithName(cfg, sourcesBlueprint("/home/user"), "agent-1")
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	want := []v1beta1.ContainerRepo{
		{
			Name: "agents", Target: "/home/user/agents", URL: "https://example.com/agents.git",
			Branch: "main", Required: true, Git: git,
		},
		{Name: "project", Target: "/home/user/work/p", URL: "https://example.com/p.git", Ref: "v1"},
		{Name: "docs", Target: "/home/user/docs-src", URL: "https://example.com/d.git"},
	}
	if got := cell.Spec.Containers[0].Repos; !reflect.DeepEqual(got, want) {
		t.Fatalf("repos = %+v\nwant %+v", got, want)
	}
}

// A source's transport reaches its repo, so the cell's git plan sees it
// (#1998, D3).
func TestMaterialize_SourceTransportReachesTheRepo(t *testing.T) {
	cfg := sourcesConfig("/home/user/agents/team", v1beta1.CellConfigSource{
		Name: "agents", URL: "https://github.com/o/r", Branch: "main", Transport: "https",
	})
	cell, err := MaterializeWithName(cfg, sourcesBlueprint("/home/user"), "agent-1")
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	if got := cell.Spec.Containers[0].Repos[0].Transport; got != "https" {
		t.Fatalf("repo transport = %q", got)
	}
}

// A root left to a ${PARAM} is checked once it is resolved.
func TestMaterialize_SourcesRootFromParameter(t *testing.T) {
	bp := sourcesBlueprint("${HOME_DIR}")
	def := "/home/user"
	bp.Spec.Parameters = append(bp.Spec.Parameters, v1beta1.CellBlueprintParameter{Name: "HOME_DIR", Default: &def})
	cfg := sourcesConfig("/home/user/agents", v1beta1.CellConfigSource{Name: "agents", URL: "u"})
	cell, err := MaterializeWithName(cfg, bp, "c")
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	if got := cell.Spec.Containers[0].Repos[0].Target; got != "/home/user/agents" {
		t.Fatalf("target = %q", got)
	}
	cfg.Spec.Values["HOME_DIR"] = "/srv"
	if _, err = MaterializeWithName(cfg, bp, "c"); !errors.Is(err, errdefs.ErrConfigRoleSourceDir) {
		t.Fatalf("ROLE_SOURCE_DIR outside the resolved root's sources: %v", err)
	}
}

// Each refused entry is named in the error.
func TestValidateSlotFill_SourcesEntryErrors(t *testing.T) {
	ok := v1beta1.CellConfigSource{Name: "agents", URL: "https://example.com/a.git"}
	cases := []struct {
		name    string
		sources []v1beta1.CellConfigSource
		want    error
		names   string
	}{
		{
			"outside root",
			[]v1beta1.CellConfigSource{ok, {Name: "x", URL: "u", Target: "/opt/x"}},
			errdefs.ErrConfigSource,
			`"x"`,
		},
		{
			"escapes root",
			[]v1beta1.CellConfigSource{ok, {Name: "x", URL: "u", Target: "../x"}},
			errdefs.ErrConfigSource,
			`"x"`,
		},
		{
			"is the root",
			[]v1beta1.CellConfigSource{ok, {Name: "x", URL: "u", Target: "/home/user"}},
			errdefs.ErrConfigSource,
			`"x"`,
		},
		{
			"duplicate name",
			[]v1beta1.CellConfigSource{ok, {Name: "agents", URL: "v", Target: "b"}},
			errdefs.ErrConfigSource,
			`"agents"`,
		},
		{
			"duplicate target",
			[]v1beta1.CellConfigSource{ok, {Name: "copy", URL: "v", Target: "/home/user/agents"}},
			errdefs.ErrConfigSource, `"copy"`,
		},
		{"no url", []v1beta1.CellConfigSource{ok, {Name: "x"}}, errdefs.ErrConfigSource, `"x"`},
		{
			"branch and ref",
			[]v1beta1.CellConfigSource{ok, {Name: "x", URL: "u", Branch: "b", Ref: "r"}},
			errdefs.ErrRepoBranchRefMutex,
			`"x"`,
		},
		{
			"not a path segment",
			[]v1beta1.CellConfigSource{ok, {Name: "a/b", URL: "u"}},
			errdefs.ErrConfigSource,
			`"a/b"`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateSlotFill(sourcesConfig("/home/user/agents", tc.sources...), sourcesBlueprint("/home/user"))
			if !errors.Is(err, tc.want) || !strings.Contains(err.Error(), tc.names) {
				t.Fatalf("err = %v, want %v naming %s", err, tc.want, tc.names)
			}
		})
	}
}

// A Config with spec.sources is refused by a blueprint without a sources
// list, and the error names the blueprint.
func TestValidateSlotFill_SourcesNeedASourcesList(t *testing.T) {
	cfg := sourcesConfig("/home/user/agents", v1beta1.CellConfigSource{Name: "agents", URL: "u"})
	cfg.Spec.Repos = map[string]v1beta1.CellConfigRepoFill{"src": {URL: "u"}}
	cfg.Spec.Secrets = map[string]v1beta1.CellConfigSecretFill{
		"token": {SecretRef: &v1beta1.ContainerSecretRef{Name: "t", Realm: "r"}},
	}
	bp := minimalBlueprint()
	err := ValidateSlotFill(cfg, bp)
	if !errors.Is(err, errdefs.ErrConfigSourcesUndeclared) || !strings.Contains(err.Error(), `"web"`) {
		t.Fatalf("err = %v, want ErrConfigSourcesUndeclared naming blueprint web", err)
	}
	if _, err = MaterializeWithName(cfg, bp, "c"); !errors.Is(err, errdefs.ErrConfigSourcesUndeclared) {
		t.Fatalf("materialize err = %v", err)
	}
}

// ROLE_SOURCE_DIR must lie inside one entry's target; the error names the
// parameter.
func TestValidateSlotFill_RoleSourceDir(t *testing.T) {
	agents := v1beta1.CellConfigSource{Name: "agents", URL: "u"}
	for _, tc := range []struct {
		dir     string
		sources []v1beta1.CellConfigSource
		ok      bool
	}{
		{"/home/user/agents", []v1beta1.CellConfigSource{agents}, true},
		{"/home/user/agents/sub/dir", []v1beta1.CellConfigSource{agents}, true},
		{"/home/user/agents-other", []v1beta1.CellConfigSource{agents}, false},
		{"/home/user/elsewhere", []v1beta1.CellConfigSource{agents}, false},
		{"/home/user/agents", nil, false},
	} {
		err := ValidateSlotFill(sourcesConfig(tc.dir, tc.sources...), sourcesBlueprint("/home/user"))
		if tc.ok != (err == nil) {
			t.Fatalf("ROLE_SOURCE_DIR %q with %d sources: err = %v", tc.dir, len(tc.sources), err)
		}
		if !tc.ok &&
			(!errors.Is(err, errdefs.ErrConfigRoleSourceDir) || !strings.Contains(err.Error(), "ROLE_SOURCE_DIR")) {
			t.Fatalf("err = %v, want ErrConfigRoleSourceDir naming the parameter", err)
		}
	}
	// A blueprint that does not declare the parameter does not check it.
	bp := sourcesBlueprint("/home/user")
	bp.Spec.Parameters = nil
	if err := ValidateSlotFill(sourcesConfig("/elsewhere", agents), bp); err != nil {
		t.Fatalf("undeclared ROLE_SOURCE_DIR checked: %v", err)
	}
}

// A source may not take the name of one of the container's own repos: the
// repo status could not tell them apart.
func TestValidateSlotFill_SourceNameClashesWithRepo(t *testing.T) {
	bp := sourcesBlueprint("/home/user")
	bp.Spec.Cell.Containers[0].Repos = []v1beta1.ContainerRepo{{Name: "tools", Target: "/opt/tools", URL: "u"}}
	cfg := sourcesConfig("/home/user/agents",
		v1beta1.CellConfigSource{Name: "agents", URL: "u"}, v1beta1.CellConfigSource{Name: "tools", URL: "u"})
	if err := ValidateSlotFill(cfg, bp); !errors.Is(err, errdefs.ErrConfigSource) ||
		!strings.Contains(err.Error(), `"tools"`) {
		t.Fatalf("err = %v", err)
	}
}

// A hand-written blueprint with named slots keeps working: a Config without
// spec.sources fills them as before, and no sources check applies.
func TestValidateSlotFill_NamedSlotsUnchanged(t *testing.T) {
	cfg := v1beta1.CellConfigDoc{
		Metadata: v1beta1.CellConfigMetadata{Name: "prod", Realm: "r"},
		Spec: v1beta1.CellConfigSpec{
			Values: map[string]string{RoleSourceDirParameter: "/nowhere"},
			Repos:  map[string]v1beta1.CellConfigRepoFill{"src": {URL: "https://example.com/src.git"}},
			Secrets: map[string]v1beta1.CellConfigSecretFill{
				"token": {SecretRef: &v1beta1.ContainerSecretRef{Name: "t", Realm: "r"}},
			},
		},
	}
	cell, err := MaterializeWithName(cfg, minimalBlueprint(), "c")
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	if repos := cell.Spec.Containers[0].Repos; len(repos) != 1 || repos[0].Name != "src" || repos[0].Target != "/srv" {
		t.Fatalf("repos = %+v", repos)
	}
}
