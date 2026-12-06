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
	"errors"
	"fmt"
	"strings"
	"testing"

	runcmd "github.com/eminwux/kukeon/cmd/kuke/run"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	sbshattach "github.com/eminwux/sbsh/pkg/attach"
	"github.com/spf13/viper"
)

func TestRun_RmFlag_SetsAutoDeleteOnSpec(t *testing.T) {
	// `kuke run -d --rm -f cell.yaml` must surface AutoDelete=true on
	// the CellDoc the daemon receives, in both attached and detached
	// modes. The daemon side (KukeonV1Service.CreateCell) reads that
	// bool to install the auto-delete watcher.
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, validCellYAML), "-d", "--rm"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !fc.createDoc.Spec.AutoDelete {
		t.Errorf("CreateCell received AutoDelete=false; --rm must set it true")
	}
}

func TestRun_NoRmFlag_LeavesAutoDeleteFalse(t *testing.T) {
	// Default is opt-in — without --rm, the daemon must not see AutoDelete
	// flipped on. Guards against accidental regression where the CLI
	// always sets the bool.
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, validCellYAML), "-d"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if fc.createDoc.Spec.AutoDelete {
		t.Errorf("CreateCell received AutoDelete=true without --rm; default must be false")
	}
}

func TestRun_RmFlag_FromYAMLAlreadySet_StillHonored(t *testing.T) {
	// A YAML manifest with `autoDelete: true` already in the spec must be
	// honored even without --rm — the spec is the declarative source of
	// truth and the CLI should not silently strip the bit.
	t.Cleanup(viper.Reset)

	const yamlWithAutoDelete = `apiVersion: v1beta1
kind: Cell
metadata:
  name: my-cell
spec:
  id: my-cell
  realmId: my-realm
  spaceId: my-space
  stackId: my-stack
  autoDelete: true
  containers:
    - id: root
      root: true
      image: registry.eminwux.com/busybox:latest
      command: sleep
      args:
        - "3600"
`
	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, yamlWithAutoDelete), "-d"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !fc.createDoc.Spec.AutoDelete {
		t.Errorf("CreateCell received AutoDelete=false; YAML autoDelete:true must survive when --rm is absent")
	}
}

func TestRun_RmAttach_KeepsCellAliveOnCleanDetach(t *testing.T) {
	// Issue #279: a clean ^]^] detach must NOT trigger the --rm
	// KillCell under the default attach mode. The operator may want
	// to re-attach later — same semantics as `kuke attach`. Only
	// workload-end signals (peer hangup, shell exit, controller
	// error) should fire cleanup.
	//
	// Inject attach.ErrDetached as the attach-loop result; that is
	// what sbsh v0.10.1 returns when the in-band detach keystroke
	// fires.
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
		connectFn: connectSuccessFn(),
		killCellFn: func(_ v1beta1.CellDoc) (kukeonv1.KillCellResult, error) {
			return kukeonv1.KillCellResult{Killed: true}, nil
		},
	}
	run := &runErrorCapture{
		err: fmt.Errorf("wrapped by harness: %w", sbshattach.ErrDetached),
	}
	cmd, _ := newCmdWithRunFn(t, fc, run.fn)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, attachableCellYAML), "--rm"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v (clean detach must surface as exit 0)", err)
	}
	if !fc.createDoc.Spec.AutoDelete {
		t.Errorf("CreateCell received AutoDelete=false; --rm must set it true even when clean detach skips KillCell")
	}
	if run.calls != 1 {
		t.Fatalf("attach loop calls=%d want 1", run.calls)
	}
	if fc.killCalls != 0 {
		t.Fatalf("KillCell calls=%d want 0 (clean detach must leave cell alive for re-attach)", fc.killCalls)
	}
}

func TestRun_RmAttach_KillsCellOnPeerClosed(t *testing.T) {
	// Issue #265: with --rm in the default attach mode and a
	// long-lived root (`sleep infinity`) peering an attachable
	// container, the root task never exits when the workload
	// terminates on the peer side, so the reconciler's auto-delete
	// trigger never fires. The CLI must call KillCell when the attach
	// loop returns peer-closed so the daemon's reconciler reaps the
	// cell on the next tick.
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
		connectFn: connectSuccessFn(),
		killCellFn: func(_ v1beta1.CellDoc) (kukeonv1.KillCellResult, error) {
			return kukeonv1.KillCellResult{Killed: true}, nil
		},
	}
	run := &runErrorCapture{
		err: fmt.Errorf("wrapped by harness: %w", sbshattach.ErrPeerClosed),
	}
	cmd, _ := newCmdWithRunFn(t, fc, run.fn)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, attachableCellYAML), "--rm"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v (peer-closed must surface as exit 0 — workload ended)", err)
	}
	if !fc.createDoc.Spec.AutoDelete {
		t.Errorf("CreateCell received AutoDelete=false; --rm must set it true")
	}
	if run.calls != 1 {
		t.Fatalf("attach loop calls=%d want 1", run.calls)
	}
	if fc.killCalls != 1 {
		t.Fatalf("KillCell calls=%d want 1 (peer-closed must trigger cleanup)", fc.killCalls)
	}
	if got := fc.killDoc.Metadata.Name; got != "my-cell" {
		t.Errorf("KillCell target=%q want my-cell", got)
	}
	if got := fc.killDoc.Spec.RealmID; got != "my-realm" {
		t.Errorf("KillCell realm=%q want my-realm", got)
	}
	// #1371: --rm deletes explicitly after the kill instead of relying on the
	// reconciler, whose auto-delete gate skips operator-interrupted cells.
	if fc.deleteCalls != 1 {
		t.Fatalf("DeleteCell calls=%d want 1 (--rm must delete after kill)", fc.deleteCalls)
	}
	if got := fc.deleteDoc.Metadata.Name; got != "my-cell" {
		t.Errorf("DeleteCell target=%q want my-cell", got)
	}
}

