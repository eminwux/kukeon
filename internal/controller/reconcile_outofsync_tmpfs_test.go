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

package controller_test

import (
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/apischeme"
	"github.com/eminwux/kukeon/internal/cellconfig"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	ext "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// attachableBlueprint is sampleReferencedBlueprint with its one container
// attachable, so a Config's spec.tmpfs has somewhere to land.
func attachableBlueprint() ext.CellBlueprintDoc {
	bp := sampleReferencedBlueprint()
	bp.Spec.Cell.Containers[0].Attachable = true
	return bp
}

func tmpfsSampleConfig(mounts ...ext.ContainerTmpfsMount) ext.CellConfigDoc {
	cfg := sampleConfig()
	cfg.Spec.Tmpfs = mounts
	return cfg
}

func materializeCellFrom(t *testing.T, cfg ext.CellConfigDoc, bp ext.CellBlueprintDoc) intmodel.Cell {
	t.Helper()
	cellDoc, err := cellconfig.MaterializeWithName(cfg, bp, cellconfig.Prefix(cfg))
	if err != nil {
		t.Fatalf("cellconfig.MaterializeWithName: %v", err)
	}
	cell, err := apischeme.ConvertCellDocToInternal(cellDoc)
	if err != nil {
		t.Fatalf("ConvertCellDocToInternal: %v", err)
	}
	return cell
}

// Adding, resizing or removing a Config's spec.tmpfs marks the Config's
// existing cells OutOfSync, naming tmpfs as the field that differs; an
// unchanged spec.tmpfs keeps them in sync (#1717).
func TestReconcileCells_OutOfSync_ConfigTmpfsChange(t *testing.T) {
	store8 := ext.ContainerTmpfsMount{Path: "/var/lib/containerd", SizeBytes: 8 << 30}
	store4 := ext.ContainerTmpfsMount{Path: "/var/lib/containerd", SizeBytes: 4 << 30}
	cases := map[string]struct {
		live, stored ext.CellConfigDoc
		drift        bool
	}{
		"add":       {tmpfsSampleConfig(), tmpfsSampleConfig(store8), true},
		"resize":    {tmpfsSampleConfig(store4), tmpfsSampleConfig(store8), true},
		"remove":    {tmpfsSampleConfig(store8), tmpfsSampleConfig(), true},
		"unchanged": {tmpfsSampleConfig(store8), tmpfsSampleConfig(store8), false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			live := materializeCellFrom(t, tc.live, attachableBlueprint())
			stored := tc.stored
			mock := stubLineageRunner(
				func(intmodel.CellConfig) (intmodel.CellConfig, error) {
					return configCarrier(t, stored), nil
				},
				func(intmodel.CellBlueprint) (intmodel.CellBlueprint, error) {
					return blueprintCarrier(t, attachableBlueprint()), nil
				},
				nil,
			)
			_, captured := runOutOfSyncHarness(t, live, mock)
			if !tc.drift {
				if captured != nil && captured.Status.OutOfSync {
					t.Fatalf("OutOfSync = true (%q), want the cell in sync", captured.Status.OutOfSyncReason)
				}
				return
			}
			if captured == nil || !captured.Status.OutOfSync {
				t.Fatalf("cell not marked OutOfSync after a spec.tmpfs change")
			}
			if !strings.Contains(captured.Status.OutOfSyncReason, "tmpfs") {
				t.Errorf("OutOfSyncReason = %q, want tmpfs named", captured.Status.OutOfSyncReason)
			}
		})
	}
}
