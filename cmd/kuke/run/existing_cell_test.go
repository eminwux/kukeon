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

package run_test

import (
	"strings"
	"testing"

	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/viper"
)

func TestRun_ExistingCell_MatchingSpec_AlreadyReady_ShortCircuits(t *testing.T) {
	t.Cleanup(viper.Reset)

	// Cell exists, spec matches the file, runtime state is Ready. Run must
	// short-circuit *without* calling CreateCell — re-entering the daemon's
	// create-and-start path on a healthy cell trips the runner's
	// CNI-duplicate-allocation bug (#TODO file).
	existing := v1beta1.CellDoc{
		Metadata: v1beta1.CellMetadata{Name: "my-cell"},
		Spec: v1beta1.CellSpec{
			RealmID: "my-realm",
			SpaceID: "my-space",
			StackID: "my-stack",
			Containers: []v1beta1.ContainerSpec{
				{
					ID:      "root",
					Root:    true,
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
				},
				{
					ID:      "work",
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
				},
			},
		},
		Status: v1beta1.CellStatus{State: v1beta1.CellStateReady},
	}
	fc := &fakeClient{
		getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
			return kukeonv1.GetCellResult{
				Cell:                     existing,
				MetadataExists:           true,
				CgroupExists:             true,
				RootContainerExists:      true,
				RootContainerTaskRunning: true,
			}, nil
		},
	}
	cmd, out := newCmd(t, fc)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, validCellYAML), "-d"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if fc.createCalls != 0 {
		t.Fatalf("CreateCell calls=%d want 0 (short-circuit on Ready)", fc.createCalls)
	}
	if !strings.Contains(out.String(), "  - metadata: already existed") {
		t.Errorf("output missing 'already existed' marker:\n%s", out.String())
	}
}

func TestRun_ExistingCell_RecordedReady_ContainerdLostContainers_Refuses(t *testing.T) {
	t.Cleanup(viper.Reset)

	// #654: the cell is recorded Ready on disk, but containerd no longer has
	// its root container (a daemon/host restart dropped the containers while
	// the metadata survived). Run must NOT print phantom `already existed` /
	// `containers: started` lines and must NOT attach to the dead socket;
	// instead it refuses with a divergence message + delete-then-rerun pointer.
	existing := v1beta1.CellDoc{
		Metadata: v1beta1.CellMetadata{Name: "my-cell"},
		Spec: v1beta1.CellSpec{
			RealmID: "my-realm",
			SpaceID: "my-space",
			StackID: "my-stack",
			Containers: []v1beta1.ContainerSpec{
				{
					ID:      "root",
					Root:    true,
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
				},
				{
					ID:      "work",
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
				},
			},
		},
		Status: v1beta1.CellStatus{State: v1beta1.CellStateReady},
	}
	fc := &fakeClient{
		getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
			return kukeonv1.GetCellResult{
				Cell:           existing,
				MetadataExists: true,
				CgroupExists:   true,
				// Containerd lost the root container — the divergence signal.
				RootContainerExists: false,
			}, nil
		},
	}
	// Default (attach) mode: the bug attaches to a dead socket. Omit -d so the
	// test exercises the path that would otherwise reach the failing attach.
	cmd, out := newCmd(t, fc)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, validCellYAML)})

	err := cmd.Execute()
	if err == nil {
		t.Fatal("Execute: want divergence refusal, got nil")
	}
	if !strings.Contains(err.Error(), "diverged") {
		t.Errorf("error missing divergence wording: %v", err)
	}
	if !strings.Contains(err.Error(), "kuke delete cell my-cell") {
		t.Errorf("error missing `kuke delete cell` recovery pointer: %v", err)
	}
	if strings.Contains(out.String(), "already existed") {
		t.Errorf("must not print phantom `already existed` for a diverged cell:\n%s", out.String())
	}
	if strings.Contains(out.String(), "containers: started") {
		t.Errorf("must not print phantom `containers: started` for a diverged cell:\n%s", out.String())
	}
	if fc.createCalls != 0 {
		t.Errorf("CreateCell calls=%d want 0 (refuse, do not re-enter create — #630)", fc.createCalls)
	}
	if fc.startCalls != 0 {
		t.Errorf("StartCell calls=%d want 0 (refuse, do not re-enter start — #630)", fc.startCalls)
	}
	if fc.connectCalls != 0 {
		t.Errorf("ConnectContainerTerminal calls=%d want 0 (must not attach to a dead socket)", fc.connectCalls)
	}
}

