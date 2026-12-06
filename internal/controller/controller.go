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
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/eminwux/kukeon/internal/consts"
	"github.com/eminwux/kukeon/internal/controller/runner"
	"github.com/eminwux/kukeon/internal/ctr"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/diskpressure"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// diskPressureWarnInterval bounds how often the reconcile loop re-emits the
// data-volume disk-pressure WARN for a given realm. Chosen well above the
// default 30s reconcile interval so a host that sits over the high-water mark
// logs once every few minutes rather than every tick. Issue #1035.
const diskPressureWarnInterval = 5 * time.Minute

type Controller interface {
	Bootstrap() (BootstrapReport, error)
	CreateRealm(realm intmodel.Realm) (CreateRealmResult, error)
	CreateSpace(space intmodel.Space) (CreateSpaceResult, error)
	CreateStack(stack intmodel.Stack) (CreateStackResult, error)
	CreateCell(cell intmodel.Cell) (CreateCellResult, error)
	CreateSecret(secret intmodel.Secret) (CreateSecretResult, error)
	DeleteRealm(realm intmodel.Realm, force, cascade bool) (DeleteRealmResult, error)
	DeleteSpace(space intmodel.Space, force, cascade bool) (DeleteSpaceResult, error)
	DeleteStack(stack intmodel.Stack, force, cascade bool) (DeleteStackResult, error)
	DeleteCell(cell intmodel.Cell) (DeleteCellResult, error)
	GetRealm(realm intmodel.Realm) (GetRealmResult, error)
	ListRealms() ([]intmodel.Realm, error)
	GetSpace(space intmodel.Space) (GetSpaceResult, error)
	ListSpaces(realmName string) ([]intmodel.Space, error)
	GetStack(stack intmodel.Stack) (GetStackResult, error)
	ListStacks(realmName, spaceName string) ([]intmodel.Stack, error)
	GetCell(cell intmodel.Cell) (GetCellResult, error)
	ListCells(realmName, spaceName, stackName string) ([]intmodel.Cell, error)
	GetContainer(container intmodel.Container) (GetContainerResult, error)
	ListContainers(realmName, spaceName, stackName, cellName string) ([]intmodel.ContainerSpec, error)
	StartCell(cell intmodel.Cell) (StartCellResult, error)
	StopCell(cell intmodel.Cell) (StopCellResult, error)
	KillCell(cell intmodel.Cell) (KillCellResult, error)
	PurgeRealm(realm intmodel.Realm, force, cascade bool) (PurgeRealmResult, error)
	PurgeSpace(space intmodel.Space, force, cascade bool) (PurgeSpaceResult, error)
	PurgeStack(stack intmodel.Stack, force, cascade bool) (PurgeStackResult, error)
	PurgeCell(cell intmodel.Cell, force, cascade bool) (PurgeCellResult, error)
	RefreshAll() (RefreshResult, error)
	ReconcileCells() (ReconcileResult, error)
	Uninstall(opts UninstallOptions) (UninstallReport, error)
	Close() error
}

type Exec struct {
	ctx    context.Context
	logger *slog.Logger
	opts   Options
	runner runner.Runner
	// store is the metadata-tree half of the runner: the Secret,
	// CellBlueprint, Volume, Team, Source and CellConfig stores. In
	// production it is the same *runner.Exec as runner.
	store runner.Store
	// diskWarner rate-limits the per-realm data-volume disk-pressure WARN the
	// reconcile loop emits so a short reconcile interval does not log every
	// tick while a volume stays over the high-water mark. Issue #1035.
	diskWarner *diskpressure.Warner
	// diskSampler samples filesystem usage for the reconcile-loop WARN. nil
	// falls through to diskpressure.Sample; tests override it to exercise the
	// warn/threshold/rate-limit branches without a real full volume. Issue
	// #1035.
	diskSampler func(string) (diskpressure.Usage, error)
	// schedules is the in-memory half of the CellConfig scheduler's state
	// (schedule.go, issue #1503).
	schedules scheduleState
}

