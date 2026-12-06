// Copyright 2025 Emiliano Spinella (eminwux)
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
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"

	"github.com/eminwux/kukeon/internal/apischeme"
	"github.com/eminwux/kukeon/internal/apply/parser"
	applypkg "github.com/eminwux/kukeon/internal/controller/apply"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/health"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

const (
	actionFailed = "failed"
	// actionCreated is the ReconcileResult.Action of a document the apply
	// created, as opposed to updated or left unchanged.
	actionCreated = "created"
	// actionUnchanged is the Action of a document the apply left as stored.
	actionUnchanged = "unchanged"
)

// ApplyResult represents the result of applying a set of resources.
type ApplyResult struct {
	Resources []ResourceResult
}

// ResourceResult represents the result of applying a single resource.
type ResourceResult struct {
	Index   int
	Kind    string
	Name    string
	Action  string // "created", "updated", "unchanged", "failed"
	Error   error
	Changes []string
	Details map[string]string
	// Warnings are risks the operator accepted by applying the resource
	// (issue #1789); a warned resource was still applied.
	Warnings []string
}

// resourceResultJSON is a helper type for JSON/YAML serialization.
type resourceResultJSON struct {
	Index    int               `json:"index"              yaml:"index"`
	Kind     string            `json:"kind"               yaml:"kind"`
	Name     string            `json:"name"               yaml:"name"`
	Action   string            `json:"action"             yaml:"action"`
	Error    *string           `json:"error,omitempty"    yaml:"error,omitempty"`
	Changes  []string          `json:"changes,omitempty"  yaml:"changes,omitempty"`
	Details  map[string]string `json:"details,omitempty"  yaml:"details,omitempty"`
	Warnings []string          `json:"warnings,omitempty" yaml:"warnings,omitempty"`
}

// MarshalJSON implements json.Marshaler for ResourceResult.
func (r ResourceResult) MarshalJSON() ([]byte, error) {
	result := resourceResultJSON{
		Index:    r.Index,
		Kind:     r.Kind,
		Name:     r.Name,
		Action:   r.Action,
		Changes:  r.Changes,
		Details:  r.Details,
		Warnings: r.Warnings,
	}
	if r.Error != nil {
		errMsg := r.Error.Error()
		result.Error = &errMsg
	}
	return json.Marshal(result)
}

// MarshalYAML implements yaml.Marshaler for ResourceResult.
func (r ResourceResult) MarshalYAML() (interface{}, error) {
	result := resourceResultJSON{
		Index:    r.Index,
		Kind:     r.Kind,
		Name:     r.Name,
		Action:   r.Action,
		Changes:  r.Changes,
		Details:  r.Details,
		Warnings: r.Warnings,
	}
	if r.Error != nil {
		errMsg := r.Error.Error()
		result.Error = &errMsg
	}
	return result, nil
}

// ApplyDocuments applies a set of resource documents in dependency order.
// Documents are sorted: Realm → Space → Stack → Cell → Container.
// Returns a summary of actions taken for each resource.
//
// When team is non-empty (issue #1027 per-team prune apply), the daemon
// stamps `kukeon.io/team=<team>` on every applied CellBlueprint / CellConfig
// before persistence, and after the apply loop enumerates daemon-stored
// Blueprint / Config objects carrying the same team label, deleting those
// not in the applied set. The empty-string team preserves the historical
// no-stamp, no-prune behavior of `kuke apply -f`.
//
// A team apply holds the team lock throughout (issue #1849).
func (b *Exec) ApplyDocuments(docs []parser.Document, team string) (ApplyResult, error) {
	if team == "" {
		return b.applyDocuments(docs, "", TeamApply{})
	}
	return b.ApplyTeam(docs, TeamApply{Team: team})
}

