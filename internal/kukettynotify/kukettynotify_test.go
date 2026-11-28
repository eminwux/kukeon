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

package kukettynotify_test

import (
	"context"
	"errors"
	"net"
	"net/rpc"
	"net/rpc/jsonrpc"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eminwux/kukeon/internal/kukettynotify"
)

func TestSanitizeReason(t *testing.T) {
	cases := map[string]string{
		"image changed":              "image changed",
		"a\x1b[2Jb\x07c\x7fd\u009be": "a[2Jbcde",
		"tab\tnew\nline\r":           "tabnewline",
		"bad\xffutf8":                "badutf8",
	}
	for in, want := range cases {
		if got := kukettynotify.SanitizeReason(in); got != want {
			t.Errorf("SanitizeReason(%q) = %q, want %q", in, got, want)
		}
	}
	long := kukettynotify.SanitizeReason(strings.Repeat("é", 300))
	if len(long) > kukettynotify.MaxReasonBytes || !strings.HasPrefix(long, "éé") {
		t.Errorf("long reason is %d bytes", len(long))
	}
}

func TestEventKinds(t *testing.T) {
	for _, e := range []kukettynotify.Event{
		kukettynotify.EventStopping, kukettynotify.EventKilling, kukettynotify.EventRestarting,
	} {
		if !e.Valid() || !e.Takeover() {
			t.Errorf("%s: valid %v takeover %v", e, e.Valid(), e.Takeover())
		}
	}
	if e := kukettynotify.EventOutOfSync; !e.Valid() || e.Takeover() {
		t.Errorf("outOfSync: valid %v takeover %v", e.Valid(), e.Takeover())
	}
	if kukettynotify.Event("reboot").Valid() || kukettynotify.Event("").Valid() {
		t.Error("unknown events are valid")
	}
}

// listen serves each connection on a fresh unix socket with serve.
func listen(t *testing.T, serve func(net.Conn)) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "control.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, aerr := ln.Accept()
			if aerr != nil {
				return
			}
			go serve(conn)
		}
	}()
	return path
}

type kukeon struct{ got chan kukettynotify.NotifyArgs }

func (k *kukeon) Notify(args kukettynotify.NotifyArgs, _ *kukettynotify.NotifyReply) error {
	k.got <- args
	if !args.Event.Valid() {
		return kukettynotify.ErrUnknownEvent
	}
	return nil
}

func serveRPC(t *testing.T, register func(*rpc.Server)) string {
	t.Helper()
	srv := rpc.NewServer()
	register(srv)
	return listen(t, func(c net.Conn) { srv.ServeCodec(jsonrpc.NewServerCodec(c)) })
}

func TestNotifyCallsKukeon(t *testing.T) {
	k := &kukeon{got: make(chan kukettynotify.NotifyArgs, 2)}
	path := serveRPC(t, func(s *rpc.Server) {
		if err := s.RegisterName(kukettynotify.ServiceName, k); err != nil {
			t.Fatal(err)
		}
	})
	args := kukettynotify.NotifyArgs{Event: kukettynotify.EventOutOfSync, Reason: "image"}
	if err := kukettynotify.Notify(context.Background(), path, args); err != nil {
		t.Fatal(err)
	}
	if got := <-k.got; got != args {
		t.Errorf("served %+v, want %+v", got, args)
	}
	err := kukettynotify.Notify(context.Background(), path, kukettynotify.NotifyArgs{Event: "reboot"})
	if err == nil || errors.Is(err, kukettynotify.ErrUnsupported) {
		t.Errorf("unknown event: got %v", err)
	}
}

type other struct{}

func (other) Ping(_ int, _ *int) error { return nil }

// A kuketty that predates the Kukeon service, or the boot terminal, answers
// with net/rpc's unknown-service error.
func TestNotifyUnsupported(t *testing.T) {
	path := serveRPC(t, func(s *rpc.Server) {
		if err := s.RegisterName("TerminalController", other{}); err != nil {
			t.Fatal(err)
		}
	})
	err := kukettynotify.Notify(
		context.Background(),
		path,
		kukettynotify.NotifyArgs{Event: kukettynotify.EventStopping},
	)
	if !errors.Is(err, kukettynotify.ErrUnsupported) {
		t.Fatalf("got %v, want ErrUnsupported", err)
	}
}

// A peer that accepts and never answers costs at most Timeout.
func TestNotifyBoundedAgainstSilentPeer(t *testing.T) {
	path := listen(t, func(c net.Conn) {
		defer c.Close()
		buf := make([]byte, 4096)
		for {
			if _, err := c.Read(buf); err != nil {
				return
			}
		}
	})
	start := time.Now()
	err := kukettynotify.Notify(context.Background(), path, kukettynotify.NotifyArgs{Event: kukettynotify.EventKilling})
	d := time.Since(start)
	if err == nil {
		t.Fatal("silent peer: got nil error")
	}
	if d < kukettynotify.Timeout-100*time.Millisecond || d > kukettynotify.Timeout+500*time.Millisecond {
		t.Errorf("silent peer: returned after %v, want about %v", d, kukettynotify.Timeout)
	}
}

func TestNotifyMissingSocket(t *testing.T) {
	path := filepath.Join(t.TempDir(), "absent.sock")
	if err := kukettynotify.Notify(context.Background(), path, kukettynotify.NotifyArgs{
		Event: kukettynotify.EventStopping,
	}); err == nil {
		t.Fatal("missing socket: got nil error")
	}
}
