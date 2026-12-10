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

package kukeonv1

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"net/rpc"
	"net/rpc/jsonrpc"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

const testSockPath = "/run/kukeon/kukeond.sock"

// TestWrapDialErrorBareEACCES verifies the EACCES branch adds the usermod
// remediation hint and preserves the underlying error for errors.Is.
func TestWrapDialErrorBareEACCES(t *testing.T) {
	got := wrapDialError(testSockPath, syscall.EACCES)
	if got == nil {
		t.Fatal("wrapDialError returned nil for non-nil input")
	}
	msg := got.Error()
	if !strings.Contains(msg, "usermod -aG kukeon $USER") {
		t.Errorf("missing usermod hint in error: %q", msg)
	}
	if !strings.Contains(msg, testSockPath) {
		t.Errorf("socket path not in error: %q", msg)
	}
	if !errors.Is(got, syscall.EACCES) {
		t.Error("errors.Is(got, syscall.EACCES) = false, want true")
	}
}

// TestWrapDialErrorEACCESBuriedInOpError verifies the hint still fires when
// EACCES is wrapped in the *net.OpError + *os.SyscallError shape that
// net.Dialer.DialContext actually returns.
func TestWrapDialErrorEACCESBuriedInOpError(t *testing.T) {
	dialErr := &net.OpError{
		Op:  "dial",
		Net: "unix",
		Err: &os.SyscallError{Syscall: "connect", Err: syscall.EACCES},
	}
	got := wrapDialError(testSockPath, dialErr)
	if !strings.Contains(got.Error(), "usermod -aG kukeon $USER") {
		t.Errorf("missing usermod hint when EACCES is wrapped: %q", got.Error())
	}
	if !errors.Is(got, syscall.EACCES) {
		t.Error("errors.Is(got, syscall.EACCES) = false through OpError, want true")
	}
}

// TestWrapDialErrorFsPermission verifies the hint also fires for the
// portable fs.ErrPermission sentinel.
func TestWrapDialErrorFsPermission(t *testing.T) {
	got := wrapDialError(testSockPath, fs.ErrPermission)
	if !strings.Contains(got.Error(), "usermod -aG kukeon $USER") {
		t.Errorf("missing usermod hint for fs.ErrPermission: %q", got.Error())
	}
}

// TestWrapDialErrorOtherErrorUnchanged verifies non-permission errors keep
// their existing wrap and do not receive the usermod hint.
func TestWrapDialErrorOtherErrorUnchanged(t *testing.T) {
	cases := []error{
		syscall.ECONNREFUSED, // daemon not running
		syscall.ENOENT,       // socket missing
		errors.New("i/o timeout"),
	}
	for _, c := range cases {
		got := wrapDialError(testSockPath, c)
		msg := got.Error()
		if strings.Contains(msg, "usermod") {
			t.Errorf("non-permission error gained usermod hint: input=%v, got=%q", c, msg)
		}
		if !strings.Contains(msg, "dial kukeond at "+testSockPath) {
			t.Errorf("standard wrap prefix missing: %q", msg)
		}
		if !errors.Is(got, c) {
			t.Errorf("underlying error not preserved for %v", c)
		}
	}
}

// TestTranslateCallErrorMethodNotFound verifies net/rpc's "can't find method"
// reply from an older daemon maps to ErrDaemonMethodUnsupported, while other
// errors pass through unchanged.
func TestTranslateCallErrorMethodNotFound(t *testing.T) {
	got := translateCallError(MethodGetCgroupDetail,
		rpc.ServerError("rpc: can't find method KukeonV1.GetCgroupDetail"))
	if !errors.Is(got, errdefs.ErrDaemonMethodUnsupported) {
		t.Fatalf("errors.Is(%v, ErrDaemonMethodUnsupported) = false", got)
	}
	if !strings.Contains(got.Error(), MethodGetCgroupDetail) {
		t.Errorf("method name missing from error: %q", got)
	}
	for _, err := range []error{nil, rpc.ErrShutdown, rpc.ServerError("boom")} {
		if out := translateCallError(MethodGetCgroupDetail, err); !errors.Is(out, err) ||
			errors.Is(out, errdefs.ErrDaemonMethodUnsupported) {
			t.Errorf("translateCallError(%v) = %v, want passthrough", err, out)
		}
	}
}

