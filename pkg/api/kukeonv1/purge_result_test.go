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
	"reflect"
	"slices"
	"testing"

	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

// purgeStatusFields lists a purge result's fields as "Name Type", leaving out
// the per-kind document field (Realm, Space or Stack).
func purgeStatusFields(t *testing.T, v any, docField string) []string {
	t.Helper()
	typ := reflect.TypeOf(v)
	if _, ok := typ.FieldByName(docField); !ok {
		t.Fatalf("%s has no %s document field", typ.Name(), docField)
	}
	var fields []string
	for f := range typ.Fields() {
		if f.Name == docField {
			continue
		}
		fields = append(fields, f.Name+" "+f.Type.String())
	}
	return fields
}

// TestPurgeResultsShareStatusFields checks that the realm, space and stack
// purge results report the same status fields, in the same order, so a
// client reads every scope's purge outcome the same way.
func TestPurgeResultsShareStatusFields(t *testing.T) {
	realm := purgeStatusFields(t, kukeonv1.PurgeRealmResult{}, "Realm")
	space := purgeStatusFields(t, kukeonv1.PurgeSpaceResult{}, "Space")
	stack := purgeStatusFields(t, kukeonv1.PurgeStackResult{}, "Stack")

	if !slices.Equal(realm, space) {
		t.Errorf("PurgeRealmResult and PurgeSpaceResult status fields differ:\nrealm: %v\nspace: %v", realm, space)
	}
	if !slices.Equal(space, stack) {
		t.Errorf("PurgeSpaceResult and PurgeStackResult status fields differ:\nspace: %v\nstack: %v", space, stack)
	}
}
