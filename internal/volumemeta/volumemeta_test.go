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

package volumemeta_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/util/fs"
	"github.com/eminwux/kukeon/internal/volumemeta"
)

func TestReadHost(t *testing.T) {
	run := t.TempDir()
	path := fs.VolumeMetaPath(run, "default", "s", "st", "claude")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(volumemeta.Manifest{ReclaimPolicy: "Retain", HostPath: "/home/u/.claude", HostUID: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	m, found, err := volumemeta.ReadHost(run, "default", "s", "st", "claude")
	if err != nil || !found || m.HostPath != "/home/u/.claude" || m.HostUID != 1000 {
		t.Fatalf("ReadHost = %+v, %v, %v", m, found, err)
	}
	if _, found, err = volumemeta.Read(run, "default", "s", "st", "other"); err != nil || found {
		t.Fatalf("Read(missing) found=%v err=%v; want false, nil", found, err)
	}
	if _, found, err = volumemeta.Read(t.TempDir(), "default", "", "", "x"); err != nil || found {
		t.Fatalf("Read(empty run path) found=%v err=%v; want false, nil", found, err)
	}
}

func TestReadRefusesUnsafeCoordinates(t *testing.T) {
	run := t.TempDir()
	for _, c := range []struct{ realm, space, stack, name string }{
		{"..", "", "", "v"},
		{"default", "..", "", "v"},
		{"default", "s", "../x", "v"},
		{"default", "s", "st", ".."},
		{"default", "s", "st", "a/b"},
		{"default", "s", "st", ""},
		{"", "s", "st", "v"},
	} {
		_, found, err := volumemeta.Read(run, c.realm, c.space, c.stack, c.name)
		if found || !errors.Is(err, errdefs.ErrPathEscapesScope) {
			t.Errorf("Read(%+v) found=%v err=%v; want ErrPathEscapesScope", c, found, err)
		}
	}
}
