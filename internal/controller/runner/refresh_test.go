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

//nolint:testpackage // tests unexported reconcile predicates and ReconcileCell against in-package fakes
package runner

import (
	"errors"
	"fmt"
	"testing"

	cgroup2 "github.com/containerd/cgroups/v3/cgroup2"
	containerd "github.com/containerd/containerd/v2/client"
	"github.com/eminwux/kukeon/internal/ctr"
	"github.com/eminwux/kukeon/internal/ctr/ctrtest"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
)

// TestCellStateAutoDeleteTriggers locks down the predicate the reconciler
// uses to decide when Spec.AutoDelete=true should kick off cleanup. Exited
// (a clean self-exit) is the only trigger post-#1267 — Stopped is now an
// operator-initiated state that `--rm` leaves alone, Error/Failed are sticky
// and preserve diagnostic surface, Unknown is excluded so a transient
// containerd hiccup doesn't nuke the cell, and the running states stay
// untouched.
func TestCellStateAutoDeleteTriggers(t *testing.T) {
	cases := []struct {
		state intmodel.CellState
		want  bool
	}{
		{intmodel.CellStateExited, true},
		{intmodel.CellStateStopped, false},
		{intmodel.CellStateError, false},
		{intmodel.CellStateFailed, false},
		{intmodel.CellStateReady, false},
		{intmodel.CellStatePending, false},
		{intmodel.CellStateUnknown, false},
		// #1233 follow-up: Degraded must NOT auto-delete — a cell with a
		// workload still restarting must not be reaped out from under the
		// restart pass.
		{intmodel.CellStateDegraded, false},
	}
	for _, tc := range cases {
		if got := cellStateAutoDeleteTriggers(tc.state); got != tc.want {
			t.Errorf("cellStateAutoDeleteTriggers(%v) = %v, want %v",
				tc.state, got, tc.want)
		}
	}
}

// TestLatchReadyObserved pins the one-way latch behavior the reconciler
// uses to gate Spec.AutoDelete cleanup. The latch must:
//   - flip to true the first time newState==Ready is observed,
//   - flip to true when the persisted state is already Ready (covers
//     the first reconciler tick after a synchronous Start that wrote
//     Ready before any reconciler observation, including the first
//     tick after a daemon restart),
//   - never flip back to false once true (a cell that flapped through
//     Ready and is now Stopped is still a candidate for AutoDelete),
//   - stay false in the bug window from #269 — newState==Stopped on a
//     cell whose persisted state is Pending/Unknown, i.e. the "container
//     does not exist in containerd yet" branch during CreateCell.
func TestLatchReadyObserved(t *testing.T) {
	cases := []struct {
		name          string
		prior         bool
		originalState intmodel.CellState
		newState      intmodel.CellState
		want          bool
	}{
		{
			name:          "never_ready_mid_create_stays_false",
			prior:         false,
			originalState: intmodel.CellStatePending,
			newState:      intmodel.CellStateStopped,
			want:          false,
		},
		{
			name:          "never_ready_unknown_persisted_stays_false",
			prior:         false,
			originalState: intmodel.CellStateUnknown,
			newState:      intmodel.CellStateStopped,
			want:          false,
		},
		{
			name:          "first_ready_observation_flips_true",
			prior:         false,
			originalState: intmodel.CellStatePending,
			newState:      intmodel.CellStateReady,
			want:          true,
		},
		{
			name:          "persisted_ready_flips_true_even_when_now_stopped",
			prior:         false,
			originalState: intmodel.CellStateReady,
			newState:      intmodel.CellStateStopped,
			want:          true,
		},
		{
			name:          "prior_true_stays_true_through_stopped",
			prior:         true,
			originalState: intmodel.CellStateStopped,
			newState:      intmodel.CellStateStopped,
			want:          true,
		},
		{
			name:          "prior_true_stays_true_through_unknown",
			prior:         true,
			originalState: intmodel.CellStateUnknown,
			newState:      intmodel.CellStateUnknown,
			want:          true,
		},
		{
			// #1233 follow-up: a cell whose first observed state is Degraded
			// (a sibling crashed before it ever derived Ready) has still come
			// up — the latch must close so the restart pass is not gated off.
			name:          "first_degraded_observation_flips_true",
			prior:         false,
			originalState: intmodel.CellStatePending,
			newState:      intmodel.CellStateDegraded,
			want:          true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := latchReadyObserved(tc.prior, tc.originalState, tc.newState)
			if got != tc.want {
				t.Errorf("latchReadyObserved(prior=%v, original=%v, new=%v) = %v, want %v",
					tc.prior, tc.originalState, tc.newState, got, tc.want)
			}
		})
	}
}

// TestMarkCellReady is the eager-latch contract synchronous Ready
// writers (StartCell idempotent skip, StartCell happy path,
// StartContainer, RecreateCell) all rely on. provisionNewCell no longer
// latches (#1371) — see TestMarkCellMaterialized. State and
// ReadyObserved must close together — without that, a KillCell that
// races the first reconciler tick (e.g. `kuke run --rm` exiting
// attach inside the reconcile interval) flips persisted state Ready
// → Stopped before any reconciler observation, leaving
// readyObserved=false on disk. Subsequent ticks then see
// originalState=Stopped, latchReadyObserved returns false, and
// shouldAutoDeleteCell never fires (regression #275).
func TestMarkCellReady(t *testing.T) {
	cell := intmodel.Cell{Status: intmodel.CellStatus{
		State:         intmodel.CellStatePending,
		ReadyObserved: false,
	}}
	markCellReady(&cell)
	if cell.Status.State != intmodel.CellStateReady {
		t.Errorf("State = %v, want Ready", cell.Status.State)
	}
	if !cell.Status.ReadyObserved {
		t.Errorf("ReadyObserved = false, want true")
	}
}

// TestMarkCellReady_ClearsFailureBreadcrumb pins the #1268 contract: a Ready
// transition supersedes any prior failure breadcrumb, so an operator restart of
// an Error/Failed cell lands Ready with a clean Status.Reason/Message instead of
// a stale crash record. Every runner start/recreate path funnels through
// markCellReady, so this is the single clear point.
func TestMarkCellReady_ClearsFailureBreadcrumb(t *testing.T) {
	cell := intmodel.Cell{Status: intmodel.CellStatus{
		State:         intmodel.CellStateFailed,
		ReadyObserved: true,
		Reason:        reasonWorkloadFailed,
		Message:       "container \"work\" exited with code 1",
	}}
	markCellReady(&cell)
	if cell.Status.State != intmodel.CellStateReady {
		t.Errorf("State = %v, want Ready", cell.Status.State)
	}
	if cell.Status.Reason != "" {
		t.Errorf("Reason = %q, want empty (breadcrumb must clear on Ready)", cell.Status.Reason)
	}
	if cell.Status.Message != "" {
		t.Errorf("Message = %q, want empty (breadcrumb must clear on Ready)", cell.Status.Message)
	}
}

