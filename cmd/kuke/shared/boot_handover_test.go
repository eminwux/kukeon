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

package shared

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/sbsh/pkg/attach"
)

// scriptedSessions returns a session func that ends with each error in turn.
func scriptedSessions(errs ...error) (func(context.Context) error, *int) {
	n := 0
	return func(context.Context) error {
		err := errs[n]
		n++
		return err
	}, &n
}

func always(v bool) BootCheck { return func(context.Context, time.Time) bool { return v } }

func TestAttachAcrossBoot(t *testing.T) {
	prevBackoff := bootHandoverBackoff
	bootHandoverBackoff = time.Millisecond
	t.Cleanup(func() { bootHandoverBackoff = prevBackoff })

	cases := []struct {
		name      string
		wasBoot   BootCheck
		errs      []error
		want      error
		sessions  int
		wantReset bool
	}{
		{
			name: "detach is final", wasBoot: always(true),
			errs: []error{attach.ErrDetached}, want: attach.ErrDetached, sessions: 1,
		},
		{
			name: "workload peer close is final", wasBoot: always(false),
			errs: []error{attach.ErrPeerClosed}, want: attach.ErrPeerClosed, sessions: 1,
		},
		{
			name: "boot hands over to the workload", wasBoot: func() BootCheck {
				calls := 0
				return func(context.Context, time.Time) bool { calls++; return calls == 1 }
			}(),
			errs:     []error{attach.ErrPeerClosed, errdefs.ErrAttachStaleSocket, attach.ErrDetached},
			want:     attach.ErrDetached,
			sessions: 3, wantReset: true,
		},
		{
			name: "setup failed and the container exited", wasBoot: always(true),
			errs:     []error{attach.ErrPeerClosed, errdefs.ErrAttachTaskNotRunning},
			want:     attach.ErrPeerClosed,
			sessions: 2, wantReset: true,
		},
		{
			name: "an error after the boot terminal surfaces", wasBoot: always(true),
			errs:     []error{attach.ErrPeerClosed, errdefs.ErrAttachPermissionDenied},
			want:     errdefs.ErrAttachPermissionDenied,
			sessions: 2, wantReset: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			session, n := scriptedSessions(tc.errs...)
			var term bytes.Buffer
			err := AttachAcrossBoot(context.Background(), tc.wasBoot, session, &term)
			if !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
			if *n != tc.sessions {
				t.Errorf("sessions = %d, want %d", *n, tc.sessions)
			}
			if got := term.String() == bootResetSequence; got != tc.wantReset {
				t.Errorf("terminal reset written = %q, want reset %v", term.String(), tc.wantReset)
			}
		})
	}
}

func TestAttachAcrossBootGapBudget(t *testing.T) {
	prevBudget, prevBackoff := BootHandoverBudget, bootHandoverBackoff
	BootHandoverBudget, bootHandoverBackoff = 50*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { BootHandoverBudget, bootHandoverBackoff = prevBudget, prevBackoff })
	first := true
	session := func(context.Context) error {
		if first {
			first = false
			return attach.ErrPeerClosed
		}
		return errdefs.ErrAttachStaleSocket
	}
	err := AttachAcrossBoot(context.Background(), func(context.Context, time.Time) bool { return true },
		session, &bytes.Buffer{})
	if !errors.Is(err, errdefs.ErrAttachStaleSocket) {
		t.Fatalf("err = %v, want the stale socket once the budget is spent", err)
	}
}

func TestSupervisorWasBoot(t *testing.T) {
	start := time.Unix(1000, 0)
	boot := []v1beta1.SupervisorTerminalStatus{{ID: "boot"}, {ID: "main"}}
	cases := []struct {
		name string
		s    *v1beta1.SupervisorStatus
		want bool
	}{
		{name: "no supervisor", s: nil},
		{name: "no boot terminal", s: &v1beta1.SupervisorStatus{
			Phase: v1beta1.SupervisorPhaseRunning, PhaseSince: start.Add(time.Second),
			Terminals: []v1beta1.SupervisorTerminalStatus{{ID: "main"}},
		}},
		{name: "workload started after the session", want: true, s: &v1beta1.SupervisorStatus{
			Phase: v1beta1.SupervisorPhaseRunning, PhaseSince: start.Add(time.Second), Terminals: boot,
		}},
		{name: "workload started before the session", s: &v1beta1.SupervisorStatus{
			Phase: v1beta1.SupervisorPhaseRunning, PhaseSince: start.Add(-time.Second), Terminals: boot,
		}},
		{name: "still setting up", want: true, s: &v1beta1.SupervisorStatus{
			Phase: v1beta1.SupervisorPhaseStages, Terminals: boot[:1],
		}},
		{name: "supervisor exited", s: &v1beta1.SupervisorStatus{
			Phase: v1beta1.SupervisorPhaseStages, Terminals: boot[:1], Exit: &v1beta1.SupervisorExit{Code: 1},
		}},
		{name: "phase exited", s: &v1beta1.SupervisorStatus{
			Phase: v1beta1.SupervisorPhaseExited, PhaseSince: start.Add(time.Second), Terminals: boot,
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := supervisorWasBoot(tc.s, start); got != tc.want {
				t.Errorf("supervisorWasBoot = %v, want %v", got, tc.want)
			}
		})
	}
}

type fakeCellClient struct {
	kukeonv1.FakeClient

	res  kukeonv1.GetCellResult
	err  error
	got  v1beta1.CellDoc
	hits int
}

func (f *fakeCellClient) GetCell(_ context.Context, doc v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
	f.hits++
	f.got = doc
	return f.res, f.err
}

func TestSessionWasBootReadsTheContainer(t *testing.T) {
	start := time.Unix(1000, 0)
	fc := &fakeCellClient{}
	fc.res.Cell.Status.Containers = []v1beta1.ContainerStatus{
		{Name: "other"},
		{Name: "work", Supervisor: &v1beta1.SupervisorStatus{
			Phase: v1beta1.SupervisorPhaseRunning, PhaseSince: start.Add(time.Second),
			Terminals: []v1beta1.SupervisorTerminalStatus{{ID: "boot"}, {ID: "main"}},
		}},
	}
	d := NewTerminalDialer(fc, v1beta1.ContainerDoc{
		Metadata: v1beta1.ContainerMetadata{Name: "work"},
		Spec:     v1beta1.ContainerSpec{ID: "work", RealmID: "r", SpaceID: "s", StackID: "st", CellID: "c"},
	})
	if !d.SessionWasBoot(context.Background(), start) {
		t.Error("SessionWasBoot = false, want true")
	}
	if fc.got.Metadata.Name != "c" || fc.got.Spec.RealmID != "r" || fc.got.Spec.StackID != "st" {
		t.Errorf("GetCell doc = %+v", fc.got)
	}
	fc.err = errors.New("daemon down")
	if d.SessionWasBoot(context.Background(), start) {
		t.Error("SessionWasBoot = true on a GetCell error")
	}
}
