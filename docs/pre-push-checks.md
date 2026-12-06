# Pre-push checks

Run the local equivalent of every CI gate your change triggers before pushing.
All of them but the last row are jobs of one workflow,
`.github/workflows/test.yaml`; the docs site is built by
`.github/workflows/mkdocs.yaml`. Each job runs only when the files it covers
changed; the rest show as skipped.

| Job                                         | Runs when these change                                                                                                 | Run locally                                                                                                                                                                                      |
| ------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `Lint (pre-commit)`                         | anything outside `docs/` and `mkdocs.yml`                                                                              | `pre-commit run --files $(git diff --name-only origin/main...HEAD)`, `make fmt-check` and `make goconst-check`                                                                                   |
| `Go unit tests (…)`                         | Go sources, other files under `cmd/` `internal/` `pkg/` `e2e/` `team/`, `kuketeam.yaml`, `go.mod`/`go.sum`, `Makefile` | `make test` and `make test-race`                                                                                                                                                                 |
| `Go vulnerability check`                    | the same as the Go unit tests                                                                                          | `make vulncheck`                                                                                                                                                                                 |
| `Go e2e tests (…)`                          | the same, plus `Dockerfile` (root required)                                                                            | `make e2e`                                                                                                                                                                                       |
| `Web UI tests`                              | `web/**`, `internal/webui/**`, `internal/webserver/**`, `go.mod`/`go.sum`, `Makefile`                                  | `make web-ui-check`, `make web-ui-unit`, `make web-ui-test`, and the packaged-assets test: `go test -c -o /tmp/webui.test ./internal/webui && (cd /tmp && ./webui.test)`                         |
| `Harness tests`                             | `team/harnesses/**`, `pkg/team/harness/**`, `team/team.mk`, …                                                          | `make test-harnesses`                                                                                                                                                                            |
| `Onboarding e2e`                            | `scripts/install.sh`, `internal/team/**`, `internal/webserver/**`, `internal/webui/**`, `web/**`, `team/**`, …         | `make e2e-onboarding` (root required; see [below](#make-e2e-onboarding))                                                                                                                         |
| `Installer tests`                           | `scripts/install.sh`, `docs/site/install.sh`, `scripts/install-test.sh`, `Makefile`                                    | `make install.sh`, `git diff --exit-code docs/site/install.sh`, `bash scripts/install-test.sh`, `bash scripts/install.sh --check`; two more steps change the host (see [below](#installer-jobs)) |
| `Installer tests (host without containerd)` | the same                                                                                                               | `bash scripts/install.sh --check` in a bare `ubuntu:24.04` container must exit non-zero and name containerd (see [below](#installer-jobs))                                                       |
| `Build the site` (`mkdocs.yaml`)            | `docs/site/**`, `mkdocs.yml`, `overrides/**`, `web/apps/local/src/favicon.svg`                                         | `make docs-icon` with no diff, then `make docs-build` (needs mkdocs; see [below](#make-docs-build))                                                                                              |

On a pull request the Go unit and e2e jobs run twice, once per architecture:
`(amd64)` on `ubuntu-latest` and `(arm64)` on `ubuntu-24.04-arm`. On `main`
only the `(amd64)` legs run. Locally you test your host's architecture only;
the other one is left to CI.

A change under `web/` (the frontend's npm workspace) or `internal/webui/dist/`
runs the web UI job and not the Go jobs. The `Detect changed areas` job at the top of
`test.yaml` holds the full path list.

On `main` the same workflow runs as the `test` job of `edge.yaml`, with every
job enabled, and the edge build is published only when the test jobs pass. A
new push to a pull request cancels the runs still in progress for the previous
push.

The lint job runs the hooks from `.pre-commit-config.yaml`, the ones
`pre-commit install` puts on your host, over the files your branch changes,
then `make fmt-check` and `make goconst-check` over the whole tree. Hooks that pass locally pass in CI,
with one exception: [`goconst`](#goconst-and-the-new-lines-filter).

CI runs `make web-ui-test` with four Playwright workers (it sets `CI`); a local
run uses half the host's CPUs. `KUKE_WEB_WORKERS` sets the local count, as a
number or a percentage (`KUKE_WEB_WORKERS=1 make web-ui-test` runs one test at
a time). To reproduce a CI-only failure, run `CI=1 make web-ui-test`.

The same workflow also runs every night, with the `Onboarding e2e` job alone:
it is the one job that depends on things no commit changes.

## `make test-integration`

No CI job runs it: the unit job has no containerd. Run it, as root on a host
with a standalone containerd at `/run/containerd/containerd.sock`, when you
change code the tests behind the `integration` build tag drive:
`internal/controller/runner/create_realm_test.go` creates real realms, with a
containerd namespace and a cgroup each. Without root or the socket the tests
skip and the target passes. `GOWORK=off go vet -tags integration ./...` checks
that the tagged files still compile; the untagged unit tests build with them.

## `make e2e-onboarding`

`make e2e-onboarding` is first-run onboarding against a real daemon: `kuke
init` with a kukeond image built from your tree, `kuke serve`, and a browser
that signs in and follows the Workbench's Get started checklist, then enables
majordomo (`web/apps/local/tests/onboarding.spec.mjs`, started by
`TestOnboarding_WebUI` in `e2e/`). The same test then runs the live-daemon
smoke (`web/apps/local/tests/daemon.spec.mjs`, the `make web-ui-smoke` spec)
against that daemon. On top of what `make e2e` needs it needs:

- Node.js with the frontend's dependencies and the Playwright Chromium:
  `make web-ui`, then `npx playwright install chromium` in `web/apps/local`;
- `git`, and network access to `github.com` and `ghcr.io`. Team init fetches
  the kukeon source at the revision `kuke` was built from: the commit of a
  clean checkout, which must be on GitHub (push the branch first), or branch
  `main` for a modified tree. The agent and majordomo cells pull the claude
  harness image at its pinned version;
- room in containerd's store for that image beside the image build. A kukeon
  dev cell's store is the 8 GiB tmpfs at `/var/lib/containerd` that
  `kuketeam.yaml` declares on the `dev` role. On a host where the store is
  smaller, run `make e2e-onboarding KUKEON_E2E_RECLAIM_BUILD=1`: the test
  then prunes the build's layers before the harness image is pulled.

No vendor login happens: the test fakes the login marker in the agent
template's state volume. Plain `make e2e` skips the test.

The daemon runs under a temporary run path, like the rest of the e2e suite,
in CI too. Majordomo's Config bind-mounts the daemon's socket directory and
its staged `kuke` client, which kukeond resolves to its own run path and
socket when it renders the cell, so the test enables majordomo and checks
that its cell mounts them from the test's run path.

## Installer jobs

The `Installer tests` job runs every check of `scripts/install.sh` on a
hosted runner. These leave the host as it is and run locally too: the copy in
`docs/site/install.sh` is in sync (`make install.sh` with no diff),
`bash scripts/install-test.sh`, `bash scripts/install.sh --check` (it passes
only with a standalone containerd running), and an unknown channel
(`KUKE_CHANNEL=nightly bash scripts/install.sh` exits 2). The other two change
the host: the full-`TMPDIR` check mounts a 1 MiB tmpfs with `sudo`, and the
last step installs the v0.6.1 release into `/usr/local/bin`. Run those in a
throwaway container or leave them to CI.

`Installer tests (host without containerd)` runs `bash scripts/install.sh
--check` in a bare `ubuntu:24.04` container, with only `bash`, `curl` and
`ca-certificates` installed. It must exit non-zero and name containerd in its
hint. Any container runtime reproduces it, for example a kukeon cell or
`docker run --rm -v "$PWD:/src" -w /src ubuntu:24.04 sh -c 'apt-get update && apt-get install -y --no-install-recommends bash curl ca-certificates && bash scripts/install.sh --check'`.

## `make docs-build`

`make docs-build` runs `mkdocs build`, the build step of `mkdocs.yaml`, into
`./build` (`site_dir` in `mkdocs.yml`, ignored by git). mkdocs isn't part of
the Go or Node toolchains: install what the workflow installs, in a virtualenv
if you like, with
`pip install mkdocs-material mkdocs-git-revision-date-localized-plugin`. The
workflow also runs `make docs-icon` and fails when it changes
`docs/site/assets/images/kukeon.svg`. A page that isn't committed yet gets a
`git-revision-date` warning, which goes away once it is committed.

## `make fmt-check`

`make fmt-check` runs the lint job's formatter gate, and `test.yaml` calls
the same target, so the two can't drift. It runs
`GOWORK=off golangci-lint fmt --diff ./...` over the whole tree, including the
separate `cmd/kukebuild` module, and fails on a non-zero exit or on any diff.
It names the cause: a missing `golangci-lint`, a run that failed without
printing a diff (such as a binary built with an older Go, below), or a real
formatting diff. `main` is kept fmt-clean (#1501), so any diff it prints comes
from your branch.
To apply the fixes, run `GOWORK=off golangci-lint fmt ./...` and commit the
result.

Use golangci-lint **v2.6.2**, the `rev` pinned in `.pre-commit-config.yaml`,
built with Go 1.26.11. Another release can format the same source differently,
and the prebuilt v2.6.2 binary is built with an older Go and refuses to load
this module. Point the target at a specific binary with
`make fmt-check GOLANGCI_LINT=/path/to/golangci-lint`. Once the pre-commit hook
has run, it has already built a matching binary under
`~/.cache/pre-commit/repo*/golangenv-1.26.11/bin/golangci-lint`.

## pre-commit hooks

`pre-commit install` installs both the commit-time and push-time hooks, as
listed in `default_install_hook_types`. kukeon's agent harnesses run it in the
project checkout at cell start. Every hook runs at commit time; there is no
commit-message hook, so nothing checks the message. The golangci-lint hook also
runs before a push and reports issues on every line the branch changes since
`origin/main` (`--new-from-merge-base origin/main`), whether committed or not.
Run `git fetch origin main` first so the merge base is current. To run the
hooks by hand on your change set:

```sh
pre-commit run --files $(git diff --name-only origin/main...HEAD)
```

The hook is report-only (no `--fix`, #1455): fix the reported lines by hand.

Two local hooks enforce rules from `AGENTS.md`. `spdx-license-identifier`
fails on a Go file without the line
`// SPDX-License-Identifier: Apache-2.0`; `addlicense` adds the whole header to
a new file but accepts any existing copyright header. `forbidden-vocabulary`
fails on the Kubernetes word for a group of containers, as a word or as part of
a camelCase or snake_case name, in any text file outside the retired-name
checks.

### `make lint` and the lint baseline

`make lint` runs golangci-lint over both modules (the root and
`cmd/kukebuild`) with `--new-from-merge-base origin/main`, so it reports only
issues on lines your branch changed: the scope of the hook in CI. Set
`LINT_BASE` to compare against another ref.

A plain `golangci-lint run ./...` also reports issues that are already on
`main`, so it fails on a clean branch. The baseline, counted with golangci-lint
v2.6.2 on `main` @ `31300d35` with
`GOWORK=off golangci-lint run --max-issues-per-linter=0 --max-same-issues=0 ./...`:

| Module          | Issues | In `_test.go` files |
| --------------- | ------ | ------------------- |
| root            | 485    | 209                 |
| `cmd/kukebuild` | 6      | 1                   |

A change that fixes legacy issues lowers these numbers; update the table when
it does.

### `goconst` and the new-lines filter

`goconst` can pass on your host and fail in CI on the same commit (#1699). It
reports a repeated string once, at one of its occurrences, and golangci-lint
v2.6.2 picks that occurrence by goroutine timing, so the pick changes with the
number of CPUs. The hook then keeps the report only when the picked line is one
your branch changed, and drops it when the line is in a `_test.go` file.

`make goconst-check` closes most of that gap (#1869). The lint job runs it over
the whole root module, without the new-lines filter and without test files, so
its result doesn't depend on the pick. It fails when non-test code alone
repeats a string often enough to be reported, and `main` is kept free of those
findings.

The case that still depends on the pick is a string that reaches the three-use
threshold only when its uses in tests are counted. When you add a use of such a
string outside tests, give it a constant. To see those findings too:

```sh
GOWORK=off golangci-lint run --enable-only goconst ./...
```

Any finding it prints can fail the CI lint job, whichever line it names. It can
also miss one, when the pick is in a test file. Nothing checks this command in
CI, so a finding it prints may already be on `main`.
