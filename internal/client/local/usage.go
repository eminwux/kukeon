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
	"io/fs"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/eminwux/kukeon/internal/cgroupinspect"
	"github.com/eminwux/kukeon/internal/consts"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// GetUsageSummary implements kukeonv1.Client (issue #2022). It lists every
// realm and cell once and reads their cgroups under the daemon's cgroup
// mountpoint. Each cgroup accounts for everything below it, so the total is
// the root of kukeon's cgroup tree and nothing is summed.
func (c *Client) GetUsageSummary(ctx context.Context) (kukeonv1.GetUsageSummaryResult, error) {
	mountpoint, err := c.ctrl.CgroupMountpoint()
	if err != nil {
		return kukeonv1.GetUsageSummaryResult{}, err
	}
	realms, err := c.ListRealms(ctx)
	if err != nil {
		return kukeonv1.GetUsageSummaryResult{}, err
	}
	// Empty coordinates list the cells of every realm, space and stack.
	cells, err := c.ListCells(ctx, "", "", "")
	if err != nil {
		return kukeonv1.GetUsageSummaryResult{}, err
	}
	return summarizeUsage(ctx, usageSources{
		cgroups:      os.DirFS(mountpoint),
		sys:          os.DirFS("/"),
		root:         consts.KukeonCgroupRoot,
		fallbackCPUs: runtime.NumCPU(),
		now:          time.Now,
	}, realms, cells)
}

// usageSources is what summarizeUsage reads besides the documents: the
// cgroup filesystem, the root filesystem for the machine's capacity, and the
// root of kukeon's cgroup tree.
type usageSources struct {
	cgroups      fs.FS
	sys          fs.FS
	root         string
	fallbackCPUs int
	now          func() time.Time
}

func summarizeUsage(
	ctx context.Context, src usageSources, realms []v1beta1.RealmDoc, cells []v1beta1.CellDoc,
) (kukeonv1.GetUsageSummaryResult, error) {
	out := kukeonv1.GetUsageSummaryResult{
		ReadAt: src.now().UTC(),
		Host:   cgroupinspect.HostCapacity(src.sys, src.cgroups, src.root, src.fallbackCPUs),
		Realms: make([]kukeonv1.UsageRealm, 0, len(realms)),
		Cells:  make([]kukeonv1.UsageCell, 0, len(cells)),
	}
	total := readTotal(src.cgroups, src.root)
	out.Total = kukeonv1.UsageTotal{
		CgroupPath: src.root, Exists: total.exists, MemoryCurrent: total.memory, CPUUsageUsec: total.cpu,
	}
	for _, realm := range realms {
		path := strings.TrimSpace(realm.Status.CgroupPath)
		got := readTotal(src.cgroups, path)
		out.Realms = append(out.Realms, kukeonv1.UsageRealm{
			Name: realm.Metadata.Name, CgroupPath: path,
			Exists: got.exists, MemoryCurrent: got.memory, CPUUsageUsec: got.cpu,
		})
	}
	sort.Slice(out.Realms, func(i, j int) bool { return out.Realms[i].Name < out.Realms[j].Name })
	for _, cell := range cells {
		if err := ctx.Err(); err != nil {
			return kukeonv1.GetUsageSummaryResult{}, err
		}
		out.Cells = append(out.Cells, cellUsage(src.cgroups, cell))
	}
	sort.Slice(out.Cells, func(i, j int) bool { return scopeKey(out.Cells[i].Scope) < scopeKey(out.Cells[j].Scope) })
	return out, nil
}

type totalReading struct {
	exists bool
	memory *kukeonv1.CgroupValue
	cpu    *kukeonv1.CgroupValue
}

// readTotal reads memory.current and cpu.stat of path; a path not recorded
// yet reads as a missing cgroup.
func readTotal(cgroups fs.FS, path string) totalReading {
	if strings.TrimSpace(path) == "" {
		return totalReading{}
	}
	u := cgroupinspect.ReadUsage(cgroups, path, cgroupinspect.UsageFiles{})
	if !u.Exists {
		return totalReading{}
	}
	return totalReading{exists: true, memory: &u.MemoryCurrent, cpu: &u.CPUUsageUsec}
}

func cellUsage(cgroups fs.FS, cell v1beta1.CellDoc) kukeonv1.UsageCell {
	scope := kukeonv1.CgroupScope{
		Kind:  kukeonv1.CgroupKindCell,
		Realm: cell.Spec.RealmID,
		Space: cell.Spec.SpaceID,
		Stack: cell.Spec.StackID,
		Cell:  cell.Metadata.Name,
	}
	out := kukeonv1.UsageCell{Scope: scope, CgroupPath: strings.TrimSpace(cell.Status.CgroupPath)}
	if out.CgroupPath == "" {
		return out
	}
	u := cgroupinspect.ReadUsage(cgroups, out.CgroupPath, cgroupinspect.UsageFiles{MemoryMax: true, CPUMax: true})
	if !u.Exists {
		return out
	}
	out.Exists = true
	out.MemoryCurrent, out.MemoryMax = &u.MemoryCurrent, &u.MemoryMax
	out.CPUUsageUsec, out.CPUMax = &u.CPUUsageUsec, &u.CPUMax
	out.Tightest = tightestContainer(cgroups, cell, scope)
	return out
}

// tightestContainer returns the container of cell whose memory.current /
// memory.max is highest among those with a memory limit, or nil when none
// has one. Cells rarely carry a limit of their own: kukeon writes memory
// limits per container.
func tightestContainer(cgroups fs.FS, cell v1beta1.CellDoc, scope kukeonv1.CgroupScope) *kukeonv1.UsageContainer {
	var best *kukeonv1.UsageContainer
	bestRatio := -1.0
	for _, container := range cell.Spec.Containers {
		path, err := containerCgroupPath(cell, container, scope.Space, scope.Stack, scope.Cell)
		if err != nil || path == "" {
			continue
		}
		u := cgroupinspect.ReadUsage(cgroups, path, cgroupinspect.UsageFiles{MemoryMax: true, NoCPU: true})
		if !u.Exists {
			continue
		}
		ratio, ok := cgroupinspect.MemoryRatio(u.MemoryCurrent, u.MemoryMax)
		if !ok || ratio <= bestRatio {
			continue
		}
		bestRatio = ratio
		best = &kukeonv1.UsageContainer{
			Container: container.ID, MemoryCurrent: u.MemoryCurrent, MemoryMax: u.MemoryMax,
		}
	}
	return best
}

func scopeKey(s kukeonv1.CgroupScope) string {
	return s.Realm + "\x00" + s.Space + "\x00" + s.Stack + "\x00" + s.Cell
}
