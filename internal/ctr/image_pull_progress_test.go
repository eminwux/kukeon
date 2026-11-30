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

//nolint:testpackage // exercises the unexported pull tracker and aggregation
package ctr

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/containerd/containerd/v2/core/content"
	"github.com/containerd/containerd/v2/core/images"
	"github.com/containerd/errdefs"
	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

func layerDesc(name string, size int64) ocispec.Descriptor {
	return ocispec.Descriptor{
		MediaType: ocispec.MediaTypeImageLayerGzip, Digest: digest.FromString(name), Size: size,
	}
}

// ingestRef is the ref containerd downloads desc under.
func ingestRef(desc ocispec.Descriptor) string { return "layer-" + desc.Digest.String() }

func digestSet(descs ...ocispec.Descriptor) map[digest.Digest]struct{} {
	out := map[digest.Digest]struct{}{}
	for _, d := range descs {
		out[d.Digest] = struct{}{}
	}
	return out
}

// fakePullStore is a content store with active downloads and finished blobs.
type fakePullStore struct {
	mu      sync.Mutex
	active  map[string]int64
	present map[digest.Digest]struct{}
	err     error
	// onList runs after ListStatuses took its snapshot.
	onList func()
}

func (s *fakePullStore) ListStatuses(context.Context, ...string) ([]content.Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	out := make([]content.Status, 0, len(s.active))
	for ref, offset := range s.active {
		out = append(out, content.Status{Ref: ref, Offset: offset})
	}
	if s.onList != nil {
		s.onList()
	}
	return out, nil
}

func (s *fakePullStore) Info(_ context.Context, dgst digest.Digest) (content.Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.present[dgst]; !ok {
		return content.Info{}, fmt.Errorf("content %s: %w", dgst, errdefs.ErrNotFound)
	}
	return content.Info{Digest: dgst}, nil
}

