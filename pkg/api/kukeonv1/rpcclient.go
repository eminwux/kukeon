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
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/rpc"
	"net/rpc/jsonrpc"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/eminwux/kukeon/pkg/api/errdefs"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

const defaultDialTimeout = 5 * time.Second

// UnixClient is a Client backed by a persistent net/rpc connection over a
// unix socket using the JSON-RPC codec. The connection is lazily established
// on first call and reused for subsequent calls on the same instance.
type UnixClient struct {
	sockPath    string
	dialTimeout time.Duration

	mu   sync.Mutex
	conn net.Conn
	rpcc *rpc.Client
}

// UnixOption configures a UnixClient.
type UnixOption func(*UnixClient)

// WithDialTimeout overrides the dial timeout for NewUnixClient.
func WithDialTimeout(d time.Duration) UnixOption {
	return func(c *UnixClient) { c.dialTimeout = d }
}

// wrapDialError converts a unix-socket dial error into a user-facing error.
// EACCES on the kukeond socket almost always means the caller is not a member
// of the `kukeon` group — surface the remediation instead of a raw syscall
// error. Other failure modes (socket missing, daemon down, timeout) pass
// through unchanged so their existing messages are preserved.
func wrapDialError(sockPath string, err error) error {
	if errors.Is(err, syscall.EACCES) || errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf(
			"dial kukeond at %s: permission denied — add yourself to the kukeon group "+
				"(sudo usermod -aG kukeon $USER), then log out and back in: %w",
			sockPath, err,
		)
	}
	return fmt.Errorf("dial kukeond at %s: %w", sockPath, err)
}

