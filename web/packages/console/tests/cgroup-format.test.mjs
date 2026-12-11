import assert from "node:assert/strict";
import test from "node:test";
import {
  MEASURING, NOT_AVAILABLE, NOT_SET, UNREADABLE, advanceUsage, cpuLimitCores, cpuRate, cpuUsageRow, emptyUsage, formatBytes, formatCPUMax, formatCgroupList, formatCgroupValue,
  formatCores, formatDeclared, ioLimits, formatPercent, formatDuration, declaredLimit, kernelValues, trendCaption, minTrendPoints, NO_DEVICE_LIMITS, memoryUsageRow, minRateIntervalMs, summarizeCgroup, trendLength, usageRatio, usageSeverity,
  NO_LIMIT, NO_PROCESSES, formatBytesOf, hasNoProcesses, memoryPeak, oomKills, pidsUsageRow,
} from "../src/cgroup-format.js";

test("kernel max renders as No limit, the one wording of max, keeping the raw value", () => {
  assert.equal(NO_LIMIT, "No limit");
  assert.deepEqual(formatCgroupValue({ state: "max", raw: "max" }, "bytes"), { text: NO_LIMIT, raw: "max" });
  assert.equal(formatCPUMax({ state: "max", raw: "max 100000", periodMicros: 100000 }).text, NO_LIMIT);
});

test("absent interface files render as Not available, never 0 or Unlimited", () => {
  for (const value of [{ state: "absent" }, undefined]) {
    const text = formatCgroupValue(value, "bytes").text;
    assert.equal(text, NOT_AVAILABLE);
    assert.notEqual(text, "0 B");
  }
  assert.equal(formatCPUMax({ state: "absent" }).text, NOT_AVAILABLE);
  assert.equal(formatCgroupList({ state: "absent" }), NOT_AVAILABLE);
  assert.deepEqual(ioLimits({ state: "absent" }), { message: NOT_AVAILABLE });
  assert.deepEqual(ioLimits({ state: "unreadable" }), { message: UNREADABLE });
});

test("a reported 0 stays 0", () => {
  assert.equal(formatCgroupValue({ state: "set", raw: "0", value: 0 }).text, "0");
});

test("human-readable units", () => {
  assert.equal(formatBytes(512), "512 B");
  assert.equal(formatBytes(536870912), "512 MiB");
  assert.equal(formatBytes(1610612736), "1.5 GiB");
  assert.equal(formatCPUMax({ state: "set", raw: "50000 100000", quotaMicros: 50000, periodMicros: 100000 }).text, "0.5 CPU");
  assert.equal(formatCgroupValue({ state: "set", raw: "100", value: 100 }, "weight").text, "100 (default)");
  assert.equal(formatCgroupValue({ state: "set", raw: "200", value: 200 }, "weight").text, "200");
});

test("cpu.max reads as cores, without the percentage", () => {
  const cpuMax = (quota, period = 100000) => ({ state: "set", raw: `${quota} ${period}`, quotaMicros: quota, periodMicros: period });
  assert.equal(formatCPUMax(cpuMax(200000)).text, "2 CPU");
  assert.equal(formatCPUMax(cpuMax(50000)).text, "0.5 CPU");
  assert.equal(formatCPUMax({ state: "max", raw: "max 100000" }).text, "No limit");
});

test("CPU time reads as a duration in two units at most, rounded down", () => {
  assert.equal(formatDuration(42), "42 s");
  assert.equal(formatDuration(725), "12 min 5 s");
  assert.equal(formatDuration(5040), "1 h 24 min");
  assert.equal(formatDuration(183600), "2 d 3 h");
  // The unit boundaries: 60 s, 60 min, 24 h.
  assert.equal(formatDuration(59.9), "59 s");
  assert.equal(formatDuration(60), "1 min");
  assert.equal(formatDuration(3599), "59 min 59 s");
  assert.equal(formatDuration(3600), "1 h");
  assert.equal(formatDuration(86399), "23 h 59 min");
  assert.equal(formatDuration(86400), "1 d");
  assert.equal(formatDuration(0), "0 s");
  assert.equal(formatDuration(0.4), "under 1 s");
  assert.equal(formatCgroupValue({ state: "set", raw: "5038017140", value: 5038017140 }, "usec").text, "1 h 23 min");
});

