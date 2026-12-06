---
description: "Kukeon FAQ: is it a tmux alternative, can Claude Code and Codex run at once, does it run on macOS, and do terminals keep running after you close the browser?"
faq: true
---

# FAQ

## What is Kukeon?

Kukeon runs multiple terminals and AI coding agents side by side in your browser, each in its own isolated container, that keep running when you close the tab. It is an open-source (Apache 2.0), terminal-native and agent-native workbench for Linux, with a web UI at `http://localhost:5129` and a CLI, `kuke`. Install it with `curl -fsSL https://kukeon.io/install.sh | bash`; see [Getting Started](getting-started.md).

## Is Kukeon a tmux alternative?

For keeping terminals running across disconnects and attaching to them from several clients, yes. Unlike tmux, each Kukeon terminal is its own container with its own image and tools, opens in a browser as well as with `kuke attach`, and is recorded; Kukeon does not split one terminal into panes. tmux needs no daemon or containers and runs on macOS. See [Kukeon vs tmux, screen, Zellij, dev containers and Docker](use-cases/kukeon-vs-tmux-screen-zellij-dev-containers.md).

## Can I run Claude Code and Codex at the same time?

Yes. Each agent runs in a cell of its own, so a Claude Code agent and a Codex agent work side by side, each with its own checkout: `kuke create agent --harness claude -a` and `kuke create agent --harness codex -a`, or **New → Standalone agent** in the web UI. OpenCode runs as the harness of a team role. See [Run several AI coding agents in parallel](use-cases/parallel-ai-agents.md).

## Do my terminals keep running when I close the browser?

Yes. A terminal runs in its cell, not in the browser tab or the SSH session you opened it from. Open the cell again in the web UI, or run `kuke attach <cell>`, to resume it. Running containers do not survive a host reboot. See [Persistent terminals](use-cases/persistent-terminals.md).

## Can an AI agent type into a terminal I can watch?

Yes. `kuke screenshot <cell>` prints a terminal's screen and `kuke write <cell>` types into it, while you watch the same terminal in the web UI or with `kuke attach`. There is no per-cell permission or lock: anyone who can reach `kukeond` can do this to any attachable cell. See [Share a terminal with an AI agent or a teammate](use-cases/share-a-terminal.md).

## Is Kukeon free?

Yes. Kukeon is open source under the Apache License 2.0, and you run it on your own Linux host. The AI agents use your own Claude, Codex or model-provider account.

## Do I need Docker or Kubernetes?

No. Kukeon runs containers on containerd directly, with CNI networks and cgroups, through its own daemon, `kukeond`. It can run on a host that also runs Docker.

## Can several people use one Kukeon host?

They can share it, but not as separate users. The web UI has one admin login, there are no per-user accounts, and anyone signed in, or in the `kukeon` group, can attach to any cell. Share a host only with people you trust.

## How is Kukeon different from Docker?

Docker organizes containers in a flat list. Kukeon organizes them in a fixed, explicit hierarchy (Realm → Space → Stack → Cell → Container), where each layer maps to a real Linux primitive (containerd namespace, CNI network, cgroup subtree).

Put differently: Docker gives you one container at a time; Kukeon gives you a place to put many containers that share network, cgroups, or tenancy on purpose. See [Concepts → Overview](concepts/overview.md).

## How is Kukeon different from Kubernetes?

Kubernetes is a distributed control plane with schedulers, controllers, etcd, API servers, and a CNI story that assumes multiple nodes. Kukeon is a single-host daemon that drives containerd, CNI, and cgroups directly. There's no scheduler, no etcd, no API server on port 6443.

Coming from Kubernetes, the closest mapping is:

- Containers that Kubernetes co-locates in one shared network namespace ≈ one Kukeon cell
- Kubernetes namespace ≈ Kukeon realm (a tenancy boundary)

Scale, resiliency, and multi-node concerns are deliberately out of scope.

## I have outgrown `docker compose`. Do I need Kubernetes?

Not for one host. Kukeon gives a single Linux host an explicit `Realm → Space → Stack → Cell → Container` hierarchy, with one CNI network per space and one cgroup subtree per layer, and no distributed control plane. Multi-node clusters and cross-region orchestration are out of scope: Kukeon is not a Kubernetes replacement.

## Can I run Kukeon and Docker on the same host?

Yes. Kukeon uses its own containerd namespaces (`<realm>.kukeon.io` — `default.kukeon.io` and `kuke-system.kukeon.io` after `kuke init`). Docker uses `moby`. The two never see each other's containers.

## Can I run Kukeon without the daemon?

