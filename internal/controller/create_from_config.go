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

	"github.com/eminwux/kukeon/internal/apischeme"
	"github.com/eminwux/kukeon/internal/cellconfig"
	applypkg "github.com/eminwux/kukeon/internal/controller/apply"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/naming"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// CellFromConfigRequest asks the daemon to render (and optionally create) a
// cell from a stored CellConfig (issue #1418).
type CellFromConfigRequest struct {
	// Config locates the CellConfig: name plus the scope to read it from.
	Config intmodel.CellConfigMetadata
	// Name is the explicit cell name; empty allocates <prefix>-<6hex>.
	Name string
	// EnvOverrides are per-cell `--env KEY=VALUE` overrides baked into the
	// attachable container and recorded in provenance.
	EnvOverrides []string
	// AutoDelete marks the cell for deletion after its attach session ends
	// (`kuke run --rm`).
	AutoDelete bool
	// IgnoreDiskPressure bypasses the create-time disk-pressure guard.
	IgnoreDiskPressure bool
	// Start starts the cell after creating it (`kuke run`); otherwise it is
	// left stopped (`kuke create cell`).
	Start bool
	// ExpectedDigest, when set, refuses the create unless the fresh render
	// has this digest (the preview → create handshake).
	ExpectedDigest string
	// Mode is the harness mode to create the cell in; empty selects the
	// Config's default. Must be a mode the blueprint declares and the Config
	// enables (#1472, step 11).
	Mode string
	// Params are per-cell `--param KEY=VALUE` values that override the
	// Config's values for this cell only (e.g. the PROMPT of a headless run).
	Params map[string]string
	// Draft, on a preview, is an unsaved CellConfig to render instead of the
	// stored one Config names — how a form shows what its answers produce
	// before the Config exists (#1472, step 16). A create refuses it: a cell
	// is only ever created from a stored Config.
	Draft *v1beta1.CellConfigDoc
	// Schedule names the CellConfig whose spec.schedule fires this cell
	// (#1503). Only the daemon's scheduler sets it — it is not on the RPC
	// request — and it labels the cell kukeon.io/schedule=<config> and makes
	// it self-deleting.
	Schedule string
	// ConnectorOverrides pick, for this cell only, the identity of a
	// connector the Config requires, keyed by connector name (issue #1548).
	// A reference without a realm is looked up in the cell's own realm.
	// Recorded in the cell's provenance.
	ConnectorOverrides map[string]v1beta1.ContainerSecretRef
	// ConnectorMethods pick, for this cell only, the method of a connector
	// the Config requires, keyed by connector name (issue #1551): the
	// blueprint component of that method is enabled in place of the one the
	// Config enables. Recorded in the cell's provenance.
	ConnectorMethods map[string]string
	// State picks, for this cell only, persistent or ephemeral harness state
	// (issue #1685); empty keeps the Config's. Recorded in provenance.
	State string
	// TargetSpace and TargetStack place the cell below the Config's scope
	// (issue #1603); see cellTargetScope. Empty keeps the Config's scope.
	TargetSpace string
	TargetStack string
	// CreateRequest is the ID of the create request, stamped on the cell as
	// v1beta1.AnnotationCreateRequest (issue #1917). The annotation is set
	// after the render, so it changes neither the digest nor the preview.
	CreateRequest string
}

// CellFromConfigPreview is the outcome of a render: the rendered cell, its
// digest and the merge explanation.
type CellFromConfigPreview struct {
	Cell   v1beta1.CellDoc
	Digest string
	Values []v1beta1.RenderedValue
	// Connectors is how each connector the Config requires resolved.
	Connectors []v1beta1.ConnectorStatus
}

// CellFromConfigResult is the outcome of CreateCellFromConfig.
type CellFromConfigResult struct {
	CreateCellResult

	Digest string
	Values []v1beta1.RenderedValue
	// Connectors is how each connector the Config requires resolved for the
	// cell, warnings included (issue #1789).
	Connectors []v1beta1.ConnectorStatus
}

