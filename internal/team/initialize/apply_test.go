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
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/rpc"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/compose"
	"github.com/eminwux/kukeon/pkg/team/config"
	"gopkg.in/yaml.v3"
)

type fakeClient struct {
	kukeonv1.FakeClient

	pingErr, lookupErr, createErr, applyErr               error
	missingRealm, missingSpace, missingStack, missingCell bool
	secrets                                               map[api.SecretMetadata]string
	lookups, creates, applies, harnessWrites              int
	competeAt                                             int
	resources                                             []kukeonv1.ApplyResourceResult
	raw                                                   []byte
	team                                                  string
	// byTeam is the last apply stream of each team: kuke team init applies
	// the kuke team and then the default team (issue #1692).
	byTeam map[string][]byte

	// Daemon state the shared-blueprint flow reads: stored blueprints keyed by
	// realm/name, stored configs, and the team stack's defaults. A successful
	// apply (without canned resources) persists what it was sent.
	blueprints    map[string]api.CellBlueprintDoc
	configs       []api.CellConfigDoc
	stackDefaults *api.ScopeDefaults
	spaceDefaults *api.SpaceDefaults
	stackLabels   map[string]string
	// The team realm's spec, as far as an applied Realm document can change it.
	realmDefaults *api.ScopeDefaults
	realmCreds    []api.RegistryCredentials
	blueprintErr  error
	// created records every secret document sent to CreateSecret.
	created []api.SecretDoc
	// deleted records every config name sent to DeleteConfig.
	deleted []string
	// prune makes a team apply delete that team's stored configs the applied
	// set leaves out, as kukeond's per-team prune does.
	prune bool

	// The team store, as kukeond keeps it: Team documents by name and the
	// realm default's TeamDefaults document (nil when none is stored).
	teams    map[string][]byte
	statuses map[string][]byte
	defaults []byte
	teamErr  error
	// beforeApply, when set, runs once when the next ApplyTeam arrives,
	// before its checks: another writer.
	beforeApply func()
	// keptHarnesses are the harness Blueprints the running ApplyTeam leaves
	// as stored (issue #1733).
	keptHarnesses map[string]bool
	// cells are listed beside the one every test has; diffs are their drift.
	cells   []api.CellDoc
	diffs   map[string]kukeonv1.DiffCellFromConfigResult
	diffErr error
	// requests records every ApplyTeam request.
	requests []kukeonv1.ApplyTeamRequest
	// sources are the stored Source documents by name (#1643);
	// deleteSourceErr is kukeond's refusal of a delete.
	sources         map[string][]byte
	deleteSourceErr error
	// failSource is a Source kukeond refuses to store: its document fails
	// in any apply, and the rest of the apply goes on (#1999 AC2).
	failSource string
	// writes records every write in order ("secret NAME", "apply",
	// "apply-team NAME", "delete-config NAME"); a dry run must leave it empty.
	writes []string
	// plain records the document stream of each ApplyDocuments call.
	plain [][]byte

	// stage answers StageGitFetch (nil: nothing to stage, as for a public
	// source); staged records each request and released each released id.
	stage    func(kukeonv1.GitFetchRequest) (kukeonv1.StageGitFetchResult, error)
	staged   []kukeonv1.GitFetchRequest
	released []string
}

func (f *fakeClient) StageGitFetch(
	_ context.Context, req kukeonv1.GitFetchRequest,
) (kukeonv1.StageGitFetchResult, error) {
	f.staged = append(f.staged, req)
	if f.stage == nil {
		return kukeonv1.StageGitFetchResult{}, nil
	}
	return f.stage(req)
}

func (f *fakeClient) ReleaseGitFetch(_ context.Context, id string) error {
	f.released = append(f.released, id)
	return nil
}

func newFake() *fakeClient {
	f := &fakeClient{
		secrets: map[api.SecretMetadata]string{}, blueprints: map[string]api.CellBlueprintDoc{},
		teams: map[string][]byte{}, statuses: map[string][]byte{},
	}
	// The realm has the shipped harnesses installed, as kuke team init
	// leaves it (issue #1731).
	rendered, err := shippedOnce()
	if err != nil {
		panic(err)
	}
	for _, h := range rendered {
		f.blueprints[blueprintKey(h.Blueprint.Metadata)] = *h.Blueprint
	}
	return f
}

func blueprintKey(md api.CellBlueprintMetadata) string { return md.Realm + "/" + md.Name }

func (f *fakeClient) GetBlueprint(
	_ context.Context, doc api.CellBlueprintDoc,
) (kukeonv1.GetBlueprintResult, error) {
	if doc.Metadata.Space != "" || doc.Metadata.Stack != "" {
		panic("shared blueprint looked up below realm scope")
	}
	stored, ok := f.blueprints[blueprintKey(doc.Metadata)]
	return kukeonv1.GetBlueprintResult{Blueprint: stored, MetadataExists: ok}, f.blueprintErr
}

// ListBlueprints is metadata-only, like the daemon's.
func (f *fakeClient) ListBlueprints(context.Context, string, string, string) ([]api.CellBlueprintDoc, error) {
	out := make([]api.CellBlueprintDoc, 0, len(f.blueprints))
	for _, key := range slices.Sorted(maps.Keys(f.blueprints)) {
		out = append(out, api.CellBlueprintDoc{Metadata: f.blueprints[key].Metadata})
	}
	return out, nil
}

// DiffCellFromConfig answers from diffs, by cell name.
func (f *fakeClient) DiffCellFromConfig(
	_ context.Context, doc api.CellDoc,
) (kukeonv1.DiffCellFromConfigResult, error) {
	got, ok := f.diffs[doc.Metadata.Name]
	if !ok {
		return kukeonv1.DiffCellFromConfigResult{}, errdefs.ErrCellNotFromConfig
	}
	return got, f.diffErr
}

// ListConfigs is metadata-only, like the daemon's.
func (f *fakeClient) ListConfigs(context.Context, string, string, string) ([]api.CellConfigDoc, error) {
	out := make([]api.CellConfigDoc, 0, len(f.configs))
	for _, cfg := range f.configs {
		// The list reply carries each Config's status (status.connectors, #1548).
		out = append(
			out,
			api.CellConfigDoc{APIVersion: cfg.APIVersion, Kind: cfg.Kind, Metadata: cfg.Metadata, Status: cfg.Status},
		)
	}
	return out, nil
}

func (f *fakeClient) GetConfig(_ context.Context, doc api.CellConfigDoc) (kukeonv1.GetConfigResult, error) {
	for _, cfg := range f.configs {
		md := cfg.Metadata
		if md.Name == doc.Metadata.Name && md.Realm == doc.Metadata.Realm && md.Space == doc.Metadata.Space &&
			md.Stack == doc.Metadata.Stack {
			return kukeonv1.GetConfigResult{Config: cfg, MetadataExists: true}, nil
		}
	}
	return kukeonv1.GetConfigResult{}, nil
}

// isHarness reports whether a CellBlueprint document carries an origin.
func isHarness(node *yaml.Node) bool {
	var doc api.CellBlueprintDoc
	if err := node.Decode(&doc); err != nil {
		panic(err)
	}
	return doc.Metadata.Origin != nil
}

