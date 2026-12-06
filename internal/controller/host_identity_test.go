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

//nolint:testpackage // white-box: exercises the unexported host Volume gate
package controller

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/eminwux/kukeon/internal/apischeme"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
	"github.com/eminwux/kukeon/internal/volumemeta"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// storeHostVolume writes the manifest of a host Volume the way the runner
// does (issue #1877).
func storeHostVolume(t *testing.T, runPath string, md intmodel.VolumeMetadata, connectorName string) {
	t.Helper()
	path := fs.VolumeMetaPath(runPath, md.Realm, md.Space, md.Stack, md.Name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(volumemeta.Manifest{
		ReclaimPolicy: "Retain", Connector: connectorName, Method: "manual",
		HostPath: "/home/u/.agent", HostUID: 1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// withConfigLabels stores labels in cfg's document, the only place the real
// runner's GetConfig returns them (#1890). The carrier's own Labels are
// cleared so a check can only pass by reading the document.
func withConfigLabels(t *testing.T, cfg intmodel.CellConfig, labels map[string]string) intmodel.CellConfig {
	t.Helper()
	doc, err := apischeme.ConvertCellConfigToExternal(cfg)
	if err != nil {
		t.Fatalf("decode config: %v", err)
	}
	doc.Metadata.Labels = labels
	out, err := apischeme.ConvertCellConfigDocToInternal(doc)
	if err != nil {
		t.Fatalf("encode config: %v", err)
	}
	out.Metadata.Labels = nil
	return out
}

// TestEnsurePerCellVolumes_HostVolume pins the role gate of issue #1877 at
// cell create and start: a host Volume is never provisioned, and only a cell
// created from a Config whose role declares spec.hostIdentity — or the login
// cell of the Volume — may mount it.
func TestEnsurePerCellVolumes_HostVolume(t *testing.T) {
	supported := map[string]string{v1beta1.LabelRole: "dev", v1beta1.LabelHostIdentity: "true"}
	cases := []struct {
		name      string
		labels    map[string]string
		cellLabel map[string]string
		// identityCell names and scopes the cell as the Volume's identity
		// cell (login-dev-state in default/teams/kukeon).
		identityCell bool
		noConfig     bool
		badDocument  bool
		connector    string
		want         error
	}{
		{name: "role declares hostIdentity", labels: supported, connector: "agent"},
		{
			name: "role without hostIdentity", labels: map[string]string{v1beta1.LabelRole: "dev"},
			connector: "agent", want: errdefs.ErrHostIdentityUnsupported,
		},
		{name: "Config without role", connector: "agent", want: errdefs.ErrHostIdentityUnsupported},
		{
			name: "Config document cannot be decoded", labels: supported, badDocument: true,
			connector: "agent", want: errdefs.ErrHostIdentityUnsupported,
		},
		{
			name: "cell not from a Config", noConfig: true, connector: "agent",
			want: errdefs.ErrHostIdentityUnsupported,
		},
		{
			name: "login cell", noConfig: true, connector: "agent", identityCell: true,
			cellLabel: map[string]string{v1beta1.LabelIdentityCell: "dev-state@default/teams/kukeon"},
		},
		{
			name: "identity-cell label naming another volume", noConfig: true, connector: "agent",
			identityCell: true,
			cellLabel:    map[string]string{v1beta1.LabelIdentityCell: "other@default/teams/kukeon"},
			want:         errdefs.ErrHostIdentityUnsupported,
		},
		{
			name: "identity-cell label on a cell that is not the identity cell", noConfig: true,
			connector: "agent",
			cellLabel: map[string]string{v1beta1.LabelIdentityCell: "dev-state@default/teams/kukeon"},
			want:      errdefs.ErrHostIdentityUnsupported,
		},
		{
			name: "any identity-cell label", noConfig: true, connector: "agent", identityCell: true,
			cellLabel: map[string]string{v1beta1.LabelIdentityCell: "agent"},
			want:      errdefs.ErrHostIdentityUnsupported,
		},
		{
			name: "another connector's login", labels: supported, connector: "other",
			want: errdefs.ErrVolumeIdentity,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stub, cell, volume := newLoginStub(t)
			runPath := t.TempDir()
			storeHostVolume(t, runPath, volume, tc.connector)
			stub.cfg = withConfigLabels(t, stub.cfg, tc.labels)
			if tc.badDocument {
				stub.cfg.Document = []byte("metadata: [")
			}
			if tc.noConfig {
				cell.Spec.Provenance = nil
			}
			cell.Metadata.Labels = tc.cellLabel
			if tc.identityCell {
				cell.Metadata.Name = "login-dev-state"
				cell.Spec.RealmName, cell.Spec.SpaceName, cell.Spec.StackName = "default", "teams", "kukeon"
			}
			b := &Exec{runner: stub, store: stub}
			b.opts.RunPath = runPath

			err := b.ensurePerCellVolumes(cell)
			if tc.want == nil && err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if len(stub.writes) != 0 {
				t.Errorf("a host Volume was provisioned: %+v", stub.writes)
			}
		})
	}
}

// TestCheckCellHostVolumes_PlainMount: a mount written by hand (no ensure)
// is gated the same way.
func TestCheckCellHostVolumes_PlainMount(t *testing.T) {
	runPath := t.TempDir()
	md := intmodel.VolumeMetadata{Name: "host-agent", Realm: "default"}
	storeHostVolume(t, runPath, md, "agent")
	cell := cellWith([3]string{"default", "", ""}, intmodel.VolumeMount{
		Kind: intmodel.VolumeKindVolume, Source: "host-agent", Target: "/home/u/.agent",
	})
	stub := &ensureStubRunner{}
	b := &Exec{runner: stub, store: stub}
	b.opts.RunPath = runPath
	if err := b.checkCellHostVolumes(cell); !errors.Is(err, errdefs.ErrHostIdentityUnsupported) {
		t.Errorf("err = %v, want ErrHostIdentityUnsupported", err)
	}

	plain := cellWith([3]string{"default", "", ""}, intmodel.VolumeMount{
		Kind: intmodel.VolumeKindVolume, Source: "missing", Target: "/x",
	})
	if err := b.checkCellHostVolumes(plain); err != nil {
		t.Errorf("a non-host mount was gated: %v", err)
	}
}
