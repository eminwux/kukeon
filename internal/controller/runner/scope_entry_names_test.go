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

package runner

import (
	"os"
	"slices"
	"sort"
	"testing"

	"github.com/eminwux/kukeon/internal/cni"
	"github.com/eminwux/kukeon/internal/ctr/ctrtest"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
)

// Issue #1720: kukeon's own entries in a realm, space, stack or cell directory
// start with "_", so a child scope named after one of the names those entries
// had before (secrets, blueprints, volumes, etc-hosts, ...) is a separate
// directory. "metadata.json", "network.json" and "network.conflist" are not in
// these lists: a scope name cannot contain "." (naming.ScopeNamePattern), so no
// scope can carry them.

// realmFormerEntryNames are the names of a realm directory's entries before
// issue #1720 that are valid space names.
func realmFormerEntryNames() []string {
	return []string{
		"secrets", "blueprints", "configs", "config-status", "volumes", "volume-meta",
		"teams", "team-defaults", "sources", "healthreports",
	}
}

// scopeFormerEntryNames are the names of a space or stack directory's entries
// before issue #1720 that are valid stack or cell names.
func scopeFormerEntryNames() []string {
	return []string{"secrets", "blueprints", "configs", "config-status", "volumes", "volume-meta"}
}

// cellFormerEntryNames are the names of a cell directory's entries before
// issue #1720 that are valid container names.
func cellFormerEntryNames() []string {
	return []string{"secrets", "etc-hosts", "etc-hostname"}
}

func newScopeEntryTestExec(t *testing.T) *Exec {
	t.Helper()
	r := newDeleteCellTestExec(t, noTaskHost(ctrtest.FakeClient{}))
	r.cniConf = &cni.Conf{
		CniConfigDir: t.TempDir(),
		CniCacheDir:  t.TempDir(),
		CniBinDir:    t.TempDir(),
	}
	r.subnetAllocator = cni.NewDefaultSubnetAllocator(r.opts.RunPath)
	return r
}

// seedScopeResources stores one Secret, CellBlueprint, CellConfig and Volume
// bound to the scope (realm, space, stack) and, at the realm, one Team and
// Source.
func seedScopeResources(t *testing.T, r *Exec, realm, space, stack string) {
	t.Helper()
	if _, err := r.WriteSecret(intmodel.Secret{
		Metadata: intmodel.SecretMetadata{Name: "tok", Realm: realm, Space: space, Stack: stack},
		Spec:     intmodel.SecretSpec{Data: "x"},
	}); err != nil {
		t.Fatalf("WriteSecret: %v", err)
	}
	seedBlueprint(t, r, "bp", realm, space, stack)
	seedConfig(t, r, "cfg", realm, space, stack)
	if _, err := r.WriteVolume(intmodel.Volume{
		Metadata: intmodel.VolumeMetadata{Name: "vol", Realm: realm, Space: space, Stack: stack},
	}); err != nil {
		t.Fatalf("WriteVolume: %v", err)
	}
	if space != "" {
		return
	}
	if _, err := r.WriteTeam(testTeam(realm, "crew", "kind: Team\n")); err != nil {
		t.Fatalf("WriteTeam: %v", err)
	}
	if _, err := r.WriteSource(testSource(realm, "src", "kind: Source\n")); err != nil {
		t.Fatalf("WriteSource: %v", err)
	}
}

// scopeResources lists the resources bound exactly to the scope (realm, space,
// stack), as "kind/name".
func scopeResources(t *testing.T, r *Exec, realm, space, stack string) []string {
	t.Helper()
	var out []string
	secrets, err := r.ListSecrets(realm, space, stack, "")
	if err != nil {
		t.Fatalf("ListSecrets: %v", err)
	}
	for _, s := range secrets {
		if s.Metadata.Space == space && s.Metadata.Stack == stack && s.Metadata.Cell == "" {
			out = append(out, "secret/"+s.Metadata.Name)
		}
	}
	blueprints, err := r.ListBlueprints(realm, space, stack)
	if err != nil {
		t.Fatalf("ListBlueprints: %v", err)
	}
	for _, b := range blueprints {
		if b.Metadata.Space == space && b.Metadata.Stack == stack {
			out = append(out, "blueprint/"+b.Metadata.Name)
		}
	}
	configs, err := r.ListConfigs(realm, space, stack)
	if err != nil {
		t.Fatalf("ListConfigs: %v", err)
	}
	for _, c := range configs {
		if c.Metadata.Space == space && c.Metadata.Stack == stack {
			out = append(out, "config/"+c.Metadata.Name)
		}
	}
	volumes, err := r.ListVolumes(realm, space, stack)
	if err != nil {
		t.Fatalf("ListVolumes: %v", err)
	}
	for _, v := range volumes {
		if v.Metadata.Space == space && v.Metadata.Stack == stack {
			out = append(out, "volume/"+v.Metadata.Name)
		}
	}
	if space == "" {
		teams, teamErr := r.ListTeams(realm)
		if teamErr != nil {
			t.Fatalf("ListTeams: %v", teamErr)
		}
		for _, team := range teams {
			out = append(out, "team/"+team.Metadata.Name)
		}
		sources, srcErr := r.ListSources(realm)
		if srcErr != nil {
			t.Fatalf("ListSources: %v", srcErr)
		}
		for _, src := range sources {
			out = append(out, "source/"+src.Metadata.Name)
		}
	}
	sort.Strings(out)
	return out
}

