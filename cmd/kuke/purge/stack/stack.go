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

package stack

import (
	"github.com/eminwux/kukeon/cmd/config"
	"github.com/eminwux/kukeon/cmd/kuke/internal/scopedverb"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/cobra"
)

func NewStackCmd() *cobra.Command {
	return scopedverb.New(scopedverb.Kind{
		Verb:      scopedverb.Purge,
		Name:      "stack",
		Aliases:   []string{"st"},
		Short:     "Purge a stack with comprehensive cleanup",
		Scope:     []*config.Var{&config.KUKE_PURGE_STACK_REALM, &config.KUKE_PURGE_STACK_SPACE},
		ValidArgs: config.CompleteStackNames,
		Run: func(cmd *cobra.Command, client kukeonv1.Client, req scopedverb.Request) error {
			doc := v1beta1.StackDoc{
				Metadata: v1beta1.StackMetadata{Name: req.Name},
				Spec: v1beta1.StackSpec{
					RealmID: req.Realm,
					SpaceID: req.Space,
				},
			}
			result, err := client.PurgeStack(cmd.Context(), doc, req.Force, req.Cascade)
			if err != nil {
				return err
			}

			stackName := result.Stack.Metadata.Name
			if stackName == "" {
				stackName = req.Name
			}
			spaceName := result.Stack.Spec.SpaceID
			if spaceName == "" {
				spaceName = req.Space
			}

			cmd.Printf("Purged stack %q from space %q\n", stackName, spaceName)
			if len(result.Purged) > 0 {
				cmd.Printf("Additional resources purged: %v\n", result.Purged)
			}
			return nil
		},
	})
}
