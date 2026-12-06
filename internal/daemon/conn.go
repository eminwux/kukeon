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
	"net"
	"net/rpc"
	"sync"
	"time"

	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

// inflightDrainTimeout bounds how long Stop waits for in-flight handlers
// before it closes the controller under them.
const inflightDrainTimeout = 10 * time.Second

// serveConn serves one client connection until it closes. net/rpc carries no
// per-call context, so each connection gets its own: derived from the
// server's and cancelled as soon as the connection's read side ends — the
// client closed it, or gave up on a call (UnixClient.call drops the
// connection when its context is done). Handlers receive it through a
// service bound to this connection, so work for a caller that is gone can
// stop.
func (s *Server) serveConn(conn net.Conn) {
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()

	srv := rpc.NewServer()
	svc := NewKukeonV1Service(ctx, s.logger, s.api)
	svc.hostCheckDir = s.hostCheckDir
	if err := srv.RegisterName(kukeonv1.ServiceName, svc); err != nil {
		s.logger.ErrorContext(ctx, "register rpc service for connection", "error", err)
		_ = conn.Close()
		return
	}
	srv.ServeCodec(&connCodec{
		ServerCodec: kukeonv1.NewServerCodec(conn),
		cancel:      cancel,
		begin:       s.beginRequest,
		pending:     make(map[uint64]func()),
	})
}

// beginRequest counts one request as in flight until the returned func runs.
// Once Stop has begun, requests are no longer counted: Stop is already
// waiting, and a WaitGroup must not grow from zero during a Wait.
func (s *Server) beginRequest() func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return func() {}
	}
	s.inflight.Add(1)
	return s.inflight.Done
}

// waitInflight waits up to timeout for the in-flight requests to answer and
// reports whether they all did.
func (s *Server) waitInflight(timeout time.Duration) bool {
	done := make(chan struct{})
	go func() {
		s.inflight.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

// connCodec is a connection's server codec with two additions: it cancels
// the connection's context when reading ends, and it counts each request as
// in flight from its header to its response. net/rpc writes exactly one
// response for every header it reads, including a refusal of an unknown
// method or an undecodable body, so every begin is matched by one done.
type connCodec struct {
	rpc.ServerCodec

	cancel context.CancelFunc
	begin  func() func()

	mu      sync.Mutex
	pending map[uint64]func()
}

func (c *connCodec) ReadRequestHeader(r *rpc.Request) error {
	if err := c.ServerCodec.ReadRequestHeader(r); err != nil {
		// net/rpc stops reading this connection; it still answers the
		// requests in flight, whose handlers now see their context done.
		c.cancel()
		return err
	}
	done := c.begin()
	c.mu.Lock()
	c.pending[r.Seq] = done
	c.mu.Unlock()
	return nil
}

func (c *connCodec) WriteResponse(r *rpc.Response, body any) error {
	defer c.finish(r.Seq)
	return c.ServerCodec.WriteResponse(r, body)
}

func (c *connCodec) finish(seq uint64) {
	c.mu.Lock()
	done, ok := c.pending[seq]
	delete(c.pending, seq)
	c.mu.Unlock()
	if ok {
		done()
	}
}
