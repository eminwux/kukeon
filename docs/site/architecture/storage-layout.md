---
description: "Where Kukeon keeps state on disk: the /opt/kukeon run path and its per-realm metadata, the socket path, CNI conflists, cgroups, build cache and cleanup rules."
---

# Storage layout

Kukeon keeps its own authoritative state on disk, rooted at a single **run path** (default `/opt/kukeon`, configurable via `--run-path`). The layout mirrors the resource hierarchy.

## The run path

```
/opt/kukeon/
├── data/                                       (metadata root: realm directories only)
│   ├── <realm>/
│   │   ├── _metadata.json                      (Realm manifest + status)
│   │   ├── _metadata.json.lock                 (lock sidecar of _metadata.json)
│   │   ├── _secrets/                           (also under a space, stack or cell)
│   │   ├── _blueprints/<name>.yaml             (also under a space or stack)
│   │   ├── _configs/<name>.yaml                (also under a space or stack)
│   │   ├── _config-status/<name>.yaml          (also under a space or stack)
│   │   ├── _volumes/<name>/                    (also under a space or stack)
│   │   ├── _volume-meta/<name>.json            (also under a space or stack)
│   │   ├── _teams/<name>.yaml                  (realm only)
│   │   ├── _team-defaults/default.yaml         (realm only)
│   │   ├── _sources/<name>.yaml                (realm only)
│   │   └── <space>/
│   │       ├── _metadata.json                  (Space manifest + status)
│   │       ├── _metadata.json.lock
│   │       ├── _network.conflist               (space CNI conflist cache)
│   │       ├── _network.json                   (the space's subnet allocation)
│   │       └── <stack>/
│   │           ├── _metadata.json              (Stack manifest + status)
│   │           ├── _metadata.json.lock
│   │           └── <cell>/
│   │               ├── _metadata.json          (Cell manifest + status, containers included)
│   │               ├── _metadata.json.lock
│   │               ├── _etc-hosts              (the cell's /etc/hosts)
│   │               ├── _etc-hostname           (the cell's /etc/hostname)
│   │               └── <container>/
│   │                   ├── container.log       (stdout/stderr of a non-attachable container)
│   │                   ├── container.json      (attachable: the ContainerDoc kuketty reads)
│   │                   └── tty/                (attachable: mounted at /run/kukeon/tty)
│   │                       ├── supervisor.json (kuketty's status)
│   │                       ├── supervisor.log  (kuketty's log; `kuke log --supervisor`)
│   │                       └── terminals/
│   │                           └── main/
│   │                               ├── control.sock  (`kuke attach` dials it)
│   │                               ├── capture.cast  (the terminal's asciicast recording; `kuke log`)
│   │                               └── terminal.json (sbsh's terminal metadata)
│   └── kuke-system/                            (system realm; structure identical to above)
│       ├── _healthreports/<name>.yaml          (system realm only)
│       └── kukeon/
│           └── kukeon/
│               └── kukeond/
│                   ├── _metadata.json
│                   └── kukeond/
│                       └── container.log
├── locks/                                      (space network lock files)
└── s/                                          (short symlinks to container tty sockets)
```

Every `_metadata.json` is JSON. The combined doc (spec + status) is what the controller reconciles against containerd, CNI, and cgroups.

### Kukeon's entries and child scopes

Inside a realm, space, stack or cell directory, **every entry kukeon itself creates starts with `_`**: the metadata file and its `.lock` sidecar, the per-scope resource directories, the space's `_network.conflist` and `_network.json`, and the cell's `_etc-hosts` and `_etc-hostname` (temp files kukeon writes there while replacing one of them start with `_` too). **Every other entry is a child scope**: a space in a realm, a stack in a space, a cell in a stack, a container in a cell.

No realm, space, stack, cell or container name can contain `_`, so a child scope never shares a directory with one of kukeon's entries: a space named `secrets` lives in `<realm>/secrets/`, apart from the realm's `<realm>/_secrets/`. Every walker that lists child scopes skips the `_` entries by that one prefix check, so a new kukeon entry needs no registration.

Inside the resource directories, each resource is one entry named after it. Stored documents (CellBlueprints, CellConfigs, schedule status, HealthReports, Teams, TeamDefaults and Sources) are `<name>.yaml` files; `kuke get` and `kuke delete` take the name without the extension. Volumes are `<name>/` directories, their reclaim manifests `<name>.json`, and secrets `<name>` files. Kukeon's own sidecars there start with `.` (`.types/`, `.meta/`, and in-flight `.<kind>-*.tmp` temp files), which no resource name can.