// persist stores an applied document the way the daemon would.
func (f *fakeClient) persist(kind string, node *yaml.Node, team string) {
	switch kind {
	case "CellBlueprint":
		var doc api.CellBlueprintDoc
		if err := node.Decode(&doc); err != nil {
			panic(err)
		}
		f.blueprints[blueprintKey(doc.Metadata)] = doc
	case "CellConfig":
		var doc api.CellConfigDoc
		if err := node.Decode(&doc); err != nil {
			panic(err)
		}
		if doc.Metadata.Labels[api.LabelTeam] != team {
			panic("config applied without its team label")
		}
		for i := range f.configs {
			if f.configs[i].Metadata.Name == doc.Metadata.Name {
				f.configs[i] = doc
				return
			}
		}
		f.configs = append(f.configs, doc)
	case "Stack":
		var doc api.StackDoc
		if err := node.Decode(&doc); err != nil {
			panic(err)
		}
		f.stackDefaults = doc.Spec.Defaults
	case "Realm":
		var doc api.RealmDoc
		if err := node.Decode(&doc); err != nil {
			panic(err)
		}
		f.realmDefaults, f.realmCreds = doc.Spec.Defaults, doc.Spec.RegistryCredentials
	case "Source":
		raw, err := yaml.Marshal(node)
		if err != nil {
			panic(err)
		}
		_, name := docHeader(node)
		if f.sources == nil {
			f.sources = map[string][]byte{}
		}
		f.sources[name] = raw
	case "TeamDefaults":
		raw, err := yaml.Marshal(node)
		if err != nil {
			panic(err)
		}
		f.defaults = raw
	}
}

func (f *fakeClient) DeleteConfig(_ context.Context, doc api.CellConfigDoc) (kukeonv1.DeleteConfigResult, error) {
	f.writes = append(f.writes, "delete-config "+doc.Metadata.Name)
	f.deleted = append(f.deleted, doc.Metadata.Name)
	kept := f.configs[:0]
	for _, cfg := range f.configs {
		md := cfg.Metadata
		if md.Name != doc.Metadata.Name || md.Realm != doc.Metadata.Realm || md.Space != doc.Metadata.Space ||
			md.Stack != doc.Metadata.Stack {
			kept = append(kept, cfg)
		}
	}
	f.configs = kept
	return kukeonv1.DeleteConfigResult{Config: doc, Deleted: true}, nil
}

func (f *fakeClient) Close() error               { return nil }
func (f *fakeClient) Ping(context.Context) error { return f.pingErr }
func (f *fakeClient) ListRealms(context.Context) ([]api.RealmDoc, error) {
	if f.missingRealm {
		return nil, nil
	}
	return []api.RealmDoc{
		{
			Metadata: api.RealmMetadata{Name: "default"},
			Spec: api.RealmSpec{
				Namespace: "default.kukeon.io", RegistryCredentials: f.realmCreds, Defaults: f.realmDefaults,
			},
		},
		{Metadata: api.RealmMetadata{Name: "auth"}},
	}, nil
}

func (f *fakeClient) ListSpaces(context.Context, string) ([]api.SpaceDoc, error) {
	if f.missingSpace {
		return nil, nil
	}
	return []api.SpaceDoc{
		{Metadata: api.SpaceMetadata{Name: "default"}, Spec: api.SpaceSpec{Defaults: f.spaceDefaults}},
		{Metadata: api.SpaceMetadata{Name: "shared"}},
	}, nil
}

func (f *fakeClient) ListStacks(context.Context, string, string) ([]api.StackDoc, error) {
	if f.missingStack {
		return nil, nil
	}
	return []api.StackDoc{
		{
			Metadata: api.StackMetadata{Name: "default", Labels: f.stackLabels},
			Spec:     api.StackSpec{ID: "default", RealmID: "default", SpaceID: "default", Defaults: f.stackDefaults},
		},
		{Metadata: api.StackMetadata{Name: "operators"}},
	}, nil
}

func (f *fakeClient) ListCells(context.Context, string, string, string) ([]api.CellDoc, error) {
	if f.missingCell {
		return nil, nil
	}
	return append([]api.CellDoc{{Metadata: api.CellMetadata{Name: "parent"}}}, f.cells...), nil
}

func (f *fakeClient) GetSecret(_ context.Context, doc api.SecretDoc) (kukeonv1.GetSecretResult, error) {
	if doc.Spec.Data != "" || doc.Spec.SSHKey != nil || doc.Spec.BasicAuth != nil || doc.Spec.Type != "" {
		panic("lookup sent secret bytes")
	}
	f.lookups++
	if f.lookups == f.competeAt {
		f.secrets[doc.Metadata] = "concurrent-value"
	}
	_, exists := f.secrets[doc.Metadata]
	return kukeonv1.GetSecretResult{MetadataExists: exists}, f.lookupErr
}

func (f *fakeClient) CreateSecret(_ context.Context, doc api.SecretDoc) (kukeonv1.CreateSecretResult, error) {
	f.writes = append(f.writes, "secret "+doc.Metadata.Name)
	f.creates++
	f.created = append(f.created, doc)
	// Model an ambiguous failure after the daemon already accepted the write.
	f.secrets[doc.Metadata] = doc.Spec.Data
	return kukeonv1.CreateSecretResult{Created: true}, f.createErr
}

// revision identifies a stored Team and its status, as kukeond does.
func (f *fakeClient) revision(name string) string {
	sum := sha256.Sum256(append(append(slices.Clone(f.teams[name]), 0), f.statuses[name]...))
	return hex.EncodeToString(sum[:])
}

// ApplyTeam checks the precondition, creates the missing secrets and applies
// the documents, in kukeond's order; the status is stored only with the Team.
func (f *fakeClient) ApplyTeam(
	ctx context.Context, req kukeonv1.ApplyTeamRequest,
) (kukeonv1.ApplyDocumentsResult, error) {
	if f.beforeApply != nil {
		hook := f.beforeApply
		f.beforeApply = nil
		hook()
	}
	f.requests = append(f.requests, req)
	kept, err := f.teamHarnesses(req)
	if err != nil {
		return kukeonv1.ApplyDocumentsResult{}, err
	}
	if req.IfRevision != "" && (f.teams[req.Team] == nil || f.revision(req.Team) != req.IfRevision) {
		return kukeonv1.ApplyDocumentsResult{}, fmt.Errorf("%w: team %q", errdefs.ErrTeamChanged, req.Team)
	}
	f.keptHarnesses = kept
	defer func() { f.keptHarnesses = nil }()
	for _, secret := range req.Secrets {
		lookup := secret
		lookup.Spec = api.SecretSpec{}
		got, err := f.GetSecret(ctx, lookup)
		if err != nil {
			return kukeonv1.ApplyDocumentsResult{}, errdefs.ErrCreateTeamSecret
		}
		if got.MetadataExists {
			continue
		}
		if _, err = f.CreateSecret(ctx, secret); err != nil {
			// kukeond never puts this text in its error; a client must not
			// repeat it if one did.
			return kukeonv1.ApplyDocumentsResult{}, fmt.Errorf("%w: %s", errdefs.ErrCreateTeamSecret, err.Error())
		}
	}
	before, existed := f.teams[req.Team]
	f.teams[req.Team] = nil
	result, err := f.applyDocumentsForTeam(req.RawYAML, req.Team)
	switch {
	case f.teams[req.Team] != nil:
		f.statuses[req.Team] = req.Status
	case existed:
		f.teams[req.Team] = before
	default:
		delete(f.teams, req.Team)
	}
	return result, err
}