test("io.max is a table of device rows with formatted rates, or the message in its place", () => {
  assert.deepEqual(ioLimits({ state: "set", entries: [] }), { message: NO_DEVICE_LIMITS });
  assert.equal(NO_DEVICE_LIMITS, "No device limits");
  assert.deepEqual(ioLimits({ state: "set", entries: [{ device: "259:0", limits: { rbps: "max", wbps: "52428800", riops: "max", wiops: "max" } }] }),
    { rows: [{ device: "259:0", read: NO_LIMIT, write: "50 MiB/s", readIOPS: NO_LIMIT, writeIOPS: NO_LIMIT }] });
  assert.deepEqual(ioLimits({ state: "set", entries: [{ device: "8:0", limits: { rbps: "1048576", riops: "300" } }] }).rows[0],
    { device: "8:0", read: "1 MiB/s", write: NO_LIMIT, readIOPS: "300", writeIOPS: NO_LIMIT });
});

test("declared resources label their source or Not set", () => {
  assert.deepEqual(formatDeclared({ field: "memoryLimitBytes", source: "unset" }), { text: NOT_SET, source: NOT_SET });
  assert.deepEqual(formatDeclared({ field: "memoryLimitBytes", value: 1073741824, source: "space-default" }), { text: "1 GiB", source: "Inherited space default" });
  assert.deepEqual(formatDeclared({ field: "pidsLimit", value: 64, source: "container" }), { text: "64", source: "Container spec" });
});

