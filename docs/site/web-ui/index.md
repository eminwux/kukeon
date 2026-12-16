---
description: "Tour of the Kukeon web UI: terminals and AI agents side by side on the Workbench, New agent and New Shell, majordomo, Configs, teams, replay and shared attach."
---

# Web UI tour

The web UI is Kukeon in a browser: your terminals and your agents side by side, and the screens that create and manage them. `kuke serve` serves it on `http://localhost:5129`; the installer sets it up as `kuke-serve.service` on systemd hosts. This tour shows each screen in the order you meet it, with the `kuke` command that does the same thing. For what people use it for, see [run multiple terminals side by side](../use-cases/multiple-terminals.md) and [run several AI coding agents in parallel](../use-cases/parallel-ai-agents.md).

The pictures of the cell terminals, New agent, Replay and Shared attach are real sessions on a kukeon host; the others, the Workbench among them, are drawn from demo data.

The web UI and the `kuke` CLI are two front ends to the same daemon, `kukeond`, so anything you start in one shows up in the other. Each CLI command below assumes you are in the `kukeon` group; otherwise prefix it with `sudo` (see [Running without sudo](../install/prerequisites.md#root-privileges)).

## Sign in

[![The Sign in card: the user is root, the password field is empty, and below it the command that prints the password on the host](../assets/screenshots/sign-in.png){ width="444" height="447" }](../assets/screenshots/sign-in.png)

Sign in as `root` with the password the installer printed. The card shows the command that prints the password again on the host. The web UI has one admin login: there are no per-user accounts, roles or isolation.

**CLI:** `kuke get secret web-ui-admin --realm kuke-system -o yaml` prints the login.

### Access from another machine

The web UI listens on localhost by default. To access it from another machine, run this command on that machine and keep the SSH connection open. Replace `user@host` with your SSH destination.

```bash
ssh -L 5129:localhost:5129 user@host
```

Open `http://localhost:5129` in your local browser.

## Get started

[![The Get started card on the Workbench: Initialize is done, Log in to Claude or Codex is open with a Log in button and a Use a token link for each harness, and Set up Git, Enable majordomo and Launch your first agent follow](../assets/screenshots/get-started.png){ width="1144" height="467" loading="lazy" }](../assets/screenshots/get-started.png)

On a new host the **Workbench** opens with **Get started**, a checklist that takes you to a running agent: **Initialize**, **Log in to Claude or Codex**, **Set up Git and GitHub** (recommended), **Enable majordomo** (optional) and **Launch your first agent**. Only the next step is open, and each turns to **Done** by itself. **Dismiss** hides the card. To show it again, choose **Get started** from the user menu at the top right.

**CLI:** see [Launch your first agent](../guides/first-agent.md).

## Workbench

[![The Kukeon web UI on the Workbench, shown with demo data. A sidebar lists six cells: three agents and three Shells. Above the grid, a strip reads Memory 3.4 GiB of 32 GiB and CPU 1.2 of 8. Six tiles each show the last lines of a cell's terminal with its CPU and memory, and the side panel holds the debian-1 Shell's terminal.](../assets/screenshots/console.png){ width="1600" height="1000" loading="lazy" }](../assets/screenshots/console.png){ .kk-only-wide }
![The Workbench in a phone-width browser, shown with demo data: a menu button, the Workbench and Manage switch and New in the top bar, the memory and CPU strip, and the tiles of a Claude agent and a Codex agent, one above the other.](../assets/screenshots/console-narrow.png){ .kk-only-narrow width="390" height="844" loading="lazy" }

The **Workbench** shows the terminals of your cells side by side: agents grouped by team, then **Other cells**, such as your Shells. The sidebar lists the same cells, and **Search grid** filters them by name or scope. **New**, at the top right, starts something. **Show in side panel** on a tile keeps that cell's terminal open beside the grid. **Manage** switches to the lists of everything kukeond stores.

**CLI:** `kuke get cells` lists the cells.

## Cell terminal

[![A Debian Shell's terminal: the kernel version, the OS release, the bash and apt versions and a listing of /usr/bin](../assets/screenshots/cell-terminal-shell.png){ width="1144" height="852" loading="lazy" }](../assets/screenshots/cell-terminal-shell.png)

[![A Kali Shell's terminal: the same kernel as the Debian Shell, Kali's OS release, and its bash and apt versions](../assets/screenshots/cell-terminal-kali.png){ width="1144" height="852" loading="lazy" }](../assets/screenshots/cell-terminal-kali.png)

[![A Claude Code agent's terminal: it shows the test script it wrote for a word-count script and the test's output, PASS, above its input box](../assets/screenshots/cell-terminal-claude.png){ width="1144" height="852" loading="lazy" }](../assets/screenshots/cell-terminal-claude.png)

[![A Codex agent's terminal: it shows the unit test it wrote for a Celsius converter and the test's output, OK, above its input box and status line](../assets/screenshots/cell-terminal-codex.png){ width="1144" height="852" loading="lazy" }](../assets/screenshots/cell-terminal-codex.png)

Open a cell and its terminal fills the page, the same for a Shell and for an agent. The terminal lives in the cell, not in the browser: close the tab and it keeps running, and opening the cell again resumes it. The toolbar holds **Ask majordomo**, the cell's lifecycle actions and **More actions**.

**CLI:** [`kuke attach <cell>`](../cli/kuke-attach.md) attaches to the same terminal, and `^]^]` detaches.

## New

[![New: three choices, Standalone agent, Team agent and Shell, each with a line on what it creates](../assets/screenshots/new.png){ width="1144" height="336" loading="lazy" }](../assets/screenshots/new.png)

**New** offers three things to start: a **Standalone agent**, a **Team agent** in a role of one of your teams, and a **Shell**.

[![New agent at its Harness step: Claude is selected and Codex is the other choice, both marked Template ready; Sources and Name come next](../assets/screenshots/new-agent.png){ width="1144" height="351" loading="lazy" }](../assets/screenshots/new-agent.png)

A **Standalone agent** takes three steps, **Harness**, **Sources** and **Name**, and copies the harness's agent template into a Config of its own. Its terminal opens when the cell has started. A harness with no login offers to log in first.

**CLI:** `kuke create agent --harness claude -a` (or `--harness codex`); see [Your first agent](../guides/first-agent.md). A **Team agent** is `kuke run <config>` with the role's Config.

[![New Shell at its Image step: Debian (slim) is picked; Command, Sources and Name come next](../assets/screenshots/new-shell.png){ width="1144" height="349" loading="lazy" }](../assets/screenshots/new-shell.png)

A **Shell** is a plain interactive cell from any image: pick the **Image**, an optional **Command**, the **Sources** to clone and a **Name**. It needs no login. See [The shell harness](../concepts/team.md#the-shell-harness).

**CLI:** the nearest command is `kuke run --image docker.io/library/debian:stable-slim`, which runs a one-container cell without a Config of its own.

## Manage

[![Manage in the Kukeon web UI, shown with demo data. The sidebar lists Overview, Realms, Spaces, Stacks, Cells, Blueprints, Configs, Volumes, Secrets, Identities, Teams, Majordomo, Sources, Images and Daemon. The Overview reports all six cells Ready, one realm, one space and one stack, and no health report yet.](../assets/screenshots/manage.png){ width="1440" height="585" loading="lazy" }](../assets/screenshots/manage.png)

**Manage**, in the top bar, replaces the cell list with one list of pages, from **Overview** to **Daemon**: everything kukeond stores. The **Overview** leads with the cells that need attention, then the counts.

**CLI:** `kuke get realms`, `kuke get cells` and the other `kuke get` commands list the same things.

## Majordomo

[![The Majordomo page in Manage: a Configs table lists kuke-majordomo-claude and kuke-majordomo-codex with their harnesses, claude and codex, each Not enabled with an Enable button, and a link to Daemon › Health for the health sweeps](../assets/screenshots/majordomo.png){ width="1144" height="341" loading="lazy" }](../assets/screenshots/majordomo.png)

Majordomo is Kukeon's own assistant. It is enabled from **Manage › Majordomo**, which lists its harness Configs: **Enable** creates and starts a cell from one, and the cell opens in the **Side panel** beside the page you are on. The side panel holds any cell: **Show in side panel** on a cell's toolbar or its Workbench tile adds it, and pressing it again removes it. **Ask majordomo** on a cell or a Config pastes a question about it into a majordomo cell in the side panel without sending it. In the web UI's words, it changes things only when you ask.

Its limits come from its instructions, not from a permission model. Its connection to kukeond can change runtime resources, and which target and operation are authorized comes from your request. `kuke screenshot` and `kuke write` reach any attachable cell with no per-cell check; majordomo shows the exact `kuke write` command and runs it only after you approve it. See [Agents as operators](../vision.md#agents-as-operators).

**CLI:** `kuke run --from-config kuke-majordomo-claude` (or `kuke-majordomo-codex`).

## Configs and schedules

[![The Configs list under Manage: nine Configs with their scope, and one of them, docs-writer-claude-link-check, runs on the schedule 0 6 * * * with its next fire time](../assets/screenshots/configs.png){ width="1144" height="482" loading="lazy" }](../assets/screenshots/configs.png)

A Config is an environment as code: a Blueprint filled in with values, the sources to clone and the secrets to bind. **Configs**, under **Manage**, lists them; a Config with a cron schedule shows it with its **Next fire**, and kukeond starts a fresh cell from it at each fire time.

[![A Config's page showing its API document: the CellConfig's labels, its blueprint, its values and its cron schedule, and the schedule's status](../assets/screenshots/config-document.png){ width="1144" height="774" loading="lazy" }](../assets/screenshots/config-document.png)

A Config's page shows its overview, and **View document** shows the stored document itself. **Ask majordomo** asks about it.

**CLI:** `kuke get configs`, and `kuke apply -f <file>` for a YAML Config. See [`kind: CellConfig`](../manifests/config.md) and its [`spec.schedule`](../manifests/config.md#specschedule-object-optional).

## Teams

[![A team's page: two roles, writer and reviewer, each with its harness and Config, and a task, writer / link-check, Scheduled at 0 6 * * * with its next and last fire times](../assets/screenshots/team.png){ width="1144" height="431" loading="lazy" }](../assets/screenshots/team.png)

A team organizes agent roles and their tasks. **Teams**, under **Manage**, lists them; a team's page shows its **Roles**, with the harness and Config of each, and its **Tasks**, with their state and schedule. Nothing starts until you launch it.

**CLI:** `kuke get team <name>`, and [`kuke team`](../cli/kuke-team.md) to apply or export one. See [Teams](../concepts/team.md).

## Replay

[![Replay of the Claude Code agent's session inside its cell page: a play button, a timeline at 3:22 of 3:37 with three runs marked, Download, Live and Close, a speed menu and Skip idle](../assets/screenshots/replay.png){ width="1144" height="852" loading="lazy" }](../assets/screenshots/replay.png)

Terminals are recorded. **Replay**, in a cell's terminal tools, plays the recording back with a timeline, a speed menu and **Skip idle**; **Download** saves it as an asciicast file and **Live** goes back to the terminal.

**CLI:** [`kuke log <cell>`](../cli/kuke-log.md) prints the recorded output.

## Shared attach

[![The Debian Shell's terminal with the notice "another client attached · 2 attached" in the corner](../assets/screenshots/shared-attach.png){ width="1160" height="852" loading="lazy" }](../assets/screenshots/shared-attach.png)

Several clients, people or agents, can attach to the same terminal at once, and each is told when another attaches or detaches. Agents and scripts can also read a terminal's screen and type into it. There is no formal hand-over or lock between them, and no per-cell permission: anyone signed in, or in the `kukeon` group, can attach to any cell.

**CLI:** `kuke attach <cell>` from a second terminal; [`kuke screenshot`](../cli/kuke-screenshot.md) reads the screen and [`kuke write`](../cli/kuke-write.md) types into it.
