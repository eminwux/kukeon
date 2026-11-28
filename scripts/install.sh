#!/usr/bin/env bash
# Copyright 2025 Emiliano Spinella (eminwux)
# SPDX-License-Identifier: Apache-2.0
#
# install.sh — one-line installer for kukeon.
#
#   curl -fsSL https://kukeon.io/install.sh | bash
#   curl -fsSL https://kukeon.io/install.sh | KUKE_CHANNEL=stable bash
#   curl -fsSL https://kukeon.io/install.sh | bash -s -- --check
#
# Collapses the multi-step manual install (download → chmod → install →
# hardlink → init → kuke team init → web UI service) into a single invocation.
# Checks but never installs host prerequisites (containerd, cgroups v2,
# iptables; git as a warning) —
# auto-installing those has too much blast radius on arbitrary user systems;
# surface a distro-aware hint instead. After install, `sudo kuke update` keeps
# the host on its channel.
#
# Exit status: 0 on success; 1 on a failed prerequisite, download, install or
# daemon upgrade; 2 on a bad argument or KUKE_CHANNEL; 3 when everything was
# installed but the kuke team could not be stored (`kuke team init` failed or
# git is missing) — the summary names the reason and the command to retry.
#
# Env overrides:
#   KUKE_CHANNEL           edge (default: the newest build of main) or stable
#                          (the latest release tag). KUKE_VERSION alone means
#                          stable; KUKE_VERSION with KUKE_CHANNEL=edge is an
#                          error (edge builds cannot be pinned)
#   KUKE_VERSION           pin a release tag (default: resolve via GitHub API)
#   KUKE_REPO              GitHub repo path (default: eminwux/kukeon — for forks)
#   KUKE_INSTALL_PREFIX    install dir (default: /usr/local/bin)
#   KUKE_SKIP_INIT=1       skip the `kuke init` step
#   KUKE_SKIP_CHECKSUM=1   skip .sha256 verification (NOT recommended)
#   KUKE_SKIP_KUKEBUILD=1  skip downloading/installing kukebuild (disables
#                          `kuke build`; for release tags predating its asset)
#   KUKE_SKIP_DAEMON_UPGRADE=1
#                          on a live host, skip the daemon version check and
#                          keep an intentionally pinned older daemon (preserves
#                          the historical silent-skip behavior)
#   KUKE_SKIP_TEAM_INIT=1  skip `kuke team init` (fresh host) or
#                          `kuke team init --upgrade` (live host)
#   KUKE_SKIP_WEB_UI=1     do not install the kuke-serve.service systemd unit
#                          (the web UI on localhost:5129); run `kuke serve` by
#                          hand instead

set -euo pipefail

KUKE_REPO="${KUKE_REPO:-eminwux/kukeon}"
KUKE_INSTALL_PREFIX="${KUKE_INSTALL_PREFIX:-/usr/local/bin}"
KUKE_VERSION="${KUKE_VERSION:-}"
KUKE_CHANNEL="${KUKE_CHANNEL:-}"
KUKE_SKIP_INIT="${KUKE_SKIP_INIT:-}"
KUKE_SKIP_CHECKSUM="${KUKE_SKIP_CHECKSUM:-}"
KUKE_SKIP_KUKEBUILD="${KUKE_SKIP_KUKEBUILD:-}"
KUKE_SKIP_DAEMON_UPGRADE="${KUKE_SKIP_DAEMON_UPGRADE:-}"
KUKE_SKIP_TEAM_INIT="${KUKE_SKIP_TEAM_INIT:-}"
KUKE_SKIP_WEB_UI="${KUKE_SKIP_WEB_UI:-}"

# The release the assets are downloaded from: `edge` (the rolling prerelease)
# or the stable tag. Set by resolve_channel / do_install.
KUKE_RELEASE_TAG=""
# The immutable kukeond image matching the installed binaries: :sha-<short> on
# edge, :<tag> on stable. Same rule as config.BuildVersion.ImageTag.
KUKEOND_IMAGE=""
# Outcome of the team step: skipped | ok | failed. On failed, the reason and
# the command to retry are kept for the summary; finish then exits
# EXIT_TEAM_INIT_FAILED.
KUKE_TEAM_INIT="skipped"
KUKE_TEAM_INIT_REASON=""
KUKE_TEAM_INIT_CMD=""
EXIT_TEAM_INIT_FAILED=3

# Set by handle_running_daemon when a live host's daemon is older than the
# binaries just installed; main exits non-zero on this so the installer never
# prints an unqualified success banner over a client/daemon version skew.
KUKE_DAEMON_SKEW=""

MODE="install"

# --- Output helpers -----------------------------------------------------------
# Colors are emitted only on a TTY so piped output (e.g. CI logs) stays clean.
if [ -t 1 ] && [ -z "${NO_COLOR:-}" ]; then
    C_RESET=$'\033[0m'
    C_BOLD=$'\033[1m'
    C_GREEN=$'\033[32m'
    C_RED=$'\033[31m'
    C_YELLOW=$'\033[33m'
    C_BLUE=$'\033[34m'
else
    C_RESET=""; C_BOLD=""; C_GREEN=""; C_RED=""; C_YELLOW=""; C_BLUE=""
fi

ok()    { printf '%s✓%s %s\n' "$C_GREEN" "$C_RESET" "$*"; }
warn()  { printf '%s!%s %s\n' "$C_YELLOW" "$C_RESET" "$*" >&2; }
fail()  { printf '%s✗%s %s\n' "$C_RED" "$C_RESET" "$*" >&2; }
step()  { printf '\n%s==>%s %s\n' "$C_BOLD$C_BLUE" "$C_RESET" "$*"; }