test("the collapsed Cgroup line follows table E", () => {
  const set = value => ({ state: "set", raw: String(value), value });
  const max = { state: "max", raw: "max" };
  const twoCPU = { state: "set", raw: "200000 100000", quotaMicros: 200000, periodMicros: 100000 };
  const GiB = 1024 * 1024 * 1024;
  const live = ({ current = set(1.63 * GiB), memoryMax = set(2 * GiB), cpuMax = twoCPU, pids = set(212), pidsMax = set(256), oomKill = set(0), populated = set(1) } = {}) => ({
    populated, memory: { current, max: memoryMax, oomKill }, cpu: { max: cpuMax, usageUsec: set(1) }, pids: { current: pids, max: pidsMax },
  });
  const cell = (values, extra = {}) => ({ exists: true, ready: true, live: values, ...extra });
  // Limits set: the worst state first, then each part against its limit.
  assert.equal(summarizeCgroup(cell(live()), { cores: 0.42 }), "Near limit · memory 1.63 of 2 GiB · 0.42 of 2 CPU · 212 of 256 PIDs");
  assert.equal(summarizeCgroup(cell(live({ pids: set(251) })), { cores: 0.42 }), "At limit · memory 1.63 of 2 GiB · 0.42 of 2 CPU · 251 of 256 PIDs");
  // All normal: no state word.
  assert.equal(summarizeCgroup(cell(live({ current: set(GiB / 2), pids: set(12) })), { cores: 0.42 }), "memory 512 MiB of 2 GiB · 0.42 of 2 CPU · 12 of 256 PIDs");
  // Before two reads the CPU part is left out, never 0.
  assert.equal(summarizeCgroup(cell(live({ current: set(GiB / 2), pids: set(12) })), undefined), "memory 512 MiB of 2 GiB · 12 of 256 PIDs");
  // Some limits: each part alone without its limit.
  assert.equal(summarizeCgroup(cell(live({ memoryMax: max, pids: set(12) })), { cores: 0.42 }), "memory 1.63 GiB · 0.42 of 2 CPU · 12 of 256 PIDs");
  // No limits at all: " · no limits" at the end.
  assert.equal(summarizeCgroup(cell(live({ current: set(2.64 * GiB), memoryMax: max, cpuMax: { state: "max", raw: "max 100000" }, pids: set(46), pidsMax: max })), { cores: 0.42 }),
    "memory 2.64 GiB · 0.42 CPU · 46 PIDs · no limits");
  assert.equal(summarizeCgroup(cell(live({ memoryMax: max, cpuMax: { state: "max" }, pids: set(1), pidsMax: max })), undefined), "memory 1.63 GiB · 1 PID · no limits");
  // OOM kills above zero follow the memory part.
  assert.equal(summarizeCgroup(cell(live({ current: set(GiB / 2), pids: set(12), oomKill: set(3) })), { cores: 0.42 }), "memory 512 MiB of 2 GiB · 3 OOM kills · 0.42 of 2 CPU · 12 of 256 PIDs");
  assert.equal(summarizeCgroup(cell(live({ current: set(GiB / 2), pids: set(12), oomKill: set(1) })), undefined), "memory 512 MiB of 2 GiB · 1 OOM kill · 12 of 256 PIDs");
  // No processes: the limits alone, or no limits.
  assert.equal(summarizeCgroup(cell(live({ populated: set(0) })), { cores: 0 }), "No processes · limits: memory 2 GiB · 2 CPU · 256 PIDs");
  assert.equal(summarizeCgroup(cell(live({ populated: set(0), cpuMax: { state: "max" } })), undefined), "No processes · limits: memory 2 GiB · 256 PIDs");
  assert.equal(summarizeCgroup(cell(live({ populated: set(0), memoryMax: max, cpuMax: { state: "max" }, pidsMax: max })), undefined), "No processes · no limits");
  // Not ready: in front.
  assert.equal(summarizeCgroup(cell(live({ current: set(GiB / 2), pids: set(12) }), { ready: false }), undefined), "Not ready · memory 512 MiB of 2 GiB · 12 of 256 PIDs");
  assert.equal(summarizeCgroup(cell(live({ populated: set(0), memoryMax: max, cpuMax: { state: "max" }, pidsMax: max }), { ready: false }), undefined), "Not ready · No processes · no limits");
  // An absent value is left out rather than shown as 0 or as "Not available".
  assert.equal(summarizeCgroup(cell({ memory: { current: { state: "absent" }, max: set(GiB) } }), undefined), "");
  assert.equal(summarizeCgroup({ exists: false, ready: false }), "Cgroup not present");
  assert.equal(summarizeCgroup(undefined), "Cgroup not present");
});

