import { Button } from "@kukeon/ui";
import { useResource } from "./request";
import { apiPath } from "./routes";
import { restartOutcome } from "./manifest-diff.mjs";
import { ManifestDiffGrid, ManifestDiffToolbar, useManifestDiff } from "./manifest-diff-view";

// The drift diff of a Config-made cell (#1768): the stored cell beside the cell its Config renders to now, as
// YAML. The daemon builds the right side from the stored cell with only the fields the drift check reports
// replaced, so the two sides differ exactly where the cell is out of sync. Env values arrive masked.
type Drift = {
  live: string;
  desired?: string;
  configFound: boolean;
  reasons: string[];
  paths: string[];
  changeType?: string;
};

// The diff opens from the drift notice's Show diff action and sits directly below the notice, in the Status section's
// surface, with no border of its own (#2030): no bordered box inside a bordered box. It reads …/drift only once open.
export function DriftDiff({ scope, revision, id }: { scope: string[]; revision: number; id: string }) {
  const drift = useResource<Drift>(`${apiPath(scope)}/drift`, revision);
  const data = drift.data;
  const comparable = data?.desired !== undefined;
  const diff = useManifestDiff(comparable ? data.live : "", comparable ? data.desired ?? "" : "");

  let body;
  if (drift.error) body = <p className="drift-note" role="alert">{drift.error.message}</p>;
  else if (!data) body = <p className="drift-note" role="status">Loading diff…</p>;
  else if (!data.configFound || data.desired === undefined) body = <p className="drift-note">{data.reasons[0] ?? "lineage Config deleted"}</p>;
  else body = <>
    <ManifestDiffToolbar diff={diff}>{restartOutcome(data.changeType)}</ManifestDiffToolbar>
    {!diff.changed && <p className="drift-note">The two manifests are identical; only the reasons above differ.</p>}
    <ManifestDiffGrid left="Running cell" right="From Config" rows={diff.rows} unfold={diff.unfold} />
  </>;

  return <div className="drift-diff drift-body" id={id} role="region" aria-label="Drift diff">{body}</div>;
}

// ShowDiffButton is the drift notice's action: it opens and closes the diff below the notice.
export function ShowDiffButton({ open, onToggle, controls }: { open: boolean; onToggle: (open: boolean) => void; controls: string }) {
  return <Button size="sm" aria-expanded={open} aria-controls={open ? controls : undefined} onClick={() => onToggle(!open)}>Show diff</Button>;
}
