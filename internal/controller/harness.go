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

package controller

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/eminwux/kukeon/internal/apischeme"
	"github.com/eminwux/kukeon/internal/apply/parser"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"gopkg.in/yaml.v3"
)

// ApplyHarnesses writes harness Blueprints (issue #1731): the documents `kuke
// team init` and `kuke harness update` render, each a CellBlueprint with an
// origin. Any other document refuses the whole call before anything is
// written. It holds the team lock, so no team apply composes against a
// harness Blueprint while it changes.
func (b *Exec) ApplyHarnesses(docs []parser.Document) (ApplyResult, error) {
	for _, doc := range docs {
		if doc.Kind != v1beta1.KindCellBlueprint || doc.CellBlueprintDoc == nil ||
			doc.CellBlueprintDoc.Metadata.Origin == nil {
			return ApplyResult{}, fmt.Errorf(
				"%w: document %d: a harness write carries only CellBlueprints with metadata.origin",
				errdefs.ErrHarnessBlueprint, doc.Index)
		}
	}
	release, err := b.runner.LockTeams()
	if err != nil {
		return ApplyResult{}, err
	}
	defer release()
	return b.applyDocuments(docs, "", TeamApply{harnesses: true})
}

// storedBlueprint reads the Blueprint stored at ref: whether there is one,
// and its origin when it is a harness Blueprint.
func (b *Exec) storedBlueprint(ref scopedRef) (bool, *v1beta1.CellBlueprintOrigin, error) {
	stored, err := b.runner.GetBlueprint(intmodel.CellBlueprint{Metadata: intmodel.CellBlueprintMetadata{
		Name: ref.Name, Realm: ref.Realm, Space: ref.Space, Stack: ref.Stack,
	}})
	if errors.Is(err, errdefs.ErrBlueprintNotFound) {
		return false, nil, nil
	} else if err != nil {
		return false, nil, fmt.Errorf("read blueprint %q: %w", ref.Name, err)
	}
	var doc struct {
		Metadata struct {
			Origin *v1beta1.CellBlueprintOrigin `yaml:"origin"`
		} `yaml:"metadata"`
	}
	if err = yaml.Unmarshal(stored.Document, &doc); err != nil {
		return false, nil, fmt.Errorf("decode blueprint %q: %w", ref.Name, err)
	}
	return true, doc.Metadata.Origin, nil
}

// checkHarnessWrites applies the harness Blueprint rules (issue #1731) to
// every CellBlueprint of a write, before anything is written:
//   - a document with metadata.origin is a harness Blueprint, written only by
//     ApplyHarnesses (kuke team init, kuke harness update), or by a team
//     apply that names it in extra.Harnesses (issue #1733);
//   - a document without one may not replace an installed harness Blueprint;
//   - ApplyHarnesses may not replace a Blueprint that is not a harness one;
//   - a team apply installs a harness only where its name is free. Where the
//     installed one has the same origin source and path it is kept, and kept
//     returns it so the apply leaves it as it is; any other Blueprint of that
//     name refuses the write.
func (b *Exec) checkHarnessWrites(docs []parser.Document, extra TeamApply) (map[scopedRef]bool, error) {
	kept := map[scopedRef]bool{}
	for _, doc := range docs {
		if doc.Kind != v1beta1.KindCellBlueprint || doc.CellBlueprintDoc == nil {
			continue
		}
		md := doc.CellBlueprintDoc.Metadata
		install := md.Origin != nil && !extra.harnesses && slices.Contains(extra.Harnesses, md.Name)
		if md.Origin != nil && !extra.harnesses && !install {
			return nil, fmt.Errorf("%w: blueprint %s carries metadata.origin: a harness Blueprint is written by "+
				"kuke team init or kuke harness update %s, not applied", errdefs.ErrHarnessBlueprint, md.Name, md.Name)
		}
		ref := scopedRefFromMetadata(md.Name, md.Realm, md.Space, md.Stack)
		found, stored, err := b.storedBlueprint(ref)
		if err != nil {
			return nil, err
		}
		switch {
		case install && found && stored != nil && sameOrigin(*md.Origin, *stored):
			kept[ref] = true
		case install && found:
			return nil, fmt.Errorf("%w: blueprint %s in realm %s was installed since the team was planned; "+
				"nothing was written; rerun to compose against it", errdefs.ErrHarnessBlueprint, md.Name, md.Realm)
		case !extra.harnesses && !install && found && stored != nil:
			return nil, fmt.Errorf("%w: blueprint %s in realm %s is the installed harness %s; change it with "+
				"kuke harness update %s", errdefs.ErrHarnessBlueprint, md.Name, md.Realm, md.Name, md.Name)
		case extra.harnesses && found && stored == nil:
			return nil, fmt.Errorf("%w: blueprint %s in realm %s is not a harness Blueprint (it has no "+
				"metadata.origin); rename or delete it, then install harness %s", errdefs.ErrHarnessBlueprint,
				md.Name, md.Realm, md.Name)
		}
	}
	return kept, nil
}

