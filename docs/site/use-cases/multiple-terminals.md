---
title: Run multiple terminals side by side in the browser
description: How to run multiple Linux terminals side by side in your browser with Kukeon, each in its own container with its own image and tools, from the web UI or kuke.
faq: true
---

# How do I run multiple terminals side by side in the browser?

Install [Kukeon](../index.md) on a Linux host and open its web UI at `http://localhost:5129`: the **Workbench** shows the terminals of all your cells side by side, and **New → Shell** opens another one. Each terminal is a **cell**, a container with its own image, shell and tools, and it keeps running when you close the tab.

[![The Kukeon web UI on the Workbench, shown with demo data. A sidebar lists six cells: three agents and three Shells. Above the grid, a strip reads Memory 3.4 GiB of 32 GiB and CPU 1.2 of 8. Six tiles each show the last lines of a cell's terminal with its CPU and memory, and the side panel holds the debian-1 Shell's terminal.](../assets/screenshots/console.png){ width="1600" height="1000" loading="lazy" }](../assets/screenshots/console.png){ .kk-only-wide }
![The Workbench in a phone-width browser, shown with demo data: a menu button, the Workbench and Manage switch and New in the top bar, the memory and CPU strip, and the tiles of a Claude agent and a Codex agent, one above the other.](../assets/screenshots/console-narrow.png){ .kk-only-narrow width="390" height="844" loading="lazy" }

## How it works

**Install** on a Linux host (amd64 or arm64 with cgroup v2, containerd and iptables). The installer checks the [prerequisites](../install/prerequisites.md) and ends by printing the web UI's address and login:

```bash
curl -fsSL https://kukeon.io/install.sh | bash
```

**Open the web UI** at `http://localhost:5129` and sign in. On a remote host, forward the port first:

```bash
ssh -L 5129:localhost:5129 <host>
```

**Open terminals.** **New → Shell** creates a plain interactive cell from any image, a Debian or Alpine userland or an image that carries your own tools, and opens its terminal. Open as many as you like; the Workbench tiles them, and **Search grid** filters them by name.

The same from the CLI: `kuke run --image` starts a one-container cell from an image, and `-d` returns without attaching. `kuke attach` opens a cell's terminal in your shell; detach with `^]^]` and the cell keeps running.

```bash
kuke run --image docker.io/library/debian:stable-slim --name debian -d
kuke run --image docker.io/library/alpine:latest --name alpine -d
kuke get cells
kuke attach debian
```

The web UI and the CLI talk to the same daemon, `kukeond`, so a cell started from one shows up in the other. Agents such as Claude Code and Codex sit in the same grid as your Shells: see [Run several AI coding agents in parallel](parallel-ai-agents.md).

## What you get beyond tabs

- **Each terminal is its own environment.** Two Shells can run different images on the same host, for example Debian beside Kali; see [One isolated terminal per project](isolated-terminal-per-project.md).
- **Terminals outlive the browser.** The terminal runs in the cell, not in the page: close the tab, open the cell again and you are back where you were. See [Persistent terminals](persistent-terminals.md).
- **Terminals are recorded.** **Replay** in the web UI plays a terminal back, and [`kuke log`](../cli/kuke-log.md) prints what it recorded.
- **Several clients per terminal.** People and agents can attach to the same terminal; see [Share a terminal](share-a-terminal.md).

## When Kukeon is not the right fit

- **You are not on Linux.** Kukeon needs Linux with cgroup v2, containerd and iptables. There is no macOS or Windows version; on a Mac you would run it in a Linux VM.
- **You only want panes in your local terminal emulator.** A terminal multiplexer such as tmux, screen or Zellij splits one terminal window into panes with no daemon or containers. See [Kukeon vs tmux, screen, Zellij, dev containers and Docker](kukeon-vs-tmux-screen-zellij-dev-containers.md).
- **You need per-user accounts.** The web UI has one admin login, and anyone signed in can attach to any cell.
- **You need a stable API.** Kukeon is pre-v1: manifests, CLI commands and daemon behavior can still change between minor releases.

## FAQ

### Is each terminal a separate container?

Yes. Each terminal is a cell: a group of containers in its own cgroup, started from the image you pick, with its own filesystem, shell and tools. All cells share the host's Linux kernel.

### Can I open the same terminal in two browser tabs?

Yes. Several clients can attach to the same terminal at once, and each is told when another attaches or detaches.

### Do I need Docker?

No. Kukeon runs its containers on containerd directly. It can run on a host that also runs Docker, in containerd namespaces of its own.

### How do I list and reopen my terminals from the shell?

`kuke get cells` lists the cells, and `kuke attach <cell>` opens a cell's terminal in your shell. `^]^]` detaches.
