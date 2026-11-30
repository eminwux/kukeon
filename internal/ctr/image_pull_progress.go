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

package ctr

import (
	"context"
	"sync"
	"time"

	"github.com/containerd/containerd/v2/core/content"
	"github.com/containerd/containerd/v2/core/images"
	"github.com/containerd/containerd/v2/core/remotes"
	"github.com/containerd/errdefs"
	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

// pullPollInterval is how often an image pull's progress is read from
// containerd's content store.
const pullPollInterval = time.Second

// pullRateSamples is how many progress samples the download rate spans.
const pullRateSamples = 10

// PullProgress is the ctr-layer view of the image pull or unpack a container
// waits for (issue #1845). The runner re-encodes it onto the wire type, so
// this package does not import pkg/api for it.
type PullProgress struct {
	// Ref is the normalized image reference.
	Ref string
	// Unpacking is set while the image is being unpacked, not downloaded.
	// An unpack reports no bytes or layers.
	Unpacking bool
	// BytesDone and BytesTotal count the image's layers. BytesTotal is 0
	// until the image's manifest has been read.
	BytesDone, BytesTotal   int64
	LayersDone, LayersTotal int
	// BytesPerSecond is the download rate over the last pullRateSamples
	// samples.
	BytesPerSecond int64
	StartedAt      time.Time
	// LastProgress is when BytesDone last grew, or StartedAt.
	LastProgress time.Time
}

// pullKey identifies an image pull: one ref in one containerd namespace.
type pullKey struct{ namespace, ref string }

// pullWaiterKey identifies a container waiting for its image.
type pullWaiterKey struct{ namespace, containerID string }

// pullTracker records the image pulls and unpacks in flight and which
// container waits for which. Pulls of one image in one namespace share a
// trackedPull, as they share containerd's downloads. The zero value is ready
// to use.
type pullTracker struct {
	mu      sync.Mutex
	pulls   map[pullKey]*trackedPull
	waiters map[pullWaiterKey]*pullWaiter
}

// pullWaiter is what one container waits for.
type pullWaiter struct {
	progress func() PullProgress
}

// pullContentStore is the part of containerd's content store that reports
// download progress.
type pullContentStore interface {
	ListStatuses(ctx context.Context, filters ...string) ([]content.Status, error)
	Info(ctx context.Context, dgst digest.Digest) (content.Info, error)
}

// trackPull runs pull and, until it returns, reports its progress to
// status(namespace, containerID). pull must pass the wrapper it is given to
// containerd (WithImageHandlerWrapper): that is how the image's layers become
// known. An empty containerID tracks the pull without a waiting container.
// ctx carries the namespace, for reads of store.
func (t *pullTracker) trackPull(
	ctx context.Context, store pullContentStore, key pullKey, containerID string,
	pull func(wrap func(images.Handler) images.Handler) error,
) error {
	p := t.acquire(ctx, store, key)
	defer t.release(key, p)
	defer t.wait(key.namespace, containerID, p.snapshot)()
	return pull(p.wrapHandler)
}

// trackUnpack runs unpack and reports it as an unpack of key's image to
// status(namespace, containerID) until it returns.
func (t *pullTracker) trackUnpack(key pullKey, containerID string, unpack func() error) error {
	now := time.Now()
	progress := PullProgress{Ref: key.ref, Unpacking: true, StartedAt: now, LastProgress: now}
	defer t.wait(key.namespace, containerID, func() PullProgress { return progress })()
	return unpack()
}

// status returns what the container waits for; false when it waits for no
// image.
func (t *pullTracker) status(namespace, containerID string) (PullProgress, bool) {
	t.mu.Lock()
	w := t.waiters[pullWaiterKey{namespace, containerID}]
	t.mu.Unlock()
	if w == nil {
		return PullProgress{}, false
	}
	return w.progress(), true
}

// acquire returns key's pull, starting its progress reader when it is the
// first.
func (t *pullTracker) acquire(ctx context.Context, store pullContentStore, key pullKey) *trackedPull {
	t.mu.Lock()
	defer t.mu.Unlock()
	p := t.pulls[key]
	if p == nil {
		p = newTrackedPull(key.ref, time.Now())
		pollCtx, stop := context.WithCancel(ctx)
		p.stop = stop
		if t.pulls == nil {
			t.pulls = make(map[pullKey]*trackedPull)
		}
		t.pulls[key] = p
		go p.poll(pollCtx, store)
	}
	p.users++
	return p
}

// release drops one use of p, ending its progress reader with the last.
func (t *pullTracker) release(key pullKey, p *trackedPull) {
	t.mu.Lock()
	defer t.mu.Unlock()
	p.users--
	if p.users == 0 {
		p.stop()
		delete(t.pulls, key)
	}
}

// wait records that the container waits for what progress reports, and
// returns the function that ends the wait.
func (t *pullTracker) wait(namespace, containerID string, progress func() PullProgress) func() {
	if containerID == "" {
		return func() {}
	}
	key := pullWaiterKey{namespace, containerID}
	w := &pullWaiter{progress: progress}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.waiters == nil {
		t.waiters = make(map[pullWaiterKey]*pullWaiter)
	}
	t.waiters[key] = w
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.waiters[key] == w {
			delete(t.waiters, key)
		}
	}
}

// trackedPull is one image pull in flight.
type trackedPull struct {
	// users and stop belong to the pullTracker and its lock.
	users int
	stop  context.CancelFunc

	mu       sync.Mutex
	layers   []ocispec.Descriptor
	known    map[digest.Digest]struct{}
	progress PullProgress
	samples  []pullSample
}

