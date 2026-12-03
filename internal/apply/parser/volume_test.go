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

package parser_test

import (
	"testing"

	"github.com/eminwux/kukeon/internal/apply/parser"
	"github.com/eminwux/kukeon/internal/errdefs"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

func parseVolume(t *testing.T, yaml string) *parser.Document {
	t.Helper()
	doc, err := parser.ParseDocument(0, []byte(yaml))
	if err != nil {
		t.Fatalf("ParseDocument failed: %v", err)
	}
	if doc.Kind != v1beta1.KindVolume {
		t.Fatalf("kind = %q, want Volume", doc.Kind)
	}
	return doc
}

const validVolume = `apiVersion: v1beta1
kind: Volume
metadata:
  name: data
  realm: default
  space: agents
  stack: web
`

func TestValidateDocument_Volume_Valid(t *testing.T) {
	doc := parseVolume(t, validVolume)
	if err := parser.ValidateDocument(doc); err != nil {
		t.Fatalf("expected valid volume, got: %v", err)
	}
	if doc.VolumeDoc == nil {
		t.Fatalf("VolumeDoc is nil after parse")
	}
	if got := doc.VolumeDoc.Metadata.Stack; got != "web" {
		t.Errorf("parsed stack = %q, want web", got)
	}
}

func TestValidateDocument_Volume_RealmOnlyValid(t *testing.T) {
	doc := parseVolume(t, "apiVersion: v1beta1\nkind: Volume\nmetadata:\n  name: data\n  realm: default\n")
	if err := parser.ValidateDocument(doc); err != nil {
		t.Fatalf("expected valid realm-scoped volume, got: %v", err)
	}
}

func TestValidateDocument_Volume_NameRequired(t *testing.T) {
	doc := parseVolume(t, "apiVersion: v1beta1\nkind: Volume\nmetadata:\n  realm: default\n")
	requireValidationErr(t, parser.ValidateDocument(doc), errdefs.ErrVolumeNameRequired)
}

func TestValidateDocument_Volume_RealmRequired(t *testing.T) {
	doc := parseVolume(t, "apiVersion: v1beta1\nkind: Volume\nmetadata:\n  name: data\n")
	requireValidationErr(t, parser.ValidateDocument(doc), errdefs.ErrVolumeRealmRequired)
}

func TestValidateDocument_Volume_StackWithoutSpaceRejected(t *testing.T) {
	doc := parseVolume(
		t,
		"apiVersion: v1beta1\nkind: Volume\nmetadata:\n  name: data\n  realm: default\n  stack: web\n",
	)
	requireValidationErr(t, parser.ValidateDocument(doc), errdefs.ErrVolumeScopeIncomplete)
}

// TestValidateDocument_Volume_CellScopeStructurallyRejected confirms a Volume
// can never be cell-scoped: VolumeMetadata has no Cell field, so a `cell:`
// coordinate in the YAML is dropped at unmarshal time and the volume is treated
// as (at most) stack-scoped — the structural equivalent of validateBlueprint's
// cell rejection. The document still validates (the realm/space/stack chain is
// complete); the point is that the cell coordinate has no effect.
func TestValidateDocument_Volume_CellScopeStructurallyRejected(t *testing.T) {
	yaml := "apiVersion: v1beta1\nkind: Volume\nmetadata:\n  name: data\n  realm: default\n  space: agents\n  stack: web\n  cell: ignored\n"
	doc := parseVolume(t, yaml)
	if err := parser.ValidateDocument(doc); err != nil {
		t.Fatalf("expected valid volume (cell coordinate ignored), got: %v", err)
	}
	// VolumeMetadata has no Cell field; the struct cannot carry a cell scope.
	// Re-marshal-safe assertion: the deepest coordinate is the stack.
	if doc.VolumeDoc.Metadata.Stack != "web" {
		t.Errorf("stack = %q, want web", doc.VolumeDoc.Metadata.Stack)
	}
}

// TestValidateDocument_Volume_UnsafeNameRejected confirms a path-traversal name
// is rejected before it can escape the volumes tree (mirrors the Secret
// coordinate guard, #673).
func TestValidateDocument_Volume_UnsafeNameRejected(t *testing.T) {
	doc := parseVolume(t, "apiVersion: v1beta1\nkind: Volume\nmetadata:\n  name: ../escape\n  realm: default\n")
	requireValidationErr(t, parser.ValidateDocument(doc), errdefs.ErrVolumeCoordUnsafe)
}

// TestValidateDocument_Volume_ReclaimPolicy covers the step-3 spec field: an
// omitted policy and the two named policies validate, and a typo is rejected so
// it cannot silently degrade to delete-with-scope (#1237).
func TestValidateDocument_Volume_ReclaimPolicy(t *testing.T) {
	base := "apiVersion: v1beta1\nkind: Volume\nmetadata:\n  name: data\n  realm: default\n"

	for _, policy := range []string{"Retain", "Delete"} {
		doc := parseVolume(t, base+"spec:\n  reclaimPolicy: "+policy+"\n")
		if err := parser.ValidateDocument(doc); err != nil {
			t.Fatalf("reclaimPolicy %q should be valid, got: %v", policy, err)
		}
		if got := doc.VolumeDoc.Spec.ReclaimPolicy; string(got) != policy {
			t.Errorf("parsed reclaimPolicy = %q, want %q", got, policy)
		}
	}

	// Omitted spec ⇒ empty policy, still valid (delete-with-scope default).
	doc := parseVolume(t, base)
	if err := parser.ValidateDocument(doc); err != nil {
		t.Fatalf("omitted reclaimPolicy should be valid, got: %v", err)
	}
	if doc.VolumeDoc.Spec.ReclaimPolicy != "" {
		t.Errorf("omitted reclaimPolicy = %q, want empty", doc.VolumeDoc.Spec.ReclaimPolicy)
	}

	// A typo is rejected.
	bad := parseVolume(t, base+"spec:\n  reclaimPolicy: retainn\n")
	requireValidationErr(t, parser.ValidateDocument(bad), errdefs.ErrVolumeReclaimPolicyInvalid)
}

// TestValidateDocument_Volume_ConnectorTag: a Volume may be tagged as a login
// identity (#1685). A method or marker needs a connector, and the marker must
// stay inside the volume.
func TestValidateDocument_Volume_ConnectorTag(t *testing.T) {
	base := "apiVersion: v1beta1\nkind: Volume\nmetadata:\n  name: data\n  realm: default\n"

	doc := parseVolume(t, base+"spec:\n  connector: claude\n  method: manual\n  loginMarker: .credentials.json\n")
	if err := parser.ValidateDocument(doc); err != nil {
		t.Fatalf("tagged volume should be valid, got: %v", err)
	}
	if spec := doc.VolumeDoc.Spec; spec.Connector != "claude" || spec.Method != "manual" || !spec.IsLoginIdentity() {
		t.Errorf("parsed spec = %+v, want the claude login tag", spec)
	}

	for name, spec := range map[string]string{
		"method without connector":  "spec:\n  method: manual\n",
		"marker without connector":  "spec:\n  loginMarker: auth.json\n",
		"marker escapes the volume": "spec:\n  connector: claude\n  loginMarker: ../../secrets/x\n",
		"absolute marker":           "spec:\n  connector: claude\n  loginMarker: /etc/passwd\n",
		"connector is a path":       "spec:\n  connector: a/b\n",
	} {
		bad := parseVolume(t, base+spec)
		if err := parser.ValidateDocument(bad); err == nil {
			t.Errorf("%s: expected a validation error", name)
		} else {
			requireValidationErr(t, err, errdefs.ErrVolumeConnectorInvalid)
		}
	}
}

// TestValidateDocument_Volume_HostPath pins the host fields of a Volume (issue
// #1877): a host Volume names an absolute, clean folder and its non-root
// owner, and is a retained login identity of method manual.
func TestValidateDocument_Volume_HostPath(t *testing.T) {
	base := "apiVersion: v1beta1\nkind: Volume\nmetadata:\n  name: host-claude\n  realm: default\n"
	login := "  connector: claude\n  method: manual\n  loginMarker: .credentials.json\n  reclaimPolicy: Retain\n"

	doc := parseVolume(t, base+"spec:\n"+login+"  hostPath: /home/alice/.claude\n  hostUID: 1000\n")
	if err := parser.ValidateDocument(doc); err != nil {
		t.Fatalf("host volume should be valid, got: %v", err)
	}
	if spec := doc.VolumeDoc.Spec; !spec.IsHost() || spec.HostPath != "/home/alice/.claude" || spec.HostUID != 1000 {
		t.Errorf("parsed spec = %+v, want the host folder", spec)
	}

	for name, spec := range map[string]string{
		"relative path":    login + "  hostPath: home/alice/.claude\n  hostUID: 1000\n",
		"unclean path":     login + "  hostPath: /home/alice/../bob/.claude\n  hostUID: 1000\n",
		"root folder":      login + "  hostPath: /\n  hostUID: 1000\n",
		"no owner":         login + "  hostPath: /home/alice/.claude\n",
		"root owner":       login + "  hostPath: /home/alice/.claude\n  hostUID: 0\n",
		"owner alone":      login + "  hostUID: 1000\n",
		"not an identity":  "  reclaimPolicy: Retain\n  hostPath: /home/alice/.claude\n  hostUID: 1000\n",
		"not retained":     "  connector: claude\n  method: manual\n  hostPath: /home/alice/.claude\n  hostUID: 1000\n",
		"another method":   "  connector: claude\n  method: api-key\n  reclaimPolicy: Retain\n  hostPath: /h/.c\n  hostUID: 1000\n",
		"negative owner":   login + "  hostPath: /home/alice/.claude\n  hostUID: -1\n",
		"trailing slash":   login + "  hostPath: /home/alice/.claude/\n  hostUID: 1000\n",
		"dot segment path": login + "  hostPath: /home/./alice\n  hostUID: 1000\n",
	} {
		bad := parseVolume(t, base+"spec:\n"+spec)
		if err := parser.ValidateDocument(bad); err == nil {
			t.Errorf("%s: expected a validation error", name)
		} else {
			requireValidationErr(t, err, errdefs.ErrVolumeHostInvalid)
		}
	}
}
