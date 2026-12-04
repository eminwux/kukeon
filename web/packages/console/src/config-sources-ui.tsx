import { useState } from "react";
import { RepositorySourcePicker } from "./source-picker";
import { secretChoices } from "./config-form.mjs";
import { sendJSON, toFailure } from "./connector-ui";
import { useFailureReport, useNotify } from "./notifications";
import { ErrorNotice, useResource, type Failure } from "./request";
import { catalogAPI, catalogApplyAPI, referenceScope } from "./catalog-url.mjs";
import { teamOf } from "./connectors.mjs";
import { teamsLink } from "./routes";
import { applySources, blueprintSources, configDocument, entryTarget, identityOf, projectIndex, revisionOf, roleSourceIndex, sourceFromStored, sourcesRoot, uniqueName, withIdentity, withRevision } from "./config-sources.mjs";
import type { BlueprintSources, SourceEntry, SourceIdentity } from "./config-sources.mjs";

// The secret types a source's git identity can be (#1643): what a stored Source's identity is.
const gitIdentityTypes = ["basic-auth", "ssh-key"];

function identityKey(ref: Partial<SourceIdentity> | undefined): string {
  return ref?.name ? JSON.stringify([ref.realm ?? "", ref.space ?? "", ref.stack ?? "", ref.cell ?? "", ref.name]) : "";
}
function identityLabel(ref: Partial<SourceIdentity>): string {
  return `${ref.name} — ${[ref.realm, ref.space, ref.stack, ref.cell].filter(Boolean).join(" / ")}`;
}
function revisionLabel(entry: SourceEntry): string {
  const revision = revisionOf(entry);
  return revision.value ? `${revision.kind === "ref" ? "ref" : "branch"} ${revision.value}` : "Default branch";
}

