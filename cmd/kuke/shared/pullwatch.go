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
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/eminwux/kukeon/internal/attachscreen"
	"github.com/eminwux/kukeon/internal/termanim"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// PullWatch is what WatchPulls watches and how it reports it.
type PullWatch struct {
	// Cells are the cells the call creates or starts, by name and scope.
	// With none, nothing is watched.
	Cells []v1beta1.CellDoc
	// Screens draws the starting screen of the first cell during a pull;
	// the zero value only prints the warnings.
	Screens Screens
	// Container is the container the starting screen is for; empty picks
	// it as `kuke attach` does.
	Container string
	// ErrOut gets one warning per image pulled into a realm.
	ErrOut io.Writer
	// Dial returns the client the cells are read with, which WatchPulls
	// closes. It must not be the one call uses: a client drops its
	// connection, and any call on it, when the context of one call ends.
	Dial func() (kukeonv1.Client, error)
}

// WatchPulls runs call, a blocking request that creates or starts w.Cells,
// and returns its result. While call runs, the cells are reread every
// attachscreen.PollInterval; the first image pull seen is announced, and
// opens the starting screen when w.Screens is on, until call returns (issue
// #1845). ^C on that screen returns at once, without waiting for call:
// kukeond finishes the request. A call that pulls nothing prints and draws
// nothing.
func WatchPulls[T any](ctx context.Context, w PullWatch, call func() (T, error)) (T, error) {
	if len(w.Cells) == 0 {
		return call()
	}
	var result T
	var err error
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		result, err = call()
	}()

	if watchErr := w.watch(ctx, finished); watchErr != nil {
		var none T
		return none, watchErr
	}
	return result, err
}

// watch reports the cells' pulls until finished is closed. Its error is
// errStartCanceled: the operator stopped waiting.
func (w PullWatch) watch(ctx context.Context, finished <-chan struct{}) error {
	p := newPullPoller(w)
	pollCtx, stopPoll := context.WithCancel(ctx)
	polled := make(chan struct{})
	go func() {
		defer close(polled)
		p.poll(pollCtx)
	}()
	defer func() {
		stopPoll()
		<-polled
	}()

	if w.Screens.Enabled() {
		select {
		case <-finished:
		case <-p.pulling:
			if w.drawPull(ctx, p, finished) {
				return errStartCanceled
			}
		}
	}
	<-finished
	return nil
}

// drawPull draws the starting screen until finished is closed. It reports
// whether the operator canceled it. ^C is only taken over while the screen
// is drawn.
func (w PullWatch) drawPull(ctx context.Context, p *pullPoller, finished <-chan struct{}) bool {
	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	drawCtx, done := context.WithCancel(sigCtx)
	defer done()
	go func() {
		select {
		case <-finished:
			done()
		case <-drawCtx.Done():
		}
	}()
	p.holdWarnings()
	defer p.releaseWarnings()
	w.Screens.drawStarting(drawCtx, p.screenStatus)
	// When ctx itself ended, call returns on its own and says why.
	return sigCtx.Err() != nil && ctx.Err() == nil
}

// pulledImage is an image pulled into a realm.
type pulledImage struct{ realm, ref string }

// pullPoller rereads a PullWatch's cells and reports their image pulls.
type pullPoller struct {
	cells     []v1beta1.CellDoc
	container string
	dial      func() (kukeonv1.Client, error)
	// pulling is closed after the first pull is announced.
	pulling chan struct{}
	// warned is used by poll only.
	warned map[pulledImage]struct{}

	mu     sync.Mutex
	errOut io.Writer
	// held collects the warnings that come while the screen is drawn.
	holding bool
	held    strings.Builder
	status  termanim.Status
}

func newPullPoller(w PullWatch) *pullPoller {
	p := &pullPoller{
		container: w.Container,
		dial:      w.Dial,
		errOut:    w.ErrOut,
		pulling:   make(chan struct{}),
		warned:    make(map[pulledImage]struct{}),
	}
	// Only the name and scope: call may still be using the documents.
	for _, cell := range w.Cells {
		p.cells = append(p.cells, v1beta1.CellDoc{
			Metadata: v1beta1.CellMetadata{Name: cell.Metadata.Name},
			Spec: v1beta1.CellSpec{
				RealmID: cell.Spec.RealmID, SpaceID: cell.Spec.SpaceID, StackID: cell.Spec.StackID,
			},
		})
	}
	return p
}

// poll rereads the cells until ctx ends. It connects on its first read, one
// interval in, so a quick call costs no second connection. Failed reads are
// skipped: the cell may not exist yet, and call reports a daemon that is down.
func (p *pullPoller) poll(ctx context.Context) {
	ticker := time.NewTicker(attachscreen.PollInterval)
	defer ticker.Stop()
	var client kukeonv1.Client
	defer func() {
		if client != nil {
			_ = client.Close()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if client == nil {
			c, err := p.dial()
			if err != nil {
				continue
			}
			client = c
		}
		for i, cell := range p.cells {
			if get, err := client.GetCell(ctx, cell); err == nil && get.MetadataExists {
				p.observe(i, get.Cell)
			}
		}
		p.signalPulling()
	}
}

// observe announces the pulls of cell, the i-th watched one, and updates the
// screen from the first.
func (p *pullPoller) observe(i int, cell v1beta1.CellDoc) {
	if i == 0 {
		status := attachscreen.Status(cell, attachscreen.Container(cell, p.container), time.Now())
		p.mu.Lock()
		p.status = status
		p.mu.Unlock()
	}
	for _, c := range cell.Status.Containers {
		// An unpack alone downloads nothing: the image is in the realm.
		if c.ImagePull == nil || c.ImagePull.State != v1beta1.ImagePullPulling {
			continue
		}
		image := pulledImage{p.cells[i].Spec.RealmID, c.ImagePull.Ref}
		if _, ok := p.warned[image]; ok {
			continue
		}
		p.warned[image] = struct{}{}
		p.warn(fmt.Sprintf("image %s not present in realm %q; pulling from registry\n", image.ref, image.realm))
	}
}

// signalPulling closes pulling once a pull has been announced.
func (p *pullPoller) signalPulling() {
	if len(p.warned) == 0 {
		return
	}
	select {
	case <-p.pulling:
	default:
		close(p.pulling)
	}
}

func (p *pullPoller) screenStatus() termanim.Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status
}

// warn prints line, or keeps it while warnings are held.
func (p *pullPoller) warn(line string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.holding {
		p.held.WriteString(line)
		return
	}
	_, _ = io.WriteString(p.errOut, line)
}

// holdWarnings keeps warnings off the screen until releaseWarnings prints
// them.
func (p *pullPoller) holdWarnings() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.holding = true
}

func (p *pullPoller) releaseWarnings() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.holding = false
	_, _ = io.WriteString(p.errOut, p.held.String())
	p.held.Reset()
}