// applyDocuments is ApplyDocuments with a team apply's extras. A caller that
// sets team holds the team lock.
//
//nolint:gocognit,gocyclo,cyclop,funlen // one case per kind; splitting them hides the shared flow
func (b *Exec) applyDocuments(docs []parser.Document, team string, extra TeamApply) (ApplyResult, error) {
	result := ApplyResult{
		Resources: make([]ResourceResult, 0, len(docs)),
	}

	// applied{Blueprint,Config}s collect (realm,space,stack,name) tuples
	// for every successfully-persisted Blueprint / Config in this apply,
	// so the post-loop prune step (team != "") can delete the same-team
	// daemon objects that fell out of the applied set.
	var appliedBlueprints, appliedConfigs []scopedRef

	// previousShared is what the team's configs referenced before this apply:
	// the candidates for shared-blueprint pruning afterwards.
	var previousShared []scopedRef
	if team != "" {
		var listErr error
		if previousShared, listErr = b.teamBlueprintRefs(team); listErr != nil {
			return result, listErr
		}
	}

	// Harness Blueprints are written only through ApplyHarnesses or as the
	// harnesses a team apply installs, and never replace or are replaced by
	// another Blueprint (issues #1731, #1733).
	keptHarnesses, err := b.checkHarnessWrites(docs, extra)
	if err != nil {
		return result, err
	}

	// A Team is stored only together with what was composed from it, so its
	// name must be the team the call is for (issue #1618, D6).
	pendingTeam, teamErr := b.pendingTeam(docs, team)
	if teamErr != nil {
		return result, teamErr
	}
	if team != "" {
		if err := b.prepareTeamApply(pendingTeam, extra); err != nil {
			return result, err
		}
	}

	// Sort documents by dependency order
	sortedDocs := SortDocumentsByKind(docs, false)

	// Apply each document in order
	for _, doc := range sortedDocs {
		resourceResult := ResourceResult{
			Index:   doc.Index,
			Kind:    string(doc.Kind),
			Details: make(map[string]string),
		}

		// Convert to internal model and reconcile
		var reconcileResult applypkg.ReconcileResult
		var reconcileErr error

		switch doc.Kind {
		case v1beta1.KindRealm:
			if doc.RealmDoc == nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = errors.New("realm document is nil")
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			realm, _, err := apischeme.NormalizeRealm(*doc.RealmDoc)
			if err != nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, err)
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			resourceResult.Name = realm.Metadata.Name
			reconcileResult, reconcileErr = applypkg.ReconcileRealm(b.runner, realm)

		case v1beta1.KindSpace:
			if doc.SpaceDoc == nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = errors.New("space document is nil")
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			space, _, err := apischeme.NormalizeSpace(*doc.SpaceDoc)
			if err != nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, err)
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			resourceResult.Name = space.Metadata.Name
			reconcileResult, reconcileErr = applypkg.ReconcileSpace(b.runner, space)

		case v1beta1.KindStack:
			if doc.StackDoc == nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = errors.New("stack document is nil")
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			stack, _, err := apischeme.NormalizeStack(*doc.StackDoc)
			if err != nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, err)
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			resourceResult.Name = stack.Metadata.Name
			reconcileResult, reconcileErr = applypkg.ReconcileStack(b.runner, stack)

		case v1beta1.KindCell:
			if doc.CellDoc == nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = errors.New("cell document is nil")
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			cell, _, err := apischeme.NormalizeCell(*doc.CellDoc)
			if err != nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, err)
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			resourceResult.Name = cell.Metadata.Name
			reconcileResult, reconcileErr = applypkg.ReconcileCell(b.runner, cell)

		case v1beta1.KindContainer:
			if doc.ContainerDoc == nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = errors.New("container document is nil")
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			container, _, err := apischeme.NormalizeContainer(*doc.ContainerDoc)
			if err != nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, err)
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			resourceResult.Name = container.Metadata.Name
			reconcileResult, reconcileErr = applypkg.ReconcileContainer(b.runner, container)

		case v1beta1.KindSecret:
			if doc.SecretDoc == nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = errors.New("secret document is nil")
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			secret, _, err := apischeme.NormalizeSecret(*doc.SecretDoc)
			if err != nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, err)
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			resourceResult.Name = secret.Metadata.Name
			reconcileResult, reconcileErr = applypkg.ReconcileSecret(b.runner, b.store, secret)

		case v1beta1.KindCellBlueprint:
			if doc.CellBlueprintDoc == nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = errors.New("blueprint document is nil")
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			bpDoc := *doc.CellBlueprintDoc
			// A harness the team installs that is already installed with the
			// same origin is left as it is (issue #1733).
			if md := bpDoc.Metadata; keptHarnesses[scopedRefFromMetadata(md.Name, md.Realm, md.Space, md.Stack)] {
				resourceResult.Name = md.Name
				resourceResult.Action = actionUnchanged
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			// A shared blueprint belongs to no team: every team in the realm
			// (and the web UI) may reference it, so it is never team-stamped
			// and only goes away once nothing references it (issue #1472).
			// Nor is a harness Blueprint: it stays installed whether or not a
			// team uses it (issue #1731).
			if team != "" && bpDoc.Metadata.Labels[v1beta1.LabelShared] != "true" && bpDoc.Metadata.Origin == nil {
				bpDoc.Metadata.Labels = stampTeamLabel(bpDoc.Metadata.Labels, team)
			}
			blueprint, _, err := apischeme.NormalizeCellBlueprint(bpDoc)
			if err != nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, err)
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			resourceResult.Name = blueprint.Metadata.Name
			reconcileResult, reconcileErr = applypkg.ReconcileBlueprint(b.runner, b.store, blueprint)
			if reconcileErr == nil {
				appliedBlueprints = append(appliedBlueprints, scopedRefFromMetadata(
					blueprint.Metadata.Name,
					blueprint.Metadata.Realm,
					blueprint.Metadata.Space,
					blueprint.Metadata.Stack,
				))
			}

		case v1beta1.KindCellConfig:
			if doc.CellConfigDoc == nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = errors.New("config document is nil")
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			cfgDoc := *doc.CellConfigDoc
			if team != "" {
				cfgDoc.Metadata.Labels = stampTeamLabel(cfgDoc.Metadata.Labels, team)
				cfgDoc.Metadata.Annotations = b.keepDisplayName(cfgDoc.Metadata)
			}
			config, _, err := apischeme.NormalizeCellConfig(cfgDoc)
			if err != nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, err)
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			resourceResult.Name = config.Metadata.Name
			reconcileResult, reconcileErr = applypkg.ReconcileConfig(b.runner, b.store, config)
			if reconcileErr == nil {
				appliedConfigs = append(appliedConfigs, scopedRefFromMetadata(
					config.Metadata.Name,
					config.Metadata.Realm,
					config.Metadata.Space,
					config.Metadata.Stack,
				))
			}

		case v1beta1.KindVolume:
			if doc.VolumeDoc == nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = errors.New("volume document is nil")
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			// A Volume is deliberately not team-label-stamped or pruned: it is
			// decoupled from any cell and outlives the apply that created it, so
			// `kuke apply --prune` removing a volume would wipe persistent data.
			// Volume reclaim is owning-scope cascade purge only (#1018); the
			// `kukeon.io/team` lifecycle stays with the blueprint/config kinds.
			volume, _, err := apischeme.NormalizeVolume(*doc.VolumeDoc)
			if err != nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, err)
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			resourceResult.Name = volume.Metadata.Name
			reconcileResult, reconcileErr = applypkg.ReconcileVolume(b.runner, b.store, volume)

		case v1beta1.KindHealthReport:
			if doc.HealthReportDoc == nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = errors.New("health report document is nil")
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			// A report is immutable and create-only (issue #1619): apply takes
			// the same path as SubmitHealthReport — kukeond assigns the name
			// and createdAt when they are left out, marks recurring findings,
			// rejects a stored name, and keeps the newest reports.
			resourceResult.Name = doc.HealthReportDoc.Metadata.Name
			reconcileResult, reconcileErr = b.applyHealthReport(*doc.HealthReportDoc)
			if reconcileErr == nil {
				resourceResult.Name = reconcileResult.Name
			}

		case v1beta1.KindTeamDefaults:
			if doc.TeamDefaultsDoc == nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = errors.New("team defaults document is nil")
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			defaults, err := apischeme.NormalizeTeamDefaults(*doc.TeamDefaultsDoc)
			if err != nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, err)
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			resourceResult.Name = defaults.Metadata.Name
			reconcileResult, reconcileErr = applypkg.ReconcileTeamDefaults(b.runner, b.store, defaults)

		case v1beta1.KindSource:
			if doc.SourceDoc == nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = errors.New("source document is nil")
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			source, err := apischeme.NormalizeSource(*doc.SourceDoc)
			if err != nil {
				resourceResult.Action = actionFailed
				resourceResult.Error = fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, err)
				result.Resources = append(result.Resources, resourceResult)
				continue
			}
			resourceResult.Name = source.Metadata.Name
			reconcileResult, reconcileErr = applypkg.ReconcileSource(b.runner, b.store, source)

		case v1beta1.KindTeam:
			// Stored after every other document and the prune, below.
			continue

		default:
			resourceResult.Action = actionFailed
			resourceResult.Error = fmt.Errorf("%w: %s", errdefs.ErrUnknownKind, doc.Kind)
			result.Resources = append(result.Resources, resourceResult)
			continue
		}

		if reconcileErr != nil {
			resourceResult.Action = actionFailed
			resourceResult.Error = reconcileErr
		} else {
			resourceResult.Action = reconcileResult.Action
			resourceResult.Changes = reconcileResult.Changes
			resourceResult.Details = reconcileResult.Details
			resourceResult.Warnings = reconcileResult.Warnings
		}

		result.Resources = append(result.Resources, resourceResult)
	}

	if team != "" {
		pruneResults, pruneErr := b.pruneTeamObjects(team, appliedBlueprints, appliedConfigs, previousShared)
		if pruneErr != nil {
			return result, pruneErr
		}
		result.Resources = append(result.Resources, pruneResults...)
	}

	if pendingTeam != nil {
		result.Resources = append(result.Resources, b.storeTeam(*pendingTeam, extra.Status, result.Resources))
	}

	return result, nil
}

