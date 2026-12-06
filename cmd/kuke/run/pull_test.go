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
	"strings"
	"sync/atomic"
	"testing"
	"time"

	kukeshared "github.com/eminwux/kukeon/cmd/kuke/shared"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/viper"
)

// pullClient reports an image pull of the cell for as long as a create or
// start call is in flight; the call returns once the cell was read. It
// records the cell that read was for.
type pullClient struct {
	kukeonv1.FakeClient

	inFlight atomic.Bool
	reads    chan v1beta1.CellDoc
	// existing is the cell as it is before the call, if any.
	existing *v1beta1.CellDoc
}

func newPullClient() *pullClient {
	return &pullClient{reads: make(chan v1beta1.CellDoc, 1)}
}

func (c *pullClient) GetCell(_ context.Context, doc v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
	if !c.inFlight.Load() {
		if c.existing != nil {
			return kukeonv1.GetCellResult{Cell: *c.existing, MetadataExists: true}, nil
		}
		return kukeonv1.GetCellResult{}, errdefs.ErrCellNotFound
	}
	select {
	case c.reads <- doc:
	default:
	}
	get := kukeonv1.GetCellResult{Cell: doc, MetadataExists: true}
	get.Cell.Status.Containers = []v1beta1.ContainerStatus{{
		Name: "work", ImagePull: &v1beta1.ImagePullStatus{Ref: "app:1", State: v1beta1.ImagePullPulling},
	}}
	return get, nil
}

// pull is a call in flight: it returns the cell read meanwhile.
func (c *pullClient) pull() (v1beta1.CellDoc, error) {
	c.inFlight.Store(true)
	defer c.inFlight.Store(false)
	select {
	case doc := <-c.reads:
		return doc, nil
	case <-time.After(10 * time.Second):
		return v1beta1.CellDoc{}, errors.New("the cell was not read while the call was in flight")
	}
}

func (c *pullClient) CreateCell(context.Context, v1beta1.CellDoc) (kukeonv1.CreateCellResult, error) {
	doc, err := c.pull()
	return successCreateResult(doc), err
}

func (c *pullClient) StartCell(context.Context, v1beta1.CellDoc) (kukeonv1.StartCellResult, error) {
	doc, err := c.pull()
	return kukeonv1.StartCellResult{Cell: doc, Started: true}, err
}

func (c *pullClient) CreateCellFromConfig(
	context.Context, kukeonv1.CellFromConfigRequest,
) (kukeonv1.CreateCellFromConfigResult, error) {
	doc, err := c.pull()
	return kukeonv1.CreateCellFromConfigResult{CreateCellResult: successCreateResult(doc)}, err
}

// TestRun_WarnsOfImagePull checks each way `kuke run` creates or starts a
// cell warns of a pull while its call is in flight (issue #1845).
func TestRun_WarnsOfImagePull(t *testing.T) {
	stopped := &v1beta1.CellDoc{
		Metadata: v1beta1.CellMetadata{Name: "my-cell"},
		Spec:     v1beta1.CellSpec{ID: "my-cell", RealmID: "my-realm", SpaceID: "my-space", StackID: "my-stack"},
		Status:   v1beta1.CellStatus{State: v1beta1.CellStateStopped},
	}
	scope := []string{"--realm", "my-realm", "--space", "my-space", "--stack", "my-stack", "-d"}
	cases := []struct {
		name     string
		existing *v1beta1.CellDoc
		args     []string
	}{
		{"file", nil, []string{"-f", writeTempYAML(t, validCellYAML), "-d"}},
		{"image", nil, append([]string{"--image", "app:1", "--name", "my-cell"}, scope...)},
		{"config", nil, append([]string{"--from-config", "cfg", "--name", "my-cell"}, scope...)},
		{"existing cell", stopped, append([]string{"my-cell"}, scope...)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(viper.Reset)
			client := newPullClient()
			client.existing = tc.existing
			cmd, out := newCmd(t, nil)
			var errOut bytes.Buffer
			cmd.SetErr(&errOut)
			cmd.SetContext(context.WithValue(cmd.Context(), kukeshared.MockControllerKey{}, kukeonv1.Client(client)))
			cmd.SetArgs(tc.args)
			if err := cmd.Execute(); err != nil {
				t.Fatalf("Execute: %v", err)
			}
			want := "image app:1 not present in realm \"my-realm\"; pulling from registry\n"
			if strings.Count(errOut.String(), want) != 1 {
				t.Errorf("stderr = %q, want the warning once", errOut.String())
			}
			// The result names the cell that was read: its name and scope.
			if cell := `Cell "my-cell" (realm "my-realm", space "my-space", stack "my-stack")`; !strings.Contains(
				out.String(), cell) {
				t.Errorf("stdout lacks %q:\n%s", cell, out.String())
			}
		})
	}
}