// SourcesEditor edits a Config's spec.sources (#1915): one row per entry, Add from a Source (the stored
// Source's fields are copied), Add by address, edit and remove. The role's own source, the entry that
// holds ROLE_SOURCE_DIR, is marked and cannot be removed. One entry can be marked Project. readOnly lists
// the entries without controls.
export function SourcesEditor({ sources, values, entries, project, secrets, disabled = false, readOnly = false, onChange }: {
  sources: BlueprintSources;
  values: Record<string, string>;
  entries: SourceEntry[];
  project: number;
  secrets?: unknown[];
  disabled?: boolean;
  readOnly?: boolean;
  onChange: (entries: SourceEntry[], project: number) => void;
}) {
  const root = sourcesRoot(sources, values);
  const role = roleSourceIndex(sources, values, entries);
  const identities = secretChoices(secrets, gitIdentityTypes);
  const update = (index: number, entry: SourceEntry) => onChange(entries.map((current, n) => n === index ? entry : current), project);
  const remove = (index: number) => onChange(entries.filter((_, n) => n !== index), project === index ? -1 : project > index ? project - 1 : project);
  const add = (entry: SourceEntry) => onChange([...entries, entry], project);
  const marks = (index: number) => <>{index === role && <span className="badge" title="Holds ROLE_SOURCE_DIR: the role the harness runs is read from it">Role source</span>}{index === project && <span className="badge">Project</span>}</>;
  const rootNote = <p className="description">Each source is cloned under <code>{root || sources.root}</code>: at <code>&lt;root&gt;/&lt;name&gt;</code>, or at its target. The fields of a stored Source are copied; the Config does not follow the Source afterwards.</p>;
  if (readOnly) return <>{rootNote}{entries.length ? <div className="table-scroll"><table className="stackable config-sources-table" aria-label="Sources"><thead><tr><th>Name</th><th>Address</th><th>Ref</th><th>Target</th><th>Git identity</th></tr></thead><tbody>
    {entries.map((entry, index) => <tr key={`${entry.name}:${index}`}><td data-label="Name"><code>{entry.name}</code> {marks(index)}</td><td data-label="Address"><code>{entry.url}</code></td><td data-label="Ref">{revisionLabel(entry)}</td><td data-label="Target"><code>{entryTarget(root, entry) || entry.target || entry.name}</code></td><td data-label="Git identity">{identityOf(entry)?.name ?? "Default"}</td></tr>)}
  </tbody></table></div> : <p className="description">No sources.</p>}</>;
  return <>{rootNote}
    {entries.map((entry, index) => {
      const label = entry.name || `${index + 1}`;
      const revision = revisionOf(entry);
      const identity = identityOf(entry);
      const listed = !identity || identities.some(choice => identityKey(choice) === identityKey(identity));
      return <section className="schema-array-item config-source" key={index} aria-label={`Source ${label}`}>
        <div className="schema-array-heading"><h4>Source {label} {marks(index)}</h4>
          {index === role ? <small className="description">The role's own source cannot be removed.</small> : <button type="button" className="subtle-button" disabled={disabled} onClick={() => remove(index)}>Remove source {label}</button>}</div>
        <div className="schema-fields">
          <label className="schema-field"><span>Name <b aria-label="required"> *</b></span><input aria-label={`Name of source ${index + 1}`} value={entry.name} disabled={disabled} onChange={event => update(index, { ...entry, name: event.target.value })} /></label>
          <label className="schema-field"><span>Address <b aria-label="required"> *</b></span><input aria-label={`Address of source ${label}`} value={entry.url} placeholder="https://… or git@host:owner/repo" disabled={disabled} onChange={event => update(index, { ...entry, url: event.target.value })} /></label>
          <label className="schema-field"><span>Ref</span><select aria-label={`Ref kind of source ${label}`} value={revision.kind} disabled={disabled} onChange={event => update(index, withRevision(entry, event.target.value, revision.value))}><option value="branch">Branch</option><option value="ref">Tag or commit</option></select></label>
          <label className="schema-field"><span>{revision.kind === "ref" ? "Tag or commit" : "Branch"}</span><input aria-label={`Ref of source ${label}`} value={revision.value} placeholder={revision.kind === "ref" ? "v1.2.0" : "The remote's default"} disabled={disabled} onChange={event => update(index, withRevision(entry, revision.kind, event.target.value))} /></label>
          <label className="schema-field"><span>Target</span><input aria-label={`Target of source ${label}`} value={entry.target ?? ""} placeholder={root ? `${root}/${entry.name || "<name>"}` : "<root>/<name>"} disabled={disabled} onChange={event => update(index, { ...entry, target: event.target.value })} /><small>An absolute path inside the root, or a path relative to it.</small></label>
          <label className="schema-field"><span>Git identity</span><select aria-label={`Git identity of source ${label}`} value={identityKey(identity)} disabled={disabled} onChange={event => update(index, withIdentity(entry, [...identities, ...identity ? [identity] : []].find(choice => identityKey(choice) === event.target.value)))}>
            <option value="">Default: the cell's identity</option>
            {!listed && identity && <option value={identityKey(identity)}>{identityLabel(identity)}</option>}
            {identities.map(choice => <option key={identityKey(choice)} value={identityKey(choice)}>{identityLabel(choice)} ({choice.type})</option>)}
          </select></label>
          <label className="schema-check"><input type="checkbox" checked={entry.required === true} disabled={disabled} onChange={event => update(index, { ...entry, required: event.target.checked })} /> Required: a failed clone fails the container</label>
          {sources.project && <label className="schema-check"><input type="checkbox" aria-label={`Project: source ${label}`} checked={index === project} disabled={disabled} onChange={event => onChange(entries, event.target.checked ? index : -1)} /> Project: {sources.initialPath ? "PROJECT_DIR and the starting directory point at it" : "PROJECT_DIR points at it"}</label>}
        </div>
      </section>;
    })}
    {!entries.length && <p className="description">No sources yet.</p>}
    <div className="config-source-add">
      <RepositorySourcePicker label="this Config" title="Add from a Source" note="Adds an entry with the Source's address, ref and identity." clearOnPick disabled={disabled} onPick={source => { const entry = sourceFromStored(source); add({ ...entry, name: uniqueName(entry.name, entries) }); }} />
      <button type="button" disabled={disabled} onClick={() => add({ name: "", url: "" })}>Add by address</button>
    </div>
  </>;
}

type ConfigDoc = { metadata: { name: string; realm?: string; space?: string; stack?: string; labels?: Record<string, string> }; spec?: Record<string, unknown>; [key: string]: unknown };
type Edit = { entries: SourceEntry[]; project: number };

// ConfigSources is the Config page's Sources section (#1915), for a Config whose Blueprint declares a
// sources list. Save applies the Config through the Edit document apply route; a refusal is shown as
// kukeond wrote it and the edits are kept. A team's Config shows its sources read-only.
export function ConfigSources({ doc, scope, revision, onChanged }: { doc: ConfigDoc; scope: string[]; revision: number; onChanged: () => void }) {
  const reference = doc.spec?.blueprint as Record<string, unknown> | undefined;
  const blueprintScope = referenceScope(reference);
  const blueprint = useResource<unknown>(blueprintScope.length >= 2 ? catalogAPI("blueprints", blueprintScope) : null, revision);
  const sources = blueprint.data ? blueprintSources(blueprint.data) : null;
  const team = teamOf(doc);
  const secrets = useResource<unknown[]>(sources && !team ? "/catalog/secrets" : null, revision);
  const values = (doc.spec?.values ?? {}) as Record<string, string>;
  const stored = (Array.isArray(doc.spec?.sources) ? doc.spec.sources : []) as SourceEntry[];
  const storedProject = projectIndex(sources, values, stored);
  // Undefined until the first edit; a refresh then never replaces the edits.
  const [edit, setEdit] = useState<Edit>();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<Failure>();
  const { report } = useFailureReport();
  const { notify } = useNotify();
  if (!blueprint.data) {
    if (!stored.length) return null;
    // The stored entries still show when the Blueprint cannot be read.
    return <section className="panel config-sources" aria-label="Sources"><div className="panel-heading"><h2>Sources</h2><span className="badge">From spec.sources</span></div><div className="panel-body">
      {blueprint.loading ? <p role="status">Loading the Blueprint…</p> : <p className="stale">The Blueprint could not be read{blueprint.error ? `: ${blueprint.error.message}` : ""}. The sources cannot be edited here.</p>}
      <ul>{stored.map(entry => <li key={entry.name}><code>{entry.name}</code> — <code>{entry.url}</code></li>)}</ul>
    </div></section>;
  }
  if (!sources) return null;
  const entries = edit?.entries ?? stored;
  const project = edit ? edit.project : storedProject;
  const changed = !!edit;
  const toast = { key: `config-sources:${scope.join("/")}`, title: `Save failed: ${scope.join(" / ")}` };
  async function save() {
    if (pending || !edit || !sources) return;
    setPending(true); setError(undefined);
    const previous = storedProject >= 0 ? entryTarget(sourcesRoot(sources, values), stored[storedProject]) : "";
    const spec = applySources(sources, doc.spec ?? {}, edit.entries, edit.project, previous);
    try {
      const applied = await sendJSON<{ warnings?: string[] }>(catalogApplyAPI("configs", scope), { document: configDocument(doc, spec) });
      notify({ key: toast.key, tone: applied.warnings?.length ? "warning" : "success", title: scope.join(" / "), message: ["Sources saved. Cells created from this Config take them on their next start.", ...applied.warnings ?? []].join(" ") });
      setEdit(undefined);
      onChanged();
    } catch (caught) { report(toFailure(caught), toast, setError); } finally { setPending(false); }
  }
  return <section className="panel config-sources" aria-label="Sources" aria-busy={pending}>
    <div className="panel-heading"><h2>Sources</h2><span className="badge">From spec.sources</span>{team && <a className="document-action" href={teamsLink(team, "edit")}>Edit team</a>}</div>
    <div className="panel-body">
      {team && <p className="connector-team" role="note">Sources are set by team <a href={teamsLink(team)}><code>{team}</code></a>. They are read-only here because applying the team re-renders this Config; change them with <strong>Edit team</strong>.</p>}
      <SourcesEditor sources={sources} values={values} entries={entries} project={project} secrets={secrets.data} readOnly={!!team} disabled={pending} onChange={(next, nextProject) => { setError(undefined); setEdit({ entries: next, project: nextProject }); }} />
      {secrets.error && !team && <p className="stale">Identities could not be listed: {secrets.error.message}.</p>}
      {error && <ErrorNotice error={error} kind="Config" />}
      {!team && <div className="document-editor-actions">
        <button type="button" disabled={pending || !changed} onClick={() => { setEdit(undefined); setError(undefined); }}>Cancel</button>
        <button type="button" className="primary-action" disabled={pending || !changed} onClick={() => void save()}>{pending ? "Saving…" : "Save sources"}</button>
      </div>}
    </div>
  </section>;
}