func TestRun_RmAttach_DeleteCellNotFound_Silent(t *testing.T) {
	// The reconciler may reap a cleanly-exited --rm cell between the CLI's
	// KillCell and DeleteCell; ErrCellNotFound on the delete is the expected
	// idempotent outcome and must not emit a warning (#1371).
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
		connectFn: connectSuccessFn(),
		killCellFn: func(_ v1beta1.CellDoc) (kukeonv1.KillCellResult, error) {
			return kukeonv1.KillCellResult{Killed: true}, nil
		},
		deleteCellFn: func(_ v1beta1.CellDoc) (kukeonv1.DeleteCellResult, error) {
			return kukeonv1.DeleteCellResult{}, errdefs.ErrCellNotFound
		},
	}
	run := &runCapture{err: fmt.Errorf("wrapped by harness: %w", sbshattach.ErrPeerClosed)}
	cmd, buf := newCmdWithRun(t, fc, run)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, attachableCellYAML), "--rm"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if fc.deleteCalls != 1 {
		t.Fatalf("DeleteCell calls=%d want 1", fc.deleteCalls)
	}
	if strings.Contains(buf.String(), "--rm cleanup") {
		t.Errorf("not-found delete must be silent, got stderr:\n%s", buf.String())
	}
}

func TestRun_RmAttach_DeleteCellFailureWarns(t *testing.T) {
	// A DeleteCell RPC failure after a successful kill is reported on stderr
	// but, like the kill leg, never becomes the run's exit error (#1371).
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
		connectFn: connectSuccessFn(),
		killCellFn: func(_ v1beta1.CellDoc) (kukeonv1.KillCellResult, error) {
			return kukeonv1.KillCellResult{Killed: true}, nil
		},
		deleteCellFn: func(_ v1beta1.CellDoc) (kukeonv1.DeleteCellResult, error) {
			return kukeonv1.DeleteCellResult{}, errors.New("daemon RPC: connection refused")
		},
	}
	run := &runCapture{err: fmt.Errorf("wrapped by harness: %w", sbshattach.ErrPeerClosed)}
	cmd, buf := newCmdWithRun(t, fc, run)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, attachableCellYAML), "--rm"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v (DeleteCell failure must not surface as a run error)", err)
	}
	if !strings.Contains(buf.String(), "--rm cleanup: failed to delete cell") {
		t.Errorf("expected stderr warning about DeleteCell failure, got:\n%s", buf.String())
	}
}

func TestRun_RmAttach_KillsCellEvenWhenAttachLoopErrors(t *testing.T) {
	// --rm is best-effort cleanup keyed on "the operator is done", which
	// is true regardless of whether the attach loop returned cleanly or
	// errored. KillCell must still fire so a peer-shell crash does not
	// leak the cell.
	t.Cleanup(viper.Reset)

	attachLoopErr := errors.New("control socket lost")
	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
		connectFn: connectSuccessFn(),
		killCellFn: func(_ v1beta1.CellDoc) (kukeonv1.KillCellResult, error) {
			return kukeonv1.KillCellResult{Killed: true}, nil
		},
	}
	run := &runErrorCapture{err: attachLoopErr}
	cmd, _ := newCmdWithRunFn(t, fc, run.fn)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, attachableCellYAML), "--rm"})

	if err := cmd.Execute(); !errors.Is(err, attachLoopErr) {
		t.Fatalf("Execute err=%v want attachLoopErr (must surface to caller)", err)
	}
	if fc.killCalls != 1 {
		t.Errorf("KillCell calls=%d want 1 (must fire even when attach loop errors)", fc.killCalls)
	}
}

