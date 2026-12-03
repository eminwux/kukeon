# Role assets and shared materialization

Each `team/roles/<name>/` tree contains role data: canonical `AGENTS.md`, `role.yaml`,
optional `config/` files, and bundled `skills/<skill>/SKILL.md` directories. A
`CLAUDE.md` symlink to `AGENTS.md` is what Claude loads, and is required for the
`claude` harness. A role safe to run on a login folder shared with other roles
and with the user declares `spec.hostIdentity: true`; composition records it on
each Config as the `kukeon.io/host-identity: "true"` label, and only such a
Config can use a
[host login identity](../../docs/site/concepts/connectors.md#host-login-identities).
`majordomo` and `agent` declare it. Role knowledge and skill references remain in the selected tree; installation code
lives once in [`scripts/materialize-role.sh`](../scripts/materialize-role.sh).

```sh
make -C /path/to/kukeon claude ROLE=team/roles/majordomo
make -C /path/to/kukeon codex ROLE=team/roles/majordomo
make -C /path/to/kukeon opencode-openrouter ROLE=team/roles/majordomo
```

For an additional role, set `ROLE` to its existing `team/roles/<name>` directory.
The majordomo role also provides a thin role-local Makefile, so
`make -C /path/to/kukeon/team/roles/majordomo codex` calls the same shared script.
Additional roles can use the same three-target wrapper without duplicating
installation logic.

`team/roles/operator` is a symlink to `team/roles/majordomo`, the role's former
name. Releases up to v0.10.0 read that path from the `main` branch in
`kuke team init` and when a `kukeon-operator-*` cell starts, so it stays until
those installs have upgraded. New references use `team/roles/majordomo`.

The default `ROLE` is `team/roles/majordomo`. Paths resolve from the source checkout
(the directory selected with `make -C`), independently of the caller's directory.
The shared installer requires POSIX sh, make, and standard filesystem utilities;
it does not require Go, YAML tooling, network access, a daemon, or authentication.
It can also be called directly as `sh team/scripts/materialize-role.sh ROLE_DIR TARGET`.

## Materialization contract

The installer requires `AGENTS.md` and `role.yaml`, then installs each immediate
`skills/*` directory containing `SKILL.md`, including bundled references. Keep
`spec.skills` synchronized with this tree: those manifest paths are
source-checkout relative and are consumed by composition; the filesystem
installer follows the role-tree layout without parsing YAML. Claude's declared
`settings` path is role-relative and is passed by the launcher.

| Harness  | Role instructions                                                                                                                           | Skill directory                              | Configuration                                                                                                                                   |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------- |
| Claude   | Passed at launch: `--add-dir <role>` with `CLAUDE_CODE_ADDITIONAL_DIRECTORIES_CLAUDE_MD=1` loads the role's `CLAUDE.md`; nothing is written | `${CLAUDE_CONFIG_DIR:-$HOME/.claude}/skills` | The launcher passes the selected role's settings file with `--settings`                                                                         |
| Codex    | Passed at launch: the role's `AGENTS.md` as `-c developer_instructions=…`; nothing is written                                               | `$HOME/.agents/skills`                       | The launcher uses the selected role's sandbox/approval settings; existing Codex config is preserved                                             |
| OpenCode | Linked at `${XDG_CONFIG_HOME:-$HOME/.config}/opencode/AGENTS.md`                                                                            | `$HOME/.agents/skills`                       | If the role supplies `config/opencode.json`, link it at `$OPENCODE_CONFIG` or the native config directory; otherwise preserve existing settings |

A role run on the `claude` harness must have a `CLAUDE.md` (a symlink to
`AGENTS.md` is enough): composition fails and names the file otherwise.

### Skills are copied under the reserved `kuke-` prefix

Every skill a role ships is named `kuke-<role>-<skill>`, and the `kuke-` prefix
is reserved for this project's skills: the installer refuses a role skill
without it and never touches an entry without it. Skills are **copied**
(following symbolic links in the source), so a login folder does not depend on
the role checkout staying in place. `CLEAN_SKILLS` decides what happens to the
`kuke-*` entries already in the skills folder:

| Action                                         | `CLEAN_SKILLS=false` | `CLEAN_SKILLS=true` |
| ---------------------------------------------- | -------------------- | ------------------- |
| Delete existing `kuke-*` entries first         | No                   | Yes                 |
| Install or overwrite this role's `kuke-*` ones | Yes                  | Yes                 |
| Change entries without the `kuke-` prefix      | Never                | Never               |

Unset or empty means `true`; any other value stops the start with a message
naming `CLEAN_SKILLS`. In a team cell kukeond sets it (see
[Runtime repository and parameter bindings](../../docs/site/concepts/team.md#runtime-repository-and-parameter-bindings));
by hand, export it before `make`. Use `false` when several roles share one
login folder, so starting one role does not remove the others' skills.

Each skill is copied to a temporary sibling and then swapped in. A destination
that is a symbolic link (what older installers made) is unlinked, never written
through, so its target is unchanged; a destination directory is moved aside and
deleted after the swap. Installs into one skills folder take turns on a lock
file there (`.kuke-install.lock`, with `flock`, or a `.kuke-install.lock.d`
directory where `flock` is missing), and each install first removes the
`.kuke-new.*` / `.kuke-old.*` leftovers of an interrupted run. Reruns are
idempotent.

The installer never writes `CLAUDE.md` or `AGENTS.md` into a Claude or Codex
login folder, so a file the user already has there is unchanged and does not
block the start; a Codex `AGENTS.override.md` no longer blocks it either,
because the role's instructions no longer come from `AGENTS.md`. OpenCode keeps
the old rule: a conflicting `AGENTS.md` or `opencode.json` is reported before
anything is installed. The installer does not change authentication or launch
any agent or workload.

Both launch forms load the role's instructions whatever the launch directory.
Copying instructions into a skills directory alone would not load role policy.
See the official [Claude memory](https://code.claude.com/docs/en/memory),
[Codex instructions](https://developers.openai.com/codex/guides/agents-md),
[OpenCode rules](https://opencode.ai/docs/rules/), and
[OpenCode skills](https://opencode.ai/docs/skills/) contracts.

`make test` exercises majordomo installation plus a second role fixture with two
skills and no per-role executable code. Checks include role selection, native
paths, directory overrides, reruns, both `CLEAN_SKILLS` values, replaced
symbolic links, concurrent and interrupted installs, user instruction files,
and bundled references.
