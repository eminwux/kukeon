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

package daemon

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

const connTestTimeout = 5 * time.Second

// blockingCore is a kukeonv1.Client whose GetCell reports its context on
// entered and blocks until that context is done or release is closed.
type blockingCore struct {
	kukeonv1.FakeClient

	entered chan context.Context
	release chan struct{}
}

func newBlockingCore() *blockingCore {
	return &blockingCore{entered: make(chan context.Context, 1), release: make(chan struct{})}
}

func (b *blockingCore) GetCell(ctx context.Context, _ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
	b.entered <- ctx
	select {
	case <-ctx.Done():
		return kukeonv1.GetCellResult{}, ctx.Err()
	case <-b.release:
		return kukeonv1.GetCellResult{}, nil
	}
}

// serveTestConns starts a Server around core on a fresh unix socket, serving
// each connection through serveConn, and returns the server and the socket.
func serveTestConns(t *testing.T, core kukeonv1.Client) (*Server, string) {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "kukeond.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	s := &Server{
		ctx:    context.Background(),
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		api:    core,
		stopCh: make(chan struct{}),
	}
	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go s.serveConn(conn)
		}
	}()
	return s, sock
}

// startGetCell calls GetCell over client in the background and waits until
// the handler is running, returning the handler's context and the call's
// result channel.
func startGetCell(t *testing.T, client *kukeonv1.UnixClient, core *blockingCore) (context.Context, chan error) {
	t.Helper()
	result := make(chan error, 1)
	go func() {
		_, err := client.GetCell(context.Background(), v1beta1.CellDoc{})
		result <- err
	}()
	select {
	case ctx := <-core.entered:
		return ctx, result
	case <-time.After(connTestTimeout):
		t.Fatal("handler never ran")
		return nil, nil
	}
}

// TestServeConn_CloseCancelsInflightHandler checks that closing the client's
// connection cancels the context of a handler still running for it.
func TestServeConn_CloseCancelsInflightHandler(t *testing.T) {
	core := newBlockingCore()
	_, sock := serveTestConns(t, core)
	client := kukeonv1.NewUnixClient(sock)

	handlerCtx, result := startGetCell(t, client, core)
	if err := handlerCtx.Err(); err != nil {
		t.Fatalf("handler context done before the connection closed: %v", err)
	}

	_ = client.Close()

	select {
	case <-handlerCtx.Done():
	case <-time.After(connTestTimeout):
		t.Fatal("closing the connection did not cancel the handler's context")
	}
	if !errors.Is(handlerCtx.Err(), context.Canceled) {
		t.Fatalf("handler context err = %v, want context.Canceled", handlerCtx.Err())
	}
	<-result
}

// TestServeConn_CallerCancelCancelsInflightHandler checks the same through
// the caller's context: UnixClient drops the connection when a call's
// context is done, and the handler sees its own context end.
func TestServeConn_CallerCancelCancelsInflightHandler(t *testing.T) {
	core := newBlockingCore()
	_, sock := serveTestConns(t, core)
	client := kukeonv1.NewUnixClient(sock)
	defer client.Close()

	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, err := client.GetCell(ctx, v1beta1.CellDoc{})
		result <- err
	}()
	var handlerCtx context.Context
	select {
	case handlerCtx = <-core.entered:
	case <-time.After(connTestTimeout):
		t.Fatal("handler never ran")
	}
	cancel()

	select {
	case <-handlerCtx.Done():
	case <-time.After(connTestTimeout):
		t.Fatal("cancelling the call did not cancel the handler's context")
	}
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("GetCell err = %v, want context.Canceled", err)
	}
}

// TestServeConn_ConnectionsHaveSeparateContexts checks that closing one
// client's connection leaves another client's handler running.
func TestServeConn_ConnectionsHaveSeparateContexts(t *testing.T) {
	core := newBlockingCore()
	_, sock := serveTestConns(t, core)
	first := kukeonv1.NewUnixClient(sock)
	second := kukeonv1.NewUnixClient(sock)
	defer second.Close()

	firstCtx, firstResult := startGetCell(t, first, core)
	secondCtx, secondResult := startGetCell(t, second, core)

	_ = first.Close()
	select {
	case <-firstCtx.Done():
	case <-time.After(connTestTimeout):
		t.Fatal("closing the first connection did not cancel its handler")
	}
	<-firstResult
	if err := secondCtx.Err(); err != nil {
		t.Fatalf("the second connection's handler was cancelled too: %v", err)
	}
	close(core.release)
	if err := <-secondResult; err != nil {
		t.Fatalf("second GetCell: %v", err)
	}
}

// TestStop_WaitsForInflightHandlers checks that Stop lets a request in
// flight answer before it returns.
func TestStop_WaitsForInflightHandlers(t *testing.T) {
	core := newBlockingCore()
	s, sock := serveTestConns(t, core)
	client := kukeonv1.NewUnixClient(sock)
	defer client.Close()

	_, result := startGetCell(t, client, core)

	stopped := make(chan error, 1)
	go func() { stopped <- s.Stop() }()
	select {
	case <-stopped:
		t.Fatal("Stop returned with a request in flight")
	case <-time.After(100 * time.Millisecond):
	}

	close(core.release)
	if err := <-result; err != nil {
		t.Fatalf("GetCell: %v", err)
	}
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatalf("Stop: %v", err)
		}
	case <-time.After(connTestTimeout):
		t.Fatal("Stop did not return after the request answered")
	}
}
