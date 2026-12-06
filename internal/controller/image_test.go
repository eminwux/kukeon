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

package controller_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eminwux/kukeon/internal/consts"
	"github.com/eminwux/kukeon/internal/controller"
	"github.com/eminwux/kukeon/internal/controller/runner/runnertest"
	"github.com/eminwux/kukeon/internal/ctr"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
)

func TestListImages_Success(t *testing.T) {
	wantNS := consts.RealmNamespace("default")
	created := time.Date(2026, 4, 29, 12, 0, 0, 0, time.UTC)

	var gotNS string
	mock := newFakeRunner(runnertest.Fake{
		GetRealmFn: func(_ intmodel.Realm) (intmodel.Realm, error) {
			return buildTestRealm("default", wantNS), nil
		},
		ListImagesFn: func(ns string) ([]ctr.ImageInfo, error) {
			gotNS = ns
			return []ctr.ImageInfo{
				{Name: "docker.io/library/alpine:3.20", Size: 4_500_000, CreatedAt: created, Digest: "sha256:abc"},
			}, nil
		},
	})

	ctrl := setupTestController(t, mock)
	res, err := ctrl.ListImages("default")
	if err != nil {
		t.Fatalf("ListImages returned error: %v", err)
	}
	if gotNS != wantNS {
		t.Errorf("runner saw namespace %q, want %q", gotNS, wantNS)
	}
	if res.Realm != "default" {
		t.Errorf("Realm = %q, want default", res.Realm)
	}
	if len(res.Images) != 1 || res.Images[0].Name != "docker.io/library/alpine:3.20" {
		t.Errorf("unexpected images: %+v", res.Images)
	}
	if res.Images[0].CreatedAt != created {
		t.Errorf("CreatedAt = %v, want %v", res.Images[0].CreatedAt, created)
	}
}

func TestListImages_RealmNotFound(t *testing.T) {
	mock := newFakeRunner(runnertest.Fake{
		GetRealmFn: func(_ intmodel.Realm) (intmodel.Realm, error) {
			return intmodel.Realm{}, errdefs.ErrRealmNotFound
		},
	})
	ctrl := setupTestController(t, mock)
	_, err := ctrl.ListImages("ghost")
	if !errors.Is(err, errdefs.ErrRealmNotFound) {
		t.Fatalf("expected ErrRealmNotFound, got %v", err)
	}
	if !strings.Contains(err.Error(), "ghost") {
		t.Errorf("error should name the missing realm; got %q", err.Error())
	}
}

func TestListImages_EmptyRealm(t *testing.T) {
	mock := newFakeRunner(runnertest.Fake{})
	ctrl := setupTestController(t, mock)
	_, err := ctrl.ListImages("   ")
	if !errors.Is(err, errdefs.ErrRealmNameRequired) {
		t.Fatalf("expected ErrRealmNameRequired, got %v", err)
	}
}

func TestListImages_RunnerErrorIsWrapped(t *testing.T) {
	mock := newFakeRunner(runnertest.Fake{
		GetRealmFn: func(_ intmodel.Realm) (intmodel.Realm, error) {
			return buildTestRealm("default", ""), nil
		},
		ListImagesFn: func(string) ([]ctr.ImageInfo, error) {
			return nil, errors.New("containerd unreachable")
		},
	})
	ctrl := setupTestController(t, mock)
	_, err := ctrl.ListImages("default")
	if !errors.Is(err, errdefs.ErrListImages) {
		t.Fatalf("expected ErrListImages wrapper, got %v", err)
	}
	if !strings.Contains(err.Error(), "containerd unreachable") {
		t.Errorf("inner error should be preserved; got %q", err.Error())
	}
}

func TestGetImage_Success(t *testing.T) {
	wantNS := consts.RealmNamespace("default")

	var gotNS, gotRef string
	mock := newFakeRunner(runnertest.Fake{
		GetRealmFn: func(_ intmodel.Realm) (intmodel.Realm, error) {
			return buildTestRealm("default", wantNS), nil
		},
		GetImageFn: func(ns, ref string) (ctr.ImageInfo, error) {
			gotNS = ns
			gotRef = ref
			return ctr.ImageInfo{Name: ref, Size: 1234, Digest: "sha256:abc"}, nil
		},
	})

	ctrl := setupTestController(t, mock)
	res, err := ctrl.GetImage("default", "docker.io/library/alpine:3.20")
	if err != nil {
		t.Fatalf("GetImage returned error: %v", err)
	}
	if gotNS != wantNS {
		t.Errorf("runner saw namespace %q, want %q", gotNS, wantNS)
	}
	if gotRef != "docker.io/library/alpine:3.20" {
		t.Errorf("runner saw ref %q, want docker.io/library/alpine:3.20", gotRef)
	}
	if res.Image.Name != "docker.io/library/alpine:3.20" {
		t.Errorf("Image.Name = %q, want docker.io/library/alpine:3.20", res.Image.Name)
	}
}

