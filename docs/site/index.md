---
template: home.html
hide:
  - navigation
  - toc
---

<section class="kk-hero" markdown>

# <span class="kk-hero__line">Kukeon —</span> <span class="kk-hero__line">The workbench for terminal lovers.</span> <span class="kk-hero__line">Built for humans and agents.</span>

<p class="kk-tagline">Unleash the terminal.</p>

<p class="kk-lead">Kukeon is an open-source, terminal-native and agent-native Linux workbench that brings the power of the shell and artificial intelligence together into a unified working environment.</p>

<div class="kk-install" markdown>

```bash
curl -fsSL https://kukeon.io/install.sh | bash
```

</div>

<div class="kk-actions" markdown>

[Read the docs](getting-started.md){ .kk-btn .kk-btn--primary }
[View on GitHub](https://github.com/eminwux/kukeon){ .kk-btn .kk-btn--secondary }

</div>

<figure class="kk-shot kk-shot--hero" data-title="Workbench" markdown>

![The Kukeon Workbench in the web UI: a Claude agent and a Codex agent at work above two shell terminals, Debian and kubectl, with the list of cells in the sidebar](assets/screenshots/workbench.png){ width="1440" height="900" }

</figure>

</section>

<section class="kk-section kk-pair" markdown>

## Terminals and agents, side by side

<p class="kk-section__lead">Organize your terminals, define your environments as code, collaborate with others, work alongside AI agents such as Claude Code and Codex, and transform repetitive tasks into automations.</p>

<div class="kk-pair__grid" markdown>

<figure class="kk-shot" data-title="Shell" markdown>

![A Shell cell's terminal in the web UI: a Debian prompt showing the kernel version and the first installed packages](assets/screenshots/cell-terminal-shell.png){ width="1144" height="360" loading="lazy" }

<figcaption markdown>**A terminal.** Each one is a cell with its own image, shell and tools. Close the browser and it keeps running.</figcaption>

</figure>

<figure class="kk-shot" data-title="Claude agent" markdown>

![A Claude agent's terminal in the web UI: the agent has read, edited and test-run a release script, and waits at its prompt](assets/screenshots/cell-terminal-agent.png){ width="1144" height="360" loading="lazy" }

<figcaption markdown>**An agent.** Claude Code, Codex and OpenCode, each in a cell of its own, beside your terminals.</figcaption>

</figure>

</div>

</section>

<section class="kk-section kk-feature" markdown>

<div class="kk-feature__text" markdown>

## Environments as code and schedules

Blueprints and Configs are YAML, applied with `kuke apply -f` or edited in the web UI. A harness mode picks an interactive session or an unattended one-prompt run.

A Config can carry a cron `spec.schedule`; kukeond starts a fresh cell from it at each fire time.

[Configs and schedules in the Web UI tour](web-ui/index.md#configs-and-schedules){ .kk-more }

</div>

<div class="kk-feature__media" markdown>

<figure class="kk-shot" data-title="Config" markdown>

![A Config's page in the web UI showing its API document: the CellConfig's labels, its blueprint, its values and its cron schedule, and the schedule's status](assets/screenshots/config-document.png){ width="1144" height="774" loading="lazy" }

</figure>

<figure class="kk-shot" data-title="Configs" markdown>

![The Configs list under Manage: nine Configs with their scope, and one of them, docs-writer-claude-link-check, runs on the schedule 0 6 * * * with its next fire time](assets/screenshots/configs.png){ width="1144" height="482" loading="lazy" }

</figure>

</div>

</section>

<section class="kk-section kk-feature" markdown>

<div class="kk-feature__text" markdown>

## Collaboration

Several clients, people or agents, can attach to the same cell terminal at once and are told when others attach or detach. Agents and scripts can read a terminal's screen and type into it. There is no formal hand-over or lock.

Teams organize agent roles and tasks. Everyone shares one host: the web UI has one admin user and password, and there are no separate accounts or sharing permissions.

[Shared attach in the Web UI tour](web-ui/index.md#shared-attach){ .kk-more }

</div>

<div class="kk-feature__media" markdown>

<figure class="kk-shot" data-title="Shell" markdown>

![A Shell's terminal in the web UI with the notice "another client attached · 2 attached" in the corner](assets/screenshots/shared-attach.png){ width="1176" height="848" loading="lazy" }

</figure>

<figure class="kk-shot" data-title="Team" markdown>

![A team's page in the web UI: two roles, writer and reviewer, each with its harness and Config, and a task, writer / link-check, Scheduled at 0 6 * * * with its next and last fire times](assets/screenshots/team.png){ width="1144" height="431" loading="lazy" }

</figure>

</div>

</section>

<section class="kk-section kk-feature" markdown>

<div class="kk-feature__text" markdown>

## Majordomo

Majordomo is Kukeon's own assistant: it changes things only when you ask.

Its limits come from its instructions, not from a permission model. Its connection to kukeond can change runtime resources, authorization comes from your request, and there is no per-cell permission check: `kuke screenshot` and `kuke write` reach any attachable cell.

[Agents as operators in Vision](vision.md#agents-as-operators){ .kk-more }

</div>

<div class="kk-feature__media" markdown>

<figure class="kk-shot" data-title="Majordomo" markdown>

![The majordomo panel in the web UI, open beside a Shell's terminal: it explains that majordomo changes things only when you ask, and offers Enable majordomo with the kuke-majordomo-claude Config](assets/screenshots/majordomo.png){ width="1176" height="560" loading="lazy" }

</figure>

</div>

</section>

<section class="kk-section kk-feature" markdown>

<div class="kk-feature__text" markdown>

## Persistence

Volumes and per-Config state volumes keep data and harness logins across cell restarts and re-creation. Terminals keep running when the browser disconnects; reconnect to resume.

Terminals are recorded as asciicast: `kuke log` prints them and the web UI replays them.

[Replay in the Web UI tour](web-ui/index.md#replay){ .kk-more }

</div>

<div class="kk-feature__media" markdown>

<figure class="kk-shot" data-title="Replay" markdown>

![Replay of a Shell's session inside its cell page in the web UI: a play button, a timeline at 0:11 of 0:11, Download, Live and Close, a speed menu and Skip idle](assets/screenshots/replay.png){ width="1144" height="560" loading="lazy" }

</figure>

</div>

</section>

<section class="kk-section kk-native" markdown>

## Linux-native minimalism

<p class="kk-section__lead">Built on containerd and native Linux primitives, Kukeon embraces a minimalist, declarative and daemon-driven architecture that preserves the freedom, simplicity and versatility of Linux.</p>

<ul class="kk-facts" markdown>
<li markdown>**Native Linux primitives.** Realms, spaces and cells are backed by containerd namespaces, CNI networks and cgroups; inspect them with `ctr`, `ip link` and `ls /sys/fs/cgroup`.</li>
<li markdown>**No Docker or Kubernetes required.** `kukeond` is a small daemon over containerd, CNI and cgroups. `kuke` is the CLI, and `kuke serve` is the web UI.</li>
<li markdown>**Linux amd64 and arm64.** With cgroup v2, containerd and iptables.</li>
</ul>

</section>

<section class="kk-section kk-start" markdown>

## Quick start

<div class="kk-steps" role="list" markdown>

<div class="kk-step" role="listitem" markdown>

### Install

<div class="kk-cmds" markdown>

```bash
curl -fsSL https://kukeon.io/install.sh | bash
```

</div>

The installer checks the [prerequisites](install/prerequisites.md) and ends by printing the web UI's address and login. For the stable channel or a manual install, see [Install on Linux](install/install-linux.md).

</div>

<div class="kk-step" role="listitem" markdown>

### Open the web UI

Open `http://localhost:5129` and sign in. On a remote host, run `ssh -L 5129:localhost:5129 <host>` first. To print the login again:

<div class="kk-cmds" markdown>

```bash
kuke get secret web-ui-admin --realm kuke-system -o yaml
```

</div>

</div>

<div class="kk-step" role="listitem" markdown>

### Launch a terminal or an agent

For a terminal, choose **New** → **Shell**. For an agent, log in to Claude or Codex in **Get started**, then choose **New agent** there, or **New** → **Standalone agent**.

<div class="kk-cmds" markdown>

```bash
kuke run --image docker.io/library/debian:stable-slim
```

```bash
kuke create agent --harness claude -a
```

</div>

</div>

</div>

[Read the docs](getting-started.md){ .kk-btn .kk-btn--primary }

</section>

<section class="kk-status" markdown>

<p markdown>**Pre-v1.** Manifests, CLI commands and daemon behavior can still change between minor releases. [![Current release](https://img.shields.io/github/v/release/eminwux/kukeon){ width="102" height="20" loading="lazy" }](https://github.com/eminwux/kukeon/releases) [What ships today](vision.md#what-ships-today)</p>

</section>

<footer class="kk-footer" markdown>

<div class="kk-footer__col" markdown>
<p class="kk-footer__title">Docs</p>

- [Getting Started](getting-started.md)
- [Web UI tour](web-ui/index.md)
- [Concepts](concepts/overview.md)
- [CLI reference](cli/commands.md)

</div>

<div class="kk-footer__col" markdown>
<p class="kk-footer__title">Project</p>

- [GitHub](https://github.com/eminwux/kukeon)
- [Releases](https://github.com/eminwux/kukeon/releases)
- [Discord](https://discord.gg/MHrq9wZqj3)
- [License: Apache 2.0](https://github.com/eminwux/kukeon/blob/main/LICENSE)

</div>

<p class="kk-footer__note">© 2025 Emiliano Spinella (eminwux)</p>

</footer>
