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

// ClientConfigurationDoc is the kuke-side configuration document. It is
// loaded by the `kuke` cobra root via `kuke --configuration <path>` (default
// `~/.kuke/kuke.yaml`) and seeds defaults for client-only settings such as
// the daemon endpoint and the default output format. It is not a server-side
// resource: `kuke apply` rejects it.
type ClientConfigurationDoc struct {
	APIVersion Version                     `json:"apiVersion" yaml:"apiVersion"`
	Kind       Kind                        `json:"kind"       yaml:"kind"`
	Metadata   ClientConfigurationMetadata `json:"metadata"   yaml:"metadata"`
	Spec       ClientConfigurationSpec     `json:"spec"       yaml:"spec"`
}

type ClientConfigurationMetadata struct {
	Name   string            `json:"name"             yaml:"name"`
	Labels map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
}

// ClientConfigurationSpec carries kuke-only settings. Each field is optional:
// an absent or empty value falls back to the client's hardcoded default.
// Explicit command-line flags (`--host`, `--log-level`, …) and matching env
// vars (`KUKEON_HOST`, `KUKEON_LOG_LEVEL`, …) still take precedence over
// values loaded from this document.
type ClientConfigurationSpec struct {
	// Host is the kukeond endpoint kuke dials by default
	// (`unix:///run/kukeon/kukeond.sock` or `ssh://user@host`).
	Host string `json:"host,omitempty"                      yaml:"host,omitempty"`
	// RunPath is the kukeon runtime root used by `--no-daemon` operations
	// that read /opt/kukeon directly instead of going through kukeond.
	RunPath string `json:"runPath,omitempty"                   yaml:"runPath,omitempty"`
	// ContainerdSocket is the containerd unix socket `--no-daemon`
	// operations connect to.
	ContainerdSocket string `json:"containerdSocket,omitempty"          yaml:"containerdSocket,omitempty"`
	// LogLevel is the client log level when `--verbose` is on
	// (debug, info, warn, error).
	LogLevel string `json:"logLevel,omitempty"                  yaml:"logLevel,omitempty"`
	// ContainerdNamespaceSuffix is the suffix appended to every realm name
	// to form its containerd namespace. Realm "default" + suffix
	// "kukeon.io" -> namespace "default.kukeon.io". `--no-daemon` workload
	// paths run the controller in-process and read this field to address
	// the correct kukeon instance's containerd namespaces — the parallel
	// of ServerConfiguration.spec.containerdNamespaceSuffix on the daemon
	// side. Default: kukeon.io.
	ContainerdNamespaceSuffix string `json:"containerdNamespaceSuffix,omitempty" yaml:"containerdNamespaceSuffix,omitempty"`
	// CgroupRoot is the cgroup root under which all realms / spaces /
	// stacks / cells live (e.g. /kukeon-dev for a parallel dev instance on
	// the same host). `--no-daemon` workload paths consult this field for
	// the in-process cgroup hierarchy; the parallel of
	// ServerConfiguration.spec.cgroupRoot on the daemon side.
	// Default: /kukeon.
	CgroupRoot string `json:"cgroupRoot,omitempty"                yaml:"cgroupRoot,omitempty"`
	// SpaceSubnetCIDR is the parent block the per-space CNI subnet allocator
	// subdivides into /24 chunks. `--no-daemon` workload paths that create
	// spaces in-process read this field so a parallel or nested kukeon
	// instance never lands on another instance's subnet; the parallel of
	// ServerConfiguration.spec.spaceSubnetCIDR on the daemon side (issue
	// #1079). Default: 10.88.0.0/16.
	SpaceSubnetCIDR string `json:"spaceSubnetCIDR,omitempty"           yaml:"spaceSubnetCIDR,omitempty"`
	// Attach holds the preferences of the screens `kuke attach` and `kuke
	// run` draw around an attach session (issue #1786).
	Attach *ClientAttachSpec `json:"attach,omitempty"                    yaml:"attach,omitempty"`
}

// ClientAttachSpec is how kuke attaches to a container's terminal.
type ClientAttachSpec struct {
	// Screens turns the client's attach screens on or off: a starting
	// screen while the cell or its container is still starting, and a
	// one-line exit screen after the session ends. AttachScreensOn (the
	// default when empty) or AttachScreensOff. The screens are also off
	// when stdin or stdout is not a terminal, or TERM is dumb.
	Screens string `json:"screens,omitempty"        yaml:"screens,omitempty"`
	// SkipBootScreen keeps the starting screen up until the container's
	// setup is done (its supervisor reports phase Running), then attaches
	// straight to the workload's terminal instead of showing the boot
	// screen kuketty serves meanwhile. It needs the screens on.
	SkipBootScreen bool `json:"skipBootScreen,omitempty" yaml:"skipBootScreen,omitempty"`
	// Overlays turns kuketty's system notices on or off for this client:
	// toasts when another client attaches or detaches and when the cell
	// becomes OutOfSync, and the stopping screen before a stop, kill or
	// restart. AttachOverlaysOn (the default when empty) or
	// AttachOverlaysOff; with off, the terminal sends no overlay bytes.
	// Issue #1787.
	Overlays string `json:"overlays,omitempty"       yaml:"overlays,omitempty"`
}

// ClientAttachSpec.Screens values.
const (
	AttachScreensOn  = "on"
	AttachScreensOff = "off"
)

// ClientAttachSpec.Overlays values.
const (
	AttachOverlaysOn  = "on"
	AttachOverlaysOff = "off"
)
