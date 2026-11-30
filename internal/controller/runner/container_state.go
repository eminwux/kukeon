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
	"errors"
	"fmt"
	"strings"
	"syscall"
	"time"

	"github.com/eminwux/kukeon/internal/consts"
	"github.com/eminwux/kukeon/internal/ctr"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/naming"
	"golang.org/x/sys/unix"
)

// exitSignalCodeBase is the offset runc/containerd (following the shell
// convention) adds to a signal number when a task is terminated by a signal:
// an exit code of 128+signum means the process was killed by signum. SIGKILL
// (9) therefore surfaces as 137.
const exitSignalCodeBase = 128

// maxSignalNumber bounds the signal range exitSignalName will translate. Linux
// real-time signals run up to SIGRTMAX (typically 64); anything past 128+64 is
// an ordinary exit code that merely happens to be large, not a signal.
const maxSignalNumber = 64

// exitSignalName maps a containerd task exit code to the name of the signal
// that terminated the task, or "" for an ordinary (non-signal) exit. runc and
// containerd encode a signal-terminated task as 128+signum (the shell
// convention), so an exit code in (128, 128+64] carries the signal number in
// its low bits — e.g. 137 -> SIGKILL, 143 -> SIGTERM. The name is rendered via
// unix.SignalName, which itself returns "" for an unrecognized signal number,
// so an out-of-table value collapses to the no-signal result.
func exitSignalName(exitCode int) string {
	signum := exitCode - exitSignalCodeBase
	if signum <= 0 || signum > maxSignalNumber {
		return ""
	}
	return unix.SignalName(syscall.Signal(signum))
}

// ContainerObservation bundles the slice of containerd task state the runner
// needs to surface in ContainerStatus and drive lifecycle decisions: the
// internal-state mapping plus the exit code and exit time reported by the task.
// ExitCode and ExitTime are only meaningful on the TaskStatus-success branch —
// on every other branch (NotCreated, ErrTaskNotFound, transient error, fallback
// Unknown) they stay zero. containerd's task status carries no start time, so
// StartTime is stamped by observe-and-preserve in populateCellContainerStatuses
// rather than read here (issue #1137).
type ContainerObservation struct {
	State    intmodel.ContainerState
	ExitCode int
	// ExitTime is the wall-clock time containerd recorded the task's death,
	// surfaced as ContainerStatus.FinishTime. Zero until the task is Stopped.
	ExitTime time.Time
}

// containerdTarget is where a cell's container lives in containerd.
type containerdTarget struct {
	namespace    string
	containerdID string
}

