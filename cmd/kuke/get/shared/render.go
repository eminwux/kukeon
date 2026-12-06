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

package shared

import "github.com/spf13/cobra"

// Column is one column of a `kuke get <kind>` table.
type Column[T any] struct {
	// Header is the column's title.
	Header string
	// Wide marks a column only `-o wide` shows.
	Wide bool
	// Value renders the column for one item.
	Value func(item *T) string
}

// Columns describes the table and wide views of a `kuke get <kind>` list.
type Columns[T any] struct {
	// Empty is printed instead of the table when there are no items, e.g.
	// "No realms found.".
	Empty string
	// List is the columns in order; the wide ones go after the others.
	List []Column[T]
}

// Render prints items in format: the list as a YAML or JSON document, or a
// table of columns, with the wide columns under `-o wide`. A command that
// resolved its format through ResolveWideOutput passes OutputFormatWide
// back in when wide is set (WideFormat), so `KUKE_GET_OUTPUT=wide` draws the
// wide table too.
func Render[T any](cmd *cobra.Command, format OutputFormat, items []T, columns Columns[T]) error {
	switch format {
	case OutputFormatYAML:
		return PrintYAML(cmd, items)
	case OutputFormatJSON:
		return PrintJSON(cmd, items)
	case OutputFormatTable, OutputFormatWide:
		RenderTable(cmd, items, columns, format == OutputFormatWide)
		return nil
	default:
		return PrintYAML(cmd, items)
	}
}

// RenderOne is Render for one resource: its document under `-o yaml` or
// `-o json`, else a one-row table with the list's columns (kubectl parity).
func RenderOne[T any](cmd *cobra.Command, format OutputFormat, item *T, columns Columns[T]) error {
	switch format { //nolint:exhaustive // table and wide are the default
	case OutputFormatJSON:
		return PrintJSON(cmd, item)
	case OutputFormatYAML:
		return PrintYAML(cmd, item)
	default:
		return Render(cmd, format, []T{*item}, columns)
	}
}

// RenderTable prints items as the table of columns, with the wide columns
// when wide is set, or columns.Empty when there are no items. It is the table
// half of Render, for the commands whose YAML and JSON views are not the
// items themselves.
func RenderTable[T any](cmd *cobra.Command, items []T, columns Columns[T], wide bool) {
	if len(items) == 0 {
		cmd.Println(columns.Empty)
		return
	}
	shown := make([]Column[T], 0, len(columns.List))
	for _, c := range columns.List {
		if !c.Wide || wide {
			shown = append(shown, c)
		}
	}
	headers := make([]string, 0, len(shown))
	for _, c := range shown {
		headers = append(headers, c.Header)
	}
	rows := make([][]string, 0, len(items))
	for i := range items {
		row := make([]string, 0, len(shown))
		for _, c := range shown {
			row = append(row, c.Value(&items[i]))
		}
		rows = append(rows, row)
	}
	PrintTable(cmd, headers, rows)
}

// WideFormat returns format as ResolveWideOutput's caller passes it to Render:
// OutputFormatWide when wide is set, else format unchanged.
func WideFormat(format OutputFormat, wide bool) OutputFormat {
	if wide {
		return OutputFormatWide
	}
	return format
}
