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

package termanim

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// pullStalled is the starting scene's phase for a stalled image pull.
const pullStalled = "image pull stalled"

// Pull bar geometry: the cells between the brackets, and the gap between the
// parts of the line.
const (
	maxBarCells = 20
	minBarCells = 10
	barBrackets = 2
	pullLineGap = "  "
)

// Decimal byte units.
const (
	kilobyte = 1000
	megabyte = 1000 * kilobyte
	gigabyte = 1000 * megabyte
)

// percentMax is a finished pull's percentage.
const percentMax = 100

// pullLine is the progress line of an image pull, at most cols cells wide:
// "[██████████░░░░░░░░░░]  171/327 MB  52%  ~13m". On a narrower terminal the
// bar shrinks first, then the time left goes, then the byte counts.
func pullLine(p PullProgress, cols int) string {
	var variants [][]string
	note := p.note()
	if p.BytesTotal <= 0 {
		variants = [][]string{{"resolving…", note}, {"resolving…"}}
	} else {
		counts, percent := byteCounts(p.BytesDone, p.BytesTotal), p.percent()
		variants = [][]string{{counts, percent, note}, {counts, percent}, {percent}}
	}
	line := ""
	for _, parts := range variants {
		var b strings.Builder
		for _, part := range parts {
			if part != "" {
				b.WriteString(pullLineGap + part)
			}
		}
		text := b.String()
		room := cols - barBrackets - RuneLen(text)
		line = "[" + p.bar(max(min(room, maxBarCells), minBarCells)) + "]" + text
		if room >= minBarCells {
			return line
		}
	}
	return Truncate(line, cols)
}

// done is BytesDone kept between 0 and BytesTotal.
func (p PullProgress) done() int64 {
	return max(min(p.BytesDone, p.BytesTotal), 0)
}

// scaled is how much of the pull is done out of n, rounded down.
func (p PullProgress) scaled(n int) int {
	if p.BytesTotal <= 0 {
		return 0
	}
	return int(p.done() * int64(n) / p.BytesTotal)
}

// percent is how much of the pull is done, rounded down so that only a
// finished download reads 100%.
func (p PullProgress) percent() string {
	return strconv.Itoa(p.scaled(percentMax)) + "%"
}

// bar draws the pull's progress in cells cells.
func (p PullProgress) bar(cells int) string {
	full := p.scaled(cells)
	return strings.Repeat("█", full) + strings.Repeat("░", cells-full)
}

// note is the end of the pull line: how long the pull has been stalled, else
// the estimated time left, if known.
func (p PullProgress) note() string {
	if p.Stalled {
		return "no progress for " + shortDuration(p.StalledFor)
	}
	left := p.BytesTotal - p.done()
	if left <= 0 || p.BytesPerSecond <= 0 {
		return ""
	}
	// In seconds first: a tiny rate would overflow a time.Duration.
	seconds := left / p.BytesPerSecond
	if seconds >= int64(maxTimeLeft/time.Second) {
		return ""
	}
	return "~" + shortDuration(time.Duration(seconds)*time.Second)
}

// maxTimeLeft is the longest estimate worth showing.
const maxTimeLeft = 24 * time.Hour

// shortDuration formats d in its largest unit: 45s, 13m, 2h05m.
func shortDuration(d time.Duration) string {
	switch {
	case d < time.Minute:
		return strconv.Itoa(max(int(d/time.Second), 1)) + "s"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + "m"
	default:
		return fmt.Sprintf("%dh%02dm", int(d/time.Hour), int(d%time.Hour/time.Minute))
	}
}

// byteCounts formats done and total in the unit that suits total:
// "171/327 MB".
func byteCounts(done, total int64) string {
	done = max(min(done, total), 0)
	switch {
	case total >= gigabyte:
		return fmt.Sprintf("%.1f/%.1f GB", float64(done)/gigabyte, float64(total)/gigabyte)
	case total >= megabyte:
		return fmt.Sprintf("%d/%d MB", done/megabyte, total/megabyte)
	default:
		return fmt.Sprintf("%d/%d kB", done/kilobyte, total/kilobyte)
	}
}
