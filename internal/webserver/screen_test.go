// Copyright 2026 Emiliano Spinella (eminwux)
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

package webserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/sbsh/pkg/attach"
	"github.com/gorilla/websocket"
)

// screenClient answers GetCell with a cell whose state the test changes.
type screenClient struct {
	kukeonv1.FakeClient

	mu  sync.Mutex
	get kukeonv1.GetCellResult
}

func (c *screenClient) GetCell(context.Context, v1.CellDoc) (kukeonv1.GetCellResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.get, nil
}

func (c *screenClient) set(state v1.CellState, cs ...v1.ContainerStatus) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.get.Cell.Status.State = state
	c.get.Cell.Status.Containers = cs
}

func newScreenClient(state v1.CellState, cs ...v1.ContainerStatus) *screenClient {
	c := &screenClient{}
	c.get.MetadataExists, c.get.RootContainerTaskRunning = true, true
	c.get.Cell.Metadata.Name = "c"
	c.get.Cell.Spec.Containers = []v1.ContainerSpec{{ID: "work", Attachable: true}}
	c.set(state, cs...)
	return c
}

func dialScreen(t *testing.T, client kukeonv1.Client, query string) *websocket.Conn {
	t.Helper()
	mux := http.NewServeMux()
	registerScreenRouteWith(mux, func(context.Context) (kukeonv1.Client, error) { return client, nil },
		20*time.Millisecond)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	url := "ws" + strings.TrimPrefix(server.URL, "http") +
		"/api/realms/r/spaces/s/stacks/t/cells/c/containers/work/screen" + query
	ws, _, err := websocket.DefaultDialer.Dial(url, http.Header{"Origin": []string{server.URL}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.Close() })
	_ = ws.SetReadDeadline(time.Now().Add(10 * time.Second))
	return ws
}

type screenDone struct {
	Type      string     `json:"type"`
	Readiness string     `json:"readiness"`
	Cell      v1.CellDoc `json:"cell"`
}

// readScreen reads until the done message, returning the binary output.
func readScreen(t *testing.T, ws *websocket.Conn, onFrame func(n int)) (string, screenDone) {
	t.Helper()
	var out strings.Builder
	frames := 0
	for {
		kind, data, err := ws.ReadMessage()
		if err != nil {
			t.Fatalf("read: %v (output %.200q)", err, out.String())
		}
		if kind == websocket.BinaryMessage {
			out.Write(data)
			frames++
			if onFrame != nil {
				onFrame(frames)
			}
			continue
		}
		var msg screenDone
		if err = json.Unmarshal(data, &msg); err != nil {
			t.Fatal(err)
		}
		switch msg.Type {
		case "ready":
			continue
		case "done":
			return out.String(), msg
		default:
			t.Fatalf("unexpected message %s", data)
		}
	}
}

