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

// Package ctrtest holds FakeClient, the one test double of ctr.Client.
package ctrtest

import (
	"errors"
	"fmt"
	"io"

	"github.com/containerd/cgroups/v3/cgroup2"
	apitypes "github.com/containerd/containerd/api/types"
	containerd "github.com/containerd/containerd/v2/client"
	"github.com/eminwux/kukeon/internal/ctr"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
)

// ErrUnexpectedCall is returned by a FakeClient method whose …Fn field the
// test left unset, unless the fake is Lenient. Match it with errors.Is.
var ErrUnexpectedCall = errors.New("unexpected ctr client call")

// FakeClient is a ctr.Client that calls the matching …Fn field for every
// method. A test sets the fields for the calls it expects and leaves the rest
// nil. An unset method returns ErrUnexpectedCall, wrapped with the method's
// name, beside zero values. A method that returns no error (GetCgroupMountpoint,
// ImagePullStatus) returns zero values. Connect and Close succeed when unset,
// so a deferred Close never fails.
//
// Lenient changes what an unset method returns: zero values and a nil error,
// as if containerd were an empty host that accepts every call. Tests that
// drive a whole lifecycle path (delete a cell, purge a realm) use it and set
// only the calls they assert on.
//
// The pattern is the one of kukeonv1.FakeClient. A test that needs state
// across calls either keeps it in the closures it sets, or embeds
// *FakeClient in its own type and overrides methods.
type FakeClient struct {
	// Lenient makes unset methods succeed with zero values instead of
	// returning ErrUnexpectedCall.
	Lenient bool

	CgroupPathFn                      func(group string, mountpoint string) (string, error)
	CleanupNamespaceResourcesFn       func(namespace string, snapshotter string) error
	CloseFn                           func() error
	ConnectFn                         func() error
	ContainerProcessUIDFn             func(namespace string, container containerd.Container) (uint32, error)
	ContainerRootChainIDFn            func(namespace string, containerID string) (string, error)
	CreateContainerFn                 func(namespace string, spec ctr.ContainerSpec, creds []ctr.RegistryCredentials) (containerd.Container, error)
	CreateContainerFromSpecFn         func(namespace string, spec intmodel.ContainerSpec, creds []ctr.RegistryCredentials, opts ...ctr.BuildOption) (containerd.Container, error)
	CreateNamespaceFn                 func(namespace string) error
	DeleteCgroupFn                    func(group string, mountpoint string) error
	DeleteContainerFn                 func(namespace string, id string, opts ctr.ContainerDeleteOptions) error
	DeleteImageFn                     func(namespace string, ref string) error
	DeleteNamespaceFn                 func(namespace string) error
	EnableCellAllSubtreeControllersFn func(group string, mountpoint string) ([]string, error)
	EnableCellSubtreeControllersFn    func(group string, mountpoint string, controllers []string) ([]string, error)
	EnsureSubtreeControllersFn        func(group string, mountpoint string, controllers []string) ([]string, error)
	ExecTaskFn                        func(namespace string, containerdID string, spec ctr.ExecSpec, stdin io.Reader, stdout io.Writer, stderr io.Writer) (ctr.ExecProcess, error)
	ExistsContainerFn                 func(namespace string, id string) (bool, error)
	ExistsNamespaceFn                 func(namespace string) (bool, error)
	GetCgroupMountpointFn             func() string
	GetContainerFn                    func(namespace string, id string) (containerd.Container, error)
	GetCurrentCgroupPathFn            func() (string, error)
	GetImageFn                        func(namespace string, ref string) (ctr.ImageInfo, error)
	GetNamespaceFn                    func(namespace string) (string, error)
	ImageChainIDFn                    func(namespace string, ref string) (string, error)
	ImagePullStatusFn                 func(namespace string, containerID string) (ctr.PullProgress, bool)
	ListContainersFn                  func(namespace string, filters ...string) ([]containerd.Container, error)
	ListImagesFn                      func(namespace string) ([]ctr.ImageInfo, error)
	ListNamespacesFn                  func() ([]string, error)
	LoadCgroupFn                      func(group string, mountpoint string) (*cgroup2.Manager, error)
	LoadImageFn                       func(namespace string, reader io.Reader) ([]string, error)
	NamespaceStorageFn                func(namespace string) (ctr.StorageStats, error)
	NewCgroupFn                       func(spec ctr.CgroupSpec) (*cgroup2.Manager, error)
	PruneImagesFn                     func(namespace string) (ctr.PruneResult, error)
	PullImageFn                       func(namespace string, ref string) error
	RelocateProcessesToLeafFn         func(group string, mountpoint string, leaf string) error
	StartContainerFn                  func(namespace string, spec ctr.ContainerSpec, taskSpec ctr.TaskSpec) (containerd.Task, error)
	StopContainerFn                   func(namespace string, id string, opts ctr.StopContainerOptions) (*containerd.ExitStatus, error)
	TaskMetricsFn                     func(namespace string, id string) (*apitypes.Metric, error)
	TaskStatusFn                      func(namespace string, id string) (containerd.Status, error)
}

