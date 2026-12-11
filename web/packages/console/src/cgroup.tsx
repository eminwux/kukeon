import type { ReactNode } from "react";
import { ReadFailure, ReadState, readStatus, readSummary, staleClass } from "./read-state";
import { DataTable, FactList, Icon, Meter, Notice, StateBadge, StoredDisclosure, UsageMeter, disclosedKinds, type Column, type Fact } from "@kukeon/ui";
import { apiPath, kinds } from "./routes";
import {
  NO_LIMIT, cpuLimitCores, cpuUsageRow, declaredLimit, formatCPUMax, formatCgroupList, formatCgroupValue, hasNoProcesses, ioLimits, kernelValues,
  memoryPeak, memoryUsageRow, minTrendPoints, oomKills, pidsUsageRow, summarizeCgroup, trendCaption, trendLength,
  type CgroupCPUMax, type CgroupDeclared, type CgroupIOMax, type CgroupList, type CgroupValue, type Formatted, type IOLimitRow, type Usage, type UsageRow as UsageRowModel,
} from "./cgroup-format.js";
import { cgroupPollMs, useCgroupReads, type CgroupReads } from "./cgroup-usage";

// CgroupDetail mirrors kukeonv1.GetCgroupDetailResult (issue #1410).
export type CgroupDetail = {
  cgroupPath?: string;
  absolutePath?: string;
  exists?: boolean;
  ready?: boolean;
  reason?: string;
  subtreeControllers?: string[];
  nestedCgroupRuntime?: boolean;
  hostCgroup?: boolean;
  declared?: CgroupDeclared[];
  live?: {
    controllers?: CgroupList;
    subtreeControl?: CgroupList;
    populated?: CgroupValue;
    memory?: Record<"max" | "high" | "swapMax" | "current" | "peak" | "oom" | "oomKill", CgroupValue | undefined>;
    cpu?: { max?: CgroupCPUMax; weight?: CgroupValue; usageUsec?: CgroupValue; userUsec?: CgroupValue; systemUsec?: CgroupValue };
    pids?: { max?: CgroupValue; current?: CgroupValue };
    io?: CgroupIOMax;
  };
};

type Live = NonNullable<CgroupDetail["live"]>;

const plural = (count: number, noun: string) => `${count} ${noun}${count === 1 ? "" : "s"}`;

// A value in plain words, its raw kernel text in the title only: the raw values are listed in Cgroup internals (#2031).
function Value({ value }: { value: Formatted }) {
  return <span title={value.raw ? `Raw: ${value.raw}` : undefined}>{value.text}</span>;
}

// A label in plain words with the kernel file beside it in muted monospace.
function Term({ label, file }: { label: string; file: string }) {
  return <>{label}<code className="kernel-name">{file}</code></>;
}

// One row of the Usage block (#2031, table A): the name with the state's icon and word, the amounts under it, the bar
// (none without a limit), the trend and one figure: the percentage alone against a limit, the value without one,
// Measuring… before CPU has two reads, and nothing for a value that is absent or unreadable (its label is the amounts).
function UsageRow({ name, row, amounts, trend, max }: { name: string; row: UsageRowModel; amounts?: string; trend?: number[]; max?: number }) {
  const meter = row.kind === "meter";
  return <UsageMeter size="row" className={`is-${row.kind}`} label={name} figure={meter ? row.percent : row.kind === "unset" ? "" : row.figure} amounts={amounts}
    ratio={meter ? row.ratio : undefined} valueText={meter ? row.valueText : undefined} tone={meter ? row.severity : "normal"} track={row.kind === "measuring" && row.limited}
    trend={trend && row.kind !== "unset" ? trend : undefined} trendMax={max} trendMinPoints={minTrendPoints} />;
}

// The amounts under a row's name: "used of limit" against a limit, the limit's note without one, the label of an unset
// value, nothing while measuring. Memory adds its peak, which gives a figure without a limit its meaning.
function amountsOf(row: UsageRowModel, peak?: string): string | undefined {
  const withPeak = (text: string) => peak ? `${text} · peak ${peak}` : text;
  if (row.kind === "meter") return withPeak(row.amounts);
  if (row.kind === "figure") return row.note === NO_LIMIT ? withPeak(row.note) : row.note;
  if (row.kind === "unset") return row.figure;
  return undefined;
}

