RELEASE_DIR := release

# kukebuild lives in its own Go module (cmd/kukebuild/go.mod, issue #655) whose
# BuildKit closure is deliberately kept apart from the root module's dependency
# graph (the two have clashed before, e.g. the monolithic vs. split
# google.golang.org/genproto). The repo-root go.work wires both modules for
# editor / gopls navigation, but a workspace-union build re-couples those graphs
# and fails with an ambiguous import — the exact coupling this split removes. So
# every build / test here runs per-module (GOWORK=off), matching the
# single-module resolution CI and the Docker builder (no go.work) use. Exported
# so it reaches every recipe.
export GOWORK := off

# ----- Version sourcing -----
# Read the module path straight from go.mod instead of `go list -m`: a
# parse-time `go` call runs on every make invocation (even targets that never
# touch Go, e.g. `make claude`), and when the installed Go is older than
# go.mod's `go` line, GOTOOLCHAIN=auto downloads the newer toolchain just to
# print this path (#1667).
MODULE := $(shell sed -n 's/^module //p' go.mod)

# CI can pass KUKEON_VERSION (e.g., github.ref_name). If not, derive from git.
ifndef KUKEON_VERSION
KUKEON_VERSION = $(shell git describe --tags --always --dirty --match 'v*')
endif

# ----- Docker-related Variables (use the SAME version) -----
KUKEON_REGISTRY ?= eminwux
KUKEON_IMAGE_NAME := kukeon
KUKEON_IMAGE_TAG ?= $(KUKEON_VERSION)
KUKEON_DOCKER_IMAGE := $(KUKEON_REGISTRY)/$(KUKEON_IMAGE_NAME):$(KUKEON_IMAGE_TAG)

# OCI repo path (no tag) that `kuke init` will resolve kukeond from when
# --kukeond-image is not passed. Release pipeline overrides via env.
KUKEON_IMAGE_REPO ?= ghcr.io/eminwux/kukeon

# Directory `install-dev` symlinks the dev binaries into. Override for
# rootless / non-standard PATH layouts (e.g. INSTALL_PREFIX=$HOME/.local/bin).
INSTALL_PREFIX ?= /usr/local/bin

LDFLAGS := -s -w \
	-X $(MODULE)/internal/util/buildinfo.version=$(KUKEON_VERSION) \
	-X $(MODULE)/cmd/config.KukeondImageRepo=$(KUKEON_IMAGE_REPO)

# ----- Build matrix -----
BINS = kuke kukeond kuketty kukepause kukebuild
OS = linux
ARCHS = amd64 arm64

# A bare `make` lists the targets and changes nothing. `make all` still wipes
# ~/.kukeon/run, stops every running kukeond and rebuilds the binaries; it was
# the default goal until #1981.
.DEFAULT_GOAL := help

# Lists every target that has a `## ` description on its rule line, in this
# file and in the files it includes (team/team.mk).
.PHONY: help
help: ## List the targets with a description (what a bare `make` runs)
	@echo 'Usage: make <target>'
	@echo
	@awk 'BEGIN { FS = ":[^#]*## " } /^[a-zA-Z0-9_.-][^:=]*:[^=]*## / { printf "  %-34s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

all: clean kill $(BINS) ## Wipe ~/.kukeon/run, stop kukeond and rebuild every binary

.PHONY: release
release: release-build

.PHONY: kuke kukeond kuketty kukepause kukebuild
kuke: ## Build ./kuke (the CLI, and kukeond by argv[0])
	go build \
	-o kuke \
	-ldflags="$(LDFLAGS)" \
	./cmd/

# kukeond is the same binary as kuke, dispatched by argv[0] basename.
kukeond: kuke ## Symlink ./kukeond to ./kuke
	ln -sf kuke kukeond

# kuketty is the in-container terminal wrapper that replaces sbsh on the OCI
# injection path (issue #165). It is deliberately a separate binary (not
# argv[0]-dispatched from kuke) so its import set stays stdlib + a small pty
# helper, controlling per-process RSS and startup time as attachable-container
# count scales — see the issue body's "Why a separate binary" note.
# Build statically, as release-build does: the wrapper is injected into
# workload images and cannot depend on the build host's libc being available.
kuketty: ## Build ./kuketty, the static in-container terminal wrapper
	CGO_ENABLED=0 go build \
	-o kuketty \
	-ldflags="$(LDFLAGS)" \
	./cmd/kuketty/

