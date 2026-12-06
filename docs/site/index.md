# Kukeon — The workbench for terminal lovers. Built for humans and agents.

![status: active](https://img.shields.io/badge/status-active-blue)
![state: beta](https://img.shields.io/badge/state-beta-yellow)
![license: apache2](https://img.shields.io/badge/license-Apache%202.0-green)

_Unleash the terminal._

Kukeon is an open-source, terminal-native and agent-native Linux workbench that brings the power of the shell and artificial intelligence together into a unified working environment.

Organize your terminals, define your environments as code, collaborate with others, work alongside AI agents such as Claude Code and Codex, and transform repetitive tasks into automations.

Built on containerd and native Linux primitives, Kukeon embraces a minimalist, declarative and daemon-driven architecture that preserves the freedom, simplicity and versatility of Linux.

Kukeon is not only a place where humans and agents work. It is an environment they can both understand, operate and extend, within authorized boundaries.

!!! info "v0.6.0 beta — core primitives stable; API not yet frozen"
The Realm / Space / Stack / Cell / Container hierarchy, `kuke apply`, attach/log, the `kukeond` daemon, and the manifest schema are stable enough for daily homelab and single-host use. Production use is not recommended. Some kinds and flags are still moving — see [Release notes](https://github.com/eminwux/kukeon/releases) and the [v1.0 roadmap](faq.md#when-is-v10).

`kukeond` is a small daemon over containerd, CNI and cgroups. `kuke` is the CLI, and `kuke serve` is the web UI. Every terminal and every agent runs in a [cell](concepts/cell.md), described in YAML and reconciled on a single host.

**Mission:** To unlock the full potential of the terminal by empowering humans and AI agents to work, collaborate and automate within a common Linux environment. See the [Vision](vision.md) for the vision, the principles and what ships today.

## Terminals and agents, side by side

**A terminal.** In the web UI, **New → Shell** creates a cell from any image — a Debian or Alpine userland, or one that carries your own CLI and TUI tools — and opens its terminal. Close the browser and it keeps running; reopen it, or attach from the CLI with [`kuke attach`](cli/kuke-attach.md). See [The shell harness](concepts/team.md#the-shell-harness).

**An agent.** **New → Standalone agent**, or `kuke create agent --harness claude -a` (or `--harness codex`), starts Claude Code or Codex in a cell of its own and attaches to it. See [Your first agent](guides/first-agent.md).

**Both, together.** Several clients — people or agents — can attach to the same terminal at once, and agents can read a terminal's screen and type into it ([`kuke screenshot`](cli/kuke-screenshot.md), [`kuke write`](cli/kuke-write.md)). There is no formal hand-over or lock, and the web UI has one admin login rather than per-user accounts. Majordomo, Kukeon's own assistant, operates Kukeon for you when you ask. See [Agents as operators](vision.md#agents-as-operators).

**Then automate it.** An agent's Config runs attached or headless (`kuke run <config> --mode headless --param PROMPT="…" -d`), and a Config whose default mode is headless can run on a cron schedule ([`spec.schedule`](manifests/config.md#specschedule-object-optional)). See [One model, four ways to run](vision.md#one-model-four-ways-to-run).

## Why kukeon

**Your terminal, your agents, your machines.** Kukeon runs on a Linux host you own — a cloud VM, a homelab, a single box with containerd — and keeps every terminal, agent and its state there. No SaaS sandbox, no Kubernetes cluster, no Docker.

- **Terminal-native** — purpose-built terminal environments, each with its own image, shell and tools
- **Agent-native** — Claude Code, Codex and OpenCode as first-class participants that can work alone, beside you, or operate Kukeon itself
- **Declarative** — `CellBlueprint`/`CellConfig`, `Team`, and the realm-to-container manifests as first-class YAML
- **Isolated** — realm/space/cell backed by real Linux primitives (containerd namespaces, CNI networks, cgroups)
- **Self-hosted** — no cluster, no etcd, no Kubernetes-style scheduler placing workloads across nodes, no SaaS
- **Transparent** — inspect what the daemon did with `ctr`, `ip link`, `ls /sys/fs/cgroup`

### Also a great container orchestrator for single Linux hosts

The same primitives that make kukeon suitable for agent sessions also make it a good fit for anyone who has outgrown `docker compose` but doesn't want to stand up a Kubernetes cluster. Docker is simple but unstructured: everything lives in a flat list. Kubernetes is structured but heavy: you pay for a control plane whether you need one or not. Kukeon sits in between — an explicit `Realm → Space → Stack → Cell → Container` hierarchy, one CNI network per space, one cgroup subtree per layer, and no distributed scheduler.

Homelab and VPS users, systems engineers who prefer containerd over Docker, and developers who find Docker too flat and Kubernetes too heavy are all welcome.

## Core hierarchy

Kukeon defines a clear hierarchical model:

```mermaid
flowchart LR
    Realm --> Space --> Stack --> Cell --> Container
```

- **Realm** — high-level environment mapped to a containerd namespace
- **Space** — CNI network and cgroup subtree that define isolation
- **Stack** — logical grouping of related cells
- **Cell** — a group of containers; one root container owns their shared network namespace
- **Container** — an OCI container running inside the cell

Each level is a real Linux primitive, not an invented abstraction. See [Concepts → Overview](concepts/overview.md) for the full picture.

## Quick start

```bash
# Install the latest release and bootstrap the runtime (runs `sudo kuke init`)
curl -fsSL https://kukeon.io/install.sh | bash

# List what was created
sudo kuke get realms
```

The installer verifies the prerequisites, checks the release's `sha256` checksum, installs `kuke` + `kukeond` to `/usr/local/bin`, and brings the daemon up. For an air-gapped host or to pin a specific release, follow the [manual install steps](install/install-linux.md).

See [Getting Started](getting-started.md) for a walk-through, or jump directly to the [Hello-world tutorial](tutorials/hello-world.md).

## Documentation

- **[Vision](vision.md)** — mission, principles, and what ships today
- **[Getting Started](getting-started.md)** — install, open the web UI, launch a terminal or an agent
- **[Your first agent](guides/first-agent.md)** — agents from the `default` team's templates
- **[Concepts](concepts/overview.md)** — the full hierarchy and what each layer maps to on Linux
- **[Architecture](architecture/overview.md)** — how `kuke`, `kukeond`, containerd, and CNI fit together
- **[Guides](guides/init-and-reset.md)** — task-oriented how-tos
- **[CLI Reference](cli/commands.md)** — every command and flag
- **[Manifest Reference](manifests/overview.md)** — the v1beta1 resource schemas
- **[Tutorials](tutorials/hello-world.md)** — step-by-step examples
- **[Building a Goal Compiler](goal-compiler.md)** — the design of a self-improving team of agents, the way Kukeon itself is built

## Community

Have questions, recommendations, or ideas for kukeon? Join the [kukeon Discord community](https://discord.gg/MHrq9wZqj3) to connect with maintainers and other users.

## Philosophy

**Terminal as Code. Terminal as a Workspace.**

The shell is our common language. Linux is our foundation. Humans and agents are our operators.

### The name

> «καὶ ὁ κυκεὼν διίσταται μὴ κινούμενος»
>
> “The barley-drink separates if it isn't stirred”
>
> — Fragment DK 22B125, Heraclitus, circa 500 BC

Heraclitus used the kykeon, a simple barley drink, as an analogy for the logos — the hidden principle of order in the cosmos. The drink becomes itself only when its ingredients are mixed and kept in motion.

Kukeon applies the same metaphor to computing: containers, networks, cgroups, shells and agents are the ingredients; `kukeond` is the stirring motion that brings them together; the working environment is the order that emerges through interaction.

## License

Apache License 2.0

© 2025 Emiliano Spinella (eminwux)
