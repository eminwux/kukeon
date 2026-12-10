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
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/eminwux/kukeon/internal/cellblueprint"
	"github.com/eminwux/kukeon/internal/cellconfig"
	"github.com/eminwux/kukeon/internal/gitcred"
	"github.com/eminwux/kukeon/pkg/api/errdefs"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/component"
	"github.com/eminwux/kukeon/pkg/team/config"
	"github.com/eminwux/kukeon/pkg/team/connector"
)

// labelTrue is the value of a boolean label, such as kukeon.io/template or
// kukeon.io/host-identity.
const labelTrue = "true"

// roleParam is the parameter that defaults to the role's path in its source.
const roleParam = "ROLE"

// planSecrets decides, for one pair, which optional components it enables and
// which runtime secret fills each blueprint secret slot.
//
// A team entry may add secret names of its own (`roles[].needs.secrets`); they
// resolve like the role's.
//
// A role names what it needs three ways: `connectors` / `forges` (connectors
// of the catalog and components of the library), and the secret names in
// `harnesses.<h>.secrets` / `needs.secrets`. A secret name selects, in order:
// the component slot of that name or that lists it as an alias (`gh-token`
// enables the github connector), the harness or harness-mode slot of that
// name, and otherwise a fill the Config delivers as its own environment
// variable, which the shared blueprint does not declare (issue #1911).
//
// A slot is filled in the Config only when its identity was chosen: by the
// team's `connectors`, or by a recorded or TeamDefaults binding that names
// something other than the default secret. Every other slot is left to the
// Realm → Space → Stack defaults (issue #1548), so it resolves when a cell is
// created and follows a later change of a default.
//
//nolint:funlen,gocyclo,cyclop // the ways a role names a secret, resolved in their documented order.
func planSecrets(
	plan *pairPlan, lib []component.Component, catalog *connector.Catalog, secrets *secretBindings,
) error {
	enable := func(name string) error {
		i := slices.IndexFunc(lib, func(c component.Component) bool { return c.Metadata.Name == name })
		if i < 0 {
			return fmt.Errorf("role names unknown component %q", name)
		}
		for _, need := range append([]string{name}, lib[i].Spec.Needs...) {
			if !slices.Contains(plan.components, need) {
				plan.components = append(plan.components, need)
			}
		}
		return nil
	}
	names := union(plan.role.Spec.Needs.Secrets, plan.settings.Secrets)
	// Secrets the team adds for this deployment (issue #1509).
	if plan.selection.Needs != nil {
		names = union(names, plan.selection.Needs.Secrets)
	}
	if err := planConnectors(plan, lib, catalog, names, enable); err != nil {
		return err
	}
	for _, name := range plan.role.Spec.Forges {
		if err := enableKind(lib, name, api.ComponentKindForge, "forges", enable); err != nil {
			return err
		}
	}

	harnessSlots := slices.Clone(plan.definition.Spec.Secrets)
	for _, mode := range plan.definition.Spec.Modes {
		harnessSlots = append(harnessSlots, mode.Secrets...)
	}
	bound := map[string]bool{}
	fill := func(slot api.BlueprintSecretSlot, binding config.SecretBinding, isDefault bool) {
		if slot.Mode == "" {
			slot.Mode = api.BlueprintSecretModeEnv
		}
		plan.fills = append(plan.fills, secretFill{slot: slot, binding: binding, isDefault: isDefault})
		bound[slot.Name] = true
	}
	groupTaken := func(c component.Component) bool {
		if c.Spec.Group == "" {
			return false
		}
		return slices.ContainsFunc(lib, func(other component.Component) bool {
			return other.Spec.Group == c.Spec.Group && other.Metadata.Name != c.Metadata.Name &&
				slices.Contains(plan.components, other.Metadata.Name)
		})
	}
	// A role-listed secret name that selects a component slot keeps the
	// binding recorded under that name.
	named := map[string]namedBinding{}
	for _, name := range names {
		binding, isDefault, err := secrets.lookup(name)
		if err != nil {
			return err
		}
		if c, slot, ok := aliasSlot(lib, name); ok && rendersInto(c, plan.definition, catalog) {
			// The method the team chose (or an earlier name selected) wins
			// over another method of the same group.
			if groupTaken(c) {
				continue
			}
			if err = enable(c.Metadata.Name); err != nil {
				return err
			}
			secretName := slot.SecretName
			if secretName == "" {
				secretName = slot.Name
			}
			if _, set := named[slot.Name]; !set {
				named[slot.Name] = namedBinding{binding: binding, isDefault: secrets.isDefault(binding, secretName)}
			}
			continue
		}
		if i := slices.IndexFunc(harnessSlots, func(s api.BlueprintSecretSlot) bool { return s.Name == name }); i >= 0 {
			if binding.EnvName != harnessSlots[i].EnvName {
				return fmt.Errorf(
					"secret %q: binding envName %s differs from the harness destination %s; a shared blueprint fixes secret destinations",
					name,
					binding.EnvName,
					harnessSlots[i].EnvName,
				)
			}
			fill(harnessSlots[i], binding, isDefault)
			continue
		}
		if i := slices.IndexFunc(plan.extraSecrets, func(s api.BlueprintSecretSlot) bool {
			return s.EnvName == binding.EnvName
		}); i >= 0 {
			return fmt.Errorf("secrets %q and %q: conflicting secret environment destinations (%s)",
				plan.extraSecrets[i].Name, name, binding.EnvName)
		}
		slot := api.BlueprintSecretSlot{Name: name, Mode: api.BlueprintSecretModeEnv, EnvName: binding.EnvName}
		plan.extraSecrets = append(plan.extraSecrets, slot)
		// No slot of the blueprint can take a scope default, so the Config
		// always names the Secret, the default one included.
		fill(slot, binding, false)
	}
	// The slots of the enabled components.
	for _, c := range lib {
		if !slices.Contains(plan.components, c.Metadata.Name) {
			continue
		}
		for _, slot := range c.Spec.Secrets {
			if bound[slot.Name] {
				continue
			}
			rendered := componentSlot(slot)
			chosen, ok, err := identityChoice(plan, c)
			if err != nil {
				return err
			}
			if ok {
				fill(rendered, config.SecretBinding{Name: slot.Name, SecretRef: chosen, EnvName: slot.EnvName}, false)
				continue
			}
			if nb, set := named[slot.Name]; set {
				fill(rendered, nb.binding, nb.isDefault)
				continue
			}
			binding, isDefault, err := secrets.component(slot)
			if err != nil {
				return err
			}
			fill(rendered, binding, isDefault)
		}
	}
	// Keep the library's order so a Config lists components deterministically.
	ordered := make([]string, 0, len(plan.components))
	for _, c := range lib {
		if slices.Contains(plan.components, c.Metadata.Name) {
			ordered = append(ordered, c.Metadata.Name)
		}
	}
	plan.components = ordered
	return nil
}

