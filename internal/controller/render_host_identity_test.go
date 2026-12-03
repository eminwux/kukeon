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

// Tests for host login identities in a rendered cell (issue #1877): kukeond
// reports their login as unknown, refuses them for a role that does not
// declare spec.hostIdentity, and derives CLEAN_SKILLS false for them.

package controller_test

import (
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/controller"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	ext "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

func hostIdentityVolume() intmodel.Volume {
	return intmodel.Volume{Spec: intmodel.VolumeSpec{
		Connector: "agent", Method: "manual", LoginMarker: "auth.json", ReclaimPolicy: intmodel.ReclaimRetain,
		HostPath: "/home/u/.agent", HostUID: 1000,
	}}
}

// hostLoginBlueprint is loginBlueprint plus the CLEAN_SKILLS parameter.
func hostLoginBlueprint() ext.CellBlueprintDoc {
	bp := loginBlueprint()
	empty := ""
	bp.Spec.Parameters = append(bp.Spec.Parameters, ext.CellBlueprintParameter{Name: "CLEAN_SKILLS", Default: &empty})
	bp.Spec.Cell.Containers[0].Env = append(bp.Spec.Cell.Containers[0].Env, "CLEAN_SKILLS=${CLEAN_SKILLS}")
	return bp
}

func hostPreview(
	t *testing.T, fx *connectorFixture, cfg ext.CellConfigDoc, req func(*controller.CellFromConfigRequest),
) (ext.CellDoc, []ext.ConnectorStatus, error) {
	t.Helper()
	mock := newConnectorRunner(t, fx, cfg)
	mock.GetBlueprintFn = func(intmodel.CellBlueprint) (intmodel.CellBlueprint, error) {
		return blueprintCarrier(t, hostLoginBlueprint()), nil
	}
	r := previewRequest()
	if req != nil {
		req(&r)
	}
	preview, err := setupTestController(t, mock).PreviewCellFromConfig(r)
	return preview.Cell, preview.Connectors, err
}

func hostRoleConfig(labels map[string]string, values map[string]string) ext.CellConfigDoc {
	cfg := loginConfig("agent-login")
	cfg.Metadata.Labels = labels
	for k, v := range values {
		cfg.Spec.Values[k] = v
	}
	return cfg
}

func cleanSkillsOf(cell ext.CellDoc) string {
	for _, e := range cell.Spec.Containers[0].Env {
		if v, ok := strings.CutPrefix(e, "CLEAN_SKILLS="); ok {
			return v
		}
	}
	return ""
}

func hostRole() map[string]string {
	return map[string]string{ext.LabelRole: "dev", ext.LabelHostIdentity: "true"}
}

func TestPreview_HostLoginIdentity(t *testing.T) {
	cases := []struct {
		name       string
		labels     map[string]string
		values     map[string]string
		params     map[string]string
		wantClean  string
		wantWarn   bool
		wantRefuse bool
	}{
		{name: "host default is false", labels: hostRole(), wantClean: "false"},
		{
			name: "Config true is kept and warned", labels: hostRole(), values: map[string]string{"CLEAN_SKILLS": "true"},
			wantClean: "true", wantWarn: true,
		},
		{
			name: "cell --param true is kept and warned", labels: hostRole(),
			params: map[string]string{"CLEAN_SKILLS": "true"}, wantClean: "true", wantWarn: true,
		},
		{
			name: "explicit false", labels: hostRole(), values: map[string]string{"CLEAN_SKILLS": "false"},
			wantClean: "false",
		},
		{name: "role without hostIdentity", labels: map[string]string{ext.LabelRole: "dev"}, wantRefuse: true},
		{name: "Config without role", wantRefuse: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fx := &connectorFixture{volumes: map[string]intmodel.Volume{stateVolumeKey: hostIdentityVolume()}}
			cell, statuses, err := hostPreview(
				t,
				fx,
				hostRoleConfig(tc.labels, tc.values),
				func(r *controller.CellFromConfigRequest) {
					r.Params = tc.params
				},
			)
			if tc.wantRefuse {
				if err == nil || !strings.Contains(err.Error(), "spec.hostIdentity") {
					t.Fatalf("err = %v, want the host identity refusal", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("PreviewCellFromConfig: %v", err)
			}
			if got := cleanSkillsOf(cell); got != tc.wantClean {
				t.Errorf("CLEAN_SKILLS = %q, want %q", got, tc.wantClean)
			}
			status := connectorStatus(t, statuses, "agent")
			if status.Login == nil || status.Login.State != ext.LoginStateUnknown {
				t.Errorf("login = %+v, want unknown", status.Login)
			}
			if status.State != ext.ConnectorResolved {
				t.Errorf("state = %q, want resolved: an unknown login never blocks", status.State)
			}
			if warned := strings.Contains(status.Warning, "CLEAN_SKILLS"); warned != tc.wantWarn {
				t.Errorf("warning = %q, want a CLEAN_SKILLS warning %v", status.Warning, tc.wantWarn)
			}
		})
	}
}

// TestPreview_HostLoginIdentityPickedByCell: a cell moved to a host login
// identity by its own --connector ignores the Config's CLEAN_SKILLS; only
// its own --param counts.
func TestPreview_HostLoginIdentityPickedByCell(t *testing.T) {
	fx := &connectorFixture{volumes: map[string]intmodel.Volume{
		"kuke-system///host-agent": hostIdentityVolume(),
	}}
	cfg := hostRoleConfig(hostRole(), map[string]string{"CLEAN_SKILLS": "true"})
	pick := func(params map[string]string) func(*controller.CellFromConfigRequest) {
		return func(r *controller.CellFromConfigRequest) {
			r.ConnectorOverrides = map[string]ext.ContainerSecretRef{"agent": {Name: "host-agent"}}
			r.Params = params
		}
	}

	cell, _, err := hostPreview(t, fx, cfg, pick(nil))
	if err != nil {
		t.Fatalf("PreviewCellFromConfig: %v", err)
	}
	if got := cleanSkillsOf(cell); got != "false" {
		t.Errorf("CLEAN_SKILLS = %q, want false: the Config's true is not the cell's choice", got)
	}

	cell, _, err = hostPreview(t, fx, cfg, pick(map[string]string{"CLEAN_SKILLS": "true"}))
	if err != nil {
		t.Fatalf("PreviewCellFromConfig: %v", err)
	}
	if got := cleanSkillsOf(cell); got != "true" {
		t.Errorf("CLEAN_SKILLS = %q, want the cell's --param true", got)
	}

	// Without the pick, the Config's own standalone volume keeps its value.
	cell, _, err = hostPreview(t, &connectorFixture{}, cfg, nil)
	if err != nil {
		t.Fatalf("PreviewCellFromConfig: %v", err)
	}
	if got := cleanSkillsOf(cell); got != "true" {
		t.Errorf("standalone CLEAN_SKILLS = %q, want the Config's true", got)
	}
}
