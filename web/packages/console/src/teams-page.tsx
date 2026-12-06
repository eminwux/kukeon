import { Fragment, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { ErrorNotice, useResource, type Failure } from "./request";
import { useFailureReport, useNotify } from "./notifications";
import { Button, Checkbox, ConfirmDialog, DataTable, FactList, Input, Menu, Notice, RowAction, RowActions, Section, StoredDisclosure, Tag, buttonClass, type Column } from "@kukeon/ui";
import { ListPagination, ListState, ResultCount, collectionState, pageRows, shownPage } from "./list-parts";
import { HeadingActions } from "./page-heading";
import { connectorCatalogLink, identitiesLink, sendJSON, toFailure } from "./connector-ui";
import { stateResolved } from "./connectors.mjs";
import { when } from "./schedule";
import { scheduleText } from "./schedule-format.mjs";
import { OutcomeNotice, PlanView } from "./team-plan";
import { TeamUpdatePanel, UpdatedNotice } from "./team-update";
import { TeamWizard } from "./team-wizard";
import { InitializePrompt } from "./initialize";
import { connectorsDigest, deleteSummary, exportAPI, listOrigin, projectLabel, roleConnectors, roleHarnessesCell, searchTeams, sourceAddress, sourcesDigest, systemTeam, taskState, teamConfigLinks, teamsAPI } from "./teams.mjs";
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
  // A stacking DataTable (#1953): below 640px each row is a labelled card, never a sideways scroll.
  const columns: Column<RoleConnectorView>[] = [
    { key: "role", header: "Role", kind: "mono", cell: row => row.role },
    { key: "config", header: "Config", cell: row => { const scope = scopeOf(row.config); return scope ? <a className="resource-name mono-id" href={configPageLink(scope, row.config)}>{row.config}</a> : <span className="mono-id">{row.config}</span>; } },
    { key: "connector", header: "Connector", cell: row => <a className="resource-name" href={connectorCatalogLink(row.connector)}>{row.connector}</a> },
    { key: "method", header: "Method", kind: "mono", cell: row => row.method || "—" },
    { key: "identity", header: "Identity", cell: row => row.state !== stateResolved ? <a className="badge needs-connector" href={identitiesLink(row.connector)}>Needs identity</a> : <span className="mono-id">{row.identity || "—"}</span> },
    { key: "from", header: "From", cell: row => row.origin || "—" },
    { key: "asked", header: "Asked by", cell: row => row.setByTeam ? "Team" : "Role definition" },
  ];
  return <DataTable label="Connectors per role" columns={columns} rows={rows} rowKey={row => `${row.config}/${row.connector}`} />;
}

// deleteTeam is the delete a row and a team's page send once confirmed.
function deleteTeam(name: string): Promise<DeleteResult> {
  return sendJSON<DeleteResult>(teamsAPI(name, "delete"), {});
}

// DeletedTeam reports what a delete removed and what it left.
function DeletedTeam({ name, result, children }: { name: string; result: DeleteResult; children?: ReactNode }) {
  const done = deleteSummary(result);
  return <Section title={`Team ${name} deleted`} label="Deleted team">
    <p role="status" className="sr-only">Team <code>{name}</code> deleted.</p>
    {!!done.removed.length && <><h3>Removed</h3><ul className="state-list">{done.removed.map(item => <li key={item} className="mono-id">{item}</li>)}</ul></>}
    {!!done.liveCells.length && <><h3>Cells still running</h3><ul className="state-list">{done.liveCells.map(item => <li key={item} className="mono-id">{item}</li>)}</ul></>}
    {!!done.keptVolumes.length && <><h3>State volumes kept</h3><ul className="state-list">{done.keptVolumes.map(item => <li key={item} className="mono-id">{item}</li>)}</ul><p className="description">Delete them with <code>kuke delete volume</code> when no longer needed.</p></>}
    {children}
  </Section>;
}

