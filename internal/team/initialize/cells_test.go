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
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/cellconfig"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/config"
)

// cellsFake is the fake daemon with cells: a cell it creates from a Config
// is listed from then on, stopped, with the Config's provenance; a cell it
// starts is Ready.
type cellsFake struct {
	*fakeClient

	requests  []kukeonv1.CellFromConfigRequest
	started   []string
	createErr map[string]error
	startErr  map[string]error
}

func newCellsFake(f *fakeClient) *cellsFake {
	return &cellsFake{fakeClient: f, createErr: map[string]error{}, startErr: map[string]error{}}
}

// configCell is a cell created from cfg in the team realm's default scope.
func configCell(name, cfg string, state api.CellState) api.CellDoc {
	return api.CellDoc{
		APIVersion: api.APIVersionV1Beta1, Kind: api.KindCell,
		Metadata: api.CellMetadata{Name: name, Labels: map[string]string{cellconfig.LabelConfig: cfg}},
		Spec: api.CellSpec{
			RealmID: "default", SpaceID: "default", StackID: "default",
			Provenance: &api.CellProvenance{
				BindingKind: api.BindingKindConfig,
				BindingRef:  api.CellBindingRef{Name: cfg, Realm: "default", Space: "default", Stack: "default"},
			},
		},
		Status: api.CellStatus{State: state},
	}
}

func (c *cellsFake) CreateCellFromConfig(
	_ context.Context, req kukeonv1.CellFromConfigRequest,
) (kukeonv1.CreateCellFromConfigResult, error) {
	c.requests = append(c.requests, req)
	if err := c.createErr[req.Name]; err != nil {
		return kukeonv1.CreateCellFromConfigResult{}, err
	}
	doc := configCell(req.Name, req.Config.Name, api.CellStateStopped)
	if req.Start {
		doc.Status.State = api.CellStateReady
	}
	c.cells = append(c.cells, doc)
	return kukeonv1.CreateCellFromConfigResult{CreateCellResult: kukeonv1.CreateCellResult{Cell: doc}}, nil
}

func (c *cellsFake) StartCell(_ context.Context, doc api.CellDoc) (kukeonv1.StartCellResult, error) {
	c.started = append(c.started, doc.Metadata.Name)
	if err := c.startErr[doc.Metadata.Name]; err != nil {
		return kukeonv1.StartCellResult{}, err
	}
	c.setState(doc.Metadata.Name, api.CellStateReady)
	return kukeonv1.StartCellResult{Cell: doc, Started: true}, nil
}

func (c *cellsFake) setState(name string, state api.CellState) {
	for i := range c.cells {
		if c.cells[i].Metadata.Name == name {
			c.cells[i].Status.State = state
		}
	}
}

func (c *cellsFake) created() []string {
	var out []string
	for _, req := range c.requests {
		out = append(out, req.Name+"<-"+req.Config.Name)
	}
	return out
}

// cellsTeam declares a role that renders two Configs, codex and claude, with
// the cells entries given.
func cellsTeam(entries string) []byte {
	return []byte("apiVersion: v1beta1\nkind: Team\nmetadata: {name: crew}\nspec:\n" +
		"  harnesses:\n" +
		"    - {name: codex, source: kukeon, path: team/harnesses/codex}\n" +
		"    - {name: claude, source: kukeon, path: team/harnesses/claude}\n" +
		"  roles:\n" +
		"    - name: dev\n      source: kukeon\n      path: team/roles/majordomo\n" +
		"      cells:\n" + entries)
}

const twoCells = "        - {name: crew-dev-0, harness: codex}\n" +
	"        - {name: crew-dev-1, harness: claude, start: true}\n"

func setupCells(t *testing.T) (*cellsFake, Options) {
	t.Helper()
	f := newFake()
	storeDefaults(t, f, addDefaults())
	c := newCellsFake(f)
	return c, Options{Client: c, Sources: sourceFS()}
}

func cellActions(cells []DeclaredCell) []string {
	var out []string
	for _, cell := range cells {
		out = append(out, cell.Name+"="+cell.Action)
	}
	return out
}

