import { useEffect, useState } from "react";
import { apiFetch } from "@kukeon/api-client";
import { advanceUsageSummary, emptyUsageSummary, type UsageSummary, type UsageSummaryState } from "./usage.mjs";

// The Workbench's resource usage (#2023): the polling state, whether the last read failed (the values shown
// are old) and whether kukeond is too old to answer.
export type WorkbenchUsage = UsageSummaryState & { stale: boolean; outdated: boolean };

// A kukeond built before GET /api/usage answers daemon_outdated; polling then stops until the page is reloaded,
// also across a remount of the grid.
let daemonOutdated = false;

const initial = (): WorkbenchUsage => ({ ...emptyUsageSummary(), stale: false, outdated: daemonOutdated });

// useUsage polls GET /api/usage, one request for the strip and every tile: an immediate read, then one every
// refreshMs (the Thumbnail refresh interval setting) while enabled and the browser tab is visible, as
// useCellScreens does. A tick is skipped while a read is in flight, and everything aborts on unmount or when
// enabled turns false, which also drops the samples: they are kept in memory only. A failed read keeps the last
// values and marks them stale.
export function useUsage(enabled: boolean, refreshMs: number): WorkbenchUsage {
  const [usage, setUsage] = useState<WorkbenchUsage>(initial);

  useEffect(() => {
    if (!enabled || daemonOutdated) return;
    const controller = new AbortController();
    let inFlight = false;
    let timer = 0;
    const read = async () => {
      if (inFlight || controller.signal.aborted || document.visibilityState !== "visible") return;
      inFlight = true;
      try {
        const response = await apiFetch("/usage", { headers: { Accept: "application/json" }, signal: controller.signal });
        let body: (UsageSummary & { error?: { code?: string } }) | undefined;
        try { body = await response.json(); } catch { /* Treated as a failed read below. */ }
        if (controller.signal.aborted) return;
        if (body?.error?.code === "daemon_outdated") {
          daemonOutdated = true;
          window.clearInterval(timer);
          setUsage(old => ({ ...old, outdated: true }));
          return;
        }
        if (!response.ok || !body || typeof body.readAt !== "string") throw new Error(`HTTP ${response.status}`);
        const summary = body;
        setUsage(old => ({ ...advanceUsageSummary(old, summary), stale: false, outdated: false }));
      } catch {
        if (controller.signal.aborted) return;
        setUsage(old => ({ ...old, stale: true }));
      } finally {
        inFlight = false;
      }
    };
    void read();
    timer = window.setInterval(() => void read(), refreshMs);
    return () => {
      window.clearInterval(timer);
      controller.abort();
    };
  }, [enabled, refreshMs]);

  // Off drops the samples, so turning the switch back on starts measuring again.
  const [wasEnabled, setWasEnabled] = useState(enabled);
  if (wasEnabled !== enabled) {
    setWasEnabled(enabled);
    if (!enabled) setUsage(initial());
  }
  return usage;
}
