import { useEffect } from "react";
import { pickedSources, samePicks, toggleSource, type SourcePicks } from "./new-entry.mjs";
import { ErrorNotice, useResource } from "./request";
import { sourcesLink } from "./routes";
import { refLabel, sourcesAPI, type StoredSource } from "./teams.mjs";

// SourcePicker is the Sources step of the New page (#1916): pick stored Sources for a new cell to clone, and
// mark one as its project, where the cell starts. The Standalone agent and Shell (#1917) paths use it. It copies: the Config takes each Source's address, ref and git identity, and does not follow the
// Source afterwards. Nothing is picked by default.
export function SourcePicker({ value, disabled, revision, onChange }: {
  value: SourcePicks;
  disabled: boolean;
  revision: number;
  onChange: (picks: SourcePicks) => void;
}) {
  const listed = useResource<{ sources: StoredSource[] }>(sourcesAPI(), revision);
  const stored = listed.data?.sources ?? [];
  const picks = pickedSources(value.sources, value.project, listed.data ? stored : value.sources.map(name => ({ name })));
  // A Source deleted since it was picked shows unpicked: the answers drop it too, so Create sends the picks
  // shown here and not a name the server no longer stores (#1944).
  const stale = !!listed.data && !samePicks(picks, value);
  useEffect(() => { if (stale) onChange(picks); });
  return <>
    {listed.loading && !listed.data && <p role="status">Loading Sources…</p>}
    {listed.error && <ErrorNotice error={listed.error} kind="Source" />}
    {listed.data && !stored.length && <p className="description" role="note">No Source is stored. Store one on the <a href={sourcesLink()}>Sources</a> page, or go on without.</p>}
    {stored.length > 0 && <fieldset className="agent-harnesses" disabled={disabled}>
      <legend>Sources</legend>
      <div className="agent-cards">{stored.map(source => {
        const picked = picks.sources.includes(source.name);
        return <label key={source.name} className={`agent-card panel${picked ? " is-selected" : ""}`}>
          <input type="checkbox" checked={picked} onChange={() => onChange(toggleSource(picks.sources, picks.project, source.name))} />
          <strong>{source.name}</strong>
          <span className="description mono-id">{source.url}</span>
          <span className="description">{refLabel(source)}</span>
        </label>;
      })}</div>
    </fieldset>}
    {picks.sources.length > 0 && <label>Project<select value={picks.project} disabled={disabled} onChange={event => onChange({ ...picks, project: event.target.value })}>
      <option value="">None: start in the home directory</option>
      {picks.sources.map(name => <option key={name} value={name}>{name}</option>)}
    </select><small>The project's checkout is where the cell starts. Each Source is cloned at /home/user/&lt;name&gt;.</small></label>}
  </>;
}