type Options struct {
	RunPath          string
	ContainerdSocket string
	// KukeondImage is the container image for the kukeond system cell. If empty,
	// bootstrap will skip provisioning the system cell (but still provision the
	// system realm/space/stack).
	KukeondImage string
	// KukeondSocket is the unix socket path kukeond serves on. Used by bootstrap
	// to build the bind-mount for the system cell.
	KukeondSocket string
	// GitFetchDir overrides where the git credentials of a host fetch are
	// staged (issue #1643); empty is the gitfetch directory beside
	// KukeondSocket. Tests set it.
	GitFetchDir string
	// BuildCacheBaseDir overrides the directory under which `kukebuild` keeps
	// its per-namespace BuildKit state, which PruneImages drops alongside the
	// leases it releases (issue #1705). Empty falls back to
	// consts.KukebuildBaseDir. Tests set it.
	BuildCacheBaseDir string
	// KukeondSocketGID, when non-zero, is passed to the kukeond cell as
	// --socket-gid <gid> so the daemon can chown its listener socket on every
	// restart. Set by `kuke init` to the kukeon group's numeric GID.
	KukeondSocketGID int
	// KukeondConfiguration, when set, is passed to the kukeond cell as
	// --configuration <path> and bind-mounted into the cell so the daemon
	// re-reads the same ServerConfiguration on every restart.
	KukeondConfiguration string
	// ForceRegenerateCNI forces bootstrap to rewrite space conflists even when
	// they already exist with the expected bridge name. Surfaces via
	// `kuke init --force-regenerate-cni`.
	ForceRegenerateCNI bool
	// DefaultMemoryLimitBytes, when > 0, is the daemon-wide fallback memory
	// limit (in bytes) applied to every admitted container whose
	// ContainerSpec.Resources.MemoryLimitBytes is unset or zero. Surfaces via
	// `kukeond serve --default-memory-limit-bytes`, KUKEOND_DEFAULT_MEMORY_LIMIT_BYTES,
	// or ServerConfiguration.Spec.DefaultMemoryLimitBytes. Closes the host-
	// wedge gap on no-swap + no-userspace-OOM hosts (issue #531). Zero (the
	// default) preserves the prior behavior — no fallback, the kernel sees
	// memory.max=max for any spec that did not declare a limit.
	DefaultMemoryLimitBytes int64
	// KukettyLogLevel is the daemon-wide default verbosity of the kuketty
	// wrapper's slog output, applied when a cell omits per-container
	// ContainerTty.LogLevel. Surfaces via `kukeond serve --kuketty-log-level`,
	// KUKEOND_KUKETTY_LOG_LEVEL, or ServerConfiguration.Spec.KukettyLogLevel.
	// Empty falls through to the hardcoded "info" default inside the renderer.
	// Issue #599.
	KukettyLogLevel string
	// KukettyBootScreen is the daemon-wide default of whether kuketty serves
	// its boot animation during an Attachable container's setup ("on" or
	// "off"), applied when a container omits ContainerTty.BootScreen.
	// Surfaces via `kukeond serve --kuketty-boot-screen`,
	// KUKEOND_KUKETTY_BOOT_SCREEN, or
	// ServerConfiguration.Spec.KukettyBootScreen. Empty means "on".
	// Issue #1786.
	KukettyBootScreen string
	// KukettyOverlays is the daemon-wide default of whether kuketty shows
	// system notices to the clients attached to an Attachable container
	// ("on" or "off"), applied when a container omits ContainerTty.Overlays.
	// Surfaces via `kukeond serve --kuketty-overlays`,
	// KUKEOND_KUKETTY_OVERLAYS, or ServerConfiguration.Spec.KukettyOverlays.
	// Empty means "on". Issue #1787.
	KukettyOverlays string
	// DiskPressureWarnPercent, when > 0, is the data-volume usage percentage
	// above which the reconcile loop emits a rate-limited WARN naming the realm
	// and current usage (no deletion). Surfaces via
	// `kukeond serve --disk-pressure-warn-percent` / KUKEOND_DISK_PRESSURE_WARN_PCT.
	// Zero disables the warning. Issue #1035.
	DiskPressureWarnPercent int
	// DiskPressureBlockPercent, when > 0, is the data-volume usage percentage
	// at or above which CreateCell refuses to provision a new cell. Surfaces
	// via `kukeond serve --disk-pressure-block-percent` /
	// KUKEOND_DISK_PRESSURE_BLOCK_PCT. Zero disables the guard. Issue #1035.
	DiskPressureBlockPercent int
	// DNS is the ServerConfiguration `dns` block (issue #1249): nameserver
	// and search overrides and the fallback nameservers of the
	// /etc/resolv.conf rendered for kukeond and every cell. Nil inherits the
	// host's resolver. Set by `kukeond serve` and by the CLI paths that
	// create kukeond's container (`kuke init`, `kuke daemon
	// start|restart|recreate`), each from the loaded ServerConfiguration.
	DNS *v1beta1.ServerDNSSpec
}

