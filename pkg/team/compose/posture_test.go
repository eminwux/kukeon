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

package compose_test

import (
	"bytes"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/team/compose"
	"github.com/eminwux/kukeon/pkg/team/config"
	"gopkg.in/yaml.v3"
)

// postureNames are the posture components of every shared blueprint (#1911).
//
//nolint:gochecknoglobals // read-only test table.
var postureNames = []string{"root", "kuke-binary", "kukeon-install", "kukeond-socket"}

// postureOf lists the posture components a Config enables.
func postureOf(cfg *api.CellConfigDoc) []string {
	var out []string
	for _, name := range cfg.Spec.Components {
		if slices.Contains(postureNames, name) {
			out = append(out, name)
		}
	}
	return out
}

// hostBinds maps each host bind mount of a container to its source, leaving
// out Volumes.
func hostBinds(c api.ContainerSpec) map[string]string {
	out := map[string]string{}
	for _, v := range c.Volumes {
		if v.Kind == "" || v.Kind == api.VolumeKindBind {
			out[v.Target] = v.Source
		}
	}
	return out
}

// devAndPM composes a claude team whose dev role needs root and the kuke-binary
// and kukeond-socket mounts, and whose pm role needs the two mounts only (the
// shipped majordomo role, which declares them, stands in for pm).
func devAndPM(t *testing.T) *compose.Result {
	t.Helper()
	cfg, opts := fixture(t)
	allHarnesses(cfg)
	source := copiedSource(t)
	opts.Sources["kukeon"] = source
	// The plain test source drops the shipped role's mounts; restore them
	// before dev copies the role.
	editRole(source, "  needs:", "  needs:\n    mounts: [kuke-binary, kukeond-socket]")
	addRole(source, "dev")
	cfg.Spec.Defaults.Roles[0].Harness = "claude"
	cfg.Spec.Defaults.Roles = append(cfg.Spec.Defaults.Roles, config.Role{
		Name: "dev", Source: "kukeon", Path: "team/roles/dev", Harness: "claude",
		Needs: &config.Needs{Image: []string{"root"}},
	})
	result, err := composeInstalled(t, cfg, selectedTeam(cfg), opts)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// TestPostureIsEnabledInTheConfig: roles with different postures share one
// claude blueprint, and each Config enables the components its role needs. The
// cells get the privileges and mounts the claude-root-host and claude-host
// blueprints used to fix.
func TestPostureIsEnabledInTheConfig(t *testing.T) {
	result := devAndPM(t)
	if len(result.Blueprints) != 1 || result.Blueprints[0].Metadata.Name != "claude" {
		t.Fatalf("blueprints = %d, want the one claude blueprint", len(result.Blueprints))
	}
	dev, pm := pairByConfig(t, result, "root-dev-claude"), pairByConfig(t, result, "root-majordomo-claude")
	if dev.Blueprint != pm.Blueprint {
		t.Fatal("dev and pm use different blueprints")
	}
	if got, want := postureOf(dev.Config), []string{"root", "kuke-binary", "kukeond-socket"}; !slices.Equal(got, want) {
		t.Fatalf("dev posture = %v, want %v", got, want)
	}
	if got, want := postureOf(pm.Config), []string{"kuke-binary", "kukeond-socket"}; !slices.Equal(got, want) {
		t.Fatalf("pm posture = %v, want %v", got, want)
	}
	if !slices.Contains(dev.Image.Capabilities, "root") || slices.Contains(pm.Image.Capabilities, "root") {
		t.Fatalf("images: dev %s, pm %s; want the root-capable one for dev only", dev.Image.Image, pm.Image.Image)
	}
	mounts := map[string]string{
		"/run/kukeon/kukeond": "/run/kukeon/kukeond",
		"/.kukeon/client":     "/opt/kukeon/bin/client",
		"/usr/local/bin/kuke": "/opt/kukeon/bin/kuke-shim",
	}

	devDoc := renderCell(t, dev, interactive, nil)
	devCell := workOf(t, devDoc)
	if !devCell.Privileged || !devDoc.Spec.NestedCgroupRuntime || len(devCell.Tmpfs) != 0 ||
		envOf(devCell)["IS_SANDBOX"] != "1" {
		t.Fatalf("dev cell posture: privileged %v nested %v tmpfs %v env %v",
			devCell.Privileged, devDoc.Spec.NestedCgroupRuntime, devCell.Tmpfs, devCell.Env)
	}
	wantDev := map[string]string{"/opt/cni": "/opt/cni"}
	for target, source := range mounts {
		wantDev[target] = source
	}
	if got := hostBinds(devCell); !mapsEqual(got, wantDev) {
		t.Fatalf("dev host mounts = %v, want %v", got, wantDev)
	}

	pmDoc := renderCell(t, pm, interactive, nil)
	pmCell := workOf(t, pmDoc)
	if pmCell.Privileged || pmDoc.Spec.NestedCgroupRuntime || len(pmCell.Tmpfs) != 0 {
		t.Fatalf("pm cell is privileged: %+v", pmCell)
	}
	if _, set := envOf(pmCell)["IS_SANDBOX"]; set {
		t.Fatal("pm cell carries IS_SANDBOX")
	}
	if got := hostBinds(pmCell); !mapsEqual(got, mounts) {
		t.Fatalf("pm host mounts = %v, want %v", got, mounts)
	}
	for _, c := range []api.ContainerSpec{devCell, pmCell} {
		if envOf(c)["KUKEON_HOST"] != "unix:///run/kukeon/kukeond/kukeond.sock" {
			t.Fatalf("cell not pointed at the daemon: %v", c.Env)
		}
	}
}

// TestAgentTemplateIsUnprivileged: the agent templates enable none of the
// posture components, and their cells run unprivileged with no host mount.
func TestAgentTemplateIsUnprivileged(t *testing.T) {
	result, err := composeInstalled(t, emptyConfig(), defaultTeam(), compose.Options{Sources: shippedSource()})
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range result.Pairs {
		if posture := postureOf(pair.Config); len(posture) != 0 {
			t.Fatalf("%s enables %v", pair.Config.Metadata.Name, posture)
		}
		doc := renderCell(t, pair, interactive, nil)
		c := workOf(t, doc)
		if c.Privileged || doc.Spec.NestedCgroupRuntime || len(c.Tmpfs) != 0 {
			t.Fatalf("%s cell is privileged: %+v", pair.Config.Metadata.Name, c)
		}
		if binds := hostBinds(c); len(binds) != 0 {
			t.Fatalf("%s cell has host mounts %v", pair.Config.Metadata.Name, binds)
		}
		if _, set := envOf(c)["KUKEON_HOST"]; set {
			t.Fatalf("%s cell is pointed at the daemon", pair.Config.Metadata.Name)
		}
	}
}

// TestKukeonTeamRendersOneBlueprintPerHarness: kukeon's own kuketeam.yaml
// renders exactly the claude, codex and script blueprints, whatever posture
// its roles need.
func TestKukeonTeamRendersOneBlueprintPerHarness(t *testing.T) {
	result := composeKukeonTeam(t)
	var names []string
	for _, bp := range result.Blueprints {
		names = append(names, bp.Metadata.Name)
	}
	sort.Strings(names)
	if want := []string{"claude", "codex", "script"}; !slices.Equal(names, want) {
		t.Fatalf("blueprints = %v, want %v", names, want)
	}
	dev := pairByConfig(t, result, "kukeon-dev-claude")
	if !slices.Contains(postureOf(dev.Config), "root") {
		t.Fatalf("dev posture = %v, want root", postureOf(dev.Config))
	}
	if !workOf(t, renderCell(t, dev, interactive, nil)).Privileged {
		t.Fatal("dev cell is not privileged")
	}
	pm := pairByConfig(t, result, "kukeon-pm-claude")
	if slices.Contains(postureOf(pm.Config), "root") || workOf(t, renderCell(t, pm, interactive, nil)).Privileged {
		t.Fatal("pm cell is privileged")
	}
}

// TestKukeonTeamGivesDevAContainerdStore: kukeon's own kuketeam.yaml gives
// its dev Configs, and no other role's, an 8 GiB tmpfs for containerd's
// store, since the root component mounts none (#1947).
func TestKukeonTeamGivesDevAContainerdStore(t *testing.T) {
	result := composeKukeonTeam(t)
	store := []api.ContainerTmpfsMount{{Path: "/var/lib/containerd", SizeBytes: 8 << 30}}
	for _, name := range []string{"kukeon-dev-claude", "kukeon-dev-codex"} {
		if got := pairByConfig(t, result, name).Config.Spec.Tmpfs; !reflect.DeepEqual(got, store) {
			t.Fatalf("%s tmpfs = %+v, want %+v", name, got, store)
		}
	}
	for _, pair := range result.Pairs {
		configs := append([]*api.CellConfigDoc{pair.Config}, pair.Tasks...)
		for _, cfg := range configs {
			var want []api.ContainerTmpfsMount
			if strings.HasPrefix(cfg.Metadata.Name, "kukeon-dev-") {
				want = store
			}
			if !reflect.DeepEqual(cfg.Spec.Tmpfs, want) {
				t.Fatalf("%s tmpfs = %+v, want %+v", cfg.Metadata.Name, cfg.Spec.Tmpfs, want)
			}
		}
	}
}

// TestTeamsRenderTheSameBlueprint: two teams on claude with different role
// parameters, secrets, sources and postures render the same claude blueprint,
// down to its content digest.
func TestTeamsRenderTheSameBlueprint(t *testing.T) {
	first := devAndPM(t)

	cfg, opts := fixture(t)
	allHarnesses(cfg)
	source := copiedSource(t)
	opts.Sources["kukeon"] = source
	editRole(
		source,
		"  needs:",
		"  needs:\n    secrets: [service-auth]\n    params: [REGION]\n    mounts: [kukeon-install]",
	)
	cfg.Spec.Defaults.Roles[0].Harness = "claude"
	cfg.Spec.Parameters = map[string]string{"REGION": "eu-test"}
	cfg.Spec.Secrets = []config.SecretBinding{{
		Name: "service-auth", EnvName: "SERVICE_ACCESS_TOKEN",
		SecretRef: config.SecretRef{Name: "service-account", Realm: "auth"},
	}}
	cfg.Spec.Defaults.Sources = append(cfg.Spec.Defaults.Sources, config.Source{
		Name: "project", URL: "https://example.test/work", Branch: "main", ClonePath: "/home/user/work",
	})
	team := selectedTeam(cfg)
	team.Metadata.Name = "other"
	second, err := composeInstalled(t, cfg, team, opts)
	if err != nil {
		t.Fatal(err)
	}
	pair := second.Pairs[0]
	if got := postureOf(pair.Config); !slices.Equal(got, []string{"kukeon-install"}) {
		t.Fatalf("second team posture = %v", got)
	}
	if configEnv(pair.Config.Spec.Env)["REGION"] != "eu-test" ||
		pair.Config.Spec.Secrets["service-auth"].EnvName == "" {
		t.Fatalf("second team config env %v secrets %v", pair.Config.Spec.Env, pair.Config.Spec.Secrets)
	}
	a, b := first.Blueprints[0], second.Blueprints[0]
	if a.Metadata.Name != "claude" || b.Metadata.Name != "claude" {
		t.Fatalf("blueprints %s and %s", a.Metadata.Name, b.Metadata.Name)
	}
	if a.Metadata.Labels[api.LabelContentDigest] != b.Metadata.Labels[api.LabelContentDigest] {
		t.Fatalf("content digests differ: %s vs %s",
			a.Metadata.Labels[api.LabelContentDigest], b.Metadata.Labels[api.LabelContentDigest])
	}
	rawA, err := yaml.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	rawB, err := yaml.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rawA, rawB) {
		t.Fatalf("blueprints differ:\n%s\n---\n%s", rawA, rawB)
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}
