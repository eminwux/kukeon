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
	"strconv"
	"strings"
	"time"
)

// Status is what a frame shows about the cell and container.
type Status struct {
	Cell, Realm, Space, Stack string
	Container, Image          string
	// Uptime is how long the container has been running, when known.
	Uptime time.Duration
	// Phase is the supervisor phase (Config, Repos, Stages, Running,
	// Exited) or, before kuketty runs, the client-side wait (Pulling,
	// Unpacking, Pending, Created).
	Phase string
	// Step is the repo or stage in progress, or the image being pulled.
	Step string
	// Pull is the image pull's progress, for the starting scene.
	Pull *PullProgress
	// Error is the failure the failed scene names.
	Error string
	// ExitCode is the container's exit code, when it has one.
	ExitCode *int
	// Outcome is how the session ended, for the exit scene.
	Outcome Outcome
	// Hint is a command the exit scene suggests (how to reattach).
	Hint string
	// Action is what the stopping scene names: ActionStopping,
	// ActionKilling or ActionRestarting.
	Action Action
}

// PullProgress is how far an image pull is.
type PullProgress struct {
	// BytesTotal is 0 until the image's size is known.
	BytesDone, BytesTotal int64
	// BytesPerSecond is the download rate, 0 when unknown.
	BytesPerSecond int64
	// Stalled reports a pull that has made no progress for StalledFor.
	Stalled    bool
	StalledFor time.Duration
}

// Action is the teardown the stopping scene announces.
type Action string

// Teardowns the stopping scene covers (issue #1787).
const (
	ActionStopping   Action = "stopping"
	ActionKilling    Action = "killing"
	ActionRestarting Action = "restarting"
)

// Outcome is how an attach session ended.
type Outcome string

// Session outcomes the exit scene covers.
const (
	OutcomeDetached       Outcome = "detached"
	OutcomeExited         Outcome = "exited"
	OutcomeStopped        Outcome = "stopped"
	OutcomeConnectionLost Outcome = "connection lost"
)

// Scene computes the frame shown elapsed after the scene started on a
// cols×rows terminal. Frame must not keep the returned grid.
type Scene interface {
	Frame(elapsed time.Duration, cols, rows int, st Status) Grid
}

// Tier is how much of a scene fits the terminal.
type Tier int

// Size tiers, from the smallest terminal up.
const (
	// TierLine is a single status line.
	TierLine Tier = iota
	// TierCompact is the wordmark above the status text.
	TierCompact
	// TierFull is the mark above the status text.
	TierFull
)

func (t Tier) String() string {
	switch t {
	case TierLine:
		return "line"
	case TierCompact:
		return "compact"
	case TierFull:
		return "full"
	default:
		return "tier(" + strconv.Itoa(int(t)) + ")"
	}
}

// Below LineMinCols columns or LineMinRows rows a scene is a single line.
const (
	LineMinCols = 40
	LineMinRows = 10
)

// Text block geometry: a gap row and up to maxTextLines lines below the mark
// or wordmark. fullTextRows is the rows the full tier leaves for the gap, the
// text and the margins: a margin row above and below four lines, one margin
// row in all with a fifth (the starting scene's pull bar). The compact tier's
// wordmark, gap and five lines take 9 of its at least LineMinRows rows.
const (
	maxTextLines = 5
	fullTextRows = 7
)

// Animation timing.
const (
	spinnerStep   = 100 * time.Millisecond
	shimmerPeriod = 2500 * time.Millisecond
	shimmerSweep  = 1500 * time.Millisecond
	shimmerBand   = 3
	pulsePeriod   = 1200 * time.Millisecond
)

//nolint:gochecknoglobals // constant table
var spinnerFrames = []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")

func spinner(elapsed time.Duration) rune {
	return spinnerFrames[int(elapsed/spinnerStep)%len(spinnerFrames)]
}

