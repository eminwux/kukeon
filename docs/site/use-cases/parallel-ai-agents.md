---
title: Run Claude Code and Codex in parallel on one Linux server
description: Start Claude Code and Codex in separate containers with independent Git checkouts on a self-hosted Linux server. Monitor both in a browser and reconnect later.
faq: true
---

# How do I run several AI coding agents in parallel?

Run Claude Code and Codex on one Linux host with [Kukeon](../index.md). Give each agent a separate containerized workspace and Git checkout so they can work on different tasks without editing the same files. Watch both in a browser, close the tab and reconnect while their processes are still running.

## Prerequisites

- [Install Kukeon on Linux](../getting-started.md) with sudo, cgroup v2, containerd, iptables and Git. Use the default installation with agent templates, network access to GitHub and both model providers, and accounts for both tools.
- Open `http://localhost:5129` with the installer's `root` login. On a remote server, [forward the web port over SSH](../web-ui/index.md#access-from-another-machine). This login controls Kukeon. Authenticate each model separately.

Run the following on the host. Expect `default-agent-claude` and `default-agent-codex` in the list of saved configurations (Configs). If missing on a fresh installation, run `sudo kuke team init` and check again. Complete each provider's login prompts in turn.

```bash
sudo kuke get configs --realm default --space default --stack default
sudo kuke connector login claude default-agent-claude-state --space default --stack default
sudo kuke connector login codex default-agent-codex-state --space default --stack default
```

## Start two agents at once

Store the public repository once as a **Source**, a named Git repository. Choose an unused name. If `example` is taken, replace it throughout the commands and paths below.

```bash
sudo kuke create source example --url https://github.com/octocat/Hello-World.git --transport https
sudo kuke create agent --harness claude --name "API review" --source example --project example
sudo kuke create agent --harness codex --name "Docs review" --source example --project example
sudo kuke get cells -o wide
```

Each `kuke create agent` starts a separate workspace (a **cell**) and prints its generated cell name and attach command. Save both cell names for reattachment. The display names are for the UI.

`--source` gives each agent its own clone at `/home/user/example`. `--project` starts the agent in that checkout. Look for both cells in state `Ready`. Enter the generated cell names when prompted to [check Git status inside each cell](../cli/kuke-exec.md).

```bash
read -r -p 'Claude cell name: ' claude
read -r -p 'Codex cell name: ' codex
sudo kuke exec "$claude" -- git -C /home/user/example status --short --branch
sudo kuke exec "$codex" -- git -C /home/user/example status --short --branch
```

Expect a branch line from each checkout. In the Workbench, open each terminal and finish any startup prompts. Ask Claude to summarize the files under `/home/user/example` and Codex to suggest a README improvement there. Check that each agent responds. A ready container alone cannot confirm model access.

Close the browser without exiting either tool. Reopen the Workbench, select the same two cells and check for responses or prompts awaiting approval. To reattach from the original host shell, run `sudo kuke attach "$claude"`, press **Ctrl+]** twice to detach, then run `sudo kuke attach "$codex"`. Creating another agent starts a different session.

A disconnected agent can continue working or wait for input. Exiting the agent or rebooting the host ends the live session. Save changes outside the cell before recreating it. The default templates share login state among agents of the same type. Separate checkouts do not provide a hardened boundary for untrusted code.

## Watch, steer and replay them

- **Look without attaching.** [`kuke screenshot <cell>`](../cli/kuke-screenshot.md) prints what an agent's terminal shows right now, for example whether it waits at a prompt.
- **Type for it.** [`kuke write <cell>`](../cli/kuke-write.md) sends keystrokes to its terminal. [Coordinate input with other attached clients](share-a-terminal.md).
- **Replay.** Terminals are recorded: **Replay** in the web UI plays a session back, and [`kuke log <cell>`](../cli/kuke-log.md) prints it.
- **Run unattended.** A harness mode picks an interactive session or a one-prompt run. A team role's Config can run headless, `kuke run --from-config <config> --mode headless --param PROMPT="…" -d`, or on a cron schedule; see [One model, four ways to run](../vision.md#one-model-four-ways-to-run).

![A Codex agent's terminal in the web UI: it shows the unit test it wrote for a Celsius converter and the test's output, OK, above its input box and status line](../assets/screenshots/cell-terminal-codex.png){ width="1144" height="852" loading="lazy" }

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

Yes. Start both agents with the same stored Source and select it as the project for each.

### Do the agents share one checkout?

No. Each agent starts in its own clone of the project, even though the paths inside the containers match. The agents of one harness do share that harness's login, which is kept in a state volume.

### Can an agent reach my host's files?

Host file access depends on the mounts you grant. If you choose **Use this host's login**, agents mount your `~/.claude` or `~/.codex` folder and can read and change it.

### How many agents can I run?

Each agent is a cell, so the practical limit is the host's CPU, memory and disk, and your model provider's rate limits. kukeond refuses to create a cell while its data volume is short of disk space. There is no spend control.
