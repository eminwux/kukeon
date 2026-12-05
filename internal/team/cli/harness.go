// Copyright 2026 Emiliano Spinella (eminwux)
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

package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/eminwux/kukeon/internal/team/initialize"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/cobra"
)

// shortCommit is the length a commit is printed at.
const shortCommit = 12

// NewHarnessCommand returns `kuke harness` (issue #1731).
func NewHarnessCommand() *cobra.Command { return NewHarnessCommandWith(defaultDeps()) }

// NewHarnessCommandWith returns `kuke harness` with deps.
func NewHarnessCommandWith(deps Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:          "harness",
		Short:        "Render installed harness Blueprints again (kuke team init installs them)",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE:         func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	update := newHarnessUpdateCommand(deps)
	silence(update)
	cmd.AddCommand(update)
	return cmd
}

func newHarnessUpdateCommand(deps Deps) *cobra.Command {
	var conn connection
	var ref string
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "update NAME [--ref REF]",
		Short: "Render an installed harness again and replace its Blueprint",
		Long: "Render the harness Blueprint NAME again from the Source and path it was rendered from, and replace " +
			"it: a harness kukeon ships at the running kuke's revision, or at --ref (a branch, tag or commit of " +
			"that Source) when given. Try a harness change from a branch with --ref BRANCH.\n" +
			"It prints the Configs that use the Blueprint: they go OutOfSync and take it when their cells " +
			"restart. It also lists the ones that no longer fit the new Blueprint, with the reason, and changes " +
			"none of them: kuke team apply NAME recomposes a team's, and any other is edited.\n" +
			"--dry-run renders and checks, and writes nothing.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := conn.open(cmd, deps)
			if err != nil {
				return err
			}
			defer s.close()
			out, err := initialize.UpdateHarness(cmd.Context(), initialize.HarnessUpdateOptions{
				Options: s.options(dryRun), Name: args[0], Ref: ref,
			})
			if err != nil {
				return err
			}
			return printHarnessUpdate(cmd.OutOrStdout(), out)
		},
	}
	conn.register(cmd)
	cmd.Flags().StringVar(&ref, "ref", "", "The branch, tag or commit of the harness's Source to render it at")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Render and check; write nothing")
	return cmd
}

func originLabel(o *api.CellBlueprintOrigin) string {
	if o == nil {
		return "no origin"
	}
	commit := o.Commit
	if len(commit) > shortCommit {
		commit = commit[:shortCommit]
	}
	if commit == "" {
		commit = "an unrecorded commit"
	}
	return fmt.Sprintf("%s %s at %s, kuke %s", o.Source, o.Path, commit, o.KukeVersion)
}

func printHarnessUpdate(w io.Writer, u initialize.HarnessUpdate) error {
	verb := "rendered"
	if !u.Written {
		verb = "would be rendered (dry run; nothing was written)"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "harness %s %s from %s\n", u.Name, verb, originLabel(u.After))
	fmt.Fprintf(&b, "  was %s\n", originLabel(u.Before))
	if len(u.Users) == 0 {
		b.WriteString("No Config uses it.\n")
	} else {
		fmt.Fprintf(&b, "Configs that use it (they go OutOfSync and take it when their cells restart): %s\n",
			strings.Join(u.Users, ", "))
	}
	if len(u.Misfits) > 0 {
		b.WriteString("Configs that no longer fit it (none was changed: kuke team apply NAME recomposes a " +
			"team's; edit any other):\n")
		for _, m := range u.Misfits {
			fmt.Fprintf(&b, "  %s: %s\n", m.Config, m.Reason)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}