usage() {
    cat <<EOF
Usage: install.sh [--check] [--help]

Installs kukeon (kuke + kukeond + kukebuild + kukepause) on a Linux host,
initializes the runtime, stores the kuke team (majordomo) and starts the web
UI on http://localhost:5129. Keep the host current afterwards with
\`sudo kuke update\`.

  --check    Run prerequisite checks only; do not touch the system.
  --help     Show this help.

Env overrides:
  KUKE_CHANNEL           edge (default: newest build of main) or stable (latest
                         release tag). KUKE_VERSION alone implies stable.
  KUKE_VERSION           Pin a release tag (default: resolve latest via GitHub API).
                         Cannot be combined with KUKE_CHANNEL=edge.
  KUKE_REPO              GitHub repo (default: eminwux/kukeon).
  KUKE_INSTALL_PREFIX    Install dir (default: /usr/local/bin).
  KUKE_SKIP_INIT=1       Skip the post-install \`kuke init\` step.
  KUKE_SKIP_CHECKSUM=1   Skip .sha256 verification (NOT recommended).
  KUKE_SKIP_KUKEBUILD=1  Skip kukebuild (disables \`kuke build\`).
  KUKE_SKIP_DAEMON_UPGRADE=1
                         On a live host, skip the daemon version check and keep
                         an intentionally pinned older daemon.
  KUKE_SKIP_TEAM_INIT=1  Skip \`kuke team init\` (or \`--upgrade\` on a live host).
  KUKE_SKIP_WEB_UI=1     Do not install the kuke-serve.service systemd unit.

Exit status:
  0  installed.
  1  a prerequisite, download, install or daemon upgrade failed.
  2  bad argument or KUKE_CHANNEL.
  3  installed, but \`kuke team init\` failed (or git is missing); the summary
     names the reason and the command to retry.
EOF
}

while [ "$#" -gt 0 ]; do
    case "$1" in
        --check) MODE="check"; shift ;;
        -h|--help) usage; exit 0 ;;
        *) fail "unknown argument: $1"; usage >&2; exit 2 ;;
    esac
done

# --- Channel -----------------------------------------------------------------
# Validated before the prerequisite checks so a bad value touches nothing.
# KUKE_VERSION alone means stable; an edge build cannot be pinned.
resolve_channel() {
    if [ -z "$KUKE_CHANNEL" ]; then
        if [ -n "$KUKE_VERSION" ]; then
            KUKE_CHANNEL="stable"
        else
            KUKE_CHANNEL="edge"
        fi
    fi
    case "$KUKE_CHANNEL" in
        edge)
            if [ -n "$KUKE_VERSION" ]; then
                fail "KUKE_VERSION=${KUKE_VERSION} cannot be combined with KUKE_CHANNEL=edge: edge builds cannot be pinned."
                printf '    Use KUKE_CHANNEL=stable KUKE_VERSION=%s, or drop KUKE_VERSION.\n' "$KUKE_VERSION" >&2
                exit 2
            fi
            KUKE_RELEASE_TAG="edge"
            ;;
        stable)
            ;;
        *)
            fail "unknown KUKE_CHANNEL=${KUKE_CHANNEL} (supported: edge, stable)"
            exit 2
            ;;
    esac
}
resolve_channel

# --- Distro detection --------------------------------------------------------
# Used only to render an actionable "install containerd" hint. Falls through
# to a generic message on hosts without /etc/os-release (e.g. some minimal
# container images) — never blocks the prereq check itself.
distro_family() {
    if [ ! -r /etc/os-release ]; then
        echo "unknown"; return
    fi
    # shellcheck disable=SC1091
    . /etc/os-release
    case "${ID:-}${ID_LIKE:+ }${ID_LIKE:-}" in
        *debian*|*ubuntu*) echo "debian" ;;
        *fedora*|*rhel*|*centos*|*rocky*|*almalinux*) echo "rhel" ;;
        *arch*) echo "arch" ;;
        *suse*|*opensuse*) echo "suse" ;;
        *) echo "unknown" ;;
    esac
}

install_hint() {
    local package="$1"
    case "$(distro_family)" in
        debian) echo "    sudo apt-get update && sudo apt-get install -y ${package}" ;;
        rhel)   echo "    sudo dnf install -y ${package}" ;;
        arch)   echo "    sudo pacman -S --noconfirm ${package}" ;;
        suse)   echo "    sudo zypper install -y ${package}" ;;
        *)      echo "    Install '${package}' via your distribution's package manager." ;;
    esac
}

# --- Platform detection ------------------------------------------------------
detect_platform() {
    local kernel arch
    kernel="$(uname -s)"
    arch="$(uname -m)"
    if [ "$kernel" != "Linux" ]; then
        fail "kukeon requires Linux (detected ${kernel})."
        fail "On macOS or Windows, run the installer inside a Linux VM (Multipass, UTM, WSL2)."
        exit 1
    fi
    case "$arch" in
        x86_64|amd64) echo "amd64" ;;
        aarch64|arm64) echo "arm64" ;;
        *)
            fail "unsupported architecture: ${arch} (supported: amd64, arm64)"
            exit 1
            ;;
    esac
}

# --- Prereq checks -----------------------------------------------------------
# Each check returns 0 on success and prints a hint on failure. We collect
# all failures and report them together so the user sees the full picture in
# one pass instead of fixing-and-retrying repeatedly.
PREREQ_FAILURES=0

check_cgroupv2() {
    if ! [ -d /sys/fs/cgroup ]; then
        fail "/sys/fs/cgroup is not a directory"
        printf '    cgroups v2 must be mounted at /sys/fs/cgroup.\n' >&2
        PREREQ_FAILURES=$((PREREQ_FAILURES + 1))
        return 1
    fi
    # `stat -f -c %T` prints the filesystem type. cgroup v2 reports "cgroup2fs";
    # legacy cgroup v1 reports "tmpfs" with a different layout — checking the
    # FS type is the only reliable distinguisher across distros.
    local fstype
    fstype="$(stat -f -c %T /sys/fs/cgroup 2>/dev/null || echo "")"
    if [ "$fstype" != "cgroup2fs" ]; then
        fail "/sys/fs/cgroup is not a cgroup v2 mount (got: ${fstype:-unknown})"
        printf '    Boot the host with systemd.unified_cgroup_hierarchy=1 or enable cgroup v2 in\n' >&2
        printf '    your kernel boot parameters. Most modern distros (Ubuntu 22.04+, Fedora 31+,\n' >&2
        printf '    Debian 11+) default to v2 already.\n' >&2
        PREREQ_FAILURES=$((PREREQ_FAILURES + 1))
        return 1
    fi
    ok "cgroups v2 mounted at /sys/fs/cgroup"
}

# CONTAINERD_SOCK is overridable for scripts/install-test.sh only.
CONTAINERD_SOCK=/run/containerd/containerd.sock

check_containerd() {
    local sock="$CONTAINERD_SOCK"
    if [ ! -S "$sock" ]; then
        fail "containerd socket not found at ${sock}"
        printf '    Install containerd:\n' >&2
        install_hint containerd >&2
        printf '    Then start it:\n' >&2
        printf '      sudo systemctl enable --now containerd\n' >&2
        PREREQ_FAILURES=$((PREREQ_FAILURES + 1))
        return 1
    fi
    # Opportunistic responsiveness probe — only runs when `ctr` is on PATH
    # and we're root, since the containerd socket is typically root:root
    # mode 660 and a non-root probe fails with EACCES (which we'd misread
    # as a stale socket). A stale socket from a crashed daemon is rare but
    # real, and root is the typical invocation context (curl … | sudo bash),
    # so the probe still fires where it matters.
    if [ "$(id -u)" -eq 0 ] && command -v ctr >/dev/null 2>&1; then
        if ! timeout 5 ctr version >/dev/null 2>&1; then
            fail "containerd socket present at ${sock} but not responsive"
            printf '    `ctr version` failed against the socket — containerd may be stopped\n' >&2
            printf '    or in a degraded state. Try:\n' >&2
            printf '      sudo systemctl restart containerd\n' >&2
            PREREQ_FAILURES=$((PREREQ_FAILURES + 1))
            return 1
        fi
        ok "containerd responsive at ${sock} (ctr version OK)"
        return 0
    fi
    ok "containerd socket present at ${sock}"
}

# iptables is a hard requirement: `kuke init` installs a per-space egress
# admission chain for every space, even one with no egress policy (#1076),
# and `kuke init` fails its own preflight without it. nftables-only hosts
# need the iptables-nft shim, which the distro iptables package provides.
#
# iptables lives in /usr/sbin, which is not on a non-root user's PATH on
# Debian, while `kuke init` runs under sudo, whose secure_path has it. So the
# sbin directories are checked too; IPTABLES_SBIN_DIRS is overridable for
# scripts/install-test.sh only.
IPTABLES_SBIN_DIRS="/usr/local/sbin /usr/sbin /sbin"

find_iptables() {
    local dir
    if command -v iptables 2>/dev/null; then
        return 0
    fi
    for dir in $IPTABLES_SBIN_DIRS; do
        if [ -x "${dir}/iptables" ]; then
            echo "${dir}/iptables"
            return 0
        fi
    done
    return 1
}

check_iptables() {
    local path
    if ! path="$(find_iptables)"; then
        fail "iptables not found"
        printf '    kuke init needs iptables for per-space egress admission. Install it:\n' >&2
        install_hint iptables >&2
        printf '    (on nftables-only hosts this provides the iptables-nft shim)\n' >&2
        PREREQ_FAILURES=$((PREREQ_FAILURES + 1))
        return 1
    fi
    ok "iptables found (${path})"
}

# git is needed only by `kuke team init`, which runs after the install. A
# missing git is a warning, not a failure: the install still completes and
# run_team_step reports the skipped team step and exits EXIT_TEAM_INIT_FAILED
# (issue #1694).
check_git() {
    if ! command -v git >/dev/null 2>&1; then
        warn "git not found on PATH — \`kuke team init\` will be skipped after the install"
        printf '    Install git to compose the kuke team:\n' >&2
        install_hint git >&2
        return 0
    fi
    ok "git found ($(command -v git))"
}

# CNI plugins are deliberately NOT checked on the host: kukeond's container
# image bundles them at /opt/cni/bin (Dockerfile cni-plugins stage), and
# `kukeondCellDoc` (internal/controller/bootstrap.go) only bind-mounts CNI
# state directories (/opt/cni/net.d, /var/lib/cni, /opt/cni/cache) from the
# host — not the plugin binaries. Host plugins are needed only by in-process
# workflows (KUKEON_NO_DAEMON=true or explicit --run-path; documented at
# docs/site/cli/commands.md). Requiring them in the default install path
# would force every operator to apt-install a package the standard daemon
# path never reads.
run_prereqs() {
    step "Checking prerequisites"
    check_cgroupv2 || true
    check_containerd || true
    check_iptables || true
    check_git || true
    if [ "$PREREQ_FAILURES" -gt 0 ]; then
        printf '\n' >&2
        fail "${PREREQ_FAILURES} prerequisite check(s) failed — see hints above."
        exit 1
    fi
}

# --- Privilege helper --------------------------------------------------------
# `kuke init` needs to touch /opt/kukeon, /run/kukeon, cgroups, and containerd,
# which all require root. Use the existing sudo session if one is open;
# otherwise the install/init steps will prompt for a password — which is fine
# under `curl | bash` because bash inherits the TTY for sudo's prompt.
SUDO=""
if [ "$(id -u)" -ne 0 ]; then
    if ! command -v sudo >/dev/null 2>&1; then
        fail "running as a non-root user but \`sudo\` is not installed."
        printf '    Re-run this script as root, or install sudo first.\n' >&2
        exit 1
    fi
    SUDO="sudo"
fi

# --- Version resolution ------------------------------------------------------
resolve_latest_version() {
    # Resolve the literal latest release tag via the GitHub API rather than
    # the "/releases/latest" redirect alias — the alias is mutable and can
    # silently roll back to a withdrawn release. The API call returns the
    # exact tag_name we then bake into the download URL and checksum lookup.
    local api_url="https://api.github.com/repos/${KUKE_REPO}/releases/latest"
    local resp
    if ! resp="$(curl -fsSL "$api_url" 2>/dev/null)"; then
        fail "could not query ${api_url} for the latest release tag."
        printf '    Pin a version manually:  KUKE_VERSION=v0.1.0 bash install.sh\n' >&2
        exit 1
    fi
    # Stay grep/sed-only so the script has no jq dependency.
    local tag
    tag="$(printf '%s\n' "$resp" | grep -m1 '"tag_name"' | sed -E 's/.*"tag_name"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/')"
    if [ -z "$tag" ]; then
        fail "could not parse tag_name from GitHub API response."
        exit 1
    fi
    printf '%s\n' "$tag"
}

# resolve_edge_version prints the version of the newest edge build, read from
# the VERSION asset of the rolling `edge` prerelease (uploaded last, so the
# binaries and the image it names are already published).
resolve_edge_version() {
    local url="https://github.com/${KUKE_REPO}/releases/download/edge/VERSION"
    local version
    if ! version="$(curl -fsSL "$url" 2>/dev/null)"; then
        fail "no edge build published yet: could not read ${url}"
        printf '    Install the latest release instead:  KUKE_CHANNEL=stable bash install.sh\n' >&2
        exit 1
    fi
    version="$(printf '%s' "$version" | tr -d '[:space:]')"
    if ! printf '%s\n' "$version" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+-[0-9]+-g[0-9a-f]+$'; then
        fail "the edge VERSION asset at ${url} is malformed: '${version}'"
        printf '    Install the latest release instead:  KUKE_CHANNEL=stable bash install.sh\n' >&2
        exit 1
    fi
    printf '%s\n' "$version"
}

# kukeond_image_for <channel> <version> prints the immutable kukeond image the
# daemon is created from — never :edge or :latest (a reused tag is how a stale
# daemon image survived in #857).
kukeond_image_for() {
    case "$1" in
        edge) printf 'ghcr.io/%s:sha-%s\n' "$KUKE_REPO" "${2##*-g}" ;;
        *) printf 'ghcr.io/%s:%s\n' "$KUKE_REPO" "$2" ;;
    esac
}

# --- Install -----------------------------------------------------------------
# Global so the EXIT trap below can see it after do_install returns. A `local`
# binding would be invisible by the time the trap fires in the outer shell.
INSTALL_TMPDIR=""
cleanup_tmpdir() {
    if [ -n "${INSTALL_TMPDIR}" ] && [ -d "${INSTALL_TMPDIR}" ]; then
        rm -rf "${INSTALL_TMPDIR}"
    fi
}

# A full or unwritable temporary filesystem is reported as that, with a TMPDIR
# hint, not as a failed download (#1343).
tmpdir_hint() {
    printf '    Set TMPDIR to a writable filesystem with free space and retry, for example:\n' >&2
    printf '      mkdir -p "$HOME/.cache"\n' >&2
    printf '      curl -fsSL https://kukeon.io/install.sh | TMPDIR="$HOME/.cache" bash\n' >&2
}

create_install_tmpdir() {
    if ! INSTALL_TMPDIR="$(mktemp -d -t kuke-install.XXXXXX 2>/dev/null)"; then
        fail "could not create a temporary directory under ${TMPDIR:-/tmp}"
        tmpdir_hint
        exit 1
    fi
    if ! : >"${INSTALL_TMPDIR}/.write-test" 2>/dev/null; then
        fail "temporary directory is not writable: ${INSTALL_TMPDIR}"
        tmpdir_hint
        exit 1
    fi
    rm -f "${INSTALL_TMPDIR}/.write-test"
}

# available_kb_for <path> prints the free KiB of the filesystem holding <path>,
# or nothing when df is unavailable.
available_kb_for() {
    if command -v df >/dev/null 2>&1; then
        df -Pk "$1" 2>/dev/null | awk 'NR == 2 {print $4}' || true
    fi
}

# content_length_for <url> prints the asset's Content-Length after redirects,
# or nothing when the header is missing.
content_length_for() {
    curl -fsSLI "$1" 2>/dev/null \
        | awk 'tolower($1) == "content-length:" {gsub("\r", "", $2); len=$2} END {print len}' \
        || true
}

# fetch_verified <asset-name> <dest-path>
# Downloads the per-arch release asset to <dest-path>, fetches its `.sha256`
# companion and verifies the digest (honoring KUKE_SKIP_CHECKSUM). Factored out
# of do_install so `kuke` and `kukebuild` share one download+verify path rather
# than duplicating the checksum logic per binary.
fetch_verified() {
    local asset="$1" dest="$2"
    local asset_url sha_url sha_path
    asset_url="https://github.com/${KUKE_REPO}/releases/download/${KUKE_RELEASE_TAG}/${asset}"
    sha_url="${asset_url}.sha256"
    sha_path="${dest}.sha256"

    step "Downloading ${asset} ${KUKE_VERSION}"
    # Compare free space with the asset size when both are known; skip the
    # check silently when either is missing.
    local asset_bytes avail_kb need_kb
    asset_bytes="$(content_length_for "$asset_url")"
    avail_kb="$(available_kb_for "$INSTALL_TMPDIR")"
    case "$asset_bytes" in '' | *[!0-9]*) asset_bytes="" ;; esac
    case "$avail_kb" in '' | *[!0-9]*) avail_kb="" ;; esac
    if [ -n "$asset_bytes" ] && [ -n "$avail_kb" ]; then
        need_kb=$(((asset_bytes + 1023) / 1024 + 1024))
        if [ "$avail_kb" -lt "$need_kb" ]; then
            fail "not enough free space in temporary directory: ${INSTALL_TMPDIR}"
            printf '    needed:    %s KiB\n' "$need_kb" >&2
            printf '    available: %s KiB\n' "$avail_kb" >&2
            tmpdir_hint
            exit 1
        fi
    fi
    local curl_err="${INSTALL_TMPDIR}/curl.err" curl_rc
    set +e
    curl -fsSL -o "$dest" "$asset_url" 2>"$curl_err"
    curl_rc="$?"
    set -e
    if [ "$curl_rc" -ne 0 ]; then
        fail "download failed: ${asset_url}"
        [ -s "$curl_err" ] && sed 's/^/    /' "$curl_err" >&2
        if [ "$curl_rc" -eq 23 ]; then
            printf '    curl fetched the asset but could not write it to %s\n' "$dest" >&2
            tmpdir_hint
        elif [ "$KUKE_CHANNEL" = "edge" ]; then
            printf '    The edge build may have been replaced during the install; run the installer again,\n' >&2
            printf '    or install the latest release:  KUKE_CHANNEL=stable bash install.sh\n' >&2
        else
            printf '    Confirm KUKE_VERSION=%s exists at\n' "$KUKE_VERSION" >&2
            printf '      https://github.com/%s/releases\n' "$KUKE_REPO" >&2
        fi
        exit 1
    fi
    ok "downloaded $(wc -c <"$dest" | tr -d ' ') bytes"

    step "Verifying checksum (${asset})"
    if [ -n "$KUKE_SKIP_CHECKSUM" ]; then
        warn "KUKE_SKIP_CHECKSUM=1 set — skipping verification (not recommended)."
    elif curl -fsSL -o "$sha_path" "$sha_url" 2>/dev/null; then
        # Releases publish the .sha256 in `sha256sum` format ("<hex>  <name>"),
        # so we take the first field and compare it to a local digest rather
        # than hand-rolling the parser.
        local expected actual
        expected="$(awk '{print $1}' "$sha_path")"
        if [ -z "$expected" ]; then
            fail ".sha256 asset at ${sha_url} is empty or malformed."
            exit 1
        fi
        actual="$(sha256sum "$dest" | awk '{print $1}')"
        if [ "$expected" != "$actual" ]; then
            fail "checksum mismatch for ${asset_url}"
            printf '    expected: %s\n' "$expected" >&2
            printf '    actual:   %s\n' "$actual" >&2
            exit 1
        fi
        ok "sha256 ${actual}"
    else
        fail "no .sha256 asset published at ${sha_url}"
        printf '    Set KUKE_SKIP_CHECKSUM=1 to bypass (NOT recommended), or pin a release\n' >&2
        printf '    that ships a checksum.\n' >&2
        exit 1
    fi
}

do_install() {
    local arch kuke_path kukebuild_path kukepause_path
    arch="$(detect_platform)"

    step "Resolving ${KUKE_CHANNEL} version"
    if [ "$KUKE_CHANNEL" = "edge" ]; then
        KUKE_VERSION="$(resolve_edge_version)"
    elif [ -z "$KUKE_VERSION" ]; then
        KUKE_VERSION="$(resolve_latest_version)"
    fi
    if [ "$KUKE_CHANNEL" = "stable" ]; then
        KUKE_RELEASE_TAG="$KUKE_VERSION"
    fi
    KUKEOND_IMAGE="$(kukeond_image_for "$KUKE_CHANNEL" "$KUKE_VERSION")"
    ok "version: ${KUKE_VERSION} (${KUKE_CHANNEL}; kukeond image ${KUKEOND_IMAGE})"

    create_install_tmpdir
    trap cleanup_tmpdir EXIT
    kuke_path="${INSTALL_TMPDIR}/kuke"
    kukebuild_path="${INSTALL_TMPDIR}/kukebuild"
    kukepause_path="${INSTALL_TMPDIR}/kukepause"

    # kuke is the CLI + daemon (argv[0]-dispatched to kukeond); kukebuild is the
    # docker-free image builder `kuke build` execs; kukepause is the static PID 1
    # `kuke init` stages to /opt/kukeon/bin/kukepause and bind-mounts into every
    # cell's root container. Ship all three so a fresh installer host can build
    # images and bootstrap the runtime without a source checkout (issues #1227,
    # #1241) — without kukebuild, `kuke build` fails with
    # errdefs.ErrKukebuildNotFound; without kukepause, `kuke init` aborts at its
    # "stage kukepause" step.
    #
    # All assets are downloaded + verified into the tmpdir before anything is
    # placed on the system, so a fetch/verify failure leaves the host untouched.
    # KUKE_SKIP_KUKEBUILD skips kukebuild entirely — release tags predating its
    # asset (#1227) have no kukebuild-linux-* to fetch, so an old KUKE_VERSION
    # pin sets it to install kuke alone rather than 404 on the missing asset.
    # kukepause has no skip flag: it is mandatory for `kuke init`, so a release
    # pin too old to ship kukepause-linux-* fails loudly here rather than
    # installing a runtime that cannot bootstrap.
    fetch_verified "kuke-linux-${arch}" "$kuke_path"
    chmod +x "$kuke_path"
    if [ -n "$KUKE_SKIP_KUKEBUILD" ]; then
        warn "KUKE_SKIP_KUKEBUILD=1 set — skipping kukebuild (\`kuke build\` will be unavailable)."
    else
        fetch_verified "kukebuild-linux-${arch}" "$kukebuild_path"
        chmod +x "$kukebuild_path"
    fi
    fetch_verified "kukepause-linux-${arch}" "$kukepause_path"
    chmod +x "$kukepause_path"

    # The edge assets are replaced by every merge to main. A downloaded kuke
    # that does not report the VERSION read above means a new build landed
    # between the downloads; nothing is installed yet, so stop here.
    if [ "$KUKE_CHANNEL" = "edge" ]; then
        local got
        got="$("$kuke_path" version --no-daemon 2>/dev/null | head -n1 || true)"
        if [ "$got" != "Client: ${KUKE_VERSION}" ]; then
            fail "edge build changed during download, run the installer again"
            printf '    expected: Client: %s\n' "$KUKE_VERSION" >&2
            printf '    got:      %s\n' "${got:-<no output>}" >&2
            exit 1
        fi
        ok "downloaded kuke reports ${KUKE_VERSION}"
    fi

    step "Installing to ${KUKE_INSTALL_PREFIX}"
    $SUDO install -m 0755 "$kuke_path" "${KUKE_INSTALL_PREFIX}/kuke"
    # Hardlink — not symlink — because the binary dispatches on argv[0]
    # basename and we want `kukeond` resolved as a real path, not as
    # `kuke -> kukeond` indirection that some shells resolve.
    $SUDO ln -f "${KUKE_INSTALL_PREFIX}/kuke" "${KUKE_INSTALL_PREFIX}/kukeond"
    # kukepause is a distinct static binary (not an argv[0] alias of kuke) that
    # `kuke init` resolves on $PATH / alongside kuke to stage as every cell's
    # PID 1 — install it as a real file so init finds it (issue #1241).
    $SUDO install -m 0755 "$kukepause_path" "${KUKE_INSTALL_PREFIX}/kukepause"
    if [ -n "$KUKE_SKIP_KUKEBUILD" ]; then
        ok "installed kuke + kukeond + kukepause at ${KUKE_INSTALL_PREFIX}"
    else
        # kukebuild is a distinct binary (its own Go module embedding BuildKit),
        # not an argv[0] alias of kuke — install it as a real file so `kuke
        # build` resolves it on PATH.
        $SUDO install -m 0755 "$kukebuild_path" "${KUKE_INSTALL_PREFIX}/kukebuild"
        ok "installed kuke + kukeond + kukebuild + kukepause at ${KUKE_INSTALL_PREFIX}"
    fi

    if [ -n "$KUKE_SKIP_INIT" ]; then
        warn "KUKE_SKIP_INIT=1 set — skipping \`kuke init\`. Run it manually:"
        printf '      sudo kuke init\n'
        return 0
    fi

    step "Initializing the runtime"
    # Idempotency: if the daemon socket exists, init already ran. Skip
    # rather than re-running, because `kuke init` on a healthy host is a
    # no-op only if the prior bootstrap left consistent state — and we
    # cannot reliably detect that from a shell script. But a live daemon
    # older than the binaries we just installed must NOT be declared a
    # success — handle_running_daemon compares versions and surfaces the
    # skew + recreate command instead of an unqualified skip (issue #1260).
    if [ -S /run/kukeon/kukeond.sock ]; then
        handle_running_daemon
        if [ -z "$KUKE_DAEMON_SKEW" ] && [ -z "$KUKE_SKIP_DAEMON_UPGRADE" ]; then
            run_team_step upgrade
        fi
    else
        $SUDO kuke init
        run_team_step init
    fi

    install_systemd_unit
    grant_group_membership
    install_web_ui_unit
}