// TestRun_ExistingCell_RecordedReady_TaskGone_Refuses covers #683: unlike #654
// (the root container *record* is gone), here the record survived a host/daemon
// restart but its backing task did not. The original record-existence guard
// would pass — RootContainerExists is true — and run would attach to a dead
// socket. The task-liveness guard must refuse instead, identically to the
// record-gone case: no phantom output, no attach, divergence error.
func TestRun_ExistingCell_RecordedReady_TaskGone_Refuses(t *testing.T) {
	t.Cleanup(viper.Reset)

	existing := v1beta1.CellDoc{
		Metadata: v1beta1.CellMetadata{Name: "my-cell"},
		Spec: v1beta1.CellSpec{
			RealmID: "my-realm",
			SpaceID: "my-space",
			StackID: "my-stack",
			Containers: []v1beta1.ContainerSpec{
				{
					ID:      "root",
					Root:    true,
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
				},
				{
					ID:      "work",
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
				},
			},
		},
		Status: v1beta1.CellStatus{State: v1beta1.CellStateReady},
	}
	fc := &fakeClient{
		getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
			return kukeonv1.GetCellResult{
				Cell:           existing,
				MetadataExists: true,
				CgroupExists:   true,
				// Record survived the restart; the task did not — the #683 signal.
				RootContainerExists:      true,
				RootContainerTaskRunning: false,
			}, nil
		},
	}
	cmd, out := newCmd(t, fc)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, validCellYAML)})

	err := cmd.Execute()
	if err == nil {
		t.Fatal("Execute: want divergence refusal, got nil")
	}
	if !strings.Contains(err.Error(), "diverged") {
		t.Errorf("error missing divergence wording: %v", err)
	}
	if !strings.Contains(err.Error(), "kuke delete cell my-cell") {
		t.Errorf("error missing `kuke delete cell` recovery pointer: %v", err)
	}
	if strings.Contains(out.String(), "already existed") {
		t.Errorf("must not print phantom `already existed` for a diverged cell:\n%s", out.String())
	}
	if fc.connectCalls != 0 {
		t.Errorf("ConnectContainerTerminal calls=%d want 0 (must not attach to a dead socket)", fc.connectCalls)
	}
}

func TestRun_ExistingCell_TerminalStates_StartsAndAttaches(t *testing.T) {
	t.Cleanup(viper.Reset)

	// Cell exists with matching spec but is in a terminal/degraded state. Run
	// must call StartCell (not CreateCell — that was an unsafe re-entry per #630)
	// and then attach. Stopped/Exited/Error re-run from intact records; Failed
	// (kukeon bring-up fault) is recovered daemon-side via a recreate-style path
	// reached through the same StartCell RPC (#1268). Degraded (#1318) joins them:
	// `kuke run <cell>` honours its "start + attach" contract and recovers a
	// Degraded cell via the same StartCell RPC, in parity with kuke start/restart
	// (not the Ready no-op). All route identically from the CLI's perspective: a
	// single StartCell call, no CreateCell.
	base := v1beta1.CellDoc{
		Metadata: v1beta1.CellMetadata{Name: "my-cell"},
		Spec: v1beta1.CellSpec{
			RealmID: "my-realm",
			SpaceID: "my-space",
			StackID: "my-stack",
			Containers: []v1beta1.ContainerSpec{
				{
					ID:      "root",
					Root:    true,
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
				},
				{
					ID:      "work",
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
				},
			},
		},
	}

	for _, tc := range []struct {
		name  string
		state v1beta1.CellState
	}{
		{"stopped", v1beta1.CellStateStopped},
		{"exited", v1beta1.CellStateExited},
		{"error", v1beta1.CellStateError},
		{"failed", v1beta1.CellStateFailed},
		{"degraded", v1beta1.CellStateDegraded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(viper.Reset)
			existing := base
			existing.Status = v1beta1.CellStatus{State: tc.state}
			fc := &fakeClient{
				getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
					return kukeonv1.GetCellResult{
						Cell:                existing,
						MetadataExists:      true,
						CgroupExists:        true,
						RootContainerExists: true,
					}, nil
				},
				startCellFn: func(doc v1beta1.CellDoc) (kukeonv1.StartCellResult, error) {
					return kukeonv1.StartCellResult{Cell: doc, Started: true}, nil
				},
			}
			cmd, out := newCmd(t, fc)
			cmd.SetArgs([]string{"-f", writeTempYAML(t, validCellYAML), "-d"})

			if err := cmd.Execute(); err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if fc.createCalls != 0 {
				t.Fatalf("CreateCell calls=%d want 0 (%s must start, not re-create)", fc.createCalls, tc.state.String())
			}
			if fc.startCalls != 1 {
				t.Fatalf("StartCell calls=%d want 1 (%s must start)", fc.startCalls, tc.state.String())
			}
			if !strings.Contains(out.String(), "  - containers: started") {
				t.Errorf("output missing 'containers: started' marker:\n%s", out.String())
			}
		})
	}
}

