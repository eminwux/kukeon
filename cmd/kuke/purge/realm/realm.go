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

package realm

import (
	"github.com/eminwux/kukeon/cmd/config"
	"github.com/eminwux/kukeon/cmd/kuke/internal/scopedverb"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/cobra"
)

func NewRealmCmd() *cobra.Command {
	return scopedverb.New(scopedverb.Kind{
		Verb:      scopedverb.Purge,
		Name:      "realm",
		Aliases:   []string{"r"},
		Short:     "Purge a realm with comprehensive cleanup",
		ValidArgs: config.CompleteRealmNames,
		Run: func(cmd *cobra.Command, client kukeonv1.Client, req scopedverb.Request) error {
			doc := v1beta1.RealmDoc{
				Metadata: v1beta1.RealmMetadata{Name: req.Name},
			}
			result, err := client.PurgeRealm(cmd.Context(), doc, req.Force, req.Cascade)
			if err != nil {
				return err
			}

			realmName := result.Realm.Metadata.Name
			if realmName == "" {
				realmName = req.Name
			}

			cmd.Printf("Purged realm %q\n", realmName)
			if len(result.Purged) > 0 {
				cmd.Printf("Additional resources purged: %v\n", result.Purged)
			}
			return nil
		},
	})
}
