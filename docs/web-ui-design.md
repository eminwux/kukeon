# Web UI navigation and enhancement plan

## Navigation model

The UI has two views that share one top bar (#1635). **Workbench** is for the
day-to-day job, working in cell terminals: the terminal grid, the cell screen,
a cell's container pages, New and New cell. **Manage** is for the occasional job,
configuring resources: the Overview and every resource and administration page.
The view is a function of the URL (`viewOf(route)`), never stored; the top
bar's **Workbench | Manage** switch is two links, to the grid (`#/`) and to the
Overview (`#/resources`), and does not remember the last page of a view. The
logo always opens the grid.

The Workbench home (`#/`) is one grid with one tile per active cell: name,
state dot and unread dot on one line, scope under it, drift and a plain-text
thumbnail of the terminal's last rows on the well's surface,
read through the server's screenshot route only for tiles on screen and only
while the grid is the visible page. Attention comes first inside each group.
The Workbench sidebar lists active cells (every state except Stopped and
Exited, plus the open cell); a **Stopped · N** link opens the rest in the Cells
table. Each entry is one line, its name, state dot and unread dot; a list shows
the scope its cells share once and a row its own only when it differs, and full
scoped coordinates in each link's name identify the selected cell even when
names repeat (#1951). Search
matches names and scope, and the search and grouping are shared by the sidebar
and the grid. Grouping defaults to **None** and can use any label key present
in the current cell inventory. Cells missing that label appear under
**Ungrouped**. Group selection and collapsed groups are browser preferences,
not cell metadata. The sidebar initially shows 25 groups and 100 cells per
group, with controls to reveal more. On narrow screens it opens from the menu
button and closes after selection.

The cell terminal (`#/workspace/<realm>/<space>/<stack>/<cell>`) shows the selected cell's terminal first, followed by status,
overview, references, and containers. The toolbar's **New** (`#/new`), in both
views, is the one entry point for running cells (#1854). It offers **Standalone
agent**, **Team agent** and **Shell** (`#/new/<option>`), each a short sequence
of steps that ends in a created, started and attached cell; stepping back keeps
the answers. Default names have no spaces and take the lowest unused number
(`claude-1`, `debian-1`). Standalone agent and Shell make a Config of their
own and create and start its first cell from it in one request (#1917), so
every cell they make is a Config-made cell whose page names its Config; Team
agent runs a team's Config. Their **Sources** step is one component. kukeond
pulls images inside the create request, so Shell reads the new cell meanwhile,
by the request's ID, and shows its starting screen. The common images are one
module (`new-entry.mjs`), which an image catalog can replace; it also records
which of them have no git, for the Sources step's note.
Team agent's last step holds **More options** above Create (#1901): collapsed,
summed up as "Defaults" or a count of overrides, it shows the From Config
form's sections for the picked Config (connectors, target space and stack,
environment overrides, Advanced and the preview), and a connector that blocks
opens it at the connector picks. Create then sends what the From Config form
sends for the same values. The full forms, From Config and Manual
(`#/new-cell`), are the advanced pages behind **Full specification** and
**Create cell from this config**. Manual is the one way to create a cell
without a Config, and says so. Both create, start and attach
in one click, with an optional preview in its own panel; creating stopped or
without a terminal are opt-outs. Terminal sessions belong to the app
shell: switching cells, container tabs or views keeps inactive attachments mounted,
and **Detach** explicitly releases one without stopping the workload. One
browser tab holds as many live connections and retained terminal surfaces as
the **Terminal limit** setting (20 by default; see
[`web-server.md` § Settings](web-server.md#settings)).
The server attach protocol cannot resend bytes lost during a disconnect or
guarantee that a terminal process survives reconnection or page reload; those
bytes are still in the container's recording, and **Replay** shows them.

**Replay** is offered for an attachable container whether the cell is running
or stopped. It replaces the terminal or log with a read-only player of the
container's recording (every retained segment of `capture.cast`, oldest first)
and opens at the oldest retained output, saying so when retention dropped
earlier output. The timeline marks each run of the terminal and shows the
elapsed and wall-clock time; it plays at 1, 2, 4 or 8×, skips idle gaps longer
than two seconds unless that is turned off, and seeks with the timeline or the
arrow keys. On a running cell the attached session stays attached and Replay
uses none of the four connections or eight surfaces: at its end Replay follows
new output, and **Live** shows the attached terminal again. Nothing typed,
pasted or resized in Replay reaches the container. **Download** saves the
recording as one asciicast v2 file. A recording made before asciicast
(`capture.raw`) has no timing, so Replay shows its output without a timeline,
and against a kukeond without the recording routes Replay says kukeond must be
upgraded while the terminal and log keep working. Replay uses the terminal's
dark palette, resizes with the panel and works with Expand terminal.

Manage replaces the cell list in the sidebar with one flat vertical list:
Overview, Realms, Spaces, Stacks, Cells, Blueprints, Configs, Volumes, Secrets,
Identities, Teams, Majordomo, Sources, Images and Daemon. A new kind adds one line, never a link to
a row that wraps. Settings keeps that sidebar, with the Settings sections below
it (#1953); its rows lead with the label and note, and each control (a
`Switch`, a `Select` or `Radio` choices) sits at the row's end. The Overview leads with the cells needing attention, then the
summary counts and a Health card for the newest sweep report. Health is a tab
of the Daemon page, next to Status (the connectivity check), Logs and
Connectors. The connector catalog is a server capability — read-only data
embedded in `kuke` — so it is a Daemon tab; the credentials an operator manages
day to day, the identities, have the Identities page (#1790). The
Manage side of the switch shows a dot when the daemon, the version pair or an
unseen report with findings needs a look. Containers remain accessible from
their cell details. Historical resource, catalog, `#/connectors` and `#/health` URLs still
open their pages, and browser Back/Forward retains the view, scope and document
mode. Connection success does not imply workload health.

## Lists and details

Each resource type has a list across all accessible scopes with name, reported
state, parent scope, and an explicit **View document** action. Name search,
realm filtering, and pages of 25 entries keep larger lists manageable. Duplicate
names are identified by their complete scope. Empty collections, no matching
search results, loading, partial reads, and failed refreshes have distinct states.

A resource name opens a structured overview with metadata, status, scope, and
links to its children. The JSON document appears only after choosing
**View document**. Cell and container documents omit environment values and cell materialization inputs. Cell overviews also link to their containers. Breadcrumbs,
scoped list shortcuts, URL state, and browser history preserve the current task.
Previously bookmarked hierarchy URLs continue to open the resource overview.

Config details show the exact scoped Blueprint reference and Cells whose stored
provenance points to that Config. Blueprint details show referencing Configs and
the Cells instantiated through them. Relationship lookup uses scoped references
and Cell lineage, not generated names; incomplete inventory and failed resource
reads remain visible as partial or stale results.

First run. Until the host is initialized, the Workbench shows the Get started
card alone: no sidebar, no icon rail, no side panel or its button. The sidebar
and majordomo appear once the host is initialized, whether or not a harness is
logged in (#1924): a login is an agent's prerequisite, and the agent paths
offer it themselves, while a Shell or a cell from a Config needs none. The state
is derived from the same reads as the card (`use-onboarding.ts`); while they
load the shell uses the last state this browser saw, and a failed read shows
the sidebar, so a daemon error never hides it. A Log in started from the card
opens the identity cell's screen, with the sidebar, as soon as
`POST /api/connectors/{connector}/login` answers — the server replies once the
cell is decided and starts it in the background, reporting a failed start as
the identity's `startError` in `GET /api/connectors/logins`. The screen says
the cell is being created until the daemon lists it, shows a start failure in
place, and when the cell ends returns to the Workbench, where the card focuses
its next step (`login-return.ts`, `login-session.tsx`).

A login identity is labelled **Host** — the login folder this host keeps for
the harness (#1877) — or **Standalone**, a login kukeon keeps, wherever its
login state is shown: the Identities list and page, the Assignments tab and the
login identity pickers. A picker lists a host one disabled, with the reason,
for a Config or role that does not declare `spec.hostIdentity`. A host
identity's page shows its folder and the access warning, and its Delete removes
kukeon's record only, never the folder. New identity offers to link the login
it finds on this host, and Getting started's login step offers **Use this
host's login** beside **Log in to kukeon** (#1878, #2008). New identity also has a
**Use this host's login** card for every connector whose login method allows a
host folder (`hostLogin` in `GET /api/connectors`), whatever detection finds:
its step 2 links the login found behind the access warning, names the identity
when it is already linked, or gives detection's reason and the
`kuke connector link` command when nothing usable was found (#1909).

Identities follow the same shape (#1805). The page is titled **Identities** on
all three tabs; its intro is two sentences, with the rest behind **How
identities work** (#1953). The Identities list is a `DataTable` with one line per
identity — name, connector, method or type, scope, status and **Used by** —
that stacks into labelled rows below 640px, with name search and pages of 25
below the pinned System defaults, and an identity listed once even when it is
pinned. Its badges never wrap; **Not created yet** is a status, and **Used by**
is one number whose breakdown is its tooltip. A row that cannot be selected
shows a disabled checkbox that says why. Pinned System defaults with no
identity become one notice that names them and links to **Defaults**, so they
do not read as to-dos above the real rows (#1812, #1953). Its name opens the identity's page, the overview,
built around the two questions it is opened for: is this identity working, and
what depends on it (#1918). The header row holds **← Back to Identities**, then
Log in or Rotate, then **More actions** with Delete, in the Read order below; the first is the primary
action when the identity needs it (a login identity not Logged in, an Incomplete
Secret). The page title names the identity once; the content is two columns, the
identity's card beside **Used by**, which stack, card first, when the content
area is under about 760px — measured on the content area, not the viewport,
since the sidebar and a docked side panel narrow it. The card has no heading. It opens with a state zone, the page's one
coloured block, in the state's `--status-*` tone (neutral for Unknown): the
state word, the **Host** or **Standalone** label of a login identity, at most
one of **Login running** and **Not created yet**, the login date or checked
account, and one line saying what the state means. Below it come the facts, label above
value (method or Secret type, scope, delivery, where it is stored), the
readable fields, and one line saying the login or value is never shown. **Used
by** holds the count, **Set as a default** and **Assignments**, a **Default
for** row naming the System default and each scope default, and the paged
table of the Configs using it — whose Role column names the roles — or, for an
identity nothing uses, one line saying it can be deleted. This card-beside-dependents layout is the identity page's own; the
catalog resource pages keep theirs. Defaults are a tab of their own, not a mode of the list's connector
filter: one scope picker for the page and one `DataTable` grouped by connector, a
row per connector × method; **Change** opens that method's editor below the
table (#1953). On the Assignments tab each harness card ends with one small
**Change** button. A Secret and a login identity of the same name and scope
are two pages.

New identity is a wizard too (#1812), with the team wizard's `Stepper`: step 1
picks what to add from a list grouped by connector, each row a plain name with
its method in monospace beside it (#1953) — a login method, this
host's login, a token or key method, a git Secret type, the git import — built
from the connector catalog alone, and step 2 is that type's form, with one scope control, _Where
can cells use it?_, for every kind but this host's login, which the server links where `kuke connector link` does. A choice made in step 1 is not asked again
in step 2, and leaving step 2 drops what was typed in it.

Teams are created and edited through a wizard, not a YAML box (#1644). New
team (`#/new-team`, opened from the Teams page heading) steps through Project, Other
sources, Roles and harnesses, Tasks and schedules, Credentials and Review;
Edit team (`#/teams/<name>/edit`) is the same wizard from Other sources on,
filled from the stored team, with an **Edit as YAML** tab for everything the
form does not show. The Credentials step has per-role connector switches
(#1649): one row per selected role and connector a team can give a role, with
an identity picker and what the role's Configs resolve; a connector the role
requires itself is shown as such, without a switch. The steps are a `Stepper`
(done, current, to do), and each step ends with **Next** (primary) and **Back**
(secondary), one size (#1953). A step's Next is disabled while it has problems, Back
never loses input, and what a source offers is fetched once per wizard. The
browser never parses YAML: the server answers a draft with a JSON form and the
declaration, which the browser sends back unchanged. A team's page is built
around its roles (#1920): an **Overview** section (project, ref,
realm, Config count, and the team's notes and alerts), then **Roles**, the
page's one strong element — per role, what it runs, whether its connectors
resolve (a `needs-connector` badge on the row) and the Configs it produces —
then **Tasks**, one row per task Config with its last error in the task's
cell, then **Connectors** and **Sources and harnesses** collapsed behind a
one-line digest. Every table is a `DataTable` that stacks below 640px (#1953).
Anything that needs a look is visible without opening
anything, each Config is linked once, and each list is tagged **declared here**
or **inherited from defaults**. Its actions are Edit, Export, Reapply, Update and,
in **More actions**, Delete; Export
shows the team as a `kuketeam.yaml` with Copy and Download. Sources have a Manage page of their
own (`#/sources`), since a Source belongs to no team: the stored Sources with
the teams that use them, New source (`#/new-source`), and a Source's page with
its contents and the default toggles. Edit source (`#/sources/<name>/edit`) is
the New source form, filled in and with a fixed name; it keeps the git settings
it does not show. Replacing a Source that teams or the defaults use asks first
and names them. New cell's manual form can fill a repository from a Source; it copies
the fields and the cell does not follow the Source afterwards.

## Entity CRUDL guideline

How every entity in the web UI is created, read, updated, deleted and listed.
This section describes the target, not only what is built today: the last column
of the [entity table](#entity-table) links the issue that builds each row that
is not complete yet.

### Create

- The top-bar **New** button is the only entry point for running cells. A **New \<kind\>** button on a Manage list creates a stored entity.
- One **New \<kind\>** button per list, in the page heading, in sentence case ("New config", not "New Config"), only for the kind that list shows.
- A kind the browser cannot create shows no button and one line saying where it comes from.
- Creation is its own page at `#/new-<kind>`, as `#/new-cell`, `#/new-blueprint`, `#/new-config`, `#/new-volume`, `#/new-secret`, `#/new-realm`, `#/new-space`, `#/new-stack`, `#/new-team` and `#/new-source` already are; never a form under the list. `#/<kind>/new` is not used where an entity's page is `#/<kind>/<name>`, because it would make an entity named `new` unreachable (`routes.ts` records this for `#/new-team`). `#/identities/new` and `#/agents/new` exist and keep working.
- Required fields come first; advanced options are collapsed. Default names contain no spaces.
- Collapsed options use `Disclosure`: its row leads with a full-contrast chevron that rotates when open, keeps its border while closed, and carries a one-line summary of what is set. No text-button toggles (**Show advanced …**).
- A create form's fields sit in one grid no wider than `--form-max`, in sections, never a box inside a box. Realm, Space and Stack sit on one row; a field disabled until another is set says why in its hint ("Pick a realm first").
- A create form has exactly one filled button, its submit, named in sentence case for the action and the kind ("Create secret"). Its action row leads with it; **Cancel** (or **Back**) follows as a secondary button. A wizard's **Next** is the primary and **Back** the secondary, one size, under a `Stepper` that shows each step done, current or to do.
- Every checkbox, radio and switch is the shared `Checkbox`, `Radio` or `Switch`, in the accent colour; a choice between modes ("From Config | Manual") is a `Segmented`.
- After creating, the browser opens the new entity's page, unless the person has left the form.
- A form that reports a success as a notification reports a failure as one too when the person has left its page or dialog, and does not take them back.

### Read

- Every entity has a page. Header actions keep one order: **Back**, **Edit**, kind-specific actions, **Delete** last.
- The back link sits above the title; the actions sit beside it. A page has at most one filled button, its primary action ("Create cell from this config"). Labels are sentence case and carry no trailing arrows.
- **Delete** (and **Purge**) sit in the header's **More actions** menu. An action that is unavailable stays visible and disabled: its tooltip says why, and one notice on the page says it once.
- Facts, sections and documents sit in one surface each: no bordered box inside a bordered box. A notice, document or table inside a section keeps its tint and drops its border.
- Dates use one format everywhere: the browser's locale date and time, never an ISO string.
- **View document** stays available on every page.
- Notifications never cover the header actions or the **New \<kind\>** button: on a page with either, they sit at the bottom.

### Update

- Every editable entity has **Edit** on its page and an edit icon on its row.
- A kind with a form keeps it: Teams, Sources, Secrets (replace value), Identities (rotate).
- A kind without a form gets **Edit document**: the stored document in an editor, a diff against the stored document, then apply. A refusal from the daemon is shown verbatim and the edited text is kept.
- Blueprints are updated only by **Edit document**; they get no form components. A harness Blueprint (one with `metadata.origin`, written by `kuke team init` or `kuke harness update`) has no **Edit document**: its page says why and offers **Update**, which renders it again from its Source at an optional ref (#1733).
- Cells cannot be edited. A cell created from a Config changes through its Config and a restart, and its page links to the Config. Two cell mutations stay: the existing rename of a cell's display name (**Rename cell**, in the Identity section; the agent's is **Rename agent**, in the Config section), and the **Sync** row's hold toggle (`POST …/cells/{cell}/sync-hold`), which sets or clears only the `kukeon.io/sync-hold` annotation.
- A kind that cannot be edited says so on its page, with the reason. On a cell page the reason is the first sentence of the **Config** section ("A cell cannot be edited. Change this cell through its Config, …, then restart it."), not a note on another row.
- When an inline form closes (Save, Cancel or Escape), focus returns to the button that opened it.

### Delete

- Delete is reachable from the row, from bulk select and from the entity's page.
- Every delete asks for confirmation, naming the entity and what uses it.
- The confirmation lists its targets as facts, and its confirm button is the dialog's one filled button: red, and named for the action and the kind ("Delete volume", "Kill cell", "Purge realm"), never **Confirm**.
- A list's bulk bar and row actions show no red at rest: a row's delete icon turns red on hover or focus, and the bulk bar's buttons are neutral until their confirmation.
- An entity whose delete would strand its users can't be deleted while they exist: Delete is disabled and names them. A Blueprint a Config uses is one.
- A system entity cannot be deleted and its page says why.

### List

- Search, result count, and row actions in one order: open, create from, edit, delete.
- Bulk select wherever delete exists.
- The page's one filled button is its **New \<kind\>**; nothing else on a list is filled.
- A list shows its count once: "N results" beside the search while its rows fit on one page (25), else in the pagination bar. A list of one page shows no pagination bar.
- A list without rows shows one of four states: skeleton rows while it loads (never "0 results"); empty, with what the kind is and its create action; no results, with **Clear search**; failed, with the cause and **Try again**. A refresh that fails over rows already shown keeps them under one warning with **Try again**.

### Exceptions

- Images stay read-only (#1494, #1495, #1496).
- Registry credentials have no page: they are listed, added and replaced in a panel of the Images page. Its form opens in the panel when asked for, and closes on save or cancel.
- Registry credentials get no delete: neither the CLI nor the daemon has one. The panel says so and links the realm's **Edit document**, which can remove an entry.

### Routes

A create page is `#/new-<kind>`, as `#/new-cell`, `#/new-blueprint`,
`#/new-config`, `#/new-volume`, `#/new-secret`, `#/new-realm`, `#/new-space`,
`#/new-stack`, `#/new-team` and `#/new-source` already are. `#/new` is the chooser for running cells, with its
paths at `#/new/<option>`. `#/<kind>/new` is not used where an entity's page
is `#/<kind>/<name>` (Teams, Sources), because it would make an entity named
`new` unreachable; `routes.ts` already records this for `#/new-team`.
`#/identities/new` and `#/agents/new` exist and keep working; `#/agents/new`
opens the Standalone agent path.

### Entity table

Each row states the target for one entity. Where a row differs from the rules
above, the row is the target for that entity. **Built by** links the step that
builds the row; a row without a link has nothing left to build. The step that
completes a row replaces its link with "—".

| Entity               | Create                                                                 | Read                                                                      | Update                                                                                        | Delete                                                              | List                                                                   | Built by |
| -------------------- | ---------------------------------------------------------------------- | ------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------- | ------------------------------------------------------------------- | ---------------------------------------------------------------------- | -------- |
| Cells                | Top-bar **New** (`#/new`): Standalone agent, Team agent, Shell         | Cell page                                                                 | Not available: cells cannot be edited. The display name can be renamed.                       | Row, bulk, page                                                     | Search, filters, bulk, **New cell**                                    | —        |
| Realms               | **New realm** (`#/new-realm`)                                          | Page                                                                      | Edit document                                                                                 | Delete and Purge: row, bulk and page                                | Search, filters, bulk                                                  | —        |
| Spaces               | **New space** (`#/new-space`)                                          | Page                                                                      | Edit document                                                                                 | Delete and Purge: row, bulk and page                                | Search, filters, bulk                                                  | —        |
| Stacks               | **New stack** (`#/new-stack`)                                          | Page                                                                      | Edit document                                                                                 | Delete and Purge: row, bulk and page                                | Search, filters, bulk                                                  | —        |
| Blueprints           | **New blueprint** (`#/new-blueprint`, document editor)                 | Page; a harness Blueprint shows its Source, path, commit and kuke version | Edit document; a harness Blueprint: **Update** (optional ref), not Edit document              | Row, bulk, page; refused while a Config uses it, naming the Configs | Search, bulk; a harness Blueprint's origin and **out of date** marking | —        |
| Configs              | **New config** (`#/new-config`, from a Blueprint)                      | Page                                                                      | Edit document; display name, connectors and sources. A team's Config is edited from its team. | Row, bulk, page                                                     | Search, bulk                                                           | —        |
| Volumes              | **New volume** (`#/new-volume`)                                        | Page                                                                      | Edit document                                                                                 | Row, bulk, page                                                     | Search, bulk                                                           | —        |
| Secrets              | **New secret** (`#/new-secret`)                                        | Page; values never shown                                                  | Replace value                                                                                 | Row, bulk, page                                                     | Search, bulk                                                           | —        |
| Teams                | **New team** (`#/new-team`, wizard)                                    | Page                                                                      | Edit (wizard), Reapply, Update (panel on the page)                                            | Row and page; not for system teams                                  | Search, row actions                                                    | —        |
| Majordomo            | **Enable** on the Majordomo page (`#/majordomo`)                       | The Majordomo page, and each cell's page                                  | Not available: a team's Config is edited from its team                                        | The cell's page                                                     | The Majordomo page                                                     | —        |
| Sources              | **New source** (`#/new-source`)                                        | Page                                                                      | Edit (form)                                                                                   | Row and page, confirmed                                             | Search, row actions                                                    | —        |
| Identities           | **New identity** (`#/identities/new`, wizard; links this host's login) | Page; host or standalone                                                  | Rotate, log in again                                                                          | Page and bulk; a host one removes kukeon's record only              | Search, bulk                                                           | —        |
| Registry credentials | **Add credential**                                                     | Table row                                                                 | Replace                                                                                       | Not available: the daemon and CLI have no delete                    | Table                                                                  | —        |
| Images               | Not available: images arrive when a cell pulls them or through the CLI | Page                                                                      | Not available: images are read-only                                                           | Not available: CLI only                                             | List                                                                   | —        |

### Adding a new entity

Adding a new entity to the web UI:

1. A list page with search, a result count and row actions in the order open,
   create from, edit, delete.
2. One **New \<kind\>** button in the page heading, opening `#/new-<kind>`.
3. An entity page with header actions in the order Back, Edit, kind-specific
   actions, Delete.
4. Edit: a form, or Edit document when the kind has no form. If the kind cannot
   be edited, the page says why.
5. Delete from the row, from bulk select and from the page, each with a
   confirmation naming the entity and what uses it.
6. A row in the entity table above.

## Data and appearance

Workspace and Administration share one inventory read through the existing
scoped HTTP/daemon API, with at most six concurrent list requests. Switching
cells fetches only the selected detail and containers, not the hierarchy again.
The inventory refreshes every minute while the browser tab is visible and on
manual request or successful cell creation. Administration counts cover only
successfully read scopes; partial results are visibly incomplete. A failed
refresh retains the previous snapshot with a stale warning. A successful root
realm read reports daemon connectivity separately from scoped inventory failures.
This is a read-only inventory, not a separate resource database.

The console is dark only, with no appearance setting: it renders dark whatever
the browser prefers, and paints dark before its stylesheet loads. Keyboard-accessible
links, labeled controls, semantic tables, visible focus, and responsive panels
apply to every screen. The panel shell was inspired by Paperclip's sidebar:
https://github.com/paperclipai/paperclip/blob/master/ui/src/components/Sidebar.tsx

### Tokens

Every colour, font size, weight, spacing, radius, shadow and layer is a token
in `web/packages/console/src/tokens.css`, one `:root` block. Colours are named
by role (`--color-bg`, `--color-surface`, `--color-text-muted`,
`--color-danger`, …), not by place; the terminal reads its colours, including
the 16 `--color-ansi-*` values, and its font from the tokens when it starts. A
future theme supplies alternative values for these tokens; there is no theme
switcher. One token is an opacity, named by role too: `--opacity-stale` dims
the meters and trend lines of a section that holds the last values of a failed
read (.55, at which the accent, warning and danger fills keep 3:1 on the
surface). Stale text is never dimmed with opacity: it takes
`--color-text-muted`.

Three guards keep it that way, none of which ships in a build:

- Stylelint (`web/stylelint.config.mjs`, run by `make web-ui-unit`) fails on a
  hex, named or functional colour outside the token file, and on a font size,
  weight, `z-index`, radius, shadow or spacing that is not a token.
- `tests/colour-literals.test.mjs` fails on a colour literal in the `.ts`,
  `.tsx` and `.js` sources of `@kukeon/console` and `@kukeon/ui`, and
  `tests/tokens-contrast.test.mjs` checks the contrast of the token pairs.
- The test palette, `web/apps/local/dev/tokens.debug.css`, gives every colour
  token a loud value, so a colour that is not a token stands out. Open the dev
  server (`npm run dev` in `web/apps/local`) with `?palette=debug` to use it.

### Shared components

`@kukeon/ui` holds the shared components: `Button` (primary, secondary and
danger; sm, md and lg; an icon-only form whose required label is its tooltip),
`Field`, `Input`, `Select`, `Textarea`, `Checkbox`, `Radio`, `Switch`, `Tabs`,
`Segmented`, `Stepper`, `DataTable`, `PageHeader`, `Section`, `Disclosure` (a
section that opens from its heading row and shows a one-line summary while
closed; the row is named by its title and described by its summary and badge),
`FactList`, `Notice` (a danger notice is an alert, unless the page already has
one for the same failure), `CollectionState`, `Badge` (with an optional icon in
place of its dot), `Tag`, `Dialog`, `Menu`, `Toolbar`,
`Toast`, `Well`, `Tile`, `Pagination`, `Meter` (a value against its limit:
`role="meter"`, an accent, warning or danger fill on the dark step of the same
tone, and an icon and a word for the warning and danger tones), `MeterState`
(that icon and word alone, nothing for the accent tone: a triangle for warning,
a circled exclamation mark for danger), `Sparkline` (the recent trend of a
value, always in the accent colour, drawn from `minPoints` values on),
`UsageMeter` (the one usage meter row: a label, a bar, the one primary figure,
the amounts, a tone and an optional trend, in three sizes: `row` for the Cgroup
section, the name and state word over the amounts, then the bar, the trend and
the figure; `fact` for a cell's Status row and `strip` for the Workbench
strip), `StateBadge` (a resource state, toned from
the state, "Not reported" when there is none) and `DriftBadge` (**Drift** or
**Unsyncable**, with ` (held)` for a held sync, and the reason in its tooltip
and accessible name). Their styles are in
`web/packages/console/src/components.css`, on tokens only. Every control is at
least `--target-min` (24px, 40px on touch screens) and shows the focus ring.
A row action (a list row's icon) is hidden until its row is hovered or holds
focus only where the device can hover; under `@media (hover: none)` it is
visible at rest and `--target-min` square.
The dev server's gallery, `/dev/components.html`, shows each one in its
states; `web/apps/local/tests/components.spec.mjs` checks them there. A scope
path stays on one line, losing its left end when it is too long, with the full
path as its title.

## Future work

Consider a paginated daemon inventory API if browser aggregation becomes too
costly for large installations.
