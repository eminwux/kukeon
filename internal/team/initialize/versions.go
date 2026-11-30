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
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/eminwux/kukeon/internal/gitcred"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/config"
	"gopkg.in/yaml.v3"
)

// Source versions (issue #1849). kukeond stores, beside each Team, the commit
// every source was read at. A recomposition reads the same commits, so it
// never picks up new definitions on its own. Only a source that is new to
// the team, or whose repository or ref changed, is resolved again. Update,
// create and init --upgrade read what every ref points to now.

// storedRecord is a stored Team with what kukeond keeps beside it.
type storedRecord struct {
	team *config.Team
	// status is never nil; it is empty when nothing is recorded.
	status *api.TeamStatus
	// revision identifies the Team and its status together. It is empty
	// from a kukeond that predates team revisions.
	revision string
}

// readStored reads the stored Team name of realm default, or nil when none is
// stored.
func readStored(ctx context.Context, client Client, name string) (*storedRecord, error) {
	got, err := client.GetTeam(ctx, kukeonv1.TeamRef{Name: name, Realm: config.DefaultRealm})
	if err != nil {
		return nil, requestError("lookup", "team "+name, err)
	}
	if !got.Exists {
		return nil, nil //nolint:nilnil // an unstored team is an answer, not an error
	}
	team, err := config.DecodeTeam(bytes.NewReader(got.Document))
	if err != nil {
		return nil, fmt.Errorf("stored team %s: %w", name, err)
	}
	status := &api.TeamStatus{}
	if len(got.Status) > 0 {
		if err = config.DecodeStrict(bytes.NewReader(got.Status), status); err != nil {
			return nil, fmt.Errorf("stored team %s: status: %w", name, err)
		}
	}
	return &storedRecord{team: team, status: status, revision: got.Revision}, nil
}

// TeamStatus reads what kukeond recorded beside the stored Team name; it is
// empty when nothing is recorded.
func TeamStatus(ctx context.Context, client Client, name string) (*api.TeamStatus, error) {
	stored, err := readStored(ctx, client, name)
	if err != nil {
		return nil, err
	}
	if stored == nil {
		return nil, notStored(name, config.DefaultRealm)
	}
	return stored.status, nil
}

// versionPolicy says which commits a composition reads its sources at.
type versionPolicy int

const (
	// versionsCurrent reads what each declared ref points to now.
	versionsCurrent versionPolicy = iota
	// versionsRecorded reads the recorded commit of every source whose
	// repository and ref are unchanged, and resolves the others.
	versionsRecorded
	// versionsExact reads exactly the given commits, and fails for a source
	// that has none.
	versionsExact
)

// versions are the commits a request may read its sources at.
type versions struct {
	policy  versionPolicy
	sources []api.TeamSourceStatus
}

// recordedVersions recomposes a stored team at its recorded commits.
func recordedVersions(stored *storedRecord) versions {
	return versions{policy: versionsRecorded, sources: stored.status.Sources}
}

// pins maps the name of each source in declared that has a usable commit to
// that commit.
func (v versions) pins(declared []config.Source) map[string]string {
	out := map[string]string{}
	if v.policy == versionsCurrent {
		return out
	}
	for _, source := range declared {
		i := slices.IndexFunc(v.sources, func(recorded api.TeamSourceStatus) bool {
			return recorded.Name == source.Name && recorded.Ref == sourceRef(source) &&
				gitcred.SameRepository(recorded.URL, source.URL) && isCommitID(recorded.Commit)
		})
		if i >= 0 {
			out[source.Name] = v.sources[i].Commit
		}
	}
	return out
}

// notes say which sources a recomposition could not read at a recorded
// commit, so a version never moves silently.
func (v versions) notes(team string, pins map[string]string, read []api.TeamSourceStatus) []string {
	if v.policy != versionsRecorded {
		return nil
	}
	var resolved []string
	for _, source := range read {
		if _, pinned := pins[source.Name]; !pinned {
			resolved = append(resolved,
				fmt.Sprintf("%s (%s at %s)", source.Name, source.Ref, shortCommit(source.Commit)))
		}
	}
	switch {
	case len(resolved) == 0:
		return nil
	case len(v.sources) == 0:
		return []string{fmt.Sprintf("team %s had no recorded source versions: its refs were resolved now and "+
			"their commits are recorded: %s", team, strings.Join(resolved, ", "))}
	default:
		return []string{"sources that are new to the team, or whose repository or ref changed, were resolved now: " +
			strings.Join(resolved, ", ")}
	}
}

