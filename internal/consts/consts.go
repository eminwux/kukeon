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

package consts

import (
	"fmt"
	"os"
	"strings"

	"github.com/eminwux/kukeon/internal/errdefs"
)

const (
	CgroupFilesystemPath = "/sys/fs/cgroup"

	// KukeonOwnedEntryPrefix starts the name of every entry kukeon itself
	// creates inside a realm, space, stack or cell directory under the
	// metadata tree: the metadata file and its lock sidecar, the per-scope
	// resource directories, the space's network files and the cell's hosts
	// and hostname files (issue #1720). Every other entry there is a child
	// scope. Realm, space, stack, cell and container names all reject "_"
	// (naming.ValidateRealmName, naming.ValidateHierarchyName), so a child
	// scope can never share a name with one of kukeon's entries.
	// fs.IsKukeonEntry is the one place that applies the rule.
	KukeonOwnedEntryPrefix = "_"

	// KukeonMetadataFile is the basename of a realm, space, stack or cell's
	// metadata document inside its scope directory.
	KukeonMetadataFile = KukeonOwnedEntryPrefix + "metadata.json"

	// KukeonSpaceNetworkConfigFile is the basename of a space's CNI conflist
	// inside the space directory.
	KukeonSpaceNetworkConfigFile = KukeonOwnedEntryPrefix + "network.conflist"

	// KukeonSpaceSubnetStateFile is the basename of a space's subnet
	// allocator state inside the space directory (cni.SubnetStateFileName).
	KukeonSpaceSubnetStateFile = KukeonOwnedEntryPrefix + "network.json"

	// KukeonCellEtcHostsFile and KukeonCellEtcHostnameFile are the basenames
	// of the host-side sources of a cell's /etc/hosts and /etc/hostname bind
	// mounts inside the cell directory.
	KukeonCellEtcHostsFile    = KukeonOwnedEntryPrefix + "etc-hosts"
	KukeonCellEtcHostnameFile = KukeonOwnedEntryPrefix + "etc-hostname"

	// KukeonMetadataSubdir is the basename of the subdirectory under the
	// daemon's RunPath that owns kukeon's realm/space/stack/cell metadata
	// tree. Walkers (ListRealms, the subnet allocator, daemon reset
	// --purge-system) scope themselves to this subtree so non-metadata
	// siblings of the RunPath — e.g. <RunPath>/bin staging kuketty, or the
	// .kukeon-instance.json file — are not mistaken for realm directories.
	KukeonMetadataSubdir = "data"

	// KukeonSecretsSubdir is the basename of the per-scope subdirectory that
	// owns daemon-managed `kind: Secret` bytes (issue #619). It lives inside
	// the scope's metadata directory (e.g. <RunPath>/data/<realm>/_secrets/) so
	// the same os.RemoveAll that purge/delete already runs on a scope's
	// metadata dir reclaims its secrets too. Unlike the 0o2750 setgid
	// metadata directories the kuke group can traverse, the secrets directory
	// and the files in it are root-only (0o700 / 0o600).
	KukeonSecretsSubdir = KukeonOwnedEntryPrefix + "secrets"

	// KukeonBlueprintsSubdir is the basename of the per-scope subdirectory that
	// owns daemon-managed `kind: CellBlueprint` documents (issue #620). Like
	// the secrets subdir it lives inside the scope's metadata directory (e.g.
	// <RunPath>/data/<realm>/_blueprints/) so a scope teardown reclaims it.
	// Unlike secrets, a blueprint carries no credential bytes — only template
	// references — so the directory and files are root-owned but world-readable
	// (0o755 / 0o644).
	KukeonBlueprintsSubdir = KukeonOwnedEntryPrefix + "blueprints"

	// KukeonConfigsSubdir is the basename of the per-scope subdirectory that
	// owns daemon-managed `kind: CellConfig` documents (issue #624). Like the
	// blueprints subdir it lives inside the scope's metadata directory (e.g.
	// <RunPath>/data/<realm>/_configs/) so a scope teardown reclaims it, and like
	// a blueprint a config carries only references (a blueprint name, repo URLs,
	// secretRefs) — no credential bytes — so the directory and files are
	// root-owned but world-readable (0o755 / 0o644).
	KukeonConfigsSubdir = KukeonOwnedEntryPrefix + "configs"

	// KukeonConfigStatusSubdir is the basename of the per-scope subdirectory
	// that holds the daemon-owned schedule state of scheduled CellConfigs
	// (issue #1503): one `<name>.yaml` file per Config, a sibling of
	// KukeonConfigsSubdir under the same scope dir. The state lives outside
	// the config document so the scheduler's writes never race an apply (which
	// rewrites the document whole) and never change the document's revision
	// hash. It carries fire times and cell names only, so like the configs
	// subdir it is root-owned and world-readable (0o755 / 0o644).
	KukeonConfigStatusSubdir = KukeonOwnedEntryPrefix + "config-status"

	// KukeonVolumesSubdir is the basename of the per-scope subdirectory that
	// owns daemon-managed `kind: Volume` directories (issue #1018). Like the
	// secrets/blueprints/configs subdirs it lives inside the scope's metadata
	// directory (e.g. <RunPath>/data/<realm>/_volumes/) so the same os.RemoveAll
	// that owning-scope cascade purge already runs on a scope's metadata dir
	// reclaims its volumes too. Unlike those kinds — which store a single file
	// per resource — each entry here is itself a directory the daemon
	// provisions container-writable (root-owned, setgid to the kukeon group
	// when configured) so a mounting container can write into it (#1016).
	KukeonVolumesSubdir = KukeonOwnedEntryPrefix + "volumes"

	// KukeonVolumeMetaSubdir is the basename of the per-scope subdirectory that
	// holds daemon-owned reclaim manifests for `kind: Volume` resources (step 3,
	// #1237). It is a sibling of KukeonVolumesSubdir under the same scope
	// metadata directory (e.g. <RunPath>/data/<realm>/_volume-meta/<name>.json)
	// rather than living inside the volume's own directory: that directory is the
	// container-writable mount target (#1016), so a manifest stored there would
	// both leak into the container mount and be tamperable by the mounting
	// container — neither acceptable for a retention guarantee. A manifest is
	// written only for a `Retain` volume, so a scope with none keeps the step-1
	// blunt-RemoveAll cascade unchanged.
	KukeonVolumeMetaSubdir = KukeonOwnedEntryPrefix + "volume-meta"

	// KukeonHealthReportsSubdir is the basename of the realm-scope
	// subdirectory that holds the stored kind: HealthReport documents, one
	// file per report named by metadata.name (issue #1619). Only the
	// kuke-system realm has one.
	KukeonHealthReportsSubdir = KukeonOwnedEntryPrefix + "healthreports"

	// KukeonTeamsSubdir is the basename of the per-realm subdirectory that
	// owns daemon-stored `kind: Team` documents (issue #1618): one
	// `<name>.yaml` per team, under the realm's metadata directory (e.g.
	// <RunPath>/data/<realm>/_teams/) so a realm purge reclaims it. A team
	// declaration carries source URLs and secret references, never secret
	// bytes, so like the configs subdir it is root-owned and world-readable
	// (0o755 / 0o644).
	KukeonTeamsSubdir = KukeonOwnedEntryPrefix + "teams"

	// KukeonTeamDefaultsSubdir is the basename of the per-realm subdirectory
	// that owns the realm's `kind: TeamDefaults` document (issue #1618):
	// `default.yaml`, the only name a TeamDefaults has. Same placement and
	// modes as KukeonTeamsSubdir.
	KukeonTeamDefaultsSubdir = KukeonOwnedEntryPrefix + "team-defaults"

	// KukeonSourcesSubdir is the basename of the per-realm subdirectory that
	// owns the realm's stored `kind: Source` documents (issue #1643): one
	// `<name>.yaml` per Source. Same placement and modes as
	// KukeonTeamsSubdir.
	KukeonSourcesSubdir = KukeonOwnedEntryPrefix + "sources"

	// KukeonGitFetchSubdir is the basename of the directory, beside the
	// kukeond socket, where the daemon stages the git credentials of a
	// fetch kuke makes on the host (issue #1643, D10): one directory per
	// fetch, owned by the calling user and removed when kuke releases it.
	KukeonGitFetchSubdir = "gitfetch"

	// KukeonContainerTTYDir is the basename of the per-container directory
	// that owns the sbsh terminal socket plus its capture and log siblings.
	// kukeon bind-mounts this directory (not a single file) into the
	// container so sbsh's unlink-and-recreate of the socket inode stays
	// host-visible.
	KukeonContainerTTYDir = "tty"

	// KukeonContainerTerminalsDir is the directory inside KukeonContainerTTYDir
	// that holds one subdirectory per terminal kuketty serves. Each terminal's
	// files (control socket, capture, sbsh's metadata document) live in its own
	// directory, so the supervisor-level files (supervisor.json,
	// supervisor.log) and the terminal-level files never share a name space.
	// Issue #1721.
	KukeonContainerTerminalsDir = "terminals"

	// KukeonContainerMainTerminal is the ID of the one terminal kuketty serves
	// today: its files live in tty/terminals/main/.
	KukeonContainerMainTerminal = "main"

	// KukeonContainerBootTerminal is the ID of the terminal kuketty serves on
	// the main terminal's control socket while the container's setup (repos,
	// runOn: create stages) runs: it shows the boot screen (issue #1786). Its
	// files live in tty/terminals/boot/ and are removed when it hands over to
	// the main terminal.
	KukeonContainerBootTerminal = "boot"

	// KukeonTerminalLabel is the sbsh terminal label that names which of a
	// container's terminals a client reached: KukeonContainerBootTerminal for
	// the boot terminal. A client that attached to the boot terminal and sees
	// it close attaches again to reach the main terminal (issue #1786).
	KukeonTerminalLabel = "kukeon.io/terminal"

	// KukeonContainerSocketFile is the basename of a terminal's sbsh control
	// socket inside its terminal directory (tty/terminals/<id>/). The
	// container sees the same inode at /run/kukeon/tty/terminals/main/
	// control.sock via the tty directory bind mount injected by
	// Attachable=true specs.
	KukeonContainerSocketFile = "control.sock"

	// KukeonContainerTerminalFile is the basename of the metadata document
	// sbsh writes for a terminal inside its terminal directory (sbsh's
	// TerminalSpec.MetadataFile). Issue #1721.
	KukeonContainerTerminalFile = "terminal.json"

	// KukeonSocketSymlinkSubdir is the basename of the per-RunPath directory
	// that holds SUN_PATH-safe symlinks to the deep per-container kuketty
	// sockets (`<RunPath>/data/<realm>/<space>/<stack>/<cell>/<container>/
	// tty/terminals/main/control.sock`). Linux `connect(2)` caps the path passed in
	// sockaddr_un.sun_path at 108 bytes including the terminator (issue #521),
	// and the deep metadata-rooted path overflows on long RunPaths or
	// long realm/space/stack/cell IDs. The daemon stages a short symlink at
	// `<RunPath>/s/<short>` at provision time; `kuke attach` connects via
	// the symlink so the literal sun_path stays SUN_PATH-safe regardless of
	// how deep the resolved target lives. Single-letter basename to spend
	// the budget on the per-container short id, not the directory.
	KukeonSocketSymlinkSubdir = "s"

	// KukeonExecFIFOSubdir is the basename of the per-RunPath directory that
	// holds the stdio FIFOs of `kuke exec` processes (issue #1432). kukeond
	// creates them and the runtime shim on the host opens them by path, so
	// the directory has to exist at the same path inside and outside the
	// kukeond cell — which the run path does and containerd's default
	// /run/containerd/fifo does not.
	KukeonExecFIFOSubdir = "exec-fifo"

	// KukeonLockSubdir is the basename of the per-RunPath directory that
	// holds cross-process lock files (issue #1469). The per-space lock that
	// serializes EnsureSpace against DeleteSpace must also hold between the
	// daemon and a `--no-daemon` CLI sharing the same RunPath, so it is a
	// flock on a file here rather than an in-process mutex alone. It lives
	// outside the metadata tree so no realm walker mistakes it for a realm,
	// and so the lock outlives the space directory DeleteSpace removes.
	KukeonLockSubdir = "locks"

	// KukeonLegacyHealthSubdir is the basename of the per-RunPath directory
	// that held kukeond's health reports before they became a kind (issues
	// #1509, #1619). Nothing reads or writes it: kukeond removes it at start.
	KukeonLegacyHealthSubdir = "health"

	// KukeondSocketShareSubdir is the basename of the directory, beside the
	// kukeond socket, that holds a hard link to the live socket (issue #1483).
	// Cells bind-mount this directory rather than the socket file: a file
	// bind pins the inode, so a daemon restart (which unlinks and recreates
	// the socket) left every running cell holding the dead one. The daemon
	// re-links on every start and never removes the directory, so the mount
	// source stays valid across restarts.
	KukeondSocketShareSubdir = "kukeond"

	// KukeonSecretsStagingSubdir is the basename of the directory, beside the
	// kukeond socket, where the daemon stages file-mounted secrets and each
	// container's git bundle before bind-mounting them into containers. It is
	// live while any cell with a secret or a git block runs (issue #1609).
	KukeonSecretsStagingSubdir = "secrets"

	// KukeonMaxSocketPath is Linux's UNIX_PATH_MAX minus the terminating
	// NUL — the maximum number of bytes a path passed to `connect(2)` on a
	// unix socket may occupy in sockaddr_un.sun_path. The daemon refuses to
	// provision an Attachable container whose resolved host-side socket
	// path would exceed this so the failure surfaces at provision time
	// rather than at first `kuke attach` (issue #521).
	KukeonMaxSocketPath = 107

	// KukeonContainerCaptureFile is the basename of a terminal's sbsh capture
	// file inside its terminal directory. sbsh writes the full tty byte
	// stream — every byte the workload produced and every byte typed by an
	// attached operator — into this file as an asciicast v2 recording (a
	// header line per segment and per run, then "o" output and "r" resize
	// events), which kuketty selects for every Attachable container. `kuke
	// log` reads the host path that resolves to the same inode as the
	// in-container path /run/kukeon/tty/terminals/main/capture.cast (see
	// ctr.AttachableCapturePath) and decodes it. Issue #1783.
	KukeonContainerCaptureFile = "capture.cast"

	// KukeonContainerRawCaptureFile is the basename of the capture a kuketty
	// that predates issue #1783 writes: sbsh's raw format, the tty bytes
	// unchanged. A container started before the change keeps writing it until
	// its next start, so readers fall back to it when KukeonContainerCaptureFile
	// does not exist yet. The two names keep the formats apart, so the format
	// is known from the file name and never sniffed from its bytes.
	KukeonContainerRawCaptureFile = "capture.raw"

	// KukeonContainerLogFile is the basename of the per-container stdout/
	// stderr log file written by the containerd runtime shim via cio.LogFile
	// for non-Attachable containers (Attachable containers route output
	// through sbsh's capture file instead). The shim is the writer; kuke
	// only reads it. `kuke log` tails this file when targeting a non-
	// Attachable container.
	KukeonContainerLogFile = "container.log"

	// KukeonContainerSupervisorLogFile is the basename of the terminal
	// supervisor's (kuketty's) own slog output, inside KukeonContainerTTYDir
	// next to supervisor.json. The default path is daemon-controlled; an
	// operator may move it with spec.containers[].tty.logFile. `kuke log
	// --supervisor` prints it. Distinct from the workload capture
	// (KukeonContainerCaptureFile), which carries the workload's tty byte
	// stream. Issues #599, #1721.
	KukeonContainerSupervisorLogFile = "supervisor.log"

	// KukeonContainerSupervisorFile is the basename of the status document
	// (kind: TerminalSupervisor) an Attachable container's kuketty writes
	// inside KukeonContainerTTYDir, next to supervisor.log.
	// kuketty rewrites it through a temporary file and a rename on every
	// change; kukeond reads it on every status refresh and deletes a leftover
	// one before the task starts. Issue #1711.
	KukeonContainerSupervisorFile = "supervisor.json"

	// Label keys shared across the user default hierarchy and the system hierarchy.
	KukeonRealmLabelKey     = "realm.kukeon.io"
	KukeonSpaceLabelKey     = "space.kukeon.io"
	KukeonStackLabelKey     = "stack.kukeon.io"
	KukeonCellLabelKey      = "cell.kukeon.io"
	KukeonContainerLabelKey = "container.kukeon.io"

	// Default user hierarchy created by `kuke init` for user workloads.
	KukeonDefaultRealmName = "default"
	KukeonDefaultSpaceName = "default"
	KukeonDefaultStackName = "default"

	// System hierarchy created by `kuke init` for the kukeond daemon.
	KukeSystemRealmName     = "kuke-system"
	KukeSystemSpaceName     = "kukeon"
	KukeSystemStackName     = "kukeon"
	KukeSystemCellName      = "kukeond"
	KukeSystemContainerName = "kukeond"

	// WebUIAdminSecretName and WebUIAdminUser name the `kuke serve` login
	// (issue #1652): a realm-scoped basic-auth Secret in KukeSystemRealmName
	// whose username is WebUIAdminUser and whose password is the login token.
	// `kuke init` creates it when absent; kukeond never does.
	WebUIAdminSecretName = "web-ui-admin"
	WebUIAdminUser       = "root"

	// CloudLinkSecretName names the host's cloud link credential (issue
	// #1755): an opaque Secret in KukeSystemRealmName holding the JSON
	// cloudlink.Credential. `kuke cloud enroll` writes it and `kuke serve
	// --cloud-link` reads it.
	CloudLinkSecretName = "cloud-link"

	// KukeonSystemUser and KukeonSystemGroup name the system identity created
	// by `kuke init` so a non-root operator added to the kukeon group can
	// dial the kukeond socket without sudo. Writes under /opt/kukeon still
	// require root; they go through the daemon.
	KukeonSystemUser  = "kukeon"
	KukeonSystemGroup = "kukeon"

	// KukeonRunDirMode is the mode applied to the kukeond socket's parent
	// directory (the /run/kukeon bind-mount source) by `kuke init` and
	// re-asserted by `kuke daemon start`/`restart` so the directory survives
	// a tmpfs clear (host reboot). The SGID bit makes files the daemon later
	// writes there inherit the kukeon group instead of root:root; 0o750 lets
	// the kukeon group traverse without world access. Single source of truth
	// shared by the init bootstrap and the daemon start/restart recreate path
	// so the two cannot drift on what `kuke init` produces.
	KukeonRunDirMode os.FileMode = os.ModeSetgid | 0o750

	// KukeonSocketMode is the mode applied to the kukeond socket itself
	// (root:kukeon) after the daemon binds the listener, by `kuke init` and
	// re-asserted by `kuke daemon recreate` so a non-root kukeon-group member
	// can dial it without sudo. The daemon binds 0o600 root-only by default and
	// resets ownership on every restart, so the host-side chown is the
	// authoritative correction. Single source of truth shared by the init
	// bootstrap and the daemon recreate path so the two cannot drift.
	KukeonSocketMode os.FileMode = 0o660

	// DefaultRealmNamespaceSuffix is the in-binary default for the
	// containerd namespace suffix appended to every realm name (without a
	// leading dot — RealmNamespace adds the dot when joining). Operators
	// override it via ServerConfiguration.spec.containerdNamespaceSuffix to
	// run a parallel kukeon instance under a disjoint namespace.
	DefaultRealmNamespaceSuffix = "kukeon.io"

	// DefaultKukeonCgroupRoot is the in-binary default for the cgroup root
	// under which all realms / spaces / stacks / cells live. Operators
	// override it via ServerConfiguration.spec.cgroupRoot.
	DefaultKukeonCgroupRoot = "/kukeon"

	// KukebuildBaseDir is the directory under which `kukebuild` keeps its
	// per-namespace BuildKit state (`cache.db`, `history.db`, snapshot
	// metadata) — one subdirectory per containerd namespace it has built
	// into, at <KukebuildBaseDir>/<namespace>. `kuke uninstall` removes the
	// matching subdir for every realm it successfully purges; the BuildKit
	// cache references containerd by snapshot ID and content digest, so a
	// purged namespace whose cache survives strands the next `kuke build`
	// with "parent snapshot does not exist" or "content digest ... not
	// found" (issue #904).
	//
	// Must mirror the `defaultBuildRoot` constant in cmd/kukebuild/main.go;
	// the two cannot be a single source of truth because cmd/kukebuild is a
	// separate Go module (its BuildKit closure is deliberately disjoint from
	// the root module's graph). On change, update both.
	KukebuildBaseDir = "/var/lib/kukebuild"

	// InternalImageRegistry is the reserved, non-routable "host" every
	// locally-built kukeon image is tagged under (the dev-loop kukeond image
	// and realm image builds). It is ICANN's `.internal` private-use TLD, so a
	// pull against it can never accidentally reach a real registry. The
	// runtime resolver (internal/ctr) treats refs hosted here as local-only —
	// never pulled, with a clear "build it" error on a miss.
	InternalImageRegistry = "kukeon.internal"
)

