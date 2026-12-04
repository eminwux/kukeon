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

// Package recreate implements `kuke daemon recreate`, a composed verb that
// tears down the kukeond cell and re-provisions it using the same cell-creation
// path `kuke init` exercises. It composes the reset tear-down (stop + delete +
// clear socket/pid) and the init cell-provisioning into one step for the
// dev-loop: `kuke daemon recreate --kukeond-image <ref>` replaces the manual
// `kuke daemon reset && kuke build && kuke init` sequence.
//
// The image is pulled into the kuke-system realm when it is not already there,
// before anything is stopped: a ref that cannot be pulled fails the verb with
// the running daemon untouched (issue #1638). kukeon.internal/... refs are
// never pulled; they must already be built into the realm with `kuke build`.
// The staged kukepause and kuke client under <RunPath>/bin are refreshed right
// before the cell is re-provisioned, so an upgraded kukepause reaches the host
// and team cells' `kuke-binary` mount source exists and tracks the installed
// kuke (issue #1647).
package recreate

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/eminwux/kukeon/cmd/config"
	"github.com/eminwux/kukeon/cmd/kuke/internal/lifecycle"
	kukshared "github.com/eminwux/kukeon/cmd/kuke/shared"
	"github.com/eminwux/kukeon/cmd/types"
	"github.com/eminwux/kukeon/internal/client/local"
	"github.com/eminwux/kukeon/internal/consts"
	"github.com/eminwux/kukeon/internal/controller"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/sysuser"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// MockSocketDirKey overrides the directory containing kukeond.{sock,pid}.
// Tests use this to point the cleanup step at a tmpdir; production reads the
// path from KUKEOND_SOCKET viper config.
type MockSocketDirKey struct{}

// MockProvisionKukeondCellKey injects a stub for the provisioning phase so
// unit tests can verify the teardown phase without a real containerd socket.
// Production always calls ProvisionKukeondCell on the controller.
type MockProvisionKukeondCellKey struct{}

// MockPullImageKey injects a stub for the pre-teardown image pull so unit
// tests can drive the recreate flow without containerd. The stub receives
// the resolved image ref. Production pulls the ref into the kuke-system realm
// through the in-process client.
type MockPullImageKey struct{}

// MockStageKukepauseKey injects a stub for the kukepause restage step so unit
// tests need neither a kukepause binary nor root. Production copies
// kukepause into <RunPath>/bin and re-asserts root:kukeon 0o750 on it.
type MockStageKukepauseKey struct{}

// MockStageKukeClientKey injects a stub for the kuke client restage step so
// unit tests need neither root nor a kukeon group. Production copies the
// running kuke into <RunPath>/bin/client, writes the kuke-shim beside it, and
// re-asserts root:kukeon 0o755 on all three paths.
type MockStageKukeClientKey struct{}

// MockWaitForReadyKey injects a stub for the wait-for-ready step so unit
// tests can verify the teardown phase without a real listening socket.
type MockWaitForReadyKey struct{}

// MockApplySocketOwnershipKey injects a stub for the post-ready socket
// chown/chmod step so unit tests can drive the recreate flow without root or
// a real kukeon group. Production resolves the kukeon GID and applies
// root:kukeon 0o660 to the socket.
type MockApplySocketOwnershipKey struct{}