// NewUnixClient returns a ctx-aware Client that dials the given unix socket
// path on first use and reuses the connection for subsequent calls.
func NewUnixClient(sockPath string, opts ...UnixOption) *UnixClient {
	c := &UnixClient{sockPath: sockPath, dialTimeout: defaultDialTimeout}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// ensureConn returns the live rpc.Client, dialing on first use. The caller
// uses the returned pointer rather than re-reading c.rpcc, which a concurrent
// Close (the ctx-cancel path in call) may nil out.
func (c *UnixClient) ensureConn(ctx context.Context) (*rpc.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rpcc != nil {
		return c.rpcc, nil
	}
	d := net.Dialer{Timeout: c.dialTimeout}
	conn, err := d.DialContext(ctx, "unix", c.sockPath)
	if err != nil {
		return nil, wrapDialError(c.sockPath, err)
	}
	c.conn = conn
	c.rpcc = rpc.NewClientWithCodec(jsonrpc.NewClientCodec(conn))
	return c.rpcc, nil
}

// Close terminates the underlying rpc.Client connection if open. Safe to call
// multiple times.
func (c *UnixClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rpcc == nil {
		return nil
	}
	err := c.rpcc.Close()
	c.rpcc = nil
	c.conn = nil
	return err
}

// call performs a single RPC with ctx-aware cancellation. When ctx is
// cancelled we nudge the conn with a short deadline so the blocked call
// returns promptly, then drop the rpc.Client so the next call reconnects.
func (c *UnixClient) call(ctx context.Context, method string, args, reply any) error {
	rpcc, err := c.ensureConn(ctx)
	if err != nil {
		return err
	}
	errCh := make(chan error, 1)
	go func() { errCh <- rpcc.Call(method, args, reply) }()
	select {
	case <-ctx.Done():
		c.mu.Lock()
		if c.conn != nil {
			//nolint:mnd // short deadline to unblock a pending call
			_ = c.conn.SetDeadline(time.Now().Add(10 * time.Millisecond))
		}
		c.mu.Unlock()
		_ = c.Close()
		return ctx.Err()
	case err := <-errCh:
		return translateCallError(method, err)
	}
}

// translateCallError maps net/rpc's "can't find method" server error — the
// signature of a client newer than the running daemon — to
// errdefs.ErrDaemonMethodUnsupported so callers can tell version skew apart
// from a daemon that is down.
func translateCallError(method string, err error) error {
	var serverErr rpc.ServerError
	if errors.As(err, &serverErr) && strings.HasPrefix(string(serverErr), "rpc: can't find ") {
		return fmt.Errorf("%w: %s (%s)", errdefs.ErrDaemonMethodUnsupported, method, string(serverErr))
	}
	return err
}

// The methods below implement Client, each with one RPC; most are a single
// callResult (see reply.go).

func (c *UnixClient) CreateRealm(ctx context.Context, doc v1beta1.RealmDoc) (CreateRealmResult, error) {
	return callResult[CreateRealmResult](ctx, c, MethodCreateRealm, &CreateRealmArgs{Doc: doc})
}

func (c *UnixClient) CreateSpace(ctx context.Context, doc v1beta1.SpaceDoc) (CreateSpaceResult, error) {
	return callResult[CreateSpaceResult](ctx, c, MethodCreateSpace, &CreateSpaceArgs{Doc: doc})
}

func (c *UnixClient) CreateStack(ctx context.Context, doc v1beta1.StackDoc) (CreateStackResult, error) {
	return callResult[CreateStackResult](ctx, c, MethodCreateStack, &CreateStackArgs{Doc: doc})
}

func (c *UnixClient) CreateCell(ctx context.Context, doc v1beta1.CellDoc) (CreateCellResult, error) {
	return callResult[CreateCellResult](ctx, c, MethodCreateCell, &CreateCellArgs{Doc: doc})
}

func (c *UnixClient) MaterializeCell(ctx context.Context, doc v1beta1.CellDoc) (CreateCellResult, error) {
	return callResult[CreateCellResult](ctx, c, MethodMaterializeCell, &MaterializeCellArgs{Doc: doc})
}

func (c *UnixClient) PreviewCellFromConfig(
	ctx context.Context, req CellFromConfigRequest,
) (PreviewCellFromConfigResult, error) {
	return callResult[PreviewCellFromConfigResult](ctx, c, MethodPreviewCellFromConfig,
		&PreviewCellFromConfigArgs{Request: req})
}

func (c *UnixClient) DiffCellFromConfig(ctx context.Context, doc v1beta1.CellDoc) (DiffCellFromConfigResult, error) {
	return callResult[DiffCellFromConfigResult](ctx, c, MethodDiffCellFromConfig, &DiffCellFromConfigArgs{Doc: doc})
}

func (c *UnixClient) CreateCellFromConfig(
	ctx context.Context, req CellFromConfigRequest,
) (CreateCellFromConfigResult, error) {
	return callResult[CreateCellFromConfigResult](ctx, c, MethodCreateCellFromConfig,
		&CreateCellFromConfigArgs{Request: req})
}

func (c *UnixClient) GetRealm(ctx context.Context, doc v1beta1.RealmDoc) (GetRealmResult, error) {
	return callResult[GetRealmResult](ctx, c, MethodGetRealm, &GetRealmArgs{Doc: doc})
}

func (c *UnixClient) GetSpace(ctx context.Context, doc v1beta1.SpaceDoc) (GetSpaceResult, error) {
	return callResult[GetSpaceResult](ctx, c, MethodGetSpace, &GetSpaceArgs{Doc: doc})
}

func (c *UnixClient) GetStack(ctx context.Context, doc v1beta1.StackDoc) (GetStackResult, error) {
	return callResult[GetStackResult](ctx, c, MethodGetStack, &GetStackArgs{Doc: doc})
}

func (c *UnixClient) GetCell(ctx context.Context, doc v1beta1.CellDoc) (GetCellResult, error) {
	return callResult[GetCellResult](ctx, c, MethodGetCell, &GetCellArgs{Doc: doc})
}

func (c *UnixClient) GetContainer(ctx context.Context, doc v1beta1.ContainerDoc) (GetContainerResult, error) {
	return callResult[GetContainerResult](ctx, c, MethodGetContainer, &GetContainerArgs{Doc: doc})
}

func (c *UnixClient) GetSecret(ctx context.Context, doc v1beta1.SecretDoc) (GetSecretResult, error) {
	return callResult[GetSecretResult](ctx, c, MethodGetSecret, &GetSecretArgs{Doc: doc})
}

// ReadSecret implements Client (#1652).
func (c *UnixClient) ReadSecret(ctx context.Context, doc v1beta1.SecretDoc) (GetSecretResult, error) {
	return callResult[GetSecretResult](ctx, c, MethodReadSecret, &ReadSecretArgs{Doc: doc})
}

// GetVolume implements Client (#1236).
func (c *UnixClient) GetVolume(ctx context.Context, doc v1beta1.VolumeDoc) (GetVolumeResult, error) {
	return callResult[GetVolumeResult](ctx, c, MethodGetVolume, &GetVolumeArgs{Doc: doc})
}

// ListImages implements Client (#1406). Read-only; see the Client note on
// why the mutating image methods stay in-process.
func (c *UnixClient) ListImages(ctx context.Context, realm string) (ListImagesResult, error) {
	return callResult[ListImagesResult](ctx, c, MethodListImages, &ListImagesArgs{Realm: realm})
}

// GetImage implements Client (#1406).
func (c *UnixClient) GetImage(ctx context.Context, realm, ref string) (GetImageResult, error) {
	return callResult[GetImageResult](ctx, c, MethodGetImage, &GetImageArgs{Realm: realm, Ref: ref})
}

// GetCgroupDetail implements Client (#1410).
func (c *UnixClient) GetCgroupDetail(ctx context.Context, scope CgroupScope) (GetCgroupDetailResult, error) {
	return callResult[GetCgroupDetailResult](ctx, c, MethodGetCgroupDetail, &GetCgroupDetailArgs{Scope: scope})
}

// GetUsageSummary implements Client (#2022).
func (c *UnixClient) GetUsageSummary(ctx context.Context) (GetUsageSummaryResult, error) {
	return callResult[GetUsageSummaryResult](ctx, c, MethodGetUsageSummary, &GetUsageSummaryArgs{})
}

// GetNetworkDetail implements Client (#1411).
func (c *UnixClient) GetNetworkDetail(ctx context.Context, scope NetworkScope) (GetNetworkDetailResult, error) {
	return callResult[GetNetworkDetailResult](ctx, c, MethodGetNetworkDetail, &GetNetworkDetailArgs{Scope: scope})
}

func (c *UnixClient) GetBlueprint(ctx context.Context, doc v1beta1.CellBlueprintDoc) (GetBlueprintResult, error) {
	return callResult[GetBlueprintResult](ctx, c, MethodGetBlueprint, &GetBlueprintArgs{Doc: doc})
}

func (c *UnixClient) GetConfig(ctx context.Context, doc v1beta1.CellConfigDoc) (GetConfigResult, error) {
	return callResult[GetConfigResult](ctx, c, MethodGetConfig, &GetConfigArgs{Doc: doc})
}

// CreateConfig implements Client (#839).
func (c *UnixClient) CreateConfig(ctx context.Context, doc v1beta1.CellConfigDoc) (CreateConfigResult, error) {
	return callResult[CreateConfigResult](ctx, c, MethodCreateConfig, &CreateConfigArgs{Doc: doc})
}

// CreateSecret implements Client (#815).
func (c *UnixClient) CreateSecret(ctx context.Context, doc v1beta1.SecretDoc) (CreateSecretResult, error) {
	return callResult[CreateSecretResult](ctx, c, MethodCreateSecret, &CreateSecretArgs{Doc: doc})
}

// CreateVolume implements Client (#1236).
func (c *UnixClient) CreateVolume(ctx context.Context, doc v1beta1.VolumeDoc) (CreateVolumeResult, error) {
	return callResult[CreateVolumeResult](ctx, c, MethodCreateVolume, &CreateVolumeArgs{Doc: doc})
}

func (c *UnixClient) ListRealms(ctx context.Context) ([]v1beta1.RealmDoc, error) {
	return callReply(ctx, c, MethodListRealms, &ListRealmsArgs{},
		func(r *ListRealmsReply) ([]v1beta1.RealmDoc, *APIError) { return r.Realms, r.Err })
}

func (c *UnixClient) ListSpaces(ctx context.Context, realmName string) ([]v1beta1.SpaceDoc, error) {
	return callReply(ctx, c, MethodListSpaces, &ListSpacesArgs{RealmName: realmName},
		func(r *ListSpacesReply) ([]v1beta1.SpaceDoc, *APIError) { return r.Spaces, r.Err })
}

func (c *UnixClient) ListStacks(ctx context.Context, realmName, spaceName string) ([]v1beta1.StackDoc, error) {
	return callReply(ctx, c, MethodListStacks, &ListStacksArgs{RealmName: realmName, SpaceName: spaceName},
		func(r *ListStacksReply) ([]v1beta1.StackDoc, *APIError) { return r.Stacks, r.Err })
}

func (c *UnixClient) ListCells(ctx context.Context, realmName, spaceName, stackName string) ([]v1beta1.CellDoc, error) {
	return callReply(
		ctx,
		c,
		MethodListCells,
		&ListCellsArgs{RealmName: realmName, SpaceName: spaceName, StackName: stackName},
		func(r *ListCellsReply) ([]v1beta1.CellDoc, *APIError) { return r.Cells, r.Err },
	)
}

func (c *UnixClient) ListContainers(
	ctx context.Context, realmName, spaceName, stackName, cellName string,
) ([]v1beta1.ContainerSpec, error) {
	return callReply(
		ctx,
		c,
		MethodListContainers,
		&ListContainersArgs{RealmName: realmName, SpaceName: spaceName, StackName: stackName, CellName: cellName},
		func(r *ListContainersReply) ([]v1beta1.ContainerSpec, *APIError) { return r.Containers, r.Err },
	)
}

func (c *UnixClient) ListSecrets(
	ctx context.Context, realmName, spaceName, stackName, cellName string,
) ([]v1beta1.SecretDoc, error) {
	return callReply(
		ctx,
		c,
		MethodListSecrets,
		&ListSecretsArgs{RealmName: realmName, SpaceName: spaceName, StackName: stackName, CellName: cellName},
		func(r *ListSecretsReply) ([]v1beta1.SecretDoc, *APIError) { return r.Secrets, r.Err },
	)
}

// ListVolumes implements Client (#1236).
func (c *UnixClient) ListVolumes(
	ctx context.Context, realmName, spaceName, stackName string,
) ([]v1beta1.VolumeDoc, error) {
	return callReply(
		ctx,
		c,
		MethodListVolumes,
		&ListVolumesArgs{RealmName: realmName, SpaceName: spaceName, StackName: stackName},
		func(r *ListVolumesReply) ([]v1beta1.VolumeDoc, *APIError) { return r.Volumes, r.Err },
	)
}

func (c *UnixClient) ListBlueprints(
	ctx context.Context, realmName, spaceName, stackName string,
) ([]v1beta1.CellBlueprintDoc, error) {
	return callReply(
		ctx,
		c,
		MethodListBlueprints,
		&ListBlueprintsArgs{RealmName: realmName, SpaceName: spaceName, StackName: stackName},
		func(r *ListBlueprintsReply) ([]v1beta1.CellBlueprintDoc, *APIError) { return r.Blueprints, r.Err },
	)
}

func (c *UnixClient) ListConfigs(
	ctx context.Context, realmName, spaceName, stackName string,
) ([]v1beta1.CellConfigDoc, error) {
	return callReply(
		ctx,
		c,
		MethodListConfigs,
		&ListConfigsArgs{RealmName: realmName, SpaceName: spaceName, StackName: stackName},
		func(r *ListConfigsReply) ([]v1beta1.CellConfigDoc, *APIError) { return r.Configs, r.Err },
	)
}

func (c *UnixClient) StartCell(ctx context.Context, doc v1beta1.CellDoc) (StartCellResult, error) {
	return callResult[StartCellResult](ctx, c, MethodStartCell, &StartCellArgs{Doc: doc})
}

// ConnectContainerTerminal implements Client. Each call opens its own
// connection to kukeond so the reply's SCM_RIGHTS descriptor can only belong
// to this call; the shared, multiplexed connection the other methods use is
// left alone. The returned connection is the daemon's connected sbsh control
// socket, owned by the caller.
func (c *UnixClient) ConnectContainerTerminal(ctx context.Context, doc v1beta1.ContainerDoc) (*net.UnixConn, error) {
	conn, err := c.dialDedicated(ctx)
	if err != nil {
		return nil, err
	}
	reply := &ConnectContainerTerminalReply{}
	return callReceivingConn(ctx, conn, MethodConnectContainerTerminal,
		&ConnectContainerTerminalArgs{Doc: doc}, reply,
		func() *APIError { return reply.Err })
}

// ExecContainer implements Client. Like ConnectContainerTerminal it opens
// its own connection for the call, so the passed descriptor can only belong
// to this reply. The returned connection is the caller's end of the exec
// session's socket pair, owned by the caller.
func (c *UnixClient) ExecContainer(
	ctx context.Context, doc v1beta1.ContainerDoc, req ExecRequest,
) (*net.UnixConn, error) {
	conn, err := c.dialDedicated(ctx)
	if err != nil {
		return nil, err
	}
	reply := &ExecContainerReply{}
	return callReceivingConn(ctx, conn, MethodExecContainer,
		&ExecContainerArgs{Doc: doc, Request: req}, reply,
		func() *APIError { return reply.Err })
}

// dialDedicated opens a connection to kukeond for a single call whose reply
// passes a descriptor back.
func (c *UnixClient) dialDedicated(ctx context.Context) (*net.UnixConn, error) {
	d := net.Dialer{Timeout: c.dialTimeout}
	raw, err := d.DialContext(ctx, "unix", c.sockPath)
	if err != nil {
		return nil, wrapDialError(c.sockPath, err)
	}
	conn, ok := raw.(*net.UnixConn)
	if !ok {
		_ = raw.Close()
		return nil, fmt.Errorf("dial kukeond at %s: got %T, want a unix socket", c.sockPath, raw)
	}
	return conn, nil
}

func (c *UnixClient) AttachContainer(ctx context.Context, doc v1beta1.ContainerDoc) (AttachContainerResult, error) {
	return callResult[AttachContainerResult](ctx, c, MethodAttachContainer, &AttachContainerArgs{Doc: doc})
}

func (c *UnixClient) LogContainer(ctx context.Context, doc v1beta1.ContainerDoc) (LogContainerResult, error) {
	return callResult[LogContainerResult](ctx, c, MethodLogContainer, &LogContainerArgs{Doc: doc})
}

// ListContainerRecording implements Client (issue #1783).
func (c *UnixClient) ListContainerRecording(ctx context.Context, doc v1beta1.ContainerDoc) (ContainerRecording, error) {
	return callResult[ContainerRecording](ctx, c, MethodListContainerRecording, &ListContainerRecordingArgs{Doc: doc})
}

// ReadContainerRecordingSegment implements Client (issue #1783).
func (c *UnixClient) ReadContainerRecordingSegment(
	ctx context.Context, doc v1beta1.ContainerDoc, req RecordingSegmentRequest,
) (RecordingSegmentResult, error) {
	return callResult[RecordingSegmentResult](ctx, c, MethodReadContainerRecordingSegment,
		&ReadContainerRecordingSegmentArgs{Doc: doc, Request: req})
}

// ReadContainerLog implements Client (issue #1537).
func (c *UnixClient) ReadContainerLog(
	ctx context.Context, doc v1beta1.ContainerDoc, req ContainerLogRequest,
) (ContainerLogResult, error) {
	args := &ReadContainerLogArgs{Doc: doc, Request: req}
	reply := &ReadContainerLogReply{}
	if err := c.call(ctx, MethodReadContainerLog, args, reply); err != nil {
		return ContainerLogResult{}, err
	}
	// A kukeond that predates ContainerLogRequest.Stream ignores the field and
	// serves the terminal stream; it never echoes Stream (issue #1721).
	if req.Stream == ContainerLogStreamSupervisor && reply.Result.Stream != ContainerLogStreamSupervisor {
		return ContainerLogResult{}, fmt.Errorf(
			"%w: kukeond does not support kuke log --supervisor; upgrade kukeond",
			errdefs.ErrDaemonMethodUnsupported,
		)
	}
	if reply.Err != nil {
		return reply.Result, FromAPIError(reply.Err)
	}
	return reply.Result, nil
}

func (c *UnixClient) StopCell(ctx context.Context, doc v1beta1.CellDoc) (StopCellResult, error) {
	return callResult[StopCellResult](ctx, c, MethodStopCell, &StopCellArgs{Doc: doc, Notice: StopNoticeFrom(ctx)})
}

func (c *UnixClient) KillCell(ctx context.Context, doc v1beta1.CellDoc) (KillCellResult, error) {
	return callResult[KillCellResult](ctx, c, MethodKillCell, &KillCellArgs{Doc: doc})
}

func (c *UnixClient) DeleteRealm(
	ctx context.Context, doc v1beta1.RealmDoc, force, cascade bool,
) (DeleteRealmResult, error) {
	return callResult[DeleteRealmResult](ctx, c, MethodDeleteRealm,
		&DeleteRealmArgs{Doc: doc, Force: force, Cascade: cascade})
}

func (c *UnixClient) DeleteSpace(
	ctx context.Context, doc v1beta1.SpaceDoc, force, cascade bool,
) (DeleteSpaceResult, error) {
	return callResult[DeleteSpaceResult](ctx, c, MethodDeleteSpace,
		&DeleteSpaceArgs{Doc: doc, Force: force, Cascade: cascade})
}

func (c *UnixClient) DeleteStack(
	ctx context.Context, doc v1beta1.StackDoc, force, cascade bool,
) (DeleteStackResult, error) {
	return callResult[DeleteStackResult](ctx, c, MethodDeleteStack,
		&DeleteStackArgs{Doc: doc, Force: force, Cascade: cascade})
}

func (c *UnixClient) DeleteCell(ctx context.Context, doc v1beta1.CellDoc) (DeleteCellResult, error) {
	return callResult[DeleteCellResult](ctx, c, MethodDeleteCell, &DeleteCellArgs{Doc: doc})
}

func (c *UnixClient) DeleteSecret(ctx context.Context, doc v1beta1.SecretDoc) (DeleteSecretResult, error) {
	return callResult[DeleteSecretResult](ctx, c, MethodDeleteSecret, &DeleteSecretArgs{Doc: doc})
}

// DeleteVolume implements Client (#1236).
func (c *UnixClient) DeleteVolume(ctx context.Context, doc v1beta1.VolumeDoc) (DeleteVolumeResult, error) {
	return callResult[DeleteVolumeResult](ctx, c, MethodDeleteVolume, &DeleteVolumeArgs{Doc: doc})
}

func (c *UnixClient) DeleteBlueprint(ctx context.Context, doc v1beta1.CellBlueprintDoc) (DeleteBlueprintResult, error) {
	return callResult[DeleteBlueprintResult](ctx, c, MethodDeleteBlueprint, &DeleteBlueprintArgs{Doc: doc})
}

func (c *UnixClient) DeleteConfig(ctx context.Context, doc v1beta1.CellConfigDoc) (DeleteConfigResult, error) {
	return callResult[DeleteConfigResult](ctx, c, MethodDeleteConfig, &DeleteConfigArgs{Doc: doc})
}

func (c *UnixClient) PurgeRealm(
	ctx context.Context, doc v1beta1.RealmDoc, force, cascade bool,
) (PurgeRealmResult, error) {
	return callResult[PurgeRealmResult](ctx, c, MethodPurgeRealm,
		&PurgeRealmArgs{Doc: doc, Force: force, Cascade: cascade})
}

func (c *UnixClient) PurgeSpace(
	ctx context.Context, doc v1beta1.SpaceDoc, force, cascade bool,
) (PurgeSpaceResult, error) {
	return callResult[PurgeSpaceResult](ctx, c, MethodPurgeSpace,
		&PurgeSpaceArgs{Doc: doc, Force: force, Cascade: cascade})
}

func (c *UnixClient) PurgeStack(
	ctx context.Context, doc v1beta1.StackDoc, force, cascade bool,
) (PurgeStackResult, error) {
	return callResult[PurgeStackResult](ctx, c, MethodPurgeStack,
		&PurgeStackArgs{Doc: doc, Force: force, Cascade: cascade})
}

func (c *UnixClient) PurgeCell(ctx context.Context, doc v1beta1.CellDoc, force, cascade bool) (PurgeCellResult, error) {
	return callResult[PurgeCellResult](ctx, c, MethodPurgeCell,
		&PurgeCellArgs{Doc: doc, Force: force, Cascade: cascade})
}

func (c *UnixClient) RefreshAll(ctx context.Context) (RefreshAllResult, error) {
	return callResult[RefreshAllResult](ctx, c, MethodRefreshAll, &RefreshAllArgs{})
}

func (c *UnixClient) ApplyDocuments(ctx context.Context, rawYAML []byte) (ApplyDocumentsResult, error) {
	return c.applyDocuments(ctx, rawYAML, "")
}

func (c *UnixClient) ApplyDocumentsForTeam(
	ctx context.Context, rawYAML []byte, team string,
) (ApplyDocumentsResult, error) {
	if team == "" {
		return ApplyDocumentsResult{}, errors.New("apply for team: team is required")
	}
	return c.applyDocuments(ctx, rawYAML, team)
}

func (c *UnixClient) applyDocuments(ctx context.Context, rawYAML []byte, team string) (ApplyDocumentsResult, error) {
	return callResult[ApplyDocumentsResult](ctx, c, MethodApplyDocuments,
		&ApplyDocumentsArgs{RawYAML: rawYAML, Team: team})
}

func (c *UnixClient) ApplyHarnesses(ctx context.Context, req ApplyHarnessesRequest) (ApplyDocumentsResult, error) {
	return callResult[ApplyDocumentsResult](ctx, c, MethodApplyHarnesses, &ApplyHarnessesArgs{Request: req})
}

func (c *UnixClient) ApplyTeam(ctx context.Context, req ApplyTeamRequest) (ApplyDocumentsResult, error) {
	if req.Team == "" {
		return ApplyDocumentsResult{}, errors.New("apply team: team is required")
	}
	return callResult[ApplyDocumentsResult](ctx, c, MethodApplyTeam, &ApplyTeamArgs{Request: req})
}

func (c *UnixClient) DeleteDocuments(
	ctx context.Context, rawYAML []byte, cascade, force bool,
) (DeleteDocumentsResult, error) {
	return callResult[DeleteDocumentsResult](ctx, c, MethodDeleteDocuments,
		&DeleteDocumentsArgs{RawYAML: rawYAML, Cascade: cascade, Force: force})
}

// ReadDaemonLogs implements Client (issue #1386, step 7).
func (c *UnixClient) ReadDaemonLogs(ctx context.Context, req DaemonLogRequest) (DaemonLogResult, error) {
	return callResult[DaemonLogResult](ctx, c, MethodReadDaemonLogs, &ReadDaemonLogsArgs{Request: req})
}

// ReadHealthDigest implements Client (issue #1509).
func (c *UnixClient) ReadHealthDigest(ctx context.Context, req HealthDigestRequest) (HealthDigest, error) {
	return callResult[HealthDigest](ctx, c, MethodReadHealthDigest, &ReadHealthDigestArgs{Request: req})
}

// SubmitHealthReport implements Client (issue #1509).
func (c *UnixClient) SubmitHealthReport(ctx context.Context, report HealthReport) (HealthReport, error) {
	return callResult[HealthReport](ctx, c, MethodSubmitHealthReport, &SubmitHealthReportArgs{Report: report})
}

// ListHealthReports implements Client (issue #1509).
func (c *UnixClient) ListHealthReports(ctx context.Context) ([]HealthReportSummary, error) {
	return callResult[[]HealthReportSummary](ctx, c, MethodListHealthReports, &ListHealthReportsArgs{})
}

// ReadHealthReport implements Client (issue #1509).
func (c *UnixClient) ReadHealthReport(ctx context.Context, id string) (HealthReport, error) {
	return callResult[HealthReport](ctx, c, MethodReadHealthReport, &ReadHealthReportArgs{ID: id})
}

// DeleteHealthReport implements Client (issue #1619).
func (c *UnixClient) DeleteHealthReport(ctx context.Context, name string) error {
	_, err := callReply(ctx, c, MethodDeleteHealthReport, &DeleteHealthReportArgs{Name: name},
		func(r *DeleteHealthReportReply) (struct{}, *APIError) { return struct{}{}, r.Err })
	return err
}

func (c *UnixClient) Ping(ctx context.Context) error {
	_, err := c.PingVersion(ctx)
	return err
}

// PingVersion returns the daemon's reported build version. The wire reply
// has carried Version since the RPC's introduction; the helper exposes it
// to callers (notably `kuke status`) without forcing them to hand-roll the
// Ping wire.
func (c *UnixClient) PingVersion(ctx context.Context) (string, error) {
	version, err := callReply(ctx, c, MethodPing, &PingArgs{},
		func(r *PingReply) (string, *APIError) { return r.Version, r.Err })
	if err != nil {
		return "", err
	}
	return version, nil
}

// SameHost implements Client (issue #1877). It reads kukeond's challenge
// token from the directory of the socket this client dials: a client on
// another host, or one that reaches the daemon through a forwarded socket,
// finds no such file there.
func (c *UnixClient) SameHost(ctx context.Context) (bool, error) {
	hostCheck := func(args *HostCheckArgs) (*HostCheckReply, error) {
		return callReply(ctx, c, MethodHostCheck, args,
			func(r *HostCheckReply) (*HostCheckReply, *APIError) { return r, r.Err })
	}
	begin, err := hostCheck(&HostCheckArgs{})
	if err != nil {
		return false, err
	}
	token, readErr := readHostCheckToken(filepath.Dir(c.sockPath), begin.ID)
	if token == "" {
		// Answer even when the file cannot be read, so kukeond removes it.
		// An empty token would ask for a new challenge.
		token = "-"
	}
	verify, err := hostCheck(&HostCheckArgs{ID: begin.ID, Token: token})
	if err != nil {
		return false, err
	}
	return readErr == nil && verify.Verified, nil
}

// hostCheckTokenMax bounds the challenge file the client reads.
const hostCheckTokenMax = 256

// readHostCheckToken reads a challenge token from dir. A missing file is not
// an error the caller reports: it means another host.
func readHostCheckToken(dir, id string) (string, error) {
	if !hostCheckIDPattern.MatchString(id) {
		return "", errors.New("invalid host check id")
	}
	f, err := os.Open(filepath.Join(dir, HostCheckFile(id)))
	if err != nil {
		return "", err
	}
	defer f.Close()
	buf := make([]byte, hostCheckTokenMax)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", err
	}
	return strings.TrimSpace(string(buf[:n])), nil
}

