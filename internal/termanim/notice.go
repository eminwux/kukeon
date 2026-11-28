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

package termanim

import (
	"strconv"
	"time"
)

// The system pack's toast notices (issue #1787): kuketty draws them over a
// running workload for every attached client, and the web UI shows the same
// wording as HTML toasts (web/packages/console/src/system-notices.mjs keeps
// a copy; change both together).

// How long each toast stays up.
const (
	AttachNoticeTTL    = 4 * time.Second
	OutOfSyncNoticeTTL = 6 * time.Second
)

// AttachedNotice is the toast the other clients see when one attaches;
// attached counts every client now attached.
func AttachedNotice(attached int) string {
	return "another client attached · " + strconv.Itoa(attached) + " attached"
}

// DetachedNotice is the toast the remaining clients see when one detaches.
func DetachedNotice(attached int) string {
	return "a client detached · " + strconv.Itoa(attached) + " attached"
}

// OutOfSyncNotice is the toast every client sees when the cell's spec
// drifted from its running state.
func OutOfSyncNotice(reason string) string {
	if reason == "" {
		return "config changed · OutOfSync"
	}
	return "config changed · OutOfSync: " + reason
}
