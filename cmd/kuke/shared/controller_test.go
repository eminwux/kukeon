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

package shared_test

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/cmd/config"
	"github.com/eminwux/kukeon/cmd/kuke/shared"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// TestDaemonClientFromCmdWarnsOnIgnoredRunPath pins that a daemon-only verb
// warns once on stderr when --run-path is passed, since it acts through
// kukeond at --host whatever the run path says (issue #1979), and stays quiet
// without it.
func TestDaemonClientFromCmdWarnsOnIgnoredRunPath(t *testing.T) {
	previous := viper.Get(config.KUKEON_ROOT_HOST.ViperKey)
	viper.Set(config.KUKEON_ROOT_HOST.ViperKey, "unix://"+filepath.Join(t.TempDir(), "missing.sock"))
	t.Cleanup(func() { viper.Set(config.KUKEON_ROOT_HOST.ViperKey, previous) })

	for _, tc := range []struct {
		name        string
		args        []string
		runPathUsed bool
		warn        bool
	}{
		{name: "explicit run path", args: []string{"--run-path", "/tmp/elsewhere", "cell", "x"}, warn: true},
		{name: "default run path", args: []string{"cell", "x"}, warn: false},
		// A verb that reads --run-path itself (kuke update, kuke daemon logs).
		{
			name: "run path used by the verb", args: []string{"--run-path", "/tmp/elsewhere", "cell", "x"},
			runPathUsed: true, warn: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stderr := &bytes.Buffer{}
			root := &cobra.Command{Use: "kuke", SilenceUsage: true, SilenceErrors: true}
			root.PersistentFlags().String("run-path", "/opt/kukeon", "run path")
			sub := &cobra.Command{
				Use:  "cell",
				Args: cobra.ArbitraryArgs,
				RunE: func(cmd *cobra.Command, _ []string) error {
					// Twice, as a command that dials again would: one warning.
					for range 2 {
						if client, err := shared.DaemonClientFromCmd(cmd); err == nil {
							_ = client.Close()
						}
					}
					return nil
				},
			}
			if tc.runPathUsed {
				sub.Annotations = map[string]string{shared.RunPathUsedAnnotation: "true"}
			}
			root.AddCommand(sub)
			root.SetErr(stderr)
			root.SetOut(&bytes.Buffer{})
			root.SetArgs(tc.args)
			if err := root.Execute(); err != nil {
				t.Fatal(err)
			}
			got := strings.Count(stderr.String(), "--run-path is ignored")
			if tc.warn && got != 1 {
				t.Fatalf("want one warning, got %d:\n%s", got, stderr)
			}
			if !tc.warn && got != 0 {
				t.Fatalf("want no warning, got:\n%s", stderr)
			}
		})
	}
}
