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
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	runcmd "github.com/eminwux/kukeon/cmd/kuke/run"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	sbshattach "github.com/eminwux/sbsh/pkg/attach"
	"github.com/spf13/viper"
)

// pingTimeoutErr returns an error chain that mirrors sbsh's wrap shape
// from clientrunner/io.go's dialTerminalCtrlSocket — `fmt.Errorf("ping
// failed: %w", err)` with context.DeadlineExceeded in the chain — so
// the runWithPingRetry classifier sees the same surface real sbsh
// returns when its 3 s ping window fires before kuketty's Serve()
// accept loop has come up (#926).
func pingTimeoutErr() error {
	return fmt.Errorf("ping failed: %w", context.DeadlineExceeded)
}

// TestRun_Attach_PingDeadline_RetriesWithinBudget pins the
// readiness-handshake guarantee from #926: when the first call into
// the in-process attach loop fails with sbsh's "ping failed: context
// deadline exceeded" (i.e. kuketty has bound the control socket but
// not yet entered Serve()'s Accept loop), runWithPingRetry must retry
// instead of surfacing the timeout to the operator. Pre-fix this test
// fails: the original runAttachLoop called run() exactly once and
// returned the ping-timeout straight through to ClassifyAttachExit.
func TestRun_Attach_PingDeadline_RetriesWithinBudget(t *testing.T) {
	t.Cleanup(viper.Reset)

	// Tight budget keeps the test cheap on the budget-exhausted negative
	// path covered by the sibling test below; the retry path here only
	// needs one retry inside the budget so the production 10s default
	// would also pass — overridden for symmetry with the negative test.
	restore := runcmd.SetAttachPingRetryForTest(500*time.Millisecond, 10*time.Millisecond)
	t.Cleanup(restore)

	var calls int
	var mu sync.Mutex
	runFn := runcmd.RunFn(func(_ context.Context, _ sbshattach.Options) error {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if calls == 1 {
			return pingTimeoutErr()
		}
		return nil
	})

	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
		connectFn: connectSuccessFn(),
	}
	cmd, _ := newCmdWithRunFn(t, fc, runFn)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, attachableCellYAML)})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v (want nil — retry must absorb the ping-timeout)", err)
	}
	if fc.connectCalls != 2 {
		t.Errorf(
			"ConnectContainerTerminal calls=%d, want 2 (one preflight per attempt)",
			fc.connectCalls,
		)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != 2 {
		t.Errorf("attach loop calls=%d, want 2 (one ping-timeout, one success)", calls)
	}
}

