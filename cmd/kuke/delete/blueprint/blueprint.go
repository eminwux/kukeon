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

package blueprint

import (
	"github.com/eminwux/kukeon/cmd/config"
	"github.com/eminwux/kukeon/cmd/kuke/internal/scopedverb"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/cobra"
)

// NewBlueprintCmd builds `kuke delete blueprint <name>` (issue #643). It removes
// the daemon-stored document for a single named, scoped CellBlueprint. The
// blueprint is identified by its name plus its binding scope
// (--realm/--space/--stack). A Blueprint is never cell-scoped, so there is no
// --cell flag. Unlike `kuke delete secret` there is no live-reference gate:
// cells materialized from a blueprint are independent copies (#620).
func NewBlueprintCmd() *cobra.Command {
	return scopedverb.New(scopedverb.Kind{
		Verb:    scopedverb.Delete,
		Name:    "blueprint",
		Aliases: []string{"bp"},
		Short:   "Delete a kind: CellBlueprint",
		Scope: []*config.Var{
			&config.KUKE_DELETE_BLUEPRINT_REALM, &config.KUKE_DELETE_BLUEPRINT_SPACE, &config.KUKE_DELETE_BLUEPRINT_STACK,
		},
		Bound:     true,
		ValidArgs: config.CompleteBlueprintNames,
		Run: func(cmd *cobra.Command, client kukeonv1.Client, req scopedverb.Request) error {
			doc := v1beta1.CellBlueprintDoc{
				APIVersion: v1beta1.APIVersionV1Beta1,
				Kind:       v1beta1.KindCellBlueprint,
				Metadata: v1beta1.CellBlueprintMetadata{
					Name:  req.Name,
					Realm: req.Realm,
					Space: req.Space,
					Stack: req.Stack,
				},
			}
			result, err := client.DeleteBlueprint(cmd.Context(), doc)
			if err != nil {
				return err
			}

			blueprintName := req.Name
			if result.Blueprint.Metadata.Name != "" {
				blueprintName = result.Blueprint.Metadata.Name
			}
			cmd.Printf("Deleted blueprint %q\n", blueprintName)
			return nil
		},
	})
}
