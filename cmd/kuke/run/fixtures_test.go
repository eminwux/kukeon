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

package run_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"testing"

	runcmd "github.com/eminwux/kukeon/cmd/kuke/run"
	kukeshared "github.com/eminwux/kukeon/cmd/kuke/shared"
	"github.com/eminwux/kukeon/cmd/types"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	sbshattach "github.com/eminwux/sbsh/pkg/attach"
	"github.com/spf13/cobra"
)

const validCellYAML = `apiVersion: v1beta1
kind: Cell
metadata:
  name: my-cell
spec:
  id: my-cell
  realmId: my-realm
  spaceId: my-space
  stackId: my-stack
  containers:
    - id: root
      root: true
      image: registry.eminwux.com/busybox:latest
      command: sleep
      args:
        - "3600"
    - id: work
      image: registry.eminwux.com/busybox:latest
      command: sleep
      args:
        - "3600"
`

// cellYAMLNoLocation omits realmId/spaceId/stackId so the flag/default fallback
// path is exercised. It still satisfies the parser's required fields by setting
// the spec.containers entry the validator demands.
const cellYAMLNoLocation = `apiVersion: v1beta1
kind: Cell
metadata:
  name: bare-cell
spec:
  id: bare-cell
  realmId: ""
  spaceId: ""
  stackId: ""
  containers:
    - id: root
      root: true
      image: registry.eminwux.com/busybox:latest
      command: sleep
      args:
        - "3600"
`

// cellYAMLUserContainersOnly mirrors docs/examples/hello-world.yaml: the user
// declares only their workload container(s), and relies on the runner to
// synthesize the root container during create. Used by the same-file re-run
// regression below (issue #437).
const cellYAMLUserContainersOnly = `apiVersion: v1beta1
kind: Cell
metadata:
  name: my-cell
spec:
  id: my-cell
  realmId: my-realm
  spaceId: my-space
  stackId: my-stack
  containers:
    - id: web
      image: registry.eminwux.com/busybox:latest
      command: sleep
      args:
        - "3600"
`

const multiDocYAML = validCellYAML + "\n---\n" + validCellYAML

const realmDocYAML = `apiVersion: v1beta1
kind: Realm
metadata:
  name: realm-only
spec:
  namespace: realm-only
`

func writeTempYAML(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write temp yaml: %v", err)
	}
	return path
}

type fakeClient struct {
	kukeonv1.FakeClient

	getCellFn         func(doc v1beta1.CellDoc) (kukeonv1.GetCellResult, error)
	createCellFn      func(doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error)
	startCellFn       func(doc v1beta1.CellDoc) (kukeonv1.StartCellResult, error)
	attachContainerFn func(doc v1beta1.ContainerDoc) (kukeonv1.AttachContainerResult, error)
	connectFn         func(doc v1beta1.ContainerDoc) error
	killCellFn        func(doc v1beta1.CellDoc) (kukeonv1.KillCellResult, error)
	deleteCellFn      func(doc v1beta1.CellDoc) (kukeonv1.DeleteCellResult, error)
	getBlueprintFn    func(doc v1beta1.CellBlueprintDoc) (kukeonv1.GetBlueprintResult, error)
	getConfigFn       func(doc v1beta1.CellConfigDoc) (kukeonv1.GetConfigResult, error)
	listConfigsFn     func(realm, space, stack string) ([]v1beta1.CellConfigDoc, error)
	createConfigFn    func(doc v1beta1.CellConfigDoc) (kukeonv1.CreateConfigResult, error)

	getCalls          int
	createCalls       int
	startCalls        int
	attachCalls       int
	connectCalls      int
	killCalls         int
	deleteCalls       int
	createConfigCalls int
	createConfigDocs  []v1beta1.CellConfigDoc
	createDoc         v1beta1.CellDoc
	startDoc          v1beta1.CellDoc
	attachDoc         v1beta1.ContainerDoc
	connectDoc        v1beta1.ContainerDoc
	conns             []*net.UnixConn
	killDoc           v1beta1.CellDoc
	deleteDoc         v1beta1.CellDoc
}

func (f *fakeClient) GetCell(_ context.Context, doc v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
	f.getCalls++
	if f.getCellFn == nil {
		return kukeonv1.GetCellResult{}, errdefs.ErrCellNotFound
	}
	return f.getCellFn(doc)
}

func (f *fakeClient) CreateCell(_ context.Context, doc v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
	f.createCalls++
	f.createDoc = doc
	if f.createCellFn == nil {
		return kukeonv1.CreateCellResult{}, errors.New("unexpected CreateCell call")
	}
	return f.createCellFn(doc)
}

func (f *fakeClient) StartCell(_ context.Context, doc v1beta1.CellDoc) (kukeonv1.StartCellResult, error) {
	f.startCalls++
	f.startDoc = doc
	if f.startCellFn == nil {
		return kukeonv1.StartCellResult{}, errors.New("unexpected StartCell call")
	}
	return f.startCellFn(doc)
}

func (f *fakeClient) AttachContainer(
	_ context.Context,
	doc v1beta1.ContainerDoc,
) (kukeonv1.AttachContainerResult, error) {
	f.attachCalls++
	f.attachDoc = doc
	if f.attachContainerFn == nil {
		return kukeonv1.AttachContainerResult{}, errors.New("unexpected AttachContainer call")
	}
	return f.attachContainerFn(doc)
}

