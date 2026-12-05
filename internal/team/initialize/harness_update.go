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
	"os"
	"slices"
	"strings"

	"github.com/eminwux/kukeon/internal/cellconfig"
	"github.com/eminwux/kukeon/internal/errdefs"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/compose"
	"github.com/eminwux/kukeon/pkg/team/config"
)

// HarnessUpdateOptions are kuke harness update's inputs (issue #1731).
type HarnessUpdateOptions struct {
	Options

	// Name is the installed harness to render again.
	Name string
	// Ref, when set, is the branch, tag or commit of the harness's Source to
	// render it at. Empty renders a shipped harness at the running kuke's
	// revision, and any other at its Source's stored ref.
	Ref string
}

// ConfigMisfit is a Config that does not fit a harness Blueprint, with the
// check kukeond would refuse its cell for.
type ConfigMisfit struct {
	Config string `json:"config"`
	Reason string `json:"reason"`
}

// HarnessUpdate is what kuke harness update did: the origin before and after,
// the Configs that use the Blueprint and the ones that no longer fit it.
type HarnessUpdate struct {
	Name   string                   `json:"name"`
	Before *api.CellBlueprintOrigin `json:"before"`
	After  *api.CellBlueprintOrigin `json:"after"`
	// Users are the Configs whose blueprint is the harness. They go
	// OutOfSync and take the new Blueprint when their cells restart.
	Users []string `json:"users"`
	// Misfits are the Users that no longer fit, each with the reason. None of
	// them is changed: a team's are recomposed by kuke team apply NAME, any
	// other is edited.
	Misfits []ConfigMisfit `json:"misfits"`
	// Written is false for a dry run.
	Written bool `json:"written"`
}

// UpdateHarness renders an installed harness again and replaces its
// Blueprint (issue #1731).
func UpdateHarness(ctx context.Context, opts HarnessUpdateOptions) (HarnessUpdate, error) {
	if err := opts.check(); err != nil {
		return HarnessUpdate{}, err
	}
	if err := checkHarnessRef(opts.Ref); err != nil {
		return HarnessUpdate{}, err
	}
	got, err := lookupBlueprint(ctx, opts.Client, opts.Name, config.DefaultRealm)
	if err != nil {
		return HarnessUpdate{}, err
	}
	if !got.MetadataExists || got.Blueprint.Metadata.Origin == nil {
		installed, listErr := InstalledHarnessNames(ctx, opts.Client)
		if listErr != nil {
			return HarnessUpdate{}, listErr
		}
		return HarnessUpdate{}, compose.NotInstalled(opts.Name, installed)
	}
	before := *got.Blueprint.Metadata.Origin
	rendered, err := renderAtOrigin(ctx, opts, before)
	if err != nil {
		return HarnessUpdate{}, fmt.Errorf("harness %s: %w; nothing was written", opts.Name, err)
	}
	if rendered.Name != opts.Name {
		return HarnessUpdate{}, fmt.Errorf(
			"%w: %s/harness.yaml at %s names harness %s, not %s; nothing was written",
			errdefs.ErrHarnessBlueprint,
			before.Path,
			rendered.Blueprint.Metadata.Origin.Commit,
			rendered.Name,
			opts.Name,
		)
	}
	out := HarnessUpdate{Name: opts.Name, Before: &before, After: rendered.Blueprint.Metadata.Origin}
	if out.Users, out.Misfits, err = harnessUsers(ctx, opts.Client, *rendered.Blueprint); err != nil {
		return HarnessUpdate{}, err
	}
	if opts.DryRun {
		return out, nil
	}
	if err = writeHarnesses(ctx, opts.Client, []RenderedHarness{rendered}); err != nil {
		return HarnessUpdate{}, err
	}
	out.Written = true
	return out, nil
}

