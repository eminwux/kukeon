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

package apply

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/eminwux/kukeon/internal/apischeme"
	"github.com/eminwux/kukeon/internal/cellblueprint"
	"github.com/eminwux/kukeon/internal/cellconfig"
	"github.com/eminwux/kukeon/internal/controller/runner"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/naming"
	ext "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

const (
	actionCreated = "created"
	actionUpdated = "updated"
)

// ReconcileRealm reconciles a desired realm state with the actual state.
func ReconcileRealm(r runner.Runner, desired intmodel.Realm) (ReconcileResult, error) {
	result := ReconcileResult{
		Action: "unchanged",
		Kind:   "Realm",
		Name:   desired.Metadata.Name,
	}

	// Get actual state
	actual, err := r.GetRealm(desired)
	if err != nil {
		if errors.Is(err, errdefs.ErrRealmNotFound) {
			// Realm doesn't exist, create it
			created, createErr := r.CreateRealm(desired)
			if createErr != nil {
				return result, fmt.Errorf("failed to create realm: %w", createErr)
			}
			result.Action = actionCreated
			result.Resource = created
			return result, nil
		}
		return result, fmt.Errorf("failed to get realm: %w", err)
	}

	// Diff desired vs actual
	diff := DiffRealm(desired, actual)
	if !diff.HasChanges {
		result.Resource = actual
		return result, nil
	}

	// Check for breaking changes
	if isBreakingChange(diff.ChangeType) {
		return result, fmt.Errorf(
			"realm %q has breaking changes: %v. Delete the realm and recreate it with the new spec",
			desired.Metadata.Name,
			diff.BreakingChanges,
		)
	}

	// Apply compatible changes
	updated, updateErr := r.UpdateRealm(desired)
	if updateErr != nil {
		return result, fmt.Errorf("failed to update realm: %w", updateErr)
	}

	result.Action = actionUpdated
	result.Resource = updated
	result.Changes = diff.ChangedFields
	result.Details = diff.Details

	return result, nil
}

// ReconcileSpace reconciles a desired space state with the actual state.
func ReconcileSpace(r runner.Runner, desired intmodel.Space) (ReconcileResult, error) {
	result := ReconcileResult{
		Action: "unchanged",
		Kind:   "Space",
		Name:   desired.Metadata.Name,
	}

	// Ensure parent realm exists
	realm := intmodel.Realm{
		Metadata: intmodel.RealmMetadata{
			Name: desired.Spec.RealmName,
		},
	}
	_, err := r.GetRealm(realm)
	if err != nil {
		if errors.Is(err, errdefs.ErrRealmNotFound) {
			// Create parent realm if it doesn't exist
			_, createErr := r.CreateRealm(realm)
			if createErr != nil {
				return result, fmt.Errorf("failed to create parent realm %q: %w", desired.Spec.RealmName, createErr)
			}
		} else {
			return result, fmt.Errorf("failed to get parent realm %q: %w", desired.Spec.RealmName, err)
		}
	}

	// Get actual state
	actual, err := r.GetSpace(desired)
	if err != nil {
		if errors.Is(err, errdefs.ErrSpaceNotFound) {
			// Space doesn't exist, create it
			created, createErr := r.CreateSpace(desired)
			if createErr != nil {
				return result, fmt.Errorf("failed to create space: %w", createErr)
			}
			result.Action = actionCreated
			result.Resource = created
			return result, nil
		}
		return result, fmt.Errorf("failed to get space: %w", err)
	}

	// Diff desired vs actual
	diff := DiffSpace(desired, actual)
	if !diff.HasChanges {
		result.Resource = actual
		return result, nil
	}

	// Check for breaking changes
	if isBreakingChange(diff.ChangeType) {
		return result, fmt.Errorf(
			"space %q has breaking changes: %v. Delete the space and recreate it with the new spec",
			desired.Metadata.Name,
			diff.BreakingChanges,
		)
	}

	// Apply compatible changes
	updated, updateErr := r.UpdateSpace(desired)
	if updateErr != nil {
		return result, fmt.Errorf("failed to update space: %w", updateErr)
	}

	result.Action = actionUpdated
	result.Resource = updated
	result.Changes = diff.ChangedFields
	result.Details = diff.Details

	return result, nil
}

// ReconcileStack reconciles a desired stack state with the actual state.
func ReconcileStack(r runner.Runner, desired intmodel.Stack) (ReconcileResult, error) {
	result := ReconcileResult{
		Action: "unchanged",
		Kind:   "Stack",
		Name:   desired.Metadata.Name,
	}

	// Ensure parent realm and space exist
	realm := intmodel.Realm{
		Metadata: intmodel.RealmMetadata{
			Name: desired.Spec.RealmName,
		},
	}
	_, err := r.GetRealm(realm)
	if err != nil {
		if errors.Is(err, errdefs.ErrRealmNotFound) {
			_, createErr := r.CreateRealm(realm)
			if createErr != nil {
				return result, fmt.Errorf("failed to create parent realm %q: %w", desired.Spec.RealmName, createErr)
			}
		} else {
			return result, fmt.Errorf("failed to get parent realm %q: %w", desired.Spec.RealmName, err)
		}
	}

	space := intmodel.Space{
		Metadata: intmodel.SpaceMetadata{
			Name: desired.Spec.SpaceName,
		},
		Spec: intmodel.SpaceSpec{
			RealmName: desired.Spec.RealmName,
		},
	}
	_, err = r.GetSpace(space)
	if err != nil {
		if errors.Is(err, errdefs.ErrSpaceNotFound) {
			_, createErr := r.CreateSpace(space)
			if createErr != nil {
				return result, fmt.Errorf("failed to create parent space %q: %w", desired.Spec.SpaceName, createErr)
			}
		} else {
			return result, fmt.Errorf("failed to get parent space %q: %w", desired.Spec.SpaceName, err)
		}
	}

	// Get actual state
	actual, err := r.GetStack(desired)
	if err != nil {
		if errors.Is(err, errdefs.ErrStackNotFound) {
			// Stack doesn't exist, create it
			created, createErr := r.CreateStack(desired)
			if createErr != nil {
				return result, fmt.Errorf("failed to create stack: %w", createErr)
			}
			result.Action = actionCreated
			result.Resource = created
			return result, nil
		}
		return result, fmt.Errorf("failed to get stack: %w", err)
	}

	// Diff desired vs actual
	diff := DiffStack(desired, actual)
	if !diff.HasChanges {
		result.Resource = actual
		return result, nil
	}

	// Check for breaking changes
	if isBreakingChange(diff.ChangeType) {
		return result, fmt.Errorf(
			"stack %q has breaking changes: %v. Delete the stack and recreate it with the new spec",
			desired.Metadata.Name,
			diff.BreakingChanges,
		)
	}

	// Apply compatible changes
	updated, updateErr := r.UpdateStack(desired)
	if updateErr != nil {
		return result, fmt.Errorf("failed to update stack: %w", updateErr)
	}

	result.Action = actionUpdated
	result.Resource = updated
	result.Changes = diff.ChangedFields
	result.Details = diff.Details

	return result, nil
}

