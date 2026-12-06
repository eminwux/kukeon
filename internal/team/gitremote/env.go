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

package gitremote

import (
	"context"
	"os"
	"slices"
	"strings"
)

type envKey struct{}

// WithEnv makes every git command run under the returned context start from
// env instead of the process environment: the variables git reads
// (GIT_CONFIG_GLOBAL, GIT_SSH_COMMAND, SSH_AUTH_SOCK, …) and the ones Run
// itself consults (GIT_SSH_COMMAND, GIT_SSH). A staged identity and a
// repository's transport configuration still apply on top of it. Tests use it
// to give each test its own git configuration without changing the process
// environment, so they can run in parallel.
func WithEnv(ctx context.Context, env []string) context.Context {
	return context.WithValue(ctx, envKey{}, slices.Clone(env))
}

// environ is the environment git commands under ctx start from: the one
// WithEnv set, else the process environment.
func environ(ctx context.Context) []string {
	if env, ok := ctx.Value(envKey{}).([]string); ok {
		return slices.Clone(env)
	}
	return os.Environ()
}

// lookupEnv returns the value of key in env, the last one when key repeats,
// as exec.Cmd uses it.
func lookupEnv(env []string, key string) string {
	for _, kv := range slices.Backward(env) {
		if k, v, ok := strings.Cut(kv, "="); ok && k == key {
			return v
		}
	}
	return ""
}
