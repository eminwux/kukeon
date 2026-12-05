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

package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/util/naming"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/config"
)

// New Shell (issue #1917): the New page's Shell path stores a Config against
// the shell harness Blueprint, with the image, the command, the picked
// Sources and the display name, and creates and starts its first cell from
// it, as New agent does for a template. A failure after the Config is stored
// keeps it and is a StepError.

// The shell harness Blueprint's parameters the Shell path fills.
const (
	imageParameter   = "IMAGE"
	commandParameter = "COMMAND"
)

// shellConfigPrefix is the start of a Shell Config's generated name.
const shellConfigPrefix = "shell"

// ShellBlueprintRef locates the shell harness Blueprint: realm default, named
// after the harness, as kuke team init stores every harness Blueprint.
func ShellBlueprintRef() v1beta1.CellConfigBlueprintRef {
	return v1beta1.CellConfigBlueprintRef{Name: config.ShellHarness, Realm: config.DefaultRealm}
}

// ShellRequest is one New Shell.
type ShellRequest struct {
	// Image is the container image. Required.
	Image string
	// Command is the program the container runs, without arguments. Empty
	// runs the image's own command.
	Command string
	// Name is the cell's name, and the Config's display name.
	Name string
	// Realm, Space and Stack place the Config and its cell. Realm is
	// required; a deeper coordinate requires every shallower one.
	Realm, Space, Stack string
	// Sources and Project are as in Request: stored Sources cloned under the
	// Blueprint's sources root, and the one the shell starts in.
	Sources []string
	Project string
}

// StoreShellConfig stores the Config of req against the shell harness
// Blueprint under a generated name, retried on a collision. Every input is
// checked, and every Source read, before anything is stored.
func StoreShellConfig(
	ctx context.Context, c kukeonv1.Client, req ShellRequest, opts Options,
) (v1beta1.CellConfigDoc, error) {
	var empty v1beta1.CellConfigDoc
	image := strings.TrimSpace(req.Image)
	if image == "" {
		return empty, fmt.Errorf("%w: an image is required", errdefs.ErrConfig)
	}
	if err := naming.ValidateHierarchyName("cell", req.Name); err != nil {
		return empty, fmt.Errorf("%w: %w", errdefs.ErrConfig, err)
	}
	displayName, err := v1beta1.NormalizeDisplayName(req.Name)
	if err != nil {
		return empty, fmt.Errorf("%w: %w", errdefs.ErrInvalidDisplayName, err)
	}
	if strings.TrimSpace(req.Realm) == "" {
		return empty, fmt.Errorf("%w: a Shell needs a realm", errdefs.ErrConfig)
	}
	scope, err := targetScope(
		v1beta1.CellConfigMetadata{},
		Request{Realm: req.Realm, Space: req.Space, Stack: req.Stack},
	)
	if err != nil {
		return empty, err
	}
	// A taken name is refused before the Config is stored, so it leaves no
	// Config behind. A create of the same name at the same moment still
	// passes; CreateShellCell refuses that one.
	if err = cellFree(ctx, c, scope, req.Name); err != nil {
		return empty, err
	}
	picks := Request{Sources: req.Sources, Project: req.Project}
	if err = checkPicks(picks); err != nil {
		return empty, err
	}
	bp, err := shellBlueprint(ctx, c)
	if err != nil {
		return empty, err
	}
	spec := v1beta1.CellConfigSpec{
		Blueprint: ShellBlueprintRef(),
		// COMMAND is stored even when empty, so the Config shows where to
		// set it.
		Values: map[string]string{imageParameter: image, commandParameter: strings.TrimSpace(req.Command)},
	}
	if len(req.Sources) > 0 {
		picked, pickErr := pickedSources(ctx, c, req.Sources)
		if pickErr != nil {
			return empty, pickErr
		}
		if spec, err = withSources(spec, bp, picked, req.Project); err != nil {
			return empty, err
		}
	}
	generate := opts.Name
	if generate == nil {
		generate = GenerateName
	}
	for range maxNameAttempts {
		name, nameErr := generate(shellConfigPrefix)
		if nameErr != nil {
			return empty, nameErr
		}
		if err = naming.ValidateName("config", name); err != nil {
			return empty, fmt.Errorf("%w: %w", errdefs.ErrConfig, err)
		}
		doc := v1beta1.CellConfigDoc{
			APIVersion: v1beta1.APIVersionV1Beta1,
			Kind:       v1beta1.KindCellConfig,
			Metadata: v1beta1.CellConfigMetadata{
				Name: name, Realm: scope.Realm, Space: scope.Space, Stack: scope.Stack,
				Annotations: map[string]string{v1beta1.AnnotationDisplayName: displayName},
			},
			Spec: spec,
		}
		created, createErr := c.CreateConfig(ctx, doc)
		if errors.Is(createErr, errdefs.ErrConfigExists) {
			continue
		}
		if createErr != nil {
			return empty, createErr
		}
		if !created.Created {
			continue
		}
		return doc, nil
	}
	return empty, fmt.Errorf("%w: no free name for a Shell Config after %d attempts",
		errdefs.ErrConfigExists, maxNameAttempts)
}