// hostCheckIDPattern is the shape of a challenge ID.
var hostCheckIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// ValidHostCheckID reports whether id has the shape of a challenge ID, so
// kukeond never opens a path a client chose.
func ValidHostCheckID(id string) bool { return hostCheckIDPattern.MatchString(id) }

// ---- Teams (issue #1618) ----

func (c *UnixClient) GetTeam(ctx context.Context, ref TeamRef) (GetTeamResult, error) {
	return callResult[GetTeamResult](ctx, c, MethodGetTeam, &GetTeamArgs{Ref: ref})
}

func (c *UnixClient) ListTeams(ctx context.Context, realm string) ([]GetTeamResult, error) {
	items, err := callReply(ctx, c, MethodListTeams, &ListTeamsArgs{Realm: realm},
		func(r *ListTeamsReply) ([]GetTeamResult, *APIError) { return r.Teams, r.Err })
	if err != nil {
		return nil, err
	}
	return items, nil
}

func (c *UnixClient) DeleteTeam(ctx context.Context, ref TeamRef) (DeleteTeamResult, error) {
	return callResult[DeleteTeamResult](ctx, c, MethodDeleteTeam, &DeleteTeamArgs{Ref: ref})
}

func (c *UnixClient) SetDisplayName(ctx context.Context, req SetDisplayNameRequest) (SetDisplayNameResult, error) {
	return callResult[SetDisplayNameResult](ctx, c, MethodSetDisplayName, &SetDisplayNameArgs{Request: req})
}

