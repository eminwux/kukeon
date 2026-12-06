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

package runnertest

import (
	"fmt"

	"github.com/eminwux/kukeon/internal/controller/runner"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
)

// FakeStore is a runner.Store that calls the matching …Fn field for every
// method, the way Fake does for runner.Runner. An unset method returns
// ErrUnexpectedCall, wrapped with the method's name, beside zero values;
// VolumeLoginStatus, which returns no error, returns nil.
type FakeStore struct {
	DeleteBlueprintFn            func(blueprint intmodel.CellBlueprint) error
	DeleteConfigFn               func(config intmodel.CellConfig) error
	DeleteConfigScheduleStatusFn func(config intmodel.CellConfig) error
	DeleteSecretFn               func(secret intmodel.Secret) error
	DeleteSourceFn               func(source intmodel.Source) error
	DeleteTeamFn                 func(team intmodel.Team) error
	DeleteVolumeFn               func(volume intmodel.Volume) error
	GetBlueprintFn               func(blueprint intmodel.CellBlueprint) (intmodel.CellBlueprint, error)
	GetConfigFn                  func(config intmodel.CellConfig) (intmodel.CellConfig, error)
	GetConfigScheduleStatusFn    func(config intmodel.CellConfig) (status intmodel.CellConfigScheduleStatus, found bool, err error)
	GetSecretFn                  func(secret intmodel.Secret) (intmodel.Secret, error)
	GetSourceFn                  func(source intmodel.Source) (intmodel.Source, error)
	GetTeamFn                    func(team intmodel.Team) (intmodel.Team, error)
	GetTeamDefaultsFn            func(defaults intmodel.TeamDefaults) (intmodel.TeamDefaults, error)
	GetVolumeFn                  func(volume intmodel.Volume) (intmodel.Volume, error)
	ListBlueprintsFn             func(realmName string, spaceName string, stackName string) ([]intmodel.CellBlueprint, error)
	ListConfigsFn                func(realmName string, spaceName string, stackName string) ([]intmodel.CellConfig, error)
	ListSecretsFn                func(realmName string, spaceName string, stackName string, cellName string) ([]intmodel.Secret, error)
	ListSourcesFn                func(realmName string) ([]intmodel.Source, error)
	ListTeamsFn                  func(realmName string) ([]intmodel.Team, error)
	ListVolumesFn                func(realmName string, spaceName string, stackName string) ([]intmodel.Volume, error)
	LockTeamsFn                  func() (release func(), err error)
	ReadSecretFn                 func(secret intmodel.Secret) (intmodel.Secret, error)
	VolumeLoginStatusFn          func(volume intmodel.Volume) *intmodel.LoginStatus
	VolumeMountedByLiveCellFn    func(volume intmodel.Volume) (cellRef string, mounted bool, err error)
	WriteBlueprintFn             func(blueprint intmodel.CellBlueprint) (created bool, err error)
	WriteConfigFn                func(config intmodel.CellConfig) (created bool, err error)
	WriteConfigIfAbsentFn        func(config intmodel.CellConfig) error
	WriteConfigScheduleStatusFn  func(config intmodel.CellConfig, status intmodel.CellConfigScheduleStatus) error
	WriteSecretFn                func(secret intmodel.Secret) (created bool, err error)
	WriteSourceFn                func(source intmodel.Source) (created bool, err error)
	WriteTeamFn                  func(team intmodel.Team) (created bool, err error)
	WriteTeamDefaultsFn          func(defaults intmodel.TeamDefaults) (created bool, err error)
	WriteVolumeFn                func(volume intmodel.Volume) (created bool, err error)
}

var _ runner.Store = (*FakeStore)(nil)

func (f *FakeStore) DeleteBlueprint(blueprint intmodel.CellBlueprint) error {
	if f.DeleteBlueprintFn != nil {
		return f.DeleteBlueprintFn(blueprint)
	}
	return f.unset("DeleteBlueprint")
}

func (f *FakeStore) DeleteConfig(config intmodel.CellConfig) error {
	if f.DeleteConfigFn != nil {
		return f.DeleteConfigFn(config)
	}
	return f.unset("DeleteConfig")
}