// phaseLabels describe the supervisor phases and the client-side waits.
//
//nolint:gochecknoglobals // constant table
var phaseLabels = map[string]string{
	"":           "starting",
	phasePulling: "pulling image",
	"Unpacking":  "unpacking image",
	"Pending":    "waiting for the cell",
	"Created":    "waiting for the container to start",
	"Config":     "reading the configuration",
	"Repos":      "cloning repositories",
	"Stages":     "running setup stages",
	"Running":    "starting the workload",
	"Exited":     "exited",
}

// phasePulling is the phase the starting scene draws a progress bar in.
const phasePulling = "Pulling"

// PhaseLabel describes phase for a status line; an unknown phase is shown
// as is.
func PhaseLabel(phase string) string {
	if l, ok := phaseLabels[phase]; ok {
		return l
	}
	return phase
}

func describe(phase, step string) string {
	s := PhaseLabel(phase)
	if step != "" {
		s += " · " + step
	}
	return s
}

func identity(st Status) string {
	parts := make([]string, 0, 4) //nolint:mnd // realm/space/stack/cell
	for _, p := range []string{st.Realm, st.Space, st.Stack, st.Cell} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	s := strings.Join(parts, "/")
	if st.Container != "" {
		if s != "" {
			s += " · "
		}
		s += st.Container
	}
	return s
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// textLine is one line of a scene's text block.
type textLine struct {
	s  string
	st Style
}

// layout draws a scene in the tier cols×rows gets: the mark (colored by
// color) or the wordmark above lines, or the single line summary.
func (p *Pack) layout(cols, rows int, lines []textLine, color pixelColor, summary textLine) Grid {
	g := NewGrid(cols, rows)
	kept := lines[:0:0]
	for _, l := range lines {
		if l.s != "" {
			kept = append(kept, l)
		}
	}
	if len(kept) > maxTextLines {
		kept = kept[:maxTextLines]
	}
	var m mask
	scale := 1
	switch p.Tier(cols, rows) {
	case TierLine:
		g.Center(rows/2, summary.s, summary.st) //nolint:mnd // middle row
		return g
	case TierFull:
		m = p.mark
		scale = markScale(m, cols, rows-fullTextRows)
	case TierCompact:
		m = wordmark(wordmarkText)
		color = wordmarkColor(color)
	}
	markRows := (m.h*scale + 1) / pixelsPerRow
	block := markRows + 1 + len(kept)
	top := max((rows-block)/2, 0)      //nolint:mnd // center vertically
	left := max((cols-m.w*scale)/2, 0) //nolint:mnd // center horizontally
	drawMask(g, m, scale, left, top, color)
	for i, l := range kept {
		g.Center(top+markRows+1+i, l.s, l.st)
	}
	return g
}

// wordmarkColor draws the one-tone wordmark in the scene's inner tone.
func wordmarkColor(color pixelColor) pixelColor {
	return func(x, y int, tone uint8) (Color, bool) {
		if tone == toneOff {
			return Color{}, false
		}
		return color(x, y, toneInner)
	}
}

// shimmer reports whether pixel x, y is inside the highlight band that sweeps
// diagonally across a w×h image once every shimmerPeriod. At elapsed zero the
// band is still outside the image.
func shimmer(elapsed time.Duration, x, y, w, h int) bool {
	t := elapsed % shimmerPeriod
	if t >= shimmerSweep {
		return false
	}
	span := w + h + shimmerBand + shimmerBand
	pos := -shimmerBand + int(int64(span)*int64(t)/int64(shimmerSweep))
	d := x + y - pos
	return d > -shimmerBand && d < shimmerBand
}

// toneColors colors a mask's tones, with a shimmer band in highlight.
func toneColors(outer, inner, highlight Color, elapsed time.Duration, w, h int, shine bool) pixelColor {
	return func(x, y int, tone uint8) (Color, bool) {
		switch tone {
		case toneOff:
			return Color{}, false
		case toneOuter:
			if shine && shimmer(elapsed, x, y, w, h) {
				return highlight, true
			}
			return outer, true
		default:
			if shine && shimmer(elapsed, x, y, w, h) {
				return highlight, true
			}
			return inner, true
		}
	}
}

// sceneKinds builds each scene a pack can list.
//
//nolint:gochecknoglobals // constant table
var sceneKinds = map[string]func(*Pack) Scene{
	SceneBoot:     func(p *Pack) Scene { return bootScene{p} },
	SceneFailed:   func(p *Pack) Scene { return failedScene{p} },
	SceneStarting: func(p *Pack) Scene { return startingScene{p} },
	SceneExit:     func(p *Pack) Scene { return exitScene{p} },
	SceneStopping: func(p *Pack) Scene { return stoppingScene{p} },
}

// bootScene is kuketty's boot animation: the mark with a shimmer sweep, the
// supervisor phase and step under a spinner.
type bootScene struct{ p *Pack }

func (s bootScene) Frame(elapsed time.Duration, cols, rows int, st Status) Grid {
	pal := s.p.Palette
	spin := string(spinner(elapsed))
	what := describe(st.Phase, st.Step)
	lines := []textLine{
		{spin + " " + capitalize(what), Style{FG: pal.Text, Attr: AttrBold}},
		{identity(st), Style{FG: pal.Muted}},
		{st.Image, Style{FG: pal.Muted}},
	}
	scale := markScale(s.p.mark, cols, rows-fullTextRows)
	color := toneColors(pal.Primary, pal.Accent, pal.Highlight, elapsed,
		s.p.mark.w*scale, s.p.mark.h*scale, true)
	summary := textLine{spin + " kukeon · " + what, Style{FG: pal.Text}}
	return s.p.layout(cols, rows, lines, color, summary)
}

// failedScene is shown when a repo or stage failed: the mark in the error
// color, the failing phase and step, and the error.
type failedScene struct{ p *Pack }

func (s failedScene) Frame(_ time.Duration, cols, rows int, st Status) Grid {
	pal := s.p.Palette
	head := "✗ Setup failed"
	if st.Phase != "" || st.Step != "" {
		head += ": " + describe(st.Phase, st.Step)
	}
	lines := []textLine{
		{head, Style{FG: pal.Error, Attr: AttrBold}},
		{st.Error, Style{FG: pal.Text}},
		{identity(st), Style{FG: pal.Muted}},
	}
	color := toneColors(pal.Error, pal.Text, pal.Highlight, 0, 0, 0, false)
	// The line tier keeps what failed first, so a narrow terminal still
	// names the repo or stage.
	what := st.Step
	if what == "" {
		what = PhaseLabel(st.Phase)
	}
	summary := textLine{"✗ setup failed: " + what, Style{FG: pal.Error}}
	return s.p.layout(cols, rows, lines, color, summary)
}

// startingScene is the client's wait for a cell or container that is not
// running yet: the mark with a pulsing inner tone.
type startingScene struct{ p *Pack }

func (s startingScene) Frame(elapsed time.Duration, cols, rows int, st Status) Grid {
	pal := s.p.Palette
	spin := string(spinner(elapsed))
	head := spin + " Starting"
	if st.Cell != "" {
		head += " cell " + st.Cell
	}
	what, step := PhaseLabel(st.Phase), describe(st.Phase, st.Step)
	bar := ""
	waiting := Style{FG: pal.Text}
	if st.Pull != nil && st.Phase == phasePulling {
		bar = pullLine(*st.Pull, cols)
		switch {
		case st.Pull.Stalled:
			what, step = pullStalled, pullStalled
			if st.Step != "" {
				step += " · " + st.Step
			}
			waiting.FG = pal.Error
		case st.Pull.BytesTotal > 0:
			what += " " + st.Pull.percent()
		}
	}
	lines := []textLine{
		{head, Style{FG: pal.Text, Attr: AttrBold}},
		{capitalize(step), waiting},
		{bar, Style{FG: pal.Text}},
		{identity(st), Style{FG: pal.Muted}},
		{"^C to cancel", Style{FG: pal.Muted}},
	}
	inner := pal.Accent
	if elapsed%pulsePeriod >= pulsePeriod/2 {
		inner = pal.Highlight
	}
	color := toneColors(pal.Primary, inner, pal.Highlight, 0, 0, 0, false)
	summary := textLine{spin + " kukeon · starting " + st.Cell + " · " + what, waiting}
	return s.p.layout(cols, rows, lines, color, summary)
}

// exitScene is the one static frame printed on the normal screen after an
// attach session ends. Its grid has only the rows it needs (at most rows).
type exitScene struct{ p *Pack }

func (s exitScene) Frame(_ time.Duration, cols, rows int, st Status) Grid {
	pal := s.p.Palette
	sentence := exitSentence(st)
	const sentenceAndHint = 2
	if cols < LineMinCols || rows < sentenceAndHint || st.Hint == "" {
		g := NewGrid(cols, 1)
		x := g.Text(0, 0, "◆ ", Style{FG: pal.Primary, Attr: AttrBold})
		g.Text(x, 0, Truncate(sentence, cols-x), Style{FG: pal.Text, Attr: AttrBold})
		return g
	}
	g := NewGrid(cols, sentenceAndHint)
	x := g.Text(0, 0, "◆ ", Style{FG: pal.Primary, Attr: AttrBold})
	g.Text(x, 0, Truncate(sentence, cols-x), Style{FG: pal.Text, Attr: AttrBold})
	g.Text(x, 1, Truncate(st.Hint, cols-x), Style{FG: pal.Muted})
	return g
}

func exitSentence(st Status) string {
	cell := "the cell"
	if st.Cell != "" {
		cell = "cell " + st.Cell
	}
	switch st.Outcome {
	case OutcomeDetached:
		return "Detached from " + cell + "; it is still running"
	case OutcomeExited:
		s := capitalize(cell) + " exited"
		if st.ExitCode != nil {
			s += " (code " + strconv.Itoa(*st.ExitCode) + ")"
		}
		return s
	case OutcomeStopped:
		return capitalize(cell) + " stopped"
	case OutcomeConnectionLost:
		return "Connection to " + cell + " lost"
	default:
		return "Session with " + cell + " ended"
	}
}

// StoppingDuration is how long the stopping scene plays. Frames at or after
// it are its final frame: the line naming the action, without the mark.
const StoppingDuration = time.Second

// Stopping scene fade: the mark keeps its colors until stoppingDimAt, is
// drawn muted until stoppingGoneAt, and is gone after that.
const (
	stoppingDimAt  = StoppingDuration * 2 / 5
	stoppingGoneAt = StoppingDuration * 3 / 4
)

// StoppingLine is the stopping scene's final line: "stopping dev…".
func StoppingLine(action Action, cell string) string {
	if action == "" {
		action = ActionStopping
	}
	if cell == "" {
		return string(action) + "…"
	}
	return string(action) + " " + cell + "…"
}

// stoppingScene is the takeover kuketty shows every attached client before
// a cell is stopped, killed or restarted (issue #1787): the mark fades out
// and the frame ends on the line naming the action.
type stoppingScene struct{ p *Pack }

func (s stoppingScene) Frame(elapsed time.Duration, cols, rows int, st Status) Grid {
	pal := s.p.Palette
	line := StoppingLine(st.Action, st.Cell)
	lines := []textLine{
		{"◆ " + capitalize(line), Style{FG: pal.Text, Attr: AttrBold}},
		{identity(st), Style{FG: pal.Muted}},
	}
	var color pixelColor
	switch {
	case elapsed < stoppingDimAt:
		color = toneColors(pal.Primary, pal.Accent, pal.Highlight, 0, 0, 0, false)
	case elapsed < stoppingGoneAt:
		color = toneColors(pal.Muted, pal.Muted, pal.Muted, 0, 0, 0, false)
	default:
		color = func(int, int, uint8) (Color, bool) { return Color{}, false }
	}
	summary := textLine{"◆ " + line, Style{FG: pal.Text, Attr: AttrBold}}
	return s.p.layout(cols, rows, lines, color, summary)
}
