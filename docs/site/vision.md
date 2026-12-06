---
description: "Kukeon's vision and mission: a terminal-native, agent-native Linux workbench where humans and AI agents work in cells, plus the principles and what ships today."
---

# Vision

**Kukeon — The workbench for terminal lovers. Built for humans and agents.**

_Unleash the terminal._

Kukeon is an open-source, terminal-native and agent-native Linux workbench that brings the power of the shell and artificial intelligence together into a unified working environment.

Organize your terminals, define your environments as code, collaborate with others, work alongside AI agents such as Claude Code and Codex, and transform repetitive tasks into automations.

Built on containerd and native Linux primitives, Kukeon embraces a minimalist, declarative and daemon-driven architecture that preserves the freedom, simplicity and versatility of Linux.

Kukeon is not only a place where humans and agents work. It is an environment they can both understand, operate and extend, within authorized boundaries.

## Mission

To unlock the full potential of the terminal by empowering humans and AI agents to work, collaborate and automate within a common Linux environment.

## Vision

A world where the terminal becomes a complete working environment for humans and AI agents, combining human expertise, artificial intelligence and automation while preserving the freedom, simplicity and control of Linux.

## Philosophy

**Terminal as Code. Terminal as a Workspace.**

The shell is our common language. Linux is our foundation. Humans and agents are our operators.

The runtime, the containers, collaboration and automation are not the product. They are the mechanisms that let shell-based work go further: a terminal you can describe, keep, share, hand to an agent and run on a schedule.

## Principles