// TestAutoDeleteSurvivesKillCellRace is the end-to-end invariant for
// #275: after a synchronous Ready write followed by a synchronous
// KillCell that flips state to Stopped (without touching the latch),
// the persisted ReadyObserved must still be true so the next
// reconciler tick gates AutoDelete on. Models the on-disk handoff
// between the runner's synchronous writes and the reconciler's
// shouldAutoDeleteCell predicate.
func TestAutoDeleteSurvivesKillCellRace(t *testing.T) {
	cell := intmodel.Cell{Status: intmodel.CellStatus{
		State:         intmodel.CellStatePending,
		ReadyObserved: false,
	}}

	// Runner writes Ready synchronously (StartCell happy path).
	markCellReady(&cell)

	// Synchronous KillCell flips state to Stopped without touching
	// the latch — this is the persisted state the reconciler reads
	// on its first tick after the race.
	cell.Status.State = intmodel.CellStateStopped

	persisted := cell.Status

	// Reconciler tick: Stopped is non-sticky (#1267), so the reconciler
	// re-derives the now-terminal cell (workloads exited 0) to Exited — the
	// auto-delete trigger — and runs the latch over the persisted snapshot.
	newState := intmodel.CellStateExited
	latched := latchReadyObserved(persisted.ReadyObserved, persisted.State, newState)
	if !latched {
		t.Fatalf("latchReadyObserved = false; AutoDelete gate would never fire")
	}
	if !shouldAutoDeleteCell(true, newState, latched, false) {
		t.Errorf("shouldAutoDeleteCell = false; cell would be stranded after the KillCell race")
	}
}

// TestShouldAutoDeleteCell is the complete gate guarding AutoDelete
// cleanup: AutoDelete=true AND newState is the Exited trigger (a clean
// self-exit, #1267) AND the ReadyObserved latch is set. The Ready-gate row is
// the regression #269 calls out — without it, an in-flight CreateCell that
// has not yet registered its root container resolves to Exited and the
// pre-fix code reaped the cell.
func TestShouldAutoDeleteCell(t *testing.T) {
	cases := []struct {
		name          string
		autoDelete    bool
		newState      intmodel.CellState
		readyObserved bool
		// operatorStopped models the persisted reasonOperatorStopped
		// breadcrumb (#1371).
		operatorStopped bool
		want            bool
	}{
		{
			name:          "fires_when_all_three_satisfied",
			autoDelete:    true,
			newState:      intmodel.CellStateExited,
			readyObserved: true,
			want:          true,
		},
		{
			// Error (the workload-crash terminal, #1267, inheriting #407's
			// Failed contract) must NOT trigger AutoDelete. `kuke run --rm`
			// only auto-cleans on a *successful* run that exits cleanly
			// (Exited); a crash preserves the cell so the operator has a
			// diagnostic surface to inspect.
			name:          "blocked_on_error_state",
			autoDelete:    true,
			newState:      intmodel.CellStateError,
			readyObserved: true,
			want:          false,
		},
		{
			// Failed (a kukeon bring-up fault, #407) is likewise excluded.
			name:          "blocked_on_failed_state_per_issue_407",
			autoDelete:    true,
			newState:      intmodel.CellStateFailed,
			readyObserved: true,
			want:          false,
		},
		{
			// Stopped (operator stop/kill, #1267) is not a job that "ran its
			// course" — `--rm` leaves it for explicit delete.
			name:          "blocked_on_operator_stopped",
			autoDelete:    true,
			newState:      intmodel.CellStateStopped,
			readyObserved: true,
			want:          false,
		},
		{
			name:          "blocked_when_autoDelete_false",
			autoDelete:    false,
			newState:      intmodel.CellStateExited,
			readyObserved: true,
			want:          false,
		},
		{
			name:          "blocked_when_state_not_trigger",
			autoDelete:    true,
			newState:      intmodel.CellStateReady,
			readyObserved: true,
			want:          false,
		},
		{
			name:          "blocked_when_state_unknown",
			autoDelete:    true,
			newState:      intmodel.CellStateUnknown,
			readyObserved: true,
			want:          false,
		},
		{
			name:          "blocked_when_never_ready_regression_269",
			autoDelete:    true,
			newState:      intmodel.CellStateExited,
			readyObserved: false,
			want:          false,
		},
		{
			// An operator stop/kill that interrupted a running workload
			// re-derives to Exited on a later tick (Stopped is non-sticky);
			// the persisted breadcrumb must still keep `--rm` from reaping
			// it (#1371).
			name:            "blocked_when_operator_interrupted_regression_1371",
			autoDelete:      true,
			newState:        intmodel.CellStateExited,
			readyObserved:   true,
			operatorStopped: true,
			want:            false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := shouldAutoDeleteCell(tc.autoDelete, tc.newState, tc.readyObserved, tc.operatorStopped)
			if got != tc.want {
				t.Errorf("shouldAutoDeleteCell(autoDelete=%v, new=%v, ready=%v, operatorStopped=%v) = %v, want %v",
					tc.autoDelete, tc.newState, tc.readyObserved, tc.operatorStopped, got, tc.want)
			}
		})
	}
}

// TestHasNonRootContainerSpec is the kukeond-fallback gate: cells with no
// non-root container in spec (kuke-system / kukeon / kukeon / kukeond and
// other supervised cells, or cgroup-only cells) must NOT take the new
// non-root-driven derivation. The sentinel keeps that contract.
func TestHasNonRootContainerSpec(t *testing.T) {
	cases := []struct {
		name  string
		specs []intmodel.ContainerSpec
		want  bool
	}{
		{name: "empty", specs: nil, want: false},
		{
			name:  "only_root",
			specs: []intmodel.ContainerSpec{{ID: "kukeond", Root: true}},
			want:  false,
		},
		{
			name: "root_plus_workload",
			specs: []intmodel.ContainerSpec{
				{ID: "root", Root: true},
				{ID: "work", Root: false},
			},
			want: true,
		},
		{
			name:  "only_workload",
			specs: []intmodel.ContainerSpec{{ID: "work", Root: false}},
			want:  true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasNonRootContainerSpec(tc.specs); got != tc.want {
				t.Errorf("hasNonRootContainerSpec(%+v) = %v, want %v", tc.specs, got, tc.want)
			}
		})
	}
}

