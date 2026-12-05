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

package cli_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/user"
	"slices"
	"sync"
	"testing"

	"github.com/eminwux/kukeon/internal/connector/hostlogin"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/team/cli"
	"github.com/eminwux/kukeon/internal/team/initialize"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/config"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

// store stands in for kukeond: the stored Teams, TeamDefaults and Configs,
// the default scope, and a log of every write.
type store struct {
	kukeonv1.FakeClient

	teams    map[string][]byte
	statuses map[string][]byte
	sources  map[string][]byte
	defaults []byte
	configs  []api.CellConfigDoc
	// writes counts every call that changes daemon state.
	writes int
	// applied is the last ApplyDocuments or ApplyTeam body.
	applied []byte
	team    string
	closed  bool
	// volumes are the stored Volumes, by name: the host login identities
	// --identity CONNECTOR=host links (issue #1878).
	volumes map[string]api.VolumeDoc
	// blueprints are the stored CellBlueprints by name: the installed
	// harnesses (issue #1731).
	blueprints map[string]api.CellBlueprintDoc
}

// shipped renders the harnesses of this repository once per test binary, as
// kuke team init installs them.
//
//nolint:gochecknoglobals // rendered once per test binary, read-only.
var shipped = sync.OnceValues(func() ([]initialize.RenderedHarness, error) {
	return initialize.RenderHarnesses(os.DirFS("../../.."), config.KukeonSourceName, "", nil)
})

func newStore() *store {
	s := &store{
		teams: map[string][]byte{}, statuses: map[string][]byte{}, sources: map[string][]byte{},
		volumes: map[string]api.VolumeDoc{}, blueprints: map[string]api.CellBlueprintDoc{},
	}
	rendered, err := shipped()
	if err != nil {
		panic(err)
	}
	for _, h := range rendered {
		s.blueprints[h.Name] = *h.Blueprint
	}
	return s
}

// ApplyHarnesses stores harness Blueprints, as kukeond does.
func (s *store) ApplyHarnesses(
	_ context.Context, req kukeonv1.ApplyHarnessesRequest,
) (kukeonv1.ApplyDocumentsResult, error) {
	s.writes++
	var out kukeonv1.ApplyDocumentsResult
	decoder := yaml.NewDecoder(bytes.NewReader(req.RawYAML))
	for {
		var doc api.CellBlueprintDoc
		if err := decoder.Decode(&doc); errors.Is(err, io.EOF) {
			return out, nil
		} else if err != nil {
			return kukeonv1.ApplyDocumentsResult{}, err
		}
		s.blueprints[doc.Metadata.Name] = doc
		out.Resources = append(out.Resources, kukeonv1.ApplyResourceResult{
			Kind: string(api.KindCellBlueprint), Name: doc.Metadata.Name, Action: "created",
		})
	}
}

func (s *store) SameHost(context.Context) (bool, error) { return true, nil }

func (s *store) GetVolume(_ context.Context, doc api.VolumeDoc) (kukeonv1.GetVolumeResult, error) {
	got, ok := s.volumes[doc.Metadata.Name]
	if !ok {
		return kukeonv1.GetVolumeResult{}, errdefs.ErrVolumeNotFound
	}
	return kukeonv1.GetVolumeResult{Volume: got, MetadataExists: true}, nil
}

func (s *store) CreateVolume(_ context.Context, doc api.VolumeDoc) (kukeonv1.CreateVolumeResult, error) {
	s.writes++
	s.volumes[doc.Metadata.Name] = doc
	return kukeonv1.CreateVolumeResult{Volume: doc}, nil
}

// storeSource stores a Source document as kukeond would.
func (s *store) storeSource(t *testing.T, name string, spec config.SourceSpec) {
	t.Helper()
	raw, err := yaml.Marshal(api.SourceDoc{
		APIVersion: api.APIVersionV1Beta1, Kind: api.KindSource,
		Metadata: api.TeamMetadata{Name: name, Realm: "default"}, Spec: spec,
	})
	if err != nil {
		t.Fatal(err)
	}
	s.sources[name] = raw
}

