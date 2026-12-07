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

package v1beta1

import "time"

// CellConfigDoc is the top-level document for a daemon-stored cell *identity*
// (kind: CellConfig, issue #624, phase 4b-i of #423). Where a CellBlueprint is
// the parametrized template (the "what"), a CellConfig binds that template to a
// concrete instance (the "which one"): it references a Blueprint by name+scope,
// supplies the scalar `values` and the structural repo/secret slot fills, and
// owns the deterministic name of the at-most-one live cell it materializes.
//
// This kind ships the schema, daemon storage, `kuke apply`, slot-fill
// validation against the referenced Blueprint, and the stable-name + back-ref
// identity primitives. The runtime state machine that drives
// materialise/attach/start/refuse — and the `kuke run -c` verb it serves —
// lands in #625.
//
// Status is daemon-owned and read-only: it is reported on a get and dropped
// from an applied document. Today it carries only the schedule state of a
// Config with a spec.schedule (#1503).
type CellConfigDoc struct {
	APIVersion Version            `json:"apiVersion"       yaml:"apiVersion"`
	Kind       Kind               `json:"kind"             yaml:"kind"`
	Metadata   CellConfigMetadata `json:"metadata"         yaml:"metadata"`
	Spec       CellConfigSpec     `json:"spec"             yaml:"spec"`
	Status     *CellConfigStatus  `json:"status,omitempty" yaml:"status,omitempty"`
}

// CellConfigMetadata identifies a Config by name and the scope it is bound to.
// Like a CellBlueprint (and unlike a Secret) a Config is scopable at realm,
// space, or stack only — never cell: a Config materializes a cell, so scoping
// it to a single cell is nonsensical. The scope is the deepest non-empty
// coordinate; a deeper coordinate requires every shallower one. Realm is always
// required. Labels are copied onto the materialized cell in addition to the
// kukeon.io/config back-reference label.
type CellConfigMetadata struct {
	// Name is the config's name, unique within its scope. A Config is a 1:N
	// binding (epic:cell-identity #1020): it may stamp many cells, each owning
	// its own identity on the CellDoc. When Spec.Prefix is unset, Name is also
	// the default cell-name prefix the unified generator uses (see
	// internal/cellconfig.Prefix).
	Name string `json:"name"                  yaml:"name"`
	// Realm is the always-required top-level scope coordinate.
	Realm string `json:"realm"                 yaml:"realm"`
	// Space, when set, scopes the config to a space within Realm.
	Space string `json:"space,omitempty"       yaml:"space,omitempty"`
	// Stack, when set, scopes the config to a stack within Space.
	Stack string `json:"stack,omitempty"       yaml:"stack,omitempty"`
	// Labels are copied onto the cell materialized from this config, in
	// addition to the kukeon.io/config back-reference label.
	Labels map[string]string `json:"labels,omitempty"      yaml:"labels,omitempty"`
	// Annotations carry non-identifying metadata about the config. Unlike
	// Labels they are not copied onto the materialized cell.
	Annotations map[string]string `json:"annotations,omitempty" yaml:"annotations,omitempty"`
}