// RealmNamespaceSuffix is the suffix appended to every realm name to form
// its containerd namespace. Always carries a leading "." so RealmNamespace
// can append it directly to a realm name. Mutated by ConfigureRuntime at
// process start when the operator supplies a non-default suffix via
// ServerConfiguration; subsequent reads from controller / runner code
// observe the configured value through the existing helpers.
//
//nolint:gochecknoglobals // process-wide runtime configuration override
var RealmNamespaceSuffix = "." + DefaultRealmNamespaceSuffix

// KukeonCgroupRoot is the cgroup root under which all realms / spaces /
// stacks / cells live. Mutated by ConfigureRuntime at process start when
// the operator supplies a non-default root via ServerConfiguration.
//
//nolint:gochecknoglobals // process-wide runtime configuration override
var KukeonCgroupRoot = DefaultKukeonCgroupRoot

// RunDirEntry reports whether name is an entry kukeond itself keeps in its
// socket directory. `kuke status` and `kuke health` use it to tell kukeon's
// own state from stray entries.
func RunDirEntry(name string) bool {
	switch name {
	case "kukeond.sock", "kukeond.pid",
		KukeonSocketSymlinkSubdir, KukeonContainerTTYDir,
		KukeondSocketShareSubdir, KukeonSecretsStagingSubdir, KukeonGitFetchSubdir:
		return true
	}
	return false
}