var _ ctr.Client = (*FakeClient)(nil)

func (f *FakeClient) CgroupPath(group string, mountpoint string) (string, error) {
	if f.CgroupPathFn != nil {
		return f.CgroupPathFn(group, mountpoint)
	}
	return "", f.unset("CgroupPath")
}

func (f *FakeClient) CleanupNamespaceResources(namespace string, snapshotter string) error {
	if f.CleanupNamespaceResourcesFn != nil {
		return f.CleanupNamespaceResourcesFn(namespace, snapshotter)
	}
	return f.unset("CleanupNamespaceResources")
}

func (f *FakeClient) Close() error {
	if f.CloseFn != nil {
		return f.CloseFn()
	}
	return nil
}

func (f *FakeClient) Connect() error {
	if f.ConnectFn != nil {
		return f.ConnectFn()
	}
	return nil
}

func (f *FakeClient) ContainerProcessUID(namespace string, container containerd.Container) (uint32, error) {
	if f.ContainerProcessUIDFn != nil {
		return f.ContainerProcessUIDFn(namespace, container)
	}
	return 0, f.unset("ContainerProcessUID")
}

func (f *FakeClient) ContainerRootChainID(namespace string, containerID string) (string, error) {
	if f.ContainerRootChainIDFn != nil {
		return f.ContainerRootChainIDFn(namespace, containerID)
	}
	return "", f.unset("ContainerRootChainID")
}

func (f *FakeClient) CreateContainer(
	namespace string,
	spec ctr.ContainerSpec,
	creds []ctr.RegistryCredentials,
) (containerd.Container, error) {
	if f.CreateContainerFn != nil {
		return f.CreateContainerFn(namespace, spec, creds)
	}
	return nil, f.unset("CreateContainer")
}

func (f *FakeClient) CreateContainerFromSpec(
	namespace string,
	spec intmodel.ContainerSpec,
	creds []ctr.RegistryCredentials,
	opts ...ctr.BuildOption,
) (containerd.Container, error) {
	if f.CreateContainerFromSpecFn != nil {
		return f.CreateContainerFromSpecFn(namespace, spec, creds, opts...)
	}
	return nil, f.unset("CreateContainerFromSpec")
}

func (f *FakeClient) CreateNamespace(namespace string) error {
	if f.CreateNamespaceFn != nil {
		return f.CreateNamespaceFn(namespace)
	}
	return f.unset("CreateNamespace")
}

func (f *FakeClient) DeleteCgroup(group string, mountpoint string) error {
	if f.DeleteCgroupFn != nil {
		return f.DeleteCgroupFn(group, mountpoint)
	}
	return f.unset("DeleteCgroup")
}

func (f *FakeClient) DeleteContainer(namespace string, id string, opts ctr.ContainerDeleteOptions) error {
	if f.DeleteContainerFn != nil {
		return f.DeleteContainerFn(namespace, id, opts)
	}
	return f.unset("DeleteContainer")
}

