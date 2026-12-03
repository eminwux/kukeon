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

package kukeonv1_test

import (
	"errors"
	"fmt"
	"io/fs"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

// TestRoundTripPreservesSentinelAndMessage verifies that a server-side error
// wrapped with an errdefs sentinel survives a ToAPIError/FromAPIError round
// trip with (a) the sentinel preserved for errors.Is and (b) the message
// verbatim — no double prefix.
func TestRoundTripPreservesSentinelAndMessage(t *testing.T) {
	cause := errors.New("connection refused")
	serverErr := fmt.Errorf("%w: %w", errdefs.ErrCreateCell, cause)

	apiErr := kukeonv1.ToAPIError(serverErr)
	if apiErr == nil {
		t.Fatal("ToAPIError returned nil for non-nil input")
	}
	if apiErr.Kind != "CreateCell" {
		t.Errorf("Kind = %q, want %q", apiErr.Kind, "CreateCell")
	}
	if apiErr.Message != serverErr.Error() {
		t.Errorf("Message = %q, want %q", apiErr.Message, serverErr.Error())
	}

	clientErr := kukeonv1.FromAPIError(apiErr)

	if !errors.Is(clientErr, errdefs.ErrCreateCell) {
		t.Errorf("errors.Is(clientErr, ErrCreateCell) = false, want true")
	}

	// Crucial: no duplicate "failed to create cell: " prefix.
	got := clientErr.Error()
	if got != serverErr.Error() {
		t.Errorf("clientErr.Error() = %q, want verbatim %q", got, serverErr.Error())
	}
}

func TestInvalidCellStateRoundTrip(t *testing.T) {
	serverErr := fmt.Errorf("%w: cell cannot start while Ready", errdefs.ErrInvalidCellState)
	apiErr := kukeonv1.ToAPIError(serverErr)
	if apiErr.Kind != "InvalidCellState" {
		t.Fatalf("Kind = %q, want InvalidCellState", apiErr.Kind)
	}
	clientErr := kukeonv1.FromAPIError(apiErr)
	if !errors.Is(clientErr, errdefs.ErrInvalidCellState) {
		t.Fatalf("round-tripped error %v lost invalid-state sentinel", clientErr)
	}
}

func TestPermissionErrorRoundTrip(t *testing.T) {
	serverErr := fmt.Errorf("cell runtime: %w", fs.ErrPermission)
	apiErr := kukeonv1.ToAPIError(serverErr)
	if apiErr.Kind != "PermissionDenied" {
		t.Fatalf("Kind = %q, want PermissionDenied", apiErr.Kind)
	}
	clientErr := kukeonv1.FromAPIError(apiErr)
	if !errors.Is(clientErr, fs.ErrPermission) {
		t.Fatalf("round-tripped error %v lost permission sentinel", clientErr)
	}
}

func TestFromAPIErrorUnknownKind(t *testing.T) {
	apiErr := &kukeonv1.APIError{Kind: "NotAKnownKind", Message: "whoops"}
	clientErr := kukeonv1.FromAPIError(apiErr)
	if clientErr == nil {
		t.Fatal("expected non-nil error")
	}
	if clientErr.Error() != "whoops" {
		t.Errorf("Error() = %q, want %q", clientErr.Error(), "whoops")
	}
	if errors.Is(clientErr, errdefs.ErrCreateCell) {
		t.Error("unknown kind should not unwrap to any sentinel")
	}
}

func TestNilRoundTrip(t *testing.T) {
	if kukeonv1.ToAPIError(nil) != nil {
		t.Error("ToAPIError(nil) should be nil")
	}
	if kukeonv1.FromAPIError(nil) != nil {
		t.Error("FromAPIError(nil) should be nil")
	}
}

func TestInUseRefusalsRoundTrip(t *testing.T) {
	for kind, sentinel := range map[string]error{
		"SecretInUse": errdefs.ErrSecretInUse,
		"VolumeInUse": errdefs.ErrVolumeInUse,
	} {
		serverErr := fmt.Errorf("%w: referenced by cell r/s/t/web", sentinel)
		apiErr := kukeonv1.ToAPIError(serverErr)
		if apiErr.Kind != kind {
			t.Fatalf("Kind = %q, want %s", apiErr.Kind, kind)
		}
		clientErr := kukeonv1.FromAPIError(apiErr)
		if !errors.Is(clientErr, sentinel) || clientErr.Error() != serverErr.Error() {
			t.Fatalf("round-tripped error %v lost %s sentinel or message", clientErr, kind)
		}
	}
}

// TestVolumeScopeNotFoundRoundTrip: the web UI's Volume create answers 404
// only when this sentinel survives the RPC (issue #1856).
func TestVolumeScopeNotFoundRoundTrip(t *testing.T) {
	serverErr := fmt.Errorf("%w: realm %q", errdefs.ErrVolumeScopeNotFound, "r")
	apiErr := kukeonv1.ToAPIError(serverErr)
	if apiErr.Kind != "VolumeScopeNotFound" {
		t.Fatalf("Kind = %q, want VolumeScopeNotFound", apiErr.Kind)
	}
	clientErr := kukeonv1.FromAPIError(apiErr)
	if !errors.Is(clientErr, errdefs.ErrVolumeScopeNotFound) || clientErr.Error() != serverErr.Error() {
		t.Fatalf("round-tripped error %v lost the sentinel or message", clientErr)
	}
}

// TestDocumentScopeNotFoundRoundTrip: the web UI answers 404 for a Secret or
// Config created in a missing scope only when these sentinels survive the RPC
// (issue #1871).
func TestDocumentScopeNotFoundRoundTrip(t *testing.T) {
	for kind, sentinel := range map[string]error{
		"SecretScopeNotFound": errdefs.ErrSecretScopeNotFound,
		"ConfigScopeNotFound": errdefs.ErrConfigScopeNotFound,
	} {
		serverErr := fmt.Errorf("%w: realm %q", sentinel, "r")
		apiErr := kukeonv1.ToAPIError(serverErr)
		if apiErr.Kind != kind {
			t.Errorf("Kind = %q, want %q", apiErr.Kind, kind)
		}
		if clientErr := kukeonv1.FromAPIError(apiErr); !errors.Is(clientErr, sentinel) ||
			clientErr.Error() != serverErr.Error() {
			t.Errorf("%s round trip = %v", kind, clientErr)
		}
	}
}

// TestTeamErrorKinds pins the wire kinds of the issue #1618 team sentinels.
func TestTeamErrorKinds(t *testing.T) {
	for kind, sentinel := range map[string]error{
		"TeamNotFound":         errdefs.ErrTeamNotFound,
		"TeamDefaultsNotFound": errdefs.ErrTeamDefaultsNotFound,
		"TeamApplyOnly":        errdefs.ErrTeamApplyOnly,
		"TeamNameInUse":        errdefs.ErrTeamNameInUse,
		"TeamReserved":         errdefs.ErrTeamReserved,
		"InvalidTeam":          errdefs.ErrInvalidTeam,
	} {
		serverErr := fmt.Errorf("%w: alpha", sentinel)
		apiErr := kukeonv1.ToAPIError(serverErr)
		if apiErr.Kind != kind {
			t.Errorf("Kind = %q, want %q", apiErr.Kind, kind)
		}
		if clientErr := kukeonv1.FromAPIError(apiErr); !errors.Is(clientErr, sentinel) ||
			clientErr.Error() != serverErr.Error() {
			t.Errorf("%s round trip = %v", kind, clientErr)
		}
	}
}

// TestExecErrorKinds pins the wire kinds of the `kuke exec` sentinels the
// daemon returns (issue #1432).
func TestExecErrorKinds(t *testing.T) {
	for kind, sentinel := range map[string]error{
		"ExecTaskNotRunning": errdefs.ErrExecTaskNotRunning,
		"ExecInvalidRequest": errdefs.ErrExecInvalidRequest,
	} {
		serverErr := fmt.Errorf("%w: container %q in cell %q", sentinel, "work", "c")
		apiErr := kukeonv1.ToAPIError(serverErr)
		if apiErr.Kind != kind {
			t.Errorf("Kind = %q, want %q", apiErr.Kind, kind)
		}
		if clientErr := kukeonv1.FromAPIError(apiErr); !errors.Is(clientErr, sentinel) ||
			clientErr.Error() != serverErr.Error() {
			t.Errorf("%s round trip = %v", kind, clientErr)
		}
	}
}

// TestAgentErrorKinds pins the wire kinds of the issue #1692 sentinels.
func TestAgentErrorKinds(t *testing.T) {
	for kind, sentinel := range map[string]error{
		"InvalidDisplayName":    errdefs.ErrInvalidDisplayName,
		"AgentTemplateNotFound": errdefs.ErrAgentTemplateNotFound,
	} {
		apiErr := kukeonv1.ToAPIError(fmt.Errorf("%w: too long", sentinel))
		if apiErr.Kind != kind {
			t.Errorf("Kind = %q, want %q", apiErr.Kind, kind)
		}
		if clientErr := kukeonv1.FromAPIError(apiErr); !errors.Is(clientErr, sentinel) {
			t.Errorf("round-tripped error %v lost %s", clientErr, kind)
		}
	}
}

// TestHostVolumeErrorsRoundTrip: the refusals of a host login identity
// (issue #1877) keep their sentinel across the wire.
func TestHostVolumeErrorsRoundTrip(t *testing.T) {
	for _, sentinel := range []error{
		errdefs.ErrVolumeHostInvalid, errdefs.ErrVolumeHostImmutable, errdefs.ErrVolumeHostMissing,
		errdefs.ErrVolumeHostUID, errdefs.ErrHostIdentityUnsupported,
		errdefs.ErrHostCheckUnavailable, errdefs.ErrHostCheckInvalid,
	} {
		got := kukeonv1.FromAPIError(kukeonv1.ToAPIError(fmt.Errorf("%w: host-claude", sentinel)))
		if !errors.Is(got, sentinel) {
			t.Errorf("%v lost its sentinel: %v", sentinel, got)
		}
	}
}
