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

package controller

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/eminwux/kukeon/internal/apply/parser"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// TeamApply is what a team apply carries besides its documents (issue #1849).
type TeamApply struct {
	Team string
	// Status is stored with the Team; nil stores none.
	Status *v1beta1.TeamStatus
	// IfRevision, when set, must be the stored Team's TeamRevision.
	IfRevision string
	// Secrets are created before the documents, unless they already exist.
	Secrets []intmodel.Secret
	// Harnesses names the harness Blueprints the team apply installs (issue
	// #1733): each is written only when its name is free, and kept when the
	// installed one has the same origin.
	Harnesses []string
	// harnesses marks ApplyHarnesses: the call that may write harness
	// Blueprints (issue #1731).
	harnesses bool
}

// TeamRevision identifies a stored Team by its file, which holds its
// declaration and its status.
func TeamRevision(team intmodel.Team) string {
	sum := sha256.Sum256(team.Document)
	return hex.EncodeToString(sum[:])
}

// ApplyTeam applies a team's documents, prunes what it no longer renders and
// stores the Team (issue #1849). It holds the team lock from the precondition
// to the last write, so no other team apply or delete comes in between.
func (b *Exec) ApplyTeam(docs []parser.Document, req TeamApply) (ApplyResult, error) {
	if req.Team == "" {
		return ApplyResult{}, fmt.Errorf("%w: a team apply names its team", errdefs.ErrInvalidTeam)
	}
	release, err := b.runner.LockTeams()
	if err != nil {
		return ApplyResult{}, err
	}
	defer release()
	return b.applyDocuments(docs, req.Team, req)
}

// prepareTeamApply runs after the documents' own checks and before the first
// write: it checks the precondition, then creates the missing secrets.
func (b *Exec) prepareTeamApply(pending *parser.Document, req TeamApply) error {
	if pending == nil {
		if req.Status != nil || req.IfRevision != "" {
			return fmt.Errorf("%w: a status or precondition needs the Team document", errdefs.ErrInvalidTeam)
		}
	} else if req.IfRevision != "" {
		md := pending.TeamDoc.Metadata
		stored, err := b.runner.GetTeam(intmodel.Team{
			Metadata: intmodel.TeamMetadata{Name: md.Name, Realm: md.Realm},
		})
		if err != nil && !errors.Is(err, errdefs.ErrTeamNotFound) {
			return err
		}
		if err != nil || TeamRevision(stored) != req.IfRevision {
			return fmt.Errorf("%w: team %q", errdefs.ErrTeamChanged, md.Name)
		}
	}
	for _, secret := range req.Secrets {
		// Only the name is reported, as plain text: the error must not carry
		// a secret's material, nor a second sentinel that the wire could
		// report in place of this one.
		got, err := b.GetSecret(secret)
		if err != nil {
			return fmt.Errorf("%w: look up %q", errdefs.ErrCreateTeamSecret, secret.Metadata.Name)
		}
		if got.MetadataExists {
			continue
		}
		if _, err = b.CreateSecret(secret); err != nil {
			return fmt.Errorf("%w: %q", errdefs.ErrCreateTeamSecret, secret.Metadata.Name)
		}
	}
	return nil
}