test("a declared value joins the row of the live limit it describes", () => {
  const set = value => ({ state: "set", raw: String(value), value });
  const GiB = 1024 * 1024 * 1024;
  const container = (field, value) => ({ field, value, source: "container" });
  // Equal: the value and its source.
  assert.deepEqual(declaredLimit("memoryLimitBytes", container("memoryLimitBytes", 2 * GiB), set(2 * GiB)), { text: "2 GiB · container spec", differs: false });
  assert.deepEqual(declaredLimit("pidsLimit", { field: "pidsLimit", value: 64, source: "space-default" }, set(64)), { text: "64 · inherited space default", differs: false });
  // The kernel keeps memory.max in whole pages: a live value rounded down to a 4 KiB or 64 KiB page is equal.
  assert.deepEqual(declaredLimit("memoryLimitBytes", container("memoryLimitBytes", 1000000000), set(999997440)), { text: "954 MiB · container spec", differs: false });
  assert.deepEqual(declaredLimit("memoryLimitBytes", container("memoryLimitBytes", 1000000000), set(999948288)), { text: "954 MiB · container spec", differs: false });
  // A page or more under, or anything over, differs. PIDs are not rounded.
  assert.equal(declaredLimit("memoryLimitBytes", container("memoryLimitBytes", 1000000000), set(1000000000 - 65536)).differs, true);
  assert.equal(declaredLimit("memoryLimitBytes", container("memoryLimitBytes", 1000000000), set(1000000000 + 4096)).differs, true);
  assert.equal(declaredLimit("pidsLimit", container("pidsLimit", 64), set(63)).differs, true);
  // Different: live first, then declared, marked.
  assert.deepEqual(declaredLimit("memoryLimitBytes", container("memoryLimitBytes", GiB), set(2 * GiB)), { text: "2 GiB live · 1 GiB declared (container spec)", differs: true });
  assert.deepEqual(declaredLimit("memoryLimitBytes", { field: "memoryLimitBytes", value: 512 * 1024 * 1024, source: "space-default" }, { state: "max", raw: "max" }),
    { text: "No limit live · 512 MiB declared (inherited space default)", differs: true });
  assert.deepEqual(declaredLimit("pidsLimit", container("pidsLimit", 64), set(128)), { text: "128 live · 64 declared (container spec)", differs: true });
  // Not declared.
  assert.deepEqual(declaredLimit("memoryLimitBytes", { field: "memoryLimitBytes", source: "unset" }, set(2 * GiB)), { text: "2 GiB · not declared", differs: false });
  assert.deepEqual(declaredLimit("pidsLimit", undefined, set(256)), { text: "256 · not declared", differs: false });
  // CPU shares and cpu.weight are different units: both shown, never compared.
  assert.deepEqual(declaredLimit("cpuShares", container("cpuShares", 1024), set(100)), { text: "100 (default) · declared 1024 shares (container spec)", differs: false });
  assert.deepEqual(declaredLimit("cpuShares", container("cpuShares", 100), set(4)), { text: "4 · declared 100 shares (container spec)", differs: false });
  // A live value that cannot be read is not compared.
  assert.deepEqual(declaredLimit("pidsLimit", container("pidsLimit", 64), { state: "unreadable" }), { text: `${UNREADABLE} · declared 64 (container spec)`, differs: false });
  // Cgroup not present: the declared value and its source alone.
  assert.deepEqual(declaredLimit("memoryLimitBytes", container("memoryLimitBytes", GiB), null), { text: "1 GiB declared (container spec)", differs: false });
  assert.deepEqual(declaredLimit("cpuShares", { field: "cpuShares", source: "unset" }, null), { text: "Not declared", differs: false });
});

test("the trend caption states the window, and Cgroup internals list each file with its raw value", () => {
  assert.equal(trendCaption(60, 5000), "Trend: the last 5 minutes on this page.");
  assert.equal(trendCaption(12, 5000), "Trend: the last minute on this page.");
  assert.equal(trendCaption(6, 5000), "Trend: the last 30 seconds on this page.");
  assert.equal(minTrendPoints, 6);
  const values = kernelValues({
    controllers: { state: "set", values: ["cpu", "memory"] }, memory: { max: { state: "max", raw: "max" }, current: { state: "set", raw: "1024", value: 1024 }, peak: { state: "absent" } },
    cpu: { max: { state: "set", raw: "200000 100000", quotaMicros: 200000, periodMicros: 100000 } }, io: { state: "set", entries: [{ device: "259:0", limits: { rbps: "max", wbps: "52428800" } }] },
  });
  const byFile = Object.fromEntries(values.map(({ file, value }) => [file, value]));
  assert.equal(byFile["cgroup.controllers"], "cpu memory");
  assert.equal(byFile["memory.max"], "max");
  assert.equal(byFile["memory.current"], "1024");
  assert.equal(byFile["memory.peak"], NOT_AVAILABLE);
  assert.equal(byFile["cpu.max"], "200000 100000");
  assert.equal(byFile["io.max 259:0"], "rbps=max wbps=52428800");
  assert.equal(kernelValues({ io: { state: "set", entries: [] } }).at(-1).value, "(empty)");
});

// The Usage block (#2021).
const set = value => ({ state: "set", raw: String(value), value });
const MiB = 1024 * 1024;
const GiB = 1024 * MiB;

