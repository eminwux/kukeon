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

package daemon_test

import (
	"context"
	"net"
	"net/rpc"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/daemon"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

// hostChecks lists the challenge files left in dir.
func hostChecks(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), kukeonv1.HostCheckFile("")) {
			out = append(out, e.Name())
		}
	}
	return out
}

// TestHostCheck_SameHost pins the same-host check of issue #1877: a client
// dialing kukeond's own socket reads the challenge beside it and is on the
// same host; a client reaching the same daemon through a socket in another
// directory — a forwarded socket — finds no challenge and is not. Either
// way the challenge is removed.
func TestHostCheck_SameHost(t *testing.T) {
	dir := shortTempDir(t)
	sock := filepath.Join(dir, "kukeond.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen kukeond: %v", err)
	}
	srv := rpc.NewServer()
	svc := daemon.NewKukeonV1Service(context.Background(), discardLogger(), &kukeonv1.FakeClient{})
	daemon.SetHostCheckDir(svc, dir)
	if err = srv.RegisterName(kukeonv1.ServiceName, svc); err != nil {
		t.Fatalf("register kukeond: %v", err)
	}
	serveUnix(t, ln, func(c net.Conn) { srv.ServeCodec(kukeonv1.NewServerCodec(c)) })
	ctx := testCtx(t)

	local := kukeonv1.NewUnixClient(sock)
	t.Cleanup(func() { _ = local.Close() })
	same, err := local.SameHost(ctx)
	if err != nil || !same {
		t.Fatalf("SameHost over the daemon's socket = %v, %v; want true", same, err)
	}
	if left := hostChecks(t, filepath.Dir(sock)); len(left) != 0 {
		t.Errorf("challenge files left behind: %v", left)
	}

	forwarded := filepath.Join(shortTempDir(t), "fwd.sock")
	if err = os.Symlink(sock, forwarded); err != nil {
		t.Fatal(err)
	}
	remote := kukeonv1.NewUnixClient(forwarded)
	t.Cleanup(func() { _ = remote.Close() })
	same, err = remote.SameHost(ctx)
	if err != nil || same {
		t.Fatalf("SameHost over another socket path = %v, %v; want false", same, err)
	}
	if left := hostChecks(t, filepath.Dir(sock)); len(left) != 0 {
		t.Errorf("an unanswered challenge was kept: %v", left)
	}
}
