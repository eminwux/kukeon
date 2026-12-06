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

// Package daemon implements the kukeond process: it owns a controller.Exec,
// exposes the kukeonv1 API over a unix socket using net/rpc + jsonrpc, and
// manages its own lifecycle (listener, PID file, graceful shutdown).
package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/rpc"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/eminwux/kukeon/internal/client/local"
	"github.com/eminwux/kukeon/internal/consts"
	"github.com/eminwux/kukeon/internal/controller"
	"github.com/eminwux/kukeon/internal/firewall"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

// Options configures a Server.
type Options struct {
	// SocketPath is the unix socket path the daemon listens on.
	SocketPath string
	// SocketMode is the file mode applied to the socket after creation.
	SocketMode os.FileMode
	// SocketGID, when non-zero, is the group the listener socket is chowned
	// to (uid stays root) so non-root members of that group can dial the
	// daemon. Set by `kuke init` to the kukeon GID. Each Serve re-applies
	// this so a daemon restart does not lose group access.
	SocketGID int
	// PIDFile, when non-empty, is written on Serve and removed on Stop.
	PIDFile string
	// ReconcileInterval is the period of the background cell-reconciliation
	// loop. Zero or negative disables the loop — useful for tests and for
	// operators who explicitly opt out via `--reconcile-interval 0`.
	ReconcileInterval time.Duration
	// Controller is forwarded to controller.NewControllerExec.
	Controller controller.Options
}

// Server hosts the kukeonv1 API over JSON-RPC on a unix socket.
type Server struct {
	ctx    context.Context
	logger *slog.Logger
	opts   Options

	core *local.Client
	// api is the Client each connection's service serves: core, except in
	// tests that exercise the connection handling with a fake.
	api kukeonv1.Client
	// hostCheckDir is where the same-host check writes its challenges: the
	// socket's directory, set by Serve.
	hostCheckDir string
	// inflight counts the requests read and not yet answered, so Stop can
	// let them finish before it closes the controller.
	inflight sync.WaitGroup

	// reconcileFn is the per-tick callable for the cell-reconciliation loop.
	// Defaults to core.ReconcileCells; tests in the daemon package overwrite
	// it before Serve so they exercise the ticker without a real controller.
	reconcileFn func() (controller.ReconcileResult, error)

	// spaceNetReconcileFn is the per-tick callable for the Space network
	// reconciliation pass (#1074): it re-asserts each space's CNI
	// conflist/bridge + egress policy from space.Spec.Network. Defaults to
	// core.ReconcileSpaceNetworks; tests overwrite it before Serve so they
	// exercise the ticker without a real controller.
	spaceNetReconcileFn func() (controller.SpaceNetReconcileResult, error)

	// forwardAdmissionFn re-asserts the host FORWARD admission chain on Serve
	// startup and on every reconcile tick (folded into the Space network pass,
	// #1074). Defaults to reassertForwardAdmission; tests overwrite it before
	// Serve so they exercise the hook without touching iptables.
	forwardAdmissionFn func() error

	// scheduleFn is the per-pass callable of the CellConfig scheduler (#1503):
	// it fires every Config whose spec.schedule has come due since the
	// previous pass. Defaults to core.RunSchedules; tests overwrite it before
	// Serve. scheduleInterval is the period of the scheduler's own timer —
	// one minute, the precision of a schedule; tests shorten it.
	scheduleFn       func(prev, now time.Time) (controller.ScheduleResult, error)
	scheduleInterval time.Duration

	// stopCh is closed by Stop to terminate the reconcile and schedule loops
	// independently of s.ctx; loopWG lets Stop block until both exit, so
	// core.Close never races an in-flight pass.
	stopCh chan struct{}
	loopWG sync.WaitGroup

	mu       sync.Mutex
	listener net.Listener
	closed   bool
}

// NewServer constructs a Server. It does not open the listener; call Serve.
func NewServer(ctx context.Context, logger *slog.Logger, opts Options) *Server {
	if opts.SocketMode == 0 {
		opts.SocketMode = 0o600
	}
	core := local.New(ctx, logger, opts.Controller)
	srv := &Server{
		ctx:    ctx,
		logger: logger,
		opts:   opts,
		core:   core,
		api:    core,
		stopCh: make(chan struct{}),
	}
	srv.reconcileFn = srv.core.ReconcileCells
	srv.spaceNetReconcileFn = srv.core.ReconcileSpaceNetworks
	srv.forwardAdmissionFn = srv.reassertForwardAdmission
	srv.scheduleFn = srv.core.RunSchedules
	srv.scheduleInterval = scheduleInterval
	return srv
}

