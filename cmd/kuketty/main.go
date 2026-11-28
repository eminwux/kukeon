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

// kuketty is the kukeon-owned terminal wrapper that runs inside an attachable
// container in place of sbsh. It reads its runtime configuration from a
// bind-mounted kukeon ContainerDoc (no CLI flags beyond an optional --config
// override), builds the sbsh TerminalSpec from kukeon's own ContainerSpec
// (issue #641), and serves the JSON-RPC + SCM_RIGHTS attach protocol via
// sbsh's public pkg/terminal/server facade, so `kuke attach` consumes the same
// wire protocol it does on the host.
//
// kuketty is a standalone binary — not argv[0]-dispatched from the kuke
// multi-call binary — so its import set stays small (the sbsh facade closure
// is well clear of the kuke + kukeond containerd / gRPC / protobuf closure).
// See issue #165 for the per-process RSS + startup-time rationale at
// attachable-container scale.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"runtime"
	"sync"
	"syscall"

	"github.com/eminwux/kukeon/internal/gitcred/gitplan"
	"github.com/eminwux/kukeon/internal/kukettynotify"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/api/version"
	sbshapi "github.com/eminwux/sbsh/pkg/api"
	sbshlogging "github.com/eminwux/sbsh/pkg/logging"
	sbshserver "github.com/eminwux/sbsh/pkg/terminal/server"
	"golang.org/x/sys/unix"
)

// defaultConfigPath is the fixed in-container path of the kukeond-rendered
// ContainerDoc. The daemon bind-mounts the per-container container.json over
// this path at OCI spec build time (see internal/ctr/attachable.go). Kept in
// sync with ctr.AttachableMetadataPath.
const defaultConfigPath = "/.kukeon/kuketty/container.json"

// legacyConfigPath is where a container created before issue #1721 has its
// ContainerDoc mounted. kuketty never reads it: finding it in place of
// defaultConfigPath means the container must be recreated. Kept in sync with
// ctr.AttachableLegacyMetadataPath.
const legacyConfigPath = "/.kukeon/kuketty/metadata.json"

// defaultLogLevel is the level kuketty logs at when the ContainerDoc carries
// none. The daemon normally stamps a level; this covers a malformed doc.
const defaultLogLevel = "info"

// exitCodeUsage is returned when invocation is malformed (e.g. unknown flag,
// missing config file argument). 64 is the BSD EX_USAGE convention; matches
// sbsh's convention so an operator who replaced sbsh with kuketty in a
// minimal smoke test does not get a confusingly different exit code.
const exitCodeUsage = 64

// exitCodeInternal is returned when kuketty itself fails (config parse,
// socket listen, server bring-up). 70 is BSD EX_SOFTWARE. It is reserved for
// genuine wrapper failures: the *workload's* own exit is surfaced separately
// through kuketty's exit code (see workloadExitCode / workloadExitError and
// issue #1273), so the daemon's task-exit-code → container/cell-state
// derivation (#1267/#1269) reflects the workload's fate rather than mapping
// every clean workload exit to this internal-error code.
const exitCodeInternal = 70

// workloadExitError carries the workload child's non-zero exit code up to
// main() so it can propagate it as kuketty's own exit code. It is distinct
// from a kuketty-internal failure (exitCodeInternal): a non-zero workload
// exit is the workload's fate, not a wrapper bug, and must reach the daemon
// verbatim so the container/cell lands in Error with the workload's status.
type workloadExitError struct{ code int }

func (e *workloadExitError) Error() string {
	return fmt.Sprintf("workload exited with status %d", e.code)
}

// signalExitBase is the shell convention for a death by signal: the exit
// status is 128 plus the signal number (SIGKILL → 137).
const signalExitBase = 128

// workloadExitCode reports whether err is sbsh's typed workload exit
// (*sbshserver.ExitError, sbsh v0.15.0) and, if so, the code kuketty exits
// with: the workload's own code for a normal exit, 128 plus the signal number
// for a death by signal. ok=false means err is not a workload exit and maps
// to exitCodeInternal (issues #1273, #1721).
//
// sbsh returns the ExitError on both of its exit paths, the PID-1 reaper and
// cmd.Wait, so no error text is inspected. A PTY-read EIO racing a clean exit
// is resolved inside sbsh in favor of the exit (eminwux/sbsh#439, issue
// #1282); one that still surfaces means a genuine error with the child alive.
func workloadExitCode(err error) (code int, ok bool) {
	if err == nil {
		return 0, true
	}
	var exitErr *sbshserver.ExitError
	if !errors.As(err, &exitErr) {
		return 0, false
	}
	switch {
	case exitErr.Code != nil:
		return *exitErr.Code, true
	case exitErr.Signal != "":
		return signalExitCode(exitErr.Signal), true
	default:
		return 0, false
	}
}

