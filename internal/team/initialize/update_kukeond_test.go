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

package initialize

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/client/local"
	"github.com/eminwux/kukeon/internal/controller"
	"github.com/eminwux/kukeon/internal/errdefs"
	storedmeta "github.com/eminwux/kukeon/internal/metadata"
	"github.com/eminwux/kukeon/internal/util/fs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/config"
	"gopkg.in/yaml.v3"
)

// realKukeond replaces g's fake with what kukeond runs behind its socket,
// over a run path of its own: its normalizing, label stamping and pruning.
func (g *gitTeams) realKukeond() *local.Client {
	g.t.Helper()
	runPath := g.t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	// The scope a team's Configs are stored in.
	for path, doc := range map[string]any{
		fs.RealmMetadataPath(runPath, "default"): api.RealmDoc{
			APIVersion: api.APIVersionV1Beta1, Kind: api.KindRealm,
			Metadata: api.RealmMetadata{Name: "default"}, Spec: api.RealmSpec{Namespace: "default.kukeon.io"},
		},
		fs.SpaceMetadataPath(runPath, "default", "default"): api.SpaceDoc{
			APIVersion: api.APIVersionV1Beta1, Kind: api.KindSpace,
			Metadata: api.SpaceMetadata{Name: "default"}, Spec: api.SpaceSpec{RealmID: "default"},
		},
		fs.StackMetadataPath(runPath, "default", "default", "default"): api.StackDoc{
			APIVersion: api.APIVersionV1Beta1, Kind: api.KindStack,
			Metadata: api.StackMetadata{Name: "default"},
			Spec:     api.StackSpec{ID: "default", RealmID: "default", SpaceID: "default"},
		},
	} {
		if err := storedmeta.WriteMetadata(context.Background(), logger, doc, path); err != nil {
			g.t.Fatal(err)
		}
	}
	client := local.New(context.Background(), logger, controller.Options{
		RunPath:          runPath,
		ContainerdSocket: filepath.Join(runPath, "no-containerd.sock"),
		KukeondSocket:    filepath.Join(runPath, "run", "kukeond.sock"),
	})
	g.t.Cleanup(func() { _ = client.Close() })
	defaults, err := defaultsDocument(func() *config.TeamDefaults {
		out := addDefaults()
		out.Spec.Defaults.Sources = nil
		out.Metadata = config.Metadata{Name: config.DefaultsName, Realm: config.DefaultRealm}
		return out
	}())
	if err != nil {
		g.t.Fatal(err)
	}
	source, err := yaml.Marshal(api.SourceDoc{
		APIVersion: api.APIVersionV1Beta1, Kind: api.KindSource,
		Metadata: api.TeamMetadata{Name: config.KukeonSourceName, Realm: "default"},
		Spec:     config.SourceSpec{URL: gitKukeonURL, Branch: "main"},
	})
	if err != nil {
		g.t.Fatal(err)
	}
	for _, raw := range [][]byte{source, defaults} {
		result, applyErr := client.ApplyDocuments(context.Background(), raw)
		if applyErr != nil || result.Resources[0].Error != "" {
			g.t.Fatalf("seed: %+v, %v", result, applyErr)
		}
	}
	if err = writeHarnesses(context.Background(), client, g.harnesses); err != nil {
		g.t.Fatalf("seed harnesses: %v", err)
	}
	g.opts = Options{Client: client}
	return client
}

// installedUnchanged checks kukeond holds the installed harness Blueprints and
// no other: a team's update neither writes nor prunes them (issue #1731).
func (g *gitTeams) installedUnchanged(ctx context.Context, client *local.Client) {
	g.t.Helper()
	blueprints, err := client.ListBlueprints(ctx, "", "", "")
	if err != nil || len(blueprints) != len(g.harnesses) {
		g.t.Fatalf("blueprints = %+v, %v", blueprints, err)
	}
	for i := range blueprints {
		origin := blueprints[i].Metadata.Origin
		if origin == nil || origin.Commit != g.harnesses[0].Blueprint.Metadata.Origin.Commit {
			g.t.Fatalf("blueprint %s origin = %+v", blueprints[i].Metadata.Name, origin)
		}
	}
}

