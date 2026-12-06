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
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eminwux/kukeon/internal/consts"
	"github.com/eminwux/kukeon/internal/ctr/ctrtest"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
)

const (
	realmLockTestNamespace = "shared.example"
	realmLockTestRounds    = 50
)

func realmLockTestRealm(name, namespace string) intmodel.Realm {
	return intmodel.Realm{
		Metadata: intmodel.RealmMetadata{Name: name},
		Spec:     intmodel.RealmSpec{Namespace: namespace},
	}
}

// Of two concurrent creates of differently named realms with one namespace,
// exactly one is refused and only the other is stored. The second case gives
// each create its own runner, as kukeond and `kuke init` have, so only the
// file lock can serialize them.
func TestCreateRealm_ConcurrentCreatesShareNoNamespace(t *testing.T) {
	for name, secondRunner := range map[string]func(t *testing.T, first *Exec) *Exec{
		"one runner": func(_ *testing.T, first *Exec) *Exec { return first },
		"two runners on one RunPath": func(t *testing.T, first *Exec) *Exec {
			second := newHealthTestExec(t, noTaskHost(ctrtest.FakeClient{}))
			second.opts.RunPath = first.opts.RunPath
			return second
		},
	} {
		t.Run(name, func(t *testing.T) {
			for round := range realmLockTestRounds {
				first := newHealthTestExec(t, noTaskHost(ctrtest.FakeClient{}))
				runners := []*Exec{first, secondRunner(t, first)}

				start := make(chan struct{})
				results := make(chan error, len(runners))
				for i, r := range runners {
					go func() {
						<-start
						_, err := r.CreateRealm(realmLockTestRealm(fmt.Sprintf("realm-%d", i), realmLockTestNamespace))
						results <- err
					}()
				}
				close(start)

				refused := 0
				for range runners {
					err := <-results
					switch {
					case errors.Is(err, errdefs.ErrRealmNamespaceInUse):
						refused++
					case err != nil:
						t.Fatalf("round %d: CreateRealm() error = %v", round, err)
					}
				}
				stored, err := first.ListRealms()
				if err != nil {
					t.Fatalf("round %d: ListRealms() error = %v", round, err)
				}
				if refused != 1 || len(stored) != 1 {
					t.Fatalf("round %d: %d creates refused and %d realms stored, want 1 and 1",
						round, refused, len(stored))
				}
			}
		})
	}
}

// A create that finds, once it has the lock, that another create stored its
// realm keeps the stored namespace. Replacing it would free a namespace the
// other create is still provisioning for a third realm to take.
func TestCreateRealm_KeepsNamespaceStoredWhileWaiting(t *testing.T) {
	r := newHealthTestExec(t, noTaskHost(ctrtest.FakeClient{}))
	release, err := r.lockRealmCreate()
	if err != nil {
		t.Fatalf("lockRealmCreate() error = %v", err)
	}

	type result struct {
		realm intmodel.Realm
		err   error
	}
	done := make(chan result, 1)
	go func() {
		realm, createErr := r.CreateRealm(realmLockTestRealm("dev", "second.example"))
		done <- result{realm, createErr}
	}()
	select {
	case got := <-done:
		release()
		t.Fatalf("CreateRealm() returned while the realm lock was held: %+v", got)
	case <-time.After(flockBlocked):
	}
	if err = r.UpdateRealmMetadata(realmLockTestRealm("dev", "first.example")); err != nil {
		release()
		t.Fatalf("store realm: %v", err)
	}
	release()

	select {
	case got := <-done:
		if got.err != nil {
			t.Fatalf("CreateRealm() error = %v", got.err)
		}
		if got.realm.Spec.Namespace != "first.example" {
			t.Fatalf("CreateRealm() namespace = %q, want first.example", got.realm.Spec.Namespace)
		}
	case <-time.After(flockDeadline):
		t.Fatal("CreateRealm() never returned")
	}
	stored, err := r.GetRealm(realmLockTestRealm("dev", ""))
	if err != nil {
		t.Fatalf("GetRealm() error = %v", err)
	}
	if stored.Spec.Namespace != "first.example" {
		t.Fatalf("stored namespace = %q, want first.example", stored.Spec.Namespace)
	}
}

// Without the file lock the namespace check proves nothing, so the create is
// refused rather than degraded to the in-process lock.
func TestCreateRealm_RefusedWithoutFileLock(t *testing.T) {
	r := newHealthTestExec(t, noTaskHost(ctrtest.FakeClient{}))
	// A file where the lock directory belongs.
	if err := os.WriteFile(filepath.Join(r.opts.RunPath, consts.KukeonLockSubdir), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := r.CreateRealm(realmLockTestRealm("dev", realmLockTestNamespace)); err == nil {
		t.Fatal("CreateRealm() succeeded without the realm lock")
	}
	if _, err := os.Stat(fs.RealmMetadataPath(r.opts.RunPath, "dev")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("realm metadata was written: %v", err)
	}
}
