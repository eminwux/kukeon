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

package runner

import (
	"fmt"
	"strings"

	"github.com/eminwux/kukeon/internal/apischeme"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
)

// ResolveSpaceCNIConfigPath resolves the CNI conflist path the runner bakes
// onto every container spec it provisions in the given realm/space: the
// space's explicit spec.cniConfigPath when set, otherwise the conventional
// per-space default under the run path. Exported so the OutOfSync detector's
// re-materialization (reconcile_outofsync.go) can reproduce the same
// runner-injected value and avoid a spurious drift (#1136).
func (r *Exec) ResolveSpaceCNIConfigPath(realmID, spaceID string) (string, error) {
	lookupSpace := intmodel.Space{
		Metadata: intmodel.SpaceMetadata{
			Name: spaceID,
		},
		Spec: intmodel.SpaceSpec{
			RealmName: realmID,
		},
	}
	internalSpace, err := r.GetSpace(lookupSpace)
	if err != nil {
		return "", fmt.Errorf("%w: %w", errdefs.ErrGetSpace, err)
	}

	// Convert internal space back to external for accessing CNIConfigPath
	spaceDoc, convertErr := apischeme.BuildSpaceExternalFromInternal(internalSpace, apischeme.VersionV1Beta1)
	if convertErr != nil {
		return "", fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, convertErr)
	}

	confPath := strings.TrimSpace(spaceDoc.Spec.CNIConfigPath)
	if confPath != "" {
		return confPath, nil
	}

	confPath, err = fs.SpaceNetworkConfigPath(r.opts.RunPath, realmID, spaceDoc.Metadata.Name)
	if err != nil {
		return "", fmt.Errorf("failed to build default space CNI config path: %w", err)
	}
	return confPath, nil
}
