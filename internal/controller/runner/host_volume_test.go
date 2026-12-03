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

//nolint:testpackage // tests the unexported host Volume paths against a temp RunPath
package runner

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eminwux/kukeon/internal/ctr"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	metafs "github.com/eminwux/kukeon/internal/util/fs"
)

// hostFolder is a host login folder with one file, outside any run path.
type hostFolder struct {
	dir  string
	file string
	mode os.FileMode
	uid  int
	gid  int
}

func newHostFolder(t *testing.T) hostFolder {
	t.Helper()
	dir := filepath.Join(t.TempDir(), ".agent")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "auth.json")
	if err := os.WriteFile(file, []byte(`{"login":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	st := statSys(t, dir)
	return hostFolder{dir: dir, file: file, mode: 0o700, uid: int(st.Uid), gid: int(st.Gid)}
}

// assertUntouched fails when the host folder, its mode, owner or content
// changed.
func (h hostFolder) assertUntouched(t *testing.T) {
	t.Helper()
	info, err := os.Stat(h.dir)
	if err != nil {
		t.Fatalf("host folder gone: %v", err)
	}
	if info.Mode().Perm() != h.mode {
		t.Errorf("host folder mode = %o, want %o", info.Mode().Perm(), h.mode)
	}
	st := statSys(t, h.dir)
	if int(st.Uid) != h.uid || int(st.Gid) != h.gid {
		t.Errorf("host folder owner = %d:%d, want %d:%d", st.Uid, st.Gid, h.uid, h.gid)
	}
	data, err := os.ReadFile(h.file)
	if err != nil || string(data) != `{"login":"x"}` {
		t.Errorf("host login file changed: %q, %v", data, err)
	}
}

func hostVolume(md intmodel.VolumeMetadata, dir string) intmodel.Volume {
	return intmodel.Volume{Metadata: md, Spec: intmodel.VolumeSpec{
		ReclaimPolicy: intmodel.ReclaimRetain, Connector: "agent", Method: "manual",
		LoginMarker: "auth.json", HostPath: dir, HostUID: 1000,
	}}
}

// assertNoPathInto fails when anything under runPath is, or links to, the
// host folder: removing the run path must not reach it.
func assertNoPathInto(t *testing.T, runPath, hostDir string) {
	t.Helper()
	err := filepath.WalkDir(runPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			t.Errorf("run path holds a symlink %s", path)
		}
		if same, _ := sameFile(path, hostDir); same {
			t.Errorf("run path entry %s is the host folder", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func sameFile(a, b string) (bool, error) {
	ai, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	bi, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	return os.SameFile(ai, bi), nil
}

// TestHostVolume_Lifecycle pins the storage of a host Volume (issue #1877):
// write stores the manifest and creates no directory under the run path; get
// and list return the host path; a second write reports no change; delete
// removes the manifest only. The host folder is never created, chmodded,
// chowned or removed.
func TestHostVolume_Lifecycle(t *testing.T) {
	runPath := t.TempDir()
	r := newMetadataTestExec(t, runPath, time.Now())
	host := newHostFolder(t)
	md := intmodel.VolumeMetadata{Name: "host-agent", Realm: "default"}

	created, err := r.WriteVolume(hostVolume(md, host.dir))
	if err != nil || !created {
		t.Fatalf("WriteVolume = %v, %v; want created", created, err)
	}
	if _, statErr := os.Lstat(metafs.VolumePath(runPath, "default", "", "", "host-agent")); !errors.Is(
		statErr, os.ErrNotExist) {
		t.Errorf("a host Volume made a directory under the run path: %v", statErr)
	}
	host.assertUntouched(t)

	got, err := r.GetVolume(intmodel.Volume{Metadata: md})
	if err != nil {
		t.Fatalf("GetVolume: %v", err)
	}
	if got.Spec.HostPath != host.dir || got.Spec.HostUID != 1000 || got.Spec.Connector != "agent" ||
		got.Spec.ReclaimPolicy != intmodel.ReclaimRetain {
		t.Errorf("GetVolume spec = %+v", got.Spec)
	}

	list, err := r.ListVolumes("default", "", "")
	if err != nil {
		t.Fatalf("ListVolumes: %v", err)
	}
	if len(list) != 1 || list[0].Spec.HostPath != host.dir || list[0].Status.Login != nil {
		t.Errorf("ListVolumes = %+v, want the host Volume with no daemon-read login", list)
	}

	again, err := r.WriteVolume(hostVolume(md, host.dir))
	if err != nil || again {
		t.Errorf("re-write = %v, %v; want unchanged", again, err)
	}

	if err = r.DeleteVolume(intmodel.Volume{Metadata: md}); err != nil {
		t.Fatalf("DeleteVolume: %v", err)
	}
	if _, err = r.GetVolume(intmodel.Volume{Metadata: md}); !errors.Is(err, errdefs.ErrVolumeNotFound) {
		t.Errorf("GetVolume after delete = %v, want ErrVolumeNotFound", err)
	}
	host.assertUntouched(t)
}

// TestHostVolume_MissingFolderIsNotCreated: a host Volume whose folder does
// not exist is stored as given; kukeon does not create the folder.
func TestHostVolume_MissingFolderIsNotCreated(t *testing.T) {
	runPath := t.TempDir()
	r := newMetadataTestExec(t, runPath, time.Now())
	missing := filepath.Join(t.TempDir(), "gone", ".agent")
	if _, err := r.WriteVolume(hostVolume(intmodel.VolumeMetadata{Name: "h", Realm: "default"}, missing)); err != nil {
		t.Fatalf("WriteVolume: %v", err)
	}
	if _, err := os.Lstat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("kukeon created the host folder: %v", err)
	}
}

// TestHostVolume_Refusals: a host path overlapping the run path, a standalone
// Volume turned into a host one, and a host Volume turned standalone are all
// refused.
func TestHostVolume_Refusals(t *testing.T) {
	runPath := t.TempDir()
	r := newMetadataTestExec(t, runPath, time.Now())
	host := newHostFolder(t)

	for _, p := range []string{runPath, filepath.Join(runPath, "x"), filepath.Dir(runPath)} {
		_, err := r.WriteVolume(hostVolume(intmodel.VolumeMetadata{Name: "h", Realm: "default"}, p))
		if !errors.Is(err, errdefs.ErrVolumeHostInvalid) {
			t.Errorf("host path %s: err = %v, want ErrVolumeHostInvalid", p, err)
		}
	}

	standalone := intmodel.VolumeMetadata{Name: "plain", Realm: "default"}
	if _, err := r.WriteVolume(intmodel.Volume{Metadata: standalone}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.WriteVolume(hostVolume(standalone, host.dir)); !errors.Is(err, errdefs.ErrVolumeHostImmutable) {
		t.Errorf("standalone → host: err = %v, want ErrVolumeHostImmutable", err)
	}

	hostMD := intmodel.VolumeMetadata{Name: "h", Realm: "default"}
	if _, err := r.WriteVolume(hostVolume(hostMD, host.dir)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.WriteVolume(intmodel.Volume{Metadata: hostMD}); !errors.Is(err, errdefs.ErrVolumeHostImmutable) {
		t.Errorf("host → standalone: err = %v, want ErrVolumeHostImmutable", err)
	}
	if _, err := os.Lstat(metafs.VolumePath(runPath, "default", "", "", "h")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("refused write made a directory: %v", err)
	}

	// A host Volume is always a manual login identity and Retain, whichever
	// caller built the spec.
	for name, mutate := range map[string]func(*intmodel.Volume){
		"another method": func(v *intmodel.Volume) { v.Spec.Method = "api-key" },
		"delete policy":  func(v *intmodel.Volume) { v.Spec.ReclaimPolicy = intmodel.ReclaimDelete },
		"no connector":   func(v *intmodel.Volume) { v.Spec.Connector = "" },
	} {
		v := hostVolume(hostMD, host.dir)
		mutate(&v)
		if _, err := r.WriteVolume(v); !errors.Is(err, errdefs.ErrVolumeHostInvalid) {
			t.Errorf("%s: err = %v, want ErrVolumeHostInvalid", name, err)
		}
	}
	if got, err := r.GetVolume(intmodel.Volume{Metadata: hostMD}); err != nil ||
		got.Spec.Method != "manual" || got.Spec.ReclaimPolicy != intmodel.ReclaimRetain {
		t.Errorf("stored host Volume after refused writes = %+v, %v", got.Spec, err)
	}
	host.assertUntouched(t)
}

// TestHostVolume_SurvivesEveryPurge pins that no purge level reaches the host
// folder (issue #1877): a cascade purge of the stack, space or realm keeps the
// retained manifest, and removing the whole run path — what uninstall and
// `kuke daemon reset --purge-system` do to their trees — leaves the folder as
// it was, because nothing under the run path points into it.
func TestHostVolume_SurvivesEveryPurge(t *testing.T) {
	cases := []struct {
		name  string
		md    intmodel.VolumeMetadata
		scope func(runPath string) (string, int)
	}{
		{
			name: "stack",
			md:   intmodel.VolumeMetadata{Name: "h", Realm: "r1", Space: "s1", Stack: "st1"},
			scope: func(runPath string) (string, int) {
				return metafs.StackMetadataDir(runPath, "r1", "s1", "st1"), metafs.StackDepth
			},
		},
		{
			name: "space",
			md:   intmodel.VolumeMetadata{Name: "h", Realm: "r1", Space: "s1"},
			scope: func(runPath string) (string, int) {
				return metafs.SpaceMetadataDir(runPath, "r1", "s1"), metafs.SpaceDepth
			},
		},
		{
			name: "realm",
			md:   intmodel.VolumeMetadata{Name: "h", Realm: "r1"},
			scope: func(runPath string) (string, int) {
				return metafs.RealmMetadataDir(runPath, "r1"), metafs.RealmDepth
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runPath := t.TempDir()
			r := newMetadataTestExec(t, runPath, time.Now())
			host := newHostFolder(t)
			if _, err := r.WriteVolume(hostVolume(tc.md, host.dir)); err != nil {
				t.Fatal(err)
			}
			assertNoPathInto(t, runPath, host.dir)

			dir, depth := tc.scope(runPath)
			if err := r.reclaimScopeMetadata(dir, depth); err != nil {
				t.Fatalf("reclaim: %v", err)
			}
			host.assertUntouched(t)
			got, err := r.GetVolume(intmodel.Volume{Metadata: tc.md})
			if err != nil || got.Spec.HostPath != host.dir {
				t.Errorf("retained host Volume after purge = %+v, %v", got, err)
			}

			if err = os.RemoveAll(runPath); err != nil {
				t.Fatal(err)
			}
			host.assertUntouched(t)
		})
	}
}

// TestCheckHostVolumeUID: a host Volume mounts only into a cell that runs as
// the folder's owner, never as root (issue #1877).
func TestCheckHostVolumeUID(t *testing.T) {
	hv := ctr.ResolvedVolume{Name: "host-agent", HostPath: "/home/u/.agent", Host: true, HostUID: 1000}
	if err := checkHostVolumeUID(hv, 1000); err != nil {
		t.Errorf("owner: %v", err)
	}
	for _, uid := range []int{0, 1001} {
		err := checkHostVolumeUID(hv, uid)
		if !errors.Is(err, errdefs.ErrVolumeHostUID) || !strings.Contains(err.Error(), "/home/u/.agent") {
			t.Errorf("uid %d: err = %v, want ErrVolumeHostUID naming the folder", uid, err)
		}
	}
}

// TestVolumePostCreateChown_HostVolume: the mounting cell's user ID is checked
// against the host folder's owner, for read-only mounts too, and the folder
// is never chowned.
func TestVolumePostCreateChown_HostVolume(t *testing.T) {
	cases := []struct {
		name     string
		uid      uint32
		readOnly bool
		wantErr  bool
	}{
		{name: "owner", uid: 1000},
		{name: "owner read-only", uid: 1000, readOnly: true},
		{name: "root", uid: 0, wantErr: true},
		{name: "root read-only", uid: 0, readOnly: true, wantErr: true},
		{name: "another user", uid: 1001, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runPath := t.TempDir()
			host := newHostFolder(t)
			seed := newMetadataTestExec(t, runPath, time.Now())
			if _, err := seed.WriteVolume(hostVolume(intmodel.VolumeMetadata{Name: "host-agent", Realm: "default"},
				host.dir)); err != nil {
				t.Fatal(err)
			}
			exec := newVolumeChownExec(runPath, 0, tc.uid)
			spec := intmodel.ContainerSpec{
				ID: "c1", RealmName: "default",
				Volumes: []intmodel.VolumeMount{{
					Kind: intmodel.VolumeKindVolume, Source: "host-agent", Target: "/home/u/.agent",
					ReadOnly: tc.readOnly,
				}},
			}
			err := exec.volumePostCreateChown("default.kukeon.io", spec)
			if tc.wantErr != (err != nil) {
				t.Fatalf("err = %v, want error %v", err, tc.wantErr)
			}
			if tc.wantErr && !errors.Is(err, errdefs.ErrVolumeHostUID) {
				t.Errorf("err = %v, want ErrVolumeHostUID", err)
			}
			host.assertUntouched(t)
		})
	}
}

// TestExplainHostMountError names the host Volume when a mount fails on its
// folder.
func TestExplainHostMountError(t *testing.T) {
	runPath := t.TempDir()
	host := newHostFolder(t)
	r := newMetadataTestExec(t, runPath, time.Now())
	if _, err := r.WriteVolume(hostVolume(intmodel.VolumeMetadata{Name: "host-agent", Realm: "default"},
		host.dir)); err != nil {
		t.Fatal(err)
	}
	r.opts.RunPath = runPath
	spec := intmodel.ContainerSpec{ID: "c1", RealmName: "default", Volumes: []intmodel.VolumeMount{{
		Kind: intmodel.VolumeKindVolume, Source: "host-agent", Target: "/x",
	}}}
	mountErr := errors.New("mount " + host.dir + ": no such file or directory")
	err := r.explainHostMountError(spec, mountErr)
	if !errors.Is(err, errdefs.ErrVolumeHostMissing) || !strings.Contains(err.Error(), "host-agent") {
		t.Errorf("err = %v, want ErrVolumeHostMissing naming the volume", err)
	}
	other := errors.New("some other failure")
	if got := r.explainHostMountError(spec, other); !errors.Is(got, other) ||
		errors.Is(got, errdefs.ErrVolumeHostMissing) {
		t.Errorf("unrelated error rewrapped: %v", got)
	}
}