// teamHarnesses checks a team apply's harness Blueprints as kukeond does
// (issue #1733), before anything is written: each must be named in
// req.Harnesses, and its name free or held by a harness of the same origin
// source and path, which the apply keeps. It returns the kept names.
func (f *fakeClient) teamHarnesses(req kukeonv1.ApplyTeamRequest) (map[string]bool, error) {
	kept := map[string]bool{}
	nodes := decodeStream(req.RawYAML)
	for i := range nodes {
		if kind, _ := docHeader(&nodes[i]); kind != "CellBlueprint" {
			continue
		}
		var doc api.CellBlueprintDoc
		if err := nodes[i].Decode(&doc); err != nil {
			panic(err)
		}
		if doc.Metadata.Origin == nil {
			continue
		}
		if !slices.Contains(req.Harnesses, doc.Metadata.Name) {
			return nil, errdefs.ErrHarnessBlueprint
		}
		stored, ok := f.blueprints[blueprintKey(doc.Metadata)]
		switch {
		case !ok:
		case stored.Metadata.Origin != nil && stored.Metadata.Origin.Source == doc.Metadata.Origin.Source &&
			stored.Metadata.Origin.Path == doc.Metadata.Origin.Path:
			kept[doc.Metadata.Name] = true
		default:
			return nil, errdefs.ErrHarnessBlueprint
		}
	}
	return kept, nil
}

// ApplyHarnesses stores harness Blueprints, as kukeond does (issue #1731):
// each must carry an origin, and none may replace a Blueprint without one.
func (f *fakeClient) ApplyHarnesses(
	_ context.Context, req kukeonv1.ApplyHarnessesRequest,
) (kukeonv1.ApplyDocumentsResult, error) {
	f.writes = append(f.writes, "apply-harnesses")
	f.harnessWrites++
	var out kukeonv1.ApplyDocumentsResult
	nodes := decodeStream(req.RawYAML)
	for i := range nodes {
		var doc api.CellBlueprintDoc
		if err := nodes[i].Decode(&doc); err != nil {
			panic(err)
		}
		if doc.Kind != api.KindCellBlueprint || doc.Metadata.Origin == nil {
			return kukeonv1.ApplyDocumentsResult{}, errdefs.ErrHarnessBlueprint
		}
		if stored, ok := f.blueprints[blueprintKey(doc.Metadata)]; ok && stored.Metadata.Origin == nil {
			return kukeonv1.ApplyDocumentsResult{}, errdefs.ErrHarnessBlueprint
		}
	}
	for i := range nodes {
		kind, name := docHeader(&nodes[i])
		f.persist(kind, &nodes[i], "")
		out.Resources = append(out.Resources, kukeonv1.ApplyResourceResult{Kind: kind, Name: name, Action: "created"})
	}
	return out, nil
}

func (f *fakeClient) applyDocumentsForTeam(raw []byte, team string) (kukeonv1.ApplyDocumentsResult, error) {
	f.writes = append(f.writes, "apply-team "+team)
	f.applies++
	f.raw = raw
	f.team = team
	if f.byTeam == nil {
		f.byTeam = map[string][]byte{}
	}
	f.byTeam[team] = raw
	nodes := decodeStream(raw)
	// D6: a Team document is accepted only in the team apply for its own name,
	// and stored only when every other document applied.
	var teamDoc *yaml.Node
	for i := range nodes {
		if kind, name := docHeader(&nodes[i]); kind == "Team" {
			if name != team || teamDoc != nil {
				return kukeonv1.ApplyDocumentsResult{}, fmt.Errorf("team %q in the apply for %q: %w",
					name, team, errTeamApplyOnly)
			}
			teamDoc = &nodes[i]
		}
	}
	if err := storedShapes(nodes); err != nil {
		return kukeonv1.ApplyDocumentsResult{}, err
	}
	resources := f.resources
	if resources == nil {
		previous := f.teamBlueprintRefs(team)
		for i := range nodes {
			kind, name := docHeader(&nodes[i])
			if kind == "CellBlueprint" && f.keptHarnesses[name] {
				resources = append(resources, kukeonv1.ApplyResourceResult{Kind: kind, Name: name, Action: "unchanged"})
				continue
			}
			if kind == string(api.KindSource) && name == f.failSource {
				resources = append(resources, f.refusedSource(name))
				continue
			}
			if f.applyErr == nil && kind != "Team" {
				if kind == "CellBlueprint" && isHarness(&nodes[i]) {
					f.writes = append(f.writes, "install-harness "+name)
					f.harnessWrites++
				}
				f.persist(kind, &nodes[i], team)
			}
			resources = append(resources, kukeonv1.ApplyResourceResult{Kind: kind, Name: name, Action: "created"})
		}
		if f.prune && f.applyErr == nil {
			applied := map[string]bool{}
			for _, r := range resources {
				applied[r.Kind+"/"+r.Name] = true
			}
			kept := f.configs[:0]
			for _, cfg := range f.configs {
				if cfg.Metadata.Labels[api.LabelTeam] != team || applied["CellConfig/"+cfg.Metadata.Name] {
					kept = append(kept, cfg)
				}
			}
			f.configs = kept
			resources = append(resources, f.pruneShared(previous, applied)...)
		}
	}
	failed := slices.ContainsFunc(resources, func(r kukeonv1.ApplyResourceResult) bool {
		return r.Action == "failed" || r.Error != ""
	})
	if teamDoc != nil && f.applyErr == nil && !failed {
		stored, err := yaml.Marshal(teamDoc)
		if err != nil {
			panic(err)
		}
		f.teams[team] = stored
	}
	return kukeonv1.ApplyDocumentsResult{Resources: resources}, f.applyErr
}

// refusedSource is kukeond's per-resource failure for f.failSource.
func (f *fakeClient) refusedSource(name string) kukeonv1.ApplyResourceResult {
	return kukeonv1.ApplyResourceResult{Kind: string(api.KindSource), Name: name, Action: "failed", Error: "disk full"}
}

// errTeamApplyOnly stands in for kukeond's rejection of a Team document
// outside its own team apply.
var errTeamApplyOnly = errors.New("a Team document is applied only with kuke apply -f or kuke team apply -f")

