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

package runner

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/eminwux/kukeon/internal/cni"
	"github.com/eminwux/kukeon/internal/ctr"
	"github.com/eminwux/kukeon/internal/kukettynotify"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/netpolicy"
	"github.com/eminwux/kukeon/internal/util/diskpressure"
	"github.com/eminwux/kukeon/internal/util/resolvconf"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// ReconcileOutcome describes the per-cell effect of a single reconcile pass.
// At most one of Updated / Deleted is true: an AutoDelete cell whose root
// task has exited skips the persisted state-update path and runs the
// kill+delete sequence instead, so callers see Deleted, not Updated.
type ReconcileOutcome struct {
	// Updated is true if the cell's status (state or container statuses)
	// was written back to disk during the pass.
	Updated bool
	// Deleted is true if the reconciler killed and removed the cell as
	// part of honoring Spec.AutoDelete. When true the input cell no
	// longer exists in metadata.
	Deleted bool
	// Vanished is true if the reconciler found the cell's metadata already
	// gone after acquiring the per-cell lock — an operator `kuke delete
	// cell` (or a stack/space teardown) completed while this tick was
	// blocked on the lock holding a pre-delete snapshot (#1251). Unlike
	// Deleted, the reconciler did not perform the removal, so it must not
	// count toward the auto-delete metric; the flag exists purely to make
	// the loop short-circuit the cell as a no-op (no status write, no
	// OutOfSync re-derivation) instead of healing it back into existence
	// from the stale snapshot.
	Vanished bool
}

// PurgeCellOutcome reports the resources that cell purge confirmed removed.
// A false field means that cleanup was not confirmed; callers must not present
// the purge as complete when any requested cleanup step failed.
type PurgeCellOutcome struct {
	ContainersDeleted bool
	CgroupDeleted     bool
	MetadataDeleted   bool
	Purged            []string
}

