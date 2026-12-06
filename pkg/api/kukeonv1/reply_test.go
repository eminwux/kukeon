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

package kukeonv1_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// legacyReply is the shape every XxxReply struct had before they became
// aliases of kukeonv1.Reply: Result first, then Err, no JSON tags. A kuke or
// kukeond built before the change encodes and decodes exactly this.
type legacyReply[T any] struct {
	Result T
	Err    *kukeonv1.APIError
}

// TestReplyWireCompatible checks that the generic envelope encodes to the
// same bytes as the per-method structs it replaced, and that each side
// decodes the other's bytes, so kuke and kukeond of either build interoperate.
func TestReplyWireCompatible(t *testing.T) {
	apiErr := &kukeonv1.APIError{Kind: "CellNotFound", Message: "cell \"web\" not found"}
	when := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

	cases := []struct {
		name string
		old  any
		new  any
	}{
		{
			name: "CreateRealmReply",
			old: legacyReply[kukeonv1.CreateRealmResult]{Result: kukeonv1.CreateRealmResult{
				Realm: v1beta1.RealmDoc{Metadata: v1beta1.RealmMetadata{Name: "default"}}, Created: true,
			}},
			new: kukeonv1.CreateRealmReply{Result: kukeonv1.CreateRealmResult{
				Realm: v1beta1.RealmDoc{Metadata: v1beta1.RealmMetadata{Name: "default"}}, Created: true,
			}},
		},
		{
			name: "GetCellReply with error",
			old:  legacyReply[kukeonv1.GetCellResult]{Err: apiErr},
			new:  kukeonv1.GetCellReply{Err: apiErr},
		},
		{
			name: "PurgeStackReply",
			old: legacyReply[kukeonv1.PurgeStackResult]{Result: kukeonv1.PurgeStackResult{
				Purged: []string{"cells"},
			}},
			new: kukeonv1.PurgeStackReply{Result: kukeonv1.PurgeStackResult{Purged: []string{"cells"}}},
		},
		{
			name: "CreateCellFromConfigReply",
			old:  legacyReply[kukeonv1.CreateCellFromConfigResult]{Err: apiErr},
			new:  kukeonv1.CreateCellFromConfigReply{Err: apiErr},
		},
		{
			name: "ListHealthReportsReply",
			old: legacyReply[[]kukeonv1.HealthReportSummary]{Result: []kukeonv1.HealthReportSummary{
				{ID: "r1", CreatedAt: when, Summary: "ok"},
			}},
			new: kukeonv1.ListHealthReportsReply{Result: []kukeonv1.HealthReportSummary{
				{ID: "r1", CreatedAt: when, Summary: "ok"},
			}},
		},
		{
			name: "ReadContainerLogReply",
			old: legacyReply[kukeonv1.ContainerLogResult]{Result: kukeonv1.ContainerLogResult{
				Stream: kukeonv1.ContainerLogStreamTerminal,
			}},
			new: kukeonv1.ReadContainerLogReply{Result: kukeonv1.ContainerLogResult{
				Stream: kukeonv1.ContainerLogStreamTerminal,
			}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			oldBytes, err := json.Marshal(tc.old)
			if err != nil {
				t.Fatalf("marshal legacy: %v", err)
			}
			newBytes, err := json.Marshal(tc.new)
			if err != nil {
				t.Fatalf("marshal generic: %v", err)
			}
			if !bytes.Equal(oldBytes, newBytes) {
				t.Fatalf("wire shape changed:\nlegacy:  %s\ngeneric: %s", oldBytes, newBytes)
			}

			// Each side decodes the other's bytes back to its own value.
			decodedNew := reflect.New(reflect.TypeOf(tc.new))
			if err = json.Unmarshal(oldBytes, decodedNew.Interface()); err != nil {
				t.Fatalf("generic decode of legacy bytes: %v", err)
			}
			if !reflect.DeepEqual(decodedNew.Elem().Interface(), roundTrip(t, tc.new)) {
				t.Fatalf("generic decode of legacy bytes = %+v, want %+v", decodedNew.Elem().Interface(), tc.new)
			}
			decodedOld := reflect.New(reflect.TypeOf(tc.old))
			if err = json.Unmarshal(newBytes, decodedOld.Interface()); err != nil {
				t.Fatalf("legacy decode of generic bytes: %v", err)
			}
			if !reflect.DeepEqual(decodedOld.Elem().Interface(), roundTrip(t, tc.old)) {
				t.Fatalf("legacy decode of generic bytes = %+v, want %+v", decodedOld.Elem().Interface(), tc.old)
			}
		})
	}
}

// roundTrip returns v after one JSON encode and decode, the form a decoded
// reply is compared against (time zones and nil-vs-empty normalized).
func roundTrip(t *testing.T, v any) any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	out := reflect.New(reflect.TypeOf(v))
	if err = json.Unmarshal(raw, out.Interface()); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out.Elem().Interface()
}
