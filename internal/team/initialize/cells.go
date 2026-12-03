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

package initialize

import (
	"context"
	"fmt"
	"strings"

	"github.com/eminwux/kukeon/internal/cellconfig"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// What a team apply does, or did, with a cell a role declares (issue #1888).
const (
	// DeclaredCreate: the cell does not exist; the apply creates it.
	DeclaredCreate = "create"
	// DeclaredCreated: the apply created the cell (and started it when its
	// entry says start).
	DeclaredCreated = "created"
	// DeclaredExists: a cell of that name created from the declared Config
	// exists. The apply leaves it as it is, running, stopped or OutOfSync.
	DeclaredExists = "exists"
	// DeclaredTaken: a cell of that name exists that was not created from
	// the declared Config. The apply leaves it as it is and warns.
	DeclaredTaken = "taken"
	// DeclaredFailed: the apply could not create the cell, or created it and
	// could not start it.
	DeclaredFailed = "failed"
)

// DeclaredCell is one cell a team's role entry declares (`spec.roles[].cells`)
// and what the apply does with it: in a Plan, what it would do (create,
// exists, taken); in a Result, what it did (created, exists, taken, failed).
type DeclaredCell struct {
	Name    string `json:"name"`
	Role    string `json:"role"`
	Harness string `json:"harness"`
	// Config is the Config the cell is created from, <team>-<role>-<harness>.
	Config string `json:"config"`
	// Start says to start the cell once the apply created it.
	Start  bool   `json:"start,omitempty"`
	Action string `json:"action"`
	// Started reports that the apply started the cell it created.
	Started bool `json:"started,omitempty"`
	// Detail says, for a taken name, what the existing cell was created from
	// and, for a failure, why.
	Detail string `json:"detail,omitempty"`

	config api.CellConfigMetadata
}

// cellScope is the scope a cell created from the Config lives in, the one
// kuke create cell --from-config creates it in.
func (c DeclaredCell) cellScope() (string, string, string) {
	return cellconfig.CellScope(api.CellConfigDoc{Metadata: c.config})
}

// declaredCells resolves the cells the team's role entries declare to the
// Configs composed for them (issue #1888): a cell names the harness of its
// Config, which it may leave out only when its role renders one Config.
func declaredCells(p *Plan) ([]DeclaredCell, error) {
	team := p.Team
	var out []DeclaredCell
	for i, role := range team.Spec.Roles {
		if len(role.Cells) == 0 {
			continue
		}
		var configs []api.CellConfigMetadata
		var harnesses []string
		for _, pair := range p.composed.Pairs {
			if pair.Role == role.Name {
				configs = append(configs, pair.Config.Metadata)
				harnesses = append(harnesses, pair.Harness)
			}
		}
		for j, cell := range role.Cells {
			field := fmt.Sprintf("spec.roles[%d].cells[%d]", i, j)
			k := -1
			switch {
			case cell.Harness != "":
				for n, harness := range harnesses {
					if harness == cell.Harness {
						k = n
					}
				}
				if k < 0 {
					return nil, fmt.Errorf("%w: %s.harness: role %s renders no Config for harness %q (it renders %s)",
						errdefs.ErrInvalidTeam, field, role.Name, cell.Harness, harnessList(harnesses))
				}
			case len(configs) == 1:
				k = 0
			default:
				return nil, fmt.Errorf(
					"%w: %s.harness: role %s renders %d Configs (%s); set the cell's harness to one of them",
					errdefs.ErrInvalidTeam,
					field,
					role.Name,
					len(configs),
					harnessList(harnesses),
				)
			}
			out = append(out, DeclaredCell{
				Name: cell.Name, Role: role.Name, Harness: harnesses[k], Config: configs[k].Name,
				Start: cell.Start, config: configs[k],
			})
		}
	}
	return out, nil
}

func harnessList(harnesses []string) string {
	if len(harnesses) == 0 {
		return "none"
	}
	return strings.Join(harnesses, ", ")
}

// planCells settles what the apply would do with each declared cell, from the
// cells that exist now. It lists cells only when the team declares some.
func planCells(ctx context.Context, client Client, p *Plan) error {
	cells, err := declaredCells(p)
	if err != nil {
		return err
	}
	existing := cellLister{client: client}
	for i := range cells {
		if err = existing.classify(ctx, &cells[i]); err != nil {
			return err
		}
	}
	p.Cells = cells
	return nil
}

// applyCells creates the declared cells that do not exist yet, after the
// team's documents applied (issue #1888). Existence is read again: cells may
// have come or gone since the plan. A cell that exists is never touched, and
// a failure is reported, not returned: the team stays applied, and the next
// apply tries again to create what is still missing.
func applyCells(ctx context.Context, client Client, declared []DeclaredCell) []DeclaredCell {
	if len(declared) == 0 {
		return nil
	}
	out := make([]DeclaredCell, 0, len(declared))
	existing := cellLister{client: client}
	for _, cell := range declared {
		cell.Action, cell.Detail, cell.Started = "", "", false
		if err := existing.classify(ctx, &cell); err != nil {
			cell.Action, cell.Detail = DeclaredFailed, err.Error()
			out = append(out, cell)
			continue
		}
		if cell.Action == DeclaredCreate {
			createCell(ctx, client, &cell)
		}
		out = append(out, cell)
	}
	return out
}

// createCell creates one declared cell exactly as kuke create cell
// --from-config CONFIG --name NAME does, then starts it when its entry says
// so, as kuke start does.
func createCell(ctx context.Context, client Client, cell *DeclaredCell) {
	created, err := client.CreateCellFromConfig(ctx, kukeonv1.CellFromConfigRequest{
		Config: cell.config, Name: cell.Name,
	})
	if err != nil {
		cell.Action, cell.Detail = DeclaredFailed, "create: "+err.Error()
		return
	}
	cell.Action = DeclaredCreated
	if !cell.Start {
		return
	}
	if _, err = client.StartCell(ctx, created.Cell); err != nil {
		cell.Action, cell.Detail = DeclaredFailed, "created, but did not start: "+err.Error()
		return
	}
	cell.Started = true
}

// cellLister reads the cells of each scope once.
type cellLister struct {
	client Client
	listed map[[3]string][]api.CellDoc
}

// classify sets cell.Action to DeclaredCreate, DeclaredExists or DeclaredTaken.
func (l *cellLister) classify(ctx context.Context, cell *DeclaredCell) error {
	realm, space, stack := cell.cellScope()
	key := [3]string{realm, space, stack}
	if l.listed == nil {
		l.listed = map[[3]string][]api.CellDoc{}
	}
	cells, ok := l.listed[key]
	if !ok {
		var err error
		if cells, err = l.client.ListCells(ctx, realm, space, stack); err != nil {
			return requestError("lookup", "cells of "+strings.Join(key[:], "/"), err)
		}
		l.listed[key] = cells
	}
	cell.Action = DeclaredCreate
	for _, doc := range cells {
		if doc.Metadata.Name != cell.Name {
			continue
		}
		if from, same := cellOrigin(doc, cell.config); !same {
			cell.Action, cell.Detail = DeclaredTaken, from
			return nil
		}
		cell.Action = DeclaredExists
		return nil
	}
	return nil
}

// cellOrigin describes what doc was created from and reports whether that is
// the Config md.
func cellOrigin(doc api.CellDoc, md api.CellConfigMetadata) (string, bool) {
	prov := doc.Spec.Provenance
	if prov == nil {
		// A cell without provenance still names its Config by its lineage
		// label, in its own scope.
		if name := doc.Metadata.Labels[cellconfig.LabelConfig]; name != "" {
			return "created from Config " + name, name == md.Name
		}
		return "not created from a Config", false
	}
	ref := prov.BindingRef
	if prov.BindingKind != api.BindingKindConfig {
		return fmt.Sprintf("created from %s %s", prov.BindingKind, ref.Name), false
	}
	want := api.CellConfigDoc{Metadata: md}
	got := api.CellConfigDoc{Metadata: api.CellConfigMetadata{
		Name: ref.Name, Realm: ref.Realm, Space: ref.Space, Stack: ref.Stack,
	}}
	wr, ws, wt := cellconfig.CellScope(want)
	gr, gs, gt := cellconfig.CellScope(got)
	same := ref.Name == md.Name && wr == gr && ws == gs && wt == gt
	return "created from Config " + ref.Name, same
}

// CellsErr reports the declared cells an applied outcome, or one it also
// applied, could not create or start; nil when there are none. The teams
// stay applied: the next apply creates the cells that are still missing.
func (o Outcome) CellsErr() error {
	var failed []string
	collect := func(out Outcome) {
		if out.Result == nil {
			return
		}
		for _, cell := range out.Result.Cells {
			if cell.Action == DeclaredFailed {
				failed = append(failed, cell.Name)
			}
		}
	}
	collect(o)
	for _, also := range o.Also {
		collect(also)
	}
	if len(failed) == 0 {
		return nil
	}
	command := "the apply"
	if o.Plan != nil {
		command = o.Plan.Command
	}
	return fmt.Errorf("%w: %s; the team is applied, and rerunning %s creates the cells that are still missing",
		errdefs.ErrTeamCells, strings.Join(failed, ", "), command)
}
