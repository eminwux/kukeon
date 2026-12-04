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

package fs_test

import (
	"path/filepath"
	"testing"

	"github.com/eminwux/kukeon/internal/consts"
	"github.com/eminwux/kukeon/internal/util/fs"
)

// TestIsKukeonEntry pins the prefix rule (issue #1720): every name kukeon
// gives an entry of a realm, space, stack or cell directory is a kukeon entry,
// and a name a scope may carry is not.
func TestIsKukeonEntry(t *testing.T) {
	const run, r, sp, st, c = "/run", "alpha", "sp", "st", "c"
	conflist, err := fs.SpaceNetworkConfigPath(run, r, sp)
	if err != nil {
		t.Fatal(err)
	}
	owned := []string{
		consts.KukeonMetadataFile,
		consts.KukeonMetadataFile + ".lock",
		consts.KukeonSecretsSubdir,
		consts.KukeonBlueprintsSubdir,
		consts.KukeonConfigsSubdir,
		consts.KukeonConfigStatusSubdir,
		consts.KukeonVolumesSubdir,
		consts.KukeonVolumeMetaSubdir,
		consts.KukeonHealthReportsSubdir,
		consts.KukeonTeamsSubdir,
		consts.KukeonTeamDefaultsSubdir,
		consts.KukeonSourcesSubdir,
		filepath.Base(conflist),
		filepath.Base(fs.SpaceSubnetStatePath(run, r, sp)),
		filepath.Base(fs.CellEtcHostsPath(run, r, sp, st, c)),
		filepath.Base(fs.CellEtcHostnamePath(run, r, sp, st, c)),
		filepath.Base(fs.CellEtcResolvConfPath(run, r, sp, st, c)),
	}
	for _, name := range owned {
		if !fs.IsKukeonEntry(name) {
			t.Errorf("IsKukeonEntry(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"secrets", "default", "etc-hosts", "etc-resolv.conf", "kukeond", "tty", "log"} {
		if fs.IsKukeonEntry(name) {
			t.Errorf("IsKukeonEntry(%q) = true, want false", name)
		}
	}
}

// TestDocumentName pins the stored document file names (issue #1720): a
// document is <name>.yaml, a name ending in ".yaml" round-trips, and other
// files (temp files, extension-less names) are not documents.
func TestDocumentName(t *testing.T) {
	for _, name := range []string{"web", "a.b", "web.yaml"} {
		got, ok := fs.DocumentName(fs.DocumentFileName(name))
		if !ok || got != name {
			t.Errorf("DocumentName(DocumentFileName(%q)) = %q, %v", name, got, ok)
		}
	}
	for _, file := range []string{"web", ".config-123.tmp", ".yaml", ".blueprint-1.yaml", "web.yml"} {
		if got, ok := fs.DocumentName(file); ok {
			t.Errorf("DocumentName(%q) = %q, true; want not a document", file, got)
		}
	}
	paths := map[string]string{
		"blueprint":     fs.BlueprintPath("/run", "r", "", "", "web"),
		"config":        fs.ConfigPath("/run", "r", "s", "", "web"),
		"config status": fs.ConfigStatusPath("/run", "r", "s", "t", "web"),
		"health report": fs.HealthReportPath("/run", "web"),
		"team":          fs.TeamPath("/run", "r", "web"),
		"source":        fs.SourcePath("/run", "r", "web"),
	}
	for kind, path := range paths {
		if filepath.Base(path) != "web.yaml" {
			t.Errorf("%s path = %s, want a web.yaml file", kind, path)
		}
	}
}