// sameOrigin reports whether two harness origins name one definition: the
// same Source and harness directory, whatever commit each was read at.
func sameOrigin(a, b v1beta1.CellBlueprintOrigin) bool {
	return a.Source == b.Source && path.Clean(a.Path) == path.Clean(b.Path)
}

// checkHarnessDelete refuses to delete an installed harness Blueprint that
// stored Configs still reference, naming them (issue #1731).
func (b *Exec) checkHarnessDelete(md intmodel.CellBlueprintMetadata) error {
	ref := scopedRefFromMetadata(md.Name, md.Realm, md.Space, md.Stack)
	found, origin, err := b.storedBlueprint(ref)
	if err != nil || !found || origin == nil {
		return err
	}
	users, err := b.configsUsing(ref)
	if err != nil {
		return err
	}
	if len(users) == 0 {
		return nil
	}
	return fmt.Errorf("%w: blueprint %s is the installed harness %s, and configs %s use it; "+
		"delete or recompose them first", errdefs.ErrHarnessBlueprint, md.Name, md.Name, strings.Join(users, ", "))
}

// configsUsing names the stored Configs whose blueprint is ref.
func (b *Exec) configsUsing(ref scopedRef) ([]string, error) {
	configs, err := b.runner.ListConfigs("", "", "")
	if err != nil {
		return nil, fmt.Errorf("list configs: %w", err)
	}
	var out []string
	for _, listed := range configs {
		stored, getErr := b.runner.GetConfig(listed)
		if errors.Is(getErr, errdefs.ErrConfigNotFound) {
			continue
		} else if getErr != nil {
			return nil, fmt.Errorf("read config %q: %w", listed.Metadata.Name, getErr)
		}
		doc, convErr := apischeme.ConvertCellConfigToExternal(stored)
		if convErr != nil {
			return nil, fmt.Errorf("decode config %q: %w", listed.Metadata.Name, convErr)
		}
		bp := doc.Spec.Blueprint
		if scopedRefFromMetadata(bp.Name, bp.Realm, bp.Space, bp.Stack) == ref {
			out = append(out, doc.Metadata.Name)
		}
	}
	slices.Sort(out)
	return out, nil
}

// harnessSourceUsers names the harness Blueprints of realm rendered from
// the Source name (issue #1731).
func (b *Exec) harnessSourceUsers(name, realm string) ([]string, error) {
	listed, err := b.runner.ListBlueprints(realm, "", "")
	if err != nil {
		return nil, fmt.Errorf("list blueprints: %w", err)
	}
	var out []string
	for _, bp := range listed {
		if bp.Metadata.Origin != nil && bp.Metadata.Origin.Source == name {
			out = append(out, "harness blueprint "+bp.Metadata.Name)
		}
	}
	slices.Sort(out)
	return out, nil
}
