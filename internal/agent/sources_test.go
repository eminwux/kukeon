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

package agent_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/agent"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

func (f *fakeClient) GetSource(_ context.Context, ref kukeonv1.SourceRef) (kukeonv1.GetSourceResult, error) {
	doc, ok := f.sources[ref.Name]
	if !ok || ref.Realm != "default" {
		return kukeonv1.GetSourceResult{}, nil
	}
	return kukeonv1.GetSourceResult{Exists: true, Document: []byte(doc)}, nil
}

func (f *fakeClient) GetBlueprint(
	_ context.Context, doc v1beta1.CellBlueprintDoc,
) (kukeonv1.GetBlueprintResult, error) {
	bp, ok := f.blueprints[doc.Metadata.Name]
	if !ok || bp.Metadata.Realm != doc.Metadata.Realm {
		return kukeonv1.GetBlueprintResult{}, nil
	}
	return kukeonv1.GetBlueprintResult{Blueprint: bp, MetadataExists: true}, nil
}

func storedSource(name, spec string) string {
	return "apiVersion: v1beta1\nkind: Source\nmetadata:\n  name: " + name + "\n  realm: default\nspec:\n" + spec
}

func text(s string) *string { return &s }

// withSources is a fake whose claude template lists its role source in
// spec.sources, as the default team composes it (#1910), with the Sources
// sbsh, agents and kukeon stored and the claude Blueprint's sources list
// rooted at ${HOME_DIR}.
func withSources() *fakeClient {
	f := newFake("claude")
	tmpl := f.configs["default-agent-claude"]
	tmpl.Spec.Repos = nil
	tmpl.Spec.Sources = []v1beta1.CellConfigSource{{
		Name: "role-source", URL: "https://github.com/eminwux/kukeon.git", Target: "/home/user/kukeon-src",
		Required: true,
	}}
	f.configs["default-agent-claude"] = tmpl
	f.sources = map[string]string{
		"sbsh": storedSource("sbsh", "  url: github.com/eminwux/sbsh\n  branch: main\n"),
		"agents": storedSource(
			"agents",
			"  url: git@github.com:eminwux/agents.git\n  tag: v1\n  git:\n    identityRef:\n      name: me\n      realm: default\n",
		),
		"kukeon": storedSource("kukeon", "  url: https://github.com/eminwux/kukeon.git\n  commit: abc123\n"),
	}
	f.blueprints = map[string]v1beta1.CellBlueprintDoc{"claude": {
		Metadata: v1beta1.CellBlueprintMetadata{Name: "claude", Realm: "default"},
		Spec: v1beta1.CellBlueprintSpec{
			Parameters: []v1beta1.CellBlueprintParameter{
				{Name: "HOME_DIR", Default: text("/home/user")},
				{Name: "INITIAL_PATH", Default: text("/home/user")},
				{Name: "PROJECT_DIR", Default: text("/home/user/project")},
			},
			Cell: v1beta1.BlueprintCellSpec{Containers: []v1beta1.BlueprintContainer{
				{ID: "work", Sources: &v1beta1.BlueprintSources{Root: "${HOME_DIR}"}},
			}},
		},
	}}
	return f
}

