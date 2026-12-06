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

package cell

import (
	"github.com/eminwux/kukeon/cmd/config"
	"github.com/eminwux/kukeon/cmd/kuke/internal/scopedverb"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/cobra"
)

func NewCellCmd() *cobra.Command {
	return scopedverb.New(scopedverb.Kind{
		Verb:    scopedverb.Delete,
		Name:    "cell",
		Aliases: []string{"ce"},
		Short:   "Delete a cell",
		Scope: []*config.Var{
			&config.KUKE_DELETE_CELL_REALM, &config.KUKE_DELETE_CELL_SPACE, &config.KUKE_DELETE_CELL_STACK,
		},
		ValidArgs: config.CompleteCellNames,
		Run: func(cmd *cobra.Command, client kukeonv1.Client, req scopedverb.Request) error {
			doc := v1beta1.CellDoc{
				Metadata: v1beta1.CellMetadata{Name: req.Name},
				Spec: v1beta1.CellSpec{
					RealmID: req.Realm,
					SpaceID: req.Space,
					StackID: req.Stack,
				},
			}
			result, err := client.DeleteCell(cmd.Context(), doc)
			if err != nil {
				return err
			}

			cellName := result.Cell.Metadata.Name
			if cellName == "" {
				cellName = req.Name
			}
			stackName := result.Cell.Spec.StackID
			if stackName == "" {
				stackName = req.Stack
			}
			cmd.Printf("Deleted cell %q from stack %q\n", cellName, stackName)
			return nil
		},
	})
}
