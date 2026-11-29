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

package containerlog_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/containerlog"
	"github.com/eminwux/kukeon/internal/errdefs"
)

func TestTail_RawKeepsLastLines(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	path := writeStream(t, []byte(b.String()))

	got, err := containerlog.Tail(containerlog.Stream{Path: path, Format: containerlog.FormatRaw}, 4096, 3)
	if err != nil {
		t.Fatal(err)
	}
	if want := "line 28\nline 29\nline 30"; got != want {
		t.Errorf("Tail = %q, want %q", got, want)
	}
}

func TestTail_RawDropsLineCutByReadWindow(t *testing.T) {
	// One line longer than the 64 KiB window, so the window starts inside it.
	content := strings.Repeat("y", 80<<10) + "\nsecond\nthird\n"
	path := writeStream(t, []byte(content))

	got, err := containerlog.Tail(containerlog.Stream{Path: path, Format: containerlog.FormatRaw}, 4096, 20)
	if err != nil {
		t.Fatal(err)
	}
	if want := "second\nthird"; got != want {
		t.Errorf("Tail = %q, want %q", got, want)
	}
}

func TestTail_AsciicastDecodesAndCleansTerminalOutput(t *testing.T) {
	// The shape of the failure in issue #1825: the workload prints its exit
	// reason in color on a PTY and exits.
	cast := castHeader +
		castEvent(t, 0.1, "o", "\x1b]0;claude\a\x1b[?25lstarting\r\n") +
		castEvent(t, 0.2, "o", "\x1b[31merror:\x1b[0m this CPU is missing SSE4.2 support, which Bun requires.\r\n")
	path := writeStream(t, []byte(cast))

	got, err := containerlog.Tail(containerlog.Stream{Path: path, Format: containerlog.FormatAsciicast}, 4096, 20)
	if err != nil {
		t.Fatal(err)
	}
	if want := "starting\nerror: this CPU is missing SSE4.2 support, which Bun requires."; got != want {
		t.Errorf("Tail = %q, want %q", got, want)
	}
}

func TestTail_BoundsBytesOfOneLongLine(t *testing.T) {
	long := strings.Repeat("x", 200) + "END"
	path := writeStream(t, []byte(castHeader+castEvent(t, 0.1, "o", long+"\r\n")))

	got, err := containerlog.Tail(containerlog.Stream{Path: path, Format: containerlog.FormatAsciicast}, 64, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) > 64 || !strings.HasSuffix(got, "END") {
		t.Errorf("Tail = %q (%d bytes), want at most 64 bytes ending in END", got, len(got))
	}
}

func TestTail_EmptyAndMissingStreams(t *testing.T) {
	empty := writeStream(t, []byte(castHeader))
	got, err := containerlog.Tail(containerlog.Stream{Path: empty, Format: containerlog.FormatAsciicast}, 4096, 20)
	if err != nil || got != "" {
		t.Errorf("Tail(headers only) = %q, %v; want empty, nil", got, err)
	}

	missing := filepath.Join(t.TempDir(), "absent.log")
	if _, missingErr := containerlog.Tail(
		containerlog.Stream{Path: missing}, 4096, 20,
	); !errors.Is(missingErr, os.ErrNotExist) {
		t.Errorf("Tail(missing) err = %v, want os.ErrNotExist", missingErr)
	}
}

func TestPlainText(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"crlf", "a\r\nb\r\n", "a\nb\n"},
		{"carriage return redraws the line", "50%\r100%\ndone", "100%\ndone"},
		{"csi and sgr", "\x1b[1;32mok\x1b[0m \x1b[2K", "ok "},
		{"osc with bel and st", "\x1b]0;title\a\x1b]8;;http://x\x1b\\link", "link"},
		{"charset selection", "\x1b(Bx", "x"},
		{"two-character escape", "\x1b=x", "x"},
		{"backspace", "ab\bc", "ac"},
		{"other controls dropped, tab kept", "a\x00\x07\tb\x7f", "a\tb"},
		{"invalid utf-8", "a\xffb", "a�b"},
		{"unterminated csi", "a\x1b[31", "a"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := containerlog.PlainText([]byte(tc.in)); got != tc.want {
				t.Errorf("PlainText(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestWithoutLogHint(t *testing.T) {
	const cell = "login-personal-6d96caef"
	base := fmt.Errorf("%w: cell %q: container %q exited (task status=stopped)",
		errdefs.ErrCellWindDownImmediate, cell, "login")

	t.Run("removes the container hint and keeps the output", func(t *testing.T) {
		err := fmt.Errorf("failed to start cell containers: %w%s; last output:\n  boom",
			base, containerlog.LogHint(cell, "login"))
		got := containerlog.WithoutLogHint(err, cell)
		want := "failed to start cell containers: " + base.Error() + "; last output:\n  boom"
		if got.Error() != want {
			t.Errorf("message = %q, want %q", got.Error(), want)
		}
		if !errors.Is(got, errdefs.ErrCellWindDownImmediate) {
			t.Errorf("errors.Is(_, ErrCellWindDownImmediate) = false on %v", got)
		}
	})

	t.Run("removes the cell hint", func(t *testing.T) {
		err := fmt.Errorf("%w%s", base, containerlog.LogHint(cell, ""))
		if got := containerlog.WithoutLogHint(err, cell).Error(); got != base.Error() {
			t.Errorf("message = %q, want %q", got, base.Error())
		}
	})

	t.Run("keeps a hint for another cell", func(t *testing.T) {
		err := fmt.Errorf("%w%s", base, containerlog.LogHint(cell+"-other", "login"))
		if got := containerlog.WithoutLogHint(err, cell); got.Error() != err.Error() {
			t.Errorf("WithoutLogHint = %v, want the error unchanged", got)
		}
	})

	t.Run("no hint", func(t *testing.T) {
		if got := containerlog.WithoutLogHint(base, cell); got.Error() != base.Error() {
			t.Errorf("WithoutLogHint = %v, want the error unchanged", got)
		}
		if containerlog.WithoutLogHint(nil, cell) != nil {
			t.Error("WithoutLogHint(nil) != nil")
		}
	})
}