func TestCreateWithSourcesAndAProject(t *testing.T) {
	f := withSources()
	res, err := agent.Create(t.Context(), f, agent.Request{
		Harness: "claude", Sources: []string{"sbsh", "agents"}, Project: "sbsh",
	}, agent.Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := []v1beta1.CellConfigSource{
		{
			Name:     "role-source",
			URL:      "https://github.com/eminwux/kukeon.git",
			Target:   "/home/user/kukeon-src",
			Required: true,
		},
		{Name: "sbsh", URL: "https://github.com/eminwux/sbsh", Branch: "main"},
		{
			Name: "agents", URL: "git@github.com:eminwux/agents.git", Ref: "v1",
			Git: &v1beta1.RepoGit{IdentityRef: &v1beta1.ContainerSecretRef{Name: "me", Realm: "default"}},
		},
	}
	if got := res.Config.Spec.Sources; !reflect.DeepEqual(got, want) {
		t.Fatalf("sources = %+v\nwant %+v", got, want)
	}
	values := res.Config.Spec.Values
	if values["PROJECT_DIR"] != "/home/user/sbsh" || values["INITIAL_PATH"] != "/home/user/sbsh" {
		t.Fatalf("values = %v, want PROJECT_DIR and INITIAL_PATH at the sbsh checkout", values)
	}
	if values["STATE_VOLUME"] != "default-agent-claude-state" {
		t.Fatalf("values = %v, lost the template's", values)
	}
	// The template is untouched.
	if tmpl := f.configs["default-agent-claude"]; len(tmpl.Spec.Sources) != 1 || tmpl.Spec.Values["PROJECT_DIR"] != "" {
		t.Fatalf("the template was modified: %+v", tmpl.Spec)
	}
}

func TestCreateWithSourcesWithoutAProject(t *testing.T) {
	f := withSources()
	res, err := agent.Create(t.Context(), f, agent.Request{Harness: "claude", Sources: []string{"kukeon"}},
		agent.Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := res.Config.Spec.Sources
	if len(got) != 2 || got[0] != f.configs["default-agent-claude"].Spec.Sources[0] ||
		got[1].Name != "kukeon" || got[1].Target != "" || got[1].Ref != "abc123" {
		t.Fatalf("sources = %+v, want role-source unchanged and kukeon cloned at <root>/kukeon", got)
	}
	if _, set := res.Config.Spec.Values["INITIAL_PATH"]; set {
		t.Fatalf("values = %v: no project, so the agent starts where the template does", res.Config.Spec.Values)
	}
}

func TestCreateWithoutSourcesKeepsTheTemplate(t *testing.T) {
	f := withSources()
	res, err := agent.Create(t.Context(), f, agent.Request{Harness: "claude"}, agent.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Config.Spec, f.configs["default-agent-claude"].Spec) {
		t.Fatalf("spec = %+v, want the template's", res.Config.Spec)
	}
}

func TestCreateSourceRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		req   agent.Request
		want  error
		names []string
	}{
		"unknown source": {
			agent.Request{Sources: []string{"sbsh", "nope"}},
			errdefs.ErrSourceNotFound,
			[]string{`"nope"`, "kuke create source"},
		},
		"picked twice": {
			agent.Request{Sources: []string{"sbsh", "sbsh"}}, errdefs.ErrConfig, []string{`"sbsh"`, "twice"},
		},
		"named like a template entry": {
			agent.Request{Sources: []string{"role-source"}}, errdefs.ErrConfig, []string{`"role-source"`},
		},
		"project not picked": {
			agent.Request{Sources: []string{"sbsh"}, Project: "agents"}, errdefs.ErrConfig, []string{`"agents"`},
		},
		"project without sources": {
			agent.Request{Project: "sbsh"}, errdefs.ErrConfig, []string{`"sbsh"`},
		},
		"unsafe name": {agent.Request{Sources: []string{"../x"}}, errdefs.ErrConfig, []string{`"../x"`}},
	} {
		t.Run(name, func(t *testing.T) {
			f := withSources()
			f.sources["role-source"] = storedSource("role-source", "  url: https://example.com/r.git\n")
			tc.req.Harness = "claude"
			_, err := agent.Create(t.Context(), f, tc.req, agent.Options{})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			for _, part := range tc.names {
				if !strings.Contains(err.Error(), part) {
					t.Fatalf("err = %v, does not name %s", err, part)
				}
			}
			if len(f.created) != 0 {
				t.Fatalf("stored %d configs", len(f.created))
			}
		})
	}
}

func TestCreateSourceCollidingWithATemplateTarget(t *testing.T) {
	f := withSources()
	f.sources["kukeon-src"] = storedSource("kukeon-src", "  url: https://example.com/k.git\n")
	_, err := agent.Create(t.Context(), f, agent.Request{Harness: "claude", Sources: []string{"kukeon-src"}},
		agent.Options{})
	if !errors.Is(err, errdefs.ErrConfig) || !strings.Contains(err.Error(), `"kukeon-src"`) || len(f.created) != 0 {
		t.Fatalf("err = %v, stored %d", err, len(f.created))
	}
}

func TestCreateSourcesNeedASourcesList(t *testing.T) {
	f := withSources()
	bp := f.blueprints["claude"]
	bp.Spec.Cell.Containers[0].Sources = nil
	f.blueprints["claude"] = bp
	_, err := agent.Create(t.Context(), f, agent.Request{Harness: "claude", Sources: []string{"sbsh"}},
		agent.Options{})
	if !errors.Is(err, errdefs.ErrConfig) || len(f.created) != 0 {
		t.Fatalf("err = %v, stored %d", err, len(f.created))
	}
}
