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

package compose

import (
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/eminwux/kukeon/internal/errdefs"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/component"
	"github.com/eminwux/kukeon/pkg/team/config"
	"github.com/eminwux/kukeon/pkg/team/connector"
	"github.com/eminwux/kukeon/pkg/team/harness"
	"github.com/eminwux/kukeon/team/components"
	"github.com/eminwux/kukeon/team/connectors"
)

// RenderOptions are what rendering a harness Blueprint reads besides the
// harness definition.
type RenderOptions struct {
	// Realm is the realm the Blueprint is stored in.
	Realm string
	// Components overrides the bundled component library; nil selects the
	// library shipped with kuke.
	Components fs.FS
	// Connectors overrides the bundled connector catalog; nil selects the
	// catalog shipped with kuke.
	Connectors fs.FS
}

// RenderHarness renders the harness Blueprint of the harness in directory dir
// of definitions (issue #1731): its harness.yaml and images.yaml, the
// component library and the connector catalog. Nothing in it comes from a
// team, so `kuke team init` renders it once and teams select it by name. The
// caller records the origin.
func RenderHarness(definitions fs.FS, dir string, opts RenderOptions) (*api.CellBlueprintDoc, error) {
	if opts.Realm == "" {
		opts.Realm = defaultScope
	}
	if !config.ValidScopeName(opts.Realm) {
		return nil, fmt.Errorf("realm %q: invalid realm name", opts.Realm)
	}
	h, err := harness.Load(definitions, dir)
	if err != nil {
		return nil, err
	}
	if !config.ValidName(h.Metadata.Name) {
		return nil, fmt.Errorf("%s/harness.yaml: invalid harness name %q", dir, h.Metadata.Name)
	}
	images, err := harness.LoadCatalog(definitions, dir, h.Metadata.Name)
	if err != nil {
		return nil, err
	}
	library := opts.Components
	if library == nil {
		library = components.FS
	}
	catalogFS := opts.Connectors
	if catalogFS == nil {
		catalogFS = connectors.FS
	}
	catalog, err := connector.Load(catalogFS)
	if err != nil {
		return nil, fmt.Errorf("connector catalog: %w", err)
	}
	lib, err := component.Load(library, catalog.Components()...)
	if err != nil {
		return nil, fmt.Errorf("component library: %w", err)
	}
	bp, err := render(h, images, lib, catalog, opts.Realm)
	if err != nil {
		return nil, fmt.Errorf("harness %s: %w", h.Metadata.Name, err)
	}
	return bp, nil
}

// checkInstalled fails when a selected harness has no installed Blueprint,
// naming it and the installed ones.
func checkInstalled(selected []config.Harness, installed map[string]Installed) error {
	for _, h := range selected {
		if got, ok := installed[h.Name]; !ok || got.Blueprint == nil {
			return NotInstalled(h.Name, slices.Sorted(maps.Keys(installed)))
		}
	}
	return nil
}

// NotInstalled is the error for a harness name with no installed harness
// Blueprint: it names the harness and lists the installed ones.
func NotInstalled(name string, installed []string) error {
	list := "none"
	if len(installed) > 0 {
		list = strings.Join(installed, ", ")
	}
	return fmt.Errorf("%w: harness %q is not installed (installed: %s); kuke team init installs the shipped harnesses",
		errdefs.ErrHarnessNotInstalled, name, list)
}
