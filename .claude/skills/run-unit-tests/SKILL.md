---
name: run-unit-tests
description: Run kukeon's Go unit tests the way CI does — the two Go modules separately with GOWORK=off, the daemon package under -race, one package for a fast loop. Use before pushing a Go change, or to check one package while you work. Not for the e2e suite (make e2e, root and containerd) or the web UI tests (web/AGENTS.md).
---

# Run the unit tests

The repository has two Go modules: the root and `cmd/kukebuild`. `go.work` joins them for editors only, and a
workspace build fails, so every command runs with `GOWORK=off`. The Makefile exports it, and this project's
`.claude/settings.json` sets it for every shell command; type it anyway when you copy a command elsewhere.

1. While you work, test the package you changed:

   ```bash
   GOWORK=off go test ./internal/<pkg>/
   GOWORK=off go test -run '^TestName$' ./cmd/kuke/<verb>/
   ```

2. Before pushing, run what CI's `Go unit tests` job runs (see `docs/pre-push-checks.md`):

   ```bash
   make test       # make test-root (root module, without e2e/) + make test-kukebuild
   make test-race  # internal/daemon under the race detector
   ```

   A change only under `cmd/kukebuild` needs `make test-kukebuild`; one that touches `internal/daemon` needs
   `make test-race` too.

3. If a test fails, rerun only it with `-run` and `-count=1` (a cached pass does not rerun), and read the
   test before changing it: a test that pins behaviour is usually right.

Build tags: about 90 test files carry `//go:build !integration`, and one (`internal/controller/runner/create_realm_test.go`) carries `//go:build integration`. The
targets above run the default set. There is no integration target yet; step 4 of the dev-infra epic (#1982)
adds one, and updates this skill when it does.

`make test-root` lists packages with `go list ./...`. With web dependencies installed, `go.mod`'s
`ignore ./web/node_modules` keeps the Go package an npm dependency ships out of that list.