func TestRun_ExistingCell_MatchingSpec_ErrorPartial_Refuses(t *testing.T) {
	t.Cleanup(viper.Reset)

	// A cell in a genuinely-unrecoverable / mid-transition state (Pending,
	// Unknown) has no clean start path. Run must refuse with a `kuke delete cell
	// <name>` pointer rather than re-create or start. Failed/Error are no longer
	// refused (#1268) — see TestRun_ExistingCell_TerminalStates_StartsAndAttaches.
	base := v1beta1.CellDoc{
		Metadata: v1beta1.CellMetadata{Name: "my-cell"},
		Spec: v1beta1.CellSpec{
			RealmID: "my-realm",
			SpaceID: "my-space",
			StackID: "my-stack",
			Containers: []v1beta1.ContainerSpec{
				{
					ID:      "root",
					Root:    true,
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
				},
				{
					ID:      "work",
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
				},
			},
		},
	}

	for _, tc := range []struct {
		name  string
		state v1beta1.CellState
	}{
		{"pending", v1beta1.CellStatePending},
		{"unknown", v1beta1.CellStateUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(viper.Reset)
			existing := base
			existing.Status = v1beta1.CellStatus{State: tc.state}
			fc := &fakeClient{
				getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
					return kukeonv1.GetCellResult{
						Cell:                existing,
						MetadataExists:      true,
						CgroupExists:        true,
						RootContainerExists: true,
					}, nil
				},
			}
			cmd, _ := newCmd(t, fc)
			cmd.SetArgs([]string{"-f", writeTempYAML(t, validCellYAML), "-d"})

			err := cmd.Execute()
			if err == nil {
				t.Fatalf("Execute: want refusal error for %s state, got nil", tc.state.String())
			}
			if !strings.Contains(err.Error(), "kuke delete cell my-cell") {
				t.Errorf("error missing `kuke delete cell` pointer: %v", err)
			}
			if fc.createCalls != 0 {
				t.Errorf("CreateCell calls=%d want 0 (must refuse, not re-create)", fc.createCalls)
			}
			if fc.startCalls != 0 {
				t.Errorf("StartCell calls=%d want 0 (must refuse, not start)", fc.startCalls)
			}
		})
	}
}

// TestRun_ExistingCell_SynthesizedRoot_DoesNotDiverge covers the same-file
// re-run path for a YAML that omits an explicit root container (the canonical
// case — `docs/examples/hello-world.yaml`). The on-disk cell carries the
// runner-synthesized root entry; a naive count comparison would treat actual=2
// vs desired=1 as divergent and refuse the re-run with `spec.containers
// (count: actual=2, desired=1)`. Per issue #437, the divergence check must
// exclude the synthesized root on both sides so the idempotent path works.
func TestRun_ExistingCell_SynthesizedRoot_DoesNotDiverge(t *testing.T) {
	t.Cleanup(viper.Reset)

	existing := v1beta1.CellDoc{
		Metadata: v1beta1.CellMetadata{Name: "my-cell"},
		Spec: v1beta1.CellSpec{
			RealmID: "my-realm",
			SpaceID: "my-space",
			StackID: "my-stack",
			Containers: []v1beta1.ContainerSpec{
				{
					ID:      "root",
					Root:    true,
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
				},
				{
					ID:      "web",
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
				},
			},
		},
		Status: v1beta1.CellStatus{State: v1beta1.CellStateReady},
	}
	fc := &fakeClient{
		getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
			return kukeonv1.GetCellResult{
				Cell:                     existing,
				MetadataExists:           true,
				CgroupExists:             true,
				RootContainerExists:      true,
				RootContainerTaskRunning: true,
			}, nil
		},
	}
	cmd, out := newCmd(t, fc)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, cellYAMLUserContainersOnly), "-d"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute returned %v, want nil (re-run of same file must succeed)", err)
	}
	if fc.createCalls != 0 {
		t.Fatalf("CreateCell calls=%d want 0 (short-circuit on matching spec + Ready)", fc.createCalls)
	}
	if !strings.Contains(out.String(), "  - metadata: already existed") {
		t.Errorf("output missing 'already existed' marker:\n%s", out.String())
	}
}

