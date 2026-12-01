# Web UI corrections: plan

Status: implemented on branch `webui-first-run`, on top of the first-run flow
([web-ui-first-run-plan.md](web-ui-first-run-plan.md)); item 4 reuses its
login-return code. The text below is the plan as written. The implementation
differs in these points:

- The GitHub account lookup is Go code, like the existing use of a token for
  git, not connector YAML.
- The server looks up the account itself when it stores a token, and records
  it under the reserved key `kukeon.io/account`.
- A token also stored for git has a default box, and a `makeDefault`, for each
  of its two identities. An untouched box sends `true` when it shows ticked
  over loaded defaults, and nothing otherwise.
- `kuke connector import` keeps its `--default` flag; there is no
  `--no-default`.
- The Assignments Review screen says that running cells keep their login until
  restarted, but does not list them.

| #   | Problem                                                                | Fix in one line                                                                                        |
| --- | ---------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------ |
| 1   | Once Claude or Codex is logged in, the Log in step loses both buttons  | Keep the per-harness rows on a done step, each with its own state                                      |
| 2   | A GitHub token's git author must be typed by hand                      | Fill the commit author from the token's GitHub account; the user can override                          |
| 3   | The first git identity does not become the Realm default               | "Make this the default" ticked by default; the server sets it where none resolves unless unticked      |
| 4   | Log in from the Identities page does not come back when the login ends | Generalise the login return: go back to the page the login started from                                |
| 5   | A stored GitHub token shows no Status in the Identities table          | Give Secret identities a status: Ready, Incomplete, or (for a checked token) the account it belongs to |
| 6   | The Assignments tab is hard to use                                     | Overview, Edit and Review screens with a plain "who uses which login" view per harness                 |

---

## 1. Log in step: stay usable once one harness is logged in

**Cause.** `StepRow` (`web/packages/console/src/get-started.tsx`) renders a
step's actions only while the step is not done. The Log in step is done as soon
as any harness is logged in (`checklist`, `onboarding.mjs`), so the Claude and
Codex rows disappear together.

**Fix.**

- `StepRow` gets `keepActions` (default false). The Log in step passes it, so its
  harness rows render when the step is done.
- Each harness row shows its own state next to its name:
  - logged in (login identity) → a `Logged in` badge and **Log in again**
    (`LoginButton` already words it so);
  - a token stored → a `Token` badge and the **Use a token** link;
  - neither → **Log in** and **Use a token**, as today.
- New pure helper `harnessState(connector, secrets, logins, templateLogin)` in
  `onboarding.mjs` returning `"logged-in" | "token" | "none"`; it reuses
  `harnessLoggedIn` / `identitiesFor`.