// TestDeriveCellStateFromNonRootContainerStatuses pins the union-of-non-root
// derivation introduced for #302 and split into Exited/Error terminals by
// #1267. Invariants:
//   - Any non-root in an active state ⇒ Ready (the cell is hosting work).
//   - Every non-root terminal and all clean (exit 0 / Exited / reaped) ⇒
//     Exited (the clean self-exit terminal — the wind-down / auto-delete
//     trigger). The derivation never yields Stopped: that label is reserved
//     for operator stop/kill, so a self-exit stays distinct from an operator
//     stop without a new persisted field.
//   - Any non-root terminal with a non-zero exit (Error / Failed / preserved
//     non-zero ExitCode) ⇒ Error (a workload crash, sticky and preserved).
//   - Any non-root reading back Unknown blocks the terminal derivation: a
//     transient containerd hiccup or namespace-race misread (#301) on a
//     workload container must not flip the cell to a terminal and reap a
//     healthy host.
//   - Root containers in cell.Status.Containers are ignored — the whole
//     point of this derivation is that the root is no longer the lifecycle
//     anchor for cells that have non-root workloads.
//   - When populate skipped or didn't reach every non-root spec (seen <
//     expected), the derivation stays Unknown rather than declaring a
//     terminal on a partial snapshot.
func TestDeriveCellStateFromNonRootContainerStatuses(t *testing.T) {
	cases := []struct {
		name     string
		specs    []intmodel.ContainerSpec
		statuses []intmodel.ContainerStatus
		want     intmodel.CellState
	}{
		{
			name: "any_active_workload_keeps_cell_ready",
			specs: []intmodel.ContainerSpec{
				{ID: "root", Root: true},
				{ID: "work-a", Root: false},
				{ID: "work-b", Root: false},
			},
			statuses: []intmodel.ContainerStatus{
				{ID: "root", State: intmodel.ContainerStateReady},
				{ID: "work-a", State: intmodel.ContainerStateStopped},
				{ID: "work-b", State: intmodel.ContainerStateReady},
			},
			want: intmodel.CellStateReady,
		},
		{
			name: "all_workloads_exited_clean_winds_cell_to_exited",
			specs: []intmodel.ContainerSpec{
				{ID: "root", Root: true},
				{ID: "work-a", Root: false},
				{ID: "work-b", Root: false},
			},
			// Every non-root workload exited cleanly (ContainerStateExited /
			// exit 0) → the cell settles Exited, the clean self-exit terminal
			// (#1267). The derivation never yields Stopped — that label is
			// reserved for operator stop/kill — so a self-exited cell stays
			// distinct from an operator-stopped one.
			statuses: []intmodel.ContainerStatus{
				{ID: "root", State: intmodel.ContainerStateReady},
				{ID: "work-a", State: intmodel.ContainerStateExited},
				{ID: "work-b", State: intmodel.ContainerStateExited},
			},
			want: intmodel.CellStateExited,
		},
		{
			name: "workload_in_error_state_settles_cell_error",
			specs: []intmodel.ContainerSpec{
				{ID: "root", Root: true},
				{ID: "work", Root: false},
			},
			// A non-root workload observed in ContainerStateError is a crash,
			// not a clean exit — the cell settles Error so callers can tell a
			// failed run from a completed one (#1206, #1267).
			statuses: []intmodel.ContainerStatus{
				{ID: "root", State: intmodel.ContainerStateReady},
				{ID: "work", State: intmodel.ContainerStateError},
			},
			want: intmodel.CellStateError,
		},
		{
			name: "workload_in_failed_state_settles_cell_error",
			specs: []intmodel.ContainerSpec{
				{ID: "root", Root: true},
				{ID: "work", Root: false},
			},
			// ContainerStateFailed (kukeon's own container bring-up fault) still
			// counts as a workload-terminal failure for the cell-level
			// derivation — the cell settles Error (#1267).
			statuses: []intmodel.ContainerStatus{
				{ID: "root", State: intmodel.ContainerStateReady},
				{ID: "work", State: intmodel.ContainerStateFailed},
			},
			want: intmodel.CellStateError,
		},
		{
			name: "workload_exited_nonzero_settles_cell_error",
			specs: []intmodel.ContainerSpec{
				{ID: "root", Root: true},
				{ID: "work", Root: false},
			},
			// The headline #1206 case, renamed in #1267: a stopped workload
			// carrying a non-zero exit code is a crash, distinct from a clean
			// Exited completion → CellStateError.
			statuses: []intmodel.ContainerStatus{
				{ID: "root", State: intmodel.ContainerStateReady},
				{ID: "work", State: intmodel.ContainerStateStopped, ExitCode: 127},
			},
			want: intmodel.CellStateError,
		},
		{
			name: "reaped_workload_preserved_nonzero_exit_settles_error",
			specs: []intmodel.ContainerSpec{
				{ID: "root", Root: true},
				{ID: "work", Root: false},
			},
			// A failed workload whose containerd task was reaped reads back
			// NotCreated, but populateCellContainerStatuses preserves the
			// non-zero ExitCode — the cell must still settle Error (#1206, #1267).
			statuses: []intmodel.ContainerStatus{
				{ID: "root", State: intmodel.ContainerStateReady},
				{ID: "work", State: intmodel.ContainerStateNotCreated, ExitCode: 1},
			},
			want: intmodel.CellStateError,
		},
		{
			name: "mixed_clean_and_failed_workloads_settle_error",
			specs: []intmodel.ContainerSpec{
				{ID: "root", Root: true},
				{ID: "work-a", Root: false},
				{ID: "work-b", Root: false},
			},
			// One clean exit, one crash → Error wins: any failure among the
			// terminal workloads marks the cell Error (#1206, #1267).
			statuses: []intmodel.ContainerStatus{
				{ID: "root", State: intmodel.ContainerStateReady},
				{ID: "work-a", State: intmodel.ContainerStateExited, ExitCode: 0},
				{ID: "work-b", State: intmodel.ContainerStateError, ExitCode: 2},
			},
			want: intmodel.CellStateError,
		},
		{
			name: "active_workload_with_a_failed_sibling_is_degraded",
			specs: []intmodel.ContainerSpec{
				{ID: "root", Root: true},
				{ID: "work-a", Root: false},
				{ID: "work-b", Root: false},
			},
			// #1233 follow-up: a still-running workload keeps the cell out of the
			// terminal Error verdict (not all workloads are down), but a crashed
			// sibling means the cell is only partially healthy — Degraded, not the
			// pre-#1233 Ready that masked the crash behind the live sibling.
			statuses: []intmodel.ContainerStatus{
				{ID: "root", State: intmodel.ContainerStateReady},
				{ID: "work-a", State: intmodel.ContainerStateReady},
				{ID: "work-b", State: intmodel.ContainerStateError, ExitCode: 1},
			},
			want: intmodel.CellStateDegraded,
		},
		{
			name: "absent_workload_counts_as_terminal_clean_exit",
			specs: []intmodel.ContainerSpec{
				{ID: "root", Root: true},
				{ID: "work", Root: false},
			},
			// The workload's containerd record vanished (#670/#671) with no
			// non-zero exit preserved — the reconciler must still wind the cell
			// down, exactly as for a clean exit. NotCreated is terminal here →
			// CellStateExited (#1267).
			statuses: []intmodel.ContainerStatus{
				{ID: "root", State: intmodel.ContainerStateReady},
				{ID: "work", State: intmodel.ContainerStateNotCreated},
			},
			want: intmodel.CellStateExited,
		},
		{
			name: "workload_reads_back_unknown_blocks_terminal_defensive_against_301",
			specs: []intmodel.ContainerSpec{
				{ID: "root", Root: true},
				{ID: "work-a", Root: false},
				{ID: "work-b", Root: false},
			},
			statuses: []intmodel.ContainerStatus{
				{ID: "root", State: intmodel.ContainerStateReady},
				{ID: "work-a", State: intmodel.ContainerStateExited},
				{ID: "work-b", State: intmodel.ContainerStateUnknown},
			},
			want: intmodel.CellStateUnknown,
		},
		{
			name: "running_root_is_ignored_when_workloads_are_all_exited",
			specs: []intmodel.ContainerSpec{
				{ID: "root", Root: true},
				{ID: "work", Root: false},
			},
			statuses: []intmodel.ContainerStatus{
				// Root is still Ready (long-lived sleep infinity) — but
				// the workload is gone. This is the headline #302 case:
				// the long-lived root must NOT keep the cell open after
				// every workload exited.
				{ID: "root", State: intmodel.ContainerStateReady},
				{ID: "work", State: intmodel.ContainerStateExited},
			},
			want: intmodel.CellStateExited,
		},
		{
			name: "pending_workload_is_active",
			specs: []intmodel.ContainerSpec{
				{ID: "work", Root: false},
			},
			statuses: []intmodel.ContainerStatus{
				{ID: "work", State: intmodel.ContainerStatePending},
			},
			want: intmodel.CellStateReady,
		},
		{
			name: "paused_workload_is_active",
			specs: []intmodel.ContainerSpec{
				{ID: "work", Root: false},
			},
			statuses: []intmodel.ContainerStatus{
				{ID: "work", State: intmodel.ContainerStatePaused},
			},
			want: intmodel.CellStateReady,
		},
		{
			name: "missing_workload_status_is_treated_as_unknown_not_stopped",
			specs: []intmodel.ContainerSpec{
				{ID: "work-a", Root: false},
				{ID: "work-b", Root: false},
			},
			// populate didn't write a status entry for work-b — defensive
			// path: don't reap on a partial snapshot.
			statuses: []intmodel.ContainerStatus{
				{ID: "work-a", State: intmodel.ContainerStateStopped},
			},
			want: intmodel.CellStateUnknown,
		},
		{
			// #1233 follow-up: one workload up, another crashed → partial
			// health, Degraded (not Ready: a crash is not clean).
			name: "active_plus_crashed_workload_is_degraded",
			specs: []intmodel.ContainerSpec{
				{ID: "work-a", Root: false},
				{ID: "work-b", Root: false},
			},
			statuses: []intmodel.ContainerStatus{
				{ID: "work-a", State: intmodel.ContainerStateReady},
				{ID: "work-b", State: intmodel.ContainerStateError, ExitCode: 1},
			},
			want: intmodel.CellStateDegraded,
		},
		{
			// always-policy workload that exited cleanly is still "supposed to
			// be running", so the cell is Degraded while a peer is up.
			name: "active_plus_always_clean_exit_is_degraded",
			specs: []intmodel.ContainerSpec{
				{ID: "work-a", Root: false},
				{ID: "work-b", Root: false, RestartPolicy: intmodel.RestartPolicyAlways},
			},
			statuses: []intmodel.ContainerStatus{
				{ID: "work-a", State: intmodel.ContainerStateReady},
				{ID: "work-b", State: intmodel.ContainerStateExited, ExitCode: 0},
			},
			want: intmodel.CellStateDegraded,
		},
		{
			// A completed oneshot (never / clean exit) is NOT degraded: a
			// sidecar+job cell stays Ready once the job finishes successfully.
			name: "active_plus_completed_oneshot_is_ready",
			specs: []intmodel.ContainerSpec{
				{ID: "work-a", Root: false},
				{ID: "work-b", Root: false, RestartPolicy: intmodel.RestartPolicyNever},
			},
			statuses: []intmodel.ContainerStatus{
				{ID: "work-a", State: intmodel.ContainerStateReady},
				{ID: "work-b", State: intmodel.ContainerStateExited, ExitCode: 0},
			},
			want: intmodel.CellStateReady,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := deriveCellStateFromNonRootContainerStatuses(tc.specs, tc.statuses)
			if got != tc.want {
				t.Errorf("deriveCellStateFromNonRootContainerStatuses(...) = %v, want %v",
					got, tc.want)
			}
			// #1267 invariant: the reconciler derivation must never produce
			// CellStateStopped. That label is set only by the operator
			// stop/kill verbs (stop.go / kill.go); the derivation maps a
			// terminal cell to Exited/Error/Ready. (This is a property of the
			// derivation in isolation — it does not make a persisted Stopped
			// durable, since Stopped is non-sticky and ReconcileCell re-derives
			// it on the next tick; durable operator-stop preservation is #1268.)
			if got == intmodel.CellStateStopped {
				t.Errorf("deriveCellStateFromNonRootContainerStatuses(...) = Stopped; " +
					"the reconciler must never derive Stopped (reserved for operator stop/kill)")
			}
		})
	}
}