# --- Running-daemon version gate ---------------------------------------------
# A binary upgrade on a live host leaves the old kukeond running (issue #1260).
# `kuke version --strict` prints the Client/Daemon lines and exits non-zero
# only on a real version mismatch; an unreachable daemon (socket present but
# dead) prints a warning and exits 0, so it falls through to the historical
# skip rather than a recreate.
#
# On a mismatch the installer recreates the daemon from the immutable image of
# the binaries it just installed (issue #1638 reverses #1260's print-only
# choice). The recreate cycles only the kuke-system kukeond cell — workload
# cells and /opt/kukeon/data/default are untouched — and pulls the image
# before it stops anything, so an image that cannot be pulled leaves the old
# daemon running. When the recreate or the follow-up version check fails, the
# installer prints the command, records the skew, and main exits non-zero.
# KUKE_SKIP_DAEMON_UPGRADE=1 keeps an intentionally pinned older daemon.
handle_running_daemon() {
    if [ -n "$KUKE_SKIP_DAEMON_UPGRADE" ]; then
        ok "kukeond already running at /run/kukeon/kukeond.sock — skipping \`kuke init\` (KUKE_SKIP_DAEMON_UPGRADE=1)"
        return 0
    fi

    local kuke_bin="${KUKE_INSTALL_PREFIX}/kuke"
    local version_out
    if version_out="$($SUDO "$kuke_bin" version --strict 2>&1)"; then
        ok "kukeond already running at /run/kukeon/kukeond.sock (version-matched) — skipping \`kuke init\`"
        return 0
    fi

    step "Upgrading kukeond to ${KUKE_VERSION} (${KUKEOND_IMAGE})"
    printf '%s\n' "$version_out" | sed 's/^/    /'
    if $SUDO "$kuke_bin" daemon recreate --kukeond-image "$KUKEOND_IMAGE" &&
        version_out="$($SUDO "$kuke_bin" version --strict 2>&1)" &&
        printf '%s\n' "$version_out" | grep -qxF "Daemon: ${KUKE_VERSION}"; then
        printf '%s\n' "$version_out" | sed 's/^/    /'
        ok "kukeond recreated; client and daemon both report ${KUKE_VERSION}"
        return 0
    fi

    KUKE_DAEMON_SKEW=1
    fail "could not upgrade kukeond to the binaries just installed (client ${KUKE_VERSION}) — leaving a client/daemon version skew."
    printf '%s\n' "$version_out" | sed 's/^/    /' >&2
    printf '\n    Retry the upgrade. Workload cells are untouched — recreate only cycles\n' >&2
    printf '    the kuke-system kukeond cell:\n\n' >&2
    printf '      %ssudo kuke daemon recreate --kukeond-image %s%s\n\n' "$C_BOLD" "$KUKEOND_IMAGE" "$C_RESET" >&2
    printf '    To keep an intentionally pinned older daemon, re-run with KUKE_SKIP_DAEMON_UPGRADE=1.\n' >&2
    return 0
}