// Serve opens the listener and accepts connections until Stop is called or
// the context is cancelled. Returns nil on graceful shutdown.
func (s *Server) Serve() error {
	if err := s.prepareSocketDir(); err != nil {
		return err
	}
	if err := s.removeStaleSocket(); err != nil {
		return err
	}

	listener, err := net.Listen("unix", s.opts.SocketPath)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", s.opts.SocketPath, err)
	}
	if s.opts.SocketGID > 0 {
		if chownErr := os.Chown(s.opts.SocketPath, 0, s.opts.SocketGID); chownErr != nil {
			s.logger.WarnContext(s.ctx,
				"chown socket to kukeon group failed; non-root operators will need sudo",
				"socket", s.opts.SocketPath,
				"gid", s.opts.SocketGID,
				"error", chownErr,
			)
		}
	}
	if err := os.Chmod(s.opts.SocketPath, s.opts.SocketMode); err != nil {
		_ = listener.Close()
		return fmt.Errorf("chmod socket: %w", err)
	}

	s.mu.Lock()
	s.listener = listener
	s.mu.Unlock()

	s.publishSharedSocket()

	if err := s.writePIDFile(); err != nil {
		_ = listener.Close()
		return err
	}

	// Each connection registers its own service (serveConn); registering one
	// here first surfaces a malformed service before the socket serves.
	s.hostCheckDir = filepath.Dir(s.opts.SocketPath)
	probe := NewKukeonV1Service(s.ctx, s.logger, s.api)
	if regErr := rpc.NewServer().RegisterName(kukeonv1.ServiceName, probe); regErr != nil {
		_ = listener.Close()
		return fmt.Errorf("register rpc service: %w", regErr)
	}

	s.logger.InfoContext(s.ctx, "kukeond listening", "socket", s.opts.SocketPath)
	// Re-assert the full host network desired-state once before the loop
	// begins (#1074) so a reboot — which flushes iptables and strips the
	// KUKEON-FORWARD/KUKEON-EGRESS chains — heals immediately rather than on
	// the first tick. This folds in the FORWARD admission re-assert that
	// previously ran standalone here and adds the per-space CNI/egress
	// re-assert. Best-effort throughout: a flushed/unavailable chain or a
	// single bad space must not block the daemon from serving.
	s.runSpaceNetworkReconcileOnce()
	s.startReconcileLoop()
	s.startScheduleLoop()
	s.acceptLoop(listener)
	return nil
}

// scheduleInterval is the period of the CellConfig scheduler's timer. A
// schedule has one-minute precision, so the scheduler wakes once a minute, on
// the minute.
const scheduleInterval = time.Minute

// scheduleTickSlack is added to the wait for the next minute boundary so a
// timer that fires a hair early on the wall clock does not find the minute's
// fire times still in the future and leave them for the following pass.
const scheduleTickSlack = 50 * time.Millisecond

// startScheduleLoop spawns the CellConfig scheduler (#1503). It runs on its
// own timer and is deliberately not gated on ReconcileInterval: an operator
// who turns the reconcile loop off with `--reconcile-interval 0` still gets
// their scheduled Configs fired. Lifetime matches the reconcile loop's —
// s.ctx or Stop ends it.
func (s *Server) startScheduleLoop() {
	if !s.beginLoop() {
		return
	}
	s.logger.InfoContext(s.ctx, "starting schedule loop", "interval", s.scheduleInterval)
	go s.runScheduleLoop()
}

// beginLoop registers one background loop with loopWG. It reports false
// once Stop has begun, so no loop starts against a controller Stop is
// closing. Taking s.mu orders every Add before Stop's Wait.
func (s *Server) beginLoop() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.loopWG.Add(1)
	return true
}

func (s *Server) runScheduleLoop() {
	defer s.loopWG.Done()

	// The first pass runs at once: it is the one that sees the fires missed
	// while the daemon was down (prev is the zero time) and that gives a
	// freshly applied schedule its nextScheduleTime. Every later pass runs on
	// the minute.
	var prev time.Time
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-s.ctx.Done():
			s.logger.InfoContext(s.ctx, "schedule loop stopped")
			return
		case <-s.stopCh:
			s.logger.InfoContext(s.ctx, "schedule loop stopped")
			return
		case <-timer.C:
		}
		now := time.Now()
		s.runScheduleOnce(prev, now)
		prev = now
		timer.Reset(untilNextScheduleTick(time.Now(), s.scheduleInterval))
	}
}

