---
description: "kukeond: the Kukeon daemon binary and its kukeond serve command, normally run as the kukeond cell in kuke-system; socket, run path and DNS flags, and signals."
---

# kukeond

The daemon binary. Normally you don't run `kukeond` by hand — it runs as the root container of the `kukeond` cell in the [system realm](../concepts/system-realm.md), under containerd. Running it directly is useful when you want to run the daemon on the host without wrapping it in a container (for example, in a CI job or during deep debugging).

```
kukeond serve [flags]
```

## Persistent flags

| Flag                            | Default                           | Description                                                                                              |
| ------------------------------- | --------------------------------- | -------------------------------------------------------------------------------------------------------- |
| `--socket`                      | `/run/kukeon/kukeond.sock`        | Unix socket the daemon listens on                                                                        |
| `--socket-gid`                  | `0`                               | Group ID to chown the listener socket to (mode 0660 with group). Set by `kuke init` to the `kukeon` GID. |
| `--run-path`                    | `/opt/kukeon`                     | Where the daemon reads/writes persistent state (shared with `kuke`)                                      |
| `--containerd-socket`           | `/run/containerd/containerd.sock` | Path to the containerd socket                                                                            |
| `--configuration`               | `/etc/kukeon/kukeond.yaml`        | `ServerConfiguration` YAML; absent file uses hardcoded defaults                                          |
| `--cgroup-root`                 | `/kukeon`                         | Cgroup root under which all realms / spaces / stacks / cells live                                        |
| `--containerd-namespace-suffix` | `kukeon.io`                       | Suffix appended to every realm name to form its containerd namespace                                     |
| `--reconcile-interval`          | `30s`                             | Period of the cell-reconciliation loop (Go duration; `0` disables)                                       |
| `--log-level`                   | `info`                            | Log level: `debug`, `info`, `warn`, `error`                                                              |

`kukeond`'s `--run-path` matches `kuke`'s default — both binaries share the same `/opt/kukeon` tree. The socket and pid files live under `/run/kukeon` and are controlled by `--socket` independently.

## DNS (`dns` block)

kukeon renders `/etc/resolv.conf` for kukeond and for every cell, and bind-mounts it read-only, the same way as `/etc/hosts`. By default the file inherits the host's resolver. The optional `dns` block of the `ServerConfiguration` overrides it:

```yaml
apiVersion: v1beta1
kind: ServerConfiguration
spec:
  dns:
    nameservers: [10.0.0.2] # replaces the host's nameservers
    search: [corp.lan] # replaces the host's search domains
    fallbackNameservers: [1.1.1.1, 8.8.8.8] # used when no usable nameserver is found
```

| Field                 | Default            | Description                                                                                              |
| --------------------- | ------------------ | -------------------------------------------------------------------------------------------------------- |
| `nameservers`         | the host's         | Nameservers for kukeond and every cell. Non-loopback IPv4 addresses only.                                |
| `search`              | the host's         | Search domains for kukeond and every cell.                                                               |
| `fallbackNameservers` | `1.1.1.1, 8.8.8.8` | Written, with one WARN in the log, when no usable nameserver is found. Non-loopback IPv4 addresses only. |

`nameservers` and `search` are independent: set one and the other still comes from the host. Any other entry in `nameservers` or `fallbackNameservers` fails the load with `server configuration is invalid`.

The host's resolver is read from `/etc/resolv.conf`, then `/run/systemd/resolve/resolv.conf` (kukeond reads them through `/proc/1/root`). kukeond, which shares the host's network namespace, gets the host's file as is, including a `127.0.0.53` stub and its `options`; with an override it keeps the host's `options`. Cells get only non-loopback IPv4 nameservers and no `options`; see [DNS inside cells](../concepts/networking.md#dns-inside-cells).

The file is rewritten in place whenever a cell is created or started, so a change to the `dns` block reaches a cell on its next start and kukeond on its next `kuke daemon start`, `restart` or `recreate`. A container created before kukeon managed `/etc/resolv.conf` gets the mount the next time it is created.

## kukeond serve

```
kukeond serve
```

Runs the daemon in the foreground. Listens on `--socket`, writes a pid file at `/run/kukeon/kukeond.pid`, and serves the `kukeonv1` API until it receives SIGINT or SIGTERM.

On shutdown it closes the listener, removes the pid file, and drains in-flight requests on a best-effort basis.

## Example

```bash
sudo kukeond serve --log-level debug
```

This runs the daemon on the host directly. In the normal path, `kuke init` creates a cell for it and containerd starts the container for you — see [System realm](../concepts/system-realm.md).

## Signals

- `SIGINT`, `SIGTERM` — clean shutdown.
- `SIGKILL` — hard kill; leaves the socket and pid file behind. Clean up with `sudo rm -f /run/kukeon/kukeond.{sock,pid}` before restarting (or use [`kuke daemon reset`](kuke-daemon.md)).
