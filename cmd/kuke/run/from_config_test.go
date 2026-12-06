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
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/viper"
)

// configBlueprintDoc returns a minimal CellBlueprintDoc the fake daemon can
// hand back over GetBlueprint to a -c run, with one parameter, one structural
// repo slot, and one env-mode secret slot. The blueprint carries a root
// container plus a user (non-root) container so the divergent-spec check
// (which excludes the runner-synthesised root, see divergedFields' rationale)
// has at least one user-container to compare against.
func configBlueprintDoc() v1beta1.CellBlueprintDoc {
	def := "latest"
	return v1beta1.CellBlueprintDoc{
		APIVersion: v1beta1.APIVersionV1Beta1,
		Kind:       v1beta1.KindCellBlueprint,
		Metadata: v1beta1.CellBlueprintMetadata{
			Name:  "web",
			Realm: "bp-realm",
		},
		Spec: v1beta1.CellBlueprintSpec{
			Parameters: []v1beta1.CellBlueprintParameter{{Name: "TAG", Default: &def}},
			Cell: v1beta1.BlueprintCellSpec{
				Containers: []v1beta1.BlueprintContainer{
					{
						ID:    "root",
						Root:  true,
						Image: "registry.example.com/root:latest",
					},
					{
						ID:         "main",
						Image:      "registry.example.com/web:${TAG}",
						Attachable: true,
						Repos: []v1beta1.ContainerRepo{
							{Name: "src", Target: "/srv", Required: true},
						},
						Secrets: []v1beta1.BlueprintSecretSlot{
							{Name: "token", Mode: v1beta1.BlueprintSecretModeEnv, EnvName: "TOKEN", Required: true},
						},
					},
				},
			},
		},
	}
}

// configDoc returns a CellConfigDoc that fills configBlueprintDoc()'s slots.
func configDoc() v1beta1.CellConfigDoc {
	return v1beta1.CellConfigDoc{
		APIVersion: v1beta1.APIVersionV1Beta1,
		Kind:       v1beta1.KindCellConfig,
		Metadata: v1beta1.CellConfigMetadata{
			Name:  "prod",
			Realm: "cfg-realm",
		},
		Spec: v1beta1.CellConfigSpec{
			Blueprint: v1beta1.CellConfigBlueprintRef{Name: "web", Realm: "bp-realm"},
			Values:    map[string]string{"TAG": "v2"},
			Repos: map[string]v1beta1.CellConfigRepoFill{
				"src": {URL: "https://example.com/src.git"},
			},
			Secrets: map[string]v1beta1.CellConfigSecretFill{
				"token": {SecretRef: &v1beta1.ContainerSecretRef{Name: "api-token", Realm: "cfg-realm"}},
			},
		},
	}
}