test("the ratio needs a value and a positive limit", () => {
  assert.equal(usageRatio(256, 1024), 0.25);
  assert.equal(usageRatio(1536, 1024), 1.5);
  for (const [value, limit] of [[undefined, 1024], [256, undefined], [256, 0], [256, -1], [Number.NaN, 1024]]) assert.equal(usageRatio(value, limit), undefined);
});

test("the percentage rounds down, so a shown 75% is always the warning state", () => {
  assert.equal(formatPercent(0.3047), "30%");
  assert.equal(formatPercent(0.7499), "74%");
  assert.equal(formatPercent(0.75), "75%");
  assert.equal(formatPercent(1.5), "150%");
  // Float error no longer shows an exact ratio one point low (#2025): 0.29 * 100 is 28.999999999999996.
  assert.equal(formatPercent(0.29), "29%");
  assert.equal(formatPercent(0.57), "57%");
  assert.equal(formatPercent(0.58), "58%");
  assert.equal(formatPercent(29 / 100), "29%");
  assert.equal(formatPercent(58 / 200), "29%");
  assert.equal(formatPercent(0), "0%");
});

test("an exact percent shows itself, and every shown percent still means at least that ratio", () => {
  // Against an exact integer floor over the ratios 0 to 1 in steps of 1/1000000: no difference.
  for (let i = 0; i <= 1_000_000; i++) {
    const shown = Number.parseInt(formatPercent(i / 1_000_000), 10);
    assert.equal(shown, Math.floor(i / 10_000), `ratio ${i / 1_000_000}`);
  }
});

test("severity changes at 75% and at 90%", () => {
  assert.equal(usageSeverity(0), "normal");
  assert.equal(usageSeverity(0.7499), "normal");
  assert.equal(usageSeverity(0.75), "warning");
  assert.equal(usageSeverity(0.8999), "warning");
  assert.equal(usageSeverity(0.9), "danger");
  assert.equal(usageSeverity(1.4), "danger");
  assert.equal(usageSeverity(undefined), "normal");
});

test("cores read with two decimals under one core and one from there on", () => {
  assert.equal(formatCores(0.4213), "0.42");
  assert.equal(formatCores(3.4123), "3.4");
  assert.equal(formatCores(2), "2");
  assert.equal(cpuLimitCores({ state: "set", raw: "200000 100000", quotaMicros: 200000, periodMicros: 100000 }), 2);
  assert.equal(cpuLimitCores({ state: "max", raw: "max 100000", periodMicros: 100000 }), undefined);
  assert.equal(cpuLimitCores({ state: "set", raw: "100 0", quotaMicros: 100, periodMicros: 0 }), undefined);
});

test("the CPU rate is the counter's change over the clock's", () => {
  // 2.1 s of CPU time in 5 s: 0.42 cores.
  assert.equal(cpuRate({ usageUsec: 10_000_000, at: 1_000 }, { usageUsec: 12_100_000, at: 6_000 }), 0.42);
  assert.equal(cpuRate({ usageUsec: 5, at: 0 }, { usageUsec: 5, at: 5_000 }), 0);
  // Exactly the minimum interval still counts; less does not.
  assert.equal(cpuRate({ usageUsec: 0, at: 0 }, { usageUsec: 1_000_000, at: minRateIntervalMs }), 1);
  assert.equal(cpuRate({ usageUsec: 0, at: 0 }, { usageUsec: 999_000, at: minRateIntervalMs - 1 }), undefined);
  // A counter that went backwards: the cgroup was recreated.
  assert.equal(cpuRate({ usageUsec: 12_000_000, at: 0 }, { usageUsec: 500, at: 5_000 }), undefined);
  assert.equal(cpuRate(undefined, { usageUsec: 1, at: 5_000 }), undefined);
});

const detail = (usageUsec, current = 300 * MiB) => ({ exists: true, live: { memory: { current: set(current) }, cpu: { usageUsec: set(usageUsec) } } });

