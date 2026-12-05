# Web UI audit

An audit of the kukeon web console (`kuke serve`) as it stands on `main` at
`de6a10f3`, with a proposed visual direction and a plan to implement it in at
most four pieces of work. It changes no application code.

**Decisions this audit builds on**

- **The console becomes dark only.** The light theme is removed, not restyled.
  Light-theme findings and screenshots were dropped from this audit; every
  measurement and screenshot cited below is from the dark theme. Removing the
  light theme is part of the plan ([Foundation](#1-foundation)).
- **Colours stay themeable.** Every colour is a semantic token defined in one
  place. Future themes will be added by supplying alternative values for these
  tokens; no switcher, registry or second palette is built now.
- **The UI uses the system font.** One system UI font stack, no shipped font
  files, and the unused "Inter" reference is removed. Numbers in tables,
  metrics and IDs use `font-variant-numeric: tabular-nums`.
- **Earlier UI decisions stand unless this audit names them.** The audit of
  `7ff79a57` (#1564, steps #1565–#1568) and the density pass (#1435) already
  fixed contrast, focus, the skip link, row density and the Workbench | Manage
  split (#1635). Where this audit proposes changing one of those decisions, it
  says which.

**Assumptions.** The request's context block was not filled in, so these were
taken from the repository and should be corrected if wrong:

|              | Assumed                                                                                                                                                                                                 |
| ------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| App          | The web console for kukeon: cells, their terminals, and the Configs, identities and teams behind them.                                                                                                  |
| Users        | Operators who keep the console open beside their own terminal for long stretches, mostly watching and steering agent cells.                                                                             |
| Desired feel | Dense, technical and calm.                                                                                                                                                                              |
| Constraints  | React 19, TypeScript and Vite; one hand-written stylesheet, no component library and no CSS framework; no remote fonts or CDN (the UI is embedded in the `kuke` binary); the violet brand accent stays. |

## Method and limits

- **Routes** were read from `web/packages/console/src/routes.ts` (the console
  uses a hash router).
- **The app was run locally**: `make kuke` on `origin/main`, then `kuke serve`
  against a live local daemon holding 2 realms, 12 cells, 16 Configs,
  5 Blueprints, 3 teams, 4 Secrets, 4 Volumes, 9 images and 5 connectors.
- **Screenshots** were taken with Playwright (headless Chromium) at 1440×900
  and 390×844, full page, for 67 routes plus interactive and failure states.
  They are in `/tmp/ui-audit/` and are not committed. Files are named
  `<page>-<desktop|mobile>-dark.png` and `state-<name>-<desktop|mobile>-dark.png`.
- **Every per-page finding was re-checked against the dark screenshots.**
  Findings first written from the light theme were kept, reworded or removed
  to match what the dark captures show, and four states were captured again
  in dark: the bulk bar with running cells selected, a focused row in the
  middle of a table, the delete dialog with its confirmation ticked, and the
  Secret "Replace value" form.
- **Measurements** (font sizes, control heights, hit targets, row heights,
  text contrast) were read from the rendered DOM of 25 representative pages.
  Stylesheet counts come from `web/packages/console/src/style.css`.

Limits to keep in mind when reading the findings:

- Chromium only. No Firefox or Safari, no real touch device, no screen reader.
- Nothing was created, edited or deleted. Writes were blocked in the browser
  and every terminal WebSocket was replaced with sample output, so terminal
  screenshots show sample text, and later wizard steps, Replay and the exec
  panel were not captured.
- Loading, empty and first-run states were produced by delaying or replacing
  API responses. The first-run capture replaced only the teams list, so it
  still shows cells under the Get started card; a real first run does not.
- The daemon-unavailable states come from a second server pointed at a socket
  that does not exist.
- The inventory is small. Pagination and very long lists were not stressed.
- The extension route (`#/ext/…`) was not audited: the local app ships no
  extension.
- The stylesheet asks for Inter, which the app does not ship (see
  [Typography](#typography)). The screenshots were taken with Inter installed
  on the capture host, so they show the intended face. Most operators see a
  fallback.

## Pages and routes

| Area                    | Routes                                                                                                                                       | Source                                                                                                                             |
| ----------------------- | -------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| Sign in, first run      | sign-in screen, first-run shell, Get started card                                                                                            | `auth.tsx`, `initialize.tsx`, `get-started.tsx`                                                                                    |
| Shell                   | top bar, view switch, sidebar and rail, mobile drawer, user menu, toasts                                                                     | `main.tsx`, `sidebar-shell.tsx`, `cell-sidebar.tsx`, `user-menu.tsx`, `notifications.tsx`                                          |
| Workbench               | `#/`                                                                                                                                         | `workbench.tsx`                                                                                                                    |
| Cell                    | `#/workspace/<realm>/<space>/<stack>/<cell>`, `#/resource/<scope…>` for a cell or container                                                  | `main.tsx`, `terminal.tsx`, `lifecycle.tsx`, `replay.tsx`, `exec.tsx`, `container-log.tsx`, `network.tsx`, `cgroup.tsx`            |
| Majordomo panel         | docked panel on every page                                                                                                                   | `majordomo.tsx`                                                                                                                    |
| New                     | `#/new`, `#/new/standalone`, `#/new/team`, `#/new/shell`, `#/new-cell`                                                                       | `new.tsx`, `new-agent.tsx`, `new-steps.tsx`, `new-cell.tsx`                                                                        |
| Overview                | `#/resources`                                                                                                                                | `main.tsx`                                                                                                                         |
| Scope lists             | `#/realms`, `#/spaces`, `#/stacks`, `#/cells`                                                                                                | `main.tsx`, `bulk-ui.tsx`, `scope-actions.tsx`                                                                                     |
| Catalog lists and pages | `#/blueprints`, `#/configs`, `#/volumes`, `#/secrets`, each with `/<scope…>/<name>`, `?document=1`, `?edit=1`                                | `catalog.tsx`, `document-editor.tsx`, `manifest-diff-view.tsx`, `drift-diff.tsx`                                                   |
| Create forms            | `#/new-blueprint`, `#/new-config`, `#/new-volume`, `#/new-secret`, `#/new-realm`, `#/new-space`, `#/new-stack`, `#/new-source`, `#/new-team` | `new-blueprint.tsx`, `new-config.tsx`, `new-volume.tsx`, `secret-form.tsx`, `new-scope.tsx`, `sources-page.tsx`, `team-wizard.tsx` |
| Identities              | `#/identities`, `/defaults`, `/assignments`, `/new`, `/<connector>/identity`, `/<connector>/login`, `…/rotate-identity`                      | `identities-page.tsx`, `identity-page.tsx`, `assignments-tab.tsx`, `new-identity.tsx`, `connector-ui.tsx`, `host-login.tsx`        |
| Teams                   | `#/teams`, `/<name>`, `/<name>/edit`, `/<name>/export`                                                                                       | `teams-page.tsx`, `team-wizard.tsx`, `team-plan.tsx`, `team-update.tsx`                                                            |
| Sources                 | `#/sources`, `/<name>`, `/<name>/edit`                                                                                                       | `sources-page.tsx`, `config-sources-ui.tsx`                                                                                        |
| Images                  | `#/images`, `/<realm>/<ref>`                                                                                                                 | `image-inventory.tsx`, `registry-credentials.tsx`                                                                                  |
| Daemon                  | `#/daemon`, `/health`, `/logs`, `/connectors`, `/connectors/<name>`                                                                          | `daemon.tsx`, `health.tsx`, `connectors-page.tsx`                                                                                  |
| Settings                | `#/settings`                                                                                                                                 | `settings-page.tsx`, `settings.ts`                                                                                                 |

All source paths are under `web/packages/console/src/`. Shared primitives are
in `web/packages/ui/src/`.

## Summary

The console is in better shape than most at this stage: text contrast passes
AA on every page measured, keyboard focus is visible, the skip link works,
motion respects the reduced-motion preference and the resource lists are
properly dense (33–34px rows). The problems are structural. In order of
impact:

1. **There is no component layer, so every page styles its own controls.**
   One 1,297-line stylesheet holds about 1,180 rules and 41 tokens, and the
   tokens cover colour and four font sizes only. `web/packages/ui` has state
   badges, a disclosure and icons, but no button, field, table, tabs, notice
   or dialog. The rendered result on 25 pages: buttons at 13 different heights
   (21–39px) and three font sizes, controls at four corner radii, seven font
   weights, and text at 10px and 10.8px that the stylesheet never asked for.
   On one screen a 36px **Next** with 14px text sits beside a 33px **Back**
   with 12px text (`new-shell-desktop-dark.png`).
2. **Most screens do not show what the main action is.** The only
   accent-coloured control in the shell, **New**, is an outline. **New
   identity**, **Create Secret** and every list's **New \<kind\>** are drawn as
   secondary buttons, so **Create Secret** and **Cancel** look identical
   (`new-secret-desktop-dark.png`). The cell toolbar has ten controls of equal weight, eight of them icon-only, and a stopped cell offers **Start** twice. The
   bulk bar puts four red buttons side by side (`state-bulk-select-ready-desktop-dark.png`).
3. **Loading, empty and failure states say little and offer no way forward.**
   A loading list shows "0 results" twice and a disabled pagination bar
   around an empty table (`state-loading-configs-desktop-dark.png`). An empty Volumes list has no create action (`state-empty-volumes-desktop-dark.png`). When the daemon is down,
   pages say "Refresh to retry" without a button, and the actual error wraps
   inside the 264px sidebar footer
   (`state-daemon-down-workbench-desktop-dark.png`).
4. **The Workbench, the screen operators look at most, wastes its space.**
   With five active cells it is about 2,500px tall at 1440px wide, because each
   group lays out its own grid and most groups hold one tile: the page is one
   357px column with two thirds of the width empty
   (`workbench-desktop-dark.png`). Sidebar rows are three lines tall because `default / default / default` wraps under every cell name. The
   terminal is navy while the rest of the UI is neutral grey.
5. **Several pages do not work at 390px.** The Identities list, the identity
   page, the team page, Daemon health and the connector catalog keep desktop
   tables that scroll sideways inside the page, hiding their status and action
   columns (`identities-mobile-dark.png`). The cell toolbar wraps to three
   rows above the terminal (`cell-running-mobile-dark.png`).

The dark-only decision removes a sixth problem outright: the stylesheet
declares every colour three times (light, forced dark, and dark by system
preference), terminal components each subscribe to the system colour scheme,
and the tests and docs cover both themes. All of that goes.

## Cross-cutting issues

### Theme

The theme setting has three values (**System**, **Light**, **Dark**) and
reaches into most of the console:

- `style.css:1-3` declares the full colour token set three times: `:root`
  (light), `:root[data-theme="dark"]`, and
  `@media (prefers-color-scheme: dark) { :root:not([data-theme="light"]) }`.
- `settings.ts:14-16,72-74,159` defines the `Theme` type, the `kukeon-theme`
  storage key and the Appearance group; `settings-page.tsx:49-53` renders its
  radio group; `main.tsx:990` writes `data-theme` on the document element.
- `terminal.tsx:49-53` picks the terminal palette by theme, and
  `terminal.tsx:289-291`, `replay.tsx:140-146` and `container-log.tsx:119-125`
  each listen for `prefers-color-scheme` changes. The `theme` prop is threaded
  through `main.tsx`, `majordomo.tsx`, `exec.tsx`, `new.tsx`, `replay.tsx`,
  `container-log.tsx` and `starting-screen.tsx`.
- `terminal-palette.js` holds `lightAnsi` and `lightTerminalBackground`
  (added by #1566) next to the dark palette.
- `tests/tokens-contrast.test.mjs`, `tests/terminal-palette.test.mjs` and
  `web/apps/local/tests/browser.spec.mjs` test both themes.
- `docs/web-server.md` ("Layout and appearance") and `docs/web-ui-design.md`
  ("Data and appearance") document the three-way setting.
- `web/apps/local/index.html:6` sets `theme-color` to `#162d29`, a dark green
  that matches no token in either theme.

**Change.** Delete the light theme and the switch (the full list is in
[Foundation](#1-foundation)). One `:root` block, `color-scheme: dark`, and a
`<meta name="color-scheme" content="dark">` so the browser paints a dark
canvas before the stylesheet loads and there is no light flash.

### Colour

What works: the dark palette is neutral and quiet, text is off-white on dark
grey rather than white on black, and the five state colours (ok, stopped,
warning, error, pending) are used consistently on badges.

What does not:

- **Token names describe the place, not the role.** `--canvas`, `--sidebar`,
  `--panel`, `--code`, `--terminal-bg`, `--line` and `--hover` are
  `style.css:2`. `--code` is the fill of inputs, table headers, notices and
  how-to boxes as well as code. A future theme cannot reason about these.
- **Surfaces are too close to tell apart.** Panel on canvas is 1.09:1,
  sidebar on canvas 1.05:1, input fill on panel 1.05:1. The 1px `--line`
  border that is supposed to separate them is 1.24:1 on a panel and 1.35:1 on
  the canvas.
- **Form controls fail WCAG 1.4.11 (non-text contrast, 3:1).** An input is a
  1.05:1 fill inside a 1.24:1 border (`style.css:158`), a select the same
  (`style.css:77`). Nothing else marks where the field is.
- **Reading copy is under the 7:1 comfort target.** `.description` is used
  277 times and carries most explanatory text. It is `--muted` (`#9a9eaf`):
  6.3:1 on a panel, 6.85:1 on the canvas, 4.76:1 on a selected row. That
  passes AA but long paragraphs in it are tiring (`identities-desktop-dark.png` opens with three full-width lines of it).
- **The terminal is a different colour family.** `--terminal-bg` is `#0d1421`
  (navy); every other surface is neutral (`#141519`, `#1c1d24`). The largest
  thing on the most-used screen looks pasted in (`cell-running-desktop-dark.png`).
- **Colours live outside the tokens.** `terminal-palette.js` holds 34 hex
  values and `terminal.tsx:49,53` six more (terminal foreground, cursor and
  selection). `style.css` uses literal shadow colours (`#0002`, `#0003`,
  `#0004`, `#0006`) and a literal scrim (`style.css:5`).
- **Three different things share the badge look.** `.badge` (106 uses) draws
  state ("Ready"), labels on a resource ("kukeon.io/role: pm"), and notes on
  where data came from ("Daemon observation", "Read by kukeond", "Lineage",
  "From spec.sources"). On the cell page the note in a panel heading looks
  like a state (`cell-resource-desktop-dark.png`).
- **Danger is overused.** Stop, Kill, Delete and Purge are four red outlines
  in the bulk bar, and a row's actions hold three red icons, two of them
  bin-shaped (`state-row-actions-tooltip-desktop-dark.png`).

A note on the terminal's ANSI colours: `darkAnsi` is the palette restored by
#1401 and `terminal-palette.js` says it must stay unchanged. This audit keeps
the 16 values. Two facts for whoever revisits that decision: ANSI blue
(`#0000ee`) is 1.96:1 on the terminal background, and ANSI red (`#cd0000`) is
3.16:1.

### Typography

- **The UI face is not shipped.** `style.css:1` asks for
  `Inter, ui-sans-serif, system-ui, sans-serif`. There is no `@font-face` and
  no font file in `web/`, so Inter is used only where the operator happens to
  have it installed. Everyone else gets the system face with Inter's settings
  applied to it: negative tracking (`-.02em` on `h1`, `-.03em` on the brand
  and numbers) and weights 550 and 650. A face without those weights rounds
  them up, so on a host with only regular and bold (DejaVu Sans, Liberation
  Sans) every 550 label renders bold.
- **Seven weights are in use** (rendered counts on 25 pages: 400 ×2,338,
  550 ×618, 600 ×270, 650 ×50, 700 ×45, 800 ×20, 500 ×14).
- **Sixteen font sizes are declared, fifteen render.** The tokens from #1567
  (`--font-xs` 11px, `--font-sm` 12px, `--font-md` 13px, `--font-lg` 15px,
  `style.css:9`) cover most rules, but literals remain: 14px (`body`,
  `style.css:11`), 18px (brand), 19px (empty state, dialog and sign-in
  headings), 20px (`h1`), 24px and 26px (numbers), 32px (empty-state glyph).
- **Text renders below the 12px floor set by #1567.** `<small>` is never
  styled, so it takes the browser's `font-size: smaller`: 10px and 10.8px on
  sidebar counts, the grid heading count and cgroup and network notes
  (`cell-sidebar.tsx`, `workbench.tsx`, `cgroup.tsx`, `network.tsx`).
  `code, .mono-id { font-size: .92em }` (`style.css:20`) makes every
  identifier inside 12px text 11.04px: resource names in the team table,
  scope paths on the Overview, method names in every identity table.
- **The real base size is 12px, not the 14px on `body`.** Of the text nodes
  measured, 2,148 render at 12px, 649 at 13px and 70 at 14px. Buttons inherit
  14px from `body` unless a variant overrides it, which is why 12px, 13px and
  14px button labels appear on the same page.
- **Three monospace stacks.** `var(--mono)` is used 17 times; two other
  literal stacks appear five times (one on `pre`, with its own
  `line-height: 1.8`, `style.css:103`).
- **Three label styles for the same job.** Uppercase tracked 11px (table
  headers `style.css:164`, dialog facts `style.css:334`, menu and settings
  headings `style.css:322,959,984`), muted sentence case (`.details-grid dt`,
  `style.css:196`), and label-above-value on the identity page.
- **Lines run too long.** Descriptions span the full 1,096px content column,
  170–190 characters a line (`identities-desktop-dark.png`,
  `daemon-connectors-desktop-dark.png`).
- **One broken leading.** "What this check covers" on the Daemon status page
  renders at roughly 2.7 line-height (`daemon-desktop-dark.png`, `daemon.tsx`).

### Spacing and shape

There are no spacing, radius, shadow or layer tokens. Counted in `style.css`:

| Property        | Distinct values | Notes                                                                              |
| --------------- | --------------- | ---------------------------------------------------------------------------------- |
| `padding`       | 86              | 189 declarations                                                                   |
| `gap`           | 36              | 219 declarations                                                                   |
| spacing lengths | 27              | every pixel value from 1 to 12, then 14, 16, 18, 20, 22–26, 28, 32, 36, 40, 50, 90 |
| `border-radius` | 11              | 6px ×27, 7px ×19, 8px ×12, 9px ×5, 5px ×5, then 12, 10, 4, 1, 0 and 50%            |
| `box-shadow`    | 15              | nine of them are one-off elevation shadows                                         |
| `z-index`       | 11              | 2, 4, 5, 6, 8, 9, 10, 20, 30, 40, 100                                              |
| `line-height`   | 9               |                                                                                    |

Because nothing snaps to a scale, neighbours do not line up: a notice touches
the row under it on Daemon health, a select sits directly on an input in the
team wizard, and disclosure headings are 22, 32, 38, 44 and 74px tall
depending on the page.

### Buttons and inputs

- **Eight button classes plus the bare element**: `.primary-action`
  (`style.css:16`), `.danger-action` (`:325`), `.subtle-button` (`:525`,
  43 uses), `.text-button` (`:731`), `.text-link` (`:150`), `.header-action`
  (`:85`), `.document-action` (`:186`), `.icon-button` (`:87`) and `button`
  itself. #1435 asked for three variants (primary, secondary, danger). The
  three exist but as classes each page combines differently.
- **Rendered button heights**: 21, 23, 24, 25, 26, 27, 28, 29, 31, 32, 33, 36
  and 39px on desktop, plus 44 and 48px on mobile.
- **Fields**: inputs are 30, 32 or 37px tall with a 6px radius; selects 32,
  33 or 38px with a 5px or 6px radius. Selects in a toolbar use the panel
  fill, inputs beside them use the code fill
  (`identities-desktop-dark.png`: the Connector select and the Search input).
- **Native checkboxes and radios are unstyled** outside the bulk column:
  13×13px, in the browser's pale blue when checked rather than the accent
  (`new-standalone-desktop-dark.png`, `blueprint-desktop-dark.png`).
  `accent-color` is set on three selectors only (`style.css:285,338,471`).
- **Labels are inconsistent.** Title case and sentence case mix on the same
  page: "New Cell", "Preview Cell", "Create Cell from this Config", "Create
  Secret", "Open Config" against "New identity", "View document", "Set
  default". `docs/web-ui-design.md` asks for sentence case on **New \<kind\>**
  buttons. Several labels carry a trailing arrow ("Create Cell from this
  Config →", "View all →").
- **Form width is unbounded.** Inputs stretch to the full 1,060px of the
  panel for a name or a ref (`blueprint-desktop-dark.png`, the Ref field;
  `new-cell-from-config-desktop-dark.png`).

### Tables

Lists are the strongest part of the console and should be the model for the
rest. What still needs work:

- **The stacking behaviour is opt-in.** `table.stackable` (`style.css:452`)
  turns rows into blocks at 640px. Scope and catalog lists have it. The
  Identities list, identity "Used by", the team page's Connectors table, the Daemon health history, the connector catalog and the Claude table on Defaults do not, and scroll sideways inside `.table-scroll` at 390px.
- **Tables are drawn three ways**: edge to edge inside a panel (Cells,
  Configs), inset inside a padded panel (Identities, Defaults, Config
  sources), and as a definition list styled to look like rows (Source "Used
  by", `source-desktop-dark.png`).
- **Row heights drift where content wraps.** Identities rows are 34–65px,
  team rows 33–57px, connector rows 95–137px, because badges, scope paths and
  "9 Configs · 1 team · 1 default" wrap inside narrow columns. A badge that
  wraps is cut in two with open borders ("Not created yet",
  `identities-desktop-dark.png`).
- **Counts are repeated.** A list shows the count beside the title, "12
  results" beside the search, and "1–12 of 12" in a pagination bar that is
  always present, even for one page.
- **Row actions differ by page.** Scope and catalog lists reveal icon actions
  on hover and focus (#1494). Identities and Defaults show text buttons on
  every row ("Log in", "Log in again", "Change"). Teams has no selection
  column or bulk actions.
- **Dates come in two formats**: ISO strings on Images
  (`2026-12-03T22:01:46.331Z`) and locale strings elsewhere
  (`12/5/2026, 6:15:08 PM`).

### Navigation

- **Four tab looks.** The view switch (a pill, `main.tsx`), page tabs (an
  underline, `.daemon-tabs`, `style.css:600`), the From Config | Manual switch
  on New Cell (a segmented control), and wizard steps (plain muted text, the current one an underlined accent link, `.wizard-steps`, `style.css:880`). Nothing shows which steps are done (`new-shell-desktop-dark.png`).
- **The page title follows the tab.** Under Identities the `h1` reads
  "Identities", "Assignments" or "Defaults"; under Daemon it reads "Daemon",
  "Health", "Daemon logs" or "Connectors". On the Defaults tab the word
  appears three times in 100px: title, tab and panel heading
  (`identities-defaults-desktop-dark.png`).
- **The top bar gives no names.** Three 32px icon buttons (Majordomo, refresh,
  user) have tooltips only. At 390px the breadcrumb disappears and the view
  switch becomes two icons.
- **The scope is repeated until it becomes noise.** `default / default /
default` appears in the breadcrumb, beside the title, and under every cell
  in the sidebar, where it wraps raggedly next to the state badge. With the
  Majordomo panel docked, a sidebar row breaks a cell name mid-word
  (`state-majordomo-panel-with-terminal-desktop-dark.png`).
- **A footer line on every page except the cell terminal** reads "Daemon inventory · Last refreshed
  6:17:51 PM · Refreshes every 10 s." (`main.tsx`). The sidebar already shows
  the connection.

### Feedback states

- **Loading** is a line of text ("Loading configs…") above an empty table
  that shows "0 results" twice and a disabled pagination bar
  (`state-loading-configs-desktop-dark.png`). The zero is false while loading.
  The Workbench shows "Reading terminal screen…" in every tile
  (`state-loading-workbench-desktop-dark.png`).
- **Empty** is a 240px block with a 19px heading ("No volumes found") under a
  full table header, a "0" beside the title and two more zero counters. Volumes offers no action (`state-empty-volumes-desktop-dark.png`); Sources is the exception, with an **Initialize** button (`state-empty-sources-desktop-dark.png`). No-results after a search looks the
  same and has no "clear search" (`state-no-results-desktop-dark.png`).
- **Failure** is split across the screen. With the daemon down, a list says
  "Resources could not be fully loaded / Refresh to retrieve the latest
  resource state", the Workbench says "Cells unavailable. Refresh to retry."
  in amber text, the cause (the dial error with a long socket path) is in a
  red box in the sidebar footer, and a red warning icon appears in the top
  bar (`state-daemon-down-cells-desktop-dark.png`,
  `state-daemon-down-workbench-desktop-dark.png`). None of them has a retry
  button.
- **Sign-in while the session is checked** shows the whole form, editable,
  with "Checking session…" under it (`state-session-check-a-desktop-dark.png`,
  `auth.tsx`).
- **Notices come in four looks**: a red box (`.error`, `style.css:109`),
  amber text (`.stale`, `:113`), a bordered box slightly darker than the panel for explanations on Config and Sources pages, and an amber-tinted box on Daemon health. Two identical
  "GitHub access is off" boxes stack on Daemon health
  (`daemon-health-desktop-dark.png`).
- **Confirmation dialogs** use a third label style (uppercase facts), title case ("Confirm Delete") and a red outline for the destructive button, so the confirm and cancel buttons carry the same weight (`state-delete-dialog-enabled-desktop-dark.png`, `lifecycle.tsx`, `scope-actions.tsx`).

### Accessibility

Measured on 25 pages in the dark theme:

- **Text contrast: no failures.** No visible text is below 4.5:1. This is
  enforced by `tests/tokens-contrast.test.mjs` and should stay enforced.
- **Non-text contrast fails for form fields** (1.24:1 border, 1.05:1 fill; see
  [Colour](#colour)). The same applies to unchecked checkboxes and to the
  outline of secondary buttons.
- **Hit targets below the console's own `--target-min` of 24px**: bulk
  checkboxes are 16×16 (`style.css:471`), other checkboxes and radios 13×13,
  `.text-button` is 21–23px tall, and block links such as "← Back to configs"
  are 15px tall.
- **Focus is visible everywhere** (`--focus-ring`, `style.css:9`), but the
  ring on a table row's name link is as tall as the row and covers the separators above and below (`state-focus-row-middle-desktop-dark.png`).
- **Icon-only controls depend on tooltips.** The cell toolbar (eight icon-only controls) and the top bar (three) have accessible names but no visible ones; on touch
  there is no hover to reveal them.
- **Keyboard**: the skip link is first in tab order
  (`state-focus-skiplink-desktop-dark.png`) and dialogs close on Escape. Row
  actions appear on focus (#1494). Not tested with a screen reader.
- **Zoom and narrow widths**: no page scrolls sideways at 390px, but five
  pages contain tables that do (see [Tables](#tables)).

## Proposed visual direction

**The terminal is the picture; the console is its frame.**

Operators come here to watch cells work. The terminal, its thumbnails, logs
and documents are the content, and they are already monospace on a dark
ground. The console around them should recede: neutral dark greys, hairline
rules instead of boxed cards, one accent, and colour reserved for state.
Dense enough to read twelve cells at a glance, calm enough to leave open all
day.

Five rules carry the direction:

1. **One well.** Everything a machine wrote (terminal, tile thumbnail, log,
   document, diff, code, command) sits on the same darkest surface. It is the
   only inset surface in the UI, so the eye finds output without reading
   labels. The well is neutral, not navy.
2. **Rules, not cards.** Page sections are separated by a heading and a
   hairline on the page background. Borders and fills are kept for things you
   can act on (controls, tiles, rows under the pointer) and for things that
   float (menus, dialogs, toasts). Floating surfaces are the only ones with a
   shadow.
3. **Monospace means "you can type this".** Names, scope paths, refs, digests,
   paths, commands and versions are monospace, at the same size as the text
   around them. Labels, headings, counts and prose never are. This keeps #1435's
   rule and removes the shrink to 11px.
4. **One accent, one main action.** Violet marks where you are (current nav
   item, current tab, focused field) and the single filled button a screen may
   have. Everything else is neutral. Red appears on a destructive button only
   at the point of confirmation.
5. **State is the only other colour.** Green, grey, amber, red and blue mean
   Ready, Stopped, warning, error and pending, on badges and dots, and nowhere
   decorative.

The dark palette is tuned for long sessions: no pure black and no pure white,
body text at 7:1 or better, and a ceiling of about 14:1 so text does not glare.

### Draft tokens

All tokens live in one `:root` block in one file. Components use tokens only.
Future themes will be added by supplying alternative values for these tokens.

**Colour roles** (contrast is against `--color-bg` unless stated):

| Token                                              | Value                               | Role                                                        | Contrast                                            |
| -------------------------------------------------- | ----------------------------------- | ----------------------------------------------------------- | --------------------------------------------------- |
| `--color-bg`                                       | `#15161b`                           | page background                                             |                                                     |
| `--color-bg-well`                                  | `#0f1014`                           | machine output: terminal, thumbnails, logs, documents, code |                                                     |
| `--color-surface`                                  | `#1c1d24`                           | sidebar, top bar, table header, tiles, fields               |                                                     |
| `--color-surface-raised`                           | `#25262f`                           | menus, dialogs, toasts, popovers                            |                                                     |
| `--color-fill-hover`                               | `#272932`                           | row or item under the pointer                               |                                                     |
| `--color-fill-selected`                            | `#32304a`                           | current nav item, selected row                              |                                                     |
| `--color-border`                                   | `#2e303b`                           | hairlines between sections and rows (decorative)            | 1.4:1                                               |
| `--color-border-strong`                            | `#787c90`                           | field, checkbox and secondary-button outlines               | 4.4:1; 3.6:1 on raised                              |
| `--color-text`                                     | `#dfe1e8`                           | body text, headings                                         | 13.8:1; 12.9:1 on surface; 11.5:1 on raised         |
| `--color-text-muted`                               | `#a9adbc`                           | descriptions and secondary copy                             | 8.1:1; 7.5:1 on surface                             |
| `--color-text-subtle`                              | `#8d91a3`                           | short meta only: counts, timestamps, placeholders           | 5.8:1; 4.8:1 on raised; not used on a selected fill |
| `--color-accent`                                   | `#b1a6ff`                           | links, current item, focus ring, primary button fill        | 8.4:1                                               |
| `--color-text-on-accent`                           | `#15161b`                           | text on a primary button                                    | 8.4:1 on accent                                     |
| `--color-success`, `-bg`, `-border`                | `#8ed8af`, `#21362c`, `#375b48`     | Ready, logged in, cloned                                    | as today                                            |
| `--color-neutral`, `-bg`, `-border`                | `#a9aebb`, `#262832`, `#3a3d4a`     | Stopped, empty                                              | as today                                            |
| `--color-warning`, `-bg`, `-border`                | `#ebc479`, `#372f20`, `#615035`     | drift, out of date                                          | as today                                            |
| `--color-danger`, `-bg`, `-border`                 | `#f4a6a4`, `#3b2629`, `#694046`     | errors, destructive confirm                                 | as today                                            |
| `--color-info`, `-bg`, `-border`                   | `#a5c0f5`, `#222c40`, `#3a4c70`     | pending, in progress                                        | as today                                            |
| `--color-scrim`                                    | `#080b12a8`                         | behind dialogs and the mobile drawer                        |                                                     |
| `--color-shadow`                                   | `#00000080`                         | the one shadow colour                                       |                                                     |
| `--color-terminal-fg`, `-cursor`, `-selection`     | `#dfe1e8`, `#dfe1e8`, `#4d4d4d`     | xterm foreground, cursor, selection                         |                                                     |
| `--color-ansi-black` … `--color-ansi-bright-white` | the 16 `darkAnsi` values, unchanged | xterm palette, read from the tokens at start                |                                                     |

The brand violet `#5b51bc` stays in the logo and favicon. The state colour
values are today's dark values under role names.

**Type**

| Token                                                    | Value                                                                                                         | Use                                               |
| -------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------- | ------------------------------------------------- |
| `--font-sans`                                            | `system-ui, -apple-system, "Segoe UI", Roboto, "Noto Sans", "Liberation Sans", sans-serif`                    | everything that is not typed                      |
| `--font-mono`                                            | `ui-monospace, "SF Mono", "Cascadia Mono", Menlo, Consolas, "DejaVu Sans Mono", "Liberation Mono", monospace` | identifiers and the well                          |
| `--text-sm`                                              | 12px / 1.4                                                                                                    | table headers, badges, meta, hints                |
| `--text-md`                                              | 13px / 1.5                                                                                                    | body, table cells, every button and field         |
| `--text-lg`                                              | 15px / 1.35                                                                                                   | section headings                                  |
| `--text-xl`                                              | 20px / 1.3                                                                                                    | page title, the one large number on a status tile |
| `--weight-regular`, `--weight-medium`, `--weight-strong` | 400, 500, 600                                                                                                 | three weights; 550, 650, 700 and 800 go           |

**Decided: the system UI font.** The console uses the `--font-sans` stack
above and ships no font files. The "Inter" name is removed from `style.css`,
and the negative tracking and the 550 and 650 weights that were tuned for it
go with it. The console sits beside the operator's own terminal and should
look like part of the same machine, it costs no bytes in the binary, and every
weight used exists in every system face.

**Numbers are tabular.** `font-variant-numeric: tabular-nums` applies wherever
numbers appear in tables, metrics or IDs: every `DataTable` cell and header
count, metric tiles and summary numbers, counts beside headings and in the
sidebar, pagination, timestamps, versions, digests and other identifiers.
Today it is set rule by rule on 14 selectors (`table` among them,
`style.css:163`), and numbers such as the Daemon status tiles
(`.status-card strong`, `style.css:231`) do not have it. It becomes one
utility that `DataTable`, `FactList`, `Tile`, `Badge` counts and `ScopePath`
apply, not a per-page rule.

Other type rules: nothing below 12px; `small`, `code` and `.mono-id` inherit
the size around them; table headers become sentence case at `--text-sm` in
`--color-text-muted` (this replaces the uppercase 11px eyebrow that #1567
kept); prose is capped at 72 characters a line.

**Spacing, size and shape**

| Token                                                                              | Value                                                                                                            |
| ---------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| `--space-1` … `--space-8`                                                          | 2, 4, 8, 12, 16, 24, 32, 48px                                                                                    |
| `--control-sm`, `--control-md`, `--control-lg`                                     | 24px (row actions, inline buttons), 28px (toolbar buttons, filters), 32px (form fields, page actions)            |
| `--target-min`                                                                     | 24px, and 40px for `pointer: coarse`                                                                             |
| `--row-height`                                                                     | 32px                                                                                                             |
| `--content-max`, `--form-max`, `--prose-max`                                       | 1200px, 640px, 72ch                                                                                              |
| `--radius-sm`, `--radius-md`, `--radius-lg`, `--radius-full`                       | 4px (badges, checkboxes), 6px (controls, tiles, the well), 10px (dialogs, menus), 999px (dots, switch, avatar)   |
| `--shadow-raised`, `--shadow-overlay`                                              | `0 8px 24px var(--color-shadow)` (menus, toasts), `0 16px 48px var(--color-shadow)` (dialogs, expanded terminal) |
| `--z-sticky`, `--z-sidebar`, `--z-panel`, `--z-overlay`, `--z-dialog`, `--z-toast` | 10, 20, 30, 40, 50, 60                                                                                           |
| `--motion-fast`                                                                    | 120ms, set to 0 under `prefers-reduced-motion` in one rule                                                       |
| `--focus-ring`                                                                     | `0 0 0 2px var(--color-bg), 0 0 0 4px var(--color-accent)`                                                       |

### Shared components

To create in `web/packages/ui` (today it has `status.tsx`, `disclosure.tsx`,
`icons.tsx` and `focus.ts`, 223 lines in all):

| Component                                                             | Replaces                                                                                     | Notes                                                                                                                                       |
| --------------------------------------------------------------------- | -------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| `Button`                                                              | the eight button classes                                                                     | variants primary, secondary and danger (as #1435), sizes sm, md and lg, an icon-only form that requires a label and shows it as a tooltip   |
| `Field`, `Input`, `Select`, `Textarea`, `Checkbox`, `Radio`, `Switch` | `.schema-field`, `.creation-form label`, native checkboxes and radios, the Settings switch   | one label, hint, error and required style; one height; accent-coloured checks                                                               |
| `Tabs`, `Segmented`, `Stepper`                                        | `.daemon-tabs`, the identities tabs, the view switch, From Config \| Manual, `.wizard-steps` | page tabs are underlined links; the view switch and in-page modes share the segmented look; wizard steps show done, current and to do       |
| `DataTable`                                                           | per-page `table` markup                                                                      | sentence-case header, 32px rows, monospace and numeric cells, selection column, row-action slot, stacks below 640px by default              |
| `PageHeader`                                                          | `h1`, scope text, back link and action rows on each page                                     | title, `ScopePath`, back link, at most one primary action                                                                                   |
| `Section`                                                             | `.panel`, `.panel-heading`, `.panel-body`                                                    | heading, optional source note as plain muted text, hairline, body                                                                           |
| `FactList`                                                            | `.details-grid`, dialog facts, identity facts                                                | one label style, label column sized to content                                                                                              |
| `Notice`                                                              | `.error`, `.stale`, the inset and amber boxes                                                | info, warning and danger tones, optional action                                                                                             |
| `CollectionState`                                                     | `.empty-state`, loading text, failure text                                                   | loading (skeleton rows, no counters), empty (what this is and a create action), no results (clear search), failed (cause and **Try again**) |
| `Badge` and `Tag`                                                     | `.badge`                                                                                     | `Badge` is state only and never wraps; `Tag` is a label on a resource                                                                       |
| `Dialog`, `Menu`, `Toolbar`, `Toast`                                  | `.cell-action-dialog`, `.cell-advanced-menu`, the cell tool row, `.toast`                    | raised surface, one shadow, grouped toolbar with separators                                                                                 |
| `Well`                                                                | `pre`, `.cell-tile-screen`, log and document views                                           | the one inset surface, one monospace stack and line height                                                                                  |
| `Tile`                                                                | `.cell-tile`                                                                                 | fixed header layout, `Well` thumbnail                                                                                                       |
| `Pagination`                                                          | `.pagination`, `.result-count`                                                               | one count; hidden when there is one page                                                                                                    |

To fix in place: `ScopePath` (one line, never wraps, truncates from the left
with the full path as its title), `Disclosure` (one summary size), `icons`
(distinct glyphs for kill, delete and purge), `StateBadge` (no wrapping).

`web/apps/local/tests/browser.spec.mjs` holds about 770 selectors that use
class names. Each piece of work either keeps the class a test relies on or
updates the test in the same change.

## Per-page findings

Severity: **high** blocks or misleads; **med** slows or confuses; **low** is
polish. Paths are under `web/packages/console/src/`.

### Shell: top bar, sidebar, drawer

Screenshots: every page; `state-sidebar-rail-desktop-dark.png`,
`state-drawer-workbench-mobile-dark.png`, `state-user-menu-desktop-dark.png`.

| Problem                                                                                                                                                                                                                               | Change                                                                                                                           | Files                                   | Severity |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------- | -------- |
| **New** is the shell's main action and is an outline. List **New \<kind\>** buttons and most create forms are neutral outlines too, while **Create Cell**, a wizard's **Next** and the empty Sources list's **Initialize** are filled | **New** becomes the shell's primary `Button`; a page's own main action is primary on that page, on every page                    | `main.tsx`                              | high     |
| Sidebar cell rows are three lines, four when a terminal is attached: the scope wraps onto two lines under each name beside the badge                                                                                                  | One line per cell: name, state dot, unread dot. Show the scope once per group, or on a row only when it differs from the group's | `cell-sidebar.tsx`, `style.css:362-370` | high     |
| The same information three times per group: rollup dot, count and each row's badge. The rollup dot is green on a group where two of three cells are Stopped                                                                           | Keep the count and the rollup dot on the group, a dot on the row                                                                 | `cell-sidebar.tsx`                      | med      |
| Connection footer wraps the socket path and stacks two versions in monospace; with the daemon down it holds the whole error                                                                                                           | One line ("Connected") with details behind the info button; failures move to a page-level `Notice`                               | `sidebar-shell.tsx`, `style.css:63-76`  | med      |
| Top-bar icon buttons have no visible names; the breadcrumb repeats the scope already shown beside the title                                                                                                                           | Keep icons, add labels at 1440px for Majordomo; drop the scope from the breadcrumb on pages whose header shows it                | `main.tsx`                              | low      |
| "Daemon inventory · Last refreshed … · Refreshes every 10 s." under every page except the cell terminal                                                                                                                               | Remove; show staleness only when a refresh fails                                                                                 | `main.tsx`                              | low      |

### Workbench

Screenshots: `workbench-desktop-dark.png` (about 2,500px tall, one column),
`workbench-mobile-dark.png`, `state-loading-workbench-desktop-dark.png`,
`state-first-run-desktop-dark.png`.

| Problem                                                                                                                                           | Change                                                                                                                                                                                | Files                                | Severity |
| ------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------ | -------- |
| Each group has its own grid (`style.css:918-921`), so five groups of one cell make five rows of one 357px tile                                    | One grid for the page; a group heading spans the row only when a group has more than one tile, otherwise the group name sits in the tile header. Target: 12 tiles visible at 1440×900 | `workbench.tsx`, `style.css:918-932` | high     |
| Thumbnails are navy like the terminal and hold a few lines of terminal text clipped at the right edge, or the sentence "Reading terminal screen…" | Thumbnails use `Well` (neutral); a tile without a screen shows its state, not a sentence                                                                                              | `workbench.tsx`                      | med      |
| Tile headers differ: the badge is beside the name on most tiles and on its own line on one; "Unread" is a lone badge under the thumbnail          | Fixed header: name, state dot, unread dot on one line; scope under it in muted monospace, one line                                                                                    | `workbench.tsx`, `style.css:923-932` | med      |
| Get started stays above the grid on a working host and reads "2 of 3 done" over five rows (the count is of required steps, as #1921 specifies)    | Say "2 of 3 required"; once required steps are done, collapse the card to its one-line strip                                                                                          | `get-started.tsx`                    | low      |

### Cell: terminal and details

Screenshots: `cell-running-desktop-dark.png`, `cell-stopped-desktop-dark.png`,
`cell-running-mobile-dark.png`, `state-advanced-actions-desktop-dark.png`,
`cell-resource-desktop-dark.png`, `container-desktop-dark.png`.

| Problem                                                                                                                                                                                                        | Change                                                                                                                                                                                              | Files                                                | Severity |
| -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------- | -------- |
| Ten toolbar controls of equal weight, eight of them icon-only; terminal tools and lifecycle actions are not separated (**Ask majordomo** sits between them); Stop is a red-outlined icon beside a grey Restart | `Toolbar` with two groups and a separator: session (container, detach, replay, exec, side panel, expand) and lifecycle (Start or Stop, Restart, more). Stop is neutral; red is for the confirm step | `terminal.tsx`, `lifecycle.tsx`, `style.css:382-386` | high     |
| A stopped cell has a filled icon-only Start in the toolbar and a second **Start** in the notice under it                                                                                                       | One Start, labelled, in the notice                                                                                                                                                                  | `terminal.tsx`                                       | med      |
| The terminal is navy (`#0d1421`) on a neutral UI                                                                                                                                                               | Terminal background becomes `--color-bg-well`; ANSI values unchanged                                                                                                                                | `terminal-palette.js`, `terminal.tsx:49-53`          | med      |
| At 390px the toolbar wraps to three rows and the terminal is about 40 columns                                                                                                                                  | One row: container, Start or Stop, and a "more" menu holding the rest                                                                                                                               | `terminal.tsx`, `style.css`                          | high     |
| Runtime status is three 128px cards on the cell page and two on the container page, each holding one badge or number                                                                                           | One `FactList` row: State, Restarts, Started                                                                                                                                                        | `main.tsx`, `style.css:228-231`                      | med      |
| Panel headings and reference rows carry grey bordered notes that have the shape of a state badge ("Daemon observation", "Cell observations", "Read by kukeond", "Available")                                   | Source notes become plain muted text in the `Section` heading; "Available" becomes a `Badge` with a state tone                                                                                      | `main.tsx`, `network.tsx`, `cgroup.tsx`              | med      |
| Labels render as bordered chips identical to those grey notes and the same shape as state badges                                                                                                               | `Tag`                                                                                                                                                                                               | `main.tsx`, `catalog.tsx`                            | low      |

### Majordomo panel

Screenshots: `state-majordomo-panel-desktop-dark.png`,
`state-majordomo-panel-with-terminal-desktop-dark.png`,
`state-majordomo-panel-mobile-dark.png`.

| Problem                                                                                              | Change                                                                                                  | Files                                            | Severity |
| ---------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------- | ------------------------------------------------ | -------- |
| Docking the panel removes the page title from the cell screen and truncates the status text to "At…" | The page keeps its `PageHeader`; the toolbar collapses into the "more" menu before the title is dropped | `majordomo.tsx`, `main.tsx`, `style.css:694-702` | high     |
| The panel has its own five icon buttons, a second toolbar beside the page's                          | One `Toolbar` pattern; panel actions used rarely move into a "more" menu                                | `majordomo.tsx`                                  | low      |

### New: chooser, wizards, New Cell

Screenshots: `new-desktop-dark.png`, `new-standalone-desktop-dark.png`,
`new-team-agent-desktop-dark.png`, `new-shell-desktop-dark.png`,
`new-cell-desktop-dark.png`, `new-cell-from-config-desktop-dark.png`.

| Problem                                                                                                                                                                                                                 | Change                                                                           | Files                                             | Severity |
| ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------- | ------------------------------------------------- | -------- |
| Wizard steps are plain muted text with no step markers; only the current step is marked, as an underlined accent link                                                                                                   | `Stepper`                                                                        | `new-steps.tsx`, `new-agent.tsx`, `style.css:880` | med      |
| **Next** is 36px with 14px text, **Back** 33px with 12px text                                                                                                                                                           | `Button` at one size; **Next** primary, **Back** secondary                       | `new-steps.tsx`                                   | med      |
| The chooser is three 232px cards in the top-left of an empty page                                                                                                                                                       | Three full-width rows, each a title, one sentence and what it creates            | `new.tsx`                                         | low      |
| New Cell: title case ("New Cell", "Preview Cell", "Create Cell"); the form grid leaves Realm as static text beside a select and Target stack alone on a row; inputs are 1,060px wide; disclosure headings are two sizes | Sentence case; one `Field` grid capped at `--form-max`; `Disclosure` at one size | `new-cell.tsx`, `style.css:495-544,598`           | med      |
| Radios and checkboxes are the browser's own: pale blue when checked, grey when not, never the accent                                                                                                                    | `Radio`, `Checkbox`                                                              | `new-agent.tsx`, `new-cell.tsx`                   | low      |

### Overview

Screenshot: `overview-desktop-dark.png`, `state-loading-overview-desktop-dark.png`.

| Problem                                                                                                                 | Change                                                                                                 | Files                           | Severity |
| ----------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------ | ------------------------------- | -------- |
| Summary numbers are 26px in four small cards and one full-width card; Health shows a large "—" above "No report stored" | One row of equal tiles with `--text-xl` numbers; Health shows "No report yet" as its value, not a dash | `main.tsx`, `style.css:128-144` | low      |
| "Needs attention" lists every Stopped cell, including spare team instances (non-Ready cells, as #1435 specifies)        | No change proposed here. Worth a product decision: 7 of 12 cells "need attention" on a healthy host    | `main.tsx`                      | low      |

### Lists: Realms, Spaces, Stacks, Cells, Blueprints, Configs, Volumes, Secrets, Sources, Teams, Images

Screenshots: `cells-desktop-dark.png`, `configs-desktop-dark.png`,
`cells-mobile-dark.png`, `teams-desktop-dark.png`, `images-desktop-dark.png`,
`images-mobile-dark.png`, `state-bulk-select-desktop-dark.png`, `state-bulk-select-ready-desktop-dark.png`, `state-row-actions-tooltip-desktop-dark.png`, `state-focus-row-middle-desktop-dark.png`.

| Problem                                                                                                                                                                                                                             | Change                                                                                        | Files                                                                 | Severity |
| ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------- | --------------------------------------------------------------------- | -------- |
| **New \<kind\>** is a secondary button                                                                                                                                                                                              | Primary                                                                                       | `main.tsx`, `catalog.tsx`, `teams-page.tsx`, `sources-page.tsx`       | high     |
| Loading and failure both show "0 results" twice; an empty Volumes list has no action (an empty Sources list does offer **Initialize**); failure has no retry                                                                        | `CollectionState`                                                                             | `main.tsx`, `catalog.tsx`, `image-inventory.tsx`                      | high     |
| Bulk bar: with running cells selected, **Stop…**, **Kill…**, **Delete…** and **Purge…** are four red outlines at 14px beside a neutral **Restart…** and a 12px **Clear**; with stopped cells, three red beside a neutral **Start…** | One size; destructive actions neutral in the bar, red in the confirm dialog                   | `bulk-ui.tsx`, `style.css:472`                                        | med      |
| Row actions: three red icons, two bin-shaped                                                                                                                                                                                        | Distinct glyphs; red only on hover or focus of that action                                    | `packages/ui/src/icons.tsx`, `scope-actions.tsx`, `style.css:170-183` | med      |
| The count appears two or three times (a badge by the title on Blueprints, Configs, Volumes and Secrets, then "N results", then "1–N of N"); disabled **Previous** and **Next** show for one page                                    | `Pagination`                                                                                  | `main.tsx`, `catalog.tsx`, `style.css:160,188`                        | low      |
| The search field and the filter selects differ slightly in fill and height (a darker fill at 32px against the panel fill at 33px)                                                                                                   | `Input` and `Select` at `--control-md`                                                        | `main.tsx`, `style.css:77,158`                                        | low      |
| The focus ring on a row's name link is as tall as the row (a 2px outline at a 3px offset on a 24px link in a 33px row), so it covers the separators above and below                                                                 | Ring inset within the row                                                                     | `style.css`                                                           | low      |
| Teams: a 40-character commit hash, untruncated, in the list and in the team page's summary                                                                                                                                          | 10 characters, full value as the title and on copy                                            | `teams-page.tsx`                                                      | low      |
| Images: ISO timestamps, and each stacked row is 239–256px tall at 390px (the page is 2,978px tall for nine images)                                                                                                                  | One date format across the console; at 390px show name, size and age, the rest behind the row | `image-inventory.tsx`                                                 | med      |

### Resource pages: realm, space, stack, Blueprint, Config, Volume, Secret, Source, image, document and edit views

Screenshots: `config-desktop-dark.png` (2,012px), `blueprint-desktop-dark.png`,
`source-desktop-dark.png`, `volume-desktop-dark.png`,
`blueprint-document-desktop-dark.png`, `state-delete-dialog-desktop-dark.png`, `state-delete-dialog-enabled-desktop-dark.png`.

| Problem                                                                                                                                                                                                               | Change                                                                                      | Files                                                      | Severity |
| --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------- | ---------------------------------------------------------- | -------- |
| Header actions mix four looks: a 12px muted **Ask majordomo**, a secondary **View document**, a filled title-case **Create Cell from this Config →**, a red-outline **Delete**                                        | `PageHeader` with one primary; sentence case, no arrow; **Delete** moves into a "more" menu | `catalog.tsx`                                              | high     |
| A Blueprint that cannot be deleted or edited explains why in two loose paragraphs above the first section, with the disabled buttons far to the right                                                                 | Put the reason in the disabled button's tooltip and one `Notice`                            | `catalog.tsx`                                              | med      |
| Config page: five kinds of box (panel, darker inset note, chips, inset table, nested rows); connector headings are 15px bold inside a panel whose own heading is 13px                                                 | `Section`, `Notice`, `FactList`, `DataTable`; headings follow the type scale                | `catalog.tsx`, `connector-ui.tsx`, `config-sources-ui.tsx` | med      |
| The label column of `.details-grid` is fixed at 120px; on the Config page a **Rename** and an **Edit team** button sit inline beside values                                                                           | `FactList`; row actions align right                                                         | `catalog.tsx`, `main.tsx`, `style.css:195-198`             | low      |
| Blueprint "Update": the Ref field is 1,060px wide, **Preview update** and **Update** are 36px with 14px text under header buttons of 26–35px with 12px text, and the Defaults checkbox floats centred above its label | `Field` at `--form-max`, `Button`, `Checkbox`                                               | `catalog.tsx`                                              | med      |
| Source "Used by" is a definition list drawn as six rows, with the role (or "declared agents") right-aligned in brackets                                                                                               | `DataTable` with Team and Role columns                                                      | `sources-page.tsx`                                         | low      |
| Delete dialog: uppercase fact labels, title-case **Confirm Delete**, and the destructive button is a red outline no heavier than **Cancel**                                                                           | `Dialog` with `FactList`; "Delete volume" as a filled danger button                         | `scope-actions.tsx`, `lifecycle.tsx`, `style.css:328-346`  | med      |

### Daemon: status, health, logs, connectors

Screenshots: `daemon-desktop-dark.png`, `daemon-health-desktop-dark.png`
(1,836px), `daemon-logs-desktop-dark.png`, `daemon-connectors-desktop-dark.png`,
`daemon-health-mobile-dark.png`, `state-daemon-down-daemon-desktop-dark.png`.

| Problem                                                                                                                                                                                             | Change                                                                                | Files                                             | Severity |
| --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------- | ------------------------------------------------- | -------- |
| Versions are 24px bold monospace and break mid-string (`v0.12.0-9-` / `g66971f6f`)                                                                                                                  | `--text-md` monospace in a `FactList`; no break                                       | `daemon.tsx`, `style.css:229-231`                 | med      |
| "What this check covers" has broken leading; **Check again** is 14px beside a 12px **Ask majordomo**                                                                                                | Type scale; `Button`                                                                  | `daemon.tsx`                                      | low      |
| Health: an amber notice touches the button under it; two identical "GitHub access is off" boxes; lists of "—"; an empty History table with headers above a 240px "No reports yet"                   | One `Notice`; hide facts with no value; `CollectionState` in place of the empty table | `health.tsx`, `style.css:751`                     | med      |
| Logs: the source line joins four facts with middle dots; "Earlier output is not shown." sits flush against a half-clipped first log line; the log is barely darker than the panel and has no border | `Well`; facts in a `FactList` behind a disclosure                                     | `daemon.tsx`, `container-log.tsx`                 | med      |
| Connector catalog: 95–137px rows, three-line cells in a 1,096px table; sideways scroll at 390px                                                                                                     | One row per connector with the delivery methods behind a disclosure                   | `connectors-page.tsx`                             | med      |
| The page title changes with the tab                                                                                                                                                                 | Title stays "Daemon"                                                                  | `daemon.tsx`, `health.tsx`, `connectors-page.tsx` | low      |

### Identities

Screenshots: `identities-desktop-dark.png`, `identities-mobile-dark.png`,
`identities-defaults-desktop-dark.png`, `identities-assignments-desktop-dark.png`,
`identity-login-desktop-dark.png`, `identity-new-desktop-dark.png`,
`identity-rotate-desktop-dark.png`, `state-loading-identities-desktop-dark.png`.

| Problem                                                                                                                                                                                                                                                                                 | Change                                                                                                                                              | Files                                      | Severity |
| --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------ | -------- |
| At 390px the list shows Name and Connector only; Status, Used by and **Log in** are off-screen                                                                                                                                                                                          | `DataTable` stacking: name, status and the action stay visible                                                                                      | `identities-page.tsx`                      | high     |
| Three full-width lines of muted description (about 190 characters a line) and a short fourth open the page                                                                                                                                                                              | Two sentences at `--prose-max`; the rest behind "How identities work"                                                                               | `identities-page.tsx`                      | med      |
| "Identities" three times (title, tab, panel heading); the table is inset in a padded panel                                                                                                                                                                                              | Drop the panel heading; edge-to-edge table                                                                                                          | `identities-page.tsx`                      | low      |
| Rows are 34–65px: "Not created yet" is a badge beside the name that breaks across two lines with open borders; "System default" sits beside the name too; "Standalone" stacks under the status badge while "Host" sits beside it; "9 Configs · 1 team · 1 default" wraps to three lines | `Badge` never wraps; "Not created yet" is the Status value, not a badge beside the name; Used by becomes one number with the breakdown in a tooltip | `identities-page.tsx`                      | med      |
| Some rows have a checkbox and some do not, with no explanation                                                                                                                                                                                                                          | Disabled checkbox with a reason, or no selection column                                                                                             | `identities-page.tsx`                      | low      |
| An underlined full-width row in the middle of the table says four methods have no system default                                                                                                                                                                                        | `Notice` above the table with a link to Defaults                                                                                                    | `identities-page.tsx`                      | low      |
| Defaults: four small tables with the same three columns at different widths; at 390px the Claude table scrolls sideways                                                                                                                                                                 | One `DataTable` grouped by connector                                                                                                                | `identities-page.tsx`                      | low      |
| Assignments: **Log in** sits under its sentence on most lines and inline at the end of others in the same card; **Change** is a larger button in the card heading                                                                                                                       | `Button` sm; an action always sits at the end of its line                                                                                           | `assignments-tab.tsx`, `style.css:821-860` | med      |
| New identity: thirteen cards, three rows of four and then a lone full-width card for GitHub; titles mix sentences ("Use this host's login") and raw method names (`api-key`)                                                                                                            | A list grouped by connector, each row a plain name with the method in monospace beside it                                                           | `new-identity.tsx`                         | med      |
| Identity page: works well (state zone and two columns from #1918), and is one of the few pages with a filled main action (**Log in**)                                                                                                                                                   | Keep; move to the shared components                                                                                                                 | `identity-page.tsx`                        | low      |

### Teams

Screenshots: `team-desktop-dark.png`, `team-mobile-dark.png`,
`team-edit-desktop-dark.png`, `new-team-desktop-dark.png`,
`team-export-desktop-dark.png`, `state-loading-team-desktop-dark.png`.

| Problem                                                                                                                                                                               | Change                                                                  | Files                             | Severity |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------- | --------------------------------- | -------- |
| At 390px the Connectors table scrolls sideways with 260px hidden. The Roles table stacks, but each role is 210–225px tall and second lines fall under the label ("FROM agents / dev") | `DataTable` stacking on every table; stacked values align in one column | `teams-page.tsx`                  | high     |
| Wizard: a select sits directly on an input (Project ref and Ref); **Add** and **Back** look like placeholders when disabled; **Next** is larger than **Back**                         | `Field` grid, `Button`, `Stepper`                                       | `team-wizard.tsx`                 | med      |
| `declared` and `inherited` are an accent outline and a grey chip                                                                                                                      | `Tag` in one style; say "declared here" or "inherited from defaults"    | `teams-page.tsx`, `team-plan.tsx` | low      |
| The team page is otherwise the best-structured page in the console                                                                                                                    | Use it as the model for `Section` and `DataTable`                       |                                   |          |

### Create forms: Blueprint, Config, Volume, Secret, Realm, Space, Stack, Source

Screenshots: `new-secret-desktop-dark.png`, `new-config-desktop-dark.png`,
`new-volume-desktop-dark.png`, `new-realm-desktop-dark.png`,
`new-source-desktop-dark.png`, `secret-replace-desktop-dark.png`.

| Problem                                                                                                                                                                                                           | Change                                                                  | Files                                                                                       | Severity |
| ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------- | ------------------------------------------------------------------------------------------- | -------- |
| On Secret (create and Replace value), Volume, Realm, Space, Stack and Source the submit button is secondary, identical to **Cancel**. Blueprint and Config use a filled button, in a different position and order | Primary, sentence case ("Create secret"), in one position on every form | `secret-form.tsx`, `new-volume.tsx`, `new-scope.tsx`, `new-config.tsx`, `new-blueprint.tsx` | high     |
| A panel inside a panel inside the page: bordered boxes, darker than the panel, inside a panel with no heading (two on New secret, one elsewhere)                                                                  | `Section` per group, no outer box                                       | `secret-form.tsx`, `new-scope.tsx`                                                          | low      |
| Two-column grids leave a third field alone on a row (Stack under Realm and Space)                                                                                                                                 | Realm, Space and Stack on one row; fields capped at `--form-max`        | `secret-form.tsx`, `identities-page.tsx`, `style.css:495-511`                               | low      |
| Disabled selects ("Realm level", "Space level") look like placeholders, with no reason given                                                                                                                      | Hint under the field: "Pick a realm first"                              | `secret-form.tsx`                                                                           | low      |

### Settings

Screenshots: `settings-desktop-dark.png`, `settings-mobile-dark.png`.

| Problem                                                                                   | Change                           | Files                                    | Severity |
| ----------------------------------------------------------------------------------------- | -------------------------------- | ---------------------------------------- | -------- |
| The Appearance group offers System, Light and Dark                                        | Remove the group and the setting | `settings-page.tsx:49-53`, `settings.ts` | high     |
| The only page with uppercase section headings and its own switch with "On" and "Off" text | `Section`, `Switch`              | `settings-page.tsx`, `style.css:959-975` | low      |
| Selects sit to the right of some settings and under others                                | Control always at the row's end  | `settings-page.tsx`                      | low      |
| The Manage sidebar is replaced by a single "Profile" item                                 | Keep the normal sidebar          | `settings-page.tsx`, `main.tsx`          | low      |

### Sign in and first run

Screenshots: `state-signin-desktop-dark.png`, `state-signin-mobile-dark.png`,
`state-session-check-a-desktop-dark.png`, `state-daemon-down-signin-desktop-dark.png`,
`state-first-run-desktop-dark.png`.

| Problem                                                                                              | Change                                                     | Files                           | Severity |
| ---------------------------------------------------------------------------------------------------- | ---------------------------------------------------------- | ------------------------------- | -------- |
| The form is shown and editable while the session is checked                                          | Show the brand and "Checking session…" only; then the form | `auth.tsx`                      | med      |
| The password hint command wraps in monospace inside the 380px card                                   | `Well` with a copy button, one line, scrolls sideways      | `auth.tsx`, `style.css:936-941` | low      |
| `theme-color` is `#162d29`, matching nothing (from source; browser chrome is not in the screenshots) | `--color-bg` value                                         | `web/apps/local/index.html:6`   | low      |

## Implementation plan

Four pieces of work, tracked by #1949 (steps #1950–#1953). The first
unblocks the rest.

### 1. Foundation

Dark only, tokens, base styles, shared components and the guards that keep
them honest. No page is redesigned here; pages should look the same or
slightly tidier afterwards.

1. **Remove the light theme.**
   - `style.css:1-3` becomes one `:root` block with `color-scheme: dark`; the
     `[data-theme]` selectors and the `prefers-color-scheme` media query go.
   - `settings.ts`: the `Theme` type, `themes`, `themeLabels`, the `theme`
     setting and the Appearance group go. A stored `kukeon-theme` value is
     ignored and removed.
   - `settings-page.tsx:49-53`: the Appearance radio group goes.
   - `main.tsx:990`: no `data-theme` attribute is written.
   - `terminal.tsx`, `replay.tsx`, `container-log.tsx`: `terminalThemeFor`
     takes no argument, the `prefers-color-scheme` listeners go, and the
     `theme` prop is removed from every component that only passed it on
     (`main.tsx`, `majordomo.tsx`, `exec.tsx`, `new.tsx`, `starting-screen.tsx`).
   - `terminal-palette.js`: `lightAnsi` and `lightTerminalBackground` go.
   - `web/apps/local/index.html`: add `<meta name="color-scheme" content="dark">`
     and set `theme-color` to the page background, so nothing light is painted
     before the stylesheet loads.
   - Tests and docs: light cases leave `tokens-contrast.test.mjs`,
     `terminal-palette.test.mjs` and `browser.spec.mjs`;
     `docs/web-server.md` and `docs/web-ui-design.md` describe a dark console.
2. **Tokens.** Rename the colour tokens to the roles above, add the type,
   spacing, size, radius, shadow, layer and motion tokens, and move the
   terminal foreground, cursor, selection and ANSI values into tokens that
   `terminal.tsx` reads at start.
3. **Guards.** A Stylelint rule that fails CI on any colour literal outside
   the token block, a check for hex literals in `.ts` and `.tsx`, the contrast
   test extended to the pairs in the token table (7:1 for body and muted text,
   4.5:1 for subtle text, 3:1 for control borders), and a development-only
   garish palette that overrides every colour token so anything not using a
   token stands out. None of this ships in the built UI.
4. **Base styles.** `body`, headings, `small`, `code`, links, `button`,
   `input`, `select`, `textarea`, `table` and `:focus-visible` use the tokens.
   The system UI font stack with no "Inter" reference, one monospace stack,
   three weights, nothing under 12px, and tabular numbers in tables, metrics
   and IDs.
5. **Components.** Build the components in
   [Shared components](#shared-components) in `web/packages/ui`, each with the
   states it needs (hover, focus, disabled, busy, invalid).

### 2. Workbench and cells

Shell (top bar, sidebar, rail, drawer, user menu, toasts), Workbench grid,
Get started, cell terminal and its toolbar, cell and container pages,
Majordomo panel, sign-in and first run.

### 3. Manage: lists and resource pages

Overview; the Realms, Spaces, Stacks, Cells, Blueprints, Configs, Volumes,
Secrets, Sources and Images lists; their resource, document and edit pages
(with the Source create form, which shares a file with the Sources list); the
Daemon tabs; collection states, the bulk bar and confirmation dialogs.

### 4. Identities, teams and forms

Identities (list, Defaults, Assignments, identity page, New identity), Teams
(list, team page, wizard, export), the New chooser and wizards, New Cell,
the Blueprint, Config, Volume, Secret, Realm, Space and Stack create forms,
and Settings.

### Order and dependencies

```
1 Foundation ──┬── 2 Workbench and cells
               ├── 3 Manage: lists and resource pages
               └── 4 Identities, teams and forms
```

- 2, 3 and 4 each depend on 1 and on nothing else.
- Recommended order after 1 is 2, 3, 4: the Workbench is the most-used screen,
  and the list work in 3 settles `DataTable` and `CollectionState` before 4
  reuses them on the identity and team pages.
- 2 and 3 both edit `main.tsx` (the shell, the scope lists, the Overview and
  the cell pages share it), so they should not be in review at the same time.
- A piece of work is finished when its pages use only tokens and shared
  components, the rules it no longer needs are deleted from `style.css`, and
  its pages pass the checks below at 1440px and 390px.

Checks that apply to every piece:

- Only tokens: no colour, font size, spacing, radius or shadow literal in the
  rules it touches. The Stylelint rule and the garish palette show none.
- Body and muted text at 7:1 or better, all other text at 4.5:1 or better,
  control outlines at 3:1 or better, on every surface they sit on.
- No page background of pure black and no text of pure white.
- At 390px: no sideways scrolling of the page or of a table inside it, and
  every action reachable.
- Every control at least 24px in both directions, 40px on touch.
- Keyboard: every control reachable, focus visible and not overlapping its
  neighbours.