// ApplyDocuments is the plain apply: it stores a TeamDefaults and rejects a
// Team document, as kukeond does.
func (f *fakeClient) ApplyDocuments(_ context.Context, raw []byte) (kukeonv1.ApplyDocumentsResult, error) {
	f.writes = append(f.writes, "apply")
	f.plain = append(f.plain, raw)
	nodes := decodeStream(raw)
	var resources []kukeonv1.ApplyResourceResult
	for i := range nodes {
		if kind, _ := docHeader(&nodes[i]); kind == "Team" {
			return kukeonv1.ApplyDocumentsResult{}, errTeamApplyOnly
		}
	}
	if err := storedShapes(nodes); err != nil {
		return kukeonv1.ApplyDocumentsResult{}, err
	}
	for i := range nodes {
		kind, name := docHeader(&nodes[i])
		if kind == string(api.KindSource) && name == f.failSource {
			resources = append(resources, f.refusedSource(name))
			continue
		}
		if f.applyErr == nil {
			f.persist(kind, &nodes[i], "")
		}
		resources = append(resources, kukeonv1.ApplyResourceResult{Kind: kind, Name: name, Action: "created"})
	}
	return kukeonv1.ApplyDocumentsResult{Resources: resources}, f.applyErr
}

// storedShapes is kukeond's check of what it stores (#1643): a Team whose
// entries are references, a TeamDefaults with no sources, a valid Source.
func storedShapes(nodes []yaml.Node) error {
	for i := range nodes {
		raw, err := yaml.Marshal(&nodes[i])
		if err != nil {
			panic(err)
		}
		switch kind, name := docHeader(&nodes[i]); kind {
		case "Team":
			team, decodeErr := config.DecodeTeam(bytes.NewReader(raw))
			if decodeErr != nil {
				return decodeErr
			}
			if err = config.ValidateTeam(team); err != nil {
				return err
			}
		case "TeamDefaults":
			var defaults config.TeamDefaults
			if err = config.DecodeStrict(bytes.NewReader(raw), &defaults); err != nil {
				return err
			}
			if err = config.ValidateStoredDefaults(&defaults); err != nil {
				return err
			}
		case "Source":
			var doc api.SourceDoc
			if err = config.DecodeStrict(bytes.NewReader(raw), &doc); err != nil {
				return err
			}
			if err = config.ValidateSource(name, doc.Spec); err != nil {
				return err
			}
		}
	}
	return nil
}

// storeSource stores a Source document as kukeond would.
func (f *fakeClient) storeSource(name string, spec config.SourceSpec) {
	raw, err := yaml.Marshal(api.SourceDoc{
		APIVersion: api.APIVersionV1Beta1, Kind: api.KindSource,
		Metadata: api.TeamMetadata{Name: name, Realm: config.DefaultRealm}, Spec: spec,
	})
	if err != nil {
		panic(err)
	}
	if f.sources == nil {
		f.sources = map[string][]byte{}
	}
	f.sources[name] = raw
}

func (f *fakeClient) ListSources(context.Context, string) ([]kukeonv1.GetSourceResult, error) {
	names := slices.Sorted(maps.Keys(f.sources))
	out := make([]kukeonv1.GetSourceResult, 0, len(names))
	for _, name := range names {
		out = append(out, kukeonv1.GetSourceResult{
			Exists: true, Document: f.sources[name], Summary: kukeonv1.SourceSummary{Name: name, Realm: "default"},
		})
	}
	return out, nil
}

func (f *fakeClient) GetSource(_ context.Context, ref kukeonv1.SourceRef) (kukeonv1.GetSourceResult, error) {
	raw, ok := f.sources[ref.Name]
	if !ok {
		return kukeonv1.GetSourceResult{}, nil
	}
	return kukeonv1.GetSourceResult{
		Exists: true, Document: raw, Summary: kukeonv1.SourceSummary{Name: ref.Name, Realm: "default"},
	}, nil
}

func (f *fakeClient) DeleteSource(_ context.Context, ref kukeonv1.SourceRef) (kukeonv1.DeleteSourceResult, error) {
	f.writes = append(f.writes, "delete-source "+ref.Name)
	if f.deleteSourceErr != nil {
		return kukeonv1.DeleteSourceResult{}, f.deleteSourceErr
	}
	if _, ok := f.sources[ref.Name]; !ok {
		return kukeonv1.DeleteSourceResult{}, nil
	}
	delete(f.sources, ref.Name)
	return kukeonv1.DeleteSourceResult{Deleted: true}, nil
}

func decodeStream(raw []byte) []yaml.Node {
	var nodes []yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	for {
		var node yaml.Node
		if err := decoder.Decode(&node); errors.Is(err, io.EOF) {
			return nodes
		} else if err != nil {
			panic(err)
		}
		nodes = append(nodes, node)
	}
}

func docHeader(node *yaml.Node) (string, string) {
	var doc struct {
		Kind     string `yaml:"kind"`
		Metadata struct {
			Name string `yaml:"name"`
		} `yaml:"metadata"`
	}
	if err := node.Decode(&doc); err != nil {
		panic(err)
	}
	return doc.Kind, doc.Metadata.Name
}

func (f *fakeClient) GetTeam(_ context.Context, ref kukeonv1.TeamRef) (kukeonv1.GetTeamResult, error) {
	if f.teamErr != nil {
		return kukeonv1.GetTeamResult{}, f.teamErr
	}
	raw, ok := f.teams[ref.Name]
	if !ok {
		return kukeonv1.GetTeamResult{}, nil
	}
	return kukeonv1.GetTeamResult{
		Exists: true, Document: raw, Summary: kukeonv1.TeamSummary{Name: ref.Name, Realm: "default"},
		Status: f.statuses[ref.Name], Revision: f.revision(ref.Name),
	}, nil
}

func (f *fakeClient) ListTeams(context.Context, string) ([]kukeonv1.GetTeamResult, error) {
	names := slices.Sorted(maps.Keys(f.teams))
	out := make([]kukeonv1.GetTeamResult, 0, len(names))
	for _, name := range names {
		out = append(out, kukeonv1.GetTeamResult{
			Exists: true, Document: f.teams[name], Summary: kukeonv1.TeamSummary{Name: name, Realm: "default"},
		})
	}
	return out, nil
}

func (f *fakeClient) GetTeamDefaults(_ context.Context, realm string) (kukeonv1.GetTeamDefaultsResult, error) {
	if f.defaults == nil {
		return kukeonv1.GetTeamDefaultsResult{Realm: realm}, nil
	}
	return kukeonv1.GetTeamDefaultsResult{Exists: true, Realm: realm, Document: f.defaults}, nil
}

// teamBlueprintRefs lists the realm/name of each blueprint team's stored
// configs reference.
func (f *fakeClient) teamBlueprintRefs(team string) []string {
	var out []string
	for _, cfg := range f.configs {
		if team == "" || cfg.Metadata.Labels[api.LabelTeam] == team {
			ref := cfg.Spec.Blueprint
			out = append(out, ref.Realm+"/"+ref.Name)
		}
	}
	return out
}

// pruneShared removes the shared blueprints the team referenced before the
// apply, did not apply, and no stored config references any more, as
// kukeond's per-team prune does.
func (f *fakeClient) pruneShared(previous []string, applied map[string]bool) []kukeonv1.ApplyResourceResult {
	inUse := f.teamBlueprintRefs("")
	var out []kukeonv1.ApplyResourceResult
	for _, key := range previous {
		stored, ok := f.blueprints[key]
		if !ok || stored.Metadata.Labels[api.LabelShared] != "true" || stored.Metadata.Origin != nil ||
			applied["CellBlueprint/"+stored.Metadata.Name] || slices.Contains(inUse, key) {
			continue
		}
		delete(f.blueprints, key)
		out = append(out, kukeonv1.ApplyResourceResult{
			Kind: "CellBlueprint", Name: stored.Metadata.Name, Action: "pruned",
			Details: map[string]string{"realm": stored.Metadata.Realm},
		})
	}
	return out
}