// untilNextScheduleTick returns how long to wait from now until just past the
// next whole multiple of interval on the wall clock.
func untilNextScheduleTick(now time.Time, interval time.Duration) time.Duration {
	return now.Truncate(interval).Add(interval).Sub(now) + scheduleTickSlack
}

// runScheduleOnce runs one scheduler pass, panic-guarded like runReconcileOnce
// so nothing a Config does can take the loop or the daemon down. A pass that
// did nothing logs at debug — it happens every minute — and one that fired,
// skipped or failed something logs at info or warn.
func (s *Server) runScheduleOnce(prev, now time.Time) {
	defer func() {
		if r := recover(); r != nil {
			s.logger.ErrorContext(s.ctx, "schedule pass panicked; loop continues", "panic", r)
		}
	}()
	res, err := s.scheduleFn(prev, now)
	attrs := []any{
		"scheduled", res.Scheduled,
		"fired", res.Fired,
		"skipped", res.Skipped,
		"failed", res.Failed,
	}
	switch {
	case err != nil:
		s.logger.ErrorContext(s.ctx, "schedule pass failed", append(attrs, "error", err, "errors", res.Errors)...)
	case len(res.Errors) > 0:
		s.logger.WarnContext(s.ctx, "schedule pass completed with errors", append(attrs, "errors", res.Errors)...)
	case res.Fired > 0 || res.Skipped > 0:
		s.logger.InfoContext(s.ctx, "schedule pass ok", attrs...)
	default:
		s.logger.DebugContext(s.ctx, "schedule pass ok", attrs...)
	}
}

// reassertForwardAdmission re-installs the KUKEON-FORWARD admission chain and
// its FORWARD jump on daemon startup so a host reboot — which flushes the
// kernel's iptables and strips the chain installed by `kuke init` — self-heals
// without a re-run of init. Without it, cells on a host whose FORWARD default
// policy is DROP (e.g. when Docker is installed) lose egress after a reboot:
// in-cell DNS times out, kuketty's boot stalls past the attach deadline, and
// `kuke run` fails with "attach ping timed out".
//
// Idempotent — every install step does -C before -I/-A, so on a healthy host
// this produces no rule churn. Best-effort: a missing iptables binary is a
// WARN-and-skip (the host owner opted out of kukeon-managed admission), and a
// transient iptables error is surfaced to the caller, which logs and continues
// rather than aborting Serve. Per-space egress re-assertion and Docker-churn
// ordering are out of scope here and tracked in #953.
func (s *Server) reassertForwardAdmission() error {
	if !firewall.IsIptablesAvailable() {
		s.logger.WarnContext(s.ctx,
			"iptables not found on PATH; skipping forward admission re-assert — "+
				"kukeon-bridge traffic may be blocked if FORWARD default policy is DROP",
			"chain", firewall.ForwardChainName)
		return nil
	}
	if err := firewall.NewInstaller(s.logger).Install(s.ctx); err != nil {
		return fmt.Errorf("re-assert forward admission chain: %w", err)
	}
	s.logger.InfoContext(s.ctx, "re-asserted forward admission chain on startup",
		"chain", firewall.ForwardChainName)
	return nil
}

// startReconcileLoop spawns the background cell-reconciliation ticker when
// ReconcileInterval > 0. Lifetime is bound to s.ctx — daemon shutdown stops
// the loop. Errors during a pass are logged and the loop continues. One log
// line per pass: brief on success, detailed on failure (per #161 AC).
func (s *Server) startReconcileLoop() {
	if s.opts.ReconcileInterval <= 0 {
		s.logger.InfoContext(s.ctx, "reconcile loop disabled",
			"interval", s.opts.ReconcileInterval)
		return
	}
	if !s.beginLoop() {
		return
	}
	s.logger.InfoContext(s.ctx, "starting reconcile loop",
		"interval", s.opts.ReconcileInterval)
	go s.runReconcileLoop(s.opts.ReconcileInterval)
}