// TestRun_Attach_PingDeadline_BudgetExhausted_WrapsSentinel pins the
// budget-exhausted surface: when sbsh keeps firing ping-deadline past
// the configured budget, runWithPingRetry must surface the timeout
// class via errdefs.ErrAttachPingTimeout so callers can errors.Is the
// readiness-handshake failure without string-matching sbsh's wrap.
func TestRun_Attach_PingDeadline_BudgetExhausted_WrapsSentinel(t *testing.T) {
	t.Cleanup(viper.Reset)

	restore := runcmd.SetAttachPingRetryForTest(50*time.Millisecond, 10*time.Millisecond)
	t.Cleanup(restore)

	var calls int
	var mu sync.Mutex
	runFn := runcmd.RunFn(func(_ context.Context, _ sbshattach.Options) error {
		mu.Lock()
		defer mu.Unlock()
		calls++
		return pingTimeoutErr()
	})

	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
		connectFn: connectSuccessFn(),
	}
	cmd, _ := newCmdWithRunFn(t, fc, runFn)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, attachableCellYAML)})

	err := cmd.Execute()
	if !errors.Is(err, errdefs.ErrAttachPingTimeout) {
		t.Fatalf("err=%v, want chain to include errdefs.ErrAttachPingTimeout", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf(
			"err=%v, want chain to preserve context.DeadlineExceeded so operators can still see the underlying cause",
			err,
		)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls < 2 {
		t.Errorf("attach loop calls=%d, want >= 2 (at least one retry before budget exhaustion)", calls)
	}
}

// TestRun_Attach_NonPingError_DoesNotRetry pins the negative side of
// the classifier: an error that is not a context-deadline-exceeded
// class (e.g. a generic controller failure) must NOT trigger retry,
// otherwise the retry loop would mask real failures behind a 10 s
// budget on every kuke run.
func TestRun_Attach_NonPingError_DoesNotRetry(t *testing.T) {
	t.Cleanup(viper.Reset)

	restore := runcmd.SetAttachPingRetryForTest(500*time.Millisecond, 10*time.Millisecond)
	t.Cleanup(restore)

	sentinel := errors.New("controller-level failure (not a ping timeout)")
	var calls int
	var mu sync.Mutex
	runFn := runcmd.RunFn(func(_ context.Context, _ sbshattach.Options) error {
		mu.Lock()
		defer mu.Unlock()
		calls++
		return sentinel
	})

	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
		connectFn: connectSuccessFn(),
	}
	cmd, _ := newCmdWithRunFn(t, fc, runFn)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, attachableCellYAML)})

	err := cmd.Execute()
	if !errors.Is(err, sentinel) {
		t.Fatalf("err=%v, want chain to include the injected non-ping sentinel", err)
	}
	if errors.Is(err, errdefs.ErrAttachPingTimeout) {
		t.Errorf("err=%v, must NOT be wrapped with ErrAttachPingTimeout — non-ping errors are not the retry class", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != 1 {
		t.Errorf("attach loop calls=%d, want 1 (non-ping errors must not retry)", calls)
	}
}

// daemonDialErr returns the error a kukeond-side control-socket dial
// failure reaches `kuke run` with (#1535): the daemon classifies the errno
// against the socket it can see, and the sentinel crosses the wire as an
// APIError Kind, so the client gets a chain that unwraps to the sentinel and
// names the errno only in its message.
func daemonDialErr(kind, errno string) error {
	return kukeonv1.FromAPIError(&kukeonv1.APIError{
		Kind:    kind,
		Message: "attach: dial /opt/kukeon/s/abc: connect: " + errno,
	})
}

// failingConnect returns a connectFn that refuses the first n preflights
// with err and accepts the rest.
func failingConnect(n int, err error) func(v1beta1.ContainerDoc) error {
	var calls int
	var mu sync.Mutex
	return func(v1beta1.ContainerDoc) error {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if n < 0 || calls <= n {
			return err
		}
		return nil
	}
}

// countingRun is an attach loop that succeeds and counts its calls.
func countingRun(calls *int, mu *sync.Mutex) runcmd.RunFn {
	return runcmd.RunFn(func(_ context.Context, _ sbshattach.Options) error {
		mu.Lock()
		defer mu.Unlock()
		*calls++
		return nil
	})
}

// TestRun_Attach_StaleSocket_EACCES_RetriesWithinBudget pins the
// stale-socket guarantee from #933 on the daemon-passed route: when
// kukeond's dial hits EACCES on a socket that is not on disk (the pre-fix
// stale inode is gone, the replacement not yet bound), it reports
// ErrAttachStaleSocket and runWithPingRetry must retry instead of
// surfacing it to the operator.
func TestRun_Attach_StaleSocket_EACCES_RetriesWithinBudget(t *testing.T) {
	t.Cleanup(viper.Reset)

	restore := runcmd.SetAttachPingRetryForTest(500*time.Millisecond, 10*time.Millisecond)
	t.Cleanup(restore)

	var calls int
	var mu sync.Mutex
	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
		connectFn: failingConnect(1, daemonDialErr("AttachStaleSocket", "permission denied")),
	}
	cmd, _ := newCmdWithRunFn(t, fc, countingRun(&calls, &mu))
	cmd.SetArgs([]string{"-f", writeTempYAML(t, attachableCellYAML)})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v (want nil — retry must absorb the stale-socket class)", err)
	}
	if fc.connectCalls != 2 {
		t.Errorf("ConnectContainerTerminal calls=%d, want 2 (one stale, one success)", fc.connectCalls)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != 1 {
		t.Errorf("attach loop calls=%d, want 1 (only the attempt whose preflight connected)", calls)
	}
}

