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
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/gitcred"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/config"
	"gopkg.in/yaml.v3"
)

// Update (issue #1849) moves a stored team to what its refs point to now and,
// when the team uses it, to its repository's kuketeam.yaml. PreviewUpdate
// writes nothing. ApplyUpdate composes again from the preview's exact
// commits, and applies only when that gives what the preview showed.

// UpdateOptions name the team to update.
type UpdateOptions struct {
	Options

	Name string
	// RepositoryFile chooses whether the team uses its repository's
	// kuketeam.yaml, and records the choice. It is only for a team that does
	// not record it. Nil makes no choice: that team then does not use the
	// file this time, and can still choose later.
	RepositoryFile *bool
}

// UpdateToken is what ApplyUpdate needs to apply one preview and nothing else.
type UpdateToken struct {
	// Revision is the stored Team the preview was made from.
	Revision string `json:"revision"`
	// Sources are the commits it was composed from.
	Sources        []kukeonv1.TeamSourceVersion `json:"sources"`
	RepositoryFile *bool                        `json:"repositoryFile,omitempty"`
	// Result identifies everything the preview compared. It is keyed with
	// this process's own random key, so it says nothing about masked values.
	Result string `json:"result"`
}

// UpdateVersion is the version of a source on one side of a preview.
type UpdateVersion struct {
	URL    string `json:"url"`
	Ref    string `json:"ref"`
	Commit string `json:"commit"`
}

// UpdateSource is one source on both sides. A side is nil when the team does
// not read the source there, or when nothing is recorded (before).
type UpdateSource struct {
	Name   string         `json:"name"`
	Before *UpdateVersion `json:"before,omitempty"`
	After  *UpdateVersion `json:"after,omitempty"`
}

