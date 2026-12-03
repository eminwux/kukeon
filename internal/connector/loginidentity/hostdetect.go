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
	"github.com/eminwux/kukeon/internal/connector/hostlogin"
	"github.com/eminwux/kukeon/pkg/team/connector"
)

// HostLogin is what detection found for one connector that allows a host
// login folder (issue #1878): `kuke team init` reports it, and Getting
// started offers it. It never carries credential contents.
type HostLogin struct {
	// Connector is the connector's name, which is also the harness it
	// authenticates (claude, codex).
	Connector string `json:"connector"`
	// Harness is the harness the connector authenticates.
	Harness string `json:"harness"`
	// Title names the connector, as `Claude`.
	Title string `json:"title,omitempty"`
	// Identity is the name of the host login identity a choice of host
	// creates or reuses: host-<connector>.
	Identity string `json:"identity"`
	// Found reports a usable login: a login of the kind the connector needs,
	// in a folder a user other than root owns.
	Found bool `json:"found"`
	// Path is the folder, absolute and with symlinks resolved, when it could
	// be resolved.
	Path string `json:"path,omitempty"`
	// Login names the login that was found, as `a Claude subscription login`.
	Login string `json:"login,omitempty"`
	// Reason says why no usable login was found.
	Reason string `json:"reason,omitempty"`
}

// DetectHostLogins looks for a login in the invoking user's home for every
// connector of the catalog that allows a host login folder, in catalog order
// (issue #1878). The zero Env reads this process; under sudo it is the
// invoking user's home, never root's. A home that cannot be told apart, an
// empty folder, an invalid login file, another kind of credential and a
// folder root owns are each reported with Found false and a reason.
func DetectHostLogins(catalog *connector.Catalog, env hostlogin.Env) []HostLogin {
	if catalog == nil {
		return nil
	}
	if env.Getuid == nil {
		env = hostlogin.SystemEnv()
	}
	var out []HostLogin
	for i := range catalog.Connectors {
		conn := &catalog.Connectors[i]
		method, err := HostMethod(conn)
		if err != nil {
			continue
		}
		out = append(out, detectHostLogin(conn, method, env))
	}
	return out
}

func detectHostLogin(conn *connector.Connector, method connector.Method, env hostlogin.Env) HostLogin {
	login := HostLogin{
		Connector: conn.Metadata.Name, Harness: conn.Spec.Harness, Title: conn.Spec.Title,
		Identity: HostVolumeName(conn.Metadata.Name),
	}
	found, err := hostlogin.Detect(hostlogin.Request{
		Connector: conn.Metadata.Name, Marker: method.Login.Marker, Dir: method.Host.Dir,
		Rule: HostRule(method),
	}, env)
	if err != nil {
		login.Reason = err.Error()
		return login
	}
	login.Path = found.Dir
	switch {
	case !found.Found:
		login.Reason = found.Reason
	case found.UID <= 0:
		login.Reason = found.Dir + " is owned by root, and a cell that runs as root cannot use it"
	default:
		login.Found, login.Login = true, found.Reason
	}
	return login
}