func TestRun_FromConfig_BareGeneratesNameAndBackRef(t *testing.T) {
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		getConfigFn: func(doc v1beta1.CellConfigDoc) (kukeonv1.GetConfigResult, error) {
			if doc.Metadata.Name != "prod" {
				t.Errorf("GetConfig name=%q want prod", doc.Metadata.Name)
			}
			if doc.Metadata.Realm != "cfg-realm" {
				t.Errorf("GetConfig realm=%q want cfg-realm", doc.Metadata.Realm)
			}
			return kukeonv1.GetConfigResult{Config: configDoc(), MetadataExists: true}, nil
		},
		getBlueprintFn: func(doc v1beta1.CellBlueprintDoc) (kukeonv1.GetBlueprintResult, error) {
			if doc.Metadata.Name != "web" || doc.Metadata.Realm != "bp-realm" {
				t.Errorf("GetBlueprint=%+v want web@bp-realm", doc.Metadata)
			}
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
	cmd.SetArgs([]string{"--from-config", "prod", "--realm", "cfg-realm", "-d"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if fc.createCalls != 1 {
		t.Fatalf("CreateCell calls=%d want 1", fc.createCalls)
	}
	// Bare `<config>` generates a fresh <prefix>-<6hex> cell per invocation
	// (epic:cell-identity #1022) — prefix = the Config's metadata.name.
	if got := fc.createDoc.Metadata.Name; !regexp.MustCompile(`^prod-[0-9a-f]{6}$`).MatchString(got) {
		t.Errorf("cell name=%q want prod-<6hex> (generated)", got)
	}
	// Back-reference label points at the Config.
	if got := fc.createDoc.Metadata.Labels["kukeon.io/config"]; got != "prod" {
		t.Errorf("kukeon.io/config label=%q want prod", got)
	}
	// Scope from the Config, not the blueprint.
	if got := fc.createDoc.Spec.RealmID; got != "cfg-realm" {
		t.Errorf("RealmID=%q want cfg-realm", got)
	}
	// Slot fills + scalar substitution applied to the user container.
	// configBlueprintDoc declares root + main; match by ID rather than index
	// so this stays resilient to container ordering.
	if len(fc.createDoc.Spec.Containers) != 2 {
		t.Fatalf("containers=%d want 2 (root + main)", len(fc.createDoc.Spec.Containers))
	}
	var main *v1beta1.ContainerSpec
	for i := range fc.createDoc.Spec.Containers {
		if fc.createDoc.Spec.Containers[i].ID == "main" {
			main = &fc.createDoc.Spec.Containers[i]
		}
	}
	if main == nil {
		t.Fatalf("main container missing from materialized cell; got %+v", fc.createDoc.Spec.Containers)
	}
	if main.Image != "registry.example.com/web:v2" {
		t.Errorf("image=%q want ${TAG} substituted to v2", main.Image)
	}
	if len(main.Repos) != 1 || main.Repos[0].URL != "https://example.com/src.git" {
		t.Errorf("repos=%+v want src filled", main.Repos)
	}
	if len(main.Secrets) != 1 || main.Secrets[0].Name != "TOKEN" {
		t.Errorf("secrets=%+v want TOKEN env-mode secret", main.Secrets)
	}
}

func TestRun_FromConfig_LiveReadyCell_AttachesWithoutCreate(t *testing.T) {
	t.Cleanup(viper.Reset)

	// The deterministic name is the Config's name verbatim. A live Ready cell
	// with a matching spec must NOT call CreateCell — the idempotent identity
	// contract of -c is "at most one live cell per Config".
	cfg := configDoc()
	bp := configBlueprintDoc()
	fc := &fakeClient{
		getConfigFn: func(v1beta1.CellConfigDoc) (kukeonv1.GetConfigResult, error) {
			return kukeonv1.GetConfigResult{Config: cfg, MetadataExists: true}, nil
		},
		getBlueprintFn: func(v1beta1.CellBlueprintDoc) (kukeonv1.GetBlueprintResult, error) {
			return kukeonv1.GetBlueprintResult{Blueprint: bp, MetadataExists: true}, nil
		},
		getCellFn: func(doc v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
			if doc.Metadata.Name != "prod" {
				t.Errorf("GetCell name=%q want prod", doc.Metadata.Name)
			}
			// Echo the desired spec back so divergedFields reports no drift.
			live := doc
			live.Status.State = v1beta1.CellStateReady
			return kukeonv1.GetCellResult{
				Cell: live, MetadataExists: true, CgroupExists: true,
				RootContainerExists: true, RootContainerTaskRunning: true,
			}, nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"prod", "--realm", "cfg-realm", "-d"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if fc.createCalls != 0 {
		t.Errorf("CreateCell calls=%d want 0 (live Ready cell)", fc.createCalls)
	}
	if fc.startCalls != 0 {
		t.Errorf("StartCell calls=%d want 0 (live Ready cell)", fc.startCalls)
	}
}

func TestRun_FromConfig_LiveStoppedCell_StartsThenAttaches(t *testing.T) {
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		getConfigFn: func(v1beta1.CellConfigDoc) (kukeonv1.GetConfigResult, error) {
			return kukeonv1.GetConfigResult{Config: configDoc(), MetadataExists: true}, nil
		},
		getBlueprintFn: func(v1beta1.CellBlueprintDoc) (kukeonv1.GetBlueprintResult, error) {
			return kukeonv1.GetBlueprintResult{Blueprint: configBlueprintDoc(), MetadataExists: true}, nil
		},
		getCellFn: func(doc v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
			live := doc
			live.Status.State = v1beta1.CellStateStopped
			return kukeonv1.GetCellResult{Cell: live, MetadataExists: true}, nil
		},
		startCellFn: func(v1beta1.CellDoc) (kukeonv1.StartCellResult, error) {
			return kukeonv1.StartCellResult{Started: true}, nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"prod", "--realm", "cfg-realm", "-d"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if fc.createCalls != 0 {
		t.Errorf("CreateCell calls=%d want 0 (Stopped cell goes through StartCell)", fc.createCalls)
	}
	if fc.startCalls != 1 {
		t.Errorf("StartCell calls=%d want 1", fc.startCalls)
	}
	if got := fc.startDoc.Metadata.Name; got != "prod" {
		t.Errorf("StartCell name=%q want prod", got)
	}
}

// TestRun_FromConfig_LiveFailedCell_StartsThenAttaches pins the #1268 contract:
// a Failed live cell materialised from a config is now operator-restartable
// rather than refused. From the CLI's view it routes through StartCell (the
// daemon recovers a Failed cell via a recreate-style path); no delete-then-rerun
// pointer, no CreateCell re-entry.
func TestRun_FromConfig_LiveFailedCell_StartsThenAttaches(t *testing.T) {
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		getConfigFn: func(v1beta1.CellConfigDoc) (kukeonv1.GetConfigResult, error) {
			return kukeonv1.GetConfigResult{Config: configDoc(), MetadataExists: true}, nil
		},
		getBlueprintFn: func(v1beta1.CellBlueprintDoc) (kukeonv1.GetBlueprintResult, error) {
			return kukeonv1.GetBlueprintResult{Blueprint: configBlueprintDoc(), MetadataExists: true}, nil
		},
		getCellFn: func(doc v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
			live := doc
			live.Status.State = v1beta1.CellStateFailed
			return kukeonv1.GetCellResult{Cell: live, MetadataExists: true}, nil
		},
		startCellFn: func(v1beta1.CellDoc) (kukeonv1.StartCellResult, error) {
			return kukeonv1.StartCellResult{Started: true}, nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"prod", "--realm", "cfg-realm", "-d"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if fc.createCalls != 0 {
		t.Errorf("CreateCell calls=%d want 0 (Failed cell recovers via StartCell)", fc.createCalls)
	}
	if fc.startCalls != 1 {
		t.Errorf("StartCell calls=%d want 1", fc.startCalls)
	}
	if got := fc.startDoc.Metadata.Name; got != "prod" {
		t.Errorf("StartCell name=%q want prod", got)
	}
}

func TestRun_FromConfig_NotFound_Errors(t *testing.T) {
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		getConfigFn: func(v1beta1.CellConfigDoc) (kukeonv1.GetConfigResult, error) {
			return kukeonv1.GetConfigResult{MetadataExists: false}, nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"--from-config", "ghost", "--realm", "cfg-realm", "-d"})

	err := cmd.Execute()
	if err == nil || !errors.Is(err, errdefs.ErrConfigNotFound) {
		t.Fatalf("err=%v want ErrConfigNotFound", err)
	}
	if fc.createCalls != 0 {
		t.Errorf("CreateCell calls=%d want 0 on config-not-found", fc.createCalls)
	}
}

func TestRun_FromConfig_BlueprintMissing_Errors(t *testing.T) {
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		getConfigFn: func(v1beta1.CellConfigDoc) (kukeonv1.GetConfigResult, error) {
			return kukeonv1.GetConfigResult{Config: configDoc(), MetadataExists: true}, nil
		},
		getBlueprintFn: func(v1beta1.CellBlueprintDoc) (kukeonv1.GetBlueprintResult, error) {
			return kukeonv1.GetBlueprintResult{MetadataExists: false}, nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"--from-config", "prod", "--realm", "cfg-realm", "-d"})

	err := cmd.Execute()
	if err == nil || !errors.Is(err, errdefs.ErrBlueprintNotFound) {
		t.Fatalf("err=%v want ErrBlueprintNotFound (referenced blueprint missing)", err)
	}
	if fc.createCalls != 0 {
		t.Errorf("CreateCell calls=%d want 0 on missing referenced blueprint", fc.createCalls)
	}
}

// TestRun_FromConfig_ParamFlags pins the #1472 contract on the Config source:
// --param is forwarded to the daemon (which accepts it only for the picked
// harness mode's parameters, so it can never shadow the Config's spec.values),
// while --param-file stays rejected client-side. --name is *not* on this list
// since #833 — `<config> --name X` is the AC's idempotent-attach escape valve,
// and `<config> --new --name X` is the create-or-fail variant (both covered by
// their own tests).
func TestRun_FromConfig_ParamFlags(t *testing.T) {
	t.Cleanup(viper.Reset)

	t.Run("--param-file rejected", func(t *testing.T) {
		t.Cleanup(viper.Reset)
		cmd, _ := newCmd(t, &fakeClient{})
		cmd.SetArgs([]string{"--from-config", "prod", "--param-file", "/tmp/p", "-d"})
		err := cmd.Execute()
		if err == nil || !strings.Contains(err.Error(), "--param-file is not valid with --from-config") {
			t.Fatalf("err=%v want --param-file rejection", err)
		}
	})

	t.Run("--param and --mode forwarded", func(t *testing.T) {
		t.Cleanup(viper.Reset)
		lastConfigRequest = kukeonv1.CellFromConfigRequest{}
		fc := &fakeClient{
			getConfigFn: func(v1beta1.CellConfigDoc) (kukeonv1.GetConfigResult, error) {
				return kukeonv1.GetConfigResult{}, nil
			},
		}
		cmd, _ := newCmd(t, fc)
		cmd.SetArgs([]string{"--from-config", "prod", "--param", "PROMPT=hi", "--mode", "headless", "-d"})
		// The fake reports no such Config; the forwarded request is the assertion.
		if err := cmd.Execute(); err == nil {
			t.Fatal("expected the fake's config-not-found error")
		}
		if lastConfigRequest.Mode != "headless" || lastConfigRequest.Params["PROMPT"] != "hi" {
			t.Errorf("request = mode %q params %v, want headless + PROMPT=hi",
				lastConfigRequest.Mode, lastConfigRequest.Params)
		}
	})
}

// TestRun_PositionalConfig_MutexWithFlagSources covers epic:cell-identity
// #1025's AC: the <cell> positional (start an existing cell) is rejected when
// combined with -f or the fused --from-* create sources; the rejection message
// names the conflicting sources so the operator sees the full set without
// re-running with --help.
func TestRun_PositionalConfig_MutexWithFlagSources(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{
			"--from-blueprint conflicts with positional",
			[]string{"prod", "--from-blueprint", "web", "--realm", "cfg-realm", "-d"},
			"the <cell> positional (start an existing cell) is mutually exclusive with " +
				"--from-blueprint/--from-config/--clone",
		},
		{
			"-f conflicts with positional",
			[]string{"prod", "-f", "/tmp/never-read.yaml", "-d"},
			"the <cell> positional is mutually exclusive with -f/--file",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(viper.Reset)
			fc := &fakeClient{}
			cmd, _ := newCmd(t, fc)
			cmd.SetArgs(tc.args)
			err := cmd.Execute()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v want substring %q", err, tc.want)
			}
		})
	}
}

// TestRun_PositionalConfig_TooManyArgs covers the cobra.MaximumNArgs(1) gate:
// the operator can pass at most one positional. A second positional must be
// rejected so a stray argument is surfaced rather than silently dropped.
func TestRun_PositionalConfig_TooManyArgs(t *testing.T) {
	t.Cleanup(viper.Reset)
	fc := &fakeClient{}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"prod", "stray", "-d"})
	err := cmd.Execute()
	if err == nil {
		t.Fatalf("Execute err=nil want cobra rejection of >1 positional arg")
	}
}

