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

// Package initialize composes kuke teams and applies them to kukeond (issue
// #1618): kukeond stores the Team and TeamDefaults documents, this package
// fetches sources, composes and applies. The only cells it touches are the
// ones a team's roles declare that do not exist yet, which it creates after
// the apply (issue #1888); it never stops, restarts or deletes one. The CLI
// (internal/team/cli), `kuke apply` and the web server all call it, with a
// client they own.
package initialize

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/team/compose"
	"github.com/eminwux/kukeon/pkg/team/config"
	"gopkg.in/yaml.v3"
)

const (
	majordomoName = config.SystemTeamName
	rootName      = "root" // Reserved legacy identity.
)

// Options are what every team operation takes: the daemon client, which the
// caller dials and closes (an operation never dials), and optional injected
// definition trees that replace fetching (tests and embedders).
type Options struct {
	Client  Client
	Sources map[string]fs.FS
	// DryRun stops after the plan: nothing is created or applied and no
	// secret value is read.
	DryRun bool
}

// Outcome is what a team operation returns: the plan, and the result when it
// was committed (nil on a dry run).
type Outcome struct {
	Plan   *Plan
	Result *Result
	// Notes are the remarks of an operation that planned no team
	// application (kuke team init --upgrade with nothing to recompose);
	// Plan and Result are nil then.
	Notes []string
	// Also are the outcomes of the further teams the same operation
	// applied, in order: kuke team init applies the system default team
	// after the kuke team (issue #1692).
	Also []Outcome
}

func (o Options) check() error {
	if o.Client == nil {
		return errors.New("team: no kukeond client")
	}
	return nil
}

// InitOptions select init's mode.
type InitOptions struct {
	Options

	// Force replaces the stored kuke team with the initial declaration.
	Force bool
	// Reapply recomposes the kuke team from its stored Team: kuke team apply
	// kuke. It excludes Force.
	Reapply bool
	// Upgrade re-pins the kukeon source of the stored kuke Team and of the
	// realm's TeamDefaults to the running binary's revision and recomposes
	// the kuke team (issue #1638). It excludes Force and Reapply.
	Upgrade bool
	// Pin replaces config.KukeonSource() as Upgrade's target revision
	// (tests).
	Pin *config.Source

	// installed are the harnesses init rendered (issue #1731): the teams it
	// applies compose against them, written or, on a dry run, not.
	installed map[string]compose.Installed
	// cleanup removes the tree installed is read from.
	cleanup func()
}

// Init applies the kuke team (issue #1618, AC7), then the system default team
// (issue #1692), whose outcome is the returned Outcome's Also. A failure of the
// default team after the kuke team was applied returns the kuke team's
// outcome with an error wrapping errdefs.ErrDefaultTeamInit.
func Init(ctx context.Context, opts InitOptions) (Outcome, error) {
	out, err := initKuke(ctx, &opts)
	if opts.cleanup != nil {
		defer opts.cleanup()
	}
	if err != nil {
		return out, err
	}
	def, err := initDefault(ctx, opts, out)
	if err != nil {
		return out, fmt.Errorf("%w: %w", errdefs.ErrDefaultTeamInit, err)
	}
	out.Also = append(out.Also, def)
	return out, nil
}

