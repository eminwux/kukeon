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

package termanim

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hinshun/vt10x"
)

// vtColor maps a cell color at Depth16 to the color vt10x records. Like
// most terminals, vt10x shows a bold basic foreground in its bright variant.
func vtColor(c Color, def vt10x.Color, bold bool) vt10x.Color {
	if !c.Set {
		return def
	}
	if bold && c.Basic < brightOffset {
		return vt10x.Color(c.Basic + brightOffset)
	}
	return vt10x.Color(c.Basic)
}

// assertScreen checks that the emulated terminal shows g.
func assertScreen(t *testing.T, vt vt10x.Terminal, g Grid) {
	t.Helper()
	vt.Lock()
	defer vt.Unlock()
	for y := range g.Rows {
		for x := range g.Cols {
			want := g.At(x, y)
			got := vt.Cell(x, y)
			if got.Char != want.Rune {
				t.Fatalf("cell %d,%d = %q, want %q", x, y, got.Char, want.Rune)
			}
			if fg := vtColor(want.FG, vt10x.DefaultFG, want.Attr&AttrBold != 0); got.FG != fg {
				t.Fatalf("cell %d,%d fg = %d, want %d", x, y, got.FG, fg)
			}
			if bg := vtColor(want.BG, vt10x.DefaultBG, false); got.BG != bg {
				t.Fatalf("cell %d,%d bg = %d, want %d", x, y, got.BG, bg)
			}
		}
	}
}

// TestPlayerThroughEmulator feeds the player's output for a sequence of
// frames, a resize included, into a VT emulator and compares the screen
// with the intended grid after each.
func TestPlayerThroughEmulator(t *testing.T) {
	boot, _ := MustLoadPack(LayerSystem, DefaultPack).Scene(SceneBoot)
	st := goldenStatus()
	vt := vt10x.New(vt10x.WithSize(80, 24))
	p := NewPlayer(vt, Depth16)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	for _, at := range []time.Duration{0, 300 * time.Millisecond, 700 * time.Millisecond} {
		g := boot.Frame(at, 80, 24, st)
		if err := p.Render(g); err != nil {
			t.Fatal(err)
		}
		assertScreen(t, vt, g)
	}
	st.Phase, st.Step = "Stages", "stage 1"
	g := boot.Frame(time.Second, 80, 24, st)
	if err := p.Render(g); err != nil {
		t.Fatal(err)
	}
	assertScreen(t, vt, g)

	// Resize: the emulator and the frame both shrink, and the frame is
	// drawn in full.
	vt.Resize(50, 12)
	g = boot.Frame(time.Second, 50, 12, st)
	if err := p.Render(g); err != nil {
		t.Fatal(err)
	}
	assertScreen(t, vt, g)
	if err := p.Stop(); err != nil {
		t.Fatal(err)
	}
	if !vt.CursorVisible() {
		t.Error("cursor still hidden after Stop")
	}
}

func TestRenderUnchangedFrameWritesNothing(t *testing.T) {
	boot, _ := MustLoadPack(LayerSystem, DefaultPack).Scene(SceneBoot)
	var out bytes.Buffer
	p := NewPlayer(&out, Depth16)
	g := boot.Frame(0, 80, 24, goldenStatus())
	if err := p.Render(g); err != nil {
		t.Fatal(err)
	}
	if out.Len() == 0 {
		t.Fatal("first frame wrote nothing")
	}
	out.Reset()
	if err := p.Render(boot.Frame(0, 80, 24, goldenStatus())); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Fatalf("unchanged frame wrote %q", out.String())
	}
}

func TestRenderWrapsSynchronizedOutput(t *testing.T) {
	var out bytes.Buffer
	p := NewPlayer(&out, DepthMono)
	g := NewGrid(10, 2)
	g.Text(0, 0, "hi", Style{FG: RGB(0xff0000, 9)})
	if err := p.Render(g); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if !strings.HasPrefix(s, seqSyncBegin) || !strings.HasSuffix(s, seqSyncEnd) {
		t.Fatalf("frame not bracketed by synchronized output: %q", s)
	}
	if strings.Contains(s, "31") || strings.Contains(s, "91") {
		t.Fatalf("monochrome frame carries a color: %q", s)
	}
}

func TestRenderOnlyChangedCells(t *testing.T) {
	var out bytes.Buffer
	p := NewPlayer(&out, DepthMono)
	g := NewGrid(20, 5)
	g.Text(0, 0, "aaaa", Style{})
	_ = p.Render(g)
	out.Reset()
	g2 := NewGrid(20, 5)
	g2.Text(0, 0, "aaba", Style{})
	_ = p.Render(g2)
	body := strings.TrimSuffix(strings.TrimPrefix(out.String(), seqSyncBegin), seqReset+seqSyncEnd)
	if body != "\x1b[1;3H\x1b[0mb" {
		t.Fatalf("diff = %q", body)
	}
}

