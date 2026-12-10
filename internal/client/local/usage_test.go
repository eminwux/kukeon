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

package local

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/eminwux/kukeon/internal/controller"
	"github.com/eminwux/kukeon/internal/controller/runner/runnertest"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

func usageFile(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }

func usageCell(name, path string, containers ...v1beta1.ContainerSpec) v1beta1.CellDoc {
	return v1beta1.CellDoc{
		Metadata: v1beta1.CellMetadata{Name: name},
		Spec:     v1beta1.CellSpec{RealmID: "default", SpaceID: "s", StackID: "st", Containers: containers},
		Status:   v1beta1.CellStatus{CgroupPath: path},
	}
}

func readAt() time.Time { return time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC) }

func TestSummarizeUsage(t *testing.T) {
	cgroups := fstest.MapFS{
		"kukeon/memory.current":                  usageFile("3000\n"),
		"kukeon/cpu.stat":                        usageFile("usage_usec 900\n"),
		"kukeon/default/memory.current":          usageFile("2000\n"),
		"kukeon/default/cpu.stat":                usageFile("usage_usec 600\n"),
		"kukeon/default/s/st/web/memory.current": usageFile("1500\n"),
		"kukeon/default/s/st/web/memory.max":     usageFile("max\n"),
		"kukeon/default/s/st/web/cpu.stat":       usageFile("usage_usec 0\n"),
		"kukeon/default/s/st/web/cpu.max":        usageFile("max 100000\n"),
		// app: 400/1000 = 0.4; sidecar: 450/500 = 0.9; root: no limit.
		"kukeon/default/s/st/web/app/memory.current":     usageFile("400\n"),
		"kukeon/default/s/st/web/app/memory.max":         usageFile("1000\n"),
		"kukeon/default/s/st/web/sidecar/memory.current": usageFile("450\n"),
		"kukeon/default/s/st/web/sidecar/memory.max":     usageFile("500\n"),
		"kukeon/default/s/st/web/root/memory.current":    usageFile("650\n"),
		"kukeon/default/s/st/web/root/memory.max":        usageFile("max\n"),
		"kukeon/default/s/st/idle/memory.current":        usageFile("10\n"),
		"kukeon/default/s/st/idle/main/memory.current":   usageFile("10\n"),
		"kukeon/default/s/st/idle/main/memory.max":       usageFile("max\n"),
	}
	realms := []v1beta1.RealmDoc{
		{
			Metadata: v1beta1.RealmMetadata{Name: "kuke-system"},
			Status:   v1beta1.RealmStatus{CgroupPath: "/kukeon/kuke-system"},
		},
		{Metadata: v1beta1.RealmMetadata{Name: "default"}, Status: v1beta1.RealmStatus{CgroupPath: "/kukeon/default"}},
	}
	cells := []v1beta1.CellDoc{
		usageCell("web", "/kukeon/default/s/st/web",
			v1beta1.ContainerSpec{ID: "root", ContainerdID: "root", Root: true},
			v1beta1.ContainerSpec{ID: "app", ContainerdID: "app"},
			v1beta1.ContainerSpec{ID: "sidecar", ContainerdID: "sidecar"},
			// Not running: its cgroup does not exist.
			v1beta1.ContainerSpec{ID: "stopped", ContainerdID: "stopped"},
		),
		usageCell("idle", "/kukeon/default/s/st/idle", v1beta1.ContainerSpec{ID: "main", ContainerdID: "main"}),
		usageCell("gone", "/kukeon/default/s/st/gone"),
		usageCell("new", ""),
	}
	sys := fstest.MapFS{
		"sys/devices/system/cpu/online": usageFile("0-3\n"),
		"proc/meminfo":                  usageFile("MemTotal: 8 kB\n"),
	}
	got, err := summarizeUsage(context.Background(), usageSources{
		cgroups: cgroups, sys: sys, root: "/kukeon", now: readAt,
	}, realms, cells)
	if err != nil {
		t.Fatal(err)
	}
	checkUsageTotals(t, got)
	checkUsageRealms(t, got.Realms)
	checkUsageCells(t, got.Cells)
}

