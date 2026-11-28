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
	"errors"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/eminwux/kukeon/internal/kukettynotify"
	"github.com/eminwux/kukeon/internal/termanim"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	sbshapi "github.com/eminwux/sbsh/pkg/api"
	"github.com/eminwux/sbsh/pkg/attach"
	sbshterminal "github.com/eminwux/sbsh/pkg/rpcclient/terminal"
	sbshserver "github.com/eminwux/sbsh/pkg/terminal/server"
)

type shownToast struct {
	target sbshserver.Target
	toast  sbshserver.Toast
}

// fakeSurface records the overlays the service asks for.
type fakeSurface struct {
	mu        sync.Mutex
	clients   []sbshserver.ClientInfo
	toasts    []shownToast
	takeovers []*fakeTakeover
}

func (f *fakeSurface) Clients() []sbshserver.ClientInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.clients)
}

func (f *fakeSurface) ShowToast(
	_ context.Context, t sbshserver.Target, toast sbshserver.Toast,
) (sbshserver.ToastID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.toasts = append(f.toasts, shownToast{t, toast})
	return sbshserver.ToastID(len(f.toasts)), nil
}

func (f *fakeSurface) BeginTakeover(
	_ context.Context, _ sbshserver.Target, opts sbshserver.TakeoverOptions,
) (overlayTakeover, error) {
	if opts.Input != sbshserver.InputDrop {
		return nil, errors.New("takeover must drop keystrokes")
	}
	tk := &fakeTakeover{cols: 80, rows: 24, resized: make(chan struct{}, 1)}
	f.mu.Lock()
	f.takeovers = append(f.takeovers, tk)
	f.mu.Unlock()
	return tk, nil
}

func (f *fakeSurface) shown() []shownToast {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.toasts)
}

type fakeTakeover struct {
	mu         sync.Mutex
	cols, rows int
	resized    chan struct{}
	frames     bytes.Buffer
	ended      bool
}

func (t *fakeTakeover) Size() (int, int)         { return t.cols, t.rows }
func (t *fakeTakeover) Resized() <-chan struct{} { return t.resized }

func (t *fakeTakeover) Write(p []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ended {
		return sbshserver.ErrTakeoverEnded
	}
	t.frames.Write(p)
	return nil
}

func (t *fakeTakeover) End() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ended {
		return sbshserver.ErrTakeoverEnded
	}
	t.ended = true
	return nil
}

func newTestOverlays(t *testing.T, enabled bool, clients ...sbshserver.ClientInfo) (*overlayService, *fakeSurface) {
	t.Helper()
	o, err := newOverlayService(v1beta1.ContainerSpec{CellID: "dev"}, "work", enabled, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSurface{clients: clients}
	o.start(f, false)
	return o, f
}

func termDoc(attachers ...string) sbshapi.TerminalDoc {
	return sbshapi.TerminalDoc{Status: sbshapi.TerminalStatus{Attachers: attachers}}
}

func TestOverlaysEnabled(t *testing.T) {
	cases := []struct {
		tty  *v1beta1.ContainerTty
		want bool
	}{
		{nil, true},
		{&v1beta1.ContainerTty{}, true},
		{&v1beta1.ContainerTty{Overlays: v1beta1.OverlaysOn}, true},
		{&v1beta1.ContainerTty{Overlays: v1beta1.OverlaysOff}, false},
	}
	for _, c := range cases {
		if got := overlaysEnabled(v1beta1.ContainerSpec{Tty: c.tty}); got != c.want {
			t.Errorf("tty %+v: got %v, want %v", c.tty, got, c.want)
		}
	}
}

func TestDiffAttachers(t *testing.T) {
	cases := []struct {
		name         string
		prev, cur    []string
		joined, left []string
		attached     int
	}{
		{name: "first attach", cur: []string{"a"}, joined: []string{"a"}, attached: 1},
		{name: "join", prev: []string{"a"}, cur: []string{"a", "b"}, joined: []string{"b"}, attached: 2},
		{name: "leave", prev: []string{"a", "b"}, cur: []string{"a"}, left: []string{"b"}, attached: 1},
		{
			name: "several changes at once", prev: []string{"a", "b"}, cur: []string{"b", "c", "d"},
			joined: []string{"c", "d"}, left: []string{"a"}, attached: 3,
		},
		{name: "no change", prev: []string{"a"}, cur: []string{"a"}, attached: 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := diffAttachers(c.prev, c.cur)
			if !slices.Equal(got.joined, c.joined) || !slices.Equal(got.left, c.left) || got.attached != c.attached {
				t.Errorf("got %+v, want joined %v left %v attached %d", got, c.joined, c.left, c.attached)
			}
		})
	}
}