// ConfigureRuntime overrides the package-level RealmNamespaceSuffix and
// KukeonCgroupRoot for this process. The kukeond daemon and `kuke init`
// call it once after loading ServerConfiguration so realm / cgroup
// derivation downstream observes the operator-configured values.
//
// suffix is the operator-facing form without a leading dot (e.g.
// "kukeon.io" or "dev.kukeon.io"); the leading dot is prepended internally.
// cgroupRoot must be an absolute path under the unified cgroup hierarchy
// (e.g. "/kukeon" or "/kukeon-dev"), trimmed of trailing slashes. Empty or
// malformed inputs return an ErrServerConfigurationInvalid-wrapped error;
// the caller is expected to refuse to start.
func ConfigureRuntime(suffix, cgroupRoot string) error {
	suffix = strings.TrimSpace(suffix)
	if suffix == "" {
		return fmt.Errorf("containerdNamespaceSuffix is empty: %w",
			errdefs.ErrServerConfigurationInvalid)
	}
	if strings.HasPrefix(suffix, ".") || strings.HasSuffix(suffix, ".") {
		return fmt.Errorf(
			"containerdNamespaceSuffix %q must not start or end with '.': %w",
			suffix, errdefs.ErrServerConfigurationInvalid)
	}
	if strings.ContainsAny(suffix, "/ \t\n") {
		return fmt.Errorf(
			"containerdNamespaceSuffix %q contains disallowed character: %w",
			suffix, errdefs.ErrServerConfigurationInvalid)
	}

	originalCgroupRoot := cgroupRoot
	cgroupRoot = strings.TrimSpace(cgroupRoot)
	if cgroupRoot == "" {
		return fmt.Errorf("cgroupRoot is empty: %w",
			errdefs.ErrServerConfigurationInvalid)
	}
	if !strings.HasPrefix(cgroupRoot, "/") {
		return fmt.Errorf(
			"cgroupRoot %q must be an absolute path: %w",
			cgroupRoot, errdefs.ErrServerConfigurationInvalid)
	}
	cgroupRoot = strings.TrimRight(cgroupRoot, "/")
	if cgroupRoot == "" {
		return fmt.Errorf("cgroupRoot %q resolves to root: %w",
			originalCgroupRoot, errdefs.ErrServerConfigurationInvalid)
	}

	RealmNamespaceSuffix = "." + suffix
	KukeonCgroupRoot = cgroupRoot
	return nil
}

