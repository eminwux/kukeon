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
	"log/slog"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/eminwux/kukeon/internal/kukettynotify"
	"github.com/eminwux/kukeon/internal/termanim"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	sbshapi "github.com/eminwux/sbsh/pkg/api"
	sbshserver "github.com/eminwux/sbsh/pkg/terminal/server"
)

// System notices (issue #1787): kuketty turns events into sbsh client
// overlays for every attached client. Overlays go to client connections only:
// they never reach the capture, the screen model (Screenshot) or the
// workload's input, and clients that attached with overlays off never get
// them.
//
//   - another client attached / a client detached: a toast, from the sbsh
//     status observer's attacher list;
//   - the cell is stopping, being killed or restarting: the system pack's
//     stopping takeover, asked for by kukeond through Kukeon.Notify;
//   - the cell became OutOfSync: a toast, asked for by kukeond.

// Takeover timing. BeginTakeover and End each wait at most sbsh's ground
// wait (100 ms) per client; these bounds only guard a wedged one. The scene
// itself plays for termanim.StoppingDuration.
const (
	takeoverBeginTimeout = 250 * time.Millisecond
	toastShowTimeout     = 250 * time.Millisecond
)

// handoverQuiet is how long attach toasts stay off after the main terminal
// starts behind a boot terminal: the clients that watched the boot screen
// attach again one after another, and none of them is news.
const handoverQuiet = 3 * time.Second

// overlayTakeover is the part of *sbshserver.Takeover the stopping scene
// uses.
type overlayTakeover interface {
	Size() (int, int)
	Resized() <-chan struct{}
	Write(frame []byte) error
	End() error
}

// overlaySurface is the overlay API of the sbsh server kuketty embeds.
type overlaySurface interface {
	Clients() []sbshserver.ClientInfo
	ShowToast(ctx context.Context, t sbshserver.Target, toast sbshserver.Toast) (sbshserver.ToastID, error)
	BeginTakeover(ctx context.Context, t sbshserver.Target, opts sbshserver.TakeoverOptions) (overlayTakeover, error)
}

// sbshOverlays adapts *sbshserver.Server to overlaySurface.
type sbshOverlays struct{ srv *sbshserver.Server }

func (s sbshOverlays) Clients() []sbshserver.ClientInfo { return s.srv.Clients() }

func (s sbshOverlays) ShowToast(
	ctx context.Context, t sbshserver.Target, toast sbshserver.Toast,
) (sbshserver.ToastID, error) {
	return s.srv.ShowToast(ctx, t, toast)
}

func (s sbshOverlays) BeginTakeover(
	ctx context.Context, t sbshserver.Target, opts sbshserver.TakeoverOptions,
) (overlayTakeover, error) {
	tk, err := s.srv.BeginTakeover(ctx, t, opts)
	if err != nil {
		return nil, err
	}
	return tk, nil
}

// overlayService maps events to overlays on the main terminal.
type overlayService struct {
	enabled bool
	status  termanim.Status
	scene   termanim.Scene
	depth   termanim.ColorDepth
	logger  *slog.Logger
	now     func() time.Time

	mu         sync.Mutex
	srv        overlaySurface
	attachers  []string
	quietUntil time.Time

	// takeover serialises stopping takeovers: sbsh refuses a second one on
	// a client that is already held.
	takeover sync.Mutex
}

// overlaysEnabled reports whether kuketty shows system notices for cspec: the
// daemon stamps the resolved Tty.Overlays, and only "off" turns them off.
func overlaysEnabled(cspec v1beta1.ContainerSpec) bool {
	return cspec.Tty == nil || cspec.Tty.Overlays != v1beta1.OverlaysOff
}

// newOverlayService returns the overlay service for the container cspec,
// named name. enabled false (overlays off by config) makes every event a
// no-op.
func newOverlayService(
	cspec v1beta1.ContainerSpec, name string, enabled bool, logger *slog.Logger,
) (*overlayService, error) {
	scene, err := termanim.MustLoadPack(termanim.LayerSystem, termanim.DefaultPack).Scene(termanim.SceneStopping)
	if err != nil {
		return nil, err
	}
	return &overlayService{
		enabled: enabled,
		status: termanim.Status{
			Realm: cspec.RealmID, Space: cspec.SpaceID, Stack: cspec.StackID, Cell: cspec.CellID,
			Container: name,
		},
		scene:  scene,
		depth:  termanim.DetectDepth(os.Getenv, false),
		logger: logger,
		now:    time.Now,
	}, nil
}

// start hands the service the terminal's overlay API once the sbsh server
// exists. afterBoot keeps attach toasts off for handoverQuiet.
func (o *overlayService) start(srv overlaySurface, afterBoot bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.srv = srv
	if afterBoot {
		o.quietUntil = o.now().Add(handoverQuiet)
	}
}

func (o *overlayService) surface() overlaySurface {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.srv
}

// attachChange is how the attacher list changed between two status
// documents.
type attachChange struct {
	joined, left []string
	attached     int
}

// diffAttachers compares two attacher lists. sbsh coalesces documents while
// the observer is busy, so one change can carry several joins and leaves.
func diffAttachers(prev, cur []string) attachChange {
	ch := attachChange{attached: len(cur)}
	for _, id := range cur {
		if !slices.Contains(prev, id) {
			ch.joined = append(ch.joined, id)
		}
	}
	for _, id := range prev {
		if !slices.Contains(cur, id) {
			ch.left = append(ch.left, id)
		}
	}
	return ch
}