// resolveProvisionKukeondCell picks the provisioning implementation. Tests
// inject a stub via MockProvisionKukeondCellKey; production builds a real
// controller and delegates to ProvisionKukeondCell.
func resolveProvisionKukeondCell(
	cmd *cobra.Command,
	logger *slog.Logger,
	image, serverConfigPath string,
) error {
	if stub, ok := cmd.Context().Value(MockProvisionKukeondCellKey{}).(func() error); ok && stub != nil {
		return stub()
	}

	runPath := resolveRunPath()
	socketPath := viper.GetString(config.KUKEOND_SOCKET.ViperKey)
	if socketPath == "" {
		socketPath = config.KUKEOND_SOCKET.Default
	}
	containerdSocket := viper.GetString(config.KUKEON_ROOT_CONTAINERD_SOCKET.ViperKey)

	// Pass the kukeon group GID so the provisioned daemon binds the socket
	// 0o660 and chowns it to root:kukeon, matching `kuke init`. The host is
	// already initialized at this point (runRecreate rejects an uninitialized
	// host before reaching here), so the group exists. The post-ready
	// resolveApplySocketOwnership step re-asserts this on the host, since the
	// daemon resets socket ownership on every restart.
	gid, err := lifecycle.LookupKukeonGID()
	if err != nil {
		return fmt.Errorf("resolve kukeon group gid: %w", err)
	}

	ctrl := controller.NewControllerExec(cmd.Context(), logger, controller.Options{
		RunPath:              runPath,
		ContainerdSocket:     containerdSocket,
		KukeondSocket:        socketPath,
		KukeondImage:         image,
		KukeondSocketGID:     gid,
		KukeondConfiguration: serverConfigPath,
		DNS:                  config.ServerDNS(),
	})
	defer ctrl.Close()

	_, err = ctrl.ProvisionKukeondCell()
	return err
}

// resolvePullImage pulls image into the kuke-system realm unless it is
// already there. Tests inject a stub via MockPullImageKey.
func resolvePullImage(cmd *cobra.Command, logger *slog.Logger, image string) error {
	if stub, ok := cmd.Context().Value(MockPullImageKey{}).(func(string) error); ok && stub != nil {
		return stub(image)
	}
	client := local.New(cmd.Context(), logger, controller.Options{
		RunPath:          resolveRunPath(),
		ContainerdSocket: viper.GetString(config.KUKEON_ROOT_CONTAINERD_SOCKET.ViperKey),
	})
	defer func() { _ = client.Close() }()
	return client.PullImage(cmd.Context(), consts.KukeSystemRealmName, image)
}

// resolveStageKukepause refreshes the staged kukepause under <RunPath>/bin.
// Tests inject a stub via MockStageKukepauseKey. Production mirrors
// `kuke init`: copy, then root:kukeon 0o750 so later root containers can exec
// it.
func resolveStageKukepause(cmd *cobra.Command) error {
	if stub, ok := cmd.Context().Value(MockStageKukepauseKey{}).(func() error); ok && stub != nil {
		return stub()
	}
	path, err := lifecycle.StageKukepause(resolveRunPath())
	if err != nil {
		return err
	}
	gid, err := lifecycle.LookupKukeonGID()
	if err != nil {
		return fmt.Errorf("resolve kukeon group gid: %w", err)
	}
	if err = sysuser.ChownAndChmod(path, 0, gid, lifecycle.KukepauseStagedMode); err != nil {
		return fmt.Errorf("restore kukepause exec bit %q: %w", path, err)
	}
	cmd.Printf("kukepause staged: %s\n", path)
	return nil
}

// resolveStageKukeClient stages the running kuke for team cells' `kuke-binary`
// directory mount. Tests inject a stub via MockStageKukeClientKey. Production
// mirrors `kuke init`: stage, then root:kukeon 0o755 on the dir, binary and
// shim. The installer's live-host upgrade and `kuke update` skip `kuke init`
// and run recreate with the newly installed kuke, so this is the only step
// that creates the mount source on a host initialized before it existed, and
// that refreshes the in-cell client after an upgrade (issue #1647).
func resolveStageKukeClient(cmd *cobra.Command) error {
	if stub, ok := cmd.Context().Value(MockStageKukeClientKey{}).(func() error); ok && stub != nil {
		return stub()
	}
	paths, err := lifecycle.StageKukeClient(resolveRunPath())
	if err != nil {
		return err
	}
	gid, err := lifecycle.LookupKukeonGID()
	if err != nil {
		return fmt.Errorf("resolve kukeon group gid: %w", err)
	}
	for _, path := range []string{paths.Dir, paths.Binary, paths.Shim} {
		if err = sysuser.ChownAndChmod(path, 0, gid, lifecycle.KukeClientStagedMode); err != nil {
			return fmt.Errorf("restore kuke client mode %q: %w", path, err)
		}
	}
	cmd.Printf("kuke client staged: %s\n", paths.Binary)
	return nil
}

