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

package initialize

import (
	"context"
	"fmt"
	"slices"
	"strings"

	intconnector "github.com/eminwux/kukeon/internal/connector"
	"github.com/eminwux/kukeon/internal/connector/hostlogin"
	"github.com/eminwux/kukeon/internal/connector/loginidentity"
	"github.com/eminwux/kukeon/internal/errdefs"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/config"
	"github.com/eminwux/kukeon/pkg/team/connector"
)

// The login choice of the default agent template and majordomo (issues #1878,
// #2008): `kuke team init --identity H=host` and Getting started's "Use this
// host's login" make the same change, and so do --identity H=kukeon and "Log
// in to kukeon". Both are Configs a system team owns
// (default-agent-<harness> in team default, kuke-majordomo-<harness> in team
// kuke), so the choice is stored on each Team as its role entry's connector
// choice, and survives a re-apply, --reapply and --upgrade, which recompose
// from the stored Team.

// Login modes a harness of the system teams can use.
const (
	// LoginHost uses the login folder this host keeps for the harness: the
	// host login identity host-<connector> (issue #1877).
	LoginHost = "host"
	// LoginKukeon uses the login kukeon keeps for the agent template,
	// default-agent-<harness>-state, for majordomo too (issue #2008): the
	// agent template keeps its own state volume and majordomo shares it.
	LoginKukeon = "kukeon"
	// LoginStandalone uses a login kukeon keeps for the team, logged in
	// separately: each team's own state volume.
	LoginStandalone = "standalone"
)

// LoginModes are the login modes, in the order an error names them.
func LoginModes() []string { return []string{LoginHost, LoginKukeon, LoginStandalone} }

// ValidLoginMode reports whether mode is a login mode.
func ValidLoginMode(mode string) bool { return slices.Contains(LoginModes(), mode) }

// Team results of a login choice (HostLoginTeam.State).
const (
	HostLoginChanged   = "changed"
	HostLoginUnchanged = "unchanged"
	HostLoginSkipped   = "skipped"
	HostLoginFailed    = "failed"
)

// HostLoginTarget is a role of a system team whose Configs a login choice
// changes.
type HostLoginTarget struct {
	Team string `json:"team"`
	Role string `json:"role"`
}

// HostLoginTargets are the roles a login choice changes, in the order it
// applies them: the agent templates New agent copies, then majordomo.
func HostLoginTargets() []HostLoginTarget {
	return []HostLoginTarget{
		{Team: config.DefaultTeamName, Role: config.AgentTemplateRole},
		{Team: config.SystemTeamName, Role: config.MajordomoRole},
	}
}

// HostLoginRequest is one login choice for one harness.
type HostLoginRequest struct {
	// Connector names the connector, or the harness it authenticates
	// (claude, codex).
	Connector string
	// Mode is LoginHost, LoginKukeon or LoginStandalone.
	Mode string
	// Env is the invoking user whose home holds the login; the zero Env
	// reads this process. Only LoginHost reads it.
	Env hostlogin.Env
	// Catalog is the connector catalog; nil loads the bundled one.
	Catalog *connector.Catalog
	// Command is the command line a rerun hint names.
	Command string
}

// HostLoginTeam is what a login choice did to one team.
type HostLoginTeam struct {
	Team string `json:"team"`
	Role string `json:"role"`
	// Config is the Config of the harness the choice changes.
	Config string `json:"config"`
	// State is changed, unchanged, skipped or failed.
	State string `json:"state"`
	// Detail says why a team was skipped or failed.
	Detail string `json:"detail,omitempty"`
}

// HostLoginResult is what a login choice did.
type HostLoginResult struct {
	Connector string `json:"connector"`
	Mode      string `json:"mode"`
	// Identity is the name of the login identity the choice shares: the
	// host login identity, or for LoginKukeon the agent template's.
	Identity string `json:"identity"`
	// Path is the host login folder, for LoginHost.
	Path string `json:"path,omitempty"`
	// Linked reports that this choice created the host login identity; a
	// stored one is reused.
	Linked bool            `json:"linked"`
	Teams  []HostLoginTeam `json:"teams"`
}

