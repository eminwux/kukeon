import { StrictMode, Suspense, lazy, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import { createRoot } from "react-dom/client";
import "./style.css";
import { useResource, ErrorNotice, failureTitle, type Failure, type Resource } from "./request";
import { CatalogPage, RelatedResources, catalogLink } from "./catalog";
import { configForCell, scheduledRun } from "./relationships.mjs";
import { catalogAPI, referenceScope } from "./catalog-url.mjs";
import { scheduleText, type Schedule, type ScheduleStatus } from "./schedule-format.mjs";
import { when } from "./schedule";
import { TerminalWorkspace, cellId, unavailableStates, useTerminalSessions, type SessionAction, type TerminalManager } from "./terminal";
import { CellSidebar } from "./cell-sidebar";
import { auth, configureAuth, useSession, type AuthAdapter } from "./auth";
import { useSettings } from "./settings";
import { UserMenu } from "./user-menu";
import { gridGroupingKey, sidebarGroupingKey, useCellFilter } from "./cell-filter";
import { SettingsNav } from "./settings-nav";
import { SettingsPage } from "./settings-page";
import { activeCells, configDisplayName, instanceLabels, isSyncHeld, matchesState, matchesSync, ownDisplayName, syncFilter, syncFilters } from "./cells.mjs";
import { useTabVisible, useUnread } from "./use-unread";
import { RenameControl, renameCell, renameConfig } from "./display-name";
import { SyncHoldControl, setSyncHold } from "./sync-hold";
import { useInventory, type Inventory, type InventoryResource, type Doc, type Row, type RuntimeStatus } from "./inventory";
import { apiPath, catalogTitles, daemonLink, healthLink, homeLink, majordomoLink, imagesLink, kinds, listLink, newLink, newTeamLink, overviewLink, readRoute, resourceLink, settingsLink, sourcesLink, teamsLink, titles, workspaceLink, type Route } from "./routes";
import type { CreatedAgent } from "./new-agent";
import type { CreatedOptions } from "./new-cell";
import { manageAttention, viewOf } from "./views.mjs";
import { ManageNav } from "./manage-nav";
import { WorkbenchGrid } from "./workbench";
import { GetStarted } from "./get-started";
import { useOnboarding } from "./use-onboarding";
import { finishLogin, useLoginRecord } from "./login-return";
import { LoginStartPanel, useLoginSession, type LoginEnd } from "./login-session";
import { BrandMark, ConnectionFooter, SidebarRail, SidebarResizer, SidebarToggle, railWidth, useSidebarLayout, versionInfo } from "./sidebar-shell";
import { DriftBadge, ScopePath, StateBadge, driftReason, hasDrift } from "@kukeon/ui";
import { Button, DataTable, DocumentRowLink, FactList, Icon, Input, Notice, Section, Select, Tag, Tile, Well, buttonClass, type Column, type Fact } from "@kukeon/ui";
import { CreateLink, ListPagination, ListState, ResultCount, StaleNotice, collectionState, pageRows, shownPage } from "./list-parts";
import { headingAction } from "./heading-action.mjs";
import { CgroupPanel } from "./cgroup";
import { RealmImagesPanel } from "./images";
import { registryEntries } from "./connectors.mjs";
import { ImagesPage } from "./image-inventory";
import { NetworkPanel, networkKinds, type NetworkDetail } from "./network";
import { ReadFailure, ReadState, readStatus, staleClass, type ReadInput } from "./read-state";
import { formatIPv4, formatSubnet, type SpaceNetwork } from "./network-format.js";
import { useSpaceSubnets } from "./space-subnets";
import { DaemonHealthPage, DaemonLogsPage } from "./daemon";
import { CellLifecycleControls, CellRowActions, type MoreItem, type LifecycleAction, type LifecycleFeedback, type PurgeOptions } from "./lifecycle";
import { InventoryIndicator, NotificationProvider, useNotify } from "./notifications";
import { SystemNotices } from "./system-notice-toasts";
import { availableLifecycleActions, cellRemovalConfirmed, cellsWithin, deleteOperationComplete, descendantCounts, pageAfterRemoval, parentActionsAllowed, purgeOperationComplete, requestedPurgeOptions } from "./lifecycle-policy.js";
import { BulkActions, SelectAllBox, SelectRowBox, countNoun, useSelection, type BulkAction, type BulkRow } from "./bulk-ui";
import { ParentPageActions, ParentRowActions, type ParentAction } from "./scope-actions";
import { AskMajordomo, AskProvider, useAsk, MajordomoPanel, MajordomoToolbarButton, cellQuestion, mobileMaxWidth, useMajordomo, useMajordomoDock, useViewportWidth } from "./majordomo";
import { HealthPage, storedHealthSeen, type Summary } from "./health";
import { MajordomoPage } from "./majordomo-page";
import { connectorCatalogLink, identitiesLink } from "./connector-ui";
import { NewSecretPage } from "./secret-form";
import { NewBlueprintPage } from "./new-blueprint";
import { NewVolumePage } from "./new-volume";
import { NewScopePage } from "./new-scope";
import { newScopeViews } from "./scope-route.mjs";
import { StoredDocumentEdit } from "./document-editor";
import { HeadingActions, HeadingSlotsProvider, PageHeading } from "./page-heading";
import { DriftDiff } from "./drift-diff";
import { configureRouter, navigate, onRouteChange, routeHref, type Router } from "./router";
import { apiFetch, configureTransport, type Transport } from "@kukeon/api-client";
import { CellDetailsTabs, ExtensionPage, ExtensionsProvider, OverviewCards, TopBarStart, findExtensionRoute, useExtensionMenuItems, useExtensions, type ConsoleExtension } from "./extensions";

const failureStates = ["Failed", "Error", "Degraded"];

const NewCellPage = lazy(async () => ({ default: (await import("./new-cell")).NewCellPage }));
const NewPage = lazy(async () => ({ default: (await import("./new")).NewPage }));
const NewConfigPage = lazy(async () => ({ default: (await import("./new-config")).NewConfigPage }));
const ConnectorCatalogPage = lazy(async () => ({ default: (await import("./connectors-page")).ConnectorCatalogPage }));
const IdentitiesPage = lazy(async () => ({ default: (await import("./identities-page")).IdentitiesPage }));
const TeamsPage = lazy(async () => ({ default: (await import("./teams-page")).TeamsPage }));
const NewTeamPage = lazy(async () => ({ default: (await import("./teams-page")).NewTeamPage }));
const SourcesPage = lazy(async () => ({ default: (await import("./sources-page")).SourcesPage }));
const NewSourcePage = lazy(async () => ({ default: (await import("./sources-page")).NewSourcePage }));

// The page-level daemon notice (#1951): what failed and Try again, which refreshes every read. The cell page
// uses it, with its own title and placement, for a failed read of the cell document (#2029).
function DaemonNotice({ error, onRetry, title, kind, className = "daemon-notice" }: { error: Failure; onRetry: () => void; title?: string; kind?: string; className?: string }) {
  return <div className={className}>
    <Notice tone="danger" title={title ?? (error.code === "permission_denied" ? "kukeond refused the request" : "kukeond is unavailable")} action={<Button onClick={onRetry}>Try again</Button>}>
      <p>{failureTitle(error, kind)}: {error.message}</p>
    </Notice>
  </div>;
}
function validTime(value?: string): value is string {
  return !!value && !value.startsWith("0001-") && Number.isFinite(Date.parse(value));
}
// The drift check's reason for a cell whose Config was deleted: there is nothing to render, so no diff (#1768).
const configDeletedReason = "lineage Config deleted";
// Runtime status (#1951): one row of facts, State and what the daemon counts (Restarts, or the cgroup and
// container observations of a cell) and the times it reports, instead of a card per value.
// The heading note and the muted body follow the read of the resource document (read-state.tsx, #2029).
function StatusSummary({ status, kind, scope, revision = 0, held = false, read }: { status?: RuntimeStatus; kind: string; scope?: string[]; revision?: number; held?: boolean; read?: ReadInput }) {
  const container = kind === "container";
  const observations = status?.containers ?? [];
  const finished = validTime(status?.finishTime) && ["Stopped", "Failed", "Exited", "Error"].includes(status?.state ?? "");
  const times = container ? [["Started", status?.startTime], ["Finished", status?.finishTime], ["Last restart", status?.restartTime]] : [["Created", status?.createdAt], ["Updated", status?.updatedAt]];
  const facts: Fact[] = [
    { term: "State", value: <StateBadge state={status?.state} /> },
    ...container ? [{ term: "Restarts", value: status?.restartCount ?? "Not reported" }] : [
      { term: "Cgroup readiness", value: <StateBadge state={status?.cgroupReady === undefined ? undefined : status.cgroupReady ? "Ready" : "Not ready"} /> },
      { term: "Container observations", value: status?.containers ? <>{observations.length} <span className="description">· {observations.filter(item => ["Ready", "Running"].includes(item.state ?? "")).length} ready · {observations.filter(item => ["Failed", "Error"].includes(item.state ?? "")).length} failed</span></> : "Not reported" },
    ],
    ...finished && status?.exitCode !== undefined ? [{ term: "Exit code", value: <>{status.exitCode}{status.exitSignal && <span className="description"> · Signal: {status.exitSignal}</span>}</> }] : [],
    ...times.filter(([, value]) => validTime(value)).map(([label, value]) => ({ term: label!, value: <time dateTime={value}>{new Date(value!).toLocaleString()}</time> })),
  ];
  return <section className="panel runtime-status" aria-label={`${container ? "Container" : "Cell"} status`}>
    <div className="panel-heading"><h2>Runtime status</h2>{read && <ReadState {...read} kind={container ? "Container" : "Cell"} />}</div>
    <div className={`panel-body${read ? staleClass(read) : ""}`}>
      {status ? <FactList className="status-facts" facts={facts} /> : <p className="description">The daemon has not reported status for this resource.</p>}
      {(status?.reason || status?.message) && <div className="status-message"><strong>{status.reason || "Status message"}</strong>{status.message && <p>{status.message}</p>}</div>}
      {scope?.length === 4 && failureStates.includes(status?.state ?? "") && <div className="status-ask"><span>This cell is {status?.state}.</span><AskMajordomo prominent question={cellQuestion(scope, status)} subject={`cell ${scope.join(" / ")}`} /></div>}
      {(status?.outOfSync || status?.outOfSyncError) && <div className="error"><strong>{status.outOfSyncError ? "Unsyncable: the Config cannot be rendered" : "Configuration out of sync"}{held ? " (held)" : ""}</strong><p>{status.outOfSyncError || status.outOfSyncReason || "The daemon reports a configuration mismatch."}</p>{status.outOfSyncError && <p className="description">The cell starts and recovers from its stored spec until its Config renders again.</p>}{held && <p className="description">This cell's sync is held: a start or restart runs its current spec and does not apply its Config.</p>}{scope?.length === 4 && status.outOfSync && !status.outOfSyncError && status.outOfSyncReason !== configDeletedReason && <DriftDiff scope={scope} revision={revision} />}</div>}
      {container && ([ ["Repository setup", status?.repos], ["Create stages", status?.stages] ] as const).map(([label, items]) => !!items?.length && <div className="setup-status" key={label}><h3>{label}</h3><ul className="state-list">{items.map((item, i) => <li key={i}><div><strong>{item.name ?? `Stage ${item.index ?? i}`}</strong>{item.error && <p className="setup-error">{item.error}</p>}</div><StateBadge state={item.state} /></li>)}</ul></div>)}
    </div>
  </section>;
}
// The Overview leads with what an operator acts on (#1568): the cells needing attention, then one row of equal
// tiles (#1952): cells, realms, spaces, stacks, Health and the extensions' cards.
// The Health tile (#1635): the newest stored sweep report and its findings, on the Daemon page's Health tab.
function HealthTile({ reports }: { reports: Resource<Summary[]> }) {
  const latest = reports.data?.[0];
  const value = latest ? `${latest.findings} ${latest.findings === 1 ? "finding" : "findings"}` : reports.error ? "Unavailable" : reports.data ? "No report yet" : "Loading…";
  return <Tile label="Health" href={healthLink()} value={value} detail={latest ? <>Latest report {when(latest.createdAt)}</> : reports.data && !reports.error ? "A sweep stores one when it finds something" : undefined} />;
}
function Dashboard({ inventory, reports }: { inventory: Resource<Inventory>; reports: Resource<Summary[]> }) {
  const partial = inventory.error || inventory.data?.failures.length;
  const cells = inventory.data?.rows[3] ?? [];
  const states = new Map<string, number>();
  for (const row of cells) { const state = row.doc.status?.state || "Not reported"; states.set(state, (states.get(state) ?? 0) + 1); }
  // A Ready cell that is out of sync with its Config, or that is Unsyncable (its Config cannot be rendered), needs attention too.
  const attention = cells.filter(row => row.doc.status?.state !== "Ready" || hasDrift(row.doc.status));
  const tileNote = inventory.loading && !inventory.data ? "Loading…" : partial ? "Incomplete or stale data" : undefined;
  const tile = (depth: number) => <Tile key={titles[depth]} label={titles[depth]} href={listLink(depth)} value={inventory.data ? inventory.data.rows[depth].length : "—"}
    detail={tileNote ?? (depth === 3 && states.size > 0 ? <span className="tile-states" aria-label="Cell states">{[...states].map(([state, count]) => `${count} ${state}`).join(" · ")}</span> : undefined)} />;
  return <>
    <Section title="Needs attention" label="Cells needing attention" className="attention-panel" actions={<span className="count tabular-nums">{partial ? "Incomplete" : `${attention.length} of ${cells.length} cells`}</span>}>
      {attention.length ? <ul className="attention-list">{attention.map(row => <li key={JSON.stringify(row.scope)}><a className="resource-name" href={resourceLink(row.scope)}>{row.doc.metadata.name}</a><span className="mono-id">{row.scope.slice(0, 3).join(" / ")}</span><span className="attention-badges"><StateBadge state={row.doc.status?.state} /><DriftBadge status={row.doc.status} held={isSyncHeld(row.doc)} /></span>{hasDrift(row.doc.status) && <p className="attention-reason">{driftReason(row.doc.status, isSyncHeld(row.doc))}</p>}</li>)}</ul>
        : <p className="attention-empty" role="status">{inventory.loading && !inventory.data ? "Loading cell states…" : partial ? "Cell states could not be fully loaded." : cells.length ? <><StateBadge state="Ready" /> All cells Ready</> : "No cells found."}</p>}
    </Section>
    <div className="tile-row">{tile(3)}{[0, 1, 2].map(tile)}<HealthTile reports={reports} /><OverviewCards /></div>
  </>;
}
// SpaceCIDR renders one Space's subnet: allocated, legacy conflist and unallocated read differently, and a
// failed read says so without breaking the row.
function SpaceCIDR({ subnet }: { subnet?: Resource<SpaceNetwork> }) {
  if (subnet?.data) return <span className={subnet.data.subnetSource === "allocator" && subnet.data.subnetCIDR ? undefined : "description"}>{formatSubnet(subnet.data)}</span>;
  if (subnet?.error) return <span className="cidr-error" title={subnet.error.message}>Unavailable</span>;
  return <span className="description" aria-label="Loading subnet">…</span>;
}
// A row of a Realms, Spaces, Stacks or Cells table as its bulk actions see it (#1745).
type ListRow = BulkRow & { state?: string };
const cellNoun = countNoun("cell");
const listNouns = [countNoun("realm"), countNoun("space"), countNoun("stack"), cellNoun];
// The Cells table's bulk actions: each row action, one confirmation for the batch.
function cellBulkActions(operations: Record<string, LifecycleFeedback>): BulkAction<ListRow>[] {
  const busy = (row: ListRow) => operations[row.key]?.phase === "pending" ? "an action on it is still running" : "";
  const running = (row: ListRow) => busy(row) || (row.state === "Ready" ? "" : `not Ready (${row.state || "no state"})`);
  return [
    { name: "start", verb: "Start", consequence: "Starts each cell.", reasonOf: row => busy(row) || (availableLifecycleActions(row.state).includes("start") ? "" : "already Ready") },
    { name: "stop", verb: "Stop", danger: true, consequence: "Stops each cell; its terminal sessions end.", reasonOf: running },
    { name: "restart", verb: "Restart", consequence: "Stops and starts each cell; its terminal sessions end.", reasonOf: running },
    { name: "kill", verb: "Kill", danger: true, reasonOf: busy, acknowledgment: "I understand this immediately terminates the running containers of every cell listed.",
      consequence: "Kill immediately terminates all containers in each cell and sets it to Stopped. The cells' metadata and configuration remain, but running process work may be lost." },
    { name: "delete", verb: "Delete", danger: true, reasonOf: busy, acknowledgment: "I understand Delete removes these cells but does not perform Purge cleanup.",
      consequence: "Delete removes each cell's containers, cgroup and metadata when kukeond validation permits. It does not perform Purge's broader cleanup." },
    { name: "purge", verb: "Purge", danger: true, reasonOf: busy, purge: true,
      consequence: "Purge requests the CLI's comprehensive cleanup of each cell, including CNI resources and orphaned containers. Cleanup can be partial, and Purge may not be reversible." },
  ];
}
// The Realms, Spaces and Stacks tables' bulk actions: Delete and Purge, with one set of options.
function parentBulkActions(depth: number, operations: Record<string, LifecycleFeedback>): BulkAction<ListRow>[] {
  const kind = kinds[depth];
  const reasonOf = (row: ListRow) => !parentActionsAllowed(row.scope) ? `this ${kind} cannot be removed here` : operations[row.key]?.phase === "pending" ? "an action on it is still running" : "";
  return [
    { name: "delete", verb: "Delete", danger: true, reasonOf, options: true, acknowledgment: `I understand Delete removes these ${kind === "realm" ? "realms" : `${kind}s`} but does not perform Purge cleanup.`,
      consequence: `Delete removes each ${kind}'s metadata and cgroup when kukeond validation permits. Without --cascade or --force, kukeond refuses one that has children.` },
    { name: "purge", verb: "Purge", danger: true, reasonOf, options: true, purge: true,
      consequence: `Purge requests the CLI's comprehensive cleanup of each ${kind}, including daemon-managed resources such as CNI networks. Cleanup can be partial, and Purge may not be reversible.` },
  ];
}
// The Cells table's Sync filter (#1817), in the DriftBadge wording.
const syncLabels: Record<string, string> = { "in-sync": "In sync", drift: "Drift", unsyncable: "Unsyncable" };

// The list views by depth, and what each kind is: the empty list says so (#1952).
const listViews = ["realms", "spaces", "stacks", "cells"];
const listAbout = [
  "A realm is a containerd namespace with its own spaces. kuke init creates default and kuke-system.",
  "A space is a realm's network: one /24 its cells share.",
  "A stack groups related cells inside a space.",
  "A cell is a set of co-located containers that share a network and a cgroup.",
];
function ResourceList({ depth, inventory, parent, state: initialState, sync: initialSync, operations, onRealmFilter, onLifecycleAction, onParentAction, onRetry }: {
  depth: number;
  inventory: Resource<Inventory>;
  parent: string[];
  // The State filter, preselected by ?state= (#1635).
  state?: string;
  // The Cells table's Sync filter, preselected by ?sync= (#1817); an unknown value is All.
  sync?: string;
  operations: Record<string, LifecycleFeedback>;
  // Told the Realm filter's choice, "" for all, which the heading's New button prefills.
  onRealmFilter: (realm: string) => void;
  // Both resolve to the action's final feedback, so a batch can report each row (#1745); quiet leaves the
  // per-row toast to the batch's one summary.
  onLifecycleAction: (scope: string[], action: LifecycleAction, state?: string, options?: PurgeOptions, quiet?: boolean) => Promise<LifecycleFeedback | undefined>;
  onParentAction: (scope: string[], action: ParentAction, options: PurgeOptions, quiet?: boolean) => Promise<LifecycleFeedback | undefined>;
  // Reads the inventory again: the failed list's Try again.
  onRetry: () => void;
}) {
  const [search, setSearch] = useState("");
  const [realm, setRealm] = useState("");
  useEffect(() => { onRealmFilter(realm); return () => onRealmFilter(""); }, [realm, onRealmFilter]);
  const [state, setState] = useState(initialState ?? "");
  const [sync, setSync] = useState(depth === 3 ? syncFilter(initialSync) : "");
  const [page, setPage] = useState(0);
  const rows = inventory.data?.rows[depth] ?? [];
  const scoped = rows.filter(row => parent.every((name, i) => row.scope[i] === name));
  // Active and Stopped or exited are the Cells table's; the other tables filter on an exact state.
  const stateMatches = (value: string | undefined) => depth === 3 ? matchesState(value, state) : !state || (value ?? "") === state;
  const filtered = scoped.filter(row => (!realm || row.scope[0] === realm) && stateMatches(row.doc.status?.state) && matchesSync(row.doc.status, sync) && row.scope.join(" / ").toLowerCase().includes(search.toLowerCase()));
  // All states, Active, Stopped or exited, then each state present in the rows (and a preselected one).
  const states = [...new Set([...rows.map(row => row.doc.status?.state || ""), ...(state && !["active", "inactive"].includes(state) ? [state] : [])].filter(Boolean))].sort();
  // Row selection (#1745): by row key, across pages and searches; the header box takes every matching row.
  const keyOf = (scope: string[]) => JSON.stringify(scope);
  const selection = useSelection(scoped.map(row => keyOf(row.scope)), !!inventory.data);
  const matchingKeys = filtered.map(row => keyOf(row.scope));
  const selectedRows: ListRow[] = scoped.filter(row => selection.has(keyOf(row.scope))).map(row => ({ key: keyOf(row.scope), scope: row.scope, label: row.scope.join(" / "), state: row.doc.status?.state }));
  const bulkActions = depth === 3 ? cellBulkActions(operations) : parentBulkActions(depth, operations);
  const runBulk = async (row: ListRow, action: BulkAction<ListRow>, options: PurgeOptions) => {
    const feedback = depth === 3
      ? await onLifecycleAction(row.scope, action.name as LifecycleAction, row.state, action.name === "purge" ? { force: false, cascade: false } : undefined, true)
      : await onParentAction(row.scope, action.name as ParentAction, options, true);
    return { ok: feedback?.phase === "success", message: feedback?.message ?? "Another action on it is still running." };
  };
  const currentPage = shownPage(page, filtered.length);
  const shown = pageRows(filtered, currentPage);
  // The Spaces table reads each visible Space's subnet: a Space document carries no CIDR.
  const subnets = useSpaceSubnets(depth === 1 ? shown.map(row => row.scope) : [], inventory.data?.updatedAt ?? "");
  const clear = () => { setSearch(""); setRealm(""); setState(""); setSync(""); setPage(0); };
  const noun = titles[depth].toLowerCase();
  const listed = collectionState({ loaded: !!inventory.data, error: inventory.error, total: scoped.length, matching: filtered.length });
  const create = headingAction({ view: listViews[depth], scope: [], parent });
  const columns: Column<Row>[] = [
    { key: "select", header: <SelectAllBox selection={selection} matching={matchingKeys} label={`Select all ${listNouns[depth](matchingKeys.length)} matching`} />, label: "", className: "bulk-column",
      cell: row => <SelectRowBox selection={selection} rowKey={keyOf(row.scope)} label={`Select ${kinds[depth]} ${row.scope.join(" / ")}`} /> },
    { key: "name", header: "Name", cell: row => <a className="resource-name" href={resourceLink(row.scope)}>{row.doc.metadata.name}</a> },
    { key: "state", header: "State", cell: row => <><StateBadge state={row.doc.status?.state} />{depth === 3 && <DriftBadge status={row.doc.status} held={isSyncHeld(row.doc)} />}{depth === 3 && scheduledRun(row.doc) && <span className="tag scheduled-badge" title={`Scheduled run of Config ${scheduledRun(row.doc)!.config}`}>Scheduled</span>}{depth === 3 && failureStates.includes(row.doc.status?.state ?? "") && <AskMajordomo question={cellQuestion(row.scope, row.doc.status)} subject={`cell ${row.scope.join(" / ")}`} />}</> },
    ...depth === 1 ? [{ key: "cidr", header: "CIDR", kind: "mono" as const, className: "space-cidr", cell: (row: Row) => <SpaceCIDR subnet={subnets[JSON.stringify(row.scope)]} /> }] : [],
    ...depth > 0 ? [{ key: "scope", header: "Scope", className: "scope-cell", cell: (row: Row) => <ScopePath parts={row.scope.slice(0, -1)} /> }] : [],
  ];
  return <section className="list-panel" aria-label={`${titles[depth]} list`} aria-busy={inventory.loading}>
    <div className="list-controls"><label className="search-field">Search<Input type="search" placeholder={`Search ${noun}…`} value={search} onChange={e => { setSearch(e.target.value); setPage(0); }} /></label>{depth > 0 && <label>Realm<Select aria-label="Filter by realm" value={realm} onChange={e => { setRealm(e.target.value); setPage(0); }}><option value="">All realms</option>{inventory.data?.rows[0].map(row => <option key={row.scope[0]}>{row.scope[0]}</option>)}</Select></label>}<label>State<Select aria-label="Filter by state" value={state} onChange={e => { setState(e.target.value); setPage(0); }}><option value="">All states</option>{depth === 3 && <><option value="active">Active</option><option value="inactive">Stopped or exited</option></>}{states.map(value => <option key={value} value={value}>{value}</option>)}</Select></label>{depth === 3 && <label>Sync<Select aria-label="Filter by sync" value={sync} onChange={e => { setSync(e.target.value); setPage(0); }}><option value="">All</option>{syncFilters.map(value => <option key={value} value={value}>{syncLabels[value]}</option>)}</Select></label>}<ResultCount count={listed ? 0 : filtered.length} /></div>
    {parent.length > 0 && <p className="scope-filter">Scope: {parent.join(" / ")} <a href={listLink(depth)}>Clear scope</a></p>}
    {inventory.data && listed !== "failed" && <StaleNotice error={inventory.error ?? (inventory.data.failures.length ? { code: "partial", message: "Some resources could not be read; the list may be incomplete." } : undefined)} noun={noun} onRetry={onRetry} />}
    <BulkActions rows={selectedRows} actions={bulkActions} noun={listNouns[depth]} selection={selection} run={runBulk} />
    {listed ? <ListState state={listed} noun={noun} about={listAbout[depth]} create={create && <CreateLink label={create.label} route={create.route} />} error={inventory.error} onClear={clear} onRetry={onRetry} />
      : <DataTable label={`${titles[depth]} table`} className="bulk-table" columns={columns} rows={shown} rowKey={row => keyOf(row.scope)}
        actions={row => depth === 3 ? <CellRowActions scope={row.scope} state={row.doc.status?.state} operation={operations[JSON.stringify(row.scope)]} onAction={onLifecycleAction} /> : <ParentRowActions scope={row.scope} counts={descendantCounts(inventory.data?.rows ?? [], row.scope)} allowed={parentActionsAllowed(row.scope)} operation={operations[JSON.stringify(row.scope)]} onAction={onParentAction} />} />}
    <ListPagination page={currentPage} count={filtered.length} label={`${titles[depth]} pages`} onPage={setPage} />
  </section>;
}
// What an edited document cannot change, and what a change does, by depth (internal/controller/apply/diff.go).
const scopeEditNotes = [
  "Its name and containerd namespace cannot be changed.",
  "Its name, realm and CNI config path cannot be changed. New egress rules take effect at once; new container defaults apply to containers created or updated later.",
  "Its name, realm and space cannot be changed.",
];
function ResourceDetails({ route, revision, inventory, operations, onParentAction, onChanged }: {
  route: Route;
  revision: number;
  inventory: Resource<Inventory>;
  operations: Record<string, LifecycleFeedback>;
  onParentAction: (scope: string[], action: ParentAction, options: PurgeOptions) => void;
  onChanged: () => void;
}) {
  const depth = route.scope.length - 1;
  const kind = kinds[depth];
  // Realms, Spaces and Stacks are edited and removed on their page (#1857); cells and containers are not.
  const isParent = depth < 3;
  const detail = useResource<Doc>(apiPath(route.scope), revision);
  const containers = useResource<{ id: string; attachable?: boolean; root?: boolean }[]>(depth === 3 ? `${apiPath(route.scope)}/containers` : null, revision);
  const status = detail.data && (depth === 3 || depth === 4) && !route.document && <StatusSummary status={detail.data.status} kind={kind} read={{ error: detail.error, loading: detail.loading, hasData: true }} />;
  const labels = Object.entries(detail.data?.metadata.labels ?? {});
  const facts: Fact[] = detail.data ? [
    { term: "State", value: <StateBadge state={detail.data.status?.state} /> },
    { term: "Name", value: detail.data.metadata.name },
    { term: "Kind", value: detail.data.kind ?? kind },
    { term: "Scope", value: route.scope.join(" / "), mono: true },
    { term: "API version", value: detail.data.apiVersion ?? "Not reported" },
    { term: "Labels", value: labels.length ? <span className="tag-list">{labels.map(([key, value]) => <Tag key={key}>{key}: {value}</Tag>)}</span> : "No labels" },
  ] : [];
  // The document view is the page's one Well, not a box inside a section (#1952).
  const overview = detail.data && (route.document
    ? <div className="document-view"><h2>API document</h2><Well label={`Complete ${kind} JSON`}>{JSON.stringify(detail.data, null, 2)}</Well></div>
    : <Section title="Resource overview" className="resource-overview"><FactList facts={facts} />{depth < 3 && <a className="text-link" href={listLink(depth + 1, route.scope)}>View {titles[depth + 1].toLowerCase()} in this {kind}</a>}</Section>);
  const related = detail.data && !route.document && <RelatedResources doc={detail.data} revision={revision} />;
  // The same read states as the cell page's Containers panel (#2029).
  const containersRead = { error: containers.error ?? detail.error, loading: containers.loading || detail.loading, hasData: !!containers.data };
  const containersStatus = readStatus(containersRead);
  const containerPanel = depth === 3 && <Section title="Containers" className={`container-panel${staleClass(containersRead)}`} actions={<ReadState {...containersRead} kind="Cell" />}>{containersStatus === "loading" && <p role="status">Loading containers…</p>}{containersStatus === "failed" && <ReadFailure what="The containers could not be read." error={containersRead.error!} kind="Cell" onRetry={onChanged} />}{containersStatus !== "failed" && containers.data && !containers.data.length && <p>No containers found.</p>}<ul className="state-list">{containers.data?.map(container => <li key={container.id}><a className="text-link" href={resourceLink([...route.scope, container.id])}>{container.id}</a><StateBadge state={detail.data?.status?.containers?.find(item => item.name === container.id || item.id === container.id)?.state} /><DocumentRowLink href={resourceLink([...route.scope, container.id], true)} label={container.id} /></li>)}</ul></Section>;
  const editing = isParent && !!detail.data && !!route.edit && !route.document;
  const removable = parentActionsAllowed(route.scope);
  return <>
    {/* The page's actions in the guideline's order: Back, Edit, the kind's own, Delete (in More actions). */}
    {/* A container's page goes back to its cell (#1951): its breadcrumb no longer lists the scope its header shows. */}
    <HeadingActions back={depth === 4 ? <a className="page-back" href={resourceLink(route.scope.slice(0, 4))}>← Back to {route.scope[3]}</a> : <a className="page-back" href={listLink(Math.min(depth, 3))}>← Back to {titles[Math.min(depth, 3)].toLowerCase()}</a>}>
      {isParent && detail.data && !editing && <a className={buttonClass({})} href={resourceLink(route.scope, false, true)}>Edit document</a>}
      <a className={buttonClass({})} href={resourceLink(route.scope, !route.document)}>{route.document ? "Show overview" : "View document"}</a>
      {isParent && detail.data && <ParentPageActions scope={route.scope} counts={descendantCounts(inventory.data?.rows ?? [], route.scope)} allowed={removable} operation={operations[JSON.stringify(route.scope)]} onAction={onParentAction} />}
    </HeadingActions>
    {detail.loading && <p role="status">Loading {kind} details…</p>}
    {detail.error && <ErrorNotice error={detail.error} kind={kind} />}
    {detail.error && detail.data && <p className="stale">Stale resource details — refresh failed.</p>}
    {isParent && detail.data && !removable && <Notice title={`Delete and Purge are unavailable`}><p>The <code>{route.scope[0]}</code> realm cannot be deleted or purged here, because kukeond runs in it.</p></Notice>}
    {editing && <StoredDocumentEdit kind={titles[depth].slice(0, -1)} scope={route.scope} documentAPI={`${apiPath(route.scope)}/document`} applyAPI={`${apiPath(route.scope)}/apply`} page={resourceLink(route.scope)} description={scopeEditNotes[depth]} revision={revision} onChanged={onChanged} />}
    {!editing && <div className="resource-sections">
      {status}
      {overview}
      {related}
      {containerPanel}
      {depth === 0 && detail.data && !route.document && <RealmImagesPanel realm={route.scope[0]} revision={revision} credentials={registryEntries(detail.data).length} />}
      {detail.data && !route.document && networkKinds.includes(kind) && <NetworkPanel scope={route.scope} revision={revision} onRetry={onChanged} />}
      {detail.data && !route.document && <CgroupPanel scope={route.scope} revision={revision} onRetry={onChanged} />}
    </div>}
  </>;
}

type CellView = "terminal" | "read";
type LifecycleResponse = {
  error?: { code?: string; message?: string; phase?: string; stoppedFirst?: boolean };
  killed?: boolean;
  containersDeleted?: boolean;
  cgroupDeleted?: boolean;
  metadataDeleted?: boolean;
  purgeSucceeded?: boolean;
  force?: boolean;
  cascade?: boolean;
  deleted?: string[];
  purged?: string[];
};

type ParentActionResponse = {
  error?: { code?: string; message?: string };
  metadataDeleted?: boolean;
  purgeSucceeded?: boolean;
  force?: boolean;
  cascade?: boolean;
  deleted?: string[];
  purged?: string[];
};

async function readCellPresence(scope: string[]): Promise<boolean | null> {
  try {
    const response = await apiFetch(apiPath(scope), { headers: { Accept: "application/json" } });
    if (response.status === 404) return false;
    return response.ok ? true : null;
  } catch {
    return null;
  }
}

// cellTerminal (#/workspace/...) and cellRead (#/resource/...) share one mounted screen so switching
// between them keeps the TerminalWorkspace, and therefore every attached session, alive.
function CellDetailsScreen({ title, view, scope, revision, inventory, manager, autoAttach, operations, onLifecycleAction, inPanel, onTogglePanel, onChanged }: {
  onChanged: () => void;
  inPanel: boolean;
  onTogglePanel: (scope: string[]) => void;
  title: string;
  view: CellView;
  scope: string[] | null;
  revision: number;
  inventory: InventoryResource;
  manager: TerminalManager;
  autoAttach: boolean;
  operations: Record<string, LifecycleFeedback>;
  onLifecycleAction: (scope: string[], action: LifecycleAction, state?: string, options?: PurgeOptions) => void;
}) {
  const [terminalExpanded, setTerminalExpanded] = useState(false);
  const [terminalToolsHost, setTerminalToolsHost] = useState<HTMLDivElement | null>(null);
  const [sessionActions, setSessionActions] = useState<SessionAction[]>([]);
  const screen = useRef<HTMLDivElement>(null);
  const terminalBar = useRef<HTMLDivElement>(null);
  const scopeKey = JSON.stringify(scope ?? []);
  const detail = useResource<Doc>(scope ? apiPath(scope) : null, revision);
  const containers = useResource<{ id: string; attachable?: boolean; root?: boolean }[]>(scope ? `${apiPath(scope)}/containers` : null, revision);
  const inventoryState = scope ? inventory.data?.rows[3].find(row => JSON.stringify(row.scope) === scopeKey)?.doc.status?.state : undefined;
  const cellState = detail.data?.status?.state ?? inventoryState;
  const operation = operations[scopeKey];
  const terminalView = view === "terminal";
  const status = detail.data && <StatusSummary status={detail.data.status} kind="cell" scope={scope ?? undefined} revision={revision} held={isSyncHeld(detail.data)} read={{ error: detail.error, loading: detail.loading, hasData: true }} />;
  // Detail loading and failures live in a fixed-size badge in the title row, so nothing renders between
  // the row and the terminal and the row's height never changes.
  const detailState = !scope ? null
    : detail.error ? detail.data ? { tone: "stale", label: "Stale cell details — refresh failed." } : { tone: "failed", label: `${failureTitle(detail.error, "Cell")}: ${detail.error.message}` }
      : detail.loading && !detail.data ? { tone: "checking", label: "Loading cell details…" } : null;

  useEffect(() => { setTerminalExpanded(false); }, [scopeKey, view]);

  // Stack the fixed terminal bar below the toolbar (whose actions sit above it) and the expanded terminal below
  // the bar; both heights change when they wrap at narrow or zoomed widths.
  useLayoutEffect(() => {
    const host = screen.current, bar = terminalBar.current;
    if (!terminalExpanded || !host || !bar) return;
    const toolbar = host.closest(".workspace")?.querySelector<HTMLElement>(".toolbar");
    const place = () => {
      if (toolbar) host.style.setProperty("--terminal-expanded-bar-top", `${Math.ceil(toolbar.getBoundingClientRect().bottom) + 8}px`);
      host.style.setProperty("--terminal-expanded-top", `${Math.ceil(bar.getBoundingClientRect().bottom) + 8}px`);
    };
    place();
    const observer = new ResizeObserver(place);
    observer.observe(bar);
    if (toolbar) observer.observe(toolbar);
    window.addEventListener("resize", place);
    return () => {
      observer.disconnect(); window.removeEventListener("resize", place);
      host.style.removeProperty("--terminal-expanded-bar-top"); host.style.removeProperty("--terminal-expanded-top");
    };
  }, [terminalExpanded]);

  // The Config this cell was created from, read from spec.provenance like the Config page's "Cells using
  // this Config" panel reads it the other way.
  const sourceConfig = detail.data ? configForCell(detail.data) : null;
  const sourceConfigScope = sourceConfig ? referenceScope(sourceConfig) : [];
  // Display names (#1692): the instance label the agent lists show, the cell's own name and its agent's.
  const allCells = inventory.data?.rows[3];
  const configs = inventory.data?.configs;
  const labels = useMemo(() => instanceLabels(allCells ?? [], configs), [allCells, configs]);
  const instanceLabel = scope ? labels.get(scopeKey) : undefined;
  const inventoryDoc = scope ? allCells?.find(row => JSON.stringify(row.scope) === scopeKey)?.doc : undefined;
  const cellDisplayName = ownDisplayName(inventoryDoc ?? detail.data);
  const agentConfig = sourceConfig ? configs?.find(doc => doc.metadata.name === sourceConfig.name && (doc.metadata.realm ?? "") === (sourceConfig.realm ?? "") && (doc.metadata.space ?? "") === (sourceConfig.space ?? "") && (doc.metadata.stack ?? "") === (sourceConfig.stack ?? "")) : undefined;
  const agentName = configDisplayName(agentConfig).name;
  // A scheduled run names its Config by label and its fire time by name; the Config itself is read only
  // on cellRead, for its schedule.
  const run = detail.data ? scheduledRun(detail.data) : null;
  // One network read per refresh on cellRead, shared by the IP address row and the Network section;
  // cellTerminal reads none.
  const network = useResource<NetworkDetail>(scope && !terminalView ? `${apiPath(scope)}/network` : null, revision);
  const cellNetwork = network.data && !Array.isArray(network.data) ? network.data.cell : undefined;
  // A failed read wins over the last value: the row never shows an address the daemon could not confirm, and it
  // says why in text, not in a tooltip nothing can focus (#2029).
  const ipRow = <><dt>IP address</dt><dd className="cell-ip">{network.error ? <>Unavailable <span className="description">· the network read failed</span></> : cellNetwork ? <>{cellNetwork.ipv4State === "assigned" ? <code>{formatIPv4(cellNetwork)}</code> : formatIPv4(cellNetwork)}{cellNetwork.ipv4State === "assigned" && cellNetwork.rootContainer && <span className="description"> · root container <code>{cellNetwork.rootContainer}</code></span>}</>
    : network.loading ? "Loading…" : "Not reported"}</dd></>;
  const sourceConfigDoc = useResource<{ spec?: { schedule?: Schedule }; status?: { schedule?: ScheduleStatus } }>(sourceConfig && !terminalView ? catalogAPI("configs", sourceConfigScope) : null, revision);
  const sourceSchedule = sourceConfigDoc.data?.spec?.schedule;
  const scheduleRow = (run || sourceSchedule) && <><dt>Schedule</dt><dd className="cell-schedule">
    {run && <p>Scheduled run of {sourceConfig ? <a className="resource-name" href={catalogLink("configs", sourceConfigScope)}>{run.config}</a> : <code>{run.config}</code>}, fired {run.firedAt ? when(run.firedAt) : "at an unknown time"}.</p>}
    {sourceSchedule && <p><a className="resource-name" href={catalogLink("configs", sourceConfigScope)}>{sourceConfigScope.at(-1)}</a> runs <code>{scheduleText(sourceSchedule)}</code>{sourceSchedule.suspend ? " (suspended)" : ""} · next {sourceSchedule.suspend ? "—" : when(sourceConfigDoc.data?.status?.schedule?.nextScheduleTime)} · last {when(sourceConfigDoc.data?.status?.schedule?.lastScheduleTime)}</p>}
    {run && sourceConfigDoc.error?.code === "not_found" && <p className="description">The Config no longer exists.</p>}
  </dd></>;
  const overview = detail.data && scope && <section className="panel resource-overview">
    <div className="panel-heading"><h2>Resource overview</h2><div className="cell-overview-actions"><StateBadge state={detail.data.status?.state} /><a className={buttonClass({ size: "sm" })} href={resourceLink(scope, true)} target="_blank" rel="noopener noreferrer">View document</a></div></div>
    <div className="panel-body"><dl className="details-grid">
      {/* The agent's and the instance's display names (#1692) ride on the Config and Name rows, so the
          overview keeps its height. */}
      <dt>Config</dt><dd className={sourceConfig ? "display-name-row" : undefined}>{sourceConfig ? <><a className="resource-name" href={catalogLink("configs", sourceConfigScope)}>{sourceConfigScope.join(" / ")}</a>{agentName && <span className="badge agent-display-name">Agent: {agentName}</span>}<RenameControl subject={`agent ${sourceConfigScope.join(" / ")}`} current={ownDisplayName(agentConfig)} onSave={async value => { const ref = { name: sourceConfig.name ?? "", realm: sourceConfig.realm ?? scope[0], space: sourceConfig.space, stack: sourceConfig.stack }; inventory.setConfigAnnotations(ref, await renameConfig(ref, value)); onChanged(); }} /></> : "Not created from a Config"}</dd>
      {/* The sync hold (#2003) is offered where the daemon accepts it: on a cell with a kukeon.io/config label. */}
      {detail.data.metadata?.labels?.["kukeon.io/config"] && <><dt>Sync</dt><dd className="sync-hold-row"><SyncHoldControl subject={`instance ${scope.join(" / ")}`} held={isSyncHeld(inventoryDoc ?? detail.data)} onToggle={async hold => { inventory.setCellAnnotations(scope, await setSyncHold(scope, hold, (inventoryDoc ?? detail.data)?.metadata?.annotations)); onChanged(); }} /></dd></>}
      {ipRow}
      {scheduleRow}
      <dt>Labels</dt><dd>{Object.entries(detail.data.metadata.labels ?? {}).map(([key, value]) => <Tag key={key}>{key}: {value}</Tag>)}{!Object.keys(detail.data.metadata.labels ?? {}).length && "No labels"}</dd>
      <dt>Name</dt><dd className="display-name-row"><span>{detail.data.metadata.name}</span>{cellDisplayName ? <span className="badge instance-display-name">Display name: {cellDisplayName}</span> : instanceLabel && <span className="badge instance-display-name">Listed as {instanceLabel}</span>}<RenameControl subject={`instance ${scope.join(" / ")}`} current={cellDisplayName} onSave={async value => { inventory.setCellAnnotations(scope, await renameCell(scope, value)); onChanged(); }} /></dd>
      {/* The CRUDL guideline's reason why there is no Edit, on this row for the same height: a cell created
          from a Config changes through it and takes the change on its next start (#1915). */}
      <dt>Kind</dt><dd>{detail.data.kind ?? "cell"} <span className="description cell-edit-note">{sourceConfig
        ? <>Change this cell through its Config, <a className="resource-name" href={catalogLink("configs", sourceConfigScope)}>{sourceConfigScope.at(-1)}</a>, then restart it.{isSyncHeld(detail.data) ? " Its sync is held: a restart runs its current spec, so release the hold first." : detail.data.status?.outOfSync && !detail.data.status.outOfSyncError ? " Its Config has changed: a restart applies the change." : ""}</>
        : "This cell has no Config, so it cannot be changed. Create a new cell to run other settings."}</span></dd>
      <dt>Scope</dt><dd className="mono-id">{scope.join(" / ")}</dd>
      <dt>API version</dt><dd>{detail.data.apiVersion ?? "Not reported"}</dd>
    </dl></div>
  </section>;

  // The Containers panel lists the containers read and colours each from the cell document's observations, so its
  // note follows both reads: stale when either failed while the list is held (#2029).
  const containersRead = { error: containers.error ?? detail.error, loading: containers.loading || detail.loading, hasData: !!containers.data };
  const containersStatus = readStatus(containersRead);
  const containerPanel = <section className="panel container-panel">
    <div className="panel-heading"><h2>Containers</h2><ReadState {...containersRead} kind="Cell" /></div>
    <div className={`panel-body${staleClass(containersRead)}`}>
      {containersStatus === "loading" && <p role="status">Loading containers…</p>}
      {containersStatus === "failed" && <ReadFailure what="The containers could not be read." error={containersRead.error!} kind="Cell" onRetry={onChanged} />}
      {containersStatus !== "failed" && containers.data && !containers.data.length && <p>No containers found.</p>}
      <ul className="state-list">{containers.data?.map(container => <li key={container.id}><a className="text-link" href={resourceLink([...(scope ?? []), container.id])}>{container.id}</a><StateBadge state={detail.data?.status?.containers?.find(item => item.name === container.id || item.id === container.id)?.state} /><DocumentRowLink href={resourceLink([...(scope ?? []), container.id], true)} label={container.id} newTab /></li>)}</ul>
    </div>
  </section>;

  const switchLabel = scope ? `${terminalView ? "View details for" : "Open terminal for"} ${scope.join(" / ")}` : "";
  // What the "more" menu lists when the toolbar folds (#1951): the view switch, the terminal's session
  // actions and Ask majordomo, in the toolbar's order.
  const ask = useAsk();
  const folded: MoreItem[] = scope ? [
    { id: "view", label: terminalView ? "View cell details" : "Open cell terminal", onSelect: () => navigate(terminalView ? resourceLink(scope) : workspaceLink(scope)) },
    ...(terminalView ? sessionActions : []),
    ...(ask ? [{ id: "ask", label: "Ask majordomo", onSelect: () => ask(cellQuestion(scope, detail.data?.status ?? { state: cellState })) }] : []),
  ] : [];
  return <div className="cell-detail-screen" ref={screen} hidden={!scope}>
    {scope && <div className="page-heading cell-page-heading">
      {/* cellTerminal keeps one action row: title, view switch, terminal tools, then lifecycle actions. */}
      <div ref={terminalBar} className={`cell-page-title-row${terminalView ? " cell-terminal-bar" : ""}${terminalExpanded ? " is-terminal-expanded" : ""}`}>
        <h1 tabIndex={-1} title={instanceLabel ? scope.join(" / ") : title}>{instanceLabel ?? title}</h1>
        {instanceLabel && <span className="cell-page-name mono-id" title={scope.join(" / ")}>{scope[3]}</span>}
        <span className={`cell-detail-state ${detailState?.tone ?? "is-idle"}`} aria-hidden={!detailState} tabIndex={detailState ? 0 : -1} aria-label={detailState ? `Cell details: ${detailState.label}` : undefined} data-tooltip={detailState?.label}><span className="dot" aria-hidden="true" /></span>
        {/* The toolbar (#1951): the session group (view switch, container, attach, replay, exec, side panel,
            expand, Ask majordomo), a separator, then the lifecycle group (Start or Stop, Restart, more). When
            the row is too narrow for both, the container query in style.css keeps the container picker, Start
            or Stop and "more", and the menu lists the rest, so the title is never what gives way. */}
        <div className="cell-toolbar">
          <div className="cell-toolbar-session" role="group" aria-label="Session">
            <a className="icon-button cell-view-switch" href={terminalView ? resourceLink(scope) : workspaceLink(scope)} aria-label={switchLabel} title={terminalView ? "View cell details" : "Open cell terminal"}>
              <svg viewBox="0 0 24 24" aria-hidden="true" focusable="false">
                {terminalView ? <><circle cx="12" cy="12" r="9" /><path d="M12 11v5" /><path d="M12 7.5h.01" /></> : <><rect x="3" y="4.5" width="18" height="15" rx="2" /><path d="m7 9.5 3 2.5-3 2.5" /><path d="M12.5 15H17" /></>}
              </svg>
            </a>
            <div className="cell-terminal-tools" ref={setTerminalToolsHost} hidden={!terminalView} />
            <AskMajordomo prominent={failureStates.includes(cellState ?? "")} question={cellQuestion(scope, detail.data?.status ?? { state: cellState })} subject={`cell ${scope.join(" / ")}`} />
          </div>
          <span className="cell-toolbar-separator" aria-hidden="true" />
          <CellLifecycleControls scope={scope} state={cellState} operation={operation} onAction={onLifecycleAction} startInNotice={terminalView && unavailableStates.has(cellState ?? "")} folded={folded} />
        </div>
      </div>
    </div>}
    <section className="cell-terminal-view" aria-label="Cell terminal" hidden={!terminalView}>
      <TerminalWorkspace scope={scope} revision={revision} inventory={inventory} manager={manager} autoAttach={autoAttach} visible={terminalView && !!scope} controlsHost={terminalToolsHost} onExpandedChange={setTerminalExpanded} inPanel={inPanel} onTogglePanel={onTogglePanel} operation={operation} onLifecycleAction={onLifecycleAction} onSessionActions={setSessionActions} />
    </section>
    <section className="cell-overview-content" aria-label="Cell details" hidden={terminalView}><CellDetailsTabs scope={scope ?? []} active={!!scope && !terminalView}>{/* A failed cell document read is the page's one alert (#2029): the sections below show only their badge. */}{detail.error && <DaemonNotice className="cell-read-notice" error={detail.error} kind="Cell" title={detail.data ? "The cell details could not be refreshed" : "The cell details could not be read"} onRetry={onChanged} />}{status}{containerPanel}{overview}{scope && !terminalView && <NetworkPanel scope={scope} revision={revision} detail={network} onRetry={onChanged} />}{scope && !terminalView && <CgroupPanel scope={scope} revision={revision} onRetry={onChanged} />}</CellDetailsTabs></section>
  </div>;
}

function App({ user, onSignOut }: { user: string; onSignOut: () => void }) {
  const [revision, setRevision] = useState(0);
  const refresh = useCallback(() => setRevision(value => value + 1), []);
  const [operations, setOperations] = useState<Record<string, LifecycleFeedback>>({});
  const { notify } = useNotify();
  // The cell on screen when a lifecycle result arrives; toasts for any other cell name its scope.
  const screenCell = useRef("");
  const pendingOperations = useRef(new Set<string>());
  const [route, setRoute] = useState(readRoute);
  const [settings, setSetting] = useSettings();
  const [menuOpen, setMenuOpen] = useState(false);
  // The open connector's display title, reported by the Connectors page once its catalog has loaded.
  const [connectorTitle, setConnectorTitle] = useState<{ name: string; title: string }>();
  // How many entities the shown catalog list has, for the page heading.
  // The Realm filter of the shown Spaces, Stacks or Cells list, for the page heading's New button.
  const [realmFilter, setRealmFilter] = useState("");
  const sidebar = useSidebarLayout();
  // The sidebar and the grid filter and group independently (#1686).
  const sidebarFilter = useCellFilter(sidebarGroupingKey, settings.defaultGroupBy, settings.showSidebarSearch);
  const gridFilter = useCellFilter(gridGroupingKey, settings.defaultGroupBy, settings.showGridSearch);
  const menuToggle = useRef<HTMLButtonElement>(null);
  const sidebarClose = useRef<HTMLButtonElement>(null);
  const restoreMenuFocus = useRef(false);
  // Closing the drawer from its scrim, close button or Escape returns focus to the menu toggle once
  // main is no longer inert; choosing a link closes it and leaves focus to the new page.
  const closeMenu = () => { restoreMenuFocus.current = true; setMenuOpen(false); };
  useEffect(() => {
    return onRouteChange(() => { setRoute(readRoute()); setMenuOpen(false); });
  }, []);
  useEffect(() => {
    if (!menuOpen) {
      if (restoreMenuFocus.current) menuToggle.current?.focus();
      restoreMenuFocus.current = false;
      return;
    }
    sidebarClose.current?.focus();
    const keydown = (event: KeyboardEvent) => { if (event.key === "Escape") closeMenu(); };
    window.addEventListener("keydown", keydown);
    return () => window.removeEventListener("keydown", keydown);
  }, [menuOpen]);
  const connection = useResource<{ endpoint: string; version: string; daemonVersion?: string }>("/connection", revision);
  const inventory = useInventory(revision, settings.refreshSeconds * 1000);
  // The newest health report feeds the Overview's Health card and the Manage dot (#1635).
  const [reportReads, setReportReads] = useState(0);
  const reports = useResource<Summary[]>("/health/reports", revision + reportReads);
  const [seenId, setSeenId] = useState(storedHealthSeen);
  const latestReport = useRef<string | undefined>(undefined);
  latestReport.current = reports.data?.[0]?.id;
  // The Health tab reads its own list; a report it shows that this list has not seen yet re-reads it.
  const markReportSeen = useCallback((id: string) => {
    setSeenId(id);
    if (latestReport.current !== id) setReportReads(value => value + 1);
  }, []);
  const terminals = useTerminalSessions(inventory);
  const major = useMajordomo(inventory, revision);
  const onboarding = useOnboarding(revision, inventory, major.configs.data, major.cells.length);
  // The login the user started from Get started and is watching (login-return.ts).
  const loginRecord = useLoginRecord();
  const routeCell = (route.view === "workspace" || route.view === "resource" && !route.document) && route.scope.length === 4 ? route.scope : null;
  const onLoginScreen = !!loginRecord && !!routeCell && cellId(routeCell) === cellId(loginRecord.scope);
  // First run: while the host is not initialized, the Workbench shows without the sidebar and majordomo, so
  // the Get started card is the only thing to do. A harness login does not take part (#1924), so the login
  // screen, reached only on an initialized host, keeps the usual shell.
  const firstRunShell = onboarding.firstRun && route.view === "workbench";
  const viewport = useViewportWidth();
  const mobile = viewport <= mobileMaxWidth;
  // The sidebar's rendered width: the resizable column, the icon rail, or nothing when it is a drawer.
  const sidebarWidth = mobile || firstRunShell ? 0 : sidebar.collapsed ? railWidth : sidebar.width;
  const dock = useMajordomoDock(viewport, sidebarWidth);
  const dockOpen = dock.open && !firstRunShell;
  // The toast stack is a sibling of the shell, so the rendered dock width is published on the root.
  const dockWidth = firstRunShell ? 0 : dock.effectiveWidth;
  useLayoutEffect(() => { document.documentElement.style.setProperty("--majordomo-width", `${dockWidth}px`); }, [dockWidth]);
  // A login started from Get started returns to the Workbench when its cell ends, with Get started shown.
  const showGetStarted = settings.showGetStarted;
  const loginEnded = useCallback(({ kind, record }: LoginEnd) => {
    // Back on the Workbench the Get started card shows, with its next step focused.
    const home = record.returnTo === homeLink();
    finishLogin(home);
    if (home && !showGetStarted) setSetting("showGetStarted", true);
    onboarding.relogin();
    refresh();
    navigate(record.returnTo);
    notify(kind === "logged-in"
      ? { key: "login-return", tone: "success", message: `Logged in to ${record.title}.` }
      : { key: "login-return", tone: "warning", message: `The ${record.title} login ended without credentials. Log in again to retry.` });
  }, [showGetStarted, setSetting, onboarding.relogin, refresh, notify]);
  useLoginSession(loginRecord, onLoginScreen, inventory.upsertCell, loginEnded);
  // A login that failed to start is forgotten once its screen is left.
  useEffect(() => { if (loginRecord?.error && !onLoginScreen) finishLogin(); }, [loginRecord?.error, onLoginScreen]);
  // The side panel's cells (#1777). A cell in the panel opens in the main view too, over its own session.
  const panelCells = major.panel.map(row => cellId(row.scope));
  // Show in side panel (#2005): a cell not in the panel joins it as the active tab and the panel opens; a cell
  // in it is removed, which closes the panel's session only, as the panel's own Remove does.
  const togglePanel = useCallback((scope: string[]) => {
    const id = cellId(scope);
    if (panelCells.includes(id)) { terminals.detachView(scope, "panel"); major.remove(id); return; }
    major.add(id);
    dock.setOpen(true);
  }, [panelCells.join("\n"), terminals.detachView, major.remove, major.add, dock.setOpen]);
  // Ask majordomo (#2004): while a majordomo cell exists the panel opens on it and pastes there; with none, the
  // Majordomo page opens with the question waiting, to be pasted into the cell Enable creates.
  const hasMajordomo = major.cells.length > 0;
  const askMajordomo = useCallback((question: string) => {
    if (hasMajordomo) { dock.ask(question); return; }
    dock.wait(question);
    navigate(majordomoLink());
  }, [hasMajordomo, dock.ask, dock.wait]);
  // quiet records the row's state and leaves the toast to a batch's one summary (#1745).
  function recordOperation(scope: string[], operation: LifecycleFeedback, quiet = false) {
    const key = JSON.stringify(scope);
    setOperations(old => ({ ...old, [key]: operation }));
    if (quiet) return;
    // Delete and Purge navigate away from the cell, so their results always name it.
    const named = screenCell.current !== key || operation.action === "delete" || operation.action === "purge";
    notify({ key: `lifecycle:${key}`, tone: operation.phase, title: named ? scope.join(" / ") : undefined, message: operation.message });
  }
  // A confirmed removal closes the cell's terminals. Only the removed cell's own screen navigates home;
  // a removal started from the Cells table keeps the table, where the row drops on the next inventory read.
  function leaveRemovedCell(scope: string[]) {
    terminals.removeCell(scope);
    if (screenCell.current === JSON.stringify(scope)) navigate(homeLink());
  }
  // Resolves to the action's final feedback, undefined when another action on the cell is still running.
  async function runCellLifecycle(scope: string[], action: LifecycleAction, state?: string, options?: PurgeOptions, quiet = false): Promise<LifecycleFeedback | undefined> {
    const key = JSON.stringify(scope);
    if (pendingOperations.current.has(key)) return undefined;
    let last: LifecycleFeedback | undefined;
    const record = (operation: LifecycleFeedback) => { last = operation; recordOperation(scope, operation, quiet); };
    pendingOperations.current.add(key);
    terminals.holdCell(scope);
    const pendingMessage = action === "restart"
      ? state === "Ready" ? "Restarting cell: stopping, then starting…" : "Restarting cell: starting or recovering…"
      : action === "kill" ? "Killing cell containers…"
        : action === "delete" ? "Deleting cell resources…"
          : action === "purge" ? "Purging cell resources…"
            : `${action === "start" ? "Starting" : "Stopping"} cell…`;
    record({ action, phase: "pending", message: pendingMessage });
    try {
      const response = await apiFetch(`${apiPath(scope)}/${action}`, {
        method: "POST",
        // The server refuses a lifecycle POST without a JSON content type, so a cross-site page cannot send one.
        headers: { Accept: "application/json", "Content-Type": "application/json" },
        ...(action === "purge" ? { body: JSON.stringify(requestedPurgeOptions(options?.force, options?.cascade)) } : {}),
      });
      let body: LifecycleResponse = {};
      try { body = await response.json(); } catch { /* Use the HTTP status below. */ }
      if (!response.ok) {
        const failure = body.error ?? { code: "unavailable", message: `HTTP ${response.status}` };
        const phase = failure.phase;
        if (action === "restart" && (phase === "stopping" || phase === "starting")) {
          terminals.interruptCell(scope, phase === "stopping"
            ? "Restart failed during stopping. The previous terminal connection may have ended."
            : failure.stoppedFirst
              ? "The cell stopped, but restart failed during starting. Reconnect when the cell is Ready to attach to its current process."
              : "Restart failed during starting. Reconnect when the cell is Ready to attach to its current process.");
        } else if (action === "start") {
          terminals.interruptCell(scope, "Cell start failed. Reconnect when the cell is Ready to attach to its current process.");
        }

        let presence: boolean | null = null;
        if (action === "delete" || action === "purge") {
          presence = await readCellPresence(scope);
          if (presence === false) {
            leaveRemovedCell(scope);
          } else if (failure.code === "unavailable") {
            terminals.interruptCell(scope, "The destructive action did not return a result. This cell's terminal may have been affected; refresh before reconnecting.");
          }
        } else if (action === "kill" && failure.code === "unavailable") {
          terminals.interruptCell(scope, "The kill result was not received. This cell's terminal may have ended; refresh before reconnecting.");
        }

        const reason = failure.code === "permission_denied" ? "Permission denied"
          : failure.code === "unavailable" ? "Daemon unavailable"
          : failure.code === "invalid_state" ? "Invalid cell state"
          : failure.code === "operation_in_progress" ? "Another operation is in progress"
          : failure.code === "not_found" ? "Cell no longer exists"
          : failure.code === "invalid_request" ? "Invalid lifecycle request"
          : "Request failed";
        const title = action === "restart" && phase === "stopping" ? "Restart failed while stopping"
          : action === "restart" && phase === "starting" ? "Restart failed while starting"
          : action === "restart" && phase === "validation" ? "Restart is unavailable"
          : `${action[0].toUpperCase()}${action.slice(1)} failed`;
        const reconcile = action === "delete" || action === "purge"
          ? presence === false ? " A fresh daemon read confirms the cell is gone; its terminal tabs were closed."
            : presence === true ? " A fresh daemon read confirms the cell still exists; it remains listed in the sidebar."
              : " The final state is unknown; the cell and terminal tabs were retained. Refresh before retrying."
          : "";
        record({ action, phase: "error", message: `${title}. ${reason}: ${failure.message ?? "The daemon rejected the request."}${reconcile}` });
        return last;
      }

      // With Auto-attach terminals on (#1745) a restarted cell's terminal attaches to the new process by
      // itself, and a stopped one's when Start drops the interrupted session below.
      if (action === "stop" || action === "restart") {
        terminals.interruptCell(scope, action === "stop"
          ? settings.autoAttach ? "Cell stopped. The previous terminal session ended. Start the cell here to attach again." : "Cell stopped. The previous terminal session ended. Reconnect after the cell starts."
          : settings.autoAttach ? "Cell restarted. The previous terminal session ended; attaching to the new process…" : "Cell restarted. The previous terminal session ended; reconnect to attach to the new process.",
        action === "restart" && settings.autoAttach);
      }
      if (action === "kill") {
        if (body.killed) {
          terminals.interruptCell(scope, "Cell killed. The cell remains; its terminal session ended and can be reconnected when appropriate.");
          record({ action, phase: "success", message: "Cell killed. Its containers were terminated; the cell definition remains and its terminal session ended." });
        } else {
          record({ action, phase: "error", message: "The daemon did not confirm a kill. The terminal connection was left intact; refresh the cell state." });
        }
        return last;
      }
      if (action === "delete") {
        const presence = body.metadataDeleted ? false : await readCellPresence(scope);
        if (cellRemovalConfirmed(body.metadataDeleted, presence)) leaveRemovedCell(scope);
        const complete = deleteOperationComplete(body);
        const outcome = body.metadataDeleted
          ? "kukeond reports that cell metadata was deleted."
          : presence === false ? "A fresh daemon read confirms the cell is gone."
          : presence === true ? "The cell still exists and remains listed in the sidebar."
            : "The final state could not be confirmed; the cell and terminal tabs were retained.";
        const effects = `Containers deleted: ${body.containersDeleted === true ? "yes" : "not reported"}; cgroup deleted: ${body.cgroupDeleted === true ? "yes" : "not reported"}; metadata deleted: ${body.metadataDeleted === true ? "yes" : "not confirmed"}.`;
        if (!complete && presence !== false) {
          terminals.interruptCell(scope, "Delete was incomplete. The cell may still exist, but its runtime resources may have changed.");
        }
        record({ action, phase: complete ? "success" : "error", message: complete ? `Cell deleted. ${effects}` : `Delete incomplete. ${effects} ${outcome}` });
        return last;
      }
      if (action === "purge") {
        const presence = body.metadataDeleted ? false : await readCellPresence(scope);
        if (cellRemovalConfirmed(body.metadataDeleted, presence)) leaveRemovedCell(scope);
        const complete = purgeOperationComplete(body);
        const outcome = body.metadataDeleted
          ? "kukeond reports that cell metadata was deleted."
          : presence === false ? "A fresh daemon read confirms the cell is gone."
          : presence === true ? "The cell still exists and remains listed in the sidebar."
            : "The final state could not be confirmed; the cell and terminal tabs were retained.";
        const effects = `Containers deleted: ${body.containersDeleted === true ? "yes" : "not reported"}; cgroup deleted: ${body.cgroupDeleted === true ? "yes" : "not reported"}; metadata deleted: ${body.metadataDeleted === true ? "yes" : "not confirmed"}; comprehensive purge: ${body.purgeSucceeded === true ? "complete" : "incomplete"}.`;
        const details = body.purgeSucceeded
          ? ` Deleted: ${body.deleted?.join(", ") || "none reported"}. Purged: ${body.purged?.join(", ") || "none reported"}.`
          : ` Daemon-reported cleanup targets (individual completion unconfirmed): ${body.deleted?.join(", ") || "none reported"}. Purge detail: ${body.purged?.join(", ") || "none reported"}.`;
        if (!complete && presence !== false) {
          terminals.interruptCell(scope, "Purge was incomplete. The cell may still exist, but its runtime resources may have changed.");
        }
        record({ action, phase: complete ? "success" : "error", message: complete ? `Cell purged. ${effects}${details}` : `Purge incomplete. ${effects}${details} ${outcome}` });
        return last;
      }
      // The interrupted sessions belong to the stopped process; dropping them lets the terminal reattach on Ready.
      if (action === "start") terminals.dropInterrupted(scope);
      const message = action === "start" ? "Cell started."
        : action === "stop" ? "Cell stopped. The previous terminal session ended."
        : settings.autoAttach ? "Cell restarted. The previous terminal session ended; the terminal attaches to the new process." : "Cell restarted. The previous terminal session ended; reconnect to attach to the new process.";
      record({ action, phase: "success", message });
    } catch (error) {
      if (action === "stop" || action === "restart") {
        terminals.interruptCell(scope, "The lifecycle request lost its connection. The terminal session may have ended; refresh the cell before reconnecting.");
      }
      const message = error instanceof Error ? error.message : "The request could not reach the web server.";
      let outcome = "";
      if (action === "kill") {
        terminals.interruptCell(scope, "The kill result was not received. This cell's terminal may have ended; refresh before reconnecting.");
        outcome = " The cell state is being refreshed; the kill result remains unknown.";
      } else if (action === "delete" || action === "purge") {
        const presence = await readCellPresence(scope);
        if (presence === false) {
          leaveRemovedCell(scope);
          outcome = " A fresh daemon read confirms the cell is gone; its terminal tabs were closed.";
        } else if (presence === true) {
          terminals.interruptCell(scope, "The destructive action response was lost. The cell still exists, but its runtime may have changed; refresh before reconnecting.");
          outcome = " A fresh daemon read confirms the cell still exists; the operation's runtime effects are unknown.";
        } else {
          terminals.interruptCell(scope, "The destructive action response was lost. This cell's terminal may have been affected; refresh before reconnecting.");
          outcome = " The final state is unknown; the cell remains visible until a daemon refresh confirms removal.";
        }
      }
      record({ action, phase: "error", message: `${action[0].toUpperCase()}${action.slice(1)} outcome unknown. Daemon unavailable: ${message}.${outcome}` });
    } finally {
      terminals.releaseCell(scope);
      pendingOperations.current.delete(key);
      setRevision(value => value + 1);
    }
    return last;
  }
  // Delete or purge a realm, space or stack (#1495). Rows, their descendants and sidebar cells drop only
  // when the follow-up inventory read omits them; terminals close once a fresh read confirms removal.
  async function runParentAction(scope: string[], action: ParentAction, options: PurgeOptions, quiet = false): Promise<LifecycleFeedback | undefined> {
    const key = JSON.stringify(scope);
    if (pendingOperations.current.has(key)) return undefined;
    let last: LifecycleFeedback | undefined;
    const record = (operation: LifecycleFeedback) => { last = operation; recordOperation(scope, operation, quiet); };
    pendingOperations.current.add(key);
    const kind = kinds[scope.length - 1];
    const verb = action === "delete" ? "Delete" : "Purge";
    const cells = cellsWithin(inventory.data?.rows ?? [], scope);
    record({ action, phase: "pending", message: `${action === "delete" ? "Deleting" : "Purging"} ${kind}…` });
    const confirmRemoval = async () => {
      const presence = await readCellPresence(scope);
      if (presence === false) {
        for (const cell of cells) terminals.removeCell(cell);
        const next = pageAfterRemoval(readRoute(), scope);
        if (next) navigate(next === "list" ? listLink(scope.length - 1) : homeLink());
      }
      const text = presence === false ? ` A fresh daemon read confirms the ${kind} is gone.`
        : presence === true ? ` A fresh daemon read confirms the ${kind} still exists.`
          : " The final state could not be confirmed; refresh before retrying.";
      return { removed: presence === false, text };
    };
    try {
      const response = await apiFetch(`${apiPath(scope)}/${action}`, {
        method: "POST",
        headers: { Accept: "application/json", "Content-Type": "application/json" },
        body: JSON.stringify(requestedPurgeOptions(options.force, options.cascade)),
      });
      let body: ParentActionResponse = {};
      try { body = await response.json(); } catch { /* Use the HTTP status below. */ }
      if (!response.ok) {
        const failure = body.error ?? { code: "unavailable", message: `HTTP ${response.status}` };
        const message = failure.message ?? "The daemon rejected the request.";
        if (failure.code === "has_dependencies") {
          record({ action, phase: "error", message: `${verb} refused. ${message} Enable cascade to ${action} its children first.` });
          return last;
        }
        const reason = failure.code === "permission_denied" ? "Permission denied"
          : failure.code === "unavailable" ? "Daemon unavailable"
          : failure.code === "operation_in_progress" ? "Another operation is in progress"
          : failure.code === "not_found" ? `The ${kind} no longer exists`
          : failure.code === "invalid_request" ? "Invalid request"
          : "Request failed";
        const outcome = failure.code === "unavailable" || failure.code === "not_found" ? (await confirmRemoval()).text : "";
        record({ action, phase: "error", message: `${verb} failed. ${reason}: ${message}${outcome}` });
        return last;
      }
      const { removed, text: outcome } = await confirmRemoval();
      const complete = removed && body.purgeSucceeded !== false && body.metadataDeleted !== false;
      const effects = [
        body.deleted?.length ? `Deleted: ${body.deleted.join(", ")}.` : "",
        body.purged?.length ? `Purged: ${body.purged.join(", ")}.` : "",
        body.purgeSucceeded === false ? "Comprehensive purge: incomplete." : "",
        `Options passed: --force ${body.force ? "enabled" : "disabled"}, --cascade ${body.cascade ? "enabled" : "disabled"}.`,
      ].filter(Boolean).join(" ");
      record({ action, phase: complete ? "success" : "error", message: complete ? `${kind[0].toUpperCase()}${kind.slice(1)} ${action}d. ${effects}${outcome}` : `${verb} incomplete. ${effects}${outcome}` });
    } catch (error) {
      const message = error instanceof Error ? error.message : "The request could not reach the web server.";
      record({ action, phase: "error", message: `${verb} outcome unknown. Daemon unavailable: ${message}.${(await confirmRemoval()).text}` });
    } finally {
      pendingOperations.current.delete(key);
      setRevision(value => value + 1);
    }
    return last;
  }
  // After creation (#1603) the UI lands on cellTerminal only when the cell is started with a terminal attached
  // and has a workload to attach to; otherwise on cellRead, which never opens a terminal session.
  // A person who left the form (shown is false) stays where they are, and no terminal attaches.
  async function handleCellCreated(cell: Doc, options: CreatedOptions) {
    const start = options.start;
    const spec = cell.spec as { realmId?: unknown; spaceId?: unknown; stackId?: unknown; containers?: { id?: unknown; attachable?: unknown; root?: unknown }[]; tty?: { default?: unknown } } | undefined;
    if (typeof spec?.realmId !== "string" || typeof spec.spaceId !== "string" || typeof spec.stackId !== "string") {
      notify({ key: "create", tone: "error", message: "The daemon created a Cell but returned an incomplete scope. Refresh the inventory to locate it." });
      setRevision(value => value + 1);
      return;
    }
    const scope = [spec.realmId, spec.spaceId, spec.stackId, cell.metadata.name];
    const attachable = spec.containers?.filter(container => container.attachable === true && container.root !== true) ?? [];
    const preferred = typeof spec.tty?.default === "string" ? attachable.find(container => container.id === spec.tty?.default) : undefined;
    const selected = preferred ?? attachable[0];
    if (typeof selected?.id === "string") terminals.select(scope, selected.id);
    inventory.upsertCell(cell);
    setRevision(value => value + 1);
    const openTerminal = options.shown && options.start && options.attach && typeof selected?.id === "string";
    if (options.shown) navigate(openTerminal ? workspaceLink(scope) : resourceLink(scope));
    const key = `create:${JSON.stringify(scope)}`;
    const link = { href: resourceLink(scope), label: "View cell details" };
    notify({ key, tone: start ? "pending" : "success", message: start ? `Cell ${scope.join(" / ")} created. Starting it…` : `Cell ${scope.join(" / ")} created and left stopped.`, link });
    // A cell created with a risk the daemon accepted (#1791), such as a login identity another role uses, says so
    // in a notice of its own that stays until dismissed.
    if (options.warnings?.length) notify({ key: `${key}:warning`, tone: "warning", title: `Cell ${scope.join(" / ")} was created with a warning`, message: options.warnings.join(" "), link });
    if (!start) return;
    try {
      // A Shell's cell is started by the server already (#1917).
      if (!options.started) {
        const response = await apiFetch(`${apiPath(scope)}/start`, { method: "POST", headers: { Accept: "application/json", "Content-Type": "application/json" } });
        let body: { error?: { message?: string } } = {};
        try { body = await response.json(); } catch { /* Use the HTTP status below. */ }
        if (!response.ok) throw new Error(body.error?.message ?? `HTTP ${response.status}`);
      }
      // The cell screen attaches by itself only with Auto-attach terminals on (#1745); Attach a terminal
      // asked for one, so it attaches here otherwise.
      if (openTerminal && !settings.autoAttach) terminals.attach(scope, selected.id as string);
      notify({ key, tone: "success", message: `Cell ${scope.join(" / ")} started.${!selected ? " No attachable workload was defined." : openTerminal ? " The terminal will attach to its selected workload when ready." : ""}`, link });
    } catch (error) {
      notify({ key, tone: "error", message: `Cell ${scope.join(" / ")} was created stopped, but start failed: ${error instanceof Error ? error.message : "The daemon request failed."}`, link });
    } finally { setRevision(value => value + 1); }
  }
  // A new agent (#1692) is stored and started by the server; the page then opens its cell's terminal,
  // unless the person left the form.
  function handleAgentCreated(agent: CreatedAgent, shown: boolean) {
    const { cell, config } = agent;
    const scope = [cell.realm, cell.space ?? "", cell.stack ?? "", cell.name];
    setRevision(value => value + 1);
    const named = config.annotations?.["kukeon.io/display-name"];
    notify({ key: `agent:${JSON.stringify(scope)}`, tone: "success", message: `Agent ${named ? `${named} ` : ""}created: cell ${scope.join(" / ")} started.`, link: { href: resourceLink(scope), label: "View cell details" } });
    if (shown) navigate(workspaceLink(scope));
  }
  // Workbench (terminals) or Manage (resources), derived from the route and never stored (#1635).
  // An extension route (#1754) shows beside the sidebar its route names: Manage unless Settings.
  const extensions = useExtensions();
  const extensionMenuItems = useExtensionMenuItems();
  const extensionView = route.view === "extension";
  const extensionRoute = extensionView ? findExtensionRoute(extensions, route.extension, route.extensionPath) : undefined;
  const view = extensionView ? extensionRoute?.route.section === "settings" ? "settings" : "manage" : viewOf(route);
  const isWorkspace = route.view === "workspace";
  const cellScreenScope = (isWorkspace || route.view === "resource" && !route.document) && route.scope.length === 4 ? route.scope : null;
  // cellRead flows as an ordinary scrolling page; only cellTerminal pins the shell to the viewport.
  const cellView: CellView = isWorkspace ? "terminal" : "read";
  const cellTerminalActive = !!cellScreenScope && cellView === "terminal";
  screenCell.current = cellScreenScope ? JSON.stringify(cellScreenScope) : "";
  // Unread terminal output (#1696). A cell is being read while the tab is visible and its attached
  // session is shown in the main cell screen, or is the active tab of the open side panel (#1777); the
  // polled cells are the ones the Workbench sidebar lists.
  const tabVisible = useTabVisible();
  const openCell = cellTerminalActive && tabVisible && cellScreenScope ? cellId(cellScreenScope) : "";
  const shownContainer = openCell ? terminals.selection[openCell] : undefined;
  const shownSession = openCell
    ? terminals.sessions.find(session => session.view === "main" && cellId(session.scope) === openCell && (!shownContainer || session.container === shownContainer))
    : undefined;
  const panelCell = dockOpen && tabVisible && major.active ? cellId(major.active.scope) : "";
  const panelContainer = panelCell ? terminals.selection[panelCell] : undefined;
  const panelSessions = panelCell ? terminals.sessions.filter(session => session.view === "panel" && cellId(session.scope) === panelCell) : [];
  const panelSession = panelSessions.find(session => session.container === panelContainer) ?? panelSessions[0];
  const readingCells = [shownSession?.state === "attached" ? openCell : null, panelSession?.state === "attached" ? panelCell : null];
  const allCells = inventory.data?.rows[3];
  const unreadScopes = useMemo(() => activeCells(allCells ?? [], cellScreenScope ?? undefined).map(row => row.scope), [allCells, cellScreenScope?.join("\n")]);
  const inventoryKeys = useMemo(() => inventory.data && !inventory.error && !inventory.data.failures.length ? (allCells ?? []).map(row => cellId(row.scope)) : null, [inventory.data, inventory.error, allCells]);
  const unread = useUnread(unreadScopes, readingCells, view === "workbench", inventoryKeys, settings.unreadPollSeconds * 1000, settings.unreadQuietSeconds * 1000);
  const depth = titles.findIndex(title => title.toLowerCase() === route.view);
  const newScopeDepth = newScopeViews.indexOf(route.view);
  const catalog = Object.keys(catalogTitles).includes(route.view);
  const images = route.view === "images";
  const daemonView = route.view === "daemon" || route.view === "daemon-logs" || route.view === "daemon-connectors";
  // The connector catalog is the Daemon page's Connectors tab (#1790); identities have their own page.
  const connectorsView = route.view === "daemon-connectors";
  const identitiesView = route.view === "identities";
  const teamsView = route.view === "teams";
  const sourcesView = route.view === "sources";
  // A team's Edit team and Export screens title the screen; the team is the context.
  const teamAction = teamsView && route.scope[0] && route.action ? route.action === "edit" ? "Edit team" : "Export" : undefined;
  // So does a Source's edit form; the Source is the context.
  const sourceAction = sourcesView && route.scope[0] && route.action === "edit" ? "Edit source" : undefined;
  // A connector page is headed by its title, with the slug as secondary text; until the catalog loads, or
  // for an unknown connector, the slug stands in.
  const connectorHeading = connectorsView && route.scope[0] ? connectorTitle?.name === route.scope[0] ? connectorTitle.title : route.scope[0] : undefined;
  // The identity pages of a connector: #/identities/<name>/new-identity, …/new-login and …/rotate-identity.
  const identityConnector = identitiesView ? route.scope[0] ?? route.connector : undefined;
  const identityConnectorTitle = identityConnector ? connectorTitle?.name === identityConnector ? connectorTitle.title : identityConnector : undefined;
  // The page of one identity (#1805), …/identity and …/login, is headed by the identity's name.
  // The New identity wizard (#1812), #/identities/new, and the historical …/new-identity and …/new-login it replaces.
  const identityWizard = identitiesView && (route.section === "new" || route.action === "new-identity" || route.action === "new-login");
  const identityAction = identityWizard ? "New identity" : identitiesView && route.scope[0] && route.action ? route.action === "identity" || route.action === "login" ? route.identity?.at(-1) ?? "Identity" : route.action === "rotate-identity" ? "Rotate identity" : "New identity" : undefined;
  const heading = extensionView ? extensionRoute?.route.title ?? "Page not found" : route.view === "settings" ? "Settings" : identitiesView ? identityAction ?? "Identities" : connectorsView ? connectorHeading ?? "Daemon" : teamsView ? teamAction ?? route.scope[0] ?? "Teams" : route.view === "majordomo" ? "Majordomo" : route.view === "new-team" ? "New team" : route.view === "new-source" ? "New source" : sourcesView ? sourceAction ?? route.scope[0] ?? "Sources" : route.view === "health" || route.view === "daemon" || route.view === "daemon-logs" ? "Daemon" : isWorkspace ? route.scope.at(-1) ?? "Cell" : route.view === "new" ? "New" : route.view === "new-cell" ? "New cell" : route.view === "new-blueprint" ? "New blueprint" : route.view === "new-config" ? "New config" : route.view === "new-volume" ? "New volume" : route.view === "new-secret" ? "New secret" : newScopeDepth >= 0 ? `New ${kinds[newScopeDepth]}` : images ? route.scope[1] ?? "Images" : catalog ? route.scope.at(-1) ?? catalogTitles[route.view] : route.view === "resource" ? route.scope.at(-1) : depth >= 0 ? titles[depth] : route.view === "workbench" ? "Workbench" : "Overview";
  // Only a scope path or realm qualifies the title; generic subtitles were dropped.
  const headingContext = teamAction || sourceAction ? route.scope[0] : identitiesView ? identityAction ? identityConnectorTitle ?? "" : identityConnectorTitle ?? "" : connectorsView ? connectorHeading && connectorHeading !== route.scope[0] ? route.scope[0] : "" : isWorkspace ? route.scope.join(" / ") : images ? route.scope[1] ? route.scope[0] : "" : route.view === "resource" || (catalog && route.scope.length > 0) ? route.scope.join(" / ") : "";
  const daemonStatus = inventory.daemon.error?.code === "permission_denied" ? "Permission denied" : inventory.daemon.error ? "Unavailable" : inventory.daemon.loading ? "Checking…" : "Connected";
  const daemonTone = inventory.daemon.error ? "failed" : inventory.daemon.loading ? "checking" : "";
  const versions = versionInfo(connection.data?.version, connection.data?.daemonVersion);
  // A daemon the inventory cannot reach is one notice on the Workbench (#1951), with the cause and Try
  // again; the sidebar footer only names the state, and other pages keep the toolbar's indicator.
  const daemonFailure = route.view === "workbench" ? inventory.daemon.error : undefined;
  // Why the Manage side of the switch shows a dot; empty means no dot.
  const attention = manageAttention({ daemonError: inventory.daemon.error, versionMismatch: versions.mismatch, reports: reports.data, seenId });
  // The breadcrumb root names the view: Workbench pages start at the grid, Manage pages at the Overview.
  const crumbRoot = view === "workbench" ? <a href={homeLink()}>Workbench</a> : <a href={overviewLink()}>Overview</a>;
  const shellStyle = { "--sidebar-width": `${sidebar.width}px` } as CSSProperties;
  const pageTitle = heading ? `${heading} · kukeon` : "kukeon";
  useEffect(() => { document.title = pageTitle; }, [pageTitle]);
  // A route change moves focus to the new page's h1 so keyboard and screen-reader users start at the
  // new content. Not on first load, not when only ?document=1 toggles, and not while a form control
  // drives the route (the Images realm select). The terminal view focuses its terminal itself.
  const routeKey = JSON.stringify({ ...route, document: undefined });
  const shownRoute = useRef(routeKey);
  useEffect(() => {
    if (shownRoute.current === routeKey) return;
    shownRoute.current = routeKey;
    if (isWorkspace || document.activeElement?.matches("input, select, textarea")) return;
    document.querySelector<HTMLElement>("main .page-heading h1")?.focus();
  }, [routeKey, isWorkspace]);
  return <AskProvider value={askMajordomo}><HeadingSlotsProvider><div className={`app-shell${cellScreenScope ? " cell-screen" : ""}${cellTerminalActive ? " cell-screen-active" : ""}${firstRunShell ? " first-run" : sidebar.collapsed ? " sidebar-collapsed" : ""}${dockOpen ? " majordomo-open" : ""}${dockOpen && dock.overlay ? " majordomo-overlay" : ""}`} style={shellStyle}>
    <a className="skip-link" href="#main-content" onClick={event => { event.preventDefault(); document.getElementById("main-content")?.focus(); }}>Skip to content</a>
    {!firstRunShell && <><aside className={`sidebar ${menuOpen ? "is-open" : ""}`} id="cell-sidebar" aria-label={view === "workbench" ? "Cell sidebar" : "Manage sidebar"}>
      <button ref={sidebarClose} className="sidebar-close" aria-label="Close sidebar" onClick={closeMenu}>×</button>
      <div className="sidebar-panel">
        <div className="sidebar-header">
          <a className="brand" href={homeLink()}><BrandMark /><span className="brand-title">kukeon</span></a>
          <SidebarToggle collapsed={false} onToggle={() => sidebar.setCollapsed(true)} />
        </div>
        {view === "workbench" ? <CellSidebar inventory={inventory} selectedScope={cellScreenScope ?? []} terminalStates={terminals.cellStates} filter={sidebarFilter} listStyle={settings.cellListStyle} showSearch={settings.showSidebarSearch} showGroupBy={settings.showSidebarGroupBy} showScope={settings.showCellScope} showTerminalStatus={settings.showTerminalStatus} unread={unread} showUnreadBytes={settings.showUnreadBytes} showStopped={settings.showStoppedCells} groupByTeam={settings.groupAgentsByTeam} /> : view === "settings" ? <div className="manage-nav-stack"><ManageNav route={route} /><SettingsNav route={route} onNavigate={() => setMenuOpen(false)} /></div> : <ManageNav route={route} />}
        <ConnectionFooter status={daemonStatus} tone={daemonTone} endpoint={connection.data?.endpoint} info={versions} loaded={!!connection.data} />
      </div>
      {sidebar.collapsed && <SidebarRail view={view} listStyle={settings.cellListStyle} unread={unread} showUnreadBytes={settings.showUnreadBytes} showStopped={settings.showStoppedCells} inventory={inventory} selectedScope={cellScreenScope ?? []} connection={{ status: daemonStatus, tone: daemonTone, info: versions }} onExpand={() => sidebar.setCollapsed(false)} />}
      {!sidebar.collapsed && <SidebarResizer width={sidebar.width} onResize={sidebar.setWidth} />}
    </aside>
    <div className="sidebar-scrim" aria-hidden="true" hidden={!menuOpen} onClick={closeMenu} /></>}
    {/* While the phone drawer is open, the page behind it leaves the Tab order and the accessibility tree. */}
    <main className="workspace" id="main-content" tabIndex={-1} inert={menuOpen && mobile}>
      <header className="toolbar">
        {!firstRunShell && <button ref={menuToggle} className="menu-toggle" aria-label="Toggle sidebar" aria-expanded={menuOpen} aria-controls="cell-sidebar" onClick={() => setMenuOpen(!menuOpen)}>☰</button>}
        <TopBarStart />
        <span className="toolbar-connectivity" role="status" aria-label={`Daemon: ${daemonStatus}`} title={`Daemon: ${daemonStatus}`}><span className={`dot ${daemonTone}`} aria-hidden="true" /></span>
        <InventoryIndicator inventory={inventory} />
        <SystemNotices inventory={inventory} />
        <nav className="view-switch" aria-label="View">
          <a href={homeLink()} aria-current={view === "workbench" ? "true" : undefined}><Icon name="terminal" /><span className="view-switch-label">Workbench</span></a>
          <a href={overviewLink()} aria-current={view === "manage" ? "true" : undefined} aria-label={attention.length ? `Manage: ${attention.join("; ")}` : undefined} title={attention.length ? attention.join("; ") : undefined}><Icon name="manage" /><span className="view-switch-label">Manage</span>{attention.length > 0 && <span className="view-switch-dot" aria-hidden="true" />}</a>
        </nav>
        <nav className="breadcrumbs" aria-label="Resource scope">{route.view === "settings" ? <><a href={settingsLink()}>Settings</a><span>Profile</span></> : extensionView && view === "settings" ? <><a href={settingsLink()}>Settings</a><span>{heading}</span></> : route.view === "resource" && route.scope.length === 5 ? <>{crumbRoot}<span>Container</span></> : isWorkspace || route.view === "resource" ? <>{crumbRoot}{route.scope.map((name, i) => <a key={i} aria-label={`${kinds[i]}: ${name}`} href={resourceLink(route.scope.slice(0, i + 1))}>{name}</a>)}</> : <>{crumbRoot}{identitiesView ? identityWizard ? <><a href={identitiesLink()}>Identities</a><span>New identity</span></> : identityAction ? <><a href={identitiesLink()}>Identities</a><a href={identitiesLink(route.scope[0])}>{identityConnectorTitle}</a><span>{identityAction}</span></> : route.section === "assignments" || route.section === "defaults" ? <><a href={identitiesLink()}>Identities</a><span>{route.section === "assignments" ? "Assignments" : "Defaults"}</span></> : route.connector ? <><a href={identitiesLink()}>Identities</a><span>{identityConnectorTitle}</span></> : <span>Identities</span> : connectorsView ? <><a href={daemonLink()}>Daemon</a>{route.scope[0] ? <><a href={connectorCatalogLink()}>Connectors</a><span>{route.scope[0]}</span></> : <span>Connectors</span>}</> : teamsView ? route.scope[0] ? <><a href={teamsLink()}>Teams</a>{teamAction ? <><a href={teamsLink(route.scope[0])}>{route.scope[0]}</a><span>{teamAction}</span></> : <span>{route.scope[0]}</span>}</> : <span>Teams</span> : route.view === "new-team" ? <><a href={teamsLink()}>Teams</a><span>New team</span></> : route.view === "new-source" ? <><a href={sourcesLink()}>Sources</a><span>New source</span></> : sourcesView ? route.scope[0] ? <><a href={sourcesLink()}>Sources</a>{sourceAction ? <><a href={sourcesLink(route.scope[0])}>{route.scope[0]}</a><span>{sourceAction}</span></> : <span>{route.scope[0]}</span>}</> : <span>Sources</span> : route.view === "health" ? <><a href={daemonLink()}>Daemon</a><span>Health</span></> : daemonView ? route.view === "daemon" ? <span>Daemon</span> : <><a href={daemonLink()}>Daemon</a><span>Logs</span></> : images ? <><a href={imagesLink()}>Images</a>{route.scope[0] && (route.scope[1] ? <a href={imagesLink(route.scope[0])}>{route.scope[0]}</a> : <span>{route.scope[0]}</span>)}{route.scope[1] && <span>{route.scope[1]}</span>}</> : catalog ? <><a href={routeHref(`/${route.view}`)}>{catalogTitles[route.view]}</a>{route.scope.slice(0, -1).map((name, i) => <a key={i} href={resourceLink(route.scope.slice(0, i + 1))}>{name}</a>)}{route.scope.length > 0 && <span>{route.scope.at(-1)}</span>}</> : route.view !== "dashboard" && route.view !== "workbench" && <span>{heading}</span>}</>}</nav>
        <div className="toolbar-actions">
          {/* The shell's one primary action (#1951): the only filled button in the shell. */}
          <a className={buttonClass({ variant: "primary", className: "new-cell-toolbar-action" })} href={newLink()}>New</a>
          {!firstRunShell && <MajordomoToolbarButton dock={dock} />}
          <button className="icon-button refresh-button" type="button" aria-label="Refresh" title={inventory.loading ? "Refreshing…" : "Refresh"} aria-busy={inventory.loading} onClick={() => setRevision(value => value + 1)}>
            <svg viewBox="0 0 24 24" aria-hidden="true" focusable="false"><path d="M20 11a8.1 8.1 0 0 0-14.9-4L3 10" /><path d="M3 4v6h6" /><path d="M4 13a8.1 8.1 0 0 0 14.9 4L21 14" /><path d="M21 20v-6h-6" /></svg>
          </button>
          <UserMenu user={user} items={extensionMenuItems} onGetStarted={() => setSetting("showGetStarted", true)} onSignOut={onSignOut} />
        </div>
      </header>
      {/* Above the page's content, so it is the page's one daemon notice and never one of the page's own alerts. */}
      {daemonFailure && <DaemonNotice error={daemonFailure} onRetry={refresh} />}
      <div className={`workspace-content ${isWorkspace ? "cell-workspace-content" : ""}${cellTerminalActive ? " cell-screen-content" : ""}`}>
        {!cellScreenScope && <PageHeading title={heading} context={headingContext} route={route.parent.length || !realmFilter ? route : { ...route, parent: [realmFilter] }} />}
        {/* Until the daemon lists the login cell, or when it failed to start, the login screen says so. */}
        {onLoginScreen && (!loginRecord!.seen || loginRecord!.error) ? <LoginStartPanel record={loginRecord!} /> : <CellDetailsScreen title={heading ?? "Cell"} view={cellView} scope={cellScreenScope} revision={revision} inventory={inventory} manager={terminals} autoAttach={settings.autoAttach} operations={operations} onLifecycleAction={runCellLifecycle} inPanel={!!cellScreenScope && panelCells.includes(cellId(cellScreenScope))} onTogglePanel={togglePanel} onChanged={() => setRevision(value => value + 1)} />}
        {isWorkspace ? null : extensionView ? <ExtensionPage id={route.extension} path={route.extensionPath} /> : route.view === "settings" ? <SettingsPage inventory={inventory} /> : route.view === "new-cell" ? <Suspense fallback={<p role="status">Loading Cell creation form…</p>}><NewCellPage key={JSON.stringify([route.config, route.manual])} revision={revision} inventory={inventory} configScope={route.config} manual={route.manual} onCreated={handleCellCreated} /></Suspense> : route.view === "new" ? <Suspense fallback={<p role="status">Loading the New page…</p>}><NewPage revision={revision} inventory={inventory} option={route.action} onCellCreated={handleCellCreated} onAgentCreated={handleAgentCreated} onChanged={refresh} /></Suspense> : route.view === "new-config" ? <Suspense fallback={<p role="status">Loading Config creation form…</p>}><NewConfigPage key={JSON.stringify(route.blueprint ?? [])} revision={revision} inventory={inventory} blueprintScope={route.blueprint} onCreated={() => setRevision(value => value + 1)} /></Suspense> : route.view === "new-blueprint" ? <NewBlueprintPage inventory={inventory} onChanged={() => setRevision(value => value + 1)} /> : route.view === "new-volume" ? <NewVolumePage inventory={inventory} onChanged={() => setRevision(value => value + 1)} /> : route.view === "new-secret" ? <NewSecretPage inventory={inventory} onChanged={() => setRevision(value => value + 1)} /> : newScopeDepth >= 0 ? <NewScopePage key={route.view + JSON.stringify(route.parent)} depth={newScopeDepth} parent={route.parent} inventory={inventory} onChanged={refresh} /> : identitiesView ? <Suspense fallback={<p role="status">Loading identities…</p>}><IdentitiesPage key={route.section ?? ""} connector={route.scope[0] ?? route.connector} section={route.section} target={route.target} action={route.action} identity={route.identity} identityType={route.identityType} returnTo={route.returnTo} revision={revision} inventory={inventory} onChanged={() => setRevision(value => value + 1)} onTitle={setConnectorTitle} /></Suspense> : connectorsView ? <Suspense fallback={<p role="status">Loading connectors…</p>}><ConnectorCatalogPage name={route.scope[0]} revision={revision} onTitle={setConnectorTitle} /></Suspense> : teamsView ? <Suspense fallback={<p role="status">Loading teams…</p>}><TeamsPage name={route.scope[0]} section={route.action} revision={revision} onChanged={() => setRevision(value => value + 1)} /></Suspense> : route.view === "new-team" ? <Suspense fallback={<p role="status">Loading the team wizard…</p>}><NewTeamPage key={newTeamLink()} onChanged={() => setRevision(value => value + 1)} /></Suspense> : route.view === "new-source" ? <Suspense fallback={<p role="status">Loading the Source form…</p>}><NewSourcePage onChanged={() => setRevision(value => value + 1)} /></Suspense> : sourcesView ? <Suspense fallback={<p role="status">Loading sources…</p>}><SourcesPage name={route.scope[0]} action={route.action} revision={revision} onChanged={() => setRevision(value => value + 1)} /></Suspense> : route.view === "majordomo" ? <MajordomoPage major={major} dock={dock} inventory={inventory} revision={revision} returnTo={route.returnTo} onTogglePanel={togglePanel} onChanged={() => setRevision(value => value + 1)} /> : route.view === "health" ? <HealthPage revision={revision} major={major} inventory={inventory} onChanged={() => setRevision(value => value + 1)} onSeen={markReportSeen} /> : route.view === "daemon" ? <DaemonHealthPage revision={revision} inventory={inventory} /> : route.view === "daemon-logs" ? <DaemonLogsPage revision={revision} /> : images ? <ImagesPage scope={route.scope} revision={revision} /> : catalog ? <CatalogPage kind={route.view} scope={route.scope} document={route.document} edit={!!route.edit} revision={revision} inventory={inventory} onChanged={() => setRevision(value => value + 1)} /> : route.view === "resource" ? route.scope.length === 4 && !route.document ? null : <ResourceDetails key={JSON.stringify(route.scope)} route={route} revision={revision} inventory={inventory} operations={operations} onParentAction={runParentAction} onChanged={refresh} /> : route.view === "workbench" ? <><GetStarted onboarding={onboarding} onChanged={refresh} /><WorkbenchGrid inventory={inventory} filter={gridFilter} listStyle={settings.cellListStyle} showSearch={settings.showGridSearch} showGroupBy={settings.showGridGroupBy} terminalStates={terminals.cellStates} unread={unread} showUnreadBytes={settings.showUnreadBytes} screenSeconds={settings.gridScreenSeconds} panelCells={panelCells} onTogglePanel={togglePanel} showUsage={settings.showGridUsage} /></> : depth >= 0 ? <ResourceList key={route.view + JSON.stringify(route.parent) + (route.state ?? "") + "\n" + (route.sync ?? "")} depth={depth} inventory={inventory} parent={route.parent} state={route.state} sync={route.sync} operations={operations} onRealmFilter={setRealmFilter} onLifecycleAction={runCellLifecycle} onParentAction={runParentAction} onRetry={refresh} /> : <Dashboard inventory={inventory} reports={reports} />}
      </div>
    </main>
    {!firstRunShell && <MajordomoPanel major={major} dock={dock} manager={terminals} revision={revision} onChanged={() => setRevision(value => value + 1)} />}
  </div></HeadingSlotsProvider></AskProvider>;
}

// Root shows the sign-in screen until the session is known and valid (#1652), so no inventory,
// screenshot or terminal request runs before sign-in; signing out unmounts the app and with it
// every terminal connection.
function Root({ extensions }: { extensions: ConsoleExtension[] }) {
  const { session, retry, signedIn, signOut } = useSession();
  if (session.phase !== "signed-in") {
    const { SignIn } = auth();
    return <SignIn checking={session.phase === "checking"} notice={session.phase === "unavailable" ? session.error : undefined} onRetry={() => void retry()} onSignedIn={signedIn} />;
  }
  return <NotificationProvider><ExtensionsProvider extensions={extensions}><App user={session.user} onSignOut={() => void signOut()} /></ExtensionsProvider></NotificationProvider>;
}

// ConsoleOptions are the seams a host injects (#1752); each defaults to what kuke serve uses: the
// same-origin /api transport, hash routing and the local root sign-in. extensions (#1754) are what the
// host adds to the console; kuke serve mounts none.
export type ConsoleOptions = {
  transport?: Partial<Transport>;
  router?: Router;
  auth?: AuthAdapter;
  extensions?: ConsoleExtension[];
};

// KukeonConsole is the console as a component (#1753). It configures the seams on its first render,
// before any page reads them; the seams are module-wide, so one console per page, and props that
// change after mounting are ignored.
export function KukeonConsole({ transport, router, auth: adapter, extensions }: ConsoleOptions) {
  const [mounted] = useState(() => {
    configureTransport(transport);
    configureRouter(router);
    configureAuth(adapter);
    return extensions ?? [];
  });
  return <Root extensions={mounted} />;
}

// mountConsole renders the console into element.
export function mountConsole(element: Element, options: ConsoleOptions = {}) {
  const root = createRoot(element);
  root.render(<StrictMode><KukeonConsole {...options} /></StrictMode>);
  return root;
}