func TestGetImage_NotFoundIsPassedThrough(t *testing.T) {
	mock := newFakeRunner(runnertest.Fake{
		GetRealmFn: func(_ intmodel.Realm) (intmodel.Realm, error) {
			return buildTestRealm("default", ""), nil
		},
		GetImageFn: func(string, string) (ctr.ImageInfo, error) {
			return ctr.ImageInfo{}, errdefs.ErrImageNotFound
		},
	})
	ctrl := setupTestController(t, mock)
	_, err := ctrl.GetImage("default", "docker.io/library/missing:1")
	if !errors.Is(err, errdefs.ErrImageNotFound) {
		t.Fatalf("expected ErrImageNotFound, got %v", err)
	}
}

func TestGetImage_RealmNotFound(t *testing.T) {
	mock := newFakeRunner(runnertest.Fake{
		GetRealmFn: func(_ intmodel.Realm) (intmodel.Realm, error) {
			return intmodel.Realm{}, errdefs.ErrRealmNotFound
		},
	})
	ctrl := setupTestController(t, mock)
	_, err := ctrl.GetImage("ghost", "alpine")
	if !errors.Is(err, errdefs.ErrRealmNotFound) {
		t.Fatalf("expected ErrRealmNotFound, got %v", err)
	}
}

func TestGetImage_EmptyRealm(t *testing.T) {
	mock := newFakeRunner(runnertest.Fake{})
	ctrl := setupTestController(t, mock)
	_, err := ctrl.GetImage("   ", "alpine")
	if !errors.Is(err, errdefs.ErrRealmNameRequired) {
		t.Fatalf("expected ErrRealmNameRequired, got %v", err)
	}
}

func TestGetImage_EmptyRefIsNotFound(t *testing.T) {
	mock := newFakeRunner(runnertest.Fake{})
	ctrl := setupTestController(t, mock)
	_, err := ctrl.GetImage("default", "  ")
	if !errors.Is(err, errdefs.ErrImageNotFound) {
		t.Fatalf("expected ErrImageNotFound, got %v", err)
	}
}

func TestGetImage_RunnerErrorIsWrapped(t *testing.T) {
	mock := newFakeRunner(runnertest.Fake{
		GetRealmFn: func(_ intmodel.Realm) (intmodel.Realm, error) {
			return buildTestRealm("default", ""), nil
		},
		GetImageFn: func(string, string) (ctr.ImageInfo, error) {
			return ctr.ImageInfo{}, errors.New("containerd unreachable")
		},
	})
	ctrl := setupTestController(t, mock)
	_, err := ctrl.GetImage("default", "alpine")
	if !errors.Is(err, errdefs.ErrGetImage) {
		t.Fatalf("expected ErrGetImage wrapper, got %v", err)
	}
	if !strings.Contains(err.Error(), "containerd unreachable") {
		t.Errorf("inner error should be preserved; got %q", err.Error())
	}
}

func TestDeleteImage_Success(t *testing.T) {
	wantNS := consts.RealmNamespace("default")

	var gotNS, gotRef string
	mock := newFakeRunner(runnertest.Fake{
		GetRealmFn: func(_ intmodel.Realm) (intmodel.Realm, error) {
			return buildTestRealm("default", wantNS), nil
		},
		DeleteImageFn: func(ns, ref string) error {
			gotNS = ns
			gotRef = ref
			return nil
		},
	})

	ctrl := setupTestController(t, mock)
	res, err := ctrl.DeleteImage("default", "docker.io/library/alpine:3.20")
	if err != nil {
		t.Fatalf("DeleteImage returned error: %v", err)
	}
	if gotNS != wantNS {
		t.Errorf("runner saw namespace %q, want %q", gotNS, wantNS)
	}
	if gotRef != "docker.io/library/alpine:3.20" {
		t.Errorf("runner saw ref %q, want docker.io/library/alpine:3.20", gotRef)
	}
	if res.Realm != "default" {
		t.Errorf("Realm = %q, want default", res.Realm)
	}
	if res.Namespace != wantNS {
		t.Errorf("Namespace = %q, want %q", res.Namespace, wantNS)
	}
	if res.Ref != "docker.io/library/alpine:3.20" {
		t.Errorf("Ref = %q, want docker.io/library/alpine:3.20", res.Ref)
	}
}