type Runner interface {
	BootstrapCNI(cfgDir, cacheDir, binDir string) (cni.BootstrapReport, error)
	EnsureKukeonRootCgroup() (existsPre bool, created bool, err error)

	GetRealm(realm intmodel.Realm) (intmodel.Realm, error)
	ListRealms() ([]intmodel.Realm, error)
	CreateRealm(realm intmodel.Realm) (intmodel.Realm, error)
	EnsureRealm(realm intmodel.Realm) (intmodel.Realm, error)
	UpdateRealm(realm intmodel.Realm) (intmodel.Realm, error)
	ExistsRealmContainerdNamespace(namespace string) (bool, error)
	// ListContainerdNamespaces returns every containerd namespace the
	// runner's client can see. Surfaced for the uninstall path so it can
	// enumerate kukeon namespaces by `.kukeon.io` suffix and clean up
	// user-created realms whose on-disk metadata was already wiped.
	ListContainerdNamespaces() ([]string, error)
	DeleteRealm(realm intmodel.Realm) error

	GetSpace(space intmodel.Space) (intmodel.Space, error)
	ListSpaces(realmName string) ([]intmodel.Space, error)
	CreateSpace(space intmodel.Space) (intmodel.Space, error)
	EnsureSpace(space intmodel.Space) (intmodel.Space, error)
	UpdateSpace(space intmodel.Space) (intmodel.Space, error)
	ExistsSpaceCNIConfig(space intmodel.Space) (bool, error)
	// ResolveSpaceCNIConfigPath resolves the CNI conflist path the runner
	// bakes onto every container spec it provisions in the given realm/space
	// (space spec.cniConfigPath when set, else the per-space default under the
	// run path). Exported for the OutOfSync detector so its re-materialization
	// reproduces the same runner-injected value rather than flagging it as
	// spurious drift (#1136).
	ResolveSpaceCNIConfigPath(realmName, spaceName string) (string, error)
	DeleteSpace(space intmodel.Space) error

	GetCell(cell intmodel.Cell) (intmodel.Cell, error)
	ListCells(realmName, spaceName, stackName string) ([]intmodel.Cell, error)
	ListContainers(realmName, spaceName, stackName, cellName string) ([]intmodel.ContainerSpec, error)
	CreateCell(cell intmodel.Cell) (intmodel.Cell, error)
	// CreateAndStartCell is CreateCell followed by StartCell under one hold
	// of the cell's lock. A new cell stays Pending until its start succeeds
	// or fails, so readers can tell it from a stopped one (issue #1850). An
	// error from the start wraps errdefs.ErrStartNewCell.
	CreateAndStartCell(cell intmodel.Cell) (intmodel.Cell, error)
	EnsureCell(cell intmodel.Cell) (intmodel.Cell, error)
	StartCell(cell intmodel.Cell) (intmodel.Cell, error)
	StopCell(cell intmodel.Cell) (intmodel.Cell, error)
	// StopCellNotifying is StopCell announcing notice to attached clients
	// (restart's stop shows "restarting"). Issue #1787.
	StopCellNotifying(cell intmodel.Cell, notice kukettynotify.Event) (intmodel.Cell, error)
	// NotifyCellTerminals shows a system notice to the clients attached to
	// the cell's terminals, within kukettynotify.Timeout. Issue #1787.
	NotifyCellTerminals(cell intmodel.Cell, args kukettynotify.NotifyArgs)
	StartContainer(cell intmodel.Cell, containerID string) (intmodel.Cell, error)
	StopContainer(cell intmodel.Cell, containerID string) error
	KillCell(cell intmodel.Cell) (intmodel.Cell, error)
	DeleteContainer(cell intmodel.Cell, containerID string) error
	CreateContainer(cell intmodel.Cell, container intmodel.ContainerSpec) (intmodel.Cell, error)
	EnsureContainer(cell intmodel.Cell, container intmodel.ContainerSpec) (intmodel.Cell, error)
	UpdateCell(cell intmodel.Cell) (intmodel.Cell, error)
	RecreateCell(cell intmodel.Cell) (intmodel.Cell, error)
	UpdateContainer(cell intmodel.Cell, container intmodel.ContainerSpec) (intmodel.Cell, error)
	UpdateCellMetadata(cell intmodel.Cell) error
	// PatchCellMetadata is the locked read-modify-write for a cell's
	// persisted document (issue #1569): under the per-cell lock it reads
	// the document off disk, hands it to mutate, and writes it back (must
	// exist; errdefs.ErrCellNotFound when the cell is gone) only when
	// mutate returns true. Controller code changes a cell's status or
	// annotations only through it.
	PatchCellMetadata(cell intmodel.Cell, mutate func(fresh *intmodel.Cell) bool) error
	ExistsCellRootContainer(cell intmodel.Cell) (bool, error)
	DeleteCell(cell intmodel.Cell) error

	GetStack(stack intmodel.Stack) (intmodel.Stack, error)
	ListStacks(realmName, spaceName string) ([]intmodel.Stack, error)
	CreateStack(stack intmodel.Stack) (intmodel.Stack, error)
	EnsureStack(stack intmodel.Stack) (intmodel.Stack, error)
	UpdateStack(stack intmodel.Stack) (intmodel.Stack, error)
	DeleteStack(stack intmodel.Stack) error

	ExistsCgroup(doc any) (bool, error)
	// CgroupMountpoint returns the cgroup v2 mountpoint that every
	// status.cgroupPath is relative to (issue #1410).
	CgroupMountpoint() (string, error)
	// InspectSpaceNetwork returns a space's CNI conflist presence, bridge,
	// subnet and conflist path in effect (issue #1411). Read-only.
	InspectSpaceNetwork(space intmodel.Space) (cni.SpaceNetworkInfo, error)
	// InspectCellNetwork reports whether the cell's root task is running and,
	// for a bridged cell, its cached CNI IPv4 (issue #1411). Read-only.
	InspectCellNetwork(cell intmodel.Cell, hostNetwork bool) (bool, string, error)

	PurgeRealm(realm intmodel.Realm) (namespaceRemoved bool, err error)
	PurgeSpace(space intmodel.Space) error
	PurgeStack(stack intmodel.Stack) error
	PurgeCell(cell intmodel.Cell) (PurgeCellOutcome, error)

	RefreshRealm(realm intmodel.Realm) (intmodel.Realm, bool, error)
	RefreshSpace(space intmodel.Space) (intmodel.Space, bool, error)
	RefreshStack(stack intmodel.Stack) (intmodel.Stack, bool, error)
	RefreshCell(cell intmodel.Cell) (intmodel.Cell, int, error)
	// ReconcileCell is the daemon-side counterpart to RefreshCell: it
	// re-derives the cell's status from cgroup + root-container task state
	// (so a Ready cell whose root task exits externally flips to Stopped),
	// and — when Spec.AutoDelete is set on a cell that has reached
	// Stopped/Failed — best-effort kills and deletes the cell instead of
	// persisting the new status. Subsumes the per-cell `kuke run --rm`
	// watcher: the trigger (cell stopped) is exactly what the loop already
	// computes, and a single-instance, restart-resilient ticker means a
	// cell whose Spec.AutoDelete=true survives a daemon restart without
	// needing the daemon to re-install per-cell goroutines on startup.
	ReconcileCell(cell intmodel.Cell) (intmodel.Cell, ReconcileOutcome, error)
	// ReconcileRealmHealth / ReconcileSpaceHealth / ReconcileStackHealth are
	// the parent-level daemon-tick counterparts (#1381): they re-probe only
	// the cgroupReady (and, for realms, containerdNamespaceReady)
	// observations and persist a flip in either direction, leaving every
	// other status field untouched. Return whether a status write landed.
	ReconcileRealmHealth(realm intmodel.Realm) (bool, error)
	ReconcileSpaceHealth(space intmodel.Space) (bool, error)
	ReconcileStackHealth(stack intmodel.Stack) (bool, error)

	GetContainerState(cell intmodel.Cell, containerID string) (intmodel.ContainerState, error)

	// ExecContainer starts spec as a new process in the running task of the
	// named container of cell and wires it to stdio (issue #1432). Any
	// container of the cell spec may be named, the root container included.
	// Returns errdefs.ErrContainerNotFound when the cell spec has no such
	// container. The caller owns the returned process: it must Wait, and
	// Delete it once it exited.
	ExecContainer(
		cell intmodel.Cell,
		containerName string,
		spec ctr.ExecSpec,
		stdio ctr.ExecStdio,
	) (ctr.ExecProcess, error)

	// LoadImage imports an OCI/docker image tarball into the given
	// containerd namespace and returns the names of the imported images.
	LoadImage(namespace string, reader io.Reader) ([]string, error)

	// ListImages enumerates images in the given containerd namespace.
	ListImages(namespace string) ([]ctr.ImageInfo, error)

	// GetImage returns metadata for the named image ref in the given
	// containerd namespace. Returns errdefs.ErrImageNotFound when the
	// ref is absent.
	GetImage(namespace, ref string) (ctr.ImageInfo, error)

	// ImageChainID returns the chainID the image at ref would unpack to
	// today in the given containerd namespace. bootstrapCell pairs it
	// with ContainerRootChainID to catch the case where the
	// persisted ContainerSpec.Image ref matches the desired image but
	// the underlying content has been re-pointed (issue #915 defect 2).
	ImageChainID(namespace, ref string) (string, error)

	// ContainerRootChainID returns the chainID the container's root
	// snapshot is anchored on, regardless of what the image ref by the
	// same name resolves to today (issue #915 defect 2).
	ContainerRootChainID(namespace, containerID string) (string, error)

	// DeleteImage removes the named image ref from the given containerd
	// namespace. Returns errdefs.ErrImageNotFound when the ref is absent.
	DeleteImage(namespace, ref string) error

	// PullImage ensures ref is present in the given containerd namespace,
	// pulling it anonymously when absent. kukeon.internal refs are never
	// pulled.
	PullImage(namespace, ref string) error

	// PruneImages reclaims dangling image layers and the orphaned leases
	// pinning them in the given containerd namespace, leaving tagged
	// images and snapshots backing live containers untouched.
	PruneImages(namespace string) (ctr.PruneResult, error)

	Close() error
}

