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

package daemon

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

// hostCheckTTL is how long an unanswered challenge file is kept: the next
// challenge removes older ones.
const hostCheckTTL = time.Minute

// hostCheckFileMode lets a client in the kukeon group read the challenge
// file: kukeond's socket directory is world-traversable and the socket
// itself is the gate.
const hostCheckFileMode os.FileMode = 0o644

// maxHostChecks caps the challenges outstanding at once, so clients that ask
// and never answer cannot fill the socket directory within hostCheckTTL.
const maxHostChecks = 64

// HostCheck is the net/rpc method for KukeonV1.HostCheck (issue #1877): the
// daemon side of the same-host check. A request without a token creates a
// challenge in the socket directory; a request with one compares it and
// removes the challenge. The answer never carries the token.
func (s *KukeonV1Service) HostCheck(args *kukeonv1.HostCheckArgs, reply *kukeonv1.HostCheckReply) error {
	if s.hostCheckDir == "" {
		reply.Err = kukeonv1.ToAPIError(fmt.Errorf("%w on this daemon", errdefs.ErrHostCheckUnavailable))
		return nil
	}
	if args.Token == "" {
		id, err := newHostCheck(s.hostCheckDir, time.Now())
		reply.ID = id
		reply.Err = kukeonv1.ToAPIError(err)
		return nil
	}
	verified, err := verifyHostCheck(s.hostCheckDir, args.ID, args.Token)
	reply.Verified = verified
	reply.Err = kukeonv1.ToAPIError(err)
	return nil
}

// newHostCheck writes a fresh challenge into dir and returns its ID. Stale
// challenges left by clients that never answered are removed first.
func newHostCheck(dir string, now time.Time) (string, error) {
	if outstanding := pruneHostChecks(dir, now); outstanding >= maxHostChecks {
		return "", fmt.Errorf("%w: %d challenges are outstanding", errdefs.ErrHostCheckUnavailable, outstanding)
	}
	idBytes := make([]byte, 16)    //nolint:mnd // 128-bit challenge ID
	tokenBytes := make([]byte, 32) //nolint:mnd // 256-bit token
	if _, err := rand.Read(idBytes); err != nil {
		return "", fmt.Errorf("host check: %w", err)
	}
	if _, err := rand.Read(tokenBytes); err != nil {
		return "", fmt.Errorf("host check: %w", err)
	}
	id := hex.EncodeToString(idBytes)
	path := filepath.Join(dir, kukeonv1.HostCheckFile(id))
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, hostCheckFileMode)
	if err != nil {
		return "", fmt.Errorf("host check: %w", err)
	}
	_, writeErr := f.WriteString(hex.EncodeToString(tokenBytes))
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("host check: %w", errors.Join(writeErr, closeErr))
	}
	// The umask may have narrowed the mode.
	if err = os.Chmod(path, hostCheckFileMode); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("host check: %w", err)
	}
	return id, nil
}

// verifyHostCheck compares token with the challenge id holds, and removes the
// challenge. An unknown ID is not verified.
func verifyHostCheck(dir, id, token string) (bool, error) {
	if !kukeonv1.ValidHostCheckID(id) {
		return false, errdefs.ErrHostCheckInvalid
	}
	path := filepath.Join(dir, kukeonv1.HostCheckFile(id))
	want, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("host check: %w", err)
	}
	_ = os.Remove(path)
	got := strings.TrimSpace(token)
	return subtle.ConstantTimeCompare([]byte(strings.TrimSpace(string(want))), []byte(got)) == 1, nil
}

// pruneHostChecks removes challenge files older than hostCheckTTL and returns
// how many remain.
func pruneHostChecks(dir string, now time.Time) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	outstanding := 0
	prefix := kukeonv1.HostCheckFile("")
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		info, infoErr := entry.Info()
		if infoErr == nil && now.Sub(info.ModTime()) > hostCheckTTL &&
			os.Remove(filepath.Join(dir, entry.Name())) == nil {
			continue
		}
		outstanding++
	}
	return outstanding
}
