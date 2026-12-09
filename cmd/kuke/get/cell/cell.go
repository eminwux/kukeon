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

func NewCellCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "cell [name]",
		Aliases: []string{"cells", "ce"},
		Short:   "Get or list cell information",
		Long: `Get or list cell information.

The default table is ` + "`NAME REALM SPACE STACK STATE SYNC AGE`" + `.
The SYNC column carries the reconciler-detected sync verdict for each
cell relative to its lineage Config:

  Synced     - the cell runs what its lineage Config renders
  OutOfSync  - the next start would change the running workload (or the
               lineage Config was deleted)
  Unsyncable - the lineage Config cannot be rendered (a missing Blueprint,
               a slot fill the Blueprint does not declare, ...); the cell
               starts and recovers from its stored spec
  -          - the cell carries no kukeon.io/config lineage label, so the
               Config reconciler does not track sync state for it

A cell whose sync is held (` + "`kuke hold`" + `) shows ` + "` (held)`" + ` after its state, as
in ` + "`Synced (held)`" + `, ` + "`OutOfSync (held)`" + ` or ` + "`Unsyncable (held)`" + `: its starts
run its current spec and skip the Config.

` + "`-o wide`" + ` appends four cell-only signals:

  CONTAINERS  ready/total — entries in status.containers whose
              state == Ready over the total length
  BRIDGE      status.network.bridgeName (the canonical k-{13hex}
              form) or "-" when empty
  DIVERGENCE  short divergence summary from status.outOfSyncReason for
              OutOfSync rows, the render error from status.outOfSyncError
              for Unsyncable rows (blank for Synced or no-lineage rows)
  DISPLAY NAME the cell's own kukeon.io/display-name annotation, the
              name a person gave this instance, or "-"

The full outOfSync / outOfSyncReason / outOfSyncError status fields
remain on ` + "`-o yaml` / `-o json`" + ` and the cgroup path stays out of the
table — surface it with ` + "`-o yaml` / `-o json`" + ` when needed.`,
		Args:          cobra.MaximumNArgs(1),
		SilenceUsage:  true,
		SilenceErrors: false,
		RunE: func(cmd *cobra.Command, args []string) error {
			wide, outputFormat, err := shared.ResolveWideOutput(cmd)
			if err != nil {
				return err
			}

			selector, err := shared.ParseLabelSelectorFlag(cmd)
			if err != nil {
				return err
			}

			realm := shared.ExplicitFlag(cmd, "realm", config.KUKE_GET_CELL_REALM.ViperKey)
			space := shared.ExplicitFlag(cmd, "space", config.KUKE_GET_CELL_SPACE.ViperKey)
			stack := shared.ExplicitFlag(cmd, "stack", config.KUKE_GET_CELL_STACK.ViperKey)

			var name string
			if len(args) > 0 {
				name = strings.TrimSpace(args[0])
			} else {
				name = strings.TrimSpace(viper.GetString(config.KUKE_GET_CELL_NAME.ViperKey))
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
					realm = strings.TrimSpace(config.KUKE_GET_CELL_REALM.ValueOrDefault())
				}
				if space == "" {
					space = strings.TrimSpace(config.KUKE_GET_CELL_SPACE.ValueOrDefault())
				}
				if stack == "" {
					stack = strings.TrimSpace(config.KUKE_GET_CELL_STACK.ValueOrDefault())
				}
				if realm == "" {
					return fmt.Errorf("%w (--realm)", errdefs.ErrRealmNameRequired)
				}
				if space == "" {
					return fmt.Errorf("%w (--space)", errdefs.ErrSpaceNameRequired)
				}
				if stack == "" {
					return fmt.Errorf("%w (--stack)", errdefs.ErrStackNameRequired)
				}
				doc := v1beta1.CellDoc{
					Metadata: v1beta1.CellMetadata{Name: name},
					Spec: v1beta1.CellSpec{
						RealmID: realm,
						SpaceID: space,
						StackID: stack,
					},
				}
				result, err := client.GetCell(cmd.Context(), doc)
				if err != nil {
					if errors.Is(err, errdefs.ErrCellNotFound) {
						return fmt.Errorf("cell %q not found in stack %q/%q/%q", name, realm, space, stack)
					}
					return err
				}
				if !result.MetadataExists {
					return fmt.Errorf("cell %q not found in stack %q/%q/%q", name, realm, space, stack)
				}
				return shared.RenderOne(cmd, shared.WideFormat(outputFormat, wide), &result.Cell, cellColumns())
			}

			cells, err := client.ListCells(cmd.Context(), realm, space, stack)
			if err != nil {
				return err
			}
			cells = filterCellsBySelector(cells, selector)
			return shared.Render(cmd, shared.WideFormat(outputFormat, wide), cells, cellColumns())
		},
	}

	cmd.Flags().String("realm", "", "Filter cells by realm name")
	_ = viper.BindPFlag(config.KUKE_GET_CELL_REALM.ViperKey, cmd.Flags().Lookup("realm"))
	cmd.Flags().String("space", "", "Filter cells by space name")
	_ = viper.BindPFlag(config.KUKE_GET_CELL_SPACE.ViperKey, cmd.Flags().Lookup("space"))
	cmd.Flags().String("stack", "", "Filter cells by stack name")
	_ = viper.BindPFlag(config.KUKE_GET_CELL_STACK.ViperKey, cmd.Flags().Lookup("stack"))
	cmd.Flags().
		StringP("output", "o", "", "Output format (yaml, json, table, wide). Default: table for list, table for single resource")
	_ = viper.BindPFlag(config.KUKE_GET_OUTPUT.ViperKey, cmd.Flags().Lookup("output"))

	shared.RegisterLabelSelectorFlag(cmd)

	cmd.ValidArgsFunction = config.CompleteCellNames
	_ = cmd.RegisterFlagCompletionFunc("realm", config.CompleteRealmNames)
	_ = cmd.RegisterFlagCompletionFunc("space", config.CompleteSpaceNames)
	_ = cmd.RegisterFlagCompletionFunc("stack", config.CompleteStackNames)
	_ = cmd.RegisterFlagCompletionFunc("output", config.CompleteOutputFormat)
	_ = cmd.RegisterFlagCompletionFunc("o", config.CompleteOutputFormat)

	return cmd
}

