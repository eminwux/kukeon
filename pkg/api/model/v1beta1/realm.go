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
	"fmt"
	"time"

	"gopkg.in/yaml.v3"
)

type RealmDoc struct {
	APIVersion Version       `json:"apiVersion" yaml:"apiVersion"`
	Kind       Kind          `json:"kind"       yaml:"kind"`
	Metadata   RealmMetadata `json:"metadata"   yaml:"metadata"`
	Spec       RealmSpec     `json:"spec"       yaml:"spec"`
	Status     RealmStatus   `json:"status"     yaml:"status"`
}

type RealmMetadata struct {
	Name   string            `json:"name"                 yaml:"name"`
	Labels map[string]string `json:"labels"               yaml:"labels"`
	// Generation is a monotonic counter bumped by a writer on each
	// spec-changing update. Defaults to zero; phase 3 (issue #596 follow-up)
	// wires the writers to populate it. See ObservedGeneration on the status.
	Generation int64 `json:"generation,omitempty" yaml:"generation,omitempty"`
}

type RealmSpec struct {
	Namespace           string                `json:"namespace"                     yaml:"namespace"`
	RegistryCredentials []RegistryCredentials `json:"registryCredentials,omitempty" yaml:"registryCredentials,omitempty"`
	// Defaults is the CellConfig fill every cell rendered inside this realm
	// inherits (issue #1418). Space, Stack and the CellConfig itself
	// override it per key.
	Defaults *ScopeDefaults `json:"defaults,omitempty"            yaml:"defaults,omitempty"`
	// Images names the images cells rendered from a CellConfig can refer to
	// by handle (issue #1418).
	Images []RealmImage `json:"images,omitempty"              yaml:"images,omitempty"`
}

// RegistryCredentials binds a pull credential to a container registry. The
// credential is a Secret (SecretRef) — the registry connector (issue #1548):
// the realm document never carries a username or password, and an entry that
// does is refused when it is decoded.
type RegistryCredentials struct {
	// ServerAddress is the registry server address (e.g., "docker.io", "registry.example.com").
	// If empty, credentials apply to the registry extracted from the image reference.
	ServerAddress string `json:"serverAddress,omitempty" yaml:"serverAddress,omitempty"`
	// SecretRef names the basic-auth Secret holding the credential. It is
	// required and must be scoped to this Realm (no space, stack or cell); an
	// omitted realm is this one.
	SecretRef *ContainerSecretRef `json:"secretRef,omitempty"     yaml:"secretRef,omitempty"`
}

// inlineRegistryCredentialError is the error a registry entry carrying an
// inline username or password is refused with.
func inlineRegistryCredentialError(key string) error {
	return fmt.Errorf(
		"registryCredentials: %q is not accepted; store the credential as a basic-auth Secret of the realm "+
			"(kuke create registry-credential) and name it with secretRef", key)
}

// isInlineRegistryKey reports whether key is a field of the removed inline
// registry entry.
func isInlineRegistryKey(key string) bool { return key == "username" || key == "password" }

// UnmarshalJSON decodes an entry and refuses an inline username or password.
func (c *RegistryCredentials) UnmarshalJSON(data []byte) error {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(data, &keys); err == nil {
		for _, key := range []string{"username", "password"} {
			if _, ok := keys[key]; ok {
				return inlineRegistryCredentialError(key)
			}
		}
	}
	type plain RegistryCredentials
	return json.Unmarshal(data, (*plain)(c))
}

// UnmarshalYAML decodes an entry and refuses an inline username or password.
func (c *RegistryCredentials) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(node.Content); i += 2 {
			if key := node.Content[i].Value; isInlineRegistryKey(key) {
				return inlineRegistryCredentialError(key)
			}
		}
	}
	type plain RegistryCredentials
	return node.Decode((*plain)(c))
}

type RealmStatus struct {
	State      RealmState `json:"state"                              yaml:"state"`
	CgroupPath string     `json:"cgroupPath,omitempty"               yaml:"cgroupPath,omitempty"`
	// SubtreeControllers is the cgroup-v2 controller set actually
	// delegated on this realm's own cgroup.subtree_control after the
	// host-root filter (issue #328).
	SubtreeControllers []string `json:"subtreeControllers,omitempty"       yaml:"subtreeControllers,omitempty"`
	// CreatedAt is the wall-clock time of the first persist for this
	// realm. Bumped only when zero so the value never moves once set.
	CreatedAt time.Time `json:"createdAt,omitempty"                yaml:"createdAt,omitempty"`
	// UpdatedAt is the wall-clock time of the most recent persist.
	UpdatedAt time.Time `json:"updatedAt,omitempty"                yaml:"updatedAt,omitempty"`
	// ReadyAt is the wall-clock time of the first State==Ready persist.
	// Set-once: never overwritten by subsequent Ready transitions or
	// state flaps, so it serves as an immutable "first reached Ready"
	// marker.
	ReadyAt time.Time `json:"readyAt,omitempty"                  yaml:"readyAt,omitempty"`
	// Reason is a short reason code summarizing why State is in its
	// current value. Empty when no reason has been recorded.
	Reason string `json:"reason,omitempty"                   yaml:"reason,omitempty"`
	// Message is the human-readable detail backing Reason; especially
	// valuable on State==Failed where it captures the immediate cause.
	Message string `json:"message,omitempty"                  yaml:"message,omitempty"`
	// CgroupReady reports whether CgroupPath actually exists on the
	// host filesystem as of the last status write. The CgroupPath
	// field records the intent (the path where the cgroup should
	// live); this re-verifies presence so callers can distinguish
	// "configured" from "still mounted".
	CgroupReady bool `json:"cgroupReady,omitempty"              yaml:"cgroupReady,omitempty"`
	// ContainerdNamespaceReady reports whether the containerd
	// namespace recorded in Spec.Namespace was actually present as of
	// the last status write. Like CgroupReady, this separates intent
	// from observation.
	ContainerdNamespaceReady bool `json:"containerdNamespaceReady,omitempty" yaml:"containerdNamespaceReady,omitempty"`
	// ObservedGeneration is the Metadata.Generation the reconciler last
	// acted on. Defaults to zero; phase 3 wires the reconciler to compare
	// it against Generation to skip stale work.
	ObservedGeneration int64 `json:"observedGeneration,omitempty"       yaml:"observedGeneration,omitempty"`
}

type RealmState int

const (
	RealmStatePending RealmState = iota
	RealmStateCreating
	RealmStateReady
	RealmStateDeleting
	RealmStateFailed
	RealmStateUnknown
)

func (r *RealmState) String() string {
	switch *r {
	case RealmStatePending:
		return StatePendingStr
	case RealmStateCreating:
		return StateCreatingStr
	case RealmStateReady:
		return StateReadyStr
	case RealmStateDeleting:
		return StateDeletingStr
	case RealmStateFailed:
		return StateFailedStr
	case RealmStateUnknown:
		return StateUnknownStr
	}
	return StateUnknownStr
}