# --- kuke team ---------------------------------------------------------------
# run_team_step init|upgrade stores the kuke team (majordomo) on a fresh host,
# or moves a stored one to the revision of the binaries just installed on a
# live host. `kuke init` and `kuke team init` stay two commands: team init is a
# daemon client that fetches github.com/eminwux/kukeon at the binary's commit,
# so it needs git and network access the runtime bootstrap does not. A missing
# git or a failed team step does not undo the install: the rest of the script
# still runs, the summary prints a ✗ line with the reason and the command to
# retry, and finish exits EXIT_TEAM_INIT_FAILED (issue #1694). The web UI's
# Initialize button runs the same step later. Runs through $SUDO because the
# invoking user's kukeon group membership is not active until the next login.
run_team_step() {
    local mode="$1" kuke_bin="${KUKE_INSTALL_PREFIX}/kuke"
    local -a args=(team init)
    if [ "$mode" = "upgrade" ]; then
        args+=(--upgrade)
    fi
    local cmd="sudo kuke ${args[*]}"
    KUKE_TEAM_INIT_CMD="$cmd"
    if [ -n "$KUKE_SKIP_TEAM_INIT" ]; then
        warn "KUKE_SKIP_TEAM_INIT=1 set — skipping \`kuke ${args[*]}\`. Run it later:"
        printf '      %s\n' "$cmd"
        return 0
    fi
    # A pinned older release has no --upgrade; skip without a message.
    if [ "$mode" = "upgrade" ] && ! "$kuke_bin" team init --help 2>/dev/null | grep -q -- '--upgrade'; then
        return 0
    fi
    step "Composing the kuke team (kuke ${args[*]})"
    if ! command -v git >/dev/null 2>&1; then
        KUKE_TEAM_INIT="failed"
        KUKE_TEAM_INIT_REASON="git is not installed (kuke team init fetches the kukeon team sources with git)"
        fail "git is not on PATH — cannot run \`kuke ${args[*]}\`, which fetches the kukeon team sources."
        printf '    Install git, then run:\n      %s\n' "$cmd" >&2
        return 0
    fi
    # The output is captured so the summary can quote the reason; it is
    # printed as soon as the command returns.
    local out rc
    set +e
    out="$($SUDO "$kuke_bin" "${args[@]}" 2>&1)"
    rc="$?"
    set -e
    if [ "$rc" -eq 0 ]; then
        [ -n "$out" ] && printf '%s\n' "$out"
        KUKE_TEAM_INIT="ok"
        ok "kuke team stored"
    else
        [ -n "$out" ] && printf '%s\n' "$out" >&2
        KUKE_TEAM_INIT="failed"
        # The last non-empty line is the command's error; without one, the status.
        KUKE_TEAM_INIT_REASON="$(printf '%s\n' "$out" | awk 'NF {line=$0} END {print line}' | sed -E 's/^[Ee]rror:[[:space:]]*//')"
        if [ -z "$KUKE_TEAM_INIT_REASON" ]; then
            KUKE_TEAM_INIT_REASON="kuke ${args[*]} exited ${rc}"
        fi
        fail "\`kuke ${args[*]}\` failed — the runtime is installed; run it again later:"
        printf '      %s\n' "$cmd" >&2
    fi
    return 0
}

