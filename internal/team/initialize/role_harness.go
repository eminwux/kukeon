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
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/gitcred"
	model "github.com/eminwux/kukeon/pkg/api/model/kuketeams"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/compose"
	"github.com/eminwux/kukeon/pkg/team/config"
)

// roleDefinition is a role's definition of a harness (role.yaml).
type roleDefinition = model.HarnessDefinition

// definitionSite is where a harness is defined: a stored Source, its
// address, and the harness directory in it.
type definitionSite struct {
	source, url, path string
}

func (d definitionSite) String() string {
	return "source " + d.source + ", path " + d.path
}

// same reports whether two sites are one definition: the same repository,
// by the Source same-repository rule, and the same path. The ref is not part
// of the identity (issue #1733).
func (d definitionSite) same(other definitionSite) bool {
	repo := d.source == other.source
	if d.url != "" && other.url != "" {
		repo = gitcred.SameRepository(d.url, other.url)
	}
	return repo && path.Clean(d.path) == path.Clean(other.path)
}

// roleHarnesses resolves the harnesses the team's role entries select
// against the installed ones (issue #1733). A selected harness a role defines
// is rendered from its definition when the name is free, referenced when
// the installed one has the same definition, and refused when it has
// another. A selected harness with no definition must be installed.
type roleHarnesses struct {
	ctx       context.Context
	client    Client
	stage     identity
	team      string
	effective config.Defaults
	stored    map[string]config.SourceSpec
	trees     *fetched
	given     map[string]compose.Installed
	// rendered are the harnesses this plan installs, by name, and the site
	// each was defined at.
	rendered []RenderedHarness
	sites    map[string]definitionSite
	// definedBy names the role whose definition installs each harness.
	definedBy map[string]string
	notes     []string
	// own are trees fetched for definitions in another Source, by name.
	own     map[string]fetchedTree
	root    string
	cleanup func()
}

type fetchedTree struct {
	tree   fs.FS
	commit string
}