# kukepause is the minimal PID 1 for every cell's root (pause) container
# (issue #931). It is built static (CGO_ENABLED=0, no libc) and pre-staged on
# the host by `kuke init` to /opt/kukeon/bin/kukepause, then bind-mounted into
# each root container at /.kukeon/bin/kukepause — it cannot ship inside the kukeond image like
# kuketty because root containers (including kukeond's own) exist before the
# daemon is up. The version ldflags don't apply (it imports no cmd/config), so
# it links with -s -w only.
kukepause: ## Build ./kukepause, the static PID 1 of cell root containers
	CGO_ENABLED=0 go build \
	-o kukepause \
	-ldflags="-s -w" \
	./cmd/kukepause/

# kukebuild is the native image builder that embeds BuildKit as a library
# (issue #522). It lives in its own Go module (cmd/kukebuild/go.mod, issue #655)
# so BuildKit's moby / runc / grpc closure advances independently of the root
# module (which links zero BuildKit packages). Both modules still pin the same
# `go` directive and containerd version, so kukebuild and kukeond build with one
# toolchain against one containerd. The repo-root go.work wires both modules for
# local dev.
# Built from inside its module dir so the workspace resolves the kukebuild
# module's own go.mod/go.sum; the root-binary version ldflags don't apply
# (kukebuild imports no cmd/config), so it links with -s -w only.
kukebuild: ## Build ./kukebuild, the image builder (own module)
	cd cmd/kukebuild && go build \
	-o $(CURDIR)/kukebuild \
	-ldflags="-s -w" \
	.


release-build: ## Cross-build the release binaries for every OS and arch
	# Build for all OS and ARCH combinations
	set -e; \
	for OS in $(OS); do \
		for ARCH in $(ARCHS); do \
			GO111MODULE=on CGO_ENABLED=0 GOOS=$$OS GOARCH=$$ARCH \
			go build -a \
			-trimpath \
			-o kuke-$$OS-$$ARCH \
			-ldflags="$(LDFLAGS)" \
			./cmd; \
			ln -sf kuke-$$OS-$$ARCH kukeond-$$OS-$$ARCH; \
			GO111MODULE=on CGO_ENABLED=0 GOOS=$$OS GOARCH=$$ARCH \
			go build -a \
			-trimpath \
			-o kuketty-$$OS-$$ARCH \
			-ldflags="$(LDFLAGS)" \
			./cmd/kuketty; \
			GO111MODULE=on CGO_ENABLED=0 GOOS=$$OS GOARCH=$$ARCH \
			go build -a \
			-trimpath \
			-o kukepause-$$OS-$$ARCH \
			-ldflags="-s -w" \
			./cmd/kukepause; \
		done \
	done

# release-build deliberately omits kukebuild: it lives in its own Go module
# (issue #655), is not shipped inside the kukeond container image (the Dockerfile
# copies only kuke + kuketty), and is not a published release asset. Cross-build
# it from its module via `make release-build-kukebuild` when a kukebuild release
# artifact is wanted; the root Dockerfile builder (no go.work) never needs the
# BuildKit closure.
.PHONY: release-build-kukebuild
release-build-kukebuild: ## Cross-build kukebuild for every OS and arch
	set -e; \
	for OS in $(OS); do \
		for ARCH in $(ARCHS); do \
			cd $(CURDIR)/cmd/kukebuild && \
			GO111MODULE=on CGO_ENABLED=0 GOOS=$$OS GOARCH=$$ARCH \
			go build -a \
			-trimpath \
			-o $(CURDIR)/kukebuild-$$OS-$$ARCH \
			-ldflags="-s -w" \
			.; \
		done \
	done