type namedBinding struct {
	binding   config.SecretBinding
	isDefault bool
}

// componentSlot renders a library secret slot as the blueprint slot it
// becomes: an env variable, or a mounted file for a file-delivered connector.
func componentSlot(slot component.Secret) api.BlueprintSecretSlot {
	out := api.BlueprintSecretSlot{Name: slot.Name, EnvName: slot.EnvName, Required: slot.Required}
	if slot.MountPath != "" {
		out.Mode, out.MountPath, out.EnvName = api.BlueprintSecretModeFile, slot.MountPath, ""
	}
	return out
}

func enableKind(lib []component.Component, name, kind, field string, enable func(string) error) error {
	i := slices.IndexFunc(lib, func(c component.Component) bool { return c.Metadata.Name == name })
	if i < 0 || lib[i].Spec.Kind != kind {
		return fmt.Errorf("role %s: unknown %s component %q", field, kind, name)
	}
	return enable(name)
}

// aliasSlot finds the component secret slot a role secret name selects: the
// slot of that name, or one that lists it as a transition-era alias.
func aliasSlot(lib []component.Component, name string) (component.Component, component.Secret, bool) {
	for _, c := range lib {
		for _, slot := range c.Spec.Secrets {
			if slot.Name == name || slices.Contains(slot.Aliases, name) {
				return c, slot, true
			}
		}
	}
	return component.Component{}, component.Secret{}, false
}