func TestRun_RmAttach_KillCellFailureDoesNotMaskAttachExit(t *testing.T) {
	// On the workload-ended path (peer hangup / shell exit), a KillCell
	// RPC failure is logged to stderr but does not become the exit
	// error: --rm is documented best-effort and the daemon's reconciler
	// is the safety net for any orphaned cell. The attach loop result
	// dictates the run rc.
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
		connectFn: connectSuccessFn(),
		killCellFn: func(_ v1beta1.CellDoc) (kukeonv1.KillCellResult, error) {
			return kukeonv1.KillCellResult{}, errors.New("daemon RPC: connection refused")
		},
	}
	run := &runCapture{err: fmt.Errorf("wrapped by harness: %w", sbshattach.ErrPeerClosed)}
	cmd, buf := newCmdWithRun(t, fc, run)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, attachableCellYAML), "--rm"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v (KillCell failure on workload-end must not surface as a run error)", err)
	}
	if fc.killCalls != 1 {
		t.Fatalf("KillCell calls=%d want 1", fc.killCalls)
	}
	if !strings.Contains(buf.String(), "--rm cleanup: failed to kill cell") {
		t.Errorf("expected stderr warning about KillCell failure, got:\n%s", buf.String())
	}
	if fc.deleteCalls != 0 {
		t.Errorf("DeleteCell calls=%d want 0 (a failed kill must not escalate to delete)", fc.deleteCalls)
	}
}

func TestRun_RmAttach_KillCellNotFound_Silent(t *testing.T) {
	// If the daemon's reconciler raced ahead and already reaped the cell
	// (e.g. attach target was the root and exiting it triggered the
	// existing root-task path), KillCell returns ErrCellNotFound. That
	// is the expected idempotent outcome — no stderr noise. The attach
	// loop must report a workload-end exit (peer hangup) so KillCell
	// fires in the first place under the issue #279 semantics.
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
		connectFn: connectSuccessFn(),
		killCellFn: func(_ v1beta1.CellDoc) (kukeonv1.KillCellResult, error) {
			return kukeonv1.KillCellResult{}, errdefs.ErrCellNotFound
		},
	}
	run := &runCapture{err: fmt.Errorf("wrapped by harness: %w", sbshattach.ErrPeerClosed)}
	cmd, buf := newCmdWithRun(t, fc, run)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, attachableCellYAML), "--rm"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if strings.Contains(buf.String(), "--rm cleanup: failed to kill cell") {
		t.Errorf("ErrCellNotFound must be silent (idempotent), got stderr:\n%s", buf.String())
	}
}

func TestRun_RmDetach_DoesNotCallKillCell(t *testing.T) {
	// With -d/--detach, --rm preserves its original semantics: the
	// daemon's reconciler watches the root task and reaps when it
	// exits. The CLI must not pre-empt that path with a KillCell —
	// that would break `kuke run -d --rm -f cell.yaml` for a
	// long-running workload that the operator wants left running
	// until it exits on its own.
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
	}
	cmd, _ := newCmd(t, fc)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, validCellYAML), "-d", "--rm"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if fc.killCalls != 0 {
		t.Errorf("KillCell calls=%d want 0 (-d means the reconciler owns cleanup)", fc.killCalls)
	}
}

func TestRun_RmAttach_AlreadyReady_StillKillsCellOnPeerClosed(t *testing.T) {
	// Idempotent branch regression guard: re-running `kuke run --rm`
	// against an already-Ready cell with matching spec must still fire
	// KillCell when the attach loop reports workload-end (peer hangup
	// here). Otherwise a user with a dangling cell from a pre-fix
	// invocation cannot recover via --rm, reproducing the original
	// #265 symptom.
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
		connectFn: connectSuccessFn(),
		killCellFn: func(_ v1beta1.CellDoc) (kukeonv1.KillCellResult, error) {
			return kukeonv1.KillCellResult{Killed: true}, nil
		},
	}
	run := &runCapture{err: fmt.Errorf("wrapped by harness: %w", sbshattach.ErrPeerClosed)}
	cmd, _ := newCmdWithRun(t, fc, run)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, attachableCellYAML), "--rm"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if fc.createCalls != 0 {
		t.Errorf("CreateCell calls=%d want 0 (short-circuit on Ready)", fc.createCalls)
	}
	if run.calls != 1 {
		t.Fatalf("attach loop calls=%d want 1", run.calls)
	}
	if fc.killCalls != 1 {
		t.Fatalf("KillCell calls=%d want 1 (idempotent branch must also fire cleanup)", fc.killCalls)
	}
	if got := fc.killDoc.Metadata.Name; got != "my-cell" {
		t.Errorf("KillCell target=%q want my-cell", got)
	}
}

func TestRun_AttachNoRm_DoesNotCallKillCell(t *testing.T) {
	// Defensive guard: the default attach mode alone must not engage
	// cleanup. KillCell only fires when --rm is also set.
	t.Cleanup(viper.Reset)

	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
		connectFn: connectSuccessFn(),
	}
	run := &runCapture{}
	cmd, _ := newCmdWithRun(t, fc, run)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, attachableCellYAML)})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if fc.killCalls != 0 {
		t.Errorf("KillCell calls=%d want 0 (attach without --rm must not clean up)", fc.killCalls)
	}
}

func TestNewRunCmd_RmFlagRegistered(t *testing.T) {
	cmd := runcmd.NewRunCmd()
	rmFlag := cmd.Flags().Lookup("rm")
	if rmFlag == nil {
		t.Fatal("expected --rm flag")
	}
	if rmFlag.Value.Type() != "bool" {
		t.Errorf("--rm type=%q want bool", rmFlag.Value.Type())
	}
	if def := rmFlag.DefValue; def != "false" {
		t.Errorf("--rm default=%q want false", def)
	}
}
