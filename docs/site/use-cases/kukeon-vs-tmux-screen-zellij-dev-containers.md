---
title: Kukeon vs tmux, screen, Zellij, VS Code dev containers and Docker
description: "Kukeon compared with tmux, GNU screen, Zellij, VS Code dev containers and Docker: what each does for terminals and AI agents, and when to use which one."
faq: true
---

# Kukeon vs tmux, screen, Zellij, VS Code dev containers and Docker

[Kukeon](../index.md) runs each terminal or AI coding agent in its own container (a cell) on a Linux host, shows them side by side in a browser, and keeps them running when you disconnect. tmux, screen and Zellij keep terminal sessions alive and split them into panes with no containers; VS Code dev containers give a project a container inside the editor; Docker runs containers in general. They overlap, and several of them can be used together.

Each claim about another tool below was checked against that tool's own documentation in December 2026; follow the links for the current details.

## At a glance

|                                   | Kukeon                                                                | tmux                                   | GNU screen                               | Zellij                                                         | VS Code dev containers                                   | Docker                                                       |
| --------------------------------- | --------------------------------------------------------------------- | -------------------------------------- | ---------------------------------------- | -------------------------------------------------------------- | -------------------------------------------------------- | ------------------------------------------------------------ |
| What it is                        | Workbench of terminals and agents, each in its own container          | Terminal multiplexer                   | Terminal multiplexer                     | Terminal workspace and multiplexer                             | Container per project, opened in the editor              | Container engine                                             |
| Session survives a disconnect     | Yes: the terminal runs in the cell                                    | Yes: sessions live in the tmux server  | Yes: detach and `screen -r`              | Yes                                                            | Closing VS Code stops the container by default           | Yes, if started with `-it` and detached with `Ctrl-P Ctrl-Q` |
| Panes and tabs in one window      | No: one terminal per cell, tiled in the browser                       | Yes                                    | Yes                                      | Yes, plus floating panes and KDL layouts                       | The editor's terminal panel                              | No                                                           |
| Browser UI                        | Yes, built in                                                         | Not documented                         | Not documented                           | Yes, a built-in web client since 0.43, off by default          | In the editor, or in a browser through GitHub Codespaces | No (Docker Desktop is a desktop app)                         |
| Isolated environment per terminal | Yes: own image, filesystem and cgroup                                 | No: panes share the host               | No                                       | No                                                             | Yes: one container per project                           | Yes                                                          |
| Environment defined as code       | YAML Cells, CellBlueprints and CellConfigs, `kuke apply -f`           | Config file and scripts                | `.screenrc`                              | KDL layouts                                                    | `devcontainer.json`                                      | Dockerfile, `compose.yaml`                                   |
| Several clients on one session    | Yes, with attach and detach notices                                   | Yes                                    | Yes (`-x`; other users with `multiuser`) | Yes, each user with their own cursor                           | Not part of the dev container spec                       | Several `docker attach` clients share the stream             |
| Scripts or agents read and type   | `kuke screenshot`, `kuke write`                                       | `capture-pane`, `send-keys`            | `hardcopy`, `stuff`                      | `zellij action dump-screen`, `write-chars`                     | `docker exec` into the container                         | `docker exec`, `docker attach`                               |
| AI coding agents                  | Claude Code and Codex agents, each in its own cell; OpenCode in teams | Run them in a pane                     | Run them in a window                     | Run them in a pane                                             | Run them in the container, or as editor extensions       | Run them in a container                                      |
| Platforms                         | Linux only (amd64, arm64)                                             | Linux, macOS, BSDs, Solaris            | Unix-like systems                        | Linux, macOS, Windows (since 0.44)                             | Windows, macOS, Linux (needs Docker)                     | Linux, macOS, Windows                                        |
| Survives a reboot                 | Cell definitions do; running containers don't                         | No: sessions end when the server exits | No                                       | Session resurrection restores layouts; commands wait for Enter | The container can be started again                       | Containers can restart with a restart policy                 |

## Use tmux or screen instead if…

- you want panes and windows inside the terminal you already use, over SSH, on any Unix-like system including macOS;
- you don't need each terminal to be its own container;
- you want a single binary with no daemon of its own and no container runtime.

[tmux](https://man.openbsd.org/tmux.1) and [GNU screen](https://www.gnu.org/software/screen/manual/screen.html) also let several clients share a session, and scripts can drive them (`tmux send-keys` and `capture-pane`; `screen -X stuff` and `hardcopy`). Their sessions live in a server process, so they end when that process exits or the host reboots.

## Use Zellij instead if…

- you want a modern multiplexer with layouts, floating panes and plugins, on Linux, macOS or Windows;
- you want to open your terminal sessions in a browser without containers: Zellij's [web client](https://zellij.dev/documentation/web-client.html) (0.43 and later) serves them, off by default and behind a login token;
- you want layouts and pane commands restored after a reboot: [session resurrection](https://zellij.dev/documentation/session-resurrection.html) brings them back, with each command waiting for Enter.

## Use VS Code dev containers instead if…

- you work in VS Code and want the project's tools inside the editor, from a [`devcontainer.json`](https://containers.dev/) in the repository;
- you need Windows or macOS: dev containers run wherever Docker does;
- you want the same definition in GitHub Codespaces or the Dev Container CLI.

By default VS Code [stops the container](https://containers.dev/implementors/json_reference/) when you close the window (`shutdownAction`), so long-running terminals are not its focus.

## Use Docker instead if…

- you run services or applications, not interactive workbenches: Docker and [Docker Compose](https://docs.docker.com/compose/) define and run them on Linux, macOS and Windows;
- you need Windows or macOS.

Kukeon and Docker can run on the same host: Kukeon uses containerd namespaces of its own and never sees Docker's containers. See the [FAQ](../faq.md#can-i-run-kukeon-and-docker-on-the-same-host).

## Use Kukeon if…

- you want several terminals and AI coding agents side by side in a browser, each in its own container with its own image and tools ([multiple terminals](multiple-terminals.md), [parallel agents](parallel-ai-agents.md));
- they should keep running when you close the tab or your SSH session drops ([persistent terminals](persistent-terminals.md));
- agents and people should be able to attach to, read and type into the same terminal ([share a terminal](share-a-terminal.md));
- environments should be YAML you apply with `kuke apply -f` ([one terminal per project](isolated-terminal-per-project.md)).

And you accept its limits: Linux only (amd64 and arm64, cgroup v2, containerd and iptables), pre-v1, and one admin login with no per-user accounts or per-cell permissions.

## FAQ

### Is Kukeon a tmux alternative?

For keeping terminals running across disconnects and attaching from several clients, yes. It differs in that each terminal is its own container and opens in a browser, and it does not split one terminal into panes. Many people will keep using tmux inside a Kukeon cell, or tmux alone when they don't need containers.

### Can I use tmux inside a Kukeon terminal?

A cell runs whatever its image carries. With an image that includes tmux, run it in the cell's terminal like any other program.

### Is Kukeon a replacement for dev containers?

Not for working inside VS Code. Both give a project its own container; Kukeon opens it as a terminal in the browser or with `kuke attach`, keeps it running after you disconnect, and runs agents beside it. Dev containers open it in the editor and work on Windows and macOS.

### Does Kukeon replace Docker?

No. Kukeon runs on containerd, not on Docker, and is for interactive terminals and agents on one host. It can run next to Docker on the same host.