// cellEnvironment are the cell environment names the shared blueprint or the
// runtime sets; a role parameter, exported under its own name, must not
// replace them.
//
//nolint:gochecknoglobals // package-level membership list, read-only.
var cellEnvironment = []string{
	"PATH", "HOME", "IS_SANDBOX", "KUKEON_HOST", "GIT_SSH_COMMAND", "GIT_CONFIG_SYSTEM",
}

// planParameters records the role-declared parameters the shared blueprint
// does not already declare, and checks each has a value: the operator's, or
// the default the role declares for it.
func planParameters(plan *pairPlan, cfg *config.TeamDefaults) error {
	known := map[string]bool{"PROMPT": true, "AGENT_NAME": true}
	for name := range composed {
		known[name] = true
	}
	for _, p := range plan.definition.Spec.Parameters {
		known[p.Name] = true
	}
	for _, mode := range plan.definition.Spec.Modes {
		for _, p := range mode.Parameters {
			known[p.Name] = true
		}
	}
	// Check every name before resolving any: a repeated name is a duplicate
	// whether its entries are bare or defaulted (#1581), and it must be
	// reported as that rather than as a missing value for its first entry.
	seen := map[string]bool{}
	for _, param := range plan.role.Spec.Needs.Params {
		name := param.Name
		if !parameterName.MatchString(name) {
			return fmt.Errorf("role needs.params: invalid parameter name %q", name)
		}
		if slices.Contains(cellEnvironment, name) {
			return fmt.Errorf("role needs.params: %q is reserved in the cell environment", name)
		}
		if seen[name] {
			return fmt.Errorf("role needs.params: duplicate parameter %q", name)
		}
		seen[name] = true
	}
	for _, param := range plan.role.Spec.Needs.Params {
		name := param.Name
		if known[name] {
			if param.Default != nil {
				return fmt.Errorf("role needs.params: %q is declared by the blueprint; a role cannot default it", name)
			}
			continue
		}
		if param.Default != nil {
			if plan.paramDefaults == nil {
				plan.paramDefaults = map[string]string{}
			}
			plan.paramDefaults[name] = *param.Default
		} else if _, supplied := cfg.Spec.Parameters[name]; !supplied && name != roleParam {
			return fmt.Errorf("spec.parameters: missing required parameter %q", name)
		}
		if !slices.Contains(plan.extraParams, name) {
			plan.extraParams = append(plan.extraParams, name)
		}
	}
	return nil
}

// bind writes the CellConfig of one pair: the answers to the shared
// blueprint's form.
func bind(
	plan *pairPlan, bp *api.CellBlueprintDoc, cfg *config.TeamDefaults, team *config.Team, opts Options,
) (Pair, error) {
	name := plan.configName()
	cc := &api.CellConfigDoc{
		APIVersion: api.APIVersionV1Beta1, Kind: api.KindCellConfig,
		Metadata: api.CellConfigMetadata{
			Name: name, Realm: opts.Scope.Realm, Space: opts.Scope.Space, Stack: opts.Scope.Stack,
			Labels: map[string]string{
				api.LabelTeam:    plan.team,
				api.LabelRole:    plan.selection.Name,
				api.LabelHarness: plan.hsel.Name,
			},
		},
		Spec: api.CellConfigSpec{
			Blueprint:  api.CellConfigBlueprintRef{Name: bp.Metadata.Name, Realm: bp.Metadata.Realm},
			Values:     map[string]string{},
			Secrets:    map[string]api.CellConfigSecretFill{},
			Components: slices.Clone(plan.components),
		},
	}
	if plan.role.Spec.HostIdentity {
		cc.Metadata.Labels[api.LabelHostIdentity] = labelTrue
	}
	pair := Pair{Role: plan.selection.Name, Harness: plan.hsel.Name, Image: plan.image, Blueprint: bp, Config: cc}

	// Capabilities the role needs beyond what the blueprint and the
	// components the Config enables already require (`root` comes with the
	// root component, #1911).
	covered := slices.Clone(bp.Spec.Requires)
	for _, c := range bp.Spec.Components {
		if !c.Optional || slices.Contains(cc.Spec.Components, c.Name) {
			covered = append(covered, c.Requires...)
		}
	}
	for _, need := range plan.needs {
		if !slices.Contains(covered, need) && need != plan.hsel.Name {
			cc.Spec.Requires = append(cc.Spec.Requires, need)
		}
	}
	if err := bindValues(plan, bp, cfg, cc); err != nil {
		return Pair{}, err
	}
	if err := bindSources(plan, cc, team); err != nil {
		return Pair{}, err
	}
	if err := checkConfigDestinations(plan, bp); err != nil {
		return Pair{}, err
	}
	if err := bindTmpfs(plan, bp, cc); err != nil {
		return Pair{}, err
	}
	// The identity the team chose for git goes into the Config (issue #1548).
	if plan.git != nil {
		git := *plan.git
		cc.Spec.Git = &git
	}
	for _, fill := range plan.fills {
		ref := fill.binding.SecretRef
		// A default is not a fill: the Config inherits it from the scope
		// defaults when a cell is created.
		if !fill.isDefault {
			out := api.CellConfigSecretFill{
				SecretRef: &api.ContainerSecretRef{
					Name: ref.Name, Realm: ref.Realm, Space: ref.Space, Stack: ref.Stack, Cell: ref.Cell,
				},
			}
			// A secret the blueprint has no slot for names its own
			// environment variable (#1911).
			if plan.isExtraSecret(fill.slot.Name) {
				out.EnvName = fill.slot.EnvName
			}
			cc.Spec.Secrets[fill.slot.Name] = out
		}
		var source *config.SecretSource
		if fill.binding.Source != nil {
			copySource := *fill.binding.Source
			source = &copySource
		}
		pair.Secrets = append(pair.Secrets, SecretRequirement{
			Identifier: fill.slot.Name, Container: workContainer, Destination: fill.slot,
			Reference: ref, Source: source, Default: fill.isDefault,
		})
	}
	return pair, nil
}

