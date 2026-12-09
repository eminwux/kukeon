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

package restart_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/cmd/config"
	restartpkg "github.com/eminwux/kukeon/cmd/kuke/restart"
	kukeshared "github.com/eminwux/kukeon/cmd/kuke/shared"
	"github.com/eminwux/kukeon/cmd/types"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/viper"
)

func TestNewRestartCmdMetadata(t *testing.T) {
	cmd := restartpkg.NewRestartCmd()

	if cmd.Use != "restart [name]" {
		t.Errorf("Use mismatch: got %q want %q", cmd.Use, "restart [name]")
	}
	if !strings.HasPrefix(cmd.Short, "Restart a cell") {
		t.Errorf("Short mismatch: got %q", cmd.Short)
	}
	if !cmd.HasAlias("res") {
		t.Errorf("expected alias %q to be registered", "res")
	}
	if cmd.Args == nil {
		t.Errorf("expected Args validator on positional leaf, got nil")
	}
	for _, f := range []string{"realm", "space", "stack", "selector"} {
		if cmd.Flag(f) == nil {
			t.Errorf("expected flag --%s to be registered", f)
		}
	}
	if cmd.Flag("selector").Shorthand != "l" {
		t.Errorf("expected --selector shorthand -l, got %q", cmd.Flag("selector").Shorthand)
	}
	if cmd.ValidArgsFunction == nil {
		t.Error("expected ValidArgsFunction to be set for cell-name completion")
	}
	if len(cmd.Commands()) != 0 {
		t.Errorf("expected no subcommands on collapsed leaf, got %d", len(cmd.Commands()))
	}
	// The help text must still describe the OutOfSync reconcile contract so
	// operators know `kuke restart` doubles as a reconcile on OutOfSync cells
	// (now via the daemon-side reapply in controller.StartCell — #983).
	if !strings.Contains(cmd.Long, "reconcile") || !strings.Contains(cmd.Long, "OutOfSync") {
		t.Errorf("expected Long help to describe reconcile-on-OutOfSync, got: %s", cmd.Long)
	}
}

