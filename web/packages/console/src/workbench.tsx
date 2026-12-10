import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import type { InventoryResource, Row } from "./inventory";
import type { CellFilter } from "./cell-filter";
import { activeCells, agentGroups, attentionFirst, cellMatches, filterAgents, groupCells, groupingKeys, instanceLabels, isSyncHeld, rollupState, screenTail } from "./cells.mjs";
import type { CellListStyle } from "./settings";
import { Icon } from "@kukeon/ui";
import { newLink, workspaceLink } from "./routes";
import { DriftBadge, RollupDot, ScopePath, StateBadge, hasDrift } from "@kukeon/ui";
import { cellId, unavailableStates, type TerminalState } from "./terminal";
import { useCellScreens, type Screen } from "./screens";
import { StoppedCellsLink, TerminalMark } from "./cell-sidebar";
import { SidePanelToggle } from "./side-panel-toggle";
import { unreadAmount, unreadLabel } from "./unread.mjs";
import type { Unread } from "./use-unread";
import { useUsage } from "./use-usage";
import { cellUsage, type CellUsage } from "./usage.mjs";
import { TileUsage, UsageStrip } from "./usage-strip";

const key = (scope: string[]) => JSON.stringify(scope);

// The rows a tile's thumbnail shows (#1951): enough to read where a session is, few enough that twelve
// tiles fit a 1440×900 screen.
export const tileRows = 8;

// A tile (#1951) has a fixed header: the name, the state dot and the unread dot on one line, the scope on the
// next. group names the tile's group when the group has no heading of its own (a group of one tile). The
// thumbnail is the well's surface; a tile without a screen shows the cell's state instead. A cell with unread
// terminal output (#1696) carries the unread dot, and "Unread · <amount>" in its name with Show unread bytes on.
// With onTogglePanel the tile carries the Show in side panel toggle (#2005), pressed while inPanel. usage is the
// cell's figures and memory mark (#2023), right-aligned on the scope line: the scope path loses its left end
// before they are cut, and the mark's sentence joins the tile's accessible name.
function CellTile({ row, label, group, screen, terminalState, unreadBytes = 0, showUnreadBytes = false, inPanel = false, onTogglePanel, usage, usageStale = false }: { row: Row; label?: string; group?: ReactNode; screen?: Screen; terminalState?: TerminalState; unreadBytes?: number; showUnreadBytes?: boolean; inPanel?: boolean; onTogglePanel?: (scope: string[]) => void; usage?: CellUsage; usageStale?: boolean }) {
  const state = row.doc.status?.state;
  const unreadSuffix = unreadLabel(unreadBytes, showUnreadBytes) + (usage?.mark ? `, ${usage.mark.label}` : "");
  const fullName = row.scope.join(" / ");
  // A cell with no live terminal never gets a screenshot request; it and an unavailable screen read as state only.
  const text = !unavailableStates.has(state ?? "") && !screen?.unavailable ? screenTail(screen?.text ?? "", tileRows) : "";
  const body = <>
    <span className="cell-tile-head"><strong className="cell-tile-name">{label ?? row.doc.metadata.name}</strong>{label && <span className="cell-tile-cell mono-id">{row.doc.metadata.name}</span>}<RollupDot state={state} />{unreadBytes > 0 && <span className="cell-tile-unread" title={showUnreadBytes ? `Unread · ${unreadAmount(unreadBytes)}` : "Unread"}><span className="unread-dot" aria-hidden="true" /><span className="sr-only">{showUnreadBytes ? `Unread · ${unreadAmount(unreadBytes)}` : "Unread"}</span></span>}</span>
    <span className="cell-tile-scope mono-id">{group && <span className="cell-tile-group">{group}</span>}<ScopePath parts={row.scope.slice(0, 3)} />{usage && <TileUsage usage={usage} stale={usageStale} />}</span>
    {/* Terminal text is rendered as a text node, never as HTML. */}
    {text ? <pre className="cell-tile-screen" aria-hidden="true">{text}</pre> : <span className="cell-tile-screen cell-tile-empty"><StateBadge state={state} /></span>}
    {(hasDrift(row.doc.status) || screen?.stale || terminalState) && <span className="cell-tile-foot"><DriftBadge status={row.doc.status} held={isSyncHeld(row.doc)} />{screen?.stale && <span className="badge cell-tile-stale" title="The last screen refresh failed">Stale</span>}{terminalState && <TerminalMark state={terminalState} />}</span>}
  </>;
  // A tile always opens the cell screen, also for a cell that is in the side panel (#1777). The toggle is the
  // link's sibling, never inside it, and sits over the tile's top-right corner.
  const link = <a className="cell-tile" data-scope={key(row.scope)} href={workspaceLink(row.scope)} aria-label={`Open ${label ? `${label} (${fullName})` : fullName}${unreadSuffix}`} title={fullName}>{body}</a>;
  if (!onTogglePanel) return link;
  return <div className="cell-tile-frame">{link}<SidePanelToggle shown={inPanel} name={label ? `${label} (${fullName})` : fullName} className="cell-tile-panel-toggle" onToggle={() => onTogglePanel(row.scope)} /></div>;
}