func (s *Server) runReconcileLoop(interval time.Duration) {
	defer s.loopWG.Done()

	// Run one pass immediately, before the first ticker tick, so a freshly
	// started daemon converges every cell's persisted Status to live
	// containerd reality at once instead of serving the pre-restart snapshot
	// for up to a full interval. The headline case is a host restart that
	// dropped containerd's tasks/records (#671): the on-disk metadata still
	// reads Ready and lists containers that no longer exist, so without this
	// eager pass `kuke get cell` shows stale state and AutoDelete cleanup of
	// now-phantom cells is delayed until the first tick. Gated on the same
	// shutdown signals as the loop so a daemon cancelled before the loop
	// starts does not run a pass.
	select {
	case <-s.ctx.Done():
		s.logger.InfoContext(s.ctx, "reconcile loop stopped")
		return
	case <-s.stopCh:
		s.logger.InfoContext(s.ctx, "reconcile loop stopped")
		return
	default:
		s.runReconcileOnce()
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			s.logger.InfoContext(s.ctx, "reconcile loop stopped")
			return
		case <-s.stopCh:
			s.logger.InfoContext(s.ctx, "reconcile loop stopped")
			return
		case <-ticker.C:
			s.runReconcileOnce()
			s.runSpaceNetworkReconcileOnce()
		}
	}
}

func (s *Server) runReconcileOnce() {
	defer func() {
		if r := recover(); r != nil {
			s.logger.ErrorContext(s.ctx, "reconcile pass panicked; loop continues",
				"panic", r)
		}
	}()
	res, err := s.reconcileFn()
	switch {
	case err != nil:
		s.logger.ErrorContext(s.ctx, "reconcile pass failed",
			"error", err,
			"cells_scanned", res.CellsScanned,
			"cells_updated", res.CellsUpdated,
			"cells_deleted", res.CellsDeleted,
			"cells_errored", res.CellsErrored,
			"parents_updated", res.ParentsUpdated,
			"parents_errored", res.ParentsErrored,
			"errors", res.Errors)
	case len(res.Errors) > 0:
		s.logger.WarnContext(s.ctx, "reconcile pass completed with errors",
			"cells_scanned", res.CellsScanned,
			"cells_updated", res.CellsUpdated,
			"cells_deleted", res.CellsDeleted,
			"cells_errored", res.CellsErrored,
			"parents_updated", res.ParentsUpdated,
			"parents_errored", res.ParentsErrored,
			"errors", res.Errors)
	default:
		s.logger.InfoContext(s.ctx, "reconcile ok",
			"cells_scanned", res.CellsScanned,
			"cells_updated", res.CellsUpdated,
			"cells_deleted", res.CellsDeleted,
			"parents_updated", res.ParentsUpdated)
	}
}

// runSpaceNetworkReconcileOnce re-asserts the host's network desired-state in
// one pass (#1074): the global KUKEON-FORWARD admission chain (idempotent;
// its k-+ iface match covers every kukeon bridge, so one re-assert per pass
// suffices for all spaces) followed by the per-Space CNI conflist/bridge +
// egress policy from space.Spec.Network. All underlying ops are idempotent,
// so a healthy host sees no rule churn. Best-effort and panic-guarded like
// runReconcileOnce: a failed FORWARD re-assert or a single bad space is
// logged and the pass continues — nothing here may wedge the loop or take
// the daemon down. Called once on Serve startup before the loop and on every
// ticker tick.
func (s *Server) runSpaceNetworkReconcileOnce() {
	defer func() {
		if r := recover(); r != nil {
			s.logger.ErrorContext(s.ctx,
				"space network reconcile pass panicked; loop continues",
				"panic", r)
		}
	}()

	if err := s.forwardAdmissionFn(); err != nil {
		// Best-effort: a flushed/unavailable FORWARD admission chain must
		// not block the per-space pass or the daemon. The next tick (or a
		// reboot) self-heals here.
		s.logger.WarnContext(s.ctx,
			"forward admission re-assert failed; continuing",
			"error", err)
	}

	res, err := s.spaceNetReconcileFn()
	switch {
	case err != nil:
		s.logger.ErrorContext(s.ctx, "space network reconcile pass failed",
			"error", err,
			"spaces_scanned", res.SpacesScanned,
			"spaces_errored", res.SpacesErrored,
			"errors", res.Errors)
	case len(res.Errors) > 0:
		s.logger.WarnContext(s.ctx, "space network reconcile pass completed with errors",
			"spaces_scanned", res.SpacesScanned,
			"spaces_errored", res.SpacesErrored,
			"errors", res.Errors)
	default:
		s.logger.InfoContext(s.ctx, "space network reconcile ok",
			"spaces_scanned", res.SpacesScanned)
	}
}

