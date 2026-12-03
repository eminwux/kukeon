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
	"github.com/spf13/cobra"
)

const repoFileFlag = "repo-file"

func newUpdateCommand(deps Deps) *cobra.Command {
	var conn connection
	var dryRun, repoFile bool
	cmd := &cobra.Command{
		Use:   "update NAME",
		Short: "Update a stored team to newer source versions and its kuketeam.yaml",
		Long: "kuke team update NAME reads what each of the team's source refs points to now and, when the team " +
			"uses it, the kuketeam.yaml of its repository at the team's project ref. It prints what changes in " +
			"the Team, its Configs and their blueprints, then applies exactly that. The stored Team is " +
			"replaced, including edits that are not in the file. The project ref and the recorded secret " +
			"bindings are kept. Sensitive values are masked.\n" +
			"--dry-run stops after the preview and writes nothing.\n" +
			"A team that does not record whether it uses the file does not use it unless --repo-file is " +
			"given; --repo-file=false records that it does not. A team that does record it keeps that.\n" +
			"kuke team apply NAME recomposes a team without moving its versions. The system teams (kuke and " +
			"default) move with kuke team init --upgrade. The declared cells (spec.roles[].cells) that do not exist " +
			"are created; no existing cell is changed: the ones to restart or recreate " +
			"are listed.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := conn.open(cmd, deps)
			if err != nil {
				return err
			}
			defer s.close()
			opts := initialize.UpdateOptions{Options: s.options(dryRun), Name: args[0]}
			if cmd.Flags().Changed(repoFileFlag) {
				opts.RepositoryFile = &repoFile
			}
			preview, err := initialize.PreviewUpdate(cmd.Context(), opts)
			if err != nil {
				return err
			}
			if err = printUpdatePreview(cmd.OutOrStdout(), preview); err != nil || preview.UpToDate {
				return err
			}
			if dryRun {
				return printLines(cmd.OutOrStdout(), "", "Dry run: nothing was applied or created.")
			}
			out, err := initialize.ApplyUpdate(cmd.Context(), opts, preview.Token)
			if err != nil {
				return err
			}
			if err = printUpdated(cmd.OutOrStdout(), out); err != nil {
				return err
			}
			return out.CellsErr()
		},
	}
	conn.register(cmd)
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Print the preview; write nothing")
	cmd.Flags().BoolVar(&repoFile, repoFileFlag, false,
		"Use the repository's kuketeam.yaml, for a team that does not record whether it does")
	return cmd
}

func printLines(w io.Writer, lines ...string) error {
	p := &printer{w: w}
	for _, line := range lines {
		p.linef("%s", line)
	}
	return p.err
}

// printUpdatePreview prints a preview: the versions on each side, each
// changed document as a line diff, and who else is affected.
func printUpdatePreview(w io.Writer, preview *initialize.UpdatePreview) error {
	p := &printer{w: w}
	p.linef("Update of team %s", preview.Team)
	p.linef("Sources:")
	for _, source := range preview.Sources {
		before, after := versionText(source.Before), versionText(source.After)
		switch {
		case source.Before == nil && !preview.SourcesRecorded:
			before = "not recorded"
		case source.Before == nil:
			before = "not used"
		}
		if source.After == nil {
			after = "not used"
		}
		if before == after {
			p.linef("  %s  %s (unchanged)", source.Name, after)
		} else {
			p.linef("  %s  %s -> %s", source.Name, before, after)
		}
	}
	p.linef("%s", fileText(preview))
	if line := editedText(preview.File.Edited); line != "" {
		p.linef("%s", line)
	}
	for _, doc := range preview.Documents {
		p.linef("")
		p.linef("%s %s %s (%s)", doc.Action, doc.Kind, doc.Name, doc.Scope)
		for _, line := range diffText(doc.Before, doc.After) {
			p.linef("  %s", line)
		}
	}
	if len(preview.SharedBlueprint) > 0 {
		p.linef("")
		p.linef("Other Configs that use a changed blueprint:")
		for _, use := range preview.SharedBlueprint {
			owner := "team " + use.Team
			if use.Team == "" {
				owner = "no team"
			}
			p.linef("  %s: %s (%s)", use.Blueprint, strings.Join(use.Configs, ", "), owner)
		}
	}
	p.list("Secrets to create from their declared source:", preview.CreateSecrets)
	p.list("Missing secrets (cells will not start until they exist):", preview.MissingSecrets)
	p.cellsPlanned(preview.Cells)
	p.list("Notes:", preview.Notes)
	switch {
	case preview.UpToDate:
		p.linef("Up to date.")
	case len(preview.Documents) == 0 && !preview.CommitsChanged && creatingCells(preview):
		p.linef("No document changes: applying creates the declared cells that are missing.")
	case len(preview.Documents) == 0 && preview.CommitsChanged:
		p.linef("No document changes: applying records the new commits.")
	case len(preview.Documents) == 0:
		p.linef("No document changes: applying records whether the team uses kuketeam.yaml.")
	}
	return p.err
}

// creatingCells reports whether the update creates a declared cell.
func creatingCells(preview *initialize.UpdatePreview) bool {
	for _, cell := range preview.Cells {
		if cell.Action == initialize.DeclaredCreate {
			return true
		}
	}
	return false
}

func versionText(v *initialize.UpdateVersion) string {
	if v == nil {
		return ""
	}
	const short = 12
	commit := v.Commit
	if len(commit) > short {
		commit = commit[:short]
	}
	return fmt.Sprintf("%s at %s", v.Ref, commit)
}

func fileText(preview *initialize.UpdatePreview) string {
	file := preview.File
	switch {
	case file.Used:
		return "kuketeam.yaml: used"
	case file.Recorded:
		return "kuketeam.yaml: not used by this team"
	case file.Found:
		return "kuketeam.yaml: found, not used; whether this team uses it is not recorded (use it with --" +
			repoFileFlag + ")"
	default:
		return "kuketeam.yaml: none found; whether this team uses one is not recorded"
	}
}

func editedText(edited string) string {
	switch edited {
	case initialize.EditedYes:
		return "The stored Team was edited since it was last imported."
	case initialize.EditedUnknown:
		return "Local edits can't be determined: no import is recorded."
	default:
		return ""
	}
}

func printUpdated(w io.Writer, out initialize.UpdateOutcome) error {
	if err := printLines(w, ""); err != nil {
		return err
	}
	if err := printOutcome(w, out.Outcome); err != nil {
		return err
	}
	p := &printer{w: w}
	if len(out.Cells) == 0 {
		return nil
	}
	p.linef("Running cells that do not have the update yet:")
	for _, cell := range out.Cells {
		switch cell.Action {
		case initialize.CellRecreate:
			p.linef("  %s: recreate (restarting it recreates it)", cell.Cell)
		case initialize.CellOrphaned:
			p.linef("  %s: its Config %s was removed; delete it when it is no longer needed", cell.Cell, cell.Config)
		default:
			p.linef("  %s: restart", cell.Cell)
		}
	}
	return p.err
}
