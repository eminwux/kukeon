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
	"github.com/eminwux/kukeon/internal/cellconfig"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

const (
	// syncStateSynced / syncStateOutOfSync / syncStateNone are the SYNC
	// column verdicts. syncStateNone follows the established `-` convention
	// for cells without kukeon.io/config lineage — the reconciler does not
	// track sync state for hand-built or -b-lineage cells.
	syncStateSynced    = "Synced"
	syncStateOutOfSync = "OutOfSync"
	syncStateNone      = "-"
)

// MockControllerKey is used to inject a mock kukeonv1.Client via context in tests.
type MockControllerKey struct{}

func NewCellCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "cell [name]",
		Aliases: []string{"cells", "ce"},
		Short:   "Get or list cell information",
		Long: `Get or list cell information.

The default table is ` + "`NAME REALM SPACE STACK STATE SYNC AGE`" + `.
The SYNC column carries the reconciler-detected sync verdict for each
cell relative to its lineage Config:

  Synced     - the live spec matches what the lineage Config materializes
  OutOfSync  - divergence detected (or the lineage Config was deleted)
  -          - the cell carries no kukeon.io/config lineage label, so the
               Config reconciler does not track sync state for it

` + "`-o wide`" + ` appends four cell-only signals:

  CONTAINERS  ready/total — entries in status.containers whose
              state == Ready over the total length
  BRIDGE      status.network.bridgeName (the canonical k-{13hex}
              form) or "-" when empty
  DIVERGENCE  short divergence summary from status.outOfSyncReason
              (blank for Synced or no-lineage rows)
  DISPLAY NAME the cell's own kukeon.io/display-name annotation, the
              name a person gave this instance, or "-"

The full outOfSync / outOfSyncReason / outOfSyncError status fields
remain on ` + "`-o yaml` / `-o json`" + ` and the cgroup path stays out of the
table — surface it with ` + "`-o yaml` / `-o json`" + ` when needed.`,
		Args:          cobra.MaximumNArgs(1),
		SilenceUsage:  true,
		SilenceErrors: false,
		RunE: func(cmd *cobra.Command, args []string) error {
			wide, outputFormat, err := resolveOutput(cmd)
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

			client, err := resolveClient(cmd)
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
				return printCell(cmd, &result.Cell, outputFormat, wide)
			}

			cells, err := client.ListCells(cmd.Context(), realm, space, stack)
			if err != nil {
				return err
			}
			cells = filterCellsBySelector(cells, selector)
			return printCells(cmd, cells, outputFormat, wide)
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
	_ = viper.BindPFlag(config.KUKE_GET_OUTPUT.ViperKey, cmd.Flags().Lookup("o"))

	shared.RegisterLabelSelectorFlag(cmd)

	cmd.ValidArgsFunction = config.CompleteCellNames
	_ = cmd.RegisterFlagCompletionFunc("realm", config.CompleteRealmNames)
	_ = cmd.RegisterFlagCompletionFunc("space", config.CompleteSpaceNames)
	_ = cmd.RegisterFlagCompletionFunc("stack", config.CompleteStackNames)
	_ = cmd.RegisterFlagCompletionFunc("output", config.CompleteOutputFormat)
	_ = cmd.RegisterFlagCompletionFunc("o", config.CompleteOutputFormat)

	return cmd
}

func resolveClient(cmd *cobra.Command) (kukeonv1.Client, error) {
	if mockClient, ok := cmd.Context().Value(MockControllerKey{}).(kukeonv1.Client); ok {
		return mockClient, nil
	}
	return kukeshared.ClientFromCmd(cmd)
}

