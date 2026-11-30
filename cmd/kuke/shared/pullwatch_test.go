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
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/eminwux/kukeon/internal/attachscreen"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// pullClient answers GetCell by cell name; a name it does not know is not
// found. It records the lookups and whether it was closed.
type pullClient struct {
	kukeonv1.FakeClient

	mu      sync.Mutex
	cells   map[string]kukeonv1.GetCellResult
	lookups []v1beta1.CellDoc
	dials   int
	closed  int
}

func (c *pullClient) GetCell(_ context.Context, doc v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lookups = append(c.lookups, doc)
	get, ok := c.cells[doc.Metadata.Name]
	if !ok {
		return kukeonv1.GetCellResult{}, errdefs.ErrCellNotFound
	}
	return get, nil
}

func (c *pullClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed++
	return nil
}

func (c *pullClient) set(name string, get kukeonv1.GetCellResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cells == nil {
		c.cells = make(map[string]kukeonv1.GetCellResult)
	}
	c.cells[name] = get
}

func (c *pullClient) dial() (kukeonv1.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dials++
	return c, nil
}

// counts returns how often the client was read, dialed and closed.
func (c *pullClient) counts() (int, int, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.lookups), c.dials, c.closed
}

// waitReads blocks until the client was read n more times.
func (c *pullClient) waitReads(t *testing.T, n int) {
	t.Helper()
	start, _, _ := c.counts()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if now, _, _ := c.counts(); now >= start+n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("the cells were not read %d more times", n)
}

func pullingCell(state v1beta1.ImagePullState, refs ...string) kukeonv1.GetCellResult {
	var statuses []v1beta1.ContainerStatus
	for _, ref := range refs {
		statuses = append(statuses, v1beta1.ContainerStatus{
			Name: "work", State: v1beta1.ContainerStateNotCreated,
			ImagePull: &v1beta1.ImagePullStatus{
				Ref: ref, State: state, BytesDone: 171_000_000, BytesTotal: 327_000_000, LastProgress: time.Now(),
			},
		})
	}
	return screenCell(v1beta1.CellStatePending, statuses...)
}

func watchedCell(realm, name string) v1beta1.CellDoc {
	return v1beta1.CellDoc{
		Metadata: v1beta1.CellMetadata{Name: name},
		Spec:     v1beta1.CellSpec{ID: "id", RealmID: realm, SpaceID: "s", StackID: "t"},
	}
}

// TestWatchPullsWarnsOncePerRef checks the warnings with the screens off:
// one per image and realm, whatever the number of cells and reads, for cells
// that do not exist at first.
func TestWatchPullsWarnsOncePerRef(t *testing.T) {
	client := &pullClient{}
	var errOut strings.Builder
	got, err := WatchPulls(context.Background(), PullWatch{
		Cells: []v1beta1.CellDoc{
			watchedCell("default", "web"), watchedCell("default", "api"), watchedCell("team", "db"),
		},
		ErrOut: &errOut,
		Dial:   client.dial,
	}, func() (string, error) {
		client.waitReads(t, 3)
		client.set("web", pullingCell(v1beta1.ImagePullPulling, "app:1", "app:2"))
		client.set("api", pullingCell(v1beta1.ImagePullPulling, "app:1"))
		client.set("db", pullingCell(v1beta1.ImagePullPulling, "app:1"))
		client.waitReads(t, 7)
		return "created", nil
	})
	if got != "created" || err != nil {
		t.Errorf("got %q, %v", got, err)
	}
	want := `image app:1 not present in realm "default"; pulling from registry
image app:2 not present in realm "default"; pulling from registry
image app:1 not present in realm "team"; pulling from registry
`
	if errOut.String() != want {
		t.Errorf("stderr:\n%swant:\n%s", errOut.String(), want)
	}
	if _, dials, closed := client.counts(); dials != 1 || closed != 1 {
		t.Errorf("dialed %d times and closed %d times, want once each", dials, closed)
	}
	if l := client.lookups[0]; l.Metadata.Name != "web" || l.Spec.RealmID != "default" ||
		l.Spec.SpaceID != "s" || l.Spec.StackID != "t" {
		t.Errorf("looked up %+v", l)
	}
}

// TestWatchPullsReturnsTheCallsOutcome checks the call's result and error
// come back unchanged, with and without cells, and that a quick call costs no
// connection.
func TestWatchPullsReturnsTheCallsOutcome(t *testing.T) {
	wantErr := errors.New("create failed")
	for _, cells := range [][]v1beta1.CellDoc{nil, {watchedCell("default", "web")}} {
		client := &pullClient{}
		var errOut strings.Builder
		got, err := WatchPulls(context.Background(), PullWatch{Cells: cells, ErrOut: &errOut, Dial: client.dial},
			func() (int, error) { return 7, wantErr })
		if got != 7 || err != wantErr { //nolint:errorlint // the very same error
			t.Errorf("got %d, %v; want 7, %v", got, err, wantErr)
		}
		if _, dials, _ := client.counts(); dials != 0 || errOut.Len() != 0 {
			t.Errorf("a quick call dialed %d times and printed %q", dials, errOut.String())
		}
	}
}

// TestWatchPullsIgnoresFailedDials checks a watch that cannot connect leaves
// the call alone.
func TestWatchPullsIgnoresFailedDials(t *testing.T) {
	dialed := make(chan struct{}, 10)
	got, err := WatchPulls(context.Background(), PullWatch{
		Cells:  []v1beta1.CellDoc{watchedCell("default", "web")},
		ErrOut: &strings.Builder{},
		Dial: func() (kukeonv1.Client, error) {
			dialed <- struct{}{}
			return nil, errors.New("no daemon")
		},
	}, func() (int, error) {
		<-dialed
		<-dialed
		return 7, nil
	})
	if got != 7 || err != nil {
		t.Errorf("got %d, %v", got, err)
	}
}