# --- kukeon group membership -------------------------------------------------
# `kuke init` creates the `kukeon` group and lands the daemon socket
# root:kukeon 0o660, so dialing it requires membership in that group. Init
# never touches the invoking user's groups, so the operator who just drove the
# install — the obvious first client — would hit `dial kukeond ... permission
# denied` on the very next command. Grant it here while we still hold root.
#
# Scoped to a non-root $SUDO_USER: a direct-root install has no invoking user to
# grant, and we never silently add other accounts (group membership confers
# daemon access — a real privilege grant, intended only for the operator).
# Idempotent: an already-member user is a clean no-op, not an error.
#
# Group changes only take effect in a NEW login session; KUKE_GROUP_GRANT
# records the outcome so print_next_steps can tell the operator to start one
# (newgrp / re-login) before the first client command.
KUKE_GROUP="kukeon"
KUKE_GROUP_GRANT="skipped" # skipped | added | already

grant_group_membership() {
    # No invoking user to grant when run directly as root (no sudo wrapper).
    if [ -z "${SUDO_USER:-}" ] || [ "$SUDO_USER" = "root" ]; then
        return 0
    fi
    # The group is created by `kuke init`. If it is somehow absent (init was
    # skipped via KUKE_SKIP_INIT, or a partial bootstrap), skip rather than
    # fail the whole install — there is nothing to join yet.
    if ! getent group "$KUKE_GROUP" >/dev/null 2>&1; then
        return 0
    fi
    step "Granting ${SUDO_USER} access to the ${KUKE_GROUP} group"
    if id -nG "$SUDO_USER" 2>/dev/null | tr ' ' '\n' | grep -qxF "$KUKE_GROUP"; then
        KUKE_GROUP_GRANT="already"
        ok "${SUDO_USER} is already a member of the ${KUKE_GROUP} group"
        return 0
    fi
    if $SUDO usermod -aG "$KUKE_GROUP" "$SUDO_USER"; then
        KUKE_GROUP_GRANT="added"
        ok "added ${SUDO_USER} to the ${KUKE_GROUP} group"
    else
        warn "could not add ${SUDO_USER} to the ${KUKE_GROUP} group — add it manually:"
        printf '      sudo usermod -aG %s %s\n' "$KUKE_GROUP" "$SUDO_USER" >&2
    fi
}