Each principle below is followed by what ships today. [What ships today](#what-ships-today) lists the limits in one place.

**Terminal-native.** Organize several purpose-built Linux terminal environments instead of scattered windows and tabs. Each one is a [cell](concepts/cell.md) with its own image, so a Debian userland, an Alpine one, a box of Kali tools or one carrying Terraform, `kubectl` and K9s sit side by side, each with its own shell and CLI and TUI tools. Today you open one from the web UI (**New → Shell**, any image) or from a manifest, and attach to its terminal from the browser or with [`kuke attach`](cli/kuke-attach.md).

**Agent-native.** Claude Code, Codex and the other supported harnesses are first-class participants, not just commands typed into a terminal. Today an agent runs in a cell of its own, copied from a template, with its harness's login kept in a state volume (**New → Standalone agent**, or [`kuke create agent`](guides/first-agent.md)). Agents can work on their own, assist a human in the same terminal, read and type into authorized sessions, and operate Kukeon itself through its CLI and daemon. [Majordomo](#agents-as-operators) is the first agent built this way.

**Declarative and persistent.** An environment is a reusable blueprint plus a configuration, with an identity, a lifecycle, and persistent state where you configure it. [CellBlueprint](manifests/blueprint.md) and [CellConfig](manifests/config.md) are YAML, applied with `kuke apply -f` or edited in the web UI. Volumes and per-Config state volumes keep data and harness logins across cell restarts and re-creation. Terminal as Code builds on the philosophy behind [sbsh](https://github.com/eminwux/sbsh), and Kukeon's terminals, recordings and attach are built on sbsh as a library.

**Collaborative.** Humans and agents can share work, attach to the same environment and pass work between them, subject to authorization. Today that sharing is shared host access: several clients can attach to the same cell terminal at once and are told when others attach or detach. There is no formal hand-over or lock, and no per-user accounts (see [What ships today](#what-ships-today)).

**Automation as an extension.** Interactive terminal work can become a headless run, a recurring job or an agent-driven workflow, without becoming a different product. A schedule is one more field on an environment's definition: a Config's [`spec.schedule`](manifests/config.md#specschedule-object-optional).

**Linux-native minimalism.** A web UI and a CLI over a lightweight daemon, `kukeond`, that implements much of its own tooling and relies on containerd and native Linux primitives: containerd namespaces, CNI networks and cgroups. No Docker, no Kubernetes and no proprietary cloud is required. Kukeon targets compatible Linux hosts — amd64 and arm64 with cgroup v2 — from edge devices to servers; see [Prerequisites](install/prerequisites.md) for what is tested.

**User control.** Self-hosted, on infrastructure you own. You choose the model provider and the harness, every execution can be inspected with ordinary Linux tools (`ctr`, `ip link`, `ls /sys/fs/cgroup`), and permissions are scoped where the runtime scopes them today: secrets are bound per Config, and the daemon socket is limited to the `kukeon` group.

## One model, four ways to run

Every environment in Kukeon is a [cell](concepts/cell.md): a group of containers in a [realm, space and stack](concepts/overview.md). A cell is described by a CellBlueprint (the template) filled in by a CellConfig (the values, sources, secrets and identity), or written directly as a Cell manifest. The same description runs four ways:

| Way to run        | What happens                                                                                                                                                                                                                                 | How                                                                                                                                |
| ----------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| **Interactive**   | You attach to the cell's terminal from the web UI or with `kuke attach`; detach and the cell keeps running. Terminals are recorded as asciicast.                                                                                             | `kuke run <config>`, `kuke attach <cell>`; the web UI's terminal and **Replay**; [`kuke log`](cli/kuke-log.md)                     |
| **Collaborative** | Several clients — people or agents — attach to the same terminal. Agents and scripts can also read its screen and type into it.                                                                                                              | [`kuke attach`](cli/kuke-attach.md#system-notices), [`kuke screenshot`](cli/kuke-screenshot.md), [`kuke write`](cli/kuke-write.md) |
| **Headless**      | A harness mode picks an interactive session or an unattended one-prompt run from the same Config; `kuke exec` runs one-off commands in a cell.                                                                                               | `kuke run <config> --mode headless --param PROMPT="…" -d`, [`kuke exec`](cli/kuke-exec.md), [team tasks](concepts/team.md#tasks)   |
| **Scheduled**     | A Config carries a cron `spec.schedule`; kukeond starts a fresh cell from it at each fire time, and the cell deletes itself when its workload ends. A scheduled Config's default mode can't be `interactive`, because nobody attaches to it. | [`spec.schedule`](manifests/config.md#specschedule-object-optional)                                                                |

A plain shell and an agent use the same model. A Shell is a Config of the `shell` harness blueprint ([The shell harness](concepts/team.md#the-shell-harness)); an agent is a Config of the Claude Code, Codex or OpenCode harness blueprint. Both clone the [Sources](cli/kuke-source.md) their Config lists and run interactively. The shell harness declares only the interactive mode; the agent harnesses also declare a headless one, so their Configs can run unattended, and one whose default mode is headless can run on a schedule. [`spec.schedule`](manifests/config.md#validation) lists what a scheduled Config needs.

## Agents as operators

An agent in Kukeon is not only a workload. With access to the daemon, it can operate Kukeon itself: inspect cells, read a terminal's screen, type into it, create Configs and start cells.

**Majordomo** is Kukeon's own assistant and the first example. It is the one role of the `kuke` team: it inspects Kukeon's runtime and configuration, diagnoses problems, proposes fixes as commands, and carries out operations you ask for. In the web UI's words, it changes things only when you ask. Its health sweep is an unattended, read-only run over kukeond's health digest, and it ships suspended. See [The majordomo health sweep](concepts/team.md#the-majordomo-health-sweep).

Its limits come from its instructions, not from a permission model:

- Majordomo's cell mounts the kukeond socket, and that connection can change runtime resources. Which target and which operation are authorized comes from your request, not from a check in the daemon.
- [`kuke screenshot`](cli/kuke-screenshot.md) and [`kuke write`](cli/kuke-write.md) reach any attachable cell through the kukeond socket, with no per-cell capability check. Majordomo shows the exact `kuke write` command and runs it only after you approve that payload and target, and never from the sweep.
- The health sweep is restricted to reads by its skill.

The same holds for any agent you give the daemon socket to. See the [majordomo role's README](https://github.com/eminwux/kukeon/blob/main/team/roles/majordomo/README.md) for the exact mounts and rules.

## What ships today

Kukeon is pre-v1. Manifests, CLI verbs and daemon semantics can still change between minor releases.

| Capability                        | Status today                                                                                                                                                                        |
| --------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Interactive terminals             | Attach to a cell's terminal from the web UI or with `kuke attach`; detach and the cell keeps running.                                                                               |
| Several clients on one terminal   | Several clients can attach to the same cell terminal at once and are told when others attach or detach.                                                                             |
| Agents reading and typing         | Agents and scripts can read a terminal's screen and type into it (`kuke screenshot`, `kuke write`).                                                                                 |
| Hand-over between human and agent | **Partial.** Humans and agents share a terminal by attaching to, reading and writing to it; there is no formal hand-over or lock.                                                   |
| Sign-in and users                 | **Partial.** The web UI has one admin user and password. There are no per-user accounts, roles or isolation.                                                                        |
| Per-user permission on attach     | **Not built.** Anyone who can reach kukeond, or is signed in to the web UI, can attach to any attachable cell.                                                                      |
| Collaboration                     | **Partial.** Teams organize agent roles and tasks. People and agents on one host can attach to the same cell; there are no separate accounts or sharing permissions.                |
| Headless runs                     | A harness mode picks an interactive session or an unattended one-prompt run; `kuke exec` runs one-off commands.                                                                     |
| Scheduled runs                    | A Config can carry a cron `spec.schedule`; kukeond starts a fresh cell from it at each fire time.                                                                                   |
| Persistence                       | Volumes and per-Config state volumes keep data and harness logins across cell restarts and re-creation. Terminals are recorded; `kuke log` prints them and the web UI replays them. |
| Sessions outliving the browser    | Terminals keep running when the browser disconnects; reconnect to resume. Surviving a kukeond restart is not verified.                                                              |
| Harnesses                         | Claude Code, Codex, OpenCode, a plain shell, and `script`.                                                                                                                          |
| Spend control                     | **Not built.** There is no spend or budget control on agent cells.                                                                                                                  |
| Platforms                         | Linux (amd64, arm64) with cgroup v2, containerd and iptables. CI tests on Ubuntu; Raspberry Pi is untested on real hardware.                                                        |

## A specialized use case: an organization of agents

One thing you can build on the workbench is a team of AI agents that builds and repairs software — a planner, developers, a reviewer and a meta-agent that improves the others' playbooks — with a human merging every pull request. Kukeon is developed this way. The design, including the goal-compiler frame, the role boundaries, the label claims and the improvement loops, is in [Building a Goal Compiler](goal-compiler.md). To run a team of your own, see [Teams](concepts/team.md).

## Name

«καὶ ὁ κυκεὼν διίσταται μὴ κινούμενος» — "The barley-drink separates if it isn't stirred" (Fragment DK 22B125, Heraclitus, circa 500 BC). Heraclitus used the kykeon, a simple barley drink, as an image of the logos: order that exists only while it is kept in motion. Kukeon applies the metaphor to Linux: containers, networks, cgroups, shells and agents are the ingredients, `kukeond` is the stirring, and the working environment is the order that emerges.