// TestWatchPullsPlaysStarting checks that a pull opens the starting screen
// while the call is in flight. The first warning is printed before the
// screen opens, a later one after it closes.
func TestWatchPullsPlaysStarting(t *testing.T) {
	s, drawn := ptyScreens(t)
	client := &pullClient{}
	client.set("web", pullingCell(v1beta1.ImagePullPulling, "app:1"))
	var errOut lockedBuilder
	var during, atSecond string
	_, err := WatchPulls(context.Background(), PullWatch{
		Cells:   []v1beta1.CellDoc{watchedCell("default", "web")},
		Screens: s,
		ErrOut:  &errOut,
		Dial:    client.dial,
	}, func() (int, error) {
		client.waitReads(t, 2)
		during = drawn()
		client.set("web", pullingCell(v1beta1.ImagePullPulling, "app:1", "app:2"))
		client.waitReads(t, 2)
		atSecond = errOut.String()
		return 0, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"\x1b[?1049h", "Starting cell web", "Pulling image · app:1", "171/327 MB  52%"} {
		if !strings.Contains(during, want) {
			t.Errorf("screen during the call lacks %q: %.600q", want, during)
		}
	}
	if out := drawn(); !strings.HasSuffix(out, "\x1b[?1049l") {
		t.Errorf("the screen was not closed: …%q", out[max(len(out)-60, 0):])
	}
	first := "image app:1 not present in realm \"default\"; pulling from registry\n"
	if atSecond != first {
		t.Errorf("stderr under the screen: %q, want only the first warning", atSecond)
	}
	if want := first + strings.ReplaceAll(first, "app:1", "app:2"); errOut.String() != want {
		t.Errorf("stderr = %q, want %q", errOut.String(), want)
	}
}

// TestWatchPullsDrawsNothingWithoutAPull covers a create that pulls nothing:
// also one that only unpacks an image the realm has.
func TestWatchPullsDrawsNothingWithoutAPull(t *testing.T) {
	for name, get := range map[string]kukeonv1.GetCellResult{
		"no pull":     screenCell(v1beta1.CellStatePending),
		"unpack only": pullingCell(v1beta1.ImagePullUnpacking, "app:1"),
	} {
		t.Run(name, func(t *testing.T) {
			s, drawn := ptyScreens(t)
			client := &pullClient{}
			client.set("web", get)
			var errOut strings.Builder
			_, err := WatchPulls(context.Background(), PullWatch{
				Cells:   []v1beta1.CellDoc{watchedCell("default", "web")},
				Screens: s,
				ErrOut:  &errOut,
				Dial:    client.dial,
			}, func() (int, error) {
				client.waitReads(t, 2)
				return 0, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if out := drawn(); out != "" || errOut.Len() != 0 {
				t.Errorf("drew %q and printed %q", out, errOut.String())
			}
		})
	}
}

// TestWatchPullsCancel checks that ^C on the screen returns before the call
// does, with the starting screen's error.
func TestWatchPullsCancel(t *testing.T) {
	s, drawn := ptyScreens(t)
	client := &pullClient{}
	client.set("web", pullingCell(v1beta1.ImagePullPulling, "app:1"))
	release := make(chan struct{})
	returned := make(chan struct{})
	go func() {
		// Only once the screen is up is the signal WatchPulls' to handle.
		for range 100 {
			if strings.Contains(drawn(), "Pulling image") {
				_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
				return
			}
		}
		t.Error("the screen was never drawn")
		close(release)
	}()
	got, err := WatchPulls(context.Background(), PullWatch{
		Cells:   []v1beta1.CellDoc{watchedCell("default", "web")},
		Screens: s,
		ErrOut:  &lockedBuilder{},
		Dial:    client.dial,
	}, func() (int, error) {
		defer close(returned)
		<-release
		return 7, nil
	})
	if got != 0 || !errors.Is(err, errStartCanceled) {
		t.Errorf("got %d, %v; want 0, %v", got, err, errStartCanceled)
	}
	select {
	case <-returned:
		t.Error("WatchPulls waited for the call")
	default:
		close(release)
		<-returned
	}
	if out := drawn(); !strings.HasSuffix(out, "\x1b[?1049l") {
		t.Error("the screen was not closed")
	}
}

// TestWatchPullsContextEnd checks that the end of the caller's context is
// reported by the call, not as a cancel from the screen.
func TestWatchPullsContextEnd(t *testing.T) {
	s, _ := ptyScreens(t)
	client := &pullClient{}
	client.set("web", pullingCell(v1beta1.ImagePullPulling, "app:1"))
	ctx, cancel := context.WithTimeout(context.Background(), 3*attachscreen.PollInterval)
	defer cancel()
	_, err := WatchPulls(ctx, PullWatch{
		Cells:   []v1beta1.CellDoc{watchedCell("default", "web")},
		Screens: s,
		ErrOut:  &lockedBuilder{},
		Dial:    client.dial,
	}, func() (int, error) {
		<-ctx.Done()
		return 0, ctx.Err()
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want the call's", err)
	}
}

// lockedBuilder is a strings.Builder that can be read while it is written.
type lockedBuilder struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuilder) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuilder) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}