// --- epic:cell-identity #1025: cell-positional + fused create+start+attach ---

// sourceConfigCellForRun is a Config-lineage source cell (provenance points at
// configDoc()) used to exercise `kuke run --clone <cell>`.
func sourceConfigCellForRun() v1beta1.CellDoc {
	return v1beta1.CellDoc{
		APIVersion: v1beta1.APIVersionV1Beta1,
		Kind:       v1beta1.KindCell,
		Metadata: v1beta1.CellMetadata{
			Name:   "prod-src",
			Labels: map[string]string{"kukeon.io/config": "prod"},
		},
		Spec: v1beta1.CellSpec{
			ID: "prod-src", RealmID: "cfg-realm", SpaceID: "cfg-space", StackID: "cfg-stack",
			Containers: []v1beta1.ContainerSpec{
				{ID: "main", Image: "registry.example.com/web:v2", Attachable: true},
			},
			Provenance: &v1beta1.CellProvenance{
				BindingKind: v1beta1.BindingKindConfig,
				BindingRef:  v1beta1.CellBindingRef{Name: "prod", Realm: "cfg-realm"},
			},
		},
	}
}

// TestRun_Positional_NotFound_Errors covers `kuke run <cell>` against a cell
// that does not exist: there is no source to materialise from, so the verb
// errors (ErrCellNotFound) and points at the create paths rather than silently
// creating anything.
func TestRun_Positional_NotFound_Errors(t *testing.T) {
	t.Cleanup(viper.Reset)
	fc := &fakeClient{} // getCellFn nil → ErrCellNotFound
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"ghost", "-d"})

	err := cmd.Execute()
	if err == nil || !errors.Is(err, errdefs.ErrCellNotFound) {
		t.Fatalf("err=%v want ErrCellNotFound", err)
	}
	if fc.createCalls != 0 || fc.startCalls != 0 {
		t.Errorf("CreateCell=%d StartCell=%d want both 0", fc.createCalls, fc.startCalls)
	}
}