// TestUnixClientOutdatedDaemon drives a real net/rpc JSON server that lacks
// GetCgroupDetail, reproducing the client-newer-than-daemon skew.
func TestUnixClientOutdatedDaemon(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	srv := rpc.NewServer()
	if regErr := srv.RegisterName(ServiceName, &oldDaemon{}); regErr != nil {
		t.Fatal(regErr)
	}
	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr == nil {
			srv.ServeCodec(jsonrpc.NewServerCodec(conn))
		}
	}()
	c := NewUnixClient(sock)
	defer c.Close()
	_, err = c.GetCgroupDetail(context.Background(), CgroupScope{Kind: CgroupKindRealm, Realm: "default"})
	if !errors.Is(err, errdefs.ErrDaemonMethodUnsupported) {
		t.Fatalf("GetCgroupDetail err = %v, want ErrDaemonMethodUnsupported", err)
	}
	// GetUsageSummary (#2022) against the same daemon: kuke serve answers
	// daemon_outdated from this sentinel.
	if _, err = c.GetUsageSummary(context.Background()); !errors.Is(err, errdefs.ErrDaemonMethodUnsupported) ||
		!strings.Contains(err.Error(), MethodGetUsageSummary) {
		t.Fatalf("GetUsageSummary err = %v, want ErrDaemonMethodUnsupported naming the method", err)
	}
}

type oldDaemon struct{}

func (*oldDaemon) Ping(_ *struct{}, reply *bool) error { *reply = true; return nil }

// TestUnixClientCancelDuringCallIsRaceFree cancels the ctx while the call is
// in flight, as Ctrl+C does during `kuke daemon logs -f`. call's ctx branch
// closes the client (niling c.rpcc) while the call goroutine is still
// starting; the goroutine must use the client it was handed, not re-read the
// field, or it races Close and can panic on a nil *rpc.Client. Run with
// -race.
func TestUnixClientCancelDuringCallIsRaceFree(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	srv := rpc.NewServer()
	if regErr := srv.RegisterName(ServiceName, &pingDaemon{}); regErr != nil {
		t.Fatal(regErr)
	}
	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go srv.ServeCodec(jsonrpc.NewServerCodec(conn))
		}
	}()

	c := NewUnixClient(sock)
	defer c.Close()
	for range 200 {
		// Dial first so call reaches the goroutine with a live client, then
		// hand it an already-cancelled ctx: the select's ctx branch wins and
		// closes the client while the goroutine is starting.
		if pingErr := c.Ping(context.Background()); pingErr != nil {
			t.Fatal(pingErr)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if callErr := c.Ping(ctx); !errors.Is(callErr, context.Canceled) && callErr != nil {
			t.Fatalf("Ping on cancelled ctx = %v, want context.Canceled or nil", callErr)
		}
	}
}

type pingDaemon struct{}

func (*pingDaemon) Ping(_ *PingArgs, reply *PingReply) error { reply.Version = "test"; return nil }

type stopNoticeDaemon struct{ got chan StopNotice }

func (d *stopNoticeDaemon) StopCell(args *StopCellArgs, reply *StopCellReply) error {
	d.got <- args.Notice
	reply.Result.Stopped = true
	return nil
}

// TestUnixClientStopCellSendsNotice pins issue #1787's restart notice: a
// StopCell made under WithStopNotice sends it as StopCellArgs.Notice, and a
// plain one sends none.
func TestUnixClientStopCellSendsNotice(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	d := &stopNoticeDaemon{got: make(chan StopNotice, 2)}
	srv := rpc.NewServer()
	if regErr := srv.RegisterName(ServiceName, d); regErr != nil {
		t.Fatal(regErr)
	}
	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go srv.ServeCodec(jsonrpc.NewServerCodec(conn))
		}
	}()
	for _, want := range []StopNotice{StopNoticeRestarting, ""} {
		c := NewUnixClient(sock)
		ctx := context.Background()
		if want != "" {
			ctx = WithStopNotice(ctx, want)
		}
		if _, err = c.StopCell(ctx, v1beta1.CellDoc{}); err != nil {
			t.Fatal(err)
		}
		_ = c.Close()
		if got := <-d.got; got != want {
			t.Errorf("notice sent = %q, want %q", got, want)
		}
	}
}