// ConnectContainerTerminal backs the daemon-passed attach route (#1535).
// connectFn decides refusal; on success the fake hands back one end of a
// real socketpair, the shape the daemon passes over SCM_RIGHTS.
func (f *fakeClient) ConnectContainerTerminal(
	_ context.Context,
	doc v1beta1.ContainerDoc,
) (*net.UnixConn, error) {
	f.connectCalls++
	f.connectDoc = doc
	if f.connectFn == nil {
		return nil, errors.New("unexpected ConnectContainerTerminal call")
	}
	if err := f.connectFn(doc); err != nil {
		return nil, err
	}
	conn, peer := socketPair()
	f.conns = append(f.conns, peer, conn)
	return conn, nil
}

func (f *fakeClient) KillCell(_ context.Context, doc v1beta1.CellDoc) (kukeonv1.KillCellResult, error) {
	f.killCalls++
	f.killDoc = doc
	if f.killCellFn == nil {
		return kukeonv1.KillCellResult{}, errors.New("unexpected KillCell call")
	}
	return f.killCellFn(doc)
}

// DeleteCell defaults to success when deleteCellFn is unset: the --rm attach
// cleanup deletes after every successful KillCell (#1371), and tests that only
// care about the kill leg should not have to stub the follow-up delete.
func (f *fakeClient) DeleteCell(_ context.Context, doc v1beta1.CellDoc) (kukeonv1.DeleteCellResult, error) {
	f.deleteCalls++
	f.deleteDoc = doc
	if f.deleteCellFn == nil {
		return kukeonv1.DeleteCellResult{}, nil
	}
	return f.deleteCellFn(doc)
}

func (f *fakeClient) GetBlueprint(
	_ context.Context,
	doc v1beta1.CellBlueprintDoc,
) (kukeonv1.GetBlueprintResult, error) {
	if f.getBlueprintFn == nil {
		return kukeonv1.GetBlueprintResult{}, errors.New("unexpected GetBlueprint call")
	}
	return f.getBlueprintFn(doc)
}

func (f *fakeClient) GetConfig(
	_ context.Context,
	doc v1beta1.CellConfigDoc,
) (kukeonv1.GetConfigResult, error) {
	if f.getConfigFn == nil {
		return kukeonv1.GetConfigResult{}, errors.New("unexpected GetConfig call")
	}
	return f.getConfigFn(doc)
}

func (f *fakeClient) ListConfigs(
	_ context.Context,
	realm, space, stack string,
) ([]v1beta1.CellConfigDoc, error) {
	if f.listConfigsFn == nil {
		return nil, errors.New("unexpected ListConfigs call")
	}
	return f.listConfigsFn(realm, space, stack)
}

func (f *fakeClient) CreateConfig(
	_ context.Context,
	doc v1beta1.CellConfigDoc,
) (kukeonv1.CreateConfigResult, error) {
	f.createConfigCalls++
	f.createConfigDocs = append(f.createConfigDocs, doc)
	if f.createConfigFn == nil {
		return kukeonv1.CreateConfigResult{}, errors.New("unexpected CreateConfig call")
	}
	return f.createConfigFn(doc)
}

// runCapture records the Options passed to the in-process attach loop. By
// default returns nil so the test treats the call as a clean detach; set
// err to inject an attach-loop failure (e.g. control-socket lost).
type runCapture struct {
	calls int
	opts  sbshattach.Options
	err   error
}

func (r *runCapture) fn(_ context.Context, opts sbshattach.Options) error {
	r.calls++
	r.opts = opts
	return r.err
}

// runErrorCapture is a thin wrapper used by tests that only care that the
// attach loop returned a specific error — it shares the same shape as
// runCapture so existing newCmdWithRun plumbing works unchanged.
type runErrorCapture struct {
	calls int
	err   error
}

func (r *runErrorCapture) fn(_ context.Context, _ sbshattach.Options) error {
	r.calls++
	return r.err
}

func newCmd(t *testing.T, fc *fakeClient) (*cobra.Command, *bytes.Buffer) {
	t.Helper()
	return newCmdWithRun(t, fc, nil)
}

func newCmdWithRun(t *testing.T, fc *fakeClient, run *runCapture) (*cobra.Command, *bytes.Buffer) {
	t.Helper()
	var fn runcmd.RunFn
	if run != nil {
		fn = run.fn
	}
	return newCmdWithRunFn(t, fc, fn)
}

func newCmdWithRunFn(t *testing.T, fc *fakeClient, run runcmd.RunFn) (*cobra.Command, *bytes.Buffer) {
	t.Helper()
	cmd := runcmd.NewRunCmd()
	buf := &bytes.Buffer{}
	cmd.SetOut(buf)
	cmd.SetErr(buf)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.WithValue(context.Background(), types.CtxLogger, logger)
	if fc != nil {
		ctx = context.WithValue(ctx, kukeshared.MockControllerKey{}, kukeonv1.Client(fc))
	}
	if run != nil {
		ctx = context.WithValue(ctx, runcmd.MockRunKey{}, run)
	}
	cmd.SetContext(ctx)
	return cmd, buf
}

func successCreateResult(doc v1beta1.CellDoc) kukeonv1.CreateCellResult {
	return kukeonv1.CreateCellResult{
		Cell:                    doc,
		Created:                 true,
		MetadataExistsPost:      true,
		CgroupCreated:           true,
		CgroupExistsPost:        true,
		RootContainerCreated:    true,
		RootContainerExistsPost: true,
		Started:                 true,
		Containers: []kukeonv1.ContainerCreationOutcome{
			{Name: "root", ExistsPost: true, Created: true},
			{Name: "work", ExistsPost: true, Created: true},
		},
	}
}