func wantScopeResources(space string) []string {
	want := []string{"blueprint/bp", "config/cfg", "secret/tok", "volume/vol"}
	if space == "" {
		want = append(want, "source/src", "team/crew")
	}
	sort.Strings(want)
	return want
}

// assertScopeResources checks the resources of the scope (alpha, space, stack).
func assertScopeResources(t *testing.T, r *Exec, when, space, stack string) {
	t.Helper()
	const realm = "alpha"
	got := scopeResources(t, r, realm, space, stack)
	if want := wantScopeResources(space); !slices.Equal(got, want) {
		t.Errorf("%s: resources of %s/%s/%s = %v, want %v", when, realm, space, stack, got, want)
	}
	secretsDir := fs.SecretsDir(r.opts.RunPath, realm, space, stack, "")
	info, err := os.Stat(secretsDir)
	if err != nil {
		t.Fatalf("%s: stat %s: %v", when, secretsDir, err)
	}
	if perm := info.Mode() & (os.ModePerm | os.ModeSetgid); perm != secretsDirMode {
		t.Errorf("%s: %s mode = %v, want %v", when, secretsDir, perm, secretsDirMode)
	}
}

// TestScopeEntryNames_SpaceNamedAfterRealmEntry: a space named after one of a
// realm directory's former entries is created, got and listed beside the
// realm's own resources, and deleting or purging it leaves them intact.
func TestScopeEntryNames_SpaceNamedAfterRealmEntry(t *testing.T) {
	for _, name := range realmFormerEntryNames() {
		for _, purge := range []bool{false, true} {
			t.Run(name+map[bool]string{false: "/delete", true: "/purge"}[purge], func(t *testing.T) {
				r := newScopeEntryTestExec(t)
				seedDeleteCellRealm(t, r, "alpha")
				seedScopeResources(t, r, "alpha", "", "")

				space := intmodel.Space{
					Metadata: intmodel.SpaceMetadata{Name: name},
					Spec:     intmodel.SpaceSpec{RealmName: "alpha"},
				}
				if _, err := r.CreateSpace(space); err != nil {
					t.Fatalf("CreateSpace(%q): %v", name, err)
				}
				if _, err := r.GetSpace(space); err != nil {
					t.Fatalf("GetSpace(%q): %v", name, err)
				}
				spaces, err := r.ListSpaces("alpha")
				if err != nil {
					t.Fatalf("ListSpaces: %v", err)
				}
				if len(spaces) != 1 || spaces[0].Metadata.Name != name {
					t.Fatalf("ListSpaces = %v, want only %q", spaces, name)
				}
				assertScopeResources(t, r, "after create", "", "")

				if purge {
					err = r.PurgeSpace(space)
				} else {
					err = r.DeleteSpace(space)
				}
				if err != nil {
					t.Fatalf("remove space %q: %v", name, err)
				}
				assertScopeResources(t, r, "after remove", "", "")
				if _, statErr := os.Stat(fs.SpaceMetadataDir(r.opts.RunPath, "alpha", name)); !os.IsNotExist(statErr) {
					t.Errorf("space dir survived its removal: %v", statErr)
				}
			})
		}
	}
}

// TestScopeEntryNames_StackNamedAfterSpaceEntry: a stack named after one of a
// space directory's former entries coexists with the space's resources, and
// deleting or purging it leaves them intact.
func TestScopeEntryNames_StackNamedAfterSpaceEntry(t *testing.T) {
	for _, name := range scopeFormerEntryNames() {
		for _, purge := range []bool{false, true} {
			t.Run(name+map[bool]string{false: "/delete", true: "/purge"}[purge], func(t *testing.T) {
				r := newScopeEntryTestExec(t)
				seedDeleteCellRealm(t, r, "alpha")
				if _, err := r.CreateSpace(intmodel.Space{
					Metadata: intmodel.SpaceMetadata{Name: "sp"},
					Spec:     intmodel.SpaceSpec{RealmName: "alpha"},
				}); err != nil {
					t.Fatalf("CreateSpace: %v", err)
				}
				seedScopeResources(t, r, "alpha", "sp", "")

				stack := intmodel.Stack{
					Metadata: intmodel.StackMetadata{Name: name},
					Spec:     intmodel.StackSpec{RealmName: "alpha", SpaceName: "sp"},
				}
				if _, err := r.CreateStack(stack); err != nil {
					t.Fatalf("CreateStack(%q): %v", name, err)
				}
				if _, err := r.GetStack(stack); err != nil {
					t.Fatalf("GetStack(%q): %v", name, err)
				}
				stacks, err := r.ListStacks("alpha", "sp")
				if err != nil {
					t.Fatalf("ListStacks: %v", err)
				}
				if len(stacks) != 1 || stacks[0].Metadata.Name != name {
					t.Fatalf("ListStacks = %v, want only %q", stacks, name)
				}
				assertScopeResources(t, r, "after create", "sp", "")

				if purge {
					err = r.PurgeStack(stack)
				} else {
					err = r.DeleteStack(stack)
				}
				if err != nil {
					t.Fatalf("remove stack %q: %v", name, err)
				}
				assertScopeResources(t, r, "after remove", "sp", "")
			})
		}
	}
}

