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

// Package attachscreen decides, from a cell document, what an attaching
// client shows before and after the session (issue #1786): whether the
// container can be attached to yet, the status the starting screen draws,
// and how the session ended for the exit screen. `kuke attach`, `kuke run`
// and the web server share it, so they agree on when a cell is still
// starting.
package attachscreen

import (
	"strings"
	"time"

	"github.com/eminwux/kukeon/internal/termanim"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// PollInterval is how often a client waiting on the starting screen rereads
// the cell.
const PollInterval = 500 * time.Millisecond

// PullStallAfter is how long an image pull may make no progress before the
// screens call it stalled (issue #1845).
const PullStallAfter = 30 * time.Second

// Readiness is whether a client can attach to a container now.
type Readiness int

const (
	// Waiting means the cell or its container is still starting: show the
	// starting screen and look again.
	Waiting Readiness = iota
	// Attachable means the container's terminal is up.
	Attachable
	// Refused means the cell is missing, stopped or failed: the client's
	// usual checks report why.
	Refused
)

// String names r, for logs and tests.
func (r Readiness) String() string {
	switch r {
	case Waiting:
		return "Waiting"
	case Attachable:
		return "Attachable"
	case Refused:
		return "Refused"
	default:
		return "Unknown"
	}
}

// Container returns the container a client attaches to in cell: explicit
// when set, else the cell's tty default, else its only non-root attachable
// container. Empty when the cell names none or several; the client's own
// picker then reports the ambiguity.
func Container(cell v1beta1.CellDoc, explicit string) string {
	if explicit = strings.TrimSpace(explicit); explicit != "" {
		return explicit
	}
	if cell.Spec.Tty != nil {
		if d := strings.TrimSpace(cell.Spec.Tty.Default); d != "" {
			return d
		}
	}
	found := ""
	for _, c := range cell.Spec.Containers {
		if c.Root || !c.Attachable {
			continue
		}
		if found != "" {
			return ""
		}
		found = c.ID
	}
	return found
}

// containerStatus returns the status of container in cell, if any.
func containerStatus(cell v1beta1.CellDoc, container string) (v1beta1.ContainerStatus, bool) {
	for _, c := range cell.Status.Containers {
		if c.Name == container || c.ID == container {
			return c, true
		}
	}
	return v1beta1.ContainerStatus{}, false
}

// containerSpec returns the spec of container in cell, if any.
func containerSpec(cell v1beta1.CellDoc, container string) (v1beta1.ContainerSpec, bool) {
	for _, c := range cell.Spec.Containers {
		if c.ID == container {
			return c, true
		}
	}
	return v1beta1.ContainerSpec{}, false
}

// Assess says whether container (from Container; empty when unknown) of the
// cell in get can be attached to. A Pending cell, and a declared container
// that has no running task yet, are Waiting; a container the cell does not
// declare is Refused. With skipBoot, a container whose
// supervisor is still setting up (phases Config, Repos and Stages) is
// Waiting too, so the client attaches straight to the workload's terminal.
func Assess(get kukeonv1.GetCellResult, container string, skipBoot bool) Readiness {
	if !get.MetadataExists {
		return Refused
	}
	switch get.Cell.Status.State {
	case v1beta1.CellStatePending:
		return Waiting
	case v1beta1.CellStateReady, v1beta1.CellStateDegraded:
	case v1beta1.CellStateStopped, v1beta1.CellStateFailed, v1beta1.CellStateUnknown,
		v1beta1.CellStateExited, v1beta1.CellStateError:
		return Refused
	default:
		return Refused
	}
	if !get.RootContainerTaskRunning {
		return Refused
	}
	if container == "" {
		return Attachable
	}
	cs, ok := containerStatus(get.Cell, container)
	if !ok {
		// No status yet is still starting only for a container the cell
		// declares; an unknown name is the client's picker's error to report,
		// not something to wait on.
		if _, declared := containerSpec(get.Cell, container); !declared {
			return Refused
		}
		return Waiting
	}
	switch cs.State {
	case v1beta1.ContainerStatePending, v1beta1.ContainerStateNotCreated:
		return Waiting
	case v1beta1.ContainerStateReady:
	case v1beta1.ContainerStateStopped, v1beta1.ContainerStatePaused, v1beta1.ContainerStatePausing,
		v1beta1.ContainerStateFailed, v1beta1.ContainerStateUnknown, v1beta1.ContainerStateExited,
		v1beta1.ContainerStateError:
		return Refused
	default:
		return Refused
	}
	if skipBoot && settingUp(cs.Supervisor) {
		return Waiting
	}
	return Attachable
}

// settingUp reports whether a supervisor is still before its workload.
func settingUp(s *v1beta1.SupervisorStatus) bool {
	if s == nil || s.Exit != nil {
		return false
	}
	switch s.Phase {
	case v1beta1.SupervisorPhaseConfig, v1beta1.SupervisorPhaseRepos, v1beta1.SupervisorPhaseStages:
		return true
	case v1beta1.SupervisorPhaseRunning, v1beta1.SupervisorPhaseExited:
		return false
	default:
		return false
	}
}

// imagePull returns the image pull a client waiting for container of cell
// waits for: the container's, else that of the cell's first container that
// has one. Nil when the cell pulls nothing.
func imagePull(cell v1beta1.CellDoc, container string) *v1beta1.ImagePullStatus {
	if cs, ok := containerStatus(cell, container); ok && cs.ImagePull != nil {
		return cs.ImagePull
	}
	for _, cs := range cell.Status.Containers {
		if cs.ImagePull != nil {
			return cs.ImagePull
		}
	}
	return nil
}

// pullProgress is what the starting screen shows of pull at now.
func pullProgress(pull *v1beta1.ImagePullStatus, now time.Time) *termanim.PullProgress {
	p := &termanim.PullProgress{
		BytesDone:      pull.BytesDone,
		BytesTotal:     pull.BytesTotal,
		BytesPerSecond: pull.BytesPerSecond,
	}
	if pull.State == v1beta1.ImagePullPulling && !pull.LastProgress.IsZero() {
		if idle := now.Sub(pull.LastProgress); idle >= PullStallAfter {
			p.Stalled, p.StalledFor = true, idle
		}
	}
	return p
}

// Status is what the client's screens show for container of cell: its
// identity, and the phase it is waiting in: Pulling or Unpacking while the
// cell waits for an image, Pending while it starts otherwise, Created while
// the container has no running task, then the supervisor's phase and step.
func Status(cell v1beta1.CellDoc, container string, now time.Time) termanim.Status {
	st := termanim.Status{
		Cell:      cell.Metadata.Name,
		Realm:     cell.Spec.RealmID,
		Space:     cell.Spec.SpaceID,
		Stack:     cell.Spec.StackID,
		Container: container,
	}
	if spec, ok := containerSpec(cell, container); ok {
		st.Image = spec.Image
	}
	if pull := imagePull(cell, container); pull != nil {
		st.Phase, st.Step = string(pull.State), pull.Ref
		st.Pull = pullProgress(pull, now)
		return st
	}
	if cell.Status.State == v1beta1.CellStatePending {
		st.Phase = "Pending"
		return st
	}
	cs, ok := containerStatus(cell, container)
	if !ok {
		st.Phase = "Created"
		return st
	}
	if !cs.StartTime.IsZero() && cs.State == v1beta1.ContainerStateReady {
		st.Uptime = now.Sub(cs.StartTime)
	}
	switch {
	case cs.State == v1beta1.ContainerStatePending, cs.State == v1beta1.ContainerStateNotCreated:
		st.Phase = "Created"
	case cs.Supervisor != nil:
		st.Phase = string(cs.Supervisor.Phase)
		st.Step = cs.Supervisor.Current
		if cs.Supervisor.Phase == v1beta1.SupervisorPhaseStages && st.Step != "" {
			st.Step = "stage " + st.Step
		}
	}
	return st
}

// SessionEnd is how an attach session ended, as the client saw it.
type SessionEnd int

const (
	// EndDetached is a detach: the operator's, or the peer's.
	EndDetached SessionEnd = iota
	// EndPeerClosed is the terminal closing: its workload ended.
	EndPeerClosed
	// EndError is a session cut by an error.
	EndError
)

// ExitStatus is the status the exit screen shows after a session that
// ended as end, for container of the cell in get (read after the session;
// a zero get when it could not be read). hint is the command that attaches
// again, shown after a detach.
func ExitStatus(get kukeonv1.GetCellResult, container string, end SessionEnd, hint string) termanim.Status {
	st := Status(get.Cell, container, time.Now())
	st.Uptime = 0
	switch end {
	case EndDetached:
		st.Outcome = termanim.OutcomeDetached
		st.Hint = hint
	case EndError:
		st.Outcome = termanim.OutcomeConnectionLost
	case EndPeerClosed:
		st.Outcome = termanim.OutcomeExited
		cs, ok := containerStatus(get.Cell, container)
		switch {
		case get.Cell.Status.State == v1beta1.CellStateStopped,
			ok && cs.State == v1beta1.ContainerStateStopped:
			st.Outcome = termanim.OutcomeStopped
		case ok && (cs.State == v1beta1.ContainerStateExited || cs.State == v1beta1.ContainerStateError):
			code := cs.ExitCode
			st.ExitCode = &code
		}
	}
	return st
}

// Ended reports whether container of the cell in get has stopped running, so
// the exit screen can name its exit code.
func Ended(get kukeonv1.GetCellResult, container string) bool {
	if !get.MetadataExists {
		return true
	}
	switch get.Cell.Status.State {
	case v1beta1.CellStateStopped, v1beta1.CellStateExited, v1beta1.CellStateError, v1beta1.CellStateFailed:
		return true
	case v1beta1.CellStatePending, v1beta1.CellStateReady, v1beta1.CellStateDegraded, v1beta1.CellStateUnknown:
	}
	cs, ok := containerStatus(get.Cell, container)
	if !ok {
		return false
	}
	switch cs.State {
	case v1beta1.ContainerStateExited, v1beta1.ContainerStateError, v1beta1.ContainerStateStopped,
		v1beta1.ContainerStateFailed:
		return true
	case v1beta1.ContainerStatePending, v1beta1.ContainerStateReady, v1beta1.ContainerStatePaused,
		v1beta1.ContainerStatePausing, v1beta1.ContainerStateUnknown, v1beta1.ContainerStateNotCreated:
		return false
	default:
		return false
	}
}
