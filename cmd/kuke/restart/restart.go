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

package restart

import (
	"errors"
	"fmt"
	"strings"

	"github.com/eminwux/kukeon/cmd/config"
	getshared "github.com/eminwux/kukeon/cmd/kuke/get/shared"
	kukeshared "github.com/eminwux/kukeon/cmd/kuke/shared"
	"github.com/eminwux/kukeon/internal/celllifecycle"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// NewRestartCmd builds the `kuke restart <name>` leaf. Cell is the only
// resource this verb targets. A Ready cell is stop+start; a terminal/degraded
// cell (Stopped/Exited/Error/Failed/Degraded) is equivalent to `kuke start
// <name>` (the daemon recovers a Failed/Error/Degraded cell via a
// recreate-style path, #1268); a genuinely-unrecoverable Pending/Unknown cell
// is refused with a `kuke delete cell` pointer.
//
// For a Config-lineage cell, the start step renders the daemon-stored Config
// and, when the render differs from the cell, re-materialises from it so the
// restart is also a reconcile — decided from that render, not from
// Status.OutOfSync (issue #1569). That logic lives in the daemon's
// controller.StartCell (internal/controller/start_cell.go) — restart is just
// stop+start on top, and `kuke stop` + `kuke start` produces the same end
// state as `kuke restart`. Issue #983.
func NewRestartCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "restart [name]",
		Aliases: []string{"res"},
		Short:   "Restart a cell (or a fleet via -l <selector>; a Config-lineage cell is also reconciled from its Config)",
		Long: "Restart a cell. Bounces the cell's containers (stop + start). " +
			"When the cell carries a `kukeon.io/config=<name>` lineage label, " +
			"the start step renders the Config and, when the render differs " +
			"from the cell, uses the freshly materialised spec so the restart " +
			"is also a reconcile — equivalent to `kuke stop` + `kuke start`. " +
			"The cell does not need to be marked OutOfSync first: a restart " +
			"straight after a Config edit runs the new spec. " +
			"A cell whose sync is held (`kuke hold`) starts on its current spec " +
			"instead and the Config is not applied; a cell whose Config cannot be " +
			"rendered (Unsyncable) starts on its stored spec. Either case prints a " +
			"notice. " +
			"Severs any active attach session as a side effect of the stop step. " +
			"With `-l <selector>` (mutually exclusive with a positional name) the " +
			"restart fans out across every cell whose labels match, reconciling " +
			"each matched cell individually — unmatched cells are untouched.",
		Args:          cobra.MaximumNArgs(1),
		SilenceUsage:  true,
		SilenceErrors: false,
		RunE:          runRestart,
	}

	cmd.Flags().String("realm", "", "Realm that owns the cell")
	_ = viper.BindPFlag(config.KUKE_RESTART_CELL_REALM.ViperKey, cmd.Flags().Lookup("realm"))
	cmd.Flags().String("space", "", "Space that owns the cell")
	_ = viper.BindPFlag(config.KUKE_RESTART_CELL_SPACE.ViperKey, cmd.Flags().Lookup("space"))
	cmd.Flags().String("stack", "", "Stack that owns the cell")
	_ = viper.BindPFlag(config.KUKE_RESTART_CELL_STACK.ViperKey, cmd.Flags().Lookup("stack"))

	getshared.RegisterLabelSelectorFlag(cmd)

	cmd.ValidArgsFunction = config.CompleteCellNames
	_ = cmd.RegisterFlagCompletionFunc("realm", config.CompleteRealmNames)
	_ = cmd.RegisterFlagCompletionFunc("space", config.CompleteSpaceNames)
	_ = cmd.RegisterFlagCompletionFunc("stack", config.CompleteStackNames)

	return cmd
}

func runRestart(cmd *cobra.Command, args []string) error {
	selector, err := getshared.ParseLabelSelectorFlag(cmd)
	if err != nil {
		return err
	}

	var name string
	if len(args) > 0 {
		name = strings.TrimSpace(args[0])
	}

	if name != "" && !selector.Empty() {
		return errdefs.ErrSelectorWithName
	}
	if name == "" && selector.Empty() {
		return errdefs.ErrCellNameRequired
	}

	client, err := kukeshared.ResolveClient(cmd, kukeshared.Promotable)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()

	if !selector.Empty() {
		return restartBySelector(cmd, client, selector)
	}

	realm := strings.TrimSpace(viper.GetString(config.KUKE_RESTART_CELL_REALM.ViperKey))
	space := strings.TrimSpace(viper.GetString(config.KUKE_RESTART_CELL_SPACE.ViperKey))
	stack := strings.TrimSpace(viper.GetString(config.KUKE_RESTART_CELL_STACK.ViperKey))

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
		APIVersion: v1beta1.APIVersionV1Beta1,
		Kind:       v1beta1.KindCell,
		Metadata:   v1beta1.CellMetadata{Name: name, Labels: map[string]string{}},
		Spec: v1beta1.CellSpec{
			ID:      name,
			RealmID: realm,
			SpaceID: space,
			StackID: stack,
		},
	}

	return restartOne(cmd, client, doc)
}