// initKuke applies the kuke team (issue #1618, AC7). "Already initialized" is the
// stored kuke Team. When the realm has no TeamDefaults, init creates one in
// the same apply, with the kukeon source's claude, codex and script
// harnesses, so a project team needs only roles; an existing TeamDefaults is never
// changed. Before it, every shipped harness is rendered and installed (issue
// #1731). Partial daemon application is not rolled back; a forced rerun
// converges the team.
func initKuke(ctx context.Context, opts *InitOptions) (Outcome, error) {
	if err := opts.check(); err != nil {
		return Outcome{}, err
	}
	if opts.Upgrade {
		return upgrade(ctx, opts)
	}
	if opts.Reapply {
		if opts.Force {
			return Outcome{}, errors.New("init: --reapply and --force are mutually exclusive: " +
				"--reapply keeps the stored kuke team, --force replaces it with the initial declaration")
		}
		return ApplyStored(ctx, opts.Options, majordomoName, "kuke team init --reapply")
	}
	// --force replaces the stored team without consulting it, so a stored
	// declaration that no longer decodes is reset too.
	if !opts.Force {
		stored, err := StoredTeam(ctx, opts.Client, majordomoName)
		if err != nil {
			return Outcome{}, fmt.Errorf("init: %w; use --force to reset it", err)
		}
		if stored != nil {
			return Outcome{}, fmt.Errorf(
				"init: %w (team kuke is stored); use --force to reset or --reapply to recompose",
				errdefs.ErrTeamInitialized)
		}
	}
	defaults, found, err := readDefaults(ctx, opts.Client, config.DefaultRealm)
	if err != nil {
		return Outcome{}, fmt.Errorf("init: %w", err)
	}
	var defaultsDoc []byte
	if !found {
		defaults = InitialDefaults(config.DefaultRealm)
		if defaultsDoc, err = yaml.Marshal(defaults); err != nil {
			return Outcome{}, fmt.Errorf("init: encode TeamDefaults: %w", err)
		}
	}
	// The built-in Sources are stored with the kuke team, each unless one
	// of its name is stored: kukeon, which the kuke team reads, and
	// kukeon-dev, which no system team reads and nothing fetches (#1999).
	stored, err := Sources(ctx, opts.Client)
	if err != nil {
		return Outcome{}, fmt.Errorf("init: %w", err)
	}
	sources := builtinSources(stored)
	// Every shipped harness is rendered and installed first; the teams
	// compose against them (issue #1731).
	rendered, cleanup, err := renderShipped(ctx, opts.Client, injectedSources(opts.Sources), stored)
	if err != nil {
		return Outcome{}, fmt.Errorf("init: %w", err)
	}
	opts.installed, opts.cleanup = installedOf(rendered), cleanup
	out, err := run(ctx, opts.Options, request{
		command:     "kuke team init",
		origin:      Origin{Kind: OriginInitial},
		defaults:    defaults,
		team:        config.Majordomo(),
		have:        injectedSources(opts.Sources),
		defaultsDoc: defaultsDoc,
		sources:     sources,
		file:        &fileRecord{},
		installed:   opts.installed,
		write:       rendered,
	})
	notes := append([]string{installedNote(rendered, opts.DryRun)}, storedSourcesNotes(sources, opts.DryRun)...)
	if out.Plan != nil {
		out.Plan.Notes = append(slices.Clone(notes), out.Plan.Notes...)
	}
	if out.Result != nil {
		out.Result.Notes = append(slices.Clone(notes), out.Result.Notes...)
	}
	return out, err
}

// builtinSources are the built-in Sources kuke team init stores when no
// Source of their name is stored (#1643, #1999): kukeon at the running kuke's
// revision over HTTPS, and kukeon-dev, the same repository over SSH at main.
// Nil when both are stored.
func builtinSources(stored map[string]config.SourceSpec) map[string]config.SourceSpec {
	var sources map[string]config.SourceSpec
	for name, spec := range map[string]func() config.SourceSpec{
		config.KukeonSourceName:    config.KukeonSourceSpec,
		config.KukeonDevSourceName: config.KukeonDevSourceSpec,
	} {
		if hasSource(stored, name) {
			continue
		}
		if sources == nil {
			sources = map[string]config.SourceSpec{}
		}
		sources[name] = spec()
	}
	return sources
}

// storedSourcesNotes names each Source init stores, its address, ref and
// transport; kukeon-dev is stored without being fetched (#1999).
func storedSourcesNotes(sources map[string]config.SourceSpec, dryRun bool) []string {
	verb := "stored"
	if dryRun {
		verb = "would store"
	}
	notes := make([]string, 0, len(sources))
	for _, name := range slices.Sorted(maps.Keys(sources)) {
		spec := sources[name]
		note := fmt.Sprintf("Source %s: %s %s at %s", name, verb, spec.URL, spec.Revision())
		if spec.Transport != "" {
			note += ", transport " + spec.Transport
		}
		if name == config.KukeonDevSourceName {
			note += "; not fetched"
		}
		notes = append(notes, note)
	}
	return notes
}

