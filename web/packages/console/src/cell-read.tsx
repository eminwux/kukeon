import { useId, useState, type ReactNode } from "react";
import { Badge, DataTable, DocumentRowLink, DriftBadge, FactList, Icon, Notice, Section, StateBadge, Tag, UsageMeter, buttonClass, hasDrift, type Column, type Fact } from "@kukeon/ui";
import type { Resource } from "./request";
import type { Doc, InventoryResource, RuntimeStatus } from "./inventory";
import { ReadFailure, ReadState, readStatus, staleClass, type ReadInput } from "./read-state";
import { configDisplayName, isManagedLabel, isSyncHeld, ownDisplayName } from "./cells.mjs";
import { configForCell, scheduledRun } from "./relationships.mjs";
import { catalogAPI, referenceScope } from "./catalog-url.mjs";
import { catalogLink } from "./catalog";
import { scheduleText, type Schedule, type ScheduleStatus } from "./schedule-format.mjs";
import { when } from "./schedule";
import { useResource } from "./request";
import { resourceLink } from "./routes";
import { RenameControl, renameCell, renameConfig } from "./display-name";
import { SyncHoldControl, setSyncHold } from "./sync-hold";
import { DriftDiff, ShowDiffButton } from "./drift-diff";
import { AskMajordomo, cellQuestion } from "./majordomo";
import { DateTime } from "./date-time";
import { formatIPv4 } from "./network-format.js";
import type { NetworkDetail } from "./network";
import type { CgroupDetail } from "./cgroup";
import type { CgroupReads } from "./cgroup-usage";
import { MEASURING, NO_LIMIT, NO_PROCESSES, cpuUsageRow, hasNoProcesses, memoryPeak, memoryUsageRow, oomKills, pidsUsageRow, type UsageRow } from "./cgroup-format.js";

// The cell page (cellRead, #2030): Status, Containers and Config lead, then the Network and Cgroup disclosures, then
// Identity. Each section is a Section with a FactList or a DataTable: no .panel, .details-grid or .state-list.

export const failureStates = ["Failed", "Error", "Degraded"];
const finishedStates = ["Stopped", "Failed", "Exited", "Error"];
// The drift check's reason for a cell whose Config was deleted: there is nothing to render, so no diff (#1768).
const configDeletedReason = "lineage Config deleted";

export function validTime(value?: string): value is string {
  return !!value && !value.startsWith("0001-") && Number.isFinite(Date.parse(value));
}

const plural = (count: number, noun: string) => `${count} ${noun}${count === 1 ? "" : "s"}`;
const muted = (text: ReactNode) => <span className="description">{text}</span>;

// A Status fact's value and its optional second line. stale mutes both: the last value of a read that failed.
function factValue(value: ReactNode, detail?: ReactNode, stale = false) {
  return <span className={`status-fact${stale ? " is-stale" : ""}`}><span className="status-fact-value">{value}</span>{detail != null && detail !== "" && detail !== false && <span className="status-fact-detail">{detail}</span>}</span>;
}

// What a fact says before its read has an answer: Loading…, or Unavailable when the read failed with nothing to show.
function pending(read: ReadInput): ReactNode {
  const status = readStatus(read);
  return status === "failed" ? muted("Unavailable") : status === "loading" ? "Loading…" : "Not reported";
}

// The Sync fact (#2030). The daemon leaves status.outOfSync false both after a drift check that found nothing and before
// the first check has run, and records no time for the check, so the fact says "No drift reported", not "In sync".
function syncFact(doc: Doc, held: boolean): ReactNode {
  if (!doc.metadata.labels?.["kukeon.io/config"]) return muted("No Config");
  if (hasDrift(doc.status)) return <DriftBadge status={doc.status} held={held} />;
  return <Badge tone="success">No drift reported{held ? " (held)" : ""}</Badge>;
}

// The Containers fact: "N of M ready", counted from the cell document's observations, with failures and restarts.
function containersFact(status?: RuntimeStatus) {
  const observations = status?.containers;
  if (!observations) return { value: "Not reported" as ReactNode };
  const ready = observations.filter(item => ["Ready", "Running"].includes(item.state ?? "")).length;
  const failed = observations.filter(item => ["Failed", "Error"].includes(item.state ?? "")).length;
  const restarts = observations.reduce((sum, item) => sum + (item.restartCount ?? 0), 0);
  const detail = [failed > 0 ? `${failed} failed` : "", restarts > 0 ? plural(restarts, "restart") : ""].filter(Boolean).join(" · ");
  return { value: `${ready} of ${observations.length} ready` as ReactNode, detail };
}

