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
	"context"
	"sync"

	"github.com/eminwux/kukeon/internal/kukettynotify"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
)

// terminalNotifier calls Kukeon.Notify on one kuketty control socket;
// kukettynotify.Notify in production, a fake in tests.
type terminalNotifier func(ctx context.Context, socketPath string, args kukettynotify.NotifyArgs) error

// StopCellNotifying is StopCell with the notice attached clients see before
// the stop: kukettynotify.EventStopping (what StopCell shows) or
// kukettynotify.EventRestarting (restart's stop). Issue #1787.
func (r *Exec) StopCellNotifying(cell intmodel.Cell, notice kukettynotify.Event) (intmodel.Cell, error) {
	defer r.lockCell(cell)()
	return r.operatorTeardownLocked(cell, teardownGraceful, notice)
}

// NotifyCellTerminals shows a system notice to the clients attached to the
// cell's terminals (issue #1787). It calls Kukeon.Notify on every attachable
// container whose task is running and whose supervisor status lists
// attachers, all at once, and returns within kukettynotify.Timeout. A
// container without attachers is skipped, so a cell nobody watches costs
// nothing. Failures, timeouts and a kuketty that predates the notices are
// logged at debug level only: a notice never fails the operation it
// announces. cell must carry fresh container statuses (GetCell).
func (r *Exec) NotifyCellTerminals(cell intmodel.Cell, args kukettynotify.NotifyArgs) {
	sockets := attachedTerminalSockets(r.opts.RunPath, cell)
	if len(sockets) == 0 {
		return
	}
	notify := r.notifyTerminal
	if notify == nil {
		notify = kukettynotify.Notify
	}
	args.Reason = kukettynotify.SanitizeReason(args.Reason)
	ctx, cancel := context.WithTimeout(r.notifyContext(), kukettynotify.Timeout)
	defer cancel()
	var wg sync.WaitGroup
	for _, s := range sockets {
		wg.Go(func() {
			if err := notify(ctx, s.path, args); err != nil {
				r.logger.DebugContext(ctx, "system notice not shown",
					"cell", cell.Metadata.Name, "container", s.container,
					"event", string(args.Event), "error", err)
			}
		})
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	// Every call honours ctx, so this only guards a notifier that does not.
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (r *Exec) notifyContext() context.Context {
	if r.ctx == nil {
		return context.Background()
	}
	return context.WithoutCancel(r.ctx)
}

// terminalSocket is one container terminal to notify.
type terminalSocket struct{ container, path string }

// attachedTerminalSockets lists the control sockets of cell's attachable
// containers that are running and have clients attached.
func attachedTerminalSockets(runPath string, cell intmodel.Cell) []terminalSocket {
	var out []terminalSocket
	for _, spec := range cell.Spec.Containers {
		if !spec.Attachable {
			continue
		}
		st, ok := findContainerStatus(cell.Status.Containers, spec.ID)
		if !ok || st.State != intmodel.ContainerStateReady || !hasAttachers(st) {
			continue
		}
		out = append(out, terminalSocket{
			container: spec.ID,
			path: fs.ContainerSocketSymlinkPath(
				runPath, spec.RealmName, spec.SpaceName, spec.StackName, spec.CellName, spec.ID,
			),
		})
	}
	return out
}

func findContainerStatus(statuses []intmodel.ContainerStatus, id string) (intmodel.ContainerStatus, bool) {
	for _, s := range statuses {
		if s.ID == id || s.Name == id {
			return s, true
		}
	}
	return intmodel.ContainerStatus{}, false
}

// hasAttachers reports whether the container's supervisor status lists a
// client attached to any of its terminals.
func hasAttachers(st intmodel.ContainerStatus) bool {
	if st.Supervisor == nil {
		return false
	}
	for _, t := range st.Supervisor.Terminals {
		if len(t.Attachers) > 0 {
			return true
		}
	}
	return false
}