Mostly, yes — but the explicit `--no-daemon` flag has been retired on daemon-routed workload commands (see #222). To run in-process you can either set `KUKEON_NO_DAEMON=true` in the environment, or pass an explicit `--run-path /some/path` (which auto-promotes to in-process mode). `--no-daemon` is still accepted on the commands where it remains an explicit toggle: `kuke init`, `kuke uninstall`, `kuke purge`, and every `kuke get <kind>` (the `get` kinds were retained per a user override on the original #222 AC so the in-process escape hatch stays available for every resource lookup, not just `get realm`).

See [Client and daemon](concepts/client-and-daemon.md).

## Does Kukeon work on macOS?

No. Kukeon is Linux only: it needs Linux-specific primitives such as cgroup v2, netlink and containerd. On macOS, you can run it inside a Linux VM (Lima, OrbStack, Colima, etc.). Native macOS support is not on the roadmap.

## Does Kukeon work on Windows?

No. There is no Windows version; Kukeon runs on Linux (amd64 and arm64) with cgroup v2, containerd and iptables.

## What happens on reboot?

- `/opt/kukeon` persists — your realm/space/stack/cell metadata is intact.
- `/run/kukeon/{kukeond.sock,kukeond.pid}` disappears (tmpfs).
- `/sys/fs/cgroup/kukeon/...` disappears (runtime).
- Space CNI conflists persist with the rest of `/opt/kukeon`: each space's is `/opt/kukeon/data/<realm>/<space>/_network.conflist`.
- Running containers do not persist — containerd tasks don't survive reboot.

On systemd hosts the installer installs `/etc/systemd/system/kukeond.service`, so kukeond comes back automatically after a reboot. On systemd-less hosts (or installs that skipped the unit), bring the daemon up manually with `sudo kuke daemon start`.

## Does Kukeon have a web UI?

Yes. [`kuke serve`](cli/kuke-serve.md) runs a local web server, in the foreground as your user, and prints the URL to open (`http://localhost:5129` by default). The UI lets you browse the hierarchy, run cell lifecycle actions, attach to cell terminals in the browser, read the daemon logs, talk to majordomo in its panel, and manage teams and sources on the Teams and Sources pages.

## Where does Kukeon write files on the host?

See [Architecture → Storage layout](architecture/storage-layout.md). The short list: `/opt/kukeon`, `/run/kukeon`, `/sys/fs/cgroup/kukeon`, containerd's own store (via namespaces `<realm>.kukeon.io`).

## Can I run multiple kukeon daemons on the same host?

Not supported. The daemon assumes sole ownership of `/run/kukeon/kukeond.sock`, `/opt/kukeon`, and the `*.kukeon.io` containerd namespaces. Running two would race on all three.

## Is Kukeon production ready?

No. v0.5.0 graduated from alpha to **beta**: the core primitives (Realm, Space, Stack, Cell, Container), `kuke apply` round-trip, attach/log, and the `kukeond` daemon are stable enough for daily homelab and single-host use, but the public API is not frozen and a few in-flight tracks still change semantics. See [GitHub Issues](https://github.com/eminwux/kukeon/issues?q=is%3Aissue+is%3Aopen+label%3Aplanning) for what's still in flux.

## What does beta mean for Kukeon?

Beta is the "ready to use, not yet a SemVer promise" tier between alpha and v1.0:

- **What you get:** the manifest schema (`v1beta1`), the `kuke` CLI surface documented in [CLI Reference](cli/commands.md), and the `kukeond` daemon behavior are intended to keep working as documented. Bugs are fixed forward, not by reshaping verbs.
- **What you don't get yet:** a deprecation policy. The `v1beta1` API may still gain fields, rename kinds, or absorb new layers (see [#423](https://github.com/eminwux/kukeon/issues/423) for the planned crew-layers reshape) before `v1.0`. Update between minor releases by reading the release notes — assume a non-trivial migration can land in any minor until v1.0.
- **What changes vs. alpha:** the user-visible flow (`kuke init` → `kuke apply` → `kuke get` → `kuke delete`) is no longer expected to break under you between point releases. Breaking changes go through a beta-deprecation cycle, not a silent rename.

## When is v1.0?

There is no calendar date. v1.0 is gated on closing the in-flight tracks that would otherwise force a breaking v2 a few months later:

- **[#423](https://github.com/eminwux/kukeon/issues/423)** — crew-layers absorption: daemon-stored `CellBlueprint`, `CellConfig`, and `Secret`. Schema reshape; cannot be SemVer-stable until the remaining phases land.
- **[#217](https://github.com/eminwux/kukeon/issues/217)** — `kuke daemon` subcommand group and `--no-daemon` retirement. CLI surface is still moving; the persistent flag exits the user-facing API at v1.0.
- **[#224](https://github.com/eminwux/kukeon/issues/224)** — reconciler-driven `create`/`delete` convergence. Changes runtime semantics for create/delete to a desired-state model.

Once those land and the project publishes a compat/deprecation policy, the next tag earns v1.0. The honest progression is **alpha → beta → 1.0**, not "alpha → 1.0 with a breaking change six months later."

## How do I report a bug or request a feature?

Issues and discussions are at [github.com/eminwux/kukeon](https://github.com/eminwux/kukeon). Please include the version (`kuke version`), a minimal reproducer, and the output of `kuke <command> --verbose --log-level debug` for bug reports.
