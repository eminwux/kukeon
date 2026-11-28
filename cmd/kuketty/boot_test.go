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
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eminwux/kukeon/internal/consts"
	"github.com/eminwux/kukeon/internal/termanim"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	sbshapi "github.com/eminwux/sbsh/pkg/api"
	rpcterminal "github.com/eminwux/sbsh/pkg/rpcclient/terminal"
)

func TestBootScreenEnabled(t *testing.T) {
	create := []v1beta1.TtyStage{{Script: "true", RunOn: v1beta1.RunOnCreate}}
	start := []v1beta1.TtyStage{{Script: "true"}}
	repos := []v1beta1.ContainerRepo{{Name: "r", Target: "/r"}}
	cases := []struct {
		name string
		spec v1beta1.ContainerSpec
		want bool
	}{
		{name: "no setup work", spec: v1beta1.ContainerSpec{}, want: false},
		{
			name: "start stages only",
			spec: v1beta1.ContainerSpec{Tty: &v1beta1.ContainerTty{OnInit: start}},
			want: false,
		},
		{name: "repos", spec: v1beta1.ContainerSpec{Repos: repos}, want: true},
		{name: "create stage", spec: v1beta1.ContainerSpec{Tty: &v1beta1.ContainerTty{OnInit: create}}, want: true},
		{
			name: "on",
			spec: v1beta1.ContainerSpec{Repos: repos, Tty: &v1beta1.ContainerTty{BootScreen: v1beta1.BootScreenOn}},
			want: true,
		},
		{
			name: "off",
			spec: v1beta1.ContainerSpec{Repos: repos, Tty: &v1beta1.ContainerTty{BootScreen: v1beta1.BootScreenOff}},
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := bootScreenEnabled(tc.spec); got != tc.want {
				t.Errorf("bootScreenEnabled = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestBootTerminalSpec(t *testing.T) {
	gid := 1234
	main := &sbshapi.TerminalSpec{
		ID: "main", Name: "work", Command: "/bin/bash", CommandArgs: []string{"-l"},
		Prompt: "$ ", SetPrompt: true, SocketFile: "/run/kukeon/tty/terminals/main/control.sock",
		SocketGID: &gid, CaptureFile: "/run/kukeon/tty/terminals/main/capture.cast",
		MetadataDir: "/run/kukeon/tty/terminals/main", LogFile: "/run/kukeon/tty/kuketty.log",
		Stages: sbshapi.StagesSpec{OnInit: []sbshapi.ExecStep{{Script: "echo hi"}}},
	}
	got := bootTerminalSpec(main, "/kuketty", "/cfg.json", attachableBootTerminalDir)
	if got.ID != "boot" || got.Labels[consts.KukeonTerminalLabel] != "boot" {
		t.Errorf("id %q labels %v", got.ID, got.Labels)
	}
	if got.Command != "/kuketty" || strings.Join(got.CommandArgs, " ") != "boot-screen --config /cfg.json" {
		t.Errorf("command %q %v", got.Command, got.CommandArgs)
	}
	if got.Prompt != "" || got.SetPrompt || len(got.Stages.OnInit) != 0 {
		t.Errorf("prompt %q setPrompt %v stages %+v", got.Prompt, got.SetPrompt, got.Stages)
	}
	if got.SocketFile != main.SocketFile || got.SocketGID != main.SocketGID || got.LogFile != main.LogFile {
		t.Errorf("socket/log not shared: %+v", got)
	}
	if got.CaptureFile != attachableBootCapturePath || got.MetadataDir != attachableBootTerminalDir {
		t.Errorf("capture %q metadata dir %q", got.CaptureFile, got.MetadataDir)
	}
	if main.ID != "main" || main.Command != "/bin/bash" || len(main.Stages.OnInit) != 1 {
		t.Errorf("main spec modified: %+v", main)
	}
}

func TestBootStatus(t *testing.T) {
	cspec := &v1beta1.ContainerSpec{
		RealmID: "default", SpaceID: "dev", StackID: "web", CellID: "api", Image: "alpine:3",
	}
	sup := func(phase v1beta1.SupervisorPhase, current string) *v1beta1.TerminalSupervisorDoc {
		d := &v1beta1.TerminalSupervisorDoc{}
		d.Status.Phase, d.Status.Current = phase, current
		d.Status.Repos = []v1beta1.RepoStatus{
			{Name: "lib", State: v1beta1.RepoStateCloned},
			{Name: "app", State: v1beta1.RepoStateFailed, Error: "repository not found"},
		}
		d.Status.Stages = []v1beta1.StageStatus{{Index: 2, State: v1beta1.StageStateFailed, Error: "exit status 1"}}
		return d
	}
	cases := []struct {
		name               string
		sup                *v1beta1.TerminalSupervisorDoc
		failed             bool
		phase, step, error string
	}{
		{name: "no document yet", sup: nil},
		{name: "no document, failed", sup: nil, failed: true, error: "boom"},
		{name: "cloning", sup: sup(v1beta1.SupervisorPhaseRepos, "lib"), phase: "Repos", step: "lib"},
		{name: "stage", sup: sup(v1beta1.SupervisorPhaseStages, "2"), phase: "Stages", step: "stage 2"},
		{
			name: "repo failed", sup: sup(v1beta1.SupervisorPhaseRepos, "app"), failed: true,
			phase: "Repos", step: "app", error: "repository not found",
		},
		{
			name: "stage failed", sup: sup(v1beta1.SupervisorPhaseStages, "2"), failed: true,
			phase: "Stages", step: "stage 2", error: "exit status 1",
		},
		{
			name: "failed with no step", sup: sup(v1beta1.SupervisorPhaseRepos, ""), failed: true,
			phase: "Repos", error: "boom",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := bootStatus(cspec, "work", tc.sup, "boom", tc.failed)
			if st.Cell != "api" || st.Realm != "default" || st.Container != "work" || st.Image != "alpine:3" {
				t.Errorf("identity = %+v", st)
			}
			if st.Phase != tc.phase || st.Step != tc.step || st.Error != tc.error {
				t.Errorf("phase %q step %q error %q, want %q %q %q",
					st.Phase, st.Step, st.Error, tc.phase, tc.step, tc.error)
			}
		})
	}
}

// TestBootScreenSwitchesToFailed checks the scene the boot screen draws
// follows the failure file.
func TestBootScreenSwitchesToFailed(t *testing.T) {
	screen, err := newBootScreen()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	supPath := filepath.Join(dir, "supervisor.json")
	r := newSupervisorReporter(supPath, "work")
	r.setPhase(v1beta1.SupervisorPhaseRepos)
	r.onRepoStart("app")
	r.onRepoDone(v1beta1.RepoStatus{Name: "app", State: v1beta1.RepoStateFailed, Error: "not found"})

	screen.refresh(nil, "work", supPath, dir)
	frame := screen.Frame(0, 80, 24, screen.Status()).String()
	if strings.Contains(frame, "Setup failed") {
		t.Fatalf("boot frame shows the failure before kuketty reported it:\n%s", frame)
	}
	if err = os.WriteFile(filepath.Join(dir, bootFailedFile), []byte("required repo failed"), 0o600); err != nil {
		t.Fatal(err)
	}
	screen.refresh(nil, "work", supPath, dir)
	frame = screen.Frame(0, 80, 24, screen.Status()).String()
	if !strings.Contains(frame, "Setup failed") || !strings.Contains(frame, "app") ||
		!strings.Contains(frame, "not found") {
		t.Fatalf("failed frame does not name the repo and its error:\n%s", frame)
	}
}

// TestStartTerminalsKeepsBootFirst pins the supervisor document's terminal
// order: the boot terminal, then the main terminal.
func TestStartTerminalsKeepsBootFirst(t *testing.T) {
	r, path := newTestReporter(t)
	r.observeBootTerminal(sbshapi.TerminalStatus{State: sbshapi.Ready, Pid: 7, Attachers: []string{"c1"}})
	r.observeBootTerminal(sbshapi.TerminalStatus{State: sbshapi.Exited, Pid: 7})
	r.startTerminals()
	doc := readDoc(t, path)
	terms := doc.Status.Terminals
	if len(terms) != 2 || terms[0].ID != "boot" || terms[1].ID != "main" {
		t.Fatalf("terminals = %+v, want boot then main", terms)
	}
	if terms[0].State != sbshapi.Exited.String() || len(terms[0].Attachers) != 0 {
		t.Errorf("boot entry = %+v", terms[0])
	}
	if doc.Status.AttachedTerminal != "main" {
		t.Errorf("attachedTerminal = %q", doc.Status.AttachedTerminal)
	}
}

// startTestBootTerminal starts a real boot terminal process on a temp
// layout and waits for it to be ready.
func startTestBootTerminal(
	ctx context.Context, t *testing.T,
) (*bootTerminal, *sbshapi.TerminalSpec, *supervisorReporter) {
	t.Helper()
	// A short directory keeps the socket path under the AF_UNIX limit.
	tmp, err := os.MkdirTemp("", "kbt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(tmp) })
	mainDir := filepath.Join(tmp, "main")
	if err = os.MkdirAll(mainDir, 0o700); err != nil {
		t.Fatal(err)
	}
	spec := &sbshapi.TerminalSpec{
		ID: "main", Name: "work", Labels: map[string]string{}, Command: "/bin/sh",
		CommandArgs: []string{"-c", "sleep 30"}, EnvInherit: true, RunPath: tmp,
		MetadataDir: mainDir, MetadataFile: "terminal.json",
		SocketFile: filepath.Join(mainDir, "control.sock"), CaptureFile: filepath.Join(mainDir, "capture.cast"),
		ShutdownGrace: 500 * time.Millisecond,
	}
	listener, err := claimSocketListener(ctx, spec.SocketFile, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := newTestReporter(t)
	boot, err := startBootTerminal(ctx, spec, filepath.Join(tmp, "missing.json"), filepath.Join(tmp, "boot"),
		listener, discardLogger(), r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = boot.cmd.Process.Kill()
		<-boot.exited
	})
	deadline := time.Now().Add(10 * time.Second)
	for {
		terms := r.snapshot().Status.Terminals
		if len(terms) == 1 && terms[0].ID == "boot" && terms[0].State == sbshapi.Ready.String() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("boot terminal not ready: %+v", terms)
		}
		time.Sleep(20 * time.Millisecond)
	}
	return boot, spec, r
}

// TestBootTerminalServesAndHandsOver runs the boot terminal process: it
// answers on the main control socket with the boot label, draws the boot
// screen into its own capture, and on finish stops, removes its files and
// leaves the socket path free for the main terminal.
func TestBootTerminalServesAndHandsOver(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	boot, spec, r := startTestBootTerminal(ctx, t)

	var md sbshapi.TerminalDoc
	if err := rpcterminal.NewUnix(spec.SocketFile, discardLogger()).Metadata(ctx, &md); err != nil {
		t.Fatalf("Metadata over the control socket: %v", err)
	}
	if md.Spec.Labels[consts.KukeonTerminalLabel] != consts.KukeonContainerBootTerminal {
		t.Errorf("labels = %v, want the boot label", md.Spec.Labels)
	}

	capture := filepath.Join(boot.dir, consts.KukeonContainerCaptureFile)
	deadline := time.Now().Add(10 * time.Second)
	for {
		data, _ := os.ReadFile(capture)
		// The asciicast capture escapes the frame's runes; the line tier or
		// the full tier both name the phase.
		if strings.Contains(string(data), "Starting") || strings.Contains(string(data), "starting") {
			t.Logf("capture: %.300q", data)
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("boot capture never showed the boot screen: %q", data)
		}
		time.Sleep(50 * time.Millisecond)
	}

	start := time.Now()
	boot.finish(ctx, nil)
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("handover took %v", d)
	}
	if _, err := os.Stat(boot.dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("boot terminal directory left behind: %v", err)
	}
	terms := r.snapshot().Status.Terminals
	if len(terms) != 1 || terms[0].State != sbshapi.Exited.String() {
		t.Fatalf("boot entry after finish = %+v", terms)
	}
	// Stopping the boot screen is its normal end, not a failure: no signal
	// death (the terminal's hangup must not kill it) and exit code 0.
	if exit := terms[0].Exit; exit != nil && (exit.Code != 0 || exit.Signal != "") {
		t.Errorf("boot terminal exit = %+v, want code 0 and no signal", exit)
	}
	l, err := claimSocketListener(ctx, spec.SocketFile, 0, nil)
	if err != nil {
		t.Fatalf("reclaim the socket after handover: %v", err)
	}
	_ = l.Close()
}

// TestBootTerminalFailureWithoutAttacherDoesNotHold checks that a setup
// failure with no client attached ends the boot terminal at once.
func TestBootTerminalFailureWithoutAttacherDoesNotHold(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	boot, _, _ := startTestBootTerminal(ctx, t)
	start := time.Now()
	boot.finish(ctx, errors.New("required repo failed"))
	if d := time.Since(start); d >= bootFailedHold {
		t.Errorf("finish held %v with no client attached", d)
	}
}

// TestBootHold checks the failed-scene hold: bounded by its duration, and
// over as soon as no client is attached or the process exits.
func TestBootHold(t *testing.T) {
	newBoot := func(attachers int) *bootTerminal {
		return &bootTerminal{exited: make(chan struct{}), attachers: attachers}
	}
	ctx := context.Background()

	start := time.Now()
	newBoot(1).hold(ctx, 300*time.Millisecond)
	if d := time.Since(start); d < 250*time.Millisecond || d > 2*time.Second {
		t.Errorf("attached hold lasted %v, want about 300ms", d)
	}

	b := newBoot(1)
	go func() {
		time.Sleep(100 * time.Millisecond)
		b.mu.Lock()
		b.attachers = 0
		b.mu.Unlock()
	}()
	start = time.Now()
	b.hold(ctx, 10*time.Second)
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("hold lasted %v after the client detached", d)
	}

	b = newBoot(1)
	close(b.exited)
	start = time.Now()
	b.hold(ctx, 10*time.Second)
	if d := time.Since(start); d > time.Second {
		t.Errorf("hold lasted %v after the process exited", d)
	}
}

// TestBootScreenFramesFitSystemPack guards the pack the boot screen loads.
func TestBootScreenFramesFitSystemPack(t *testing.T) {
	screen, err := newBootScreen()
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range [][2]int{{80, 24}, {30, 8}} {
		g := screen.Frame(time.Second, size[0], size[1], termanim.Status{Phase: "Repos", Step: "app"})
		if g.Cols != size[0] || g.Rows != size[1] || !strings.Contains(strings.ToLower(g.String()), "cloning") {
			t.Errorf("frame %dx%d:\n%s", size[0], size[1], g.String())
		}
	}
}
