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

package kukeonv1

import (
	"context"
	"errors"
	"io"
	"net"
	"net/rpc"
	"syscall"
)

// RPCTransportFailed reports whether err is one the RPC client itself
// returns when it cannot reach kukeond or loses the connection: a
// *net.OpError (the dial, or a read or write on the socket),
// io.ErrUnexpectedEOF (net/rpc's answer when kukeond drops the connection
// mid-call) or rpc.ErrShutdown (a call on a connection already lost).
//
// Unlike DaemonUnreachable it does not match a bare io.EOF or errno, which
// an in-process step (a YAML decoder reading an empty file, a missing file)
// also returns. Use it where the same error can come from either.
func RPCTransportFailed(err error) bool {
	if err == nil {
		return false
	}
	var opErr *net.OpError
	return errors.As(err, &opErr) ||
		errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, rpc.ErrShutdown)
}

// DaemonUnreachable reports whether err means a call never reached kukeond
// or lost the connection before kukeond answered: everything
// RPCTransportFailed matches, any other error of the net package, a dropped
// connection reported as io.EOF, and a dial that failed with ENOENT (socket
// missing) or ECONNREFUSED. An error kukeond answered with is not in this set.
//
// A syscall.Errno and context.DeadlineExceeded also satisfy net.Error, but
// they are not network errors on their own, so only ENOENT and ECONNREFUSED
// count, and a deadline does not.
//
// Callers add their own cases on top (a deadline, an unsupported scheme, an
// outdated daemon) where those mean "unreachable" for them.
func DaemonUnreachable(err error) bool {
	if err == nil {
		return false
	}
	return RPCTransportFailed(err) ||
		netPackageError(err) ||
		errors.Is(err, io.EOF) ||
		errors.Is(err, syscall.ENOENT) ||
		errors.Is(err, syscall.ECONNREFUSED)
}

// netPackageError reports whether err wraps a net.Error other than a bare
// syscall.Errno or context.DeadlineExceeded, which satisfy the interface
// without being errors of the net package.
func netPackageError(err error) bool {
	var netErr net.Error
	if !errors.As(err, &netErr) {
		return false
	}
	if _, isErrno := netErr.(syscall.Errno); isErrno {
		return false
	}
	// The value errors.As found, not the chain: a net error that wraps a
	// deadline is still a net error.
	return netErr != context.DeadlineExceeded //nolint:errorlint // identity of the matched value
}
