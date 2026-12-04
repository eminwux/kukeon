import { useState } from "react";
import { useResource } from "./request";
import { sourcesAPI } from "./teams.mjs";
import type { StoredSource } from "./teams.mjs";

// RepositorySourcePicker picks a stored Source (#1644, AC7) to copy into a form: the Manual form's
// repository entries and a Config's Sources section (#1915). It copies: what it fills does not follow
// the Source afterwards. clearOnPick returns the select to its prompt, for a picker that adds an entry
// per pick rather than filling one.
export function RepositorySourcePicker({ label, disabled, onPick, title = "From source", note = "The fields are copied; the cell does not follow the Source afterwards.", clearOnPick = false }: {
  label: string;
  disabled: boolean;
  onPick: (source: StoredSource) => void;
  title?: string;
  note?: string;
  clearOnPick?: boolean;
}) {
  const sources = useResource<{ sources: StoredSource[] }>(sourcesAPI(), 0);
  const [picked, setPicked] = useState("");
  const source = sources.data?.sources.find(item => item.name === picked);
  return <div className="schema-field repository-source"><label><span>{title}</span>
    <select aria-label={`${title} for ${label}`} value={picked} disabled={disabled || !sources.data?.sources.length} onChange={event => {
      const chosen = sources.data?.sources.find(item => item.name === event.target.value);
      setPicked(clearOnPick ? "" : event.target.value);
      if (chosen) onPick(chosen);
    }}><option value="">{sources.data?.sources.length ? "Choose a stored Source…" : "No Source is stored"}</option>{sources.data?.sources.map(item => <option key={item.name} value={item.name}>{item.name} — {item.url}</option>)}</select></label>
    {source && !clearOnPick && <small>Identity: {source.identity || "Default"}. {note}</small>}
    {clearOnPick && <small>{note}</small>}
  </div>;
}