// failedCellReconcileError converts a fault end-state into a terminal error
// so apply never reports a success action over a dead cell (#1185). Both
// CellStateFailed (a kukeon bring-up fault) and CellStateError (a workload
// crash, #1267 — the rename of the old Failed workload-exit case) qualify: a
// compatible change (cniConfigPath, labels, …) routes through UpdateCell,
// which persists the desired spec without restarting a killed/dead cell; and
// the spec-in-sync "unchanged" branch walks away from an already-dead cell.
// Both would otherwise return a nil error and exit 0 while the workload stays
// dead. Returning the wrapped sentinel makes ApplyDocuments stamp the resource
// `failed` and `kuke apply` exit non-zero with an actionable message.
// StartCell/RecreateCell failures already surface their own error (passed
// through here unchanged); this is the net for the success-action-but-dead
// gap. Pulled out of ReconcileCell so the guard's branches don't inflate that
// function's cyclomatic complexity.
func failedCellReconcileError(result ReconcileResult, cellName string, err error) error {
	if err != nil {
		return err
	}
	cell, ok := result.Resource.(intmodel.Cell)
	if !ok || (cell.Status.State != intmodel.CellStateFailed && cell.Status.State != intmodel.CellStateError) {
		return err
	}
	return fmt.Errorf(
		"%w: cell %q — inspect with `kuke get cell %s -o yaml` and `kuke log`",
		errdefs.ErrCellReconcileFailed, cellName, cellName,
	)
}

// validateCellIdentity runs the same identity checks normalizeCellInputs
// (internal/controller/create_cell.go) applies at CreateCell — required
// name/realm/space/stack, hierarchy-name character rules, container IDs —
// without mutating the cell. It also validates the realm/space/stack names
// the parents would be created under, so ensureCellParents never provisions
// a parent CreateCell would later reject.
func validateCellIdentity(desired intmodel.Cell) error {
	name := strings.TrimSpace(desired.Metadata.Name)
	if name == "" {
		return errdefs.ErrCellNameRequired
	}
	if err := naming.ValidateHierarchyName("cell", name); err != nil {
		return err
	}
	if strings.TrimSpace(desired.Spec.RealmName) == "" {
		return errdefs.ErrRealmNameRequired
	}
	if err := naming.ValidateRealmName(desired.Spec.RealmName); err != nil {
		return err
	}
	if strings.TrimSpace(desired.Spec.SpaceName) == "" {
		return errdefs.ErrSpaceNameRequired
	}
	if err := naming.ValidateHierarchyName("space", desired.Spec.SpaceName); err != nil {
		return err
	}
	if strings.TrimSpace(desired.Spec.StackName) == "" {
		return errdefs.ErrStackNameRequired
	}
	if err := naming.ValidateHierarchyName("stack", desired.Spec.StackName); err != nil {
		return err
	}
	// "root" is reserved for the cell's root container (issue #1739).
	rootID := strings.TrimSpace(desired.Spec.RootContainerID)
	for i := range desired.Spec.Containers {
		id := strings.TrimSpace(desired.Spec.Containers[i].ID)
		if id == "" {
			return errdefs.ErrContainerNameRequired
		}
		if err := naming.ValidateContainerName(id, desired.Spec.Containers[i].Root || id == rootID); err != nil {
			return err
		}
	}
	return nil
}

// ensureCellParents idempotently materializes the realm, space, and stack a
// cell hangs off of, creating each that is absent and surfacing every other
// get/create failure as a wrapped error. Pulled out of ReconcileCell so the
// three near-identical get-or-create blocks don't inflate that function's
// length and cyclomatic complexity.
func ensureCellParents(r runner.Runner, desired intmodel.Cell) error {
	realm := intmodel.Realm{
		Metadata: intmodel.RealmMetadata{Name: desired.Spec.RealmName},
	}
	if _, err := r.GetRealm(realm); err != nil {
		if !errors.Is(err, errdefs.ErrRealmNotFound) {
			return fmt.Errorf("failed to get parent realm %q: %w", desired.Spec.RealmName, err)
		}
		if _, createErr := r.CreateRealm(realm); createErr != nil {
			return fmt.Errorf("failed to create parent realm %q: %w", desired.Spec.RealmName, createErr)
		}
	}

	space := intmodel.Space{
		Metadata: intmodel.SpaceMetadata{Name: desired.Spec.SpaceName},
		Spec:     intmodel.SpaceSpec{RealmName: desired.Spec.RealmName},
	}
	if _, err := r.GetSpace(space); err != nil {
		if !errors.Is(err, errdefs.ErrSpaceNotFound) {
			return fmt.Errorf("failed to get parent space %q: %w", desired.Spec.SpaceName, err)
		}
		if _, createErr := r.CreateSpace(space); createErr != nil {
			return fmt.Errorf("failed to create parent space %q: %w", desired.Spec.SpaceName, createErr)
		}
	}

	stack := intmodel.Stack{
		Metadata: intmodel.StackMetadata{Name: desired.Spec.StackName},
		Spec: intmodel.StackSpec{
			RealmName: desired.Spec.RealmName,
			SpaceName: desired.Spec.SpaceName,
		},
	}
	if _, err := r.GetStack(stack); err != nil {
		if !errors.Is(err, errdefs.ErrStackNotFound) {
			return fmt.Errorf("failed to get parent stack %q: %w", desired.Spec.StackName, err)
		}
		if _, createErr := r.CreateStack(stack); createErr != nil {
			return fmt.Errorf("failed to create parent stack %q: %w", desired.Spec.StackName, createErr)
		}
	}

	return nil
}

// ReconcileCell reconciles a desired cell state with the actual state. AC2
// (#1185): apply must never report a success action (created/updated/unchanged)
// for a cell whose reconcile left it Failed, so the inner result is run through
// failedCellReconcileError before returning — see its doc for the rationale.
func ReconcileCell(r runner.Runner, desired intmodel.Cell) (ReconcileResult, error) {
	result, err := reconcileCell(r, desired)
	return result, failedCellReconcileError(result, desired.Metadata.Name, err)
}

