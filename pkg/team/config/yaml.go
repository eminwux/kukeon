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

package config

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// DecodeDefaults accepts exactly one strict TeamDefaults document and returns
// a validated model.
func DecodeDefaults(r io.Reader) (*TeamDefaults, error) {
	var cfg TeamDefaults
	if err := decodeDocument(r, &cfg); err != nil {
		return nil, err
	}
	if err := Validate(&cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// DecodeStoredDefaults decodes a TeamDefaults as kukeond stores it (#1643):
// its default roles and harnesses name stored Sources, which it does not
// list, so their sources are not checked here but at composition. A document
// that lists spec.defaults.sources is rejected (ValidateStoredDefaults).
func DecodeStoredDefaults(r io.Reader) (*TeamDefaults, error) {
	var cfg TeamDefaults
	if err := decodeDocument(r, &cfg); err != nil {
		return nil, err
	}
	if err := ValidateStoredDefaults(&cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// DecodeStrict decodes exactly one YAML document into out, rejecting unknown
// and duplicate fields and scalars of the wrong type, with the same messages
// the team decoders give. It validates no field values.
func DecodeStrict(r io.Reader, out any) error {
	return decodeDocument(r, out)
}

// DecodeStrictSpec is DecodeStrict for a document an operator supplies: it
// ignores a top-level status, which only kukeond writes. The output of
// `kuke get team NAME -o yaml` can then be applied unchanged (issue #1849).
func DecodeStrictSpec(r io.Reader, out any) error {
	return decodeNode(r, out, dropStatus)
}

func decodeDocument(r io.Reader, out any) error {
	return decodeNode(r, out, nil)
}

// dropStatus removes the top-level status entries of a document's mapping.
func dropStatus(root *yaml.Node) {
	if root.Kind != yaml.MappingNode {
		return
	}
	const pair = 2
	kept := make([]*yaml.Node, 0, len(root.Content))
	for i := 0; i+1 < len(root.Content); i += pair {
		if root.Content[i].Kind == yaml.ScalarNode && root.Content[i].Value == "status" {
			continue
		}
		kept = append(kept, root.Content[i], root.Content[i+1])
	}
	root.Content = kept
}

// decodeNode decodes one document into out; prepare, when set, edits its root
// node before the schema check.
func decodeNode(r io.Reader, out any, prepare func(*yaml.Node)) error {
	input := &errorReader{Reader: r}
	decoder := yaml.NewDecoder(input)
	var doc yaml.Node
	err := decoder.Decode(&doc)
	if input.err != nil {
		return fmt.Errorf("config: read YAML: %w", input.err)
	}
	if err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("config: empty YAML input")
		}
		return fmt.Errorf("config: invalid YAML: %w", err)
	}
	if len(doc.Content) != 1 {
		return errors.New("config: empty YAML document")
	}
	if prepare != nil {
		prepare(doc.Content[0])
	}
	if schemaErr := checkNode(doc.Content[0], reflect.TypeOf(out).Elem(), "", map[*yaml.Node]bool{}); schemaErr != nil {
		return schemaErr
	}
	if decodeErr := doc.Decode(out); decodeErr != nil {
		return fmt.Errorf("config: %w", decodeErr)
	}
	var extra yaml.Node
	err = decoder.Decode(&extra)
	if input.err != nil {
		return fmt.Errorf("config: read trailing YAML: %w", input.err)
	}
	if !errors.Is(err, io.EOF) {
		if err != nil {
			return fmt.Errorf("config: trailing YAML: %w", err)
		}
		return errors.New("config: expected exactly one YAML document")
	}
	return nil
}

// strTag is the YAML tag of a string scalar.
const strTag = "!!str"

// checkNode validates the schema before decoding, retaining full field paths in
// diagnostics and preventing aliases from bypassing unknown/duplicate-key checks.
func checkNode(n *yaml.Node, typ reflect.Type, field string, active map[*yaml.Node]bool) error {
	if active[n] {
		return fmt.Errorf("%s: cyclic YAML alias", location(field))
	}
	active[n] = true
	defer delete(active, n)
	if n.Kind == yaml.AliasNode {
		return checkNode(n.Alias, typ, field, active)
	}
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	// A role's task entry is a bare task name or a mapping (TaskSelection); the
	// mapping form falls through to the struct check below.
	if typ == reflect.TypeOf(TaskSelection{}) && n.Kind == yaml.ScalarNode {
		if n.Tag != strTag {
			return fmt.Errorf("%s: expected a task name or a mapping", location(field))
		}
		return nil
	}
	// A harness entry is a name (issue #1731); the removed mapping form is
	// refused with the fix.
	if typ == reflect.TypeOf(Harness{}) {
		if n.Kind == yaml.ScalarNode && n.Tag == strTag {
			return nil
		}
		var h Harness
		if err := h.UnmarshalYAML(n); err != nil {
			return fmt.Errorf("%s: %w", location(field), err)
		}
		return fmt.Errorf("%s: expected a harness name", location(field))
	}
	// Check scalar types before YAML can coerce them into strings.
	switch typ.Kind() { //nolint:exhaustive // Other kinds cannot occur in this schema.
	case reflect.Struct:
		if n.Kind != yaml.MappingNode || n.Tag != "!!map" {
			return fmt.Errorf("%s: expected mapping", location(field))
		}
		fields := map[string]reflect.Type{}
		collectFields(typ, fields)
		seen := map[string]bool{}
		for i := 0; i < len(n.Content); i += 2 {
			key, value := n.Content[i], n.Content[i+1]
			name := key.Value
			next := name
			if field != "" {
				next = field + "." + name
			}
			if key.Kind != yaml.ScalarNode || key.Tag != strTag {
				return fmt.Errorf("%s: expected string field name (line %d)", location(field), key.Line)
			}
			if seen[name] {
				return fmt.Errorf("%s: duplicate key (line %d)", next, key.Line)
			}
			seen[name] = true
			childType, ok := fields[name]
			if !ok && name == "git" && field == "spec" {
				return fmt.Errorf(
					"%s: spec.git was removed; store your git identity with kuke connector import git --default (line %d)",
					next,
					key.Line,
				)
			}
			if !ok {
				return fmt.Errorf("%s: unknown field (line %d)", next, key.Line)
			}
			if err := checkNode(value, childType, next, active); err != nil {
				return err
			}
		}
	case reflect.Map:
		if n.Kind != yaml.MappingNode {
			return fmt.Errorf("%s: expected mapping", location(field))
		}
		seen := map[string]bool{}
		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i]
			if key.Tag != strTag || seen[key.Value] {
				return fmt.Errorf("%s: invalid or duplicate key", location(field))
			}
			seen[key.Value] = true
			if err := checkNode(n.Content[i+1], typ.Elem(), field+"."+key.Value, active); err != nil {
				return err
			}
		}
	case reflect.Slice:
		if n.Kind != yaml.SequenceNode || n.Tag != "!!seq" {
			return fmt.Errorf("%s: expected list", location(field))
		}
		for i, child := range n.Content {
			if err := checkNode(child, typ.Elem(), fmt.Sprintf("%s[%d]", field, i), active); err != nil {
				return err
			}
		}
	case reflect.String:
		if n.Kind != yaml.ScalarNode || n.Tag != strTag {
			return fmt.Errorf("%s: expected string", location(field))
		}
		if (strings.HasPrefix(field, "spec.defaults.roles[") || strings.HasPrefix(field, "spec.roles[")) &&
			strings.HasSuffix(field, ".harness") {
			if err := required(field, n.Value); err != nil {
				return err
			}
		}
		if strings.HasSuffix(field, ".initialPath") {
			if n.Value == "" {
				return fmt.Errorf("%s: omit the field for home fallback or use $HOME", field)
			}
			if err := validateInitialPath(field, n.Value); err != nil {
				return err
			}
		}
	case reflect.Bool:
		if n.Kind != yaml.ScalarNode || n.Tag != "!!bool" {
			return fmt.Errorf("%s: expected boolean", location(field))
		}
	}
	return nil
}

