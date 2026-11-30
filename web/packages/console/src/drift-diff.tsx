import { useState } from "react";
import { Disclosure } from "@kukeon/ui";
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

export function DriftDiff({ scope, revision }: { scope: string[]; revision: number }) {
  const [open, setOpen] = useState(false);
  const drift = useResource<Drift>(open ? `${apiPath(scope)}/drift` : null, revision);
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

  return <Disclosure title="Show diff" level={3} className="drift-diff" open={open} onToggle={setOpen}>
    <div className="drift-body">{body}</div>
  </Disclosure>;
}