func (f *FakeClient) DeleteImage(namespace string, ref string) error {
	if f.DeleteImageFn != nil {
		return f.DeleteImageFn(namespace, ref)
	}
	return f.unset("DeleteImage")
}

func (f *FakeClient) DeleteNamespace(namespace string) error {
	if f.DeleteNamespaceFn != nil {
		return f.DeleteNamespaceFn(namespace)
	}
	return f.unset("DeleteNamespace")
}

func (f *FakeClient) EnableCellAllSubtreeControllers(group string, mountpoint string) ([]string, error) {
	if f.EnableCellAllSubtreeControllersFn != nil {
		return f.EnableCellAllSubtreeControllersFn(group, mountpoint)
	}
	return nil, f.unset("EnableCellAllSubtreeControllers")
}

func (f *FakeClient) EnableCellSubtreeControllers(
	group string,
	mountpoint string,
	controllers []string,
) ([]string, error) {
	if f.EnableCellSubtreeControllersFn != nil {
		return f.EnableCellSubtreeControllersFn(group, mountpoint, controllers)
	}
	return nil, f.unset("EnableCellSubtreeControllers")
}

func (f *FakeClient) EnsureSubtreeControllers(group string, mountpoint string, controllers []string) ([]string, error) {
	if f.EnsureSubtreeControllersFn != nil {
		return f.EnsureSubtreeControllersFn(group, mountpoint, controllers)
	}
	return nil, f.unset("EnsureSubtreeControllers")
}

func (f *FakeClient) ExecTask(
	namespace string,
	containerdID string,
	spec ctr.ExecSpec,
	stdin io.Reader,
	stdout io.Writer,
	stderr io.Writer,
) (ctr.ExecProcess, error) {
	if f.ExecTaskFn != nil {
		return f.ExecTaskFn(namespace, containerdID, spec, stdin, stdout, stderr)
	}
	return nil, f.unset("ExecTask")
}

func (f *FakeClient) ExistsContainer(namespace string, id string) (bool, error) {
	if f.ExistsContainerFn != nil {
		return f.ExistsContainerFn(namespace, id)
	}
	return false, f.unset("ExistsContainer")
}

func (f *FakeClient) ExistsNamespace(namespace string) (bool, error) {
	if f.ExistsNamespaceFn != nil {
		return f.ExistsNamespaceFn(namespace)
	}
	return false, f.unset("ExistsNamespace")
}

func (f *FakeClient) GetCgroupMountpoint() string {
	if f.GetCgroupMountpointFn != nil {
		return f.GetCgroupMountpointFn()
	}
	return ""
}

func (f *FakeClient) GetContainer(namespace string, id string) (containerd.Container, error) {
	if f.GetContainerFn != nil {
		return f.GetContainerFn(namespace, id)
	}
	return nil, f.unset("GetContainer")
}

func (f *FakeClient) GetCurrentCgroupPath() (string, error) {
	if f.GetCurrentCgroupPathFn != nil {
		return f.GetCurrentCgroupPathFn()
	}
	return "", f.unset("GetCurrentCgroupPath")
}

func (f *FakeClient) GetImage(namespace string, ref string) (ctr.ImageInfo, error) {
	if f.GetImageFn != nil {
		return f.GetImageFn(namespace, ref)
	}
	return ctr.ImageInfo{}, f.unset("GetImage")
}

func (f *FakeClient) GetNamespace(namespace string) (string, error) {
	if f.GetNamespaceFn != nil {
		return f.GetNamespaceFn(namespace)
	}
	return "", f.unset("GetNamespace")
}

func (f *FakeClient) ImageChainID(namespace string, ref string) (string, error) {
	if f.ImageChainIDFn != nil {
		return f.ImageChainIDFn(namespace, ref)
	}
	return "", f.unset("ImageChainID")
}

func (f *FakeClient) ImagePullStatus(namespace string, containerID string) (ctr.PullProgress, bool) {
	if f.ImagePullStatusFn != nil {
		return f.ImagePullStatusFn(namespace, containerID)
	}
	return ctr.PullProgress{}, false
}