// TestRun_Positional_Ready_Attaches covers `kuke run <cell>` (no -d) against a
// live Ready cell: no CreateCell/StartCell, just attach to its attachable
// container.
func TestRun_Positional_Ready_Attaches(t *testing.T) {
	t.Cleanup(viper.Reset)
	fc := &fakeClient{
		getCellFn: func(doc v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
			if doc.Metadata.Name != "live" {
				t.Errorf("GetCell name=%q want live", doc.Metadata.Name)
			}
			live := doc
			live.Status.State = v1beta1.CellStateReady
			live.Spec.Containers = []v1beta1.ContainerSpec{
				{ID: "main", Image: "registry.example.com/web:v2", Attachable: true},
			}
			return kukeonv1.GetCellResult{
				Cell: live, MetadataExists: true,
				RootContainerExists: true, RootContainerTaskRunning: true,
			}, nil
		},
		connectFn: connectSuccessFn(),
	}
	run := &runCapture{}
	cmd, _ := newCmdWithRun(t, fc, run)
	cmd.SetArgs([]string{"live"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if fc.createCalls != 0 || fc.startCalls != 0 {
		t.Errorf("CreateCell=%d StartCell=%d want both 0 (Ready short-circuit)", fc.createCalls, fc.startCalls)
	}
	if run.calls != 1 {
		t.Errorf("attach loop calls=%d want 1", run.calls)
	}
}

// TestRun_FromClone_CreatesStartsAttaches covers `kuke run --clone <cell>`: the
// fused form forks the source cell's recipe via the shared cell.Materialize and
// create+starts the clone via CreateCell (the create cell verb would
// MaterializeCell and leave it stopped). The materialisation details are
// covered by cmd/kuke/create/cell's clone tests; here we verify run's dispatch.
func TestRun_FromClone_CreatesStartsAttaches(t *testing.T) {
	t.Cleanup(viper.Reset)
	src := sourceConfigCellForRun()
	fc := &fakeClient{
		getCellFn: func(doc v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
			if doc.Metadata.Name == src.Metadata.Name {
				return kukeonv1.GetCellResult{Cell: src, MetadataExists: true}, nil
			}
			return kukeonv1.GetCellResult{MetadataExists: false}, errdefs.ErrCellNotFound
		},
		getConfigFn: func(v1beta1.CellConfigDoc) (kukeonv1.GetConfigResult, error) {
			return kukeonv1.GetConfigResult{Config: configDoc(), MetadataExists: true}, nil
		},
		getBlueprintFn: func(v1beta1.CellBlueprintDoc) (kukeonv1.GetBlueprintResult, error) {
			return kukeonv1.GetBlueprintResult{Blueprint: configBlueprintDoc(), MetadataExists: true}, nil
		},
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"--clone", src.Metadata.Name, "--realm", "cfg-realm", "-d"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if fc.createCalls != 1 {
		t.Fatalf("CreateCell calls=%d want 1 (fused clone create+start)", fc.createCalls)
	}
	// Auto-name <source>-<6hex>, source-cell annotation, lineage label inherited.
	if got := fc.createDoc.Metadata.Name; !regexp.MustCompile(`^prod-src-[0-9a-f]{6}$`).MatchString(got) {
		t.Errorf("clone name=%q want prod-src-<6hex>", got)
	}
	if got := fc.createDoc.Metadata.Annotations["kukeon.io/source-cell"]; got != src.Metadata.Name {
		t.Errorf("source-cell annotation=%q want %q", got, src.Metadata.Name)
	}
	if got := fc.createDoc.Metadata.Labels["kukeon.io/config"]; got != "prod" {
		t.Errorf("kukeon.io/config label=%q want prod (lineage inherited)", got)
	}
}

// TestRun_Fused_NameCollision_Refuses covers the fused create path with an
// explicit --name that collides with a live cell: the create form refuses
// (parity with `kuke create cell`) and points at `kuke run <cell>` for the
// start+attach-existing path. CreateCell must not fire.
func TestRun_Fused_NameCollision_Refuses(t *testing.T) {
	t.Cleanup(viper.Reset)
	fc := &fakeClient{
		getBlueprintFn: func(v1beta1.CellBlueprintDoc) (kukeonv1.GetBlueprintResult, error) {
			return kukeonv1.GetBlueprintResult{Blueprint: blueprintDoc(), MetadataExists: true}, nil
		},
		getCellFn: func(doc v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
			// The explicit --name "pinned" already exists.
			live := doc
			live.Status.State = v1beta1.CellStateReady
			return kukeonv1.GetCellResult{Cell: live, MetadataExists: true}, nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"--from-blueprint", "web", "--name", "pinned", "--realm", "my-realm", "-d"})

	err := cmd.Execute()
	if err == nil {
		t.Fatalf("Execute err=nil want collision refusal")
	}
	for _, want := range []string{`cell "pinned" already exists`, "kuke run pinned", "kuke delete cell pinned"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err=%q missing substring %q", err, want)
		}
	}
	if fc.createCalls != 0 {
		t.Errorf("CreateCell calls=%d want 0 (refuse on collision)", fc.createCalls)
	}
}

// TestRun_Name_RejectedWithPositionalAndFile covers validateSourceFlagCompat:
// --name names the cell only on the fused create path; the existing-cell
// positional and -f take their name from the positional / metadata.name.
func TestRun_Name_RejectedWithPositionalAndFile(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{
			"positional",
			[]string{"mycell", "--name", "foo", "-d"},
			"--name is only valid with --image/--from-blueprint/--from-config/--clone, not the <cell> positional",
		},
		{
			"file",
			[]string{"-f", "/tmp/never-read.yaml", "--name", "foo", "-d"},
			"--name is only valid with --image/--from-blueprint/--from-config/--clone, not -f/--file",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(viper.Reset)
			fc := &fakeClient{}
			cmd, _ := newCmd(t, fc)
			cmd.SetArgs(tc.args)
			err := cmd.Execute()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v want substring %q", err, tc.want)
			}
		})
	}
}
