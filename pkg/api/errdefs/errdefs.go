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

// Package errdefs holds the error sentinels the public packages return:
// pkg/api/kukeonv1 maps every kukeond wire error back to one of them, and
// pkg/team/compose returns a few of its own. A consumer outside this module
// tests errors against them with errors.Is. internal/errdefs re-exports each
// one under the same name, so code inside the module and code outside it
// match the same error values.
package errdefs

import "errors"

var (
	// ErrAgentTemplateNotFound is returned by New agent when the agent
	// template of the harness is not stored (issue #1692).
	ErrAgentTemplateNotFound = errors.New("agent template not found")
	// ErrAttachNotSupported is returned when an attach request targets a
	// container that was not created with Attachable=true. The sbsh wrapper
	// is only injected on opt-in; non-Attachable containers have no
	// /run/kukeon/tty/terminals/main/control.sock to connect to.
	ErrAttachNotSupported = errors.New("container is not attachable; recreate with attachable=true")
	// ErrAttachPermissionDenied is returned by the post-StartCell attach
	// loop in cmd/kuke/run when dial(2) fails with EACCES against a tty
	// control socket that is *present on disk* — a permanent permission
	// condition (the socket inode carries the wrong mode, e.g. 0o640
	// without group-write for the operator), not the transient pre-fix
	// stale-socket race ErrAttachStaleSocket covers. Retrying cannot
	// resolve a wrong-mode inode, so the loop fails fast instead of
	// burning the full retry budget on a 10 s hang followed by a
	// misleading "stale socket" message. Split from ErrAttachStaleSocket
	// by stat(2) at classification time — socket absent (stat ENOENT) is
	// the transient class worth retrying; socket present + EACCES is this
	// permanent class — so callers can errors.Is the permanent failure
	// and operators get a message that names the socket mode and points
	// at the heal (`kuke restart <cell>`) rather than a stale socket
	// (#1170).
	ErrAttachPermissionDenied = errors.New(
		"attach permission denied: kuketty control socket is present but not accessible (wrong mode); " +
			"retrying cannot fix this — heal the socket with `kuke restart <cell>`",
	)
	// ErrAttachStaleSocket is returned by the post-StartCell attach loop
	// in cmd/kuke/run when dial(2) keeps failing with ENOENT (or EACCES
	// on a socket that is then gone) past the retry budget: the kuketty
	// inside the cell has not finished its os.Remove + listenUnixWithMode
	// init path and bound its tty socket yet. Promoted from raw
	// syscall.EACCES / syscall.ENOENT at the kukeon boundary so callers
	// can errors.Is the readiness-race class without sniffing for raw
	// errno values (#933).
	ErrAttachStaleSocket = errors.New("attach stale socket: kuketty has not yet unlinked the pre-fix tty socket")
	// ErrAttachTaskNotRunning is returned by the daemon's AttachContainer
	// endpoint when the target attachable container exists in the cell spec
	// and is Attachable but its containerd task is not Running. Server-side
	// complement to cmd/kuke/shared.GuardCellTaskLiveness: any consumer that
	// bypasses the CLI guard (RPC clients, scripts, future API consumers,
	// in-process callers in alternative run-path branches) still gets a
	// typed refusal instead of an unbacked socket path that would surface
	// as `connection refused` at `connect(2)` time (#852).
	ErrAttachTaskNotRunning = errors.New("container task is not running; cannot attach to a dead socket")
	ErrBlueprintNotFound    = errors.New("blueprint not found")
	ErrCellAlreadyExists    = errors.New("cell already exists")
	ErrCellNameRequired     = errors.New("cell name is required")
	ErrCellNotFound         = errors.New("cell not found")
	// ErrCellNotFromConfig is returned by DiffCellFromConfig for a cell that
	// carries no `kukeon.io/config` lineage label: there is no Config to
	// render it from, so there is nothing to compare it with. Issue #1768.
	ErrCellNotFromConfig = errors.New("cell was not created from a config")
	// ErrConfigEnv fires when a CellConfig's spec.env entry is not a
	// `KEY=VALUE` pair with a valid name, or names a key twice (issue #1911).
	ErrConfigEnv = errors.New("config env entry is invalid")
	// ErrConfigExists is the atomic-create-only sentinel for CellConfig
	// writes (issue #839). Returned by the daemon's create-only path
	// (controller.CreateConfig / runner.WriteConfigIfAbsent) when a Config
	// of the same name already lives in the target scope — the caller
	// (`kuke create config`) surfaces it as a hard collision.
	ErrConfigExists   = errors.New("config already exists")
	ErrConfigNotFound = errors.New("config not found")
	// ErrConfigScopeNotFound fires when the config's own scope (realm/space/
	// stack) does not exist on the host at apply time.
	ErrConfigScopeNotFound = errors.New("config scope does not exist")
	// ErrConfigSecretFillEnvName fires when a spec.secrets fill's envName
	// cannot be used: it is set on a slot the blueprint declares (the
	// blueprint owns that destination), it is not a valid environment variable
	// name, or two fills, or a fill and spec.env, use the same name (issue
	// #1911).
	ErrConfigSecretFillEnvName = errors.New("config secret fill envName is invalid")
	// ErrConfigTmpfs fires when a CellConfig's spec.tmpfs entry has a path
	// that is not absolute and clean, a size that is not greater than 0, a
	// path another entry also names, or a path the attachable container
	// already mounts (issue #1717).
	ErrConfigTmpfs = errors.New("config tmpfs mount is invalid")
	// ErrConnectorIdentity is returned when a Secret cannot be an identity of
	// the connector it is used for: it is tagged for another connector, its
	// type is not one the connector accepts, or its readable identity fields
	// do not fit the connector's schema.
	ErrConnectorIdentity = errors.New("secret is not an identity of the connector")
	// ErrConnectorMethod is returned when a per-cell method choice names a
	// method the connector's blueprint components do not declare, or a
	// connector whose method is not a choice (issue #1551).
	ErrConnectorMethod = errors.New("connector has no such method")
	// ErrConnectorUnknown is returned when a per-cell override names a
	// connector the CellConfig does not require.
	ErrConnectorUnknown = errors.New("config does not require the connector")
	// ErrConnectorUnresolved is returned when a cell is previewed or created
	// while a connector its CellConfig requires has no identity: no cell
	// override, Config fill or Stack/Space/Realm default supplies one.
	ErrConnectorUnresolved = errors.New("connector has no identity")
	ErrContainerExists     = errors.New("container already exists")
	// ErrContainerLogStreamInvalid marks a ReadContainerLog request naming a
	// stream other than "terminal" or "supervisor". Issue #1721.
	ErrContainerLogStreamInvalid = errors.New("unknown container log stream")
	// ErrContainerLogUnavailable marks a ReadContainerLog request whose
	// container exists but whose output stream file does not (yet): the
	// runtime shim or sbsh has not opened it (issue #1537).
	ErrContainerLogUnavailable = errors.New("container log stream unavailable")
	ErrContainerNameRequired   = errors.New("container name is required")
	ErrContainerNotFound       = errors.New("container not found")
	ErrConversionFailed        = errors.New("conversion failed")
	ErrCreateCell              = errors.New("failed to create cell")
	ErrCreateRealm             = errors.New("failed to create realm")
	ErrCreateSpace             = errors.New("failed to create space")
	ErrCreateStack             = errors.New("failed to create stack")
	// ErrCreateTeamSecret is returned when a team apply could not create one
	// of its secrets. No document of the apply was written (issue #1849).
	ErrCreateTeamSecret = errors.New("failed to create a secret of the team apply")
	// ErrDaemonLogUnavailable marks a ReadDaemonLogs request whose source —
	// the kukeond container's runtime-shim log file — does not exist or the
	// kukeond container is not provisioned (issue #1386, step 7). A kukeond
	// launched outside its kuke-system cell has no shim log to read.
	ErrDaemonLogUnavailable = errors.New("kukeond log source unavailable")
	// ErrDaemonMethodUnsupported marks an RPC the running kukeond does not
	// implement — the client is newer than the daemon and kukeond must be
	// rebuilt/redeployed (e.g. `kuke init --kukeond-image ...`).
	ErrDaemonMethodUnsupported = errors.New(
		"kukeond does not support this request; upgrade kukeond to match the client",
	)
	// ErrExecInvalidRequest is returned by ExecContainer for a request it
	// refuses before touching containerd: no command, root together with an
	// explicit user, a malformed env entry, or a terminal size without a TTY.
	ErrExecInvalidRequest = errors.New("invalid exec request")
	// ErrExecTaskNotRunning is returned by ExecContainer when the target
	// container exists in the cell spec but its containerd task is not
	// Running, so there is nothing to exec into.
	ErrExecTaskNotRunning = errors.New("container task is not running; cannot exec into it")
	// ErrGitFetchStaging wraps a failure to stage, or release, the git
	// credentials of a fetch kuke makes on the host (issue #1643, D10).
	ErrGitFetchStaging = errors.New("failed to stage git credentials for a fetch")
	// ErrHarnessBlueprint refuses a write or a delete of a harness Blueprint
	// that only kuke team init and kuke harness update may make, or that a
	// Config still uses (issue #1731).
	ErrHarnessBlueprint = errors.New("harness blueprint")
	// ErrHarnessDefinition is a role whose harness definition names another
	// repository or path than the installed harness of that name (issue
	// #1733): a role cannot change an installed harness.
	ErrHarnessDefinition = errors.New("harness definition conflict")
	// ErrHarnessNotInstalled is a team that selects a harness with no
	// installed harness Blueprint (issue #1731).
	ErrHarnessNotInstalled = errors.New("harness not installed")
	// ErrHarnessStale is a team apply that selects a harness Blueprint
	// another kuke version rendered (issue #1731).
	ErrHarnessStale = errors.New("harness blueprint is stale")
	// ErrHealthReportExists marks a HealthReport submitted or applied under a
	// name kukeond already stores. A report is immutable (issue #1619).
	ErrHealthReportExists = errors.New("health report already exists")
	// ErrHealthReportInvalid marks a SubmitHealthReport whose document fails
	// schema validation (#1509). Nothing is stored.
	ErrHealthReportInvalid = errors.New("invalid health report")
	// ErrHealthReportNotFound marks a ReadHealthReport for an id kukeond
	// does not hold, or for the newest report when none is stored (#1509).
	ErrHealthReportNotFound = errors.New("health report not found")
	// ErrHostCheckInvalid is a same-host check answer whose challenge ID is
	// malformed (issue #1877).
	ErrHostCheckInvalid = errors.New("invalid same-host challenge ID")
	// ErrHostCheckUnavailable is a same-host check kukeond cannot run: it
	// has no socket directory to write the challenge in, or too many
	// challenges are outstanding (issue #1877).
	ErrHostCheckUnavailable = errors.New("same-host check is not available")
	// ErrHostIdentityUnsupported is a host Volume selected for a cell whose
	// role does not declare spec.hostIdentity, or for a Config without a role
	// (issue #1877).
	ErrHostIdentityUnsupported = errors.New("role does not support a host login identity")
	// ErrImageNotFound is returned when a named image ref does not exist
	// in the target realm's containerd namespace. Surfaces to operators
	// from `kuke get image <ref>`.
	ErrImageNotFound    = errors.New("image not found")
	ErrInvalidCellState = errors.New("invalid cell lifecycle state")
	// ErrInvalidDisplayName wraps a display name (kukeon.io/display-name)
	// that is too long or has control characters (issue #1692).
	ErrInvalidDisplayName = errors.New("invalid display name")
	// ErrInvalidRealmNamespace is a realm create with a containerd namespace
	// containerd does not accept. Nothing is written.
	ErrInvalidRealmNamespace = errors.New("realm namespace is invalid")
	// ErrInvalidSource wraps a Source document that does not decode or
	// validate.
	ErrInvalidSource = errors.New("invalid source document")
	// ErrInvalidTeam wraps a Team or TeamDefaults document that does not
	// decode or validate.
	ErrInvalidTeam = errors.New("invalid team document")
	// ErrLockTeams wraps a failure to take the lock team writes hold. Unlike
	// the space lock, nothing is written without it (issue #1849).
	ErrLockTeams       = errors.New("failed to lock the stored teams")
	ErrNetworkNotFound = errors.New("network not found")
	// ErrNoSupervisor marks a `kuke log --supervisor` request for a container
	// that has no terminal supervisor (a non-Attachable container). Issue
	// #1721.
	ErrNoSupervisor      = errors.New("container has no terminal supervisor")
	ErrRealmNameRequired = errors.New("realm name is required")
	// ErrRealmNamespaceInUse is a realm create with another realm's containerd
	// namespace: deleting or purging either realm would remove the containers
	// and images of both. Nothing is written.
	ErrRealmNamespaceInUse = errors.New("realm namespace is used by another realm")
	ErrRealmNotFound       = errors.New("realm not found")
	// ErrRecordingSegmentGone marks a recording segment read for a sequence
	// number that is no longer retained: sbsh pruned it after it was listed
	// (issue #1783). The caller lists the recording again.
	ErrRecordingSegmentGone = errors.New("recording segment is no longer retained")
	// ErrRecordingUnavailable marks a recording request for a container that
	// has no terminal recording: a non-Attachable container (issue #1783).
	ErrRecordingUnavailable = errors.New("container has no terminal recording")
	// ErrRenderDigestMismatch is returned by CreateCellFromConfig when the
	// caller pinned the digest of an earlier PreviewCellFromConfig and the
	// daemon's fresh render differs (the Config, its Blueprint, a defaults
	// level or a realm image changed in between). Issue #1418.
	ErrRenderDigestMismatch    = errors.New("rendered cell changed since preview; preview again")
	ErrResourceHasDependencies = errors.New("resource has child resources")
	ErrSecretInUse             = errors.New("secret is referenced by a live container via secretRef")
	ErrSecretScopeNotFound     = errors.New("secret scope does not exist")
	// ErrSourceExists is returned by kuke create source when a Source of the
	// name is stored already: create creates, replacing needs --force.
	ErrSourceExists = errors.New("source already exists")
	// ErrSourceInUse is returned by a delete of a Source a default role or
	// harness, or a stored team, references.
	ErrSourceInUse = errors.New("source is in use")
	// ErrSourceNotFound is returned when no Source of the name is stored.
	ErrSourceNotFound    = errors.New("source not found")
	ErrSpaceNameRequired = errors.New("space name is required")
	ErrSpaceNotFound     = errors.New("space not found")
	ErrStackNameRequired = errors.New("stack name is required")
	ErrStackNotFound     = errors.New("stack not found")
	// ErrSupervisorLogUnreadable marks a `kuke log --supervisor` request for a
	// container whose spec.containers[].tty.logFile points outside the
	// per-container tty directory, which is the only part of the container
	// kukeond can read. Issue #1721.
	ErrSupervisorLogUnreadable = errors.New("supervisor log is outside the tty directory kukeond can read")
	// ErrTeamApplyOnly is returned when a Team document reaches kukeond
	// outside the team apply that carries the documents composed from it: a
	// stored Team is never an empty promise.
	ErrTeamApplyOnly = errors.New(
		"a Team is stored only with the Configs composed from it; apply it with kuke apply -f or kuke team apply -f",
	)
	// ErrTeamChanged is returned when a team apply's precondition fails: the
	// stored Team, or anything else the result depends on, changed since it
	// was read. Nothing was written (issue #1849).
	ErrTeamChanged = errors.New("the team changed since the preview; nothing was written")
	// ErrTeamDefaultsNotFound is returned when the realm stores no
	// TeamDefaults.
	ErrTeamDefaultsNotFound = errors.New("team defaults not found")
	// ErrTeamNameInUse is returned when a Team's name is already used by a
	// team in another realm: team names are unique per host.
	ErrTeamNameInUse = errors.New("team name is already used in another realm")
	// ErrTeamNotFound is returned when no Team of the name is stored.
	ErrTeamNotFound = errors.New("team not found")
	// ErrTeamReserved is returned by a delete of a system team (kuke, or
	// the system default team). It is wrapped as "team <name> is a %w", so
	// the error names the team.
	ErrTeamReserved = errors.New("system team; reset it with kuke team init --force")
	// ErrTeamScopeNotFound fires when a Team's or TeamDefaults' realm does
	// not exist.
	ErrTeamScopeNotFound = errors.New("team realm does not exist")
	// ErrVolumeConnectorInvalid rejects a Volume whose login-identity tag is
	// malformed: a method or login marker without a connector, or a marker
	// that is not a clean path relative to the volume (issue #1685).
	ErrVolumeConnectorInvalid = errors.New("volume connector tag is invalid")
	// ErrVolumeHostImmutable is a create or apply that would change a stored
	// Volume's spec.hostPath or spec.hostUID, or turn a host Volume into a
	// standalone one or back (issue #1877).
	ErrVolumeHostImmutable = errors.New("volume spec.hostPath and spec.hostUID cannot change")
	// ErrVolumeHostInvalid rejects a host Volume (spec.hostPath, issue #1877)
	// whose path is not absolute and clean, that lacks the owner's user ID,
	// that is not a `manual` login identity, or whose reclaim policy is not
	// Retain.
	ErrVolumeHostInvalid = errors.New("host volume is invalid")
	// ErrVolumeHostMissing is a cell that mounts a host Volume whose directory
	// does not exist on the host. kukeon never creates it (issue #1877).
	ErrVolumeHostMissing = errors.New("host volume directory does not exist")
	// ErrVolumeHostUID is a cell whose user ID cannot use a host Volume: it
	// runs as root, or as a user other than the directory's owner. kukeon has
	// no user ID mapping (issue #1877).
	ErrVolumeHostUID = errors.New("cell user ID cannot use the host volume")
	// ErrVolumeIdentity is returned when a Volume cannot be the login
	// identity a cell asks for: it does not exist or it is tagged for another
	// connector (issue #1685). One another role already uses is accepted
	// with a warning, not this error (issue #1789).
	ErrVolumeIdentity = errors.New("volume is not a login identity of the connector")
	// ErrVolumeInUse gates `kuke delete volume` against a live mount: a Volume
	// referenced by a volume-kind mount on a running cell cannot be deleted out
	// from under it. The wrapping message names the mounting cell. Step 4
	// (#1016).
	ErrVolumeInUse         = errors.New("volume is in use by a running cell")
	ErrVolumeScopeNotFound = errors.New("volume scope does not exist")
)
