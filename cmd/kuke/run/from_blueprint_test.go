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

// blueprintDoc returns a minimal runnable CellBlueprintDoc the fake daemon can
// hand back over GetBlueprint, with one ${TAG} parameter substituted into the
// image.
func blueprintDoc() v1beta1.CellBlueprintDoc {
	def := "latest"
	return v1beta1.CellBlueprintDoc{
		APIVersion: v1beta1.APIVersionV1Beta1,
		Kind:       v1beta1.KindCellBlueprint,
		Metadata: v1beta1.CellBlueprintMetadata{
			Name:  "web",
			Realm: "my-realm",
			Space: "my-space",
			Stack: "my-stack",
		},
		Spec: v1beta1.CellBlueprintSpec{
			Prefix:     "web",
			Parameters: []v1beta1.CellBlueprintParameter{{Name: "TAG", Default: &def}},
			Cell: v1beta1.BlueprintCellSpec{
				Containers: []v1beta1.BlueprintContainer{
					{ID: "main", Image: "registry.example.com/web:${TAG}", Attachable: true},
				},
			},
		},
	}
}

func TestRun_FromBlueprint_ResolvesAndCreates(t *testing.T) {
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		getBlueprintFn: func(doc v1beta1.CellBlueprintDoc) (kukeonv1.GetBlueprintResult, error) {
			// The lookup carries the requested name + scope; echo back the body.
			if doc.Metadata.Name != "web" {
				t.Errorf("lookup name=%q want web", doc.Metadata.Name)
			}
			return kukeonv1.GetBlueprintResult{Blueprint: blueprintDoc(), MetadataExists: true}, nil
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
	cmd.SetArgs([]string{"--from-blueprint", "web", "--param", "TAG=v2", "--realm", "my-realm", "-d"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if fc.createCalls != 1 {
		t.Fatalf("CreateCell calls=%d want 1", fc.createCalls)
	}
	// Fresh <prefix>-<6hex> name, scope from blueprint metadata, ${TAG} filled.
	if got := fc.createDoc.Metadata.Name; !regexp.MustCompile(`^web-[0-9a-f]{6}$`).MatchString(got) {
		t.Errorf("cell name=%q want web-<6hex>", got)
	}
	if got := fc.createDoc.Spec.RealmID; got != "my-realm" {
		t.Errorf("RealmID=%q want my-realm", got)
	}
	if got := fc.createDoc.Spec.Containers[0].Image; got != "registry.example.com/web:v2" {
		t.Errorf("image=%q want ${TAG} substituted to v2", got)
	}
}

// TestRun_FromBlueprint_IgnoreDiskPressure_ThreadsToSpec pins that the
// `--ignore-disk-pressure` flag on `kuke run` reaches Spec.IgnoreDiskPressure
// on the fused create+start+attach path. The flag is registered by
// cell.RegisterSourceFlags (shared with `kuke create cell`) and is read off
// cmd.Flags() rather than viper — the run side has no viper bind for the key,
// so a `viper.GetBool` read would silently see false and drop the operator's
// opt-in past the daemon's disk-pressure guard.
func TestRun_FromBlueprint_IgnoreDiskPressure_ThreadsToSpec(t *testing.T) {
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		getBlueprintFn: func(v1beta1.CellBlueprintDoc) (kukeonv1.GetBlueprintResult, error) {
			return kukeonv1.GetBlueprintResult{Blueprint: blueprintDoc(), MetadataExists: true}, nil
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
	cmd.SetArgs([]string{
		"--from-blueprint", "web", "--param", "TAG=v2",
		"--realm", "my-realm", "--ignore-disk-pressure", "-d",
	})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !fc.createDoc.Spec.IgnoreDiskPressure {
		t.Errorf("Spec.IgnoreDiskPressure=false, want true (--ignore-disk-pressure was set)")
	}
}

// TestRun_FromBlueprint_NoIgnoreDiskPressure_LeavesSpecFalse is the negative
// counterpart: omitting `--ignore-disk-pressure` leaves Spec.IgnoreDiskPressure
// at its zero value, so the daemon's CreateCell guard still applies.
func TestRun_FromBlueprint_NoIgnoreDiskPressure_LeavesSpecFalse(t *testing.T) {
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		getBlueprintFn: func(v1beta1.CellBlueprintDoc) (kukeonv1.GetBlueprintResult, error) {
			return kukeonv1.GetBlueprintResult{Blueprint: blueprintDoc(), MetadataExists: true}, nil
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
	cmd.SetArgs([]string{"--from-blueprint", "web", "--param", "TAG=v2", "--realm", "my-realm", "-d"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if fc.createDoc.Spec.IgnoreDiskPressure {
		t.Errorf("Spec.IgnoreDiskPressure=true, want false (flag omitted)")
	}
}

// TestRun_RequireSynced_RejectedOutsideFile pins that --require-synced rejects
// at parse time on the positional and the fused source paths rather than
// silently no-op'ing. The flag compares the live cell against the source
// manifest, which only -f supplies (the fused paths refuse on --name collision
// rather than diverge, and the existing-cell positional has no source).
func TestRun_RequireSynced_RejectedOutsideFile(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{
			name: "positional",
			args: []string{"my-cell", "--require-synced", "-d"},
		},
		{
			name: "from-blueprint",
			args: []string{"--from-blueprint", "web", "--require-synced", "-d"},
		},
		{
			name: "from-config",
			args: []string{"--from-config", "prod", "--require-synced", "-d"},
		},
		{
			name: "clone",
			args: []string{"--clone", "src", "--require-synced", "-d"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(viper.Reset)
			cmd, _ := newCmd(t, &fakeClient{})
			cmd.SetArgs(tc.args)
			err := cmd.Execute()
			if err == nil {
				t.Fatalf("Execute returned nil, want --require-synced rejection")
			}
			if !strings.Contains(err.Error(), "--require-synced is only valid with -f/--file") {
				t.Errorf("err=%q should reject --require-synced as -f-only", err)
			}
		})
	}
}

func TestRun_FromBlueprint_NotFound_Errors(t *testing.T) {
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		getBlueprintFn: func(v1beta1.CellBlueprintDoc) (kukeonv1.GetBlueprintResult, error) {
			return kukeonv1.GetBlueprintResult{MetadataExists: false}, nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"--from-blueprint", "ghost", "--realm", "my-realm", "-d"})

	err := cmd.Execute()
	if err == nil || !errors.Is(err, errdefs.ErrBlueprintNotFound) {
		t.Fatalf("err=%v want ErrBlueprintNotFound", err)
	}
	if fc.createCalls != 0 {
		t.Errorf("CreateCell called %d times, want 0 on not-found", fc.createCalls)
	}
}

func TestRun_FromBlueprint_NameOverride(t *testing.T) {
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		getBlueprintFn: func(v1beta1.CellBlueprintDoc) (kukeonv1.GetBlueprintResult, error) {
			return kukeonv1.GetBlueprintResult{Blueprint: blueprintDoc(), MetadataExists: true}, nil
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
	cmd.SetArgs([]string{"--from-blueprint", "web", "--name", "pinned", "--realm", "my-realm", "-d"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := fc.createDoc.Metadata.Name; got != "pinned" {
		t.Errorf("cell name=%q want pinned (--name override)", got)
	}
}