// TestDeriveCellState_SelfExitDerivesExitedNeverStopped pins the #1267
// derivation invariant: a cell whose workloads all exit cleanly derives
// CellStateExited (never CellStateStopped), and a non-zero exit derives the
// third, distinct terminal CellStateError. CellStateStopped is written only by
// the operator stop/kill verbs (stop.go:293, kill.go:267), so a *derived* state
// is never Stopped.
//
// Scope note: this asserts the derivation function in isolation. It does NOT
// assert that an operator stop is durably distinguishable from a clean
// self-exit in steady state — it is not, because CellStateStopped is non-sticky
// (cellStateIsSticky) and ReconcileCell re-derives an operator-stopped cell to
// Exited on the next tick. Durable operator-stop preservation (#1267
// conflation #2) is deferred to #1268, which keys restart guards on a persisted
// terminal state and is where the stickiness/new-field trade-off is resolved.
func TestDeriveCellState_SelfExitDerivesExitedNeverStopped(t *testing.T) {
	specs := []intmodel.ContainerSpec{
		{ID: "root", Root: true},
		{ID: "work", Root: false},
	}

	cleanExit := []intmodel.ContainerStatus{
		{ID: "root", State: intmodel.ContainerStateReady},
		{ID: "work", State: intmodel.ContainerStateExited, ExitCode: 0},
	}
	if got := deriveCellStateFromNonRootContainerStatuses(specs, cleanExit); got != intmodel.CellStateExited {
		t.Errorf("clean self-exit derived %v, want Exited (and never Stopped)", got)
	}

	crash := []intmodel.ContainerStatus{
		{ID: "root", State: intmodel.ContainerStateReady},
		{ID: "work", State: intmodel.ContainerStateError, ExitCode: 1},
	}
	if got := deriveCellStateFromNonRootContainerStatuses(specs, crash); got != intmodel.CellStateError {
		t.Errorf("workload crash derived %v, want Error", got)
	}

	// The three terminals are mutually distinct values, so a persisted Stopped
	// can only have come from the operator verbs.
	if intmodel.CellStateExited == intmodel.CellStateStopped ||
		intmodel.CellStateError == intmodel.CellStateStopped ||
		intmodel.CellStateExited == intmodel.CellStateError {
		t.Fatal("Exited / Error / Stopped must be three distinct CellState values")
	}
}