// PreviewCellFromConfig renders the cell a CreateCellFromConfig with the same
// request would create, without writing anything (issue #1418). An omitted
// name is allocated against the cells currently in scope, so the preview shows
// the name a create would use; pass it back as Name to create exactly the
// previewed cell.
func (b *Exec) PreviewCellFromConfig(req CellFromConfigRequest) (CellFromConfigPreview, error) {
	var cfg intmodel.CellConfig
	var err error
	if req.Draft != nil {
		cfg, err = b.draftConfig(*req.Draft)
	} else {
		cfg, err = b.lookupRequestConfig(req.Config)
	}
	if err != nil {
		return CellFromConfigPreview{}, err
	}
	cfgDoc, err := apischeme.ConvertCellConfigToExternal(cfg)
	if err != nil {
		return CellFromConfigPreview{}, fmt.Errorf("%w: decode config: %w", errdefs.ErrConversionFailed, err)
	}

	realm, space, stack, err := cellTargetScope(cfgDoc, req.TargetSpace, req.TargetStack)
	if err != nil {
		return CellFromConfigPreview{}, err
	}
	name, err := b.allocateConfigCellName(req.Name, cellconfig.Prefix(cfgDoc), realm, space, stack)
	if err != nil {
		return CellFromConfigPreview{}, err
	}

	rendered, err := renderCellFromConfig(b.runner, b.store, cfg, cellBinding{
		Name: name, EnvOverrides: req.EnvOverrides, Mode: strings.TrimSpace(req.Mode), Params: req.Params,
		Schedule: strings.TrimSpace(req.Schedule), Connectors: req.ConnectorOverrides,
		Methods: req.ConnectorMethods, State: req.State, TargetSpace: req.TargetSpace, TargetStack: req.TargetStack,
	})
	if err != nil {
		return CellFromConfigPreview{}, err
	}
	if req.AutoDelete {
		rendered.Cell.Spec.AutoDelete = true
	}
	// A preview of a stored Config fails where the create would (issue
	// #1897): the render checks that each connector identity's secret
	// exists, but the container create also reads it. A draft is only
	// rendered, so a team preview whose secrets the apply creates still
	// renders.
	if req.Draft == nil {
		if err = b.checkSecretRefs(rendered.Cell); err != nil {
			return CellFromConfigPreview{}, err
		}
	}
	return CellFromConfigPreview(rendered), nil
}

// checkSecretRefs reads every daemon-managed Secret the cell's containers
// reference, as the container create does before it starts anything
// (ctr.readSecretRefValue): a referenced Secret must exist, its material must
// be readable, and it must be opaque. The material is read only to check it;
// it never leaves this function.
func (b *Exec) checkSecretRefs(cell v1beta1.CellDoc) error {
	for _, ctr := range cell.Spec.Containers {
		for _, secret := range ctr.Secrets {
			ref := secret.SecretRef
			if ref == nil {
				continue
			}
			got, err := b.store.ReadSecret(intmodel.Secret{Metadata: intmodel.SecretMetadata{
				Name: ref.Name, Realm: ref.Realm, Space: ref.Space, Stack: ref.Stack, Cell: ref.Cell,
			}})
			if err != nil {
				return fmt.Errorf("container %q secret %q: secret %q (realm=%q space=%q stack=%q): %w",
					ctr.ID, secret.Name, ref.Name, ref.Realm, ref.Space, ref.Stack, err)
			}
			if got.Spec.EffectiveType() != intmodel.SecretTypeOpaque {
				return fmt.Errorf("%w (container %q secret %q ref %q is %s)",
					errdefs.ErrSecretTypedRef, ctr.ID, secret.Name, ref.Name, got.Spec.Type)
			}
		}
	}
	return nil
}

// draftConfig normalizes an unsaved CellConfig and checks it exactly as an
// apply would, so previewing a draft reports the errors saving it would.
func (b *Exec) draftConfig(doc v1beta1.CellConfigDoc) (intmodel.CellConfig, error) {
	cfg, _, err := apischeme.NormalizeCellConfig(doc)
	if err != nil {
		return intmodel.CellConfig{}, fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, err)
	}
	if err = applypkg.ValidateConfig(b.runner, b.store, cfg); err != nil {
		return intmodel.CellConfig{}, err
	}
	return cfg, nil
}

