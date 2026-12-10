// Formatting for the Cgroup detail panel (issue #1410). Every unset state has
// its own label so an unreported value never renders as 0 or as Unlimited.
export const UNLIMITED = "Unlimited";
export const NOT_AVAILABLE = "Not available (controller not enabled)";
export const UNREADABLE = "Unreadable";
export const NOT_SET = "Not set";

const KiB = 1024;
const units = ["B", "KiB", "MiB", "GiB", "TiB"];

export function formatBytes(bytes) {
  let value = bytes;
  let unit = 0;
  while (Math.abs(value) >= KiB && unit < units.length - 1) { value /= KiB; unit++; }
  return unit === 0 ? `${value} B` : `${Number(value.toFixed(value >= 100 ? 0 : value >= 10 ? 1 : 2))} ${units[unit]}`;
}

function unsetLabel(value) {
  if (!value || value.state === "absent") return NOT_AVAILABLE;
  if (value.state === "unreadable") return UNREADABLE;
  if (value.state === "max") return UNLIMITED;
  return undefined;
}

// formatCgroupValue renders a CgroupValue as { text, raw }. kind is "bytes",
// "count", "weight" or "usec".
export function formatCgroupValue(value, kind = "count") {
  const unset = unsetLabel(value);
  if (unset) return { text: unset, raw: value?.raw };
  if (typeof value.value !== "number") return { text: value.raw || NOT_AVAILABLE, raw: value.raw };
  const n = value.value;
  if (kind === "bytes") return { text: formatBytes(n), raw: value.raw };
  if (kind === "weight") return { text: n === 100 ? "100 (default)" : String(n), raw: value.raw };
  if (kind === "usec") return { text: `${Number((n / 1e6).toFixed(n >= 1e8 ? 0 : 2))} s`, raw: value.raw };
  return { text: String(n), raw: value.raw };
}

// formatCPUMax renders cpu.max as a core count ("0.5 CPU") or Unlimited.
export function formatCPUMax(cpuMax) {
  const unset = unsetLabel(cpuMax);
  if (unset) return { text: unset, raw: cpuMax?.raw };
  if (typeof cpuMax.quotaMicros !== "number" || typeof cpuMax.periodMicros !== "number" || cpuMax.periodMicros <= 0) {
    return { text: cpuMax.raw || NOT_AVAILABLE, raw: cpuMax.raw };
  }
  const cores = cpuMax.quotaMicros / cpuMax.periodMicros;
  return { text: `${Number(cores.toFixed(2))} CPU (${Number((cores * 100).toFixed(1))}%)`, raw: cpuMax.raw };
}

export function formatCgroupList(list) {
  const unset = unsetLabel(list);
  if (unset) return unset;
  return list.values?.length ? list.values.join(" ") : "None";
}

export function formatIOMax(io) {
  const unset = unsetLabel(io);
  if (unset) return [unset];
  if (!io.entries?.length) return ["No device limits"];
  return io.entries.map(entry => `${entry.device} ${Object.entries(entry.limits ?? {}).map(([k, v]) => `${k}=${v === "max" ? UNLIMITED : v}`).join(" ")}`);
}

const sources = { container: "Container spec", "space-default": "Inherited space default" };

// formatDeclared renders a container spec.resources entry.
export function formatDeclared(entry) {
  if (!entry || entry.source === "unset" || typeof entry.value !== "number") return { text: NOT_SET, source: NOT_SET };
  const text = entry.field === "memoryLimitBytes" ? formatBytes(entry.value) : String(entry.value);
  return { text, source: sources[entry.source] ?? entry.source };
}

// One-line digest for the collapsed Cgroup disclosure on cell and container pages (#1568): readiness, then
// memory in use against its limit when the cgroup is present.
export function summarizeCgroup(detail) {
  if (!detail?.exists) return "Cgroup not present";
  const memory = detail.live?.memory;
  const parts = [detail.ready ? "Ready" : "Not ready"];
  const current = memory?.current?.state === "set" ? formatCgroupValue(memory.current, "bytes").text : "";
  const max = ["set", "max"].includes(memory?.max?.state) ? formatCgroupValue(memory.max, "bytes").text : "";
  if (current) parts.push(`memory ${current}${max ? ` / ${max}` : ""}`);
  else if (max) parts.push(`memory limit ${max}`);
  const pids = detail.live?.pids?.current;
  if (pids?.state === "set" && typeof pids.value === "number") parts.push(`${pids.value} ${pids.value === 1 ? "PID" : "PIDs"}`);
  return parts.join(" · ");
}

