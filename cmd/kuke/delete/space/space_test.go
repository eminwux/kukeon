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

package space_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/cmd/config"
	space "github.com/eminwux/kukeon/cmd/kuke/delete/space"
	kukeshared "github.com/eminwux/kukeon/cmd/kuke/shared"
	"github.com/eminwux/kukeon/cmd/types"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/viper"
)

func TestDeleteSpace(t *testing.T) {
	t.Cleanup(viper.Reset)

	tests := []struct {
		name       string
		args       []string
		setup      func()
		fake       *fakeClient
		wantErr    string
		wantOutput string
	}{
		{
			name:  "success",
			args:  []string{"s1"},
			setup: func() { viper.Set(config.KUKE_DELETE_SPACE_REALM.ViperKey, "r1") },
			fake: &fakeClient{
				deleteSpaceFn: func(doc v1beta1.SpaceDoc, _, _ bool) (kukeonv1.DeleteSpaceResult, error) {
					return kukeonv1.DeleteSpaceResult{
						Space:     doc,
						SpaceName: doc.Metadata.Name,
						RealmName: doc.Spec.RealmID,
					}, nil
				},
			},
			wantOutput: `Deleted space "s1" from realm "r1"`,
		},
		{
			name:  "not found",
			args:  []string{"missing"},
			setup: func() { viper.Set(config.KUKE_DELETE_SPACE_REALM.ViperKey, "r1") },
			fake: &fakeClient{
				deleteSpaceFn: func(_ v1beta1.SpaceDoc, _, _ bool) (kukeonv1.DeleteSpaceResult, error) {
					return kukeonv1.DeleteSpaceResult{}, errdefs.ErrSpaceNotFound
				},
			},
			wantErr: "space not found",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Cleanup(viper.Reset)
			viper.Reset()
			if tt.setup != nil {
				tt.setup()
			}
			cmd := space.NewSpaceCmd()
			buf := &bytes.Buffer{}
			cmd.SetOut(buf)
			cmd.SetErr(buf)
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			ctx := context.WithValue(context.Background(), types.CtxLogger, logger)
			ctx = context.WithValue(ctx, kukeshared.MockControllerKey{}, kukeonv1.Client(tt.fake))
			cmd.SetContext(ctx)
			cmd.SetArgs(tt.args)

			err := cmd.Execute()
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("want err %q, got %v", tt.wantErr, err)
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

type fakeClient struct {
	kukeonv1.FakeClient

	deleteSpaceFn func(doc v1beta1.SpaceDoc, force, cascade bool) (kukeonv1.DeleteSpaceResult, error)
}

func (f *fakeClient) DeleteSpace(
	_ context.Context,
	doc v1beta1.SpaceDoc,
	force, cascade bool,
) (kukeonv1.DeleteSpaceResult, error) {
	if f.deleteSpaceFn == nil {
		return kukeonv1.DeleteSpaceResult{}, errors.New("unexpected DeleteSpace call")
	}
	return f.deleteSpaceFn(doc, force, cascade)
}
