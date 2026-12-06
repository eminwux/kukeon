---
title: One isolated terminal per project, each with its own tools
description: How to give each project its own isolated terminal with its own image, tools and checkout in Kukeon, defined as code in YAML and applied with kuke apply -f.
faq: true
---

# How do I give each project its own isolated terminal and tools?

Give each project a [Kukeon](../index.md) cell: a container with its own image, shell, tools and checkout of the project, opened as a terminal in your browser or with `kuke attach`. A Debian terminal for one project and a Kali or Terraform one for another run side by side on the same host, and the environment can be written as YAML and applied with `kuke apply -f`.

![A Kali Shell's terminal in the web UI: the same kernel as the Debian Shell, Kali's OS release, and its bash and apt versions](../assets/screenshots/cell-terminal-kali.png){ width="1144" height="852" loading="lazy" }

## Quick: one terminal per image

In the web UI, **New → Shell** asks for an **Image**, an optional **Command**, the **Sources** to clone and a **Name**, then opens the terminal. Pick an image that carries the project's tools, and its stored Source as the checkout.

From the CLI, store the project's repository as a Source, and start a one-container cell from an image:

```bash
kuke create source myapp --url github.com/<owner>/<repo>
kuke run --image docker.io/library/golang:latest --name myapp-go
```

`kuke run --image` does not clone Sources; clone in the terminal, or use **New → Shell**, which does.

![New Shell at its Image step: Debian (slim) is picked; Command, Sources and Name come next](../assets/screenshots/new-shell.png){ width="1144" height="852" loading="lazy" }

## Defined as code

For an environment you keep, write the cell as YAML. A [Cell manifest](../manifests/cell.md) names its containers, images, volumes and the repositories an attachable container clones before it starts; [`kuke run -f`](../cli/kuke-run.md) creates it or attaches to it, and `kuke apply -f` applies changes:

```bash
kuke run -f myapp.yaml
kuke apply -f myapp.yaml
```

To stamp out many environments from one template, a [CellBlueprint](../manifests/blueprint.md) is the template and a [CellConfig](../manifests/config.md) fills in its values, sources and secrets. Both are YAML, applied with `kuke apply -f` or edited in the web UI. The [Dev containers without the flag-soup](../blog/posts/kuke-run-as-a-docker-compatible-workflow-for-dev-containers.md) post walks through a workspace cell from `kuke run -f`.

## How isolated is it?

- **Filesystem and tools:** each cell runs its own image, so its userland, packages and tools are its own.
- **Resources:** each cell has its own cgroup subtree.
- **Network:** cells in a [space](../concepts/space.md) share that space's network, one /24 per space; put projects in separate spaces to separate their networks.
- **Kernel:** every cell shares the host's Linux kernel. A cell is a container, not a virtual machine.
- **People:** there are no per-user accounts, and anyone in the `kukeon` group or signed in to the web UI can attach to any cell.

## When Kukeon is not the right fit

- **You want the environment inside your editor.** VS Code dev containers build a per-project container from `devcontainer.json` and open it in the editor; see [Kukeon vs tmux, screen, Zellij, dev containers and Docker](kukeon-vs-tmux-screen-zellij-dev-containers.md).
- **You need VM-level isolation** from untrusted code: cells share the host kernel.
- **You are not on Linux.** Kukeon needs Linux (amd64 or arm64) with cgroup v2, containerd and iptables. There is no macOS or Windows version.
- **You need a stable API.** Kukeon is pre-v1, so manifests can still change between minor releases.

## FAQ

### Can each project use a different Linux distribution?

Yes. Each cell runs its own image, so a Debian, an Alpine and a Kali terminal can run side by side on one host. They all share the host's kernel.

### Do I need a Dockerfile?

No. Any existing image works, for example `docker.io/library/debian:stable-slim`. [`kuke build`](../cli/kuke-build.md) builds an image when you need your own.

### Where does the project's code live?

A cell clones the Sources you pick into its home directory, at `/home/user/<name>`. Keep data that must survive the cell being recreated in a volume.

### Can I version the environment in Git?

Yes. Cells, CellBlueprints and CellConfigs are YAML files: commit them, and apply them with `kuke apply -f`.