// TestRun_Attach_StaleSocket_EACCES_BudgetExhausted_WrapsSentinel pins
// the budget-exhausted surface for the stale-socket class: when kukeond
// keeps reporting the socket stale past the budget, runWithPingRetry must
// surface errdefs.ErrAttachStaleSocket (once — no stutter) with the
// daemon's message naming the underlying errno (#933).
func TestRun_Attach_StaleSocket_EACCES_BudgetExhausted_WrapsSentinel(t *testing.T) {
	t.Cleanup(viper.Reset)

	restore := runcmd.SetAttachPingRetryForTest(50*time.Millisecond, 10*time.Millisecond)
	t.Cleanup(restore)

	var calls int
	var mu sync.Mutex
	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
		connectFn: failingConnect(-1, daemonDialErr("AttachStaleSocket", "permission denied")),
	}
	cmd, _ := newCmdWithRunFn(t, fc, countingRun(&calls, &mu))
	cmd.SetArgs([]string{"-f", writeTempYAML(t, attachableCellYAML)})

	err := cmd.Execute()
	if !errors.Is(err, errdefs.ErrAttachStaleSocket) {
		t.Fatalf("err=%v, want chain to include errdefs.ErrAttachStaleSocket", err)
	}
	if !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("err=%q, want the daemon's message naming the underlying errno", err)
	}
	if errors.Is(err, errdefs.ErrAttachPingTimeout) {
		t.Errorf(
			"err=%v, must NOT be wrapped with ErrAttachPingTimeout — EACCES is the stale-socket class, not ping-timeout",
			err,
		)
	}
	if fc.connectCalls < 2 {
		t.Errorf("ConnectContainerTerminal calls=%d, want >= 2 (at least one retry before budget exhaustion)",
			fc.connectCalls)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != 0 {
		t.Errorf("attach loop calls=%d, want 0 (no preflight connected)", calls)
	}
}

// TestRun_Attach_StaleSocket_ENOENT_RetriesWithinBudget pins the
// defense-in-depth ENOENT retry: the sub-millisecond gap between
// kuketty's os.Remove of the stale inode and its listenUnixWithMode
// bind(2) on the replacement surfaces from kukeond's dial as ENOENT,
// reported as ErrAttachStaleSocket, and runWithPingRetry must absorb that
// window the same way it absorbs the EACCES one (#933).
func TestRun_Attach_StaleSocket_ENOENT_RetriesWithinBudget(t *testing.T) {
	t.Cleanup(viper.Reset)

	restore := runcmd.SetAttachPingRetryForTest(500*time.Millisecond, 10*time.Millisecond)
	t.Cleanup(restore)

	var calls int
	var mu sync.Mutex
	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
		connectFn: failingConnect(1, daemonDialErr("AttachStaleSocket", "no such file or directory")),
	}
	cmd, _ := newCmdWithRunFn(t, fc, countingRun(&calls, &mu))
	cmd.SetArgs([]string{"-f", writeTempYAML(t, attachableCellYAML)})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v (want nil — retry must absorb the stale-socket ENOENT)", err)
	}
	if fc.connectCalls != 2 {
		t.Errorf("ConnectContainerTerminal calls=%d, want 2 (one ENOENT, one success)", fc.connectCalls)
	}
}

// TestRun_Attach_StaleSocket_InLoopDial_Retries pins that the class is
// recognised from the attach loop's own dials too, not only the preflight:
// sbsh wraps a Dial error as "ping failed: %w", and the typed sentinel must
// survive that wrap.
func TestRun_Attach_StaleSocket_InLoopDial_Retries(t *testing.T) {
	t.Cleanup(viper.Reset)

	restore := runcmd.SetAttachPingRetryForTest(500*time.Millisecond, 10*time.Millisecond)
	t.Cleanup(restore)

	var calls int
	runFn := runcmd.RunFn(func(_ context.Context, _ sbshattach.Options) error {
		calls++
		if calls == 1 {
			return fmt.Errorf("ping failed: %w", daemonDialErr("AttachStaleSocket", "no such file or directory"))
		}
		return nil
	})
	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
		connectFn: connectSuccessFn(),
	}
	cmd, _ := newCmdWithRunFn(t, fc, runFn)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, attachableCellYAML)})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v (want nil — retry must absorb the in-loop stale-socket dial)", err)
	}
	if calls != 2 {
		t.Errorf("attach loop calls=%d, want 2", calls)
	}
}

