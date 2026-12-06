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

// Package runnertest holds Fake and FakeStore, the test doubles of
// runner.Runner and runner.Store.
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

// ErrUnexpectedCall is returned by a Fake or FakeStore method whose …Fn
// field the test left unset. Match it with errors.Is.
var ErrUnexpectedCall = errors.New("unexpected runner call")

// Fake is a runner.Runner that calls the matching …Fn field for every
// method. A test sets the fields for the calls it expects and leaves the rest
// nil. An unset method returns ErrUnexpectedCall, wrapped with the method's
// name, beside zero values, so an unexpected call fails the test instead of
// panicking. NotifyCellTerminals, which returns no error, does nothing.
// Close succeeds when unset, so a deferred Close never fails.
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
	DeleteCellFn                     func(cell intmodel.Cell) error
	DeleteContainerFn                func(cell intmodel.Cell, containerID string) error
	DeleteImageFn                    func(namespace string, ref string) error
	DeleteRealmFn                    func(realm intmodel.Realm) error
	DeleteSpaceFn                    func(space intmodel.Space) error
	DeleteStackFn                    func(stack intmodel.Stack) error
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
	GetCellFn                        func(cell intmodel.Cell) (intmodel.Cell, error)
	GetContainerStateFn              func(cell intmodel.Cell, containerID string) (intmodel.ContainerState, error)
	GetImageFn                       func(namespace string, ref string) (ctr.ImageInfo, error)
	GetRealmFn                       func(realm intmodel.Realm) (intmodel.Realm, error)
	GetSpaceFn                       func(space intmodel.Space) (intmodel.Space, error)
	GetStackFn                       func(stack intmodel.Stack) (intmodel.Stack, error)
	ImageChainIDFn                   func(namespace string, ref string) (string, error)
	InspectCellNetworkFn             func(cell intmodel.Cell, hostNetwork bool) (bool, string, error)
	InspectSpaceNetworkFn            func(space intmodel.Space) (cni.SpaceNetworkInfo, error)
	KillCellFn                       func(cell intmodel.Cell) (intmodel.Cell, error)
	ListCellsFn                      func(realmName string, spaceName string, stackName string) ([]intmodel.Cell, error)
	ListContainerdNamespacesFn       func() ([]string, error)
	ListContainersFn                 func(realmName string, spaceName string, stackName string, cellName string) ([]intmodel.ContainerSpec, error)
	ListImagesFn                     func(namespace string) ([]ctr.ImageInfo, error)
	ListRealmsFn                     func() ([]intmodel.Realm, error)
	ListSpacesFn                     func(realmName string) ([]intmodel.Space, error)
	ListStacksFn                     func(realmName string, spaceName string) ([]intmodel.Stack, error)
	LoadImageFn                      func(namespace string, reader io.Reader) ([]string, error)
	NotifyCellTerminalsFn            func(cell intmodel.Cell, args kukettynotify.NotifyArgs)
	PatchCellMetadataFn              func(cell intmodel.Cell, mutate func(fresh *intmodel.Cell) bool) error
	PruneImagesFn                    func(namespace string) (ctr.PruneResult, error)
	PullImageFn                      func(namespace string, ref string) error
	PurgeCellFn                      func(cell intmodel.Cell) (runner.PurgeCellOutcome, error)
	PurgeRealmFn                     func(realm intmodel.Realm) (namespaceRemoved bool, err error)
	PurgeSpaceFn                     func(space intmodel.Space) error
	PurgeStackFn                     func(stack intmodel.Stack) error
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

func (f *Fake) DeleteCell(cell intmodel.Cell) error {
	if f.DeleteCellFn != nil {
		return f.DeleteCellFn(cell)
	}
	return f.unset("DeleteCell")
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

func (f *Fake) GetCell(cell intmodel.Cell) (intmodel.Cell, error) {
	if f.GetCellFn != nil {
		return f.GetCellFn(cell)
	}
	return intmodel.Cell{}, f.unset("GetCell")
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

func (f *Fake) ListCells(realmName string, spaceName string, stackName string) ([]intmodel.Cell, error) {
	if f.ListCellsFn != nil {
		return f.ListCellsFn(realmName, spaceName, stackName)
	}
	return nil, f.unset("ListCells")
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

func (f *Fake) LoadImage(namespace string, reader io.Reader) ([]string, error) {
	if f.LoadImageFn != nil {
		return f.LoadImageFn(namespace, reader)
	}
	return nil, f.unset("LoadImage")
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

// unset is the error of a method whose …Fn field is nil.
func (f *Fake) unset(method string) error {
	return fmt.Errorf("%w: %s", ErrUnexpectedCall, method)
}
