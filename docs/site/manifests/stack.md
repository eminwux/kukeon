---
description: "Kukeon Stack manifest reference: the v1beta1 Stack YAML schema with id, realmId and spaceId, the CellConfig fill in spec.defaults, status and an example."
---

# Stack manifest

```yaml
apiVersion: v1beta1
kind: Stack
metadata:
  name: wordpress
  labels: {}
spec:
  id: wordpress
  realmId: main
  spaceId: blog
status:
  state: Ready
  cgroupPath: /kukeon/main/blog/wordpress
```

See [Concepts → Stack](../concepts/stack.md) for what a stack is.

## spec

| Field     | Type   | Required | Description                                |
| --------- | ------ | -------- | ------------------------------------------ |
| `id`      | string | yes      | Stack identifier (matches `metadata.name`) |
| `realmId` | string | yes      | Realm that owns the stack                  |
| `spaceId` | string | yes      | Space that owns the stack                  |

!!! note "`id` vs. `metadata.name`"
Today the stack schema requires both `metadata.name` and `spec.id`, and they should be the same value. The duplication is historical and will be removed in a future version.

### `spec.defaults` (object, optional)

`spec.defaults` (`values`, `repos`, `secrets`, `git`) is the CellConfig fill every cell kukeond renders from a [`CellConfig`](config.md) inside this stack inherits. It overrides the Realm and Space defaults and is overridden by the CellConfig per key. See [Defaults merge](config.md#defaults-merge). `git` is the stack's default [git identity and credentials](realm.md#specdefaults-object-optional); `kuke team` writes the operator's identity here for the stack a team lives in.

```yaml
spec:
  defaults:
    values:
      REGION: eu-west-1
```

## status

| Field                | Type                                    | Description                                                                                                                                                                                           |
| -------------------- | --------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `state`              | `Pending`, `Ready`, `Failed`, `Unknown` | Lifecycle state                                                                                                                                                                                       |
| `cgroupPath`         | string                                  | Absolute cgroup path: `/kukeon/<realm>/<space>/<stack>`                                                                                                                                               |
| `subtreeControllers` | array of string                         | Cgroup-v2 controller set actually delegated on this stack's `cgroup.subtree_control` after the host-root filter (e.g. `cpu`, `memory`, `io`, `pids`)                                                  |
| `createdAt`          | RFC3339 timestamp                       | Wall-clock time of the first persist. Set once and never moves.                                                                                                                                       |
| `updatedAt`          | RFC3339 timestamp                       | Wall-clock time of the most recent persist.                                                                                                                                                           |
| `readyAt`            | RFC3339 timestamp                       | Wall-clock time of the first `State==Ready` persist. Set-once.                                                                                                                                        |
| `reason`             | string                                  | Short reason code summarizing why `state` is in its current value.                                                                                                                                    |
| `message`            | string                                  | Human-readable detail backing `reason`; especially valuable on `state: Failed`.                                                                                                                       |
| `cgroupReady`        | bool                                    | Whether `cgroupPath` actually exists on the host filesystem as of the last status write.                                                                                                              |
| `observedGeneration` | int                                     | The `metadata.generation` the reconciler last acted on. Defaults to zero (omitted) and stays inert until writers begin bumping `generation`; the reconciler then compares the two to skip stale work. |

## Minimal

```yaml
apiVersion: v1beta1
kind: Stack
metadata:
  name: wordpress
spec:
  id: wordpress
  realmId: main
  spaceId: blog
```

Equivalent to `sudo kuke create stack wordpress --realm main --space blog`.
