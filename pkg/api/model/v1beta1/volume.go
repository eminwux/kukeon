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

// VolumeDoc is the top-level document for a standalone, daemon-managed storage
// volume (kind: Volume, issue #1018, step 1 of the volumes epic #1015).
// Reshaped to the Docker model: a Volume is decoupled from any cell and owns
// its own lifecycle. Like the realm/space/stack/cell hierarchy it carries no
// Status — its on-host presence is the directory the daemon creates under the
// scope's metadata tree, container-writable so a mounting container can write
// into it (the mount kind that references a Volume is step 4, #1016). This
// step ships only the schema + storage primitive + `kuke apply`; the
// imperative `kuke create/get/delete volume` verbs (#1236) and `reclaimPolicy:
// Retain` + selective cascade (#1237) build on this foundation.
type VolumeDoc struct {
	APIVersion Version        `json:"apiVersion"      yaml:"apiVersion"`
	Kind       Kind           `json:"kind"            yaml:"kind"`
	Metadata   VolumeMetadata `json:"metadata"        yaml:"metadata"`
	Spec       VolumeSpec     `json:"spec,omitempty"  yaml:"spec,omitempty"`
	// Status is what the daemon observes about the volume. It is read-only:
	// an applied document's status is ignored.
	Status VolumeStatus `json:"status,omitzero" yaml:"status,omitempty"`
}

// VolumeMetadata identifies a Volume by name and the scope it is bound to. Like
// a CellBlueprint — and unlike a Secret — a Volume is scopable at realm, space,
// or stack only, never cell: a volume must outlive the cells that mount it, so
// binding it to a single cell would let the cell's deletion reclaim it (#1018).
// The scope is the deepest non-empty coordinate; a deeper coordinate requires
// every shallower one (a stack-scoped Volume must also name its space and
// realm). Realm is always required. There is deliberately no Cell field — a
// `cell:` coordinate is structurally unrepresentable, the same way
// CellBlueprintMetadata rejects cell scope.
type VolumeMetadata struct {
	// Name is the volume's name, unique within its scope.
	Name string `json:"name"            yaml:"name"`
	// Realm is the always-required top-level scope coordinate.
	Realm string `json:"realm"           yaml:"realm"`
	// Space, when set, scopes the volume to a space within Realm.
	Space string `json:"space,omitempty" yaml:"space,omitempty"`
	// Stack, when set, scopes the volume to a stack within Space.
	Stack string `json:"stack,omitempty" yaml:"stack,omitempty"`
}

// VolumeSpec carries the volume's declarative configuration. The first — and so
// far only — field is `reclaimPolicy` (step 3, #1237), which decides whether an
// owning-scope cascade purge reclaims the volume with its scope or preserves it.
// It is optional: an omitted reclaimPolicy keeps step 1's delete-with-scope
// behavior, so existing specs are unaffected.
type VolumeSpec struct {
	// ReclaimPolicy decides what an owning-scope cascade purge does with the
	// volume. Omitted (or "Delete") ⇒ the volume is reclaimed with its scope,
	// the step-1 behavior. "Retain" ⇒ the volume survives the cascade and stays
	// discoverable and deletable at its original scope coordinates.
	ReclaimPolicy ReclaimPolicy `json:"reclaimPolicy,omitempty" yaml:"reclaimPolicy,omitempty"`
	// Connector tags the volume as a login identity of that connector: the
	// volume holds the login a harness keeps in its state directory (issue
	// #1685). It is the counterpart of Secret.spec.connector and, like it, an
	// open string. Empty for a volume that is not an identity.
	Connector string `json:"connector,omitempty"     yaml:"connector,omitempty"`
	// Method is the connector method the login belongs to (`manual`). Set only
	// together with Connector.
	Method string `json:"method,omitempty"        yaml:"method,omitempty"`
	// LoginMarker is the path, relative to the volume's root, whose presence
	// means the volume holds a login. It is copied from the connector's
	// definition when the volume is tagged, because the daemon keeps no
	// connector catalog. Set only together with Connector.
	LoginMarker string `json:"loginMarker,omitempty"   yaml:"loginMarker,omitempty"`
	// HostPath makes the volume a host Volume: an absolute path to an
	// existing directory on kukeond's host, mounted in place of a directory
	// kukeon owns (issue #1877). kukeon stores only the volume's metadata and
	// never creates, chowns, chmods or deletes that directory. A host Volume
	// is always a login identity with method `manual` and reclaim policy
	// `Retain`. It cannot change after the volume is created.
	HostPath string `json:"hostPath,omitempty"      yaml:"hostPath,omitempty"`
	// HostUID is the user ID that owns HostPath, recorded by the client that
	// created the host Volume (`kuke connector link`), because kukeond does
	// not see the host's home directories. A cell that mounts the volume must
	// run as this user ID. Required with HostPath, and immutable like it.
	HostUID int `json:"hostUID,omitempty"       yaml:"hostUID,omitempty"`
}

// IsLoginIdentity reports whether the volume is tagged as a login identity.
func (s VolumeSpec) IsLoginIdentity() bool { return s.Connector != "" }

// IsHost reports whether the volume points at an existing host directory
// instead of a directory kukeon owns (issue #1877).
func (s VolumeSpec) IsHost() bool { return s.HostPath != "" }

// Login states of a login identity.
const (
	// LoginStateLoggedIn means the login marker exists in the volume.
	LoginStateLoggedIn = "logged in"
	// LoginStateEmpty means the volume holds no login marker.
	LoginStateEmpty = "empty"
	// LoginStateUnknown means the login state cannot be read: a host Volume
	// seen from a client that does not run on kukeond's host (issue #1877).
	// It never blocks a cell from starting.
	LoginStateUnknown = "unknown"
)

// VolumeStatus is what the daemon observes about a Volume.
type VolumeStatus struct {
	// Login is the login state of a login identity; nil for a volume that is
	// not one, or whose connector declares no login marker.
	Login *LoginStatus `json:"login,omitempty" yaml:"login,omitempty"`
}

// LoginStatus says whether a login identity holds a login. The daemon checks
// only that the marker exists; it never reads it.
type LoginStatus struct {
	// State is `logged in`, `empty` or `unknown`.
	State string `json:"state"           yaml:"state"`
	// Since is the marker's modification time, in RFC 3339; empty when the
	// state is `empty`.
	Since string `json:"since,omitempty" yaml:"since,omitempty"`
}

// ReclaimPolicy is the per-Volume policy a stack/space/realm cascade purge
// consults to decide whether a volume is reclaimed with its owning scope or
// preserved. The values mirror the Kubernetes PersistentVolume reclaim-policy
// vocabulary (Retain/Delete) the issue's `reclaimPolicy: Retain` spelling
// adopts. An empty value is treated as ReclaimDelete.
type ReclaimPolicy string

const (
	// ReclaimDelete reclaims the volume with its owning scope on cascade purge.
	// It is the default an omitted reclaimPolicy resolves to.
	ReclaimDelete ReclaimPolicy = "Delete"
	// ReclaimRetain preserves the volume across its owning scope's cascade
	// purge; everything else in the scope is still reclaimed.
	ReclaimRetain ReclaimPolicy = "Retain"
)
