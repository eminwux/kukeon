# Local web server

Run `kuke serve` and open the printed URL (default `http://localhost:5129`).
The command runs in the foreground as your current user. Ctrl+C or SIGTERM
closes the HTTP listener and request-owned daemon connections; it does not stop
kukeond or workloads. The binary embeds all frontend assets and needs no Node.js
or external asset files at runtime.

On a systemd host the [installer](site/install/install-linux.md#web-ui-service)
runs the same command as `kuke-serve.service`, so the web UI is already on
`http://localhost:5129` after an install and after every reboot. The service
runs as the user who ran the installer through `sudo` (or as root), with the
`kukeon` group; `KUKE_SKIP_WEB_UI=1` skips it.

## Sign in

The UI asks for a user and password before it shows anything else. There is
one user, `root`, and its password is the `basic-auth` Secret `web-ui-admin` in
realm `kuke-system`. `sudo kuke init` creates that secret on a host that does not
have it yet, with a random 32-character token, and prints the login; the
installer prints it too. Print it again at any time:

```sh
kuke get secret web-ui-admin --realm kuke-system -o yaml
```

A host installed before the login existed has no `web-ui-admin` until
`sudo kuke init` runs once; until then a sign-in answers that it is not set up.
There is no rotation command: edit or re-create the secret to change the
password. Changing or deleting it (with `kuke apply`, `kuke delete secret`, or
the Secrets page) signs every browser out within five seconds.

Signing in sets a session cookie that lasts until **Sign out** or until the
password changes, and survives a `kuke serve` restart. Nothing is stored on the
server: **Sign out** clears the cookie in that browser only, and other browsers
stay signed in until the password changes. If the session ends while the UI is
open (any request answers 401), the UI returns to the sign-in screen and closes
its terminal connections. While the session is checked the screen shows only
the brand and "Checking session…"; the form appears once a sign-in is needed.
If kukeond cannot be reached, the sign-in screen says so and offers
**Retry**. The command that prints the password is one line with a **Copy**
button.

## Workbench and Manage

The UI has two main views that share one top bar. **Workbench** is where the
operator works in cell terminals: the terminal grid, a cell's screen (terminal
and details), its container pages, **New** and the full New cell form. **Manage** is everything
else: the Overview and every resource and administration page. The view
follows the URL and is never stored, so Back and Forward restore it with the
page. The top bar's **Workbench | Manage** switch marks the current side with
`aria-current`; **Workbench** opens the grid (`#/`) and **Manage** opens the
Overview (`#/resources`). At phone width the switch shows icons, which keep
their names for assistive technology. The kukeon logo, in the sidebar and on
the collapsed rail, always opens the grid. **New**, **Majordomo**,
**Refresh** and the user menu stay in the top bar in both views.
Switching views never detaches a terminal: every attached session stays
mounted while a Manage page is open.

The [Settings page](#settings) (`#/settings`) is a third view with its own
sidebar. On it neither side of the switch is current, and both still navigate.

`#/`, the empty hash, `#/workspace` without a cell scope and unparsable URLs
open the Workbench grid. `#/resources`, `#/administration` and `#/dashboard`
open the Overview. No earlier URL changed shape.

### Get started

On a new host the Workbench shows a **Get started** card above the grid: the
five steps from an installed host to a running agent. Each step's state is
derived from data the UI already reads, and nothing about it is stored in
kukeond.

The card is a checklist with one row per step: its title, then its state
(**To do**, **Recommended**, **Optional** or **Done**). Only the step to do
next is open, with its description and its action; its title is in the accent
colour. Any other row opens with a click, Enter or Space, which shows its
description and action. Which rows are open is not stored: when a step is done
in place, it folds to its **Done** line and the next step opens. Once the
**Log in** step is done, its line still names each harness's state (for
example "Claude logged in · Codex not logged in"), and opening it shows each
harness's **Log in again** and **Use a token**. On a narrow screen that line
is hidden. After a login started or chosen in the **Log in** row, the row stays
open while another harness has no login yet, also when that login completes
every required step (the card then does not fold to its one line), so the other
harness can be set up next, in either order. Closing the row, or **Hide
steps**, folds it as usual; it opens again with a click.