function usageRows(live: Live, usage: Usage) {
  return { memory: memoryUsageRow(live.memory), cpu: cpuUsageRow(live.cpu, usage.cores), pids: pidsUsageRow(live.pids) };
}

// The OOM kills line: a count, never a bar. Above zero it carries the danger icon; at zero it is muted.
function OOMKills({ kills }: { kills?: number }) {
  if (kills === undefined) return null;
  if (kills === 0) return <span className="oom-kills is-zero">OOM kills: 0</span>;
  return <span className="oom-kills"><Icon name="danger" />{plural(kills, "OOM kill")} since this cgroup was created</span>;
}

function UsageBlock({ live, usage }: { live: Live; usage: Usage }) {
  const rows = usageRows(live, usage);
  const peak = memoryPeak(live.memory);
  const memoryMax = live.memory?.max?.state === "set" ? live.memory.max.value : live.memory?.peak?.state === "set" ? live.memory.peak.value : undefined;
  const trended = rows.memory.kind !== "unset" || rows.cpu.kind !== "unset";
  return <>
    <h3>Usage</h3>
    <div className="cgroup-usage">
      <UsageRow name="Memory" row={rows.memory} amounts={amountsOf(rows.memory, peak)} trend={usage.memory} max={memoryMax} />
      <UsageRow name="CPU" row={rows.cpu} amounts={amountsOf(rows.cpu)} trend={usage.cpu} max={cpuLimitCores(live.cpu?.max)} />
      <UsageRow name="PIDs" row={rows.pids} amounts={amountsOf(rows.pids)} />
    </div>
    <p className="cgroup-usage-notes">
      {trended && <span>{trendCaption(trendLength, cgroupPollMs)}</span>}
      <OOMKills kills={oomKills(live.memory)} />
    </p>
  </>;
}

// A limit on a container page carries its declared value on the same row (#2031): equal, differing (memory and PIDs
// only, with an icon and the word Differs), not declared, or CPU shares beside cpu.weight.
function Declared({ field, entry, live }: { field: string; entry?: CgroupDeclared; live: CgroupValue | undefined | null }) {
  const declared = declaredLimit(field, entry, live);
  return <><span title={live?.raw ? `Raw: ${live.raw}` : undefined}>{declared.text}</span>{declared.differs && <span className="cgroup-differs"><Icon name="warning" />Differs</span>}</>;
}

const ioColumns: Column<IOLimitRow>[] = [
  { key: "device", header: "Device", kind: "mono", cell: row => row.device },
  { key: "read", header: "Read", cell: row => row.read },
  { key: "write", header: "Write", cell: row => row.write },
  { key: "readIOPS", header: "Read IOPS", cell: row => row.readIOPS },
  { key: "writeIOPS", header: "Write IOPS", cell: row => row.writeIOPS },
];

function IOLimits({ io }: { io?: CgroupIOMax }) {
  const limits = ioLimits(io);
  return <>
    <h4>IO</h4>
    {limits.rows ? <DataTable label="IO limits" columns={ioColumns} rows={limits.rows} rowKey={row => row.device} /> : <p className="cgroup-io-message">{limits.message}</p>}
  </>;
}

