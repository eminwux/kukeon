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

// Tests for the CLEAN_SKILLS parameter (issue #1876): kukeond derives true
// when nothing sets it, refuses any value other than true or false before a
// cell exists, lets a cell set it with --param, and keeps that choice across
// restart and recreate.

package controller_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/apischeme"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	ext "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// cleanSkillsBlueprint is contractBlueprint plus the CLEAN_SKILLS parameter
// `kuke team` declares, exported to the container like the composed one.
func cleanSkillsBlueprint() ext.CellBlueprintDoc {
	bp := contractBlueprint()
	empty := ""
	bp.Spec.Parameters = append(bp.Spec.Parameters, ext.CellBlueprintParameter{Name: "CLEAN_SKILLS", Default: &empty})
	bp.Spec.Cell.Containers[0].Env = append(bp.Spec.Cell.Containers[0].Env, "CLEAN_SKILLS=${CLEAN_SKILLS}")
	return bp
}

func cleanSkillsPreview(
	t *testing.T, cfg ext.CellConfigDoc, bp ext.CellBlueprintDoc, params map[string]string,
) (*fakeRunner, func() ext.CellDoc, error) {
	t.Helper()
	mock := newRenderRunner(t, &renderScope{}, cfg)
	mock.GetBlueprintFn = func(intmodel.CellBlueprint) (intmodel.CellBlueprint, error) {
		return blueprintCarrier(t, bp), nil
	}
	req := previewRequest()
	req.Params = params
	preview, err := setupTestController(t, mock).PreviewCellFromConfig(req)
	return mock, func() ext.CellDoc { return preview.Cell }, err
}

func TestCleanSkills_Resolution(t *testing.T) {
	for name, tc := range map[string]struct {
		configValue string // "" leaves the Config without the key
		params      map[string]string
		wantEnv     string
		wantParam   bool
	}{
		"nothing set derives true":        {wantEnv: "CLEAN_SKILLS=true"},
		"Config value false":              {configValue: "false", wantEnv: "CLEAN_SKILLS=false"},
		"cell --param false":              {params: map[string]string{"CLEAN_SKILLS": "false"}, wantEnv: "CLEAN_SKILLS=false", wantParam: true},
		"cell --param over Config":        {configValue: "false", params: map[string]string{"CLEAN_SKILLS": "true"}, wantEnv: "CLEAN_SKILLS=true", wantParam: true},
		"empty --param means the default": {params: map[string]string{"CLEAN_SKILLS": ""}, wantEnv: "CLEAN_SKILLS=true", wantParam: true},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := renderConfig()
			if tc.configValue != "" {
				cfg.Spec.Values["CLEAN_SKILLS"] = tc.configValue
			}
			_, cell, err := cleanSkillsPreview(t, cfg, cleanSkillsBlueprint(), tc.params)
			if err != nil {
				t.Fatalf("PreviewCellFromConfig: %v", err)
			}
			got := cell()
			if env := got.Spec.Containers[0].Env; !containsString(env, tc.wantEnv) {
				t.Fatalf("env = %v, want %s", env, tc.wantEnv)
			}
			_, recorded := got.Spec.Provenance.ParamOverrides["CLEAN_SKILLS"]
			if recorded != tc.wantParam {
				t.Fatalf("provenance ParamOverrides = %v, want CLEAN_SKILLS recorded=%v",
					got.Spec.Provenance.ParamOverrides, tc.wantParam)
			}
		})
	}
}

func TestCleanSkills_InvalidValueRefusedBeforeCreate(t *testing.T) {
	for name, tc := range map[string]struct {
		configValue string
		params      map[string]string
	}{
		"Config value":    {configValue: "yes"},
		"cell --param":    {params: map[string]string{"CLEAN_SKILLS": "TRUE"}},
		"Config, no decl": {configValue: "1"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := renderConfig()
			if tc.configValue != "" {
				cfg.Spec.Values["CLEAN_SKILLS"] = tc.configValue
			}
			bp := cleanSkillsBlueprint()
			if name == "Config, no decl" {
				bp = contractBlueprint()
			}
			mock, _, err := cleanSkillsPreview(t, cfg, bp, tc.params)
			if !errors.Is(err, errdefs.ErrConfig) ||
				!strings.Contains(err.Error(), "CLEAN_SKILLS must be true or false") {
				t.Fatalf("err = %v, want the CLEAN_SKILLS refusal (ErrConfig)", err)
			}
			// The create path runs the same resolution before it writes.
			mock.CreateCellFn = func(intmodel.Cell) (intmodel.Cell, error) {
				t.Fatal("cell created despite an invalid CLEAN_SKILLS")
				return intmodel.Cell{}, nil
			}
			req := previewRequest()
			req.Params = tc.params
			if _, createErr := setupTestController(t, mock).CreateCellFromConfig(req); createErr == nil {
				t.Fatal("CreateCellFromConfig accepted an invalid CLEAN_SKILLS")
			}
		})
	}
}