// Bounds of the wait after a failed Accept, the ones net/http uses: a
// persistent error such as EMFILE would otherwise spin a CPU and flood the
// log (issue #1979).
const (
	acceptRetryMin = 5 * time.Millisecond
	acceptRetryMax = time.Second
)

func (s *Server) acceptLoop(listener net.Listener) {
	var retry time.Duration
	for {
		conn, err := listener.Accept()
		if err != nil {
			s.mu.Lock()
			closed := s.closed
			s.mu.Unlock()
			if closed || errors.Is(err, net.ErrClosed) {
				return
			}
			if s.ctx.Err() != nil {
				return
			}
			retry = min(max(retry+retry, acceptRetryMin), acceptRetryMax)
			s.logger.WarnContext(s.ctx, "accept error", "error", err, "retry_in", retry)
			select {
			case <-s.ctx.Done():
				return
			case <-time.After(retry):
			}
			continue
		}
		retry = 0
		// The fd-aware codec is wire-identical to jsonrpc; it only adds
		// SCM_RIGHTS to ConnectContainerTerminal replies.
		go s.serveConn(conn)
	}
}

// Stop closes the listener, releases the controller, and removes the socket
// and PID file. Safe to call multiple times.
func (s *Server) Stop() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	listener := s.listener
	s.listener = nil
	s.mu.Unlock()

	// Signal the reconcile loop to exit and wait for any in-flight pass to
	// return before tearing down the controller — otherwise a tick already
	// inside reconcileFn would race s.core.Close.
	close(s.stopCh)
	s.loopWG.Wait()

	var firstErr error
	if listener != nil {
		if err := listener.Close(); err != nil {
			firstErr = err
		}
	}
	// Let the requests in flight answer before the controller closes under
	// them. A request that outlasts the timeout is abandoned, as before.
	if !s.waitInflight(inflightDrainTimeout) {
		s.logger.WarnContext(s.ctx, "stopping with requests still in flight", "waited", inflightDrainTimeout)
	}
	if s.core != nil {
		if err := s.core.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if s.opts.SocketPath != "" {
		_ = os.Remove(s.opts.SocketPath)
		// Only the link goes; the directory is a live cell mount source.
		_ = os.Remove(SharedSocketPath(s.opts.SocketPath))
	}
	if s.opts.PIDFile != "" {
		_ = os.Remove(s.opts.PIDFile)
	}
	return firstErr
}

func (s *Server) prepareSocketDir() error {
	dir := filepath.Dir(s.opts.SocketPath)
	if dir == "" || dir == "." {
		return nil
	}
	return os.MkdirAll(dir, 0o755)
}

func (s *Server) removeStaleSocket() error {
	err := os.Remove(s.opts.SocketPath)
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return fmt.Errorf("remove stale socket: %w", err)
}

// SharedSocketPath is the hard link to the socket at socketPath that cells
// reach through a directory bind mount of its parent (issue #1483).
func SharedSocketPath(socketPath string) string {
	return filepath.Join(filepath.Dir(socketPath), consts.KukeondSocketShareSubdir, filepath.Base(socketPath))
}

// publishSharedSocket hard-links the freshly bound socket into the share
// directory so a cell that bind-mounts the directory sees the new socket
// without being recreated. A link shares the socket inode, so its owner and
// mode are the socket's own. Best-effort: on failure the canonical socket
// still serves, and only directory-mounting cells lose the daemon.
func (s *Server) publishSharedSocket() {
	link := SharedSocketPath(s.opts.SocketPath)
	//nolint:gosec // cell users traverse it like /run/kukeon; the socket's mode gates access.
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		s.logger.WarnContext(s.ctx, "create shared socket dir failed", "dir", filepath.Dir(link), "error", err)
		return
	}
	if err := os.Remove(link); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.logger.WarnContext(s.ctx, "remove stale shared socket failed", "socket", link, "error", err)
		return
	}
	if err := os.Link(s.opts.SocketPath, link); err != nil {
		s.logger.WarnContext(s.ctx, "link shared socket failed", "socket", link, "error", err)
	}
}

func (s *Server) writePIDFile() error {
	if s.opts.PIDFile == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.opts.PIDFile), 0o755); err != nil {
		return fmt.Errorf("pid file dir: %w", err)
	}
	content := fmt.Sprintf("%d\n", os.Getpid())
	if err := os.WriteFile(s.opts.PIDFile, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write pid file: %w", err)
	}
	return nil
}
