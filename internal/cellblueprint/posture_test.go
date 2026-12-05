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

package cellblueprint_test

import (
	"errors"
	"testing"

	"github.com/eminwux/kukeon/internal/cellblueprint"
	"github.com/eminwux/kukeon/internal/errdefs"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// postureDoc is a one-container blueprint with a root and a host-mount posture
// component (#1911).
func postureDoc() v1beta1.CellBlueprintDoc {
	return v1beta1.CellBlueprintDoc{
		APIVersion: v1beta1.APIVersionV1Beta1,
		Kind:       v1beta1.KindCellBlueprint,
		Metadata:   v1beta1.CellBlueprintMetadata{Name: "claude", Realm: "default"},
		Spec: v1beta1.CellBlueprintSpec{
			Components: []v1beta1.BlueprintComponent{
				{
					Kind: v1beta1.ComponentKindPosture, Name: "root", Optional: true, Requires: []string{"root"},
					Privileged: true, NestedCgroupRuntime: true, Env: []string{"IS_SANDBOX=1"},
					Volumes: []v1beta1.VolumeMount{{Source: "/opt/cni", Target: "/opt/cni"}},
					Tmpfs:   []v1beta1.ContainerTmpfsMount{{Path: "/var/lib/docker"}},
				},
				{
					Kind: v1beta1.ComponentKindPosture, Name: "kukeond-socket", Optional: true,
					Volumes: []v1beta1.VolumeMount{{
						Source: cellblueprint.SocketDirVar + "/kukeond", Target: "/run/kukeon/kukeond", ReadOnly: true,
					}},
				},
			},
			Cell: v1beta1.BlueprintCellSpec{Containers: []v1beta1.BlueprintContainer{
				{ID: "work", Image: "img", Attachable: true},
			}},
		},
	}
}

func TestFlatten_PostureComponents(t *testing.T) {
	doc := postureDoc()
	if err := cellblueprint.ValidateDeclaration(doc); err != nil {
		t.Fatal(err)
	}
	none, err := cellblueprint.Flatten(doc, cellblueprint.FlattenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	c := none.Doc.Spec.Cell.Containers[0]
	if c.Privileged || none.Doc.Spec.Cell.NestedCgroupRuntime || len(c.Volumes) != 0 || len(c.Tmpfs) != 0 {
		t.Fatalf("no component enabled, cell = %+v", c)
	}
	root, err := cellblueprint.Flatten(
		doc,
		cellblueprint.FlattenOptions{Components: []string{"root", "kukeond-socket"}},
	)
	if err != nil {
		t.Fatal(err)
	}
	c = root.Doc.Spec.Cell.Containers[0]
	if !c.Privileged || !root.Doc.Spec.Cell.NestedCgroupRuntime || len(c.Volumes) != 2 || len(c.Tmpfs) != 1 {
		t.Fatalf("root and socket enabled, cell = %+v", c)
	}
	if len(root.Doc.Spec.Requires) != 1 || root.Doc.Spec.Requires[0] != "root" {
		t.Fatalf("requires = %v", root.Doc.Spec.Requires)
	}
	// The input is untouched.
	if len(doc.Spec.Cell.Containers[0].Volumes) != 0 || doc.Spec.Cell.Containers[0].Privileged {
		t.Fatal("Flatten mutated the blueprint")
	}
}

func TestFlatten_PostureMountConflict(t *testing.T) {
	doc := postureDoc()
	doc.Spec.Cell.Containers[0].Volumes = []v1beta1.VolumeMount{{Source: "/srv", Target: "/opt/cni"}}
	_, err := cellblueprint.Flatten(doc, cellblueprint.FlattenOptions{Components: []string{"root"}})
	if !errors.Is(err, errdefs.ErrBlueprintComponentConflict) {
		t.Fatalf("err = %v", err)
	}
}

func TestValidateDeclaration_PostureMounts(t *testing.T) {
	for name, change := range map[string]func(*v1beta1.BlueprintComponent){
		"relative target": func(c *v1beta1.BlueprintComponent) { c.Volumes[0].Target = "opt/cni" },
		"no source":       func(c *v1beta1.BlueprintComponent) { c.Volumes[0].Source = "" },
		"volume kind":     func(c *v1beta1.BlueprintComponent) { c.Volumes[0].Kind = v1beta1.VolumeKindVolume },
		"relative tmpfs":  func(c *v1beta1.BlueprintComponent) { c.Tmpfs[0].Path = "var" },
	} {
		t.Run(name, func(t *testing.T) {
			doc := postureDoc()
			change(&doc.Spec.Components[0])
			if err := cellblueprint.ValidateDeclaration(doc); !errors.Is(err, errdefs.ErrBlueprintComponent) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}