// RealmNamespace returns the containerd namespace for a realm: <realm>.kukeon.io.
// This is the only place in the codebase that appends the .kukeon.io suffix to a
// realm name; all bootstrap and user-realm code paths route through it so the
// mapping stays consistent.
func RealmNamespace(realm string) string {
	return realm + RealmNamespaceSuffix
}

// InternalImageRef composes the full image reference a locally-built image
// lands under: <InternalImageRegistry>/<name>:<version>, so every producer and
// consumer of such a ref shares one formatter.
func InternalImageRef(name, version string) string {
	return InternalImageRegistry + "/" + name + ":" + version
}

// IsInternalImageRef reports whether ref is hosted under InternalImageRegistry
// — i.e. a local-only built image that must never be pulled
// from a network registry. The runtime resolver (internal/ctr) uses this to
// short-circuit the registry pull on a local miss and surface a "build it"
// error instead.
func IsInternalImageRef(ref string) bool {
	return strings.HasPrefix(strings.TrimSpace(ref), InternalImageRegistry+"/")
}

// IsKukeonNamespace reports whether ns is a containerd namespace owned by
// kukeon — i.e., one with the canonical .kukeon.io suffix and a non-empty
// realm prefix. Used by the uninstall path to enumerate kukeon namespaces by
// suffix so user-created realms whose on-disk metadata was wiped (issue #193's
// partial-uninstall path) are still purged on a `kuke uninstall`.
func IsKukeonNamespace(ns string) bool {
	if len(ns) <= len(RealmNamespaceSuffix) {
		return false
	}
	return ns[len(ns)-len(RealmNamespaceSuffix):] == RealmNamespaceSuffix
}

