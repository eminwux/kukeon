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

import "context"

// StopNotice is the system notice kukeond shows the clients attached to a
// cell's terminals before StopCell signals its tasks (issue #1787). The
// zero value shows the plain "stopping" notice.
type StopNotice string

// StopNotice values.
const (
	// StopNoticeStopping is the default: "stopping <cell>…".
	StopNoticeStopping StopNotice = "stopping"
	// StopNoticeRestarting is sent by restart's stop: "restarting <cell>…".
	StopNoticeRestarting StopNotice = "restarting"
)

type stopNoticeKey struct{}

// WithStopNotice returns a context whose StopCell calls carry notice. The
// RPC client sends it as StopCellArgs.Notice; a daemon that predates it
// ignores the field and shows the default.
func WithStopNotice(ctx context.Context, notice StopNotice) context.Context {
	return context.WithValue(ctx, stopNoticeKey{}, notice)
}

// StopNoticeFrom returns the notice WithStopNotice put on ctx, or the zero
// value.
func StopNoticeFrom(ctx context.Context) StopNotice {
	n, _ := ctx.Value(stopNoticeKey{}).(StopNotice)
	return n
}