test("sampling measures from the second read, resets on a counter that goes backwards and ignores a read too soon", () => {
  let usage = advanceUsage(emptyUsage(), detail(10_000_000), 1_000);
  assert.equal(usage.cores, undefined);
  assert.deepEqual(usage.cpu, []);
  assert.deepEqual(usage.memory, [300 * MiB]);
  usage = advanceUsage(usage, detail(12_100_000), 6_000);
  assert.equal(usage.cores, 0.42);
  assert.deepEqual(usage.cpu, [0.42]);
  // A read 400 ms later (a manual refresh) gives no rate and keeps the one shown; the next rate is over 5.4 s.
  usage = advanceUsage(usage, detail(12_200_000), 6_400);
  assert.equal(usage.cores, 0.42);
  assert.deepEqual(usage.previous, { usageUsec: 12_100_000, at: 6_000 });
  usage = advanceUsage(usage, detail(14_800_000), 11_400);
  assert.equal(Number(usage.cores.toFixed(3)), 0.5);
  // The cgroup was recreated: the counter starts again, and so does the measurement.
  usage = advanceUsage(usage, detail(200_000), 16_400);
  assert.equal(usage.cores, undefined);
  assert.equal(usage.cpu.length, 2);
  usage = advanceUsage(usage, detail(1_200_000), 21_400);
  assert.equal(usage.cores, 0.2);
  // An unreadable counter stops the measurement; a missing cgroup clears everything.
  usage = advanceUsage(usage, { exists: true, live: { cpu: { usageUsec: { state: "unreadable" } } } }, 26_400);
  assert.equal(usage.cores, undefined);
  assert.equal(usage.previous, undefined);
  assert.deepEqual(advanceUsage(usage, { exists: false }, 31_400), emptyUsage());
});

test("the trends keep the last 60 samples", () => {
  let usage = emptyUsage();
  for (let i = 0; i <= trendLength + 5; i++) usage = advanceUsage(usage, detail(i * 1_000_000, i), i * 5_000);
  assert.equal(usage.memory.length, trendLength);
  assert.equal(usage.memory[trendLength - 1], trendLength + 5);
  assert.equal(usage.cpu.length, trendLength);
});

test("each Usage row follows the state table", () => {
  // Limit set: a meter, with its percentage and "used of limit" on their own for the Status row (#2030).
  assert.deepEqual(memoryUsageRow({ current: set(312 * MiB), max: set(GiB) }), { kind: "meter", ratio: 312 / 1024, severity: "normal", percent: "30%", amounts: "312 MiB of 1 GiB", valueText: "312 MiB of 1 GiB, 30%" });
  const cpuMax = { state: "set", raw: "200000 100000", quotaMicros: 200000, periodMicros: 100000 };
  assert.deepEqual(cpuUsageRow({ max: cpuMax, usageUsec: set(1) }, 0.42), { kind: "meter", ratio: 0.21, severity: "normal", percent: "21%", amounts: "0.42 of 2 CPU", valueText: "0.42 of 2 CPU, 21%" });
  assert.equal(memoryUsageRow({ current: set(1.63 * GiB), max: set(2 * GiB) }).amounts, "1.63 of 2 GiB");
  assert.equal(memoryUsageRow({ current: set(800 * MiB), max: set(GiB) }).severity, "warning");
  assert.equal(cpuUsageRow({ max: cpuMax, usageUsec: set(1) }, 2.6).severity, "danger");
  // Limit is max: the figure, "No limit", no bar.
  assert.deepEqual(memoryUsageRow({ current: set(6.2 * GiB), max: { state: "max", raw: "max" } }), { kind: "figure", figure: "6.2 GiB", note: "No limit" });
  assert.deepEqual(cpuUsageRow({ max: { state: "max", raw: "max 100000", periodMicros: 100000 }, usageUsec: set(1) }, 3.4), { kind: "figure", figure: "3.4 CPU", note: "No limit" });
  // First read: Measuring…, never 0.
  assert.deepEqual(cpuUsageRow({ max: cpuMax, usageUsec: set(0) }, undefined), { kind: "measuring", figure: MEASURING, limited: true, note: undefined });
  assert.equal(cpuUsageRow({ max: { state: "max" }, usageUsec: set(0) }, undefined).note, "No limit");
  // Value absent or unreadable: today's labels, no bar.
  assert.deepEqual(memoryUsageRow({ current: { state: "absent" }, max: set(GiB) }), { kind: "unset", figure: NOT_AVAILABLE });
  assert.deepEqual(cpuUsageRow({ max: cpuMax, usageUsec: { state: "unreadable", raw: "" } }, 0.5), { kind: "unset", figure: UNREADABLE });
  // A value whose limit cannot be read is a figure, not a meter against an invented limit.
  assert.deepEqual(memoryUsageRow({ current: set(GiB), max: { state: "unreadable" } }), { kind: "figure", figure: "1 GiB", note: "Limit unreadable" });
  assert.equal(cpuUsageRow({ max: { state: "absent" }, usageUsec: set(1) }, 0.5).note, "Limit not available");
});

