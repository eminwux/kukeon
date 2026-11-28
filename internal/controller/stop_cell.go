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

	"github.com/eminwux/kukeon/internal/kukettynotify"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
)

// StopCellResult reports the outcome of stopping a cell.
type StopCellResult struct {
	Cell    intmodel.Cell
	Stopped bool
}

// StopCell stops all containers in a cell and updates the cell metadata state.
// Clients attached to the cell's terminals see the "stopping" notice first.
func (b *Exec) StopCell(cell intmodel.Cell) (StopCellResult, error) {
	return b.StopCellWithNotice(cell, kukettynotify.EventStopping)
}

// StopCellWithNotice is StopCell announcing notice to the clients attached to
// the cell's terminals (issue #1787): kukettynotify.EventRestarting for
// restart's stop. Any other value shows the "stopping" notice.
func (b *Exec) StopCellWithNotice(cell intmodel.Cell, notice kukettynotify.Event) (StopCellResult, error) {
	var result StopCellResult

	internalCell, err := b.validateAndGetCell(cell)
	if err != nil {
		return result, err
	}

	// Stop all containers in the cell. The runner persists the label it
	// chose (Stopped, Stopped + OperatorStopped, or an Exited / Error label
	// kept as it was; see classifyOperatorStop) under the per-cell lock, and
	// is the only writer of the verb's outcome: a second write here, from a
	// snapshot taken outside the lock, could overwrite a concurrent locked
	// writer's update (issue #1569).
	if notice == kukettynotify.EventRestarting {
		internalCell, err = b.runner.StopCellNotifying(internalCell, notice)
	} else {
		internalCell, err = b.runner.StopCell(internalCell)
	}
	if err != nil {
		return result, fmt.Errorf("failed to stop cell containers: %w", err)
	}

	result.Cell = internalCell
	result.Stopped = true
	return result, nil
}
