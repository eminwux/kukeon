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

package v1beta1

import "github.com/eminwux/kukeon/pkg/team/config"

// TeamDoc is a team's declaration (kind: Team, issue #1618). Its spec is the
// declaration schema of pkg/team/config, so a stored Team, a repository's
// kuketeam.yaml and what kuke composes from are one document.
//
// The spec types carry YAML tags only and keep omitted lists apart from
// empty ones in their YAML form; a TeamDoc is therefore exchanged as YAML
// bytes, never JSON-encoded.
type TeamDoc struct {
	APIVersion Version         `yaml:"apiVersion"`
	Kind       Kind            `yaml:"kind"`
	Metadata   TeamMetadata    `yaml:"metadata"`
	Spec       config.TeamSpec `yaml:"spec"`
	// Status is kukeond's record beside the declaration (issue #1849). It is
	// stored in the same file, so the two are always written together, and
	// is never read from an applied document.
	Status *TeamStatus `yaml:"status,omitempty"`
}

// TeamStatus is what a stored Team was composed from (issue #1849): the
// commit of every source, and whether its declaration comes from the project
// repository's kuketeam.yaml. It only fixes the definitions' version: the
// Configs' repos keep the declared refs, so new cells still clone those.
type TeamStatus struct {
	// Sources are the sources the last composition read.
	Sources []TeamSourceStatus `yaml:"sources,omitempty"`
	// RepositoryFile is nil when it is not recorded.
	RepositoryFile *TeamRepositoryFile `yaml:"repositoryFile,omitempty"`
}

// TeamSourceStatus is one source as a composition read it. Commit applies
// only while the source still has this URL's repository and this Ref.
type TeamSourceStatus struct {
	// Name is the alias the team reads the source by.
	Name string `yaml:"name"`
	URL  string `yaml:"url"`
	// Ref is the declared revision: "branch main", "tag v1" or
	// "commit <sha>".
	Ref string `yaml:"ref"`
	// Commit is the commit Ref resolved to.
	Commit string `yaml:"commit"`
}

// TeamRepositoryFile records whether a team's declaration comes from its
// project repository's kuketeam.yaml.
type TeamRepositoryFile struct {
	Used bool `yaml:"used"`
	// Imported is the declaration as last imported from the file, in the
	// stored form. A stored spec that differs from it was edited since.
	Imported *config.TeamSpec `yaml:"imported,omitempty"`
}

// TeamMetadata names a Team, the TeamDefaults or a Source, and the realm it
// lives in. The three kinds are realm-scoped only.
type TeamMetadata struct {
	Name  string `yaml:"name,omitempty"`
	Realm string `yaml:"realm,omitempty"`
}

// TeamDefaultsDoc is the settings every team of a realm inherits (kind:
// TeamDefaults, issue #1618). A realm holds at most one, named default. Like
// TeamDoc it is exchanged as YAML bytes only.
type TeamDefaultsDoc struct {
	APIVersion Version      `yaml:"apiVersion"`
	Kind       Kind         `yaml:"kind"`
	Metadata   TeamMetadata `yaml:"metadata"`
	Spec       config.Spec  `yaml:"spec"`
}

// SourceDoc is a stored repository (kind: Source, issue #1643): an address,
// a ref and an optional git identity, named in its realm. Like TeamDoc it is
// exchanged as YAML bytes only.
type SourceDoc struct {
	APIVersion Version           `yaml:"apiVersion"`
	Kind       Kind              `yaml:"kind"`
	Metadata   TeamMetadata      `yaml:"metadata"`
	Spec       config.SourceSpec `yaml:"spec"`
}

// TeamDefaultsName is the name of a realm's only TeamDefaults.
const TeamDefaultsName = config.DefaultsName
