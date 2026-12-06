---
description: "What a Kukeon container is: a plain OCI container run by containerd inside a cell, with its cgroup leaf, spec fields, root vs non-root roles and its lifecycle."
---

# Container

A **container** is a plain OCI container, created and run by containerd, that belongs to a specific cell. Containers are the only layer in the hierarchy that corresponds directly to something you would recognize from Docker.

## What a container is

Creating a container materializes:

1. **An OCI container** in containerd, in the realm's namespace (`<realm>.kukeon.io`).
2. **A cgroup leaf** — `/sys/fs/cgroup/kukeon/<realm>/<space>/<stack>/<cell>/<space>_<stack>_<cell>_<role>` — where `<role>` is `root` for the root container or the container id otherwise.
3. **Metadata** in the cell's file, `/opt/kukeon/data/<realm>/<space>/<stack>/<cell>/_metadata.json`. A container has no metadata file of its own; an attachable container's `container.json` is the input kukeond renders for kuketty on each start, not a record.

The rootfs, image layers, and image content all live in containerd — Kukeon does not re-implement any of it. You can inspect the containerd-level state at any time:

```bash
sudo ctr -n main.kukeon.io containers ls
sudo ctr -n main.kukeon.io tasks ls
```

## Container spec

```yaml
apiVersion: v1beta1
kind: Container
metadata:
  name: web
spec:
  id: web
  realmId: main
  spaceId: default
  stackId: default
  cellId: hello-world
  root: true
  image: docker.io/library/nginx:alpine
  command: /bin/sh
  args:
    - -c
    - "exec nginx -g 'daemon off;'"
  env:
    - "NGINX_HOST=example.com"
  volumes:
    - source: /srv/html
      target: /usr/share/nginx/html
      readOnly: true
  privileged: false
  restartPolicy: ""
```

See [Manifest Reference → Container](../manifests/container.md) for the complete schema and the semantics of every field.

## Root vs. non-root containers

- The name `root` is reserved for the root container; a non-root container named `root` is refused, because its containerd ID would be the root's (`<space>_<stack>_<cell>_root`).
- Exactly one container in a cell is the root. Set `spec.root: true` in the manifest, or let Kukeon pick the first container if none is explicit.
- The root container's network namespace becomes the cell's network namespace.
- Non-root containers inherit the network namespace from the root. They do not get their own IP; they share the cell IP.
- If the root container exits, the cell's network namespace goes away. Non-root containers should be designed to exit too.

## Lifecycle

| State        | What it means                                                                                          |
| ------------ | ------------------------------------------------------------------------------------------------------ |
| `Pending`    | Container metadata exists; containerd container not yet created                                        |
| `Ready`      | Task is running                                                                                        |
| `Stopped`    | Task record exists but its task is gone, with no exit info (e.g. reaped post-reboot)                   |
| `Exited`     | Task exited 0 — a clean completion (#1267)                                                             |
| `Error`      | Task exited non-zero — a crash (#1267)                                                                 |
| `Paused`     | Task is paused (cgroup-frozen)                                                                         |
| `Pausing`    | Task is in the process of being paused                                                                 |
| `Failed`     | A kukeon container bring-up fault (reserved for kukeon's own faults — a non-zero task exit is `Error`) |
| `NotCreated` | No containerd record at all                                                                            |
| `Unknown`    | Daemon can't determine state                                                                           |

## Operations

Containers are not CLI-managed subjects on their own — they are not addressable by the CRUD or lifecycle verbs (`create`, `delete`, `purge`, `start`, `stop`, `kill`, `restart`); those operate on cells. Containers are declared inside a cell manifest and materialised as a side effect of the cell's lifecycle:

- **Declare** containers inline under `spec.cell.containers[]` in a [`kind: Cell`](../manifests/cell.md), [`kind: CellBlueprint`](../manifests/blueprint.md), or [`kind: CellConfig`](../manifests/config.md) manifest. Apply with [`kuke apply -f cell.yaml`](../cli/kuke-apply.md) or run with [`kuke run -f cell.yaml`](../cli/kuke-run.md) / [`kuke run --from-config <cfg>`](../cli/kuke-run.md).
- **Inspect** the resulting runtime containers with [`kuke get container`](../cli/kuke-get.md), tail logs with [`kuke log --container <name>`](../cli/kuke-log.md), and open a session with [`kuke attach --container <name>`](../cli/kuke-attach.md).
- **Lifecycle** is cell-level: [`kuke start <cell>`](../cli/kuke-lifecycle.md), `kuke stop <cell>`, `kuke kill <cell>`, and [`kuke restart <cell>`](../cli/kuke-restart.md) bounce every container in the cell as a single unit. There is no per-container start/stop/kill verb.
- **Removal** of a single container is done by editing the manifest and re-applying (or re-running) the cell — `kuke apply -f` reconciles container sets, and the cell-level [`kuke delete cell`](../cli/kuke-delete.md) tears down the whole cell including its containers.

## Related concepts

- [Cell](cell.md) — the parent of a container
- [containerd namespaces](containerd-namespaces.md) — where containers actually live
- [cgroups](cgroups.md) — the resource-control side
