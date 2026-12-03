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

//nolint:testpackage // tests the unexported challenge helpers
package daemon

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

func TestHostCheckChallenge(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	id, err := newHostCheck(dir, now)
	if err != nil || !kukeonv1.ValidHostCheckID(id) {
		t.Fatalf("newHostCheck = %q, %v", id, err)
	}
	path := filepath.Join(dir, kukeonv1.HostCheckFile(id))
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != hostCheckFileMode {
		t.Fatalf("challenge file = %v, %v; want mode %o", info, err, hostCheckFileMode)
	}

	if ok, verr := verifyHostCheck(dir, id, "wrong"); ok || verr != nil {
		t.Errorf("wrong token verified: %v, %v", ok, verr)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Errorf("a failed answer kept the challenge: %v", statErr)
	}

	id, _ = newHostCheck(dir, now)
	token, err := os.ReadFile(filepath.Join(dir, kukeonv1.HostCheckFile(id)))
	if err != nil {
		t.Fatal(err)
	}
	if ok, verr := verifyHostCheck(dir, id, string(token)); !ok || verr != nil {
		t.Errorf("right token = %v, %v; want verified", ok, verr)
	}
	if ok, _ := verifyHostCheck(dir, id, string(token)); ok {
		t.Error("a challenge verified twice")
	}

	for _, bad := range []string{"", "../etc/passwd", "ABCDEF", "0123456789abcdef0123456789abcdeg"} {
		if ok, verr := verifyHostCheck(dir, bad, "x"); ok || !errors.Is(verr, errdefs.ErrHostCheckInvalid) {
			t.Errorf("id %q: %v, %v; want ErrHostCheckInvalid", bad, ok, verr)
		}
	}
}

func TestPruneHostChecks(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	stale, _ := newHostCheck(dir, now)
	stalePath := filepath.Join(dir, kukeonv1.HostCheckFile(stale))
	old := now.Add(-2 * hostCheckTTL)
	if err := os.Chtimes(stalePath, old, old); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "kukeond.sock")
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(other, old, old); err != nil {
		t.Fatal(err)
	}
	fresh, _ := newHostCheck(dir, now)
	if _, err := os.Stat(stalePath); !os.IsNotExist(err) {
		t.Errorf("stale challenge kept: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, kukeonv1.HostCheckFile(fresh))); err != nil {
		t.Errorf("fresh challenge removed: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("an unrelated file was removed: %v", err)
	}
}

// TestHostCheckCap: at most maxHostChecks challenges are outstanding at once,
// so clients that never answer cannot fill the socket directory; once they
// go stale the next challenge prunes them and succeeds.
func TestHostCheckCap(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	for i := range maxHostChecks {
		if _, err := newHostCheck(dir, now); err != nil {
			t.Fatalf("challenge %d: %v", i, err)
		}
	}
	if _, err := newHostCheck(dir, now); !errors.Is(err, errdefs.ErrHostCheckUnavailable) {
		t.Fatalf("challenge over the cap: err = %v, want ErrHostCheckUnavailable", err)
	}
	if _, err := newHostCheck(dir, now.Add(2*hostCheckTTL)); err != nil {
		t.Errorf("challenge after the others went stale: %v", err)
	}
}