// The IP address fact: the rule of #2029 (a failed read wins over the last address), moved from the overview.
function ipFact(network: Resource<NetworkDetail>) {
  const cell = network.data && !Array.isArray(network.data) ? network.data.cell : undefined;
  if (network.error) return factValue("Unavailable", "the network read failed");
  if (cell?.ipv4State === "assigned") return factValue(<code>{formatIPv4(cell)}</code>, cell.rootContainer && <>root container <code>{cell.rootContainer}</code></>);
  if (cell) return factValue(muted("No address"), formatIPv4(cell));
  return factValue(network.loading ? "Loading…" : "Not reported");
}

type Live = NonNullable<CgroupDetail["live"]>;

// One usage fact of the Status row, following the state table of #2030: a meter against a set limit, the figure
// with "No limit", Loading… and Measuring… before there is a value, No processes for an empty or missing cgroup, and
// the last values, muted and marked stale, after a failed read. A stale No processes gets the same "Stale" second line
// (#2034): a failed read never shows a value the daemon could not confirm as current.
function UsageFact({ name, cgroup, row, extra }: { name: string; cgroup: CgroupReads<CgroupDetail>; row: (live: Live) => UsageRow; extra?: (live: Live, row: UsageRow) => ReactNode }) {
  const data = cgroup.data && !Array.isArray(cgroup.data) ? cgroup.data : undefined;
  const read = { error: cgroup.error, loading: cgroup.loading, hasData: !!data };
  if (!data) return factValue(pending(read));
  const stale = readStatus(read) === "stale";
  if (hasNoProcesses(data) || !data.live) return factValue(muted(NO_PROCESSES), stale ? "Stale" : undefined, stale);
  const model = row(data.live);
  // A stale fact's second line says only that: its amounts and extras are the last read's too.
  const more = stale ? undefined : extra?.(data.live, model);
  const amounts = stale ? "Stale" : model.kind === "meter" ? model.amounts : model.kind === "figure" ? model.note : undefined;
  const second = more ? <>{amounts}{amounts && " · "}{more}</> : amounts;
  if (model.kind === "meter") return <UsageMeter size="fact" label={name} ratio={model.ratio} figure={model.percent} valueText={model.valueText} tone={model.severity} amounts={second} stale={stale} />;
  return <UsageMeter size="fact" label={name} figure={model.kind === "unset" ? muted(model.figure) : model.figure} amounts={second} stale={stale} />;
}

// The memory fact's second line: the peak when there is no limit, then the OOM kills, with an icon and a word.
function memoryExtra(live: Live, row: UsageRow): ReactNode {
  const peak = row.kind === "figure" && row.note === NO_LIMIT ? memoryPeak(live.memory) : undefined;
  const kills = oomKills(live.memory) ?? 0;
  const parts = [peak && <span key="peak">peak {peak}</span>, kills > 0 && <span key="oom" className="oom-kills"><Icon name="danger" />{plural(kills, "OOM kill")}</span>].filter(Boolean);
  return parts.length ? parts.reduce<ReactNode[]>((all, part, i) => i ? [...all, " · ", part] : [part], []) : undefined;
}