func TestAttachToast(t *testing.T) {
	cases := []struct {
		name      string
		prev, cur []string
		want      string
		except    []sbshapi.ID
	}{
		{name: "first attach tells nobody", cur: []string{"a"}},
		{
			name: "join tells the others", prev: []string{"a"}, cur: []string{"a", "b"},
			want: "another client attached · 2 attached", except: []sbshapi.ID{"b"},
		},
		{
			name: "leave tells the rest",
			prev: []string{"a", "b"},
			cur:  []string{"a"},
			want: "a client detached · 1 attached",
		},
		{name: "last client leaving tells nobody", prev: []string{"a"}},
		{
			name: "joins and a leave at once", prev: []string{"a", "b"}, cur: []string{"b", "c", "d"},
			want: "another client attached · 3 attached", except: []sbshapi.ID{"c", "d"},
		},
		{name: "two clients joining an empty terminal", cur: []string{"a", "b"}},
		{name: "no change", prev: []string{"a"}, cur: []string{"a"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			target, toast, ok := attachToast(diffAttachers(c.prev, c.cur))
			if c.want == "" {
				if ok {
					t.Fatalf("got toast %q, want none", toast.Lines)
				}
				return
			}
			if !ok || len(toast.Lines) != 1 || toast.Lines[0] != c.want {
				t.Fatalf("got %v (ok %v), want %q", toast.Lines, ok, c.want)
			}
			if !target.All || !slices.Equal(target.Except, c.except) {
				t.Errorf("target %+v, want all except %v", target, c.except)
			}
			if toast.TTL != termanim.AttachNoticeTTL {
				t.Errorf("ttl %v, want %v", toast.TTL, termanim.AttachNoticeTTL)
			}
		})
	}
}

func TestObserveShowsAttachToasts(t *testing.T) {
	o, f := newTestOverlays(t, true)
	o.observe(termDoc())
	o.observe(termDoc("a"))
	o.observe(termDoc("a", "b"))
	o.observe(termDoc("b"))
	got := f.shown()
	if len(got) != 2 {
		t.Fatalf("got %d toasts, want 2: %+v", len(got), got)
	}
	if got[0].toast.Lines[0] != termanim.AttachedNotice(2) || !slices.Equal(got[0].target.Except, []sbshapi.ID{"b"}) {
		t.Errorf("first toast %+v", got[0])
	}
	if got[1].toast.Lines[0] != termanim.DetachedNotice(1) {
		t.Errorf("second toast %+v", got[1])
	}
}

