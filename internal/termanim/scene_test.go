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
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

//nolint:gochecknoglobals // test flag
var update = flag.Bool("update", false, "rewrite the golden grids in testdata/")

func goldenStatus() Status {
	code := 3
	return Status{
		Cell:      "dev",
		Realm:     "default",
		Space:     "default",
		Stack:     "default",
		Container: "work",
		Image:     "ghcr.io/eminwux/work:1",
		Phase:     "Repos",
		Step:      "github.com/eminwux/kukeon",
		Error:     "git clone: authentication required",
		ExitCode:  &code,
		Outcome:   OutcomeExited,
		Hint:      "kuke start dev",
	}
}

// TestGoldenGrids pins every default scene at 80×24, 120×40 and 30×8. Run
// `go test ./internal/termanim -run TestGoldenGrids -update` after an
// intended change and review the testdata diff.
func TestGoldenGrids(t *testing.T) {
	scenes := []struct{ layer, scene string }{
		{LayerSystem, SceneBoot},
		{LayerSystem, SceneFailed},
		{LayerSystem, SceneStopping},
		{LayerUI, SceneStarting},
		{LayerUI, SceneExit},
	}
	sizes := [][2]int{{80, 24}, {120, 40}, {30, 8}}
	for _, sc := range scenes {
		scene, err := MustLoadPack(sc.layer, DefaultPack).Scene(sc.scene)
		if err != nil {
			t.Fatal(err)
		}
		for _, sz := range sizes {
			name := fmt.Sprintf("%s_%s_%dx%d", sc.layer, sc.scene, sz[0], sz[1])
			t.Run(name, func(t *testing.T) {
				st := goldenStatus()
				if sc.scene == SceneStarting {
					st.Phase, st.Step = "Pending", ""
				}
				g := scene.Frame(0, sz[0], sz[1], st)
				if g.Cols != sz[0] {
					t.Fatalf("grid is %d columns, want %d", g.Cols, sz[0])
				}
				if sc.scene != SceneExit && g.Rows != sz[1] {
					t.Fatalf("grid is %d rows, want %d", g.Rows, sz[1])
				}
				checkGolden(t, name, g)
			})
		}
	}
}

// checkGolden compares g with testdata/<name>.golden, or rewrites the file
// under -update.
func checkGolden(t *testing.T, name string, g Grid) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	// Trailing blank rows are dropped (the repo's end-of-file hook would
	// trim them); callers check the size.
	got := strings.TrimRight(g.String(), "\n") + "\n"
	if *update {
		if werr := os.WriteFile(path, []byte(got), 0o600); werr != nil {
			t.Fatal(werr)
		}
		return
	}
	want, rerr := os.ReadFile(path)
	if rerr != nil {
		t.Fatalf("read golden (run with -update to create it): %v", rerr)
	}
	if got != strings.TrimRight(string(want), "\n")+"\n" {
		t.Errorf("frame differs from %s:\n--- got\n%s--- want\n%s", path, got, want)
	}
}

func TestTierThresholds(t *testing.T) {
	p := MustLoadPack(LayerSystem, DefaultPack)
	full := p.FullMinRows()
	cases := []struct {
		cols, rows int
		want       Tier
	}{
		{LineMinCols - 1, 40, TierLine},
		{120, LineMinRows - 1, TierLine},
		{LineMinCols, LineMinRows, TierCompact},
		{80, full - 1, TierCompact},
		{LineMinCols, full, TierFull},
		{80, 24, TierFull},
		{120, 40, TierFull},
		{30, 8, TierLine},
	}
	for _, c := range cases {
		if got := p.Tier(c.cols, c.rows); got != c.want {
			t.Errorf("Tier(%d, %d) = %v, want %v", c.cols, c.rows, got, c.want)
		}
	}
}