# --- systemd unit ------------------------------------------------------------
# Drops /etc/systemd/system/kukeond.service so the daemon survives host and
# containerd restarts (issue #541). Without it, nothing brings kukeond back
# after a reboot — containerd does not restart tasks across its own restart
# and there is no host-level supervisor on the kuke side. The unit invokes
# `kuke daemon start` (the in-process verb, idempotent against an already-
# running daemon) ordered after containerd.service so the daemon's
# containerd client always has a socket to talk to.
#
# Skipped on systemd-less hosts (dev containers, minimal images) with a
# visible notice — the operator falls back to running `sudo kuke daemon start`
# manually after each reboot. Re-running install.sh on a host that already
# has the unit installed overwrites it and runs daemon-reload, so a version
# bump that changes the unit contents picks up cleanly.
SYSTEMD_UNIT_PATH="/etc/systemd/system/kukeond.service"

install_systemd_unit() {
    if ! command -v systemctl >/dev/null 2>&1; then
        step "Configuring host supervisor"
        warn "systemd not detected — skipping kukeond.service unit install."
        printf '    On systemd-less hosts, bring kukeond up after each reboot with:\n' >&2
        printf '      sudo kuke daemon start\n' >&2
        return 0
    fi
    step "Installing kukeond.service systemd unit"
    # Write through a tmpfile + atomic install so a concurrent systemd read of
    # /etc/systemd/system never sees a half-written unit. `install -m 0644`
    # mirrors the perms systemd-supplied units ship with.
    local unit_tmp
    unit_tmp="$(mktemp -t kukeond.service.XXXXXX)"
    cat >"$unit_tmp" <<EOF
[Unit]
Description=kukeon daemon (kukeond)
Documentation=https://kukeon.io
After=containerd.service
Requires=containerd.service

[Service]
# Type=oneshot + RemainAfterExit=yes: \`kuke daemon start\` is an in-process
# verb that brings the kukeond cell up via containerd and then exits;
# containerd supervises the kukeond container once it is running. The unit
# stays "active" so \`systemctl status kukeond\` reports the bootstrap as
# the supervised state, and Restart=on-failure retries the bootstrap if it
# loses a race with containerd.service coming up.
Type=oneshot
RemainAfterExit=yes
ExecStart=${KUKE_INSTALL_PREFIX}/kuke daemon start
Restart=on-failure
RestartSec=5s

[Install]
WantedBy=multi-user.target
EOF
    $SUDO install -m 0644 "$unit_tmp" "$SYSTEMD_UNIT_PATH"
    rm -f "$unit_tmp"
    $SUDO systemctl daemon-reload
    # `enable --now` is idempotent when the daemon is already running (the
    # oneshot ExecStart calls `kuke daemon start`, which itself returns
    # success when the kukeond cell is up). On a fresh host where `kuke
    # init` just ran, the daemon is already live and this call is a no-op
    # start + a real enable; on a re-run after `systemctl disable`, this is
    # the path that re-enables the unit.
    $SUDO systemctl enable --now kukeond.service
    ok "installed and enabled ${SYSTEMD_UNIT_PATH}"
}

