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

package parser

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/eminwux/kukeon/internal/apischeme"
	"github.com/eminwux/kukeon/internal/cellblueprint"
	"github.com/eminwux/kukeon/internal/cellconfig"
	"github.com/eminwux/kukeon/internal/connector"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/health"
	"github.com/eminwux/kukeon/internal/secretstore"
	"github.com/eminwux/kukeon/internal/team/gitremote"
	"github.com/eminwux/kukeon/internal/util/naming"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/api/version"
	"github.com/eminwux/kukeon/pkg/team/config"
	"gopkg.in/yaml.v3"
)

// Document represents a parsed YAML document with its type information.
type Document struct {
	Index            int
	Raw              []byte
	APIVersion       v1beta1.Version
	Kind             v1beta1.Kind
	RealmDoc         *v1beta1.RealmDoc
	SpaceDoc         *v1beta1.SpaceDoc
	StackDoc         *v1beta1.StackDoc
	CellDoc          *v1beta1.CellDoc
	ContainerDoc     *v1beta1.ContainerDoc
	SecretDoc        *v1beta1.SecretDoc
	CellBlueprintDoc *v1beta1.CellBlueprintDoc
	CellConfigDoc    *v1beta1.CellConfigDoc
	VolumeDoc        *v1beta1.VolumeDoc
	HealthReportDoc  *v1beta1.HealthReportDoc
	TeamDoc          *v1beta1.TeamDoc
	TeamDefaultsDoc  *v1beta1.TeamDefaultsDoc
	SourceDoc        *v1beta1.SourceDoc
}

// ValidationError represents a validation error for a specific document.
type ValidationError struct {
	Index int
	Kind  v1beta1.Kind
	Name  string
	Err   error
}

// apiVersionError carries version.Check's message and matches
// errdefs.ErrUnsupportedAPIVersion under errors.Is.
type apiVersionError struct{ err error }

func (e apiVersionError) Error() string { return e.err.Error() }

func (e apiVersionError) Unwrap() []error {
	return []error{errdefs.ErrUnsupportedAPIVersion, e.err}
}

func (e *ValidationError) Error() string {
	if e.Name != "" {
		return fmt.Sprintf("document %d (%s %q): %v", e.Index, e.Kind, e.Name, e.Err)
	}
	return fmt.Sprintf("document %d (%s): %v", e.Index, e.Kind, e.Err)
}

// ParseDocuments reads YAML from the given reader and splits it into multiple documents.
// Documents are separated by `---` at the start of a line (optionally preceded by whitespace),
// following the YAML specification. The separator must appear on its own line.
func ParseDocuments(r io.Reader) ([][]byte, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("failed to read input: %w", err)
	}

	// Regex pattern to match document separator: --- at start of line (with optional whitespace)
	// Pattern: (?m)^\s*---\s*$
	// - (?m) enables multiline mode (^ and $ match line boundaries)
	// - ^\s* matches start of line with optional leading whitespace
	// - --- matches literal three dashes
	// - \s*$ matches optional trailing whitespace and end of line
	separatorPattern := regexp.MustCompile(`(?m)^\s*---\s*$`)

	// Split on document separator
	docs := separatorPattern.Split(string(data), -1)
	result := make([][]byte, 0, len(docs))

	for _, doc := range docs {
		doc = strings.TrimSpace(doc)
		if doc == "" {
			continue // Skip empty documents
		}
		result = append(result, []byte(doc))
	}

	if len(result) == 0 {
		return nil, errors.New("no documents found in input")
	}

	return result, nil
}

// DetectKind extracts the kind from raw YAML bytes.
func DetectKind(raw []byte) (v1beta1.Kind, error) {
	var header struct {
		Kind v1beta1.Kind `yaml:"kind"`
	}
	if err := yaml.Unmarshal(raw, &header); err != nil {
		return "", fmt.Errorf("failed to parse kind: %w", err)
	}
	return header.Kind, nil
}

