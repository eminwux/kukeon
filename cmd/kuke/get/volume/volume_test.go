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

package volume_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	volume "github.com/eminwux/kukeon/cmd/kuke/get/volume"
	kukeshared "github.com/eminwux/kukeon/cmd/kuke/shared"
	"github.com/eminwux/kukeon/cmd/types"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func TestNewVolumeCmd(t *testing.T) {
	t.Cleanup(viper.Reset)

	tests := []struct {
		name       string
		args       []string
		setup      func(t *testing.T, cmd *cobra.Command)
		fake       *fakeClient
		wantErr    string
		wantOutput string
	}{
		{
			// Single-resource get renders YAML to os.Stdout (not the command
			// buffer), so this case only asserts the happy path returns no error.
			name: "get single volume metadata",
			args: []string{"vol1"},
			setup: func(_ *testing.T, cmd *cobra.Command) {
				_ = cmd.Flags().Set("realm", "r1")
				_ = cmd.Flags().Set("space", "s1")
			},
			fake: &fakeClient{
				getVolumeFn: func(doc v1beta1.VolumeDoc) (kukeonv1.GetVolumeResult, error) {
					return kukeonv1.GetVolumeResult{
						Volume:         v1beta1.VolumeDoc{Metadata: doc.Metadata},
						MetadataExists: true,
					}, nil
				},
			},
		},
		{
			name: "get not found surfaces friendly error",
			args: []string{"missing"},
			setup: func(_ *testing.T, cmd *cobra.Command) {
				_ = cmd.Flags().Set("realm", "r1")
			},
			fake: &fakeClient{
				getVolumeFn: func(_ v1beta1.VolumeDoc) (kukeonv1.GetVolumeResult, error) {
					return kukeonv1.GetVolumeResult{}, errdefs.ErrVolumeNotFound
				},
			},
			wantErr: `volume "missing" not found`,
		},
		{
			name: "get not found via MetadataExists=false",
			args: []string{"missing"},
			setup: func(_ *testing.T, cmd *cobra.Command) {
				_ = cmd.Flags().Set("realm", "r1")
			},
			fake: &fakeClient{
				getVolumeFn: func(_ v1beta1.VolumeDoc) (kukeonv1.GetVolumeResult, error) {
					return kukeonv1.GetVolumeResult{MetadataExists: false}, nil
				},
			},
			wantErr: `volume "missing" not found`,
		},
		{
			name: "list empty prints no resources found",
			fake: &fakeClient{
				listVolumesFn: func(_, _, _ string) ([]v1beta1.VolumeDoc, error) {
					return nil, nil
				},
			},
			wantOutput: "No volumes found.",
		},
		{
			name: "list table renders scope columns",
			fake: &fakeClient{
				listVolumesFn: func(_, _, _ string) ([]v1beta1.VolumeDoc, error) {
					return []v1beta1.VolumeDoc{
						{Metadata: v1beta1.VolumeMetadata{Name: "realm-vol", Realm: "default"}},
						{
							Metadata: v1beta1.VolumeMetadata{
								Name:  "stack-vol",
								Realm: "default",
								Space: "s",
								Stack: "st",
							},
						},
					}, nil
				},
			},
			wantOutput: "realm-vol",
		},
		{
			name: "list passes filter scope through",
			setup: func(_ *testing.T, cmd *cobra.Command) {
				_ = cmd.Flags().Set("realm", "default")
				_ = cmd.Flags().Set("space", "team-a")
			},
			fake: &fakeClient{
				listVolumesFn: func(realm, space, _ string) ([]v1beta1.VolumeDoc, error) {
					if realm != "default" || space != "team-a" {
						return nil, errors.New("unexpected filter scope")
					}
					return []v1beta1.VolumeDoc{
						{Metadata: v1beta1.VolumeMetadata{Name: "space-vol", Realm: realm, Space: space}},
					}, nil
				},
			},
			wantOutput: "space-vol",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Cleanup(viper.Reset)

			cmd := volume.NewVolumeCmd()
			buf := &bytes.Buffer{}
			cmd.SetOut(buf)
			cmd.SetErr(buf)

			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			ctx := context.WithValue(context.Background(), types.CtxLogger, logger)
			ctx = context.WithValue(ctx, kukeshared.MockControllerKey{}, kukeonv1.Client(tt.fake))
			cmd.SetContext(ctx)

			if tt.setup != nil {
				tt.setup(t, cmd)
			}

			cmd.SetArgs(tt.args)
			err := cmd.Execute()

			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error containing %q, got %v", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantOutput != "" && !strings.Contains(buf.String(), tt.wantOutput) {
				t.Errorf("output missing %q\nGot:\n%s", tt.wantOutput, buf.String())
			}
		})
	}
}

