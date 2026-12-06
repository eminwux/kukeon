---
name: docs-screenshots
description: Regenerate the docs screenshots (docs/site/assets/screenshots/*.png) a web UI change affects, and list the doc pages that show them. Use after changing a flow under web/, before opening the PR. It rewrites only the affected fake-data shots, never runs a full set outside a kukeon dev role cell, and doesn't commit. It reports an affected live shot (cell-terminal-claude, cell-terminal-codex) as needing a manual retake, and holds the live procedure for retaking one by hand.
---

# Docs screenshots

The screenshots come from `web/apps/local/tests/screenshots.spec.mjs`: one test per PNG, titled
`[<shot>] …`, run against fake data (`web/apps/local/tests/fixtures/demo-world.mjs`) by
`make docs-screenshots SHOTS="<shot> …"`. Run the steps below from the repository root, in order.
Don't commit anything: print the result for the PR body.

Two images are not made that way. `cell-terminal-claude.png` and `cell-terminal-codex.png` are the
**live shots**: real Claude Code and Codex sessions on a real kukeond. `make docs-screenshots` never
writes them, and the steps below never regenerate them. They are retaken by hand, with the
[Live procedure](#live-procedure) at the end.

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
both live shots need a manual retake:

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

Match the same paths against the [Live shots](#live-shots) table. Report an affected live shot as "needs
a manual retake", and never add it to `SHOTS`: `make docs-screenshots` refuses a live shot's name. The
retake is done by hand, with the [Live procedure](#live-procedure), on a host with a running kukeond and
logged-in Claude and Codex harnesses. Without that host, say so in the PR and leave the committed live
shots as they are.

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

- If step 1 found no fake-data shot, there is nothing to regenerate: skip to step 6 when it found a live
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
does a live shot's name ("<name> is a live shot; retake it by hand").

## 3. List the changed and new PNGs

```bash
git status --porcelain -- docs/site/assets/screenshots
```

A changed or new PNG that isn't in `SHOTS` (after a selective run) is an error: report it with its name,
and don't keep it (`git restore -- <path>`, or `rm` for a new file). It usually means the run wasn't in
the fixed environment, or the console bundle changed under a shot the map doesn't connect to the diff.

## 4. List the pages that show each changed PNG

```bash
for png in <changed PNG file names>; do echo "== $png"; git grep -n "$png" -- README.md docs/site overrides; done
```

A PNG no page shows prints only its `==` line.

## 5. Check the references both ways

```bash
cd docs/site/assets/screenshots
for png in *.png; do git grep -q "$png" -- ../../../../README.md ../../../../docs/site ../../../../overrides || echo "not referenced: $png"; done
cd - >/dev/null
git grep -ohE 'assets/screenshots/[A-Za-z0-9._-]+\.png' -- README.md docs/site overrides | sort -u | while read -r ref; do
  [ -f "docs/site/$ref" ] || echo "missing: $ref"
done
```

## 6. Print the result for the PR body

Print, and don't commit:

- the affected shots and why (the changed paths that selected them);
- each affected live shot as "needs a manual retake", with the changed paths that selected it;
- whether the run was in the fixed environment, or that a full run is still needed there;
- each changed or new PNG with the pages that show it (step 4), and any error from step 3;
- the unreferenced PNGs and missing references (step 5).

## Live procedure

For retaking a live shot by hand. It is not part of the steps above.

**Privacy is the main risk of this step.** A live shot is a picture of a real logged-in session on
someone's host. Harness banners, status lines and agent output can show account details. Nothing reaches
the repository until it has been checked pixel by pixel.

**This part needs a host with:**

- a running kukeond;
- `kuke serve` at `http://localhost:5129` (the `kuke-serve` service, or `kuke serve` run by hand);
- Claude and Codex harnesses already logged in, with their git identities configured (Get started done).

A cloud agent or a host without them can't do it. Say so in the PR, and leave the committed live shots
as they are.

1. **Record what exists.** Run `kuke get cells` and `kuke get configs` and keep the output to yourself.
   These are the cells and Configs you must not touch.
2. **Create the agents.** In the web UI, choose **New** → **Standalone agent**, pick **Claude**, pick no
   Sources, enter the name `Demo Claude`, and create it. Do the same with **Codex** and `Demo Codex`.
   - Note each cell's `realm/space/stack/cell` and the Config the flow created. The flow copies
     `default-agent-<harness>` into a new Config.
   - Close the cell tabs the flow opened, so only the capture spec is attached when you shoot.
3. **Clear the welcome screen.** In each agent terminal, before the task, clear the harness's welcome
   screen. It can show an account name, email, organisation or plan.
   - Never run account, status, usage or cost commands (for example `/status`, `/usage`, `/cost`,
     `/login`).
4. **Run the demo task**, a short, harmless, offline task in a throwaway repository inside the cell:
   - Claude: "Create a new git repository named `demo` in the current directory. In it, write
     `wordcount.sh`, which prints the number of words in the file given as its argument, and a test that
     runs it on a three-line sample file. Run the test and show the result. Don't commit, don't push and
     don't use the network."
   - Codex: "Create a new git repository named `demo` in the current directory. In it, write
     `celsius.py`, which converts a Celsius temperature given as its argument to Fahrenheit, and a unit
     test for it. Run the test and show the result. Don't commit, don't push and don't use the network."
   - Approve only the file writes and the test run inside `demo`. Let each finish and wait at its prompt.
5. **Capture.** Run:

   ```sh
   KUKE_LIVE_CLAUDE_CELL=<realm/space/stack/cell> KUKE_LIVE_CODEX_CELL=<realm/space/stack/cell> make docs-screenshots-live
   ```

   The PNGs land in `/tmp/kukeon-live-shots/`, outside the repository.

6. **Check every PNG** against the checklist below. If anything fails, retake (clear the screen, re-run
   the task) or crop. Never blur or paint over: a retake is the only fix that leaves no trace.
7. **Copy** the checked PNGs to `docs/site/assets/screenshots/` and commit.
8. **Clean up.** Delete the two demo cells, then the two Configs the flow created, by the names noted in
   step 2:
   - in the web UI: **More actions** → **Delete**;
   - or with `kuke delete cell <name> --realm <r> --space <s> --stack <t>` and
     `kuke delete config <name> --realm <r> [--space <s>] [--stack <t>]`.
   - Don't delete the `default-agent-claude` or `default-agent-codex` template Configs, any state volume
     (the harness logins live there), any Secret, identity or Source, or anything not created in step 2.
   - Run `kuke get cells` and `kuke get configs` again: the output must match step 1.
   - Remove `/tmp/kukeon-live-shots/`.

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
- hostnames, IP addresses, host home-directory paths (for example `/home/<user>`), socket paths, the
  kukeond version string;
- repository names other than `demo`, remote URLs, git author or committer lines;
- usage, quota, rate-limit, cost or billing figures, or a "limit reached" notice;
- any other cell's name, scope, output or state;
- anything in the agent's output that you wouldn't publish.

**Also check:**

- The title row names only the demo cell (`Demo Claude` / `Demo Codex`, its scope and its cell name).
- The PNG carries no metadata. Playwright writes none; the chunk listing below shows no `tEXt`, `iTXt`,
  `zTXt` or `eXIf` chunk.
- The reviewer repeats the check on the committed images.
- Cleanup in step 8 is done, and `kuke get cells` / `kuke get configs` match step 1.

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
' /tmp/kukeon-live-shots/*.png
```

A clean PNG lists `IHDR`, `IDAT` and `IEND`, and may list `sRGB` or `pHYs`.