func resolveRunPath() string {
	runPath := viper.GetString(config.KUKEON_ROOT_RUN_PATH.ViperKey)
	if runPath == "" {
		runPath = config.DefaultRunPath()
	}
	return runPath
}

// resolveWaitForReady picks the wait-for-ready implementation. Tests inject a
// stub via MockWaitForReadyKey; production dials the socket and pings.
func resolveWaitForReady(cmd *cobra.Command, socketPath string) error {
	if stub, ok := cmd.Context().Value(MockWaitForReadyKey{}).(func() error); ok && stub != nil {
		return stub()
	}
	return lifecycle.WaitForKukeondReady(cmd.Context(), socketPath, lifecycle.KukeondReadyTimeout)
}

// resolveApplySocketOwnership picks the post-ready socket-ownership step. Tests
// inject a stub via MockApplySocketOwnershipKey (the production implementation
// chowns to uid 0, which only root may do, and needs the kukeon group a CI box
// lacks); production resolves the kukeon GID and re-asserts root:kukeon 0o660
// on the socket the daemon just bound — mirroring `kuke init` so a non-root
// kukeon-group member can dial it without sudo.
func resolveApplySocketOwnership(cmd *cobra.Command, socketPath string) error {
	if stub, ok := cmd.Context().Value(MockApplySocketOwnershipKey{}).(func() error); ok && stub != nil {
		return stub()
	}
	gid, err := lifecycle.LookupKukeonGID()
	if err != nil {
		return err
	}
	return sysuser.ChownAndChmod(socketPath, 0, gid, consts.KukeonSocketMode)
}

// NewRecreateCmd builds the `kuke daemon recreate` cobra command.
func NewRecreateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "recreate",
		Short: "Recreate the kukeond daemon cell (tear down, re-provision, start)",
		Long: "Compose `kuke daemon reset` and `kuke init`'s kukeond cell provisioning " +
			"into a single verb.\n\n" +
			"Tears down the existing kukeond cell (stop, delete, clear socket+pid) " +
			"and re-provisions it from scratch using the specified --kukeond-image. " +
			"The cell-creation path is shared with `kuke init`, so the two cannot drift.\n\n" +
			"Requires --kukeond-image and errors with ErrHostNotInitialized when the " +
			"host has not been bootstrapped by `kuke init` yet.\n\n" +
			"The image is pulled into the kuke-system realm when it is not already " +
			"there, before the running daemon is stopped: a ref that cannot be pulled " +
			"fails the command and leaves the daemon running. kukeon.internal/... refs " +
			"are never pulled and must already be built with `kuke build --realm kuke-system`. " +
			"The staged kukepause binary and kuke client (the `kuke-binary` mount source) are refreshed " +
			"before the cell is re-provisioned.",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: false,
		RunE:          runRecreate,
	}

	cmd.Flags().String(
		"kukeond-image", "",
		"Container image for kukeond (required)",
	)
	_ = viper.BindPFlag(config.KUKE_DAEMON_RECREATE_KUKEOND_IMAGE.ViperKey, cmd.Flags().Lookup("kukeond-image"))

	cmd.Flags().Duration(
		"timeout", lifecycle.DefaultTimeout,
		"Grace period for the stop phase before escalating from SIGTERM to SIGKILL",
	)
	_ = viper.BindPFlag(config.KUKE_DAEMON_RECREATE_TIMEOUT.ViperKey, cmd.Flags().Lookup("timeout"))

	// --server-configuration targets a specific kukeond instance, via the
	// shared precedence chain (flag > KUKEOND_CONFIGURATION env > default
	// file > hardcoded defaults). Issue #284.
	kukshared.RegisterServerConfigurationFlag(cmd)

	return cmd
}