func TestObserveQuietAndDisabled(t *testing.T) {
	off, f := newTestOverlays(t, false)
	off.observe(termDoc("a"))
	off.observe(termDoc("a", "b"))
	if n := len(f.shown()); n != 0 {
		t.Errorf("overlays off: %d toasts shown", n)
	}

	quiet, err := newOverlayService(v1beta1.ContainerSpec{}, "work", true, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	quiet.now = func() time.Time { return now }
	qf := &fakeSurface{}
	quiet.start(qf, true)
	quiet.observe(termDoc("a"))
	quiet.observe(termDoc("a", "b"))
	if n := len(qf.shown()); n != 0 {
		t.Errorf("handover window: %d toasts shown", n)
	}
	now = now.Add(handoverQuiet)
	quiet.observe(termDoc("a", "b", "c"))
	if n := len(qf.shown()); n != 1 {
		t.Errorf("after the handover window: %d toasts shown, want 1", n)
	}
}

func TestNotifyRejectsUnknownEvents(t *testing.T) {
	o, f := newTestOverlays(t, true, sbshserver.ClientInfo{ID: "a"})
	err := notifyRPC{o}.Notify(kukettynotify.NotifyArgs{Event: "reboot"}, &kukettynotify.NotifyReply{})
	if !errors.Is(err, kukettynotify.ErrUnknownEvent) {
		t.Fatalf("got %v, want ErrUnknownEvent", err)
	}
	if len(f.shown()) != 0 || len(f.takeovers) != 0 {
		t.Error("an unknown event drew an overlay")
	}
	// Overlays off still rejects what it does not know.
	off, _ := newTestOverlays(t, false)
	if err = off.notify(context.Background(), kukettynotify.NotifyArgs{Event: ""}); err == nil {
		t.Error("overlays off accepted an empty event")
	}
}

func TestNotifyOutOfSyncToast(t *testing.T) {
	o, f := newTestOverlays(t, true, sbshserver.ClientInfo{ID: "a"})
	reason := "image\x1b[2J changed\x07\u009b" + strings.Repeat("x", 300)
	err := o.notify(context.Background(), kukettynotify.NotifyArgs{Event: kukettynotify.EventOutOfSync, Reason: reason})
	if err != nil {
		t.Fatal(err)
	}
	got := f.shown()
	if len(got) != 1 || !got[0].target.All {
		t.Fatalf("got %+v, want one toast for every client", got)
	}
	line := got[0].toast.Lines[0]
	if !strings.HasPrefix(line, "config changed · OutOfSync: image[2J changed") {
		t.Errorf("line %q", line)
	}
	if strings.ContainsAny(line, "\x1b\x07\u009b") {
		t.Errorf("control bytes survived: %q", line)
	}
	if n := len(line) - len("config changed · OutOfSync: "); n > kukettynotify.MaxReasonBytes {
		t.Errorf("reason is %d bytes, want at most %d", n, kukettynotify.MaxReasonBytes)
	}
	if got[0].toast.TTL != termanim.OutOfSyncNoticeTTL || got[0].toast.Style != sbshserver.ToastWarning {
		t.Errorf("toast %+v", got[0].toast)
	}
}

var ansiSeq = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

func TestNotifyStoppingTakeover(t *testing.T) {
	for _, c := range []struct {
		event kukettynotify.Event
		want  string
	}{
		{kukettynotify.EventStopping, "Stopping dev…"},
		{kukettynotify.EventKilling, "Killing dev…"},
		{kukettynotify.EventRestarting, "Restarting dev…"},
	} {
		t.Run(string(c.event), func(t *testing.T) {
			o, f := newTestOverlays(t, true, sbshserver.ClientInfo{ID: "a"})
			start := time.Now()
			if err := o.notify(context.Background(), kukettynotify.NotifyArgs{Event: c.event}); err != nil {
				t.Fatal(err)
			}
			if d := time.Since(start); d < termanim.StoppingDuration || d > kukettynotify.Timeout {
				t.Errorf("takeover took %v, want about %v", d, termanim.StoppingDuration)
			}
			if len(f.takeovers) != 1 {
				t.Fatalf("got %d takeovers, want 1", len(f.takeovers))
			}
			tk := f.takeovers[0]
			if !tk.ended {
				t.Error("takeover was not ended")
			}
			if text := ansiSeq.ReplaceAllString(tk.frames.String(), ""); !strings.Contains(text, c.want) {
				t.Errorf("frames do not name the action %q", c.want)
			}
		})
	}
}

func TestNotifySkipsWithoutOverlayClients(t *testing.T) {
	cases := map[string][]sbshserver.ClientInfo{
		"nobody attached":     nil,
		"only opted-out ones": {{ID: "web", NoOverlays: true}},
	}
	for name, clients := range cases {
		t.Run(name, func(t *testing.T) {
			o, f := newTestOverlays(t, true, clients...)
			start := time.Now()
			if err := o.notify(context.Background(), kukettynotify.NotifyArgs{Event: kukettynotify.EventKilling}); err != nil {
				t.Fatal(err)
			}
			if len(f.takeovers) != 0 {
				t.Error("takeover begun with no client to show it")
			}
			if d := time.Since(start); d > 100*time.Millisecond {
				t.Errorf("notify took %v", d)
			}
		})
	}
	off, f := newTestOverlays(t, false, sbshserver.ClientInfo{ID: "a"})
	if err := off.notify(context.Background(), kukettynotify.NotifyArgs{Event: kukettynotify.EventStopping}); err != nil {
		t.Errorf("overlays off: %v", err)
	}
	if len(f.takeovers) != 0 || len(f.shown()) != 0 {
		t.Error("overlays off drew an overlay")
	}
}

// syncBuffer collects what an attached client's terminal receives.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// text is the received output without escape sequences.
func (b *syncBuffer) text() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return ansiSeq.ReplaceAllString(b.buf.String(), "")
}

