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

package apischeme

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	ext "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// Supported versions.
const (
	VersionV1Beta1 = ext.APIVersionV1Beta1
)

// DefaultVersion returns the canonical version when none is supplied.
func DefaultVersion(version ext.Version) ext.Version {
	if version == "" {
		return VersionV1Beta1
	}
	return version
}

// ConvertRealmDocToInternal converts an external RealmDoc to the internal hub type.
func ConvertRealmDocToInternal(in ext.RealmDoc) (intmodel.Realm, error) {
	switch in.APIVersion {
	case VersionV1Beta1, "": // default/empty treated as v1beta1
		if err := validateRealmImages(in.Spec.Images); err != nil {
			return intmodel.Realm{}, err
		}
		if err := validateScopeDefaults("realm", in.Spec.Defaults); err != nil {
			return intmodel.Realm{}, err
		}
		if err := validateRegistryCredentials(in.Metadata.Name, in.Spec.RegistryCredentials); err != nil {
			return intmodel.Realm{}, err
		}
		registryCreds := make([]intmodel.RegistryCredentials, len(in.Spec.RegistryCredentials))
		for i, cred := range in.Spec.RegistryCredentials {
			registryCreds[i] = intmodel.RegistryCredentials{
				ServerAddress: cred.ServerAddress,
				SecretRef:     secretRefToInternal(cred.SecretRef),
			}
			if ref := registryCreds[i].SecretRef; ref != nil {
				ref.Name = strings.TrimSpace(ref.Name)
				ref.Realm = strings.TrimSpace(in.Metadata.Name)
			}
		}
		return intmodel.Realm{
			Metadata: intmodel.RealmMetadata{
				Name:       in.Metadata.Name,
				Labels:     in.Metadata.Labels,
				Generation: in.Metadata.Generation,
			},
			Spec: intmodel.RealmSpec{
				Namespace:           in.Spec.Namespace,
				RegistryCredentials: registryCreds,
				Defaults:            ConvertScopeDefaultsToInternal(in.Spec.Defaults),
				Images:              realmImagesToInternal(in.Spec.Images),
			},
			Status: intmodel.RealmStatus{
				State:                    intmodel.RealmState(in.Status.State),
				CgroupPath:               in.Status.CgroupPath,
				SubtreeControllers:       cloneStringSlice(in.Status.SubtreeControllers),
				CreatedAt:                in.Status.CreatedAt,
				UpdatedAt:                in.Status.UpdatedAt,
				ReadyAt:                  in.Status.ReadyAt,
				Reason:                   in.Status.Reason,
				Message:                  in.Status.Message,
				CgroupReady:              in.Status.CgroupReady,
				ContainerdNamespaceReady: in.Status.ContainerdNamespaceReady,
				ObservedGeneration:       in.Status.ObservedGeneration,
			},
		}, nil
	default:
		return intmodel.Realm{}, fmt.Errorf("unsupported apiVersion for Realm: %s", in.APIVersion)
	}
}

// BuildRealmExternalFromInternal emits an external RealmDoc for a given version from an internal hub object.
func BuildRealmExternalFromInternal(in intmodel.Realm, apiVersion ext.Version) (ext.RealmDoc, error) {
	switch apiVersion {
	case VersionV1Beta1, "": // default to v1beta1
		registryCreds := make([]ext.RegistryCredentials, len(in.Spec.RegistryCredentials))
		for i, cred := range in.Spec.RegistryCredentials {
			registryCreds[i] = ext.RegistryCredentials{
				ServerAddress: cred.ServerAddress,
				SecretRef:     secretRefToExternal(cred.SecretRef),
			}
		}
		return ext.RealmDoc{
			APIVersion: VersionV1Beta1,
			Kind:       ext.KindRealm,
			Metadata: ext.RealmMetadata{
				Name:       in.Metadata.Name,
				Labels:     in.Metadata.Labels,
				Generation: in.Metadata.Generation,
			},
			Spec: ext.RealmSpec{
				Namespace:           in.Spec.Namespace,
				RegistryCredentials: registryCreds,
				Defaults:            BuildScopeDefaultsExternalFromInternal(in.Spec.Defaults),
				Images:              realmImagesToExternal(in.Spec.Images),
			},
			Status: ext.RealmStatus{
				State:                    ext.RealmState(in.Status.State),
				CgroupPath:               in.Status.CgroupPath,
				SubtreeControllers:       cloneStringSlice(in.Status.SubtreeControllers),
				CreatedAt:                in.Status.CreatedAt,
				UpdatedAt:                in.Status.UpdatedAt,
				ReadyAt:                  in.Status.ReadyAt,
				Reason:                   in.Status.Reason,
				Message:                  in.Status.Message,
				CgroupReady:              in.Status.CgroupReady,
				ContainerdNamespaceReady: in.Status.ContainerdNamespaceReady,
				ObservedGeneration:       in.Status.ObservedGeneration,
			},
		}, nil
	default:
		return ext.RealmDoc{}, fmt.Errorf("unsupported output apiVersion for Realm: %s", apiVersion)
	}
}

// NormalizeRealm takes an external RealmDoc request and returns an internal object and chosen apiVersion.
// For now, defaulting is minimal; future versions can enrich defaults here.
func NormalizeRealm(req ext.RealmDoc) (intmodel.Realm, ext.Version, error) {
	version := DefaultVersion(req.APIVersion)
	internal, err := ConvertRealmDocToInternal(req)
	if err != nil {
		return intmodel.Realm{}, "", err
	}
	return internal, version, nil
}

// ConvertSecretDocToInternal converts an external SecretDoc to the internal
// hub type (issue #619). A Secret has no status to map, so this is a flat
// field copy of the scope coordinates and the material.
func ConvertSecretDocToInternal(in ext.SecretDoc) (intmodel.Secret, error) {
	switch in.APIVersion {
	case VersionV1Beta1, "": // default/empty treated as v1beta1
		return intmodel.Secret{
			Metadata: intmodel.SecretMetadata{
				Name:  in.Metadata.Name,
				Realm: in.Metadata.Realm,
				Space: in.Metadata.Space,
				Stack: in.Metadata.Stack,
				Cell:  in.Metadata.Cell,
			},
			Spec: secretSpecToInternal(in.Spec),
		}, nil
	default:
		return intmodel.Secret{}, fmt.Errorf("unsupported apiVersion for Secret: %s", in.APIVersion)
	}
}

// NormalizeSecret takes an external SecretDoc request and returns an internal
// object and chosen apiVersion.
func NormalizeSecret(req ext.SecretDoc) (intmodel.Secret, ext.Version, error) {
	version := DefaultVersion(req.APIVersion)
	internal, err := ConvertSecretDocToInternal(req)
	if err != nil {
		return intmodel.Secret{}, "", err
	}
	return internal, version, nil
}

// ConvertSecretToExternal builds a metadata-only external SecretDoc from the
// internal hub type (issue #622). The material fields are deliberately left
// zero: get, list and every web API response stay metadata-only (#619); only
// ConvertSecretToExternalWithMaterial carries the bytes (#1652). Only the readable fields — Spec.Type,
// Spec.Connector and Spec.Identity — are reported.
func ConvertSecretToExternal(in intmodel.Secret) ext.SecretDoc {
	return ext.SecretDoc{
		APIVersion: ext.APIVersionV1Beta1,
		Kind:       ext.KindSecret,
		Metadata: ext.SecretMetadata{
			Name:  in.Metadata.Name,
			Realm: in.Metadata.Realm,
			Space: in.Metadata.Space,
			Stack: in.Metadata.Stack,
			Cell:  in.Metadata.Cell,
		},
		Spec: ext.SecretSpec{
			Type:      in.Spec.Type,
			Connector: in.Spec.Connector,
			Identity:  cloneStringMap(in.Spec.Identity),
		},
	}
}

// ConvertSecretToExternalWithMaterial builds a full external SecretDoc,
// material included (issue #1652). Only ReadSecret, which backs a named
// `kuke get secret -o yaml|json` and the `kuke serve` login, uses it; every
// other read goes through the metadata-only ConvertSecretToExternal.
func ConvertSecretToExternalWithMaterial(in intmodel.Secret) ext.SecretDoc {
	out := ConvertSecretToExternal(in)
	out.Spec.Data = in.Spec.Data
	if in.Spec.BasicAuth != nil {
		out.Spec.BasicAuth = &ext.SecretBasicAuth{
			Username: in.Spec.BasicAuth.Username,
			Password: in.Spec.BasicAuth.Password,
			Token:    in.Spec.BasicAuth.Token,
		}
	}
	if in.Spec.SSHKey != nil {
		out.Spec.SSHKey = &ext.SecretSSHKey{
			PrivateKey:  in.Spec.SSHKey.PrivateKey,
			Passphrase:  in.Spec.SSHKey.Passphrase,
			PublicKey:   in.Spec.SSHKey.PublicKey,
			Certificate: in.Spec.SSHKey.Certificate,
			KnownHosts:  in.Spec.SSHKey.KnownHosts,
		}
	}
	return out
}

