---
description: "Prepare Debian or Ubuntu, install Kukeon, start a Debian shell with kuke run and open the web UI."
---

# Getting Started

## 1. Prepare your Linux host

Use a Linux machine (amd64 or arm64) with cgroups v2 and sudo access. On Debian or Ubuntu with systemd, run these commands in a terminal.

```bash
sudo apt-get update
sudo apt-get install containerd iptables curl ca-certificates git
sudo systemctl enable --now containerd
```

Kukeon needs a running containerd and iptables. The installer uses Git to set up agent templates. For other distributions and cgroups checks, see [Prerequisites](install/prerequisites.md).

## 2. Install Kukeon

```bash
curl -fsSL https://kukeon.io/install.sh | bash
```

The installer checks your host, installs Kukeon and starts it. Save the web UI password it prints.

## 3. Start a Debian shell

```bash
sudo kuke run --image docker.io/library/debian:stable-slim --name debian
```

This creates an isolated workspace called a **cell**, names it `debian` and connects you to its `/bin/sh` shell. At the new prompt, check the Debian version.

```bash
cat /etc/debian_version
```

Press **Ctrl+]** twice to leave the shell running. To reconnect from the host, run this command.

```bash
sudo kuke attach debian
```

Press **Ctrl+]** twice again to return to the host. Typing `exit` in the shell ends it. To start and attach to the existing cell again, run `sudo kuke run debian`.

## Open the web UI (optional)

On the same machine, open [http://localhost:5129](http://localhost:5129) and sign in as `root` with the password the installer printed. If you need the password again, see [Sign in](web-ui/index.md#sign-in). Choose **New → Shell** to open another terminal, or follow **Get started** to [launch your first agent](guides/first-agent.md).

For a remote host, see [access from another machine](web-ui/index.md#access-from-another-machine).

## Troubleshooting

If a prerequisite check fails, follow the installer's suggested fix and rerun the installer. If a later installation step fails, see [installer exit status](install/install-linux.md#exit-status). If the web UI doesn't open or you need more help, see [Troubleshooting](guides/troubleshooting.md) and [kuke serve](cli/kuke-serve.md).