// CellConfigSpec binds a referenced Blueprint to a concrete instance: the
// scalar `values` filled into the blueprint's `${KEY}` parameters, and the
// structural repo/secret slot fills keyed by the blueprint's slot names. Values
// are stored verbatim and resolved at run time (#625); the repo/secret maps are
// validated against the referenced blueprint's declared slots at apply time.
type CellConfigSpec struct {
	// Prefix overrides the cell-name prefix used when the unified generator
	// derives a `<prefix>-<6hex>` name for a cell materialized from this Config
	// with no explicit name (epic:cell-identity #1022); when unset it defaults
	// to metadata.name. Mirrors CellBlueprintSpec.Prefix — a Config is a 1:N
	// binding, so each `create cell --from-config` (no name) stamps a fresh
	// hex-suffixed cell.
	Prefix string `json:"prefix,omitempty"     yaml:"prefix,omitempty"`
	// Blueprint references the CellBlueprint this config instantiates.
	Blueprint CellConfigBlueprintRef `json:"blueprint"            yaml:"blueprint"`
	// Values fill the referenced blueprint's `${KEY}` scalar parameters. Stored
	// verbatim here; resolution happens at run time (#625).
	Values map[string]string `json:"values,omitempty"     yaml:"values,omitempty"`
	// Repos fills the blueprint's structural repo slots, keyed by slot name.
	Repos map[string]CellConfigRepoFill `json:"repos,omitempty"      yaml:"repos,omitempty"`
	// Sources lists the git sources the cell clones into the blueprint's
	// sources list (BlueprintContainer.Sources). Only a blueprint that
	// declares a sources list accepts it. Issue #1910.
	Sources []CellConfigSource `json:"sources,omitempty"    yaml:"sources,omitempty"`
	// Secrets fills the blueprint's structural secret slots, keyed by slot name.
	Secrets map[string]CellConfigSecretFill `json:"secrets,omitempty"    yaml:"secrets,omitempty"`
	// Requires adds image capabilities this Config's cells need on top of the
	// blueprint's and its enabled components' (e.g. [go]).
	Requires []string `json:"requires,omitempty"   yaml:"requires,omitempty"`
	// Components enables the blueprint's optional components, by name. This
	// is also where a Config chooses its security posture: a blueprint
	// carries running as root, privileged mode and host mounts as optional
	// components (issue #1911).
	Components []string `json:"components,omitempty" yaml:"components,omitempty"`
	// Env lists `KEY=VALUE` entries kukeond sets on the cell's attachable
	// container (the one `kuke create cell --env` reaches) and on no other.
	// They win over a value the blueprint sets for the same name; a cell's
	// own `--env` wins over both. Values are literal: no ${PARAM}
	// substitution. Issue #1911.
	Env []string `json:"env,omitempty"        yaml:"env,omitempty"`
	// Tmpfs lists tmpfs mounts kukeond adds to the cell's attachable
	// container (the one spec.env reaches) and to no other. Each path is
	// absolute, and the blueprint, with the Config's enabled components, must
	// not already mount it. Options are not supported. Issue #1717.
	Tmpfs []ContainerTmpfsMount `json:"tmpfs,omitempty"      yaml:"tmpfs,omitempty"`
	// Modes selects which of the blueprint's harness modes this Config's
	// cells may be created in, and the default. Unset allows every mode the
	// blueprint declares.
	Modes *CellConfigModes `json:"modes,omitempty"      yaml:"modes,omitempty"`
	// Git overrides the git identity, credentials and signing config the
	// cell inherits from its Realm → Space → Stack defaults: author,
	// committer and signing replace the inherited value, credentials merge
	// by host.
	Git *ContainerGit `json:"git,omitempty"        yaml:"git,omitempty"`
	// AutoDelete marks every cell materialized from this Config for deletion
	// once its run ends — the same deletion `kuke run --rm` asks for. It is
	// OR'd with the blueprint's own spec.cell.autoDelete, and set on the
	// Config rather than the blueprint because a blueprint is shared across
	// modes and roles (kuke team task configs, #1491).
	AutoDelete bool `json:"autoDelete,omitempty" yaml:"autoDelete,omitempty"`
	// Schedule, when set, has kukeond create and start a fresh cell from this
	// Config on a cron schedule, as `kuke run -d --from-config` would (#1503).
	// It is not part of the rendered cell: changing or removing it never marks
	// the Config's existing cells OutOfSync.
	Schedule *CellConfigSchedule `json:"schedule,omitempty"   yaml:"schedule,omitempty"`
	// State says where the harness of this Config's cells keeps its state
	// directory: `persistent` (the default when empty) mounts the state
	// volume the Config names, `ephemeral` mounts none, so the directory
	// lives and dies with each cell. `ephemeral` needs a connector method
	// that delivers a token: a login kept in the state volume would not
	// survive the cell. Issue #1685.
	State string `json:"state,omitempty"      yaml:"state,omitempty"`
}

// ConcurrencyPolicyForbid skips a scheduled fire while a cell an earlier fire
// of the same Config created is still running. It is the only policy
// supported, and the default.
const ConcurrencyPolicyForbid = "Forbid"