// attachTestClient attaches an interactive client to socket through a pty,
// as kuke attach does, and returns what its terminal receives.
func attachTestClient(ctx context.Context, t *testing.T, socket string, noOverlays bool) *syncBuffer {
	t.Helper()
	master, slave, err := pty.Open()
	if err != nil {
		t.Skipf("no pty: %v", err)
	}
	if err = pty.Setsize(master, &pty.Winsize{Cols: 100, Rows: 30}); err != nil {
		t.Fatal(err)
	}
	out := &syncBuffer{}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = attach.Run(ctx, attach.Options{
			SocketPath: socket, Stdin: slave, Stdout: slave, Stderr: slave,
			DisableOverlays: noOverlays, Logger: discardLogger(),
		})
	}()
	go func() { _, _ = io.Copy(out, master) }()
	t.Cleanup(func() {
		cancel()
		<-done
		_ = slave.Close()
		_ = master.Close()
	})
	return out
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestOverlaysNeverReachTheWorkload drives a real sbsh terminal under
// serveTerminal with three attached clients, one of them opted out, and
// checks that the attach toast and the Kukeon.Notify notices reach the
// clients that take overlays and nothing else: not the opted-out client,
// the capture file (kuke log, the recording) or Screenshot (issue #1787).
func TestOverlaysNeverReachTheWorkload(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	r, _, done, spec := startServeTerminalSpec(ctx, t, "printf 'workload-ready\\n'; sleep 30")
	attachers := func() int {
		terms := r.snapshot().Status.Terminals
		if len(terms) != 1 || terms[0].State != sbshapi.Ready.String() {
			return -1
		}
		return len(terms[0].Attachers)
	}
	waitFor(t, "the terminal to be ready", func() bool { return attachers() == 0 })

	a := attachTestClient(ctx, t, spec.SocketFile, false)
	waitFor(
		t,
		"the first attach",
		func() bool { return attachers() == 1 && strings.Contains(a.text(), "workload-ready") },
	)
	b := attachTestClient(ctx, t, spec.SocketFile, false)
	waitFor(t, "the second attach", func() bool { return attachers() == 2 })
	waitFor(t, "the attach toast on the first client", func() bool {
		return strings.Contains(a.text(), termanim.AttachedNotice(2))
	})
	web := attachTestClient(ctx, t, spec.SocketFile, true)
	waitFor(t, "the opted-out attach", func() bool {
		return attachers() == 3 && strings.Contains(web.text(), "workload-ready")
	})
	waitFor(t, "the third attach toast", func() bool {
		return strings.Contains(a.text(), termanim.AttachedNotice(3)) &&
			strings.Contains(b.text(), termanim.AttachedNotice(3))
	})
	if strings.Contains(b.text(), termanim.AttachedNotice(2)) {
		t.Error("the client that attached saw its own attach toast")
	}

	if err := kukettynotify.Notify(ctx, spec.SocketFile, kukettynotify.NotifyArgs{
		Event: kukettynotify.EventOutOfSync, Reason: "image changed",
	}); err != nil {
		t.Fatalf("notify outOfSync: %v", err)
	}
	start := time.Now()
	if err := kukettynotify.Notify(ctx, spec.SocketFile, kukettynotify.NotifyArgs{
		Event: kukettynotify.EventStopping,
	}); err != nil {
		t.Fatalf("notify stopping: %v", err)
	}
	if d := time.Since(start); d > kukettynotify.Timeout {
		t.Errorf("stopping takeover took %v, over %v", d, kukettynotify.Timeout)
	}
	err := kukettynotify.Notify(ctx, spec.SocketFile, kukettynotify.NotifyArgs{Event: "reboot"})
	if err == nil || !strings.Contains(err.Error(), kukettynotify.ErrUnknownEvent.Error()) {
		t.Errorf("unknown event: got %v", err)
	}
	notices := []string{"OutOfSync", "Stopping dev", "another client attached"}
	for name, c := range map[string]*syncBuffer{"first": a, "second": b} {
		waitFor(t, "the notices on the "+name+" client", func() bool {
			text := c.text()
			return strings.Contains(text, "config changed · OutOfSync: image changed") &&
				strings.Contains(text, "Stopping dev…")
		})
	}

	var shot sbshapi.ScreenshotResult
	if err = sbshterminal.NewUnix(spec.SocketFile, discardLogger()).
		Screenshot(ctx, &sbshapi.ScreenshotArgs{}, &shot); err != nil {
		t.Fatalf("screenshot: %v", err)
	}
	capture, err := os.ReadFile(spec.CaptureFile)
	if err != nil {
		t.Fatalf("read capture: %v", err)
	}
	if !strings.Contains(shot.Text, "workload-ready") || !strings.Contains(string(capture), "workload-ready") {
		t.Fatalf("workload output missing: screenshot %q, capture %q", shot.Text, capture)
	}
	for _, n := range notices {
		if strings.Contains(shot.Text, n) {
			t.Errorf("screenshot contains %q:\n%s", n, shot.Text)
		}
		if strings.Contains(string(capture), n) {
			t.Errorf("capture contains %q", n)
		}
		if strings.Contains(web.text(), n) {
			t.Errorf("the opted-out client received %q", n)
		}
	}

	cancel()
	if err = waitServeTerminal(t, done); err != nil {
		t.Errorf("serveTerminal after cancel = %v", err)
	}
}