func checkUsageTotals(t *testing.T, got kukeonv1.GetUsageSummaryResult) {
	t.Helper()
	if !got.ReadAt.Equal(readAt()) {
		t.Fatalf("readAt: %v", got.ReadAt)
	}
	if got.Host.CPUs == nil || *got.Host.CPUs != 4 || got.Host.MemoryBytes == nil || *got.Host.MemoryBytes != 8192 ||
		got.Host.Source != kukeonv1.UsageSourceHost {
		t.Fatalf("host: %+v", got.Host)
	}
	if !got.Total.Exists || got.Total.CgroupPath != "/kukeon" || *got.Total.MemoryCurrent.Value != 3000 ||
		*got.Total.CPUUsageUsec.Value != 900 {
		t.Fatalf("total: %+v", got.Total)
	}
}

func checkUsageRealms(t *testing.T, realms []kukeonv1.UsageRealm) {
	t.Helper()
	if len(realms) != 2 || realms[0].Name != "default" || realms[1].Name != "kuke-system" {
		t.Fatalf("realms: %+v", realms)
	}
	if r := realms[0]; !r.Exists || *r.MemoryCurrent.Value != 2000 || *r.CPUUsageUsec.Value != 600 {
		t.Fatalf("default realm: %+v", r)
	}
	if r := realms[1]; r.Exists || r.MemoryCurrent != nil || r.CPUUsageUsec != nil {
		t.Fatalf("realm without a cgroup: want no values, got %+v", r)
	}
}

func checkUsageCells(t *testing.T, cells []kukeonv1.UsageCell) {
	t.Helper()
	byName := map[string]kukeonv1.UsageCell{}
	for _, c := range cells {
		byName[c.Scope.Cell] = c
	}
	if len(byName) != 4 {
		t.Fatalf("cells: %+v", cells)
	}
	web := byName["web"]
	want := kukeonv1.CgroupScope{Kind: kukeonv1.CgroupKindCell, Realm: "default", Space: "s", Stack: "st", Cell: "web"}
	if web.Scope != want || !web.Exists {
		t.Fatalf("web: %+v", web)
	}
	if web.MemoryMax.State != kukeonv1.CgroupValueMax || web.CPUMax.State != kukeonv1.CgroupValueMax {
		t.Fatalf("web limits must stay max, not 0: %+v %+v", web.MemoryMax, web.CPUMax)
	}
	if web.CPUUsageUsec.State != kukeonv1.CgroupValueSet || *web.CPUUsageUsec.Value != 0 {
		t.Fatalf("web usage_usec: a real 0 stays set: %+v", web.CPUUsageUsec)
	}
	if web.Tightest == nil || web.Tightest.Container != "sidecar" || *web.Tightest.MemoryCurrent.Value != 450 ||
		*web.Tightest.MemoryMax.Value != 500 {
		t.Fatalf("web tightest: %+v", web.Tightest)
	}
	if idle := byName["idle"]; !idle.Exists || idle.Tightest != nil {
		t.Fatalf("idle: no container has a limit, so no tightest: %+v", idle)
	}
	if idle := byName["idle"]; idle.MemoryMax.State != kukeonv1.CgroupValueAbsent {
		t.Fatalf("idle memory.max: want absent, got %+v", idle.MemoryMax)
	}
	for _, name := range []string{"gone", "new"} {
		c := byName[name]
		if c.Exists || c.MemoryCurrent != nil || c.MemoryMax != nil || c.CPUUsageUsec != nil || c.CPUMax != nil ||
			c.Tightest != nil {
			t.Fatalf("%s: a cell without a cgroup carries no values: %+v", name, c)
		}
	}
	if cells[0].Scope.Cell != "gone" || cells[3].Scope.Cell != "web" {
		t.Fatalf("cells not in scope order: %+v", cells)
	}
}

