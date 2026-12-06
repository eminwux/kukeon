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

// Package scopedverb builds the `kuke delete <kind>` and `kuke purge <kind>`
// leaves of the scoped kinds: a name positional plus the --realm, --space,
// --stack and --cell flags that place it. The builder owns the flag plumbing
// (the flags, their viper bindings and completions, reading them back and
// the client); each leaf supplies only the call and what it prints.
package scopedverb

import (
	"fmt"
	"strings"

	"github.com/eminwux/kukeon/cmd/config"
	kukeshared "github.com/eminwux/kukeon/cmd/kuke/shared"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// Verb is `kuke delete` or `kuke purge`.
type Verb struct {
	// defaultScope makes a scope flag left empty fall back to its
	// default; without it the flag is required.
	defaultScope bool
	// mode is how the verb reaches the controller.
	mode    kukeshared.ClientMode
	cascade *config.Var
	force   *config.Var
}

//nolint:gochecknoglobals // the two verbs are fixed descriptions
var (
	// Delete is `kuke delete`: it always acts through kukeond, and a scope
	// flag left empty falls back to its default.
	Delete = Verb{
		defaultScope: true,
		mode:         kukeshared.DaemonOnly,
		cascade:      &config.KUKE_DELETE_CASCADE,
		force:        &config.KUKE_DELETE_FORCE,
	}
	// Purge is `kuke purge`: it may run the controller in process, and every
	// scope flag is required.
	Purge = Verb{
		mode:    kukeshared.Promotable,
		cascade: &config.KUKE_PURGE_CASCADE,
		force:   &config.KUKE_PURGE_FORCE,
	}
)

// CascadeFromViper reads the verb's cascade setting from viper.
func (v Verb) CascadeFromViper() bool {
	return viper.GetBool(v.cascade.ViperKey)
}

// ForceFromViper reads the verb's force setting from viper.
func (v Verb) ForceFromViper() bool {
	return viper.GetBool(v.force.ViperKey)
}

// ParseCascadeFlag reads the persistent --cascade flag from the command.
func ParseCascadeFlag(cmd *cobra.Command) bool {
	cascade, _ := cmd.Flags().GetBool("cascade")
	return cascade
}

// ParseForceFlag reads the --force flag from the command.
func ParseForceFlag(cmd *cobra.Command) bool {
	force, _ := cmd.Flags().GetBool("force")
	return force
}

// Scope is the realm, space, stack and cell the scope flags resolved to; the
// levels a kind has no flag for stay empty.
type Scope struct {
	Realm string
	Space string
	Stack string
	Cell  string
}

// Request is what a leaf acts on: the named resource, where it lives, and the
// verb's --force and --cascade.
type Request struct {
	Scope

	Name    string
	Force   bool
	Cascade bool
}

// Kind describes one `kuke delete <kind>` or `kuke purge <kind>` leaf.
type Kind struct {
	Verb Verb
	// Name is the kind as the command and its flag help spell it, e.g.
	// "space".
	Name    string
	Aliases []string
	Short   string
	Long    string
	// Scope is the variable each scope flag binds, outermost first: --realm,
	// then --space, --stack and --cell. Its length is how many flags the
	// leaf has.
	Scope []*config.Var
	// Bound marks a kind bound to a scope rather than owned by one (Volume,
	// Secret, CellConfig, CellBlueprint): only --realm is required, and each
	// flag reads through its variable's ValueOrDefault.
	Bound bool
	// ValidArgs completes the name positional.
	ValidArgs func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective)
	// Run acts on the resource through client and prints the outcome.
	Run func(cmd *cobra.Command, client kukeonv1.Client, req Request) error
}

// level is one scope coordinate.
type level struct {
	flag     string
	title    string
	required error
	complete func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective)
}

//nolint:gochecknoglobals // the scope levels are a fixed table
var levels = []level{
	{flag: "realm", title: "Realm", required: errdefs.ErrRealmNameRequired, complete: config.CompleteRealmNames},
	{flag: "space", title: "Space", required: errdefs.ErrSpaceNameRequired, complete: config.CompleteSpaceNames},
	{flag: "stack", title: "Stack", required: errdefs.ErrStackNameRequired, complete: config.CompleteStackNames},
	{flag: "cell", title: "Cell", complete: config.CompleteCellNames},
}

// New builds the leaf k describes.
func New(k Kind) *cobra.Command {
	cmd := &cobra.Command{
		Use:           k.Name + " [name]",
		Aliases:       k.Aliases,
		Short:         k.Short,
		Long:          k.Long,
		Args:          cobra.ExactArgs(1),
		SilenceUsage:  true,
		SilenceErrors: false,
		RunE: func(cmd *cobra.Command, args []string) error {
			req := Request{Name: strings.TrimSpace(args[0])}
			coords := []*string{&req.Realm, &req.Space, &req.Stack, &req.Cell}
			for i, v := range k.Scope {
				value, err := k.resolve(levels[i], i, v)
				if err != nil {
					return err
				}
				*coords[i] = value
			}
			req.Force = ParseForceFlag(cmd)
			req.Cascade = ParseCascadeFlag(cmd)

			client, err := kukeshared.ResolveClient(cmd, k.Verb.mode)
			if err != nil {
				return err
			}
			defer func() { _ = client.Close() }()
			return k.Run(cmd, client, req)
		},
	}

	for i, v := range k.Scope {
		lv := levels[i]
		usage := fmt.Sprintf("%s that owns the %s", lv.title, k.Name)
		if k.Bound {
			usage = fmt.Sprintf("%s the %s is bound to", lv.title, k.Name)
		}
		cmd.Flags().String(lv.flag, "", usage)
		_ = viper.BindPFlag(v.ViperKey, cmd.Flags().Lookup(lv.flag))
		_ = cmd.RegisterFlagCompletionFunc(lv.flag, lv.complete)
	}
	cmd.ValidArgsFunction = k.ValidArgs

	return cmd
}

// resolve reads the scope coordinate at index i of the leaf's flags from v.
func (k Kind) resolve(lv level, i int, v *config.Var) (string, error) {
	if k.Bound {
		value := strings.TrimSpace(v.ValueOrDefault())
		if value == "" && i == 0 {
			return "", fmt.Errorf("%w (--%s)", lv.required, lv.flag)
		}
		return value, nil
	}
	if value := strings.TrimSpace(viper.GetString(v.ViperKey)); value != "" {
		return value, nil
	}
	if k.Verb.defaultScope {
		return strings.TrimSpace(v.ValueOrDefault()), nil
	}
	return "", fmt.Errorf("%w (--%s)", lv.required, lv.flag)
}