// signalExitCode is the exit status of a workload killed by the named signal
// ("SIGKILL"): 128 plus its number. An unknown name yields 128, still a
// non-zero workload exit.
func signalExitCode(name string) int {
	return signalExitBase + int(unix.SignalNum(name))
}

func main() {
	// SSH_ASKPASS mode: ssh-add runs this binary to obtain a key's passphrase
	// (see loadAgentKeys). Print the mounted passphrase file and exit before
	// any wrapper setup.
	if file := os.Getenv(gitplan.AskpassFileEnv); file != "" {
		prompt := ""
		if len(os.Args) > 1 {
			prompt = os.Args[1]
		}
		os.Exit(askpass(file, prompt, os.Stdout))
	}
	if code, ok := runSubcommand(os.Args[1:]); ok {
		os.Exit(code)
	}
	// The supervisor document (issue #1711) records every exit path: the
	// code is recorded immediately before os.Exit, so kukeond can tell a
	// setup failure from a workload exit and from a kill.
	reporter := newSupervisorReporter(supervisorDocPath, "")
	err := run(os.Args[1:], reporter)
	recordRunError(reporter, err)
	code := exitCode(err, os.Stderr)
	reporter.exit(code)
	os.Exit(code)
}

// runSubcommand runs the boot terminal's process or its workload (issue
// #1786), kuketty re-executed with argv[1] naming which, and returns its exit
// code. ok is false for kuketty's own invocation. Neither writes the
// supervisor document.
func runSubcommand(args []string) (int, bool) {
	if len(args) == 0 {
		return 0, false
	}
	switch args[0] {
	case subcmdBootTerminal:
		return bootTerminalMain(), true
	case subcmdBootScreen:
		return bootScreenMain(args[1:], os.Stderr), true
	default:
		return 0, false
	}
}

// exitCode maps run()'s terminating cause to kuketty's exit code, printing the
// "kuketty: …" diagnostic for wrapper failures to stderr.
func exitCode(err error, stderr io.Writer) int {
	if err == nil {
		return 0
	}
	var usageErr *usageError
	var wlErr *workloadExitError
	switch {
	case errors.As(err, &usageErr):
		fmt.Fprintf(stderr, "kuketty: %v\n", err)
		return exitCodeUsage
	case errors.As(err, &wlErr):
		// The workload itself exited non-zero. Propagate its code so the
		// daemon records the container/cell as Error with the workload's
		// real status (#1273) — this is the workload's fate, not a kuketty
		// failure, so it gets no "kuketty:" diagnostic.
		return wlErr.code
	default:
		fmt.Fprintf(stderr, "kuketty: %v\n", err)
		return exitCodeInternal
	}
}

// recordRunError records a failure outside any repo or stage in the
// supervisor document. A required repo or stage failure is already recorded
// against that repo or stage, and a workload exit is the workload's, not the
// supervisor's.
func recordRunError(reporter *supervisorReporter, err error) {
	var wlErr *workloadExitError
	switch {
	case err == nil,
		errors.As(err, &wlErr),
		errors.Is(err, errRequiredRepoFailed),
		errors.Is(err, errRequiredStageFailed):
		return
	}
	reporter.setError(err)
}

// usageError is the typed wrapper for malformed invocations so main() can
// map it to exitCodeUsage without string-matching the error message.
type usageError struct{ msg string }

func (e *usageError) Error() string { return e.msg }

