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

package hold_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/cmd/config"
	holdpkg "github.com/eminwux/kukeon/cmd/kuke/hold"
	kukeshared "github.com/eminwux/kukeon/cmd/kuke/shared"
	"github.com/eminwux/kukeon/cmd/types"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

type fakeClient struct {
	kukeonv1.FakeClient

	setFn func(req kukeonv1.SetSyncHoldRequest) (kukeonv1.SetSyncHoldResult, error)
	calls []kukeonv1.SetSyncHoldRequest
}

func (f *fakeClient) SetSyncHold(
	_ context.Context,
	req kukeonv1.SetSyncHoldRequest,
) (kukeonv1.SetSyncHoldResult, error) {
	f.calls = append(f.calls, req)
	return f.setFn(req)
}

func execute(t *testing.T, cmd *cobra.Command, fake *fakeClient, args ...string) (string, error) {
	t.Helper()
	buf := &bytes.Buffer{}
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.WithValue(context.Background(), types.CtxLogger, logger)
	ctx = context.WithValue(ctx, kukeshared.MockControllerKey{}, kukeonv1.Client(fake))
	cmd.SetContext(ctx)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return buf.String(), err
}

func TestHoldCmd(t *testing.T) {
	for _, tc := range []struct {
		name    string
		newCmd  func() *cobra.Command
		hold    bool
		changed bool
		want    string
	}{
		{name: "hold", newCmd: holdpkg.NewHoldCmd, hold: true, changed: true, want: `Held cell "c1"`},
		{name: "hold again", newCmd: holdpkg.NewHoldCmd, hold: true, want: `Cell "c1" is already held`},
		{name: "unhold", newCmd: holdpkg.NewUnholdCmd, changed: true, want: `Released cell "c1"`},
		{name: "unhold again", newCmd: holdpkg.NewUnholdCmd, want: `Cell "c1" is not held`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(viper.Reset)
			viper.Reset()
			fake := &fakeClient{setFn: func(req kukeonv1.SetSyncHoldRequest) (kukeonv1.SetSyncHoldResult, error) {
				return kukeonv1.SetSyncHoldResult{Held: req.Hold, Changed: tc.changed}, nil
			}}
			out, err := execute(t, tc.newCmd(), fake, "c1", "--realm", "r1", "--space", "s1", "--stack", "st1")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !strings.Contains(out, tc.want) {
				t.Errorf("output = %q, want %q", out, tc.want)
			}
			want := kukeonv1.SetSyncHoldRequest{
				Target: kukeonv1.SyncHoldTarget{Name: "c1", Realm: "r1", Space: "s1", Stack: "st1"},
				Hold:   tc.hold,
			}
			if len(fake.calls) != 1 || fake.calls[0] != want {
				t.Errorf("SetSyncHold calls = %+v, want [%+v]", fake.calls, want)
			}
		})
	}
}

// TestHoldCmd_DefaultScope: without flags the cell is looked up in the
// default realm, space and stack, as `kuke start` does.
func TestHoldCmd_DefaultScope(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Reset()
	viper.Set(config.KUKE_HOLD_CELL_REALM.ViperKey, "default")
	viper.Set(config.KUKE_HOLD_CELL_SPACE.ViperKey, "default")
	viper.Set(config.KUKE_HOLD_CELL_STACK.ViperKey, "default")
	fake := &fakeClient{setFn: func(req kukeonv1.SetSyncHoldRequest) (kukeonv1.SetSyncHoldResult, error) {
		return kukeonv1.SetSyncHoldResult{Held: req.Hold, Changed: true}, nil
	}}
	if _, err := execute(t, holdpkg.NewHoldCmd(), fake, "c1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := fake.calls[0].Target; got.Realm != "default" || got.Space != "default" || got.Stack != "default" {
		t.Errorf("target = %+v, want the default scope", got)
	}
}

// TestHoldCmd_Errors: a refused or missing cell fails the command.
func TestHoldCmd_Errors(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{name: "not from a config", err: errdefs.ErrCellNotFromConfig, want: "cell was not created from a config"},
		{name: "missing cell", err: errdefs.ErrCellNotFound, want: "cell not found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(viper.Reset)
			viper.Reset()
			fake := &fakeClient{setFn: func(kukeonv1.SetSyncHoldRequest) (kukeonv1.SetSyncHoldResult, error) {
				return kukeonv1.SetSyncHoldResult{}, tc.err
			}}
			_, err := execute(t, holdpkg.NewHoldCmd(), fake, "c1", "--realm", "r1", "--space", "s1", "--stack", "st1")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

// TestHoldCmd_RequiresName: hold and unhold take exactly one cell name.
func TestHoldCmd_RequiresName(t *testing.T) {
	for _, newCmd := range []func() *cobra.Command{holdpkg.NewHoldCmd, holdpkg.NewUnholdCmd} {
		fake := &fakeClient{}
		if _, err := execute(t, newCmd(), fake); err == nil {
			t.Errorf("%s with no name succeeded", newCmd().Name())
		}
		if len(fake.calls) != 0 {
			t.Errorf("%s with no name called SetSyncHold", newCmd().Name())
		}
	}
}
