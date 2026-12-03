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

package loginidentity

import (
	"context"
	"errors"
	"fmt"
	"strings"

	intconnector "github.com/eminwux/kukeon/internal/connector"
	"github.com/eminwux/kukeon/internal/connector/hostlogin"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/connector"
)

// HostAccessWarning is shown, and confirmed, before a host login folder
// becomes a login identity (issue #1877).
const HostAccessWarning = "Agents that use this login can read and change this folder, " +
	"including its history, settings and hooks. Hooks they add may run on this host as you."

// HostClient is the part of the daemon client linking a host login uses.
type HostClient interface {
	GetVolume(ctx context.Context, doc v1beta1.VolumeDoc) (kukeonv1.GetVolumeResult, error)
	CreateVolume(ctx context.Context, doc v1beta1.VolumeDoc) (kukeonv1.CreateVolumeResult, error)
	SameHost(ctx context.Context) (bool, error)
}

// LinkRequest names the host login folder to link.
type LinkRequest struct {
	// Connector is the connector's name.
	Connector string
	// Volume is the identity's name and scope. An empty name is
	// `host-<connector>`; an empty realm is `default`.
	Volume v1beta1.VolumeRef
	// Path, when set, is the folder to link instead of the harness's
	// default folder in the invoking user's home.
	Path string
	// Env is the invoking user; the zero Env reads this process.
	Env hostlogin.Env
}

// LinkPlan is a checked link, ready to be confirmed and created.
type LinkPlan struct {
	// Volume is the host Volume to create.
	Volume v1beta1.VolumeDoc
	// Found is what detection found in the folder.
	Found hostlogin.Result
	// Exists reports that the same host Volume is already stored: creating
	// it again changes nothing.
	Exists bool
}

// HostVolumeName is the default name of the host login identity of a
// connector.
func HostVolumeName(connectorName string) string { return "host-" + connectorName }

// HostMethod returns the connector's login method that allows a host login
// folder, or ErrHostLinkNotAllowed.
func HostMethod(conn *connector.Connector) (connector.Method, error) {
	method, ok := conn.LoginMethod("")
	if !ok || method.Host == nil || method.Name != intconnector.MethodManual {
		return connector.Method{}, fmt.Errorf(
			"%w: connector %q (host: in its login method in connector.yaml)",
			errdefs.ErrHostLinkNotAllowed, conn.Metadata.Name)
	}
	return method, nil
}

// PlanLink runs every check of `kuke connector link` before anything is
// written (issue #1877): the connector allows a host folder, the folder holds
// a login of the connector, a non-root user owns it, and the client runs on
// kukeond's host. A Volume of the same name must not exist, unless it is the
// same host Volume.
func PlanLink(ctx context.Context, client HostClient, catalog *connector.Catalog, req LinkRequest) (LinkPlan, error) {
	conn, ok := catalog.Find(strings.TrimSpace(req.Connector))
	if !ok {
		return LinkPlan{}, fmt.Errorf("%w: unknown connector %q (connectors: %s)",
			errdefs.ErrConnectorUnknown, req.Connector, strings.Join(catalog.Names(), ", "))
	}
	method, err := HostMethod(conn)
	if err != nil {
		return LinkPlan{}, err
	}
	env := req.Env
	if env.Getuid == nil {
		env = hostlogin.SystemEnv()
	}
	found, err := hostlogin.Detect(hostlogin.Request{
		Connector: conn.Metadata.Name, Marker: method.Login.Marker, Dir: method.Host.Dir, Path: req.Path,
		Rule: HostRule(method),
	}, env)
	if err != nil {
		return LinkPlan{}, err
	}
	if !found.Found {
		return LinkPlan{}, fmt.Errorf("%w in %s: %s", errdefs.ErrHostLoginNotFound, found.Dir, found.Reason)
	}
	if found.UID <= 0 {
		return LinkPlan{}, fmt.Errorf("%w: %s is owned by root, and a cell that runs as root cannot use it",
			errdefs.ErrVolumeHostUID, found.Dir)
	}
	same, err := client.SameHost(ctx)
	if err != nil {
		return LinkPlan{}, fmt.Errorf("%w: %w", errdefs.ErrNotSameHost, err)
	}
	if !same {
		return LinkPlan{}, fmt.Errorf("%w: link the folder from a kuke that runs on the daemon's host",
			errdefs.ErrNotSameHost)
	}

	ref := req.Volume
	ref.Name = strings.TrimSpace(ref.Name)
	if ref.Name == "" {
		ref.Name = HostVolumeName(conn.Metadata.Name)
	}
	if strings.TrimSpace(ref.Realm) == "" {
		ref.Realm = defaultScope
	}
	if ref.Stack != "" && ref.Space == "" {
		return LinkPlan{}, fmt.Errorf("%w: a stack-scoped identity names its space too",
			errdefs.ErrVolumeScopeIncomplete)
	}
	doc := VolumeDoc(conn, method, ref)
	doc.Spec.HostPath, doc.Spec.HostUID = found.Dir, found.UID
	plan := LinkPlan{Volume: doc, Found: found}

	got, err := client.GetVolume(ctx, doc)
	if err != nil && !errors.Is(err, errdefs.ErrVolumeNotFound) {
		return LinkPlan{}, err
	}
	if err == nil && got.MetadataExists {
		have := got.Volume.Spec
		if have.HostPath != doc.Spec.HostPath || have.HostUID != doc.Spec.HostUID ||
			have.Connector != doc.Spec.Connector {
			return LinkPlan{}, fmt.Errorf("%w: volume %s already exists; pick another name",
				errdefs.ErrVolumeAlreadyExists, IdentityKey(ref))
		}
		plan.Exists = true
	}
	return plan, nil
}

