---
title: Manage Linux terminals with an AI agent and share a live shell
description: Use the Kukeon CLI to let a trusted AI agent provision Linux shells, run commands, inspect sessions and hand a live terminal to a human.
faq: true
---

# How do I share a terminal with an AI agent or a teammate?

A trusted AI agent with access to the [Kukeon](../index.md) CLI can start Linux terminals, inspect them and leave them running for a human to join. The agent manages the host through `kuke`. Simply [running a coding agent in a container](parallel-ai-agents.md) does not grant it that control.

## Provision and inspect terminals from an agent

[Install Kukeon v0.12.0 on Linux](persistent-terminals.md#start-a-terminal-that-outlives-your-session). These examples assume an agent that can run shell commands on the host as a member of the `kukeon` group, with access to the `kukeond` daemon socket. Treat that access as administrative. It extends across cells, even if you give it to an agent inside a container. Use only trusted automation.

Start two named cells (containerized workspaces) in the default scope. The `-d` flag returns control to the agent while the shells keep running.

```bash
kuke run --image docker.io/library/debian:stable-slim --name review-api -d
kuke run --image docker.io/library/debian:stable-slim --name review-docs -d
kuke get cells -o json
kuke exec review-api -- cat /etc/debian_version
kuke screenshot review-api
```

Expect both names in the inventory. [`kuke exec`](../cli/kuke-exec.md) runs a separate process and returns its output and exit status to the caller. The version number won't appear in the shared shell.

## Let an agent read and type

[`kuke screenshot`](../cli/kuke-screenshot.md) returns the current terminal screen as text or, with `-o json`, structured data. To show the command there, first check the screen for an idle shell prompt and agree who will type.

```bash
kuke write review-api "cat /etc/debian_version"
kuke screenshot review-api
# After checking the pending command, press Enter
kuke write review-api "^M"
kuke screenshot review-api
```

Here `^M` presses Enter. Read the screen again if output hasn't arrived yet. A screen snapshot alone cannot establish a command's exit status.

[Majordomo](../vision.md#agents-as-operators), Kukeon's own assistant, shows the proposed [`kuke write` command](../cli/kuke-write.md) for approval. Other clients with socket access can send input directly.

## Attach together

Give a trusted human the cell name, `review-api`. They can open it in the [web UI over an SSH tunnel](../web-ui/index.md#access-from-another-machine) or run this on the host.

```bash
kuke attach review-api
```

Several clients can attach at once. Each sees the same terminal and can type. Pause automation during manual intervention. Press **Ctrl+]** twice to detach. The agent can later list cells again and resume inspecting the same name. Use `kuke stop review-docs` when that shell is finished. `kuke start review-docs` starts a new process, so [live shell state is lost](persistent-terminals.md).

![The Debian Shell's terminal in the web UI with the notice "another client attached · 2 attached" in the corner](../assets/screenshots/shared-attach.png){ width="1160" height="852" loading="lazy" }

## Background and scheduled work

For a one-shot task, use a saved configuration (Config) that enables headless mode and accepts `PROMPT`. Replace `reviewer` with that Config's name. Detaching alone does not make an interactive tool headless.

```bash
kuke get configs
kuke run --from-config reviewer --mode headless --param PROMPT="Summarize the repository" -d
kuke get cells -l kukeon.io/config=reviewer
```

For recurring work, set [`spec.schedule` on a Config](../manifests/config.md#specschedule-object-optional) whose default workload can run unattended and apply its complete manifest with `kuke apply -f reviewer.yaml`. Each cron trigger creates a fresh cell. It does not send commands to a running shell.

## Know the limits

- **No hand-over or lock.** Everyone attached can type at the same time; there is no turn-taking.
- **No per-cell permission.** Anyone who can reach `kukeond`, or is signed in to the web UI, can attach to, read and type into any attachable cell. `kuke screenshot` and `kuke write` reach any attachable cell with no per-cell check.
- **One admin login.** The web UI has no per-user accounts, so "sharing" means sharing one host with people you trust.

## When Kukeon is not the right fit

- **You need to share with people you don't trust on the host.** There are no per-user accounts, roles or per-cell permissions.
- **You want to pair across the internet without a host of your own.** Kukeon is self-hosted: the web UI listens on localhost, and remote people reach it through your own tunnel, such as `ssh -L`.
- **You are not on Linux.** Kukeon needs Linux with cgroup v2, containerd and iptables.
- **You need a stable API.** Kukeon is pre-v1.

## FAQ

### Can an AI agent type into my terminal while I watch?

Yes. An agent that can run `kuke` against the `kukeond` socket can read the screen with `kuke screenshot` and type with `kuke write`, while you watch the same terminal in the web UI or with `kuke attach`.

### Can two people use the same terminal at once?

Yes. Both attach to the same cell, from the web UI or with `kuke attach`, and both can type. Each is told when the other attaches or detaches.

### Can I stop an agent from typing into a terminal?

Not with a permission today. Any client that reaches `kukeond` can write to any attachable cell. Limit who and what can reach the daemon socket, which is restricted to the `kukeon` group.

### Does the agent see what I type?

It sees what the terminal shows: `kuke screenshot` prints the rendered screen, and `kuke log` prints the recorded output.
