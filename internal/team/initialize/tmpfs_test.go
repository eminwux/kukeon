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
	"reflect"
	"slices"
	"strings"
	"testing"

	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/config"
)

// tmpfsTeam is a team with two role entries on the same role: dev declares
// tmpfs mounts, ops does not.
func tmpfsTeam(devExtra string) []byte {
	return tmpfsTeamAt(devExtra, "/var/lib/containerd")
}

// tmpfsTeamAt is tmpfsTeam with the dev entry's tmpfs at path.
func tmpfsTeamAt(devExtra, path string) []byte {
	return []byte("apiVersion: v1beta1\nkind: Team\nmetadata: {name: crew}\nspec:\n" +
		"  harnesses:\n    - codex\n    - claude\n" +
		"  roles:\n" +
		"    - name: dev\n      source: kukeon\n      path: team/roles/majordomo\n" + devExtra +
		"      tmpfs:\n        - { path: " + path + ", size: 8Gi }\n" +
		"    - name: ops\n      source: kukeon\n      path: team/roles/majordomo\n")
}

// TestRoleTmpfsComposesIntoConfigs: every Config of the role entry that
// declares tmpfs gets it as spec.tmpfs in bytes, the Configs of the other
// entry get none, and kuke team export writes the entry's tmpfs back
// unchanged (issue #1717).
func TestRoleTmpfsComposesIntoConfigs(t *testing.T) {
	c, opts := setupCells(t)
	if _, err := ApplyFile(t.Context(), opts, tmpfsTeam(""), "crew.yaml"); err != nil {
		t.Fatal(err)
	}
	want := []api.ContainerTmpfsMount{{Path: "/var/lib/containerd", SizeBytes: 8589934592}}
	var dev, ops []string
	for _, cfg := range c.configs {
		switch cfg.Metadata.Labels[api.LabelRole] {
		case "dev":
			dev = append(dev, cfg.Metadata.Name)
			if !reflect.DeepEqual(cfg.Spec.Tmpfs, want) {
				t.Errorf("config %s spec.tmpfs = %+v, want %+v", cfg.Metadata.Name, cfg.Spec.Tmpfs, want)
			}
		case "ops":
			ops = append(ops, cfg.Metadata.Name)
			if cfg.Spec.Tmpfs != nil {
				t.Errorf("config %s spec.tmpfs = %+v, want none", cfg.Metadata.Name, cfg.Spec.Tmpfs)
			}
		}
	}
	if len(dev) < 2 || len(ops) < 2 {
		t.Fatalf("configs: dev %v, ops %v", dev, ops)
	}

	raw, err := Export(t.Context(), c, "crew", ExportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	team, err := config.DecodeTeamDeclaration(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("export does not decode: %v\n%s", err, raw)
	}
	wantRole := []config.RoleTmpfs{{Path: "/var/lib/containerd", Size: "8Gi"}}
	if len(team.Spec.Roles) != 2 || !slices.Equal(team.Spec.Roles[0].Tmpfs, wantRole) ||
		team.Spec.Roles[1].Tmpfs != nil {
		t.Fatalf("exported tmpfs:\n%s", raw)
	}
	before := slices.Clone(c.teams["crew"])
	if _, err = ApplyFile(t.Context(), opts, raw, "crew.yaml"); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, c.teams["crew"]) {
		t.Fatalf("re-applying the export changed the Team:\n%s\n---\n%s", before, c.teams["crew"])
	}
}

// TestRoleTmpfsBlueprintClash: a path the harness blueprint already mounts on
// the work container, here the /opt/cni bind of the root posture component a
// root role enables, is refused at composition naming the team, the role
// entry and the path.
func TestRoleTmpfsBlueprintClash(t *testing.T) {
	_, opts := setupCells(t)
	_, err := ApplyFile(t.Context(), opts, tmpfsTeamAt("      needs: { image: [go, root] }\n", "/opt/cni"), "crew.yaml")
	if err == nil {
		t.Fatal("a tmpfs over the root component's mount was accepted")
	}
	for _, part := range []string{`team "crew"`, `role entry "dev"`, `"/opt/cni"`} {
		if !strings.Contains(err.Error(), part) {
			t.Fatalf("err = %v, want it to name %s", err, part)
		}
	}
}

// TestRoleTmpfsGivesARootRoleItsStore: the root posture component mounts no
// runtime store, so a root role declares containerd's (#1947).
func TestRoleTmpfsGivesARootRoleItsStore(t *testing.T) {
	_, opts := setupCells(t)
	if _, err := ApplyFile(t.Context(), opts, tmpfsTeam("      needs: { image: [go, root] }\n"), "crew.yaml"); err != nil {
		t.Fatalf("a root role's containerd store was refused: %v", err)
	}
}
