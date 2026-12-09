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

package config

import (
	"os"

	"github.com/spf13/viper"
)

type Var struct {
	Key        string // e.g. "KUKEON_RUN_PATH"
	ViperKey   string // optional, e.g. "global.runPath"
	CobraKey   string // optional, e.g. "run-path"
	Default    string // optional
	HasDefault bool
}

func DefineKV(envName, viperKey string, defaultVal ...string) Var {
	v := Var{Key: envName, ViperKey: viperKey}
	if len(defaultVal) > 0 {
		v.Default = defaultVal[0]
		v.HasDefault = true
		if viperKey != "" {
			viper.SetDefault(viperKey, defaultVal[0])
		}
	}
	return v
}

// DefineKVNoViperDefault is like DefineKV but does not register the default
// with viper.SetDefault. Use for keys whose downstream logic relies on
// viper.IsSet to distinguish "operator pinned this explicitly" from
// "fall through to derivation" — viper.SetDefault trips IsSet (viper v1.21)
// and would silently disable the derivation. Callers must fall back to
// .Default themselves via the `viper.GetString(...); if "" { = .Default }`
// pattern. Currently used by KUKEOND_SOCKET so that
// applyRunPathImpliesKukeondSocket can derive `<runPath>/kukeond.sock`
// when no env / flag / YAML pinned the key.
func DefineKVNoViperDefault(envName, viperKey, defaultVal string) Var {
	return Var{
		Key:        envName,
		ViperKey:   viperKey,
		Default:    defaultVal,
		HasDefault: true,
	}
}

func (v *Var) EnvVar() string { return v.Key }

// ValueOrDefault defines precedence: viper (if ViperKey set and value present) → OS env → default → "".
func (v *Var) ValueOrDefault() string {
	if v.ViperKey != "" && viper.IsSet(v.ViperKey) {
		return viper.GetString(v.ViperKey)
	}
	if val, ok := os.LookupEnv(v.Key); ok {
		return val
	}
	if v.HasDefault {
		return v.Default
	}
	return ""
}

// BindEnv is safe if ViperKey is empty: does nothing.
func (v *Var) BindEnv() error {
	if v.ViperKey == "" {
		return nil
	}
	return viper.BindEnv(v.ViperKey, v.Key)
}

