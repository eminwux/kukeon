# Web UI first-run flow: implementation plan

Status: implemented on branch `webui-first-run`.

## Goal

The first time a user opens the web UI, the screen leads them through setup:

1. The sidebar is hidden. The Workbench shows only the Get started card.
2. The user clicks **Initialize** (if the host is not initialized yet).
3. The user clicks **Log in** for Claude or Codex.
4. The login identity is created and the user is taken **immediately** to the
   login cell's terminal screen — also while the cell is still `Pending`
   (pulling the image), not only once its container has started.
5. The user completes the login; the login process exits and the cell stops.
6. The user is taken back to the Workbench home, where the Get started card
   shows Initialize and Log in as done, and the sidebar is back.
7. The user sets up git from the card's next step.

## Current behaviour

| Step                  | Today                                                                                                                                                                                                                    | Where                                                                                               |
| --------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------- |
| First open            | The left sidebar is expanded by default (`collapsed` is read from localStorage, default `false`). Its first entry is the Majordomo entry, which shows a compact Initialize prompt on an uninitialized host.              | `web/packages/console/src/sidebar-shell.tsx:23`, `majordomo.tsx:252-261`, `main.tsx:841-865`        |
| Initialize            | The Get started card's Initialize step runs `POST /api/teams/init`.                                                                                                                                                      | `get-started.tsx`, `initialize.tsx`                                                                 |
| Log in                | `LoginButton` → `startLogin` → `POST /api/connectors/<name>/login`. The browser navigates to the session cell only after the response arrives.                                                                           | `connector-ui.tsx:116-152`                                                                          |
| Pending wait          | The login handler calls `loginidentity.Start`, which waits on the daemon's `CreateCell` until the container has started (image pull included). Meanwhile the user stays on the card with the button reading "Starting…". | `internal/webserver/connector_logins.go:199`, `internal/connector/loginidentity/session.go:167-271` |
| Starting screen       | The cell screen already has a starting screen for a `Pending` cell (#1786) and attaches once it is ready, but it is never reached during a login's Pending time.                                                         | `terminal.tsx:480-487`                                                                              |
| Login completes       | `claude auth login` exits after login. The login cell is `AutoDelete: true`, so it stops and is reaped. The UI stays on the screen of a cell that has ended.                                                             | `team/connectors/claude/connector.yaml:29`, `loginidentity.go:392`                                  |
| Back on the Workbench | The Get started card shows the Git step as recommended, with a "New Git identity" link.                                                                                                                                  | `get-started.tsx:79`, `onboarding.mjs:134`                                                          |

## Design

### 1. First-run mode: hide the sidebar

**Shared onboarding state**

- New hook `useOnboarding(revision, inventory, configs, majordomoCells)` in
  `web/packages/console/src/use-onboarding.ts`. It takes over the data reads
  now inside `GetStarted`: `/teams`, `/connectors`, `/catalog/secrets`,
  `/agents/templates`, `/connectors/logins` (with the 3 s re-read while a login
  session runs). It returns `{ items, settled, harnesses, git, teamsLoaded }`.
- The reads are no longer gated on `settings.showGetStarted`: first-run mode
  needs them even if the card is dismissed. They are cheap and already polled
  by other pages.
- `GetStarted` takes the hook's result as props instead of reading itself.
  `main.tsx` calls the hook once and passes the result down.

**First-run rule**

- New pure function `firstRun(items)` in `onboarding.mjs` (+ `.d.mts`): true
  while the `initialize` or `login` step is not done.
- `main.tsx` computes `const setup = firstRun(items)` and treats the state as
  unknown until `teamsLoaded && settled`. While unknown, it renders the shell
  without the sidebar too, so a set-up host does not flash a hidden sidebar
  and a new host does not flash a visible one. (The wait is one round of
  reads; the content area shows its usual loading text.)

**Rendering**

While first run is true or unknown, `main.tsx` does not render:

- the `<aside className="sidebar">` (including `MajordomoSidebarEntry` and its
  compact Initialize prompt),
- `SidebarRail`, `SidebarResizer`, the sidebar scrim,
- the `☰` menu toggle,
- `MajordomoToolbarButton`, and `MajordomoPanel` is forced closed
  (`dock.open` is ignored, not overwritten, so the saved preference survives).

The app shell gets a `first-run` class. CSS (in the console stylesheet) sets
`--sidebar-width: 0` and `--majordomo-width: 0` for it, so the content area
takes the full width.

The saved `collapsed` setting is not changed. When first run ends, the sidebar
returns in whatever state the user left it (expanded by default).

First run only constrains the Workbench and the login cell screen. If the user
follows a link elsewhere (for example "Use a token" → Identities), the sidebar
shows there so they are not stranded. Rule: hide only when
`route.view === "workbench"` or the route is the recorded login cell's screen
(see step 3).

### 2. Initialize

No change to `InitializePrompt`. It stays in the Get started card's first
step. The compact prompt in `MajordomoSidebarEntry` is not visible during first
run because the sidebar is hidden; it stays for hosts that leave first run and
later lose their teams.

After initialization `onChanged` re-reads the teams and templates, so the Log
in step shows a `LoginButton` per harness (from `templateLogins`).

### 3. Open the login terminal as soon as the login cell is created

**Server: split `loginidentity.Start`**

In `internal/connector/loginidentity/session.go`:

- `Prepare(ctx, client, catalog, req) (Prepared, error)` does everything that
  is decided without waiting on the container: resolve the connector and
  method, load the harness, ensure the Volume, pick the image, build the
  cell doc with a new session nonce, look up the existing cell. Outcomes:
  - a live session exists → `Prepared{Session: …, Attached: true}`, nothing
    to launch;
  - an ended session not reaped yet → delete it (as today), then fall through;
  - otherwise → `Prepared{Session: …, Doc: doc, Nonce: nonce}` to launch.
- `Launch(ctx, client, p Prepared) (Session, error)` is today's `create`
  unchanged, including deleting a cell that failed to start (only the cell
  with this nonce) and stripping the log hint.
- `Start` stays and becomes `Prepare` followed by `Launch`, so `kuke login`
  (the CLI) behaves exactly as before.

**Server: reply before the container starts**

In `internal/webserver/connector_logins.go`, `startLogin`:

1. Run `Prepare`. A failure is returned as now.
2. If `Attached`, return the session as now.
3. Otherwise store the cell first so the browser has something to show. The
   daemon's `CreateCell` is the call that blocks; run `Launch` in a goroutine
   with `context.WithTimeout(context.WithoutCancel(r.Context()), loginStartTimeout)`
   (10 minutes, enough for a cold image pull), and reply at once with
   `loginResult{Identity: …, Session: sessionCell(doc), Created: …}`.
4. The goroutine records a failure in a new in-memory
   `loginStarts` map on `connectorAPI` (mutex-guarded, keyed by
   `loginidentity.IdentityKey(volume)`, value `{nonce, error, at}`); a success
   clears the entry. Entries older than an hour are dropped on write.

**Server: report a start failure**

`GET /api/connectors/logins` (`loginIdentities`) adds `startError` (string,
omitted when empty) to each identity view whose key has a recorded failure.
A new `POST …/login` for the same identity clears the entry before preparing.

**To verify first:** whether the daemon stores the cell's metadata as
`Pending` before it pulls the image, or only after. If only after, the cell is
missing from the inventory during the pull; the browser handles that (below),
so the plan works either way, but the starting screen then shows "Creating
login cell…" rather than the cell's own Pending status.

**Browser: navigate at once, show the starting screen**

- `startLogin` (`connector-ui.tsx`) records the login (step 4's store) and
  navigates as soon as the reply arrives, which is now immediate.
- The cell screen (`terminal.tsx`, around line 476): when the selected cell
  is the recorded login cell and is not in the inventory yet, treat it as
  `Pending`: show the starting screen with "Creating login cell…", not the
  unavailable/log view. The inventory refresh is bumped (`refresh()`) right
  after navigation so the cell appears as soon as the daemon lists it.
- When the cell turns `Ready`, the existing auto-attach logic attaches the
  terminal. No new attach code.
- The cell screen reads `/connectors/logins` for the recorded identity while
  it is on screen and the cell is not attached. If `startError` appears, it
  replaces the starting screen with an error notice (`ErrorNotice`, kind
  "Identity") and a "Back to Get started" link to the Workbench, and the
  login record is cleared.

### 4. Return to the Workbench when the login ends

**Login record**

New module `web/packages/console/src/login-return.ts`: a small external store
(same pattern as `initialize.tsx`) holding at most one
`{ scope: string[], connector: string, volume: SecretRef, seen: boolean }`.

- `startLogin` sets it before navigating (only logins started from the UI).
- It lives in memory only. A reload forgets it, and the user is simply left
  on the cell screen, as today.

**Return hook**

`useLoginReturn(cellScreenScope, inventory, terminals, logins)` in
`main.tsx`:

- Arms (`seen = true`) once the recorded cell is in the inventory with an
  active state, or its terminal session is attached. Before that nothing
  fires, so the gap before the cell is first listed does not bounce the user
  back.
- Fires when, after arming, any of these holds: the terminal session gets the
  server's `exit`/ended state; the cell's state is no longer active
  (`Stopped`, `Exited`, `Failed`, …); the cell is no longer listed (reaped by
  `AutoDelete`).
- Only fires while the recorded cell's screen is shown. If the user navigated
  away, it waits and fires when they come back to it (or the record is
  replaced by a new login).
- A start failure (step 3) does not fire it; the error screen handles that.

When it fires:

1. Clear the record.
2. `refresh()` and re-read `/connectors/logins`.
3. Navigate to the Workbench (`homeLink()` in `routes.ts`).
4. Toast (`useNotify`):
   - identity state no longer empty → success, "Logged in to <Claude|Codex>.";
   - still empty → warning, "The login ended without credentials. Log in again
     from Get started."
5. Re-enable the card if it was dismissed (`set("showGetStarted", true)`), so
   the user lands on Get started.

With Initialize and Log in done, `firstRun` is false and the sidebar returns.

### 5. Get started, then git

- `GetStarted` marks the first step that is not done (required or
  recommended, in list order) as next: an `is-next` class and a "Next" badge
  in place of its state badge.
- On mount after a login return (a one-shot flag on the return store), it
  scrolls that step into view and focuses its first action. Here that is the
  Git step's "New Git identity" link (`newIdentityLink(git.name)`).
- The Git flow itself is unchanged.

## Files

| File                                                                | Change                                                                             |
| ------------------------------------------------------------------- | ---------------------------------------------------------------------------------- |
| `internal/connector/loginidentity/session.go`                       | Split `Start` into `Prepare` + `Launch`; `Start` composes them.                    |
| `internal/connector/loginidentity/session_test.go`                  | Tests for `Prepare`/`Launch`, `Start` unchanged.                                   |
| `internal/webserver/connector_logins.go`                            | Async launch, `loginStarts` map, `startError` in the list view.                    |
| `internal/webserver/connector_logins_test.go`                       | Reply-before-launch, failure reporting, retry clears the error.                    |
| `web/packages/console/src/onboarding.mjs` (+ `.d.mts`, `.test.mjs`) | `firstRun(items)`, `nextStep(items)`.                                              |
| `web/packages/console/src/use-onboarding.ts`                        | New hook with the onboarding reads.                                                |
| `web/packages/console/src/get-started.tsx`                          | Takes onboarding props; next-step marker and focus.                                |
| `web/packages/console/src/login-return.ts`                          | New login record store.                                                            |
| `web/packages/console/src/connector-ui.tsx`                         | `startLogin` records the login.                                                    |
| `web/packages/console/src/connectors.mjs`                           | Normalize `startError` in `loginIdentitiesFor`.                                    |
| `web/packages/console/src/terminal.tsx`                             | Starting screen for the recorded login cell before it is listed; start error view. |
| `web/packages/console/src/main.tsx`                                 | First-run rendering; `useLoginReturn`.                                             |
| Console stylesheet                                                  | `.app-shell.first-run`, `.get-started-step.is-next`.                               |
| `web/apps/local/tests/`                                             | Playwright first-run test.                                                         |
| `internal/webui/dist/`                                              | Regenerated by `make web-ui`.                                                      |
| `docs/web-ui-design.md`                                             | Describe first-run mode and the login return.                                      |

All new Go files get the Apache 2.0 + SPDX header. Any new reusable error
sentinel goes in `internal/errdefs/`.

## Tests

**Go**

- `Prepare` then `Launch` gives the same result as the old `Start` for: a new
  session, a live session joined (`Attached`), an ended session cleared and
  restarted, a foreign cell with the same name (error).
- `Launch` failure deletes only the cell with its own nonce.
- Web server: `POST …/login` returns before a fake `CreateCell` that blocks
  is released; the response carries the session cell.
- A failing fake `CreateCell` shows up as `startError` in `GET
/connectors/logins`; a new `POST …/login` clears it.

**Unit (node test runner, `onboarding.test.mjs` and new tests)**

- `firstRun`: true for uninitialized; true for initialized and not logged in;
  false once logged in (login identity or token).
- `nextStep`: picks the first open step in order, skips done ones.
- Login return conditions: not armed before the cell is seen; fires on exit,
  on a stopped state, on disappearance; does not fire on a start error.

**Playwright (`web/apps/local/tests`)**

1. Uninitialized host: no sidebar, no ☰, no majordomo button; Get started
   visible.
2. Initialize → the Log in step shows Claude and Codex buttons.
3. Log in with an image pull that hangs: the URL is the login cell's screen
   at once, showing the starting screen.
4. Release the pull: the cell turns Ready and the terminal attaches.
5. The session ends: back on the Workbench, success toast, Initialize and Log
   in done, the Git step marked Next and focused, the sidebar visible.
6. A start failure: the error shows on the cell screen with a link back; no
   redirect.

**Before pushing** (see `docs/pre-push-checks.md`)

- `make web-ui` and commit `internal/webui/dist`; `make web-ui-check`.
- `make fmt-check`, Go tests for `internal/connector/loginidentity` and
  `internal/webserver`, the web workspace's tests and Playwright suite.
- The web server is part of `kuke serve`, not the daemon, so the `make
dev-init` daemon-parity check is not required; a manual run of the flow
  against a dev host is.

## Open questions (defaults in bold)

1. **"Majordomo sidebar"** — read as **the left sidebar**, which leads with
   the Majordomo entry. The right majordomo panel is also kept closed during
   first run.
2. When the sidebar comes back — **once Initialize and Log in are done**, or
   only after git is set up / the card is dismissed.
3. Get started as a modal dialog or **as the existing card**.
4. Codex: confirm its login command exits after a successful login. If it
   does not, the server must stop the login cell once the connector's marker
   file (`auth.json`) appears; that would be a new watcher in the web server
   or the daemon and is not in this plan.
5. `loginStartTimeout` of **10 minutes** for the background launch.