function TeamList({ teams, onChanged }: { teams: TeamSummary[]; onChanged: () => void }) {
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(0);
  const [confirming, setConfirming] = useState<TeamSummary>();
  const [pending, setPending] = useState("");
  const [error, setError] = useState<Failure>();
  const [deleted, setDeleted] = useState<{ name: string; result: DeleteResult }>();
  const { notify } = useNotify();
  const { report } = useFailureReport();
  const rows = searchTeams(teams, query);
  const currentPage = shownPage(page, rows.length);
  const state = collectionState({ loaded: true, total: teams.length, matching: rows.length });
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
  const columns: Column<TeamSummary>[] = [
    { key: "team", header: "Team", cell: team => <><a className="resource-name" href={teamsLink(team.name)}>{team.name}</a>{team.system && <> <Tag>system</Tag></>}</> },
    { key: "project", header: "Project", cell: team => team.projectUrl ? <><span title={team.projectUrl}>{projectLabel(team.projectUrl)}</span>{team.projectRef && <> <span className="description team-list-ref">{team.projectRef}</span></>}</> : "—" },
    { key: "roles", header: "Roles", cell: team => team.rolesInherited ? <Origin list={{ inherited: true }} /> : team.roles.join(", ") || <span className="description">none</span> },
    { key: "configs", header: "Configs", kind: "numeric", className: "team-list-count", cell: team => team.configs.length },
  ];
  return <>
    {error && <ErrorNotice error={error} kind="Team" />}
    {deleted && <DeletedTeam name={deleted.name} result={deleted.result} />}
    <section className="list-panel" aria-label="Teams list">
      <div className="list-controls"><label className="search-field">Search<Input type="search" value={query} placeholder="Search teams…" onChange={event => { setQuery(event.target.value); setPage(0); }} /></label><ResultCount count={rows.length} /></div>
      {state ? <ListState state={state} noun="teams" about="Initialize stores the kuke team and the default team, or add one with New team."
          create={<InitializePrompt secondary onChanged={onChanged} />} onClear={() => { setQuery(""); setPage(0); }} onRetry={onChanged} />
        : <DataTable label="Teams" className="team-list" columns={columns} rows={pageRows(rows, currentPage)} rowKey={team => team.name} actions={team => <RowActions busy={pending === team.name}>
            <RowAction icon="document" href={teamsLink(team.name)} label={`Open team ${team.name}`} title="Open" />
            <RowAction icon="edit" href={teamsLink(team.name, "edit")} label={`Edit team ${team.name}`} title="Edit" />
            {!team.system && <RowAction icon="delete" danger label={`Delete team ${team.name}`} title="Delete…" disabled={!!pending} busy={pending === team.name} onClick={() => setConfirming(team)} />}
          </RowActions>} />}
      <ListPagination page={currentPage} count={rows.length} label="Teams pages" onPage={setPage} />
    </section>
    {confirming && <DeleteTeamDialog team={confirming} pending={pending === confirming.name} onCancel={() => setConfirming(undefined)} onConfirm={() => void remove(confirming.name)} />}
  </>;
}