func (s *store) sourceResult(name string) kukeonv1.GetSourceResult {
	return kukeonv1.GetSourceResult{
		Exists: true, Document: s.sources[name], Summary: kukeonv1.SourceSummary{Name: name, Realm: "default"},
	}
}

func (s *store) GetSource(_ context.Context, ref kukeonv1.SourceRef) (kukeonv1.GetSourceResult, error) {
	if _, ok := s.sources[ref.Name]; !ok {
		return kukeonv1.GetSourceResult{}, nil
	}
	return s.sourceResult(ref.Name), nil
}

func (s *store) ListSources(context.Context, string) ([]kukeonv1.GetSourceResult, error) {
	out := make([]kukeonv1.GetSourceResult, 0, len(s.sources))
	for _, name := range slices.Sorted(maps.Keys(s.sources)) {
		out = append(out, s.sourceResult(name))
	}
	return out, nil
}

// StageGitFetch stages nothing: no Source of these tests names an identity.
func (s *store) StageGitFetch(context.Context, kukeonv1.GitFetchRequest) (kukeonv1.StageGitFetchResult, error) {
	return kukeonv1.StageGitFetchResult{}, nil
}

func (s *store) ReleaseGitFetch(context.Context, string) error { return nil }

func (s *store) Close() error               { s.closed = true; return nil }
func (s *store) Ping(context.Context) error { return nil }

func (s *store) ListRealms(context.Context) ([]api.RealmDoc, error) {
	return []api.RealmDoc{
		{Metadata: api.RealmMetadata{Name: "default"}, Spec: api.RealmSpec{Namespace: "default.kukeon.io"}},
	}, nil
}

func (s *store) ListSpaces(context.Context, string) ([]api.SpaceDoc, error) {
	return []api.SpaceDoc{{Metadata: api.SpaceMetadata{Name: "default"}}}, nil
}

func (s *store) ListStacks(context.Context, string, string) ([]api.StackDoc, error) {
	return []api.StackDoc{{
		Metadata: api.StackMetadata{Name: "default"},
		Spec:     api.StackSpec{ID: "default", RealmID: "default", SpaceID: "default"},
	}}, nil
}

func (s *store) ListCells(context.Context, string, string, string) ([]api.CellDoc, error) {
	return nil, nil
}

func (s *store) GetSecret(context.Context, api.SecretDoc) (kukeonv1.GetSecretResult, error) {
	return kukeonv1.GetSecretResult{}, nil
}

func (s *store) CreateSecret(context.Context, api.SecretDoc) (kukeonv1.CreateSecretResult, error) {
	s.writes++
	return kukeonv1.CreateSecretResult{Created: true}, nil
}

func (s *store) GetBlueprint(_ context.Context, doc api.CellBlueprintDoc) (kukeonv1.GetBlueprintResult, error) {
	got, ok := s.blueprints[doc.Metadata.Name]
	if !ok {
		return kukeonv1.GetBlueprintResult{}, nil
	}
	return kukeonv1.GetBlueprintResult{Blueprint: got, MetadataExists: true}, nil
}

func (s *store) ListConfigs(context.Context, string, string, string) ([]api.CellConfigDoc, error) {
	return s.configs, nil
}

func (s *store) GetConfig(context.Context, api.CellConfigDoc) (kukeonv1.GetConfigResult, error) {
	return kukeonv1.GetConfigResult{}, nil
}

func (s *store) GetTeam(_ context.Context, ref kukeonv1.TeamRef) (kukeonv1.GetTeamResult, error) {
	raw, ok := s.teams[ref.Name]
	if !ok {
		return kukeonv1.GetTeamResult{}, nil
	}
	return kukeonv1.GetTeamResult{
		Exists: true, Document: raw, Summary: kukeonv1.TeamSummary{Name: ref.Name, Realm: "default"},
		Status: s.statuses[ref.Name], Revision: s.revision(ref.Name),
	}, nil
}

