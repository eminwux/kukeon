// Resource usage on the Workbench (#2023): the strip above the grid and the figures on each tile, from
// GET /api/usage (#2022). One response serves the strip and every tile; a CPU rate needs two responses and
// takes the server's readAt as its clock. The rate, ratio, severity and figure helpers are the Cgroup
// section's (#2021), reused, never copied.
// No DOM, no network — unit-tested with node --test.
import { MEASURING, cpuRate, formatBytes, formatCores, formatPercent, minRateIntervalMs, trendLength, usageRatio, usageSeverity } from "./cgroup-format.js";

// The strip's label: the totals include the kuke-system realm and follow neither the grid's search nor its
// grouping.
export const ALL_REALMS = "All realms";

const setNumber = value => value?.state === "set" && typeof value.value === "number" ? value.value : undefined;
const keep = (trend, value) => [...trend, value].slice(-trendLength);

// readAtMs is a response's readAt in milliseconds, or undefined when it is missing or unparsable.
export function readAtMs(summary) {
  const ms = typeof summary?.readAt === "string" ? Date.parse(summary.readAt) : NaN;
  return Number.isFinite(ms) ? ms : undefined;
}

const sample = (usageUsec, summary) => ({ usageUsec: setNumber(usageUsec), at: readAtMs(summary) });

// usageCellKey is a response cell's key, the same JSON of [realm, space, stack, cell] the grid keys tiles by.
export function usageCellKey(scope) {
  return JSON.stringify([scope?.realm, scope?.space, scope?.stack, scope?.cell]);
}

// emptyUsageSummary is the polling state before the first response: the response before the latest one (the
// rates' baseline), the latest one, the total CPU rate, and the strip's trends.
export function emptyUsageSummary() {
  return { previous: undefined, current: undefined, cores: undefined, memory: [], cpu: [] };
}

// advanceUsageSummary folds one successful response into the state. The latest response becomes the rates'
// baseline, unless the new one arrived under minRateIntervalMs after it: then the baseline stays, so a rate is
// never taken over a too-short interval. The strip's trends keep the last trendLength samples; the CPU trend
// grows only once a rate exists.
export function advanceUsageSummary(state, summary) {
  const latest = state.current;
  const tooSoon = latest && readAtMs(summary) !== undefined && readAtMs(latest) !== undefined && readAtMs(summary) - readAtMs(latest) < minRateIntervalMs;
  const previous = tooSoon ? state.previous : latest;
  const memory = setNumber(summary?.total?.memoryCurrent);
  const cores = previous ? cpuRate(sample(previous.total?.cpuUsageUsec, previous), sample(summary?.total?.cpuUsageUsec, summary)) : undefined;
  return {
    previous, current: summary, cores,
    memory: memory === undefined ? state.memory : keep(state.memory, memory),
    cpu: cores === undefined ? state.cpu : keep(state.cpu, cores),
  };
}

// The figure and meter of one strip item against the host's capacity. Without a capacity the figure shows alone
// and no meter is drawn: the console never invents a denominator.
function stripItem(value, limit, unit, text) {
  const ratio = usageRatio(value, limit);
  if (ratio === undefined) return { figure: unit(value), severity: "normal" };
  return { figure: `${unit(value, limit)} · ${formatPercent(ratio)}`, ratio, severity: usageSeverity(ratio), valueText: `${text(value, limit)}, ${formatPercent(ratio)}` };
}

// usageTotals is the strip: memory and CPU of everything kukeon runs (total) against host capacity, and the
// trailing note naming what the capacity is. A value the response does not carry is undefined; CPU before two
// responses is measuring.
export function usageTotals(state) {
  const summary = state.current;
  if (!summary) return undefined;
  const host = summary.host ?? {};
  const memoryBytes = setNumber(summary.total?.memoryCurrent);
  const hostMemory = typeof host.memoryBytes === "number" && host.memoryBytes > 0 ? host.memoryBytes : undefined;
  const hostCPUs = typeof host.cpus === "number" && host.cpus > 0 ? host.cpus : undefined;
  const memory = memoryBytes === undefined ? undefined : stripItem(memoryBytes, hostMemory,
    (value, max) => max === undefined ? formatBytes(value) : `${formatBytes(value)} / ${formatBytes(max)}`,
    (value, max) => `${formatBytes(value)} of ${formatBytes(max)}`);
  const hasCPU = setNumber(summary.total?.cpuUsageUsec) !== undefined;
  const cpu = !hasCPU ? undefined : typeof state.cores !== "number" ? { figure: MEASURING, severity: "normal", measuring: true } : stripItem(state.cores, hostCPUs,
    (value, max) => max === undefined ? `${formatCores(value)} CPU` : `${formatCores(value)} / ${formatCores(max)} CPU`,
    (value, max) => `${formatCores(value)} of ${formatCores(max)} CPU`);
  return { memory, memoryMax: hostMemory, cpu, cpuMax: hostCPUs, note: hostNote(host.source) };
}

// hostNote: "of this host" when the capacity is the machine's, "of kukeond's limit" when a cgroup limit
// above kukeon's tree set it.
export function hostNote(source) {
  return source === "cgroup" ? "of kukeond's limit" : source === "host" ? "of this host" : "";
}

// tightestMark is the warning or danger mark of a cell whose tightest container is at 75% or more of its
// memory limit, with the sentence its tooltip and accessible name read; undefined under 75% or without one.
export function tightestMark(tightest) {
  const max = setNumber(tightest?.memoryMax);
  const ratio = usageRatio(setNumber(tightest?.memoryCurrent), max);
  const severity = usageSeverity(ratio);
  if (ratio === undefined || severity === "normal") return undefined;
  return { severity, ratio, label: `${tightest.container} is at ${formatPercent(ratio)} of its ${formatBytes(max)} memory limit` };
}

// cellFigure is a tile's figures: "0.4 CPU · 312 MiB". The CPU figure joins once a rate exists, so it never
// shows 0 before two responses; the memory figure shows alone until then.
export function cellFigure({ cores, memory } = {}) {
  const parts = [];
  if (typeof cores === "number") parts.push(`${formatCores(cores)} CPU`);
  if (typeof memory === "number") parts.push(formatBytes(memory));
  return parts.join(" · ");
}

// cellUsage maps each cell of the latest response, by usageCellKey, to its memory, its CPU rate against the
// baseline response, its figure and its tightest container's mark. A cell whose cgroup does not exist, or that
// carries no value, is left out, so its tile shows nothing.
export function cellUsage(state) {
  const result = new Map();
  const summary = state.current;
  if (!summary) return result;
  const before = new Map((state.previous?.cells ?? []).filter(cell => cell.exists).map(cell => [usageCellKey(cell.scope), cell]));
  for (const cell of summary.cells ?? []) {
    if (!cell.exists) continue;
    const key = usageCellKey(cell.scope);
    const old = before.get(key);
    const memory = setNumber(cell.memoryCurrent);
    const cores = old ? cpuRate(sample(old.cpuUsageUsec, state.previous), sample(cell.cpuUsageUsec, summary)) : undefined;
    const figure = cellFigure({ cores, memory });
    const mark = tightestMark(cell.tightest);
    if (!figure && !mark) continue;
    result.set(key, { memory, cores, figure, mark });
  }
  return result;
}
