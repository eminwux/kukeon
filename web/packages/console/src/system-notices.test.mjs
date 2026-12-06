import assert from "node:assert/strict";
import test from "node:test";
import { attachedNotice, detachedNotice, diffNotices, outOfSyncNotice, snapshotCells, stoppingLine, terminalKey } from "./system-notices.mjs";

const scope = ["r", "s", "k", "dev"];
const cell = (status) => ({ scope, doc: { metadata: { name: "dev" }, status } });
const work = (attachers, extra = {}) => ({ name: "work", startTime: "2026-11-28T10:00:00Z", supervisor: { terminals: [{ id: "main", attachers }] }, ...extra });
const ready = (containers, extra = {}) => cell({ state: "Ready", containers, ...extra });
const own = n => new Map(n ? [[terminalKey(scope, "work"), n]] : []);
const diff = (before, after, mineBefore = 1, mineAfter = mineBefore) =>
  diffNotices(snapshotCells([before], own(mineBefore)), snapshotCells([after], own(mineAfter)));
const messages = notices => notices.map(n => n.message);

test("the wording matches the system pack", () => {
  assert.equal(attachedNotice(3), "another client attached · 3 attached");
  assert.equal(detachedNotice(1), "a client detached · 1 attached");
  assert.equal(outOfSyncNotice("image"), "config changed · OutOfSync: image");
  assert.equal(outOfSyncNotice(""), "config changed · OutOfSync");
  assert.equal(stoppingLine("killing", ""), "killing…");
  assert.equal(stoppingLine("", "dev"), "stopping dev…");
});

test("another client attaching or detaching", () => {
  assert.deepEqual(messages(diff(ready([work(["web"])]), ready([work(["web", "cli"])]))), [attachedNotice(2)]);
  assert.deepEqual(messages(diff(ready([work(["web", "cli", "ssh"])]), ready([work(["web", "ssh"])]))), [detachedNotice(2)]);
  const notice = diff(ready([work(["web"])]), ready([work(["web", "cli"])]))[0];
  assert.equal(notice.tone, "info");
  assert.equal(notice.ttlMs, 4000);
});

test("this browser's own attach and detach say nothing", () => {
  // Attaching: the count rises with this browser's own session.
  assert.deepEqual(diff(ready([work([])]), ready([work(["web"])]), 0, 1), []);
  // A second tab of the same browser attaching.
  assert.deepEqual(diff(ready([work(["web"])]), ready([work(["web", "web2"])]), 1, 2), []);
  // The count lagging a refresh behind this browser's detach.
  assert.deepEqual(diff(ready([work(["web", "web2"])]), ready([work(["web", "web2"])]), 2, 1), []);
});

test("cells this browser has not attached say nothing", () => {
  assert.deepEqual(diff(ready([work(["a"])]), ready([work(["a", "b"])]), 0), []);
  assert.deepEqual(diff(ready([work(["a"])]), cell({ state: "Stopped", containers: [work([])] }), 0), []);
  assert.deepEqual(diff(ready([work(["a"])]), ready([work(["a"])], { outOfSync: true }), 0), []);
});

test("the cell stopping, being killed or restarting", () => {
  assert.deepEqual(messages(diff(ready([work(["web"])]), cell({ state: "Stopped", containers: [work([], { exitSignal: "SIGTERM" })] }), 1, 0)),
    ["stopping dev…"]);
  assert.deepEqual(messages(diff(ready([work(["web"])]), cell({ state: "Stopped", containers: [work([], { exitSignal: "SIGKILL" })] }), 1, 0)),
    ["killing dev…"]);
  assert.deepEqual(messages(diff(ready([work(["web"])]), ready([work(["web"], { startTime: "2026-11-28T10:05:00Z" })]))),
    ["restarting dev…"]);
  // One container restarting on its own is not the cell restarting.
  const side = (start) => ({ name: "side", startTime: start });
  assert.deepEqual(diff(ready([work(["web"]), side("2026-11-28T10:00:00Z")]), ready([work(["web"]), side("2026-11-28T10:09:00Z")])), []);
});

test("a container that never started does not hide a restart", () => {
  // Go's zero time and an unparsable value are no start time at all (#1979).
  // "0000-garbage" sorts before every real start, as Go's zero time does.
  for (const never of ["0001-01-01T00:00:00Z", "0000-garbage"]) {
    const idle = { name: "idle", startTime: never };
    assert.deepEqual(messages(diff(ready([work(["web"]), idle]), ready([work(["web"], { startTime: "2026-11-28T10:05:00Z" }), idle]))),
      ["restarting dev…"], never);
  }
});

test("OutOfSync once, on the false → true change", () => {
  const before = ready([work(["web"])]);
  const after = ready([work(["web"])], { outOfSync: true, outOfSyncReason: "spec differs: image" });
  assert.deepEqual(messages(diff(before, after)), ["config changed · OutOfSync: spec differs: image"]);
  assert.deepEqual(diff(after, ready([work(["web"])], { outOfSync: true, outOfSyncReason: "lineage Config deleted" })), []);
});
