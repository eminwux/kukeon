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

package shared

import (
	"fmt"
	"strings"

	"github.com/eminwux/kukeon/internal/cellconfig"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// Sync states of a cell relative to its lineage Config, as the SYNC column of
// `kuke get cell` shows them.
const (
	// SyncStateSynced: the cell runs what its lineage Config renders.
	SyncStateSynced = "Synced"
	// SyncStateOutOfSync: the next start would change the running workload,
	// or the lineage Config was deleted.
	SyncStateOutOfSync = "OutOfSync"
	// SyncStateUnsyncable: the lineage Config cannot be rendered
	// (status.outOfSyncError is set, issue #2007). The cell starts and
	// recovers from its stored spec.
	SyncStateUnsyncable = "Unsyncable"
	// SyncStateNone: the cell has no kukeon.io/config lineage label, so
	// nothing tracks its sync state.
	SyncStateNone = "-"
	// SyncHeldMarker follows the state of a cell whose sync is held
	// (v1beta1.AnnotationSyncHold, issue #2003).
	SyncHeldMarker = " (held)"
)

// HasConfigLineage reports whether a cell carries the kukeon.io/config
// lineage label (mirroring configLineage in
// internal/controller/reconcile_outofsync.go).
func HasConfigLineage(c *v1beta1.CellDoc) bool {
	return strings.TrimSpace(c.Metadata.Labels[cellconfig.LabelConfig]) != ""
}

// CellSyncHeld reports whether a cell's sync is held: starts run its on-disk
// spec and skip the reapply of its lineage Config (issue #2003).
func CellSyncHeld(c *v1beta1.CellDoc) bool {
	return strings.EqualFold(strings.TrimSpace(c.Metadata.Annotations[v1beta1.AnnotationSyncHold]), "true")
}

// CellSyncState returns a cell's sync state, without the held marker.
func CellSyncState(c *v1beta1.CellDoc) string {
	switch {
	case !HasConfigLineage(c):
		return SyncStateNone
	case strings.TrimSpace(c.Status.OutOfSyncError) != "":
		return SyncStateUnsyncable
	case c.Status.OutOfSync:
		return SyncStateOutOfSync
	default:
		return SyncStateSynced
	}
}

// CellSyncColumn returns the SYNC column of a cell: its sync state, followed
// by SyncHeldMarker when its sync is held.
func CellSyncColumn(c *v1beta1.CellDoc) string {
	state := CellSyncState(c)
	if state != SyncStateNone && CellSyncHeld(c) {
		return state + SyncHeldMarker
	}
	return state
}

// StartNotices returns the notices `kuke start` and `kuke restart` print for
// the cell a start returned. A notice never fails the start.
//
//   - Unsyncable (issue #2007): the Config could not be rendered, so the cell
//     was started on its stored spec. kukeond sets OutOfSyncError on the cell
//     a start returns from the render that start did, not from the last
//     reconcile tick (issue #2011).
//   - Held and OutOfSync (issue #2003): the Config changes were not applied.
func StartNotices(c *v1beta1.CellDoc) []string {
	name := c.Metadata.Name
	var notices []string
	switch CellSyncState(c) {
	case SyncStateUnsyncable:
		notices = append(notices, fmt.Sprintf(
			"Notice: the Config of cell %q could not be rendered: %s. The cell was started on its stored spec.",
			name, strings.TrimSpace(c.Status.OutOfSyncError)))
	case SyncStateOutOfSync:
		if CellSyncHeld(c) {
			notice := fmt.Sprintf("Notice: cell %q is held, so its Config changes were not applied", name)
			if reason := strings.TrimSpace(c.Status.OutOfSyncReason); reason != "" {
				notice += " (" + reason + ")"
			}
			notices = append(notices, notice+fmt.Sprintf(
				". Run `kuke unhold %s`, then `kuke restart %s`, to apply them.", name, name))
		}
	}
	return notices
}
