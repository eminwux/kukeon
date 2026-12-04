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

package daemon_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/daemon"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// createFromConfigFake stubs only CreateCellFromConfig.
type createFromConfigFake struct {
	kukeonv1.FakeClient

	err error
}

func (f *createFromConfigFake) CreateCellFromConfig(
	context.Context, kukeonv1.CellFromConfigRequest,
) (kukeonv1.CreateCellFromConfigResult, error) {
	return kukeonv1.CreateCellFromConfigResult{}, f.err
}

// TestCreateCellFromConfig_RefusedCreateIsLogged pins issue #1897: a refused
// create is logged at warn, naming the cell, the Config and the error, so a
// team apply whose declared cells fail leaves a trace in the daemon log.
func TestCreateCellFromConfig_RefusedCreateIsLogged(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	core := &createFromConfigFake{err: fmt.Errorf("%w: connector github", errdefs.ErrConfig)}
	svc := daemon.NewKukeonV1Service(context.Background(), logger, core)

	args := &kukeonv1.CreateCellFromConfigArgs{Request: kukeonv1.CellFromConfigRequest{
		Name:   "kukeon-dev-1",
		Config: v1beta1.CellConfigMetadata{Name: "kukeon-dev-claude", Realm: "default"},
	}}
	reply := &kukeonv1.CreateCellFromConfigReply{}
	if err := svc.CreateCellFromConfig(args, reply); err != nil {
		t.Fatalf("CreateCellFromConfig returned transport error: %v", err)
	}
	if reply.Err == nil {
		t.Fatal("expected wire-level Err to be populated")
	}
	got := buf.String()
	for _, want := range []string{
		"level=WARN", "CreateCellFromConfig refused", "cell=kukeon-dev-1",
		"config=kukeon-dev-claude", "realm=default", "connector github",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("log %q does not contain %q", got, want)
		}
	}
}