// applyHealthReport stores a HealthReport document through the health store.
func (b *Exec) applyHealthReport(doc v1beta1.HealthReportDoc) (applypkg.ReconcileResult, error) {
	stored, err := health.NewStore(b.opts.RunPath).Submit(doc)
	if err != nil {
		return applypkg.ReconcileResult{}, err
	}
	return applypkg.ReconcileResult{
		Action: actionCreated,
		Kind:   string(v1beta1.KindHealthReport),
		Name:   stored.Metadata.Name,
		Details: map[string]string{
			"realm":    stored.Metadata.Realm,
			"findings": strconv.Itoa(len(stored.Spec.Findings)),
		},
	}, nil
}

// pendingTeam returns the Team document of a team apply, or nil when the call
// carries none. A Team is accepted only in the team apply for its own name,
// at most one per call, and only when no other realm stores a team of that
// name: the team prune is by label across every realm, so a name is unique
// per host. Checked before anything is written.
func (b *Exec) pendingTeam(docs []parser.Document, team string) (*parser.Document, error) {
	var found *parser.Document
	for i := range docs {
		doc := &docs[i]
		if doc.Kind != v1beta1.KindTeam {
			continue
		}
		if doc.TeamDoc == nil {
			return nil, errors.New("team document is nil")
		}
		name := doc.TeamDoc.Metadata.Name
		switch {
		case team == "":
			return nil, fmt.Errorf("document %d (Team %q): %w", doc.Index, name, errdefs.ErrTeamApplyOnly)
		case name != team:
			return nil, fmt.Errorf(
				"document %d (Team %q): the team apply is for team %q: %w", doc.Index, name, team,
				errdefs.ErrTeamApplyOnly,
			)
		case found != nil:
			return nil, fmt.Errorf("document %d: a team apply carries one Team document", doc.Index)
		}
		found = doc
	}
	if found == nil {
		return nil, nil //nolint:nilnil // an apply without a Team document is the usual case
	}
	stored, err := b.store.ListTeams("")
	if err != nil {
		return nil, err
	}
	realm := found.TeamDoc.Metadata.Realm
	for _, other := range stored {
		if other.Metadata.Name == team && other.Metadata.Realm != realm {
			return nil, fmt.Errorf(
				"%w: team %q is stored in realm %q",
				errdefs.ErrTeamNameInUse,
				team,
				other.Metadata.Realm,
			)
		}
	}
	return found, nil
}