// The Usage block (#2021): a meter per resource when it has a limit, the figure alone when it has none.
// The console never invents a denominator, and a CPU rate needs two reads.
export const MEASURING = "Measuring…";
export const NO_LIMIT = "No limit";
// What a usage figure says for a cgroup with no processes in it, or no cgroup at all (#2030): never "0 B".
export const NO_PROCESSES = "No processes";
// The last trendLength samples draw each row's trend line.
export const trendLength = 60;
// A read that arrives sooner than this after the previous one produces no CPU rate.
export const minRateIntervalMs = 1000;

// usageRatio is value / limit, or undefined when either is missing or the limit is not positive.
export function usageRatio(value, limit) {
  if (typeof value !== "number" || typeof limit !== "number" || !Number.isFinite(value) || !(limit > 0)) return undefined;
  return value / limit;
}

// usageSeverity: "normal" under 75% of the limit, "warning" from 75% and "danger" from 90%.
export function usageSeverity(ratio) {
  if (typeof ratio !== "number") return "normal";
  return ratio >= 0.9 ? "danger" : ratio >= 0.75 ? "warning" : "normal";
}

// formatPercent rounds down, so 75% on screen always means the warning state. The 1e-9 absorbs float error, which
// puts an exact ratio just under its own percent (0.29 * 100 is 28.999999999999996): 0.29 shows 29%, and 0.7499
// still shows 74% (#2025, #2030).
export function formatPercent(ratio) {
  return `${Math.floor(ratio * 100 + 1e-9)}%`;
}

// formatCores: two decimals under one core, one from there on ("0.42", "3.4", "2").
export function formatCores(cores) {
  return String(Number(cores.toFixed(Math.abs(cores) < 1 ? 2 : 1)));
}

// cpuLimitCores is cpu.max as cores (quota / period), or undefined when it is not a set limit.
export function cpuLimitCores(cpuMax) {
  if (cpuMax?.state !== "set" || typeof cpuMax.quotaMicros !== "number" || typeof cpuMax.periodMicros !== "number") return undefined;
  return usageRatio(cpuMax.quotaMicros, cpuMax.periodMicros);
}

// cpuRate is the cores in use between two reads: Δ usageUsec / Δt, with each read's at in milliseconds of the
// browser's monotonic clock. A counter that went backwards (the cgroup was recreated) or a read under
// minRateIntervalMs after the previous one gives no rate.
export function cpuRate(previous, next) {
  if (typeof previous?.usageUsec !== "number" || typeof next?.usageUsec !== "number") return undefined;
  const elapsedMs = next.at - previous.at;
  if (!(elapsedMs >= minRateIntervalMs) || next.usageUsec < previous.usageUsec) return undefined;
  return (next.usageUsec - previous.usageUsec) / (elapsedMs * 1000);
}

const setNumber = value => value?.state === "set" && typeof value.value === "number" ? value.value : undefined;
const keep = (trend, value) => [...trend, value].slice(-trendLength);

// emptyUsage is the sampling state before the first read.
export function emptyUsage() {
  return { previous: undefined, cores: undefined, memory: [], cpu: [] };
}

// advanceUsage folds one successful read of …/cgroup, taken at `at`, into the sampling state: the previous CPU
// sample, the current rate and the memory and CPU trends. A missing cgroup clears it. A read too soon after the
// previous one keeps the previous sample and the rate it had; a counter reset starts measuring again.
export function advanceUsage(usage, detail, at) {
  if (!detail?.exists) return emptyUsage();
  const memory = setNumber(detail.live?.memory?.current);
  const usageUsec = setNumber(detail.live?.cpu?.usageUsec);
  const next = { ...usage, memory: memory === undefined ? usage.memory : keep(usage.memory, memory) };
  if (usageUsec === undefined) return { ...next, previous: undefined, cores: undefined };
  const sample = { usageUsec, at };
  const previous = usage.previous;
  if (!previous || usageUsec < previous.usageUsec) return { ...next, previous: sample, cores: undefined };
  const cores = cpuRate(previous, sample);
  if (cores === undefined) return next;
  return { ...next, previous: sample, cores, cpu: keep(usage.cpu, cores) };
}