func (s *store) ListTeams(context.Context, string) ([]kukeonv1.GetTeamResult, error) {
	var out []kukeonv1.GetTeamResult
	for name, raw := range s.teams {
		out = append(out, kukeonv1.GetTeamResult{
			Exists: true, Document: raw, Summary: kukeonv1.TeamSummary{Name: name, Realm: "default"},
		})
	}
	return out, nil
}

func (s *store) GetTeamDefaults(context.Context, string) (kukeonv1.GetTeamDefaultsResult, error) {
	if s.defaults == nil {
		return kukeonv1.GetTeamDefaultsResult{Realm: "default"}, nil
	}
	return kukeonv1.GetTeamDefaultsResult{Exists: true, Realm: "default", Document: s.defaults}, nil
}

func (s *store) ApplyDocuments(_ context.Context, raw []byte) (kukeonv1.ApplyDocumentsResult, error) {
	return s.apply(raw, "")
}

func (s *store) revision(name string) string {
	return string(s.teams[name]) + "|" + string(s.statuses[name])
}

func (s *store) ApplyTeam(
	_ context.Context, req kukeonv1.ApplyTeamRequest,
) (kukeonv1.ApplyDocumentsResult, error) {
	if req.IfRevision != "" && s.revision(req.Team) != req.IfRevision {
		return kukeonv1.ApplyDocumentsResult{}, errdefs.ErrTeamChanged
	}
	result, err := s.apply(req.RawYAML, req.Team)
	if err == nil {
		s.statuses[req.Team] = req.Status
	}
	return result, err
}

// apply stores each document of raw and reports it created.
func (s *store) apply(raw []byte, team string) (kukeonv1.ApplyDocumentsResult, error) {
	s.writes++
	s.applied, s.team = raw, team
	var result kukeonv1.ApplyDocumentsResult
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	for {
		var node yaml.Node
		if err := decoder.Decode(&node); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return result, err
		}
		var head struct {
			Kind     string `yaml:"kind"`
			Metadata struct {
				Name string `yaml:"name"`
			} `yaml:"metadata"`
		}
		if err := node.Decode(&head); err != nil {
			return result, err
		}
		doc, err := yaml.Marshal(&node)
		if err != nil {
			return result, err
		}
		switch head.Kind {
		case string(api.KindTeam):
			s.teams[head.Metadata.Name] = doc
		case string(api.KindTeamDefaults):
			s.defaults = doc
		case string(api.KindSource):
			s.sources[head.Metadata.Name] = doc
		case "CellConfig":
			var cfg api.CellConfigDoc
			if err = node.Decode(&cfg); err != nil {
				return result, err
			}
			s.configs = append(s.configs, cfg)
		}
		result.Resources = append(result.Resources, kukeonv1.ApplyResourceResult{
			Index: len(result.Resources), Kind: head.Kind, Name: head.Metadata.Name, Action: "created",
		})
	}
	return result, nil
}

// putTeam stores a Team document as kukeond would.
func (s *store) putTeam(t *testing.T, team *config.Team) {
	t.Helper()
	raw, err := yaml.Marshal(team)
	if err != nil {
		t.Fatal(err)
	}
	s.teams[team.Metadata.Name] = raw
}

// putDefaults stores a TeamDefaults document as kukeond would, with the
// kukeon Source kuke team init stores beside it (#1643).
func (s *store) putDefaults(t *testing.T, defaults *config.TeamDefaults) {
	t.Helper()
	if _, ok := s.sources[config.KukeonSourceName]; !ok {
		s.storeSource(t, config.KukeonSourceName, config.KukeonSourceSpec())
	}
	raw, err := yaml.Marshal(defaults)
	if err != nil {
		t.Fatal(err)
	}
	s.defaults = raw
}