// Changed reports whether any team changed.
func (r HostLoginResult) Changed() bool {
	for _, team := range r.Teams {
		if team.State == HostLoginChanged {
			return true
		}
	}
	return r.Linked
}

// hostLoginClient is the daemon client a host choice links the folder with.
type hostLoginClient interface {
	Client
	loginidentity.HostClient
}

// SetHostLogin points the default agent template and majordomo of one
// harness at the host's own login (LoginHost), majordomo at the agent
// template's login (LoginKukeon, issue #2008), or both back at the teams' own
// logins (LoginStandalone) (issue #1878). LoginHost links the host login
// folder first when it is not linked yet: the caller has shown the access
// warning (loginidentity.HostAccessWarning) and had it accepted.
//
// It changes team default, role agent, then team kuke, role majordomo, one
// after the other, and returns what it did to each. A team that already makes
// the choice is unchanged and not re-applied; a team that is not stored, or a
// team default the operator added before it became a system team, is
// skipped. A team that fails does not stop the other one: the error, wrapping
// errdefs.ErrHostLoginChoice, names it, and a rerun completes the choice.
func SetHostLogin(ctx context.Context, opts Options, req HostLoginRequest) (HostLoginResult, error) {
	if err := opts.check(); err != nil {
		return HostLoginResult{}, err
	}
	catalog := req.Catalog
	if catalog == nil {
		var err error
		if catalog, err = connector.Default(); err != nil {
			return HostLoginResult{}, fmt.Errorf("load connector catalog: %w", err)
		}
	}
	conn, err := hostLoginConnector(catalog, req.Connector)
	if err != nil {
		return HostLoginResult{}, err
	}
	name := conn.Metadata.Name
	host := loginidentity.HostVolumeName(name)
	result := HostLoginResult{Connector: name, Mode: req.Mode, Identity: host}
	if req.Command == "" {
		req.Command = "kuke team init --identity " + name + "=" + req.Mode
	}
	choice := loginChoice{host: host}
	switch req.Mode {
	case LoginHost:
		if err = linkHostLogin(ctx, opts, catalog, name, req.Env, &result); err != nil {
			return result, err
		}
	case LoginKukeon, LoginStandalone:
	default:
		return result, fmt.Errorf("%w: login %q for %s: want %s",
			errdefs.ErrHostLoginChoice, req.Mode, name, strings.Join(LoginModes(), ", "))
	}
	// Every mode looks the agent template's login up: host and standalone
	// remove it from majordomo when a kukeon choice set it.
	shared, found, err := sharedLogin(ctx, opts.Client, conn.Spec.Harness)
	switch {
	case err != nil:
		return result, err
	case found:
		choice.shared = shared
	case req.Mode == LoginKukeon:
		return result, fmt.Errorf("%w: the agent template %s is not stored; kuke team init applies it",
			errdefs.ErrHostLoginChoice, templateConfigName(conn.Spec.Harness))
	}
	if req.Mode == LoginKukeon {
		result.Identity = shared.Name
	}
	var failed []string
	for _, target := range HostLoginTargets() {
		team := setTeamLogin(ctx, opts, conn, target, req, choice)
		result.Teams = append(result.Teams, team)
		if team.State == HostLoginFailed {
			failed = append(failed, team.Team+": "+team.Detail)
		}
	}
	if len(failed) > 0 {
		return result, fmt.Errorf("%w to %s; after fixing it, rerun %s",
			errdefs.ErrHostLoginChoice, strings.Join(failed, "; "), req.Command)
	}
	return result, nil
}