// A blueprint that does not declare CLEAN_SKILLS (a hand-written one, or the
// script harness) still refuses it as a --param: nothing would read it.
func TestCleanSkills_ParamNeedsTheDeclaration(t *testing.T) {
	_, _, err := cleanSkillsPreview(t, renderConfig(), contractBlueprint(), map[string]string{"CLEAN_SKILLS": "false"})
	if !errors.Is(err, errdefs.ErrBlueprintInvalid) || !strings.Contains(err.Error(), "--param") {
		t.Fatalf("err = %v, want the --param rejection", err)
	}
}

// cleanSkillsLiveCell renders a cell created with --param CLEAN_SKILLS=false
// and marks it Stopped and OutOfSync, so StartCell re-renders it from its
// Config with the binding its provenance recorded.
func cleanSkillsLiveCell(t *testing.T, mock *fakeRunner) intmodel.Cell {
	t.Helper()
	req := previewRequest()
	req.Params = map[string]string{"CLEAN_SKILLS": "false"}
	preview, err := setupTestController(t, mock).PreviewCellFromConfig(req)
	if err != nil {
		t.Fatalf("render live cell: %v", err)
	}
	live, err := apischeme.ConvertCellDocToInternal(preview.Cell)
	if err != nil {
		t.Fatalf("convert live cell: %v", err)
	}
	live.Status.State = intmodel.CellStateStopped
	live.Status.OutOfSync = true
	live.Status.OutOfSyncReason = "spec differs"
	return live
}

func cleanSkillsEnv(t *testing.T, cell intmodel.Cell) string {
	t.Helper()
	for _, c := range cell.Spec.Containers {
		if c.ID != "main" {
			continue
		}
		for _, e := range c.Env {
			if strings.HasPrefix(e, "CLEAN_SKILLS=") {
				return e
			}
		}
	}
	return ""
}

func startCellFixture(t *testing.T, bp ext.CellBlueprintDoc) *fakeRunner {
	t.Helper()
	mock := newRenderRunner(t, &renderScope{}, renderConfig())
	mock.GetBlueprintFn = func(intmodel.CellBlueprint) (intmodel.CellBlueprint, error) {
		return blueprintCarrier(t, bp), nil
	}
	mock.GetSpaceFn = func(s intmodel.Space) (intmodel.Space, error) { return s, nil }
	mock.GetStackFn = func(st intmodel.Stack) (intmodel.Stack, error) { return st, nil }
	mock.ResolveSpaceCNIConfigPathFn = func(string, string) (string, error) { return "", nil }
	mock.ExistsCgroupFn = func(any) (bool, error) { return true, nil }
	mock.ExistsCellRootContainerFn = func(intmodel.Cell) (bool, error) { return true, nil }
	mock.UpdateCellMetadataFn = func(intmodel.Cell) error { return nil }
	return mock
}

// TestCleanSkills_SurvivesRestart: a Compatible drift restarts the cell in
// place; the re-rendered cell keeps the recorded --param.
func TestCleanSkills_SurvivesRestart(t *testing.T) {
	mock := startCellFixture(t, cleanSkillsBlueprint())
	live := cleanSkillsLiveCell(t, mock)
	// The Config moved on: a Compatible drift (a new env) to apply in place.
	drifted := cleanSkillsBlueprint()
	drifted.Spec.Cell.Containers[0].Env = append(drifted.Spec.Cell.Containers[0].Env, "DRIFT=1")
	mock.GetBlueprintFn = func(intmodel.CellBlueprint) (intmodel.CellBlueprint, error) {
		return blueprintCarrier(t, drifted), nil
	}
	mock.GetCellFn = func(intmodel.Cell) (intmodel.Cell, error) { return live, nil }
	var applied string
	mock.StartCellFn = func(c intmodel.Cell) (intmodel.Cell, error) {
		c.Status.State = intmodel.CellStateReady
		return c, nil
	}
	mock.UpdateCellFn = func(c intmodel.Cell) (intmodel.Cell, error) {
		applied = cleanSkillsEnv(t, c)
		c.Status.State = intmodel.CellStateReady
		return c, nil
	}
	mock.RecreateCellFn = func(c intmodel.Cell) (intmodel.Cell, error) {
		applied = cleanSkillsEnv(t, c)
		c.Status.State = intmodel.CellStateReady
		return c, nil
	}
	if _, err := setupTestController(t, mock).StartCell(live); err != nil {
		t.Fatalf("StartCell: %v", err)
	}
	if applied != "CLEAN_SKILLS=false" {
		t.Fatalf("re-rendered cell has %q, want CLEAN_SKILLS=false from its provenance", applied)
	}
}