// TestDeclaredCellsApplyTwice: the first apply creates the declared cells
// from their Configs, after the documents applied, and starts the one marked
// start; applying the same team again — one cell running, one stopped —
// succeeds, creates nothing and touches neither.
func TestDeclaredCellsApplyTwice(t *testing.T) {
	c, opts := setupCells(t)
	raw := cellsTeam(twoCells)

	out, err := ApplyFile(t.Context(), opts, raw, "crew.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"crew-dev-0<-crew-dev-codex", "crew-dev-1<-crew-dev-claude"}; !slices.Equal(c.created(), want) {
		t.Fatalf("created = %v, want %v", c.created(), want)
	}
	for _, req := range c.requests {
		if req.Start || req.Config.Realm != "default" || req.Config.Space != "default" ||
			req.Config.Stack != "default" || len(req.Params) != 0 || req.Mode != "" {
			t.Fatalf("request is not kuke create cell --from-config: %+v", req)
		}
	}
	if !slices.Equal(c.started, []string{"crew-dev-1"}) {
		t.Fatalf("started = %v", c.started)
	}
	if got := cellActions(out.Result.Cells); !slices.Equal(got, []string{"crew-dev-0=created", "crew-dev-1=created"}) ||
		out.Result.Cells[0].Started || !out.Result.Cells[1].Started || out.CellsErr() != nil {
		t.Fatalf("result cells = %+v", out.Result.Cells)
	}
	if storedTeam(t, c.fakeClient, "crew").Spec.Roles[0].Cells[1].Start != true {
		t.Fatal("the stored Team lost the cells")
	}

	// crew-dev-1 runs, crew-dev-0 is stopped.
	requests, started := len(c.requests), len(c.started)
	out, err = ApplyFile(t.Context(), opts, raw, "crew.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.requests) != requests || len(c.started) != started {
		t.Fatalf("the second apply created or started a cell: %v %v", c.requests, c.started)
	}
	if got := cellActions(out.Result.Cells); !slices.Equal(got, []string{"crew-dev-0=exists", "crew-dev-1=exists"}) ||
		out.CellsErr() != nil {
		t.Fatalf("second apply cells = %v", got)
	}
}

