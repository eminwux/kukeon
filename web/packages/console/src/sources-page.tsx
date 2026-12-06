import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { Button, Checkbox, ConfirmDialog, DataTable, FactList, Field, Input, Menu, Notice, RowAction, RowActions, Section, buttonClass, type Column } from "@kukeon/ui";
import { CreateLink, ListPagination, ListState, ResultCount, StaleNotice, collectionState, pageRows, shownPage } from "./list-parts";
import { headingAction } from "./heading-action.mjs";
import { HeadingActions } from "./page-heading";
import { shortCommit } from "./harnesses.mjs";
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

// SourceDialog is a Source's confirmation (#1952): the Source as its one fact, the confirm button named for the
// action, red when it deletes.
function SourceDialog({ title, name, confirm, enabled, danger = false, children, onCancel, onConfirm }: { title: string; name: string; confirm: string; enabled: boolean; danger?: boolean; children: ReactNode; onCancel: () => void; onConfirm: () => void }) {
  return <ConfirmDialog title={title} facts={[{ term: "Source", value: <code>{name}</code> }]} confirm={confirm} enabled={enabled} danger={danger} onCancel={onCancel} onConfirm={onConfirm}>{children}</ConfirmDialog>;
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
  return <SourceDialog title="Delete source" name={source.name} danger confirm={pending ? "Deleting…" : "Delete source"} enabled={acknowledged && !used && !pending} onCancel={onCancel} onConfirm={() => void remove()}>
    {used ? <>
      <p>This Source cannot be deleted while it is used by:</p>
      <ul className="state-list" aria-label="Used by">{source.usedBy.map(use => <li key={usesLabel(use)}>{usesLabel(use)}</li>)}</ul>
    </> : <>
      <p>Deletes the stored Source. The Git repository is not changed. No team and no default uses it.</p>
      <Checkbox checked={acknowledged} onChange={event => setAcknowledged(event.target.checked)} label={`I understand this deletes Source ${source.name}.`} />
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
  // The Source form (#1952): Fields capped at --form-max and the shared Buttons, on the page rather than in a panel.
  return <section className="source-form" aria-label={title}>
      <form className="resource-form" aria-label={`${title} form`} method="post" autoComplete="off" aria-busy={pending} onSubmit={submit}>
        <p className="description">Fetches the repository with the git identity, as the account running <code>kuke serve</code>, and {existing ? <>replaces the stored Source. Git settings this form does not show are kept.</> : <>stores it: <code>kuke create source</code>.</>} Without a ref the remote's default branch is stored.</p>
        <div className="schema-fields">
          <Field label="Name" required={!existing} hint={existing ? "The name cannot be changed." : undefined}><Input value={form.name} readOnly={!!existing} disabled={pending} placeholder="agents" spellCheck={false} onChange={event => set({ name: event.target.value })} /></Field>
          <Field label="Address" required><Input value={form.url} disabled={pending} placeholder="github.com/owner/repo" spellCheck={false} onChange={event => set({ url: event.target.value })} /></Field>
          <RefFields kind={form.refKind} value={form.ref} disabled={pending} onChange={(refKind, ref) => set({ refKind, ref })} />
          <GitIdentitySelect value={form.identity} disabled={pending} onChange={identity => set({ identity })} />
        </div>
        {(form.name || form.url) && !!errors.length && <ul className="setup-error">{errors.map(message => <li key={message}>{message}</li>)}</ul>}
        <div className="form-actions">
          <Button type="submit" variant="primary" disabled={pending || !!errors.length}>{pending ? existing ? "Saving…" : "Storing…" : existing ? "Save source" : "Store source"}</Button>
          <Button disabled={pending} onClick={onCancel}>Cancel</Button>
        </div>
        {taken ? <Notice tone="danger" title="Source already exists"><p>A Source named <code>{taken}</code> is already stored. Nothing was written. <a href={sourcesLink(taken)}>Open it</a> to edit it.</p></Notice>
          : error && <ErrorNotice error={error} kind="Source" />}
      </form>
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
    <HeadingActions back={<a className="page-back" href={sourcesLink()}>← Back to sources</a>} />
    <SourceFormPanel onCancel={() => navigate(sourcesLink())} onSaved={(change, shown) => {
      const name = change.source.name;
      notify({ key: `source:${name}`, tone: "success", message: `Source ${name} ${change.action}: ${refLabel(change.source)}; ${offersLabel(change)}.` });
      onChanged();
      if (shown) navigate(sourcesLink(name));
    }} />
  </>;
}

// The Sources list (#1952): the shared list parts, and Initialize beside New source when no Source is stored.
function SourceList({ sources, error, onRetry, onChanged }: { sources?: StoredSource[]; error?: Failure; onRetry: () => void; onChanged: () => void }) {
  const [query, setQuery] = useState("");
  const [confirming, setConfirming] = useState("");
  const [page, setPage] = useState(0);
  const all = sources ?? [];
  const rows = searchSources(all, query);
  const currentPage = shownPage(page, rows.length);
  const deleting = all.find(source => source.name === confirming);
  const state = collectionState({ loaded: !!sources, error, total: all.length, matching: rows.length });
  const create = headingAction({ view: "sources", scope: [] });
  const columns: Column<StoredSource>[] = [
    { key: "source", header: "Source", cell: source => <a className="resource-name" href={sourcesLink(source.name)}>{source.name}</a> },
    { key: "address", header: "Address", kind: "mono", cell: source => source.url },
    { key: "ref", header: "Ref", cell: source => refLabel(source) },
    { key: "identity", header: "Git identity", cell: source => source.identity || "Default" },
    { key: "used", header: "Used by", cell: source => <>{sourceTeams(source).map((team, i) => <span key={team}>{i > 0 && ", "}<a href={teamsLink(team)}>{team}</a></span>)}{usedByDefaults(source) && <>{sourceTeams(source).length ? ", " : ""}<span className="description">the defaults</span></>}{!source.usedBy.length && <span className="description">nothing</span>}</> },
  ];
  return <>
    <section className="list-panel" aria-label="Sources list" aria-busy={!sources}>
      <div className="list-controls"><label className="search-field">Search<Input type="search" value={query} placeholder="Search sources…" onChange={event => { setQuery(event.target.value); setPage(0); }} /></label><ResultCount count={state ? 0 : rows.length} /></div>
      {sources && state !== "failed" && <StaleNotice error={error} noun="sources" onRetry={onRetry} />}
      {state ? <ListState state={state} noun="sources" about={<>A Source is a Git repository of roles and harnesses that teams are built from.</>}
          create={create && <span className="collection-state-actions"><CreateLink label={create.label} route={create.route} /><InitializePrompt secondary onChanged={onChanged} subject="the kukeon Source with the kuke and default teams" /></span>}
          error={error} onClear={() => { setQuery(""); setPage(0); }} onRetry={onRetry} />
        : <DataTable label="Sources table" columns={columns} rows={pageRows(rows, currentPage)} rowKey={source => source.name} actions={source => <RowActions>
            <RowAction icon="document" href={sourcesLink(source.name)} label={`Open source ${source.name}`} title="Open" />
            <RowAction icon="edit" href={sourcesLink(source.name, "edit")} label={`Edit source ${source.name}`} title="Edit" />
            <RowAction icon="delete" danger label={`Delete source ${source.name}`} title="Delete…" onClick={() => setConfirming(source.name)} />
          </RowActions>} />}
      <ListPagination page={currentPage} count={rows.length} label="Sources pages" onPage={setPage} />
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
  const used: { key: string; team?: string; role: string }[] = source.usedBy.map(use => ({ key: usesLabel(use), team: use.team || undefined, role: use.team ? `${use.as} ${use.name}`.trim() : usesLabel(use) }));
  return <>
    <HeadingActions back={<a className="page-back" href={sourcesLink()}>← Back to sources</a>}>
      <a className={buttonClass({})} href={sourcesLink(name, "edit")}>Edit</a>
      <Button disabled={!!pending} onClick={() => void act<SourceContents>("inspect", sourcesAPI(name, "inspect"), {}, setContents)}>{pending === "inspect" ? "Fetching…" : contents ? "Refresh" : "Show contents"}</Button>
      <Menu label="More actions" icon="more" items={[{ label: "Delete…", danger: true, disabled: !!pending, onSelect: () => setConfirming(true) }]} />
    </HeadingActions>
    {saved && saved.usedBy.length > 0 && <Notice><p>Source {name} {saved.action}. {sourceTeams(saved).length > 0 && <>Reapply each team that uses it to apply the change: {sourceTeams(saved).map((team, i) => <span key={team}>{i > 0 && ", "}<a href={teamsLink(team)}>{team}</a></span>)}. </>}{usedByDefaults(saved) && "The defaults use it too."}</p></Notice>}
    <div className="resource-sections">
      <Section title="Overview" label="Source overview">
        <FactList facts={[
          { term: "Address", value: source.url, mono: true },
          { term: "Ref", value: refLabel(source) },
          { term: "Git identity", value: source.identity || "Default" },
        ]} />
      </Section>
      {/* Who uses the Source (#1952): a table with Team and Role columns, not a list drawn as rows. */}
      <Section title="Used by" label="Source used by">
        {used.length ? <DataTable label="Used by" rows={used} rowKey={use => use.key} columns={[
          { key: "team", header: "Team", cell: use => use.team ? <a href={teamsLink(use.team)}>{use.team}</a> : <span className="description">—</span> },
          { key: "role", header: "Role", cell: use => use.role },
        ]} /> : <p className="description">Nothing uses this Source.</p>}
      </Section>
      {error && <ErrorNotice error={error} kind="Source" />}
      {change && <Notice><p>Defaults {change.action}. {inheritingNote(change)}</p></Notice>}
      {contents && <Section title="Contents" label="Source contents" actions={contents.commit && <span className="source-note mono-id" title={contents.commit}>at {shortCommit(contents.commit)}</span>}>
        {items.roles.length ? <DataTable label={`Roles in ${name}`} rows={items.roles} rowKey={role => role.path} columns={[
          { key: "role", header: "Role", cell: role => role.name },
          { key: "path", header: "Path", kind: "mono", cell: role => role.path },
          { key: "harnesses", header: "Harnesses", cell: role => role.harnesses.join(", ") || "any" },
          { key: "tasks", header: "Tasks", cell: role => role.tasks.map(taskLabel).join(", ") || "—" },
          { key: "default", header: "Default", cell: role => <label className="table-check"><input type="checkbox" aria-label={`Default role ${role.name}`} checked={isDefault(sources, "role", name, role.path)} disabled={!!pending} onChange={event => void act<DefaultsChange>("toggle", defaultsAPI, toggledDefaults(sources, "role", { name: role.name, source: name, path: role.path }, event.target.checked), toggled)} /></label> },
        ]} /> : <p className="description">No role.</p>}
        {items.harnesses.length ? <DataTable label={`Harnesses in ${name}`} rows={items.harnesses} rowKey={harness => harness.path} columns={[
          { key: "harness", header: "Harness", cell: harness => harness.name },
          { key: "path", header: "Path", kind: "mono", cell: harness => harness.path },
          { key: "installed", header: "Installed", cell: harness => <>{isInstalledHarness(sources, harness.name) ? <a href={catalogPageLink("blueprints", [defaultRealm, harness.name])}>Blueprint {harness.name}</a> : <span className="description">not installed</span>}{isDefaultHarness(sources, harness.name) && <span className="description"> (a default harness)</span>}</> },
        ]} /> : <p className="description">No harness.</p>}
        {items.harnesses.length > 0 && <p className="description">A harness is a default one, or not, on its Blueprint's page.</p>}
      </Section>}
    </div>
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
  // The list draws its own loading, failed and stale states (#1952).
  if (!name) return <SourceList sources={sources.data?.sources} error={sources.error} onRetry={refresh} onChanged={refresh} />;
  if (!sources.data) return sources.error ? <ErrorNotice error={sources.error} kind="Sources" /> : <p role="status">Loading sources…</p>;
  const source = sources.data.sources.find(item => item.name === name);
  return <>
    {/* A failed refresh keeps the page, and with it what was typed in the edit form. */}
    {sources.error && <><ErrorNotice error={sources.error} kind="Sources" /><p className="stale">Stale sources — refresh failed.</p></>}
    {!source ? <>
        <HeadingActions back={<a className="page-back" href={sourcesLink()}>← Back to sources</a>} />
        {/* A Source just created is not in the list until the next read ends. */}
        {sources.loading ? <p role="status">Loading source…</p> : <ErrorNotice error={{ code: "not_found", message: `No Source ${name} is stored.` }} kind="Source" />}
      </>
      : action === "edit" ? <>
        <HeadingActions back={<a className="page-back" href={sourcesLink(name)}>← Back to {name}</a>} />
        <SourceFormPanel key={name} existing={source} onCancel={() => navigate(sourcesLink(name))} onSaved={(change, shown) => {
          notify({ key: `source:${name}`, tone: "success", message: `Source ${name} ${change.action}: ${refLabel(change.source)}; ${offersLabel(change)}.` });
          if (shown) { setSaved(change); navigate(sourcesLink(name)); }
          refresh();
        }} />
      </>
      : <SourceDetail key={name} source={source} sources={sources.data} saved={saved?.source.name === name ? saved : undefined} onChanged={refresh} />}
  </>;
}