// The drift notice (#2030): a warning Notice for Drift and Unsyncable alike, titled with the badge's word, and Show
// diff as its action where a diff exists. The diff opens below the notice, not inside it.
function DriftNotice({ scope, status, held, revision }: { scope: string[]; status: RuntimeStatus; held: boolean; revision: number }) {
  const [open, setOpen] = useState(false);
  const id = useId();
  const diffable = !!status.outOfSync && !status.outOfSyncError && status.outOfSyncReason !== configDeletedReason;
  return <>
    <Notice tone="warning" announce={false} title={`${status.outOfSyncError ? "Unsyncable: the Config cannot be rendered" : "Drift: out of sync with its Config"}${held ? " (held)" : ""}`}
      action={diffable && <ShowDiffButton open={open} onToggle={setOpen} controls={id} />}>
      <p>{status.outOfSyncError || status.outOfSyncReason || "The daemon reports a configuration mismatch."}</p>
      {status.outOfSyncError && <p className="description">The cell starts and recovers from its stored spec until its Config renders again.</p>}
      {held && <p className="description">This cell's sync is held: a start or restart runs its current spec and does not apply its Config.</p>}
    </Notice>
    {diffable && open && <DriftDiff scope={scope} revision={revision} id={id} />}
  </>;
}

// The Status section: one FactList row of seven facts that render in every state, so the row never changes shape as
// its reads arrive; under it the cgroup, status, failure and drift lines. It replaces Runtime status on cell pages.
export function CellStatus({ scope, doc, read, revision, network, cgroup }: { scope: string[]; doc?: Doc; read: ReadInput; revision: number; network: Resource<NetworkDetail>; cgroup: CgroupReads<CgroupDetail> }) {
  const status = doc?.status;
  const held = isSyncHeld(doc);
  const stale = readStatus(read) === "stale";
  const containers = containersFact(status);
  const cgroupData = cgroup.data && !Array.isArray(cgroup.data) ? cgroup.data : undefined;
  const cgroupNotReady = status?.cgroupReady === false || (!!cgroupData?.exists && cgroupData.ready === false);
  const facts: Fact[] = [
    { term: "State", value: doc ? factValue(<StateBadge state={status?.state} />, undefined, stale) : factValue(pending(read)) },
    { term: "Sync", value: doc ? factValue(syncFact(doc, held), undefined, stale) : factValue(pending(read)) },
    { term: "Containers", value: doc ? factValue(containers.value, containers.detail, stale) : factValue(pending(read)) },
    { term: "IP address", value: ipFact(network) },
    { term: "Memory", value: <UsageFact name="Memory" cgroup={cgroup} row={live => memoryUsageRow(live.memory)} extra={memoryExtra} /> },
    { term: "CPU", value: <UsageFact name="CPU" cgroup={cgroup} row={live => { const row = cpuUsageRow(live.cpu, cgroup.usage.cores); return row.kind === "measuring" ? { ...row, figure: MEASURING, note: undefined } : row; }} /> },
    { term: "PIDs", value: <UsageFact name="PIDs" cgroup={cgroup} row={live => pidsUsageRow(live.pids)} /> },
  ];
  return <Section title="Status" label="Cell status" className="cell-status" actions={<ReadState {...read} kind="Cell" />}>
    <FactList className="status-facts" facts={facts} />
    {cgroupNotReady && <p className="status-warning"><Icon name="warning" />Cgroup not ready</p>}
    {(status?.reason || status?.message) && <div className="status-message"><strong>{status.reason || "Status message"}</strong>{status.message && <p>{status.message}</p>}</div>}
    {failureStates.includes(status?.state ?? "") && <div className="status-ask"><span>This cell is {status?.state}.</span><AskMajordomo prominent question={cellQuestion(scope, status)} subject={`cell ${scope.join(" / ")}`} /></div>}
    {status && hasDrift(status) && <DriftNotice scope={scope} status={status} held={held} revision={revision} />}
  </Section>;
}

type ContainerSpec = { id: string; image?: string; attachable?: boolean; root?: boolean };
type ContainerRow = ContainerSpec & { status?: RuntimeStatus };

function finished(status?: RuntimeStatus): boolean {
  return validTime(status?.finishTime) && finishedStates.includes(status?.state ?? "");
}

// The Containers section: a DataTable of the spec the page reads from …/containers and the observations in the cell
// document's status.containers[], matched by name as the daemon writes them. It stacks below 640px.
export function CellContainers({ scope, containers, detail, onRetry }: { scope: string[]; containers: Resource<ContainerSpec[]>; detail: Resource<Doc>; onRetry: () => void }) {
  // The section's note follows both reads: stale when either failed while the list is held (#2029).
  const read = { error: containers.error ?? detail.error, loading: containers.loading || detail.loading, hasData: !!containers.data };
  const status = readStatus(read);
  const rows: ContainerRow[] = (Array.isArray(containers.data) ? containers.data : []).map(spec => ({ ...spec, status: detail.data?.status?.containers?.find(item => item.name === spec.id || item.id === spec.id) }));
  const columns: Column<ContainerRow>[] = [
    { key: "container", header: "Container", cell: row => <a className="text-link" href={resourceLink([...scope, row.id])}>{row.id}</a> },
    { key: "role", header: "Role", cell: row => row.root ? "Root container" : <>Workload{row.attachable && <span className="description"> · attachable</span>}</> },
    { key: "image", header: "Image", cell: row => row.image ? <code className="container-image" title={row.image}>{row.image}</code> : muted("Not reported") },
    { key: "state", header: "State", cell: row => <span className="container-state"><StateBadge state={row.status?.state} />{finished(row.status) && row.status?.exitCode !== undefined && <span className="description">exit {row.status.exitCode}{row.status.exitSignal && <>, signal {row.status.exitSignal}</>}</span>}</span> },
    { key: "restarts", header: "Restarts", kind: "numeric", cell: row => row.status?.restartCount ?? muted("Not reported") },
    { key: "change", header: "Last change", cell: row => finished(row.status) ? <>Finished <DateTime value={row.status!.finishTime!} /></>
      : validTime(row.status?.startTime) ? <>Started <DateTime value={row.status!.startTime!} /></> : muted("Not reported") },
  ];
  return <Section title="Containers" className="cell-containers" actions={<ReadState {...read} kind="Cell" />}>
    <div className={`cell-containers-body${staleClass(read)}`}>
      {status === "loading" && <p role="status">Loading containers…</p>}
      {status === "failed" && <ReadFailure what="The containers could not be read." error={read.error!} kind="Cell" onRetry={onRetry} />}
      {status !== "failed" && containers.data && !rows.length && <p>This cell has no containers.</p>}
      {rows.length > 0 && <DataTable label="Containers" columns={columns} rows={rows} rowKey={row => row.id} actions={row => <DocumentRowLink href={resourceLink([...scope, row.id], true)} label={row.id} newTab />} />}
    </div>
  </Section>;
}

// The Config section: why a cell has no Edit, as its first sentence (the CRUDL guideline, #1915), then where the cell
// came from, its sync hold and its schedule.
export function CellConfig({ scope, doc, inventory, inventoryDoc, revision, readSchedule, onChanged }: { scope: string[]; doc: Doc; inventory: InventoryResource; inventoryDoc?: Doc; revision: number; readSchedule: boolean; onChanged: () => void }) {
  const sourceConfig = configForCell(doc);
  const sourceConfigScope = sourceConfig ? referenceScope(sourceConfig) : [];
  const agentConfig = sourceConfig ? inventory.data?.configs?.find(config => config.metadata.name === sourceConfig.name && (config.metadata.realm ?? "") === (sourceConfig.realm ?? "") && (config.metadata.space ?? "") === (sourceConfig.space ?? "") && (config.metadata.stack ?? "") === (sourceConfig.stack ?? "")) : undefined;
  const agentName = configDisplayName(agentConfig).name;
  // A scheduled run names its Config by label and its fire time by name; the Config itself is read only on cellRead,
  // for its schedule.
  const run = scheduledRun(doc);
  const sourceConfigDoc = useResource<{ spec?: { schedule?: Schedule }; status?: { schedule?: ScheduleStatus } }>(sourceConfig && readSchedule ? catalogAPI("configs", sourceConfigScope) : null, revision);
  const sourceSchedule = sourceConfigDoc.data?.spec?.schedule;
  const configLink = (text: string) => <a className="resource-name" href={catalogLink("configs", sourceConfigScope)}>{text}</a>;
  const held = isSyncHeld(inventoryDoc ?? doc);
  const facts: Fact[] = [
    // The agent's display name (#1692) rides on this row, with its own Rename.
    { term: "Created from", value: sourceConfig ? <span className="display-name-row">{configLink(sourceConfigScope.join(" / "))}{agentName && <span className="badge agent-display-name">Agent: {agentName}</span>}<RenameControl label="Rename agent" subject={sourceConfigScope.join(" / ")} current={ownDisplayName(agentConfig)} onSave={async value => { const ref = { name: sourceConfig.name ?? "", realm: sourceConfig.realm ?? scope[0], space: sourceConfig.space, stack: sourceConfig.stack }; inventory.setConfigAnnotations(ref, await renameConfig(ref, value)); onChanged(); }} /></span> : "Not created from a Config" },
    // The sync hold (#2003) is offered where the daemon accepts it: on a cell with a kukeon.io/config label.
    ...doc.metadata.labels?.["kukeon.io/config"] ? [{ term: "Sync", value: <span className="sync-hold-row"><SyncHoldControl subject={`instance ${scope.join(" / ")}`} held={held} onToggle={async hold => { inventory.setCellAnnotations(scope, await setSyncHold(scope, hold, (inventoryDoc ?? doc).metadata?.annotations)); onChanged(); }} /></span> }] : [],
    ...run || sourceSchedule ? [{ term: "Schedule", value: <span className="cell-schedule">
      {run && <p>Scheduled run of {sourceConfig ? configLink(run.config) : <code>{run.config}</code>}, fired {run.firedAt ? when(run.firedAt) : "at an unknown time"}.</p>}
      {sourceSchedule && <p>{configLink(sourceConfigScope.at(-1) ?? "")} runs <code>{scheduleText(sourceSchedule)}</code>{sourceSchedule.suspend ? " (suspended)" : ""} · next {sourceSchedule.suspend ? "—" : when(sourceConfigDoc.data?.status?.schedule?.nextScheduleTime)} · last {when(sourceConfigDoc.data?.status?.schedule?.lastScheduleTime)}</p>}
      {run && sourceConfigDoc.error?.code === "not_found" && <p className="description">The Config no longer exists.</p>}
    </span> }] : [],
  ];
  return <Section title="Config" className="cell-config">
    <p className="cell-edit-note">{sourceConfig
      ? <>A cell cannot be edited. Change this cell through its Config, {configLink(sourceConfigScope.at(-1) ?? "")}, then restart it.{isSyncHeld(doc) ? " Its sync is held: a restart runs its current spec, so release the hold first." : doc.status?.outOfSync && !doc.status.outOfSyncError ? " Its Config has changed: a restart applies the change." : ""}</>
      : "This cell has no Config, so it cannot be changed. Create a new cell to run other settings."}</p>
    <FactList facts={facts} />
  </Section>;
}

// The Labels fact: the operator's labels as tags that wrap, and the controller-managed keys (the rule Group by uses)
// folded behind a count that shows them in place.
function CellLabels({ labels }: { labels: Record<string, string> }) {
  const [open, setOpen] = useState(false);
  const id = useId();
  const entries = Object.entries(labels);
  const own = entries.filter(([key]) => !isManagedLabel(key));
  const managed = entries.filter(([key]) => isManagedLabel(key));
  if (!entries.length) return <>No labels</>;
  const tag = ([key, value]: [string, string]) => <Tag key={key} title={`${key}: ${value}`}>{key}: {value}</Tag>;
  return <span className="cell-labels">
    {own.map(tag)}
    {managed.length > 0 && <button type="button" className={buttonClass({ size: "sm" })} aria-expanded={open} aria-controls={id} onClick={() => setOpen(!open)}>{plural(managed.length, "scope label")}</button>}
    {managed.length > 0 && <span id={id} className="cell-labels-managed" hidden={!open}>{managed.map(tag)}</span>}
  </span>;
}

// The Identity section, after the disclosures: the cell's name and display name, scope, kind, times and labels, with
// View document in its heading.
export function CellIdentity({ scope, doc, inventory, inventoryDoc, instanceLabel, onChanged }: { scope: string[]; doc: Doc; inventory: InventoryResource; inventoryDoc?: Doc; instanceLabel?: string; onChanged: () => void }) {
  const displayName = ownDisplayName(inventoryDoc ?? doc);
  const status = doc.status;
  const facts: Fact[] = [
    { term: "Name", value: <span className="display-name-row"><span>{doc.metadata.name}</span>{displayName ? <span className="badge instance-display-name">Display name: {displayName}</span> : instanceLabel && <span className="badge instance-display-name">Listed as {instanceLabel}</span>}<RenameControl label="Rename cell" subject={scope.join(" / ")} current={displayName} onSave={async value => { inventory.setCellAnnotations(scope, await renameCell(scope, value)); onChanged(); }} /></span> },
    { term: "Scope", value: scope.join(" / "), mono: true },
    { term: "Kind", value: [doc.kind ?? "Cell", doc.apiVersion].filter(Boolean).join(" · ") },
    { term: "Created", value: validTime(status?.createdAt) ? <><DateTime value={status.createdAt} />{validTime(status.updatedAt) && <> · updated <DateTime value={status.updatedAt} /></>}</> : validTime(status?.updatedAt) ? <>Updated <DateTime value={status.updatedAt} /></> : "Not reported" },
    { term: "Labels", value: <CellLabels labels={doc.metadata.labels ?? {}} /> },
  ];
  return <Section title="Identity" className="cell-identity" actions={<a className={buttonClass({ size: "sm" })} href={resourceLink(scope, true)} target="_blank" rel="noopener noreferrer">View document</a>}>
    <FactList facts={facts} />
  </Section>;
}