func NewControllerExec(ctx context.Context, logger *slog.Logger, opts Options) *Exec {
	r := runner.NewRunner(ctx, logger, runner.Options{
		ContainerdSocket:         opts.ContainerdSocket,
		RunPath:                  opts.RunPath,
		SecretsStagingDir:        ctr.SecretsStagingDir(opts.KukeondSocket),
		KukeondSocket:            opts.KukeondSocket,
		ForceRegenerateCNI:       opts.ForceRegenerateCNI,
		KukeonGroupGID:           opts.KukeondSocketGID,
		DefaultMemoryLimitBytes:  opts.DefaultMemoryLimitBytes,
		KukettyLogLevel:          opts.KukettyLogLevel,
		KukettyBootScreen:        opts.KukettyBootScreen,
		KukettyOverlays:          opts.KukettyOverlays,
		DiskPressureBlockPercent: opts.DiskPressureBlockPercent,
		DNS:                      opts.DNS,
	})
	return &Exec{
		ctx:        ctx,
		logger:     logger,
		opts:       opts,
		runner:     r,
		store:      r,
		diskWarner: diskpressure.NewWarner(diskPressureWarnInterval),
	}
}

// NewControllerExecForTesting creates a controller with a custom runner and
// store for testing. This function is exported for testing purposes only.
func NewControllerExecForTesting(
	ctx context.Context, logger *slog.Logger, opts Options, r runner.Runner, s runner.Store,
) *Exec {
	return &Exec{
		ctx:        ctx,
		logger:     logger,
		opts:       opts,
		runner:     r,
		store:      s,
		diskWarner: diskpressure.NewWarner(diskPressureWarnInterval),
	}
}