// run parses the (single optional) flag, loads the ContainerDoc from disk,
// builds the sbsh TerminalSpec from kukeon's own ContainerSpec, binds the
// control socket, and hands the listener + spec to sbsh's server facade.
// Returns the terminating cause; main() maps the error class to an exit code.
//
// reporter receives every phase change and repo, stage and terminal outcome
// for the supervisor document (issue #1711); main() records the exit.
func run(args []string, reporter *supervisorReporter) error {
	reporter.setPhase(v1beta1.SupervisorPhaseConfig)
	configPath, err := parseArgs(args)
	if err != nil {
		return err
	}

	if err = refuseLegacyLayout(configPath, legacyConfigPath); err != nil {
		return err
	}
	doc, err := loadContainerDoc(configPath)
	if err != nil {
		return err
	}
	// The daemon creates the terminal's directory before the task starts and
	// sbsh does not create an embedder-owned one; this only covers a daemon
	// that did not (issue #1721).
	if err = ensureTerminalDir(attachableMainTerminalDir); err != nil {
		return err
	}
	name := doc.Metadata.Name
	if name == "" {
		name = doc.Spec.ID
	}
	reporter.setName(name)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	go func() {
		select {
		case <-sigCh:
			cancel()
		case <-ctx.Done():
		}
	}()

	// Build the sbsh TerminalSpec from kukeon's ContainerSpec (issue #641).
	// A bootstrap stderr logger covers the build step; the file-backed logger
	// kuketty serves under is opened from the resulting spec below.
	buildLogger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	spec, err := buildTerminalSpec(ctx, buildLogger, doc.Spec)
	if err != nil {
		return err
	}

	listener, err := claimSocketListener(ctx, spec.SocketFile, spec.SocketMode, spec.SocketGID)
	if err != nil {
		return err
	}

	logger, closeLogger, err := openTerminalLogger(spec.LogFile, spec.LogLevel)
	if err != nil {
		return err
	}
	defer closeLogger()
	reporter.setLogger(logger)

	// Pre-Serve step (issue #617): clone/fetch the container's declared repos
	// before the workload starts. A required-repo failure returns here, so
	// kuketty exits non-zero before sbshserver.Serve and the daemon observes
	// the task as failed. Every repo's outcome is written to the supervisor
	// document as it resolves, so the failure is reported (issue #1711). An
	// empty repos[] is a no-op.
	// Stored git credentials (issue #1472): load the plan the daemon staged,
	// start the per-container ssh-agent for passphrase-protected keys, and
	// export its socket so both the clones below and the workload reach it.
	gitPlan, err := gitplan.Load(gitplan.PlanPath())
	if err != nil {
		return err
	}
	stopAgent := startGitAgent(ctx, gitPlan, logger)
	defer stopAgent()

	// The boot terminal (issue #1786) serves the boot screen on the control
	// socket while setup runs. It takes the listener; kuketty claims a new
	// one for the main terminal once it stopped.
	var boot *bootTerminal
	if bootScreenEnabled(doc.Spec) {
		boot, err = startBootTerminal(ctx, spec, configPath, attachableBootTerminalDir, listener, logger, reporter)
		if err != nil {
			// The boot screen is a convenience: setup runs without it.
			logger.Warn("boot screen unavailable", "error", err)
			boot = nil
		}
	}

	err = runSetup(ctx, doc.Spec, gitPlan, logger, reporter)
	if boot != nil {
		boot.finish(ctx, err)
		if err == nil {
			listener, err = claimSocketListener(ctx, spec.SocketFile, spec.SocketMode, spec.SocketGID)
		}
	}
	if err != nil {
		return err
	}

	overlays, err := newOverlayService(doc.Spec, name, overlaysEnabled(doc.Spec), logger)
	if err != nil {
		return err
	}
	return serveTerminal(ctx, spec, listener, logger, reporter, overlays, boot != nil)
}

