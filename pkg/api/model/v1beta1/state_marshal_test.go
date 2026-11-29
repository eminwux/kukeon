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

package v1beta1

import (
	"encoding/json"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestRealmState_MarshalJSON_EmitsString pins the bug-#474 fix for `kuke get
// realm -o json`. The on-disk integer (`2`) must surface as the human-readable
// label (`"Ready"`) so operators scripting against the JSON don't have to grep
// the source for the enum.
func TestRealmState_MarshalJSON_EmitsString(t *testing.T) {
	for _, tc := range []struct {
		in   RealmState
		want string
	}{
		{RealmStatePending, `"Pending"`},
		{RealmStateCreating, `"Creating"`},
		{RealmStateReady, `"Ready"`},
		{RealmStateDeleting, `"Deleting"`},
		{RealmStateFailed, `"Failed"`},
		{RealmStateUnknown, `"Unknown"`},
	} {
		got, err := json.Marshal(tc.in)
		if err != nil {
			t.Fatalf("MarshalJSON(%v) errored: %v", tc.in, err)
		}
		if string(got) != tc.want {
			t.Errorf("MarshalJSON(%v) = %s, want %s", tc.in, got, tc.want)
		}
	}
}

func TestRealmState_MarshalYAML_EmitsString(t *testing.T) {
	doc := RealmDoc{Status: RealmStatus{State: RealmStateReady}}
	out, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatalf("yaml.Marshal errored: %v", err)
	}
	if !strings.Contains(string(out), "state: Ready") {
		t.Errorf("yaml output missing `state: Ready`:\n%s", out)
	}
	if strings.Contains(string(out), "state: 2") {
		t.Errorf("yaml output still has int form:\n%s", out)
	}
}

func TestRealmState_UnmarshalJSON_AcceptsLabel(t *testing.T) {
	var got RealmState
	if err := json.Unmarshal([]byte(`"Ready"`), &got); err != nil {
		t.Fatalf("UnmarshalJSON errored: %v", err)
	}
	if got != RealmStateReady {
		t.Errorf("UnmarshalJSON = %v, want Ready", got)
	}
}

