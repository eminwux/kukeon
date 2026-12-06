---
description: "kuke team: compose Kukeon agent teams from roles and harnesses and apply them to kukeond: apply, update, export, connector and task switches, and team defaults."
---

# kuke team

```
kuke team init      [--force | --reapply | --upgrade]
kuke team apply     NAME | -f FILE                         [--dry-run]
kuke team update    NAME [--repo-file]                     [--dry-run]
kuke team export    NAME [--host-fields] [--explicit-defaults]
kuke team connector enable  TEAM CONNECTOR --role ROLE... [--identity ID] [--dry-run]
kuke team connector disable TEAM CONNECTOR --role ROLE... [--dry-run]
kuke team connector list    TEAM
kuke team task enable  TEAM TASK --role ROLE [--harness HARNESS]... [--schedule CRON] [--dry-run]
kuke team task disable TEAM TASK --role ROLE [--harness HARNESS]... [--dry-run]
kuke team task list    TEAM
kuke team defaults  set [--role R]... [--harness H]...
```

Compose agent teams and apply them to kukeond. kukeond stores each team as a
realm-scoped `Team` document, the settings every team of the realm inherits as
its `TeamDefaults`, and the repositories teams read as
[`Source`](../manifests/source.md) documents (see [Teams](../concepts/team.md)).
Composition — fetching sources, resolving roles and harnesses, rendering
blueprints and configs — runs in `kuke`; no `kuke team` command creates or
starts cells.