clean: ## Wipe ~/.kukeon/run and remove the built binaries
	rm -rf $(HOME)/.kukeon/run/*
	rm -rf kuke kukeond kuketty kukepause kukebuild

kill: ## Stop every running kukeond (killall)
	(killall kukeond || true )

# `make test` covers both modules in the workspace: the root module's unit
# tests (excluding the e2e suite) and the kukebuild module's tests. `go list
# ./...` from the root lists only root-module packages — the nested kukebuild
# module is excluded — so its tests are run explicitly from its module dir.
# Split into per-module sub-targets so CI can run each as its own named step
# and a red run names the failing component (issue #696); `make test` keeps
# running both locally. GOWORK=off (exported above) reaches every sub-recipe.
.PHONY: test test-root test-race test-kukebuild
test: test-root test-kukebuild ## Unit tests of both modules (CI's Go unit job)

test-root: ## Unit tests of the root module, without e2e
	go test $(shell go list ./... | grep -v /e2e)

# The daemon package runs under the race detector on its own: its Serve / Stop
# tests start and stop background loops concurrently, and a plain `go test`
# cannot see a race there (#1600).
test-race: ## Daemon package tests under the race detector
	go test -race ./internal/daemon/...

test-kukebuild: ## Unit tests of the cmd/kukebuild module
	cd cmd/kukebuild && go test ./...

# Tests behind the `integration` build tag drive a real containerd and
# cgroups (internal/controller/runner/create_realm_test.go). They skip at
# runtime without root or /run/containerd/containerd.sock, so the target
# passes, skipping them, on a host that lacks either. The packages are the
# ones holding a tagged file; their untagged unit tests run alongside. CI
# doesn't run this target: its unit job has no containerd. Add
# GOFLAGS=-v to see which tests ran and which skipped.
INTEGRATION_PKGS = $(shell grep -rl --include='*_test.go' -e '^//go:build integration' cmd internal pkg | xargs -r -n1 dirname | sort -u | sed 's|^|./|')

.PHONY: test-integration
test-integration: ## Tests behind the integration tag (root and containerd, else skipped)
	go test -tags integration -count=1 $(INTEGRATION_PKGS)

# The formatter gate of CI's lint job (.github/workflows/test.yaml), callable
# locally so the two cannot drift (#1642). Formatters only (golines, gci,
# gofumpt from .golangci.yml); `fmt` walks files rather than loading packages,
# so ./... also covers the separate cmd/kukebuild module. main is kept
# fmt-clean (#1501), so any diff comes from the branch. Use golangci-lint
# v2.6.2, the `rev` pinned in .pre-commit-config.yaml: another release can
# format the same source differently. Fails on a non-zero exit (config or
# parse error) or on any diff output, and says which of the two it was (#1780):
# a missing binary, or one built with a Go older than go.mod's `go` line (it
# refuses to load the config, exit 3), is a tool problem, not a formatting
# diff. A diff exits 1 and prints `diff`/`---`/`+++` file headers.
GOLANGCI_LINT ?= golangci-lint
GOLANGCI_LINT_VERSION := v2.6.2
GO_VERSION := $(shell sed -n 's/^go //p' go.mod)
GOLANGCI_LINT_INSTALL := GOTOOLCHAIN=go$(GO_VERSION) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

.PHONY: fmt-check
fmt-check: ## Formatter gate of CI's lint job, over the whole tree
	@if ! command -v $(GOLANGCI_LINT) >/dev/null 2>&1; then \
		echo "fmt-check: $(GOLANGCI_LINT) not found on PATH. Install golangci-lint $(GOLANGCI_LINT_VERSION) built with Go $(GO_VERSION): '$(GOLANGCI_LINT_INSTALL)', or point GOLANGCI_LINT at a matching binary." >&2; \
		exit 1; \
	fi; \
	out="$$($(GOLANGCI_LINT) fmt --diff ./... 2>&1)"; rc=$$?; \
	if [ "$$rc" -eq 0 ] && [ -z "$$out" ]; then exit 0; fi; \
	printf '%s\n' "$$out"; \
	if [ "$$rc" -le 1 ] && printf '%s\n' "$$out" | grep -qE '^(diff |--- )'; then \
		echo "golangci-lint formatters would change the files above. Run 'GOWORK=off $(GOLANGCI_LINT) fmt ./...' ($(GOLANGCI_LINT_VERSION)) and commit the result." >&2; \
	else \
		echo "golangci-lint fmt failed (exit $$rc); the output above is not a formatting diff. If it says the Go version used to build golangci-lint is lower than the targeted one, rebuild it with Go $(GO_VERSION): '$(GOLANGCI_LINT_INSTALL)'." >&2; \
	fi; \
	exit 1

# Repeated strings across the root module, without the lint hook's new-lines
# filter, which can drop a finding (#1699, #1869). --tests=false leaves test
# files out: golangci-lint reports a string at one occurrence, picked by
# goroutine timing, and .golangci.yml drops the report when that one is in a
# test file, so counting them would make the result depend on the host.
.PHONY: goconst-check
goconst-check: ## Repeated strings in non-test code (CI's lint job)
	GOWORK=off $(GOLANGCI_LINT) run --tests=false --enable-only goconst ./...

# golangci-lint over the lines this branch changes since LINT_BASE, in both
# modules: the scope of the lint hook in CI, which reports only new issues
# (--new-from-merge-base). main carries a backlog of older issues (the count is
# in docs/pre-push-checks.md), so a plain `golangci-lint run ./...` fails on a
# clean branch; this target shows only the branch's own. Run
# `git fetch origin main` first so the merge base is current.
LINT_BASE ?= origin/main
.PHONY: lint
lint: ## golangci-lint on the lines changed since origin/main, both modules
	@command -v $(GOLANGCI_LINT) >/dev/null 2>&1 || { \
		echo "lint: $(GOLANGCI_LINT) not found on PATH. Install golangci-lint $(GOLANGCI_LINT_VERSION) built with Go $(GO_VERSION): '$(GOLANGCI_LINT_INSTALL)', or point GOLANGCI_LINT at a matching binary." >&2; \
		exit 1; }
	$(GOLANGCI_LINT) run --new-from-merge-base $(LINT_BASE) ./...
	cd cmd/kukebuild && $(GOLANGCI_LINT) run --new-from-merge-base $(LINT_BASE) ./...

# Known vulnerabilities reachable from either module, the standard library
# included. GOTOOLCHAIN pins the run to go.mod's `go` line, the toolchain CI
# and the release build use (setup-go's go-version-file), so the standard
# library checked is the one the binaries ship with and a stale `go` line
# fails here. Each module is checked on its own, like the rest of the build
# (GOWORK=off).
GOVULNCHECK_VERSION := v1.10.0
GOVULNCHECK := GOTOOLCHAIN=go$(GO_VERSION) go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)
.PHONY: vulncheck
vulncheck: ## govulncheck on both modules with go.mod's toolchain
	GOWORK=off $(GOVULNCHECK) ./...
	cd cmd/kukebuild && GOWORK=off $(GOVULNCHECK) ./...

# Ref the e2e suite uses for the local kukeond image. `kukebuild` writes it
# straight into the kuke-system realm's containerd namespace before `go test`
# runs `kuke init --kukeond-image`, so the test does not depend on a published
# registry tag matching `git describe`, nor on a docker daemon. `kukeon.internal`
# is the ICANN-reserved, non-routable host every locally-built kukeon image uses
# (#1063): a stray pull fails fast instead of hitting Docker Hub.
KUKEON_E2E_IMAGE ?= kukeon.internal/kukeond:v0.0.0-e2e
# Scratch dir for the e2e image build, wiped at the start of every run. It
# lives outside the repo because the repo root is the build context.
#   - KUKEON_E2E_BUILD_ROOT: a private BuildKit state root. kukebuild's default
#     root outlives the run, but the suite's uninstall tests delete the
#     kuke-system namespace's snapshots out from under it; a reused cache then
#     fails the next build with "parent snapshot ... does not exist". A fresh
#     root trades cross-run layer caching for a build that cannot reference
#     snapshots the previous run deleted.
#   - KUKEON_E2E_IMAGE_TAR: an OCI archive of the image, exported with `ctr`
#     right after the build. The same uninstall tests drop the image along with
#     the namespace, so the harness re-imports this archive before every
#     `kuke init` instead of relying on the one build surviving.
KUKEON_E2E_STATE_DIR ?= /var/tmp/kukeon-e2e
KUKEON_E2E_BUILD_ROOT := $(KUKEON_E2E_STATE_DIR)/buildroot
KUKEON_E2E_IMAGE_TAR := $(KUKEON_E2E_STATE_DIR)/kukeond.tar

e2e: test-e2e ## End-to-end suite against a real daemon (root, containerd)
.PHONY: test-e2e
# Prerequisites: root, Go, standalone containerd at
# /run/containerd/containerd.sock and `ctr` on PATH. No docker daemon or binary
# and no iproute2 (`ip`) is needed: the harness reads the host network over
# netlink. scripts/e2e-preflight.sh checks all of these (plus
# the freshly built kukebuild and a free /run/kukeon-e2e-network.lock) and exits
# non-zero naming each missing piece before the image build or `go test` start.
#
# The kukeond image is built by kukebuild (BuildKit as a library, host network)
# directly into kuke-system.kukeon.io. `--kukeond-config /dev/null` pins the
# default `.kukeon.io` namespace suffix so a host /etc/kukeon/kukeond.yaml with
# a dev profile cannot redirect the image into kuke-system.dev.kukeon.io — the
# build-side twin of the KUKEOND_CONFIGURATION=/dev/null isolation below.
# `ctr images export` then snapshots it to $(KUKEON_E2E_IMAGE_TAR) for the
# harness's per-test re-import (see KUKEON_E2E_STATE_DIR above).
#
# `env -u KUKEOND_SOCKET` (rather than re-exporting an absent value) keeps the
# AC's "no global KUKEOND_SOCKET for the test run" constraint honest: any
# leftover from an interactive shell — including a parent dev-init.sh that
# pinned `/run/kukeon-dev/kukeond.sock` for the nested daemon — is stripped
# before `go test` so `kuke init --run-path <tempdir>` falls through to the
# per-runPath auto-derivation. The nested probe (`/.kukeon/bin/kuketty`,
# mirrors `scripts/dev-init.sh`) only emits a diagnostic; the unset is
# unconditional because the e2e suite's daemon-bringing tests rely on the
# per-test --run-path → socket derivation in either mode.
#
# `KUKEOND_CONFIGURATION=/dev/null` short-circuits cross-test
# contamination via `/etc/kukeon/kukeond.yaml`: the first test's `kuke init`
# brings up kukeond, which writes the auto-generated default YAML on first
# start (internal/serverconfig.WriteDefault, O_EXCL — first writer wins). That
# YAML hardcodes `spec.socket: /run/kukeon/kukeond.sock` regardless of what
# socket the daemon was launched with (see issue #581). Subsequent tests'
# `kuke init` reads it via applyServerConfiguration, calls
# `viper.Set(KUKEOND_SOCKET, "/run/kukeon/kukeond.sock")`, and trips the
# `viper.IsSet` gate in `applyRunPathImpliesKukeondSocket` — derivation is
# skipped, kukeond comes up on the wrong socket, and the test's
# `unix://<runPath>/kukeond.sock` client dial fails with "no such file or
# directory". Pointing init at `/dev/null` (serverconfig.Load handles the
# zero-byte read as an absent-doc fall-through, returning a zero-value
# document with no error) keeps the contamination out of the init read path.
#
# Issue #284 collapsed KUKE_INIT_SERVER_CONFIGURATION into KUKEOND_CONFIGURATION
# — one env var, one source of truth, the same path the daemon honours.
#
# The build is the e2e-image target, shared with e2e-onboarding below.
.PHONY: e2e-image
e2e-image: kuke kukeond kuketty kukepause kukebuild
	./scripts/e2e-preflight.sh $(CURDIR)
	@echo "Building local kukeond image $(KUKEON_E2E_IMAGE) into kuke-system for e2e"
	rm -rf $(KUKEON_E2E_STATE_DIR) && mkdir -p $(KUKEON_E2E_STATE_DIR)
	./kukebuild --tag $(KUKEON_E2E_IMAGE) --realm kuke-system --kukeond-config /dev/null \
		--root $(KUKEON_E2E_BUILD_ROOT) \
		--build-arg VERSION=v0.0.0-e2e .
	ctr --namespace kuke-system.kukeon.io images export $(KUKEON_E2E_IMAGE_TAR) $(KUKEON_E2E_IMAGE)

# -count=1 keeps a cached pass from standing in for a run, as in
# e2e-onboarding: the suite's inputs (the image, the host) are outside what
# go test hashes.
test-e2e: e2e-image
	@echo "Running e2e tests using binaries in project root"
	@if [ -x /.kukeon/bin/kuketty ]; then \
		echo "[nested mode: kuke init --run-path <tempdir> derives <tempdir>/kukeond.sock; parent dev cell's /run/kukeon/ socket untouched]"; \
	fi
	HOME=$(HOME) PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:$(PATH) \
		E2E_BIN_DIR=$(CURDIR) \
		KUKEON_E2E_IMAGE=$(KUKEON_E2E_IMAGE) \
		KUKEON_E2E_IMAGE_TAR=$(KUKEON_E2E_IMAGE_TAR) \
		KUKEOND_CONFIGURATION=/dev/null \
		env -u KUKEOND_SOCKET go test -v -count=1 ./e2e

# First-run onboarding against a real daemon (issue #1694): `kuke init` with
# the image e2e-image built, `kuke serve`, and a browser that follows the
# Workbench's Get started checklist (web/apps/local/tests/onboarding.spec.mjs,
# started by TestOnboarding_WebUI in e2e/), then the web-ui-smoke spec
# (daemon.spec.mjs) against the same daemon. It has the prerequisites of
# `make e2e` (root, a standalone containerd, CNI plugins) plus Node.js with
# the web workspace's node_modules (`make web-ui`, or `npm ci` in web), the
# Playwright Chromium (`npx playwright install chromium` in web/apps/local),
# git, and network access to github.com and ghcr.io: team
# init fetches the kukeon source at the revision `kuke` was built from, and
# the agent and majordomo cells pull the claude harness image.
#
# KUKEON_E2E_ONBOARDING=1 is what un-skips the test; plain `make e2e` leaves
# it skipped, so the Go e2e job needs no Node.js. -count=1 keeps a cached
# pass from standing in for a run. On a host whose containerd store is small
# (a kukeon dev cell), run it with KUKEON_E2E_RECLAIM_BUILD=1: the test then
# prunes the image build's layers before the harness image is pulled.
#
# The daemon runs under a temporary run path, like the rest of the e2e suite.
# Majordomo's Config mounts the daemon's own socket directory and staged kuke
# client, which kukeond resolves when it renders the cell (#1710).
.PHONY: e2e-onboarding
e2e-onboarding: e2e-image ## Onboarding e2e through the web UI (root, Node.js)
	@echo "Running the onboarding e2e using binaries in project root"
	HOME=$(HOME) PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:$(PATH) \
		E2E_BIN_DIR=$(CURDIR) \
		KUKEON_E2E_IMAGE=$(KUKEON_E2E_IMAGE) \
		KUKEON_E2E_IMAGE_TAR=$(KUKEON_E2E_IMAGE_TAR) \
		KUKEOND_CONFIGURATION=/dev/null \
		KUKEON_E2E_ONBOARDING=1 \
		KUKEON_E2E_RECLAIM_BUILD=$(KUKEON_E2E_RECLAIM_BUILD) \
		env -u KUKEOND_SOCKET go test -v -count=1 -timeout 40m -run '^TestOnboarding_' ./e2e

tag: ## Sign and push the release tag for KUKEON_VERSION
	git tag -s v$(KUKEON_VERSION) -m "Release version $(KUKEON_VERSION)"
	git push origin v$(KUKEON_VERSION)

.PHONY: dev-init
dev-init: ## Rebuild and re-run kuke init with the daemon-parity check
	./scripts/dev-init.sh

# install-dev symlinks the in-tree dev binaries into INSTALL_PREFIX so
# contributors can invoke `kuke` / `kukeond` from anywhere on the host after
# `make dev-init`. Symlinks (not copies) so subsequent `make kuke` rebuilds
# are picked up automatically — a stale hard copy is exactly the footgun a
# dev workflow can't afford. argv[0] dispatch resolves `kukeond` to the
# daemon entrypoint because the basename of the exec path is `kukeond`.
#
# kukebuild and kukepause are symlinked only when they have been built (the
# `[ -f ]` guards), so `kuke build` resolves kukebuild on PATH and `kuke init`
# resolves kukepause on PATH after `make dev-init` (which runs `make kuke
# kukepause kukebuild` before this target) without imposing their builds on a
# plain `make install-dev`. Routing them through INSTALL_PREFIX here keeps a
# single PATH-placement mechanism instead of a second one in dev-init.sh.
.PHONY: install-dev uninstall-dev
install-dev: kuke ## Symlink the dev binaries into INSTALL_PREFIX
	ln -sf kuke kukeond
	sudo ln -sf $(CURDIR)/kuke $(INSTALL_PREFIX)/kuke
	sudo ln -sf $(CURDIR)/kuke $(INSTALL_PREFIX)/kukeond
	@[ -f $(CURDIR)/kukebuild ] && sudo ln -sf $(CURDIR)/kukebuild $(INSTALL_PREFIX)/kukebuild || true
	@[ -f $(CURDIR)/kukepause ] && sudo ln -sf $(CURDIR)/kukepause $(INSTALL_PREFIX)/kukepause || true

uninstall-dev: ## Remove the install-dev symlinks
	sudo rm -f $(INSTALL_PREFIX)/kuke $(INSTALL_PREFIX)/kukeond $(INSTALL_PREFIX)/kukebuild $(INSTALL_PREFIX)/kukepause

# Publish the one-line installer through the mkdocs site: copy
# `scripts/install.sh` (canonical source) into `docs/site/install.sh` so
# `mkdocs build` picks it up and the GitHub Pages workflow serves it at
# https://kukeon.io/install.sh. A CI sync check (the installer job in workflows/test.yaml)
# runs the same `cp` against `--exit-code git diff` to catch drift.
.PHONY: install.sh
install.sh: ## Copy scripts/install.sh to docs/site/install.sh
	cp scripts/install.sh docs/site/install.sh
	chmod +x docs/site/install.sh

# Publish kukeon's icon on the mkdocs site: copy the console's favicon
# `web/apps/local/src/favicon.svg` (canonical source) into
# `docs/site/assets/images/kukeon.svg`, which mkdocs.yml uses as the site's
# favicon and logo. A CI sync check (workflows/mkdocs.yaml) runs the same `cp`
# against `git diff --exit-code` to catch drift.
.PHONY: docs-icon
docs-icon: ## Copy the console favicon to the docs site icon
	mkdir -p docs/site/assets/images
	cp web/apps/local/src/favicon.svg docs/site/assets/images/kukeon.svg

# Publish xterm.js for the landing page's billboard terminal (#1989): copy the
# console's own `@xterm/xterm` (the version in `web/package-lock.json`) from
# `web/node_modules/` into `docs/site/assets/vendor/xterm/`, where
# `overrides/home.html` loads it from. The copies are committed, so the site
# build stays `mkdocs build` alone and the docs workflow runs no npm. Run this
# after `npm ci` in `web/` whenever the lockfile's xterm version changes.
#
# The copy of `xterm.js` drops its last line, the `sourceMappingURL` comment:
# the map is not published, and a browser would ask for it and get a 404.
# `LICENSE` is xterm.js's MIT notice, which a copy must carry. `VERSION` names
# the version copied, to compare with the lockfile.
docs_xterm_src := web/node_modules/@xterm/xterm
docs_xterm_dst := docs/site/assets/vendor/xterm
.PHONY: docs-xterm
docs-xterm: ## Copy the console's xterm.js to the docs site (run `npm ci` in web/ first)
	@test -f $(docs_xterm_src)/lib/xterm.js || { \
		echo "docs-xterm: $(docs_xterm_src) not found. Run 'npm ci' in web/ first." >&2; \
		exit 1; }
	mkdir -p $(docs_xterm_dst)
	sed '/^\/\/# sourceMappingURL=/d' $(docs_xterm_src)/lib/xterm.js > $(docs_xterm_dst)/xterm.js
	cp $(docs_xterm_src)/css/xterm.css $(docs_xterm_dst)/xterm.css
	cp $(docs_xterm_src)/LICENSE $(docs_xterm_dst)/LICENSE
	sed -n 's/^  "version": "\(.*\)",$$/\1/p' $(docs_xterm_src)/package.json > $(docs_xterm_dst)/VERSION

# Build the mkdocs site as the Deploy Docs workflow (workflows/mkdocs.yaml)
# does, into ./build (site_dir in mkdocs.yml). mkdocs is a Python tool:
# install what the workflow installs.
.PHONY: docs-build
docs-build: ## Build the docs site with mkdocs into ./build
	@command -v mkdocs >/dev/null 2>&1 || { \
		echo "docs-build: mkdocs not found on PATH. Install what .github/workflows/mkdocs.yaml installs: 'pip install mkdocs-material mkdocs-git-revision-date-localized-plugin'." >&2; \
		exit 1; }
	mkdocs build

# Built assets are committed so ordinary Go and Docker builds need no Node.js.
# Run explicitly after frontend edits; CI verifies the committed output.
# `npm run build` in the web/ workspace builds every package in order: the
# published @kukeon/api-client, @kukeon/ui and @kukeon/console (with its type
# declarations, so a declaration error fails here), then apps/local, the
# console kuke serve embeds, into internal/webui/dist.
.PHONY: web-ui web-ui-check
web-ui: ## npm ci and build web/ into internal/webui/dist
	cd web && npm ci --no-audit --no-fund && npm run build

web-ui-check: web-ui ## Check the committed internal/webui/dist matches web/
	git diff --exit-code -- internal/webui/dist
	@test -z "$$(git ls-files --others --exclude-standard -- internal/webui/dist)" || \
		{ echo "Untracked generated web assets; regenerate and commit internal/webui/dist" >&2; exit 1; }

# Browser dependencies are installed by web-ui (or npm ci in web); install
# Chromium once with `cd web/apps/local && npx playwright install chromium`.
.PHONY: web-ui-test web-ui-smoke
web-ui-test: kuke ## Playwright browser tests against ./kuke
	cd web/apps/local && npm test

# Type checks and Node unit tests of every web/ workspace package; needs
# node_modules (make web-ui or npm ci in web).
.PHONY: web-ui-unit
web-ui-unit: ## Type checks and unit tests of the web/ packages
	cd web && npm run typecheck && npm run test:unit

# Docs screenshots (#1965): web/apps/local/tests/screenshots.spec.mjs writes 8
# of the 16 PNGs of docs/site/assets/screenshots from fake data, one test per
# image. They come from the embedded console in internal/webui/dist, so run `make web-ui`
# first when the console source changed. SHOTS="<name> <name>" (names without
# .png) rewrites only those images, for a change to one flow: each test title
# starts with its name in brackets, so SHOTS="new" leaves new-shell.png alone.
# Without SHOTS all 8 are rewritten. Do that only in the fixed environment,
# a kukeon dev role cell: the console ships no fonts, so another host renders
# every image differently. Needs Playwright's Chromium
# (cd web/apps/local && npx playwright install --with-deps chromium).
#
# The other 8 images of that directory are live shots (#1974), pictures of a
# real kukeon host: this target never writes them, and refuses a SHOTS that
# names one.
# The npm script names its spec with the directory, tests/screenshots.spec.mjs:
# Playwright matches that argument anywhere in a path, so the bare file name
# would also select live-screenshots.spec.mjs.
docs_screenshots_live := workbench cell-terminal-claude cell-terminal-codex cell-terminal-shell cell-terminal-kali new-agent replay shared-attach
docs_screenshots_empty :=
docs_screenshots_space := $(docs_screenshots_empty) $(docs_screenshots_empty)
docs_screenshots_grep = $(subst $(docs_screenshots_space),|,$(foreach shot,$(SHOTS),\[$(shot)\]))
.PHONY: docs-screenshots docs-screenshots-live
docs-screenshots: kuke ## Regenerate fake-data docs screenshots (SHOTS="<name> ...")
	@for shot in $(filter $(docs_screenshots_live),$(SHOTS)); do \
		echo "$$shot is a live shot; retake it with the live procedure (.claude/skills/docs-screenshots/SKILL.md)" >&2; exit 1; \
	done
	cd web/apps/local && npm run test:screenshots$(if $(strip $(SHOTS)), -- --grep '$(docs_screenshots_grep)')

# The live shots (#1974): web/apps/local/tests/live-screenshots.spec.mjs opens
# pages of the running web UI and writes the 8 PNGs named in
# docs_screenshots_live to KUKE_LIVE_OUT (default /tmp/kukeon-live-shots),
# outside the repository. No other target and no CI job runs it. It needs a
# running kukeond, the web UI of the daemon's host at KUKE_LIVE_URL (default
# http://localhost:5129) and four cells, each named as realm/space/stack/cell:
# a Claude agent (KUKE_LIVE_CLAUDE_CELL), a Codex agent (KUKE_LIVE_CODEX_CELL),
# a Debian Shell (KUKE_LIVE_SHELL_CELL) and a Kali Shell (KUKE_LIVE_KALI_CELL).
# A terminal shot shows the whole terminal, and fails when the session's size
# isn't the browser's. With KUKE_LIVE_HOLD set, each terminal test waits,
# attached, for KUKE_LIVE_OUT/<shot>.go. Follow the docs-screenshots skill's
# live procedure (.claude/skills/docs-screenshots/SKILL.md): it prepares the
# cells and their screens, and each image is checked against its privacy
# checklist before it is copied into docs/site/assets/screenshots.
docs-screenshots-live: kuke ## Take the live docs screenshots (running kukeond)
	cd web/apps/local && npm run test:live-screenshots

# Requires KUKE_WEB_SMOKE_HOST=unix:///path/to/a/running/kukeond.sock.
web-ui-smoke: kuke ## Live-daemon web UI smoke (KUKE_WEB_SMOKE_HOST)
	cd web/apps/local && npm run test:smoke

# kuke team targets (harness checks, role materialization, live team checks).
# Optional so builds that copy only this Makefile (the Dockerfile) still parse.
-include team/team.mk
