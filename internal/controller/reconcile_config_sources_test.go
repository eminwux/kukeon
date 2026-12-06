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

package controller_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/apischeme"
	applypkg "github.com/eminwux/kukeon/internal/controller/apply"
	"github.com/eminwux/kukeon/internal/controller/runner/runnertest"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	ext "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// sourcesListBlueprint is a harness-shaped blueprint with a sources list at
// /home/user and the ROLE_SOURCE_DIR parameter (issue #1910).
func sourcesListBlueprint() ext.CellBlueprintDoc {
	return ext.CellBlueprintDoc{
		APIVersion: ext.APIVersionV1Beta1,
		Kind:       ext.KindCellBlueprint,
		Metadata:   ext.CellBlueprintMetadata{Name: "claude", Realm: "default"},
		Spec: ext.CellBlueprintSpec{
			Parameters: []ext.CellBlueprintParameter{
				{Name: "ROLE_SOURCE_DIR", Type: ext.ParameterTypePath, Required: true},
			},
			Cell: ext.BlueprintCellSpec{Containers: []ext.BlueprintContainer{{
				ID: "work", Image: "img", Sources: &ext.BlueprintSources{Root: "/home/user"},
			}}},
		},
	}
}

func sourcesListConfig() ext.CellConfigDoc {
	return ext.CellConfigDoc{
		APIVersion: ext.APIVersionV1Beta1,
		Kind:       ext.KindCellConfig,
		Metadata:   ext.CellConfigMetadata{Name: "agent", Realm: "default"},
		Spec: ext.CellConfigSpec{
			Blueprint: ext.CellConfigBlueprintRef{Name: "claude", Realm: "default"},
			Values:    map[string]string{"ROLE_SOURCE_DIR": "/home/user/agents"},
			Sources: []ext.CellConfigSource{
				{Name: "agents", URL: "https://example.com/agents.git", Required: true},
				{Name: "project", URL: "https://example.com/p.git", Ref: "v1", Target: "/home/user/work"},
				{Name: "docs", URL: "https://example.com/d.git", Branch: "main"},
			},
		},
	}
}

// configRunner serves bp as the referenced blueprint and records the
// documents the reconcile and create paths write.
func configRunner(t *testing.T, bp ext.CellBlueprintDoc, wrote *[]byte) *fakeRunner {
	return newFakeRunnerWithStore(runnertest.Fake{
		GetRealmFn: func(realm intmodel.Realm) (intmodel.Realm, error) { return realm, nil },
	}, runnertest.FakeStore{
		GetBlueprintFn: func(intmodel.CellBlueprint) (intmodel.CellBlueprint, error) {
			return blueprintCarrier(t, bp), nil
		},
		WriteConfigFn: func(c intmodel.CellConfig) (bool, error) {
			*wrote = c.Document
			return true, nil
		},
		WriteConfigIfAbsentFn: func(c intmodel.CellConfig) error {
			*wrote = c.Document
			return nil
		},
	})
}

// A Config with spec.sources against a blueprint with a sources list is
// stored, and the stored document carries spec.sources as written.
func TestReconcileConfig_StoresSources(t *testing.T) {
	var wrote []byte
	cfg := sourcesListConfig()
	f := configRunner(t, sourcesListBlueprint(), &wrote)
	if _, err := applypkg.ReconcileConfig(f, f, configCarrier(t, cfg)); err != nil {
		t.Fatalf("ReconcileConfig() error = %v", err)
	}
	stored, err := apischeme.ConvertCellConfigToExternal(intmodel.CellConfig{Document: wrote})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(stored.Spec.Sources, cfg.Spec.Sources) {
		t.Fatalf("stored sources = %+v", stored.Spec.Sources)
	}
}

// A Config with spec.sources against a blueprint without a sources list is
// refused on apply and on create, naming the blueprint, and nothing is
// written.
func TestConfigSources_RefusedWithoutSourcesList(t *testing.T) {
	cfg := sourcesListConfig()
	cfg.Spec.Blueprint = ext.CellConfigBlueprintRef{Name: "dev", Realm: "kuke-system"}
	cfg.Spec.Repos = map[string]ext.CellConfigRepoFill{"project": {URL: "git@github.com:eminwux/kukeon.git"}}
	for name, run := range map[string]func(*fakeRunner) error{
		"apply": func(f *fakeRunner) error {
			_, err := applypkg.ReconcileConfig(f, f, configCarrier(t, cfg))
			return err
		},
		"create": func(f *fakeRunner) error {
			_, err := applypkg.CreateConfig(f, f, configCarrier(t, cfg))
			return err
		},
	} {
		var wrote []byte
		err := run(configRunner(t, sampleReferencedBlueprint(), &wrote))
		if !errors.Is(err, errdefs.ErrConfigSourcesUndeclared) || !strings.Contains(err.Error(), `blueprint "dev"`) {
			t.Fatalf("%s: err = %v, want ErrConfigSourcesUndeclared naming blueprint dev", name, err)
		}
		if wrote != nil {
			t.Fatalf("%s wrote the Config", name)
		}
	}
}

// Entry and ROLE_SOURCE_DIR errors are apply-time refusals that name what is
// wrong.
func TestReconcileConfig_RefusesBadSources(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*ext.CellConfigDoc)
		want   error
		names  string
	}{
		{
			"target outside root",
			func(c *ext.CellConfigDoc) { c.Spec.Sources[1].Target = "/opt/work" },
			errdefs.ErrConfigSource, `"project"`,
		},
		{
			"duplicate name",
			func(c *ext.CellConfigDoc) { c.Spec.Sources[2].Name = "project" },
			errdefs.ErrConfigSource, `"project"`,
		},
		{
			"duplicate target",
			func(c *ext.CellConfigDoc) { c.Spec.Sources[2].Target = "work" },
			errdefs.ErrConfigSource, `"docs"`,
		},
		{
			"ROLE_SOURCE_DIR outside every target",
			func(c *ext.CellConfigDoc) { c.Spec.Values["ROLE_SOURCE_DIR"] = "/home/user/roles" },
			errdefs.ErrConfigRoleSourceDir, "ROLE_SOURCE_DIR",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := sourcesListConfig()
			tc.mutate(&cfg)
			var wrote []byte
			f := configRunner(t, sourcesListBlueprint(), &wrote)
			_, err := applypkg.ReconcileConfig(f, f, configCarrier(t, cfg))
			if !errors.Is(err, tc.want) || !strings.Contains(err.Error(), tc.names) {
				t.Fatalf("err = %v, want %v naming %s", err, tc.want, tc.names)
			}
			if wrote != nil {
				t.Fatal("the Config was written")
			}
		})
	}
}