// serveTerminal starts the attached terminal on the claimed control socket
// and serves it until it ends, keeping the supervisor document's terminal
// entry current.
func serveTerminal(
	ctx context.Context, spec *sbshapi.TerminalSpec, listener net.Listener, logger *slog.Logger,
	reporter *supervisorReporter, overlays *overlayService, afterBoot bool,
) error {
	// sbsh calls the observer after every committed terminal status change
	// (state, attach, detach, exit), so the supervisor document follows the
	// terminal without polling (issue #1721), and the overlay service sees
	// each attach and detach (issue #1787). The Kukeon service is how
	// kukeond asks for the stopping and OutOfSync notices.
	srv, err := sbshserver.New(spec, logger,
		sbshserver.WithStatusObserver(func(doc sbshapi.TerminalDoc) {
			reporter.observeTerminal(doc)
			overlays.observe(doc)
		}),
		sbshserver.WithHandlers(sbshserver.Handler{
			Name:     kukettynotify.ServiceName,
			Receiver: notifyRPC{overlays},
		}),
	)
	if err != nil {
		return fmt.Errorf("server.New: %w", err)
	}
	overlays.start(sbshOverlays{srv}, afterBoot)
	reporter.startTerminals()
	// The workload's exit is surfaced through kuketty's own exit code so the
	// daemon's task-exit-code → container/cell-state derivation (#1267/#1269)
	// reflects the workload's fate, not the wrapper's (issue #1273). sbsh
	// reports terminal exit as the Serve terminating cause:
	//   - a clean operator-initiated shutdown (ctx cancel / Stop) → exit 0;
	//   - a workload exit is an *sbshserver.ExitError: code 0 → Exited
	//     (return nil), non-zero or a signal → Error (return
	//     *workloadExitError so main() exits with that code);
	//   - anything else is a genuine kuketty-internal failure → exitCodeInternal.
	serveErr := srv.Serve(ctx, listener)
	return serveResult(ctx, serveErr, srv.Metadata, reporter)
}

// terminalMetadataFunc reads a terminal's sbsh document; *sbshserver.Server's
// Metadata method satisfies it.
type terminalMetadataFunc func() (*sbshapi.TerminalDoc, error)

// serveResult maps Serve's terminating cause to run()'s result and records the
// end of the attached terminal in the supervisor document.
//
// sbsh's last observer call may arrive after Serve returns, so the terminal's
// final document, with its exit, is read synchronously through metadata and
// later observer calls are ignored.
//
// ctx is the context Serve ran under. Once it is cancelled, sbsh's teardown
// can end the wait on the workload without an exit status; that is the
// shutdown kuketty asked for, not a failure.
func serveResult(
	ctx context.Context, serveErr error, metadata terminalMetadataFunc, reporter *supervisorReporter,
) error {
	defer reporter.terminalsExited()
	final, _ := metadata()
	reporter.finalTerminal(final)
	if isCleanShutdown(serveErr) {
		return nil
	}
	if code, ok := workloadExitCode(serveErr); ok {
		if code == 0 {
			return nil
		}
		return &workloadExitError{code: code}
	}
	if ctx.Err() != nil {
		return nil
	}
	return fmt.Errorf("server.Serve: %w", serveErr)
}

// runSetup runs kuketty's pre-Serve steps: the container's repos, then its
// runOn: create stages. It enters each phase only when there is work in it,
// and leaves the failing repo or stage named in the supervisor document.
func runSetup(
	ctx context.Context, cspec v1beta1.ContainerSpec, gitPlan *gitplan.Plan, logger *slog.Logger,
	reporter *supervisorReporter,
) error {
	if len(cspec.Repos) > 0 {
		reporter.setPhase(v1beta1.SupervisorPhaseRepos)
	}
	repoStatuses, err := processRepos(ctx, cspec.Repos, gitPlan, logger, reporter)
	if err != nil {
		// processRepos resolves every repo before it fails; name the first
		// required one that failed.
		reporter.setCurrent(firstFailedRequiredRepo(cspec.Repos, repoStatuses))
		return err
	}

	// Pre-Serve step (issue #635): run the container's runOn: create TtyStages
	// to completion before the workload starts. Like a required-repo failure, a
	// failed create stage returns here so kuketty exits non-zero before
	// sbshserver.Serve and the daemon observes the task as failed. runOn: start
	// (and absent) stages are not run here — they were forwarded to sbsh's
	// Stages.OnInit at buildTerminalSpec and run in-shell every boot. Each
	// stage's outcome is written to the supervisor document (issue #1711).
	stages := createStages(cspec.Tty)
	if len(stages) > 0 {
		reporter.setPhase(v1beta1.SupervisorPhaseStages)
	}
	_, err = processStages(ctx, stages, logger, reporter)
	return err
}

