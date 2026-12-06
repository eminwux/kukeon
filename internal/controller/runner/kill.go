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

package runner

import (
	"github.com/eminwux/kukeon/internal/kukettynotify"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
)

// KillCell SIGKILLs every task in the cell (workload containers first, then
// the root container), waits (bounded) for each to exit and deletes it,
// including tasks that had already exited. It differs from StopCell only in
// the first signal, so both verbs leave the same container end state (#1557).
// See classifyOperatorStop for the label the cell is left with.
//
// Clients attached to the cell's terminals see the "killing" notice first
// (issue #1787).
func (r *Exec) KillCell(cell intmodel.Cell) (intmodel.Cell, error) {
	defer r.lockCell(cell)()
	return r.operatorTeardownLocked(cell, teardownKill, kukettynotify.EventKilling)
}

// killCellLocked is the body of KillCell, without the notice. The caller must
// hold the per-cell lifecycle lock (a nesting op such as StartCell's failure
// cleanup or ReconcileCell's auto-delete that already holds it). It must not
// be called without the lock held.
func (r *Exec) killCellLocked(cell intmodel.Cell) (intmodel.Cell, error) {
	return r.operatorTeardownLocked(cell, teardownKill, "")
}