// pullSample is how much of a pull was done at a moment.
type pullSample struct {
	at    time.Time
	bytes int64
}

func newTrackedPull(ref string, now time.Time) *trackedPull {
	return &trackedPull{
		known:    make(map[digest.Digest]struct{}),
		progress: PullProgress{Ref: ref, StartedAt: now, LastProgress: now},
	}
}

func (p *trackedPull) snapshot() PullProgress {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.progress
}

// wrapHandler records the layers h returns as a manifest's children. They
// come filtered to the pulled platform and all at once, before the first of
// them is fetched. An image handler (WithImageHandler) would see each layer
// only when its fetch starts, and containerd bounds how many run at a time,
// so the total of an image with many layers would grow during the pull.
func (p *trackedPull) wrapHandler(h images.Handler) images.Handler {
	return images.HandlerFunc(func(ctx context.Context, desc ocispec.Descriptor) ([]ocispec.Descriptor, error) {
		children, err := h.Handle(ctx, desc)
		if err == nil {
			p.addLayers(children)
		}
		return children, err
	})
}

// addLayers records the layers among descs, each digest once.
func (p *trackedPull) addLayers(descs []ocispec.Descriptor) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, desc := range descs {
		if !images.IsLayerType(desc.MediaType) {
			continue
		}
		if _, ok := p.known[desc.Digest]; ok {
			continue
		}
		p.known[desc.Digest] = struct{}{}
		p.layers = append(p.layers, desc)
	}
}

// poll samples the pull's progress until ctx ends. A failed read skips the
// sample: progress is display data and never affects the pull.
func (p *trackedPull) poll(ctx context.Context, store pullContentStore) {
	ticker := time.NewTicker(pullPollInterval)
	defer ticker.Stop()
	present := make(map[digest.Digest]struct{})
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			_ = p.sample(ctx, store, present, now)
		}
	}
}

// sample reads the pull's progress from store. present holds the layers
// earlier samples found complete, and is added to.
func (p *trackedPull) sample(
	ctx context.Context, store pullContentStore, present map[digest.Digest]struct{}, now time.Time,
) error {
	p.mu.Lock()
	layers := p.layers[:len(p.layers):len(p.layers)]
	p.mu.Unlock()
	if len(layers) == 0 {
		return nil
	}
	// The active downloads are read before the finished layers, so a layer
	// that finishes in between is counted as finished rather than not at all.
	statuses, err := store.ListStatuses(ctx)
	if err != nil {
		return err
	}
	active := make(map[string]int64, len(statuses))
	for _, st := range statuses {
		active[st.Ref] = st.Offset
	}
	for _, layer := range layers {
		if _, ok := present[layer.Digest]; ok {
			continue
		}
		_, err = store.Info(ctx, layer.Digest)
		switch {
		case err == nil:
			present[layer.Digest] = struct{}{}
		case !errdefs.IsNotFound(err):
			return err
		}
	}
	p.observe(now, countPull(ctx, layers, present, active))
	return nil
}

// pullCounts is how much of an image's layers is downloaded.
type pullCounts struct {
	bytesDone, bytesTotal   int64
	layersDone, layersTotal int
}

// countPull adds up layers: one in present counts in full, one being
// downloaded counts its offset in active (keyed by containerd's ingest ref),
// any other counts nothing yet.
func countPull(
	ctx context.Context, layers []ocispec.Descriptor, present map[digest.Digest]struct{}, active map[string]int64,
) pullCounts {
	counts := pullCounts{layersTotal: len(layers)}
	for _, layer := range layers {
		counts.bytesTotal += layer.Size
		if _, ok := present[layer.Digest]; ok {
			counts.bytesDone += layer.Size
			counts.layersDone++
			continue
		}
		counts.bytesDone += min(active[remotes.MakeRefKey(ctx, layer)], layer.Size)
	}
	return counts
}

// observe updates the progress with counts read at now.
func (p *trackedPull) observe(now time.Time, counts pullCounts) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if counts.bytesDone > p.progress.BytesDone {
		p.progress.LastProgress = now
	}
	p.progress.BytesDone, p.progress.BytesTotal = counts.bytesDone, counts.bytesTotal
	p.progress.LayersDone, p.progress.LayersTotal = counts.layersDone, counts.layersTotal

	p.samples = append(p.samples, pullSample{at: now, bytes: counts.bytesDone})
	if extra := len(p.samples) - pullRateSamples; extra > 0 {
		p.samples = p.samples[extra:]
	}
	p.progress.BytesPerSecond = pullRate(p.samples)
}

// pullRate is the download rate across samples in bytes per second; 0 for
// fewer than two, and when a restarted download left fewer bytes than before.
func pullRate(samples []pullSample) int64 {
	if len(samples) == 0 {
		return 0
	}
	first, last := samples[0], samples[len(samples)-1]
	elapsed := last.at.Sub(first.at).Seconds()
	if elapsed <= 0 || last.bytes <= first.bytes {
		return 0
	}
	return int64(float64(last.bytes-first.bytes) / elapsed)
}

// ImagePullStatus returns the image pull or unpack the container
// containerID of namespace waits for; false when it waits for none.
func (c *client) ImagePullStatus(namespace, containerID string) (PullProgress, bool) {
	return c.pulls.status(namespace, containerID)
}
