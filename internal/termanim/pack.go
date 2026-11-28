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
	"embed"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
)

// Layers a pack belongs to.
const (
	// LayerSystem packs are drawn by kuketty inside the container's terminal
	// stream: every attacher sees the same frames.
	LayerSystem = "system"
	// LayerUI packs are drawn by kuke and the web UI on the client side,
	// following each user's preferences.
	LayerUI = "ui"
)

// Scene names the default packs provide.
const (
	SceneBoot     = "boot"
	SceneFailed   = "failed"
	SceneStarting = "starting"
	SceneExit     = "exit"
	SceneStopping = "stopping"
)

// DefaultPack is the name of the pack each layer ships.
const DefaultPack = "default"

//go:embed packs
var packFS embed.FS

// Palette is a pack's colors, by role.
type Palette struct {
	Primary, Accent, Highlight, Text, Muted, Error Color
}

// Pack is a set of scenes sharing a mark and a palette.
type Pack struct {
	Layer, Name string
	Palette     Palette
	mark        mask
	scenes      []string
}

// packFile is pack.json.
type packFile struct {
	Layer   string               `json:"layer"`
	Name    string               `json:"name"`
	Mark    string               `json:"mark"`
	Scenes  []string             `json:"scenes"`
	Palette map[string]colorFile `json:"palette"`
}

type colorFile struct {
	RGB   string `json:"rgb"`
	Basic uint8  `json:"basic"`
}

// LoadPack reads the embedded pack name of layer (LayerSystem or LayerUI).
func LoadPack(layer, name string) (*Pack, error) {
	dir := path.Join("packs", layer, name)
	data, err := packFS.ReadFile(path.Join(dir, "pack.json"))
	if err != nil {
		return nil, fmt.Errorf("termanim: pack %s/%s: %w", layer, name, err)
	}
	var pf packFile
	if err = json.Unmarshal(data, &pf); err != nil {
		return nil, fmt.Errorf("termanim: pack %s/%s: %w", layer, name, err)
	}
	if pf.Layer != layer || pf.Name != name {
		return nil, fmt.Errorf("termanim: pack %s/%s declares itself %s/%s", layer, name, pf.Layer, pf.Name)
	}
	markData, err := packFS.ReadFile(path.Join("packs", "marks", pf.Mark+".txt"))
	if err != nil {
		return nil, fmt.Errorf("termanim: pack %s/%s mark %q: %w", layer, name, pf.Mark, err)
	}
	m, err := parseMask(string(markData))
	if err != nil {
		return nil, fmt.Errorf("termanim: pack %s/%s mark %q: %w", layer, name, pf.Mark, err)
	}
	pal, err := parsePalette(pf.Palette)
	if err != nil {
		return nil, fmt.Errorf("termanim: pack %s/%s: %w", layer, name, err)
	}
	for _, s := range pf.Scenes {
		if _, ok := sceneKinds[s]; !ok {
			return nil, fmt.Errorf("termanim: pack %s/%s: unknown scene %q", layer, name, s)
		}
	}
	return &Pack{Layer: layer, Name: name, Palette: pal, mark: m, scenes: pf.Scenes}, nil
}

// MustLoadPack is LoadPack for the embedded default packs, which are
// covered by tests: a failure is a build defect.
func MustLoadPack(layer, name string) *Pack {
	p, err := LoadPack(layer, name)
	if err != nil {
		panic(err)
	}
	return p
}

// Scene returns the pack's scene called name.
func (p *Pack) Scene(name string) (Scene, error) {
	if !slices.Contains(p.scenes, name) {
		return nil, fmt.Errorf("termanim: pack %s/%s has no scene %q", p.Layer, p.Name, name)
	}
	return sceneKinds[name](p), nil
}

// Tier returns the size tier a cols×rows terminal gets from this pack's
// scenes: the full mark when it fits at scale 1 above the text block, the
// compact wordmark from LineMinCols×LineMinRows up, a single status line
// below that.
func (p *Pack) Tier(cols, rows int) Tier {
	switch {
	case cols < LineMinCols || rows < LineMinRows:
		return TierLine
	case cols >= p.mark.w && rows >= p.mark.rows()+fullTextRows:
		return TierFull
	default:
		return TierCompact
	}
}

// FullMinRows is the fewest rows that show the full mark.
func (p *Pack) FullMinRows() int { return p.mark.rows() + fullTextRows }

// rgbHexDigits is the length of a palette color without its '#'.
const rgbHexDigits = 6

// paletteRoles are the roles every palette must set.
//
//nolint:gochecknoglobals // constant table
var paletteRoles = []string{"primary", "accent", "highlight", "text", "muted", "error"}

func parsePalette(in map[string]colorFile) (Palette, error) {
	colors := make(map[string]Color, len(paletteRoles))
	for _, role := range paletteRoles {
		cf, ok := in[role]
		if !ok {
			return Palette{}, fmt.Errorf("palette has no %q color", role)
		}
		hex := strings.TrimPrefix(cf.RGB, "#")
		v, err := strconv.ParseUint(hex, 16, 32)
		if err != nil || len(hex) != rgbHexDigits {
			return Palette{}, fmt.Errorf("palette %q: bad rgb %q", role, cf.RGB)
		}
		if cf.Basic > basicMask {
			return Palette{}, fmt.Errorf("palette %q: basic %d is not 0-15", role, cf.Basic)
		}
		colors[role] = RGB(uint32(v), cf.Basic)
	}
	return Palette{
		Primary:   colors["primary"],
		Accent:    colors["accent"],
		Highlight: colors["highlight"],
		Text:      colors["text"],
		Muted:     colors["muted"],
		Error:     colors["error"],
	}, nil
}
