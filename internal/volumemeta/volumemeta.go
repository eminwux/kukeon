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

// Package volumemeta reads and decodes a Volume's manifest: the part of its
// spec kukeond keeps beside the volume directory, under the scope's
// root-only volume-meta/ directory. The runner writes it; the runner, the
// cascade reclaim and the mount resolver read it. A host Volume (issue #1877)
// has a manifest and no volume directory, so the manifest is what says it
// exists and where it points.
package volumemeta

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/util/fs"
)

// Manifest is the on-disk shape of a volume's manifest. A volume has one when
// it is retained, tagged as a login identity (issue #1685) or a host Volume
// (issue #1877). Presence alone does not imply Retain: cascade purge reads
// ReclaimPolicy.
type Manifest struct {
	ReclaimPolicy string `json:"reclaimPolicy,omitempty"`
	Connector     string `json:"connector,omitempty"`
	Method        string `json:"method,omitempty"`
	LoginMarker   string `json:"loginMarker,omitempty"`
	HostPath      string `json:"hostPath,omitempty"`
	HostUID       int    `json:"hostUID,omitempty"`
}

// IsHost reports whether the manifest belongs to a host Volume.
func (m Manifest) IsHost() bool { return m.HostPath != "" }

// Decode parses a manifest's bytes.
func Decode(data []byte) (Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// CoordsSafe reports whether a volume's name and scope coordinates are each a
// single path segment, so the paths built from them stay in that scope's
// tree. Space and stack may be empty (a realm- or space-scoped volume); realm
// and name may not.
func CoordsSafe(realm, space, stack, name string) bool {
	for _, seg := range []string{realm, space, stack, name} {
		if seg == "." || seg == ".." || strings.ContainsAny(seg, "/\\\x00") {
			return false
		}
	}
	return name != "" && realm != ""
}

// Read reads the manifest of the volume name in the given scope under
// runPath. A missing manifest returns the zero manifest and found=false.
// Coordinates that are not single path segments fail with
// errdefs.ErrPathEscapesScope, and the read itself cannot leave runPath's
// data root.
func Read(runPath, realm, space, stack, name string) (Manifest, bool, error) {
	if !CoordsSafe(realm, space, stack, name) {
		return Manifest{}, false, fmt.Errorf("%w: volume %q in realm %q, space %q, stack %q",
			errdefs.ErrPathEscapesScope, name, realm, space, stack)
	}
	path := fs.VolumeMetaPath(runPath, realm, space, stack, name)
	data, err := fs.ReadFileIn(fs.MetadataRoot(runPath), path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Manifest{}, false, nil
		}
		return Manifest{}, false, err
	}
	m, err := Decode(data)
	if err != nil {
		return Manifest{}, false, fmt.Errorf("parse volume manifest %q: %w", path, err)
	}
	return m, true, nil
}

// ReadHost returns the manifest of a host Volume, or found=false when the
// volume has no manifest or its manifest is not a host Volume's.
func ReadHost(runPath, realm, space, stack, name string) (Manifest, bool, error) {
	m, found, err := Read(runPath, realm, space, stack, name)
	if err != nil || !found || !m.IsHost() {
		return Manifest{}, false, err
	}
	return m, true, nil
}