// TestContainerExitedNonZero pins the failure predicate that decides the
// terminal cell split between Exited and Error (#1206, #1267): a non-zero exit
// code, an explicit ContainerStateError (a non-zero stopped task), or
// ContainerStateFailed (a kukeon bring-up fault), but never a clean (code 0 /
// ContainerStateExited) exit.
func TestContainerExitedNonZero(t *testing.T) {
	cases := []struct {
		name   string
		status intmodel.ContainerStatus
		want   bool
	}{
		{
			"clean_stop_is_not_a_failure",
			intmodel.ContainerStatus{State: intmodel.ContainerStateStopped, ExitCode: 0},
			false,
		},
		{
			"exited_state_is_not_a_failure",
			intmodel.ContainerStatus{State: intmodel.ContainerStateExited, ExitCode: 0},
			false,
		},
		{
			"reaped_clean_exit_is_not_a_failure",
			intmodel.ContainerStatus{State: intmodel.ContainerStateNotCreated, ExitCode: 0},
			false,
		},
		{
			"nonzero_exit_is_a_failure",
			intmodel.ContainerStatus{State: intmodel.ContainerStateStopped, ExitCode: 1},
			true,
		},
		{
			"reaped_nonzero_exit_is_a_failure",
			intmodel.ContainerStatus{State: intmodel.ContainerStateNotCreated, ExitCode: 137},
			true,
		},
		{
			"error_state_is_a_failure_even_with_zero_code",
			intmodel.ContainerStatus{State: intmodel.ContainerStateError, ExitCode: 0},
			true,
		},
		{
			"failed_state_is_a_failure_even_with_zero_code",
			intmodel.ContainerStatus{State: intmodel.ContainerStateFailed, ExitCode: 0},
			true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := containerExitedNonZero(tc.status); got != tc.want {
				t.Errorf("containerExitedNonZero(%+v) = %v, want %v", tc.status, got, tc.want)
			}
		})
	}
}

// TestDescribeCellFailure verifies the operator-facing breadcrumb names the
// failing container and surfaces the exit code/signal, mirroring
// deriveCellState's root-vs-non-root dispatch (#1206).
func TestDescribeCellFailure(t *testing.T) {
	t.Run("non_root_workload_with_signal", func(t *testing.T) {
		cell := intmodel.Cell{
			Spec: intmodel.CellSpec{Containers: []intmodel.ContainerSpec{
				{ID: "root", Root: true},
				{ID: "agent", Root: false},
			}},
			Status: intmodel.CellStatus{Containers: []intmodel.ContainerStatus{
				{ID: "root", State: intmodel.ContainerStateReady},
				{ID: "agent", State: intmodel.ContainerStateStopped, ExitCode: 139, ExitSignal: "SIGSEGV"},
			}},
		}
		got := describeCellFailure(cell)
		want := `container "agent" terminated by SIGSEGV (exit code 139)`
		if got != want {
			t.Errorf("describeCellFailure() = %q, want %q", got, want)
		}
	})

	t.Run("non_root_workload_plain_exit_code", func(t *testing.T) {
		cell := intmodel.Cell{
			Spec: intmodel.CellSpec{Containers: []intmodel.ContainerSpec{
				{ID: "root", Root: true},
				{ID: "agent", Root: false},
			}},
			Status: intmodel.CellStatus{Containers: []intmodel.ContainerStatus{
				{ID: "root", State: intmodel.ContainerStateReady},
				{ID: "agent", State: intmodel.ContainerStateStopped, ExitCode: 127},
			}},
		}
		got := describeCellFailure(cell)
		want := `container "agent" exited with code 127`
		if got != want {
			t.Errorf("describeCellFailure() = %q, want %q", got, want)
		}
	})

	t.Run("root_only_cell_reports_root", func(t *testing.T) {
		cell := intmodel.Cell{
			Spec: intmodel.CellSpec{Containers: []intmodel.ContainerSpec{
				{ID: "root", Root: true},
			}},
			Status: intmodel.CellStatus{Containers: []intmodel.ContainerStatus{
				{ID: "root", State: intmodel.ContainerStateStopped, ExitCode: 1},
			}},
		}
		got := describeCellFailure(cell)
		want := `container "root" exited with code 1`
		if got != want {
			t.Errorf("describeCellFailure() = %q, want %q", got, want)
		}
	})

	t.Run("falls_back_to_generic_when_no_failure_found", func(t *testing.T) {
		cell := intmodel.Cell{
			Spec: intmodel.CellSpec{Containers: []intmodel.ContainerSpec{
				{ID: "root", Root: true},
				{ID: "agent", Root: false},
			}},
			Status: intmodel.CellStatus{Containers: []intmodel.ContainerStatus{
				{ID: "root", State: intmodel.ContainerStateReady},
				{ID: "agent", State: intmodel.ContainerStateStopped, ExitCode: 0},
			}},
		}
		if got := describeCellFailure(cell); got != "" {
			t.Errorf("describeCellFailure() = %q, want empty", got)
		}
		reason, msg := cellFailureBreadcrumb(cell)
		if reason != reasonWorkloadFailed {
			t.Errorf("reason = %q, want %q", reason, reasonWorkloadFailed)
		}
		if msg != "workload exited with a non-zero status" {
			t.Errorf("message = %q, want generic fallback", msg)
		}
	})
}

// TestRootContainerExitedNonZero pins the root snapshot lookup: a missing root
// status must read false so a partial populate can't flip the cell to Failed.
func TestRootContainerExitedNonZero(t *testing.T) {
	statuses := []intmodel.ContainerStatus{
		{ID: "root", State: intmodel.ContainerStateStopped, ExitCode: 5},
	}
	if !rootContainerExitedNonZero("root", statuses) {
		t.Errorf("rootContainerExitedNonZero(root) = false, want true")
	}
	if rootContainerExitedNonZero("missing", statuses) {
		t.Errorf("rootContainerExitedNonZero(missing) = true, want false (absent status)")
	}
}

