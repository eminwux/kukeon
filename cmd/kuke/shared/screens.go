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
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/eminwux/kukeon/cmd/config"
	"github.com/eminwux/kukeon/internal/attachscreen"
	"github.com/eminwux/kukeon/internal/consts"
	"github.com/eminwux/kukeon/internal/termanim"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"golang.org/x/sys/unix"
)

// NoScreensFlag is the flag `kuke attach` and `kuke run` take to turn the
// attach screens off for one command (issue #1786).
const NoScreensFlag = "no-screens"

// AddNoScreensFlag registers NoScreensFlag on cmd.
func AddNoScreensFlag(cmd *cobra.Command) {
	cmd.Flags().Bool(NoScreensFlag, false,
		"Do not draw the starting and exit screens around the attach session")
}

// exitWait bounds how long the exit screen waits for kukeond to record the
// container's exit after the peer closed, so it can name the exit code.
const exitWait = 2 * time.Second

// exitPoll is how often the exit screen rereads the cell while it waits.
const exitPoll = 100 * time.Millisecond

// Screens draws the client-side attach screens (issue #1786): the starting
// screen while the target cell or its container is still starting, and one
// static exit line after the session. The zero value, and every Screens
// whose Enabled is false, draws nothing, so the command's output is what it
// was before the screens existed.
type Screens struct {
	enabled  bool
	skipBoot bool
	in, out  *os.File
	depth    termanim.ColorDepth
	pack     *termanim.Pack
}

// OverlaysDisabled reports whether attach.overlays (KUKE_ATTACH_OVERLAYS) is
// off: kuke attach and kuke run then pass attach.Options.DisableOverlays, and
// kuketty sends the session no system notices (issue #1787).
func OverlaysDisabled() bool {
	return strings.EqualFold(viper.GetString(config.KUKE_ATTACH_OVERLAYS.ViperKey), v1beta1.AttachOverlaysOff)
}

// ScreensFromCmd resolves the screens for cmd: on unless cmd has
// --no-screens set, attach.screens (KUKE_ATTACH_SCREENS) is off, stdin or
// stdout is not a terminal, or TERM is dumb. A command without the flag
// gets none.
func ScreensFromCmd(cmd *cobra.Command) Screens {
	f := cmd.Flags().Lookup(NoScreensFlag)
	if f == nil {
		return Screens{}
	}
	if noScreens, _ := cmd.Flags().GetBool(NoScreensFlag); noScreens {
		return Screens{}
	}
	if strings.EqualFold(viper.GetString(config.KUKE_ATTACH_SCREENS.ViperKey), v1beta1.AttachScreensOff) {
		return Screens{}
	}
	if os.Getenv("TERM") == "dumb" || !isTerminal(os.Stdin) || !isTerminal(os.Stdout) {
		return Screens{}
	}
	pack, err := termanim.LoadPack(termanim.LayerUI, termanim.DefaultPack)
	if err != nil {
		return Screens{}
	}
	return Screens{
		enabled:  true,
		skipBoot: viper.GetBool(config.KUKE_ATTACH_SKIP_BOOT_SCREEN.ViperKey),
		in:       os.Stdin,
		out:      os.Stdout,
		depth:    termanim.DetectDepth(os.Getenv, true),
		pack:     pack,
	}
}

// Enabled reports whether the screens draw anything.
func (s Screens) Enabled() bool { return s.enabled }

// isTerminal reports whether f is a terminal.
func isTerminal(f *os.File) bool {
	_, err := unix.IoctlGetTermios(int(f.Fd()), unix.TCGETS)
	return err == nil
}

// errStartCanceled is returned when the operator cancels the starting
// screen with ^C.
var errStartCanceled = errors.New("attach canceled while the cell was starting")

// WaitUntilAttachable shows the starting screen while container (empty:
// picked from the cell as `kuke attach` does) of cell is still starting,
// rereading the cell every attachscreen.PollInterval, and returns once it can
// be attached to, or once the cell is refused (the caller's checks then
// report why). ^C cancels the wait. With the screens off it returns at once.
func (s Screens) WaitUntilAttachable(
	ctx context.Context, client kukeonv1.Client, cell v1beta1.CellDoc, container string,
) error {
	if !s.enabled {
		return nil
	}
	get, err := client.GetCell(ctx, cell)
	if err != nil {
		// The caller's own lookup reports it.
		return nil //nolint:nilerr // the screens never change how errors surface
	}
	target := attachscreen.Container(get.Cell, container)
	if attachscreen.Assess(get, target, s.skipBoot) != attachscreen.Waiting {
		return nil
	}
	return s.playStarting(ctx, client, cell, container, get)
}

// playStarting draws the starting scene until the container stops waiting.
func (s Screens) playStarting(
	ctx context.Context, client kukeonv1.Client, cell v1beta1.CellDoc, container string,
	get kukeonv1.GetCellResult,
) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	waitCtx, done := context.WithCancel(ctx)
	defer done()

	var mu sync.Mutex
	status := attachscreen.Status(get.Cell, attachscreen.Container(get.Cell, container), time.Now())
	go func() {
		t := time.NewTicker(attachscreen.PollInterval)
		defer t.Stop()
		for {
			select {
			case <-waitCtx.Done():
				return
			case <-t.C:
			}
			next, gErr := client.GetCell(waitCtx, cell)
			if gErr != nil {
				continue
			}
			target := attachscreen.Container(next.Cell, container)
			mu.Lock()
			status = attachscreen.Status(next.Cell, target, time.Now())
			mu.Unlock()
			if attachscreen.Assess(next, target, s.skipBoot) != attachscreen.Waiting {
				done()
				return
			}
		}
	}()

	if !s.drawStarting(waitCtx, func() termanim.Status { mu.Lock(); defer mu.Unlock(); return status }) {
		// Without the scene, attach as before.
		return nil
	}
	if ctx.Err() != nil {
		return errStartCanceled
	}
	return nil
}