func composition(t *testing.T, harness string, bindings []config.SecretBinding) *compose.Result {
	t.Helper()
	return compositionFor(t, harness, bindings, inheritingTeam("root"))
}

func compositionFor(t *testing.T, harness string, bindings []config.SecretBinding, team *config.Team) *compose.Result {
	t.Helper()
	cfg := &config.TeamDefaults{APIVersion: config.APIVersion, Kind: config.KindTeamDefaults, Spec: config.Spec{
		Defaults: config.Defaults{
			Sources: []config.Source{
				{
					Name:      "kukeon",
					URL:       "github.com/eminwux/kukeon",
					Branch:    "main",
					ClonePath: "/home/user/kukeon-src",
				},
			},
			Roles:     []config.Role{{Name: "majordomo", Source: "kukeon", Path: "team/roles/majordomo"}},
			Harnesses: []config.Harness{{Name: harness}},
		}, Secrets: bindings,
	}}
	result, err := composeT(t,
		cfg,
		team,
		compose.Options{Sources: sourceFS()},
	)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestBaseMajordomoHasNoSecretPrerequisite(t *testing.T) {
	f := newFake()
	if _, err := applyMissing(t.Context(), f, composition(t, "codex", nil)); err != nil {
		t.Fatal(err)
	}
	if f.lookups != 0 || f.creates != 0 || f.applies != 1 || f.team != "root" {
		t.Fatalf("unexpected calls: %+v", f)
	}
	if strings.Contains(string(f.raw), "gh-token") || strings.Contains(string(f.raw), "kind: Cell\n") {
		t.Fatal("unexpected credential or cell resource")
	}
}

func binding(source *config.SecretSource) config.SecretBinding {
	return config.SecretBinding{
		Name:      "openrouter-api-key",
		EnvName:   "OPENROUTER_API_KEY",
		SecretRef: config.SecretRef{Name: "provider-account", Realm: "auth", Space: "shared", Stack: "operators"},
		Source:    source,
	}
}

func metadata(ref config.SecretRef) api.SecretMetadata {
	return api.SecretMetadata{Name: ref.Name, Realm: ref.Realm, Space: ref.Space, Stack: ref.Stack, Cell: ref.Cell}
}

func TestSecretReuseCreationAndRerun(t *testing.T) {
	for _, mode := range []string{"existing", "env", "file", "concurrent"} {
		t.Run(mode, func(t *testing.T) {
			const value = "credential-must-never-appear"
			t.Setenv("INIT_TEST_TOKEN", value)
			b := binding(&config.SecretSource{Env: "INIT_TEST_TOKEN"})
			f := newFake()
			if mode == "existing" {
				f.secrets[metadata(b.SecretRef)] = "keep-old"
				b.Source = &config.SecretSource{File: "/does/not/exist"}
			}
			if mode == "file" {
				path := filepath.Join(t.TempDir(), "token")
				if err := os.WriteFile(path, []byte(value+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				b.Source = &config.SecretSource{File: path}
			}
			if mode == "concurrent" {
				f.competeAt = 2
			}
			result := composition(t, "opencode", []config.SecretBinding{b})
			// Duplicate requirements across containers must create the identity once.
			result.Pairs[0].Secrets = append(result.Pairs[0].Secrets, result.Pairs[0].Secrets[0])
			for range 2 {
				if _, err := applyMissing(t.Context(), f, result); err != nil {
					t.Fatal(err)
				}
			}
			wantCreates := 1
			want := value
			if mode == "existing" {
				wantCreates = 0
				want = "keep-old"
			}
			if mode == "concurrent" {
				wantCreates = 0
				want = "concurrent-value"
			}
			if f.creates != wantCreates || f.secrets[metadata(b.SecretRef)] != want || f.applies != 2 {
				t.Fatalf(
					"creates=%d value changed=%v applies=%d",
					f.creates,
					f.secrets[metadata(b.SecretRef)] != want,
					f.applies,
				)
			}
			// The stored Team records where the value comes from, never the
			// value; the composed documents carry neither.
			if strings.Contains(string(f.raw), value) ||
				strings.Contains(composedStream(t, f.raw), "INIT_TEST_TOKEN") ||
				strings.Contains(string(f.raw), "kind: Secret") {
				t.Fatal("credential/source leaked into apply stream")
			}
		})
	}
}

func TestMissingSecretWarnsAndStillApplies(t *testing.T) {
	b := binding(nil)
	f := newFake()
	result := composition(t, "opencode", []config.SecretBinding{b})
	// The same runtime identity required twice is reported once.
	result.Pairs[0].Secrets = append(result.Pairs[0].Secrets, result.Pairs[0].Secrets[0])
	missing, err := applyMissing(t.Context(), f, result)
	want := "provider-account  →  kuke create secret provider-account --realm auth --space shared --stack operators --from-file /path/to/token"
	if err != nil || len(missing) != 1 || missing[0] != want || f.applies != 1 || f.creates != 0 {
		t.Fatalf("missing=%q err=%v creates=%d applies=%d", missing, err, f.creates, f.applies)
	}
}

func TestFailuresNeverApplyDependentResourcesOrLeakCredentials(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		setup      func(*testing.T, *fakeClient, *config.SecretBinding)
	}{
		{"lookup-permission", "daemon rejected", func(_ *testing.T, f *fakeClient, _ *config.SecretBinding) {
			f.lookupErr = errors.New("permission denied: sensitive-value")
		}},
		{"lookup-transport", "transport", func(_ *testing.T, f *fakeClient, _ *config.SecretBinding) { f.lookupErr = io.EOF }},
		{"create", "not retried", func(_ *testing.T, f *fakeClient, _ *config.SecretBinding) {
			f.createErr = errors.New("sensitive-value")
		}},
		{"missing-env", "missing or empty", func(t *testing.T, _ *fakeClient, _ *config.SecretBinding) { t.Setenv("INIT_TEST_TOKEN", "") }},
		{"missing-file", "cannot read", func(_ *testing.T, _ *fakeClient, b *config.SecretBinding) {
			b.Source = &config.SecretSource{File: "/absent/token"}
		}},
		{"missing-parent", "required stack", func(_ *testing.T, f *fakeClient, _ *config.SecretBinding) { f.missingStack = true }},
		{"ping", "connection/preflight", func(_ *testing.T, f *fakeClient, _ *config.SecretBinding) { f.pingErr = io.EOF }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("INIT_TEST_TOKEN", "sensitive-value")
			f := newFake()
			b := binding(&config.SecretSource{Env: "INIT_TEST_TOKEN"})
			tc.setup(t, f, &b)
			_, err := applyMissing(t.Context(), f, composition(t, "opencode", []config.SecretBinding{b}))
			if err == nil || !strings.Contains(err.Error(), tc.want) ||
				strings.Contains(err.Error(), "sensitive-value") ||
				f.applies != 0 {
				t.Fatalf("err=%v applies=%d", err, f.applies)
			}
			if tc.name == "create" && f.creates != 1 {
				t.Fatal("create was retried")
			}
			if tc.name != "create" && f.creates != 0 {
				t.Fatal("preflight mutated daemon")
			}
		})
	}
}

func TestCreateWriteFailureThenRerunReusesSecret(t *testing.T) {
	t.Setenv("INIT_TEST_TOKEN", "first-value")
	f := newFake()
	f.createErr = io.EOF
	b := binding(&config.SecretSource{Env: "INIT_TEST_TOKEN"})
	result := composition(t, "opencode", []config.SecretBinding{b})
	if _, err := applyMissing(t.Context(), f, result); err == nil {
		t.Fatal("expected error")
	}
	f.createErr = nil
	t.Setenv("INIT_TEST_TOKEN", "replacement-value")
	if _, err := applyMissing(t.Context(), f, result); err != nil {
		t.Fatal(err)
	}
	if f.creates != 1 || f.secrets[metadata(b.SecretRef)] != "first-value" {
		t.Fatal("rerun rotated an accepted secret")
	}
}

func TestAllSecretsPreflightBeforeAnyCreate(t *testing.T) {
	t.Setenv("INIT_TEST_TOKEN", "value")
	f := newFake()
	result := composition(t, "opencode", []config.SecretBinding{binding(&config.SecretSource{Env: "INIT_TEST_TOKEN"})})
	result.Pairs[0].Secrets = append(
		result.Pairs[0].Secrets,
		compose.SecretRequirement{Reference: config.SecretRef{Name: "other", Realm: "auth"}},
	)
	result.Pairs[0].Secrets[1].Source = &config.SecretSource{Env: "INIT_TEST_EMPTY"}
	t.Setenv("INIT_TEST_EMPTY", "")
	if _, err := applyMissing(t.Context(), f, result); err == nil || f.creates != 0 || f.applies != 0 {
		t.Fatalf("preflight did not gate writes: %v", err)
	}
}

func TestApplyOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name      string
		resources []kukeonv1.ApplyResourceResult
		err       error
		want      string
	}{
		{name: "rpc", err: io.EOF, want: "apply RPC failed"},
		{name: "total", resources: []kukeonv1.ApplyResourceResult{{Action: "failed", Error: "invalid blueprint"}, {Action: "failed", Error: "missing config"}}, want: "0 accepted, 2 failures"},
		{name: "partial", resources: []kukeonv1.ApplyResourceResult{{Action: "created"}, {Action: "failed", Error: "bad config"}}, want: "1 accepted, 1 failures"},
		{name: "missing-replies", resources: []kukeonv1.ApplyResourceResult{}, want: "incomplete apply response"},
		{name: "pruned", resources: []kukeonv1.ApplyResourceResult{{Action: "updated"}, {Action: "pruned"}, {Kind: "Team", Action: "created"}}},
		{name: "prune-failure", resources: []kukeonv1.ApplyResourceResult{{Action: "updated"}, {Action: "unchanged"}, {Action: "failed", Error: "prune denied"}}, want: "prune denied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			f.resources, f.applyErr = tc.resources, tc.err
			_, err := applyMissing(t.Context(), f, composition(t, "codex", nil))
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v want=%s", err, tc.want)
			}
		})
	}
}

