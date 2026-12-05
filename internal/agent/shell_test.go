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
	"errors"
	"reflect"
	"regexp"
	"testing"

	"github.com/eminwux/kukeon/internal/agent"
	"github.com/eminwux/kukeon/internal/errdefs"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// withShell is a fake with the shell harness Blueprint stored, its sources
// list rooted at /home/user as the renderer writes it, and the Sources of
// withSources.
func withShell() *fakeClient {
	f := withSources()
	f.blueprints["shell"] = v1beta1.CellBlueprintDoc{
		Metadata: v1beta1.CellBlueprintMetadata{Name: "shell", Realm: "default"},
		Spec: v1beta1.CellBlueprintSpec{
			Parameters: []v1beta1.CellBlueprintParameter{
				{Name: "IMAGE", Default: text("ghcr.io/eminwux/kukeon/base-user:v0.12.0")},
				{Name: "INITIAL_PATH", Default: text("/home/user")},
				{Name: "PROJECT_DIR", Default: text("/home/user/project")},
				{Name: "COMMAND", Default: text("")},
			},
			Cell: v1beta1.BlueprintCellSpec{Containers: []v1beta1.BlueprintContainer{
				{ID: "shell", Sources: &v1beta1.BlueprintSources{Root: "/home/user"}},
			}},
		},
	}
	return f
}

func shellRequest() agent.ShellRequest {
	return agent.ShellRequest{
		Image: "docker.io/library/debian:stable-slim", Command: "/bin/bash", Name: "debian-1",
		Realm: "default", Space: "default", Stack: "default",
	}
}

func TestStoreShellConfig(t *testing.T) {
	f := withShell()
	cfg, err := agent.StoreShellConfig(t.Context(), f, shellRequest(), agent.Options{})
	if err != nil {
		t.Fatal(err)
	}
	md := cfg.Metadata
	if !regexp.MustCompile(`^shell-[0-9a-f]{6}$`).MatchString(md.Name) {
		t.Fatalf("name = %q", md.Name)
	}
	if md.Realm != "default" || md.Space != "default" || md.Stack != "default" {
		t.Fatalf("scope = %+v", md)
	}
	if md.Annotations[v1beta1.AnnotationDisplayName] != "debian-1" || len(md.Labels) != 0 {
		t.Fatalf("metadata = %+v, want display name debian-1 and no labels", md)
	}
	want := v1beta1.CellConfigSpec{
		Blueprint: v1beta1.CellConfigBlueprintRef{Name: "shell", Realm: "default"},
		Values:    map[string]string{"IMAGE": "docker.io/library/debian:stable-slim", "COMMAND": "/bin/bash"},
	}
	if !reflect.DeepEqual(cfg.Spec, want) {
		t.Fatalf("spec = %+v\nwant %+v", cfg.Spec, want)
	}
	if len(f.created) != 1 || f.created[0].Metadata.Name != md.Name {
		t.Fatalf("stored = %+v", f.created)
	}
}