// secretSpecToInternal copies a Secret's type and material into the internal
// hub type.
func secretSpecToInternal(in ext.SecretSpec) intmodel.SecretSpec {
	out := intmodel.SecretSpec{
		Type:      strings.TrimSpace(in.Type),
		Connector: strings.TrimSpace(in.Connector),
		Identity:  cloneStringMap(in.Identity),
		Data:      in.Data,
	}
	if in.BasicAuth != nil {
		out.BasicAuth = &intmodel.SecretBasicAuth{
			Username: in.BasicAuth.Username,
			Password: in.BasicAuth.Password,
			Token:    in.BasicAuth.Token,
		}
	}
	if in.SSHKey != nil {
		out.SSHKey = &intmodel.SecretSSHKey{
			PrivateKey:  in.SSHKey.PrivateKey,
			Passphrase:  in.SSHKey.Passphrase,
			PublicKey:   in.SSHKey.PublicKey,
			Certificate: in.SSHKey.Certificate,
			KnownHosts:  in.SSHKey.KnownHosts,
		}
	}
	return out
}

// ConvertSecretListToExternal maps a slice of internal Secrets to metadata-only
// external SecretDocs (issue #622).
func ConvertSecretListToExternal(in []intmodel.Secret) []ext.SecretDoc {
	if in == nil {
		return nil
	}
	out := make([]ext.SecretDoc, len(in))
	for i := range in {
		out[i] = ConvertSecretToExternal(in[i])
	}
	return out
}

// ConvertSpaceDocToInternal converts an external SpaceDoc to the internal hub type.
func ConvertSpaceDocToInternal(in ext.SpaceDoc) (intmodel.Space, error) {
	switch in.APIVersion {
	case VersionV1Beta1, "": // default/empty treated as v1beta1
		if err := validateScopeDefaults("space", in.Spec.Defaults.Fill()); err != nil {
			return intmodel.Space{}, err
		}
		// Map external state to internal state (indices differ due to Creating/Deleting states)
		var intState intmodel.SpaceState
		switch in.Status.State { //nolint:exhaustive // default branch covers remaining states
		case ext.SpaceStatePending:
			intState = intmodel.SpaceStatePending
		case ext.SpaceStateReady:
			intState = intmodel.SpaceStateReady
		case ext.SpaceStateFailed:
			intState = intmodel.SpaceStateFailed
		default:
			intState = intmodel.SpaceStateUnknown
		}
		return intmodel.Space{
			Metadata: intmodel.SpaceMetadata{
				Name:       in.Metadata.Name,
				Labels:     in.Metadata.Labels,
				Generation: in.Metadata.Generation,
			},
			Spec: intmodel.SpaceSpec{
				RealmName:     in.Spec.RealmID,
				CNIConfigPath: in.Spec.CNIConfigPath,
				Network:       convertSpaceNetworkToInternal(in.Spec.Network),
				Defaults:      convertSpaceDefaultsToInternal(in.Spec.Defaults),
			},
			Status: intmodel.SpaceStatus{
				State:              intState,
				CgroupPath:         in.Status.CgroupPath,
				SubtreeControllers: cloneStringSlice(in.Status.SubtreeControllers),
				CreatedAt:          in.Status.CreatedAt,
				UpdatedAt:          in.Status.UpdatedAt,
				ReadyAt:            in.Status.ReadyAt,
				Reason:             in.Status.Reason,
				Message:            in.Status.Message,
				CgroupReady:        in.Status.CgroupReady,
				ObservedGeneration: in.Status.ObservedGeneration,
			},
		}, nil
	default:
		return intmodel.Space{}, fmt.Errorf("unsupported apiVersion for Space: %s", in.APIVersion)
	}
}

// BuildSpaceExternalFromInternal emits an external SpaceDoc for a given version from an internal hub object.
func BuildSpaceExternalFromInternal(in intmodel.Space, apiVersion ext.Version) (ext.SpaceDoc, error) {
	switch apiVersion {
	case VersionV1Beta1, "": // default to v1beta1
		// Map internal state to external state (indices differ due to Creating/Deleting states)
		var extState ext.SpaceState
		switch in.Status.State { //nolint:exhaustive // default branch covers remaining states
		case intmodel.SpaceStatePending:
			extState = ext.SpaceStatePending
		case intmodel.SpaceStateCreating, intmodel.SpaceStateReady:
			extState = ext.SpaceStateReady
		case intmodel.SpaceStateDeleting, intmodel.SpaceStateFailed:
			extState = ext.SpaceStateFailed
		default:
			extState = ext.SpaceStateUnknown
		}
		return ext.SpaceDoc{
			APIVersion: VersionV1Beta1,
			Kind:       ext.KindSpace,
			Metadata: ext.SpaceMetadata{
				Name:       in.Metadata.Name,
				Labels:     in.Metadata.Labels,
				Generation: in.Metadata.Generation,
			},
			Spec: ext.SpaceSpec{
				RealmID:       in.Spec.RealmName,
				CNIConfigPath: in.Spec.CNIConfigPath,
				Network:       buildSpaceNetworkExternalFromInternal(in.Spec.Network),
				Defaults:      buildSpaceDefaultsExternalFromInternal(in.Spec.Defaults),
			},
			Status: ext.SpaceStatus{
				State:              extState,
				CgroupPath:         in.Status.CgroupPath,
				SubtreeControllers: cloneStringSlice(in.Status.SubtreeControllers),
				CreatedAt:          in.Status.CreatedAt,
				UpdatedAt:          in.Status.UpdatedAt,
				ReadyAt:            in.Status.ReadyAt,
				Reason:             in.Status.Reason,
				Message:            in.Status.Message,
				CgroupReady:        in.Status.CgroupReady,
				ObservedGeneration: in.Status.ObservedGeneration,
			},
		}, nil
	default:
		return ext.SpaceDoc{}, fmt.Errorf("unsupported output apiVersion for Space: %s", apiVersion)
	}
}

// NormalizeSpace takes an external SpaceDoc request and returns an internal object and chosen apiVersion.
func NormalizeSpace(req ext.SpaceDoc) (intmodel.Space, ext.Version, error) {
	version := DefaultVersion(req.APIVersion)
	internal, err := ConvertSpaceDocToInternal(req)
	if err != nil {
		return intmodel.Space{}, "", err
	}
	return internal, version, nil
}

// ConvertStackDocToInternal converts an external StackDoc to the internal hub type.
func ConvertStackDocToInternal(in ext.StackDoc) (intmodel.Stack, error) {
	switch in.APIVersion {
	case VersionV1Beta1, "": // default/empty treated as v1beta1
		if err := validateScopeDefaults("stack", in.Spec.Defaults); err != nil {
			return intmodel.Stack{}, err
		}
		return intmodel.Stack{
			Metadata: intmodel.StackMetadata{
				Name:       in.Metadata.Name,
				Labels:     in.Metadata.Labels,
				Generation: in.Metadata.Generation,
			},
			Spec: intmodel.StackSpec{
				ID:        in.Spec.ID,
				RealmName: in.Spec.RealmID,
				SpaceName: in.Spec.SpaceID,
				Defaults:  ConvertScopeDefaultsToInternal(in.Spec.Defaults),
			},
			Status: intmodel.StackStatus{
				State:              intmodel.StackState(in.Status.State),
				CgroupPath:         in.Status.CgroupPath,
				SubtreeControllers: cloneStringSlice(in.Status.SubtreeControllers),
				CreatedAt:          in.Status.CreatedAt,
				UpdatedAt:          in.Status.UpdatedAt,
				ReadyAt:            in.Status.ReadyAt,
				Reason:             in.Status.Reason,
				Message:            in.Status.Message,
				CgroupReady:        in.Status.CgroupReady,
				ObservedGeneration: in.Status.ObservedGeneration,
			},
		}, nil
	default:
		return intmodel.Stack{}, fmt.Errorf("unsupported apiVersion for Stack: %s", in.APIVersion)
	}
}

// BuildStackExternalFromInternal emits an external StackDoc for a given version from an internal hub object.
func BuildStackExternalFromInternal(in intmodel.Stack, apiVersion ext.Version) (ext.StackDoc, error) {
	switch apiVersion {
	case VersionV1Beta1, "": // default to v1beta1
		return ext.StackDoc{
			APIVersion: VersionV1Beta1,
			Kind:       ext.KindStack,
			Metadata: ext.StackMetadata{
				Name:       in.Metadata.Name,
				Labels:     in.Metadata.Labels,
				Generation: in.Metadata.Generation,
			},
			Spec: ext.StackSpec{
				ID:       in.Spec.ID,
				RealmID:  in.Spec.RealmName,
				SpaceID:  in.Spec.SpaceName,
				Defaults: BuildScopeDefaultsExternalFromInternal(in.Spec.Defaults),
			},
			Status: ext.StackStatus{
				State:              ext.StackState(in.Status.State),
				CgroupPath:         in.Status.CgroupPath,
				SubtreeControllers: cloneStringSlice(in.Status.SubtreeControllers),
				CreatedAt:          in.Status.CreatedAt,
				UpdatedAt:          in.Status.UpdatedAt,
				ReadyAt:            in.Status.ReadyAt,
				Reason:             in.Status.Reason,
				Message:            in.Status.Message,
				CgroupReady:        in.Status.CgroupReady,
				ObservedGeneration: in.Status.ObservedGeneration,
			},
		}, nil
	default:
		return ext.StackDoc{}, fmt.Errorf("unsupported output apiVersion for Stack: %s", apiVersion)
	}
}

// NormalizeStack takes an external StackDoc request and returns an internal object and chosen apiVersion.
func NormalizeStack(req ext.StackDoc) (intmodel.Stack, ext.Version, error) {
	version := DefaultVersion(req.APIVersion)
	internal, err := ConvertStackDocToInternal(req)
	if err != nil {
		return intmodel.Stack{}, "", err
	}
	return internal, version, nil
}

// ConvertContainerDocToInternal converts an external ContainerDoc to the internal hub type.
func ConvertContainerDocToInternal(in ext.ContainerDoc) (intmodel.Container, error) {
	switch in.APIVersion {
	case VersionV1Beta1, "": // default/empty treated as v1beta1
		if err := validateContainerTty(in.Spec); err != nil {
			return intmodel.Container{}, err
		}
		if err := validateContainerGit(in.Spec); err != nil {
			return intmodel.Container{}, err
		}
		if err := validateContainerVolumes(in.Spec); err != nil {
			return intmodel.Container{}, err
		}
		if err := validateContainerRestart(in.Spec); err != nil {
			return intmodel.Container{}, err
		}
		return intmodel.Container{
			Metadata: intmodel.ContainerMetadata{
				Name:   in.Metadata.Name,
				Labels: in.Metadata.Labels,
			},
			Spec: intmodel.ContainerSpec{
				ID:                     in.Spec.ID,
				RealmName:              in.Spec.RealmID,
				SpaceName:              in.Spec.SpaceID,
				StackName:              in.Spec.StackID,
				CellName:               in.Spec.CellID,
				Root:                   in.Spec.Root,
				Image:                  in.Spec.Image,
				Command:                in.Spec.Command,
				Args:                   in.Spec.Args,
				WorkingDir:             in.Spec.WorkingDir,
				Env:                    in.Spec.Env,
				Volumes:                volumeMountsToInternal(in.Spec.Volumes),
				Privileged:             in.Spec.Privileged,
				HostNetwork:            in.Spec.HostNetwork,
				HostPID:                in.Spec.HostPID,
				HostCgroup:             in.Spec.HostCgroup,
				User:                   in.Spec.User,
				ReadOnlyRootFilesystem: in.Spec.ReadOnlyRootFilesystem,
				Capabilities:           convertCapabilitiesToInternal(in.Spec.Capabilities),
				SecurityOpts:           in.Spec.SecurityOpts,
				Devices:                in.Spec.Devices,
				Tmpfs:                  convertTmpfsMountsToInternal(in.Spec.Tmpfs),
				Resources:              convertResourcesToInternal(in.Spec.Resources),
				Secrets:                convertSecretsToInternal(in.Spec.Secrets),
				Repos:                  reposToInternal(in.Spec.Repos),
				Git:                    GitToInternal(in.Spec.Git),
				CNIConfigPath:          in.Spec.CNIConfigPath,
				RestartPolicy:          in.Spec.RestartPolicy,
				RestartBackoffSeconds:  in.Spec.RestartBackoffSeconds,
				RestartMaxRetries:      in.Spec.RestartMaxRetries,
				Attachable:             in.Spec.Attachable,
				Tty:                    convertContainerTtyToInternal(in.Spec.Tty),
			},
			Status: intmodel.ContainerStatus{
				Name:         in.Status.Name,
				ID:           in.Status.ID,
				CreatedAt:    in.Status.CreatedAt,
				State:        intmodel.ContainerState(in.Status.State),
				RestartCount: in.Status.RestartCount,
				RestartTime:  in.Status.RestartTime,
				StartTime:    in.Status.StartTime,
				FinishTime:   in.Status.FinishTime,
				ExitCode:     in.Status.ExitCode,
				ExitSignal:   in.Status.ExitSignal,
				Repos:        repoStatusesToInternal(in.Status.Repos),
				Stages:       stageStatusesToInternal(in.Status.Stages),
				Reason:       in.Status.Reason,
				Message:      in.Status.Message,
				Supervisor:   in.Status.Supervisor.DeepCopy(),
				ImagePull:    in.Status.ImagePull.DeepCopy(),
			},
		}, nil
	default:
		return intmodel.Container{}, fmt.Errorf("unsupported apiVersion for Container: %s", in.APIVersion)
	}
}

// BuildContainerExternalFromInternal emits an external ContainerDoc for a given version from an internal hub object.
func BuildContainerExternalFromInternal(in intmodel.Container, apiVersion ext.Version) (ext.ContainerDoc, error) {
	switch apiVersion {
	case VersionV1Beta1, "": // default to v1beta1
		return ext.ContainerDoc{
			APIVersion: VersionV1Beta1,
			Kind:       ext.KindContainer,
			Metadata: ext.ContainerMetadata{
				Name:   in.Metadata.Name,
				Labels: in.Metadata.Labels,
			},
			Spec: BuildContainerSpecExternalFromInternal(in.Spec),
			Status: ext.ContainerStatus{
				Name:         in.Status.Name,
				ID:           in.Status.ID,
				CreatedAt:    in.Status.CreatedAt,
				State:        ext.ContainerState(in.Status.State),
				RestartCount: in.Status.RestartCount,
				RestartTime:  in.Status.RestartTime,
				StartTime:    in.Status.StartTime,
				FinishTime:   in.Status.FinishTime,
				ExitCode:     in.Status.ExitCode,
				ExitSignal:   in.Status.ExitSignal,
				Repos:        repoStatusesToExternal(in.Status.Repos),
				Stages:       stageStatusesToExternal(in.Status.Stages),
				Reason:       in.Status.Reason,
				Message:      in.Status.Message,
				Supervisor:   in.Status.Supervisor.DeepCopy(),
				ImagePull:    in.Status.ImagePull.DeepCopy(),
			},
		}, nil
	default:
		return ext.ContainerDoc{}, fmt.Errorf("unsupported output apiVersion for Container: %s", apiVersion)
	}
}

// NormalizeContainer takes an external ContainerDoc request and returns an internal object and chosen apiVersion.
func NormalizeContainer(req ext.ContainerDoc) (intmodel.Container, ext.Version, error) {
	version := DefaultVersion(req.APIVersion)
	internal, err := ConvertContainerDocToInternal(req)
	if err != nil {
		return intmodel.Container{}, "", err
	}
	return internal, version, nil
}

// convertContainerSpecToInternal converts an external ContainerSpec to the internal ContainerSpec type.
// This is used for nested ContainerSpecs in CellSpec.
func convertContainerSpecToInternal(in ext.ContainerSpec) intmodel.ContainerSpec {
	return intmodel.ContainerSpec{
		ID:                     in.ID,
		ContainerdID:           in.ContainerdID,
		RealmName:              in.RealmID,
		SpaceName:              in.SpaceID,
		StackName:              in.StackID,
		CellName:               in.CellID,
		Root:                   in.Root,
		Image:                  in.Image,
		Command:                in.Command,
		Args:                   in.Args,
		WorkingDir:             in.WorkingDir,
		Env:                    in.Env,
		Volumes:                volumeMountsToInternal(in.Volumes),
		Privileged:             in.Privileged,
		HostNetwork:            in.HostNetwork,
		HostPID:                in.HostPID,
		HostCgroup:             in.HostCgroup,
		User:                   in.User,
		ReadOnlyRootFilesystem: in.ReadOnlyRootFilesystem,
		Capabilities:           convertCapabilitiesToInternal(in.Capabilities),
		SecurityOpts:           in.SecurityOpts,
		Devices:                in.Devices,
		Tmpfs:                  convertTmpfsMountsToInternal(in.Tmpfs),
		Resources:              convertResourcesToInternal(in.Resources),
		Secrets:                convertSecretsToInternal(in.Secrets),
		Repos:                  reposToInternal(in.Repos),
		Git:                    GitToInternal(in.Git),
		CNIConfigPath:          in.CNIConfigPath,
		RestartPolicy:          in.RestartPolicy,
		RestartBackoffSeconds:  in.RestartBackoffSeconds,
		RestartMaxRetries:      in.RestartMaxRetries,
		Attachable:             in.Attachable,
		Tty:                    convertContainerTtyToInternal(in.Tty),
	}
}

// BuildContainerSpecExternalFromInternal converts an internal ContainerSpec to the external ContainerSpec type.
// This is used for nested ContainerSpecs in CellSpec.
func BuildContainerSpecExternalFromInternal(in intmodel.ContainerSpec) ext.ContainerSpec {
	return ext.ContainerSpec{
		ID:                     in.ID,
		ContainerdID:           in.ContainerdID,
		RealmID:                in.RealmName,
		SpaceID:                in.SpaceName,
		StackID:                in.StackName,
		CellID:                 in.CellName,
		Root:                   in.Root,
		Image:                  in.Image,
		Command:                in.Command,
		Args:                   in.Args,
		WorkingDir:             in.WorkingDir,
		Env:                    in.Env,
		Volumes:                volumeMountsToExternal(in.Volumes),
		Privileged:             in.Privileged,
		HostNetwork:            in.HostNetwork,
		HostPID:                in.HostPID,
		HostCgroup:             in.HostCgroup,
		User:                   in.User,
		ReadOnlyRootFilesystem: in.ReadOnlyRootFilesystem,
		Capabilities:           buildCapabilitiesExternalFromInternal(in.Capabilities),
		SecurityOpts:           in.SecurityOpts,
		Devices:                in.Devices,
		Tmpfs:                  buildTmpfsMountsExternalFromInternal(in.Tmpfs),
		Resources:              buildResourcesExternalFromInternal(in.Resources),
		Secrets:                buildSecretsExternalFromInternal(in.Secrets),
		Repos:                  reposToExternal(in.Repos),
		Git:                    GitToExternal(in.Git),
		CNIConfigPath:          in.CNIConfigPath,
		RestartPolicy:          in.RestartPolicy,
		RestartBackoffSeconds:  in.RestartBackoffSeconds,
		RestartMaxRetries:      in.RestartMaxRetries,
		Attachable:             in.Attachable,
		Tty:                    buildContainerTtyExternalFromInternal(in.Tty),
	}
}

// convertContainerTtyToInternal converts an external ContainerTty payload to
// the internal modelhub mirror. Returns nil for a nil or zero-value input so
// downstream callers can use the ContainerTty.IsEmpty contract.
func convertContainerTtyToInternal(in *ext.ContainerTty) *intmodel.ContainerTty {
	if in.IsEmpty() {
		return nil
	}
	out := &intmodel.ContainerTty{
		Prompt:     in.Prompt,
		LogFile:    in.LogFile,
		LogLevel:   in.LogLevel,
		BootScreen: in.BootScreen,
		Overlays:   in.Overlays,
	}
	if len(in.OnInit) > 0 {
		out.OnInit = make([]intmodel.TtyStage, len(in.OnInit))
		for i, s := range in.OnInit {
			out.OnInit[i] = intmodel.TtyStage{Script: s.Script, RunOn: s.RunOn}
		}
	}
	return out
}

// buildContainerTtyExternalFromInternal is the inverse of
// convertContainerTtyToInternal.
func buildContainerTtyExternalFromInternal(in *intmodel.ContainerTty) *ext.ContainerTty {
	if in.IsEmpty() {
		return nil
	}
	out := &ext.ContainerTty{
		Prompt:     in.Prompt,
		LogFile:    in.LogFile,
		LogLevel:   in.LogLevel,
		BootScreen: in.BootScreen,
		Overlays:   in.Overlays,
	}
	if len(in.OnInit) > 0 {
		out.OnInit = make([]ext.TtyStage, len(in.OnInit))
		for i, s := range in.OnInit {
			out.OnInit[i] = ext.TtyStage{Script: s.Script, RunOn: s.RunOn}
		}
	}
	return out
}

// convertCellTtyToInternal converts an external CellTty payload to the
// internal modelhub mirror. Returns nil when the block is absent or only
// contains zero-value fields.
func convertCellTtyToInternal(in *ext.CellTty) *intmodel.CellTty {
	if in == nil || in.Default == "" {
		return nil
	}
	return &intmodel.CellTty{Default: in.Default}
}

// buildCellTtyExternalFromInternal is the inverse of convertCellTtyToInternal.
func buildCellTtyExternalFromInternal(in *intmodel.CellTty) *ext.CellTty {
	if in == nil || in.Default == "" {
		return nil
	}
	return &ext.CellTty{Default: in.Default}
}

// validateContainerTty enforces the AC that any tty field set on a
// container with Attachable=false is a validation error. The tty block
// is config that only takes effect when Attachable=true (the capability
// gate); silently dropping it on a non-attachable container would let a
// future apply silently ignore configured prompts/onInit scripts.
//
// It also enforces the LogLevel enum (issue #599): empty or one of
// debug/info/warn/error. Unknown values are rejected at apply time
// rather than silently coerced to "info" downstream, since the
// kuketty wrapper's debug log is the operator's primary diagnostic
// when an attach session misbehaves.
func validateContainerTty(spec ext.ContainerSpec) error {
	if !spec.Attachable {
		if !spec.Tty.IsEmpty() {
			return fmt.Errorf("container %q: tty fields require attachable: true", spec.ID)
		}
		return nil
	}
	if spec.Tty == nil {
		return nil
	}
	if err := validateTtyLogLevel(spec.Tty.LogLevel); err != nil {
		return fmt.Errorf("container %q: %w", spec.ID, err)
	}
	if err := ValidateBootScreen("tty.bootScreen", spec.Tty.BootScreen); err != nil {
		return fmt.Errorf("container %q: %w", spec.ID, err)
	}
	if err := ValidateOverlays("tty.overlays", spec.Tty.Overlays); err != nil {
		return fmt.Errorf("container %q: %w", spec.ID, err)
	}
	for i, s := range spec.Tty.OnInit {
		if err := validateTtyStageRunOn(s.RunOn); err != nil {
			return fmt.Errorf("container %q: onInit[%d]: %w", spec.ID, i, err)
		}
	}
	if err := validateContainerCreateStagePersistence(spec); err != nil {
		return err
	}
	return nil
}

// validateContainerRestart enforces the bounds and policy-applicability of the
// user-authored restart-tuning fields (#1235). The fields parameterize the
// runner's hardcoded backoff floor and on-failure retry cap (#1233); they are
// rejected at apply time rather than silently ignored when they can never take
// effect, mirroring validateContainerTty's "config that can't take effect is an
// error" contract.
//
//   - restartBackoffSeconds: must be >= 0, and only valid under a restarting
//     policy (`always` or `on-failure`) — the floor never applies to a
//     `never`/empty policy that does not restart on exit.
//   - restartMaxRetries: must be >= 1, and only valid under `on-failure` — the
//     cap is on-failure-specific (`always` is uncapped by contract, see
//     refresh.go:restartDecisionFor).
func validateContainerRestart(spec ext.ContainerSpec) error {
	policy := spec.RestartPolicy
	restarts := policy == intmodel.RestartPolicyAlways || policy == intmodel.RestartPolicyOnFailure
	if spec.RestartBackoffSeconds != nil {
		if *spec.RestartBackoffSeconds < 0 {
			return fmt.Errorf(
				"container %q: restartBackoffSeconds must be >= 0, got %d",
				spec.ID,
				*spec.RestartBackoffSeconds,
			)
		}
		if !restarts {
			return fmt.Errorf(
				"container %q: restartBackoffSeconds requires restartPolicy %q or %q, got %q",
				spec.ID, intmodel.RestartPolicyAlways, intmodel.RestartPolicyOnFailure, policy,
			)
		}
	}
	if spec.RestartMaxRetries != nil {
		if *spec.RestartMaxRetries < 1 {
			return fmt.Errorf("container %q: restartMaxRetries must be >= 1, got %d", spec.ID, *spec.RestartMaxRetries)
		}
		if policy != intmodel.RestartPolicyOnFailure {
			return fmt.Errorf(
				"container %q: restartMaxRetries requires restartPolicy %q, got %q",
				spec.ID, intmodel.RestartPolicyOnFailure, policy,
			)
		}
	}
	return nil
}

// validateContainerCreateStagePersistence enforces that a container declaring
// runOn: create stages has at least one persistent writable mount. Without one,
// the side effects of create stages (npm ci, DB seed, bootstrap) evaporate when
// the container's writable layer is dropped on the next recreate while
// ContainerStatus.Stages still reports State == "done" — the run-once gate
// (phase C2, #737) would then silently skip a stage whose effect no longer
// exists. TtyStage has no per-stage target field, so the reasoning is
// container-scoped: any runOn: create stage on a container with no persistent
// writable mount is at risk. Issue #738.
//
// A mount is treated as a persistent writable target when it is a VolumeMount
// whose Kind is anything other than tmpfs (so VolumeKindBind, including the
// empty back-compat default, plus any future persistent kind like a future
// pvc:) and is not declared ReadOnly. ReadOnlyRootFilesystem alone does not
// affect the decision — the test is solely the presence of at least one
// persistent writable VolumeMount. ContainerSpec.Tmpfs entries are explicitly
// ephemeral and never count.
func validateContainerCreateStagePersistence(spec ext.ContainerSpec) error {
	if spec.Tty == nil {
		return nil
	}
	hasCreate := false
	for _, s := range spec.Tty.OnInit {
		if s.RunOn == ext.RunOnCreate {
			hasCreate = true
			break
		}
	}
	if !hasCreate {
		return nil
	}
	for _, v := range spec.Volumes {
		if v.Kind == ext.VolumeKindTmpfs {
			continue
		}
		if v.ReadOnly {
			continue
		}
		return nil
	}
	return fmt.Errorf(
		"container %q: tty.onInit has runOn: %q stages but the container has no persistent writable mount; "+
			"declare a volumes: entry of kind bind covering the stage's write target so its side effects "+
			"survive container recreate, or move the work into a runOn: %q stage",
		spec.ID, ext.RunOnCreate, ext.RunOnStart,
	)
}

// validateContainerVolumes enforces the per-kind VolumeMount contract, with the
// volume-reference (kind: volume) case the focus of step 4 (#1016). The bind
// and tmpfs kinds keep their historical lenient handling — an empty/relative
// bind source is still skipped downstream rather than rejected here, so existing
// specs are unaffected — except that a volumeRef block is only ever valid on a
// volume-kind mount. The volume kind requires exactly one of a same-scope
// `source: <name>` or a cross-scope `volumeRef:`, a name (not an absolute path)
// for the same-scope form, a complete-and-safe ref scope for the cross-scope
// form, and an absolute Target.
func validateContainerVolumes(spec ext.ContainerSpec) error {
	for i, v := range spec.Volumes {
		if v.VolumeRef != nil && v.Kind != ext.VolumeKindVolume {
			return fmt.Errorf(
				"container %q volume %d: volumeRef is only valid on a kind: volume mount",
				spec.ID, i,
			)
		}
		switch v.Kind {
		case ext.VolumeKindVolume:
			if err := validateVolumeKindMount(v); err != nil {
				return fmt.Errorf("container %q volume %d: %w", spec.ID, i, err)
			}
		case ext.VolumeKindTmpfs:
			if v.Source != "" {
				return fmt.Errorf("container %q volume %d: %w", spec.ID, i, errdefs.ErrVolumeTmpfsSourceForbidden)
			}
		case "", ext.VolumeKindBind:
			// Lenient: an empty/relative bind source is skipped by the OCI
			// mount builder, not rejected — preserving pre-#1016 behavior.
		default:
			return fmt.Errorf("container %q volume %d: %w (got %q)", spec.ID, i, errdefs.ErrVolumeKindUnknown, v.Kind)
		}
	}
	return nil
}

// validateVolumeKindMount validates a single kind: volume VolumeMount: exactly
// one of Source (same-scope name) or VolumeRef (cross-scope) is set, a same-
// scope Source is a name rather than an absolute path, a VolumeRef carries a
// complete and path-safe scope, and the Target is absolute.
func validateVolumeKindMount(v ext.VolumeMount) error {
	hasSource := strings.TrimSpace(v.Source) != ""
	hasRef := v.VolumeRef != nil
	switch {
	case hasSource && hasRef:
		return errdefs.ErrVolumeRefSourceExclusive
	case !hasSource && !hasRef:
		return errdefs.ErrVolumeRefSourceMissing
	}
	if hasSource {
		if filepath.IsAbs(v.Source) {
			return errdefs.ErrVolumeSourceNotName
		}
		if !volumeSegmentSafe(v.Source) {
			return errdefs.ErrVolumeCoordUnsafe
		}
	}
	if hasRef {
		if err := validateVolumeRefScope(*v.VolumeRef); err != nil {
			return err
		}
	}
	if strings.TrimSpace(v.Target) == "" {
		return errdefs.ErrVolumeTargetRequired
	}
	if !filepath.IsAbs(v.Target) {
		return errdefs.ErrVolumeTargetNotAbsolute
	}
	return nil
}

// validateVolumeRefScope enforces the VolumeRef scope contract: Name and Realm
// are mandatory, a deeper coordinate requires every shallower one, and every
// coordinate must be path-safe (no "/", "..", or NUL that would escape the
// volumes tree once fs.VolumePath joins it). Mirrors the parser's
// validateVolumeScope, bounded at stack depth — a Volume is never cell-scoped.
func validateVolumeRefScope(ref ext.VolumeRef) error {
	name := strings.TrimSpace(ref.Name)
	realm := strings.TrimSpace(ref.Realm)
	space := strings.TrimSpace(ref.Space)
	stack := strings.TrimSpace(ref.Stack)
	if name == "" {
		return errdefs.ErrVolumeRefNameRequired
	}
	if realm == "" {
		return errdefs.ErrVolumeRefRealmRequired
	}
	if stack != "" && space == "" {
		return errdefs.ErrVolumeRefScopeIncomplete
	}
	for _, seg := range []string{name, realm, space, stack} {
		if seg != "" && !volumeSegmentSafe(seg) {
			return errdefs.ErrVolumeCoordUnsafe
		}
	}
	return nil
}

// volumeSegmentSafe reports whether a volume name or scope coordinate is safe to
// filepath.Join into the volumes tree — no path separator, parent-dir token, or
// NUL that would let the resolved mount escape its scope.
func volumeSegmentSafe(seg string) bool {
	if seg == "." || seg == ".." {
		return false
	}
	return !strings.ContainsAny(seg, "/\x00") && !strings.Contains(seg, "..")
}

// validateTtyLogLevel accepts the empty string (the daemon defaults to
// "info" downstream) or one of the four sbsh log levels. Issue #599.
func validateTtyLogLevel(level string) error {
	switch level {
	case "", "debug", "info", "warn", "error":
		return nil
	}
	return fmt.Errorf("tty.logLevel %q: must be one of debug, info, warn, error", level)
}

// ValidateBootScreen accepts the empty string (inherit, or on for the
// daemon-wide default) or one of "on" and "off". field names the setting in
// the error: tty.bootScreen or kukettyBootScreen. Issue #1786.
func ValidateBootScreen(field, value string) error {
	switch value {
	case "", ext.BootScreenOn, ext.BootScreenOff:
		return nil
	}
	return fmt.Errorf("%s %q: must be %q or %q", field, value, ext.BootScreenOn, ext.BootScreenOff)
}

// ValidateOverlays accepts the empty string (inherit, or on for the
// daemon-wide default) or one of "on" and "off". field names the setting in
// the error: tty.overlays or kukettyOverlays. Issue #1787.
func ValidateOverlays(field, value string) error {
	switch value {
	case "", ext.OverlaysOn, ext.OverlaysOff:
		return nil
	}
	return fmt.Errorf("%s %q: must be %q or %q", field, value, ext.OverlaysOn, ext.OverlaysOff)
}

// validateTtyStageRunOn accepts the empty string (treated as "start"
// downstream) or one of the two known runOn values. Unknown values are
// rejected at apply time rather than silently routed to the default lane, so a
// typo'd `runOn: craete` surfaces as an error instead of running the stage on
// every boot. Issue #635.
func validateTtyStageRunOn(runOn string) error {
	switch runOn {
	case "", ext.RunOnStart, ext.RunOnCreate:
		return nil
	}
	return fmt.Errorf("tty stage runOn %q: must be one of %q, %q (or empty)", runOn, ext.RunOnStart, ext.RunOnCreate)
}

// resolveCellRootContainer enforces the rules around CellSpec.RootContainerID
// and ContainerSpec.Root and returns the resolved root container ID:
//   - At most one container may carry root: true. Issue #349: a second
//     root-flagged container would silently lose its Root intent, so it
//     surfaces as a hard error here.
//   - If RootContainerID is set, the named container must exist in the
//     array, and any container marked root: true must be that same one.
//   - If RootContainerID is empty but exactly one container has
//     root: true, that container's ID is the resolved root. Callers
//     building a normalized internal cell should overwrite
//     spec.RootContainerID with the returned value so downstream code
//     (runner.ensureCellRootContainerSpec, helpers.findRootContainer,
//     etc.) sees a self-consistent cell.
//   - If neither is set, returns "" — the runner builds a default root.
func resolveCellRootContainer(spec intmodel.CellSpec) (string, error) {
	var rootMarked []string
	for _, c := range spec.Containers {
		if c.Root {
			rootMarked = append(rootMarked, c.ID)
		}
	}
	if len(rootMarked) > 1 {
		return "", fmt.Errorf("%w: %v", errdefs.ErrMultipleRootContainers, rootMarked)
	}

	if spec.RootContainerID != "" {
		found := false
		for _, c := range spec.Containers {
			if c.ID == spec.RootContainerID {
				found = true
				break
			}
		}
		if !found {
			return "", fmt.Errorf(
				"rootContainerId %q not found in containers array",
				spec.RootContainerID,
			)
		}
		if len(rootMarked) == 1 && rootMarked[0] != spec.RootContainerID {
			return "", fmt.Errorf(
				"%w: rootContainerId is %q but container %q has root: true",
				errdefs.ErrRootContainerMismatch,
				spec.RootContainerID,
				rootMarked[0],
			)
		}
		return spec.RootContainerID, nil
	}

	if len(rootMarked) == 1 {
		return rootMarked[0], nil
	}
	return "", nil
}

// validateCellTty enforces the AC that CellTty.Default names an existing
// attachable container in the same cell (or is empty).
func validateCellTty(spec ext.CellSpec) error {
	if spec.Tty == nil || spec.Tty.Default == "" {
		return nil
	}
	for _, c := range spec.Containers {
		if c.ID == spec.Tty.Default {
			if !c.Attachable {
				return fmt.Errorf(
					"cell tty.default %q references container that is not attachable",
					spec.Tty.Default,
				)
			}
			return nil
		}
	}
	return fmt.Errorf(
		"cell tty.default %q does not match any container in this cell",
		spec.Tty.Default,
	)
}

func convertCapabilitiesToInternal(in *ext.ContainerCapabilities) *intmodel.ContainerCapabilities {
	if in == nil {
		return nil
	}
	return &intmodel.ContainerCapabilities{
		Drop: in.Drop,
		Add:  in.Add,
	}
}

func buildCapabilitiesExternalFromInternal(in *intmodel.ContainerCapabilities) *ext.ContainerCapabilities {
	if in == nil {
		return nil
	}
	return &ext.ContainerCapabilities{
		Drop: in.Drop,
		Add:  in.Add,
	}
}

func convertTmpfsMountsToInternal(in []ext.ContainerTmpfsMount) []intmodel.ContainerTmpfsMount {
	if len(in) == 0 {
		return nil
	}
	out := make([]intmodel.ContainerTmpfsMount, len(in))
	for i, m := range in {
		out[i] = intmodel.ContainerTmpfsMount{
			Path:      m.Path,
			SizeBytes: m.SizeBytes,
			Options:   m.Options,
		}
	}
	return out
}

func buildTmpfsMountsExternalFromInternal(in []intmodel.ContainerTmpfsMount) []ext.ContainerTmpfsMount {
	if len(in) == 0 {
		return nil
	}
	out := make([]ext.ContainerTmpfsMount, len(in))
	for i, m := range in {
		out[i] = ext.ContainerTmpfsMount{
			Path:      m.Path,
			SizeBytes: m.SizeBytes,
			Options:   m.Options,
		}
	}
	return out
}

func convertResourcesToInternal(in *ext.ContainerResources) *intmodel.ContainerResources {
	if in == nil {
		return nil
	}
	return &intmodel.ContainerResources{
		MemoryLimitBytes: in.MemoryLimitBytes,
		CPUShares:        in.CPUShares,
		PidsLimit:        in.PidsLimit,
	}
}

func buildResourcesExternalFromInternal(in *intmodel.ContainerResources) *ext.ContainerResources {
	if in == nil {
		return nil
	}
	return &ext.ContainerResources{
		MemoryLimitBytes: in.MemoryLimitBytes,
		CPUShares:        in.CPUShares,
		PidsLimit:        in.PidsLimit,
	}
}

// convertSecretsToInternal copies external secret references into the internal
// model. Only the reference metadata (name + source + optional mountPath) is
// carried; there is no value field on either side.
func convertSecretsToInternal(in []ext.ContainerSecret) []intmodel.ContainerSecret {
	if len(in) == 0 {
		return nil
	}
	out := make([]intmodel.ContainerSecret, len(in))
	for i, s := range in {
		out[i] = intmodel.ContainerSecret{
			Name:      s.Name,
			FromFile:  s.FromFile,
			FromEnv:   s.FromEnv,
			SecretRef: secretRefToInternal(s.SecretRef),
			MountPath: s.MountPath,
		}
	}
	return out
}

// secretRefToInternal copies an external ContainerSecretRef into the internal
// model, preserving nil. Issue #623.
func secretRefToInternal(in *ext.ContainerSecretRef) *intmodel.ContainerSecretRef {
	if in == nil {
		return nil
	}
	return &intmodel.ContainerSecretRef{
		Name:  in.Name,
		Realm: in.Realm,
		Space: in.Space,
		Stack: in.Stack,
		Cell:  in.Cell,
	}
}

// buildSecretsExternalFromInternal is the inverse of convertSecretsToInternal.
func buildSecretsExternalFromInternal(in []intmodel.ContainerSecret) []ext.ContainerSecret {
	if len(in) == 0 {
		return nil
	}
	out := make([]ext.ContainerSecret, len(in))
	for i, s := range in {
		out[i] = ext.ContainerSecret{
			Name:      s.Name,
			FromFile:  s.FromFile,
			FromEnv:   s.FromEnv,
			SecretRef: secretRefToExternal(s.SecretRef),
			MountPath: s.MountPath,
		}
	}
	return out
}

// secretRefToExternal is the inverse of secretRefToInternal. Issue #623.
func secretRefToExternal(in *intmodel.ContainerSecretRef) *ext.ContainerSecretRef {
	if in == nil {
		return nil
	}
	return &ext.ContainerSecretRef{
		Name:  in.Name,
		Realm: in.Realm,
		Space: in.Space,
		Stack: in.Stack,
		Cell:  in.Cell,
	}
}

// reposToInternal copies external repo declarations into the internal model.
// Issue #617.
func reposToInternal(in []ext.ContainerRepo) []intmodel.ContainerRepo {
	if len(in) == 0 {
		return nil
	}
	out := make([]intmodel.ContainerRepo, len(in))
	for i, r := range in {
		out[i] = intmodel.ContainerRepo{
			Name:      r.Name,
			Target:    r.Target,
			Branch:    r.Branch,
			Ref:       r.Ref,
			URL:       r.URL,
			Required:  r.Required,
			Git:       RepoGitToInternal(r.Git),
			Transport: r.Transport,
		}
	}
	return out
}

// reposToExternal is the inverse of reposToInternal.
func reposToExternal(in []intmodel.ContainerRepo) []ext.ContainerRepo {
	if len(in) == 0 {
		return nil
	}
	out := make([]ext.ContainerRepo, len(in))
	for i, r := range in {
		out[i] = ext.ContainerRepo{
			Name:      r.Name,
			Target:    r.Target,
			Branch:    r.Branch,
			Ref:       r.Ref,
			URL:       r.URL,
			Required:  r.Required,
			Git:       RepoGitToExternal(r.Git),
			Transport: r.Transport,
		}
	}
	return out
}

// repoStatusesToInternal copies external per-repo status into the internal
// model. Issue #617.
func repoStatusesToInternal(in []ext.RepoStatus) []intmodel.RepoStatus {
	if len(in) == 0 {
		return nil
	}
	out := make([]intmodel.RepoStatus, len(in))
	for i, s := range in {
		out[i] = intmodel.RepoStatus{
			Name:   s.Name,
			Target: s.Target,
			State:  s.State,
			Commit: s.Commit,
			Error:  s.Error,
		}
	}
	return out
}

// repoStatusesToExternal is the inverse of repoStatusesToInternal.
func repoStatusesToExternal(in []intmodel.RepoStatus) []ext.RepoStatus {
	if len(in) == 0 {
		return nil
	}
	out := make([]ext.RepoStatus, len(in))
	for i, s := range in {
		out[i] = ext.RepoStatus{
			Name:   s.Name,
			Target: s.Target,
			State:  s.State,
			Commit: s.Commit,
			Error:  s.Error,
		}
	}
	return out
}

// stageStatusesToInternal copies external per-stage status into the internal
// model. Phase B (#689) populates the field; phase C1 (#690) added the Hash
// key the controller-side merge uses to carry done records across stop/start.
// Issue #635.
func stageStatusesToInternal(in []ext.StageStatus) []intmodel.StageStatus {
	if len(in) == 0 {
		return nil
	}
	out := make([]intmodel.StageStatus, len(in))
	for i, s := range in {
		out[i] = intmodel.StageStatus{
			Index: s.Index,
			State: s.State,
			Error: s.Error,
			Hash:  s.Hash,
		}
	}
	return out
}

// stageStatusesToExternal is the inverse of stageStatusesToInternal.
func stageStatusesToExternal(in []intmodel.StageStatus) []ext.StageStatus {
	if len(in) == 0 {
		return nil
	}
	out := make([]ext.StageStatus, len(in))
	for i, s := range in {
		out[i] = ext.StageStatus{
			Index: s.Index,
			State: s.State,
			Error: s.Error,
			Hash:  s.Hash,
		}
	}
	return out
}

func convertSpaceDefaultsToInternal(in *ext.SpaceDefaults) *intmodel.SpaceDefaults {
	if in == nil {
		return nil
	}
	return &intmodel.SpaceDefaults{
		Container: convertSpaceContainerDefaultsToInternal(in.Container),
		Values:    copyStringMap(in.Values),
		Repos:     repoFillsToInternal(in.Repos),
		Secrets:   secretFillsToInternal(in.Secrets),
		Git:       GitToInternal(in.Git),
	}
}

func buildSpaceDefaultsExternalFromInternal(in *intmodel.SpaceDefaults) *ext.SpaceDefaults {
	if in == nil {
		return nil
	}
	return &ext.SpaceDefaults{
		Container: buildSpaceContainerDefaultsExternalFromInternal(in.Container),
		Values:    copyStringMap(in.Values),
		Repos:     repoFillsToExternal(in.Repos),
		Secrets:   secretFillsToExternal(in.Secrets),
		Git:       GitToExternal(in.Git),
	}
}

func convertSpaceContainerDefaultsToInternal(in *ext.SpaceContainerDefaults) *intmodel.SpaceContainerDefaults {
	if in == nil {
		return nil
	}
	return &intmodel.SpaceContainerDefaults{
		User:                   in.User,
		ReadOnlyRootFilesystem: copyBoolPtr(in.ReadOnlyRootFilesystem),
		Capabilities:           convertCapabilitiesToInternal(in.Capabilities),
		SecurityOpts:           in.SecurityOpts,
		Tmpfs:                  convertTmpfsMountsToInternal(in.Tmpfs),
		Resources:              convertResourcesToInternal(in.Resources),
	}
}

func buildSpaceContainerDefaultsExternalFromInternal(in *intmodel.SpaceContainerDefaults) *ext.SpaceContainerDefaults {
	if in == nil {
		return nil
	}
	return &ext.SpaceContainerDefaults{
		User:                   in.User,
		ReadOnlyRootFilesystem: copyBoolPtr(in.ReadOnlyRootFilesystem),
		Capabilities:           buildCapabilitiesExternalFromInternal(in.Capabilities),
		SecurityOpts:           in.SecurityOpts,
		Tmpfs:                  buildTmpfsMountsExternalFromInternal(in.Tmpfs),
		Resources:              buildResourcesExternalFromInternal(in.Resources),
	}
}

// cloneStringSlice returns a deep copy of in. Used by Status conversions so
// the external and internal models do not alias the same backing array.
// Returns nil for nil/empty input so the resulting Status field stays nil
// and `omitempty`-tagged JSON/YAML emit nothing (issue #328).
// cloneStringMap copies a string map; an empty map becomes nil.
func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneStringSlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	return append([]string(nil), in...)
}

func copyBoolPtr(in *bool) *bool {
	if in == nil {
		return nil
	}
	out := *in
	return &out
}

// convertCellProvenanceToInternal copies the external cell provenance block
// (issue #1021) into its internal mirror, deep-cloning the params map and
// env-override slice so the two model copies never alias. Returns nil for a
// nil input (hand-built cells carry no provenance).
func convertCellProvenanceToInternal(in *ext.CellProvenance) *intmodel.CellProvenance {
	if in == nil {
		return nil
	}
	out := &intmodel.CellProvenance{
		BindingKind: in.BindingKind,
		BindingRef: intmodel.CellBindingRef{
			Name:  in.BindingRef.Name,
			Realm: in.BindingRef.Realm,
			Space: in.BindingRef.Space,
			Stack: in.BindingRef.Stack,
		},
		EnvOverrides:     cloneStringSlice(in.EnvOverrides),
		Mode:             in.Mode,
		ParamOverrides:   copyStringMap(in.ParamOverrides),
		ConnectorMethods: copyStringMap(in.ConnectorMethods),
		State:            in.State,
	}
	if in.ConnectorVolumes != nil {
		out.ConnectorVolumes = make(map[string]intmodel.VolumeRef, len(in.ConnectorVolumes))
		for name, ref := range in.ConnectorVolumes {
			out.ConnectorVolumes[name] = intmodel.VolumeRef{
				Name: ref.Name, Realm: ref.Realm, Space: ref.Space, Stack: ref.Stack,
			}
		}
	}
	if in.ConnectorOverrides != nil {
		out.ConnectorOverrides = make(map[string]intmodel.ContainerSecretRef, len(in.ConnectorOverrides))
		for name, ref := range in.ConnectorOverrides {
			out.ConnectorOverrides[name] = *secretRefToInternal(&ref)
		}
	}
	if in.Params != nil {
		params := make(map[string]string, len(in.Params))
		for k, v := range in.Params {
			params[k] = v
		}
		out.Params = params
	}
	return out
}

// buildCellProvenanceExternalFromInternal is the internal → external inverse
// of convertCellProvenanceToInternal. Issue #1021.
func buildCellProvenanceExternalFromInternal(in *intmodel.CellProvenance) *ext.CellProvenance {
	if in == nil {
		return nil
	}
	out := &ext.CellProvenance{
		BindingKind: in.BindingKind,
		BindingRef: ext.CellBindingRef{
			Name:  in.BindingRef.Name,
			Realm: in.BindingRef.Realm,
			Space: in.BindingRef.Space,
			Stack: in.BindingRef.Stack,
		},
		EnvOverrides:     cloneStringSlice(in.EnvOverrides),
		Mode:             in.Mode,
		ParamOverrides:   copyStringMap(in.ParamOverrides),
		ConnectorMethods: copyStringMap(in.ConnectorMethods),
		State:            in.State,
	}
	if in.ConnectorVolumes != nil {
		out.ConnectorVolumes = make(map[string]ext.VolumeRef, len(in.ConnectorVolumes))
		for name, ref := range in.ConnectorVolumes {
			out.ConnectorVolumes[name] = ext.VolumeRef{
				Name: ref.Name, Realm: ref.Realm, Space: ref.Space, Stack: ref.Stack,
			}
		}
	}
	if in.ConnectorOverrides != nil {
		out.ConnectorOverrides = make(map[string]ext.ContainerSecretRef, len(in.ConnectorOverrides))
		for name, ref := range in.ConnectorOverrides {
			out.ConnectorOverrides[name] = *secretRefToExternal(&ref)
		}
	}
	if in.Params != nil {
		params := make(map[string]string, len(in.Params))
		for k, v := range in.Params {
			params[k] = v
		}
		out.Params = params
	}
	return out
}

func volumeMountsToInternal(in []ext.VolumeMount) []intmodel.VolumeMount {
	if in == nil {
		return nil
	}
	out := make([]intmodel.VolumeMount, len(in))
	for i, v := range in {
		out[i] = intmodel.VolumeMount{
			Kind:      intmodel.VolumeKind(v.Kind),
			Source:    v.Source,
			Target:    v.Target,
			VolumeRef: volumeRefToInternal(v.VolumeRef),
			ReadOnly:  v.ReadOnly,
			SizeBytes: v.SizeBytes,
			Mode:      v.Mode,
			Ensure:    v.Ensure,
		}
	}
	return out
}

func volumeMountsToExternal(in []intmodel.VolumeMount) []ext.VolumeMount {
	if in == nil {
		return nil
	}
	out := make([]ext.VolumeMount, len(in))
	for i, v := range in {
		out[i] = ext.VolumeMount{
			Kind:      ext.VolumeKind(v.Kind),
			Source:    v.Source,
			Target:    v.Target,
			VolumeRef: volumeRefToExternal(v.VolumeRef),
			ReadOnly:  v.ReadOnly,
			SizeBytes: v.SizeBytes,
			Mode:      v.Mode,
			Ensure:    v.Ensure,
		}
	}
	return out
}

// volumeRefToInternal converts an external VolumeRef to the internal hub type,
// preserving nil so a same-scope (bare-source) mount stays ref-less.
func volumeRefToInternal(in *ext.VolumeRef) *intmodel.VolumeRef {
	if in == nil {
		return nil
	}
	return &intmodel.VolumeRef{
		Name:  in.Name,
		Realm: in.Realm,
		Space: in.Space,
		Stack: in.Stack,
	}
}

// volumeRefToExternal is the inverse of volumeRefToInternal.
func volumeRefToExternal(in *intmodel.VolumeRef) *ext.VolumeRef {
	if in == nil {
		return nil
	}
	return &ext.VolumeRef{
		Name:  in.Name,
		Realm: in.Realm,
		Space: in.Space,
		Stack: in.Stack,
	}
}

// convertContainerStatusesToInternal converts a slice of external ContainerStatus to internal ContainerStatus.
func convertContainerStatusesToInternal(in []ext.ContainerStatus) []intmodel.ContainerStatus {
	if in == nil {
		return []intmodel.ContainerStatus{}
	}
	result := make([]intmodel.ContainerStatus, len(in))
	for i, status := range in {
		result[i] = intmodel.ContainerStatus{
			Name:         status.Name,
			ID:           status.ID,
			CreatedAt:    status.CreatedAt,
			State:        intmodel.ContainerState(status.State),
			RestartCount: status.RestartCount,
			RestartTime:  status.RestartTime,
			StartTime:    status.StartTime,
			FinishTime:   status.FinishTime,
			ExitCode:     status.ExitCode,
			ExitSignal:   status.ExitSignal,
			Reason:       status.Reason,
			Message:      status.Message,
			Repos:        repoStatusesToInternal(status.Repos),
			Stages:       stageStatusesToInternal(status.Stages),
			Supervisor:   status.Supervisor.DeepCopy(),
			ImagePull:    status.ImagePull.DeepCopy(),
		}
	}
	return result
}

// buildContainerStatusesExternalFromInternal converts a slice of internal ContainerStatus to external ContainerStatus.
func buildContainerStatusesExternalFromInternal(in []intmodel.ContainerStatus) []ext.ContainerStatus {
	if in == nil {
		return []ext.ContainerStatus{}
	}
	result := make([]ext.ContainerStatus, len(in))
	for i, status := range in {
		result[i] = ext.ContainerStatus{
			Name:         status.Name,
			ID:           status.ID,
			CreatedAt:    status.CreatedAt,
			State:        ext.ContainerState(status.State),
			RestartCount: status.RestartCount,
			RestartTime:  status.RestartTime,
			StartTime:    status.StartTime,
			FinishTime:   status.FinishTime,
			ExitCode:     status.ExitCode,
			ExitSignal:   status.ExitSignal,
			Reason:       status.Reason,
			Message:      status.Message,
			Repos:        repoStatusesToExternal(status.Repos),
			Stages:       stageStatusesToExternal(status.Stages),
			Supervisor:   status.Supervisor.DeepCopy(),
			ImagePull:    status.ImagePull.DeepCopy(),
		}
	}
	return result
}