test("used of limit names the unit once when both amounts share it", () => {
  assert.equal(formatBytesOf(1.63 * GiB, 2 * GiB), "1.63 of 2 GiB");
  assert.equal(formatBytesOf(512 * MiB, 2 * GiB), "512 MiB of 2 GiB");
  assert.equal(formatBytesOf(100, 1024), "100 B of 1 KiB");
});

test("the PIDs row has the shape of the memory row", () => {
  // 29 of 100 is an exact ratio: it reads 29%, not 28% (#2025).
  assert.deepEqual(pidsUsageRow({ current: set(29), max: set(100) }), { kind: "meter", ratio: 0.29, severity: "normal", percent: "29%", amounts: "29 of 100", valueText: "29 of 100, 29%" });
  assert.equal(pidsUsageRow({ current: set(74), max: set(100) }).severity, "normal");
  assert.equal(pidsUsageRow({ current: set(75), max: set(100) }).severity, "warning");
  assert.equal(pidsUsageRow({ current: set(212), max: set(256) }).severity, "warning");
  assert.equal(pidsUsageRow({ current: set(90), max: set(100) }).severity, "danger");
  // max: the figure, no bar.
  assert.deepEqual(pidsUsageRow({ current: set(46), max: { state: "max", raw: "max" } }), { kind: "figure", figure: "46", note: NO_LIMIT });
  assert.equal(pidsUsageRow({ current: set(46), max: { state: "unreadable" } }).note, "Limit unreadable");
  // Absent or unreadable: today's labels.
  assert.deepEqual(pidsUsageRow({ current: { state: "absent" }, max: set(100) }), { kind: "unset", figure: NOT_AVAILABLE });
  assert.deepEqual(pidsUsageRow({ current: { state: "unreadable", raw: "" } }), { kind: "unset", figure: UNREADABLE });
  assert.deepEqual(pidsUsageRow(undefined), { kind: "unset", figure: NOT_AVAILABLE });
});

test("peak, OOM kills and an empty cgroup are read from the live values", () => {
  assert.equal(memoryPeak({ peak: set(16.9 * GiB) }), "16.9 GiB");
  assert.equal(memoryPeak({ peak: { state: "absent" } }), undefined);
  assert.equal(oomKills({ oomKill: set(3) }), 3);
  assert.equal(oomKills({ oomKill: { state: "unreadable" } }), undefined);
  assert.equal(oomKills(undefined), undefined);
  assert.equal(NO_PROCESSES, "No processes");
  assert.equal(hasNoProcesses({ exists: false }), true);
  assert.equal(hasNoProcesses(undefined), true);
  assert.equal(hasNoProcesses({ exists: true, live: { populated: set(0) } }), true);
  assert.equal(hasNoProcesses({ exists: true, live: { populated: set(1) } }), false);
  assert.equal(hasNoProcesses({ exists: true, live: { populated: { state: "unreadable" } } }), false);
});