// TestCleanSkills_SurvivesRecreate: a Breaking drift recreates the cell; the
// recreated cell keeps the recorded --param.
func TestCleanSkills_SurvivesRecreate(t *testing.T) {
	mock := startCellFixture(t, cleanSkillsBlueprint())
	live := cleanSkillsLiveCell(t, mock)
	breaking := cleanSkillsBlueprint()
	breaking.Spec.Cell.Containers[0].HostNetwork = true
	mock.GetBlueprintFn = func(intmodel.CellBlueprint) (intmodel.CellBlueprint, error) {
		return blueprintCarrier(t, breaking), nil
	}
	mock.GetCellFn = func(intmodel.Cell) (intmodel.Cell, error) { return live, nil }
	var recreated string
	mock.RecreateCellFn = func(c intmodel.Cell) (intmodel.Cell, error) {
		recreated = cleanSkillsEnv(t, c)
		c.Status.State = intmodel.CellStateReady
		return c, nil
	}
	mock.StartCellFn = func(intmodel.Cell) (intmodel.Cell, error) {
		return intmodel.Cell{}, errors.New("runner.StartCell must not run for a Breaking diff")
	}
	mock.UpdateCellFn = func(intmodel.Cell) (intmodel.Cell, error) {
		return intmodel.Cell{}, errors.New("runner.UpdateCell must not run for a Breaking diff")
	}
	if _, err := setupTestController(t, mock).StartCell(live); err != nil {
		t.Fatalf("StartCell: %v", err)
	}
	if recreated != "CLEAN_SKILLS=false" {
		t.Fatalf("recreated cell has %q, want CLEAN_SKILLS=false from its provenance", recreated)
	}
}

// TestCleanSkills_SharedLoginDefaultsFalse is issue #2008: a cell whose state
// volume is the kukeon login of a harness, default-agent-<harness>-state in
// realm default, which the agent template and majordomo share, derives false;
// an explicit value wins; another state volume keeps true.
func TestCleanSkills_SharedLoginDefaultsFalse(t *testing.T) {
	for name, tc := range map[string]struct {
		volume, realm string
		configValue   string
		wantEnv       string
	}{
		"the kukeon login derives false":     {volume: "default-agent-claude-state", realm: "default", wantEnv: "CLEAN_SKILLS=false"},
		"an explicit true wins":              {volume: "default-agent-codex-state", realm: "default", configValue: "true", wantEnv: "CLEAN_SKILLS=true"},
		"a role's own login keeps true":      {volume: "kuke-majordomo-claude-state", realm: "default", wantEnv: "CLEAN_SKILLS=true"},
		"the same name in another realm":     {volume: "default-agent-claude-state", realm: "dev", wantEnv: "CLEAN_SKILLS=true"},
		"a name without a harness is not it": {volume: "default-agent--state", realm: "default", wantEnv: "CLEAN_SKILLS=true"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := renderConfig()
			cfg.Spec.Values["STATE_VOLUME"] = tc.volume
			cfg.Spec.Values["STATE_VOLUME_REALM"] = tc.realm
			cfg.Spec.Values["STATE_VOLUME_SPACE"] = "default"
			cfg.Spec.Values["STATE_VOLUME_STACK"] = "default"
			if tc.configValue != "" {
				cfg.Spec.Values["CLEAN_SKILLS"] = tc.configValue
			}
			_, cell, err := cleanSkillsPreview(t, cfg, cleanSkillsBlueprint(), nil)
			if err != nil {
				t.Fatalf("PreviewCellFromConfig: %v", err)
			}
			if env := cell().Spec.Containers[0].Env; !containsString(env, tc.wantEnv) {
				t.Fatalf("env = %v, want %s", env, tc.wantEnv)
			}
		})
	}
}