// TestDeclaredCellsDryRun: the plan lists the cells to create and creates
// none.
func TestDeclaredCellsDryRun(t *testing.T) {
	c, opts := setupCells(t)
	opts.DryRun = true
	plan, err := ApplyFile(t.Context(), opts, cellsTeam(twoCells), "crew.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if got := cellActions(plan.Plan.Cells); !slices.Equal(got, []string{"crew-dev-0=create", "crew-dev-1=create"}) ||
		len(c.requests) != 0 || plan.Result != nil {
		t.Fatalf("dry run: cells=%v requests=%v", got, c.requests)
	}
}

// TestDeclaredCellsOutliveTheirEntries: re-applying the stored team, creating
// a deleted team again and removing the entries all leave the cells the first
// apply created as they are.
func TestDeclaredCellsOutliveTheirEntries(t *testing.T) {
	c, opts := setupCells(t)
	raw := cellsTeam(twoCells)
	if _, err := ApplyFile(t.Context(), opts, raw, "crew.yaml"); err != nil {
		t.Fatal(err)
	}
	requests := len(c.requests)
	// The stored team re-applied by name skips them.
	out, err := ApplyStored(t.Context(), opts, "crew", "")
	if err != nil ||
		len(c.requests) != requests || !slices.Equal(cellActions(out.Result.Cells),
		[]string{"crew-dev-0=exists", "crew-dev-1=exists"}) {
		t.Fatalf("apply crew: %v %v", err, c.requests)
	}

	// kuke delete team leaves the cells; creating the team again skips them.
	delete(c.teams, "crew")
	delete(c.statuses, "crew")
	if out, err = ApplyFile(t.Context(), opts, raw, "crew.yaml"); err != nil || len(c.requests) != requests ||
		!slices.Equal(cellActions(out.Result.Cells), []string{"crew-dev-0=exists", "crew-dev-1=exists"}) {
		t.Fatalf("re-created team: %v %v", err, c.requests)
	}

	// Removing the entries deletes no cell.
	if out, err = ApplyFile(t.Context(), opts, cellsTeam("        []\n"), "crew.yaml"); err != nil ||
		len(out.Result.Cells) != 0 || len(c.cells) != 2 {
		t.Fatalf("removed entries: %v cells=%d", err, len(c.cells))
	}
}

// TestDeclaredCellsResolveTheirConfig: a cell names its harness unless its
// role renders one Config; one the role does not render, or a missing
// harness for a role that renders two, fails before anything is written.
func TestDeclaredCellsResolveTheirConfig(t *testing.T) {
	for _, tc := range []struct{ name, entries, want string }{
		{"missing", "        - {name: crew-dev-0}\n", "spec.roles[0].cells[0].harness: role dev renders 2 Configs"},
		{
			"unrendered", "        - {name: crew-dev-0, harness: codex}\n        - {name: crew-dev-1, harness: opencode}\n",
			`spec.roles[0].cells[1].harness: role dev renders no Config for harness "opencode"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, opts := setupCells(t)
			_, err := ApplyFile(t.Context(), opts, cellsTeam(tc.entries), "crew.yaml")
			if err == nil || !strings.Contains(err.Error(), tc.want) || !errors.Is(err, errdefs.ErrInvalidTeam) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if len(c.writes) != 0 || len(c.requests) != 0 || len(c.teams) != 0 {
				t.Fatalf("writes = %v requests = %v", c.writes, c.requests)
			}
		})
	}

	// A role pinned to one harness renders one Config: no harness needed.
	c, opts := setupCells(t)
	raw := []byte("apiVersion: v1beta1\nkind: Team\nmetadata: {name: crew}\nspec:\n" +
		"  roles:\n    - name: rev\n      source: kukeon\n      path: team/roles/majordomo\n      harness: codex\n" +
		"      cells:\n        - {name: crew-rev-1}\n")
	if _, err := ApplyFile(t.Context(), opts, raw, "crew.yaml"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.created(), []string{"crew-rev-1<-crew-rev-codex"}) {
		t.Fatalf("created = %v", c.created())
	}
}

// TestDeclaredCellsTakenAndFailed: a name a cell of another Config holds is
// skipped with a warning; a cell that cannot be created or started leaves the
// team applied, is named with the reason, and the next apply creates what is
// still missing.
func TestDeclaredCellsTakenAndFailed(t *testing.T) {
	c, opts := setupCells(t)
	c.cells = []api.CellDoc{configCell("crew-dev-0", "other-dev-codex", api.CellStateReady)}
	c.createErr["crew-dev-1"] = errors.New("disk pressure")
	entries := twoCells + "        - {name: crew-dev-2, harness: codex, start: true}\n"
	c.startErr["crew-dev-2"] = errors.New("image missing")

	out, err := ApplyFile(t.Context(), opts, cellsTeam(entries), "crew.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cells := out.Result.Cells
	if got := cellActions(cells); !slices.Equal(got,
		[]string{"crew-dev-0=taken", "crew-dev-1=failed", "crew-dev-2=failed"}) {
		t.Fatalf("cells = %v", got)
	}
	if cells[0].Detail != "created from Config other-dev-codex" ||
		!strings.Contains(cells[1].Detail, "disk pressure") ||
		!strings.Contains(cells[2].Detail, "created, but did not start: image missing") {
		t.Fatalf("details = %+v", cells)
	}
	if storedTeam(t, c.fakeClient, "crew") == nil {
		t.Fatal("the team is not stored")
	}
	cellsErr := out.CellsErr()
	if !errors.Is(cellsErr, errdefs.ErrTeamCells) || !strings.Contains(cellsErr.Error(), "crew-dev-1, crew-dev-2") ||
		strings.Contains(cellsErr.Error(), "crew-dev-0") {
		t.Fatalf("CellsErr = %v", cellsErr)
	}

	delete(c.createErr, "crew-dev-1")
	if out, err = ApplyStored(t.Context(), opts, "crew", ""); err != nil {
		t.Fatal(err)
	}
	if got := cellActions(out.Result.Cells); !slices.Equal(got,
		[]string{"crew-dev-0=taken", "crew-dev-1=created", "crew-dev-2=exists"}) || out.CellsErr() != nil {
		t.Fatalf("retry cells = %v", got)
	}
}

// cellsFile is rootFile with two declared cells.
const cellsFile = `apiVersion: v1beta1
kind: Team
metadata: {name: authored}
spec:
  projectSource: {url: "https://example.test/owner/acme", branch: main}
  sources:
    - {name: kukeon, url: "https://example.test/owner/kukeon", branch: main, clonePath: /home/user/kukeon-src}
  roles:
    - name: dev
      source: kukeon
      path: team/roles/majordomo
      harness: codex
      needs: {image: [go, root]}
      cells:
        - {name: acme-dev-0}
        - {name: acme-dev-1, start: true}
`

// TestDeclaredCellsSurviveAnUpdate: kuke team update after a change to the
// role's Config succeeds while the declared cells exist, one running (and
// OutOfSync) and one stopped, and leaves both as they are. A declared cell
// that is missing makes the team not up to date.
func TestDeclaredCellsSurviveAnUpdate(t *testing.T) {
	g := setupGitTeams(t)
	c := newCellsFake(g.f)
	g.opts.Client = c
	g.write(g.project, map[string]string{teamFileName: cellsFile})
	g.add()
	if !slices.Equal(c.created(), []string{"acme-dev-0<-acme-dev-codex", "acme-dev-1<-acme-dev-codex"}) ||
		!slices.Equal(c.started, []string{"acme-dev-1"}) {
		t.Fatalf("created = %v started = %v", c.created(), c.started)
	}

	g.moveHarness("MOVED")
	g.f.diffs = map[string]kukeonv1.DiffCellFromConfigResult{
		"acme-dev-1": {ConfigFound: true, Reasons: []string{"image changed"}, ChangeType: "breaking"},
	}
	p := g.preview(g.update())
	if got := cellActions(p.Cells); !slices.Equal(got, []string{"acme-dev-0=exists", "acme-dev-1=exists"}) ||
		p.UpToDate {
		t.Fatalf("preview cells = %v upToDate=%v", got, p.UpToDate)
	}
	requests, started := len(c.requests), len(c.started)
	out := g.apply(p)
	if len(c.requests) != requests || len(c.started) != started || out.CellsErr() != nil {
		t.Fatalf("the update touched a declared cell: %v %v", c.requests, c.started)
	}
	if got := cellActions(out.Result.Cells); !slices.Equal(got, []string{"acme-dev-0=exists", "acme-dev-1=exists"}) {
		t.Fatalf("result cells = %v", got)
	}
	if want := []CellUpdate{{Cell: "default/default/default/acme-dev-1", Config: "acme-dev-codex", Action: CellRecreate}}; !slices.Equal(
		out.Cells,
		want,
	) {
		t.Fatalf("stale cells = %+v", out.Cells)
	}
	if after := g.preview(g.update()); !after.UpToDate {
		t.Fatalf("after the update: %v", documentNames(after))
	}

	// A declared cell deleted by hand is created by the next update.
	c.cells = slices.DeleteFunc(c.cells, func(doc api.CellDoc) bool { return doc.Metadata.Name == "acme-dev-0" })
	p = g.preview(g.update())
	if p.UpToDate || !slices.Equal(cellActions(p.Cells), []string{"acme-dev-0=create", "acme-dev-1=exists"}) {
		t.Fatalf("missing cell: upToDate=%v cells=%v", p.UpToDate, cellActions(p.Cells))
	}
	g.apply(p)
	if c.created()[len(c.requests)-1] != "acme-dev-0<-acme-dev-codex" {
		t.Fatalf("created = %v", c.created())
	}
}

// TestDeclaredCellsExport: kuke team export writes the declared cells back,
// and the export stores the same cells when applied again.
func TestDeclaredCellsExport(t *testing.T) {
	c, opts := setupCells(t)
	if _, err := ApplyFile(t.Context(), opts, cellsTeam(twoCells), "crew.yaml"); err != nil {
		t.Fatal(err)
	}
	raw, err := Export(t.Context(), c, "crew", ExportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	team, err := config.DecodeTeamDeclaration(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("export does not decode: %v\n%s", err, raw)
	}
	want := []config.RoleCell{
		{Name: "crew-dev-0", Harness: "codex"},
		{Name: "crew-dev-1", Harness: "claude", Start: true},
	}
	if len(team.Spec.Roles) != 1 || !slices.Equal(team.Spec.Roles[0].Cells, want) {
		t.Fatalf("exported cells:\n%s", raw)
	}
	before := slices.Clone(c.teams["crew"])
	if _, err = ApplyFile(t.Context(), opts, raw, "crew.yaml"); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, c.teams["crew"]) {
		t.Fatalf("re-applying the export changed the Team:\n%s\n---\n%s", before, c.teams["crew"])
	}
}
