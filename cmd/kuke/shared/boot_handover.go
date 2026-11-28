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
	"context"
	"errors"
	"io"
	"syscall"
	"time"

	"github.com/eminwux/kukeon/internal/consts"
	"github.com/eminwux/kukeon/internal/errdefs"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/sbsh/pkg/attach"
)

// While a container's setup runs, kuketty serves a boot terminal on the
// container's control socket; when setup succeeds it closes it and serves
// the workload's terminal on the same socket (issue #1786). A client that
// reached the boot terminal sees the session end as a peer close, and
// attaches again to continue in the workload's terminal.

// BootHandoverBudget bounds how long a client keeps trying to reach the
// workload's terminal after the boot terminal closed: kuketty re-binds the
// socket and starts the workload in between.
//
//nolint:gochecknoglobals // test seam for the production budget
var BootHandoverBudget = 10 * time.Second

// bootHandoverBackoff is the pause between attempts during the handover.
//
//nolint:gochecknoglobals // test seam
var bootHandoverBackoff = 200 * time.Millisecond

// bootResetSequence leaves the alternate screen and shows the cursor. The
// boot screen leaves both itself when it stops, but its last bytes can be
// lost when its terminal closes.
const bootResetSequence = "\x1b[?1049l\x1b[?25h"

// BootCheck reports whether a session that started at start and ended with
// the peer closing was attached to kuketty's boot terminal, so that the
// workload's terminal is still to come.
type BootCheck func(ctx context.Context, start time.Time) bool

// AttachAcrossBoot runs session, an attach to a container's terminal. When
// the session ends with the peer closing and wasBoot says it was the boot
// terminal, it attaches again to reach the workload's terminal, retrying
// for BootHandoverBudget while kuketty re-binds the socket. When the
// container stopped instead (its setup failed), the boot session's end is
// returned. term receives a terminal reset between the sessions. A session
// that never reached a boot terminal costs nothing extra: wasBoot runs only
// after a peer close.
func AttachAcrossBoot(
	ctx context.Context, wasBoot BootCheck, session func(context.Context) error, term io.Writer,
) error {
	start := time.Now()
	err := session(ctx)
	for errors.Is(err, attach.ErrPeerClosed) && ctx.Err() == nil && wasBoot(ctx, start) {
		_, _ = io.WriteString(term, bootResetSequence)
		var next error
		start, next = attachAfterBoot(ctx, session)
		if errors.Is(next, errdefs.ErrAttachTaskNotRunning) {
			// Setup failed and the container exited: the boot session
			// ended the attach.
			return err
		}
		err = next
	}
	return err
}

// attachAfterBoot attaches once the boot terminal closed, retrying the
// handover gap, and returns when its last attempt started and how it ended.
func attachAfterBoot(ctx context.Context, session func(context.Context) error) (time.Time, error) {
	deadline := time.Now().Add(BootHandoverBudget)
	for {
		start := time.Now()
		err := session(ctx)
		if !isHandoverGap(err) || !time.Now().Before(deadline) || ctx.Err() != nil {
			return start, err
		}
		select {
		case <-ctx.Done():
			return start, ctx.Err()
		case <-time.After(bootHandoverBackoff):
		}
	}
}

// isHandoverGap reports whether err is what an attach meets while kuketty
// re-binds the control socket: the socket missing, or bound but not yet
// answering sbsh's ping.
func isHandoverGap(err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, errdefs.ErrAttachStaleSocket),
		errors.Is(err, errdefs.ErrAttachPingTimeout),
		errors.Is(err, context.DeadlineExceeded),
		errors.Is(err, syscall.ENOENT),
		errors.Is(err, syscall.ECONNREFUSED):
		return true
	default:
		return false
	}
}

// SessionWasBoot is the BootCheck for this dialer's container, read from the
// supervisor status kukeond reports: the container's supervisor served a boot
// terminal, has not exited, and either is still setting up (its boot terminal
// ended early) or started the workload's terminal after start. Any failure
// reads as false: the session's end stands, as it always did.
func (d *TerminalDialer) SessionWasBoot(ctx context.Context, start time.Time) bool {
	res, err := d.client.GetCell(ctx, v1beta1.CellDoc{
		APIVersion: v1beta1.APIVersionV1Beta1,
		Kind:       v1beta1.KindCell,
		Metadata:   v1beta1.CellMetadata{Name: d.doc.Spec.CellID, Labels: make(map[string]string)},
		Spec: v1beta1.CellSpec{
			RealmID: d.doc.Spec.RealmID,
			SpaceID: d.doc.Spec.SpaceID,
			StackID: d.doc.Spec.StackID,
		},
	})
	if err != nil {
		return false
	}
	name := d.doc.Metadata.Name
	if name == "" {
		name = d.doc.Spec.ID
	}
	for _, c := range res.Cell.Status.Containers {
		if c.Name == name || c.ID == name {
			return supervisorWasBoot(c.Supervisor, start)
		}
	}
	return false
}

// supervisorWasBoot is SessionWasBoot's decision on a container's supervisor
// status.
func supervisorWasBoot(s *v1beta1.SupervisorStatus, start time.Time) bool {
	if s == nil || s.Exit != nil {
		return false
	}
	served := false
	for _, t := range s.Terminals {
		if t.ID == consts.KukeonContainerBootTerminal {
			served = true
		}
	}
	if !served {
		return false
	}
	switch s.Phase {
	case v1beta1.SupervisorPhaseConfig, v1beta1.SupervisorPhaseRepos, v1beta1.SupervisorPhaseStages:
		return true
	case v1beta1.SupervisorPhaseRunning:
		return start.Before(s.PhaseSince)
	case v1beta1.SupervisorPhaseExited:
		return false
	default:
		return false
	}
}