// TestRootContainerStillRunning pins the snapshot read used by the
// wind-down gate. The wind-down teardown is a no-op on every subsequent
// tick once the root task is dead, so this read is the cheap guard
// that keeps shouldWindDownCell from firing again. Missing-status
// reads false (the snapshot didn't see the root — be conservative
// and skip the teardown).
func TestRootContainerStillRunning(t *testing.T) {
	cases := []struct {
		name     string
		rootID   string
		statuses []intmodel.ContainerStatus
		want     bool
	}{
		{
			name:   "ready_root_still_running",
			rootID: "root",
			statuses: []intmodel.ContainerStatus{
				{ID: "root", State: intmodel.ContainerStateReady},
			},
			want: true,
		},
		{
			name:   "pending_root_still_running",
			rootID: "root",
			statuses: []intmodel.ContainerStatus{
				{ID: "root", State: intmodel.ContainerStatePending},
			},
			want: true,
		},
		{
			name:   "paused_root_still_running",
			rootID: "root",
			statuses: []intmodel.ContainerStatus{
				{ID: "root", State: intmodel.ContainerStatePaused},
			},
			want: true,
		},
		{
			name:   "stopped_root_not_running",
			rootID: "root",
			statuses: []intmodel.ContainerStatus{
				{ID: "root", State: intmodel.ContainerStateStopped},
			},
			want: false,
		},
		{
			name:   "failed_root_not_running",
			rootID: "root",
			statuses: []intmodel.ContainerStatus{
				{ID: "root", State: intmodel.ContainerStateFailed},
			},
			want: false,
		},
		{
			name:   "unknown_root_not_running",
			rootID: "root",
			statuses: []intmodel.ContainerStatus{
				{ID: "root", State: intmodel.ContainerStateUnknown},
			},
			want: false,
		},
		{
			name:     "missing_root_status_not_running",
			rootID:   "root",
			statuses: []intmodel.ContainerStatus{{ID: "work", State: intmodel.ContainerStateReady}},
			want:     false,
		},
		{
			name:     "empty_status_not_running",
			rootID:   "root",
			statuses: nil,
			want:     false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := rootContainerStillRunning(tc.rootID, tc.statuses); got != tc.want {
				t.Errorf("rootContainerStillRunning(%q, %+v) = %v, want %v",
					tc.rootID, tc.statuses, got, tc.want)
			}
		})
	}
}

