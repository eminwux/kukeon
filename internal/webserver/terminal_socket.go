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
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// terminalUpgrader returns the upgrader for a terminal socket (attach, exec
// or screen).
//
// A browser request gets CheckOrigin nil, so gorilla refuses (403) a
// handshake whose Origin host differs from the request Host. Without --url
// the shared access policy checks neither, so this is what keeps a page on
// another origin, including another port of the same host, from opening a
// terminal with the session cookie. With --url the policy has already pinned
// both to the configured origin.
//
// A request that arrived over the cloud link accepts any Origin: the relay
// rewrites Host and keeps the browser's Origin, and the request is authorized
// by the relay-signed identity rather than an ambient cookie, so there is no
// cross-site request to refuse.
func terminalUpgrader(r *http.Request) *websocket.Upgrader {
	if _, overLink := r.Context().Value(cloudUserKey{}).(string); overLink {
		return &websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	}
	return &websocket.Upgrader{}
}

// terminalSocket is an upgraded terminal WebSocket whose writes are
// serialized and bounded by a deadline.
type terminalSocket struct {
	ws           *websocket.Conn
	writeTimeout time.Duration
	mu           sync.Mutex
}

// upgradeTerminal upgrades a terminal request. On error the upgrader has
// already answered the request, so the caller only returns.
func upgradeTerminal(
	w http.ResponseWriter, r *http.Request, readLimit int64, writeTimeout time.Duration,
) (*terminalSocket, error) {
	ws, err := terminalUpgrader(r).Upgrade(w, r, nil)
	if err != nil {
		return nil, err
	}
	ws.SetReadLimit(readLimit)
	return &terminalSocket{ws: ws, writeTimeout: writeTimeout}, nil
}

// write sends one message under the write lock and deadline.
func (s *terminalSocket) write(kind int, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.ws.SetWriteDeadline(time.Now().Add(s.writeTimeout))
	return s.ws.WriteMessage(kind, data)
}

// status sends fields as one JSON text message, best effort.
func (s *terminalSocket) status(fields any) {
	payload, _ := json.Marshal(fields)
	_ = s.write(websocket.TextMessage, payload)
}

// fail reports err to the browser as {"type":"error","message":…}.
func (s *terminalSocket) fail(err error) {
	s.status(map[string]string{"type": "error", "message": err.Error()})
}
