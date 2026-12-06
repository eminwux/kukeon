---
name: docs-screenshots
description: Regenerate the docs screenshots (docs/site/assets/screenshots/*.png) a web UI change affects, and list the doc pages that show them. Use after changing a flow under web/, before opening the PR. It rewrites only the affected fake-data shots, never runs a full set outside a kukeon dev role cell, and doesn't commit. It also retakes the live shots (cell-terminal-claude, cell-terminal-codex) when a change affects them or new ones are asked for: real Claude Code and Codex agents on the host's kukeond, driven with kuke write and kuke screenshot, and checked against a privacy checklist before a PNG is copied in.
---

# Docs screenshots

The screenshots come from `web/apps/local/tests/screenshots.spec.mjs`: one test per PNG, titled
`[<shot>] …`, run against fake data (`web/apps/local/tests/fixtures/demo-world.mjs`) by
`make docs-screenshots SHOTS="<shot> …"`. Run the steps below from the repository root, in order.
Don't commit anything: print the result for the PR body.

Two images are not made that way. `cell-terminal-claude.png` and `cell-terminal-codex.png` are the
**live shots**: real Claude Code and Codex sessions on a real kukeond. `make docs-screenshots` never
writes them. Step 3 retakes them, with the [Live procedure](#live-procedure) at the end, when a change
affects them or when you are asked for new ones.

## Shot map

Each shot, the console sources and routes it shows. A source path is under
`web/packages/console/src/` unless it starts with `web/`.

| Shot                  | Route                               | Sources                                                                                                                             |
| --------------------- | ----------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| `sign-in`             | session check fails                 | `auth.tsx`                                                                                                                          |
| `get-started`         | `#/`, Get started card              | `get-started.tsx`, `onboarding.mjs`, `use-onboarding.ts`, `initialize.tsx`, `host-login.tsx`, `login-session.tsx`                   |
| `workbench`           | `#/`                                | `workbench.tsx`, `cells.mjs`, `screens.ts`, `cell-sidebar.tsx`, `cell-filter.ts`, `unread.mjs`, `use-unread.ts`, `display-name.tsx` |
| `cell-terminal-shell` | `#/workspace/…/debian-1`            | `terminal.tsx`, `terminal-palette.js`, `starting-screen.tsx`, `attach-registry.ts`, `cell-sidebar.tsx`                              |
| `majordomo`           | cell terminal, Show majordomo panel | `majordomo.tsx`, `panel-cells.mjs`, `terminal.tsx`                                                                                  |
| `new`                 | `#/new`                             | `new.tsx`, `new-entry.mjs`, `new-steps.tsx`                                                                                         |
| `new-agent`           | `#/new/standalone`                  | `new.tsx`, `new-entry.mjs`, `new-steps.tsx`, `new-agent.tsx`                                                                        |
| `new-shell`           | `#/new/shell`                       | `new.tsx`, `new-entry.mjs`, `new-steps.tsx`                                                                                         |
| `configs`             | `#/configs`                         | `catalog.tsx`, `list-parts.tsx`, `schedule.tsx`, `schedule-format.mjs`, `bulk-ui.tsx`                                               |
| `config-document`     | `#/configs/…/<name>?document=1`     | `catalog.tsx`, `page-heading.tsx`                                                                                                   |
| `team`                | `#/teams/<name>`                    | `teams-page.tsx`, `teams.mjs`, `schedule-format.mjs`                                                                                |
| `replay`              | cell terminal, Replay               | `replay.tsx`, `recording.mjs`, `recording-source.ts`                                                                                |
| `shared-attach`       | cell terminal with the attach toast | `system-notices.mjs`, `system-notice-toasts.tsx`, `notifications.tsx`, `terminal.tsx`                                               |

## Live shots

The two live shots, and the console sources they show:

| Shot                   | Route                              | Sources                                                                                                                    |
| ---------------------- | ---------------------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| `cell-terminal-claude` | `#/workspace/…/<Claude demo cell>` | `terminal.tsx`, `terminal-palette.js`, `starting-screen.tsx`, `attach-registry.ts`, `cell-sidebar.tsx`, `display-name.tsx` |
| `cell-terminal-codex`  | `#/workspace/…/<Codex demo cell>`  | `terminal.tsx`, `terminal-palette.js`, `starting-screen.tsx`, `attach-registry.ts`, `cell-sidebar.tsx`, `display-name.tsx` |

`web/apps/local/tests/live-screenshots.spec.mjs` takes them; a change to it affects both.

## Every shot

These affect every shot, fake-data and live. The fake-data shots then need a full run (see step 2), and
both live shots need a retake (step 3):

- the shared styles and tokens: `style.css`, `tokens.css`, `components.css`, and anything under `web/packages/ui/`;
- the app frame every screen sits in: `main.tsx`, `sidebar-shell.tsx`, `manage-nav.tsx`, `page-heading.tsx`, `routes.ts`, and anything under `web/apps/local/src/`;
- the screenshot pipeline itself: `web/apps/local/tests/fixtures/demo-world.mjs`, `web/apps/local/tests/screenshots.spec.mjs` (unless the change touches one test only: then that test's shot).

## 1. Work out the affected shots

```bash
git fetch origin main
git diff --name-only origin/main...HEAD -- web/
```

Match every listed path against the map: a path in a shot's Sources affects that shot; a path in the
every-shot list affects all 13 fake-data shots. A changed file under `web/` the map doesn't name (a test,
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

`make docs-screenshots` without `SHOTS` runs all 13 fake-data shots. Run it only when step 1 needs every
shot and `fixed` is `yes`. A shot name the spec doesn't have fails the target ("No tests found"), and so
does a live shot's name ("<name> is a live shot; retake it with the live procedure").

## 3. Retake the live shots

Skip this step when step 1 found no live shot and nobody asked for new ones.

Follow the [Live procedure](#live-procedure) at the end, yourself, in this session. It always retakes
both live shots, so the pair shows the same console. When it can't run here (see its _What it needs_),
say which need is missing in the PR and leave the committed live shots as they are.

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

This is step 3. It retakes `cell-terminal-claude.png` and `cell-terminal-codex.png` from two real agents
on the host's kukeond. You do all of it from this session: `kuke write` types into an agent's terminal,
`kuke screenshot` reads its screen, and `make docs-screenshots-live` takes the pictures.

**Privacy is the main risk of this step.** A live shot is a picture of a real logged-in session on
someone's host. Harness banners, status lines and agent output can show account details. Nothing reaches
the repository until it has been checked pixel by pixel.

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

- **A Claude agent and a Codex agent that are logged in.** `kuke connector list` shows the login the
  agent templates use, `default-agent-claude-state` and `default-agent-codex-state`, as `logged in`. A
  host login identity reads `unknown` from a cell; then the agent's first screen says whether it is
  logged in.

When one of these is missing, stop: say which one in the PR, and leave the committed live shots as they
are. Don't work around it. Never copy a login, and never point an agent at another Config's state volume.

### Steps

1. **Record what exists.** Run `kuke get cells` and `kuke get configs` and keep the output outside the
   repository. These are the cells and Configs you must not touch.
2. **Pick or create the agents.** When the operator names two standalone agents to use, use those and
   create nothing. Otherwise create them, the CLI's **New** → **Standalone agent** with no Sources:

   ```sh
   kuke create agent --harness claude --name "Demo Claude"
   kuke create agent --harness codex --name "Demo Codex"
   ```

   - Note each cell's `realm/space/stack/cell` and the Config the command created: the new rows of
     `kuke get cells` and `kuke get configs`. The Config is a copy of `default-agent-<harness>`.
   - Nobody else should be attached when you shoot: an attach toast fails the capture.

3. **Size the terminals.** Run the capture of step 6 once now, then delete its PNGs: they show the
   welcome screens. The browser sets each terminal to the size it is shot at, and the session keeps it
   (`kuke screenshot <cell> -o json` gives `cols` and `rows`; 128 by 47 in a kukeon dev role cell). From
   here on `kuke screenshot <cell>` prints what the browser will show. The picture holds the cell's title
   row and the terminal's first 18 rows, the last one cut by the frame's edge. Every capture also leaves
   a "Cannot open external editor" line at the end of Codex's transcript; it stays below the frame.
4. **Run the demo task**, a short, harmless, offline task in a throwaway repository inside the cell. Type
   the text and press Enter as two calls, then read the screen:

   ```sh
   kuke write <cell> --raw '<text>'
   kuke write <cell> '^M'
   kuke screenshot <cell>
   ```

   - Claude: "Create a new git repository named `demo` in the current directory. In it, write
     `wordcount.sh`, which prints the number of words in the file given as its argument, and a test that
     runs it on a three-line sample file. Run the test and show the result. Don't commit, don't push and
     don't use the network."
   - Codex: "Create a new git repository named `demo` in the current directory. In it, write
     `celsius.py`, which converts a Celsius temperature given as its argument to Fahrenheit, and a unit
     test for it. Run the test and show the result. Don't commit, don't push and don't use the network."
   - When a harness asks for permission, read the whole prompt on its screen first. Approve only the file
     writes and the test run inside `demo` (`kuke write <cell> '^M'` picks **Yes**). Let each agent finish
     and wait at its prompt.
   - Never run account, status, usage or cost commands (for example `/status`, `/usage`, `/cost`,
     `/login`).

5. **Compose the frame.** A harness keeps its welcome header at the top of its transcript, and the header
   can show a plan name, a usage note or an update notice. `/clear` doesn't remove it. Scroll the
   transcript instead, until the first 18 rows hold the demo task and nothing else:
   - A transcript that fits on the screen can't scroll. Ask for one more harmless thing ("Show me both
     files.") so it grows past the screen.
   - `kuke write <cell> '^[[5~'` is Page Up. `kuke write <cell> '^[[<64;10;10M'` scrolls one row up and
     `'^[[<65;10;10M'` one row down (a mouse-wheel step).
   - Stop with the blank row above the demo prompt as row 1. With the prompt itself on row 1, both
     harnesses replace it with a pinned one-line copy.
   - `kuke screenshot <cell> | head -18` is the text of the frame. Read it against the privacy checklist
     now, and fix it by scrolling or by running the task again, before any PNG exists.

   These keys are Claude Code's (2.1) and Codex's (0.163) in their full-screen views. When a key does
   something else, `kuke screenshot` shows it: find the key in the harness's shortcuts (`?`), and fix
   this list in the same change.

6. **Capture.** Choose an output directory outside the repository, and run:

   ```sh
   KUKE_LIVE_URL=http://$gateway:5129 KUKE_LIVE_OUT=<directory> \
     KUKE_LIVE_CLAUDE_CELL=<realm/space/stack/cell> KUKE_LIVE_CODEX_CELL=<realm/space/stack/cell> \
     make docs-screenshots-live
   ```

   On the daemon's host leave `KUKE_LIVE_URL` out. Without `KUKE_LIVE_OUT` the PNGs land in
   `/tmp/kukeon-live-shots/`.

7. **Check every PNG** against the checklist below: open each one as an image, at full size. If anything
   fails, retake (scroll, or run the task again) or crop. Never blur or paint over: a retake is the only
   fix that leaves no trace.
8. **Copy** the checked PNGs to `docs/site/assets/screenshots/`. They are committed with the change, like
   the fake-data shots, and the PR carries the completed checklist.
9. **Clean up.**
   - Agents you created in step 2: delete the two cells, then the two Configs, by the names noted there,
     with `kuke delete cell <name> --realm <r> --space <s> --stack <t>` and
     `kuke delete config <name> --realm <r> [--space <s>] [--stack <t>]`.
   - Agents the operator named: delete nothing, and leave their `demo` repositories. Send each one back
     to its latest row: `kuke write <cell> '^[[1;5F'` (Ctrl+End) for Claude Code, `kuke write <cell> '^['`
     (Esc) for Codex.
   - Don't delete the `default-agent-claude` or `default-agent-codex` template Configs, any state volume
     (the harness logins live there), any Secret, identity or Source, or anything not created in step 2.
   - Run `kuke get cells` and `kuke get configs` again: the output must match step 1.
   - Remove the output directory.

The demo uses no stored Source: each agent creates a throwaway git repository inside its own cell, which
goes away when the cell is deleted. A stored Source would write a new object on the host and could show a
remote URL or a private repository name. The demo never commits or pushes, so no git author line appears.

The capture (`web/apps/local/tests/live-screenshots.spec.mjs`) mocks nothing and starts no server. It reads
`KUKE_LIVE_URL` (default `http://localhost:5129`), `KUKE_LIVE_PASSWORD` (unset, it reads the password from
the `web-ui-admin` Secret with `kuke`) and `KUKE_LIVE_OUT` (default `/tmp/kukeon-live-shots`, never a
directory inside the repository). It clips each shot exactly like `cell-terminal-shell`: the cell's title
row and its terminal. It fails when a cell variable is missing, and when a toast is on screen.

### Privacy checklist

Complete it in the PR, one tick per shot.

**Keep out of frame**

- The browser itself: the spec clips to the cell title row and terminal, so no tabs, address bar,
  bookmarks or other windows.
- The sidebar, the top bar and the Daemon connection footer: they are outside the clip.
- Toasts and notices: no "N attached" toast and no notice naming another cell.

**Read every line at 100% zoom of the 2× PNG and confirm none of these appear:**

- email addresses, account, user or display names, organisation or workspace names, plan names;
- tokens, API keys, SSH keys or fingerprints, passwords, one-time codes, login URLs;
- hostnames, IP addresses, home-directory paths of the daemon's host (for example `/home/<user>`), socket
  paths, the kukeond version string. A path inside the cell, such as `/home/user/demo`, is fine: every
  agent cell has that home;
- repository names other than `demo`, remote URLs, git author or committer lines;
- usage, quota, rate-limit, cost or billing figures, or a "limit reached" notice;
- any other cell's name, scope, output or state;
- anything in the agent's output that you wouldn't publish.

**Also check:**

- The title row names only the agent's own cell: its display name and its cell name.
- The PNG carries no metadata. Playwright writes none; the chunk listing below shows no `tEXt`, `iTXt`,
  `zTXt` or `eXIf` chunk.
- The reviewer repeats the check on the committed images.
- Cleanup in step 9 is done, and `kuke get cells` / `kuke get configs` match step 1.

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
