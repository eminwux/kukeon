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

package controller_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"testing"

	"github.com/eminwux/kukeon/internal/consts"
	"github.com/eminwux/kukeon/internal/controller"
	"github.com/eminwux/kukeon/internal/controller/runner"
	"github.com/eminwux/kukeon/internal/controller/runner/runnertest"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
)

// newFakeRunner completes f with the defaults the controller tests share:
// the calls most controller paths make without the test asserting on them
// succeed with an empty answer, so each test sets only the …Fn fields it
// cares about. Every other unset method returns
// runnertest.ErrUnexpectedCall. A field f sets, or the test sets later on the
// returned fake, takes precedence. setupTestController pairs a runner-only
// fake with an empty store completed by newFakeStoreDefaults.
func newFakeRunner(f runnertest.Fake) *runnertest.Fake {
	r := &f
	if r.ListContainerdNamespacesFn == nil {
		// No suffix-enumerated namespaces.
		r.ListContainerdNamespacesFn = func() ([]string, error) { return nil, nil }
	}
	if r.CreateAndStartCellFn == nil {
		// The runner's own composition, over the CreateCellFn and
		// StartCellFn the test sets.
		r.CreateAndStartCellFn = func(cell intmodel.Cell) (intmodel.Cell, error) {
			created, err := r.CreateCell(cell)
			if err != nil {
				return intmodel.Cell{}, err
			}
			created.Spec.RuntimeEnv = cell.Spec.RuntimeEnv
			started, err := r.StartCell(created)
			if err != nil {
				return intmodel.Cell{}, fmt.Errorf("%w: %w", errdefs.ErrStartNewCell, err)
			}
			return started, nil
		}
	}
	// The parent health probes (#1381) report nothing healed, so the
	// cell-focused ReconcileCells tests need not stub them.
	if r.ReconcileRealmHealthFn == nil {
		r.ReconcileRealmHealthFn = func(intmodel.Realm) (bool, error) { return false, nil }
	}
	if r.ReconcileSpaceHealthFn == nil {
		r.ReconcileSpaceHealthFn = func(intmodel.Space) (bool, error) { return false, nil }
	}
	if r.ReconcileStackHealthFn == nil {
		r.ReconcileStackHealthFn = func(intmodel.Stack) (bool, error) { return false, nil }
	}
	// An empty chainID on both sides reads as "no drift", so bootstrapCell
	// tests that don't exercise the digest-drift branch need no stub.
	if r.ImageChainIDFn == nil {
		r.ImageChainIDFn = func(string, string) (string, error) { return "", nil }
	}
	if r.ContainerRootChainIDFn == nil {
		r.ContainerRootChainIDFn = func(string, string) (string, error) { return "", nil }
	}
	return r
}

// newFakeStoreDefaults completes s with the store defaults the controller
// tests share, the way newFakeRunner completes a runner fake.
func newFakeStoreDefaults(s runnertest.FakeStore) *runnertest.FakeStore {
	r := &s
	if r.ReadSecretFn == nil {
		// ReadSecret reads through GetSecretFn when the test sets it, else
		// returns an opaque Secret with no data.
		r.ReadSecretFn = func(secret intmodel.Secret) (intmodel.Secret, error) {
			if r.GetSecretFn != nil {
				return r.GetSecretFn(secret)
			}
			return intmodel.Secret{
				Metadata: secret.Metadata,
				Spec:     intmodel.SecretSpec{Type: intmodel.SecretTypeOpaque},
			}, nil
		}
	}
	if r.GetBlueprintFn == nil {
		// An empty store: the harness guards of every write look the
		// Blueprint up (issue #1731).
		r.GetBlueprintFn = func(intmodel.CellBlueprint) (intmodel.CellBlueprint, error) {
			return intmodel.CellBlueprint{}, errdefs.ErrBlueprintNotFound
		}
	}
	if r.VolumeMountedByLiveCellFn == nil {
		// Nothing mounts the Volume, so the delete gate is a no-op.
		r.VolumeMountedByLiveCellFn = func(intmodel.Volume) (string, bool, error) { return "", false, nil }
	}
	if r.LockTeamsFn == nil {
		r.LockTeamsFn = func() (func(), error) { return func() {}, nil }
	}
	if r.GetConfigScheduleStatusFn == nil {
		r.GetConfigScheduleStatusFn = func(intmodel.CellConfig) (intmodel.CellConfigScheduleStatus, bool, error) {
			return intmodel.CellConfigScheduleStatus{}, false, nil
		}
	}
	return r
}

// fakeRunner is the double of both halves of the controller's runner, the
// runner.Runner and the runner.Store, for a test that sets store …Fn fields.
// setupTestController uses it as both, as production uses the one
// *runner.Exec.
type fakeRunner struct {
	*runnertest.Fake
	*runnertest.FakeStore
}

// newFakeStore is newFakeRunner for a test that sets only store …Fn fields.
func newFakeStore(s runnertest.FakeStore) *fakeRunner {
	return newFakeRunnerWithStore(runnertest.Fake{}, s)
}

// newFakeRunnerWithStore is newFakeRunner for a test that sets …Fn fields of
// both the runner and the store.
func newFakeRunnerWithStore(f runnertest.Fake, s runnertest.FakeStore) *fakeRunner {
	return &fakeRunner{Fake: newFakeRunner(f), FakeStore: newFakeStoreDefaults(s)}
}