func reconcileCell(r runner.Runner, desired intmodel.Cell) (ReconcileResult, error) {
	result := ReconcileResult{
		Action: "unchanged",
		Kind:   "Cell",
		Name:   desired.Metadata.Name,
	}

	// Reject an invalid cell identity before ensureCellParents materializes
	// any realm/space/stack (and their cgroups, bridge and firewall state):
	// a rejected apply must leave no side effects (#1445).
	if err := validateCellIdentity(desired); err != nil {
		return result, err
	}

	// Ensure parent resources exist
	if err := ensureCellParents(r, desired); err != nil {
		return result, err
	}

	// Get actual state
	actual, err := r.GetCell(desired)
	if err != nil {
		if errors.Is(err, errdefs.ErrCellNotFound) {
			// Cell doesn't exist, create and start it.
			started, createErr := createAndStartCell(r, desired)
			if createErr != nil {
				return result, createErr
			}
			result.Action = actionCreated
			result.Resource = started
			return result, nil
		}
		return result, fmt.Errorf("failed to get cell: %w", err)
	}

	// Diff desired vs actual
	diff := DiffCell(desired, actual)
	if !diff.HasChanges {
		// Spec is in sync, but the cell's runtime may have been torn down
		// out of band — typically by `kuke kill`, which leaves the
		// cell document intact and flips Status.State to Stopped. Without
		// this branch, apply walks away reporting "unchanged" and the cell
		// stays Stopped forever (issue #486 — docs/cli-use-cases.md's
		// "Apply (declarative, multi-document)" names the kill-then-apply
		// flow as a divergence apply must reconcile).
		if cellNeedsRematerialize(actual) {
			rematerialized, startErr := r.StartCell(actual)
			if startErr != nil {
				return result, fmt.Errorf("failed to re-materialize cell: %w", startErr)
			}
			result.Action = actionUpdated
			result.Resource = rematerialized
			result.Changes = rematerializeChanges(rematerialized)
			return result, nil
		}
		if reason, ok := cellBringUpFailure(actual); ok {
			return retryFailedBringUp(r, desired, actual, reason, result)
		}
		result.Resource = actual
		return result, nil
	}

	// Check for breaking changes (root container spec change). Only
	// Breaking-on-root edits route through RecreateCell — Compatible-on-root
	// fields (env, volumes, securityOpts, secrets, repos) toggle
	// `RootContainerChanged` so the diff surfaces them under
	// `rootContainer.<field>`, but they can be re-evaluated at start or
	// rebuilt from spec by UpdateCell and must not force a kill-and-recreate.
	// The companion gate at internal/controller/runner/spec_hash_test.go's
	// `TestSpecHashDomainPinsToDiffCellBreakingFields` keeps this AND in
	// lockstep with the spec-hash domain so the apply layer and StartCell
	// agree on which root edits are destructive.
	if diff.RootContainerChanged && diff.ChangeType == ChangeTypeBreaking {
		// Recreate cell with new root container spec
		recreated, recreateErr := r.RecreateCell(desired)
		if recreateErr != nil {
			return result, fmt.Errorf("failed to recreate cell: %w", recreateErr)
		}
		result.Action = actionUpdated
		result.Resource = recreated
		result.Changes = []string{"root container recreated"}
		result.Details = diff.RootContainerDetails
		return result, nil
	}

	// Check for other breaking changes
	if isBreakingChange(diff.ChangeType) {
		return result, fmt.Errorf(
			"cell %q has breaking changes: %v. Delete the cell and recreate it with the new spec",
			desired.Metadata.Name,
			diff.BreakingChanges,
		)
	}

	// Apply compatible changes (container updates, metadata)
	updated, updateErr := r.UpdateCell(desired)
	if updateErr != nil {
		return result, fmt.Errorf("failed to update cell: %w", updateErr)
	}

	result.Action = actionUpdated
	result.Resource = updated
	result.Changes = appendContainerChangeSummaries(diff.ChangedFields, diff)
	result.Details = diff.Details

	return result, nil
}

// createAndStartCell creates and starts a not-yet-existing cell, as
// controller.CreateCell does. The runner persists the started cell under the
// per-cell lock; a write from here could overwrite a concurrent locked writer
// (issue #1569). Pulled out of ReconcileCell to keep that function under the funlen
// budget.
//
// Before that it stamps the same managed scope labels
// controller.CreateCell does, so an apply-born cell is selectable by
// `-l cell.kukeon.io=<name>` and the UpdateCell (#455) / RecreateCell (#1377)
// preservation has something to preserve (#1461). The label map is cloned
// first so the caller's manifest map is not mutated.
func createAndStartCell(r runner.Runner, desired intmodel.Cell) (intmodel.Cell, error) {
	desired.Metadata.Labels = maps.Clone(desired.Metadata.Labels)
	runner.ApplyDefaultCellLabels(
		&desired,
		strings.TrimSpace(desired.Spec.RealmName),
		strings.TrimSpace(desired.Spec.SpaceName),
		strings.TrimSpace(desired.Spec.StackName),
		strings.TrimSpace(desired.Metadata.Name),
	)
	started, err := r.CreateAndStartCell(desired)
	if errors.Is(err, errdefs.ErrStartNewCell) {
		return intmodel.Cell{}, fmt.Errorf("cell was created: %w", err)
	}
	if err != nil {
		return intmodel.Cell{}, fmt.Errorf("failed to create cell: %w", err)
	}
	return started, nil
}

// appendContainerChangeSummaries renders the per-component update summary onto
// the running change list. The update branch surfaces the changed fields so
// `kuke apply -f` of an image bump reports `container "web" updated: image`
// instead of an opaque `container "web" updated` — the issue-#485 per-component
// summary the docs/cli-use-cases.md "apply updates a divergent existing cell"
// claim promises. Pulled out of ReconcileCell to keep that function under the
// funlen budget.
func appendContainerChangeSummaries(changes []string, diff CellDiffResult) []string {
	for _, containerDiff := range diff.Containers {
		switch containerDiff.Action {
		case "add":
			changes = append(changes, fmt.Sprintf("container %q added", containerDiff.Name))
		case "update":
			fields := append([]string{}, containerDiff.ChangedFields...)
			fields = append(fields, containerDiff.BreakingChanges...)
			if len(fields) > 0 {
				changes = append(
					changes,
					fmt.Sprintf("container %q updated: %s", containerDiff.Name, strings.Join(fields, ", ")),
				)
			} else {
				changes = append(changes, fmt.Sprintf("container %q updated", containerDiff.Name))
			}
		}
	}
	for _, orphan := range diff.Orphans {
		changes = append(changes, fmt.Sprintf("container %q removed", orphan))
	}
	return changes
}