| Command                                       | Does                                                                                   |
| --------------------------------------------- | -------------------------------------------------------------------------------------- |
| [`kuke team init`](kuke-team-init.md)         | Apply the `kuke` system team (majordomo); create the realm's first `TeamDefaults`.     |
| [`kuke team apply`](#kuke-team-apply)         | Recompose a stored team, or compose and store a Team document.                         |
| [`kuke team update`](#kuke-team-update)       | Preview and apply newer source versions and the repository's `kuketeam.yaml`.          |
| [`kuke team export`](#kuke-team-export)       | Print a stored team as a repository's `kuketeam.yaml`.                                 |
| [`kuke team connector`](#kuke-team-connector) | Give roles of a stored team a connector, take it away, list what each Config resolves. |
| [`kuke team task`](#kuke-team-task)           | Switch a task's schedule on or off, for every harness or one; list the task Configs.   |
| [`kuke team defaults`](#kuke-team-defaults)   | Replace the default role or harness list.                                              |

A team is created with [`kuke create team`](kuke-create.md#kuke-create-team)
and a Source with [`kuke create source`](kuke-create.md#kuke-create-source);
[`kuke source show`](kuke-source.md) lists what a Source offers. The generic
verbs work on the same stored kinds:
[`kuke get team`](kuke-get.md#teams), [`kuke get teamdefaults`](kuke-get.md#teams),
[`kuke get sources`](kuke-get.md#sources),
[`kuke delete team`](kuke-delete.md#teams),
[`kuke delete source`](kuke-delete.md#sources) and
[`kuke apply -f`](kuke-apply.md#teams). The web UI's Teams page calls the same
code.

Every subcommand takes the connection flags:

| Flag              | Description                                                                                  |
| ----------------- | -------------------------------------------------------------------------------------------- |
| `--host`          | kukeond Unix endpoint. Overrides `KUKEON_HOST` and `ClientConfiguration.spec.host`.          |
| `--configuration` | kuke `ClientConfiguration` path. Defaults to `KUKE_CONFIGURATION`, then `~/.kuke/kuke.yaml`. |

`init`, `apply` and `kuke create team` print one note when old team files from
an earlier release are still under `~/.kuke`: they are no longer read, and
nothing is converted (see [Upgrading from host files](../concepts/team.md#upgrading-from-host-files)).

## kuke team apply

```
kuke team apply NAME [--dry-run]
kuke team apply -f FILE [--dry-run]
```

`kuke team apply NAME` recomposes a team from its stored Team and its
[recorded source commits](../concepts/team.md#source-versions), without
consulting its repository's `kuketeam.yaml`, applies it and has kukeond prune
the Configs it no longer renders. Run it after the `TeamDefaults` or a stored
Source changed (a change to either reaches a team only when it is recomposed),
or after a `kuke` upgrade. It does not pick up role or harness definitions that
changed upstream; [`kuke team update`](#kuke-team-update) does.
`kuke team apply kuke` equals `kuke team init --reapply`.

`kuke team apply -f FILE` composes the Team document in FILE and stores it,
creating the team when it is new. FILE is what `kuke get team NAME -o yaml`
prints and what a repository's `kuketeam.yaml` is. When it has no
`spec.projectSource`, the stored team's is kept, and the stored team's secret
bindings are kept beneath the file's own. A `status` in FILE is ignored. Only
sources that are new, or whose repository or ref changed, move from their
recorded commits. The name `root` is reserved.

```sh
kuke get team web -o yaml > web.yaml
$EDITOR web.yaml
kuke team apply -f web.yaml --dry-run
kuke team apply -f web.yaml
```

| Flag           | Default | Description                                 |
| -------------- | ------- | ------------------------------------------- |
| `-f`, `--file` | —       | Team document to compose and store.         |
| `--dry-run`    | `false` | Print what would be applied; write nothing. |

Exactly one of `NAME` and `-f` is required. A name with no stored team fails
and names `kuke create team NAME --source ADDRESS`. Like `create team`,
`apply -f` stores a [Source](../manifests/source.md) for every source the file
defines with an address, unless one of its name is stored, and stores the Team
with references to them. `--dry-run` prints the same
[preview](../concepts/team.md#previewing-a-change) as `create team --dry-run`.
Output is the same as
[`kuke create team`](kuke-create.md#preview-application-and-recovery):

```
Applied 7 resources; stored team web.
Pruned configs: web-old-claude
No cells created or started.
```

A team whose roles declare [`cells`](../concepts/team.md#declared-cells) gets
the ones that do not exist yet, created from their Configs, and started when
their entry says `start: true`. A declared cell that exists is left as it is.
The plan lists the cells to create, and the result replaces
`No cells created or started.` with what was done:

```
Applied 9 resources; stored team web.
Cells created: web-dev-1 (config web-dev-claude), web-dev-2 (config web-dev-codex, started)
Declared cells that exist (left as they are): web-dev-0
Warning: cell web-rev-1 is not created from config web-rev-claude: a cell of that name exists, created from Config other-rev-claude; it is left as it is
```

A declared name that a cell of another Config holds is skipped with that
warning. When a cell cannot be created or started, the result names it and
why (`Cell web-dev-1 (config web-dev-claude) failed: …`) and the command exits
non-zero; the team stays applied, and the next apply creates the cells that are
still missing.

## kuke team update

```
kuke team update NAME [--repo-file] [--dry-run]
```

Read what each of the team's source refs points to now and, when the team uses
it, the `kuketeam.yaml` of its repository at the team's project ref. Print what
changes in the Team, its Configs and their blueprints, with sensitive values
masked, and then apply exactly that. See
[Updating a team](../concepts/team.md#updating-a-team) for what is compared,
kept and replaced.

| Flag          | Default | Description                                                                                                                                                                                   |
| ------------- | ------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `--dry-run`   | `false` | Print the preview; write nothing.                                                                                                                                                             |
| `--repo-file` | unset   | For a team that does not record whether it uses the file: use it, and record that. `--repo-file=false` records that it does not. Unset does not use the file and leaves the choice for later. |

```
$ kuke team update web --dry-run
Update of team web
Sources:
  agents  branch main at 222222222222 -> branch main at 444444444444
  project  branch main at 111111111111 (unchanged)
kuketeam.yaml: used
The stored Team was edited since it was last imported.

update Team web (default)
  ... 12 unchanged lines
      - name: dev
        source: agents
        path: dev
  +     needs:
  +       image:
  +         - go
  +         - root
...
Dry run: nothing was applied or created.
```

- `Up to date.` means no document, version or newly made choice would change,
  and nothing is applied. When only commits changed, applying records them.
- When the team or anything the preview depends on changes before the apply,
  the command fails with `the team changed since the preview; nothing was
written`. Run it again for a new preview.
- A `--repo-file` value that contradicts what the team records is refused. The
  error names the `kuke create team … --force` that changes it.
- The `kuke` and `default` system teams are refused: they move with
  `kuke team init --upgrade`.
- No existing cell is changed. The result lists each running cell that does
  not have the update yet, with what it needs: a restart, or a recreate (which
  its restart does), or nothing more when its Config was removed.
- The preview lists the [declared cells](../concepts/team.md#declared-cells)
  that do not exist (`Cells to create:`), and the apply creates them. A missing
  declared cell is something to apply: with no document change, the preview
  says `No document changes: applying creates the declared cells that are
missing.` instead of `Up to date.`
- It needs a kukeond that is as new as `kuke`. An older one is refused
  before anything is written.

## kuke team export

```
kuke team export NAME [--host-fields] [--explicit-defaults]
```

Print the stored Team `NAME` as a repository's `kuketeam.yaml`: its name, the
project's address, each source with its address and ref, and the declared
roles, harnesses and connectors. Addresses are written in the short
`host/owner/repo` form where the address allows it. The file reads back on any
host: commit it as the project's `kuketeam.yaml`, or pass it to
`kuke create team NAME -f FILE`.

| Flag                  | Description                                                                                                                                                                             |
| --------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `--host-fields`       | Keep what only means something on this host: `metadata.realm`, the stored Source names (`source:`), the project's ref and the entries' own refs, the git identities and `spec.secrets`. |
| `--explicit-defaults` | Write the role, harness and connector lists the team inherits from the `TeamDefaults` out, with a definition for every source they read.                                                |

Without `--host-fields` the export leaves those out: the project carries only
its address (its ref is the checkout the team was created from), and each
source its address and ref — the entry's own, else its Source's. With
`--host-fields`, `kuke create team NAME -f <export> --force` stores the same
Team.

```
$ kuke team export kukeon
apiVersion: v1beta1
kind: Team
metadata:
    name: kukeon
spec:
    projectSource:
        name: project
        url: github.com/eminwux/kukeon
    sources:
        - name: agents
          url: github.com/eminwux/agents
          branch: main
          clonePath: /home/user/agents
    roles: …
```

## kuke team connector

```
kuke team connector enable  TEAM CONNECTOR --role ROLE... [--identity ID] [--dry-run]
kuke team connector disable TEAM CONNECTOR --role ROLE... [--dry-run]
kuke team connector list    TEAM
```

A role's cells get a connector the role does not ask for itself — GitHub access
for majordomo's health sweep, for example — through the role's entry in the
stored team (`spec.roles[].connectors`, see
[Connectors](../concepts/team.md#connectors)). `enable` and `disable` edit that
entry of the stored Team and apply the team, exactly as `kuke team apply -f` of
the edited declaration would; the repository's `kuketeam.yaml` is not read or
changed (`kuke team export` writes the entry back to a file). The Edit team
form's **Credentials → Per-role access** switches make the same change.

| Flag         | Description                                                                                                                                     |
| ------------ | ----------------------------------------------------------------------------------------------------------------------------------------------- |
| `--role`     | A role the team selects. Required; repeat it for several roles.                                                                                 |
| `--identity` | `enable` only: the stored identity that fills the connector, `name[@realm[/space[/stack]]]`. Unset keeps the entry's identity; `""` removes it. |
| `--dry-run`  | Print what would be applied (the plan of `kuke team apply --dry-run`) and write nothing.                                                        |

`enable` adds `connectors: { CONNECTOR: {} }` to each role entry that does not
enable the connector yet; without `--identity` the entry names no identity, so
the connector resolves through the Stack, Space and Realm defaults. Enabling
what is already enabled changes nothing in the declaration. `enable` never
writes the older `needs.secrets` spelling, and reads it as enabled: for
`github`, `needs.secrets: [gh-token]`.

`disable` removes the entry and every name in the role entry's `needs.secrets`
that selects the connector (each method's secret name and aliases: for
`github`, `github-token` and `gh-token`); a `needs` left empty is omitted. If a
Config of the role would still render the connector — the role's definition
lists it, or the team's harness entry asks for its secret — nothing is written
and the error says so.

```
$ kuke team connector enable kuke github --role majordomo
Connector github enabled for role majordomo of team kuke.
Applied 5 resources; stored team kuke.
No cells created or started.
Missing secrets (cells will not start until they exist):
  gh-token  →  kuke create secret gh-token --realm default --from-file /path/to/token
A running cell keeps what it started with; kuke restart <cell> renders it again.
```

Refused before anything is written:

- a team that is not stored (`kuke create team` creates one);
- a role the team does not select (the error lists its roles);
- a connector not in the catalog (the error lists the known ones);
- a connector that authenticates a harness (`claude`, `codex`) or is a
  registry credential: choose its method and identity in the team's
  `spec.connectors`, with `kuke team apply -f` or the Edit team form;
- a team whose `spec.roles` is inherited from the defaults: it has no role
  entry to change. Declare its roles first with
  `kuke team export TEAM --host-fields --explicit-defaults > TEAM.yaml`, then
  `kuke team apply -f TEAM.yaml`.

`list` prints one row per Config of the team and connector it resolves, read
from the stored Team and the Configs' `status.connectors` with no fetch — the
data of the team page's Connectors section. `IDENTITY` is what fills the
connector and its level, as `kuke get configs -o wide` prints it (`-` for a
login, `MISSING` for a required connector no identity fills); `SET BY` is
`team` when the role entry enables the connector (either spelling) and
`definition` when the role's definition or its harness asks for it.

```
$ kuke team connector list kuke
ROLE       CONFIG                              CONNECTOR  METHOD  IDENTITY          SET BY
---------  ----------------------------------  ---------  ------  ----------------  ----------
majordomo  kuke-majordomo-claude               claude     login   -                 definition
majordomo  kuke-majordomo-claude               github     token   gh-token (realm)  team
majordomo  kuke-majordomo-claude-health-sweep  claude     login   -                 definition
majordomo  kuke-majordomo-claude-health-sweep  github     token   gh-token (realm)  team
```

No `kuke team connector` command creates, reads or prints a secret. A running
cell keeps the connectors it started with; `kuke restart` it to render the
change.

## kuke team task

```
kuke team task enable  TEAM TASK --role ROLE [--harness HARNESS]... [--schedule CRON] [--dry-run]
kuke team task disable TEAM TASK --role ROLE [--harness HARNESS]... [--dry-run]
kuke team task list    TEAM
```

A team renders one task Config per role × harness, and the role's entry in the
stored team sets each task's schedule (see
[Scheduling a task](../concepts/team.md#scheduling-a-task)). `enable` and
`disable` switch that schedule on (`suspend: false`) or off (`suspend: true`)
in the task entry and apply the team, exactly as `kuke team apply -f` of the
edited declaration would. They do not select or deselect the task: a task
switched off keeps its Config and still runs with `kuke run`. The Edit team
form's **Tasks and schedules** step makes the same change.

| Flag         | Description                                                                                                       |
| ------------ | ----------------------------------------------------------------------------------------------------------------- |
| `--role`     | The role whose task to switch. Required; several roles can declare a task of the same name.                       |
| `--harness`  | Switch the task on this harness of the team only. Repeatable; without it the switch covers every harness.         |
| `--schedule` | `enable` only: also set the task's schedule (five-field cron or `@hourly`, `@daily`, `@weekly`, `@monthly`, UTC). |
| `--dry-run`  | Print what would be applied (the plan of `kuke team apply --dry-run`) and write nothing.                          |

With `--harness` the command sets `suspend` (and `schedule`, when given) in the
task entry's `harnesses.<harness>` and leaves the entry's own values alone.
Without it, it sets the entry's `suspend` (and `schedule`) and removes
`suspend` from every override of that entry, so the switch covers every
harness; an override left with no value is removed. A role entry that omits
`tasks` selects every task the role declares; the command first lists each of
them by name, so they all stay selected.

```
$ kuke team task enable kuke health-sweep --role majordomo --harness claude
Schedule of task health-sweep switched on for role majordomo on harness claude of team kuke.
Applied 5 resources; stored team kuke.
No cells created or started.
```

Refused before anything is written:

- a team that is not stored (`kuke create team` creates one);
- a role the team does not select (the error lists its roles);
- a task the role entry does not list, or the role does not render (the error
  lists its tasks);
- a harness that is not one of the team's, or on which the role does not
  render the task (the error lists the harnesses it does);
- a switch that leaves a harness with `suspend` set and no schedule: give one
  with `--schedule`;
- a team whose `spec.roles` is inherited from the defaults: it has no role
  entry to change. Declare its roles first with
  `kuke team export TEAM --host-fields --explicit-defaults > TEAM.yaml`, then
  `kuke team apply -f TEAM.yaml`.

`list` prints one row per task Config of the team, read from the stored
Configs with no fetch. `HARNESS` is the Config's `kukeon.io/harness` label (`-`
on a Config rendered before the label existed, until the team's next apply).
`STATE` is `on`, `suspended`, or `manual` for a task with no schedule. `NEXT`
is the next fire time kukeond's scheduler reports, `-` while suspended.

```
$ kuke team task list kuke
ROLE       TASK          HARNESS  CONFIG                              SCHEDULE  STATE      NEXT
---------  ------------  -------  ----------------------------------  --------  ---------  --------------------
majordomo  health-sweep  claude   kuke-majordomo-claude-health-sweep  @hourly   on         2026-11-25T10:00:00Z
majordomo  health-sweep  codex    kuke-majordomo-codex-health-sweep   @hourly   suspended  -
```

## kuke team defaults

The defaults are the realm's `TeamDefaults` (`kuke get teamdefaults`).

### kuke team defaults set

```
kuke team defaults set [--role R]... [--harness H]...
```

Replace the default role list, the default harness list, or both; a list whose
flag is not given is left as it is. Each `--role` is a current default's
`NAME` or `[NAME=]SOURCE:PATH` in a stored Source; without `NAME=` the entry is
named after the path's last element (`agents:dev` is `dev`). Each `--harness`
is the `NAME` of an installed harness (`kuke get blueprints`); one that is not
installed, and `shell`, which is not a role harness, are refused.

```sh
kuke team defaults set --role dev --role pm=agents:pm --harness claude
```

Connectors, parameters and secret bindings are set by applying a whole
`TeamDefaults` document with [`kuke apply -f`](kuke-apply.md#teams).

Every command that changes the `TeamDefaults` — `defaults set` and
`kuke apply -f` of a `TeamDefaults` — prints the stored teams that inherit from
it and the command that recomposes each, because a defaults change recomposes
nothing by itself. A stored `TeamDefaults` with a `spec.defaults.sources` list
is refused with an error naming `kuke create source`, and nothing is written:

```
Defaults updated.
Teams inheriting the defaults (not recomposed): web, docs
  kuke team apply web
  kuke team apply docs
```