# --- Web UI unit -------------------------------------------------------------
# Drops /etc/systemd/system/kuke-serve.service so the web UI is up when the
# installer ends and after every reboot (issue #1694). `kuke serve` is a client
# of kukeond: it dials the daemon socket per request and keeps running while
# the daemon is down, so the unit only orders itself after kukeond.service.
#
# It runs as the invoking user ($SUDO_USER) — the account whose git
# configuration the web UI's team operations fetch with — or as root when the
# installer was not run through sudo. SupplementaryGroups gives the process the
# kukeon group without waiting for the user's next login, which is when the
# membership grant_group_membership just added becomes effective.
#
# Skipped with KUKE_SKIP_WEB_UI=1, and on systemd-less hosts like the daemon
# unit. KUKE_WEB_UI records the outcome for the summary.
WEB_UI_UNIT_PATH="/etc/systemd/system/kuke-serve.service"
WEB_UI_UNIT_NAME="kuke-serve.service"
WEB_UI_LISTEN="localhost:5129"
KUKE_WEB_UI="skipped" # skipped | ok | failed

# web_ui_user prints the account the unit runs as.
web_ui_user() {
    if [ -n "${SUDO_USER:-}" ]; then
        printf '%s\n' "$SUDO_USER"
    else
        printf 'root\n'
    fi
}

# render_web_ui_unit prints the unit file.
render_web_ui_unit() {
    cat <<EOF
[Unit]
Description=kukeon web UI (kuke serve)
Documentation=https://kukeon.io
After=network.target kukeond.service
Wants=kukeond.service

[Service]
# \`kuke serve\` stays in the foreground and serves the web UI on
# ${WEB_UI_LISTEN}. It asks for the login of the web-ui-admin Secret that
# \`kuke init\` created: kuke get secret web-ui-admin --realm kuke-system -o yaml
User=$(web_ui_user)
SupplementaryGroups=${KUKE_GROUP}
ExecStart=${KUKE_INSTALL_PREFIX}/kuke serve --listen ${WEB_UI_LISTEN}
Restart=on-failure
RestartSec=5s

[Install]
WantedBy=multi-user.target
EOF
}

install_web_ui_unit() {
    if [ -n "$KUKE_SKIP_WEB_UI" ]; then
        warn "KUKE_SKIP_WEB_UI=1 set — not installing ${WEB_UI_UNIT_NAME}. Run the web UI by hand:"
        printf '      kuke serve\n'
        return 0
    fi
    if ! command -v systemctl >/dev/null 2>&1; then
        step "Configuring the web UI"
        warn "systemd not detected — skipping ${WEB_UI_UNIT_NAME} unit install."
        printf '    On systemd-less hosts, run the web UI by hand:\n' >&2
        printf '      kuke serve\n' >&2
        return 0
    fi
    step "Installing ${WEB_UI_UNIT_NAME} systemd unit (web UI on ${WEB_UI_LISTEN})"
    local unit_tmp
    unit_tmp="$(mktemp -t kuke-serve.service.XXXXXX)"
    render_web_ui_unit >"$unit_tmp"
    $SUDO install -m 0644 "$unit_tmp" "$WEB_UI_UNIT_PATH"
    rm -f "$unit_tmp"
    $SUDO systemctl daemon-reload
    # enable, then restart rather than `enable --now`: on a re-run the unit is
    # already active, and only a restart picks up the binary just installed.
    # A unit that does not come up (the port is taken by a `kuke serve`
    # started by hand, say) is a warning: the install itself is complete.
    if $SUDO systemctl enable "$WEB_UI_UNIT_NAME" && $SUDO systemctl restart "$WEB_UI_UNIT_NAME" && web_ui_active; then
        KUKE_WEB_UI="ok"
        ok "installed and started ${WEB_UI_UNIT_PATH} (runs as $(web_ui_user))"
    else
        KUKE_WEB_UI="failed"
        warn "${WEB_UI_UNIT_NAME} is installed but did not start. Inspect it with:"
        printf '      sudo systemctl status %s\n' "$WEB_UI_UNIT_NAME" >&2
        printf '      sudo journalctl -u %s -n 50\n' "$WEB_UI_UNIT_NAME" >&2
    fi
}

# web_ui_active reports whether the unit stayed up: a `kuke serve` that cannot
# bind exits at once, so the unit is checked a few times over three seconds.
WEB_UI_SETTLE_SECONDS=1
web_ui_active() {
    for _ in 1 2 3; do
        sleep "$WEB_UI_SETTLE_SECONDS"
        if ! $SUDO systemctl is-active --quiet "$WEB_UI_UNIT_NAME"; then
            return 1
        fi
    done
    return 0
}

