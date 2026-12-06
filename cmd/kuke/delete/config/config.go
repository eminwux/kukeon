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

package config

import (
	"github.com/eminwux/kukeon/cmd/config"
	"github.com/eminwux/kukeon/cmd/kuke/internal/scopedverb"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/cobra"
)

// NewConfigCmd builds `kuke delete config <name>` (issue #644). It removes the
// daemon-stored document for a single named, scoped CellConfig. The config is
// identified by its name plus its binding scope (--realm/--space/--stack). A
// Config is never cell-scoped, so there is no --cell flag.
//
// Deleting a Config does NOT delete the cell it materialized (that is
// `kuke delete cell`). When a live cell still carries the back-reference label
// to this config the command emits a one-line notice — never a refusal —
// pointing the operator at `kuke delete cell <name>`.
func NewConfigCmd() *cobra.Command {
	return scopedverb.New(scopedverb.Kind{
		Verb:    scopedverb.Delete,
		Name:    "config",
		Aliases: []string{"cfg"},
		Short:   "Delete a kind: CellConfig",
		Scope: []*config.Var{
			&config.KUKE_DELETE_CONFIG_REALM, &config.KUKE_DELETE_CONFIG_SPACE, &config.KUKE_DELETE_CONFIG_STACK,
		},
		Bound:     true,
		ValidArgs: config.CompleteConfigNames,
		Run: func(cmd *cobra.Command, client kukeonv1.Client, req scopedverb.Request) error {
			doc := v1beta1.CellConfigDoc{
				APIVersion: v1beta1.APIVersionV1Beta1,
				Kind:       v1beta1.KindCellConfig,
				Metadata: v1beta1.CellConfigMetadata{
					Name:  req.Name,
					Realm: req.Realm,
					Space: req.Space,
					Stack: req.Stack,
				},
			}
			result, err := client.DeleteConfig(cmd.Context(), doc)
			if err != nil {
				return err
			}

			configName := req.Name
			if result.Config.Metadata.Name != "" {
				configName = result.Config.Metadata.Name
			}
			cmd.Printf("Deleted config %q\n", configName)
			for _, cell := range result.BackRefCells {
				cmd.Printf(
					"Note: cell %q was materialized from this config and was not deleted; "+
						"run 'kuke delete cell %s' to remove it.\n",
					cell, req.Name,
				)
			}
			return nil
		},
	})
}