func (f *FakeStore) DeleteConfigScheduleStatus(config intmodel.CellConfig) error {
	if f.DeleteConfigScheduleStatusFn != nil {
		return f.DeleteConfigScheduleStatusFn(config)
	}
	return f.unset("DeleteConfigScheduleStatus")
}

func (f *FakeStore) DeleteSecret(secret intmodel.Secret) error {
	if f.DeleteSecretFn != nil {
		return f.DeleteSecretFn(secret)
	}
	return f.unset("DeleteSecret")
}

func (f *FakeStore) DeleteSource(source intmodel.Source) error {
	if f.DeleteSourceFn != nil {
		return f.DeleteSourceFn(source)
	}
	return f.unset("DeleteSource")
}

func (f *FakeStore) DeleteTeam(team intmodel.Team) error {
	if f.DeleteTeamFn != nil {
		return f.DeleteTeamFn(team)
	}
	return f.unset("DeleteTeam")
}

func (f *FakeStore) DeleteVolume(volume intmodel.Volume) error {
	if f.DeleteVolumeFn != nil {
		return f.DeleteVolumeFn(volume)
	}
	return f.unset("DeleteVolume")
}

func (f *FakeStore) GetBlueprint(blueprint intmodel.CellBlueprint) (intmodel.CellBlueprint, error) {
	if f.GetBlueprintFn != nil {
		return f.GetBlueprintFn(blueprint)
	}
	return intmodel.CellBlueprint{}, f.unset("GetBlueprint")
}

func (f *FakeStore) GetConfig(config intmodel.CellConfig) (intmodel.CellConfig, error) {
	if f.GetConfigFn != nil {
		return f.GetConfigFn(config)
	}
	return intmodel.CellConfig{}, f.unset("GetConfig")
}

func (f *FakeStore) GetConfigScheduleStatus(
	config intmodel.CellConfig,
) (intmodel.CellConfigScheduleStatus, bool, error) {
	if f.GetConfigScheduleStatusFn != nil {
		return f.GetConfigScheduleStatusFn(config)
	}
	return intmodel.CellConfigScheduleStatus{}, false, f.unset("GetConfigScheduleStatus")
}

func (f *FakeStore) GetSecret(secret intmodel.Secret) (intmodel.Secret, error) {
	if f.GetSecretFn != nil {
		return f.GetSecretFn(secret)
	}
	return intmodel.Secret{}, f.unset("GetSecret")
}

func (f *FakeStore) GetSource(source intmodel.Source) (intmodel.Source, error) {
	if f.GetSourceFn != nil {
		return f.GetSourceFn(source)
	}
	return intmodel.Source{}, f.unset("GetSource")
}

func (f *FakeStore) GetTeam(team intmodel.Team) (intmodel.Team, error) {
	if f.GetTeamFn != nil {
		return f.GetTeamFn(team)
	}
	return intmodel.Team{}, f.unset("GetTeam")
}

func (f *FakeStore) GetTeamDefaults(defaults intmodel.TeamDefaults) (intmodel.TeamDefaults, error) {
	if f.GetTeamDefaultsFn != nil {
		return f.GetTeamDefaultsFn(defaults)
	}
	return intmodel.TeamDefaults{}, f.unset("GetTeamDefaults")
}

func (f *FakeStore) GetVolume(volume intmodel.Volume) (intmodel.Volume, error) {
	if f.GetVolumeFn != nil {
		return f.GetVolumeFn(volume)
	}
	return intmodel.Volume{}, f.unset("GetVolume")
}

func (f *FakeStore) ListBlueprints(
	realmName string,
	spaceName string,
	stackName string,
) ([]intmodel.CellBlueprint, error) {
	if f.ListBlueprintsFn != nil {
		return f.ListBlueprintsFn(realmName, spaceName, stackName)
	}
	return nil, f.unset("ListBlueprints")
}

func (f *FakeStore) ListConfigs(realmName string, spaceName string, stackName string) ([]intmodel.CellConfig, error) {
	if f.ListConfigsFn != nil {
		return f.ListConfigsFn(realmName, spaceName, stackName)
	}
	return nil, f.unset("ListConfigs")
}

