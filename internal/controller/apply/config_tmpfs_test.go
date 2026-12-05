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

package apply

import (
	"errors"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	ext "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// tmpfsRootBlueprint has an optional `root` component that mounts the
// containerd store on the attachable work container, as the shared root
// posture component does.
func tmpfsRootBlueprint() ext.CellBlueprintDoc {
	return ext.CellBlueprintDoc{
		APIVersion: ext.APIVersionV1Beta1,
		Kind:       ext.KindCellBlueprint,
		Metadata:   ext.CellBlueprintMetadata{Name: "claude", Realm: "default"},
		Spec: ext.CellBlueprintSpec{
			Cell: ext.BlueprintCellSpec{
				Tty:        &ext.CellTty{Default: "work"},
				Containers: []ext.BlueprintContainer{{ID: "work", Image: "img", Attachable: true}},
			},
			Components: []ext.BlueprintComponent{{
				Kind: "posture", Name: "root", Optional: true,
				Tmpfs: []ext.ContainerTmpfsMount{{Path: "/var/lib/containerd", SizeBytes: 4 << 30}},
			}},
		},
	}
}

func tmpfsConfig(components ...string) ext.CellConfigDoc {
	return ext.CellConfigDoc{
		APIVersion: ext.APIVersionV1Beta1,
		Kind:       ext.KindCellConfig,
		Metadata:   ext.CellConfigMetadata{Name: "kukeon-dev-claude", Realm: "default"},
		Spec: ext.CellConfigSpec{
			Blueprint:  ext.CellConfigBlueprintRef{Name: "claude", Realm: "default"},
			Components: components,
			Tmpfs:      []ext.ContainerTmpfsMount{{Path: "/var/lib/containerd", SizeBytes: 8 << 30}},
		},
	}
}

// Config apply refuses a spec.tmpfs path the blueprint mounts once the
// Config's components are folded in, and accepts it while the component that
// mounts it is off (#1717).
func TestValidateConfigTmpfsAgainstBlueprint(t *testing.T) {
	err := validateConfigAgainstBlueprint(tmpfsConfig("root"), tmpfsRootBlueprint())
	if !errors.Is(err, errdefs.ErrConfigTmpfs) {
		t.Fatalf("err = %v, want ErrConfigTmpfs", err)
	}
	if !strings.Contains(err.Error(), "/var/lib/containerd") || !strings.Contains(err.Error(), "kukeon-dev-claude") {
		t.Fatalf("err = %v, want it to name the path and the config", err)
	}
	if err = validateConfigAgainstBlueprint(tmpfsConfig(), tmpfsRootBlueprint()); err != nil {
		t.Fatalf("root component off: %v", err)
	}
	bad := tmpfsConfig()
	bad.Spec.Tmpfs[0].SizeBytes = 0
	if err = validateConfigAgainstBlueprint(bad, tmpfsRootBlueprint()); !errors.Is(err, errdefs.ErrConfigTmpfs) {
		t.Fatalf("zero size: err = %v, want ErrConfigTmpfs", err)
	}
}