func bindValues(plan *pairPlan, bp *api.CellBlueprintDoc, cfg *config.TeamDefaults, cc *api.CellConfigDoc) error {
	settings := plan.settings
	root := plan.profile.Root
	sandbox, approval := settings.Sandbox, settings.Approval
	if sandbox == "" || root {
		sandbox = "danger-full-access"
	}
	if approval == "" || root {
		approval = "never"
	}
	initial := plan.selection.InitialPath
	if initial == "" {
		initial = home
	}
	initial = strings.Replace(initial, "$HOME", home, 1)
	if initial != "/" && !config.SafePath(initial) {
		return errors.New("INITIAL_PATH: require absolute safe launch directory")
	}
	if !config.SafePath(plan.roleSource.ClonePath) {
		return errors.New("ROLE_SOURCE_DIR: require absolute safe checkout path")
	}
	facts := map[string]string{
		"IMAGE":              plan.image.Image,
		"ROLE_SOURCE_DIR":    plan.roleSource.ClonePath,
		"ROLE_PATH":          plan.selection.Path,
		"INITIAL_PATH":       initial,
		"HARNESS_SETTINGS":   settings.Settings,
		"ROLE_NAME":          plan.role.Metadata.Name,
		"SANDBOX":            sandbox,
		"APPROVAL":           approval,
		"PERMISSIONS":        settings.Permissions,
		"COMMAND":            settings.Command,
		"AGENT_NAME":         cc.Metadata.Name,
		"STATE_VOLUME":       plan.stateVolume(),
		"STATE_VOLUME_REALM": cc.Metadata.Realm,
		"STATE_VOLUME_SPACE": cc.Metadata.Space,
		"STATE_VOLUME_STACK": cc.Metadata.Stack,
	}
	if err := bindHarnessState(plan, cc, facts); err != nil {
		return err
	}
	if project, ok := runtimeSource(plan.sources, projectSource); ok {
		facts["PROJECT_DIR"] = project.ClonePath
	}
	// ROLE_SOURCE_REPO is a fact for role defaults to reference, not a
	// blueprint parameter.
	defaultFacts := maps.Clone(facts)
	defaultFacts[roleSourceRepoFact] = sourceRepo(plan.roleSource.URL)
	defaults, err := roleDefaults(plan, defaultFacts, cfg.Spec.Parameters)
	if err != nil {
		return err
	}
	declared := allParameters(bp)
	for name, param := range declared {
		value, ok := facts[name]
		if def, set := defaults[name]; set {
			value, ok = def, true
		}
		if override, set := cfg.Spec.Parameters[name]; set && !composed[name] {
			value, ok = override, true
		}
		if !ok && name == roleParam {
			value, ok = plan.selection.Path, true
		}
		if !ok {
			continue
		}
		// An empty fact leaves the blueprint default in charge (e.g. a role
		// with no OpenCode permissions setting).
		if value == "" && param.Default != nil {
			continue
		}
		cc.Spec.Values[name] = value
	}
	// A role's own parameters go to the Config's spec.env, in the order the
	// role lists them: the blueprint does not declare them (#1911).
	for _, name := range plan.extraParams {
		value, ok := defaults[name]
		if override, set := cfg.Spec.Parameters[name]; set {
			value, ok = override, true
		}
		if !ok && name == roleParam {
			value = plan.selection.Path
		}
		cc.Spec.Env = append(cc.Spec.Env, name+"="+value)
	}
	for _, name := range plan.role.Spec.Needs.ParamNames() {
		if _, ok := declared[name]; !ok && !slices.Contains(plan.extraParams, name) {
			return fmt.Errorf("template did not declare required parameter %q", name)
		}
	}
	return nil
}

