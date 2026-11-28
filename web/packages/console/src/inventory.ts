import { useCallback, useEffect, useRef, useState } from "react";
import { apiPath, kinds, titles } from "./routes";
import type { Failure, Resource } from "./request";
import { apiFetch } from "@kukeon/api-client";

export type SetupStatus = { name?: string; index?: number; state: string; error?: string };
export type RuntimeStatus = {
  state?: string; name?: string; id?: string; cgroupReady?: boolean;
  reason?: string; message?: string; outOfSync?: boolean; outOfSyncReason?: string; outOfSyncError?: string;
  restartCount?: number; exitCode?: number; exitSignal?: string;
  createdAt?: string; updatedAt?: string; startTime?: string; finishTime?: string; restartTime?: string;
  containers?: RuntimeStatus[]; repos?: SetupStatus[]; stages?: SetupStatus[];
  // A container's terminal supervisor (#1711): its phase tells setup from the workload (#1786).
  // terminals lists who is attached to each of its terminals (#1787).
  supervisor?: { phase?: string; current?: string; exit?: { code: number }; terminals?: { id: string; attachers?: string[] }[] };
};
export type Doc = { metadata: { name: string; labels?: Record<string, string>; annotations?: Record<string, string>; realm?: string; space?: string; stack?: string }; status?: RuntimeStatus; apiVersion?: string; kind?: string; [key: string]: unknown };
export type Row = { doc: Doc; scope: string[] };
// configs is the CellConfig catalog (metadata only), read beside the cells so agent lists can show the
// display names of #1692. A failed read keeps the last list (or none) and is not an inventory failure:
// the lists then fall back to Config names.
export type Inventory = { rows: Row[][]; failures: string[]; updatedAt: string; configs: Doc[] };
export type ConfigRef = { name: string; realm: string; space?: string; stack?: string };
export type InventoryResource = Resource<Inventory> & {
  daemon: Resource<true>;
  upsertCell: (doc: Doc) => void;
  // A rename's result (#1692), applied in place until the next read replaces the inventory.
  setConfigAnnotations: (config: ConfigRef, annotations: Record<string, string> | undefined) => void;
  setCellAnnotations: (scope: string[], annotations: Record<string, string> | undefined) => void;
};

async function readJSON<T>(path: string, signal: AbortSignal): Promise<T> {
  const response = await apiFetch(path, { signal });
  const body = await response.json();
  if (!response.ok) throw body.error ?? { code: "unavailable", message: `HTTP ${response.status}` };
  return body;
}

// Limit fan-out across scopes so large inventories do not overwhelm the daemon.
async function eachScope(rows: Row[], read: (row: Row) => Promise<void>) {
  let cursor = 0;
  await Promise.all(Array.from({ length: Math.min(6, rows.length) }, async () => {
    while (cursor < rows.length) await read(rows[cursor++]);
  }));
}

