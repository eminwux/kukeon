---
template: home.html
title: "Kukeon: run terminals and AI coding agents side by side in your browser"
description: Kukeon runs multiple terminals and AI coding agents side by side in your browser, each in its own isolated container, that keep running when you close the tab.
hide:
  - navigation
  - toc
---

<section class="kk-hero" markdown>

# Kukeon — The workbench for terminal lovers. Built for humans and agents.

<div class="kk-billboard" data-face="yellow" role="region" aria-roledescription="carousel" aria-label="Kukeon billboards">
<div class="kk-billboard__lamps" aria-hidden="true"><span></span><span></span><span></span></div>
<div class="kk-billboard__face">
<div class="kk-billboard__brand">
<p class="kk-billboard__lockup"><svg class="kk-billboard__mark" viewBox="0 0 24 24" width="34" height="34" aria-hidden="true"><rect width="24" height="24" rx="5.5"></rect><g transform="translate(2.4 2.4) scale(.8)" fill="none" stroke-width="2.4" stroke-linecap="round"><path d="M3 4.5h18M5 8.5h14M7.5 12.5h9.5M9 16.5h6M10.5 20.5h3"></path></g></svg><span>kukeon</span></p>
<p class="kk-billboard__tagline">Unleash the terminal.</p>
</div>
<ol class="kk-billboard__ads">
<li class="kk-ad kk-ad--headline" data-face="yellow"><p class="kk-ad__claim"><span>Kukeon —</span> <span>The workbench for terminal lovers.</span></p><p class="kk-ad__support">Built for humans and agents.</p></li>
<li class="kk-ad" data-face="violet"><p class="kk-ad__claim">Smart terminals.</p><p class="kk-ad__support">Each with its own image, shell and tools.</p></li>
<li class="kk-ad" data-face="vermilion"><p class="kk-ad__claim">Agents are first-class.</p><p class="kk-ad__support">Claude Code, Codex and OpenCode, each in a cell of its own.</p></li>
<li class="kk-ad" data-face="teal"><p class="kk-ad__claim">Terminal as Code.</p><p class="kk-ad__support">Environments in YAML, applied with kuke apply -f.</p></li>
<li class="kk-ad" data-face="sky"><p class="kk-ad__claim">Close the browser.</p><p class="kk-ad__support">It keeps running.</p></li>
<li class="kk-ad" data-face="pink"><p class="kk-ad__claim">Share a terminal.</p><p class="kk-ad__support">People and agents attach to the same cell at once.</p></li>
<li class="kk-ad" data-face="white"><p class="kk-ad__claim">Put it on a schedule.</p><p class="kk-ad__support">A Config with a cron schedule starts a fresh cell each time.</p></li>
<li class="kk-ad" data-face="lavender"><p class="kk-ad__claim">Linux-native.</p><p class="kk-ad__support">containerd and cgroups. No Docker or Kubernetes required.</p></li>
</ol>
<div class="kk-billboard__install">
<div class="kk-billboard__screen">
<code class="kk-install__cmd"><span>curl</span> <span>-fsSL</span> <span>https://kukeon.io/install.sh</span> <span>|</span> <span>bash</span></code>
<div class="kk-billboard__term" aria-hidden="true"></div>
</div>
<button class="kk-install__copy" type="button" data-clipboard-text="curl -fsSL https://kukeon.io/install.sh | bash" aria-label="Copy install command" title="Copy install command"></button>
</div>
</div>
<p class="kk-billboard__plate"><a href="https://eminwux.com" rel="author">built by <span>@eminwux</span></a></p>
<div class="kk-billboard__catwalk" aria-hidden="true"></div>
<div class="kk-billboard__posts" aria-hidden="true"></div>
<div class="kk-billboard__controls" hidden>
<button class="kk-billboard__ctl" type="button" data-kk-do="prev" aria-label="Previous billboard"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M15 18l-6-6 6-6"></path></svg></button>
<button class="kk-billboard__ctl" type="button" data-kk-do="toggle" aria-label="Pause billboards"><svg class="kk-billboard__pause" viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" aria-hidden="true"><path d="M8 5v14M16 5v14"></path></svg><svg class="kk-billboard__play" viewBox="0 0 24 24" width="16" height="16" fill="currentColor" aria-hidden="true"><path d="M7 4.5v15l12.5-7.5z"></path></svg></button>
<span class="kk-billboard__dots"></span>
<button class="kk-billboard__ctl" type="button" data-kk-do="next" aria-label="Next billboard"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M9 18l6-6-6-6"></path></svg></button>
</div>
</div>

<p class="kk-lead">Kukeon is an open-source, terminal-native and agent-native Linux workbench that brings the power of the shell and artificial intelligence together into a unified working environment.</p>

<div class="kk-actions" markdown>