// TestRun_ExistingCell_SynthesizedRoot_RealDivergenceStillCaught makes sure
// the issue #437 fix did not over-narrow: when the user adds a new container
// to the YAML between runs, the divergence detection must still fire and
// name the diverging field (count delta among user containers, not the
// synthesized root). Under --require-synced the refusal is the same shape
// the pre-#986 default emitted.
func TestRun_ExistingCell_SynthesizedRoot_RealDivergenceStillCaught(t *testing.T) {
	t.Cleanup(viper.Reset)

	// On-disk: synthesized root + the original "web" container.
	// YAML in cellYAMLUserContainersOnly: only "web".
	// Real divergence: on-disk has an additional user container "extra".
	existing := v1beta1.CellDoc{
		Metadata: v1beta1.CellMetadata{Name: "my-cell"},
		Spec: v1beta1.CellSpec{
			RealmID: "my-realm",
			SpaceID: "my-space",
			StackID: "my-stack",
			Containers: []v1beta1.ContainerSpec{
				{ID: "root", Root: true, Image: "registry.eminwux.com/busybox:latest"},
				{ID: "web", Image: "registry.eminwux.com/busybox:latest"},
				{ID: "extra", Image: "registry.eminwux.com/busybox:latest"},
			},
		},
	}
	fc := &fakeClient{
		getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
			return kukeonv1.GetCellResult{Cell: existing, MetadataExists: true}, nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, cellYAMLUserContainersOnly), "-d", "--require-synced"})

	err := cmd.Execute()
	if err == nil {
		t.Fatal("Execute returned nil, want divergence error for real user-container delta")
	}
	if !strings.Contains(err.Error(), "kuke apply -f") {
		t.Errorf("err=%q does not refer the operator to `kuke apply -f`", err)
	}
	if !strings.Contains(err.Error(), "actual=2, desired=1") {
		t.Errorf("err=%q should report user-container counts excluding the synthesized root, got count delta", err)
	}
}

func TestRun_ExistingCell_DivergingContainerSet_RequireSynced_RefusesAndPointsToApply(t *testing.T) {
	t.Cleanup(viper.Reset)

	// On-disk cell has an extra container the file does not declare. This is
	// the structural drift (container set / count) the AC routes through
	// `kuke apply -f`. With --require-synced (#986) the behaviour matches the
	// pre-#986 default: the divergence guard refuses and points the operator
	// at `kuke apply -f`.
	existing := v1beta1.CellDoc{
		Metadata: v1beta1.CellMetadata{Name: "my-cell"},
		Spec: v1beta1.CellSpec{
			RealmID: "my-realm",
			SpaceID: "my-space",
			StackID: "my-stack",
			Containers: []v1beta1.ContainerSpec{
				{
					ID:      "root",
					Root:    true,
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
				},
				{
					ID:      "work",
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
				},
				{
					ID:      "extra",
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
				},
			},
		},
	}
	fc := &fakeClient{
		getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
			return kukeonv1.GetCellResult{Cell: existing, MetadataExists: true}, nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, validCellYAML), "-d", "--require-synced"})

	err := cmd.Execute()
	if err == nil {
		t.Fatal("Execute returned nil, want divergence error")
	}
	if !strings.Contains(err.Error(), "kuke apply -f") {
		t.Errorf("err=%q does not refer the operator to `kuke apply -f`", err)
	}
	if !strings.Contains(err.Error(), "spec.containers (count:") {
		t.Errorf("err=%q does not name the diverging field", err)
	}
	if !strings.Contains(err.Error(), "--require-synced") {
		t.Errorf("err=%q should mention --require-synced as the strict-mode trigger", err)
	}
	if fc.createCalls != 0 {
		t.Errorf("CreateCell calls=%d want 0 (must not mutate on divergence)", fc.createCalls)
	}
}