// shortCommitLen is the length a commit is printed at in a note.
const shortCommitLen = 12

// installedNote names the harness Blueprints init renders from Source
// kukeon and the commit they record (issue #1731).
func installedNote(rendered []RenderedHarness, dryRun bool) string {
	names := make([]string, 0, len(rendered))
	commit := ""
	for _, h := range rendered {
		names = append(names, h.Name)
		commit = h.Blueprint.Metadata.Origin.Commit
	}
	slices.Sort(names)
	verb := "installed"
	if dryRun {
		verb = "would install"
	}
	if len(commit) > shortCommitLen {
		commit = commit[:shortCommitLen]
	}
	return fmt.Sprintf("%s harnesses %s from Source kukeon at %s; kuke harness update NAME renders one again",
		verb, strings.Join(names, ", "), commit)
}

// InitialDefaults is the TeamDefaults init creates in a realm that has none:
// the codex, claude and script harnesses of the kukeon source
// (config.InitialHarnesses). It has no sources (#1643: init stores the kukeon
// Source, at the ref the kuke team reads it from, beside it) and no default
// roles: those come from the Sources the operator stores.
func InitialDefaults(realm string) *config.TeamDefaults {
	defaults := config.EmptyDefaults(realm)
	defaults.Spec.Defaults = config.Defaults{Harnesses: config.InitialHarnesses()}
	return defaults
}

// ApplyStored recomposes a team from its stored Team and its recorded source
// commits (#1849), without consulting its repository's kuketeam.yaml (AC12):
// the generalized init --reapply. The daemon prunes the Configs the new
// composition no longer renders.
func ApplyStored(ctx context.Context, opts Options, name, command string) (Outcome, error) {
	return applyStored(ctx, opts, name, command, recordedVersions, false)
}

// applyStored is ApplyStored at the commits pick chooses; with onlyIfMoved it
// applies nothing, and returns an empty Outcome, when those are the recorded
// ones.
func applyStored(
	ctx context.Context, opts Options, name, command string, pick func(*storedRecord) versions, onlyIfMoved bool,
) (Outcome, error) {
	if err := opts.check(); err != nil {
		return Outcome{}, err
	}
	if command == "" {
		command = "kuke team apply " + name
	}
	stored, err := readStored(ctx, opts.Client, name)
	if err != nil {
		return Outcome{}, err
	}
	if stored == nil {
		if name == majordomoName {
			return Outcome{}, errors.New(
				"team kuke is not stored; run kuke team init first (or kuke team init --force to start over)")
		}
		return Outcome{}, notStored(name, config.DefaultRealm)
	}
	defaults, _, err := readDefaults(ctx, opts.Client, stored.team.Metadata.Realm)
	if err != nil {
		return Outcome{}, err
	}
	return run(ctx, opts, request{
		command: command, origin: Origin{Kind: OriginStored}, defaults: defaults, team: stored.team,
		have: injectedSources(opts.Sources), versions: pick(stored), stored: stored,
		onlyIfMoved: onlyIfMoved,
	})
}