// TestShouldWindDownCell pins the gate the reconciler uses to decide
// whether to KillCell a non-AutoDelete cell whose workloads have all
// exited. The gate must be:
//   - Same trigger states (Stopped/Failed only) as shouldAutoDeleteCell.
//   - ReadyObserved latch must be set (mirrors the CreateCell-protection
//     behavior of shouldAutoDeleteCell — a cell that never reached
//     Ready must not be reaped, regression #269).
//   - hasNonRootContainerSpec must be true. This is the kukeond
//     fallback: kukeond-style cells (root *is* the workload) keep
//     their legacy lifecycle and the operator stops them via
//     `kuke daemon stop`.
//   - The root container task must still be running. Once the root is
//     dead the kill becomes a wasted tick-after-tick KillCell call.
func TestShouldWindDownCell(t *testing.T) {
	rootRunningStatus := []intmodel.ContainerStatus{
		{ID: "root", State: intmodel.ContainerStateReady},
		{ID: "work", State: intmodel.ContainerStateStopped},
	}
	rootDeadStatus := []intmodel.ContainerStatus{
		{ID: "root", State: intmodel.ContainerStateStopped},
		{ID: "work", State: intmodel.ContainerStateStopped},
	}
	specsWithWork := []intmodel.ContainerSpec{
		{ID: "root", Root: true},
		{ID: "work", Root: false},
	}
	specsRootOnly := []intmodel.ContainerSpec{{ID: "root", Root: true}}

	cell := func(specs []intmodel.ContainerSpec, statuses []intmodel.ContainerStatus, ready bool) intmodel.Cell {
		return intmodel.Cell{
			Spec: intmodel.CellSpec{Containers: specs},
			Status: intmodel.CellStatus{
				ReadyObserved: ready,
				Containers:    statuses,
			},
		}
	}

	cases := []struct {
		name     string
		cell     intmodel.Cell
		newState intmodel.CellState
		want     bool
	}{
		{
			name:     "fires_when_all_three_satisfied",
			cell:     cell(specsWithWork, rootRunningStatus, true),
			newState: intmodel.CellStateExited,
			want:     true,
		},
		{
			// Error (a workload crash, #1267) is wound down too (#1557): the
			// cell keeps its sticky Error label, but its root must not keep
			// running with nothing left to run.
			name:     "fires_on_error_state",
			cell:     cell(specsWithWork, rootRunningStatus, true),
			newState: intmodel.CellStateError,
			want:     true,
		},
		{
			name:     "blocked_on_error_when_root_already_dead",
			cell:     cell(specsWithWork, rootDeadStatus, true),
			newState: intmodel.CellStateError,
			want:     false,
		},
		{
			// Issue #407: Failed cells are already torn down at the
			// startup-failure transition (markCellFailedAfterStartupFailure
			// runs KillCell before stamping Failed), so the wind-down
			// predicate must NOT re-fire on them.
			name:     "blocked_on_failed_state_per_issue_407",
			cell:     cell(specsWithWork, rootRunningStatus, true),
			newState: intmodel.CellStateFailed,
			want:     false,
		},
		{
			// Stopped (operator stop/kill, #1267) is not a wind-down trigger
			// — only the derived terminals Exited and Error are.
			name:     "blocked_on_operator_stopped",
			cell:     cell(specsWithWork, rootRunningStatus, true),
			newState: intmodel.CellStateStopped,
			want:     false,
		},
		{
			name:     "blocked_when_state_not_trigger",
			cell:     cell(specsWithWork, rootRunningStatus, true),
			newState: intmodel.CellStateReady,
			want:     false,
		},
		{
			name:     "blocked_when_state_unknown",
			cell:     cell(specsWithWork, rootRunningStatus, true),
			newState: intmodel.CellStateUnknown,
			want:     false,
		},
		{
			name:     "blocked_when_never_ready",
			cell:     cell(specsWithWork, rootRunningStatus, false),
			newState: intmodel.CellStateExited,
			want:     false,
		},
		{
			name: "blocked_for_kukeond_style_cell_root_only",
			cell: cell(
				specsRootOnly,
				[]intmodel.ContainerStatus{{ID: "root", State: intmodel.ContainerStateReady}},
				true,
			),
			newState: intmodel.CellStateExited,
			want:     false,
		},
		{
			name:     "blocked_when_root_already_dead_idempotency_guard",
			cell:     cell(specsWithWork, rootDeadStatus, true),
			newState: intmodel.CellStateExited,
			want:     false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldWindDownCell(tc.cell, tc.newState); got != tc.want {
				t.Errorf("shouldWindDownCell(...) = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestCellStateIsSticky locks down the contract that the two crash/fault
// terminals are preserved across reconcile ticks: CellStateFailed (a kukeon
// bring-up fault, #407) and CellStateError (a workload crash, #1267). Every
// other state — including Stopped (operator stop/kill) and Exited (clean
// self-exit) — is re-derivable, so the `kuke run --rm` kill, which leaves a
// breadcrumb-free Stopped, still settles to Exited on the next tick. Pairs with
// the auto-delete/wind-down predicate tests above.
func TestCellStateIsSticky(t *testing.T) {
	cases := []struct {
		state intmodel.CellState
		want  bool
	}{
		{intmodel.CellStateFailed, true},
		{intmodel.CellStateError, true},
		{intmodel.CellStateStopped, false},
		{intmodel.CellStateExited, false},
		{intmodel.CellStateReady, false},
		{intmodel.CellStatePending, false},
		{intmodel.CellStateUnknown, false},
		// #1233 follow-up: Degraded MUST be non-sticky — the restart pass holds
		// the cell at Degraded while converging, and a sticky Degraded would
		// short-circuit ReconcileCell and strand the restart loop (the exact
		// trap that rules out a sticky Error here).
		{intmodel.CellStateDegraded, false},
	}
	for _, tc := range cases {
		if got := cellStateIsSticky(tc.state); got != tc.want {
			t.Errorf("cellStateIsSticky(%v) = %v, want %v",
				tc.state, got, tc.want)
		}
	}
}

// TestNonRootWorkloadDegraded pins the per-container degraded predicate that
// both derivation sites and the restart pass agree on: a terminal workload is
// degraded on a non-zero exit, or on a clean exit under a policy that should
// keep it running; a cleanly-completed never / on-failure oneshot is not.
func TestNonRootWorkloadDegraded(t *testing.T) {
	terminal := intmodel.ContainerStateStopped
	cases := []struct {
		name     string
		policy   string
		exitCode int
		want     bool
	}{
		{"always_clean_exit_degraded", intmodel.RestartPolicyAlways, 0, true},
		{"always_failed_exit_degraded", intmodel.RestartPolicyAlways, 1, true},
		{"on_failure_clean_exit_not_degraded", intmodel.RestartPolicyOnFailure, 0, false},
		{"on_failure_failed_exit_degraded", intmodel.RestartPolicyOnFailure, 1, true},
		{"never_clean_exit_not_degraded", intmodel.RestartPolicyNever, 0, false},
		{"never_failed_exit_degraded", intmodel.RestartPolicyNever, 1, true},
		{"empty_clean_exit_not_degraded", "", 0, false},
		{"empty_failed_exit_degraded", "", 1, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := intmodel.ContainerSpec{ID: "work", RestartPolicy: tc.policy}
			status := intmodel.ContainerStatus{ID: "work", State: terminal, ExitCode: tc.exitCode}
			if got := nonRootWorkloadDegraded(spec, status); got != tc.want {
				t.Errorf("nonRootWorkloadDegraded(policy=%q, exit=%d) = %v, want %v",
					tc.policy, tc.exitCode, got, tc.want)
			}
		})
	}
}

// TestCellStoppedIsDurable pins the #1486 predicate: a persisted Stopped is
// kept only for the never-started and operator-interrupted origins, and only
// while no workload is active.
func TestCellStoppedIsDurable(t *testing.T) {
	specs := []intmodel.ContainerSpec{{ID: "root", Root: true}, {ID: "work"}}
	terminal := []intmodel.ContainerStatus{
		{ID: "root", State: intmodel.ContainerStateStopped},
		{ID: "work", State: intmodel.ContainerStateStopped},
	}
	active := []intmodel.ContainerStatus{
		{ID: "root", State: intmodel.ContainerStateReady},
		{ID: "work", State: intmodel.ContainerStateReady},
	}
	cases := []struct {
		name          string
		state         intmodel.CellState
		readyObserved bool
		operatorStop  bool
		statuses      []intmodel.ContainerStatus
		want          bool
	}{
		{"never_started", intmodel.CellStateStopped, false, false, terminal, true},
		{"operator_stopped", intmodel.CellStateStopped, true, true, terminal, true},
		{"wind_down", intmodel.CellStateStopped, true, false, terminal, false},
		{"never_started_external_task", intmodel.CellStateStopped, false, false, active, false},
		{"operator_stopped_external_task", intmodel.CellStateStopped, true, true, active, false},
		{"not_stopped", intmodel.CellStateExited, false, true, terminal, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cell := intmodel.Cell{
				Spec:   intmodel.CellSpec{Containers: specs},
				Status: intmodel.CellStatus{Containers: tc.statuses},
			}
			if tc.operatorStop {
				markCellOperatorStopped(&cell)
			}
			original := intmodel.CellStatus{State: tc.state, ReadyObserved: tc.readyObserved}
			if got := cellStoppedIsDurable(original, cell); got != tc.want {
				t.Errorf("cellStoppedIsDurable = %v, want %v", got, tc.want)
			}
		})
	}
}

// durableStoppedFixture wires a runner whose fake containerd reports every
// task through taskStatus, seeds the on-disk cell, and returns the in-memory
// cell (root-only when rootOnly is set) for ReconcileCell to drive.
func durableStoppedFixture(
	t *testing.T,
	rootOnly bool,
	taskStatus func(id string) (containerd.Status, error),
	status intmodel.CellStatus,
) (*Exec, intmodel.Cell) {
	t.Helper()
	realm, space, stack, cellName := "default", "lab", "suite", "durable-stop"
	rootID, workloadID := "root", "workload"
	rootCID := space + "_" + stack + "_" + cellName + "_" + rootID
	workCID := space + "_" + stack + "_" + cellName + "_" + workloadID

	fake := noTaskHost(ctrtest.FakeClient{
		LoadCgroupFn: func(string, string) (*cgroup2.Manager, error) {
			return &cgroup2.Manager{}, nil
		},
		ExistsContainerFn: func(_, _ string) (bool, error) { return true, nil },
		TaskStatusFn:      func(_, id string) (containerd.Status, error) { return taskStatus(id) },
		DeleteContainerFn: func(_, _ string, _ ctr.ContainerDeleteOptions) error {
			t.Errorf("DeleteContainer called — a preserved cell must not be reaped")
			return nil
		},
	})
	r := newDeleteCellTestExec(t, fake)
	seedDeleteCellRealm(t, r, realm)
	seedStopKillSpace(t, r, realm, space)
	seedPostRebootCell(t, r, realm, space, stack, cellName, rootID, workloadID, rootCID, workCID)

	containers := []intmodel.ContainerSpec{{ID: rootID, ContainerdID: rootCID, Root: true}}
	if !rootOnly {
		containers = append(containers, intmodel.ContainerSpec{ID: workloadID, ContainerdID: workCID})
	}
	return r, intmodel.Cell{
		Metadata: intmodel.CellMetadata{Name: cellName},
		Spec: intmodel.CellSpec{
			ID:         cellName,
			RealmName:  realm,
			SpaceName:  space,
			StackName:  stack,
			Containers: containers,
		},
		Status: status,
	}
}

// persistForTick writes cell to disk. ReconcileCell reads the state it acts
// on from there, not from the cell it is given.
func persistForTick(t *testing.T, r *Exec, cell intmodel.Cell) {
	t.Helper()
	if err := r.UpdateCellMetadata(cell); err != nil {
		t.Fatalf("persist cell: %v", err)
	}
}

func taskNotFound(string) (containerd.Status, error) {
	return containerd.Status{}, fmt.Errorf("%w: %w", errdefs.ErrTaskNotFound, errors.New("task: not found"))
}

func taskExited(code uint32) func(string) (containerd.Status, error) {
	return func(string) (containerd.Status, error) {
		return containerd.Status{Status: containerd.Stopped, ExitStatus: code}, nil
	}
}

// reconcileTicks persists cell, as a tick lists it from disk, and runs
// ReconcileCell n times, failing on an error or a reap.
func reconcileTicks(t *testing.T, r *Exec, cell intmodel.Cell, n int) intmodel.Cell {
	t.Helper()
	persistForTick(t, r, cell)
	for tick := 1; tick <= n; tick++ {
		next, outcome, err := r.ReconcileCell(cell)
		if err != nil {
			t.Fatalf("tick %d: ReconcileCell: %v", tick, err)
		}
		if outcome.Deleted || outcome.Vanished {
			t.Fatalf("tick %d: cell was reaped (outcome=%+v)", tick, outcome)
		}
		cell = next
	}
	return cell
}

// TestReconcileCell_MaterializedCellStaysStopped is the #1486 create-only
// regression: a never-started cell's containers have no task and read back
// terminal with exit 0, which derivation used to relabel Exited. It must stay
// Stopped across ticks, for both non-root and root-only cells.
func TestReconcileCell_MaterializedCellStaysStopped(t *testing.T) {
	for _, rootOnly := range []bool{false, true} {
		t.Run(fmt.Sprintf("rootOnly=%v", rootOnly), func(t *testing.T) {
			r, cell := durableStoppedFixture(t, rootOnly, taskNotFound, intmodel.CellStatus{})
			markCellMaterialized(&cell, intmodel.CellStateStopped)
			got := reconcileTicks(t, r, cell, 3)
			if got.Status.State != intmodel.CellStateStopped {
				t.Errorf("State = %v, want Stopped (a never-started cell did not exit)", got.Status.State)
			}
			if got.Status.ReadyObserved {
				t.Errorf("ReadyObserved latched on a never-started cell")
			}
			persisted, err := r.GetCell(got)
			if err != nil {
				t.Fatalf("GetCell: %v", err)
			}
			if persisted.Status.State != intmodel.CellStateStopped {
				t.Errorf("persisted State = %v, want Stopped", persisted.Status.State)
			}
		})
	}
}

// TestReconcileCell_OperatorStoppedCellStaysStopped is the #1486 operator twin:
// a clean `kuke stop` (exit 0) used to drift to Exited and a `kuke kill`
// (exit 137) to sticky Error. Both must stay Stopped with the breadcrumb kept.
func TestReconcileCell_OperatorStoppedCellStaysStopped(t *testing.T) {
	for verb, code := range map[string]uint32{"stop": 0, "kill": 137} {
		for _, rootOnly := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/rootOnly=%v", verb, rootOnly), func(t *testing.T) {
				r, cell := durableStoppedFixture(t, rootOnly, taskExited(code),
					intmodel.CellStatus{State: intmodel.CellStateStopped, ReadyObserved: true})
				markCellOperatorStopped(&cell)
				got := reconcileTicks(t, r, cell, 3)
				if got.Status.State != intmodel.CellStateStopped {
					t.Errorf("State = %v, want Stopped after operator %s", got.Status.State, verb)
				}
				if !cellOperatorStopped(got) {
					t.Errorf("OperatorStopped breadcrumb lost (Reason=%q)", got.Status.Reason)
				}
				if !got.Status.ReadyObserved {
					t.Errorf("ReadyObserved cleared; the latch must survive a preserved Stopped")
				}
			})
		}
	}
}

