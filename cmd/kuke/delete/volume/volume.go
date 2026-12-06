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

package volume

import (
	"github.com/eminwux/kukeon/cmd/config"
	"github.com/eminwux/kukeon/cmd/kuke/internal/scopedverb"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/cobra"
)

// NewVolumeCmd builds `kuke delete volume <name>` (issue #1236). It removes the
// daemon-provisioned directory for a single named, scoped Volume. The volume is
// identified by its name plus its binding scope (--realm/--space/--stack). A
// Volume is never cell-scoped, so there is no --cell flag. There is no
// live-mount refusal gate in this step: the container-side mount kind that
// would reference a Volume lands in step 4 (#1016), where the delete gate
// against a live mount is exercised.
func NewVolumeCmd() *cobra.Command {
	return scopedverb.New(scopedverb.Kind{
		Verb:    scopedverb.Delete,
		Name:    "volume",
		Aliases: []string{"vol"},
		Short:   "Delete a kind: Volume",
		Scope: []*config.Var{
			&config.KUKE_DELETE_VOLUME_REALM, &config.KUKE_DELETE_VOLUME_SPACE, &config.KUKE_DELETE_VOLUME_STACK,
		},
		Bound:     true,
		ValidArgs: config.CompleteVolumeNames,
		Run: func(cmd *cobra.Command, client kukeonv1.Client, req scopedverb.Request) error {
			doc := v1beta1.VolumeDoc{
				APIVersion: v1beta1.APIVersionV1Beta1,
				Kind:       v1beta1.KindVolume,
				Metadata: v1beta1.VolumeMetadata{
					Name:  req.Name,
					Realm: req.Realm,
					Space: req.Space,
					Stack: req.Stack,
				},
			}
			result, err := client.DeleteVolume(cmd.Context(), doc)
			if err != nil {
				return err
			}

			volumeName := req.Name
			if result.Volume.Metadata.Name != "" {
				volumeName = result.Volume.Metadata.Name
			}
			cmd.Printf("Deleted volume %q\n", volumeName)
			return nil
		},
	})
}
