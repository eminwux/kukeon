---
date: 2026-12-06
categories:
  - walkthrough
description: "How to run Claude Code and Codex in parallel on one Linux host with Kukeon: one agent per cell and checkout, side by side in the browser, steered from the CLI."
---

# Running Claude Code and Codex in parallel, one cell each

Running one AI coding agent in your terminal is easy. Running three at once is where it gets awkward: they need separate checkouts so they don't edit the same files, separate terminals you can find again, and a way to look at all of them without juggling tabs. This post walks through doing that with Kukeon, where each agent gets a cell of its own, a container with its own checkout, and every agent's terminal sits side by side in the browser.

<!-- more -->

## The problem with agents in tabs

The usual setup is a terminal tab per agent, each in its own `git worktree` or clone. It works until it doesn't: a tab gets closed and the agent's session goes with it, an SSH connection drops in the middle of a long run, or two agents end up in the same directory. Nothing on the machine knows which terminals are agents, which project each is working on, or what they did while you were away.

Kukeon turns each agent into a cell that the host keeps track of: it has a name, its own image and checkout, a terminal that keeps running when you close the browser, and a recording of everything that terminal showed.

## Set up once

On a Linux host with containerd (amd64 or arm64, cgroup v2, iptables), install Kukeon:

```bash
curl -fsSL https://kukeon.io/install.sh | bash
```

The installer ends by printing the web UI's address, `http://localhost:5129`, and its login. Open it, and follow **Get started**: it logs in to Claude or Codex, sets up git, and launches a first agent. You can do the same from the shell; [Getting Started](../../getting-started.md) has the command for each step. The login is kept in a state volume, so every Claude agent you start afterwards is already logged in, and the same goes for Codex.

Then store the repository you want the agents to work on as a Source:

```bash
kuke create source myapp --url github.com/<owner>/<repo>
```

## Start the agents

Each `kuke create agent` copies the harness's agent template into a Config of its own, creates a cell from it, clones the Sources you name, and starts it. `--project` is the checkout the agent starts in, and `-a` attaches to its terminal straight away:

```bash
kuke create agent --harness claude --name "flaky tests" --source myapp --project myapp -a
```

Give it a task. When it's working, detach with `^]^]`: the cell keeps running. Start the next one:

```bash
kuke create agent --harness codex --name "api docs" --source myapp --project myapp -a
```

And a third, another Claude Code agent on a different task:

```bash
kuke create agent --harness claude --name "cli errors" --source myapp --project myapp -a
```

Each one cloned `myapp` into its own home directory, so the three never share a working tree.

## Watch them side by side

```bash
kuke get configs -o wide
kuke get cells
```

list the three agents with their display names, and their cells. In the browser, the **Workbench** shows all three terminals as tiles, grouped by team, next to any Shells you have open. Click one to open its terminal full size; close the tab and it keeps running.

From the shell, you can look at an agent without attaching. `kuke screenshot` prints what its terminal shows right now:

```bash
kuke screenshot <cell>
```

If it is waiting for an answer, `kuke write` types one, as if you had typed it (`^M` is Enter):

```bash
kuke write <cell> "yes^M"
```

To take over, attach. Several clients can attach to the same terminal, so you can watch from the browser and type from the shell at the same time; each is told when another attaches or detaches.

```bash
kuke attach <cell>
```

## See what happened while you were away

Every terminal is recorded. **Replay**, in a cell's terminal tools in the web UI, plays the session back with a timeline and **Skip idle**; `kuke log <cell>` prints the recorded output. When an agent finished an hour ago, you can still see how it got there.

## When the work is done

An agent is its Config, and its cells are instances. `kuke run --from-config <config>` starts another instance of the same agent; `kuke delete config <config>` removes an agent you no longer want. See [Your first agent](../../guides/first-agent.md) for the details.

## What this doesn't do

Kukeon is a workbench for one Linux host, and pre-v1. It has no spend or budget control on agent cells, so each provider's own limits are the ones that apply. The web UI has a single admin login, and anyone signed in can attach to any cell. And there is no macOS or Windows version. If those fit, see [Run several AI coding agents in parallel](../../use-cases/parallel-ai-agents.md) for the short version of this post, and [Kukeon vs tmux, screen, Zellij, dev containers and Docker](../../use-cases/kukeon-vs-tmux-screen-zellij-dev-containers.md) for how it compares with the tools you may already use.
