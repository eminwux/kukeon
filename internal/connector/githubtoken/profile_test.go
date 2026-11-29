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

package githubtoken_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/connector/githubtoken"
	"github.com/eminwux/kukeon/internal/errdefs"
)

func githubServer(t *testing.T, user string, emails func(w http.ResponseWriter)) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/user":
			_, _ = w.Write([]byte(user))
		case "/user/emails":
			emails(w)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestLookupAccount(t *testing.T) {
	noEmails := func(w http.ResponseWriter) { w.WriteHeader(http.StatusForbidden) }
	cases := []struct {
		name   string
		user   string
		emails func(http.ResponseWriter)
		want   githubtoken.Account
	}{
		{
			name: "public email", user: `{"login":"octocat","id":1,"name":"The Octocat","email":"cat@example.com"}`, emails: noEmails,
			want: githubtoken.Account{
				Login:       "octocat",
				Name:        "The Octocat",
				Email:       "cat@example.com",
				EmailSource: githubtoken.EmailPublic,
			},
		},
		{
			name: "primary verified email", user: `{"login":"octocat","id":1,"name":"The Octocat"}`,
			emails: func(w http.ResponseWriter) {
				_, _ = w.Write(
					[]byte(
						`[{"email":"x@example.com","primary":true,"verified":false},{"email":"p@example.com","primary":true,"verified":true}]`,
					),
				)
			},
			want: githubtoken.Account{
				Login:       "octocat",
				Name:        "The Octocat",
				Email:       "p@example.com",
				EmailSource: githubtoken.EmailPrimary,
			},
		},
		{
			name: "no readable email, no name", user: `{"login":"octocat","id":583231}`, emails: noEmails,
			want: githubtoken.Account{
				Login: "octocat", Name: "octocat", Email: "583231+octocat@users.noreply.github.com", EmailSource: githubtoken.EmailNoReply,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := githubServer(t, tc.user, tc.emails)
			got, err := githubtoken.LookupAccount(context.Background(), server.Client(), server.URL, "tok")
			if err != nil || got != tc.want {
				t.Fatalf("LookupAccount = %+v, %v; want %+v", got, err, tc.want)
			}
			if got.Author() != tc.want.Name+" <"+tc.want.Email+">" {
				t.Errorf("Author = %q", got.Author())
			}
		})
	}
}

func TestLookupAccountFailures(t *testing.T) {
	server := githubServer(t, `{"login":"octocat","id":1}`, func(http.ResponseWriter) {})
	if _, err := githubtoken.LookupAccount(context.Background(), server.Client(), server.URL, "wrong"); !errors.Is(
		err,
		errdefs.ErrGitHubTokenRefused,
	) {
		t.Errorf("wrong token: %v, want ErrGitHubTokenRefused", err)
	}
	big := githubServer(t, `{"login":"`+strings.Repeat("a", 70<<10)+`","id":1}`, func(http.ResponseWriter) {})
	if _, err := githubtoken.LookupAccount(context.Background(), big.Client(), big.URL, "tok"); !errors.Is(
		err,
		errdefs.ErrGitHubUnavailable,
	) {
		t.Errorf("oversized: %v, want ErrGitHubUnavailable", err)
	}
	broken := githubServer(t, `not json`, func(http.ResponseWriter) {})
	_, err := githubtoken.LookupAccount(context.Background(), broken.Client(), broken.URL, "tok")
	if !errors.Is(err, errdefs.ErrGitHubUnavailable) || strings.Contains(err.Error(), "tok") {
		t.Errorf("broken: %v, want ErrGitHubUnavailable without the token", err)
	}
	if _, err = githubtoken.LookupAccount(context.Background(), nil, "http://127.0.0.1:1", "tok"); !errors.Is(
		err,
		errdefs.ErrGitHubUnavailable,
	) {
		t.Errorf("unreachable: %v, want ErrGitHubUnavailable", err)
	}
}
