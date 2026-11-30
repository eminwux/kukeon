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

import "testing"

// TestContainerSpec_HostNetworkDefault pins the zero-value behavior of the
// HostNetwork field so existing manifests (which don't set it) keep their
// per-container netns and CNI attach. Issue #96.
func TestContainerSpec_HostNetworkDefault(t *testing.T) {
	t.Run("zero value is false", func(t *testing.T) {
		var spec ContainerSpec
		if spec.HostNetwork {
			t.Errorf("zero-value ContainerSpec.HostNetwork = true, want false")
		}
	})

	t.Run("NewContainerDoc default is false", func(t *testing.T) {
		doc := NewContainerDoc(nil)
		if doc.Spec.HostNetwork {
			t.Errorf("NewContainerDoc(nil).Spec.HostNetwork = true, want false")
		}
	})

	t.Run("NewContainerDoc preserves explicit true", func(t *testing.T) {
		in := &ContainerDoc{Spec: ContainerSpec{HostNetwork: true}}
		out := NewContainerDoc(in)
		if !out.Spec.HostNetwork {
			t.Errorf("NewContainerDoc copy lost HostNetwork=true")
		}
	})
}

// TestContainerSpec_HostPIDDefault pins the zero-value behavior of the
// HostPID field so existing manifests (which don't set it) keep their
// per-container PID namespace. Issue #105.
func TestContainerSpec_HostPIDDefault(t *testing.T) {
	t.Run("zero value is false", func(t *testing.T) {
		var spec ContainerSpec
		if spec.HostPID {
			t.Errorf("zero-value ContainerSpec.HostPID = true, want false")
		}
	})

	t.Run("NewContainerDoc default is false", func(t *testing.T) {
		doc := NewContainerDoc(nil)
		if doc.Spec.HostPID {
			t.Errorf("NewContainerDoc(nil).Spec.HostPID = true, want false")
		}
	})

	t.Run("NewContainerDoc preserves explicit true", func(t *testing.T) {
		in := &ContainerDoc{Spec: ContainerSpec{HostPID: true}}
		out := NewContainerDoc(in)
		if !out.Spec.HostPID {
			t.Errorf("NewContainerDoc copy lost HostPID=true")
		}
	})
}

// TestNewContainerDoc_DeepCopiesVolumeRef pins the step-4 (#1016) clone
// contract: cloneVolumeMounts deep-copies each VolumeMount's VolumeRef pointer
// so a cloned ContainerDoc never shares the referent struct with its source —
// the same guarantee cloneSecrets gives ContainerSecretRef. Mutating the
// clone's VolumeRef must not bleed back into the original.
func TestNewContainerDoc_DeepCopiesVolumeRef(t *testing.T) {
	in := &ContainerDoc{
		Spec: ContainerSpec{
			Volumes: []VolumeMount{
				{
					Kind:      VolumeKindVolume,
					Target:    "/cache",
					VolumeRef: &VolumeRef{Name: "cache", Realm: "shared"},
				},
			},
		},
	}
	out := NewContainerDoc(in)

	if out.Spec.Volumes[0].VolumeRef == in.Spec.Volumes[0].VolumeRef {
		t.Fatal("clone shares the VolumeRef pointer with the source")
	}
	if *out.Spec.Volumes[0].VolumeRef != *in.Spec.Volumes[0].VolumeRef {
		t.Fatalf("clone VolumeRef = %+v, want equal value to source",
			out.Spec.Volumes[0].VolumeRef)
	}
	out.Spec.Volumes[0].VolumeRef.Realm = "mutated"
	if in.Spec.Volumes[0].VolumeRef.Realm != "shared" {
		t.Errorf("mutating clone VolumeRef bled into source: realm = %q",
			in.Spec.Volumes[0].VolumeRef.Realm)
	}
}

// TestNewContainerDoc_DeepCopiesImagePull checks that a cloned ContainerDoc
// has its own Status.ImagePull: changing it on the clone must not change the
// source.
func TestNewContainerDoc_DeepCopiesImagePull(t *testing.T) {
	in := &ContainerDoc{
		Status: ContainerStatus{
			ImagePull: &ImagePullStatus{State: ImagePullPulling},
		},
	}
	out := NewContainerDoc(in)

	if out.Status.ImagePull == nil {
		t.Fatal("clone lost ImagePull")
	}
	if out.Status.ImagePull == in.Status.ImagePull {
		t.Fatal("clone shares the ImagePull pointer with the source")
	}
	if out.Status.ImagePull.State != ImagePullPulling {
		t.Fatalf("clone ImagePull state = %q, want %q",
			out.Status.ImagePull.State, ImagePullPulling)
	}
	out.Status.ImagePull.State = ImagePullUnpacking
	if in.Status.ImagePull.State != ImagePullPulling {
		t.Errorf("mutating clone ImagePull bled into source: state = %q",
			in.Status.ImagePull.State)
	}
}
