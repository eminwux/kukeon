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

package compose_test

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/team/compose"
	"github.com/eminwux/kukeon/pkg/team/config"
)

// harnessesDir is where a source keeps its harnesses.
const harnessesDir = "team/harnesses"

// install renders every harness under team/harnesses of the kukeon source in
// opts, as kuke team init does, and installs it, unless opts names its
// installed harnesses already.
func install(t testing.TB, opts compose.Options) compose.Options {
	t.Helper()
	opts, _ = installed(t, opts)
	return opts
}

// installed is install, with the error each harness that did not render
// failed with, by directory name.
func installed(t testing.TB, opts compose.Options) (compose.Options, map[string]error) {
	t.Helper()
	failed := map[string]error{}
	if opts.Harnesses != nil {
		return opts, failed
	}
	opts.Harnesses = map[string]compose.Installed{}
	// The kukeon source first: kuke team init renders the shipped harnesses
	// from it; another source's harnesses stand in when it has none.
	names := slices.Sorted(maps.Keys(opts.Sources))
	if i := slices.Index(names, config.KukeonSourceName); i > 0 {
		names = append([]string{config.KukeonSourceName}, slices.Delete(names, i, i+1)...)
	}
	for _, name := range names {
		tree := opts.Sources[name]
		dirs, err := fs.Glob(tree, path.Join(harnessesDir, "*", "harness.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range dirs {
			dir := path.Dir(file)
			if _, done := opts.Harnesses[path.Base(dir)]; done {
				continue
			}
			bp, renderErr := compose.RenderHarness(tree, dir, compose.RenderOptions{
				Realm: opts.Scope.Realm, Components: opts.Components, Connectors: opts.Connectors,
			})
			if renderErr != nil {
				// kuke team init would have failed to install it.
				failed[path.Base(dir)] = renderErr
				continue
			}
			opts.Harnesses[bp.Metadata.Name] = compose.Installed{Blueprint: bp, Definitions: tree, Path: dir}
		}
	}
	return opts, failed
}

// composeInstalled composes with the harnesses of opts installed.
func composeInstalled(
	t testing.TB, cfg *config.TeamDefaults, team *config.Team, opts compose.Options,
) (*compose.Result, error) {
	t.Helper()
	opts, failed := installed(t, opts)
	result, err := compose.Compose(cfg, team, opts)
	// A harness whose definition does not render is not installed: report
	// what rendering it failed with, as kuke team init would have.
	if errors.Is(err, errdefs.ErrHarnessNotInstalled) {
		for name, renderErr := range failed {
			if strings.Contains(err.Error(), fmt.Sprintf("harness %q", name)) {
				return nil, renderErr
			}
		}
	}
	return result, err
}