// renderContainers returns the CONTAINERS column value (`ready/total`)
// for a cell's status.containers slice — ready counts entries whose State
// is ContainerStateReady, total is the slice length. Empty renders as "0/0".
func renderContainers(c *v1beta1.CellDoc) string {
	total := len(c.Status.Containers)
	ready := 0
	for i := range c.Status.Containers {
		if c.Status.Containers[i].State == v1beta1.ContainerStateReady {
			ready++
		}
	}
	return fmt.Sprintf("%d/%d", ready, total)
}

// renderBridge returns the BRIDGE column value — the canonical k-{13hex}
// bridge name from status.network.bridgeName, or "-" when empty (matching
// the dash convention used elsewhere for unset table cells).
func renderBridge(c *v1beta1.CellDoc) string {
	if name := strings.TrimSpace(c.Status.Network.BridgeName); name != "" {
		return name
	}
	return "-"
}

// renderSync returns the SYNC column: Synced, OutOfSync or Unsyncable for a
// Config-lineage cell, with " (held)" when its sync is held, and `-` for a
// cell without kukeon.io/config lineage (issues #2003, #2007).
func renderSync(c *v1beta1.CellDoc) string {
	return kukeshared.CellSyncColumn(c)
}

// displayNameColumn renders the DISPLAY NAME column of `-o wide` (issue
// #1692): the kukeon.io/display-name annotation, or "-".
func displayNameColumn(annotations map[string]string) string {
	if name := strings.TrimSpace(annotations[v1beta1.AnnotationDisplayName]); name != "" {
		return name
	}
	return "-"
}

// renderDivergence returns the DIVERGENCE column value for `-o wide`:
// Status.OutOfSyncReason for OutOfSync rows, Status.OutOfSyncError for
// Unsyncable rows (issue #2007), and an empty string for Synced or no-lineage
// rows (the column stays width-aligned via the header label).
func renderDivergence(c *v1beta1.CellDoc) string {
	switch kukeshared.CellSyncState(c) {
	case kukeshared.SyncStateOutOfSync:
		return c.Status.OutOfSyncReason
	case kukeshared.SyncStateUnsyncable:
		return c.Status.OutOfSyncError
	}
	return ""
}

// filterCellsBySelector returns the subset of cells whose
// Metadata.Labels satisfy selector. A nil or empty selector returns the
// input slice unmodified so the common no-flag path skips the allocation.
func filterCellsBySelector(cells []v1beta1.CellDoc, selector *shared.LabelSelector) []v1beta1.CellDoc {
	if selector.Empty() {
		return cells
	}
	out := make([]v1beta1.CellDoc, 0, len(cells))
	for i := range cells {
		if selector.Matches(cells[i].Metadata.Labels) {
			out = append(out, cells[i])
		}
	}
	return out
}

// cellColumns are the columns of `kuke get cells`; -o wide adds CONTAINERS,
// BRIDGE, DIVERGENCE and DISPLAY NAME.
func cellColumns() shared.Columns[v1beta1.CellDoc] {
	now := time.Now()
	return shared.Columns[v1beta1.CellDoc]{
		Empty: "No cells found.",
		List: []shared.Column[v1beta1.CellDoc]{
			{Header: "NAME", Value: func(c *v1beta1.CellDoc) string { return c.Metadata.Name }},
			{Header: "REALM", Value: func(c *v1beta1.CellDoc) string { return c.Spec.RealmID }},
			{Header: "SPACE", Value: func(c *v1beta1.CellDoc) string { return c.Spec.SpaceID }},
			{Header: "STACK", Value: func(c *v1beta1.CellDoc) string { return c.Spec.StackID }},
			{Header: "STATE", Value: func(c *v1beta1.CellDoc) string { return (&c.Status.State).String() }},
			{Header: "SYNC", Value: renderSync},
			{
				Header: "AGE",
				Value:  func(c *v1beta1.CellDoc) string { return shared.RenderAge(c.Status.CreatedAt, now) },
			},
			{Header: "CONTAINERS", Wide: true, Value: renderContainers},
			{Header: "BRIDGE", Wide: true, Value: renderBridge},
			{Header: "DIVERGENCE", Wide: true, Value: renderDivergence},
			{Header: "DISPLAY NAME", Wide: true, Value: func(c *v1beta1.CellDoc) string {
				return displayNameColumn(c.Metadata.Annotations)
			}},
		},
	}
}
