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

package containerlog

import (
	"strings"
	"unicode/utf8"

	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

// tailWindow is how much of the end of a stream Tail reads, at least: more
// than it returns, because escape sequences take room that PlainText drops,
// and because an asciicast tail read returns no line that started before
// the window — one PTY read may well be longer than maxBytes.
const tailWindow = kukeonv1.ContainerLogDefaultMaxBytes

// Tail returns the last lines of the stream as plain text, for quoting in an
// error message: at most maxLines lines and maxBytes bytes, taken from the
// newest tailWindow (or maxBytes, when larger) bytes of the stream. Terminal
// escape sequences and other control characters are removed (see
// PlainText), and a line the window cut in two is dropped. An empty result
// with a nil error means the stream holds no printable output. Read errors
// are returned as Read returns them. Issue #1825.
func Tail(s Stream, maxBytes, maxLines int) (string, error) {
	if maxBytes <= 0 || maxLines <= 0 {
		return "", nil
	}
	res, err := s.Read(kukeonv1.ContainerLogRequest{Offset: -1, MaxBytes: max(maxBytes, tailWindow)})
	if err != nil {
		return "", err
	}
	lines := strings.Split(PlainText(res.Data), "\n")
	if res.Truncated && s.Format == FormatRaw && len(lines) > 1 {
		// A raw tail starts at an arbitrary byte, usually inside a line.
		// An asciicast tail already starts at a whole event line.
		lines = lines[1:]
	}
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t")
	}
	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	out := strings.Join(lines, "\n")
	if len(out) > maxBytes {
		// A line may be longer than the bound: keep its end, which is
		// where an exit reason is printed.
		out = out[len(out)-maxBytes:]
		for len(out) > 0 && !utf8.RuneStart(out[0]) {
			out = out[1:]
		}
	}
	return out, nil
}

// PlainText renders terminal output as plain text: CSI, OSC and other escape
// sequences are removed, a carriage return starts its line over (the way a
// terminal redraws a progress line), CRLF becomes LF, a backspace erases the
// character before it, and every other control character except tab is
// dropped. Invalid UTF-8 becomes U+FFFD.
func PlainText(data []byte) string {
	text := strings.ToValidUTF8(string(data), "�")
	var out []rune
	lineStart := 0
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == '\x1b':
			i = skipEscape(runes, i)
		case r == '\n':
			out = append(out, '\n')
			lineStart = len(out)
		case r == '\r':
			if i+1 < len(runes) && runes[i+1] == '\n' {
				continue
			}
			out = out[:lineStart]
		case r == '\b':
			if len(out) > lineStart {
				out = out[:len(out)-1]
			}
		case r == '\t':
			out = append(out, r)
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0):
			// Other C0 and C1 controls.
		default:
			out = append(out, r)
		}
	}
	return string(out)
}

// escapeBody is the offset, from its ESC, of the first rune after a
// sequence's two-rune introducer (ESC [ for CSI, ESC ] for OSC, ...).
const escapeBody = 2

// skipEscape returns the index of the last rune of the escape sequence that
// starts at runes[i] (an ESC).
func skipEscape(runes []rune, i int) int {
	if i+1 >= len(runes) {
		return i
	}
	switch runes[i+1] {
	case '[': // CSI: parameters and intermediates, then a final byte @..~.
		for j := i + escapeBody; j < len(runes); j++ {
			if runes[j] >= 0x40 && runes[j] <= 0x7e {
				return j
			}
		}
		return len(runes) - 1
	case ']', 'P', 'X', '^', '_': // OSC, DCS, SOS, PM, APC: up to BEL or ST.
		for j := i + escapeBody; j < len(runes); j++ {
			if runes[j] == '\a' {
				return j
			}
			if runes[j] == '\x1b' && j+1 < len(runes) && runes[j+1] == '\\' {
				return j + 1
			}
		}
		return len(runes) - 1
	default: // nF/Fp/Fe sequences: intermediates 0x20..0x2F, then one final byte.
		j := i + 1
		for j < len(runes)-1 && runes[j] >= 0x20 && runes[j] <= 0x2f {
			j++
		}
		return j
	}
}

// LogHint is the clause a start failure ends with to point the operator at
// the failed container's output: "; run `kuke log <cell>` for details", with
// " --container <id>" when container is not empty.
func LogHint(cellName, container string) string {
	cmd := "kuke log " + cellName
	if container != "" {
		cmd += " --container " + container
	}
	return "; run `" + cmd + "` for details"
}

// WithoutLogHint returns err with the LogHint clause for cellName removed
// from its message, for a caller that deleted the cell the hint names: the
// command would only answer "cell not found". The result still unwraps to
// err, so errors.Is and errors.As see the original chain. err is returned as
// it is when its message holds no such clause.
func WithoutLogHint(err error, cellName string) error {
	if err == nil || cellName == "" {
		return err
	}
	msg := err.Error()
	prefix := "; run `kuke log " + cellName
	start := strings.Index(msg, prefix)
	if start < 0 {
		return err
	}
	rest := msg[start+len(prefix):]
	// The hint names exactly this cell: the next character ends the
	// command or starts the --container flag.
	if !strings.HasPrefix(rest, "`") && !strings.HasPrefix(rest, " --container ") {
		return err
	}
	const suffix = "` for details"
	end := strings.Index(rest, suffix)
	if end < 0 {
		return err
	}
	return &hintlessError{err: err, msg: msg[:start] + rest[end+len(suffix):]}
}

// hintlessError is an error whose message is a rewrite of err's.
type hintlessError struct {
	err error
	msg string
}

func (h *hintlessError) Error() string { return h.msg }
func (h *hintlessError) Unwrap() error { return h.err }
