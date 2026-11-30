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

package local

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/util/fs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

func statusYAML(commit string) []byte {
	return []byte("sources:\n    - name: project\n      url: https://example.test/alpha\n" +
		"      ref: tag v1\n      commit: " + commit + "\n")
}

func teamSecret(name, value string) v1beta1.SecretDoc {
	return v1beta1.SecretDoc{
		APIVersion: v1beta1.APIVersionV1Beta1, Kind: v1beta1.KindSecret,
		Metadata: v1beta1.SecretMetadata{Name: name, Realm: "default"},
		Spec:     v1beta1.SecretSpec{Data: value},
	}
}

func mustGetTeam(t *testing.T, client *Client) kukeonv1.GetTeamResult {
	t.Helper()
	got, err := client.GetTeam(context.Background(), kukeonv1.TeamRef{Name: "alpha"})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func secretExists(t *testing.T, client *Client, name string) bool {
	t.Helper()
	got, err := client.GetSecret(context.Background(), teamSecret(name, ""))
	if err != nil {
		t.Fatal(err)
	}
	return got.MetadataExists
}

func teamClient(t *testing.T) (*Client, string) {
	t.Helper()
	runPath := t.TempDir()
	seedRealm(t, runPath, "default")
	return newTeamTestClient(t, runPath), runPath
}

// TestApplyTeamStoresTheStatusWithTheTeam is #1849: the status is stored and
// read back beside the declaration, a status-only change is a new revision,
// and an apply that records nothing leaves nothing recorded.
func TestApplyTeamStoresTheStatusWithTheTeam(t *testing.T) {
	ctx := context.Background()
	client, runPath := teamClient(t)
	apply := func(req kukeonv1.ApplyTeamRequest) {
		t.Helper()
		req.Team = "alpha"
		if req.RawYAML == nil {
			req.RawYAML = []byte(teamApplyYAML)
		}
		result, err := client.ApplyTeam(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range result.Resources {
			if r.Error != "" {
				t.Fatalf("%s/%s: %s", r.Kind, r.Name, r.Error)
			}
		}
	}
	apply(kukeonv1.ApplyTeamRequest{Status: statusYAML("aaa")})
	first := mustGetTeam(t, client)
	if string(first.Status) != string(statusYAML("aaa")) || first.Revision == "" ||
		strings.Contains(string(first.Document), "status") ||
		!strings.Contains(string(first.Document), "roles: []") {
		t.Fatalf("status=%q revision=%q document:\n%s", first.Status, first.Revision, first.Document)
	}
	// A restarted kukeond reads the same.
	if again := mustGetTeam(t, newTeamTestClient(t, runPath)); again.Revision != first.Revision ||
		string(again.Status) != string(first.Status) {
		t.Fatalf("after a restart: %+v", again)
	}
	// Only the commit changed: the Team is still written.
	apply(kukeonv1.ApplyTeamRequest{Status: statusYAML("bbb"), IfRevision: first.Revision})
	second := mustGetTeam(t, client)
	if string(second.Status) != string(statusYAML("bbb")) || second.Revision == first.Revision ||
		string(second.Document) != string(first.Document) {
		t.Fatalf("after a commit-only change: %+v", second)
	}
	// A status in the applied document is ignored, and an apply without one
	// (an older kuke) does not keep commits its documents may not come from.
	apply(kukeonv1.ApplyTeamRequest{
		RawYAML: []byte(teamApplyYAML + "status:\n  sources:\n    - {name: x, url: u, ref: r, commit: forged}\n"),
	})
	if third := mustGetTeam(t, client); len(third.Status) != 0 {
		t.Fatalf("status = %s, want none", third.Status)
	}
}

// TestApplyTeamPreconditionWritesNothing: a stale revision is refused before
// any document, and before any secret, is written (#1849).
func TestApplyTeamPreconditionWritesNothing(t *testing.T) {
	ctx := context.Background()
	client, _ := teamClient(t)
	req := kukeonv1.ApplyTeamRequest{
		RawYAML: []byte(teamApplyYAML), Team: "alpha", IfRevision: "stale",
		Secrets: []v1beta1.SecretDoc{teamSecret("token", "secret-value")},
	}
	// No Team is stored, so no revision can match.
	if _, err := client.ApplyTeam(ctx, req); !errors.Is(err, errdefs.ErrTeamChanged) {
		t.Fatalf("err = %v, want ErrTeamChanged", err)
	}
	if got := mustGetTeam(t, client); got.Exists || secretExists(t, client, "token") {
		t.Fatalf("a refused apply wrote something: team=%v", got.Exists)
	}
	if source, err := client.GetSource(ctx, kukeonv1.SourceRef{Name: "alpha"}); err != nil || source.Exists {
		t.Fatalf("a refused apply stored a Source: %+v, %v", source, err)
	}

	if _, err := client.ApplyDocumentsForTeam(ctx, []byte(teamApplyYAML), "alpha"); err != nil {
		t.Fatal(err)
	}
	before := mustGetTeam(t, client)
	if _, err := client.ApplyTeam(ctx, req); !errors.Is(err, errdefs.ErrTeamChanged) {
		t.Fatalf("err = %v, want ErrTeamChanged", err)
	}
	if after := mustGetTeam(t, client); after.Revision != before.Revision || secretExists(t, client, "token") {
		t.Fatal("a refused apply changed the Team or created the secret")
	}

	// With the right revision it applies, creates the secret once, and
	// never replaces one that exists.
	req.IfRevision, req.Status = before.Revision, statusYAML("aaa")
	if _, err := client.ApplyTeam(ctx, req); err != nil {
		t.Fatal(err)
	}
	req.IfRevision = mustGetTeam(t, client).Revision
	req.Secrets = []v1beta1.SecretDoc{teamSecret("token", "other-value")}
	if _, err := client.ApplyTeam(ctx, req); err != nil {
		t.Fatal(err)
	}
	read, err := client.ReadSecret(ctx, teamSecret("token", ""))
	if err != nil || read.Secret.Spec.Data != "secret-value" {
		t.Fatalf("the existing secret was replaced (err=%v)", err)
	}
}

// TestApplyTeamSecretFailureAppliesNothing: a secret that cannot be created
// stops the apply, and the error names it without its value.
func TestApplyTeamSecretFailureAppliesNothing(t *testing.T) {
	client, _ := teamClient(t)
	bad := teamSecret("token", "secret-value")
	bad.Metadata.Space = "missing"
	_, err := client.ApplyTeam(context.Background(), kukeonv1.ApplyTeamRequest{
		RawYAML: []byte(teamApplyYAML), Team: "alpha", Secrets: []v1beta1.SecretDoc{bad},
	})
	if !errors.Is(err, errdefs.ErrCreateTeamSecret) || !strings.Contains(err.Error(), "token") ||
		strings.Contains(err.Error(), "secret-value") {
		t.Fatalf("err = %v", err)
	}
	if kind := kukeonv1.KindFromError(err); kind != "CreateTeamSecret" {
		t.Fatalf("wire kind = %s", kind)
	}
	if mustGetTeam(t, client).Exists {
		t.Fatal("the Team was stored")
	}
}

// TestApplyTeamTwoWriters: of writers that read the same revision, through
// two clients of one run path (kukeond and a --no-daemon command), exactly
// one wins and every other one writes nothing (#1849). Each client has its
// own in-process lock, so only the file lock serializes them.
func TestApplyTeamTwoWriters(t *testing.T) {
	ctx := context.Background()
	first, runPath := teamClient(t)
	clients := []*Client{first, newTeamTestClient(t, runPath)}
	if _, err := first.ApplyDocumentsForTeam(ctx, []byte(teamApplyYAML), "alpha"); err != nil {
		t.Fatal(err)
	}
	const rounds, writers = 10, 6
	for round := range rounds {
		base := mustGetTeam(t, first).Revision
		errs := make([]error, writers)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := range writers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, errs[i] = clients[i%len(clients)].ApplyTeam(ctx, kukeonv1.ApplyTeamRequest{
					RawYAML: []byte(teamApplyYAML), Team: "alpha", IfRevision: base,
					Status:  statusYAML(fmt.Sprintf("r%dw%d", round, i)),
					Secrets: []v1beta1.SecretDoc{teamSecret(fmt.Sprintf("s-%d-%d", round, i), "v")},
				})
			}()
		}
		close(start)
		wg.Wait()
		winner := -1
		for i, err := range errs {
			switch {
			case err == nil && winner < 0:
				winner = i
			case err == nil:
				t.Fatalf("round %d: writers %d and %d both applied", round, winner, i)
			case !errors.Is(err, errdefs.ErrTeamChanged):
				t.Fatalf("round %d writer %d: %v", round, i, err)
			case secretExists(t, first, fmt.Sprintf("s-%d-%d", round, i)):
				t.Fatalf("round %d: losing writer %d created its secret", round, i)
			}
		}
		if winner < 0 {
			t.Fatalf("round %d: no writer applied: %v", round, errs)
		}
		want := string(statusYAML(fmt.Sprintf("r%dw%d", round, winner)))
		if got := string(mustGetTeam(t, first).Status); got != want {
			t.Fatalf("round %d: stored status is not the winner's:\n%s", round, got)
		}
	}
}

