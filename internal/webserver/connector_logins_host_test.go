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

package webserver

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/connector/connectortest"
)

// hostLoginClient is loginClient on kukeond's host, or not.
type hostLoginClient struct {
	loginClient

	sameHost bool
}

func (c *hostLoginClient) SameHost(context.Context) (bool, error) { return c.sameHost, nil }

func hostLoginHandler(t *testing.T, c *hostLoginClient) http.Handler {
	t.Helper()
	policy, err := parseAccessPolicy("http://localhost:5129")
	if err != nil {
		t.Fatal(err)
	}
	handler, err := newHandlerWithCatalog(
		policy, "test", func(context.Context) (kukeonv1.Client, error) { return c, nil }, connectortest.Catalog(t))
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

// hostFolderWithLogin is a Claude login folder holding a subscription login.
func hostFolderWithLogin(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), ".claude")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	login := `{"claudeAiOauth":{"refreshToken":"sk-WEB-SECRET"}}`
	if err := os.WriteFile(filepath.Join(dir, ".credentials.json"), []byte(login), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func hostVolumeDoc(dir string) v1beta1.VolumeDoc {
	return v1beta1.VolumeDoc{
		Metadata: v1beta1.VolumeMetadata{Name: "host-claude", Realm: "dev"},
		Spec: v1beta1.VolumeSpec{
			Connector: "claude", Method: "manual", LoginMarker: ".credentials.json",
			ReclaimPolicy: v1beta1.ReclaimRetain, HostPath: dir, HostUID: 1000,
		},
	}
}

// TestLoginIdentitiesListHost: the Identities page marks a host login
// identity with its folder; its login is read from the folder when `kuke
// serve` runs on kukeond's host, and is unknown otherwise (issue #1877).
func TestLoginIdentitiesListHost(t *testing.T) {
	dir := hostFolderWithLogin(t)
	for _, tc := range []struct {
		name string
		same bool
		want string
	}{
		{name: "same host", same: true, want: v1beta1.LoginStateLoggedIn},
		{name: "another host", same: false, want: v1beta1.LoginStateUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &hostLoginClient{loginClient: loginClient{connectorClient: *devScopes()}, sameHost: tc.same}
			c.volumes = map[string]v1beta1.VolumeDoc{"dev///host-claude": hostVolumeDoc(dir)}
			w := connectorRequest(t, hostLoginHandler(t, c), http.MethodGet, "/api/connectors/logins", "")
			if w.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", w.Code, w.Body)
			}
			if strings.Contains(w.Body.String(), "SECRET") {
				t.Fatalf("the list leaks the credential: %s", w.Body)
			}
			got := decodeBody[[]loginIdentityView](t, w)
			if len(got) != 1 || !got[0].Host || got[0].HostPath != dir || got[0].Login == nil ||
				got[0].Login.State != tc.want {
				t.Fatalf("identities = %+v, want the host identity %s", got, tc.want)
			}
		})
	}
}

// TestPickHostLoginIdentityForConfig: a host login identity is picked only
// for a Config whose role declares spec.hostIdentity.
func TestPickHostLoginIdentityForConfig(t *testing.T) {
	for _, tc := range []struct {
		name   string
		labels map[string]string
		want   int
	}{
		{
			name:   "role declares hostIdentity",
			labels: map[string]string{v1beta1.LabelRole: "dev", v1beta1.LabelHostIdentity: "true"}, want: http.StatusOK,
		},
		{
			name: "role without hostIdentity", labels: map[string]string{v1beta1.LabelRole: "dev"},
			want: http.StatusBadRequest,
		},
		{name: "no role", want: http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			own := v1beta1.VolumeRef{Name: "mine-state", Realm: "dev"}
			c := &hostLoginClient{loginClient: loginClient{connectorClient: *devScopes()}, sameHost: true}
			c.configs = []v1beta1.CellConfigDoc{{
				APIVersion: v1beta1.APIVersionV1Beta1, Kind: v1beta1.KindCellConfig,
				Metadata: v1beta1.CellConfigMetadata{Name: "mine", Realm: "dev", Labels: tc.labels},
				Spec: v1beta1.CellConfigSpec{
					Blueprint: v1beta1.CellConfigBlueprintRef{Name: "bp", Realm: "dev"},
					Values:    map[string]string{"STATE_VOLUME": own.Name, "STATE_VOLUME_REALM": own.Realm},
				},
				Status: &v1beta1.CellConfigStatus{Connectors: []v1beta1.ConnectorStatus{{
					Connector: "claude", Method: "manual", Delivery: v1beta1.ConnectorDeliveryStateVolume,
					State: v1beta1.ConnectorResolved, Volume: own.Name, VolumeRef: &own,
				}}},
			}}
			c.volumes = map[string]v1beta1.VolumeDoc{"dev///host-claude": hostVolumeDoc("/home/u/.claude")}
			w := connectorRequest(
				t,
				hostLoginHandler(t, c),
				http.MethodPost,
				"/api/configs/connector",
				`{"config":{"name":"mine","realm":"dev"},"connector":"claude","identity":{"name":"host-claude","realm":"dev"}}`,
			)
			if w.Code != tc.want {
				t.Fatalf("status=%d, want %d: %s", w.Code, tc.want, w.Body)
			}
			if tc.want != http.StatusOK && len(c.applied) != 0 {
				t.Errorf("a refused pick was applied")
			}
		})
	}
}
