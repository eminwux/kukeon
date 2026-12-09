import { useState } from "react";
import { withSyncHold } from "./cells.mjs";
import { apiPath } from "./routes";
import { apiFetch } from "@kukeon/api-client";
import { Button } from "@kukeon/ui";

// The sync hold of a Config-lineage cell (#2003). While it is set, every start of the cell (Start, Restart,
// the recovery of a failed cell) runs its current spec and skips its Config; the drift check still reports
// the cell's drift. Holding or releasing writes the kukeon.io/sync-hold annotation only.

type Annotations = Record<string, string> | undefined;

// setSyncHold holds (true) or releases the cell at scope; it returns the cell's annotations afterwards.
export async function setSyncHold(scope: string[], hold: boolean, current: Annotations): Promise<Annotations> {
  const response = await apiFetch(`${apiPath(scope)}/sync-hold`, { method: "POST", headers: { "Content-Type": "application/json", Accept: "application/json" }, body: JSON.stringify({ hold }) });
  let result: { error?: { message?: string }; held?: boolean } = {};
  try { result = await response.json(); } catch { /* Use the HTTP status below. */ }
  if (!response.ok) throw new Error(result.error?.message ?? `Request failed (HTTP ${response.status})`);
  return withSyncHold(current, result.held ?? hold);
}

// SyncHoldControl is the Sync row of the cell overview: whether the cell is held, and the button that holds
// or releases it.
export function SyncHoldControl({ subject, held, onToggle }: { subject: string; held: boolean; onToggle: (hold: boolean) => Promise<void> }) {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  async function toggle() {
    if (pending) return;
    setPending(true); setError("");
    try { await onToggle(!held); }
    catch (failure) { setError(failure instanceof Error ? failure.message : "The request could not reach the web server."); }
    finally { setPending(false); }
  }
  return <>
    <span className="sync-hold-state">{held ? "Held: a start runs the current spec and skips the Config" : "Not held: a start applies the Config"}</span>
    <Button size="sm" className="sync-hold-action" aria-label={`${held ? "Release the sync hold of" : "Hold the sync of"} ${subject}`} disabled={pending} onClick={() => void toggle()}>{pending ? "Saving…" : held ? "Release hold" : "Hold"}</Button>
    {error && <span className="field-error" role="alert">{error}</span>}
  </>;
}