// resolveOutput sits between the cobra flag and ParseOutputFormat so the
// `wide` value is normalised to `table` plus a bool, leaving the shared
// yaml/json/table parser untouched. Mirrors the helper in cmd/kuke/get/image.
func resolveOutput(cmd *cobra.Command) (bool, shared.OutputFormat, error) {
	raw := strings.TrimSpace(cmd.Flag("output").Value.String())
	if strings.EqualFold(raw, "wide") {
		_ = cmd.Flags().Set("output", "table")
		format, err := shared.ParseOutputFormat(cmd)
		return true, format, err
	}
	format, err := shared.ParseOutputFormat(cmd)
	return false, format, err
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

// renderSync returns the SYNC column verdict. Cells without
// kukeon.io/config lineage render `-` (the reconciler does not track sync
// state for them); Config-lineage cells render `Synced` or `OutOfSync`
// from Status.OutOfSync. OutOfSyncError details surface separately under
// `-o yaml` / `-o json`.
func renderSync(c *v1beta1.CellDoc) string {
	if !hasConfigLineage(c) {
		return syncStateNone
	}
	if c.Status.OutOfSync {
		return syncStateOutOfSync
	}
	return syncStateSynced
}

// displayNameColumn renders the DISPLAY NAME column of `-o wide` (issue
// #1692): the kukeon.io/display-name annotation, or "-".
func displayNameColumn(annotations map[string]string) string {
	if name := strings.TrimSpace(annotations[v1beta1.AnnotationDisplayName]); name != "" {
		return name
	}
	return "-"
}

// renderDivergence returns the DIVERGENCE column value for `-o wide`.
// Returns Status.OutOfSyncReason for OutOfSync rows, empty string for
// Synced or no-lineage rows (the column stays width-aligned via the
// header label).
func renderDivergence(c *v1beta1.CellDoc) string {
	if hasConfigLineage(c) && c.Status.OutOfSync {
		return c.Status.OutOfSyncReason
	}
	return ""
}

// hasConfigLineage reports whether a cell carries the kukeon.io/config
// back-reference label (mirroring the configLineage helper in
// internal/controller/reconcile_outofsync.go). Replicated inline rather
// than imported to keep the CLI leaf off internal/controller.
func hasConfigLineage(c *v1beta1.CellDoc) bool {
	return strings.TrimSpace(c.Metadata.Labels[cellconfig.LabelConfig]) != ""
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

func printCell(cmd *cobra.Command, cell *v1beta1.CellDoc, format shared.OutputFormat, wide bool) error {
	switch format {
	case shared.OutputFormatJSON:
		return shared.PrintJSON(cmd, cell)
	case shared.OutputFormatYAML:
		return shared.PrintYAML(cmd, cell)
	default:
		// table / wide: render the single found element as a one-row table
		// with the same columns as the list view (kubectl parity). `wide`
		// is carried separately because resolveOutput normalises `wide` to
		// `table` plus a bool.
		return printCells(cmd, []v1beta1.CellDoc{*cell}, format, wide)
	}
}

func printCells(
	cmd *cobra.Command,
	cells []v1beta1.CellDoc,
	format shared.OutputFormat,
	wide bool,
) error {
	switch format {
	case shared.OutputFormatYAML:
		return shared.PrintYAML(cmd, cells)
	case shared.OutputFormatJSON:
		return shared.PrintJSON(cmd, cells)
	case shared.OutputFormatTable:
		if len(cells) == 0 {
			cmd.Println("No cells found.")
			return nil
		}
		headers := []string{"NAME", "REALM", "SPACE", "STACK", "STATE", "SYNC", "AGE"}
		if wide {
			headers = append(headers, "CONTAINERS", "BRIDGE", "DIVERGENCE", "DISPLAY NAME")
		}
		now := time.Now()
		rows := make([][]string, 0, len(cells))
		for i := range cells {
			c := &cells[i]
			state := (&c.Status.State).String()
			row := []string{
				c.Metadata.Name,
				c.Spec.RealmID,
				c.Spec.SpaceID,
				c.Spec.StackID,
				state,
				renderSync(c),
				shared.RenderAge(c.Status.CreatedAt, now),
			}
			if wide {
				row = append(row, renderContainers(c), renderBridge(c), renderDivergence(c),
					displayNameColumn(c.Metadata.Annotations))
			}
			rows = append(rows, row)
		}
		shared.PrintTable(cmd, headers, rows)
		return nil
	default:
		return shared.PrintYAML(cmd, cells)
	}
}
