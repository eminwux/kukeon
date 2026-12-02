# Agent role

`agent` is the role of kukeon's `default` team: a general-purpose Claude or
Codex agent that knows it runs in a kukeon cell and nothing more. It has no
skills, no tasks, no image needs and no host mounts, so its Configs use the
shared default-posture blueprints (`claude`, `codex`).

The `default` team composes it into two **agent templates**,
`default-agent-claude` and `default-agent-codex`, labelled
`kukeon.io/template: "true"`. A template is not run itself: New agent
(`kuke create agent --harness claude|codex`, or the web UI's New agent page)
copies one into a Config of its own and starts its first cell. See
[Teams → The default team](../../../docs/site/concepts/team.md#the-default-team).

[`AGENTS.md`](AGENTS.md) is the canonical role policy; every claim in it is
backed by a page under [`docs/site/concepts`](../../../docs/site/concepts).
[`CLAUDE.md`](CLAUDE.md) is a relative symlink to it, which Claude loads
through `--add-dir`; Codex gets `AGENTS.md` as `developer_instructions` at
launch. Neither is written into the agent's login folder. Claude's `settings`
path in [`role.yaml`](role.yaml) is role-relative.

The role declares `spec.hostIdentity: true`, so its templates, and every agent
made from one, carry the `kukeon.io/host-identity: "true"` label. It ships no
skills, so its installer run copies nothing; with `CLEAN_SKILLS=true` (the
default) it still removes other roles' `kuke-*` skills from the login folder.

Operating kukeon (cells, configs, teams, connectors, the daemon) stays with
the [majordomo role](../majordomo/README.md): an `agent` cell has no daemon
access.
