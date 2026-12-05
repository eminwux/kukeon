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
	"fmt"
	"io/fs"
	"maps"
	"slices"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/compose"
	"github.com/eminwux/kukeon/pkg/team/config"
)

// Origin kinds: where the declaration a team command applies came from.
const (
	OriginRepository = "repository file"
	OriginDirectory  = "directory file"
	OriginDefaults   = "defaults"
	OriginFile       = "file"
	OriginStored     = "stored"
	OriginInitial    = "initial"
)

// Origin says where a declaration came from: Kind is one of the Origin*
// constants and Detail adds the path or commit.
type Origin struct {
	Kind   string `json:"kind"`
	Detail string `json:"detail,omitempty"`
}

func (o Origin) String() string {
	if o.Detail == "" {
		return o.Kind
	}
	return o.Kind + " " + o.Detail
}

// PlannedSource is one source the composition read definitions from.
type PlannedSource struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Ref    string `json:"ref"`
	Commit string `json:"commit,omitempty"`
}

// PlannedTask is one headless task Config of a pair.
type PlannedTask struct {
	Name     string `json:"name"`
	Config   string `json:"config"`
	Schedule string `json:"schedule,omitempty"`
	Suspend  bool   `json:"suspend,omitempty"`
}

// PlannedPair is one role × harness and the Config composed for it.
type PlannedPair struct {
	Role       string        `json:"role"`
	Harness    string        `json:"harness"`
	Config     string        `json:"config"`
	Image      string        `json:"image"`
	Components []string      `json:"components,omitempty"`
	Tasks      []PlannedTask `json:"tasks,omitempty"`
}

// Plan is what a team application would do, computed without writing
// anything (issue #1618, AC10): the CLI prints it for --dry-run and the web
// server returns it as a preview. Commit applies it.
type Plan struct {
	Command string `json:"command"`
	Origin  Origin `json:"origin"`
	// Team is the declaration as it will be stored: the authored one, its
	// source definitions turned into references (#1643), with the secret
	// bindings composition used.
	Team    *config.Team    `json:"-"`
	Sources []PlannedSource `json:"sources"`
	Pairs   []PlannedPair   `json:"pairs"`
	// Create, Rerender and Prune are the Configs the application creates,
	// re-renders and removes, by name.
	Create   []string `json:"create"`
	Rerender []string `json:"rerender"`
	Prune    []string `json:"prune"`
	// MissingSecrets lists one remediation line per runtime secret that does
	// not exist and has no creation source; cells using it fail to start.
	MissingSecrets []string `json:"missingSecrets"`
	// CreateSecrets names the secrets the application creates from their
	// declared source.
	CreateSecrets []string `json:"createSecrets"`
	Notes         []string `json:"notes"`
	// Cells are the cells the team's roles declare and what the
	// application would do with each (issue #1888).
	Cells []DeclaredCell `json:"cells"`

	// Status is recorded beside the Team: the commit of every source read,
	// and whether the team uses the repository's kuketeam.yaml (#1849).
	Status *api.TeamStatus `json:"-"`

	// ifRevision is the stored Team this plan replaces, when nothing else
	// may be replaced (an update).
	ifRevision  string
	composed    *compose.Result
	realmDoc    []byte
	defaultsDoc []byte
	// sourceDocs are the Sources the team's definitions create (D7).
	sourceDocs [][]byte
	pending    []pendingSecret
	// install are the harnesses roles define that the plan installs (issue
	// #1733): commit writes them before the team.
	install []RenderedHarness
}

// Blueprints names the shared blueprints the plan's Configs reference, in
// first-use order. After a commit they are the names the daemon stored.
func (p *Plan) Blueprints() []string {
	if p == nil || p.composed == nil {
		return nil
	}
	names := make([]string, 0, len(p.composed.Blueprints))
	for _, bp := range p.composed.Blueprints {
		names = append(names, bp.Metadata.Name)
	}
	return names
}

// Result reports a committed application.
type Result struct {
	Team      string
	Resources int
	// Pruned names the Configs the application removed.
	Pruned []string
	// MissingSecrets lists one remediation line per required runtime secret that
	// does not exist yet; cells using it fail to start until it is created.
	MissingSecrets []string
	// Notes are operator-facing remarks: settings that no longer have an
	// effect, a missing git identity, renamed blueprints.
	Notes []string
	// Warnings are the risks kukeond reported for resources it still applied,
	// such as a login identity another role's Config uses (issue #1789).
	Warnings []string
	// Cells are the cells the team's roles declare and what the
	// application did with each (issue #1888).
	Cells []DeclaredCell
	// Plan is the plan that was committed.
	Plan *Plan
}