// useInventory reads the whole inventory on every revision, and every intervalMs (the Profile's Refresh
// interval, #1745) while the tab is visible and no read is in flight.
export function useInventory(revision: number, intervalMs: number): InventoryResource {
  const [state, setState] = useState<Resource<Inventory>>({ loading: true });
  const [daemon, setDaemon] = useState<Resource<true>>({ loading: true });
  const [pulse, setPulse] = useState(0);
  const activeRequest = useRef<AbortController | null>(null);
  const upsertCell = useCallback((doc: Doc) => {
    const spec = doc.spec as { realmId?: unknown; spaceId?: unknown; stackId?: unknown } | undefined;
    if (typeof spec?.realmId !== "string" || typeof spec.spaceId !== "string" || typeof spec.stackId !== "string") return;
    const scope = [spec.realmId, spec.spaceId, spec.stackId, doc.metadata.name];
    setState(old => {
      if (!old.data) return old;
      const rows = old.data.rows.map(items => [...items]);
      const index = rows[3].findIndex(row => JSON.stringify(row.scope) === JSON.stringify(scope));
      const row = { doc, scope };
      if (index < 0) rows[3].push(row); else rows[3][index] = row;
      rows[3].sort((a, b) => a.scope.join("/").localeCompare(b.scope.join("/")));
      return { ...old, data: { ...old.data, rows } };
    });
  }, []);
  const lastConfigs = useRef<Doc[]>([]);
  const setConfigAnnotations = useCallback((config: ConfigRef, annotations: Record<string, string> | undefined) => {
    const same = (doc: Doc) => doc.metadata.name === config.name && (doc.metadata.realm ?? "") === config.realm && (doc.metadata.space ?? "") === (config.space ?? "") && (doc.metadata.stack ?? "") === (config.stack ?? "");
    setState(old => {
      if (!old.data) return old;
      const configs = old.data.configs.map(doc => same(doc) ? { ...doc, metadata: { ...doc.metadata, annotations } } : doc);
      lastConfigs.current = configs;
      return { ...old, data: { ...old.data, configs } };
    });
  }, []);
  const setCellAnnotations = useCallback((scope: string[], annotations: Record<string, string> | undefined) => {
    const key = JSON.stringify(scope);
    setState(old => {
      if (!old.data) return old;
      const rows = old.data.rows.map((items, depth) => depth !== 3 ? items : items.map(row => JSON.stringify(row.scope) === key ? { ...row, doc: { ...row.doc, metadata: { ...row.doc.metadata, annotations } } } : row));
      return { ...old, data: { ...old.data, rows } };
    });
  }, []);
  useEffect(() => {
    const timer = window.setInterval(() => {
      if (document.visibilityState === "visible" && !activeRequest.current) setPulse(value => value + 1);
    }, intervalMs);
    return () => window.clearInterval(timer);
  }, [intervalMs]);
  useEffect(() => {
    const controller = new AbortController();
    activeRequest.current = controller;
    setState(old => ({ data: old.data, loading: true, error: old.error }));
    setDaemon(old => ({ ...old, loading: true }));
    void (async () => {
      try {
        const configsRead = readJSON<Doc[]>("/catalog/configs", controller.signal).then(docs => Array.isArray(docs) ? docs : lastConfigs.current, () => lastConfigs.current);
        const realms = await readJSON<Doc[]>("/realms", controller.signal);
        if (controller.signal.aborted) return;
        setDaemon({ data: true, loading: false });
        const result: Inventory = { rows: [realms.map(doc => ({ doc, scope: [doc.metadata.name] })), [], [], []], failures: [], updatedAt: "", configs: [] };
        for (let depth = 1; depth < 4; depth++) {
          await eachScope(result.rows[depth - 1], async parent => {
            try {
              const docs = await readJSON<Doc[]>(`${apiPath(parent.scope)}/${kinds[depth]}s`, controller.signal);
              result.rows[depth].push(...docs.map(doc => ({ doc, scope: [...parent.scope, doc.metadata.name] })));
            } catch (error) {
              if (controller.signal.aborted) throw error;
              result.failures.push(`${titles[depth]} in ${parent.scope.join(" / ")}: ${(error as Failure).message ?? "Request failed"}`);
            }
          });
          result.rows[depth].sort((a, b) => a.scope.join("/").localeCompare(b.scope.join("/")));
        }
        result.configs = await configsRead;
        if (controller.signal.aborted) return;
        lastConfigs.current = result.configs;
        result.updatedAt = new Date().toISOString();
        setState(old => result.failures.length && old.data
          ? { data: old.data, loading: false, error: { code: "partial", message: result.failures.join("; ") } }
          : { data: result, loading: false });
      } catch (error) {
        if (controller.signal.aborted) return;
        const failure = error as Failure;
        const detail = { code: failure.code ?? "unavailable", message: failure.message ?? "Request failed" };
        setDaemon({ loading: false, error: detail });
        setState(old => ({ data: old.data, loading: false, error: detail }));
      }
    })().finally(() => {
      if (activeRequest.current === controller) activeRequest.current = null;
    });
    return () => {
      controller.abort();
      if (activeRequest.current === controller) activeRequest.current = null;
    };
  }, [revision, pulse]);
  return { ...state, daemon, upsertCell, setConfigAnnotations, setCellAnnotations };
}