// storeTeam writes the team apply's Team document last, and only when every
// other document of the call applied and the prune removed what it had to:
// a stored Team never promises Configs that are not there. status is stored
// in the same document; a status the applied document carries is not.
func (b *Exec) storeTeam(
	doc parser.Document, status *v1beta1.TeamStatus, applied []ResourceResult,
) ResourceResult {
	out := ResourceResult{
		Index: doc.Index, Kind: string(v1beta1.KindTeam), Name: doc.TeamDoc.Metadata.Name,
		Details: map[string]string{"realm": doc.TeamDoc.Metadata.Realm},
	}
	failed := 0
	for _, r := range applied {
		if r.Action == actionFailed || r.Error != nil {
			failed++
		}
	}
	if failed > 0 {
		out.Action = actionFailed
		out.Error = fmt.Errorf("%w: team not stored: %d of the documents composed from it failed",
			errdefs.ErrWriteTeam, failed)
		return out
	}
	teamDoc := *doc.TeamDoc
	teamDoc.Status = status
	stored, err := apischeme.NormalizeTeam(teamDoc)
	if err != nil {
		out.Action, out.Error = actionFailed, fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, err)
		return out
	}
	reconciled, err := applypkg.ReconcileTeam(b.runner, b.store, stored)
	if err != nil {
		out.Action, out.Error = actionFailed, err
		return out
	}
	out.Action = reconciled.Action
	return out
}

