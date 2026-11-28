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

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/eminwux/kukeon/internal/consts"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	sbshapi "github.com/eminwux/sbsh/pkg/api"
	sbshserver "github.com/eminwux/sbsh/pkg/terminal/server"
)

// The boot terminal (issue #1786). While the container's setup runs (repos,
// then runOn: create stages), kuketty serves a second sbsh terminal on the
// main terminal's control socket. Its workload is `kuketty boot-screen`, which
// draws the boot animation from the supervisor document, so a client that
// attaches during setup sees what is happening instead of timing out. When
// setup succeeds the boot terminal stops, its files are removed, and kuketty
// serves the main terminal on a fresh listener at the same path; a client
// that was attached to the boot terminal attaches again.
//
// The boot terminal runs in a child process (`kuketty boot-terminal`), not in
// kuketty itself. kuketty is PID 1 in its container, and sbsh starts a
// zombie reaper that calls wait4(-1) for every terminal it runs as PID 1: in
// kuketty's own process it would collect the exit status of the git and stage
// commands setup is waiting on. In the child, sbsh is not PID 1 and starts no
// reaper.
const (
	// subcmdBootTerminal is the argv[1] of the boot terminal's process.
	subcmdBootTerminal = "boot-terminal"
	// subcmdBootScreen is the argv[1] of the boot terminal's workload.
	subcmdBootScreen = "boot-screen"

	// bootTerminalID is the boot terminal's ID in the supervisor document.
	bootTerminalID = consts.KukeonContainerBootTerminal

	// attachableBootTerminalDir holds the boot terminal's capture and sbsh's
	// terminal.json. It is removed at handover, so the workload's capture
	// never contains boot-screen bytes.
	attachableBootTerminalDir = attachableTTYDir + "/" + consts.KukeonContainerTerminalsDir +
		"/" + consts.KukeonContainerBootTerminal
	attachableBootCapturePath = attachableBootTerminalDir + "/" + consts.KukeonContainerCaptureFile

	// bootFailedFile tells the boot screen that setup failed; it holds the
	// error. kuketty writes it before holding the failed scene.
	bootFailedFile = "failed"

	// bootFailedHold is the longest kuketty delays its exit after a setup
	// failure so an attached client sees the failed scene. It holds only
	// while a client is attached.
	bootFailedHold = 3 * time.Second
	// bootStopTimeout bounds the wait for the boot terminal to stop before
	// kuketty kills it.
	bootStopTimeout = 5 * time.Second
	// bootShutdownGrace is how long sbsh waits for the boot screen to exit
	// after SIGTERM.
	bootShutdownGrace = time.Second

	// Inherited descriptors of the boot terminal's process: the claimed
	// listener and the pipe it reports its terminal status on.
	bootListenerFD = 3
	bootStatusFD   = 4
)

// bootScreenEnabled reports whether kuketty serves the boot terminal for
// cspec: the daemon stamps the resolved Tty.BootScreen, and only "off" turns
// it off. Without setup work there is nothing to show.
func bootScreenEnabled(cspec v1beta1.ContainerSpec) bool {
	if cspec.Tty != nil && cspec.Tty.BootScreen == v1beta1.BootScreenOff {
		return false
	}
	return len(cspec.Repos) > 0 || len(createStages(cspec.Tty)) > 0
}

// bootTerminalSpec derives the boot terminal's spec from the main terminal's:
// the same socket, log and modes, its own ID, label, directory and capture,
// and `kuketty boot-screen` as the workload, with no prompt and no stages.
func bootTerminalSpec(main *sbshapi.TerminalSpec, exe, configPath, dir string) *sbshapi.TerminalSpec {
	spec := *main
	spec.ID = sbshapi.ID(bootTerminalID)
	spec.Name = bootTerminalID
	spec.Labels = map[string]string{consts.KukeonTerminalLabel: consts.KukeonContainerBootTerminal}
	spec.Command = exe
	spec.CommandArgs = []string{subcmdBootScreen, "--config", configPath}
	spec.Prompt = ""
	spec.SetPrompt = false
	spec.Stages = sbshapi.StagesSpec{}
	spec.CaptureFile = dir + "/" + consts.KukeonContainerCaptureFile
	spec.MetadataDir = dir
	spec.MetadataFile = consts.KukeonContainerTerminalFile
	spec.ShutdownGrace = bootShutdownGrace
	return &spec
}