func TestDeleteImage_NotFoundIsPassedThrough(t *testing.T) {
	mock := newFakeRunner(runnertest.Fake{
		GetRealmFn: func(_ intmodel.Realm) (intmodel.Realm, error) {
			return buildTestRealm("default", ""), nil
		},
		DeleteImageFn: func(string, string) error {
			return errdefs.ErrImageNotFound
		},
	})
	ctrl := setupTestController(t, mock)
	_, err := ctrl.DeleteImage("default", "docker.io/library/missing:1")
	if !errors.Is(err, errdefs.ErrImageNotFound) {
		t.Fatalf("expected ErrImageNotFound, got %v", err)
	}
}

func TestDeleteImage_RealmNotFound(t *testing.T) {
	mock := newFakeRunner(runnertest.Fake{
		GetRealmFn: func(_ intmodel.Realm) (intmodel.Realm, error) {
			return intmodel.Realm{}, errdefs.ErrRealmNotFound
		},
	})
	ctrl := setupTestController(t, mock)
	_, err := ctrl.DeleteImage("ghost", "alpine")
	if !errors.Is(err, errdefs.ErrRealmNotFound) {
		t.Fatalf("expected ErrRealmNotFound, got %v", err)
	}
	if !strings.Contains(err.Error(), "ghost") {
		t.Errorf("error should name the missing realm; got %q", err.Error())
	}
}

func TestDeleteImage_EmptyRealm(t *testing.T) {
	mock := newFakeRunner(runnertest.Fake{})
	ctrl := setupTestController(t, mock)
	_, err := ctrl.DeleteImage("   ", "alpine")
	if !errors.Is(err, errdefs.ErrRealmNameRequired) {
		t.Fatalf("expected ErrRealmNameRequired, got %v", err)
	}
}

func TestDeleteImage_EmptyRefIsNotFound(t *testing.T) {
	mock := newFakeRunner(runnertest.Fake{})
	ctrl := setupTestController(t, mock)
	_, err := ctrl.DeleteImage("default", "  ")
	if !errors.Is(err, errdefs.ErrImageNotFound) {
		t.Fatalf("expected ErrImageNotFound, got %v", err)
	}
}

func TestDeleteImage_RunnerErrorIsWrapped(t *testing.T) {
	mock := newFakeRunner(runnertest.Fake{
		GetRealmFn: func(_ intmodel.Realm) (intmodel.Realm, error) {
			return buildTestRealm("default", ""), nil
		},
		DeleteImageFn: func(string, string) error {
			return errors.New("containerd unreachable")
		},
	})
	ctrl := setupTestController(t, mock)
	_, err := ctrl.DeleteImage("default", "alpine")
	if !errors.Is(err, errdefs.ErrDeleteImage) {
		t.Fatalf("expected ErrDeleteImage wrapper, got %v", err)
	}
	if !strings.Contains(err.Error(), "containerd unreachable") {
		t.Errorf("inner error should be preserved; got %q", err.Error())
	}
}

func TestPruneImages_Success(t *testing.T) {
	wantNS := consts.RealmNamespace("kuke-system")

	var gotNS string
	mock := newFakeRunner(runnertest.Fake{
		GetRealmFn: func(_ intmodel.Realm) (intmodel.Realm, error) {
			return buildTestRealm("kuke-system", wantNS), nil
		},
		PruneImagesFn: func(ns string) (ctr.PruneResult, error) {
			gotNS = ns
			return ctr.PruneResult{LeasesDeleted: 264, LeasesRetained: 2}, nil
		},
	})

	ctrl := setupTestController(t, mock)
	res, err := ctrl.PruneImages("kuke-system")
	if err != nil {
		t.Fatalf("PruneImages returned error: %v", err)
	}
	if gotNS != wantNS {
		t.Errorf("runner saw namespace %q, want %q", gotNS, wantNS)
	}
	if res.Realm != "kuke-system" {
		t.Errorf("Realm = %q, want kuke-system", res.Realm)
	}
	if res.Namespace != wantNS {
		t.Errorf("Namespace = %q, want %q", res.Namespace, wantNS)
	}
	if res.LeasesDeleted != 264 {
		t.Errorf("LeasesDeleted = %d, want 264", res.LeasesDeleted)
	}
	if res.LeasesRetained != 2 {
		t.Errorf("LeasesRetained = %d, want 2", res.LeasesRetained)
	}
}