// ApplyFile composes the Team document in raw and stores it, creating the
// team when it is new (AC12). raw is a Team document, which is also what a
// repository's kuketeam.yaml is; when it has no spec.projectSource the stored
// team's is kept, and the stored team's secret bindings are kept beneath the
// document's own. Sources whose repository and ref are unchanged stay at
// their recorded commits (#1849). `kuke apply -f` calls it for each Team
// document (D7).
func ApplyFile(ctx context.Context, opts Options, raw []byte, path string) (Outcome, error) {
	if err := opts.check(); err != nil {
		return Outcome{}, err
	}
	team, err := config.DecodeTeam(bytes.NewReader(raw))
	if err != nil {
		return Outcome{}, fmt.Errorf("team file %s: %w", path, err)
	}
	if team.Metadata.Name == rootName {
		return Outcome{}, fmt.Errorf("team file %s: team name %q is reserved", path, rootName)
	}
	if team.Metadata.Realm == "" {
		team.Metadata.Realm = config.DefaultRealm
	}
	if team.Metadata.Realm != config.DefaultRealm {
		return Outcome{}, fmt.Errorf("team file %s: teams live in realm %s; remove metadata.realm %q",
			path, config.DefaultRealm, team.Metadata.Realm)
	}
	stored, err := readStored(ctx, opts.Client, team.Metadata.Name)
	if err != nil {
		return Outcome{}, err
	}
	req := request{
		command: "kuke team apply -f " + path,
		origin:  Origin{Kind: OriginFile, Detail: path},
		team:    team,
		have:    injectedSources(opts.Sources),
		stored:  stored,
	}
	if stored != nil {
		if team.Spec.ProjectSource == nil {
			team.Spec.ProjectSource = stored.team.Spec.ProjectSource
		}
		req.recorded = stored.team.Spec.Secrets
		req.versions = recordedVersions(stored)
	} else {
		req.file = &fileRecord{}
	}
	if project := team.Spec.ProjectSource; project != nil && project.Name == "" {
		project.Name = config.ProjectSourceName
	}
	if req.defaults, _, err = readDefaults(ctx, opts.Client, team.Metadata.Realm); err != nil {
		return Outcome{}, err
	}
	return run(ctx, opts, req)
}

// run plans req and, unless this is a dry run, commits the plan. A request
// that applies only if a source moved returns an empty Outcome when none did.
func run(ctx context.Context, opts Options, req request) (Outcome, error) {
	p, err := plan(ctx, opts.Client, req)
	if err != nil {
		return Outcome{}, withRerun(err, req.command)
	}
	if req.onlyIfMoved && sameVersions(p.Status.Sources, req.stored.status.Sources) {
		return Outcome{}, nil
	}
	if opts.DryRun {
		return Outcome{Plan: p}, nil
	}
	if err = ctx.Err(); err != nil {
		return Outcome{Plan: p}, err
	}
	if len(req.write) > 0 {
		if err = writeHarnesses(ctx, opts.Client, req.write); err != nil {
			return Outcome{Plan: p}, withRerun(fmt.Errorf("install harnesses: %w", err), req.command)
		}
	}
	result, err := commit(ctx, opts.Client, p)
	if err != nil {
		return Outcome{Plan: p}, withRerun(err, req.command)
	}
	return Outcome{Plan: p, Result: &result}, nil
}

func withRerun(err error, command string) error {
	var pinned *recordedVersionError
	if errors.Is(err, errNotStored) || errors.Is(err, errdefs.ErrTeamChanged) || errors.As(err, &pinned) {
		return err
	}
	// A document fetched from a source is not a local prerequisite (#1631).
	var skew *sourceSkewError
	if errors.As(err, &skew) {
		return fmt.Errorf("%w, then rerun %s", err, command)
	}
	return fmt.Errorf("%w; after fixing the prerequisite, rerun %s", err, command)
}

// StoredTeam reads the stored Team of name in realm default, or nil when none
// is stored.
func StoredTeam(ctx context.Context, client Client, name string) (*config.Team, error) {
	stored, err := readStored(ctx, client, name)
	if err != nil || stored == nil {
		return nil, err
	}
	return stored.team, nil
}

// readDefaults reads realm's stored TeamDefaults; found is false and the
// empty defaults are returned when the realm stores none.
func readDefaults(ctx context.Context, client Client, realm string) (*config.TeamDefaults, bool, error) {
	got, err := client.GetTeamDefaults(ctx, realm)
	if err != nil {
		return nil, false, requestError("lookup", "team defaults", err)
	}
	if !got.Exists {
		return config.EmptyDefaults(realm), false, nil
	}
	defaults, err := config.DecodeStoredDefaults(bytes.NewReader(got.Document))
	if err != nil {
		return nil, false, fmt.Errorf("stored team defaults of realm %s: %w", realm, err)
	}
	return defaults, true, nil
}
