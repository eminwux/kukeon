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

package daemon

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/util/buildinfo"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
)

// KukeonV1Service implements the net/rpc server methods for the KukeonV1
// service. Each method always returns nil to net/rpc and carries structured
// errors inside the Reply envelope so errdefs sentinels survive the wire.
type KukeonV1Service struct {
	ctx    context.Context
	logger *slog.Logger
	core   kukeonv1.Client
	// hostCheckDir is the directory of the daemon's socket, where the
	// same-host check writes its challenges (issue #1877). Empty disables
	// the check.
	hostCheckDir string
}

// NewKukeonV1Service constructs a service bound to the given kukeon Client.
// The service borrows the client; the caller owns its lifecycle.
func NewKukeonV1Service(
	ctx context.Context,
	logger *slog.Logger,
	core kukeonv1.Client,
) *KukeonV1Service {
	return &KukeonV1Service{
		ctx:    ctx,
		logger: logger,
		core:   core,
	}
}

// CreateRealm is the net/rpc method for KukeonV1.CreateRealm.
func (s *KukeonV1Service) CreateRealm(args *kukeonv1.CreateRealmArgs, reply *kukeonv1.CreateRealmReply) error {
	return serve(s, "CreateRealm", reply, s.core.CreateRealm, args.Doc)
}

// CreateSpace is the net/rpc method for KukeonV1.CreateSpace.
func (s *KukeonV1Service) CreateSpace(args *kukeonv1.CreateSpaceArgs, reply *kukeonv1.CreateSpaceReply) error {
	return serve(s, "CreateSpace", reply, s.core.CreateSpace, args.Doc)
}

// CreateStack is the net/rpc method for KukeonV1.CreateStack.
func (s *KukeonV1Service) CreateStack(args *kukeonv1.CreateStackArgs, reply *kukeonv1.CreateStackReply) error {
	return serve(s, "CreateStack", reply, s.core.CreateStack, args.Doc)
}

// CreateCell is the net/rpc method for KukeonV1.CreateCell. net/rpc requires
// exported pointer-to-struct args and reply plus a single error return.
//
// Cells created with Spec.AutoDelete=true (`kuke run --rm`) are not
// followed by a per-cell watcher goroutine — the daemon's reconcile loop
// observes the root task exit on a subsequent tick and runs the
// kill+delete sequence. That makes AutoDelete cleanup restart-resilient:
// a cell whose Spec.AutoDelete=true survives a daemon restart still gets
// cleaned up after the daemon is back, without per-cell startup wiring.
func (s *KukeonV1Service) CreateCell(args *kukeonv1.CreateCellArgs, reply *kukeonv1.CreateCellReply) error {
	return serve(s, "CreateCell", reply, s.core.CreateCell, args.Doc)
}

// MaterializeCell is the net/rpc method for KukeonV1.MaterializeCell (#818).
// Mirrors CreateCell, but the daemon-side controller skips the StartCell
// step so the resulting cell is left in a stopped state — the substrate for
// `kuke create cell --from-blueprint` / `--from-config` scaffolding.
func (s *KukeonV1Service) MaterializeCell(
	args *kukeonv1.MaterializeCellArgs, reply *kukeonv1.MaterializeCellReply,
) error {
	return serve(s, "MaterializeCell", reply, s.core.MaterializeCell, args.Doc)
}

// PreviewCellFromConfig is the net/rpc method for
// KukeonV1.PreviewCellFromConfig (#1418).
func (s *KukeonV1Service) PreviewCellFromConfig(
	args *kukeonv1.PreviewCellFromConfigArgs, reply *kukeonv1.PreviewCellFromConfigReply,
) error {
	return serve(s, "PreviewCellFromConfig", reply, s.core.PreviewCellFromConfig, args.Request)
}

// DiffCellFromConfig is the net/rpc method for KukeonV1.DiffCellFromConfig
// (#1768).
func (s *KukeonV1Service) DiffCellFromConfig(
	args *kukeonv1.DiffCellFromConfigArgs, reply *kukeonv1.DiffCellFromConfigReply,
) error {
	return serve(s, "DiffCellFromConfig", reply, s.core.DiffCellFromConfig, args.Doc)
}

