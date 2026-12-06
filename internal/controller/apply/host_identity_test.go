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

package apply_test

import (
	"errors"
	"testing"

	"github.com/eminwux/kukeon/internal/controller/apply"
	"github.com/eminwux/kukeon/internal/controller/runner/runnertest"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	ext "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// hostVolumeStore returns one stored Volume for every GetVolume.
type hostVolumeStore struct {
	runnertest.FakeStore

	vol *intmodel.Volume
	err error
}

func (f *hostVolumeStore) GetVolume(intmodel.Volume) (intmodel.Volume, error) {
	if f.err != nil {
		return intmodel.Volume{}, f.err
	}
	if f.vol == nil {
		return intmodel.Volume{}, errdefs.ErrVolumeNotFound
	}
	return *f.vol, nil
}

// TestHostIdentityConfigError pins the role gate of issue #1877: a Config
// whose STATE_VOLUME names a host Volume needs a role that declares
// spec.hostIdentity; a standalone or missing Volume passes.
func TestHostIdentityConfigError(t *testing.T) {
	host := &intmodel.Volume{Spec: intmodel.VolumeSpec{
		HostPath: "/home/a/.agent", HostUID: 1000,
		Connector: "agent", Method: "manual", ReclaimPolicy: intmodel.ReclaimRetain,
	}}
	standalone := &intmodel.Volume{Spec: intmodel.VolumeSpec{Connector: "agent", Method: "manual"}}
	values := map[string]string{
		apply.StateVolumeValue: "host-agent", apply.StateVolumeScopeValues[0]: "default",
	}
	cfg := func(labels map[string]string, vals map[string]string) ext.CellConfigDoc {
		return ext.CellConfigDoc{
			Metadata: ext.CellConfigMetadata{Name: "dev", Labels: labels},
			Spec:     ext.CellConfigSpec{Values: vals},
		}
	}
	supported := map[string]string{ext.LabelRole: "dev", ext.LabelHostIdentity: "true"}
	unsupported := map[string]string{ext.LabelRole: "dev"}

	cases := []struct {
		name string
		vol  *intmodel.Volume
		doc  ext.CellConfigDoc
		want error
	}{
		{name: "supporting role", vol: host, doc: cfg(supported, values)},
		{
			name: "role without hostIdentity", vol: host, doc: cfg(unsupported, values),
			want: errdefs.ErrHostIdentityUnsupported,
		},
		{name: "no role", vol: host, doc: cfg(nil, values), want: errdefs.ErrHostIdentityUnsupported},
		{name: "label not true", vol: host, doc: cfg(map[string]string{
			ext.LabelRole: "dev", ext.LabelHostIdentity: "yes",
		}, values), want: errdefs.ErrHostIdentityUnsupported},
		{name: "standalone volume", vol: standalone, doc: cfg(nil, values)},
		{name: "volume not created yet", doc: cfg(nil, values)},
		{name: "no state volume", vol: host, doc: cfg(nil, nil)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := apply.HostIdentityConfigError(&hostVolumeStore{vol: tc.vol}, tc.doc)
			if tc.want == nil && err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}
