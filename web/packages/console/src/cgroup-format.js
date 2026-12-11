// Formatting for the Cgroup detail panel (issue #1410). Every unset state has
// its own label so an unreported value never renders as 0 or as No limit.
// NO_LIMIT is the one wording of a kernel `max`: in the rows, the Usage block and the collapsed line (#2031).
export const NO_LIMIT = "No limit";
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
  if (value.state === "max") return NO_LIMIT;
  return undefined;
}

// formatDuration renders seconds in two units at most, rounded down: "42 s", "12 min 5 s", "1 h 24 min", "2 d 3 h".
// A zero second unit is left out ("12 min"), and a time under a second reads "under 1 s", never "0 s".
export function formatDuration(seconds) {
  if (!(seconds > 0)) return "0 s";
  if (seconds < 1) return "under 1 s";
  const total = Math.floor(seconds);
  const steps = [["d", 86400], ["h", 3600], ["min", 60], ["s", 1]];
  const first = steps.findIndex(([, size]) => total >= size);
  const [unit, size] = steps[first];
  const major = Math.floor(total / size);
  if (unit === "s") return `${major} s`;
  const [minorUnit, minorSize] = steps[first + 1];
  const minor = Math.floor((total - major * size) / minorSize);
  return minor ? `${major} ${unit} ${minor} ${minorUnit}` : `${major} ${unit}`;
}

// formatCgroupValue renders a CgroupValue as { text, raw }. kind is "bytes",
// "count", "weight" or "usec" (a duration).
export function formatCgroupValue(value, kind = "count") {
  const unset = unsetLabel(value);
  if (unset) return { text: unset, raw: value?.raw };
  if (typeof value.value !== "number") return { text: value.raw || NOT_AVAILABLE, raw: value.raw };
  const n = value.value;
  if (kind === "bytes") return { text: formatBytes(n), raw: value.raw };
  if (kind === "weight") return { text: n === 100 ? "100 (default)" : String(n), raw: value.raw };
  if (kind === "usec") return { text: formatDuration(n / 1e6), raw: value.raw };
  return { text: String(n), raw: value.raw };
}

// formatCPUMax renders cpu.max as a core count ("0.5 CPU", "2 CPU") or No limit.
export function formatCPUMax(cpuMax) {
  const unset = unsetLabel(cpuMax);
  if (unset) return { text: unset, raw: cpuMax?.raw };
  if (typeof cpuMax.quotaMicros !== "number" || typeof cpuMax.periodMicros !== "number" || cpuMax.periodMicros <= 0) {
    return { text: cpuMax.raw || NOT_AVAILABLE, raw: cpuMax.raw };
  }
  const cores = cpuMax.quotaMicros / cpuMax.periodMicros;
  return { text: `${Number(cores.toFixed(2))} CPU`, raw: cpuMax.raw };
}

export function formatCgroupList(list) {
  const unset = unsetLabel(list);
  if (unset) return unset;
  return list.values?.length ? list.values.join(" ") : "None";
}

export const NO_DEVICE_LIMITS = "No device limits";

// formatIOLimit renders one io.max limit: a byte rate ("50 MiB/s") or an operation rate, No limit for max, and the
// raw text for anything else. An unlisted key is the kernel default, max.
function formatIOLimit(value, rate) {
  if (value === undefined || value === "max") return NO_LIMIT;
  const n = Number(value);
  if (!/^\d+$/.test(value) || !Number.isSafeInteger(n)) return value;
  return rate ? `${formatBytes(n)}/s` : String(n);
}

// ioLimits is io.max as the rows of the IO table, one per device, or the message that replaces the table: an unset
// label, or No device limits when the file has no entry.
export function ioLimits(io) {
  const unset = unsetLabel(io);
  if (unset) return { message: unset };
  if (!io.entries?.length) return { message: NO_DEVICE_LIMITS };
  return { rows: io.entries.map(({ device, limits = {} }) => ({
    device, read: formatIOLimit(limits.rbps, true), write: formatIOLimit(limits.wbps, true),
    readIOPS: formatIOLimit(limits.riops, false), writeIOPS: formatIOLimit(limits.wiops, false),
  })) };
}

const sources = { container: "Container spec", "space-default": "Inherited space default" };

// formatDeclared renders a container spec.resources entry.
export function formatDeclared(entry) {
  if (!entry || entry.source === "unset" || typeof entry.value !== "number") return { text: NOT_SET, source: NOT_SET };
  const text = entry.field === "memoryLimitBytes" ? formatBytes(entry.value) : String(entry.value);
  return { text, source: sources[entry.source] ?? entry.source };
}

