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

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/util/fs"
)

// teamsLockKey is the in-process key of the teams lock. Cell and space keys
// always contain a NUL, so it equals none of them.
const teamsLockKey = "teams"

// LockTeams takes the lock every team apply and team delete holds from its
// first check to its last write (issue #1849), and returns its release. Like
// the space lock it pairs an in-process mutex with a flock, because a
// `--no-daemon` command writes the same RunPath as kukeond. A precondition is
// only worth something while no one else can write, so a flock that cannot
// be taken is an error here, not a warning.
func (r *Exec) LockTeams() (func(), error) {
	unlock := r.lockManager().lock(teamsLockKey)
	if r.opts.RunPath == "" {
		return unlock, nil
	}
	file, err := lockFileExclusive(fs.TeamsLockPath(r.opts.RunPath))
	if err != nil {
		unlock()
		return nil, fmt.Errorf("%w: %w", errdefs.ErrLockTeams, err)
	}
	return func() {
		_ = file.Close()
		unlock()
	}, nil
}
