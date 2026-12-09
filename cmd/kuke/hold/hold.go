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

// Package hold implements `kuke hold <cell>` and `kuke unhold <cell>`, which
// set and clear a Config-lineage cell's sync hold (issue #2003).
package hold

import (
	"fmt"
	"strings"

	"github.com/eminwux/kukeon/cmd/config"
	kukeshared "github.com/eminwux/kukeon/cmd/kuke/shared"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// scopeKeys are the viper keys of one verb's --realm, --space and --stack.
type scopeKeys struct {
	realm, space, stack config.Var
}

// NewHoldCmd builds `kuke hold <cell>`: while a cell is held, `kuke start`,
// `kuke restart` and the web UI's Start and Restart run its current spec and
// skip the reapply of its lineage Config.
func NewHoldCmd() *cobra.Command {
	return newCmd(
		"hold <name>",
		"Hold a cell's sync: its starts run its current spec, not its Config",
		"Hold a Config-lineage cell's sync. While a cell is held, every start "+
			"(`kuke start`, `kuke restart`, and the web UI's Start and Restart, "+
			"including the recovery of a Failed, Error or Degraded cell) runs the "+
			"cell's current spec and skips the reapply of its lineage Config. "+
			"The SYNC column of `kuke get cell` still reports the cell's drift, "+
			"followed by ` (held)`. Holding changes nothing else: the cell is not "+
			"restarted, recreated or re-flagged. A cell without a kukeon.io/config "+
			"label is refused. To apply the Config, run `kuke unhold <name>`, then "+
			"`kuke restart <name>`.",
		true,
		scopeKeys{config.KUKE_HOLD_CELL_REALM, config.KUKE_HOLD_CELL_SPACE, config.KUKE_HOLD_CELL_STACK},
	)
}

// NewUnholdCmd builds `kuke unhold <cell>`, which clears the sync hold. The
// next start applies the lineage Config again.
func NewUnholdCmd() *cobra.Command {
	return newCmd(
		"unhold <name>",
		"Release a cell's sync hold: its next start applies its Config again",
		"Release a Config-lineage cell's sync hold (`kuke hold`). The cell keeps "+
			"running as it is; its next start renders its lineage Config and "+
			"applies any change, as `kuke restart` does for a cell that is not held.",
		false,
		scopeKeys{config.KUKE_UNHOLD_CELL_REALM, config.KUKE_UNHOLD_CELL_SPACE, config.KUKE_UNHOLD_CELL_STACK},
	)
}

func newCmd(use, short, long string, hold bool, keys scopeKeys) *cobra.Command {
	cmd := &cobra.Command{
		Use:           use,
		Short:         short,
		Long:          long,
		Args:          cobra.ExactArgs(1),
		SilenceUsage:  true,
		SilenceErrors: false,
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(cmd, strings.TrimSpace(args[0]), hold, keys)
		},
	}

	cmd.Flags().String("realm", "", "Realm that owns the cell")
	_ = viper.BindPFlag(keys.realm.ViperKey, cmd.Flags().Lookup("realm"))
	cmd.Flags().String("space", "", "Space that owns the cell")
	_ = viper.BindPFlag(keys.space.ViperKey, cmd.Flags().Lookup("space"))
	cmd.Flags().String("stack", "", "Stack that owns the cell")
	_ = viper.BindPFlag(keys.stack.ViperKey, cmd.Flags().Lookup("stack"))

	cmd.ValidArgsFunction = config.CompleteCellNames
	_ = cmd.RegisterFlagCompletionFunc("realm", config.CompleteRealmNames)
	_ = cmd.RegisterFlagCompletionFunc("space", config.CompleteSpaceNames)
	_ = cmd.RegisterFlagCompletionFunc("stack", config.CompleteStackNames)
	return cmd
}

func run(cmd *cobra.Command, name string, hold bool, keys scopeKeys) error {
	if name == "" {
		return errdefs.ErrCellNameRequired
	}
	realm := strings.TrimSpace(viper.GetString(keys.realm.ViperKey))
	space := strings.TrimSpace(viper.GetString(keys.space.ViperKey))
	stack := strings.TrimSpace(viper.GetString(keys.stack.ViperKey))
	if realm == "" {
		return fmt.Errorf("%w (--realm)", errdefs.ErrRealmNameRequired)
	}
	if space == "" {
		return fmt.Errorf("%w (--space)", errdefs.ErrSpaceNameRequired)
	}
	if stack == "" {
		return fmt.Errorf("%w (--stack)", errdefs.ErrStackNameRequired)
	}

	client, err := kukeshared.ResolveClient(cmd, kukeshared.Promotable)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()

	res, err := client.SetSyncHold(cmd.Context(), kukeonv1.SetSyncHoldRequest{
		Target: kukeonv1.SyncHoldTarget{Name: name, Realm: realm, Space: space, Stack: stack},
		Hold:   hold,
	})
	if err != nil {
		return err
	}
	switch {
	case hold && res.Changed:
		cmd.Printf("Held cell %q: its starts run its current spec until `kuke unhold %s`\n", name, name)
	case hold:
		cmd.Printf("Cell %q is already held\n", name)
	case res.Changed:
		cmd.Printf("Released cell %q: its next start applies its Config\n", name)
	default:
		cmd.Printf("Cell %q is not held\n", name)
	}
	return nil
}
