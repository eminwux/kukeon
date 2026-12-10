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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

type usageClient struct {
	kukeonv1.FakeClient

	err    error
	calls  int
	closed bool
}

func (c *usageClient) Close() error { c.closed = true; return nil }

func (c *usageClient) GetUsageSummary(context.Context) (kukeonv1.GetUsageSummaryResult, error) {
	c.calls++
	if c.err != nil {
		return kukeonv1.GetUsageSummaryResult{}, c.err
	}
	zero, mem := int64(0), int64(4096)
	return kukeonv1.GetUsageSummaryResult{
		ReadAt: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC),
		Host:   kukeonv1.UsageHost{MemoryBytes: &mem, Source: kukeonv1.UsageSourceCgroup, MemorySource: "cgroup"},
		Total: kukeonv1.UsageTotal{
			CgroupPath: "/kukeon", Exists: true,
			CPUUsageUsec: &kukeonv1.CgroupValue{State: kukeonv1.CgroupValueSet, Raw: "0", Value: &zero},
		},
		Realms: []kukeonv1.UsageRealm{},
		Cells: []kukeonv1.UsageCell{
			{
				Scope:     kukeonv1.CgroupScope{Kind: "cell", Realm: "r", Space: "s", Stack: "t", Cell: "c"},
				Exists:    true,
				MemoryMax: &kukeonv1.CgroupValue{State: kukeonv1.CgroupValueMax, Raw: "max"},
			},
			{Scope: kukeonv1.CgroupScope{Kind: "cell", Realm: "r", Space: "s", Stack: "t", Cell: "gone"}},
		},
	}, nil
}

func serveUsage(t *testing.T, c *usageClient) *httptest.ResponseRecorder {
	t.Helper()
	handler, err := newHandler(
		"http://localhost:5129",
		"unix:///test",
		func(context.Context) (kukeonv1.Client, error) { return c, nil },
	)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://localhost:5129/api/usage", nil))
	return w
}

func TestUsageRoute(t *testing.T) {
	c := &usageClient{}
	w := serveUsage(t, c)
	if w.Code != http.StatusOK || c.calls != 1 || !c.closed {
		t.Fatalf("status=%d calls=%d closed=%v body=%s", w.Code, c.calls, c.closed, w.Body)
	}
	var body struct {
		ReadAt string                       `json:"readAt"`
		Host   map[string]any               `json:"host"`
		Total  map[string]any               `json:"total"`
		Realms []any                        `json:"realms"`
		Cells  []map[string]json.RawMessage `json:"cells"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.ReadAt != "2026-12-10T09:00:00Z" || body.Realms == nil || len(body.Cells) != 2 {
		t.Fatalf("body=%s", w.Body)
	}
	if _, ok := body.Host["cpus"]; ok || body.Host["memoryBytes"] != float64(4096) || body.Host["source"] != "cgroup" {
		t.Fatalf("host: unknown cpus stays absent, got %v", body.Host)
	}
	usage, _ := body.Total["cpuUsageUsec"].(map[string]any)
	if usage["state"] != "set" || usage["value"] != float64(0) {
		t.Fatalf("total usage_usec 0 must be a set 0: %v", body.Total)
	}
	if string(body.Cells[0]["memoryMax"]) != `{"state":"max","raw":"max"}` {
		t.Fatalf("memoryMax: %s", body.Cells[0]["memoryMax"])
	}
	gone := body.Cells[1]
	for _, field := range []string{"memoryCurrent", "memoryMax", "cpuUsageUsec", "cpuMax", "tightest"} {
		if _, ok := gone[field]; ok {
			t.Fatalf("a cell without a cgroup carries no %s: %v", field, gone)
		}
	}
	if string(gone["exists"]) != "false" {
		t.Fatalf("exists: %s", gone["exists"])
	}
}

func TestUsageRouteErrors(t *testing.T) {
	cases := []struct {
		name string
		err  error
		code int
		api  string
	}{
		{
			"daemon outdated",
			fmt.Errorf("%w: KukeonV1.GetUsageSummary", errdefs.ErrDaemonMethodUnsupported),
			http.StatusNotImplemented, "daemon_outdated",
		},
		{"daemon failure", io.EOF, http.StatusServiceUnavailable, "unavailable"},
		{"permission", errors.Join(errdefs.ErrGetCell, fs.ErrPermission), http.StatusForbidden, "permission_denied"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := serveUsage(t, &usageClient{err: tc.err})
			if w.Code != tc.code {
				t.Fatalf("status=%d body=%s", w.Code, w.Body)
			}
			var body struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Error.Code != tc.api {
				t.Fatalf("code=%q err=%v body=%s", body.Error.Code, err, w.Body)
			}
		})
	}
}

func TestUsageRouteIsGetOnly(t *testing.T) {
	handler, err := newHandler("http://localhost:5129", "unix:///test",
		func(context.Context) (kukeonv1.Client, error) { return &usageClient{}, nil })
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "http://localhost:5129/api/usage", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status=%d", w.Code)
	}
}
