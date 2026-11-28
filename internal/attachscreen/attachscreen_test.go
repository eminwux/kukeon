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

package attachscreen

import (
	"testing"
	"time"

	"github.com/eminwux/kukeon/internal/termanim"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

func cellWith(state v1beta1.CellState, containers ...v1beta1.ContainerStatus) kukeonv1.GetCellResult {
	var get kukeonv1.GetCellResult
	get.MetadataExists = true
	get.RootContainerTaskRunning = true
	get.Cell.Metadata.Name = "web"
	get.Cell.Spec.RealmID, get.Cell.Spec.SpaceID, get.Cell.Spec.StackID = "default", "dev", "app"
	get.Cell.Spec.Containers = []v1beta1.ContainerSpec{
		{ID: "root", Root: true},
		{ID: "work", Attachable: true, Image: "alpine:3"},
	}
	get.Cell.Status.State = state
	get.Cell.Status.Containers = containers
	return get
}

func supervisor(phase v1beta1.SupervisorPhase) *v1beta1.SupervisorStatus {
	return &v1beta1.SupervisorStatus{Phase: phase, Current: "app"}
}

func TestContainer(t *testing.T) {
	get := cellWith(v1beta1.CellStateReady)
	if got := Container(get.Cell, " other "); got != "other" {
		t.Errorf("explicit = %q", got)
	}
	if got := Container(get.Cell, ""); got != "work" {
		t.Errorf("only attachable = %q", got)
	}
	get.Cell.Spec.Containers = append(get.Cell.Spec.Containers, v1beta1.ContainerSpec{ID: "two", Attachable: true})
	if got := Container(get.Cell, ""); got != "" {
		t.Errorf("ambiguous = %q, want empty", got)
	}
	get.Cell.Spec.Tty = &v1beta1.CellTty{Default: "two"}
	if got := Container(get.Cell, ""); got != "two" {
		t.Errorf("tty default = %q", got)
	}
}

func TestAssess(t *testing.T) {
	ready := v1beta1.ContainerStatus{Name: "work", State: v1beta1.ContainerStateReady}
	cases := []struct {
		name      string
		get       kukeonv1.GetCellResult
		container string // "work" when empty
		skipBoot  bool
		want      Readiness
	}{
		{name: "missing cell", get: kukeonv1.GetCellResult{}, want: Refused},
		{name: "pending cell", get: cellWith(v1beta1.CellStatePending), want: Waiting},
		{name: "stopped cell", get: cellWith(v1beta1.CellStateStopped), want: Refused},
		{name: "exited cell", get: cellWith(v1beta1.CellStateExited), want: Refused},
		{name: "no container status yet", get: cellWith(v1beta1.CellStateReady), want: Waiting},
		{
			name:      "container not in the cell",
			get:       cellWith(v1beta1.CellStateReady),
			container: "wrok",
			want:      Refused,
		},
		{
			name:      "container not in the cell, another running",
			get:       cellWith(v1beta1.CellStateReady, ready),
			container: "wrok",
			want:      Refused,
		},
		{
			name: "container not created",
			get: cellWith(v1beta1.CellStateReady,
				v1beta1.ContainerStatus{Name: "work", State: v1beta1.ContainerStateNotCreated}),
			want: Waiting,
		},
		{name: "running", get: cellWith(v1beta1.CellStateReady, ready), want: Attachable},
		{name: "degraded cell, running container", get: cellWith(v1beta1.CellStateDegraded, ready), want: Attachable},
		{
			name: "container exited",
			get: cellWith(v1beta1.CellStateReady,
				v1beta1.ContainerStatus{Name: "work", State: v1beta1.ContainerStateExited}),
			want: Refused,
		},
		{
			name: "setting up, boot screen shown",
			get: cellWith(v1beta1.CellStateReady, v1beta1.ContainerStatus{
				Name: "work", State: v1beta1.ContainerStateReady, Supervisor: supervisor(v1beta1.SupervisorPhaseRepos),
			}),
			want: Attachable,
		},
		{
			name: "setting up, boot screen skipped",
			get: cellWith(v1beta1.CellStateReady, v1beta1.ContainerStatus{
				Name: "work", State: v1beta1.ContainerStateReady, Supervisor: supervisor(v1beta1.SupervisorPhaseStages),
			}),
			skipBoot: true,
			want:     Waiting,
		},
		{
			name: "workload running, boot screen skipped",
			get: cellWith(v1beta1.CellStateReady, v1beta1.ContainerStatus{
				Name: "work", State: v1beta1.ContainerStateReady, Supervisor: supervisor(v1beta1.SupervisorPhaseRunning),
			}),
			skipBoot: true,
			want:     Attachable,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			container := tc.container
			if container == "" {
				container = "work"
			}
			if got := Assess(tc.get, container, tc.skipBoot); got != tc.want {
				t.Errorf("Assess = %v, want %v", got, tc.want)
			}
		})
	}
	diverged := cellWith(v1beta1.CellStateReady, ready)
	diverged.RootContainerTaskRunning = false
	if got := Assess(diverged, "work", false); got != Refused {
		t.Errorf("diverged cell = %v, want Refused", got)
	}
}