function unsetLimit(limit) {
  if (limit?.state === "max") return NO_LIMIT;
  if (limit?.state === "unreadable") return "Limit unreadable";
  return "Limit not available";
}

// A Usage row: "meter" with a ratio against a set limit, "figure" for a value with no limit to draw against,
// "measuring" for CPU before two reads, and "unset" when the value itself is absent or unreadable.
// A meter row also carries its percentage and "used of limit" on their own, for the cell page's Status row (#2030).
function row(value, limit, unit, label, amounts = label) {
  const ratio = usageRatio(value, limit);
  if (ratio !== undefined) {
    const severity = usageSeverity(ratio);
    const percent = formatPercent(ratio);
    return { kind: "meter", ratio, severity, percent, amounts: amounts(value, limit), figure: `${unit(value, limit)} · ${percent}`, valueText: `${label(value, limit)}, ${percent}` };
  }
  return { kind: "figure", figure: unit(value) };
}

// formatBytesOf is "1.63 of 2 GiB": the unit once when both amounts share it, else "512 MiB of 2 GiB".
export function formatBytesOf(value, limit) {
  const used = formatBytes(value), max = formatBytes(limit);
  const [amount, unit] = used.split(" ");
  return max.endsWith(` ${unit}`) ? `${amount} of ${max}` : `${used} of ${max}`;
}

// memoryUsageRow: memory.current against memory.max.
export function memoryUsageRow(memory) {
  const current = memory?.current;
  if (setNumber(current) === undefined) return { kind: "unset", figure: formatCgroupValue(current, "bytes").text };
  const limit = setNumber(memory?.max);
  const result = row(current.value, limit,
    (value, max) => max === undefined ? formatBytes(value) : `${formatBytes(value)} / ${formatBytes(max)}`,
    (value, max) => `${formatBytes(value)} of ${formatBytes(max)}`, formatBytesOf);
  return result.kind === "meter" ? result : { ...result, note: unsetLimit(memory?.max) };
}

// cpuUsageRow: the measured rate in cores against cpu.max. cores is undefined until two reads exist.
export function cpuUsageRow(cpu, cores) {
  if (setNumber(cpu?.usageUsec) === undefined) return { kind: "unset", figure: formatCgroupValue(cpu?.usageUsec, "usec").text };
  const limit = cpuLimitCores(cpu?.max);
  const note = limit === undefined ? unsetLimit(cpu?.max) : undefined;
  if (typeof cores !== "number") return { kind: "measuring", figure: MEASURING, limited: limit !== undefined, note };
  const result = row(cores, limit,
    (value, max) => max === undefined ? `${formatCores(value)} CPU` : `${formatCores(value)} / ${formatCores(max)} CPU`,
    (value, max) => `${formatCores(value)} of ${formatCores(max)} CPU`);
  return result.kind === "meter" ? result : { ...result, note };
}

// pidsUsageRow: pids.current against pids.max, the shape of memoryUsageRow (#2030). The Status row uses it, and the
// Cgroup section's rows of #2031.
export function pidsUsageRow(pids) {
  const current = pids?.current;
  if (setNumber(current) === undefined) return { kind: "unset", figure: formatCgroupValue(current).text };
  const result = row(current.value, setNumber(pids?.max),
    (value, max) => max === undefined ? String(value) : `${value} / ${max}`,
    (value, max) => `${value} of ${max}`);
  return result.kind === "meter" ? result : { ...result, note: unsetLimit(pids?.max) };
}

// memoryPeak is memory.peak as bytes ("16.9 GiB"), or undefined when the kernel reports none.
export function memoryPeak(memory) {
  const peak = setNumber(memory?.peak);
  return peak === undefined ? undefined : formatBytes(peak);
}

// oomKills is memory.events' oom_kill count, or undefined when it is not reported.
export function oomKills(memory) {
  return setNumber(memory?.oomKill);
}

// hasNoProcesses: the cgroup is gone, or present with no process in it (cgroup.events populated 0). Its usage figures
// then read NO_PROCESSES rather than a zero.
export function hasNoProcesses(detail) {
  if (!detail?.exists) return true;
  const populated = detail.live?.populated;
  return populated?.state === "set" && populated.value === 0;
}