// declaredLimit folds a container's declared value for field (memoryLimitBytes, cpuShares or pidsLimit) into the row
// of the live value it describes (#2031):
//   equal              "2 GiB · container spec"
//   different          "2 GiB live · 1 GiB declared (container spec)", differs
//   not declared       "2 GiB · not declared"
//   CPU shares         "100 (default) · declared 1024 shares (container spec)": shares and cpu.weight are different
//                      units, so they are never compared
//   no cgroup          live null: "1 GiB declared (container spec)", or "Not declared"
// A live value that is absent or unreadable keeps its label and is never compared either.
// The kernel stores memory.max in whole pages and reads it back rounded down, so a declared 1000000000 reads back as
// 999997440 on 4 KiB pages. A live byte limit up to pageRoundingBytes under the declared one is equal: 64 KiB covers
// the largest arm64 page size.
const declaredKinds = { memoryLimitBytes: "bytes", cpuShares: "weight", pidsLimit: "count" };
const pageRoundingBytes = 64 * 1024;
const sameLimit = (kind, declared, live) =>
  kind === "bytes" ? declared - live >= 0 && declared - live < pageRoundingBytes : live === declared;
export function declaredLimit(field, entry, live) {
  const declared = entry && entry.source !== "unset" && typeof entry.value === "number" ? entry.value : undefined;
  const source = declared === undefined ? "" : (sources[entry.source] ?? entry.source).toLowerCase();
  const kind = declaredKinds[field] ?? "count";
  const amount = declared === undefined ? "" : kind === "bytes" ? formatBytes(declared) : kind === "weight" ? `${declared} shares` : String(declared);
  if (live === null) return { text: declared === undefined ? "Not declared" : `${amount} declared (${source})`, differs: false };
  const text = formatCgroupValue(live, kind).text;
  if (declared === undefined) return { text: `${text} · not declared`, differs: false };
  if (kind === "weight" || !["set", "max"].includes(live?.state)) return { text: `${text} · declared ${amount} (${source})`, differs: false };
  if (live.state === "set" && sameLimit(kind, declared, live.value)) return { text: `${text} · ${source}`, differs: false };
  return { text: `${text} live · ${amount} declared (${source})`, differs: true };
}

