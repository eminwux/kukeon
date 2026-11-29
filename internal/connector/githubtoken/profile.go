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

package githubtoken

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/eminwux/kukeon/internal/errdefs"
)

// The account a token belongs to: what fills a git identity's commit author
// from a GitHub token, and the account the token is recorded as checked
// against. The token goes only to GitHub, in the Authorization header; no
// error carries it.

// Where an account's email came from.
const (
	// EmailPublic is the profile's public email.
	EmailPublic = "public"
	// EmailPrimary is the account's primary verified email (/user/emails,
	// which needs the token's email permission).
	EmailPrimary = "primary"
	// EmailNoReply is GitHub's no-reply address for the account: no email
	// could be read.
	EmailNoReply = "noreply"
)

const (
	profileTimeout  = 10 * time.Second
	maxProfileBytes = 64 << 10
)

// Account is a GitHub account as a token reads it.
type Account struct {
	Login string `json:"login"`
	// Name is the profile's display name, the login when it has none.
	Name        string `json:"name"`
	Email       string `json:"email"`
	EmailSource string `json:"emailSource"`
}

// Author is the account as a commit author, `Name <email>`.
func (a Account) Author() string { return a.Name + " <" + a.Email + ">" }

// LookupAccount reads the account a token belongs to from the GitHub API at
// apiBase (GitHubAPI): its login and name, and an email — the public one,
// else the primary verified one, else GitHub's no-reply address. A 401 is
// ErrGitHubTokenRefused; anything else that fails is ErrGitHubUnavailable.
func LookupAccount(ctx context.Context, client *http.Client, apiBase, token string) (Account, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return Account{}, fmt.Errorf("%w: the token is required", errdefs.ErrGitHubToken)
	}
	if client == nil {
		client = http.DefaultClient
	}
	ctx, cancel := context.WithTimeout(ctx, profileTimeout)
	defer cancel()
	base := strings.TrimRight(apiBase, "/")
	var user struct {
		Login string `json:"login"`
		ID    int64  `json:"id"`
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	if err := getJSON(ctx, client, base+"/user", token, &user); err != nil {
		return Account{}, err
	}
	login := strings.TrimSpace(user.Login)
	if login == "" || user.ID == 0 {
		return Account{}, fmt.Errorf("%w: the account has no login", errdefs.ErrGitHubUnavailable)
	}
	account := Account{Login: login, Name: strings.TrimSpace(user.Name), Email: strings.TrimSpace(user.Email)}
	if account.Name == "" {
		account.Name = login
	}
	if account.Email != "" {
		account.EmailSource = EmailPublic
		return account, nil
	}
	// A token without the email permission cannot read the addresses: that is
	// not an error, the no-reply address stands in.
	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := getJSON(ctx, client, base+"/user/emails", token, &emails); err == nil {
		for _, item := range emails {
			if item.Primary && item.Verified && strings.TrimSpace(item.Email) != "" {
				account.Email, account.EmailSource = strings.TrimSpace(item.Email), EmailPrimary
				return account, nil
			}
		}
	} else if errors.Is(err, errdefs.ErrGitHubTokenRefused) {
		return Account{}, err
	}
	account.Email = strconv.FormatInt(user.ID, 10) + "+" + login + "@users.noreply.github.com"
	account.EmailSource = EmailNoReply
	return account, nil
}

// getJSON GETs url with the token and decodes a 2xx answer into out.
func getJSON(ctx context.Context, client *http.Client, url, token string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("%w: %w", errdefs.ErrGitHubUnavailable, err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-Github-Api-Version", "2022-11-28")
	resp, err := client.Do(req)
	if err != nil {
		// The URL is ours; the error never carries the header.
		return fmt.Errorf("%w: %s", errdefs.ErrGitHubUnavailable, describeTransport(err))
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxProfileBytes+1))
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return errdefs.ErrGitHubTokenRefused
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return fmt.Errorf("%w: %s answered %d", errdefs.ErrGitHubUnavailable, url, resp.StatusCode)
	case err != nil:
		return fmt.Errorf("%w: read %s: %w", errdefs.ErrGitHubUnavailable, url, err)
	case len(body) > maxProfileBytes:
		return fmt.Errorf("%w: %s answered more than %d bytes", errdefs.ErrGitHubUnavailable, url, maxProfileBytes)
	}
	if err = json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("%w: %s answered no JSON", errdefs.ErrGitHubUnavailable, url)
	}
	return nil
}

// describeTransport words a transport failure without the request.
func describeTransport(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "no answer in time"
	}
	var urlErr interface{ Unwrap() error }
	if errors.As(err, &urlErr) && urlErr.Unwrap() != nil {
		return urlErr.Unwrap().Error()
	}
	return err.Error()
}
