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

package ctr_test

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"path/filepath"
	"testing"
	"time"

	ctr "github.com/eminwux/kukeon/internal/ctr"
)

func TestNewClient(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	socket := "/test/socket"

	client := ctr.NewClient(ctx, logger, socket)
	if client == nil {
		t.Fatal("NewClient() should not return nil")
	}

	// Test that client implements Client interface
	if _, ok := client.(ctr.Client); !ok {
		t.Error("NewClient() should return a Client interface")
	}
}

// TestClientConnectMissingSocket pins that a missing containerd socket fails
// Connect at once, instead of after a dial deadline every caller pays in turn.
func TestClientConnectMissingSocket(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	client := ctr.NewClient(context.Background(), logger, filepath.Join(t.TempDir(), "containerd.sock"))

	start := time.Now()
	err := client.Connect()
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Connect() = %v, want a not-exist error", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Connect() took %v on a missing socket", elapsed)
	}
	if err = client.Close(); err != nil {
		t.Fatalf("Close() after a failed Connect() = %v", err)
	}
}

// TestClientConnectFrozenContainerd pins that a containerd that accepts the
// connection and never answers fails Connect within its deadlines, for a
// caller queued behind another Connect too.
func TestClientConnectFrozenContainerd(t *testing.T) {
	t.Parallel()
	socket := filepath.Join(t.TempDir(), "c.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			// Hold the connection open and never answer.
			t.Cleanup(func() { _ = conn.Close() })
		}
	}()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	client := ctr.NewClient(context.Background(), logger, socket)
	start := time.Now()
	errs := make(chan error, 2)
	for range 2 {
		go func() { errs <- client.Connect() }()
	}
	for range 2 {
		select {
		case err = <-errs:
			if err == nil {
				t.Fatal("Connect() to a containerd that never answers succeeded")
			}
		case <-time.After(15 * time.Second):
			t.Fatalf("Connect() still blocked after %v", time.Since(start))
		}
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("two queued Connect() calls took %v", elapsed)
	}
}
