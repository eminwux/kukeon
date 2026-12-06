---
name: docs-screenshots
description: Regenerate the docs screenshots (docs/site/assets/screenshots/*.png) a web UI change affects, and list the doc pages that show them. Use after changing a flow under web/, before opening the PR. It rewrites only the affected shots, never runs a full set outside a kukeon dev role cell, and doesn't commit.
---

# Docs screenshots

The screenshots come from `web/apps/local/tests/screenshots.spec.mjs`: one test per PNG, titled
`[<shot>] …`, run against fake data (`web/apps/local/tests/fixtures/demo-world.mjs`) by
`make docs-screenshots SHOTS="<shot> …"`. Run the steps below from the repository root, in order.
Don't commit anything: print the result for the PR body.

## Shot map

Each shot, the console sources and routes it shows. A source path is under
`web/packages/console/src/` unless it starts with `web/`.

| Shot                  | Route                               | Sources                                                                                                                             |
| --------------------- | ----------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| `sign-in`             | session check fails                 | `auth.tsx`                                                                                                                          |
| `get-started`         | `#/`, Get started card              | `get-started.tsx`, `onboarding.mjs`, `use-onboarding.ts`, `initialize.tsx`, `host-login.tsx`, `login-session.tsx`                   |
| `workbench`           | `#/`                                | `workbench.tsx`, `cells.mjs`, `screens.ts`, `cell-sidebar.tsx`, `cell-filter.ts`, `unread.mjs`, `use-unread.ts`, `display-name.tsx` |
| `cell-terminal-shell` | `#/workspace/…/debian-1`            | `terminal.tsx`, `terminal-palette.js`, `starting-screen.tsx`, `attach-registry.ts`, `cell-sidebar.tsx`                              |
| `cell-terminal-agent` | `#/workspace/…/<agent cell>`        | `terminal.tsx`, `terminal-palette.js`, `starting-screen.tsx`, `attach-registry.ts`, `cell-sidebar.tsx`, `display-name.tsx`          |
| `majordomo`           | cell terminal, Show majordomo panel | `majordomo.tsx`, `panel-cells.mjs`, `terminal.tsx`                                                                                  |
| `new`                 | `#/new`                             | `new.tsx`, `new-entry.mjs`, `new-steps.tsx`                                                                                         |
| `new-agent`           | `#/new/standalone`                  | `new.tsx`, `new-entry.mjs`, `new-steps.tsx`, `new-agent.tsx`                                                                        |
| `new-shell`           | `#/new/shell`                       | `new.tsx`, `new-entry.mjs`, `new-steps.tsx`                                                                                         |
| `configs`             | `#/configs`                         | `catalog.tsx`, `list-parts.tsx`, `schedule.tsx`, `schedule-format.mjs`, `bulk-ui.tsx`                                               |
| `config-document`     | `#/configs/…/<name>?document=1`     | `catalog.tsx`, `page-heading.tsx`                                                                                                   |
| `team`                | `#/teams/<name>`                    | `teams-page.tsx`, `teams.mjs`, `schedule-format.mjs`                                                                                |
| `replay`              | cell terminal, Replay               | `replay.tsx`, `recording.mjs`, `recording-source.ts`                                                                                |
| `shared-attach`       | cell terminal with the attach toast | `system-notices.mjs`, `system-notice-toasts.tsx`, `notifications.tsx`, `terminal.tsx`                                               |

These affect every shot, so they need a full run (see step 2):

- the shared styles and tokens: `style.css`, `tokens.css`, `components.css`, and anything under `web/packages/ui/`;
- the app frame every screen sits in: `main.tsx`, `sidebar-shell.tsx`, `manage-nav.tsx`, `page-heading.tsx`, `routes.ts`, and anything under `web/apps/local/src/`;
- the screenshot pipeline itself: `web/apps/local/tests/fixtures/demo-world.mjs`, `web/apps/local/tests/screenshots.spec.mjs` (unless the change touches one test only: then that test's shot).

## 1. Work out the affected shots

```bash
git fetch origin main
git diff --name-only origin/main...HEAD -- web/
```

Match every listed path against the map: a path in a shot's Sources affects that shot; a path in the
every-shot list affects all 14. A changed file under `web/` the map doesn't name (a test, a `.d.mts`
declaration, `web/packages/api-client/`) affects no shot unless it changes what a screen renders: read
the diff and decide, and say which you decided. Keep the result as a space-separated list, `SHOTS`.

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

- If step 1 found nothing, stop: no screenshot changes.
- If step 1 needs every shot and `fixed` is `no`, don't run anything. Report that a full run is needed in
  a kukeon dev role cell, and why (which every-shot path changed).
- If any file under `web/` changed, rebuild the embedded console first: the screenshots come from
  `internal/webui/dist`, which `make web-ui` builds.

```bash
make web-ui
make docs-screenshots SHOTS="<affected shots>"
```

`make docs-screenshots` without `SHOTS` runs every shot. Run it only when step 1 needs every shot and
`fixed` is `yes`. A shot name the spec doesn't have fails the target ("No tests found").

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
- whether the run was in the fixed environment, or that a full run is still needed there;
- each changed or new PNG with the pages that show it (step 4), and any error from step 3;
- the unreferenced PNGs and missing references (step 5).
