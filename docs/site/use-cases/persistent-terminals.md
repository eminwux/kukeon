---
title: Persistent terminals that survive closing the browser or SSH
description: "How to keep a terminal running after you close the browser tab or your SSH session drops, with Kukeon cells you reattach from the web UI or with kuke attach."
faq: true
---

# How do I keep a terminal running after I close the browser or SSH?

Run the terminal in a [Kukeon](../index.md) cell. The terminal lives in the cell, a container on your Linux host that `kukeond` manages, not in the browser tab or the SSH session you opened it from: close the tab or lose the connection and it keeps running, and opening the cell again resumes it, from the web UI or with `kuke attach`.

![A Debian Shell's terminal in the web UI: the kernel version, the OS release, the bash and apt versions and a listing of /usr/bin](../assets/screenshots/cell-terminal-shell.png){ width="1144" height="852" loading="lazy" }

## Start a terminal that outlives your session

From the web UI, **New → Shell** creates a cell from any image and opens its terminal. Close the tab whenever you like; open the cell from the **Workbench** to pick up where you left off.

From an SSH session on the host:

```bash
kuke run --image docker.io/library/debian:stable-slim --name work
# ... start a long build, then press ^]^] to detach, or just lose the connection
```

Later, from a new SSH session or another terminal:

```bash
kuke get cells
kuke attach work
```

`kuke attach` is only a client of the cell's terminal: when it detaches (`^]^]`) or its connection drops, the cell keeps running. With its screens on, its exit line says how the session ended; after a detach it adds the command that attaches again.

## What survives, and what doesn't

| Event                               | The terminal                                                                                                                         |
| ----------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| Closing the browser tab             | Keeps running; reopen the cell to resume.                                                                                            |
| Detaching or dropping `kuke attach` | Keeps running; `kuke attach <cell>` resumes.                                                                                         |
| The workload exits                  | The session ends, and `kuke attach` reports the exit code.                                                                           |
| A `kukeond` restart                 | Not verified: [What ships today](../vision.md#what-ships-today) lists surviving a daemon restart as unverified.                      |
| A host reboot                       | Running containers stop. Cell definitions in `/opt/kukeon` persist; see [What happens on reboot?](../faq.md#what-happens-on-reboot). |

Files you want to keep across a cell being recreated belong in a volume: volumes and per-Config state volumes keep data and harness logins across restarts and re-creation. Everything a terminal printed is recorded, so [`kuke log <cell>`](../cli/kuke-log.md) prints it and **Replay** in the web UI plays it back, even after you were away.

## When Kukeon is not the right fit

- **You only need one long-running shell on a server you already use.** tmux or screen keep a session alive across SSH disconnects with no daemon or containers. See [Kukeon vs tmux, screen, Zellij, dev containers and Docker](kukeon-vs-tmux-screen-zellij-dev-containers.md).
- **You need sessions to survive a reboot.** Running containers do not survive a reboot; the cell definitions do.
- **You are not on Linux.** Kukeon needs Linux with cgroup v2, containerd and iptables.
- **You need a stable API.** Kukeon is pre-v1.

## FAQ

### Does the terminal keep running when I close the browser?

Yes. The terminal runs in the cell, not in the page. Open the cell again in the web UI to resume it.

### Is this a replacement for tmux over SSH?

For keeping a session alive across disconnects, it does the same job: the terminal runs on the host, and you reattach with `kuke attach`. Unlike tmux, each terminal is also its own container, can be opened in a browser, and is recorded. tmux needs no daemon or containers and splits one window into panes, which Kukeon does not do inside a terminal.

### Can I see what happened while I was away?

Yes. Terminals are recorded as asciicast: `kuke log <cell>` prints the output, and **Replay** in the web UI plays it back with a timeline.

### Do terminals survive a reboot?

No. Running containers do not survive a reboot. The cells' definitions in `/opt/kukeon` stay, and on systemd hosts `kukeond` comes back by itself.
