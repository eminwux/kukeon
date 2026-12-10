import assert from "node:assert/strict";
import test from "node:test";
import { ALL_REALMS, advanceUsageSummary, cellFigure, cellUsage, emptyUsageSummary, hostNote, readAtMs, tightestMark, usageCellKey, usageTotals } from "./usage.mjs";

const GiB = 1024 ** 3;
const MiB = 1024 ** 2;
const set = value => ({ state: "set", raw: String(value), value });
const scope = cell => ({ kind: "cell", realm: "default", space: "default", stack: "default", cell });
const key = cell => JSON.stringify(["default", "default", "default", cell]);
// A response read at second `s`, with the total and the cells given.
const summary = (s, { memory = 6.2 * GiB, cpuUsec = 0, host = { cpus: 16, memoryBytes: 31.3 * GiB, source: "host" }, cells = [] } = {}) => ({
  readAt: new Date(Date.UTC(2026, 11, 10, 9, 0, s)).toISOString(),
  host,
  total: { cgroupPath: "/kukeon", exists: true, memoryCurrent: set(memory), cpuUsageUsec: set(cpuUsec) },
  realms: [],
  cells,
});
const cell = (name, { memory = 312 * MiB, cpuUsec = 0, tightest, exists = true } = {}) => exists
  ? { scope: scope(name), exists, memoryCurrent: set(memory), cpuUsageUsec: set(cpuUsec), ...tightest ? { tightest } : {} }
  : { scope: scope(name), exists: false };
const fold = (...responses) => responses.reduce(advanceUsageSummary, emptyUsageSummary());

test("the strip is labelled All realms", () => {
  assert.equal(ALL_REALMS, "All realms");
});

test("readAt is the clock: milliseconds, or undefined when unparsable", () => {
  assert.equal(readAtMs({ readAt: "2026-12-10T09:00:00.123456Z" }), Date.UTC(2026, 11, 10, 9, 0, 0, 123));
  assert.equal(readAtMs({ readAt: "soon" }), undefined);
  assert.equal(readAtMs({}), undefined);
});

test("a response cell's key is the grid's tile key", () => {
  assert.equal(usageCellKey(scope("web")), key("web"));
});

test("the totals: memory against the host, and CPU measuring until a second response", () => {
  const first = usageTotals(fold(summary(0)));
  assert.equal(first.memory.figure, "6.2 GiB / 31.3 GiB · 19%");
  assert.equal(first.memory.severity, "normal");
  assert.equal(first.memory.valueText, "6.2 GiB of 31.3 GiB, 19%");
  assert.deepEqual(first.cpu, { figure: "Measuring…", severity: "normal", measuring: true });
  assert.equal(first.note, "of this host");
  // 34 CPU-seconds over 10 s: 3.4 cores of 16.
  const second = usageTotals(fold(summary(0), summary(10, { cpuUsec: 34e6 })));
  assert.equal(second.cpu.figure, "3.4 / 16 CPU · 21%");
  assert.equal(second.cpu.valueText, "3.4 of 16 CPU, 21%");
  assert.equal(second.cpuMax, 16);
  assert.equal(second.memoryMax, 31.3 * GiB);
});

test("the totals follow the severity thresholds", () => {
  const host = { cpus: 4, memoryBytes: 8 * GiB, source: "cgroup" };
  const totals = usageTotals(fold(summary(0, { host, memory: 6 * GiB }), summary(10, { host, memory: 7.5 * GiB, cpuUsec: 31e6 })));
  assert.equal(totals.memory.severity, "danger");
  assert.equal(totals.cpu.severity, "warning");
  assert.equal(totals.note, "of kukeond's limit");
});

test("without a host capacity the figure shows alone and no ratio is drawn", () => {
  const totals = usageTotals(fold(summary(0, { host: { source: "host" } }), summary(5, { host: { source: "host" }, cpuUsec: 2e6 })));
  assert.deepEqual(totals.memory, { figure: "6.2 GiB", severity: "normal" });
  assert.deepEqual(totals.cpu, { figure: "0.4 CPU", severity: "normal" });
});

test("a total that is not set has no item, and no response has no totals", () => {
  assert.equal(usageTotals(emptyUsageSummary()), undefined);
  const missing = { ...summary(0), total: { exists: false } };
  const totals = usageTotals(fold(missing));
  assert.equal(totals.memory, undefined);
  assert.equal(totals.cpu, undefined);
});

test("the note follows host.source", () => {
  assert.equal(hostNote("host"), "of this host");
  assert.equal(hostNote("cgroup"), "of kukeond's limit");
  assert.equal(hostNote(undefined), "");
});

