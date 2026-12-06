---
title: Run several AI coding agents in parallel
description: How to run Claude Code, Codex and OpenCode agents in parallel with Kukeon, each in its own container on one Linux host, side by side in the browser or the CLI.
faq: true
---

# How do I run several AI coding agents in parallel?

With [Kukeon](../index.md), each Claude Code or Codex agent runs in a cell of its own, an isolated container with its own checkout, beside your other agents and terminals on one Linux host. Start one with **New → Standalone agent** in the web UI or `kuke create agent --harness claude -a`, start as many as you need, and watch them side by side on the Workbench. OpenCode runs the same way as the harness of a team role.

![A Codex agent's terminal in the web UI: it shows the unit test it wrote for a Celsius converter and the test's output, OK, above its input box and status line](../assets/screenshots/cell-terminal-codex.png){ width="1144" height="852" loading="lazy" }

## Start two agents at once

After [installing Kukeon](../getting-started.md), log in to Claude or Codex once in the web UI's **Get started** checklist (or with `kuke connector login`, as [Getting Started](../getting-started.md#log-in-to-claude-or-codex) shows). Every agent of a harness shares that login.

Store the repository the agents should work on as a Source, then start one agent per task. `-a` attaches to the agent's terminal; `^]^]` detaches and the agent keeps working.

```bash
kuke create source myapp --url github.com/<owner>/<repo>
kuke create agent --harness claude --name "api tests" --source myapp --project myapp -a
kuke create agent --harness codex --name "docs pass" --source myapp --project myapp -a
```

Each `kuke create agent` copies the harness's agent template into a Config of its own, creates a cell from it and starts it. Each cell clones the Source into its own home directory, so the agents never edit the same working tree. List the agents (their Configs, with display names) and their cells, and attach again:

```bash
kuke get configs -o wide
kuke get cells
kuke attach <cell>
```

In the web UI, **New → Standalone agent** does the same in three steps (**Harness**, **Sources**, **Name**) and opens the agent's terminal. The **Workbench** shows every agent's terminal next to your Shells, grouped by team. See [Your first agent](../guides/first-agent.md) for the details.

## Watch, steer and replay them

- **Look without attaching.** [`kuke screenshot <cell>`](../cli/kuke-screenshot.md) prints what an agent's terminal shows right now, for example whether it waits at a prompt.
- **Type for it.** [`kuke write <cell> "yes^M"`](../cli/kuke-write.md) types into its terminal, as if typed.
- **Replay.** Terminals are recorded: **Replay** in the web UI plays a session back, and [`kuke log <cell>`](../cli/kuke-log.md) prints it.
- **Run unattended.** A harness mode picks an interactive session or a one-prompt run. A team role's Config can run headless, `kuke run --from-config <config> --mode headless --param PROMPT="…" -d`, or on a cron schedule; see [One model, four ways to run](../vision.md#one-model-four-ways-to-run).

## OpenCode

`kuke create agent` and **New → Standalone agent** offer Claude and Codex. OpenCode is one of the harnesses a [team](../concepts/team.md) role can pick: kukeon ships the `claude`, `codex` and `opencode` harness Blueprints, and OpenCode's provider needs an `openrouter-api-key` secret ([secret declarations](../concepts/team.md#secret-declarations)).

## When Kukeon is not the right fit

- **You are not on Linux.** Kukeon needs Linux (amd64 or arm64) with cgroup v2, containerd and iptables. There is no macOS or Windows version.
- **You want spend limits.** Kukeon has no spend or budget control on agent cells; each harness's own account limits apply.
- **You need per-user isolation.** The web UI has one admin login, and anyone signed in, or in the `kukeon` group, can attach to any cell. Kukeon is a workbench for one host and the people you trust on it.
- **One agent in your editor is enough.** If you run a single agent at a time in your own checkout, Kukeon adds a daemon and containers you may not need.
- **You need a stable API.** Kukeon is pre-v1, so commands and manifests can still change between minor releases.

## FAQ

### Can I run Claude Code and Codex at the same time?

Yes. Each agent is its own cell, so a Claude Code agent and a Codex agent run side by side, each with its own checkout of the project.

### Do the agents share one checkout?

No. Each agent's cell clones the Sources you pick into its own home directory. The agents of one harness do share that harness's login, which is kept in a state volume.

### Can an agent reach my host's files?

An agent has no access to the host by default: it sees only its own cell and the Sources it cloned. If you choose **Use this host's login**, agents mount your `~/.claude` or `~/.codex` folder and can read and change it.

### How many agents can I run?

Each agent is a cell, so the practical limit is the host's CPU, memory and disk, and your model provider's rate limits. kukeond refuses to create a cell while its data volume is short of disk space. There is no spend control.
