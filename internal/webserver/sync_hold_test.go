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

package webserver

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

type syncHoldClient struct {
	*agentClient

	holds []kukeonv1.SetSyncHoldRequest
	err   error
}

func (c *syncHoldClient) SetSyncHold(
	_ context.Context, req kukeonv1.SetSyncHoldRequest,
) (kukeonv1.SetSyncHoldResult, error) {
	c.holds = append(c.holds, req)
	if c.err != nil {
		return kukeonv1.SetSyncHoldResult{}, c.err
	}
	return kukeonv1.SetSyncHoldResult{Held: req.Hold, Changed: true}, nil
}

// TestSyncHoldRoute: the cell page's hold toggle sets and clears a cell's
// sync hold through the daemon (issue #2003); a cell that is not from a
// Config is a conflict.
func TestSyncHoldRoute(t *testing.T) {
	c := &syncHoldClient{agentClient: newAgentClient()}
	handler, err := newHandler("http://localhost:5129", "test",
		func(context.Context) (kukeonv1.Client, error) { return c, nil })
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/realms/default/spaces/default/stacks/default/cells/agent-1/sync-hold"

	for _, hold := range []bool{true, false} {
		w := postCreate(t, handler, path, map[string]any{"hold": hold})
		var body syncHoldResponse
		decodeAgentBody(t, w, &body)
		if w.Code != http.StatusOK || body.Held != hold || !body.Changed {
			t.Fatalf("hold=%v: %d %s", hold, w.Code, w.Body)
		}
	}
	want := kukeonv1.SyncHoldTarget{Name: "agent-1", Realm: "default", Space: "default", Stack: "default"}
	if len(c.holds) != 2 || c.holds[0].Target != want || !c.holds[0].Hold || c.holds[1].Hold {
		t.Fatalf("holds = %+v", c.holds)
	}

	c.err = fmt.Errorf("cell %q: %w", "agent-1", errdefs.ErrCellNotFromConfig)
	if w := postCreate(t, handler, path, map[string]any{"hold": true}); w.Code != http.StatusConflict {
		t.Fatalf("not from a config: %d %s", w.Code, w.Body)
	}
}