// ReconcileContainer reconciles a desired container state with the actual state.
func ReconcileContainer(r runner.Runner, desired intmodel.Container) (ReconcileResult, error) {
	result := ReconcileResult{
		Action: "unchanged",
		Kind:   "Container",
		Name:   desired.Metadata.Name,
	}

	// Ensure parent cell exists
	cell := intmodel.Cell{
		Metadata: intmodel.CellMetadata{
			Name: desired.Spec.CellName,
		},
		Spec: intmodel.CellSpec{
			RealmName: desired.Spec.RealmName,
			SpaceName: desired.Spec.SpaceName,
			StackName: desired.Spec.StackName,
		},
	}
	_, err := r.GetCell(cell)
	if err != nil {
		return result, fmt.Errorf("parent cell %q not found: %w", desired.Spec.CellName, err)
	}

	// Get actual state (need to get cell and find container in it)
	actualCell, err := r.GetCell(cell)
	if err != nil {
		return result, fmt.Errorf("failed to get cell: %w", err)
	}

	// Find container in cell
	var actualContainer *intmodel.ContainerSpec
	for i := range actualCell.Spec.Containers {
		if actualCell.Spec.Containers[i].ID == desired.Spec.ID {
			actualContainer = &actualCell.Spec.Containers[i]
			break
		}
	}

	if actualContainer == nil {
		// Container doesn't exist, create it
		updatedCell, createErr := r.CreateContainer(cell, desired.Spec)
		if createErr != nil {
			return result, fmt.Errorf("failed to create container: %w", createErr)
		}
		result.Action = actionCreated
		// Extract container from updated cell
		for i := range updatedCell.Spec.Containers {
			if updatedCell.Spec.Containers[i].ID == desired.Spec.ID {
				result.Resource = intmodel.Container{
					Metadata: desired.Metadata,
					Spec:     updatedCell.Spec.Containers[i],
				}
				break
			}
		}
		return result, nil
	}

	// Build actual container for diff
	actual := intmodel.Container{
		Metadata: desired.Metadata, // Use desired metadata for comparison
		Spec:     *actualContainer,
	}

	// Diff desired vs actual
	diff := DiffContainer(desired, actual)
	if !diff.HasChanges {
		result.Resource = actual
		return result, nil
	}

	// Check for breaking changes
	if isBreakingChange(diff.ChangeType) {
		return result, fmt.Errorf(
			"container %q has breaking changes: %v. Delete the container and recreate it with the new spec",
			desired.Metadata.Name,
			diff.BreakingChanges,
		)
	}

	// Apply compatible changes
	updatedCell, updateErr := r.UpdateContainer(cell, desired.Spec)
	if updateErr != nil {
		return result, fmt.Errorf("failed to update container: %w", updateErr)
	}

	result.Action = actionUpdated
	result.Changes = diff.ChangedFields
	result.Details = diff.Details

	// Extract updated container from cell
	for i := range updatedCell.Spec.Containers {
		if updatedCell.Spec.Containers[i].ID == desired.Spec.ID {
			result.Resource = intmodel.Container{
				Metadata: desired.Metadata,
				Spec:     updatedCell.Spec.Containers[i],
			}
			break
		}
	}

	return result, nil
}

// ReconcileSecret reconciles a desired `kind: Secret` by verifying its scope
// exists and persisting its bytes to the daemon-managed file (issue #619).
//
// Unlike the hierarchy reconcilers, ReconcileSecret never auto-creates a
// missing parent: a Secret targets an existing scope, so an unreachable
// realm/space/stack/cell is an apply-time error, not an implicit create. The
// scope coordinates are validated for completeness at parse time
// (validateSecretScope); this function adds the reachability gate the AC
// requires (scope must exist). The secret material itself is written
// write-through — re-applying overwrites and reports "updated"; the daemon
// never reads the bytes back to diff them, keeping the never-round-tripped
// contract crisp.
func ReconcileSecret(r runner.Runner, s runner.Store, desired intmodel.Secret) (ReconcileResult, error) {
	result := ReconcileResult{
		Action: "unchanged",
		Kind:   "Secret",
		Name:   desired.Metadata.Name,
	}

	if err := ensureSecretScopeExists(r, desired.Metadata); err != nil {
		return result, err
	}

	created, writeErr := s.WriteSecret(desired)
	if writeErr != nil {
		return result, writeErr
	}
	if created {
		result.Action = actionCreated
	} else {
		result.Action = actionUpdated
	}
	return result, nil
}

// ensureSecretScopeExists verifies every scope coordinate the secret names is
// reachable, deepest-first short-circuiting on the first miss. A NotFound is
// translated to errdefs.ErrSecretScopeNotFound so apply surfaces a single,
// stable "scope does not exist" error regardless of which level is missing.
func ensureSecretScopeExists(r runner.Runner, md intmodel.SecretMetadata) error {
	if _, err := r.GetRealm(intmodel.Realm{
		Metadata: intmodel.RealmMetadata{Name: md.Realm},
	}); err != nil {
		return scopeLookupError(err, "realm", md.Realm)
	}

	if md.Space != "" {
		if _, err := r.GetSpace(intmodel.Space{
			Metadata: intmodel.SpaceMetadata{Name: md.Space},
			Spec:     intmodel.SpaceSpec{RealmName: md.Realm},
		}); err != nil {
			return scopeLookupError(err, "space", md.Space)
		}
	}

	if md.Stack != "" {
		if _, err := r.GetStack(intmodel.Stack{
			Metadata: intmodel.StackMetadata{Name: md.Stack},
			Spec:     intmodel.StackSpec{RealmName: md.Realm, SpaceName: md.Space},
		}); err != nil {
			return scopeLookupError(err, "stack", md.Stack)
		}
	}

	if md.Cell != "" {
		if _, err := r.GetCell(intmodel.Cell{
			Metadata: intmodel.CellMetadata{Name: md.Cell},
			Spec: intmodel.CellSpec{
				RealmName: md.Realm,
				SpaceName: md.Space,
				StackName: md.Stack,
			},
		}); err != nil {
			return scopeLookupError(err, "cell", md.Cell)
		}
	}

	return nil
}