func TestCountPull(t *testing.T) {
	a, b, shared := layerDesc("a", 100), layerDesc("b", 50), layerDesc("shared", 30)
	cases := []struct {
		name    string
		layers  []ocispec.Descriptor
		present map[digest.Digest]struct{}
		active  map[string]int64
		want    pullCounts
	}{
		{name: "no layers yet"},
		{
			name: "layer present", layers: []ocispec.Descriptor{a}, present: digestSet(a),
			want: pullCounts{bytesDone: 100, bytesTotal: 100, layersDone: 1, layersTotal: 1},
		},
		{
			name: "layer active at an offset", layers: []ocispec.Descriptor{a},
			active: map[string]int64{ingestRef(a): 40},
			want:   pullCounts{bytesDone: 40, bytesTotal: 100, layersTotal: 1},
		},
		{
			name: "layer waiting", layers: []ocispec.Descriptor{a, b},
			active: map[string]int64{ingestRef(a): 40},
			want:   pullCounts{bytesDone: 40, bytesTotal: 150, layersTotal: 2},
		},
		{
			name: "shared layer already present", layers: []ocispec.Descriptor{shared, a},
			present: digestSet(shared), active: map[string]int64{ingestRef(a): 10},
			want: pullCounts{bytesDone: 40, bytesTotal: 130, layersDone: 1, layersTotal: 2},
		},
		{
			name: "present wins over a stale download", layers: []ocispec.Descriptor{a},
			present: digestSet(a), active: map[string]int64{ingestRef(a): 99},
			want: pullCounts{bytesDone: 100, bytesTotal: 100, layersDone: 1, layersTotal: 1},
		},
		{
			name: "another image's download is not counted", layers: []ocispec.Descriptor{a},
			active: map[string]int64{ingestRef(b): 50},
			want:   pullCounts{bytesTotal: 100, layersTotal: 1},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := countPull(context.Background(), c.layers, c.present, c.active); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

// Two refs that share a layer each count its one download.
func TestCountPullSharedLayerOfTwoRefs(t *testing.T) {
	shared, a, b := layerDesc("shared", 100), layerDesc("a", 10), layerDesc("b", 20)
	active := map[string]int64{ingestRef(shared): 60}
	first := countPull(context.Background(), []ocispec.Descriptor{shared, a}, nil, active)
	second := countPull(context.Background(), []ocispec.Descriptor{shared, b}, nil, active)
	if first.bytesDone != 60 || first.bytesTotal != 110 || second.bytesDone != 60 || second.bytesTotal != 120 {
		t.Errorf("got %+v and %+v", first, second)
	}
}

func TestSampleTracksProgressAndRate(t *testing.T) {
	start := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	a, b := layerDesc("a", 1000), layerDesc("b", 500)
	store := &fakePullStore{active: map[string]int64{}, present: digestSet(b)}
	p := newTrackedPull("img", start)
	present := map[digest.Digest]struct{}{}
	sample := func(after time.Duration) PullProgress {
		t.Helper()
		if err := p.sample(context.Background(), store, present, start.Add(after)); err != nil {
			t.Fatal(err)
		}
		return p.snapshot()
	}

	if got := sample(time.Second); got.BytesTotal != 0 || !got.LastProgress.Equal(start) {
		t.Errorf("before the manifest: %+v", got)
	}
	p.addLayers([]ocispec.Descriptor{a, b})
	got := sample(2 * time.Second)
	if got.BytesDone != 500 || got.BytesTotal != 1500 || got.LayersDone != 1 || got.LayersTotal != 2 {
		t.Errorf("first sample: %+v", got)
	}
	if got.BytesPerSecond != 0 {
		t.Errorf("a layer the realm already had counts toward the rate: %d", got.BytesPerSecond)
	}
	store.active[ingestRef(a)] = 200
	if got = sample(4 * time.Second); got.BytesDone != 700 || got.BytesPerSecond != 100 {
		t.Errorf("after 200 bytes in 2s: %+v", got)
	}
	// Frozen: the time of the last progress stays.
	if got = sample(9 * time.Second); !got.LastProgress.Equal(start.Add(4 * time.Second)) {
		t.Errorf("frozen pull moved lastProgress to %v", got.LastProgress)
	}
	// A restarted download has fewer bytes: not progress until it grows again.
	store.active[ingestRef(a)] = 50
	if got = sample(10 * time.Second); got.BytesDone != 550 || !got.LastProgress.Equal(start.Add(4*time.Second)) {
		t.Errorf("restarted download: %+v", got)
	}
	store.active[ingestRef(a)] = 60
	if got = sample(11 * time.Second); !got.LastProgress.Equal(start.Add(11 * time.Second)) {
		t.Errorf("growing again: %+v", got)
	}
	// A failed read keeps the last progress.
	store.err = errors.New("unavailable")
	if err := p.sample(context.Background(), store, present, start.Add(12*time.Second)); err == nil {
		t.Error("failed read reported no error")
	}
	if after := p.snapshot(); after != got {
		t.Errorf("failed read changed the progress: %+v, was %+v", after, got)
	}
}

// A layer that finishes between the two reads counts in full.
func TestSampleLayerFinishingBetweenReads(t *testing.T) {
	a := layerDesc("a", 100)
	store := &fakePullStore{active: map[string]int64{ingestRef(a): 90}, present: map[digest.Digest]struct{}{}}
	store.onList = func() {
		delete(store.active, ingestRef(a))
		store.present[a.Digest] = struct{}{}
	}
	p := newTrackedPull("img", time.Now())
	p.addLayers([]ocispec.Descriptor{a})
	if err := p.sample(context.Background(), store, map[digest.Digest]struct{}{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := p.snapshot(); got.BytesDone != 100 || got.LayersDone != 1 {
		t.Errorf("got %+v", got)
	}
}

func TestPullRateSpansRecentSamples(t *testing.T) {
	start := time.Now()
	p := newTrackedPull("img", start)
	// 1000 B/s for a while, then 10 B/s for longer than the window.
	var done int64
	for i := range 3 * pullRateSamples {
		if i < pullRateSamples {
			done += 1000
		} else {
			done += 10
		}
		p.observe(start.Add(time.Duration(i)*time.Second), pullCounts{bytesDone: done, bytesTotal: 1 << 20})
	}
	if got := p.snapshot().BytesPerSecond; got != 10 {
		t.Errorf("rate = %d, want the recent 10", got)
	}
	if len(p.samples) != pullRateSamples {
		t.Errorf("%d samples kept, want %d", len(p.samples), pullRateSamples)
	}
}

// The whole layer set is known as soon as the manifest is handled, however
// many layers it has: containerd starts at most 32 fetches at a time, so
// layers recorded as their fetch starts would make the total grow.
func TestWrapHandlerRecordsAllLayersOfTheManifest(t *testing.T) {
	const count = 100
	children := []ocispec.Descriptor{
		{MediaType: ocispec.MediaTypeImageConfig, Digest: digest.FromString("config"), Size: 7},
	}
	for i := range count {
		children = append(children, layerDesc(strconv.Itoa(i), 10))
	}
	children = append(children, layerDesc("0", 10)) // the same layer twice
	manifest := ocispec.Descriptor{MediaType: ocispec.MediaTypeImageManifest, Digest: digest.FromString("m")}

	p := newTrackedPull("img", time.Now())
	h := p.wrapHandler(images.HandlerFunc(
		func(context.Context, ocispec.Descriptor) ([]ocispec.Descriptor, error) { return children, nil }))
	got, err := h.Handle(context.Background(), manifest)
	if err != nil || len(got) != len(children) {
		t.Fatalf("wrapped handler returned %d children, %v; want %d", len(got), err, len(children))
	}
	if n := len(p.layers); n != count {
		t.Errorf("%d layers recorded, want %d", n, count)
	}

	wantErr := errors.New("fetch failed")
	failing := newTrackedPull("img", time.Now())
	h = failing.wrapHandler(images.HandlerFunc(
		func(context.Context, ocispec.Descriptor) ([]ocispec.Descriptor, error) { return children, wantErr }))
	if _, err = h.Handle(context.Background(), manifest); !errors.Is(err, wantErr) {
		t.Errorf("wrapped handler returned %v, want %v", err, wantErr)
	}
	if len(failing.layers) != 0 {
		t.Error("layers recorded from a failed handler")
	}
}

func TestTrackPullSharesAnEntryPerRef(t *testing.T) {
	var tr pullTracker
	store := &fakePullStore{}
	key := pullKey{"default.kukeon.io", "docker.io/library/app:1"}
	pullErr := errors.New("registry unavailable")

	type pull struct {
		id      string
		release chan error
		done    chan error
	}
	begin := func(key pullKey, id string) pull {
		p := pull{id: id, release: make(chan error), done: make(chan error, 1)}
		started := make(chan struct{})
		go func() {
			p.done <- tr.trackPull(context.Background(), store, key, id,
				func(func(images.Handler) images.Handler) error {
					close(started)
					return <-p.release
				})
		}()
		<-started
		return p
	}
	entries := func() (int, int) {
		tr.mu.Lock()
		defer tr.mu.Unlock()
		return len(tr.pulls), len(tr.waiters)
	}

	first, second := begin(key, "c1"), begin(key, "c2")
	// The same ref in another realm is its own pull.
	other := begin(pullKey{"team.kukeon.io", key.ref}, "c1")
	if pulls, waiters := entries(); pulls != 2 || waiters != 3 {
		t.Fatalf("%d pulls and %d waiters, want 2 and 3", pulls, waiters)
	}

	tr.mu.Lock()
	shared := tr.pulls[key]
	tr.mu.Unlock()
	shared.observe(time.Now(), pullCounts{bytesDone: 5, bytesTotal: 10, layersTotal: 1})
	for _, id := range []string{"c1", "c2"} {
		got, ok := tr.status(key.namespace, id)
		if !ok || got.Ref != key.ref || got.BytesDone != 5 || got.Unpacking {
			t.Errorf("%s: got %+v, %v", id, got, ok)
		}
	}
	if got, ok := tr.status("team.kukeon.io", "c1"); !ok || got.BytesDone != 0 {
		t.Errorf("other realm: got %+v, %v", got, ok)
	}
	if _, ok := tr.status(key.namespace, "c3"); ok {
		t.Error("a container that waits for nothing has a status")
	}

	// The first ends with an error: the second still reports.
	first.release <- pullErr
	if err := <-first.done; !errors.Is(err, pullErr) {
		t.Errorf("trackPull returned %v, want the pull's error", err)
	}
	if _, ok := tr.status(key.namespace, "c1"); ok {
		t.Error("a failed pull still has a status")
	}
	if _, ok := tr.status(key.namespace, "c2"); !ok {
		t.Error("the second pull lost its status with the first")
	}
	second.release <- nil
	other.release <- nil
	if err := errors.Join(<-second.done, <-other.done); err != nil {
		t.Errorf("trackPull returned %v", err)
	}
	if pulls, waiters := entries(); pulls != 0 || waiters != 0 {
		t.Errorf("%d pulls and %d waiters left", pulls, waiters)
	}
}

// The progress reader ends with the last pull of its ref.
func TestTrackPullStopsItsReader(t *testing.T) {
	var tr pullTracker
	stopped := false
	_ = tr.trackPull(context.Background(), &fakePullStore{}, pullKey{"ns", "img"}, "",
		func(func(images.Handler) images.Handler) error {
			tr.mu.Lock()
			defer tr.mu.Unlock()
			if len(tr.waiters) != 0 {
				t.Error("a pull without a container has a waiter")
			}
			p := tr.pulls[pullKey{"ns", "img"}]
			stop := p.stop
			p.stop = func() { stopped = true; stop() }
			return nil
		})
	if !stopped {
		t.Error("the progress reader was not stopped")
	}
}

func TestTrackUnpack(t *testing.T) {
	var tr pullTracker
	key := pullKey{"ns", "img"}
	for _, want := range []error{nil, errors.New("no space left")} {
		err := tr.trackUnpack(key, "c1", func() error {
			got, ok := tr.status("ns", "c1")
			if !ok || !got.Unpacking || got.Ref != "img" || got.StartedAt.IsZero() || got.BytesTotal != 0 {
				t.Errorf("during the unpack: %+v, %v", got, ok)
			}
			return want
		})
		if !errors.Is(err, want) {
			t.Errorf("trackUnpack returned %v, want %v", err, want)
		}
		if _, ok := tr.status("ns", "c1"); ok {
			t.Error("a finished unpack still has a status")
		}
	}
}