// bootTerminal is the running boot terminal process, seen from kuketty.
type bootTerminal struct {
	cmd      *exec.Cmd
	dir      string
	logger   *slog.Logger
	reporter *supervisorReporter

	// exited is closed once the process has been waited for, and statusDone
	// once its status pipe reached EOF.
	exited     chan struct{}
	statusDone chan struct{}

	mu        sync.Mutex
	attachers int
}

// startBootTerminal starts the boot terminal's process on listener. kuketty
// gives up its own copy of the listener: the caller claims a new one with
// claimSocketListener after finish.
func startBootTerminal(
	ctx context.Context, main *sbshapi.TerminalSpec, configPath, dir string, listener net.Listener,
	logger *slog.Logger, reporter *supervisorReporter,
) (*bootTerminal, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("resolve kuketty executable: %w", err)
	}
	ul, ok := listener.(*net.UnixListener)
	if !ok {
		return nil, fmt.Errorf("boot terminal: listener is %T, not a unix listener", listener)
	}
	if err = os.RemoveAll(dir); err != nil {
		return nil, fmt.Errorf("remove stale boot terminal directory: %w", err)
	}
	if err = ensureTerminalDir(dir); err != nil {
		return nil, err
	}
	specJSON, err := json.Marshal(bootTerminalSpec(main, exe, configPath, dir))
	if err != nil {
		return nil, fmt.Errorf("encode boot terminal spec: %w", err)
	}
	lf, err := ul.File()
	if err != nil {
		return nil, fmt.Errorf("boot terminal listener: %w", err)
	}
	defer lf.Close()
	statusR, statusW, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("boot terminal status pipe: %w", err)
	}
	defer statusW.Close()

	// The process outlives ctx's cancellation: stop ends it with SIGTERM so
	// the boot screen leaves the alternate screen.
	cmd := exec.CommandContext(context.WithoutCancel(ctx), exe, subcmdBootTerminal)
	cmd.Stdin = bytes.NewReader(specJSON)
	cmd.Stderr = os.Stderr
	cmd.ExtraFiles = []*os.File{lf, statusW} // bootListenerFD, bootStatusFD
	if err = cmd.Start(); err != nil {
		_ = statusR.Close()
		return nil, fmt.Errorf("start boot terminal: %w", err)
	}
	// The process owns the socket now. Closing kuketty's copy must not
	// unlink the path the process serves on.
	ul.SetUnlinkOnClose(false)
	_ = ul.Close()

	b := &bootTerminal{
		cmd:        cmd,
		dir:        dir,
		logger:     logger,
		reporter:   reporter,
		exited:     make(chan struct{}),
		statusDone: make(chan struct{}),
	}
	go b.readStatus(statusR)
	go func() {
		if werr := cmd.Wait(); werr != nil {
			logger.Info("boot terminal exited", "error", werr)
		}
		close(b.exited)
	}()
	logger.InfoContext(ctx, "boot terminal started", "pid", cmd.Process.Pid)
	return b, nil
}

// readStatus records each terminal status the boot terminal's process
// reports until the pipe closes.
func (b *bootTerminal) readStatus(r io.ReadCloser) {
	defer close(b.statusDone)
	defer r.Close()
	dec := json.NewDecoder(r)
	for {
		var st sbshapi.TerminalStatus
		if err := dec.Decode(&st); err != nil {
			if !errors.Is(err, io.EOF) {
				b.logger.Warn("boot terminal status", "error", err)
			}
			return
		}
		b.mu.Lock()
		b.attachers = len(st.Attachers)
		b.mu.Unlock()
		b.reporter.observeBootTerminal(st)
	}
}

// attached reports whether a client is attached to the boot terminal.
func (b *bootTerminal) attached() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.attachers > 0
}