// The grid's own search field and Group by select (#1686), separate from the sidebar's. Each is rendered
// only while its Profile switch is on, and the row only when it has a control. Their names differ from the
// sidebar's "Search cells" and "Group by", so the two pairs can be told apart.
function GridControls({ filter, keys, showSearch, showGroupBy }: { filter: CellFilter; keys: string[]; showSearch: boolean; showGroupBy: boolean }) {
  if (!showSearch && !showGroupBy) return null;
  return <div className="cell-navigation-controls grid-controls">
    {showSearch && <label>Search grid<input type="search" value={filter.search} placeholder="Name or scope" onChange={event => filter.setSearch(event.target.value)} /></label>}
    {showGroupBy && <label>Group grid by<select value={filter.groupBy} onChange={event => filter.setGroupBy(event.target.value)}><option value="">None</option>{keys.map(key => <option key={key} value={key}>{key}</option>)}{filter.groupBy && !keys.includes(filter.groupBy) && <option value={filter.groupBy}>{filter.groupBy} (not in current inventory)</option>}</select></label>}
  </div>;
}

// The Workbench home (#1635): one tile per active cell with a text thumbnail of its terminal screen,
// filtered and grouped by the grid's own search and Group by (#1686), attention first inside each group.
// In agent style the sections are the agents (Configs) with their instance tiles, Other cells last, and
// no Group by is offered.
export function WorkbenchGrid({ inventory, filter, terminalStates, listStyle = "default", showSearch = true, showGroupBy = true, unread = {}, showUnreadBytes = false, screenSeconds = 5, panelCells = [], onTogglePanel, showUsage = true }: {
  inventory: InventoryResource;
  filter: CellFilter;
  terminalStates: Record<string, TerminalState>;
  listStyle?: CellListStyle;
  showSearch?: boolean;
  showGroupBy?: boolean;
  unread?: Record<string, Unread>;
  showUnreadBytes?: boolean;
  screenSeconds?: number;
  // The side panel's cells, by cellId, and the Show in side panel toggle's action (#2005).
  panelCells?: string[];
  onTogglePanel?: (scope: string[]) => void;
  // Show resource usage (#2023): the strip above the tiles and the figures on each.
  showUsage?: boolean;
}) {
  const agentStyle = listStyle === "agent";
  const all = inventory.data?.rows[3] ?? [];
  const cells = useMemo(() => activeCells(all, []), [all]);
  const hidden = all.length - cells.length;
  const keys = useMemo(() => groupingKeys(cells, filter.groupBy), [cells, filter.groupBy]);
  const filtered = useMemo(() => cells.filter(row => cellMatches(row, filter.search)), [cells, filter.search]);
  const configs = inventory.data?.configs;
  // Instance labels are counted over every cell, so a search or a stopped cell never renumbers them.
  const labels = useMemo(() => agentStyle ? instanceLabels(all, configs) : new Map<string, string>(), [agentStyle, all, configs]);
  // Agents are grouped over every cell and searched after, so a section keeps its key while the user types (#1688).
  const allAgents = useMemo(() => agentGroups(cells, configs), [cells, configs]);
  const sections = useMemo(() => {
    if (!agentStyle) return groupCells(filtered, filter.groupBy).map(group => ({ id: group.id, name: `${group.label} group`, heading: filter.groupBy ? <>{group.label}</> : null, state: undefined as string | undefined, rollup: false, rows: attentionFirst(group.rows) }));
    const { agents, others } = filterAgents(allAgents, row => cellMatches(row, filter.search));
    return [
      ...agents.map(agent => ({ id: agent.id, name: `${agent.displayName} agent`, heading: <><Icon name="agent" /><span>{agent.displayName}</span>{agent.named && <span className="agent-internal mono-id">{agent.name}</span>}{agent.context && <span className="agent-context">{agent.context}</span>}</>, state: rollupState(agent.rows), rollup: true, rows: attentionFirst(agent.rows) })),
      { id: "others", name: "Other cells", heading: <>Other cells</>, state: undefined, rollup: false, rows: attentionFirst(others) },
    ];
  }, [agentStyle, allAgents, filtered, filter.groupBy, filter.search]);
  const incomplete = !!inventory.error || !!inventory.data?.failures.length;

  // Which tiles are on screen: only those are polled.
  const grid = useRef<HTMLDivElement>(null);
  const [visible, setVisible] = useState<string[]>([]);
  const tileKeys = filtered.map(row => key(row.scope)).join("\n");
  useEffect(() => {
    const host = grid.current;
    if (!host) { setVisible([]); return; }
    const shown = new Set<string>();
    const observer = new IntersectionObserver(entries => {
      for (const entry of entries) {
        const id = (entry.target as HTMLElement).dataset.scope;
        if (!id) continue;
        if (entry.isIntersecting) shown.add(id); else shown.delete(id);
      }
      setVisible([...shown].sort());
    });
    host.querySelectorAll<HTMLElement>(".cell-tile[data-scope]").forEach(tile => observer.observe(tile));
    return () => observer.disconnect();
  }, [tileKeys, filter.groupBy, listStyle]);
  const polled = useMemo(() => filtered.filter(row => visible.includes(key(row.scope)) && !unavailableStates.has(row.doc.status?.state ?? "")).map(row => row.scope), [filtered, visible]);
  // Mounted only on the workbench view, so polling stops on every other page.
  const screens = useCellScreens(polled, true, screenSeconds * 1000);
  // One GET /api/usage per interval serves the strip and every tile (#2023); daemon_outdated hides both.
  const usage = useUsage(showUsage, screenSeconds * 1000);
  const usageShown = showUsage && !usage.outdated;
  const usageByCell = useMemo(() => cellUsage(usage), [usage]);

  return <section className="workbench" aria-label="Cell terminals">
    {/* The usage strip (#2023) ends the grid controls' row and wraps below them when the row is too narrow, so
        it costs no height where it fits: twelve tiles still fit a 1440×900 screen. */}
    <div className="workbench-bar">
      {!!cells.length && <GridControls filter={filter} keys={keys} showSearch={showSearch} showGroupBy={showGroupBy && !agentStyle} />}
      {usageShown && <UsageStrip usage={usage} />}
    </div>
    <div className="workbench-status" aria-live="polite">
      {inventory.loading && !inventory.data && <p role="status">Loading cells…</p>}
      {/* With the daemon down the page's daemon notice says why (#1951); the grid adds no second one. */}
      {incomplete && !inventory.daemon.error && <p className="cell-inventory-warning">{inventory.data ? "Inventory incomplete or stale. Refresh to retry." : "Cells unavailable. Refresh to retry."}</p>}
      {!!cells.length && !filtered.length && <p>No matching cells.</p>}
    </div>
    {inventory.data && !cells.length && <div className="empty-state"><h3>No active cells</h3><p>{hidden ? "Every cell is stopped or exited." : "Create a cell to see its terminal here."}</p><div className="empty-state-actions"><a className="button button-secondary button-md" href={newLink()}>New</a></div></div>}
    {/* One grid for the page (#1951): a group's heading spans the row only when the group has more than one
        tile; a group of one names itself in its tile's header. The group sections and lists take no box of
        their own (display: contents), so every tile flows in the one grid. */}
    <div ref={grid} className="cell-grid-groups">
      {sections.filter(section => section.rows.length).map(section => {
        const headed = !!section.heading && section.rows.length > 1;
        return <section className="cell-grid-group" key={section.id} aria-label={section.heading ? section.name : undefined}>
          {headed && <h2 className="cell-grid-heading">{section.heading} <small>{section.rows.length}{section.rollup && <span className="sr-only"> {section.rows.length === 1 ? "instance" : "instances"}</span>}</small>{section.rollup && <RollupDot state={section.state} />}</h2>}
          <ul className="cell-grid">{section.rows.map(row => <li key={key(row.scope)}><CellTile row={row} label={labels.get(key(row.scope))} group={!headed && section.heading ? section.heading : undefined} screen={screens[key(row.scope)]} terminalState={terminalStates[key(row.scope)]} unreadBytes={unread[key(row.scope)]?.unreadBytes} showUnreadBytes={showUnreadBytes} inPanel={panelCells.includes(cellId(row.scope))} onTogglePanel={onTogglePanel} usage={usageShown ? usageByCell.get(key(row.scope)) : undefined} usageStale={usage.stale} /></li>)}</ul>
        </section>;
      })}
    </div>
    <StoppedCellsLink hidden={hidden} />
  </section>;
}
