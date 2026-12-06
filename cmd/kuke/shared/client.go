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
	"io"
	"log/slog"

	"github.com/eminwux/kukeon/cmd/config"
	"github.com/eminwux/kukeon/internal/client/local"
	"github.com/eminwux/kukeon/internal/controller"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// MockControllerKey injects a test double through the command context. Most
// commands read a kukeonv1.Client under it (see ResolveClient); a few read a
// narrower client interface of their own, or a controller.Controller, through
// MockClient. Every `kuke` command shares this one key, so a test sets it the
// same way whichever command it drives.
type MockControllerKey struct{}

// ClientMode says which client ResolveClient builds when no test double is
// injected.
type ClientMode int

const (
	// DaemonOnly always dials kukeond (DaemonClientFromCmd): the workload
	// verbs, which have no in-process path.
	DaemonOnly ClientMode = iota
	// Promotable dials kukeond, or runs the controller in process when
	// `--no-daemon`, KUKEON_NO_DAEMON or an explicit `--run-path` asks for it
	// (ClientFromCmd).
	Promotable
)

// MockClient returns the value a test injected under MockControllerKey when it
// has type T.
func MockClient[T any](cmd *cobra.Command) (T, bool) {
	mock, ok := cmd.Context().Value(MockControllerKey{}).(T)
	return mock, ok
}

// ResolveClient returns the kukeonv1.Client a command talks to: the one a test
// injected under MockControllerKey, else the client mode selects. The caller
// owns the returned Client and must Close it.
func ResolveClient(cmd *cobra.Command, mode ClientMode) (kukeonv1.Client, error) {
	if mock, ok := MockClient[kukeonv1.Client](cmd); ok {
		return mock, nil
	}
	if mode == Promotable {
		return ClientFromCmd(cmd)
	}
	return DaemonClientFromCmd(cmd)
}

// LocalClient returns an in-process client over the controller at
// --run-path and --containerd-socket, for the commands that run the
// controller in process by design and never dial kukeond: `kuke image`,
// `kuke get image` and the `kuke daemon` verbs. opts carries any other
// controller option; its RunPath and ContainerdSocket are overwritten. The
// client is concrete because the image verbs also call the image methods
// kukeonv1.Client leaves out. A nil
// logger falls back to the command's, else to a discard logger, so tests that
// do not seed one can still build the command.
func LocalClient(cmd *cobra.Command, logger *slog.Logger, opts controller.Options) *local.Client {
	if logger == nil {
		var err error
		if logger, err = LoggerFromCmd(cmd); err != nil {
			logger = slog.New(slog.NewTextHandler(io.Discard, nil))
		}
	}
	opts.RunPath = viper.GetString(config.KUKEON_ROOT_RUN_PATH.ViperKey)
	opts.ContainerdSocket = viper.GetString(config.KUKEON_ROOT_CONTAINERD_SOCKET.ViperKey)
	return local.New(cmd.Context(), logger, opts)
}
