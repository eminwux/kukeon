import { ReadFailure, ReadState, readStatus, readSummary, staleClass } from "./read-state";
import { Meter, StoredDisclosure, disclosedKinds } from "@kukeon/ui";
import { apiPath, kinds } from "./routes";
import { StateBadge } from "@kukeon/ui";
import {
  cpuLimitCores, cpuUsageRow, formatCPUMax, formatCgroupList, formatCgroupValue, formatDeclared, formatIOMax, memoryUsageRow, summarizeCgroup,
  type CgroupCPUMax, type CgroupDeclared, type CgroupIOMax, type CgroupList, type CgroupValue, type Formatted, type Usage, type UsageRow as UsageRowModel,
} from "./cgroup-format.js";
import { useCgroupReads, type CgroupReads } from "./cgroup-usage";
import { UsageMeter } from "@kukeon/ui";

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

const declaredLabels: Record<string, { label: string; live: (live: NonNullable<CgroupDetail["live"]>) => Formatted }> = {
  memoryLimitBytes: { label: "Memory limit", live: live => formatCgroupValue(live.memory?.max, "bytes") },
  cpuShares: { label: "CPU shares", live: live => formatCgroupValue(live.cpu?.weight, "weight") },
  pidsLimit: { label: "PIDs limit", live: live => formatCgroupValue(live.pids?.max) },
};

function Value({ value }: { value: Formatted }) {
  return <span title={value.raw ? `Raw: ${value.raw}` : undefined}>{value.text}{value.raw && value.raw !== value.text && <small className="cgroup-raw"> ({value.raw})</small>}</span>;
}

function Row({ label, value }: { label: string; value: Formatted }) {
  return <><dt>{label}</dt><dd><Value value={value} /></dd></>;
}

function LiveValues({ live }: { live: NonNullable<CgroupDetail["live"]> }) {
  const memory = live.memory;
  const peak = formatCgroupValue(memory?.peak, "bytes");
  return <div className="cgroup-live">
    <h3>Memory</h3>
    <dl className="details-grid">
      <Row label="max" value={formatCgroupValue(memory?.max, "bytes")} />
      <Row label="high" value={formatCgroupValue(memory?.high, "bytes")} />
      <Row label="swap.max" value={formatCgroupValue(memory?.swapMax, "bytes")} />
      <Row label="current" value={formatCgroupValue(memory?.current, "bytes")} />
      {memory?.peak?.state !== "absent" && <Row label="peak" value={peak} />}
      <Row label="oom events" value={formatCgroupValue(memory?.oom)} />
      <Row label="oom kills" value={formatCgroupValue(memory?.oomKill)} />
    </dl>
    <h3>CPU</h3>
    <dl className="details-grid">
      <Row label="max" value={formatCPUMax(live.cpu?.max)} />
      <Row label="weight" value={formatCgroupValue(live.cpu?.weight, "weight")} />
      <Row label="usage" value={formatCgroupValue(live.cpu?.usageUsec, "usec")} />
      <Row label="user" value={formatCgroupValue(live.cpu?.userUsec, "usec")} />
      <Row label="system" value={formatCgroupValue(live.cpu?.systemUsec, "usec")} />
    </dl>
    <h3>PIDs</h3>
    <dl className="details-grid">
      <Row label="max" value={formatCgroupValue(live.pids?.max)} />
      <Row label="current" value={formatCgroupValue(live.pids?.current)} />
    </dl>
    <h3>IO</h3>
    <ul className="cgroup-io">{formatIOMax(live.io).map(line => <li key={line}>{line}</li>)}</ul>
  </div>;
}

type Live = NonNullable<CgroupDetail["live"]>;

// One row of the Usage block (#2021): the name, a meter (or "No limit" and no bar), the trend and the figure, drawn
// by the shared usage meter row (#2030).
function UsageRow({ name, row, trend, max }: { name: string; row: UsageRowModel; trend: number[]; max?: number }) {
  return <UsageMeter size="row" className={`is-${row.kind}`} label={name} figure={row.figure}
    ratio={row.kind === "meter" ? row.ratio : undefined} valueText={row.kind === "meter" ? row.valueText : undefined}
    tone={row.kind === "meter" ? row.severity : "normal"} track={row.kind === "measuring" && row.limited}
    note={"note" in row ? row.note : undefined} trend={row.kind !== "unset" ? trend : undefined} trendMax={max} />;
}

function usageRows(live: Live, usage: Usage) {
  return { memory: memoryUsageRow(live.memory), cpu: cpuUsageRow(live.cpu, usage.cores) };
}

function UsageBlock({ live, usage }: { live: Live; usage: Usage }) {
  const rows = usageRows(live, usage);
  const memoryMax = live.memory?.max?.state === "set" ? live.memory.max.value : undefined;
  return <>
    <h3>Usage</h3>
    <div className="cgroup-usage">
      <UsageRow name="Memory" row={rows.memory} trend={usage.memory} max={memoryMax} />
      <UsageRow name="CPU" row={rows.cpu} trend={usage.cpu} max={cpuLimitCores(live.cpu?.max)} />
    </div>
  </>;
}