// CreateCellFromConfig is the net/rpc method for
// KukeonV1.CreateCellFromConfig (#1418).
func (s *KukeonV1Service) CreateCellFromConfig(
	args *kukeonv1.CreateCellFromConfigArgs, reply *kukeonv1.CreateCellFromConfigReply,
) error {
	var err error
	reply.Result, err = s.core.CreateCellFromConfig(s.ctx, args.Request)
	reply.Err = kukeonv1.ToAPIError(err)
	if err != nil {
		// A refused create is logged at warn with the cell and the Config, so
		// a team apply whose declared cells all fail leaves a trace in the
		// daemon log (issue #1897).
		cfg := args.Request.Config
		s.logger.WarnContext(s.ctx, "CreateCellFromConfig refused",
			"cell", args.Request.Name, "config", cfg.Name, "realm", cfg.Realm, "space", cfg.Space,
			"stack", cfg.Stack, "error", err)
	}
	return nil
}

// ---- Get ----

func (s *KukeonV1Service) GetRealm(args *kukeonv1.GetRealmArgs, reply *kukeonv1.GetRealmReply) error {
	return serve(s, "GetRealm", reply, s.core.GetRealm, args.Doc)
}

func (s *KukeonV1Service) GetSpace(args *kukeonv1.GetSpaceArgs, reply *kukeonv1.GetSpaceReply) error {
	return serve(s, "GetSpace", reply, s.core.GetSpace, args.Doc)
}

func (s *KukeonV1Service) GetStack(args *kukeonv1.GetStackArgs, reply *kukeonv1.GetStackReply) error {
	return serve(s, "GetStack", reply, s.core.GetStack, args.Doc)
}

func (s *KukeonV1Service) GetCell(args *kukeonv1.GetCellArgs, reply *kukeonv1.GetCellReply) error {
	return serve(s, "GetCell", reply, s.core.GetCell, args.Doc)
}

func (s *KukeonV1Service) GetContainer(args *kukeonv1.GetContainerArgs, reply *kukeonv1.GetContainerReply) error {
	return serve(s, "GetContainer", reply, s.core.GetContainer, args.Doc)
}

func (s *KukeonV1Service) GetSecret(args *kukeonv1.GetSecretArgs, reply *kukeonv1.GetSecretReply) error {
	return serve(s, "GetSecret", reply, s.core.GetSecret, args.Doc)
}

func (s *KukeonV1Service) ReadSecret(args *kukeonv1.ReadSecretArgs, reply *kukeonv1.ReadSecretReply) error {
	return serve(s, "ReadSecret", reply, s.core.ReadSecret, args.Doc)
}

func (s *KukeonV1Service) GetBlueprint(args *kukeonv1.GetBlueprintArgs, reply *kukeonv1.GetBlueprintReply) error {
	return serve(s, "GetBlueprint", reply, s.core.GetBlueprint, args.Doc)
}

func (s *KukeonV1Service) GetVolume(args *kukeonv1.GetVolumeArgs, reply *kukeonv1.GetVolumeReply) error {
	return serve(s, "GetVolume", reply, s.core.GetVolume, args.Doc)
}

func (s *KukeonV1Service) GetCgroupDetail(
	args *kukeonv1.GetCgroupDetailArgs, reply *kukeonv1.GetCgroupDetailReply,
) error {
	return serve(s, "GetCgroupDetail", reply, s.core.GetCgroupDetail, args.Scope)
}

// GetUsageSummary is the net/rpc method for KukeonV1.GetUsageSummary (#2022).
func (s *KukeonV1Service) GetUsageSummary(
	_ *kukeonv1.GetUsageSummaryArgs, reply *kukeonv1.GetUsageSummaryReply,
) error {
	return serve0(s, "GetUsageSummary", reply, s.core.GetUsageSummary)
}

func (s *KukeonV1Service) GetNetworkDetail(
	args *kukeonv1.GetNetworkDetailArgs, reply *kukeonv1.GetNetworkDetailReply,
) error {
	return serve(s, "GetNetworkDetail", reply, s.core.GetNetworkDetail, args.Scope)
}

func (s *KukeonV1Service) GetConfig(args *kukeonv1.GetConfigArgs, reply *kukeonv1.GetConfigReply) error {
	return serve(s, "GetConfig", reply, s.core.GetConfig, args.Doc)
}