// CellConfigSchedule makes a Config recurring: on each fire kukeond creates
// and starts the cell `<config>-<unix-fire-time>`, labelled
// kukeon.io/schedule=<config> and always self-deleting. A schedule has
// one-minute precision.
type CellConfigSchedule struct {
	// Cron is a five-field cron expression (minute, hour, day of month, month,
	// day of week) or one of @hourly, @daily, @weekly, @monthly. Required.
	Cron string `json:"cron"                              yaml:"cron"`
	// Timezone is the IANA time zone the expression is read in. Default UTC.
	Timezone string `json:"timezone,omitempty"                yaml:"timezone,omitempty"`
	// ConcurrencyPolicy says what a fire does while a cell from an earlier
	// fire is still running. Only "Forbid" (skip the fire) is supported; unset
	// means Forbid.
	ConcurrencyPolicy string `json:"concurrencyPolicy,omitempty"       yaml:"concurrencyPolicy,omitempty"`
	// StartingDeadlineSeconds is how late a fire may still start. Unset, a
	// fire missed while kukeond was down is dropped; set, the latest missed
	// fire still runs if it is no older than this.
	StartingDeadlineSeconds *int64 `json:"startingDeadlineSeconds,omitempty" yaml:"startingDeadlineSeconds,omitempty"`
	// Suspend stops new fires without touching running cells. Clearing it
	// resumes from the next scheduled time, with no catch-up.
	Suspend bool `json:"suspend,omitempty"                 yaml:"suspend,omitempty"`
}

// CellConfigStatus is the daemon-reported state of a Config.
type CellConfigStatus struct {
	// Schedule is the state of the Config's spec.schedule; nil for a Config
	// kukeond has not scheduled.
	Schedule *CellConfigScheduleStatus `json:"schedule,omitempty"   yaml:"schedule,omitempty"`
	// Connectors reports, for every connector the Config requires, the
	// identity a cell created from it now would use and the level it comes
	// from, or that nothing resolves it (issue #1548). Computed on read from
	// the Config, its blueprint and the Realm, Space and Stack defaults — it
	// is never stored, so changing a default shows here at once.
	Connectors []ConnectorStatus `json:"connectors,omitempty" yaml:"connectors,omitempty"`
}

// CellConfigScheduleStatus is what kukeond's scheduler last observed and did
// for a scheduled Config.
type CellConfigScheduleStatus struct {
	// LastScheduleTime is the fire time of the last fire that created a cell.
	LastScheduleTime *time.Time `json:"lastScheduleTime,omitempty" yaml:"lastScheduleTime,omitempty"`
	// NextScheduleTime is the next fire time; unset while suspended.
	NextScheduleTime *time.Time `json:"nextScheduleTime,omitempty" yaml:"nextScheduleTime,omitempty"`
	// LastCell is the name of the cell the last fire created.
	LastCell string `json:"lastCell,omitempty"         yaml:"lastCell,omitempty"`
	// ActiveCells names the cells earlier fires created that are still
	// running (Pending, Ready, Degraded or Unknown) — the ones a Forbid
	// schedule waits for.
	ActiveCells []string `json:"activeCells,omitempty"      yaml:"activeCells,omitempty"`
	// SkippedFires counts the fires that did not run: skipped by the
	// concurrency policy, or missed and past their starting deadline.
	SkippedFires int64 `json:"skippedFires"               yaml:"skippedFires"`
	// LastError is why the last fire failed; empty once a fire succeeds.
	LastError string `json:"lastError"                  yaml:"lastError"`
}

// CellConfigModes restricts and defaults the harness mode of a Config's cells.
type CellConfigModes struct {
	// Enabled lists the modes a cell may be created in. Empty allows every
	// mode the blueprint declares.
	Enabled []string `json:"enabled,omitempty" yaml:"enabled,omitempty"`
	// Default is the mode used when a create names none. Must be enabled.
	// Unset falls back to the only enabled mode, else "interactive".
	Default string `json:"default,omitempty" yaml:"default,omitempty"`
}

// CellConfigBlueprintRef references a CellBlueprint by name and scope. Name and
// Realm are required; Space/Stack are optional and follow the blueprint
// scope-coordinate contract (a deeper coordinate requires every shallower one).
// The reference may cross scopes — a Config in one realm may instantiate a
// Blueprint owned by another (e.g. a `default`-realm Config referencing a
// `kuke-system`-scoped template), the same cross-scope freedom a secretRef has.
type CellConfigBlueprintRef struct {
	// Name is the referenced CellBlueprint's name within its scope. Required.
	Name string `json:"name"            yaml:"name"`
	// Realm is the always-required top-level scope coordinate of the blueprint.
	Realm string `json:"realm"           yaml:"realm"`
	// Space, when set, scopes the reference to a space within Realm.
	Space string `json:"space,omitempty" yaml:"space,omitempty"`
	// Stack, when set, scopes the reference to a stack within Space.
	Stack string `json:"stack,omitempty" yaml:"stack,omitempty"`
}