// TestRun_ExistingCell_DivergingContainerImage_RequireSynced_RefusesAndPointsToApply
// covers the issue #468 case: on-disk cell has the same container set as the
// file but the user-supplied container's image differs (busybox:latest on
// disk vs busybox:musl in the file). With --require-synced (#986),
// `kuke run -f` refuses with the diverging-spec error and does not mutate
// the cell, matching the pre-#986 default behaviour and the
// `docs/cli-use-cases.md` invariant for opt-in strict mode.
func TestRun_ExistingCell_DivergingContainerImage_RequireSynced_RefusesAndPointsToApply(t *testing.T) {
	t.Cleanup(viper.Reset)

	existing := v1beta1.CellDoc{
		Metadata: v1beta1.CellMetadata{Name: "my-cell"},
		Spec: v1beta1.CellSpec{
			RealmID: "my-realm",
			SpaceID: "my-space",
			StackID: "my-stack",
			Containers: []v1beta1.ContainerSpec{
				{
					ID:      "root",
					Root:    true,
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
				},
				{
					ID:      "work",
					Image:   "registry.eminwux.com/busybox:musl",
					Command: "sleep",
					Args:    []string{"3600"},
				},
			},
		},
		Status: v1beta1.CellStatus{State: v1beta1.CellStateReady},
	}
	fc := &fakeClient{
		getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
			return kukeonv1.GetCellResult{
				Cell:                existing,
				MetadataExists:      true,
				CgroupExists:        true,
				RootContainerExists: true,
			}, nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, validCellYAML), "-d", "--require-synced"})

	err := cmd.Execute()
	if err == nil {
		t.Fatal("Execute returned nil, want divergence error for image change")
	}
	if !strings.Contains(err.Error(), `live cell "my-cell" spec differs from on-disk spec`) {
		t.Errorf("err=%q does not contain the diverging-spec phrase naming the cell + on-disk source", err)
	}
	if !strings.Contains(err.Error(), "kuke apply -f") {
		t.Errorf("err=%q does not refer the operator to `kuke apply -f`", err)
	}
	if !strings.Contains(err.Error(), `spec.containers["work"].image`) {
		t.Errorf("err=%q does not name the diverging image field on the user container", err)
	}
	if !strings.Contains(err.Error(), "--require-synced") {
		t.Errorf("err=%q should mention --require-synced as the strict-mode trigger", err)
	}
	if fc.createCalls != 0 {
		t.Errorf("CreateCell calls=%d want 0 (must not mutate on divergence)", fc.createCalls)
	}
}

// TestRun_ExistingCell_DivergingContainerSecrets_RequireSynced_RefusesAndPointsToApply
// exercises the secrets branch of divergedContainerFields under
// --require-synced (#986). Secrets is user-authored, persisted to disk
// unchanged (apischeme round-trips it verbatim), and not filled in from
// `space.spec.defaults.container` — so the same no-op-on-drift failure mode
// that #468 closes for image applies; the opt-in strict mode preserves the
// pre-#986 refusal.
func TestRun_ExistingCell_DivergingContainerSecrets_RequireSynced_RefusesAndPointsToApply(t *testing.T) {
	t.Cleanup(viper.Reset)

	existing := v1beta1.CellDoc{
		Metadata: v1beta1.CellMetadata{Name: "my-cell"},
		Spec: v1beta1.CellSpec{
			RealmID: "my-realm",
			SpaceID: "my-space",
			StackID: "my-stack",
			Containers: []v1beta1.ContainerSpec{
				{
					ID:      "root",
					Root:    true,
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
				},
				{
					ID:      "work",
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
					Secrets: []v1beta1.ContainerSecret{
						{Name: "db-pass", FromFile: "/etc/kukeon/secrets/db-pass"},
					},
				},
			},
		},
		Status: v1beta1.CellStatus{State: v1beta1.CellStateReady},
	}
	fc := &fakeClient{
		getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
			return kukeonv1.GetCellResult{
				Cell:                existing,
				MetadataExists:      true,
				CgroupExists:        true,
				RootContainerExists: true,
			}, nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, validCellYAML), "-d", "--require-synced"})

	err := cmd.Execute()
	if err == nil {
		t.Fatal("Execute returned nil, want divergence error for secrets change")
	}
	if !strings.Contains(err.Error(), `live cell "my-cell" spec differs from on-disk spec`) {
		t.Errorf("err=%q does not contain the diverging-spec phrase naming the cell + on-disk source", err)
	}
	if !strings.Contains(err.Error(), "kuke apply -f") {
		t.Errorf("err=%q does not refer the operator to `kuke apply -f`", err)
	}
	if !strings.Contains(err.Error(), `spec.containers["work"].secrets`) {
		t.Errorf("err=%q does not name the diverging secrets field on the user container", err)
	}
	if !strings.Contains(err.Error(), "--require-synced") {
		t.Errorf("err=%q should mention --require-synced as the strict-mode trigger", err)
	}
	if fc.createCalls != 0 {
		t.Errorf("CreateCell calls=%d want 0 (must not mutate on divergence)", fc.createCalls)
	}
}

