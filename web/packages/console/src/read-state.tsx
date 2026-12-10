import type { ReactNode } from "react";
import { Badge, Button, Notice } from "@kukeon/ui";
import { failureTitle, type Failure } from "./request";

// One rule for how a section shows its read (#2029). Network, Cgroup, Runtime status and Containers all take
// their heading note, body and collapsed line from here, so the four cannot drift apart again.
//
//   fresh       no note                       values                  digest
//   loading     no note                       "Loading … details…"    Loading…
//   refreshing  "Refreshing values"           values                  digest
//   stale       "Stale" badge (role=status)   last values, muted      Stale · digest
//   failed      "Read failed" badge           one Notice, Try again   Read failed · failure title
//
// Stale and failed are separate states: a read that never succeeded has nothing to be stale.
export type ReadStatus = "fresh" | "loading" | "refreshing" | "stale" | "failed";
export type ReadInput = { error?: Failure; loading: boolean; hasData: boolean };

export function readStatus({ error, loading, hasData }: ReadInput): ReadStatus {
  if (error) return hasData ? "stale" : "failed";
  if (loading) return hasData ? "refreshing" : "loading";
  return "fresh";
}

// ReadState is the heading row's note: nothing when fresh or loading, muted text while a manual refresh runs,
// and a badge with an icon and a word when the read failed. The stale badge carries the failure as its title;
// the failed one's reason is in the section's Notice.
export function ReadState({ kind = "Resource", ...read }: ReadInput & { kind?: string }) {
  const status = readStatus(read);
  if (status === "refreshing") return <span className="source-note">Refreshing values</span>;
  if (status === "stale") return <Badge tone="warning" icon="warning" role="status" className="read-state" title={`${failureTitle(read.error!, kind)}: ${read.error!.message}`}>Stale</Badge>;
  if (status === "failed") return <Badge tone="danger" icon="warning" role="status" className="read-state">Read failed</Badge>;
  return null;
}

// readSummary is the collapsed line: the digest, prefixed while stale, or the state when there is no data.
export function readSummary(read: ReadInput, digest: ReactNode, kind = "Resource"): ReactNode {
  const status = readStatus(read);
  if (status === "failed") return `Read failed · ${failureTitle(read.error!, kind)}`;
  if (status === "loading") return "Loading…";
  if (digest === undefined || digest === null || digest === "") return "Not reported";
  return status === "stale" ? <>Stale · {digest}</> : digest;
}

// staleClass marks a section body that holds the last values of a failed read: text takes the muted colour and
// meters and sparklines the stale opacity (style.css). Nothing is inserted, so the body keeps its height.
export function staleClass(read: ReadInput): string {
  return readStatus(read) === "stale" ? " is-stale" : "";
}

// ReadFailure is the body of a section whose read failed with no data to show: what could not be read, why,
// and Try again. It is not an alert: the heading badge announces it, and a failed cell document read has the
// page's one alert.
export function ReadFailure({ what, error, kind = "Resource", onRetry }: { what: string; error: Failure; kind?: string; onRetry?: () => void }) {
  return <Notice tone="danger" announce={false} title={what} action={onRetry && <Button onClick={onRetry}>Try again</Button>}>
    <p>{failureTitle(error, kind)}: {error.message}</p>
  </Notice>;
}
