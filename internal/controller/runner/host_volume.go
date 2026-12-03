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

package runner

import (
	"errors"
	"fmt"
	"strings"

	"github.com/eminwux/kukeon/internal/ctr"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
)

// removeRefusedHostContainer deletes a container that was just created and
// then refused because its user ID cannot use a host Volume (issue #1877), so
// the refusal leaves nothing behind. Any other error leaves the container to
// the caller's usual cleanup.
func (r *Exec) removeRefusedHostContainer(namespace, containerdID string, cause error) {
	if !errors.Is(cause, errdefs.ErrVolumeHostUID) {
		return
	}
	delErr := r.ctrClient.DeleteContainer(namespace, containerdID, ctr.ContainerDeleteOptions{SnapshotCleanup: true})
	if delErr != nil && !errors.Is(delErr, errdefs.ErrContainerNotFound) {
		r.logger.WarnContext(r.ctx, "failed to remove container refused for a host volume",
			"container", containerdID, "err", delErr)
	}
}

// explainHostMountError turns a start failure caused by a host Volume's
// missing directory into an error that names the volume and the path (issue
// #1877). kukeond cannot stat the host's home directories, so the runtime's
// mount error is the first sign; it names the source path. Other errors pass
// through unchanged.
func (r *Exec) explainHostMountError(spec intmodel.ContainerSpec, err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	scope := ctr.VolumeScope{Realm: spec.RealmName, Space: spec.SpaceName, Stack: spec.StackName}
	for i := range spec.Volumes {
		m := spec.Volumes[i]
		if m.Kind != intmodel.VolumeKindVolume {
			continue
		}
		resolved, resolveErr := ctr.ResolveVolumeMount(r.opts.RunPath, scope, m)
		if resolveErr != nil || !resolved.Host || !strings.Contains(msg, resolved.HostPath) {
			continue
		}
		return fmt.Errorf("%w: volume %q points at %s, which cannot be mounted (kukeon does not create it): %w",
			errdefs.ErrVolumeHostMissing, resolved.Name, resolved.HostPath, err)
	}
	return err
}