// finish ends the boot terminal. After a setup failure (setupErr != nil) it
// first tells the boot screen, and holds the failed scene for at most
// bootFailedHold while a client is attached.
func (b *bootTerminal) finish(ctx context.Context, setupErr error) {
	if setupErr != nil && ctx.Err() == nil {
		if err := os.WriteFile(b.dir+"/"+bootFailedFile, []byte(setupErr.Error()), 0o600); err != nil {
			b.logger.WarnContext(ctx, "write boot failure", "error", err)
		}
		if b.attached() {
			b.hold(ctx, bootFailedHold)
		}
	}
	b.stop()
}

// hold waits d, or less when ctx ends, the process exits or the last client
// detaches.
func (b *bootTerminal) hold(ctx context.Context, d time.Duration) {
	const pollEvery = 100 * time.Millisecond
	deadline := time.NewTimer(d)
	defer deadline.Stop()
	poll := time.NewTicker(pollEvery)
	defer poll.Stop()
	for {
		select {
		case <-deadline.C:
			return
		case <-ctx.Done():
			return
		case <-b.exited:
			return
		case <-poll.C:
			if !b.attached() {
				return
			}
		}
	}
}

// stop asks the boot terminal to stop, kills it if it does not within
// bootStopTimeout, waits for its last status and removes its files.
func (b *bootTerminal) stop() {
	_ = b.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-b.exited:
	case <-time.After(bootStopTimeout):
		b.logger.Warn("boot terminal did not stop; killing it")
		_ = b.cmd.Process.Kill()
		<-b.exited
	}
	<-b.statusDone
	if err := os.RemoveAll(b.dir); err != nil {
		b.logger.Warn("remove boot terminal directory", "error", err)
	}
}

// runBootTerminal is `kuketty boot-terminal`: it reads the boot terminal's
// spec from stdin and serves it on the inherited listener until SIGTERM,
// reporting every terminal status change as a JSON line on the inherited
// status pipe.
func runBootTerminal(stdin io.Reader, listenerFile, statusFile *os.File) error {
	var spec sbshapi.TerminalSpec
	if err := json.NewDecoder(stdin).Decode(&spec); err != nil {
		return fmt.Errorf("read boot terminal spec: %w", err)
	}
	listener, err := net.FileListener(listenerFile)
	_ = listenerFile.Close()
	if err != nil {
		return fmt.Errorf("boot terminal listener: %w", err)
	}
	defer statusFile.Close()
	logger, closeLogger, err := openTerminalLogger(spec.LogFile, spec.LogLevel)
	if err != nil {
		return err
	}
	defer closeLogger()
	logger = logger.With("terminal", bootTerminalID)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	var mu sync.Mutex
	enc := json.NewEncoder(statusFile)
	report := func(doc sbshapi.TerminalDoc) {
		mu.Lock()
		defer mu.Unlock()
		_ = enc.Encode(doc.Status)
	}
	srv, err := sbshserver.New(&spec, logger, sbshserver.WithStatusObserver(report))
	if err != nil {
		return fmt.Errorf("boot terminal server.New: %w", err)
	}
	serveErr := srv.Serve(ctx, listener)
	if final, mErr := srv.Metadata(); mErr == nil && final != nil {
		report(*final)
	}
	if isCleanShutdown(serveErr) || ctx.Err() != nil {
		return nil
	}
	return fmt.Errorf("boot terminal: %w", serveErr)
}

// bootTerminalMain runs `kuketty boot-terminal` with the descriptors
// startBootTerminal hands down and returns its exit code.
func bootTerminalMain() int {
	lf := os.NewFile(bootListenerFD, "listener")
	sf := os.NewFile(bootStatusFD, "status")
	if lf == nil || sf == nil {
		fmt.Fprintln(os.Stderr, "kuketty boot-terminal: missing inherited descriptors")
		return exitCodeUsage
	}
	if err := runBootTerminal(os.Stdin, lf, sf); err != nil {
		fmt.Fprintf(os.Stderr, "kuketty boot-terminal: %v\n", err)
		return exitCodeInternal
	}
	return 0
}