// cellFree refuses a cell name already taken in scope. A missing realm,
// space or stack has no cells: storing the Config then names what is missing.
func cellFree(ctx context.Context, c kukeonv1.Client, scope v1beta1.CellConfigMetadata, name string) error {
	got, err := c.GetCell(ctx, v1beta1.CellDoc{
		Metadata: v1beta1.CellMetadata{Name: name},
		Spec:     v1beta1.CellSpec{RealmID: scope.Realm, SpaceID: scope.Space, StackID: scope.Stack},
	})
	switch {
	case errors.Is(err, errdefs.ErrCellNotFound), errors.Is(err, errdefs.ErrStackNotFound),
		errors.Is(err, errdefs.ErrSpaceNotFound), errors.Is(err, errdefs.ErrRealmNotFound):
		return nil
	case err != nil:
		return err
	case got.MetadataExists:
		return fmt.Errorf("%w: cell %q already exists in realm=%q space=%q stack=%q",
			errdefs.ErrCellAlreadyExists, name, scope.Realm, scope.Space, scope.Stack)
	}
	return nil
}

// shellBlueprint reads the shell harness Blueprint.
func shellBlueprint(ctx context.Context, c kukeonv1.Client) (v1beta1.CellBlueprintDoc, error) {
	ref := ShellBlueprintRef()
	got, err := c.GetBlueprint(ctx, v1beta1.CellBlueprintDoc{Metadata: v1beta1.CellBlueprintMetadata{
		Name: ref.Name, Realm: ref.Realm,
	}})
	if err != nil && !errors.Is(err, errdefs.ErrBlueprintNotFound) {
		return v1beta1.CellBlueprintDoc{}, err
	}
	if err != nil || !got.MetadataExists {
		return v1beta1.CellBlueprintDoc{}, fmt.Errorf(
			"%w: harness blueprint %s in realm %s (kuke team init stores it)",
			errdefs.ErrBlueprintNotFound, ref.Name, ref.Realm)
	}
	return got.Blueprint, nil
}

// CreateShellCell creates, stopped, the cell of a stored Shell Config, named
// name and stamped with the create request's ID. A failure is a StepError, and
// so is a cell that carries another request's ID: kukeond answers a create of
// a name another client created at the same moment with that client's cell,
// which is never this request's to start.
func CreateShellCell(
	ctx context.Context, c kukeonv1.Client, cfg v1beta1.CellConfigMetadata, name, createRequest string,
) (v1beta1.CellDoc, error) {
	created, err := c.CreateCellFromConfig(ctx, kukeonv1.CellFromConfigRequest{
		Config: v1beta1.CellConfigMetadata{Name: cfg.Name, Realm: cfg.Realm, Space: cfg.Space, Stack: cfg.Stack},
		Name:   name, CreateRequest: createRequest,
	})
	if err == nil &&
		(!created.Created || created.Cell.Metadata.Annotations[v1beta1.AnnotationCreateRequest] != createRequest) {
		err = fmt.Errorf("%w: another client created cell %s at the same time", errdefs.ErrCellAlreadyExists, name)
	}
	if err != nil {
		return v1beta1.CellDoc{}, &StepError{Step: StepCreateCell, Config: cfg, Err: err}
	}
	return created.Cell, nil
}
