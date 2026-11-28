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

package runner

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/eminwux/kukeon/internal/kukettynotify"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

func notifyTestContainer(id string, attachable bool) intmodel.ContainerSpec {
	return intmodel.ContainerSpec{
		ID: id, Attachable: attachable,
		RealmName: "r", SpaceName: "s", StackName: "st", CellName: "dev",
	}
}

func notifyTestStatus(id string, state intmodel.ContainerState, attachers ...string) intmodel.ContainerStatus {
	return intmodel.ContainerStatus{
		ID: id, Name: id, State: state,
		Supervisor: &v1beta1.SupervisorStatus{
			Terminals: []v1beta1.SupervisorTerminalStatus{{ID: "main", Attachers: attachers}},
		},
	}
}

type recordedNotice struct {
	socket string
	args   kukettynotify.NotifyArgs
}

func recordingNotifier(delay time.Duration) (terminalNotifier, func() []recordedNotice) {
	var mu sync.Mutex
	var got []recordedNotice
	return func(ctx context.Context, socket string, args kukettynotify.NotifyArgs) error {
			mu.Lock()
			got = append(got, recordedNotice{socket, args})
			mu.Unlock()
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				return ctx.Err()
			}
			return nil
		}, func() []recordedNotice {
			mu.Lock()
			defer mu.Unlock()
			return slices.Clone(got)
		}
}

func TestNotifyCellTerminals_SkipsWithoutAttachers(t *testing.T) {
	cell := intmodel.Cell{
		Metadata: intmodel.CellMetadata{Name: "dev"},
		Spec: intmodel.CellSpec{Containers: []intmodel.ContainerSpec{
			notifyTestContainer("idle", true),
			notifyTestContainer("plain", false),
			notifyTestContainer("stopped", true),
			notifyTestContainer("nosupervisor", true),
		}},
		Status: intmodel.CellStatus{Containers: []intmodel.ContainerStatus{
			notifyTestStatus("idle", intmodel.ContainerStateReady),
			notifyTestStatus("plain", intmodel.ContainerStateReady, "a"),
			notifyTestStatus("stopped", intmodel.ContainerStateStopped, "a"),
			{ID: "nosupervisor", Name: "nosupervisor", State: intmodel.ContainerStateReady},
		}},
	}
	r := newTestRunner(t)
	notify, got := recordingNotifier(time.Second)
	r.notifyTerminal = notify
	start := time.Now()
	r.NotifyCellTerminals(cell, kukettynotify.NotifyArgs{Event: kukettynotify.EventStopping})
	if d := time.Since(start); d > 50*time.Millisecond {
		t.Errorf("a cell nobody watches cost %v", d)
	}
	if n := len(got()); n != 0 {
		t.Errorf("notified %d terminals, want none: %+v", n, got())
	}
}

func TestNotifyCellTerminals_NotifiesAttachedAtOnce(t *testing.T) {
	runPath := t.TempDir()
	cell := intmodel.Cell{
		Metadata: intmodel.CellMetadata{Name: "dev"},
		Spec: intmodel.CellSpec{Containers: []intmodel.ContainerSpec{
			notifyTestContainer("work", true),
			notifyTestContainer("side", true),
		}},
		Status: intmodel.CellStatus{Containers: []intmodel.ContainerStatus{
			notifyTestStatus("work", intmodel.ContainerStateReady, "a"),
			notifyTestStatus("side", intmodel.ContainerStateReady, "b", "c"),
		}},
	}
	r := newTestRunner(t)
	r.opts.RunPath = runPath
	notify, got := recordingNotifier(800 * time.Millisecond)
	r.notifyTerminal = notify
	start := time.Now()
	r.NotifyCellTerminals(cell, kukettynotify.NotifyArgs{Event: kukettynotify.EventOutOfSync, Reason: "x\x1by"})
	if d := time.Since(start); d > 1200*time.Millisecond {
		t.Errorf("two slow terminals took %v: they were not notified at once", d)
	}
	calls := got()
	if len(calls) != 2 {
		t.Fatalf("got %d calls, want 2", len(calls))
	}
	want := []string{
		fs.ContainerSocketSymlinkPath(runPath, "r", "s", "st", "dev", "work"),
		fs.ContainerSocketSymlinkPath(runPath, "r", "s", "st", "dev", "side"),
	}
	for _, c := range calls {
		if !slices.Contains(want, c.socket) {
			t.Errorf("notified %s, want one of %v", c.socket, want)
		}
		if c.args.Event != kukettynotify.EventOutOfSync || c.args.Reason != "xy" {
			t.Errorf("args %+v", c.args)
		}
	}
}

// TestNotifyCellTerminals_BoundedAgainstSilentSocket pins the teardown
// bound: a kuketty that accepts the connection and never answers, and a
// notifier that ignores its context, delay the caller by at most
// kukettynotify.Timeout.
func TestNotifyCellTerminals_BoundedAgainstSilentSocket(t *testing.T) {
	runPath := t.TempDir()
	spec := notifyTestContainer("work", true)
	socket := fs.ContainerSocketSymlinkPath(runPath, "r", "s", "st", "dev", "work")
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		var held []net.Conn // accepted, never answered
		defer func() {
			for _, c := range held {
				_ = c.Close()
			}
		}()
		for {
			conn, aerr := ln.Accept()
			if aerr != nil {
				return
			}
			held = append(held, conn)
		}
	}()
	cell := intmodel.Cell{
		Metadata: intmodel.CellMetadata{Name: "dev"},
		Spec:     intmodel.CellSpec{Containers: []intmodel.ContainerSpec{spec}},
		Status: intmodel.CellStatus{Containers: []intmodel.ContainerStatus{
			notifyTestStatus("work", intmodel.ContainerStateReady, "a"),
		}},
	}
	bound := kukettynotify.Timeout + 300*time.Millisecond

	r := newTestRunner(t)
	r.opts.RunPath = runPath
	start := time.Now()
	r.NotifyCellTerminals(cell, kukettynotify.NotifyArgs{Event: kukettynotify.EventKilling})
	if d := time.Since(start); d > bound || d < kukettynotify.Timeout-200*time.Millisecond {
		t.Errorf("silent kuketty: returned after %v, want about %v", d, kukettynotify.Timeout)
	}

	r.notifyTerminal = func(context.Context, string, kukettynotify.NotifyArgs) error {
		time.Sleep(5 * time.Second)
		return nil
	}
	start = time.Now()
	r.NotifyCellTerminals(cell, kukettynotify.NotifyArgs{Event: kukettynotify.EventStopping})
	if d := time.Since(start); d > bound {
		t.Errorf("notifier ignoring its context: returned after %v, want at most %v", d, bound)
	}
}