// scopedRef identifies one Blueprint or Config by its scope-coordinate tuple
// plus name. Two refs are equal under == when every field matches, so a
// `map[scopedRef]struct{}` is a cheap set for the prune-difference scan.
type scopedRef struct {
	Realm string
	Space string
	Stack string
	Name  string
}

func scopedRefFromMetadata(name, realm, space, stack string) scopedRef {
	return scopedRef{Realm: realm, Space: space, Stack: stack, Name: name}
}

// stampTeamLabel returns labels with `kukeon.io/team` set to team. A nil
// input is upgraded to a single-key map so the daemon never persists nil
// labels alongside a team stamp. The input is not mutated — apply iterates
// over caller-owned parser documents.
func stampTeamLabel(labels map[string]string, team string) map[string]string {
	out := make(map[string]string, len(labels)+1)
	for k, v := range labels {
		out[k] = v
	}
	out[v1beta1.LabelTeam] = team
	return out
}

// pruneTeamObjects deletes daemon-stored CellBlueprint / CellConfig objects
// carrying `kukeon.io/team=<team>` that the just-completed apply set did
// not include (issue #1027). The two enumeration calls walk every realm
// (an empty realm filter is the "all realms" subtree prefix in
// runner.{ListBlueprints,ListConfigs}); a label-mismatch entry is skipped
// silently. Each successful delete becomes a ResourceResult with
// Action="pruned" so callers can render the prune count without re-querying
// the daemon.
//
// Prune order is Config-then-Blueprint: a Config references a Blueprint at
// apply time, so removing the Config first cannot orphan a reference. (Both
// kinds independently support DeleteWithoutLiveCellTeardown, so the order
// is purely consistency-with-apply, not safety.)
func (b *Exec) pruneTeamObjects(
	team string, appliedBlueprints, appliedConfigs, previousShared []scopedRef,
) ([]ResourceResult, error) {
	appliedBP := refsToSet(appliedBlueprints)
	appliedCfg := refsToSet(appliedConfigs)

	configs, err := b.store.ListConfigs("", "", "")
	if err != nil {
		return nil, fmt.Errorf("prune team %q: list configs: %w", team, err)
	}
	blueprints, err := b.store.ListBlueprints("", "", "")
	if err != nil {
		return nil, fmt.Errorf("prune team %q: list blueprints: %w", team, err)
	}

	var out []ResourceResult

	for _, cfg := range configs {
		if cfg.Metadata.Labels[v1beta1.LabelTeam] != team {
			continue
		}
		ref := scopedRefFromMetadata(cfg.Metadata.Name, cfg.Metadata.Realm, cfg.Metadata.Space, cfg.Metadata.Stack)
		if _, kept := appliedCfg[ref]; kept {
			continue
		}
		pruneResult := ResourceResult{
			Kind:    "CellConfig",
			Name:    cfg.Metadata.Name,
			Action:  "pruned",
			Details: scopeDetails(cfg.Metadata.Realm, cfg.Metadata.Space, cfg.Metadata.Stack),
		}
		if delErr := b.store.DeleteConfig(cfg); delErr != nil {
			pruneResult.Action = actionFailed
			pruneResult.Error = fmt.Errorf("prune team %q: delete config %q: %w", team, cfg.Metadata.Name, delErr)
		}
		out = append(out, pruneResult)
	}

	for _, bp := range blueprints {
		if bp.Metadata.Labels[v1beta1.LabelTeam] != team {
			continue
		}
		ref := scopedRefFromMetadata(bp.Metadata.Name, bp.Metadata.Realm, bp.Metadata.Space, bp.Metadata.Stack)
		if _, kept := appliedBP[ref]; kept {
			continue
		}
		pruneResult := ResourceResult{
			Kind:    "CellBlueprint",
			Name:    bp.Metadata.Name,
			Action:  "pruned",
			Details: scopeDetails(bp.Metadata.Realm, bp.Metadata.Space, bp.Metadata.Stack),
		}
		if delErr := b.store.DeleteBlueprint(bp); delErr != nil {
			pruneResult.Action = actionFailed
			pruneResult.Error = fmt.Errorf("prune team %q: delete blueprint %q: %w", team, bp.Metadata.Name, delErr)
		}
		out = append(out, pruneResult)
	}

	shared, err := b.pruneSharedBlueprints(team, appliedBP, previousShared, blueprints)
	if err != nil {
		return nil, err
	}
	return append(out, shared...), nil
}

