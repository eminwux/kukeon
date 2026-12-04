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

package ctr

import (
	"strings"

	"github.com/containerd/containerd/v2/pkg/oci"
	"github.com/distribution/reference"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	runtimespec "github.com/opencontainers/runtime-spec/specs-go"
)

const (
	// DefaultRootContainerImage is the image used when none is provided. It is
	// retained only as the root container's filesystem base — the pause process
	// is the bind-mounted kukepause binary, not anything from busybox (#931).
	DefaultRootContainerImage = "docker.io/library/busybox:latest"

	// RootContainerPauseBinaryTarget is the in-container path the host's
	// kukepause binary is bind-mounted to and exec'd as PID 1 in every default
	// root container. kukepause installs SIGTERM/SIGINT handlers (so cell
	// teardown does not burn StopContainer's 10s graceful timeout) and a SIGCHLD
	// zombie reaper, then blocks on a Go select over those signal channels —
	// replacing the previous `sleep infinity`, which ignored SIGTERM as PID 1
	// and reaped nothing (issue #931).
	RootContainerPauseBinaryTarget = "/.kukeon/bin/kukepause"

	// RootContainerPauseBinaryName is the basename of the kukepause binary as
	// staged under <RunPath>/bin by `kuke init`. It is the single source of
	// truth shared by the init-time stager (the writer) and the root-container
	// builder (which reads <RunPath>/bin/<name> as the kukepause bind source) so
	// the two never drift (issue #931).
	RootContainerPauseBinaryName = "kukepause"

	rootContainerLabelKey   = "kukeon.io/container-type"
	rootContainerLabelValue = "root"
)

// DefaultRootContainerSpec returns a minimal ContainerSpec suitable for keeping
// the root container alive while other workload containers are managed.
// containerdID is the hierarchical ID used for containerd operations.
// The ID field will be set to "root" (base name).
//
// kukepauseHostPath is the host path of the staged kukepause binary
// (<RunPath>/bin/kukepause, placed by `kuke init`). It is bind-mounted
// read-only at RootContainerPauseBinaryTarget (/.kukeon/bin/kukepause) and
// exec'd as the root container's PID 1 in place of the
// previous `sleep infinity` from busybox (issue #931). An empty path yields no
// bind mount — the caller is responsible for staging the binary first.
func DefaultRootContainerSpec(
	containerdID,
	cellID,
	realmID,
	spaceID,
	stackID,
	cniConfigPath,
	kukepauseHostPath string,
) intmodel.ContainerSpec {
	var volumes []intmodel.VolumeMount
	if kukepauseHostPath != "" {
		volumes = []intmodel.VolumeMount{
			{
				Kind:     intmodel.VolumeKindBind,
				Source:   kukepauseHostPath,
				Target:   RootContainerPauseBinaryTarget,
				ReadOnly: true,
			},
		}
	}
	return intmodel.ContainerSpec{
		ID:            "root",
		ContainerdID:  containerdID,
		CellName:      cellID,
		RealmName:     realmID,
		SpaceName:     spaceID,
		StackName:     stackID,
		Root:          true,
		Image:         DefaultRootContainerImage,
		Command:       RootContainerPauseBinaryTarget,
		Args:          nil,
		Volumes:       volumes,
		CNIConfigPath: cniConfigPath,
	}
}

