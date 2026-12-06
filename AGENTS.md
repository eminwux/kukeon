# kukeon

Build, test, and smoke-test conventions for anyone — human or agent — working on this repo. `CLAUDE.md` is a symlink to this file. The web UI under `web/` adds its own rules in [`web/AGENTS.md`](web/AGENTS.md).

## Fast loop

The repo holds two Go modules: the root and `cmd/kukebuild` (BuildKit as a library). `go.work` joins them for editors only and says why: build and test each module on its own, with `GOWORK=off`. The Makefile exports it; on the command line, set it yourself.

```bash
GOWORK=off go test ./internal/<pkg>/   # one package: the inner loop
make test-root        # root module unit tests, without e2e/
make test-kukebuild   # the cmd/kukebuild module
make test-race        # internal/daemon under the race detector
make test-integration # tests behind the integration tag: real containerd and cgroups (root); they skip without
make fmt-check        # the formatter gate of CI's lint job
make lint             # golangci-lint on the lines you changed since origin/main
make web-ui-unit      # web/ type checks and unit tests (needs node_modules)
make help             # every target; a bare `make` prints the same list
```

`make test` runs `test-root` and `test-kukebuild`. `make all` wipes `~/.kukeon/run` and stops every running kukeond before it builds, so build a binary with its own target (`make kuke`, `make kukebuild`).

Use golangci-lint **v2.6.2 built with the Go of `go.mod`**: another release formats differently, and the prebuilt binary refuses to load this module. Install it with `GOTOOLCHAIN=go$(sed -n 's/^go //p' go.mod) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.6.2`.

`main` carries older lint issues, so a plain `golangci-lint run ./...` fails on a clean branch; `make lint` shows only yours.

**Before pushing**, run the local equivalent of every CI gate your change triggers; [`docs/pre-push-checks.md`](docs/pre-push-checks.md) maps each workflow job to its command.

## Code map

[`docs/site/architecture/overview.md`](docs/site/architecture/overview.md) explains how the pieces fit.

- `cmd/main.go`: one binary, dispatched on `argv[0]` to `cmd/kuke` (the CLI) or `cmd/kukeond` (the daemon). Each `kuke` verb is a package under `cmd/kuke/` (`apply`, `get`, `run`, `attach`, `team`, …).
- `pkg/api/kukeonv1`: the client of kukeond's RPC API that `kuke` uses, and `FakeClient` for CLI tests.
- `internal/daemon`: kukeond's RPC service (`rpcservice.go`). It serves each call through `internal/client/local`.
- `internal/client/local`: the in-process `kukeonv1.Client` over the controller, used by the daemon and by `kuke --no-daemon` / `--run-path`.
- `internal/controller` → `internal/controller/runner` → `internal/ctr` (containerd) and `internal/cni` (space networks): desired state to actual state.
- `pkg/api/model/v1beta1` (the API kinds) → `internal/apischeme` (convert, build, normalize) → `internal/modelhub` (the internal types the controller uses).
- `internal/errdefs`: error sentinels shared across packages.
- `internal/webserver`: `kuke serve`, the web UI's server. It embeds `internal/webui/dist`, the console built from `web/`.
- `internal/team`, `pkg/team`, `team/`: `kuke team`, its roles and harnesses.
- `e2e/`: end-to-end tests against a real daemon (`make e2e`).

## Conventions

- **License header:** Apache 2.0 + SPDX copyright header on every new Go file. The `spdx-license-identifier` pre-commit hook checks it.
- **Shared error sentinels:** sentinels shared across packages live in `internal/errdefs/`. A sentinel a `pkg/` package returns goes in `pkg/api/errdefs/`, and `internal/errdefs/` re-exports it under the same name. A sentinel only one package uses may stay in that package.
- **Tests colocated with source:** `foo.go` + `foo_test.go`. CLI command tests follow [`cmd/kuke/TESTING.md`](cmd/kuke/TESTING.md): inject a `kukeonv1.Client` through `shared.MockControllerKey` (`cmd/kuke/shared`).
- **Vocabulary — kukeon has no pods.** Co-located containers form a **cell**; networks belong to **spaces** (one /24 each). Never write "pod": not in prose, messages, identifiers, config/env/flag names, issues or PRs. Only the retired-name checks (`internal/configrename/`, `scripts/dev-init.sh`) may spell it. The `forbidden-vocabulary` pre-commit hook checks it.
- **Web UI:** a change under `web/` follows [`web/AGENTS.md`](web/AGENTS.md): rebuild and commit `internal/webui/dist`, the CRUDL guideline, and the screenshots.
- **CLI behavior:** [`docs/cli-use-cases.md`](docs/cli-use-cases.md) is the source of truth for what each operator workflow must do (exit codes, side effects, idempotency, error paths).
- **Finishing an issue:** if your agent harness provides a `/kuke-common-reflect` skill, run it before ending the task to file any bug or lesson the work surfaced.

## The two default realms

`kuke init` provisions **two** realms, each mapped to its own containerd namespace (see `internal/consts/consts.go`):

| Realm         | Containerd namespace    | Purpose                                                      |
| ------------- | ----------------------- | ------------------------------------------------------------ |
| `default`     | `default.kukeon.io`     | User workloads. Created empty so `kuke create …` has a home. |
| `kuke-system` | `kuke-system.kukeon.io` | System workloads owned by kukeon itself.                     |

The `kukeond` daemon runs inside the **`kuke-system`** realm, in the cell `kuke-system / kukeon / kukeon / kukeond` (realm / space / stack / cell). The `default` realm is left to users, so `kuke purge --cascade` on it can never take down the daemon.

## Local smoke test: `make dev-init`

When a change touches the build path, the daemon, or anything under `/opt/kukeon`, run `KUKEON_PROFILE=dev make dev-init` before opening a PR. [`docs/dev-init.md`](docs/dev-init.md) has what it runs, nested mode, `kuke status`, the manual phases and recovery.

**Prerequisite:** a standalone containerd at `/run/containerd/containerd.sock`, not the docker-private one (`pgrep containerd` may show that one even when the socket is missing). If the socket is missing, run `service containerd start`, or on a host with no init system `containerd > /tmp/containerd.log 2>&1 &`. No docker daemon is needed.

**Daemon parity.** The tail of the output must read:

```
NAME         STATE  AGE  NAMESPACE
-----------  -----  ---  -------------------------
default      Ready  <age>  default.dev.kukeon.io
kuke-system  Ready  <age>  kuke-system.dev.kukeon.io
```

`kuke get realms -o wide` and `kuke get realms -o wide --no-daemon` must produce the same columns, rows, `STATE` and `NAMESPACE` (`AGE` may differ). If only the `--no-daemon` list is populated, the daemon's view of `/opt/kukeon` diverged from the in-process controller.

**If your change touches anything the daemon reads, this check must be in the PR's test plan.** Reviewer agent will flag PRs that miss it.