// TestReconcileCell_WindDownStoppedSettlesTerminal pins the contract #1486
// must not disturb: a ReadyObserved Stopped with no breadcrumb (an operator
// stop/kill of a cell whose workload had already exited, e.g. the
// `kuke run --rm` kill, D4 row 3 of #1557) is re-derived on the next tick from
// the workload exit — Exited for a clean exit, sticky Error otherwise.
func TestReconcileCell_WindDownStoppedSettlesTerminal(t *testing.T) {
	cases := map[uint32]intmodel.CellState{
		0: intmodel.CellStateExited,
		1: intmodel.CellStateError,
	}
	for code, want := range cases {
		t.Run(fmt.Sprintf("exit=%d", code), func(t *testing.T) {
			r, cell := durableStoppedFixture(t, false, taskExited(code),
				intmodel.CellStatus{State: intmodel.CellStateStopped, ReadyObserved: true})
			got := reconcileTicks(t, r, cell, 1)
			if got.Status.State != want {
				t.Errorf("State = %v, want %v", got.Status.State, want)
			}
		})
	}
}

// TestReconcileCell_StoppedWithExternalTaskDerivesReady pins the escape hatch:
// a durable Stopped whose workload is observed running again (a task started
// outside kukeon) derives normally instead of masking the live workload.
func TestReconcileCell_StoppedWithExternalTaskDerivesReady(t *testing.T) {
	running := func(string) (containerd.Status, error) {
		return containerd.Status{Status: containerd.Running}, nil
	}
	for _, origin := range []string{"materialized", "operator-stopped"} {
		t.Run(origin, func(t *testing.T) {
			r, cell := durableStoppedFixture(t, false, running, intmodel.CellStatus{})
			if origin == "materialized" {
				markCellMaterialized(&cell, intmodel.CellStateStopped)
			} else {
				cell.Status = intmodel.CellStatus{State: intmodel.CellStateStopped, ReadyObserved: true}
				markCellOperatorStopped(&cell)
			}
			got := reconcileTicks(t, r, cell, 1)
			if got.Status.State != intmodel.CellStateReady {
				t.Errorf("State = %v, want Ready (an active workload must not be masked as Stopped)",
					got.Status.State)
			}
		})
	}
}
