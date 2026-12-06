---
description: "kuke root command reference: the persistent flags every subcommand takes, like --run-path, --host, --no-daemon and --log-level, environment variables, examples."
---

# kuke (root)

```
kuke [global flags] <subcommand> [args]
```

The `kuke` binary is the client CLI. It parses flags, opens a connection to `kukeond`, sends a request, and formats the response.

## Persistent flags

These flags apply to every `kuke` subcommand. Defaults are shown in parentheses.

### `--run-path` (`/opt/kukeon`)

Where Kukeon stores on-disk metadata for realms, spaces, stacks, cells, and containers. Must be writable by the process running `kuke` — typically root, or a member of the `kukeon` group when talking to the daemon over its group-readable socket.

### `--configuration` (`$HOME/.kuke/kuke.yaml`)

Path to a `ClientConfiguration` YAML. If the file doesn't exist, Kukeon falls back to command-line flags, environment variables, and hardcoded defaults — a missing config file is not fatal.

### `--containerd-socket` (`/run/containerd/containerd.sock`)

Path to the containerd socket. Only used when running in in-process mode; when talking to the daemon, containerd is accessed by the daemon, not the client.

### `--host` (`unix:///run/kukeon/kukeond.sock`)

The daemon endpoint. Today only the `unix://` scheme is supported. The `ssh://user@host` scheme is reserved for a future remote-management feature; don't use it yet.

### `--no-daemon` (only on `init` / `uninstall` / `purge` / `get <kind>`)

Bypass `kukeond` and run the operation in-process. Requires root: the client now directly touches containerd, CNI, and cgroups.

`--no-daemon` is **not** a root-persistent flag — it is only accepted on `kuke init`, `kuke uninstall`, `kuke purge`, and every `kuke get <kind>` (see #222; the `get` kinds were retained per a user override on the original AC so the in-process escape hatch stays available for every resource lookup, not just `get realm`). For the other promotable callers that don't carry the flag — `log`, `refresh`, `restart`, `start`, `stop`, `doctor cgroups` — reach the in-process path via `KUKEON_NO_DAEMON=true` in the environment or via an explicit `--run-path /path` (which auto-promotes to in-process mode so a caller-supplied run-path is never silently sent to the wrong daemon). The true workload verbs (`apply`, `create *`, `run`, `attach`, `delete *`, `kill *`) route through the daemon-only client after #566/#588: they ignore `kukeon/noDaemon`, so neither `KUKEON_NO_DAEMON=true` nor `--run-path` promotes them — they always require the daemon.

`kuke image *` is daemon-independent by design and is always in-process regardless of any of these knobs.

Don't run two in-process commands at the same time — they'll race on the same on-disk state.

In-process `start`, `stop`, `refresh` and `purge` are **not** serialised against a running `kukeond`: the per-cell lock that orders the daemon's lifecycle verbs against its reconcile tick is an in-process mutex, not a file lock, so it does not reach a second process (#1569). Use the in-process path for these verbs only while the daemon is stopped — it is the escape hatch for when the daemon is down, not a second way to drive a live one.

### `--verbose`, `-v` (`false`)

Turn on structured slog output to stderr. Pair with `--log-level debug` for the chattiest view.

### `--log-level` (`info`)

One of `debug`, `info`, `warn`, `error`. Controls log verbosity when `--verbose` is set.

## Environment variables

Every flag also has a corresponding `KUKE_*` environment variable (check via `--help` on a subcommand, or see `cmd/config/env.go`). Flags beat env vars beat the config file beats built-in defaults.

## Examples

```bash
# Talk to a non-default socket
kuke --host unix:///tmp/kukeond.sock get realms

# Bypass the daemon (in-process via env var) — surviving promotable callers only
sudo KUKEON_NO_DAEMON=true kuke get cells --realm default --space default --stack default

# Bypass the daemon (in-process via --run-path promotion)
sudo kuke purge realm myrealm --cascade --force --run-path /opt/kukeon

# Verbose debug of a single apply
sudo kuke apply -f cell.yaml --verbose --log-level debug
```

## Subcommands

See [Commands overview](commands.md) for the list. The [`kuke team`](kuke-team.md) subcommands take their own `--host` and `--configuration` flags and ignore `--run-path`, `--no-daemon`, `--verbose` and `--log-level`: composition always talks to the daemon, which stores the teams.