// Store is the metadata-tree half of the runner: the Secret, CellBlueprint,
// Volume, Team, TeamDefaults, Source and CellConfig stores. Their methods work
// over the files under the run path, not containerd. Exec implements both
// Store and Runner; the controller holds the same *Exec through each.
type Store interface {
	// WriteSecret persists a `kind: Secret`'s bytes to the daemon-managed,
	// root-owned, 0o600 file under the scope's metadata tree (issue #619).
	// It returns whether the file was newly created (vs. overwritten). The
	// caller (ReconcileSecret) is responsible for having verified the scope
	// exists; WriteSecret only creates the secrets/ subdir and the file, not
	// the scope itself.
	WriteSecret(secret intmodel.Secret) (created bool, err error)

	// GetSecret reports the metadata-only view of a single named, scoped
	// `kind: Secret` and whether it exists on disk (issue #622). The bytes
	// are never read — a stat confirms existence. Returns
	// errdefs.ErrSecretNotFound when absent.
	GetSecret(secret intmodel.Secret) (intmodel.Secret, error)
	// ReadSecret returns a single named, scoped Secret with its material
	// (issue #1652). Only a named `kuke get secret -o yaml|json` and the
	// `kuke serve` login check call it; GetSecret and ListSecrets stay
	// material-free. Returns errdefs.ErrSecretNotFound when absent.
	ReadSecret(secret intmodel.Secret) (intmodel.Secret, error)
	// ListSecrets enumerates the metadata of every Secret bound to the
	// filter scope or any scope nested within it (issue #622). An empty
	// realmName lists across all realms; the filter is a subtree prefix.
	ListSecrets(realmName, spaceName, stackName, cellName string) ([]intmodel.Secret, error)
	// DeleteSecret removes the daemon-stored bytes file for a single named,
	// scoped Secret (issue #622). Returns errdefs.ErrSecretNotFound when
	// the file is absent.
	DeleteSecret(secret intmodel.Secret) error

	// WriteBlueprint persists a `kind: CellBlueprint`'s serialized document to
	// the daemon-managed, root-owned, world-readable file under the scope's
	// metadata tree (issue #620). Returns whether the file was newly created
	// (vs. overwritten). The caller (ReconcileBlueprint) is responsible for
	// having verified the scope exists.
	WriteBlueprint(blueprint intmodel.CellBlueprint) (created bool, err error)

	// GetBlueprint reads a single named, scoped CellBlueprint's document off
	// disk (issue #620). Unlike GetSecret the full document is returned — a
	// blueprint carries only template references, no credential bytes — so
	// `kuke run -b` can materialize it. Returns errdefs.ErrBlueprintNotFound
	// when the file is absent.
	GetBlueprint(blueprint intmodel.CellBlueprint) (intmodel.CellBlueprint, error)
	// ListBlueprints enumerates the metadata of every CellBlueprint bound to
	// the filter scope or any scope nested within it (issue #643). An empty
	// realmName lists across all realms; the filter is a subtree prefix
	// bounded at stack depth (a Blueprint is never cell-scoped). The returned
	// carriers are metadata-only — the document is not read.
	ListBlueprints(realmName, spaceName, stackName string) ([]intmodel.CellBlueprint, error)
	// DeleteBlueprint removes the daemon-stored document file for a single
	// named, scoped CellBlueprint (issue #643). Returns
	// errdefs.ErrBlueprintNotFound when the file is absent.
	DeleteBlueprint(blueprint intmodel.CellBlueprint) error

	// WriteVolume provisions a `kind: Volume`'s directory under the scope's
	// metadata tree, root-owned and container-writable (issue #1018). Unlike the
	// blueprint/secret writers — which write a single file — the resource is the
	// directory itself, so MkdirAll is idempotent: re-applying re-asserts the
	// mode/owner and reports created=false. The caller (ReconcileVolume) is
	// responsible for having verified the scope exists.
	WriteVolume(volume intmodel.Volume) (created bool, err error)
	// GetVolume reports the metadata-only view of a single named, scoped
	// `kind: Volume` and whether its directory exists on disk (issue #1018). A
	// Volume carries no body, so the scope and name come from the path. Returns
	// errdefs.ErrVolumeNotFound when the directory is absent.
	GetVolume(volume intmodel.Volume) (intmodel.Volume, error)
	// VolumeLoginStatus reports whether the login marker the carrier's spec
	// names exists in the Volume (issue #1685). It checks existence only and
	// never reads the marker. Nil when the spec names no connector or marker.
	VolumeLoginStatus(volume intmodel.Volume) *intmodel.LoginStatus
	// ListVolumes enumerates the metadata of every Volume bound to the filter
	// scope or any scope nested within it (issue #1018). An empty realmName
	// lists across all realms; the filter is a subtree prefix bounded at stack
	// depth (a Volume is never cell-scoped). The returned carriers are
	// metadata-only.
	ListVolumes(realmName, spaceName, stackName string) ([]intmodel.Volume, error)
	// DeleteVolume removes the daemon-provisioned directory for a single named,
	// scoped Volume (issue #1018). Returns errdefs.ErrVolumeNotFound when the
	// directory is absent.
	DeleteVolume(volume intmodel.Volume) error
	// VolumeMountedByLiveCell reports the scoped reference of the first running
	// cell that mounts the given Volume via a kind: volume mount, gating
	// `kuke delete volume` against a live mount (issue #1016). Returns
	// (ref, true, nil) naming the mounting cell when one is found, ("", false,
	// nil) when no running cell mounts it.
	VolumeMountedByLiveCell(volume intmodel.Volume) (cellRef string, mounted bool, err error)

	// LockTeams takes the lock a team apply or delete holds from its first
	// check to its last write (issue #1849). The caller calls release once.
	LockTeams() (release func(), err error)
	// WriteTeam persists a `kind: Team`'s validated document under its realm
	// (issue #1618) and reports whether it was newly created.
	WriteTeam(team intmodel.Team) (created bool, err error)
	// GetTeam reads one stored Team; errdefs.ErrTeamNotFound when absent.
	GetTeam(team intmodel.Team) (intmodel.Team, error)
	// ListTeams lists the stored Teams of a realm, or of every realm when
	// realmName is empty, with their documents.
	ListTeams(realmName string) ([]intmodel.Team, error)
	// DeleteTeam removes one stored Team; errdefs.ErrTeamNotFound when absent.
	DeleteTeam(team intmodel.Team) error
	// WriteTeamDefaults persists a realm's `kind: TeamDefaults` document.
	WriteTeamDefaults(defaults intmodel.TeamDefaults) (created bool, err error)
	// GetTeamDefaults reads a realm's TeamDefaults;
	// errdefs.ErrTeamDefaultsNotFound when the realm stores none.
	GetTeamDefaults(defaults intmodel.TeamDefaults) (intmodel.TeamDefaults, error)
	// WriteSource persists a `kind: Source`'s validated document under its
	// realm (issue #1643) and reports whether it was newly created.
	WriteSource(source intmodel.Source) (created bool, err error)
	// GetSource reads one stored Source; errdefs.ErrSourceNotFound when
	// absent.
	GetSource(source intmodel.Source) (intmodel.Source, error)
	// ListSources lists the stored Sources of a realm, or of every realm
	// when realmName is empty, with their documents.
	ListSources(realmName string) ([]intmodel.Source, error)
	// DeleteSource removes one stored Source; errdefs.ErrSourceNotFound when
	// absent.
	DeleteSource(source intmodel.Source) error

	// WriteConfig persists a `kind: CellConfig`'s serialized document to the
	// daemon-managed, root-owned, world-readable file under the scope's metadata
	// tree (issue #624). Returns whether the file was newly created (vs.
	// overwritten). The caller (ReconcileConfig) is responsible for having
	// verified the config's scope exists and the referenced blueprint resolves.
	WriteConfig(config intmodel.CellConfig) (created bool, err error)

	// WriteConfigIfAbsent atomically persists a CellConfig document only when
	// no file at the target path exists yet (issue #839). It is the
	// create-only sibling of WriteConfig used by the daemon's create-only
	// CreateConfig path (caller: `kuke create config`); returns
	// errdefs.ErrConfigExists when the path is already taken. The
	// implementation writes to a same-directory temp file, then uses
	// `os.Link` to atomically claim the destination — link returns EEXIST
	// when the path is taken, so two concurrent invocations never silently
	// overwrite each other.
	WriteConfigIfAbsent(config intmodel.CellConfig) error

	// GetConfig reads a single named, scoped CellConfig's document off disk
	// (issue #644). Like GetBlueprint the full document is returned — a Config
	// carries only a blueprint ref, scalar values, and slot fills, no credential
	// bytes. Returns errdefs.ErrConfigNotFound when the file is absent.
	GetConfig(config intmodel.CellConfig) (intmodel.CellConfig, error)
	// ListConfigs enumerates the metadata of every CellConfig bound to the
	// filter scope or any scope nested within it (issue #644). An empty
	// realmName lists across all realms; the filter is a subtree prefix bounded
	// at stack depth (a Config is never cell-scoped). The returned carriers are
	// metadata-only — the document is not read.
	ListConfigs(realmName, spaceName, stackName string) ([]intmodel.CellConfig, error)
	// DeleteConfig removes the daemon-stored document file for a single named,
	// scoped CellConfig (issue #644). Returns errdefs.ErrConfigNotFound when the
	// file is absent. Deleting a Config never touches the cell it materialized.
	DeleteConfig(config intmodel.CellConfig) error
	// GetConfigScheduleStatus reads the stored schedule state of a scheduled
	// CellConfig (issue #1503); found is false when none is stored. The state
	// lives beside the config document, never inside it.
	GetConfigScheduleStatus(
		config intmodel.CellConfig,
	) (status intmodel.CellConfigScheduleStatus, found bool, err error)
	// WriteConfigScheduleStatus atomically persists a CellConfig's schedule
	// state. Only the daemon's scheduler writes it.
	WriteConfigScheduleStatus(config intmodel.CellConfig, status intmodel.CellConfigScheduleStatus) error
	// DeleteConfigScheduleStatus removes a CellConfig's stored schedule state;
	// an absent one is not an error. DeleteConfig calls it for the Config it
	// removes.
	DeleteConfigScheduleStatus(config intmodel.CellConfig) error
}

