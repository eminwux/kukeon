---
description: "Get started with Kukeon on Linux: install it with one command, open the web UI on localhost:5129, launch a Claude Code or Codex agent and open a Shell terminal."
---

# Getting Started

This guide takes a Linux host from nothing to a running terminal and a running agent: install Kukeon, open the web UI, follow its **Get started** checklist to your first agent, and open a Shell. Each step shows what to do in the web UI, with the `kuke` command that does the same thing beside it in a **CLI** tab. The [Web UI tour](web-ui/index.md) shows every screen. The last section runs a plain cell from a manifest, without the web UI or a team.

## 1. Check prerequisites

Kukeon needs:

- Linux with cgroups v2
- [containerd](https://containerd.io/) running at `/run/containerd/containerd.sock`
- `git`, for the step that stores the `kuke` team (the installer goes on without it and tells you how to finish later)

See [Installation → Prerequisites](install/prerequisites.md) for the full check (including `kuke doctor cgroups` to verify controller delegation) and quick install commands for each dependency.

## 2. Install

```bash
curl -fsSL https://kukeon.io/install.sh | bash
```

The installer checks the prerequisites, downloads and verifies the binaries, and installs them to `/usr/local/bin`. It then:

1. runs `sudo kuke init`, which provisions the two default realms and starts the `kukeond` daemon;
2. runs `sudo kuke team init`, which stores the `kuke` team (majordomo) and the `default` team (the agent templates);
3. installs `kukeond.service`, so the daemon comes back after a reboot;
4. installs `kuke-serve.service`, which serves the web UI on `http://localhost:5129`.

It ends with the web UI's address and login:

```text
✓ kukeon <version> (edge) installed and initialized

Open the web UI:
  http://localhost:5129
  user:     root
  password: <a 32-character token>
  read it again: kuke get secret web-ui-admin --realm kuke-system -o yaml
Then follow Get started on its first page: initialize, log in to Claude or
Codex, set up git and launch your first agent.
```

Pass `--check` to run the prerequisite checks only. [Install on Linux](install/install-linux.md) lists every step, the environment variables the installer honors, its exit codes, and the manual install path.

!!! note "When a step is skipped"

    - **No `git`, or `kuke team init` failed**: the summary has a `✗ kuke team init failed: …` line and the installer exits 3. Everything else is installed; finish with **Initialize** in the web UI (step 4) or `sudo kuke team init`.
    - **No systemd, or `KUKE_SKIP_WEB_UI=1`**: no `kuke-serve.service`. Run `kuke serve` in a terminal and leave it running.

## 3. Open the web UI

![The Sign in card: the user is root, the password field is empty, and below it the command that prints the password on the host](assets/screenshots/sign-in.png){ width="444" height="447" }

=== "Web UI"

    Open `http://localhost:5129` on the host and sign in as `root` with the password the installer printed. The web UI listens on localhost only; from another machine, forward the port first:

    ```bash
    ssh -L 5129:localhost:5129 <host>
    ```

=== "CLI"

    Print the login again:

    ```bash
    kuke get secret web-ui-admin --realm kuke-system -o yaml
    ```

    Without `kuke-serve.service`, serve the web UI yourself with `kuke serve`, and leave it running.

See [Local web server](https://github.com/eminwux/kukeon/blob/main/docs/web-server.md) for the listen address and the other `kuke serve` options.

## 4. Follow Get started

![The Get started card on the Workbench: Initialize is done, Log in to Claude or Codex is open with a Log in to kukeon button and a Use a token link for each harness, and Set up Git, Enable majordomo and Launch your first agent follow](assets/screenshots/get-started.png){ width="1144" height="467" loading="lazy" }

The first page, the **Workbench**, shows a **Get started** card until you dismiss it. It lists one row per step with its state. Only the step to do next is open, with a button that does it or takes you to where it is done; click any other row to open it. A step turns to **Done** by itself, folds to one line, and the next step opens.

Until the host is initialized, the Workbench shows the card alone: the sidebar and majordomo appear once the host is initialized, before any harness is logged in. A Shell needs no login, and a new agent offers **Log in first** while its harness has none.

<a id="5-cli-equivalents"></a>

Everything the checklist does is also a `kuke` command, in each step's **CLI** tab. Add yourself to the `kukeon` group first ([step 6](#6-daily-use-without-sudo)), or prefix each command with `sudo`. `kuke connector list` shows every connector, its identities and its login identities with their state.

### Initialize

=== "Web UI"

    **Initialize** runs `kuke team init` from the browser: the server fetches the kukeon source and stores the `kuke` and `default` teams. The installer has normally done this already. Done when the `kuke` and `default` teams are stored.

=== "CLI"

    ```bash
    sudo kuke team init
    ```

### Log in to Claude or Codex

=== "Web UI"

    **Log in to kukeon** makes the agent template's login the login of majordomo too (see [One login per harness](#one-login-per-harness)), then opens the terminal of a short-lived cell that runs the harness's own login, straight away while the cell is still starting; follow its prompts. When the login ends the cell is removed and you are back on Get started. **Use a token** opens the connector's page, where you store a subscription token or an API key instead.

    When the web UI finds a Claude or Codex login in your home on this host (`~/.claude`, `~/.codex`), it also offers **Use this host's login** beside **Log in to kukeon**, with neither chosen; see [Using this host's login](#using-this-hosts-login).

    Done when an agent template can use a login that is logged in, or a token. A login or token no template uses does not count.

=== "CLI"

    Point majordomo at the agent template's login, then log in to it:

    ```bash
    sudo kuke team init --identity claude=kukeon
    kuke connector login claude default-agent-claude-state --space default --stack default
    ```

    For Codex, use `codex` and `default-agent-codex-state`.

#### Using this host's login

If you already use Claude Code or Codex on this host, its login is in your home: `~/.claude` (a Claude subscription login) or `~/.codex` (a Codex ChatGPT login). `sudo kuke team init`, which the installer runs, looks there and prints the command that uses it; it never chooses for you. **Use this host's login** in Get started asks you to accept the access warning first. It and that command, `sudo kuke team init --identity claude=host --yes` (or `codex=host`), do the same thing:

1. links the folder as the host login identity `host-claude` (or `host-codex`), when it is not linked yet;
2. makes it the login of the default agent template (`default-agent-claude`, role `agent` of team `default`) and of majordomo (`kuke-majordomo-claude`, role `majordomo` of team `kuke`);
3. re-applies both teams.

New agents then start without another login. Agents created before keep their own login, because each agent's Config is a copy of the template; to move one, pick the host login identity for its Config (**Pick for this Config** on the Config's page). **Log in to kukeon**, or `--identity claude=kukeon`, points them back at the kukeon login; `--identity claude=standalone` gives each team its own login again.

Agents that use the host login can read and change the folder, including its history, settings and hooks, and hooks they add may run on this host as you. A partly applied choice says which team changed; run it again to finish. See [Host login identities](concepts/connectors.md#host-login-identities).

#### One login per harness

You log in once per harness, and majordomo and every New agent use that login without asking again. Get started offers it per harness, Claude, Codex or both:

**With a login already on the host.** Get started finds `~/.claude` (or `~/.codex`) and offers **Use this host's login** or **Log in to kukeon** for that harness. Whichever you pick becomes the login of both the agent template and majordomo. Using the host's login needs no login at all. Logging in to kukeon opens the harness's login in a terminal and brings you back to Get started when it is done.

**With no login on the host.** Get started offers only **Log in to kukeon**. You log in once. That login, kept in kukeon as `default-agent-<harness>-state`, is the one every New agent already shares, and majordomo uses it too: `sudo kuke team init --identity claude=kukeon` (or `codex=kukeon`) makes the same choice from the CLI.

**Adding the other harness, or the other kind of login.** Once one harness has a login, the Log in step counts as done, but its row can still be opened, and it stays open after a login while the other harness has none. Open it to set up the second harness, or to add a host or kukeon login next to the one you have, in either order.

**Enabling majordomo and creating agents.** Because majordomo shares the login you just set up, **Enable majordomo** starts it with no "Log in first, or continue" question, and a New agent starts with no second login. When a harness has both a host login and a kukeon login, enabling majordomo and creating a New agent preselect the kukeon login, and you can pick the host login instead; the login you pick is the new cell's.

**Coming back.** Every Get started action that opens another page (Log in, New Git identity, Enable majordomo) returns you to Get started, so you can keep going down the checklist.

**What sharing costs.** Majordomo and the agent template share one state folder. Each role's start installs its settings and instructions there, overwriting the other's, but neither deletes the other's `kuke-*` skills: `CLEAN_SKILLS` defaults to `false` on the shared login. A Codex login's refresh token works only once, so two cells sharing it can sign one of them out, as with this host's login. See [Sharing login volumes across roles](concepts/connectors.md#sharing-login-volumes-across-roles).

### Set up Git and GitHub

=== "Web UI"

    Recommended. Opens **New identity** on the Git connector: import the SSH key and git author of the account running the web UI, use a GitHub token for both `gh` and git, or enter an identity by hand. Done when a git identity or a GitHub token is stored.

=== "CLI"

    Import the SSH key and git author of this host:

    ```bash
    kuke connector import git --default
    ```

    Or use a GitHub token for both `gh` and git:

    ```bash
    kuke connector import github --token-stdin --git --default < token.txt
    ```

See [Git credentials](guides/git-credentials.md) for git identities.

### Enable majordomo

=== "Web UI"

    Optional. Opens **Manage › Majordomo**, where majordomo is enabled: **Enable** on a harness Config creates and starts kukeon's own assistant, whose cell opens in the side panel. Each Config's row says whether its harness is logged in; majordomo keeps a login of its own. Done when a majordomo cell exists.

=== "CLI"

    ```bash
    kuke run --from-config kuke-majordomo-claude
    ```

    Or `kuke-majordomo-codex`.

### Launch your first agent

![New agent at its Harness step: Claude is selected and Codex is the other choice, both marked Template ready; Sources and Name come next](assets/screenshots/new-agent.png){ width="1144" height="351" loading="lazy" }

=== "Web UI"

    **New agent** opens **Standalone agent**: pick Claude or Codex, keep or change the name, **Create**. Its terminal opens when the cell has started. Done when a cell of an agent exists.

=== "CLI"

    ```bash
    kuke create agent --harness claude --name "My agent" -a
    ```

    Or `--harness codex`.

An agent has no project checkout: clone one in its terminal. See [Your first agent](guides/first-agent.md) for what an agent is and how to work with it.

The recommended and optional steps never keep the card open. **Dismiss** hides it; **Get started** in the user menu (top right) shows it again.

## 5. Open a terminal

![New Shell at its Image step: Debian (slim) is picked; Command, Sources and Name come next](assets/screenshots/new-shell.png){ width="1144" height="349" loading="lazy" }

A terminal needs only the checklist's first step, **Initialize**, which the installer has normally done; it needs no login.

=== "Web UI"

    **New → Shell** creates a plain interactive cell from any image — a Debian or Alpine userland, or an image that carries your own CLI and TUI tools — runs the image's own command or one you type, clones the Sources you pick, and opens its terminal. See [The shell harness](concepts/team.md#the-shell-harness).

=== "CLI"

    The nearest command runs a one-container cell from an image, without a Config of its own, and attaches to it:

    ```bash
    kuke run --image docker.io/library/debian:stable-slim
    ```

    [`kuke attach <cell>`](cli/kuke-attach.md) attaches to any cell's terminal, including a Shell's, and `^]^]` detaches.

The terminal lives in the cell, not in the browser: close the tab and it keeps running, and opening the cell again resumes it. Several clients, people or agents, can attach at once; each is told when another attaches or detaches. Anyone signed in to the web UI, or in the `kukeon` group, can attach to any attachable cell: there are no per-user accounts.

## 6. Daily use without sudo

`kuke init` provisions a system `kukeon` group and sets the daemon socket at `/run/kukeon/kukeond.sock` to mode `0660 root:kukeon`. When the installer runs under `sudo`, it adds the invoking user to the group; otherwise add yourself:

```bash
sudo usermod -aG kukeon $USER
# Log out and back in (or run `newgrp kukeon`) so the group takes effect.
```

The rest of this guide assumes you have done that. If you skip this step, prepend `sudo` to every `kuke` command below. Operations that bypass the daemon still need root: `kuke init`, `kuke daemon reset`, `kuke image load` (in-process by design — image commands run in-process regardless of flags), `kuke doctor cgroups --probe`, and any command that runs in-process (`kuke get <kind> --no-daemon`, `kuke purge ... --no-daemon`, or any command with `KUKEON_NO_DAEMON=true` / an explicit `--run-path`).

## Advanced: a cell from a manifest

Agents are cells that a team's Configs describe. A cell can also be written by hand; this section runs one without the web UI or a team.

<a id="3-bootstrap-the-runtime"></a>

### What `kuke init` created

`kuke init` provisions the two default realms (`default` for user workloads, `kuke-system` for the `kukeond` daemon cell), sets up CNI dirs, pulls the `kukeond` image into the `kuke-system` realm's containerd namespace, and starts the daemon. If you installed [by hand](install/install-linux.md#manual-install-fallback), run it yourself with `sudo kuke init`. A fresh bootstrap ends with:

```text
  System hierarchy:
    - realm "kuke-system": created
    - cell "kukeond": created (image ghcr.io/eminwux/kukeon:<version>)
    - cell cgroup: created
    - cell root container: created
    - cell containers: started
kukeond is ready (unix:///run/kukeon/kukeond.sock)
```

`init` is idempotent: items that already exist are reported as `already existed`, and on a healthy host its header reads `Kukeon runtime already initialized`. [`kuke status`](cli/kuke-status.md) confirms the daemon is healthy and both realms are Ready.

```bash
$ kuke get realms
NAME         STATE  AGE
default      Ready  <age>
kuke-system  Ready  <age>
```

`default` is your user-workload realm — `kuke create`, `kuke apply`, etc. land here when no `--realm` flag is given. `kuke-system` is reserved for Kukeon itself; the `kukeond` daemon runs as a cell inside `kuke-system / kukeon / kukeon / kukeond` (realm / space / stack / cell).

```bash
$ kuke get spaces --realm kuke-system
NAME    REALM        STATE  AGE
kukeon  kuke-system  Ready  <age>

$ kuke get stacks --realm kuke-system --space kukeon
NAME    REALM        SPACE   STATE  AGE
kukeon  kuke-system  kukeon  Ready  <age>
```

Add `-o wide` for per-kind extra columns (e.g. realm gains `NAMESPACE`), or `-o yaml` / `-o json` for full resource details (including `cgroupPath`).

### Run a hello-world cell

A minimal example that brings up a single container serving a static HTML page with busybox httpd ships in the repo at [`docs/examples/hello-world.yaml`](https://github.com/eminwux/kukeon/blob/main/docs/examples/hello-world.yaml):

```yaml
apiVersion: v1beta1
kind: Cell
metadata:
  name: hello-world
spec:
  id: hello-world
  realmId: default
  spaceId: default
  stackId: default
  containers:
    - id: web
      image: docker.io/library/busybox:latest
      command: /bin/sh
      args:
        - -c
        - |
          mkdir -p /www && \
          cat > /www/index.html <<'HTML'
          <!doctype html>
          <html>
            <head><meta charset="utf-8"><title>kukeon hello-world</title></head>
            <body style="font-family: sans-serif">
              <h1>Hello, world from kukeon!</h1>
            </body>
          </html>
          HTML
          exec busybox httpd -f -v -p 8080 -h /www
```

Apply it:

```bash
sudo kuke apply -f docs/examples/hello-world.yaml
```

Confirm the cell is ready, find its IP on the `default_default` space network's bridge, and curl it:

```bash
kuke get cells --realm default --space default --stack default

ROOT_PID=$(sudo ctr -n default.kukeon.io task ls | awk '/hello-world_root/ {print $2}')
CELL_IP=$(sudo nsenter -t "${ROOT_PID}" -n ip -4 -o addr show eth0 | awk '{print $4}' | cut -d/ -f1)
curl http://${CELL_IP}:8080/
```

Tear it down with:

```bash
sudo kuke delete cell hello-world \
    --realm default --space default --stack default --cascade
```

The cell also shows in the web UI's Workbench while it runs.

## Shell autocomplete

```bash
cat >> ~/.bashrc <<EOF
source <(kuke autocomplete bash)
EOF
```

`kuke autocomplete zsh` and `kuke autocomplete fish` are also supported.

## Where to go next

- Run several agents at once: [Run several AI coding agents in parallel](use-cases/parallel-ai-agents.md)
- Work with many terminals: [Run multiple terminals side by side in the browser](use-cases/multiple-terminals.md), [Keep terminals running after you close the browser or SSH](use-cases/persistent-terminals.md)
- Work with others: [Share a terminal with an AI agent or a teammate](use-cases/share-a-terminal.md)
- Compare: [Kukeon vs tmux, screen, Zellij, VS Code dev containers and Docker](use-cases/kukeon-vs-tmux-screen-zellij-dev-containers.md)
- Work with agents: [Your first agent](guides/first-agent.md)
- Understand what you just created: [Concepts → Overview](concepts/overview.md)
- Teams, roles and harnesses: [Concepts → Team](concepts/team.md)
- Dig into the resource model: [Manifest Reference](manifests/overview.md)
- Learn the CLI: [CLI Reference → Commands](cli/commands.md)
- Iterate on Kukeon from source: [Guides → Local development](guides/local-dev.md)