func (s *KukeonV1Service) CreateConfig(args *kukeonv1.CreateConfigArgs, reply *kukeonv1.CreateConfigReply) error {
	return serve(s, "CreateConfig", reply, s.core.CreateConfig, args.Doc)
}

func (s *KukeonV1Service) CreateSecret(args *kukeonv1.CreateSecretArgs, reply *kukeonv1.CreateSecretReply) error {
	return serve(s, "CreateSecret", reply, s.core.CreateSecret, args.Doc)
}

func (s *KukeonV1Service) CreateVolume(args *kukeonv1.CreateVolumeArgs, reply *kukeonv1.CreateVolumeReply) error {
	return serve(s, "CreateVolume", reply, s.core.CreateVolume, args.Doc)
}

// ---- List ----

func (s *KukeonV1Service) ListRealms(_ *kukeonv1.ListRealmsArgs, reply *kukeonv1.ListRealmsReply) error {
	reply.Realms, reply.Err = apiResult(s.core.ListRealms(s.ctx))
	return nil
}

func (s *KukeonV1Service) ListSpaces(args *kukeonv1.ListSpacesArgs, reply *kukeonv1.ListSpacesReply) error {
	reply.Spaces, reply.Err = apiResult(s.core.ListSpaces(s.ctx, args.RealmName))
	return nil
}

func (s *KukeonV1Service) ListStacks(args *kukeonv1.ListStacksArgs, reply *kukeonv1.ListStacksReply) error {
	reply.Stacks, reply.Err = apiResult(s.core.ListStacks(s.ctx, args.RealmName, args.SpaceName))
	return nil
}

func (s *KukeonV1Service) ListCells(args *kukeonv1.ListCellsArgs, reply *kukeonv1.ListCellsReply) error {
	reply.Cells, reply.Err = apiResult(s.core.ListCells(s.ctx, args.RealmName, args.SpaceName, args.StackName))
	return nil
}

func (s *KukeonV1Service) ListContainers(args *kukeonv1.ListContainersArgs, reply *kukeonv1.ListContainersReply) error {
	reply.Containers, reply.Err = apiResult(
		s.core.ListContainers(s.ctx, args.RealmName, args.SpaceName, args.StackName, args.CellName),
	)
	return nil
}

func (s *KukeonV1Service) ListSecrets(args *kukeonv1.ListSecretsArgs, reply *kukeonv1.ListSecretsReply) error {
	reply.Secrets, reply.Err = apiResult(
		s.core.ListSecrets(s.ctx, args.RealmName, args.SpaceName, args.StackName, args.CellName),
	)
	return nil
}

func (s *KukeonV1Service) ListBlueprints(args *kukeonv1.ListBlueprintsArgs, reply *kukeonv1.ListBlueprintsReply) error {
	reply.Blueprints, reply.Err = apiResult(
		s.core.ListBlueprints(s.ctx, args.RealmName, args.SpaceName, args.StackName),
	)
	return nil
}

func (s *KukeonV1Service) ListVolumes(args *kukeonv1.ListVolumesArgs, reply *kukeonv1.ListVolumesReply) error {
	reply.Volumes, reply.Err = apiResult(s.core.ListVolumes(s.ctx, args.RealmName, args.SpaceName, args.StackName))
	return nil
}

func (s *KukeonV1Service) ListConfigs(args *kukeonv1.ListConfigsArgs, reply *kukeonv1.ListConfigsReply) error {
	reply.Configs, reply.Err = apiResult(s.core.ListConfigs(s.ctx, args.RealmName, args.SpaceName, args.StackName))
	return nil
}

// ---- Lifecycle ----

func (s *KukeonV1Service) StartCell(args *kukeonv1.StartCellArgs, reply *kukeonv1.StartCellReply) error {
	return serve(s, "StartCell", reply, s.core.StartCell, args.Doc)
}

// AttachContainer is the placeholder endpoint shipped in #57. It enforces
// the Attachable gate at the API boundary; the full client lands in #66.
func (s *KukeonV1Service) AttachContainer(
	args *kukeonv1.AttachContainerArgs, reply *kukeonv1.AttachContainerReply,
) error {
	return serve(s, "AttachContainer", reply, s.core.AttachContainer, args.Doc)
}

