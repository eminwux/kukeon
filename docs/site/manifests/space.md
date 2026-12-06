---
description: "Kukeon Space manifest reference: the v1beta1 Space YAML schema with realmId, cniConfigPath, egress network policy, defaults, status and bridge naming."
---

# Space manifest

```yaml
apiVersion: v1beta1
kind: Space
metadata:
  name: default
  labels: {}
spec:
  realmId: main
  network:
    egress:
      default: deny
      allow:
        - host: api.anthropic.com
          ports: [443]
        - cidr: 10.0.0.0/8
          ports: [5432]
status:
  state: Ready
  cgroupPath: /kukeon/main/default
```

See [Concepts → Space](../concepts/space.md) for what a space is.

## spec

### `spec.realmId` (string, required)

The realm that owns this space. Matches the realm's `metadata.name`.

### `spec.cniConfigPath` (string, optional)

The path of this space's CNI conflist file (not a directory), set by Kukeon. When it provisions the space, Kukeon writes the conflist to `<run-path>/data/<realm>/<space>/_network.conflist` (`/opt/kukeon/data/...` by default) and stores that path here.

Setting it does not move the conflist. A value given when the space is created is replaced by the path above. Leave the field out of manifests: re-applying a space whose manifest sets a different value fails with a breaking change on `spec.cniConfigPath`.

### `spec.network.egress` (object, optional)

Constrains outbound traffic leaving the space's bridge. When omitted, traffic is unconstrained — matching the pre-`v1beta1` behavior.

`kuke apply -f` of an existing space applies a changed policy at once: the apply reports `updated`, the stored space carries the new policy, and the space's chain is rebuilt, so an added rule admits traffic, a removed rule stops admitting it, and a change from `default: allow` to `default: deny` starts dropping. Re-applying a space without `spec.network` removes its egress policy, and the space's traffic becomes unconstrained.

| Field     | Type                | Description                                                                     |
| --------- | ------------------- | ------------------------------------------------------------------------------- |
| `default` | `allow` \| `deny`   | Fallthrough action when no `allow` rule matches. Required when `egress` is set. |
| `allow`   | list of allow rules | Permitted destinations. Each entry sets exactly one of `host` or `cidr`.        |

Each allow rule:

| Field   | Type         | Description                                                                                   |
| ------- | ------------ | --------------------------------------------------------------------------------------------- |
| `host`  | string       | DNS name. Resolved to IPv4 addresses by the daemon at apply time.                             |
| `cidr`  | string       | IPv4 CIDR. Enforced literally via iptables.                                                   |
| `ports` | list of ints | TCP destination ports (1–65535). Empty means "any protocol and any port on this destination". |

**Enforcement.** When the policy is non-trivial (either `default: deny`, or `default: allow` with at least one allow rule), the daemon materializes it as a per-space chain in the iptables `filter` table named `KUKE-EGR-<hash>`, fed from a shared `KUKEON-EGRESS` chain hooked into `FORWARD`. Existing connections are preserved via a `RELATED,ESTABLISHED` short-circuit, so reply traffic for outbound flows initiated before a policy is applied is unaffected. The enforcement is bridge-scoped (`-i <bridge>`), so a single misconfigured space cannot affect traffic from other spaces in the same realm.

**Hostname caveat (design path a).** Hostnames are resolved to IPs once, at apply time, and the resolved IPs are written into iptables. If the target service publishes a new IP after the policy is applied, the rule will not cover it until you re-apply the space (for example, `kuke apply -f space.yaml`). Services behind large, frequently rotating CDNs are not a good fit for hostname rules in this release — prefer a CIDR rule if you control the upstream, or accept occasional 5xxs and re-apply on a schedule. A transparent egress proxy would address this, and is tracked as a separate primitive (out of scope for this issue).

**Observability.** When a space is deleted, the daemon logs the terminal DROP counter (packets + bytes) for its chain, tagged with the `kukeon:<realm>:<space>` comment. Operators can also inspect counters on a running policy at any time with `iptables -L KUKE-EGR-<hash> -n -v -x` or filter across all spaces with `iptables -S | grep kukeon:`.

**Minimum-viable scope.** When a rule specifies `ports`, enforcement is TCP-only; UDP and ICMP fall through to `default` for that destination. When `ports` is omitted, the rule matches any IP traffic to the destination. IPv6 addresses returned by DNS are ignored — the rules are IPv4-only. These gaps are tracked as follow-ups.

