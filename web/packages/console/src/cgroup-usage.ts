import { useEffect, useState } from "react";
import { apiFetch } from "@kukeon/api-client";
import type { Failure, Resource } from "./request";
import { advanceUsage, emptyUsage, type Usage } from "./cgroup-format.js";

// The Cgroup section re-reads …/cgroup this often while it is on screen and the browser tab is visible (#2021).
// A constant, not a setting.
export const cgroupPollMs = 5000;

type Sampled = NonNullable<Parameters<typeof advanceUsage>[1]>;

// useCgroupReads is useResource for the Cgroup section, plus polling and sampling. It reads path on mount and on
// every revision, showing loading as useResource does; then every cgroupPollMs while the tab is visible, in the
// background: a poll never sets loading, so the section's "Refreshing values" note does not flicker. A failed
// read keeps the last data and reports the error until a read succeeds. Each successful read is folded into the
// usage samples (the CPU rate and the trends) at the time its response arrived, on the browser's monotonic clock.
// The samples live in memory only: a new path starts them again, and unmounting drops them and aborts any read.
// A null path, like useResource's, reads nothing and starts no timer: the cell page passes null in cellTerminal, where
// it shares one read between its Status row and its Cgroup section (#2030).
export type CgroupReads<T> = Resource<T> & { usage: Usage };
export function useCgroupReads<T extends Sampled>(path: string | null, revision: number): CgroupReads<T> {
  const [state, setState] = useState<CgroupReads<T>>({ loading: path !== null, usage: emptyUsage() });
  const [previousPath, setPreviousPath] = useState(path);
  if (previousPath !== path) {
    setPreviousPath(path);
    setState({ loading: path !== null, usage: emptyUsage() });
  }
  useEffect(() => {
    if (path === null) return;
    const controller = new AbortController();
    let inFlight = false;
    const read = async (manual: boolean) => {
      if (controller.signal.aborted || (inFlight && !manual)) return;
      inFlight = true;
      if (manual) setState(old => ({ ...old, loading: true, error: undefined }));
      try {
        const response = await apiFetch(path, { signal: controller.signal });
        const at = performance.now();
        const body = await response.json();
        if (!response.ok) throw body.error ?? { code: "http_error", message: `HTTP ${response.status}` };
        if (controller.signal.aborted) return;
        setState(old => ({ data: body, loading: false, usage: advanceUsage(old.usage, body, at) }));
      } catch (error) {
        if (controller.signal.aborted) return;
        const failure = error as Partial<Failure>;
        setState(old => ({ ...old, loading: false,
          error: { code: failure.code ?? "unavailable", message: failure.message ?? "Request failed. Try refreshing." },
        }));
      } finally {
        inFlight = false;
      }
    };
    void read(true);
    const timer = window.setInterval(() => { if (document.visibilityState === "visible") void read(false); }, cgroupPollMs);
    return () => {
      window.clearInterval(timer);
      controller.abort();
    };
  }, [path, revision]);
  return state;
}
