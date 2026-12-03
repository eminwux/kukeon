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

// Package hostlogin finds a harness login in a folder on this host (issue
// #1877): the folder `kuke connector link` turns into a host login identity,
// and the folder `kuke connector list` and `kuke serve` read a host
// identity's login state from. It runs in the client process, because
// kukeond does not mount the host's home directories.
//
// It reads only what tells the login type apart, and never returns, prints
// or logs credential contents: a Result's Reason names a file and a rule,
// never a value.
package hostlogin

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"github.com/eminwux/kukeon/internal/errdefs"
)

// maxLoginFile bounds the login file read: a login file is a few kilobytes.
const maxLoginFile = 1 << 20

// Env is what detection reads about the invoking user. SystemEnv reads the
// process; tests inject their own.
type Env struct {
	Getenv     func(string) string
	Getuid     func() int
	LookupUID  func(uid string) (*user.User, error)
	LookupName func(name string) (*user.User, error)
}

// SystemEnv is the Env of this process.
func SystemEnv() Env {
	return Env{Getenv: os.Getenv, Getuid: os.Getuid, LookupUID: user.LookupId, LookupName: user.Lookup}
}

// Request names the login to look for.
type Request struct {
	// Connector is the connector's name, for messages.
	Connector string
	// Marker is the login file, relative to the folder: the connector
	// method's login.marker.
	Marker string
	// Dir is the harness's default folder, relative to the user's home: the
	// method's host.dir.
	Dir string
	// Path, when set, is the folder to use instead of the default one.
	Path string
	// Rule tells a login apart from another credential: the method's host
	// block.
	Rule Rule
}

// Rule is how a login file is recognised: the connector definition's host
// block (pkg/team/connector.MethodHost). No connector is named in code.
type Rule struct {
	// Title names the login in messages.
	Title string
	// Requires are JSON dot paths of the login file; any one set means a
	// login. Empty, the file being present is enough.
	Requires []string
	// Unless are `path=value` conditions that mean another credential.
	Unless []string
	// KeyringFile, KeyringKey and KeyringValues name the TOML setting that
	// keeps the login in the system keyring instead. KeyringValues explain a
	// missing login file; KeyringExclusive are the values under which the
	// login file is never used, so one left in the folder is no login.
	KeyringFile      string
	KeyringKey       string
	KeyringValues    []string
	KeyringExclusive []string
}

// State is what Check found in a folder.
type State int

const (
	// NoLogin means the folder holds no login of the kind the connector needs.
	NoLogin State = iota
	// LoggedIn means the folder holds one.
	LoggedIn
	// Unreadable means the folder or its login file cannot be read by this
	// process (another user's folder, say), so whether it holds a login is
	// not known.
	Unreadable
)

// Result is what detection found.
type Result struct {
	// Found reports a login of the kind the connector needs.
	Found bool
	// Dir is the folder, absolute and with symlinks resolved.
	Dir string
	// UID is the user ID that owns Dir.
	UID int
	// Reason says why no login was found, or names the login that was.
	Reason string
}

// Detect resolves the folder a request names and reports whether it holds a
// login for the connector. An error means the folder cannot be resolved at
// all (an unclear home under sudo, a missing or invalid path); a folder that
// holds no login is a Result with Found false.
func Detect(req Request, env Env) (Result, error) {
	dir, err := resolveDir(req, env)
	if err != nil {
		return Result{}, err
	}
	info, err := os.Stat(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Result{}, fmt.Errorf("%w: %s does not exist", errdefs.ErrHostLoginFolder, dir)
		}
		return Result{}, fmt.Errorf("%w: %s: %w", errdefs.ErrHostLoginFolder, dir, err)
	}
	if !info.IsDir() {
		return Result{}, fmt.Errorf("%w: %s is not a directory", errdefs.ErrHostLoginFolder, dir)
	}
	res := Result{Dir: dir, UID: ownerUID(info)}
	res.Found, res.Reason = Inspect(dir, req.Marker, req.Rule)
	return res, nil
}