// ParseDocument parses a single YAML document and returns a Document with the appropriate typed doc.
func ParseDocument(index int, raw []byte) (*Document, error) {
	doc := &Document{
		Index: index,
		Raw:   raw,
	}

	// First, detect kind
	kind, err := DetectKind(raw)
	if err != nil {
		return nil, fmt.Errorf("document %d: %w", index, err)
	}
	doc.Kind = kind

	// Parse based on kind
	switch kind {
	case v1beta1.KindRealm:
		var realmDoc v1beta1.RealmDoc
		if unmarshalErr := yaml.Unmarshal(raw, &realmDoc); unmarshalErr != nil {
			return nil, fmt.Errorf("document %d: failed to parse Realm: %w", index, unmarshalErr)
		}
		doc.RealmDoc = &realmDoc
		doc.APIVersion = realmDoc.APIVersion

	case v1beta1.KindSpace:
		var spaceDoc v1beta1.SpaceDoc
		if unmarshalErr := yaml.Unmarshal(raw, &spaceDoc); unmarshalErr != nil {
			return nil, fmt.Errorf("document %d: failed to parse Space: %w", index, unmarshalErr)
		}
		doc.SpaceDoc = &spaceDoc
		doc.APIVersion = spaceDoc.APIVersion

	case v1beta1.KindStack:
		var stackDoc v1beta1.StackDoc
		if unmarshalErr := yaml.Unmarshal(raw, &stackDoc); unmarshalErr != nil {
			return nil, fmt.Errorf("document %d: failed to parse Stack: %w", index, unmarshalErr)
		}
		doc.StackDoc = &stackDoc
		doc.APIVersion = stackDoc.APIVersion

	case v1beta1.KindCell:
		var cellDoc v1beta1.CellDoc
		if unmarshalErr := yaml.Unmarshal(raw, &cellDoc); unmarshalErr != nil {
			return nil, fmt.Errorf("document %d: failed to parse Cell: %w", index, unmarshalErr)
		}
		doc.CellDoc = &cellDoc
		doc.APIVersion = cellDoc.APIVersion

	case v1beta1.KindContainer:
		var containerDoc v1beta1.ContainerDoc
		if unmarshalErr := yaml.Unmarshal(raw, &containerDoc); unmarshalErr != nil {
			return nil, fmt.Errorf("document %d: failed to parse Container: %w", index, unmarshalErr)
		}
		doc.ContainerDoc = &containerDoc
		doc.APIVersion = containerDoc.APIVersion

	case v1beta1.KindSecret:
		var secretDoc v1beta1.SecretDoc
		if unmarshalErr := yaml.Unmarshal(raw, &secretDoc); unmarshalErr != nil {
			return nil, fmt.Errorf("document %d: failed to parse Secret: %w", index, unmarshalErr)
		}
		doc.SecretDoc = &secretDoc
		doc.APIVersion = secretDoc.APIVersion

	case v1beta1.KindCellBlueprint:
		var blueprintDoc v1beta1.CellBlueprintDoc
		if unmarshalErr := yaml.Unmarshal(raw, &blueprintDoc); unmarshalErr != nil {
			return nil, fmt.Errorf("document %d: failed to parse CellBlueprint: %w", index, unmarshalErr)
		}
		doc.CellBlueprintDoc = &blueprintDoc
		doc.APIVersion = blueprintDoc.APIVersion

	case v1beta1.KindCellConfig:
		var configDoc v1beta1.CellConfigDoc
		if unmarshalErr := yaml.Unmarshal(raw, &configDoc); unmarshalErr != nil {
			return nil, fmt.Errorf("document %d: failed to parse CellConfig: %w", index, unmarshalErr)
		}
		doc.CellConfigDoc = &configDoc
		doc.APIVersion = configDoc.APIVersion

	case v1beta1.KindVolume:
		var volumeDoc v1beta1.VolumeDoc
		if unmarshalErr := yaml.Unmarshal(raw, &volumeDoc); unmarshalErr != nil {
			return nil, fmt.Errorf("document %d: failed to parse Volume: %w", index, unmarshalErr)
		}
		doc.VolumeDoc = &volumeDoc
		doc.APIVersion = volumeDoc.APIVersion

	case v1beta1.KindHealthReport:
		// Decoded strictly, like `kuke health report submit` always has: a
		// misspelled key in a report is an error, not a dropped field.
		reportDoc, decodeErr := health.Decode(raw)
		if decodeErr != nil {
			return nil, fmt.Errorf("document %d: failed to parse HealthReport: %w", index, decodeErr)
		}
		doc.HealthReportDoc = &reportDoc
		doc.APIVersion = reportDoc.APIVersion

	case v1beta1.KindTeam:
		// Team documents decode strictly (issue #1618): an unknown or
		// misspelled field is rejected with the decoder's message, the same
		// one kuke gives for a repository's kuketeam.yaml. A status is
		// ignored: it only comes with a team apply's request (issue #1849).
		var teamDoc v1beta1.TeamDoc
		if decodeErr := config.DecodeStrictSpec(bytes.NewReader(raw), &teamDoc); decodeErr != nil {
			return nil, fmt.Errorf("document %d: failed to parse Team: %w", index, decodeErr)
		}
		doc.TeamDoc = &teamDoc
		doc.APIVersion = teamDoc.APIVersion

	case v1beta1.KindTeamDefaults:
		var defaultsDoc v1beta1.TeamDefaultsDoc
		if decodeErr := config.DecodeStrict(bytes.NewReader(raw), &defaultsDoc); decodeErr != nil {
			return nil, fmt.Errorf("document %d: failed to parse TeamDefaults: %w", index, decodeErr)
		}
		doc.TeamDefaultsDoc = &defaultsDoc
		doc.APIVersion = defaultsDoc.APIVersion

	case v1beta1.KindSource:
		var sourceDoc v1beta1.SourceDoc
		if decodeErr := config.DecodeStrict(bytes.NewReader(raw), &sourceDoc); decodeErr != nil {
			return nil, fmt.Errorf("document %d: failed to parse Source: %w", index, decodeErr)
		}
		// Teams and their Sources live in realm default (#1618 D14).
		if sourceDoc.Metadata.Realm == "" {
			sourceDoc.Metadata.Realm = config.DefaultRealm
		}
		doc.SourceDoc = &sourceDoc
		doc.APIVersion = sourceDoc.APIVersion

	default:
		// kind: CellProfile was removed in #626. Give the operator an
		// explicit migration pointer instead of the generic unknown-kind
		// error, since a YAML written for the old kind is a common stumble
		// during the cutover.
		if kind == "CellProfile" {
			return nil, fmt.Errorf(
				"document %d: %w: %s (the CellProfile kind was removed in #626 — "+
					"convert to kind: CellBlueprint and use `kuke run --from-blueprint` / `kuke run --from-config`; "+
					"see docs/site/guides/migrate-cellprofile-to-blueprint.md)",
				index, errdefs.ErrUnknownKind, kind,
			)
		}
		return nil, fmt.Errorf("document %d: %w: %s", index, errdefs.ErrUnknownKind, kind)
	}

	return doc, nil
}

