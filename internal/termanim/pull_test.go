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
	"fmt"
	"strings"
	"testing"
	"time"
)

// pullingStatus is goldenStatus during an image pull: 171 of 327 MB, with
// about 13 minutes left.
func pullingStatus() Status {
	st := goldenStatus()
	st.Phase, st.Step = "Pulling", st.Image
	st.Pull = &PullProgress{BytesDone: 171_400_000, BytesTotal: 327_000_000, BytesPerSecond: 198_000}
	return st
}

func stalledStatus() Status {
	st := pullingStatus()
	st.Pull.Stalled, st.Pull.StalledFor = true, 45*time.Second
	return st
}

func unpackingStatus() Status {
	st := pullingStatus()
	st.Phase = "Unpacking"
	return st
}

// TestGoldenPullGrids pins the starting scene during an image pull, at each
// layout tier (60×12 is the compact one). Rewrite with -update.
func TestGoldenPullGrids(t *testing.T) {
	starting, err := MustLoadPack(LayerUI, DefaultPack).Scene(SceneStarting)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name       string
		st         Status
		cols, rows int
	}{
		{"pulling", pullingStatus(), 80, 24},
		{"pulling", pullingStatus(), 120, 40},
		{"pulling", pullingStatus(), 60, 12},
		{"pulling", pullingStatus(), 30, 8},
		{"stalled", stalledStatus(), 80, 24},
		{"unpacking", unpackingStatus(), 80, 24},
	}
	for _, c := range cases {
		name := fmt.Sprintf("ui_starting_%s_%dx%d", c.name, c.cols, c.rows)
		t.Run(name, func(t *testing.T) {
			g := starting.Frame(0, c.cols, c.rows, c.st)
			if g.Cols != c.cols || g.Rows != c.rows {
				t.Fatalf("grid is %dx%d", g.Cols, g.Rows)
			}
			checkGolden(t, name, g)
		})
	}
}

// All five lines show at every size that draws a text block, the last one
// included.
func TestPullLinesFitEverySize(t *testing.T) {
	starting, _ := MustLoadPack(LayerUI, DefaultPack).Scene(SceneStarting)
	for rows := LineMinRows; rows <= 60; rows++ {
		for _, cols := range []int{LineMinCols, 80, 200} {
			s := starting.Frame(0, cols, rows, pullingStatus()).String()
			for _, want := range []string{"Starting cell dev", "Pulling image", "52%", "dev · work", "^C to cancel"} {
				if !strings.Contains(s, want) {
					t.Fatalf("%dx%d frame lacks %q:\n%s", cols, rows, want, s)
				}
			}
		}
	}
}

func TestPullLineFitsColumns(t *testing.T) {
	cases := map[string]PullProgress{
		"pulling":   *pullingStatus().Pull,
		"stalled":   *stalledStatus().Pull,
		"resolving": {},
		"large":     {BytesDone: 99_900_000_000, BytesTotal: 99_900_000_001, BytesPerSecond: 1},
		"long wait": {BytesDone: 1, BytesTotal: 327_000_000, BytesPerSecond: 5_000},
		"long stall": {
			BytesDone: 10_100_000_000, BytesTotal: 12_300_000_000, Stalled: true, StalledFor: 100 * time.Hour,
		},
		"stalled resolving": {Stalled: true, StalledFor: 45 * time.Second},
	}
	for name, p := range cases {
		for cols := LineMinCols; cols <= 120; cols++ {
			line := pullLine(p, cols)
			if n := RuneLen(line); n > cols {
				t.Errorf("%s at %d columns is %d wide: %q", name, cols, n, line)
			}
			if strings.HasSuffix(line, "…") && p.BytesTotal > 0 {
				t.Errorf("%s at %d columns was cut: %q", name, cols, line)
			}
			bar := strings.Count(line, "█") + strings.Count(line, "░")
			if bar < minBarCells || bar > maxBarCells {
				t.Errorf("%s at %d columns has a %d-cell bar: %q", name, cols, bar, line)
			}
		}
	}
}

