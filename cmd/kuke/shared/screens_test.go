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

package shared

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/eminwux/kukeon/cmd/config"
	"github.com/eminwux/kukeon/internal/attachscreen"
	"github.com/eminwux/kukeon/internal/termanim"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/sbsh/pkg/attach"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// sequenceClient answers GetCell with each result in turn, then the last.
type sequenceClient struct {
	kukeonv1.FakeClient

	mu    sync.Mutex
	gets  []kukeonv1.GetCellResult
	calls int
}

func (c *sequenceClient) GetCell(context.Context, v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	i := min(c.calls, len(c.gets)-1)
	c.calls++
	return c.gets[i], nil
}

func (c *sequenceClient) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

func screenCell(state v1beta1.CellState, cs ...v1beta1.ContainerStatus) kukeonv1.GetCellResult {
	var get kukeonv1.GetCellResult
	get.MetadataExists, get.RootContainerTaskRunning = true, true
	get.Cell.Metadata.Name = "web"
	get.Cell.Spec.Containers = []v1beta1.ContainerSpec{{ID: "work", Attachable: true}}
	get.Cell.Status.State = state
	get.Cell.Status.Containers = cs
	return get
}

// ptyScreens returns enabled screens drawing on a new pty, and a buffer
// collecting what they draw.
func ptyScreens(t *testing.T) (Screens, func() string) {
	t.Helper()
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Skipf("no pty: %v", err)
	}
	t.Cleanup(func() { _ = ptmx.Close(); _ = tty.Close() })
	_ = pty.Setsize(ptmx, &pty.Winsize{Cols: 80, Rows: 24})
	var mu sync.Mutex
	var out bytes.Buffer
	go func() {
		buf := make([]byte, 4096)
		for {
			n, rerr := ptmx.Read(buf)
			mu.Lock()
			out.Write(buf[:n])
			mu.Unlock()
			if rerr != nil {
				return
			}
		}
	}()
	s := Screens{
		enabled: true, in: tty, out: tty, depth: termanim.Depth16,
		pack: termanim.MustLoadPack(termanim.LayerUI, termanim.DefaultPack),
	}
	return s, func() string {
		time.Sleep(100 * time.Millisecond) // let the reader drain the pty
		mu.Lock()
		defer mu.Unlock()
		return out.String()
	}
}