// ReconcileBlueprint reconciles a desired `kind: CellBlueprint` by verifying
// its scope exists and persisting its document to the daemon-managed file
// (issue #620). Like ReconcileSecret it never auto-creates a missing scope: a
// Blueprint targets an existing realm/space/stack, so an unreachable scope is
// an apply-time error. The document is written write-through — re-applying
// overwrites and reports "updated".
func ReconcileBlueprint(r runner.Runner, s runner.Store, desired intmodel.CellBlueprint) (ReconcileResult, error) {
	result := ReconcileResult{
		Action: "unchanged",
		Kind:   "CellBlueprint",
		Name:   desired.Metadata.Name,
	}

	if err := ensureBlueprintScopeExists(r, desired.Metadata); err != nil {
		return result, err
	}

	created, writeErr := s.WriteBlueprint(desired)
	if writeErr != nil {
		return result, writeErr
	}
	if created {
		result.Action = actionCreated
	} else {
		result.Action = actionUpdated
	}
	return result, nil
}

// ensureBlueprintScopeExists verifies every scope coordinate the blueprint
// names is reachable, deepest-first. A Blueprint is scopable at realm/space/
// stack only (never cell), so the walk stops at the stack. A NotFound is
// translated to errdefs.ErrBlueprintScopeNotFound.
func ensureBlueprintScopeExists(r runner.Runner, md intmodel.CellBlueprintMetadata) error {
	if _, err := r.GetRealm(intmodel.Realm{
		Metadata: intmodel.RealmMetadata{Name: md.Realm},
	}); err != nil {
		return blueprintScopeLookupError(err, "realm", md.Realm)
	}

	if md.Space != "" {
		if _, err := r.GetSpace(intmodel.Space{
			Metadata: intmodel.SpaceMetadata{Name: md.Space},
			Spec:     intmodel.SpaceSpec{RealmName: md.Realm},
		}); err != nil {
			return blueprintScopeLookupError(err, "space", md.Space)
		}
	}

	if md.Stack != "" {
		if _, err := r.GetStack(intmodel.Stack{
			Metadata: intmodel.StackMetadata{Name: md.Stack},
			Spec:     intmodel.StackSpec{RealmName: md.Realm, SpaceName: md.Space},
		}); err != nil {
			return blueprintScopeLookupError(err, "stack", md.Stack)
		}
	}

	return nil
}

// blueprintScopeLookupError maps a scope Get failure to a stable error. A
// NotFound at any level becomes ErrBlueprintScopeNotFound; any other error is
// propagated with context so it is not masked as a missing scope.
func blueprintScopeLookupError(err error, level, name string) error {
	switch {
	case errors.Is(err, errdefs.ErrRealmNotFound),
		errors.Is(err, errdefs.ErrSpaceNotFound),
		errors.Is(err, errdefs.ErrStackNotFound):
		return fmt.Errorf("%w: %s %q", errdefs.ErrBlueprintScopeNotFound, level, name)
	default:
		return fmt.Errorf("failed to verify blueprint scope %s %q: %w", level, name, err)
	}
}

// ReconcileVolume reconciles a desired `kind: Volume` by verifying its scope
// exists and provisioning its directory under the daemon-managed metadata tree
// (issue #1018). Like ReconcileBlueprint it never auto-creates a missing scope:
// a Volume targets an existing realm/space/stack, so an unreachable scope is an
// apply-time error. The directory is provisioned idempotently — re-applying an
// existing volume re-asserts the mode/owner and reports "updated".
func ReconcileVolume(r runner.Runner, s runner.Store, desired intmodel.Volume) (ReconcileResult, error) {
	result := ReconcileResult{
		Action: "unchanged",
		Kind:   "Volume",
		Name:   desired.Metadata.Name,
	}

	if err := ensureVolumeScopeExists(r, desired.Metadata); err != nil {
		return result, err
	}
	if err := checkVolumeHostImmutable(s, desired); err != nil {
		return result, err
	}

	created, writeErr := s.WriteVolume(desired)
	if writeErr != nil {
		return result, writeErr
	}
	if created {
		result.Action = actionCreated
	} else {
		result.Action = actionUpdated
	}
	return result, nil
}

// checkVolumeHostImmutable refuses a write that would change a stored
// Volume's spec.hostPath or spec.hostUID (issue #1877), including turning a
// standalone Volume into a host one or back. The path a host Volume points at
// is what a user agreed to share when it was created; another path needs
// another Volume.
func checkVolumeHostImmutable(s runner.Store, desired intmodel.Volume) error {
	stored, err := s.GetVolume(desired)
	if err != nil {
		if errors.Is(err, errdefs.ErrVolumeNotFound) {
			return nil
		}
		return err
	}
	have, want := stored.Spec, desired.Spec
	if have.HostPath == want.HostPath && have.HostUID == want.HostUID {
		return nil
	}
	switch {
	case !have.IsHost():
		return fmt.Errorf("%w: volume %q is a standalone volume; create a new volume for %q",
			errdefs.ErrVolumeHostImmutable, desired.Metadata.Name, want.HostPath)
	case !want.IsHost():
		return fmt.Errorf("%w: volume %q points at %q and cannot become a standalone volume",
			errdefs.ErrVolumeHostImmutable, desired.Metadata.Name, have.HostPath)
	default:
		return fmt.Errorf("%w: volume %q points at %q (user ID %d)",
			errdefs.ErrVolumeHostImmutable, desired.Metadata.Name, have.HostPath, have.HostUID)
	}
}

// ensureVolumeScopeExists verifies every scope coordinate the volume names is
// reachable, deepest-first. A Volume is scopable at realm/space/stack only
// (never cell), so the walk stops at the stack. A NotFound is translated to
// errdefs.ErrVolumeScopeNotFound.
func ensureVolumeScopeExists(r runner.Runner, md intmodel.VolumeMetadata) error {
	if _, err := r.GetRealm(intmodel.Realm{
		Metadata: intmodel.RealmMetadata{Name: md.Realm},
	}); err != nil {
		return volumeScopeLookupError(err, "realm", md.Realm)
	}

	if md.Space != "" {
		if _, err := r.GetSpace(intmodel.Space{
			Metadata: intmodel.SpaceMetadata{Name: md.Space},
			Spec:     intmodel.SpaceSpec{RealmName: md.Realm},
		}); err != nil {
			return volumeScopeLookupError(err, "space", md.Space)
		}
	}

	if md.Stack != "" {
		if _, err := r.GetStack(intmodel.Stack{
			Metadata: intmodel.StackMetadata{Name: md.Stack},
			Spec:     intmodel.StackSpec{RealmName: md.Realm, SpaceName: md.Space},
		}); err != nil {
			return volumeScopeLookupError(err, "stack", md.Stack)
		}
	}

	return nil
}