// TestRun_ExistingCell_EqualSecretRefByValue_DoesNotRefuse pins the
// regression from #920: containerSecretsEqual used to compare
// []ContainerSecret element-by-element with struct ==, which on a struct
// holding a *ContainerSecretRef pointer field compares the pointer by
// identity. The apischeme round-trip allocates a fresh *ContainerSecretRef
// on each conversion, so the YAML-decoded side and the daemon-persisted
// side are always address-distinct even when value-equal — every
// re-`kuke run` of a secretRef:-using cell tripped the divergence guard
// and printed the `kuke restart ...` pointer.
//
// The sibling Diverging... test above only exercises FromFile (pointer-free
// fields), so the pointer-identity bug escaped review. This test puts a
// SecretRef equal by value on both sides and asserts `kuke run` does not
// refuse.
func TestRun_ExistingCell_EqualSecretRefByValue_DoesNotRefuse(t *testing.T) {
	t.Cleanup(viper.Reset)

	const yamlWithSecretRef = `apiVersion: v1beta1
kind: Cell
metadata:
  name: my-cell
spec:
  id: my-cell
  realmId: my-realm
  spaceId: my-space
  stackId: my-stack
  containers:
    - id: root
      root: true
      image: registry.eminwux.com/busybox:latest
      command: sleep
      args:
        - "3600"
    - id: work
      image: registry.eminwux.com/busybox:latest
      command: sleep
      args:
        - "3600"
      secrets:
        - name: claude-code-oauth-token
          secretRef:
            name: claude-code-oauth-token
            realm: default
`

	existing := v1beta1.CellDoc{
		Metadata: v1beta1.CellMetadata{Name: "my-cell"},
		Spec: v1beta1.CellSpec{
			RealmID: "my-realm",
			SpaceID: "my-space",
			StackID: "my-stack",
			Containers: []v1beta1.ContainerSpec{
				{
					ID:      "root",
					Root:    true,
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
				},
				{
					ID:      "work",
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
					Secrets: []v1beta1.ContainerSecret{
						{
							Name: "claude-code-oauth-token",
							SecretRef: &v1beta1.ContainerSecretRef{
								Name:  "claude-code-oauth-token",
								Realm: "default",
							},
						},
					},
				},
			},
		},
		Status: v1beta1.CellStatus{State: v1beta1.CellStateReady},
	}
	fc := &fakeClient{
		getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
			return kukeonv1.GetCellResult{
				Cell:                     existing,
				MetadataExists:           true,
				CgroupExists:             true,
				RootContainerExists:      true,
				RootContainerTaskRunning: true,
			}, nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, yamlWithSecretRef), "-d"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute returned %v, want nil (equal-by-value SecretRef must not register as drift)", err)
	}
	if fc.createCalls != 0 {
		t.Errorf("CreateCell calls=%d want 0 (Ready cell with matching spec is a no-op)", fc.createCalls)
	}
}