### `spec.defaults.container` (object, optional)

Default values inherited by every container created inside the space unless the container's own spec overrides the field. The space exists to declare the isolation envelope once — `spec.defaults.container` is how that envelope flows into every container.

```yaml
apiVersion: v1beta1
kind: Space
metadata:
  name: agent-sandbox
spec:
  realmId: agents
  defaults:
    container:
      user: "1000:1000"
      readOnlyRootFilesystem: true
      capabilities:
        drop: ["ALL"]
        add: ["NET_BIND_SERVICE"]
      securityOpts: ["no-new-privileges"]
      tmpfs:
        - path: /tmp
          sizeBytes: 268435456 # 256 MiB
      resources:
        memoryLimitBytes: 4294967296 # 4 GiB
        pidsLimit: 512
```

Supported fields (each mirrors `ContainerSpec`): `user`, `readOnlyRootFilesystem`, `capabilities`, `securityOpts`, `tmpfs`, `resources`.

**Precedence** (highest wins):

1. Container `spec.*` — explicit per-container values
2. Space `spec.defaults.container.*` — envelope defaults
3. Kukeon built-in defaults — the runtime fallback (no user, capabilities as delivered by the image, etc.)

**Shallow inheritance.** A container that sets a field replaces the space default for that field in full; nested slices and pointer structs are not deep-merged. For example, a container that declares `capabilities.drop: ["CAP_NET_RAW"]` replaces the space's `capabilities` entirely — the space's `add: [NET_BIND_SERVICE]` does **not** carry through. If you want layered changes, re-declare the full effective value on the container.

**Effective config.** The merge runs at the point the container is created or updated, so the post-merge (effective) configuration is what gets persisted. `kuke get container <name> -o yaml` shows the merged values directly — no separate `status.effectiveConfig` block is needed.

### `spec.defaults` — CellConfig fill (object, optional)

`spec.defaults.values`, `spec.defaults.repos`, `spec.defaults.secrets` and `spec.defaults.git` (the default [git identity and credentials](realm.md#specdefaults-object-optional)) are the CellConfig fill every cell kukeond renders from a [`CellConfig`](config.md) inside this space inherits. They override the Realm defaults and are overridden by the Stack defaults and the CellConfig per key. See [Defaults merge](config.md#defaults-merge).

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
| `cgroupPath`         | string                                  | Absolute cgroup path: `/kukeon/<realm>/<space>`                                                                                                                                                       |
| `subtreeControllers` | array of string                         | Cgroup-v2 controller set actually delegated on this space's `cgroup.subtree_control` after the host-root filter (e.g. `cpu`, `memory`, `io`, `pids`)                                                  |
| `createdAt`          | RFC3339 timestamp                       | Wall-clock time of the first persist. Set once and never moves.                                                                                                                                       |
| `updatedAt`          | RFC3339 timestamp                       | Wall-clock time of the most recent persist.                                                                                                                                                           |
| `readyAt`            | RFC3339 timestamp                       | Wall-clock time of the first `State==Ready` persist. Set-once.                                                                                                                                        |
| `reason`             | string                                  | Short reason code summarizing why `state` is in its current value.                                                                                                                                    |
| `message`            | string                                  | Human-readable detail backing `reason`; especially valuable on `state: Failed`.                                                                                                                       |
| `cgroupReady`        | bool                                    | Whether `cgroupPath` actually exists on the host filesystem as of the last status write.                                                                                                              |
| `observedGeneration` | int                                     | The `metadata.generation` the reconciler last acted on. Defaults to zero (omitted) and stays inert until writers begin bumping `generation`; the reconciler then compares the two to skip stale work. |

## Bridge naming

The Linux bridge that backs the space is `k-` plus 13 hex digits of the SHA-256 of the space's CNI network name `<realm>_<space>`, exactly the 15-character `IFNAMSIZ` limit. The space manifest does not expose a `bridgeName` field today — Kukeon picks the name and records it in the generated conflist. See [Concepts → Networking](../concepts/networking.md).

## Minimal

```yaml
apiVersion: v1beta1
kind: Space
metadata:
  name: blog
spec:
  realmId: main
```

Equivalent to `sudo kuke create space blog --realm main`.
