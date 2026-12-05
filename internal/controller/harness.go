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

package controller

import (
	"fmt"

	"github.com/eminwux/kukeon/internal/apply/parser"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// ApplyHarnesses writes harness Blueprints (issue #1731): the documents `kuke
// team init` and `kuke harness update` render, each a CellBlueprint with an
// origin. Any other document refuses the whole call before anything is
// written. It holds the team lock, so no team apply composes against a
// harness Blueprint while it changes.
func (b *Exec) ApplyHarnesses(docs []parser.Document) (ApplyResult, error) {
	for _, doc := range docs {
		if doc.Kind != v1beta1.KindCellBlueprint || doc.CellBlueprintDoc == nil ||
			doc.CellBlueprintDoc.Metadata.Origin == nil {
			return ApplyResult{}, fmt.Errorf(
				"%w: document %d: a harness write carries only CellBlueprints with metadata.origin",
				errdefs.ErrHarnessBlueprint, doc.Index)
		}
	}
	release, err := b.runner.LockTeams()
	if err != nil {
		return ApplyResult{}, err
	}
	defer release()
	return b.applyDocuments(docs, "", TeamApply{harnesses: true})
}
