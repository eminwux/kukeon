import { Fragment, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { ErrorNotice, useResource, type Failure } from "./request";
import { useFailureReport, useNotify } from "./notifications";
import { RowAction, RowActions, StoredDisclosure, useModalDialog } from "@kukeon/ui";
import { connectorCatalogLink, identitiesLink, sendJSON, toFailure } from "./connector-ui";
import { stateResolved } from "./connectors.mjs";
import { when } from "./schedule";
import { scheduleText } from "./schedule-format.mjs";
import { OutcomeNotice, PlanView } from "./team-plan";
import { TeamUpdatePanel, UpdatedNotice } from "./team-update";
import { TeamWizard } from "./team-wizard";
import { InitializePrompt } from "./initialize";
import { connectorsDigest, deleteSummary, exportAPI, listOrigin, roleConnectors, roleHarnessesCell, searchTeams, sourceAddress, sourcesDigest, systemTeam, taskState, teamConfigLinks, teamsAPI } from "./teams.mjs";
import type { ConfigLink as ConfigLinkData, DeleteResult, RoleConnectorView, TeamDetail, TeamOutcome, TeamSummary, TeamView, UpdateResult, ViewSource, ViewTask } from "./teams.mjs";
import { configPageLink, sourcesLink, teamsLink } from "./routes";

// The Teams pages (#1618, #1644, #1920). The page heading opens the New team wizard; a
// team's page is built around its roles and shows the whole setup as it composes, with Edit, Export,
// Reapply, Update and Delete. Every action posts to the teams API, which runs the
// same code as `kuke team`: the server fetches, composes and applies, as the
// account running `kuke serve`.

// RoleConnectors is what each Config of the team resolves per connector (#1649, AC8), the rows of kuke team
// connector list: the method, the identity and the level it comes from, and whether the team's role entry or
// the role's definition asks for it.
function RoleConnectors({ rows, configs }: { rows: RoleConnectorView[]; configs: TeamDetail["configs"] }) {
  if (!rows.length) return <p className="description">No Config of the team reports its connectors yet.</p>;
  const scopeOf = (name: string) => configs.find(config => config.name === name)?.scope;
  return <div className="table-scroll"><table aria-label="Connectors per role"><thead><tr><th>Role</th><th>Config</th><th>Connector</th><th>Method</th><th>Identity</th><th>From</th><th>Asked by</th></tr></thead><tbody>
    {rows.map(row => { const scope = scopeOf(row.config); const unresolved = row.state !== stateResolved; return <tr key={`${row.config}/${row.connector}`}>
      <td><code>{row.role}</code></td>
      <td>{scope ? <a className="resource-name mono-id" href={configPageLink(scope, row.config)}>{row.config}</a> : <span className="mono-id">{row.config}</span>}</td>
      <td><a className="resource-name" href={connectorCatalogLink(row.connector)}>{row.connector}</a></td>
      <td>{row.method || "—"}</td>
      <td>{unresolved ? <a className="badge needs-connector" href={identitiesLink(row.connector)}>Needs identity</a> : <span className="mono-id">{row.identity || "—"}</span>}</td>
      <td>{row.origin || "—"}</td>
      <td>{row.setByTeam ? "Team" : "Role definition"}</td>
    </tr>; })}
  </tbody></table></div>;
}

// deleteTeam is the delete a row and a team's page send once confirmed.
function deleteTeam(name: string): Promise<DeleteResult> {
  return sendJSON<DeleteResult>(teamsAPI(name, "delete"), {});
}

// DeletedTeam reports what a delete removed and what it left.
function DeletedTeam({ name, result, children }: { name: string; result: DeleteResult; children?: ReactNode }) {
  const done = deleteSummary(result);
  return <section className="panel" aria-label="Deleted team"><div className="panel-body">
    <p role="status">Team <code>{name}</code> deleted.</p>
    {!!done.removed.length && <><h3>Removed</h3><ul className="state-list">{done.removed.map(item => <li key={item} className="mono-id">{item}</li>)}</ul></>}
    {!!done.liveCells.length && <><h3>Cells still running</h3><ul className="state-list">{done.liveCells.map(item => <li key={item} className="mono-id">{item}</li>)}</ul></>}
    {!!done.keptVolumes.length && <><h3>State volumes kept</h3><ul className="state-list">{done.keptVolumes.map(item => <li key={item} className="mono-id">{item}</li>)}</ul><p className="description">Delete them with <code>kuke delete volume</code> when no longer needed.</p></>}
    {children}
  </div></section>;
}

function TeamList({ teams, onChanged }: { teams: TeamSummary[]; onChanged: () => void }) {
  const [query, setQuery] = useState("");
  const [confirming, setConfirming] = useState<TeamSummary>();
  const [pending, setPending] = useState("");
  const [error, setError] = useState<Failure>();
  const [deleted, setDeleted] = useState<{ name: string; result: DeleteResult }>();
  const { notify } = useNotify();
  const { report } = useFailureReport();
  const rows = searchTeams(teams, query);
  async function remove(name: string) {
    if (pending) return;
    setPending(name); setError(undefined); setDeleted(undefined);
    try {
      setDeleted({ name, result: await deleteTeam(name) });
      notify({ key: `team-delete:${name}`, tone: "success", message: `Team ${name} deleted.` });
      onChanged();
    } catch (caught) { report(toFailure(caught), { key: `team-delete:${name}`, title: `Team not deleted: ${name}` }, setError); }
    finally { setConfirming(undefined); setPending(""); }
  }
  return <>
    {error && <ErrorNotice error={error} kind="Team" />}
    {deleted && <DeletedTeam name={deleted.name} result={deleted.result} />}
    <section className="panel" aria-label="Teams list">
      <div className="list-controls"><label className="search-field">Search<input type="search" value={query} placeholder="Search teams…" onChange={event => setQuery(event.target.value)} /></label><span className="result-count">{rows.length} {rows.length === 1 ? "result" : "results"}</span></div>
      <div className="table-scroll"><table className="stackable"><thead><tr><th>Team</th><th>Project</th><th>Roles</th><th>Harnesses</th><th>Configs</th><th><span className="sr-only">Actions</span></th></tr></thead><tbody>
        {rows.map(team => <tr key={team.name}>
          <td data-label="Team"><a className="resource-name" href={teamsLink(team.name)}>{team.name}</a>{team.system && <> <span className="badge">system</span></>}</td>
          <td data-label="Project">{team.projectUrl ? <>{team.projectUrl} <span className="description">{team.projectRef}</span></> : "—"}</td>
          <td data-label="Roles">{team.rolesInherited ? <span className="description">defaults</span> : team.roles.join(", ") || "none"}</td>
          <td data-label="Harnesses">{team.harnessesInherited ? <span className="description">defaults</span> : team.harnesses.join(", ") || "none"}</td>
          <td data-label="Configs">{team.configs.length}</td>
          <td className="row-actions"><RowActions busy={pending === team.name}>
            <RowAction icon="document" href={teamsLink(team.name)} label={`Open team ${team.name}`} title="Open" />
            <RowAction icon="edit" href={teamsLink(team.name, "edit")} label={`Edit team ${team.name}`} title="Edit" />
            {!team.system && <RowAction icon="delete" danger label={`Delete team ${team.name}`} title="Delete…" disabled={!!pending} busy={pending === team.name} onClick={() => setConfirming(team)} />}
          </RowActions></td>
        </tr>)}
      </tbody></table></div>
      {!teams.length ? <div className="empty-state"><h3>No team is stored</h3><p>Initialize stores the kuke team and the default team, or add one with New team.</p><InitializePrompt onChanged={onChanged} /></div>
        : !rows.length && <div className="empty-state"><h3>No matching teams</h3></div>}
    </section>
    {confirming && <DeleteTeamDialog team={confirming} pending={pending === confirming.name} onCancel={() => setConfirming(undefined)} onConfirm={() => void remove(confirming.name)} />}
  </>;
}

function DeleteTeamDialog({ team, pending, onCancel, onConfirm }: { team: TeamSummary; pending: boolean; onCancel: () => void; onConfirm: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [acknowledged, setAcknowledged] = useState(false);
  useModalDialog(dialog);
  return <dialog className="cell-action-dialog" ref={dialog} aria-labelledby="team-delete-title" aria-describedby="team-delete-description" onCancel={event => { event.preventDefault(); onCancel(); }}>
    <form onSubmit={event => { event.preventDefault(); if (acknowledged) onConfirm(); }}>
      <h2 id="team-delete-title">Delete team</h2>
      <p id="team-delete-description">Deletes the team's {team.configs.length} Configs, the shared blueprints no other Config uses, and the team. Cells and volumes stay; the result lists the cells still running and the state volumes kept.</p>
      <dl className="cell-action-target"><dt>Team</dt><dd><code>{team.name}</code></dd></dl>
      <label className="cell-action-acknowledgment"><input type="checkbox" checked={acknowledged} onChange={event => setAcknowledged(event.target.checked)} />I understand this deletes team {team.name} and its Configs.</label>
      <div className="cell-action-dialog-buttons">
        <button type="button" onClick={onCancel}>Cancel</button>
        <button className="danger-action" type="submit" disabled={!acknowledged || pending}>{pending ? "Deleting…" : "Confirm Delete"}</button>
      </div>
    </form>
  </dialog>;
}

// Origin is a list's badge: the team declares it, or inherits it from the
// defaults.
function Origin({ list }: { list: { inherited: boolean } }) {
  const origin = listOrigin(list);
  return <span className={`badge team-origin team-origin-${origin}`}>{origin}</span>;
}

function SourceLink({ source }: { source: ViewSource }) {
  return source.stored ? <a className="resource-name" href={sourcesLink(source.stored)}>{source.stored}</a> : <span className="description">defined by the team</span>;
}

// ConfigLink links a Config to its page, or names it when the view has not its scope.
function ConfigLink({ config }: { config: ConfigLinkData }) {
  return config.scope ? <a className="resource-name mono-id" href={configPageLink(config.scope, config.name)}>{config.name}</a> : <span className="mono-id">{config.name}</span>;
}

function ConfigLinks({ configs }: { configs: ConfigLinkData[] }) {
  return configs.length ? <span className="team-config-links">{configs.map(config => <ConfigLink key={config.name} config={config} />)}</span> : <>—</>;
}

// SourcesTable is the team's sources (#1920): the project first, marked project, then the others. A source
// the team names other than its stored Source keeps that name below the link.
function SourcesTable({ project, items }: { project?: ViewSource; items: ViewSource[] }) {
  const rows = [...(project ? [{ source: project, project: true }] : []), ...items.map(source => ({ source, project: false }))];
  return <div className="table-scroll"><table className="stackable team-sources" aria-label="Team sources"><thead><tr><th>Name</th><th>Address</th><th>Ref</th><th>Clone path</th><th>Git identity</th></tr></thead><tbody>
    {rows.map(({ source, project }) => <tr key={`${project ? "project" : "source"}/${source.alias}`}>
      <td><SourceLink source={source} />{project && <> <span className="badge">project</span></>}{!source.declared && <> <span className="description">(stored, not listed)</span></>}
        {source.alias !== source.stored && !project && <span className="team-cell-note">as <code>{source.alias}</code></span>}</td>
      <td data-label="Address" className="mono-id">{sourceAddress(source.url) || "—"}</td>
      <td data-label="Ref">{source.ref || "the Source's"}</td>
      <td data-label="Clone path" className="mono-id">{source.clonePath || "—"}</td>
      <td data-label="Git identity">{source.identity || "Default"}</td>
    </tr>)}
  </tbody></table></div>;
}

// TeamFacts is Team overview's row of facts: where the team comes from, its realm and how many Configs it has.
// Without the view, the project comes from the summary.
function TeamFacts({ summary, view }: { summary: TeamSummary; view?: TeamDetail }) {
  const project = view ? view.project : summary.projectUrl ? { url: summary.projectUrl, ref: summary.projectRef, stored: undefined } : undefined;
  const address = sourceAddress(project?.url);
  return <dl className="team-facts">
    <div><dt>Project</dt><dd>{project ? <>{project.stored && <><a className="resource-name" href={sourcesLink(project.stored)}>{project.stored}</a> </>}<span className={project.stored ? "team-fact-muted mono-id" : "mono-id"}>{address}</span></> : <span className="team-fact-muted">No project</span>}</dd></div>
    {project && <div><dt>Ref</dt><dd>{project.ref || "the Source's"}</dd></div>}
    <div><dt>Realm</dt><dd>{summary.realm}</dd></div>
    <div><dt>Configs</dt><dd>{summary.configs.length}</dd></div>
  </dl>;
}

// RolesTable is the page's lead (#1920): per role, what it runs, whether its connectors resolve, and the Configs
// it produces. A Config of the team that belongs to no role row and no task goes in a last row, "other".
function RolesTable({ view, links }: { view: TeamDetail; links: ReturnType<typeof teamConfigLinks> }) {
  const connectorRows = view.connectors.roles ?? [];
  if (!view.roles.items.length && !links.other.length) return <div className="panel-body"><p className="description">No role.</p></div>;
  return <div className="table-scroll"><table className="stackable team-roster" aria-label="Team roles"><thead><tr><th>Role</th><th>From</th><th>Harness</th><th>Tasks</th><th>Connectors</th><th>Configs</th></tr></thead><tbody>
    {view.roles.items.map(role => {
      const connectors = roleConnectors(connectorRows, role.name);
      const harnesses = roleHarnessesCell(role);
      return <tr key={role.name}>
        <td><span className="team-role-name">{role.name}</span>{!!role.image.length && <span className="team-cell-note">needs {role.image.join(", ")}</span>}</td>
        <td data-label="From"><code>{role.source}</code><span className="team-cell-note mono-id">{role.path}</span></td>
        <td data-label="Harness">{harnesses.names}{harnesses.from && <span className="team-cell-note">{harnesses.from}</span>}</td>
        <td data-label="Tasks">{role.allTasks ? "all it declares" : role.selected.map(task => task.name).join(", ") || "none"}</td>
        <td data-label="Connectors">{connectors.needs.length ? connectors.needs.map(name => <a key={name} className="badge needs-connector" href={identitiesLink(name)}>{name} needs an identity</a>)
          : connectors.rows ? `${connectors.count} ${connectors.count === 1 ? "connector" : "connectors"}, resolved` : "—"}</td>
        <td data-label="Configs"><ConfigLinks configs={links.byRole[role.name] ?? []} /></td>
      </tr>;
    })}
    {!!links.other.length && <tr>
      <td><span className="team-role-name">other</span></td>
      <td data-label="From">—</td><td data-label="Harness">—</td><td data-label="Tasks">—</td><td data-label="Connectors">—</td>
      <td data-label="Configs"><ConfigLinks configs={links.other} /></td>
    </tr>}
  </tbody></table></div>;
}

// TasksTable is one row per task Config (#1920); the full schedule is on the Config's page. A task's last error
// is a line under its row.
function TasksTable({ tasks }: { tasks: ViewTask[] }) {
  return <>
    <div className="table-scroll"><table className="stackable team-schedule" aria-label="Team tasks"><thead><tr><th>Task</th><th>State</th><th>Schedule</th><th>Next fire</th><th>Last fire</th><th>Config</th></tr></thead><tbody>
      {tasks.map(task => {
        const state = taskState(task);
        const error = task.status?.lastError;
        return <Fragment key={task.config}>
          <tr className={error ? "team-task-failed" : undefined}>
            <td><span className="team-role-name">{task.role} / {task.task}</span>{task.harness && <span className="team-cell-note">on {task.harness}</span>}</td>
            <td data-label="State"><span className={`state-badge${state.tone ? ` tone-${state.tone}` : ""}`}>{state.tone && <span className="state-dot" aria-hidden="true" />}{state.label}</span></td>
            <td data-label="Schedule" className="mono-id">{task.schedule ? scheduleText(task.schedule) : "—"}</td>
            <td data-label="Next fire">{!task.schedule || task.schedule.suspend ? "—" : when(task.status?.nextScheduleTime)}</td>
            <td data-label="Last fire">{when(task.status?.lastScheduleTime)}</td>
            <td data-label="Config"><ConfigLink config={{ name: task.config, scope: task.scope }} /></td>
          </tr>
          {error && <tr className="team-task-error"><td colSpan={6}><span className="health-last-error">Last error: {error}</span></td></tr>}
        </Fragment>;
      })}
    </tbody></table></div>
    <p className="description team-panel-foot">Concurrency, active cells and skipped fires are on each Config's page.</p>
  </>;
}

// TeamOverview is the team page, built around its roles (#1920; #1644 AC3): Team overview with the facts and
// notes, Roles, Tasks, and the reference detail — Connectors, Sources and harnesses — collapsed behind a
// one-line digest. Each list is marked declared or inherited.
function TeamOverview({ name, data, readError, refChanged, onChanged, onUpdating }: { name: string; data: TeamView; readError?: Failure; refChanged: boolean; onChanged: () => void; onUpdating: () => void }) {
  const [pending, setPending] = useState("");
  const [error, setError] = useState<Failure>();
  const [applied, setApplied] = useState<TeamOutcome>();
  const [confirming, setConfirming] = useState(false);
  const [deleted, setDeleted] = useState<DeleteResult>();
  const [updating, setUpdating] = useState(false);
  const [updated, setUpdated] = useState<UpdateResult>();
  const updateButton = useRef<HTMLButtonElement>(null);
  const { notify } = useNotify();
  const { report } = useFailureReport();
  const summary = data.summary;
  const view: TeamDetail | undefined = data.view;
  function startUpdate() {
    setError(undefined); setApplied(undefined); setUpdated(undefined); setUpdating(true);
    onUpdating();
  }
  // Closing the panel puts the focus back where it was opened from.
  function closeUpdate() {
    setUpdating(false);
    window.requestAnimationFrame(() => updateButton.current?.focus());
  }
  async function reapply() {
    if (pending) return;
    setPending("reapply"); setError(undefined); setUpdated(undefined);
    try {
      const outcome = await sendJSON<TeamOutcome>(teamsAPI(name, "reapply"), {});
      setApplied(outcome);
      notify({ key: `team-reapply:${name}`, tone: "success", message: `Team ${name} reapplied.` });
      onChanged();
    } catch (caught) { report(toFailure(caught), { key: `team-reapply:${name}`, title: `Team not reapplied: ${name}` }, setError); }
    finally { setPending(""); }
  }
  async function remove() {
    setPending("delete"); setError(undefined);
    try {
      const result = await deleteTeam(name);
      setConfirming(false); setDeleted(result);
      notify({ key: `team-delete:${name}`, tone: "success", message: `Team ${name} deleted.` });
      onChanged();
    } catch (caught) { setConfirming(false); report(toFailure(caught), { key: `team-delete:${name}`, title: `Team not deleted: ${name}` }, setError); }
    finally { setPending(""); }
  }
  if (deleted) return <DeletedTeam name={name} result={deleted}><a href={teamsLink()}>Back to teams</a></DeletedTeam>;
  const configScope = (config: string) => view?.configs.find(item => item.name === config)?.scope;
  const links = teamConfigLinks(summary, view);
  const connectors = view ? connectorsDigest(view.connectors.roles) : undefined;
  return <>
    {readError && <ErrorNotice error={readError} kind="Team" />}
    <div className="detail-actions"><a href={teamsLink()}>← Back to teams</a><div>
      <a className="document-action" href={teamsLink(name, "edit")}>Edit</a>
      <a className="document-action" href={teamsLink(name, "export")}>Export</a>
      <button type="button" disabled={!!pending} onClick={() => void reapply()}>{pending === "reapply" ? "Reapplying…" : "Reapply"}</button>
      {!summary.system && <button type="button" ref={updateButton} aria-expanded={updating} disabled={!!pending || updating} onClick={startUpdate}>Update</button>}
      {!summary.system && <button type="button" className="danger-action" disabled={!!pending} onClick={() => setConfirming(true)}>Delete</button>}
    </div></div>
    <section className="panel team-summary" aria-label="Team overview">
      <div className="panel-body">
        <TeamFacts summary={summary} view={view} />
        <p className="description">Reapply rebuilds the team from the stored Team and its recorded source commits: the same source versions, without reading the repository's <code>kuketeam.yaml</code>. {summary.system ? <>New versions come with <code>kuke team init --upgrade</code>.</> : "Update previews newer versions, and that file, before anything changes."}</p>
        {refChanged && !updating && <div className="team-ref-changed" role="note"><p>The project ref changed. The repository's <code>kuketeam.yaml</code> at the new ref is only read by an update.</p><button type="button" disabled={!!pending} onClick={startUpdate}>Preview update</button></div>}
        {summary.system && <p className="description">The {summary.name} system team cannot be deleted; reset it with <code>kuke team init --force</code>.</p>}
        {view?.unresolved && <div className="error" role="alert"><strong>The team does not resolve</strong><p>{view.unresolved}</p></div>}
        {data.problem && <div className="error" role="alert"><strong>The team's setup could not be read</strong><p>{data.problem}</p></div>}
      </div>
    </section>
    {error && <ErrorNotice error={error} kind="Team" />}
    {applied && <OutcomeNotice outcome={applied} />}
    {updated && <UpdatedNotice updated={updated} />}
    {updating && <TeamUpdatePanel name={name} onClose={closeUpdate} onApplied={result => { closeUpdate(); setUpdated(result); onChanged(); }} />}
    {view && <>
      <section className="panel" aria-label="Roles">
        <div className="panel-heading"><h2>Roles</h2><Origin list={view.roles} /></div>
        <RolesTable view={view} links={links} />
      </section>
      {!!view.tasks.length && <section className="panel" aria-label="Tasks">
        <div className="panel-heading"><h2>Tasks</h2><span className="badge">{view.tasks.length}</span></div>
        <TasksTable tasks={view.tasks} />
      </section>}
      <StoredDisclosure id="team-connectors" title="Connectors" label="Connectors" badge={<Origin list={view.connectors} />}
        summary={connectors?.needs ? <span className="disclosure-required">{connectors.text}</span> : connectors?.text}>
        <div className="panel-body">
          {view.connectors.items.length ? <p className="team-choices"><span className="team-fact-muted">The team's choices: </span>{view.connectors.items.map((c, i) => <Fragment key={c.name}>{i > 0 && "; "}<code>{c.name}</code> <span className="description">{c.method || "default method"}, {c.identity || "identity from the scope defaults"}</span></Fragment>)}</p>
            : <p className="description team-choices">No connector choice: every connector uses its default method and the scope defaults' identity.</p>}
          <RoleConnectors rows={view.connectors.roles ?? []} configs={view.configs} />
        </div>
      </StoredDisclosure>
      <StoredDisclosure id="team-sources" title="Sources and harnesses" label="Sources and harnesses" summary={sourcesDigest(view)}>
        <div className="panel-body">
          <div className="team-subhead"><h3>Sources</h3><Origin list={view.sources} /></div>
          {view.project || view.sources.items.length ? <SourcesTable project={view.project} items={view.sources.items} /> : <p className="description">No project and no source.</p>}
          {view.sources.inherited && <p className="description">The team lists no sources: its roles and harnesses read stored Sources by name.</p>}
          <div className="team-subhead"><h3>Harnesses</h3><Origin list={view.harnesses} /></div>
          {view.harnesses.items.length ? <ul className="state-list" aria-label="Team harnesses">{view.harnesses.items.map(h => <li key={h.name}>{h.name}</li>)}</ul> : <p className="description">No harness.</p>}
        </div>
      </StoredDisclosure>
    </>}
    {!view && <section className="panel" aria-label="Configs">
      <div className="panel-heading"><h2>Configs</h2><span className="badge">{summary.configs.length}</span></div>
      <div className="panel-body">{summary.configs.length ? <ul className="state-list">{summary.configs.map(config => { const scope = configScope(config); return <li key={config}>{scope ? <a className="resource-name" href={configPageLink(scope, config)}>{config}</a> : <span className="mono-id">{config}</span>}</li>; })}</ul> : <p className="description">none</p>}</div>
    </section>}
    {applied && <PlanView plan={applied.plan} title="Applied" />}
    {confirming && <DeleteTeamDialog team={summary} pending={pending === "delete"} onCancel={() => setConfirming(false)} onConfirm={() => void remove()} />}
  </>;
}

// ExportPage is kuke team export NAME (AC5): the team as a kuketeam.yaml,
// with the command's two options, Copy and Download.
function ExportPage({ name, revision }: { name: string; revision: number }) {
  const [hostFields, setHostFields] = useState(false);
  const [explicit, setExplicit] = useState(false);
  const exported = useResource<{ document: string }>(exportAPI(name, { hostFields, explicit }), revision);
  const [copied, setCopied] = useState(false);
  const document = exported.data?.document ?? "";
  const href = useMemo(() => document ? URL.createObjectURL(new Blob([document], { type: "application/yaml" })) : "", [document]);
  useEffect(() => () => { if (href) URL.revokeObjectURL(href); }, [href]);
  async function copy() {
    try { await navigator.clipboard.writeText(document); setCopied(true); } catch { setCopied(false); }
  }
  return <section className="panel" aria-label="Export">
    <div className="panel-heading"><h2>kuketeam.yaml</h2><div className="connector-actions">
      <button type="button" disabled={!document} onClick={() => void copy()}>{copied ? "Copied" : "Copy"}</button>
      {href ? <a className="document-action" href={href} download="kuketeam.yaml">Download</a> : <span className="document-action" aria-disabled="true">Download</span>}
    </div></div>
    <div className="panel-body">
      <p className="description">The team as a repository's <code>kuketeam.yaml</code>, the output of <code>kuke team export {name}</code>. Commit it to the project repository to create the team from it again.</p>
      <div className="connector-actions">
        <label className="schema-check"><input type="checkbox" checked={hostFields} onChange={event => { setHostFields(event.target.checked); setCopied(false); }} /><span>Keep host fields (<code>--host-fields</code>): realm, stored Source names, refs, git identities and secret bindings</span></label>
        <label className="schema-check"><input type="checkbox" checked={explicit} onChange={event => { setExplicit(event.target.checked); setCopied(false); }} /><span>Write inherited lists out (<code>--explicit-defaults</code>)</span></label>
      </div>
      {exported.error && <ErrorNotice error={exported.error} kind="Team" />}
      {exported.loading && !exported.data && <p role="status">Exporting…</p>}
      {document && <pre className="team-export" tabIndex={0} aria-label="Exported kuketeam.yaml">{document}</pre>}
    </div>
  </section>;
}

function TeamPage({ name, section, revision, refChanged, onChanged, onRefChanged }: { name: string; section?: string; revision: number; refChanged: boolean; onChanged: () => void; onRefChanged: (changed: boolean) => void }) {
  const team = useResource<TeamView>(teamsAPI(name), revision);
  if (section === "export") return <ExportPage name={name} revision={revision} />;
  if (!team.data) return team.error ? <ErrorNotice error={team.error} kind="Team" /> : <p role="status">Loading team…</p>;
  // A failed refresh keeps the page: what was typed in the wizard, or the result of the delete that made the
  // team's next read fail.
  if (section === "edit") return <>
    {team.error && <ErrorNotice error={team.error} kind="Team" />}
    <TeamWizard mode="edit" team={team.data} onChanged={onChanged} onRefChanged={() => onRefChanged(true)} />
  </>;
  return <TeamOverview name={name} data={team.data} readError={team.error} refChanged={refChanged} onChanged={onChanged} onUpdating={() => onRefChanged(false)} />;
}

export function TeamsPage({ name, section, revision, onChanged }: { name?: string; section?: string; revision: number; onChanged: () => void }) {
  const [reads, setReads] = useState(0);
  // The team whose project ref an edit just changed: its page offers Update (#1849).
  const [moved, setMoved] = useState("");
  const refresh = () => { setReads(value => value + 1); onChanged(); };
  const teams = useResource<{ teams: TeamSummary[] }>(name ? null : teamsAPI(), revision + reads);
  if (name) return <TeamPage key={`${name}/${section ?? ""}`} name={name} section={section} revision={revision + reads} refChanged={moved === name} onChanged={refresh} onRefChanged={changed => setMoved(changed ? name : "")} />;
  return <>
    {teams.error && <ErrorNotice error={teams.error} kind="Teams" />}
    {teams.loading && !teams.data && <p role="status">Loading teams…</p>}
    {teams.data && <TeamList teams={teams.data.teams} onChanged={refresh} />}
    {teams.data && teams.data.teams.length > 0 && !teams.data.teams.some(team => team.name === systemTeam) && <div className="initialize-empty" role="note"><p className="description">The kuke team is not stored. Initialize creates it, the default team and the initial defaults.</p><InitializePrompt onChanged={refresh} /></div>}
    <p className="description">Where roles and harnesses come from is on the <a href={sourcesLink()}>Sources</a> page.</p>
  </>;
}

export function NewTeamPage({ onChanged }: { onChanged: () => void }) {
  return <TeamWizard mode="new" onChanged={onChanged} />;
}