// hostLoginConnector finds the connector a request names, by its name or by
// the harness it authenticates, and checks it allows a host login folder.
func hostLoginConnector(catalog *connector.Catalog, name string) (*connector.Connector, error) {
	name = strings.TrimSpace(name)
	conn, ok := catalog.Find(name)
	if !ok {
		conn, ok = catalog.ForHarness(name)
	}
	if !ok {
		return nil, fmt.Errorf("%w: unknown connector %q (connectors: %s)",
			errdefs.ErrConnectorUnknown, name, strings.Join(catalog.Names(), ", "))
	}
	if _, err := loginidentity.HostMethod(conn); err != nil {
		return nil, err
	}
	return conn, nil
}

// linkHostLogin ensures the host login identity of the connector exists,
// linking the invoking user's folder when it does not (issue #1877).
func linkHostLogin(
	ctx context.Context, opts Options, catalog *connector.Catalog, name string, env hostlogin.Env,
	result *HostLoginResult,
) error {
	client, ok := opts.Client.(hostLoginClient)
	if !ok {
		return fmt.Errorf("%w: this kukeond client cannot link a host login folder", errdefs.ErrHostLoginChoice)
	}
	plan, err := loginidentity.PlanLink(ctx, client, catalog, loginidentity.LinkRequest{Connector: name, Env: env})
	if err != nil {
		return err
	}
	result.Path = plan.Found.Dir
	if opts.DryRun {
		return nil
	}
	_, created, err := loginidentity.Link(ctx, client, plan)
	if err != nil {
		return err
	}
	result.Linked = created
	return nil
}

// loginChoice is what a login choice may name: the host login identity, and
// the agent template's login (zero when that Config is not stored).
type loginChoice struct {
	host   string
	shared config.SecretRef
}

// want is the identity a role entry names for mode: the host login identity
// for LoginHost; for LoginKukeon, the agent template's login for majordomo
// and none for the agent template, which keeps its own state volume; none for
// LoginStandalone.
func (c loginChoice) want(mode string, target HostLoginTarget) string {
	switch {
	case mode == LoginHost:
		return c.host
	case mode == LoginKukeon && target.Role == config.MajordomoRole:
		return c.shared.Name + "@" + c.shared.Realm + "/" + c.shared.Space + "/" + c.shared.Stack
	default:
		return ""
	}
}

// owns reports whether an entry's identity is one a login choice set, which
// another choice may remove: the host login identity of realm default, or
// the agent template's login.
func (c loginChoice) owns(value string) bool {
	if sameIdentity(value, c.host) {
		return true
	}
	ref, err := config.ParseIdentity(value, config.DefaultRealm)
	return err == nil && c.shared.Name != "" && ref == c.shared
}

// sharedLogin is the agent template's login of a harness (issue #2008): the
// state volume of the stored Config default-agent-<harness>, scoped as that
// Config; found is false when that Config is not stored.
func sharedLogin(ctx context.Context, client Client, harness string) (config.SecretRef, bool, error) {
	name := templateConfigName(harness)
	configs, err := client.ListConfigs(ctx, config.DefaultRealm, "", "")
	if err != nil {
		return config.SecretRef{}, false, requestError("lookup", "configs", err)
	}
	for _, doc := range configs {
		md := doc.Metadata
		if md.Name == name && md.Labels[api.LabelTeam] == config.DefaultTeamName &&
			md.Labels[api.LabelRole] == config.AgentTemplateRole {
			return config.SecretRef{
				Name: config.SharedLoginVolume(harness), Realm: md.Realm, Space: md.Space, Stack: md.Stack,
			}, true, nil
		}
	}
	return config.SecretRef{}, false, nil
}

// templateConfigName names the agent template Config of a harness.
func templateConfigName(harness string) string {
	return config.DefaultTeamName + "-" + config.AgentTemplateRole + "-" + harness
}

