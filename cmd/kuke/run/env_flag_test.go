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

package run_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/viper"
)

// --- #834 (--env KEY=VALUE runtime env injection) tests ------------------

// TestRun_EnvFlag_FromFile_ThreadsRuntimeEnvOntoCreateDoc covers the -f
// source path: a single `--env LABEL=bug` round-trips onto the CellDoc
// handed to CreateCell as Spec.RuntimeEnv. The per-container Env on the
// authored spec is untouched (the merge fires server-side inside the
// runner against the OCI build, not against the persisted spec).
func TestRun_EnvFlag_FromFile_ThreadsRuntimeEnvOntoCreateDoc(t *testing.T) {
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, validCellYAML), "--env", "LABEL=bug", "-d"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if fc.createCalls != 1 {
		t.Fatalf("CreateCell calls=%d want 1", fc.createCalls)
	}
	wantRE := []string{"LABEL=bug"}
	if !reflect.DeepEqual(fc.createDoc.Spec.RuntimeEnv, wantRE) {
		t.Errorf("CreateCell doc RuntimeEnv=%v, want %v", fc.createDoc.Spec.RuntimeEnv, wantRE)
	}
	// The persisted spec's per-container Env stays the YAML author's value
	// (validCellYAML declares no env on `work`), proving --env routes through
	// the transport-only RuntimeEnv field, not the authored Containers[].Env.
	for _, c := range fc.createDoc.Spec.Containers {
		if c.ID == "work" && len(c.Env) != 0 {
			t.Errorf("containers[work].Env=%v want nil (--env must not pollute the persisted spec)", c.Env)
		}
	}
}

// TestRun_EnvFlag_Repeated_AllThreaded pins the StringArray-repeatable
// shape of the flag: every `--env` instance lands on RuntimeEnv in
// declaration order, deduplicated where identical, preserving the order
// the user invoked them.
func TestRun_EnvFlag_Repeated_AllThreaded(t *testing.T) {
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{
		"-f", writeTempYAML(t, validCellYAML),
		"--env", "LABEL=bug",
		"--env", "PRIORITY=A",
		"--env", "REGION=us-east-1",
		"-d",
	})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	want := []string{"LABEL=bug", "PRIORITY=A", "REGION=us-east-1"}
	if !reflect.DeepEqual(fc.createDoc.Spec.RuntimeEnv, want) {
		t.Errorf("RuntimeEnv=%v, want %v (declaration order preserved)", fc.createDoc.Spec.RuntimeEnv, want)
	}
}

// TestRun_EnvFlag_MissingEquals_RejectedAtCLI covers the parseEnvArgs
// surface from the cobra side: `--env LABELbug` (no `=`) exits with the
// AC-specified format error before any wire call fires. The cell create
// must not happen.
func TestRun_EnvFlag_MissingEquals_RejectedAtCLI(t *testing.T) {
	t.Cleanup(viper.Reset)

	fc := &fakeClient{}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, validCellYAML), "--env", "LABELbug", "-d"})

	err := cmd.Execute()
	if err == nil {
		t.Fatal("Execute returned nil, want format error")
	}
	if !strings.Contains(err.Error(), "--env requires KEY=VALUE") {
		t.Errorf("err=%q, want '--env requires KEY=VALUE' substring", err)
	}
	if fc.createCalls != 0 {
		t.Errorf("CreateCell calls=%d, want 0 (reject before wire call)", fc.createCalls)
	}
}

// TestRun_EnvFlag_DuplicateKeyDifferentValue_RejectedAtCLI covers the
// "no silent last-wins" half of the AC: two --env entries with the same
// KEY but different VALUEs exit with a 'pick one' hint before CreateCell.
func TestRun_EnvFlag_DuplicateKeyDifferentValue_RejectedAtCLI(t *testing.T) {
	t.Cleanup(viper.Reset)

	fc := &fakeClient{}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{
		"-f", writeTempYAML(t, validCellYAML),
		"--env", "LABEL=bug",
		"--env", "LABEL=enh",
		"-d",
	})

	err := cmd.Execute()
	if err == nil {
		t.Fatal("Execute returned nil, want duplicate-key error")
	}
	if !strings.Contains(err.Error(), "pick one") {
		t.Errorf("err=%q, want 'pick one' resolution hint", err)
	}
	if fc.createCalls != 0 {
		t.Errorf("CreateCell calls=%d, want 0 (reject before wire call)", fc.createCalls)
	}
}

