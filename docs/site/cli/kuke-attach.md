# kuke attach

Attach to an Attachable container's `sbsh` terminal.

```
kuke attach <cell> [flags]
kuke att    <cell> [flags]      # alias
```

`<cell>` is a positional argument. `--realm`, `--space`, and `--stack` all default to `default`, so for a cell in the default location you only need the cell name.

## Flags

| Flag           | Default     | Description                                                                             |
| -------------- | ----------- | --------------------------------------------------------------------------------------- |
| `--container`  | (auto-pick) | Container within the cell to attach to (omit to auto-pick the only non-root attachable) |
| `--no-screens` | `false`     | Do not draw the starting and exit screens around the attach session                     |
| `--realm`      | `default`   | Realm that owns the cell                                                                |
| `--space`      | `default`   | Space that owns the cell                                                                |
| `--stack`      | `default`   | Stack that owns the cell                                                                |

Plus all [global flags](kuke.md).

## Container selection

If the cell has exactly one non-root attachable container, `--container` can be omitted. Otherwise, pass `--container` explicitly. Containers must be marked attachable in the cell spec to be a valid target.

## Attaching while a cell starts

You can attach before a cell is ready:

- **The cell is `Pending`, or the container has no running task yet.** `kuke attach` shows a starting screen with the kukeon mark and what the cell is waiting for. It reads the cell every 500 ms and attaches as soon as the container runs. `^C` cancels the wait, and `kuke attach` then exits non-zero.
- **The container is cloning its `repos` or running its `runOn: create` stages.** kuketty serves a boot screen on the terminal socket. It shows the phase and the current repo or stage, and every client attached to the container sees the same screen. When setup succeeds, the session continues in the workload's terminal without any action from you. When a repo or stage fails, the screen names it and shows the error for at most 3 s, then the container exits as before.

The boot screen is on by default. Turn it off for one container with `spec.containers[].tty.bootScreen: off` ([ContainerTty](../manifests/container.md#containertty)), or for the whole daemon with `kukettyBootScreen: off` in the ServerConfiguration (`KUKEOND_KUKETTY_BOOT_SCREEN`, `--kuketty-boot-screen`). The container's value wins. With it off, nothing answers on the terminal socket until setup is done, as before.

## Screens

Around the session, `kuke attach` draws two screens of its own:

- the **starting screen** above, while the cell or its container is still starting;
- an **exit line** printed on the normal screen when the session ends, so it stays in your scrollback. It says whether you detached (the cell is still running, followed by the command that attaches again), the cell exited (with the container's exit code), the cell stopped, or the connection was lost.

The screens are off, and the output is exactly what it was without them, when:

- you pass `--no-screens`;
- `spec.attach.screens` is `off` in the [client configuration](kuke.md) (`~/.kuke/kuke.yaml`), or `KUKE_ATTACH_SCREENS=off` is set;
- stdin or stdout is not a terminal, or `TERM` is `dumb`.

With the screens off, a `Pending` cell is refused as before.

`spec.attach.skipBootScreen: true` (`KUKE_ATTACH_SKIP_BOOT_SCREEN=true`) keeps the starting screen up until the container's setup is done, then attaches straight to the workload's terminal, so you never see the boot screen. It needs the screens on.

```yaml
# ~/.kuke/kuke.yaml
apiVersion: v1beta1
kind: ClientConfiguration
spec:
  attach:
    screens: "on" # on | off
    skipBootScreen: false
```

The colors follow the terminal: 24-bit when `COLORTERM` is `truecolor` or `24bit`, 256 colors when `TERM` names `256color`, 16 colors otherwise, and none when `NO_COLOR` is set.

## Detaching

Press `^]^]` (two consecutive `Ctrl-]` keystrokes) to detach cleanly. The cell keeps running and you can re-attach later with the same command.

If the workload exits or the peer hangs up, the attach loop exits and the CLI returns to your shell. With the screens on, the exit line says how the session ended.

## Examples

```bash
# Attach to a cell in the default location
sudo kuke attach myshell

# Attach to a cell in a non-default location
sudo kuke attach wp --realm default --space blog --stack wordpress

# Explicit container in a multi-container cell
sudo kuke attach web --container debug
```

## Related

- [kuke run](kuke-run.md) — create + start a cell and attach in one step
- [kuke log](kuke-log.md) — one-way log stream instead of an interactive terminal
- [kuke exec](kuke-exec.md) — start a new process in the container instead of joining its terminal
