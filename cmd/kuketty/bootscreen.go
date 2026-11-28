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
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/eminwux/kukeon/internal/termanim"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"golang.org/x/sys/unix"
)

// bootScreenPoll is how often the boot screen rereads the supervisor
// document.
const bootScreenPoll = 250 * time.Millisecond

// Size the boot screen assumes when the terminal reports none.
const (
	defaultScreenCols = 80
	defaultScreenRows = 24
)

// bootScreen is the state `kuketty boot-screen` draws: the latest status read
// from the supervisor document, and whether setup failed. It is a
// termanim.Scene that shows the system pack's boot scene, or its failed scene
// once setup failed.
type bootScreen struct {
	boot, failed termanim.Scene

	mu       sync.Mutex
	status   termanim.Status
	isFailed bool
}

func newBootScreen() (*bootScreen, error) {
	pack, err := termanim.LoadPack(termanim.LayerSystem, termanim.DefaultPack)
	if err != nil {
		return nil, err
	}
	boot, err := pack.Scene(termanim.SceneBoot)
	if err != nil {
		return nil, err
	}
	failed, err := pack.Scene(termanim.SceneFailed)
	if err != nil {
		return nil, err
	}
	return &bootScreen{boot: boot, failed: failed}, nil
}

// Frame implements termanim.Scene.
func (b *bootScreen) Frame(elapsed time.Duration, cols, rows int, st termanim.Status) termanim.Grid {
	b.mu.Lock()
	failed := b.isFailed
	b.mu.Unlock()
	if failed {
		return b.failed.Frame(elapsed, cols, rows, st)
	}
	return b.boot.Frame(elapsed, cols, rows, st)
}

// Status returns the status to draw.
func (b *bootScreen) Status() termanim.Status {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.status
}

// set stores a freshly read status.
func (b *bootScreen) set(st termanim.Status, failed bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.status, b.isFailed = st, failed
}

// refresh rereads the supervisor document at supPath and the failure file
// in dir.
func (b *bootScreen) refresh(cspec *v1beta1.ContainerSpec, name, supPath, dir string) {
	var sup *v1beta1.TerminalSupervisorDoc
	if data, err := os.ReadFile(supPath); err == nil {
		var doc v1beta1.TerminalSupervisorDoc
		if json.Unmarshal(data, &doc) == nil {
			sup = &doc
		}
	}
	failMsg, failed := "", false
	if data, err := os.ReadFile(filepath.Join(dir, bootFailedFile)); err == nil {
		failMsg, failed = string(data), true
	}
	b.set(bootStatus(cspec, name, sup, failMsg, failed), failed)
}

// bootStatus is what the boot screen shows for the container cspec, named
// name, given its supervisor document sup (nil before kuketty wrote one).
// When failed, Error is the failing repo's or stage's error, else the
// supervisor's, else failMsg.
func bootStatus(
	cspec *v1beta1.ContainerSpec, name string, sup *v1beta1.TerminalSupervisorDoc, failMsg string, failed bool,
) termanim.Status {
	st := termanim.Status{Container: name}
	if cspec != nil {
		st.Realm, st.Space, st.Stack, st.Cell = cspec.RealmID, cspec.SpaceID, cspec.StackID, cspec.CellID
		st.Image = cspec.Image
	}
	if sup == nil {
		if failed {
			st.Error = failMsg
		}
		return st
	}
	s := sup.Status
	st.Phase = string(s.Phase)
	st.Step = s.Current
	if s.Phase == v1beta1.SupervisorPhaseStages && s.Current != "" {
		st.Step = "stage " + s.Current
	}
	if !failed {
		return st
	}
	st.Error = failureDetail(s.SupervisorStatus, s.Repos, s.Stages)
	if st.Error == "" {
		st.Error = failMsg
	}
	return st
}