var (
	_ Runner = (*Exec)(nil)
	_ Store  = (*Exec)(nil)
)

type Exec struct {
	// bridgeRunner defaults to the kernel netlink implementation; tests can inject failures.
	bridgeRunner cni.BridgeRunner
	ctx          context.Context
	logger       *slog.Logger
	opts         Options

	ctrClient ctr.Client
	// ctrClientOnce serializes the lazy construction of ctrClient so two
	// concurrent first-use goroutines (e.g. the first RPC handler and the
	// first reconcile tick) cannot each build a client and overwrite the
	// other's assignment — a data race on the pointer plus a duplicate
	// containerd connection (issue #684). Connect() itself stays outside the
	// Once so the reconnect-on-broken-connection path still runs every call.
	ctrClientOnce sync.Once

	cniConf *cni.Conf

	// subnetAllocator hands out per-space /24 chunks of 10.88.0.0/16 and
	// persists each assignment under <RunPath>/data/<realm>/<space>/_network.json.
	// Built eagerly in NewRunner (and in test fixtures) so the per-instance
	// mutex inside *cni.SubnetAllocator is the single arbiter across all
	// concurrent gRPC requests — a lazy init under no lock would let two
	// parallel CreateSpace calls each construct their own allocator and
	// regress #131's collision-on-10.88.0.1 bug.
	subnetAllocator *cni.SubnetAllocator

	// notifyTerminal calls Kukeon.Notify on a kuketty control socket (issue
	// #1787). nil uses kukettynotify.Notify; tests inject a fake.
	notifyTerminal terminalNotifier

	// netPolicy applies and removes space egress policies on the host
	// firewall. nil behaves as a NoopEnforcer so unit tests and read-only
	// clients never touch iptables.
	netPolicy netpolicy.Enforcer

	// nowFn returns the wall clock used for status timestamps (issue
	// #166). nil falls through to time.Now in nowUTC; tests that need
	// to freeze the clock override the function via the runner_test
	// hook (see metadata_test.go).
	nowFn func() time.Time

	// cellLocks serializes the containerd+CNI side-effect span of the cell
	// lifecycle ops against each other on the same cell (issue #714). Keyed
	// per realm/space/stack/cell so unrelated cells never serialize. Lazily
	// built via cellLocksOnce so *Exec values constructed directly in tests
	// (not via NewRunner) share the same lock semantics.
	cellLocks     *cellLockManager
	cellLocksOnce sync.Once

	// diskSampler samples filesystem usage for the CreateCell disk-pressure
	// guard (issue #1035). nil falls through to diskpressure.Sample; tests
	// override it to exercise the guard's block/allow branches without a real
	// full volume.
	diskSampler func(string) (diskpressure.Usage, error)

	// resolvConfReader reads the host's resolver files for the per-cell
	// /etc/resolv.conf (issue #1249). nil reads the real host files; tests
	// inject a fake.
	resolvConfReader *resolvconf.Reader

	// restartStates holds the reconciler's in-memory restart-on-exit
	// bookkeeping (#1233, phase 1 of the #1151 epic): per non-root container,
	// the attempt count and last-attempt time the restart pass uses to enforce
	// the per-container backoff floor and the on-failure retry cap. Keyed by
	// cellLockKey + container ID. Deliberately NOT the persisted user-visible
	// RestartCount / RestartTime on ContainerStatus — those are written by
	// maybeRestartExitedContainers via stampContainerRestart (#1234) and
	// preserved by populateCellContainerStatuses; this is runner-local gate state
	// only, reset whenever the container is observed running again. Guarded by
	// restartStatesMu; lazily initialized so *Exec values built directly in tests
	// participate without fixture wiring.
	restartStates   map[string]*containerRestartState
	restartStatesMu sync.Mutex

	// restartContainerFn is the relaunch action the reconciler's restart pass
	// invokes for a terminally-exited container that its RestartPolicy says
	// must restart. nil falls through to (*Exec).StartContainer (the real
	// delete-stale-task + recreate + start path, #867); tests override it with
	// a recording stub so the restart-pass gating can be exercised without
	// reconstructing the full containerd fake StartContainer needs — the same
	// injection pattern nowFn / diskSampler use.
	restartContainerFn func(cell intmodel.Cell, containerID string) (intmodel.Cell, error)
}