// TestApplyReportsResourceWarnings: a resource kukeond applied with a
// warning (a login identity another role's Config uses, issue #1789) is
// reported in the team's result instead of being dropped.
func TestApplyReportsResourceWarnings(t *testing.T) {
	const warning = `config "proj-pm-codex": volume "dev-state" is also the login identity of role proj/dev`
	f := newFake()
	f.resources = []kukeonv1.ApplyResourceResult{
		{Kind: "CellConfig", Name: "proj-pm-codex", Action: "updated", Warnings: []string{warning}},
		{Kind: "Team", Action: "created"},
	}
	out, err := apply(t.Context(), f, composition(t, "codex", nil))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(out.warnings, []string{warning}) {
		t.Fatalf("warnings = %q, want %q", out.warnings, warning)
	}
	if slices.Contains(out.notes, warning) {
		t.Fatalf("warning also reported as a note: %q", out.notes)
	}
}

func TestSecretErrorsClassifyNetworkAndShutdown(t *testing.T) {
	for _, err := range []error{&net.OpError{Op: "read", Net: "unix", Err: io.EOF}, rpc.ErrShutdown, context.Canceled} {
		got := requestError("lookup", "secret token", err)
		if !strings.Contains(got.Error(), "transport") || !errors.Is(got, errdefs.ErrDaemonTransport) {
			t.Fatal("transport not identified")
		}
	}
	// An outdated daemon keeps its sentinel; any other remote error is
	// reported by class only, its text dropped.
	outdated := requestError("lookup", "team kuke", fmt.Errorf("x: %w", errdefs.ErrDaemonMethodUnsupported))
	if !errors.Is(outdated, errdefs.ErrDaemonMethodUnsupported) {
		t.Fatalf("outdated daemon not identified: %v", outdated)
	}
	rejected := requestError("lookup", "team kuke", errors.New("remote says SECRET"))
	if strings.Contains(rejected.Error(), "SECRET") || errors.Is(rejected, errdefs.ErrDaemonTransport) {
		t.Fatalf("rejected request kept remote text or misclassified: %v", rejected)
	}
}

func TestSecretScopesRemainExplicit(t *testing.T) {
	for _, ref := range []config.SecretRef{
		{Name: "provider", Realm: "auth"},
		{Name: "provider", Realm: "auth", Space: "shared"},
		{Name: "provider", Realm: "auth", Space: "shared", Stack: "operators", Cell: "parent"},
	} {
		t.Run(fmt.Sprintf("%+v", ref), func(t *testing.T) {
			f := newFake()
			b := binding(nil)
			b.SecretRef = ref
			missing, err := applyMissing(t.Context(), f, composition(t, "opencode", []config.SecretBinding{b}))
			if err != nil || f.creates != 0 || len(missing) != 1 {
				t.Fatalf("missing=%v err=%v creates=%d", missing, err, f.creates)
			}
			if ref.Cell != "" {
				if !strings.Contains(missing[0], "no --cell flag") {
					t.Fatal(missing[0])
				}
			} else {
				if !strings.Contains(missing[0], "--realm auth") {
					t.Fatal(missing[0])
				}
				if ref.Stack == "" && strings.Contains(missing[0], "--stack") {
					t.Fatal("invented stack scope")
				}
			}
			f.secrets[metadata(ref)] = "preserved"
			if missing, err = applyMissing(t.Context(), f, composition(t, "opencode", []config.SecretBinding{b})); err != nil {
				t.Fatal(err)
			}
			if f.creates != 0 || len(missing) != 0 {
				t.Fatal("rotated scoped credential or kept reporting it missing")
			}
		})
	}
}