// ValidateDocument validates a parsed document for required fields and constraints.
func ValidateDocument(doc *Document) *ValidationError {
	// Validate apiVersion. A user-written document must carry it: an empty
	// value is rejected rather than read as the latest version (#1633).
	if err := version.Check(string(doc.APIVersion)); err != nil {
		return &ValidationError{
			Index: doc.Index,
			Kind:  doc.Kind,
			Err:   apiVersionError{err: err},
		}
	}

	// Validate kind
	switch doc.Kind {
	case v1beta1.KindRealm, v1beta1.KindSpace, v1beta1.KindStack, v1beta1.KindCell,
		v1beta1.KindContainer, v1beta1.KindSecret, v1beta1.KindCellBlueprint,
		v1beta1.KindCellConfig, v1beta1.KindVolume, v1beta1.KindHealthReport,
		v1beta1.KindTeam, v1beta1.KindTeamDefaults, v1beta1.KindSource:
		// Valid kind
	default:
		return &ValidationError{
			Index: doc.Index,
			Kind:  doc.Kind,
			Err:   fmt.Errorf("%w: %s", errdefs.ErrUnknownKind, doc.Kind),
		}
	}

	// Validate resource-specific fields
	switch doc.Kind {
	case v1beta1.KindRealm:
		if doc.RealmDoc == nil {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Err:   errors.New("realm document is nil"),
			}
		}
		if doc.RealmDoc.Metadata.Name == "" {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Err:   errors.New("metadata.name is required"),
			}
		}

	case v1beta1.KindSpace:
		if doc.SpaceDoc == nil {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Err:   errors.New("space document is nil"),
			}
		}
		if doc.SpaceDoc.Metadata.Name == "" {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Name:  doc.SpaceDoc.Metadata.Name,
				Err:   errors.New("metadata.name is required"),
			}
		}
		if doc.SpaceDoc.Spec.RealmID == "" {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Name:  doc.SpaceDoc.Metadata.Name,
				Err:   errors.New("spec.realmId is required"),
			}
		}

	case v1beta1.KindStack:
		if doc.StackDoc == nil {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Err:   errors.New("stack document is nil"),
			}
		}
		if doc.StackDoc.Metadata.Name == "" {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Err:   errors.New("metadata.name is required"),
			}
		}
		if doc.StackDoc.Spec.RealmID == "" {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Name:  doc.StackDoc.Metadata.Name,
				Err:   errors.New("spec.realmId is required"),
			}
		}
		if doc.StackDoc.Spec.SpaceID == "" {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Name:  doc.StackDoc.Metadata.Name,
				Err:   errors.New("spec.spaceId is required"),
			}
		}

	case v1beta1.KindCell:
		if doc.CellDoc == nil {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Err:   errors.New("cell document is nil"),
			}
		}
		if doc.CellDoc.Metadata.Name == "" {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Err:   errors.New("metadata.name is required"),
			}
		}
		if doc.CellDoc.Spec.RealmID == "" {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Name:  doc.CellDoc.Metadata.Name,
				Err:   errors.New("spec.realmId is required"),
			}
		}
		if doc.CellDoc.Spec.SpaceID == "" {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Name:  doc.CellDoc.Metadata.Name,
				Err:   errors.New("spec.spaceId is required"),
			}
		}
		if doc.CellDoc.Spec.StackID == "" {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Name:  doc.CellDoc.Metadata.Name,
				Err:   errors.New("spec.stackId is required"),
			}
		}
		if len(doc.CellDoc.Spec.Containers) == 0 {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Name:  doc.CellDoc.Metadata.Name,
				Err:   errors.New("spec.containers is required and cannot be empty"),
			}
		}
		// A container embedded in a Cell gets the checks a Container
		// document gets: without them a relative secret mountPath fails only
		// at container creation, after the cell is half provisioned, and the
		// repo errors are never caught (issue #1979).
		for i := range doc.CellDoc.Spec.Containers {
			container := &doc.CellDoc.Spec.Containers[i]
			containerErr := validateSecrets(container.Secrets)
			if containerErr == nil {
				containerErr = validateRepos(container.Repos)
			}
			if containerErr != nil {
				return &ValidationError{
					Index: doc.Index,
					Kind:  doc.Kind,
					Name:  doc.CellDoc.Metadata.Name,
					Err:   fmt.Errorf("spec.containers[%d] %q: %w", i, container.ID, containerErr),
				}
			}
		}

	case v1beta1.KindContainer:
		if doc.ContainerDoc == nil {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Err:   errors.New("container document is nil"),
			}
		}
		if doc.ContainerDoc.Metadata.Name == "" {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Err:   errors.New("metadata.name is required"),
			}
		}
		if doc.ContainerDoc.Spec.RealmID == "" {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Name:  doc.ContainerDoc.Metadata.Name,
				Err:   errors.New("spec.realmId is required"),
			}
		}
		if doc.ContainerDoc.Spec.SpaceID == "" {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Name:  doc.ContainerDoc.Metadata.Name,
				Err:   errors.New("spec.spaceId is required"),
			}
		}
		if doc.ContainerDoc.Spec.StackID == "" {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Name:  doc.ContainerDoc.Metadata.Name,
				Err:   errors.New("spec.stackId is required"),
			}
		}
		if doc.ContainerDoc.Spec.CellID == "" {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Name:  doc.ContainerDoc.Metadata.Name,
				Err:   errors.New("spec.cellId is required"),
			}
		}
		if doc.ContainerDoc.Spec.Image == "" {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Name:  doc.ContainerDoc.Metadata.Name,
				Err:   errors.New("spec.image is required"),
			}
		}
		if secretErr := validateSecrets(doc.ContainerDoc.Spec.Secrets); secretErr != nil {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Name:  doc.ContainerDoc.Metadata.Name,
				Err:   secretErr,
			}
		}
		if repoErr := validateRepos(doc.ContainerDoc.Spec.Repos); repoErr != nil {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Name:  doc.ContainerDoc.Metadata.Name,
				Err:   repoErr,
			}
		}

	case v1beta1.KindSecret:
		if doc.SecretDoc == nil {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Err:   errors.New("secret document is nil"),
			}
		}
		if doc.SecretDoc.Metadata.Name == "" {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Err:   errors.New("metadata.name is required"),
			}
		}
		// The sidecar names fail the shared name rule too; report them as reserved.
		if doc.SecretDoc.Metadata.Name == secretstore.TypesDir || doc.SecretDoc.Metadata.Name == secretstore.MetaDir {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Name:  doc.SecretDoc.Metadata.Name,
				Err:   errdefs.ErrSecretReservedName,
			}
		}
		if secretErr := validateSecretScope(doc.SecretDoc.Metadata); secretErr != nil {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Name:  doc.SecretDoc.Metadata.Name,
				Err:   secretErr,
			}
		}
		if specErr := validateSecretSpec(*doc.SecretDoc); specErr != nil {
			return &ValidationError{
				Index: doc.Index,
				Kind:  doc.Kind,
				Name:  doc.SecretDoc.Metadata.Name,
				Err:   specErr,
			}
		}

	case v1beta1.KindCellBlueprint:
		if validationErr := validateBlueprint(doc); validationErr != nil {
			return validationErr
		}

	case v1beta1.KindCellConfig:
		if validationErr := validateConfig(doc); validationErr != nil {
			return validationErr
		}

	case v1beta1.KindVolume:
		if validationErr := validateVolume(doc); validationErr != nil {
			return validationErr
		}

	case v1beta1.KindHealthReport:
		if validationErr := validateHealthReport(doc); validationErr != nil {
			return validationErr
		}

	case v1beta1.KindTeam:
		if validationErr := validateTeam(doc); validationErr != nil {
			return validationErr
		}

	case v1beta1.KindTeamDefaults:
		if validationErr := validateTeamDefaults(doc); validationErr != nil {
			return validationErr
		}

	case v1beta1.KindSource:
		if validationErr := validateSource(doc); validationErr != nil {
			return validationErr
		}
	}

	return nil
}

// validateTeam checks a Team document as kukeond stores it (issue #1618):
// a valid name and realm, the declaration's body rules and source entries
// that only reference stored Sources (#1643, AC3). Its selections may name
// stored Sources, so they are checked against those only when kuke composes
// the team (D8).
func validateTeam(doc *Document) *ValidationError {
	if doc.TeamDoc == nil {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Err: errors.New("team document is nil")}
	}
	team := TeamConfig(doc.TeamDoc)
	if err := config.ValidateTeam(team); err != nil {
		return &ValidationError{
			Index: doc.Index, Kind: doc.Kind, Name: team.Metadata.Name,
			Err: fmt.Errorf("%w: %w", errdefs.ErrInvalidTeam, err),
		}
	}
	return nil
}