// testStore is the store setupTestController pairs with mockRunner: the
// runner itself when it implements runner.Store, as a *fakeRunner does, else
// an empty store with the shared defaults.
func testStore(mockRunner runner.Runner) runner.Store {
	if store, ok := mockRunner.(runner.Store); ok {
		return store
	}
	return newFakeStoreDefaults(runnertest.FakeStore{})
}

// Test helper functions

// setupTestLogger creates a test logger that discards output.
func setupTestLogger(t *testing.T) *slog.Logger {
	t.Helper()
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// setupTestContext creates a context with test logger.
func setupTestContext(t *testing.T) context.Context {
	t.Helper()
	logger := setupTestLogger(t)
	return context.WithValue(context.Background(), "logger", logger)
}

// setupTestController creates a test controller instance with injected mock
// runner, and the store testStore pairs with it.
func setupTestController(t *testing.T, mockRunner runner.Runner) *controller.Exec {
	t.Helper()
	ctx := context.Background()
	logger := setupTestLogger(t)
	opts := controller.Options{
		RunPath:          "/test/run/path",
		ContainerdSocket: "/test/containerd.sock",
		// PruneImages removes <BuildCacheBaseDir>/<namespace>; keep tests
		// away from the host's /var/lib/kukebuild.
		BuildCacheBaseDir: t.TempDir(),
	}
	return controller.NewControllerExecForTesting(ctx, logger, opts, mockRunner, testStore(mockRunner))
}

// Resource builder helpers

// buildTestRealm creates a test realm with the specified name and namespace.
// An empty namespace argument is filled with consts.RealmNamespace(name) so
// fixtures stay in sync with the controller-layer default in CreateRealm/PurgeRealm.
func buildTestRealm(name, namespace string) intmodel.Realm {
	if namespace == "" {
		namespace = consts.RealmNamespace(name)
	}
	return intmodel.Realm{
		Metadata: intmodel.RealmMetadata{
			Name: name,
			Labels: map[string]string{
				consts.KukeonRealmLabelKey: namespace,
			},
		},
		Spec: intmodel.RealmSpec{
			Namespace: namespace,
		},
		Status: intmodel.RealmStatus{
			State: intmodel.RealmStateReady,
		},
	}
}

// buildTestSpace creates a test space with the specified name and realm name.
func buildTestSpace(name, realmName string) intmodel.Space {
	return intmodel.Space{
		Metadata: intmodel.SpaceMetadata{
			Name: name,
			Labels: map[string]string{
				consts.KukeonRealmLabelKey: realmName,
				consts.KukeonSpaceLabelKey: name,
			},
		},
		Spec: intmodel.SpaceSpec{
			RealmName: realmName,
		},
		Status: intmodel.SpaceStatus{
			State: intmodel.SpaceStateReady,
		},
	}
}

// buildTestStack creates a test stack with the specified name, realm name, and space name.
func buildTestStack(name, realmName, spaceName string) intmodel.Stack {
	return intmodel.Stack{
		Metadata: intmodel.StackMetadata{
			Name: name,
			Labels: map[string]string{
				consts.KukeonRealmLabelKey: realmName,
				consts.KukeonSpaceLabelKey: spaceName,
				consts.KukeonStackLabelKey: name,
			},
		},
		Spec: intmodel.StackSpec{
			ID:        name,
			RealmName: realmName,
			SpaceName: spaceName,
		},
		Status: intmodel.StackStatus{
			State: intmodel.StackStateReady,
		},
	}
}

// buildTestCell creates a test cell with the specified name, realm name, space name, and stack name.
func buildTestCell(name, realmName, spaceName, stackName string) intmodel.Cell {
	return intmodel.Cell{
		Metadata: intmodel.CellMetadata{
			Name: name,
			Labels: map[string]string{
				consts.KukeonRealmLabelKey: realmName,
				consts.KukeonSpaceLabelKey: spaceName,
				consts.KukeonStackLabelKey: stackName,
				consts.KukeonCellLabelKey:  name,
			},
		},
		Spec: intmodel.CellSpec{
			ID:        name,
			RealmName: realmName,
			SpaceName: spaceName,
			StackName: stackName,
		},
		Status: intmodel.CellStatus{
			State: intmodel.CellStateReady,
		},
	}
}

// buildTestContainer creates a test container with the specified parameters.
func buildTestContainer(name, realmName, spaceName, stackName, cellName, image string) intmodel.Container {
	return intmodel.Container{
		Metadata: intmodel.ContainerMetadata{
			Name: name,
		},
		Spec: intmodel.ContainerSpec{
			ID:        name,
			RealmName: realmName,
			SpaceName: spaceName,
			StackName: stackName,
			CellName:  cellName,
			Image:     image,
		},
		Status: intmodel.ContainerStatus{
			State: intmodel.ContainerStateReady,
		},
	}
}

func TestSetupTestController_CreatesControllerWithMockRunner(t *testing.T) {
	mockRunner := newFakeRunner(runnertest.Fake{
		GetRealmFn: func(realm intmodel.Realm) (intmodel.Realm, error) {
			return buildTestRealm("test-realm", "test-ns"), nil
		},
	})

	ctrl := setupTestController(t, mockRunner)
	if ctrl == nil {
		t.Fatal("expected controller to be created, got nil")
	}
}