// isCommitID reports whether commit is a full object ID. A recorded commit
// reaches git as an argument, so nothing else is used.
func isCommitID(commit string) bool {
	return (len(commit) == sha1CommitLength || len(commit) == sha256CommitLength) &&
		strings.Trim(commit, "0123456789abcdef") == ""
}

// recordedVersionError is a failure to read or compose a team's recorded
// definitions. Its message names the command that moves them, so withRerun
// does not suggest rerunning the one that failed.
type recordedVersionError struct{ err error }

func (e *recordedVersionError) Error() string { return e.err.Error() }
func (e *recordedVersionError) Unwrap() error { return e.err }

// recordedError adds, to a failure of a composition that read recorded
// commits, how to move the team to other ones.
func recordedError(err error, team *config.Team, v versions, pins map[string]string) error {
	if v.policy != versionsRecorded || len(pins) == 0 {
		return err
	}
	remedy := "to preview newer versions, run kuke team update " + team.Metadata.Name
	if isSystemTeam(team) {
		remedy = "to move to newer versions, run " + upgradeCommand
	}
	return &recordedVersionError{err: fmt.Errorf(
		"%w; nothing was written. The team's definitions were read at their recorded commits: %s", err, remedy)}
}

// isSystemTeam reports whether team is one kuke team init manages. A user
// team named default, stored before that name was reserved, is not.
func isSystemTeam(team *config.Team) bool {
	return team.Metadata.Name == majordomoName || config.IsSystemDefaultTeam(team)
}

// sameVersions reports whether two records name the same commits.
func sameVersions(a, b []api.TeamSourceStatus) bool {
	key := func(x, y api.TeamSourceStatus) int { return strings.Compare(x.Name, y.Name) }
	return slices.Equal(slices.SortedFunc(slices.Values(a), key), slices.SortedFunc(slices.Values(b), key))
}

// fileRecord is what an application records about the repository's
// kuketeam.yaml.
type fileRecord struct {
	// imported is the declaration read from the file, before any override;
	// nil when the team does not use the file.
	imported *config.Team
}

// repositoryFile is the record in its stored form.
func (f *fileRecord) repositoryFile() *api.TeamRepositoryFile {
	if f.imported == nil {
		return &api.TeamRepositoryFile{}
	}
	team := cloneTeam(f.imported)
	name := team.Metadata.Name
	for i := range team.Spec.Sources {
		toReference(&team.Spec.Sources[i], storedName(team.Spec.Sources[i], name, false), false)
	}
	if project := team.Spec.ProjectSource; project != nil {
		toReference(project, storedName(*project, name, true), true)
		// The default path names the team, which may be renamed later.
		if project.ClonePath == defaultClonePath(name) {
			project.ClonePath = ""
		}
	}
	return &api.TeamRepositoryFile{Used: true, Imported: &team.Spec}
}

func defaultClonePath(team string) string { return "/home/user/" + team }

// editedSince reports whether team was edited since file was imported: whether
// an update from the file could take something away. The project's
// repository and ref are not compared, because an update keeps them. Of the
// secret bindings only the file's own are, because composition records the
// others and an update keeps them too.
func editedSince(team *config.Team, file *api.TeamRepositoryFile) (bool, error) {
	if file == nil || file.Imported == nil {
		return false, errors.New("no import is recorded")
	}
	for _, imported := range file.Imported.Secrets {
		if now, ok := findSecret(team.Spec.Secrets, imported.Name); ok && !reflect.DeepEqual(now, imported) {
			return true, nil
		}
	}
	authored := func(spec config.TeamSpec) ([]byte, error) {
		spec.Secrets = nil
		if spec.ProjectSource != nil {
			path := spec.ProjectSource.ClonePath
			if path == defaultClonePath(team.Metadata.Name) {
				path = ""
			}
			spec.ProjectSource = &config.Source{ClonePath: path}
		}
		return yaml.Marshal(spec)
	}
	now, err := authored(team.Spec)
	if err != nil {
		return false, fmt.Errorf("encode team: %w", err)
	}
	imported, err := authored(*file.Imported)
	if err != nil {
		return false, fmt.Errorf("encode imported team: %w", err)
	}
	return !bytes.Equal(now, imported), nil
}

func findSecret(bindings []config.SecretBinding, name string) (config.SecretBinding, bool) {
	i := slices.IndexFunc(bindings, func(b config.SecretBinding) bool { return b.Name == name })
	if i < 0 {
		return config.SecretBinding{}, false
	}
	return bindings[i], true
}
