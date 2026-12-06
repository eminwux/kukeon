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

package shared_test

import (
	"bytes"
	"testing"

	"github.com/eminwux/kukeon/cmd/kuke/get/shared"
	"github.com/spf13/cobra"
)

type renderItem struct {
	Name string `json:"name" yaml:"name"`
	Note string `json:"note" yaml:"note"`
}

func renderColumns() shared.Columns[renderItem] {
	return shared.Columns[renderItem]{
		Empty: "No items found.",
		List: []shared.Column[renderItem]{
			{Header: "NAME", Value: func(i *renderItem) string { return i.Name }},
			{Header: "NOTE", Wide: true, Value: func(i *renderItem) string { return i.Note }},
		},
	}
}

func render(t *testing.T, format shared.OutputFormat, items []renderItem) string {
	t.Helper()
	var out bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&out)
	if err := shared.Render(cmd, format, items, renderColumns()); err != nil {
		t.Fatalf("Render: %v", err)
	}
	return out.String()
}

func TestRender(t *testing.T) {
	items := []renderItem{{Name: "a", Note: "x"}}
	tests := []struct {
		name   string
		format shared.OutputFormat
		items  []renderItem
		want   string
	}{
		{name: "table", format: shared.OutputFormatTable, items: items, want: "NAME\n----\na   \n"},
		{name: "wide", format: shared.OutputFormatWide, items: items, want: "NAME  NOTE\n----  ----\na     x   \n"},
		{
			name:   "wide resolved through ResolveWideOutput",
			format: shared.WideFormat(shared.OutputFormatTable, true),
			items:  items,
			want:   "NAME  NOTE\n----  ----\na     x   \n",
		},
		{name: "empty", format: shared.OutputFormatTable, items: nil, want: "No items found.\n"},
		{name: "yaml", format: shared.OutputFormatYAML, items: items, want: "- name: a\n  note: x\n"},
		{
			name:   "json",
			format: shared.OutputFormatJSON,
			items:  items,
			want:   "[\n  {\n    \"name\": \"a\",\n    \"note\": \"x\"\n  }\n]\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := render(t, tt.format, tt.items); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRenderOne(t *testing.T) {
	item := renderItem{Name: "a", Note: "x"}
	var out bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&out)
	if err := shared.RenderOne(cmd, shared.OutputFormatYAML, &item, renderColumns()); err != nil {
		t.Fatalf("RenderOne: %v", err)
	}
	if got, want := out.String(), "name: a\nnote: x\n"; got != want {
		t.Errorf("yaml: got %q, want %q", got, want)
	}
	out.Reset()
	if err := shared.RenderOne(cmd, shared.OutputFormatWide, &item, renderColumns()); err != nil {
		t.Fatalf("RenderOne: %v", err)
	}
	if got, want := out.String(), "NAME  NOTE\n----  ----\na     x   \n"; got != want {
		t.Errorf("wide: got %q, want %q", got, want)
	}
}
