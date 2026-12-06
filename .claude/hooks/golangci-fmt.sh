#!/bin/sh
# Copyright 2025 Emiliano Spinella (eminwux)
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.
#
# SPDX-License-Identifier: Apache-2.0

# Claude Code PostToolUse hook (Edit, MultiEdit, Write): runs the formatters of
# .golangci.yml (golines, gci, gofumpt) on the Go file the tool just changed,
# as `golangci-lint fmt` does in `make fmt-check`. Only the pinned release
# formats the tree the way CI checks it, so the hook uses golangci-lint v2.6.2
# when it can find one ($GOLANGCI_LINT, PATH, $(go env GOPATH)/bin, or the
# binary the pre-commit hook built) and does nothing otherwise. It always exits
# 0: a missing tool or a failed format must never block an edit.

want="v2.6.2"

input=$(cat) || exit 0
if command -v jq >/dev/null 2>&1; then
	file=$(printf '%s' "$input" | jq -r '.tool_input.file_path // empty' 2>/dev/null)
elif command -v python3 >/dev/null 2>&1; then
	file=$(printf '%s' "$input" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("tool_input",{}).get("file_path",""))' 2>/dev/null)
else
	exit 0
fi

case "$file" in
*.go) ;;
*) exit 0 ;;
esac
[ -f "$file" ] || exit 0

root=${CLAUDE_PROJECT_DIR:-$(pwd)}
case "$file" in
"$root"/*) ;;
*) exit 0 ;;
esac

pinned() {
	[ -n "$1" ] && [ -x "$1" ] && "$1" version 2>/dev/null | grep -q "version ${want#v} "
}

bin=""
for candidate in \
	"${GOLANGCI_LINT:-}" \
	"$(command -v golangci-lint 2>/dev/null)" \
	"$(go env GOPATH 2>/dev/null)/bin/golangci-lint" \
	"$HOME"/.cache/pre-commit/repo*/golangenv-*/bin/golangci-lint; do
	if pinned "$candidate"; then
		bin=$candidate
		break
	fi
done
[ -n "$bin" ] || exit 0

cd "$root" && GOWORK=off "$bin" fmt "$file" >/dev/null 2>&1
exit 0