// ConnectContainerTerminal applies AttachContainer's gates, dials the
// container's sbsh control socket, and hands the connected socket to the
// caller: reply.Conn is sent as SCM_RIGHTS by the server codec
// (kukeonv1.NewServerCodec), which closes the daemon's copy once the reply
// is written. Terminal bytes never traverse kukeond.
func (s *KukeonV1Service) ConnectContainerTerminal(
	args *kukeonv1.ConnectContainerTerminalArgs, reply *kukeonv1.ConnectContainerTerminalReply,
) error {
	conn, err := s.core.ConnectContainerTerminal(s.ctx, args.Doc)
	if err != nil {
		reply.Err = kukeonv1.ToAPIError(err)
		s.logger.DebugContext(s.ctx, "ConnectContainerTerminal returned error", "error", err)
		return nil
	}
	reply.Conn = conn
	return nil
}

// ExecContainer starts a process in the target container through the
// in-process client and hands the caller its end of the session's socket
// pair: reply.Conn is sent as SCM_RIGHTS by the server codec, which closes
// the daemon's copy of that end once the reply is written (issue #1432).
// The session runs on s.ctx, so it outlives this call. The caller uid the
// codec read from the socket is only recorded in the audit log: a
// connection whose peer is unknown is not refused (unlike StageGitFetch).
func (s *KukeonV1Service) ExecContainer(args *kukeonv1.ExecContainerArgs, reply *kukeonv1.ExecContainerReply) error {
	ctx := s.ctx
	if args.PeerUID != nil {
		ctx = kukeonv1.WithPeerUID(ctx, *args.PeerUID)
	}
	conn, err := s.core.ExecContainer(ctx, args.Doc, args.Request)
	if err != nil {
		reply.Err = kukeonv1.ToAPIError(err)
		s.logger.DebugContext(s.ctx, "ExecContainer returned error", "error", err)
		return nil
	}
	reply.Conn = conn
	return nil
}

// LogContainer returns the host path of the per-container output stream
// (sbsh capture or runtime-shim log). Bytes never traverse this RPC; a
// caller that cannot open the host path reads through ReadContainerLog.
func (s *KukeonV1Service) LogContainer(args *kukeonv1.LogContainerArgs, reply *kukeonv1.LogContainerReply) error {
	return serve(s, "LogContainer", reply, s.core.LogContainer, args.Doc)
}

// ReadContainerLog returns a bounded chunk of a container's output stream
// (issue #1537), so `kuke log` works from a cell that mounts only the
// kukeond socket. Socket access is the only gate, as for LogContainer.
func (s *KukeonV1Service) ReadContainerLog(
	args *kukeonv1.ReadContainerLogArgs, reply *kukeonv1.ReadContainerLogReply,
) error {
	return serve2(s, "ReadContainerLog", reply, s.core.ReadContainerLog, args.Doc, args.Request)
}

// ListContainerRecording lists the retained segments of a container's
// terminal recording (issue #1783), so the web UI's Replay view can read a
// stopped cell's whole recording, which no sbsh process is left to serve.
func (s *KukeonV1Service) ListContainerRecording(
	args *kukeonv1.ListContainerRecordingArgs, reply *kukeonv1.ListContainerRecordingReply,
) error {
	return serve(s, "ListContainerRecording", reply, s.core.ListContainerRecording, args.Doc)
}

// ReadContainerRecordingSegment returns one bounded chunk of a recording
// segment's stored bytes (issue #1783). Socket access is the only gate, as
// for ReadContainerLog.
func (s *KukeonV1Service) ReadContainerRecordingSegment(
	args *kukeonv1.ReadContainerRecordingSegmentArgs, reply *kukeonv1.ReadContainerRecordingSegmentReply,
) error {
	return serve2(s, "ReadContainerRecordingSegment", reply, s.core.ReadContainerRecordingSegment, args.Doc,
		args.Request)
}

// ReadHealthDigest evaluates kukeond's health in the daemon (issue #1509).
func (s *KukeonV1Service) ReadHealthDigest(
	args *kukeonv1.ReadHealthDigestArgs, reply *kukeonv1.ReadHealthDigestReply,
) error {
	return serve(s, "ReadHealthDigest", reply, s.core.ReadHealthDigest, args.Request)
}

