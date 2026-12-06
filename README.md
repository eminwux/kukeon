# 🌪️ Kukeon — The workbench for terminal lovers. Built for humans and agents.

![status: active](https://img.shields.io/badge/status-active-blue)
![state: beta](https://img.shields.io/badge/state-beta-yellow)
![license: apache2](https://img.shields.io/badge/license-Apache%202.0-green)
[![Edge Build](https://github.com/eminwux/kukeon/actions/workflows/edge.yaml/badge.svg?branch=main)](https://github.com/eminwux/kukeon/actions/workflows/edge.yaml)

_Unleash the terminal._

Kukeon is an open-source, terminal-native and agent-native Linux workbench that brings the power of the shell and artificial intelligence together into a unified working environment.

Organize your terminals, define your environments as code, collaborate with others, work alongside AI agents such as Claude Code and Codex, and transform repetitive tasks into automations.

Built on containerd and native Linux primitives, Kukeon embraces a minimalist, declarative and daemon-driven architecture that preserves the freedom, simplicity and versatility of Linux.

Kukeon is not only a place where humans and agents work. It is an environment they can both understand, operate and extend, within authorized boundaries.

**Terminal as Code. Terminal as a Workspace.** The shell is our common language. Linux is our foundation. Humans and agents are our operators. → See the [Vision](docs/site/vision.md) for the mission, the principles and what ships today.

## Quick Start

Get kukeon running on a single Linux host in minutes.

### Prerequisites

- Linux with cgroups v2
- [containerd](https://containerd.io/) running at `/run/containerd/containerd.sock`
- iptables (required by `kuke init`)
- git (needed only for `kuke team init`)

Release binaries are published for `amd64` and `arm64`.

### Install

```bash
curl -fsSL https://kukeon.io/install.sh | bash
```

The installer detects your platform, verifies the prerequisites above (and prints a distro-aware hint on any miss), downloads the newest **edge** build (a rolling build of `main`), verifies its `sha256` checksums, installs `kuke` + `kukeond` + `kukebuild` + `kukepause` to `/usr/local/bin`, runs `sudo kuke init` to bring the daemon up, runs `sudo kuke team init` to store the `kuke` team (the majordomo) and the `default` team (the agent templates), and (on systemd hosts) installs two units: `kukeond.service`, so kukeond comes back automatically after a host or containerd restart, and `kuke-serve.service`, the web UI on `http://localhost:5129`. Without `git`, or when `kuke team init` fails, the installer finishes the rest and exits 3 with the reason and the command to retry. On systemd-less hosts the unit steps are skipped with a notice — bring kukeond up manually after each reboot with `sudo kuke daemon start`, and run `kuke serve` for the web UI. Pass `--check` to run the prereq checks only without touching the system:

```bash
curl -fsSL https://kukeon.io/install.sh | bash -s -- --check
```

To install the latest release tag instead of edge, set `KUKE_CHANNEL=stable`:

```bash
curl -fsSL https://kukeon.io/install.sh | KUKE_CHANNEL=stable bash
```

Keep the host current with `sudo kuke update`, which moves it to the newest build of its channel and recreates the daemon. → See [docs/site/cli/kuke-update.md](docs/site/cli/kuke-update.md).

The installer ends with the web UI's address and login:

```text
✓ kukeon v0.10.0-77-gabc1234 (edge) installed and initialized

Open the web UI:
  http://localhost:5129
  user:     root
  password: <a 32-character token>
```

### Open the web UI

Open `http://localhost:5129` on the host (from another machine: `ssh -L 5129:localhost:5129 <host>` first) and sign in. The first page, the **Workbench**, shows **Get started**, a checklist that takes a new host to a running agent:

1. **Initialize** — stores the `kuke` and `default` teams. The installer has normally done it; the button runs it when `git` was missing at install time.
2. **Log in to Claude or Codex** — in a terminal the page opens, or with a token.
3. **Set up Git and GitHub** (recommended) — an SSH key from the host, a GitHub token, or an identity entered by hand.
4. **Enable majordomo** (optional) — kukeon's own assistant.
5. **Launch your first agent** — **New agent**, Claude or Codex.

Every step is also a `kuke` command. → See [Getting Started](docs/site/getting-started.md).

A terminal needs only step 1: **New → Shell** opens a plain interactive cell from any image, with no login.

If you would rather drive each step yourself — installing onto an air-gapped host, or pinning a non-default release tag — see the [manual install steps](docs/site/install/install-linux.md).

### Daily use without sudo

`kuke init` provisions a system `kukeon` group and sets the kukeond socket to mode `0660 root:kukeon`. Add yourself to the group so daemon-routed commands (`kuke get`, `kuke create`, `kuke apply`, `kuke delete`, `kuke log`, `kuke attach`) don't need `sudo`:

```bash
sudo usermod -aG kukeon $USER
# Log out and back in (or run `newgrp kukeon`) so the group takes effect, then:
kuke get realms
```

Operations that bypass the daemon still need root: `kuke init`, `kuke daemon reset`, `kuke image load` (in-process by design — every `kuke image *` subcommand runs in-process), `kuke purge` / `kuke uninstall` with `--no-daemon`, and any command run with `KUKEON_NO_DAEMON=true` or an explicit `--run-path`.

### Your first terminal

In the web UI, **New → Shell** creates a cell from any image you pick — a Debian or Alpine userland, or an image that carries your own CLI and TUI tools — and opens its terminal. The cell runs the image's own command, or one you type, and clones the [Sources](docs/site/cli/kuke-source.md) you pick. → See [The shell harness](docs/site/concepts/team.md#the-shell-harness).

Close the browser tab and the terminal keeps running; open the cell again to resume. From the CLI, `kuke attach <cell>` attaches to the same terminal, and `^]^]` detaches. Several clients can attach at once, and each is told when another attaches or detaches. → See [`kuke attach`](docs/site/cli/kuke-attach.md).

### Your first agent

**New → Standalone agent** in the web UI, or `kuke create agent --harness claude --name "My agent" -a` (or `--harness codex`), creates an agent from the `default` team's template in a cell of its own and attaches to its terminal. Every agent of a harness shares that harness's login. → See [Your first agent](docs/site/guides/first-agent.md).

To build an agent cell by hand instead, without a team, build the example Claude Code image and run it as a cell — no Docker required. `kuke build` writes the image straight into the realm's containerd namespace:

```bash
sudo kuke build -t claude-code:latest docs/examples/claude-code/
sudo kuke run -f docs/examples/claude-code/cell.yaml
# detach with ^]^] — the cell keeps running
kuke run claude-code   # reattach any time
```

`kuke run -f` is create-or-attach, keyed by the manifest's `metadata.name`: the first invocation creates the cell and attaches your terminal; running it again — or `kuke run <name>` — reattaches to a Ready cell as a no-op, and starts a Stopped cell before attaching. You land at a `claude> ` prompt inside the cell; run `claude` to enter the Claude Code REPL (bring your own auth — the example image bakes in no API keys).

→ See [docs/site/guides/run-claude-code.md](docs/site/guides/run-claude-code.md) for the full walkthrough, or [docs/site/tutorials/hello-world.md](docs/site/tutorials/hello-world.md) for a plain-container first cell.

### Autocomplete

```bash
cat >> ~/.bashrc <<EOF
source <(kuke autocomplete bash)
EOF
```

`kuke autocomplete zsh` and `kuke autocomplete fish` are also supported.

Completions are dynamic: every tab dispatches through `kuke __complete`, so newly added blueprints, configs, realms, and cells are picked up on the next tab without re-sourcing the script.

## What you can do today

Terminals and agents run in the same place, described the same way:

- **Organize your terminals.** Each terminal environment is a cell with its own image, shell and tools, side by side on one host instead of scattered windows and tabs. Open one from the web UI's **Workbench**, or attach with `kuke attach`. Terminals are recorded: `kuke log` prints the output and the web UI's **Replay** plays it back.
- **Work alongside agents.** Claude Code, Codex and OpenCode run as agents, each in a cell of its own: **New → Standalone agent**, or [`kuke create agent`](docs/site/guides/first-agent.md). → See [Run Claude Code](docs/site/guides/run-claude-code.md) for a hand-built agent cell.
- **Define environments as code.** A `CellBlueprint` is a template — containers, mounts, parameters — and a `CellConfig` fills it in: values such as the image, the sources to clone, the secrets to bind. Apply them as YAML with `kuke apply -f`, or edit them in the web UI's **Configs** and **Blueprints** pages. Volumes and per-Config state volumes keep data and harness logins across cell restarts and re-creation. → See [`kind: CellConfig`](docs/site/manifests/config.md).
- **Share a terminal.** Several clients — people or agents — can attach to the same cell terminal at once, and each is told when another attaches or detaches. Agents and scripts can read a terminal's screen with [`kuke screenshot`](docs/site/cli/kuke-screenshot.md) and type into it with [`kuke write`](docs/site/cli/kuke-write.md).
- **Turn work into automation.** The same Config runs an attached session or an unattended run: `kuke run <config> --mode headless --param PROMPT="…" -d`. `kuke exec` runs one-off commands in a cell. A Config with `spec.schedule`, and a default mode other than interactive, makes kukeond start a fresh cell from it on a cron schedule. → See [`spec.schedule`](docs/site/manifests/config.md#specschedule-object-optional).
- **Let an agent operate Kukeon.** Majordomo, the one role of the `kuke` team, is Kukeon's own assistant: it inspects the runtime, diagnoses problems, proposes fixes as commands, and changes things only when you ask. Its read-only health sweep ships suspended. → See [The majordomo health sweep](docs/site/concepts/team.md#the-majordomo-health-sweep).
- **Compose agent teams.** `kuke create team .` composes a project's team from its committed `kuketeam.yaml` (or `kuke create team NAME --source ADDRESS` from a Git remote). Each role × harness pair becomes a `CellConfig` against a shared `CellBlueprint` in kukeond, which stores the team as a `Team` document and the repositories it reads as `Source` documents (`kuke create source`). Manage them with `kuke team apply`, `kuke team export`, `kuke get team`, `kuke get sources` and `kuke delete team`, or from the web UI's **Teams** and Sources pages; nothing starts until you launch it. Kukeon itself is built by such a team. → See [docs/site/concepts/team.md](docs/site/concepts/team.md), [`kuke team`](docs/site/cli/kuke-team.md), [`kuke team init`](docs/site/cli/kuke-team-init.md), [`kuke create team`](docs/site/cli/kuke-create.md#kuke-create-team), and the design behind it, [Building a Goal Compiler](docs/site/goal-compiler.md).

Everything runs through `kukeond`, a small daemon over containerd, CNI and cgroups, with the `kuke` CLI and the web UI (`kuke serve`) as its two front ends. → See [`kuke serve`](docs/site/cli/kuke-serve.md).

### Agents as operators: what Majordomo can reach

Majordomo's limits come from its instructions, not from a permission model. Its cell mounts the kukeond socket, and that connection can change runtime resources: which target and which operation are authorized comes from your request. `kuke screenshot` and `kuke write` reach any attachable cell, with no per-cell capability check; Majordomo shows the exact `kuke write` command and runs it only after you approve it. → See the [majordomo role's README](team/roles/majordomo/README.md).

## Why kukeon

**Your terminal, your agents, your machines.** Kukeon runs on a Linux host you own — a cloud VM, a homelab, a single box with containerd — and keeps every terminal, agent and its state there. No SaaS sandbox, no Kubernetes cluster, no Docker.

- **Terminal-native** — purpose-built terminal environments, each with its own image, shell and tools, attachable from the browser or the CLI
- **Agent-native** — Claude Code, Codex and OpenCode as first-class participants that can work alone, beside you, or operate Kukeon itself
- **Declarative** — `CellBlueprint`/`CellConfig`, `Team`, and the realm-to-container manifests as first-class YAML
- **Isolated** — realm/space/cell backed by real Linux primitives (containerd namespaces, CNI networks, cgroups)
- **Self-hosted** — no cluster, no etcd, no Kubernetes-style scheduler placing workloads across nodes, no SaaS; you pick the model provider and the harness
- **Transparent** — inspect what the daemon did with `ctr`, `ip link`, `ls /sys/fs/cgroup`
- **Coexists with Docker** — kukeon drives the system containerd under its own `*.kukeon.io` namespaces; an existing Docker install on the same host is untouched. → See the [FAQ](docs/site/faq.md).

It is also a good fit if you have outgrown `docker compose` but don't want a Kubernetes cluster: kukeon gives a single Linux host an explicit `Realm → Space → Stack → Cell → Container` hierarchy — one CNI network per space, one cgroup subtree per layer, no distributed control plane.

## What it is not (yet)

Setting expectations before you install:

- **One admin login, no per-user accounts.** The web UI has one admin user and password; there are no per-user accounts, roles or isolation. Anyone who can reach kukeond (the `kukeon` group) or is signed in to the web UI can attach to any attachable cell.
- **No formal hand-over.** Humans and agents share a terminal by attaching to, reading and writing to it; there is no hand-over or lock.
- **Not verified across a daemon restart.** Terminals keep running when the browser disconnects; surviving a kukeond restart is not verified.
- **Linux only.** amd64 and arm64 with cgroup v2, containerd and iptables. CI tests on Ubuntu; Raspberry Pi is untested on real hardware.
- **Not a Kubernetes replacement** for multi-node clusters or cross-region orchestration.
- **Not a SaaS sandbox** — execution stays on infrastructure you own.
- **Not a fully autonomous software company** — when agents build software, a human merges every pull request (see [Building a Goal Compiler](docs/site/goal-compiler.md)).
- **No spend or budget control** on agent cells today.
- **Pre-v1** — manifests, CLI verbs, and daemon semantics can still change between minor releases.

## Core Concepts

Kukeon defines a clear hierarchical model:

```mermaid
flowchart LR
    Realm --> Space --> Stack --> Cell --> Container
```

- **Realm**: High-level environment mapped to a containerd namespace
- **Space**: CNI network and cgroup subtree that define isolation
- **Stack**: Logical grouping of related cells
- **Cell**: A group of containers sharing one network namespace, which one root container owns
- **Container**: An OCI container running inside the cell

Each layer is a real Linux primitive, not an invented abstraction. This structure avoids Docker's ambiguity and Kubernetes-level complexity.

→ See [docs/site/concepts/overview.md](docs/site/concepts/overview.md) for the full concept guide, [docs/site/architecture/overview.md](docs/site/architecture/overview.md) for how `kuke`, `kukeond`, containerd, and CNI fit together, and [docs/site/cli/commands.md](docs/site/cli/commands.md) for the complete CLI reference.

## Documentation

Complete documentation is available at [https://kukeon.io](https://kukeon.io), including concepts, architecture, CLI reference, manifest reference, guides, and tutorials.

## Community

Have questions, recommendations, or ideas for kukeon? Join the [kukeon Discord community](https://discord.gg/MHrq9wZqj3) to connect with maintainers and other users.

## The name

«καὶ ὁ κυκεὼν διίσταται μὴ κινούμενος»
"The barley-drink separates if it isn't stirred"

Fragment DK 22B125
Heraclitus, circa 500 BC

Heraclitus used the kykeon, a simple barley drink, as an analogy for the logos, the hidden principle of order in the cosmos. The drink becomes itself only when its ingredients are mixed and kept in motion. Without movement, it separates and loses its identity.

Kukeon applies the same metaphor to computing:

- containers, networks, cgroups, shells and agents are the ingredients
- `kukeond` is the stirring motion that brings them together
- the working environment is the order that emerges through interaction

Kukeon brings coherence and structure to terminals and low-level Linux primitives that normally remain scattered and disconnected. It unifies them into a living, dynamic system.

## Uninstall

`kuke uninstall` removes everything kukeon put on the host — every realm and its workloads, the `*.kukeon.io` containerd namespaces, `/opt/kukeon`, `/run/kukeon`, and the `kukeon` system user and group. Only the `kuke`/`kukeond` binary is left behind:

```bash
sudo kuke uninstall
```

→ See [docs/site/cli/kuke-uninstall.md](docs/site/cli/kuke-uninstall.md) for details, and [docs/site/architecture/storage-layout.md](docs/site/architecture/storage-layout.md) for everything kukeon writes on a host.

## Roadmap

Kukeon is under active development, with a focus on correctness, clear abstractions, and stable primitives before adding integrations.

→ The backlog is the roadmap: see [GitHub Issues](https://github.com/eminwux/kukeon/issues) — filter by `label:planning` for umbrellas and `priority:A` / `priority:B` for the active queue.

## Contribute

Kukeon is open to thoughtful contributions. The focus is on a simple and reliable Linux workbench for humans and agents, not on building a giant platform. Ideas, discussions, and clean code are welcome, especially when they improve clarity, correctness, or safety without adding unnecessary complexity.

→ See [docs/site/guides/local-dev.md](docs/site/guides/local-dev.md) for the local development loop (`make dev-init`, building `kuke`/`kukeond` from source, iterating on the daemon).

## License

Apache License 2.0

© 2025 Emiliano Spinella (eminwux)