// ---- Declare statically (Viper key optional per var) ----.
//
//nolint:revive,gochecknoglobals,staticcheck // env vars are package globals named after their keys
var (
	KUKEON_ROOT_VERBOSE           = DefineKV("KUKEON_VERBOSE", "kukeon/verbose")
	KUKEON_ROOT_RUN_PATH          = DefineKV("KUKEON_RUN_PATH", "kukeon/runPath")
	KUKEON_ROOT_LOG_LEVEL         = DefineKV("KUKEON_LOG_LEVEL", "kukeon/logLevel", "info")
	KUKEON_ROOT_CONTAINERD_SOCKET = DefineKV("KUKEON_CONTAINERD_SOCKET", "kukeon/containerd.socket")
	KUKEON_ROOT_NAMESPACE_SUFFIX  = DefineKV(
		"KUKEON_NAMESPACE_SUFFIX", "kukeon/namespaceSuffix", "kukeon.io",
	)
	KUKEON_ROOT_CGROUP_ROOT       = DefineKV("KUKEON_CGROUP_ROOT", "kukeon/cgroupRoot", "/kukeon")
	KUKEON_ROOT_SPACE_SUBNET_CIDR = DefineKV("KUKEON_SPACE_SUBNET_CIDR", "kukeon/spaceSubnetCIDR", "10.88.0.0/16")
	KUKEON_ROOT_HOST              = DefineKV("KUKEON_HOST", "kukeon/host", "unix:///run/kukeon/kukeond.sock")
	KUKEON_ROOT_NO_DAEMON         = DefineKV("KUKEON_NO_DAEMON", "kukeon/noDaemon", "false")
	KUKE_CONFIGURATION            = DefineKV("KUKE_CONFIGURATION", "kuke/configuration")

	// KUKEOND_SOCKET intentionally bypasses viper.SetDefault — see
	// DefineKVNoViperDefault and applyRunPathImpliesKukeondSocket.
	KUKEOND_SOCKET = DefineKVNoViperDefault(
		"KUKEOND_SOCKET", "kukeond/socket", "/run/kukeon/kukeond.sock",
	)
	KUKEOND_SOCKET_GID    = DefineKV("KUKEOND_SOCKET_GID", "kukeond/socketGID", "0")
	KUKEOND_CONFIGURATION = DefineKV(
		"KUKEOND_CONFIGURATION", "kukeond/configuration", "/etc/kukeon/kukeond.yaml",
	)
	KUKEOND_RECONCILE_INTERVAL = DefineKV(
		"KUKEOND_RECONCILE_INTERVAL", "kukeond/reconcileInterval", "30s",
	)
	KUKEOND_DEFAULT_MEMORY_LIMIT_BYTES = DefineKV(
		"KUKEOND_DEFAULT_MEMORY_LIMIT_BYTES", "kukeond/defaultMemoryLimitBytes", "0",
	)
	// KUKEOND_KUKETTY_LOG_LEVEL is the daemon-wide default verbosity of the
	// kuketty wrapper's own slog output, applied when a cell omits the
	// per-container Tty.LogLevel knob. Issue #599.
	KUKEOND_KUKETTY_LOG_LEVEL = DefineKV(
		"KUKEOND_KUKETTY_LOG_LEVEL", "kukeond/kukettyLogLevel", "info",
	)
	// KUKEOND_KUKETTY_BOOT_SCREEN is the daemon-wide default of whether
	// kuketty serves its boot animation to attachers while an Attachable
	// container's setup runs ("on" or "off"), applied when a container
	// omits the per-container Tty.BootScreen knob. Issue #1786.
	KUKEOND_KUKETTY_BOOT_SCREEN = DefineKV(
		"KUKEOND_KUKETTY_BOOT_SCREEN", "kukeond/kukettyBootScreen", "on",
	)
	// KUKEOND_KUKETTY_OVERLAYS is the daemon-wide default of whether kuketty
	// shows system notices to the clients attached to an Attachable
	// container's terminal ("on" or "off"), applied when a container omits
	// the per-container Tty.Overlays knob. Issue #1787.
	KUKEOND_KUKETTY_OVERLAYS = DefineKV(
		"KUKEOND_KUKETTY_OVERLAYS", "kukeond/kukettyOverlays", "on",
	)
	// KUKEOND_DISK_PRESSURE_WARN_PCT is the data-volume usage percentage above
	// which kukeond's reconcile loop emits a rate-limited WARN naming the realm
	// and current usage. Nothing is deleted. 0 (or negative) disables the
	// warning. Issue #1035.
	KUKEOND_DISK_PRESSURE_WARN_PCT = DefineKV(
		"KUKEOND_DISK_PRESSURE_WARN_PCT", "kukeond/diskPressureWarnPct", "85",
	)
	// KUKEOND_DISK_PRESSURE_BLOCK_PCT is the data-volume usage percentage at or
	// above which kukeond refuses to provision a new cell (CreateCell fails
	// fast) so a snapshot does not push the volume to 100%. `kuke create cell`
	// / `kuke run --ignore-disk-pressure` bypasses the guard. 0 (or negative)
	// disables the guard. Issue #1035.
	KUKEOND_DISK_PRESSURE_BLOCK_PCT = DefineKV(
		"KUKEOND_DISK_PRESSURE_BLOCK_PCT", "kukeond/diskPressureBlockPct", "95",
	)

	KUKE_INIT_REALM                = DefineKV("KUKE_INIT_REALM", "kuke/init/realm")
	KUKE_INIT_SPACE                = DefineKV("KUKE_INIT_SPACE", "kuke/init/space")
	KUKE_INIT_KUKEOND_IMAGE        = DefineKV("KUKE_INIT_KUKEOND_IMAGE", "kuke/init/kukeondImage")
	KUKE_INIT_NO_WAIT              = DefineKV("KUKE_INIT_NO_WAIT", "kuke/init/noWait", "false")
	KUKE_INIT_FORCE_REGENERATE_CNI = DefineKV(
		"KUKE_INIT_FORCE_REGENERATE_CNI", "kuke/init/forceRegenerateCNI", "false",
	)

	// Create command variables
	KUKE_CREATE_REALM_NAME          = DefineKV("KUKE_CREATE_REALM_NAME", "kuke/create/realm/name")
	KUKE_CREATE_SPACE_NAME          = DefineKV("KUKE_CREATE_SPACE_NAME", "kuke/create/space/name")
	KUKE_CREATE_SPACE_REALM         = DefineKV("KUKE_CREATE_SPACE_REALM", "kuke/create/space/realm", "default")
	KUKE_CREATE_STACK_NAME          = DefineKV("KUKE_CREATE_STACK_NAME", "kuke/create/stack/name")
	KUKE_CREATE_STACK_REALM         = DefineKV("KUKE_CREATE_STACK_REALM", "kuke/create/stack/realm", "default")
	KUKE_CREATE_STACK_SPACE         = DefineKV("KUKE_CREATE_STACK_SPACE", "kuke/create/stack/space", "default")
	KUKE_CREATE_CELL_NAME           = DefineKV("KUKE_CREATE_CELL_NAME", "kuke/create/cell/name")
	KUKE_CREATE_CELL_REALM          = DefineKV("KUKE_CREATE_CELL_REALM", "kuke/create/cell/realm", "default")
	KUKE_CREATE_CELL_SPACE          = DefineKV("KUKE_CREATE_CELL_SPACE", "kuke/create/cell/space", "default")
	KUKE_CREATE_CELL_STACK          = DefineKV("KUKE_CREATE_CELL_STACK", "kuke/create/cell/stack", "default")
	KUKE_CREATE_CELL_FROM_BLUEPRINT = DefineKV("KUKE_CREATE_CELL_FROM_BLUEPRINT", "kuke/create/cell/from-blueprint")
	KUKE_CREATE_CELL_FROM_CONFIG    = DefineKV("KUKE_CREATE_CELL_FROM_CONFIG", "kuke/create/cell/from-config")
	// KUKE_CREATE_CELL_CLONE is the env-var twin of `kuke create cell --clone
	// <src>` (epic:cell-identity #1073): the third source kind alongside
	// --from-blueprint / --from-config. Forks the named source cell's recipe
	// (its Spec.Provenance, with any per-cell --env/--param overrides) into a
	// new cell.
	KUKE_CREATE_CELL_CLONE      = DefineKV("KUKE_CREATE_CELL_CLONE", "kuke/create/cell/clone")
	KUKE_CREATE_CELL_PARAM_FILE = DefineKV("KUKE_CREATE_CELL_PARAM_FILE", "kuke/create/cell/param-file")
	// KUKE_CREATE_CELL_IGNORE_DISK_PRESSURE is the env-var twin of
	// `kuke create cell --ignore-disk-pressure` (issue #1035): bypasses
	// kukeond's data-volume disk-pressure creation guard for this invocation.
	KUKE_CREATE_CELL_IGNORE_DISK_PRESSURE = DefineKV(
		"KUKE_CREATE_CELL_IGNORE_DISK_PRESSURE", "kuke/create/cell/ignore-disk-pressure", "false",
	)
	// KUKE_CREATE_CELL_IMAGE is the env-var twin of `kuke create cell --image
	// <ref>` (epic:first-run #1245): the imperative single-image source that
	// synthesizes a one-container cell from a bare image ref and persists it
	// stopped (the create-side mirror of `kuke run --image`).
	KUKE_CREATE_CELL_IMAGE = DefineKV("KUKE_CREATE_CELL_IMAGE", "kuke/create/cell/image")
	// KUKE_CREATE_CELL_COMMAND is the env-var twin of `kuke create cell
	// --command`: overrides the entrypoint of the container synthesized by
	// --image (default cell.ImageDefaultCommand).
	KUKE_CREATE_CELL_COMMAND     = DefineKV("KUKE_CREATE_CELL_COMMAND", "kuke/create/cell/command")
	KUKE_CREATE_CONFIG_NAME      = DefineKV("KUKE_CREATE_CONFIG_NAME", "kuke/create/config/name")
	KUKE_CREATE_CONFIG_REALM     = DefineKV("KUKE_CREATE_CONFIG_REALM", "kuke/create/config/realm", "default")
	KUKE_CREATE_CONFIG_SPACE     = DefineKV("KUKE_CREATE_CONFIG_SPACE", "kuke/create/config/space", "default")
	KUKE_CREATE_CONFIG_STACK     = DefineKV("KUKE_CREATE_CONFIG_STACK", "kuke/create/config/stack", "default")
	KUKE_CREATE_CONFIG_BLUEPRINT = DefineKV("KUKE_CREATE_CONFIG_BLUEPRINT", "kuke/create/config/blueprint")
	KUKE_CREATE_BLUEPRINT_NAME   = DefineKV("KUKE_CREATE_BLUEPRINT_NAME", "kuke/create/blueprint/name")
	KUKE_CREATE_BLUEPRINT_REALM  = DefineKV("KUKE_CREATE_BLUEPRINT_REALM", "kuke/create/blueprint/realm", "default")
	KUKE_CREATE_BLUEPRINT_SPACE  = DefineKV("KUKE_CREATE_BLUEPRINT_SPACE", "kuke/create/blueprint/space", "default")
	KUKE_CREATE_BLUEPRINT_STACK  = DefineKV("KUKE_CREATE_BLUEPRINT_STACK", "kuke/create/blueprint/stack", "default")

	KUKE_CREATE_SECRET_NAME  = DefineKV("KUKE_CREATE_SECRET_NAME", "kuke/create/secret/name")
	KUKE_CREATE_SECRET_REALM = DefineKV("KUKE_CREATE_SECRET_REALM", "kuke/create/secret/realm", "default")
	KUKE_CREATE_SECRET_SPACE = DefineKV("KUKE_CREATE_SECRET_SPACE", "kuke/create/secret/space")
	KUKE_CREATE_SECRET_STACK = DefineKV("KUKE_CREATE_SECRET_STACK", "kuke/create/secret/stack")

	KUKE_CREATE_VOLUME_NAME  = DefineKV("KUKE_CREATE_VOLUME_NAME", "kuke/create/volume/name")
	KUKE_CREATE_VOLUME_REALM = DefineKV("KUKE_CREATE_VOLUME_REALM", "kuke/create/volume/realm", "default")
	KUKE_CREATE_VOLUME_SPACE = DefineKV("KUKE_CREATE_VOLUME_SPACE", "kuke/create/volume/space")
	KUKE_CREATE_VOLUME_STACK = DefineKV("KUKE_CREATE_VOLUME_STACK", "kuke/create/volume/stack")

	// Get command variables
	KUKE_GET_REALM_NAME      = DefineKV("KUKE_GET_REALM_NAME", "kuke/get/realm/name")
	KUKE_GET_SPACE_NAME      = DefineKV("KUKE_GET_SPACE_NAME", "kuke/get/space/name")
	KUKE_GET_SPACE_REALM     = DefineKV("KUKE_GET_SPACE_REALM", "kuke/get/space/realm", "default")
	KUKE_GET_STACK_NAME      = DefineKV("KUKE_GET_STACK_NAME", "kuke/get/stack/name")
	KUKE_GET_STACK_REALM     = DefineKV("KUKE_GET_STACK_REALM", "kuke/get/stack/realm", "default")
	KUKE_GET_STACK_SPACE     = DefineKV("KUKE_GET_STACK_SPACE", "kuke/get/stack/space", "default")
	KUKE_GET_CELL_NAME       = DefineKV("KUKE_GET_CELL_NAME", "kuke/get/cell/name")
	KUKE_GET_CELL_REALM      = DefineKV("KUKE_GET_CELL_REALM", "kuke/get/cell/realm", "default")
	KUKE_GET_CELL_SPACE      = DefineKV("KUKE_GET_CELL_SPACE", "kuke/get/cell/space", "default")
	KUKE_GET_CELL_STACK      = DefineKV("KUKE_GET_CELL_STACK", "kuke/get/cell/stack", "default")
	KUKE_GET_CONTAINER_NAME  = DefineKV("KUKE_GET_CONTAINER_NAME", "kuke/get/container/name")
	KUKE_GET_CONTAINER_REALM = DefineKV("KUKE_GET_CONTAINER_REALM", "kuke/get/container/realm", "default")
	KUKE_GET_CONTAINER_SPACE = DefineKV("KUKE_GET_CONTAINER_SPACE", "kuke/get/container/space", "default")
	KUKE_GET_CONTAINER_STACK = DefineKV("KUKE_GET_CONTAINER_STACK", "kuke/get/container/stack", "default")
	KUKE_GET_CONTAINER_CELL  = DefineKV("KUKE_GET_CONTAINER_CELL", "kuke/get/container/cell")
	KUKE_GET_SECRET_NAME     = DefineKV("KUKE_GET_SECRET_NAME", "kuke/get/secret/name")
	KUKE_GET_SECRET_REALM    = DefineKV("KUKE_GET_SECRET_REALM", "kuke/get/secret/realm", "default")
	KUKE_GET_SECRET_SPACE    = DefineKV("KUKE_GET_SECRET_SPACE", "kuke/get/secret/space")
	KUKE_GET_SECRET_STACK    = DefineKV("KUKE_GET_SECRET_STACK", "kuke/get/secret/stack")
	KUKE_GET_SECRET_CELL     = DefineKV("KUKE_GET_SECRET_CELL", "kuke/get/secret/cell")
	KUKE_GET_BLUEPRINT_NAME  = DefineKV("KUKE_GET_BLUEPRINT_NAME", "kuke/get/blueprint/name")
	KUKE_GET_BLUEPRINT_REALM = DefineKV("KUKE_GET_BLUEPRINT_REALM", "kuke/get/blueprint/realm", "default")
	KUKE_GET_BLUEPRINT_SPACE = DefineKV("KUKE_GET_BLUEPRINT_SPACE", "kuke/get/blueprint/space", "default")
	KUKE_GET_BLUEPRINT_STACK = DefineKV("KUKE_GET_BLUEPRINT_STACK", "kuke/get/blueprint/stack", "default")
	KUKE_GET_VOLUME_NAME     = DefineKV("KUKE_GET_VOLUME_NAME", "kuke/get/volume/name")
	KUKE_GET_VOLUME_REALM    = DefineKV("KUKE_GET_VOLUME_REALM", "kuke/get/volume/realm", "default")
	KUKE_GET_VOLUME_SPACE    = DefineKV("KUKE_GET_VOLUME_SPACE", "kuke/get/volume/space")
	KUKE_GET_VOLUME_STACK    = DefineKV("KUKE_GET_VOLUME_STACK", "kuke/get/volume/stack")
	KUKE_GET_CONFIG_NAME     = DefineKV("KUKE_GET_CONFIG_NAME", "kuke/get/config/name")
	KUKE_GET_CONFIG_REALM    = DefineKV("KUKE_GET_CONFIG_REALM", "kuke/get/config/realm", "default")
	KUKE_GET_CONFIG_SPACE    = DefineKV("KUKE_GET_CONFIG_SPACE", "kuke/get/config/space", "default")
	KUKE_GET_CONFIG_STACK    = DefineKV("KUKE_GET_CONFIG_STACK", "kuke/get/config/stack", "default")
	KUKE_GET_OUTPUT          = DefineKV("KUKE_GET_OUTPUT", "kuke/get/output")

	// Delete command variables
	KUKE_DELETE_SPACE_REALM     = DefineKV("KUKE_DELETE_SPACE_REALM", "kuke/delete/space/realm", "default")
	KUKE_DELETE_STACK_REALM     = DefineKV("KUKE_DELETE_STACK_REALM", "kuke/delete/stack/realm", "default")
	KUKE_DELETE_STACK_SPACE     = DefineKV("KUKE_DELETE_STACK_SPACE", "kuke/delete/stack/space", "default")
	KUKE_DELETE_CELL_REALM      = DefineKV("KUKE_DELETE_CELL_REALM", "kuke/delete/cell/realm", "default")
	KUKE_DELETE_CELL_SPACE      = DefineKV("KUKE_DELETE_CELL_SPACE", "kuke/delete/cell/space", "default")
	KUKE_DELETE_CELL_STACK      = DefineKV("KUKE_DELETE_CELL_STACK", "kuke/delete/cell/stack", "default")
	KUKE_DELETE_SECRET_REALM    = DefineKV("KUKE_DELETE_SECRET_REALM", "kuke/delete/secret/realm", "default")
	KUKE_DELETE_SECRET_SPACE    = DefineKV("KUKE_DELETE_SECRET_SPACE", "kuke/delete/secret/space")
	KUKE_DELETE_SECRET_STACK    = DefineKV("KUKE_DELETE_SECRET_STACK", "kuke/delete/secret/stack")
	KUKE_DELETE_SECRET_CELL     = DefineKV("KUKE_DELETE_SECRET_CELL", "kuke/delete/secret/cell")
	KUKE_DELETE_BLUEPRINT_REALM = DefineKV("KUKE_DELETE_BLUEPRINT_REALM", "kuke/delete/blueprint/realm", "default")
	KUKE_DELETE_BLUEPRINT_SPACE = DefineKV("KUKE_DELETE_BLUEPRINT_SPACE", "kuke/delete/blueprint/space")
	KUKE_DELETE_BLUEPRINT_STACK = DefineKV("KUKE_DELETE_BLUEPRINT_STACK", "kuke/delete/blueprint/stack")
	KUKE_DELETE_VOLUME_REALM    = DefineKV("KUKE_DELETE_VOLUME_REALM", "kuke/delete/volume/realm", "default")
	KUKE_DELETE_VOLUME_SPACE    = DefineKV("KUKE_DELETE_VOLUME_SPACE", "kuke/delete/volume/space")
	KUKE_DELETE_VOLUME_STACK    = DefineKV("KUKE_DELETE_VOLUME_STACK", "kuke/delete/volume/stack")
	KUKE_DELETE_CONFIG_REALM    = DefineKV("KUKE_DELETE_CONFIG_REALM", "kuke/delete/config/realm", "default")
	KUKE_DELETE_CONFIG_SPACE    = DefineKV("KUKE_DELETE_CONFIG_SPACE", "kuke/delete/config/space")
	KUKE_DELETE_CONFIG_STACK    = DefineKV("KUKE_DELETE_CONFIG_STACK", "kuke/delete/config/stack")
	KUKE_DELETE_FORCE           = DefineKV("KUKE_DELETE_FORCE", "kuke/delete/force")
	KUKE_DELETE_CASCADE         = DefineKV("KUKE_DELETE_CASCADE", "kuke/delete/cascade")

	// Purge command variables
	KUKE_PURGE_SPACE_REALM = DefineKV("KUKE_PURGE_SPACE_REALM", "kuke/purge/space/realm", "default")
	KUKE_PURGE_STACK_REALM = DefineKV("KUKE_PURGE_STACK_REALM", "kuke/purge/stack/realm", "default")
	KUKE_PURGE_STACK_SPACE = DefineKV("KUKE_PURGE_STACK_SPACE", "kuke/purge/stack/space", "default")
	KUKE_PURGE_CELL_REALM  = DefineKV("KUKE_PURGE_CELL_REALM", "kuke/purge/cell/realm", "default")
	KUKE_PURGE_CELL_SPACE  = DefineKV("KUKE_PURGE_CELL_SPACE", "kuke/purge/cell/space", "default")
	KUKE_PURGE_CELL_STACK  = DefineKV("KUKE_PURGE_CELL_STACK", "kuke/purge/cell/stack", "default")
	KUKE_PURGE_FORCE       = DefineKV("KUKE_PURGE_FORCE", "kuke/purge/force")
	KUKE_PURGE_CASCADE     = DefineKV("KUKE_PURGE_CASCADE", "kuke/purge/cascade")

	// Start command variables
	KUKE_START_CELL_REALM = DefineKV("KUKE_START_CELL_REALM", "kuke/start/cell/realm", "default")
	KUKE_START_CELL_SPACE = DefineKV("KUKE_START_CELL_SPACE", "kuke/start/cell/space", "default")
	KUKE_START_CELL_STACK = DefineKV("KUKE_START_CELL_STACK", "kuke/start/cell/stack", "default")

	// KUKE_HOLD_CELL_REALM, _SPACE and _STACK, and their KUKE_UNHOLD_CELL_ twins,
	// scope `kuke hold` and `kuke unhold` (issue #2003).
	KUKE_HOLD_CELL_REALM   = DefineKV("KUKE_HOLD_CELL_REALM", "kuke/hold/cell/realm", "default")
	KUKE_HOLD_CELL_SPACE   = DefineKV("KUKE_HOLD_CELL_SPACE", "kuke/hold/cell/space", "default")
	KUKE_HOLD_CELL_STACK   = DefineKV("KUKE_HOLD_CELL_STACK", "kuke/hold/cell/stack", "default")
	KUKE_UNHOLD_CELL_REALM = DefineKV("KUKE_UNHOLD_CELL_REALM", "kuke/unhold/cell/realm", "default")
	KUKE_UNHOLD_CELL_SPACE = DefineKV("KUKE_UNHOLD_CELL_SPACE", "kuke/unhold/cell/space", "default")
	KUKE_UNHOLD_CELL_STACK = DefineKV("KUKE_UNHOLD_CELL_STACK", "kuke/unhold/cell/stack", "default")

	// Run command variables.

	KUKE_RUN_FILE           = DefineKV("KUKE_RUN_FILE", "kuke/run/file")
	KUKE_RUN_OUTPUT         = DefineKV("KUKE_RUN_OUTPUT", "kuke/run/output")
	KUKE_RUN_REALM          = DefineKV("KUKE_RUN_REALM", "kuke/run/realm", "default")
	KUKE_RUN_SPACE          = DefineKV("KUKE_RUN_SPACE", "kuke/run/space", "default")
	KUKE_RUN_STACK          = DefineKV("KUKE_RUN_STACK", "kuke/run/stack", "default")
	KUKE_RUN_DETACH         = DefineKV("KUKE_RUN_DETACH", "kuke/run/detach")
	KUKE_RUN_CONTAINER      = DefineKV("KUKE_RUN_CONTAINER", "kuke/run/container")
	KUKE_RUN_RM             = DefineKV("KUKE_RUN_RM", "kuke/run/rm")
	KUKE_RUN_NAME           = DefineKV("KUKE_RUN_NAME", "kuke/run/name")
	KUKE_RUN_REQUIRE_SYNCED = DefineKV("KUKE_RUN_REQUIRE_SYNCED", "kuke/run/require-synced")
	// KUKE_RUN_IMAGE is the env-var twin of `kuke run --image <ref>`
	// (epic:first-run): the imperative single-image cell source that
	// synthesizes a one-container cell from a bare image ref.
	KUKE_RUN_IMAGE = DefineKV("KUKE_RUN_IMAGE", "kuke/run/image")
	// KUKE_RUN_COMMAND is the env-var twin of `kuke run --command`: overrides
	// the entrypoint of the container synthesized by --image (default
	// cell.ImageDefaultCommand).
	KUKE_RUN_COMMAND = DefineKV("KUKE_RUN_COMMAND", "kuke/run/command")

	// Attach command variables
	KUKE_ATTACH_REALM     = DefineKV("KUKE_ATTACH_REALM", "kuke/attach/realm", "default")
	KUKE_ATTACH_SPACE     = DefineKV("KUKE_ATTACH_SPACE", "kuke/attach/space", "default")
	KUKE_ATTACH_STACK     = DefineKV("KUKE_ATTACH_STACK", "kuke/attach/stack", "default")
	KUKE_ATTACH_CONTAINER = DefineKV("KUKE_ATTACH_CONTAINER", "kuke/attach/container")
	// KUKE_ATTACH_SCREENS turns the attach screens of `kuke attach` and `kuke
	// run` on or off (on | off; issue #1786). ClientConfiguration
	// spec.attach.screens; `--no-screens` turns them off for one command.
	KUKE_ATTACH_SCREENS = DefineKV("KUKE_ATTACH_SCREENS", "kuke/attach/screens", "on")
	// KUKE_ATTACH_SKIP_BOOT_SCREEN waits on the starting screen until a
	// container's setup is done instead of showing kuketty's boot screen
	// (issue #1786). ClientConfiguration spec.attach.skipBootScreen.
	KUKE_ATTACH_SKIP_BOOT_SCREEN = DefineKV(
		"KUKE_ATTACH_SKIP_BOOT_SCREEN", "kuke/attach/skip-boot-screen", "false",
	)
	// KUKE_ATTACH_OVERLAYS turns kuketty's system notices on or off for the
	// sessions `kuke attach` and `kuke run` open (on | off; issue #1787).
	// ClientConfiguration spec.attach.overlays. With off, the terminal sends
	// this client no overlay bytes.
	KUKE_ATTACH_OVERLAYS = DefineKV("KUKE_ATTACH_OVERLAYS", "kuke/attach/overlays", "on")

	// Exec command variables.

	KUKE_EXEC_REALM     = DefineKV("KUKE_EXEC_REALM", "kuke/exec/realm", "default")
	KUKE_EXEC_SPACE     = DefineKV("KUKE_EXEC_SPACE", "kuke/exec/space", "default")
	KUKE_EXEC_STACK     = DefineKV("KUKE_EXEC_STACK", "kuke/exec/stack", "default")
	KUKE_EXEC_CONTAINER = DefineKV("KUKE_EXEC_CONTAINER", "kuke/exec/container")

	// Log command variables.

	KUKE_LOG_REALM      = DefineKV("KUKE_LOG_REALM", "kuke/log/realm", "default")
	KUKE_LOG_SPACE      = DefineKV("KUKE_LOG_SPACE", "kuke/log/space", "default")
	KUKE_LOG_STACK      = DefineKV("KUKE_LOG_STACK", "kuke/log/stack", "default")
	KUKE_LOG_CONTAINER  = DefineKV("KUKE_LOG_CONTAINER", "kuke/log/container")
	KUKE_LOG_FOLLOW     = DefineKV("KUKE_LOG_FOLLOW", "kuke/log/follow", "false")
	KUKE_LOG_SUPERVISOR = DefineKV("KUKE_LOG_SUPERVISOR", "kuke/log/supervisor", "false")

	// Screenshot command variables.

	KUKE_SCREENSHOT_REALM     = DefineKV("KUKE_SCREENSHOT_REALM", "kuke/screenshot/realm", "default")
	KUKE_SCREENSHOT_SPACE     = DefineKV("KUKE_SCREENSHOT_SPACE", "kuke/screenshot/space", "default")
	KUKE_SCREENSHOT_STACK     = DefineKV("KUKE_SCREENSHOT_STACK", "kuke/screenshot/stack", "default")
	KUKE_SCREENSHOT_CONTAINER = DefineKV("KUKE_SCREENSHOT_CONTAINER", "kuke/screenshot/container")
	KUKE_SCREENSHOT_OUTPUT    = DefineKV("KUKE_SCREENSHOT_OUTPUT", "kuke/screenshot/output", "text")

	// Write command variables.

	KUKE_WRITE_REALM     = DefineKV("KUKE_WRITE_REALM", "kuke/write/realm", "default")
	KUKE_WRITE_SPACE     = DefineKV("KUKE_WRITE_SPACE", "kuke/write/space", "default")
	KUKE_WRITE_STACK     = DefineKV("KUKE_WRITE_STACK", "kuke/write/stack", "default")
	KUKE_WRITE_CONTAINER = DefineKV("KUKE_WRITE_CONTAINER", "kuke/write/container")
	KUKE_WRITE_RAW       = DefineKV("KUKE_WRITE_RAW", "kuke/write/raw", "false")

	// Restart command variables
	KUKE_RESTART_CELL_REALM = DefineKV("KUKE_RESTART_CELL_REALM", "kuke/restart/cell/realm", "default")
	KUKE_RESTART_CELL_SPACE = DefineKV("KUKE_RESTART_CELL_SPACE", "kuke/restart/cell/space", "default")
	KUKE_RESTART_CELL_STACK = DefineKV("KUKE_RESTART_CELL_STACK", "kuke/restart/cell/stack", "default")

	// Stop command variables
	KUKE_STOP_CELL_REALM = DefineKV("KUKE_STOP_CELL_REALM", "kuke/stop/cell/realm", "default")
	KUKE_STOP_CELL_SPACE = DefineKV("KUKE_STOP_CELL_SPACE", "kuke/stop/cell/space", "default")
	KUKE_STOP_CELL_STACK = DefineKV("KUKE_STOP_CELL_STACK", "kuke/stop/cell/stack", "default")

	KUKE_UNINSTALL_YES = DefineKV("KUKE_UNINSTALL_YES", "kuke/uninstall/yes", "false")

	// Kill command variables
	KUKE_KILL_CELL_REALM = DefineKV("KUKE_KILL_CELL_REALM", "kuke/kill/cell/realm", "default")
	KUKE_KILL_CELL_SPACE = DefineKV("KUKE_KILL_CELL_SPACE", "kuke/kill/cell/space", "default")
	KUKE_KILL_CELL_STACK = DefineKV("KUKE_KILL_CELL_STACK", "kuke/kill/cell/stack", "default")

	KUKE_DAEMON_STOP_TIMEOUT       = DefineKV("KUKE_DAEMON_STOP_TIMEOUT", "kuke/daemon/stop/timeout", "10s")
	KUKE_DAEMON_RESTART_TIMEOUT    = DefineKV("KUKE_DAEMON_RESTART_TIMEOUT", "kuke/daemon/restart/timeout", "10s")
	KUKE_DAEMON_RESET_TIMEOUT      = DefineKV("KUKE_DAEMON_RESET_TIMEOUT", "kuke/daemon/reset/timeout", "10s")
	KUKE_DAEMON_RESET_PURGE_SYSTEM = DefineKV(
		"KUKE_DAEMON_RESET_PURGE_SYSTEM", "kuke/daemon/reset/purgeSystem", "false",
	)
	KUKE_DAEMON_LOGS_FOLLOW            = DefineKV("KUKE_DAEMON_LOGS_FOLLOW", "kuke/daemon/logs/follow", "false")
	KUKE_DAEMON_RECREATE_TIMEOUT       = DefineKV("KUKE_DAEMON_RECREATE_TIMEOUT", "kuke/daemon/recreate/timeout", "10s")
	KUKE_DAEMON_RECREATE_KUKEOND_IMAGE = DefineKV(
		"KUKE_DAEMON_RECREATE_KUKEOND_IMAGE",
		"kuke/daemon/recreate/kukeondImage",
		"",
	)
)