// SubmitHealthReport stores a triaged health report (issue #1509).
func (s *KukeonV1Service) SubmitHealthReport(
	args *kukeonv1.SubmitHealthReportArgs, reply *kukeonv1.SubmitHealthReportReply,
) error {
	return serve(s, "SubmitHealthReport", reply, s.core.SubmitHealthReport, args.Report)
}

// ListHealthReports lists the stored health reports (issue #1509).
func (s *KukeonV1Service) ListHealthReports(
	_ *kukeonv1.ListHealthReportsArgs, reply *kukeonv1.ListHealthReportsReply,
) error {
	return serve0(s, "ListHealthReports", reply, s.core.ListHealthReports)
}

// ReadHealthReport returns one stored health report (issue #1509).
func (s *KukeonV1Service) ReadHealthReport(
	args *kukeonv1.ReadHealthReportArgs, reply *kukeonv1.ReadHealthReportReply,
) error {
	return serve(s, "ReadHealthReport", reply, s.core.ReadHealthReport, args.ID)
}

// DeleteHealthReport deletes one stored health report (issue #1619).
func (s *KukeonV1Service) DeleteHealthReport(
	args *kukeonv1.DeleteHealthReportArgs, reply *kukeonv1.DeleteHealthReportReply,
) error {
	reply.Err = s.apiError("DeleteHealthReport", s.core.DeleteHealthReport(s.ctx, args.Name))
	return nil
}

// ReadDaemonLogs returns a bounded chunk of kukeond's own log stream
// (issue #1386, step 7). Socket access is the only gate, matching every
// other read RPC on this service.
func (s *KukeonV1Service) ReadDaemonLogs(args *kukeonv1.ReadDaemonLogsArgs, reply *kukeonv1.ReadDaemonLogsReply) error {
	return serve(s, "ReadDaemonLogs", reply, s.core.ReadDaemonLogs, args.Request)
}

func (s *KukeonV1Service) StopCell(args *kukeonv1.StopCellArgs, reply *kukeonv1.StopCellReply) error {
	reply.Result, reply.Err = apiResult(s.core.StopCell(kukeonv1.WithStopNotice(s.ctx, args.Notice), args.Doc))
	return nil
}

func (s *KukeonV1Service) KillCell(args *kukeonv1.KillCellArgs, reply *kukeonv1.KillCellReply) error {
	return serve(s, "KillCell", reply, s.core.KillCell, args.Doc)
}

// ---- Delete ----

func (s *KukeonV1Service) DeleteRealm(args *kukeonv1.DeleteRealmArgs, reply *kukeonv1.DeleteRealmReply) error {
	reply.Result, reply.Err = apiResult(s.core.DeleteRealm(s.ctx, args.Doc, args.Force, args.Cascade))
	return nil
}

func (s *KukeonV1Service) DeleteSpace(args *kukeonv1.DeleteSpaceArgs, reply *kukeonv1.DeleteSpaceReply) error {
	reply.Result, reply.Err = apiResult(s.core.DeleteSpace(s.ctx, args.Doc, args.Force, args.Cascade))
	return nil
}

func (s *KukeonV1Service) DeleteStack(args *kukeonv1.DeleteStackArgs, reply *kukeonv1.DeleteStackReply) error {
	reply.Result, reply.Err = apiResult(s.core.DeleteStack(s.ctx, args.Doc, args.Force, args.Cascade))
	return nil
}

func (s *KukeonV1Service) DeleteCell(args *kukeonv1.DeleteCellArgs, reply *kukeonv1.DeleteCellReply) error {
	return serve(s, "DeleteCell", reply, s.core.DeleteCell, args.Doc)
}

func (s *KukeonV1Service) DeleteSecret(args *kukeonv1.DeleteSecretArgs, reply *kukeonv1.DeleteSecretReply) error {
	return serve(s, "DeleteSecret", reply, s.core.DeleteSecret, args.Doc)
}

func (s *KukeonV1Service) DeleteBlueprint(
	args *kukeonv1.DeleteBlueprintArgs, reply *kukeonv1.DeleteBlueprintReply,
) error {
	return serve(s, "DeleteBlueprint", reply, s.core.DeleteBlueprint, args.Doc)
}

func (s *KukeonV1Service) DeleteVolume(args *kukeonv1.DeleteVolumeArgs, reply *kukeonv1.DeleteVolumeReply) error {
	return serve(s, "DeleteVolume", reply, s.core.DeleteVolume, args.Doc)
}

