---
description: "What a host needs before installing Kukeon: Linux with cgroups v2, a running containerd, iptables and git, plus Raspberry Pi notes, privileges and disk paths."
---

# Prerequisites

Kukeon (v0.6.0 beta) runs on a single Linux host and relies on these being present before you install the binary:

1. A kernel with **cgroups v2** enabled
2. A running **containerd** daemon
3. **iptables** on the host (required by `kuke init`)
4. **git** (needed only for `kuke team init`)

CNI plugins are bundled inside the `kukeond` container image, so the standard daemon-mediated install path does **not** need them on the host. If you plan to run a promotable caller in in-process mode (`kuke get <kind> --no-daemon`, `kuke purge ... --no-daemon`, or any promotable caller — `get *`, `purge *`, `log`, `refresh`, `restart`, `start`, `stop`, `doctor cgroups` — run with `KUKEON_NO_DAEMON=true` or an explicit `--run-path`), see the [host-CNI note below](#cni-plugins-for-in-process-mode-only).

The [one-line installer](install-linux.md) checks all four for you before touching the system — a missing cgroups v2, containerd or iptables stops it, while a missing git is only a warning; the notes below cover the same checks for operators driving the install manually or debugging a failed installer run.

## Linux with cgroups v2

Kukeon creates its own cgroup subtree rooted at `/kukeon`. That subtree lives under the host's cgroup v2 hierarchy (typically mounted at `/sys/fs/cgroup`).

Check that cgroups v2 is the unified hierarchy:

```bash
$ mount | grep cgroup2
cgroup2 on /sys/fs/cgroup type cgroup2 (...)
```

If you see `cgroup` (v1) instead, enable the unified hierarchy with `systemd.unified_cgroup_hierarchy=1` on the kernel command line and reboot.

Once cgroups v2 is mounted, run the pre-flight to confirm the host's root cgroup delegates the controllers Kukeon needs (`cpu`, `memory`, `pids`, `io`):

```bash
sudo kuke doctor cgroups
```

The check passes silently when delegation is healthy and prints a per-controller diff when it isn't. Pass `--probe` to additionally attempt a write to `/sys/fs/cgroup/cgroup.subtree_control` — useful when you suspect that `+memory` or `+pids` are present in `cgroup.controllers` but blocked from delegation by a parent slice.

## containerd

Kukeon talks to containerd over its default socket at `/run/containerd/containerd.sock`. The path is configurable via `--containerd-socket` on both `kuke` and `kukeond`, but the default works for a stock containerd install on Debian/Ubuntu/Fedora/Arch.

```bash
# Debian/Ubuntu
sudo apt-get install -y containerd

# Fedora
sudo dnf install -y containerd

# Arch
sudo pacman -S containerd

# Verify
sudo systemctl enable --now containerd
sudo ctr version
```

Kukeon uses its own containerd namespaces (one per realm: `<realm>.kukeon.io`). `kuke init` provisions two by default — `default.kukeon.io` for user workloads and `kuke-system.kukeon.io` for the `kukeond` daemon. Kukeon does not interfere with existing containerd namespaces used by Docker, nerdctl, or other tools.

## iptables

Every space gets its own egress admission chain in the host firewall, even a space with no egress policy, and `kuke init` installs one for each space it provisions. Kukeon manages those chains with the `iptables` binary, so `kuke init` fails before writing any state when iptables is not installed. On nftables-only hosts the distro `iptables` package provides the `iptables-nft` shim, which is what Kukeon needs.

```bash
# Debian/Ubuntu
sudo apt-get install -y iptables

# Fedora
sudo dnf install -y iptables

# Arch
sudo pacman -S iptables

# Verify
sudo iptables --version
```

## git

`kuke team init` fetches the kukeon team sources with git. Nothing else needs it: without git the installer still installs and initializes Kukeon, skips `kuke team init`, reports it in the summary and exits with status 3. Install git and run `sudo kuke team init` afterwards.

```bash
# Debian/Ubuntu
sudo apt-get install -y git

# Fedora
sudo dnf install -y git

# Arch
sudo pacman -S git
```

## Raspberry Pi

arm64 is a first-class release target: every release ships `kuke-linux-arm64`, `kukeond-linux-arm64`, and `kukepause-linux-arm64` binaries plus multi-arch (`linux/amd64`, `linux/arm64`) container images, and the [one-line installer](install-linux.md) auto-detects `aarch64`/`arm64` via `uname -m` — no Pi-specific install flags needed.

Raspberry Pi OS is Debian-based, so containerd installs the same way as the Debian/Ubuntu line above:

```bash
sudo apt-get install -y containerd
sudo systemctl enable --now containerd
```

!!! warning "Untested on real hardware — verify with `kuke doctor cgroups`"

    The boot-parameter steps below are documented from upstream Raspberry Pi OS conventions and have **not** been verified on a physical Pi. Raspberry Pi OS historically ships with the cgroup **memory controller disabled** by default. If `sudo kuke doctor cgroups` reports `memory` missing from the delegated controllers, append the following to the single line in `/boot/firmware/cmdline.txt` (`/boot/cmdline.txt` on older releases) and reboot:

    ```
    cgroup_enable=memory cgroup_memory=1
    ```

    After the reboot, `sudo kuke doctor cgroups` should pass and `sudo kuke init` should complete normally. If your results differ, please [open an issue](https://github.com/eminwux/kukeon/issues).

## CNI plugins (for in-process mode only)

The `kukeond` container image bundles the CNI reference plugins at `/opt/cni/bin` inside the container, and the daemon invokes them from there. The standard install path (`kuke init` → daemon-mediated operations) therefore does **not** require host-side CNI plugins.

You only need to install plugins on the host if you plan to run a promotable caller in in-process mode (`kuke get <kind> --no-daemon`, `kuke purge ... --no-daemon`, or any promotable caller — `get *`, `purge *`, `log`, `refresh`, `restart`, `start`, `stop`, `doctor cgroups` — run with `KUKEON_NO_DAEMON=true` or an explicit `--run-path`), which executes controllers in-process via the `kuke` binary instead of routing through `kukeond`. The workload verbs (`apply`, `create *`, `run`, `attach`, `delete *`, `kill *`) route through the daemon-only client after #566/#588 and never run in-process. In that mode `kuke` shells out to plugin binaries at the host's `/opt/cni/bin`. See [in-process mode host prerequisites](../cli/commands.md#in-process-mode-host-prerequisites) for the canonical reference. The in-process path itself is slated for retirement once `ClientFromCmd`'s in-process branch is removed (#566).

If you do need it, install from [containernetworking/plugins](https://github.com/containernetworking/plugins):

```bash
CNI_VERSION=v1.4.1
sudo mkdir -p /opt/cni/bin
curl -L https://github.com/containernetworking/plugins/releases/download/${CNI_VERSION}/cni-plugins-linux-amd64-${CNI_VERSION}.tgz \
  | sudo tar -C /opt/cni/bin -xz
```

At minimum Kukeon needs `bridge`, `host-local`, `loopback`, and `portmap`.

## Root / privileges

Two paths exist, depending on whether the command goes through `kukeond` or bypasses it:

- **Direct host writes need root.** `kuke init`, `kuke daemon reset`, `kuke image load` (in-process by design — image commands run in-process regardless of flags), `kuke doctor cgroups --probe`, and any promotable caller that runs in-process (the `--no-daemon`-accepting commands listed above, plus a promotable caller — `get *`, `purge *`, `log`, `refresh`, `restart`, `start`, `stop`, `doctor cgroups` — run with `KUKEON_NO_DAEMON=true` or an explicit `--run-path`) touch cgroups, netlink, containerd, or `/opt/kukeon` directly. Run them with `sudo`; otherwise they fail fast with a clear "must run as root" error before touching anything.
- **Daemon-routed commands do not need root.** `kuke init` provisions a system `kukeon` group and sets the daemon socket at `/run/kukeon/kukeond.sock` to mode `0660 root:kukeon`. Adding a user to that group (`sudo usermod -aG kukeon $USER`, then re-login) is enough for `kuke get`, `kuke create`, `kuke apply`, `kuke delete`, `kuke log`, and `kuke attach` to work without `sudo`. Writes under `/opt/kukeon` still require root, but they go through the daemon.

See [Getting Started → Daily use without sudo](../getting-started.md#6-daily-use-without-sudo) for the post-init steps.

## Disk paths kukeon touches

| Path                              | Purpose                                                                                                                                   |
| --------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| `/opt/kukeon`                     | Default run path. Stores per-realm/space/stack metadata and runtime state. Configurable via `--run-path`.                                 |
| `/run/kukeon/kukeond.sock`        | Default daemon socket. Configurable via `--socket` (kukeond) and `--host` (kuke).                                                         |
| `/run/kukeon/kukeond.pid`         | Daemon PID file.                                                                                                                          |
| `/opt/cni/net.d`, `/opt/cni/bin`  | Created by `kuke init` if missing. Kukeon writes no conflists here; each space's is `_network.conflist` under the run path.               |
| `/sys/fs/cgroup/kukeon/...`       | Kukeon's cgroup subtree.                                                                                                                  |
| `/var/lib/kukebuild/<namespace>/` | BuildKit build cache, written by `kuke build` — one subdirectory per realm containerd namespace. Swept per-namespace by `kuke uninstall`. |

Nothing is written outside the paths in this table without an explicit flag.

## Next

- [Install on Linux](install-linux.md) — download the release binary
- [Build from source](build-from-source.md) — compile and run a locally built `kuke` / `kukeond`
