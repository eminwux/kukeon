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

package cellconfig

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

const containerdStore = "/var/lib/containerd"

// tmpfsBlueprint is envBlueprint with a tmpfs and a volume already on the
// work container, and a tmpfs on the sidecar.
func tmpfsBlueprint() v1beta1.CellBlueprintDoc {
	bp := envBlueprint()
	bp.Spec.Cell.Containers[0].Tmpfs = []v1beta1.ContainerTmpfsMount{{Path: "/sidecar-scratch", SizeBytes: 1 << 20}}
	bp.Spec.Cell.Containers[1].Tmpfs = []v1beta1.ContainerTmpfsMount{{Path: "/scratch", SizeBytes: 1 << 20}}
	bp.Spec.Cell.Containers[1].Volumes = []v1beta1.VolumeMount{{Source: "/host", Target: "/data"}}
	return bp
}

func container(t *testing.T, doc v1beta1.CellDoc, id string) v1beta1.ContainerSpec {
	t.Helper()
	for _, c := range doc.Spec.Containers {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no container %q", id)
	return v1beta1.ContainerSpec{}
}

// spec.tmpfs reaches the attachable container only, after the blueprint's
// own tmpfs mounts (#1717).
func TestConfigTmpfsTarget(t *testing.T) {
	cfg := envConfig()
	cfg.Spec.Tmpfs = []v1beta1.ContainerTmpfsMount{{Path: containerdStore, SizeBytes: 8 << 30}}
	doc, err := MaterializeWithName(cfg, tmpfsBlueprint(), "cell")
	if err != nil {
		t.Fatal(err)
	}
	want := []v1beta1.ContainerTmpfsMount{
		{Path: "/scratch", SizeBytes: 1 << 20},
		{Path: containerdStore, SizeBytes: 8589934592},
	}
	if got := container(t, doc, "work").Tmpfs; !reflect.DeepEqual(got, want) {
		t.Fatalf("work tmpfs = %+v, want %+v", got, want)
	}
	sidecar := []v1beta1.ContainerTmpfsMount{{Path: "/sidecar-scratch", SizeBytes: 1 << 20}}
	if got := container(t, doc, "sidecar").Tmpfs; !reflect.DeepEqual(got, sidecar) {
		t.Fatalf("sidecar tmpfs = %+v, want %+v", got, sidecar)
	}
}

// A Config without spec.tmpfs materializes exactly as before (#1717), so no
// existing cell sees a different spec.
func TestConfigWithoutTmpfsUnchanged(t *testing.T) {
	cfg := envConfig()
	before, err := MaterializeWithName(cfg, tmpfsBlueprint(), "cell")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Spec.Tmpfs = []v1beta1.ContainerTmpfsMount{}
	after, err := MaterializeWithName(cfg, tmpfsBlueprint(), "cell")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("empty spec.tmpfs changed the cell:\n%+v\n%+v", before, after)
	}
	bp := envBlueprint()
	plain, err := MaterializeWithName(envConfig(), bp, "cell")
	if err != nil {
		t.Fatal(err)
	}
	if got := container(t, plain, "work").Tmpfs; got != nil {
		t.Fatalf("work tmpfs = %+v, want nil", got)
	}
}

func TestValidateTmpfs(t *testing.T) {
	cases := map[string]struct {
		mounts []v1beta1.ContainerTmpfsMount
		path   string
	}{
		"relative": {
			[]v1beta1.ContainerTmpfsMount{{Path: "var/lib/containerd", SizeBytes: 1}}, "var/lib/containerd",
		},
		"unclean": {
			[]v1beta1.ContainerTmpfsMount{{Path: "/var/lib/../lib", SizeBytes: 1}}, "/var/lib/../lib",
		},
		"root":          {[]v1beta1.ContainerTmpfsMount{{Path: "/", SizeBytes: 1}}, `"/"`},
		"missing size":  {[]v1beta1.ContainerTmpfsMount{{Path: containerdStore}}, containerdStore},
		"negative size": {[]v1beta1.ContainerTmpfsMount{{Path: containerdStore, SizeBytes: -1}}, containerdStore},
		"options": {
			[]v1beta1.ContainerTmpfsMount{{Path: containerdStore, SizeBytes: 1, Options: []string{"noexec"}}},
			containerdStore,
		},
		"duplicate": {
			[]v1beta1.ContainerTmpfsMount{{Path: containerdStore, SizeBytes: 1}, {Path: containerdStore, SizeBytes: 2}},
			containerdStore,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := ValidateTmpfs(tc.mounts)
			if !errors.Is(err, errdefs.ErrConfigTmpfs) {
				t.Fatalf("err = %v, want ErrConfigTmpfs", err)
			}
			if !strings.Contains(err.Error(), tc.path) {
				t.Fatalf("err = %v, want it to name %s", err, tc.path)
			}
		})
	}
	if err := ValidateTmpfs([]v1beta1.ContainerTmpfsMount{{Path: containerdStore, SizeBytes: 1}}); err != nil {
		t.Fatal(err)
	}
}

// A path the attachable container already mounts, as a tmpfs or a volume, is
// refused, both against the blueprint and when a cell is materialized. A path
// only another container mounts is not.
func TestConfigTmpfsClash(t *testing.T) {
	for _, p := range []string{"/scratch", "/data", "/data/"} {
		mounts := []v1beta1.ContainerTmpfsMount{{Path: p, SizeBytes: 1}}
		err := CheckTmpfsAgainstBlueprint(mounts, tmpfsBlueprint())
		if !errors.Is(err, errdefs.ErrConfigTmpfs) || !strings.Contains(err.Error(), p) {
			t.Fatalf("blueprint check of %s: err = %v", p, err)
		}
	}
	cfg := envConfig()
	cfg.Spec.Tmpfs = []v1beta1.ContainerTmpfsMount{{Path: "/scratch", SizeBytes: 1}}
	_, err := MaterializeWithName(cfg, tmpfsBlueprint(), "cell")
	if !errors.Is(err, errdefs.ErrConfigTmpfs) || !strings.Contains(err.Error(), "/scratch") {
		t.Fatalf("materialize: err = %v", err)
	}
	free := []v1beta1.ContainerTmpfsMount{{Path: "/sidecar-scratch", SizeBytes: 1}}
	if err = CheckTmpfsAgainstBlueprint(free, tmpfsBlueprint()); err != nil {
		t.Fatalf("a path only the sidecar mounts: %v", err)
	}
	if err = CheckTmpfsAgainstBlueprint(nil, v1beta1.CellBlueprintDoc{}); err != nil {
		t.Fatalf("no tmpfs: %v", err)
	}
}

// A blueprint with no attachable container has nowhere to mount spec.tmpfs.
func TestConfigTmpfsNoAttachable(t *testing.T) {
	bp := envBlueprint()
	bp.Spec.Cell.Tty = nil
	bp.Spec.Cell.Containers[1].Attachable = false
	mounts := []v1beta1.ContainerTmpfsMount{{Path: containerdStore, SizeBytes: 1}}
	if err := CheckTmpfsAgainstBlueprint(mounts, bp); !errors.Is(err, errdefs.ErrConfigTmpfs) {
		t.Fatalf("err = %v, want ErrConfigTmpfs", err)
	}
	cfg := envConfig()
	cfg.Spec.Tmpfs = mounts
	if _, err := MaterializeWithName(cfg, bp, "cell"); !errors.Is(err, errdefs.ErrConfigTmpfs) {
		t.Fatalf("materialize: err = %v, want ErrConfigTmpfs", err)
	}
}