// failureDetail is the error of the failing repo or stage the supervisor
// names as current, else the supervisor's own error.
func failureDetail(s v1beta1.SupervisorStatus, repos []v1beta1.RepoStatus, stages []v1beta1.StageStatus) string {
	switch s.Phase {
	case v1beta1.SupervisorPhaseRepos:
		for _, r := range repos {
			if r.Name == s.Current && r.State == v1beta1.RepoStateFailed {
				return r.Error
			}
		}
	case v1beta1.SupervisorPhaseStages:
		for _, st := range stages {
			if strconv.Itoa(st.Index) == s.Current && st.State == v1beta1.StageStateFailed {
				return st.Error
			}
		}
	case v1beta1.SupervisorPhaseConfig, v1beta1.SupervisorPhaseRunning, v1beta1.SupervisorPhaseExited:
	}
	return s.Error
}

// runBootScreen is `kuketty boot-screen`, the boot terminal's workload: it
// draws the boot animation on out (the boot terminal's PTY) until SIGTERM,
// following the supervisor document. Typed input is not echoed, so it cannot
// smear the animation.
func runBootScreen(args []string, in, out *os.File) error {
	configPath, err := parseArgs(args)
	if err != nil {
		return err
	}
	var cspec *v1beta1.ContainerSpec
	name := ""
	if doc, dErr := loadContainerDoc(configPath); dErr == nil {
		cspec = &doc.Spec
		name = doc.Metadata.Name
		if name == "" {
			name = doc.Spec.ID
		}
	}
	screen, err := newBootScreen()
	if err != nil {
		return err
	}
	if restore := quietInput(in); restore != nil {
		defer restore()
	}

	// SIGTERM, from sbsh stopping the boot terminal, ends the boot screen.
	// The terminal's hangup when it closes, and ^C or ^\ from an attached
	// client, must not kill it: only kuketty ends the boot screen, and a
	// signal death would read as a failure in the supervisor document.
	signal.Ignore(syscall.SIGHUP, syscall.SIGINT, syscall.SIGQUIT)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()

	resize := make(chan struct{}, 1)
	winch := make(chan os.Signal, 1)
	signal.Notify(winch, syscall.SIGWINCH)
	defer signal.Stop(winch)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-winch:
				select {
				case resize <- struct{}{}:
				default:
				}
			}
		}
	}()

	refresh := func() { screen.refresh(cspec, name, supervisorDocPath, attachableBootTerminalDir) }
	refresh()
	go func() {
		t := time.NewTicker(bootScreenPoll)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				refresh()
			}
		}
	}()

	player := termanim.NewPlayer(out, termanim.DetectDepth(os.Getenv, false))
	if err = player.Start(); err != nil {
		return err
	}
	// Run ends on SIGTERM, or on a write error: the terminal closed and
	// there is nothing left to draw on. Both end the boot screen cleanly.
	_ = player.Run(ctx, termanim.RunOptions{
		Scene:  screen,
		Size:   func() (int, int) { return terminalSize(out) },
		Status: screen.Status,
		Resize: resize,
	})
	_ = player.Stop()
	return nil
}

// terminalSize is f's terminal size, or 80×24 when it reports none.
func terminalSize(f *os.File) (int, int) {
	ws, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 || ws.Row == 0 {
		return defaultScreenCols, defaultScreenRows
	}
	return int(ws.Col), int(ws.Row)
}

// quietInput turns off echo and line editing on terminal f and returns the
// function that restores them, or nil when f is not a terminal.
func quietInput(f *os.File) func() {
	fd := int(f.Fd())
	prev, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return nil
	}
	quiet := *prev
	quiet.Lflag &^= unix.ECHO | unix.ICANON
	if err = unix.IoctlSetTermios(fd, unix.TCSETS, &quiet); err != nil {
		return nil
	}
	return func() { _ = unix.IoctlSetTermios(fd, unix.TCSETS, prev) }
}

// bootScreenMain runs `kuketty boot-screen` and returns its exit code.
func bootScreenMain(args []string, stderr io.Writer) int {
	if err := runBootScreen(args, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintf(stderr, "kuketty boot-screen: %v\n", err)
		return exitCodeInternal
	}
	return 0
}
