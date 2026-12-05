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
	"slices"
	"strings"

	"github.com/eminwux/kukeon/internal/apischeme"
	"github.com/eminwux/kukeon/internal/cellconfig"
	"github.com/eminwux/kukeon/internal/errdefs"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/config"
)

// Document actions of an update preview.
const (
	DocumentCreate = "create"
	DocumentUpdate = "update"
	DocumentDelete = "delete"
)

// document is one document an update changes, unmasked: it never leaves this
// package. A side is empty when the document does not exist there.
type document struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Scope  string `json:"scope"`
	Before []byte `json:"before"`
	After  []byte `json:"after"`
}

func (d document) action() string {
	switch {
	case len(d.Before) == 0:
		return DocumentCreate
	case len(d.After) == 0:
		return DocumentDelete
	default:
		return DocumentUpdate
	}
}

// docKey identifies a Config or blueprint in its scope.
type docKey struct{ realm, space, stack, name string }

func (k docKey) scope() string {
	return strings.TrimRight(strings.Join([]string{k.realm, k.space, k.stack}, "/"), "/")
}

func configKey(md api.CellConfigMetadata) docKey {
	return docKey{md.Realm, md.Space, md.Stack, md.Name}
}

func blueprintDocKey(md api.CellBlueprintMetadata) docKey {
	return docKey{md.Realm, md.Space, md.Stack, md.Name}
}

// changes are what committing a plan changes in what kukeond stores.
type changes struct {
	// documents are the Team, then Configs, then blueprints, changed ones
	// only.
	documents []document
	// users are the Configs outside the team that use a blueprint among the
	// documents.
	users []blueprintUsers
	// configs names every Config, the team's and others', whose cells the
	// changes can reach.
	configs map[string]bool
}

type blueprintUsers struct {
	blueprint string
	users     []configUser
}

// planChanges compares what p would store with what is stored, both in the
// form kukeond stores. It covers what kukeond prunes.
func planChanges(
	ctx context.Context, client Client, p *Plan, stored *config.Team, sources map[string]config.SourceSpec,
) (changes, error) {
	out := changes{configs: map[string]bool{}}
	// A team stored in an older form is compared in the one it would be
	// stored in now.
	if normalized, _, _, err := normalize(stored, sources); err == nil {
		stored = normalized
	}
	if err := out.add("Team", docKey{realm: p.Team.Metadata.Realm, name: p.Team.Metadata.Name}, stored, p.Team); err != nil {
		return out, err
	}
	composed := map[docKey]bool{}
	for _, pair := range p.composed.Pairs {
		for _, cfg := range append([]*api.CellConfigDoc{pair.Config}, pair.Tasks...) {
			composed[configKey(cfg.Metadata)] = true
		}
	}
	if err := out.addConfigs(ctx, client, p, composed); err != nil {
		return out, err
	}
	err := out.addBlueprints(ctx, client, p, composed)
	return out, err
}

// add appends a document unless both sides are equal. A nil side is absent.
func (c *changes) add(kind string, key docKey, before, after any) error {
	doc := document{Kind: kind, Name: key.name, Scope: key.scope()}
	var err error
	if before != nil {
		if doc.Before, err = encodeDocument(before); err != nil {
			return err
		}
	}
	if after != nil {
		if doc.After, err = encodeDocument(after); err != nil {
			return err
		}
	}
	if !bytes.Equal(doc.Before, doc.After) {
		c.documents = append(c.documents, doc)
	}
	return nil
}

// addConfigs adds the changed Configs. kukeond overwrites a composed Config by
// scope and name, whatever its label, and prunes the others by team label.
func (c *changes) addConfigs(ctx context.Context, client Client, p *Plan, composed map[docKey]bool) error {
	// changed compares the stored Config of md with after.
	changed := func(md api.CellConfigMetadata, after *api.CellConfigDoc) error {
		key := configKey(md)
		got, getErr := client.GetConfig(ctx, api.CellConfigDoc{
			APIVersion: api.APIVersionV1Beta1, Kind: api.KindCellConfig,
			Metadata: api.CellConfigMetadata{Name: md.Name, Realm: md.Realm, Space: md.Space, Stack: md.Stack},
		})
		if getErr != nil {
			return requestError("lookup", "config "+md.Name, getErr)
		}
		var before *api.CellConfigDoc
		if got.MetadataExists {
			before = &got.Config
		}
		was, now, normErr := normalizedConfigs(before, after)
		if normErr != nil {
			return normErr
		}
		count := len(c.documents)
		if addErr := c.add("CellConfig", key, was, now); addErr != nil {
			return addErr
		}
		if len(c.documents) > count {
			c.configs[key.name] = true
		}
		return nil
	}
	for _, pair := range p.composed.Pairs {
		for _, cfg := range append([]*api.CellConfigDoc{pair.Config}, pair.Tasks...) {
			if err := changed(cfg.Metadata, cfg); err != nil {
				return err
			}
		}
	}
	listed, err := client.ListConfigs(ctx, "", "", "")
	if err != nil {
		return requestError("lookup", "configs", err)
	}
	for _, cfg := range listed {
		if cfg.Metadata.Labels[api.LabelTeam] != p.Team.Metadata.Name || composed[configKey(cfg.Metadata)] {
			continue
		}
		if err = changed(cfg.Metadata, nil); err != nil {
			return err
		}
	}
	return nil
}