test("the strip's trends keep the last 60 samples, CPU only once a rate exists", () => {
  const responses = Array.from({ length: 70 }, (_, i) => summary(i * 2, { memory: i * MiB, cpuUsec: i * 1e6 }));
  const state = fold(...responses);
  assert.equal(state.memory.length, 60);
  assert.equal(state.memory.at(-1), 69 * MiB);
  assert.equal(state.cpu.length, 60);
  assert.ok(state.cpu.every(cores => Math.abs(cores - 0.5) < 1e-9));
  assert.deepEqual(fold(summary(0)).cpu, []);
});

test("a response under a second after the latest keeps the rates' baseline", () => {
  const base = summary(0);
  const latest = summary(10, { cpuUsec: 10e6 });
  const soon = { ...summary(10, { cpuUsec: 10.5e6 }), readAt: "2026-12-10T09:00:10.500Z" };
  const state = fold(base, latest, soon);
  assert.equal(state.previous, base);
  assert.equal(state.current, soon);
  assert.ok(Math.abs(state.cores - 10.5 / 10.5) < 1e-9);
});

test("the per-cell rate is Δ cpuUsageUsec over Δ readAt, matched by scope", () => {
  const usage = cellUsage(fold(
    summary(0, { cells: [cell("web", { cpuUsec: 1e6 }), cell("db", { cpuUsec: 5e6 })] }),
    summary(5, { cells: [cell("db", { cpuUsec: 15e6 }), cell("web", { cpuUsec: 3e6 })] }),
  ));
  assert.equal(usage.get(key("web")).cores, 0.4);
  assert.equal(usage.get(key("web")).figure, "0.4 CPU · 312 MiB");
  assert.equal(usage.get(key("db")).figure, "2 CPU · 312 MiB");
});

test("on the first response a cell shows its memory alone, never a CPU figure", () => {
  const usage = cellUsage(fold(summary(0, { cells: [cell("web", { cpuUsec: 1e6 })] })));
  assert.equal(usage.get(key("web")).cores, undefined);
  assert.equal(usage.get(key("web")).figure, "312 MiB");
  // A cell new in the second response has no baseline yet, and a counter that went back has no rate.
  const later = cellUsage(fold(
    summary(0, { cells: [cell("web", { cpuUsec: 9e6 })] }),
    summary(5, { cells: [cell("web", { cpuUsec: 1e6 }), cell("new", { cpuUsec: 1e6 })] }),
  ));
  assert.equal(later.get(key("web")).figure, "312 MiB");
  assert.equal(later.get(key("new")).figure, "312 MiB");
});

test("a cell missing from the response, or whose cgroup does not exist, has no usage", () => {
  const usage = cellUsage(fold(summary(0, { cells: [cell("web"), cell("gone", { exists: false })] })));
  assert.deepEqual([...usage.keys()], [key("web")]);
  assert.equal(cellUsage(emptyUsageSummary()).size, 0);
});

test("the tightest container's mark: warning from 75%, danger from 90%, naming the container", () => {
  const tightest = (current, max = GiB) => ({ container: "build", memoryCurrent: set(current), memoryMax: set(max) });
  assert.equal(tightestMark(tightest(0.74 * GiB)), undefined);
  assert.deepEqual(tightestMark(tightest(0.75 * GiB)), { severity: "warning", ratio: 0.75, label: "build is at 75% of its 1 GiB memory limit" });
  assert.equal(tightestMark(tightest(0.92 * GiB)).label, "build is at 92% of its 1 GiB memory limit");
  assert.equal(tightestMark(tightest(0.92 * GiB)).severity, "danger");
  assert.equal(tightestMark(undefined), undefined);
  assert.equal(tightestMark({ container: "app", memoryCurrent: set(GiB), memoryMax: { state: "max", raw: "max" } }), undefined);
  const usage = cellUsage(fold(summary(0, { cells: [cell("web", { tightest: tightest(0.92 * GiB) })] })));
  assert.equal(usage.get(key("web")).mark.label, "build is at 92% of its 1 GiB memory limit");
});

test("the figure formatting: CPU first, memory second, nothing without either", () => {
  assert.equal(cellFigure({ cores: 0.42, memory: 312 * MiB }), "0.42 CPU · 312 MiB");
  assert.equal(cellFigure({ cores: 0, memory: 312 * MiB }), "0 CPU · 312 MiB");
  assert.equal(cellFigure({ cores: 3.46 }), "3.5 CPU");
  assert.equal(cellFigure({ memory: 1.5 * GiB }), "1.5 GiB");
  assert.equal(cellFigure({}), "");
});