func TestStatus(t *testing.T) {
	now := time.Unix(2000, 0)
	pending := Status(cellWith(v1beta1.CellStatePending).Cell, "work", now)
	if pending.Phase != "Pending" || pending.Cell != "web" || pending.Image != "alpine:3" ||
		pending.Realm != "default" || pending.Container != "work" {
		t.Errorf("pending = %+v", pending)
	}
	created := Status(cellWith(v1beta1.CellStateReady).Cell, "work", now)
	if created.Phase != "Created" {
		t.Errorf("no container status: phase %q, want Created", created.Phase)
	}
	stages := Status(cellWith(v1beta1.CellStateReady, v1beta1.ContainerStatus{
		Name: "work", State: v1beta1.ContainerStateReady, StartTime: now.Add(-time.Minute),
		Supervisor: &v1beta1.SupervisorStatus{Phase: v1beta1.SupervisorPhaseStages, Current: "1"},
	}).Cell, "work", now)
	if stages.Phase != "Stages" || stages.Step != "stage 1" || stages.Uptime != time.Minute {
		t.Errorf("stages = %+v", stages)
	}
}

func TestExitStatus(t *testing.T) {
	const hint = "kuke attach web"
	ready := cellWith(v1beta1.CellStateReady, v1beta1.ContainerStatus{Name: "work", State: v1beta1.ContainerStateReady})
	if st := ExitStatus(ready, "work", EndDetached, hint); st.Outcome != termanim.OutcomeDetached || st.Hint != hint {
		t.Errorf("detached = %+v", st)
	}
	if st := ExitStatus(ready, "work", EndError, hint); st.Outcome != termanim.OutcomeConnectionLost || st.Hint != "" {
		t.Errorf("error = %+v", st)
	}
	exited := cellWith(v1beta1.CellStateExited,
		v1beta1.ContainerStatus{Name: "work", State: v1beta1.ContainerStateError, ExitCode: 3})
	st := ExitStatus(exited, "work", EndPeerClosed, hint)
	if st.Outcome != termanim.OutcomeExited || st.ExitCode == nil || *st.ExitCode != 3 || st.Hint != "" {
		t.Errorf("exited = %+v", st)
	}
	stopped := cellWith(v1beta1.CellStateStopped,
		v1beta1.ContainerStatus{Name: "work", State: v1beta1.ContainerStateStopped})
	if st = ExitStatus(stopped, "work", EndPeerClosed, hint); st.Outcome != termanim.OutcomeStopped {
		t.Errorf("stopped = %+v", st)
	}
	if st = ExitStatus(ready, "work", EndPeerClosed, hint); st.Outcome != termanim.OutcomeExited || st.ExitCode != nil {
		t.Errorf("exit not recorded yet = %+v", st)
	}
}

func TestEnded(t *testing.T) {
	if !Ended(kukeonv1.GetCellResult{}, "work") {
		t.Error("missing cell not ended")
	}
	if Ended(cellWith(v1beta1.CellStateReady,
		v1beta1.ContainerStatus{Name: "work", State: v1beta1.ContainerStateReady}), "work") {
		t.Error("running container ended")
	}
	if !Ended(cellWith(v1beta1.CellStateReady,
		v1beta1.ContainerStatus{Name: "work", State: v1beta1.ContainerStateExited}), "work") {
		t.Error("exited container not ended")
	}
}