// CreateCellFromConfig renders a cell from a stored CellConfig and creates it
// (issue #1418) — the only path a CellConfig becomes a Cell. It refuses when
// an explicit name already exists in scope, and when ExpectedDigest is set
// and the fresh render differs from it.
func (b *Exec) CreateCellFromConfig(req CellFromConfigRequest) (CellFromConfigResult, error) {
	if req.Draft != nil {
		return CellFromConfigResult{}, fmt.Errorf(
			"%w: a cell is created from a stored CellConfig; save the draft first", errdefs.ErrConfig)
	}
	preview, err := b.PreviewCellFromConfig(req)
	if err != nil {
		return CellFromConfigResult{}, err
	}
	if want := strings.TrimSpace(req.ExpectedDigest); want != "" && want != preview.Digest {
		return CellFromConfigResult{}, fmt.Errorf(
			"%w (previewed %s, now %s)", errdefs.ErrRenderDigestMismatch, want, preview.Digest)
	}

	cell, err := apischeme.ConvertCellDocToInternal(preview.Cell)
	if err != nil {
		return CellFromConfigResult{}, fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, err)
	}
	if exists, existsErr := b.cellExists(cell.Metadata.Name, cell.Spec.RealmName, cell.Spec.SpaceName,
		cell.Spec.StackName); existsErr != nil {
		return CellFromConfigResult{}, existsErr
	} else if exists {
		return CellFromConfigResult{}, fmt.Errorf(
			"%w: cell %q already exists in realm=%q space=%q stack=%q",
			errdefs.ErrCellAlreadyExists, cell.Metadata.Name,
			cell.Spec.RealmName, cell.Spec.SpaceName, cell.Spec.StackName,
		)
	}
	cell.Spec.IgnoreDiskPressure = req.IgnoreDiskPressure
	if id := strings.TrimSpace(req.CreateRequest); id != "" {
		if cell.Metadata.Annotations == nil {
			cell.Metadata.Annotations = map[string]string{}
		}
		cell.Metadata.Annotations[v1beta1.AnnotationCreateRequest] = id
	}

	var created CreateCellResult
	if req.Start {
		created, err = b.CreateCell(cell)
	} else {
		created, err = b.MaterializeCell(cell)
	}
	if err != nil {
		return CellFromConfigResult{}, err
	}
	return CellFromConfigResult{
		CreateCellResult: created, Digest: preview.Digest, Values: preview.Values, Connectors: preview.Connectors,
	}, nil
}

// lookupRequestConfig reads the CellConfig a request names.
func (b *Exec) lookupRequestConfig(md intmodel.CellConfigMetadata) (intmodel.CellConfig, error) {
	if strings.TrimSpace(md.Name) == "" {
		return intmodel.CellConfig{}, fmt.Errorf("%w: config name is required", errdefs.ErrConfig)
	}
	if strings.TrimSpace(md.Realm) == "" {
		return intmodel.CellConfig{}, fmt.Errorf("%w: config realm is required", errdefs.ErrConfig)
	}
	cfg, err := b.store.GetConfig(intmodel.CellConfig{Metadata: md})
	if err != nil {
		if errors.Is(err, errdefs.ErrConfigNotFound) {
			return intmodel.CellConfig{}, fmt.Errorf(
				"%w (config %q in scope realm=%q space=%q stack=%q)",
				errdefs.ErrConfigNotFound, md.Name, md.Realm, md.Space, md.Stack,
			)
		}
		return intmodel.CellConfig{}, err
	}
	return cfg, nil
}

// allocateConfigCellName validates an explicit name or allocates a free
// <prefix>-<6hex> one in the cell's scope.
func (b *Exec) allocateConfigCellName(explicit, prefix, realm, space, stack string) (string, error) {
	name, err := naming.AllocCellName(explicit, prefix, func(candidate string) (bool, error) {
		return b.cellExists(candidate, realm, space, stack)
	})
	if err != nil {
		return "", err
	}
	if validateErr := naming.ValidateHierarchyName("cell", name); validateErr != nil {
		return "", validateErr
	}
	return name, nil
}

// cellExists reports whether a cell with the given name lives in scope.
func (b *Exec) cellExists(name, realm, space, stack string) (bool, error) {
	_, err := b.runner.GetCell(intmodel.Cell{
		Metadata: intmodel.CellMetadata{Name: name},
		Spec: intmodel.CellSpec{
			RealmName: realm,
			SpaceName: space,
			StackName: stack,
		},
	})
	if err == nil {
		return true, nil
	}
	if errors.Is(err, errdefs.ErrCellNotFound) || errors.Is(err, errdefs.ErrStackNotFound) ||
		errors.Is(err, errdefs.ErrSpaceNotFound) || errors.Is(err, errdefs.ErrRealmNotFound) {
		return false, nil
	}
	return false, err
}
