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

package ctr

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
	"github.com/eminwux/kukeon/internal/volumemeta"
)

// writeHostManifest stores the manifest of a host Volume the way the runner
// does (issue #1877): no volume directory, only the manifest.
func writeHostManifest(t *testing.T, runPath, realm, space, stack, name, hostPath string) {
	t.Helper()
	path := fs.VolumeMetaPath(runPath, realm, space, stack, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(volumemeta.Manifest{
		ReclaimPolicy: "Retain", Connector: "agent", Method: "manual", HostPath: hostPath, HostUID: 1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestResolveVolumeMount_HostVolume: a host Volume resolves to its
// spec.hostPath by name and by volumeRef, the scope walk finds it like any
// other Volume, and a missing host folder still resolves — kukeon never
// creates it; the runtime's mount fails instead.
func TestResolveVolumeMount_HostVolume(t *testing.T) {
	runPath := t.TempDir()
	hostDir := filepath.Join(t.TempDir(), "missing", ".agent")
	writeHostManifest(t, runPath, "default", "", "", "host-agent", hostDir)

	byName, err := ResolveVolumeMount(runPath, VolumeScope{Realm: "default", Space: "app", Stack: "web"},
		intmodel.VolumeMount{Kind: intmodel.VolumeKindVolume, Source: "host-agent", Target: "/h"})
	if err != nil {
		t.Fatalf("resolve by name: %v", err)
	}
	if !byName.Host || byName.HostPath != hostDir || byName.HostUID != 1000 || byName.Connector != "agent" ||
		byName.Realm != "default" || byName.Name != "host-agent" {
		t.Errorf("by name = %+v", byName)
	}

	byRef, err := ResolveVolumeMount(runPath, VolumeScope{Realm: "other"}, intmodel.VolumeMount{
		Kind: intmodel.VolumeKindVolume, Target: "/h",
		VolumeRef: &intmodel.VolumeRef{Name: "host-agent", Realm: "default"},
	})
	if err != nil || byRef != byName {
		t.Errorf("by ref = %+v, %v; want %+v", byRef, err, byName)
	}
	if _, statErr := os.Lstat(hostDir); !os.IsNotExist(statErr) {
		t.Errorf("resolving created the host folder: %v", statErr)
	}

	// A retained standalone Volume with a manifest is not a host Volume.
	stdPath := provisionVolume(t, runPath, "default", "", "", "plain")
	writeHostManifest(t, runPath, "default", "", "", "plain", "")
	got, err := ResolveVolumeMount(runPath, VolumeScope{Realm: "default"},
		intmodel.VolumeMount{Kind: intmodel.VolumeKindVolume, Source: "plain", Target: "/p"})
	if err != nil || got.Host || got.HostPath != stdPath {
		t.Errorf("standalone = %+v, %v", got, err)
	}
}