func TestStartStopSequences(t *testing.T) {
	var out bytes.Buffer
	p := NewPlayer(&out, Depth16)
	_ = p.Start()
	if !strings.Contains(out.String(), seqAltScreenOn) || !strings.Contains(out.String(), seqHideCursor) {
		t.Fatalf("Start = %q", out.String())
	}
	out.Reset()
	_ = p.Stop()
	if !strings.Contains(out.String(), seqAltScreenOff) || !strings.Contains(out.String(), seqShowCursor) {
		t.Fatalf("Stop = %q", out.String())
	}
}

func TestWriteStaticStaysOnNormalScreen(t *testing.T) {
	exit, _ := MustLoadPack(LayerUI, DefaultPack).Scene(SceneExit)
	var out bytes.Buffer
	g := exit.Frame(0, 80, 24, Status{Cell: "dev", Outcome: OutcomeDetached, Hint: "kuke attach dev"})
	if err := WriteStatic(&out, g, Depth16); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	for _, seq := range []string{seqAltScreenOn, seqClear, "H"} {
		if strings.Contains(s, seq) {
			t.Errorf("static frame contains %q: %q", seq, s)
		}
	}
	if strings.Count(s, "\r\n") != 2 {
		t.Errorf("static frame has %d lines, want 2: %q", strings.Count(s, "\r\n"), s)
	}
}

// countingScene counts the frames Run asks for.
type countingScene struct {
	mu sync.Mutex
	n  int
}

func (c *countingScene) Frame(elapsed time.Duration, cols, rows int, _ Status) Grid {
	c.mu.Lock()
	c.n++
	n := c.n
	c.mu.Unlock()
	g := NewGrid(cols, rows)
	g.Text(0, 0, elapsed.String()+string(rune('a'+n%26)), Style{})
	return g
}

func (c *countingScene) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

// TestRunCapsFrameRate drives Run with a fake clock: a burst of resizes at
// one instant draws a single frame, and the next frame waits for
// FrameInterval to pass.
func TestRunCapsFrameRate(t *testing.T) {
	var mu sync.Mutex
	now := time.Unix(1000, 0)
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }

	scene := &countingScene{}
	tick := make(chan time.Time)
	resize := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	var out bytes.Buffer
	p := NewPlayer(&out, DepthMono)
	go func() {
		done <- p.Run(ctx, RunOptions{
			Scene:  scene,
			Size:   func() (int, int) { return 40, 10 },
			Tick:   tick,
			Resize: resize,
			Now:    clock,
		})
	}()
	waitFor := func(want int) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for scene.count() != want {
			if time.Now().After(deadline) {
				t.Fatalf("frames = %d, want %d", scene.count(), want)
			}
			time.Sleep(time.Millisecond)
		}
	}
	waitFor(1) // the first frame is drawn at once
	for range 5 {
		resize <- struct{}{}
	}
	tick <- now
	// Unbuffered sends return once Run has received them; one more send
	// makes sure the last event was handled.
	resize <- struct{}{}
	if got := scene.count(); got != 1 {
		t.Fatalf("frames within one interval = %d, want 1", got)
	}
	advance(FrameInterval - time.Millisecond)
	tick <- now
	resize <- struct{}{}
	if got := scene.count(); got != 1 {
		t.Fatalf("frames before FrameInterval passed = %d, want 1", got)
	}
	advance(time.Millisecond)
	tick <- now
	waitFor(2)
	cancel()
	if err := <-done; err == nil {
		t.Fatal("Run returned nil after cancel")
	}
}

func TestRunReducedMotionIsStatic(t *testing.T) {
	boot, _ := MustLoadPack(LayerSystem, DefaultPack).Scene(SceneBoot)
	now := time.Unix(1000, 0)
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	tick := make(chan time.Time)
	var out bytes.Buffer
	var outMu sync.Mutex
	w := writerFunc(func(b []byte) (int, error) { outMu.Lock(); defer outMu.Unlock(); return out.Write(b) })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- NewPlayer(w, Depth16).Run(ctx, RunOptions{
			Scene: boot, Size: func() (int, int) { return 80, 24 },
			Status: goldenStatus, Tick: tick, Now: clock, Reduced: true,
		})
	}()
	for range 3 {
		mu.Lock()
		now = now.Add(time.Second)
		mu.Unlock()
		tick <- now
	}
	tick <- now // the previous tick has been drawn once this send returns
	cancel()
	<-done
	outMu.Lock()
	defer outMu.Unlock()
	if n := strings.Count(out.String(), seqSyncBegin); n != 1 {
		t.Fatalf("reduced motion wrote %d frames, want 1", n)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }
