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

// Package runnertest holds Fake, the one test double of runner.Runner.
package runnertest

import (
	"errors"
	"fmt"
	"io"

	"github.com/eminwux/kukeon/internal/cni"
	"github.com/eminwux/kukeon/internal/controller/runner"
	"github.com/eminwux/kukeon/internal/ctr"
	"github.com/eminwux/kukeon/internal/kukettynotify"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
)

// ErrUnexpectedCall is returned by a Fake method whose …Fn field the test
// left unset. Match it with errors.Is.
var ErrUnexpectedCall = errors.New("unexpected runner call")

// Fake is a runner.Runner that calls the matching …Fn field for every
// method. A test sets the fields for the calls it expects and leaves the rest
// nil. An unset method returns ErrUnexpectedCall, wrapped with the method's
// name, beside zero values, so an unexpected call fails the test instead of
// panicking. A method that returns no error (NotifyCellTerminals,
// VolumeLoginStatus) does nothing and returns zero values. Close succeeds
// when unset, so a deferred Close never fails.
//
// The pattern is the one of kukeonv1.FakeClient and ctrtest.FakeClient. A
// test that needs state across calls keeps it in the closures it sets.
type Fake struct {
	BootstrapCNIFn                   func(cfgDir string, cacheDir string, binDir string) (cni.BootstrapReport, error)
	CgroupMountpointFn               func() (string, error)
	CloseFn                          func() error
	ContainerRootChainIDFn           func(namespace string, containerID string) (string, error)
	CreateAndStartCellFn             func(cell intmodel.Cell) (intmodel.Cell, error)
	CreateCellFn                     func(cell intmodel.Cell) (intmodel.Cell, error)
	CreateContainerFn                func(cell intmodel.Cell, container intmodel.ContainerSpec) (intmodel.Cell, error)
	CreateRealmFn                    func(realm intmodel.Realm) (intmodel.Realm, error)
	CreateSpaceFn                    func(space intmodel.Space) (intmodel.Space, error)
	CreateStackFn                    func(stack intmodel.Stack) (intmodel.Stack, error)
	DeleteBlueprintFn                func(blueprint intmodel.CellBlueprint) error
	DeleteCellFn                     func(cell intmodel.Cell) error
	DeleteConfigFn                   func(config intmodel.CellConfig) error
	DeleteConfigScheduleStatusFn     func(config intmodel.CellConfig) error
	DeleteContainerFn                func(cell intmodel.Cell, containerID string) error
	DeleteImageFn                    func(namespace string, ref string) error
	DeleteRealmFn                    func(realm intmodel.Realm) error
	DeleteSecretFn                   func(secret intmodel.Secret) error
	DeleteSourceFn                   func(source intmodel.Source) error
	DeleteSpaceFn                    func(space intmodel.Space) error
	DeleteStackFn                    func(stack intmodel.Stack) error
	DeleteTeamFn                     func(team intmodel.Team) error
	DeleteVolumeFn                   func(volume intmodel.Volume) error
	EnsureCellFn                     func(cell intmodel.Cell) (intmodel.Cell, error)
	EnsureContainerFn                func(cell intmodel.Cell, container intmodel.ContainerSpec) (intmodel.Cell, error)
	EnsureKukeonRootCgroupFn         func() (existsPre bool, created bool, err error)
	EnsureRealmFn                    func(realm intmodel.Realm) (intmodel.Realm, error)
	EnsureSpaceFn                    func(space intmodel.Space) (intmodel.Space, error)
	EnsureStackFn                    func(stack intmodel.Stack) (intmodel.Stack, error)
	ExecContainerFn                  func(cell intmodel.Cell, containerName string, spec ctr.ExecSpec, stdio ctr.ExecStdio) (ctr.ExecProcess, error)
	ExistsCellRootContainerFn        func(cell intmodel.Cell) (bool, error)
	ExistsCgroupFn                   func(doc any) (bool, error)
	ExistsRealmContainerdNamespaceFn func(namespace string) (bool, error)
	ExistsSpaceCNIConfigFn           func(space intmodel.Space) (bool, error)
	GetBlueprintFn                   func(blueprint intmodel.CellBlueprint) (intmodel.CellBlueprint, error)
	GetCellFn                        func(cell intmodel.Cell) (intmodel.Cell, error)
	GetConfigFn                      func(config intmodel.CellConfig) (intmodel.CellConfig, error)
	GetConfigScheduleStatusFn        func(config intmodel.CellConfig) (status intmodel.CellConfigScheduleStatus, found bool, err error)
	GetContainerStateFn              func(cell intmodel.Cell, containerID string) (intmodel.ContainerState, error)
	GetImageFn                       func(namespace string, ref string) (ctr.ImageInfo, error)
	GetRealmFn                       func(realm intmodel.Realm) (intmodel.Realm, error)
	GetSecretFn                      func(secret intmodel.Secret) (intmodel.Secret, error)
	GetSourceFn                      func(source intmodel.Source) (intmodel.Source, error)
	GetSpaceFn                       func(space intmodel.Space) (intmodel.Space, error)
	GetStackFn                       func(stack intmodel.Stack) (intmodel.Stack, error)
	GetTeamFn                        func(team intmodel.Team) (intmodel.Team, error)
	GetTeamDefaultsFn                func(defaults intmodel.TeamDefaults) (intmodel.TeamDefaults, error)
	GetVolumeFn                      func(volume intmodel.Volume) (intmodel.Volume, error)
	ImageChainIDFn                   func(namespace string, ref string) (string, error)
	InspectCellNetworkFn             func(cell intmodel.Cell, hostNetwork bool) (bool, string, error)
	InspectSpaceNetworkFn            func(space intmodel.Space) (cni.SpaceNetworkInfo, error)
	KillCellFn                       func(cell intmodel.Cell) (intmodel.Cell, error)
	ListBlueprintsFn                 func(realmName string, spaceName string, stackName string) ([]intmodel.CellBlueprint, error)
	ListCellsFn                      func(realmName string, spaceName string, stackName string) ([]intmodel.Cell, error)
	ListConfigsFn                    func(realmName string, spaceName string, stackName string) ([]intmodel.CellConfig, error)
	ListContainerdNamespacesFn       func() ([]string, error)
	ListContainersFn                 func(realmName string, spaceName string, stackName string, cellName string) ([]intmodel.ContainerSpec, error)
	ListImagesFn                     func(namespace string) ([]ctr.ImageInfo, error)
	ListRealmsFn                     func() ([]intmodel.Realm, error)
	ListSecretsFn                    func(realmName string, spaceName string, stackName string, cellName string) ([]intmodel.Secret, error)
	ListSourcesFn                    func(realmName string) ([]intmodel.Source, error)
	ListSpacesFn                     func(realmName string) ([]intmodel.Space, error)
	ListStacksFn                     func(realmName string, spaceName string) ([]intmodel.Stack, error)
	ListTeamsFn                      func(realmName string) ([]intmodel.Team, error)
	ListVolumesFn                    func(realmName string, spaceName string, stackName string) ([]intmodel.Volume, error)
	LoadImageFn                      func(namespace string, reader io.Reader) ([]string, error)
	LockTeamsFn                      func() (release func(), err error)
	NotifyCellTerminalsFn            func(cell intmodel.Cell, args kukettynotify.NotifyArgs)
	PatchCellMetadataFn              func(cell intmodel.Cell, mutate func(fresh *intmodel.Cell) bool) error
	PruneImagesFn                    func(namespace string) (ctr.PruneResult, error)
	PullImageFn                      func(namespace string, ref string) error
	PurgeCellFn                      func(cell intmodel.Cell) (runner.PurgeCellOutcome, error)
	PurgeRealmFn                     func(realm intmodel.Realm) (namespaceRemoved bool, err error)
	PurgeSpaceFn                     func(space intmodel.Space) error
	PurgeStackFn                     func(stack intmodel.Stack) error
	ReadSecretFn                     func(secret intmodel.Secret) (intmodel.Secret, error)
	ReconcileCellFn                  func(cell intmodel.Cell) (intmodel.Cell, runner.ReconcileOutcome, error)
	ReconcileRealmHealthFn           func(realm intmodel.Realm) (bool, error)
	ReconcileSpaceHealthFn           func(space intmodel.Space) (bool, error)
	ReconcileStackHealthFn           func(stack intmodel.Stack) (bool, error)
	RecreateCellFn                   func(cell intmodel.Cell) (intmodel.Cell, error)
	RefreshCellFn                    func(cell intmodel.Cell) (intmodel.Cell, int, error)
	RefreshRealmFn                   func(realm intmodel.Realm) (intmodel.Realm, bool, error)
	RefreshSpaceFn                   func(space intmodel.Space) (intmodel.Space, bool, error)
	RefreshStackFn                   func(stack intmodel.Stack) (intmodel.Stack, bool, error)
	ResolveSpaceCNIConfigPathFn      func(realmName string, spaceName string) (string, error)
	StartCellFn                      func(cell intmodel.Cell) (intmodel.Cell, error)
	StartContainerFn                 func(cell intmodel.Cell, containerID string) (intmodel.Cell, error)
	StopCellFn                       func(cell intmodel.Cell) (intmodel.Cell, error)
	StopCellNotifyingFn              func(cell intmodel.Cell, notice kukettynotify.Event) (intmodel.Cell, error)
	StopContainerFn                  func(cell intmodel.Cell, containerID string) error
	UpdateCellFn                     func(cell intmodel.Cell) (intmodel.Cell, error)
	UpdateCellMetadataFn             func(cell intmodel.Cell) error
	UpdateContainerFn                func(cell intmodel.Cell, container intmodel.ContainerSpec) (intmodel.Cell, error)
	UpdateRealmFn                    func(realm intmodel.Realm) (intmodel.Realm, error)
	UpdateSpaceFn                    func(space intmodel.Space) (intmodel.Space, error)
	UpdateStackFn                    func(stack intmodel.Stack) (intmodel.Stack, error)
	VolumeLoginStatusFn              func(volume intmodel.Volume) *intmodel.LoginStatus
	VolumeMountedByLiveCellFn        func(volume intmodel.Volume) (cellRef string, mounted bool, err error)
	WriteBlueprintFn                 func(blueprint intmodel.CellBlueprint) (created bool, err error)
	WriteConfigFn                    func(config intmodel.CellConfig) (created bool, err error)
	WriteConfigIfAbsentFn            func(config intmodel.CellConfig) error
	WriteConfigScheduleStatusFn      func(config intmodel.CellConfig, status intmodel.CellConfigScheduleStatus) error
	WriteSecretFn                    func(secret intmodel.Secret) (created bool, err error)
	WriteSourceFn                    func(source intmodel.Source) (created bool, err error)
	WriteTeamFn                      func(team intmodel.Team) (created bool, err error)
	WriteTeamDefaultsFn              func(defaults intmodel.TeamDefaults) (created bool, err error)
	WriteVolumeFn                    func(volume intmodel.Volume) (created bool, err error)
}

var _ runner.Runner = (*Fake)(nil)

func (f *Fake) BootstrapCNI(cfgDir string, cacheDir string, binDir string) (cni.BootstrapReport, error) {
	if f.BootstrapCNIFn != nil {
		return f.BootstrapCNIFn(cfgDir, cacheDir, binDir)
	}
	return cni.BootstrapReport{}, f.unset("BootstrapCNI")
}

func (f *Fake) CgroupMountpoint() (string, error) {
	if f.CgroupMountpointFn != nil {
		return f.CgroupMountpointFn()
	}
	return "", f.unset("CgroupMountpoint")
}

func (f *Fake) Close() error {
	if f.CloseFn != nil {
		return f.CloseFn()
	}
	return nil
}

func (f *Fake) ContainerRootChainID(namespace string, containerID string) (string, error) {
	if f.ContainerRootChainIDFn != nil {
		return f.ContainerRootChainIDFn(namespace, containerID)
	}
	return "", f.unset("ContainerRootChainID")
}

func (f *Fake) CreateAndStartCell(cell intmodel.Cell) (intmodel.Cell, error) {
	if f.CreateAndStartCellFn != nil {
		return f.CreateAndStartCellFn(cell)
	}
	return intmodel.Cell{}, f.unset("CreateAndStartCell")
}

func (f *Fake) CreateCell(cell intmodel.Cell) (intmodel.Cell, error) {
	if f.CreateCellFn != nil {
		return f.CreateCellFn(cell)
	}
	return intmodel.Cell{}, f.unset("CreateCell")
}

func (f *Fake) CreateContainer(cell intmodel.Cell, container intmodel.ContainerSpec) (intmodel.Cell, error) {
	if f.CreateContainerFn != nil {
		return f.CreateContainerFn(cell, container)
	}
	return intmodel.Cell{}, f.unset("CreateContainer")
}

func (f *Fake) CreateRealm(realm intmodel.Realm) (intmodel.Realm, error) {
	if f.CreateRealmFn != nil {
		return f.CreateRealmFn(realm)
	}
	return intmodel.Realm{}, f.unset("CreateRealm")
}

func (f *Fake) CreateSpace(space intmodel.Space) (intmodel.Space, error) {
	if f.CreateSpaceFn != nil {
		return f.CreateSpaceFn(space)
	}
	return intmodel.Space{}, f.unset("CreateSpace")
}

func (f *Fake) CreateStack(stack intmodel.Stack) (intmodel.Stack, error) {
	if f.CreateStackFn != nil {
		return f.CreateStackFn(stack)
	}
	return intmodel.Stack{}, f.unset("CreateStack")
}

func (f *Fake) DeleteBlueprint(blueprint intmodel.CellBlueprint) error {
	if f.DeleteBlueprintFn != nil {
		return f.DeleteBlueprintFn(blueprint)
	}
	return f.unset("DeleteBlueprint")
}

func (f *Fake) DeleteCell(cell intmodel.Cell) error {
	if f.DeleteCellFn != nil {
		return f.DeleteCellFn(cell)
	}
	return f.unset("DeleteCell")
}

func (f *Fake) DeleteConfig(config intmodel.CellConfig) error {
	if f.DeleteConfigFn != nil {
		return f.DeleteConfigFn(config)
	}
	return f.unset("DeleteConfig")
}

func (f *Fake) DeleteConfigScheduleStatus(config intmodel.CellConfig) error {
	if f.DeleteConfigScheduleStatusFn != nil {
		return f.DeleteConfigScheduleStatusFn(config)
	}
	return f.unset("DeleteConfigScheduleStatus")
}

func (f *Fake) DeleteContainer(cell intmodel.Cell, containerID string) error {
	if f.DeleteContainerFn != nil {
		return f.DeleteContainerFn(cell, containerID)
	}
	return f.unset("DeleteContainer")
}

func (f *Fake) DeleteImage(namespace string, ref string) error {
	if f.DeleteImageFn != nil {
		return f.DeleteImageFn(namespace, ref)
	}
	return f.unset("DeleteImage")
}

func (f *Fake) DeleteRealm(realm intmodel.Realm) error {
	if f.DeleteRealmFn != nil {
		return f.DeleteRealmFn(realm)
	}
	return f.unset("DeleteRealm")
}

func (f *Fake) DeleteSecret(secret intmodel.Secret) error {
	if f.DeleteSecretFn != nil {
		return f.DeleteSecretFn(secret)
	}
	return f.unset("DeleteSecret")
}

func (f *Fake) DeleteSource(source intmodel.Source) error {
	if f.DeleteSourceFn != nil {
		return f.DeleteSourceFn(source)
	}
	return f.unset("DeleteSource")
}

func (f *Fake) DeleteSpace(space intmodel.Space) error {
	if f.DeleteSpaceFn != nil {
		return f.DeleteSpaceFn(space)
	}
	return f.unset("DeleteSpace")
}

func (f *Fake) DeleteStack(stack intmodel.Stack) error {
	if f.DeleteStackFn != nil {
		return f.DeleteStackFn(stack)
	}
	return f.unset("DeleteStack")
}

func (f *Fake) DeleteTeam(team intmodel.Team) error {
	if f.DeleteTeamFn != nil {
		return f.DeleteTeamFn(team)
	}
	return f.unset("DeleteTeam")
}

func (f *Fake) DeleteVolume(volume intmodel.Volume) error {
	if f.DeleteVolumeFn != nil {
		return f.DeleteVolumeFn(volume)
	}
	return f.unset("DeleteVolume")
}

func (f *Fake) EnsureCell(cell intmodel.Cell) (intmodel.Cell, error) {
	if f.EnsureCellFn != nil {
		return f.EnsureCellFn(cell)
	}
	return intmodel.Cell{}, f.unset("EnsureCell")
}

func (f *Fake) EnsureContainer(cell intmodel.Cell, container intmodel.ContainerSpec) (intmodel.Cell, error) {
	if f.EnsureContainerFn != nil {
		return f.EnsureContainerFn(cell, container)
	}
	return intmodel.Cell{}, f.unset("EnsureContainer")
}

func (f *Fake) EnsureKukeonRootCgroup() (bool, bool, error) {
	if f.EnsureKukeonRootCgroupFn != nil {
		return f.EnsureKukeonRootCgroupFn()
	}
	return false, false, f.unset("EnsureKukeonRootCgroup")
}

func (f *Fake) EnsureRealm(realm intmodel.Realm) (intmodel.Realm, error) {
	if f.EnsureRealmFn != nil {
		return f.EnsureRealmFn(realm)
	}
	return intmodel.Realm{}, f.unset("EnsureRealm")
}

func (f *Fake) EnsureSpace(space intmodel.Space) (intmodel.Space, error) {
	if f.EnsureSpaceFn != nil {
		return f.EnsureSpaceFn(space)
	}
	return intmodel.Space{}, f.unset("EnsureSpace")
}

func (f *Fake) EnsureStack(stack intmodel.Stack) (intmodel.Stack, error) {
	if f.EnsureStackFn != nil {
		return f.EnsureStackFn(stack)
	}
	return intmodel.Stack{}, f.unset("EnsureStack")
}

func (f *Fake) ExecContainer(
	cell intmodel.Cell,
	containerName string,
	spec ctr.ExecSpec,
	stdio ctr.ExecStdio,
) (ctr.ExecProcess, error) {
	if f.ExecContainerFn != nil {
		return f.ExecContainerFn(cell, containerName, spec, stdio)
	}
	return nil, f.unset("ExecContainer")
}

func (f *Fake) ExistsCellRootContainer(cell intmodel.Cell) (bool, error) {
	if f.ExistsCellRootContainerFn != nil {
		return f.ExistsCellRootContainerFn(cell)
	}
	return false, f.unset("ExistsCellRootContainer")
}

func (f *Fake) ExistsCgroup(doc any) (bool, error) {
	if f.ExistsCgroupFn != nil {
		return f.ExistsCgroupFn(doc)
	}
	return false, f.unset("ExistsCgroup")
}

func (f *Fake) ExistsRealmContainerdNamespace(namespace string) (bool, error) {
	if f.ExistsRealmContainerdNamespaceFn != nil {
		return f.ExistsRealmContainerdNamespaceFn(namespace)
	}
	return false, f.unset("ExistsRealmContainerdNamespace")
}

func (f *Fake) ExistsSpaceCNIConfig(space intmodel.Space) (bool, error) {
	if f.ExistsSpaceCNIConfigFn != nil {
		return f.ExistsSpaceCNIConfigFn(space)
	}
	return false, f.unset("ExistsSpaceCNIConfig")
}

func (f *Fake) GetBlueprint(blueprint intmodel.CellBlueprint) (intmodel.CellBlueprint, error) {
	if f.GetBlueprintFn != nil {
		return f.GetBlueprintFn(blueprint)
	}
	return intmodel.CellBlueprint{}, f.unset("GetBlueprint")
}

func (f *Fake) GetCell(cell intmodel.Cell) (intmodel.Cell, error) {
	if f.GetCellFn != nil {
		return f.GetCellFn(cell)
	}
	return intmodel.Cell{}, f.unset("GetCell")
}

func (f *Fake) GetConfig(config intmodel.CellConfig) (intmodel.CellConfig, error) {
	if f.GetConfigFn != nil {
		return f.GetConfigFn(config)
	}
	return intmodel.CellConfig{}, f.unset("GetConfig")
}

func (f *Fake) GetConfigScheduleStatus(config intmodel.CellConfig) (intmodel.CellConfigScheduleStatus, bool, error) {
	if f.GetConfigScheduleStatusFn != nil {
		return f.GetConfigScheduleStatusFn(config)
	}
	return intmodel.CellConfigScheduleStatus{}, false, f.unset("GetConfigScheduleStatus")
}

func (f *Fake) GetContainerState(cell intmodel.Cell, containerID string) (intmodel.ContainerState, error) {
	if f.GetContainerStateFn != nil {
		return f.GetContainerStateFn(cell, containerID)
	}
	return 0, f.unset("GetContainerState")
}

func (f *Fake) GetImage(namespace string, ref string) (ctr.ImageInfo, error) {
	if f.GetImageFn != nil {
		return f.GetImageFn(namespace, ref)
	}
	return ctr.ImageInfo{}, f.unset("GetImage")
}

func (f *Fake) GetRealm(realm intmodel.Realm) (intmodel.Realm, error) {
	if f.GetRealmFn != nil {
		return f.GetRealmFn(realm)
	}
	return intmodel.Realm{}, f.unset("GetRealm")
}

func (f *Fake) GetSecret(secret intmodel.Secret) (intmodel.Secret, error) {
	if f.GetSecretFn != nil {
		return f.GetSecretFn(secret)
	}
	return intmodel.Secret{}, f.unset("GetSecret")
}

func (f *Fake) GetSource(source intmodel.Source) (intmodel.Source, error) {
	if f.GetSourceFn != nil {
		return f.GetSourceFn(source)
	}
	return intmodel.Source{}, f.unset("GetSource")
}

func (f *Fake) GetSpace(space intmodel.Space) (intmodel.Space, error) {
	if f.GetSpaceFn != nil {
		return f.GetSpaceFn(space)
	}
	return intmodel.Space{}, f.unset("GetSpace")
}

func (f *Fake) GetStack(stack intmodel.Stack) (intmodel.Stack, error) {
	if f.GetStackFn != nil {
		return f.GetStackFn(stack)
	}
	return intmodel.Stack{}, f.unset("GetStack")
}

func (f *Fake) GetTeam(team intmodel.Team) (intmodel.Team, error) {
	if f.GetTeamFn != nil {
		return f.GetTeamFn(team)
	}
	return intmodel.Team{}, f.unset("GetTeam")
}

func (f *Fake) GetTeamDefaults(defaults intmodel.TeamDefaults) (intmodel.TeamDefaults, error) {
	if f.GetTeamDefaultsFn != nil {
		return f.GetTeamDefaultsFn(defaults)
	}
	return intmodel.TeamDefaults{}, f.unset("GetTeamDefaults")
}

func (f *Fake) GetVolume(volume intmodel.Volume) (intmodel.Volume, error) {
	if f.GetVolumeFn != nil {
		return f.GetVolumeFn(volume)
	}
	return intmodel.Volume{}, f.unset("GetVolume")
}

func (f *Fake) ImageChainID(namespace string, ref string) (string, error) {
	if f.ImageChainIDFn != nil {
		return f.ImageChainIDFn(namespace, ref)
	}
	return "", f.unset("ImageChainID")
}

func (f *Fake) InspectCellNetwork(cell intmodel.Cell, hostNetwork bool) (bool, string, error) {
	if f.InspectCellNetworkFn != nil {
		return f.InspectCellNetworkFn(cell, hostNetwork)
	}
	return false, "", f.unset("InspectCellNetwork")
}

func (f *Fake) InspectSpaceNetwork(space intmodel.Space) (cni.SpaceNetworkInfo, error) {
	if f.InspectSpaceNetworkFn != nil {
		return f.InspectSpaceNetworkFn(space)
	}
	return cni.SpaceNetworkInfo{}, f.unset("InspectSpaceNetwork")
}

func (f *Fake) KillCell(cell intmodel.Cell) (intmodel.Cell, error) {
	if f.KillCellFn != nil {
		return f.KillCellFn(cell)
	}
	return intmodel.Cell{}, f.unset("KillCell")
}

func (f *Fake) ListBlueprints(realmName string, spaceName string, stackName string) ([]intmodel.CellBlueprint, error) {
	if f.ListBlueprintsFn != nil {
		return f.ListBlueprintsFn(realmName, spaceName, stackName)
	}
	return nil, f.unset("ListBlueprints")
}

func (f *Fake) ListCells(realmName string, spaceName string, stackName string) ([]intmodel.Cell, error) {
	if f.ListCellsFn != nil {
		return f.ListCellsFn(realmName, spaceName, stackName)
	}
	return nil, f.unset("ListCells")
}

func (f *Fake) ListConfigs(realmName string, spaceName string, stackName string) ([]intmodel.CellConfig, error) {
	if f.ListConfigsFn != nil {
		return f.ListConfigsFn(realmName, spaceName, stackName)
	}
	return nil, f.unset("ListConfigs")
}

func (f *Fake) ListContainerdNamespaces() ([]string, error) {
	if f.ListContainerdNamespacesFn != nil {
		return f.ListContainerdNamespacesFn()
	}
	return nil, f.unset("ListContainerdNamespaces")
}

func (f *Fake) ListContainers(
	realmName string,
	spaceName string,
	stackName string,
	cellName string,
) ([]intmodel.ContainerSpec, error) {
	if f.ListContainersFn != nil {
		return f.ListContainersFn(realmName, spaceName, stackName, cellName)
	}
	return nil, f.unset("ListContainers")
}

func (f *Fake) ListImages(namespace string) ([]ctr.ImageInfo, error) {
	if f.ListImagesFn != nil {
		return f.ListImagesFn(namespace)
	}
	return nil, f.unset("ListImages")
}

func (f *Fake) ListRealms() ([]intmodel.Realm, error) {
	if f.ListRealmsFn != nil {
		return f.ListRealmsFn()
	}
	return nil, f.unset("ListRealms")
}

func (f *Fake) ListSecrets(
	realmName string,
	spaceName string,
	stackName string,
	cellName string,
) ([]intmodel.Secret, error) {
	if f.ListSecretsFn != nil {
		return f.ListSecretsFn(realmName, spaceName, stackName, cellName)
	}
	return nil, f.unset("ListSecrets")
}

func (f *Fake) ListSources(realmName string) ([]intmodel.Source, error) {
	if f.ListSourcesFn != nil {
		return f.ListSourcesFn(realmName)
	}
	return nil, f.unset("ListSources")
}

func (f *Fake) ListSpaces(realmName string) ([]intmodel.Space, error) {
	if f.ListSpacesFn != nil {
		return f.ListSpacesFn(realmName)
	}
	return nil, f.unset("ListSpaces")
}

func (f *Fake) ListStacks(realmName string, spaceName string) ([]intmodel.Stack, error) {
	if f.ListStacksFn != nil {
		return f.ListStacksFn(realmName, spaceName)
	}
	return nil, f.unset("ListStacks")
}

func (f *Fake) ListTeams(realmName string) ([]intmodel.Team, error) {
	if f.ListTeamsFn != nil {
		return f.ListTeamsFn(realmName)
	}
	return nil, f.unset("ListTeams")
}

func (f *Fake) ListVolumes(realmName string, spaceName string, stackName string) ([]intmodel.Volume, error) {
	if f.ListVolumesFn != nil {
		return f.ListVolumesFn(realmName, spaceName, stackName)
	}
	return nil, f.unset("ListVolumes")
}

func (f *Fake) LoadImage(namespace string, reader io.Reader) ([]string, error) {
	if f.LoadImageFn != nil {
		return f.LoadImageFn(namespace, reader)
	}
	return nil, f.unset("LoadImage")
}

func (f *Fake) LockTeams() (func(), error) {
	if f.LockTeamsFn != nil {
		return f.LockTeamsFn()
	}
	return nil, f.unset("LockTeams")
}

func (f *Fake) NotifyCellTerminals(cell intmodel.Cell, args kukettynotify.NotifyArgs) {
	if f.NotifyCellTerminalsFn != nil {
		f.NotifyCellTerminalsFn(cell, args)
		return
	}
}

func (f *Fake) PatchCellMetadata(cell intmodel.Cell, mutate func(fresh *intmodel.Cell) bool) error {
	if f.PatchCellMetadataFn != nil {
		return f.PatchCellMetadataFn(cell, mutate)
	}
	return f.unset("PatchCellMetadata")
}

func (f *Fake) PruneImages(namespace string) (ctr.PruneResult, error) {
	if f.PruneImagesFn != nil {
		return f.PruneImagesFn(namespace)
	}
	return ctr.PruneResult{}, f.unset("PruneImages")
}

func (f *Fake) PullImage(namespace string, ref string) error {
	if f.PullImageFn != nil {
		return f.PullImageFn(namespace, ref)
	}
	return f.unset("PullImage")
}

func (f *Fake) PurgeCell(cell intmodel.Cell) (runner.PurgeCellOutcome, error) {
	if f.PurgeCellFn != nil {
		return f.PurgeCellFn(cell)
	}
	return runner.PurgeCellOutcome{}, f.unset("PurgeCell")
}

func (f *Fake) PurgeRealm(realm intmodel.Realm) (bool, error) {
	if f.PurgeRealmFn != nil {
		return f.PurgeRealmFn(realm)
	}
	return false, f.unset("PurgeRealm")
}

func (f *Fake) PurgeSpace(space intmodel.Space) error {
	if f.PurgeSpaceFn != nil {
		return f.PurgeSpaceFn(space)
	}
	return f.unset("PurgeSpace")
}

func (f *Fake) PurgeStack(stack intmodel.Stack) error {
	if f.PurgeStackFn != nil {
		return f.PurgeStackFn(stack)
	}
	return f.unset("PurgeStack")
}

func (f *Fake) ReadSecret(secret intmodel.Secret) (intmodel.Secret, error) {
	if f.ReadSecretFn != nil {
		return f.ReadSecretFn(secret)
	}
	return intmodel.Secret{}, f.unset("ReadSecret")
}

func (f *Fake) ReconcileCell(cell intmodel.Cell) (intmodel.Cell, runner.ReconcileOutcome, error) {
	if f.ReconcileCellFn != nil {
		return f.ReconcileCellFn(cell)
	}
	return intmodel.Cell{}, runner.ReconcileOutcome{}, f.unset("ReconcileCell")
}

func (f *Fake) ReconcileRealmHealth(realm intmodel.Realm) (bool, error) {
	if f.ReconcileRealmHealthFn != nil {
		return f.ReconcileRealmHealthFn(realm)
	}
	return false, f.unset("ReconcileRealmHealth")
}

func (f *Fake) ReconcileSpaceHealth(space intmodel.Space) (bool, error) {
	if f.ReconcileSpaceHealthFn != nil {
		return f.ReconcileSpaceHealthFn(space)
	}
	return false, f.unset("ReconcileSpaceHealth")
}

func (f *Fake) ReconcileStackHealth(stack intmodel.Stack) (bool, error) {
	if f.ReconcileStackHealthFn != nil {
		return f.ReconcileStackHealthFn(stack)
	}
	return false, f.unset("ReconcileStackHealth")
}

func (f *Fake) RecreateCell(cell intmodel.Cell) (intmodel.Cell, error) {
	if f.RecreateCellFn != nil {
		return f.RecreateCellFn(cell)
	}
	return intmodel.Cell{}, f.unset("RecreateCell")
}

func (f *Fake) RefreshCell(cell intmodel.Cell) (intmodel.Cell, int, error) {
	if f.RefreshCellFn != nil {
		return f.RefreshCellFn(cell)
	}
	return intmodel.Cell{}, 0, f.unset("RefreshCell")
}

func (f *Fake) RefreshRealm(realm intmodel.Realm) (intmodel.Realm, bool, error) {
	if f.RefreshRealmFn != nil {
		return f.RefreshRealmFn(realm)
	}
	return intmodel.Realm{}, false, f.unset("RefreshRealm")
}

func (f *Fake) RefreshSpace(space intmodel.Space) (intmodel.Space, bool, error) {
	if f.RefreshSpaceFn != nil {
		return f.RefreshSpaceFn(space)
	}
	return intmodel.Space{}, false, f.unset("RefreshSpace")
}

func (f *Fake) RefreshStack(stack intmodel.Stack) (intmodel.Stack, bool, error) {
	if f.RefreshStackFn != nil {
		return f.RefreshStackFn(stack)
	}
	return intmodel.Stack{}, false, f.unset("RefreshStack")
}

func (f *Fake) ResolveSpaceCNIConfigPath(realmName string, spaceName string) (string, error) {
	if f.ResolveSpaceCNIConfigPathFn != nil {
		return f.ResolveSpaceCNIConfigPathFn(realmName, spaceName)
	}
	return "", f.unset("ResolveSpaceCNIConfigPath")
}

func (f *Fake) StartCell(cell intmodel.Cell) (intmodel.Cell, error) {
	if f.StartCellFn != nil {
		return f.StartCellFn(cell)
	}
	return intmodel.Cell{}, f.unset("StartCell")
}

func (f *Fake) StartContainer(cell intmodel.Cell, containerID string) (intmodel.Cell, error) {
	if f.StartContainerFn != nil {
		return f.StartContainerFn(cell, containerID)
	}
	return intmodel.Cell{}, f.unset("StartContainer")
}

func (f *Fake) StopCell(cell intmodel.Cell) (intmodel.Cell, error) {
	if f.StopCellFn != nil {
		return f.StopCellFn(cell)
	}
	return intmodel.Cell{}, f.unset("StopCell")
}

func (f *Fake) StopCellNotifying(cell intmodel.Cell, notice kukettynotify.Event) (intmodel.Cell, error) {
	if f.StopCellNotifyingFn != nil {
		return f.StopCellNotifyingFn(cell, notice)
	}
	return intmodel.Cell{}, f.unset("StopCellNotifying")
}

func (f *Fake) StopContainer(cell intmodel.Cell, containerID string) error {
	if f.StopContainerFn != nil {
		return f.StopContainerFn(cell, containerID)
	}
	return f.unset("StopContainer")
}

func (f *Fake) UpdateCell(cell intmodel.Cell) (intmodel.Cell, error) {
	if f.UpdateCellFn != nil {
		return f.UpdateCellFn(cell)
	}
	return intmodel.Cell{}, f.unset("UpdateCell")
}

func (f *Fake) UpdateCellMetadata(cell intmodel.Cell) error {
	if f.UpdateCellMetadataFn != nil {
		return f.UpdateCellMetadataFn(cell)
	}
	return f.unset("UpdateCellMetadata")
}

func (f *Fake) UpdateContainer(cell intmodel.Cell, container intmodel.ContainerSpec) (intmodel.Cell, error) {
	if f.UpdateContainerFn != nil {
		return f.UpdateContainerFn(cell, container)
	}
	return intmodel.Cell{}, f.unset("UpdateContainer")
}

func (f *Fake) UpdateRealm(realm intmodel.Realm) (intmodel.Realm, error) {
	if f.UpdateRealmFn != nil {
		return f.UpdateRealmFn(realm)
	}
	return intmodel.Realm{}, f.unset("UpdateRealm")
}

func (f *Fake) UpdateSpace(space intmodel.Space) (intmodel.Space, error) {
	if f.UpdateSpaceFn != nil {
		return f.UpdateSpaceFn(space)
	}
	return intmodel.Space{}, f.unset("UpdateSpace")
}

func (f *Fake) UpdateStack(stack intmodel.Stack) (intmodel.Stack, error) {
	if f.UpdateStackFn != nil {
		return f.UpdateStackFn(stack)
	}
	return intmodel.Stack{}, f.unset("UpdateStack")
}

func (f *Fake) VolumeLoginStatus(volume intmodel.Volume) *intmodel.LoginStatus {
	if f.VolumeLoginStatusFn != nil {
		return f.VolumeLoginStatusFn(volume)
	}
	return nil
}

func (f *Fake) VolumeMountedByLiveCell(volume intmodel.Volume) (string, bool, error) {
	if f.VolumeMountedByLiveCellFn != nil {
		return f.VolumeMountedByLiveCellFn(volume)
	}
	return "", false, f.unset("VolumeMountedByLiveCell")
}

func (f *Fake) WriteBlueprint(blueprint intmodel.CellBlueprint) (bool, error) {
	if f.WriteBlueprintFn != nil {
		return f.WriteBlueprintFn(blueprint)
	}
	return false, f.unset("WriteBlueprint")
}

func (f *Fake) WriteConfig(config intmodel.CellConfig) (bool, error) {
	if f.WriteConfigFn != nil {
		return f.WriteConfigFn(config)
	}
	return false, f.unset("WriteConfig")
}

func (f *Fake) WriteConfigIfAbsent(config intmodel.CellConfig) error {
	if f.WriteConfigIfAbsentFn != nil {
		return f.WriteConfigIfAbsentFn(config)
	}
	return f.unset("WriteConfigIfAbsent")
}

func (f *Fake) WriteConfigScheduleStatus(config intmodel.CellConfig, status intmodel.CellConfigScheduleStatus) error {
	if f.WriteConfigScheduleStatusFn != nil {
		return f.WriteConfigScheduleStatusFn(config, status)
	}
	return f.unset("WriteConfigScheduleStatus")
}

func (f *Fake) WriteSecret(secret intmodel.Secret) (bool, error) {
	if f.WriteSecretFn != nil {
		return f.WriteSecretFn(secret)
	}
	return false, f.unset("WriteSecret")
}

func (f *Fake) WriteSource(source intmodel.Source) (bool, error) {
	if f.WriteSourceFn != nil {
		return f.WriteSourceFn(source)
	}
	return false, f.unset("WriteSource")
}

func (f *Fake) WriteTeam(team intmodel.Team) (bool, error) {
	if f.WriteTeamFn != nil {
		return f.WriteTeamFn(team)
	}
	return false, f.unset("WriteTeam")
}

func (f *Fake) WriteTeamDefaults(defaults intmodel.TeamDefaults) (bool, error) {
	if f.WriteTeamDefaultsFn != nil {
		return f.WriteTeamDefaultsFn(defaults)
	}
	return false, f.unset("WriteTeamDefaults")
}

func (f *Fake) WriteVolume(volume intmodel.Volume) (bool, error) {
	if f.WriteVolumeFn != nil {
		return f.WriteVolumeFn(volume)
	}
	return false, f.unset("WriteVolume")
}

// unset is the error of a method whose …Fn field is nil.
func (f *Fake) unset(method string) error {
	return fmt.Errorf("%w: %s", ErrUnexpectedCall, method)
}
