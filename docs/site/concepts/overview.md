---
description: "The Kukeon resource hierarchy explained: realm, space, stack, cell and container, the Linux primitive each layer maps to, naming rules and default hierarchy."
---

# The Kukeon hierarchy

Kukeon's resource model is a single, explicit hierarchy. Every container on a Kukeon host belongs to exactly one path through this tree:

```mermaid
flowchart LR
    Realm --> Space --> Stack --> Cell --> Container
```

A cell is the thing you run. Everything else organizes cells.

Each layer maps to a concrete Linux primitive. There are no hidden layers and no "virtual" concepts that only exist inside the daemon.

| Layer                     | Linux primitive                                | What it gives you               |
| ------------------------- | ---------------------------------------------- | ------------------------------- |
| [Realm](realm.md)         | containerd namespace                           | Tenant boundary                 |
| [Space](space.md)         | CNI network + cgroup subtree                   | Network and resource isolation  |
| [Stack](stack.md)         | cgroup subtree                                 | Logical grouping within a space |
| [Cell](cell.md)           | Network namespace (one root container owns it) | Co-located containers           |
| [Container](container.md) | OCI container via containerd                   | The actual workload             |

## Names

Realm, space, stack, cell and container names use lowercase letters, digits and hyphens, with a hyphen only between letters or digits. They cannot contain a dot, because each name becomes part of a Linux primitive: a realm name is part of its containerd namespace (`<realm>.kukeon.io`) and every scope name is a cgroup directory, where names such as `memory.max` are the kernel's. Within a cell, the container name `root` is reserved for the [root container](container.md#root-vs-non-root-containers). Other stored resources (Secrets, Volumes, Blueprints, Configs, Teams, Sources) may also use dots; see [`metadata.name`](../manifests/overview.md#metadataname).

## Why five layers?

Docker has one layer (the container). Kubernetes has many (namespaces, workloads, services, ingress, nodes). Kukeon sits between: enough layers to carve real isolation boundaries on a single host, but few enough that each one has a single, clear job.

- **Realm** answers _whose containers are these?_ — one realm per tenant, environment, or user.
- **Space** answers _what can they talk to?_ — each space is one CNI bridge, one IP range, one cgroup subtree for quotas.
- **Stack** answers _which cells are part of the same deployment?_ — groups related cells together for lifecycle operations.
- **Cell** answers _which containers share a network namespace?_ — one unit of co-located containers.
- **Container** answers _what is actually running?_ — a plain OCI container.

## A worked example

Say you are running two projects on the same host: a WordPress blog and a personal monitoring stack.

```
Realm: main
├── Space: blog          (CNI: 10.88.0.0/16)
│   └── Stack: wordpress
│       ├── Cell: wp
│       │   ├── Container: php-fpm
│       │   └── Container: nginx
│       └── Cell: db
│           └── Container: mariadb
└── Space: monitoring    (CNI: 10.89.0.0/16)
    └── Stack: observability
        ├── Cell: prometheus
        │   └── Container: prometheus
        └── Cell: grafana
            └── Container: grafana
```

The blog stack and the monitoring stack are on different CNI bridges, different cgroup subtrees, but share the same realm (one containerd namespace). If you wanted them fully isolated — different tenants, different registry credentials — each would get its own realm.

## System realm

In addition to the realm you create, `kuke init` creates a second realm called `kuke-system`. It is where the `kukeond` daemon itself runs, and it's managed by `kuke` the same way any other realm is. See [System realm](system-realm.md).

## The default hierarchy

When you run `kuke init` with no arguments, Kukeon creates:

- A user realm `default` (containerd namespace `default.kukeon.io`)
- A space `default` inside the `default` realm (CNI network `default_default`, bridge `k-<13 hex>`, a hash that always fits the 15-char kernel limit)
- A stack `default` inside `default/default`
- The system realm `kuke-system` with the `kukeond` cell

Everything is idempotent. Re-running `init` reports `already existed` for the parts it finds on disk.

## Read next

- [Realm](realm.md) — tenant boundary
- [Space](space.md) — network + cgroup isolation
- [Stack](stack.md) — logical grouping
- [Cell](cell.md) — containers sharing a network namespace
- [Container](container.md) — OCI workload
- [Client and daemon](client-and-daemon.md) — how `kuke` and `kukeond` cooperate
