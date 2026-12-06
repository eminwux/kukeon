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
	"errors"
	"fmt"
	"io"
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
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := kukeonv1.DaemonUnreachable(tc.err); got != tc.want {
				t.Fatalf("DaemonUnreachable(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}
