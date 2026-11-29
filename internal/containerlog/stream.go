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

package containerlog

import (
	"errors"
	"os"

	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

// Stream is a container's output stream as resolved on the host: the file
// and the format it holds.
type Stream struct {
	Path       string
	Format     string // FormatRaw or FormatAsciicast
	Attachable bool
}

// Locate returns the output stream of the container spec describes — the
// stream `kuke log --container <id>` reads. The format comes from the file
// chosen, never from its bytes: a runtime log may begin with a JSON object
// that passes an asciicast header test.
//
//   - Attachable: capture.cast (asciicast) when it exists; otherwise the raw
//     capture a container started before issue #1783 still writes, when it
//     exists; otherwise capture.cast, so a missing-file error names the file
//     the container will write.
//   - Any other container: the runtime shim's log (raw).
func Locate(runPath string, spec intmodel.ContainerSpec) Stream {
	if !spec.Attachable {
		return Stream{
			Path: fs.ContainerLogPath(
				runPath, spec.RealmName, spec.SpaceName, spec.StackName, spec.CellName, spec.ID,
			),
			Format: FormatRaw,
		}
	}
	cast := fs.ContainerCapturePath(runPath, spec.RealmName, spec.SpaceName, spec.StackName, spec.CellName, spec.ID)
	if !isNotExist(cast) {
		return Stream{Path: cast, Format: FormatAsciicast, Attachable: true}
	}
	raw := fs.ContainerRawCapturePath(runPath, spec.RealmName, spec.SpaceName, spec.StackName, spec.CellName, spec.ID)
	if !isNotExist(raw) {
		return Stream{Path: raw, Format: FormatRaw, Attachable: true}
	}
	return Stream{Path: cast, Format: FormatAsciicast, Attachable: true}
}

// Read returns one chunk of the stream with the reader its format needs:
// ReadAsciicast for a recording, Read for a raw stream.
func (s Stream) Read(req kukeonv1.ContainerLogRequest) (kukeonv1.ContainerLogResult, error) {
	if s.Format == FormatAsciicast {
		return ReadAsciicast(s.Path, req)
	}
	return Read(s.Path, req)
}

// isNotExist reports whether path is known not to exist. Any other stat
// error counts as existing, so the read that follows reports it.
func isNotExist(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, os.ErrNotExist)
}