func (c *UnixClient) SetSyncHold(ctx context.Context, req SetSyncHoldRequest) (SetSyncHoldResult, error) {
	return callResult[SetSyncHoldResult](ctx, c, MethodSetSyncHold, &SetSyncHoldArgs{Request: req})
}

// ---- Sources (issue #1643) ----

func (c *UnixClient) GetSource(ctx context.Context, ref SourceRef) (GetSourceResult, error) {
	return callResult[GetSourceResult](ctx, c, MethodGetSource, &GetSourceArgs{Ref: ref})
}

func (c *UnixClient) ListSources(ctx context.Context, realm string) ([]GetSourceResult, error) {
	items, err := callReply(ctx, c, MethodListSources, &ListSourcesArgs{Realm: realm},
		func(r *ListSourcesReply) ([]GetSourceResult, *APIError) { return r.Sources, r.Err })
	if err != nil {
		return nil, err
	}
	return items, nil
}

func (c *UnixClient) DeleteSource(ctx context.Context, ref SourceRef) (DeleteSourceResult, error) {
	return callResult[DeleteSourceResult](ctx, c, MethodDeleteSource, &DeleteSourceArgs{Ref: ref})
}

func (c *UnixClient) StageGitFetch(ctx context.Context, req GitFetchRequest) (StageGitFetchResult, error) {
	result, err := callResult[StageGitFetchResult](ctx, c, MethodStageGitFetch, &StageGitFetchArgs{Request: req})
	if err != nil {
		return StageGitFetchResult{}, err
	}
	return result, nil
}

func (c *UnixClient) ReleaseGitFetch(ctx context.Context, id string) error {
	_, err := callReply(ctx, c, MethodReleaseGitFetch, &ReleaseGitFetchArgs{ID: id},
		func(r *ReleaseGitFetchReply) (struct{}, *APIError) { return struct{}{}, r.Err })
	return err
}

func (c *UnixClient) GetTeamDefaults(ctx context.Context, realm string) (GetTeamDefaultsResult, error) {
	return callResult[GetTeamDefaultsResult](ctx, c, MethodGetTeamDefaults, &GetTeamDefaultsArgs{Realm: realm})
}