// request is one team application: a declaration, where it came from, and
// the defaults it inherits.
type request struct {
	command  string
	origin   Origin
	defaults *config.TeamDefaults
	team     *config.Team
	// recorded are bindings kept from a stored Team the declaration replaces.
	recorded []config.SecretBinding
	// have are definition trees fetched already (the project source of an
	// add), and injected trees in tests.
	have *fetched
	// emptyCause explains an empty role selection (AC11).
	emptyCause string
	// defaultsDoc, when set, is a TeamDefaults document applied with the team
	// (init's first defaults).
	defaultsDoc []byte
	// notes are the command's own remarks, printed with the plan's.
	notes []string
	// sources are Sources the command stores with the team, replacing a
	// stored one of the same name (init's kukeon Source, upgrade's re-pinned
	// one and the Sources it converts).
	sources map[string]config.SourceSpec
	// versions are the commits the sources may be read at; the zero value
	// reads what each ref points to now.
	versions versions
	// stored is the Team the application replaces, whose repository file
	// record is kept unless file is set. Nil for a new team.
	stored *storedRecord
	// file, when set, is what is recorded about the repository file.
	file *fileRecord
	// onlyIfMoved plans but applies nothing when every source is at its
	// recorded commit already.
	onlyIfMoved bool
	// installed are harnesses the command rendered and composes against
	// in place of the stored ones: init's own, before (or, on a dry run,
	// instead of) writing them.
	installed map[string]compose.Installed
	// write are rendered harness Blueprints the commit writes, through
	// ApplyHarnesses, after the plan composed and before the team's apply:
	// a composition that fails leaves the realm's harnesses unchanged.
	write []RenderedHarness
}

// status is what the application records beside the Team.
func (r request) status(read []api.TeamSourceStatus) *api.TeamStatus {
	out := &api.TeamStatus{Sources: read}
	switch {
	case r.file != nil:
		out.RepositoryFile = r.file.repositoryFile()
	case r.stored != nil:
		out.RepositoryFile = r.stored.status.RepositoryFile
	}
	return out
}

