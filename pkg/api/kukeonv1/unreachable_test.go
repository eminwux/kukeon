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

package kukeonv1_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/rpc"
	"os"
	"syscall"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

// TestDaemonUnreachable pins the one classification every caller shares
// (issue #1979): transport failures are unreachable, answers are not.
func TestDaemonUnreachable(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"eof", io.EOF, true},
		{"unexpected eof wrapped", fmt.Errorf("call: %w", io.ErrUnexpectedEOF), true},
		{"rpc shutdown", rpc.ErrShutdown, true},
		{"net op error", &net.OpError{Op: "dial", Net: "unix", Err: errors.New("x")}, true},
		{"enoent", fmt.Errorf("dial: %w", syscall.ENOENT), true},
		{"econnrefused", fmt.Errorf("dial: %w", syscall.ECONNREFUSED), true},
		{"daemon answer", fmt.Errorf("get cell: %w", errdefs.ErrCellNotFound), false},
		{"plain error", errors.New("compose: no pair"), false},
		{"permission", os.ErrPermission, false},
		// A syscall.Errno and context.DeadlineExceeded satisfy net.Error
		// without being network errors.
		{"file errno", &fs.PathError{Op: "open", Path: "/x", Err: syscall.EACCES}, false},
		{"bare errno", syscall.ENOSPC, false},
		{"deadline", context.DeadlineExceeded, false},
		{"dns error", &net.DNSError{Err: "no such host", Name: "kukeond"}, true},
		{"net op error over errno", &net.OpError{Op: "read", Net: "unix", Err: syscall.ECONNRESET}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := kukeonv1.DaemonUnreachable(tc.err); got != tc.want {
				t.Fatalf("DaemonUnreachable(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

// TestRPCTransportFailed pins the narrower check the team routes use: only
// the errors the RPC client itself returns, not an EOF or errno that an
// in-process step can also produce.
func TestRPCTransportFailed(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"net op error", &net.OpError{Op: "dial", Net: "unix", Err: syscall.ENOENT}, true},
		{"unexpected eof wrapped", fmt.Errorf("call: %w", io.ErrUnexpectedEOF), true},
		{"rpc shutdown", rpc.ErrShutdown, true},
		{"decoder eof", fmt.Errorf("role.yaml: invalid document: %w", io.EOF), false},
		{"missing file", &fs.PathError{Op: "open", Path: "role.yaml", Err: syscall.ENOENT}, false},
		{"deadline", context.DeadlineExceeded, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := kukeonv1.RPCTransportFailed(tc.err); got != tc.want {
				t.Fatalf("RPCTransportFailed(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}
