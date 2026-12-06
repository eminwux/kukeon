// System notices (#1787): the events kuketty shows as overlays inside a terminal stream, which the
// browser shows as HTML toasts instead (its attach opts out of overlays). The wording is the system
// pack's: internal/termanim/notice.go and StoppingLine in internal/termanim/scene.go keep the Go copy,
// so change both together.
//
// Like the overlays, a notice is shown only for the terminals this browser has attached: another client
// attaching or detaching, the cell stopping, being killed or restarting, and the cell becoming OutOfSync.
// The browser reads all of it from the inventory, so it sees the change on its next refresh.
import { validTime } from "./schedule-format.mjs";

export const attachNoticeTtlMs = 4000;
export const outOfSyncNoticeTtlMs = 6000;
export const stoppingNoticeTtlMs = 6000;

export const attachedNotice = attached => `another client attached · ${attached} attached`;
export const detachedNotice = attached => `a client detached · ${attached} attached`;
export const outOfSyncNotice = reason => reason ? `config changed · OutOfSync: ${reason}` : "config changed · OutOfSync";
export const stoppingLine = (action, cell) => `${action || "stopping"}${cell ? ` ${cell}` : ""}…`;

const sep = "\u0000";
export const cellKey = scope => scope.join(sep);
export const terminalKey = (scope, container) => `${cellKey(scope)}${sep}${container}`;

const stoppedStates = new Set(["Stopped", "Exited", "Error", "Failed"]);

function attacherCount(container) {
  const terminals = container?.supervisor?.terminals ?? [];
  return terminals.reduce((sum, terminal) => sum + (terminal.attachers?.length ?? 0), 0);
}

// The earliest start time of the cell's containers: a whole-cell restart moves it, a single container's
// restart does not. A container that never started reports Go's zero time (0001-01-01T00:00:00Z), which
// validTime skips: otherwise it would pin the earliest start at year 1 and no restart would ever show.
function startedAt(containers) {
  let earliest = "";
  for (const container of containers) {
    const start = container.startTime;
    if (validTime(start) && (!earliest || start < earliest)) earliest = start;
  }
  return earliest;
}

// snapshotCells reads what the notices compare from the inventory's cell rows. own maps a terminalKey to
// how many of this browser's attach sessions it has; only cells with one are watched.
export function snapshotCells(rows, own) {
  const cells = new Map();
  for (const row of rows) {
    const status = row.doc.status ?? {};
    const containers = status.containers ?? [];
    const terminals = new Map();
    for (const container of containers) {
      const name = container.name ?? container.id;
      if (!name) continue;
      const mine = own.get(terminalKey(row.scope, name)) ?? 0;
      if (mine > 0) terminals.set(name, { attachers: attacherCount(container), own: mine });
    }
    cells.set(cellKey(row.scope), {
      name: row.doc.metadata.name,
      state: status.state ?? "",
      outOfSync: !!status.outOfSync,
      outOfSyncReason: status.outOfSyncReason ?? "",
      startedAt: startedAt(containers),
      killed: containers.some(container => container.exitSignal === "SIGKILL"),
      terminals,
    });
  }
  return cells;
}

// diffNotices returns the toasts for the changes from prev to next (snapshotCells results).
export function diffNotices(prev, next) {
  const notices = [];
  for (const [key, before] of prev) {
    const after = next.get(key);
    if (!after || before.terminals.size === 0) continue;
    const cell = before.name;
    if (before.state === "Ready" && stoppedStates.has(after.state)) {
      notices.push({ key: `system-notice:stop:${key}`, tone: "warning", ttlMs: stoppingNoticeTtlMs,
        message: stoppingLine(after.killed ? "killing" : "stopping", cell) });
    } else if (before.state === "Ready" && after.state === "Ready" && before.startedAt && after.startedAt > before.startedAt) {
      notices.push({ key: `system-notice:stop:${key}`, tone: "warning", ttlMs: stoppingNoticeTtlMs,
        message: stoppingLine("restarting", cell) });
    }
    if (!before.outOfSync && after.outOfSync && after.terminals.size > 0) {
      notices.push({ key: `system-notice:sync:${key}`, tone: "warning", ttlMs: outOfSyncNoticeTtlMs,
        message: outOfSyncNotice(after.outOfSyncReason) });
    }
    for (const [container, was] of before.terminals) {
      const now = after.terminals.get(container);
      // While this browser's own sessions change, the count catches up a refresh later: skip it.
      if (!now || now.own !== was.own) continue;
      const others = now.attachers - now.own, othersBefore = was.attachers - was.own;
      if (others === othersBefore) continue;
      notices.push({ key: `system-notice:attach:${key}:${container}`, tone: "info", ttlMs: attachNoticeTtlMs,
        message: others > othersBefore ? attachedNotice(now.attachers) : detachedNotice(now.attachers) });
    }
  }
  return notices;
}
