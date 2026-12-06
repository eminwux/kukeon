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

package space

import (
	"github.com/eminwux/kukeon/cmd/config"
	"github.com/eminwux/kukeon/cmd/kuke/internal/scopedverb"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/cobra"
)

func NewSpaceCmd() *cobra.Command {
	return scopedverb.New(scopedverb.Kind{
		Verb:      scopedverb.Purge,
		Name:      "space",
		Aliases:   []string{"sp"},
		Short:     "Purge a space with comprehensive cleanup",
		Scope:     []*config.Var{&config.KUKE_PURGE_SPACE_REALM},
		ValidArgs: config.CompleteSpaceNames,
		Run: func(cmd *cobra.Command, client kukeonv1.Client, req scopedverb.Request) error {
			doc := v1beta1.SpaceDoc{
				Metadata: v1beta1.SpaceMetadata{Name: req.Name},
				Spec:     v1beta1.SpaceSpec{RealmID: req.Realm},
			}
			result, err := client.PurgeSpace(cmd.Context(), doc, req.Force, req.Cascade)
			if err != nil {
				return err
			}

			spaceName := result.Space.Metadata.Name
			if spaceName == "" {
				spaceName = req.Name
			}
			realmName := result.Space.Spec.RealmID
			if realmName == "" {
				realmName = req.Realm
			}

			cmd.Printf("Purged space %q from realm %q\n", spaceName, realmName)
			cmd.Printf(
				"Deleted resources -> metadata:%t cgroup:%t cni:%t\n",
				result.MetadataDeleted,
				result.CgroupDeleted,
				result.CNINetworkDeleted,
			)
			if len(result.Purged) > 0 {
				cmd.Printf("Additional resources purged: %v\n", result.Purged)
			}
			return nil
		},
	})
}
