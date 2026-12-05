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
	"os"
	"path"
	"slices"
	"strings"

	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/config"
)

// harnessRefresh is what kuke team init --upgrade rendered again (issue
// #1731): the Blueprints that changed, to write, a note for each harness it could not
// render, and cleanup for the trees the rendered definitions are read from.
type harnessRefresh struct {
	rendered []RenderedHarness
	warnings []string
	cleanup  func()
}

// notes are the refresh's remarks: which harnesses it rendered again, and
// the warnings.
func (r *harnessRefresh) notes(dryRun bool) []string {
	var out []string
	if len(r.rendered) > 0 {
		names := make([]string, 0, len(r.rendered))
		for _, h := range r.rendered {
			names = append(names, h.Name)
		}
		slices.Sort(names)
		verb := "rendered again"
		if dryRun {
			verb = "would be rendered again"
		}
		out = append(out, fmt.Sprintf("harnesses %s: %s", verb, strings.Join(names, ", ")))
	}
	return append(out, r.warnings...)
}

// add keeps a harness rendered again unless it is what is installed: the
// same source, path, commit and kuke version render the same Blueprint.
func (r *harnessRefresh) add(rendered RenderedHarness, installed *api.CellBlueprintOrigin) {
	if installed != nil && *installed == *rendered.Blueprint.Metadata.Origin {
		return
	}
	r.rendered = append(r.rendered, rendered)
}

// isShipped reports whether origin is a harness kukeon ships: one under
// team/harnesses of Source kukeon.
func isShipped(origin api.CellBlueprintOrigin) bool {
	return origin.Source == config.KukeonSourceName && path.Dir(origin.Path) == HarnessesDir
}

// refreshHarnesses renders every installed harness Blueprint again: the
// harnesses kukeon ships at pin's revision of Source kukeon (installing any
// newly shipped one), and any other at its recorded commit. A harness that
// does not render is left as it is, with a warning naming it and kuke
// harness update NAME. stored are the Sources as this upgrade leaves them.
func refreshHarnesses(
	ctx context.Context, opts InitOptions, stored map[string]config.SourceSpec, pin config.Source,
) (harnessRefresh, error) {
	out := harnessRefresh{cleanup: func() {}}
	installed, err := installedHarnesses(ctx, opts.Client)
	if err != nil {
		return out, err
	}
	warn := func(name string, cause error) {
		out.warnings = append(out.warnings, fmt.Sprintf(
			"warning: harness %s was not rendered again (%v); its Blueprint is unchanged: "+
				"run kuke harness update %s", name, cause, name))
	}
	have := injectedSources(opts.Sources)
	var cleanups []func()
	out.cleanup = func() {
		for _, c := range cleanups {
			c()
		}
	}

	tree, commit, cleanup, fetchErr := fetchKukeon(ctx, opts.Client, have, stored, pin)
	if fetchErr == nil {
		cleanups = append(cleanups, cleanup)
	}
	done := map[string]bool{}
	for _, bp := range installed {
		if !isShipped(*bp.Metadata.Origin) {
			continue
		}
		done[bp.Metadata.Name] = true
		if fetchErr != nil {
			warn(bp.Metadata.Name, fetchErr)
			continue
		}
		rendered, renderErr := renderHarness(tree, config.KukeonSourceName, commit, bp.Metadata.Origin.Path)
		if renderErr != nil {
			warn(bp.Metadata.Name, renderErr)
			continue
		}
		out.add(rendered, bp.Metadata.Origin)
	}
	// A harness this revision ships that is not installed yet.
	if fetchErr == nil {
		added, addErr := newlyShipped(ctx, opts.Client, tree, commit, done)
		if addErr != nil {
			return out, addErr
		}
		out.rendered = append(out.rendered, added...)
	}

	for _, bp := range installed {
		origin := *bp.Metadata.Origin
		if isShipped(origin) {
			continue
		}
		rendered, renderErr := renderAtCommit(ctx, opts, have, stored, origin, &cleanups)
		if renderErr != nil {
			warn(bp.Metadata.Name, renderErr)
			continue
		}
		out.add(rendered, bp.Metadata.Origin)
	}
	return out, nil
}

// newlyShipped renders the harnesses of the kukeon tree that are not done.
// One whose name a Blueprint without an origin holds is not installed.
func newlyShipped(
	ctx context.Context, client Client, tree fs.FS, commit string, done map[string]bool,
) ([]RenderedHarness, error) {
	all, err := RenderHarnesses(tree, config.KukeonSourceName, commit, nil)
	if err != nil {
		// A shipped harness that does not render at this revision is warned
		// about through the installed ones; a new one waits for the next.
		return nil, nil //nolint:nilerr // the installed harnesses carry the warning
	}
	var out []RenderedHarness
	for _, h := range all {
		if !done[h.Name] {
			out = append(out, h)
		}
	}
	if err = checkHarnessNames(ctx, client, out); err != nil {
		return nil, err
	}
	return out, nil
}

// renderAtCommit renders a harness again from its Source at its recorded
// commit.
func renderAtCommit(
	ctx context.Context, opts InitOptions, have *fetched, stored map[string]config.SourceSpec,
	origin api.CellBlueprintOrigin, cleanups *[]func(),
) (RenderedHarness, error) {
	if have != nil && have.injected && have.trees[origin.Source] != nil {
		return renderHarness(have.trees[origin.Source], origin.Source, origin.Commit, origin.Path)
	}
	spec, ok := stored[origin.Source]
	if !ok {
		return RenderedHarness{}, fmt.Errorf("source %s is not stored", origin.Source)
	}
	root, err := os.MkdirTemp("", "kuke-harness-refresh-*")
	if err != nil {
		return RenderedHarness{}, err
	}
	*cleanups = append(*cleanups, func() { _ = os.RemoveAll(root) })
	commit, err := fetchStaged(ctx, identityOf(opts.Client, config.DefaultRealm),
		sourceOf(origin.Source, spec), origin.Commit, root)
	if err != nil {
		return RenderedHarness{}, err
	}
	return renderHarness(os.DirFS(root), origin.Source, commit, origin.Path)
}
