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
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/eminwux/kukeon/cmd/config"
	"github.com/eminwux/kukeon/cmd/kuke/get/shared"
	kukeshared "github.com/eminwux/kukeon/cmd/kuke/shared"
	"github.com/eminwux/kukeon/internal/errdefs"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func NewSpaceCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:           "space [name]",
		Aliases:       []string{"spaces", "sp"},
		Short:         "Get or list space information",
		Args:          cobra.MaximumNArgs(1),
		SilenceUsage:  true,
		SilenceErrors: false,
		RunE: func(cmd *cobra.Command, args []string) error {
			outputFormat, err := shared.ParseOutputFormat(cmd)
			if err != nil {
				return err
			}

			selector, err := shared.ParseLabelSelectorFlag(cmd)
			if err != nil {
				return err
			}

			realm := shared.ExplicitFlag(cmd, "realm", config.KUKE_GET_SPACE_REALM.ViperKey)

			var name string
			if len(args) > 0 {
				name = strings.TrimSpace(args[0])
			} else {
				name = strings.TrimSpace(viper.GetString(config.KUKE_GET_SPACE_NAME.ViperKey))
			}

			if name != "" && !selector.Empty() {
				return errdefs.ErrSelectorWithName
			}

			client, err := kukeshared.ResolveClient(cmd, kukeshared.Promotable)
			if err != nil {
				return err
			}
			defer func() { _ = client.Close() }()

			if name != "" {
				if realm == "" {
					realm = strings.TrimSpace(config.KUKE_GET_SPACE_REALM.ValueOrDefault())
				}
				if realm == "" {
					return fmt.Errorf("%w (--realm)", errdefs.ErrRealmNameRequired)
				}
				doc := v1beta1.SpaceDoc{
					Metadata: v1beta1.SpaceMetadata{Name: name},
					Spec:     v1beta1.SpaceSpec{RealmID: realm},
				}
				result, err := client.GetSpace(cmd.Context(), doc)
				if err != nil {
					if errors.Is(err, errdefs.ErrSpaceNotFound) {
						return fmt.Errorf("space %q not found in realm %q", name, realm)
					}
					return err
				}
				if !result.MetadataExists {
					return fmt.Errorf("space %q not found in realm %q", name, realm)
				}
				return shared.RenderOne(cmd, outputFormat, &result.Space, spaceColumns())
			}

			spaces, err := client.ListSpaces(cmd.Context(), realm)
			if err != nil {
				return err
			}
			spaces = filterSpacesBySelector(spaces, selector)
			return shared.Render(cmd, outputFormat, spaces, spaceColumns())
		},
	}

	cmd.Flags().String("realm", "", "Filter spaces by realm name")
	_ = viper.BindPFlag(config.KUKE_GET_SPACE_REALM.ViperKey, cmd.Flags().Lookup("realm"))

	cmd.Flags().
		StringP("output", "o", "", "Output format (yaml, json, table, wide). Default: table for list, table for single resource")
	_ = viper.BindPFlag(config.KUKE_GET_OUTPUT.ViperKey, cmd.Flags().Lookup("output"))

	shared.RegisterLabelSelectorFlag(cmd)

	cmd.ValidArgsFunction = config.CompleteSpaceNames
	_ = cmd.RegisterFlagCompletionFunc("realm", config.CompleteRealmNames)
	_ = cmd.RegisterFlagCompletionFunc("output", config.CompleteOutputFormat)
	_ = cmd.RegisterFlagCompletionFunc("o", config.CompleteOutputFormat)

	return cmd
}

// filterSpacesBySelector returns the subset of spaces whose
// Metadata.Labels satisfy selector. A nil or empty selector returns the
// input slice unmodified so the common no-flag path skips the allocation.
func filterSpacesBySelector(spaces []v1beta1.SpaceDoc, selector *shared.LabelSelector) []v1beta1.SpaceDoc {
	if selector.Empty() {
		return spaces
	}
	out := make([]v1beta1.SpaceDoc, 0, len(spaces))
	for i := range spaces {
		if selector.Matches(spaces[i].Metadata.Labels) {
			out = append(out, spaces[i])
		}
	}
	return out
}

// spaceColumns are the columns of `kuke get spaces`; -o wide adds EGRESS and
// NET-DEFAULTS.
func spaceColumns() shared.Columns[v1beta1.SpaceDoc] {
	now := time.Now()
	return shared.Columns[v1beta1.SpaceDoc]{
		Empty: "No spaces found.",
		List: []shared.Column[v1beta1.SpaceDoc]{
			{Header: "NAME", Value: func(s *v1beta1.SpaceDoc) string { return s.Metadata.Name }},
			{Header: "REALM", Value: func(s *v1beta1.SpaceDoc) string { return s.Spec.RealmID }},
			{Header: "STATE", Value: func(s *v1beta1.SpaceDoc) string { return (&s.Status.State).String() }},
			{
				Header: "AGE",
				Value:  func(s *v1beta1.SpaceDoc) string { return shared.RenderAge(s.Status.CreatedAt, now) },
			},
			{
				Header: "EGRESS",
				Wide:   true,
				Value:  func(s *v1beta1.SpaceDoc) string { return egressDefault(s.Spec.Network) },
			},
			{
				Header: "NET-DEFAULTS",
				Wide:   true,
				Value:  func(s *v1beta1.SpaceDoc) string { return netDefaults(s.Spec.Defaults) },
			},
		},
	}
}

// egressDefault renders the EGRESS column for `-o wide`. Returns "-" when
// the space has no egress policy declared (Spec.Network or
// Spec.Network.Egress nil); otherwise renders the policy default ("allow"
// or "deny") as-is. An empty Default string also renders as "-" so a
// half-populated EgressPolicy doesn't print a blank cell.
func egressDefault(n *v1beta1.SpaceNetwork) string {
	if n == nil || n.Egress == nil || n.Egress.Default == "" {
		return "-"
	}
	return string(n.Egress.Default)
}

// netDefaults renders the NET-DEFAULTS column for `-o wide`. "yes" when
// Spec.Defaults is non-nil (the space carries container-level defaults
// that get inherited by containers in it); "-" otherwise.
func netDefaults(d *v1beta1.SpaceDefaults) string {
	if d == nil {
		return "-"
	}
	return "yes"
}