// checkHarnessRef refuses a ref git would read as an option or that no
// branch, tag or commit can be.
func checkHarnessRef(ref string) error {
	if ref == "" {
		return nil
	}
	if strings.HasPrefix(ref, "-") || strings.ContainsAny(ref, " \t\n:?*[\\~^") || strings.Contains(ref, "..") {
		return fmt.Errorf("--ref %q: name a branch, tag or commit", ref)
	}
	return nil
}

// renderAtOrigin fetches the Source a harness Blueprint was rendered from
// and renders it again from the same path: at opts.Ref, else, for a harness
// kukeon ships, at the running kuke's revision, else at the Source's stored
// ref. An injected tree is read instead when no ref is given.
func renderAtOrigin(
	ctx context.Context, opts HarnessUpdateOptions, origin api.CellBlueprintOrigin,
) (RenderedHarness, error) {
	have := injectedSources(opts.Sources)
	if opts.Ref == "" && have != nil && have.trees[origin.Source] != nil {
		return renderHarness(have.trees[origin.Source], origin.Source, have.commits[origin.Source], origin.Path)
	}
	stored, err := Sources(ctx, opts.Client)
	if err != nil {
		return RenderedHarness{}, err
	}
	spec, ok := stored[origin.Source]
	if !ok {
		return RenderedHarness{}, fmt.Errorf("%w: source %s, which it was rendered from, is not stored; "+
			"store it with kuke create source %s --url ADDRESS", errdefs.ErrSourceNotFound, origin.Source, origin.Source)
	}
	source := sourceOf(origin.Source, spec)
	if opts.Ref == "" && origin.Source == config.KukeonSourceName {
		binary := config.KukeonSource()
		source.Branch, source.Tag, source.Commit = binary.Branch, binary.Tag, binary.Commit
	}
	root, err := os.MkdirTemp("", "kuke-harness-update-*")
	if err != nil {
		return RenderedHarness{}, err
	}
	defer func() { _ = os.RemoveAll(root) }()
	commit, err := fetchStagedAt(ctx, identityOf(opts.Client, config.DefaultRealm), source, opts.Ref, root)
	if err != nil {
		return RenderedHarness{}, err
	}
	// The rendered Blueprint is written before root goes: nothing reads the
	// definitions afterwards.
	return renderHarness(os.DirFS(root), origin.Source, commit, origin.Path)
}

// harnessUsers names the stored Configs whose blueprint is the realm-scoped
// harness Blueprint bp, and the ones that do not fit it: the checks kukeond
// runs when it creates a cell from a Config (cellconfig.MaterializeWithName).
func harnessUsers(
	ctx context.Context, client Client, bp api.CellBlueprintDoc,
) ([]string, []ConfigMisfit, error) {
	listed, err := client.ListConfigs(ctx, "", "", "")
	if err != nil {
		return nil, nil, requestError("lookup", "configs", err)
	}
	users := []string{}
	misfits := []ConfigMisfit{}
	for _, entry := range listed {
		got, getErr := client.GetConfig(ctx, api.CellConfigDoc{
			APIVersion: api.APIVersionV1Beta1, Kind: api.KindCellConfig, Metadata: entry.Metadata,
		})
		if getErr != nil {
			return nil, nil, requestError("lookup", "config "+entry.Metadata.Name, getErr)
		}
		if !got.MetadataExists {
			continue
		}
		ref := got.Config.Spec.Blueprint
		if ref.Name != bp.Metadata.Name || ref.Realm != bp.Metadata.Realm || ref.Space != "" || ref.Stack != "" {
			continue
		}
		name := got.Config.Metadata.Name
		users = append(users, name)
		if _, fitErr := cellconfig.MaterializeWithName(got.Config, bp, name); fitErr != nil {
			misfits = append(misfits, ConfigMisfit{Config: name, Reason: fitErr.Error()})
		}
	}
	slices.Sort(users)
	slices.SortFunc(misfits, func(a, b ConfigMisfit) int { return strings.Compare(a.Config, b.Config) })
	return users, misfits, nil
}
