---
title: Manage Linux terminals with an AI agent and share a live shell
description: Use the Kukeon CLI to let a trusted AI agent provision Linux shells, run commands, inspect sessions and hand a live terminal to a human.
faq: true
---

# How do I share a terminal with an AI agent or a teammate?

A trusted AI agent with access to the [Kukeon](../index.md) CLI can start Linux terminals, inspect them and leave them running for a human to join. The agent manages the host through `kuke`. Simply [running a coding agent in a container](parallel-ai-agents.md) does not grant it that control.

## Provision and inspect terminals from an agent

[Install Kukeon on Linux](../getting-started.md). These examples assume an agent that can run shell commands on the host as a member of the `kukeon` group, with access to the `kukeond` daemon socket. Treat that access as administrative. It extends across cells, even if you give it to an agent inside a container. Use only trusted automation.

Before creating anything, run this read-only check as the agent's host account, without `sudo`.

```bash
kuke get cells -o json
```

If access fails, stop. Ask an administrator to review [Daily use without sudo](../install/install-linux.md#daily-use-without-sudo). After a group membership change, start a fresh login session or restart the agent process with its new groups and repeat the check.

Once the command returns JSON, check that both names below are unused. Start two named cells (containerized workspaces) in the default scope. The `-d` flag returns control to the agent while the shells keep running.

```bash
kuke run --image docker.io/library/debian:stable-slim --name review-api -d
kuke run --image docker.io/library/debian:stable-slim --name review-docs -d
kuke get cells -o json
kuke exec review-api -- cat /etc/debian_version
kuke screenshot review-api
```

Expect both names in the inventory. [`kuke exec`](../cli/kuke-exec.md) runs a separate process and returns its output and exit status to the caller. The version number won't appear in the shared shell. Prefer `kuke exec` for automation unless someone needs to see or interact with the command in the shared terminal.

## Let an agent read and type

[`kuke screenshot`](../cli/kuke-screenshot.md) returns the current terminal screen as text or, with `-o json`, structured data. To show the command there, first check the screen for an idle shell prompt and agree who will type.

```bash
kuke write review-api "cat /etc/debian_version"
kuke screenshot review-api
```

Inspect the pending line. Continue only if it shows exactly `cat /etc/debian_version` at the shell prompt and no other client is typing. Send Enter separately.

```bash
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

The [Majordomo health sweep](../concepts/team.md#the-majordomo-health-sweep) is an unattended task installed by `kuke team init`. Its saved configuration (Config) gets its instructions from the `kuke-majordomo-health-sweep` skill. The hourly schedule starts suspended. Inspect it first.

```bash
kuke team task list kuke
kuke get config kuke-majordomo-claude-health-sweep -o yaml
```

To run one sweep without enabling the schedule, first sign in to Claude in Majordomo. The sweep uses that login, has access to the daemon socket and spends model credits. The Config supplies the headless workload. `-d` returns control to the caller.

```bash
kuke run --from-config kuke-majordomo-claude-health-sweep -d
```

After completion, check `kuke health reports`. A clean health digest needs no new report. The [health sweep guide](../concepts/team.md#the-majordomo-health-sweep) shows how to enable and disable recurring runs.

Each eligible run starts a fresh cell. If the previous scheduled cell is still active, Kukeon skips that run. Scheduled cells delete themselves when finished. Rerun the `kuke get config` command above to check [schedule status](../manifests/config.md#status). `status.schedule.skippedFires` counts skipped runs, including missed deadlines. `status.schedule.lastError` shows the last failure and clears after a successful run.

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