// DeleteTeamDialog confirms a team's delete: the team as its one fact, an acknowledgment, and a red Delete team.
function DeleteTeamDialog({ team, pending, onCancel, onConfirm }: { team: TeamSummary; pending: boolean; onCancel: () => void; onConfirm: () => void }) {
  const [acknowledged, setAcknowledged] = useState(false);
  return <ConfirmDialog title="Delete team" facts={[{ term: "Team", value: <code>{team.name}</code> }]} confirm={pending ? "Deleting…" : "Delete team"} enabled={acknowledged && !pending} onCancel={onCancel} onConfirm={onConfirm}
    description={<>Deletes the team's {team.configs.length} Configs, the shared blueprints no other Config uses, and the team. Cells and volumes stay; the result lists the cells still running and the state volumes kept.</>}>
    <Checkbox checked={acknowledged} onChange={event => setAcknowledged(event.target.checked)} label={`I understand this deletes team ${team.name} and its Configs.`} />
  </ConfirmDialog>;
}

// Origin is a list's badge: the team declares it, or inherits it from the
// defaults.
// A Tag, worded in full (#1953): "declared here" or "inherited from defaults".
function Origin({ list }: { list: { inherited: boolean } }) {
  const origin = listOrigin(list);
  return <Tag className={`team-origin team-origin-${origin}`}>{origin === "inherited" ? "inherited from defaults" : "declared here"}</Tag>;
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
  type Row = { source: ViewSource; project: boolean };
  const rows: Row[] = [...(project ? [{ source: project, project: true }] : []), ...items.map(source => ({ source, project: false }))];
  const columns: Column<Row>[] = [
    { key: "name", header: "Name", label: "", cell: ({ source, project }) => <><SourceLink source={source} />{project && <> <Tag>project</Tag></>}{!source.declared && <> <span className="description">(stored, not listed)</span></>}
      {source.alias !== source.stored && !project && <span className="team-cell-note">as <code>{source.alias}</code></span>}</> },
    { key: "address", header: "Address", kind: "mono", cell: ({ source }) => sourceAddress(source.url) || "—" },
    { key: "ref", header: "Ref", cell: ({ source }) => source.ref || "the Source's" },
    { key: "clone", header: "Clone path", kind: "mono", cell: ({ source }) => source.clonePath || "—" },
    { key: "identity", header: "Git identity", cell: ({ source }) => source.identity || "Default" },
  ];
  return <DataTable label="Team sources" className="team-sources" columns={columns} rows={rows} rowKey={({ source, project }) => `${project ? "project" : "source"}/${source.alias}`} />;
}

// TeamFacts is Team overview's row of facts: where the team comes from, its realm and how many Configs it has.
// Without the view, the project comes from the summary.
function TeamFacts({ summary, view }: { summary: TeamSummary; view?: TeamDetail }) {
  const project = view ? view.project : summary.projectUrl ? { url: summary.projectUrl, ref: summary.projectRef, stored: undefined } : undefined;
  const address = sourceAddress(project?.url);
  return <FactList className="team-facts" facts={[
    { term: "Project", value: project ? <>{project.stored && <><a className="resource-name" href={sourcesLink(project.stored)}>{project.stored}</a> </>}<span className={project.stored ? "team-fact-muted mono-id" : "mono-id"}>{address}</span></> : <span className="team-fact-muted">No project</span> },
    ...project ? [{ term: "Ref", value: project.ref || "the Source's" }] : [],
    { term: "Realm", value: summary.realm },
    { term: "Configs", value: summary.configs.length },
  ]} />;
}

// RolesTable is the page's lead (#1920): per role, what it runs, whether its connectors resolve, and the Configs
// it produces. A Config of the team that belongs to no role row and no task goes in a last row, "other".
function RolesTable({ view, links }: { view: TeamDetail; links: ReturnType<typeof teamConfigLinks> }) {
  const connectorRows = view.connectors.roles ?? [];
  if (!view.roles.items.length && !links.other.length) return <p className="description">No role.</p>;
  type Role = TeamDetail["roles"]["items"][number];
  type Row = { role?: Role; configs: ConfigLinkData[] };
  const rows: Row[] = [...view.roles.items.map(role => ({ role, configs: links.byRole[role.name] ?? [] })), ...links.other.length ? [{ configs: links.other }] : []];
  // One line per role: the role's name, its harness, what it runs, its connectors and its Configs. Where it
  // comes from is the role's second line (#1953: rows no taller than their content).
  const columns: Column<Row>[] = [
    { key: "role", header: "Role", label: "", cell: ({ role }) => role ? <><span className="team-role-name">{role.name}</span><span className="team-cell-note mono-id">{role.source} · {role.path}</span>{!!role.image.length && <span className="team-cell-note">needs {role.image.join(", ")}</span>}</> : <span className="team-role-name">other</span> },
    { key: "harness", header: "Harness", cell: ({ role }) => { if (!role) return "—"; const harnesses = roleHarnessesCell(role); return <>{harnesses.names}{harnesses.from && <span className="team-cell-note">{harnesses.from}</span>}</>; } },
    { key: "tasks", header: "Tasks", cell: ({ role }) => !role ? "—" : role.allTasks ? "all it declares" : role.selected.map(task => task.name).join(", ") || "none" },
    { key: "connectors", header: "Connectors", cell: ({ role }) => { if (!role) return "—"; const connectors = roleConnectors(connectorRows, role.name);
      return connectors.needs.length ? connectors.needs.map(name => <a key={name} className="badge needs-connector" href={identitiesLink(name)}>{name} needs an identity</a>)
        : connectors.rows ? `${connectors.count} ${connectors.count === 1 ? "connector" : "connectors"}, resolved` : "—"; } },
    { key: "configs", header: "Configs", cell: ({ configs }) => <ConfigLinks configs={configs} /> },
  ];
  return <DataTable label="Team roles" className="team-roster" columns={columns} rows={rows} rowKey={({ role }) => role?.name ?? "\u0000other"} />;
}

// TasksTable is one row per task Config (#1920); the full schedule is on the Config's page. A task's last error
// is a line under its row.
function TasksTable({ tasks }: { tasks: ViewTask[] }) {
  const columns: Column<ViewTask>[] = [
    { key: "task", header: "Task", label: "", cell: task => <><span className="team-role-name">{task.role} / {task.task}</span>{task.harness && <span className="team-cell-note">on {task.harness}</span>}
      {task.status?.lastError && <span className="team-cell-note health-last-error">Last error: {task.status.lastError}</span>}</> },
    { key: "state", header: "State", cell: task => { const state = taskState(task); return <span className={`state-badge${state.tone ? ` tone-${state.tone}` : ""}`}>{state.tone && <span className="state-dot" aria-hidden="true" />}{state.label}</span>; } },
    { key: "schedule", header: "Schedule", kind: "mono", cell: task => task.schedule ? scheduleText(task.schedule) : "—" },
    { key: "next", header: "Next fire", cell: task => !task.schedule || task.schedule.suspend ? "—" : when(task.status?.nextScheduleTime) },
    { key: "last", header: "Last fire", cell: task => when(task.status?.lastScheduleTime) },
    { key: "config", header: "Config", cell: task => <ConfigLink config={{ name: task.config, scope: task.scope }} /> },
  ];
  return <>
    <DataTable label="Team tasks" className="team-schedule" columns={columns} rows={tasks} rowKey={task => task.config} rowClass={task => task.status?.lastError ? "team-task-failed" : undefined} />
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
  if (deleted) return <DeletedTeam name={name} result={deleted}><a className={buttonClass({})} href={teamsLink()}>Back to teams</a></DeletedTeam>;
  const configScope = (config: string) => view?.configs.find(item => item.name === config)?.scope;
  const links = teamConfigLinks(summary, view);
  const connectors = view ? connectorsDigest(view.connectors.roles) : undefined;
  return <>
    {readError && <ErrorNotice error={readError} kind="Team" />}
    <HeadingActions back={<a className="page-back" href={teamsLink()}>← Back to teams</a>}>
      <a className={buttonClass({})} href={teamsLink(name, "edit")}>Edit</a>
      <a className={buttonClass({})} href={teamsLink(name, "export")}>Export</a>
      <Button disabled={!!pending && pending !== "reapply"} busy={pending === "reapply"} onClick={() => void reapply()}>{pending === "reapply" ? "Reapplying…" : "Reapply"}</Button>
      {!summary.system && <button type="button" className={buttonClass({})} ref={updateButton} aria-expanded={updating} disabled={!!pending || updating} onClick={startUpdate}>Update</button>}
      {!summary.system && <Menu label="More actions" icon="more" items={[{ label: "Delete…", danger: true, disabled: !!pending, onSelect: () => setConfirming(true) }]} />}
    </HeadingActions>
    <div className="resource-sections">
    <Section title="Overview" label="Team overview" className="team-summary">
      <TeamFacts summary={summary} view={view} />
      <p className="description">Reapply rebuilds the team from the stored Team and its recorded source commits: the same source versions, without reading the repository's <code>kuketeam.yaml</code>. {summary.system ? <>New versions come with <code>kuke team init --upgrade</code>.</> : "Update previews newer versions, and that file, before anything changes."}</p>
      {refChanged && !updating && <div className="team-ref-changed"><Notice title="The project ref changed" action={<Button size="sm" disabled={!!pending} onClick={startUpdate}>Preview update</Button>}><p>The repository's <code>kuketeam.yaml</code> at the new ref is only read by an update.</p></Notice></div>}
      {summary.system && <p className="description">The {summary.name} system team cannot be deleted; reset it with <code>kuke team init --force</code>.</p>}
      {view?.unresolved && <Notice tone="danger" title="The team does not resolve"><p>{view.unresolved}</p></Notice>}
      {data.problem && <Notice tone="danger" title="The team's setup could not be read"><p>{data.problem}</p></Notice>}
    </Section>
    {error && <ErrorNotice error={error} kind="Team" />}
    {applied && <OutcomeNotice outcome={applied} />}
    {updated && <UpdatedNotice updated={updated} />}
    {updating && <TeamUpdatePanel name={name} onClose={closeUpdate} onApplied={result => { closeUpdate(); setUpdated(result); onChanged(); }} />}
    {view && <>
      <Section title="Roles" label="Roles" actions={<Origin list={view.roles} />}>
        <RolesTable view={view} links={links} />
      </Section>
      {!!view.tasks.length && <Section title="Tasks" label="Tasks" actions={<span className="count">{view.tasks.length}</span>}>
        <TasksTable tasks={view.tasks} />
      </Section>}
      <StoredDisclosure id="team-connectors" title="Connectors" label="Connectors" badge={<Origin list={view.connectors} />}
        summary={connectors?.needs ? <span className="disclosure-required">{connectors.text}</span> : connectors?.text}>
        <div className="disclosure-content">
          {view.connectors.items.length ? <p className="team-choices"><span className="team-fact-muted">The team's choices: </span>{view.connectors.items.map((c, i) => <Fragment key={c.name}>{i > 0 && "; "}<code>{c.name}</code> <span className="description">{c.method || "default method"}, {c.identity || "identity from the scope defaults"}</span></Fragment>)}</p>
            : <p className="description team-choices">No connector choice: every connector uses its default method and the scope defaults' identity.</p>}
          <RoleConnectors rows={view.connectors.roles ?? []} configs={view.configs} />
        </div>
      </StoredDisclosure>
      <StoredDisclosure id="team-sources" title="Sources and harnesses" label="Sources and harnesses" summary={sourcesDigest(view)}>
        <div className="disclosure-content">
          <div className="team-subhead"><h3>Sources</h3><Origin list={view.sources} /></div>
          {view.project || view.sources.items.length ? <SourcesTable project={view.project} items={view.sources.items} /> : <p className="description">No project and no source.</p>}
          {view.sources.inherited && <p className="description">The team lists no sources: its roles and harnesses read stored Sources by name.</p>}
          <div className="team-subhead"><h3>Harnesses</h3><Origin list={view.harnesses} /></div>
          {view.harnesses.items.length ? <ul className="state-list" aria-label="Team harnesses">{view.harnesses.items.map(h => <li key={h.name}>{h.name}</li>)}</ul> : <p className="description">No harness.</p>}
        </div>
      </StoredDisclosure>
    </>}
    {!view && <Section title="Configs" label="Configs" actions={<span className="count">{summary.configs.length}</span>}>
      {summary.configs.length ? <ul className="state-list">{summary.configs.map(config => { const scope = configScope(config); return <li key={config}>{scope ? <a className="resource-name" href={configPageLink(scope, config)}>{config}</a> : <span className="mono-id">{config}</span>}</li>; })}</ul> : <p className="description">none</p>}
    </Section>}
    {applied && <PlanView plan={applied.plan} title="Applied" />}
    </div>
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
  return <>
    <HeadingActions back={<a className="page-back" href={teamsLink(name)}>← Back to {name}</a>} />
    <Section title="kuketeam.yaml" label="Export" actions={<>
      <Button size="sm" disabled={!document} onClick={() => void copy()}>{copied ? "Copied" : "Copy"}</Button>
      {href ? <a className={buttonClass({ size: "sm" })} href={href} download="kuketeam.yaml">Download</a> : <span className={buttonClass({ size: "sm" })} aria-disabled="true">Download</span>}
    </>}>
      <p className="description">The team as a repository's <code>kuketeam.yaml</code>, the output of <code>kuke team export {name}</code>. Commit it to the project repository to create the team from it again.</p>
      <div className="export-options">
        <Checkbox checked={hostFields} onChange={event => { setHostFields(event.target.checked); setCopied(false); }} label={<>Keep host fields (<code>--host-fields</code>)</>} hint="Realm, stored Source names, refs, git identities and secret bindings." />
        <Checkbox checked={explicit} onChange={event => { setExplicit(event.target.checked); setCopied(false); }} label={<>Write inherited lists out (<code>--explicit-defaults</code>)</>} />
      </div>
      {exported.error && <ErrorNotice error={exported.error} kind="Team" />}
      {exported.loading && !exported.data && <p role="status">Exporting…</p>}
      {document && <pre className="team-export" tabIndex={0} aria-label="Exported kuketeam.yaml">{document}</pre>}
    </Section>
  </>;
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
    {teams.data && teams.data.teams.length > 0 && !teams.data.teams.some(team => team.name === systemTeam) && <div className="initialize-empty team-list-note" role="note"><p className="description">The kuke team is not stored. Initialize creates it, the default team and the initial defaults.</p><InitializePrompt onChanged={refresh} /></div>}
    {teams.data && <TeamList teams={teams.data.teams} onChanged={refresh} />}
  </>;
}

export function NewTeamPage({ onChanged }: { onChanged: () => void }) {
  return <TeamWizard mode="new" onChanged={onChanged} />;
}
