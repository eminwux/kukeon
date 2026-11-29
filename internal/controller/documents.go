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

package controller

import (
	"sort"

	"github.com/eminwux/kukeon/internal/apply/parser"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// Hierarchy ranks, including the two Secret slots. A Secret targets a scope
// (realm/space/stack/cell) that must exist before it, and a Cell or Container
// references Secrets through
// `containers[].secrets[].secretRef` and `git.credentials[].secretRef` /
// `git.signing.secretRef`, which must resolve when the container is created
// (issue #1831). So a realm/space/stack-scoped Secret sorts after Stack and
// before Cell, and a cell-scoped Secret (`metadata.cell`) sorts after its Cell
// and before Container.
const (
	realmOrder = iota + 1
	spaceOrder
	stackOrder
	scopeSecretOrder
	cellOrder
	cellSecretOrder
	containerOrder
)

// SortDocumentsByKind sorts documents by kind order.
// If reverse is true, sorts in reverse dependency order (Container → Cell → Stack → Space → Realm).
// If reverse is false, sorts in dependency order (Realm → Space → Stack → Cell → Container).
// Secrets sort by scope depth: realm/space/stack-scoped Secrets between Stack
// and Cell, cell-scoped Secrets between Cell and Container.
// Within the same rank, documents are sorted by their original index.
func SortDocumentsByKind(docs []parser.Document, reverse bool) []parser.Document {
	// Create a copy to avoid modifying the original
	sorted := make([]parser.Document, len(docs))
	copy(sorted, docs)

	// Define kind order. A Secret's rank comes from its scope (see
	// scopeSecretOrder / cellSecretOrder), not from this map.
	kindOrder := map[v1beta1.Kind]int{
		v1beta1.KindRealm:     realmOrder,
		v1beta1.KindSpace:     spaceOrder,
		v1beta1.KindStack:     stackOrder,
		v1beta1.KindCell:      cellOrder,
		v1beta1.KindContainer: containerOrder,
	}
	// next is the first rank past every kind ranked so far; each kind below
	// takes it and advances it, so inserting a kind above keeps them correct.
	next := containerOrder + 1
	take := func(kind v1beta1.Kind) {
		kindOrder[kind] = next
		next++
	}
	// CellBlueprints target an existing scope (realm/space/stack)
	// rather than creating one, so they sort after the hierarchy kinds: any
	// scope bundled in the same apply file is materialized before a blueprint
	// that targets it (reconcile rejects a blueprint whose scope does not yet
	// exist).
	take(v1beta1.KindCellBlueprint)
	// CellConfigs reference a CellBlueprint and validate their slot fills
	// against it at reconcile time, so they sort after CellBlueprints: a
	// blueprint bundled in the same apply file is written before a config that
	// references it (reconcile rejects a config whose blueprint does not yet
	// exist).
	take(v1beta1.KindCellConfig)
	// Volumes, like CellBlueprints, target an existing scope
	// (realm/space/stack) rather than creating one, so they sort after the
	// hierarchy kinds: any scope bundled in the same apply file is materialized
	// before a volume that targets it (reconcile rejects a volume whose scope
	// does not yet exist).
	take(v1beta1.KindVolume)
	// HealthReports reference nothing else in an apply file; they sort last.
	take(v1beta1.KindHealthReport)
	// Sources (issue #1643) target an existing realm and reference nothing;
	// a team apply carries the ones its declaration defines, which sort
	// before the TeamDefaults and Team that name them.
	take(v1beta1.KindSource)
	// TeamDefaults target an existing realm and reference nothing kukeond
	// stores, so they sort with the other scope-targeting kinds.
	take(v1beta1.KindTeamDefaults)
	// A Team sorts after every kind composed from it (issue #1618): kukeond
	// stores it only once all of them applied.
	take(v1beta1.KindTeam)

	rank := func(doc parser.Document) int {
		if doc.Kind != v1beta1.KindSecret {
			return kindOrder[doc.Kind]
		}
		if doc.SecretDoc != nil && doc.SecretDoc.Metadata.Cell != "" {
			return cellSecretOrder
		}
		return scopeSecretOrder
	}

	// Sort by rank, then by original index
	sort.Slice(sorted, func(i, j int) bool {
		orderI := rank(sorted[i])
		orderJ := rank(sorted[j])
		if orderI != orderJ {
			if reverse {
				return orderI > orderJ // Descending order for reverse
			}
			return orderI < orderJ // Ascending order for forward
		}
		return sorted[i].Index < sorted[j].Index
	})

	return sorted
}
