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

package cgroupinspect

import (
	"errors"
	"io/fs"
	"path"
	"strconv"
	"strings"

	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

// Usage is the memory and CPU of one cgroup (issue #2022). The values are
// zero when Exists is false. MemoryMax and CPUMax are read only when asked for.
type Usage struct {
	Exists        bool
	MemoryCurrent kukeonv1.CgroupValue
	CPUUsageUsec  kukeonv1.CgroupValue
	MemoryMax     kukeonv1.CgroupValue
	CPUMax        kukeonv1.CgroupCPUMax
}

// UsageFiles selects the interface files ReadUsage reads besides
// memory.current and cpu.stat.
type UsageFiles struct {
	MemoryMax bool
	CPUMax    bool
	// NoCPU skips cpu.stat, for a container read that needs memory only.
	NoCPU bool
}

// ReadUsage reads the usage of the cgroup at group under fsys (rooted at the
// cgroup mountpoint). It never fails: a cgroup that does not exist, or that
// disappears during the read, reports Exists false, and a cgroup kukeond
// cannot stat for another reason is read anyway, so its values say
// unreadable.
func ReadUsage(fsys fs.FS, group string, files UsageFiles) Usage {
	dir := FSPath(group)
	if gone(fsys, dir) {
		return Usage{}
	}
	r := reader{fsys: fsys, dir: dir}
	out := Usage{Exists: true, MemoryCurrent: r.value("memory.current")}
	if !files.NoCPU {
		out.CPUUsageUsec = r.keyed("cpu.stat").get("usage_usec")
	}
	if files.MemoryMax {
		out.MemoryMax = r.value("memory.max")
	}
	if files.CPUMax {
		out.CPUMax = r.cpuMax("cpu.max")
	}
	// A cgroup removed between the stat and the reads leaves its files
	// absent; report it missing rather than as a cgroup without values.
	if out.MemoryCurrent.State == kukeonv1.CgroupValueAbsent && gone(fsys, dir) {
		return Usage{}
	}
	return out
}

// gone reports whether dir is known not to be a cgroup directory.
func gone(fsys fs.FS, dir string) bool {
	info, err := fs.Stat(fsys, dir)
	if err != nil {
		return errors.Is(err, fs.ErrNotExist)
	}
	return !info.IsDir()
}

// MemoryRatio returns memory.current / memory.max when both are numbers and
// the limit is above zero. A limit of "max", absent or unreadable is no limit.
func MemoryRatio(current, limit kukeonv1.CgroupValue) (float64, bool) {
	if current.State != kukeonv1.CgroupValueSet || current.Value == nil ||
		limit.State != kukeonv1.CgroupValueSet || limit.Value == nil || *limit.Value <= 0 {
		return 0, false
	}
	return float64(*current.Value) / float64(*limit.Value), true
}

// HostCapacity reads the CPUs and memory kukeon's cgroup tree, rooted at
// root, can use: the machine's, or the tightest cpu.max,
// cpuset.cpus.effective or memory.max on root and every cgroup above it up
// to the mountpoint, whichever is smaller. In nested mode the mountpoint is
// the enclosing container's cgroup, so its limits apply. sys is rooted at
// "/" (proc/meminfo, sys/devices/system/cpu/online) and cgroups at the cgroup
// mountpoint. fallbackCPUs stands in for the machine's CPU count when the
// online CPU list cannot be read; zero or less means unknown.
func HostCapacity(sys, cgroups fs.FS, root string, fallbackCPUs int) kukeonv1.UsageHost {
	var machineCPUs *float64
	if n, ok := onlineCPUs(sys); ok {
		machineCPUs = floatPtr(float64(n))
	} else if fallbackCPUs > 0 {
		machineCPUs = floatPtr(float64(fallbackCPUs))
	}
	machineMemory := memTotal(sys)
	limitCPUs, limitMemory := cgroupLimits(cgroups, root)

	host := kukeonv1.UsageHost{Source: kukeonv1.UsageSourceHost}
	host.CPUs, host.CPUsSource = machineCPUs, kukeonv1.UsageSourceHost
	if limitCPUs != nil && (machineCPUs == nil || *limitCPUs < *machineCPUs) {
		host.CPUs, host.CPUsSource = limitCPUs, kukeonv1.UsageSourceCgroup
	}
	if host.CPUs == nil {
		host.CPUsSource = ""
	}
	host.MemoryBytes, host.MemorySource = machineMemory, kukeonv1.UsageSourceHost
	if limitMemory != nil && (machineMemory == nil || *limitMemory < *machineMemory) {
		host.MemoryBytes, host.MemorySource = limitMemory, kukeonv1.UsageSourceCgroup
	}
	if host.MemoryBytes == nil {
		host.MemorySource = ""
	}
	if host.CPUsSource == kukeonv1.UsageSourceCgroup || host.MemorySource == kukeonv1.UsageSourceCgroup {
		host.Source = kukeonv1.UsageSourceCgroup
	}
	return host
}

// cgroupLimits returns the tightest CPU and memory limits on root and its
// ancestors; nil means no level sets one.
func cgroupLimits(cgroups fs.FS, root string) (*float64, *int64) {
	var cpus *float64
	var memory *int64
	dir := FSPath(root)
	for {
		r := reader{fsys: cgroups, dir: dir}
		if q := r.cpuMax("cpu.max"); q.State == kukeonv1.CgroupValueSet && q.QuotaMicros != nil &&
			q.PeriodMicros != nil && *q.PeriodMicros > 0 {
			cpus = minFloat(cpus, float64(*q.QuotaMicros)/float64(*q.PeriodMicros))
		}
		if raw, state := r.read("cpuset.cpus.effective"); state == kukeonv1.CgroupValueSet {
			if n, ok := countCPUList(raw); ok {
				cpus = minFloat(cpus, float64(n))
			}
		}
		if m := r.value("memory.max"); m.State == kukeonv1.CgroupValueSet && m.Value != nil {
			if memory == nil || *m.Value < *memory {
				memory = m.Value
			}
		}
		if dir == "." {
			return cpus, memory
		}
		dir = path.Dir(dir)
	}
}

// onlineCPUs counts the machine's online CPUs.
func onlineCPUs(sys fs.FS) (int, bool) {
	data, err := fs.ReadFile(sys, "sys/devices/system/cpu/online")
	if err != nil {
		return 0, false
	}
	return countCPUList(string(data))
}

// bytesPerKiB converts /proc/meminfo's kB, which are KiB.
const bytesPerKiB = 1024

// memTotal reads MemTotal from /proc/meminfo, in bytes.
func memTotal(sys fs.FS) *int64 {
	data, err := fs.ReadFile(sys, "proc/meminfo")
	if err != nil {
		return nil
	}
	for _, line := range strings.Split(string(data), "\n") {
		key, rest, ok := strings.Cut(line, ":")
		if !ok || key != "MemTotal" {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			return nil
		}
		kib, parseErr := strconv.ParseInt(fields[0], 10, 64)
		if parseErr != nil || kib <= 0 {
			return nil
		}
		bytes := kib * bytesPerKiB
		return &bytes
	}
	return nil
}

// countCPUList counts the CPUs of a kernel CPU list such as "0-3,6,8-9".
func countCPUList(raw string) (int, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false
	}
	total := 0
	for _, part := range strings.Split(raw, ",") {
		lo, hi, isRange := strings.Cut(strings.TrimSpace(part), "-")
		first, err := strconv.Atoi(lo)
		if err != nil {
			return 0, false
		}
		last := first
		if isRange {
			if last, err = strconv.Atoi(hi); err != nil || last < first {
				return 0, false
			}
		}
		total += last - first + 1
	}
	return total, total > 0
}

func floatPtr(v float64) *float64 { return &v }

func minFloat(cur *float64, v float64) *float64 {
	if cur == nil || v < *cur {
		return floatPtr(v)
	}
	return cur
}