// plan composes req and runs the read-only preflight.
func plan(ctx context.Context, client Client, req request) (*Plan, error) {
	team := req.team
	if team.Metadata.Realm == "" {
		team.Metadata.Realm = config.DefaultRealm
	}
	stored, err := Sources(ctx, client)
	if err != nil {
		return nil, err
	}
	var created []newSource
	for _, name := range slices.Sorted(maps.Keys(req.sources)) {
		stored[name] = req.sources[name]
		created = append(created, newSource{name: name, spec: req.sources[name]})
	}
	// The stored shape is settled first, so a name clash (AC6) fails before
	// anything is fetched or written.
	normalized, defined, sourceNotes, err := normalize(team, stored)
	if err != nil {
		return nil, err
	}
	created = append(created, defined...)
	defaults, team, err := hydrate(req.defaults, team, stored)
	if err != nil {
		return nil, err
	}
	effective, err := config.Resolve(defaults, team)
	if err != nil {
		return nil, err
	}
	if err = checkSelection(effective, req); err != nil {
		return nil, err
	}
	for _, source := range effective.Sources {
		if err = checkSourceURL(source); err != nil {
			return nil, err
		}
	}
	trees := req.have
	pins := map[string]string{}
	if trees == nil || !trees.injected {
		needed := neededSources(effective, team.Spec.ProjectSource != nil)
		pins = req.versions.pins(effective.Sources)
		if err = checkExactVersions(req.versions, needed, pins); err != nil {
			return nil, err
		}
		var fetchedSources *fetched
		fetchedSources, err = fetchSources(
			ctx,
			identityOf(client, team.Metadata.Realm),
			effective,
			needed,
			trees,
			pins,
		)
		if err != nil {
			return nil, recordedError(err, normalized, req.versions, pins)
		}
		defer fetchedSources.cleanup()
		trees = fetchedSources
	}
	if trees == nil || !trees.injected {
		if err = discoverCreatedRefs(ctx, identityOf(client, team.Metadata.Realm), created); err != nil {
			return nil, err
		}
	}
	// The harnesses each role entry selects, a harness a role defines
	// installed by this plan when its name is free (issue #1733).
	selections, err := compose.SelectHarnesses(effective, trees.trees)
	if err != nil {
		return nil, recordedError(
			compositionError(err, effective.Sources, trees.trees), normalized, req.versions, pins)
	}
	roleDefined := &roleHarnesses{
		ctx: ctx, client: client, stage: identityOf(client, team.Metadata.Realm), team: team.Metadata.Name,
		effective: effective, stored: stored, trees: trees, given: req.installed,
	}
	err = roleDefined.resolve(selections)
	defer roleDefined.cleanup()
	if err != nil {
		return nil, err
	}
	given := roleDefined.installedFor()
	names := selectedHarnessNames(effective, selections)
	if err = checkInstalledNames(ctx, client, names, given); err != nil {
		return nil, err
	}
	// The harnesses are the installed Blueprints, read at their origin
	// (issue #1731).
	harnesses := newHarnessTrees(identityOf(client, team.Metadata.Realm), stored, trees)
	defer harnesses.cleanup()
	installed, err := loadInstalled(ctx, client, names, given, harnesses)
	if err != nil {
		return nil, err
	}
	composed, err := compose.Compose(defaults, team, compose.Options{
		Harnesses: installed,
		Sources:   trees.trees,
		Secrets:   req.recorded,
		Scope:     compose.Scope{Realm: team.Metadata.Realm},
		// A role that does not declare spec.hostIdentity cannot pick a host
		// login identity (issue #1877).
		HostVolume: hostVolumeLookup(ctx, client),
	})
	if err != nil {
		return nil, recordedError(
			compositionError(err, effective.Sources, trees.trees), normalized, req.versions, pins)
	}
	if len(composed.Pairs) == 0 {
		return nil, emptySelection(req)
	}
	// The Team is stored as declared, its definitions turned into
	// references, with the secret bindings composition used.
	normalized.Spec.Secrets = composed.Team.Spec.Secrets
	out := &Plan{
		Command:     req.command,
		Origin:      req.origin,
		Team:        normalized,
		Notes:       slices.Concat(req.notes, roleDefined.notes, composed.Notes, sourceNotes),
		composed:    composed,
		install:     roleDefined.rendered,
		defaultsDoc: req.defaultsDoc,
	}
	for _, source := range created {
		doc, docErr := sourceDocument(source)
		if docErr != nil {
			return nil, docErr
		}
		out.sourceDocs = append(out.sourceDocs, doc)
	}
	var read []api.TeamSourceStatus
	for _, source := range effective.Sources {
		if _, ok := trees.trees[source.Name]; !ok {
			continue
		}
		planned := PlannedSource{
			Name: source.Name, URL: source.URL, Ref: sourceRef(source), Commit: trees.commits[source.Name],
		}
		out.Sources = append(out.Sources, planned)
		// An injected tree has no commit to record.
		if planned.Commit != "" {
			read = append(read, api.TeamSourceStatus(planned))
		}
	}
	out.Status = req.status(read)
	out.Notes = append(out.Notes, req.versions.notes(team.Metadata.Name, pins, read)...)
	if err = preflight(ctx, client, out); err != nil {
		return nil, err
	}
	for _, secret := range out.pending {
		out.CreateSecrets = append(out.CreateSecrets, secret.doc.Metadata.Name)
	}
	describePairs(out)
	if err = diffConfigs(ctx, client, out); err != nil {
		return nil, err
	}
	if err = planCells(ctx, client, out); err != nil {
		return nil, err
	}
	return out, nil
}

// checkExactVersions fails when an exact composition reads a source it was
// given no commit for: its inputs changed since the commits were chosen.
func checkExactVersions(v versions, needed map[string]bool, pins map[string]string) error {
	if v.policy != versionsExact {
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(needed)) {
		if _, ok := pins[name]; !ok {
			return fmt.Errorf("%w: source %s is not at a previewed commit", errdefs.ErrTeamChanged, name)
		}
	}
	return nil
}

// checkSelection fails early, before any fetch, when the team selects no
// role or no harness at all.
func checkSelection(effective config.Defaults, req request) error {
	if len(effective.Roles) == 0 || len(effective.Harnesses) == 0 {
		return emptySelection(req)
	}
	return nil
}