// volumeScopeLookupError maps a scope Get failure to a stable error. A NotFound
// at any level becomes ErrVolumeScopeNotFound; any other error is propagated
// with context so it is not masked as a missing scope.
func volumeScopeLookupError(err error, level, name string) error {
	switch {
	case errors.Is(err, errdefs.ErrRealmNotFound),
		errors.Is(err, errdefs.ErrSpaceNotFound),
		errors.Is(err, errdefs.ErrStackNotFound):
		return fmt.Errorf("%w: %s %q", errdefs.ErrVolumeScopeNotFound, level, name)
	default:
		return fmt.Errorf("failed to verify volume scope %s %q: %w", level, name, err)
	}
}

// ReconcileConfig reconciles a desired `kind: CellConfig` by verifying its own
// scope exists, resolving the referenced CellBlueprint from daemon storage,
// validating the config's structural slot fills against that blueprint's
// declared slots, and persisting the config document (issue #624). Like
// ReconcileSecret/ReconcileBlueprint it never auto-creates a missing scope, and
// the document is written write-through — re-applying overwrites and reports
// "updated". The slot-fill match runs here (not at parse time) because only the
// daemon can read the stored blueprint the config references.
func ReconcileConfig(r runner.Runner, s runner.Store, desired intmodel.CellConfig) (ReconcileResult, error) {
	result := ReconcileResult{
		Action: "unchanged",
		Kind:   "CellConfig",
		Name:   desired.Metadata.Name,
	}

	if err := ensureConfigScopeExists(r, desired.Metadata); err != nil {
		return result, err
	}

	cfgDoc, err := apischeme.ConvertCellConfigToExternal(desired)
	if err != nil {
		return result, fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, err)
	}

	ref := cfgDoc.Spec.Blueprint
	bpCarrier, getErr := s.GetBlueprint(intmodel.CellBlueprint{
		Metadata: intmodel.CellBlueprintMetadata{
			Name:  ref.Name,
			Realm: ref.Realm,
			Space: ref.Space,
			Stack: ref.Stack,
		},
	})
	if getErr != nil {
		if errors.Is(getErr, errdefs.ErrBlueprintNotFound) {
			return result, fmt.Errorf("%w: %q (realm %q)", errdefs.ErrConfigBlueprintNotFound, ref.Name, ref.Realm)
		}
		return result, fmt.Errorf("failed to read referenced blueprint %q: %w", ref.Name, getErr)
	}
	bpDoc, bpErr := apischeme.ConvertCellBlueprintToExternal(bpCarrier)
	if bpErr != nil {
		return result, fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, bpErr)
	}

	if slotErr := validateConfigAgainstBlueprint(cfgDoc, bpDoc); slotErr != nil {
		return result, slotErr
	}

	if hostErr := HostIdentityConfigError(s, cfgDoc); hostErr != nil {
		return result, hostErr
	}
	if warning := LoginIdentityRoleWarning(r, s, cfgDoc, bpDoc); warning != "" {
		result.Warnings = append(result.Warnings, warning)
	}

	created, writeErr := s.WriteConfig(desired)
	if writeErr != nil {
		return result, writeErr
	}
	if created {
		result.Action = actionCreated
	} else {
		result.Action = actionUpdated
	}
	return result, nil
}

// ValidateConfig runs every check ReconcileConfig and CreateConfig make before
// they persist a CellConfig — its scope exists, the referenced CellBlueprint
// resolves, and the fills fit the blueprint's contract — without writing
// anything. A draft Config (the web UI's form, before it is saved) is checked
// with it so a preview fails for the same reasons a create would.
func ValidateConfig(r runner.Runner, s runner.Store, desired intmodel.CellConfig) error {
	if err := ensureConfigScopeExists(r, desired.Metadata); err != nil {
		return err
	}
	cfgDoc, err := apischeme.ConvertCellConfigToExternal(desired)
	if err != nil {
		return fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, err)
	}
	ref := cfgDoc.Spec.Blueprint
	bpCarrier, getErr := s.GetBlueprint(intmodel.CellBlueprint{
		Metadata: intmodel.CellBlueprintMetadata{Name: ref.Name, Realm: ref.Realm, Space: ref.Space, Stack: ref.Stack},
	})
	if getErr != nil {
		if errors.Is(getErr, errdefs.ErrBlueprintNotFound) {
			return fmt.Errorf("%w: %q (realm %q)", errdefs.ErrConfigBlueprintNotFound, ref.Name, ref.Realm)
		}
		return fmt.Errorf("failed to read referenced blueprint %q: %w", ref.Name, getErr)
	}
	bpDoc, bpErr := apischeme.ConvertCellBlueprintToExternal(bpCarrier)
	if bpErr != nil {
		return fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, bpErr)
	}
	return validateConfigAgainstBlueprint(cfgDoc, bpDoc)
}

// CreateConfig is the atomic create-only sibling of ReconcileConfig used by
// `kuke create config` (issue #839). It runs the same scope-existence,
// blueprint-resolution, and slot-fill validation as ReconcileConfig, but
// persists via the store's WriteConfigIfAbsent — so two concurrent create
// attempts on the same name can never silently overwrite each other.
// Returns errdefs.ErrConfigExists when a Config with the same name already
// lives in scope (the caller surfaces it as a hard collision).
func CreateConfig(r runner.Runner, s runner.Store, desired intmodel.CellConfig) (ReconcileResult, error) {
	result := ReconcileResult{
		Action: "unchanged",
		Kind:   "CellConfig",
		Name:   desired.Metadata.Name,
	}

	if err := ensureConfigScopeExists(r, desired.Metadata); err != nil {
		return result, err
	}

	cfgDoc, err := apischeme.ConvertCellConfigToExternal(desired)
	if err != nil {
		return result, fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, err)
	}

	ref := cfgDoc.Spec.Blueprint
	bpCarrier, getErr := s.GetBlueprint(intmodel.CellBlueprint{
		Metadata: intmodel.CellBlueprintMetadata{
			Name:  ref.Name,
			Realm: ref.Realm,
			Space: ref.Space,
			Stack: ref.Stack,
		},
	})
	if getErr != nil {
		if errors.Is(getErr, errdefs.ErrBlueprintNotFound) {
			return result, fmt.Errorf("%w: %q (realm %q)", errdefs.ErrConfigBlueprintNotFound, ref.Name, ref.Realm)
		}
		return result, fmt.Errorf("failed to read referenced blueprint %q: %w", ref.Name, getErr)
	}
	bpDoc, bpErr := apischeme.ConvertCellBlueprintToExternal(bpCarrier)
	if bpErr != nil {
		return result, fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, bpErr)
	}

	if slotErr := validateConfigAgainstBlueprint(cfgDoc, bpDoc); slotErr != nil {
		return result, slotErr
	}

	if hostErr := HostIdentityConfigError(s, cfgDoc); hostErr != nil {
		return result, hostErr
	}
	if warning := LoginIdentityRoleWarning(r, s, cfgDoc, bpDoc); warning != "" {
		result.Warnings = append(result.Warnings, warning)
	}

	if writeErr := s.WriteConfigIfAbsent(desired); writeErr != nil {
		return result, writeErr
	}
	result.Action = actionCreated
	return result, nil
}

