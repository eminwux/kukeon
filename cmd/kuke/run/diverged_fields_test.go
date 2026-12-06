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

package run

import (
	"reflect"
	"strings"
	"testing"

	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// notComparedContainerFields returns the ContainerSpec fields (by YAML name)
// divergedContainerFields deliberately does not compare, each with the reason.
func notComparedContainerFields() map[string]string {
	return map[string]string{
		"id":           "the container's identity, matched by divergedFields",
		"containerdId": "filled by the runner",
		"realmId":      "filled by the runner from the cell",
		"spaceId":      "filled by the runner from the cell",
		"stackId":      "filled by the runner from the cell",
		"cellId":       "filled by the runner from the cell",
		"root":         "compared by divergedFields, which skips the runner's root container",
		// Stamped by kukeond on the kuketty-mounted document only; always zero on
		// the persisted cell (issue #641).
		"kukeonGroupGID": "daemon transport field",
		// Inherited from space.spec.defaults.container: post-merge on disk,
		// pre-merge in the file (modelhub.ApplySpaceDefaultsToContainer).
		"user":                   "space default",
		"readOnlyRootFilesystem": "space default",
		"capabilities":           "space default",
		"securityOpts":           "space default",
		"tmpfs":                  "space default",
		"resources":              "space default",
	}
}

// TestDivergedContainerFieldsCoversContainerSpec walks every ContainerSpec
// field: each must either be reported by divergedContainerFields when the
// file sets it to a value the cell does not have, or be listed in
// notComparedContainerFields. A new field added to ContainerSpec fails here
// until it is compared or listed, so `kuke run -f` cannot silently re-attach
// to a cell whose spec changed (issue #1979).
func TestDivergedContainerFieldsCoversContainerSpec(t *testing.T) {
	specType := reflect.TypeFor[v1beta1.ContainerSpec]()
	notCompared := notComparedContainerFields()
	seen := map[string]bool{}
	for i := range specType.NumField() {
		field := specType.Field(i)
		name, _, _ := strings.Cut(field.Tag.Get("yaml"), ",")
		if name == "" || name == "-" {
			t.Fatalf("ContainerSpec.%s has no yaml name", field.Name)
		}
		seen[name] = true
		if _, skipped := notCompared[name]; skipped {
			continue
		}
		var desired v1beta1.ContainerSpec
		setNonZero(reflect.ValueOf(&desired).Elem().Field(i))
		diffs := divergedContainerFields(v1beta1.ContainerSpec{}, desired)
		found := false
		for _, diff := range diffs {
			if strings.HasPrefix(diff, name+" (") {
				found = true
			}
		}
		if !found {
			t.Errorf("ContainerSpec.%s (%q) changed in the file but divergedContainerFields reported %v; "+
				"compare it there or list it in notComparedContainerFields", field.Name, name, diffs)
		}
	}
	for name := range notCompared {
		if !seen[name] {
			t.Errorf("notComparedContainerFields lists %q, which ContainerSpec no longer has", name)
		}
	}
}

// setNonZero gives v a non-zero value, recursing into pointers, structs,
// slices and maps so that the value differs from an unset one by content.
func setNonZero(v reflect.Value) {
	switch v.Kind() { //nolint:exhaustive // ContainerSpec uses no other kinds; default panics.
	case reflect.String:
		v.SetString("x")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(1)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(1)
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		setNonZero(v.Elem())
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		setNonZero(v.Index(0))
	case reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
		key, elem := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		setNonZero(key)
		setNonZero(elem)
		v.SetMapIndex(key, elem)
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				setNonZero(v.Field(i))
			}
		}
	default:
		panic("setNonZero: unsupported kind " + v.Kind().String())
	}
}

// TestDivergedContainerFieldsIgnoresRunnerCNIConfigPath pins that the
// conflist path the runner writes into a container that names none is not
// reported against a file that omits it, while a path the file sets is.
func TestDivergedContainerFieldsIgnoresRunnerCNIConfigPath(t *testing.T) {
	actual := v1beta1.ContainerSpec{ID: "web", CNIConfigPath: "/opt/kukeon/cni/default.conflist"}
	if diffs := divergedContainerFields(actual, v1beta1.ContainerSpec{ID: "web"}); len(diffs) != 0 {
		t.Fatalf("runner-filled cniConfigPath reported as divergence: %v", diffs)
	}
	desired := v1beta1.ContainerSpec{ID: "web", CNIConfigPath: "/etc/cni/custom.conflist"}
	if diffs := divergedContainerFields(actual, desired); len(diffs) != 1 {
		t.Fatalf("a changed cniConfigPath was not reported: %v", diffs)
	}
}

// TestDivergedContainerFieldsEmptyNestedBlocks pins that an empty repos list
// or git block in the file equals the omitted one the cell document stores.
func TestDivergedContainerFieldsEmptyNestedBlocks(t *testing.T) {
	actual := v1beta1.ContainerSpec{ID: "web"}
	desired := v1beta1.ContainerSpec{
		ID: "web", Repos: []v1beta1.ContainerRepo{}, Git: &v1beta1.ContainerGit{Sign: []string{}},
	}
	if diffs := divergedContainerFields(actual, desired); len(diffs) != 0 {
		t.Fatalf("empty repos and git reported as divergence: %v", diffs)
	}
}
