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

package cgroupinspect_test

import (
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/eminwux/kukeon/internal/cgroupinspect"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

func TestReadUsage_Values(t *testing.T) {
	fsys := fstest.MapFS{
		"kukeon/default/s/st/c/memory.current": file("4096\n"),
		"kukeon/default/s/st/c/memory.max":     file("max\n"),
		"kukeon/default/s/st/c/cpu.stat":       file("usage_usec 0\nuser_usec 0\n"),
		"kukeon/default/s/st/c/cpu.max":        file("50000 100000\n"),
	}
	got := cgroupinspect.ReadUsage(
		fsys,
		"/kukeon/default/s/st/c",
		cgroupinspect.UsageFiles{MemoryMax: true, CPUMax: true},
	)
	if !got.Exists {
		t.Fatal("want exists")
	}
	if got.MemoryCurrent.Value == nil || *got.MemoryCurrent.Value != 4096 {
		t.Fatalf("memory.current: %+v", got.MemoryCurrent)
	}
	if got.MemoryMax.State != kukeonv1.CgroupValueMax || got.MemoryMax.Value != nil {
		t.Fatalf("memory.max: want max, got %+v", got.MemoryMax)
	}
	// A real 0 stays a set 0.
	if got.CPUUsageUsec.State != kukeonv1.CgroupValueSet || got.CPUUsageUsec.Value == nil ||
		*got.CPUUsageUsec.Value != 0 {
		t.Fatalf("usage_usec: %+v", got.CPUUsageUsec)
	}
	if got.CPUMax.QuotaMicros == nil || *got.CPUMax.QuotaMicros != 50000 {
		t.Fatalf("cpu.max: %+v", got.CPUMax)
	}
}

func TestReadUsage_AbsentFilesStayAbsent(t *testing.T) {
	fsys := fstest.MapFS{"kukeon/r/cgroup.controllers": file("")}
	got := cgroupinspect.ReadUsage(fsys, "/kukeon/r", cgroupinspect.UsageFiles{MemoryMax: true, CPUMax: true})
	if !got.Exists {
		t.Fatal("want exists")
	}
	for name, v := range map[string]kukeonv1.CgroupValue{
		"memory.current": got.MemoryCurrent,
		"memory.max":     got.MemoryMax,
		"usage_usec":     got.CPUUsageUsec,
	} {
		if v.State != kukeonv1.CgroupValueAbsent || v.Value != nil {
			t.Fatalf("%s: want absent, got %+v", name, v)
		}
	}
	if got.CPUMax.State != kukeonv1.CgroupValueAbsent {
		t.Fatalf("cpu.max: want absent, got %+v", got.CPUMax)
	}
}

func TestReadUsage_SkipsUnrequestedFiles(t *testing.T) {
	fsys := fstest.MapFS{
		"c/memory.current": file("1\n"),
		"c/memory.max":     file("2\n"),
		"c/cpu.stat":       file("usage_usec 3\n"),
	}
	got := cgroupinspect.ReadUsage(fsys, "/c", cgroupinspect.UsageFiles{NoCPU: true})
	if got.MemoryMax.State != "" || got.CPUUsageUsec.State != "" || got.CPUMax.State != "" {
		t.Fatalf("read unrequested files: %+v", got)
	}
}

func TestReadUsage_MissingCgroup(t *testing.T) {
	got := cgroupinspect.ReadUsage(fstest.MapFS{}, "/kukeon/default/s/st/c", cgroupinspect.UsageFiles{MemoryMax: true})
	if got.Exists || got.MemoryCurrent.State != "" {
		t.Fatalf("got %+v", got)
	}
}

// vanishingFS reports its directory on the first Stat only: the cgroup is
// removed between the existence check and the reads.
type vanishingFS struct {
	fstest.MapFS

	stats int
}

func (v *vanishingFS) Stat(name string) (fs.FileInfo, error) {
	v.stats++
	if v.stats == 1 {
		return v.MapFS.Stat(name)
	}
	return nil, fs.ErrNotExist
}

func (v *vanishingFS) Open(name string) (fs.File, error) {
	if v.stats > 0 {
		return nil, fs.ErrNotExist
	}
	return v.MapFS.Open(name)
}

func (v *vanishingFS) ReadFile(name string) ([]byte, error) {
	if v.stats > 0 {
		return nil, fs.ErrNotExist
	}
	return v.MapFS.ReadFile(name)
}

func TestReadUsage_CgroupDisappearsDuringRead(t *testing.T) {
	fsys := &vanishingFS{MapFS: fstest.MapFS{"kukeon/c/memory.current": file("1\n")}}
	got := cgroupinspect.ReadUsage(fsys, "/kukeon/c", cgroupinspect.UsageFiles{MemoryMax: true, CPUMax: true})
	if got.Exists || got.MemoryCurrent.State != "" {
		t.Fatalf("want missing, got %+v", got)
	}
}

func TestMemoryRatio(t *testing.T) {
	n := func(v int64) kukeonv1.CgroupValue {
		return kukeonv1.CgroupValue{State: kukeonv1.CgroupValueSet, Value: &v}
	}
	if r, ok := cgroupinspect.MemoryRatio(n(50), n(200)); !ok || r != 0.25 {
		t.Fatalf("got %v %v", r, ok)
	}
	for name, limit := range map[string]kukeonv1.CgroupValue{
		"max":    {State: kukeonv1.CgroupValueMax, Raw: "max"},
		"absent": {State: kukeonv1.CgroupValueAbsent},
		"zero":   n(0),
	} {
		if _, ok := cgroupinspect.MemoryRatio(n(50), limit); ok {
			t.Fatalf("%s: a limit that is not a positive number has no ratio", name)
		}
	}
	if _, ok := cgroupinspect.MemoryRatio(kukeonv1.CgroupValue{State: kukeonv1.CgroupValueUnreadable}, n(1)); ok {
		t.Fatal("unreadable current has no ratio")
	}
}

func machine(cpus, memTotalKiB string) fstest.MapFS {
	return fstest.MapFS{
		"sys/devices/system/cpu/online": file(cpus),
		"proc/meminfo":                  file("MemTotal:       " + memTotalKiB + " kB\nMemFree:  1 kB\n"),
	}
}

func TestHostCapacity_Machine(t *testing.T) {
	cgroups := fstest.MapFS{
		"cpuset.cpus.effective": file("0-7\n"),
		"kukeon/cpu.max":        file("max 100000\n"),
		"kukeon/memory.max":     file("max\n"),
	}
	got := cgroupinspect.HostCapacity(machine("0-7\n", "16384"), cgroups, "/kukeon", 1)
	if got.CPUs == nil || *got.CPUs != 8 || got.MemoryBytes == nil || *got.MemoryBytes != 16384*1024 {
		t.Fatalf("got %+v", got)
	}
	if got.Source != kukeonv1.UsageSourceHost || got.CPUsSource != kukeonv1.UsageSourceHost ||
		got.MemorySource != kukeonv1.UsageSourceHost {
		t.Fatalf("sources: %+v", got)
	}
}

// In nested mode the mountpoint is the enclosing container's cgroup: its
// limits bound everything under kukeon's root.
func TestHostCapacity_NestedLimits(t *testing.T) {
	cgroups := fstest.MapFS{
		"cpu.max":               file("150000 100000\n"),
		"cpuset.cpus.effective": file("0-3\n"),
		"memory.max":            file("1073741824\n"),
		"kukeon-dev/memory.max": file("max\n"),
	}
	got := cgroupinspect.HostCapacity(machine("0-15\n", "33554432"), cgroups, "/kukeon-dev", 0)
	if got.CPUs == nil || *got.CPUs != 1.5 {
		t.Fatalf("cpus: want the 1.5 CPU quota, got %+v", got.CPUs)
	}
	if got.MemoryBytes == nil || *got.MemoryBytes != 1073741824 {
		t.Fatalf("memory: %+v", got.MemoryBytes)
	}
	if got.Source != kukeonv1.UsageSourceCgroup || got.CPUsSource != kukeonv1.UsageSourceCgroup ||
		got.MemorySource != kukeonv1.UsageSourceCgroup {
		t.Fatalf("sources: %+v", got)
	}
}

func TestHostCapacity_TightestLevelWins(t *testing.T) {
	cgroups := fstest.MapFS{
		"memory.max":              file("8589934592\n"),
		"outer/memory.max":        file("2147483648\n"),
		"outer/kukeon/memory.max": file("4294967296\n"),
		"outer/kukeon/cpu.max":    file("400000 100000\n"),
		"outer/cpuset.cpus.effective": file(
			"0,2\n",
		),
	}
	got := cgroupinspect.HostCapacity(machine("0-7", "16777216"), cgroups, "/outer/kukeon", 0)
	if got.MemoryBytes == nil || *got.MemoryBytes != 2147483648 {
		t.Fatalf("memory: want the outer limit, got %+v", got.MemoryBytes)
	}
	if got.CPUs == nil || *got.CPUs != 2 {
		t.Fatalf("cpus: want the two-CPU cpuset, got %+v", got.CPUs)
	}
}

// Only one value from a cgroup: Source says cgroup, each value names its own.
func TestHostCapacity_MixedSources(t *testing.T) {
	cgroups := fstest.MapFS{"kukeon/memory.max": file("1048576\n")}
	got := cgroupinspect.HostCapacity(machine("0-1", "4096"), cgroups, "/kukeon", 0)
	if got.Source != kukeonv1.UsageSourceCgroup || got.CPUsSource != kukeonv1.UsageSourceHost ||
		got.MemorySource != kukeonv1.UsageSourceCgroup {
		t.Fatalf("got %+v", got)
	}
}

func TestHostCapacity_Unknown(t *testing.T) {
	got := cgroupinspect.HostCapacity(fstest.MapFS{}, fstest.MapFS{}, "/kukeon", 0)
	if got.CPUs != nil || got.MemoryBytes != nil || got.CPUsSource != "" || got.MemorySource != "" {
		t.Fatalf("want unknown, never 0: %+v", got)
	}
	if got = cgroupinspect.HostCapacity(fstest.MapFS{}, fstest.MapFS{}, "/kukeon", 4); got.CPUs == nil ||
		*got.CPUs != 4 || got.CPUsSource != kukeonv1.UsageSourceHost {
		t.Fatalf("fallback CPUs: %+v", got)
	}
}

func TestHostCapacity_CPUList(t *testing.T) {
	for list, want := range map[string]float64{"0": 1, "0-3,6,8-9": 7, "0-63\n": 64} {
		got := cgroupinspect.HostCapacity(machine(list, "1"), fstest.MapFS{}, "/kukeon", 0)
		if got.CPUs == nil || *got.CPUs != want {
			t.Fatalf("%q: got %+v, want %v", list, got.CPUs, want)
		}
	}
	if got := cgroupinspect.HostCapacity(machine("bogus", "1"), fstest.MapFS{}, "/kukeon", 0); got.CPUs != nil {
		t.Fatalf("unparseable list: %+v", got.CPUs)
	}
}