// checkConfigDestinations refuses a role parameter or secret the Config sets on
// the attachable container (#1911) under a name the blueprint already uses
// there. The blueprint is flattened with every component and every mode, as
// checkDestinations does for the blueprint itself: a name that collides only
// in one mode, or only with one connector, would otherwise surface when a cell
// is created that way.
func checkConfigDestinations(plan *pairPlan, bp *api.CellBlueprintDoc) error {
	if len(plan.extraParams) == 0 && len(plan.extraSecrets) == 0 {
		return nil
	}
	view, err := cellblueprint.Flatten(*bp, cellblueprint.FlattenOptions{All: true})
	if err != nil {
		return err
	}
	owner := map[string]string{}
	for _, c := range view.Doc.Spec.Cell.Containers {
		if c.ID != workContainer {
			continue
		}
		for _, entry := range c.Env {
			owner[envName(entry)] = "the blueprint's environment"
		}
		for _, slot := range c.Secrets {
			if slot.Mode != api.BlueprintSecretModeFile && slot.EnvName != "" {
				owner[slot.EnvName] = fmt.Sprintf("secret slot %q", slot.Name)
			}
		}
	}
	for _, name := range plan.extraParams {
		if by, taken := owner[name]; taken {
			return fmt.Errorf("%w: role needs.params %q: blueprint %s already sets it (%s)",
				errdefs.ErrConfigEnv, name, bp.Metadata.Name, by)
		}
	}
	for _, slot := range plan.extraSecrets {
		if by, taken := owner[slot.EnvName]; taken {
			return fmt.Errorf("%w: secret %q: destination %s is already set by blueprint %s (%s)",
				errdefs.ErrConfigSecretFillEnvName, slot.Name, slot.EnvName, bp.Metadata.Name, by)
		}
		if slices.Contains(plan.extraParams, slot.EnvName) {
			return fmt.Errorf("%w: secret %q: destination %s is also a role parameter",
				errdefs.ErrConfigSecretFillEnvName, slot.Name, slot.EnvName)
		}
	}
	return nil
}

// bindTmpfs writes the role entry's tmpfs mounts into the Config's spec.tmpfs
// (issue #1717). A path the blueprint's work container already mounts, once
// the Config's components are folded in, is refused: the Config would fail at
// apply.
func bindTmpfs(plan *pairPlan, bp *api.CellBlueprintDoc, cc *api.CellConfigDoc) error {
	if len(plan.selection.Tmpfs) == 0 {
		return nil
	}
	where := fmt.Sprintf("team %q role entry %q", plan.team, plan.selection.Name)
	mounts := make([]api.ContainerTmpfsMount, 0, len(plan.selection.Tmpfs))
	for _, mount := range plan.selection.Tmpfs {
		size, err := config.ParseSize(mount.Size)
		if err != nil {
			return fmt.Errorf("%w: %s: tmpfs path %q: %w", errdefs.ErrConfigTmpfs, where, mount.Path, err)
		}
		mounts = append(mounts, api.ContainerTmpfsMount{Path: mount.Path, SizeBytes: size})
	}
	if err := cellconfig.ValidateTmpfs(mounts); err != nil {
		return fmt.Errorf("%s: %w", where, err)
	}
	flat, err := cellblueprint.Flatten(*bp, cellblueprint.FlattenOptions{Components: cc.Spec.Components})
	if err != nil {
		return err
	}
	if err = cellconfig.CheckTmpfsAgainstBlueprint(mounts, flat.Doc); err != nil {
		return fmt.Errorf("%s: blueprint %s: %w", where, bp.Metadata.Name, err)
	}
	cc.Spec.Tmpfs = mounts
	return nil
}

