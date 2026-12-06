---
description: "kuke connector: list Kukeon connectors and identities, import a git identity or GitHub token, set a realm's default identity, log in or link a harness login."
---

# kuke connector

List connectors and their identities, import your git identity from this host,
set the default identity a Realm gives its cells, create and log in to a
login identity, and link this host's own harness login folder as one.

```
kuke connector list
kuke connector import git [--key PATH] [--passphrase-file FILE] [--known-hosts FILE]
                          [--hosts HOST[,HOST...]] [--name NAME] [--realm REALM]
                          [--default] [--dry-run]
kuke connector import github --token-stdin|--token-file FILE [--git] [--author 'NAME <EMAIL>']
                             [--username USER] [--hosts HOST[,HOST...]] [--name NAME]
                             [--git-name NAME] [--realm REALM] [--default] [--dry-run]
kuke connector default <connector> [<identity>[@realm[/space[/stack]]]]
                       [--realm REALM] [--method METHOD] [--clear]
kuke connector login <connector> [<name>] [--realm REALM] [--space SPACE] [--stack STACK]
                     [--method METHOD] [--image IMAGE]
kuke connector link <connector> [<name>] [--path DIR] [--yes] [--realm REALM] [--space SPACE] [--stack STACK]
```

A [connector](../concepts/connectors.md) is a kind of access a cell needs — a
harness login, an API token, a git identity, a registry credential. Its
identities are Secrets tagged with the connector — and, for a method that
keeps a login in the harness state directory, Volumes tagged with it
([login identities](../concepts/connectors.md#login-identities)). A Realm,
Space or Stack default names the Secret identity every cell in it uses.

Every subcommand talks to kukeond and honours `--host` / `KUKEON_HOST`. No
subcommand prints secret material or the content of a login.

## Subcommands

| Command                        | What it does                                                           |
| ------------------------------ | ---------------------------------------------------------------------- |
| `kuke connector list`          | Print each connector's identities and each Realm's default identity    |
| `kuke connector import git`    | Store your SSH key and global gitconfig author as one git identity     |
| `kuke connector import github` | Store a GitHub token for `gh` and, with `--git`, for git on github.com |
| `kuke connector default`       | Set or clear a Realm's default identity for a connector                |
| `kuke connector login`         | Create a login identity and log in to it from an identity cell         |
| `kuke connector link`          | Use this host's own harness login folder as a login identity           |

## kuke connector list

```
kuke connector list
```

Prints two tables. `IDENTITIES` has one row per identity of a connector: each
Secret tagged with it (`TYPE` `opaque`, `basic-auth` or `ssh-key`) and each
login identity — a Volume holding a harness login (`TYPE` `login`), or a
[host login identity](../concepts/connectors.md#host-login-identities) pointing
at a harness's own login folder on the host (`TYPE` `host-login`). A connector
with no identity gets a row of dashes. `REALM DEFAULTS` has one row per Realm
default, the identity written `name@realm[/space[/stack]]`. When a host login
identity is listed, a `HOST LOGIN FOLDERS` table names each one's folder. The
command reads Secret and Volume metadata, never secret material; of a host
login folder's login file it reads only what tells the login type apart.

| Column      | Meaning                                                                                                  |
| ----------- | -------------------------------------------------------------------------------------------------------- |
| `CONNECTOR` | The connector                                                                                            |
| `IDENTITY`  | The Secret's or the Volume's name                                                                        |
| `SCOPE`     | `realm[/space[/stack]]` it is stored at                                                                  |
| `TYPE`      | The Secret type, `login` for a login identity, `host-login` for a host login identity                    |
| `STATUS`    | Login identities: `logged in` or `empty`; a host login identity also `unknown` (below); `-` for a Secret |
| `USED BY`   | Login identities: a Config whose status names the Volume, and how many more (`(+4)`)                     |

A team's state volume a Config logs in through is listed even before a cell
start has tagged it.

kukeond does not read a host login folder: `kuke connector list` reads it
itself when it runs on the daemon's host, and reports `unknown` otherwise (for
example over a forwarded socket). `unknown` never blocks a cell.

```console
$ kuke connector list
IDENTITIES
CONNECTOR  IDENTITY                 SCOPE                    TYPE     STATUS     USED BY
---------  -----------------------  -----------------------  -------  ---------  ----------------------
claude     kukeon-dev-claude-state  default/default/default  login    logged in  kukeon-dev-claude (+4)
claude     personal-max             default                  login    empty      -
codex      -                        -                        -        -          -
git        git-ssh                  default                  ssh-key  -          -
github     work-github              default                  opaque   -          -
registry   -                        -                        -        -          -

REALM DEFAULTS
CONNECTOR  METHOD  REALM    IDENTITY
---------  ------  -------  -------------------
git        -       default  git-ssh@default
github     token   default  work-github@default
```

With no default set, the second table reads `No realm sets a default identity.`

## kuke connector import git

```
kuke connector import git [flags]
```

Discovers the SSH key and the global git configuration of the user running the
command and stores them as one Secret tagged `git`. Run it as your own account,
not under `sudo`, which can read root's home directory and git configuration instead.
The `Home:` line of `--dry-run` shows which home is read.

| Flag                | Default      | Description                                                                                                      |
| ------------------- | ------------ | ---------------------------------------------------------------------------------------------------------------- |
| `--key`             | —            | Private key to import. Default: the key `user.signingkey` names, else `~/.ssh/id_ed25519`, `id_ecdsa`, `id_rsa`. |
| `--passphrase-file` | —            | File holding the key's passphrase. Required for an encrypted key.                                                |
| `--known-hosts`     | —            | `known_hosts` file pinning host keys. Default: the built-in keys of `github.com`, `gitlab.com`, `bitbucket.org`. |
| `--hosts`           | `github.com` | Hosts or URL prefixes the key authenticates. Comma-separated or repeated.                                        |
| `--name`            | `git-ssh`    | Name of the identity Secret. `git-author` for an author-only identity.                                           |
| `--realm`           | `default`    | Realm the Secrets are stored in.                                                                                 |
| `--default`         | `false`      | Also make the identity the Realm's default git identity, replacing any existing one.                             |
| `--dry-run`         | `false`      | Print what discovery found. Store nothing and make no daemon call.                                               |

### With an SSH key

The import stores an `ssh-key` Secret (default name `git-ssh`) with these
identity fields:

| Field               | Value                                                                                              |
| ------------------- | -------------------------------------------------------------------------------------------------- |
| `author`            | `user.name <user.email>` from the global git configuration                                         |
| `committer`         | the same                                                                                           |
| `hosts`             | `--hosts`, default `github.com`                                                                    |
| `sign`              | `commits` for `commit.gpgsign`, `tags` for `tag.gpgsign` — only when `user.signingkey` is this key |
| `allowedSignersRef` | `git-allowed-signers`, when `gpg.ssh.allowedSignersFile` is set                                    |

The public key (`<key>.pub`) and the certificate (`<key>-cert.pub`) next to the
key are stored too.

Signing is imported only when `user.signingkey` names the imported key — its
path, its `.pub` file, or the public key itself. A GPG key or a different SSH
key does not turn on signing, and a note says so: a cell signing with a key
your forge does not know as your signing key would produce unverified commits.
To sign, rerun with `--key` naming the signing key.

When `gpg.ssh.allowedSignersFile` is set, the file is stored as the opaque
Secret `git-allowed-signers` in the same realm, and the identity names it.

An explicit `--key` that does not exist, a key that cannot be read, or a
passphrase-protected key without `--passphrase-file` is an error.

### Without a key

When no key is found and `--key` is not given, the import stores an `opaque`
author-only identity named `git-author` and says so. Cells that use it get the
author and committer, and no credential and no signing. `--hosts`,
`--passphrase-file` and `--known-hosts` are ignored, each with a note.

With neither a key nor a git author the import fails:

```
import git identity: no SSH private key under /home/me/.ssh (name one with --key) and no git author (set user.name and user.email in the global git configuration)
```

### Rerunning

Rerunning the import updates the Secrets in place: same name, same realm, new
content.

### Output

```console
$ kuke connector import git
Secret "git-allowed-signers" (realm "default"): created
Secret "git-ssh" (realm "default"): created
Git identity git-ssh@default (ssh-key for github.com, author Ada Lovelace <ada@example.com>, signs commits,tags)
Make it the default with: kuke connector default git git-ssh@default
```

Notes follow as `Note: …` lines. With `--default` the last line reports the
Realm default it set and the one it replaced:

```
Realm "default" default git identity: git-ssh@default (was none)
Realm "default" default git identity: git-ssh@default (replaces other@default)
```

### Dry run

```console
$ kuke connector import git --dry-run
Dry run: nothing is stored.
Home: /home/me
Secret: git-ssh@default (type ssh-key, connector git)
Key: /home/me/.ssh/id_ed25519
Allowed signers: /home/me/.ssh/allowed_signers (secret git-allowed-signers@default)
Identity:
  allowedSignersRef: git-allowed-signers
  author: Ada Lovelace <ada@example.com>
  committer: Ada Lovelace <ada@example.com>
  hosts: github.com
  sign: commits,tags
```

An author-only import prints `Key: none (author-only identity)`. With
`--default` the dry run also prints the default it would set. Key material is
never printed.

## kuke connector import github

```
kuke connector import github --token-stdin|--token-file FILE [flags]
```

Stores a GitHub personal access token as an identity of the `github` connector
(`github-token`): cells get it as `GH_TOKEN`. With `--git`, the same token is
also stored as an identity of the `git` connector (`github-git`): a
`basic-auth` Secret with username `x-access-token` that clones, fetches and
pushes over HTTPS on `--hosts` only. The token is read once, from exactly one
of `--token-stdin` and `--token-file`, and is never printed.

| Flag            | Default          | Description                                                                                        |
| --------------- | ---------------- | -------------------------------------------------------------------------------------------------- |
| `--token-stdin` | `false`          | Read the token from standard input.                                                                |
| `--token-file`  | —                | Read the token from this file.                                                                     |
| `--git`         | `false`          | Also store the token as a git identity for `--hosts`. Without it, git is unchanged.                |
| `--author`      | —                | Commit author of the git identity, as `Name <email>`. Needs `--git`.                               |
| `--username`    | `x-access-token` | Username of the git identity. GitHub accepts any non-empty username with a token. Needs `--git`.   |
| `--hosts`       | `github.com`     | Hosts or URL prefixes the git identity authenticates. Comma-separated or repeated. Needs `--git`.  |
| `--name`        | `github-token`   | Name of the github identity.                                                                       |
| `--git-name`    | `github-git`     | Name of the git identity. Default: the git identity already linked to the github identity, if any. |
| `--realm`       | `default`        | Realm the Secrets are stored in.                                                                   |
| `--default`     | `false`          | Also make each stored identity its connector's Realm default, replacing any existing one.          |
| `--dry-run`     | `false`          | Print the Secrets it would store. Store nothing and make no daemon call.                           |

The git identity carries `hosts`, `author` when given, and the reserved key
`kukeon.io/token-from`, which names the github identity (`github-token@default`).
Rerunning with `--git` rotates both identities: the git identity linked to the
github identity keeps its name, hosts and author and gets the new token. A
Secret of the git identity's name that is not linked to this github identity
is never overwritten; the command fails and asks for `--git-name`. The username
is not read back, so a rerun stores `--username`, or `x-access-token`, again.
A rerun without `--git` rotates the github identity only: the git identity
linked to it keeps the previous token, and the command prints a warning that
names it and says to rerun with `--git`.

When a write after the first fails — the git identity, or a default — the
command prints what was stored and fails with an error naming what was not.

```console
$ kuke connector import github --token-stdin --git --default < token.txt
Secret "github-token" (realm "default"): created
GitHub identity github-token@default (GH_TOKEN)
Secret "github-git" (realm "default"): created
Git identity github-git@default (basic-auth for github.com, token from github-token@default)
Realm "default" default github identity: github-token@default (was none)
Realm "default" default git identity: github-git@default (was none)
```

A token cannot sign: for signed commits use
[`kuke connector import git`](#kuke-connector-import-git) with your SSH key.
See [Use your GitHub token](../guides/git-credentials.md#1-use-your-github-token).

## kuke connector default

```
kuke connector default <connector> [<identity>[@realm[/space[/stack]]]] [flags]
```

Sets the identity a Realm gives every Config in it that chooses none — the same
change as the default picker on the web UI's Connectors page
(`POST /api/connectors/{connector}/defaults`). The Secret must exist and be an
identity of the connector.

| Flag       | Default                              | Description                                              |
| ---------- | ------------------------------------ | -------------------------------------------------------- |
| `--realm`  | the identity's realm, else `default` | Realm whose default is set.                              |
| `--method` | —                                    | Method the default is for, for a connector with several. |
| `--clear`  | `false`                              | Remove the Realm's default. Takes no identity.           |

An identity without a realm is looked up in `--realm`, else `default`. A
connector with several methods that take an identity (`claude`: `subscription-key`
and `api-key`) needs `--method`. The command prints the new default and the one
it replaced, in the same form as `import git --default`.

### Examples

```bash
# Make git-ssh@default the default git identity of realm default
kuke connector default git git-ssh

# Realm dev, identity git-ssh@dev
kuke connector default git git-ssh --realm dev

# A token default for one method of a multi-method connector
kuke connector default claude claude-team --method subscription-key

# Remove the default
kuke connector default git --clear
```

## kuke connector login

```
kuke connector login <connector> [<name>] [--realm REALM] [--space SPACE] [--stack STACK]
                     [--method METHOD] [--image IMAGE]
```

Creates a [login identity](../concepts/connectors.md#login-identities) of a
connector and logs in to it. The command:

1. creates the Volume `<name>` tagged with the connector when it does not
   exist, with `reclaimPolicy: Retain`;
2. starts an **identity cell**: one container on the harness image that mounts
   only that Volume, at the harness state directory, and runs the connector's
   login command;
3. attaches your terminal to it;
4. deletes the cell when the login ends, and prints the identity's status.

With an existing identity it logs in again. The identity cell has no role, no
repos, no secrets and no other connector, so the command works on a realm with
no team in it. A team's own state volume
(`<team>-<role>-<harness>-state`) takes the same command.

| Argument / flag     | Meaning                                                                                                 |
| ------------------- | ------------------------------------------------------------------------------------------------------- |
| `<connector>`       | A connector with a method that keeps its login in the state volume                                      |
| `<name>`            | The identity's — the Volume's — name. Default: the connector's name                                     |
| `--realm`           | Realm of the identity. Default `default`                                                                |
| `--space`,`--stack` | Scope the identity to a Space or Stack. Default: realm-scoped. `--stack` needs `--space`                |
| `--method`          | The connector's login method, when it has more than one                                                 |
| `--image`           | Image the identity cell runs. Default: the image of a Config using the identity, else the harness image |

Detach with `^]^]` to leave the login running. Running the command again while
the session runs attaches to it instead of starting a second one.

The command exits non-zero when the login did not complete — the identity is
still `empty` after the session — and for a connector without a login method,
a Volume tagged for another connector, and an existing Volume that is not a
login identity (tag it with `kuke create volume <name> --connector
<connector>`, or pick another name).

### Examples

```bash
# A personal login identity, realm-scoped, on a realm with no team
kuke connector login claude personal-max

# Log in to a team's own state volume
kuke connector login codex kukeon-dev-codex-state --space teams --stack kukeon
```

```console
$ kuke connector login claude personal-max
Created login identity personal-max@default (connector claude).
…the harness login runs in your terminal…
Login identity personal-max@default: logged in
```

## kuke connector link

```
kuke connector link <connector> [<name>] [--path DIR] [--yes] [--realm REALM] [--space SPACE] [--stack STACK]
```

Turns the login folder a harness keeps on this host into a
[host login identity](../concepts/connectors.md#host-login-identities): a
Volume whose `spec.hostPath` points at that folder instead of a directory
kukeon owns. Nothing is copied, and the identity is assigned to nothing —
select it with `connectors.<name>.identity` on a team or role, with
`STATE_VOLUME` on a Config, or with `--connector` on a cell. The command:

1. resolves the folder: `--path`, or the folder the connector's definition
   names in the invoking user's home (`~/.claude` for `claude`, `~/.codex` for
   `codex`). Under `sudo` that is the home of the user who ran sudo, never
   root's; when kuke cannot tell whose home it is (root without sudo, or
   `SUDO_USER` and `SUDO_UID` disagreeing) it asks for `--path` instead of
   guessing. `HOME`, `CLAUDE_CONFIG_DIR` and `CODEX_HOME` are not read;
2. checks the folder holds a login of the kind the connector needs — a Claude
   subscription login in `.credentials.json`, a Codex ChatGPT login in
   `auth.json` — and refuses an empty folder, an invalid file, a Codex API-key
   login and a login kept in the system keyring. Only what tells the login type
   apart is read; no credential appears in any output;
3. refuses a folder owned by root, and a kuke that does not run on the
   daemon's host (kukeond proves it with a token only a client on its host can
   read);
4. prints the folder, the login it found and the access warning, and asks for
   `yes`. Without a terminal it needs `--yes`;
5. creates the Volume `<name>` (default `host-<connector>`) with
   `reclaimPolicy: Retain`, `spec.hostPath` and `spec.hostUID` (the folder's
   owner).

kukeon never creates, chmods, chowns or deletes the folder — not here, not
when a cell starts, and not on `kuke delete volume`, a purge, `kuke daemon reset
--purge-system` or `kuke uninstall`, which remove the Volume's manifest only.
Linking the same folder under the same name again changes nothing; another
folder needs another name.

| Argument / flag     | Meaning                                                                                  |
| ------------------- | ---------------------------------------------------------------------------------------- |
| `<connector>`       | A connector whose login method allows a host folder (`host:` in its definition)          |
| `<name>`            | The identity's — the Volume's — name. Default: `host-<connector>`                        |
| `--path`            | The folder to link. Default: the harness's folder in the invoking user's home            |
| `--yes`, `-y`       | Accept the access warning without a prompt; required when the input is not a terminal    |
| `--realm`           | Realm of the identity. Default `default`                                                 |
| `--space`,`--stack` | Scope the identity to a Space or Stack. Default: realm-scoped. `--stack` needs `--space` |

### Examples

```bash
# Link ~/.claude of the user running sudo
sudo kuke connector link claude

# A second Codex folder, under its own name, without a prompt
sudo kuke connector link codex codex-work --path /home/me/.codex-work --yes
```

```console
$ sudo kuke connector link claude
Found a Claude subscription login in /home/me/.claude (user ID 1000).

Agents that use this login can read and change this folder, including its history, settings and hooks. Hooks they add may run on this host as you.

Link /home/me/.claude as login identity host-claude@default? (yes/no) yes
Linked /home/me/.claude as login identity host-claude@default (connector claude).
```

`kuke connector login` on a host login identity warns that it changes the
host's own login, which every cell using the identity shares.

## Related

- [Connectors](../concepts/connectors.md#git) — the git connector and author-only identities
- [Git credentials and identity](../guides/git-credentials.md) — the guide built around `import git`
- [`kuke create secret --connector`](kuke-create.md) — create an identity by hand