// TestWaitUntilAttachablePlaysStarting checks that a Pending cell shows the
// starting screen until its container runs, then returns for the attach.
func TestWaitUntilAttachablePlaysStarting(t *testing.T) {
	s, drawn := ptyScreens(t)
	running := screenCell(v1beta1.CellStateReady,
		v1beta1.ContainerStatus{Name: "work", State: v1beta1.ContainerStateReady})
	fc := &sequenceClient{gets: []kukeonv1.GetCellResult{
		screenCell(v1beta1.CellStatePending), screenCell(v1beta1.CellStatePending), running,
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.WaitUntilAttachable(ctx, fc, v1beta1.CellDoc{}, ""); err != nil {
		t.Fatalf("WaitUntilAttachable: %v", err)
	}
	if fc.count() < 3 {
		t.Errorf("GetCell calls = %d, want the cell polled until it ran", fc.count())
	}
	out := drawn()
	for _, want := range []string{"\x1b[?1049h", "Starting", "web", "\x1b[?1049l"} {
		if !strings.Contains(out, want) {
			t.Errorf("starting screen output lacks %q: %.200q", want, out)
		}
	}
}

// TestWaitUntilAttachableRunningCellDrawsNothing checks a running cell is
// attached to at once, with nothing drawn.
func TestWaitUntilAttachableRunningCellDrawsNothing(t *testing.T) {
	s, drawn := ptyScreens(t)
	fc := &sequenceClient{gets: []kukeonv1.GetCellResult{screenCell(v1beta1.CellStateReady,
		v1beta1.ContainerStatus{Name: "work", State: v1beta1.ContainerStateReady})}}
	if err := s.WaitUntilAttachable(context.Background(), fc, v1beta1.CellDoc{}, ""); err != nil {
		t.Fatal(err)
	}
	if out := drawn(); out != "" {
		t.Errorf("running cell drew %q", out)
	}
}

func TestWaitUntilAttachableCancel(t *testing.T) {
	s, _ := ptyScreens(t)
	fc := &sequenceClient{gets: []kukeonv1.GetCellResult{screenCell(v1beta1.CellStatePending)}}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(200 * time.Millisecond); cancel() }()
	if err := s.WaitUntilAttachable(ctx, fc, v1beta1.CellDoc{}, ""); !errors.Is(err, errStartCanceled) {
		t.Fatalf("err = %v, want errStartCanceled", err)
	}
}

func TestPrintExit(t *testing.T) {
	s, drawn := ptyScreens(t)
	fc := &sequenceClient{gets: []kukeonv1.GetCellResult{screenCell(v1beta1.CellStateReady,
		v1beta1.ContainerStatus{Name: "work", State: v1beta1.ContainerStateReady})}}
	s.PrintExit(context.Background(), fc, v1beta1.CellDoc{}, "work", attachscreen.EndDetached, "kuke attach web")
	out := drawn()
	if !strings.Contains(out, "Detached from cell web; it is still running") ||
		!strings.Contains(out, "kuke attach web") {
		t.Errorf("exit line = %q", out)
	}
	if strings.Contains(out, "\x1b[?1049h") {
		t.Errorf("exit line uses the alternate screen: %q", out)
	}

	s, drawn = ptyScreens(t)
	fc = &sequenceClient{gets: []kukeonv1.GetCellResult{
		screenCell(v1beta1.CellStateReady, v1beta1.ContainerStatus{Name: "work", State: v1beta1.ContainerStateReady}),
		screenCell(v1beta1.CellStateError,
			v1beta1.ContainerStatus{Name: "work", State: v1beta1.ContainerStateError, ExitCode: 2}),
	}}
	s.PrintExit(context.Background(), fc, v1beta1.CellDoc{}, "work", attachscreen.EndPeerClosed, "")
	if out = drawn(); !strings.Contains(out, "Cell web exited (code 2)") {
		t.Errorf("exit line after the workload exited = %q", out)
	}
}

// TestScreensOffDrawNothing pins the unchanged path: disabled screens make
// no daemon call and write nothing.
func TestScreensOffDrawNothing(t *testing.T) {
	var s Screens
	fc := &sequenceClient{gets: []kukeonv1.GetCellResult{screenCell(v1beta1.CellStatePending)}}
	if err := s.WaitUntilAttachable(context.Background(), fc, v1beta1.CellDoc{}, ""); err != nil {
		t.Fatal(err)
	}
	s.PrintExit(context.Background(), fc, v1beta1.CellDoc{}, "work", attachscreen.EndDetached, "x")
	if fc.count() != 0 {
		t.Errorf("disabled screens called GetCell %d times", fc.count())
	}
}

func TestScreensFromCmdOff(t *testing.T) {
	withFlag := func(args ...string) *cobra.Command {
		cmd := &cobra.Command{Use: "x"}
		AddNoScreensFlag(cmd)
		_ = cmd.Flags().Parse(args)
		return cmd
	}
	if ScreensFromCmd(&cobra.Command{Use: "x"}).Enabled() {
		t.Error("a command without --no-screens got screens")
	}
	if ScreensFromCmd(withFlag("--no-screens")).Enabled() {
		t.Error("--no-screens left the screens on")
	}
	viper.Set(config.KUKE_ATTACH_SCREENS.ViperKey, "off")
	t.Cleanup(func() { viper.Set(config.KUKE_ATTACH_SCREENS.ViperKey, "on") })
	if ScreensFromCmd(withFlag()).Enabled() {
		t.Error("attach.screens off left the screens on")
	}
	viper.Set(config.KUKE_ATTACH_SCREENS.ViperKey, "on")
	// go test's stdin and stdout are not a terminal.
	if isTerminal(os.Stdin) && isTerminal(os.Stdout) {
		t.Skip("test runs on a terminal")
	}
	if ScreensFromCmd(withFlag()).Enabled() {
		t.Error("screens on without a terminal")
	}
}

func TestSessionEndOfAndHint(t *testing.T) {
	if SessionEndOf(nil) != attachscreen.EndDetached ||
		SessionEndOf(attach.ErrPeerClosed) != attachscreen.EndPeerClosed ||
		SessionEndOf(io.ErrUnexpectedEOF) != attachscreen.EndError {
		t.Error("SessionEndOf mapping")
	}
	if got := ReattachHint("web", "default", "dev", "default", ""); got != "kuke attach web --space dev" {
		t.Errorf("hint = %q", got)
	}
	if got := ReattachHint("web", "", "", "", "work"); got != "kuke attach web --container work" {
		t.Errorf("hint = %q", got)
	}
}

// TestOverlaysDisabled pins attach.overlays (issue #1787): only off opts the
// session out of kuketty's system notices.
func TestOverlaysDisabled(t *testing.T) {
	t.Cleanup(viper.Reset)
	for value, want := range map[string]bool{"": false, "on": false, "off": true, "OFF": true} {
		viper.Set(config.KUKE_ATTACH_OVERLAYS.ViperKey, value)
		if got := OverlaysDisabled(); got != want {
			t.Errorf("attach.overlays %q: OverlaysDisabled() = %v, want %v", value, got, want)
		}
	}
}