// drawStarting draws the starting scene of status until ctx ends, or the
// terminal fails. It reports whether the scene was drawn: not without the
// scene, nor on a terminal that cannot be drawn on.
func (s Screens) drawStarting(ctx context.Context, status func() termanim.Status) bool {
	scene, err := s.pack.Scene(termanim.SceneStarting)
	if err != nil {
		return false
	}
	restore := quietInput(s.in)
	defer restore()
	resize, stopResize := resizeSignals(ctx)
	defer stopResize()
	player := termanim.NewPlayer(s.out, s.depth)
	if err = player.Start(); err != nil {
		return false
	}
	_ = player.Run(ctx, termanim.RunOptions{
		Scene:  scene,
		Size:   func() (int, int) { return terminalSize(s.out) },
		Status: status,
		Resize: resize,
	})
	_ = player.Stop()
	return true
}

// PrintExit prints the exit screen's line after a session with container of
// cell ended as end; hint is the command that attaches again. After a peer
// close it waits briefly for kukeond to record the container's exit, so the
// line names its code.
func (s Screens) PrintExit(
	ctx context.Context, client kukeonv1.Client, cell v1beta1.CellDoc, container string,
	end attachscreen.SessionEnd, hint string,
) {
	if !s.enabled {
		return
	}
	scene, err := s.pack.Scene(termanim.SceneExit)
	if err != nil {
		return
	}
	get := s.cellAfterSession(ctx, client, cell, container, end)
	if get.MetadataExists {
		container = attachscreen.Container(get.Cell, container)
	}
	st := attachscreen.ExitStatus(get, container, end, hint)
	if st.Cell == "" {
		st.Cell = cell.Metadata.Name
	}
	cols, rows := terminalSize(s.out)
	_ = termanim.WriteStatic(s.out, scene.Frame(0, cols, rows, st), s.depth)
}

// cellAfterSession reads the cell for the exit screen. After a peer close
// it rereads until the container is recorded as ended or exitWait passes.
func (s Screens) cellAfterSession(
	ctx context.Context, client kukeonv1.Client, cell v1beta1.CellDoc, container string,
	end attachscreen.SessionEnd,
) kukeonv1.GetCellResult {
	ctx, cancel := context.WithTimeout(ctx, exitWait)
	defer cancel()
	for {
		get, err := client.GetCell(ctx, cell)
		if err == nil && (end != attachscreen.EndPeerClosed ||
			attachscreen.Ended(get, attachscreen.Container(get.Cell, container))) {
			return get
		}
		select {
		case <-ctx.Done():
			if err != nil {
				return kukeonv1.GetCellResult{}
			}
			return get
		case <-time.After(exitPoll):
		}
	}
}

// SessionEndOf maps an attach loop's result to the exit screen's outcome.
func SessionEndOf(err error) attachscreen.SessionEnd {
	switch ClassifyAttachExit(err) {
	case AttachExitDetached:
		return attachscreen.EndDetached
	case AttachExitPeerClosed:
		return attachscreen.EndPeerClosed
	case AttachExitError:
		return attachscreen.EndError
	default:
		return attachscreen.EndError
	}
}

// ReattachHint is the command that attaches to container of cell again,
// with the scope flags that differ from the defaults.
func ReattachHint(cell, realm, space, stack, container string) string {
	var b strings.Builder
	b.WriteString("kuke attach " + cell)
	for _, f := range []struct{ name, value, fallback string }{
		{"realm", realm, consts.KukeonDefaultRealmName},
		{"space", space, consts.KukeonDefaultSpaceName},
		{"stack", stack, consts.KukeonDefaultStackName},
	} {
		if f.value != "" && f.value != f.fallback {
			fmt.Fprintf(&b, " --%s %s", f.name, f.value)
		}
	}
	if container != "" {
		b.WriteString(" --container " + container)
	}
	return b.String()
}

// terminalSize is f's terminal size, or 80×24.
func terminalSize(f *os.File) (int, int) {
	const defaultCols, defaultRows = 80, 24
	if f == nil {
		return defaultCols, defaultRows
	}
	ws, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 || ws.Row == 0 {
		return defaultCols, defaultRows
	}
	return int(ws.Col), int(ws.Row)
}

// quietInput stops terminal f echoing typed keys over the starting screen
// (^C still interrupts) and returns the function that restores it.
func quietInput(f *os.File) func() {
	if f == nil {
		return func() {}
	}
	fd := int(f.Fd())
	prev, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return func() {}
	}
	quiet := *prev
	quiet.Lflag &^= unix.ECHO | unix.ICANON
	if err = unix.IoctlSetTermios(fd, unix.TCSETS, &quiet); err != nil {
		return func() {}
	}
	return func() { _ = unix.IoctlSetTermios(fd, unix.TCSETS, prev) }
}

// resizeSignals turns SIGWINCH into a channel until ctx ends.
func resizeSignals(ctx context.Context) (<-chan struct{}, func()) {
	out := make(chan struct{}, 1)
	winch := make(chan os.Signal, 1)
	signal.Notify(winch, syscall.SIGWINCH)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-winch:
				select {
				case out <- struct{}{}:
				default:
				}
			}
		}
	}()
	return out, func() { signal.Stop(winch) }
}