func (s *KukeonV1Service) DeleteConfig(args *kukeonv1.DeleteConfigArgs, reply *kukeonv1.DeleteConfigReply) error {
	return serve(s, "DeleteConfig", reply, s.core.DeleteConfig, args.Doc)
}

// ---- Teams (issue #1618) ----

func (s *KukeonV1Service) GetTeam(args *kukeonv1.GetTeamArgs, reply *kukeonv1.GetTeamReply) error {
	return serve(s, "GetTeam", reply, s.core.GetTeam, args.Ref)
}

func (s *KukeonV1Service) ListTeams(args *kukeonv1.ListTeamsArgs, reply *kukeonv1.ListTeamsReply) error {
	reply.Teams, reply.Err = apiResult(s.core.ListTeams(s.ctx, args.Realm))
	return nil
}

func (s *KukeonV1Service) DeleteTeam(args *kukeonv1.DeleteTeamArgs, reply *kukeonv1.DeleteTeamReply) error {
	return serve(s, "DeleteTeam", reply, s.core.DeleteTeam, args.Ref)
}

// SetDisplayName sets or clears a Config's or a cell's display name (issue
// #1692).
func (s *KukeonV1Service) SetDisplayName(args *kukeonv1.SetDisplayNameArgs, reply *kukeonv1.SetDisplayNameReply) error {
	return serve(s, "SetDisplayName", reply, s.core.SetDisplayName, args.Request)
}

// SetSyncHold sets or clears a Config-lineage cell's sync hold (issue #2003).
func (s *KukeonV1Service) SetSyncHold(args *kukeonv1.SetSyncHoldArgs, reply *kukeonv1.SetSyncHoldReply) error {
	return serve(s, "SetSyncHold", reply, s.core.SetSyncHold, args.Request)
}

func (s *KukeonV1Service) GetTeamDefaults(
	args *kukeonv1.GetTeamDefaultsArgs, reply *kukeonv1.GetTeamDefaultsReply,
) error {
	return serve(s, "GetTeamDefaults", reply, s.core.GetTeamDefaults, args.Realm)
}

// ---- Sources (issue #1643) ----

func (s *KukeonV1Service) GetSource(args *kukeonv1.GetSourceArgs, reply *kukeonv1.GetSourceReply) error {
	return serve(s, "GetSource", reply, s.core.GetSource, args.Ref)
}

func (s *KukeonV1Service) ListSources(args *kukeonv1.ListSourcesArgs, reply *kukeonv1.ListSourcesReply) error {
	reply.Sources, reply.Err = apiResult(s.core.ListSources(s.ctx, args.Realm))
	return nil
}

func (s *KukeonV1Service) DeleteSource(args *kukeonv1.DeleteSourceArgs, reply *kukeonv1.DeleteSourceReply) error {
	return serve(s, "DeleteSource", reply, s.core.DeleteSource, args.Ref)
}

// ---- Git fetch staging (issue #1643, D10) ----

// errPeerUnknown refuses a staging call on a connection whose peer uid the
// kernel did not report: the staged files are owned by the caller, so the
// caller must be known, never taken from the request.
var errPeerUnknown = fmt.Errorf("%w: cannot identify the calling user on this connection",
	errdefs.ErrGitFetchStaging)

func (s *KukeonV1Service) StageGitFetch(args *kukeonv1.StageGitFetchArgs, reply *kukeonv1.StageGitFetchReply) error {
	if args.PeerUID == nil {
		reply.Err = kukeonv1.ToAPIError(errPeerUnknown)
		return nil
	}
	reply.Result, reply.Err = apiResult(s.core.StageGitFetch(kukeonv1.WithPeerUID(s.ctx, *args.PeerUID), args.Request))
	return nil
}

func (s *KukeonV1Service) ReleaseGitFetch(
	args *kukeonv1.ReleaseGitFetchArgs, reply *kukeonv1.ReleaseGitFetchReply,
) error {
	if args.PeerUID == nil {
		reply.Err = kukeonv1.ToAPIError(errPeerUnknown)
		return nil
	}
	reply.Err = kukeonv1.ToAPIError(s.core.ReleaseGitFetch(kukeonv1.WithPeerUID(s.ctx, *args.PeerUID), args.ID))
	return nil
}

// ---- Purge ----