// teamBlueprintRefs lists the blueprints the team's stored CellConfigs
// reference. Taken before an apply, it is what the team used until now.
//
// A config that cannot be read is skipped here: the snapshot only nominates
// blueprints for pruning, so missing one merely leaves a blueprint behind —
// while failing would block the very re-apply that repairs the config.
func (b *Exec) teamBlueprintRefs(team string) ([]scopedRef, error) {
	refs, err := b.configBlueprintRefs(team, false)
	if err != nil {
		return nil, fmt.Errorf("team %q: %w", team, err)
	}
	return refs, nil
}

// configBlueprintRefs returns the blueprint each stored CellConfig references,
// restricted to one team's configs when team is non-empty. ListConfigs carries
// metadata only, so each config's document is read for its spec.blueprint.
// With strict set, an unreadable config fails the call rather than being
// skipped: the "is this blueprint still referenced" scan decides what to
// delete from this list, and a reference it cannot see must not read as
// "unreferenced".
func (b *Exec) configBlueprintRefs(team string, strict bool) ([]scopedRef, error) {
	configs, err := b.store.ListConfigs("", "", "")
	if err != nil {
		return nil, fmt.Errorf("list configs: %w", err)
	}
	var out []scopedRef
	for _, listed := range configs {
		if team != "" && listed.Metadata.Labels[v1beta1.LabelTeam] != team {
			continue
		}
		stored, getErr := b.store.GetConfig(listed)
		if getErr != nil {
			if errors.Is(getErr, errdefs.ErrConfigNotFound) || !strict {
				continue
			}
			return nil, fmt.Errorf("read config %q: %w", listed.Metadata.Name, getErr)
		}
		doc, convErr := apischeme.ConvertCellConfigToExternal(stored)
		if convErr != nil {
			if !strict {
				continue
			}
			return nil, fmt.Errorf("decode config %q: %w", listed.Metadata.Name, convErr)
		}
		ref := doc.Spec.Blueprint
		out = append(out, scopedRefFromMetadata(ref.Name, ref.Realm, ref.Space, ref.Stack))
	}
	return out, nil
}

// pruneSharedBlueprints removes the shared blueprints the team stopped using
// in this apply. A shared blueprint carries no team label, so the ordinary
// label scan never sees it; instead a blueprint the team's configs referenced
// before the apply and none of its documents reference now is deleted — unless
// any stored CellConfig (another team's, or a hand-written one) still
// references it.
func (b *Exec) pruneSharedBlueprints(
	team string, applied map[scopedRef]struct{}, previous []scopedRef, blueprints []intmodel.CellBlueprint,
) ([]ResourceResult, error) {
	if len(previous) == 0 {
		return nil, nil
	}
	inUse, err := b.configBlueprintRefs("", true)
	if err != nil {
		return nil, fmt.Errorf("prune team %q: %w", team, err)
	}
	referenced := refsToSet(inUse)
	var out []ResourceResult
	for ref := range refsToSet(previous) {
		if _, kept := applied[ref]; kept {
			continue
		}
		if _, inUse := referenced[ref]; inUse {
			continue
		}
		for _, bp := range blueprints {
			md := bp.Metadata
			// A harness Blueprint stays installed whether or not a team uses
			// it (issue #1731).
			if scopedRefFromMetadata(md.Name, md.Realm, md.Space, md.Stack) != ref ||
				md.Labels[v1beta1.LabelShared] != "true" || md.Origin != nil {
				continue
			}
			pruneResult := ResourceResult{
				Kind:    "CellBlueprint",
				Name:    md.Name,
				Action:  "pruned",
				Details: scopeDetails(md.Realm, md.Space, md.Stack),
			}
			if delErr := b.store.DeleteBlueprint(bp); delErr != nil {
				pruneResult.Action = actionFailed
				pruneResult.Error = fmt.Errorf("prune team %q: delete blueprint %q: %w", team, md.Name, delErr)
			}
			out = append(out, pruneResult)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func refsToSet(refs []scopedRef) map[scopedRef]struct{} {
	out := make(map[scopedRef]struct{}, len(refs))
	for _, r := range refs {
		out[r] = struct{}{}
	}
	return out
}

func scopeDetails(realm, space, stack string) map[string]string {
	d := map[string]string{"realm": realm}
	if space != "" {
		d["space"] = space
	}
	if stack != "" {
		d["stack"] = stack
	}
	return d
}