// UpdateDocument is one document the update changes, as masked YAML. A side
// is empty when the document does not exist there.
type UpdateDocument struct {
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Scope string `json:"scope"`
	// Action is DocumentCreate, DocumentUpdate or DocumentDelete.
	Action string `json:"action"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// UpdateBlueprintUse names the other teams' Configs that use a shared
// blueprint the update changes. Team is empty for Configs without one.
type UpdateBlueprintUse struct {
	Blueprint string   `json:"blueprint"`
	Team      string   `json:"team"`
	Configs   []string `json:"configs"`
}

// Whether the stored team was edited since its file was last imported.
const (
	EditedYes = "yes"
	EditedNo  = "no"
	// EditedUnknown: no import is recorded, so it cannot be determined.
	EditedUnknown = "unknown"
)

// UpdateFile is how the update treats the repository's kuketeam.yaml.
type UpdateFile struct {
	// Recorded reports whether the team already records if it uses the
	// file. When it does not, the operator may choose.
	Recorded bool `json:"recorded"`
	// Used reports whether this preview reads the file.
	Used bool `json:"used"`
	// Found reports whether the repository has the file.
	Found bool `json:"found"`
	// Edited is one of the Edited* values. It is empty for a team recorded
	// as not using the file, which has no import to compare with.
	Edited string `json:"edited,omitempty"`
}

// UpdatePreview is everything an update would change. It holds no sensitive
// value: documents are masked.
type UpdatePreview struct {
	Team    string         `json:"team"`
	Token   UpdateToken    `json:"token"`
	Sources []UpdateSource `json:"sources"`
	// SourcesRecorded is false when the stored team records no versions.
	SourcesRecorded bool                 `json:"sourcesRecorded"`
	File            UpdateFile           `json:"file"`
	Documents       []UpdateDocument     `json:"documents"`
	SharedBlueprint []UpdateBlueprintUse `json:"sharedBlueprints"`
	// CommitsChanged reports whether applying records other versions.
	CommitsChanged bool `json:"commitsChanged"`
	// UpToDate reports that there is nothing to apply: no document, version
	// or newly made file choice.
	UpToDate bool `json:"upToDate"`
	// Cells are the cells the team's roles declare and what the update
	// would do with each: create the missing ones (issue #1888).
	Cells          []DeclaredCell `json:"cells"`
	MissingSecrets []string       `json:"missingSecrets"`
	CreateSecrets  []string       `json:"createSecrets"`
	Notes          []string       `json:"notes"`
}

// UpdateOutcome is an applied update.
type UpdateOutcome struct {
	Outcome

	// Cells are the running cells that do not have the update yet.
	Cells []CellUpdate
}

// PreviewUpdate returns what an update of a stored team would change. It
// writes nothing.
func PreviewUpdate(ctx context.Context, opts UpdateOptions) (*UpdatePreview, error) {
	u, err := buildUpdate(ctx, opts, versions{policy: versionsCurrent}, "")
	if err != nil {
		return nil, err
	}
	return u.preview()
}

// ApplyUpdate applies the preview token identifies. It composes from the
// token's commits, so a branch that moved since changes nothing. When the
// result, or anything stored that it was compared with, is not what the
// preview showed, it writes nothing and returns an error wrapping
// errdefs.ErrTeamChanged. kukeond checks the stored Team again while no one
// else can write it.
func ApplyUpdate(ctx context.Context, opts UpdateOptions, token UpdateToken) (UpdateOutcome, error) {
	if token.Revision == "" || token.Result == "" {
		return UpdateOutcome{}, fmt.Errorf("%w: the update names no preview", errdefs.ErrInvalidTeam)
	}
	exact := versions{policy: versionsExact}
	for _, source := range token.Sources {
		if !isCommitID(source.Commit) {
			return UpdateOutcome{}, fmt.Errorf("%w: source %q names no commit", errdefs.ErrInvalidTeam, source.Name)
		}
		exact.sources = append(exact.sources, api.TeamSourceStatus(source))
	}
	opts.RepositoryFile = token.RepositoryFile
	u, err := buildUpdate(ctx, opts, exact, token.Revision)
	if err != nil {
		return UpdateOutcome{}, err
	}
	digest, err := u.digest()
	if err != nil {
		return UpdateOutcome{}, err
	}
	if !hmac.Equal([]byte(digest), []byte(token.Result)) {
		return UpdateOutcome{}, teamChanged(opts.Name)
	}
	out := UpdateOutcome{Outcome: Outcome{Plan: u.plan}}
	if err = ctx.Err(); err != nil {
		return out, err
	}
	u.plan.ifRevision = token.Revision
	result, err := commit(ctx, opts.Client, u.plan)
	if err != nil {
		return out, withRerun(err, u.plan.Command)
	}
	out.Result = &result
	// The update is applied: failing to list cells is a note, not an error.
	if out.Cells, err = staleCells(ctx, opts.Client, u.changes.configs); err != nil {
		result.Notes = append(result.Notes, fmt.Sprintf(
			"the cells to restart or recreate could not be listed (%v); see the OutOfSync ones in kuke get cells", err))
	}
	return out, nil
}

// update is one composed update and what it changes, unmasked.
type update struct {
	plan    *Plan
	stored  *storedRecord
	changes changes
	file    UpdateFile
	choice  *bool
	notes   []string
}

// buildUpdate composes the update of opts.Name at the given versions. The
// preview and the apply share it, so they cannot differ. An apply passes the
// revision it previewed: a Team that is no longer at it, or no longer stored,
// is errdefs.ErrTeamChanged before anything that depends on the Team can fail.
func buildUpdate(ctx context.Context, opts UpdateOptions, v versions, revision string) (*update, error) {
	if err := opts.check(); err != nil {
		return nil, err
	}
	stored, err := readStored(ctx, opts.Client, opts.Name)
	if err != nil {
		return nil, err
	}
	if stored == nil {
		if revision != "" {
			return nil, teamChanged(opts.Name)
		}
		return nil, notStored(opts.Name, config.DefaultRealm)
	}
	if isSystemTeam(stored.team) {
		return nil, fmt.Errorf("team %s is a %w", opts.Name, errdefs.ErrTeamUpdateSystem)
	}
	if stored.revision == "" {
		// This kukeond could not check what an apply would replace.
		return nil, fmt.Errorf("update team %s: %w", opts.Name, errdefs.ErrDaemonMethodUnsupported)
	}
	if revision != "" && stored.revision != revision {
		return nil, teamChanged(opts.Name)
	}
	defaults, _, err := readDefaults(ctx, opts.Client, stored.team.Metadata.Realm)
	if err != nil {
		return nil, err
	}
	sources, err := Sources(ctx, opts.Client)
	if err != nil {
		return nil, err
	}
	u := &update{stored: stored, choice: opts.RepositoryFile}
	req := request{
		command: "kuke team update " + opts.Name, origin: Origin{Kind: OriginStored}, defaults: defaults,
		team: stored.team, have: injectedSources(opts.Sources), versions: v, stored: stored,
	}
	cleanup, err := u.readProject(ctx, opts, &req, sources)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	if u.plan, err = plan(ctx, opts.Client, req); err != nil {
		return nil, updateError(err, v)
	}
	u.changes, err = planChanges(ctx, opts.Client, u.plan, stored.team, sources)
	return u, err
}

func teamChanged(name string) error {
	return fmt.Errorf("%w: team %q", errdefs.ErrTeamChanged, name)
}

// updateError keeps a failed update from telling the operator to rerun it:
// nothing was written, and an update is not resumed.
func updateError(err error, v versions) error {
	if v.policy == versionsExact && !errors.Is(err, errdefs.ErrTeamChanged) {
		return fmt.Errorf("compose the previewed versions: %w; nothing was written", err)
	}
	return err
}

// readProject fetches the team's project at its stored ref, settles whether
// the update uses its kuketeam.yaml, and sets req accordingly. It returns
// the cleanup of the fetched tree.
func (u *update) readProject(
	ctx context.Context, opts UpdateOptions, req *request, sources map[string]config.SourceSpec,
) (func(), error) {
	done := func() {}
	if record := u.stored.status.RepositoryFile; record != nil {
		u.file.Recorded, u.file.Used = true, record.Used
		if u.choice != nil && *u.choice != record.Used {
			return nil, fileChoiceError(opts.Name, record.Used)
		}
	} else if u.choice != nil {
		u.file.Used = *u.choice
		req.file = &fileRecord{}
	}
	if err := u.compareImport(); err != nil {
		return nil, err
	}
	project := u.stored.team.Spec.ProjectSource
	if project == nil {
		if u.file.Used {
			return nil, fmt.Errorf("%w: team %s has no project to read %s from",
				errdefs.ErrInvalidTeam, opts.Name, teamFileName)
		}
		return done, nil
	}
	fetch, err := resolveEntry(*project, "spec.projectSource", opts.Name, true, sources)
	if err != nil {
		return nil, err
	}
	fetch.Name = config.ProjectSourceName
	if err = checkSourceURL(fetch); err != nil {
		return nil, err
	}
	pins := req.versions.pins([]config.Source{fetch})
	// An injected tree has no commit to be exact about.
	if opts.Sources[config.ProjectSourceName] == nil {
		if err = checkExactVersions(req.versions, map[string]bool{fetch.Name: true}, pins); err != nil {
			return nil, err
		}
	}
	have, cleanup, err := withProject(ctx, opts.Client, opts.Sources, fetch, pins)
	if err != nil {
		return nil, updateError(err, req.versions)
	}
	req.have = have
	if err = u.readFile(req, have.trees[config.ProjectSourceName], fetch); err != nil {
		cleanup()
		return nil, err
	}
	return cleanup, nil
}

// compareImport settles whether the stored team was edited since its import.
func (u *update) compareImport() error {
	record := u.stored.status.RepositoryFile
	switch {
	case record == nil, record.Used && record.Imported == nil:
		u.file.Edited = EditedUnknown
	case !record.Used:
	default:
		edited, err := editedSince(u.stored.team, record)
		if err != nil {
			return err
		}
		u.file.Edited = EditedNo
		if edited {
			u.file.Edited = EditedYes
		}
	}
	return nil
}

func fileChoiceError(team string, used bool) error {
	if used {
		return fmt.Errorf("%w: team %s is recorded as using its repository's %s; to stop, create it again with "+
			"kuke create team %s --source ADDRESS --no-repo-file --force", errdefs.ErrInvalidTeam, team, teamFileName, team)
	}
	return fmt.Errorf("%w: team %s is recorded as not using its repository's %s; to use it, create the team "+
		"again with kuke create team %s --source ADDRESS --force", errdefs.ErrInvalidTeam, team, teamFileName, team)
}

// readFile looks for the kuketeam.yaml in the project's tree and, when the
// update uses it, makes it the declaration. The file is not even decoded
// otherwise, so an invalid one never blocks a team that does not use it.
func (u *update) readFile(req *request, tree fs.FS, fetch config.Source) error {
	name := u.stored.team.Metadata.Name
	if tree != nil {
		_, err := fs.Stat(tree, teamFileName)
		u.file.Found = err == nil
	}
	if !u.file.Used {
		return nil
	}
	if !u.file.Found {
		return fmt.Errorf("%w: team %s uses its repository's %s, and there is none at %s",
			errdefs.ErrInvalidTeam, name, teamFileName, sourceRef(fetch))
	}
	declared, err := readTreeTeam(tree, "update team "+name)
	if err != nil {
		return err
	}
	u.notes = projectNotes(declared.Spec.ProjectSource, fetch)
	team, _, err := declaration(AddOptions{}, name, declared, Origin{})
	if err != nil {
		return err
	}
	team.Spec.ProjectSource = updatedProject(declared.Spec.ProjectSource, u.stored.team)
	imported, err := config.Declaration(team)
	if err != nil {
		return err
	}
	req.file = &fileRecord{imported: imported}
	team.Spec.Secrets = keepBindings(u.stored.team.Spec.Secrets, team.Spec.Secrets)
	req.team = team
	req.origin = Origin{
		Kind:   OriginRepository,
		Detail: teamFileName + " at " + shortCommit(req.have.commits[config.ProjectSourceName]),
	}
	return nil
}

// updatedProject is the project of an updated team: the stored repository
// and ref, and the file's clone path. The default path is left out when the
// stored team leaves it out.
func updatedProject(declared *config.Source, stored *config.Team) *config.Source {
	project := *stored.Spec.ProjectSource
	project.Name, project.Git = config.ProjectSourceName, project.Git.Clone()
	path := defaultClonePath(stored.Metadata.Name)
	if declared != nil && declared.ClonePath != "" {
		path = declared.ClonePath
	}
	if project.ClonePath != "" || path != defaultClonePath(stored.Metadata.Name) {
		project.ClonePath = path
	}
	return &project
}

// projectNotes say where the file names another project ref or repository
// than the team's, which an update keeps.
func projectNotes(declared *config.Source, fetch config.Source) []string {
	var notes []string
	if declared == nil {
		return nil
	}
	if declared.URL != "" && !gitcred.SameRepository(declared.URL, fetch.URL) {
		notes = append(notes, fmt.Sprintf("%s names the project %s; the team keeps %s",
			teamFileName, gitcred.ShortForm(declared.URL), gitcred.ShortForm(fetch.URL)))
	}
	if hasRef(*declared) && sourceRef(*declared) != sourceRef(fetch) {
		notes = append(notes, fmt.Sprintf("%s declares the project at %s; the team keeps %s, which is changed "+
			"by editing the team", teamFileName, sourceRef(*declared), sourceRef(fetch)))
	}
	return notes
}

// keepBindings is the stored bindings, each replaced by the file's own of the
// same name, followed by the file's other ones. The stored order is kept, so
// an unchanged binding is no difference.
func keepBindings(stored, declared []config.SecretBinding) []config.SecretBinding {
	out := slices.Clone(stored)
	for _, binding := range declared {
		i := slices.IndexFunc(out, func(b config.SecretBinding) bool { return b.Name == binding.Name })
		if i < 0 {
			out = append(out, binding)
		} else {
			out[i] = binding
		}
	}
	return out
}

// preview is the update as it leaves this process: masked.
func (u *update) preview() (*UpdatePreview, error) {
	digest, err := u.digest()
	if err != nil {
		return nil, err
	}
	before, after := u.stored.status.Sources, u.plan.Status.Sources
	out := &UpdatePreview{
		Team: u.plan.Team.Metadata.Name,
		Token: UpdateToken{
			Revision: u.stored.revision, Sources: []kukeonv1.TeamSourceVersion{},
			RepositoryFile: u.choice, Result: digest,
		},
		Sources: updateSources(before, after), SourcesRecorded: len(before) > 0,
		File: u.file, Documents: []UpdateDocument{}, SharedBlueprint: []UpdateBlueprintUse{},
		CommitsChanged: !sameVersions(before, after),
		// Not slices.Concat: it returns nil, which is null in JSON, when all
		// its arguments are empty.
		MissingSecrets: append([]string{}, u.plan.MissingSecrets...),
		CreateSecrets:  append([]string{}, u.plan.CreateSecrets...),
		Notes:          append(append([]string{}, u.notes...), u.plan.Notes...),
		Cells:          append([]DeclaredCell{}, u.plan.Cells...),
	}
	for _, source := range after {
		out.Token.Sources = append(out.Token.Sources, kukeonv1.TeamSourceVersion(source))
	}
	for _, doc := range u.changes.documents {
		masked := UpdateDocument{Kind: doc.Kind, Name: doc.Name, Scope: doc.Scope, Action: doc.action()}
		if masked.Before, masked.After, err = maskPair(doc.Before, doc.After); err != nil {
			return nil, err
		}
		out.Documents = append(out.Documents, masked)
	}
	for _, use := range u.changes.users {
		out.SharedBlueprint = append(out.SharedBlueprint, blueprintUses(use)...)
	}
	choosing := u.choice != nil && !u.file.Recorded
	// A declared cell that is missing — one an earlier apply could not
	// create — is something to apply too.
	creating := slices.ContainsFunc(out.Cells, func(c DeclaredCell) bool { return c.Action == DeclaredCreate })
	out.UpToDate = len(out.Documents) == 0 && !out.CommitsChanged && !choosing && !creating
	return out, nil
}

// updateSources pairs the versions on both sides by source name.
func updateSources(before, after []api.TeamSourceStatus) []UpdateSource {
	out := []UpdateSource{}
	at := func(name string) *UpdateSource {
		i := slices.IndexFunc(out, func(s UpdateSource) bool { return s.Name == name })
		if i < 0 {
			out = append(out, UpdateSource{Name: name})
			i = len(out) - 1
		}
		return &out[i]
	}
	version := func(s api.TeamSourceStatus) *UpdateVersion {
		return &UpdateVersion{URL: s.URL, Ref: s.Ref, Commit: s.Commit}
	}
	for _, source := range before {
		at(source.Name).Before = version(source)
	}
	for _, source := range after {
		at(source.Name).After = version(source)
	}
	slices.SortFunc(out, func(a, b UpdateSource) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func blueprintUses(use blueprintUsers) []UpdateBlueprintUse {
	byTeam := map[string][]string{}
	for _, user := range use.users {
		byTeam[user.team] = append(byTeam[user.team], user.name)
	}
	out := make([]UpdateBlueprintUse, 0, len(byTeam))
	for team, configs := range byTeam {
		slices.Sort(configs)
		out = append(out, UpdateBlueprintUse{Blueprint: use.blueprint, Team: team, Configs: configs})
	}
	slices.SortFunc(out, func(a, b UpdateBlueprintUse) int { return strings.Compare(a.Team, b.Team) })
	return out
}

// resultKey keys the digest of a preview. A digest of unmasked documents would
// let whoever sees the masked ones test guesses of a short value against it.
// A restarted server has another key, which only makes a preview out of date.
var resultKey = sync.OnceValues(func() ([]byte, error) { //nolint:gochecknoglobals // per-process key
	key := make([]byte, sha256.Size)
	_, err := rand.Read(key)
	return key, err
})

// digestInput is what a preview's digest covers.
type digestInput struct {
	Documents     []document `json:"documents"`
	Users         []string   `json:"users"`
	Team          []byte     `json:"team"`
	Status        []byte     `json:"status"`
	Composed      []byte     `json:"composed"`
	Realm         []byte     `json:"realm"`
	Sources       [][]byte   `json:"sources"`
	CreateSecrets []string   `json:"createSecrets"`
	// Harnesses are the installed harness Blueprints the Configs were
	// composed against (issue #1731).
	Harnesses []byte `json:"harnesses"`
}

// digest identifies what the update was compared with and everything it would
// write, unmasked. It changes when the TeamDefaults, a Source, a Config or a
// blueprint change what the preview showed.
func (u *update) digest() (string, error) {
	key, err := resultKey()
	if err != nil {
		return "", fmt.Errorf("preview key: %w", err)
	}
	team, err := yaml.Marshal(u.plan.Team)
	if err != nil {
		return "", fmt.Errorf("encode team: %w", err)
	}
	status, err := yaml.Marshal(u.plan.Status)
	if err != nil {
		return "", fmt.Errorf("encode team status: %w", err)
	}
	composed, err := u.plan.composed.MarshalYAML()
	if err != nil {
		return "", err
	}
	harnesses, err := json.Marshal(u.plan.composed.Blueprints)
	if err != nil {
		return "", fmt.Errorf("encode harnesses: %w", err)
	}
	users := make([]string, 0, len(u.changes.users))
	for _, use := range u.changes.users {
		users = append(users, use.blueprint+": "+describeUsers(use.users))
	}
	mac := hmac.New(sha256.New, key)
	err = json.NewEncoder(mac).Encode(digestInput{
		Documents: u.changes.documents, Users: users,
		Team: team, Status: status, Composed: composed,
		Realm: u.plan.realmDoc, Sources: u.plan.sourceDocs, CreateSecrets: u.plan.CreateSecrets,
		Harnesses: harnesses,
	})
	if err != nil {
		return "", fmt.Errorf("identify the preview: %w", err)
	}
	return hex.EncodeToString(mac.Sum(nil)), nil
}