func (b *Exec) Bootstrap() (BootstrapReport, error) {
	b.logger.DebugContext(b.ctx, "bootstrapping kukeon", "options", b.opts)

	report := BootstrapReport{
		RunPath:      b.opts.RunPath,
		KukeondImage: b.opts.KukeondImage,
	}

	// CNI.
	report, err := b.bootstrapCNI(report)
	if err != nil {
		return report, err
	}

	// Kukeon root cgroup.
	report, err = b.bootstrapKukeonCgroup(report)
	if err != nil {
		return report, err
	}

	// Default user hierarchy: default realm / default space / default stack (no cell).
	if err = b.bootstrapRealm(
		&report.DefaultRealm,
		consts.KukeonDefaultRealmName,
		consts.RealmNamespace(consts.KukeonDefaultRealmName),
	); err != nil {
		return report, err
	}
	if err = b.bootstrapSpace(
		&report.DefaultSpace,
		consts.KukeonDefaultRealmName,
		consts.KukeonDefaultSpaceName,
	); err != nil {
		return report, err
	}
	if err = b.bootstrapStack(
		&report.DefaultStack,
		consts.KukeonDefaultRealmName,
		consts.KukeonDefaultSpaceName,
		consts.KukeonDefaultStackName,
	); err != nil {
		return report, err
	}

	// System hierarchy: kuke-system realm / kukeon space / kukeon stack / kukeond cell.
	if err = b.bootstrapRealm(
		&report.SystemRealm,
		consts.KukeSystemRealmName,
		consts.RealmNamespace(consts.KukeSystemRealmName),
	); err != nil {
		return report, err
	}
	if err = b.bootstrapSpace(
		&report.SystemSpace,
		consts.KukeSystemRealmName,
		consts.KukeSystemSpaceName,
	); err != nil {
		return report, err
	}
	if err = b.bootstrapStack(
		&report.SystemStack,
		consts.KukeSystemRealmName,
		consts.KukeSystemSpaceName,
		consts.KukeSystemStackName,
	); err != nil {
		return report, err
	}

	// System cell: kukeond. Provisioned only when an image is configured (lets
	// callers opt out in tests / non-daemon setups).
	if b.opts.KukeondImage != "" {
		cellSection, err := b.ProvisionKukeondCell()
		if err != nil {
			return report, err
		}
		report.SystemCell = cellSection
	}

	return report, nil
}

// ProvisionKukeondCell creates the kukeond daemon cell using the same
// cell-creation path that `kuke init`'s Bootstrap exercises. Factored out so
// `kuke daemon recreate` cannot drift from `kuke init` on the kukeond
// provisioning logic — both verbs call this single helper.
func (b *Exec) ProvisionKukeondCell() (CellSection, error) {
	var section CellSection

	if b.opts.KukeondImage == "" {
		return section, fmt.Errorf("kukeond image is required for cell provisioning")
	}
	if err := ensureSocketDir(b.opts.KukeondSocket); err != nil {
		return section, err
	}
	if err := ensureCNIStateDir(); err != nil {
		return section, err
	}
	if err := ensureServerConfigurationDir(b.opts.KukeondConfiguration); err != nil {
		return section, err
	}
	cellDoc := kukeondCellDoc(
		b.opts.KukeondImage,
		b.opts.KukeondSocket,
		b.opts.RunPath,
		b.opts.ContainerdSocket,
		b.opts.KukeondSocketGID,
		b.opts.KukeondConfiguration,
	)
	if err := b.bootstrapCell(&section, cellDoc); err != nil {
		return section, err
	}
	return section, nil
}

// Close closes the controller and releases all resources, including the containerd connection.
func (b *Exec) Close() error {
	return b.runner.Close()
}

// KukeondSocket returns the unix socket path kukeond serves on, or "" when the
// controller was built without one. The health digest inspects its directory.
func (b *Exec) KukeondSocket() string {
	return b.opts.KukeondSocket
}

// ContainerdSocket returns the containerd socket the controller talks to.
func (b *Exec) ContainerdSocket() string {
	return b.opts.ContainerdSocket
}

// ListContainerdNamespaces lists every containerd namespace, for the health
// digest's reachability and residual-namespace checks.
func (b *Exec) ListContainerdNamespaces() ([]string, error) {
	return b.runner.ListContainerdNamespaces()
}

// RunPath returns the configured kukeon run path. Surfaced for callers that
// need to derive host paths from the same root the controller writes to —
// notably the in-process AttachContainer endpoint, which resolves the
// SUN_PATH-safe per-container kuketty socket via
// fs.ContainerSocketSymlinkPath.
func (b *Exec) RunPath() string {
	return b.opts.RunPath
}

// Logger returns the controller's logger, for the in-process client's audit
// entries (`kuke exec`, issue #1432).
func (b *Exec) Logger() *slog.Logger {
	return b.logger
}
