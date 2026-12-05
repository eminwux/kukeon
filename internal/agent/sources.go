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

package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/eminwux/kukeon/internal/cellconfig"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/util/naming"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/compose"
	"github.com/eminwux/kukeon/pkg/team/config"
)

// Sources of a New agent (issue #1916). Each picked stored Source is copied
// into the new Config's spec.sources, next to the template's own entries,
// and the one marked as the project sets PROJECT_DIR and the starting
// directory (INITIAL_PATH).

// The blueprint parameters the project sets.
const (
	projectParameter     = "PROJECT_DIR"
	initialPathParameter = "INITIAL_PATH"
)

// checkPicks refuses, before anything is read, a Source picked twice, a
// name that is not one path segment and a project that is not picked.
func checkPicks(req Request) error {
	seen := make(map[string]bool, len(req.Sources))
	for _, name := range req.Sources {
		if !naming.IsValidName(name) {
			return fmt.Errorf("%w: source %q: a Source name is one path segment (%s)",
				errdefs.ErrConfig, name, naming.NamePattern)
		}
		if seen[name] {
			return fmt.Errorf("%w: source %q is picked twice", errdefs.ErrConfig, name)
		}
		seen[name] = true
	}
	if req.Project != "" && !seen[req.Project] {
		return fmt.Errorf("%w: project %q is not one of the picked sources; pick it as a source too",
			errdefs.ErrConfig, req.Project)
	}
	return nil
}

// pickedSources reads the picked stored Sources of realm default, the realm
// kuke create source stores them in, and returns them as spec.sources
// entries in the order picked. An unknown name is refused.
func pickedSources(ctx context.Context, c kukeonv1.Client, names []string) ([]v1beta1.CellConfigSource, error) {
	out := make([]v1beta1.CellConfigSource, 0, len(names))
	for _, name := range names {
		got, err := c.GetSource(ctx, kukeonv1.SourceRef{Name: name, Realm: config.DefaultRealm})
		if err != nil && !errors.Is(err, errdefs.ErrSourceNotFound) {
			return nil, fmt.Errorf("source %q: %w", name, err)
		}
		if err != nil || !got.Exists {
			return nil, fmt.Errorf(
				"%w: %q is not stored in realm %s; store it with kuke create source %s --url <address>",
				errdefs.ErrSourceNotFound,
				name,
				config.DefaultRealm,
				name,
			)
		}
		var doc v1beta1.SourceDoc
		if err = config.DecodeStrict(bytes.NewReader(got.Document), &doc); err != nil {
			return nil, fmt.Errorf("stored source %s: %w", name, err)
		}
		out = append(out, compose.StoredSourceEntry(name, doc.Spec))
	}
	return out, nil
}

// templateBlueprint reads the Blueprint the template's Config instantiates.
func templateBlueprint(ctx context.Context, c kukeonv1.Client, template v1beta1.CellConfigDoc) (
	v1beta1.CellBlueprintDoc, error,
) {
	ref := template.Spec.Blueprint
	got, err := c.GetBlueprint(ctx, v1beta1.CellBlueprintDoc{Metadata: v1beta1.CellBlueprintMetadata{
		Name: ref.Name, Realm: ref.Realm, Space: ref.Space, Stack: ref.Stack,
	}})
	if err != nil && !errors.Is(err, errdefs.ErrBlueprintNotFound) {
		return v1beta1.CellBlueprintDoc{}, err
	}
	if err != nil || !got.MetadataExists {
		return v1beta1.CellBlueprintDoc{}, fmt.Errorf("%w: blueprint %s of %s (run kuke team init --reapply)",
			errdefs.ErrBlueprintNotFound, ref.Name, template.Metadata.Name)
	}
	return got.Blueprint, nil
}

var parameterRef = regexp.MustCompile(`\$\{([A-Za-z0-9_]+)\}`)

// sourcesRoot is the root of the Blueprint's sources list, its ${PARAM}s
// filled from values, then from the parameter defaults.
func sourcesRoot(bp v1beta1.CellBlueprintDoc, values map[string]string) (string, error) {
	root := ""
	for _, ctr := range bp.Spec.Cell.Containers {
		if ctr.Sources != nil {
			root = ctr.Sources.Root
			break
		}
	}
	if strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("%w: blueprint %s declares no sources list, so its agents cannot clone sources",
			errdefs.ErrConfig, bp.Metadata.Name)
	}
	defaults := map[string]string{}
	for _, p := range bp.Spec.Parameters {
		if p.Default != nil {
			defaults[p.Name] = *p.Default
		}
	}
	for range 8 {
		if !strings.Contains(root, "${") {
			break
		}
		root = parameterRef.ReplaceAllStringFunc(root, func(ref string) string {
			name := parameterRef.FindStringSubmatch(ref)[1]
			if v, ok := values[name]; ok {
				return v
			}
			return defaults[name]
		})
	}
	root = path.Clean(strings.TrimSpace(root))
	if strings.Contains(root, "${") || !path.IsAbs(root) {
		return "", fmt.Errorf("%w: blueprint %s: the sources root does not resolve to an absolute path",
			errdefs.ErrConfig, bp.Metadata.Name)
	}
	return root, nil
}

// declares reports whether the Blueprint declares a top-level parameter.
func declares(bp v1beta1.CellBlueprintDoc, name string) bool {
	return slices.ContainsFunc(bp.Spec.Parameters, func(p v1beta1.CellBlueprintParameter) bool {
		return p.Name == name
	})
}

// withSources adds the picked entries to spec, after the template's own,
// and points PROJECT_DIR and INITIAL_PATH at the project's checkout. An entry
// named like one of the template's, or cloned where one of them is, is
// refused. spec's slices and maps are copied, not changed.
func withSources(
	spec v1beta1.CellConfigSpec, bp v1beta1.CellBlueprintDoc, picked []v1beta1.CellConfigSource, project string,
) (v1beta1.CellConfigSpec, error) {
	root, err := sourcesRoot(bp, spec.Values)
	if err != nil {
		return spec, err
	}
	taken := map[string]string{}
	for _, own := range spec.Sources {
		target, targetErr := cellconfig.SourceTarget(root, own)
		if targetErr != nil {
			return spec, targetErr
		}
		taken[own.Name] = target
	}
	projectDir := ""
	for _, entry := range picked {
		if _, clash := taken[entry.Name]; clash {
			return spec, fmt.Errorf("%w: source %q: the template already has a sources entry of that name",
				errdefs.ErrConfig, entry.Name)
		}
		target, targetErr := cellconfig.SourceTarget(root, entry)
		if targetErr != nil {
			return spec, targetErr
		}
		for other, at := range taken {
			if at == target {
				return spec, fmt.Errorf("%w: source %q would be cloned at %s, where the template's %q is",
					errdefs.ErrConfig, entry.Name, target, other)
			}
		}
		if entry.Name == project {
			projectDir = target
		}
	}
	out := spec
	out.Sources = append(slices.Clone(spec.Sources), picked...)
	if err = cellconfig.ValidateSources(out.Sources); err != nil {
		return spec, err
	}
	if projectDir != "" {
		values := maps.Clone(spec.Values)
		if values == nil {
			values = map[string]string{}
		}
		if declares(bp, projectParameter) {
			values[projectParameter] = projectDir
		}
		if declares(bp, initialPathParameter) {
			values[initialPathParameter] = projectDir
		}
		out.Values = values
	}
	return out, nil
}