// TestSceneTierAtThreshold checks that the frame itself switches layout at
// each threshold, not only Tier.
func TestSceneTierAtThreshold(t *testing.T) {
	p := MustLoadPack(LayerSystem, DefaultPack)
	boot, _ := p.Scene(SceneBoot)
	st := goldenStatus()
	// blockRows counts the rows holding half or full blocks: the mark takes
	// its 8 rows at scale 1, the wordmark 3, the line tier none.
	blockRows := func(g Grid) int {
		n := 0
		for _, l := range strings.Split(g.String(), "\n") {
			if strings.ContainsAny(l, "▀▄█") {
				n++
			}
		}
		return n
	}
	full := boot.Frame(0, 80, p.FullMinRows(), st)
	compact := boot.Frame(0, 80, p.FullMinRows()-1, st)
	line := boot.Frame(0, LineMinCols-1, 24, st)
	if n := blockRows(full); n != p.mark.rows() {
		t.Errorf("full tier: %d block rows, want the mark's %d:\n%s", n, p.mark.rows(), full)
	}
	if n := blockRows(compact); n != wordmark(wordmarkText).rows() {
		t.Errorf("compact tier: %d block rows, want the wordmark's 3:\n%s", n, compact)
	}
	if n := blockRows(line); n != 0 {
		t.Errorf("line tier draws %d block rows:\n%s", n, line)
	}
	if n := strings.Count(strings.TrimSpace(line.String()), "\n"); n != 0 {
		t.Errorf("line tier has %d extra lines:\n%s", n, line)
	}
}

func TestResizeLaysOutAgain(t *testing.T) {
	boot, _ := MustLoadPack(LayerSystem, DefaultPack).Scene(SceneBoot)
	st := goldenStatus()
	a := boot.Frame(0, 80, 24, st)
	b := boot.Frame(0, 100, 30, st)
	if b.Cols != 100 || b.Rows != 30 {
		t.Fatalf("frame is %dx%d after resize", b.Cols, b.Rows)
	}
	// The text block is centered, so its column moves with the width.
	line := func(g Grid) int {
		for y := range g.Rows {
			for x := range g.Cols {
				if g.At(x, y).Rune == '⠋' {
					return x
				}
			}
		}
		return -1
	}
	if line(a) == line(b) || line(b) < 0 {
		t.Errorf("status line did not move: %d at 80 cols, %d at 100", line(a), line(b))
	}
}

func TestBootAnimates(t *testing.T) {
	boot, _ := MustLoadPack(LayerSystem, DefaultPack).Scene(SceneBoot)
	st := goldenStatus()
	a := boot.Frame(0, 80, 24, st)
	b := boot.Frame(500*time.Millisecond, 80, 24, st)
	if a.Equal(b) {
		t.Fatal("frames 500ms apart are identical")
	}
}

func TestFailedNamesStep(t *testing.T) {
	failed, _ := MustLoadPack(LayerSystem, DefaultPack).Scene(SceneFailed)
	st := goldenStatus()
	st.Phase, st.Step = "Stages", "stage 2"
	for _, sz := range [][2]int{{80, 24}, {50, 12}, {30, 8}} {
		s := failed.Frame(0, sz[0], sz[1], st).String()
		if !strings.Contains(s, "stage") {
			t.Errorf("%dx%d failed frame does not name the stage:\n%s", sz[0], sz[1], s)
		}
	}
}

func TestExitOutcomes(t *testing.T) {
	exit, _ := MustLoadPack(LayerUI, DefaultPack).Scene(SceneExit)
	code := 7
	cases := []struct {
		st   Status
		want string
	}{
		{Status{Cell: "dev", Outcome: OutcomeDetached, Hint: "kuke attach dev"}, "Detached from cell dev"},
		{Status{Cell: "dev", Outcome: OutcomeExited, ExitCode: &code}, "Cell dev exited (code 7)"},
		{Status{Cell: "dev", Outcome: OutcomeStopped}, "Cell dev stopped"},
		{Status{Cell: "dev", Outcome: OutcomeConnectionLost}, "Connection to cell dev lost"},
	}
	for _, c := range cases {
		s := exit.Frame(0, 80, 24, c.st).String()
		if !strings.Contains(s, c.want) {
			t.Errorf("%s: got %q, want it to contain %q", c.st.Outcome, s, c.want)
		}
		if c.st.Hint != "" && !strings.Contains(s, c.st.Hint) {
			t.Errorf("%s: hint %q missing from %q", c.st.Outcome, c.st.Hint, s)
		}
	}
}

