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

//nolint:testpackage // exercises the unexported pull tracker
package ctr

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/containerd/containerd/v2/core/images"
	"github.com/containerd/containerd/v2/core/remotes"
	"github.com/containerd/containerd/v2/plugins/content/local"
	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

// gatedReader returns data up to pause, then the rest once gate is closed.
type gatedReader struct {
	data  io.Reader
	pause int64
	gate  <-chan struct{}
}

func (r *gatedReader) Read(p []byte) (int, error) {
	if r.pause == 0 {
		<-r.gate
		return r.data.Read(p)
	}
	n, err := r.data.Read(p[:min(int64(len(p)), r.pause)])
	r.pause -= int64(n)
	return n, err
}

// TestTrackPullFollowsContainerdsDownload runs containerd's own fetch
// handlers, dispatcher and content store, as its client's Pull does, against
// layers that pause partway: the tracker must recognize containerd's
// downloads, report their offsets and know the total before a layer is done.
func TestTrackPullFollowsContainerdsDownload(t *testing.T) {
	// containerd writes a download in 1 MiB chunks.
	const chunk = 1 << 20
	const layerSize = 3 * chunk
	const layerCount = 3

	store, err := local.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	blobs := make(map[digest.Digest][]byte)
	add := func(mediaType string, data []byte) ocispec.Descriptor {
		desc := ocispec.Descriptor{MediaType: mediaType, Digest: digest.FromBytes(data), Size: int64(len(data))}
		blobs[desc.Digest] = data
		return desc
	}
	manifest := ocispec.Manifest{
		MediaType: ocispec.MediaTypeImageManifest,
		Config:    add(ocispec.MediaTypeImageConfig, []byte("{}")),
	}
	manifest.SchemaVersion = 2
	for i := range layerCount {
		manifest.Layers = append(manifest.Layers,
			add(ocispec.MediaTypeImageLayerGzip, bytes.Repeat([]byte{byte(i + 1)}, layerSize)))
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	root := add(ocispec.MediaTypeImageManifest, raw)

	gate := make(chan struct{})
	fetcher := remotes.FetcherFunc(func(_ context.Context, desc ocispec.Descriptor) (io.ReadCloser, error) {
		data, ok := blobs[desc.Digest]
		if !ok {
			return nil, fmt.Errorf("unknown blob %s", desc.Digest)
		}
		if !images.IsLayerType(desc.MediaType) {
			return io.NopCloser(bytes.NewReader(data)), nil
		}
		return io.NopCloser(&gatedReader{data: bytes.NewReader(data), pause: chunk, gate: gate}), nil
	})

	var tr pullTracker
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// waitFor polls the status until it has done bytes.
	waitFor := func(done int64) PullProgress {
		var got PullProgress
		for ctx.Err() == nil {
			got, _ = tr.status("ns", "c1")
			if got.BytesDone == done {
				return got
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Errorf("status never reached %d bytes: %+v", done, got)
		return got
	}

	err = tr.trackPull(ctx, store, pullKey{"ns", "img"}, "c1",
		func(wrap func(images.Handler) images.Handler) error {
			handler := images.Handlers(remotes.FetchHandler(store, fetcher), images.ChildrenHandler(store))
			pulled := make(chan error, 1)
			go func() { pulled <- images.Dispatch(ctx, wrap(handler), nil, root) }()

			paused := waitFor(layerCount * chunk)
			if paused.BytesTotal != layerCount*layerSize || paused.LayersTotal != layerCount || paused.LayersDone != 0 {
				t.Errorf("paused: %+v", paused)
			}
			close(gate)
			if pullErr := <-pulled; pullErr != nil {
				return pullErr
			}
			// The pull is held open here until a sample sees it complete.
			finished := waitFor(layerCount * layerSize)
			if finished.LayersDone != layerCount || !finished.LastProgress.After(paused.LastProgress) {
				t.Errorf("finished: %+v, paused: %+v", finished, paused)
			}
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := tr.status("ns", "c1"); ok {
		t.Errorf("status after the pull: %+v", got)
	}
}
