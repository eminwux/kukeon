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

package runner

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
)

// TestDocumentStores_YAMLFileNames pins issue #1720's file names: a
// CellBlueprint, a CellConfig and a Config's schedule status are stored as
// <name>.yaml, get, list and delete find them by name, a listing does not show
// the extension, and a name that itself ends in ".yaml" round-trips.
func TestDocumentStores_YAMLFileNames(t *testing.T) {
	for _, name := range []string{"web", "web.yaml"} {
		t.Run(name, func(t *testing.T) {
			runPath := t.TempDir()
			r := newMetadataTestExec(t, runPath, time.Now())

			seedBlueprint(t, r, name, "default", "sp", "")
			bpFile := filepath.Join(fs.BlueprintsDir(runPath, "default", "sp", ""), name+".yaml")
			if _, err := os.Stat(bpFile); err != nil {
				t.Fatalf("blueprint file: %v", err)
			}
			bp := intmodel.CellBlueprint{Metadata: intmodel.CellBlueprintMetadata{
				Name: name, Realm: "default", Space: "sp",
			}}
			if _, err := r.GetBlueprint(bp); err != nil {
				t.Fatalf("GetBlueprint(%q): %v", name, err)
			}
			blueprints, err := r.ListBlueprints("default", "sp", "")
			if err != nil || len(blueprints) != 1 || blueprints[0].Metadata.Name != name {
				t.Fatalf("ListBlueprints = %+v, %v; want only %q", blueprints, err, name)
			}
			if err = r.DeleteBlueprint(bp); err != nil {
				t.Fatalf("DeleteBlueprint(%q): %v", name, err)
			}
			if _, err = os.Stat(bpFile); !os.IsNotExist(err) {
				t.Errorf("blueprint file after delete: %v", err)
			}

			seedConfig(t, r, name, "default", "sp", "")
			cfgFile := filepath.Join(fs.ConfigsDir(runPath, "default", "sp", ""), name+".yaml")
			if _, err = os.Stat(cfgFile); err != nil {
				t.Fatalf("config file: %v", err)
			}
			cfg := intmodel.CellConfig{Metadata: intmodel.CellConfigMetadata{
				Name: name, Realm: "default", Space: "sp",
			}}
			if _, err = r.GetConfig(cfg); err != nil {
				t.Fatalf("GetConfig(%q): %v", name, err)
			}
			configs, err := r.ListConfigs("default", "sp", "")
			if err != nil || len(configs) != 1 || configs[0].Metadata.Name != name {
				t.Fatalf("ListConfigs = %+v, %v; want only %q", configs, err, name)
			}

			if err = r.WriteConfigScheduleStatus(cfg, intmodel.CellConfigScheduleStatus{LastCell: "c1"}); err != nil {
				t.Fatalf("WriteConfigScheduleStatus: %v", err)
			}
			statusFile := filepath.Join(fs.ConfigStatusDir(runPath, "default", "sp", ""), name+".yaml")
			if _, err = os.Stat(statusFile); err != nil {
				t.Fatalf("schedule status file: %v", err)
			}
			status, ok, err := r.GetConfigScheduleStatus(cfg)
			if err != nil || !ok || status.LastCell != "c1" {
				t.Fatalf("GetConfigScheduleStatus = %+v, %v, %v", status, ok, err)
			}
			if err = r.DeleteConfigScheduleStatus(cfg); err != nil {
				t.Fatalf("DeleteConfigScheduleStatus: %v", err)
			}
			if _, err = os.Stat(statusFile); !os.IsNotExist(err) {
				t.Errorf("schedule status file after delete: %v", err)
			}

			if err = r.DeleteConfig(cfg); err != nil {
				t.Fatalf("DeleteConfig(%q): %v", name, err)
			}
			if _, err = os.Stat(cfgFile); !os.IsNotExist(err) {
				t.Errorf("config file after delete: %v", err)
			}
		})
	}
}
