---
name: lint-fix
description: Find and fix the golangci-lint and formatter findings a kukeon change introduces, without touching the backlog of older issues on main. Use before pushing a Go change, or when CI's Lint (pre-commit) job fails. Covers getting the pinned golangci-lint, make fmt-check, make lint and make goconst-check.
---

# Fix lint findings

CI's lint job (`docs/pre-push-checks.md`) runs the pre-commit hooks on the changed files, then `make fmt-check`
and `make goconst-check` over the whole tree. `main` carries a backlog of older lint issues (the count is in
`docs/pre-push-checks.md`), so `golangci-lint run ./...` on a clean branch fails: check only your own lines.

1. **Get the pinned linter.** It must be golangci-lint v2.6.2 built with the Go of `go.mod`; another release
   formats differently, and the prebuilt binary refuses this module.

   ```bash
   golangci-lint version   # must say "version 2.6.2 built with go1.26…"
   GOTOOLCHAIN=go$(sed -n 's/^go //p' go.mod) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.6.2
   ```

   Put `$(go env GOPATH)/bin` on `PATH`, or pass `GOLANGCI_LINT=/path/to/golangci-lint` to the make targets.

2. **Format.** `make fmt-check` prints any diff. Apply it with `GOWORK=off golangci-lint fmt ./...`, then make
   sure the diff touches only your files. This project's PostToolUse hook already formats each Go file Claude
   edits when the pinned binary is present.

3. **Lint your lines.** `git fetch origin main`, then `make lint`: golangci-lint on both modules, reporting only
   lines changed since `origin/main`. Fix each finding in the code. Add a `//nolint:<linter> // <reason>` only
   when the finding is wrong for that line, and say why.

4. **Repeated strings.** `make goconst-check` fails when non-test code repeats a string often enough; give it a
   constant. `docs/pre-push-checks.md` § goconst explains the case that only CI can catch.

5. **Hooks.** `pre-commit run --files $(git diff --name-only origin/main...HEAD)` runs every hook CI runs,
   including the SPDX header and vocabulary checks.

Don't fix legacy findings in lines you didn't change as part of an unrelated change: it hides your diff.