// restartBySelector lists cells in the (optionally realm/space/stack-scoped)
// fleet, keeps those whose labels match selector, and restarts each one
// individually by looping the per-cell verb. Realm/space/stack flags act as
// list filters here (unset = no filter), mirroring `kuke get cell`; the scope
// of each restart comes from the matched cell's own spec. A per-cell failure
// is collected and the loop continues so one bad cell does not abort the rest
// of the fleet rollout.
func restartBySelector(cmd *cobra.Command, client kukeonv1.Client, selector *getshared.LabelSelector) error {
	realm := getshared.ExplicitFlag(cmd, "realm", config.KUKE_RESTART_CELL_REALM.ViperKey)
	space := getshared.ExplicitFlag(cmd, "space", config.KUKE_RESTART_CELL_SPACE.ViperKey)
	stack := getshared.ExplicitFlag(cmd, "stack", config.KUKE_RESTART_CELL_STACK.ViperKey)

	cells, err := client.ListCells(cmd.Context(), realm, space, stack)
	if err != nil {
		return err
	}
	matched := filterCellsBySelector(cells, selector)
	if len(matched) == 0 {
		cmd.Println("No cells matched the selector.")
		return nil
	}

	var errs []error
	for i := range matched {
		c := &matched[i]
		doc := v1beta1.CellDoc{
			APIVersion: v1beta1.APIVersionV1Beta1,
			Kind:       v1beta1.KindCell,
			Metadata:   v1beta1.CellMetadata{Name: c.Metadata.Name, Labels: map[string]string{}},
			Spec: v1beta1.CellSpec{
				ID:      c.Metadata.Name,
				RealmID: c.Spec.RealmID,
				SpaceID: c.Spec.SpaceID,
				StackID: c.Spec.StackID,
			},
		}
		if err := restartOne(cmd, client, doc); err != nil {
			errs = append(errs, fmt.Errorf("restart cell %q: %w", c.Metadata.Name, err))
		}
	}
	return errors.Join(errs...)
}

// filterCellsBySelector returns the subset of cells whose Metadata.Labels
// satisfy selector. A nil or empty selector returns the input slice
// unmodified. Replicated inline (mirroring `kuke get cell`) rather than
// importing the get/cell leaf, keeping the lifecycle verb off that package.
func filterCellsBySelector(cells []v1beta1.CellDoc, selector *getshared.LabelSelector) []v1beta1.CellDoc {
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

// restartOne runs the restart state machine for a single cell described by doc:
// a Ready cell is stop+start; a Stopped/Exited/Error/Failed/Degraded cell is
// start (the daemon recovers a Failed/Error/Degraded cell via a recreate-style
// path, #1268/#1318); a Pending/Unknown cell is refused with a delete pointer.
// Shared by the positional-name path and the per-match loop in
// restartBySelector.
func restartOne(cmd *cobra.Command, client kukeonv1.Client, doc v1beta1.CellDoc) error {
	result, err := celllifecycle.Restart(cmd.Context(), client, doc)
	if err != nil {
		return err
	}
	cellName := result.Cell.Metadata.Name
	if cellName == "" {
		cellName = doc.Metadata.Name
	}
	stackName := result.Cell.Spec.StackID
	if stackName == "" {
		stackName = doc.Spec.StackID
	}
	if result.StoppedFirst {
		cmd.Printf("Restarted cell %q from stack %q\n", cellName, stackName)
	} else {
		cmd.Printf("Started cell %q from stack %q\n", cellName, stackName)
	}
	if result.Cell.Metadata.Name == "" {
		result.Cell.Metadata.Name = cellName
	}
	for _, notice := range kukeshared.StartNotices(&result.Cell) {
		cmd.Println(notice)
	}
	return nil
}
