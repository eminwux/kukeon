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

package controller_test

import (
	"reflect"
	"testing"

	"github.com/eminwux/kukeon/internal/apply/parser"
	"github.com/eminwux/kukeon/internal/controller"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

func secretDoc(index int, name string, meta v1beta1.SecretMetadata) parser.Document {
	meta.Name = name
	return parser.Document{
		Index:     index,
		Kind:      v1beta1.KindSecret,
		SecretDoc: &v1beta1.SecretDoc{Kind: v1beta1.KindSecret, Metadata: meta},
	}
}

func kindDoc(index int, kind v1beta1.Kind) parser.Document {
	return parser.Document{Index: index, Kind: kind}
}

func sortedIndexes(docs []parser.Document) []int {
	out := make([]int, len(docs))
	for i, d := range docs {
		out[i] = d.Index
	}
	return out
}

// TestSortDocumentsByKind_SecretBeforeReferencingCell pins issue #1831: a
// Secret listed in the same file as the Cell that references it is applied
// before that Cell, whichever comes first in the file.
func TestSortDocumentsByKind_SecretBeforeReferencingCell(t *testing.T) {
	for _, tc := range []struct {
		name string
		docs []parser.Document
		want []int
	}{
		{
			name: "secret listed first",
			docs: []parser.Document{
				secretDoc(0, "smoke-token", v1beta1.SecretMetadata{Realm: "default"}),
				kindDoc(1, v1beta1.KindCell),
			},
			want: []int{0, 1},
		},
		{
			name: "secret listed after the cell",
			docs: []parser.Document{
				kindDoc(0, v1beta1.KindCell),
				secretDoc(1, "smoke-token", v1beta1.SecretMetadata{Realm: "default"}),
			},
			want: []int{1, 0},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := sortedIndexes(controller.SortDocumentsByKind(tc.docs, false))
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("order = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestSortDocumentsByKind_SecretRankByScope checks the full hierarchy: a
// realm/space/stack-scoped Secret lands after the scope kinds and before Cell;
// a cell-scoped Secret lands after Cell and before Container. Reverse order is
// the exact mirror.
func TestSortDocumentsByKind_SecretRankByScope(t *testing.T) {
	docs := []parser.Document{
		kindDoc(0, v1beta1.KindContainer),
		secretDoc(1, "cell-secret", v1beta1.SecretMetadata{
			Realm: "default", Space: "smk", Stack: "smk", Cell: "smoke",
		}),
		kindDoc(2, v1beta1.KindCell),
		secretDoc(3, "stack-secret", v1beta1.SecretMetadata{Realm: "default", Space: "smk", Stack: "smk"}),
		kindDoc(4, v1beta1.KindStack),
		secretDoc(5, "realm-secret", v1beta1.SecretMetadata{Realm: "default"}),
		kindDoc(6, v1beta1.KindSpace),
		kindDoc(7, v1beta1.KindRealm),
		kindDoc(8, v1beta1.KindVolume),
	}

	// Realm, Space, Stack, scope Secrets (file order), Cell, cell Secret,
	// Container, then the kinds ranked past Container.
	want := []int{7, 6, 4, 3, 5, 2, 1, 0, 8}
	if got := sortedIndexes(controller.SortDocumentsByKind(docs, false)); !reflect.DeepEqual(got, want) {
		t.Fatalf("forward order = %v, want %v", got, want)
	}

	// Within one rank the original index still breaks ties, so the two
	// scope Secrets keep file order in reverse too.
	wantReverse := []int{8, 0, 1, 2, 3, 5, 4, 6, 7}
	if got := sortedIndexes(controller.SortDocumentsByKind(docs, true)); !reflect.DeepEqual(got, wantReverse) {
		t.Fatalf("reverse order = %v, want %v", got, wantReverse)
	}
}