// Link creates the host Volume a confirmed plan describes. It assigns the
// identity to nothing: a team, a Config or a cell selects it.
func Link(ctx context.Context, client HostClient, plan LinkPlan) (v1beta1.VolumeDoc, bool, error) {
	if plan.Exists {
		return plan.Volume, false, nil
	}
	created, err := client.CreateVolume(ctx, plan.Volume)
	if err != nil {
		return v1beta1.VolumeDoc{}, false, err
	}
	return created.Volume, true, nil
}

// HostRule is the login rule of a method's host block.
func HostRule(method connector.Method) hostlogin.Rule {
	host := method.Host
	if host == nil {
		return hostlogin.Rule{}
	}
	rule := hostlogin.Rule{Title: host.Title, Requires: host.Requires, Unless: host.Unless}
	if k := host.Keyring; k != nil {
		rule.KeyringFile, rule.KeyringKey, rule.KeyringValues = k.File, k.Key, k.Values
		rule.KeyringExclusive = k.Exclusive
	}
	return rule
}

// hostRuleOf is the login rule the catalog declares for a host Volume's
// connector and method; the zero rule (the login file's presence) when the
// catalog has none.
func hostRuleOf(catalog *connector.Catalog, connectorName, methodName string) hostlogin.Rule {
	conn, ok := catalog.Find(connectorName)
	if !ok {
		return hostlogin.Rule{}
	}
	method, ok := conn.LoginMethod(methodName)
	if !ok {
		return hostlogin.Rule{}
	}
	return HostRule(method)
}

// HostLoginStatus reads a host Volume's login from this host (issue #1877):
// `logged in` or `empty` when the client runs on kukeond's host and can read
// the folder, `unknown` otherwise (another host, or a folder this process
// cannot read, such as another user's). sameHost is the result of the
// client's same-host check.
func HostLoginStatus(catalog *connector.Catalog, vol v1beta1.VolumeDoc, sameHost bool) *v1beta1.LoginStatus {
	if !vol.Spec.IsHost() {
		return vol.Status.Login
	}
	if !sameHost {
		return &v1beta1.LoginStatus{State: v1beta1.LoginStateUnknown}
	}
	state, _ := hostlogin.Check(vol.Spec.HostPath, vol.Spec.LoginMarker,
		hostRuleOf(catalog, vol.Spec.Connector, vol.Spec.Method))
	switch state {
	case hostlogin.LoggedIn:
		return &v1beta1.LoginStatus{State: v1beta1.LoginStateLoggedIn}
	case hostlogin.Unreadable:
		return &v1beta1.LoginStatus{State: v1beta1.LoginStateUnknown}
	case hostlogin.NoLogin:
	}
	return &v1beta1.LoginStatus{State: v1beta1.LoginStateEmpty}
}

// FillHostLogins sets the login state of every host identity among ids, read
// from this host when sameHost holds and `unknown` otherwise (issue #1877).
// kukeond reports none for them: it does not mount the host's home
// directories.
func FillHostLogins(catalog *connector.Catalog, ids []Identity, sameHost bool) {
	for i := range ids {
		if !ids[i].IsHost() {
			continue
		}
		ids[i].Login = HostLoginStatus(catalog, v1beta1.VolumeDoc{Spec: v1beta1.VolumeSpec{
			Connector: ids[i].Connector, Method: ids[i].Method,
			HostPath: ids[i].HostPath, LoginMarker: ids[i].LoginMarker,
		}}, sameHost)
	}
}

// HasHost reports whether ids holds a host identity, so a caller runs the
// same-host check only when it matters.
func HasHost(ids []Identity) bool {
	for i := range ids {
		if ids[i].IsHost() {
			return true
		}
	}
	return false
}

// HostLoginWarning says that logging in through a host identity changes the
// login of the host folder itself (issue #1877); empty for a standalone one.
func HostLoginWarning(vol v1beta1.VolumeDoc) string {
	if !vol.Spec.IsHost() {
		return ""
	}
	return fmt.Sprintf("%s is the host login folder %s: logging in here changes the login this host "+
		"and every cell using it share", IdentityKey(v1beta1.VolumeRef(vol.Metadata)), vol.Spec.HostPath)
}