func TestSummarizeUsage_EmptyListsAreArrays(t *testing.T) {
	got, err := summarizeUsage(context.Background(), usageSources{
		cgroups: fstest.MapFS{}, sys: fstest.MapFS{}, root: "/kukeon", now: readAt,
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Realms == nil || got.Cells == nil || got.Total.Exists {
		t.Fatalf("got %+v", got)
	}
}

func TestSummarizeUsage_Cancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := summarizeUsage(ctx, usageSources{
		cgroups: fstest.MapFS{}, sys: fstest.MapFS{}, root: "/kukeon", now: readAt,
	}, nil, []v1beta1.CellDoc{usageCell("c", "/kukeon/c")})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

// GetUsageSummary lists through the controller and reads under its cgroup
// mountpoint, the path `kuke --no-daemon` and kukeond both serve.
func TestGetUsageSummary_ThroughController(t *testing.T) {
	mountpoint := t.TempDir()
	write := func(rel, data string) {
		t.Helper()
		p := filepath.Join(mountpoint, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("kukeon/memory.current", "70\n")
	write("kukeon/r/memory.current", "60\n")
	write("kukeon/r/s/st/c/memory.current", "50\n")
	write("kukeon/r/s/st/c/memory.max", "100\n")
	write("kukeon/r/s/st/c/work/memory.current", "40\n")
	write("kukeon/r/s/st/c/work/memory.max", "80\n")

	var listedCells [3]string
	r := &runnertest.Fake{
		CgroupMountpointFn: func() (string, error) { return mountpoint, nil },
		ListRealmsFn: func() ([]intmodel.Realm, error) {
			return []intmodel.Realm{{
				Metadata: intmodel.RealmMetadata{Name: "r"},
				Status:   intmodel.RealmStatus{CgroupPath: "/kukeon/r"},
			}}, nil
		},
		ListCellsFn: func(realm, space, stack string) ([]intmodel.Cell, error) {
			listedCells = [3]string{realm, space, stack}
			return []intmodel.Cell{{
				Metadata: intmodel.CellMetadata{Name: "c"},
				Spec: intmodel.CellSpec{
					RealmName: "r", SpaceName: "s", StackName: "st",
					Containers: []intmodel.ContainerSpec{{ID: "work", ContainerdID: "work"}},
				},
				Status: intmodel.CellStatus{CgroupPath: "/kukeon/r/s/st/c"},
			}}, nil
		},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	c := NewFromExec(controller.NewControllerExecForTesting(context.Background(), logger,
		controller.Options{RunPath: t.TempDir()}, r, &runnertest.FakeStore{}))

	got, err := c.GetUsageSummary(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if listedCells != [3]string{} {
		t.Fatalf("cells must be listed across every realm, space and stack, got %q", listedCells)
	}
	if !got.Total.Exists || *got.Total.MemoryCurrent.Value != 70 {
		t.Fatalf("total: %+v", got.Total)
	}
	if len(got.Realms) != 1 || *got.Realms[0].MemoryCurrent.Value != 60 {
		t.Fatalf("realms: %+v", got.Realms)
	}
	if len(got.Cells) != 1 {
		t.Fatalf("cells: %+v", got.Cells)
	}
	cell := got.Cells[0]
	if cell.Scope.Realm != "r" || cell.Scope.Cell != "c" || *cell.MemoryMax.Value != 100 ||
		cell.Tightest == nil || cell.Tightest.Container != "work" {
		t.Fatalf("cell: %+v", cell)
	}
	if cell.CPUUsageUsec == nil || cell.CPUUsageUsec.State != kukeonv1.CgroupValueAbsent {
		t.Fatalf("cpu.stat is absent: %+v", cell.CPUUsageUsec)
	}
}

func TestGetUsageSummary_MountpointError(t *testing.T) {
	boom := errors.New("no cgroup v2")
	r := &runnertest.Fake{CgroupMountpointFn: func() (string, error) { return "", boom }}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	c := NewFromExec(controller.NewControllerExecForTesting(context.Background(), logger,
		controller.Options{RunPath: t.TempDir()}, r, &runnertest.FakeStore{}))
	if _, err := c.GetUsageSummary(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
}