// CellConfigRepoFill fills a structural repo slot the referenced blueprint
// declared (a BlueprintContainer repo with no inline url). It supplies the
// clone source the blueprint deliberately left open. URL is required.
type CellConfigRepoFill struct {
	// URL is the clone URL filling the slot. Required.
	URL string `json:"url"              yaml:"url"`
	// Branch is the branch to check out. Empty clones the remote's default.
	// Mutually exclusive with Ref.
	Branch string `json:"branch,omitempty" yaml:"branch,omitempty"`
	// Ref is an immutable pin (tag or full commit SHA) — see
	// ContainerRepo.Ref. Mutually exclusive with Branch.
	Ref string `json:"ref,omitempty"    yaml:"ref,omitempty"`
	// Git is this source's own git identity (author, committer, credential,
	// signing). Unset fields fall back to the cell's default identity.
	Git *RepoGit `json:"git,omitempty"    yaml:"git,omitempty"`
}

// CellConfigSource is one entry of a CellConfig's spec.sources: a git source
// kuketty clones into every container of the cell that declares a sources
// list. It carries the fields of CellConfigRepoFill plus its name, where it is
// cloned and whether the cell needs it. Issue #1910.
type CellConfigSource struct {
	// Name identifies the source, unique within the Config. It names the
	// checkout in the container's repo status and, without Target, the
	// directory under the sources root. Required.
	Name string `json:"name"                yaml:"name"`
	// URL is the clone URL. Required.
	URL string `json:"url"                 yaml:"url"`
	// Branch is the branch to check out. Empty clones the remote's default.
	// Mutually exclusive with Ref.
	Branch string `json:"branch,omitempty"    yaml:"branch,omitempty"`
	// Ref is an immutable pin (tag or full commit SHA) — see
	// ContainerRepo.Ref. Mutually exclusive with Branch.
	Ref string `json:"ref,omitempty"       yaml:"ref,omitempty"`
	// Target is where the source is cloned: an absolute path inside the
	// sources root, or a path relative to it. Empty clones at
	// <root>/<name>. Targets are unique within the Config.
	Target string `json:"target,omitempty"    yaml:"target,omitempty"`
	// Required makes a failed clone fail the container, as
	// ContainerRepo.Required does. False logs the failure and goes on.
	Required bool `json:"required,omitempty"  yaml:"required,omitempty"`
	// Git is this source's own git identity (author, committer, credential,
	// signing). Unset fields fall back to the cell's default identity.
	Git *RepoGit `json:"git,omitempty"       yaml:"git,omitempty"`
	// Transport is the transport the source is cloned over: "https" or
	// "ssh". Unset, it follows the credential (#1998). See
	// ContainerRepo.Transport.
	Transport string `json:"transport,omitempty" yaml:"transport,omitempty"`
}

// CellConfigSecretFill fills a structural secret slot the referenced blueprint
// declared (a BlueprintSecretSlot). The blueprint owns the consumption side
// (env var or file mount); this supplies the source side — which kind: Secret
// provides the bytes. SecretRef is required.
//
// A fill may also name a slot the blueprint does not declare, when it states
// its own EnvName: the secret is then delivered as that environment variable
// to the cell's attachable container (issue #1911). A secret only one team
// needs no longer has to be a slot of a shared blueprint.
type CellConfigSecretFill struct {
	// SecretRef points at the kind: Secret that provides the slot's bytes.
	// Required.
	SecretRef *ContainerSecretRef `json:"secretRef,omitempty" yaml:"secretRef,omitempty"`
	// EnvName is the environment variable a fill for a slot the blueprint
	// does not declare is delivered as, on the attachable container. It must
	// be empty for a slot the blueprint declares: the blueprint owns that
	// slot's destination.
	EnvName string `json:"envName,omitempty"   yaml:"envName,omitempty"`
}
