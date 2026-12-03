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
	"fmt"

	"github.com/eminwux/kukeon/internal/apischeme"
	"github.com/eminwux/kukeon/internal/connector"
	"github.com/eminwux/kukeon/internal/connector/loginidentity"
	"github.com/eminwux/kukeon/internal/ctr"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// checkCellHostVolumes refuses a cell that mounts a host Volume (issue #1877)
// unless it may use one: the login cell kukeon builds for the volume itself,
// or a cell created from a Config whose role declares spec.hostIdentity. It
// runs before every create and start, so it covers each way a host Volume can
// reach a cell: a team or role identity, a Config's STATE_VOLUME* values, a
// cell's --connector pick and a mount written by hand.
func (b *Exec) checkCellHostVolumes(cell intmodel.Cell) error {
	for ci := range cell.Spec.Containers {
		for _, m := range cell.Spec.Containers[ci].Volumes {
			if m.Kind != intmodel.VolumeKindVolume {
				continue
			}
			hv, isHost := b.resolveHostMount(cell, m)
			if !isHost {
				continue
			}
			if err := b.hostVolumeAllowedForCell(cell, hv); err != nil {
				return err
			}
		}
	}
	return nil
}

// resolveHostMount resolves a kind: volume mount and reports whether it is a
// host Volume. A mount that does not resolve is left to the resolver at
// container create, which reports it.
func (b *Exec) resolveHostMount(cell intmodel.Cell, m intmodel.VolumeMount) (ctr.ResolvedVolume, bool) {
	scope := ctr.VolumeScope{Realm: cell.Spec.RealmName, Space: cell.Spec.SpaceName, Stack: cell.Spec.StackName}
	resolved, err := ctr.ResolveVolumeMount(b.opts.RunPath, scope, m)
	if err != nil || !resolved.Host {
		return ctr.ResolvedVolume{}, false
	}
	return resolved, true
}

// hostVolumeAllowedForCell applies the role rule to one cell and one host
// Volume.
func (b *Exec) hostVolumeAllowedForCell(cell intmodel.Cell, hv ctr.ResolvedVolume) error {
	// The login cell mounts the Volume and runs only the connector's login
	// command: no role installer runs in it.
	if isIdentityCellOf(cell, hv) {
		return nil
	}
	ref, ok := provenanceConfigRef(cell)
	if !ok {
		return fmt.Errorf("%w: cell %q mounts host volume %q (%s) and is not created from a Config",
			errdefs.ErrHostIdentityUnsupported, cell.Metadata.Name, hv.Name, hv.HostPath)
	}
	cfg, err := b.runner.GetConfig(intmodel.CellConfig{Metadata: ref})
	if err != nil {
		return fmt.Errorf("%w: cell %q mounts host volume %q and its Config %q cannot be read: %w",
			errdefs.ErrHostIdentityUnsupported, cell.Metadata.Name, hv.Name, ref.Name, err)
	}
	// The role labels live in the stored document: GetConfig returns the
	// requested key as Metadata, with no Labels (#1890).
	doc, err := apischeme.ConvertCellConfigToExternal(cfg)
	if err != nil {
		return fmt.Errorf("%w: cell %q mounts host volume %q and its Config %q cannot be decoded: %w",
			errdefs.ErrHostIdentityUnsupported, cell.Metadata.Name, hv.Name, ref.Name, err)
	}
	if err = connector.CheckHostIdentitySupport(ref.Name, doc.Metadata.Labels); err != nil {
		return fmt.Errorf("cell %q mounts host volume %q: %w", cell.Metadata.Name, hv.Name, err)
	}
	return nil
}

// isIdentityCellOf reports whether cell is the identity cell of the host
// Volume hv, exactly as loginidentity.CellDoc builds it: its identity-cell
// label names hv (not just any Volume), and its name and scope are the ones
// that Volume's identity cell gets. A cell labeled as the identity cell of
// another Volume, or carrying the label under another name or scope, gets no
// exemption.
func isIdentityCellOf(cell intmodel.Cell, hv ctr.ResolvedVolume) bool {
	ref := v1beta1.VolumeRef{Name: hv.Name, Realm: hv.Realm, Space: hv.Space, Stack: hv.Stack}
	if cell.Metadata.Labels[v1beta1.LabelIdentityCell] != loginidentity.IdentityKey(ref) ||
		cell.Metadata.Name != loginidentity.CellName(ref) {
		return false
	}
	realm, space, stack := loginidentity.CellScope(ref)
	return cell.Spec.RealmName == realm && cell.Spec.SpaceName == space && cell.Spec.StackName == stack
}

// ensureTag returns the login tag the cell's Config expects on the Volume
// hv, resolving the Config's tags once per cell. Empty when the cell expects
// none.
func (b *Exec) ensureTag(
	cell intmodel.Cell,
	tags *map[intmodel.VolumeMetadata]intmodel.VolumeSpec,
	resolved *bool,
	hv ctr.ResolvedVolume,
) intmodel.VolumeSpec {
	if !*resolved {
		*tags, *resolved = b.loginVolumeTags(cell), true
	}
	return (*tags)[intmodel.VolumeMetadata{Name: hv.Name, Realm: hv.Realm, Space: hv.Space, Stack: hv.Stack}]
}

// checkHostEnsureTag refuses an ensure mount whose cell expects a login of
// another connector than the host Volume holds. A host Volume's tag is fixed
// when it is linked, so it is checked and never stamped.
func checkHostEnsureTag(cell intmodel.Cell, hv ctr.ResolvedVolume, tag intmodel.VolumeSpec) error {
	if tag.Connector == "" {
		return nil
	}
	if hv.Connector != tag.Connector {
		return fmt.Errorf(
			"%w: host volume %q is a login identity of connector %q; cell %q cannot use it for connector %q",
			errdefs.ErrVolumeIdentity, hv.Name, hv.Connector, cell.Metadata.Name, tag.Connector)
	}
	return nil
}