func runRecreate(cmd *cobra.Command, _ []string) error {
	logger, ok := cmd.Context().Value(types.CtxLogger).(*slog.Logger)
	if !ok || logger == nil {
		return errdefs.ErrLoggerNotFound
	}

	if err := kukshared.RequireRoot("kuke daemon recreate"); err != nil {
		return err
	}

	serverSpec, serverConfigPath, err := kukshared.LoadServerConfigurationFromFlag(cmd)
	if err != nil {
		return err
	}

	image := viper.GetString(config.KUKE_DAEMON_RECREATE_KUKEOND_IMAGE.ViperKey)
	if image == "" {
		// Use the server configuration's kukeondImage as fallback, then error
		// if still empty — recreate requires knowing which image to provision.
		image = serverSpec.KukeondImage
	}
	if image == "" {
		return fmt.Errorf("--kukeond-image is required; the host's server configuration also has no kukeondImage set")
	}

	timeout := viper.GetDuration(config.KUKE_DAEMON_RECREATE_TIMEOUT.ViperKey)
	if timeout <= 0 {
		timeout = lifecycle.DefaultTimeout
	}

	// Phase 1: Tear down — composed from reset's stop + delete + clear path.
	client := resolveClient(cmd, logger)
	defer func() { _ = client.Close() }()

	doc := kukeondCellDoc()

	getRes, err := client.GetCell(cmd.Context(), doc)
	if err != nil {
		return fmt.Errorf("inspect kukeond cell: %w", err)
	}
	if !getRes.MetadataExists {
		return errdefs.ErrHostNotInitialized
	}

	// Make the image present before anything is stopped, so a ref that
	// cannot be pulled leaves the running daemon in place (issue #1638).
	if pullErr := resolvePullImage(cmd, logger, image); pullErr != nil {
		return fmt.Errorf("pull kukeond image %s: %w", image, pullErr)
	}

	if lifecycle.IsCellRunning(getRes.Cell) {
		if stopErr := lifecycle.StopPhase(cmd, client, doc, timeout); stopErr != nil {
			return stopErr
		}
	} else {
		cmd.Printf(
			"kukeond was already stopped (cell %q in realm %q)\n",
			consts.KukeSystemCellName, consts.KukeSystemRealmName,
		)
	}

	delRes, err := client.DeleteCell(cmd.Context(), doc)
	if err != nil {
		return fmt.Errorf("delete kukeond cell: %w", err)
	}
	if !delRes.MetadataDeleted {
		return fmt.Errorf("delete kukeond cell: %w", errdefs.ErrControllerNoChange)
	}
	cmd.Printf(
		"kukeond cell deleted (cell %q in realm %q)\n",
		consts.KukeSystemCellName, consts.KukeSystemRealmName,
	)

	// Clear transient socket/pid files (same as reset).
	socketDir := resolveSocketDir(cmd)
	transientFiles := []string{
		filepath.Join(socketDir, "kukeond.sock"),
		filepath.Join(socketDir, "kukeond.pid"),
	}
	for _, path := range transientFiles {
		removed, removeErr := removeFileIfExists(path)
		if removeErr != nil {
			return fmt.Errorf("remove %q: %w", path, removeErr)
		}
		if removed {
			cmd.Printf("removed %s\n", path)
		}
	}

	// Phase 2: Re-provision using the shared controller helper.
	if ensureErr := lifecycle.ResolveEnsureSocketDir(cmd)(); ensureErr != nil {
		return fmt.Errorf("ensure kukeond socket dir: %w", ensureErr)
	}

	// Refresh the staged kukepause: the daemon never re-copies an existing
	// one, so without this an upgraded kukepause would never reach the host.
	if stageErr := resolveStageKukepause(cmd); stageErr != nil {
		return fmt.Errorf("stage kukepause: %w", stageErr)
	}
	if stageErr := resolveStageKukeClient(cmd); stageErr != nil {
		return fmt.Errorf("stage kuke client: %w", stageErr)
	}

	if err = resolveProvisionKukeondCell(cmd, logger, image, serverConfigPath); err != nil {
		return fmt.Errorf("provision kukeond cell: %w", err)
	}

	socketPath := lifecycle.ResolveSocketPath()

	cmd.Printf(
		"kukeond recreated (cell %q in realm %q, image %s)\n",
		consts.KukeSystemCellName, consts.KukeSystemRealmName, image,
	)

	// Wait for the daemon to become reachable.
	if waitErr := resolveWaitForReady(cmd, socketPath); waitErr != nil {
		return fmt.Errorf("kukeond did not become ready after recreate: %w", waitErr)
	}

	// The daemon created the socket once it bound the listener, but it resets
	// ownership to root-only (0o600) on every start. Re-apply kukeon ownership
	// on the host now — mirroring `kuke init` — so a non-root kukeon-group
	// member can dial it without sudo.
	if ownErr := resolveApplySocketOwnership(cmd, socketPath); ownErr != nil {
		return fmt.Errorf("apply kukeon ownership to %q: %w", socketPath, ownErr)
	}
	cmd.Printf(
		"kukeond socket %q: chown root:%s mode %#o\n",
		socketPath, consts.KukeonSystemGroup, consts.KukeonSocketMode.Perm(),
	)

	cmd.Printf("kukeond is ready (unix://%s)\n", socketPath)
	return nil
}