// validateTeamDefaults checks a TeamDefaults document: named default, in a
// valid realm, listing no sources (#1643, AC2), with the rules kuke applies
// before composing except the check of the sources its default roles and
// harnesses name, which are stored Sources resolved at composition (D8).
func validateTeamDefaults(doc *Document) *ValidationError {
	if doc.TeamDefaultsDoc == nil {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Err: errors.New("team defaults document is nil")}
	}
	defaults := TeamDefaultsConfig(doc.TeamDefaultsDoc)
	err := config.ValidateStoredDefaults(defaults)
	switch {
	case err != nil:
	case defaults.Metadata.Name != config.DefaultsName:
		err = fmt.Errorf("metadata.name: a realm has one TeamDefaults, named %q", config.DefaultsName)
	case !config.ValidScopeName(defaults.Metadata.Realm):
		err = errors.New("metadata.realm: require a valid realm name")
	}
	if err != nil {
		return &ValidationError{
			Index: doc.Index, Kind: doc.Kind, Name: defaults.Metadata.Name,
			Err: fmt.Errorf("%w: %w", errdefs.ErrInvalidTeam, err),
		}
	}
	return nil
}

// validateSource checks a Source document (issue #1643, AC1): a valid name
// other than project in a valid realm, an address git can fetch and exactly
// one ref.
func validateSource(doc *Document) *ValidationError {
	if doc.SourceDoc == nil {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Err: errors.New("source document is nil")}
	}
	md := doc.SourceDoc.Metadata
	err := config.ValidateSource(md.Name, doc.SourceDoc.Spec)
	switch {
	case err != nil:
	case !config.ValidScopeName(md.Realm):
		err = errors.New("metadata.realm: require a valid realm name")
	default:
		if _, urlErr := gitremote.URL(doc.SourceDoc.Spec.URL); urlErr != nil {
			err = fmt.Errorf("spec.url: %w", urlErr)
		}
	}
	if err != nil {
		return &ValidationError{
			Index: doc.Index, Kind: doc.Kind, Name: md.Name,
			Err: fmt.Errorf("%w: %w", errdefs.ErrInvalidSource, err),
		}
	}
	return nil
}

// TeamConfig converts a parsed Team document to the declaration type kuke
// composes from. The two share their spec.
func TeamConfig(doc *v1beta1.TeamDoc) *config.Team {
	return &config.Team{
		APIVersion: string(apischeme.DefaultVersion(doc.APIVersion)),
		Kind:       string(doc.Kind),
		Metadata:   config.Metadata{Name: doc.Metadata.Name, Realm: doc.Metadata.Realm},
		Spec:       doc.Spec,
	}
}

// TeamDefaultsConfig converts a parsed TeamDefaults document to the type kuke
// composes with.
func TeamDefaultsConfig(doc *v1beta1.TeamDefaultsDoc) *config.TeamDefaults {
	return &config.TeamDefaults{
		APIVersion: string(apischeme.DefaultVersion(doc.APIVersion)),
		Kind:       string(doc.Kind),
		Metadata:   config.Metadata{Name: doc.Metadata.Name, Realm: doc.Metadata.Realm},
		Spec:       doc.Spec,
	}
}

// validateSecretSpec enforces the per-type shape of a Secret's material (issue
// #1472, step 1) through the same rules the daemon applies on write.
func validateSecretSpec(doc v1beta1.SecretDoc) error {
	internal, err := apischeme.ConvertSecretDocToInternal(doc)
	if err != nil {
		return err
	}
	return secretstore.ValidateSpec(internal.Spec)
}

// validateSecretSegment rejects a single secret name or scope coordinate that
// would escape the secrets tree once fs.SecretPath filepath.Join's it into a
// host path: a "/" or "\" separator, a "." or ".." element, or a NUL byte.
// Empty values are the caller's concern (a missing coordinate is legal; an
// empty name is rejected separately), so this only guards non-empty segments.
// Issue #673.
//
// Non-empty segments must satisfy the shared name rule (naming.NamePattern,
// issue #1719), which excludes all of the above plus a leading dot, so a name
// can never shadow the secrets sidecars (.types/, .meta/, .secret-*.tmp). A
// scope coordinate (scope set) must satisfy the scope rule
// (naming.ScopeNamePattern, issue #1739).
func validateSecretSegment(value string, scope bool) error {
	if (scope && !naming.IsValidScopeSegment(value)) || (!scope && !naming.IsValidSegment(value)) {
		return errdefs.ErrSecretCoordUnsafe
	}
	return nil
}

// validateBlueprint enforces the structural contract for a kind: CellBlueprint
// document (issue #620): name + scope coordinates, a non-empty cell template,
// and the repo/secret slot shapes. The scope reachability gate (the named
// realm/space/stack must exist) runs at reconcile time against the runner, the
// same split the Secret kind uses (only the daemon can read /opt/kukeon).
func validateBlueprint(doc *Document) *ValidationError {
	if doc.CellBlueprintDoc == nil {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Err: errors.New("blueprint document is nil")}
	}
	bp := doc.CellBlueprintDoc
	if strings.TrimSpace(bp.Metadata.Name) == "" {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Err: errdefs.ErrBlueprintNameRequired}
	}
	if scopeErr := validateBlueprintScope(bp.Metadata); scopeErr != nil {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Name: bp.Metadata.Name, Err: scopeErr}
	}
	if len(bp.Spec.Cell.Containers) == 0 {
		return &ValidationError{
			Index: doc.Index,
			Kind:  doc.Kind,
			Name:  bp.Metadata.Name,
			Err:   errdefs.ErrBlueprintCellRequired,
		}
	}
	for _, c := range bp.Spec.Cell.Containers {
		if repoErr := validateBlueprintRepos(c.Repos); repoErr != nil {
			return &ValidationError{Index: doc.Index, Kind: doc.Kind, Name: bp.Metadata.Name, Err: repoErr}
		}
		if rootErr := validateBlueprintSources(c); rootErr != nil {
			return &ValidationError{Index: doc.Index, Kind: doc.Kind, Name: bp.Metadata.Name, Err: rootErr}
		}
		if secretErr := validateBlueprintSecretSlots(c.Secrets); secretErr != nil {
			return &ValidationError{Index: doc.Index, Kind: doc.Kind, Name: bp.Metadata.Name, Err: secretErr}
		}
	}
	for i := range bp.Spec.Components {
		comp := bp.Spec.Components[i]
		if secretErr := validateBlueprintSecretSlots(comp.Secrets); secretErr != nil {
			return &ValidationError{
				Index: doc.Index, Kind: doc.Kind, Name: bp.Metadata.Name,
				Err: fmt.Errorf("component %q: %w", comp.Name, secretErr),
			}
		}
		for name, mode := range comp.Modes {
			if secretErr := validateBlueprintSecretSlots(mode.Secrets); secretErr != nil {
				return &ValidationError{
					Index: doc.Index, Kind: doc.Kind, Name: bp.Metadata.Name,
					Err: fmt.Errorf("component %q mode %q: %w", comp.Name, name, secretErr),
				}
			}
		}
	}
	// Blueprint contract (#1472): typed parameters, components, harness modes,
	// and the git blocks of the template containers and their repos.
	if declErr := cellblueprint.ValidateDeclaration(*bp); declErr != nil {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Name: bp.Metadata.Name, Err: declErr}
	}
	for _, c := range bp.Spec.Cell.Containers {
		if c.Git != nil && c.Git.IdentityRef != nil {
			return &ValidationError{
				Index: doc.Index, Kind: doc.Kind, Name: bp.Metadata.Name,
				Err: fmt.Errorf("container %q: %w", c.ID, errBlueprintIdentityRef),
			}
		}
		if gitErr := apischeme.ValidateGitLayer(c.Git); gitErr != nil {
			return &ValidationError{
				Index: doc.Index, Kind: doc.Kind, Name: bp.Metadata.Name,
				Err: fmt.Errorf("container %q: %w", c.ID, gitErr),
			}
		}
		for _, r := range c.Repos {
			if r.Git != nil && r.Git.IdentityRef != nil {
				return &ValidationError{
					Index: doc.Index, Kind: doc.Kind, Name: bp.Metadata.Name,
					Err: fmt.Errorf("container %q repo %q: %w", c.ID, r.Name, errBlueprintIdentityRef),
				}
			}
			if gitErr := apischeme.ValidateRepoGit(r.Git); gitErr != nil {
				return &ValidationError{
					Index: doc.Index, Kind: doc.Kind, Name: bp.Metadata.Name,
					Err: fmt.Errorf("container %q repo %q: %w", c.ID, r.Name, gitErr),
				}
			}
		}
	}
	return nil
}