// resolveContainerdTarget maps a container of cell onto its containerd
// namespace (the realm's, with the <realm>.kukeon.io fallback) and
// containerd ID (the persisted one, else rebuilt from the cell coordinates).
// Shared by GetContainerObservation and ExecContainer so the two cannot
// disagree on which containerd object a cell container is. found is false,
// with a nil error, when the cell spec has no container named containerID.
func (r *Exec) resolveContainerdTarget(cell intmodel.Cell, containerID string) (containerdTarget, bool, error) {
	containerID = strings.TrimSpace(containerID)
	if containerID == "" {
		return containerdTarget{}, false, errors.New("container ID is required")
	}

	cellName := strings.TrimSpace(cell.Metadata.Name)
	if cellName == "" {
		return containerdTarget{}, false, errdefs.ErrCellNotFound
	}

	realmName := strings.TrimSpace(cell.Spec.RealmName)
	if realmName == "" {
		return containerdTarget{}, false, errdefs.ErrRealmNameRequired
	}

	spaceName := strings.TrimSpace(cell.Spec.SpaceName)
	if spaceName == "" {
		return containerdTarget{}, false, errdefs.ErrSpaceNameRequired
	}

	stackName := strings.TrimSpace(cell.Spec.StackName)
	if stackName == "" {
		return containerdTarget{}, false, errdefs.ErrStackNameRequired
	}

	if err := r.ensureClientConnected(); err != nil {
		r.logger.InfoContext(r.ctx, "failed to connect to containerd",
			"container", containerID,
			"error", err)
		return containerdTarget{}, false, fmt.Errorf("%w: %w", errdefs.ErrConnectContainerd, err)
	}

	// Get realm to access namespace
	lookupRealm := intmodel.Realm{
		Metadata: intmodel.RealmMetadata{
			Name: realmName,
		},
	}
	internalRealm, err := r.GetRealm(lookupRealm)
	if err != nil {
		r.logger.InfoContext(r.ctx, "failed to get realm for container state",
			"container", containerID,
			"realm", realmName,
			"error", err)
		return containerdTarget{}, false, fmt.Errorf("failed to get realm: %w", err)
	}

	namespace := internalRealm.Spec.Namespace
	if namespace == "" {
		// Fallback to <realm>.kukeon.io if namespace is not set
		namespace = consts.RealmNamespace(realmName)
		r.logger.DebugContext(r.ctx, "realm has no namespace, deriving from realm name",
			"realm", realmName,
			"namespace", namespace)
	}

	// Find container in cell spec to get ContainerdID
	var foundContainerSpec *intmodel.ContainerSpec
	for i := range cell.Spec.Containers {
		if cell.Spec.Containers[i].ID == containerID {
			foundContainerSpec = &cell.Spec.Containers[i]
			break
		}
	}

	if foundContainerSpec == nil {
		r.logger.InfoContext(r.ctx, "container not found in cell spec",
			"container", containerID,
			"cell", cellName,
			"containersInCell", len(cell.Spec.Containers))
		return containerdTarget{}, false, nil
	}

	// Get cell ID (use Spec.ID if available, otherwise fall back to Metadata.Name)
	cellID := strings.TrimSpace(cell.Spec.ID)
	if cellID == "" {
		cellID = strings.TrimSpace(cell.Metadata.Name)
	}
	if cellID == "" {
		return containerdTarget{}, false, errdefs.ErrCellIDRequired
	}

	// Get containerd ID
	containerdID, err := containerdIDOf(cell, cellID, *foundContainerSpec)
	if err != nil {
		return containerdTarget{}, false, err
	}
	return containerdTarget{namespace: namespace, containerdID: containerdID}, true, nil
}

// containerdIDOf returns the containerd ID of a container of cell: the
// persisted one, else the one provisioning will give it. Provisioning names
// the root container after the cell's ID but any other container after its
// CellName, which is the cell's metadata name: the two differ when a cell
// sets spec.id.
func containerdIDOf(cell intmodel.Cell, cellID string, spec intmodel.ContainerSpec) (string, error) {
	if spec.ContainerdID != "" {
		return spec.ContainerdID, nil
	}
	var id string
	var err error
	if spec.Root {
		id, err = naming.BuildRootContainerdID(cell.Spec.SpaceName, cell.Spec.StackName, cellID)
	} else {
		cellName := spec.CellName
		if cellName == "" {
			cellName = cellID
		}
		id, err = naming.BuildContainerdID(cell.Spec.SpaceName, cell.Spec.StackName, cellName, spec.ID)
	}
	if err != nil {
		return "", fmt.Errorf("failed to build containerd ID: %w", err)
	}
	return id, nil
}

// GetContainerState queries containerd for the actual task status of a container
// and converts it to the internal ContainerState. Thin wrapper around
// GetContainerObservation for callers that only need the state column.
func (r *Exec) GetContainerState(cell intmodel.Cell, containerID string) (intmodel.ContainerState, error) {
	obs, err := r.GetContainerObservation(cell, containerID)
	return obs.State, err
}

// GetContainerObservation is GetContainerState plus the task's exit code.
// Behaves identically on the existence/namespace/task-not-found edges so
// callers can swap from GetContainerState without observability gaps; the
// ExitCode field is only populated on the TaskStatus-success branch (every
// other return path leaves it zero).
func (r *Exec) GetContainerObservation(cell intmodel.Cell, containerID string) (ContainerObservation, error) {
	obs, _, err := r.observeContainer(cell, containerID)
	return obs, err
}

