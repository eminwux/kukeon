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

package errdefs

import (
	"errors"
)

var (
	ErrWriteMetadata          = errors.New("failed to write metadata file")
	ErrConfig                 = errors.New("config error")
	ErrLoggerNotFound         = errors.New("logger not found in context")
	ErrNetworkNotFound        = errors.New("network not found")
	ErrCreateNetwork          = errors.New("failed to create network")
	ErrSubnetExhausted        = errors.New("no free subnet available in parent CIDR")
	ErrInvalidSubnetCIDR      = errors.New("invalid subnet CIDR")
	ErrSubnetStateCorrupt     = errors.New("subnet allocator state is malformed")
	ErrConnectContainerd      = errors.New("failed to connect to containerd")
	ErrCheckNamespaceExists   = errors.New("failed to check if namespace exists")
	ErrNamespaceAlreadyExists = errors.New("namespace already exists")
	ErrCreateNamespace        = errors.New("failed to create namespace")
	ErrCreateRealm            = errors.New("failed to create realm")
	ErrCreateRealmCgroup      = errors.New("failed to create realm cgroup")
	ErrInitCniManager         = errors.New("failed to initiate cni manager")
	ErrRealmNotFound          = errors.New("realm not found")
	ErrGetRealm               = errors.New("failed to get realm")
	ErrUpdateRealmMetadata    = errors.New("failed to update realm metadata")
	ErrCreateRealmNamespace   = errors.New("failed to create realm namespace")
	ErrMissingMetadataFile    = errors.New("missing metadata file")
	// ErrMissingLockFile fires when a metadata file is on disk without the
	// sidecar lock file every writer creates before it. Reads refuse it
	// instead of creating the sidecar.
	ErrMissingLockFile = errors.New("metadata lock file missing")
	// ErrStaleResource fires from metadata.WriteMetadataCAS when the
	// on-disk bytes diverged between the caller's prior read and the
	// compare-and-swap write. Surfaces to a controller writer that read,
	// mutated, and tried to persist a metadata document while another
	// writer (daemon, `kuke --no-daemon`, or the reconciler) committed
	// an intervening write under the same exclusive flock. The caller
	// must re-read, re-apply the mutation, and retry — there is no
	// silent merge of disjoint edits.
	ErrStaleResource          = errors.New("metadata resource changed since prior read")
	ErrUnsupportedAPIVersion  = errors.New("unsupported apiVersion")
	ErrUnknownKind            = errors.New("unknown kind")
	ErrConversionFailed       = errors.New("conversion failed")
	ErrDefaultingFailed       = errors.New("defaulting failed")
	ErrCheckNetworkExists     = errors.New("failed to check if network exists")
	ErrBridgePluginMissing    = errors.New("bridge plugin missing from conflist")
	ErrGetSpace               = errors.New("failed to get space")
	ErrSpaceNotFound          = errors.New("space not found")
	ErrSpaceDocRequired       = errors.New("space document is required")
	ErrSpaceNameRequired      = errors.New("space name is required")
	ErrRealmNameRequired      = errors.New("realm name is required")
	ErrInvalidRealmName       = errors.New("realm name is invalid")
	ErrUpdateSpaceMetadata    = errors.New("failed to update space metadata")
	ErrCreateSpace            = errors.New("failed to create space")
	ErrCreateSpaceCgroup      = errors.New("failed to create space cgroup")
	ErrCreateStackCgroup      = errors.New("failed to create stack cgroup")
	ErrCreateCellCgroup       = errors.New("failed to create cell cgroup")
	ErrStackNotFound          = errors.New("stack not found")
	ErrGetStack               = errors.New("failed to get stack")
	ErrCreateStack            = errors.New("failed to create stack")
	ErrNetworkAlreadyExists   = errors.New("network already exists")
	ErrUpdateStackMetadata    = errors.New("failed to update stack metadata")
	ErrUpdateCellMetadata     = errors.New("failed to update cell metadata")
	ErrStackNameRequired      = errors.New("stack name is required")
	ErrCellNotFound           = errors.New("cell not found")
	ErrCellAlreadyExists      = errors.New("cell already exists")
	ErrCellIDRequired         = errors.New("cell id is required")
	ErrGetCell                = errors.New("failed to get cell")
	ErrCreateCell             = errors.New("failed to create cell")
	ErrStartNewCell           = errors.New("failed to start cell containers") // the cell was created
	ErrDiskPressure           = errors.New("data volume is under disk pressure")
	ErrCreateRootContainer    = errors.New("failed to create root container")
	ErrNetworkConfigNotLoaded = errors.New("network config not loaded")
	// ErrExplicitRootHostNetworkMismatch fires when a cell pins its root via
	// rootContainerId but the chosen root has HostNetwork=false while at
	// least one peer container has HostNetwork=true. Because peers join the
	// root's netns via JoinContainerNamespaces, a per-container-netns root
	// would silently swallow the peer's host-network intent.
	ErrExplicitRootHostNetworkMismatch = errors.New(
		"explicit rootContainerId must have hostNetwork: true when any cell container has hostNetwork: true",
	)
	// ErrMultipleRootContainers fires when more than one container in a cell
	// has root: true. Only one container can be the cell's root; any extras
	// would either silently lose their Root intent or contradict an explicit
	// rootContainerId. Surfaced by apischeme normalization so the user sees
	// a hard error at apply time instead of a silent drop downstream.
	ErrMultipleRootContainers = errors.New(
		"only one container in a cell may have root: true",
	)
	// ErrRootContainerMismatch fires when rootContainerId is set on a cell
	// but a different container in the array carries root: true. The
	// Root-flagged container would otherwise silently end up as a non-root
	// peer; a hard error forces the user to pick one canonical root.
	ErrRootContainerMismatch = errors.New(
		"rootContainerId disagrees with container marked root: true",
	)
	ErrCellNameRequired      = errors.New("cell name is required")
	ErrContainerNameRequired = errors.New("container name is required")
	// ErrSelectorWithName fires from every `kuke get <kind>` verb when the
	// caller supplies both a positional resource name and -l/--selector.
	// The two paths are mutually exclusive (a name targets exactly one
	// resource; a selector filters a list), so the verb refuses up front
	// instead of silently honouring one and dropping the other. Shared so
	// future selector-aware verbs (`kuke describe`, `kuke delete`) reuse
	// the same surface text and errors.Is identity.
	ErrSelectorWithName = errors.New("--selector cannot be combined with a resource name")
	ErrInvalidName      = errors.New("name is invalid")
	// ErrPathEscapesScope is the containment guard's refusal (issue #1719): a
	// destructive helper was handed a target that, after filepath.Clean, is not
	// strictly inside the directory it is meant to remove from.
	ErrPathEscapesScope        = errors.New("path is outside its expected parent directory")
	ErrInvalidImage            = errors.New("invalid image reference")
	ErrDeleteRealm             = errors.New("failed to delete realm")
	ErrDeleteSpace             = errors.New("failed to delete space")
	ErrDeleteStack             = errors.New("failed to delete stack")
	ErrDeleteCell              = errors.New("failed to delete cell")
	ErrDeleteContainer         = errors.New("failed to delete container")
	ErrResourceHasDependencies = errors.New("resource has child resources")

	// Cgroup-related errors.

	ErrEmptyGroupPath   = errors.New("cgroup group path is required")
	ErrInvalidPID       = errors.New("pid must be greater than zero")
	ErrInvalidLeafName  = errors.New("cgroup leaf name must be a single non-empty path segment")
	ErrInvalidCPUWeight = errors.New("cpu weight must be within [1, 10000]")
	ErrInvalidIOWeight  = errors.New("io weight must be within [1, 1000]")
	ErrInvalidThrottle  = errors.New("io throttle entries require type, major, minor and rate")
	// ErrCgroupScopeKind rejects a GetCgroupDetail scope whose kind is not
	// realm, space, stack, cell or container (issue #1410).
	ErrCgroupScopeKind = errors.New("unsupported cgroup scope kind")
	// ErrNetworkScopeKind rejects a GetNetworkDetail scope whose kind is not
	// space, cell or container (issue #1411).
	ErrNetworkScopeKind = errors.New("unsupported network scope kind")
	// ErrCellTaskStatus wraps a non-not-found containerd failure while
	// reading a cell root task's status for GetNetworkDetail (issue #1411).
	ErrCellTaskStatus = errors.New("failed to read cell root task status")
	// ErrDaemonLogUnavailable marks a ReadDaemonLogs request whose source —
	// the kukeond container's runtime-shim log file — does not exist or the
	// kukeond container is not provisioned (issue #1386, step 7). A kukeond
	// launched outside its kuke-system cell has no shim log to read.
	ErrDaemonLogUnavailable = errors.New("kukeond log source unavailable")
	// ErrContainerLogUnavailable marks a ReadContainerLog request whose
	// container exists but whose output stream file does not (yet): the
	// runtime shim or sbsh has not opened it (issue #1537).
	ErrContainerLogUnavailable = errors.New("container log stream unavailable")
	// ErrRecordingUnavailable marks a recording request for a container that
	// has no terminal recording: a non-Attachable container (issue #1783).
	ErrRecordingUnavailable = errors.New("container has no terminal recording")
	// ErrRecordingSegmentGone marks a recording segment read for a sequence
	// number that is no longer retained: sbsh pruned it after it was listed
	// (issue #1783). The caller lists the recording again.
	ErrRecordingSegmentGone = errors.New("recording segment is no longer retained")

	// ErrNoSupervisor marks a `kuke log --supervisor` request for a container
	// that has no terminal supervisor (a non-Attachable container). Issue
	// #1721.
	ErrNoSupervisor = errors.New("container has no terminal supervisor")

	// ErrSupervisorLogUnreadable marks a `kuke log --supervisor` request for a
	// container whose spec.containers[].tty.logFile points outside the
	// per-container tty directory, which is the only part of the container
	// kukeond can read. Issue #1721.
	ErrSupervisorLogUnreadable = errors.New("supervisor log is outside the tty directory kukeond can read")

	// ErrContainerLogStreamInvalid marks a ReadContainerLog request naming a
	// stream other than "terminal" or "supervisor". Issue #1721.
	ErrContainerLogStreamInvalid = errors.New("unknown container log stream")
	// ErrHealthReportNotFound marks a ReadHealthReport for an id kukeond
	// does not hold, or for the newest report when none is stored (#1509).
	ErrHealthReportNotFound = errors.New("health report not found")
	// ErrHealthReportInvalid marks a SubmitHealthReport whose document fails
	// schema validation (#1509). Nothing is stored.
	ErrHealthReportInvalid = errors.New("invalid health report")
	// ErrHealthReportExists marks a HealthReport submitted or applied under a
	// name kukeond already stores. A report is immutable (issue #1619).
	ErrHealthReportExists = errors.New("health report already exists")
	// ErrDaemonMethodUnsupported marks an RPC the running kukeond does not
	// implement — the client is newer than the daemon and kukeond must be
	// rebuilt/redeployed (e.g. `kuke init --kukeond-image ...`).
	ErrDaemonMethodUnsupported = errors.New(
		"kukeond does not support this request; upgrade kukeond to match the client",
	)
	// ErrUnauthenticated marks a `kuke serve` API request without a valid
	// session cookie or bearer token (issue #1652).
	ErrUnauthenticated = errors.New("sign in to use the kukeon web UI")
	// ErrInvalidCredentials marks a `kuke serve` login whose user or password
	// does not match the web-ui-admin secret. One message covers both so a
	// wrong user cannot be told apart from a wrong password.
	ErrInvalidCredentials = errors.New("invalid user or password")
	// ErrLoginNotInitialized marks a `kuke serve` login on a host without the
	// web-ui-admin secret: `sudo kuke init` creates it.
	ErrLoginNotInitialized = errors.New(
		"the web UI login is not set up on this host; run `sudo kuke init` once to create it",
	)
	// ErrDaemonTransport marks a request that never got a daemon answer: the
	// connection failed, closed or timed out. It carries no remote text.
	ErrDaemonTransport = errors.New("kukeond transport/connection failed")

	// Container-related errors.

	ErrEmptyContainerID  = errors.New("container id is required")
	ErrEmptyCellID       = errors.New("cell id is required")
	ErrEmptySpaceID      = errors.New("space id is required")
	ErrEmptyRealmID      = errors.New("realm id is required")
	ErrEmptyStackID      = errors.New("stack id is required")
	ErrContainerExists   = errors.New("container already exists")
	ErrContainerNotFound = errors.New("container not found")
	ErrTaskNotFound      = errors.New("task not found")
	ErrTaskNotRunning    = errors.New("task is not running")

	// ErrCellWindDownImmediate fires when StartCell / StartContainer's
	// post-start liveness check observes a just-started container task in a
	// non-Running state within the startup grace window — i.e. the task
	// failed (or exited cleanly) between containerd accepting task creation
	// and the controller stamping the cell Ready. Without this sentinel the
	// cell would briefly persist Ready, the next reconciler tick would
	// derive Stopped from the dead workload, shouldWindDownCell would fire
	// KillCell, and the operator's in-flight `kuke run --attach` would race
	// the teardown — printing `containers: started` and then dialing a
	// socket that no longer exists. Routed through markCellFailed via the
	// existing provisionStarted defer so the cell lands at Failed instead
	// of the misleading Ready→Stopped→reaped cycle. Issue #851.
	ErrCellWindDownImmediate = errors.New("cell wound down immediately after start")

	// ErrCellReconcileFailed is the apply-layer sentinel raised when a cell's
	// reconcile completed without a runner-level error yet left the cell in
	// CellStateFailed. A compatible-change apply that routes through UpdateCell
	// (or the spec-in-sync "unchanged" branch over an already-Failed cell)
	// persists the desired spec without bringing the workload up, so it would
	// otherwise return success and exit 0 while the cell stays dead. Converting
	// that end-state into this sentinel makes ApplyDocuments stamp the resource
	// `failed` and `kuke apply` exit non-zero — apply must never report
	// `updated`/`unchanged` over a Failed cell. Issue #1185.
	ErrCellReconcileFailed = errors.New("cell reconciled to Failed state")

	// ErrCellSpecHashDrift is the StartCell sentinel raised when the
	// existing containerd container record carries a `kukeon.io/spec-hash`
	// label whose value disagrees with the SHA-256 over the on-disk
	// CellSpec's "requires containerd recreate" field set (image, command,
	// args). Mismatch is only reachable via crash-mid-apply or an
	// unsupported hand-edit of `metadata.yaml` — the supported `kuke apply
	// -f` flow re-stamps the label inside the same RecreateCell /
	// UpdateCell transaction that rewrites containerd state. The sentinel
	// keeps the operator-facing error parseable while the wrapping
	// message names the diverged hash pair and points at `kuke apply -f`.
	// Issue #867.
	ErrCellSpecHashDrift = errors.New("cell spec hash diverges from containerd record")

	// ErrContainerLegacyTTYLayout is raised when kukeond would reuse an
	// Attachable container created before issue #1721 changed the
	// per-container tty file layout. Its bind mounts were fixed at create
	// time and point kuketty at the old paths, so it must be recreated.
	ErrContainerLegacyTTYLayout = errors.New("container was created with the pre-#1721 tty layout")

	// Volume-related errors.

	ErrVolumeSourceRequired    = errors.New("volume source is required")
	ErrVolumeTargetRequired    = errors.New("volume target is required")
	ErrVolumeSourceNotAbsolute = errors.New("volume source must be an absolute host path")
	ErrVolumeTargetNotAbsolute = errors.New("volume target must be an absolute container path")
	ErrVolumeSourceNotFound    = errors.New("volume source does not exist on the host")
	ErrVolumeKindUnknown       = errors.New(
		"volume kind is not recognized; expected \"\", \"bind\", \"tmpfs\", or \"volume\"",
	)
	ErrVolumeTmpfsSourceForbidden = errors.New(
		"tmpfs volume must not set a source; tmpfs is in-memory and has no host backing",
	)
	// Volume-reference (kind: volume) mount errors — step 4 (#1016).
	ErrVolumeRefSourceExclusive = errors.New(
		"volume mount must set exactly one of source (same-scope name) or volumeRef (cross-scope)",
	)
	ErrVolumeRefSourceMissing = errors.New(
		"volume mount must set either source (same-scope name) or volumeRef (cross-scope)",
	)
	ErrVolumeSourceNotName = errors.New(
		"volume mount source must be a Volume name, not an absolute path",
	)
	ErrVolumeRefNameRequired    = errors.New("volumeRef.name is required")
	ErrVolumeRefRealmRequired   = errors.New("volumeRef.realm is required")
	ErrVolumeRefScopeIncomplete = errors.New(
		"volumeRef scope is incomplete; a deeper coordinate requires every shallower one",
	)
	// ErrVolumeInUse gates `kuke delete volume` against a live mount: a Volume
	// referenced by a volume-kind mount on a running cell cannot be deleted out
	// from under it. The wrapping message names the mounting cell. Step 4
	// (#1016).
	ErrVolumeInUse = errors.New("volume is in use by a running cell")

	// CNI-related errors.

	ErrBridgeNameTooLong = errors.New("bridge name exceeds Linux IFNAMSIZ limit")
	ErrCNIPluginNotFound = errors.New("cni plugin not found")
	// ErrCNIVethExists fires when CNI ADD reports the container-side veth
	// (eth0) is already present in the target netns — the bridge plugin's
	// "container veth name … already exists" path. This is the one genuinely
	// idempotent failure: the previous ADD reached veth setup before
	// crashing, so the iface and its IPAM record are intact and a retry can
	// proceed without re-running attach. All other "already exists" /
	// "file exists" errors from the plugin chain (IP-addr conflicts, route
	// duplicates, IPAM duplicate-allocation, iptables) are real failures
	// that must surface.
	ErrCNIVethExists = errors.New("cni container veth already exists in netns")

	// Network-policy-related errors.

	ErrEgressRuleTargetRequired = errors.New("egress allow rule requires exactly one of host or cidr")
	ErrEgressRuleTargetConflict = errors.New("egress allow rule must not set both host and cidr")
	ErrEgressInvalidCIDR        = errors.New("egress allow rule cidr is not a valid CIDR")
	ErrEgressInvalidHost        = errors.New("egress allow rule host is not a valid dns name")
	ErrEgressInvalidPort        = errors.New("egress allow rule port must be within [1, 65535]")
	ErrEgressInvalidDefault     = errors.New("egress default must be 'allow' or 'deny'")
	ErrEgressHostResolution     = errors.New("failed to resolve egress allow rule host")
	ErrEgressApply              = errors.New("failed to apply egress policy")
	ErrEgressRemove             = errors.New("failed to remove egress policy")

	// Firewall (FORWARD admission) errors.

	ErrForwardAdmissionApply  = errors.New("failed to apply forward admission rules")
	ErrForwardAdmissionRemove = errors.New("failed to remove forward admission rules")

	// Image-related errors.

	// ErrLoadImage is returned when importing an OCI/docker tarball into a
	// realm's containerd namespace fails. Wrapped with the underlying
	// containerd error so callers can inspect the cause.
	ErrLoadImage = errors.New("failed to load image")

	// ErrTarballRequired is returned when `kuke image load` receives an
	// empty tarball (the file was empty, stdin was closed without bytes,
	// or `docker save` produced no output).
	ErrTarballRequired = errors.New("image tarball is required")

	// ErrImageNotFound is returned when a named image ref does not exist
	// in the target realm's containerd namespace. Surfaces to operators
	// from `kuke get image <ref>`.
	ErrImageNotFound = errors.New("image not found")

	// ErrInternalImageNotBuilt is returned when a cell references an image
	// hosted under the local-only kukeon.internal registry (a locally-built
	// image) that is absent from the target realm's
	// containerd namespace. The resolver never pulls kukeon.internal/... refs
	// — they are built locally, not published — so the fix is to build the
	// image, not to retry a doomed network pull against the non-routable host.
	ErrInternalImageNotBuilt = errors.New(
		"local-only kukeon.internal image is not present in the realm; " +
			"build it with `kuke build --realm <realm>`",
	)

	// ErrGetImage wraps the underlying containerd error when fetching
	// one image's metadata fails for reasons other than not-found.
	ErrGetImage = errors.New("failed to get image")

	// ErrListImages wraps the underlying containerd error when
	// enumerating images in a realm's namespace fails.
	ErrListImages = errors.New("failed to list images")

	// ErrDeleteImage wraps the underlying containerd error when removing
	// one image from a realm's namespace fails for reasons other than
	// not-found. Not-found is reported via ErrImageNotFound.
	ErrDeleteImage = errors.New("failed to delete image")

	// ErrPullImage wraps the underlying error when making one image ref
	// present in a realm's namespace fails (`kuke daemon recreate` pulls
	// the kukeond image before it stops the running daemon).
	ErrPullImage = errors.New("failed to pull image")

	// ErrPruneImages wraps the underlying containerd error when reclaiming
	// dangling image layers and the orphaned leases pinning them in a
	// realm's namespace fails (`kuke image prune`).
	ErrPruneImages = errors.New("failed to prune images")

	// ErrImageTagRequired is returned when `kuke build` is invoked without a
	// -t/--tag — the built image needs a name to land under in the realm's
	// containerd namespace.
	ErrImageTagRequired = errors.New("image tag is required (-t name:tag)")

	// ErrImageRequired is returned when the imperative `--image` cell source
	// (`kuke run --image` / `kuke create cell --image`, epic:first-run) is asked
	// to synthesize a cell from an empty image ref.
	ErrImageRequired = errors.New("image ref is required (--image <ref>)")

	// ErrKukebuildNotFound is returned by `kuke build` when the standalone
	// `kukebuild` binary (which embeds BuildKit, issue #522) is not on PATH.
	// `kuke build` is a thin shim that exec's kukebuild; without it the build
	// cannot proceed.
	ErrKukebuildNotFound = errors.New("kukebuild binary not found")

	// Attach-related errors.

	// ErrAttachNotSupported is returned when an attach request targets a
	// container that was not created with Attachable=true. The sbsh wrapper
	// is only injected on opt-in; non-Attachable containers have no
	// /run/kukeon/tty/terminals/main/control.sock to connect to.
	ErrAttachNotSupported = errors.New("container is not attachable; recreate with attachable=true")

	// ErrInvalidWritePayload is returned by `kuke write` when its text
	// argument holds a caret or backslash escape it cannot expand (a
	// dangling `^`, `^!`, `\n`, a short `\x`). --raw skips expansion.
	ErrInvalidWritePayload = errors.New("invalid write payload")

	// ErrInvalidScreenshotFormat is returned by `kuke screenshot` for an
	// -o value other than text, ansi or json.
	ErrInvalidScreenshotFormat = errors.New("unsupported screenshot output format; use text, ansi or json")

	// ErrAttachAmbiguous is returned by the `kuke attach` candidate picker
	// when --container is omitted and the target cell has more than one
	// non-root attachable container. The error message lists the candidates
	// so the operator can re-run with --container.
	ErrAttachAmbiguous = errors.New("multiple attachable containers in cell; specify --container")

	// ErrAttachNoCandidate is returned by the `kuke attach` candidate
	// picker when --container is omitted and the target cell has zero
	// non-root attachable containers.
	ErrAttachNoCandidate = errors.New("no attachable container in cell")

	// ErrAttachTaskNotRunning is returned by the daemon's AttachContainer
	// endpoint when the target attachable container exists in the cell spec
	// and is Attachable but its containerd task is not Running. Server-side
	// complement to cmd/kuke/shared.GuardCellTaskLiveness: any consumer that
	// bypasses the CLI guard (RPC clients, scripts, future API consumers,
	// in-process callers in alternative run-path branches) still gets a
	// typed refusal instead of an unbacked socket path that would surface
	// as `connection refused` at `connect(2)` time (#852).
	ErrAttachTaskNotRunning = errors.New("container task is not running; cannot attach to a dead socket")

	// ErrAttachPingTimeout is returned by the post-StartCell attach loop
	// in cmd/kuke/run when sbsh's 3 s control-socket ping deadline keeps
	// firing because kuketty has bound the control socket but not yet
	// entered Serve()'s Accept loop — a "socket present, accept loop not
	// yet running" race distinct from the EACCES window #918 closed.
	// Promoted from sbsh's untyped `ping failed: context deadline
	// exceeded` (clientrunner/io.go) at the kukeon boundary so callers
	// can errors.Is the timeout class without string-matching the sbsh
	// wrap (#926).
	ErrAttachPingTimeout = errors.New("attach ping timed out: kuketty control socket bound but not yet serving")

	// ErrAttachStaleSocket is returned by the post-StartCell attach loop
	// in cmd/kuke/run when dial(2) keeps failing with ENOENT (or EACCES
	// on a socket that is then gone) past the retry budget: the kuketty
	// inside the cell has not finished its os.Remove + listenUnixWithMode
	// init path and bound its tty socket yet. Promoted from raw
	// syscall.EACCES / syscall.ENOENT at the kukeon boundary so callers
	// can errors.Is the readiness-race class without sniffing for raw
	// errno values (#933).
	ErrAttachStaleSocket = errors.New("attach stale socket: kuketty has not yet unlinked the pre-fix tty socket")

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

	// Exec-related errors (issue #1432).

	// ErrExecNoCandidate is returned by the `kuke exec` container picker
	// when --container is omitted and the cell has no non-root container.
	ErrExecNoCandidate = errors.New("no container to exec into in cell; specify --container")

	// ErrExecAmbiguous is returned by the `kuke exec` container picker when
	// --container is omitted and the cell has more than one non-root
	// container. The error message lists the candidates.
	ErrExecAmbiguous = errors.New("multiple containers in cell; specify --container")

	// ErrExecTaskNotRunning is returned by ExecContainer when the target
	// container exists in the cell spec but its containerd task is not
	// Running, so there is nothing to exec into.
	ErrExecTaskNotRunning = errors.New("container task is not running; cannot exec into it")

	// ErrExecInvalidRequest is returned by ExecContainer for a request it
	// refuses before touching containerd: no command, root together with an
	// explicit user, a malformed env entry, or a terminal size without a TTY.
	ErrExecInvalidRequest = errors.New("invalid exec request")

	// ErrExecFailed marks an exec whose process could not be started or
	// waited on: the session's exit frame carried an error instead of the
	// process's own exit code.
	ErrExecFailed = errors.New("the command could not be run")

	// ErrExecSessionLost marks an exec connection that ended before the
	// daemon reported the process's exit status (kukeond stopped, or the
	// connection broke). The process is killed on the daemon side.
	ErrExecSessionLost = errors.New("exec session ended before the command reported its exit status")

	// ErrExecRootNotConfirmed is returned by the `kuke serve` exec routes
	// for a request to run as root that does not carry the explicit
	// confirmation the web UI asks the operator for.
	ErrExecRootNotConfirmed = errors.New("running as root needs an explicit confirmation")

	// ErrExecFrameTooLarge marks a frame of the exec stream protocol whose
	// payload exceeds the per-frame limit.
	ErrExecFrameTooLarge = errors.New("exec stream frame exceeds the payload limit")

	// ErrExecMalformedFrame marks a typed payload of the exec stream
	// protocol (resize, exit) that does not decode.
	ErrExecMalformedFrame = errors.New("malformed exec stream frame")

	// ErrSocketPathTooLong fires when the resolved host-side path of a
	// per-container kuketty control socket would overflow Linux's
	// sockaddr_un.sun_path buffer (consts.KukeonMaxSocketPath bytes plus
	// the terminating NUL — UNIX_PATH_MAX = 108). The daemon refuses to
	// provision the Attachable container so the failure surfaces at
	// provision time with the offending path named, instead of deferring
	// the failure to `kuke attach` where the kernel-level `connect(2)`
	// returns the cryptic `invalid argument` (issue #521).
	ErrSocketPathTooLong = errors.New("host-side kuketty socket path exceeds SUN_PATH")

	// (Profile-related sentinels — ErrProfileNotFound, ErrProfileInvalid —
	// were removed in #626 alongside the CellProfile kind. Blueprint
	// equivalents below cover the surviving paths.)

	// ErrServerConfigurationInvalid is returned when a ServerConfiguration
	// YAML fails to parse or violates the schema (wrong kind, etc.).
	ErrServerConfigurationInvalid = errors.New("server configuration is invalid")

	// ErrInstanceMismatch is returned when the configured runPath was
	// previously bootstrapped under a different containerdNamespaceSuffix
	// or cgroupRoot. Migration of an existing host between suffixes /
	// cgroup roots is out of scope; the operator must destroy the old run
	// path and re-run `kuke init` against the new config.
	ErrInstanceMismatch = errors.New("kukeon instance mismatch")

	// ErrClientConfigurationInvalid is returned when a ClientConfiguration
	// YAML fails to parse or violates the schema (wrong kind, etc.).
	ErrClientConfigurationInvalid = errors.New("client configuration is invalid")

	// ErrSettingRenamed is returned when a configuration file or the
	// environment still uses a setting's retired name. Old names are
	// rejected rather than ignored, so a stale setting can't silently fall
	// back to its default (#1760).
	ErrSettingRenamed = errors.New("setting was renamed")

	// Secret-related errors.

	ErrSecretNameRequired         = errors.New("secret name is required")
	ErrSecretSourceRequired       = errors.New("secret requires exactly one of fromFile, fromEnv, or secretRef")
	ErrSecretMultipleSources      = errors.New("secret must set exactly one of fromFile, fromEnv, or secretRef")
	ErrSecretMountPathNotAbsolute = errors.New("secret mountPath must be an absolute container path")
	ErrSecretFromFileNotFound     = errors.New("secret fromFile path does not exist on the host")
	ErrSecretFromEnvNotSet        = errors.New("secret fromEnv env var is not set on the daemon host")
	ErrSecretStagingFailed        = errors.New("failed to stage secret file for mount")

	// ErrSecretCoordUnsafe guards every secret name and scope coordinate that
	// flows into fs.SecretPath against path traversal: a "/" or "\" separator,
	// a "." or ".." element, or a NUL byte would let filepath.Join escape the
	// secrets tree (issue #673). Shared by both validateSecretRef and
	// validateSecretScope so the whole secret subsystem is covered.
	// Since issue #1719 the name check is the shared name rule
	// (naming.NamePattern); since #1739 a coordinate follows the scope rule
	// (naming.ScopeNamePattern).
	ErrSecretCoordUnsafe = errors.New(
		"secret name must be lower-case letters and digits, with '.' or '-' only between them, " +
			"and its scope coordinates with '-' only",
	)

	// ContainerSecret.secretRef source errors (issue #623).

	ErrSecretRefNameRequired    = errors.New("secret secretRef.name is required")
	ErrSecretRefRealmRequired   = errors.New("secret secretRef.realm is required")
	ErrSecretRefScopeIncomplete = errors.New(
		"secret secretRef scope is incomplete: a deeper scope coordinate requires all shallower ones",
	)
	ErrSecretRefNotFound = errors.New("referenced secret does not exist in the requested scope")
	ErrSecretInUse       = errors.New("secret is referenced by a live container via secretRef")

	// Secret kind (kind: Secret) storage-primitive errors (issue #619).

	ErrSecretRealmRequired   = errors.New("secret metadata.realm is required")
	ErrSecretScopeIncomplete = errors.New(
		"secret scope is incomplete: a deeper scope coordinate requires all shallower ones",
	)
	ErrSecretDataRequired = errors.New("secret spec.data is required and must not be empty")

	// Typed-secret errors (issue #1472, step 1).

	ErrSecretTypeUnknown = errors.New("secret spec.type must be one of opaque, basic-auth, ssh-key")
	ErrSecretTypeFields  = errors.New("secret spec does not match its type")
	// ErrSecretTypedRef is returned when a typed git credential is referenced
	// through containers[].secrets[], which would expose it as one opaque
	// value; typed secrets are consumed through git.credentials[] and
	// git.signing only.
	ErrSecretTypedRef = errors.New(
		"typed secret cannot be consumed through secrets[]; reference it from git.credentials[] or git.signing",
	)
	// ErrSecretTypeMismatch is returned when a git credential or signing
	// reference names a secret of the wrong type.
	ErrSecretTypeMismatch = errors.New("referenced secret has the wrong type for this use")
	// ErrSecretReservedName guards the sidecar directory typed secrets record
	// their type in.
	ErrSecretReservedName  = errors.New("secret name is reserved")
	ErrSecretScopeNotFound = errors.New("secret scope does not exist")
	ErrWriteSecret         = errors.New("failed to write secret bytes")

	// Secret kind read/delete-verb errors (issue #622). The bytes are never
	// surfaced by these paths — get reports metadata only, delete removes the
	// daemon-stored file.

	ErrSecretNotFound = errors.New("secret not found")
	ErrGetSecret      = errors.New("failed to get secret")
	ErrListSecrets    = errors.New("failed to list secrets")
	ErrDeleteSecret   = errors.New("failed to delete secret")

	// ErrSecretAlreadyExists is a create that would overwrite a stored
	// Secret: the web UI's New secret never replaces one (issue #1630).
	ErrSecretAlreadyExists = errors.New("secret already exists")

	// Repo-related errors (containers[].repos[], issue #617).

	ErrRepoNameRequired      = errors.New("repo name is required")
	ErrRepoTargetRequired    = errors.New("repo target is required")
	ErrRepoTargetNotAbsolute = errors.New("repo target must be an absolute container path")
	ErrRepoURLRequired       = errors.New("repo url is required")
	// ErrRepoBranchRefMutex fires when a ContainerRepo declares both
	// `branch` (moving target) and `ref` (immutable tag or commit SHA).
	// The two have different fetch-path semantics — `ref` skips the
	// fast-forward step that breaks on a detached HEAD — so the spec must
	// pick one (#1034).
	ErrRepoBranchRefMutex = errors.New("repo cannot set both branch and ref")

	// CellBlueprint kind (kind: CellBlueprint) storage-primitive errors
	// (issue #620, phase 4a-i of #423).

	ErrBlueprintNameRequired  = errors.New("blueprint metadata.name is required")
	ErrBlueprintRealmRequired = errors.New("blueprint metadata.realm is required")
	// ErrBlueprintScopeIncomplete fires when a deeper scope coordinate is set
	// without every shallower one. A Blueprint is scopable at realm/space/stack
	// only, so a set cell coordinate is itself a violation.
	ErrBlueprintScopeIncomplete = errors.New(
		"blueprint scope is incomplete: a deeper scope coordinate requires all shallower ones (and a Blueprint may not be cell-scoped)",
	)
	// ErrBlueprintCoordUnsafe rejects a blueprint name or scope coordinate that
	// fails the shared name rule (naming.NamePattern), so filepath.Join can never
	// resolve fs.BlueprintPath outside the blueprints tree (issue #1719).
	ErrBlueprintCoordUnsafe   = errors.New("blueprint name or scope coordinate is invalid")
	ErrBlueprintScopeNotFound = errors.New("blueprint scope does not exist")
	ErrBlueprintCellRequired  = errors.New("blueprint spec.cell.containers is required and cannot be empty")
	ErrWriteBlueprint         = errors.New("failed to write blueprint document")
	ErrBlueprintNotFound      = errors.New("blueprint not found")
	// ErrBlueprintAlreadyExists is a create that would overwrite a stored
	// Blueprint: the web UI's New blueprint never replaces one (issue #1855).
	ErrBlueprintAlreadyExists = errors.New("blueprint already exists")
	// ErrHarnessNotInstalled is a team that selects a harness with no
	// installed harness Blueprint (issue #1731).
	ErrHarnessNotInstalled = errors.New("harness not installed")
	// ErrHarnessBlueprint refuses a write or a delete of a harness Blueprint
	// that only kuke team init and kuke harness update may make, or that a
	// Config still uses (issue #1731).
	ErrHarnessBlueprint = errors.New("harness blueprint")
	// ErrHarnessStale is a team apply that selects a harness Blueprint
	// another kuke version rendered (issue #1731).
	ErrHarnessStale = errors.New("harness blueprint is stale")
	// ErrHarnessDefinition is a role whose harness definition names another
	// repository or path than the installed harness of that name (issue
	// #1733): a role cannot change an installed harness.
	ErrHarnessDefinition = errors.New("harness definition conflict")
	ErrGetBlueprint      = errors.New("failed to get blueprint")
	ErrListBlueprints    = errors.New("failed to list blueprints")
	ErrDeleteBlueprint   = errors.New("failed to delete blueprint document")
	// ErrBlueprintStructuralSlots fires when `kuke run -b` is asked to run a
	// blueprint that declares structural slots (secret slots, or repo slots
	// with no url) the inline scalar-param path cannot fill. Such blueprints
	// require a CellConfig and `kuke run -c` (#625).
	ErrBlueprintStructuralSlots = errors.New(
		"blueprint declares structural slots that require a CellConfig: inline `kuke run --from-blueprint` fills scalar parameters only",
	)
	// ErrBlueprintInvalid is returned when `kuke run -b` / `kuke apply -b`
	// cannot resolve a blueprint's scalar parameters (an undeclared --param
	// key, a required parameter left unset, or a malformed --param/--param-file
	// argument).
	ErrBlueprintInvalid = errors.New("blueprint is invalid")

	// Blueprint contract errors (issue #1472, steps 8–11).

	// ErrBlueprintParameterType is returned when a parameter declaration is
	// malformed (unknown type, enum without values) or a resolved value does
	// not fit the parameter's type.
	ErrBlueprintParameterType = errors.New("blueprint parameter does not match its type")
	// ErrBlueprintComponent is returned for a malformed component
	// declaration or an attempt to enable a component the blueprint does not
	// declare.
	ErrBlueprintComponent = errors.New("blueprint component is invalid")
	// ErrBlueprintComponentConflict is returned when two enabled components
	// (or a component and the cell template) set the same parameter, env key
	// or secret destination.
	ErrBlueprintComponentConflict = errors.New("blueprint components conflict")
	// ErrBlueprintMode is returned when a cell is created in a harness mode
	// the blueprint does not declare or the CellConfig does not enable.
	ErrBlueprintMode = errors.New("blueprint harness mode is not available")
	// Connector errors (issue #1548).

	// ErrConnectorInvalid is returned for a malformed connector definition.
	ErrConnectorInvalid = errors.New("connector definition is invalid")
	// ErrConnectorIdentity is returned when a Secret cannot be an identity of
	// the connector it is used for: it is tagged for another connector, its
	// type is not one the connector accepts, or its readable identity fields
	// do not fit the connector's schema.
	ErrConnectorIdentity = errors.New("secret is not an identity of the connector")
	// ErrConnectorUnresolved is returned when a cell is previewed or created
	// while a connector its CellConfig requires has no identity: no cell
	// override, Config fill or Stack/Space/Realm default supplies one.
	ErrConnectorUnresolved = errors.New("connector has no identity")
	// ErrConnectorUnknown is returned when a per-cell override names a
	// connector the CellConfig does not require.
	ErrConnectorUnknown = errors.New("config does not require the connector")
	// ErrConnectorMethod is returned when a per-cell method choice names a
	// method the connector's blueprint components do not declare, or a
	// connector whose method is not a choice (issue #1551).
	ErrConnectorMethod = errors.New("connector has no such method")
	// ErrGitImport is returned when `kuke connector import git` (or the web
	// UI's import) cannot build a git identity from the host: no usable key
	// and no author, an unreadable or passphrase-protected key, a malformed
	// option (issue #1591).
	ErrGitImport = errors.New("import git identity")
	// ErrGitHubToken is returned when a GitHub token identity — and, with git
	// on, its git identity — cannot be built from a request: no token, an
	// unsafe name, a git identity of that name that is not linked to it
	// (issue #1693).
	ErrGitHubToken = errors.New("store GitHub token")
	// ErrGitHubTokenRefused is returned when GitHub answers a token's account
	// lookup with 401: the token is wrong, expired or revoked.
	ErrGitHubTokenRefused = errors.New("GitHub refused the token")
	// ErrGitHubUnavailable is returned when a token's account lookup cannot
	// reach GitHub or gets an answer it cannot read.
	ErrGitHubUnavailable = errors.New("GitHub could not be reached")
	// ErrBlueprintComponentGroup is returned when a CellConfig enables two
	// components of one group.
	ErrBlueprintComponentGroup = errors.New("components of one group are mutually exclusive")
	// ErrImageCapabilityMissing is returned when a container image declares
	// its capabilities and lacks one the cell requires.
	ErrImageCapabilityMissing = errors.New("image is missing a required capability")

	// CellBlueprint slot-declaration shape errors (issue #620).

	ErrBlueprintSecretSlotNameRequired = errors.New("blueprint secret slot name is required")
	ErrBlueprintSecretSlotMode         = errors.New("blueprint secret slot mode must be \"env\" or \"file\"")
	ErrBlueprintSecretSlotEnvName      = errors.New("blueprint secret slot with mode \"env\" requires envName")
	ErrBlueprintSecretSlotMountPath    = errors.New(
		"blueprint secret slot with mode \"file\" requires an absolute mountPath",
	)

	// Volume kind (kind: Volume) storage-primitive errors (issue #1018, step 1
	// of the volumes epic #1015).

	ErrVolumeNameRequired  = errors.New("volume metadata.name is required")
	ErrVolumeRealmRequired = errors.New("volume metadata.realm is required")
	// ErrVolumeScopeIncomplete fires when a deeper scope coordinate is set
	// without every shallower one. A Volume is scopable at realm/space/stack
	// only, so a set cell coordinate is itself a violation.
	ErrVolumeScopeIncomplete = errors.New(
		"volume scope is incomplete: a deeper scope coordinate requires all shallower ones (and a Volume may not be cell-scoped)",
	)
	// ErrVolumeCoordUnsafe rejects a volume name or scope coordinate that would
	// escape the volumes tree once fs.VolumePath filepath.Join's it into a host
	// path — a "/" or "\" separator, a "." or ".." element, or a NUL byte
	// (mirrors the Secret-coordinate guard from #673). A Volume provisions a
	// real directory, so an unguarded name is a path-traversal risk.
	ErrVolumeCoordUnsafe   = errors.New("volume name or scope coordinate is unsafe")
	ErrVolumeScopeNotFound = errors.New("volume scope does not exist")
	// ErrVolumeConnectorInvalid rejects a Volume whose login-identity tag is
	// malformed: a method or login marker without a connector, or a marker
	// that is not a clean path relative to the volume (issue #1685).
	ErrVolumeConnectorInvalid = errors.New("volume connector tag is invalid")
	// ErrVolumeIdentity is returned when a Volume cannot be the login
	// identity a cell asks for: it does not exist or it is tagged for another
	// connector (issue #1685). One another role already uses is accepted
	// with a warning, not this error (issue #1789).
	ErrVolumeIdentity = errors.New("volume is not a login identity of the connector")
	// ErrVolumeHostInvalid rejects a host Volume (spec.hostPath, issue #1877)
	// whose path is not absolute and clean, that lacks the owner's user ID,
	// that is not a `manual` login identity, or whose reclaim policy is not
	// Retain.
	ErrVolumeHostInvalid = errors.New("host volume is invalid")
	// ErrVolumeHostImmutable is a create or apply that would change a stored
	// Volume's spec.hostPath or spec.hostUID, or turn a host Volume into a
	// standalone one or back (issue #1877).
	ErrVolumeHostImmutable = errors.New("volume spec.hostPath and spec.hostUID cannot change")
	// ErrVolumeHostMissing is a cell that mounts a host Volume whose directory
	// does not exist on the host. kukeon never creates it (issue #1877).
	ErrVolumeHostMissing = errors.New("host volume directory does not exist")
	// ErrVolumeHostUID is a cell whose user ID cannot use a host Volume: it
	// runs as root, or as a user other than the directory's owner. kukeon has
	// no user ID mapping (issue #1877).
	ErrVolumeHostUID = errors.New("cell user ID cannot use the host volume")
	// ErrHostLoginFolder is a host login folder that does not exist, is not
	// a directory or cannot be resolved (issue #1877).
	ErrHostLoginFolder = errors.New("host login folder is unusable")
	// ErrHostHomeUnclear is a `kuke connector link` that cannot tell whose
	// home to look in, typically under sudo: it asks for --path instead of
	// guessing (issue #1877).
	ErrHostHomeUnclear = errors.New("cannot tell whose home to use; pass --path")
	// ErrHostLoginNotFound is a folder that holds no login of the kind the
	// connector needs (issue #1877).
	ErrHostLoginNotFound = errors.New("no login found")
	// ErrNotSameHost is a host login identity linked from a client that does
	// not run on kukeond's host (issue #1877).
	ErrNotSameHost = errors.New("kuke does not run on kukeond's host")
	// ErrHostCheckUnavailable is a same-host check kukeond cannot run: it
	// has no socket directory to write the challenge in, or too many
	// challenges are outstanding (issue #1877).
	ErrHostCheckUnavailable = errors.New("same-host check is not available")
	// ErrHostCheckInvalid is a same-host check answer whose challenge ID is
	// malformed (issue #1877).
	ErrHostCheckInvalid = errors.New("invalid same-host challenge ID")
	// ErrHostLinkNotAllowed is a link of a harness whose connector does not
	// allow host login folders (issue #1877).
	ErrHostLinkNotAllowed = errors.New("connector does not allow a host login folder")
	// ErrHostLinkUnconfirmed is a link that was not confirmed (issue #1877).
	ErrHostLinkUnconfirmed = errors.New("host login folder access not confirmed")
	// ErrHostIdentityUnsupported is a host Volume selected for a cell whose
	// role does not declare spec.hostIdentity, or for a Config without a role
	// (issue #1877).
	ErrHostIdentityUnsupported = errors.New("role does not support a host login identity")
	// ErrHostLoginChoice is a choice of host or standalone login for the
	// default agent template and majordomo that was refused, or that did not
	// reach every team; a rerun completes it (issue #1878).
	ErrHostLoginChoice = errors.New("host login choice not applied")
	ErrWriteVolume     = errors.New("failed to write volume")
	ErrVolumeNotFound  = errors.New("volume not found")
	// ErrVolumeAlreadyExists is a create that would update a stored Volume:
	// the web UI's New volume never changes one (issue #1856).
	ErrVolumeAlreadyExists = errors.New("volume already exists")

	// ErrRealmAlreadyExists is a create from `kuke serve` of a stored realm,
	// which the daemon's own create would reconcile instead.
	ErrRealmAlreadyExists = errors.New("realm already exists")
	// ErrSpaceAlreadyExists is ErrRealmAlreadyExists for a space of a realm.
	ErrSpaceAlreadyExists = errors.New("space already exists")
	// ErrStackAlreadyExists is ErrRealmAlreadyExists for a stack of a space.
	ErrStackAlreadyExists = errors.New("stack already exists")

	// ErrInvalidRealmNamespace is a realm create with a containerd namespace
	// containerd does not accept. Nothing is written.
	ErrInvalidRealmNamespace = errors.New("realm namespace is invalid")

	// ErrRealmNamespaceInUse is a realm create with another realm's containerd
	// namespace: deleting or purging either realm would remove the containers
	// and images of both. Nothing is written.
	ErrRealmNamespaceInUse = errors.New("realm namespace is used by another realm")
	ErrGetVolume           = errors.New("failed to get volume")
	ErrListVolumes         = errors.New("failed to list volumes")
	ErrDeleteVolume        = errors.New("failed to delete volume")
	// ErrVolumeReclaimPolicyInvalid rejects a spec.reclaimPolicy that is neither
	// "Retain" nor "Delete" (an empty value is allowed and means Delete). The
	// selective cascade reclaim lands in step 3 (#1237).
	ErrVolumeReclaimPolicyInvalid = errors.New(
		`volume spec.reclaimPolicy must be "Retain" or "Delete" (or omitted)`,
	)

	// CellConfig kind (kind: CellConfig) errors (issue #624, phase 4b-i of #423).

	ErrConfigNameRequired  = errors.New("config metadata.name is required")
	ErrConfigRealmRequired = errors.New("config metadata.realm is required")
	// ErrConfigScopeIncomplete fires when a deeper scope coordinate is set
	// without every shallower one. A Config is scopable at realm/space/stack
	// only, so a set cell coordinate is itself a violation.
	ErrConfigScopeIncomplete = errors.New(
		"config scope is incomplete: a deeper scope coordinate requires all shallower ones (and a Config may not be cell-scoped)",
	)
	// ErrConfigCoordUnsafe rejects a config name or scope coordinate that fails
	// the shared name rule (naming.NamePattern), so filepath.Join can never
	// resolve fs.ConfigPath outside the configs tree (issue #1719).
	ErrConfigCoordUnsafe = errors.New("config name or scope coordinate is invalid")
	// ErrConfigBlueprintRefRequired fires when spec.blueprint omits the
	// referenced blueprint's name or realm — both are required to resolve it.
	ErrConfigBlueprintRefRequired = errors.New("config spec.blueprint requires name and realm")
	// ErrConfigBlueprintRefScopeIncomplete fires when the referenced blueprint's
	// scope coordinates are incomplete (a deeper coordinate without a shallower).
	ErrConfigBlueprintRefScopeIncomplete = errors.New(
		"config spec.blueprint scope is incomplete: a deeper coordinate requires all shallower ones",
	)
	// ErrConfigRepoFillURLRequired fires when a spec.repos fill omits its url —
	// the fill exists to supply the clone source the blueprint left open.
	ErrConfigRepoFillURLRequired = errors.New("config repo slot fill requires url")
	// ErrConfigSource fires when a spec.sources entry cannot be cloned as
	// written: no name or url, a name that is not one path segment, both
	// branch and ref, a duplicate name or target, or a target outside the
	// blueprint's sources root (issue #1910). The error names the entry.
	ErrConfigSource = errors.New("config source is invalid")
	// ErrConfigSourcesUndeclared fires when a Config lists spec.sources but
	// the blueprint it references declares no sources list, so the sources
	// would never be cloned (issue #1910). The error names the blueprint.
	ErrConfigSourcesUndeclared = errors.New("config lists spec.sources but its blueprint declares no sources list")
	// ErrConfigRoleSourceDir fires when a blueprint with a sources list
	// declares ROLE_SOURCE_DIR and the Config's value of it is not inside the
	// target of any spec.sources entry, so the role would be read from a
	// directory nothing clones (issue #1910).
	ErrConfigRoleSourceDir = errors.New("config parameter ROLE_SOURCE_DIR is not inside any source's target")
	// ErrBlueprintSourcesRoot fires when a blueprint container declares a
	// sources list without an absolute root (issue #1910).
	ErrBlueprintSourcesRoot = errors.New("blueprint sources root must be an absolute path")
	// ErrConfigSecretFillRefRequired fires when a spec.secrets fill omits its
	// secretRef (name + realm) — the fill exists to supply the secret source.
	ErrConfigSecretFillRefRequired = errors.New("config secret slot fill requires secretRef name and realm")
	// ErrConfigSchedule fires when a CellConfig's spec.schedule cannot be
	// used: an unparseable cron expression, an unknown time zone, an
	// unsupported concurrencyPolicy, a negative startingDeadlineSeconds, or a
	// schedule on a Config whose cells default to the interactive mode (issue
	// #1503).
	ErrConfigSchedule = errors.New("config schedule is invalid")
	// ErrConfigBlueprintNotFound fires at apply time when the referenced
	// blueprint cannot be read from daemon storage at its named scope.
	ErrConfigBlueprintNotFound = errors.New("config references a blueprint that does not exist")
	// ErrConfigUnknownRepoSlot fires when spec.repos names a slot the referenced
	// blueprint does not declare as a structural repo slot.
	ErrConfigUnknownRepoSlot = errors.New("config fills a repo slot the blueprint does not declare")
	// ErrConfigUnknownSecretSlot fires when spec.secrets names a slot the
	// referenced blueprint does not declare.
	ErrConfigUnknownSecretSlot = errors.New("config fills a secret slot the blueprint does not declare")
	// ErrConfigSecretFillEnvName fires when a spec.secrets fill's envName
	// cannot be used: it is set on a slot the blueprint declares (the
	// blueprint owns that destination), it is not a valid environment variable
	// name, or two fills, or a fill and spec.env, use the same name (issue
	// #1911).
	ErrConfigSecretFillEnvName = errors.New("config secret fill envName is invalid")
	// ErrConfigEnv fires when a CellConfig's spec.env entry is not a
	// `KEY=VALUE` pair with a valid name, or names a key twice (issue #1911).
	ErrConfigEnv = errors.New("config env entry is invalid")
	// ErrConfigTmpfs fires when a CellConfig's spec.tmpfs entry has a path
	// that is not absolute and clean, a size that is not greater than 0, a
	// path another entry also names, or a path the attachable container
	// already mounts (issue #1717).
	ErrConfigTmpfs = errors.New("config tmpfs mount is invalid")
	// ErrConfigRequiredSlotUnfilled fires when a required structural slot the
	// blueprint declares is not filled by the config.
	ErrConfigRequiredSlotUnfilled = errors.New("config leaves a required blueprint slot unfilled")
	// ErrConfigScopeNotFound fires when the config's own scope (realm/space/
	// stack) does not exist on the host at apply time.
	ErrConfigScopeNotFound = errors.New("config scope does not exist")
	// ErrWriteConfig wraps a failure to persist a CellConfig document.
	ErrWriteConfig = errors.New("failed to write config document")

	// CellConfig read/delete-verb errors (issue #644, phase 4b-ii of #423).
	// Get returns the full document; list returns metadata only; delete
	// removes the daemon-stored file (and emits a back-reference notice, never
	// a refusal, when a live cell still carries the kukeon.io/config label).

	ErrConfigNotFound = errors.New("config not found")
	ErrGetConfig      = errors.New("failed to get config")
	ErrListConfigs    = errors.New("failed to list configs")
	ErrDeleteConfig   = errors.New("failed to delete config document")
	// ErrConfigExists is the atomic-create-only sentinel for CellConfig
	// writes (issue #839). Returned by the daemon's create-only path
	// (controller.CreateConfig / runner.WriteConfigIfAbsent) when a Config
	// of the same name already lives in the target scope — the caller
	// (`kuke create config`) surfaces it as a hard collision.
	ErrConfigExists = errors.New("config already exists")
	// ErrConfigTeamOwned refuses editing the document of a Config that carries
	// the kukeon.io/team label: the team's next apply would replace the edit
	// (issue #1855).
	ErrConfigTeamOwned = errors.New("config is owned by a team")

	// Team / TeamDefaults kind errors (issue #1618). Both are realm-scoped
	// documents kukeond validates and stores; kuke composes them.

	// ErrTeamNotFound is returned when no Team of the name is stored.
	ErrTeamNotFound = errors.New("team not found")
	// ErrTeamDefaultsNotFound is returned when the realm stores no
	// TeamDefaults.
	ErrTeamDefaultsNotFound = errors.New("team defaults not found")
	// ErrWriteTeam wraps a failure to persist a Team or TeamDefaults document.
	ErrWriteTeam = errors.New("failed to write team document")
	// ErrGetTeam wraps a failure to read a stored Team or TeamDefaults.
	ErrGetTeam = errors.New("failed to get team")
	// ErrListTeams wraps a failure to enumerate stored Teams.
	ErrListTeams = errors.New("failed to list teams")
	// ErrDeleteTeam wraps a failure to delete a stored Team.
	ErrDeleteTeam = errors.New("failed to delete team")
	// ErrTeamApplyOnly is returned when a Team document reaches kukeond
	// outside the team apply that carries the documents composed from it: a
	// stored Team is never an empty promise.
	ErrTeamApplyOnly = errors.New(
		"a Team is stored only with the Configs composed from it; apply it with kuke apply -f or kuke team apply -f",
	)
	// ErrTeamNameInUse is returned when a Team's name is already used by a
	// team in another realm: team names are unique per host.
	ErrTeamNameInUse = errors.New("team name is already used in another realm")
	// ErrTeamExists is returned by kuke create team when a team of the name
	// is stored already: create creates, replacing needs --force.
	ErrTeamExists = errors.New("team already exists")
	// ErrTeamChanged is returned when a team apply's precondition fails: the
	// stored Team, or anything else the result depends on, changed since it
	// was read. Nothing was written (issue #1849).
	ErrTeamChanged = errors.New("the team changed since the preview; nothing was written")
	// ErrTeamUpdateSystem is returned by an update of a system team (issue
	// #1849).
	ErrTeamUpdateSystem = errors.New("system team; it moves with kuke team init --upgrade")
	// ErrCreateTeamSecret is returned when a team apply could not create one
	// of its secrets. No document of the apply was written (issue #1849).
	ErrCreateTeamSecret = errors.New("failed to create a secret of the team apply")
	// ErrLockTeams wraps a failure to take the lock team writes hold. Unlike
	// the space lock, nothing is written without it (issue #1849).
	ErrLockTeams = errors.New("failed to lock the stored teams")
	// ErrTeamReserved is returned by a delete of a system team (kuke, or
	// the system default team). It is wrapped as "team <name> is a %w", so
	// the error names the team.
	ErrTeamReserved = errors.New("system team; reset it with kuke team init --force")
	// ErrInvalidDisplayName wraps a display name (kukeon.io/display-name)
	// that is too long or has control characters (issue #1692).
	ErrInvalidDisplayName = errors.New("invalid display name")
	// ErrAgentTemplateNotFound is returned by New agent when the agent
	// template of the harness is not stored (issue #1692).
	ErrAgentTemplateNotFound = errors.New("agent template not found")
	// ErrDefaultTeamInit is returned by kuke team init when the kuke team
	// was applied and the system default team then failed (issue #1692).
	ErrDefaultTeamInit = errors.New("team kuke applied; team default failed")
	// ErrTeamInitialized is returned by kuke team init, and by the web UI's
	// Initialize, when the kuke team is already stored (issue #1694). The
	// caller's message says how to go on: --force or --reapply.
	ErrTeamInitialized = errors.New("already initialized")
	// ErrGitNotFound is returned when a team operation needs git and the
	// host running it has none on PATH (issue #1694).
	ErrGitNotFound = errors.New("git is not installed on this host")
	// ErrTeamScopeNotFound fires when a Team's or TeamDefaults' realm does
	// not exist.
	ErrTeamScopeNotFound = errors.New("team realm does not exist")
	// ErrInvalidTeam wraps a Team or TeamDefaults document that does not
	// decode or validate.
	ErrInvalidTeam = errors.New("invalid team document")
	// ErrTeamCells is returned after a team apply that stored the team but
	// could not create or start one of the cells its roles declare (issue
	// #1888). The team stays applied; the next apply creates the cells that
	// are still missing.
	ErrTeamCells = errors.New("declared cells failed")

	// Source kind errors (issue #1643). A Source is realm-scoped like a Team.

	// ErrSourceNotFound is returned when no Source of the name is stored.
	ErrSourceNotFound = errors.New("source not found")
	// ErrSourceInUse is returned by a delete of a Source a default role or
	// harness, or a stored team, references.
	ErrSourceInUse = errors.New("source is in use")
	// ErrSourceExists is returned by kuke create source when a Source of the
	// name is stored already: create creates, replacing needs --force.
	ErrSourceExists = errors.New("source already exists")
	// ErrSourceCredentialHost is returned by an edit that keeps a Source's
	// stored git credential but moves the Source to another host, which a
	// clone would then offer the credential to.
	ErrSourceCredentialHost = errors.New("source credential is for another host")
	// ErrInvalidSource wraps a Source document that does not decode or
	// validate.
	ErrInvalidSource = errors.New("invalid source document")
	// ErrWriteSource, ErrGetSource, ErrListSources and ErrDeleteSource wrap a
	// failure to persist, read, enumerate or remove a stored Source.
	ErrWriteSource  = errors.New("failed to write source document")
	ErrGetSource    = errors.New("failed to get source")
	ErrListSources  = errors.New("failed to list sources")
	ErrDeleteSource = errors.New("failed to delete source")
	// ErrGitFetchStaging wraps a failure to stage, or release, the git
	// credentials of a fetch kuke makes on the host (issue #1643, D10).
	ErrGitFetchStaging = errors.New("failed to stage git credentials for a fetch")

	// ErrRenderDigestMismatch is returned by CreateCellFromConfig when the
	// caller pinned the digest of an earlier PreviewCellFromConfig and the
	// daemon's fresh render differs (the Config, its Blueprint, a defaults
	// level or a realm image changed in between). Issue #1418.
	ErrRenderDigestMismatch = errors.New("rendered cell changed since preview; preview again")
	// ErrCellNotFromConfig is returned by DiffCellFromConfig for a cell that
	// carries no `kukeon.io/config` lineage label: there is no Config to
	// render it from, so there is nothing to compare it with. Issue #1768.
	ErrCellNotFromConfig = errors.New("cell was not created from a config")
	// ErrCreateConfig wraps a failure on the controller-level atomic
	// create-only CellConfig endpoint. Scope/blueprint/slot validation
	// failures propagate their own sentinels (ErrConfigScopeNotFound,
	// ErrConfigBlueprintNotFound, …); this sentinel wraps everything else
	// the create path can surface.
	ErrCreateConfig = errors.New("failed to create config document")

	// ErrMustRunAsRoot is returned by direct-write subcommands (kuke init,
	// kuke daemon reset, kuke image load, kuke doctor cgroups --probe)
	// when invoked with a non-zero effective UID. Wrapped errors must
	// name the subcommand and suggest `sudo`. Daemon-routed verbs
	// (kuke get, kuke create, kuke apply, kuke delete, …) do not gate on
	// this — those are the supported `kukeon`-group rootless-client path.
	ErrMustRunAsRoot = errors.New("command must run as root")

	// ErrIptablesNotFound is returned by kuke init's preflight when no
	// iptables binary is on PATH. Every space installs its own egress
	// admission chain through iptables (#1076), so init cannot finish
	// without it and must fail before writing any state.
	ErrIptablesNotFound = errors.New("iptables not found on PATH")

	// kuke daemon lifecycle errors.

	// ErrHostNotInitialized fires from every `kuke daemon` read/write verb
	// (start, stop, kill, restart, reset, logs) when the kukeond cell
	// metadata is missing — i.e. the host has not been bootstrapped yet.
	// Centralised here so the surface text and errors.Is identity are
	// shared across verbs.
	ErrHostNotInitialized = errors.New(
		"kukeon host is not initialized: kukeond cell metadata is missing; run `kuke init` first",
	)

	// ErrControllerNoChange fires when a Start/Stop/Kill/Delete controller
	// call returns success but reports the cell was already in the target
	// state. Callers wrap with `fmt.Errorf("<verb> kukeond cell: %w",
	// errdefs.ErrControllerNoChange)` so `errors.Is` works across the
	// boundary without diverging the surface text.
	ErrControllerNoChange = errors.New("controller reported no change")
)

var (
	ErrInvalidCellState        = errors.New("invalid cell lifecycle state")
	ErrCellOperationInProgress = errors.New("cell lifecycle operation already in progress")
)