func (s *KukeonV1Service) PurgeRealm(args *kukeonv1.PurgeRealmArgs, reply *kukeonv1.PurgeRealmReply) error {
	reply.Result, reply.Err = apiResult(s.core.PurgeRealm(s.ctx, args.Doc, args.Force, args.Cascade))
	return nil
}

func (s *KukeonV1Service) PurgeSpace(args *kukeonv1.PurgeSpaceArgs, reply *kukeonv1.PurgeSpaceReply) error {
	reply.Result, reply.Err = apiResult(s.core.PurgeSpace(s.ctx, args.Doc, args.Force, args.Cascade))
	return nil
}

func (s *KukeonV1Service) PurgeStack(args *kukeonv1.PurgeStackArgs, reply *kukeonv1.PurgeStackReply) error {
	reply.Result, reply.Err = apiResult(s.core.PurgeStack(s.ctx, args.Doc, args.Force, args.Cascade))
	return nil
}

func (s *KukeonV1Service) PurgeCell(args *kukeonv1.PurgeCellArgs, reply *kukeonv1.PurgeCellReply) error {
	reply.Result, reply.Err = apiResult(s.core.PurgeCell(s.ctx, args.Doc, args.Force, args.Cascade))
	return nil
}

// ---- Refresh ----

func (s *KukeonV1Service) RefreshAll(_ *kukeonv1.RefreshAllArgs, reply *kukeonv1.RefreshAllReply) error {
	return serve0(s, "RefreshAll", reply, s.core.RefreshAll)
}

// ---- Ping ----

// Ping acks that the kukeonv1 RPC handler is serving and reports the daemon
// build version. Used by `kuke init` to wait until kukeond is ready.
func (s *KukeonV1Service) Ping(_ *kukeonv1.PingArgs, reply *kukeonv1.PingReply) error {
	reply.OK = true
	reply.Version = buildinfo.Version()
	return nil
}

// ---- Apply ----

func (s *KukeonV1Service) ApplyDocuments(args *kukeonv1.ApplyDocumentsArgs, reply *kukeonv1.ApplyDocumentsReply) error {
	if args.Team != "" {
		return serve2(s, "ApplyDocuments", reply, s.core.ApplyDocumentsForTeam, args.RawYAML, args.Team)
	}
	return serve(s, "ApplyDocuments", reply, s.core.ApplyDocuments, args.RawYAML)
}

// ApplyTeam is a team apply with its status, precondition and secrets
// (issue #1849).
func (s *KukeonV1Service) ApplyTeam(args *kukeonv1.ApplyTeamArgs, reply *kukeonv1.ApplyDocumentsReply) error {
	return serve(s, "ApplyTeam", reply, s.core.ApplyTeam, args.Request)
}

// ApplyHarnesses writes harness Blueprints (issue #1731).
func (s *KukeonV1Service) ApplyHarnesses(args *kukeonv1.ApplyHarnessesArgs, reply *kukeonv1.ApplyDocumentsReply) error {
	return serve(s, "ApplyHarnesses", reply, s.core.ApplyHarnesses, args.Request)
}

// ---- Delete (file-driven) ----

func (s *KukeonV1Service) DeleteDocuments(
	args *kukeonv1.DeleteDocumentsArgs, reply *kukeonv1.DeleteDocumentsReply,
) error {
	reply.Result, reply.Err = apiResult(s.core.DeleteDocuments(s.ctx, args.RawYAML, args.Cascade, args.Force))
	return nil
}

// ---- Image (read-only) ----
//
// ListImages / GetImage are served so `kuke serve` can browse a realm's
// containerd image inventory through kukeond (#1406). Mutating image
// methods (LoadImage / DeleteImage / PruneImages) are intentionally not
// served — `kuke image *` and `kuke get image` stay daemon-independent by
// design (#226) and construct a local in-process client directly.

func (s *KukeonV1Service) ListImages(args *kukeonv1.ListImagesArgs, reply *kukeonv1.ListImagesReply) error {
	return serve(s, "ListImages", reply, s.core.ListImages, args.Realm)
}

func (s *KukeonV1Service) GetImage(args *kukeonv1.GetImageArgs, reply *kukeonv1.GetImageReply) error {
	return serve2(s, "GetImage", reply, s.core.GetImage, args.Realm, args.Ref)
}