// TestRun_Attach_PermissionDenied_PresentSocket_FailsFast pins the
// #1170 split on the daemon-passed route: when kukeond's dial gets EACCES
// against a control socket that is present on disk (a live listener with
// the wrong mode), it reports ErrAttachPermissionDenied and
// runWithPingRetry must fail fast on the first attempt instead of retrying
// for the full budget.
func TestRun_Attach_PermissionDenied_PresentSocket_FailsFast(t *testing.T) {
	t.Cleanup(viper.Reset)

	// A generous budget proves the fail-fast path does not depend on the
	// budget elapsing: if the classifier wrongly retried, the test would
	// either spin to >1 call or hang well past its own runtime.
	restore := runcmd.SetAttachPingRetryForTest(10*time.Second, 10*time.Millisecond)
	t.Cleanup(restore)

	var calls int
	var mu sync.Mutex
	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
		connectFn: failingConnect(-1, daemonDialErr("AttachPermissionDenied", "permission denied")),
	}
	cmd, _ := newCmdWithRunFn(t, fc, countingRun(&calls, &mu))
	cmd.SetArgs([]string{"-f", writeTempYAML(t, attachableCellYAML)})

	err := cmd.Execute()
	if !errors.Is(err, errdefs.ErrAttachPermissionDenied) {
		t.Fatalf("err=%v, want chain to include errdefs.ErrAttachPermissionDenied", err)
	}
	if errors.Is(err, errdefs.ErrAttachStaleSocket) {
		t.Errorf(
			"err=%v, must NOT be wrapped with ErrAttachStaleSocket — a present-socket EACCES is permanent, not the stale-socket race",
			err,
		)
	}
	if fc.connectCalls != 1 {
		t.Errorf("ConnectContainerTerminal calls=%d, want 1 (permanent EACCES must fail fast, no retry)",
			fc.connectCalls)
	}
}

// TestRun_Attach_OlderDaemon_PresentSocketEACCES_FailsFast pins the
// pre-#1535 classification on the version-skew fallback: against a kukeond
// without ConnectContainerTerminal, kuke dials AttachContainer's
// HostSocketPath itself, so a raw EACCES against a socket present on disk
// must still fail fast as ErrAttachPermissionDenied.
func TestRun_Attach_OlderDaemon_PresentSocketEACCES_FailsFast(t *testing.T) {
	t.Cleanup(viper.Reset)

	restore := runcmd.SetAttachPingRetryForTest(10*time.Second, 10*time.Millisecond)
	t.Cleanup(restore)

	// A real on-disk path so attachBootRaceSentinel's stat(2) sees the
	// socket as present and classifies the EACCES as permanent.
	presentSocket := filepath.Join(t.TempDir(), "tty.socket")
	if err := os.WriteFile(presentSocket, nil, 0o600); err != nil {
		t.Fatalf("seed present socket: %v", err)
	}

	var calls int
	var gotPath string
	runFn := runcmd.RunFn(func(_ context.Context, opts sbshattach.Options) error {
		calls++
		gotPath = opts.SocketPath
		return fmt.Errorf("ping failed: dial unix %s: connect: %w", presentSocket, syscall.EACCES)
	})

	fc := &fakeClient{
		createCellFn: func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
			return successCreateResult(doc), nil
		},
		connectFn: failingConnect(-1,
			fmt.Errorf("%w: KukeonV1.ConnectContainerTerminal", errdefs.ErrDaemonMethodUnsupported)),
		attachContainerFn: func(_ v1beta1.ContainerDoc) (kukeonv1.AttachContainerResult, error) {
			return kukeonv1.AttachContainerResult{HostSocketPath: presentSocket}, nil
		},
	}
	cmd, _ := newCmdWithRunFn(t, fc, runFn)
	cmd.SetArgs([]string{"-f", writeTempYAML(t, attachableCellYAML)})

	err := cmd.Execute()
	if !errors.Is(err, errdefs.ErrAttachPermissionDenied) {
		t.Fatalf("err=%v, want chain to include errdefs.ErrAttachPermissionDenied", err)
	}
	if !errors.Is(err, syscall.EACCES) {
		t.Errorf("err=%v, want chain to preserve syscall.EACCES on the path-dial fallback", err)
	}
	if gotPath != presentSocket {
		t.Errorf("fallback SocketPath=%q, want %q", gotPath, presentSocket)
	}
	if calls != 1 {
		t.Errorf("attach loop calls=%d, want 1 (permanent EACCES must fail fast, no retry)", calls)
	}
}