// errBlueprintIdentityRef rejects a git.identityRef on a blueprint container or
// repo. An identity is chosen per team, Config or cell (#1548) and expanded
// only from the Config, the cell and the Realm/Space/Stack defaults: one on a
// blueprint would be dropped by the merge, so it is refused where it is
// written.
var errBlueprintIdentityRef = fmt.Errorf(
	"%w: git.identityRef is not allowed on a blueprint; name the identity in the CellConfig's git block "+
		"or repo fill, or as a Realm, Space or Stack default", errdefs.ErrBlueprintInvalid)

// validateBlueprintScope enforces the Blueprint scope-coordinate contract:
// metadata.realm is always required, a deeper coordinate may only be set when
// every shallower one is, and — unlike a Secret — a Blueprint may not be
// cell-scoped (a template scoped to one cell is nonsensical, #423).
func validateBlueprintScope(md v1beta1.CellBlueprintMetadata) error {
	realm := strings.TrimSpace(md.Realm)
	space := strings.TrimSpace(md.Space)
	stack := strings.TrimSpace(md.Stack)

	if realm == "" {
		return errdefs.ErrBlueprintRealmRequired
	}
	if stack != "" && space == "" {
		return fmt.Errorf("%w (stack set without space)", errdefs.ErrBlueprintScopeIncomplete)
	}
	// The name and every coordinate become path segments under fs.BlueprintPath
	// (issue #1719).
	return validateScopeSegments(errdefs.ErrBlueprintCoordUnsafe, strings.TrimSpace(md.Name), realm, space, stack)
}

// validateHealthReport checks a kind: HealthReport document with kukeond's own
// rules (health.Validate, issue #1619), after filling what kukeond fills when
// it is left out: metadata.name, metadata.realm and spec.createdAt. Whether
// the name is already stored is decided by kukeond on create.
func validateHealthReport(doc *Document) *ValidationError {
	if doc.HealthReportDoc == nil {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Err: errors.New("health report document is nil")}
	}
	if err := health.ValidateSubmission(*doc.HealthReportDoc, time.Now()); err != nil {
		return &ValidationError{
			Index: doc.Index,
			Kind:  doc.Kind,
			Name:  doc.HealthReportDoc.Metadata.Name,
			Err:   err,
		}
	}
	return nil
}

// validateVolume enforces the structural contract for a kind: Volume document
// (issue #1018): name + scope coordinates, with cell scope structurally
// rejected. The scope reachability gate (the named realm/space/stack must
// exist) runs at reconcile time against the runner — the same split the Secret
// and Blueprint kinds use, since only the daemon can read /opt/kukeon.
func validateVolume(doc *Document) *ValidationError {
	if doc.VolumeDoc == nil {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Err: errors.New("volume document is nil")}
	}
	vol := doc.VolumeDoc
	if strings.TrimSpace(vol.Metadata.Name) == "" {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Err: errdefs.ErrVolumeNameRequired}
	}
	if scopeErr := validateVolumeScope(vol.Metadata); scopeErr != nil {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Name: vol.Metadata.Name, Err: scopeErr}
	}
	if policyErr := validateReclaimPolicy(vol.Spec.ReclaimPolicy); policyErr != nil {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Name: vol.Metadata.Name, Err: policyErr}
	}
	if tagErr := connector.ValidateVolumeTag(
		vol.Spec.Connector, vol.Spec.Method, vol.Spec.LoginMarker,
	); tagErr != nil {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Name: vol.Metadata.Name, Err: tagErr}
	}
	if hostErr := connector.ValidateVolumeHost(
		vol.Spec.HostPath, vol.Spec.HostUID, vol.Spec.Connector, vol.Spec.Method, string(vol.Spec.ReclaimPolicy),
	); hostErr != nil {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Name: vol.Metadata.Name, Err: hostErr}
	}
	return nil
}

// validateReclaimPolicy accepts an empty value (omitted ⇒ Delete) or one of the
// two named policies; anything else is rejected so a typo'd reclaimPolicy
// surfaces at apply time rather than silently degrading to delete-with-scope
// (step 3, #1237).
func validateReclaimPolicy(p v1beta1.ReclaimPolicy) error {
	switch p {
	case "", v1beta1.ReclaimRetain, v1beta1.ReclaimDelete:
		return nil
	default:
		return fmt.Errorf("%w (got %q)", errdefs.ErrVolumeReclaimPolicyInvalid, p)
	}
}

// validateVolumeScope enforces the Volume scope-coordinate contract:
// metadata.realm is always required, a deeper coordinate may only be set when
// every shallower one is, and — like a CellBlueprint, unlike a Secret — a
// Volume may not be cell-scoped (a `cell:` coordinate is structurally absent
// from VolumeMetadata, so this guards the realm/space/stack chain). Each
// non-empty coordinate plus the name is additionally checked for path-segment
// safety: a Volume provisions a real directory, so a "/" or ".." in any segment
// would escape the volumes tree once fs.VolumePath joins it (mirrors the
// Secret-coordinate guard from #673).
func validateVolumeScope(md v1beta1.VolumeMetadata) error {
	realm := strings.TrimSpace(md.Realm)
	space := strings.TrimSpace(md.Space)
	stack := strings.TrimSpace(md.Stack)

	if realm == "" {
		return errdefs.ErrVolumeRealmRequired
	}
	if stack != "" && space == "" {
		return fmt.Errorf("%w (stack set without space)", errdefs.ErrVolumeScopeIncomplete)
	}
	for i, seg := range []struct{ field, value string }{
		{"metadata.name", strings.TrimSpace(md.Name)},
		{"metadata.realm", realm},
		{"metadata.space", space},
		{"metadata.stack", stack},
	} {
		if err := validateVolumeSegment(seg.value, i > 0); err != nil {
			return fmt.Errorf("%w (%s)", err, seg.field)
		}
	}
	return nil
}