// collectFields maps each YAML field name of typ to its type, flattening
// `,inline` fields the way the decoder does.
func collectFields(typ reflect.Type, fields map[string]reflect.Type) {
	for i := range typ.NumField() {
		f := typ.Field(i)
		tag := strings.Split(f.Tag.Get("yaml"), ",")
		if slices.Contains(tag[1:], "inline") {
			collectFields(f.Type, fields)
			continue
		}
		fields[tag[0]] = f.Type
	}
}

func location(field string) string {
	if field == "" {
		return "config"
	}
	return field
}

// Encode validates before writing and preserves semantic selection-list values.
// Neither validation nor encoding mutates cfg.
func Encode(w io.Writer, cfg *TeamDefaults) error {
	if err := Validate(cfg); err != nil {
		return err
	}
	output := &errorWriter{Writer: w}
	encoder := yaml.NewEncoder(output)
	const yamlIndent = 2
	encoder.SetIndent(yamlIndent)
	err := encoder.Encode(cfg)
	if err == nil {
		err = encoder.Close()
	}
	if output.err != nil {
		return fmt.Errorf("config: write YAML: %w", output.err)
	}
	if err != nil {
		return fmt.Errorf("config: encode YAML: %w", err)
	}
	return nil
}

// The YAML library stringifies stream errors. Capture their original values so
// callers can still inspect them with errors.Is and errors.As.
type errorReader struct {
	io.Reader

	err error
}

func (r *errorReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err != nil && !errors.Is(err, io.EOF) && r.err == nil {
		r.err = err
	}
	return n, err
}

type errorWriter struct {
	io.Writer

	err error
}

func (w *errorWriter) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	if n < len(p) && err == nil {
		err = io.ErrShortWrite
	}
	if err != nil && w.err == nil {
		w.err = err
	}
	return n, err
}