func (f *FakeClient) ListContainers(namespace string, filters ...string) ([]containerd.Container, error) {
	if f.ListContainersFn != nil {
		return f.ListContainersFn(namespace, filters...)
	}
	return nil, f.unset("ListContainers")
}

func (f *FakeClient) ListImages(namespace string) ([]ctr.ImageInfo, error) {
	if f.ListImagesFn != nil {
		return f.ListImagesFn(namespace)
	}
	return nil, f.unset("ListImages")
}

func (f *FakeClient) ListNamespaces() ([]string, error) {
	if f.ListNamespacesFn != nil {
		return f.ListNamespacesFn()
	}
	return nil, f.unset("ListNamespaces")
}

func (f *FakeClient) LoadCgroup(group string, mountpoint string) (*cgroup2.Manager, error) {
	if f.LoadCgroupFn != nil {
		return f.LoadCgroupFn(group, mountpoint)
	}
	return nil, f.unset("LoadCgroup")
}

func (f *FakeClient) LoadImage(namespace string, reader io.Reader) ([]string, error) {
	if f.LoadImageFn != nil {
		return f.LoadImageFn(namespace, reader)
	}
	return nil, f.unset("LoadImage")
}

func (f *FakeClient) NamespaceStorage(namespace string) (ctr.StorageStats, error) {
	if f.NamespaceStorageFn != nil {
		return f.NamespaceStorageFn(namespace)
	}
	return ctr.StorageStats{}, f.unset("NamespaceStorage")
}

func (f *FakeClient) NewCgroup(spec ctr.CgroupSpec) (*cgroup2.Manager, error) {
	if f.NewCgroupFn != nil {
		return f.NewCgroupFn(spec)
	}
	return nil, f.unset("NewCgroup")
}

func (f *FakeClient) PruneImages(namespace string) (ctr.PruneResult, error) {
	if f.PruneImagesFn != nil {
		return f.PruneImagesFn(namespace)
	}
	return ctr.PruneResult{}, f.unset("PruneImages")
}

func (f *FakeClient) PullImage(namespace string, ref string) error {
	if f.PullImageFn != nil {
		return f.PullImageFn(namespace, ref)
	}
	return f.unset("PullImage")
}

func (f *FakeClient) RelocateProcessesToLeaf(group string, mountpoint string, leaf string) error {
	if f.RelocateProcessesToLeafFn != nil {
		return f.RelocateProcessesToLeafFn(group, mountpoint, leaf)
	}
	return f.unset("RelocateProcessesToLeaf")
}

func (f *FakeClient) StartContainer(
	namespace string,
	spec ctr.ContainerSpec,
	taskSpec ctr.TaskSpec,
) (containerd.Task, error) {
	if f.StartContainerFn != nil {
		return f.StartContainerFn(namespace, spec, taskSpec)
	}
	return nil, f.unset("StartContainer")
}

func (f *FakeClient) StopContainer(
	namespace string,
	id string,
	opts ctr.StopContainerOptions,
) (*containerd.ExitStatus, error) {
	if f.StopContainerFn != nil {
		return f.StopContainerFn(namespace, id, opts)
	}
	return nil, f.unset("StopContainer")
}

func (f *FakeClient) TaskMetrics(namespace string, id string) (*apitypes.Metric, error) {
	if f.TaskMetricsFn != nil {
		return f.TaskMetricsFn(namespace, id)
	}
	return nil, f.unset("TaskMetrics")
}

func (f *FakeClient) TaskStatus(namespace string, id string) (containerd.Status, error) {
	if f.TaskStatusFn != nil {
		return f.TaskStatusFn(namespace, id)
	}
	return containerd.Status{}, f.unset("TaskStatus")
}

// unset is the error of a method whose …Fn field is nil.
func (f *FakeClient) unset(method string) error {
	if f.Lenient {
		return nil
	}
	return fmt.Errorf("%w: %s", ErrUnexpectedCall, method)
}
