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
	"errors"
	"fmt"
	"strings"
)

// Pixel tones of a mask: '.' is off, '#' the outline tone, '+' the inner
// tone. Scenes color each tone from their palette.
const (
	toneOff   = 0
	toneOuter = 1
	toneInner = 2
)

// pixelsPerRow is how many pixels a half-block cell stacks vertically.
const pixelsPerRow = 2

// mask is a small bitmap: the kukeon mark, or a wordmark glyph run.
type mask struct {
	w, h int
	px   []uint8
}

func (m mask) at(x, y int) uint8 {
	if x < 0 || y < 0 || x >= m.w || y >= m.h {
		return toneOff
	}
	return m.px[y*m.w+x]
}

// rows is the number of cell rows the mask takes at scale 1.
func (m mask) rows() int { return (m.h + 1) / pixelsPerRow }

var errEmptyMask = errors.New("empty mask")

// parseMask reads a mask drawn with '.', '#' and '+', one line per pixel
// row. Every row must have the same width.
func parseMask(s string) (mask, error) {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) == 0 || lines[0] == "" {
		return mask{}, errEmptyMask
	}
	w := len(lines[0])
	m := mask{w: w, h: len(lines), px: make([]uint8, 0, w*len(lines))}
	for i, line := range lines {
		line = strings.TrimRight(line, "\r")
		if len(line) != w {
			return mask{}, fmt.Errorf("mask row %d is %d wide, want %d", i, len(line), w)
		}
		for _, c := range line {
			switch c {
			case '.':
				m.px = append(m.px, toneOff)
			case '#':
				m.px = append(m.px, toneOuter)
			case '+':
				m.px = append(m.px, toneInner)
			default:
				return mask{}, fmt.Errorf("mask row %d: unexpected %q", i, c)
			}
		}
	}
	return m, nil
}

// pixelColor colors the pixel at x, y (in scaled mask pixels) of tone; ok is
// false for an off pixel.
type pixelColor func(x, y int, tone uint8) (Color, bool)

// drawMask draws m scaled by scale with its top-left cell at col, row, two
// pixels per cell: '▀' for the upper pixel, '▄' for the lower, '█' for both
// in one color; two colors put the lower pixel in the background.
func drawMask(g Grid, m mask, scale, col, row int, color pixelColor) {
	w, h := m.w*scale, m.h*scale
	for cy := 0; cy*pixelsPerRow < h; cy++ {
		for x := range w {
			upY, loY := cy*pixelsPerRow, cy*pixelsPerRow+1
			upC, upOn := color(x, upY, m.at(x/scale, upY/scale))
			loC, loOn := Color{}, false
			if loY < h {
				loC, loOn = color(x, loY, m.at(x/scale, loY/scale))
			}
			var c Cell
			switch {
			case upOn && loOn && upC == loC:
				c = Cell{Rune: '█', Style: Style{FG: upC}}
			case upOn && loOn:
				c = Cell{Rune: '▀', Style: Style{FG: upC, BG: loC}}
			case upOn:
				c = Cell{Rune: '▀', Style: Style{FG: upC}}
			case loOn:
				c = Cell{Rune: '▄', Style: Style{FG: loC}}
			default:
				continue
			}
			g.Set(col+x, row+cy, c)
		}
	}
}

// maxMarkScale keeps the mark from swamping a large terminal.
const maxMarkScale = 3

// markScale is the largest integer scale, up to maxMarkScale, at which m
// fits in cols×rows cells; at least 1.
func markScale(m mask, cols, rows int) int {
	s := min(cols/m.w, rows*pixelsPerRow/m.h, maxMarkScale)
	return max(s, 1)
}

// wordmark glyphs: a 3×5 pixel face for the letters of "kukeon".
//
//nolint:gochecknoglobals // constant table
var wordmarkGlyphs = map[rune][5]string{
	'k': {"#.#", "#.#", "##.", "#.#", "#.#"},
	'u': {"#.#", "#.#", "#.#", "#.#", "###"},
	'e': {"###", "#..", "##.", "#..", "###"},
	'o': {"###", "#.#", "#.#", "#.#", "###"},
	'n': {"##.", "#.#", "#.#", "#.#", "#.#"},
}

// wordmarkText is the compact tier's wordmark.
const wordmarkText = "kukeon"

// wordmark returns the mask spelling s in the 3×5 face, one pixel between
// letters, plus an empty pixel row so it fills whole half-block cells.
// Letters without a glyph are skipped.
func wordmark(s string) mask {
	const glyphW, glyphH, gap = 3, 5, 1
	var glyphs [][5]string
	for _, r := range s {
		if gl, ok := wordmarkGlyphs[r]; ok {
			glyphs = append(glyphs, gl)
		}
	}
	if len(glyphs) == 0 {
		return mask{}
	}
	w := len(glyphs)*(glyphW+gap) - gap
	h := glyphH + 1
	m := mask{w: w, h: h, px: make([]uint8, w*h)}
	for i, gl := range glyphs {
		for y, line := range gl {
			for x, c := range line {
				if c == '#' {
					m.px[y*w+i*(glyphW+gap)+x] = toneOuter
				}
			}
		}
	}
	return m
}