// composedStream is an apply stream without its Team document: the documents
// composed from the declaration.
func composedStream(t *testing.T, raw []byte) string {
	t.Helper()
	var out []string
	for _, node := range decodeStream(raw) {
		if kind, _ := docHeader(&node); kind == "Team" {
			continue
		}
		encoded, err := yaml.Marshal(&node)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(encoded))
	}
	return strings.Join(out, "---\n")
}

// realmDocument returns the Realm document of an apply stream, if it has one.
func realmDocument(t *testing.T, raw []byte) (api.RealmDoc, bool) {
	t.Helper()
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	for {
		var node yaml.Node
		if err := decoder.Decode(&node); errors.Is(err, io.EOF) {
			return api.RealmDoc{}, false
		} else if err != nil {
			t.Fatal(err)
		}
		var doc api.RealmDoc
		if err := node.Decode(&doc); err != nil {
			t.Fatal(err)
		}
		if doc.Kind == api.KindRealm {
			return doc, true
		}
	}
}

// TestDefaultIdentityIsWrittenOnce is the application side of issue #1548: a
// slot the team's Configs leave to the scope defaults gets a Realm default the
// first time, and never again — so the default the operator changes later is
// the one every Config inherits, with no re-render.
func TestDefaultIdentityIsWrittenOnce(t *testing.T) {
	const slot = "openrouter-api-key"
	result := composition(t, "opencode", nil)
	if len(result.DefaultSecrets) != 1 || result.DefaultSecrets[0].Slot != slot {
		t.Fatalf("precondition: default secrets = %+v", result.DefaultSecrets)
	}
	if fill, filled := result.Pairs[0].Config.Spec.Secrets[slot]; filled {
		t.Fatalf("precondition: the Config fills the slot itself: %+v", fill)
	}

	f := newFake()
	// What the Realm already carries must survive the apply that adds a default.
	f.realmCreds = []api.RegistryCredentials{
		{ServerAddress: "ghcr.io", SecretRef: &api.ContainerSecretRef{Name: "registry-ghcr-io", Realm: "default"}},
	}
	f.realmDefaults = &api.ScopeDefaults{
		Values: map[string]string{"REGION": "eu"},
		Secrets: map[string]api.CellConfigSecretFill{
			"other": {SecretRef: &api.ContainerSecretRef{Name: "o", Realm: "default"}},
		},
	}
	missing, err := applyMissing(t.Context(), f, result)
	if err != nil {
		t.Fatal(err)
	}
	realm, written := realmDocument(t, f.raw)
	if !written {
		t.Fatalf("no Realm document in the first apply:\n%s", f.raw)
	}
	fill := realm.Spec.Defaults.Secrets[slot]
	if realm.Metadata.Name != "default" || fill.SecretRef == nil || fill.SecretRef.Name != slot ||
		fill.SecretRef.Realm != "default" {
		t.Fatalf("realm default = %+v", realm.Spec.Defaults)
	}
	if realm.Spec.Defaults.Values["REGION"] != "eu" || realm.Spec.Defaults.Secrets["other"].SecretRef.Name != "o" ||
		realm.Spec.Namespace != "default.kukeon.io" || len(realm.Spec.RegistryCredentials) != 1 ||
		realm.Spec.RegistryCredentials[0].SecretRef == nil ||
		realm.Spec.RegistryCredentials[0].SecretRef.Name != "registry-ghcr-io" {
		t.Fatalf("the Realm's existing spec was not carried: %+v", realm.Spec)
	}
	// The Secret behind the new default does not exist yet: say how to create it.
	if len(missing) != 1 || !strings.Contains(missing[0], "kuke create secret "+slot+" --realm default") {
		t.Fatalf("missing = %q", missing)
	}

	// Applied: the next run finds the default and leaves the Realm alone. The
	// default is the one this team wrote, so its Secret is still the team's:
	// still missing, it is still reported.
	if missing, err = applyMissing(t.Context(), f, result); err != nil {
		t.Fatal(err)
	}
	if _, written = realmDocument(t, f.raw); written {
		t.Fatalf("the Realm default was written a second time:\n%s", f.raw)
	}
	if len(missing) != 1 || !strings.Contains(missing[0], "kuke create secret "+slot+" --realm default") {
		t.Fatalf("second run: missing = %q, want the team's own default Secret reported", missing)
	}

	// The operator points the default at another, stored identity.
	// Re-running keeps it, and no longer asks for the Secret the first
	// default named. (A default naming no stored Secret is reported missing:
	// TestInheritedDefaultThatDoesNotExistIsMissing.)
	f.realmDefaults.Secrets[slot] = api.CellConfigSecretFill{
		SecretRef: &api.ContainerSecretRef{Name: "work-account", Realm: "default"},
	}
	f.secrets[api.SecretMetadata{Name: "work-account", Realm: "default"}] = "token"
	if missing, err = applyMissing(t.Context(), f, result); err != nil {
		t.Fatal(err)
	}
	if _, written = realmDocument(t, f.raw); written || len(missing) != 0 {
		t.Fatalf("an operator's default was not respected: written=%v missing=%q", written, missing)
	}
	if f.realmDefaults.Secrets[slot].SecretRef.Name != "work-account" {
		t.Fatalf("realm default = %+v", f.realmDefaults.Secrets[slot])
	}
	// The Config still has no fill: it inherits whatever the default is.
	if composed := composedStream(t, f.raw); strings.Contains(composed, "work-account") ||
		strings.Contains(composed, "secretRef:") {
		t.Fatalf("an identity was baked into the Configs:\n%s", f.raw)
	}

	// A default at a deeper level counts too: nothing is added to the Realm.
	g := newFake()
	g.stackDefaults = &api.ScopeDefaults{Secrets: map[string]api.CellConfigSecretFill{
		slot: {SecretRef: &api.ContainerSecretRef{Name: "stack-account", Realm: "default"}},
	}}
	g.secrets[api.SecretMetadata{Name: "stack-account", Realm: "default"}] = "token"
	if missing, err = applyMissing(t.Context(), g, result); err != nil {
		t.Fatal(err)
	}
	if _, written = realmDocument(t, g.raw); written || len(missing) != 0 || g.realmDefaults != nil {
		t.Fatalf("a Stack default did not stop the Realm default: written=%v missing=%q", written, missing)
	}
}

