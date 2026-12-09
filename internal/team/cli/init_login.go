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

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/eminwux/kukeon/internal/connector/hostlogin"
	"github.com/eminwux/kukeon/internal/connector/loginidentity"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/team/initialize"
	"github.com/eminwux/kukeon/pkg/team/connector"
)

// The login choice of `kuke team init` (issues #1878, #2008): init reports
// the logins it finds on this host and never chooses one; --identity H=host
// chooses it, after --yes accepts the access warning, and --identity H=kukeon
// points majordomo at the agent template's login.

// loginChoice is one --identity value.
type loginChoice struct {
	connector, mode string
}

// parseLoginChoices reads the --identity values, `CONNECTOR=host`,
// `CONNECTOR=kukeon` or `CONNECTOR=standalone`.
func parseLoginChoices(values []string) ([]loginChoice, error) {
	var out []loginChoice
	seen := map[string]bool{}
	for _, value := range values {
		name, mode, ok := strings.Cut(strings.TrimSpace(value), "=")
		name, mode = strings.TrimSpace(name), strings.TrimSpace(mode)
		if !ok || name == "" || !initialize.ValidLoginMode(mode) {
			return nil, fmt.Errorf("%w: --identity %q: want CONNECTOR=%s, as claude=%s",
				errdefs.ErrHostLoginChoice, value, strings.Join(initialize.LoginModes(), "|"),
				initialize.LoginHost)
		}
		if seen[name] {
			return nil, fmt.Errorf("%w: --identity names %s twice", errdefs.ErrHostLoginChoice, name)
		}
		seen[name] = true
		out = append(out, loginChoice{connector: name, mode: mode})
	}
	return out, nil
}

// confirmHostChoices shows the access warning for each host choice and
// refuses them without --yes: init never waits for input.
func confirmHostChoices(w io.Writer, choices []loginChoice, yes bool) error {
	var hosts []string
	for _, choice := range choices {
		if choice.mode == initialize.LoginHost {
			hosts = append(hosts, choice.connector)
		}
	}
	if len(hosts) == 0 {
		return nil
	}
	if _, err := fmt.Fprintf(w, "Using this host's %s login: %s\n", strings.Join(hosts, " and "),
		loginidentity.HostAccessWarning); err != nil {
		return err
	}
	if yes {
		return nil
	}
	return fmt.Errorf("%w: pass --yes to accept it; kuke team init never asks", errdefs.ErrHostLinkUnconfirmed)
}

// applyLoginChoices makes each choice on the system teams and prints what it
// did to each team.
func applyLoginChoices(
	ctx context.Context, w io.Writer, opts initialize.Options, env hostlogin.Env, choices []loginChoice,
) error {
	var errs []error
	for _, choice := range choices {
		result, err := initialize.SetHostLogin(ctx, opts, initialize.HostLoginRequest{
			Connector: choice.connector, Mode: choice.mode, Env: env,
			Command: "kuke team init --identity " + choice.connector + "=" + choice.mode,
		})
		if printErr := printLoginChoice(w, result); printErr != nil {
			return printErr
		}
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func printLoginChoice(w io.Writer, result initialize.HostLoginResult) error {
	p := &printer{w: w}
	if result.Connector == "" {
		return nil
	}
	if result.Linked {
		p.linef("Linked %s as login identity %s.", result.Path, result.Identity)
	}
	what := loginWords(result)
	for _, team := range result.Teams {
		switch team.State {
		case initialize.HostLoginChanged:
			p.linef("%s: changed; team %s, role %s now uses %s.", team.Config, team.Team, team.Role, what)
		case initialize.HostLoginUnchanged:
			p.linef("%s: unchanged; it already uses %s.", team.Config, what)
		case initialize.HostLoginSkipped:
			p.linef("%s: skipped; %s.", team.Config, team.Detail)
		default:
			p.linef("%s: not changed; %s", team.Config, team.Detail)
		}
	}
	return p.err
}

// loginWords says which login a team's role uses after a choice.
func loginWords(result initialize.HostLoginResult) string {
	switch result.Mode {
	case initialize.LoginHost:
		return "this host's login (" + result.Identity + ")"
	case initialize.LoginKukeon:
		return "the kukeon login (" + result.Identity + ")"
	default:
		return "its own login (log in separately)"
	}
}

// reportHostLogins prints each usable host login init found, with the
// command that selects it (issue #1878), in the style of the git identity
// note. A harness with no usable login, one an --identity of this run names
// and one the system teams already use print nothing.
func reportHostLogins(
	ctx context.Context, w io.Writer, client initialize.Client, env hostlogin.Env, choices []loginChoice,
) error {
	catalog, err := connector.Default()
	if err != nil {
		return nil //nolint:nilerr // the report is a hint; init already succeeded
	}
	if env.Getuid == nil {
		env = hostlogin.SystemEnv()
	}
	prefix := ""
	if env.Getuid() == 0 && strings.TrimSpace(env.Getenv("SUDO_USER")) != "" {
		prefix = "sudo "
	}
	p := &printer{w: w}
	for _, login := range loginidentity.DetectHostLogins(catalog, env) {
		if !login.Found || chosen(choices, login) || initialize.HostLoginInUse(ctx, client, login.Connector) {
			continue
		}
		p.linef("Note: found %s in %s. To use it for the default agent template and majordomo "+
			"instead of logging in to kukeon: %skuke team init --identity %s=%s",
			login.Login, login.Path, prefix, login.Connector, initialize.LoginHost)
	}
	return p.err
}

func chosen(choices []loginChoice, login loginidentity.HostLogin) bool {
	for _, choice := range choices {
		if choice.connector == login.Connector || choice.connector == login.Harness {
			return true
		}
	}
	return false
}
