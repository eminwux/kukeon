---
description: "kuke harness update: render a Kukeon harness CellBlueprint such as claude, codex or shell again from its Source, optionally at another branch, tag or commit."
---

# kuke harness

Render an installed harness Blueprint again.

```
kuke harness update NAME [--ref REF] [--dry-run] [--host ENDPOINT] [--configuration PATH]
```

A **harness Blueprint** is the CellBlueprint of one harness, in realm
`default`, named after it. [`kuke team init`](kuke-team-init.md) renders one
for each harness kukeon ships — `claude`, `codex`, `opencode`, `script` and
`shell` — from `team/harnesses/<name>` of Source `kukeon`, and records where in
`metadata.origin`: the Source, the path, the commit and the `kuke` version.
Teams select harnesses by name and compose against these Blueprints; a team
apply never writes one, and `kuke apply -f` refuses a document that would. See
[Harness Blueprints](../concepts/team.md#shared-blueprints).

## kuke harness update

`kuke harness update NAME` renders harness Blueprint `NAME` again, from the
Source and path its origin records, and replaces it:

- With `--ref REF` — a branch, tag or commit of that Source — it renders it at
  `REF`. This is how to try a harness change from a branch:
  `kuke harness update claude --ref my-branch`.
- Without `--ref`, a harness kukeon ships renders at the revision the running
  `kuke` was built from, and any other at its Source's stored ref.

The new origin records the commit it was rendered at and this `kuke`'s version.
The Source is read through the stored Source of that name, with its git
identity; a Source that is no longer stored fails and names
`kuke create source`. A render that fails writes nothing, and neither does a
`NAME` that is not installed: the error lists the installed harnesses.

The command prints the Configs whose blueprint is `NAME`. They go `OutOfSync`
and take the new Blueprint when their cells restart (`kuke restart`). It also
lists each Config that no longer fits the new Blueprint — for one, a parameter
the new Blueprint requires that the Config does not set — with the reason
kukeond would refuse its cell for, and changes none of them. A team's Configs
are fixed by `kuke team apply NAME`; any other Config (a standalone agent's, a
Shell's) by editing it.

| Flag              | Default | Description                                                                                  |
| ----------------- | ------- | -------------------------------------------------------------------------------------------- |
| `--ref`           | —       | A branch, tag or commit of the harness's Source to render it at.                             |
| `--dry-run`       | `false` | Render and check, and print what would change; write nothing.                                |
| `--host`          | —       | kukeond Unix endpoint. Overrides `KUKEON_HOST` and `ClientConfiguration.spec.host`.          |
| `--configuration` | —       | kuke `ClientConfiguration` path. Defaults to `KUKE_CONFIGURATION`, then `~/.kuke/kuke.yaml`. |

```bash
$ kuke harness update codex --ref 5d2e7a1c90b4
harness codex rendered from kukeon team/harnesses/codex at 5d2e7a1c90b4, kuke v0.13.0
  was kukeon team/harnesses/codex at 3f9c2d1e8a7b, kuke v0.13.0
Configs that use it (they go OutOfSync and take it when their cells restart): acme-dev-codex, kuke-majordomo-codex
Configs that no longer fit it (none was changed: kuke team apply NAME recomposes a team's; edit any other):
  acme-dev-codex: required parameter "NEW_REQUIRED" is not set
```

### After a kuke upgrade

`kuke team init --upgrade`, which [`kuke update`](kuke-update.md) runs, renders
every harness Blueprint again. When one cannot be rendered — Source `kukeon`
unreachable, for one — it keeps its Blueprint, and the warning names it and
`kuke harness update NAME`. A `kuke team apply` of a team that selects a
harness Blueprint another `kuke` version rendered then stops before writing
anything and names the same command:

```
harness blueprint is stale: harness codex was rendered by kuke v0.12.0, and this is kuke v0.13.0; run kuke harness update codex (kuke team init --upgrade renders every harness again)
```