# --- Next steps --------------------------------------------------------------
# Surface the kukeon-group requirement before the first client command. After
# grant_group_membership, $SUDO_USER is in the group on disk, but the current
# shell still carries the old group set — so the next `kuke` command would hit
# `dial kukeond ... permission denied`. Tell the operator to start a fresh
# session (newgrp / re-login) first, and state whether we just added them or
# they were already a member so the message stays honest on a re-run.
print_group_note() {
    case "$KUKE_GROUP_GRANT" in
        added)
            cat <<EOF

${C_BOLD}Added ${SUDO_USER} to the ${KUKE_GROUP} group${C_RESET} — this grants access to the kukeon
daemon socket. Group membership only takes effect in a new login session, so
start one before the commands below (log out and back in), or use the no-logout
shortcut:
  ${C_BOLD}newgrp ${KUKE_GROUP}${C_RESET}
EOF
            ;;
        already)
            cat <<EOF

${SUDO_USER} is already in the ${KUKE_GROUP} group. If the commands below fail with
${C_BOLD}dial kukeond ... permission denied${C_RESET}, your shell predates the group grant —
start a new login session or run ${C_BOLD}newgrp ${KUKE_GROUP}${C_RESET} first.
EOF
            ;;
        *)
            : # direct-root install or group not yet created — nothing to surface.
            ;;
    esac
}

# print_web_ui_login prints how to open the web UI and log in (issue #1652).
# With kuke-serve.service running it is a URL to open; otherwise the `kuke
# serve` command to run first. Either way the next step is the Workbench's
# Get started checklist (issue #1694).
# The password is read back from the web-ui-admin Secret `kuke init` creates.
# When the secret is absent or unreadable — KUKE_SKIP_INIT=1, or the installer
# skipped `kuke init` on a host whose daemon was already running — it says to
# run init once. The lookup failing is an expected outcome, not an install
# failure: under `set -euo pipefail` its non-zero status would otherwise abort
# the script here, after a successful install, so it is tolerated explicitly.
print_web_ui_login() {
    _web_password="$($SUDO kuke get secret web-ui-admin --realm kuke-system -o json 2>/dev/null \
        | sed -n 's/^.*"password": *"\([^"]*\)".*$/\1/p' | head -n 1)" || _web_password=""
    if [ -n "$_web_password" ]; then
        if [ "$KUKE_WEB_UI" = "ok" ]; then
            printf '\nOpen the web UI:\n  %shttp://%s%s\n' "$C_BOLD" "$WEB_UI_LISTEN" "$C_RESET"
        else
            printf '\nOpen the web UI:\n  %skuke serve%s   then browse to %shttp://%s%s\n' "$C_BOLD" "$C_RESET" "$C_BOLD" "$WEB_UI_LISTEN" "$C_RESET"
        fi
        cat <<EOF
  user:     ${C_BOLD}root${C_RESET}
  password: ${C_BOLD}${_web_password}${C_RESET}
  read it again: kuke get secret web-ui-admin --realm kuke-system -o yaml
Then follow ${C_BOLD}Get started${C_RESET} on its first page: initialize, log in to Claude or
Codex, set up git and launch your first agent.
EOF
    else
        cat <<EOF

The web UI (${C_BOLD}kuke serve${C_RESET}) needs a login this host does not have yet. Create it once:
  ${C_BOLD}sudo kuke init${C_RESET}
EOF
    fi
    unset _web_password
}

# print_team_init_failure is the summary's ✗ line for a failed team step: the
# reason, the command to retry, and the web UI's Initialize as the other way.
print_team_init_failure() {
    printf '\n%s✗%s kuke team init failed: %s\n' "$C_RED" "$C_RESET" "${KUKE_TEAM_INIT_REASON:-unknown reason}"
    printf '  The runtime is installed, but the kuke team (majordomo) and the agent templates are not stored.\n'
    printf '  Retry:  %s%s%s\n' "$C_BOLD" "${KUKE_TEAM_INIT_CMD:-sudo kuke team init}" "$C_RESET"
    printf '  or choose %sInitialize%s under Get started in the web UI.\n' "$C_BOLD" "$C_RESET"
}

print_next_steps() {
    print_group_note
    cat <<EOF

${C_GREEN}${C_BOLD}✓ kukeon ${KUKE_VERSION} (${KUKE_CHANNEL}) installed and initialized${C_RESET}
EOF
    if [ "$KUKE_TEAM_INIT" = "failed" ]; then
        print_team_init_failure
    fi
    # The web UI comes first: it is where a new host is set up.
    print_web_ui_login
    if [ "$KUKE_TEAM_INIT" = "ok" ]; then
        cat <<EOF

Or stay in the terminal. Talk to the majordomo of the kuke team:
  ${C_BOLD}kuke run --from-config kuke-majordomo-codex${C_RESET}   (or kuke-majordomo-claude)
EOF
    fi
    cat <<EOF

Try your first session — create a cell from an image, list it, start it:
  ${C_BOLD}kuke create cell my-first --image docker.io/library/alpine:3${C_RESET}
  ${C_BOLD}kuke get cells${C_RESET}
  ${C_BOLD}kuke start my-first${C_RESET}

Or, for a one-shot interactive session (create + start + attach):
  ${C_BOLD}kuke run --image docker.io/library/alpine:3${C_RESET}

Or apply a manifest:
  ${C_BOLD}kuke apply -f my-stack.yaml${C_RESET}

Stay current with the ${KUKE_CHANNEL} channel:
  ${C_BOLD}sudo kuke update${C_RESET}

Docs:    https://kukeon.io
Issues:  https://github.com/${KUKE_REPO}/issues
EOF
}

# --- Main --------------------------------------------------------------------
# finish prints the outcome and exits with the installer's status.
finish() {
    # A live host with a daemon older than the just-installed binaries is left
    # in a version skew (handle_running_daemon already printed the recreate
    # command). Exit non-zero with a qualified message instead of the rosy
    # "installed and initialized" banner — the installer must never claim an
    # unqualified success over a skew it just declared (issue #1260).
    if [ -n "$KUKE_DAEMON_SKEW" ]; then
        fail "binaries installed, but the running daemon is older — run the recreate command above to finish the upgrade."
        exit 1
    fi

    print_next_steps

    # Everything was installed, but the kuke team is not stored: say so with
    # a status of its own, so a provisioning script can tell it from a failed
    # install (issue #1694). The ✗ line above carries the reason.
    if [ "$KUKE_TEAM_INIT" = "failed" ]; then
        exit "$EXIT_TEAM_INIT_FAILED"
    fi
    exit 0
}

main() {
    run_prereqs

    if [ "$MODE" = "check" ]; then
        printf '\n'
        ok "all prerequisites satisfied — system is ready for \`bash install.sh\`."
        exit 0
    fi

    do_install
    finish
}

# KUKE_INSTALL_LIB=1 is for scripts/install-test.sh only: it defines the
# functions above and stops here, so a test can call them one at a time.
if [ -z "${KUKE_INSTALL_LIB:-}" ]; then
    main
fi