// parseArgs accepts a single optional `--config <path>` override. Any other
// argument is a usage error — kuketty has no other runtime configuration
// flags (issue #410, extending issue #165's no-flags rule). The OCI
// injection path never sets the override; it is provided for test / debug
// ergonomics only.
func parseArgs(args []string) (string, error) {
	fs := flag.NewFlagSet("kuketty", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	configPath := fs.String("config", defaultConfigPath,
		"path to the kuketty config (a kukeon ContainerDoc JSON document); "+
			"normally bind-mounted by kukeond at "+defaultConfigPath)
	if err := fs.Parse(args); err != nil {
		return "", &usageError{msg: err.Error()}
	}
	if fs.NArg() > 0 {
		return "", &usageError{
			msg: fmt.Sprintf("unexpected positional argument(s): %v", fs.Args()),
		}
	}
	return *configPath, nil
}

// errLegacyLayout is returned when kuketty finds its ContainerDoc mounted at
// the path used before issue #1721: the container was created with the old
// tty layout and its mounts cannot change, so it must be recreated.
var errLegacyLayout = errors.New("container was created with the pre-#1721 tty layout; " +
	"recreate it (kuke delete cell <name>, then kuke apply -f or kuke run again)")

// refuseLegacyLayout reports errLegacyLayout when configPath is missing and
// the pre-#1721 mount point legacyPath exists instead. kukeond refuses to
// start such a container (spec_hash.go); this covers one that started anyway.
func refuseLegacyLayout(configPath, legacyPath string) error {
	if _, err := os.Stat(configPath); !errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if !fileExists(legacyPath) {
		return nil
	}
	return fmt.Errorf("%w: found %s, not %s", errLegacyLayout, legacyPath, configPath)
}

// fileExists reports whether path can be stat'ed.
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// ensureTerminalDir creates the terminal's directory when it is missing. The
// mode matches what the daemon leaves after its chown (owner rwx, group r-x);
// the setgid tty directory hands down the kukeon group.
func ensureTerminalDir(dir string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("create terminal directory %s: %w", dir, err)
	}
	return nil
}

// loadContainerDoc reads the bind-mounted config file, decodes it as a kukeon
// ContainerDoc, and validates the APIVersion + Kind discriminator so a kuketty
// binary that loaded a malformed (or wrong-schema) file refuses cleanly rather
// than silently misinterpreting fields. The socket path is no longer validated
// here — kuketty derives it from the kukeon contract constant when it builds
// the TerminalSpec (issue #641), so it is never read off the doc.
func loadContainerDoc(path string) (*v1beta1.ContainerDoc, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}
	var doc v1beta1.ContainerDoc
	if err = json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	if version.Check(string(doc.APIVersion)) != nil {
		return nil, fmt.Errorf("config %s: apiVersion %q, want %q",
			path, doc.APIVersion, v1beta1.APIVersionV1Beta1)
	}
	if doc.Kind != v1beta1.KindContainer {
		return nil, fmt.Errorf("config %s: kind %q, want %q",
			path, doc.Kind, v1beta1.KindContainer)
	}
	return &doc, nil
}

// openTerminalLogger pre-creates the per-terminal log file via sbsh's
// public pkg/logging.NewFileLogger helper and returns the file-backed
// slog.Logger plus a close func the caller must defer. sbsh's terminal
// runner chmods the LogFile path during StartTerminal without O_CREATE,
// so out-of-tree callers of pkg/terminal/server must pre-create the file
// at the matching mode (per v0.11.1's pkg/logging package contract). An
// empty path falls through to a discard logger for test fixtures that
// bypass pkg/builder.BuildTerminalSpec; in the OCI-injection path the
// log file is Tty.LogFile or ctr.AttachableSupervisorLogPath
// (issues #599, #1721).
//
// loglevel is the operator-supplied Tty.LogLevel from the cell schema,
// already normalized to "info" by the renderer when the cell left it
// empty (sbsh's NewFileLogger rejects an empty level).
func openTerminalLogger(logfile, loglevel string) (*slog.Logger, func(), error) {
	if logfile == "" {
		return slog.New(slog.NewTextHandler(io.Discard, nil)), func() {}, nil
	}
	if loglevel == "" {
		loglevel = defaultLogLevel
	}
	fl, err := sbshlogging.NewFileLogger(logfile, loglevel)
	if err != nil {
		return nil, nil, fmt.Errorf("open log file %s: %w", logfile, err)
	}
	return fl.Logger, func() { _ = fl.File.Close() }, nil
}

// defaultSocketMode is the legacy owner-only mode applied when the spec
// leaves SocketMode at its zero value. Mirrors sbsh's terminalrunner
// defaultSocketMode so the two paths land at the same on-disk perms.
const defaultSocketMode os.FileMode = 0o600

