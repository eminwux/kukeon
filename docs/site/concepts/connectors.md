---
description: "What Kukeon connectors and identities are: how cells get harness logins, API tokens, git identities and registry credentials, with defaults and overrides."
---

# Connectors

A **connector** is a kind of access a cell needs: the login of its harness, a
token for an API, the identity it clones, pushes and signs with, the credential
a Realm pulls private images with. An **identity** is one stored
[Secret](../manifests/secret.md) that fills a connector — a subscription token,
a work GitHub token, a bot's SSH key.

Connectors separate three decisions that used to be one:

| Decision                                 | Made by                                  | Where it lives                              |
| ---------------------------------------- | ---------------------------------------- | ------------------------------------------- |
| Which connectors a cell requires         | the role and its harness                 | components of the blueprint and the Config  |
| Which identity fills each one by default | the operator, once                       | Realm, Space or Stack `spec.defaults`       |
| Which identity one team or one cell uses | the team (`connectors`) or `--connector` | the Config's fill, or the cell's provenance |

So a token is stored once, picked by name, and replaced in one place.

!!! warning "Trusted network only"

    `kuke serve` — the web UI and its `/api/connectors` endpoints — asks for
    the `root` login ([Sign in](https://github.com/eminwux/kukeon/blob/main/docs/web-server.md#sign-in)) but serves plain
    HTTP, and it can be bound to any address. Anyone signed in can create
    identities, change defaults and start cells that use them. Run it on a
    trusted network or loopback, or behind a TLS proxy. No API response or
    error prints secret material; only a named
    `kuke get secret <name> -o yaml|json` does.

## The connectors kuke ships

Each connector is one file under
[`team/connectors/<name>/connector.yaml`](https://github.com/eminwux/kukeon/tree/main/team/connectors).

### `claude`

How a Claude Code cell authenticates. The three methods exclude each other;
`kuke team` enables exactly one on every claude Config.

| Method             | Component                 | Delivery                  | Identity                                              |
| ------------------ | ------------------------- | ------------------------- | ----------------------------------------------------- |
| `manual`           | `claude-manual`           | the harness state volume  | a login identity: a Volume holding the login          |
| `subscription-key` | `claude-subscription-key` | `CLAUDE_CODE_OAUTH_TOKEN` | opaque Secret: a token from `claude setup-token`      |
| `api-key`          | `claude-api-key`          | `ANTHROPIC_API_KEY`       | opaque Secret: an Anthropic API key, billed per token |

`manual` is the default: it is what a cell did before connectors existed. Its
identity is a [login identity](#login-identities), created and logged in to
with `kuke connector login claude`. A `subscription-key` token is valid for a year
and serves every role, so it is the method to choose when cells of several
roles — or a headless task with an empty state volume — must start
authenticated.

### `codex`

How a Codex cell authenticates. Same shape: one method per codex Config.

| Method         | Component            | Delivery                 | Identity                                                            |
| -------------- | -------------------- | ------------------------ | ------------------------------------------------------------------- |
| `manual`       | `codex-manual`       | the harness state volume | a login identity: a Volume holding the `codex login`                |
| `api-key`      | `codex-api-key`      | `OPENAI_API_KEY`         | opaque Secret: an OpenAI API key                                    |
| `access-token` | `codex-access-token` | `CODEX_ACCESS_TOKEN`     | opaque Secret: a Codex access token (Business and Enterprise plans) |

### `github`

GitHub API access for the `gh` CLI: one method, `token`, delivered as
`GH_TOKEN` through the `github-token` slot, with the `gh` image capability. The
token is never a git credential by itself — clone, push and signing use the
`git` connector.

The one way to use the token for git is to ask for it (issue #1693): with
**Also use this token for git on github.com** on the web form, or
`kuke connector import github --git`, the same token is also stored as a `git`
identity — `basic-auth`, username `x-access-token`, `hosts: github.com` — that
records the github identity it came from in the reserved identity key
`kukeon.io/token-from`. Storing the github identity again with git on rotates
that linked git identity too; with git off, the linked git identity keeps the
previous token, and the CLI and the web form warn about it. The web form has a
**Make this the … default** box for each of the two identities: GitHub's
default and git's are set, kept or replaced separately. See
[Use your GitHub token](../guides/git-credentials.md#1-use-your-github-token).

### `git`

The identity a cell clones, pushes and signs with. A git identity is one
`ssh-key`, `basic-auth` or `opaque` Secret that also carries readable facts:

| Field               | Type              | Meaning                                                                                                |
| ------------------- | ----------------- | ------------------------------------------------------------------------------------------------------ |
| `hosts`             | list              | Hosts or URL prefixes the Secret authenticates (`github.com`); required for `ssh-key` and `basic-auth` |
| `author`            | `Name <email>`    | Commit author                                                                                          |
| `committer`         | `Name <email>`    | Committer; git falls back to the author                                                                |
| `sign`              | `commits`, `tags` | What to sign with the key (`ssh-key` only)                                                             |
| `allowedSignersRef` | secret reference  | Allowed-signers file used to verify (`ssh-key` only)                                                   |

A git identity stored from a GitHub token also carries `kukeon.io/token-from`, the
github identity the token was copied from. Keys under `kukeon.io/` are reserved:
kukeon writes them, every connector accepts them without declaring a field, and
the delivery handler does not expand them.

The web UI also records the GitHub account a token was checked against, in
`kukeon.io/account`, on the github identity and on the git identity stored with
it. kukeond checks an identity's reserved keys when it renders a cell, and one
built before this key refuses the identity (`identity key "kukeon.io/account"
is reserved`): it stores it, but a cell that uses it does not render. Upgrade
kukeond before, or together with, the `kuke` that runs `kuke serve`. Identities
already stored with the key work as they are once kukeond is upgraded.

`git.identityRef` names such a Secret — on a Realm, Space or Stack default, on a
Config's `git` block, or on one repo's `git`. When a cell is rendered the daemon
expands it into author, committer, one credential per host and, for an SSH key,
signing with the same key. A field written next to the reference wins over the
identity's, so a Config can keep the identity's key and credentials and state
its own author. The rendered cell never carries the reference, only the result.

A role with `needs.repos` requires the connector. It is optional for the cell
to start: a public repository clones without an identity.

#### Author-only identities

An `opaque` git identity is **author-only**: it carries `author` (required) and
`committer`, and no key. `hosts`, `sign` and `allowedSignersRef` are rejected
on it. Its stored value is the fixed placeholder `kukeon:git-author-only`, which
nothing reads. It is for a user without an SSH key who still wants commits made
under their name.

- A cell whose default names it gets the author and committer, no credential
  and no signing.
- Named on one repo's `git.identityRef`, it sets that repo's author and no
  credential.

```bash
kuke create secret me --connector git --type opaque --author 'Me <me@example.com>'
```

`--type opaque` may be left out: `--connector git` without `--type` and without
`--from-file` creates an author-only identity. With `--from-file`, `--type` is
required. An author-only identity takes no value: `--from-literal` and
`--from-file` fail with
`an author-only git identity stores no value; use --type ssh-key for a key`.

#### `kuke connector`

[`kuke connector`](../cli/kuke-connector.md) manages git identities and Realm
defaults from the command line:

```bash
kuke connector list                      # identities and Realm defaults
kuke connector import git --default      # store your SSH key and gitconfig author, make it the default
kuke connector import github --token-stdin --git --default  # a GitHub token for gh and for git on github.com
kuke connector default git git-ssh       # make an existing identity the Realm default
kuke connector default git --clear       # remove it
```

`import git` reads the SSH key and the global git configuration of the user
running it. With a key it stores an `ssh-key` identity (`git-ssh`); without one,
an author-only identity (`git-author`). It turns signing on only when
`user.signingkey` names the imported key. See the
[git credentials guide](../guides/git-credentials.md).

#### New git identity in the web UI

On the Identities page, **New identity** opened on the `git` connector shows
its cards:

- **Import from this machine**: the import below.
- one card per Secret type — **SSH key** (_clone, push and sign_), **Username
  and password or token** (_HTTPS_), **Author only** (_commits without push_) —
  each opening the identity form for that type.
- the `github` connector's **token** card, which says _also for git over HTTPS
  on github.com_ (the connector advertises the option as `tokenForGit` in
  `GET /api/connectors`): its identity form with _Also use this token for git_
  checked.

**Import from this machine** takes a realm, the hosts, an optional identity
name, an optional key and passphrase file, and a _Make it the Realm default_
checkbox (on by default). It calls `POST /api/connectors/git/import` with
`{realm, hosts, name, key, passphraseFile, makeDefault}` and runs the same
import as `kuke connector import git`.

The import runs **as the user running `kuke serve`**: it reads that account's
`~/.ssh` and global git configuration. Under a service manager that may not be
your shell account; the result shows the home directory and the key path that
were read. The key and passphrase file are paths inside that home directory
(`.ssh/id_ed25519` or `~/.ssh/id_ed25519`); absolute paths and `..` are refused.
Key material never appears in a response or an error. `kuke serve` has no
authentication: see the _Trusted network only_ warning at the top of this page.

The identity create form also offers `opaque` for `git`, with no value field: an
author-only identity.

### `registry`

The credential a Realm pulls private images with: a `basic-auth` Secret in the
Realm, bound to a registry server by a `spec.registryCredentials[]` entry's
`secretRef` — the only form an entry takes; it never carries a username or
password. It is a Realm concern and never appears on a Config. See
[Private registry](../guides/private-registry.md).

## Identities

An identity is a Secret tagged with its connector:

```bash
# A token identity
sudo kuke create secret work-github --connector github --from-file ./token

# A git identity: the key plus the readable facts
sudo kuke create secret bot-key --connector git --type ssh-key \
    --from-file ~/.ssh/id_ed25519 \
    --author 'Dev Bot <bot@example.com>' --hosts github.com --sign commits,tags
```

`--connector` validates the Secret against the connector: its type must be one
the connector accepts, required fields must be set, and each value must read as
its declared type. Every field of the connector is a flag of its own
(`--author`, `--hosts`, …) and can also be written `--identity FIELD=VALUE`.

```console
$ sudo kuke get secrets -o wide
NAME         TYPE     CONNECTOR  REALM    SPACE  STACK  CELL  IDENTITY
bot-key      ssh-key  git        default  -      -      -     author=Dev Bot <bot@example.com>; hosts=github.com; sign=commits,tags
work-github  opaque   github     default  -      -      -     -
```

The tag and the fields are readable; the material never is.

In the web UI every identity on the host — the Secrets tagged with a connector
and the [login identities](#login-identities) — is listed on the
**Identities** page, one table with the roles and Configs using each and an
**Unused** mark on one nothing uses; the connector catalog itself is read-only
on the Daemon page's **Connectors** tab. **New identity** there is a wizard:
step 1 is a card per type of identity, grouped by connector — a login method,
a token or key method, a git Secret type, the git import — and step 2 that
type's form.
_Where can cells use it?_ chooses the scope its Secret is stored in:
**Everywhere in realm `<realm>`** (preselected), **Only in one space…** or
**Only in one stack…** — only the levels the connector accepts are offered, and
a realm is chosen only when there is more than one. **Make this the default**
starts checked — unless a default already resolves there, which the form then
names; a default naming a Secret that is not stored does not resolve — and
makes the new identity the connector's default at that same scope, as
`makeDefault` (and, for a connector with several methods, `method`) on
`POST /api/connectors/{connector}/identities`. Unchecking it stores the
identity with no default; a request that leaves `makeDefault` out makes the
identity the default only where none resolves yet, so the first identity of a
connector is its default.
If the default cannot be set, the error says the identity was stored. A Secret without a
tag still works wherever it is named by hand — one created before connectors
existed needs no migration — but a Secret tagged for one connector is refused
for another.

### Login identities

A method that keeps its login in the harness state volume (`manual`) has
identities too. A **login identity** is a Volume tagged with its connector —
the counterpart of `Secret.spec.connector`: the harness keeps its login in its
state directory, and that directory is the Volume.

```yaml
apiVersion: v1beta1
kind: Volume
metadata:
  name: personal-max
  realm: default
spec:
  reclaimPolicy: Retain
  connector: claude
  method: manual
  loginMarker: .credentials.json
```

`spec.connector` and `spec.method` are the tag. `spec.loginMarker` is the path,
relative to the Volume, whose presence means the Volume holds a login; it is
copied from the connector's definition when the Volume is tagged, because the
daemon keeps no connector catalog. A Volume tagged for one connector is refused
as the state volume of another.

```console
$ sudo kuke connector list
IDENTITIES
CONNECTOR  IDENTITY                 SCOPE                    TYPE    STATUS     USED BY
claude     kukeon-dev-claude-state  default/default/default  login   logged in  kukeon-dev-claude (+4)
claude     personal-max             default                  login   empty      -
codex      codex-token              default                  opaque  -          -
```

`STATUS` is `logged in` when the marker exists and `empty` when it does not. The
daemon only checks that the marker exists: it never opens it, and no login
content appears in any output or error. `USED BY` lists the Configs whose
status names the Volume. The same facts are on the Volume itself
(`kuke get volume <name> -o yaml` shows `spec.connector`, `spec.method` and
`status.login`; `kuke get volumes -o wide` adds `CONNECTOR`, `METHOD` and
`LOGIN` columns) and in a Config's `status.connectors[].login`.

**Existing state volumes need no migration.** The state volume of a Config
that uses a `manual` method is tagged the next time one of its cells starts,
whether that start creates the Volume or it already existed. Before that, a
state volume a Config's status names is still listed — untagged — so nothing is
hidden.

#### Logging in: the identity cell

```bash
sudo kuke connector login claude personal-max
```

`kuke connector login CONNECTOR [NAME]` creates the tagged Volume when it does
not exist (`reclaimPolicy: Retain`), starts an **identity cell**, attaches your
terminal to it, and deletes the cell when the login ends. Run it again on an
existing identity to log in again. Without `--space` and `--stack` the identity
is scoped to the realm; `NAME` defaults to the connector's name.

An identity cell is a session, not a stored object — the Volume is the
identity. It is one container on the harness image with the Volume mounted at
the harness state directory, running the login command the connector declares
(`login.command`), and `spec.autoDelete: true`. It has no role, no repos, no
secrets and no other connector, so it needs no team: a login identity can be
created on a realm with nothing else in it. The cell carries the label
`kukeon.io/identity-cell: <volume>@<realm>[/<space>[/<stack>]]`; a second
`kuke connector login` — or a second click in the web UI — while a session
runs or is still starting attaches to it instead of starting another. A
stack-scoped Volume's cell is `login-<volume>` in that stack; a realm- or
space-scoped one's runs in the `default` stack below it and its name ends in a
short digest of the scope, so two Volumes of one name at different scopes never
share a session.

A team's own state volumes (`<team>-<role>-<harness>-state`) are login
identities too and take the same command; their names do not change. The login
then runs on the image of a Config that uses the Volume, so a locally built
harness image is used as is. `--image` picks another.

`kuke create volume <name> --connector <connector>` creates a login identity
without logging in, and tags an existing untagged Volume.

In the web UI the connector's page lists its login identities with their status
and the Configs using them. **New identity**'s **Log in** card creates one; **Log in** (or
**Log in again**) starts the identity cell and opens its terminal in the
browser, and the row's status follows when the session ends.

#### Sharing a login identity across roles

A login identity normally serves one role. The state directory also holds role
content — Claude Code skills under `$HOME/.claude/skills`, Codex's
`$CODEX_HOME/AGENTS.md` — which the role rewrites on every start. Configs of the
same role (a role's task Configs) share its identity, and Configs without a role
label may share with each other.

Roles may also share one, at the operator's risk. A Config that names, as its
state volume, a login identity a Config or cell of another `kukeon.io/role`
already uses is stored, and `kuke apply` prints a warning naming both roles; a
cell that picks one with `--connector` is created the same way, with the same
warning, and its connector reports `resolved` with the Volume's login state.
What sharing risks is in
[Sharing login volumes across roles](#sharing-login-volumes-across-roles).

#### Host login identities

A **host login identity** is a login identity whose Volume points at a
harness's own login folder on the daemon's host — `~/.claude` or `~/.codex` —
instead of a directory kukeon owns. Cells that select it mount that folder, so
they use, and refresh, the login you already have on the host.

```yaml
apiVersion: v1beta1
kind: Volume
metadata:
  name: host-claude
  realm: default
spec:
  reclaimPolicy: Retain
  connector: claude
  method: manual
  loginMarker: .credentials.json
  hostPath: /home/me/.claude
  hostUID: 1000
```

[`kuke connector link`](../cli/kuke-connector.md#kuke-connector-link) creates
one after checking the folder holds a login of the connector's kind, that a
non-root user owns it and that kuke runs on the daemon's host, and after you
accept this warning:

> Agents that use this login can read and change this folder, including its
> history, settings and hooks. Hooks they add may run on this host as you.

A Volume manifest may also set `spec.hostPath` directly. Either way:

- `spec.hostPath` is an absolute, clean path that is not `/` and does not
  overlap kukeon's run path; `spec.hostUID` is the non-root user ID that owns
  it. A host Volume is retained (`reclaimPolicy: Retain`) and is a login
  identity of method `manual`.
- `spec.hostPath` and `spec.hostUID` never change. A create or apply naming
  another folder, or turning a standalone Volume into a host one or back, is
  refused; another folder needs another Volume.
- kukeon never creates, chmods, chowns or deletes the folder: not when the
  Volume is created, not when a cell starts, and not on delete, purge at any
  level, `kuke daemon reset --purge-system` or `kuke uninstall`, which remove
  the Volume's manifest only. A folder that is gone makes a cell's start fail;
  kukeon does not create it.
- Only a role that declares `spec.hostIdentity: true` (its Configs carry
  `kukeon.io/host-identity: "true"`) may use one, because its installer leaves
  a shared folder's personal files alone. The rule holds however the identity
  is selected — a team or role choice, a Config's `STATE_VOLUME*` values, a
  cell's `--connector` or a mount written by hand — and a Config without a
  role is refused. The identity cell `kuke connector login` starts is the only
  other cell that may mount it.
- A cell that mounts it must run as the folder's owner (`spec.hostUID`), and
  never as root. kukeon has no user ID mapping, so files a cell running as
  another user wrote would be unusable on the host. A harness image that runs
  as root — the dev images do — cannot use a host login identity; its cell is
  refused when it is created.
- [`CLEAN_SKILLS`](team.md#clean_skills) defaults to `false` on a host login
  identity (and on [the kukeon login](#the-kukeon-login-one-login-per-harness)), so a start never removes other roles' or your own `kuke-*` skills
  from the folder. An explicit `true` is honoured with a warning. A cell moved
  to a host login identity by its own `--connector` ignores a Config or scope
  value: only its own `--param CLEAN_SKILLS` counts.
- kukeond does not read the folder, so the identity's `STATUS` is read by the
  client: `kuke connector list` and `kuke serve` show `logged in` or `empty`
  when they run on the daemon's host and can read the folder, and `unknown`
  otherwise (another host, or another user's folder). `unknown` never blocks a
  cell. `kuke connector login` on a host login identity logs the host
  in again, with a warning.

The connector's definition decides whether its login folder may be linked:
the `host:` block of its `manual` method names the folder in the user's home
and what a login looks like. Removing the block keeps that connector
standalone only.

This is an explicit, per-identity choice. kukeon no longer mounts host
folders such as `~/.ssh` into cells on its own
([#1472](https://github.com/eminwux/kukeon/issues/1472)); a host login identity
mounts exactly the one folder you linked, into the cells that select it.

### Harness state: persistent or ephemeral

A harness cell keeps a state directory whatever its auth method. With a `manual`
method that directory holds the login, so it is always a Volume. With a token
method (`subscription-key`, `api-key`, `access-token`) the credential is the
Secret, and where the harness keeps the rest of its state is a choice:

| Method                                        | Identity (credential) | Harness state                            |
| --------------------------------------------- | --------------------- | ---------------------------------------- |
| `manual`                                      | tagged Volume         | the same Volume, always persistent       |
| `subscription-key`, `api-key`, `access-token` | tagged Secret         | persistent Volume (default) or ephemeral |

`persistent` — the default, and what every existing Config does — mounts the
state volume the Config names (`STATE_VOLUME`). `ephemeral` mounts no state
volume: the state directory is part of the container and goes away with the
cell, which starts authenticated from its Secret.

```yaml
kind: CellConfig
spec:
  state: ephemeral
```

Set it on the Config (`spec.state`), in a team declaration
(`connectors.<name>.state`), or for one cell with `--state`. `ephemeral` with a
`manual` method is rejected with an error saying why: the login would not
survive the cell.

```console
$ sudo kuke get configs -o wide
NAME                 ...  CONNECTORS
team-dev-claude      ...  claude=manual [team-dev-claude-state, logged in]
team-pm-claude       ...  claude=claude-sub (realm) [state team-pm-claude-state]
team-triage-claude   ...  claude=claude-sub (realm) [state ephemeral]
```

A Config's `status.connectors[]` carries the same: `volume` / `volumeRef` for
any method that mounts a state volume, `login` for a login method, and
`harnessState` (`persistent` or `ephemeral`).

## Defaults and precedence

The identity of a connector is resolved when a cell is rendered, most specific
first:

1. the cell's own choice (`--connector`),
2. the Config's fill,
3. the Stack default,
4. the Space default,
5. the Realm default.

A default is a `spec.defaults.secrets` entry keyed by the connector's slot (for
`git`, `spec.defaults.git.identityRef`):

```yaml
apiVersion: v1beta1
kind: Realm
metadata:
  name: default
spec:
  namespace: default.kukeon.io
  defaults:
    secrets:
      github-token:
        secretRef: { name: work-github, realm: default }
    git:
      identityRef: { name: bot-key, realm: default }
```

Defaults are **live**: a Config that chose no identity has no fill, so changing
the default changes the identity of every such Config's next cell, with nothing
to re-render. `kuke team` relies on this — it writes a Realm default for a slot
only when no Realm, Space or Stack default exists yet, and never overwrites one.

```console
$ sudo kuke get configs -o wide
NAME                  ...  CONNECTORS
kuke-majordomo-claude ...  claude=manual, github=work-github (realm)
team-dev-codex        ...  codex=manual, git=bot-key (config), github=MISSING
```

A required connector with no identity at any level is **unresolved**. Previewing
or creating a cell from that Config fails with an error naming the connector;
the web UI shows a _Needs connector_ badge on the Config, counts the affected
Configs on the Identities page, and disables _Create_ until a default is set or
an identity is picked. A named identity that is missing, tagged for another
connector or of the wrong type is an error even for an optional connector.

### The system default set

A fresh host has a default identity per connector × method, which the
Identities page pins first as **System default**:

- for a method that keeps its login in the state volume (`manual`), the login
  identity of the `default` team's `agent` role for that harness,
  `default-agent-<harness>-state` — the one every **New agent** shares. Right
  after `kuke team init` it is `empty` until someone logs in to it;
- for a token or key method (and `git`), the Realm default of the `default`
  realm, or nothing (**Not set up**; the page folds those into one line that
  names them).

Realm, Space and Stack defaults are read and set on the Identities page's
**Defaults** tab, for one scope at a time.

Nothing points an existing team at the system default: a team that sets no
identity keeps its own `<team>-<role>-<harness>-state`. A team, or one of its
roles, opts in by naming the default's Volume as its login identity — the
Identities page's **Assignments** tab writes it (see [Teams](#teams)). Repointing the `default`
team's agent identity later does not move a team that picked it: the pick is
the Volume's name.

## Teams

A team picks a method and an identity per connector under `spec.connectors` of
its Team declaration — a repository's `kuketeam.yaml`, or the declaration
kukeond stores (`kuke get team NAME -o yaml`, the web UI's Teams page). A team
that omits `connectors` inherits the realm `TeamDefaults`' map. A role entry
overrides the team for that role.

```yaml
apiVersion: v1beta1
kind: Team
metadata:
  name: backend
spec:
  connectors:
    claude: { method: subscription-key, identity: claude-team }
    github: { identity: work-github }
    git: { identity: bot-key }
  roles:
    - name: reviewer
      source: agents
      path: roles/reviewer
      connectors:
        github: { identity: review-github } # this role only
```

- `method` picks one of the connector's methods; empty selects its default.
- `identity` names the Secret, `name[@realm[/space[/stack]]]`; without a scope it
  is looked up in the team's realm. Empty leaves the identity to the defaults.
  With `method: manual` it names a [login identity](#login-identities) — the
  Volume the role keeps its harness state in — in the same notation; empty
  keeps the team's own `<team>-<role>-<harness>-state`.
- `state` is `persistent` (the default) or `ephemeral`, for the connector that
  authenticates a harness: see
  [Harness state](#harness-state-persistent-or-ephemeral). `ephemeral` with a
  `manual` method is rejected.
- A role entry that names no method keeps the team's method, and the team's
  identity unless it names its own. One that names a method states the whole
  choice.
- A role entry also gives the role's cells a connector the role does not ask
  for itself.

A stored team's role entry is switched with
[`kuke team connector`](../cli/kuke-team.md#kuke-team-connector), which edits
the stored Team and applies it in one command, or with the per-role switches
of the Edit team form (Teams page → Edit → Credentials → Per-role access):

```bash
kuke team connector enable backend github --role reviewer --identity review-github
kuke team connector list backend
kuke team connector disable backend github --role reviewer
```

The older spelling of the same opt-in — a secret name the connector's methods
answer to, in the role entry's `needs.secrets` (`needs: { secrets: [gh-token] }`
for `github`) — is still read and still enables the connector; `enable` never
writes it, and `disable` removes it along with the `connectors` entry.

Every rendered Config lists all its connector components under
`spec.components` — the harness's auth method, `git` when the role works on
repositories, and each connector the role or the team asks for. Only an identity
the team chose is written as a fill on the Config; everything else stays with
the defaults. A team's git identity is written on the Config
(`spec.git.identityRef`), never on the Stack, because other teams share the
Stack.

A stored [Source](../manifests/source.md) may name a git identity of its own
(`spec.git.identityRef`, `kuke create source --identity`). It is that
repository's identity in every team cell that clones it, and the credential
`kuke` fetches the Source with while composing; without one, the fetch uses the
realm's default git identity when it covers the address's host, else the
caller's git configuration (see
[Fetching a Source on the host](../guides/git-credentials.md#fetching-a-source-on-the-host)).
A team's own entries carry no `git`.

Roles written before connectors existed keep rendering: a role that lists the
old secret names (`claude-code-oauth-token`, `anthropic-api-key`,
`openai-api-key`, `gh-token`) selects the method that delivers that secret. Two
such names of one connector are alternatives — the first method wins and
`kuke team` says so; set `connectors.<name>.method` to choose.

### Enable a connector on a Config

A Config no team owns enables a connector itself: list the method's component
in `spec.components` (the blueprint must declare it; a blueprint `kuke team`
renders declares every connector component), optionally fill its secret slot,
apply, and restart the cells that should get it:

```yaml
apiVersion: v1beta1
kind: CellConfig
metadata:
  name: dev
  realm: default
spec:
  blueprint:
    name: dev-claude
    realm: default
  components: [github] # the github connector's token method
  secrets: # optional: without it the Stack, Space and Realm defaults fill the slot
    github-token:
      secretRef: { name: work-github, realm: default }
```

```bash
kuke apply -f dev.yaml
kuke get config dev -o yaml   # status.connectors
kuke restart <cell>           # a running cell keeps what it started with
```

`status.connectors` says how the connector resolves right now — resolved, with
the identity and the level it came from, or unresolved while no fill or
default names an identity:

```yaml
status:
  connectors:
    - connector: github
      component: github
      method: token
      delivery: env
      slot: github-token
      state: resolved
      required: true
      identity: { name: work-github, realm: default }
      origin: config
---
status:
  connectors:
    - connector: github
      component: github
      method: token
      delivery: env
      slot: github-token
      state: unresolved
      required: true
```

A Config a team renders (label `kukeon.io/team`) is changed through its team,
with `kuke team connector` or the Teams page: the team's next apply renders the
Config whole again, so a hand edit of it does not last.
[`kuke apply -f`](../cli/kuke-apply.md) of such a Config still applies it, and
prints a warning naming the team.

## Per-cell overrides

```bash
sudo kuke create cell --from-config team-dev-claude --connector github=other-github
sudo kuke run -c team-dev-claude --connector git=release-key@ops
sudo kuke create cell --from-config team-dev-codex --connector-method codex=api-key --connector codex=my-openai-key
```

`--connector <connector>=<secret>[@realm[/space[/stack]]]` uses another identity
for this one cell. The override is recorded in the cell's provenance
(`spec.provenance.connectorOverrides`), so `kuke restart` and a
reconcile-driven recreate render the cell with the same identity, and
`kuke create cell --clone` carries it over. The flag is valid with
`--from-config` only. An unknown connector, a missing Secret, or a Secret
tagged for another connector is rejected before anything is created.

When the cell uses the connector through a method that keeps a login, the value
names a [login identity](#login-identities) instead:

```bash
sudo kuke create cell --from-config team-dev-claude --connector claude=personal-max
sudo kuke run -c team-dev-claude --connector claude=shared-login@default/teams/core
```

`--connector <connector>=<volume>[@realm[/space[/stack]]]` makes that Volume the
cell's state volume. A name without a scope is a realm-scoped Volume of the
Config's realm. It is recorded in `spec.provenance.connectorVolumes` — a
separate map from `connectorOverrides`, so the entry says it names a Volume —
and kept by `kuke restart`, a reconcile-driven recreate and `--clone`. A Volume
that does not exist and one tagged for another connector are rejected before
anything is created. One a Config or cell of another role already uses is
accepted with a warning naming both roles — see
[Sharing login volumes across roles](#sharing-login-volumes-across-roles).

`--state persistent|ephemeral` picks the
[harness state](#harness-state-persistent-or-ephemeral) of this one cell. It is
recorded in `spec.provenance.state` and kept the same way. Valid with
`--from-config` only.

`--connector-method <connector>=<method>` uses another method of a connector
for this one cell — for example a codex Config on `manual` started once with
`api-key`. The blueprint already carries every method of the connector as one
exclusive group, so the cell enables the picked method's component in place of
the one the Config enables; the Config itself is not changed. The new method's
identity resolves as usual: a `--connector` override, the Config's fill, then
the Stack, Space and Realm defaults — a Config's fill for its own method's slot
does not carry over. The choice is recorded in
`spec.provenance.connectorMethods` and kept by `kuke restart`, a
reconcile-driven recreate and `--clone`. A connector the blueprint declares no
methods for, a method it does not declare, or a connector the Config does not
require (a method pick swaps a method, it never adds a connector) is rejected.
Valid with `--from-config` only.

In the web UI's New Cell flow every required connector is pre-selected with its
effective method and identity. A connector with several methods offers a method
picker; choosing another identity or method sends the same overrides, and the
preview shows the methods and identities the cell will use. A login method
offers a login identity picker, and a token method of a harness connector a
harness state choice; New Config offers both too, writing the Config's
`values.STATE_VOLUME*` and `spec.state`. A per-cell pick is
allowed on a team-owned Config too: only the Config's own page shows its
identities read-only, because applying the team re-renders it; that page links
the team, whose declaration is edited on the Teams page.

## Sharing login volumes across roles

The `manual` methods keep the session in a [login identity](#login-identities).
By default each role has its own — `kuke-majordomo-claude` and
`team-dev-claude` each log in once (`kuke connector login`). A role may use
another role's login identity instead, for example to reuse a working login:
applying a Config that names it, or picking it for a cell, succeeds with a
warning naming both roles. kukeon does not refuse it; the operator accepts the
risks:

- The state directory also holds the role itself — settings, skills and
  instructions the role's launch installs there — so each role's start
  overwrites the content the other role installed.
- A Codex login's refresh token is single-use. Two cells refreshing one login
  invalidate each other, and one of them is signed out.

A team may point a role at a login identity of its choosing —
`connectors.<name>.identity` with `method: manual` names the Volume, and leaving
it empty keeps `<team>-<role>-<harness>-state`. One another role uses is
accepted with the same warning.

### The kukeon login: one login per harness

The default agent template (`default-agent-<harness>`, role `agent` of team
`default`) and majordomo (`kuke-majordomo-<harness>`, role `majordomo` of team
`kuke`) can share one login on purpose, so the user logs in once per harness.
`kuke team init --identity <harness>=kukeon`, or **Log in to kukeon** in the web
UI's Get started, points majordomo at the agent template's own login identity,
`default-agent-<harness>-state`, the [system default](#the-system-default-set)
every New agent already shares. It sets `{method: manual, identity:
default-agent-<harness>-state@<realm>/<space>/<stack>}` on role `majordomo` of
team `kuke` and removes any host identity from role `agent` of team `default`.
The choice is stored on the Teams, so a re-apply, `--reapply` and `--upgrade`
keep it; `host` points both roles at the [host login
identity](#host-login-identities) instead, and `standalone` gives each team its
own login again. Nothing is migrated: a login already in
`default-agent-<harness>-state` keeps working, and majordomo's own
`kuke-majordomo-<harness>-state` stays unused.

This pair is the one sharing kukeon expects, and it differs from the other
cases in two ways:

- **No warning.** Applying the agent template and majordomo on that login
  identity warns about neither role. Any other role on it, or any other login
  identity two roles share, still warns.
- **`CLEAN_SKILLS` defaults to `false`.** A cell whose state volume is
  `default-agent-<harness>-state` in realm `default` keeps every role's `kuke-*`
  skills, as on a host login identity, so neither role deletes the other's. An
  explicit `CLEAN_SKILLS`, on the Config or the cell, wins.

The first risk above still holds: each role's start installs its settings and
instructions in the shared folder, overwriting the other's. So does the second:
a Codex login's single-use refresh token, refreshed by two cells, signs one of
them out. kukeon accepts that, as it does for a host login identity, rather
than ask for a second login.

When several roles must start authenticated without an interactive login each,
use a token method instead: a Realm-default `subscription-key` identity
authenticates every claude cell, interactive or headless. Such a cell can keep
its harness state in the role's state volume or, with `state: ephemeral`, in no
volume at all.

## Adding a connector

A connector is data. Adding one is one file, `team/connectors/<name>/connector.yaml`;
no Go and no TypeScript names a connector, and a test
(`pkg/team/connector/guard_test.go`) enforces it.

```yaml
apiVersion: v1beta1
kind: Connector
metadata:
  name: example-token # must match the directory
spec:
  title: Example
  description: An API token for the example service.
  scopes: [realm, space, stack]
  identity:
    secretTypes: [opaque]
    fields:
      - name: account
        required: true
        help: Account the token belongs to.
  methods:
    - name: token
      default: true
      delivery: env
      description: A token delivered as EXAMPLE_TOKEN.
      requires: [example-cli]
      secret:
        name: example-token
        envName: EXAMPLE_TOKEN
```

With that file the connector appears in `kuke create secret --connector`, team
`connectors`, `kuke create cell --connector`, the web UI's connector catalog
(the Daemon page's Connectors tab), its Identities page and its pickers.

| Field                     | Meaning                                                                                                                                                                                                                                                                                                                                    |
| ------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `title`, `description`    | Display name and what the access is for                                                                                                                                                                                                                                                                                                    |
| `identity.secretTypes`    | Secret types accepted: `opaque`, `basic-auth`, `ssh-key`                                                                                                                                                                                                                                                                                   |
| `identity.fields[]`       | Readable identity fields: `name`, `type` (`string`, `list`, `person`, `secret`), `required`, `enum`, `secretTypes`, `help`                                                                                                                                                                                                                 |
| `scopes`                  | Where a default may be set: `realm`, `space`, `stack` (empty allows all)                                                                                                                                                                                                                                                                   |
| `harness`                 | The harness this connector authenticates; `kuke team` enables exactly one method on each of its Configs                                                                                                                                                                                                                                    |
| `group`                   | Exclusion group of the method components (defaults to the connector's name)                                                                                                                                                                                                                                                                |
| `optional`                | A cell may start without an identity                                                                                                                                                                                                                                                                                                       |
| `methods[]`               | The ways to deliver the connector; exactly one is `default: true`                                                                                                                                                                                                                                                                          |
| `methods[].component`     | Blueprint component name; `<connector>-<method>` when empty                                                                                                                                                                                                                                                                                |
| `methods[].delivery`      | `env`, `file` or `stateVolume`                                                                                                                                                                                                                                                                                                             |
| `methods[].requires`      | Image capabilities the method needs                                                                                                                                                                                                                                                                                                        |
| `methods[].secret`        | The slot: `name`, and `envName` (`env`) or an absolute `mountPath` (`file`); `secretName` and `aliases` for older roles                                                                                                                                                                                                                    |
| `methods[].login`         | `stateVolume` only. `marker`: path relative to the state directory whose presence means "logged in"; `command`: the argv an identity cell runs to log in                                                                                                                                                                                   |
| `methods[].host`          | `manual` only: the host login folder `kuke connector link` may link. `dir`, `title`, `requires` (JSON dot paths, any one set means a login), `unless` (`path=value`: another credential), `keyring` (`file`, `key`, `values` that keep the login in the system keyring; `exclusive`, among them, under which the login file is never used) |
| `delivery` (no `methods`) | `git` or `registry`: a connector delivered by a handler                                                                                                                                                                                                                                                                                    |

Component names and slot names are unique across the catalog.

### Delivery handlers

The delivery says how an identity reaches a cell:

| Delivery      | What it does                                                                  |
| ------------- | ----------------------------------------------------------------------------- |
| `env`         | The Secret's value is set as the environment variable of the method's slot    |
| `file`        | The Secret's value is mounted read-only at the slot's path                    |
| `stateVolume` | The login lives in the harness state volume: the Volume is the identity       |
| `git`         | `git.identityRef` is expanded into author, committer, credentials and signing |
| `registry`    | The Secret is the pull credential of a Realm's `registryCredentials[]` entry  |

`env`, `file` and `stateVolume` need no code. `git` and `registry` are the two
handlers implemented in the daemon (`internal/connector/handlers.go` names their
fields); a new connector with one of the first three deliveries is only a file.

The daemon keeps no catalog. `kuke team` copies each connector's definition into
the blueprint component that requires it, so the daemon validates and resolves
identities from the blueprint alone — including for a connector added after the
daemon was built.

## Related

- [Secret manifest](../manifests/secret.md) — `spec.connector` and `spec.identity`
- [Blueprint contract](blueprint-contract.md) — components and groups
- [Teams](team.md) — roles, harnesses and bindings
- [Git credentials](../guides/git-credentials.md) — what a git identity expands into
- [Private registry](../guides/private-registry.md) — the registry connector