// validateVolumeSegment rejects a single volume name or scope coordinate that
// would escape the volumes tree once fs.VolumePath filepath.Join's it into a
// host path: a "/" or "\" separator, a "." or ".." element, or a NUL byte.
// Empty values are the caller's concern (a missing coordinate is legal; an
// empty name is rejected separately), so this only guards non-empty segments.
// Mirrors validateSecretSegment (#673).
// Non-empty segments must satisfy the shared name rule (naming.NamePattern,
// issue #1719); a scope coordinate (scope set) the scope rule
// (naming.ScopeNamePattern, issue #1739).
func validateVolumeSegment(value string, scope bool) error {
	if (scope && !naming.IsValidScopeSegment(value)) || (!scope && !naming.IsValidSegment(value)) {
		return errdefs.ErrVolumeCoordUnsafe
	}
	return nil
}

// validateBlueprintRepos enforces the blueprint repo-slot shape: name required,
// target required and absolute. Unlike the Cell/Container apply path
// (validateRepos), url is NOT required: a repo with no url is a structural slot
// a CellConfig fills (#624). A url supplied inline (directly or via ${PARAM})
// is carried through to the materialized cell unchanged. A target written as a
// ${PARAM} reference — the checkout path is one of the answers a shared
// blueprint asks for (#1472) — cannot be judged until it is resolved, so it is
// checked for being absolute when the cell is materialized instead.
func validateBlueprintRepos(repos []v1beta1.ContainerRepo) error {
	for i, r := range repos {
		name := strings.TrimSpace(r.Name)
		if name == "" {
			return fmt.Errorf("%w (repos[%d])", errdefs.ErrRepoNameRequired, i)
		}
		target := strings.TrimSpace(r.Target)
		if target == "" {
			return fmt.Errorf("%w (repos[%d] %q)", errdefs.ErrRepoTargetRequired, i, name)
		}
		if !filepath.IsAbs(target) && !strings.Contains(target, "${") {
			return fmt.Errorf("%w (repos[%d] %q target %q)", errdefs.ErrRepoTargetNotAbsolute, i, name, target)
		}
		if strings.TrimSpace(r.Branch) != "" && strings.TrimSpace(r.Ref) != "" {
			return fmt.Errorf("%w (repos[%d] %q)", errdefs.ErrRepoBranchRefMutex, i, name)
		}
		if !config.ValidTransport(r.Transport) {
			return fmt.Errorf("%w (repos[%d] %q transport %q)", errdefs.ErrRepoTransportInvalid, i, name, r.Transport)
		}
	}
	return nil
}

// validateBlueprintSources enforces the shape of a container's sources list
// (#1910): its root is an absolute path, or a ${PARAM} that resolves to one.
func validateBlueprintSources(c v1beta1.BlueprintContainer) error {
	if c.Sources == nil {
		return nil
	}
	root := strings.TrimSpace(c.Sources.Root)
	if root == "" || (!filepath.IsAbs(root) && !strings.Contains(root, "${")) {
		return fmt.Errorf("%w (container %q sources root %q)", errdefs.ErrBlueprintSourcesRoot, c.ID, c.Sources.Root)
	}
	return nil
}

// validateBlueprintSecretSlots enforces the blueprint secret-slot shape: name
// required; mode (default "env") one of env/file; env mode requires envName;
// file mode requires an absolute mountPath. The source side (which kind: Secret
// provides the bytes) is intentionally absent — a CellConfig fills it (#624).
func validateBlueprintSecretSlots(slots []v1beta1.BlueprintSecretSlot) error {
	for i, s := range slots {
		name := strings.TrimSpace(s.Name)
		if name == "" {
			return fmt.Errorf("%w (secrets[%d])", errdefs.ErrBlueprintSecretSlotNameRequired, i)
		}
		mode := strings.TrimSpace(s.Mode)
		switch mode {
		case "", v1beta1.BlueprintSecretModeEnv:
			if strings.TrimSpace(s.EnvName) == "" {
				return fmt.Errorf("%w (secrets[%d] %q)", errdefs.ErrBlueprintSecretSlotEnvName, i, name)
			}
		case v1beta1.BlueprintSecretModeFile:
			mountPath := strings.TrimSpace(s.MountPath)
			if mountPath == "" || !filepath.IsAbs(mountPath) {
				return fmt.Errorf("%w (secrets[%d] %q)", errdefs.ErrBlueprintSecretSlotMountPath, i, name)
			}
		default:
			return fmt.Errorf("%w (secrets[%d] %q mode %q)", errdefs.ErrBlueprintSecretSlotMode, i, name, mode)
		}
	}
	return nil
}

// validateConfig enforces the structural contract for a kind: CellConfig
// document (issue #624): name + scope coordinates, a present blueprint
// reference, and the shape of each repo/secret slot fill. The slot-fill match
// against the *referenced blueprint's declared slots* (unknown slot, required
// slot unfilled) runs at reconcile time, the same split the Blueprint/Secret
// scope-reachability gate uses — only the daemon can read the stored blueprint.
func validateConfig(doc *Document) *ValidationError {
	if doc.CellConfigDoc == nil {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Err: errors.New("config document is nil")}
	}
	cfg := doc.CellConfigDoc
	if strings.TrimSpace(cfg.Metadata.Name) == "" {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Err: errdefs.ErrConfigNameRequired}
	}
	if scopeErr := validateConfigScope(cfg.Metadata); scopeErr != nil {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Name: cfg.Metadata.Name, Err: scopeErr}
	}
	if refErr := validateConfigBlueprintRef(cfg.Spec.Blueprint); refErr != nil {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Name: cfg.Metadata.Name, Err: refErr}
	}
	for name, fill := range cfg.Spec.Repos {
		if strings.TrimSpace(fill.URL) == "" {
			return &ValidationError{
				Index: doc.Index, Kind: doc.Kind, Name: cfg.Metadata.Name,
				Err: fmt.Errorf("%w (repos[%q])", errdefs.ErrConfigRepoFillURLRequired, name),
			}
		}
		if strings.TrimSpace(fill.Branch) != "" && strings.TrimSpace(fill.Ref) != "" {
			return &ValidationError{
				Index: doc.Index, Kind: doc.Kind, Name: cfg.Metadata.Name,
				Err: fmt.Errorf("%w (repos[%q])", errdefs.ErrRepoBranchRefMutex, name),
			}
		}
	}
	if sourceErr := cellconfig.ValidateSources(cfg.Spec.Sources); sourceErr != nil {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Name: cfg.Metadata.Name, Err: sourceErr}
	}
	for name, fill := range cfg.Spec.Secrets {
		if fill.SecretRef == nil ||
			strings.TrimSpace(fill.SecretRef.Name) == "" ||
			strings.TrimSpace(fill.SecretRef.Realm) == "" {
			return &ValidationError{
				Index: doc.Index, Kind: doc.Kind, Name: cfg.Metadata.Name,
				Err: fmt.Errorf("%w (secrets[%q])", errdefs.ErrConfigSecretFillRefRequired, name),
			}
		}
	}
	if envErr := cellconfig.ValidateEnv(*cfg); envErr != nil {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Name: cfg.Metadata.Name, Err: envErr}
	}
	if tmpfsErr := cellconfig.ValidateTmpfs(cfg.Spec.Tmpfs); tmpfsErr != nil {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Name: cfg.Metadata.Name, Err: tmpfsErr}
	}
	if contractErr := validateConfigContract(cfg); contractErr != nil {
		return &ValidationError{Index: doc.Index, Kind: doc.Kind, Name: cfg.Metadata.Name, Err: contractErr}
	}
	return nil
}