// Limits and counters (#2031, section C): short fact lists side by side, then IO as a table. Usage figures (current,
// peak, PIDs in use) are in the Usage rows, not repeated here.
function LimitsAndCounters({ live, declared }: { live: Live; declared?: CgroupDeclared[] }) {
  const memory = live.memory, cpu = live.cpu;
  const entry = (field: string) => declared?.find(item => item.field === field);
  const limit = (field: string, value: CgroupValue | undefined, kind: "bytes" | "count" | "weight"): ReactNode =>
    declared ? <Declared field={field} entry={entry(field)} live={value} /> : <Value value={formatCgroupValue(value, kind)} />;
  const kills = formatCgroupValue(memory?.oomKill);
  const events = memory?.oom?.state === "set" && typeof memory.oom.value === "number" ? plural(memory.oom.value, "OOM event") : undefined;
  const time = (value: CgroupValue | undefined) => value?.state === "set" ? formatCgroupValue(value, "usec").text : undefined;
  const split = [time(cpu?.userUsec) && `user ${time(cpu?.userUsec)}`, time(cpu?.systemUsec) && `system ${time(cpu?.systemUsec)}`].filter(Boolean).join(" · ");
  const used = formatCgroupValue(cpu?.usageUsec, "usec");
  const groups: [string, Fact[]][] = [
    ["Memory", [
      { term: <Term label="Hard limit" file="memory.max" />, value: limit("memoryLimitBytes", memory?.max, "bytes") },
      { term: <Term label="Throttle limit" file="memory.high" />, value: <Value value={formatCgroupValue(memory?.high, "bytes")} /> },
      { term: <Term label="Swap limit" file="memory.swap.max" />, value: <Value value={formatCgroupValue(memory?.swapMax, "bytes")} /> },
      { term: <Term label="OOM kills" file="memory.events" />, value: <><Value value={kills} />{events && <> · {events}</>}</> },
    ]],
    ["CPU", [
      { term: <Term label="Limit" file="cpu.max" />, value: <Value value={formatCPUMax(cpu?.max)} /> },
      { term: <Term label="Weight" file="cpu.weight" />, value: limit("cpuShares", cpu?.weight, "weight") },
      { term: <Term label="CPU time used" file="cpu.stat" />, value: <><Value value={used} />{split && <span className="fact-detail">{split}</span>}</> },
    ]],
    ["PIDs", [
      { term: <Term label="Limit" file="pids.max" />, value: limit("pidsLimit", live.pids?.max, "count") },
    ]],
  ];
  return <>
    <h3>Limits and counters</h3>
    <div className="cgroup-limits">
      {groups.map(([name, facts]) => <div key={name} className="cgroup-limit-group" data-group={name}><h4>{name}</h4><FactList facts={facts} /></div>)}
    </div>
    <IOLimits io={live.io} />
  </>;
}

// A container whose cgroup is not there still has its declared values: each alone, with its source.
function DeclaredOnly({ declared }: { declared: CgroupDeclared[] }) {
  const entry = (field: string) => declared.find(item => item.field === field);
  return <>
    <h3>Limits and counters</h3>
    <FactList facts={[
      { term: <Term label="Memory hard limit" file="memory.max" />, value: <Declared field="memoryLimitBytes" entry={entry("memoryLimitBytes")} live={null} /> },
      { term: <Term label="CPU weight" file="cpu.weight" />, value: <Declared field="cpuShares" entry={entry("cpuShares")} live={null} /> },
      { term: <Term label="PIDs limit" file="pids.max" />, value: <Declared field="pidsLimit" entry={entry("pidsLimit")} live={null} /> },
    ]} />
  </>;
}

// Cgroup internals (#2031, section D): what someone debugging delegation or a nested runtime reads, folded and
// remembered like the section itself, with every raw kernel value the section shows.
function Internals({ kind, data, live }: { kind: string; data: CgroupDetail; live?: Live }) {
  const facts: Fact[] = [
    { term: "Path", value: <code>{data.absolutePath || data.cgroupPath || "Not recorded"}</code> },
    { term: "Readiness", value: <><StateBadge state={data.ready ? "Ready" : "Not ready"} />{data.reason && !data.ready && <small> {data.reason}</small>}</> },
  ];
  if (kind !== "container") facts.push({ term: "Delegated controllers", value: data.subtreeControllers?.length ? data.subtreeControllers.join(" ") : "None" });
  if (data.nestedCgroupRuntime !== undefined) facts.push({ term: "Nested cgroup runtime", value: data.nestedCgroupRuntime ? "Enabled" : "Disabled" });
  if (data.hostCgroup !== undefined) facts.push({ term: "Host cgroup namespace", value: data.hostCgroup ? "Shared with parent" : "Private" });
  if (live) facts.push(
    { term: <Term label="Controllers available" file="cgroup.controllers" />, value: formatCgroupList(live.controllers) },
    { term: <Term label="Controllers enabled for children" file="cgroup.subtree_control" />, value: formatCgroupList(live.subtreeControl) },
    { term: <Term label="Has processes" file="cgroup.events" />, value: live.populated?.state === "set" ? live.populated.value ? "Yes" : "No" : formatCgroupValue(live.populated).text },
  );
  return <StoredDisclosure id={`${kind}-cgroup-internals`} level={3} title="Cgroup internals" summary="path, controllers, kernel values" className="cgroup-internals" label="Cgroup internals">
    <div className="cgroup-internals-body">
      <FactList facts={facts} />
      {live && <>
        <h4>Kernel values</h4>
        <FactList className="cgroup-kernel-values" facts={kernelValues(live).map(({ file, value }) => ({ term: <code>{file}</code>, value, mono: true }))} />
      </>}
    </div>
  </StoredDisclosure>;
}

