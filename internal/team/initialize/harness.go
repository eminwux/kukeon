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
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/util/buildinfo"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/compose"
	"github.com/eminwux/kukeon/pkg/team/config"
	"gopkg.in/yaml.v3"
)

// HarnessesDir is the directory of a source that holds its harnesses, one
// `<name>/harness.yaml` each. kukeon ships its harnesses there.
const HarnessesDir = "team/harnesses"

// RenderedHarness is one harness Blueprint rendered from a source, with its
// origin recorded, and the definitions it was rendered from.
type RenderedHarness struct {
	Name      string
	Blueprint *api.CellBlueprintDoc
	installed compose.Installed
}

// installedHarnesses lists the realm default's harness Blueprints: the
// realm-scoped Blueprints that carry an origin (issue #1731), by name.
func installedHarnesses(ctx context.Context, client Client) ([]api.CellBlueprintDoc, error) {
	listed, err := client.ListBlueprints(ctx, config.DefaultRealm, "", "")
	if err != nil {
		return nil, requestError("lookup", "blueprints", err)
	}
	var out []api.CellBlueprintDoc
	for _, bp := range listed {
		md := bp.Metadata
		if md.Origin != nil && md.Space == "" && md.Stack == "" {
			out = append(out, bp)
		}
	}
	slices.SortFunc(out, func(a, b api.CellBlueprintDoc) int {
		return compareStrings(a.Metadata.Name, b.Metadata.Name)
	})
	return out, nil
}

func compareStrings(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// InstalledHarnessNames lists the names of the installed harnesses.
func InstalledHarnessNames(ctx context.Context, client Client) ([]string, error) {
	installed, err := installedHarnesses(ctx, client)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(installed))
	for _, bp := range installed {
		names = append(names, bp.Metadata.Name)
	}
	return names, nil
}

// harnessTrees fetches the trees harness origins name, one per source and
// commit, and removes them on cleanup.
type harnessTrees struct {
	stage   identity
	stored  map[string]config.SourceSpec
	have    *fetched
	root    string
	trees   map[string]fs.FS
	cleanup func()
}

func newHarnessTrees(stage identity, stored map[string]config.SourceSpec, have *fetched) *harnessTrees {
	return &harnessTrees{
		stage: stage, stored: stored, have: have, trees: map[string]fs.FS{}, cleanup: func() {},
	}
}

// at returns the tree of source at commit: one already fetched, an injected
// one, or a fresh fetch.
func (h *harnessTrees) at(ctx context.Context, origin api.CellBlueprintOrigin) (fs.FS, error) {
	if h.have != nil && h.have.trees[origin.Source] != nil &&
		(h.have.injected || h.have.commits[origin.Source] == origin.Commit) {
		return h.have.trees[origin.Source], nil
	}
	key := origin.Source + "@" + origin.Commit
	if tree, ok := h.trees[key]; ok {
		return tree, nil
	}
	spec, ok := h.stored[origin.Source]
	if !ok {
		return nil, fmt.Errorf("%w: source %s, which a harness Blueprint was rendered from, is not stored",
			errdefs.ErrSourceNotFound, origin.Source)
	}
	if h.root == "" {
		root, err := os.MkdirTemp("", "kuke-harness-trees-*")
		if err != nil {
			return nil, err
		}
		h.root = root
		h.cleanup = func() { _ = os.RemoveAll(root) }
	}
	dir := filepath.Join(h.root, strconv.Itoa(len(h.trees)))
	if _, err := fetchStaged(ctx, h.stage, sourceOf(origin.Source, spec), origin.Commit, dir); err != nil {
		return nil, err
	}
	tree := os.DirFS(dir)
	h.trees[key] = tree
	return tree, nil
}

// checkInstalledNames fails, before anything is fetched or written, when a
// selected harness has no installed harness Blueprint: the error names it
// and lists the installed ones (issue #1731).
func checkInstalledNames(
	ctx context.Context, client Client, names []string, given map[string]compose.Installed,
) error {
	all, err := InstalledHarnessNames(ctx, client)
	if err != nil {
		return err
	}
	for name := range given {
		all = append(all, name)
	}
	slices.Sort(all)
	all = slices.Compact(all)
	for _, name := range names {
		if !slices.Contains(all, name) {
			return compose.NotInstalled(name, all)
		}
	}
	return nil
}

