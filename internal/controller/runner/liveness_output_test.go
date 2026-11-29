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
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	containerd "github.com/containerd/containerd/v2/client"
	internalerrdefs "github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
)

const sse42Exit = "error: this CPU is missing SSE4.2 support, which Bun requires."

func loginSpec() intmodel.ContainerSpec {
	return intmodel.ContainerSpec{
		ID: "login", RealmName: "default", SpaceName: "s", StackName: "k",
		CellName: "login-personal-6d96caef", Attachable: true,
	}
}

// writeFileAt writes content at path, creating its parent directories.
func writeFileAt(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// writeCapture records lines as the asciicast capture kuketty writes for an
// Attachable container: one output event per line, PTY line endings.
func writeCapture(t *testing.T, runPath string, spec intmodel.ContainerSpec, lines ...string) {
	t.Helper()
	var b strings.Builder
	b.WriteString(`{"version":2,"width":80,"height":24,"timestamp":1700000000}` + "\n")
	for i, line := range lines {
		event, err := json.Marshal([]any{float64(i) + 0.5, "o", line + "\r\n"})
		if err != nil {
			t.Fatal(err)
		}
		b.Write(event)
		b.WriteByte('\n')
	}
	writeFileAt(t, fs.ContainerCapturePath(
		runPath, spec.RealmName, spec.SpaceName, spec.StackName, spec.CellName, spec.ID,
	), b.String())
}

func TestFormatLivenessFailure_OutputTail(t *testing.T) {
	const cellName = "login-personal-6d96caef"
	result := liveCheckResult{ContainerdID: "cid", ContainerID: "login", Status: containerd.Stopped}
	base := `cell "login-personal-6d96caef": container "login" exited within startup grace window ` +
		"(task status=stopped); run `kuke log login-personal-6d96caef --container login` for details"

	t.Run("without_output", func(t *testing.T) {
		err := formatLivenessFailure(cellName, result, "")
		if !errors.Is(err, internalerrdefs.ErrCellWindDownImmediate) {
			t.Fatalf("err = %v, want errors.Is(_, ErrCellWindDownImmediate)", err)
		}
		want := internalerrdefs.ErrCellWindDownImmediate.Error() + ": " + base
		if err.Error() != want {
			t.Errorf("message = %q, want %q", err.Error(), want)
		}
	})

	t.Run("with_output", func(t *testing.T) {
		err := formatLivenessFailure(cellName, result, "starting\n"+sse42Exit)
		if !errors.Is(err, internalerrdefs.ErrCellWindDownImmediate) {
			t.Fatalf("err = %v, want errors.Is(_, ErrCellWindDownImmediate)", err)
		}
		want := internalerrdefs.ErrCellWindDownImmediate.Error() + ": " + base +
			"; last output:\n  starting\n  " + sse42Exit
		if err.Error() != want {
			t.Errorf("message = %q, want %q", err.Error(), want)
		}
	})

	t.Run("root_container", func(t *testing.T) {
		root := liveCheckResult{ContainerdID: "root-cid", Status: containerd.Stopped}
		msg := formatLivenessFailure(cellName, root, "oops").Error()
		if !strings.HasSuffix(msg, "; run `kuke log "+cellName+"` for details; last output:\n  oops") {
			t.Errorf("message = %q, want the cell hint followed by the output", msg)
		}
	})
}

func TestContainerOutputTail(t *testing.T) {
	t.Run("attachable_reads_terminal_capture", func(t *testing.T) {
		runPath := t.TempDir()
		spec := loginSpec()
		writeCapture(t, runPath, spec, "\x1b[2Jstarting", "\x1b[31m"+sse42Exit+"\x1b[0m")
		if got, want := containerOutputTail(runPath, spec), "starting\n"+sse42Exit; got != want {
			t.Errorf("containerOutputTail = %q, want %q", got, want)
		}
	})

	t.Run("non_attachable_reads_runtime_log", func(t *testing.T) {
		runPath := t.TempDir()
		spec := loginSpec()
		spec.Attachable = false
		writeFileAt(t, fs.ContainerLogPath(
			runPath, spec.RealmName, spec.SpaceName, spec.StackName, spec.CellName, spec.ID,
		), "exec /bin/app: no such file or directory\n")
		if got, want := containerOutputTail(runPath, spec), "exec /bin/app: no such file or directory"; got != want {
			t.Errorf("containerOutputTail = %q, want %q", got, want)
		}
	})

	t.Run("bounded", func(t *testing.T) {
		runPath := t.TempDir()
		spec := loginSpec()
		lines := make([]string, 50)
		for i := range lines {
			lines[i] = fmt.Sprintf("line %02d %s", i, strings.Repeat("x", 300))
		}
		writeCapture(t, runPath, spec, lines...)
		got := containerOutputTail(runPath, spec)
		if n := strings.Count(got, "\n") + 1; n > livenessOutputMaxLines {
			t.Errorf("containerOutputTail returned %d lines, want at most %d", n, livenessOutputMaxLines)
		}
		if len(got) > livenessOutputMaxBytes {
			t.Errorf("containerOutputTail returned %d bytes, want at most %d", len(got), livenessOutputMaxBytes)
		}
		if !strings.HasSuffix(got, lines[len(lines)-1]) {
			t.Errorf("containerOutputTail does not end with the last line: %q", got)
		}
	})

	t.Run("unreadable_is_empty", func(t *testing.T) {
		runPath := t.TempDir()
		if got := containerOutputTail(runPath, loginSpec()); got != "" {
			t.Errorf("containerOutputTail(no capture) = %q, want empty", got)
		}
		// A directory where the log file should be: the read fails with
		// something other than not-exist.
		spec := loginSpec()
		spec.Attachable = false
		if err := os.MkdirAll(fs.ContainerLogPath(
			runPath, spec.RealmName, spec.SpaceName, spec.StackName, spec.CellName, spec.ID,
		), 0o750); err != nil {
			t.Fatal(err)
		}
		if got := containerOutputTail(runPath, spec); got != "" {
			t.Errorf("containerOutputTail(directory) = %q, want empty", got)
		}
	})
}

func TestLivenessOutputTail_FindsOffender(t *testing.T) {
	runPath := t.TempDir()
	r := &Exec{opts: Options{RunPath: runPath}}
	work := loginSpec()
	root := intmodel.ContainerSpec{
		ID: "root", Root: true, RealmName: work.RealmName, SpaceName: work.SpaceName,
		StackName: work.StackName, CellName: work.CellName,
	}
	writeCapture(t, runPath, work, sse42Exit)
	writeFileAt(t, fs.ContainerLogPath(
		runPath, root.RealmName, root.SpaceName, root.StackName, root.CellName, root.ID,
	), "root says bye\n")

	tail := r.livenessOutputTail([]intmodel.ContainerSpec{root, work})
	if got := tail(liveCheckResult{ContainerdID: "c", ContainerID: "login"}); got != sse42Exit {
		t.Errorf("tail(login) = %q, want %q", got, sse42Exit)
	}
	if got := tail(liveCheckResult{ContainerdID: "root-cid"}); got != "root says bye" {
		t.Errorf("tail(root) = %q, want %q", got, "root says bye")
	}
	if got := tail(liveCheckResult{ContainerdID: "c", ContainerID: "unknown"}); got != "" {
		t.Errorf("tail(unknown) = %q, want empty", got)
	}
}

func TestVerifyCellTasksLiveAfterStart_QuotesOutputTail(t *testing.T) {
	const cellName = "login-personal-6d96caef"
	nonRoot := []intmodel.ContainerSpec{{ID: "login", ContainerdID: "login-cid"}}
	var elapsed time.Duration
	now := func() time.Time { return time.Unix(0, 0).Add(elapsed) }
	sleep := func(d time.Duration) { elapsed += d }

	t.Run("failure_quotes_output", func(t *testing.T) {
		var asked []liveCheckResult
		err := verifyCellTasksLiveAfterStart(
			cellName, "root-cid", nonRoot,
			func(id string) (containerd.Status, error) {
				if id == "login-cid" {
					return containerd.Status{Status: containerd.Stopped}, nil
				}
				return containerd.Status{Status: containerd.Running}, nil
			},
			func(result liveCheckResult) string {
				asked = append(asked, result)
				return sse42Exit
			},
			300*time.Millisecond, 50*time.Millisecond, now, sleep,
		)
		if !errors.Is(err, internalerrdefs.ErrCellWindDownImmediate) {
			t.Fatalf("err = %v, want errors.Is(_, ErrCellWindDownImmediate)", err)
		}
		if !strings.HasSuffix(err.Error(), "; last output:\n  "+sse42Exit) {
			t.Errorf("message = %q, want it to end with the output tail", err.Error())
		}
		if len(asked) != 1 || asked[0].ContainerID != "login" {
			t.Errorf("outputTail calls = %+v, want one for container login", asked)
		}
	})

	t.Run("healthy_start_reads_nothing", func(t *testing.T) {
		err := verifyCellTasksLiveAfterStart(
			cellName, "root-cid", nonRoot,
			func(string) (containerd.Status, error) {
				return containerd.Status{Status: containerd.Running}, nil
			},
			func(liveCheckResult) string {
				t.Error("outputTail called on a healthy start")
				return ""
			},
			300*time.Millisecond, 50*time.Millisecond, now, sleep,
		)
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
	})
}