// validateConfigContract checks the parts of a CellConfig that answer the
// blueprint contract (#1472) and need no blueprint to be judged: the git
// identity override, each repo fill's own identity, and the shape of the
// components / modes selections. Whether a named component or mode exists is
// checked against the referenced blueprint at reconcile and render time.
func validateConfigContract(cfg *v1beta1.CellConfigDoc) error {
	if err := apischeme.ValidateGitLayer(cfg.Spec.Git); err != nil {
		return err
	}
	for name, fill := range cfg.Spec.Repos {
		if err := apischeme.ValidateRepoGit(fill.Git); err != nil {
			return fmt.Errorf("repos[%q]: %w", name, err)
		}
	}
	seen := map[string]struct{}{}
	for _, name := range cfg.Spec.Components {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("%w: spec.components entries must not be empty", errdefs.ErrBlueprintComponent)
		}
		if _, dup := seen[name]; dup {
			return fmt.Errorf("%w: spec.components lists %q twice", errdefs.ErrBlueprintComponent, name)
		}
		seen[name] = struct{}{}
	}
	if modes := cfg.Spec.Modes; modes != nil {
		for _, name := range modes.Enabled {
			if strings.TrimSpace(name) == "" {
				return fmt.Errorf("%w: spec.modes.enabled entries must not be empty", errdefs.ErrBlueprintMode)
			}
		}
		if modes.Default != "" && len(modes.Enabled) > 0 && !slices.Contains(modes.Enabled, modes.Default) {
			return fmt.Errorf("%w: spec.modes.default %q is not in spec.modes.enabled",
				errdefs.ErrBlueprintMode, modes.Default)
		}
	}
	return validateConfigSchedule(cfg)
}

// validateConfigSchedule checks a CellConfig's spec.schedule (#1503): the cron
// expression, time zone, concurrency policy and starting deadline, plus the
// one mode check that needs no blueprint — a Config that names `interactive`
// as its default mode cannot be scheduled, since nothing attaches to a cell
// the daemon starts. A default the blueprint decides (no spec.modes.default)
// is checked against the stored blueprint at reconcile time.
func validateConfigSchedule(cfg *v1beta1.CellConfigDoc) error {
	if cfg.Spec.Schedule == nil {
		return nil
	}
	if err := cellconfig.ValidateSchedule(cfg.Spec.Schedule); err != nil {
		return err
	}
	if modes := cfg.Spec.Modes; modes != nil && strings.TrimSpace(modes.Default) == v1beta1.ModeInteractive {
		return fmt.Errorf("%w: spec.schedule cannot be set on a config whose default mode is %q",
			errdefs.ErrConfigSchedule, v1beta1.ModeInteractive)
	}
	return nil
}

// validateConfigScope enforces the CellConfig scope-coordinate contract:
// metadata.realm is always required, a deeper coordinate may only be set when
// every shallower one is, and — like a Blueprint — a Config may not be
// cell-scoped.
func validateConfigScope(md v1beta1.CellConfigMetadata) error {
	realm := strings.TrimSpace(md.Realm)
	space := strings.TrimSpace(md.Space)
	stack := strings.TrimSpace(md.Stack)

	if realm == "" {
		return errdefs.ErrConfigRealmRequired
	}
	if stack != "" && space == "" {
		return fmt.Errorf("%w (stack set without space)", errdefs.ErrConfigScopeIncomplete)
	}
	// The name and every coordinate become path segments under fs.ConfigPath
	// (issue #1719).
	return validateScopeSegments(errdefs.ErrConfigCoordUnsafe, strings.TrimSpace(md.Name), realm, space, stack)
}

// validateScopeSegments rejects, with sentinel, a name or scope coordinate of
// a stack-scopable kind (CellBlueprint, CellConfig) that fails the shared name
// rule. Empty coordinates are unset and pass; whether they are required is the
// caller's concern.
func validateScopeSegments(sentinel error, name, realm, space, stack string) error {
	for i, seg := range []struct{ field, value string }{
		{"metadata.name", name},
		{"metadata.realm", realm},
		{"metadata.space", space},
		{"metadata.stack", stack},
	} {
		// The name keeps the shared rule; a coordinate names a scope (#1739).
		if (i == 0 && !naming.IsValidSegment(seg.value)) || (i > 0 && !naming.IsValidScopeSegment(seg.value)) {
			return fmt.Errorf("%w (%s %q)", sentinel, seg.field, seg.value)
		}
	}
	return nil
}

// validateConfigBlueprintRef enforces the referenced-blueprint shape: name and
// realm are required, and the optional space/stack coordinates follow the same
// deeper-requires-shallower contract. It does not check the blueprint exists on
// the host — that reachability gate runs at reconcile time against the runner.
func validateConfigBlueprintRef(ref v1beta1.CellConfigBlueprintRef) error {
	name := strings.TrimSpace(ref.Name)
	realm := strings.TrimSpace(ref.Realm)
	space := strings.TrimSpace(ref.Space)
	stack := strings.TrimSpace(ref.Stack)

	if name == "" || realm == "" {
		return errdefs.ErrConfigBlueprintRefRequired
	}
	if stack != "" && space == "" {
		return fmt.Errorf("%w (stack set without space)", errdefs.ErrConfigBlueprintRefScopeIncomplete)
	}
	// The reference resolves through fs.BlueprintPath (issue #1719).
	if err := validateScopeSegments(errdefs.ErrBlueprintCoordUnsafe, name, realm, space, stack); err != nil {
		return fmt.Errorf("spec.blueprint: %w", err)
	}
	return nil
}