| Step                          | Kind        | Done when                                                                                                | Action                                                                                                                                                               |
| ----------------------------- | ----------- | -------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Initialize**                | required    | `GET /api/teams` lists the `kuke` and `default` teams.                                                   | **Initialize** (see [Initialize](#initialize)).                                                                                                                      |
| **Log in to Claude or Codex** | required    | A login identity of a harness connector is `logged in`, or a Secret tagged with one is stored (a token). | Per harness: **Log in to kukeon**, which opens the identity cell's terminal, **Use this host's login** when one is found, and **Use a token**, the connector's page. |
| **Set up Git and GitHub**     | recommended | A Secret tagged with the git connector, or with a connector whose token can serve git, is stored.        | **New Git identity**: the New identity wizard opened on the git connector, with its cards.                                                                           |
| **Enable majordomo**          | optional    | A [majordomo](#majordomo) cell exists.                                                                   | **Enable majordomo** opens the [Majordomo page](#majordomo-page).                                                                                                    |
| **Launch your first agent**   | required    | A cell exists whose Config was copied from an agent template (`kukeon.io/agent-template`).               | **New agent** opens the [Standalone agent](#standalone-agent) path.                                                                                                  |

Every action that opens another page brings the user back to Get started, so
they can keep going down the checklist: a login returns when its identity cell
ends, **New Git identity** once the identity is created (`#/identities/new?…&return=%2F`;
its **Back** and **Cancel** lead back too), and **Enable majordomo** once a
majordomo cell is enabled on the Majordomo page (`#/majordomo?return=%2F`),
with the side panel open on the new cell. Back on the card, the step to do
next is focused. A `return` value that is not a console route path (one not
starting with a single `/`) is ignored.

The step titles come from the connector catalog: a harness connector is one
with `harness`, and the git step names the git-delivered connector and every
connector that advertises `tokenForGit`. **Log in to kukeon** (#2008) first
makes the kukeon choice, `POST /api/teams/host-login` with mode `kukeon`, the
same change as `kuke team init --identity <harness>=kukeon`: majordomo then
shares the agent template's own login identity, `default-agent-<harness>-state`.
It then logs in to that identity, so the login it stores is the one majordomo
and every **Standalone agent** use; a refused choice starts no login and says
why. When a login is found in this host's home, **Use this host's login**
stands beside it, neither chosen, and once the host login is in use the row
says so and still offers **Log in to kukeon**, or **Use the kukeon login** when
the kukeon login already holds one. Before **Initialize** there is no template
and the step says so. While a login session runs the step offers **Open login session** and
the login identities are re-read every three seconds, so the step turns
**Done** when the identity cell ends.

The card's count is of the required steps ("2 of 3 required"). The card shows
until it is dismissed, also once every required step is done: it then folds to
one line that says "You are set up." and how many recommended or optional
steps are left, with **Show steps** to open the list again, where they stay
listed as **Recommended** and **Optional** until done. **Dismiss**
hides it. **Get started** in the [user menu](#layout-and-appearance) opens the
Workbench and shows the card again, and Settings → Profile → **Show Get
started** shows or hides it. The choice is one switch kept in this browser as
`kukeon-get-started` (`true` or `false`); a hidden card makes no requests.

### Initialize

**Initialize** is `kuke team init` from the browser (`POST /api/teams/init`):
`kuke serve` fetches the kukeon source with `git`, as the account running it,
and stores the `kuke` team, the `default` team, the initial `TeamDefaults` and
the kukeon Source. `kuke init`, which creates the daemon, stays a CLI and
installer step.

Every empty state that depends on those teams shows the button, with the
command as secondary text: the Get started card, the
[Majordomo page](#majordomo-page), the Teams list, **New Config** without Blueprints,
**Standalone agent** without templates, the Sources list, and the Health page's sweep
schedule. They share one run: while it is in progress each of them shows
**Initializing… fetching kukeon source**, and when it ends the inventory and
the catalog are re-read, so the page updates without a reload.

- **Already initialized** (409 `already_initialized`): the kuke team is
  stored. The prompt offers **Reapply**, the kuke team's
  [reapply route](#teams-http-api), which recomposes it from its stored
  declaration. Resetting a team (`kuke team init --force`) stays a CLI command.
- **git is not installed** (422 `git_missing`): the host running `kuke serve`
  has no `git`. Install it there and choose **Initialize** again.
- Any other failure (422 `team_failed`) shows the operation's own message; git
  output is never part of it.

### Workbench grid

The grid is one grid for the page, so twelve tiles fit a 1440×900 screen. A
tile has a fixed header: its name, state dot and unread dot on one line, and
its scope on the next. Below it are the last 8 non-blank rows of its terminal
screen as plain text on the terminal's surface, clipped on the right and never
wrapped (no colours, no terminal instance per tile), and a drift badge when the
cell has drift. A tile always opens the cell's terminal in the main view, also for a
cell that is in the [side panel](#docked-panel); the tile's **Show in side panel**
toggle (see [Panel cells](#panel-cells)) sits over its top-right corner. Above the tiles the grid has its own **Search grid** field and
**Group grid by** select, separate from the sidebar's: text typed in one list
never filters the other, and each list keeps its own grouping. Settings →
Profile → **Show search in grid** and **Show Group by in grid** (both on by
default) hide them; the row is not rendered when both are hidden. In the
default **Agent** [cell list style](#agents-and-instances) the grid has one
group per agent, headed by the agent glyph, the Config name, the instance
count and the roll-up state dot, with **Other cells** as the last group, and
no **Group grid by**. In **Default** style tiles are grouped by the grid's
[Group by](#group-by). A group heading spans the row only when the group has
more than one tile; a group of one names itself in its tile's header. Inside a section, cells that need attention (a state
other than Ready, or drift) come first, then scope order. A cell whose state has no live terminal, or whose screen cannot be
read (`screen_unavailable`), shows its state in place of the screen, as does a
tile whose first screen has not arrived yet. With no active cell the grid shows an empty state with **New**.

Thumbnails come from [`GET …/cells/{cell}/screenshot`](#read-only-api). The
grid reads them only while it is the current page and the browser tab is
visible, only for the tiles on screen, at Settings → Profile → **Thumbnail
refresh interval** (5 s by default; see [Settings](#settings)), with at most four
requests in flight; a tick is skipped while the previous pass is still
running, and cells in a state with no live terminal are never requested. A
failed refresh keeps the last screen and marks the tile **Stale**. A screenshot
does not attach and does not count against terminal connections.

#### Resource usage

The grid shows what the cells consume, from [`GET /api/usage`](#read-only-api),
without costing a tile row:

- **The usage strip**, one row high, labelled **All realms**: the memory and
  CPU of everything kukeon runs (`total`) against the host's capacity
  (`host`), each as a meter, a sparkline of the last 60 samples and a figure,
  such as `Memory 6.2 GiB / 31.3 GiB · 19%` and `CPU 3.4 / 16 CPU · 21%`. It
  includes the `kuke-system` realm and follows neither the grid's search nor
  its grouping. Its note reads "of this host" when `host.source` is `host`
  and "of kukeond's limit" when it is `cgroup`. As in the
  [Cgroup section](#cgroup-details), a meter turns to the warning tone from
  75% and to the danger tone from 90%, with an icon and **Near limit** or
  **At limit**; without a capacity the figure shows alone. The strip ends the
  row of **Search grid** and **Group grid by** when it fits there, and takes
  a row of its own below them otherwise. At narrow widths it wraps; it never
  scrolls sideways.
- **The figures on each tile**, right-aligned on the scope line in the muted
  text colour: `0.4 CPU · 312 MiB`. A long scope path loses its left end
  before the figures are cut. A warning mark precedes them when the cell's
  `tightest` container is at 75% or more of its memory limit, and a danger
  mark from 90%; its tooltip and accessible name say which container and how
  full, for example "build is at 92% of its 1 GiB memory limit". A cell
  missing from the response, or whose cgroup does not exist, shows no
  figures.

One request per interval serves the strip and every tile. The grid reads it
at the **Thumbnail refresh interval**, only while it is the current page and
the browser tab is visible; a tick is skipped while a read is in flight. A CPU
rate is the difference of two responses' `cpuUsageUsec` over the difference
of their `readAt`, so the first read shows memory alone: the strip's CPU reads
**Measuring…** and a tile's CPU figure joins on the second read, never showing
`0` first. The samples are kept in memory only. A failed read keeps the last
values, dimmed. If kukeond answers `daemon_outdated`, the strip and the
figures are not rendered and the grid stops asking until the page is
reloaded. Settings → Profile → **Show resource usage** (on by default) off
renders neither and makes no request.

### Cell sidebar (Workbench)

The Workbench sidebar lists every cell, `Stopped` and `Exited` ones included,
one line each: the name, its state dot and its unread dot. With Settings → Profile → **Show stopped cells in
sidebar** off (it is on by default) it lists **active** cells only: every cell
whose state is not `Stopped` or `Exited`. Failed, Error, Degraded, Pending and
Unknown cells stay listed because they need a look, and the open cell is
always listed whatever its state. When cells are hidden, **Stopped · N** under
the list opens `#/cells?state=inactive`, the Cells table filtered to stopped or
exited cells; with the switch on nothing is hidden, so the sidebar shows no
such link. The grid always lists active cells only, and its own **Stopped · N**
link stays. Each list (a group, an agent's instances, Other cells) shows the
scope most of its cells share once, above its rows, and a row shows its own
scope only when it differs; a group heading carries its count and roll-up
state dot. The link's tooltip and accessible name always carry the full
scope. Settings → Profile → **Show cell scope in sidebar** hides the scope,
and **Show terminal status in sidebar** hides each cell's terminal glyph; the
state dot and the drift badge stay. Select a cell to open its
terminal, status, overview, and containers.

The sidebar's **Search cells** field and **Group by** select are hidden until
**Show search in sidebar** and **Show Group by in sidebar** are switched on in
Settings → Profile. Search matches the cell name or any part of its realm,
space, and stack scope, and filters the sidebar only; the grid has its own.
While a search field is hidden no search applies to that list, and hiding it
clears the typed query.

#### Agents and instances

An **agent** is one Config, and an **instance** is one cell created from it. A
cell's Config is its `spec.provenance` binding when it has one, otherwise its
realm plus the value of its `kukeon.io/config` label; the realm is part of that
identity because the label stores only the Config name. Both ways of naming one
Config in one realm are the same agent. Two Configs of the same name in
different realms are two agents, each showing its realm.

Settings → Profile → **Cell list style** chooses how the sidebar, the collapsed
rail and the grid list cells. **Agent**, the default, lists agents and their
instances; **Default** lists the cells flat or by [Group by](#group-by). Which
cells are listed is the same in both: in the sidebar and the rail every cell,
or with **Show stopped cells in sidebar** off active cells plus the open cell;
in the grid active cells.

In agent style the sidebar shows, under **Agents**, one row per agent with the
agent glyph, the Config name, the instance count and one roll-up state dot: the
state of the first instance that needs attention, otherwise of the first
instance. When the agent has an active instance its `Stopped` and `Exited`
instances are left out of the roll-up, so an agent with one Ready and one
Stopped instance shows Ready. A row with two or more instances expands and collapses, and the
collapsed state is stored in this browser; its instances are the indented rows
below it. A row with exactly one instance is a link that opens that cell. A
collapsed row is marked when it holds the open cell. Cells created from no
Config come last under **Other cells**. Search lists the agents with a matching
instance and only their matching instances. The hierarchy is the grouping, so
neither list offers a Group by in this style.

With Settings → Profile → **Group agents by team** on (the default), the
sidebar lists the agents under one collapsible heading per team, sorted by
name, then **No team**, then **Other cells**. An agent's team is its Config's
`kukeon.io/team` label, else its `kukeon.io/agent-team` annotation (a New agent
copy names its team there), so a New agent copy of the `default` team is
listed under `default`. A team heading shows its agent count; a collapsed one is
marked when it holds the open cell or an agent with unread output, and its
collapsed state is stored in this browser with the agents' (under
`kukeon-cell-collapsed-groups`). Search lists only the teams with a matching
agent. Switched off, or in **Default** style, the agents are one list under
**Agents**. The collapsed rail and the grid are not grouped by team. On narrow screens, open the sidebar with the menu button; it shows
the sidebar of the current view, and selection closes it.

### Unread terminal output

A cell whose terminal produced output you have not seen is marked, like an
unread message: in the sidebar its name is bold and an accent dot follows it;
an agent row is marked when any of its instances is, collapsed or not; on the
collapsed rail the cell dot, and the agent glyph, get an accent ring; on the
grid the tile shows an **Unread** badge. The accessible name of each marked
link gains ", unread output". The dot, the rail ring and the agent glyph's ring
pulse softly (a slow opacity or ring fade that never drops out of sight); with
`prefers-reduced-motion: reduce` they stay still. The mark is a shape as well as
a colour, so it never depends on motion alone. It works
for terminals this browser is attached to in the background and for terminals
nobody is attached to.

The unit is the cell's default terminal, the container its thumbnail shows. The
browser keeps one read marker per cell in local storage
(`kukeon-terminal-seen`, `{ [cellKey]: { startedAt, bytes } }`, cellKey the
JSON scope): the terminal run and how many of its output bytes you have seen.
Nothing is stored in kukeond, and read state is not shared across browsers.
Against each [activity reading](#read-only-api):

- A cell this browser has never observed starts as read, so the first load
  after the upgrade marks nothing.
- The same `startedAt`: the unread bytes are `bytesOut` minus the marker.
- A different `startedAt` means the terminal restarted: all output of the new
  run is unread.
- A cell reported `unavailable` (any value) is not marked, and its marker is
  kept.

A cell is **being read** while the browser tab is visible and its attached
session is shown in the main cell screen, or is the active tab of the open
[side panel](#docked-panel); more than one cell can be read at once, one per
view. Every reading of a cell being read moves its marker to `bytesOut`, and it
is never marked. Leaving it in every view that showed it (another page or cell,
closing the panel, switching the panel's tab, removing the cell from the panel,
or hiding the tab) reads it once more and moves the marker, so output seen in
the last seconds before leaving is not reported as unread. That reading is
the one activity request made outside the Workbench or while the tab is hidden.
Markers of cells no longer in the inventory are removed when a complete
inventory loads, and other tabs of the same browser pick up marker changes at
once.

By default a cell is marked on its first new unread byte. Raw bytes are not
messages, though: an agent TUI redraws while it works, and typed input is
echoed. Settings → Profile → **Mark unread after quiet for** (Off by default;
1, 3, 5 or 10 s) marks a cell only once its unread output has gone quiet, when
the terminal has produced nothing for that long; while output keeps arriving
the cell is not marked.

The browser asks for the activity of the active cells and the open cell,
whether or not the sidebar lists stopped cells (a stopped cell has no
terminal), in one request of up to 100 cells, at once and then at Settings → Profile → **Unread
check interval** (2 s by default), while the Workbench is the current view and
the tab is visible; a tick is skipped while a request is in flight, so a slow
daemon stretches the interval instead of piling up requests. That one poll
feeds the sidebar, the collapsed rail and the grid tile badges. No request is
made on Manage or Settings pages.

With Settings → Profile → **Show unread bytes** on, each mark also shows the
amount of unread output (`1.2 KiB`): after the dot in a sidebar row, the sum of
its marked instances on an agent row, and **Unread · 1.2 KiB** on a tile. The
rail shows no number; its tooltips and accessible names carry the amount, and
every accessible name reads ", 1.2 KiB unread output". The amount is raw PTY
bytes since the marker, escape sequences and redraws included, so it is a size
hint, not a character count. A cell that is not marked shows no amount.

Cells started before the upgrade run a terminal without the activity counters
and report `unsupported`: they are never marked until they are restarted.

### Manage sidebar

On a Manage page the sidebar is one flat list, the **Manage navigation**:
Overview, Realms, Spaces, Stacks, Cells, Blueprints, Configs, Volumes, Secrets,
Identities, Teams, Majordomo, Sources, Images and Daemon. The current page's link is marked: the
kind's link on its list and detail pages, Realms, Spaces and Stacks on New
realm, New space and New stack, Blueprints on New blueprint, Configs
on New Config, Volumes on New volume, Secrets on New secret, Identities on its identity forms, Teams on New team and on a team's Edit
team and Export screens, Daemon on its Status, Health, Logs and Connectors tabs. No page has a horizontal
navigation row. The breadcrumb root is **Overview** on Manage pages and
**Workbench** on Workbench pages.

The Overview (`#/resources`) leads with the cells needing attention and the
cell summary, then one row of equal tiles — cells, realms, spaces, stacks and a **Health** tile: the
time of the newest stored sweep report and its number of findings, **No report
yet**, or **Unavailable** when the list cannot be read; it opens the Daemon
page's Health tab. The **Manage** side of the switch shows a dot, with the
reasons in its accessible name and tooltip, when the daemon is unreachable or
permission is denied, when the web and daemon versions differ, or when the
newest report has findings and has not been shown on the Health tab in this
browser. Showing the newest report on the Health tab clears that reason; the
last report id shown is stored under `kukeon-health-seen`, in this browser only.

### Sidebar layout

Both sidebars carry the **Connected** section. On
wider screens, the sidebar's collapse button reduces it to an icon rail with
the kukeon mark, an expand button, in Workbench one state
dot per cell the sidebar lists (named by its full scope and state; see **Show
stopped cells in sidebar**), and the connection dot. In [agent style](#agents-and-instances) each agent is its glyph, coloured
by the roll-up state and named by the agent and its instance count, followed by
its instance dots; an agent with one instance is only its glyph, which opens
that cell. A divider separates the agents, and the dots of the other cells come
last. The Manage and Settings rails have no per-kind icons; collapsing there
only gives the width back.
Drag the sidebar's right edge, or focus it and use the arrow keys, Home, or
End, to resize it within fixed bounds. The collapsed state and width are shared
by both views and stored only in this browser. The **Connected** section shows
the `web` (`kuke serve`) and `daemon` (kukeond) versions; a warning icon appears
when both are known and differ. An unreachable daemon shows `daemon unknown`.
`GET /api/connection` returns `endpoint`, `version`, and, when kukeond answers
its version ping, `daemonVersion`.

#### Group by

In **Default** cell list style the sidebar and the grid are each grouped by a
label key found in cell metadata; cells without a value appear under
**Ungrouped**. Both use Settings → Profile → **Default Group by**, which starts
at `kukeon.io/config`, until a grouping is picked in that list's own select:
the sidebar's choice is stored under `kukeon-cell-grouping` and the grid's
under `kukeon-grid-grouping`, **None** included, and a hidden select keeps its
list grouped. Changing **Default Group by** clears both choices, so the new
default shows in both lists at once. The
controller-managed identity keys (`realm.kukeon.io`, `space.kukeon.io`,
`stack.kukeon.io`, `cell.kukeon.io`, …) are left out, because they repeat the
scope or are unique per cell; a key of that kind stays listed only while it is
the stored selection. **Default Group by** offers **None** and the same keys
over every cell in the inventory, stopped ones included, and always
`kukeon.io/config` and its current value. A cell that is out of sync with its Config shows a
**Drift** badge after its state, and a cell whose Config cannot be rendered an
**Unsyncable** one; a cell whose sync is held (**Sync hold**, under
[New agent](#new-agent)) adds ` (held)` to either. Group
headers expand and collapse. The sidebar initially shows 25 groups and 100 cells
per group, with controls to reveal more. The selected key and collapsed groups are stored only in
this browser. If inventory becomes unavailable, retained cells are marked stale.

The **Spaces** table has a **CIDR** column: each Space's subnet, read through
`GET …/spaces/{space}/network` (a Space document carries no CIDR) for the rows on
the current page only, at most six requests at a time. An allocated subnet, a
legacy conflist subnet (**(legacy conflist)**), an unallocated one (**Not
allocated**) and a failed read (**Unavailable**, with the error as its tooltip)
render differently; a failed read never breaks the table. In the **Cells** table,
a cell a schedule created carries a **Scheduled** badge beside its state, and a
**State** filter offers **All states**, **Active**, **Stopped or exited**, then
each state present; `?state=` (`active`, `inactive` or a state name)
preselects it. Beside it a **Sync** filter, in the drift badge's wording,
offers **All**, **In sync** (neither badge), **Drift** (`status.outOfSync`) and
**Unsyncable** (`status.outOfSyncError`; a cell with both shows and matches
only Unsyncable); `?sync=` (`in-sync`, `drift` or `unsyncable`; `unknown`, the
value before Unsyncable, is a legacy alias of `unsyncable`) preselects it, and
another value reads as All. Like the other filters it combines with
Search, Realm and State and returns to the first page. Starting a cell
re-renders it from its Config, so to re-sync every drifted cell pick
**Drift**, check the header box (it selects every matching cell on every page)
and choose **Restart**: one batch, with `kuke-system` cells skipped as for any
bulk action.

A cell page has, in order, **Status**, **Containers** and **Config**, which
show without scrolling at 1440×900, then the **Network** and **Cgroup**
disclosures, then **Identity**.

**Status** is one row of seven facts that render in every state, so the row
never changes shape as its reads arrive:

- **State**, the cell's state badge.
- **Sync**: **No drift reported** for a cell with a `kukeon.io/config` label
  and no drift, the **Drift** or **Unsyncable** badge (with ` (held)`)
  otherwise, and **No Config** for a cell not created from one. The daemon
  leaves `status.outOfSync` unset both after a drift check that found nothing
  and before the first check, so the page does not claim "In sync".
- **Containers**: "N of M ready" from the cell document's
  `status.containers[]`, with "K failed" and "K restarts" under it when either
  is above zero.
- **IP address** — the IPv4 CNI assigned to the cell's root container, which owns
  the network namespace the other containers join, with that container's name
  under it; without one, **No address** and why: **Not running (assigned at
  start)**, **Uses the host's addresses** (a host-network cell) or **Unknown:
  kukeond has no address on record for this cell**; **Loading…** until the
  first read. A failed read is **Unavailable** with **the network read
  failed** under it, as visible text, never the last address. The page makes
  one `GET …/cells/{cell}/network` request per refresh, shared by this fact and
  the Network section; the terminal view makes none.
- **Memory**, **CPU** and **PIDs**, from `memory.current` against
  `memory.max`, the CPU rate against `cpu.max` and `pids.current` against
  `pids.max`. With a limit, the percentage (rounded down, so a shown 75% is
  always **Near limit**), a bar and "1.63 of 2 GiB", "0.42 of 2 CPU" or
  "212 of 256", with the warning and danger states of the Cgroup section. With
  no limit, the figure and **No limit** (for memory, "No limit · peak 16.9
  GiB" when the kernel reports a peak). **Loading…** before the first read,
  **Measuring…** for CPU until two reads exist, **No processes** for a cgroup
  with no process in it or no cgroup at all, and the last values (**No
  processes** included), muted and marked **Stale**, after a failed read. Memory adds "N OOM kills" with a
  danger icon when `memory.events` counts any. The page makes one
  `GET …/cells/{cell}/cgroup` request per refresh and per 5-second poll,
  shared by these facts and the Cgroup section; the terminal view makes none.

Under the row: **Cgroup not ready** when the cell's cgroup is not ready, the
status reason and message, **This cell is Failed** with **Ask majordomo**, and
the drift notice: a warning notice titled **Drift: out of sync with its
Config** or **Unsyncable: the Config cannot be rendered** (with ` (held)`),
the reason, and **Show diff** where a diff exists, which opens the diff below
the notice.

**Containers** is a table of the cell's containers, from
`GET …/cells/{cell}/containers` and the cell document's observations:
**Container** (a link to its page), **Role** (**Root container**, or
**Workload** and whether it is attachable), **Image**, **State** (with the
exit code and signal of a finished container), **Restarts** (**Not
reported** from a daemon that does not report it), **Last change** ("Started
…" or "Finished …") and the row's **View document** link. A cell with none
says "This cell has no containers."

**Config** starts with how the cell changes: for a cell created from a
Config, "A cell cannot be edited. Change this cell through its Config, then
restart it." with a link to the Config, and, while the cell is out of sync,
that a restart applies the change; for a cell without a Config, that it cannot
be changed. Then:

- **Created from**, the Config, the agent's display name and **Rename agent**;
  "Not created from a Config" otherwise.
- **Sync**, the hold toggle, on a cell with a `kukeon.io/config` label.
- **Schedule**, for a cell a schedule created (label `kukeon.io/schedule`) or a
  cell of a scheduled Config — "Scheduled run of `<config>`, fired `<time>`",
  where the fire time is read from the `<config>-<unix seconds>` name, and the
  Config's cron, next fire and last fire, linking to the Config.

**Identity**, with **View document** in its heading, has **Name** (with the
display name or "Listed as" label and **Rename cell**), **Scope**, **Kind**
("Cell · v1beta1"), **Created** (and when it was updated) and **Labels**: the
operator's labels as tags that wrap, and the controller-managed keys
(`cell.kukeon.io`, `realm.kukeon.io`, …, the keys Group by leaves out) folded
behind a "N scope labels" button that shows them in place.

The toolbar's **New** button opens a chooser with **Standalone agent**, **Team
agent** and **Shell** (see [New](#new)). The full form behind it, **New cell**
(`#/new-cell`), has **From Config** and **Manual** methods, a segmented switch.
Config creation uses the selected CellConfig and its referenced Blueprint;
manual creation exposes Cell and Container authorable fields in Basic and
Advanced sections. Both methods end with **Start the cell** and **Attach a
terminal** (both ticked by default), then one action row: **Create cell**, the
one primary action, then **Preview cell**. Create needs no preview.
A preview is optional and opens in its own **Preview** panel, marked _Not
created yet_, with a summary (name, scope, containers, images, connectors) and
the complete Cell document in a collapsed **Full preview (JSON)** disclosure;
any input change removes it. Cells appear in the sidebar immediately. With both
options ticked and an attachable workload present, the UI opens the cell
terminal, which attaches when the cell is ready; otherwise it opens the cell's
read page and no terminal session is opened. Unticking **Start the cell**
creates the cell stopped. Switching cells preserves each cell's
terminal tab and attachment up to the connection limit; it does not stop a
workload. A lost browser connection does not guarantee that process or terminal
state can be restored.

## Cell lifecycle actions

The cell toolbar beside the title has two groups with a separator: the
session group (view switch, container, Attach or Detach, Replay, Exec, Show in
side panel, Expand, Ask majordomo) and the lifecycle group (Start or Stop,
Restart and **More actions**). Stop is neutral; red appears at its
confirmation and on the destructive actions in **More actions**. A stopped
cell has one **Start**, labelled, in the terminal's notice. **More actions** contains Kill under **Operations**
and Delete and Purge under **Destructive actions**. When the toolbar is too
narrow for both groups — at 390px, or beside a docked side panel — it keeps
the title, the container, Start or Stop and **More actions**, and the menu
lists the rest under **Session**. Each action shows the full realm / space / stack / cell target
and requires a confirmation step. The UI prevents duplicate actions for the
same cell, while the server serializes all lifecycle actions for that scoped
cell and kukeond remains authoritative for validation and state.

- **Kill** immediately terminates the cell's containers and marks the cell
  Stopped. Cell metadata remains. The affected terminal sessions are marked
  interrupted; unrelated cells' sessions stay attached.
- **Delete** asks kukeond to remove the cell containers, cgroup, and metadata
  under normal daemon validation. It does not run Purge's broader cleanup.
  Delete is shown as complete only when cell metadata and cgroup removal are
  confirmed; partial or ambiguous results trigger a scoped daemon read and an
  inventory refresh.
- **Purge** asks kukeond for comprehensive cleanup and requires typing the full
  scoped cell identity before submission. The dialog does not offer `--force`
  or `--cascade` for a cell: the current cell purge implementation only records
  `--force` without bypassing controller validation, and accepts `--cascade`
  without applying recursive cleanup because cells are leaf resources. The
  request still sends both, off. The result reports the daemon-reported
  cleanup items. When purge
  is partial, the `Deleted` list is a cleanup plan and does not prove that each
  listed item was removed; use the success flag and refreshed inventory to
  distinguish completion from attempted cleanup.

Delete and Purge remove the cell from the sidebar and close its terminal tabs
only after kukeond reports metadata deletion or a fresh scoped read confirms
that the cell is absent. If the HTTP response is lost, the UI refreshes state
and reports uncertainty instead of treating the request as failed or successful.
Permission errors, daemon rejections, and partial cleanup leave the cell visible
when kukeond still reports it. Refresh inventory before retrying an action with
an unknown outcome.

## Create and edit realms, spaces, and stacks

The Realms, Spaces and Stacks lists each have one button in their heading:
**New realm** (`#/new-realm`), **New space** (`#/new-space`) and **New stack**
(`#/new-stack`). A Space asks for its Realm, a Stack for its Realm and Space,
and each asks for a name: lower-case letters and digits, with `-` only between
them. When the list is narrowed to a parent, by its scope or its Realm filter,
the button carries it and the form starts with it
(`#/new-stack?parent=["default","web"]`, URL-encoded). A name the parent already
has is refused, nothing is written, and the form links to the existing page.
After the create, the new Realm's, Space's or Stack's page opens. The documents
sent are the ones `kuke create realm|space|stack` sends.

A Realm's **Advanced** section sets its containerd namespace. Left empty, it is
the realm name plus the instance suffix (`dev` gets `dev.kukeon.io` on the
default instance). kukeond refuses a namespace containerd does not accept and one
that belongs to another realm, and writes nothing: deleting or purging a realm
removes every container and image in its namespace.

**Edit document**, on the page (`?edit=1`) or from the row, works as it does for
a [Blueprint](#blueprints-configs-volumes-and-secrets): the stored document as
YAML, without its status, **Review changes**, then **Apply**. kukeond decides
what an edit may change:

| Kind  | Can change                                                         | Cannot change                         |
| ----- | ------------------------------------------------------------------ | ------------------------------------- |
| Realm | Labels, `spec.defaults`, `spec.images`, `spec.registryCredentials` | Name, `spec.namespace`                |
| Space | Labels, `spec.defaults`, `spec.network.egress`                     | Name, `spec.realmId`, `cniConfigPath` |
| Stack | Labels, `spec.id`, `spec.defaults`                                 | Name, `spec.realmId`, `spec.spaceId`  |

A refused change is shown as it was answered and the edited text is kept. Labels
kukeond manages (`*.kukeon.io`) stay when an edit leaves them out. A Realm's
`spec.registryCredentials` names Secrets and never holds a token.

To change a Space's egress rules, edit `spec.network.egress`:

```yaml
spec:
  realmId: default
  network:
    egress:
      default: deny
      allow:
        - host: example.com
          ports: [443]
```

kukeond rebuilds the Space's egress chain when the document is applied, so a
removed rule or a change from `allow` to `deny` takes effect at once. Removing
`spec.network` allows all egress.

The routes, each under the same Host/Origin and session checks as every other
route:

| Route                                                              | Body                       | Daemon call      |
| ------------------------------------------------------------------ | -------------------------- | ---------------- |
| `POST /api/realms`                                                 | `{ "name", "namespace"? }` | `CreateRealm`    |
| `POST /api/realms/{realm}/spaces`                                  | `{ "name" }`               | `CreateSpace`    |
| `POST /api/realms/{realm}/spaces/{space}/stacks`                   | `{ "name" }`               | `CreateStack`    |
| `GET …/document` after a realm, space or stack path (three routes) | —                          | `Get…`           |
| `POST …/apply` after a realm, space or stack path (three routes)   | `{ "document" }`           | `ApplyDocuments` |

The paths are `/api/realms/{realm}`, `/api/realms/{realm}/spaces/{space}` and
`/api/realms/{realm}/spaces/{space}/stacks/{stack}`.

A create requires `Content-Type: application/json` with exactly one JSON object
of at most 1 KiB; unknown fields and invalid names are refused with
`invalid_request` (400). A parent that does not exist returns `not_found` (404),
and a name it already has `already_exists` (409). Both are checked before the
write, not atomically with it. Another realm's namespace returns `in_use` (409)
and an invalid one `invalid_request` (400). Success returns `scope`, the new
path as a list, and `created`, which is `false` when another write stored the
name in between.

Document and apply answer like the [catalog routes](#catalog-http-api). Apply
refuses a document whose kind, name or parent is not the route's (400) and a
scope that is not stored (404), so it never creates one; a change kukeond
refuses returns `document_refused` (422) with its message unchanged. Create and
apply return `operation_in_progress` (409) while an action that overlaps them
runs, as [Delete and Purge](#realm-space-and-stack-delete-and-purge) do.

## Realm, space, and stack Delete and Purge

Rows in the Realms, Spaces, and Stacks tables carry **Delete** and **Purge**
icons, and each realm, space and stack page has the same two buttons, matching
`kuke delete|purge realm|space|stack`. Each opens a confirmation that names the exact target and the child counts already in the
inventory. It also offers `--cascade` and `--force`, both unchecked. Delete
requires an acknowledgment checkbox. Purge requires typing the full scope.
Without `--cascade` or `--force`, kukeond refuses to remove a parent that has
children. The UI shows that refusal verbatim, with a hint to enable cascade,
and nothing changes.

The `kuke-system` realm has no Delete or Purge on its row or its page, and the
page says why. For spaces and stacks
inside `kuke-system`, the confirmation warns that the action can stop kukeond
and disconnect the UI, and that `kuke init` recovers it.

After the request, the UI reads the target again. Terminal tabs of cells under
the target close only when that read confirms the target is gone. The inventory
is then refreshed. Rows, their descendants, and sidebar cells disappear only
when the refreshed read omits them. A partial result is reported as incomplete
and lists the daemon's `deleted`/`purged` items. Once the target is confirmed
gone, its own page opens the kind's list, and a page of something inside it
opens the Workbench; any other page stays.

The JSON POST endpoints take an optional body `{ "force": false, "cascade": false }`
(`Content-Type: application/json`; omitted fields default to `false`):

| Path                                                                | Daemon call                  |
| ------------------------------------------------------------------- | ---------------------------- |
| `/api/realms/{realm}/{delete\|purge}`                               | `DeleteRealm` / `PurgeRealm` |
| `/api/realms/{realm}/spaces/{space}/{delete\|purge}`                | `DeleteSpace` / `PurgeSpace` |
| `/api/realms/{realm}/spaces/{space}/stacks/{stack}/{delete\|purge}` | `DeleteStack` / `PurgeStack` |

A response contains `action`, `force`, `cascade`, the affected document, and
the daemon result fields: `deleted`, plus `purged`, `metadataDeleted`,
`cgroupDeleted`, `purgeSucceeded`, `realmDeleted`, `cniNetworkDeleted`, or
`containerdNamespaceDeleted` where the daemon reports them. A child refusal
returns `has_dependencies` (409). An action whose scope overlaps one already
running returns `operation_in_progress` (409). An overlap is the same target,
an ancestor, or a descendant. These routes use the same Host/Origin checks as
every other route.

Open **Manage** for the Overview and the [Manage navigation](#manage-sidebar).
The Overview leads with **Needs attention**: every cell that is not Ready, and every Ready
cell that is out of sync with its Config (Drift) or Unsyncable (its Config
cannot be rendered), with the reason. The cell count and daemon-reported cell states follow, then the realm,
space and stack counts and the Health card. Containers are reached through
their cell details. Select a resource kind to open its list across scopes.
Lists show name, reported state, and parent scope. Search by name or scope, filter
by realm, and use the paging controls for collections larger than 25 entries.

Select a resource name to open its overview. Choose **View document** in a list
row or overview to inspect its JSON document. Cell and container responses omit environment values; cell responses also omit materialization parameters and environment overrides.
Documents are not displayed automatically. A cell overview also lists its
containers; their overviews and documents include daemon runtime status.
Cell overviews include status cards for state, reported cgroup readiness, and
container observations, plus daemon reason/message and configuration-divergence
warnings. Container rows use the states reported in the cell's observations;
missing observations show **Not reported**. Container detail status cards show
state, restart count, valid timestamps, and repository/setup-stage outcomes.
Exit codes appear only for terminal states with a reported finish time. State
badges use text and color, and retained observations are marked stale on failure.
Documents remain available through **View document**.

Breadcrumbs link to parent resources. Overview links open a child list narrowed
to the selected scope, with **Clear scope** to return to all entries. URLs retain
the selected list, scope, resource, and document mode. Browser Back/Forward works,
and existing hierarchy bookmarks open the corresponding resource overview.

**Refresh** reloads the inventory and current detail. The shared inventory also
refreshes each minute while the browser tab is visible. Switching cells fetches
only the selected detail and container list. Administration counts are based
on daemon list calls with bounded concurrency. A failed scope read produces an
**Incomplete inventory** warning and counts exclude inaccessible resources. When
a refresh fails after a successful load, the prior inventory stays visible with a
**Stale inventory** warning; retained detail documents have their own stale notice.
Loading, empty collections, and searches with no matches have distinct messages.

The sidebar's footer is one line: the daemon state and an info button.
**Connected** means the root realm request reached kukeond; it does not assert
that every scope, subsystem, or workload is healthy. Scoped failures separately
mark inventory incomplete. **Unavailable** or **Permission denied** describe a
failed root request; the Workbench then shows one notice with the cause and
**Try again**, other pages keep the top bar's inventory indicator, and the
footer shows no error text. The info button opens the daemon
socket, the **web** (`kuke serve`) and **daemon** (kukeond) versions from
`/api/connection`, and a link to [Daemon health](#daemon-health). The inventory
shows when it was refreshed only when a refresh fails (the top bar's inventory
warning).

## Daemon health

**Manage → Daemon** has four tabs: **Status** (`#/daemon`), **Health**
(`#/daemon/health`, the [sweep reports](#health-page)), **Logs**
(`#/daemon/logs`) and **Connectors** (`#/daemon/connectors`). The page is
titled **Daemon** on every tab (a connector's own page is titled with the
connector). The Status tab checks connectivity to kukeond by sending a
ping over the selected socket with the server's permissions. It shows:

- **Connectivity**: **Reachable**, **Unavailable** (no socket, connection
  refused, or no answer within five seconds), **Permission denied** (the server
  cannot open the socket), **Daemon outdated**, or **Check failed** (kukeond
  answered but reported an error). Each failure includes the error and a fix.
- **kukeond version** as reported by the daemon (not the `kuke serve` build),
  and a note when the two differ.
- The selected **Socket**, **Last checked** time, and response time.

- **Inventory refreshed**: when the resource inventory was last read. This is
  separate from the health check.

These are one list of facts; a version string is never broken across lines.

**Check again** repeats the check, as does the toolbar **Refresh**. A reachable
daemon does not mean cells, containers, cgroups, networking, or other
subsystems are healthy. To check those, review cell states in **Overview**,
read the [daemon logs](#daemon-logs), open the [Health tab](#health-page), or
run `kuke health`.

## Majordomo

Majordomo is the kuke team's own assistant (role `majordomo`, applied by
`kuke team init`). The web UI gives it a permanent place instead of a chat
window: its interactive session is an ordinary terminal attach, so it works the
same for Claude, Codex and OpenCode, and the harness's own login and permission
prompts appear in the panel unchanged.

The UI finds majordomo by label, never by name: configs and cells labelled
`kukeon.io/team: kuke` and `kukeon.io/role: majordomo`, without a
`kukeon.io/task` label. A project team named `kukeon` (kukeon's own) is not
majordomo, even if it selects that role.

### Majordomo page

**Manage → Majordomo** (`#/majordomo`, after **Teams** in the Manage sidebar)
is where majordomo is set up. The side panel holds its cells but no longer
sets it up, and the sidebar has no Majordomo entry.

The page lists every interactive majordomo Config, one row each:

- **Config**: the Config's name, linked to its page.
- **Harness**: the `kukeon.io/harness` label, or "—" for a Config rendered
  before the label existed.
- **Harness login**: see [Harness login](#harness-login).
- **Cells**: each majordomo cell created from the Config, linked to its cell
  screen, with its state. A cell that is not running has **Start**. Each cell
  has the **Show in side panel** toggle (see [Panel cells](#panel-cells)),
  pressed while the cell is in the side panel. A Config without a cell reads
  **Not enabled**, with **Enable**.

**Enable** creates a cell from the Config, through the same
create-from-config requests as [Create a Cell](#create-a-cell), and starts it.
The first majordomo cell is named `majordomo`; a later one is named after its
Config. The new cell joins the side panel as its active tab, and the panel
opens. If creation fails, the row shows kukeond's error, which names the
missing prerequisite (for example a secret that does not exist), and nothing
is created. If the start fails after creation, the row shows the new cell
with its state, the error and **Start**. A majordomo cell whose Config is no
longer listed gets a row of its own, **Config not found**.

When the Config's harness has both kinds of login (#2008), the kukeon login
(`default-agent-<harness>-state`, holding a login) and this host's login
identity (linked, not known to be empty), the row offers **<Harness> login**
before **Enable**: **The kukeon login** is preselected and **This host's
login** can be picked instead. The picked login is the new cell's, for that
cell only: it is sent as the create-from-config `connectors` pick when it is
not the Config's own, and **Enable** then asks nothing about logging in. With
one kind of login nothing is offered.

With no majordomo Config the page says majordomo is not installed and offers
[**Initialize**](#initialize), with `kuke team init` as the command to run on
the host instead. While the Configs load the page says so, and a failed read
shows the error. Majordomo's health sweeps run from their own Configs, which
the page leaves to [Daemon › Health](#health-page) and links to.

Opened with a page to return to (`#/majordomo?return=<route path>`, as
[Get started](#get-started)'s **Enable majordomo** opens it), a successful
**Enable** goes back to that page, with the side panel open on the new cell; a
**Log in** from the page then returns to the same link.

`#/majordomo` shadows the historical short link to a realm named `majordomo`,
as `#/teams` and `#/sources` do; `#/resource/majordomo` still opens such a
realm.

### Panel tabs

Every interactive majordomo cell is in the panel by default — one created by
hand from another harness Config as well — and any other cell can be added (see
[Panel cells](#panel-cells)). With more than one cell, or one that is not a
majordomo cell, the panel shows one tab per cell under its header with a state
dot: a majordomo cell is labelled with the Config it came from (by cell name
when two cells share a Config), any other cell with its name; the full scope is
the tooltip. Arrow keys, `Home` and `End` move between tabs, and focus stays on
the tab rather than moving into the terminal. Majordomo cells come first,
ordered by creation time, then scope; added cells follow in the order added.
The active tab is stored in this browser (`kukeon-majordomo-active`) and changes
only when you change it: another cell appearing, starting or sorting first never
takes the panel. If the active cell is gone from the panel, the panel falls back
to the first Ready one. Switching tabs detaches nothing: a tab's session
attaches the first time it is shown and stays attached afterwards. No limit is
enforced; the layout is designed for four tabs, and more wrap.

### Harness login

A majordomo Config whose harness keeps its login in a state volume reports that
login in `status.connectors` (`login.state`). The
[Majordomo page](#majordomo-page) shows it as a status line in the Config's
row: **Claude: logged in** or **Claude: not logged in**. A Config on a token
method, or one that reports no login, shows "—".

- **Log in**, shown while the login is empty, starts the identity cell of the
  majordomo state volume (`POST /api/connectors/{connector}/login`) and opens
  its terminal in the main view; the panel stays docked. When the identity cell
  ends, the login screen returns to the Majordomo page and the Configs are
  re-read, so the line follows. While the line stays on screen during the
  session, the button reads **Open login session** and the login identities
  are re-read every three seconds.
- **Enable** on a Config whose login is empty asks first: the same line and
  **Log in**, with **Continue anyway**, which creates and starts the cell as
  usual. Its harness then asks for the login in majordomo's terminal.

Majordomo shares the agent template's login once the kukeon choice is made
(**Log in to kukeon** in Get started, or `kuke team init --identity
<harness>=kukeon`), or this host's login once the host choice is: logging in
once per harness then logs majordomo in too, and **Enable** asks nothing. With
`standalone`, majordomo keeps its own login identity, and logging in for agents
does not log it in.

### Docked panel

The **Side panel** docks on the right of every page. Open it from the top bar's
**Show side panel** button, which reads **Hide side panel** and is pressed while
the panel is open. The panel's header reads **Side panel**; its own controls are
**Collapse side panel** and **Resize side panel**. With no cell in it the panel
says it holds no terminals and offers **Add cell**; while no majordomo cell
exists it also links to the [Majordomo page](#majordomo-page).

- **Collapsing does not detach.** The terminal session stays connected while
  the panel is hidden and across every navigation, so each panel cell's screen
  is as you left it. Closing the browser tab ends the attach, not the cell.
- **Resize** by dragging the panel's left edge, or focus it and use the arrow
  keys (`Home`/`End` for the widest and narrowest). The width is remembered.
- **Connection state** is shown in the panel header. When the connection drops,
  **Reconnect** attaches again in one click. **Detach** closes the session
  until you reconnect.

A cell in the panel also opens in the main view: its terminal screen
(`#/workspace/…/<cell>`) behaves like any other cell's, with its terminal, logs,
Exec and lifecycle controls, and attaches per **Auto-attach terminals**. The
panel and the main view each hold their own attach, over their own WebSocket:
**Detach**, **Reconnect** and automatic reattach in one view leave the other
view's session alone, and a cell attached in both counts as two connections
against the web UI's **Terminal limit** (20 by default; see [Settings](#settings)). A lifecycle action on
the cell (stop, restart, delete) interrupts or closes its sessions in both
views.

The terminal has one size, shared by every attach, and the last size sent wins.
Each view sends its terminal's size when it attaches, when its own layout
changes, when it becomes the shown terminal (a tab switch, the panel opened,
the cell screen opened) and when its terminal takes focus; the last two send it
even when it has not changed. The other view keeps working, but while the same
cell is visible in both views at different widths, the view that did not send
the last size shows output laid out for the other one.

**Ask majordomo** pastes into a majordomo cell only, never into another cell:
with another cell's tab active it switches to a majordomo tab, and if the
majordomo cell was removed from the panel it adds it back first.

### Panel cells

The side panel holds any cell. Majordomo cells are in it by default; you add
any other cell and remove any cell, majordomo cells included.

- **Add cell** in the panel header picks one of the inventory's cells that are
  not in the panel (by scope). The cell gets a tab, becomes the active tab and
  attaches per **Auto-attach terminals**.
- **Show in side panel** is a toggle, pressed while the cell is in the side
  panel. It is in a cell screen's terminal toolbar, on each cell of the
  [Majordomo page](#majordomo-page), and on each [Workbench grid](#workbench-grid)
  tile, beside the tile's link (its name there names the cell). Pressing it on
  a cell that is not in the panel adds the cell, opens the panel and makes the
  cell the active tab. Pressing it on a cell in the panel removes the cell, as
  the header's Remove does. When the cell toolbar folds into **More actions**,
  the menu item reads **Show in side panel** or **Remove from side panel**.
- **Remove `<cell>` from the side panel** in the panel header takes the active
  tab's cell out, also when it is the only one. Removing a cell, here or with
  the toggle, closes the panel's session only; the cell and its main-view
  session are untouched. A removed majordomo cell stays out across reloads
  until **Add cell** or **Show in side panel** adds it back.
- A panel cell that is not running shows its state and **Start**.
- With no cell in it the panel shows an empty state with **Add cell**, and a
  link to the Majordomo page while no majordomo cell exists.

The added and removed cells are stored in this browser
(`kukeon-panel-cells`: `{ "added": [...], "removed": [...] }`, cell keys in the
order added) and survive a reload; entries for cells that are no longer in a
complete inventory are pruned.

### Ask majordomo

An **Ask majordomo** button is on cell, config, blueprint, volume and daemon
pages. On a failure it is highlighted and repeated next to the failure: a
`Failed`, `Error` or `Degraded` cell (also on its row in the Cells table) and a
failed daemon check.

While a majordomo cell exists, it opens the panel and pastes a question into
majordomo's terminal **without sending it**, so you can edit it first. The question carries the resource's
full scoped identity and current state, for example:

```
About the cell api in realm default, space default, stack default (state Failed; reason: CreateFailed; message: cni attach failed): what is going on with it, and what should I do?
```

The text is a single line, pasted as one bracketed paste when the harness has
enabled bracketed paste (Claude and Codex do). If majordomo is not running yet,
the question waits in the panel until a session is attached, and can be
discarded.

With no majordomo cell, **Ask majordomo** opens the
[Majordomo page](#majordomo-page) instead, where the question is shown waiting,
with **Discard**. **Enable** then pastes it into the new cell's panel terminal
once that terminal is attached, still without sending it.

### Health page

**Manage → Daemon → Health** (`#/daemon/health`; the historical `#/health`
opens the same tab) shows what the
[health sweep](site/concepts/team.md#the-majordomo-health-sweep) has reported.
Everything on it is read from kukeond through `kuke serve`; the server reads no
kukeon file itself.

- **Sweep schedule**, from each health-sweep task config's `spec.schedule` and
  `status.schedule`, rendered by the same component as a Config's
  [Schedule panel](#blueprints-configs-volumes-and-secrets): scheduled or
  suspended, the cron expression and time zone, the concurrency policy, the
  next and last fire, the last and active cells, the skipped fires and the last
  error. These are the values `kuke get config <name> -o yaml` prints.
- **Run sweep now** starts one sweep cell from that config, the same as
  `kuke run -d <config>`. A sweep submits a report only if it finds something.
- While every sweep is suspended, the page shows the command that turns the
  sweep on for one harness —
  `kuke team task enable kuke health-sweep --role majordomo --harness <harness>`,
  one line per suspended config's harness (from its `kukeon.io/harness` label;
  a config without the label gets the command without `--harness`) — and
  links the `kuke` team's page on [Teams](#teams), whose **Edit team** screen
  switches the schedule on per harness; it does so once, above the sweep list,
  naming the suspended configs. Once one sweep is on, the note is gone. No
  control on the Health page edits a schedule.
- **Issue filing**, for the sweep configs (#1649), one notice per condition —
  configs that share a condition are named in one notice, not repeated: whether the sweep has a GitHub
  token to file issues with — **GitHub access is off** (the config does not
  render the `github` connector's component; links the `kuke` team's Edit team
  screen, whose Credentials step switches it on for majordomo, and names
  `kuke team connector enable kuke github --role majordomo`), **Token missing**
  (the connector does not resolve; links the connector's page), or **Issue
  filing has a token** with the identity and the level it comes from. It also
  says that a sweep files only when its task arguments name
  `--file-issues <owner>/<repo>`. The filing connector is the one constant
  `filingConnector = "github"` in `health.tsx`: filing is GitHub-only.
- **Latest report**: its window, summary and findings. Each finding shows its
  classification (`kukeon`, `workload` or `unclear`), whether it is recurring
  or new, its evidence and suggested commands, and a link to the issue if one
  was filed.
- **History** lists the stored reports; **Show** displays an older one. With
  no stored report there is no History table: the report section says that no
  report is stored, once. A fact the report does not carry (who submitted it)
  is left out rather than shown as "—".
- **Ask majordomo** on the report pastes a question naming it.

| Method | Path                       | Purpose                                                                                                                                   |
| ------ | -------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| `GET`  | `/api/health/reports`      | Stored reports, newest first.                                                                                                             |
| `GET`  | `/api/health/reports/{id}` | One report by `metadata.name`; `latest` is the newest. `404` when there is none. The `HealthReport` spec flattened, with `id`.            |
| `POST` | `/api/health/sweep`        | Run one sweep. Body `{"config":{"name","realm","space","stack"}}`; only a config labelled as majordomo's `health-sweep` task is accepted. |

## Daemon logs

**Manage → Daemon → Logs** (`#/daemon/logs`) shows kukeond's own
stdout/stderr, the same stream `kuke daemon logs` prints. It opens with the
newest output, up to 64 KiB. Earlier output that was not loaded is marked
**Earlier output is not shown.**

- **Follow** checks for new output every two seconds and reads only what
  follows the last line shown. **Pause** stops checking. The page starts
  paused, like `kuke daemon logs` without `-f`.
- **Reload latest** discards the shown output and reads the newest output
  again.
- **Copy** copies the shown lines to the clipboard.
- **Log details**, a disclosure above the output, names the log's source and
  how the page reads and keeps it.
- The browser keeps at most 2,000 lines (1 MB). Older lines are removed as new
  output arrives.

Lines appear exactly as kukeond wrote them, in the order it wrote them. The
page does not add or parse timestamps or levels. If the log file was truncated
or replaced while following, the page shows its newest output again and says
so. Errors use clear notices: **Daemon logs unavailable** (kukeond is not
running in its `kuke-system` cell, so there is no log file), **Permission
denied**, **Daemon outdated** (the kukeond build is too old to serve logs), and
**Daemon unavailable**. When a follow request fails, the lines already shown
stay on the page with a staleness note, and following keeps retrying.

kukeond reads the log file and returns it over its Unix-socket API through the
read-only `ReadDaemonLogs` method. `kuke serve` never opens the file itself.
Anyone who can open the daemon socket can read these logs, the same access
that every other read in the UI needs. No database or log store is added.

## Blueprints, configs, volumes, and secrets

Administration also provides **Blueprints**, **Configs**, **Volumes**, and **Secrets**.
Each has a searchable list across scopes, a realm filter, pagination, an overview,
and an optional complete JSON document. URLs preserve the kind and full scope,
including identically named resources at different levels. Scope breadcrumbs
open the relevant realm, space, stack, or cell.

Blueprints, configs, and volumes may be realm-, space-, or stack-scoped. Secrets
may also be cell-scoped. List responses expose metadata; open **View document**
to retrieve all fields supported by the daemon's detail API. Secret views display
metadata only; secret `spec.data` is cleared before HTTP serialization in both
lists and details.

The **Volumes** table shows each Volume's **Reclaim policy** (`Delete` when
unset) and **Mounted by**, the number of mounts by cells in the inventory ("—"
while the inventory is loading or incomplete). A Volume's page lists, under
**Mounted by**, every cell in the inventory whose spec mounts it, whatever the
cell's state: cell, state, container, mount path, read-only or read-write, and
whether the mount is `ensure: true` (created with the cell). A `volumeRef` names
its Volume exactly; a bare `source` name is resolved the way kukeond resolves it:
the Volume of that name at the cell's Stack, else its Space, else its Realm.
Templated names (`${…}`) are resolved only when a cell is materialized and are
not counted. **Harness state for** lists the Configs whose connector status
names the Volume as their state volume (`status.connectors[].volumeRef`): the
login identity of a login method, or the harness state of a token method. A
Volume tagged with a connector also has a **Login identity** panel: the
connector and method, whether it holds a login, and **Log in** / **Log in
again**.
Volume metadata carries no labels, so the Volume page has no Labels row; size,
host path and creation time are not recorded by the daemon and not shown.

A **Config** page shows a **Schedule** panel when the Config has
`spec.schedule`: Scheduled or Suspended, the cron expression with its time zone
(UTC when unset), the concurrency policy, the starting deadline when set, the
next and last fire, the last cell, the active cells, the skipped fires and the
last error. Cells that still exist link to their page; a deleted one is marked
so — scheduled cells delete themselves when they end. Before kukeond's
scheduler first visits the Config, the status rows read "—". A Config without a
schedule shows **Schedule: None** in its overview. The **Configs** table has
**Schedule** and **Next fire** columns with the content of `kuke get config`'s
`SCHEDULE` and `NEXT` columns (the next fire in UTC, or `suspended`). The Health
page renders its sweep schedules through the same component. A schedule has no
form: it is part of the Config document, changed with **Edit document** (for a
team's task Config, on the team's **Edit team** screen on the [Teams](#teams)
page).

A **harness Blueprint** (#1733) is one `kuke team init` or `kuke harness update`
rendered: its `metadata.origin` names the Source, the harness directory in it,
the commit and the kuke version. On a fresh realm the **Blueprints** table
lists `claude`, `codex`, `opencode`, `script` and `shell` with **Source**
(linked), **Path**, **Commit** and **Kuke version**; one rendered by another
kuke version is marked **out of date**. A hand-written Blueprint reads
`hand-written` there. A harness Blueprint's page shows the same fields and:

- **Update** (`kuke harness update NAME`): an optional ref (a branch, tag or
  commit), **Preview update** — the commit it would render and the Configs
  that go OutOfSync, each taking the new Blueprint when its cells restart, and
  any that no longer fit — then **Update**. A failed update is shown as kuke
  reported it, and the Blueprint is unchanged.
- **Defaults**: whether it is one of the `TeamDefaults` harnesses
  (`kuke team defaults set`), with the teams that inherit them. `shell` has
  none: no team runs an agent on it.

**Edit document** is disabled on a harness Blueprint, with the reason: only
`kuke team init` and `kuke harness update` write it. **Delete** is disabled on
any Blueprint while a Config uses it, naming the Configs. A hand-written
Blueprint keeps both otherwise.

Config overviews link to their referenced Blueprint and list Cells whose stored
provenance points to that exact scoped Config. Blueprint overviews list
referencing Configs and their Cells through Config lineage. Relationship lists
use full scope and daemon-reported state; incomplete inventory and failed lookups
remain visible instead of presenting partial data as empty. Explicit `secretRef`
and `volumeRef` entries in supported documents
link to their full target scopes. Each reference reports checking, available,
missing, or retrieval-failed state. Template references are identified as such.
Bare volume sources are displayed without guessing which scope the daemon will
resolve at create/start. References describe usage, not ownership.

Refresh updates the current list/document and reference checks. Empty results,
loading, retrieval failures, missing targets, and retained stale data are shown
separately. No catalog data is read directly from daemon storage.

Each of the four lists shows its total and one button in the page heading:
**New blueprint** (`#/new-blueprint`), **New config** (`#/new-config`, see
[Create a Config from a Blueprint](#create-a-config-from-a-blueprint)),
**New volume** (`#/new-volume`) and **New secret** (`#/new-secret`). Row actions
come in one order: view the document, create from the resource, edit, delete.

A Blueprint, a Config or a Volume is edited with **Edit document**, on its page
(`?edit=1`) or from its row. The editor holds the stored document as YAML,
without its status. **Review changes** shows a line diff against the stored
document, and **Apply** is offered only under the diff of the text as it is: any
further edit needs a new review. Apply stores the document the way `kuke apply`
does and returns to the page, which shows the stored result. The name and scope
cannot be changed. A refusal is shown as kukeond wrote it and the edited text is
kept. The browser does not parse the YAML, and fields kukeond does not know are
dropped, as with `kuke apply`. Cells already created from the Blueprint or
Config do not change; a cell's drift view shows the difference. Applying a
Volume keeps the data in it and sets its directory's mode and owner again; its
editor shows the default reclaim policy as `reclaimPolicy: Delete`. Edits made
elsewhere since the editor opened are overwritten by Apply; **Refresh** reads
the stored document again, keeps the edited text and updates the diff.

A Config with the `kukeon.io/team` label has no Edit document, because the
team's next apply would replace the edit: its page names the team and links to
the team's **Edit team** screen. A Config's display name and connector controls
are unchanged.

A Config whose Blueprint declares a sources list (a container's
`sources.root`) has a **Sources** section: one row per `spec.sources` entry
with its name, address, ref (branch, or tag or commit), target and git
identity. **Add from a Source** copies a stored Source's name, address, ref and
identity into a new entry; the Config does not follow the Source afterwards.
**Add by address** adds an empty entry. Each entry can be edited and removed,
except the role source: the entry whose target holds the Config's
`ROLE_SOURCE_DIR` is marked **Role source** and has no remove action. One entry
can be marked **Project**: its target becomes the Config's `PROJECT_DIR`, and
its `INITIAL_PATH` where the Blueprint declares one; unmarking it drops the
values that pointed at it, so the Blueprint's defaults apply. **Save sources**
applies the Config through the Edit document apply route, with the stored
document's other fields as they are. A refusal is shown as kukeond wrote it and
the edits are kept. Cells created from the Config take the change on their next
start. A team's Config lists its sources read-only, with **Edit team**. A
Config whose Blueprint has no sources list has no Sources section.

**New blueprint** asks for a name and where the Blueprint is stored, and fills
them into the metadata of a minimal document below. Changing either field
replaces only that metadata. Once the metadata is edited by hand, the document
decides the name and scope, and the page says so. A name already stored in that
scope is refused and the text is kept. After **Create blueprint** the new
Blueprint's page opens.

**New volume** asks where the Volume is stored — a Realm, Space or Stack from
the inventory — then a name and a reclaim policy: `Delete`, the default, or
`Retain`, which keeps the Volume and its data when its scope is purged. A name
already stored in that scope is refused with 409 and nothing is written; the
form links to the stored Volume. After **Create volume** the new Volume's page
opens. The `--connector` and `--method` of `kuke create volume` are not offered:
they make the Volume a login identity, which is created from the
[Identities](#identities-page) page.

A Secret has no Edit document, because its value is never returned to the
browser, and its page says so. Secrets can be created and replaced (below).
Every Blueprint, Config, Volume, and Secret row has a **Delete** row action
matching `kuke delete blueprint|config|volume|secret`; their pages have
**Delete** too, with the same confirmation, and return to the list afterwards.
The confirmation names the kind and full scope
and needs an acknowledgement before anything is sent. For Configs it lists the
Cells created from the Config; for Blueprints it lists the Configs that reference
it and their Cells; for Volumes it lists the cells mounting it and says that
kukeond refuses while a Ready or Degraded cell mounts the Volume. Only relationships the UI already loads are shown. Deleting
a Config or Blueprint never deletes those dependents. Volume deletion removes the
daemon-provisioned directory and its data. Secret values are never shown. The row
is removed only when a fresh read reports the resource missing; daemon refusals,
such as a Secret still referenced by a cell or a Volume mounted by a running
cell, are shown verbatim and the row stays.

The **Secrets** list has **New secret** (`#/new-secret`) in its heading: choose where
the Secret is stored — a Realm, Space or Stack from the inventory — then a name,
a type (`opaque`, `basic-auth` or `ssh-key`) and that type's material. The Secret
is stored untagged; a connector identity is created from its connector's page. A
name already stored in that scope is refused with 409 and nothing is written;
the form links to the stored Secret. An untagged Secret's page — including a
cell-scoped one — has **Replace value** in its header (also a row action, and
`#/secrets/…?edit=1`): it keeps the name, scope and type and asks only for new
material. Running cells keep the value they started with; a cell reads the new
value when its containers are created again, and a restart re-reads only Secrets
delivered as environment variables. A Secret whose `spec.connector` is set has
no Replace form: its page names the connector and links to it, where the
identity is rotated, and the write route refuses it. Material follows the
identity form's rules: it travels only in the POST body, is cleared from the form
before the request is sent, and is never returned to the browser or echoed in an
error.

## Cgroup details

Realm, space, stack, cell, and container detail views include a **Cgroup**
section. kukeond reads the cgroup v2 interface files and returns them over its
Unix-socket API. `kuke serve` never reads `/sys/fs/cgroup` itself. On realm,
space and stack pages the section is an open panel. On cell and container pages
it is collapsed until opened and remembers whether it was left open in this
browser. While collapsed, its heading row carries a one-line summary:

| State                | Line                                                                                                                                                  |
| -------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| Limits set           | `Near limit · memory 1.63 of 2 GiB · 0.42 of 2 CPU · 212 of 256 PIDs`. The first word is the worst of the three states, left out when all are normal. |
| Some or no limits    | each part alone when it has no limit (`memory 2.64 GiB`), and ` · no limits` at the end when none of the three has one                                |
| OOM kills above zero | ` · 3 OOM kills` after the memory part                                                                                                                |
| No processes         | `No processes · limits: memory 2 GiB · 2 CPU · 256 PIDs`, or `No processes · no limits`                                                               |
| Not ready            | `Not ready · ` in front                                                                                                                               |
| Cgroup not present   | `Cgroup not present`                                                                                                                                  |

The CPU part needs two reads and is left out before them, never shown as `0`.
Beside the line, a 4px mini-meter for each of memory, CPU and PIDs that has a
limit; they are hidden from assistive technology, since the line's text carries
their values.

While a page with the section is shown and the browser tab is visible, the
section re-reads its cgroup every 5 seconds, open or collapsed; refresh also
re-reads it. It stops while the tab is hidden and when the page is left. The
5 seconds is fixed, not a setting. A failed read keeps the last values under a
**Stale** badge (see [Stale and failed reads](#stale-and-failed-reads)).

A cgroup that is not ready says so outside every fold: the collapsed line starts
with **Not ready**, and the body starts with a **Cgroup not ready** warning with
kukeond's reason.

### Usage

Three rows, memory, CPU and PIDs: the name with the state's icon and word beside
it, the amounts under the name, a bar, a trend line and one figure at the end.

| State                      | Under the name                                                 | Bar                        | Figure at the end                 |
| -------------------------- | -------------------------------------------------------------- | -------------------------- | --------------------------------- |
| Limit set                  | `1.63 of 2 GiB · peak 1.94 GiB`, `0.42 of 2 CPU`, `212 of 256` | yes                        | the percentage alone: `81%`       |
| Limit is `max`             | **No limit**; for memory `No limit · peak 16.9 GiB`            | none                       | the value: `2.64 GiB`, `0.42 CPU` |
| First read (CPU)           | nothing                                                        | empty, when a limit is set | **Measuring…**, never `0`         |
| Value absent or unreadable | its label (below)                                              | none                       | none                              |

- **CPU** in use is the change in `cpu.stat` `usage_usec` between two reads
  over the time between them, so it needs a second read and is never shown as
  `0` before one. A counter that went backwards (the cgroup was recreated)
  starts the measurement again, and a read less than a second after the
  previous one gives no new rate. The percentage is against `cpu.max` in cores.
- **Severity.** The bar fills in the accent colour under 75% of the limit, in
  the warning colour from 75% (**Near limit**) and in the danger colour from
  90% (**At limit**), for PIDs as for memory and CPU. The warning state shows a
  triangle and the danger state a circled exclamation mark, each with its word,
  so the two differ by icon, word and colour. The bar stops at 100%; the
  amounts show the real value.
- A value whose limit cannot be read shows its figure with **Limit unreadable**
  or **Limit not available**, never a bar against a guessed limit. The peak is
  a figure, not a limit.
- **Trend.** Memory and CPU have a trend line of the last 60 reads, kept in the
  page only and dropped when it is left. It draws from six reads on, keeps its
  place until then, and is always in the accent colour. One caption states its
  window: "Trend: the last 5 minutes on this page." Memory with no limit scales
  its line to `memory.peak` when the kernel reports one. PIDs has no trend.
- **OOM kills** (`memory.events` `oom_kill`) follow the rows as a count: with
  the danger icon, "3 OOM kills since this cgroup was created", or a muted
  "OOM kills: 0".
- At 760px and narrower the trend line is dropped and the bar takes the full
  row under the name.

**No processes.** A cgroup that exists with no process in it (`cgroup.events`
`populated 0`, as for a stopped cell) shows **No processes** in place of the
rows: "No process runs in this cgroup, so there is no usage to show. Its limits
apply when something starts." Its limits are still listed. **Cgroup not
present** is shown when no cgroup exists at the path, as for a stopped
container.

### Limits and counters

Memory, CPU and PIDs as short lists side by side (one column when narrow), each
label in plain words with the kernel file beside it, then IO:

| Group  | Row                              | Kernel file       |
| ------ | -------------------------------- | ----------------- |
| Memory | Hard limit                       | `memory.max`      |
| Memory | Throttle limit                   | `memory.high`     |
| Memory | Swap limit                       | `memory.swap.max` |
| Memory | OOM kills, then `N OOM events`   | `memory.events`   |
| CPU    | Limit, as cores (`2 CPU`)        | `cpu.max`         |
| CPU    | Weight                           | `cpu.weight`      |
| CPU    | CPU time used, then user, system | `cpu.stat`        |
| PIDs   | Limit                            | `pids.max`        |

CPU time reads as a duration in two units at most: `42 s`, `12 min 5 s`,
`1 h 24 min`, `2 d 3 h`. **IO** is a table of `io.max`, one row per device:
Device, Read, Write, Read IOPS and Write IOPS, with byte rates such as
`50 MiB/s`, or **No device limits** when the file has no entry. The raw kernel
value of each row is in its tooltip and in [Cgroup internals](#cgroup-internals).

Unset values are always shown, never as `0`:

| Shown                                      | Meaning                                                     |
| ------------------------------------------ | ----------------------------------------------------------- |
| **No limit**                               | The kernel reports `max`                                    |
| **100 (default)**                          | `cpu.weight` is at its kernel default                       |
| **Not available (controller not enabled)** | The interface file is absent; the controller is not enabled |
| **Unreadable**                             | The file exists but kukeond could not read it               |

**Declared values.** On a container page, the container's declared
`spec.resources` join the rows they describe:

| Case                                | Row reads                                                                                        |
| ----------------------------------- | ------------------------------------------------------------------------------------------------ |
| Declared equals live (memory, PIDs) | `2 GiB · container spec` or `2 GiB · inherited space default`                                    |
| Declared differs (memory, PIDs)     | `2 GiB live · 1 GiB declared (container spec)`, with a warning icon and **Differs**              |
| Not declared                        | `2 GiB · not declared`                                                                           |
| CPU shares, on the Weight row       | `100 (default) · declared 1024 shares (container spec)`, never **Differs**: they are other units |
| Cgroup not present                  | the declared value and its source alone: `1 GiB declared (container spec)`                       |

- **Container spec**: the container sets `spec.resources` itself.
- **Inherited space default**: the value came from the space's
  `spec.defaults.container.resources`. Defaults are merged into the stored
  container spec, so a container that sets exactly the space default values
  also reads as inherited.
- **Not declared**: no value is declared. The row still shows the effective
  limit, so a daemon `--default-memory-limit-bytes` fallback appears through
  the live `memory.max`.

A container's cgroup is `<cell cgroupPath>/<containerd id>`, the same placement
runc uses.

### Cgroup internals

A fold inside the section, closed by default and remembered like the section:
the absolute cgroup path, readiness, the delegated subtree controllers (not on
container pages), `nestedCgroupRuntime` (cells), `hostCgroup` (containers),
**Controllers available** (`cgroup.controllers`), **Controllers enabled for
children** (`cgroup.subtree_control`) and **Has processes** (`cgroup.events`
`populated`). Under **Kernel values**, each file the section reads with its raw
value.

A missing cgroup is a normal state, not an error. A failed read follows
[Stale and failed reads](#stale-and-failed-reads).

## Network details

Space, cell, and container detail views include a **Network** section; for
cells it appears on the **Overview** tab. On cell and container pages it is
collapsed until opened, with a one-line summary, like the Cgroup section.
Realms and stacks have no networking
fields, so they have none. kukeond reads the space's CNI conflist, its subnet
allocator state, and the CNI result cache, and returns them over its
Unix-socket API. `kuke serve` never reads `/opt/kukeon` or `/var/lib/cni`
itself. Refresh re-reads every runtime value.

A cell is in **Host network** mode when any of its containers sets
`hostNetwork`, the same rule the runner uses to put the root container (and so
the whole cell) on the host network. Otherwise it is on its **Space network
(bridged)**.

**A bridged cell's** section shows the cell's own network:

- **How this cell reaches the network**, five steps in order: the containers
  that join the root container's network namespace, the root container (which
  owns it) with the address, the space's bridge, the space with its subnet
  (linking to the space page), and the space's egress policy. Below 760px the
  steps stack.
- **IPv4 address**, **Network mode**, and **Host namespaces**: "No container
  uses the host network or the host PID namespace.", or, when one does, a table
  of each container's host network and host PID.
- **Egress from space `<space>`**: one sentence and the space's allow rules
  (destination, host or CIDR, and ports). The policy belongs to the space and
  applies to every cell in it.
- **Space network details**, a link to the space page, which shows the
  space's network name, CNI config path and whether its CNI network is present.

| Egress state           | Summary and path             | Sentence                                                |
| ---------------------- | ---------------------------- | ------------------------------------------------------- |
| Default allow, not set | egress allowed               | All outbound traffic is allowed (no egress policy set). |
| Default allow, set     | egress allowed               | All outbound traffic is allowed.                        |
| Default deny, N rules  | egress denied except N rules | Outbound traffic is denied unless a rule allows it.     |
| Default deny, no rules | egress denied                | No allow rules: all outbound traffic is denied.         |

With default allow, rules still in the spec are listed under the sentence.

**A host-network cell's** section says "This cell uses the host's network
namespace. The space network and its egress rules do not apply to it.", then
the per-container table. Its traffic does not cross the space bridge, and
egress rules are dispatched on that bridge (`-i <bridge>` from the
`KUKEON-EGRESS` chain off `FORWARD`), so it shows no path, subnet or egress.

The collapsed line:

| Cell                      | Summary                                                     |
| ------------------------- | ----------------------------------------------------------- |
| Bridged, address assigned | `<ip>` on space `<space>` (`<subnet>`) · `<egress>`         |
| Bridged, not running      | Not running · space `<space>` (`<subnet>`) · `<egress>`     |
| Bridged, address unknown  | Address unknown · space `<space>` (`<subnet>`) · `<egress>` |
| Host network              | Host network · N containers                                 |

**A space's** section shows its network name (`<realm>_<space>`), bridge,
subnet (also the Spaces table's **CIDR** column), CNI config path, whether the
CNI network (conflist) is present, the egress default, and the egress allow
rules.

**A container's** section shows `hostNetwork`, `hostPID`, the CNI config path,
and shared namespaces (the root container owns the cell's network namespace
and the other containers join it), then its cell's network mode, bridge and
IPv4 address, and its space's parameters, or, for a host-network cell, the
sentence above.

Every parameter renders, even when it is unset:

| Shown                                                       | Meaning                                                                                                |
| ----------------------------------------------------------- | ------------------------------------------------------------------------------------------------------ |
| **Allow (default, not set)**                                | `spec.network.egress` (or its `default`) is absent, so egress is admit-all                             |
| **Any port**                                                | An allow rule lists no ports, so it admits every port on that destination                              |
| **Not allocated (allocated from 10.88.0.0/16)**             | The space has no subnet yet; the daemon carves a `/24` from the `spaceSubnetCIDR` parent block         |
| **(legacy conflist)**                                       | A space created before the subnet allocator; the subnet is read from the conflist, not `_network.json` |
| **(default)**                                               | The CNI config path is the daemon's default location rather than a `spec.cniConfigPath` override       |
| **Inherited from space**                                    | The container has no `cniConfigPath` of its own and uses the space's conflist                          |
| **Not running (assigned at start)**                         | The cell's root container task is not running, so it has no IPv4                                       |
| **Unknown: kukeond has no address on record for this cell** | The root container runs, but no CNI result is cached for it                                            |
| **Uses the host's addresses**                               | The cell shares the host network namespace and is not attached to the space bridge                     |
| **No**                                                      | `hostNetwork` or `hostPID` is false or unset                                                           |

The section is read-only. Change a Space's egress rules with **Edit document**
on its page (see
[Create and edit realms, spaces, and stacks](#create-and-edit-realms-spaces-and-stacks)).
A failed read follows [Stale and failed reads](#stale-and-failed-reads).

### Stale and failed reads

The Network and Cgroup sections, on every page that has them, and a cell
page's **Runtime status** and **Containers** sections show their read the same
way:

| State                                   | Heading row                                        | Body                                                                      | Collapsed line                  |
| --------------------------------------- | -------------------------------------------------- | ------------------------------------------------------------------------- | ------------------------------- |
| Fresh                                   | no note                                            | values                                                                    | summary                         |
| First load                              | no note                                            | **Loading … details…**                                                    | Loading…                        |
| Manual refresh, values held             | **Refreshing values**                              | values                                                                    | summary                         |
| Stale: the read failed, values held     | a **Stale** badge, with the failure as its tooltip | the last values: text muted, meters and trend lines dimmed; nothing added | Stale · summary                 |
| Read failed: the read failed, no values | a **Read failed** badge                            | one notice: what could not be read, why, and **Try again**                | Read failed · the failure title |

Each badge has an icon and a word and is announced as a status. A section that
holds values keeps its height when a refresh or a Cgroup poll fails, and gets it
back on the next good read. **Try again** runs the same refresh as the toolbar's
**Refresh**.

When a cell page cannot read the cell document itself, it shows one notice
above its sections, with **Try again**; it is the page's only alert for that
failure. The read runs on refresh and navigation, not on the Cgroup poll, so the
notice does not come and go by itself.

## Images

**Manage → Images** browses the images installed in a realm's containerd
namespace. It opens on the `default` realm (or the first realm when there is no
`default`); the **Realm** selector switches the scope, and only that realm's
namespace (for example `default.kukeon.io`) is listed. Select an image
reference to open its detail view. Both views are deep-linkable:
`#/images/{realm}` and `#/images/{realm}/{reference}`, where the reference is
one URL-encoded segment.

The list and detail views show the image reference, size, creation time,
digest, media type, and labels — the metadata `kuke get image` reports. The
inventory API also returns each image's `capabilities` (its
`io.kukeon.capabilities` label, split), which the New Config image picker
filters on. A size
or creation time containerd cannot resolve locally renders as **Unavailable**,
never as `0 B`. Refresh re-reads the inventory. Loading, empty, permission,
outdated-daemon, and request failures use the same notices as other resource
views; a failed refresh keeps the last list and marks it stale.

kukeond reads the inventory over its Unix-socket API (the read-only
`ListImages` and `GetImage` methods); `kuke serve` never opens the containerd
socket. The image list is read-only, and the page says so: images arrive when a
cell pulls them, or through `kuke image load` and `kuke build`. Delete and prune
them with `kuke image`; these commands stay daemon-independent. Below the list
are the selected Realm's [registry credentials](#registry-credentials);
switching the Realm switches both.

## Registry credentials

The [Images](#images) page (`#/images/{realm}`) includes **Registry
credentials**, the per-realm private-registry pull credentials
`kuke create registry-credential` manages: they authenticate the Realm's image
pulls, and nothing of them is injected into a cell. A realm's overview shows how
many are configured in its Images panel and links to the Images page.
The table lists each entry's server and Secret; an entry with an empty
server is the default, which applies to the registry named in the image
reference. Passwords and tokens are never displayed.

**Add credential**, in the panel's heading, opens an empty form; a row's edit
icon opens the same form with its server filled in. Saving adds a credential, or
replaces the entry for the same server while keeping every other entry. The
username and token must be typed again, since both live only in the Secret. The
form closes on a save or **Cancel**, and the focus returns to the control that
opened it; a refused save keeps it open.

A credential can be replaced but not deleted in the panel, and `kuke` has no
delete command for one. To remove an entry, leave it out of the realm's
`spec.registryCredentials`, with [**Edit document**](#create-and-edit-realms-spaces-and-stacks)
on the Realm's page, which the panel links, or with `kuke apply`. Its Secret is
kept.

The token is sent only in the JSON body of
`POST /api/realms/{realm}/registry-credentials`
(`{ "server", "username", "password" }`), cleared from the form on submit, and
never written to the URL or browser storage. The server stores it as a
`basic-auth` Secret of the realm — an identity of the `registry`
[connector](site/concepts/connectors.md#registry), named `registry-<server>` —
and binds the server to that Secret on the realm, so the realm document never
carries the token. The response is
`{ "realm", "server", "username", "secret", "action" }`, without the token.
kukeond applies the updated realm as a compatible change (no realm recreate),
and the list reloads after a successful save. Validation, permission, and daemon
errors use the standard notices and never repeat the submitted token.

Every realm response (`/api/realms`, `/api/realms/{name}`, and its **View
document** view) returns registry credentials with an empty `password`.

## Connectors and identities

The [connectors](site/concepts/connectors.md) the `kuke` binary embeds — the
kinds of access a cell needs — are a server capability: the catalog is
read-only data, listed on the [Daemon](#daemon-health) page's **Connectors**
tab (`#/daemon/connectors`). The credentials that fill them, the
**identities**, are managed on the **Identities** page (`#/identities`) in the
sidebar. Nothing on either page is written per connector — both render what
`GET /api/connectors` returns, so a connector added as one `connector.yaml`
appears with its identity form, its methods and its defaults.

The historical routes keep working: `#/connectors` and `#/connectors/<name>`
open the Daemon tab, `#/connectors/<name>/new-identity` opens the New identity
wizard on that connector, and `…/rotate-identity` the rotate form under
Identities. A connector page
opened on a scope (`#/connectors/<name>?scope=[…]`, the old **Set a default**
link) opens the [Defaults tab](#defaults-tab) on that scope.

### Connectors tab

The catalog lists, per connector, how it is delivered (one line per method),
the Secret types and fields it accepts (and a login identity for a method that
keeps its login in the harness state directory), the levels it can be defaulted
at, the harness it authenticates, and how many identities are stored — a link
to Identities filtered on it. `#/daemon/connectors/<name>` shows one
connector the same way, with **Manage … identities**. Nothing is created,
rotated or deleted there. A connector with no identity to use — no Secret
tagged with it, and no login identity that exists and holds a login — is marked
**Not set up — recommended**, and its entry says **Not set up — recommended
for …**, worded from the connector's description. A team's state volume that
no cell created yet, or that nobody logged in to, does not count.

The list leaves out a connector delivered as a registry credential (no methods,
`delivery: registry`): its entry shows a notice linking to the
[Images](#images) page, where registry credentials are managed, and Identities
does not list it. The UI decides this by the delivery handler only, never by a
connector's name.

### Identities page

Identities (`#/identities`) has three tabs: **Identities**, described here,
[**Assignments**](#assignments-tab) and [**Defaults**](#defaults-tab). The
Identities tab is one table of every
identity on the host: the
Secrets tagged with a connector and the
[login identities](site/concepts/connectors.md#login-identities) — the Volumes
a harness keeps its login in, a team's own state volumes included. It reads
`GET /api/catalog/secrets` and `GET /api/connectors/logins`, with the Config
catalog for the Configs using a Secret. Each identity is one row; the detail
— fields, the defaults naming it, the Configs using it — is on its page
(below). _An identity is…_ is explained once, above the table:

| Column        | Content                                                                                                                                 |
| ------------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| Name          | links to the identity's page; badges **System default**, **Not created yet** (a state volume no cell created yet) and **Login running** |
| Connector     | links to Identities filtered on it                                                                                                      |
| Method / type | the method (`manual`) for a login identity, else the Secret type                                                                        |
| Scope         | realm / space / stack                                                                                                                   |
| Status        | **Logged in**, **Empty** or **Unknown** for a login identity                                                                            |
| Used by       | a count, `103 Configs · 5 teams`; the Realm, Space or Stack defaults naming it when no Config uses it; **Unused** when nothing does     |
| Action        | **Log in** / **Log in again** for a login identity                                                                                      |

**Connector** filters the table on one connector
(`#/identities?connector=<name>`); filtered, the tab shows the table only.
**Search** narrows the rows below the pinned ones by name, and they are listed
25 a page. The filter and the search box share one row. **New identity** is in
the page heading of this tab and opens the wizard on the filtered connector.
Values and logins are write-only: only names, scopes, types, readable fields and whether a login is
present are shown.

**System defaults** are pinned first, one per connector × method: for a
method that keeps its login in the state volume, the login identity of the
`default` team's `agent` Config for that harness
(`default-agent-<harness>-state`), marked **System default**, with **Log in**;
for a token or key method, and a git-delivered connector, the Realm default of
the `default` realm. A System default with an identity is a pinned row. Those
without one fold into a single line that names them
(`4 methods have no system default: Claude subscription-key, …`), collapsed
by default; expanded, each is a row marked **Not set up** with **Create one**,
which opens the New identity wizard at step 2 on that connector and method,
storing in that realm. An identity pinned there is not listed again below. They show while the `default`
realm exists; `kuke init` creates it. On a realm right after `kuke team init`
the login rows are the two `default-agent-…-state` login identities, `Empty`
until someone logs in. A System default is a fallback a Config reaches only by
inheriting it or by a team's pick (see [Teams](#teams)): nothing points
existing teams at it.

An identity no Config and no Realm, Space or Stack default uses is marked
**Unused**, so an old per-role Volume can be found and deleted.

An identity's name opens its page: `#/identities/<name>/identity?identity=[realm,
space?, stack?, name]` for a Secret and `#/identities/<name>/login?identity=[…]`
for a login identity — a connector can hold both under the same name and
scope, so the route says which. A login identity no cell created yet has a page
too. The page is built from the rows the list reads, with no request of its
own. Its title is the identity's name, with the connector beside it; the
breadcrumb links the list filtered on the connector. The header row holds **←
Back to Identities**, then **Log in** / **Log in again** / **Open login
session** on a login identity or **Rotate** on a Secret, then **Delete** —
which returns to the list — last. The first is the primary action for a login
identity that is not Logged in and for an Incomplete Secret. Delete is absent
on a login identity not created yet; on a host identity it reads **Delete
kukeon's record**.

Below the header the identity's card sits beside **Used by**; they stack, card
first, when the content area is narrower than about 760px. The card opens
with the state, in the colour of its tone: **Logged in**, **Empty** or
**Unknown** for a login identity, with its **Host** or **Standalone** label,
**Login running** while a login session runs and **Not created yet** for a
Volume no cell created yet, and the date of the login; **Ready** or
**Incomplete** for a Secret, with the account its value was checked against. A
line says what the state means: that Ready does not check the value still
works, which fields an Incomplete Secret lacks, what creates a Volume not
created yet, or that a host identity is this host's own login folder. Then
the host access warning on a host identity; the method or Secret type, the
scope, what it is delivered as, and a link to the Secret or Volume that stores
it (a host identity's folder path, with its Volume); a Secret's readable fields
under **Fields**; and a line saying the login or value is never shown.

**Used by** has the Config and team count, **Set as a default** on a Secret — a
link to the Defaults tab on the identity's scope and connector — and a link to
**Assignments**. Its **Default for** row names the connector × method the
identity is the System default for and each Realm, Space or Stack default
naming it; then a table of the Configs using it — name linked, role and scope —
in pages of 25. An identity no Config and no default uses says so in one line,
with no table: it can be deleted. An identity that does not exist says
**Identity not found** with a link back to the list.

**New identity** is a wizard of two steps, `#/identities/new`, with the team
wizard's step bar (**1. Type**, **2. Configure**). Step 1, _What do you want
to add?_, shows cards grouped by connector, built from `GET /api/connectors`
only — a connector added to the catalog gets its cards with no change to the
page:

- one card per method that keeps its login in the state volume, headed
  **Log in · `<method>`**;
- one card per token or key method, headed by the method's name as the catalog
  spells it (`subscription-key`, `api-key`); a connector whose token can serve
  git (`tokenForGit`) says so on its card
  (`also for git over HTTPS on github.com`);
- for a connector without methods that takes an identity (git), **Import from
  this machine** when it imports from the host, then one card per Secret type:
  **SSH key** (_clone, push and sign_), **Username and password or token**
  (_HTTPS_), **Author only** (_commits without push_).

Each card carries the method's or type's description from the catalog. Step 2
is the picked type's form, headed `<connector> · <type>`, with **← Back** to
step 1; leaving the step drops whatever was typed in it. A token, key or Secret
type opens the identity form. It asks _Where can cells use it?_ —
**Everywhere in realm `<realm>`** (preselected), **Only in one space…** or
**Only in one stack…**, only the levels the connector accepts, with a realm
select only when there is more than one — then the identity fields from the
connector's descriptor (a token, a username and password, or an SSH key with its
optional parts) and **Make this the default**, checked unless a default
already resolves at that scope (the form names it), also while the scope's
defaults load. A default naming a Secret that is not stored does not resolve.
The method picked in step 1 is the one it applies to, and the Secret type
picked in step 1 is the one stored; a **Secret type** choice is shown only for
a method whose connector accepts several. On a connector that
advertises `tokenForGit` (GitHub) the form also has **Also use this token for
git on github.com**, on by default, with a **Commit author** that fills itself
from the token's account (`POST /api/connectors/{connector}/account`, half a
second after the token is pasted; fields the user typed in are kept, and
**Fill again from GitHub** takes the account's values back) and an optional
**Username**. With it on there are two default boxes, **Make this the GitHub
default** and **Make this the git default**, each checked unless its own
default already resolves. A login asks for a name and _Where can cells use it?_, the same
control, and the login method when the connector has several, and offers
**Create and log in** — the identity cell's terminal — and **Create without
logging in**. **Import from this machine** opens the import form, with a realm
select only when the host has more than one realm; its result shows what was
read and from where, with a link to the imported identity's page.

**Create identity** and **Create without logging in** open the new identity's
page. **Cancel** and **← Back to Identities** return to the list with the
connector filter the wizard was opened with, or none. Filtered on a
connector, **New identity** opens step 1 with only that connector's cards, plus
the card of a connector whose token serves it. The wizard's query names what it
was opened on: `?connector=<name>` (the filter), `?type=<connector>/<card>`
(the card step 2 opens on) and `?scope=[realm, space?, stack?]` (where it is
stored, preset as deep as the connector stores). The historical
`#/identities/<name>/new-identity` and `…/new-login`, with or without
`?scope=[…]`, open the wizard on that connector: at step 2 when it has one
type of that kind or the route names the login, else at step 1 with its
cards. **Rotate**, on a Secret identity's page, opens
`#/identities/<name>/rotate-identity?identity=[realm, space?, stack?, name]`,
which replaces the value stored under that name and returns to Identities
filtered on the connector.

**Log in** on a login identity's row or page (**Log in again** once it holds a login):
the server creates the Volume if needed, starts an identity cell that mounts
only that Volume and runs the harness login, and the browser opens that cell's
terminal. The cell deletes itself when the login ends; while a session runs
the row says **Login running**, its button reads **Open login session** and a
second click opens the same session instead of starting another. The rows are
re-read every few seconds while a session runs, so the status follows when it
ends.

**Delete**, on an identity's page, uses the same confirmation as the catalog:
a Secret through the Secret delete route, refused while a cell references it;
a login identity's Volume, with its login, through the Volume delete route.
On the list, rows — pinned ones included — are selected together and deleted
in one batch; a row in `kuke-system` is skipped.

A connector with Configs that resolve to no identity is listed under **Needs a
default** with a **Set a default** link that opens the [Defaults
tab](#defaults-tab) on the first affected Config's scope.

Only whether a login is present is shown. No route returns the content of a
login.

| Method | Path                                 | Purpose                                                                                                                                                                    |
| ------ | ------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET`  | `/api/connectors/logins`             | Every login identity: connector, method, Volume, `exists`, `tagged`, `login`, `usedBy` (each Config with its `role`, `<team>/<role>`), running `session`                   |
| `POST` | `/api/connectors/{connector}/logins` | Create a login identity. Body `{"name","scope":{"realm","space","stack"},"method"}`                                                                                        |
| `POST` | `/api/connectors/{connector}/login`  | Same body. Creates the identity if needed, starts the identity cell and returns its coordinates in `identity.session`; `attached: true` when a session was already running |

Elsewhere in the UI:

- The **Configs** list marks a Config that cannot create cells yet with a
  **Needs connector** badge. Its detail page has **Connector identities**: the
  identity each connector resolves to and the level that decided it (the
  Config, or the Stack, Space or Realm default). An unresolved connector offers
  **Set default** (stores a default for the Config's scope, creating the
  identity inline when none exists) and **Pick for this Config** (saved in the
  Config itself; it wins over the defaults for this Config only). **Use the
  default instead** removes a Config's own pick. A login method shows its login
  identity by name with its status, **Log in** (the identity cell, not a role
  cell) and — on a Config no team owns — **Pick a login identity**, which
  writes the Config's `values.STATE_VOLUME*`. A token method of a harness
  connector also shows its harness state: the state volume, or `ephemeral`. A
  Config owned by a team shows
  its identities read-only and links its team: they are set by the team's
  declaration, edited on the [Teams](#teams) page, and applying the team
  re-renders the Config. The Config's detail page names the team too.
- **New Config** shows the methods of a connector as one required choice — the
  methods of a group are alternatives and a Config enables exactly one — and an
  identity picker per connector that takes one. Leaving the picker on
  **Default** keeps the Config inheriting the scope's default; the form will
  not submit when a required connector has neither. A login method offers a
  **login identity** picker (the connector's login identities; leaving it
  empty keeps the state volume named in the form), and a token method of a
  harness connector a **Harness state** choice, `persistent` or `ephemeral`,
  saved as `spec.state`.
- **New cell** starts each connector on the method and identity the Config
  resolves to. A connector with several methods offers a **Method** picker, and
  picking another method shows that method's identity picker — for a login, the
  **login identity** picker, with the Config's own preselected. A token method
  of a harness connector offers **Harness state**. Picking another method,
  identity or state uses it for this cell only; the Config and the defaults are not changed. The preview names the
  method and identity each connector resolved to and where it came from, and
  never any material.

### Defaults tab

The Identities page's third tab, **Defaults** (`#/identities/defaults`), is
where Realm, Space and Stack defaults are read and set. One _Which cells?_
scope picker serves the page; under it, every connector that takes an identity
is listed with one row per method that takes one — for a git-delivered
connector, one row for its identity: the identity that resolves in that scope
and the level it comes from, or **No default resolves in this scope**. The tab
reads `GET /api/connectors/defaults?<scope>` once per scope: it returns every
connector's rows.

**Change** on a row opens the default editor: the identity that resolves and
where from, a Level and an Identity picker that set another identity as the
default at any level the connector allows (with no identity stored, a link to
the New identity wizard replaces the picker), and **Defaults by level**, a
disclosure with the per-level table and its **Clear** buttons. The deepest
level wins. A change takes effect at once: no Config is re-rendered. A
connector that can only be defaulted at some levels says so on the others. A
method that keeps its login in the harness state volume has no default: the
login identity a team's roles use is set on [Assignments](#assignments-tab).

Under each connector, **Needs a default** lists its Configs that resolve to no
identity, each with a link that opens the tab on that Config's scope.
`#/identities/defaults?connector=<name>&scope=[realm, space?, stack?]` opens
it on a scope with that connector's rows first and its first row's editor
open; the historical `#/identities?connector=<name>&scope=[…]` and
`#/connectors/<name>?scope=[…]` open it the same way.

### Assignments tab

The Identities page's second tab, **Assignments** (`#/identities/assignments`),
sets which login identity — or token — each team and role authenticates a
harness with, for the connectors that authenticate one (`claude`, `codex`). It
has three screens with a step bar, **Overview · Edit · Review**; the screen and
harness are in the route (`?harness=<connector>&step=edit|review`), and the
edits are drafts kept in memory only — a reload on Edit or Review opens Edit
with what is stored. Git and GitHub identities per role are not here: they are
set in Edit team › Credentials, on the [Teams](#teams) page.

**Overview** starts with **How it works**, a picture of the three levels — **All
teams → Team → Role**, each used unless the next one sets its own — collapsible
and remembered in the browser. A role that nothing chooses for keeps
`<team>-<role>-<harness>-state`. Then one card per harness: the login every
agent uses (`Agents log in with …`), how many teams and roles choose otherwise,
and each login identity roles use that holds no login (or is not created yet),
with the roles using it and **Log in**, which comes back to the tab when the
login ends. **Change** opens Edit on that harness.

**Edit** has:

- **Default for every agent** — the All teams choice
  (`TeamDefaults.spec.defaults.connectors.<name>`): **Each role its own login**,
  a shared login identity — **Shared** first, the System default leading it by
  name (`default-agent-claude-state (System default)`, the login identity of the
  `default` team's `agent` role), then **Other roles' own logins** — or a token
  method (**Token: `<method>`**), whose harness state (`persistent` or
  `ephemeral`) is under **Advanced**;
- **Exceptions** — only the teams and roles that choose themselves, each with
  the same select (a role's first choice is **Its own login**
  `<team>-<role>-<harness>-state`, which the shared list does not repeat) and
  **Remove**, which makes it follow the level above again (with **Undo**).
  **Add exception** picks a team, optionally one of its roles that runs the
  harness, and a choice. Every login identity stays selectable: kukeon does not
  decide which roles may share one;
- **Who uses what** — collapsed: every role that runs the harness and what it
  logs in with once the drafts are applied. A role that runs no harness here (a
  `script` role) is not listed.

**Review changes (N roles)** previews every team the drafts recompose
(`POST /api/teams/preview`) and opens **Review**: the new default in words, a
**Now → After** row for each role whose identity changes, and what follows —
running cells keep their login until they restart; a login identity several
roles would share (the cross-role warning of #1789, naming the roles, those
already using it included); a login identity that is not logged in, with **Log
in**. **Show details** reveals the per-team plans. **Apply** writes; **Back**
returns to Edit with the drafts kept.

The writes are the existing fields and nothing new: the All teams choice
`TeamDefaults.spec.defaults.connectors.<name>` (`POST /api/team-defaults` with
`connectors`), a team exception `Team.spec.connectors.<name>`, a role exception
`Team.spec.roles[].connectors.<name>` (both through the team form). A team that
inherits the defaults' choices declares them when it gets an exception — the
defaults' entries are copied, so only that connector changes — and inherits
again when its choices match the defaults'; a role exception on a team that
inherits its roles declares the defaults' roles the same way. Apply writes the
TeamDefaults first, then saves each team the drafts edit and reapplies each
other team that inherits the defaults. Nothing changes until the user applies:
a team that sets nothing keeps `<team>-<role>-<harness>-state`, and the compose
fallback is not changed. The system teams `kuke` and `default` are teams like
any other; `kuke team init` and `--upgrade` recompose their stored
declarations, so a choice survives both, and `--force` resets it.
`kuke team export <team>` prints the choices stored.

## Teams

**Manage → Teams** (`#/teams`) manages the [teams](site/concepts/team.md)
kukeond stores, through the same code as `kuke team` (`internal/team/initialize`):
a preview here is `--dry-run`, an apply is the CLI's apply. Composition runs in
`kuke serve` as the account running it: a source is fetched with the git
identity its stored Source names (or the realm's default git identity for its
host), staged by kukeond for that account only, and otherwise with that
account's git configuration and SSH agent — so a private repository can be
added from the browser once its identity is stored (see
[Fetching a Source on the host](site/guides/git-credentials.md#fetching-a-source-on-the-host)).
A secret binding's `source.env` / `source.file` is read by that process.

- **Teams list**: every stored team on one line, with its project address
  without its scheme, user and `.git` (the full address on hover) and its ref,
  its roles (or an `inherited` badge when it inherits them) and its number of
  Configs. The `kuke`
  and `default` system teams are badged, cannot be deleted, and the page names
  the team in its system-team note; when `kuke` is not stored the page offers
  [**Initialize**](#initialize). **New team**, in the page heading, opens the
  wizard. Search matches a team's name and project address, and shows the
  number of results. Each row can open, edit and delete its team. A row's
  delete asks for the same confirmation as the team's page and shows the same
  result above the list; a system team's row has no delete.
- **New team** (`#/new-team`, `kuke create team`) is a wizard of six steps;
  **Next** stays disabled while a step has problems and **Back** keeps every
  input:
  1. **Project**: a repository address, a stored Source, or a pasted
     `kuketeam.yaml` whose `spec.projectSource.url` names the project; the ref
     (an empty branch discovers the remote's default); the git identity the
     project's Source is stored with (`--identity`: the stored git identities
     of realm default, by name, or **Default**); the team name; and **Use the
     repository's `kuketeam.yaml`** (`--no-repo-file` when off). **Read
     repository** fetches the project and reports what its file declares, or
     that the defaults apply. Nothing is written.
  2. **Other sources**: the declaration's `spec.sources`, each badged
     `stored`, `new Source` (the add stores it), `conflict` (a stored Source of
     that name holds another repository: **Stored as** gives it another name)
     or `not stored`; add a stored Source or one by address, with its ref,
     clone path and, for an address, its git identity.
  3. **Roles and harnesses**: **Use the default roles** / **Use the default
     harnesses**, or the roles and harnesses each source offers (fetched on
     **Show contents**, once per wizard), and per selected role its harnesses,
     image needs and initial path. A role's harnesses are the team's ones it
     declares until **Use the team's harnesses** is switched off; then its own
     list offers only the harnesses the role declares — a harness the role
     defines (`definition:` in its `role.yaml`) shows where — and need not be
     a subset of the team's (#1733). `shell` is in no picker. Nothing else
     turns an inherited list into the role's own.
  4. **Tasks and schedules**: per selected role, each task it declares:
     selected, its schedule switch (the role's, on or off — `suspend`), its
     cron expression and its arguments, the role's own values as placeholders.
     A role whose tasks render on two or more harnesses (its pin, else the
     team's harnesses the role declares) also gets one switch per harness under
     the task's schedule: **Same as the task**, **On** or **Off** — the task
     entry's `harnesses.<harness>.suspend` (#1668), the change
     `kuke team task enable` / `disable --harness` makes. A per-harness cron is
     edited in **Edit as YAML**; the form keeps it. A role on one harness shows
     no per-harness switch.
  5. **Credentials**: the team's connector choices (method and identity), or
     the defaults' — for a method that keeps its login in the state volume
     the identity picker lists the connector's login identities (with their
     status, the system default `default-agent-<harness>-state` among them),
     and empty is **Own per role**; for a token method it lists the Secrets
     of realm `default`. **Per-role access** (#1649): per selected role, one row per
     connector a team can give a role (one that authenticates no harness and
     is not a registry credential — `github` and `git` today), with a switch,
     an identity picker (that connector's stored identities, or **Default**)
     and what the role's Configs resolve. A connector the role's Configs
     resolve without the team asking shows **Required by the role** and no
     switch; while the role list is inherited the rows are disabled. A switch
     makes the change `kuke team connector enable` / `disable` makes; and the
     missing secrets of the last preview.
  6. **Review**: **Preview** shows the plan — where the declaration came from,
     sources with their commits, each role × harness with Config, image, tasks
     and components, the Configs to create, re-render and prune, missing
     secrets and notes, and the composed YAML — and **Add team** applies it.
     A harness a role defines that is not installed yet is a note naming the
     harness, its Source and path, and the role; a definition that conflicts
     with the installed harness is an error naming both, and **Apply** stays
     disabled.
     Adding a name that is stored asks before replacing its declaration (the
     CLI's `--force`).
- **A team's page** (`#/teams/<name>`) is built around the team's roles
  (#1920) and shows the whole setup as it composes. The header row holds
  **← Back to teams**, **Edit**, **Export**, **Reapply** (recompose at once
  from the stored declaration and its recorded source commits,
  `kuke team apply NAME`), **Update** and **Delete** after a confirmation,
  which reports the Configs and blueprints removed, the cells still running
  and the state volumes kept. The system teams have no **Update** and cannot be
  deleted. Then, in order:
  - **Team overview**, a panel with no heading: the facts, label above value —
    **Project** (the stored Source, linked to the Sources page, and its
    address), **Ref**, **Realm** and **Configs**, or "No project" and no Ref —
    then Reapply's description and the notes and alerts: the project ref
    changed note with **Preview update**, the system-team sentence, **The team
    does not resolve** and **The team's setup could not be read**. The Update
    panel and Reapply's outcome sit under it.
  - **Roles**, the page's lead: one row per role with where it comes from
    (source and path), its image needs, its harnesses, marked **per-role**,
    **team** or **inherited from the defaults**, selected tasks, its
    connectors — a `needs-connector` badge per connector a Config of the role
    does not resolve, linked to that connector's identities, or how many it
    has when all resolve — and the role's own Configs, linked. A Config of the
    team that belongs to no role row and no task is in a last row, **other**,
    so each Config is linked once.
  - **Tasks**, when the team renders a task Config: one row per task Config,
    `<role> / <task>` on its harness, Scheduled, Suspended or By hand, the
    cron and timezone, next and last fire, and the linked Config. A task's
    last error is a line under its row. Concurrency, active cells and skipped
    fires are on the Config's page.
  - **Connectors**, collapsed, its row saying how many of the connectors the
    team's Configs resolve need an identity: the team's choices, then per role
    and Config each connector with its method, identity, the level the
    identity comes from, **Needs identity** when it is unresolved and whether
    the team or the role definition asks for it — the rows of
    `kuke team connector list`.
  - **Sources and harnesses**, collapsed, its row naming the project, the
    other sources and the harnesses: one Sources table, the project first, each
    with its stored Source, address, ref, clone path and git identity, then the
    harnesses.

  Each list is badged `declared` or `inherited` from the defaults, and the two
  collapsed sections remember being opened. **Applied** comes last after a
  Reapply. When the team's setup cannot be read, the page shows Team overview
  and the team's Configs.

- **Update** (`kuke team update NAME`, #1849) opens a panel on the team's page
  with what would change: the same two-column diff as a cell's drift, one per
  changed document, between the stored team and the team after the update. Each
  column heading has the commit of every source. The left one says **Not
  recorded** when there is none, and whether the stored team was edited since
  its last import. A team that does not record whether it uses
  `kuketeam.yaml` gets a checkbox for it, off by default, when the repository
  has one. Only **Apply**, at the panel's bottom right, writes; **Cancel**
  beside it closes the panel. With no changes the panel says **Up to date** and
  has no **Apply**. When only commits changed, **Apply** records them. A
  preview that is out of date is not applied: the panel offers to load a new
  one, which is applied only by another click. The result lists the running
  cells to restart or recreate. Saving a new project ref in **Edit** offers an
  update on the team's page. Teams share blueprints, so the panel also names
  the other teams' Configs that a changed one reaches; recorded commits
  [do not prevent that](site/concepts/team.md#source-versions).
- **Edit team** (`#/teams/<name>/edit`) is the wizard's steps 2 to 6 filled
  from the stored team, with the project ref at the top of step 2: a task's
  schedule is switched on or off and its cron expression and arguments
  changed without YAML, and a role's per-connector switch turned on or off.
  What the form does not show — `spec.secrets`, a role's `needs.secrets`, a
  source's long-form `git` block — is kept; a switch the user did not touch
  writes nothing, so a legacy `needs.secrets: [gh-token]` opt-in keeps its
  spelling. **Edit as YAML** edits the whole declaration (`kuke team apply -f`).
- **Export** (`#/teams/<name>/export`, `kuke team export NAME`) shows the team
  as a repository's `kuketeam.yaml`, with **Keep host fields**
  (`--host-fields`) and **Write inherited lists out** (`--explicit-defaults`),
  **Copy** and **Download**.

**Manage → Sources** (`#/sources`) lists every stored
[Source](site/manifests/source.md) — those `kuke create source` stored and
those a team's declaration defined — with its address, ref, git identity and
the teams (and defaults) that use it. A Source belongs to no team and has no
clone path. Search matches a Source's name and address, and shows the number of
results. Each row can open, edit and delete its Source. A Source's page
(`#/sources/<name>`) lists its uses. **Show contents** (`kuke source show`)
fetches it and lists the roles and harnesses it offers. Each role has a
**Default** toggle (`kuke team defaults set`), after which the page names the
teams that inherit the defaults — they change only when reapplied. Each
harness links to its installed Blueprint, where its default toggle is (#1733).

- **New source** (`#/new-source`), in the list's page heading, is
  `kuke create source`: name, address, ref and git identity. The new Source's
  page opens afterwards. If the name is taken, nothing is written and the form
  links to the stored Source.
- **Edit** (`#/sources/<name>/edit`), on the page and on the row, is the same
  form filled in from the stored Source. The name cannot be changed. **Save
  source** fetches the repository and replaces the stored Source
  (`POST /api/sources` with `force`). If teams or the defaults use the Source, a
  confirmation names them before anything is sent. Afterwards the Source's page
  names the teams to reapply, because a changed Source reaches a team only on
  its next apply. If the save is refused, the form keeps what was typed. Changes
  made elsewhere since the form opened are overwritten.

  Unlike `kuke create source --force`, which replaces all of `spec.git`, a save
  keeps the [git settings](site/manifests/source.md#specgit-object-optional) the
  form does not show: `author`, `committer`, `credential`, `signing` and `sign`.
  If the git identity is not changed, it also keeps its scope. A newly chosen
  identity is read from realm `default`, and **Default** removes the identity.
  A clone offers `credential` to the host in the Source's URL, so a save that
  moves a Source with a stored `credential` to another host is refused and
  writes nothing. Set the new URL and its credential with `kuke apply`, or
  replace the Source and all of `spec.git` with `kuke create source --force`.

- **Delete**, on the page and on the row, is `kuke delete source` after a
  confirmation that names the Source. If the page already knows that teams or
  the defaults use it, the confirmation lists those uses and cannot be
  submitted. If kukeond refuses because the Source is in use, the confirmation
  shows its message, which names the uses.

Preview and apply are separate requests and each composes from scratch, so a
branch may move between them; the apply result is authoritative.

## Options and permissions

- `--listen host:port`: the bind address, `localhost:5129` by default. The host
  is `localhost` (pinned to `127.0.0.1`, no DNS lookup), a literal IPv4 address,
  or a bracketed IPv6 address, including `0.0.0.0:5129` and `[::]:5129` for all
  interfaces. Other hostnames, a missing port, and an out-of-range port are
  rejected. Port 0 selects an available port; the printed URL always includes the
  actual bound port. A port conflict fails with a diagnostic. `--port` was removed;
  use `--listen localhost:<port>`.
- `--url <origin>`: the single browser origin the server accepts, for example
  `http://localhost:5129` or `https://kukeon.example.com`. It takes an `http` or
  `https` scheme, a host, and an optional port (the scheme default when omitted),
  and nothing else: a path (including a trailing `/`), query, fragment, or
  userinfo is rejected. The port may differ from the `--listen` port, so the UI
  works behind port mapping or a reverse proxy.
- `--configuration`, `KUKE_CONFIGURATION`, `--host`, and `KUKEON_HOST` follow the
  normal client configuration rules. The endpoint must use the supported Unix
  socket transport. `KUKEON_NO_DAEMON` does not enable direct storage access.

The invoking user needs permission to connect to the configured kukeond socket.
The server never escalates privileges. If connection fails, the shell remains
available and API requests can be retried. A new connection is opened for each
request, allowing recovery after the daemon restarts.

At startup the server prints `Listening on http://<host:port>`,
`Accepted browser origin: <--url value or any>`, and the login hint: user `root`
and the command that prints the password.

Host and Origin are checked by one policy on every route: static assets, API
GETs, JSON mutations, and the attach and exec WebSockets.

- **With `--url`**, a request's Host must be the `--url` host and port, and any
  Origin it sends must be the `--url` origin. Anything else, including a request
  carrying more than one Origin, gets a 403. Host is pinned too because browsers
  omit Origin on same-origin GETs, so the Host check is what stops a
  DNS-rebinding page from reading the API.
- **Without `--url`** (the default, including the default `localhost:5129`
  bind), the policy accepts any Host and any Origin. A request carrying more
  than one Origin is still rejected, and the terminal WebSockets still refuse
  an Origin whose host and port differ from the request's Host.

Every `/api/` route, the attach and exec WebSockets included, needs the [sign-in](#sign-in):
a `kukeon_session` cookie from `POST /api/login`, or the password as an
`Authorization: Bearer <password>` header. A request without either gets
`401 unauthenticated`; there is no flag to turn this off, and loopback binds are
not exempt. Static assets stay public. The Host/Origin policy and the security
headers apply to the session routes too. No CORS allowance is provided.
Mutations, `POST /api/login` and `POST /api/logout` included, require
`Content-Type: application/json`.

- `GET /api/session` answers `200 {"user":"root"}` with a valid session (and
  extends the cookie) and `401` without one.
- `POST /api/login` with `{"username":"root","password":"…"}` answers `200` and
  sets the cookie: `HttpOnly`, `SameSite=Strict`, `Path=/`, and `Secure` when
  `--url` is `https`. A wrong user and a wrong password get the same
  `401 invalid_credentials`. Without the `web-ui-admin` secret it answers
  `503 login_not_initialized`, naming `sudo kuke init`.
- `POST /api/logout` expires the cookie.

A request that carries credentials while kukeond is unreachable gets
`503 unavailable`, never a success: the server checks them against the secret
through the daemon. The password and the cookie never appear in the server's
output, logs, or error bodies.

**Without `--url` the server checks the origin of terminals and mutations, but
does not pin Host.** WebSocket upgrades are not subject to CORS, so the attach,
exec and screen sockets refuse a handshake whose `Origin` is not the address
the browser connected to: a page on another site, or on another port of the
same host, cannot open a cell terminal. Every mutation requires
`Content-Type: application/json`, which a cross-site page cannot send without a
CORS preflight, and the server grants none. With no Host pin, a DNS-rebinding
page can still reach the API under its own name. Pass `--url` with the address
you browse to (for the default bind, `--url http://localhost:5129`) to pin Host
and Origin to it.

**`kuke serve` speaks plain HTTP.** When `--listen` is not a loopback address,
the server prints a warning on stderr: the password and the session cookie cross
the network unencrypted. Expose it only on trusted networks, or behind a proxy
that adds TLS (and pass the `https` `--url`, so the cookie is `Secure`).

```sh
# All interfaces, any Host.
kuke serve --listen 0.0.0.0:5129
# All interfaces, but only a browser at http://localhost:5129 is accepted;
# a browser at http://192.168.1.5:5129 gets a 403.
kuke serve --listen 0.0.0.0:5129 --url http://localhost:5129
```

## Cloud link

`kuke serve --cloud-link <url>` also serves the API to a cloud relay over an
outbound, mutually authenticated WSS link, so the relay reaches this host with
no inbound port (issue #1755). Enroll the host first with
`kuke cloud enroll <token>`, which stores the credential as Secret
`cloud-link@kuke-system`; `kuke cloud status` shows the enrollment and the link
state. The full reference is [kuke cloud](site/cli/kuke-cloud.md).

Over the link the server answers the same `/api` routes as locally, the attach
and exec WebSockets included, minus `POST /api/login` and `POST /api/logout`;
`GET /api/session` answers the relay's user. The static UI is not served over
the link. There is no local sign-in and no Host/Origin pin on link requests:
instead each request must carry a user identity signed by the relay's key, and
one with a missing or invalid signature gets `401 unauthenticated`. Each served
request is logged on stderr with the relay's user (`cloud link request
user=<user> method=<method> path=<path>`), and each refused one as `cloud link
request rejected` with the reason.

## Read-only API

All endpoints use same-origin HTTP GET and return JSON:

| Path                 | Result                                                                  |
| -------------------- | ----------------------------------------------------------------------- |
| `/api/connection`    | Configured daemon `endpoint`; this is configuration, not a health probe |
| `/api/capabilities`  | The `kuke` version and the API features this server provides (below)    |
| `/api/daemon/health` | Connectivity check result; always HTTP 200 (see below)                  |
| `/api/daemon/logs`   | One bounded chunk of kukeond's own log stream (see below)               |
| `/api/realms`        | Realm documents from kukeond (passwords blanked), or `[]` when empty    |
| `/api/realms/{name}` | Selected realm document (passwords blanked)                             |

Scoped endpoints follow the same hierarchy. Each collection returns `[]` when
empty; append `/{name}` for its document:

- `/api/realms/{realm}/spaces`
- `/api/realms/{realm}/spaces/{space}/stacks`
- `/api/realms/{realm}/spaces/{space}/stacks/{stack}/cells`
- `/api/realms/{realm}/spaces/{space}/stacks/{stack}/cells/{cell}/containers`

Append `/cgroup` to a realm, space, stack, cell, or container detail path to read
that resource's cgroup configuration and live values from kukeond (for example,
`/api/realms/{realm}/cgroup`). See [Cgroup details](#cgroup-details).

Append `/network` to a space, cell, or container detail path to read that
resource's declared networking and runtime network facts from kukeond (for
example, `/api/realms/{realm}/spaces/{space}/network`). See
[Network details](#network-details).

`/api/realms/{realm}/image-inventory` returns
`{ "realm", "namespace", "images": [...] }` for the images in that realm's
containerd namespace (`images` is `[]` when empty). Append
`/{reference}` (URL-encoded, or with its literal `/` separators) for
`{ "realm", "namespace", "image": {...} }`. Each image carries `name`, `size`,
`createdAt`, `digest`, `mediaType`, and `labels`; `size` and `createdAt` are
`null` when containerd cannot resolve them. See [Images](#images). Separately,
`/api/realms/{name}/images` lists the realm's declared `spec.images`.

`/api/capabilities` returns `{ "version", "features" }`: `version` is the
`kuke` build serving the UI, and `features` lists a stable identifier for each
API area it serves. The answer depends only on the build: it never contacts
kukeond. Like every other route it needs a signed-in session.

| Feature         | API area                                                                      |
| --------------- | ----------------------------------------------------------------------------- |
| `resources.v1`  | Realm, space, stack, cell, and container reads, creation, and lifecycle       |
| `catalog.v1`    | Blueprints, configs, volumes, and secrets                                     |
| `images.v1`     | Realm images, the image inventory, and registry credentials                   |
| `connectors.v1` | The connector catalog, identities, and defaults                               |
| `teams.v1`      | Stored teams, the team form, and team actions                                 |
| `sources.v1`    | Stored Sources                                                                |
| `agents.v1`     | Agent templates and New agent                                                 |
| `attach.v1`     | The [attach](#attach-to-a-terminal) WebSocket, screenshots, terminal activity |
| `exec.v1`       | [Exec in a container](#exec-in-a-container)                                   |
| `health.v1`     | Majordomo's health reports and sweeps                                         |
| `daemon.v1`     | The daemon connectivity check and its logs                                    |

An identifier never changes meaning: an incompatible change to an area ships
as a new identifier (`attach.v2`) beside the old one. A console that embeds
`@kukeon/console` with extensions reads this list once per sign-in and hides
each extension whose `requires` names a feature the host does not list; its
routes show an "Update this host" notice instead. A host from before this
route answers it 404, which the console treats as listing no features.
`kuke serve` mounts no extensions and does not read it.

`/api/daemon/health` returns `{ "status", "endpoint", "daemonVersion",
"serverVersion", "checkedAt", "latencyMs", "error" }`. `status` is `reachable`,
`unavailable`, `permission_denied`, `daemon_outdated`, or `failed`.
`daemonVersion` is present only when the daemon is reachable, and `error`
(`{ "code", "message" }`) only when it is not.

`/api/daemon/logs?offset={n}&maxBytes={m}` returns `{ "source", "data",
"start", "next", "size", "truncated", "more", "reset" }`:

- `offset` defaults to `-1`, which reads the newest output. A byte offset
  reads forward from that point; pass the previous `next` to follow.
- `maxBytes` defaults to 65536 and must be at most 1048576.
- `data` contains only complete lines. A line still being written is returned
  once it ends; `next` points to its first byte. A single line longer than
  `maxBytes` is returned in pieces.
- `truncated` means earlier output exists before `start`. `more` means
  complete output past `next` was already available.
- `reset` means `offset` was past the end of the file because the log was
  truncated or replaced, so the newest output was returned instead.
- If kukeond has no log file to read, the error code is `log_unavailable`
  (404).

`/api/realms/{realm}/spaces/{space}/stacks/{stack}/cells/{cell}/containers/{name}/log?offset={n}&maxBytes={m}&stream={s}`
returns one chunk of a container's output stream as `{ "source", "data",
"start", "next", "size", "truncated", "more", "stream" }`. It reads the same stream as
`kuke log`: the terminal capture of an attachable container, or the runtime
log of any other container. `start`, `next` and `size` are byte offsets into
that file. The stream is found from the cell's
specification, so a stopped cell's last output can still be read.

- `offset` defaults to `-1`, which reads the newest `maxBytes`. A byte offset
  reads forward from that point; pass the previous `next` to follow.
- `maxBytes` defaults to 65536 and must be between 1 and 1048576. Any other
  `offset` or `maxBytes` is `invalid_request` (400).
- `data` is base64 (`null` for an empty chunk). For a runtime log, a
  supervisor log, or the raw capture of a container started before the
  recording format, it is the bytes as stored: nothing is held back waiting
  for a newline and nothing is re-encoded. An attachable container's capture
  is an asciicast v2 recording (`capture.cast`), and `data` is the terminal
  output of the whole event lines between `start` and `next`, decoded: escape
  sequences are kept, bytes that are not valid UTF-8 are not. A line still
  being written is held back until it is complete, a line longer than
  `maxBytes` is still returned whole, a tail read (`offset=-1`) starts at the
  first whole line, and a chunk of headers and resize events only has empty
  `data` while `next` advances.
- `truncated` means earlier output exists before `start`. `more` means
  output past `next` was already available. A `size` smaller than the
  caller's cursor means the stream was truncated or replaced; read the tail
  again.
- `stream` defaults to `terminal`. `stream=supervisor` reads the terminal
  supervisor's (kuketty's) own log instead, as `kuke log --supervisor` does;
  any other value is `invalid_request` (400). `stream` in the reply echoes
  what was served. The web UI has no control for it yet.
- A container with no stream file yet returns `log_unavailable` (404), as do
  `stream=supervisor` on a non-attachable container and on a supervisor log
  that `tty.logFile` moved outside `/run/kukeon/tty`. A missing cell or
  container returns `not_found` (404), and a kukeond that predates the route,
  or `stream=supervisor`, returns `daemon_outdated` (501).

`/api/realms/{realm}/spaces/{space}/stacks/{stack}/cells/{cell}/containers/{name}/recording`
lists the retained segments of an attachable container's terminal recording,
running or stopped, as `{ "format", "segments": [{ "seq", "size",
"compressed", "live" }] }`. It is the whole recording sbsh keeps — the closed
segments it rotated and the live one it still appends to — not only the live
segment the log route reads, and it is what the web UI's Replay view plays.

- `format` is `asciicast` (an asciicast v2 recording, `capture.cast`) or `raw`
  (the raw capture of a container started before the recording format, which
  has no timing). kukeond knows it from the file name, never from the bytes.
- `segments` are oldest first, the live segment last. `seq` orders them;
  `size` is the stored size in bytes when listed (the gzip size of a
  `compressed` segment); `live` marks the segment still being written. The
  live segment's `seq` is the one it keeps when sbsh rotates it, so after a
  rotation the same `seq` names a closed segment. A container with no output
  yet returns an empty list.

`/api/realms/{realm}/spaces/{space}/stacks/{stack}/cells/{cell}/containers/{name}/recording/segments/{seq}?offset={n}&maxBytes={m}`
returns one chunk of a segment's bytes as stored, as `{ "data", "start",
"next", "size", "more", "compressed", "live" }`. kukeond neither decompresses
nor parses them: a closed segment is usually gzip, about a tenth of its raw
size, so one segment is about one read at the bound. The browser decompresses
and decodes.

- `seq` is a listed segment's sequence number (an unsigned integer).
  `offset` is a byte offset into the stored bytes and defaults to `0`; pass the
  previous `next` to continue. `maxBytes` has the log route's default (65536)
  and bounds (1 to 1048576). Any other `seq`, `offset` or `maxBytes` is
  `invalid_request` (400).
- `data` is base64 of the stored bytes, gzip when `compressed`. `more` means
  bytes past `next` were already stored. An `offset` past `size` returns no
  data and leaves `next` at `offset`.
- `live: false` on a segment that was live when listed means sbsh rotated it.
  A client following the live segment by offset then reads that segment again
  from `0` (it may now be compressed), drops the events it already holds, and
  lists the recording again to find the new live segment.

Both routes read through kukeond, so the web server opens no host file and
they work through `kuke serve --host`. A non-attachable container returns
`recording_unavailable` (404), a missing cell or container `not_found` (404), a
segment pruned after it was listed `segment_gone` (404; list again), and a
kukeond that predates the routes `daemon_outdated` (501).

`/api/realms/{realm}/spaces/{space}/stacks/{stack}/cells/{cell}/screenshot?container={name}`
returns a cell's rendered terminal screen as text, the same sbsh `Screenshot`
read as `kuke screenshot`, as `{ "container", "cols", "rows", "cursorX",
"cursorY", "cursorVisible", "altScreen", "text" }` (no ANSI rendering). The
[Workbench grid](#workbench-grid) makes one request per tile. A screenshot does
not attach, and the terminal bytes never traverse kukeond.

- Without `?container=`, the server picks the cell's `spec.tty.default` when
  that container is attachable and not root, otherwise the first non-root
  attachable container in list order. Unlike `kuke screenshot`, several
  attachable containers are not an error.
- A cell that is not live, a cell with no attachable container, a container
  that is not attachable, and a container task that is not running return
  `screen_unavailable` (404). A missing cell returns `not_found` (404). Any
  other failure keeps its usual code, for example `unavailable` (503).

`/api/terminal-activity?cell={realm}/{space}/{stack}/{cell}&cell=…` returns the
output counters of many cells' terminals in one request, for
[Unread terminal output](#unread-terminal-output). For each cell it picks the
container as the screenshot route does without `?container=` and makes one sbsh
`Activity` read; like a screenshot it never attaches, does not count against
terminal connections, and leaves the terminal's `Attachers` and
`LastAttachedAt` alone. The answer lists the cells in request order:

```json
{
  "cells": [
    {
      "scope": ["default", "default", "default", "kukeon-dev-0"],
      "container": "main",
      "startedAt": "2026-11-26T10:00:00Z",
      "bytesOut": 48213,
      "bytesIn": 311,
      "idleMs": 12840
    },
    {
      "scope": ["default", "default", "default", "stopped-cell"],
      "unavailable": "not_live"
    }
  ]
}
```

- `startedAt` is when the terminal began counting; `bytesOut` and `bytesIn`
  restart from zero when it changes. `idleMs` is how long the terminal has
  produced no output, measured by the terminal (0 before any output).
- `unavailable` is `not_found` (no such cell), `not_live` (the cases the
  screenshot route reports as `screen_unavailable`: cell or task not running,
  no attachable container, stale socket), `unsupported` (the terminal runs an
  sbsh without `Activity`: every cell started before the upgrade, until it is
  restarted) or `error` (anything else). A failing cell never fails the
  request.
- Cells are read at most eight at a time, each within two seconds; one that
  takes longer is reported `error`.
- More than 100 `cell` parameters, a scope without four non-empty segments, or
  an unsafe segment is `invalid_request` (400).

`/api/usage` returns the memory and CPU use of everything kukeon runs, of each
realm and of each cell in one request, so a page does not read a `/cgroup`
route per cell. kukeond reads the cgroups; each cgroup already accounts for
everything below it, so `total` is the root of kukeon's cgroup tree
(`cgroupRoot`, `/kukeon` by default) and nothing is summed:

```json
{
  "readAt": "2026-12-10T09:00:00.123456Z",
  "host": {
    "cpus": 4,
    "memoryBytes": 8589934592,
    "source": "host",
    "cpusSource": "host",
    "memorySource": "host"
  },
  "total": {
    "cgroupPath": "/kukeon",
    "exists": true,
    "memoryCurrent": { "state": "set", "raw": "524288000", "value": 524288000 },
    "cpuUsageUsec": { "state": "set", "raw": "91250000", "value": 91250000 }
  },
  "realms": [
    {
      "name": "default",
      "cgroupPath": "/kukeon/default",
      "exists": true,
      "memoryCurrent": {
        "state": "set",
        "raw": "314572800",
        "value": 314572800
      },
      "cpuUsageUsec": { "state": "set", "raw": "52000000", "value": 52000000 }
    }
  ],
  "cells": [
    {
      "scope": {
        "kind": "cell",
        "realm": "default",
        "space": "default",
        "stack": "default",
        "cell": "web"
      },
      "cgroupPath": "/kukeon/default/default/default/web",
      "exists": true,
      "memoryCurrent": {
        "state": "set",
        "raw": "209715200",
        "value": 209715200
      },
      "memoryMax": { "state": "max", "raw": "max" },
      "cpuUsageUsec": { "state": "set", "raw": "4120000", "value": 4120000 },
      "cpuMax": { "state": "max", "raw": "max 100000", "periodMicros": 100000 },
      "tightest": {
        "container": "app",
        "memoryCurrent": {
          "state": "set",
          "raw": "201326592",
          "value": 201326592
        },
        "memoryMax": { "state": "set", "raw": "268435456", "value": 268435456 }
      }
    }
  ]
}
```

- `readAt` is when kukeond read the values. `cpuUsageUsec` is cumulative, so
  a CPU rate is the difference of two responses' `cpuUsageUsec` divided by the
  difference of their `readAt`.
- Values keep the shape of [Cgroup details](#cgroup-details): `state` is `set`,
  `max`, `absent` or `unreadable`, and `value` is present only for a number.
  An absent, unreadable or `max` value never reads as `0`.
- `host` is the capacity kukeon's cgroup tree can use: the smaller of the
  machine's (online CPUs, `MemTotal`) and the tightest `cpu.max`,
  `cpuset.cpus.effective` or `memory.max` on the root of the tree or any cgroup
  above it. In nested mode that includes the enclosing container's limits.
  `cpusSource` and `memorySource` are `host` or `cgroup` for each value, and
  `source` is `cgroup` when either one is. A value kukeond cannot determine is
  left out.
- Cells rarely carry a memory limit of their own, because kukeon writes memory
  limits per container. `tightest` names the container of the cell whose
  `memory.current / memory.max` is highest among those that have a limit, and is
  left out when none has one.
- A realm or cell whose cgroup does not exist, or whose cgroup path is not
  recorded yet, has `exists: false` and no values. A cell whose cgroup
  disappears during the read is reported the same way and never fails the
  request.
- A kukeond built before the request answers `daemon_outdated` (501).

Each name is a URL-encoded path segment. Collections return daemon documents,
except containers, whose collection returns daemon container specs. Realm
registry passwords are blanked (see [Registry credentials](#registry-credentials))
and cell and container environment values are omitted; no other fields are
filtered, and no direct resource-store reads are made.

Errors use `{ "error": { "code": "...", "message": "..." } }`:
`permission_denied` (403), `not_found` (404), `log_unavailable` (404),
`screen_unavailable` (404), `invalid_request` (400), `unauthenticated` (401),
`invalid_credentials` (401), `daemon_outdated` (501), `login_not_initialized`
(503), or `unavailable` (503). `daemon_outdated` means the
running kukeond predates the request (for example the `/cgroup` route against a
daemon built before it); redeploy kukeond with the same build as `kuke`. Requests
time out after ten seconds, except `/api/terminal-activity`, which bounds each
cell to two seconds instead. Responses are not cached.

```sh
kuke serve --listen 127.0.0.1:5129
PASSWORD=$(kuke get secret web-ui-admin --realm kuke-system -o json | sed -n 's/.*"password": "\(.*\)".*/\1/p')
curl -H "Authorization: Bearer $PASSWORD" http://127.0.0.1:5129/api/realms
```

## Layout and appearance

The sidebar holds the kukeon brand (a link to the Workbench grid), the view's own list (the cells in Workbench, the Manage
navigation in Manage, and on the Settings page the Manage navigation with the Settings navigation below it), and daemon connection and version information. The
toolbar holds the **Workbench | Manage** switch, **New**, **Majordomo**,
**Refresh**, and the user menu; its breadcrumb starts at **Workbench** or
**Overview** for the current view. Existing `#/dashboard`, `#/health`,
resource, catalog, and hierarchy bookmarks still open their pages; browser
history keeps working across both views.

The user menu (the avatar after **Refresh**) shows the signed-in user, links to
**Settings** and to **Get started** (the Workbench with its
[Get started](#get-started) card shown again), and has **Sign out**. Enter or Space opens the menu and Escape
closes it; focus returns to the avatar.

### Settings

**Settings** is a page, not a dialog: `#/settings` is its **General** section
and `#/settings/profile` its **Profile** section; an unknown section shows
General. On it the sidebar keeps the Manage navigation, with the **Settings
navigation** below it, one link per section; the collapsed rail carries no cell
dots. Each setting is a row: its label and note lead, and its control — a
switch, a select or radio choices — sits at the row's end. Opening it closes no
terminal session, and Back and Forward restore it like any other page.

Settings are per-browser preferences, applied at once and stored in this
browser only (they survive a reload when local storage is available); a missing
or unreadable value reads as the default. Nothing is stored in kukeond.

The console is dark only: it renders dark whatever the browser or device
prefers, and Settings has no appearance or theme control. A light or system
choice stored by an older console (`kukeon-theme`) is ignored and removed.

**Profile**

| Group          | Setting                         | Default            | Storage key                           |
| -------------- | ------------------------------- | ------------------ | ------------------------------------- |
| Terminal       | Show starting screens           | on                 | `kukeon-terminal-screens`             |
| Terminal       | Skip the boot screen            | off                | `kukeon-terminal-skip-boot-screen`    |
| Terminal       | Show system notices             | on                 | `kukeon-system-notices`               |
| Terminal       | Terminal limit                  | 20                 | `kukeon-terminal-limit`               |
| Refresh        | Refresh interval                | 10 s               | `kukeon-refresh-seconds`              |
| Refresh        | Unread check interval           | 2 s                | `kukeon-unread-poll-seconds`          |
| Refresh        | Thumbnail refresh interval      | 5 s                | `kukeon-grid-screen-seconds`          |
| Refresh        | Mark unread after quiet for     | Off                | `kukeon-unread-quiet-seconds`         |
| Cell list      | Cell list style                 | Agent              | `kukeon-cell-list-style`              |
| Cell list      | Default Group by                | `kukeon.io/config` | `kukeon-default-group-by`             |
| Sidebar        | Show cell scope in sidebar      | on                 | `kukeon-sidebar-show-scope`           |
| Sidebar        | Show terminal status in sidebar | on                 | `kukeon-sidebar-show-terminal-status` |
| Sidebar        | Show unread bytes               | off                | `kukeon-show-unread-bytes`            |
| Sidebar        | Show search in sidebar          | off                | `kukeon-sidebar-show-search`          |
| Sidebar        | Show Group by in sidebar        | off                | `kukeon-sidebar-show-group-by`        |
| Sidebar        | Show stopped cells in sidebar   | on                 | `kukeon-sidebar-show-stopped`         |
| Sidebar        | Group agents by team            | on                 | `kukeon-sidebar-group-by-team`        |
| Workbench grid | Show search in grid             | on                 | `kukeon-grid-show-search`             |
| Workbench grid | Show Group by in grid           | on                 | `kukeon-grid-show-group-by`           |
| Workbench grid | Show resource usage             | on                 | `kukeon-grid-show-usage`              |

- **Show starting screens**: a Pending cell's terminal area shows the
  [starting screen](#starting-screen-and-boot-screen) instead of its log.
- **Skip the boot screen**: wait on the starting screen until the container's
  setup is done, then attach straight to the workload's terminal. Needs **Show
  starting screens**.
- **Show system notices**: show the [system notices](#system-notices) of the
  terminals this browser has attached as toasts.
- **Terminal limit** (10, 20, 30, 50 or 100): how many terminals this tab can
  hold. It counts the main view and the side panel, plus dropped sessions until
  they are detached. At the limit, new attaches and **Reconnect** are refused
  with "Terminal limit reached." A change applies without a reload; lowering
  it below the terminals already open closes none of them. A stored value that
  is not offered reads as the default. Only the browser enforces it.
- **Refresh interval** (5, 10, 30 or 60 s): how often the inventory is read
  while the tab is visible.
- **Unread check interval** (1, 2, 5, 10 or 30 s): how often the unread marks
  are checked; see [Unread terminal output](#unread-terminal-output).
- **Thumbnail refresh interval** (2, 5, 10 or 30 s): how often the Workbench
  grid's terminal thumbnails and its [resource usage](#resource-usage) are
  read.
- **Mark unread after quiet for** (Off, 1, 3, 5 or 10 s; Off is stored as `0`):
  how long a terminal must be quiet before new output marks its cell. Off
  marks it on the first new byte.
- Each interval is its own setting: none follows Refresh interval, and a
  change applies to the next request without a reload. A stored value that is
  not offered reads as the default.
- **Cell list style**: **Agent** or **Default**; see
  [Agents and instances](#agents-and-instances).
- **Default Group by** and the two **Show Group by** switches apply to the
  Default style only; see [Group by](#group-by).
- **Show cell scope in sidebar**: the Workbench sidebar's
  `realm / space / stack` line and per-cell scope. Search by scope and the
  Workbench grid tiles are unaffected.
- **Show terminal status in sidebar**: the `Terminal attached /
connecting / disconnected / interrupted` text on sidebar cells.
- **Show unread bytes**: the amount of unread terminal output beside each
  unread mark; see [Unread terminal output](#unread-terminal-output).
- **Show stopped cells in sidebar**: list `Stopped` and `Exited` cells in the
  sidebar and the collapsed rail; off lists active cells plus the open cell,
  with **Stopped · N**. See [Cell sidebar](#cell-sidebar-workbench).
- **Group agents by team**: one heading per team over the sidebar's agents;
  applies to the Agent cell list style. See
  [Agents and instances](#agents-and-instances).
- **Show resource usage**: the Workbench grid's usage strip and the figures
  on its tiles; off renders neither and makes no `GET /api/usage` request. See
  [Resource usage](#resource-usage).

### Catalog HTTP API

- `GET /api/catalog/{blueprints|configs|volumes|secrets}` lists resources.
- `GET /api/catalog/{kind}/{name}` reads a complete daemon-exposed document.
- `POST /api/catalog/{kind}/{name}/delete` deletes one resource through the
  daemon's `DeleteBlueprint`, `DeleteConfig`, `DeleteVolume`, or `DeleteSecret`.
- `GET /api/catalog/{blueprints|configs|volumes}/{name}/document` reads the
  stored document as YAML, without its status: `{ "document" }`. Secrets have no
  document or apply route.
- `POST /api/catalog/{blueprints|configs|volumes}/{name}/apply` replaces the
  stored document with `{ "document" }` through the daemon's `ApplyDocuments`.
- `POST /api/catalog/blueprints` creates a Blueprint from `{ "document" }`, also
  through `ApplyDocuments`.
- `POST /api/catalog/volumes/{name}` creates a Volume from
  `{ "reclaimPolicy"? }` through the daemon's `CreateVolume`.
- `POST /api/catalog/secrets/{name}` creates an untagged Secret, or replaces
  the material of a stored one, through the daemon's `CreateSecret`.

Optional list query parameters `realm`, `space`, `stack`, and (secrets only)
`cell` filter the scope subtree. Detail queries require `realm` and use the exact
scope coordinates. Deeper coordinates require every shallower coordinate;
non-secret cell scope and scope gaps return `invalid_request` (400). Names and
query values must be URL-encoded. Missing resources return `not_found` (404).
Secret responses never include `spec.data`.

The document and apply routes take the same scope query as a detail read. The
Blueprint create route takes none: the document names its scope. Both writes require
`Content-Type: application/json`, a body of at most 1 MiB with exactly one valid
document of the route's kind, and the same Host/Origin and session checks as
every other request; otherwise nothing is written and the answer is
`invalid_request` (400), or the check's own error. Apply also refuses a document
whose name, realm, space or stack is not the route's (400), a resource that is
not stored (`not_found`, 404) and a stored Config with the `kukeon.io/team`
label (`team_owned`, 409). Create refuses a name already stored in that scope
(`already_exists`, 409). These checks are made before the write, not atomically
with it. A document kukeond could not apply returns `document_refused` (422)
with kukeond's message unchanged. Success returns `name`, `scope` and kukeond's
`action`, with its `changes` and `warnings` when there are any.

The Volume create takes the detail scope query (`realm`, then optional `space`
and `stack`) and requires `Content-Type: application/json` with exactly one JSON
object of at most 1 KiB, and the same Host/Origin and session checks as every
other request. `reclaimPolicy` is `Delete`, also when it is left out, or
`Retain`; unknown fields, `connector` and `method` among them, are refused. A
name already stored in that scope returns `already_exists` (409) and writes
nothing; that check is made before the write, not atomically with it. A missing
realm, a scope gap, a cell scope, an invalid name and another policy return
`invalid_request` (400), and a scope that does not exist `not_found` (404).
Success returns `name`, `scope`, `reclaimPolicy` and `action`: `created`, or
`updated` when another write stored the name in between.

Delete takes the same scope query as a detail read. It requires
`Content-Type: application/json` with an empty body or `{}`, and the same
Host/Origin checks as every other request. A missing resource returns
`not_found` (404). A Secret still referenced by a cell, or a Volume mounted by a
running cell, returns `in_use` (409). Other daemon errors keep their usual
mapping. Every error message is the daemon's own text. A success returns
`kind`, `name`, `scope`, and `deleted`, and for Configs `backRefCells`: the
Cells that still carry the Config's lineage label.

The Secret write takes the detail scope query (`realm`, then optional `space`,
`stack` and, for a replace only, `cell`) and requires `Content-Type:
application/json` with exactly one JSON object of at most 256 KiB; unknown fields
are refused. The body is `{ "type"?, "replace"?, "value"?, "username"?,
"password"?, "privateKey"?, "passphrase"?, "publicKey"?, "certificate"?,
"knownHosts"? }`: `value` for `opaque` (a trailing newline is trimmed),
`username` and `password` for `basic-auth`, `privateKey` (a trailing newline is
added) and the optional rest for `ssh-key`. Without `replace` it creates: `type`
defaults to `opaque`, a cell scope is refused, and a Secret already stored under
that name and scope returns `already_exists` (409) and writes nothing. With
`replace` it replaces: a missing Secret returns `not_found` (404), the type is
the stored one (a different `type` is refused), and a Secret whose
`spec.connector` is set is refused with 400 naming the connector — rotate it
through the connector's identities route instead, since an overwrite would
erase the tag. Missing material, an unknown type, a type change, an unsafe name
or one starting with `.`, and a non-JSON or malformed body return
`invalid_request` (400); the server validates the material the way kukeond does
before sending it. The existence, type and tag checks read the stored Secret
before writing it and are not atomic: a concurrent write to the same name and
scope (another tab or `kuke create secret`) between the read and the write is
not detected. A success returns `{ "name", "scope", "type", "action" }`,
with `action` `created` or `updated`. No response or error ever contains the
submitted material.

### Connectors HTTP API

- `GET /api/connectors` returns the connector catalog: per connector `name`,
  `title`, `description`, `scopes`, `secretTypes`, `fields`, `optional`,
  `harness`, `group`, and `methods` (`name`, `component`, `default`,
  `delivery`, and the `slot`, `envName` or `mountPath` it delivers to). A
  connector whose delivery is code has a top-level `delivery` and no methods.
- `GET /api/connectors/status` returns, per connector, the number of `configs`
  that require it and `missing`: the Configs that resolve to no identity
  (`config`, `component`, `method`, `slot`, `delivery`, `message`).
- `GET /api/connectors/logins` returns every login identity (see
  [Identities page](#identities-page)). Each entry of its `usedBy` names a
  Config and the team `role` it runs — `<team>/<role>` from its
  `kukeon.io/team` and `kukeon.io/role` labels, or from the
  `kukeon.io/agent-team` annotation of a New agent copy; absent outside a team
  — so the Identities page needs no second read per row.
- `GET /api/connectors/defaults?realm=&space=&stack=` returns, per connector
  method, the default each level of that scope sets (`levels`, keyed `realm`,
  `space`, `stack`), the `effective` one and its `origin`, and `missing: true`
  when the `effective` one names a Secret that is not stored. Such a default
  does not resolve: an identity stored with `makeDefault` absent replaces it.
- `POST /api/connectors/{connector}/defaults` sets or clears one level's
  default. Body `{ "scope": {"realm","space","stack"}, "method", "identity" }`;
  the level is the deepest coordinate `scope` names, `identity` is a Secret
  reference (`name`, `realm`, optional `space` and `stack`), and `null` clears
  it. Response `{ "connector", "method", "scope", "level", "identity",
"action" }`.
- `POST /api/connectors/{connector}/account` reads the account a token of the
  github connector belongs to, for the identity form's commit author. Body
  `{ "value" }` (the token, sent only to GitHub and never stored or echoed);
  response `{ "login", "name", "email", "emailSource" }`, where `emailSource`
  is `public`, `primary` (the primary verified address, which needs the
  token's email permission) or `noreply` (GitHub's no-reply address). A token
  GitHub refuses is `422 token_refused`; GitHub unreachable is
  `502 github_unavailable`. Storing a github identity records the login it was
  checked against under the reserved identity key `kukeon.io/account`, on the
  linked git identity too; a lookup that fails stores the token without it. A
  kukeond built before that key refuses such an identity when it renders a
  cell, so upgrade kukeond before, or together with, `kuke serve`
  ([connectors](site/concepts/connectors.md#git)).
- `POST /api/connectors/{connector}/identities` creates or rotates an identity.
  Body `{ "scope", "name", "type", "identity" }` plus the material for the
  type: `value`, or `username` and `password`, or `privateKey` with optional
  `passphrase`, `publicKey`, `certificate` and `knownHosts`.
  `makeDefault: true` (with `method` for a connector with several) also makes
  the identity the connector's default at its own scope, `false` leaves the
  defaults alone, and an absent `makeDefault` makes it the default only where
  none resolves yet. `POST /api/connectors/git/import` takes the same three-way
  `makeDefault`. On a connector whose view carries
  `tokenForGit` (`{connector, hosts, username, name, tokenName}`), `git:
{name?, hosts?, author?, username?, makeDefault?}` also stores the same `value` as a
  basic-auth identity of the git connector, linked to it by the identity key
  `kukeon.io/token-from`; storing the identity again with `git` rotates the
  linked one. `git.makeDefault` is the git identity's own three-way choice: the
  top-level `makeDefault` is about the connector's default only, and neither
  sets nor replaces the other's. Both Secrets are checked before either is
  written. Response
  `{ "name", "scope", "connector", "type", "identity", "action" }`, plus `git`
  (the git identity, same shape) and `defaults` (each default set: `connector`,
  `method`, `scope`, `level`, `identity`, `previous`, `action`): the material
  is never echoed. A github identity stored without `git` also returns
  `staleGit`, a Secret reference to the git identity linked to it, when there
  is one: that identity was not rotated and keeps the previous token. A failure after the first write says what was stored and
  what was not.
- `POST /api/configs/connector` picks an identity for one Config, or clears the
  pick with a `null` identity. Body `{ "config", "connector", "identity" }`. A
  team-owned Config is refused. The response is the saved Config, plus
  `warnings` when the daemon stored it with one.

The POST endpoints require the exact same Origin and
`Content-Type: application/json`, and reject unknown fields. An identity of
the wrong connector or type, or an unknown connector, returns
`connector_invalid` (400). A render that leaves a required connector without
an identity returns `connector_unresolved` (409) from the preview and create
endpoints, which is what the **Set default** and **Pick for this Config**
actions answer. The Cell endpoints `/api/cells/from-config/preview` and
`/api/cells/from-config/create` additionally accept `connectors`: the
identities picked for that cell only, keyed by connector name, and `methods`:
the connector methods picked for that cell only, keyed by connector name (an
unknown method returns `connector_invalid`); their preview returns the
resolution of every connector under `connectors`.

A login identity another role uses can be picked or saved at the operator's
risk ([Sharing login volumes across roles](site/concepts/connectors.md#sharing-login-volumes-across-roles)).
The daemon then warns and names both roles, and the web UI shows that warning.
It does not block anything. For a cell, the preview's connector status carries
it as `warning`. A connector with a warning shows it next to its picker on
**New cell** and in the preview's Connectors table. The response of
`/api/cells/from-config/create` is the created Cell plus `warnings`, and the
created-cell notice repeats them. A Config saved by **Pick for this Config** or
by `/api/configs/from-blueprint/create` returns the daemon's `warnings` beside
the document. The UI shows them in the save notice or on **Config created**.
`warnings` is left out when there are none, so those responses stay the plain
document.

### Teams HTTP API

A declaration travels as a YAML string in both directions; only plans,
summaries and results are JSON. Every route that fetches from git is a `POST`
and gets the creation timeout; `POST /api/teams/init` gets the lifecycle
timeout (five minutes).

| Method | Path                                   | Purpose                                                                                                                      |
| ------ | -------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------- |
| `GET`  | `/api/teams`                           | `{ "teams": [summary] }`: the teams of realm `default`.                                                                      |
| `POST` | `/api/teams/init`                      | `kuke team init`: store the `kuke` and `default` teams. Response `{ "teams", "notes" }`. See below.                          |
| `GET`  | `/api/teams/{name}`                    | `{ "summary", "document", "view", "form" }`: one team; `document` is the stored Team as YAML.                                |
| `POST` | `/api/teams/draft`                     | What an add would start from, read without composing; writes nothing. See below.                                             |
| `POST` | `/api/teams/preview`                   | The plan of an add or an edit; writes nothing. Response `{ "plan" }`.                                                        |
| `POST` | `/api/teams`                           | Apply an add or an edit. Response `{ "plan", "result" }`.                                                                    |
| `GET`  | `/api/teams/{name}/export`             | `kuke team export NAME`: `{ "document" }`. `?hostFields=1` and `?explicit=1` are its two options.                            |
| `POST` | `/api/teams/{name}/reapply`            | Recompose a stored team (`kuke team apply NAME`). Response `{ "plan", "result" }`.                                           |
| `POST` | `/api/teams/{name}/update/preview`     | `kuke team update NAME --dry-run`: the masked preview; writes nothing. See below.                                            |
| `POST` | `/api/teams/{name}/update`             | Apply one preview. Body `{ "token" }`, response `{ "result", "cells" }`. See below.                                          |
| `POST` | `/api/teams/{name}/delete`             | `kuke delete team`. Response `{ "deleted", "removed", "liveCells", "keptVolumes" }`.                                         |
| `GET`  | `/api/sources`                         | `{ "sources", "defaultRoles", "defaultHarnesses" }`: every stored Source and the `TeamDefaults`' lists.                      |
| `POST` | `/api/sources`                         | `kuke create source`. Body `{ "name", "url", "branch"/"tag"/"commit", "identity", "force" }`.                                |
| `POST` | `/api/sources/inspect`                 | Fetch a Source that is not stored. Body `{ "url", "branch"/"tag"/"commit", "identity" }`.                                    |
| `POST` | `/api/sources/{name}/inspect`          | `kuke source show`: fetch a stored Source.                                                                                   |
| `POST` | `/api/sources/{name}/delete`           | `kuke delete source`: `{ "deleted" }`; `in_use` (409) while referenced.                                                      |
| `GET`  | `/api/team-defaults`                   | `{ "exists", "document" }`: the stored `TeamDefaults` as YAML.                                                               |
| `POST` | `/api/team-defaults`                   | Body `{ "roles", "harnesses" }` (`kuke team defaults set`), `{ "connectors" }` or `{ "document" }` (a whole `TeamDefaults`). |
| `POST` | `/api/harnesses/{name}/update/preview` | `kuke harness update NAME --dry-run`. Body `{ "ref" }`, optional. Writes nothing.                                            |
| `POST` | `/api/harnesses/{name}/update`         | `kuke harness update NAME [--ref REF]`. Response `{ "name", "before", "after", "users", "misfits", "written" }`.             |

- `POST /api/teams/init` takes an empty JSON object and, like reapply and
  delete, requires `Content-Type: application/json`. Its response lists the
  teams it applied, in order — `{ "team", "resources", "configs",
"blueprints", "missingSecrets", "notes" }` each — and, in `notes`, the remarks
  about a team it left alone (a stored `default` team is kept; a user's own
  team named `default` is never replaced). A stored `kuke` team is a 409
  `already_initialized`; a host without `git` is a 422 `git_missing`; a source
  that cannot be fetched is a 422 `team_failed`. The route never resets a
  team.
- `POST /api/teams/{name}/update/preview` takes `{ "repositoryFile" }`, the
  command's `--repo-file` (omitted makes no choice), and answers `{ "team",
"token", "sources", "sourcesRecorded", "file", "documents",
"sharedBlueprints", "commitsChanged", "upToDate", "missingSecrets",
"createSecrets", "notes" }`. A source is `{ "name", "before", "after" }`, each
  side `{ "url", "ref", "commit" }` or absent. `file` is `{ "recorded", "used",
"found", "edited" }`, `edited` being `yes`, `no`, `unknown` or absent. A
  document is `{ "kind", "name", "scope", "action", "before", "after" }` with
  `action` `create`, `update` or `delete` and both sides masked YAML: values
  are masked before they leave the server. `token` goes back unchanged to
  `POST /api/teams/{name}/update`, which applies that preview from its commits.
  It is valid until the server restarts. When the preview is out of date the
  answer is a 409 `out_of_date` and nothing is written; a system team is a 409
  `reserved`. Each of `cells` is `{ "cell", "config", "action" }` with `action`
  `restart`, `recreate`, or `orphaned` when its Config was removed. Both
  routes require `Content-Type: application/json`.
- A new team's form body has `"fromRepository": true` when its `declaration` is
  a draft read from the repository's `kuketeam.yaml`. The team is then recorded
  as using that file, and what the form changed counts as local edits.
- A team **summary** is `{ "name", "realm", "projectUrl", "projectRef",
"roles", "rolesInherited", "harnesses", "harnessesInherited", "configs",
"system" }`.
- A team's **view** is the team as it composes, read without a fetch (the
  stored team hydrated: every source with its address): `{ "project",
"sources", "roles", "harnesses", "connectors", "tasks", "configs",
"unresolved" }`. Each list is `{ "inherited", "items" }`; a source is
  `{ "alias", "stored", "url", "ref", "clonePath", "identity", "declared" }`;
  a task is one task Config `{ "role", "task", "harness", "config", "scope",
"schedule", "status" }` with its `spec.schedule` and `status.schedule`,
  `harness` being its `kukeon.io/harness` label.
  `connectors` also has `roles`, one row per Config of the team and connector
  it resolves (#1649): `{ "role", "config", "task", "connector", "method",
"state", "identity", "origin", "required", "fill", "setByTeam" }`, `fill`
  being what `kuke team connector list` prints in its IDENTITY column.
  `unresolved` says why a team whose sources do not resolve shows what is
  stored instead. When the team cannot be read at all, `problem` says why and
  `view` and `form` are absent.
- A team's **form** is the part of the declaration the wizard edits, built
  from the stored team: `{ "name", "project", "sources", "roles",
"harnesses", "connectors" }`. `project` and each `sources` item are
  `{ "alias", "stored", "url", "refKind", "ref", "clonePath", "identity" }`
  (`url` makes it a definition, `identity` is a definition's git identity);
  `sources` is `null` when the team lists none. `roles`, `harnesses` and
  `connectors` are `{ "inherit", "items" }`: `inherit` leaves the list out of
  the declaration (the defaults'). A role is `{ "name", "source", "path",
"harnesses", "initialPath", "image", "tasks", "connectors" }` — `harnesses`
  `null` composes with the team's list (#1733) — and its `tasks` is
  `{ "all", "items" }` — `all` selects every task the role declares, an
  empty `items` none; a task is
  `{ "name", "schedule", "suspend", "args", "harnesses" }`, `suspend` `false`
  (on), `true` (off) or `null` (the role's). `harnesses` maps a harness name
  to that harness's override `{ "schedule", "suspend" }` (#1668), `suspend`
  `null` keeping the task's; applying the form drops an override with neither,
  and keeps every override an unchanged form carries. A role's
  `connectors` is one switch per connector a team can give a role,
  `{ "name", "enabled", "identity" }`: `enabled` is on when the role entry
  enables it (a `connectors` entry or a legacy `needs.secrets` name), and
  applying the form changes the entry only where a switch or identity differs
  from the base, as `kuke team connector` does. A role's `harnessConnectors`
  (#1790) is one item per connector that authenticates a harness,
  `{ "name", "set", "method", "identity", "state" }`: `set` says the role entry
  has a `connectors.<name>` choice, which applying the form writes (or, unset,
  removes); a form that sends no `harnessConnectors` leaves the entry's
  choices as they are. The form is a JSON model of its own, never a
  JSON-encoded Team.
- The **draft** body is the Project step: `{ "name", "source", "branch" |
"tag" | "commit", "identity", "useRepoFile", "declaration" }`, where
  `source` is an address or a stored Source's name and `declaration` a pasted
  `kuketeam.yaml`. It answers `{ "origin", "name", "form", "declaration",
"sources", "notes" }`: `declaration` is the Team the add would compose as
  YAML, which the browser sends back unchanged; each source is
  `{ "alias", "stored", "url", "ref", "identity", "state", "have",
"contents" }`, `state` being `stored`, `new`, `conflict` (`have` is the
  stored address) or `missing`, and `contents` what the project offers.
- The add/edit body is the CLI's inputs: `{ "name", "source", "branch" |
"tag" | "commit", "identity", "useRepoFile", "roles", "harnesses",
"declaration", "force", "form" }`. With `form`, the declaration is the form
  applied to a base, keeping what the form does not model: for a new team the
  base is the draft's `declaration` and the request is `kuke create team NAME
--source … -f`; with no `declaration` the base is the stored team named
  `name` and the request is `kuke team apply -f` (an edit keeps its project
  and takes no `source`, `identity` or `force`). Without `form`, with
  `source` it is `kuke create team NAME --source` (`useRepoFile: false` is
  `--no-repo-file`, `declaration` is `-f`, `identity` is `--identity`); with
  only `declaration` it is `kuke team apply -f`, and `name`, when given, must
  match the declaration's `metadata.name`. `roles` and `harnesses` are `null`
  to keep the declaration's list or an array of `NAME` /
  `[NAME=]SOURCE:PATH` entries that replaces it.
- A **plan** is `{ "command", "origin": {"kind","detail"}, "declaration",
"sources", "pairs", "create", "rerender", "prune", "missingSecrets",
"createSecrets", "notes" }`; a **result** is `{ "team", "resources",
"pruned", "missingSecrets", "notes", "warnings" }`, `warnings` being the
  risks kukeond reported for what it applied, such as a login identity another
  role uses (#1789). A preview's `connectors` rows carry the same risk in
  `warning`.
- The defaults body `{ "connectors" }` (#1790) maps a connector to its new
  choice `{ "method", "identity", "state" }`, or `null` to remove it; the
  connectors it does not name, and the roles and harnesses, are kept. A
  connector or method the catalog does not know is refused.
- A defaults change answers `{ "action", "inheriting" }`: the teams that need
  a reapply to see it.
- A stored Source in the list is `{ "name", "url", "branch" | "tag" |
"commit", "identity", "usedBy", "defaultRoles", "defaultHarnesses" }`;
  `usedBy` is `[{ "team", "as", "name" }]` (no `team` for the defaults), and
  the two default lists are the ones this Source serves. A Source create
  answers `{ "action", "source", "usedBy", "discovered" }`; an inspect answers
  `{ "source", "commit", "roles", "harnesses" }`, each role with its
  `tasks` (`{ "name", "schedule", "suspend", "args" }`) and each item marked
  `default`. Git identities are named, never read: no route returns secret
  data.

Errors are `{ "error": { "code", "message" } }`: `not_found` (404) for a team,
TeamDefaults or Source that is not stored; `already_exists` (409) for an add of
a stored team without `force`, or a create of a stored Source; `in_use` (409)
for a team name stored in another realm, or a delete of a Source a default or a
team references; `reserved` (409) for deleting the `kuke` team; `invalid_request` (400)
for invalid JSON, an invalid declaration or an invalid Source; `team_failed` (422) for a
composition or source that does not resolve, with the operation's message; and
`unavailable` (503) when kukeond cannot be reached. Messages never carry git
output, a URL's credentials or a secret value. The POST endpoints require the
exact same Origin and `Content-Type: application/json`, and reject unknown
fields.

### New

**New** (`#/new`) is the one entry point for running cells. It is in the top bar
of every page and on the empty Workbench, and the Cells list in Manage has a
**New cell** button that opens the same page. It offers three options. Each is a
short sequence of steps that ends in a created, started and attached cell.
**Back** and the step bar keep every answer, as does going back to the chooser.

| Option               | Route              | Steps                         | Creates through                      |
| -------------------- | ------------------ | ----------------------------- | ------------------------------------ |
| **Standalone agent** | `#/new/standalone` | Harness, Sources, Name        | `POST /api/agents`                   |
| **Team agent**       | `#/new/team`       | Team, Role, Harness, Name     | `POST /api/cells/from-config/create` |
| **Shell**            | `#/new/shell`      | Image, Command, Sources, Name | `POST /api/shells`                   |

Default names have no spaces: the lowest unused `<prefix>-<n>`. An emptied name
field submits the default.

#### Standalone agent

Starts an agent with no team, cloning the stored Sources picked on its
**Sources** step. See [New agent](#new-agent).

#### Team agent

Lists the teams that have a Config to run, except the reserved `default` team,
then the roles of the team and the harnesses that role has a Config for. They
come from the Configs' `kukeon.io/team`, `kukeon.io/role` and
`kukeon.io/harness` labels; task Configs and templates are left out. A step with
one choice has it preselected. The cell name is optional; left blank, kukeon
picks one. Left untouched, the cell is created with the Config's defaults, in
the space and stack the From Config form starts on. The last step holds **More
options** above Create: collapsed, summed up as "Defaults" or a count of
overrides, it shows the From Config form's sections for the picked Config (the
target space and stack, **Connectors**, **Environment overrides**, **Advanced**
and the preview), and Create then sends what that form sends for the same
values. Changing the team, role or harness starts the options over. When a
required connector does not resolve, before or on create, the page says so and
opens **More options** at the connector picks.

#### Shell

Stores a Config against the [`shell` harness Blueprint](site/concepts/team.md#the-shell-harness)
and creates and starts its first cell from it, with one attachable container,
`shell`, in the `default` realm, space and stack (the first of each where there
is no `default`).

- **Image** offers the common images (Debian, Ubuntu, Alpine, BusyBox, Fedora
  and Kali), the images of the realm, and a typed reference. The realm's images
  are those its `spec.images` declares (`GET /api/realms/{name}/images`) and
  those stored in it (`GET /api/realms/{realm}/image-inventory`), each listed
  once. A declared Dockerfile image that is not built yet cannot be picked.
- **Command** is the program to run, without arguments. A common image fills in
  its shell, and choosing another image resets it. Empty runs the image's own
  command.
- **Sources** is the [Standalone agent's step](#new-agent): the stored Sources
  to clone under `/home/user`, and the one the shell starts in. When the image
  is one the common-image list marks as having no git (Debian (slim), Alpine and
  BusyBox), the step says Sources cannot be cloned in it.
- **Name** starts on the image's short name (`debian-1`, `kali-1`), made a valid
  cell name (`my_app` gives `my-app-1`). It names the cell and is the Config's
  display name.

`POST /api/shells` takes `image`, `command`, `name`, `realm`, `space`, `stack`,
`createRequest` and, when picked, `sources` and `project`. In one request the
server stores the Config (`shell-<6 hex>`, at the cell's realm, space and stack)
with `IMAGE`, `COMMAND`, the Sources' entries and the display name, creates the
cell from it and starts it, and returns `config` and `cell`. A name that is
taken is refused before anything is stored. When creating or starting the cell
fails after the Config was stored, the error names the Config and the `step`
that failed (`create-cell`, `start-cell`), and the page shows **Shell stored,
but not started** with a link to the Config. The cell's page names its Config
like any Config-made cell: edit `COMMAND` there and restart the cell to run the
new command. Deleting the cell keeps the Config.

**Full specification** opens the Manual form with the image, command and name
(`#/new-cell?manual=<JSON>`, an object with the strings `image`, `command` and
`name`). The Manual form creates a cell without a Config, and says so.

kukeond pulls an image that is not stored inside the create request. While that
request runs the page reads the new cell, and once it is **Pending** shows its
[starting screen](#starting-screen-and-boot-screen) with the pull's progress (a line of text with
**Show starting screens** off). The web server waits two minutes for a create.
When a pull takes longer, kukeond finishes it, and the page follows the cell
until it leaves **Pending**, then starts it (the server stopped waiting before
its start) and attaches it. When the creation
failed, the page shows the cell's reason and links the cell, which keeps its
name until it is deleted.

Each create request puts a random ID on its cell, the
`kukeon.io/create-request` annotation, which kukeond stores before it pulls the
image. The page checks it in the response and on every read, so it never
follows, starts or reports another client's cell of the same name; the server
refuses to start a cell that carries another request's ID.

### Create a Cell

The full form, **New cell** (`#/new-cell`), is the advanced page behind the
Shell's **Full specification** and **Create cell from this config**. **From Config** offers a searchable, fully scoped CellConfig selector;
opened from a Config page it shows a one-line summary of the Config and its
Blueprint instead, with **Change** to pick another. Only the Cell name and the
target are open by default: the Realm is the Config's, and **Target space** and
**Target stack** start on the Config's own coordinates (pinned and disabled when
the Config sets them) or on `default`. A realm-scoped Config may place its cell
in any space and stack of its realm, and a space-scoped one in any stack of its
space; the daemon renders the cell there, merging that Space's and Stack's
defaults. **Connectors**, **Environment overrides** and **Advanced** (the
disk-pressure option) are collapsed sections; Connectors opens by itself when a
required connector is unresolved. The preview lists what each source
contributes: the Blueprint, the Config, the connectors (method, identity and the
level that decided it), the Realm, Space and Stack defaults and the values set
for this cell. The Cell name is optional. When omitted, a create without a
preview lets the daemon allocate it; after a preview the server reuses that
exact reviewed name on create. It uses Kukeon's shared Config and
Blueprint materialization code, then asks the daemon to persist the result.
Existing name conflicts are returned as conflicts; after an
unavailable or timed-out create, refresh the inventory before retrying because
the outcome may be unknown.

**Manual** provides structured Basic and Advanced sections for Cell metadata,
Cell runtime settings, and workload containers. It includes current authorable
Container fields: command, arguments, working directory, environment, ports,
mounts, networks, restart policy and limits, TTY/attachable settings,
repositories, secret references, Git identity/signing, resource limits, security,
devices, namespaces, and cgroup settings. Daemon-owned IDs, lineage, runtime
status, and generated fields are not editable. The daemon validates preview and
create requests. If no root container is explicitly specified, Kukeon adds its
default root during creation; the web server does not insert or mark a workload
container as root. The Cell document returned by Kukeon is available in the
creation success notice and includes the daemon's final specification.

Both methods call the existing daemon `MaterializeCell` operation, then — with
**Start the cell** ticked, the default — start the Cell with a separate
`/start` request, so "created, but start failed" stays a distinct outcome. They
refresh and upsert the shared inventory and open the cell terminal or read page
as described above.

The JSON POST endpoints `/api/cells/from-config/preview` and
`/api/cells/from-config/create` accept a scoped config reference, optional name,
environment overrides, disk-pressure choice, and an optional `targetSpace` and
`targetStack`: the space and stack the cell lands in when the Config leaves them
open, and on create an optional `createRequest`, the ID stamped on the cell as
`kukeon.io/create-request` (letters, digits, `-` and `_`, at most 128) (empty keeps the Config's scope; a different coordinate than one the Config
pins is refused). The endpoints require the exact same Origin and
`Content-Type: application/json`. Preview is read only. The `preview` token is
optional on create: without it the server renders and creates in one request;
with it, create refuses ("preview again") unless the inputs and the Config still
render what was previewed. The manual create endpoint takes the same optional
token. The manual endpoints
`/api/cells/manual/preview` and `/api/cells/manual/create` accept the Cell name,
target scope, labels, annotations, authorable Cell settings, and Container
specifications. They use the same origin protections and strict request
decoding. Unknown fields and daemon-owned Container values are rejected. Both
endpoint pairs redact environment values and materialization inputs. Neither path
reads daemon storage directly or introduces an independent resource store.

### New agent

The **Standalone agent** path of [New](#new) (`#/new/standalone`; `#/agents/new`
opens it too) is `kuke create agent`: pick one of the harnesses kukeon has an
agent template for (`GET /api/agents/templates`: **Claude** and **Codex**), give
pick the stored Sources it clones (**Sources**), give the agent a name (at most
63 characters, spaces allowed, no control characters), and **Create**. The name is prefilled with the lowest unused `<harness>-<n>`
among the agents' display names. Each harness shows **Template ready** or **Template missing**;
when no template is stored the page offers [**Initialize**](#initialize).
While the login the chosen harness's template logs in through is empty,
**Log in first** is shown next to **Create**, on the Name step: it opens the identity cell of
that state volume, like **Log in** on the connector's page. **Create** works
either way; an agent created without a login asks for it in its own terminal.
When the harness has both a kukeon login and this host's login (#2008), the
Name step offers **<Harness> login** instead, as the
[Majordomo page](#majordomo-page)'s **Enable** does: **The kukeon login**
preselected, **This host's login** to pick. The picked login is the first
cell's (`POST /api/agents` with `connectors`, sent only when it is not the
template's own); the stored Config keeps the template's.

**Sources** lists the stored Sources (`GET /api/sources`), each with its address
and ref; none is picked by default, and the step is never blocking. Each picked
Source is copied into the new Config's `spec.sources`, with its address, ref and
git identity, next to the template's `role-source` entry, and cloned at
`/home/user/<name>`; the Config does not follow the Source afterwards. Once one
is picked, **Project** offers the picked Sources: the project's checkout becomes
`PROJECT_DIR` and the directory the agent starts in. **None** starts it in
`/home/user`. With nothing picked the Config is the template's, as before. The
[Shell](#shell) path uses the same step.
The server
copies the harness's agent template (`default-agent-claude` or
`default-agent-codex`, stored by the [`default` team](site/concepts/team.md#the-default-team))
into a Config of its own, creates its first cell and starts it, then the UI
opens the cell's terminal with a success notice. When creating or starting the
cell fails after the Config was stored, the page shows **Agent stored, but not
started** with a link to the Config and the step that failed. See
[Your first agent](site/guides/first-agent.md).

**Names.** An agent's display name is the `kukeon.io/display-name` annotation
on its Config; an instance's is the same annotation on its cell. Agents are
listed under their display name, else their Config's name; the instances of a
named agent are listed as `<name> #1`, `<name> #2`, … unless an instance has a
name of its own. **Rename** sets or clears (empty) either name: the agent's on
the cell page next to its Config and on the Config's catalog page, the
instance's on the cell page next to its name. A rename writes only the
annotation; it never restarts, recreates or marks a cell OutOfSync. Agent
templates carry a **Template** badge in the Configs catalog, cannot be renamed
and are not listed as agents.

| Method | Path                                                                          | Purpose                                                                                                                                                                                                                                                                                                                            |
| ------ | ----------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET`  | `/api/agents/templates`                                                       | `{ "templates": [{ "harness", "name", "realm", "space", "stack", "exists" }] }`: each harness's agent template and whether it is stored.                                                                                                                                                                                           |
| `POST` | `/api/agents`                                                                 | New agent. Body `{ "harness", "displayName"?, "sources"?: [name], "project"?, "connectors"?: { connector: { "name", "realm", "space"?, "stack"? } }, "scope"?: { "realm", "space", "stack" } }`; `connectors` picks the first cell's login identity (#2008). Response `{ "config", "cell" }`, each with its scope and annotations. |
| `POST` | `/api/configs/display-name`                                                   | Rename an agent. Body `{ "config": { "name", "realm", "space", "stack" }, "displayName" }`; an empty `displayName` clears it. Response `{ "config" }`.                                                                                                                                                                             |
| `POST` | `/api/realms/{realm}/spaces/{space}/stacks/{stack}/cells/{cell}/display-name` | Rename an instance. Body `{ "displayName" }`. Response `{ "cell" }`.                                                                                                                                                                                                                                                               |

**Sync hold.** The cell page's **Sync** row shows whether a cell with a
`kukeon.io/config` label is held (`kukeon.io/sync-hold: "true"`, the `kuke
hold` of issue #2003) and holds or releases it. A held cell's starts run its
current spec and skip its Config; its drift badge reads `Drift (held)` or
`Unsyncable (held)`. The write changes only the annotation.

| Method | Path                                                                       | Purpose                                                                                                                                                                           |
| ------ | -------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `POST` | `/api/realms/{realm}/spaces/{space}/stacks/{stack}/cells/{cell}/sync-hold` | Hold (`{ "hold": true }`) or release (`{ "hold": false }`) a cell's sync. Response `{ "held", "changed" }`. A cell without a `kukeon.io/config` label is `not_from_config` (409). |

The routes require the same Origin and `Content-Type: application/json`, and
decode strictly. `POST /api/agents` creates under the creation timeout and
starts under the lifecycle timeout. A missing template is `template_not_found`
(404) and an invalid display name `invalid_request` (400). A Source that is
not stored is `not_found` (404), and its message names it and `kuke create
source`; a Source picked twice, one named like an entry the template has, and a
`project` not among `sources` are `invalid_request` (400). Each is refused
before anything is stored. An error after the
Config was stored adds `step` (`create-cell` or `start-cell`), `config` and,
when one was created, `cell` to the error body.

### Create a Config from a Blueprint

Choose **New config** on the Configs list, **New config from this blueprint** on
a Blueprint's row, or **Create config from this blueprint** on its page, to open a form generated entirely from the
Blueprint document — the web server has no knowledge of any particular
blueprint. A Blueprint is the form and the CellConfig is the answers (see
[Blueprint contract](site/concepts/blueprint-contract.md)):

- **Parameters** are grouped by their `group` and by component, with an input
  that fits the declared `type`: a select for `enum`, a checkbox for `bool`, an
  image picker for `image`. Defaults show as placeholders and required fields
  are marked.
- The **image picker** is fed by the target realm's image inventory and offers
  the images whose `io.kukeon.capabilities` cover everything the cell requires
  (the Blueprint's `requires`, the enabled components' and the Config's own).
  An image with no capability label stays selectable and is marked as such; a
  reference can still be typed.
- **Optional components** (a connector, a forge) are toggles; their parameters
  and secret slots appear only when enabled.
- **Modes** choose which harness modes the Config's cells may be created in and
  the default. **Preview as** renders a cell in one of them and reveals that
  mode's parameters and secret slots.
- **Repository slots** take a URL and a branch or ref, and optionally the
  source's own git identity: author, a credential (`basic-auth` or `ssh-key`
  secret) and a signing key (`ssh-key` secret). **Secret slots** pick a stored
  Secret.
- **Sources**, for a Blueprint that declares a sources list, is the Config
  page's Sources section: the entries go to `spec.sources`, and the one marked
  **Project** sets `PROJECT_DIR` (and `INITIAL_PATH`).
- The **Config** section (name, prefix, scope) is always open. Every other
  section is a disclosure whose row counts the answers set in it. Sections that
  hold a required answer come first and open by themselves while one is
  missing. **Preview config** with a required answer still missing sends
  nothing: it opens each section that holds one and focuses the first field.

**Preview** renders a cell from the unsaved Config through the daemon — the same
render `kuke create cell <name> --from-config <cfg> --dry-run --explain` performs — and shows
the merge explanation, including, per repository, the effective author,
committer, credential and signing key and the level each came from (realm,
space, stack, config). Secret material never appears: only secret names, types
and origins. **Create** saves the Config through the daemon's create-config
path; it does not create a cell. The From Config preview of **New cell** shows
the same per-repository identity block.

The JSON POST endpoints `/api/configs/from-blueprint/preview` and
`/api/configs/from-blueprint/create` accept `{config, spec, mode, preview}`:
the Config's name and scope, the CellConfig `spec` verbatim (Blueprint
reference, `values`, `repos`, `secrets`, `requires`, `components`, `modes`,
`git`), the mode to preview a cell in, and — on create — the token the preview
returned. They require the exact same Origin and `Content-Type:
application/json`, decode strictly, and refuse a Config, Blueprint or secret
coordinate that is not a safe single path segment. Create is refused when the
form, the Blueprint or an inherited default changed since the reviewed preview,
and when a Config of that name already exists in the scope.

### Attach to a terminal

Select a cell in the sidebar, choose an attachable container, and
choose **Attach**. You can also attach from its Administration overview. The
terminal forwards keyboard input and resizes with its panel. Switching cells,
containers, or application views keeps attachments and scrollback in this browser
tab; the sidebar shows each cell's terminal connection state. Inactive terminals
do not receive keyboard input. Each cell remembers its selected container until
the page is reloaded.

The container selector lists every container in the cell except its root
container. Attachable containers come first, so the default selection is still
the first attachable one; containers without a terminal are marked
**(logs)**. When no live terminal is available, the terminal area shows the
selected container's output instead (the log view):

| Selected container | Cell state                                  | View                                                |
| ------------------ | ------------------------------------------- | --------------------------------------------------- |
| attachable         | running                                     | live terminal                                       |
| not attachable     | running                                     | log view, following new output                      |
| attachable         | Pending                                     | starting screen (with **Show starting screens** on) |
| any                | Stopped, Stopping, Exited, Error, Failed, … | log view of the last output, with **Start**         |

The log view is a read-only terminal: it accepts no keyboard input, sends
nothing to the container, uses the terminal's dark palette, resizes with the panel
and works with **Expand terminal**. It replays the newest 256 KiB of the
stream, so a stopped attachable container looks like its last screen and ANSI
colors are kept; **Earlier output is not shown.** marks a longer stream. A tail
can start in the middle of an escape sequence, and a full-screen program
replayed at a different width can wrap differently. While the cell runs and the
page is visible, new output is appended every two seconds. A container that has
written nothing yet shows **No output yet.** For a stopped cell, a line above
the output names the cell state, and its **Start** button runs the same start
action as the title row's Start. Once the cell is Ready, an attachable container
returns to the live terminal and attaches with no further click. The cellRead
view never reads logs.

#### Starting screen and boot screen

While a cell is **Pending**, its attachable container's terminal area shows a
starting screen: the kukeon mark and what the cell is waiting for (#1786). It is
a read-only terminal in the terminal's place, so the panel keeps its size and
no key reaches the cell. When the container runs, the terminal attaches as it
does for a Ready cell, with no click when **Auto-attach terminals** is on. With
the browser's reduced-motion preference the screen is one static frame. Turn it
off with **Show starting screens** on the Settings page; a Pending cell then
shows its log view, as before.

While kukeond pulls an image for the cell, the starting screen shows
`Pulling image · <ref>` with a progress bar, as `kuke attach` does, then
`Unpacking image · <ref>`. After 30 s without progress it shows
`Image pull stalled · <ref>` (#1845).

While the container clones its repos or runs its `runOn: create` stages, the
terminal attaches to kuketty's boot screen, which shows the phase and the
current repo or stage to every client. When setup is done, the server attaches
again to the workload's terminal over the same WebSocket, so the session
continues by itself. **Skip the boot screen** keeps the starting screen up until
setup is done instead, and attaches straight to the workload.

The screen streams over its own WebSocket,
`GET /api/realms/{realm}/spaces/{space}/stacks/{stack}/cells/{cell}/containers/{name}/screen`.
Its query parameters are `scene` (`starting`, the only scene), `motion` (`full`,
the default, or `reduced`) and `skipBoot` (`true` waits through the container's
setup too). It takes the attach route's resize messages,
`{"type":"resize","cols":…,"rows":…}`, and sends binary terminal output drawn at
that size. When the container no longer waits, it sends one text message,
`{"type":"done","readiness":"Attachable"|"Refused","cell":…}` with the cell it
read, and closes. A `{"type":"error","message":…}` reports a failure. It reads
the cell every 500 ms and needs the same sign-in and access as the attach
WebSocket.

#### System notices

kuketty draws system notices as overlays inside the terminal stream for `kuke
attach` (see [kuke attach](site/cli/kuke-attach.md#system-notices)): another
client attaching or detaching, the cell stopping, being killed or restarting,
and the cell becoming OutOfSync. The attach WebSocket always opts out of them,
so the browser terminal never receives overlay bytes and shows exactly the
workload's output. The web UI shows the same notices as toasts instead, with the
same wording (#1787):

| Event                       | Toast                                                                             | Read from                                                              |
| --------------------------- | --------------------------------------------------------------------------------- | ---------------------------------------------------------------------- |
| Another client attaches     | `another client attached · N attached`, 4 s                                       | the container's `status.supervisor.terminals[].attachers`              |
| A client detaches           | `a client detached · N attached`, 4 s                                             | the same                                                               |
| The cell stops or is killed | `stopping <cell>…`, or `killing <cell>…` when a container ended by `SIGKILL`, 6 s | the cell state going from Ready to Stopped, Exited, Error or Failed    |
| The cell restarts           | `restarting <cell>…`, 6 s                                                         | the cell staying Ready while its containers' earliest start time moves |
| The cell becomes OutOfSync  | `config changed · OutOfSync: <reason>`, 6 s                                       | `status.outOfSync` going from false to true                            |

Toasts are shown only for the terminals this browser has attached, and the
browser's own attach and detach are not announced. The browser compares each
inventory refresh with the previous one, so a toast appears up to one
**Refresh interval** after the event, and a stop and start that both happen
between two refreshes show nothing. Turn the toasts off with **Show system
notices** on the Settings page.

Choose **Expand terminal** to use the available screen space while retaining the
cell sidebar and the same attachment. **Collapse terminal**, or Escape while
focus is on the panel controls, returns to the regular panel. Escape inside the
terminal still reaches the container. The terminal uses a high-contrast ANSI
palette with white-on-black defaults. A WebSocket opening is still
**Connecting**; the terminal becomes
**Attached** only after the server validates the cell and attach socket and sets
up its PTY bridge. A quiet container can remain blank after that point. Prompts
and ANSI colors come from the container's program; use an interactive shell if
you expect a shell prompt. The ready message does not confirm that the program
has produced output or that its process will survive a disconnect.

The browser allows as many terminals as the **Terminal limit** setting
(20 by default; see [Settings](#settings)): that many live connections, and
that many retained terminal surfaces, dropped ones included. At the limit,
choose **Detach** on an existing terminal to free a slot, or raise
**Terminal limit**. Detach closes that attachment and clears its browser scrollback;
it does not stop the cell. A complete inventory refresh also releases terminal
resources for cells confirmed stopped or removed. A live terminal needs a
running cell and an attachable container, and the server's user must have
permission to connect to the attach socket returned by kukeond. Connection and permission errors appear in
the terminal panel. **Reconnect** starts a new attachment after a disconnect;
bytes emitted while disconnected are not replayed. The existing attach protocol
does not guarantee that a terminal process survives a network disconnect,
browser reload, tab close, or server restart. Reloading or closing the browser
tab closes its WebSockets and discards the in-memory terminal workspace.

### Exec in a container

**Exec**, next to the container selector of a cell's terminal, runs a new
process in the selected container: the web counterpart of
[`kuke exec`](site/cli/kuke-exec.md). It is offered for every container in the
selector, attachable or not, and is disabled, with the reason in its tooltip,
while the cell is not running. The Exec panel takes the place of the terminal
or log view until you close it; an attached terminal stays attached behind it.

The panel has an identity selector and two modes:

- **Run as** chooses **Container user** (the default: the container's own
  user) or **root** (uid 0, gid 0). Choosing root opens a confirmation, once
  per panel. Until you confirm, the selector stays on Container user and
  nothing is sent.
- **Run command** takes one line and runs it as `sh -c <line>`, without stdin
  or a terminal. The result shows stdout, stderr and the exit code separately.
- **Terminal** opens an interactive shell (`bash` when the image has it, `sh`
  otherwise) as the selected identity. It resizes with the panel. When the
  shell ends the panel shows **Process exited with code N**; **New shell**
  starts another process, since an ended one cannot be reconnected to.
  Changing the identity replaces the shell with a new one.

Closing the panel, selecting another container, closing the browser tab or
reloading the page closes the shell's connection, and kukeond kills the
process. Escape closes the panel, except inside the terminal, where it reaches
the shell. Changes made through Exec are lost when the cell is recreated.

| Route                                        | Behavior                                |
| -------------------------------------------- | --------------------------------------- |
| `POST …/cells/{cell}/containers/{name}/exec` | Runs one command and returns its output |
| `GET …/containers/{name}/exec/terminal`      | WebSocket to an interactive shell       |

Both live under `/api/realms/{realm}/spaces/{space}/stacks/{stack}`, run the
same cell liveness check as the attach route, and need the sign-in.

The run-command request is a JSON body, sent as `application/json`:

```json
{ "command": "id -u", "identity": "root", "confirmRoot": true }
```

`identity` is `container` (the default) or `root`. The response:

```json
{
  "stdout": "0\n",
  "stderr": "",
  "exitCode": 0,
  "truncated": false,
  "timedOut": false
}
```

| Limit        | Value          | When it is exceeded                                                              |
| ------------ | -------------- | -------------------------------------------------------------------------------- |
| Output       | 1 MiB a stream | The rest is dropped and `truncated` is `true`; the command still runs to its end |
| Time         | 60 seconds     | The process is killed, `timedOut` is `true` and `exitCode` is `-1`               |
| Request body | 64 KiB         | `400 invalid_request`                                                            |

The terminal route takes `?identity=container|root`, `&confirmRoot=1` for root,
and optional `&cols=` and `&rows=` for the initial size (80 by 24 otherwise).
It speaks the attach route's message protocol: binary frames are terminal
bytes; text frames are JSON, `{"type":"ready"}` once the shell has started,
`{"type":"error","message":"…"}`, `{"type":"resize","cols":N,"rows":N}` from the
browser, and `{"type":"exit","code":N}` from the server before it closes.

**Root needs the confirmation on the server too.** A request for `root`
without `confirmRoot` (`true` in the body, `1` in the query) is refused with
`400 root_not_confirmed` before kukeond is contacted, and the terminal route
refuses it before the WebSocket upgrade. kukeond itself has no separate
permission for root: the kukeond socket is the only gate, and it logs every
exec with the identity it ran as.

| Status | Code                 | Meaning                                                                  |
| ------ | -------------------- | ------------------------------------------------------------------------ |
| 400    | `root_not_confirmed` | `identity` is `root` without the confirmation                            |
| 400    | `invalid_request`    | Empty command, unknown identity, or a body that is not one JSON document |
| 404    | `not_found`          | The cell or the container does not exist                                 |
| 409    | `not_running`        | The cell, or the container's task, is not running                        |
| 500    | `exec_failed`        | The command could not be started                                         |
| 501    | `daemon_outdated`    | kukeond predates exec                                                    |
| 502    | `exec_session_lost`  | The connection to kukeond ended before the exit status arrived           |
