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

package shared

import (
	"fmt"
	"log/slog"

	"github.com/eminwux/kukeon/cmd/config"
	"github.com/eminwux/kukeon/cmd/types"
	"github.com/eminwux/kukeon/internal/client/local"
	"github.com/eminwux/kukeon/internal/controller"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// LoggerFromCmd extracts the slog logger from the Cobra command context.
func LoggerFromCmd(cmd *cobra.Command) (*slog.Logger, error) {
	logger, ok := cmd.Context().Value(types.CtxLogger).(*slog.Logger)
	if !ok || logger == nil {
		return nil, errdefs.ErrLoggerNotFound
	}
	return logger, nil
}

// ClientFromCmd returns a kukeonv1.Client selected by the
// `kukeon/noDaemon` viper key, which is fed (in precedence order) by:
//   - `--no-daemon` on the commands that still expose it: `init`,
//     `uninstall`, `purge`, and every `get <kind>` (see #222; the get
//     kinds were retained per a user override on the original AC).
//   - `KUKEON_NO_DAEMON=true` env var.
//   - `applyRunPathImpliesNoDaemon`, which sets the key when `--run-path`
//     is explicit and `--no-daemon` was not.
//
// True → in-process Client backed by a fresh controller.Exec (requires
// privileges). False → JSON-RPC Client dialing KUKEON_HOST (unix:///...
// today). The caller owns the returned Client and must Close it.
//
// Workload commands (apply, create *, run, attach, delete *, kill *) no
// longer route through here — #566 routed them through DaemonClientFromCmd
// so the in-process branch is unreachable from the workload CLI surface.
// Surviving callers: log, refresh, start, stop, doctor/cgroups (in-process
// reachable only via the `--run-path` promotion since they don't expose
// `--no-daemon`), plus get *, purge *, init, uninstall (in-process
// reachable via either the explicit `--no-daemon` flag or the promotion).
func ClientFromCmd(cmd *cobra.Command) (kukeonv1.Client, error) {
	if viper.GetBool(config.KUKEON_ROOT_NO_DAEMON.ViperKey) {
		logger, err := LoggerFromCmd(cmd)
		if err != nil {
			return nil, err
		}
		return local.New(cmd.Context(), logger, controller.Options{
			RunPath:          viper.GetString(config.KUKEON_ROOT_RUN_PATH.ViperKey),
			ContainerdSocket: viper.GetString(config.KUKEON_ROOT_CONTAINERD_SOCKET.ViperKey),
		}), nil
	}

	return dialDaemon(cmd)
}

// DaemonClientFromCmd returns a kukeonv1.Client that always dials kukeond
// (RPC only — never the in-process branch). #566 phase 3 routes every
// workload command (apply, create *, run, attach, delete *, kill *)
// through here so the user-facing CLI surface for those verbs has no
// in-process escape hatch even when `--run-path` (which would otherwise
// promote `KUKEON_NO_DAEMON=true` via applyRunPathImpliesNoDaemon) is set.
// The promotion still fires for the surviving ClientFromCmd callers
// enumerated above; for the workload commands it is now a no-op because
// this helper ignores the `kukeon/noDaemon` viper key.
//
// The caller owns the returned Client and must Close it.
func DaemonClientFromCmd(cmd *cobra.Command) (kukeonv1.Client, error) {
	warnIgnoredRunPath(cmd)
	return dialDaemon(cmd)
}

// RunPathUsedAnnotation marks a command that reads --run-path itself as well
// as dialing kukeond (kuke update's local image client, the in-process
// fallback of kuke daemon logs), so DaemonClientFromCmd does not warn that the
// flag is ignored.
const RunPathUsedAnnotation = "kukeon.io/run-path-used"

// runPathWarnedAnnotation marks, on the root command, that the ignored
// --run-path warning was printed, so a command that dials more than once
// warns once.
const runPathWarnedAnnotation = "kukeon.io/run-path-warned"

// warnIgnoredRunPath prints a warning on stderr when --run-path was passed on
// the command line to a daemon-only verb. The verb acts on the daemon at
// --host whatever --run-path says (docs/site/cli/commands.md), so without the
// warning `kuke delete cell x --run-path X` silently acts on the default
// daemon's state while `kuke get cells --run-path X` reads X. A warning, not
// a refusal, keeps the documented behaviour.
func warnIgnoredRunPath(cmd *cobra.Command) {
	flag := cmd.Flag("run-path")
	if flag == nil || !flag.Changed || cmd.Annotations[RunPathUsedAnnotation] != "" {
		return
	}
	root := cmd.Root()
	if root.Annotations[runPathWarnedAnnotation] != "" {
		return
	}
	if root.Annotations == nil {
		root.Annotations = map[string]string{}
	}
	root.Annotations[runPathWarnedAnnotation] = "true"
	host := viper.GetString(config.KUKEON_ROOT_HOST.ViperKey)
	if host == "" {
		host = config.KUKEON_ROOT_HOST.Default
	}
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(),
		"warning: --run-path is ignored: %s always acts through kukeond at %s; use --host to pick the daemon\n",
		cmd.CommandPath(), host)
}

// dialDaemon resolves the configured kukeond endpoint (KUKEON_HOST, with
// fallback to the default) and dials it. Shared by ClientFromCmd's RPC
// branch and DaemonClientFromCmd.
func dialDaemon(cmd *cobra.Command) (kukeonv1.Client, error) {
	host := viper.GetString(config.KUKEON_ROOT_HOST.ViperKey)
	if host == "" {
		host = config.KUKEON_ROOT_HOST.Default
	}
	return kukeonv1.Dial(cmd.Context(), host)
}