// TestMissingGitIdentityHint: a missing git.identityRef Secret — on a Config or
// on one of its repo fills — is reported with the `--connector git` command
// that creates a tagged identity the render accepts; a missing credential named
// directly keeps the plain ssh-key form.
func TestMissingGitIdentityHint(t *testing.T) {
	identity := &api.ContainerSecretRef{Name: "bot-key", Realm: "default", Stack: "team"}
	repoIdentity := &api.ContainerSecretRef{Name: "repo-key", Realm: "default"}
	plainKey := &api.ContainerSecretRef{Name: "plain-key", Realm: "default"}
	result := &compose.Result{
		Pairs: []compose.Pair{{Config: &api.CellConfigDoc{Spec: api.CellConfigSpec{
			Git: &api.ContainerGit{IdentityRef: identity},
			Repos: map[string]api.CellConfigRepoFill{
				"project": {Git: &api.RepoGit{IdentityRef: repoIdentity}},
				"other":   {Git: &api.RepoGit{Credential: &api.GitCredential{SecretRef: plainKey}}},
			},
		}}}},
	}
	missing, err := missingGitSecrets(t.Context(), newFake(), result)
	if err != nil {
		t.Fatal(err)
	}
	lines := map[string]string{}
	for _, line := range missing {
		name, _, _ := strings.Cut(line, "  →  ")
		lines[name] = line
	}
	for name, want := range map[string]string{
		"bot-key":  "kuke create secret bot-key --realm default --stack team --connector git --type ssh-key",
		"repo-key": "kuke create secret repo-key --realm default --connector git --type ssh-key",
	} {
		if !strings.Contains(lines[name], want) || !strings.Contains(lines[name], "--hosts ") {
			t.Errorf("%s hint = %q, want it to contain %q and --hosts", name, lines[name], want)
		}
	}
	plain := lines["plain-key"]
	if !strings.Contains(plain, "kuke create secret plain-key --realm default --type ssh-key") ||
		strings.Contains(plain, "--connector") {
		t.Errorf("plain-key hint = %q, want the untagged credential form", plain)
	}
	if len(missing) != 3 {
		t.Errorf("missing = %q, want three lines", missing)
	}
}

// TestNoGitIdentityHint is AC13: a team that clones over SSH, with no git
// identity named by its Configs or by the Realm, Space or Stack defaults, is
// told once how to store one; a team that has one, or clones nothing over SSH,
// is told nothing.
func TestNoGitIdentityHint(t *testing.T) {
	identity := &api.ContainerSecretRef{Name: "git-ssh", Realm: "default"}
	gitDefault := &api.ScopeDefaults{Git: &api.ContainerGit{IdentityRef: identity}}
	for _, tc := range []struct {
		name   string
		ssh    bool
		setup  func(*fakeClient, *compose.Result)
		hinted bool
	}{
		{"ssh, no identity", true, func(*fakeClient, *compose.Result) {}, true},
		{"no ssh source", false, func(*fakeClient, *compose.Result) {}, false},
		{"realm default", true, func(f *fakeClient, _ *compose.Result) { f.realmDefaults = gitDefault }, false},
		{"space default", true, func(f *fakeClient, _ *compose.Result) {
			f.spaceDefaults = &api.SpaceDefaults{Git: gitDefault.Git}
		}, false},
		{"stack default", true, func(f *fakeClient, _ *compose.Result) { f.stackDefaults = gitDefault }, false},
		{"team identity", true, func(_ *fakeClient, r *compose.Result) {
			r.Pairs[0].Config.Spec.Git = &api.ContainerGit{IdentityRef: identity}
		}, false},
		// A default that sets other git fields but names no identity is none.
		{"realm git without identity", true, func(f *fakeClient, _ *compose.Result) {
			f.realmDefaults = &api.ScopeDefaults{Git: &api.ContainerGit{Author: &api.GitIdentity{Name: "A", Email: "a@x"}}}
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := composition(t, "codex", nil)
			if tc.ssh {
				result.SSHSources = []string{"agents"}
			}
			f := newFake()
			tc.setup(f, result)
			out, err := apply(t.Context(), f, result)
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			for _, note := range out.notes {
				if note == "no git identity is set; run kuke connector import git --default" {
					count++
				}
			}
			if want := map[bool]int{true: 1, false: 0}[tc.hinted]; count != want {
				t.Fatalf("hint printed %d times, want %d: %v", count, want, out.notes)
			}
		})
	}
}

// TestDefaultIdentityPrefersAStoredSecret is issue #1894: a slot whose runtime
// secret differs from the slot's own name (the github slot github-token, whose
// runtime secret is gh-token) gets a Realm default naming the Secret that is
// stored. The runtime secret wins when it exists; else the identity
// `kuke connector import` and the web UI store under the slot's name; with
// neither, the runtime secret, which the operator can still create.
func TestDefaultIdentityPrefersAStoredSecret(t *testing.T) {
	const slot, runtime = "github-token", "gh-token"
	result := &compose.Result{
		Scope: compose.Scope{Realm: "default", Space: "default", Stack: "default"},
		DefaultSecrets: []compose.DefaultSecret{
			{Slot: slot, Reference: config.SecretRef{Name: runtime, Realm: "default"}},
		},
	}
	stored := func(names ...string) *fakeClient {
		f := newFake()
		for _, name := range names {
			f.secrets[api.SecretMetadata{Name: name, Realm: "default"}] = "token"
		}
		return f
	}
	for _, tc := range []struct {
		name, want string
		stored     []string
		inherited  bool
	}{
		{name: "runtime secret stored", stored: []string{runtime, slot}, want: runtime},
		{name: "only the identity stored", stored: []string{slot}, want: slot, inherited: true},
		{name: "nothing stored", want: runtime},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, inherited, _, err := secretDefaultsDocument(t.Context(), stored(tc.stored...), result, false)
			if err != nil {
				t.Fatal(err)
			}
			var realm api.RealmDoc
			if err = yaml.Unmarshal(raw, &realm); err != nil {
				t.Fatal(err)
			}
			fill := realm.Spec.Defaults.Secrets[slot]
			if fill.SecretRef == nil || fill.SecretRef.Name != tc.want || fill.SecretRef.Realm != "default" {
				t.Fatalf("realm default = %+v, want %s", fill.SecretRef, tc.want)
			}
			// A default naming the stored identity stands in for the team's
			// runtime secret: that one is not reported missing.
			if ref, ok := inherited[slot]; ok != tc.inherited || (ok && ref.Name != slot) {
				t.Fatalf("inherited = %+v", inherited)
			}
		})
	}
}

// TestInheritedDefaultThatDoesNotExistIsMissing is issue #1897: a slot a
// scope default already fills with another Secret than the team's runtime one
// is not created, but when the Secret the default names does not exist the
// apply reports it missing, since the cells that use it cannot be created. A
// default naming a stored identity reports nothing.
func TestInheritedDefaultThatDoesNotExistIsMissing(t *testing.T) {
	const slot = "github-token"
	runtime := config.SecretRef{Name: "gh-token", Realm: "default"}
	dangling := config.SecretRef{Name: "old-github", Realm: "default"}
	required := compose.SecretRequirement{
		Destination: api.BlueprintSecretSlot{Name: slot}, Reference: runtime, Default: true,
	}
	result := &compose.Result{Pairs: []compose.Pair{
		{Role: "dev", Secrets: []compose.SecretRequirement{required}},
		{Role: "pm", Secrets: []compose.SecretRequirement{required}},
	}}
	inherited := map[string]config.SecretRef{slot: dangling}

	f := newFake()
	_, missing, err := prepareSecrets(t.Context(), f, result, "kuke team update web", inherited)
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || !strings.HasPrefix(missing[0], "old-github") {
		t.Fatalf("missing = %v, want the dangling default once", missing)
	}

	f.secrets[api.SecretMetadata{Name: dangling.Name, Realm: "default"}] = "token"
	if _, missing, err = prepareSecrets(t.Context(), f, result, "kuke team update web", inherited); err != nil ||
		len(missing) != 0 {
		t.Fatalf("stored default: missing = %v, err = %v; want none", missing, err)
	}
}