// TestUpdateAgainstKukeond: what a preview shows is what kukeond stores. A
// team it just stored has no differences, an applied update leaves none, and
// the documents it said would go are the ones kukeond pruned. A display name
// is neither lost nor shown as a difference.
func TestUpdateAgainstKukeond(t *testing.T) {
	ctx := context.Background()
	g := setupGitTeams(t)
	client := g.realKukeond()
	g.write(g.project, map[string]string{teamFileName: rootFile})
	g.add()
	preview := func() *UpdatePreview {
		t.Helper()
		p, err := PreviewUpdate(ctx, g.update())
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	upToDate := func(step string) {
		t.Helper()
		if p := preview(); !p.UpToDate || p.File.Edited != EditedNo {
			t.Fatalf("%s: %v %+v\n%+v", step, documentNames(p), p.File, p.Documents)
		}
	}
	upToDate("after create")
	if _, err := client.SetDisplayName(ctx, kukeonv1.SetDisplayNameRequest{
		Target: kukeonv1.DisplayNameTarget{
			Kind: "config", Name: "acme-dev-codex", Realm: "default", Space: "default", Stack: "default",
		},
		DisplayName: "Ada",
	}); err != nil {
		t.Fatal(err)
	}
	upToDate("after a rename")

	// Edit the team away from its file, as #1849 found it.
	record, err := readStored(ctx, client, "acme")
	if err != nil {
		t.Fatal(err)
	}
	record.team.Spec.Roles[0].Needs = nil
	raw, err := yaml.Marshal(record.team)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ApplyFile(ctx, g.opts, raw, "acme.yaml"); err != nil {
		t.Fatal(err)
	}
	g.moveHarness("MOVED")
	p := preview()
	// The posture moves in the Config (#1911); the moved harness changes
	// no Blueprint: the installed one changes through kuke harness update
	// (issue #1731).
	want := []string{"update Team acme", "update CellConfig acme-dev-codex"}
	if got := documentNames(p); !slices.Equal(got, want) || p.File.Edited != EditedYes {
		t.Fatalf("documents = %v, want %v (%+v)", got, want, p.File)
	}
	out, err := ApplyUpdate(ctx, g.update(), p.Token)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Cells) != 0 {
		t.Fatalf("cells = %+v", out.Cells)
	}
	upToDate("after the update")
	g.installedUnchanged(ctx, client)
	cfg, err := client.GetConfig(ctx, api.CellConfigDoc{
		Metadata: api.CellConfigMetadata{
			Name: "acme-dev-codex", Realm: "default", Space: "default", Stack: "default",
		},
	})
	if err != nil || cfg.Config.Metadata.Annotations[api.AnnotationDisplayName] != "Ada" {
		t.Fatalf("annotations = %v, %v", cfg.Config.Metadata.Annotations, err)
	}
	// The same preview cannot be applied twice.
	if _, err = ApplyUpdate(ctx, g.update(), p.Token); err == nil {
		t.Fatal("a used preview was applied again")
	}
}

// TestUpdateOverwritesAgainstKukeond: the update composes a Config that is
// stored as another team's. The preview shows it as replaced; the shared
// blueprint stays, since a posture change is the Configs' alone (#1911).
func TestUpdateOverwritesAgainstKukeond(t *testing.T) {
	ctx := context.Background()
	g := setupGitTeams(t)
	client := g.realKukeond()
	plain := strings.Replace(rootFile, ", needs: {image: [go, root]}", "", 1)
	g.write(g.project, map[string]string{teamFileName: plain})
	g.add()
	scope := api.CellConfigMetadata{Realm: "default", Space: "default", Stack: "default"}
	own := scope
	own.Name = "acme-dev-codex"
	got, err := client.GetConfig(ctx, api.CellConfigDoc{Metadata: own})
	if err != nil || !got.MetadataExists {
		t.Fatalf("config = %+v, %v", got, err)
	}
	theirs := got.Config
	theirs.Metadata.Name, theirs.Metadata.Labels = "acme-ops-codex", map[string]string{api.LabelTeam: "beta"}
	theirs.Status = nil
	store := func() {
		t.Helper()
		raw, marshalErr := yaml.Marshal(theirs)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		result, applyErr := client.ApplyDocuments(ctx, raw)
		if applyErr != nil || result.Resources[0].Error != "" {
			t.Fatalf("store: %+v, %v", result, applyErr)
		}
	}
	store()

	// Both roles need the root image: their Configs enable the root component.
	g.write(g.project, map[string]string{teamFileName: rootFile +
		"    - {name: ops, source: kukeon, path: team/roles/majordomo, harness: codex, needs: {image: [go, root]}}\n"})
	preview := func() *UpdatePreview {
		t.Helper()
		p, previewErr := PreviewUpdate(ctx, g.update())
		if previewErr != nil {
			t.Fatal(previewErr)
		}
		return p
	}
	p := preview()
	want := []string{"update Team acme", "update CellConfig acme-dev-codex", "update CellConfig acme-ops-codex"}
	if names := documentNames(p); !slices.Equal(names, want) || len(p.SharedBlueprint) != 0 {
		t.Fatalf("documents = %v, want %v (%+v)", names, want, p.SharedBlueprint)
	}
	theirs.Metadata.Annotations = map[string]string{"example.test/edited": "yes"}
	store()
	if _, err = ApplyUpdate(ctx, g.update(), p.Token); !errors.Is(err, errdefs.ErrTeamChanged) {
		t.Fatalf("err = %v, want ErrTeamChanged", err)
	}
	if _, err = ApplyUpdate(ctx, g.update(), preview().Token); err != nil {
		t.Fatal(err)
	}
	g.installedUnchanged(ctx, client)
	if p = preview(); !p.UpToDate {
		t.Fatalf("after the update: %v", documentNames(p))
	}
}