// ensureConfigScopeExists verifies every scope coordinate the config names is
// reachable, deepest-first. A Config is scopable at realm/space/stack only
// (never cell), so the walk stops at the stack. A NotFound is translated to
// errdefs.ErrConfigScopeNotFound.
func ensureConfigScopeExists(r runner.Runner, md intmodel.CellConfigMetadata) error {
	if _, err := r.GetRealm(intmodel.Realm{
		Metadata: intmodel.RealmMetadata{Name: md.Realm},
	}); err != nil {
		return configScopeLookupError(err, "realm", md.Realm)
	}

	if md.Space != "" {
		if _, err := r.GetSpace(intmodel.Space{
			Metadata: intmodel.SpaceMetadata{Name: md.Space},
			Spec:     intmodel.SpaceSpec{RealmName: md.Realm},
		}); err != nil {
			return configScopeLookupError(err, "space", md.Space)
		}
	}

	if md.Stack != "" {
		if _, err := r.GetStack(intmodel.Stack{
			Metadata: intmodel.StackMetadata{Name: md.Stack},
			Spec:     intmodel.StackSpec{RealmName: md.Realm, SpaceName: md.Space},
		}); err != nil {
			return configScopeLookupError(err, "stack", md.Stack)
		}
	}

	return nil
}

// configScopeLookupError maps a scope Get failure to a stable error. A NotFound
// at any level becomes ErrConfigScopeNotFound; any other error is propagated
// with context so it is not masked as a missing scope.
func configScopeLookupError(err error, level, name string) error {
	switch {
	case errors.Is(err, errdefs.ErrRealmNotFound),
		errors.Is(err, errdefs.ErrSpaceNotFound),
		errors.Is(err, errdefs.ErrStackNotFound):
		return fmt.Errorf("%w: %s %q", errdefs.ErrConfigScopeNotFound, level, name)
	default:
		return fmt.Errorf("failed to verify config scope %s %q: %w", level, name, err)
	}
}

// scopeLookupError maps a scope Get failure to a stable error. A NotFound at
// any level becomes ErrSecretScopeNotFound (the AC's "scope must exist"
// gate); any other error (e.g. a corrupt metadata read) is propagated with
// context so it is not masked as a missing scope.
func scopeLookupError(err error, level, name string) error {
	switch {
	case errors.Is(err, errdefs.ErrRealmNotFound),
		errors.Is(err, errdefs.ErrSpaceNotFound),
		errors.Is(err, errdefs.ErrStackNotFound),
		errors.Is(err, errdefs.ErrCellNotFound):
		return fmt.Errorf("%w: %s %q", errdefs.ErrSecretScopeNotFound, level, name)
	default:
		return fmt.Errorf("failed to verify secret scope %s %q: %w", level, name, err)
	}
}

// ReconcileResult represents the result of reconciling a resource.
type ReconcileResult struct {
	Action   string            // "created", "updated", "unchanged", "deleted"
	Kind     string            // Resource kind
	Name     string            // Resource name
	Resource interface{}       // The reconciled resource (internal model)
	Changes  []string          // List of changed fields
	Details  map[string]string // Detailed change descriptions
	// Warnings are risks the operator accepted by applying the resource; it
	// was stored regardless (issue #1789).
	Warnings []string
}

// cellNeedsRematerialize reports whether a spec-equal cell still needs
// runtime work because its containers were torn down out of band. Fires for
// the two restartable clean terminals: CellStateStopped (operator `kuke kill`
// persists it after removing the cell's containers) and CellStateExited (a
// clean self-exit, #1267 — the rename of the old Stopped self-exit case).
// Error, Failed, Pending, and Unknown intentionally do not trigger
// re-materialize: Error (a workload crash) and Failed are sticky and signal
// something the user should investigate (a Failed bring-up is retried
// separately, see cellBringUpFailure); Pending and Unknown are mid-lifecycle
// states the daemon reconciler loop normalizes on its own.
func cellNeedsRematerialize(cell intmodel.Cell) bool {
	return cell.Status.State == intmodel.CellStateStopped ||
		cell.Status.State == intmodel.CellStateExited
}

// cellBringUpFailure reports whether a spec-equal cell is Failed because
// kukeon could not bring it up (#1839): CreateCell (ReasonCreateCellFailed)
// or StartCell (ReasonStartCellFailed) failed, for example on a secretRef that
// did not resolve yet or an image pull. Such a fault may have been fixed since,
// so re-applying the same spec retries the bring-up instead of failing with
// ErrCellReconcileFailed forever. Every other Failed reason, and Error (a
// workload crash, #1267), stays sticky: those need the operator.
func cellBringUpFailure(cell intmodel.Cell) (string, bool) {
	if cell.Status.State != intmodel.CellStateFailed {
		return "", false
	}
	switch cell.Status.Reason {
	case runner.ReasonCreateCellFailed, runner.ReasonStartCellFailed:
		return cell.Status.Reason, true
	default:
		return "", false
	}
}

