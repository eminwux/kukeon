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

package initialize

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/eminwux/kukeon/internal/gitcred"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/config"
)

const upgradeCommand = "kuke team init --upgrade"

// upgrade is `kuke team init --upgrade` (issues #1638, #1643): it moves the
// stored kukeon Source to the revision the running kuke was built from and
// recomposes the kuke team from what its refs point to now, recording the
// commits (#1849). Only the Source's branch, tag and commit change.
// A kukeon Source with another URL is the operator's and is left alone.
// It never creates the kuke team, and recomposes no other team: the teams
// that inherit the defaults are named in the notes.
//
//nolint:gocyclo,cyclop,funlen // one decision per stored document
func upgrade(ctx context.Context, opts *InitOptions) (Outcome, error) {
	if opts.Force || opts.Reapply {
		return Outcome{}, errors.New("init: --upgrade excludes --force and --reapply: " +
			"--upgrade re-pins the kukeon source of the stored kuke team, --force replaces the team, " +
			"--reapply recomposes it at its stored revision")
	}
	pin := config.KukeonSource()
	if opts.Pin != nil {
		pin = *opts.Pin
	}

	record, err := readStored(ctx, opts.Client, majordomoName)
	if err != nil {
		return Outcome{}, fmt.Errorf("init: %w", err)
	}
	var stored *config.Team
	if record != nil {
		stored = record.team
	}
	defaults, _, err := readDefaults(ctx, opts.Client, config.DefaultRealm)
	if err != nil {
		return Outcome{}, fmt.Errorf("init: %w", err)
	}
	sources, err := Sources(ctx, opts.Client)
	if err != nil {
		return Outcome{}, fmt.Errorf("init: %w", err)
	}

	var notes []string
	// writes are the Sources this upgrade stores: the re-pinned kukeon Source.
	writes := map[string]config.SourceSpec{}

	kukeon, have := sources[config.KukeonSourceName]
	sourceChanged := false
	switch {
	case !have && stored == nil:
		// Nothing to upgrade: kuke team init creates both.
	case !have:
		// The kuke team reads a kukeon Source that is not stored.
		kukeon = config.SourceSpec{URL: config.KukeonSourceURL, Branch: pin.Branch, Tag: pin.Tag, Commit: pin.Commit}
		sourceChanged = true
		notes = append(notes, "Source kukeon: stored at "+kukeon.Revision())
	case !gitcred.SameRepository(kukeon.URL, config.KukeonSourceURL):
		notes = append(notes, fmt.Sprintf("Source kukeon points at %s, not %s; left at %s",
			kukeon.URL, config.KukeonSourceURL, kukeon.Revision()))
	case kukeon.Branch != pin.Branch || kukeon.Tag != pin.Tag || kukeon.Commit != pin.Commit:
		old := kukeon.Revision()
		kukeon.Branch, kukeon.Tag, kukeon.Commit = pin.Branch, pin.Tag, pin.Commit
		sourceChanged = true
		notes = append(notes, fmt.Sprintf("Source kukeon: %s -> %s", old, kukeon.Revision()))
	}
	if sourceChanged {
		writes[config.KukeonSourceName] = kukeon
	}
	changed := sourceChanged

	// Every installed harness is rendered again before the kuke team is
	// recomposed (issue #1731); a team composes against the new ones.
	after := maps.Clone(sources)
	maps.Copy(after, writes)
	refresh, err := refreshHarnesses(ctx, *opts, after, pin)
	opts.cleanup = refresh.cleanup
	if err != nil {
		return Outcome{}, fmt.Errorf("init: %w", err)
	}
	opts.installed = installedOf(refresh.rendered)
	notes = append(notes, refresh.notes(opts.DryRun)...)
	// writeRefresh writes the rendered harnesses when no team apply does.
	writeRefresh := func() error {
		if opts.DryRun || len(refresh.rendered) == 0 {
			return nil
		}
		if writeErr := writeHarnesses(ctx, opts.Client, refresh.rendered); writeErr != nil {
			return fmt.Errorf("init: install harnesses: %w", writeErr)
		}
		return nil
	}

	if stored == nil {
		if err = writeRefresh(); err != nil {
			return Outcome{}, err
		}
		if changed && !opts.DryRun {
			if err = applySources(ctx, opts.Client, writes, defaults, false); err != nil {
				return Outcome{}, fmt.Errorf("init: %w", err)
			}
		}
		if sourceChanged {
			inheriting, inhErr := inheritingNotes(ctx, opts.Client)
			if inhErr != nil {
				return Outcome{}, fmt.Errorf("init: %w", inhErr)
			}
			notes = append(notes, inheriting...)
		}
		if !changed {
			notes = append(notes, "Source kukeon already at "+pin.Revision())
		}
		notes = append(notes, "team kuke is not stored; run kuke team init to create it")
		return Outcome{Notes: notes}, nil
	}

	// A tag or commit that is already right has nothing new to read. A
	// branch may: recompositions stay at the recorded commits, so this is
	// what moves the system teams along it (#1849).
	if !changed && kukeon.Branch == "" && !followsBranch(record) {
		if err = writeRefresh(); err != nil {
			return Outcome{}, err
		}
		notes = append(notes, "Source kukeon already at "+pin.Revision())
		return Outcome{Notes: notes}, nil
	}

	out, err := run(ctx, opts.Options, request{
		command:     upgradeCommand,
		origin:      Origin{Kind: OriginStored},
		defaults:    defaults,
		team:        stored,
		have:        injectedSources(opts.Sources),
		sources:     writes,
		stored:      record,
		onlyIfMoved: !changed,
		installed:   opts.installed,
		write:       refresh.rendered,
	})
	if err != nil {
		// The harnesses that were not rendered again are named with it.
		if len(refresh.warnings) > 0 {
			err = fmt.Errorf("%w; %s", err, strings.Join(refresh.warnings, "; "))
		}
		return out, err
	}
	if out.Plan == nil {
		if err = writeRefresh(); err != nil {
			return Outcome{}, err
		}
		notes = append(notes, "Source kukeon already at "+pin.Revision())
		return Outcome{Notes: notes}, nil
	}
	if sourceChanged {
		inheriting, inhErr := inheritingNotes(ctx, opts.Client)
		if inhErr != nil {
			return out, fmt.Errorf("init: %w", inhErr)
		}
		notes = append(notes, inheriting...)
	}
	if out.Plan != nil {
		out.Plan.Notes = append(slices.Clone(notes), out.Plan.Notes...)
	}
	if out.Result != nil {
		out.Result.Notes = append(slices.Clone(notes), out.Result.Notes...)
	}
	return out, nil
}

// followsBranch reports whether a stored team read a source from a branch.
func followsBranch(stored *storedRecord) bool {
	return slices.ContainsFunc(stored.status.Sources, func(s api.TeamSourceStatus) bool {
		return strings.HasPrefix(s.Ref, "branch ")
	})
}

// inheritingNotes names the stored teams other than kuke that inherit the
// TeamDefaults, and how to recompose each: --upgrade recomposes only kuke.
func inheritingNotes(ctx context.Context, client Client) ([]string, error) {
	teams, err := InheritingTeams(ctx, client)
	if err != nil {
		return nil, err
	}
	var notes []string
	for _, team := range teams {
		// The default team is recomposed by the same init (issue #1692).
		if team == majordomoName || team == defaultName {
			continue
		}
		notes = append(notes, fmt.Sprintf(
			"team %s inherits the defaults and was not recomposed; run kuke team apply %s", team, team))
	}
	return notes, nil
}