// Inspect reports whether dir holds a login, and why or why not. A folder
// that cannot be read holds no login as far as Inspect can tell; Check tells
// the two apart.
func Inspect(dir, marker string, rule Rule) (bool, string) {
	state, reason := Check(dir, marker, rule)
	return state == LoggedIn, reason
}

// Check reports what dir holds, and why. It reads the login file at marker
// (relative to dir) and the rule's keyring setting; nothing else. A keyring
// setting under which the login file is never used wins over a login file
// left in the folder.
func Check(dir, marker string, rule Rule) (State, string) {
	if marker == "" || !filepath.IsLocal(marker) {
		return NoLogin, "the connector declares no login file"
	}
	title := rule.Title
	if title == "" {
		title = "a login"
	}
	if usesKeyring(dir, rule, rule.KeyringExclusive) {
		return NoLogin, keyringReason
	}
	data, err := readLoginFile(dir, marker)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if usesKeyring(dir, rule, rule.KeyringValues) {
			return NoLogin, keyringReason
		}
		return NoLogin, marker + " is missing: the folder holds no login"
	case err != nil:
		return Unreadable, marker + " cannot be read: " + safeErr(err)
	}
	found, reason := matchLogin(data, marker, title, rule)
	if found {
		return LoggedIn, reason
	}
	return NoLogin, reason
}

// keyringReason explains a login kept in the system keyring.
const keyringReason = "the login is kept in the system keyring, which a cell cannot use; " +
	"log in separately with `kuke connector login`"

// matchLogin applies the rule's requires and unless conditions to the login
// file's contents.
func matchLogin(data []byte, marker, title string, rule Rule) (bool, string) {
	if len(rule.Requires) == 0 && len(rule.Unless) == 0 {
		return true, title
	}
	var doc map[string]json.RawMessage
	if json.Unmarshal(data, &doc) != nil {
		return false, marker + " is not a valid login file"
	}
	for _, cond := range rule.Unless {
		path, want, _ := strings.Cut(cond, "=")
		if raw, ok := lookup(doc, path); ok && strings.EqualFold(stringValue(raw), want) {
			return false, fmt.Sprintf("%s holds another kind of credential (%s), not %s", marker, path, title)
		}
	}
	if len(rule.Requires) == 0 {
		return true, title
	}
	for _, path := range rule.Requires {
		if raw, ok := lookup(doc, path); ok && isSet(raw) {
			return true, title
		}
	}
	return false, marker + " holds no " + strings.TrimPrefix(strings.TrimPrefix(title, "a "), "an ")
}

// lookup follows a dot path through nested JSON objects, decoding only the
// objects on the path.
func lookup(doc map[string]json.RawMessage, path string) (json.RawMessage, bool) {
	parts := strings.Split(path, ".")
	cur := doc
	for i, part := range parts {
		raw, ok := cur[part]
		if !ok {
			return nil, false
		}
		if i == len(parts)-1 {
			return raw, true
		}
		var next map[string]json.RawMessage
		if json.Unmarshal(raw, &next) != nil {
			return nil, false
		}
		cur = next
	}
	return nil, false
}

// isSet reports whether a JSON value is present and not empty: not null,
// false, "" or an empty object or array.
func isSet(raw json.RawMessage) bool {
	v := strings.TrimSpace(string(raw))
	switch v {
	case "", "null", "false", `""`, "{}", "[]":
		return false
	}
	return true
}

// stringValue is a JSON string's value, or the raw text of another value.
func stringValue(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return strings.TrimSpace(string(raw))
}

// usesKeyring reports whether the rule's TOML setting holds one of keyringValues:
// values that keep the login in the system keyring.
func usesKeyring(dir string, rule Rule, keyringValues []string) bool {
	if rule.KeyringFile == "" || rule.KeyringKey == "" || len(keyringValues) == 0 {
		return false
	}
	data, err := readLoginFile(dir, rule.KeyringFile)
	if err != nil {
		return false
	}
	values := make([]string, len(keyringValues))
	for i, v := range keyringValues {
		values[i] = regexp.QuoteMeta(v)
	}
	re, err := regexp.Compile(`(?m)^\s*` + regexp.QuoteMeta(rule.KeyringKey) +
		`\s*=\s*["'](` + strings.Join(values, "|") + `)["']`)
	return err == nil && re.Match(data)
}

