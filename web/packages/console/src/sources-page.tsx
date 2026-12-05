import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { RowAction, RowActions, useModalDialog } from "@kukeon/ui";
import { ErrorNotice, useResource, type Failure } from "./request";
import { useFailureReport, useNotify, useShown } from "./notifications";
import { sendJSON, toFailure } from "./connector-ui";
import { GitIdentitySelect, RefFields } from "./team-plan";
import { InitializePrompt } from "./initialize";
import { defaultsAPI, inheritingNote, isDefault, isDefaultHarness, isInstalledHarness, needsForce, offersLabel, refLabel, searchSources, sourceErrors, sourceFormOf, sourceItems, sourcePayload, sourcesAPI, sourceTeams, taskLabel, toggledDefaults, usedByDefaults, usedByHarnesses, usesLabel } from "./teams.mjs";
import type { DefaultsChange, SourceChange, SourceContents, SourceForm, Sources, StoredSource } from "./teams.mjs";
import { navigate } from "./router";
import { catalogPageLink, sourcesLink, teamsLink } from "./routes";

// The realm kuke installs harness Blueprints in.
const defaultRealm = "default";

// The Sources pages (#1644, AC6; #1858), a Manage entry of their own: a stored
// Source belongs to no team. They are kuke get sources with the teams that use
// each, kuke create source, kuke source show with the default toggles of kuke
// team defaults set, and kuke delete source. An edit replaces the Source as
// --force does, but the server keeps the git settings the form does not show.

const emptySource: SourceForm = { name: "", url: "", refKind: "branch", ref: "", identity: "" };

