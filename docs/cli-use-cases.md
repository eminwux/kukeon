# `kuke` CLI use-case reference

What the `kuke` CLI should do, organized by **operator workflow** rather than alphabetically by command. Every section names the intent of the workflow, the command sequence, and the behavioral **invariants** the CLI must hold — stated as properties (exit code, side effect, idempotency) rather than verbatim stdout. Cosmetic output changes are expected; the invariants are what survives them.

Every invariant in this document was verified against the actual CLI on a `make dev-init` host before the doc landed. Speculative behavior is not documented; workflows that depend on unmerged issues are explicitly marked **TODO** with the issue number.

The companion `<project>/AGENTS.md` has the build, smoke-test, and daemon-parity recipe operators run before opening a PR. This file documents what each command does in isolation; AGENTS.md documents the end-to-end loop.

## Conventions used in this doc

- "Exit code 0" / "exit code non-zero" — the process exit status. Tooling automation should rely on this rather than scraping stdout.
- "Side effect: X" — what changes on disk, in containerd, or in the daemon's view after the command completes.
- "Idempotent" — re-running the command on a healthy host produces success without changing observable state. The CLI distinguishes "already existed" from "created" in the human-readable output but does not change the exit code.
- "Daemon-mode" / "in-process mode" — `kuke` is a client. By default it dials `unix:///run/kukeon/kukeond.sock`. In in-process mode it runs the controller directly and bypasses the socket; this requires root + a usable `/run/containerd/containerd.sock` and is the only path that works before `kuke init` or while the daemon is stopped. In-process mode is reached via the `--no-daemon` flag on the commands that still expose it (`init`, `uninstall`, `purge`, every `get <kind>` — per #222; the `get` kinds were retained per a user override on the original AC), via `KUKEON_NO_DAEMON=true` in the environment, or via an explicit `--run-path` (which auto-promotes to in-process mode). In-process `start` / `stop` / `refresh` / `purge` are not serialised against a running kukeond — the per-cell lifecycle lock is in-process only, with no file lock (#1569) — so use them only while the daemon is stopped.

## Bootstrap & teardown

### Initialize a new host

**Intent.** Provision the two default realms (`default`, `kuke-system`) and the `kukeond` daemon cell, leaving the host ready to accept workloads via `kuke run` / `kuke apply` / `kuke create cell`.

**Sequence.**

```bash
sudo kuke doctor cgroups                                    # optional pre-flight
sudo kuke init --kukeond-image docker.io/library/<img>:<tag>
```

**Invariants.**

- Exit code 0 on success; non-zero with a message naming the failed phase otherwise.
- Side effect: `/opt/kukeon/data/{default,kuke-system}/...` populated; `/run/kukeon/{kukeond.sock,kukeond.pid}` created; containerd namespaces `default.kukeon.io` and `kuke-system.kukeon.io` exist; cgroup subtree `/kukeon/...` populated.
- After success, `kuke get realms` and `kuke get realms --no-daemon` both list **at least** `default` and `kuke-system` in `Ready` state with their canonical namespaces. The two outputs must agree — divergence indicates the daemon's view of `/opt/kukeon` is stale (the bind-mount regression AGENTS.md guards against).
- Second invocation on a healthy host is idempotent: each provisioning phase reports "already existed" and the container-start phase reports "already running" (no bare "started" — that wording is reserved for a phase that actually created or transitioned something), exit code 0, the daemon stays up.
- Web UI login (#1652): when realm `kuke-system` has no Secret `web-ui-admin`, init creates it — realm-scoped, `basic-auth`, `username: root`, `password:` 32 hex characters from `crypto/rand`, files `0600` in a `0700` directory — and prints a `Web UI login (kuke serve):` block with the user, the password and the read-back command `kuke get secret web-ui-admin --realm kuke-system -o yaml`. `kukeond is ready (...)` stays the last line. kukeond never creates the secret.
- `kuke doctor cgroups` on the same host exits 0 once cgroup controllers are delegated; non-zero output names which controller is missing and whether the kernel lacks support or the parent didn't delegate.

### Update

**Intent.** Move the host to the newest build of its channel — edge (every merge to `main`) or stable (release tags) — and keep the daemon and the `kuke` team in step with the binaries. Reference: [`docs/site/cli/kuke-update.md`](site/cli/kuke-update.md).

**Sequence.**

```bash
curl -fsSL https://kukeon.io/install.sh | bash   # first install: newest edge build, kuke init, kuke team init
sudo kuke update                                 # later: newest build of the installed channel
sudo kuke update --channel stable                # edge → stable, at the next release
sudo kuke update --channel edge                  # stable or a dev build → edge
kuke version                                     # Client: and Daemon: report the same version
```

**Invariants.**

- The channel is read from the installed version and never stored: `vX.Y.Z` is stable, `vX.Y.Z-N-g<sha>` is edge. Any other version, or binaries in the install prefix that are symlinks (`make install-dev`), is a development build: `kuke update` without `--channel` exits non-zero with a message naming `--channel`, and changes nothing.
- The daemon is created from an immutable image: `ghcr.io/eminwux/kukeon:sha-<short>` on edge, `:vX.Y.Z` on stable. Nothing pulls `:edge`.
- Already current (binaries and daemon at the target): prints `already up to date (<version>)`, exits 0, the daemon is not touched and the team step does not run.
- On success: `kuke`, `kukebuild`, `kukepause` replaced, `kukeond` a hard link to the new `kuke`; the kukeond cell recreated; `kuke version --strict` reports the target for `Client:` and `Daemon:`; the previous kukeond image removed from the `kuke-system` realm; cells in other realms keep running and `/opt/kukeon/data/default/**` is untouched.
- A stable host never moves to an edge build without `--channel edge`. `--channel stable` on an edge build ahead of the latest tag changes nothing, says it will move at the next release, and exits 0; the request is not remembered.
- `--version vX.Y.Z` older than the installed build warns and asks for confirmation; it proceeds only on `yes` or `--yes`, otherwise exits non-zero with nothing changed. `--version` takes release tags only and conflicts with `--channel edge`.
- A download, checksum or downloaded-version failure exits non-zero with the prefix unchanged. A failed daemon recreate or version check restores the previous binaries and recreates the daemon from the previous image (still in the realm), exits non-zero, and does not remove that image.
- `kuke daemon recreate --kukeond-image <ref that cannot be pulled>` fails before it stops the running daemon.
- Team step: after the version check, `kuke update` runs the new `kuke team init --upgrade`. A failure is a warning naming `kuke team init --upgrade`; the new binaries and daemon stay and the exit code is 0. The installer runs `kuke team init` on a fresh host (`kuke team init --upgrade` on a live one); without git it warns naming the command and still exits 0; `KUKE_SKIP_TEAM_INIT=1` skips it.
- The installer on a host whose daemon version differs from the installed binaries recreates the daemon and exits 0 with matching versions; `KUKE_SKIP_DAEMON_UPGRADE=1` leaves the daemon alone. `KUKE_CHANNEL` other than `edge`/`stable`, or `KUKE_VERSION` with `KUKE_CHANNEL=edge`, exits 2 before anything is touched.

### Lightweight teardown (dev loop)

**Intent.** Stop the running daemon and clear its socket/pidfile so the next `kuke init` produces a clean re-bootstrap, **without** touching user-realm data under `/opt/kukeon/data/default`.

**Sequence.**

```bash
sudo kuke daemon reset
sudo kuke daemon reset --purge-system    # also wipes /opt/kukeon/data/kuke-system
```

**Invariants.**

- Exit code 0 on success.
- Side effect: kukeond cell stopped + deleted; `/run/kukeon/kukeond.{sock,pid}` removed.
- `/opt/kukeon/data/default/**` is **never** touched by `daemon reset` (with or without `--purge-system`). This is the invariant that lets `daemon reset` be safe in a dev loop.
- `--purge-system` additionally removes `/opt/kukeon/data/kuke-system`; without it, the system-realm tree is preserved.
- Idempotent: re-running on a host with no daemon succeeds.

### Full per-host teardown

**Intent.** Wipe every kukeon-owned thing on the host so the next `kuke init` starts from nothing.

**Sequence.**

```bash
sudo kuke uninstall          # interactive: prompts for "yes"
sudo kuke uninstall -y       # non-interactive (scripts)
```

**Invariants.**

- Without `-y`, the command prints a destructive-action prompt naming every artifact it will remove and waits on stdin. EOF or a non-`yes` answer aborts with non-zero exit and no destructive side effect.
- With `-y`, exit code 0 on success. Side effect: the `kuke-serve` (web UI) and `kukeond` systemd units (each one if installed) are stopped, disabled, and removed, in that order, followed by one `systemctl daemon-reload`; every realm purged with `--cascade`; for every realm whose containerd namespace was actually removed, the matching `kukebuild` cache at `/var/lib/kukebuild/<namespace>/` is reclaimed in the same pass (issue #904 — the cache holds layer→snapshot and layer→content mappings into the now-gone namespace, so leaving it strands the next `kuke build` with "parent snapshot does not exist" or "content digest ... not found"); `/run/kukeon` and the configured run path (default `/opt/kukeon`) removed; the `kukeon` system user/group removed if present. `/var/lib/kukebuild/` itself is rmdir'd only when empty after the per-namespace sweep — cousin instances' caches under sibling subdirs (a scoped uninstall via `--server-configuration`) are left intact.
- `kuke uninstall` accepts `--server-configuration <path>` (default `/etc/kukeon/kukeond.yaml`) to target a specific kukeond instance. Precedence: `--flag > KUKEOND_CONFIGURATION env > /etc/kukeon/kukeond.yaml > hardcoded defaults`. The loaded `containerdNamespaceSuffix` scopes the realm enumeration — `sudo kuke uninstall --server-configuration ./kukeond-dev.yaml` enumerates and purges only `*.dev.kukeon.io` namespaces and never touches the default-instance ones. The reverse holds too: a default-suffix uninstall leaves `*.dev.kukeon.io` (and any `<x>.<y>.kukeon.io`) alone, because a namespace found by name only counts as this instance's when the realm name left after stripping the suffix has no `.`; a dotted realm this instance created is still purged through its on-disk metadata. Same flag on `kuke init` and `kuke daemon …`.
- The binary at `/usr/local/bin/kuke` and the `kukeond` symlink are **never** removed — uninstalling runtime state is not the same as uninstalling the binary.
- The systemd-unit teardown is a no-op (silent, no row in the report) on hosts where `systemctl` is absent or `/etc/systemd/system/kukeond.service` was never installed (e.g. `make dev-init` hosts).
- If any realm fails to drop its containerd namespace, the subsequent dir/account removal is **skipped** (not silently best-effort) and the report flags each skipped row. Exit code is non-zero so automation can branch on it.

**Recovering from a failed `kuke uninstall`.**

`kuke uninstall` tears down kukeon runtime state in this order: (-1) stop+disable+remove the `kuke-serve` and `kukeond` systemd units (so a `Restart=on-failure` unit cannot respawn the daemon mid-uninstall), (0) stop the kukeond daemon, (1) purge every realm, (2) remove `/run/kukeon`, (3) remove the configured run path (default `/opt/kukeon`), (4) remove the kukeon system user and group.

Steps 2–4 are gated on every realm reporting `NamespaceRemoved=true`. If any realm fails to drop its containerd namespace, the report renders each filesystem/account row as `skipped (realm purge failed)` and prints

    filesystem + user/group cleanup skipped: residual containerd namespace prevented teardown

This is the half-cleaned-host guard added in #287: tearing out `/opt/kukeon` while overlay snapshots in a residual namespace are still pinning files on disk would strand the next `kuke init` with stale containerd state and could rip the bind mounts out from under a still-live daemon.

To recover:

1. Inspect the residual namespace — e.g. `ctr -n <namespace> snapshots ls`, `ctr -n <namespace> containers ls` — and clean it up by hand or via `ctr namespace remove <namespace>` once the namespace is empty.
2. Wipe the matching per-namespace BuildKit state directory — `sudo rm -rf /var/lib/kukebuild/<namespace>/` — so a follow-up `kuke build` into the recreated namespace does not hit a stale `cache.db` referencing snapshots/content that the manual cleanup just removed. Skipping this step is the issue #904 trap: the namespace looks fresh in `ctr` but the next build fails with "parent snapshot does not exist" or "content digest ... not found". The follow-up `kuke uninstall --yes` only sweeps caches for realms it successfully purges in _its_ pass — caches stranded by a previous half-cleaned uninstall are the operator's to wipe.
3. Re-run `kuke uninstall --yes`. The realm-purge step will now succeed and the gated cleanup steps (2–4) will run normally.

A successful re-run produces the familiar tail (`/opt/kukeon: removed`, `user 'kukeon': removed`, etc.) with no `skipped` lines.

### Pre-flight host checks

**Intent.** Surface host-environment problems with an actionable remediation **before** they fail mid-bootstrap.

**Sequence.**

```bash
kuke doctor cgroups                       # host root
sudo kuke doctor cgroups --scope realm <name>   # mid-tree
kuke doctor cgroups --no-probe            # strictly read-only
```

**Invariants.**

- Exit code 0 only when every controller `kuke init` will enable on the bootstrap cell is delegated on the probed subtree.
- Non-zero exit distinguishes "kernel does not support `<ctrl>`" from "parent did not delegate `<ctrl>`" — the remediation suggestion changes accordingly.
- Default mode performs a `+<ctrl>` write probe to disambiguate the cgroup-namespace trap (advertised but not delegated). The probe is idempotent on healthy hosts.
- `--no-probe` is read-only: no `cgroup.subtree_control` writes regardless of host state.

## Daemon lifecycle

The kukeond daemon is itself a cell (`kuke-system / kukeon / kukeon / kukeond`). These commands act on that cell. They run in-process — they do not require the daemon to be up.

### Start / stop / restart

**Intent.** Bring the existing `kukeond` cell up or down without re-running the full `kuke init` bootstrap.

**Sequence.**

```bash
sudo kuke daemon start
sudo kuke daemon stop                  # SIGTERM, escalates to SIGKILL after --timeout
sudo kuke daemon stop --timeout 30s
sudo kuke daemon restart               # stop+start composed
sudo kuke daemon kill                  # immediate SIGKILL escape hatch
sudo kuke daemon logs                  # one-shot
sudo kuke daemon logs -f               # follow until SIGINT
sudo kuke daemon recreate --kukeond-image docker.io/library/kukeon-local:dev    # teardown + re-provision
```

**Invariants.**

- Every `kuke daemon …` subcommand accepts `--server-configuration <path>` (default `/etc/kukeon/kukeond.yaml`) to target a specific kukeond instance. Precedence: `--flag > KUKEOND_CONFIGURATION env > /etc/kukeon/kukeond.yaml > hardcoded defaults` — the same chain `kukeond` itself uses. `sudo kuke daemon stop --server-configuration ./kukeond-dev.yaml` signals only the dev instance; the prod kukeond (under the default `/etc/kukeon/kukeond.yaml`) is untouched. Same flag on `kuke init` and `kuke uninstall`.
- `daemon start` is idempotent. Running it while the daemon is up succeeds with a clear "already running" message; exit code 0.
- `daemon stop` is idempotent. Running it while the daemon is down succeeds with a clear "already stopped" message; exit code 0.
- Idempotence is keyed on **liveness**, not persisted cell state. Each lifecycle verb dials the kukeond socket alongside reading the cell's `.status` so that an externally-killed daemon (OOM, host reboot mid-run, `kill -9`) does not silently mask itself as "already running" — `daemon start` falls through to bring the cell back up, while `daemon stop` / `kill` / `restart` falls through to act on a live daemon whose persisted status lags. The probe budget is sub-second; a stale-Ready or stale-not-Ready divergence is printed on stdout before the reconciling action runs.
- `daemon start` errors when the host has not been `kuke init`-ed yet (no cell to start). Exit code non-zero with a message pointing the operator at `kuke init`.
- `daemon kill` has no grace period; this is the escape hatch for a hung daemon. Use `stop` for the graceful path.
- `daemon reset` is destructive (cell deletion + socket removal) and described in the Bootstrap & teardown section.
- `daemon recreate --kukeond-image <ref>` is the composed dev-loop rebuild verb: it tears down the existing kukeond cell (stop, delete, clear socket/pid), re-provisions it from scratch using the same cell-creation path `kuke init` exercises, and waits for the daemon to become ready. The verb does **not** bootstrap the host — it errors with `ErrHostNotInitialized` when the cell metadata is missing — and image management is out of scope (the desired image must already be in the `kuke-system` realm). Contrast with `daemon reset`, which is teardown-only; `daemon recreate` is the single-step "make kukeond fresh from the current local image" for the dev loop.
- After `daemon stop`, daemon-routed commands (anything **not** explicitly in in-process mode) fail with `dial unix /run/kukeon/kukeond.sock: connect: no such file or directory` and exit non-zero. In-process commands (the `--no-daemon`-accepting commands listed above, plus anything with `KUKEON_NO_DAEMON=true` or an explicit `--run-path`) still work for the subset of operations the in-process controller supports.
- `daemon logs` is a typed shortcut for `kuke log --realm kuke-system --space kukeon --stack kukeon kukeond`; the coordinates are wired in. Exit code 0 even when the file is empty.
- `daemon logs` reads through the daemon socket (`ReadDaemonLogs`) first and needs no root on that path; it falls back to the in-process read (root required) only when the daemon is unreachable or predates the method. The fallback behaves as before: it prints the log while the kukeond cell still reads as running (a crashed or wedged daemon) and reports "kukeond is not running" after `daemon stop`. An error the daemon itself returns is final — no fallback. `KUKEON_NO_DAEMON=true`, `--run-path`, or an explicit `--server-configuration` go straight to the in-process read.

## Realm / space / stack management

### Listing the hierarchy

**Intent.** Inspect what realms/spaces/stacks/cells/containers currently exist.

**Sequence.**

```bash
kuke get realms                                  # alias: r, realm
kuke get spaces
kuke get stacks
kuke get cells
kuke get containers --cell <name>                # filter within current scope
kuke get images                                  # cross-realm by default
kuke get image --realm <name>                    # narrow to one realm
kuke get image <ref> --realm <name>              # describe a single image (single table row)
kuke get realm <name>                            # single table row (same cols as the list)
kuke get realm <name> -o yaml                    # full spec+status
kuke get realm <name> -o json
kuke get realm <name> -o wide                    # single wide row
kuke get realms -o wide                          # default cols + NAMESPACE
```

**Invariants.**

- Exit code 0 even when the result set is empty; the CLI prints a brief "no resources found" line rather than failing.
- Table output is the default for **both lists and a single named resource** (#1323, kubectl parity): a named `kuke get <kind> <name>` renders a **single table row** with the same columns as the list view, filtered to that one element; `-o wide` renders the single wide row where the kind defines wide columns. The full document is reached via `-o yaml` / `-o json`. **Breaking UX change:** scripts that relied on a bare named get emitting YAML must switch to `-o yaml`. All behaviors are overridable via `-o {yaml,json,table,wide}`.
- After `kuke init`, `kuke get realms` lists at least `default` and `kuke-system`. `kuke get realms --no-daemon` must produce the same row set — divergence is a regression (see AGENTS.md daemon-parity guard).
- The realm default table is `NAME STATE AGE`; `-o wide` appends `NAMESPACE`. The retired `--show-controllers` flag and the `CGROUP` / `CONTROLLERS` columns are gone (epic:get) — surface `cgroupPath` / `subtreeControllers` via `-o yaml` or `-o json` when investigating.
- `kuke get realms --no-daemon` works without `sudo` when `/opt/kukeon` is readable by the `kukeon` group; this is the supported escape hatch when the daemon is down.
- `kuke get image[s]` lists across **every realm** by default; columns are `NAME REALM SIZE AGE`. `--realm <r>` narrows to one realm but keeps the `REALM` column for grep-ability. `-o wide` appends `CREATED` and `DIGEST`. `-o yaml` / `-o json` emit one `kukeonv1.ListImagesResult` per realm. With a positional `<ref>` the command renders a **single table row** by default (same `NAME REALM SIZE AGE` columns, `-o wide` appends `CREATED` / `DIGEST`); `-o yaml` / `-o json` describe the full image document; `--realm` defaults to `default` on this path.
- `kuke get image` is daemon-independent: it never routes through the kukeond RPC (#226), so the persistent `--no-daemon` on `kuke get` is a no-op for this leaf — every invocation goes in-process via the containerd socket.
- `kuke get containers --cell <name>` (and `--space <name>` / `--stack <name>`) filter **within the scope passed on the command line**. The operator must supply matching `--realm/--space/--stack` to filter into a non-default scope. When a filter returns zero rows but the named cell/space/stack exists in a different scope, the table output appends a `Hint:` line naming the realm/space/stack where it does exist, so the operator can re-run with the right flags. The hint applies to the `table` output only — `-o yaml` and `-o json` still emit an empty list, exit code 0.

### Creating a custom realm / space / stack

**Intent.** Add additional isolation tiers beyond the `default` / `default` / `default` triple installed by `kuke init`. Realms map to containerd namespaces; spaces map to CNI networks; stacks group cells within a space.

**Sequence.**

```bash
sudo kuke create realm myrealm
sudo kuke create realm myrealm --namespace custom.kukeon.io
sudo kuke create space myspace --realm myrealm
sudo kuke create stack mystack --realm myrealm --space myspace
sudo kuke create cell mycell --from-blueprint <bp> --realm myrealm --space myspace --stack mystack
```

**Invariants.**

- Exit code 0 on success. Each phase (metadata, containerd namespace, cgroup) reports `created` or `already existed`.
- Idempotent: re-running with the same arguments succeeds and reports `already existed` on every phase. The CLI does not re-create or mutate an existing object.
- A new realm's containerd namespace must be valid and must not belong to another realm (including another realm's derived `<realm>.kukeon.io`); otherwise `kuke create realm` and `kuke apply` exit non-zero, name the owning realm, and write nothing. A namespace that exists in containerd without a realm is accepted.
- `kuke create realm myrealm` does **not** create a default space/stack inside the new realm; the operator builds the inner hierarchy explicitly. (Only `kuke init` creates the `default/default/default` triple in the `default` realm.)
- Unlike realms/spaces/stacks, **cells require a source**: `kuke create cell` takes exactly one of `--image`/`--from-blueprint`/`--from-config`/`--clone` (the bare scaffold form is retired). The `--image <ref>` source synthesizes a single attachable container from a bare image ref and persists it stopped (the create-side mirror of `kuke run --image`; `--command` overrides its entrypoint, default `/bin/sh`); it is mutually exclusive with the from-\* sources and rejects `--param`/`--param-file`/`--env`. Omitting all four exits non-zero with `kuke create cell requires --image, --from-blueprint, --from-config, or --clone (use 'kuke apply -f <file>' for a full manifest)`.
- A child resource without its parent (e.g. `kuke create space x --realm does-not-exist`) errors with a parent-not-found message; exit code non-zero.

### Purging a realm / space / stack / cell

**Intent.** Remove a resource and its on-disk + in-containerd footprint with comprehensive cleanup. Distinct from `kuke delete` (deletes a single resource only when no children exist).

**Sequence.**

```bash
sudo kuke purge realm myrealm                    # refuses if children exist
sudo kuke purge realm myrealm --cascade          # drains children first
sudo kuke purge realm myrealm --force            # skip validation
sudo kuke purge cell <name> --realm r --space s --stack st
```

**Invariants.**

- Without `--cascade` or `--force`, purging a parent that still has children exits non-zero with a message naming the child count: `Use --cascade to purge them or --force to skip validation`.
- Side effect on success: realm metadata removed; containerd namespace dropped; cgroup subtree torn down; orphaned CNI resources cleaned.
- Purging the `default` realm with `--cascade` is **safe**: `/opt/kukeon/data/default` is wiped but the daemon cell (in `kuke-system`) is untouched, so the daemon stays up. Re-creating the realm restores the user-facing tree.
- Purging the `kuke-system` realm with `--cascade` **takes down the daemon** mid-RPC (it lives there). The CLI surfaces this as a connection-closed error (e.g. `Error: unexpected EOF`) on the issuing command and the daemon socket disappears. Recovery: re-run `kuke init` to rebuild the cell. Treat this as a destructive operator action — there is no in-band guard.
- `kuke purge realm kuke-system` without `--cascade` refuses cleanly (child-resources error); the daemon survives.

## Image management

Images live in **realm-scoped containerd namespaces**. `kuke image load` / `kuke image delete` / `kuke image prune` always take `--realm <name>`; the lookup runs in `<realm>.kukeon.io`. Listing and describing images moved to the `kuke get` family in #824 — see the _Listing the hierarchy_ section above for `kuke get image[s]`.

**Sequence.**

```bash
sudo kuke image load --realm default <tarball.tar>
sudo kuke image load --realm default -                          # stdin
sudo kuke image load --realm kuke-system --from-docker <ref>    # docker save | load
kuke get images                                                 # cross-realm listing
kuke get image --realm default                                  # narrow to one realm
kuke get image <ref> --realm default -o yaml                    # describe a single image
sudo kuke image delete --realm default <ref>                    # alias: rm, remove
sudo kuke image prune --realm kuke-system                       # reclaim dangling layers + orphaned leases
```

**Invariants.**

- Exit code 0 on successful load; the loaded image is then visible in `kuke get image --realm <same>` (and in the cross-realm `kuke get images` default).
- The positional tarball argument and `--from-docker` are mutually exclusive.
- `--from-docker <ref>` shells out to `docker save`; if the docker daemon is unreachable or the ref is unknown, the command exits non-zero with the docker error surfaced (e.g. `No such image`).
- `kuke get image --realm <r>` exits 0 even when the namespace is empty; the CLI prints a `No images found.` line rather than failing.
- `kuke image delete --realm <r> <missing-ref>` exits non-zero with an `image not found` message that names the realm and ref.
- `kuke image prune --realm <r>` releases the orphaned containerd leases (buildkit temporaries, `gc.flat` variants, pull leases) pinning dangling image layers, then a synchronous GC sweep reclaims the now-unreferenced content blobs and committed snapshots. Tagged images (protected by the image metadata GC root) and the snapshots backing live cells (leases backing a live container's snapshot are retained) are left untouched. It takes no positional args and is idempotent — a second run on a clean realm releases nothing and exits 0. Reports the count of leases released vs. retained. It also removes the realm's kukebuild cache directory (`/var/lib/kukebuild/<namespace>`), whose records point at the snapshots the released leases held, and prints a line when it does; the next `kuke build` into the realm runs uncached instead of failing with `parent snapshot ... does not exist` (#1705).
- `kuke image *` and `kuke get image` are daemon-independent by design (#217, #226): they wrap containerd's image API directly in-process. There is no "with daemon" mode — kukeond serves only a read-only `ListImages` / `GetImage` pair, used by the `kuke serve` web UI (#1406), and never the CLI's load/delete/prune paths — and `--no-daemon` is not accepted on `kuke image *` commands after #222 (it is a silent no-op on `kuke get image`, inherited from the persistent `kuke get` flag).
- `kuke image load` writes to containerd's content store and must run as root; it fails fast with a friendly `must run as root` error under non-root euid rather than letting containerd surface an opaque EACCES later. `kuke get image` and `kuke image delete` do not impose their own UID gate — they fail with whatever containerd returns if the socket is unreachable.
- The dev-loop pattern is `sudo kuke image load --from-docker kukeon-local:dev --realm kuke-system`; the image lands in containerd before `kuke init` brings up the daemon, which is fine because image operations never go through `kukeond`.

## Workload lifecycle

A **cell** is the smallest scheduled unit. `kuke run` (the fused docker-model verb: create? + start + attach) and `kuke apply` (multi-document, declarative) are the two entry points; `kuke create cell` is the un-fused create-only primitive.

### Run a one-off cell

**Intent.** Start an existing cell and attach to its attachable terminal, or create + start + attach a fresh cell in one shot. The fused create+start+attach form mirrors `docker run`; the un-fused split is `kuke create cell` + `kuke start` + `kuke attach`.

**Sequence.**

```bash
sudo kuke run <cell>                                                     # start + attach an existing cell
sudo kuke run <cell> -d                                                  # start without attaching
sudo kuke run -f docs/examples/hello-world.yaml                          # create-or-attach by metadata.name, then attach
sudo kuke run -f docs/examples/hello-world.yaml -d                       # same, detach after start
sudo kuke run -f - < spec.yaml                                           # stdin
sudo kuke run -f spec.yaml --rm                                          # auto-delete after exit
sudo kuke run --from-blueprint <bp> --param KEY=VAL                      # create+start+attach a fresh <prefix>-<6hex> cell from a Blueprint
sudo kuke run --from-blueprint <bp> --param KEY=VAL --name custom        # same, pin cell name "custom"
sudo kuke run --from-config <cfg>                                        # create+start+attach a fresh cell from a CellConfig (no values flags)
sudo kuke run --from-config <cfg> --env KEY=VAL --name custom            # same, persisted per-cell env override + pinned name
sudo kuke create cell <name> --from-config <cfg> --dry-run --explain     # preview the daemon render + the origin of every merged value
sudo kuke run --clone <cell>                                             # fork an existing cell's recipe into a fresh <prefix>-<6hex> cell
sudo kuke run --clone <cell> --name custom                               # same, pinned name
sudo kuke run --image docker.io/library/alpine:3                         # synthesize+create+start+attach a single-container cell from an image ref
sudo kuke run --image docker.io/library/alpine:3 --name my-first         # same, pinned name
sudo kuke run --image docker.io/library/alpine:3 --command /bin/bash     # same, override the synthesized container's entrypoint
```

**Invariants.**

- Exit code 0 once the cell is started (after create on the fused / `-f` paths) and, in attach mode, the attach loop has exited cleanly.
- Side effect on success: the cell appears in `kuke get cells` in the `Ready` state with metadata under `/opt/kukeon/data/<realm>/<space>/<stack>/<cell>/_metadata.json`.
- **Exactly one source is required:** the `<cell>` positional, `-f/--file`, `--image`, or one of `--from-blueprint`/`--from-config`/`--clone`. They are mutually exclusive at parse time; missing all of them exits non-zero with `a source is required: <cell> (start an existing cell), -f/--file, --image, or --from-blueprint/--from-config/--clone (create+start+attach a new one)`.
- `kuke run <cell>` is the start+attach-existing path. The cell must already exist; a missing name exits non-zero with a pointer at `kuke create cell` / `kuke run --from-...`. The transition follows the live state: a Stopped (operator stop/kill), Exited (clean self-exit, #1267), Error (workload crash), Failed (kukeon bring-up fault) or Degraded (a live cell whose non-root workload is down or restarting, #1318) cell is started then attached — all five states are operator-restartable without a delete (#1268); a Ready cell is attached as a no-op; a genuinely-unrecoverable / mid-transition cell (`Pending`, `Unknown`) is refused with a `kuke delete cell <name>` pointer.
- `kuke run -f` is **create-or-attach keyed by `metadata.name`**. Against a cell whose on-disk spec matches the file, the runtime state selects the transition:
  - **No live cell** → create the cell, start its containers, attach.
  - **Ready** → no-op summary (no re-create), then attach.
  - **Stopped / Exited / Error / Failed / Degraded** → `StartCell`, then attach. All five states are operator-restartable without a delete (#1268): Stopped (operator stop/kill) and Exited (clean self-exit, #1267) re-run from their intact container records (no re-create); Error (the #1267 workload-crash terminal, a non-zero workload exit whose sticky root container is still live), Failed (kukeon's own bring-up fault) and Degraded (a live cell whose non-root workload is down or restarting, #1318) are routed by the daemon's `StartCell` through a recreate-style recovery (stop → recreate containers → start, including the leftover root) so a crashed, half-created or degraded cell recovers without delete-then-recreate (#1274). The live start+attach converges once the CNI duplicate-allocation fix (#630) lands.
  - **Pending / Unknown** → refused with `cell "<name>" exists in <state> state; delete it with \`kuke delete cell <name>\` before re-running`. Exit code non-zero. `run` does not reconcile a genuinely-unrecoverable / mid-transition cell in place.
- Re-running `kuke run -f` against an existing cell whose on-disk spec **diverges** from the file defaults to **warn-and-attach** (post-#986): a one-line `notice: cell "<name>" is OutOfSync with on-disk spec (diverging: ...); attaching to current live state — use \`kuke apply -f\` to update`is written to stderr and the operator is dropped into the live cell.`kuke run`itself never mutates the cell on either path. Pass`--require-synced` to opt into the pre-#986 refusal (`live cell "<name>" spec differs from on-disk spec (...) — refusing to attach (--require-synced); use \`kuke apply -f\` to update`, exit non-zero) for CI/scripted callers that want a hard fail on drift. `--require-synced`is a`-f`-only knob — the fused `--from-\*`paths always materialise a fresh cell (refuse on`--name` collision rather than diverge), and the existing-cell positional has no source to compare against.
- `kuke run --from-blueprint`/`--from-config`/`--clone` is the **fused create+start+attach** form. The create half delegates to `cell.Materialize` — the same function `kuke create cell --from-...` runs — so the produced CellDoc is identical to `kuke create cell --from-...` followed by `kuke start`. On `--from-config` (and a Config-lineage `--clone`) the client never renders the Config itself: kukeond renders it through the same `CreateCellFromConfig` / `PreviewCellFromConfig` RPCs `kuke create cell --from-config` and the web UI use, merging the Realm → Space → Stack `spec.defaults` (#1418). The materialised cell is then created and started in one step (where `kuke create cell` would leave it stopped) and attached. The cell name is `--name X` if given, else a generated `<prefix>-<6hex>` (24 bits of entropy makes in-realm collisions statistically negligible). A `--name X` collision against a live cell exits non-zero with a `kuke run <cell>` pointer for the start+attach-existing path. No divergent-spec check applies on this path — every invocation either materialises a fresh cell or refuses on `--name` collision.
- `kuke run --image <ref>` (epic:first-run #1244) is the **imperative single-image** create source — the quick-start path. It synthesizes a minimal one-container `CellDoc` in-process (the container runs `<ref>`, `attachable: true`, entrypoint `/bin/sh` overridable via `--command`; the runner synthesizes the root container at create time), then create+start+attaches it exactly like the fused paths. Unlike `--from-*`, the synthesis is in-process (`cell.SynthesizeFromImage`) rather than resolved from a daemon-stored binding, so no Blueprint/Config lookup occurs. The cell name is `--name X` if given, else a generated `<prefix>-<6hex>` whose prefix is derived from the image's short name (`docker.io/library/alpine:3` → `alpine-<6hex>`). A `--name X` collision against a live cell exits non-zero with the same `kuke run <cell>` / `kuke delete cell <cell>` pointer the fused paths emit. The `<cell>` positional is rejected with `--image` (it names an existing cell) — the error points the operator at `--name`.
- `--name` is **only** valid with `--image`/`--from-blueprint`/`--from-config`/`--clone`. Rejected with the `<cell>` positional (the positional IS the cell name) and with `-f` (where `metadata.name` is authoritative). `--command` is **only** valid with `--image`. `--param`/`--param-file` are **only** valid with `--from-blueprint`; rejected with `--from-config` (the Config carries its own `spec.values` — edit the Config instead), with `--image`, and with the `<cell>` positional / `-f`.
- `--env` carries **dual semantics by source path** (the same flag, different effects):
  - On the `<cell>` positional and `-f` paths it is **transport-only runtime injection** (`Spec.RuntimeEnv`, #834): repeatable `KEY=VALUE` entries are merged into the OCI process env of the cell's attachable container at start time (picked by the same precedence as `kuke attach`: `tty.default` > first `attachable: true` non-root). The injected entries do **not** persist into the cell metadata, so a later `kuke run <cell>` without `--env` does not trip the divergent-spec check on the prior injection. Empty value (`KEY=`) is allowed; missing `=` is rejected; a KEY supplied twice with different values is rejected rather than silently last-wins. A KEY that collides with an entry in the attachable container's spec env overrides the spec value. Each start refreshes this environment, including when reusing an existing container: a later start without `--env` restores authored/image defaults and removes previous runtime-only additions while preserving the writable overlay (#1369). New runtime records capture the original image defaults at creation, so moving or deleting the image tag does not change those defaults on reuse. For older records without that capture, the existing OCI env becomes the compatibility baseline; authored/current invocation values still take precedence, but unidentified historical runtime-only additions can remain until the cell is recreated.
  - On the `--from-config` and `--clone` paths it is the **persisted per-cell override** (`Spec.Provenance.EnvOverrides`, #1023) baked into the materialised CellDoc — symmetric with `kuke create cell --from-config --env`. The override survives re-resolution from provenance (P5) and `kuke restart`'s daemon-side reconcile (P7). Rejected with `--from-blueprint` (`--param` is the render-time knob for Blueprints; `--env` rejection enforces source/knob symmetry — see `cell.ValidateOverrideSymmetry`).
- `kuke run --clone <cell>` (P4 / #1092) forks an existing cell's _recipe_ — the materialised `CellDoc` — into a fresh `<prefix>-<6hex>` cell. The clone copies the source's container spec, scope, and provenance binding (the cell stays tied to its original Blueprint/Config for re-resolution); it does **not** copy the source's runtime overlay filesystem.
- The bare-positional `<config>` source kind, `-b/--blueprint`, `--new`, the old boolean `--clone`, and `--reuse` have all been retired (epic:cell-identity #1025). Invoking any of `-b`/`--blueprint`/`--new` now errors with cobra's `unknown flag` message. The fused path's value-bearing `--clone <cell>` is a distinct operation and the only `--clone` shape that exists.
- `--container` is only valid in attach mode; passing both `--container` and `-d/--detach` exits non-zero.
- `--rm` is processed by `kukeond`'s reconcile loop. `kuke run` is daemon-only after #566 — `KUKEON_NO_DAEMON=true` and `--run-path` promotion no longer reach an in-process branch for workload verbs, so `--rm` and `--run-path` are not mutually exclusive on `kuke run`. Cleanup latency is bounded by the daemon's reconcile interval (default 30s), not real-time.
- A clean `^]^]` detach in attach mode does **not** trigger `--rm` cleanup; the cell stays alive for re-attach. Only workload termination, peer hangup, or an unrecoverable controller error fires cleanup.
- `--rm` cleanup fires only on a **clean** workload exit (the cell settles `Exited`, #1267 — the reconciler-derived clean self-exit terminal; never `Stopped`, which is reserved for operator stop/kill). A workload that exits non-zero / crashes settles the cell `Error` (#1206 introduced the exit-code split; #1267 renamed the workload-crash terminal from `Failed` to `Error` and reserved `Failed` for kukeon's own bring-up faults). `Error` is excluded from auto-delete — the crashed cell is preserved with its exit code/signal in `reason`/`message` so the failure can be inspected, and is cleaned up with an explicit `kuke delete cell`.
- `kuke run -f /missing.yaml` exits non-zero with a `failed to open file` error.
- A reference to an unavailable image surfaces the containerd resolver error verbatim (e.g. `pull access denied, repository does not exist or may require authorization`) and exits non-zero; the half-created cell may need `kuke purge cell` to clean up.

### Apply (declarative, multi-document)

**Intent.** Reconcile a set of resources defined in a multi-document YAML stream to match the file. Updates existing resources where `kuke run` would refuse.

**Sequence.**

```bash
sudo kuke apply -f manifest.yaml          # supports `---`-separated multi-doc
sudo kuke apply -f -                      # stdin
sudo kuke apply -f manifest.yaml -o json
```

**Invariants.**

- Exit code 0 on success.
- A non-existent file exits non-zero with `failed to open file`.
- `apply` updates a divergent existing cell (e.g. after `kuke kill` left the root container missing) and reports `Cell <name>: updated` with a per-component summary. `kuke run -f` against the same divergent state warn-and-attaches by default (post-#986; pre-#986 default and post-#986 `--require-synced` opt-in refuse) — `run` is a read-and-attach verb, never an update verb.
- `apply` of an unchanged spec retries a cell that is `Failed` because kukeon could not bring it up (#1839). Reason `CreateCellFailed`: the half-provisioned cell is deleted, then created and started again. Reason `StartCellFailed`: the cell is started again. Either reports `Cell <name>: updated`. If the cause (e.g. a `secretRef` to a Secret that does not exist yet) is still there, the retry fails again and `apply` exits non-zero with the new error. Any other `Failed` reason and `Error` (a workload crash) are not retried: `apply` exits non-zero with `cell reconciled to Failed state`.

### Secrets (`kind: Secret`)

**Intent.** Store a named, scoped, daemon-managed credential, read it back, and reference it from a container (`ContainerSecret.secretRef`). The existing `containers[].secrets[].fromFile` / `fromEnv` sources are unaffected and stay supported.

**Sequence.**

```bash
sudo kuke apply -f secret.yaml
kuke get secret anthropic-token --realm kuke-system -o yaml     # the whole document, material included
kuke get secret anthropic-token --realm kuke-system -o yaml | sudo kuke apply -f -   # re-applies unchanged
```

```yaml
apiVersion: v1beta1
kind: Secret
metadata:
  name: anthropic-token
  realm: kuke-system # scope coordinates; deepest non-empty wins
  # space: team-a               # optional — space-scoped
  # stack: web                  # optional — stack-scoped (requires space)
  # cell: api                   # optional — cell-scoped (requires stack)
spec:
  data: <bytes> # printed only by a named `kuke get secret <name> -o yaml|json`
```

**Storage layout.** The daemon writes the bytes to a root-owned file under the scope's metadata tree:

```
<runPath>/data/<realm>/_secrets/<name>                         # realm-scoped
<runPath>/data/<realm>/<space>/_secrets/<name>                 # space-scoped
<runPath>/data/<realm>/<space>/<stack>/_secrets/<name>         # stack-scoped
<runPath>/data/<realm>/<space>/<stack>/<cell>/_secrets/<name>  # cell-scoped
```

The `_` prefix keeps kukeon's entries apart from child scopes; see [Storage layout → Kukeon's entries and child scopes](site/architecture/storage-layout.md#kukeons-entries-and-child-scopes).

The `_secrets/` directory is `0700` and each secret file is `0600`, both owned by root — stricter than the `0o2750` setgid metadata directories, so the `kuke` group cannot read secret material. Nesting `_secrets/` inside the scope's metadata directory means the same teardown that reclaims a scope (`kuke purge` / `kuke delete`, which `rm -rf` the scope dir) reclaims its secrets too. No crypto-at-rest in v1 — this matches kubelet's default file-backed secret model.

**Invariants.**

- Exit code 0 on success; the result reports `created` on the first apply of a name and `updated` on re-apply (write-through — the daemon overwrites without reading the prior bytes back to diff them).
- `metadata.name` and `metadata.realm` are required. A deeper scope coordinate requires every shallower one (a `cell`-scoped secret must also name its `stack` and `space`); a gap exits non-zero.
- `spec.data` is required and must be non-empty; an empty `data` exits non-zero.
- The scope must already exist — apply does **not** auto-create a missing realm/space/stack/cell for a secret (unlike the hierarchy reconcilers). An unreachable scope exits non-zero with a `scope does not exist` message.
- `kuke get secret <name> -o yaml` and `-o json` print the full document including `spec.data` (or `spec.basicAuth` / `spec.sshKey`), through the daemon and with `--no-daemon`; the output re-applies unchanged with `kuke apply -f -` (#1652). Every member of the `kukeon` group can therefore read every secret through the daemon, although the files stay root-only.
- A named table or wide row, every `kuke get secrets` list in any format, and every web API response carry no material. Neither does any apply output, daemon log, or audit trail.
- Against a kukeond that predates the read, a named `-o yaml|json` exits non-zero with an error saying kukeond must be upgraded, not a raw RPC error.

### Git credentials (typed secrets)

**Intent.** Let a cell clone, push and sign with a stored credential — no host `~/.ssh` mount, no token in env or URL. Full guide: [`docs/site/guides/git-credentials.md`](site/guides/git-credentials.md).

**Sequence.**

```bash
# 1. store the credential (ssh-key or basic-auth)
sudo kuke create secret git-ssh --realm default --type ssh-key --from-file ~/.ssh/id_ed25519
printf %s "$TOKEN" | sudo kuke create secret forge-https --realm default \
    --type basic-auth --username dev-bot --token-stdin

# 2. bind it as the default identity of a scope (Realm / Space / Stack spec.defaults.git),
#    or on one CellConfig (spec.git), or on one repo (repos.<slot>.git)
sudo kuke apply -f stack-with-git-defaults.yaml

# 3. check what a cell would use, without starting it
sudo kuke create cell probe --from-config dev-claude --dry-run --explain
```

**Invariants.**

- `--type` is `opaque` (default), `basic-auth` or `ssh-key`. `basic-auth` needs `--username` and exactly one of `--password-stdin` / `--token-stdin` / `--from-file` / `--token-file`; `ssh-key` needs `--from-file <private key>`. A flag belonging to another type exits non-zero.
- `kuke get secrets` shows `TYPE` and `CONNECTOR` columns. No log line, apply result, list, table row or web UI response prints a secret's material — for any type; only a named `kuke get secret <name> -o yaml|json` does.
- A typed secret is consumed only through a `git` block. Referencing one from `containers[].secrets[]` fails the cell create; referencing an `opaque` secret as a git credential fails it too. Both errors name the secret and the expected type, never its content.
- A secret referenced by a cell's git credentials or signing config cannot be deleted while that cell exists (same in-use guard as `secrets[]`).
- The git identity is rendered as a container-global gitconfig (`GIT_CONFIG_SYSTEM`), not as `GIT_AUTHOR_*` / `GIT_CONFIG_*` env, so a repository's local config and a per-repo `git` block override it. Cells created before this change keep their env rendering until recreated.
- The remote transport follows the credential bound to the host: `ssh-key` → SSH, `basic-auth` → HTTPS, regardless of how the repo URL is written.
- Host keys are strict by default: the secret's pinned `knownHosts`, else the built-in `github.com` / `gitlab.com` / `bitbucket.org` keys. `hostKeyPolicy: accept-new` is opt-in per credential. A repo with no credential is cloned with the same strict policy plus the image's own `~/.ssh/known_hosts`.
- An encrypted private key without a stored passphrase fails the cell create with a message naming the secret. With one, the key is served from a per-container `ssh-agent` and never written decrypted.
- `--dry-run --explain` lists per repo the effective author, committer, credential (secret name + type) and signing key, each with the level that set it (`realm`, `space`, `stack`, `config`).

### Connectors and identities

**Intent.** Store a credential once, pick it by name for a team, a Config or one cell, and replace it in one place. Concept and catalog: [`docs/site/concepts/connectors.md`](site/concepts/connectors.md).

**Sequence.**

```bash
# 1. store an identity: a Secret tagged with its connector
sudo kuke create secret work-github --connector github --from-file ./token
sudo kuke create secret bot-key --connector git --type ssh-key --from-file ~/.ssh/id_ed25519 \
    --author 'Dev Bot <bot@example.com>' --hosts github.com --sign commits,tags

# 2. make it the default of a scope (Realm / Space / Stack spec.defaults.secrets.<slot>,
#    spec.defaults.git.identityRef), or name it for a team under `connectors`
sudo kuke apply -f realm-with-defaults.yaml

# 3. see how every Config resolves, and what is missing
sudo kuke get configs -o wide

# 4. use another identity for one cell
sudo kuke create cell --from-config team-dev-claude --connector github=other-github

# 5. use another method for one cell (the Config stays on its own)
sudo kuke create cell --from-config team-dev-codex --connector-method codex=api-key --connector codex=my-openai-key
```

**Invariants.**

- `--connector <name>` on `kuke create secret` validates the secret against that connector: an unknown connector, a type the connector does not accept, an unknown identity field, a missing required field or a value that does not read as its declared type exits non-zero and stores nothing. An identity field without `--connector` exits non-zero.
- `kuke get secrets` shows `TYPE` and `CONNECTOR`; `-o wide` adds the readable `IDENTITY` fields. No list, table row, log line or error carries secret material; a named `kuke get secret <name> -o yaml|json` prints it.
- The identity of a connector resolves per cell as: `--connector` override > the Config's fill > Stack default > Space default > Realm default. A Config that chose no identity has no fill, so changing a default changes its next cell with no re-apply of the Config.
- `kuke get configs -o wide` prints a `CONNECTORS` column (`github=work-github (realm)`, `claude=manual`, `github=MISSING`); `-o yaml` carries the same resolution in `status.connectors`.
- A Config whose required connector resolves to no identity cannot be previewed (`--dry-run`) or created: the command exits non-zero with an error naming the connector. A named identity that is missing, tagged for another connector or of a type the connector does not accept exits non-zero too, also for an optional connector.
- A Config that enables two components of one group (two ways to authenticate one harness) is rejected at apply.
- `--connector <connector>=<secret>[@realm[/space[/stack]]]` is valid with `--from-config` only (`kuke create cell`, `kuke run`). A connector the Config does not require exits non-zero. The override is recorded in `spec.provenance.connectorOverrides` and is used again by `kuke restart`, a reconcile-driven recreate and `--clone`.
- `--connector-method <connector>=<method>` is valid with `--from-config` only (`kuke create cell`, `kuke run`). It enables that method's blueprint component in place of the one the Config enables, without changing the Config. A connector the blueprint declares no methods for, or an unknown method, exits non-zero naming the valid choices. The method's identity resolves as for any method (`--connector` > the Config's fill > Stack > Space > Realm); none resolving exits non-zero naming the connector. The choice is recorded in `spec.provenance.connectorMethods` and is used again by `kuke restart`, a reconcile-driven recreate and `--clone`.
- `git.identityRef` (scope defaults, a Config's `git`, a repo fill's `git`) is expanded by the daemon into author, committer, credentials and signing; fields written next to it win. A cell document or blueprint container that carries `git.identityRef` is rejected.
- `kuke create registry-credential` stores the credential as a `basic-auth` Secret of the realm and binds the server to it with `secretRef`; re-running it for the same server rotates the Secret in place. A realm's registry entry names its Secret with a required `secretRef`; an entry with `username` or `password` is rejected, so `kuke get realm -o yaml|json` carries no registry password.
- The git connector accepts `ssh-key`, `basic-auth` and `opaque`. An `opaque` git identity is author-only: `author` is required, and `hosts`, `sign` and `allowedSignersRef` exit non-zero. `kuke create secret --connector git` without `--type` and without `--from-file` creates one; with `--from-file` it exits non-zero asking for `--type`. An author-only identity given `--from-literal` or `--from-file` exits non-zero with `an author-only git identity stores no value; use --type ssh-key for a key`. A cell whose git identity is author-only gets author and committer, no credential and no signing.

### Login identities (`kuke connector login`)

**Intent.** Keep a harness login in a named, listed Volume; create one and log in to it without a role cell; point a Config or one cell at it; and run token-authenticated cells with or without a state volume. Concept: [`docs/site/concepts/connectors.md`](site/concepts/connectors.md#login-identities).

```bash
# 1. create a login identity and log in: an identity cell, attached, deleted on exit
kuke connector login claude personal-max

# 2. see it, with its status and the Configs using it
kuke connector list
kuke get volumes -o wide

# 3. create one without logging in, or tag an existing state volume
sudo kuke create volume personal-max --connector claude

# 4. start one cell on it
sudo kuke create cell --from-config team-dev-claude --connector claude=personal-max

# 5. a token-method cell with no state volume
sudo kuke run -c team-pm-claude --state ephemeral
```

**Invariants.**

- A Volume has a readable `spec.connector`, `spec.method` and `spec.loginMarker`; `kuke get volume <v> -o yaml` and `kuke get volumes -o wide` (`CONNECTOR`, `METHOD`, `LOGIN`) show them. A method or marker without a connector, and a marker that is not a path inside the volume, exit non-zero on `kuke apply` and `kuke create volume`.
- Starting a cell from a Config that uses a `manual` method tags its state Volume with the connector, method and marker — when the start creates the Volume and when it already existed untagged. An ensure mount never resets an existing Volume's reclaim policy or tag.
- A Volume tagged for one connector is refused as the state volume of another: the cell is not created, and the error names both connectors.
- `kuke connector list` lists every login identity with `TYPE login`, its scope, `STATUS` (`logged in` / `empty`, `-` when unknown) and `USED BY`. A state volume a Config logs in through is listed before any cell start has tagged it.
- The status is the existence of the marker the connector declares (`login.marker` in `connector.yaml`). kukeond stats it and never opens it; no command output, error or web UI response carries the content of a login.
- `kuke connector login CONNECTOR [NAME]` creates the Volume when missing (tagged, `reclaimPolicy: Retain`), starts an identity cell that mounts only that Volume and runs `login.command`, attaches, and deletes the cell when the session ends; it then prints the identity's status. It works on a realm with no team, and on a team's own `<team>-<role>-<harness>-state`. The identity cell has no role, repos, secrets or other connector.
- `kuke connector login` exits non-zero when the identity is still `empty` after the session, for a connector with no login method, for a Volume tagged for another connector, and for an existing untagged Volume no Config logs in through.
- A second `kuke connector login` on an identity whose session is still running attaches to it and starts no second cell. Detaching (`^]^]`) leaves the cell running.
- `--connector <connector>=<volume>[@realm[/space[/stack]]]` on `kuke create cell --from-config` / `kuke run -c` is accepted when the cell's method keeps a login: that Volume becomes the cell's state volume (a name without a scope is realm-scoped). It is recorded in `spec.provenance.connectorVolumes` and used again by `kuke restart`, a reconcile-driven recreate and `--clone`. A missing Volume or one tagged for another connector exits non-zero before anything is created.
- Binding a login identity that Configs of another `kukeon.io/role` already use exits non-zero with an error naming both roles: `kuke apply` of a Config that names it as its state volume through a login method (nothing is stored, and the role already using it keeps creating cells), and `--connector <connector>=<volume>` on a cell. Configs of the same role, and Configs without a role label, may share one.
- `spec.state` on a Config, `connectors.<name>.state` in a team declaration and `--state` on a cell choose `persistent` (default) or `ephemeral` harness state. An `ephemeral` cell mounts no state Volume and starts authenticated from its Secret. `--state` is valid with `--from-config` only and is recorded in `spec.provenance.state`. Existing Configs render unchanged.
- `ephemeral` with a method that keeps its login in the state volume exits non-zero, on `kuke apply` of the Config, at composition of the team and at cell creation, with an error saying the login would not survive the cell.
- `kuke get configs -o wide` shows, per harness connector, the identity and the state: `claude=manual [<volume>, logged in]`, `claude=<secret> (realm) [state <volume>]`, `[state ephemeral]`.
- Team state volume names (`<team>-<role>-<harness>-state`) do not change, and a declaration that sets neither `identity` (for a login) nor `state` renders the same Config values as before.

### Host login identities (`kuke connector link`)

**Intent.** Use the login a harness already keeps on the daemon's host (`~/.claude`, `~/.codex`) as a login identity, without copying it, for the roles that declare they can share it. Concept: [`docs/site/concepts/connectors.md`](site/concepts/connectors.md#host-login-identities).

```bash
# 1. link the invoking user's ~/.claude (under sudo: the sudo user's), after the access warning
sudo kuke connector link claude

# 2. a non-default folder, non-interactively
sudo kuke connector link codex codex-work --path /home/me/.codex-work --yes

# 3. see it: TYPE host-login, its folder, and its login read from the folder
kuke connector list

# 4. start one cell of a role that declares spec.hostIdentity on it
sudo kuke run -c kuke-majordomo-claude --connector claude=host-claude
```

**Invariants.**

- `kuke connector link` refuses, and creates nothing, when the folder holds no login of the connector's kind (an empty folder, an invalid file, a Codex API-key login, a login kept in the system keyring), when a root-owned folder is named, when kuke does not run on the daemon's host, when the connector's definition has no `host:` block, and when kuke runs as root outside sudo, or under a sudo whose `SUDO_USER` and `SUDO_UID` disagree, without `--path`.
- Without a terminal it exits non-zero unless `--yes` is given; at a prompt anything but `yes`/`y` creates nothing. No output or error carries a credential.
- The Volume it creates carries `spec.hostPath`, `spec.hostUID` (the folder's owner), `reclaimPolicy: Retain`, `spec.connector` and `spec.method: manual`, and kukeon keeps no directory of its own for it. Linking the same folder under the same name again changes nothing.
- kukeon never creates, chmods, chowns or deletes the folder: on link, on cell create and start, and on `kuke delete volume`, every purge level, `kuke daemon reset --purge-system` and `kuke uninstall`.
- `spec.hostPath` and `spec.hostUID` are immutable through `kuke apply`, `kuke create volume` and the web UI; turning a standalone Volume into a host one, or back, exits non-zero.
- A host login identity is used only by a Config whose role declares `spec.hostIdentity` (`kukeon.io/host-identity: "true"`), however it is selected: a team or role choice (refused at composition), a Config's `STATE_VOLUME*` (refused on `kuke apply`), `--connector` on a cell and a hand-written mount (refused before the cell is created). A Config without a role is refused. The identity cell of `kuke connector login` may mount it.
- A cell mounting it that runs as root or as another user than `spec.hostUID` is refused at container create, read-only mounts included, and its container is removed.
- `CLEAN_SKILLS` derives `false` on a host login identity; an explicit `true` is kept with a warning. A cell moved to one by `--connector` takes only its own `--param CLEAN_SKILLS`.
- `kuke connector list` and the web UI report its login `logged in` / `empty` when they run on the daemon's host and `unknown` otherwise; `unknown` never blocks a cell. `kuke connector login` on it warns that the host's login changes.

### Importing a git identity (`kuke connector`)

**Intent.** Store the operator's own SSH key and gitconfig author as one git identity, and make it the default every team cell uses. Reference: [`docs/site/cli/kuke-connector.md`](site/cli/kuke-connector.md).

**Sequence.**

```bash
# 1. preview: nothing stored, no daemon call
kuke connector import git --dry-run

# 2. store it and make it the default of realm default
kuke connector import git --default

# 3. inspect identities and Realm defaults
kuke connector list

# 4. point the Realm default elsewhere, or remove it
kuke connector default git other-key@default
kuke connector default git --clear
```

**Invariants.**

- `import git` reads the home directory and global git configuration of the user running it. The key is `--key`, else the key `user.signingkey` names, else the first of `~/.ssh/id_ed25519`, `id_ecdsa`, `id_rsa`.
- With a key it stores an `ssh-key` Secret (default `git-ssh`, realm `default`) tagged `git` with `author`, `committer`, `hosts` (default `github.com`) and — only when `commit.gpgsign` / `tag.gpgsign` is set and `user.signingkey` names that same key — `sign`. A GPG or other SSH signing key leaves `sign` unset and prints a note. `gpg.ssh.allowedSignersFile` is stored as `git-allowed-signers` and named in `allowedSignersRef`.
- Without a key and without `--key` it stores an `opaque` author-only identity `git-author` and says so. Neither a key nor an author exits non-zero naming both. A missing explicit `--key`, an unreadable key, or an encrypted key without `--passphrase-file` exits non-zero.
- Rerunning updates the Secrets in place (`updated`); the first run reports `created`.
- `--default` sets the Realm `spec.defaults.git.identityRef` to the imported identity, replacing any existing Realm git default, and prints the old and new (`(was none)` / `(replaces …)`). Without it the command prints the `kuke connector default git …` line to run.
- `--dry-run` prints `Dry run: nothing is stored.`, the home, the Secret, the key path and the identity fields, and exits 0 without contacting the daemon.
- `kuke connector default` refuses a Secret that does not exist or is not an identity of the connector; `--clear` takes no identity; a connector with several methods needs `--method`.
- No `kuke connector` output, error or web UI response carries key material. The web UI's Import from this machine (`POST /api/connectors/git/import`) runs the same import as the user running `kuke serve`, and refuses key paths outside that user's home directory.
- `kuke team init` and `kuke create team` never import or store a git identity. When a team clones a source over SSH that states no credential, and no Realm, Space or Stack default and no Config names a git identity, they print `no git identity is set; run kuke connector import git --default`.
- A `TeamDefaults` document with `spec.git` is rejected with `spec.git was removed; store your git identity with kuke connector import git --default`.

### Agent teams (`kuke team`, `kuke create team`, `kuke create source`)

**Intent.** Compose agent teams from roles and harnesses, keep their declarations and the repositories they read in kukeond, and change them from the CLI or the web UI. Concept: [`docs/site/concepts/team.md`](site/concepts/team.md).

**Sequence.**

```bash
# 1. the system teams kuke (majordomo) and default (agent templates), the kukeon Source and the realm's first TeamDefaults
kuke team init
kuke get sources

# 1b. the installed harness Blueprints, and rendering one again from a branch
kuke get blueprints
kuke harness update claude --ref my-branch --dry-run

# 2. store a role source and pick default roles
kuke create source agents --url github.com/eminwux/agents
kuke source show agents
kuke team defaults set --role agents:dev --role pm=agents:pm

# 3. preview, then create a project team (its kuketeam.yaml is read from the fetched revision)
kuke create team web --source git@github.com:acme/web --dry-run
kuke create team web --source git@github.com:acme/web

# 4. inspect, edit, recompose, export
kuke get teams
kuke get team web -o yaml > web.yaml
kuke team apply -f web.yaml
kuke team apply web
kuke team update web --dry-run
kuke team update web
kuke team export web > kuketeam.yaml

# 5. delete
kuke delete team web
kuke delete source web
```

**Invariants.**

- `Source`, `Team` and `TeamDefaults` are realm-scoped `v1beta1` kinds stored by kukeond under the realm's metadata tree (`_sources/`, `_teams/`, `_team-defaults/`). They survive a daemon restart and are deleted with the realm. A realm holds at most one `TeamDefaults`, named `default`. A list omitted or written as `[]` round-trips unchanged through apply and get. Team names are unique across realms.
- A `Source` has a valid name other than `project`, an address that passes the address check, and exactly one of `branch`, `tag`, `commit`; otherwise kukeond rejects it with `invalid source document`. `kuke get sources` lists name, address, ref and identity; `kuke get source NAME -o yaml` prints the stored document.
- A `TeamDefaults` with `spec.defaults.sources` is rejected and names `kuke create source`. A Team whose `spec.sources` entries or `spec.projectSource` carry `url` or `git` is rejected by kukeond; a declaration's entry with `url` is a definition that `kuke` stores as a Source (unless one of that name is) before storing the Team with references.
- A definition whose stored Source of the same name is another repository exits non-zero before anything is written; the error names both addresses and `source: NAME`. Addresses that differ only in transport, user or `.git` are the same repository.
- A role's source resolves to the team's alias, else the stored Source of that name; the ref is the entry's, else the Source's. A harness is the name of an installed harness Blueprint: an entry with `source` or `path`, and `--harness NAME=SOURCE:PATH`, are rejected with an error that says to list the name; a name that is not installed exits non-zero before any write, naming it and listing the installed harnesses; `shell` as a team or default harness, in a role entry, or in `kuke team defaults set --harness` is rejected with `shell is not a role harness`. A role's source without `clonePath` is cloned at `/home/user/<alias>`, the project at `/home/user/<team>`.
- kukeond stores a `Team` only in the team apply that carries the documents composed from it, and only when every one of them applied. A `Team` document sent on its own exits non-zero with a message naming `kuke apply -f`. An invalid document is rejected with the decoder's message and nothing is written.
- `kuke apply -f FILE` stores `Source` and `TeamDefaults` documents and composes each `Team` document as `kuke team apply -f FILE` does, after the file's other documents; if one of those fails, the Teams are skipped. `Role`, `Harness`, `HarnessImageCatalog`, `Component` and `Connector` documents are rejected.
- Every team document is `apiVersion: v1beta1`; the old group-qualified header is rejected with the normal decode error.
- `kuke team init` stops with `already initialized (team kuke is stored)` when the `kuke` Team is stored; `--force` replaces it, `--reapply` (= `kuke team apply kuke`) recomposes it, and both together exit non-zero. After the `kuke` team, every mode applies the `default` system team the same way (`--upgrade` and `--reapply` create it when none is stored); a stored `default` team without `spec.configs: template` (one added before it was a system team) is left untouched with a note on how to rename it. When `default` fails after `kuke` applied, init prints the `kuke` outcome and exits non-zero with `team kuke applied; team default failed`. Init first renders and stores one harness Blueprint per shipped harness (`claude`, `codex`, `opencode`, `script`, `shell`) from Source `kukeon` at the binary's revision, each with `metadata.origin` (Source, path, commit, kuke version, shown by `kuke get blueprints`), and notes them. Init stores the `kukeon` Source (`github.com/eminwux/kukeon` at the binary's revision, `transport: https`) and the `kukeon-dev` Source (`git@github.com:eminwux/kukeon`, `branch: main`, `transport: ssh`), each unless one of that name is stored, and prints `Source <name>: stored ...` for each (`would store` under `--dry-run`, which stores neither). It never fetches `kukeon-dev` and never changes a stored one; the `kuke` and `default` teams read `kukeon`, never `kukeon-dev`, and every host fetch of `kukeon` (init, `--upgrade`, the harness refresh, `kuke source show kukeon`) asks for `https://github.com/eminwux/kukeon`. When kukeond refuses `kukeon-dev`, init exits non-zero naming `Source kukeon-dev`, and `--upgrade` stores it afterwards. Init creates a `TeamDefaults` (the harnesses `codex`, `claude` and `script`, no sources) only when the realm has none, never changing an existing one, except `--upgrade`.
- `kuke team init` reports each usable Claude or Codex login in the invoking user's home (under `sudo`, the user who ran it; `~/.claude`, `~/.codex`) as a `Note:` naming the folder and `kuke team init --identity CONNECTOR=host`, prints nothing for a harness with none (no folder, an empty folder, an invalid file, another kind of credential, a root-owned folder, an unclear user), never reads its input, and without `--identity` creates no host login identity and leaves both teams on their own logins. `--identity CONNECTOR=host` prints the access warning and exits non-zero without `--yes`, writing nothing; with it, it links `host-CONNECTOR` when not linked, sets `{method: manual, identity: host-CONNECTOR}` on role `agent` of `default` and role `majordomo` of `kuke`, and applies each, printing `<config>: changed|unchanged|skipped|not changed` per team. On an initialized host it changes only the login; a failed team does not stop the other, and the command exits non-zero naming it, so a rerun completes it. `--identity CONNECTOR=standalone` removes the host identity. `--identity CONNECTOR=kukeon` (#2008) needs no `--yes` and links nothing: it sets `{method: manual, identity: default-agent-CONNECTOR-state@<realm>/<space>/<stack>}` (the template Config's scope) on role `majordomo` of `kuke`, removes a host identity from role `agent` of `default`, and exits non-zero writing nothing while the template Config is not stored; applying that pair warns about no cross-role sharing, and their cells default `CLEAN_SKILLS` to `false`. The choice lives on the stored Teams, so `--reapply` and `--upgrade` keep it.
- `kuke team init --upgrade` (excludes `--force` and `--reapply`) re-pins the stored `kukeon` Source whose address is `github.com/eminwux/kukeon` to the running binary's revision, converts a legacy `TeamDefaults` sources list and the `kuke` team's legacy `kukeon` entry, and recomposes the `kuke` team in one apply, keeping `spec.secrets` and every other field; it prints the old and new revision and the other teams that inherit the defaults, and recomposes none of them. When nothing changes it prints `Source kukeon already at <revision>`, applies nothing and exits 0; it fetches only when a system team reads a branch, and applies when that branch moved. It never creates the `kuke` team, and leaves a `kukeon` Source with another address alone. A `kukeon` Source of kukeon's address with no `transport` and no `git` gets `transport: https` in the same write as the re-pin and prints `Source kukeon: transport https`; a second run prints `Source kukeon already at <revision>` and applies nothing. One with a `transport` or its own `git` keeps them, with a note. It stores a missing `kukeon-dev` without fetching it, leaves an existing one unchanged, and, while `kukeon` is read over HTTPS, prints for each stored team other than `kuke` and `default` whose project is Source `kukeon` the note `team <name> clones its project from Source kukeon, which is read over HTTPS; to push over SSH set spec.projectSource.source: kukeon-dev and apply the team again`, changing no such team.
- `kuke create team NAME --source ADDRESS|SOURCE` reads the repository's `kuketeam.yaml` from the fetched revision; `NAME` wins over its `metadata.name`; without a file the team inherits the defaults. `--source` naming a stored Source uses it. The project is `--source`, else the declaration's `spec.projectSource`, else (directory mode) the `origin` remote; when the declaration and `--source` name different repositories the plan has a note naming both. `-f FILE` with `spec.projectSource.url` needs no `--source`. Directory mode reads the local file. `-f FILE` replaces the whole declaration, `--no-repo-file` ignores the repository's, and `--role` / `--harness` replace their list (a role: a default's `NAME` or `[NAME=]SOURCE:PATH`; a harness: an installed harness's `NAME`). The stored Team is what was applied, overrides included.
- `create team` of a stored name exits non-zero before fetching and writes nothing; the error names `kuke team apply NAME` and `--force`. With `--force` the stored declaration is replaced and its recorded secret bindings are kept. `root`, `kuke` and `default` are refused. `--identity` on a project whose Source is stored exits non-zero naming `kuke create source NAME --force`.
- `--dry-run` (create team, apply) prints the declaration's origin, the declaration as stored, each source with its resolved commit, each role × harness with Config, image, tasks and components, the Configs to create, re-render and prune, missing secrets and notes (the Sources it would store among them); it creates no Secret or Source, applies no document and reads no secret value.
- A team with no role × harness pair exits non-zero naming the empty input (no `kuketeam.yaml`, no default roles, no default harnesses), `--role` and `kuke create source`.
- Every stored Team records the commit of each source it was composed from. `kuke team apply NAME`, `kuke team apply -f`, `kuke team connector` and `kuke team task` read the recorded commits. Only a source that is new, or whose repository or ref changed, is resolved again and named in a note. A team with nothing recorded resolves its refs once, records them and says so. Recorded commits never reach `spec.sources` or a Config's `repos`. When they cannot be read, nothing is written and the error names `kuke team update`, or `kuke team init --upgrade` for a system team.
- `kuke team update NAME` prints the masked changes to the Team, its Configs and their blueprints, then applies exactly those from the previewed commits; `--dry-run` writes nothing. When the stored Team or anything the preview depends on changed, it exits non-zero, writes nothing and creates no Secret. It reads `kuketeam.yaml` at the stored project ref only for a team that uses it (`--repo-file` chooses for a team that does not record it), refuses the `kuke` and `default` system teams, changes no existing cell, creates the missing declared cells, and lists the running ones to restart or recreate.
- `kuke team apply NAME` recomposes from the stored Team without reading the repository's file. `kuke team apply -f FILE` stores FILE's Team, creating it when new, and keeps the stored `spec.projectSource` when FILE has none.
- `kuke create source NAME --url ADDRESS` checks the address, discovers the default branch without a ref, fetches once with the Source's identity, and reports `created`; a stored name exits non-zero unless `--force`, which reports `updated` and lists the teams and defaults that use it with `kuke team apply NAME` for each team. `kuke delete source NAME` exits non-zero while a harness Blueprint was rendered from the Source, or a default role or a stored team references it, naming each; deleting a team deletes no Source.
- Every fetch for a team or a source uses the Source's `spec.git.identityRef`, else the realm's default git identity when it covers the address's host, else the caller's git configuration. A stored credential is staged by kukeond in a directory only the calling user can read and removed when the fetch ends; no reply carries secret bytes, and git output is withheld from errors.
- `kuke team export NAME` prints a `kuketeam.yaml` with the project's address, each source's address and ref, and the declared roles, harnesses and connectors; it omits `metadata.realm`, `source:` names, the project's ref, identities and `spec.secrets` unless `--host-fields`; `--explicit-defaults` writes inherited lists out. `kuke create team NAME -f <export --host-fields> --force` stores the same Team.
- Every command that changes the `TeamDefaults` prints the stored teams that inherit it and `kuke team apply NAME` for each; it recomposes nothing. A stored `TeamDefaults` that lists `spec.defaults.sources` is refused when read, with an error naming `kuke create source`; nothing converts it.
- A team apply writes no harness Blueprint, and `--dry-run` lists none; two teams applied in turn leave each harness Blueprint's content digest unchanged. A team that selects a harness Blueprint another kuke version rendered exits non-zero before any write, naming `kuke harness update NAME`.
- `kuke apply -f` of a Blueprint that carries `metadata.origin`, or that would replace a harness Blueprint, exits non-zero naming `kuke harness update`. `kuke delete blueprint NAME` of a harness Blueprint exits non-zero while a Config uses it, naming the Configs.
- `kuke harness update NAME [--ref REF] [--dry-run]` renders harness Blueprint `NAME` again from the Source and path its origin records — at `REF` (branch, tag or commit), else a shipped harness at the binary's revision, else the Source's stored ref — records the new commit and kuke version, prints the Configs that use it (they go `OutOfSync` and take it on restart), and lists each Config that no longer fits it with the reason, changing none. A `NAME` that is not installed or a render that fails exits non-zero and writes nothing; `--dry-run` writes nothing.
- `kuke team init --upgrade` renders every installed harness Blueprint again before it recomposes the `kuke` team (shipped ones at the new revision, any other at its recorded commit), and notes `harnesses rendered again: ...`; a harness that does not render (Source `kukeon` unreachable) keeps its Blueprint, and the warning names it and `kuke harness update NAME`.
- `kuke delete team NAME` deletes the team's Configs, any shared blueprint an earlier apply wrote that no other Config references (never a harness Blueprint), and the Team; it leaves cells, volumes and Sources, prints the cells still running from deleted Configs and the state volumes kept, and refuses `kuke` and the system `default` team with `team NAME is a system team; reset it with kuke team init --force`.
- When old per-user team files from an earlier release exist under `~/.kuke`, `init`, `create team` and `apply` print one note that they are no longer read; nothing is converted.
- A team apply (`kuke create team`, `kuke team apply`, `kuke team update`, `kuke apply -f`, `kuke team connector`, `kuke team task`) creates only the cells its roles declare in `spec.roles[].cells` that do not exist yet, after its documents applied, as `kuke create cell --from-config <team>-<role>-<harness> --name <name>` does, and starts only those with `start: true`. A declared cell that exists — running, stopped or `OutOfSync` — is listed and left as it is; one whose name a cell of another Config holds is skipped with a warning naming that Config. Re-applying an unchanged team creates nothing; removing an entry deletes no cell. A cell that cannot be created or started is named with the reason and the command exits non-zero with the team still applied; the next apply creates the missing ones. `--dry-run` and the `kuke team update` preview list the cells to create. `cells` on a `TeamDefaults` role or a template team, a duplicate or invalid name, and a missing or unrendered `harness` are rejected naming `spec.roles[i].cells[j]`. No other `kuke team`, `kuke create team` or `kuke create source` behavior creates or starts cells.

### New agent (`kuke create agent`)

**Intent.** Start a Claude or Codex agent that needs no team, copied from the `default` team's agent template, optionally cloning stored Sources and starting in one of them, its project. Guide: [`docs/site/guides/first-agent.md`](site/guides/first-agent.md).

**Sequence.**

```bash
kuke team init                                             # stores default-agent-claude and default-agent-codex
kuke create agent --harness claude --name "Reviewer"       # copy, create the first cell, start it
kuke create agent --harness codex -a                       # same, then attach (detach with ^]^])
kuke create agent --harness claude --source sbsh --source agents --project sbsh   # clone two Sources, start in sbsh
kuke get configs -o wide                                   # DISPLAY NAME column
kuke run --from-config default-agent-claude-<6hex>         # another instance of the same agent
```

**Invariants.**

- The templates are CellConfigs in `default/default/default` labelled `kukeon.io/team: default` and `kukeon.io/template: "true"`. A copy is named `<template>-<6 hex>`, keeps the template's spec unchanged (so every agent of a harness mounts the same state volume), keeps `kukeon.io/role` and `kukeon.io/harness`, drops `kukeon.io/team` and `kukeon.io/template`, and carries the annotations `kukeon.io/agent-template: <template>` and `kukeon.io/agent-team: <template's team>` (so the copy is the template's role and may share its login identity) and, with `--name`, `kukeon.io/display-name`.
- `--harness` is required and is `claude` or `codex`; anything else exits non-zero before contacting the daemon. A display name is at most 63 characters with no control characters.
- A missing template exits non-zero naming it and stores nothing.
- Each `--source NAME` (a stored Source in realm `default`) adds a `spec.sources` entry named `NAME` with the Source's address, ref and git identity, cloned at `/home/user/NAME`, after the template's own entries; the template's `role-source` entry is unchanged. `--project NAME` sets `PROJECT_DIR` and `INITIAL_PATH` to that checkout, so the agent starts there. Without `--project` the agent starts in `/home/user`; without `--source` the Config is the template's.
- An unknown Source exits non-zero naming it and `kuke create source`, and stores nothing. A Source given twice, one named like (or cloned where) an entry of the template, and a `--project` not among the `--source` names exit non-zero naming it and store nothing.
- Exactly one cell is created (generated name) and started. When creating or starting it fails, the Config is kept, its name is printed, and the error names the failed step; `kuke run --from-config <config>` or `kuke start <cell>` finishes the job.
- Applying any team, `default` included (`kuke team init --reapply`), never prunes a copy or its cells.
- A display name is an annotation: setting or clearing it never restarts, recreates or marks a cell OutOfSync, and it is not part of the Config's render revision.
- `kuke get configs -o wide` and `kuke get cells -o wide` end with `DISPLAY NAME` (`-` when unset); a cell shows only its own name.

### Harness mode per cell

**Intent.** Use one CellConfig for both an attached session and a dispatched run.

**Sequence.**

```bash
sudo kuke run --from-config dev-claude                                   # the Config's default mode
sudo kuke run --from-config dev-claude --mode headless --param PROMPT="triage #42" -d
```

**Invariants.**

- `--mode` must name a mode the blueprint's harness component declares and the Config enables (`spec.modes.enabled`); otherwise the create exits non-zero listing the allowed modes. With no `--mode`: the Config's `spec.modes.default`, else its only enabled mode, else `interactive`.
- On a Config-sourced cell `--param KEY=VALUE` is accepted only for the picked mode's parameters; any other key exits non-zero and names the mode's parameters. `--param-file` stays rejected.
- A create that names no mode but supplies a parameter exactly one enabled mode declares — via `--param` or, as dispatches were written before modes existed, `--env` — is created in that mode.
- Required parameters and secret slots are checked for the picked mode only: a Config that fills a headless-only secret slot still creates an interactive cell, and an interactive cell does not need the headless `PROMPT`.
- The picked mode and per-cell params are recorded on the cell (`kukeon.io/mode` label, provenance), so `kuke restart`, an `OutOfSync` re-render and `kuke create cell --clone` reproduce them.
- A cell whose image declares `io.kukeon.capabilities` but lacks a capability required by the blueprint, an enabled component or the Config fails to create, naming the missing capability. An image with no such label is allowed with a warning.

### Inspect, log, attach

**Intent.** Read what a running cell is doing.

**Sequence.**

```bash
kuke get cell <name> --realm <r> --space <s> --stack <st>
kuke get container <name> --cell <c> ...
kuke log <cell> --container <con>                      # one-shot
kuke log <cell> --container <con> -f                   # follow until SIGINT
kuke log <cell> --container <con> --supervisor         # kuketty's own log; -f works too
kuke attach <cell> --container <con>                   # alias: att
```

**Invariants.**

- `kuke get cell <missing>` exits non-zero with a `not found` message that names the realm/space/stack scope it searched.
- `kuke log` exits 0 with empty stdout when the container has produced no captured output yet. `-f` blocks until SIGINT.
- `kuke log` on an attachable container prints the terminal output its asciicast recording holds, never the recording's JSON; valid UTF-8 output (including a multi-byte character split across two terminal reads) is printed exactly, and bytes that are not valid UTF-8 are not preserved. A non-attachable container's runtime log is printed byte for byte, even when it starts with a JSON object. `KUKEON_NO_DAEMON=true` prints the same output.
- `kuke log -f` that has printed at least one chunk keeps following across a kukeond restart from the same cursor, printing nothing during the outage, and exits non-zero with `kukeond unreachable for 2m0s` after two minutes without a daemon. A transport error on the first request, or without `-f`, is returned at once.
- `kuke log` and `kuke attach` auto-pick the container when the cell has exactly one non-root attachable; otherwise `--container` is required.
- `kuke get container <name> --cell <c> -o yaml` reports, for an Attachable container, what its kuketty wrapper last wrote to `tty/supervisor.json`, in every state including after a failure: `status.repos[]` (`state: cloned | fetched | failed`, git's `error`), `status.stages[]` (`state: done | failed`, `error`), and `status.supervisor` (`phase: Config | Repos | Stages | Running | Exited`, `current` naming the repo or stage in progress or the one that failed, `error`, `attachedTerminal: main`, `terminals[]` with sbsh's `state`, updated as it changes, and the workload's `exit` (`code`, plus `signal` when a signal killed it), and the wrapper's own `exit.code`). A container with repos or `runOn: create` stages lists terminal `boot` (the boot screen served during setup, #1786) before `main`. A healthy container reads `supervisor.phase: Running` with the `main` terminal's `state: Ready`. containerd stays authoritative for `state` and `exitCode`.
- A container that ended on its own with a non-zero exit carries `status.reason` and `status.message`: `RepoFailed` (a required repo could not be cloned or fetched; the message names the repo and git's error), `StageFailed` (a `runOn: create` stage failed; names the stage index and error), `SupervisorFailed` (the wrapper failed outside a repo or stage), `SupervisorTerminated` (the wrapper was killed before recording an exit; names the phase and signal), `WorkloadFailed` (the workload exited non-zero; names the exit code and signal), or `SupervisorStatusUnavailable` (no valid supervisor document: missing, unsupported version — recreate the container — or invalid). The reason stays once the task record is deleted (wind-down, teardown, reboot); there is none while the container runs, after a clean exit, or for a container stopped while it was running. A cell in `Error` takes its failing container's `reason` and `message` (prefixed with the container name), and a cell that fails to start (`Failed`) takes `RepoFailed`, `StageFailed` or `SupervisorFailed` from the container that caused it in place of `StartCellFailed`, so `kuke get cell` and `kuke health` show the same cause.
- `kuke log` on a container that stopped before its terminal opened a log file exits non-zero with `cell "<c>" container "<con>" exited before its terminal started, so it has no log file at <path> (phase <phase>; <reason>: <message>)` (`exit code <n>` when no reason was derived) instead of telling the operator to try again. A container still starting or running keeps the `try again after the container produces output` message.
- `kuke attach` requires an Attachable-tagged container (a sbsh-style terminal); attaching to a non-attachable container exits non-zero.
- An Attachable container's files are named after the level they belong to, under its host directory `<run-path>/data/<realm>/<space>/<stack>/<cell>/<container>/`: `container.json` (the ContainerDoc kuketty reads, mounted at `/.kukeon/kuketty/container.json`), and inside `tty/` (mounted at `/run/kukeon/tty`) the supervisor's `supervisor.json` and `supervisor.log`, and the terminal's files in `tty/terminals/main/`: `control.sock` (what `kuke attach` dials), `capture.cast` (the terminal's asciicast v2 recording, which `kuke log` decodes) and sbsh's `terminal.json`. While setup runs, the boot terminal's capture and `terminal.json` are in `tty/terminals/boot/`, which kuketty removes when it hands over, so `kuke log` and the recording never contain boot-screen output. A container started before the recording format (#1783) writes the raw `capture.raw` until its next start, and `kuke log` reads that instead. A non-attachable container has only `container.log`. A container created before this layout (#1721) is refused on start with `container was created with the pre-#1721 tty layout`; delete the cell and create it again.
- Every Attachable container's wrapper writes its own debug log, by default `tty/supervisor.log`, always present after first attach. `kuke log <cell> --supervisor` prints it through kukeond, with `-f`, for a running or stopped container and over `--host`, so diagnosing a failed start (a `repo resolution failed` line with git's error, for example) needs no host filesystem access. Cells that need the log elsewhere can pin `spec.containers[].tty.logFile` to an alternate in-container path; kuketty uses it verbatim, and the always-on invariant (a non-empty log path on every attachable) still holds. `kuke log --supervisor` still reads an override under `/run/kukeon/tty/`; for any other path it exits non-zero naming that path and saying kukeond cannot read it. `--supervisor` on a non-attachable container exits non-zero (`container has no terminal supervisor`), and against a kukeond that predates it, it exits non-zero saying kukeond must be upgraded. Verbosity is configurable per cell via `spec.containers[].tty.logLevel` (one of `debug` / `info` / `warn` / `error`). When the cell omits it, the renderer falls through to the daemon-wide `spec.kukettyLogLevel` on the ServerConfiguration document (`KUKEOND_KUKETTY_LOG_LEVEL` env / `--kuketty-log-level` flag); the final hardcoded fallback is `info`, so the kuketty wrapper never starts without a usable level.

### Attach while a cell starts

**Intent.** Attach to a cell that is still starting and land in its workload's terminal once it is ready, seeing meanwhile what it is waiting for.

**Sequence.**

```bash
kuke run --from-config <cfg>                           # attaches while the cell starts
kuke attach <cell>                                     # a Pending cell, or one cloning its repos
kuke attach <cell> --no-screens                        # the pre-#1786 behavior, for scripts
```

**Invariants.**

- With the screens on (a terminal on stdin and stdout, `TERM` not `dumb`, no `--no-screens`, `spec.attach.screens` not `off`), `kuke attach` on a `Pending` cell, or on a container with no running task yet, shows a starting screen and attaches once the container runs. It reads the cell every 500 ms. A cell that is created and started in one step (`kuke run`, `kuke apply`) stays `Pending` until its start succeeds or fails, so the wait never ends in a passing `Stopped` (#1850); a cell that really is stopped is refused. `^C` cancels and exits non-zero with `attach canceled while the cell was starting`.
- While kukeond pulls an image for the cell, the starting screen shows `Pulling image · <ref>` with a progress bar that moves to 100%, then `Unpacking image · <ref>`, then the usual phases. After 30 s without progress it shows `Image pull stalled · <ref>` and `no progress for <time>`, until bytes arrive again. `status.containers[].imagePull` reports the same progress, is absent once the pull and unpack finish, and is never written to the cell's metadata.
- `kuke run`, `kuke create cell` and `kuke apply -f` (for the file's `kind: Cell` documents) print `image <ref> not present in realm "<realm>"; pulling from registry` on stderr, once per image and realm, when they see a pull while their create or start call is in flight. This happens with or without a terminal, and stdout is unchanged. With the screens on and without `-d`, `kuke run` also opens the starting screen for the rest of that call; `^C` there exits as above, and kukeond finishes the pull and the create or start. A call that pulls nothing prints and draws nothing more than before. A `--from-config` call without `--name` is not watched, and a pull that starts and ends between two reads of the cell (500 ms apart) is not reported. `kukeon.internal/*` images are never pulled, and fail with the same "build it" error as before.
- While an Attachable container clones its `repos` or runs its `runOn: create` stages, kuketty serves a boot screen on the container's terminal socket: every attached client sees the same frames, with the phase and the current repo or stage. A repo clone that takes longer than 10 s no longer fails `kuke attach` or `kuke run` with `ErrAttachPingTimeout`.
- When setup succeeds, kuketty closes the boot terminal and serves the workload's terminal on the same socket; `kuke attach`, `kuke run` and the web UI attach again by themselves, so the session continues in the workload's terminal with no user action.
- When a repo or stage fails, attached clients see the failed screen naming it and its error. kuketty holds it for at most 3 s, and only while a client is attached; the container's exit code and `reason` (`RepoFailed`, `StageFailed`) are unchanged.
- `spec.containers[].tty.bootScreen: off`, or `kukettyBootScreen: off` on the ServerConfiguration (`KUKEOND_KUKETTY_BOOT_SCREEN` env / `--kuketty-boot-screen` flag on `kukeond`), turns the boot screen off; the container's value wins over the daemon's. Nothing answers on the socket until setup is done, as before #1786.
- After the session, the screens print one line on the normal screen: `Detached from cell <c>; it is still running` with the `kuke attach` command that attaches again, `Cell <c> exited (code <n>)`, `Cell <c> stopped`, or `Connection to cell <c> lost`.
- Without a terminal, with `--no-screens`, or with `spec.attach.screens: off` (`KUKE_ATTACH_SCREENS=off`), the output is byte-identical to the output without the screens, and a `Pending` cell is refused as before.
- `spec.attach.skipBootScreen: true` (`KUKE_ATTACH_SKIP_BOOT_SCREEN=true`) keeps the starting screen up until the container's supervisor reports `Running`, then attaches straight to the workload's terminal.
- While attached, kuketty draws system notices for every attached client (`kuke attach`, `kuke run`, `--host ssh://`): `another client attached · N attached` on the clients already attached when another one attaches, `a client detached · N attached` on the rest when one detaches, and `config changed · OutOfSync: <reason>` once when the cell becomes OutOfSync. Notices are client overlays: `kuke log`, the recording and the terminal's screenshot never contain them, and the workload never sees them as input. There are none while the boot screen is up.
- `kuke stop`, `kuke kill` and `kuke restart` on a cell with attached clients first show those clients the `stopping` screen, ending on `stopping <cell>…`, `killing <cell>…` or `restarting <cell>…`, for at most 1 s. Keystrokes are dropped meanwhile. The verb waits at most 1.5 s for it, only for containers whose supervisor lists attachers, and succeeds whether or not the notice was shown (a timeout, an error, or a kuketty that predates the notices).
- `spec.attach.overlays: off` (`KUKE_ATTACH_OVERLAYS=off`) opts one client out: the terminal sends it no overlay bytes. `spec.containers[].tty.overlays: off`, or `kukettyOverlays: off` on the ServerConfiguration (`KUKEOND_KUKETTY_OVERLAYS` / `--kuketty-overlays`), turns the notices off for a container or the whole daemon; the container's value wins.

### Run a one-off command in a running cell

**Intent.** Start a new process inside a container that is already running, as the container's own user or as root, without reaching for containerd.

**Sequence.**

```bash
kuke exec <cell> -- <cmd> [args...]                    # as the container's user
kuke exec <cell> --root -- <cmd> [args...]             # as uid 0 / gid 0
kuke exec <cell> -u <uid[:gid]|name> -- <cmd>          # as an explicit user
kuke exec <cell> -c <con> -e KEY=VAL -w <dir> -- <cmd> # named container, env, working directory
echo hi | kuke exec <cell> -i -- cat                   # forward stdin
kuke exec <cell> -it -- bash                           # interactive shell
```

**Invariants.**

- `kuke exec <cell> -- id -u` prints the uid the container runs as; `--root -- id -u` prints `0`; `-u 1234 -- id -u` prints `1234`; `-u 1234:5678 -- id -g` prints `5678`.
- The exit code is the process's: `kuke exec <cell> -- sh -c 'exit 7'` exits 7, and `kuke` prints nothing of its own for it. A failure of `kuke exec` itself (cell not found, daemon down, command not startable) exits 1 with an `Error:` line.
- The process's stdout arrives on `kuke`'s stdout and its stderr on `kuke`'s stderr, except with `-t`, where the terminal carries both on stdout.
- Everything after `--` is the command. A missing `--`, a missing cell or a missing command exits non-zero with a usage error that shows the `--` form, before any RPC. `--root` with `-u`, an `-e` value that is not `KEY=VAL`, and `-t` with a stdin that is not a terminal are refused the same way.
- `-e KEY=VAL` (repeatable) and `-w <dir>` reach the process; an `-e` key the container already sets is replaced.
- Without `-i` the process reads an already-ended stdin (`kuke exec <cell> -- cat` returns at once). With `-i`, `echo hi | kuke exec <cell> -i -- cat` prints `hi` and exits 0.
- A missing cell and a stopped cell exit non-zero with the same messages as `kuke attach`. Without `-c`, the cell's only non-root container is picked, attachable or not; none, or more than one, exits non-zero, and the second error lists the candidates. `-c` may name any container of the cell, the root container included; an unknown one, or one whose task is not running, exits non-zero.
- Killing `kuke exec` (Ctrl-C, SIGKILL) kills the process in the container; kukeond removes the exec from the task and leaves no FIFO under `<run-path>/exec-fifo`. There is no detach.
- With `-it` the local terminal is restored when the command ends, also when the connection to kukeond drops.
- Every exec produces two kukeond log entries, `exec started` and `exec finished`, with the cell coordinates, container, identity, argv, the caller's uid and, on finish, the exit code and duration. Root execs carry `root=true`. Only the keys of `-e` variables are logged.
- `kuke exec` is daemon-only (no `--no-daemon`) and works from a cell that mounts only the kukeond socket. Against a kukeond that predates it, it exits non-zero saying kukeond must be upgraded.
- Side effect: none on kukeon's state. What the command changed inside the container is lost when the cell is recreated.

### Stop, kill, delete, purge a cell

**Intent.** Tear down a cell. Three verbs by escalating force:

| Verb     | Semantics                                                                                                                |
| -------- | ------------------------------------------------------------------------------------------------------------------------ |
| `stop`   | SIGTERM to every task (SIGKILL after a bounded grace), workloads first, then the root; waits for and deletes every task. |
| `kill`   | SIGKILL to every task, workloads first, then the root; waits for and deletes every task. Same end state as `stop`.       |
| `delete` | Stops the cell's running containers (like `kuke stop`), then removes the cell's containers and metadata.                 |
| `purge`  | `delete` + comprehensive cleanup (orphaned containers, CNI, half-created state).                                         |

**Sequence.**

```bash
sudo kuke stop <name>
sudo kuke kill <name>
sudo kuke delete cell <name>
sudo kuke purge cell <name> --realm <r> --space <s> --stack <st>
```

**Invariants.**

- After `kuke stop <name>` or `kuke kill <name>`, no containerd task of the cell is left behind — including tasks that had already exited — and the cell's network is released. Metadata remains so `kuke start` or `kuke apply -f` can bring it back.
- The label `stop`/`kill` leaves depends on what the verb interrupted:
  - cell already settled in `Exited` or `Error` with no workload running → the label, `REASON` and `MESSAGE` are kept (a clean `Exited` cell with `--rm` is still auto-deleted on the next tick);
  - a workload was running, the cell was `Degraded`, or a restart was owed → `Stopped` with reason `OperatorStopped`, and `--rm` auto-delete is suppressed;
  - anything else (e.g. a root-only cell) → plain `Stopped`.
- Running `stop`/`kill` again on an already-torn-down cell is a no-op: exit code 0, label unchanged.
- After `delete cell`, the cell is absent from `kuke get cells`; exit code 0.
- Everything of a cell on the host is under the directory named after its `metadata.name`, also when `spec.id` differs; only containerd IDs use `spec.id`. `delete cell` and `purge cell` also remove the container files that cells created before #1851 kept under their `spec.id` or a container's `cellId`, and so does recreating such a cell, except for a container it could not delete. When a cell deleted earlier left such files, deleting its stack (and so `kuke uninstall`) removes them if the directory holds nothing but container files and containerd has no container named after it; any other leftover directory still fails the delete (#905).
- `kuke kill <half-created>` (a cell whose root container was never started, e.g. after an image-pull failure) exits non-zero with a `no RootContainerID set` error. The right verb in that state is `kuke purge cell`, which **succeeds** and tears down whatever metadata was written.
- `delete cell <missing>` exits non-zero with a `not found` message scoped to the realm/space/stack.
- `delete --cascade` and `delete --force` apply to parent resources (realm/space/stack), not to containers.

### Reconcile an OutOfSync cell to its Config (Model B — explicit pull)

**Intent.** Pick up a Config-lineage cell whose stored spec has diverged from the daemon-stored CellConfig (someone edited the Config — or the underlying Blueprint — after the cell was last materialised) and bring it back in sync, bouncing the running containers as a side effect. This is **Model B**: the daemon's reconciler only _marks_ divergence (the informational `SYNC=OutOfSync` column on `kuke get cell -o wide`) — it never auto-applies. Reconcile is an explicit, operator-driven pull via `kuke restart` (per-cell, or `-l <selector>` for a fleet). A 1:N Config can have many stamped cells flagged OutOfSync at once; each is reconciled independently.

**Sequence.** Any of these produce the same end state — the reapply lives daemon-side in `controller.StartCell`, so every CLI start path inherits it:

```bash
sudo kuke get cell <name> --realm <r> --space <s> --stack <st> -o wide   # SYNC=OutOfSync? (informational only)
sudo kuke restart <name> --realm <r> --space <s> --stack <st>            # stop + start (reapply on start)
# or, equivalently:
sudo kuke stop <name> --realm <r> --space <s> --stack <st>
sudo kuke start <name> --realm <r> --space <s> --stack <st>              # reapply on start
sudo kuke get cell <name> --realm <r> --space <s> --stack <st> -o wide   # SYNC=InSync

# Fleet rollout: re-resolve every cell stamped from the same Config in one pass
sudo kuke restart -l kukeon.io/config=<cfg> --realm <r> --space <s> --stack <st>
```

**Invariants.**

- The daemon never auto-applies a Config edit to a live cell. `SYNC=OutOfSync` is informational — it surfaces the drift so an operator can decide when to pull it in. The cell keeps running its prior spec until an explicit `kuke restart` / `kuke start` reconciles it.
- Reconcile fires on any `StartCell` against a `kukeon.io/config=<name>` cell — `kuke restart`'s start step, `kuke start` directly, and `kuke run <cell>` on an existing Stopped cell all trigger the reapply. `kuke stop` + `kuke start` therefore produces the same end state as `kuke restart` (#983). The decision comes from a render of the lineage Config taken at start time, not from the persisted `Status.OutOfSync` / `Status.OutOfSyncError` (#1569): a `kuke restart` straight after `kuke apply` of the Config runs the new spec without waiting for the reconcile tick, and a Config fixed after a render error is picked up on the next start. This includes the `Failed` / `Error` / `Degraded` recovery recreate, which uses the fresh render when it differs from the on-disk spec. A successful reapply clears `outOfSync`, `outOfSyncReason` and `outOfSyncError` itself and records the fresh render provenance, so `SYNC` reads `InSync` immediately.
- `kuke restart -l <selector>` (mutually exclusive with a positional name) fans out across every cell in scope whose labels match, reconciling each individually — the fleet-rollout path for a Config whose stamped cells share the `kukeon.io/config=<name>` lineage label (#1097). Unmatched cells are untouched. `kuke start -l <selector>` has the same fan-out for the start-only path.
- A cell whose render matches its spec and provenance is a pure bounce: stop + start with the on-disk spec. A cell with no lineage label, whose lineage Config has been deleted, or whose Config fails to render at start time (referenced Blueprint missing, a fill that no longer validates) starts with the on-disk spec — the runtime still bounces as the operator asked. When the render failed, `kuke start` and `kuke restart` print `Notice: the Config of cell "<name>" could not be rendered: <error>. The cell was started on its stored spec.` The notice follows the render that start did, not the reconcile tick's stored `outOfSyncError`: a Config fixed since the last tick prints none, and one broken since then prints its error (#2011).
- On the reapply branch the daemon re-materialises from `GetConfig` + `GetBlueprint`, computes the diff, and routes it by change class: a Breaking change (or a rebuilt realm image) rebuilds via `RecreateCell` (tears down stale containerd records, recreates fresh containers with the materialised spec, ends in Ready); a Compatible change — including `spec.autoDelete` and `spec.tty` — is applied in place via `UpdateCell`, which keeps the root container's overlay and persists every routed field. The CLI restart path is just `StopCell` + `StartCell` — no `GetConfig` / `GetBlueprint` / `ApplyDocuments` RPCs from the client.
- Only a genuinely-unrecoverable / mid-transition cell (`Pending` / `Unknown`) refuses with a `kuke delete cell <name>` pointer; restart does not reconcile those in place. The terminal/degraded states `Stopped` (operator stop/kill), `Exited` (clean self-exit, #1267), `Error` (workload crash), `Failed` (kukeon bring-up fault) and `Degraded` (a live cell whose non-root workload is down or restarting, #1318) all take the `restartStopped` path — `StartCell` with no stop-first, so the daemon observes the persisted state and recreates `Failed`, `Error` and `Degraded` cells (stop → recreate containers → start) while `Stopped` and `Exited` re-run from intact records (#1268). A stop-first on a `Failed` or `Degraded` cell would flip it to `Stopped` and skip that recovery, so restart never stops a non-Ready cell.
- `kuke start`, `kuke run <cell>`, and `kuke restart` agree on the startable-state set — the decision lives in the daemon's `controller.StartCell`, the single funnel all three reach (#1268). It refuses `Pending` / `Unknown` with the `kuke delete cell <name>` pointer, recovers `Failed`, `Error` and `Degraded` via `RecreateCell`, and starts `Stopped` / `Exited` (and a Ready cell whose containerd task is gone) from their existing records. Before #1268, `kuke start` had no state guard and would try to start a `Failed` cell the other two verbs refused; a successful start clears the cell's failure breadcrumb (`Status.Reason` / `Status.Message`) on the Ready transition.
- Lineage Config resolution uses the cell's render provenance (`spec.provenance.bindingRef`): exactly one lookup, at the scope the cell was rendered from (#1569). A same-named Config at another scope never shadows it, and if that Config is deleted the cell reports `lineage Config deleted` rather than resolving a namesake. Only a cell without provenance falls back to probing its full scope (realm/space/stack) → space-only → realm-only by the label name and using the first hit. The same match drives every call site (reconciler tick, start-time reapply, `kuke run <cell>` on existing Stopped) and the `kuke delete config` back-reference notice. If RecreateCell itself fails, the start falls back to the on-disk spec so the runtime still bounces.
- Active attach sessions on the target cell are severed by the stop step in the restart flow (and by the explicit `kuke stop` in the stop+start flow).
- Drift is not only a Config edit (#1418, #1569). `outOfSyncReason` names every render input that moved, in a fixed order: `blueprint <name> changed` (the blueprint's content changed under the same name, or the Config now points at another blueprint), `config changed` (the CellConfig document changed; its `spec.schedule` does not count), `values changed` (the merged fill values changed, e.g. through a level default), then the level that moved (`realm defaults changed`, `space defaults changed`, `stack defaults changed`) — kukeond renders every Config-lineage cell with the Realm → Space → Stack `spec.defaults` merged in — then `image <name> digest changed` for a realm image the cell uses that was rebuilt under the same tag (`kuke build --realm-image <name>`), then the rendered-spec diff (`spec differs at …`). A blueprint, Config, values or level defaults change that leaves the rendered cell as it was (no spec diff and the same `kukeon.io/render-digest`) does not mark the cell OutOfSync: the next tick records the new revision or `kukeon.io/render-<level>-defaults` stamp on the cell, which stays Synced and keeps running (#1772, #1898). A level's defaults stamp hashes the level's whole `spec.defaults`, so this covers an edit to a key the cell does not use. On restart such a provenance-only change records the new render provenance and starts the cell on its spec; a rebuilt image recreates the cell. A cell is only compared on the inputs it carries a stamp for: cells rendered before #1418 carry no render provenance and are compared on spec alone.
- Sibling cells that share the same lineage Config (forked via `kuke run --clone <cell>` or `kuke create cell --clone <cell>`) are unaffected by this command — each clone is its own cell and needs its own `kuke restart <clone-name>` (or stop+start) to reconcile. The reconcile is per-cell, not per-Config.

### Refresh runtime status

**Intent.** Re-introspect containerd + CNI and reconcile `.status` fields for every entity, without touching `.spec` or runtime state.

**Sequence.**

```bash
sudo kuke refresh
```

**Invariants.**

- Exit code 0 on success.
- Side effect: `.status` fields on metadata files updated to match runtime; `.spec` is **never** modified, and no containers are started/stopped/restarted by this command.
- Useful after an out-of-band containerd state change (e.g. crash recovery, manual `ctr` operation) where the daemon's view has drifted.

## Inspection & health

### Version

```bash
kuke version
```

**Invariants.** Exit code 0 by default (including when the daemon is unreachable). Prints `Client: <version>` on stdout always, and — when the daemon is reachable — `Daemon: <version>` on stdout, each version in the build's resolved format (`vMAJOR.MINOR.PATCH[-<offset>-g<sha>][-dirty]`). When the daemon is unreachable the `Daemon:` line is replaced by a `Warning: daemon unreachable: <err>` on stderr while the `Client:` line still prints. A `Warning: version mismatch (…)` line is emitted on stderr when the two versions differ; passing `--strict` makes a mismatch exit non-zero. `--no-daemon` skips the daemon query and prints only the `Client:` line. Both warnings go to stderr, so `kuke version | grep '^Client:'` is suitable for CI.

### Top-level help / no-args invocation

```bash
kuke
kuke --help
kuke <subcommand> --help
```

**Invariants.** Exit code 0 in all three forms. No subcommand prints the help text rather than failing — this is intentional so a bare `kuke` is discoverable.

### Status snapshot (`kuke status`)

**Intent.** Run a single post-`kuke init` health walk that covers daemon liveness, host pre-flight, run-dir state, per-realm storage footprint, and the daemon-vs-in-process parity check across every resource kind — the consolidated equivalent of the manual `kuke get realms` vs `kuke get realms --no-daemon` diff ritual. Full reference: [`docs/site/cli/kuke-status.md`](site/cli/kuke-status.md).

**Sequence.**

```bash
sudo kuke status                                 # human-readable health table
sudo kuke status --json                          # machine-readable shape for CI
sudo kuke status --verbose                       # remediation hint on OK rows too
```

**Invariants.**

- Exit code 0 when every check is OK (or OK mixed with WARN); non-zero when any row is FAIL. The structured report on stdout is the operator-visible failure marker; the non-zero exit is the CI-visible one.
- Sections, in fixed order: `DAEMON` (socket dialable, RPC round-trip, version), `HOST` (containerd reachable, cgroup-v2 mounted with required controllers delegated, CNI plugins under `/opt/cni/bin`), `STATE` (no orphan run-dir sockets, no residual containerd namespaces), `STORAGE` (per-realm snapshot / lease / content-blob counts + summed bytes), `PARITY` (daemon view matches in-process view for `realm`, `space`, `stack`, `cell`, `container`, `secret`, `blueprint`, `config`).
- The `PARITY` section is the cross-kind generalization of the two-line `kuke get realms` daemon-parity diff the `make dev-init` smoke pins — a divergence on any kind is the same regression class.
- `--json` emits the `Report` shape (top-level `ok` bool plus a flat `checks` array; each row carries `section`, `name`, `status` as the `"OK"`/`"WARN"`/`"FAIL"` label, `detail`, optional `remediation`, and on storage rows an optional `storage` payload). `--verbose` prints the remediation hint on OK rows too, not just WARN/FAIL.

### Health digest and reports (`kuke health`)

**Intent.** Ask kukeond for its own health, from the host or from a cell, and read or store the triaged reports a majordomo health sweep produces. Reference: [`docs/site/cli/kuke-health.md`](site/cli/kuke-health.md).

**Sequence.**

```bash
kuke health                                      # checks, kukeond log errors, Failed/Error cells
kuke health --since 6h -o json                   # wider window, stable JSON schema
kuke health --since last-report --exit-code      # 0 clean, 2 findings, 1 failure
kuke health report submit -f report.yaml         # validate and store a triaged report
kuke health reports                              # stored reports, newest first
kuke health report latest                        # one report as markdown
kuke get healthreports                           # the same list, as a kind
kuke get healthreport latest -o yaml             # the stored HealthReport document
kuke delete healthreport <name>                  # delete one report
```

**Invariants.**

- The digest is evaluated in kukeond and reached over the daemon socket only (no `--no-daemon`). Run in a cell that mounts the kukeond socket, it reports the same host facts as on the host.
- Checks cover the `kuke status` host and state set: `containerd`, `cgroup-v2`, `cni-plugins`, `run-dir`, `containerd-ns`. `cni-plugins` inspects the plugins kukeond itself executes, so a missing plugin is `fail`, not the advisory `WARN` of `kuke status`.
- Error-level kukeond log entries in the window are grouped by a signature with timestamps, IDs and numbers masked; each group reports count, first/last seen and a sample. The default window is one hour; `--since last-report` starts at the newest report's `until`, falling back to one hour.
- `Failed` cells are tagged `kukeon` and `Error` cells `workload`, each with full scope and since-time.
- `--exit-code` exits 0 on a clean digest and 2 on findings, printing nothing to stderr in either case; any command failure exits 1. Without the flag, findings exit 0.
- A report is a `v1beta1` `kind: HealthReport` in the `kuke-system` realm. `report submit -f` and `kuke apply -f` take the same create path: both reject a document that fails validation (unknown field, a realm other than `kuke-system`, missing window, cell, summary or findings, a finding without signature, classification, severity or evidence) and store nothing. kukeond assigns `metadata.name` and `spec.createdAt` when omitted and sets `recurring` itself from the previous report. A report is immutable: a stored name is rejected.
- kukeond keeps the newest 50 reports under the system realm's metadata tree; they survive a daemon restart. Storing a report files nothing. `kuke get healthreports` prints what `kuke health reports` prints; `kuke delete healthreport <name>` removes one (`latest` is not resolved for a delete). Reports from before the kind (`<run path>/health`) are not read: kukeond removes that directory at start.
- `--file-issues <owner>/<repo>` on `report submit` is the only path that leaves the host, needs `GH_TOKEN` (set by the `github` connector when the install binds the `gh-token` secret to majordomo), files `kukeon` findings only, and still stores the report when filing fails (exit 1); the missing-token error names `GH_TOKEN` and the opt-in.
- `kuke health issue -f <draft>` renders a diagnosed kukeon defect as JSON (`title`, `body`, `comment`, `marker`) with the same sanitizer, title format and signature marker as `--file-issues`, files nothing, and refuses a draft not classified `kukeon` (exit 1).
- `kuke health issue -f <draft>` accepts the optional `expected`, `actual`, `rootCause`, `suggestedFix` and `acceptance` fields and renders each as its own sanitized body section, omitting empty ones, so a draft without them renders unchanged; `reproduction` renders as one fenced block and the body still ends with the marker.
- `kuke health issue --comment -f <file>` prints the markdown file (`-` reads stdin) redacted by the same sanitizer as plain markdown, not JSON, decodes no draft and contacts nothing; empty or whitespace-only input exits 1 with `comment text is empty`.

### `--no-daemon` future

The `--no-daemon` flag was removed from the remaining daemon-routed workload commands (`apply`, `create`, `run`, `attach`, `delete`, `kill`, `start`, `stop`, `log`, `refresh`) by #222 — that workload-command removal is the current state. The flag is still accepted on `kuke init`, `kuke uninstall`, `kuke purge`, and every `kuke get <kind>` (the `get` kinds were retained per a user override on the original AC so the in-process escape hatch stays available for every resource lookup, not just `get realm` for the daemon-parity check, retired by #223 once `kuke status` (#202) absorbs it). For the true workload verbs (`apply`, `create *`, `run`, `attach`, `delete *`, `kill *`) the in-process branch is **no longer reachable at all**: #566/#588 routed them through the daemon-only client, which ignores `kukeon/noDaemon`, so `KUKEON_NO_DAEMON=true` and the `--run-path` promotion are inert for them. The promotion stays valid only for the surviving daemon-routed-but-promotable callers — `get *`, `purge *`, `log`, `refresh`, `restart`, `start`, `stop`, `doctor cgroups` — plus the bootstrap commands `init` and `uninstall`. The long-term arc deletes that surviving in-process branch entirely under #566.

## Error & edge paths

These are the negative paths most likely to surface a UX regression. Each is verified against the actual CLI.

### Daemon socket missing

**Setup.** Daemon stopped (`sudo kuke daemon stop`) or not yet `kuke init`-ed.

**Invariants.**

- Any daemon-routed command (no in-process mode) exits non-zero with `Error: dial kukeond at /run/kukeon/kukeond.sock: dial unix /run/kukeon/kukeond.sock: connect: no such file or directory`. The path in the message is the resolved socket from flags/config, not a hardcoded constant.
- In-process variants — `kuke get realms --no-daemon`, `kuke purge realm --cascade --force --no-daemon`, or a surviving promotable caller (`get *`, `purge *`, `log`, `refresh`, `restart`, `start`, `stop`, `doctor cgroups`) run with `KUKEON_NO_DAEMON=true` / an explicit `--run-path` — continue to work for in-process-controller-supported operations (subject to root + a usable `/run/containerd/containerd.sock`). The true workload verbs (`apply`, `create *`, `run`, `attach`, `delete *`, `kill *`) route through the daemon-only client and have no in-process fallback — they always require the daemon.
- `kuke daemon start` (when the host **has** been initialized) brings the socket back. `kuke init` brings it back from scratch.

### Cascade-purge that would orphan the daemon

**Invariants.**

- `kuke purge realm kuke-system` without `--cascade` refuses with a child-resources error; exit non-zero; daemon unaffected.
- `kuke purge realm kuke-system --cascade` removes the daemon cell mid-RPC. The issuing command receives a connection-closed error (e.g. `unexpected EOF`) and exits non-zero. The host requires `kuke init` to recover. There is no in-band guard; the operator owns this decision.

### Double `kuke init`

**Invariants.**

- Idempotent. Each provisioning phase reports `already existed` and the container-start phase reports `already running` (never a bare `started` on a healthy re-run); exit code 0; daemon stays up.
- An existing `web-ui-admin` secret is left untouched (same password); the `Web UI login` block prints the user and the read-back command but no `password:` line.

### Image references

**Invariants.**

- `kuke image load --from-docker <missing-ref>` exits non-zero; the docker error (`No such image`) is surfaced in the message.
- `kuke image delete --realm <r> <missing-ref>` exits non-zero with `image "<ref>" not found in realm "<r>"`.
- A cell spec referencing an image absent from the target realm's containerd namespace fails at start-time with the containerd resolver error in the message (auth-denied, ref-not-resolved, etc.); the cell may persist in a half-created state and `kuke purge cell` is the recovery verb.

### Conflicting `kuke run`

**Invariants.**

- `kuke run -f spec.yaml` against an existing cell with a diverging on-disk spec defaults to **warn-and-attach** (post-#986): a one-line `notice: cell "<name>" is OutOfSync with on-disk spec (diverging: ...); attaching to current live state — use \`kuke apply -f\` to update`is written to stderr and the operator is dropped into the live cell. The CLI does **not** mutate the cell on either path. With`--require-synced`(the opt-in strict mode for CI/scripted callers) the same divergence exits non-zero with`live cell "<name>" spec differs from on-disk spec (<fields>) — refusing to attach (--require-synced); use \`kuke apply -f\` to update`. The cell that drove the divergence detection is named explicitly in both shapes so automation can branch. `--require-synced`is a`-f`-only knob; the fused `--from-\*`paths refuse on`--name`collision rather than diverge, and the`<cell>` positional has no source to compare against.
- The fused `--from-blueprint`/`--from-config`/`--clone` paths are **always create + start + attach**: a `--name X` collision against an existing cell exits non-zero with `cell "X" already exists; use \`kuke run X\` to start+attach the existing cell`rather than attaching to it. Use the`<cell>` positional (`kuke run <cell>`) for the start+attach-existing path, or `kuke delete cell <cell>`+ re-run for a fresh materialisation. Without`--name`, the generated `<prefix>-<6hex>` name is probed free against the daemon at the cell's scope, so collisions are not observable at this layer.
- Drift between the live cell's spec and the current Blueprint / Config it was materialised from is reconciled by `kuke restart <cell>` (daemon-side reconcile in `controller.StartCell`, #983; in-place apply for Compatible OutOfSync diffs or recreate on Breaking diffs, P7), not by `kuke run`. `kuke run` itself never mutates the cell on any source path.

### Missing input files

**Invariants.**

- `kuke run -f /missing.yaml` and `kuke apply -f /missing.yaml` exit non-zero with `failed to open file "..." : open ...: no such file or directory`. The error message includes the resolved path the CLI tried.

### Confirmation prompts

**Invariants.**

- `kuke uninstall` (without `-y`) prompts on stdin. EOF or any non-`yes` answer exits non-zero with no destructive side effect. Use `-y` in non-interactive contexts (cron, CI).

## See also

- `<project>/AGENTS.md` — build, smoke-test, and daemon-parity recipe; the end-to-end loop a contributor runs before opening a PR.
- `docs/examples/hello-world.yaml` — minimal Cell spec consumed by `kuke run -f`.
- `internal/consts/consts.go` — source of truth for the `default` / `kuke-system` realm names and namespace suffix.
- Issues that gate future use cases documented here as TODO:
  - #202 — `kuke status` (consolidated host snapshot).
  - #222, #223, #226 — `--no-daemon` removal for daemon-served operations.