// The collapsed line's mini-meters: memory and CPU, each only when its limit is set.
function MiniMeters({ live, usage }: { live: Live; usage: Usage }) {
  const rows = usageRows(live, usage);
  const minis = ([["Memory", rows.memory], ["CPU", rows.cpu]] as const).flatMap(([name, row]) =>
    row.kind === "meter" ? [<Meter key={name} size="mini" label={name} ratio={row.ratio} valueText={row.valueText} tone={row.severity} />]
    : row.kind === "measuring" && row.limited ? [<Meter key={name} size="mini" label={name} />] : []);
  return minis.length ? <span className="cgroup-mini-meters">{minis}</span> : null;
}

// The section follows the read states of #2029 (read-state.tsx): a failed poll keeps the last values, muted and
// dimmed, under a Stale badge, and inserts nothing, so the section keeps its height; a read that never succeeded
// shows one Notice with Try again, which runs the page's refresh.
// The cell page passes its own read as detail, shared with its Status row (#2030), as it does for NetworkPanel; every
// other page leaves it out and the section reads for itself.
export function CgroupPanel({ scope, revision, onRetry, detail: shared }: { scope: string[]; revision: number; onRetry?: () => void; detail?: CgroupReads<CgroupDetail> }) {
  const kind = kinds[scope.length - 1];
  const own = useCgroupReads<CgroupDetail>(shared ? null : `${apiPath(scope)}/cgroup`, revision);
  const detail = shared ?? own;
  const data = detail.data && !Array.isArray(detail.data) ? detail.data : undefined;
  const live = data?.exists ? data.live : undefined;
  const read = { error: detail.error, loading: detail.loading, hasData: !!data };
  const status = readStatus(read);
  const badge = <ReadState {...read} kind={kind} />;
  const body = <div className={`panel-body${staleClass(read)}`}>
      {status === "loading" && <p role="status">Loading cgroup details…</p>}
      {status === "failed" && <ReadFailure what="The cgroup details could not be read." error={detail.error!} kind={kind} onRetry={onRetry} />}
      {data && <>
        {live && <UsageBlock live={live} usage={detail.usage} />}
        <h3>Configuration</h3>
        <dl className="details-grid">
          <dt>Path</dt><dd><code>{data.absolutePath || data.cgroupPath || "Not recorded"}</code></dd>
          <dt>Readiness</dt><dd><StateBadge state={data.ready ? "Ready" : "Not ready"} />{data.reason && !data.ready && <small> {data.reason}</small>}</dd>
          {kind !== "container" && <><dt>Delegated controllers</dt><dd>{data.subtreeControllers?.length ? data.subtreeControllers.join(" ") : "None"}</dd></>}
          {data.nestedCgroupRuntime !== undefined && <><dt>Nested cgroup runtime</dt><dd>{data.nestedCgroupRuntime ? "Enabled" : "Disabled"}</dd></>}
          {data.hostCgroup !== undefined && <><dt>Host cgroup namespace</dt><dd>{data.hostCgroup ? "Shared with parent" : "Private"}</dd></>}
          {live && <><dt>Controllers</dt><dd>{formatCgroupList(live.controllers)}</dd><dt>Subtree control</dt><dd>{formatCgroupList(live.subtreeControl)}</dd><dt>Populated</dt><dd>{live.populated?.state === "set" ? live.populated.value ? "Yes" : "No" : formatCgroupValue(live.populated).text}</dd></>}
        </dl>
        {!!data.declared?.length && <>
          <h3>Declared resources</h3>
          <div className="table-scroll"><table className="cgroup-declared"><thead><tr><th>Field</th><th>Declared</th><th>Source</th><th>Live effective</th></tr></thead><tbody>{data.declared.map(entry => {
            const declared = formatDeclared(entry);
            const meta = declaredLabels[entry.field];
            return <tr key={entry.field}><td>{meta?.label ?? entry.field}</td><td>{declared.text}</td><td>{declared.source}</td><td>{live && meta ? <Value value={meta.live(live)} /> : "Cgroup not present"}</td></tr>;
          })}</tbody></table></div>
        </>}
        <h3>Limits and usage (live)</h3>
        {live ? <LiveValues live={live} /> : <div className="status-message"><strong>Cgroup not present</strong><p>{data.cgroupPath ? `kukeond found no cgroup at this path${data.reason ? ` (${data.reason})` : ""}. Stopped containers and cells without a cgroup have no live values.` : "No cgroup path is recorded for this resource yet."}</p></div>}
      </>}
    </div>;
  if (!disclosedKinds.includes(kind)) return <section className="panel cgroup-panel" aria-label={`${kind} cgroup`}><div className="panel-heading"><h2>Cgroup</h2>{badge}</div>{body}</section>;
  // Collapsed, the heading row still says what the section holds; a failed read stays visible there.
  const summary = readSummary(read, data ? <>{summarizeCgroup(data)}{live && <MiniMeters live={live} usage={detail.usage} />}</> : undefined, kind);
  return <StoredDisclosure id={`${kind}-cgroup`} title="Cgroup" summary={summary} badge={badge} className="cgroup-panel" label={`${kind} cgroup`}>{body}</StoredDisclosure>;
}