[Read the docs](getting-started.md){ .kk-btn .kk-btn--primary }
[View on GitHub](https://github.com/eminwux/kukeon){ .kk-btn .kk-btn--secondary }

</div>

<p class="kk-platform">Linux amd64 and arm64 · cgroup v2 · containerd</p>

<figure class="kk-shot kk-shot--hero" markdown>

![The Kukeon Workbench in the web UI: four cells side by side, a Claude Code agent and a Codex agent above a Debian and a Kali Shell, each tile showing the last lines of its terminal](assets/screenshots/workbench.png){ width="688" height="666" }

</figure>

</section>

<section class="kk-section kk-what" markdown>

<p class="kk-label">Overview</p>

## What is Kukeon?

<p class="kk-section__lead">Kukeon runs multiple terminals and AI coding agents side by side in your browser, each in its own isolated container, that keep running when you close the tab. It is open source (Apache 2.0) and runs on Linux.</p>

<p class="kk-section__lead">Each terminal is a cell, a container with its own image, shell and tools. Claude Code, Codex and OpenCode agents run in cells of their own, next to your Shells. People and agents can attach to the same terminal, and environments are YAML you apply with <code>kuke apply -f</code>. Kukeon is pre-v1, Linux only (amd64 and arm64, with cgroup v2, containerd and iptables), and has one admin login with no per-user accounts.</p>

<ul class="kk-facts" markdown>
<li markdown>**[Run multiple terminals side by side in the browser](use-cases/multiple-terminals.md)** The Workbench tiles every terminal, each from its own image.</li>
<li markdown>**[Run several AI coding agents in parallel](use-cases/parallel-ai-agents.md)** Claude Code and Codex, each in its own cell with its own checkout.</li>
<li markdown>**[Keep terminals running after you close the browser or SSH](use-cases/persistent-terminals.md)** Reattach from the web UI or with `kuke attach`.</li>
<li markdown>**[Share a terminal with an AI agent or a teammate](use-cases/share-a-terminal.md)** Attach together; agents read the screen and type.</li>
<li markdown>**[One isolated terminal per project](use-cases/isolated-terminal-per-project.md)** Its own image, tools and checkout, defined as code.</li>
<li markdown>**[Kukeon vs tmux, screen, Zellij, dev containers and Docker](use-cases/kukeon-vs-tmux-screen-zellij-dev-containers.md)** What each does, and when to use which.</li>
</ul>

</section>

<section class="kk-section kk-pair" markdown>

<p class="kk-label">Cell terminal</p>

## Terminals and agents, side by side

<p class="kk-section__lead">Organize your terminals, define your environments as code, collaborate with others, work alongside AI agents such as Claude Code and Codex, and transform repetitive tasks into automations.</p>

<div class="kk-pair__grid" markdown>

<figure class="kk-shot" markdown>

![A Debian Shell's terminal in the web UI: the kernel version, the OS release, the bash and apt versions and a listing of /usr/bin](assets/screenshots/cell-terminal-shell.png){ width="1144" height="852" loading="lazy" }

<figcaption markdown>**A terminal.** Each one is a cell with its own image, shell and tools. Close the browser and it keeps running.</figcaption>

</figure>

<figure class="kk-shot" markdown>

![A Claude Code agent's terminal in the web UI: it shows the test script it wrote for a word-count script and the test's output, PASS, above its input box](assets/screenshots/cell-terminal-claude.png){ width="1144" height="852" loading="lazy" }

<figcaption markdown>**An agent.** Claude Code, Codex and OpenCode, each in a cell of its own, beside your terminals.</figcaption>

</figure>

<figure class="kk-shot" markdown>

![A Codex agent's terminal in the web UI: it shows the unit test it wrote for a Celsius converter and the test's output, OK, above its input box and status line](assets/screenshots/cell-terminal-codex.png){ width="1144" height="852" loading="lazy" }

<figcaption markdown>**Another agent.** Codex, in its own cell, at work on its own task.</figcaption>

</figure>

</div>

</section>

<section class="kk-section kk-feature" markdown>

<div class="kk-feature__text" markdown>

<p class="kk-label">Configs</p>

## Environments as code and schedules

Blueprints and Configs are YAML, applied with `kuke apply -f` or edited in the web UI. A harness mode picks an interactive session or an unattended one-prompt run.

A Config can carry a cron `spec.schedule`; kukeond starts a fresh cell from it at each fire time.

[Configs and schedules in the Web UI tour](web-ui/index.md#configs-and-schedules){ .kk-more }

</div>

<div class="kk-feature__media" markdown>

<figure class="kk-shot" markdown>

![A Config's page in the web UI showing its API document: the CellConfig's labels, its blueprint, its values and its cron schedule, and the schedule's status](assets/screenshots/config-document.png){ width="1144" height="774" loading="lazy" }

</figure>

<figure class="kk-shot" markdown>

![The Configs list under Manage: nine Configs with their scope, and one of them, docs-writer-claude-link-check, runs on the schedule 0 6 * * * with its next fire time](assets/screenshots/configs.png){ width="1144" height="482" loading="lazy" }

</figure>

</div>

</section>

<section class="kk-section kk-feature" markdown>

<div class="kk-feature__text" markdown>

<p class="kk-label">Teams</p>

## Collaboration

Several clients, people or agents, can attach to the same cell terminal at once and are told when others attach or detach. Agents and scripts can read a terminal's screen and type into it. There is no formal hand-over or lock.

Teams organize agent roles and tasks. Everyone shares one host: the web UI has one admin user and password, and there are no separate accounts or sharing permissions.

[Shared attach in the Web UI tour](web-ui/index.md#shared-attach){ .kk-more }

</div>

<div class="kk-feature__media" markdown>

<figure class="kk-shot" markdown>

![The Debian Shell's terminal in the web UI with the notice "another client attached · 2 attached" in the corner](assets/screenshots/shared-attach.png){ width="1160" height="852" loading="lazy" }

</figure>

<figure class="kk-shot" markdown>

![A team's page in the web UI: two roles, writer and reviewer, each with its harness and Config, and a task, writer / link-check, Scheduled at 0 6 * * * with its next and last fire times](assets/screenshots/team.png){ width="1144" height="431" loading="lazy" }

</figure>

</div>

</section>

<section class="kk-section kk-feature" markdown>

<div class="kk-feature__text" markdown>

<p class="kk-label">Majordomo</p>

## Majordomo

Majordomo is Kukeon's own assistant: it changes things only when you ask.

Its limits come from its instructions, not from a permission model. Its connection to kukeond can change runtime resources, authorization comes from your request, and there is no per-cell permission check: `kuke screenshot` and `kuke write` reach any attachable cell.

[Agents as operators in Vision](vision.md#agents-as-operators){ .kk-more }

</div>

<div class="kk-feature__media" markdown>

<figure class="kk-shot" markdown>

![The majordomo panel in the web UI, open beside a Shell's terminal: it explains that majordomo changes things only when you ask, and offers Enable majordomo with the kuke-majordomo-claude Config](assets/screenshots/majordomo.png){ width="1176" height="900" loading="lazy" }

</figure>

</div>

</section>

<section class="kk-section kk-feature" markdown>

<div class="kk-feature__text" markdown>

<p class="kk-label">Replay</p>

## Persistence

Volumes and per-Config state volumes keep data and harness logins across cell restarts and re-creation. Terminals keep running when the browser disconnects; reconnect to resume.

Terminals are recorded as asciicast: `kuke log` prints them and the web UI replays them.

[Replay in the Web UI tour](web-ui/index.md#replay){ .kk-more }

</div>

<div class="kk-feature__media" markdown>

<figure class="kk-shot" markdown>

![Replay of the Claude Code agent's session inside its cell page in the web UI: a play button, a timeline at 3:22 of 3:37 with three runs marked, Download, Live and Close, a speed menu and Skip idle](assets/screenshots/replay.png){ width="1144" height="852" loading="lazy" }

</figure>

</div>

</section>

<section class="kk-section kk-native" markdown>

<p class="kk-label">Linux</p>

## Linux-native minimalism

<p class="kk-section__lead">Built on containerd and native Linux primitives, Kukeon embraces a minimalist, declarative and daemon-driven architecture that preserves the freedom, simplicity and versatility of Linux.</p>

<ul class="kk-facts" markdown>
<li markdown>**Native Linux primitives.** Realms, spaces and cells are backed by containerd namespaces, CNI networks and cgroups; inspect them with `ctr`, `ip link` and `ls /sys/fs/cgroup`.</li>
<li markdown>**No Docker or Kubernetes required.** `kukeond` is a small daemon over containerd, CNI and cgroups. `kuke` is the CLI, and `kuke serve` is the web UI.</li>
<li markdown>**Linux amd64 and arm64.** With cgroup v2, containerd and iptables.</li>
</ul>

<figure class="kk-shot kk-native__shot" markdown>

![A Kali Shell's terminal in the web UI: the same kernel as the Debian Shell, Kali's OS release, and its bash and apt versions](assets/screenshots/cell-terminal-kali.png){ width="1144" height="852" loading="lazy" }

<figcaption markdown>**Any image.** A Kali Shell beside the Debian one, on the same host and the same kernel.</figcaption>

</figure>

</section>

<section class="kk-section kk-start" markdown>

<p class="kk-label">Install</p>

## Quick start

<div class="kk-steps" role="list" markdown>

<div class="kk-step" role="listitem" markdown>

### Install

The installer checks the [prerequisites](install/prerequisites.md) and ends by printing the web UI's address and login. For the stable channel or a manual install, see [Install on Linux](install/install-linux.md).

<div class="kk-cmds" markdown>

```bash
curl -fsSL https://kukeon.io/install.sh | bash
```

</div>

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

<div class="kk-actions" markdown>

[Read the docs](getting-started.md){ .kk-btn .kk-btn--primary }

</div>

</section>

<section class="kk-status" markdown>

<p markdown>**Pre-v1.** Manifests, CLI commands and daemon behavior can still change between minor releases. [![Current release](https://img.shields.io/github/v/release/eminwux/kukeon){ width="102" height="20" loading="lazy" }](https://github.com/eminwux/kukeon/releases) [What ships today](vision.md#what-ships-today)</p>

</section>
