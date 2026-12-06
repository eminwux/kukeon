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

package connector

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	kukeshared "github.com/eminwux/kukeon/cmd/kuke/shared"
	"github.com/eminwux/kukeon/internal/connector/hostlogin"
	"github.com/eminwux/kukeon/internal/connector/loginidentity"
	"github.com/eminwux/kukeon/internal/errdefs"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/connector"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// MockHostEnvKey injects the hostlogin.Env `kuke connector link` resolves the
// invoking user's home with, for tests.
type MockHostEnvKey struct{}

// MockInteractiveKey makes `kuke connector link` treat its input as a
// terminal (true) or not (false), for tests.
type MockInteractiveKey struct{}

func newLinkCmd(catalog *connector.Catalog) *cobra.Command {
	var realm, space, stack, path string
	var yes bool
	cmd := &cobra.Command{
		Use:   "link CONNECTOR [NAME]",
		Short: "Use this host's own login folder as a login identity",
		Long: "Turn the login folder a harness keeps on this host into a login identity: a Volume\n" +
			"that points at the folder instead of a directory kukeon owns. Nothing is copied;\n" +
			"cells that select the identity mount the folder itself.\n\n" +
			"The folder is the invoking user's (" + hostFolders(catalog) + "), also under sudo, or\n" +
			"--path. It must hold a login: a Claude subscription login in .credentials.json, or a\n" +
			"Codex ChatGPT login in auth.json. kuke must run on the daemon's host.\n\n" +
			"The identity is assigned to nothing. Select it with connectors.<name>.identity on a\n" +
			"team or role, with STATE_VOLUME on a Config, or with --connector on a cell; only a\n" +
			"role that declares spec.hostIdentity can use it, and its cells must run as the\n" +
			"folder's owner.\n\n" +
			"NAME defaults to host-<connector>.",
		Example: "  kuke connector link claude\n" +
			"  kuke connector link codex --path /home/me/.codex-work codex-work",
		Args:          cobra.RangeArgs(1, 2), //nolint:mnd // CONNECTOR and an optional NAME
		SilenceUsage:  true,
		SilenceErrors: false,
		RunE: func(cmd *cobra.Command, args []string) error {
			req := loginidentity.LinkRequest{
				Connector: args[0], Path: path,
				Volume: v1beta1.VolumeRef{Realm: realm, Space: space, Stack: stack},
			}
			if len(args) > 1 {
				req.Volume.Name = args[1]
			}
			if env, ok := cmd.Context().Value(MockHostEnvKey{}).(hostlogin.Env); ok {
				req.Env = env
			}
			return runLink(cmd, catalog, req, yes)
		},
	}
	cmd.Flags().StringVar(&path, "path", "", "Login folder to link (default: the harness's folder in your home)")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false,
		"Accept the access warning without a prompt (required when the input is not a terminal)")
	cmd.Flags().StringVar(&realm, "realm", "", "Realm of the identity (default \"default\")")
	cmd.Flags().StringVar(&space, "space", "", "Space of the identity; empty scopes it to the realm")
	cmd.Flags().StringVar(&stack, "stack", "", "Stack of the identity; needs --space")
	return cmd
}

func runLink(cmd *cobra.Command, catalog *connector.Catalog, req loginidentity.LinkRequest, yes bool) error {
	client, err := kukeshared.ResolveClient(cmd, kukeshared.DaemonOnly)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()

	plan, err := loginidentity.PlanLink(cmd.Context(), client, catalog, req)
	if err != nil {
		return err
	}
	ref := v1beta1.VolumeRef(plan.Volume.Metadata)
	where := loginidentity.IdentityKey(ref)
	errOut := cmd.ErrOrStderr()
	if plan.Exists {
		fmt.Fprintf(errOut, "Login identity %s already points at %s.\n", where, plan.Found.Dir)
		return nil
	}
	fmt.Fprintf(errOut, "Found %s in %s (user ID %d).\n", plan.Found.Reason, plan.Found.Dir, plan.Found.UID)
	fmt.Fprintf(errOut, "\n%s\n\n", loginidentity.HostAccessWarning)
	if !yes {
		if !interactive(cmd) {
			return fmt.Errorf("%w: pass --yes to accept it when the input is not a terminal",
				errdefs.ErrHostLinkUnconfirmed)
		}
		ok, askErr := ask(cmd.InOrStdin(), errOut,
			fmt.Sprintf("Link %s as login identity %s? (yes/no) ", plan.Found.Dir, where))
		if askErr != nil {
			return askErr
		}
		if !ok {
			return errdefs.ErrHostLinkUnconfirmed
		}
	}
	if _, _, err = loginidentity.Link(cmd.Context(), client, plan); err != nil {
		return err
	}
	cmd.Printf("Linked %s as login identity %s (connector %s).\n", plan.Found.Dir, where, plan.Volume.Spec.Connector)
	return nil
}

// interactive reports whether the command's input is a terminal.
func interactive(cmd *cobra.Command) bool {
	if mock, ok := cmd.Context().Value(MockInteractiveKey{}).(bool); ok {
		return mock
	}
	f, ok := cmd.InOrStdin().(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

// ask prints prompt until the answer is yes or no; an empty answer is no.
func ask(in io.Reader, out io.Writer, prompt string) (bool, error) {
	reader := bufio.NewReader(in)
	for {
		fmt.Fprint(out, prompt)
		line, err := reader.ReadString('\n')
		if err != nil && (line == "" || err != io.EOF) {
			if err == io.EOF {
				return false, nil
			}
			return false, fmt.Errorf("read confirmation: %w", err)
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "yes", "y":
			return true, nil
		case "no", "n", "":
			return false, nil
		}
		if err == io.EOF {
			return false, nil
		}
	}
}

// hostFolders lists the host folders the catalog's connectors allow, as
// `~/.claude for claude`.
func hostFolders(catalog *connector.Catalog) string {
	var out []string
	for i := range catalog.Connectors {
		conn := &catalog.Connectors[i]
		if method, err := loginidentity.HostMethod(conn); err == nil {
			out = append(out, "~/"+method.Host.Dir+" for "+conn.Metadata.Name)
		}
	}
	if len(out) == 0 {
		return "no connector allows one"
	}
	return strings.Join(out, ", ")
}