// TestNewVolumeCmd_NamedSingleRow pins the #1323 kubectl-parity flip: a named
// `kuke get volume <name>` renders a single table row by default, while
// `-o yaml` / `-o json` still emit the full document.
func TestNewVolumeCmd_NamedSingleRow(t *testing.T) {
	t.Cleanup(viper.Reset)

	fake := &fakeClient{
		getVolumeFn: func(doc v1beta1.VolumeDoc) (kukeonv1.GetVolumeResult, error) {
			return kukeonv1.GetVolumeResult{
				Volume:         v1beta1.VolumeDoc{Metadata: doc.Metadata},
				MetadataExists: true,
			}, nil
		},
	}

	run := func(t *testing.T, args ...string) string {
		t.Helper()
		t.Cleanup(viper.Reset)
		cmd := volume.NewVolumeCmd()
		buf := &bytes.Buffer{}
		cmd.SetOut(buf)
		cmd.SetErr(buf)
		ctx := context.WithValue(context.Background(), kukeshared.MockControllerKey{}, kukeonv1.Client(fake))
		cmd.SetContext(ctx)
		cmd.SetArgs(append([]string{"vol1", "--realm", "r1", "--space", "s1"}, args...))
		if err := cmd.Execute(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return buf.String()
	}

	t.Run("default renders single table row", func(t *testing.T) {
		out := run(t)
		for _, col := range []string{"NAME", "REALM", "SPACE", "STACK"} {
			if !strings.Contains(out, col) {
				t.Errorf("named default missing column %q; got:\n%s", col, out)
			}
		}
		if !strings.Contains(out, "vol1") {
			t.Errorf("expected single row carrying name; got:\n%s", out)
		}
		if strings.Contains(out, "metadata:") {
			t.Errorf("named default must not emit the full document; got:\n%s", out)
		}
	})

	t.Run("-o wide renders a single row", func(t *testing.T) {
		out := run(t, "-o", "wide")
		if !strings.Contains(out, "NAME") || !strings.Contains(out, "vol1") {
			t.Errorf("named wide should render the single row; got:\n%s", out)
		}
		if strings.Contains(out, "metadata:") {
			t.Errorf("named wide must not emit the full document; got:\n%s", out)
		}
	})

	t.Run("-o yaml emits the full document", func(t *testing.T) {
		out := run(t, "-o", "yaml")
		if !strings.Contains(out, "metadata:") {
			t.Errorf("-o yaml should emit the document; got:\n%s", out)
		}
	})

	t.Run("-o json emits the full document", func(t *testing.T) {
		out := run(t, "-o", "json")
		if !strings.Contains(out, "\"metadata\"") {
			t.Errorf("-o json should emit the document; got:\n%s", out)
		}
	})
}

type fakeClient struct {
	kukeonv1.FakeClient

	getVolumeFn   func(doc v1beta1.VolumeDoc) (kukeonv1.GetVolumeResult, error)
	listVolumesFn func(realm, space, stack string) ([]v1beta1.VolumeDoc, error)
}

func (f *fakeClient) GetVolume(_ context.Context, doc v1beta1.VolumeDoc) (kukeonv1.GetVolumeResult, error) {
	if f.getVolumeFn == nil {
		return kukeonv1.GetVolumeResult{}, errors.New("unexpected GetVolume call")
	}
	return f.getVolumeFn(doc)
}

func (f *fakeClient) ListVolumes(
	_ context.Context,
	realm, space, stack string,
) ([]v1beta1.VolumeDoc, error) {
	if f.listVolumesFn == nil {
		return nil, errors.New("unexpected ListVolumes call")
	}
	return f.listVolumesFn(realm, space, stack)
}

// TestNewVolumeCmd_ListOutputShape pins the #1375 output contract: a list query
// always emits a top-level array, including the empty (nil-slice) case that
// Go's JSON encoder would otherwise render as null.
func TestNewVolumeCmd_ListOutputShape(t *testing.T) {
	t.Cleanup(viper.Reset)

	run := func(t *testing.T, list func(_, _, _ string) ([]v1beta1.VolumeDoc, error), args ...string) string {
		t.Helper()
		t.Cleanup(viper.Reset)
		cmd := volume.NewVolumeCmd()
		buf := &bytes.Buffer{}
		cmd.SetOut(buf)
		cmd.SetErr(buf)
		fake := &fakeClient{listVolumesFn: list}
		ctx := context.WithValue(context.Background(), kukeshared.MockControllerKey{}, kukeonv1.Client(fake))
		cmd.SetContext(ctx)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return buf.String()
	}
	empty := func(_, _, _ string) ([]v1beta1.VolumeDoc, error) { return nil, nil }

	t.Run("-o json empty list emits []", func(t *testing.T) {
		if out := strings.TrimSpace(run(t, empty, "-o", "json")); out != "[]" {
			t.Errorf("empty list JSON = %q, want []", out)
		}
	})

	t.Run("-o json empty filter result emits []", func(t *testing.T) {
		out := strings.TrimSpace(run(t, empty, "-o", "json", "--realm", "r1", "--space", "s1", "--stack", "st1"))
		if out != "[]" {
			t.Errorf("empty filtered JSON = %q, want []", out)
		}
	})

	t.Run("-o yaml empty list emits []", func(t *testing.T) {
		if out := strings.TrimSpace(run(t, empty, "-o", "yaml")); out != "[]" {
			t.Errorf("empty list YAML = %q, want []", out)
		}
	})

	t.Run("-o json populated list emits an array", func(t *testing.T) {
		populated := func(_, _, _ string) ([]v1beta1.VolumeDoc, error) {
			return []v1beta1.VolumeDoc{
				{Metadata: v1beta1.VolumeMetadata{Name: "a", Realm: "r1"}},
				{Metadata: v1beta1.VolumeMetadata{Name: "b", Realm: "r1"}},
			}, nil
		}
		out := run(t, populated, "-o", "json")
		var items []map[string]any
		if err := json.Unmarshal([]byte(out), &items); err != nil {
			t.Fatalf("populated list JSON is not an array: %v\n%s", err, out)
		}
		if len(items) != 2 {
			t.Errorf("populated list JSON has %d items, want 2; got:\n%s", len(items), out)
		}
	})
}

// TestNewVolumeCmd_WideShowsConnector: `-o wide` adds the login-identity
// columns — the connector and method a Volume is tagged with and its login
// state — and `-o yaml` carries them in spec and status (#1685).
func TestNewVolumeCmd_WideShowsConnector(t *testing.T) {
	t.Cleanup(viper.Reset)

	fake := &fakeClient{
		getVolumeFn: func(doc v1beta1.VolumeDoc) (kukeonv1.GetVolumeResult, error) {
			return kukeonv1.GetVolumeResult{
				Volume: v1beta1.VolumeDoc{
					Metadata: doc.Metadata,
					Spec:     v1beta1.VolumeSpec{Connector: "agent", Method: "login", LoginMarker: "auth.json"},
					Status:   v1beta1.VolumeStatus{Login: &v1beta1.LoginStatus{State: v1beta1.LoginStateLoggedIn}},
				},
				MetadataExists: true,
			}, nil
		},
	}
	run := func(t *testing.T, args ...string) string {
		t.Helper()
		t.Cleanup(viper.Reset)
		cmd := volume.NewVolumeCmd()
		buf := &bytes.Buffer{}
		cmd.SetOut(buf)
		cmd.SetErr(buf)
		cmd.SetContext(context.WithValue(context.Background(), kukeshared.MockControllerKey{}, kukeonv1.Client(fake)))
		cmd.SetArgs(append([]string{"vol1", "--realm", "r1"}, args...))
		if err := cmd.Execute(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return buf.String()
	}

	wide := run(t, "-o", "wide")
	for _, want := range []string{"CONNECTOR", "METHOD", "LOGIN", "agent", "login", "logged in"} {
		if !strings.Contains(wide, want) {
			t.Errorf("-o wide lacks %q; got:\n%s", want, wide)
		}
	}
	if table := run(t); strings.Contains(table, "CONNECTOR") {
		t.Errorf("the default table must not grow the wide columns; got:\n%s", table)
	}
	yamlOut := run(t, "-o", "yaml")
	for _, want := range []string{"connector: agent", "method: login", "state: logged in"} {
		if !strings.Contains(yamlOut, want) {
			t.Errorf("-o yaml lacks %q; got:\n%s", want, yamlOut)
		}
	}
}
