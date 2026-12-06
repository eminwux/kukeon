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

package apply_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eminwux/kukeon/cmd/kuke/apply"
	kukeshared "github.com/eminwux/kukeon/cmd/kuke/shared"
	"github.com/eminwux/kukeon/cmd/types"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// pullClient reports an image pull of the cell for as long as a create or
// start call is in flight; the call returns once the cell was read. It
// records the cell that read was for.
type pullClient struct {
	kukeonv1.FakeClient

	inFlight atomic.Bool
	reads    chan v1beta1.CellDoc
}

func newPullClient() *pullClient {
	return &pullClient{reads: make(chan v1beta1.CellDoc, 1)}
}

func (c *pullClient) GetCell(_ context.Context, doc v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
	if !c.inFlight.Load() {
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

func (c *pullClient) ApplyDocuments(context.Context, []byte) (kukeonv1.ApplyDocumentsResult, error) {
	doc, err := c.pull()
	return kukeonv1.ApplyDocumentsResult{Resources: []kukeonv1.ApplyResourceResult{
		{Kind: "Cell", Name: doc.Metadata.Name, Action: "created"},
	}}, err
}

// TestApply_WarnsOfImagePull checks `kuke apply` warns of the pulls of the
// file's Cells while its call is in flight, and keeps structured output clean
// (issue #1845).
func TestApply_WarnsOfImagePull(t *testing.T) {
	const docs = `apiVersion: v1beta1
kind: Realm
metadata:
  name: r
spec:
  namespace: r
---
apiVersion: v1beta1
kind: Cell
metadata:
  name: web
spec:
  id: web
  realmId: r
  spaceId: s
  stackId: t
  containers:
    - id: work
      image: app:1
`
	client := newPullClient()
	cmd := apply.NewApplyCmd()
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	ctx := context.WithValue(context.Background(), types.CtxLogger, slog.New(slog.NewTextHandler(io.Discard, nil)))
	cmd.SetContext(context.WithValue(ctx, kukeshared.MockControllerKey{}, kukeonv1.Client(client)))
	cmd.SetArgs([]string{"-f", writeTempYAML(t, docs), "-o", "json"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if want := "image app:1 not present in realm \"r\"; pulling from registry\n"; errOut.String() != want {
		t.Errorf("stderr = %q, want %q", errOut.String(), want)
	}
	if !strings.Contains(out.String(), `"web"`) || strings.Contains(out.String(), "not present") {
		t.Errorf("stdout = %s", out.String())
	}
}
