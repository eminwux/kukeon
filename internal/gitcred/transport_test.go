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

package gitcred_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/gitcred"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
)

// TestBuild_Transport is the matrix of #1998's D5: a repo's transport (unset,
// https, ssh) × the default credential covering its host (none, ssh-key,
// basic-auth) × the repo's own credential (none, ssh-key, basic-auth).
func TestBuild_Transport(t *testing.T) {
	private, _ := genKey(t, "ed25519", "")
	read := secrets{
		"default-ssh": sshKeySecret(private), "default-basic": basicSecret("u", "p"),
		"own-ssh": sshKeySecret(private), "own-basic": basicSecret("o", "p"),
	}.read
	const (
		declared = "https://github.com/o/r"
		sshURL   = "git@github.com:o/r"
	)
	type want struct {
		url       string // the plan's URL; "" when the declared URL stands
		repoSSH   bool   // the repo has an ssh config of its own
		repoHelp  bool   // the repo has a credential helper section of its own
		conflicts bool   // AC5's error
	}
	tests := []struct {
		transport, def, own string
		want                want
	}{
		{"", "", "", want{}},
		{"", "default-ssh", "", want{url: sshURL}},
		{"", "default-basic", "", want{}},
		{"", "", "own-ssh", want{url: sshURL, repoSSH: true}},
		{"", "default-basic", "own-ssh", want{url: sshURL, repoSSH: true}},
		{"", "", "own-basic", want{repoHelp: true}},
		{"", "default-ssh", "own-basic", want{repoHelp: true}},

		{"https", "", "", want{}},
		{"https", "default-ssh", "", want{}},
		{"https", "default-basic", "", want{}},
		{"https", "", "own-ssh", want{conflicts: true}},
		{"https", "default-basic", "own-ssh", want{conflicts: true}},
		{"https", "", "own-basic", want{repoHelp: true}},
		{"https", "default-ssh", "own-basic", want{repoHelp: true}},

		{"ssh", "", "", want{url: sshURL}},
		{"ssh", "default-ssh", "", want{url: sshURL}},
		{"ssh", "default-basic", "", want{url: sshURL}},
		{"ssh", "", "own-ssh", want{url: sshURL, repoSSH: true}},
		{"ssh", "default-basic", "own-ssh", want{url: sshURL, repoSSH: true}},
		{"ssh", "", "own-basic", want{conflicts: true}},
		{"ssh", "default-ssh", "own-basic", want{conflicts: true}},
	}
	for _, tt := range tests {
		name := "transport=" + tt.transport + ",default=" + tt.def + ",own=" + tt.own
		t.Run(name, func(t *testing.T) {
			git := &intmodel.ContainerGit{}
			if tt.def != "" {
				git.Credentials = []intmodel.GitCredential{{Host: "github.com", SecretRef: ref(tt.def)}}
			}
			repo := intmodel.ContainerRepo{Name: "src", URL: declared, Target: "/w/src", Transport: tt.transport}
			if tt.own != "" {
				repo.Git = &intmodel.RepoGit{Credential: &intmodel.GitCredential{SecretRef: ref(tt.own)}}
			}
			b, err := gitcred.Build(intmodel.ContainerSpec{Git: git, Repos: []intmodel.ContainerRepo{repo}}, read)
			if tt.want.conflicts {
				if !errors.Is(err, errdefs.ErrSourceTransportConflict) {
					t.Fatalf("Build error = %v, want ErrSourceTransportConflict", err)
				}
				for _, part := range []string{"source src", "transport " + tt.transport, `"` + tt.own + `"`} {
					if !strings.Contains(err.Error(), part) {
						t.Errorf("error %q does not name %s", err, part)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			entry := b.Plan.Repos["src"]
			if entry.URL != tt.want.url {
				t.Errorf("plan URL = %q, want %q", entry.URL, tt.want.url)
			}
			var repoSSH, repoHelp bool
			for _, c := range entry.Config {
				repoSSH = repoSSH || c.Key == "core.sshCommand"
				repoHelp = repoHelp || strings.HasPrefix(c.Key, "credential.")
			}
			if repoSSH != tt.want.repoSSH {
				t.Errorf("own ssh config = %v, want %v (%v)", repoSSH, tt.want.repoSSH, entry.Config)
			}
			if repoHelp != tt.want.repoHelp {
				t.Errorf("own helper = %v, want %v (%v)", repoHelp, tt.want.repoHelp, entry.Config)
			}
		})
	}
}

// TestBuild_TransportRewritesAnySSHAddress is AC3's other address form: a
// source written in scp form with transport https is cloned over HTTPS, and
// a basic-auth default's cell-global helper serves it.
func TestBuild_TransportRewritesAnySSHAddress(t *testing.T) {
	spec := intmodel.ContainerSpec{
		Git: &intmodel.ContainerGit{Credentials: []intmodel.GitCredential{
			{Host: "github.com", SecretRef: ref("token")},
		}},
		Repos: []intmodel.ContainerRepo{
			{Name: "src", URL: "git@github.com:o/r", Target: "/w/src", Transport: gitcred.TransportHTTPS},
		},
	}
	b, err := gitcred.Build(spec, secrets{"token": basicSecret("u", "p")}.read)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	entry := b.Plan.Repos["src"]
	if entry.URL != "https://github.com/o/r" || len(entry.Config) != 0 {
		t.Errorf("plan entry = %+v, want the https URL and no config of its own", entry)
	}
	if cfg := fileOf(t, b, "gitconfig"); !strings.Contains(cfg, `[credential "https://github.com"]`) {
		t.Errorf("the cell-global helper does not cover github.com:\n%s", cfg)
	}
}

// TestDescribe_Transport: a preview resolves a repo's transport as Build
// does: the transport's URL, and only a default credential of its kind.
func TestDescribe_Transport(t *testing.T) {
	typeOf := func(ref intmodel.ContainerSecretRef) string {
		return map[string]string{"key": intmodel.SecretTypeSSHKey, "token": intmodel.SecretTypeBasicAuth}[ref.Name]
	}
	spec := intmodel.ContainerSpec{
		Git: &intmodel.ContainerGit{Credentials: []intmodel.GitCredential{{Host: "github.com", SecretRef: ref("key")}}},
		Repos: []intmodel.ContainerRepo{
			{Name: "https", URL: "git@github.com:o/r", Transport: gitcred.TransportHTTPS},
			{Name: "ssh", URL: "https://github.com/o/r", Transport: gitcred.TransportSSH},
		},
	}
	got := gitcred.Describe(spec, typeOf)
	if got[0].URL != "https://github.com/o/r" || got[0].Credential.Value != "" {
		t.Errorf("https repo = %+v, want the https URL and no credential", got[0])
	}
	if got[1].URL != "git@github.com:o/r" || got[1].CredentialHost != "github.com" {
		t.Errorf("ssh repo = %+v, want the ssh URL and the key", got[1])
	}
}

// TestNeeded_Transport: a repo whose transport moves its URL needs a plan to
// carry the URL; one already written over its transport does not.
func TestNeeded_Transport(t *testing.T) {
	moved := intmodel.ContainerRepo{Name: "r", URL: "git@github.com:o/r", Transport: gitcred.TransportHTTPS}
	if !gitcred.Needed(intmodel.ContainerSpec{Repos: []intmodel.ContainerRepo{moved}}) {
		t.Fatal("a repo the transport moves needs a bundle")
	}
	kept := intmodel.ContainerRepo{Name: "r", URL: "https://github.com/o/r", Transport: gitcred.TransportHTTPS}
	if gitcred.Needed(intmodel.ContainerSpec{Repos: []intmodel.ContainerRepo{kept}}) {
		t.Fatal("a repo already over its transport needs no bundle")
	}
}