// BuildRootContainerSpec converts the internal root container spec into an
// internal ctr.ContainerSpec with the expected defaults applied.
// Uses ContainerdID if available, otherwise falls back to ID.
//
// Variadic BuildOption is honored for the daemon-wide knobs that also affect
// non-root containers — today the daemon-default memory cap (issue #531).
// Per-spec-only BuildOptions like WithAttachableInjection have no effect on a
// root container spec.
func BuildRootContainerSpec(
	rootSpec intmodel.ContainerSpec,
	labels map[string]string,
	options ...BuildOption,
) ContainerSpec {
	var opts buildOpts
	for _, apply := range options {
		apply(&opts)
	}
	// Use ContainerdID if available, otherwise fall back to ID
	containerdID := rootSpec.ContainerdID
	if containerdID == "" {
		containerdID = rootSpec.ID
	}

	image := rootSpec.Image
	if image == "" {
		image = DefaultRootContainerImage
	}

	specOpts := []oci.SpecOpts{
		oci.WithDefaultPathEnv,
	}

	// Hostname identifies the cell, not the hierarchical containerd ID. All
	// containers in the cell share this root's UTS namespace via
	// JoinContainerNamespaces, so the cell-name hostname is what `hostname`
	// returns for every container. Falls back to the containerd ID only when
	// the runner failed to populate CellName (defensive — every CreateCell /
	// StartCell path stamps it). Issue #345.
	hostname := strings.TrimSpace(rootSpec.CellName)
	if hostname == "" {
		hostname = containerdID
	}
	if hostname != "" {
		specOpts = append(specOpts, oci.WithHostname(hostname))
	}

	// Per-cell /etc/hostname and /etc/hosts bind-mounts (issue #345). The
	// runner renders both files under the cell's metadata directory before
	// invoking this builder; an empty path here means the bind-mount is
	// disabled (e.g. host-network root containers like kukeond, where the
	// host's /etc/hosts is the right view).
	if mounts := etcFileBindMounts(
		rootSpec.EtcHostsPath, rootSpec.EtcHostnamePath, rootSpec.EtcResolvConfPath,
	); len(mounts) > 0 {
		specOpts = append(specOpts, oci.WithMounts(mounts))
	}

	if processArgs := buildRootProcessArgs(rootSpec); len(processArgs) > 0 {
		specOpts = append(specOpts, oci.WithProcessArgs(processArgs...))
	}

	if rootSpec.WorkingDir != "" {
		specOpts = append(specOpts, oci.WithProcessCwd(rootSpec.WorkingDir))
	}

	// KUKEON_* identity vars (issue #351) are merged with the user-supplied
	// rootSpec.Env on the same rules as BuildContainerSpec: user entries win
	// on key collisions, empty cell-context fields contribute nothing.
	if env := kukeonContainerEnv(rootSpec); len(env) > 0 {
		specOpts = append(specOpts, oci.WithEnv(env))
	}

	// Mirror BuildContainerSpec's privileged path: oci.WithPrivileged grants no
	// device access, so pair it with an allow-all device cgroup and a
	// host-root-aware enumeration of the host's /dev (resolved against the host
	// root when kukeond is containerized) to restore `docker run --privileged`
	// device parity (issue #1261).
	if rootSpec.Privileged {
		specOpts = append(specOpts, oci.WithPrivileged, oci.WithAllDevicesAllowed, privilegedHostDevicesOpt())
	}

	// Host network: drop the network LinuxNamespace entry from the OCI spec so
	// the container shares the host's netns. The runner separately skips CNI
	// attach for these containers (no per-container veth to wire up).
	if rootSpec.HostNetwork {
		specOpts = append(specOpts, oci.WithHostNamespace(runtimespec.NetworkNamespace))
	}

	// Host PID: drop the PID LinuxNamespace entry so the root container
	// shares the host's PID namespace. Mirrors the BuildContainerSpec rule
	// so an explicit HostPID=true on a user-supplied root spec is honored.
	if rootSpec.HostPID {
		specOpts = append(specOpts, oci.WithHostNamespace(runtimespec.PIDNamespace))
	}

	// Cgroup namespace: append the entry on the default (private) path so
	// the root container is cgroup-isolated; omit it when HostCgroup=true
	// so the root joins its parent's cgroup-ns. Mirrors the
	// BuildContainerSpec rule for the root-container builder used by the
	// kukeond cell, where HostCgroup=true is the carve-out.
	if !rootSpec.HostCgroup {
		specOpts = append(specOpts, oci.WithLinuxNamespace(runtimespec.LinuxNamespace{
			Type: runtimespec.CgroupNamespace,
		}))
	}

	// NestedCgroupRuntime mount: mirrors the BuildContainerSpec path so a
	// non-default root container in a NestedCgroupRuntime cell still gets
	// /sys/fs/cgroup populated from its delegated subtree (issue #322). The
	// kukeond cell's own root sets HostCgroup=true and is exempted by the
	// guard; the daemon already gets cgroup2 visibility via the bootstrap
	// bind-mount path in internal/controller/bootstrap.go.
	if rootSpec.NestedCgroupRuntime && !rootSpec.HostCgroup {
		specOpts = append(specOpts, oci.WithMounts([]runtimespec.Mount{nestedCgroupMount()}))
	}

	// Bind mounts and security/isolation fields share the same translators as
	// BuildContainerSpec so a user-supplied root container (RootContainerID)
	// keeps its Volumes, User, Capabilities, SecurityOpts, Tmpfs, and
	// Resources instead of having them silently dropped.
	if mounts := buildVolumeMounts(rootSpec.Volumes); len(mounts) > 0 {
		specOpts = append(specOpts, oci.WithMounts(mounts))
	}

	// Linux.CgroupsPath: same cell-rooted placement as BuildContainerSpec so
	// the root container task lands inside the cell's cgroup subtree rather
	// than the runc-shim default (issue #312).
	if cgPath := cellCgroupsPath(rootSpec.CellCgroupPath, containerdID); cgPath != "" {
		specOpts = append(specOpts, oci.WithCgroup(cgPath))
	}

	specOpts = append(specOpts, securitySpecOpts(rootSpec)...)

	// Mirror BuildContainerSpec's kukeon-group-GID hop so a non-default root
	// container that runs as a non-root user (a user-supplied RootContainerID
	// image) can still reach kukeon-group-owned bind-mounts. Zero is a no-op.
	if opts.kukeonGroupGID > 0 {
		specOpts = append(specOpts, withKukeonGroupGIDSpecOpt(opts.kukeonGroupGID))
	}

	// Daemon-default memory cap: mirrors BuildContainerSpec so the same fallback
	// reaches root containers when the daemon is configured with one (#531).
	// The spec wins when it already carries a positive limit.
	if opts.defaultMemoryLimitBytes > 0 && !specHasMemoryLimit(rootSpec) {
		//nolint:gosec // bounded by the > 0 guard above and clamped to >= 0 in cmd/kukeond/serve.go
		specOpts = append(specOpts, oci.WithMemoryLimit(uint64(opts.defaultMemoryLimitBytes)))
	}

	rootLabels := copyLabels(labels)
	rootLabels[rootContainerLabelKey] = rootContainerLabelValue

	return ContainerSpec{
		ID:            containerdID,
		Image:         image,
		Labels:        rootLabels,
		SpecOpts:      specOpts,
		CNIConfigPath: rootSpec.CNIConfigPath,
	}
}