// isExtraSecret reports whether name is a role secret no blueprint slot
// covers, which the Config fills with its own envName.
func (p *pairPlan) isExtraSecret(name string) bool {
	return slices.ContainsFunc(p.extraSecrets, func(s api.BlueprintSecretSlot) bool { return s.Name == name })
}

// stateVolume names the Volume holding the pair's harness state: the pair's
// CellConfig name plus `-state`. The pair config, its task configs and the
// sweep cell share it, so one harness login covers every cell of the role ×
// harness. Compose rejects two pairs whose names join to the same string, so
// two pairs never share a state volume by accident.
// bindHarnessState applies the team's choices for the connector that
// authenticates the pair's harness to where the harness keeps its state (issue
// #1685): a login identity named for a login method replaces the team's own
// state volume, scope included, and `state` is carried to the Config. Without
// either the Config keeps `<team>-<role>-<harness>-state` and persistent
// state, exactly as before.
func bindHarnessState(plan *pairPlan, cc *api.CellConfigDoc, facts map[string]string) error {
	if plan.harnessConnector == "" {
		return nil
	}
	choice, ok := plan.choice(plan.harnessConnector)
	if !ok {
		return nil
	}
	if choice.Identity != "" && plan.harnessMethod.Delivery == api.ConnectorDeliveryStateVolume {
		ref, err := config.ParseIdentity(choice.Identity, plan.realm)
		if err != nil {
			return fmt.Errorf("connector %s: identity: %w", plan.harnessConnector, err)
		}
		if err = checkHostIdentityChoice(plan, ref); err != nil {
			return err
		}
		facts["STATE_VOLUME"] = ref.Name
		facts["STATE_VOLUME_REALM"] = ref.Realm
		facts["STATE_VOLUME_SPACE"] = ref.Space
		facts["STATE_VOLUME_STACK"] = ref.Stack
	}
	if choice.State != "" && choice.State != config.StatePersistent {
		cc.Spec.State = choice.State
	}
	return nil
}

// checkHostIdentityChoice refuses a host login identity (issue #1877) for a
// role that does not declare spec.hostIdentity: the role's installer may
// delete or replace files in the user's own login folder.
func checkHostIdentityChoice(plan *pairPlan, ref config.SecretRef) error {
	if plan.hostVolume == nil || plan.role.Spec.HostIdentity {
		return nil
	}
	isHost, err := plan.hostVolume(api.VolumeRef{Name: ref.Name, Realm: ref.Realm, Space: ref.Space, Stack: ref.Stack})
	if err != nil {
		return fmt.Errorf("connector %s: identity %s: %w", plan.harnessConnector, ref.Name, err)
	}
	if isHost {
		return fmt.Errorf(
			"connector %s: identity %s is a host login identity, and role %s does not declare spec.hostIdentity",
			plan.harnessConnector,
			ref.Name,
			plan.role.Metadata.Name,
		)
	}
	return nil
}

func (p *pairPlan) stateVolume() string {
	return p.configName() + config.StateVolumeSuffix
}

