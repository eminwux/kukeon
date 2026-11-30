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

package apischeme_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/eminwux/kukeon/internal/apischeme"
	ext "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"gopkg.in/yaml.v3"
)

func pullingContainerStatus() ext.ContainerStatus {
	at := time.Date(2026, 11, 29, 17, 51, 24, 0, time.UTC)
	return ext.ContainerStatus{
		Name: "work", ID: "work", State: ext.ContainerStateNotCreated,
		ImagePull: &ext.ImagePullStatus{
			Ref: "ghcr.io/eminwux/kukeon/codex:v1", State: ext.ImagePullPulling,
			BytesDone: 171, BytesTotal: 327, LayersDone: 2, LayersTotal: 5, BytesPerSecond: 20,
			StartedAt: at, LastProgress: at.Add(time.Minute),
		},
	}
}

func TestContainerRoundTripImagePullV1Beta1(t *testing.T) {
	input := ext.ContainerDoc{
		APIVersion: ext.APIVersionV1Beta1,
		Kind:       ext.KindContainer,
		Metadata:   ext.ContainerMetadata{Name: "work"},
		Spec:       ext.ContainerSpec{ID: "work", Image: "alpine:latest"},
		Status:     pullingContainerStatus(),
	}
	internal, version, err := apischeme.NormalizeContainer(input)
	if err != nil {
		t.Fatalf("NormalizeContainer: %v", err)
	}
	output, err := apischeme.BuildContainerExternalFromInternal(internal, version)
	if err != nil {
		t.Fatalf("BuildContainerExternalFromInternal: %v", err)
	}
	if !reflect.DeepEqual(output.Status, input.Status) {
		t.Errorf("status round trip:\n got %+v\nwant %+v", output.Status, input.Status)
	}
	output.Status.ImagePull.BytesDone = 0
	if input.Status.ImagePull.BytesDone == 0 {
		t.Error("the pull status is shared between the input and the output")
	}
}

func TestCellRoundTripImagePullV1Beta1(t *testing.T) {
	input := ext.CellDoc{
		APIVersion: ext.APIVersionV1Beta1,
		Kind:       ext.KindCell,
		Metadata:   ext.CellMetadata{Name: "cell0"},
		Spec: ext.CellSpec{
			ID: "cell0", RealmID: "r", SpaceID: "s", StackID: "k", Containers: []ext.ContainerSpec{},
		},
		Status: ext.CellStatus{Containers: []ext.ContainerStatus{pullingContainerStatus()}},
	}
	internal, version, err := apischeme.NormalizeCell(input)
	if err != nil {
		t.Fatalf("NormalizeCell: %v", err)
	}
	output, err := apischeme.BuildCellExternalFromInternal(internal, version)
	if err != nil {
		t.Fatalf("BuildCellExternalFromInternal: %v", err)
	}
	if !reflect.DeepEqual(output.Status.Containers, input.Status.Containers) {
		t.Errorf("container statuses round trip:\n got %+v\nwant %+v",
			output.Status.Containers, input.Status.Containers)
	}
}

// A container that waits for no pull has no imagePull key at all.
func TestImagePullOmittedWhenUnset(t *testing.T) {
	st := pullingContainerStatus()
	out, err := yaml.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "imagePull:") || !strings.Contains(string(out), "state: Pulling") {
		t.Errorf("pulling status misses imagePull:\n%s", out)
	}
	st.ImagePull = nil
	if out, err = yaml.Marshal(st); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "imagePull") {
		t.Errorf("imagePull present without a pull:\n%s", out)
	}
}