// setTeamLogin makes the choice on one system team's role and re-applies the
// team.
func setTeamLogin(
	ctx context.Context, opts Options, conn *connector.Connector, target HostLoginTarget,
	req HostLoginRequest, choice loginChoice,
) HostLoginTeam {
	out := HostLoginTeam{
		Team: target.Team, Role: target.Role,
		Config: target.Team + "-" + target.Role + "-" + conn.Spec.Harness,
	}
	fail := func(err error) HostLoginTeam {
		out.State, out.Detail = HostLoginFailed, err.Error()
		return out
	}
	record, err := readStored(ctx, opts.Client, target.Team)
	if err != nil {
		return fail(err)
	}
	if record == nil {
		out.State, out.Detail = HostLoginSkipped, "team "+target.Team+" is not stored; kuke team init applies it"
		return out
	}
	if target.Team == config.DefaultTeamName && !config.IsSystemDefaultTeam(record.team) {
		out.State, out.Detail = HostLoginSkipped, userDefaultTeamNote
		return out
	}
	entry, err := roleEntry(record.team, target.Role)
	if err != nil {
		return fail(err)
	}
	if !setLoginChoice(entry, conn.Metadata.Name, choice.want(req.Mode, target), choice.owns) {
		out.State = HostLoginUnchanged
		return out
	}
	if _, err = applyEdited(ctx, opts, record, req.Command); err != nil {
		return fail(err)
	}
	out.State = HostLoginChanged
	return out
}

// setLoginChoice changes a role entry's choice for the connector, and reports
// whether it changed. An identity states the whole choice: the login method
// with that identity. No identity removes one a login choice set (owns) and
// keeps the rest of the entry, so the role's Configs use the team's own state
// volume again; an identity the operator chose is left alone.
func setLoginChoice(entry *config.Role, name, identity string, owns func(string) bool) bool {
	choice, listed := entry.Connectors[name]
	switch {
	case identity != "":
		want := config.ConnectorChoice{Method: intconnector.MethodManual, Identity: identity}
		if listed && choice == want {
			return false
		}
		if entry.Connectors == nil {
			entry.Connectors = map[string]config.ConnectorChoice{}
		}
		entry.Connectors[name] = want
		return true
	default:
		if !listed || !owns(choice.Identity) {
			return false
		}
		choice.Identity = ""
		if choice == (config.ConnectorChoice{}) {
			delete(entry.Connectors, name)
			if len(entry.Connectors) == 0 {
				entry.Connectors = nil
			}
			return true
		}
		entry.Connectors[name] = choice
		return true
	}
}

// sameIdentity reports whether a choice's identity names the host login
// identity of realm default, with or without its scope.
func sameIdentity(value, identity string) bool {
	ref, err := config.ParseIdentity(value, config.DefaultRealm)
	return err == nil && ref.Name == identity && ref.Realm == config.DefaultRealm && ref.Space == ""
}

// applyEdited re-applies an edited stored Team at its recorded commits, as
// kuke team apply -f of the edited declaration would.
func applyEdited(ctx context.Context, opts Options, record *storedRecord, command string) (Outcome, error) {
	defaults, _, err := readDefaults(ctx, opts.Client, record.team.Metadata.Realm)
	if err != nil {
		return Outcome{}, err
	}
	return run(ctx, opts, request{
		command: command, origin: Origin{Kind: OriginStored}, defaults: defaults, team: record.team,
		have: injectedSources(opts.Sources), versions: recordedVersions(record), stored: record,
	})
}

// HostLoginInUse reports whether every stored system team role of a harness
// already uses its host login identity, so `kuke team init` does not suggest
// choosing it again.
func HostLoginInUse(ctx context.Context, client Client, connectorName string) bool {
	identity := loginidentity.HostVolumeName(connectorName)
	for _, target := range HostLoginTargets() {
		record, err := readStored(ctx, client, target.Team)
		if err != nil || record == nil {
			return false
		}
		entry, err := roleEntry(record.team, target.Role)
		if err != nil {
			return false
		}
		choice, ok := entry.Connectors[connectorName]
		if !ok || !sameIdentity(choice.Identity, identity) {
			return false
		}
	}
	return true
}
