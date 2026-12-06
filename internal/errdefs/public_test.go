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

package errdefs_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	apierrdefs "github.com/eminwux/kukeon/pkg/api/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

// TestPublicSentinelsAreAliases checks that internal/errdefs re-exports the
// public sentinels as the same values, so an error built inside the module
// matches the public sentinel and the reverse, including after a round trip
// over the kukeond wire.
func TestPublicSentinelsAreAliases(t *testing.T) {
	pairs := []struct {
		name     string
		internal error
		public   error
		// wire marks a sentinel kukeond sends as an APIError kind; the
		// others are raised on the client side (ErrDaemonMethodUnsupported)
		// or by pkg/team/compose.
		wire bool
	}{
		{"ErrCellNotFound", errdefs.ErrCellNotFound, apierrdefs.ErrCellNotFound, true},
		{"ErrRealmNotFound", errdefs.ErrRealmNotFound, apierrdefs.ErrRealmNotFound, true},
		{
			"ErrDaemonMethodUnsupported",
			errdefs.ErrDaemonMethodUnsupported,
			apierrdefs.ErrDaemonMethodUnsupported,
			false,
		},
		{"ErrHarnessNotInstalled", errdefs.ErrHarnessNotInstalled, apierrdefs.ErrHarnessNotInstalled, false},
		{"ErrConfigTmpfs", errdefs.ErrConfigTmpfs, apierrdefs.ErrConfigTmpfs, false},
	}
	for _, p := range pairs {
		t.Run(p.name, func(t *testing.T) {
			if p.internal != p.public { //nolint:errorlint // the sentinel values themselves must be one
				t.Fatalf("internal/errdefs.%s is not pkg/api/errdefs.%s", p.name, p.name)
			}
			wrapped := fmt.Errorf("create cell: %w", p.internal)
			if !errors.Is(wrapped, p.public) {
				t.Fatalf("errors.Is(wrapped internal, public) = false")
			}
			if !p.wire {
				return
			}
			overWire := kukeonv1.FromAPIError(kukeonv1.ToAPIError(wrapped))
			if !errors.Is(overWire, p.public) {
				t.Fatalf("errors.Is(wire error, public) = false for %v", overWire)
			}
		})
	}
}