// loadInstalled reads the installed harness Blueprint of every name and the
// definitions at its origin (issue #1731). A name with no installed harness
// fails before anything is written, naming the installed ones; so does one
// a kuke of another version rendered. given are harnesses the command
// rendered itself and has not written yet (a dry run of init).
func loadInstalled(
	ctx context.Context, client Client, names []string, given map[string]compose.Installed, trees *harnessTrees,
) (map[string]compose.Installed, error) {
	out := map[string]compose.Installed{}
	for _, name := range names {
		if _, done := out[name]; done {
			continue
		}
		if installed, ok := given[name]; ok {
			out[name] = installed
			continue
		}
		got, err := lookupBlueprint(ctx, client, name, config.DefaultRealm)
		if err != nil {
			return nil, err
		}
		if !got.MetadataExists || got.Blueprint.Metadata.Origin == nil {
			all, listErr := InstalledHarnessNames(ctx, client)
			if listErr != nil {
				return nil, listErr
			}
			for given := range given {
				all = append(all, given)
			}
			slices.Sort(all)
			return nil, compose.NotInstalled(name, slices.Compact(all))
		}
		bp := got.Blueprint
		origin := *bp.Metadata.Origin
		// A Blueprint another kuke rendered may not fit what this one
		// composes: the team waits for it to be rendered again.
		if origin.KukeVersion != buildinfo.Version() {
			return nil, fmt.Errorf("%w: harness %s was rendered by kuke %s, and this is kuke %s; "+
				"run kuke harness update %s (kuke team init --upgrade renders every harness again)",
				errdefs.ErrHarnessStale, name, origin.KukeVersion, buildinfo.Version(), name)
		}
		tree, err := trees.at(ctx, origin)
		if err != nil {
			return nil, fmt.Errorf("harness %s: read it at its origin: %w", name, err)
		}
		out[name] = compose.Installed{Blueprint: &bp, Definitions: tree, Path: origin.Path}
	}
	return out, nil
}