func buildRootProcessArgs(rootSpec intmodel.ContainerSpec) []string {
	switch {
	case rootSpec.Command != "":
		args := []string{rootSpec.Command}
		if len(rootSpec.Args) > 0 {
			args = append(args, rootSpec.Args...)
		}
		return args
	case len(rootSpec.Args) > 0:
		args := make([]string, len(rootSpec.Args))
		copy(args, rootSpec.Args)
		return args
	default:
		// No command and no args: a user-supplied root container spec with
		// neither falls through to its image's own entrypoint (empty process
		// args means WithProcessArgs is not applied). The default root spec
		// from DefaultRootContainerSpec always carries
		// Command=RootContainerPauseBinaryTarget, so it
		// never reaches this branch (issue #931 retired the busybox
		// sleep-infinity fallback that previously lived here).
		return nil
	}
}

func copyLabels(src map[string]string) map[string]string {
	if len(src) == 0 {
		return map[string]string{
			rootContainerLabelKey: rootContainerLabelValue,
		}
	}
	dst := make(map[string]string, len(src)+1)
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

// NormalizeImageReference canonicalizes an image reference to the fully
// qualified docker.io/library form containerd's resolver requires, the same way
// `docker` and kukebuild's -t normalization do (see normalizeImageName in
// cmd/kukebuild/build.go). Bare references that omit the registry, the
// docker.io/library namespace, or the tag would otherwise reach the resolver as
// `dummy://busybox:latest` and fail to parse, so every pull path runs the ref
// through here first.
//
// Examples:
//   - "debian:latest"                    -> "docker.io/library/debian:latest"
//   - "alpine"                           -> "docker.io/library/alpine:latest"
//   - "busybox"                          -> "docker.io/library/busybox:latest"
//   - "docker.io/busybox:latest"         -> "docker.io/library/busybox:latest"
//   - "user/image"                       -> "docker.io/user/image:latest"
//   - "docker.io/library/debian:latest"  -> "docker.io/library/debian:latest" (unchanged)
//   - "registry.example.com/image:tag"   -> "registry.example.com/image:tag" (unchanged)
//   - "kukeon.internal/kukeond:v0.0.0"   -> "kukeon.internal/kukeond:v0.0.0" (unchanged)
//
// A reference that cannot be parsed (genuinely malformed) is returned unchanged
// so the downstream containerd resolver surfaces the error, preserving prior
// behavior for invalid input.
func NormalizeImageReference(image string) string {
	if image == "" {
		return image
	}

	// References carrying an explicit URL scheme are not containerd image refs
	// (distribution/reference rejects them); leave them untouched.
	if strings.Contains(image, "://") {
		return image
	}

	named, err := reference.ParseNormalizedNamed(image)
	if err != nil {
		return image
	}
	return reference.TagNameOnly(named).String()
}
