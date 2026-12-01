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

package runner

import (
	"fmt"

	"github.com/eminwux/kukeon/internal/util/fs"
)

// realmCreateLockKey is the in-process key of the realm-create lock. Cell and
// space keys always contain a NUL, so it equals none of them.
const realmCreateLockKey = "realm-create"

// lockRealmCreate takes the host-wide lock a realm create holds from its
// namespace check to its first metadata write, and returns its release. One
// lock covers every realm, because the check reads all of them. Like LockTeams
// it pairs an in-process mutex with a flock, because `kuke init` creates realms
// in its own process on kukeond's RunPath, and fails when the flock cannot be
// taken.
func (r *Exec) lockRealmCreate() (func(), error) {
	unlock := r.lockManager().lock(realmCreateLockKey)
	if r.opts.RunPath == "" {
		return unlock, nil
	}
	file, err := lockFileExclusive(fs.RealmCreateLockPath(r.opts.RunPath))
	if err != nil {
		unlock()
		return nil, fmt.Errorf("lock realm creation: %w", err)
	}
	return func() {
		_ = file.Close()
		unlock()
	}, nil
}