// The collapsed line's mini-meters: one for each of memory, CPU and PIDs with a limit. They are aria-hidden: the
// line's text carries their values and the state word.
function MiniMeters({ live, usage }: { live: Live; usage: Usage }) {
  const rows = usageRows(live, usage);
  const minis = ([["Memory", rows.memory], ["CPU", rows.cpu], ["PIDs", rows.pids]] as const).flatMap(([name, row]) =>
    row.kind === "meter" ? [<Meter key={name} size="mini" label={name} ratio={row.ratio} valueText={row.valueText} tone={row.severity} />]
    : row.kind === "measuring" && row.limited ? [<Meter key={name} size="mini" label={name} />] : []);
  return minis.length ? <span className="cgroup-mini-meters" aria-hidden="true">{minis}</span> : null;
}

const noProcessesMessage = "No process runs in this cgroup, so there is no usage to show. Its limits apply when something starts.";

// The section follows the read states of #2029 (read-state.tsx): a failed poll keeps the last values, muted and
// dimmed, under a Stale badge, and inserts nothing, so the section keeps its height; a read that never succeeded
// shows one Notice with Try again, which runs the page's refresh.
// The cell page passes its own read as detail, shared with its Status row (#2030), as it does for NetworkPanel; every
// other page leaves it out and the section reads for itself.
// The body, in order (#2031): a not-ready Notice, Usage (or No processes, or Cgroup not present), Limits and
// counters, and the Cgroup internals fold.
export function CgroupPanel({ scope, revision, onRetry, detail: shared }: { scope: string[]; revision: number; onRetry?: () => void; detail?: CgroupReads<CgroupDetail> }) {
  const kind = kinds[scope.length - 1];
  const own = useCgroupReads<CgroupDetail>(shared ? null : `${apiPath(scope)}/cgroup`, revision);
  const detail = shared ?? own;
  const data = detail.data && !Array.isArray(detail.data) ? detail.data : undefined;
  const live = data?.exists ? data.live : undefined;
  const empty = !!live && hasNoProcesses(data);
  const read = { error: detail.error, loading: detail.loading, hasData: !!data };
  const status = readStatus(read);
  const badge = <ReadState {...read} kind={kind} />;
  const body = <div className={`panel-body${staleClass(read)}`}>
      {status === "loading" && <p role="status">Loading cgroup details…</p>}
      {status === "failed" && <ReadFailure what="The cgroup details could not be read." error={detail.error!} kind={kind} onRetry={onRetry} />}
      {data && <>
        {data.exists && data.ready === false && <Notice tone="warning" announce={false} title="Cgroup not ready"><p>{data.reason || "kukeond reports this cgroup as not ready."}</p></Notice>}
        {live && !empty && <UsageBlock live={live} usage={detail.usage} />}
        {empty && <><h3>Usage</h3><div className="status-message cgroup-no-processes"><strong>No processes</strong><p>{noProcessesMessage}</p></div></>}
        {!live && <div className="status-message"><strong>Cgroup not present</strong><p>{data.cgroupPath ? `kukeond found no cgroup at this path${data.reason ? ` (${data.reason})` : ""}. Stopped containers and cells without a cgroup have no live values.` : "No cgroup path is recorded for this resource yet."}</p></div>}
        {live ? <LimitsAndCounters live={live} declared={data.declared?.length ? data.declared : undefined} /> : !!data.declared?.length && <DeclaredOnly declared={data.declared} />}
        <Internals kind={kind} data={data} live={live} />
      </>}
    </div>;
  if (!disclosedKinds.includes(kind)) return <section className="panel cgroup-panel" aria-label={`${kind} cgroup`}><div className="panel-heading"><h2>Cgroup</h2>{badge}</div>{body}</section>;
  // Collapsed, the heading row still says what the section holds (#2031, table E); a failed read stays visible there.
  const summary = readSummary(read, data ? <>{summarizeCgroup(data, detail.usage)}{live && !empty && <MiniMeters live={live} usage={detail.usage} />}</> : undefined, kind);
  return <StoredDisclosure id={`${kind}-cgroup`} title="Cgroup" summary={summary} badge={badge} className="cgroup-panel" label={`${kind} cgroup`}>{body}</StoredDisclosure>;
}