func (f *FakeStore) ListSecrets(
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

func (f *FakeStore) ListSources(realmName string) ([]intmodel.Source, error) {
	if f.ListSourcesFn != nil {
		return f.ListSourcesFn(realmName)
	}
	return nil, f.unset("ListSources")
}

func (f *FakeStore) ListTeams(realmName string) ([]intmodel.Team, error) {
	if f.ListTeamsFn != nil {
		return f.ListTeamsFn(realmName)
	}
	return nil, f.unset("ListTeams")
}

func (f *FakeStore) ListVolumes(realmName string, spaceName string, stackName string) ([]intmodel.Volume, error) {
	if f.ListVolumesFn != nil {
		return f.ListVolumesFn(realmName, spaceName, stackName)
	}
	return nil, f.unset("ListVolumes")
}

func (f *FakeStore) LockTeams() (func(), error) {
	if f.LockTeamsFn != nil {
		return f.LockTeamsFn()
	}
	return nil, f.unset("LockTeams")
}

func (f *FakeStore) ReadSecret(secret intmodel.Secret) (intmodel.Secret, error) {
	if f.ReadSecretFn != nil {
		return f.ReadSecretFn(secret)
	}
	return intmodel.Secret{}, f.unset("ReadSecret")
}

func (f *FakeStore) VolumeLoginStatus(volume intmodel.Volume) *intmodel.LoginStatus {
	if f.VolumeLoginStatusFn != nil {
		return f.VolumeLoginStatusFn(volume)
	}
	return nil
}

func (f *FakeStore) VolumeMountedByLiveCell(volume intmodel.Volume) (string, bool, error) {
	if f.VolumeMountedByLiveCellFn != nil {
		return f.VolumeMountedByLiveCellFn(volume)
	}
	return "", false, f.unset("VolumeMountedByLiveCell")
}

func (f *FakeStore) WriteBlueprint(blueprint intmodel.CellBlueprint) (bool, error) {
	if f.WriteBlueprintFn != nil {
		return f.WriteBlueprintFn(blueprint)
	}
	return false, f.unset("WriteBlueprint")
}

func (f *FakeStore) WriteConfig(config intmodel.CellConfig) (bool, error) {
	if f.WriteConfigFn != nil {
		return f.WriteConfigFn(config)
	}
	return false, f.unset("WriteConfig")
}

func (f *FakeStore) WriteConfigIfAbsent(config intmodel.CellConfig) error {
	if f.WriteConfigIfAbsentFn != nil {
		return f.WriteConfigIfAbsentFn(config)
	}
	return f.unset("WriteConfigIfAbsent")
}

func (f *FakeStore) WriteConfigScheduleStatus(
	config intmodel.CellConfig,
	status intmodel.CellConfigScheduleStatus,
) error {
	if f.WriteConfigScheduleStatusFn != nil {
		return f.WriteConfigScheduleStatusFn(config, status)
	}
	return f.unset("WriteConfigScheduleStatus")
}

func (f *FakeStore) WriteSecret(secret intmodel.Secret) (bool, error) {
	if f.WriteSecretFn != nil {
		return f.WriteSecretFn(secret)
	}
	return false, f.unset("WriteSecret")
}

func (f *FakeStore) WriteSource(source intmodel.Source) (bool, error) {
	if f.WriteSourceFn != nil {
		return f.WriteSourceFn(source)
	}
	return false, f.unset("WriteSource")
}

func (f *FakeStore) WriteTeam(team intmodel.Team) (bool, error) {
	if f.WriteTeamFn != nil {
		return f.WriteTeamFn(team)
	}
	return false, f.unset("WriteTeam")
}

func (f *FakeStore) WriteTeamDefaults(defaults intmodel.TeamDefaults) (bool, error) {
	if f.WriteTeamDefaultsFn != nil {
		return f.WriteTeamDefaultsFn(defaults)
	}
	return false, f.unset("WriteTeamDefaults")
}

func (f *FakeStore) WriteVolume(volume intmodel.Volume) (bool, error) {
	if f.WriteVolumeFn != nil {
		return f.WriteVolumeFn(volume)
	}
	return false, f.unset("WriteVolume")
}

// unset is the error of a method whose …Fn field is nil.
func (f *FakeStore) unset(method string) error {
	return fmt.Errorf("%w: %s", ErrUnexpectedCall, method)
}