// ConvertCellDocToInternal converts an external CellDoc to the internal hub type.
func ConvertCellDocToInternal(in ext.CellDoc) (intmodel.Cell, error) {
	switch in.APIVersion {
	case VersionV1Beta1, "": // default/empty treated as v1beta1
		for _, c := range in.Spec.Containers {
			if err := validateContainerTty(c); err != nil {
				return intmodel.Cell{}, err
			}
			if err := validateContainerGit(c); err != nil {
				return intmodel.Cell{}, err
			}
			if err := validateContainerVolumes(c); err != nil {
				return intmodel.Cell{}, err
			}
			if err := validateContainerRestart(c); err != nil {
				return intmodel.Cell{}, err
			}
		}
		if err := validateCellTty(in.Spec); err != nil {
			return intmodel.Cell{}, err
		}
		cell := intmodel.Cell{
			Metadata: intmodel.CellMetadata{
				Name:        in.Metadata.Name,
				Labels:      in.Metadata.Labels,
				Annotations: in.Metadata.Annotations,
				Generation:  in.Metadata.Generation,
			},
			Spec: intmodel.CellSpec{
				ID:                  in.Spec.ID,
				RealmName:           in.Spec.RealmID,
				SpaceName:           in.Spec.SpaceID,
				StackName:           in.Spec.StackID,
				RootContainerID:     in.Spec.RootContainerID,
				Tty:                 convertCellTtyToInternal(in.Spec.Tty),
				AutoDelete:          in.Spec.AutoDelete,
				NestedCgroupRuntime: in.Spec.NestedCgroupRuntime,
				Requires:            cloneStringSlice(in.Spec.Requires),
				// RuntimeEnv is transport-only (v1beta1 carries yaml:"-"), so
				// the round-trip thread runs through here on the inbound RPC
				// path and is dropped at persistence time by
				// BuildCellExternalFromInternal → yaml.Marshal. Issue #834.
				RuntimeEnv: cloneStringSlice(in.Spec.RuntimeEnv),
				// Provenance is persisted lineage data (issue #1021), so it
				// round-trips in both conversion directions — unlike
				// RuntimeEnv, which the outbound builder drops.
				Provenance: convertCellProvenanceToInternal(in.Spec.Provenance),
				// IgnoreDiskPressure is transport-only (v1beta1 carries
				// yaml:"-") on the same inbound RPC path as RuntimeEnv; the
				// CreateCell guard reads it and BuildCellExternalFromInternal
				// drops it so the per-invocation override never persists.
				// Issue #1035.
				IgnoreDiskPressure: in.Spec.IgnoreDiskPressure,
			},
			Status: intmodel.CellStatus{
				State:              intmodel.CellState(in.Status.State),
				CgroupPath:         in.Status.CgroupPath,
				SubtreeControllers: cloneStringSlice(in.Status.SubtreeControllers),
				Network: intmodel.CellNetworkStatus{
					BridgeName: in.Status.Network.BridgeName,
				},
				Containers:         convertContainerStatusesToInternal(in.Status.Containers),
				ReadyObserved:      in.Status.ReadyObserved,
				CreatedAt:          in.Status.CreatedAt,
				UpdatedAt:          in.Status.UpdatedAt,
				ReadyAt:            in.Status.ReadyAt,
				Reason:             in.Status.Reason,
				Message:            in.Status.Message,
				CgroupReady:        in.Status.CgroupReady,
				ObservedGeneration: in.Status.ObservedGeneration,
				OutOfSync:          in.Status.OutOfSync,
				OutOfSyncReason:    in.Status.OutOfSyncReason,
				OutOfSyncError:     in.Status.OutOfSyncError,
			},
		}

		// Convert nested Containers slice
		cell.Spec.Containers = make([]intmodel.ContainerSpec, len(in.Spec.Containers))
		for i, extContainer := range in.Spec.Containers {
			cell.Spec.Containers[i] = convertContainerSpecToInternal(extContainer)
		}

		// Resolve RootContainerID. Auto-populates the field when a
		// container in the array carries root: true with no explicit
		// rootContainerId set, so the runner's explicit-root branch
		// (and every downstream consumer of cell.Spec.RootContainerID)
		// sees the user-supplied root spec instead of a default-built
		// one (issue #349).
		resolvedRoot, err := resolveCellRootContainer(cell.Spec)
		if err != nil {
			return intmodel.Cell{}, err
		}
		cell.Spec.RootContainerID = resolvedRoot

		return cell, nil
	default:
		return intmodel.Cell{}, fmt.Errorf("unsupported apiVersion for Cell: %s", in.APIVersion)
	}
}

// BuildCellExternalFromInternal emits an external CellDoc for a given version from an internal hub object.
func BuildCellExternalFromInternal(in intmodel.Cell, apiVersion ext.Version) (ext.CellDoc, error) {
	switch apiVersion {
	case VersionV1Beta1, "": // default to v1beta1
		cell := ext.CellDoc{
			APIVersion: VersionV1Beta1,
			Kind:       ext.KindCell,
			Metadata: ext.CellMetadata{
				Name:        in.Metadata.Name,
				Labels:      in.Metadata.Labels,
				Annotations: in.Metadata.Annotations,
				Generation:  in.Metadata.Generation,
			},
			Spec: ext.CellSpec{
				ID:                  in.Spec.ID,
				RealmID:             in.Spec.RealmName,
				SpaceID:             in.Spec.SpaceName,
				StackID:             in.Spec.StackName,
				RootContainerID:     in.Spec.RootContainerID,
				Tty:                 buildCellTtyExternalFromInternal(in.Spec.Tty),
				AutoDelete:          in.Spec.AutoDelete,
				NestedCgroupRuntime: in.Spec.NestedCgroupRuntime,
				Requires:            cloneStringSlice(in.Spec.Requires),
				// RuntimeEnv is deliberately NOT copied on the
				// internal → external direction (issue #834). The
				// v1beta1 _metadata.json on disk is JSON-marshaled from
				// this doc — persisting RuntimeEnv would pollute the
				// stored spec across restarts, defeating the
				// per-invocation contract that the divergent-spec check
				// must not trip on `--env`-injected keys. RPC reply
				// paths (GetCell, ListCells, …) likewise drop it since
				// no client reads RuntimeEnv off a response; the
				// operator always re-supplies --env on every invocation.
				// The CLI → daemon direction in ConvertCellDocToInternal
				// preserves it so the runner's OCI build sees the entries.
				//
				// Provenance, by contrast, IS copied here (issue #1021): it
				// is persisted lineage data, so the disk-write doc and the RPC
				// reply both carry it.
				Provenance: buildCellProvenanceExternalFromInternal(in.Spec.Provenance),
				// IgnoreDiskPressure is likewise NOT copied here (issue
				// #1035): it is a per-invocation creation override, not cell
				// state. Persisting it would silently exempt the cell's future
				// rematerializations from the disk-pressure guard. The CLI →
				// daemon direction in ConvertCellDocToInternal preserves it so
				// the CreateCell guard sees the override.
			},
			Status: ext.CellStatus{
				State:              ext.CellState(in.Status.State),
				CgroupPath:         in.Status.CgroupPath,
				SubtreeControllers: cloneStringSlice(in.Status.SubtreeControllers),
				Network: ext.CellNetworkStatus{
					BridgeName: in.Status.Network.BridgeName,
				},
				Containers:         buildContainerStatusesExternalFromInternal(in.Status.Containers),
				ReadyObserved:      in.Status.ReadyObserved,
				CreatedAt:          in.Status.CreatedAt,
				UpdatedAt:          in.Status.UpdatedAt,
				ReadyAt:            in.Status.ReadyAt,
				Reason:             in.Status.Reason,
				Message:            in.Status.Message,
				CgroupReady:        in.Status.CgroupReady,
				ObservedGeneration: in.Status.ObservedGeneration,
				OutOfSync:          in.Status.OutOfSync,
				OutOfSyncReason:    in.Status.OutOfSyncReason,
				OutOfSyncError:     in.Status.OutOfSyncError,
			},
		}

		// Convert nested Containers slice
		cell.Spec.Containers = make([]ext.ContainerSpec, len(in.Spec.Containers))
		for i, intContainer := range in.Spec.Containers {
			cell.Spec.Containers[i] = BuildContainerSpecExternalFromInternal(intContainer)
		}

		// Defensive validation on the way out: a malformed internal
		// cell (e.g. constructed without going through ConvertCellDoc-
		// ToInternal) should not silently round-trip. Reuses the same
		// rules the inbound path applies; the resolved ID is ignored
		// because the persisted RootContainerID is the source of truth
		// for serialization.
		if _, err := resolveCellRootContainer(in.Spec); err != nil {
			return ext.CellDoc{}, err
		}

		return cell, nil
	default:
		return ext.CellDoc{}, fmt.Errorf("unsupported output apiVersion for Cell: %s", apiVersion)
	}
}

// NormalizeCell takes an external CellDoc request and returns an internal object and chosen apiVersion.
func NormalizeCell(req ext.CellDoc) (intmodel.Cell, ext.Version, error) {
	version := req.APIVersion
	if version == "" {
		version = VersionV1Beta1
	}
	internal, err := ConvertCellDocToInternal(req)
	if err != nil {
		return intmodel.Cell{}, "", err
	}
	return internal, version, nil
}

func convertSpaceNetworkToInternal(in *ext.SpaceNetwork) *intmodel.SpaceNetwork {
	if in == nil {
		return nil
	}
	out := &intmodel.SpaceNetwork{}
	if in.Egress != nil {
		allow := make([]intmodel.EgressAllowRule, len(in.Egress.Allow))
		for i, r := range in.Egress.Allow {
			ports := append([]int(nil), r.Ports...)
			allow[i] = intmodel.EgressAllowRule{
				Host:  r.Host,
				CIDR:  r.CIDR,
				Ports: ports,
			}
		}
		out.Egress = &intmodel.EgressPolicy{
			Default: intmodel.EgressDefault(in.Egress.Default),
			Allow:   allow,
		}
	}
	return out
}

func buildSpaceNetworkExternalFromInternal(in *intmodel.SpaceNetwork) *ext.SpaceNetwork {
	if in == nil {
		return nil
	}
	out := &ext.SpaceNetwork{}
	if in.Egress != nil {
		allow := make([]ext.EgressAllowRule, len(in.Egress.Allow))
		for i, r := range in.Egress.Allow {
			ports := append([]int(nil), r.Ports...)
			allow[i] = ext.EgressAllowRule{
				Host:  r.Host,
				CIDR:  r.CIDR,
				Ports: ports,
			}
		}
		out.Egress = &ext.EgressPolicy{
			Default: ext.EgressDefault(in.Egress.Default),
			Allow:   allow,
		}
	}
	return out
}