// An empty command is stored, so the Config shows COMMAND: the cell runs the
// image's own command.
func TestStoreShellConfigEmptyCommand(t *testing.T) {
	req := shellRequest()
	req.Command = " "
	cfg, err := agent.StoreShellConfig(t.Context(), withShell(), req, agent.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := cfg.Spec.Values["COMMAND"]; !ok || v != "" {
		t.Fatalf("values = %v, want COMMAND empty", cfg.Spec.Values)
	}
}

func TestStoreShellConfigWithSources(t *testing.T) {
	req := shellRequest()
	req.Sources, req.Project = []string{"sbsh", "kukeon"}, "kukeon"
	cfg, err := agent.StoreShellConfig(t.Context(), withShell(), req, agent.Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := []v1beta1.CellConfigSource{
		{Name: "sbsh", URL: "https://github.com/eminwux/sbsh", Branch: "main"},
		{Name: "kukeon", URL: "https://github.com/eminwux/kukeon.git", Ref: "abc123"},
	}
	if !reflect.DeepEqual(cfg.Spec.Sources, want) {
		t.Fatalf("sources = %+v\nwant %+v", cfg.Spec.Sources, want)
	}
	values := cfg.Spec.Values
	if values["PROJECT_DIR"] != "/home/user/kukeon" || values["INITIAL_PATH"] != "/home/user/kukeon" ||
		values["IMAGE"] == "" {
		t.Fatalf("values = %v", values)
	}
}

// Every refusal comes before anything is stored.
func TestStoreShellConfigRefuses(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*agent.ShellRequest, *fakeClient)
		want   error
	}{
		"no image":         {func(r *agent.ShellRequest, _ *fakeClient) { r.Image = " " }, errdefs.ErrConfig},
		"bad cell name":    {func(r *agent.ShellRequest, _ *fakeClient) { r.Name = "Debian 1" }, errdefs.ErrConfig},
		"no realm":         {func(r *agent.ShellRequest, _ *fakeClient) { r.Realm = "" }, errdefs.ErrConfig},
		"stack, no space":  {func(r *agent.ShellRequest, _ *fakeClient) { r.Space = "" }, errdefs.ErrConfig},
		"unsafe space":     {func(r *agent.ShellRequest, _ *fakeClient) { r.Space = "../x" }, errdefs.ErrConfig},
		"unknown source":   {func(r *agent.ShellRequest, _ *fakeClient) { r.Sources = []string{"nope"} }, errdefs.ErrSourceNotFound},
		"project unpicked": {func(r *agent.ShellRequest, _ *fakeClient) { r.Project = "sbsh" }, errdefs.ErrConfig},
		"taken name": {
			func(_ *agent.ShellRequest, f *fakeClient) { f.taken = map[string]bool{"debian-1": true} },
			errdefs.ErrCellAlreadyExists,
		},
		"no blueprint": {
			func(_ *agent.ShellRequest, f *fakeClient) { delete(f.blueprints, "shell") },
			errdefs.ErrBlueprintNotFound,
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := withShell()
			req := shellRequest()
			tc.change(&req, f)
			if _, err := agent.StoreShellConfig(t.Context(), f, req, agent.Options{}); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if len(f.created) != 0 {
				t.Fatalf("stored %+v", f.created)
			}
		})
	}
}

func TestCreateShellCell(t *testing.T) {
	f := withShell()
	cfg, err := agent.StoreShellConfig(t.Context(), f, shellRequest(), agent.Options{})
	if err != nil {
		t.Fatal(err)
	}
	cell, err := agent.CreateShellCell(t.Context(), f, cfg.Metadata, "debian-1", "1a2b")
	if err != nil {
		t.Fatal(err)
	}
	if cell.Metadata.Name != "debian-1" || len(f.cells) != 1 {
		t.Fatalf("cell = %+v, requests = %+v", cell, f.cells)
	}
	req := f.cells[0]
	if req.Name != "debian-1" || req.CreateRequest != "1a2b" || req.Config.Name != cfg.Metadata.Name || req.Start {
		t.Fatalf("request = %+v", req)
	}
}

// Another client's cell of the same name is a failed step, never this
// request's cell, so the caller does not start it.
func TestCreateShellCellAnotherClients(t *testing.T) {
	f := withShell()
	f.otherRequest = "3c4d"
	cfg, err := agent.StoreShellConfig(t.Context(), f, shellRequest(), agent.Options{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = agent.CreateShellCell(t.Context(), f, cfg.Metadata, "debian-1", "1a2b")
	var stepErr *agent.StepError
	if !errors.As(err, &stepErr) || stepErr.Step != agent.StepCreateCell || stepErr.Config.Name != cfg.Metadata.Name ||
		!errors.Is(err, errdefs.ErrCellAlreadyExists) {
		t.Fatalf("err = %v, want a create-cell StepError wrapping ErrCellAlreadyExists", err)
	}
}

func TestCreateShellCellFails(t *testing.T) {
	f := withShell()
	f.createErr = errors.New("pull failed")
	cfg, err := agent.StoreShellConfig(t.Context(), f, shellRequest(), agent.Options{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = agent.CreateShellCell(t.Context(), f, cfg.Metadata, "debian-1", "1a2b")
	var stepErr *agent.StepError
	if !errors.As(err, &stepErr) || stepErr.Step != agent.StepCreateCell {
		t.Fatalf("err = %v, want a create-cell StepError", err)
	}
}