// readLoginFile reads a regular file inside dir without following a symlink
// out of it.
func readLoginFile(dir, name string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxLoginFile))
}

// safeErr keeps the part of a file error that names the failure, not a
// path or contents.
func safeErr(err error) string {
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err.Error()
	}
	return err.Error()
}

// ownerUID is the user ID that owns a file; -1 when the platform does not
// say.
func ownerUID(info os.FileInfo) int {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return int(st.Uid)
	}
	return -1
}

// resolveDir is the folder a request names: Path when set, else the
// harness's folder in the invoking user's home. It is absolute, with
// symlinks resolved.
func resolveDir(req Request, env Env) (string, error) {
	path := strings.TrimSpace(req.Path)
	if path == "" {
		if req.Dir == "" || !filepath.IsLocal(req.Dir) {
			return "", fmt.Errorf("%w: connector %s declares no host folder", errdefs.ErrHostLoginFolder, req.Connector)
		}
		home, err := InvokingHome(env)
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, req.Dir)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("%w: %s: %w", errdefs.ErrHostLoginFolder, path, err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("%w: %s does not exist", errdefs.ErrHostLoginFolder, abs)
		}
		return "", fmt.Errorf("%w: %s: %w", errdefs.ErrHostLoginFolder, abs, err)
	}
	return resolved, nil
}

// InvokingHome is the home directory of the user who ran kuke: under sudo,
// the user sudo was run by, never root. It does not rely on HOME,
// CLAUDE_CONFIG_DIR or CODEX_HOME, which sudo and a service may reset. When it
// cannot tell whose home to use it returns ErrHostHomeUnclear: the caller
// asks for --path instead of guessing.
func InvokingHome(env Env) (string, error) {
	if env.Getuid() != 0 {
		u, err := env.LookupUID(strconv.Itoa(env.Getuid()))
		if err != nil {
			return "", fmt.Errorf("%w: the home of user ID %d is unknown: %w",
				errdefs.ErrHostHomeUnclear, env.Getuid(), err)
		}
		if u.HomeDir == "" {
			return "", fmt.Errorf("%w: the home of user ID %d is unknown", errdefs.ErrHostHomeUnclear, env.Getuid())
		}
		return u.HomeDir, nil
	}
	sudoUID, sudoUser := strings.TrimSpace(env.Getenv("SUDO_UID")), strings.TrimSpace(env.Getenv("SUDO_USER"))
	if sudoUID == "" || sudoUser == "" {
		return "", fmt.Errorf("%w: kuke runs as root, not under sudo", errdefs.ErrHostHomeUnclear)
	}
	if sudoUID == "0" || sudoUser == "root" {
		return "", fmt.Errorf("%w: sudo was run by root", errdefs.ErrHostHomeUnclear)
	}
	byID, err := env.LookupUID(sudoUID)
	if err != nil {
		return "", fmt.Errorf("%w: the home of SUDO_UID %s is unknown: %w", errdefs.ErrHostHomeUnclear, sudoUID, err)
	}
	if byID.HomeDir == "" {
		return "", fmt.Errorf("%w: the home of SUDO_UID %s is unknown", errdefs.ErrHostHomeUnclear, sudoUID)
	}
	byName, err := env.LookupName(sudoUser)
	if err != nil {
		return "", fmt.Errorf("%w: SUDO_USER %s is unknown: %w", errdefs.ErrHostHomeUnclear, sudoUser, err)
	}
	if byName.Uid != byID.Uid || byName.HomeDir != byID.HomeDir {
		return "", fmt.Errorf("%w: SUDO_USER and SUDO_UID name different users", errdefs.ErrHostHomeUnclear)
	}
	return byID.HomeDir, nil
}