// The Usage block (#2021): a meter per resource when it has a limit, the figure alone when it has none.
// The console never invents a denominator, and a CPU rate needs two reads.
export const MEASURING = "Measuring…";
// What a usage figure says for a cgroup with no processes in it, or no cgroup at all (#2030): never "0 B".
export const NO_PROCESSES = "No processes";
// The last trendLength samples draw each row's trend line, from minTrendPoints samples on (#2031): two or three
// points say nothing about a trend.
export const trendLength = 60;
export const minTrendPoints = 6;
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
// A meter row's figure is its percentage alone, with "used of limit" as its amounts (#2031); a figure row's figure is
// the value, with what its limit is as its note.
function row(value, limit, unit, label, amounts = label) {
  const ratio = usageRatio(value, limit);
  if (ratio !== undefined) {
    const severity = usageSeverity(ratio);
    const percent = formatPercent(ratio);
    return { kind: "meter", ratio, severity, percent, amounts: amounts(value, limit), valueText: `${label(value, limit)}, ${percent}` };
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
  const result = row(current.value, limit, formatBytes, (value, max) => `${formatBytes(value)} of ${formatBytes(max)}`, formatBytesOf);
  return result.kind === "meter" ? result : { ...result, note: unsetLimit(memory?.max) };
}

// cpuUsageRow: the measured rate in cores against cpu.max. cores is undefined until two reads exist.
export function cpuUsageRow(cpu, cores) {
  if (setNumber(cpu?.usageUsec) === undefined) return { kind: "unset", figure: formatCgroupValue(cpu?.usageUsec, "usec").text };
  const limit = cpuLimitCores(cpu?.max);
  const note = limit === undefined ? unsetLimit(cpu?.max) : undefined;
  if (typeof cores !== "number") return { kind: "measuring", figure: MEASURING, limited: limit !== undefined, note };
  const result = row(cores, limit, value => `${formatCores(value)} CPU`, (value, max) => `${formatCores(value)} of ${formatCores(max)} CPU`);
  return result.kind === "meter" ? result : { ...result, note };
}

// pidsUsageRow: pids.current against pids.max, the shape of memoryUsageRow (#2030). The Status row uses it, and the
// Cgroup section's rows of #2031.
export function pidsUsageRow(pids) {
  const current = pids?.current;
  if (setNumber(current) === undefined) return { kind: "unset", figure: formatCgroupValue(current).text };
  const result = row(current.value, setNumber(pids?.max), String, (value, max) => `${value} of ${max}`);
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

// trendCaption states the window the trend lines cover, from the number of samples and the poll interval.
export function trendCaption(samples = trendLength, pollMs = 5000) {
  const seconds = Math.round(samples * pollMs / 1000);
  const span = seconds % 60 === 0 ? `${seconds / 60 === 1 ? "minute" : `${seconds / 60} minutes`}` : `${seconds} seconds`;
  return `Trend: the last ${span} on this page.`;
}

const severityWords = { warning: "Near limit", danger: "At limit" };
const worse = (a, b) => (a === "danger" || b === "danger" ? "danger" : a === "warning" || b === "warning" ? "warning" : "normal");
const plural = (count, noun) => `${count} ${noun}${count === 1 ? "" : "s"}`;
const bytesValue = value => formatCgroupValue(value, "bytes").text;

// summarizeCgroup is the collapsed line of the Cgroup section (#2031, table E). usage carries the CPU rate, which needs
// two reads: before them the CPU part is left out, never 0.
//   limits set        "Near limit · memory 1.63 of 2 GiB · 0.42 of 2 CPU · 212 of 256 PIDs": the worst state first,
//                     left out when all are normal
//   some or none      each part alone without its limit ("memory 2.64 GiB"), and " · no limits" when none of the three
//                     has one
//   OOM kills         " · N OOM kills" after the memory part
//   no processes      "No processes · limits: memory 2 GiB · 2 CPU · 256 PIDs", or "No processes · no limits"
//   not ready         "Not ready · " in front
//   no cgroup         "Cgroup not present"
export function summarizeCgroup(detail, usage) {
  if (!detail?.exists) return "Cgroup not present";
  const live = detail.live ?? {};
  const parts = detail.ready === false ? ["Not ready"] : [];
  const noLimits = live.memory?.max?.state === "max" && live.cpu?.max?.state === "max" && live.pids?.max?.state === "max";
  if (hasNoProcesses(detail)) {
    const limits = [
      live.memory?.max?.state === "set" && `memory ${bytesValue(live.memory.max)}`,
      live.cpu?.max?.state === "set" && formatCPUMax(live.cpu.max).text,
      typeof setNumber(live.pids?.max) === "number" && plural(live.pids.max.value, "PID"),
    ].filter(Boolean);
    parts.push("No processes");
    if (limits.length) parts.push(`limits: ${limits.join(" · ")}`);
    else if (noLimits) parts.push("no limits");
    return parts.join(" · ");
  }
  const memory = memoryUsageRow(live.memory), cpu = cpuUsageRow(live.cpu, usage?.cores), pids = pidsUsageRow(live.pids);
  const severity = [memory, cpu, pids].reduce((all, row) => row.kind === "meter" ? worse(all, row.severity) : all, "normal");
  if (severity !== "normal") parts.push(severityWords[severity]);
  if (memory.kind === "meter") parts.push(`memory ${memory.amounts}`);
  else if (memory.kind === "figure") parts.push(`memory ${memory.figure}`);
  const kills = oomKills(live.memory);
  if (kills) parts.push(plural(kills, "OOM kill"));
  if (cpu.kind === "meter") parts.push(cpu.amounts);
  else if (cpu.kind === "figure") parts.push(cpu.figure);
  if (pids.kind === "meter") parts.push(`${pids.amounts} PIDs`);
  else if (pids.kind === "figure") parts.push(plural(live.pids.current.value, "PID"));
  if (noLimits) parts.push("no limits");
  return parts.join(" · ");
}

// kernelValues lists each file the section reads with its raw value, for Cgroup internals (#2031). A value with no
// raw text keeps its unset label.
export function kernelValues(live) {
  const raw = value => value?.raw !== undefined && value.raw !== "" ? value.raw : unsetLabel(value) ?? "";
  const memory = live?.memory, cpu = live?.cpu, pids = live?.pids;
  const files = [
    ["cgroup.controllers", live?.controllers?.values?.join(" ") ?? unsetLabel(live?.controllers) ?? ""],
    ["cgroup.subtree_control", live?.subtreeControl?.values?.join(" ") ?? unsetLabel(live?.subtreeControl) ?? ""],
    ["cgroup.events populated", raw(live?.populated)],
    ["memory.max", raw(memory?.max)], ["memory.high", raw(memory?.high)], ["memory.swap.max", raw(memory?.swapMax)],
    ["memory.current", raw(memory?.current)], ["memory.peak", raw(memory?.peak)],
    ["memory.events oom", raw(memory?.oom)], ["memory.events oom_kill", raw(memory?.oomKill)],
    ["cpu.max", raw(cpu?.max)], ["cpu.weight", raw(cpu?.weight)],
    ["cpu.stat usage_usec", raw(cpu?.usageUsec)], ["cpu.stat user_usec", raw(cpu?.userUsec)], ["cpu.stat system_usec", raw(cpu?.systemUsec)],
    ["pids.max", raw(pids?.max)], ["pids.current", raw(pids?.current)],
  ];
  const io = live?.io;
  if (io?.entries?.length) for (const entry of io.entries) files.push([`io.max ${entry.device}`, Object.entries(entry.limits ?? {}).map(([k, v]) => `${k}=${v}`).join(" ")]);
  else files.push(["io.max", unsetLabel(io) ?? "(empty)"]);
  return files.map(([file, value]) => ({ file, value }));
}
