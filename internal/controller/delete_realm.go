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

package controller

import (
	"errors"
	"fmt"
	"strings"

	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
)

// DeleteRealmResult reports what was deleted during realm deletion.
type DeleteRealmResult struct {
	Realm                      intmodel.Realm
	Deleted                    []string // Resources that were deleted (metadata, cgroup, namespace, cascaded resources)
	MetadataDeleted            bool
	CgroupDeleted              bool
	ContainerdNamespaceDeleted bool
}

// DeleteRealm deletes a realm. If cascade is true, deletes all spaces first.
// If force is true, skips validation of child resources.
func (b *Exec) DeleteRealm(realm intmodel.Realm, force, cascade bool) (DeleteRealmResult, error) {
	var res DeleteRealmResult

	name := strings.TrimSpace(realm.Metadata.Name)
	if name == "" {
		return res, errdefs.ErrRealmNameRequired
	}

	getResult, err := b.runner.GetRealm(realm)
	if err != nil {
		if errors.Is(err, errdefs.ErrRealmNotFound) {
			// Realm not found, return error
			return res, fmt.Errorf("realm %q not found", name)
		}
		// Other error, return error
		return res, err
	}

	res.Realm = getResult

	// The private cascade method deletes the spaces and the realm itself.
	res.Deleted, err = deleteScope(b.spacesOf(name), cascade,
		func() error { return b.deleteRealmCascade(getResult, force, cascade) },
		errdefs.ErrDeleteRealm, "metadata", "cgroup", "namespace")
	if err != nil {
		return res, err
	}

	// Since private method succeeded, all deletions succeeded (all-or-nothing behavior)
	res.MetadataDeleted = true
	res.CgroupDeleted = true
	res.ContainerdNamespaceDeleted = true
	return res, nil
}

// deleteRealmCascade handles cascade deletion logic using runner methods directly.
// It returns an error if deletion fails, but does not return result types.
func (b *Exec) deleteRealmCascade(realm intmodel.Realm, force, cascade bool) error {
	return b.spacesOf(realm.Metadata.Name).cascade(verbDelete, force, cascade,
		func(space intmodel.Space) error { return b.deleteSpaceCascade(space, force, cascade) },
		func() error { return b.runner.DeleteRealm(realm) })
}