// retryFailedBringUp retries the bring-up of a cell cellBringUpFailure
// matched. A CreateCell failure leaves a half-provisioned cell (containers
// missing, no cgroup path recorded), so it is deleted and created again from
// the desired spec: the `kuke delete cell` plus re-apply an operator had to
// run by hand before #1839. A StartCell failure happened after the cell was
// fully provisioned, so StartCell is retried as for a Stopped cell. When the
// fault is still there the retry fails again, the cell is stamped Failed
// again, and apply exits non-zero with the new cause.
func retryFailedBringUp(
	r runner.Runner,
	desired, actual intmodel.Cell,
	reason string,
	result ReconcileResult,
) (ReconcileResult, error) {
	if reason == runner.ReasonStartCellFailed {
		started, startErr := r.StartCell(actual)
		if startErr != nil {
			return result, fmt.Errorf("failed to restart cell after %s: %w", reason, startErr)
		}
		result.Action = actionUpdated
		result.Resource = started
		result.Changes = []string{reason + ": cell restarted"}
		return result, nil
	}

	if err := r.DeleteCell(actual); err != nil {
		return result, fmt.Errorf("failed to delete cell after %s: %w", reason, err)
	}
	created, createErr := createAndStartCell(r, desired)
	if createErr != nil {
		return result, fmt.Errorf("failed to re-create cell after %s: %w", reason, createErr)
	}
	result.Action = actionUpdated
	result.Resource = created
	result.Changes = []string{reason + ": cell re-created"}
	return result, nil
}

// rematerializeChanges builds the per-component summary printed under
// `Cell <name>: updated` after StartCell brings the cell back from
// Stopped. Root containers are excluded to match the existing
// container-diff branch — users authored the workload containers, the
// auto-default root is an implementation detail.
func rematerializeChanges(cell intmodel.Cell) []string {
	changes := []string{"runtime stopped: containers re-materialized"}
	for _, c := range cell.Spec.Containers {
		if c.Root {
			continue
		}
		changes = append(changes, fmt.Sprintf("container %q re-materialized", c.ID))
	}
	return changes
}

// validateConfigState checks spec.state (issue #1685): persistent or
// ephemeral, and never ephemeral together with a connector method that keeps
// its login in the state volume — the login would not survive a cell.
func validateConfigState(cfgDoc ext.CellConfigDoc, bpDoc ext.CellBlueprintDoc, enabled []string) error {
	switch strings.TrimSpace(cfgDoc.Spec.State) {
	case "", ext.HarnessStatePersistent:
		return nil
	case ext.HarnessStateEphemeral:
	default:
		return fmt.Errorf("%w: config %q: spec.state %q must be %s or %s",
			errdefs.ErrConfig, cfgDoc.Metadata.Name, cfgDoc.Spec.State,
			ext.HarnessStatePersistent, ext.HarnessStateEphemeral)
	}
	for _, comp := range bpDoc.Spec.Components {
		if comp.Connector == nil || comp.Connector.Delivery != ext.ConnectorDeliveryStateVolume ||
			!slices.Contains(enabled, comp.Name) {
			continue
		}
		return fmt.Errorf(
			"%w: config %q: spec.state ephemeral cannot be used with the %q method of connector %q: "+
				"the login is kept in the state volume and would not survive the cell; "+
				"use a token method or persistent state",
			errdefs.ErrConfig, cfgDoc.Metadata.Name, comp.Connector.Method, comp.Connector.Name)
	}
	return nil
}

// validateConfigAgainstBlueprint is the apply-time gate of a CellConfig against
// the blueprint it references. The blueprint is first flattened into its
// validation view (cellblueprint.FlattenOptions.All): every component and
// every harness mode is folded in, with nothing an optional component or a
// mode contributes marked required — a Config is stored before any cell, and
// therefore any mode, exists, so only the always-on slots can be demanded here
// (the picked mode's required slots are checked when a cell is rendered). It
// also rejects enabling a component, or enabling / defaulting to a mode, the
// blueprint does not declare. Issue #1472, steps 10–11.
//
// A spec.schedule (#1503) is checked here too: its own shape again — `kuke
// create config` and the web UI reach the daemon without the parser — and the
// one rule only the blueprint can settle: the mode a scheduled cell is created
// in (the Config's effective default) must not be `interactive`, because
// nothing attaches to a cell the daemon starts. A blueprint that declares no
// modes has no such default and is accepted.
func validateConfigAgainstBlueprint(cfgDoc ext.CellConfigDoc, bpDoc ext.CellBlueprintDoc) error {
	view, err := cellblueprint.Flatten(bpDoc, cellblueprint.FlattenOptions{All: true})
	if err != nil {
		return err
	}
	if slotErr := cellconfig.ValidateSlotFill(cfgDoc, view.Doc); slotErr != nil {
		return slotErr
	}
	if envErr := cellconfig.ValidateEnv(cfgDoc); envErr != nil {
		return fmt.Errorf("config %q: %w", cfgDoc.Metadata.Name, envErr)
	}
	if tmpfsErr := cellconfig.ValidateTmpfs(cfgDoc.Spec.Tmpfs); tmpfsErr != nil {
		return fmt.Errorf("config %q: %w", cfgDoc.Metadata.Name, tmpfsErr)
	}
	opts := cellblueprint.FlattenOptions{Components: cfgDoc.Spec.Components}
	if modes := cfgDoc.Spec.Modes; modes != nil {
		opts.AllowedModes, opts.DefaultMode = modes.Enabled, modes.Default
	}
	flat, err := cellblueprint.Flatten(bpDoc, opts)
	if err != nil {
		return fmt.Errorf("config %q: %w", cfgDoc.Metadata.Name, err)
	}
	if err = validateConfigState(cfgDoc, bpDoc, flat.Components); err != nil {
		return err
	}
	// spec.tmpfs must not land on a path the attachable container already
	// mounts once the Config's components are folded in (#1717), so a bad
	// Config fails here rather than at its first cell.
	if err = cellconfig.CheckTmpfsAgainstBlueprint(cfgDoc.Spec.Tmpfs, flat.Doc); err != nil {
		return fmt.Errorf("config %q: %w", cfgDoc.Metadata.Name, err)
	}
	if cfgDoc.Spec.Schedule == nil {
		return nil
	}
	if err = cellconfig.ValidateSchedule(cfgDoc.Spec.Schedule); err != nil {
		return fmt.Errorf("config %q: %w", cfgDoc.Metadata.Name, err)
	}
	if flat.Mode == ext.ModeInteractive {
		return fmt.Errorf(
			"%w: config %q: spec.schedule cannot be set on a config whose default mode is %q; "+
				"set spec.modes.default to a mode that runs unattended",
			errdefs.ErrConfigSchedule, cfgDoc.Metadata.Name, ext.ModeInteractive)
	}
	return nil
}
