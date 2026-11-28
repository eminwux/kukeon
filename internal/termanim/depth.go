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
	"math"
	"strconv"
	"strings"
)

// ColorDepth is how many colors the Player may use.
type ColorDepth int

// Color depths, from none to 24-bit.
const (
	// DepthMono writes no colors, only attributes (NO_COLOR).
	DepthMono ColorDepth = iota
	// Depth16 uses the 16 basic colors. It is the system layer's depth:
	// kuketty cannot know every attacher's terminal.
	Depth16
	// Depth256 uses the xterm 256-color palette.
	Depth256
	// DepthTrueColor uses 24-bit colors.
	DepthTrueColor
)

// DetectDepth picks the color depth from the environment. NO_COLOR (any
// non-empty value) means monochrome. Otherwise the depth is 16 colors unless
// rich is true, in which case COLORTERM=truecolor|24bit selects truecolor and
// a TERM naming 256color selects 256 colors. Only the UI layer passes rich:
// the system layer draws the same frame for every attacher.
func DetectDepth(getenv func(string) string, rich bool) ColorDepth {
	if getenv("NO_COLOR") != "" {
		return DepthMono
	}
	if !rich {
		return Depth16
	}
	switch strings.ToLower(getenv("COLORTERM")) {
	case "truecolor", "24bit":
		return DepthTrueColor
	}
	if strings.Contains(getenv("TERM"), "256color") {
		return Depth256
	}
	return Depth16
}

// SGR parameter bases for the 16 basic colors.
const (
	sgrFG        = 30
	sgrBG        = 40
	sgrBrightFG  = 90
	sgrBrightBG  = 100
	brightOffset = 8
)

// sgr returns the complete SGR sequence that selects st at depth d, starting
// from a reset, so it does not depend on the previous style.
func sgr(st Style, d ColorDepth) string {
	params := []string{"0"}
	if st.Attr&AttrBold != 0 {
		params = append(params, "1")
	}
	if st.Attr&AttrReverse != 0 {
		params = append(params, "7")
	}
	if d != DepthMono {
		params = appendColor(params, st.FG, d, false)
		params = appendColor(params, st.BG, d, true)
	}
	return "\x1b[" + strings.Join(params, ";") + "m"
}

func appendColor(params []string, c Color, d ColorDepth, bg bool) []string {
	if !c.Set {
		return params
	}
	switch d {
	case DepthTrueColor:
		r, g, b := channels(c.RGB)
		lead := "38;2;"
		if bg {
			lead = "48;2;"
		}
		return append(params, lead+strconv.Itoa(r)+";"+strconv.Itoa(g)+";"+strconv.Itoa(b))
	case Depth256:
		lead := "38;5;"
		if bg {
			lead = "48;5;"
		}
		return append(params, lead+strconv.Itoa(rgbTo256(c.RGB)))
	case DepthMono, Depth16:
		fallthrough
	default:
		base, bright := sgrFG, sgrBrightFG
		if bg {
			base, bright = sgrBG, sgrBrightBG
		}
		if c.Basic >= brightOffset {
			return append(params, strconv.Itoa(bright+int(c.Basic-brightOffset)))
		}
		return append(params, strconv.Itoa(base+int(c.Basic)))
	}
}

// channels splits a 0xRRGGBB color.
func channels(rgb uint32) (int, int, int) {
	const shiftR, shiftG, mask = 16, 8, 0xff
	return int(rgb >> shiftR & mask), int(rgb >> shiftG & mask), int(rgb & mask)
}

// xterm 256-color cube: indices 16-231 are a 6×6×6 cube whose levels are
// cubeLevels; 232-255 are 24 grays from 8 to 238 in steps of 10.
const (
	cubeBase  = 16
	cubeSide  = 6
	grayBase  = 232
	grayFirst = 8
	grayStep  = 10
	grayCount = 24
)

//nolint:gochecknoglobals // constant table
var cubeLevels = [cubeSide]int{0, 95, 135, 175, 215, 255}

// rgbTo256 maps a 24-bit color to the nearest xterm 256-color index, from
// the color cube or the gray ramp.
func rgbTo256(rgb uint32) int {
	r, g, b := channels(rgb)
	ri, gi, bi := nearestLevel(r), nearestLevel(g), nearestLevel(b)
	cube := cubeBase + cubeSide*cubeSide*ri + cubeSide*gi + bi
	cubeDist := dist(r, g, b, cubeLevels[ri], cubeLevels[gi], cubeLevels[bi])

	avg := (r + g + b) / 3 //nolint:mnd // mean of three channels
	gi2 := min(max((avg-grayFirst+grayStep/2)/grayStep, 0), grayCount-1)
	gray := grayFirst + gi2*grayStep
	if dist(r, g, b, gray, gray, gray) < cubeDist {
		return grayBase + gi2
	}
	return cube
}

func nearestLevel(v int) int {
	best, bestD := 0, math.MaxInt
	for i, l := range cubeLevels {
		if d := (v - l) * (v - l); d < bestD {
			best, bestD = i, d
		}
	}
	return best
}

func dist(r1, g1, b1, r2, g2, b2 int) int {
	dr, dg, db := r1-r2, g1-g2, b1-b2
	return dr*dr + dg*dg + db*db
}
