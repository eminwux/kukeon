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
	"io"
	"strconv"
	"strings"
	"time"
)

// Escape sequences the Player writes.
const (
	seqAltScreenOn  = "\x1b[?1049h"
	seqAltScreenOff = "\x1b[?1049l"
	seqHideCursor   = "\x1b[?25l"
	seqShowCursor   = "\x1b[?25h"
	seqClear        = "\x1b[2J"
	seqReset        = "\x1b[0m"
	// seqSyncBegin / seqSyncEnd bracket a frame in synchronized output
	// (DEC private mode 2026): a supporting terminal paints the frame at
	// once, any other terminal ignores the mode.
	seqSyncBegin = "\x1b[?2026h"
	seqSyncEnd   = "\x1b[?2026l"
)

// MaxFPS is the highest frame rate Run draws at.
const MaxFPS = 15

// FrameInterval is the shortest time between two frames Run draws.
const FrameInterval = time.Second / MaxFPS

// Player writes frames to a terminal. Each Render writes only the cells that
// changed since the previous frame; a frame of another size is drawn in full.
// A Player is not safe for concurrent use.
type Player struct {
	w     io.Writer
	depth ColorDepth
	prev  *Grid
}

// NewPlayer returns a player that writes to w at color depth d.
func NewPlayer(w io.Writer, d ColorDepth) *Player {
	return &Player{w: w, depth: d}
}

// Start enters the alternate screen and hides the cursor. The next frame is
// drawn in full.
func (p *Player) Start() error {
	p.prev = nil
	_, err := io.WriteString(p.w, seqAltScreenOn+seqHideCursor+seqReset+seqClear)
	return err
}

// Stop resets the style, shows the cursor and leaves the alternate screen,
// which brings back what the terminal showed before Start.
func (p *Player) Stop() error {
	p.prev = nil
	_, err := io.WriteString(p.w, seqReset+seqShowCursor+seqAltScreenOff)
	return err
}

// Render writes the difference between g and the previous frame. A frame
// identical to the previous one writes nothing at all.
func (p *Player) Render(g Grid) error {
	var body bytes.Buffer
	prev := p.prev
	if prev == nil || prev.Cols != g.Cols || prev.Rows != g.Rows {
		// First frame or a resize: clear, then diff against a blank screen.
		body.WriteString(seqReset + seqClear)
		blankGrid := NewGrid(g.Cols, g.Rows)
		prev = &blankGrid
	}
	writeDiff(&body, *prev, g, p.depth)
	if body.Len() == 0 {
		return nil
	}
	saved := Grid{Cols: g.Cols, Rows: g.Rows, Cells: append([]Cell(nil), g.Cells...)}
	p.prev = &saved
	var out bytes.Buffer
	out.Grow(body.Len() + len(seqSyncBegin) + len(seqSyncEnd) + len(seqReset))
	out.WriteString(seqSyncBegin)
	out.Write(body.Bytes())
	out.WriteString(seqReset + seqSyncEnd)
	_, err := p.w.Write(out.Bytes())
	return err
}

// writeDiff appends to b the cursor moves, styles and characters that turn
// prev into next. Both grids have the same size.
func writeDiff(b *bytes.Buffer, prev, next Grid, d ColorDepth) {
	curX, curY := -1, -1
	var curStyle Style
	styleKnown := false
	for y := range next.Rows {
		for x := range next.Cols {
			c := next.At(x, y)
			if c == prev.At(x, y) {
				continue
			}
			if x != curX || y != curY {
				b.WriteString("\x1b[" + strconv.Itoa(y+1) + ";" + strconv.Itoa(x+1) + "H")
			}
			if !styleKnown || c.Style != curStyle {
				b.WriteString(sgr(c.Style, d))
				curStyle, styleKnown = c.Style, true
			}
			b.WriteRune(c.Rune)
			curX, curY = x+1, y
		}
	}
}

// WriteStatic writes g once, on the normal screen at the cursor, as plain
// lines: no cursor moves, no alternate screen, so the frame stays in the
// terminal's scrollback. Trailing blanks of each row are dropped and the
// style is reset at the end of every line.
func WriteStatic(w io.Writer, g Grid, d ColorDepth) error {
	var b strings.Builder
	for y := range g.Rows {
		end := g.Cols
		for end > 0 && g.At(end-1, y) == blank {
			end--
		}
		var cur Style
		for x := range end {
			c := g.At(x, y)
			if c.Style != cur {
				b.WriteString(sgr(c.Style, d))
				cur = c.Style
			}
			b.WriteRune(c.Rune)
		}
		if cur != (Style{}) {
			b.WriteString(seqReset)
		}
		b.WriteString("\r\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// RunOptions is what Run plays.
type RunOptions struct {
	// Scene computes each frame.
	Scene Scene
	// Size returns the terminal size in cells.
	Size func() (cols, rows int)
	// Status returns what the frame shows; nil shows a zero Status.
	Status func() Status
	// Resize, when not nil, signals a terminal size change: the scene is laid
	// out again without waiting for the next tick, within the frame cap.
	Resize <-chan struct{}
	// Tick, when not nil, replaces the FrameInterval ticker. Tests drive it.
	Tick <-chan time.Time
	// Now, when not nil, replaces time.Now. Tests drive it.
	Now func() time.Time
	// Reduced draws every frame at elapsed time zero: the screen still
	// follows the status and the size, but nothing moves
	// (prefers-reduced-motion).
	Reduced bool
}

// Run draws opts.Scene until ctx is done, at most MaxFPS frames a second,
// and returns ctx's error, or the first write error (an attacher that went
// away). It neither enters nor leaves the alternate screen: callers pair it
// with Start and Stop.
func (p *Player) Run(ctx context.Context, opts RunOptions) error {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	tick := opts.Tick
	if tick == nil {
		t := time.NewTicker(FrameInterval)
		defer t.Stop()
		tick = t.C
	}
	status := opts.Status
	if status == nil {
		status = func() Status { return Status{} }
	}
	start := now()
	var last time.Time
	drawn := false
	draw := func() error {
		t := now()
		if drawn && t.Sub(last) < FrameInterval {
			// Over the cap: the next tick draws the new size.
			return nil
		}
		last, drawn = t, true
		elapsed := t.Sub(start)
		if opts.Reduced {
			elapsed = 0
		}
		cols, rows := opts.Size()
		return p.Render(opts.Scene.Frame(elapsed, cols, rows, status()))
	}
	if err := draw(); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick:
		case <-opts.Resize:
		}
		if err := draw(); err != nil {
			return err
		}
	}
}