// storedDefaults decodes the stored TeamDefaults.
func (s *store) storedDefaults(t *testing.T) *config.TeamDefaults {
	t.Helper()
	got, err := config.DecodeStoredDefaults(bytes.NewReader(s.defaults))
	if err != nil {
		t.Fatalf("stored TeamDefaults: %v\n%s", err, s.defaults)
	}
	return got
}

// kukeonTree is this repository, the kukeon source the kuke team and the
// initial TeamDefaults read.
func kukeonTree() map[string]fs.FS { return map[string]fs.FS{"kukeon": os.DirFS("../../..")} }

// harness runs `kuke team` against a store, with home as the operator's
// home and connect recording the connection options.
type harness struct {
	home    string
	store   *store
	sources map[string]fs.FS
	connect []initialize.ConnectOptions
	homeErr error
	// hostEnv is the invoking user init looks for a host login in: by
	// default one whose home holds none, so no test reads the real home.
	hostEnv hostlogin.Env
}

func newHarness(t *testing.T) *harness {
	return &harness{home: t.TempDir(), store: newStore(), sources: kukeonTree(), hostEnv: userEnv(t.TempDir())}
}

// userEnv is a user, ID 1000, running kuke without sudo, whose home is home.
func userEnv(home string) hostlogin.Env {
	u := user.User{Uid: "1000", Username: "me", HomeDir: home}
	return hostlogin.Env{
		Getenv:     func(string) string { return "" },
		Getuid:     func() int { return 1000 },
		LookupUID:  func(string) (*user.User, error) { return &u, nil },
		LookupName: func(string) (*user.User, error) { return &u, nil },
	}
}

func (h *harness) deps() cli.Deps {
	return cli.Deps{
		HomeDir: func() (string, error) { return h.home, h.homeErr },
		Connect: func(_ context.Context, opts initialize.ConnectOptions) (initialize.Client, error) {
			h.connect = append(h.connect, opts)
			return h.store, nil
		},
		Sources: h.sources,
		HostEnv: h.hostEnv,
	}
}

// command is `kuke` with the verbs this package builds: team, create team,
// create source and source show.
func (h *harness) command() *cobra.Command {
	root := &cobra.Command{Use: "kuke", SilenceUsage: true}
	create := &cobra.Command{Use: "create", SilenceUsage: true}
	create.AddCommand(cli.NewCreateTeamCommandWith(h.deps()), cli.NewCreateSourceCommandWith(h.deps()))
	root.AddCommand(cli.NewTeamCommandWith(h.deps()), create, cli.NewSourceCommandWith(h.deps()),
		cli.NewHarnessCommandWith(h.deps()))
	return root
}

// run executes `kuke args...` and returns stdout and the error. Arguments
// that do not start with create, source or harness are `kuke team`'s.
func (h *harness) run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	if len(args) == 0 || (args[0] != "create" && args[0] != "source" && args[0] != "harness") {
		args = append([]string{"team"}, args...)
	}
	cmd := h.command()
	var out, stderr bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&stderr)
	cmd.SilenceErrors = true
	cmd.SetArgs(args)
	err := cmd.Execute()
	if stderr.Len() != 0 {
		t.Fatalf("CLI must leave error reporting to the entrypoint: %q", stderr.String())
	}
	return out.String(), err
}

// writeFile writes content under the test's temp dir and returns its path.
func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	path := t.TempDir() + "/" + name
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func (s *store) ListBlueprints(context.Context, string, string, string) ([]api.CellBlueprintDoc, error) {
	out := make([]api.CellBlueprintDoc, 0, len(s.blueprints))
	for _, name := range slices.Sorted(maps.Keys(s.blueprints)) {
		bp := s.blueprints[name]
		out = append(out, api.CellBlueprintDoc{APIVersion: bp.APIVersion, Kind: bp.Kind, Metadata: bp.Metadata})
	}
	return out, nil
}