// emptySelection is AC11's error: which input was empty, and what fixes it.
func emptySelection(req request) error {
	cause := req.emptyCause
	switch {
	case cause != "":
	case req.team.Spec.Roles == nil && len(req.defaults.Spec.Defaults.Roles) == 0:
		cause = "the team selects no roles and the defaults have no default roles"
	case req.team.Spec.Roles != nil && len(req.team.Spec.Roles) == 0:
		cause = "the declaration's roles list is empty"
	case req.team.Spec.Harnesses == nil && len(req.defaults.Spec.Defaults.Harnesses) == 0:
		cause = "the team selects no harnesses and the defaults have no default harnesses"
	case req.team.Spec.Harnesses != nil && len(req.team.Spec.Harnesses) == 0:
		cause = "the declaration's harnesses list is empty"
	default:
		cause = "none of the selected roles declares a selected harness"
	}
	return fmt.Errorf(
		"preflight: team %s selects no role × harness pair: %s; name roles with --role "+
			"(a default role, or SOURCE:PATH in a Source stored with kuke create source)",
		req.team.Metadata.Name, cause,
	)
}

func sourceRef(source config.Source) string {
	switch {
	case source.Branch != "":
		return "branch " + source.Branch
	case source.Tag != "":
		return "tag " + source.Tag
	default:
		return "commit " + source.Commit
	}
}

func describePairs(p *Plan) {
	for _, pair := range p.composed.Pairs {
		planned := PlannedPair{
			Role: pair.Role, Harness: pair.Harness, Config: pair.Config.Metadata.Name, Image: pair.Image.Image,
			Components: slices.Clone(pair.Config.Spec.Components),
		}
		for _, task := range pair.Tasks {
			entry := PlannedTask{Name: task.Metadata.Labels[api.LabelTask], Config: task.Metadata.Name}
			if s := task.Spec.Schedule; s != nil {
				entry.Schedule, entry.Suspend = s.Cron, s.Suspend
			}
			planned.Tasks = append(planned.Tasks, entry)
		}
		p.Pairs = append(p.Pairs, planned)
	}
}

// diffConfigs compares the Configs composed with the ones the team has now.
func diffConfigs(ctx context.Context, client Client, p *Plan) error {
	listed, err := client.ListConfigs(ctx, "", "", "")
	if err != nil {
		return requestError("lookup", "configs", err)
	}
	current := map[string]bool{}
	for _, cfg := range listed {
		if cfg.Metadata.Labels[api.LabelTeam] == p.Team.Metadata.Name {
			current[cfg.Metadata.Name] = true
		}
	}
	composed := map[string]bool{}
	for _, pair := range p.composed.Pairs {
		for _, cfg := range append([]*api.CellConfigDoc{pair.Config}, pair.Tasks...) {
			name := cfg.Metadata.Name
			composed[name] = true
			if current[name] {
				p.Rerender = append(p.Rerender, name)
			} else {
				p.Create = append(p.Create, name)
			}
		}
	}
	for name := range current {
		if !composed[name] {
			p.Prune = append(p.Prune, name)
		}
	}
	slices.Sort(p.Create)
	slices.Sort(p.Rerender)
	slices.Sort(p.Prune)
	return nil
}

// injectedSources wraps definition trees a test or embedder supplies, which
// replace fetching entirely.
func injectedSources(trees map[string]fs.FS) *fetched {
	if trees == nil {
		return nil
	}
	return &fetched{trees: trees, commits: map[string]string{}, cleanup: func() {}, injected: true}
}

// errNotStored is returned when a command needs a stored Team that is not
// there.
var errNotStored = errdefs.ErrTeamNotFound

func notStored(name, realm string) error {
	return fmt.Errorf("%w: no team %s in realm %s; create it with kuke create team %s --source ADDRESS",
		errNotStored, name, realm, name)
}

// volumeGetter is the part of the daemon client that reads one Volume.
type volumeGetter interface {
	GetVolume(context.Context, api.VolumeDoc) (kukeonv1.GetVolumeResult, error)
}

// hostVolumeLookup returns the compose check for a host login identity (issue
// #1877): whether a named Volume is one. Nil without a client that reads
// Volumes; kukeond then refuses the Config when it is stored.
func hostVolumeLookup(ctx context.Context, client Client) func(api.VolumeRef) (bool, error) {
	getter, ok := client.(volumeGetter)
	if !ok || client == nil {
		return nil
	}
	return func(ref api.VolumeRef) (bool, error) {
		got, err := getter.GetVolume(ctx, api.VolumeDoc{
			APIVersion: api.APIVersionV1Beta1,
			Kind:       api.KindVolume,
			Metadata:   api.VolumeMetadata(ref),
		})
		if err != nil {
			return false, err
		}
		return got.MetadataExists && got.Volume.Spec.IsHost(), nil
	}
}