// TestScopeEntryNames_CellNamedAfterStackEntry: a cell named after one of a
// stack directory's former entries coexists with the stack's resources, and
// deleting or purging it leaves them intact.
func TestScopeEntryNames_CellNamedAfterStackEntry(t *testing.T) {
	for _, name := range scopeFormerEntryNames() {
		for _, purge := range []bool{false, true} {
			t.Run(name+map[bool]string{false: "/delete", true: "/purge"}[purge], func(t *testing.T) {
				r := newScopeEntryTestExec(t)
				seedDeleteCellRealm(t, r, "alpha")
				seedPreflightSpace(t, r, "alpha", "sp")
				seedDeleteStackStack(t, r, "alpha", "sp", "st")
				seedScopeResources(t, r, "alpha", "sp", "st")
				seedDeleteCellCell(t, r, "alpha", "sp", "st", name)
				writePurgeCellConflist(t, r, "alpha", "sp")

				cell := loadPurgeCell(t, r, "alpha", "sp", "st", name)
				cells, err := r.ListCells("alpha", "sp", "st")
				if err != nil {
					t.Fatalf("ListCells: %v", err)
				}
				if len(cells) != 1 || cells[0].Metadata.Name != name {
					t.Fatalf("ListCells = %v, want only %q", cells, name)
				}
				assertScopeResources(t, r, "after create", "sp", "st")

				if purge {
					_, err = r.PurgeCell(cell)
				} else {
					err = r.DeleteCell(cell)
				}
				if err != nil {
					t.Fatalf("remove cell %q: %v", name, err)
				}
				assertScopeResources(t, r, "after remove", "sp", "st")
				if residue, scanErr := scanStackDirCellResidue(
					fs.StackMetadataDir(r.opts.RunPath, "alpha", "sp", "st"),
				); scanErr != nil || len(residue) != 0 {
					t.Errorf("stack residue after removing cell %q = %v, %v", name, residue, scanErr)
				}
			})
		}
	}
}

// TestScopeEntryNames_ContainerNamedAfterCellEntry: a container named after
// one of a cell directory's former entries has a directory of its own, apart
// from the cell's secrets, hosts and hostname files, and a file in it is
// never read as a cell-scoped secret.
func TestScopeEntryNames_ContainerNamedAfterCellEntry(t *testing.T) {
	r := newScopeEntryTestExec(t)
	run := r.opts.RunPath
	seedDeleteCellRealm(t, r, "alpha")
	seedDeleteCellCell(t, r, "alpha", "sp", "st", "c")
	if _, err := r.WriteSecret(intmodel.Secret{
		Metadata: intmodel.SecretMetadata{Name: "tok", Realm: "alpha", Space: "sp", Stack: "st", Cell: "c"},
		Spec:     intmodel.SecretSpec{Data: "x"},
	}); err != nil {
		t.Fatalf("WriteSecret: %v", err)
	}
	owned := []string{
		fs.CellMetadataPath(run, "alpha", "sp", "st", "c"),
		fs.SecretsDir(run, "alpha", "sp", "st", "c"),
		fs.CellEtcHostsPath(run, "alpha", "sp", "st", "c"),
		fs.CellEtcHostnamePath(run, "alpha", "sp", "st", "c"),
		fs.CellEtcResolvConfPath(run, "alpha", "sp", "st", "c"),
	}
	for _, name := range cellFormerEntryNames() {
		dir := fs.ContainerMetadataDir(run, "alpha", "sp", "st", "c", name)
		if slices.Contains(owned, dir) {
			t.Fatalf("container %q shares %s with the cell", name, dir)
		}
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		log := fs.ContainerLogPath(run, "alpha", "sp", "st", "c", name)
		if err := os.WriteFile(log, []byte("out"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	secrets, err := r.ListSecrets("alpha", "sp", "st", "c")
	if err != nil {
		t.Fatalf("ListSecrets: %v", err)
	}
	if len(secrets) != 1 || secrets[0].Metadata.Name != "tok" {
		t.Errorf("cell secrets = %+v, want only tok", secrets)
	}
}