// RealmFromNamespace returns the realm name encoded in a containerd namespace
// (the inverse of RealmNamespace). Returns the empty string when ns does not
// have the kukeon suffix or when stripping the suffix would leave nothing.
func RealmFromNamespace(ns string) string {
	if !IsKukeonNamespace(ns) {
		return ""
	}
	return ns[:len(ns)-len(RealmNamespaceSuffix)]
}

// UnambiguousRealmFromNamespace is RealmFromNamespace for callers that find
// namespaces by name alone, with no realm metadata to confirm them: it also
// returns the empty string when the stripped realm name contains a ".".
//
// The suffix test cannot tell two instances apart when one suffix ends with
// the other. Realm names may contain "." (ValidateRealmName rejects only "_"
// and "/"), so under the default suffix "kukeon.io" the dev instance's
// "kuke-system.dev.kukeon.io" reads as realm "kuke-system.dev". Treating a
// dotted remainder as not ours keeps a default-suffix `kuke uninstall`, `kuke
// status` or `kuke health` off a parallel instance's namespaces (issue
// #1718). The cost: a dotted realm of this instance is recognised only
// through its metadata, never from the namespace name alone.
func UnambiguousRealmFromNamespace(ns string) string {
	realm := RealmFromNamespace(ns)
	if strings.Contains(realm, ".") {
		return ""
	}
	return realm
}