func TestRestartCmd(t *testing.T) {
	t.Cleanup(viper.Reset)

	tests := []struct {
		name       string
		args       []string
		setup      func()
		fake       *fakeClient
		wantErr    string
		wantOutput string
		// validate is run after a successful command for additional
		// post-conditions the assertion knobs above don't cover.
		validate func(t *testing.T, f *fakeClient)
	}{
		{
			// Per #983, restart on a Ready cell is unconditionally stop+start.
			// The daemon's controller.StartCell handles the OutOfSync reapply
			// daemon-side, so the CLI no longer branches on OutOfSync — the
			// same stop+start sequence works whether the cell is Synced or
			// OutOfSync.
			name: "ready cell: stop then start",
			args: []string{"c1"},
			setup: func() {
				viper.Set(config.KUKE_RESTART_CELL_REALM.ViperKey, "r1")
				viper.Set(config.KUKE_RESTART_CELL_SPACE.ViperKey, "s1")
				viper.Set(config.KUKE_RESTART_CELL_STACK.ViperKey, "st1")
			},
			fake: &fakeClient{
				getCellFn: func(doc v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
					return kukeonv1.GetCellResult{
						MetadataExists: true,
						Cell: v1beta1.CellDoc{
							Metadata: v1beta1.CellMetadata{Name: doc.Metadata.Name},
							Spec: v1beta1.CellSpec{
								ID:      doc.Metadata.Name,
								RealmID: "r1",
								SpaceID: "s1",
								StackID: "st1",
							},
							Status: v1beta1.CellStatus{State: v1beta1.CellStateReady, OutOfSync: false},
						},
					}, nil
				},
				stopCellFn: func(_ v1beta1.CellDoc) (kukeonv1.StopCellResult, error) {
					return kukeonv1.StopCellResult{}, nil
				},
				startCellFn: func(doc v1beta1.CellDoc) (kukeonv1.StartCellResult, error) {
					return kukeonv1.StartCellResult{Cell: doc, Started: true}, nil
				},
			},
			wantOutput: `Restarted cell "c1" from stack "st1"`,
			validate: func(t *testing.T, f *fakeClient) {
				if f.stopCalls != 1 || f.startCalls != 1 {
					t.Fatalf("want exactly 1 StopCell + 1 StartCell, got stop=%d start=%d",
						f.stopCalls, f.startCalls)
				}
				if f.applyCalls != 0 {
					t.Fatalf("restart must not call ApplyDocuments, got %d calls", f.applyCalls)
				}
				if f.getConfigCnt != 0 || f.getBpCalls != 0 {
					t.Fatalf(
						"restart must not call GetConfig or GetBlueprint (daemon-side reapply owns it now), "+
							"got getConfig=%d getBlueprint=%d",
						f.getConfigCnt, f.getBpCalls,
					)
				}
			},
		},
		{
			// Sanity check: the OutOfSync flag is transparent to the CLI now —
			// stop+start runs unconditionally, and the daemon's StartCell is
			// what re-materialises from the lineage Config.
			name: "outofsync ready cell: stop then start (daemon-side reapply)",
			args: []string{"prod"},
			setup: func() {
				viper.Set(config.KUKE_RESTART_CELL_REALM.ViperKey, "r1")
				viper.Set(config.KUKE_RESTART_CELL_SPACE.ViperKey, "s1")
				viper.Set(config.KUKE_RESTART_CELL_STACK.ViperKey, "st1")
			},
			fake: &fakeClient{
				getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
					return kukeonv1.GetCellResult{
						MetadataExists: true,
						Cell: v1beta1.CellDoc{
							Metadata: v1beta1.CellMetadata{Name: "prod"},
							Spec:     v1beta1.CellSpec{ID: "prod", RealmID: "r1", SpaceID: "s1", StackID: "st1"},
							Status: v1beta1.CellStatus{
								State:           v1beta1.CellStateReady,
								OutOfSync:       true,
								OutOfSyncReason: "spec differs",
							},
						},
					}, nil
				},
				stopCellFn: func(_ v1beta1.CellDoc) (kukeonv1.StopCellResult, error) {
					return kukeonv1.StopCellResult{}, nil
				},
				startCellFn: func(doc v1beta1.CellDoc) (kukeonv1.StartCellResult, error) {
					return kukeonv1.StartCellResult{Cell: doc, Started: true}, nil
				},
			},
			wantOutput: `Restarted cell "prod" from stack "st1"`,
			validate: func(t *testing.T, f *fakeClient) {
				if f.stopCalls != 1 || f.startCalls != 1 {
					t.Fatalf("want exactly 1 StopCell + 1 StartCell, got stop=%d start=%d",
						f.stopCalls, f.startCalls)
				}
				if f.applyCalls != 0 || f.getConfigCnt != 0 || f.getBpCalls != 0 {
					t.Fatalf(
						"OutOfSync reapply lives daemon-side; restart CLI must not call ApplyDocuments/GetConfig/GetBlueprint, "+
							"got apply=%d getConfig=%d getBlueprint=%d",
						f.applyCalls,
						f.getConfigCnt,
						f.getBpCalls,
					)
				}
			},
		},
		{
			name: "stopped cell: equivalent to kuke start",
			args: []string{"c1"},
			setup: func() {
				viper.Set(config.KUKE_RESTART_CELL_REALM.ViperKey, "r1")
				viper.Set(config.KUKE_RESTART_CELL_SPACE.ViperKey, "s1")
				viper.Set(config.KUKE_RESTART_CELL_STACK.ViperKey, "st1")
			},
			fake: &fakeClient{
				getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
					return kukeonv1.GetCellResult{
						MetadataExists: true,
						Cell: v1beta1.CellDoc{
							Metadata: v1beta1.CellMetadata{Name: "c1"},
							Spec:     v1beta1.CellSpec{ID: "c1", RealmID: "r1", SpaceID: "s1", StackID: "st1"},
							Status:   v1beta1.CellStatus{State: v1beta1.CellStateStopped},
						},
					}, nil
				},
				startCellFn: func(doc v1beta1.CellDoc) (kukeonv1.StartCellResult, error) {
					return kukeonv1.StartCellResult{Cell: doc, Started: true}, nil
				},
			},
			wantOutput: `Started cell "c1" from stack "st1"`,
			validate: func(t *testing.T, f *fakeClient) {
				if f.stopCalls != 0 || f.startCalls != 1 {
					t.Fatalf("Stopped restart must call StartCell only, got stop=%d start=%d",
						f.stopCalls, f.startCalls)
				}
			},
		},
		{
			// #1268: Failed is now operator-restartable. From the CLI's view it
			// routes through restartStopped (StartCell only, no stop-first) — the
			// daemon observes the persisted Failed state and recovers it via a
			// recreate-style path. A stop-first would flip Failed -> Stopped and
			// skip that recovery, so this asserts stop=0.
			name: "failed cell: restarts via StartCell (daemon recreate recovery)",
			args: []string{"broken"},
			setup: func() {
				viper.Set(config.KUKE_RESTART_CELL_REALM.ViperKey, "r1")
				viper.Set(config.KUKE_RESTART_CELL_SPACE.ViperKey, "s1")
				viper.Set(config.KUKE_RESTART_CELL_STACK.ViperKey, "st1")
			},
			fake: &fakeClient{
				getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
					return kukeonv1.GetCellResult{
						MetadataExists: true,
						Cell: v1beta1.CellDoc{
							Metadata: v1beta1.CellMetadata{Name: "broken"},
							Spec:     v1beta1.CellSpec{ID: "broken", RealmID: "r1", SpaceID: "s1", StackID: "st1"},
							Status:   v1beta1.CellStatus{State: v1beta1.CellStateFailed},
						},
					}, nil
				},
				startCellFn: func(doc v1beta1.CellDoc) (kukeonv1.StartCellResult, error) {
					return kukeonv1.StartCellResult{Cell: doc, Started: true}, nil
				},
			},
			wantOutput: `Started cell "broken" from stack "st1"`,
			validate: func(t *testing.T, f *fakeClient) {
				if f.stopCalls != 0 || f.startCalls != 1 {
					t.Fatalf("Failed restart must call StartCell only (no stop-first), got stop=%d start=%d",
						f.stopCalls, f.startCalls)
				}
			},
		},
		{
			// #1268: Error (workload crash) re-runs from intact records via
			// restartStopped — StartCell only, no stop-first.
			name: "error cell: restarts via StartCell",
			args: []string{"crashed"},
			setup: func() {
				viper.Set(config.KUKE_RESTART_CELL_REALM.ViperKey, "r1")
				viper.Set(config.KUKE_RESTART_CELL_SPACE.ViperKey, "s1")
				viper.Set(config.KUKE_RESTART_CELL_STACK.ViperKey, "st1")
			},
			fake: &fakeClient{
				getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
					return kukeonv1.GetCellResult{
						MetadataExists: true,
						Cell: v1beta1.CellDoc{
							Metadata: v1beta1.CellMetadata{Name: "crashed"},
							Spec:     v1beta1.CellSpec{ID: "crashed", RealmID: "r1", SpaceID: "s1", StackID: "st1"},
							Status:   v1beta1.CellStatus{State: v1beta1.CellStateError},
						},
					}, nil
				},
				startCellFn: func(doc v1beta1.CellDoc) (kukeonv1.StartCellResult, error) {
					return kukeonv1.StartCellResult{Cell: doc, Started: true}, nil
				},
			},
			wantOutput: `Started cell "crashed" from stack "st1"`,
			validate: func(t *testing.T, f *fakeClient) {
				if f.stopCalls != 0 || f.startCalls != 1 {
					t.Fatalf("Error restart must call StartCell only, got stop=%d start=%d",
						f.stopCalls, f.startCalls)
				}
			},
		},
		{
			// #1318: a Degraded cell (live root/sidecar, a non-root workload
			// down/restarting) recovers via restartStopped — StartCell only, no
			// stop-first. The stop-first would flip it out of Degraded before the
			// daemon's StartCell re-reads it, skipping the recreate recovery arm
			// and leaving the cell stuck at a sticky Error N/N.
			name: "degraded cell: restarts via StartCell (no stop-first)",
			args: []string{"degraded"},
			setup: func() {
				viper.Set(config.KUKE_RESTART_CELL_REALM.ViperKey, "r1")
				viper.Set(config.KUKE_RESTART_CELL_SPACE.ViperKey, "s1")
				viper.Set(config.KUKE_RESTART_CELL_STACK.ViperKey, "st1")
			},
			fake: &fakeClient{
				getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
					return kukeonv1.GetCellResult{
						MetadataExists: true,
						Cell: v1beta1.CellDoc{
							Metadata: v1beta1.CellMetadata{Name: "degraded"},
							Spec:     v1beta1.CellSpec{ID: "degraded", RealmID: "r1", SpaceID: "s1", StackID: "st1"},
							Status:   v1beta1.CellStatus{State: v1beta1.CellStateDegraded},
						},
					}, nil
				},
				startCellFn: func(doc v1beta1.CellDoc) (kukeonv1.StartCellResult, error) {
					return kukeonv1.StartCellResult{Cell: doc, Started: true}, nil
				},
			},
			wantOutput: `Started cell "degraded" from stack "st1"`,
			validate: func(t *testing.T, f *fakeClient) {
				if f.stopCalls != 0 || f.startCalls != 1 {
					t.Fatalf("Degraded restart must call StartCell only (no stop-first), got stop=%d start=%d",
						f.stopCalls, f.startCalls)
				}
			},
		},
		{
			// #1267/#1268: Exited (clean self-exit) re-runs like Stopped.
			name: "exited cell: restarts via StartCell",
			args: []string{"done"},
			setup: func() {
				viper.Set(config.KUKE_RESTART_CELL_REALM.ViperKey, "r1")
				viper.Set(config.KUKE_RESTART_CELL_SPACE.ViperKey, "s1")
				viper.Set(config.KUKE_RESTART_CELL_STACK.ViperKey, "st1")
			},
			fake: &fakeClient{
				getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
					return kukeonv1.GetCellResult{
						MetadataExists: true,
						Cell: v1beta1.CellDoc{
							Metadata: v1beta1.CellMetadata{Name: "done"},
							Spec:     v1beta1.CellSpec{ID: "done", RealmID: "r1", SpaceID: "s1", StackID: "st1"},
							Status:   v1beta1.CellStatus{State: v1beta1.CellStateExited},
						},
					}, nil
				},
				startCellFn: func(doc v1beta1.CellDoc) (kukeonv1.StartCellResult, error) {
					return kukeonv1.StartCellResult{Cell: doc, Started: true}, nil
				},
			},
			wantOutput: `Started cell "done" from stack "st1"`,
			validate: func(t *testing.T, f *fakeClient) {
				if f.stopCalls != 0 || f.startCalls != 1 {
					t.Fatalf("Exited restart must call StartCell only, got stop=%d start=%d",
						f.stopCalls, f.startCalls)
				}
			},
		},
		{
			name: "unknown cell: refused with kuke delete pointer",
			args: []string{"weird"},
			setup: func() {
				viper.Set(config.KUKE_RESTART_CELL_REALM.ViperKey, "r1")
				viper.Set(config.KUKE_RESTART_CELL_SPACE.ViperKey, "s1")
				viper.Set(config.KUKE_RESTART_CELL_STACK.ViperKey, "st1")
			},
			fake: &fakeClient{
				getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
					return kukeonv1.GetCellResult{
						MetadataExists: true,
						Cell: v1beta1.CellDoc{
							Metadata: v1beta1.CellMetadata{Name: "weird"},
							Status:   v1beta1.CellStatus{State: v1beta1.CellStateUnknown},
						},
					}, nil
				},
			},
			wantErr: "kuke delete cell weird",
		},
		{
			name: "pending cell: refused with kuke delete pointer",
			args: []string{"halfborn"},
			setup: func() {
				viper.Set(config.KUKE_RESTART_CELL_REALM.ViperKey, "r1")
				viper.Set(config.KUKE_RESTART_CELL_SPACE.ViperKey, "s1")
				viper.Set(config.KUKE_RESTART_CELL_STACK.ViperKey, "st1")
			},
			fake: &fakeClient{
				getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
					return kukeonv1.GetCellResult{
						MetadataExists: true,
						Cell: v1beta1.CellDoc{
							Metadata: v1beta1.CellMetadata{Name: "halfborn"},
							Status:   v1beta1.CellStatus{State: v1beta1.CellStatePending},
						},
					}, nil
				},
			},
			wantErr: "kuke delete cell halfborn",
		},
		{
			name: "missing cell: returns ErrCellNotFound",
			args: []string{"nope"},
			setup: func() {
				viper.Set(config.KUKE_RESTART_CELL_REALM.ViperKey, "r1")
				viper.Set(config.KUKE_RESTART_CELL_SPACE.ViperKey, "s1")
				viper.Set(config.KUKE_RESTART_CELL_STACK.ViperKey, "st1")
			},
			fake: &fakeClient{
				getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
					return kukeonv1.GetCellResult{MetadataExists: false}, nil
				},
			},
			wantErr: "cell not found",
		},
		{
			name:    "missing realm",
			args:    []string{"c1"},
			wantErr: "realm name is required",
		},
		{
			name: "stop step errors: surfaces and skips start",
			args: []string{"c1"},
			setup: func() {
				viper.Set(config.KUKE_RESTART_CELL_REALM.ViperKey, "r1")
				viper.Set(config.KUKE_RESTART_CELL_SPACE.ViperKey, "s1")
				viper.Set(config.KUKE_RESTART_CELL_STACK.ViperKey, "st1")
			},
			fake: &fakeClient{
				getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
					return kukeonv1.GetCellResult{
						MetadataExists: true,
						Cell: v1beta1.CellDoc{
							Metadata: v1beta1.CellMetadata{Name: "c1"},
							Spec:     v1beta1.CellSpec{ID: "c1", RealmID: "r1", SpaceID: "s1", StackID: "st1"},
							Status:   v1beta1.CellStatus{State: v1beta1.CellStateReady},
						},
					}, nil
				},
				stopCellFn: func(_ v1beta1.CellDoc) (kukeonv1.StopCellResult, error) {
					return kukeonv1.StopCellResult{}, errors.New("boom")
				},
			},
			wantErr: "boom",
		},
		{
			name:    "no name and no selector",
			args:    []string{},
			wantErr: "cell name is required",
		},
		{
			name:    "name and selector are mutually exclusive",
			args:    []string{"c1", "-l", "env=prod"},
			wantErr: "--selector cannot be combined with a resource name",
		},
		{
			name: "selector matching nothing reports no match",
			args: []string{"-l", "env=staging"},
			fake: &fakeClient{
				listCellsFn: func() ([]v1beta1.CellDoc, error) {
					return []v1beta1.CellDoc{
						cellWithLabels("c1", "r1", "s1", "st1", map[string]string{"env": "prod"}),
					}, nil
				},
			},
			wantOutput: "No cells matched the selector.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Cleanup(viper.Reset)
			viper.Reset()
			if tt.setup != nil {
				tt.setup()
			}

			cmd := restartpkg.NewRestartCmd()
			outBuf := &bytes.Buffer{}
			errBuf := &bytes.Buffer{}
			cmd.SetOut(outBuf)
			cmd.SetErr(errBuf)
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			ctx := context.WithValue(context.Background(), types.CtxLogger, logger)
			if tt.fake != nil {
				ctx = context.WithValue(ctx, kukeshared.MockControllerKey{}, kukeonv1.Client(tt.fake))
			}
			cmd.SetContext(ctx)
			cmd.SetArgs(tt.args)

			err := cmd.Execute()
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("want err containing %q, got %v", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantOutput != "" && !strings.Contains(outBuf.String(), tt.wantOutput) {
				t.Errorf("stdout missing %q\nGot:\n%s", tt.wantOutput, outBuf.String())
			}
			if tt.validate != nil {
				tt.validate(t, tt.fake)
			}
		})
	}
}