// TestTeamWritesNeedTheLock: when the lock file cannot be taken, neither a
// team apply nor a delete writes anything (#1849).
func TestTeamWritesNeedTheLock(t *testing.T) {
	ctx := context.Background()
	client, runPath := teamClient(t)
	if _, err := client.ApplyDocumentsForTeam(ctx, []byte(teamApplyYAML), "alpha"); err != nil {
		t.Fatal(err)
	}
	before := mustGetTeam(t, client).Revision
	path := fs.TeamsLockPath(runPath)
	if err := os.RemoveAll(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	// A directory in its place cannot be opened for writing, even by root.
	if err := os.MkdirAll(path, 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := client.ApplyTeam(ctx, kukeonv1.ApplyTeamRequest{
		RawYAML: []byte(teamApplyYAML), Team: "alpha", Status: statusYAML("aaa"),
	}); !errors.Is(err, errdefs.ErrLockTeams) {
		t.Fatalf("apply err = %v, want ErrLockTeams", err)
	}
	if _, err := client.DeleteTeam(ctx, kukeonv1.TeamRef{Name: "alpha"}); !errors.Is(err, errdefs.ErrLockTeams) {
		t.Fatalf("delete err = %v, want ErrLockTeams", err)
	}
	if got := mustGetTeam(t, client); !got.Exists || got.Revision != before {
		t.Fatalf("written without the lock: %+v", got)
	}
}

const teamConfigYAML = `apiVersion: v1beta1
kind: CellBlueprint
metadata: {name: bp, realm: default, labels: {kukeon.io/shared: "true"}}
spec:
  prefix: bp
  cell:
    containers:
      - {id: work, image: busybox}
---
apiVersion: v1beta1
kind: CellConfig
metadata:
  name: alpha-dev
  realm: default
  annotations: {example.test/composed: "yes"}
spec:
  blueprint: {name: bp, realm: default}
`

// TestTeamApplyKeepsDisplayNames: composition never renders a display name,
// so a team apply keeps the one a person gave a Config. A document that
// carries one still sets it.
func TestTeamApplyKeepsDisplayNames(t *testing.T) {
	ctx := context.Background()
	client, _ := teamClient(t)
	apply := func(raw string) map[string]string {
		t.Helper()
		result, err := client.ApplyDocumentsForTeam(ctx, []byte(raw), "alpha")
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range result.Resources {
			if r.Error != "" {
				t.Fatalf("%s/%s: %s", r.Kind, r.Name, r.Error)
			}
		}
		got, err := client.GetConfig(ctx, v1beta1.CellConfigDoc{
			Metadata: v1beta1.CellConfigMetadata{Name: "alpha-dev", Realm: "default"},
		})
		if err != nil || !got.MetadataExists {
			t.Fatalf("GetConfig = %+v, %v", got, err)
		}
		return got.Config.Metadata.Annotations
	}
	if got := apply(teamConfigYAML); len(got) != 1 {
		t.Fatalf("annotations of a new Config = %v", got)
	}
	if _, err := client.SetDisplayName(ctx, kukeonv1.SetDisplayNameRequest{
		Target:      kukeonv1.DisplayNameTarget{Kind: "config", Name: "alpha-dev", Realm: "default"},
		DisplayName: "Ada",
	}); err != nil {
		t.Fatal(err)
	}
	got := apply(teamConfigYAML)
	if got[v1beta1.AnnotationDisplayName] != "Ada" || got["example.test/composed"] != "yes" {
		t.Fatalf("annotations after a second apply = %v, want the display name kept", got)
	}
	named := strings.Replace(teamConfigYAML, "annotations: {",
		"annotations: {"+v1beta1.AnnotationDisplayName+": Grace, ", 1)
	if got = apply(named); got[v1beta1.AnnotationDisplayName] != "Grace" {
		t.Fatalf("annotations = %v, want the document's display name", got)
	}
}
