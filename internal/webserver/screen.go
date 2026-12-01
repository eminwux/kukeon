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
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/eminwux/kukeon/internal/attachscreen"
	"github.com/eminwux/kukeon/internal/termanim"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/gorilla/websocket"
)

// The screen route (issue #1786) streams the UI layer's starting screen to
// the web UI while a cell or its container is still starting, so the
// terminal area shows what the cell is waiting for. Like the attach route it
// takes resize messages ({"type":"resize","cols":…,"rows":…}) and sends
// binary terminal output. When the container stops waiting it sends one
// text message, {"type":"done","readiness":"Attachable"|"Refused","cell":…}
// with the cell document it read, and closes; the UI then attaches as usual.
//
// Query parameters:
//
//	scene     the scene to play: starting (the only one).
//	motion    full (default) or reduced: one static frame, redrawn only when
//	          the status or the size changes.
//	skipBoot  true waits until the container's setup is done as well
//	          (the UI's skipBootScreen setting).

// screenWriter sends the player's output as binary WebSocket messages. The
// player writes one frame per call.
type screenWriter struct {
	write func(int, []byte) error
}

func (w screenWriter) Write(p []byte) (int, error) {
	if err := w.write(websocket.BinaryMessage, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

// screenSize is the browser terminal's size, as its resize messages report it.
type screenSize struct {
	mu         sync.Mutex
	cols, rows int
	changed    chan struct{}
}

func (s *screenSize) get() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cols, s.rows
}

func (s *screenSize) set(cols, rows int) {
	s.mu.Lock()
	s.cols, s.rows = cols, rows
	s.mu.Unlock()
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

func registerScreenRoute(mux *http.ServeMux, dial Dial) {
	registerScreenRouteWith(mux, dial, attachscreen.PollInterval)
}

//nolint:funlen // Keep the connection lifecycle and its cleanup in one handler.
func registerScreenRouteWith(mux *http.ServeMux, dial Dial, poll time.Duration) {
	mux.HandleFunc(
		"GET /api/realms/{realm}/spaces/{space}/stacks/{stack}/cells/{cell}/containers/{name}/screen",
		func(w http.ResponseWriter, r *http.Request) {
			query := r.URL.Query()
			if scene := query.Get("scene"); scene != "" && scene != termanim.SceneStarting {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{
					"code": codeInvalidRequest, "message": "unknown screen scene " + strconv.Quote(scene),
				}})
				return
			}
			reduced := query.Get("motion") == "reduced"
			skipBoot, _ := strconv.ParseBool(query.Get("skipBoot"))
			upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
			ws, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer ws.Close()
			const maxInputBytes = 4 * 1024
			const writeTimeout = 10 * time.Second
			const initialCols, initialRows = 80, 24
			ws.SetReadLimit(maxInputBytes)
			var writeMu sync.Mutex
			write := func(kind int, data []byte) error {
				writeMu.Lock()
				defer writeMu.Unlock()
				_ = ws.SetWriteDeadline(time.Now().Add(writeTimeout))
				return ws.WriteMessage(kind, data)
			}
			fail := func(err error) {
				payload, _ := json.Marshal(map[string]string{"type": "error", "message": err.Error()})
				_ = write(websocket.TextMessage, payload)
			}

			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()
			dialCtx, dialCancel := context.WithTimeout(ctx, requestTimeout)
			client, err := dial(dialCtx)
			dialCancel()
			if err != nil {
				fail(err)
				return
			}
			defer client.Close()
			realm, space, stack := r.PathValue("realm"), r.PathValue("space"), r.PathValue("stack")
			cell, name := r.PathValue("cell"), r.PathValue("name")
			doc := v1.CellDoc{
				Metadata: v1.CellMetadata{Name: cell},
				Spec:     v1.CellSpec{RealmID: realm, SpaceID: space, StackID: stack},
			}
			readCell := func() (kukeonv1.GetCellResult, error) {
				readCtx, readCancel := context.WithTimeout(ctx, requestTimeout)
				defer readCancel()
				return client.GetCell(readCtx, doc)
			}
			get, err := readCell()
			if err != nil {
				fail(err)
				return
			}
			finish := func(get kukeonv1.GetCellResult) {
				payload, _ := json.Marshal(struct {
					Type      string     `json:"type"`
					Readiness string     `json:"readiness"`
					Cell      v1.CellDoc `json:"cell"`
				}{"done", attachscreen.Assess(get, name, skipBoot).String(), get.Cell})
				_ = write(websocket.TextMessage, payload)
			}
			if attachscreen.Assess(get, name, skipBoot) != attachscreen.Waiting {
				finish(get)
				return
			}
			scene, err := termanim.MustLoadPack(termanim.LayerUI, termanim.DefaultPack).Scene(termanim.SceneStarting)
			if err != nil {
				fail(err)
				return
			}
			if err = write(websocket.TextMessage, []byte(`{"type":"ready"}`)); err != nil {
				return
			}

			size := &screenSize{cols: initialCols, rows: initialRows, changed: make(chan struct{}, 1)}
			go func() {
				defer cancel()
				for {
					kind, data, readErr := ws.ReadMessage()
					if readErr != nil {
						return
					}
					var msg struct {
						Type string `json:"type"`
						Cols uint16 `json:"cols"`
						Rows uint16 `json:"rows"`
					}
					if kind != websocket.TextMessage || json.Unmarshal(data, &msg) != nil ||
						msg.Type != resizeMessage || msg.Cols == 0 || msg.Rows == 0 {
						continue
					}
					size.set(int(msg.Cols), int(msg.Rows))
				}
			}()

			var statusMu sync.Mutex
			status := attachscreen.Status(get.Cell, name, time.Now())
			last := get
			playCtx, stopPlay := context.WithCancel(ctx)
			defer stopPlay()
			go func() {
				defer stopPlay()
				t := time.NewTicker(poll)
				defer t.Stop()
				for {
					select {
					case <-playCtx.Done():
						return
					case <-t.C:
					}
					next, readErr := readCell()
					if readErr != nil {
						continue
					}
					statusMu.Lock()
					status, last = attachscreen.Status(next.Cell, name, time.Now()), next
					statusMu.Unlock()
					if attachscreen.Assess(next, name, skipBoot) != attachscreen.Waiting {
						return
					}
				}
			}()
			// The browser's xterm renders 24-bit color.
			player := termanim.NewPlayer(screenWriter{write: write}, termanim.DepthTrueColor)
			if err = player.Start(); err != nil {
				return
			}
			_ = player.Run(playCtx, termanim.RunOptions{
				Scene:   scene,
				Size:    size.get,
				Status:  func() termanim.Status { statusMu.Lock(); defer statusMu.Unlock(); return status },
				Resize:  size.changed,
				Reduced: reduced,
			})
			if ctx.Err() != nil {
				return
			}
			_ = player.Stop()
			statusMu.Lock()
			final := last
			statusMu.Unlock()
			finish(final)
		},
	)
}