// TestScreenRouteStreamsUntilAttachable checks a Pending cell's starting
// screen streams at the browser's size, and ends with the cell document once
// the container runs.
func TestScreenRouteStreamsUntilAttachable(t *testing.T) {
	client := newScreenClient(v1.CellStatePending)
	ws := dialScreen(t, client, "?scene=starting")
	if err := ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"resize","cols":100,"rows":30}`)); err != nil {
		t.Fatal(err)
	}
	out, done := readScreen(t, ws, func(n int) {
		if n == 3 {
			client.set(v1.CellStateReady, v1.ContainerStatus{Name: "work", State: v1.ContainerStateReady})
		}
	})
	for _, want := range []string{"\x1b[?1049h", "Starting", "\x1b[?1049l"} {
		if !strings.Contains(out, want) {
			t.Errorf("screen output lacks %q", want)
		}
	}
	if done.Readiness != "Attachable" || done.Cell.Status.State != v1.CellStateReady {
		t.Errorf("done = %+v", done)
	}
}

// TestScreenRouteShowsImagePull checks that a cell waiting for its image
// shows the pull (issue #1845).
func TestScreenRouteShowsImagePull(t *testing.T) {
	client := newScreenClient(v1.CellStatePending, v1.ContainerStatus{
		Name: "work", State: v1.ContainerStateNotCreated,
		ImagePull: &v1.ImagePullStatus{
			Ref: "docker.io/library/app:1", State: v1.ImagePullPulling,
			BytesDone: 171_000_000, BytesTotal: 327_000_000, LastProgress: time.Now(),
		},
	})
	out, done := readScreen(t, dialScreen(t, client, "?scene=starting"), func(n int) {
		if n == 2 {
			client.set(v1.CellStateReady, v1.ContainerStatus{Name: "work", State: v1.ContainerStateReady})
		}
	})
	for _, want := range []string{"Pulling image · docker.io/library/app:1", "171/327 MB  52%"} {
		if !strings.Contains(out, want) {
			t.Errorf("screen output lacks %q: %.600q", want, out)
		}
	}
	if done.Readiness != "Attachable" {
		t.Errorf("done = %+v", done)
	}
}

func TestScreenRouteReadyCellEndsAtOnce(t *testing.T) {
	client := newScreenClient(v1.CellStateReady, v1.ContainerStatus{Name: "work", State: v1.ContainerStateReady})
	out, done := readScreen(t, dialScreen(t, client, ""), nil)
	if out != "" || done.Readiness != "Attachable" {
		t.Errorf("output %q, done %+v", out, done)
	}
	stopped := newScreenClient(v1.CellStateStopped)
	if _, done = readScreen(t, dialScreen(t, stopped, ""), nil); done.Readiness != "Refused" {
		t.Errorf("stopped cell done = %+v", done)
	}
}

// TestScreenRouteSkipBoot waits through the container's setup with skipBoot.
func TestScreenRouteSkipBoot(t *testing.T) {
	setup := v1.ContainerStatus{
		Name: "work", State: v1.ContainerStateReady,
		Supervisor: &v1.SupervisorStatus{Phase: v1.SupervisorPhaseRepos, Current: "app"},
	}
	client := newScreenClient(v1.CellStateReady, setup)
	out, done := readScreen(t, dialScreen(t, client, "?skipBoot=true"), func(n int) {
		if n == 2 {
			running := setup
			running.Supervisor = &v1.SupervisorStatus{Phase: v1.SupervisorPhaseRunning}
			client.set(v1.CellStateReady, running)
		}
	})
	if !strings.Contains(out, "Cloning repositories") || done.Readiness != "Attachable" {
		t.Errorf("output %.300q, done %+v", out, done)
	}
}

// TestScreenRouteReducedMotion checks motion=reduced draws one frame while
// nothing changes.
func TestScreenRouteReducedMotion(t *testing.T) {
	client := newScreenClient(v1.CellStatePending)
	ws := dialScreen(t, client, "?motion=reduced")
	go func() {
		time.Sleep(500 * time.Millisecond)
		client.set(v1.CellStateReady, v1.ContainerStatus{Name: "work", State: v1.ContainerStateReady})
	}()
	out, _ := readScreen(t, ws, nil)
	if n := strings.Count(out, "\x1b[?2026h"); n != 1 {
		t.Errorf("reduced motion drew %d frames, want 1", n)
	}
}

func TestScreenRouteRejectsUnknownScene(t *testing.T) {
	mux := http.NewServeMux()
	registerScreenRouteWith(mux, func(context.Context) (kukeonv1.Client, error) { return nil, errors.New("unused") },
		time.Second)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/api/realms/r/spaces/s/stacks/t/cells/c/containers/work/screen?scene=bogus", nil))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

// bootClient is an attach client whose cell reports a boot terminal that
// handed over to the workload after the session started.
type bootClient struct {
	attachClient
}

func (c *bootClient) GetCell(context.Context, v1.CellDoc) (kukeonv1.GetCellResult, error) {
	get := c.cell
	get.Cell.Status.Containers = []v1.ContainerStatus{{
		Name: "work", State: v1.ContainerStateReady,
		Supervisor: &v1.SupervisorStatus{
			Phase: v1.SupervisorPhaseRunning, PhaseSince: time.Now().Add(time.Hour),
			Terminals: []v1.SupervisorTerminalStatus{{ID: "boot"}, {ID: "main"}},
		},
	}}
	return get, nil
}

// TestAttachRouteContinuesAfterBoot checks the web attach reattaches when
// the boot terminal closes, so the browser stays in one session.
func TestAttachRouteContinuesAfterBoot(t *testing.T) {
	client := &bootClient{attachClient{
		cell: kukeonv1.GetCellResult{
			MetadataExists: true, RootContainerTaskRunning: true,
			Cell: v1.CellDoc{Status: v1.CellStatus{State: v1.CellStateReady}},
		},
	}}
	var mu sync.Mutex
	runs := 0
	mux := http.NewServeMux()
	registerAttachRouteWith(mux, func(context.Context) (kukeonv1.Client, error) { return client, nil },
		func(ctx context.Context, opts attach.Options) error {
			mu.Lock()
			runs++
			n := runs
			mu.Unlock()
			if n == 1 {
				_, _ = opts.Stdout.Write([]byte("boot "))
				return attach.ErrPeerClosed
			}
			_, _ = opts.Stdout.Write([]byte("workload"))
			<-ctx.Done()
			return nil
		}, func(context.Context, string, int, int) error { return nil })
	server := httptest.NewServer(mux)
	defer server.Close()
	url := "ws" + strings.TrimPrefix(server.URL, "http") +
		"/api/realms/r/spaces/s/stacks/t/cells/c/containers/work/attach"
	ws, _, err := websocket.DefaultDialer.Dial(url, http.Header{"Origin": []string{server.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	var out strings.Builder
	for !strings.Contains(out.String(), "workload") {
		kind, data, rerr := ws.ReadMessage()
		if rerr != nil {
			t.Fatalf("read: %v (output %q)", rerr, out.String())
		}
		if kind == websocket.BinaryMessage {
			out.Write(data)
		} else if strings.Contains(string(data), "error") {
			t.Fatalf("attach failed: %s", data)
		}
	}
	if !strings.Contains(out.String(), "boot ") {
		t.Errorf("output = %q", out.String())
	}
}