- The step badge stays `Done` (the step's own state); no change to `progress`.

**Tests.** Unit: `harnessState` for each case. Playwright: in the Get started
test, after the Demo login, the step reads `Done`, Demo shows `Logged in` and
**Log in again**, and a second harness connector (add one to `onboardingHost`)
still offers **Log in**.

## 2. GitHub token: fill the git author from the token's account

**Today.** The GitHub identity form's "Also use this token for git" block asks
for an optional commit author by hand (`IdentityForm`, `connector-ui.tsx`);
`githubtoken.Build` keeps it or the linked identity's.

**Design.**

- **Connector declaration, not code.** Nothing in kukeon names a connector, so
  the lookup is declared in `team/connectors/github/connector.yaml` under
  `tokenForGit`:

  ```yaml
  tokenForGit:
    # …existing fields…
    profile:
      url: https://api.github.com/user
      emails: https://api.github.com/user/emails
      noreply: "{id}+{login}@users.noreply.github.com"
  ```

  `pkg/team/connector` parses and validates it (https only, `{id}`/`{login}`
  the only placeholders). A connector without `profile` gets no lookup.

- **Server route.** `POST /api/connectors/{connector}/profile` with
  `{ token }` in the body (same write-only rules as the identity form: the
  token is never logged or stored by this route). New package
  `internal/connector/tokenprofile`:
  1. `GET profile.url` with `Authorization: Bearer <token>` → `login`, `id`,
     `name`, `email`. A 401 is `token_invalid`; a network error is
     `profile_unavailable` (the form keeps working without it).
  2. If `email` is empty, `GET profile.emails` and take the primary verified
     address; a 403/404 there (fine-grained token without the email
     permission) is not an error.
  3. Fall back to `profile.noreply` when no address is readable.
  4. Answer `{ login, name, email, emailSource: "public" | "primary" | "noreply" }`.
     Timeout 10 s, an HTTP client with no proxy surprises (use the server's
     default transport), response bodies capped at 64 KiB.
- **Form: the author fills itself, the user can override.**
  - As soon as the token field holds a value and "Also use this token for git"
    is ticked (it is by default), the form calls the route (debounced 500 ms
    after the last keystroke, once per token value) and fills the Commit author
    name and email.
  - A note under the fields says where they came from: "From GitHub account
    @octocat — public email" / "primary email" / "GitHub's no-reply address".
  - Fields the user has typed in are never overwritten: each field keeps a
    `touched` flag, and a later lookup (a new token) only fills untouched ones.
    Clearing a field and leaving it empty marks it untouched again.
  - A lookup failure never blocks the form: "Could not read the GitHub account:
    the token was refused" (401) or "GitHub could not be reached; enter the
    author by hand" next to the fields, which stay editable.
  - A small **Fill again from GitHub** link re-runs the lookup and overwrites
    both fields, for a user who wants the GitHub values back.
  - While editing an existing identity (rotation), the stored author is kept;
    the lookup only fills fields that are empty.
- **Status hook (item 5).** The same answer gives the account name the token
  belongs to; the form sends `account: <login>` with the identity so the
  Identities table can show it.
- The CLI (`kuke connector import github --git`) gets `--author-from-token`
  using the same package; optional, can follow later.

**Tests.** Go: `tokenprofile` against an `httptest` server (public email,
primary from `/user/emails`, emails 403 → noreply, 401 → `token_invalid`,
oversized body). Connector yaml parse/validate. Playwright (mocked route):
typing a token fills name and email with the source note; a field the user
typed in survives a second lookup; **Fill again from GitHub** overwrites both;
a 401 shows the refusal and leaves the fields editable; the stored identity
carries what the user finally submitted.

## 3. The first git identity becomes the Realm default

**What is known.** "Make this the default" in `IdentityForm` starts **off**
until `GET /api/connectors/defaults` for the scope has loaded
(`connector-ui.tsx`, `defaultOn`), and the default is set at the level the
identity is stored at (Realm, Space or Stack) — so a git identity stored at a
Space or created before the defaults load is not the Realm default.

**Step 1 — confirm the cause.** Reproduce on a fresh host with each path that
creates a git identity: New identity → SSH key / username and token / by hand,
Import from this machine, and a GitHub token with git. Note for each which
default is set (Defaults tab). Expected culprits: the load race above, and
identities stored below the Realm.

**Step 2 — fix on the server, so every path behaves the same.**

- `scopedefaults.EnsureFirst(ctx, client, catalog, conn, method, ref)`: when no
  default resolves for the connector (and method) at the identity's realm, set
  the stored identity as the **Realm** default. For an identity stored at a
  Space or Stack it sets the default at that level instead (a Realm default
  cannot point below the Realm) and says so.
- The user decides; the default is on. The request's `makeDefault` becomes a
  tri-state:
  - `true` → set the default (today's behaviour);
  - `false` → never set it, also for the first identity (the user unticked);
  - absent → `EnsureFirst`: set it only when none resolves.
- Applied after a successful store by: the identity route (`connectors.go`,
  `createIdentity`), `githubtoken.Store` (both the token and its git identity)
  and the git import route (`importGit`). The CLI paths send no flag, so they
  get `EnsureFirst` too; `--no-default` sends `false`.
- Form: "Make this the default" starts **ticked**, also while the scope's
  defaults load (today it starts unticked until they answer). When a default
  already resolves it starts unticked with "Current default: <name>"; ticking
  it replaces that default. The form sends `makeDefault` only when the user
  touched the box, so an untouched box falls to `EnsureFirst` on the server
  and the load race cannot matter.
- The result already lists the defaults set (`Defaults`); the toast then says
  "It is now the default in …" without extra code.

**Tests.** Go: no flag + no default → set; no flag + a default → kept;
`false` on the first identity → nothing set; `true` → replaced; the GitHub
token with git sets both. Playwright: the box starts ticked; a git identity
created right after the page opens (defaults not answered yet) becomes the
default; unticking it stores the identity with no default; with a default
already set, the box starts unticked and names it.

## 4. Log in from the Identities page returns there

**Cause.** The first-run branch only records a login started from Get started
(`startLogin(..., { returnHome: true })`); every other **Log in** navigates to
the cell and forgets where it came from.

**Fix.**

- `login-return.ts`: the record gets `returnTo: string` (a route href) instead
  of a fixed home. `finishLogin` keeps `returned` for the Get started focus.
- `startLogin` / `LoginButton`: replace `returnHome` with `returnTo?: string`.
  Callers:
  - Get started → `homeLink()`;
  - Identities list row and identity page (`identities-page.tsx`,
    `identity-page.tsx`) → the current route (`routeHref` of the page);
  - New agent "Log in first" → the New agent page;
  - majordomo panel fix → no return (it is a side panel; leave as today).
- `main.tsx` `loginEnded` navigates to `record.returnTo`; the toast is the same.
  The Get started card's Next-step focus only runs when `returnTo` is home.
- The first-run shell rule (hide the sidebar on the login screen) stays tied
  to first run, not to the record.

**Tests.** Playwright: Log in from the Identities list → cell screen → the
login ends → back on the Identities list with the toast and the row
`Logged in`; same from an identity's page.

## 5. Status of a Secret identity in the Identities table

**Cause.** `identityRows` (`identities.mjs`) gives a Secret identity
`status: ""`, and the table renders `—` for anything that is not a login
identity (`identities-page.tsx`, Status column).

**Fix.**

- `secretStatus(connector, identity)` in `identities.mjs`:
  - `Incomplete` when a field the connector marks `required` for the Secret's
    type is missing (git `hosts` for ssh-key/basic-auth);
  - otherwise `Ready`.
    A Secret is never read back, so `Ready` means "stored and complete", not
    "the token still works"; the tooltip says so.
- The table and the identity page show it with the same badge component as the
  login state (`tone-ok` / `tone-warning`).
- With item 2, a token stored after a profile lookup carries `account` in its
  identity fields; the status then reads `Ready · @<login>`.
- Rows of a token whose linked git identity is stale (`staleGitNotice` case)
  read `Ready` with a warning note on the identity page, unchanged.

**Tests.** Unit: `secretStatus` for complete, missing hosts, opaque token.
Playwright: after creating a GitHub token with git, both rows (github-token and
its git identity) show `Ready`.

## 6. A simpler Assignments tab

**What makes it hard today** (`assignments-tab.tsx`, `assignments.mjs`):

- a grid of teams × harness connectors, with each cell's rule written in its own
  vocabulary ("Same as All teams", "Each role its own login", "System default");
- a **Change** button per cell opening an inline editor of four radio modes,
  two selects and a "harness state" select;
- a pending change that must be **Previewed** before **Apply**, worded with
  manifest paths (`spec.connectors.<name>`, `TeamDefaults`);
- filters ("Only overrides", "Not logged in") to make the grid readable.

**New layout: one section per harness (Claude, Codex).**

1. **Default for every agent** — one line:
   "Agents log in to Claude with **[default-agent-claude-state ▾]** · Logged in".
   The select lists the login identities and tokens of the connector, plus
   "Each agent role its own login". This is the TeamDefaults choice.
2. **Exceptions** — a short list, only the teams and roles that differ:
   "Team **web** · role **reviewer** → **web-reviewer-claude-state** · Empty ·
   [Log in] [Remove]". **Add exception** opens a small form: team, role
   (optional, "All roles"), identity. Nothing is shown for teams that inherit.
3. **Who uses what** — collapsed by default: the full team/role list with the
   identity each one ends up with, read-only. This replaces the grid for
   checking, without being the place to edit.

**Additional screens.** The tab becomes three screens, with the team wizard's
step bar (`Overview · Edit · Review`) so the user always knows where they are.

1. **Overview** (the tab's landing screen, read-only):
   - A short "How it works" panel, always visible at the top and collapsible
     (remembered per browser): a three-box picture
     **All teams → Team → Role**, each arrow labelled "unless it sets its own",
     and one sentence per box ("All teams: what every agent uses",
     "Team: overrides All teams for its roles", "Role: overrides its team").
     The picture is inline SVG built from the same tokens as the page, so it
     follows the theme.
   - One card per harness (Claude, Codex) answering the question users
     actually ask: "Which login does each agent use, and is it logged in?"
     — the default identity with its state badge, the number of exceptions,
     and a line per problem ("2 roles use web-reviewer-claude-state, which is
     not logged in · Log in").
   - **Change** on a card opens the Edit screen for that harness.
2. **Edit** (one harness): the default line and the Exceptions list described
   above, with **Add exception**, **Remove** and **Cancel**. Edits are drafts
   only; nothing is written. **Review changes** is enabled once something
   differs from what is stored, and shows the count ("3 changes").
3. **Review** (before anything is written):
   - A before → after table in plain words, one row per team and role whose
     identity changes: "web / reviewer: default-agent-claude-state →
     web-reviewer-claude-state (Empty — needs a login)".
   - The consequences, each as one sentence: running cells that keep their
     current login until restarted (with their names), identities that would
     be shared by several roles (`sharedLoginNote`), identities not logged in
     (with **Log in**, returning here via item 4).
   - **Show details** reveals the per-team plan views (the current preview
     calls) and the manifest fields written, for operators.
   - **Apply** writes; **Back** returns to Edit with the drafts kept. After
     Apply the Overview shows again with a success toast naming what changed.

The route keeps the screen and harness (`#/identities?section=assignments&step=edit&connector=claude`)
so Back/Forward and reloads work. Drafts live in memory only: a reload on Edit
or Review loses them and opens Edit with what is stored.

- The token method's "harness state" moves under an **Advanced** disclosure in
  the exception form; it is rarely needed.
- Warnings that matter stay visible: a login identity shared by several roles
  (`sharedLoginNote`), and an identity that is not logged in (with **Log in**,
  returning to this tab via item 4).

**Implementation.**

- Keep `assignments.mjs` as the model (its pick/choice logic and writes are
  right); add `sectionModel(teams, connector, logins, system)` returning
  `{ default, exceptions, effective }`, and `exceptionChoices(...)`.
- New pure helpers for the screens: `harnessSummary(...)` (Overview card:
  default, exception count, problems), `draftChanges(stored, drafts)` (what
  Review lists: before → after per team/role) and `consequences(...)`
  (running cells, shared identities, logins missing).
- New `assignments-tab.tsx` UI on top of it: `AssignmentsOverview`,
  `AssignmentsEdit`, `AssignmentsReview` and a small `HowAssignmentsWork`
  panel. Drop the grid, the per-cell Editor and the filters. Writes go
  through the same team / TeamDefaults routes as today, so no server change.
- Update the docs section of the Identities page in `docs/site/` and
  `docs/web-ui-design.md`.

**Tests.** Unit: `sectionModel` (no exceptions, team-level exception,
role-level exception, TeamDefaults "each role its own"), `harnessSummary`,
`draftChanges`, `consequences`. Playwright: the Overview shows the picture and
one card per harness with its problems; Change → Edit → change the default,
add and remove an exception → Review lists the before → after rows and the
running cells → Back keeps the drafts → Apply writes the same documents the
current tests assert and returns to the Overview; Cancel writes nothing; the
step is kept in the URL.

---

## Order and size

1. Items 1, 4, 5 — small, browser only (plus `startLogin` signature). One PR.
2. Item 3 — server rule + form tweak. One PR.
3. Item 2 — connector yaml field, new package and route, form button. One PR.
4. Item 6 — UI rewrite on the existing model. One PR, after a screenshot
   review of the new layout.

## Before pushing

`make fmt-check`, `make test`, `make web-ui-check`, `make web-ui-unit`,
`make web-ui-test`, pre-commit on the changed files
([pre-push-checks.md](pre-push-checks.md)).

## Decisions

1. Item 2: the commit author fills itself from the token's GitHub account;
   the user can override it, and their edits are never overwritten.
2. Item 3: "Make this the default" is ticked by default; an explicit untick
   is respected, also for the first identity.
3. Item 6: the Assignments tab gets additional screens — Overview (with a
   "How it works" picture), Edit and Review — instead of the inline grid
   editor and confirm dialog.
