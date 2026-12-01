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

package webserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// volumeClient is a daemon holding the Volumes in stored. It records the
// documents it is asked to create.
type volumeClient struct {
	kukeonv1.FakeClient

	stored    map[v1beta1.VolumeMetadata]bool
	getErr    error
	created   []v1beta1.VolumeDoc
	createErr error
}

func (c *volumeClient) Close() error { return nil }

func (c *volumeClient) GetVolume(
	_ context.Context, doc v1beta1.VolumeDoc,
) (kukeonv1.GetVolumeResult, error) {
	return kukeonv1.GetVolumeResult{Volume: doc, MetadataExists: c.stored[doc.Metadata]}, c.getErr
}

func (c *volumeClient) CreateVolume(
	_ context.Context, doc v1beta1.VolumeDoc,
) (kukeonv1.CreateVolumeResult, error) {
	c.created = append(c.created, doc)
	// A daemon error reaches the route over RPC, which keeps only the
	// sentinels errmap.go registers.
	return kukeonv1.CreateVolumeResult{Volume: doc, Created: true},
		kukeonv1.FromAPIError(kukeonv1.ToAPIError(c.createErr))
}

func TestCatalogVolumeCreate(t *testing.T) {
	for _, tc := range []struct {
		name, query, body string
		scope             [4]string
		policy            v1beta1.ReclaimPolicy
	}{
		{"realm", "?realm=r", `{"reclaimPolicy":"Delete"}`, [4]string{"r"}, v1beta1.ReclaimDelete},
		{"space", "?realm=r&space=s", `{"reclaimPolicy":"Retain"}`, [4]string{"r", "s"}, v1beta1.ReclaimRetain},
		{"stack, default policy", testDocumentQuery, `{}`, [4]string{"r", "s", "t"}, v1beta1.ReclaimDelete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The same name in another scope is another Volume.
			c := &volumeClient{stored: map[v1beta1.VolumeMetadata]bool{{Name: "my.data", Realm: "other"}: true}}
			w := serveDocument(t, c, http.MethodPost, "volumes/my.data"+tc.query, tc.body)
			var got volumeCreateResult
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s err=%v", w.Code, w.Body, err)
			}
			want := volumeCreateResult{
				Name: "my.data", Scope: tc.scope, ReclaimPolicy: tc.policy, Action: secretActionCreated,
			}
			if got != want {
				t.Fatalf("result = %+v, want %+v", got, want)
			}
			doc := v1beta1.VolumeDoc{
				APIVersion: v1beta1.APIVersionV1Beta1,
				Kind:       v1beta1.KindVolume,
				Metadata: v1beta1.VolumeMetadata{
					Name: "my.data", Realm: tc.scope[0], Space: tc.scope[1], Stack: tc.scope[2],
				},
				Spec: v1beta1.VolumeSpec{ReclaimPolicy: tc.policy},
			}
			if !reflect.DeepEqual(c.created, []v1beta1.VolumeDoc{doc}) {
				t.Fatalf("created = %+v, want %+v", c.created, doc)
			}
		})
	}
}

func TestCatalogVolumeCreateRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, path, body string
		status           int
		code             string
	}{
		{"a stored name", "data?realm=r&space=s", `{}`, http.StatusConflict, "already_exists"},
		{"no realm", "data", `{}`, http.StatusBadRequest, codeInvalidRequest},
		{"a scope gap", "data?realm=r&stack=t", `{}`, http.StatusBadRequest, codeInvalidRequest},
		{"a cell scope", "data" + testDocumentQuery + "&cell=c", `{}`, http.StatusBadRequest, codeInvalidRequest},
		{"an unsafe scope", "data?realm=..%2Fr", `{}`, http.StatusBadRequest, codeInvalidRequest},
		{"an unsafe name", "..%2Fdata?realm=r", `{}`, http.StatusBadRequest, codeInvalidRequest},
		{"a padded name", "%20data?realm=r&space=s", `{}`, http.StatusBadRequest, codeInvalidRequest},
		{"an upper-case name", "Data?realm=r", `{}`, http.StatusBadRequest, codeInvalidRequest},
		{"an unknown policy", "new?realm=r", `{"reclaimPolicy":"Keep"}`, http.StatusBadRequest, codeInvalidRequest},
		{"a connector", "new?realm=r", `{"connector":"claude"}`, http.StatusBadRequest, codeInvalidRequest},
		{"a method", "new?realm=r", `{"method":"manual"}`, http.StatusBadRequest, codeInvalidRequest},
		{"no body", "new?realm=r", "", http.StatusBadRequest, codeInvalidRequest},
		{"two bodies", "new?realm=r", "{}{}", http.StatusBadRequest, codeInvalidRequest},
		{
			"a large body", "new?realm=r", strings.Repeat(" ", maxCatalogVolumeBody) + "{}",
			http.StatusBadRequest, codeInvalidRequest,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &volumeClient{stored: map[v1beta1.VolumeMetadata]bool{{Name: "data", Realm: "r", Space: "s"}: true}}
			w := serveDocument(t, c, http.MethodPost, "volumes/"+tc.path, tc.body)
			wantAPIError(t, w, tc.status, tc.code)
			if len(c.created) != 0 {
				t.Fatalf("created = %+v", c.created)
			}
		})
	}
	t.Run("a failed read is not a free name", func(t *testing.T) {
		c := &volumeClient{getErr: errors.New("connection lost")}
		w := serveDocument(t, c, http.MethodPost, "volumes/data?realm=r", `{}`)
		wantAPIError(t, w, http.StatusServiceUnavailable, codeUnavailable)
		if len(c.created) != 0 {
			t.Fatalf("created = %+v", c.created)
		}
	})
	t.Run("a scope that does not exist", func(t *testing.T) {
		c := &volumeClient{createErr: fmt.Errorf("%w: realm %q", errdefs.ErrVolumeScopeNotFound, "r")}
		w := serveDocument(t, c, http.MethodPost, "volumes/data?realm=r", `{}`)
		if message := wantAPIError(t, w, http.StatusNotFound, "not_found"); message != c.createErr.Error() {
			t.Fatalf("message = %q, want %q", message, c.createErr)
		}
	})
}

func TestCatalogVolumeCreateProtections(t *testing.T) {
	const path = "volumes/data?realm=r"
	c := &volumeClient{}
	w := serveDocument(t, c, http.MethodPost, path, `{}`, func(r *http.Request) {
		r.Header.Set("Origin", "http://evil.example")
	})
	if w.Code != http.StatusForbidden {
		t.Fatalf("foreign Origin = %d", w.Code)
	}
	w = serveDocument(t, c, http.MethodPost, path, `{}`, func(r *http.Request) {
		r.Header.Set("Content-Type", "text/plain")
	})
	wantAPIError(t, w, http.StatusBadRequest, codeInvalidRequest)
	f := newAuthFixture(t, "http://localhost:5129")
	if resp := f.do(
		f.handler, http.MethodPost, "/api/catalog/"+path, `{}`, nil,
	); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("without a session = %d", resp.StatusCode)
	}
	if len(c.created) != 0 {
		t.Fatalf("created = %+v", c.created)
	}
}