type Options struct {
	ContainerdSocket string
	RunPath          string
	// SecretsStagingDir is the host directory file-mounted secrets and git
	// bundles are staged in before containers bind-mount them
	// (ctr.SecretsStagingDir: beside the daemon's socket). Empty means
	// ctr.DefaultSecretsStagingDir.
	SecretsStagingDir string
	// KukeondSocket is the socket the daemon serves on. With RunPath it is
	// what a CellConfig render expands a team blueprint's host-path
	// variables to (HostPaths, issue #1710). Empty means the standard
	// /run/kukeon/kukeond.sock.
	KukeondSocket string
	CniConf       cni.Conf
	// ForceRegenerateCNI forces ensureSpaceCNIConfig to rewrite an existing conflist
	// even when one is present and its bridge name matches SafeBridgeName. Set by
	// `kuke init --force-regenerate-cni` as an operator escape hatch.
	ForceRegenerateCNI bool
	// KukeonGroupGID, when non-zero, is the numeric GID of the kukeon system
	// group. The runner uses it to chown the host-side per-container tty
	// directory created for Attachable containers, so that members of the
	// kukeon group can reach the per-container sbsh socket via the same
	// group-traversal path that `kuke init` sets up on /opt/kukeon.
	KukeonGroupGID int
	// DefaultMemoryLimitBytes, when > 0, is forwarded to ctr.BuildContainerSpec
	// / ctr.BuildRootContainerSpec via ctr.WithDefaultMemoryLimit so the
	// kernel-level memory.max is written for any admitted container whose
	// ContainerSpec does not already declare a positive
	// Resources.MemoryLimitBytes. Plumbed from controller.Options of the
	// same name. Zero preserves the prior behavior. Issue #531.
	DefaultMemoryLimitBytes int64
	// KukettyLogLevel is the daemon-wide default verbosity of the kuketty
	// wrapper's slog output, threaded down from controller.Options into the
	// renderer's resolveTtyLogLevel helper. Empty falls through to the
	// hardcoded "info" inside that helper (preserves the behavior of test
	// fixtures that build the runner directly with zero-value Options).
	// Issue #599.
	KukettyLogLevel string
	// KukettyBootScreen is the daemon-wide default of the kuketty boot
	// screen ("on" or "off"), threaded down from controller.Options into
	// resolveTtyBootScreen. Empty means "on". Issue #1786.
	KukettyBootScreen string
	// KukettyOverlays is the daemon-wide default of kuketty's system notices
	// ("on" or "off"), threaded down from controller.Options into
	// resolveTtyOverlays. Empty means "on". Issue #1787.
	KukettyOverlays string
	// DiskPressureBlockPercent, when > 0, is the data-volume usage percentage
	// at or above which CreateCell refuses to provision a new cell — failing
	// fast with errdefs.ErrDiskPressure instead of creating a snapshot that
	// pushes the volume toward 100%. A cell whose Spec.IgnoreDiskPressure is
	// set bypasses the guard. Zero (the default) disables it. Plumbed from
	// controller.Options of the same name. Issue #1035.
	DiskPressureBlockPercent int
	// DNS is the ServerConfiguration `dns` block: the nameserver and search
	// overrides and the fallback nameservers of the /etc/resolv.conf the
	// runner renders for every cell (issue #1249). Nil inherits the host's
	// resolver. Plumbed from controller.Options of the same name.
	DNS *v1beta1.ServerDNSSpec
}

