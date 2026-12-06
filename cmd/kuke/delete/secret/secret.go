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

package secret

import (
	"github.com/eminwux/kukeon/cmd/config"
	"github.com/eminwux/kukeon/cmd/kuke/internal/scopedverb"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/cobra"
)

// deleteGuardNote documents the live-reference safety gate wired in phase 3c
// (issue #623): the verb refuses to delete a Secret while any cell's container
// still references it via secretRef, naming the referencing cells so the
// operator can detach or delete them first.
const deleteGuardNote = "Deletion is refused while a cell's container references the secret via " +
	"secretRef; the error lists the referencing cells so they can be detached or deleted first."

// NewSecretCmd builds `kuke delete secret <name>` (issue #622). It removes the
// daemon-stored bytes file for a single named, scoped Secret. The secret is
// identified by its name plus its binding scope (--realm/--space/--stack/--cell).
func NewSecretCmd() *cobra.Command {
	return scopedverb.New(scopedverb.Kind{
		Verb:    scopedverb.Delete,
		Name:    "secret",
		Aliases: []string{"sec"},
		Short:   "Delete a kind: Secret",
		Long:    "Delete a kind: Secret's daemon-stored bytes.\n\n" + deleteGuardNote,
		Scope: []*config.Var{
			&config.KUKE_DELETE_SECRET_REALM, &config.KUKE_DELETE_SECRET_SPACE,
			&config.KUKE_DELETE_SECRET_STACK, &config.KUKE_DELETE_SECRET_CELL,
		},
		Bound:     true,
		ValidArgs: config.CompleteSecretNames,
		Run: func(cmd *cobra.Command, client kukeonv1.Client, req scopedverb.Request) error {
			doc := v1beta1.SecretDoc{
				APIVersion: v1beta1.APIVersionV1Beta1,
				Kind:       v1beta1.KindSecret,
				Metadata: v1beta1.SecretMetadata{
					Name:  req.Name,
					Realm: req.Realm,
					Space: req.Space,
					Stack: req.Stack,
					Cell:  req.Cell,
				},
			}
			result, err := client.DeleteSecret(cmd.Context(), doc)
			if err != nil {
				return err
			}

			secretName := req.Name
			if result.Secret.Metadata.Name != "" {
				secretName = result.Secret.Metadata.Name
			}
			cmd.Printf("Deleted secret %q\n", secretName)
			return nil
		},
	})
}