// validateSecretScope enforces the `kind: Secret` scope-coordinate contract:
// metadata.realm is always required, and a deeper coordinate may only be set
// when every shallower one is also set (a cell-scoped secret must name its
// stack, space, and realm). It does not check that the scope exists on the
// host — that reachability gate runs at reconcile time against the runner,
// because only the daemon can read /opt/kukeon. Issue #619.
func validateSecretScope(md v1beta1.SecretMetadata) error {
	realm := strings.TrimSpace(md.Realm)
	space := strings.TrimSpace(md.Space)
	stack := strings.TrimSpace(md.Stack)
	cell := strings.TrimSpace(md.Cell)

	if realm == "" {
		return errdefs.ErrSecretRealmRequired
	}
	// A deeper coordinate requires all shallower ones. Walk outward: the
	// first non-empty coordinate that sits below an empty parent is a gap.
	if cell != "" && stack == "" {
		return fmt.Errorf("%w (cell set without stack)", errdefs.ErrSecretScopeIncomplete)
	}
	if stack != "" && space == "" {
		return fmt.Errorf("%w (stack set without space)", errdefs.ErrSecretScopeIncomplete)
	}
	// Reject any name or coordinate that would escape the secrets tree.
	for i, seg := range []struct{ field, value string }{
		{"metadata.name", strings.TrimSpace(md.Name)},
		{"metadata.realm", realm},
		{"metadata.space", space},
		{"metadata.stack", stack},
		{"metadata.cell", cell},
	} {
		if err := validateSecretSegment(seg.value, i > 0); err != nil {
			return fmt.Errorf("%w (%s)", err, seg.field)
		}
	}
	return nil
}

// validateRepos enforces the shape of repo declarations: name required, target
// required and absolute, url required. Mirrors validateSecrets. kuketty reads
// repos[] straight from the mounted ContainerDoc.Spec and performs no
// validation of its own, so this apply-time gate is the single check before a
// malformed repos[] reaches the wrapper. Issue #617.
func validateRepos(repos []v1beta1.ContainerRepo) error {
	for i, r := range repos {
		name := strings.TrimSpace(r.Name)
		if name == "" {
			return fmt.Errorf("%w (repos[%d])", errdefs.ErrRepoNameRequired, i)
		}
		target := strings.TrimSpace(r.Target)
		if target == "" {
			return fmt.Errorf("%w (repos[%d] %q)", errdefs.ErrRepoTargetRequired, i, name)
		}
		if !filepath.IsAbs(target) {
			return fmt.Errorf("%w (repos[%d] %q target %q)", errdefs.ErrRepoTargetNotAbsolute, i, name, target)
		}
		if strings.TrimSpace(r.URL) == "" {
			return fmt.Errorf("%w (repos[%d] %q)", errdefs.ErrRepoURLRequired, i, name)
		}
		if strings.TrimSpace(r.Branch) != "" && strings.TrimSpace(r.Ref) != "" {
			return fmt.Errorf("%w (repos[%d] %q)", errdefs.ErrRepoBranchRefMutex, i, name)
		}
		if !config.ValidTransport(r.Transport) {
			return fmt.Errorf("%w (repos[%d] %q transport %q)", errdefs.ErrRepoTransportInvalid, i, name, r.Transport)
		}
	}
	return nil
}

// validateSecrets enforces the shape of secret references: name required,
// exactly one of fromFile/fromEnv/secretRef, and mountPath (if set) absolute.
func validateSecrets(secrets []v1beta1.ContainerSecret) error {
	for i, s := range secrets {
		name := strings.TrimSpace(s.Name)
		if name == "" {
			return fmt.Errorf("%w (secrets[%d])", errdefs.ErrSecretNameRequired, i)
		}
		// Exactly one of fromFile / fromEnv / secretRef must be set.
		sources := 0
		if strings.TrimSpace(s.FromFile) != "" {
			sources++
		}
		if strings.TrimSpace(s.FromEnv) != "" {
			sources++
		}
		if s.SecretRef != nil {
			sources++
		}
		switch {
		case sources == 0:
			return fmt.Errorf("%w (secrets[%d] %q)", errdefs.ErrSecretSourceRequired, i, name)
		case sources > 1:
			return fmt.Errorf("%w (secrets[%d] %q)", errdefs.ErrSecretMultipleSources, i, name)
		}
		if s.SecretRef != nil {
			if refErr := validateSecretRef(*s.SecretRef, i, name); refErr != nil {
				return refErr
			}
		}
		mountPath := strings.TrimSpace(s.MountPath)
		if mountPath != "" && !filepath.IsAbs(mountPath) {
			return fmt.Errorf(
				"%w (secrets[%d] %q mountPath %q)",
				errdefs.ErrSecretMountPathNotAbsolute,
				i,
				name,
				mountPath,
			)
		}
	}
	return nil
}

// validateSecretRef enforces the secretRef shape: a referenced name plus a
// scope that follows the same coordinate contract as a kind: Secret — realm
// always required, a deeper coordinate only when every shallower one is set.
// It does not check that the Secret exists on the host; that reachability gate
// runs at container-start time against the runner, because only the daemon can
// read the scope's secrets tree. Issue #623.
func validateSecretRef(ref v1beta1.ContainerSecretRef, i int, name string) error {
	if strings.TrimSpace(ref.Name) == "" {
		return fmt.Errorf("%w (secrets[%d] %q)", errdefs.ErrSecretRefNameRequired, i, name)
	}
	realm := strings.TrimSpace(ref.Realm)
	space := strings.TrimSpace(ref.Space)
	stack := strings.TrimSpace(ref.Stack)
	cell := strings.TrimSpace(ref.Cell)
	if realm == "" {
		return fmt.Errorf("%w (secrets[%d] %q)", errdefs.ErrSecretRefRealmRequired, i, name)
	}
	if cell != "" && stack == "" {
		return fmt.Errorf(
			"%w (secrets[%d] %q: cell set without stack)", errdefs.ErrSecretRefScopeIncomplete, i, name,
		)
	}
	if stack != "" && space == "" {
		return fmt.Errorf(
			"%w (secrets[%d] %q: stack set without space)", errdefs.ErrSecretRefScopeIncomplete, i, name,
		)
	}
	// Reject any referenced name or coordinate that would escape the secrets tree.
	for i, seg := range []struct{ field, value string }{
		{"secretRef.name", strings.TrimSpace(ref.Name)},
		{"secretRef.realm", realm},
		{"secretRef.space", space},
		{"secretRef.stack", stack},
		{"secretRef.cell", cell},
	} {
		if err := validateSecretSegment(seg.value, i > 0); err != nil {
			return fmt.Errorf("%w (secrets[%d] %q %s)", err, i, name, seg.field)
		}
	}
	return nil
}
