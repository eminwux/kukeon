---
name: docs-screenshots
description: Regenerate the docs screenshots (docs/site/assets/screenshots/*.png) a web UI change affects, and list the doc pages that show them. Use after changing a flow under web/, before opening the PR. It rewrites only the affected fake-data shots, never runs a full set outside a kukeon dev role cell, and doesn't commit. It also retakes the live shots (cell-terminal-claude, cell-terminal-codex, cell-terminal-shell, cell-terminal-kali, new-agent, replay, shared-attach) when a change affects them or new ones are asked for: a real Claude Code agent, a real Codex agent and two Shells on the host's kukeond, driven with kuke write and kuke screenshot, each terminal shown whole, and every PNG checked against a privacy checklist before it is copied in.
---

# Docs screenshots

The directory holds 18 images. Eleven come from `web/apps/local/tests/screenshots.spec.mjs`: one test per
PNG, titled `[<shot>] …`, run against fake data (`web/apps/local/tests/fixtures/demo-world.mjs`) by
`make docs-screenshots SHOTS="<shot> …"`. Run the steps below from the repository root, in order.
Don't commit anything: print the result for the PR body.

The other seven are the **live shots**: pictures of a real kukeon host, with a real Claude Code agent, a
real Codex agent and two Shells. `make docs-screenshots` never writes them. Step 3 retakes them, with the
[Live procedure](#live-procedure) at the end, when a change affects them or when you are asked for new
ones.

A fake-data shot stays fake when a real host can't show its screen without account details, other
people's cells or a change to the host: `sign-in` and `get-started` (a host that is set up shows neither
first-run screen), `majordomo` (Enable majordomo, on a host that hasn't enabled it), `team`, `configs` and
`config-document` (a real host's teams and Configs name its own repositories and cells), and `new` and
`new-shell`.

Three fake-data shots are the **frame shots**: `console`, `console-narrow` and `manage`. They show the
console's frame around a screen (the sidebar, the top bar, the side panel), where every other shot is a
clip of one part of a screen. A frame shot is never taken live: a real host's sidebar lists every cell of
the host, and it filters apart from the grid. Their tests answer from the console world
(`demoWorld({ console: true })`, six demo cells) and fail when a cell outside it is anywhere on the page,
when the connection footer or the user menu is open, or when the page's text holds an address, a host
name, a home directory, a token or the daemon's socket.

## Shot map

Each fake-data shot, the console sources and routes it shows. A source path is under
`web/packages/console/src/` unless it starts with `web/`.

| Shot              | Route                               | Sources                                                                                                           |
| ----------------- | ----------------------------------- | ----------------------------------------------------------------------------------------------------------------- |
| `sign-in`         | session check fails                 | `auth.tsx`                                                                                                        |
| `get-started`     | `#/`, Get started card              | `get-started.tsx`, `onboarding.mjs`, `use-onboarding.ts`, `initialize.tsx`, `host-login.tsx`, `login-session.tsx` |
| `majordomo`       | cell terminal, Show majordomo panel | `majordomo.tsx`, `panel-cells.mjs`, `terminal.tsx`                                                                |
| `new`             | `#/new`                             | `new.tsx`, `new-entry.mjs`, `new-steps.tsx`                                                                       |
| `new-shell`       | `#/new/shell`                       | `new.tsx`, `new-entry.mjs`, `new-steps.tsx`                                                                       |
| `configs`         | `#/configs`                         | `catalog.tsx`, `list-parts.tsx`, `schedule.tsx`, `schedule-format.mjs`, `bulk-ui.tsx`                             |
| `config-document` | `#/configs/…/<name>?document=1`     | `catalog.tsx`, `page-heading.tsx`                                                                                 |
| `team`            | `#/teams/<name>`                    | `teams-page.tsx`, `teams.mjs`, `schedule-format.mjs`                                                              |
| `console`         | `#/`, a cell in the side panel      | the Workbench, the sidebar and the side panel: see below                                                          |
| `console-narrow`  | `#/` at a phone's width             | the Workbench: see below                                                                                          |
| `manage`          | `#/resources`                       | `manage-nav.tsx`, `main.tsx` (`Dashboard`), `extensions.tsx`                                                      |

The Workbench sources of `console` and `console-narrow` are `workbench.tsx`, `usage-strip.tsx`,
`use-usage.ts`, `usage.mjs`, `cells.mjs`, `screens.ts`, `cell-filter.ts`, `unread.mjs`, `use-unread.ts`,
`display-name.tsx` and `side-panel-toggle.tsx`. `console` also shows the sidebar's cell list
(`cell-sidebar.tsx`) and the side panel (`majordomo.tsx`, `panel-cells.mjs`, `terminal.tsx`). The frame
shots show the app frame too, so everything in [Every shot](#every-shot) affects them like any other shot.

`console` is 3200×2000 from its own 1600×1000 viewport, where the grid has three columns beside the side
panel and the six tiles fit whole. `console-narrow` is 780×1688 from 390×844: a phone's window, so its
bottom edge cuts the second tile. `manage` is the window's top, 1440 px wide, down to the lower of the
Manage list and the Overview's cards.

## Live shots

The seven live shots, the cell each one is taken from, and the console sources they show. The cells are
named in `KUKE_LIVE_CLAUDE_CELL`, `KUKE_LIVE_CODEX_CELL`, `KUKE_LIVE_SHELL_CELL` (a Debian Shell) and
`KUKE_LIVE_KALI_CELL` (a Kali Shell).

| Shot                   | Cell                    | Route                               | Sources                                                                                                                    |
| ---------------------- | ----------------------- | ----------------------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| `cell-terminal-claude` | the Claude agent        | `#/workspace/…/<cell>`              | `terminal.tsx`, `terminal-palette.js`, `starting-screen.tsx`, `attach-registry.ts`, `cell-sidebar.tsx`, `display-name.tsx` |
| `cell-terminal-codex`  | the Codex agent         | `#/workspace/…/<cell>`              | the same as `cell-terminal-claude`                                                                                         |
| `cell-terminal-shell`  | the Debian Shell        | `#/workspace/…/<cell>`              | the same as `cell-terminal-claude`                                                                                         |
| `cell-terminal-kali`   | the Kali Shell          | `#/workspace/…/<cell>`              | the same as `cell-terminal-claude`                                                                                         |
| `new-agent`            | none                    | `#/new/standalone`                  | `new.tsx`, `new-entry.mjs`, `new-steps.tsx`, `new-agent.tsx`                                                               |
| `replay`               | the Claude agent        | cell terminal, Replay               | `replay.tsx`, `recording.mjs`, `recording-source.ts`                                                                       |
| `shared-attach`        | the Debian Shell, twice | cell terminal with the attach toast | `system-notices.mjs`, `system-notice-toasts.tsx`, `notifications.tsx`, `terminal.tsx`                                      |

`web/apps/local/tests/live-screenshots.spec.mjs` takes them; a change to it affects all seven.

## Every shot

These affect every shot, fake-data and live. The fake-data shots then need a full run (see step 2), and
the live shots need a retake (step 3):

- the shared styles and tokens: `style.css`, `tokens.css`, `components.css`, and anything under `web/packages/ui/`;
- the app frame every screen sits in: `main.tsx`, `sidebar-shell.tsx`, `manage-nav.tsx`, `page-heading.tsx`, `routes.ts`, and anything under `web/apps/local/src/`;
- the screenshot pipeline itself: `web/apps/local/tests/fixtures/demo-world.mjs`, `web/apps/local/tests/screenshots.spec.mjs` (unless the change touches one test only: then that test's shot).

## 1. Work out the affected shots

```bash
git fetch origin main
git diff --name-only origin/main...HEAD -- web/
```

Match every listed path against the map: a path in a shot's Sources affects that shot; a path in the
every-shot list affects all 11 fake-data shots. A changed file under `web/` the map doesn't name (a test,
a `.d.mts` declaration, `web/packages/api-client/`) affects no shot unless it changes what a screen
renders: read the diff and decide, and say which you decided. Keep the result as a space-separated list,
`SHOTS`.

Match the same paths against the [Live shots](#live-shots) table. An affected live shot is retaken in
step 3. Never add it to `SHOTS`: `make docs-screenshots` refuses a live shot's name.

When the map is out of date (a screen moved to another source file), fix the table above in the same
change.

## 2. Regenerate

The fixed environment is a kukeon dev role cell: `ROLE_PATH` is `dev` and `KUKEON_CELL_NAME` starts with
`kukeon-dev-`. The console ships no fonts, so any other host renders every image differently.

```bash
fixed=no
[ "${ROLE_PATH:-}" = dev ] && case "${KUKEON_CELL_NAME:-}" in kukeon-dev-*) fixed=yes ;; esac
echo "fixed environment: $fixed"
```

- If step 1 found no fake-data shot, there is nothing to regenerate: go to step 3 when it found a live
  shot, and stop when it found none.
- If step 1 needs every shot and `fixed` is `no`, don't run anything. Report that a full run is needed in
  a kukeon dev role cell, and why (which every-shot path changed).
- If any file under `web/` changed, rebuild the embedded console first: the screenshots come from
  `internal/webui/dist`, which `make web-ui` builds.

```bash
make web-ui
make docs-screenshots SHOTS="<affected shots>"
```

`make docs-screenshots` without `SHOTS` runs all 11 fake-data shots. Run it only when step 1 needs every
shot and `fixed` is `yes`. A shot name the spec doesn't have fails the target ("No tests found"), and so
does a live shot's name ("<name> is a live shot; retake it with the live procedure").

## 3. Retake the live shots

Skip this step when step 1 found no live shot and nobody asked for new ones.

Follow the [Live procedure](#live-procedure) at the end, yourself, in this session. It always retakes
all seven live shots, so they show the same console and the same screens. When it can't run here (see
its _What it needs_), say which need is missing in the PR and leave the committed live shots as they are.

## 4. List the changed and new PNGs

```bash
git status --porcelain -- docs/site/assets/screenshots
```

A changed or new PNG that isn't in `SHOTS` (after a selective run) and isn't a live shot step 3 retook is
an error: report it with its name, and don't keep it (`git restore -- <path>`, or `rm` for a new file).
It usually means the run wasn't in the fixed environment, or the console bundle changed under a shot the
map doesn't connect to the diff.

## 5. List the pages that show each changed PNG

```bash
for png in <changed PNG file names>; do echo "== $png"; git grep -n "$png" -- README.md docs/site overrides; done
```

A PNG no page shows prints only its `==` line. When a retaken live shot shows something else than the
one it replaces, update its alt text on each page listed here.

## 6. Check the references both ways

```bash
cd docs/site/assets/screenshots
for png in *.png; do git grep -q "$png" -- ../../../../README.md ../../../../docs/site ../../../../overrides || echo "not referenced: $png"; done
cd - >/dev/null
git grep -ohE 'assets/screenshots/[A-Za-z0-9._-]+\.png' -- README.md docs/site overrides | sort -u | while read -r ref; do
  [ -f "docs/site/$ref" ] || echo "missing: $ref"
done
```

## 7. Print the result for the PR body

Print, and don't commit:

- the affected shots and why (the changed paths that selected them);
- the live shots: retaken, with the completed [privacy checklist](#privacy-checklist), or not retaken, with
  the need that was missing;
- whether the run was in the fixed environment, or that a full run is still needed there;
- each changed or new PNG with the pages that show it (step 5), and any error from step 4;
- the unreferenced PNGs and missing references (step 6).

## Live procedure

This is step 3. It retakes the seven live shots from four cells on the host's kukeond: a Claude Code
agent, a Codex agent, a Debian Shell and a Kali Shell. You do all of it from this session: `kuke write`
types into a cell's terminal, `kuke screenshot` reads its screen, and `make docs-screenshots-live` takes
the pictures.

**Privacy is the main risk of this step.** A live shot is a picture of a real logged-in session on
someone's host. Each terminal is shown whole, so a harness's banner and status line are in frame, and
they can show account details. Nothing reaches the repository until it has been checked pixel by pixel.

### What it needs

- **`kuke` that reaches the host's kukeond.** A kukeon dev role cell has it: `kuke get cells` lists the
  host's cells.
- **The web UI of the daemon's host.** On that host it is `http://localhost:5129`. In a cell, use the
  host's own `kuke serve` through the cell's default gateway. A `kuke serve` you start in the cell doesn't
  work: it lists the cells but can't attach to a terminal, because the terminal sockets are on the
  daemon's host.

  ```sh
  gateway=$(python3 -c '
  import socket, struct
  for line in open("/proc/net/route").read().splitlines()[1:]:
      field = line.split()
      if field[1] == "00000000":
          print(socket.inet_ntoa(struct.pack("<L", int(field[2], 16))))
          break
  ')
  curl -s -o /dev/null -m 3 -w '%{http_code}\n' "http://$gateway:5129/"
  ```

  `200` means the web UI answers there, and `KUKE_LIVE_URL` is `http://$gateway:5129`.

- **A Claude agent and a Codex agent that are logged in, and two Shells**, one from a Debian image and
  one from a Kali image. `kuke connector list` shows the login the agent templates use,
  `default-agent-claude-state` and `default-agent-codex-state`, as `logged in`. A host login identity
  reads `unknown` from a cell; then the agent's first screen says whether it is logged in.

When one of these is missing, stop: say which one in the PR, and leave the committed live shots as they
are. Don't work around it. Never copy a login, and never point an agent at another Config's state volume.

### One size, the whole terminal

Every terminal shot (the four `cell-terminal-*` shots and `shared-attach`) shows the cell's title row and
the whole terminal: its frame, its first row and its last row, with a harness's input box and status line
on the bottom rows. Nothing caps the height.

- All of them use one viewport, 1440×900 at 2×, set once in the spec (`frame`). In a kukeon dev role cell
  that is a terminal of **128 columns by 47 rows** and an image of **2288×1704** pixels (`shared-attach`
  is 2320×1704, wider by its toast). `replay` is 2288×1704 too, and `new-agent` 2288×702.
- A terminal that doesn't fit the viewport needs a larger viewport, for every terminal shot at once.
  Never scroll the page partway and never give the clip a height. Record why in the PR.
- The browser sets a cell's terminal to the size it is shot at when its page opens, and the session keeps
  that size. Nobody else may be attached to the cell (a `kuke attach`, another browser tab): a second
  client with another size makes the terminal flip between sizes.
- The spec checks all of this and writes no PNG when a check fails:
  - the clip holds the whole terminal element;
  - `kuke screenshot <cell> -o json` reports the cols and rows the browser sent, and the rows it shows
    (while they differ, the spec refocuses the terminal, which sends the size again and types nothing);
  - two `kuke screenshot` reads three seconds apart are the same;
  - the first, the last non-blank and the last row of `kuke screenshot`'s text are the rows the browser
    shows at those places, inside the clip.

### Steps

1. **Record what exists.** Run `kuke get cells` and `kuke get configs` and keep the output outside the
   repository. These are the cells and Configs you must not touch.
2. **Pick or create the cells.** When the operator names the four cells to use, use those and create
   nothing. Otherwise create them, the CLI's **New** → **Standalone agent** with no Sources, and two
   Shells from the web UI's **New** → **Shell** with a Debian and a Kali image:

   ```sh
   kuke create agent --harness claude --name "Demo Claude"
   kuke create agent --harness codex --name "Demo Codex"
   ```

   - Note each cell's `realm/space/stack/cell` and the Config the command created: the new rows of
     `kuke get cells` and `kuke get configs`. An agent's Config is a copy of `default-agent-<harness>`.
   - Never attach to, type into or capture any other cell.

3. **Start the capture, held.** Choose an output directory outside the repository and run the capture in
   the background, with `KUKE_LIVE_HOLD` set:

   ```sh
   KUKE_LIVE_HOLD=1 KUKE_LIVE_URL=http://$gateway:5129 KUKE_LIVE_OUT=<directory> \
     KUKE_LIVE_CLAUDE_CELL=<realm/space/stack/cell> KUKE_LIVE_CODEX_CELL=<realm/space/stack/cell> \
     KUKE_LIVE_SHELL_CELL=<realm/space/stack/cell> KUKE_LIVE_KALI_CELL=<realm/space/stack/cell> \
     make docs-screenshots-live
   ```

   On the daemon's host leave `KUKE_LIVE_URL` out. Without `KUKE_LIVE_OUT` the PNGs land in
   `/tmp/kukeon-live-shots/`.

   The tests run one at a time, in this order: `cell-terminal-claude`, `cell-terminal-codex`,
   `cell-terminal-shell`, `cell-terminal-kali`, `new-agent`, `replay`, `shared-attach`. Each
   of the five terminal tests opens its cell, waits until the session has the browser's size, writes
   `<directory>/<shot>.attached` (holding the size, such as `128x47`) and then waits, attached, for up to
   an hour. That is when you prepare the cell's screen (steps 4 to 6): `kuke screenshot <cell>` now
   prints what the browser shows. `touch <directory>/<shot>.go` takes the picture and starts the next
   test. Don't open the cell anywhere else while it is held.

4. **Prepare an agent's screen** (`cell-terminal-claude`, then `cell-terminal-codex`): one short,
   harmless, offline task in a scratch directory inside the cell. Type the text and press Enter as two
   calls, then read the screen:

   ```sh
   kuke write <cell> --raw '<text>'
   kuke write <cell> '^M'
   kuke screenshot <cell>
   ```

   - Claude: "In a new scratch directory named wordcount-demo, write wordcount.sh, which prints the
     number of words in the file given as its argument, and test.sh, which runs it on a three-line
     sample file. Run the test. Then show me both files and the test output. Do not commit, do not push
     and do not use the network."
   - Codex: "In a new scratch directory named celsius-demo, write celsius.py, which converts a Celsius
     temperature given as its argument to Fahrenheit, and test_celsius.py, a unit test for it. Run the
     test. Then show me both files and the test output. Do not commit, do not push and do not use the
     network."
   - Asking for both files at the end matters. A harness keeps its welcome header at the top of its
     transcript, and the header can show a plan name, a usage note or an update notice. The answer has to
     be longer than the terminal, so the header is above the first row when the agent is done.
   - When a harness asks for permission, read the whole prompt on its screen first. Approve only the file
     writes and the test run inside the scratch directory (`kuke write <cell> '^M'` picks **Yes**). When
     Codex opens on "Update available", `kuke write <cell> '^['` (Esc) skips the update.
   - Never run account, status, usage or cost commands (for example `/status`, `/usage`, `/cost`,
     `/login`), and nothing that prints the environment, tokens, keys, git configuration or SSH keys.
   - Let the agent finish and wait at its prompt. Read `kuke screenshot <cell>`, all of it, against the
     privacy checklist: the first row is below the welcome header, and the last rows hold the input box
     and the status line. Then `touch <directory>/<shot>.go`.

5. **Prepare a Shell's screen** (`cell-terminal-shell`, `cell-terminal-kali` and `shared-attach`): plain
   commands only, typed the same way. Start with `clear`: the browser's terminal opens with the attach
   banner ("To detach, press ^] twice") on its first row, which the session's screen doesn't have, and
   the row check fails until the Shell has cleared its screen.

   ```
   clear
   uname -sr
   cat /etc/os-release
   bash --version | head -1
   apt --version
   ls /usr/bin | head -48 | pr -6 -t -w 120 | expand
   ```

   Then `touch <directory>/<shot>.go`. `shared-attach` opens the Debian Shell again and holds the same
   way: type the commands again, and release it. It then opens a second browser of the same size on the
   cell and takes the picture while the "another client attached · 2 attached" toast is up. It is the one
   shot that shows a toast; every other test fails when a toast is on screen.

6. **The two tests that don't hold.**
   - `new-agent` is **New** → **Standalone agent** at its Harness step. It must show the two templates and
     no identity details.
   - `replay` opens Replay on the Claude agent's cell and shows the latest position of the recording whose
     screen is the session's present one.

7. **A client that leaves can mark an agent's screen** ([#1977](https://github.com/eminwux/kukeon/issues/1977)).
   When a web client detaches, the harness receives a stray Ctrl+G: Claude Code shows "No editor is
   configured" for a few seconds, and Codex adds a "Cannot open external editor" line to its transcript
   for good. So an agent's terminal shot is taken on its first attach after the task, and a retake needs
   a new task.
8. **Check every PNG** against the checklist below: open each one as an image, at full size. If anything
   fails, retake. Never crop a terminal to hide something, and never blur or paint over: the whole
   terminal is the rule, and a retake is the only fix that leaves no trace. A shot that can't be both
   whole and clean is not committed: leave the committed image as it is, and report the shot and what it
   showed.
9. **Copy** the checked PNGs to `docs/site/assets/screenshots/`. They are committed with the change, like
   the fake-data shots, and the PR carries the completed checklist and, for each terminal shot, its cols
   and rows and its image size (the capture prints them).
10. **Clean up.**
    - Cells you created in step 2: delete the cells, then the Configs, by the names noted there, with
      `kuke delete cell <name> --realm <r> --space <s> --stack <t>` and
      `kuke delete config <name> --realm <r> [--space <s>] [--stack <t>]`.
    - Cells the operator named: delete nothing, and leave their scratch directories.
    - Don't delete the `default-agent-claude` or `default-agent-codex` template Configs, any state volume
      (the harness logins live there), any Secret, identity or Source, or anything not created in step 2.
    - Run `kuke get cells` and `kuke get configs` again: the output must match step 1.
    - Remove the output directory.

The demo uses no stored Source: each agent works in a scratch directory inside its own cell, which goes
away when the cell is deleted. A stored Source would write a new object on the host and could show a
remote URL or a private repository name. The demo never commits or pushes, so no git author line appears.

The capture (`web/apps/local/tests/live-screenshots.spec.mjs`) mocks nothing and starts no server. It reads
`KUKE_LIVE_URL` (default `http://localhost:5129`), `KUKE_LIVE_PASSWORD` (unset, it reads the password from
the `web-ui-admin` Secret with `kuke`) and `KUKE_LIVE_OUT` (default `/tmp/kukeon-live-shots`, never a
directory inside the repository). It fails when a cell variable is missing, and it removes every text and
metadata chunk from the PNGs it writes. Without `KUKE_LIVE_HOLD` no test waits: the agents' shots then
show whatever their screens hold, and the Shell shots fail on the attach banner.

### Privacy checklist

Complete it in the PR, one tick per live shot.

**Keep out of frame**

- The browser itself: every shot is a clip of the page, so no tabs, address bar, bookmarks or other
  windows.
- The sidebar, the top bar and the Daemon connection footer: they are outside every clip. The sidebar
  lists every cell of the host, and the footer can name the address the browser reached.
- Toasts and notices: no notice naming another cell, and no "N attached" toast except the one
  `shared-attach` is about.
- Every cell other than the four: no live shot shows the Workbench, the sidebar or a list of cells. The
  pictures of those come from fake data (the frame shots).

**Read every line at 100% zoom of the 2× PNG and confirm none of these appear:**

- email addresses, account, user or display names, organisation or workspace names, plan names;
- tokens, API keys, SSH keys or fingerprints, passwords, one-time codes, login URLs;
- hostnames, IP addresses, the gateway address, home-directory paths of the daemon's host (for example
  `/home/<user>`), socket paths, the kukeond version string. A path inside the cell, such as
  `/home/user/wordcount-demo`, is fine: every cell has that home. So is the cell's own name where a
  harness or a prompt prints it;
- private repository names, remote URLs, git author or committer lines;
- usage, quota, rate-limit, cost or billing figures, or a "limit reached" notice;
- any other cell's name, scope, output or state;
- anything in a cell's output that you wouldn't publish.

**Also check:**

- A title row names only its own cell: its display name and its cell name.
- A status line shows no more than the harness's mode, its model and the cell's own name and directory.
- The PNG carries no metadata. The spec removes text and metadata chunks; the chunk listing below shows
  no `tEXt`, `iTXt`, `zTXt`, `tIME` or `eXIf` chunk.
- The reviewer repeats the check on the committed images.
- Cleanup in step 10 is done, and `kuke get cells` / `kuke get configs` match step 1.

The chunk listing, for every PNG in the output directory:

```sh
python3 -c '
import struct, sys
for path in sys.argv[1:]:
    with open(path, "rb") as f:
        if f.read(8) != bytes([137, 80, 78, 71, 13, 10, 26, 10]):
            sys.exit(path + ": not a PNG")
        chunks = []
        while header := f.read(8):
            length, kind = struct.unpack(">I4s", header)
            chunks.append(kind.decode("ascii"))
            f.seek(length + 4, 1)
    print(path, " ".join(dict.fromkeys(chunks)))
' <directory>/*.png
```

A clean PNG lists `IHDR`, `IDAT` and `IEND`, and may list `sRGB` or `pHYs`.