// IsUnambiguousKukeonNamespace reports whether ns is a kukeon namespace whose
// realm name has no "." — one that UnambiguousRealmFromNamespace can claim
// for this instance from the name alone.
func IsUnambiguousKukeonNamespace(ns string) bool {
	return UnambiguousRealmFromNamespace(ns) != ""
}

// BuildKitHistoryNamespaceSuffix is the suffix BuildKit (driven by kukebuild,
// BuildKit-as-library) appends to a containerd namespace to form its companion
// history-store namespace. BuildKit's solver/llbsolver/history.go derives it as
// ns + "_history", so a `kuke build` into realm R leaves both R's namespace and
// <R-namespace>_history on the host. `kuke uninstall` drains and removes the
// companion alongside the realm namespace, and `kuke status` flags a stray one
// as residue (issue #1183).
const BuildKitHistoryNamespaceSuffix = "_history"

// BuildKitHistoryNamespace returns the BuildKit history-store companion
// namespace for a containerd namespace (the realm namespace -> <ns>_history).
func BuildKitHistoryNamespace(ns string) string {
	return ns + BuildKitHistoryNamespaceSuffix
}

// IsBuildKitHistoryNamespace reports whether ns is a BuildKit history-store
// companion of a kukeon-managed namespace — i.e. it carries the _history suffix
// and, with that suffix stripped, the remainder is itself a kukeon namespace.
// Non-kukeon companions (e.g. "moby_history") are excluded so this path never
// claims a co-tenant's namespace.
func IsBuildKitHistoryNamespace(ns string) bool {
	if !strings.HasSuffix(ns, BuildKitHistoryNamespaceSuffix) {
		return false
	}
	return IsKukeonNamespace(ns[:len(ns)-len(BuildKitHistoryNamespaceSuffix)])
}

// IsUnambiguousBuildKitHistoryNamespace is IsBuildKitHistoryNamespace with the
// owning namespace held to IsUnambiguousKukeonNamespace, so the companion of
// another instance's namespace (e.g. "default.dev.kukeon.io_history" under
// the default suffix) is not claimed.
func IsUnambiguousBuildKitHistoryNamespace(ns string) bool {
	if !strings.HasSuffix(ns, BuildKitHistoryNamespaceSuffix) {
		return false
	}
	return IsUnambiguousKukeonNamespace(ns[:len(ns)-len(BuildKitHistoryNamespaceSuffix)])
}