// observeContainer is GetContainerObservation plus the containerd target it
// observed, for callers that query containerd further about the container.
// The target is zero when it could not be resolved.
func (r *Exec) observeContainer(
	cell intmodel.Cell, containerID string,
) (ContainerObservation, containerdTarget, error) {
	containerID = strings.TrimSpace(containerID)
	target, found, err := r.resolveContainerdTarget(cell, containerID)
	if err != nil || !found {
		return ContainerObservation{State: intmodel.ContainerStateUnknown}, containerdTarget{}, err
	}
	return r.observeTarget(containerID, target), target, nil
}

// observeTarget queries containerd for the state of the container at target.
func (r *Exec) observeTarget(containerID string, target containerdTarget) ContainerObservation {
	namespace, containerdID := target.namespace, target.containerdID

	r.logger.DebugContext(r.ctx, "querying container state",
		"container", containerID,
		"containerdID", containerdID,
		"namespace", namespace)

	// Check if container exists in containerd
	containerExists, err := r.ctrClient.ExistsContainer(namespace, containerdID)
	if err != nil {
		r.logger.InfoContext(r.ctx, "failed to check container existence",
			"container", containerID,
			"containerdID", containerdID,
			"error", err)
		return ContainerObservation{State: intmodel.ContainerStateUnknown}
	}

	if !containerExists {
		// No containerd record at all — distinct from Stopped (a record that
		// exists but whose task is gone, handled below). Reporting must not
		// collapse the two: an absent record means the container was never
		// realized or was reaped/lost, which an operator needs to tell apart
		// from a normal clean stop (#670). The reconciler treats NotCreated
		// exactly like Stopped for its lifecycle decisions — see refresh.go.
		r.logger.InfoContext(r.ctx, "container does not exist in containerd",
			"container", containerID,
			"containerdID", containerdID,
			"namespace", namespace)
		return ContainerObservation{State: intmodel.ContainerStateNotCreated}
	}

	// Get container state using TaskStatus from ctr package
	taskStatus, taskStatusErr := r.ctrClient.TaskStatus(namespace, containerdID)
	if taskStatusErr == nil {
		// TaskStatus succeeded - convert and return. ExitStatus is the
		// uint32 exit code containerd records for the task; it is only
		// meaningful on Stopped tasks (Running/Created/Paused leave the
		// field unobserved) but the value is safe to surface unconditionally
		// — non-terminal callers read the State column and ignore ExitCode.
		state := ctr.ConvertContainerdStatusToContainerState(taskStatus)
		exitCode := int(taskStatus.ExitStatus)
		r.logger.InfoContext(r.ctx, "container state determined via TaskStatus",
			"container", containerID,
			"containerdID", containerdID,
			"namespace", namespace,
			"taskStatus", taskStatus.Status,
			"internalState", state,
			"exitCode", exitCode,
			"exitTime", taskStatus.ExitTime)
		// ExitTime is only stamped by containerd once the task is Stopped; on a
		// Running/Created/Paused task it is the zero time, which surfaces as a
		// zero FinishTime (the container has not finished). Issue #1137.
		return ContainerObservation{State: state, ExitCode: exitCode, ExitTime: taskStatus.ExitTime}
	}

	// TaskStatus failed against an existing container: the container record
	// survived but its task is gone. The headline case is a host reboot
	// (cgroups + tasks wiped, container records survive in containerd's
	// boltdb): without this branch the cell-level derivation can never see
	// past Unknown and the reconciler leaves every previously-Ready cell
	// stuck (#543). A wrapped ErrTaskNotFound is the "no task" signal
	// loadTask emits via container.Task() — anything else is treated as a
	// transient containerd RPC blip and stays Unknown to avoid reaping a
	// cell on a misread.
	if errors.Is(taskStatusErr, errdefs.ErrTaskNotFound) {
		r.logger.InfoContext(r.ctx, "container exists but task is gone; reporting Stopped",
			"container", containerID,
			"containerdID", containerdID,
			"namespace", namespace,
			"error", taskStatusErr)
		return ContainerObservation{State: intmodel.ContainerStateStopped}
	}

	// TaskStatus failed - return Unknown since we can't determine the state
	r.logger.InfoContext(r.ctx, "failed to get container state via TaskStatus",
		"container", containerID,
		"containerdID", containerdID,
		"namespace", namespace,
		"error", taskStatusErr)
	return ContainerObservation{State: intmodel.ContainerStateUnknown}
}