function SourceDialog({ title, name, confirm, enabled, danger = false, children, onCancel, onConfirm }: { title: string; name: string; confirm: string; enabled: boolean; danger?: boolean; children: ReactNode; onCancel: () => void; onConfirm: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  useModalDialog(dialog);
  return <dialog className="cell-action-dialog" ref={dialog} aria-labelledby="source-dialog-title" onCancel={event => { event.preventDefault(); onCancel(); }}>
    <form onSubmit={event => { event.preventDefault(); if (enabled) onConfirm(); }}>
      <h2 id="source-dialog-title">{title}</h2>
      <dl className="cell-action-target"><dt>Source</dt><dd><code>{name}</code></dd></dl>
      {children}
      <div className="cell-action-dialog-buttons">
        <button type="button" onClick={onCancel}>Cancel</button>
        <button className={danger ? "danger-action" : undefined} type="submit" disabled={!enabled}>{confirm}</button>
      </div>
    </form>
  </dialog>;
}

// DeleteSourceDialog confirms and sends the delete, from a row and from the
// page. A refusal stays in the dialog: kukeond names who uses the Source.
function DeleteSourceDialog({ source, onCancel, onDeleted }: { source: StoredSource; onCancel: () => void; onDeleted: () => void }) {
  const [acknowledged, setAcknowledged] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<Failure>();
  const { report } = useFailureReport();
  const { notify } = useNotify();
  const used = source.usedBy.length > 0;
  async function remove() {
    setPending(true); setError(undefined);
    const key = `source-delete:${source.name}`;
    try {
      await sendJSON<{ deleted: boolean }>(sourcesAPI(source.name, "delete"), {});
      notify({ key, tone: "success", message: `Source ${source.name} deleted.` });
      onDeleted();
    } catch (caught) {
      // A refusal that arrives after the dialog was closed is still reported.
      report(toFailure(caught), { key, title: source.name }, setError);
    } finally { setPending(false); }
  }
  return <SourceDialog title="Delete source" name={source.name} danger confirm={pending ? "Deleting…" : "Confirm Delete"} enabled={acknowledged && !used && !pending} onCancel={onCancel} onConfirm={() => void remove()}>
    {used ? <>
      <p>This Source cannot be deleted while it is used by:</p>
      <ul className="state-list" aria-label="Used by">{source.usedBy.map(use => <li key={usesLabel(use)}>{usesLabel(use)}</li>)}</ul>
    </> : <>
      <p>Deletes the stored Source. The Git repository is not changed. No team and no default uses it.</p>
      <label className="cell-action-acknowledgment"><input type="checkbox" checked={acknowledged} onChange={event => setAcknowledged(event.target.checked)} />I understand this deletes Source {source.name}.</label>
    </>}
    {error && <ErrorNotice error={error} kind="Source" />}
  </SourceDialog>;
}

// SourceFormPanel stores a new Source or, given a stored one, replaces it
// under the same name, after a confirmation when something uses it.
function SourceFormPanel({ existing, onSaved, onCancel }: { existing?: StoredSource; onSaved: (change: SourceChange, shown: boolean) => void; onCancel: () => void }) {
  const [form, setForm] = useState<SourceForm>(() => existing ? sourceFormOf(existing) : emptySource);
  const [pending, setPending] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const [error, setError] = useState<Failure>();
  // A create refused because the name is taken links to the stored Source.
  const [taken, setTaken] = useState("");
  const { shown, report } = useFailureReport();
  const title = existing ? "Edit source" : "New source";
  const set = (next: Partial<SourceForm>) => { setForm(old => ({ ...old, ...next })); setError(undefined); setTaken(""); };
  const errors = sourceErrors(form);
  async function save() {
    setConfirming(false); setPending(true); setError(undefined); setTaken("");
    try {
      onSaved(await sendJSON<SourceChange>(sourcesAPI(), sourcePayload(existing ? { ...form, force: true } : form)), shown.current);
    } catch (caught) {
      const failure = toFailure(caught);
      if (!existing && needsForce(failure)) setTaken(form.name.trim());
      report(failure, { key: `source:${form.name.trim()}`, title: `Source not saved: ${form.name.trim()}` }, setError);
    } finally { setPending(false); }
  }
  function submit(event: FormEvent) {
    event.preventDefault();
    if (pending || errors.length) return;
    if (existing?.usedBy.length) setConfirming(true);
    else void save();
  }
  return <section className="panel" aria-label={title}>
    <div className="panel-body">
      <form className="creation-form" aria-label={`${title} form`} method="post" autoComplete="off" aria-busy={pending} onSubmit={submit}>
        <p className="description">Fetches the repository with the git identity, as the account running <code>kuke serve</code>, and {existing ? <>replaces the stored Source. Git settings this form does not show are kept.</> : <>stores it: <code>kuke create source</code>.</>} Without a ref the remote's default branch is stored.</p>
        <div className="schema-fields">
          <label className="schema-field"><span>Name{!existing && <b aria-label="required"> *</b>}</span><input value={form.name} readOnly={!!existing} disabled={pending} placeholder="agents" spellCheck={false} onChange={event => set({ name: event.target.value })} />{existing && <small>The name cannot be changed.</small>}</label>
          <label className="schema-field"><span>Address<b aria-label="required"> *</b></span><input value={form.url} disabled={pending} placeholder="github.com/owner/repo" spellCheck={false} onChange={event => set({ url: event.target.value })} /></label>
          <RefFields kind={form.refKind} value={form.ref} disabled={pending} onChange={(refKind, ref) => set({ refKind, ref })} />
          <GitIdentitySelect value={form.identity} disabled={pending} onChange={identity => set({ identity })} />
        </div>
        {(form.name || form.url) && !!errors.length && <ul className="setup-error">{errors.map(message => <li key={message}>{message}</li>)}</ul>}
        <div className="connector-actions">
          <button type="submit" disabled={pending || !!errors.length}>{pending ? existing ? "Saving…" : "Storing…" : existing ? "Save source" : "Store source"}</button>
          <button type="button" className="subtle-button" disabled={pending} onClick={onCancel}>Cancel</button>
        </div>
        {taken ? <div className="error" role="alert"><strong>Source already exists</strong><p>A Source named <code>{taken}</code> is already stored. Nothing was written. <a href={sourcesLink(taken)}>Open it</a> to edit it.</p></div>
          : error && <ErrorNotice error={error} kind="Source" />}
      </form>
    </div>
    {existing && confirming && <SourceDialog title="Replace source" name={existing.name} confirm="Replace source" enabled onCancel={() => setConfirming(false)} onConfirm={() => void save()}>
      <p>Replacing {existing.name} changes what its users read on their next apply:</p>
      <ul className="state-list" aria-label="Used by">{sourceTeams(existing).map(team => <li key={team}>team {team}</li>)}{usedByDefaults(existing) && <li>the defaults</li>}{usedByHarnesses(existing).map(name => <li key={`harness:${name}`}>harness {name}, on its next <code>kuke harness update</code></li>)}</ul>
    </SourceDialog>}
  </section>;
}

// NewSourcePage is #/new-source.
export function NewSourcePage({ onChanged }: { onChanged: () => void }) {
  const { notify } = useNotify();
  return <>
    <div className="detail-actions"><a href={sourcesLink()}>← Back to sources</a></div>
    <SourceFormPanel onCancel={() => navigate(sourcesLink())} onSaved={(change, shown) => {
      const name = change.source.name;
      notify({ key: `source:${name}`, tone: "success", message: `Source ${name} ${change.action}: ${refLabel(change.source)}; ${offersLabel(change)}.` });
      onChanged();
      if (shown) navigate(sourcesLink(name));
    }} />
  </>;
}

function SourceList({ sources, onChanged }: { sources: StoredSource[]; onChanged: () => void }) {
  const [query, setQuery] = useState("");
  const [confirming, setConfirming] = useState("");
  const rows = searchSources(sources, query);
  const deleting = sources.find(source => source.name === confirming);
  return <>
    <section className="panel" aria-label="Sources list">
      <div className="list-controls"><label className="search-field">Search<input type="search" value={query} placeholder="Search sources…" onChange={event => setQuery(event.target.value)} /></label><span className="result-count">{rows.length} {rows.length === 1 ? "result" : "results"}</span></div>
      <div className="table-scroll"><table className="stackable"><thead><tr><th>Source</th><th>Address</th><th>Ref</th><th>Git identity</th><th>Used by</th><th><span className="sr-only">Actions</span></th></tr></thead><tbody>
        {rows.map(source => <tr key={source.name}>
          <td data-label="Source"><a className="resource-name" href={sourcesLink(source.name)}>{source.name}</a></td>
          <td className="mono-id" data-label="Address">{source.url}</td><td data-label="Ref">{refLabel(source)}</td><td data-label="Git identity">{source.identity || "Default"}</td>
          <td data-label="Used by">{sourceTeams(source).map((team, i) => <span key={team}>{i > 0 && ", "}<a href={teamsLink(team)}>{team}</a></span>)}{usedByDefaults(source) && <>{sourceTeams(source).length ? ", " : ""}<span className="description">the defaults</span></>}{!source.usedBy.length && <span className="description">nothing</span>}</td>
          <td className="row-actions"><RowActions>
            <RowAction icon="document" href={sourcesLink(source.name)} label={`Open source ${source.name}`} title="Open" />
            <RowAction icon="edit" href={sourcesLink(source.name, "edit")} label={`Edit source ${source.name}`} title="Edit" />
            <RowAction icon="delete" danger label={`Delete source ${source.name}`} title="Delete…" onClick={() => setConfirming(source.name)} />
          </RowActions></td>
        </tr>)}
      </tbody></table></div>
      {!sources.length ? <div className="empty-state"><h3>No Source is stored</h3><p>Add one with New source, or initialize for the kukeon Source.</p><InitializePrompt onChanged={onChanged} subject="the kukeon Source with the kuke and default teams" /></div>
        : !rows.length && <div className="empty-state"><h3>No matching sources</h3></div>}
    </section>
    {deleting && <DeleteSourceDialog key={deleting.name} source={deleting} onCancel={() => setConfirming("")} onDeleted={() => { setConfirming(""); onChanged(); }} />}
  </>;
}

// SourceDetail is one stored Source: what it offers, with the default
// toggles, the teams that use it, Edit and Delete. saved is the edit that
// just replaced it.
function SourceDetail({ source, sources, saved, onChanged }: { source: StoredSource; sources: Sources; saved?: SourceChange; onChanged: () => void }) {
  const name = source.name;
  const [contents, setContents] = useState<SourceContents>();
  const [pending, setPending] = useState("");
  const [error, setError] = useState<Failure>();
  const [change, setChange] = useState<DefaultsChange>();
  const [confirming, setConfirming] = useState(false);
  const shown = useShown();
  async function act<T>(action: string, path: string, body: unknown, done: (value: T) => void) {
    if (pending) return;
    setPending(action); setError(undefined);
    try { done(await sendJSON<T>(path, body)); } catch (caught) { setError(toFailure(caught)); } finally { setPending(""); }
  }
  const items = sourceItems(contents);
  const toggled = (next: DefaultsChange) => { setChange(next); onChanged(); };
  return <>
    <div className="detail-actions"><a href={sourcesLink()}>← Back to sources</a><div>
      <a className="document-action" href={sourcesLink(name, "edit")}>Edit</a>
      <button type="button" disabled={!!pending} onClick={() => void act<SourceContents>("inspect", sourcesAPI(name, "inspect"), {}, setContents)}>{pending === "inspect" ? "Fetching…" : contents ? "Refresh" : "Show contents"}</button>
      <button type="button" className="danger-action" disabled={!!pending} onClick={() => setConfirming(true)}>Delete</button>
    </div></div>
    {saved && saved.usedBy.length > 0 && <div className="health-sweep-started" role="status"><p>Source {name} {saved.action}. {sourceTeams(saved).length > 0 && <>Reapply each team that uses it to apply the change: {sourceTeams(saved).map((team, i) => <span key={team}>{i > 0 && ", "}<a href={teamsLink(team)}>{team}</a></span>)}. </>}{usedByDefaults(saved) && "The defaults use it too."}</p></div>}
    <section className="panel" aria-label="Source overview">
      <div className="panel-heading"><h2>Overview</h2></div>
      <div className="panel-body"><dl className="details-grid">
        <dt>Address</dt><dd className="mono-id">{source.url}</dd>
        <dt>Ref</dt><dd>{refLabel(source)}</dd>
        <dt>Git identity</dt><dd>{source.identity || "Default"}</dd>
        <dt>Used by</dt><dd>{source.usedBy.length ? <ul className="state-list" aria-label="Used by">{source.usedBy.map(use => <li key={usesLabel(use)}>{use.team ? <><a href={teamsLink(use.team)}>team {use.team}</a> <span className="description">({use.as} {use.name})</span></> : usesLabel(use)}</li>)}</ul> : "nothing"}</dd>
      </dl></div>
    </section>
    {error && <ErrorNotice error={error} kind="Source" />}
    {change && <div className="health-sweep-started" role="status"><p>Defaults {change.action}. {inheritingNote(change)}</p></div>}
    {contents && <section className="panel" aria-label="Source contents">
      <div className="panel-heading"><h2>Contents</h2>{contents.commit && <span className="badge">at {contents.commit.slice(0, 12)}</span>}</div>
      <div className="panel-body">
        <div className="table-scroll"><table aria-label={`Roles in ${name}`}><thead><tr><th>Role</th><th>Path</th><th>Harnesses</th><th>Tasks</th><th>Default</th></tr></thead><tbody>
          {items.roles.map(role => <tr key={role.path}><td>{role.name}</td><td className="mono-id">{role.path}</td><td>{role.harnesses.join(", ") || "any"}</td><td>{role.tasks.map(taskLabel).join(", ") || "—"}</td>
            <td><input type="checkbox" aria-label={`Default role ${role.name}`} checked={isDefault(sources, "role", name, role.path)} disabled={!!pending} onChange={event => void act<DefaultsChange>("toggle", defaultsAPI, toggledDefaults(sources, "role", { name: role.name, source: name, path: role.path }, event.target.checked), toggled)} /></td></tr>)}
        </tbody></table></div>
        {!items.roles.length && <p className="description">No role.</p>}
        <div className="table-scroll"><table aria-label={`Harnesses in ${name}`}><thead><tr><th>Harness</th><th>Path</th><th>Installed</th></tr></thead><tbody>
          {items.harnesses.map(harness => <tr key={harness.path}><td>{harness.name}</td><td className="mono-id">{harness.path}</td>
            <td data-label="Installed">{isInstalledHarness(sources, harness.name) ? <a href={catalogPageLink("blueprints", [defaultRealm, harness.name])}>Blueprint {harness.name}</a> : <span className="description">not installed</span>}{isDefaultHarness(sources, harness.name) && <span className="description"> (a default harness)</span>}</td></tr>)}
        </tbody></table></div>
        {!items.harnesses.length ? <p className="description">No harness.</p> : <p className="description">A harness is a default one, or not, on its Blueprint's page.</p>}
      </div>
    </section>}
    {confirming && <DeleteSourceDialog source={source} onCancel={() => setConfirming(false)} onDeleted={() => { if (shown.current) navigate(sourcesLink()); onChanged(); }} />}
  </>;
}

export function SourcesPage({ name, action, revision, onChanged }: { name?: string; action?: string; revision: number; onChanged: () => void }) {
  const [reads, setReads] = useState(0);
  const [saved, setSaved] = useState<SourceChange>();
  const { notify } = useNotify();
  const refresh = () => { setReads(value => value + 1); onChanged(); };
  const sources = useResource<Sources>(sourcesAPI(), revision + reads);
  // The result of an edit is shown until another page is opened.
  useEffect(() => { setSaved(old => old?.source.name === name ? old : undefined); }, [name]);
  if (!sources.data) return sources.error ? <ErrorNotice error={sources.error} kind="Sources" /> : <p role="status">Loading sources…</p>;
  const source = name ? sources.data.sources.find(item => item.name === name) : undefined;
  return <>
    {/* A failed refresh keeps the page, and with it what was typed in the edit form. */}
    {sources.error && <><ErrorNotice error={sources.error} kind="Sources" /><p className="stale">Stale sources — refresh failed.</p></>}
    {!name ? <SourceList sources={sources.data.sources} onChanged={refresh} />
      : !source ? <>
        <div className="detail-actions"><a href={sourcesLink()}>← Back to sources</a></div>
        {/* A Source just created is not in the list until the next read ends. */}
        {sources.loading ? <p role="status">Loading source…</p> : <ErrorNotice error={{ code: "not_found", message: `No Source ${name} is stored.` }} kind="Source" />}
      </>
      : action === "edit" ? <>
        <div className="detail-actions"><a href={sourcesLink(name)}>← Back to {name}</a></div>
        <SourceFormPanel key={name} existing={source} onCancel={() => navigate(sourcesLink(name))} onSaved={(change, shown) => {
          notify({ key: `source:${name}`, tone: "success", message: `Source ${name} ${change.action}: ${refLabel(change.source)}; ${offersLabel(change)}.` });
          if (shown) { setSaved(change); navigate(sourcesLink(name)); }
          refresh();
        }} />
      </>
      : <SourceDetail key={name} source={source} sources={sources.data} saved={saved?.source.name === name ? saved : undefined} onChanged={refresh} />}
  </>;
}
