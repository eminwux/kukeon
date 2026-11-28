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

// Package kukettynotify is the RPC kukeond calls on a container's kuketty
// control socket to show a system notice to the clients attached to its
// terminal (issue #1787): the stopping takeover before a cell is stopped,
// killed or restarted, and the OutOfSync toast. kuketty serves it next to
// sbsh's own TerminalController service; kukeond dials it with Notify.
package kukettynotify

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/rpc"
	"net/rpc/jsonrpc"
	"strings"
	"time"
	"unicode/utf8"
)

// ServiceName is the JSON-RPC service kuketty registers through sbsh's
// WithHandlers.
const ServiceName = "Kukeon"

// MethodNotify is the full method name kukeond calls.
const MethodNotify = ServiceName + ".Notify"

// Timeout bounds one Notify call, connect included, and the whole fan-out
// before a teardown: a notice never delays a stop, kill or restart by more.
const Timeout = 1500 * time.Millisecond

// MaxReasonBytes is the longest Reason kuketty shows; longer ones are cut.
const MaxReasonBytes = 200

// Event is the notice kukeond asks kuketty to show.
type Event string

// Events kuketty shows.
const (
	// EventStopping, EventKilling and EventRestarting show the stopping
	// takeover before the cell's tasks are signalled.
	EventStopping   Event = "stopping"
	EventKilling    Event = "killing"
	EventRestarting Event = "restarting"
	// EventOutOfSync shows the OutOfSync toast with Reason.
	EventOutOfSync Event = "outOfSync"
)

// Valid reports whether kuketty knows e.
func (e Event) Valid() bool {
	switch e {
	case EventStopping, EventKilling, EventRestarting, EventOutOfSync:
		return true
	}
	return false
}

// Takeover reports whether e is shown as the stopping takeover.
func (e Event) Takeover() bool {
	return e == EventStopping || e == EventKilling || e == EventRestarting
}

// NotifyArgs is the Notify request.
type NotifyArgs struct {
	Event Event
	// Reason is plain text (OutOfSync's reason). kuketty strips control
	// bytes and cuts it to MaxReasonBytes.
	Reason string
}

// NotifyReply is the Notify reply. It carries nothing: an error is the
// call's error.
type NotifyReply struct{}

// ErrUnknownEvent is returned by kuketty for an event it does not know.
var ErrUnknownEvent = errors.New("kukettynotify: unknown event")

// ErrUnsupported is returned by Notify when the kuketty on the socket does
// not serve the Kukeon service: one that predates issue #1787, or the boot
// terminal serving the socket while setup runs.
var ErrUnsupported = errors.New("kukettynotify: kuketty does not serve notices")

// SanitizeReason strips control characters (C0, DEL, C1) and invalid UTF-8
// from s and cuts it to MaxReasonBytes on a rune boundary.
func SanitizeReason(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == utf8.RuneError || r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			continue
		}
		if b.Len()+utf8.RuneLen(r) > MaxReasonBytes {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Notify calls Kukeon.Notify on the kuketty control socket at socketPath,
// bounded by Timeout and ctx. A kuketty without the service returns
// ErrUnsupported.
func Notify(ctx context.Context, socketPath string, args NotifyArgs) error {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", socketPath)
	if err != nil {
		return fmt.Errorf("kukettynotify: dial %s: %w", socketPath, err)
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	client := jsonrpc.NewClient(conn)
	defer client.Close()
	call := client.Go(MethodNotify, args, &NotifyReply{}, make(chan *rpc.Call, 1))
	select {
	case <-ctx.Done():
		return fmt.Errorf("kukettynotify: %s: %w", MethodNotify, ctx.Err())
	case <-call.Done:
	}
	if call.Error == nil {
		return nil
	}
	if isUnknownService(call.Error) {
		return fmt.Errorf("%w: %v", ErrUnsupported, call.Error) //nolint:errorlint // sentinel-only chain
	}
	return fmt.Errorf("kukettynotify: %s: %w", MethodNotify, call.Error)
}

// isUnknownService matches net/rpc's "can't find service" reply.
func isUnknownService(err error) bool {
	var se rpc.ServerError
	if errors.As(err, &se) {
		return strings.Contains(string(se), "can't find service")
	}
	return false
}