// TestPruneImages_DropsBuildCache pins #1705: the leases the prune releases
// hold the snapshots kukebuild's cache.db points at, so the namespace's
// kukebuild state directory goes with them. Kept, the next `kuke build` into
// the realm picks a cached parent whose snapshot is gone ("parent snapshot
// ... does not exist"). Other namespaces' caches are left alone.
func TestPruneImages_DropsBuildCache(t *testing.T) {
	ns := consts.RealmNamespace("kuke-system")
	other := consts.RealmNamespace("default")
	base := t.TempDir()
	for _, dir := range []string{ns, other} {
		if err := os.MkdirAll(filepath.Join(base, dir), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(base, dir, "cache.db"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mock := newFakeRunner(runnertest.Fake{
		GetRealmFn: func(_ intmodel.Realm) (intmodel.Realm, error) {
			return buildTestRealm("kuke-system", ns), nil
		},
		PruneImagesFn: func(string) (ctr.PruneResult, error) {
			return ctr.PruneResult{LeasesDeleted: 47}, nil
		},
	})
	ctrl := controller.NewControllerExecForTesting(
		t.Context(), setupTestLogger(t),
		controller.Options{RunPath: "/test/run/path", BuildCacheBaseDir: base},
		mock, testStore(mock),
	)

	res, err := ctrl.PruneImages("kuke-system")
	if err != nil {
		t.Fatalf("PruneImages: %v", err)
	}
	want := filepath.Join(base, ns)
	if res.BuildCache.Path != want || !res.BuildCache.Existed || !res.BuildCache.Removed {
		t.Errorf("BuildCache = %+v, want existed and removed at %s", res.BuildCache, want)
	}
	if _, statErr := os.Stat(want); !os.IsNotExist(statErr) {
		t.Errorf("build cache %s still present (stat err %v)", want, statErr)
	}
	if _, statErr := os.Stat(filepath.Join(base, other, "cache.db")); statErr != nil {
		t.Errorf("another namespace's build cache was touched: %v", statErr)
	}

	// Idempotent: a second prune finds no cache and reports nothing removed.
	res, err = ctrl.PruneImages("kuke-system")
	if err != nil {
		t.Fatalf("second PruneImages: %v", err)
	}
	if res.BuildCache.Existed || res.BuildCache.Removed {
		t.Errorf("second prune BuildCache = %+v, want nothing removed", res.BuildCache)
	}
}

// TestPruneImages_BuildCacheRemoveErrorKeepsCounts: a cache directory that
// cannot be removed fails the prune, but the result still carries the lease
// counts, since the leases are already released.
func TestPruneImages_BuildCacheRemoveErrorKeepsCounts(t *testing.T) {
	ns := consts.RealmNamespace("default")
	// A base that is a regular file makes the stat of <base>/<ns> fail
	// with ENOTDIR, which is not "does not exist".
	base := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(base, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	mock := newFakeRunner(runnertest.Fake{
		GetRealmFn: func(_ intmodel.Realm) (intmodel.Realm, error) {
			return buildTestRealm("default", ns), nil
		},
		PruneImagesFn: func(string) (ctr.PruneResult, error) {
			return ctr.PruneResult{LeasesDeleted: 3, LeasesRetained: 1}, nil
		},
	})
	ctrl := controller.NewControllerExecForTesting(
		t.Context(), setupTestLogger(t),
		controller.Options{RunPath: "/test/run/path", BuildCacheBaseDir: base},
		mock, testStore(mock),
	)
	res, err := ctrl.PruneImages("default")
	if !errors.Is(err, errdefs.ErrPruneImages) {
		t.Fatalf("expected ErrPruneImages, got %v", err)
	}
	if !strings.Contains(err.Error(), filepath.Join(base, ns)) {
		t.Errorf("error should name the cache path; got %q", err.Error())
	}
	if res.LeasesDeleted != 3 || res.LeasesRetained != 1 || res.Namespace != ns {
		t.Errorf("result = %+v, want counts 3/1 and namespace %s", res, ns)
	}
}

func TestPruneImages_RealmNotFound(t *testing.T) {
	mock := newFakeRunner(runnertest.Fake{
		GetRealmFn: func(_ intmodel.Realm) (intmodel.Realm, error) {
			return intmodel.Realm{}, errdefs.ErrRealmNotFound
		},
	})
	ctrl := setupTestController(t, mock)
	_, err := ctrl.PruneImages("ghost")
	if !errors.Is(err, errdefs.ErrRealmNotFound) {
		t.Fatalf("expected ErrRealmNotFound, got %v", err)
	}
	if !strings.Contains(err.Error(), "ghost") {
		t.Errorf("error should name the missing realm; got %q", err.Error())
	}
}

func TestPruneImages_EmptyRealm(t *testing.T) {
	mock := newFakeRunner(runnertest.Fake{})
	ctrl := setupTestController(t, mock)
	_, err := ctrl.PruneImages("   ")
	if !errors.Is(err, errdefs.ErrRealmNameRequired) {
		t.Fatalf("expected ErrRealmNameRequired, got %v", err)
	}
}

func TestPruneImages_RunnerErrorIsWrapped(t *testing.T) {
	mock := newFakeRunner(runnertest.Fake{
		GetRealmFn: func(_ intmodel.Realm) (intmodel.Realm, error) {
			return buildTestRealm("default", ""), nil
		},
		PruneImagesFn: func(string) (ctr.PruneResult, error) {
			return ctr.PruneResult{}, errors.New("containerd unreachable")
		},
	})
	ctrl := setupTestController(t, mock)
	_, err := ctrl.PruneImages("default")
	if !errors.Is(err, errdefs.ErrPruneImages) {
		t.Fatalf("expected ErrPruneImages wrapper, got %v", err)
	}
	if !strings.Contains(err.Error(), "containerd unreachable") {
		t.Errorf("inner error should be preserved; got %q", err.Error())
	}
}

func TestPullImage_UsesRealmNamespace(t *testing.T) {
	wantNS := consts.RealmNamespace(consts.KukeSystemRealmName)
	var gotNS, gotRef string
	mock := newFakeRunner(runnertest.Fake{
		GetRealmFn: func(_ intmodel.Realm) (intmodel.Realm, error) {
			return buildTestRealm(consts.KukeSystemRealmName, wantNS), nil
		},
		PullImageFn: func(ns, ref string) error {
			gotNS, gotRef = ns, ref
			return nil
		},
	})
	ctrl := setupTestController(t, mock)
	res, err := ctrl.PullImage(consts.KukeSystemRealmName, "ghcr.io/eminwux/kukeon:sha-abc1234")
	if err != nil {
		t.Fatalf("PullImage returned error: %v", err)
	}
	if gotNS != wantNS || res.Namespace != wantNS {
		t.Errorf("namespace: runner %q, result %q, want %q", gotNS, res.Namespace, wantNS)
	}
	if gotRef != "ghcr.io/eminwux/kukeon:sha-abc1234" {
		t.Errorf("runner saw ref %q", gotRef)
	}
}

func TestPullImage_ErrorsAreClassified(t *testing.T) {
	cases := []struct {
		name   string
		runErr error
		want   error
	}{
		{"internal-not-built-passes-through", errdefs.ErrInternalImageNotBuilt, errdefs.ErrInternalImageNotBuilt},
		{"other-errors-wrap-pull", errors.New("401 unauthorized"), errdefs.ErrPullImage},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mock := newFakeRunner(runnertest.Fake{
				GetRealmFn: func(_ intmodel.Realm) (intmodel.Realm, error) {
					return buildTestRealm("default", ""), nil
				},
				PullImageFn: func(string, string) error { return tc.runErr },
			})
			ctrl := setupTestController(t, mock)
			if _, err := ctrl.PullImage("default", "x:1"); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestPullImage_RealmNotFound(t *testing.T) {
	mock := newFakeRunner(runnertest.Fake{
		GetRealmFn: func(_ intmodel.Realm) (intmodel.Realm, error) {
			return intmodel.Realm{}, errdefs.ErrRealmNotFound
		},
	})
	ctrl := setupTestController(t, mock)
	if _, err := ctrl.PullImage("ghost", "alpine"); !errors.Is(err, errdefs.ErrRealmNotFound) {
		t.Fatalf("expected ErrRealmNotFound, got %v", err)
	}
}
