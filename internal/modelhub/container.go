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

package modelhub

import (
	"time"

	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

type Container struct {
	Metadata ContainerMetadata
	Spec     ContainerSpec
	Status   ContainerStatus
}

type ContainerMetadata struct {
	Name   string
	Labels map[string]string
}

type ContainerSpec struct {
	ID           string
	ContainerdID string
	RealmName    string
	SpaceName    string
	StackName    string
	CellName     string
	Root         bool
	Image        string
	Command      string
	Args         []string
	WorkingDir   string
	Env          []string
	Volumes      []VolumeMount
	Privileged   bool
	HostNetwork  bool
	HostPID      bool
	HostCgroup   bool
	// NestedCgroupRuntime mirrors the parent cell's
	// CellSpec.NestedCgroupRuntime opt-in (issue #314). When true and
	// !HostCgroup, BuildContainerSpec/BuildRootContainerSpec append a
	// cgroup2 mount at /sys/fs/cgroup so an inner runtime (dockerd,
	// podman, an inner containerd) can read the controller set that
	// the controller delegated host-side via
	// EnableCellAllSubtreeControllers (#318). Propagated by the runner
	// from cell.Spec.NestedCgroupRuntime at every BuildContainerSpec
	// call site; not part of the persisted container document.
	NestedCgroupRuntime    bool
	User                   string
	ReadOnlyRootFilesystem bool
	Capabilities           *ContainerCapabilities
	SecurityOpts           []string
	// Devices mirrors the v1beta1 ContainerSpec.Devices payload — individual
	// host device nodes granted to the container (least-privilege alternative
	// to Privileged). Each entry is a host device path (short form, e.g.
	// "/dev/kvm") replicated at the same in-container path with "rwm" access.
	// BuildContainerSpec emits a Linux.Devices entry + Linux.Resources.Devices
	// allow rule per entry, stat'd from the host node at create time. Issue
	// #1252.
	Devices   []string
	Tmpfs     []ContainerTmpfsMount
	Resources *ContainerResources
	Secrets   []ContainerSecret
	// Repos mirrors the v1beta1 ContainerSpec.Repos payload — git
	// repositories kuketty clones/fetches in its pre-Serve step. See the
	// v1beta1 type for field semantics. Issue #617.
	Repos []ContainerRepo
	// Git mirrors the v1beta1 ContainerSpec.Git payload — declarative git
	// identity/signing sugar that BuildContainerSpec / BuildRootContainerSpec
	// expand into the GIT_AUTHOR_* / GIT_COMMITTER_* / GIT_CONFIG_* env block.
	// See the v1beta1 type for field semantics. Issue #618.
	Git           *ContainerGit
	CNIConfigPath string
	// RestartPolicy is the user-authored restart policy applied to the
	// container when its task exits. See the RestartPolicy* constants below
	// for the canonical values; consumed by the runner's restart-on-exit pass
	// (refresh.go:restartPolicyRequiresRestart). Empty/unset is treated as
	// RestartPolicyNever — an exited non-root container is not restarted,
	// matching the Kubernetes default restartPolicy. The policy decides only
	// whether the workload is restarted, never whether the cell is wound down
	// (#1557): once every workload is terminal and no restart is owed, the
	// reconciler stops the root whatever the policy. Interaction with
	// auto-delete: a cell that opted into `--rm` / Spec.AutoDelete is deleted
	// once it settles Exited. `--rm` does not defeat a restart-requiring policy
	// (`always`, or `on-failure` on a non-zero exit) — that relaunch fires first
	// and the cell is restarted, not deleted, for that tick (cf. `docker run --rm`).
	RestartPolicy string
	// RestartBackoffSeconds is the user-authored minimum interval (seconds)
	// between reconciler-driven restarts of this container, parameterizing the
	// runner's hardcoded restartBackoff floor (#1235, mirrors the v1beta1 field).
	// Nil falls back to that built-in default; an explicit 0 disables the floor.
	// Consumed by the runner's restart-on-exit pass (refresh.go:restartDecisionFor
	// via effectiveRestartBackoff).
	RestartBackoffSeconds *int64
	// RestartMaxRetries is the user-authored `on-failure` retry cap for this
	// container, parameterizing the runner's hardcoded onFailureMaxRestarts
	// (#1235, mirrors the v1beta1 field). Nil falls back to that built-in
	// default. Only consulted under the `on-failure` policy
	// (refresh.go:restartDecisionFor via effectiveOnFailureMaxRestarts).
	RestartMaxRetries *int64
	Attachable        bool
	Tty               *ContainerTty
	// CellCgroupPath is the absolute cgroup path of the parent cell (mirrors
	// Cell.Status.CgroupPath). When set, BuildContainerSpec emits an OCI
	// Linux.CgroupsPath rooted at <CellCgroupPath>/<containerd-id> so the
	// container task lands inside the cell's cgroup subtree instead of
	// containerd's runc-shim default placement. Populated by the runner at
	// container-create time; not part of the persisted cell document.
	CellCgroupPath string
	// EtcHostsPath is the host-side path of a kukeond-rendered /etc/hosts file
	// to bind-mount at /etc/hosts inside the container. Empty disables the
	// bind-mount, leaving the image's /etc/hosts in place. Mirrors Docker's
	// per-container hosts pattern; the source file lives under the cell's
	// metadata directory so cell teardown cleans it up. Populated by the
	// runner at container-create time; not part of the persisted document.
	EtcHostsPath string
	// EtcHostnamePath is the host-side path of a kukeond-rendered /etc/hostname
	// file (cell name) to bind-mount at /etc/hostname inside the container.
	// Empty disables the bind-mount. Same lifecycle and storage location as
	// EtcHostsPath; not part of the persisted document.
	EtcHostnamePath string
	// EtcResolvConfPath is the host-side path of a kukeon-rendered
	// /etc/resolv.conf to bind-mount at /etc/resolv.conf inside the
	// container (issue #1249). Empty disables the bind-mount, leaving the
	// image's file in place: a container that declares its own volume at
	// /etc/resolv.conf gets none. Same lifecycle and storage location as
	// EtcHostsPath; not part of the persisted document.
	EtcResolvConfPath string
}

// ContainerTty mirrors the v1beta1 ContainerTty payload. See the v1beta1
// type for field semantics.
type ContainerTty struct {
	Prompt   string
	OnInit   []TtyStage
	LogFile  string
	LogLevel string
	// BootScreen is "on", "off" or empty (inherit the daemon default).
	// Issue #1786.
	BootScreen string
	// Overlays is "on", "off" or empty (inherit the daemon default).
	// Issue #1787.
	Overlays string
}

// TtyStage mirrors the v1beta1 TtyStage payload. See the v1beta1 type for
// field semantics. RunOn is empty/"start" (forward to sbsh's Stages.OnInit) or
// "create" (kuketty pre-Serve executor). Issue #635.
type TtyStage struct {
	Script string
	RunOn  string
}

// IsEmpty reports whether the tty block carries no user-supplied config.
func (t *ContainerTty) IsEmpty() bool {
	if t == nil {
		return true
	}
	if t.Prompt != "" {
		return false
	}
	if t.LogFile != "" {
		return false
	}
	if t.LogLevel != "" {
		return false
	}
	if t.BootScreen != "" {
		return false
	}
	if t.Overlays != "" {
		return false
	}
	for _, s := range t.OnInit {
		if s.Script != "" || s.RunOn != "" {
			return false
		}
	}
	return true
}

// ContainerSecret references a credential resolved by the daemon at apply
// time. Only the reference is persisted in the hub; the resolved value lives
// only in the OCI runtime spec (for env injection) or in the staged secret
// file (for mount mode). Exactly one source must be set: FromFile, FromEnv, or
// SecretRef (a daemon-managed kind: Secret, issue #623).
type ContainerSecret struct {
	Name      string
	FromFile  string
	FromEnv   string
	SecretRef *ContainerSecretRef
	MountPath string
}

// ContainerSecretRef mirrors the v1beta1 ContainerSecretRef payload — a name +
// scope pointing at a daemon-managed kind: Secret (issue #619). See the
// v1beta1 type for the scope-coordinate contract. Issue #623.
type ContainerSecretRef struct {
	Name  string
	Realm string
	Space string
	Stack string
	Cell  string
}

// VolumeKind discriminates between the supported VolumeMount kinds. An empty
// value is treated as VolumeKindBind so existing call sites that build a
// VolumeMount without a Kind keep their bind-mount semantics.
type VolumeKind string

const (
	// VolumeKindBind is a host bind mount. Source and Target are required.
	VolumeKindBind VolumeKind = "bind"
	// VolumeKindTmpfs is an in-memory tmpfs mount. Only Target is required;
	// Source is implicit ("tmpfs"). SizeBytes and Mode tune the standard
	// tmpfs size= and mode= options when non-zero.
	VolumeKindTmpfs VolumeKind = "tmpfs"
	// VolumeKindVolume references a daemon-managed kind: Volume (issue #1018) by
	// name (Source, same-scope) or by VolumeRef (cross-scope) and bind-mounts
	// its resolved on-disk directory at Target. Resolved at container-create
	// time; the referenced Volume's directory survives container recreation and
	// the mounting cell's deletion. At create the resolved directory's owner is
	// chowned to the mounting container's process uid so a non-root workload can
	// write into it even without kukeon-group membership; only the owner is
	// reset, so cross-uid sharing of one Volume by cells running as different
	// uids relies on the kukeon group (setgid group-write), and per-cell volume
	// identity (${CELL_NAME}, step 5 #1294) is the pattern for distinct
	// owner-write. See runner.WriteVolume's "Cross-uid sharing contract" godoc.
	// Step 4 (#1016), owner chown #1291.
	VolumeKindVolume VolumeKind = "volume"
)

// VolumeMount is a mount entry attached to a container. The Kind discriminator
// selects the OCI mount type the runtime emits: bind (host path → container
// path), tmpfs (in-memory directory), or volume (a reference to a kind: Volume
// resolved to its on-disk directory and bind-mounted). Empty Kind means bind
// for back-compat with call sites that predate the discriminator.
type VolumeMount struct {
	Kind VolumeKind
	// Source is the host path for a bind mount, or — when Kind is
	// VolumeKindVolume — the name of a same-scope Volume (mutually exclusive
	// with VolumeRef). Empty for tmpfs. The volume-reference resolver rewrites
	// Source to the resolved Volume directory at container-create time so the
	// downstream bind-mount emitter needs no Volume awareness.
	Source string
	Target string
	// VolumeRef references a kind: Volume in another scope. Only honored when
	// Kind == VolumeKindVolume and mutually exclusive with a same-scope Source.
	// Step 4 (#1016).
	VolumeRef *VolumeRef
	ReadOnly  bool
	// SizeBytes is the tmpfs size= option in bytes. Only honored when
	// Kind == VolumeKindTmpfs; zero leaves the kernel default.
	SizeBytes int64
	// Mode is the tmpfs mode= option as a 4-digit octal value (e.g. 0755).
	// Only honored when Kind == VolumeKindTmpfs; zero leaves the kernel
	// default (01777).
	Mode uint32
	// Ensure auto-provisions the referenced kind: Volume at cell create/start
	// when absent (opt-in "create on first reference"). Set by materialization
	// on per-cell (${CELL_NAME}) volume claims; idempotent so an already-bound
	// cell re-binds its existing Volume. Step 5 (#1017).
	Ensure bool
}

// VolumeRef mirrors the v1beta1 VolumeRef payload — a name + scope pointing at
// a daemon-managed kind: Volume (issue #1018). Unlike ContainerSecretRef there
// is no Cell coordinate; a Volume is never cell-scoped. See the v1beta1 type
// for the scope-coordinate contract. Step 4 (#1016).
type VolumeRef struct {
	Name  string
	Realm string
	Space string
	Stack string
}

// ContainerRepo mirrors the v1beta1 ContainerRepo payload — a git repository
// the container depends on, cloned/fetched by kuketty pre-Serve. See the
// v1beta1 type for field semantics. Issue #617.
type ContainerRepo struct {
	Name     string
	Target   string
	Branch   string
	Ref      string
	URL      string
	Required bool
	// Git is this source's own identity; unset fields fall back to the
	// container's Git default. Issue #1472.
	Git *RepoGit
	// Transport is "https", "ssh" or unset (#1998).
	Transport string
}

// GitSignTarget enumerates the artefacts ContainerGit.Sign can enable signing
// for. Mirrors the v1beta1 constants.
const (
	GitSignCommits = "commits"
	GitSignTags    = "tags"
)

// ContainerGit mirrors the v1beta1 ContainerGit payload — declarative sugar
// over the GIT_AUTHOR_* / GIT_COMMITTER_* / GIT_CONFIG_* env-var protocol. See
// the v1beta1 type for field semantics. Issue #618.
type ContainerGit struct {
	Author         *GitIdentity
	Committer      *GitIdentity
	SigningKey     string
	Sign           []string
	AllowedSigners string
	Credentials    []GitCredential
	Signing        *GitSigning
	// IdentityRef names a git identity Secret (issue #1548). It is carried on
	// scope defaults and expanded at render; a cell's container never has it.
	IdentityRef *ContainerSecretRef
}

// Host-key policies; see the external v1beta1.GitHostKeyPolicy* constants.
const (
	GitHostKeyPolicyStrict    = "strict"
	GitHostKeyPolicyAcceptNew = "accept-new"
)

// GitCredential mirrors v1beta1.GitCredential.
type GitCredential struct {
	Host          string
	SecretRef     *ContainerSecretRef
	User          string
	Port          int
	HostKeyPolicy string
}

// GitSigning mirrors v1beta1.GitSigning.
type GitSigning struct {
	SecretRef         *ContainerSecretRef
	AllowedSignersRef *ContainerSecretRef
}

// RepoGit mirrors v1beta1.RepoGit.
type RepoGit struct {
	Author     *GitIdentity
	Committer  *GitIdentity
	Credential *GitCredential
	Signing    *GitSigning
	Sign       []string
	// IdentityRef mirrors ContainerGit.IdentityRef for one source.
	IdentityRef *ContainerSecretRef
}

// GitIdentity mirrors the v1beta1 GitIdentity payload.
type GitIdentity struct {
	Name  string
	Email string
}

// ContainerCapabilities groups Linux capability deltas applied relative to the
// image default set.
type ContainerCapabilities struct {
	Drop []string
	Add  []string
}

// ContainerTmpfsMount declares a tmpfs mount inside the container.
type ContainerTmpfsMount struct {
	Path      string
	SizeBytes int64
	Options   []string
}

// ContainerResources exposes the cgroup v2 knobs supported per container.
type ContainerResources struct {
	MemoryLimitBytes *int64
	CPUShares        *int64
	PidsLimit        *int64
}

type ContainerStatus struct {
	Name string // Container name/ID
	ID   string // Container ID (same as Name)
	// CreatedAt is the wall-clock time of the first time the controller
	// observed this container in cell.Spec.Containers. Stamped on the
	// first populateCellContainerStatuses pass and preserved across
	// reconciliations. Sources the AGE column on `kuke get container`.
	CreatedAt    time.Time
	State        ContainerState
	RestartCount int
	RestartTime  time.Time
	StartTime    time.Time
	FinishTime   time.Time
	ExitCode     int
	ExitSignal   string
	// Repos reports the per-repo outcome of kuketty's pre-Serve clone/fetch
	// step. Mirrors the v1beta1 ContainerStatus.Repos payload. Issue #617.
	Repos []RepoStatus
	// Stages reports the per-stage outcome of kuketty's pre-Serve execution of
	// the container's runOn: create stages. Mirrors the v1beta1
	// ContainerStatus.Stages payload; schema only this phase, populated in
	// phase B (#689). Issue #635.
	Stages []StageStatus
	// Reason and Message mirror the v1beta1 ContainerStatus fields: how the
	// container ended when it ended on its own with a non-zero exit. Issue
	// #1711.
	Reason  string
	Message string
	// Supervisor is the last status the container's terminal supervisor
	// (kuketty) reported in tty/supervisor.json. The v1beta1 type is used
	// as-is, as ConnectorStatus is in cellconfig.go: it is display data
	// copied from the document, with no internal-only fields. Issue #1711.
	Supervisor *v1beta1.SupervisorStatus
	// ImagePull is the image pull the container is waiting for, overlaid on
	// each status read from the ctr client's memory and never persisted.
	// The v1beta1 type is used as-is, as for Supervisor. Issue #1845.
	ImagePull *v1beta1.ImagePullStatus
}

// RepoStatus mirrors the v1beta1 RepoStatus payload. Issue #617.
type RepoStatus struct {
	Name   string
	Target string
	State  string
	Commit string
	Error  string
}

// StageStatus mirrors the v1beta1 StageStatus payload. Phase C1 (#690) adds
// the Hash key the controller-side merge uses to carry done records across
// stop/start. Issue #635.
type StageStatus struct {
	Index int
	State string
	Error string
	// Hash is the content hash of the stage at record time — the run-once
	// "done" key. See the v1beta1 type for the merge contract.
	Hash string
}

type ContainerState int

const (
	ContainerStatePending ContainerState = iota
	ContainerStateReady
	ContainerStateStopped
	ContainerStatePaused
	ContainerStatePausing
	ContainerStateFailed
	ContainerStateUnknown
	// ContainerStateNotCreated marks a container with no containerd record at
	// all — distinct from Stopped (a record that exists but whose task is
	// gone). Appended last to keep the ordinals in lockstep with the v1beta1
	// ContainerState enum, which scheme.go converts by direct int cast.
	ContainerStateNotCreated
	// ContainerStateExited is a containerd-stopped task that exited 0 — a
	// clean completion (#1267). Mirrors the cell-level CellStateExited split:
	// ContainerStateStopped no longer conflates a clean exit with a crash.
	// Appended last to keep the ordinals in lockstep with the v1beta1 enum.
	ContainerStateExited
	// ContainerStateError is a containerd-stopped task that exited non-zero —
	// a workload crash (#1267). Distinct from ContainerStateFailed, which
	// stays reserved for kukeon's own container bring-up failures. Appended
	// last (after ContainerStateExited) for the same ordinal-lockstep reason.
	ContainerStateError
)

// RestartPolicy values for ContainerSpec.RestartPolicy. Empty/unset is
// treated as RestartPolicyNever at the runner gate — see ContainerSpec
// for the default contract.
const (
	RestartPolicyAlways    = "always"
	RestartPolicyOnFailure = "on-failure"
	RestartPolicyNever     = "never"
)