// attachToast maps an attacher change to its toast. Clients that joined see
// nothing (they did not miss anyone); everyone already attached sees the
// attach toast, or, when nobody joined, the detach toast. With nobody else
// attached there is no one to tell. ok is false when there is no toast.
func attachToast(ch attachChange) (sbshserver.Target, sbshserver.Toast, bool) {
	if len(ch.joined) == 0 && len(ch.left) == 0 {
		return sbshserver.Target{}, sbshserver.Toast{}, false
	}
	if ch.attached-len(ch.joined) <= 0 {
		return sbshserver.Target{}, sbshserver.Toast{}, false
	}
	t := sbshserver.Target{All: true}
	for _, id := range ch.joined {
		t.Except = append(t.Except, sbshapi.ID(id))
	}
	text := termanim.DetachedNotice(ch.attached)
	if len(ch.joined) > 0 {
		text = termanim.AttachedNotice(ch.attached)
	}
	return t, sbshserver.Toast{
		Lines:    []string{text},
		Position: sbshserver.ToastTopRight,
		TTL:      termanim.AttachNoticeTTL,
		Style:    sbshserver.ToastInfo,
	}, true
}

// observe is the status-observer half of the service: it compares the
// document's attacher list with the previous one and shows the attach or
// detach toast.
func (o *overlayService) observe(doc sbshapi.TerminalDoc) {
	o.mu.Lock()
	ch := diffAttachers(o.attachers, doc.Status.Attachers)
	o.attachers = slices.Clone(doc.Status.Attachers)
	srv, quiet := o.srv, o.now().Before(o.quietUntil)
	o.mu.Unlock()
	if !o.enabled || srv == nil || quiet {
		return
	}
	target, toast, ok := attachToast(ch)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), toastShowTimeout)
	defer cancel()
	if _, err := srv.ShowToast(ctx, target, toast); err != nil {
		o.logger.Debug("attach toast not shown", "error", err)
	}
}

// notify shows the overlay for a Kukeon.Notify event. A takeover returns
// once it ended; a toast as soon as it is shown.
func (o *overlayService) notify(ctx context.Context, args kukettynotify.NotifyArgs) error {
	if !args.Event.Valid() {
		return kukettynotify.ErrUnknownEvent
	}
	srv := o.surface()
	if !o.enabled || srv == nil || !anyOverlayClient(srv.Clients()) {
		return nil
	}
	if args.Event.Takeover() {
		return o.playStopping(ctx, srv, termanim.Action(args.Event))
	}
	ctx, cancel := context.WithTimeout(ctx, toastShowTimeout)
	defer cancel()
	_, err := srv.ShowToast(ctx, sbshserver.Target{All: true}, outOfSyncToast(args.Reason))
	return err
}

// outOfSyncToast is the OutOfSync toast for reason.
func outOfSyncToast(reason string) sbshserver.Toast {
	return sbshserver.Toast{
		Lines:    []string{termanim.OutOfSyncNotice(kukettynotify.SanitizeReason(reason))},
		Position: sbshserver.ToastTopRight,
		TTL:      termanim.OutOfSyncNoticeTTL,
		Style:    sbshserver.ToastWarning,
	}
}

// anyOverlayClient reports whether a client takes overlays: with none (only
// the web UI attached, say), a takeover would hold nobody for a second.
func anyOverlayClient(clients []sbshserver.ClientInfo) bool {
	for _, c := range clients {
		if !c.NoOverlays {
			return true
		}
	}
	return false
}

// playStopping shows the stopping scene on every client for
// termanim.StoppingDuration, ending on the frame that names the action, then
// gives the clients their screens back. Keystrokes are dropped meanwhile.
func (o *overlayService) playStopping(ctx context.Context, srv overlaySurface, action termanim.Action) error {
	o.takeover.Lock()
	defer o.takeover.Unlock()
	beginCtx, cancelBegin := context.WithTimeout(ctx, takeoverBeginTimeout)
	tk, err := srv.BeginTakeover(beginCtx, sbshserver.Target{All: true},
		sbshserver.TakeoverOptions{Input: sbshserver.InputDrop})
	cancelBegin()
	if err != nil {
		return err
	}
	st := o.status
	st.Action = action
	player := termanim.NewPlayer(takeoverWriter{tk}, o.depth)
	playErr := player.Start()
	if playErr == nil {
		playCtx, cancelPlay := context.WithTimeout(ctx, termanim.StoppingDuration)
		_ = player.Run(playCtx, termanim.RunOptions{
			Scene:  o.scene,
			Size:   tk.Size,
			Status: func() termanim.Status { return st },
			Resize: tk.Resized(),
		})
		cancelPlay()
		cols, rows := tk.Size()
		playErr = player.Render(o.scene.Frame(termanim.StoppingDuration, cols, rows, st))
	}
	// End restores the alternate screen, cursor and SGR state and the
	// screen contents, so the player's own Stop is not needed.
	if endErr := tk.End(); endErr != nil {
		return endErr
	}
	return playErr
}

// takeoverWriter is an io.Writer over a takeover's frames.
type takeoverWriter struct{ tk overlayTakeover }

func (w takeoverWriter) Write(p []byte) (int, error) {
	if err := w.tk.Write(p); err != nil {
		return 0, err
	}
	return len(p), nil
}

// notifyRPC is the Kukeon JSON-RPC service registered through sbsh's
// WithHandlers. It is its own type so net/rpc sees only Notify.
type notifyRPC struct{ o *overlayService }

// Notify serves Kukeon.Notify.
func (r notifyRPC) Notify(args kukettynotify.NotifyArgs, _ *kukettynotify.NotifyReply) error {
	return r.o.notify(context.Background(), args)
}