// bindSources lists every runtime source of the pair in the Config's
// spec.sources (#1910), each at its clonePath. Entries keep the old slot
// names: the role's own source is role-source, the project is project, and
// any other cloned source is named after itself. kukeond refuses a
// clonePath outside the blueprint's sources root (home) when the Config is
// applied. The role's own source is required: its cells cannot start
// without the role.
// ROLE_SOURCE_DIR and PROJECT_DIR already point at those clone paths
// (bindValues).
func bindSources(plan *pairPlan, cc *api.CellConfigDoc, team *config.Team) error {
	for _, source := range plan.sources {
		if !config.ValidName(source.Name) || !config.SafePath(source.ClonePath) {
			return fmt.Errorf("sources: %q requires a safe name and clonePath", source.Name)
		}
		ref := source.Tag
		if source.Commit != "" {
			ref = source.Commit
		}
		// Add's project declaration distinguishes a tag from a same-named
		// branch all the way through the runtime checkout contract.
		if source.Name == projectSource && team.Spec.ProjectSource != nil && team.Spec.ProjectSource.Tag != "" {
			ref = "refs/tags/" + team.Spec.ProjectSource.Tag
		}
		role := source.Name == plan.roleSource.Name
		name := source.Name
		if role {
			name = roleSourceEntry
		}
		cc.Spec.Sources = append(cc.Spec.Sources, api.CellConfigSource{
			Name: name, URL: gitcred.TransportURL(source.URL, source.Transport), Branch: source.Branch, Ref: ref,
			Target: source.ClonePath, Required: role, Git: repoGit(source.Git), Transport: source.Transport,
		})
	}
	if !slices.ContainsFunc(cc.Spec.Sources, func(s api.CellConfigSource) bool {
		return s.Name == roleSourceEntry
	}) {
		return errors.New("sources: role source is not cloned at runtime")
	}
	return nil
}

func identity(in *config.Identity) *api.GitIdentity {
	if in == nil {
		return nil
	}
	return &api.GitIdentity{Name: in.Name, Email: in.Email}
}

func secretRef(in config.SecretRef) *api.ContainerSecretRef {
	return &api.ContainerSecretRef{Name: in.Name, Realm: in.Realm, Space: in.Space, Stack: in.Stack, Cell: in.Cell}
}

func signing(in *config.GitSigning) *api.GitSigning {
	if in == nil {
		return nil
	}
	out := &api.GitSigning{SecretRef: secretRef(in.SecretRef)}
	if in.AllowedSignersRef != nil {
		out.AllowedSignersRef = secretRef(*in.AllowedSignersRef)
	}
	return out
}

// repoGit renders the identity one source states for itself into its repo
// fill. Unset fields fall back to the cell's default identity at run time.
func repoGit(in *config.SourceGit) *api.RepoGit {
	if in == nil {
		return nil
	}
	out := &api.RepoGit{
		Author: identity(in.Author), Committer: identity(in.Committer),
		Signing: signing(in.Signing), Sign: slices.Clone(in.Sign),
	}
	// A stored Source's git identity (#1643, D2) is the repo fill's: kukeond
	// expands it into the source's author, credential and signing key.
	if in.IdentityRef != nil {
		out.IdentityRef = secretRef(*in.IdentityRef)
	}
	if c := in.Credential; c != nil {
		out.Credential = &api.GitCredential{
			SecretRef: secretRef(c.SecretRef), User: c.User, Port: c.Port, HostKeyPolicy: c.HostKeyPolicy,
		}
	}
	return out
}

// StoredSourceEntry is the spec.sources entry a Config clones a stored Source
// with, under name: its address, ref and git identity, copied as
// bindSources copies a team's source. It has no target, so it is cloned at
// <sources root>/<name>, and the Config does not follow the Source
// afterwards (issue #1916).
func StoredSourceEntry(name string, spec config.SourceSpec) api.CellConfigSource {
	ref := spec.Tag
	if spec.Commit != "" {
		ref = spec.Commit
	}
	return api.CellConfigSource{
		Name: name, URL: gitcred.TransportURL(spec.URL, spec.Transport), Branch: spec.Branch, Ref: ref,
		Git: repoGit(spec.Git), Transport: spec.Transport,
	}
}

// sshSources names every runtime-cloned source that clones over SSH and
// states no credential of its own: its cells need a git identity with a key
// for the host (issue #1591). A source's transport, when it states one,
// decides; otherwise its address does (#1998).
func sshSources(sources []config.Source) []string {
	var names []string
	for _, source := range sources {
		if source.ClonePath == "" ||
			(source.Git != nil && (source.Git.Credential != nil || source.Git.IdentityRef != nil)) {
			continue
		}
		url := gitcred.TransportURL(source.URL, source.Transport)
		if gitcred.ParseRemote(url).Transport == gitcred.TransportSSH {
			names = append(names, source.Name)
		}
	}
	return names
}

func envName(value string) string { name, _, _ := strings.Cut(value, "="); return name }
