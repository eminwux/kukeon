---
title: Persistent Linux terminals in a browser or over SSH
description: "How to keep a terminal running after you close the browser tab or your SSH session drops, with Kukeon cells you reattach from the web UI or with kuke attach."
faq: true
---

# How do I keep a terminal running after I close the browser or SSH?

Run a shell on your Linux server with [Kukeon](../index.md) and open it from a browser or the host CLI. The shell runs in a **cell**, a containerized workspace managed by the server. Closing a tab or dropping SSH disconnects the viewer. Reopen the same cell to resume the live shell, including its working directory and running jobs.

## Start a terminal that outlives your session

On a fresh Debian or Ubuntu host with systemd, sudo, cgroup v2 and an amd64 or arm64 CPU, [prepare the host](../getting-started.md#1-prepare-your-linux-host) and install Kukeon. This example pins v0.12.0 because the unpinned installer defaults to edge.

```bash
sudo apt-get update
sudo apt-get install containerd iptables curl ca-certificates git
sudo systemctl enable --now containerd
curl -fsSL https://kukeon.io/install.sh | KUKE_VERSION=v0.12.0 bash
```

Save the web password the installer prints. Run these commands on the host. Use unused names with a common project prefix so you can find related terminals together. Each `-d` starts a shell without attaching.

```bash
sudo kuke run --image docker.io/library/debian:stable-slim --name app-build -d
sudo kuke run --image docker.io/library/debian:stable-slim --name app-test -d
sudo kuke get cells
sudo kuke attach app-build
```

Expect two cells and a shell prompt in `app-build`. In that shell, set a variable and print the shell's process ID.

```sh
task=build
echo "$task $$"
```

Press **Ctrl+]** twice to detach. From another machine, forward the web port in a separate terminal, replacing `user@host` with your SSH destination.

```bash
ssh -N -L 5129:localhost:5129 user@host
```

Open `http://localhost:5129` and sign in as `root`. Open `app-build` from the Workbench. If v0.12.0 shows only the agent setup checklist, use `http://localhost:5129/#/workspace/default/default/default/app-build` after signing in. A plain shell needs no model login. The UI has one administrative account, so limit access to trusted operators.

Close the tab without typing `exit`. Reopen the same terminal (restore the tunnel first if needed) and run `echo "$task $$"`. Expect `build` and the same ID. The separate `app-test` shell has no such variable. From a new SSH session, `sudo kuke attach app-build` returns to that same shell.

![A Debian Shell's terminal in the web UI: the kernel version, the OS release, the bash and apt versions and a listing of /usr/bin](../assets/screenshots/cell-terminal-shell.png){ width="1144" height="852" loading="lazy" }

## What survives, and what doesn't

| Event                               | The terminal                                                                                                                         |
| ----------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| Closing the browser tab             | Keeps running; reopen the cell to resume.                                                                                            |
| Detaching or dropping `kuke attach` | Keeps running; `kuke attach <cell>` resumes.                                                                                         |
| The workload exits                  | The session ends, and `kuke attach` reports the exit code.                                                                           |
| A `kukeond` restart                 | Not verified: [What ships today](../vision.md#what-ships-today) lists surviving a daemon restart as unverified.                      |
| A host reboot                       | Running containers stop. Cell definitions in `/opt/kukeon` persist; see [What happens on reboot?](../faq.md#what-happens-on-reboot). |

Files you want to keep across a cell being recreated belong in a volume: volumes and per-Config state volumes keep data and harness logins across restarts and re-creation. Review recorded output with [`kuke log <cell>`](../cli/kuke-log.md) or **Replay** in the web UI. Recordings cannot restore a running process.

## When Kukeon is not the right fit

- **You only need one long-running shell on a server you already use.** tmux or screen keep a session alive across SSH disconnects without a Kukeon installation or containers. See [Kukeon vs tmux, screen, Zellij, dev containers and Docker](kukeon-vs-tmux-screen-zellij-dev-containers.md).
- **You need sessions to survive a reboot.** Running containers do not survive a reboot; the cell definitions do.
- **You are not on Linux.** Kukeon needs Linux with cgroup v2, containerd and iptables.
- **You need a stable API.** Kukeon is pre-v1.

## FAQ

### Does the terminal keep running when I close the browser?

Yes. The terminal runs in the cell, not in the page. Open the cell again in the web UI to resume it.

### Is this a replacement for tmux over SSH?

SSH provides remote access. tmux keeps shells on the server between connections and can split a window into panes. Browser terminals vary in how they handle disconnects. Kukeon keeps the shell in a server-managed container and lets you [manage several environments in one browser](multiple-terminals.md) or attach over SSH. For panes in an existing host shell, tmux may be simpler.

### Can I see what happened while I was away?

Yes. Terminals are recorded as asciicast: `kuke log <cell>` prints the output, and **Replay** in the web UI plays it back with a timeline.

### Do terminals survive a reboot?

No. Running containers do not survive a reboot. The cells' definitions in `/opt/kukeon` stay, and on systemd hosts `kukeond` comes back by itself.