func NewRunner(ctx context.Context, logger *slog.Logger, opts Options) *Exec {
	return &Exec{
		ctx:             ctx,
		logger:          logger,
		opts:            opts,
		cniConf:         &opts.CniConf,
		netPolicy:       netpolicy.NewIptablesEnforcer(logger),
		subnetAllocator: cni.NewDefaultSubnetAllocator(opts.RunPath),
	}
}

// netPolicyEnforcer returns the configured enforcer or a no-op when the
// runner was built without one (e.g., minimal test fixtures).
// HostPaths returns the daemon's run path and socket, the host paths a
// CellConfig render expands the reserved host-path variables of a blueprint
// to (cellblueprint.ExpandHostPaths, issue #1710). Inside the kukeond cell
// both are bind-mounted at their host paths, so they are host paths too.
func (r *Exec) HostPaths() (string, string) {
	return r.opts.RunPath, r.opts.KukeondSocket
}

func (r *Exec) netPolicyEnforcer() netpolicy.Enforcer {
	if r.netPolicy == nil {
		return netpolicy.NoopEnforcer{}
	}
	return r.netPolicy
}

// daemonDefaultBuildOpts returns ctr.BuildOption entries that carry daemon-
// wide knobs into ctr.BuildContainerSpec / ctr.BuildRootContainerSpec: the
// daemon-default memory cap (issue #531) and the RunPath used to resolve a
// ContainerSecret.secretRef from its scope's secrets tree (issue #623).
// Returns nil when no daemon-wide options are configured so existing call
// sites pay no cost.
func (r *Exec) daemonDefaultBuildOpts() []ctr.BuildOption {
	var opts []ctr.BuildOption
	if r.opts.DefaultMemoryLimitBytes > 0 {
		opts = append(opts, ctr.WithDefaultMemoryLimit(r.opts.DefaultMemoryLimitBytes))
	}
	if r.opts.RunPath != "" {
		opts = append(opts, ctr.WithSecretRunPath(r.opts.RunPath))
	}
	if r.opts.SecretsStagingDir != "" {
		opts = append(opts, ctr.WithSecretsStagingDir(r.opts.SecretsStagingDir))
	}
	if r.opts.KukeonGroupGID > 0 {
		//nolint:gosec // KukeonGroupGID is a real GID (uint16 territory); the
		// runtime-spec field is uint32 so the conversion is widening.
		opts = append(opts, ctr.WithKukeonGroupGID(uint32(r.opts.KukeonGroupGID)))
	}
	return opts
}

func (r *Exec) BootstrapCNI(cfgDir, cacheDir, binDir string) (cni.BootstrapReport, error) {
	// Delegate to cni package bootstrap; empty params will default.
	return cni.BootstrapCNI(cfgDir, cacheDir, binDir)
}

func (r *Exec) Close() error {
	if r.ctrClient == nil {
		return nil
	}
	return r.ctrClient.Close()
}

// ensureClientConnected ensures the containerd client is initialized and connected.
// It creates a new client if needed, and reconnects if the connection was closed.
func (r *Exec) ensureClientConnected() error {
	r.ctrClientOnce.Do(func() {
		// Guard the nil check so a test-injected fake (constructed via
		// &Exec{ctrClient: fake}) survives — only a runner that started with
		// no client builds the real one here.
		if r.ctrClient == nil {
			r.ctrClient = ctr.NewClient(r.ctx, r.logger, r.opts.ContainerdSocket)
		}
	})
	return r.ctrClient.Connect()
}