// normalizedConfigs returns a Config's two sides as kukeond stores them,
// without status. A nil side stays a nil any. A team apply keeps a Config's
// display name, so after does too.
func normalizedConfigs(before, after *api.CellConfigDoc) (any, any, error) {
	normal := func(in api.CellConfigDoc) (any, error) {
		carrier, _, err := apischeme.NormalizeCellConfig(in)
		if err != nil {
			return nil, fmt.Errorf("config %s: %w", in.Metadata.Name, err)
		}
		doc, err := apischeme.ConvertCellConfigToExternal(carrier)
		if err != nil {
			return nil, fmt.Errorf("config %s: %w", in.Metadata.Name, err)
		}
		doc.Status = nil
		return doc, nil
	}
	var was, now any
	var err error
	if before != nil {
		if was, err = normal(*before); err != nil {
			return nil, nil, err
		}
	}
	if after != nil {
		doc := *after
		if before != nil {
			doc.Metadata.Annotations = keptDisplayName(before.Metadata.Annotations, after.Metadata.Annotations)
		}
		if now, err = normal(doc); err != nil {
			return nil, nil, err
		}
	}
	return was, now, nil
}

func keptDisplayName(before, after map[string]string) map[string]string {
	name, named := before[api.AnnotationDisplayName]
	if _, set := after[api.AnnotationDisplayName]; set || !named {
		return after
	}
	out := map[string]string{api.AnnotationDisplayName: name}
	for key, value := range after {
		out[key] = value
	}
	return out
}

func (c *changes) addBlueprints(
	ctx context.Context, client Client, p *Plan, composedConfigs map[docKey]bool,
) error {
	team := p.Team.Metadata.Name
	refs := &configRefs{client: client, team: team, composed: composedConfigs}
	composed := map[docKey]bool{}
	for _, bp := range p.composed.Blueprints {
		key := blueprintDocKey(bp.Metadata)
		composed[key] = true
		after := *bp
		if after.Metadata.Labels[api.LabelShared] != labelTrue {
			// kukeond stamps a blueprint that is not shared with its team.
			labels := map[string]string{}
			for k, v := range after.Metadata.Labels {
				labels[k] = v
			}
			labels[api.LabelTeam] = team
			after.Metadata.Labels = labels
		}
		got, err := lookupBlueprint(ctx, client, bp.Metadata.Name, bp.Metadata.Realm)
		if err != nil {
			return err
		}
		var before *api.CellBlueprintDoc
		if got.MetadataExists {
			before = &got.Blueprint
		}
		if err = c.addBlueprint(ctx, refs, team, key, before, &after); err != nil {
			return err
		}
	}
	pruned, err := prunedBlueprints(ctx, client, refs, team, composed)
	if err != nil {
		return err
	}
	for i := range pruned {
		if err = c.addBlueprint(ctx, refs, team, blueprintDocKey(pruned[i].Metadata), &pruned[i], nil); err != nil {
			return err
		}
	}
	return nil
}

// addBlueprint adds a changed blueprint and the Configs that use it.
func (c *changes) addBlueprint(
	ctx context.Context, refs *configRefs, team string, key docKey, before, after *api.CellBlueprintDoc,
) error {
	normal := func(in *api.CellBlueprintDoc) (any, error) {
		if in == nil {
			return nil, nil //nolint:nilnil // an absent side
		}
		carrier, _, err := apischeme.NormalizeCellBlueprint(*in)
		if err != nil {
			return nil, fmt.Errorf("blueprint %s: %w", key.name, err)
		}
		return apischeme.ConvertCellBlueprintToExternal(carrier)
	}
	was, err := normal(before)
	if err != nil {
		return err
	}
	now, err := normal(after)
	if err != nil {
		return err
	}
	count := len(c.documents)
	if err = c.add("CellBlueprint", key, was, now); err != nil || len(c.documents) == count {
		return err
	}
	if key.space != "" || key.stack != "" {
		return nil // Only realm-scoped blueprints are shared.
	}
	all, err := refs.users(ctx, key.realm, key.name)
	if err != nil {
		return err
	}
	var others []configUser
	for _, user := range all {
		c.configs[user.name] = true
		if user.team != team {
			others = append(others, user)
		}
	}
	if len(others) > 0 {
		c.users = append(c.users, blueprintUsers{blueprint: key.name, users: others})
	}
	return nil
}

