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

package controller

import (
	"fmt"
	"maps"
	"strings"

	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// syncHoldValue is the AnnotationSyncHold value that holds a cell.
const syncHoldValue = "true"

// SyncHoldTarget names the cell a SetSyncHold holds or releases.
type SyncHoldTarget struct {
	Name  string
	Realm string
	Space string
	Stack string
}

// SetSyncHoldResult reports whether the cell is held after the call and
// whether its stored document changed.
type SetSyncHoldResult struct {
	Held    bool
	Changed bool
}

// SetSyncHold sets (hold true) or clears the sync hold of a Config-lineage
// cell (v1beta1.AnnotationSyncHold, issue #2003). While it is set, StartCell
// skips the lineage reapply and runs the cell's on-disk spec. Only the
// annotation changes, under the per-cell lock: annotations are never compared
// for drift, so no cell is restarted, recreated or re-flagged. Both directions
// are idempotent.
//
// A cell without a `kukeon.io/config` lineage label has no reapply to hold and
// is refused with errdefs.ErrCellNotFromConfig; a missing cell returns
// errdefs.ErrCellNotFound. Neither writes anything.
func (b *Exec) SetSyncHold(target SyncHoldTarget, hold bool) (SetSyncHoldResult, error) {
	cell := intmodel.Cell{
		Metadata: intmodel.CellMetadata{Name: strings.TrimSpace(target.Name)},
		Spec: intmodel.CellSpec{
			RealmName: strings.TrimSpace(target.Realm),
			SpaceName: strings.TrimSpace(target.Space),
			StackName: strings.TrimSpace(target.Stack),
		},
	}
	switch {
	case cell.Metadata.Name == "":
		return SetSyncHoldResult{}, errdefs.ErrCellNameRequired
	case cell.Spec.RealmName == "":
		return SetSyncHoldResult{}, errdefs.ErrRealmNameRequired
	case cell.Spec.SpaceName == "":
		return SetSyncHoldResult{}, errdefs.ErrSpaceNameRequired
	case cell.Spec.StackName == "":
		return SetSyncHoldResult{}, errdefs.ErrStackNameRequired
	}

	var (
		result  SetSyncHoldResult
		refusal error
	)
	err := b.runner.PatchCellMetadata(cell, func(fresh *intmodel.Cell) bool {
		if _, ok := configLineage(*fresh); !ok {
			refusal = fmt.Errorf("cell %q has no %s label: %w",
				fresh.Metadata.Name, "kukeon.io/config", errdefs.ErrCellNotFromConfig)
			return false
		}
		annotations, changed := withSyncHold(fresh.Metadata.Annotations, hold)
		result = SetSyncHoldResult{Held: hold, Changed: changed}
		if changed {
			fresh.Metadata.Annotations = annotations
		}
		return changed
	})
	if err != nil {
		return SetSyncHoldResult{}, err
	}
	if refusal != nil {
		return SetSyncHoldResult{}, refusal
	}
	return result, nil
}

// withSyncHold returns annotations with the sync hold set or removed, and
// whether that changed them. The input map is never modified.
func withSyncHold(annotations map[string]string, hold bool) (map[string]string, bool) {
	value, present := annotations[v1beta1.AnnotationSyncHold]
	if (hold && value == syncHoldValue) || (!hold && !present) {
		return annotations, false
	}
	out := maps.Clone(annotations)
	if out == nil {
		out = map[string]string{}
	}
	if hold {
		out[v1beta1.AnnotationSyncHold] = syncHoldValue
	} else {
		delete(out, v1beta1.AnnotationSyncHold)
	}
	return out, true
}

// cellSyncHeld reports whether annotations hold the cell's sync.
func cellSyncHeld(annotations map[string]string) bool {
	return strings.EqualFold(strings.TrimSpace(annotations[v1beta1.AnnotationSyncHold]), syncHoldValue)
}

// CellSyncHeld reports whether a cell's sync is held (issue #2003).
func CellSyncHeld(cell intmodel.Cell) bool {
	return cellSyncHeld(cell.Metadata.Annotations)
}
