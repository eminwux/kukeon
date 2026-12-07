---
description: "Kukeon Source manifest reference: a stored Git repository with a URL, one branch, tag or commit and an optional git identity, which teams use for their roles."
---

# Source manifest

```yaml
apiVersion: v1beta1
kind: Source
metadata:
  name: agents
  realm: default # optional; omitted means default
spec:
  url: github.com/eminwux/agents
  branch: main # exactly one of branch, tag, commit
  git: # optional
    identityRef: { name: git-ssh, realm: default }
  transport: https # optional: https or ssh; unset follows the credential
```

A `Source` is a stored Git repository: an address, a ref and an optional git
identity. Teams name it for their roles, harnesses and checkouts — a
methodology repository such as the agents repository, a project, or kukeon
itself. A Source belongs to no team: any number of teams, and the realm's
`TeamDefaults`, use the same one. It has no runtime and carries **no
`status`**. See [Teams → Sources](../concepts/team.md#sources-and-defaults) for
how teams use it.

kukeond stores it, decoded strictly (one document, no unknown fields), at
`<run-path>/data/<realm>/_sources/<name>.yaml`. It survives a daemon restart
and is deleted when the realm is purged. Teams read the Sources of realm
`default`.

## Creating, reading and deleting

| Command                                                                             | Does                                                                                                 |
| ----------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------- |
| [`kuke create source NAME --url ADDRESS`](../cli/kuke-create.md#kuke-create-source) | Check the address, discover the default branch, fetch once and store the Source.                     |
| [`kuke apply -f source.yaml`](../cli/kuke-apply.md#teams)                           | Store the document as it is: `created`, `updated` or `unchanged`. Nothing is fetched.                |
| [`kuke get sources`](../cli/kuke-get.md#sources)                                    | List name, address, ref, transport and identity; `kuke get source NAME -o yaml` prints the document. |
| [`kuke source show NAME`](../cli/kuke-source.md)                                    | Fetch it and list the roles and harnesses it offers.                                                 |
| [`kuke delete source NAME`](../cli/kuke-delete.md#sources)                          | Delete it; refused while anything references it.                                                     |

`kuke create team` also stores Sources: the project, and every source the
team's declaration defines with an address, unless a Source of that name is
stored (see [The Team document](../concepts/team.md#the-team-document)).
Nothing ever changes or deletes a Source on its own: deleting a team deletes
none, and a team apply only creates the ones it defines.

## metadata

| Field   | Type   | Required | Description                                                                                                    |
| ------- | ------ | -------- | -------------------------------------------------------------------------------------------------------------- |
| `name`  | string | yes      | Lowercase letters, digits, dots or hyphens, starting and ending with a letter or digit. `project` is reserved. |
| `realm` | string | no       | The realm that stores it. Omitted means `default`.                                                             |

## spec

### `spec.url` (string, required)

The repository's address. Accepted forms:

| Form              | Example                                                                      |
| ----------------- | ---------------------------------------------------------------------------- |
| `host/owner/repo` | `github.com/eminwux/agents` (any host with a dot in its name; read as HTTPS) |
| SCP-style SSH     | `git@github.com:eminwux/agents`                                              |
| `ssh://`          | `ssh://git@git.example.org:2222/team/app.git`                                |
| HTTPS             | `https://github.com/eminwux/agents.git`                                      |

Local paths, `file://`, HTTP and other schemes are rejected, and so are a
password or token in the address, query strings and fragments. An SSH user
such as `git@` is allowed.

The address names the repository, not the transport: with a git identity the
fetch and every cell follow the credential (an SSH key fetches over SSH even
for an `https://` address; a token fetches over HTTPS even for a
`git@host:path` address). [`spec.transport`](#spectransport-string-optional)
overrides this: a Source that states one is cloned and fetched over it,
whatever form its address is written in. Two addresses that differ only in transport, user or
a `.git` suffix are the same repository. `kuke get sources` prints the
address as written; `kuke create source` and `kuke team export` print the
short `host/owner/repo` form when the address has no port and no user other
than `git`, with the Source's `transport` next to it when it states one.

### `spec.branch`, `spec.tag`, `spec.commit` (string)

Exactly one is required. A branch is a floating selector, a tag selects
`refs/tags/<name>` and a commit is a full object ID (40 or 64 hex
characters). `kuke create source` discovers the remote's default branch when
none is given.

This is the Source's default ref. A team entry that names the Source may
state its own (see [Teams → Sources and defaults](../concepts/team.md#sources-and-defaults)):
the built-in `kukeon` Source is pinned to the revision `kuke` was built from
and read over HTTPS, while kukeon's own team clones its project from the
built-in `kukeon-dev` Source, the same repository over SSH, at `branch: main`.

### `spec.git` (object, optional)

| Field                                                  | Description                                                                                                                                                             |
| ------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `identityRef`                                          | `{ name, realm }` of a stored git identity (`kuke connector import git`): the credential `kuke` fetches the Source with, and the identity its clones in team cells use. |
| `author`, `committer`, `credential`, `signing`, `sign` | The per-repository overrides a team source has always accepted; see [Teams → Git identity and credentials](../concepts/team.md#git-identity-and-credentials).           |

Without `identityRef`, a fetch uses the realm's default git identity when it
has a credential for the address's host, and otherwise the caller's own git
configuration. See the [git credentials guide](../guides/git-credentials.md#fetching-a-source-on-the-host).

### `spec.transport` (string, optional)

`https` or `ssh`: the transport the Source is cloned, fetched and pushed over,
whatever form `spec.url` is written in. Unset, the transport follows the
credential that covers the address, as described under `spec.url`.

| `spec.transport` | In a cell                                                                                                                                                                                                                 | A fetch `kuke` makes on the host                                                                                                                             |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `https`          | `https://<host>/<path>`. A basic-auth credential that covers it (the Source's own identity, else the cell's default) authenticates it; an SSH key is never used, so with no basic-auth credential the clone is anonymous. | The same URL, with a basic-auth credential (the Source's own, else the realm default when it covers the host); otherwise the caller's own git configuration. |
| `ssh`            | The SSH form of the address, with the SSH key that covers it. A basic-auth credential is never used.                                                                                                                      | The same URL, with an SSH-key credential; otherwise the caller's own git configuration.                                                                      |

Use it where the credential's transport cannot reach the forge: on a host that
blocks outgoing SSH, a Source that only needs to be read can state
`transport: https` and is then cloned anonymously over HTTPS even when the
realm's default git identity is an SSH key. A Source whose own identity
(`spec.git.identityRef` or `spec.git.credential`) is an SSH key with
`transport: https`, or a basic-auth token with `transport: ssh`, cannot be
satisfied: the cell that clones it fails to render, and a fetch fails, with an
error naming the Source, its transport and the identity.

A checkout a cell already has follows the Source: on its next start, its
`origin` is pointed at the URL the transport gives. `kuke` and `kukeond` older
than this field cannot read a Source that sets it.

A Source has no clone path: where a repository is checked out is the team's
choice (`spec.sources[].clonePath`).

## Examples

A public methodology repository:

```yaml
apiVersion: v1beta1
kind: Source
metadata: { name: agents }
spec:
  url: github.com/eminwux/agents
  branch: main
```

A private project fetched with a stored SSH key, pinned to a tag:

```yaml
apiVersion: v1beta1
kind: Source
metadata: { name: web, realm: default }
spec:
  url: git@github.com:acme/web
  tag: v2.1.0
  git:
    identityRef: { name: acme-deploy-key, realm: default }
```

The same with the CLI:

```sh
kuke create source web --url git@github.com:acme/web --tag v2.1.0 --identity acme-deploy-key
kuke get source web -o yaml
```

## Validation

kukeond rejects a document with `invalid source document` when the name is
invalid or `project`, the address fails the check above, it has no ref or more
than one, `spec.transport` is neither `https` nor `ssh`, or `spec.git` is
malformed. A `TeamDefaults` with
`spec.defaults.sources` is rejected and names `kuke create source`: since
this kind, the defaults hold no sources. A default role or harness, or a team,
may name a Source that is not stored; kukeond accepts the document, and
composing a team that reads it fails and names `kuke create source NAME`.