// selectedHarnessNames lists the harnesses the team composes with: its
// effective list and every harness a role entry selects.
func selectedHarnessNames(effective config.Defaults, selections []compose.RoleHarnesses) []string {
	names := config.HarnessNames(effective.Harnesses)
	for _, s := range selections {
		for _, name := range s.Harnesses {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	return names
}

// RenderHarnesses renders every harness under team/harnesses of the tree
// fetched from source (issue #1731), or only the ones in names when it is
// set, each recorded with its origin: source, path, the commit the tree is
// at and the running kuke's version.
func RenderHarnesses(tree fs.FS, source, commit string, names []string) ([]RenderedHarness, error) {
	files, err := fs.Glob(tree, path.Join(HarnessesDir, "*", "harness.yaml"))
	if err != nil {
		return nil, err
	}
	var out []RenderedHarness
	for _, file := range files {
		dir := path.Dir(file)
		name := path.Base(dir)
		if names != nil && !slices.Contains(names, name) {
			continue
		}
		rendered, renderErr := renderHarness(tree, source, commit, dir)
		if renderErr != nil {
			return nil, renderErr
		}
		out = append(out, rendered)
	}
	for _, name := range names {
		if !slices.ContainsFunc(out, func(r RenderedHarness) bool { return r.Name == name }) {
			return nil, fmt.Errorf("harness %s: source %s has no %s/%s/harness.yaml", name, source, HarnessesDir, name)
		}
	}
	return out, nil
}

// renderHarness renders the harness in dir of tree and records its origin.
func renderHarness(tree fs.FS, source, commit, dir string) (RenderedHarness, error) {
	bp, err := compose.RenderHarness(tree, dir, compose.RenderOptions{Realm: config.DefaultRealm})
	if err != nil {
		return RenderedHarness{}, err
	}
	bp.Metadata.Origin = &api.CellBlueprintOrigin{
		Source: source, Path: dir, Commit: commit, KukeVersion: buildinfo.Version(),
	}
	return RenderedHarness{
		Name: bp.Metadata.Name, Blueprint: bp,
		installed: compose.Installed{Blueprint: bp, Definitions: tree, Path: dir},
	}, nil
}

// checkHarnessNames fails when a Blueprint without an origin holds the name
// of a rendered harness: it is not a harness Blueprint, and writing over it
// would destroy it (issue #1731).
func checkHarnessNames(ctx context.Context, client Client, rendered []RenderedHarness) error {
	for _, h := range rendered {
		got, err := lookupBlueprint(ctx, client, h.Name, config.DefaultRealm)
		if err != nil {
			return err
		}
		if got.MetadataExists && got.Blueprint.Metadata.Origin == nil {
			return fmt.Errorf("%w: blueprint %s in realm %s was not rendered from a harness; "+
				"delete it with kuke delete blueprint %s --realm %s before installing the harness %s",
				errdefs.ErrHarnessBlueprint, h.Name, config.DefaultRealm, h.Name, config.DefaultRealm, h.Name)
		}
	}
	return nil
}

// encodeHarnesses encodes rendered harness Blueprints as one YAML stream.
func encodeHarnesses(rendered []RenderedHarness) ([]byte, error) {
	var raw bytes.Buffer
	enc := yaml.NewEncoder(&raw)
	const yamlIndent = 2
	enc.SetIndent(yamlIndent)
	for _, h := range rendered {
		if err := enc.Encode(h.Blueprint); err != nil {
			return nil, err
		}
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return raw.Bytes(), nil
}

// harnessDocuments is what a team apply carries for the harnesses it
// installs (issue #1733): their Blueprints as one YAML stream, and their
// names. None gives nil.
func harnessDocuments(rendered []RenderedHarness) ([]byte, []string, error) {
	if len(rendered) == 0 {
		return nil, nil, nil
	}
	raw, err := encodeHarnesses(rendered)
	if err != nil {
		return nil, nil, fmt.Errorf("encode harness blueprints: %w", err)
	}
	names := make([]string, 0, len(rendered))
	for _, h := range rendered {
		names = append(names, h.Name)
	}
	return raw, names, nil
}

// writeHarnesses writes rendered harness Blueprints in one call.
func writeHarnesses(ctx context.Context, client Client, rendered []RenderedHarness) error {
	if len(rendered) == 0 {
		return nil
	}
	raw, err := encodeHarnesses(rendered)
	if err != nil {
		return err
	}
	response, err := client.ApplyHarnesses(ctx, kukeonv1.ApplyHarnessesRequest{RawYAML: raw})
	if err != nil {
		if errors.Is(err, errdefs.ErrDaemonMethodUnsupported) {
			return fmt.Errorf("kukeond apply: %w; nothing was written", errdefs.ErrDaemonMethodUnsupported)
		}
		return fmt.Errorf("write harness blueprints: %w", err)
	}
	for _, r := range response.Resources {
		if r.Error != "" {
			return fmt.Errorf("%w: blueprint %s: %s", errdefs.ErrHarnessBlueprint, r.Name, r.Error)
		}
	}
	return nil
}

// installedOf maps rendered harnesses to what composition takes.
func installedOf(rendered []RenderedHarness) map[string]compose.Installed {
	out := make(map[string]compose.Installed, len(rendered))
	for _, h := range rendered {
		out[h.Name] = h.installed
	}
	return out
}

// fetchKukeon fetches Source kukeon at pin's revision (the running kuke's,
// config.KukeonSource), or takes the injected tree from have. A stored
// Source kukeon gives the address and access, so the origin recorded
// resolves through it later. cleanup removes the fetched tree.
func fetchKukeon(
	ctx context.Context, client Client, have *fetched, stored map[string]config.SourceSpec, pin config.Source,
) (fs.FS, string, func(), error) {
	if have != nil && have.trees[config.KukeonSourceName] != nil {
		return have.trees[config.KukeonSourceName], have.commits[config.KukeonSourceName], func() {}, nil
	}
	root, err := os.MkdirTemp("", "kuke-harness-source-*")
	if err != nil {
		return nil, "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(root) }
	source := pin
	if spec, ok := stored[config.KukeonSourceName]; ok {
		source = sourceOf(config.KukeonSourceName, spec)
		source.Branch, source.Tag, source.Commit = pin.Branch, pin.Tag, pin.Commit
	}
	commit, err := fetchStaged(ctx, identityOf(client, config.DefaultRealm), source, "", root)
	if err != nil {
		cleanup()
		return nil, "", nil, err
	}
	return os.DirFS(root), commit, cleanup, nil
}

// renderShipped renders every harness kukeon ships, from Source kukeon at
// the running kuke's revision (issue #1731); the request that composes
// against them writes them (request.write). have, when it holds the kukeon
// tree, is read instead of fetching.
// cleanup removes the tree the rendered harnesses' definitions are read
// from; call it once nothing composes against them.
func renderShipped(
	ctx context.Context, client Client, have *fetched, stored map[string]config.SourceSpec,
) ([]RenderedHarness, func(), error) {
	tree, commit, cleanup, err := fetchKukeon(ctx, client, have, stored, config.KukeonSource())
	if err != nil {
		return nil, nil, fmt.Errorf("render harnesses: %w", err)
	}
	rendered, err := RenderHarnesses(tree, config.KukeonSourceName, commit, nil)
	if err == nil {
		err = checkHarnessNames(ctx, client, rendered)
	}
	if err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("render harnesses: %w", err)
	}
	return rendered, cleanup, nil
}
