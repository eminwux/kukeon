// Copyright 2026 Emiliano Spinella (eminwux)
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

package initialize

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Masks of an update preview (issue #1849). Like the cell drift diff's
// (#1768) their lengths are fixed, never the value's: a masked value shows
// only whether it is the same on both sides.
const (
	valueMask        = "++++++++"
	valueMaskChanged = "++++++++++++"
)

// Fields of a blueprint parameter and of a list's items.
const (
	fieldName    = "name"
	fieldDefault = "default"
)

// shownValues are the Config values, and the defaults of the blueprint
// parameters, a preview shows: facts composition takes from the team's
// selections (pkg/team/compose, bindValues). Every other one can hold a
// credential, such as a spec.parameters value or a role's default, and is
// masked.
var shownValues = map[string]bool{ //nolint:gochecknoglobals // read-only membership list
	"IMAGE": true, "ROLE_SOURCE_DIR": true, "ROLE_PATH": true, "ROLE_NAME": true, "INITIAL_PATH": true,
	"HARNESS_SETTINGS": true, "PROJECT_DIR": true, "AGENT_NAME": true, "CLEAN_SKILLS": true,
	"STATE_VOLUME": true, "STATE_VOLUME_REALM": true, "STATE_VOLUME_SPACE": true, "STATE_VOLUME_STACK": true,
}

// urlUserinfo is the userinfo of an http(s) URL, which can be a token. An ssh
// URL's is only a login name.
var urlUserinfo = regexp.MustCompile(`(?i)(https?://)[^/\s@]+@`)

// masker masks one document. seen holds the values it masked, by path; other
// holds those of the document's other side, when there is one.
type masker struct {
	seen, other map[string]string
}

// maskPair masks two versions of one YAML document; either may be empty. A
// value that differs gets a longer mask on the right.
func maskPair(before, after []byte) (string, string, error) {
	left := &masker{seen: map[string]string{}}
	maskedBefore, err := left.document(before)
	if err != nil {
		return "", "", err
	}
	right := &masker{seen: map[string]string{}, other: left.seen}
	maskedAfter, err := right.document(after)
	if err != nil {
		return "", "", err
	}
	return maskedBefore, maskedAfter, nil
}

func (m *masker) document(raw []byte) (string, error) {
	if len(raw) == 0 {
		return "", nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return "", fmt.Errorf("mask document: %w", err)
	}
	m.walk(&doc, "", "")
	out, err := encodeDocument(&doc)
	return string(out), err
}

// mask hides value, which is at path. A path that occurs again is numbered,
// so a repeated env key is compared with its own counterpart.
func (m *masker) mask(path, value string) string {
	key := path
	for n := 2; ; n++ {
		if _, taken := m.seen[key]; !taken {
			break
		}
		key = path + "#" + strconv.Itoa(n)
	}
	m.seen[key] = value
	if other, ok := m.other[key]; ok && other != value {
		return valueMaskChanged
	}
	return valueMask
}

// walk masks what is under node. key is the mapping key node is the value
// of, and empty for a list's item.
func (m *masker) walk(node *yaml.Node, path, key string) {
	switch node.Kind { //nolint:exhaustive // an alias cannot occur in an encoded document
	case yaml.DocumentNode:
		for _, child := range node.Content {
			m.walk(child, path, "")
		}
	case yaml.MappingNode:
		m.mapping(node, path, key)
	case yaml.SequenceNode:
		for i, child := range node.Content {
			childPath := path + "[" + itemName(child, i) + "]"
			switch {
			case key == "env" && child.Kind == yaml.ScalarNode:
				m.envEntry(child, path)
			case key == "parameters" && child.Kind == yaml.MappingNode:
				m.parameter(child, childPath)
			default:
				m.walk(child, childPath, "")
			}
		}
	case yaml.ScalarNode:
		if urlUserinfo.MatchString(node.Value) {
			masked := m.mask(path, urlUserinfo.FindString(node.Value))
			node.Value = urlUserinfo.ReplaceAllString(node.Value, "${1}"+masked+"@")
		}
	}
}

func (m *masker) mapping(node *yaml.Node, path, key string) {
	const pair = 2
	for i := 0; i+1 < len(node.Content); i += pair {
		name, value := node.Content[i].Value, node.Content[i+1]
		childPath := path + "." + name
		if key == "values" && value.Kind == yaml.ScalarNode && !shownValues[name] {
			setMask(value, m.mask(childPath, value.Value))
			continue
		}
		m.walk(value, childPath, name)
	}
}

// envEntry masks the value of a KEY=value entry. One without "=" has no key
// to show and is masked whole.
func (m *masker) envEntry(node *yaml.Node, path string) {
	key, value, ok := strings.Cut(node.Value, "=")
	if !ok {
		setMask(node, m.mask(path+".env", node.Value))
		return
	}
	setMask(node, key+"="+m.mask(path+".env."+key, value))
}

// parameter masks a blueprint parameter's default, unless its value is shown.
func (m *masker) parameter(node *yaml.Node, path string) {
	var name string
	var def *yaml.Node
	const pair = 2
	for i := 0; i+1 < len(node.Content); i += pair {
		switch node.Content[i].Value {
		case fieldName:
			name = node.Content[i+1].Value
		case fieldDefault:
			def = node.Content[i+1]
		}
	}
	if def != nil && def.Value != "" && !shownValues[name] {
		setMask(def, m.mask(path+".default", def.Value))
	}
	m.walk(node, path, "")
}

func setMask(node *yaml.Node, value string) {
	node.Kind, node.Tag, node.Style, node.Value = yaml.ScalarNode, "!!str", 0, value
	node.Content = nil
}

// itemName identifies a list's item by its name or id, so a value is still
// compared with its counterpart when items are added or moved, else by its
// position.
func itemName(node *yaml.Node, index int) string {
	const pair = 2
	if node.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(node.Content); i += pair {
			if k := node.Content[i].Value; (k == fieldName || k == "id") && node.Content[i+1].Value != "" {
				return node.Content[i+1].Value
			}
		}
	}
	return strconv.Itoa(index)
}

// encodeDocument encodes a document the way previews show one.
func encodeDocument(value any) ([]byte, error) {
	const indent = 2
	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(indent)
	if err := encoder.Encode(value); err != nil {
		return nil, fmt.Errorf("encode document: %w", err)
	}
	if err := encoder.Close(); err != nil {
		return nil, fmt.Errorf("encode document: %w", err)
	}
	return buf.Bytes(), nil
}
