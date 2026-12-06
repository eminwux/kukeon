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

// Package buildinfo holds the kukeon build version, so every package — the
// CLI, kukeond's RPC service, the web server — reads it without importing
// cmd/config.
package buildinfo

import "sync/atomic"

// version is the kuke/kukeond build version. The build sets it at link time:
//
//	-ldflags "-X github.com/eminwux/kukeon/internal/util/buildinfo.version=<version>"
var version = "0.1.0"

// override replaces version once SetVersion is called.
//
//nolint:gochecknoglobals // process-wide build version
var override atomic.Pointer[string]

// SetVersion replaces the build version for the rest of the process. Tests
// use it to exercise version-dependent paths.
func SetVersion(v string) { override.Store(&v) }

// Version returns the build version.
func Version() string {
	if v := override.Load(); v != nil {
		return *v
	}
	return version
}
