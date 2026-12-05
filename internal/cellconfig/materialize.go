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

package cellconfig

import (
	"fmt"
	"path"
	"strings"

	"github.com/eminwux/kukeon/internal/apischeme"
	"github.com/eminwux/kukeon/internal/cellblueprint"
	"github.com/eminwux/kukeon/internal/consts"
	"github.com/eminwux/kukeon/internal/errdefs"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// MaterializeWithName converts a CellConfig + its referenced CellBlueprint into
// a runtime CellDoc (issue #625), naming the cell `name` verbatim. It is the
// config analog of cellblueprint.MaterializeWithName, but the two channels
// differ:
//
//   - Scalar values come from cfg.Spec.Values (not --param CLI args); the env
//     fallback is intentionally absent because a Config's values are the
//     persistent record of what the operator chose at apply time. Resolution
//     goes through cellblueprint.ResolveConfig (the lenient channel, #1124):
//     a machine-generated Config carries operator facts the blueprint never
//     declares as parameters, so undeclared keys are tolerated and substituted
//     rather than rejected with the interactive `--param` typo-strictness.
//   - Structural slot fills (repo URLs, secret sources) come from cfg.Spec.Repos
//     and cfg.Spec.Secrets, keyed by slot name. Unknown fills and unfilled
//     required slots are rejected via ValidateSlotFill; optional unfilled slots
//     are dropped from the materialized container. A secret fill for a slot
//     the blueprint does not declare, with its own envName, is delivered to
//     the attachable container (#1911).
//   - cfg.Spec.Env is set on the attachable container over the blueprint's
//     environment (#1911).
//   - cfg.Spec.Tmpfs is mounted on the attachable container, never over a
//     path it already mounts (#1717).
//
// The materialized cell carries the cellconfig.LabelConfig lineage label (AC
// of #625) plus every label the operator set on cfg.Metadata.Labels, and a
// Spec.Provenance block recording the Config binding it was stamped from
// (issue #1021). The cell's scope coordinates come from the Config's metadata,
// not the blueprint's, so a Config in one realm may instantiate a Blueprint in
// another (cross-realm references are explicitly supported by
// CellConfigBlueprintRef).
//
// The cell name is supplied by the caller — materialization no longer derives
// it from cfg.Metadata.Name (epic:cell-identity #1021 severs that assumption;
// the cell's identity is the CellDoc, and the Config name is demoted to
// lineage). Callers resolve the name via the unified generator
// (naming.AllocCellName over cellconfig.Prefix, #1022): an explicit name is
// used verbatim, an omitted one becomes a generated `<prefix>-<6hex>`. An empty
// name is the caller's responsibility (it yields an empty-named cell that fails
// downstream validation) — materialization intentionally does not paper over
// it by reaching back to the Config name.
func MaterializeWithName(
	cfg v1beta1.CellConfigDoc, bp v1beta1.CellBlueprintDoc, name string,
) (v1beta1.CellDoc, error) {
	if err := ValidateSlotFill(cfg, bp); err != nil {
		return v1beta1.CellDoc{}, err
	}

	resolved, err := cellblueprint.ResolveConfig(bp, cfg.Spec.Values, nil)
	if err != nil {
		return v1beta1.CellDoc{}, fmt.Errorf(
			"config %q: resolve blueprint %q: %w",
			cfg.Metadata.Name, bp.Metadata.Name, err,
		)
	}

	containers := make([]v1beta1.ContainerSpec, 0, len(resolved.Spec.Cell.Containers))
	var sources []v1beta1.ContainerRepo
	for _, bc := range resolved.Spec.Cell.Containers {
		cs, fillErr := materializeContainer(bc, cfg)
		if fillErr != nil {
			return v1beta1.CellDoc{}, fillErr
		}
		if bc.Sources != nil {
			sources = append(sources, cs.Repos[len(cs.Repos)-len(cfg.Spec.Sources):]...)
		}
		containers = append(containers, cs)
	}
	// ValidateSlotFill could not judge a ROLE_SOURCE_DIR or a sources root
	// left to a ${PARAM}; both are resolved now (#1910).
	if err = CheckRoleSourceDir(resolved, cfg.Spec.Values, sources); err != nil {
		return v1beta1.CellDoc{}, err
	}

	cellName := strings.TrimSpace(name)
	// Resolve the per-cell ${CELL_NAME} volume template against the cell's name
	// so a Config 1:N binding mints a distinct private Volume per stamped cell
	// (#1017). Shares cellblueprint's expansion so blueprint and config bindings
	// behave identically.
	cellblueprint.ExpandPerCellVolumes(cellName, containers)
	spec := v1beta1.CellSpec{
		ID:                  cellName,
		RealmID:             defaultScope(cfg.Metadata.Realm, consts.KukeonDefaultRealmName),
		SpaceID:             defaultScope(cfg.Metadata.Space, consts.KukeonDefaultSpaceName),
		StackID:             defaultScope(cfg.Metadata.Stack, consts.KukeonDefaultStackName),
		Tty:                 cloneCellTty(resolved.Spec.Cell.Tty),
		Containers:          containers,
		AutoDelete:          resolved.Spec.Cell.AutoDelete || cfg.Spec.AutoDelete,
		NestedCgroupRuntime: resolved.Spec.Cell.NestedCgroupRuntime,
		Provenance:          configProvenance(cfg),
	}
	// What the Config decides for the attachable container alone (#1911):
	// secrets for slots the blueprint does not declare, and spec.env over the
	// blueprint's environment. A cell's own --env is applied by the caller,
	// after this, so it wins over both.
	_, declaredSecrets := declaredSlots(resolved)
	if err = addConfigSecrets(&spec, cfg, declaredSecrets); err != nil {
		return v1beta1.CellDoc{}, fmt.Errorf("config %q: %w", cfg.Metadata.Name, err)
	}
	applyConfigEnv(&spec, cfg.Spec.Env)
	// spec.tmpfs mounts on the attachable container alone, as spec.env
	// reaches it (#1717). A path the container already mounts is refused.
	if err = addConfigTmpfs(&spec, cfg.Spec.Tmpfs); err != nil {
		return v1beta1.CellDoc{}, fmt.Errorf("config %q: %w", cfg.Metadata.Name, err)
	}
	return v1beta1.CellDoc{
		APIVersion: v1beta1.APIVersionV1Beta1,
		Kind:       v1beta1.KindCell,
		Metadata: v1beta1.CellMetadata{
			Name:   cellName,
			Labels: mergeConfigLabel(cfg.Metadata.Labels, cfg.Metadata.Name),
		},
		Spec: spec,
	}, nil
}

// configProvenance builds the Spec.Provenance block for a Config-materialized
// cell: bindingKind=config, the Config's scoped name as the binding ref, and
// the Config's spec.values as the recorded params. EnvOverrides is left for
// the run-time caller to populate from `--env` (the Config path's materialize
// has no CLI env). Issue #1021.
func configProvenance(cfg v1beta1.CellConfigDoc) *v1beta1.CellProvenance {
	prov := &v1beta1.CellProvenance{
		BindingKind: v1beta1.BindingKindConfig,
		BindingRef: v1beta1.CellBindingRef{
			Name:  strings.TrimSpace(cfg.Metadata.Name),
			Realm: strings.TrimSpace(cfg.Metadata.Realm),
			Space: strings.TrimSpace(cfg.Metadata.Space),
			Stack: strings.TrimSpace(cfg.Metadata.Stack),
		},
	}
	if len(cfg.Spec.Values) > 0 {
		params := make(map[string]string, len(cfg.Spec.Values))
		for k, v := range cfg.Spec.Values {
			params[k] = v
		}
		prov.Params = params
	}
	return prov
}

// materializeContainer maps a (resolved) BlueprintContainer to a runtime
// ContainerSpec, applying the Config's repo and secret slot fills. Repos with
// an inline URL pass through (scalar mode); repos with an empty URL whose slot
// the Config fills get the fill's URL/Branch; optional unfilled slots drop. A
// container with a sources list also clones each of the Config's
// spec.sources, after its own repos (#1910).
// Every blueprint secret slot is structural, so a filled slot produces a
// ContainerSecret keyed by the slot's mode (env → env var named EnvName; file
// → read-only mount at MountPath); optional unfilled secret slots drop.
//
// ValidateSlotFill is the gate for "required slot must be filled" / "fill must
// match a declared slot", so this function trusts those invariants and treats
// any still-unfilled required slot here as an internal error rather than a
// user-facing one.
func materializeContainer(
	bc v1beta1.BlueprintContainer, cfg v1beta1.CellConfigDoc,
) (v1beta1.ContainerSpec, error) {
	repos := make([]v1beta1.ContainerRepo, 0, len(bc.Repos))
	for _, r := range bc.Repos {
		if strings.TrimSpace(r.URL) != "" {
			repos = append(repos, r)
			continue
		}
		fill, ok := cfg.Spec.Repos[strings.TrimSpace(r.Name)]
		if !ok {
			if r.Required {
				return v1beta1.ContainerSpec{}, fmt.Errorf(
					"%w: container %q repo slot %q",
					errdefs.ErrConfigRequiredSlotUnfilled, bc.ID, r.Name,
				)
			}
			continue
		}
		filled := r
		filled.URL = strings.TrimSpace(fill.URL)
		if branch := strings.TrimSpace(fill.Branch); branch != "" {
			filled.Branch = branch
		}
		if ref := strings.TrimSpace(fill.Ref); ref != "" {
			filled.Ref = ref
		}
		// A source's own git identity comes from its fill (#1472, step 7).
		if fill.Git != nil {
			filled.Git = fill.Git
		}
		repos = append(repos, filled)
	}
	// A sources list clones every spec.sources entry under its root, after
	// the container's own repos (#1910).
	if bc.Sources != nil {
		placed, err := SourceRepos(bc.Sources.Root, cfg.Spec.Sources, bc.Repos)
		if err != nil {
			return v1beta1.ContainerSpec{}, fmt.Errorf("container %q: %w", bc.ID, err)
		}
		repos = append(repos, placed...)
	}
	// A blueprint may leave a checkout path to a ${PARAM}; now that it is
	// resolved it must be what the parser demands of a literal one.
	for _, r := range repos {
		if !path.IsAbs(strings.TrimSpace(r.Target)) {
			return v1beta1.ContainerSpec{}, fmt.Errorf(
				"%w (container %q repo %q target %q)",
				errdefs.ErrRepoTargetNotAbsolute, bc.ID, r.Name, r.Target,
			)
		}
	}

	secrets := make([]v1beta1.ContainerSecret, 0, len(bc.Secrets))
	for _, slot := range bc.Secrets {
		fill, ok := cfg.Spec.Secrets[strings.TrimSpace(slot.Name)]
		if !ok {
			if slot.Required {
				return v1beta1.ContainerSpec{}, fmt.Errorf(
					"%w: container %q secret slot %q",
					errdefs.ErrConfigRequiredSlotUnfilled, bc.ID, slot.Name,
				)
			}
			continue
		}
		cs, err := materializeSecretSlot(bc.ID, slot, fill)
		if err != nil {
			return v1beta1.ContainerSpec{}, err
		}
		secrets = append(secrets, cs)
	}

	// Each level is validated on its own without the sign-needs-key rule, so a
	// Config may turn signing on for a key its Realm supplies; the merged block
	// is the one that must be complete (#1472, step 6).
	git := containerGit(bc, cfg)
	if err := apischeme.ValidateGit(git); err != nil {
		return v1beta1.ContainerSpec{}, fmt.Errorf("container %q: %w", bc.ID, err)
	}

	cs := v1beta1.ContainerSpec{
		ID:                     bc.ID,
		Root:                   bc.Root,
		Image:                  bc.Image,
		Command:                bc.Command,
		Args:                   bc.Args,
		WorkingDir:             bc.WorkingDir,
		Env:                    bc.Env,
		Volumes:                bc.Volumes,
		Privileged:             bc.Privileged,
		HostNetwork:            bc.HostNetwork,
		HostPID:                bc.HostPID,
		HostCgroup:             bc.HostCgroup,
		User:                   bc.User,
		ReadOnlyRootFilesystem: bc.ReadOnlyRootFilesystem,
		Capabilities:           bc.Capabilities,
		SecurityOpts:           bc.SecurityOpts,
		Devices:                bc.Devices,
		Tmpfs:                  bc.Tmpfs,
		Resources:              bc.Resources,
		Repos:                  repos,
		Git:                    git,
		RestartPolicy:          bc.RestartPolicy,
		Attachable:             bc.Attachable,
		Tty:                    bc.Tty,
		Secrets:                secrets,
	}
	if len(repos) == 0 {
		cs.Repos = nil
	}
	if len(secrets) == 0 {
		cs.Secrets = nil
	}
	return cs, nil
}

// containerGit resolves a container's git block: the Config's git (already
// merged over the Realm/Space/Stack defaults by MergeDefaults) layered over
// whatever the blueprint container itself declares. The root (pause) container
// runs no git, so it never receives the identity or its credentials.
func containerGit(bc v1beta1.BlueprintContainer, cfg v1beta1.CellConfigDoc) *v1beta1.ContainerGit {
	if cfg.Spec.Git == nil || bc.Root {
		return bc.Git
	}
	merged, _ := MergeGit([]GitLayer{
		{Origin: v1beta1.RenderOriginBlueprint, Git: bc.Git},
		{Origin: v1beta1.RenderOriginConfig, Git: cfg.Spec.Git},
	})
	return merged
}

// materializeSecretSlot translates a (slot, fill) pair into a runtime
// ContainerSecret. The blueprint owns the consumption side (mode + env-var name
// or mount path); the Config supplies the source (which kind: Secret provides
// the bytes). Mode "env" (the default when empty) emits an env-var-mode
// ContainerSecret keyed by EnvName; mode "file" emits a file-mode
// ContainerSecret mounted at MountPath. The slot's own Name carries through as
// the ContainerSecret's Name for file mode (used as the staged filename and
// the back-trace label); env mode replaces it with EnvName because
// ContainerSecret.Name doubles as the env-var name when MountPath is empty.
func materializeSecretSlot(
	containerID string, slot v1beta1.BlueprintSecretSlot, fill v1beta1.CellConfigSecretFill,
) (v1beta1.ContainerSecret, error) {
	if fill.SecretRef == nil {
		return v1beta1.ContainerSecret{}, fmt.Errorf(
			"%w: container %q secret slot %q (fill has no secretRef)",
			errdefs.ErrConfigRequiredSlotUnfilled, containerID, slot.Name,
		)
	}
	ref := *fill.SecretRef

	mode := strings.TrimSpace(slot.Mode)
	if mode == "" {
		mode = v1beta1.BlueprintSecretModeEnv
	}
	switch mode {
	case v1beta1.BlueprintSecretModeEnv:
		return v1beta1.ContainerSecret{
			Name:      strings.TrimSpace(slot.EnvName),
			SecretRef: &ref,
		}, nil
	case v1beta1.BlueprintSecretModeFile:
		return v1beta1.ContainerSecret{
			Name:      strings.TrimSpace(slot.Name),
			SecretRef: &ref,
			MountPath: strings.TrimSpace(slot.MountPath),
		}, nil
	default:
		return v1beta1.ContainerSecret{}, fmt.Errorf(
			"%w: container %q secret slot %q mode %q",
			errdefs.ErrBlueprintInvalid, containerID, slot.Name, mode,
		)
	}
}

// mergeConfigLabel returns a label map combining the operator-authored labels
// from the Config's metadata with the kukeon.io/config lineage label pointing
// at the Config that materialized the cell. The lineage label wins on a
// collision so a Config cannot accidentally shadow its own provenance. The
// relationship is 1:N — a single Config may stamp many cells (epic:cell-
// identity #1021 demotes this label from identity to lineage); the cell's
// identity is its own name, recorded on the CellDoc, not this label.
func mergeConfigLabel(in map[string]string, configName string) map[string]string {
	out := make(map[string]string, len(in)+1)
	for k, v := range in {
		out[k] = v
	}
	out[LabelConfig] = configName
	return out
}

// defaultScope returns the trimmed scope coordinate, or def when it is empty.
// The CLI create path (cmd/kuke/run/run.go) defaults an omitted realm/space/
// stack to `default` before persisting the cell, so a Config that carries an
// empty coordinate must materialize to the same `default` here — otherwise the
// reconciler's re-materialization yields `"" != "default"` against the live
// cell and apply.DiffCell reports a permanent spurious OutOfSync (#1133). This
// hardens the reconcile path at its source, independent of whichever binding
// produced the Config.
func defaultScope(v, def string) string {
	if trimmed := strings.TrimSpace(v); trimmed != "" {
		return trimmed
	}
	return def
}

// cloneCellTty deep-copies a *CellTty so mutations on the materialized cell do
// not leak back into the blueprint document. Mirrors
// cellblueprint.cloneCellTty's contract.
func cloneCellTty(in *v1beta1.CellTty) *v1beta1.CellTty {
	if in == nil {
		return nil
	}
	out := *in
	return &out
}
