import { useEffect, useRef } from "react";
import type { Inventory } from "./inventory";
import type { Resource } from "./request";
import { useNotify } from "./notifications";
import { useSettings } from "./settings";
import { attachedTerminals } from "./attach-registry";
import { diffNotices, snapshotCells, type CellSnapshot } from "./system-notices.mjs";

// SystemNotices shows the system notices (#1787) as toasts: on each inventory refresh it compares the
// cells with the previous refresh, for the terminals this browser has attached. The browser's attach
// opts out of kuketty's overlays, so this is where it sees them. Off with the systemNotices setting.
export function SystemNotices({ inventory }: { inventory: Resource<Inventory> }) {
  const [settings] = useSettings();
  const { notify } = useNotify();
  const previous = useRef<Map<string, CellSnapshot> | null>(null);
  const data = inventory.data;
  useEffect(() => {
    if (!data) return;
    const next = snapshotCells(data.rows[3] ?? [], attachedTerminals());
    const prev = previous.current;
    previous.current = next;
    if (!prev || !settings.systemNotices) return;
    for (const notice of diffNotices(prev, next)) notify(notice);
  }, [data, settings.systemNotices, notify]);
  return null;
}
