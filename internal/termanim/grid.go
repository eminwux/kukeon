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

// Package termanim draws kukeon's terminal screens: the boot animation kuketty
// serves to every attacher while a container's setup runs, and the client-side
// starting and exit screens of `kuke attach`, `kuke run` and the web UI
// (issue #1786).
//
// A Scene computes a Grid of cells for a moment in time, a terminal size and a
// Status. A Player turns successive grids into the escape sequences that
// update a terminal, writing only the cells that changed. Scenes ship in
// embedded packs (see LoadPack). The package uses only the standard library,
// because kuketty, which is mounted into every container, imports it.
package termanim

import (
	"strings"
	"unicode/utf8"
)

// Color is a cell's foreground or background color. The zero value is the
// terminal's default color. A set color carries a truecolor value and the
// 16-color palette index used when the terminal supports no more.
type Color struct {
	// Set reports whether the color is anything but the terminal default.
	Set bool
	// RGB is the 24-bit color, 0xRRGGBB.
	RGB uint32
	// Basic is the 16-color palette index (0-15) that stands in for RGB.
	Basic uint8
}

// RGB returns a set color with its 16-color fallback.
func RGB(rgb uint32, basic uint8) Color {
	return Color{Set: true, RGB: rgb, Basic: basic & basicMask}
}

// basicMask keeps a palette index inside the 16 basic colors.
const basicMask = 0x0f

// Attr is a set of text attributes.
type Attr uint8

// Text attributes a Cell can carry.
const (
	AttrBold Attr = 1 << iota
	AttrReverse
)

// Style is the colors and attributes of a cell.
type Style struct {
	FG, BG Color
	Attr   Attr
}

// Cell is one character cell of a Grid.
type Cell struct {
	Style

	Rune rune
}

// blank is an empty cell in the default style.
var blank = Cell{Rune: ' '} //nolint:gochecknoglobals // immutable value

// Grid is a frame: Cols×Rows cells, row-major.
type Grid struct {
	Cols, Rows int
	Cells      []Cell
}

// NewGrid returns a grid of blank cells. Negative sizes are treated as zero.
func NewGrid(cols, rows int) Grid {
	cols, rows = max(cols, 0), max(rows, 0)
	cells := make([]Cell, cols*rows)
	for i := range cells {
		cells[i] = blank
	}
	return Grid{Cols: cols, Rows: rows, Cells: cells}
}

// In reports whether x, y is inside the grid.
func (g Grid) In(x, y int) bool {
	return x >= 0 && y >= 0 && x < g.Cols && y < g.Rows
}

// At returns the cell at x, y, or a blank cell outside the grid.
func (g Grid) At(x, y int) Cell {
	if !g.In(x, y) {
		return blank
	}
	return g.Cells[y*g.Cols+x]
}

// Set stores c at x, y; outside the grid it does nothing.
func (g Grid) Set(x, y int, c Cell) {
	if !g.In(x, y) {
		return
	}
	g.Cells[y*g.Cols+x] = c
}

// Text writes s from x, y in style st and returns the column after the last
// cell written. Text past the right edge is cut. Control characters become
// '?', so a cell or error name cannot inject escape sequences.
func (g Grid) Text(x, y int, s string, st Style) int {
	for _, r := range s {
		g.Set(x, y, Cell{Rune: printable(r), Style: st})
		x++
	}
	return x
}

// Center writes s centered on row y, cut to the grid's width, and returns
// the column it starts at.
func (g Grid) Center(y int, s string, st Style) int {
	s = Truncate(s, g.Cols)
	x := (g.Cols - RuneLen(s)) / 2 //nolint:mnd // halve the free space
	g.Text(x, y, s, st)
	return x
}

// Equal reports whether g and o have the same size and cells.
func (g Grid) Equal(o Grid) bool {
	if g.Cols != o.Cols || g.Rows != o.Rows || len(g.Cells) != len(o.Cells) {
		return false
	}
	for i := range g.Cells {
		if g.Cells[i] != o.Cells[i] {
			return false
		}
	}
	return true
}

// String returns the grid's characters, one line per row with trailing
// blanks removed. Styles are dropped; golden tests compare this form.
func (g Grid) String() string {
	var b strings.Builder
	for y := range g.Rows {
		line := make([]rune, g.Cols)
		for x := range g.Cols {
			line[x] = g.At(x, y).Rune
		}
		b.WriteString(strings.TrimRight(string(line), " "))
		b.WriteByte('\n')
	}
	return b.String()
}

// RuneLen is the number of cells s occupies: one per rune.
func RuneLen(s string) int {
	return len([]rune(s))
}

// Truncate cuts s to at most n cells, ending it with '…' when it was cut.
func Truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 0 {
		return ""
	}
	return string(r[:n-1]) + "…"
}

// c0End, del, c1Start and c1End bound the control characters printable
// replaces.
const (
	c0End   = 0x20
	del     = 0x7f
	c1Start = 0x80
	c1End   = 0x9f
)

// printable maps control characters (C0, DEL, C1) and invalid UTF-8 to '?'.
func printable(r rune) rune {
	if r < c0End || r == del || (r >= c1Start && r <= c1End) || r == utf8.RuneError {
		return '?'
	}
	return r
}