func TestRealmState_UnmarshalJSON_Rejects(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
	}{
		{"unknown label", `"PartyTime"`},
		{"int form", `2`},
		{"int form zero", `0`},
		{"not a scalar", `{"x":1}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got RealmState
			if err := json.Unmarshal([]byte(tc.in), &got); err == nil {
				t.Errorf("UnmarshalJSON(%s) succeeded with %v, want error", tc.in, got)
			}
		})
	}
}

func TestRealmState_UnmarshalYAML_AcceptsLabel(t *testing.T) {
	for _, in := range []string{`Ready`, `"Ready"`} {
		var got RealmState
		if err := yaml.Unmarshal([]byte(in), &got); err != nil {
			t.Fatalf("UnmarshalYAML(%s) errored: %v", in, err)
		}
		if got != RealmStateReady {
			t.Errorf("UnmarshalYAML(%s) = %v, want Ready", in, got)
		}
	}
}

// TestState_IntegerFormRejected pins that a state given as an integer — the
// encoding before #474 — fails with an error naming the label form, for both
// decoders and on every state type.
func TestState_IntegerFormRejected(t *testing.T) {
	targets := map[string]func() any{
		"realm":     func() any { return new(RealmState) },
		"space":     func() any { return new(SpaceState) },
		"stack":     func() any { return new(StackState) },
		"cell":      func() any { return new(CellState) },
		"container": func() any { return new(ContainerState) },
	}
	for kind, mk := range targets {
		t.Run(kind+"/json", func(t *testing.T) {
			err := json.Unmarshal([]byte(`2`), mk())
			if err == nil || !strings.Contains(err.Error(), "expected a string label") {
				t.Fatalf("json integer state error = %v, want a string-label error", err)
			}
		})
		t.Run(kind+"/yaml", func(t *testing.T) {
			err := yaml.Unmarshal([]byte(`2`), mk())
			if err == nil || !strings.Contains(err.Error(), "expected a string label") {
				t.Fatalf("yaml integer state error = %v, want a string-label error", err)
			}
		})
	}
}

// TestRealmDoc_StoredIntegerStateRejected decodes a document whose status
// carries `state: 2`, as a stored or applied manifest would.
func TestRealmDoc_StoredIntegerStateRejected(t *testing.T) {
	var doc RealmDoc
	err := yaml.Unmarshal(
		[]byte("apiVersion: v1beta1\nkind: Realm\nmetadata:\n  name: default\nstatus:\n  state: 2\n"),
		&doc,
	)
	if err == nil || !strings.Contains(err.Error(), "realm state: expected a string label") {
		t.Fatalf("yaml.Unmarshal error = %v, want a realm-state string-label error", err)
	}
	err = json.Unmarshal([]byte(`{"metadata":{"name":"default"},"status":{"state":2}}`), &doc)
	if err == nil || !strings.Contains(err.Error(), "realm state: expected a string label") {
		t.Fatalf("json.Unmarshal error = %v, want a realm-state string-label error", err)
	}
}

// TestRealmDoc_RoundTrip is the AC verifying a YAML output piped back through
// `kuke apply -f` succeeds: marshal a realm, unmarshal it, and confirm the
// state survives intact (no `state: 2` schema error).
func TestRealmDoc_RoundTrip(t *testing.T) {
	in := RealmDoc{
		APIVersion: APIVersionV1Beta1,
		Kind:       KindRealm,
		Metadata:   RealmMetadata{Name: "default"},
		Spec:       RealmSpec{Namespace: "default.kukeon.io"},
		Status:     RealmStatus{State: RealmStateReady, CgroupPath: "/kukeon/default"},
	}

	t.Run("yaml", func(t *testing.T) {
		out, marshalErr := yaml.Marshal(in)
		if marshalErr != nil {
			t.Fatalf("yaml.Marshal: %v", marshalErr)
		}
		var back RealmDoc
		if unmarshalErr := yaml.Unmarshal(out, &back); unmarshalErr != nil {
			t.Fatalf("yaml.Unmarshal: %v\noutput:\n%s", unmarshalErr, out)
		}
		if back.Status.State != RealmStateReady {
			t.Errorf("round-trip state = %v, want Ready", back.Status.State)
		}
	})

	t.Run("json", func(t *testing.T) {
		out, marshalErr := json.Marshal(in)
		if marshalErr != nil {
			t.Fatalf("json.Marshal: %v", marshalErr)
		}
		var back RealmDoc
		if unmarshalErr := json.Unmarshal(out, &back); unmarshalErr != nil {
			t.Fatalf("json.Unmarshal: %v\noutput: %s", unmarshalErr, out)
		}
		if back.Status.State != RealmStateReady {
			t.Errorf("round-trip state = %v, want Ready", back.Status.State)
		}
	})
}

// The remaining four state types share the same marshal pattern; a per-type
// "string label round-trips" check is enough to catch a misconfigured switch
// without re-enumerating every error path.

func TestSpaceState_StringRoundTrip(t *testing.T) {
	for _, s := range []SpaceState{SpaceStatePending, SpaceStateReady, SpaceStateFailed, SpaceStateUnknown} {
		out, marshalErr := json.Marshal(s)
		if marshalErr != nil {
			t.Fatalf("json.Marshal(%v): %v", s, marshalErr)
		}
		var back SpaceState
		if unmarshalErr := json.Unmarshal(out, &back); unmarshalErr != nil {
			t.Fatalf("json.Unmarshal(%s): %v", out, unmarshalErr)
		}
		if back != s {
			t.Errorf("round-trip space %v -> %s -> %v", s, out, back)
		}
	}
}

func TestStackState_StringRoundTrip(t *testing.T) {
	for _, s := range []StackState{StackStatePending, StackStateReady, StackStateFailed, StackStateUnknown} {
		out, marshalErr := json.Marshal(s)
		if marshalErr != nil {
			t.Fatalf("json.Marshal(%v): %v", s, marshalErr)
		}
		var back StackState
		if unmarshalErr := json.Unmarshal(out, &back); unmarshalErr != nil {
			t.Fatalf("json.Unmarshal(%s): %v", out, unmarshalErr)
		}
		if back != s {
			t.Errorf("round-trip stack %v -> %s -> %v", s, out, back)
		}
	}
}

func TestCellState_StringRoundTrip(t *testing.T) {
	for _, s := range []CellState{
		CellStatePending, CellStateReady, CellStateStopped, CellStateFailed, CellStateUnknown,
		CellStateExited, CellStateError, // #1267
		CellStateDegraded, // #1233 follow-up
	} {
		out, marshalErr := json.Marshal(s)
		if marshalErr != nil {
			t.Fatalf("json.Marshal(%v): %v", s, marshalErr)
		}
		var back CellState
		if unmarshalErr := json.Unmarshal(out, &back); unmarshalErr != nil {
			t.Fatalf("json.Unmarshal(%s): %v", out, unmarshalErr)
		}
		if back != s {
			t.Errorf("round-trip cell %v -> %s -> %v", s, out, back)
		}
	}
	// Degraded must marshal to its label, not a bare int.
	if out, _ := json.Marshal(CellStateDegraded); string(out) != `"Degraded"` {
		t.Errorf("CellStateDegraded marshalled to %s, want \"Degraded\"", out)
	}
}

func TestContainerState_StringRoundTrip(t *testing.T) {
	for _, s := range []ContainerState{
		ContainerStatePending, ContainerStateReady, ContainerStateStopped,
		ContainerStatePaused, ContainerStatePausing, ContainerStateFailed, ContainerStateUnknown,
		ContainerStateNotCreated, ContainerStateExited, ContainerStateError, // #1267
	} {
		out, marshalErr := json.Marshal(s)
		if marshalErr != nil {
			t.Fatalf("json.Marshal(%v): %v", s, marshalErr)
		}
		var back ContainerState
		if unmarshalErr := json.Unmarshal(out, &back); unmarshalErr != nil {
			t.Fatalf("json.Unmarshal(%s): %v", out, unmarshalErr)
		}
		if back != s {
			t.Errorf("round-trip container %v -> %s -> %v", s, out, back)
		}
	}
}
