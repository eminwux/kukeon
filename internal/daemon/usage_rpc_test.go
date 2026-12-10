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

package daemon_test

import (
	"context"
	"errors"
	"net"
	"net/rpc"
	"path/filepath"
	"testing"
	"time"

	"github.com/eminwux/kukeon/internal/daemon"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

// usageClientFake stubs GetUsageSummary (#2022). Every other Client method
// stays at the FakeClient default (ErrUnexpectedCall).
type usageClientFake struct {
	kukeonv1.FakeClient

	err error
}

func (f *usageClientFake) GetUsageSummary(context.Context) (kukeonv1.GetUsageSummaryResult, error) {
	if f.err != nil {
		return kukeonv1.GetUsageSummaryResult{}, f.err
	}
	zero, cpus := int64(0), 4.0
	return kukeonv1.GetUsageSummaryResult{
		ReadAt: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC),
		Host:   kukeonv1.UsageHost{CPUs: &cpus, Source: kukeonv1.UsageSourceHost},
		Total:  kukeonv1.UsageTotal{CgroupPath: "/kukeon", Exists: true},
		Realms: []kukeonv1.UsageRealm{{Name: "default"}},
		Cells: []kukeonv1.UsageCell{{
			Scope:         kukeonv1.CgroupScope{Kind: kukeonv1.CgroupKindCell, Realm: "default", Cell: "c"},
			Exists:        true,
			CPUUsageUsec:  &kukeonv1.CgroupValue{State: kukeonv1.CgroupValueSet, Raw: "0", Value: &zero},
			MemoryMax:     &kukeonv1.CgroupValue{State: kukeonv1.CgroupValueMax, Raw: "max"},
			MemoryCurrent: &kukeonv1.CgroupValue{State: kukeonv1.CgroupValueAbsent},
		}},
	}, nil
}

// serveOverSocket serves svc on a unix socket with kukeond's codec and
// returns a UnixClient for it.
func serveOverSocket(t *testing.T, svc *daemon.KukeonV1Service) *kukeonv1.UnixClient {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	srv := rpc.NewServer()
	if err = srv.RegisterName(kukeonv1.ServiceName, svc); err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go srv.ServeCodec(kukeonv1.NewServerCodec(conn))
		}
	}()
	c := kukeonv1.NewUnixClient(sock)
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// The summary crosses the wire with a real 0, "max" and an absent value
// kept apart.
func TestGetUsageSummary_RPCRoundTrip(t *testing.T) {
	c := serveOverSocket(t, daemon.NewKukeonV1Service(context.Background(), discardLogger(), &usageClientFake{}))
	got, err := c.GetUsageSummary(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !got.ReadAt.Equal(time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)) || got.Host.CPUs == nil || *got.Host.CPUs != 4 {
		t.Fatalf("result=%+v", got)
	}
	if got.Host.MemoryBytes != nil {
		t.Fatalf("unknown memory must stay unknown, got %d", *got.Host.MemoryBytes)
	}
	if len(got.Cells) != 1 || len(got.Realms) != 1 || got.Realms[0].MemoryCurrent != nil {
		t.Fatalf("result=%+v", got)
	}
	cell := got.Cells[0]
	if cell.CPUUsageUsec == nil || cell.CPUUsageUsec.State != kukeonv1.CgroupValueSet ||
		cell.CPUUsageUsec.Value == nil || *cell.CPUUsageUsec.Value != 0 {
		t.Fatalf("usage_usec 0 must stay a set 0: %+v", cell.CPUUsageUsec)
	}
	if cell.MemoryMax.State != kukeonv1.CgroupValueMax || cell.MemoryMax.Value != nil {
		t.Fatalf("memory.max: %+v", cell.MemoryMax)
	}
	if cell.MemoryCurrent.State != kukeonv1.CgroupValueAbsent || cell.MemoryCurrent.Value != nil {
		t.Fatalf("memory.current: %+v", cell.MemoryCurrent)
	}
	if cell.CPUMax != nil || cell.Tightest != nil {
		t.Fatalf("unset fields: %+v", cell)
	}
}

func TestGetUsageSummary_RPCSentinel(t *testing.T) {
	core := &usageClientFake{err: errdefs.ErrRealmNotFound}
	svc := daemon.NewKukeonV1Service(context.Background(), discardLogger(), core)
	reply := &kukeonv1.GetUsageSummaryReply{}
	if err := svc.GetUsageSummary(&kukeonv1.GetUsageSummaryArgs{}, reply); err != nil {
		t.Fatalf("transport error: %v", err)
	}
	if reply.Err == nil || !errors.Is(kukeonv1.FromAPIError(reply.Err), errdefs.ErrRealmNotFound) {
		t.Fatalf("expected ErrRealmNotFound on the wire, got %v", reply.Err)
	}
}