func TestStoppingSceneEndsOnTheAction(t *testing.T) {
	stopping, err := MustLoadPack(LayerSystem, DefaultPack).Scene(SceneStopping)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		action Action
		want   string
	}{
		{"", "stopping dev…"},
		{ActionStopping, "stopping dev…"},
		{ActionKilling, "killing dev…"},
		{ActionRestarting, "restarting dev…"},
	}
	for _, c := range cases {
		st := Status{Cell: "dev", Action: c.action}
		for _, sz := range [][2]int{{80, 24}, {120, 40}, {30, 8}} {
			final := stopping.Frame(StoppingDuration, sz[0], sz[1], st).String()
			if !strings.Contains(strings.ToLower(final), c.want) {
				t.Errorf("%s %dx%d: final frame does not name the action %q:\n%s",
					c.action, sz[0], sz[1], c.want, final)
			}
			if strings.ContainsAny(final, "▀▄█") {
				t.Errorf("%s %dx%d: final frame still draws the mark:\n%s", c.action, sz[0], sz[1], final)
			}
		}
	}
	first := stopping.Frame(0, 80, 24, Status{Cell: "dev"}).String()
	if !strings.ContainsAny(first, "▀▄█") {
		t.Errorf("first frame does not draw the mark:\n%s", first)
	}
}

func TestStoppingSceneFollowsTheSize(t *testing.T) {
	stopping, _ := MustLoadPack(LayerSystem, DefaultPack).Scene(SceneStopping)
	for _, sz := range [][2]int{{80, 24}, {33, 9}, {200, 60}} {
		g := stopping.Frame(StoppingDuration/2, sz[0], sz[1], Status{Cell: "dev"})
		if g.Cols != sz[0] || g.Rows != sz[1] {
			t.Errorf("frame is %dx%d, want %dx%d", g.Cols, g.Rows, sz[0], sz[1])
		}
	}
}

func TestNoticeWording(t *testing.T) {
	cases := map[string]string{
		AttachedNotice(3):               "another client attached · 3 attached",
		DetachedNotice(1):               "a client detached · 1 attached",
		OutOfSyncNotice("image"):        "config changed · OutOfSync: image",
		OutOfSyncNotice(""):             "config changed · OutOfSync",
		StoppingLine(ActionKilling, ""): "killing…",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestTextSanitizesControls(t *testing.T) {
	g := NewGrid(10, 1)
	g.Text(0, 0, "a\x1b[2Jb\u009bc", Style{})
	if got := strings.TrimSpace(g.String()); got != "a?[2Jb?c" {
		t.Fatalf("got %q", got)
	}
}

func TestLoadPackErrors(t *testing.T) {
	if _, err := LoadPack(LayerSystem, "nope"); err == nil {
		t.Error("missing pack loaded")
	}
	if _, err := MustLoadPack(LayerSystem, DefaultPack).Scene(SceneExit); err == nil {
		t.Error("system pack serves the ui exit scene")
	}
	if _, err := parseMask("##\n#"); err == nil {
		t.Error("ragged mask parsed")
	}
	if _, err := parsePalette(map[string]colorFile{}); err == nil {
		t.Error("empty palette parsed")
	}
}

func TestDetectDepth(t *testing.T) {
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	cases := []struct {
		env  func(string) string
		rich bool
		want ColorDepth
	}{
		{env("NO_COLOR", "1", "COLORTERM", "truecolor"), true, DepthMono},
		{env("COLORTERM", "truecolor"), false, Depth16},
		{env("COLORTERM", "truecolor"), true, DepthTrueColor},
		{env("COLORTERM", "24bit"), true, DepthTrueColor},
		{env("TERM", "xterm-256color"), true, Depth256},
		{env("TERM", "xterm"), true, Depth16},
		{env(), true, Depth16},
	}
	for i, c := range cases {
		if got := DetectDepth(c.env, c.rich); got != c.want {
			t.Errorf("case %d: got %d, want %d", i, got, c.want)
		}
	}
}

func TestRGBTo256(t *testing.T) {
	cases := map[uint32]int{0x000000: 16, 0xffffff: 231, 0xff0000: 196, 0x808080: 244}
	for rgb, want := range cases {
		if got := rgbTo256(rgb); got != want {
			t.Errorf("rgbTo256(%06x) = %d, want %d", rgb, got, want)
		}
	}
}