// resolve walks the selections and returns the harnesses to install, with
// the plan notes that name them. cleanup removes any tree fetched for a
// definition; call it once nothing composes against the harnesses.
func (r *roleHarnesses) resolve(selections []compose.RoleHarnesses) error {
	r.sites, r.definedBy, r.own = map[string]definitionSite{}, map[string]string{}, map[string]fetchedTree{}
	r.cleanup = func() {}
	for _, s := range selections {
		for _, name := range s.Harnesses {
			if err := r.one(s, name); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *roleHarnesses) one(s compose.RoleHarnesses, name string) error {
	role := s.Role.Name
	def, defined := s.Definitions[name]
	installed, origin, err := r.installed(name)
	if err != nil {
		return err
	}
	if !defined {
		if installed {
			return nil
		}
		names, listErr := r.installedNames()
		if listErr != nil {
			return listErr
		}
		return compose.NoDefinition(role, name, names)
	}
	want, err := r.site(s, name, def)
	if err != nil {
		return err
	}
	if installed {
		have := r.originSite(origin)
		if !want.same(have) {
			return conflict(role, name, want, have, "the installed harness is defined")
		}
		return nil
	}
	if have, ok := r.sites[name]; ok {
		if !want.same(have) {
			return conflict(role, name, want, have, "role "+r.definedBy[name]+", which installs it, defines it")
		}
		return nil
	}
	tree, commit, err := r.tree(s, def)
	if err != nil {
		return fmt.Errorf("role %s: harness %s: %w", role, name, err)
	}
	rendered, err := renderHarness(tree, want.source, commit, path.Clean(def.Path))
	if err != nil {
		return fmt.Errorf("role %s: harness %s (%s): %w", role, name, want, err)
	}
	if rendered.Name != name {
		return fmt.Errorf("role %s: harness %s: %s defines harness %q, not %q",
			role, name, want, rendered.Name, name)
	}
	if err = checkHarnessNames(r.ctx, r.client, []RenderedHarness{rendered}); err != nil {
		return err
	}
	r.rendered = append(r.rendered, rendered)
	r.sites[name], r.definedBy[name] = want, role
	r.notes = append(r.notes, fmt.Sprintf("installs harness %s (%s, %s), defined by role %s (%s:%s)",
		name, want.source, want.path, role, s.Role.Source, s.Role.Path))
	return nil
}

// conflict is the error for a role whose definition differs from the one
// another names: it names the role and both definitions.
func conflict(role, name string, want, have definitionSite, other string) error {
	return fmt.Errorf("%w: role %s defines harness %s at %s, but %s at %s; "+
		"a role cannot change an installed harness",
		errdefs.ErrHarnessDefinition, role, name, want, other, have)
}

// installed reports whether name has a harness Blueprint, given or stored,
// and its origin.
func (r *roleHarnesses) installed(name string) (bool, api.CellBlueprintOrigin, error) {
	if given, ok := r.given[name]; ok && given.Blueprint != nil {
		var origin api.CellBlueprintOrigin
		if o := given.Blueprint.Metadata.Origin; o != nil {
			origin = *o
		}
		return true, origin, nil
	}
	got, err := lookupBlueprint(r.ctx, r.client, name, config.DefaultRealm)
	if err != nil {
		return false, api.CellBlueprintOrigin{}, err
	}
	if !got.MetadataExists || got.Blueprint.Metadata.Origin == nil {
		return false, api.CellBlueprintOrigin{}, nil
	}
	return true, *got.Blueprint.Metadata.Origin, nil
}

// installedNames lists the installed harnesses and the ones given.
func (r *roleHarnesses) installedNames() ([]string, error) {
	all, err := InstalledHarnessNames(r.ctx, r.client)
	if err != nil {
		return nil, err
	}
	all = append(all, slices.Collect(maps.Keys(r.given))...)
	slices.Sort(all)
	return slices.Compact(all), nil
}

// originSite is where an installed harness was rendered from.
func (r *roleHarnesses) originSite(origin api.CellBlueprintOrigin) definitionSite {
	return definitionSite{source: origin.Source, url: r.stored[origin.Source].URL, path: origin.Path}
}

// site is where a role's definition of name points: the Source it names, or
// the role's own.
func (r *roleHarnesses) site(
	s compose.RoleHarnesses, name string, def roleDefinition,
) (definitionSite, error) {
	if def.Source == "" {
		source, ok := r.roleSource(s.Role.Source)
		if !ok {
			return definitionSite{}, fmt.Errorf("role %s: harness %s: role source %s is not resolved",
				s.Role.Name, name, s.Role.Source)
		}
		stored := storedName(source, r.team, source.Name == config.ProjectSourceName)
		return definitionSite{source: stored, url: source.URL, path: path.Clean(def.Path)}, nil
	}
	spec, ok := r.stored[def.Source]
	if !ok {
		return definitionSite{}, fmt.Errorf("%w: role %s: harness %s: definition names source %s, which is "+
			"not stored; store it with kuke create source %s --url ADDRESS",
			errdefs.ErrSourceNotFound, s.Role.Name, name, def.Source, def.Source)
	}
	return definitionSite{source: def.Source, url: spec.URL, path: path.Clean(def.Path)}, nil
}

// roleSource is the effective source of alias.
func (r *roleHarnesses) roleSource(alias string) (config.Source, bool) {
	for _, source := range r.effective.Sources {
		if source.Name == alias {
			return source, true
		}
	}
	return config.Source{}, false
}

// tree is the tree a definition is read from, and its commit: the role's
// own source at the ref the team reads the role at, or the named Source at
// its ref.
func (r *roleHarnesses) tree(s compose.RoleHarnesses, def roleDefinition) (fs.FS, string, error) {
	if def.Source == "" {
		tree := r.trees.trees[s.Role.Source]
		if tree == nil {
			return nil, "", fmt.Errorf("role source %s was not read", s.Role.Source)
		}
		return tree, r.trees.commits[s.Role.Source], nil
	}
	if got, ok := r.own[def.Source]; ok {
		return got.tree, got.commit, nil
	}
	// A test or embedder supplies the trees: nothing is fetched.
	if r.trees.injected {
		tree := r.trees.trees[def.Source]
		if tree == nil {
			return nil, "", fmt.Errorf("source %s was not supplied", def.Source)
		}
		return tree, r.trees.commits[def.Source], nil
	}
	if r.root == "" {
		root, err := os.MkdirTemp("", "kuke-role-harness-*")
		if err != nil {
			return nil, "", err
		}
		r.root = root
		r.cleanup = func() { _ = os.RemoveAll(root) }
	}
	dir := filepath.Join(r.root, strconv.Itoa(len(r.own)))
	commit, err := fetchStaged(r.ctx, r.stage, sourceOf(def.Source, r.stored[def.Source]), "", dir)
	if err != nil {
		return nil, "", err
	}
	got := fetchedTree{tree: os.DirFS(dir), commit: commit}
	r.own[def.Source] = got
	return got.tree, got.commit, nil
}

// installedFor is given with the harnesses this plan installs added.
func (r *roleHarnesses) installedFor() map[string]compose.Installed {
	out := maps.Clone(r.given)
	if out == nil {
		out = map[string]compose.Installed{}
	}
	maps.Copy(out, installedOf(r.rendered))
	return out
}