// The line gives up the bar's width first, then the time left, then the
// byte counts.
func TestPullLineShrinks(t *testing.T) {
	p := *pullingStatus().Pull
	cases := []struct {
		cols int
		want string
	}{
		{80, "[██████████░░░░░░░░░░]  171/327 MB  52%  ~13m"},
		{45, "[██████████░░░░░░░░░░]  171/327 MB  52%  ~13m"},
		{40, "[███████░░░░░░░░]  171/327 MB  52%  ~13m"},
		{35, "[█████░░░░░]  171/327 MB  52%  ~13m"},
		{34, "[███████░░░░░░░░]  171/327 MB  52%"},
		{28, "[██████████░░░░░░░░░░]  52%"},
		{26, "[█████████░░░░░░░░░░]  52%"},
		{17, "[█████░░░░░]  52%"},
	}
	for _, c := range cases {
		if got := pullLine(p, c.cols); got != c.want {
			t.Errorf("%d columns: got %q, want %q", c.cols, got, c.want)
		}
	}
}

func TestPullLineText(t *testing.T) {
	const empty = "[░░░░░░░░░░░░░░░░░░░░]"
	const full = "[████████████████████]"
	cases := []struct {
		name string
		p    PullProgress
		want string
	}{
		{"size unknown", PullProgress{}, empty + "  resolving…"},
		{
			"size unknown and stalled",
			PullProgress{Stalled: true, StalledFor: 45 * time.Second},
			empty + "  resolving…  no progress for 45s",
		},
		{
			"rate unknown",
			PullProgress{BytesTotal: 2_500_000_000},
			empty + "  0.0/2.5 GB  0%",
		},
		{
			"almost done",
			PullProgress{BytesDone: 999_999, BytesTotal: 1_000_000, BytesPerSecond: 1000},
			"[███████████████████░]  0/1 MB  99%  ~1s",
		},
		{
			"done",
			PullProgress{BytesDone: 5_000, BytesTotal: 5_000, BytesPerSecond: 1000},
			full + "  5/5 kB  100%",
		},
		{
			"hours left",
			PullProgress{BytesTotal: 7_500_000, BytesPerSecond: 1000},
			empty + "  0/7 MB  0%  ~2h05m",
		},
		{
			"too slow to estimate",
			PullProgress{BytesTotal: 1 << 60, BytesPerSecond: 1},
			empty + "  0.0/1152921504.6 GB  0%",
		},
		{
			"more than the total",
			PullProgress{BytesDone: 9_000, BytesTotal: 5_000},
			full + "  5/5 kB  100%",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := pullLine(c.p, 120); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestStalledPullIsAnError(t *testing.T) {
	pack := MustLoadPack(LayerUI, DefaultPack)
	starting, _ := pack.Scene(SceneStarting)
	colorOf := func(g Grid, r rune) (Color, bool) {
		for _, c := range g.Cells {
			if c.Rune == r {
				return c.FG, true
			}
		}
		return Color{}, false
	}
	for _, c := range []struct {
		st   Status
		want Color
		r    rune
	}{
		{stalledStatus(), pack.Palette.Error, 'I'}, // "Image pull stalled"
		{pullingStatus(), pack.Palette.Text, 'P'},  // "Pulling image"
	} {
		got, ok := colorOf(starting.Frame(0, 80, 24, c.st), c.r)
		if !ok || got != c.want {
			t.Errorf("phase line starting with %q is drawn in %+v (found %v), want %+v", c.r, got, ok, c.want)
		}
	}
}

func TestPullSummary(t *testing.T) {
	starting, _ := MustLoadPack(LayerUI, DefaultPack).Scene(SceneStarting)
	resolving := pullingStatus()
	resolving.Pull = &PullProgress{}
	cases := []struct {
		st   Status
		want string
	}{
		{pullingStatus(), "⠋ kukeon · starting dev · pulling image 52%"},
		{stalledStatus(), "⠋ kukeon · starting dev · image pull stalled"},
		{unpackingStatus(), "⠋ kukeon · starting dev · unpacking image"},
		{resolving, "⠋ kukeon · starting dev · pulling image"},
	}
	for _, c := range cases {
		if got := strings.TrimSpace(starting.Frame(0, 80, LineMinRows-1, c.st).String()); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

// Only the starting scene shows a pull.
func TestOtherScenesIgnorePull(t *testing.T) {
	for _, sc := range []struct{ layer, scene string }{
		{LayerSystem, SceneBoot},
		{LayerSystem, SceneFailed},
		{LayerSystem, SceneStopping},
		{LayerUI, SceneExit},
	} {
		scene, err := MustLoadPack(sc.layer, DefaultPack).Scene(sc.scene)
		if err != nil {
			t.Fatal(err)
		}
		with := stalledStatus()
		without := with
		without.Pull = nil
		if !scene.Frame(0, 80, 24, with).Equal(scene.Frame(0, 80, 24, without)) {
			t.Errorf("the %s scene reads Pull", sc.scene)
		}
	}
}