// TestRun_EnvFlag_FromBlueprint_ThreadsRuntimeEnvOntoCreateDoc covers the
// `-b` source path: `--env` lands on the CellDoc materialized from the
// blueprint. Combines with --param to confirm the two knobs are
// orthogonal (--param does render-time spec substitution into the
// container image; --env injects at start-time into the OCI process env).
// TestRun_EnvFlag_FromBlueprint_Rejected covers the per-path override symmetry
// shared with `kuke create cell` (epic:cell-identity #1023/#1025): --env is
// rejected on the --from-blueprint fused path (materialise from a Config to
// layer env overrides). The symmetric --param-rejected-with-from-config case is
// covered by TestRun_FromConfig_RejectsParamFlags.
func TestRun_EnvFlag_FromBlueprint_Rejected(t *testing.T) {
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		getBlueprintFn: func(v1beta1.CellBlueprintDoc) (kukeonv1.GetBlueprintResult, error) {
			return kukeonv1.GetBlueprintResult{Blueprint: blueprintDoc(), MetadataExists: true}, nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{
		"--from-blueprint", "web",
		"--param", "TAG=v2",
		"--env", "LABEL=bug",
		"--realm", "my-realm",
		"-d",
	})

	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "--env is not valid with --from-blueprint") {
		t.Fatalf("err=%v want --env-rejected-with-from-blueprint", err)
	}
	if fc.createCalls != 0 {
		t.Errorf("CreateCell calls=%d want 0 (rejected before create)", fc.createCalls)
	}
}

// TestRun_EnvFlag_FromConfig_BakesOverride covers the --from-config fused create
// path with --env: the per-cell override is baked into the materialised CellDoc
// (recorded in Spec.Provenance.EnvOverrides), NOT threaded as transport-only
// RuntimeEnv. This is the persisted-override semantics `kuke create cell
// --from-config --env` produces (epic:cell-identity #1023); run's fused form
// inherits it via the shared cell.Materialize.
func TestRun_EnvFlag_FromConfig_BakesOverride(t *testing.T) {
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		getConfigFn: func(v1beta1.CellConfigDoc) (kukeonv1.GetConfigResult, error) {
			return kukeonv1.GetConfigResult{Config: configDoc(), MetadataExists: true}, nil
		},
		getBlueprintFn: func(v1beta1.CellBlueprintDoc) (kukeonv1.GetBlueprintResult, error) {
			return kukeonv1.GetBlueprintResult{Blueprint: configBlueprintDoc(), MetadataExists: true}, nil
		},
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return kukeonv1.CreateCellResult{
				Cell: doc, Created: true, MetadataExistsPost: true,
				CgroupCreated: true, CgroupExistsPost: true,
				RootContainerCreated: true, RootContainerExistsPost: true, Started: true,
				Containers: []kukeonv1.ContainerCreationOutcome{{Name: "main", ExistsPost: true, Created: true}},
			}, nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"--from-config", "prod", "--env", "LABEL=bug", "--realm", "cfg-realm", "-d"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if fc.createDoc.Spec.RuntimeEnv != nil {
		t.Errorf("RuntimeEnv=%v want nil (--from-config --env is a baked override, not runtime injection)",
			fc.createDoc.Spec.RuntimeEnv)
	}
	prov := fc.createDoc.Spec.Provenance
	if prov == nil {
		t.Fatalf("Provenance nil; want the --env override recorded")
	}
	if !reflect.DeepEqual(prov.EnvOverrides, []string{"LABEL=bug"}) {
		t.Errorf("Provenance.EnvOverrides=%v want [LABEL=bug]", prov.EnvOverrides)
	}
}

// TestRun_EnvFlag_StoppedCell_StartsWithRuntimeEnv covers the Stopped
// → Started transition with --env: a prior `kuke run prod` created and
// then stopped the cell; a follow-up `kuke run prod --env LABEL=bug`
// reaches StartCell and the doc carries the per-invocation RuntimeEnv.
// Mirrors TestRun_ExistingCell_MatchingSpec_Stopped_StartsAndAttaches
// but exercises the --env wiring on the StartCell path.
func TestRun_EnvFlag_StoppedCell_StartsWithRuntimeEnv(t *testing.T) {
	t.Cleanup(viper.Reset)

	existing := v1beta1.CellDoc{
		Metadata: v1beta1.CellMetadata{Name: "my-cell"},
		Spec: v1beta1.CellSpec{
			RealmID: "my-realm", SpaceID: "my-space", StackID: "my-stack",
			Containers: []v1beta1.ContainerSpec{
				{
					ID:      "root",
					Root:    true,
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
				},
				{ID: "work", Image: "registry.eminwux.com/busybox:latest", Command: "sleep", Args: []string{"3600"}},
			},
		},
		Status: v1beta1.CellStatus{State: v1beta1.CellStateStopped},
	}
	fc := &fakeClient{
		getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
			return kukeonv1.GetCellResult{
				Cell: existing, MetadataExists: true, CgroupExists: true, RootContainerExists: true,
			}, nil
		},
		startCellFn: func(doc v1beta1.CellDoc) (kukeonv1.StartCellResult, error) {
			return kukeonv1.StartCellResult{Cell: doc, Started: true}, nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{
		"-f", writeTempYAML(t, validCellYAML),
		"--env", "LABEL=bug",
		"-d",
	})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if fc.startCalls != 1 {
		t.Fatalf("StartCell calls=%d, want 1", fc.startCalls)
	}
	want := []string{"LABEL=bug"}
	if !reflect.DeepEqual(fc.startDoc.Spec.RuntimeEnv, want) {
		t.Errorf("StartCell doc RuntimeEnv=%v, want %v (-f Stopped restart path)",
			fc.startDoc.Spec.RuntimeEnv, want)
	}
}