// prunedBlueprints are the stored blueprints kukeond's team prune deletes
// (pruneTeamObjects): the team's own that are not composed any more, and the
// shared ones its Configs used until now that no Config will use.
func prunedBlueprints(
	ctx context.Context, client Client, refs *configRefs, team string, composed map[docKey]bool,
) ([]api.CellBlueprintDoc, error) {
	listed, err := client.ListBlueprints(ctx, "", "", "")
	if err != nil {
		return nil, requestError("lookup", "blueprints", err)
	}
	used, err := refs.teamRefs(ctx, team)
	if err != nil {
		return nil, err
	}
	var out []api.CellBlueprintDoc
	for _, bp := range listed {
		key := blueprintDocKey(bp.Metadata)
		// A harness Blueprint stays installed (issue #1731).
		if composed[key] || bp.Metadata.Origin != nil {
			continue
		}
		if bp.Metadata.Labels[api.LabelTeam] != team {
			wasUsed := slices.ContainsFunc(used, func(ref api.CellConfigBlueprintRef) bool {
				return docKey{ref.Realm, ref.Space, ref.Stack, ref.Name} == key
			})
			if !wasUsed || bp.Metadata.Labels[api.LabelShared] != labelTrue {
				continue
			}
			others, usersErr := refs.users(ctx, key.realm, key.name, team)
			if usersErr != nil {
				return nil, usersErr
			}
			if len(others) > 0 {
				continue
			}
		}
		got, getErr := client.GetBlueprint(ctx, api.CellBlueprintDoc{
			APIVersion: api.APIVersionV1Beta1, Kind: api.KindCellBlueprint, Metadata: bp.Metadata,
		})
		if getErr != nil {
			return nil, requestError("lookup", "blueprint "+key.name, getErr)
		}
		if got.MetadataExists {
			out = append(out, got.Blueprint)
		}
	}
	return out, nil
}

// What a cell needs to pick up an update.
const (
	// CellRestart updates the cell in place.
	CellRestart = "restart"
	// CellRecreate is a change a restart can only make by recreating the
	// cell.
	CellRecreate = "recreate"
	// CellOrphaned is a cell whose Config the update removed: it keeps
	// running, and no restart can render it again.
	CellOrphaned = "orphaned"
)

// CellUpdate is a running cell that does not have an applied update yet.
type CellUpdate struct {
	// Cell is its scope path: realm/space/stack/name.
	Cell   string `json:"cell"`
	Config string `json:"config"`
	// Action is CellRestart, CellRecreate or CellOrphaned.
	Action string `json:"action"`
}

// staleCells lists the running cells of configs that differ from what their
// Config renders now, as kukeond's drift check classifies them. It changes
// none of them.
func staleCells(ctx context.Context, client Client, configs map[string]bool) ([]CellUpdate, error) {
	out := []CellUpdate{}
	if len(configs) == 0 {
		return out, nil
	}
	cells, err := client.ListCells(ctx, "", "", "")
	if err != nil {
		return nil, requestError("lookup", "cells", err)
	}
	for _, cell := range cells {
		name := cell.Metadata.Labels[cellconfig.LabelConfig]
		if !configs[name] || !isRunning(cell.Status.State) {
			continue
		}
		got, diffErr := client.DiffCellFromConfig(ctx, api.CellDoc{
			Metadata: api.CellMetadata{Name: cell.Metadata.Name},
			Spec: api.CellSpec{
				RealmID: cell.Spec.RealmID, SpaceID: cell.Spec.SpaceID, StackID: cell.Spec.StackID,
			},
		})
		if errors.Is(diffErr, errdefs.ErrCellNotFromConfig) || errors.Is(diffErr, errdefs.ErrCellNotFound) {
			continue
		}
		if diffErr != nil {
			return nil, requestError("comparison", "cell "+cell.Metadata.Name, diffErr)
		}
		action := CellRestart
		switch {
		case !got.ConfigFound:
			action = CellOrphaned
		case len(got.Reasons) == 0:
			continue
		case got.ChangeType == "breaking":
			action = CellRecreate
		}
		out = append(out, CellUpdate{
			Cell: strings.Join([]string{
				cell.Spec.RealmID, cell.Spec.SpaceID, cell.Spec.StackID, cell.Metadata.Name,
			}, "/"),
			Config: name, Action: action,
		})
	}
	slices.SortFunc(out, func(a, b CellUpdate) int { return strings.Compare(a.Cell, b.Cell) })
	return out, nil
}

func isRunning(state api.CellState) bool {
	return state == api.CellStateReady || state == api.CellStatePending || state == api.CellStateDegraded
}
