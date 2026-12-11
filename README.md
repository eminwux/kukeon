# Kukeon — The workbench for terminal lovers. Built for humans and agents.

_Unleash the terminal._

Kukeon runs multiple terminals and AI coding agents side by side in your browser, each in its own isolated container, that keep running when you close the tab. It is an open-source, terminal-native and agent-native Linux workbench that brings the power of the shell and artificial intelligence together into a unified working environment.

[![License: Apache 2.0](https://img.shields.io/badge/license-Apache%202.0-green)](LICENSE)
[![Latest release](https://img.shields.io/github/v/release/eminwux/kukeon)](https://github.com/eminwux/kukeon/releases/latest)
[![Edge Build](https://github.com/eminwux/kukeon/actions/workflows/edge.yaml/badge.svg?branch=main)](https://github.com/eminwux/kukeon/actions/workflows/edge.yaml)

<p align="center"><a href="https://kukeon.io"><img src="docs/site/assets/screenshots/console.png" width="880" alt="The Kukeon web UI on the Workbench, shown with demo data. A sidebar lists six cells: three agents and three Shells. Above the grid, a strip reads Memory 3.4 GiB of 32 GiB and CPU 1.2 of 8. Six tiles each show the last lines of a cell's terminal with its CPU and memory, and the side panel holds the debian-1 Shell's terminal."></a></p>

**[Website](https://kukeon.io)** · **[Documentation](https://kukeon.io/getting-started/)** · **[Discord](https://discord.gg/MHrq9wZqj3)**

## Quick install

You need a Linux host (amd64 or arm64) with iptables and a running containerd, plus git for teams. The [prerequisites page](https://kukeon.io/install/prerequisites/) has the full list, and the installer checks it for you.

```bash
curl -fsSL https://kukeon.io/install.sh | bash
```

The installer sets everything up and ends by printing the web UI's address and login.

Open `http://localhost:5129` and sign in. On a remote host, run `ssh -L 5129:localhost:5129 <host>` first, then open the same address on your machine.

Now start something:

- **A terminal:** **New → Shell**, pick an image, and its terminal opens. From the CLI: `kuke run --image docker.io/library/debian:stable-slim`.
- **An agent:** log in to Claude or Codex in **Get started**, then **New → Standalone agent**. From the CLI: `kuke create agent --harness claude -a`.

For the stable channel, a check-only run, or a manual or air-gapped install, see the [install page](https://kukeon.io/install/install-linux/).

<table>
  <tr>
    <td width="50%"><img src="docs/site/assets/screenshots/cell-terminal-shell.png" alt="A Debian Shell's terminal in the web UI: the kernel version, the OS release, the bash and apt versions and a listing of /usr/bin"></td>
    <td width="50%"><img src="docs/site/assets/screenshots/cell-terminal-claude.png" alt="A Claude Code agent's terminal in the web UI: it shows the test script it wrote for a word-count script and the test's output, PASS, above its input box"></td>
  </tr>
  <tr>
    <td align="center">A terminal</td>
    <td align="center">An agent</td>
  </tr>
</table>

## What you can do

- **Terminals:** each one is a cell with its own image, shell and tools; close the browser and it keeps running. → [Web UI tour](https://kukeon.io/web-ui/#cell-terminal)
- **Agents:** Claude Code, Codex and OpenCode, each in a cell of its own, beside your terminals. → [Your first agent](https://kukeon.io/guides/first-agent/)
- **Environments as code:** Blueprints and Configs are YAML; apply them with `kuke apply -f` or edit them in the web UI. → [CellConfig](https://kukeon.io/manifests/config/)
- **Sharing a terminal:** several people or agents can attach to one terminal, and agents can read and type into it. → [`kuke attach`](https://kukeon.io/cli/kuke-attach/)
- **Automation:** run a Config unattended with one prompt, or on a cron schedule. → [Four ways to run](https://kukeon.io/vision/#one-model-four-ways-to-run)
- **Majordomo:** Kukeon's own assistant, which changes things only when you ask; its limits come from its instructions, not a permission model. → [Agents as operators](https://kukeon.io/vision/#agents-as-operators)

## Status

- **Pre-v1:** manifests, CLI commands and daemon behavior can still change between minor releases.
- **One admin login:** the web UI has no per-user accounts, and anyone signed in, or in the `kukeon` group, can attach to any cell.
- **Linux only:** amd64 and arm64 with cgroup v2, containerd and iptables.

The full list is in [What ships today](https://kukeon.io/vision/#what-ships-today).

## Learn more

Use cases: [multiple terminals side by side](https://kukeon.io/use-cases/multiple-terminals/) · [AI coding agents in parallel](https://kukeon.io/use-cases/parallel-ai-agents/) · [persistent terminals](https://kukeon.io/use-cases/persistent-terminals/) · [sharing a terminal with an agent](https://kukeon.io/use-cases/share-a-terminal/) · [one isolated terminal per project](https://kukeon.io/use-cases/isolated-terminal-per-project/) · [Kukeon vs tmux, screen, Zellij, dev containers and Docker](https://kukeon.io/use-cases/kukeon-vs-tmux-screen-zellij-dev-containers/)

[Documentation](https://kukeon.io/getting-started/) · [Concepts](https://kukeon.io/concepts/overview/) · [CLI reference](https://kukeon.io/cli/commands/) · [Vision](https://kukeon.io/vision/) · [Building a Goal Compiler](https://kukeon.io/goal-compiler/) · [Uninstall](https://kukeon.io/cli/kuke-uninstall/)

## Contributing

Contributions that keep Kukeon simple and correct are welcome; start with the [local development guide](https://kukeon.io/guides/local-dev/). The backlog is the roadmap: see [GitHub Issues](https://github.com/eminwux/kukeon/issues).

## Community

Questions or ideas? Join the [Kukeon Discord](https://discord.gg/MHrq9wZqj3).

## License

[Apache License 2.0](LICENSE) · © 2025 Emiliano Spinella (eminwux)
