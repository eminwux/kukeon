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

package kukeonv1

import (
	"context"
	"errors"
	"net"

	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// ErrUnexpectedCall is returned by FakeClient methods that have not been
// overridden by the test. Tests that want to assert "this method was not
// called" can match on errors.Is(err, ErrUnexpectedCall).
var ErrUnexpectedCall = errors.New("unexpected kukeonv1 client call")

// FakeClient is a Client with every method returning ErrUnexpectedCall.
// Embed it into a per-test fake and override only the methods under test.
// Close() is a no-op so deferred client.Close() calls never fail.
type FakeClient struct{}

var _ Client = (*FakeClient)(nil)

func (FakeClient) Close() error { return nil }

func (FakeClient) CreateRealm(context.Context, v1beta1.RealmDoc) (CreateRealmResult, error) {
	return CreateRealmResult{}, ErrUnexpectedCall
}

func (FakeClient) CreateSpace(context.Context, v1beta1.SpaceDoc) (CreateSpaceResult, error) {
	return CreateSpaceResult{}, ErrUnexpectedCall
}

func (FakeClient) CreateStack(context.Context, v1beta1.StackDoc) (CreateStackResult, error) {
	return CreateStackResult{}, ErrUnexpectedCall
}

func (FakeClient) CreateCell(context.Context, v1beta1.CellDoc) (CreateCellResult, error) {
	return CreateCellResult{}, ErrUnexpectedCall
}

func (FakeClient) MaterializeCell(context.Context, v1beta1.CellDoc) (CreateCellResult, error) {
	return CreateCellResult{}, ErrUnexpectedCall
}

func (FakeClient) PreviewCellFromConfig(context.Context, CellFromConfigRequest) (PreviewCellFromConfigResult, error) {
	return PreviewCellFromConfigResult{}, ErrUnexpectedCall
}

func (FakeClient) CreateCellFromConfig(context.Context, CellFromConfigRequest) (CreateCellFromConfigResult, error) {
	return CreateCellFromConfigResult{}, ErrUnexpectedCall
}

func (FakeClient) DiffCellFromConfig(context.Context, v1beta1.CellDoc) (DiffCellFromConfigResult, error) {
	return DiffCellFromConfigResult{}, ErrUnexpectedCall
}

func (FakeClient) CreateConfig(context.Context, v1beta1.CellConfigDoc) (CreateConfigResult, error) {
	return CreateConfigResult{}, ErrUnexpectedCall
}

func (FakeClient) CreateSecret(context.Context, v1beta1.SecretDoc) (CreateSecretResult, error) {
	return CreateSecretResult{}, ErrUnexpectedCall
}

func (FakeClient) CreateVolume(context.Context, v1beta1.VolumeDoc) (CreateVolumeResult, error) {
	return CreateVolumeResult{}, ErrUnexpectedCall
}

func (FakeClient) GetRealm(context.Context, v1beta1.RealmDoc) (GetRealmResult, error) {
	return GetRealmResult{}, ErrUnexpectedCall
}

func (FakeClient) GetSpace(context.Context, v1beta1.SpaceDoc) (GetSpaceResult, error) {
	return GetSpaceResult{}, ErrUnexpectedCall
}

func (FakeClient) GetStack(context.Context, v1beta1.StackDoc) (GetStackResult, error) {
	return GetStackResult{}, ErrUnexpectedCall
}

func (FakeClient) GetCell(context.Context, v1beta1.CellDoc) (GetCellResult, error) {
	return GetCellResult{}, ErrUnexpectedCall
}

func (FakeClient) GetContainer(context.Context, v1beta1.ContainerDoc) (GetContainerResult, error) {
	return GetContainerResult{}, ErrUnexpectedCall
}

func (FakeClient) GetSecret(context.Context, v1beta1.SecretDoc) (GetSecretResult, error) {
	return GetSecretResult{}, ErrUnexpectedCall
}

func (FakeClient) ReadSecret(context.Context, v1beta1.SecretDoc) (GetSecretResult, error) {
	return GetSecretResult{}, ErrUnexpectedCall
}

func (FakeClient) GetBlueprint(context.Context, v1beta1.CellBlueprintDoc) (GetBlueprintResult, error) {
	return GetBlueprintResult{}, ErrUnexpectedCall
}

func (FakeClient) GetVolume(context.Context, v1beta1.VolumeDoc) (GetVolumeResult, error) {
	return GetVolumeResult{}, ErrUnexpectedCall
}

func (FakeClient) GetCgroupDetail(context.Context, CgroupScope) (GetCgroupDetailResult, error) {
	return GetCgroupDetailResult{}, ErrUnexpectedCall
}

func (FakeClient) GetUsageSummary(context.Context) (GetUsageSummaryResult, error) {
	return GetUsageSummaryResult{}, ErrUnexpectedCall
}

func (FakeClient) GetNetworkDetail(context.Context, NetworkScope) (GetNetworkDetailResult, error) {
	return GetNetworkDetailResult{}, ErrUnexpectedCall
}

func (FakeClient) ListImages(context.Context, string) (ListImagesResult, error) {
	return ListImagesResult{}, ErrUnexpectedCall
}

func (FakeClient) GetImage(context.Context, string, string) (GetImageResult, error) {
	return GetImageResult{}, ErrUnexpectedCall
}

func (FakeClient) GetConfig(context.Context, v1beta1.CellConfigDoc) (GetConfigResult, error) {
	return GetConfigResult{}, ErrUnexpectedCall
}

func (FakeClient) ListRealms(context.Context) ([]v1beta1.RealmDoc, error) {
	return nil, ErrUnexpectedCall
}

func (FakeClient) ListSpaces(context.Context, string) ([]v1beta1.SpaceDoc, error) {
	return nil, ErrUnexpectedCall
}

func (FakeClient) ListStacks(context.Context, string, string) ([]v1beta1.StackDoc, error) {
	return nil, ErrUnexpectedCall
}

func (FakeClient) ListCells(context.Context, string, string, string) ([]v1beta1.CellDoc, error) {
	return nil, ErrUnexpectedCall
}

func (FakeClient) ListContainers(context.Context, string, string, string, string) ([]v1beta1.ContainerSpec, error) {
	return nil, ErrUnexpectedCall
}

func (FakeClient) ListSecrets(context.Context, string, string, string, string) ([]v1beta1.SecretDoc, error) {
	return nil, ErrUnexpectedCall
}

func (FakeClient) ListBlueprints(context.Context, string, string, string) ([]v1beta1.CellBlueprintDoc, error) {
	return nil, ErrUnexpectedCall
}

func (FakeClient) ListVolumes(context.Context, string, string, string) ([]v1beta1.VolumeDoc, error) {
	return nil, ErrUnexpectedCall
}

func (FakeClient) ListConfigs(context.Context, string, string, string) ([]v1beta1.CellConfigDoc, error) {
	return nil, ErrUnexpectedCall
}

func (FakeClient) StartCell(context.Context, v1beta1.CellDoc) (StartCellResult, error) {
	return StartCellResult{}, ErrUnexpectedCall
}

func (FakeClient) AttachContainer(context.Context, v1beta1.ContainerDoc) (AttachContainerResult, error) {
	return AttachContainerResult{}, ErrUnexpectedCall
}

func (FakeClient) ConnectContainerTerminal(context.Context, v1beta1.ContainerDoc) (*net.UnixConn, error) {
	return nil, ErrUnexpectedCall
}

func (FakeClient) ExecContainer(context.Context, v1beta1.ContainerDoc, ExecRequest) (*net.UnixConn, error) {
	return nil, ErrUnexpectedCall
}

func (FakeClient) ReadDaemonLogs(context.Context, DaemonLogRequest) (DaemonLogResult, error) {
	return DaemonLogResult{}, ErrUnexpectedCall
}

func (FakeClient) ReadHealthDigest(context.Context, HealthDigestRequest) (HealthDigest, error) {
	return HealthDigest{}, ErrUnexpectedCall
}

func (FakeClient) SubmitHealthReport(context.Context, HealthReport) (HealthReport, error) {
	return HealthReport{}, ErrUnexpectedCall
}

func (FakeClient) ListHealthReports(context.Context) ([]HealthReportSummary, error) {
	return nil, ErrUnexpectedCall
}

func (FakeClient) ReadHealthReport(context.Context, string) (HealthReport, error) {
	return HealthReport{}, ErrUnexpectedCall
}

func (FakeClient) DeleteHealthReport(context.Context, string) error {
	return ErrUnexpectedCall
}

func (FakeClient) LogContainer(context.Context, v1beta1.ContainerDoc) (LogContainerResult, error) {
	return LogContainerResult{}, ErrUnexpectedCall
}

func (FakeClient) ReadContainerLog(
	context.Context, v1beta1.ContainerDoc, ContainerLogRequest,
) (ContainerLogResult, error) {
	return ContainerLogResult{}, ErrUnexpectedCall
}

func (FakeClient) ListContainerRecording(context.Context, v1beta1.ContainerDoc) (ContainerRecording, error) {
	return ContainerRecording{}, ErrUnexpectedCall
}

func (FakeClient) ReadContainerRecordingSegment(
	context.Context, v1beta1.ContainerDoc, RecordingSegmentRequest,
) (RecordingSegmentResult, error) {
	return RecordingSegmentResult{}, ErrUnexpectedCall
}

func (FakeClient) StopCell(context.Context, v1beta1.CellDoc) (StopCellResult, error) {
	return StopCellResult{}, ErrUnexpectedCall
}

func (FakeClient) KillCell(context.Context, v1beta1.CellDoc) (KillCellResult, error) {
	return KillCellResult{}, ErrUnexpectedCall
}

func (FakeClient) DeleteRealm(context.Context, v1beta1.RealmDoc, bool, bool) (DeleteRealmResult, error) {
	return DeleteRealmResult{}, ErrUnexpectedCall
}

func (FakeClient) DeleteSpace(context.Context, v1beta1.SpaceDoc, bool, bool) (DeleteSpaceResult, error) {
	return DeleteSpaceResult{}, ErrUnexpectedCall
}

func (FakeClient) DeleteStack(context.Context, v1beta1.StackDoc, bool, bool) (DeleteStackResult, error) {
	return DeleteStackResult{}, ErrUnexpectedCall
}

func (FakeClient) DeleteCell(context.Context, v1beta1.CellDoc) (DeleteCellResult, error) {
	return DeleteCellResult{}, ErrUnexpectedCall
}

func (FakeClient) DeleteSecret(context.Context, v1beta1.SecretDoc) (DeleteSecretResult, error) {
	return DeleteSecretResult{}, ErrUnexpectedCall
}

func (FakeClient) DeleteBlueprint(context.Context, v1beta1.CellBlueprintDoc) (DeleteBlueprintResult, error) {
	return DeleteBlueprintResult{}, ErrUnexpectedCall
}

func (FakeClient) DeleteVolume(context.Context, v1beta1.VolumeDoc) (DeleteVolumeResult, error) {
	return DeleteVolumeResult{}, ErrUnexpectedCall
}

func (FakeClient) DeleteConfig(context.Context, v1beta1.CellConfigDoc) (DeleteConfigResult, error) {
	return DeleteConfigResult{}, ErrUnexpectedCall
}

func (FakeClient) GetTeam(context.Context, TeamRef) (GetTeamResult, error) {
	return GetTeamResult{}, ErrUnexpectedCall
}

func (FakeClient) ListTeams(context.Context, string) ([]GetTeamResult, error) {
	return nil, ErrUnexpectedCall
}

func (FakeClient) DeleteTeam(context.Context, TeamRef) (DeleteTeamResult, error) {
	return DeleteTeamResult{}, ErrUnexpectedCall
}

func (FakeClient) SetDisplayName(context.Context, SetDisplayNameRequest) (SetDisplayNameResult, error) {
	return SetDisplayNameResult{}, ErrUnexpectedCall
}

func (FakeClient) SetSyncHold(context.Context, SetSyncHoldRequest) (SetSyncHoldResult, error) {
	return SetSyncHoldResult{}, ErrUnexpectedCall
}

func (FakeClient) GetTeamDefaults(context.Context, string) (GetTeamDefaultsResult, error) {
	return GetTeamDefaultsResult{}, ErrUnexpectedCall
}

func (FakeClient) GetSource(context.Context, SourceRef) (GetSourceResult, error) {
	return GetSourceResult{}, ErrUnexpectedCall
}

func (FakeClient) ListSources(context.Context, string) ([]GetSourceResult, error) {
	return nil, ErrUnexpectedCall
}

func (FakeClient) DeleteSource(context.Context, SourceRef) (DeleteSourceResult, error) {
	return DeleteSourceResult{}, ErrUnexpectedCall
}

func (FakeClient) StageGitFetch(context.Context, GitFetchRequest) (StageGitFetchResult, error) {
	return StageGitFetchResult{}, ErrUnexpectedCall
}

func (FakeClient) ReleaseGitFetch(context.Context, string) error {
	return ErrUnexpectedCall
}

func (FakeClient) PurgeRealm(context.Context, v1beta1.RealmDoc, bool, bool) (PurgeRealmResult, error) {
	return PurgeRealmResult{}, ErrUnexpectedCall
}

func (FakeClient) PurgeSpace(context.Context, v1beta1.SpaceDoc, bool, bool) (PurgeSpaceResult, error) {
	return PurgeSpaceResult{}, ErrUnexpectedCall
}

func (FakeClient) PurgeStack(context.Context, v1beta1.StackDoc, bool, bool) (PurgeStackResult, error) {
	return PurgeStackResult{}, ErrUnexpectedCall
}

func (FakeClient) PurgeCell(context.Context, v1beta1.CellDoc, bool, bool) (PurgeCellResult, error) {
	return PurgeCellResult{}, ErrUnexpectedCall
}

func (FakeClient) RefreshAll(context.Context) (RefreshAllResult, error) {
	return RefreshAllResult{}, ErrUnexpectedCall
}

func (FakeClient) ApplyDocuments(context.Context, []byte) (ApplyDocumentsResult, error) {
	return ApplyDocumentsResult{}, ErrUnexpectedCall
}

func (FakeClient) ApplyDocumentsForTeam(
	context.Context, []byte, string,
) (ApplyDocumentsResult, error) {
	return ApplyDocumentsResult{}, ErrUnexpectedCall
}

func (FakeClient) ApplyTeam(context.Context, ApplyTeamRequest) (ApplyDocumentsResult, error) {
	return ApplyDocumentsResult{}, ErrUnexpectedCall
}

func (FakeClient) ApplyHarnesses(context.Context, ApplyHarnessesRequest) (ApplyDocumentsResult, error) {
	return ApplyDocumentsResult{}, ErrUnexpectedCall
}

func (FakeClient) DeleteDocuments(context.Context, []byte, bool, bool) (DeleteDocumentsResult, error) {
	return DeleteDocumentsResult{}, ErrUnexpectedCall
}

func (FakeClient) Ping(context.Context) error {
	return ErrUnexpectedCall
}

func (FakeClient) SameHost(context.Context) (bool, error) {
	return false, ErrUnexpectedCall
}

func (FakeClient) PingVersion(context.Context) (string, error) {
	return "", ErrUnexpectedCall
}