// TestRestartCmd_RejectsCellSubcommand pins the hard CLI break: the `restart cell <name>` subcommand form
// must fail with cobra's Args-validation error (`accepts at most 1 arg(s), received 2`)
// after the collapse — the verb is now a leaf with `cobra.MaximumNArgs(1)` (a bare
// name or a bare `-l` selector, never two positionals) and no subcommand list, so
// cobra's unknown-command path no longer fires.
func TestRestartCmd_RejectsCellSubcommand(t *testing.T) {
	cmd := restartpkg.NewRestartCmd()
	buf := &bytes.Buffer{}
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{"cell", "c1"})

	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected error invoking removed `restart cell` subcommand, got nil")
	}
}

// TestRestartCmd_SelectorFanOutIndividual pins AC #1: `-l` re-resolves every
// matched cell individually (running the per-cell state machine on each) and
// leaves unmatched cells untouched — only matched cells reach GetCell/StartCell.
func TestRestartCmd_SelectorFanOutIndividual(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Reset()

	fake := &fakeClient{
		listCellsFn: func() ([]v1beta1.CellDoc, error) {
			return []v1beta1.CellDoc{
				cellWithLabels("c1", "r1", "s1", "st1", map[string]string{"env": "prod"}),
				cellWithLabels("c2", "r1", "s1", "st1", map[string]string{"env": "dev"}),
				cellWithLabels("c3", "r2", "s2", "st2", map[string]string{"env": "prod"}),
			}, nil
		},
		// Matched cells are Stopped, so the per-cell path is GetCell → StartCell
		// (the restartStopped branch) — no StopCell needed.
		getCellFn: func(doc v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
			cell := doc
			cell.Status.State = v1beta1.CellStateStopped
			return kukeonv1.GetCellResult{MetadataExists: true, Cell: cell}, nil
		},
		startCellFn: func(doc v1beta1.CellDoc) (kukeonv1.StartCellResult, error) {
			return kukeonv1.StartCellResult{Cell: doc, Started: true}, nil
		},
	}

	cmd := restartpkg.NewRestartCmd()
	outBuf := &bytes.Buffer{}
	cmd.SetOut(outBuf)
	cmd.SetErr(outBuf)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.WithValue(context.Background(), types.CtxLogger, logger)
	ctx = context.WithValue(ctx, kukeshared.MockControllerKey{}, kukeonv1.Client(fake))
	cmd.SetContext(ctx)
	cmd.SetArgs([]string{"-l", "env=prod"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := []string{"c1", "c3"}
	if len(fake.getCellNames) != len(want) {
		t.Fatalf("GetCell called on %v, want %v", fake.getCellNames, want)
	}
	for i, name := range want {
		if fake.getCellNames[i] != name {
			t.Errorf("getCellNames[%d] = %q, want %q (%v)", i, fake.getCellNames[i], name, fake.getCellNames)
		}
	}
	for _, name := range fake.getCellNames {
		if name == "c2" {
			t.Errorf("unmatched cell c2 was reconciled; fan-out must leave it untouched")
		}
	}
	if fake.startCalls != 2 {
		t.Errorf("StartCell called %d times, want 2 (one per matched cell)", fake.startCalls)
	}
}

// fakeClient is a per-test stub kukeonv1.Client. Each RPC is dispatched
// through an optional Fn field; nil means "fail the test if called". Call
// counts let tests assert "restart did not invoke ApplyDocuments / GetConfig
// / GetBlueprint" — the OutOfSync reapply lives daemon-side now (#983), so
// none of those RPCs should fire from the restart CLI.
type fakeClient struct {
	kukeonv1.FakeClient

	getCellFn      func(doc v1beta1.CellDoc) (kukeonv1.GetCellResult, error)
	getConfigFn    func(doc v1beta1.CellConfigDoc) (kukeonv1.GetConfigResult, error)
	getBlueprintFn func(doc v1beta1.CellBlueprintDoc) (kukeonv1.GetBlueprintResult, error)
	stopCellFn     func(doc v1beta1.CellDoc) (kukeonv1.StopCellResult, error)
	startCellFn    func(doc v1beta1.CellDoc) (kukeonv1.StartCellResult, error)
	applyDocsFn    func(rawYAML []byte) (kukeonv1.ApplyDocumentsResult, error)
	listCellsFn    func() ([]v1beta1.CellDoc, error)

	getCellCalls int
	stopCalls    int
	startCalls   int
	getConfigCnt int
	getBpCalls   int
	applyCalls   int
	getCellNames []string
}

func (f *fakeClient) GetCell(_ context.Context, doc v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
	f.getCellCalls++
	f.getCellNames = append(f.getCellNames, doc.Metadata.Name)
	if f.getCellFn == nil {
		return kukeonv1.GetCellResult{}, errors.New("unexpected GetCell call")
	}
	return f.getCellFn(doc)
}

func (f *fakeClient) ListCells(_ context.Context, _, _, _ string) ([]v1beta1.CellDoc, error) {
	if f.listCellsFn == nil {
		return nil, errors.New("unexpected ListCells call")
	}
	return f.listCellsFn()
}

// cellWithLabels builds a minimal CellDoc carrying the given scope and labels
// for selector fan-out tests.
func cellWithLabels(name, realm, space, stack string, labels map[string]string) v1beta1.CellDoc {
	return v1beta1.CellDoc{
		Metadata: v1beta1.CellMetadata{Name: name, Labels: labels},
		Spec: v1beta1.CellSpec{
			ID:      name,
			RealmID: realm,
			SpaceID: space,
			StackID: stack,
		},
	}
}

func (f *fakeClient) GetConfig(_ context.Context, doc v1beta1.CellConfigDoc) (kukeonv1.GetConfigResult, error) {
	f.getConfigCnt++
	if f.getConfigFn == nil {
		return kukeonv1.GetConfigResult{}, errors.New("unexpected GetConfig call")
	}
	return f.getConfigFn(doc)
}

func (f *fakeClient) GetBlueprint(
	_ context.Context,
	doc v1beta1.CellBlueprintDoc,
) (kukeonv1.GetBlueprintResult, error) {
	f.getBpCalls++
	if f.getBlueprintFn == nil {
		return kukeonv1.GetBlueprintResult{}, errors.New("unexpected GetBlueprint call")
	}
	return f.getBlueprintFn(doc)
}

func (f *fakeClient) StopCell(_ context.Context, doc v1beta1.CellDoc) (kukeonv1.StopCellResult, error) {
	f.stopCalls++
	if f.stopCellFn == nil {
		return kukeonv1.StopCellResult{}, errors.New("unexpected StopCell call")
	}
	return f.stopCellFn(doc)
}

func (f *fakeClient) StartCell(_ context.Context, doc v1beta1.CellDoc) (kukeonv1.StartCellResult, error) {
	f.startCalls++
	if f.startCellFn == nil {
		return kukeonv1.StartCellResult{}, errors.New("unexpected StartCell call")
	}
	return f.startCellFn(doc)
}

func (f *fakeClient) ApplyDocuments(_ context.Context, rawYAML []byte) (kukeonv1.ApplyDocumentsResult, error) {
	f.applyCalls++
	if f.applyDocsFn == nil {
		return kukeonv1.ApplyDocumentsResult{}, errors.New("unexpected ApplyDocuments call")
	}
	return f.applyDocsFn(rawYAML)
}

// Sanity guard that the sentinel error in errdefs is still the one we
// reference — if it gets renamed, this fails at compile time rather than
// silently slipping into a string-match assertion.
var _ = errdefs.ErrCellNotFound

// TestRestartCmd_SyncNotices: a restart that returns an Unsyncable cell (issue
// #2007) or a held OutOfSync cell (issue #2003) prints a notice and still
// exits 0.
func TestRestartCmd_SyncNotices(t *testing.T) {
	const renderErr = `referenced blueprint "claude" not found`
	tests := []struct {
		name   string
		status v1beta1.CellStatus
		ann    map[string]string
		want   []string
	}{
		{
			name:   "unsyncable",
			status: v1beta1.CellStatus{OutOfSyncError: renderErr},
			want:   []string{"could not be rendered", renderErr, "stored spec"},
		},
		{
			name:   "held and out of sync",
			status: v1beta1.CellStatus{OutOfSync: true, OutOfSyncReason: "config changed"},
			ann:    map[string]string{v1beta1.AnnotationSyncHold: "true"},
			want:   []string{"is held", "not applied", "kuke unhold c1"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Cleanup(viper.Reset)
			viper.Reset()
			viper.Set(config.KUKE_RESTART_CELL_REALM.ViperKey, "r1")
			viper.Set(config.KUKE_RESTART_CELL_SPACE.ViperKey, "s1")
			viper.Set(config.KUKE_RESTART_CELL_STACK.ViperKey, "st1")
			fake := &fakeClient{
				getCellFn: func(_ v1beta1.CellDoc) (kukeonv1.GetCellResult, error) {
					return kukeonv1.GetCellResult{
						MetadataExists: true,
						Cell: v1beta1.CellDoc{
							Metadata: v1beta1.CellMetadata{Name: "c1"},
							Spec:     v1beta1.CellSpec{ID: "c1", RealmID: "r1", SpaceID: "s1", StackID: "st1"},
							Status:   v1beta1.CellStatus{State: v1beta1.CellStateStopped},
						},
					}, nil
				},
				startCellFn: func(doc v1beta1.CellDoc) (kukeonv1.StartCellResult, error) {
					doc.Metadata.Labels = map[string]string{"kukeon.io/config": "prod"}
					doc.Metadata.Annotations = tt.ann
					doc.Status = tt.status
					return kukeonv1.StartCellResult{Cell: doc, Started: true}, nil
				},
			}

			cmd := restartpkg.NewRestartCmd()
			outBuf := &bytes.Buffer{}
			cmd.SetOut(outBuf)
			cmd.SetErr(&bytes.Buffer{})
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			ctx := context.WithValue(context.Background(), types.CtxLogger, logger)
			ctx = context.WithValue(ctx, kukeshared.MockControllerKey{}, kukeonv1.Client(fake))
			cmd.SetContext(ctx)
			cmd.SetArgs([]string{"c1"})

			if err := cmd.Execute(); err != nil {
				t.Fatalf("restart failed: %v", err)
			}
			for _, want := range tt.want {
				if !strings.Contains(outBuf.String(), want) {
					t.Errorf("output missing %q\nGot:\n%s", want, outBuf.String())
				}
			}
		})
	}
}

// TestRestartCmd_HelpMentionsHold: the help text says a held cell starts on
// its current spec (issue #2003).
func TestRestartCmd_HelpMentionsHold(t *testing.T) {
	long := restartpkg.NewRestartCmd().Long
	for _, want := range []string{"kuke hold", "current spec", "Unsyncable"} {
		if !strings.Contains(long, want) {
			t.Errorf("help text missing %q", want)
		}
	}
}