// TestRun_ExistingCell_DivergingContainerTty_RequireSynced_RefusesAndPointsToApply
// exercises the tty branch of divergedContainerFields under --require-synced
// (#986). ContainerTty is user-authored shell-UX config the daemon persists
// verbatim and never fills in from space defaults, so a drift here would
// silently skip the configured prompt/profile/onInit on `kuke run -f`
// re-runs. The opt-in strict mode preserves the pre-#986 refusal.
func TestRun_ExistingCell_DivergingContainerTty_RequireSynced_RefusesAndPointsToApply(t *testing.T) {
	t.Cleanup(viper.Reset)

	existing := v1beta1.CellDoc{
		Metadata: v1beta1.CellMetadata{Name: "my-cell"},
		Spec: v1beta1.CellSpec{
			RealmID: "my-realm",
			SpaceID: "my-space",
			StackID: "my-stack",
			Tty:     &v1beta1.CellTty{Default: "claude"},
			Containers: []v1beta1.ContainerSpec{
				{
					ID:      "root",
					Root:    true,
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
				},
				{
					ID:         "shell",
					Attachable: true,
					Image:      "registry.eminwux.com/busybox:latest",
					Command:    "sleep",
					Args:       []string{"3600"},
				},
				{
					ID:         "claude",
					Attachable: true,
					Image:      "registry.eminwux.com/busybox:latest",
					Command:    "sleep",
					Args:       []string{"3600"},
					Tty: &v1beta1.ContainerTty{
						Prompt: `claude> `,
					},
				},
			},
		},
		Status: v1beta1.CellStatus{State: v1beta1.CellStateReady},
	}
	fc := &fakeClient{
		getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
			return kukeonv1.GetCellResult{
				Cell:                existing,
				MetadataExists:      true,
				CgroupExists:        true,
				RootContainerExists: true,
			}, nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, attachableCellYAML), "-d", "--require-synced"})

	err := cmd.Execute()
	if err == nil {
		t.Fatal("Execute returned nil, want divergence error for tty change")
	}
	if !strings.Contains(err.Error(), `live cell "my-cell" spec differs from on-disk spec`) {
		t.Errorf("err=%q does not contain the diverging-spec phrase naming the cell + on-disk source", err)
	}
	if !strings.Contains(err.Error(), "kuke apply -f") {
		t.Errorf("err=%q does not refer the operator to `kuke apply -f`", err)
	}
	if !strings.Contains(err.Error(), `spec.containers["claude"].tty`) {
		t.Errorf("err=%q does not name the diverging tty field on the user container", err)
	}
	if !strings.Contains(err.Error(), "--require-synced") {
		t.Errorf("err=%q should mention --require-synced as the strict-mode trigger", err)
	}
	if fc.createCalls != 0 {
		t.Errorf("CreateCell calls=%d want 0 (must not mutate on divergence)", fc.createCalls)
	}
}

// TestRun_ExistingCell_DivergingContainerImage_Default_WarnsAndAttaches is
// the `-f` half of the #986 warn-and-attach default. The notice cites the
// on-disk spec source and the `kuke apply -f` pointer (no Config/Blueprint
// lineage on a bare -f cell) and the flow falls through into the Ready
// short-circuit. Pins the same divergence shape as the require-synced test
// above but asserts the opposite contract.
func TestRun_ExistingCell_DivergingContainerImage_Default_WarnsAndAttaches(t *testing.T) {
	t.Cleanup(viper.Reset)

	existing := v1beta1.CellDoc{
		Metadata: v1beta1.CellMetadata{Name: "my-cell"},
		Spec: v1beta1.CellSpec{
			RealmID: "my-realm",
			SpaceID: "my-space",
			StackID: "my-stack",
			Containers: []v1beta1.ContainerSpec{
				{
					ID:      "root",
					Root:    true,
					Image:   "registry.eminwux.com/busybox:latest",
					Command: "sleep",
					Args:    []string{"3600"},
				},
				{
					ID:      "work",
					Image:   "registry.eminwux.com/busybox:musl",
					Command: "sleep",
					Args:    []string{"3600"},
				},
			},
		},
		Status: v1beta1.CellStatus{State: v1beta1.CellStateReady},
	}
	fc := &fakeClient{
		getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
			return kukeonv1.GetCellResult{
				Cell:                     existing,
				MetadataExists:           true,
				CgroupExists:             true,
				RootContainerExists:      true,
				RootContainerTaskRunning: true,
			}, nil
		},
	}
	cmd, buf := newCmd(t, fc)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, validCellYAML), "-d"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute err=%v want nil (warn-and-attach is the default)", err)
	}
	output := buf.String()
	for _, want := range []string{
		`notice: cell "my-cell" is OutOfSync with on-disk spec`,
		`spec.containers["work"].image`,
		"attaching to current live state",
		"kuke apply -f",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("output missing substring %q:\n%s", want, output)
		}
	}
	if fc.createCalls != 0 || fc.startCalls != 0 {
		t.Errorf("CreateCell=%d StartCell=%d want both 0 (warn-and-attach is a no-op against the live cell)",
			fc.createCalls, fc.startCalls)
	}
}
