---
title: Share a terminal with an AI agent or a teammate
description: How to share one live terminal with an AI agent or a teammate in Kukeon. Several clients attach at once, and agents read the screen and type with kuke write.
faq: true
---

# How do I share a terminal with an AI agent or a teammate?

In [Kukeon](../index.md), several clients, people or agents, can attach to the same cell terminal at once, from the web UI or with `kuke attach`, and each is told when another attaches or detaches. An agent can also read the terminal's screen with `kuke screenshot` and type into it with `kuke write`, so you can watch it work in a terminal you both see.

![The Debian Shell's terminal in the web UI with the notice "another client attached · 2 attached" in the corner](../assets/screenshots/shared-attach.png){ width="1160" height="852" loading="lazy" }

## Attach together

Open a cell's terminal in the web UI, or attach from a shell on the host:

```bash
kuke attach mycell
```

Anyone else signed in to the web UI, or in the `kukeon` group on the host, can open the same cell. Every client sees the same screen and can type. When someone attaches, the others see `another client attached · 2 attached`; when someone leaves, `a client detached · 1 attached`. `^]^]` detaches without stopping the cell.

## Let an agent read and type

`kuke screenshot` prints the terminal's current screen as text, with colors (`-o ansi`) or as JSON (`-o json`). `kuke write` types bytes into the terminal as if typed; `^M` is Enter.

```bash
# What is the terminal showing?
kuke screenshot mycell

# Type a command without running it, check it, then press Enter
kuke write mycell "make test"
kuke screenshot mycell
kuke write mycell "^M"
```

Both work from the host and from any cell that has the `kukeond` socket mounted, so an agent in another cell can drive a terminal you are watching. [Majordomo](../vision.md#agents-as-operators), Kukeon's own assistant, works this way: it shows the exact `kuke write` command and runs it only after you approve it.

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