// listenerUmaskMu serializes the umask save/set/Listen/restore sequence
// in claimSocketListener against in-process concurrent callers. umask(2)
// is process-wide (it lives in the kernel's shared fs_struct on Linux),
// so two concurrent claims without this mutex could observe each other's
// temporary umask. The mutex does not isolate the brief Listen window
// from file creations in *other* packages that share this process —
// that's an inherent cost of using umask to plug the bind-then-chmod
// EACCES window. Mirrors sbsh's listenerUmaskMu rationale.
//
//nolint:gochecknoglobals // process-wide invariant guard, like the umask it serializes
var listenerUmaskMu sync.Mutex

// claimSocketListener removes any stale inode at the spec'd socket path
// (a previous crash on the same in-container path would otherwise hit
// EADDRINUSE on the first Listen) and binds a fresh listener at the
// configured mode + group.
//
// The bind runs under a temporary umask of ^mode & 0o777 (with
// runtime.LockOSThread) so the inode is born at mode and there is no
// window during which a group-member client dialing the socket hits
// EACCES because the daemon's umask masked off group access. A belt-
// and-braces os.Chmod + os.Chown follow immediately so the on-disk
// perms are correct even on the unlikely path where Listen returned
// before the umask took effect. Mirrors sbsh's listenUnixWithMode +
// applySocketPerms recipe (sbsh@v0.12.1/internal/terminal/terminalrunner/
// sockets.go), which the sbsh-side facade only applies later inside
// UseListener → bringUp — i.e. after kuketty's pre-Serve work
// (processRepos, processStages) has already run, reopening the same
// EACCES window for the duration of that work and indefinitely if
// either pre-Serve step fails. Issue #916.
//
// mode == 0 falls back to defaultSocketMode so callers can pass the
// raw spec field through without a guard. gid == nil leaves the
// group unchanged (typical when no kukeon group is configured;
// buildTerminalSpec already gates WithSocketGID on a non-zero GID).
// The chown form is Chown(path, -1, gid) so the listener's uid stays
// the owner; only the group is rewritten.
//
// The returned listener is owned by the caller — sbsh's server facade
// closes it during shutdown via its underlying runner.
func claimSocketListener(ctx context.Context, socketPath string, mode os.FileMode, gid *int) (net.Listener, error) {
	if err := os.Remove(socketPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("remove stale socket %s: %w", socketPath, err)
	}
	if mode == 0 {
		mode = defaultSocketMode
	}
	l, err := listenUnixWithMode(ctx, socketPath, mode)
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", socketPath, err)
	}
	if chmodErr := os.Chmod(socketPath, mode); chmodErr != nil {
		_ = l.Close()
		return nil, fmt.Errorf("chmod socket %s: %w", socketPath, chmodErr)
	}
	if gid != nil {
		if chownErr := os.Chown(socketPath, -1, *gid); chownErr != nil {
			_ = l.Close()
			return nil, fmt.Errorf("chown socket %s: %w", socketPath, chownErr)
		}
	}
	return l, nil
}

// listenUnixWithMode binds an AF_UNIX listener with the process umask
// temporarily set so the socket inode is born at the configured mode,
// not at (0o666 & ~processUmask). Mirrors sbsh's listenUnixWithMode
// (sbsh@v0.12.1/internal/terminal/terminalrunner/sockets.go).
//
// runtime.LockOSThread pins the goroutine so the save/restore sequence
// runs on a single OS thread; listenerUmaskMu serializes the temporary
// umask against in-process concurrent callers.
func listenUnixWithMode(ctx context.Context, socketPath string, mode os.FileMode) (net.Listener, error) {
	listenerUmaskMu.Lock()
	defer listenerUmaskMu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	//nolint:mnd // 0o777 is the standard permission-bit mask for umask(2)
	prev := unix.Umask(int(^mode & 0o777))
	defer unix.Umask(prev)
	var lc net.ListenConfig
	return lc.Listen(ctx, "unix", socketPath)
}

// isCleanShutdown reports whether the server.Serve terminating cause
// represents an operator-initiated end of session rather than an internal
// failure. Context cancellation (SIGINT/SIGTERM forwarded by the signal
// handler) and a Stop call are both expected outcomes — they should map
// to exit 0 from the workload-supervisor's perspective.
func isCleanShutdown(err error) bool {
	if err == nil {
		return true
	}
	if errors.Is(err, context.Canceled) {
		return true
	}
	return false
}