// kukeondCellDoc builds the lookup CellDoc for the system kukeond cell. The
// names are fixed by `kuke init` and centralised in internal/consts.
func kukeondCellDoc() v1beta1.CellDoc {
	return v1beta1.CellDoc{
		APIVersion: v1beta1.APIVersionV1Beta1,
		Kind:       v1beta1.KindCell,
		Metadata: v1beta1.CellMetadata{
			Name:   consts.KukeSystemCellName,
			Labels: map[string]string{},
		},
		Spec: v1beta1.CellSpec{
			ID:      consts.KukeSystemCellName,
			RealmID: consts.KukeSystemRealmName,
			SpaceID: consts.KukeSystemSpaceName,
			StackID: consts.KukeSystemStackName,
		},
	}
}

// resolveClient returns the kukeonv1.Client used by runRecreate. Tests inject a
// fake via lifecycle.MockClientKey; production always builds an in-process
// client — `kuke daemon` is daemon-lifecycle (per the umbrella in #217), so
// routing through the daemon is impossible by definition.
func resolveClient(cmd *cobra.Command, logger *slog.Logger) kukeonv1.Client {
	if mockClient, ok := cmd.Context().Value(lifecycle.MockClientKey{}).(kukeonv1.Client); ok {
		return mockClient
	}
	opts := controller.Options{
		RunPath:          viper.GetString(config.KUKEON_ROOT_RUN_PATH.ViperKey),
		ContainerdSocket: viper.GetString(config.KUKEON_ROOT_CONTAINERD_SOCKET.ViperKey),
		// Starting kukeond's cell renders its /etc/resolv.conf (issue #1249).
		DNS: config.ServerDNS(),
	}
	return local.New(cmd.Context(), logger, opts)
}

// resolveSocketDir picks the directory holding kukeond.{sock,pid}. Tests
// inject a tmpdir via MockSocketDirKey; production derives the parent from
// KUKEOND_SOCKET (default /run/kukeon/kukeond.sock -> /run/kukeon).
func resolveSocketDir(cmd *cobra.Command) string {
	if dir, ok := cmd.Context().Value(MockSocketDirKey{}).(string); ok && dir != "" {
		return dir
	}
	socketPath := viper.GetString(config.KUKEOND_SOCKET.ViperKey)
	if socketPath == "" {
		socketPath = config.KUKEOND_SOCKET.Default
	}
	return filepath.Dir(socketPath)
}

// removeFileIfExists removes a single file. Missing-file is a no-op so
// re-running on a clean tree does not error.
func removeFileIfExists(path string) (bool, error) {
	if _, statErr := os.Stat(path); statErr != nil {
		if os.IsNotExist(statErr) {
			return false, nil
		}
		return false, statErr
	}
	if rmErr := os.Remove(path); rmErr != nil {
		return false, rmErr
	}
	return true, nil
}