## The socket path

The daemon socket and pid file default to `/run/kukeon`, **separate from the run path**:

```
/run/kukeon/
├── kukeond.sock        (daemon API socket)
└── kukeond.pid         (daemon pid file)
```

This is because `/opt/kukeon` is expected to be persistent (survives reboot), while `/run` is tmpfs on most distros (cleared on reboot). Sockets and pid files belong in `/run`.

Both `kuke` and `kukeond` default `--run-path` to `/opt/kukeon` — they share the same state tree. Sockets and pid files are a separate concern controlled by `--socket`, which points into `/run/kukeon` by default.

## CNI conflists

Each space writes a conflist into its own metadata directory:

```
/opt/kukeon/data/
└── main/
    ├── default/_network.conflist       (CNI network main_default)
    └── monitoring/_network.conflist    (CNI network main_monitoring)
```

The path is `/opt/kukeon/data/<realm>/<space>/_network.conflist` by default. It can be overridden with `spec.cniConfigPath` on the space manifest. The CNI network name inside it is `<realm>_<space>`, which also names the space's host-local IP lease folder `/var/lib/cni/networks/<realm>_<space>/`. No realm or space name can contain `_`, so these names never collide across realms.

## cgroup tree

Kukeon roots its cgroup tree at `/sys/fs/cgroup/kukeon`:

```
/sys/fs/cgroup/kukeon/
├── <realm>/
│   └── <space>/
│       └── <stack>/
│           └── <cell>/
│               ├── <space>_<stack>_<cell>_root/           (root container)
│               └── <space>_<stack>_<cell>_<container>/    (non-root containers)
└── kuke-system/
    └── ...
```

See [cgroups](../concepts/cgroups.md) for inspection tips.

## containerd state

Kukeon does **not** mirror containerd state into its own layout. Images, snapshots, and running tasks live entirely inside containerd, scoped by namespace:

```
/var/lib/containerd/         (containerd's own layout; not Kukeon's business)
```

If you want to inspect what Kukeon pushed into containerd, use `ctr -n <realm>.kukeon.io` — see [containerd namespaces](../concepts/containerd-namespaces.md).

## Build cache

[`kuke build`](../cli/kuke-build.md) keeps its BuildKit state (layer cache, snapshot and content mappings) under `/var/lib/kukebuild`, one subdirectory per realm containerd namespace:

```
/var/lib/kukebuild/
├── default.kukeon.io/
└── kuke-system.kukeon.io/
```

The cache is namespace-scoped because it holds references into that namespace's snapshots and content store. `kuke uninstall` sweeps each realm's cache directory in the same pass that removes its containerd namespace — a stale cache left behind strands the next `kuke build` with "parent snapshot does not exist" or "content digest … not found" (see the full per-host teardown notes in [`docs/cli-use-cases.md`](https://github.com/eminwux/kukeon/blob/main/docs/cli-use-cases.md)).

## What gets cleaned up, and when

| Operation                     | Removes                                                                                                         |
| ----------------------------- | --------------------------------------------------------------------------------------------------------------- |
| `kuke delete realm --cascade` | The realm subtree under the run path, cgroups, CNI conflists                                                    |
| `kuke delete space --cascade` | The space subtree, cgroups, CNI conflist                                                                        |
| `kuke delete cell --cascade`  | The cell subtree, cgroups, containerd containers                                                                |
| `kuke purge <resource>`       | Same as delete but more aggressive: force-removes residual state                                                |
| `kuke uninstall`              | Everything above, plus `/var/lib/kukebuild/<namespace>/` for every realm whose containerd namespace was removed |
| Reboot                        | `/run/kukeon/*` disappears (tmpfs). `/opt/kukeon/*` and `/var/lib/kukebuild/*` persist.                         |

In-process runs of the same commands do exactly the same thing on disk — they just skip the socket and execute the controller in-process (reach in-process mode via `--run-path`, `KUKEON_NO_DAEMON=true`, or `--no-daemon` on the commands that still ship it: `init`, `uninstall`, `purge`, every `get <kind>`).

## Read next

- [Process model](process-model.md) — how the daemon and client processes live
- [System realm](../concepts/system-realm.md) — what lives under `kuke-system/`
