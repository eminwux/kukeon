import { useEffect, useMemo, useState } from "react";
import { ErrorNotice, useResource, type Failure } from "./request";
import { useFailureReport, useNotify } from "./notifications";
import { apiFetch } from "@kukeon/api-client";
import { Badge, Button, CollectionState, Notice, Select, Stepper } from "@kukeon/ui";
import { LoginButton, LoginStateBadge, identitiesLink, sendJSON, toFailure } from "./connector-ui";
import { PlanView } from "./team-plan";
import { editBody } from "./team-form.mjs";
import { defaultsAPI, teamsAPI } from "./teams.mjs";
import { teamsLink } from "./routes";
import { currentRoutePath, hereLink, navigate, routeHref } from "./router";
import type { FormConnector, Sources, TeamForm, TeamOutcome, TeamSummary, TeamView } from "./teams.mjs";
import { harnessStates, loginLoggedIn, sharedLoginNote } from "./connectors.mjs";
import type { Connector } from "./connectors.mjs";
import {
  applyDrafts, choiceOf, choiceOptions, defaultOf, defaultsBody, draftChanges, exceptionsOf, harnessConnectors, harnessSummary, hostRefusalOf, inheritingTeams, ownLoginNames,
  pickInherit, pickMethod, roleRuns, roleTargets, sharedAfter, systemNotation, targetLabels, teamsAfter,
} from "./assignments.mjs";
import type { Draft, Drafts, Exception, Problem, RoleTarget, Target } from "./assignments.mjs";

// The Assignments tab of the Identities page (#1790, #1812): which login identity — or token — each team
// and role authenticates a harness with. Three screens, one harness at a time:
// - Overview: how assignments resolve, and one card per harness — the login every agent uses, how many
//   teams and roles choose otherwise, and the logins roles use that hold no login.
// - Edit: the All teams default and the exceptions — teams and roles that choose themselves. Edits are
//   drafts; nothing is written.
// - Review: before → after per role in plain words, what follows from it, the per-team plans on demand,
//   and Apply.
// The screen and harness are in the route (?harness=<name>&step=edit|review); drafts live in memory only.
// Writes are the existing connector fields: the TeamDefaults', a team's and a role entry's.

type Screen = "overview" | "edit" | "review";
type PreviewItem = { team: string; form: TeamForm; apply?: TeamForm; reapply: boolean; outcome?: TeamOutcome; error?: Failure };

const assignmentsPath = "/identities/assignments";
const noDrafts: Drafts = { rows: {} };
function screenLink(harness?: string, step?: Screen): string {
  const query = new URLSearchParams();
  if (harness) query.set("harness", harness);
  if (step && step !== "overview") query.set("step", step);
  const text = query.toString();
  return routeHref(`${assignmentsPath}${text ? `?${text}` : ""}`);
}
function readScreen(): { harness: string; step: Screen } {
  const path = currentRoutePath();
  const query = new URLSearchParams(path.includes("?") ? path.slice(path.indexOf("?") + 1) : "");
  const step = query.get("step");
  return { harness: query.get("harness") ?? "", step: step === "edit" || step === "review" ? step : "overview" };
}

// useTeams reads every stored team's view and form: GET /api/teams, then GET /api/teams/<name>.
function useTeams(revision: number): { teams?: TeamView[]; error?: Failure } {
  const list = useResource<{ teams: TeamSummary[] }>("/teams", revision);
  const [state, setState] = useState<{ teams?: TeamView[]; error?: Failure }>({});
  const listed = list.data;
  useEffect(() => {
    if (!listed) return undefined;
    let live = true;
    void Promise.all(listed.teams.map(async summary => {
      const response = await apiFetch(`${teamsAPI(summary.name)}`, { headers: { Accept: "application/json" } });
      const body = await response.json().catch(() => ({}));
      if (!response.ok) throw body.error ?? { code: "http_error", message: `HTTP ${response.status}` };
      return body as TeamView;
    })).then(teams => { if (live) setState({ teams }); }, caught => { if (live) setState({ error: toFailure(caught) }); });
    return () => { live = false; };
  }, [listed]);
  return list.error ? { error: list.error } : state;
}

function title(connector: Connector): string { return connector.title || connector.name; }
const rowLabel = (key: string) => key.startsWith("team:") ? `Team ${key.slice(5)}` : key.slice(5).replace("/", " / ");

// HowAssignmentsWork is the picture of how a choice resolves, collapsible and remembered in this browser.
const howKey = "kukeon-assignments-howto";
function HowAssignmentsWork() {
  const [open, setOpen] = useState(() => { try { return localStorage.getItem(howKey) !== "closed"; } catch { return true; } });
  const toggle = (next: boolean) => { setOpen(next); try { localStorage.setItem(howKey, next ? "open" : "closed"); } catch { /* per-browser convenience only */ } };
  // Three 180-wide boxes with a 100-wide arrow between each pair, the arrow's note above and below it.
  const box = (x: number, heading: string, line: string) => <g>
    <rect x={x} y={8} width={180} height={64} rx={8} className="howto-box" />
    <text x={x + 90} y={34} textAnchor="middle" className="howto-heading">{heading}</text>
    <text x={x + 90} y={54} textAnchor="middle" className="howto-line">{line}</text>
  </g>;
  const arrow = (x: number) => <g>
    <line x1={x + 8} y1={40} x2={x + 92} y2={40} className="howto-arrow" markerEnd="url(#howto-head)" />
    <text x={x + 50} y={31} textAnchor="middle" className="howto-note">unless it sets</text>
    <text x={x + 50} y={57} textAnchor="middle" className="howto-note">its own</text>
  </g>;
  return <details className="assignments-howto" open={open} onToggle={event => toggle((event.target as HTMLDetailsElement).open)}>
    <summary>How it works</summary>
    <svg viewBox="0 0 740 80" role="img" aria-label="All teams, then Team, then Role: each level uses the one before it unless it sets its own" className="howto-picture">
      <defs><marker id="howto-head" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto"><path d="M0 0L10 5L0 10z" className="howto-head" /></marker></defs>
      {box(0, "All teams", "what every agent uses")}
      {arrow(180)}
      {box(280, "Team", "overrides All teams")}
      {arrow(460)}
      {box(560, "Role", "overrides its team")}
    </svg>
    <p className="description">A role that nothing chooses for keeps its own login, <code>{"<team>-<role>-<harness>-state"}</code>. Running cells keep their login until they restart. Git and GitHub identities per role are set in Edit team › Credentials, on the <a href={teamsLink()}>Teams</a> page; every login identity is listed on the <a href={identitiesLink()}>Identities</a> tab.</p>
  </details>;
}

function TargetText({ target, labels }: { target: Target | undefined; labels: Map<string, string> }) {
  if (!target) return <span className="description">—</span>;
  if (target.kind === "token") return <span>{target.name}</span>;
  return <span><code>{labels.get(target.id) ?? target.name}</code> {target.found ? <LoginStateBadge state={target.state} identity={target} /> : <Badge tone="neutral">Not created yet</Badge>}</span>;
}

function LogIn({ connector, item, onStarted }: { connector: Connector; item: Problem | Target; onStarted: () => void }) {
  if (!item.found || !item.volume) return null;
  return <LoginButton connector={connector.name} title={title(connector)} volume={item.volume} state={item.state} running={!!item.session} method={item.method || undefined} returnTo={hereLink()} onStarted={onStarted} />;
}

// ChoiceSelect is one choice of the Edit screen: the options of choiceOptions, grouped, and for a token
// its harness state under Advanced.
// refusal says why the host login identities listed disabled cannot be picked (#1878).
function ChoiceSelect({ label, connector, system, options, draft, onChange, disabled, refusal = "" }: { label: string; connector: Connector; system: string; options: ReturnType<typeof choiceOptions>; draft: Draft; onChange: (draft: Draft) => void; disabled?: boolean; refusal?: string }) {
  const groups = [...new Set(options.map(item => item.group))];
  const state = draft.pick.startsWith(pickMethod) ? draft.choice?.state ?? "" : "";
  const pick = (value: string, harness = "") => onChange({ pick: value, choice: value === pickInherit ? undefined : choiceOf(value, connector, system, harness) });
  return <div className="assignment-choice-row">
    <Select aria-label={label} value={draft.pick} disabled={disabled} onChange={event => pick(event.target.value)}>
      {groups.map(group => group ? <optgroup key={group} label={group}>{options.filter(item => item.group === group).map(item => <option key={item.value} value={item.value} disabled={item.disabled}>{item.label}</option>)}</optgroup>
        : options.filter(item => !item.group).map(item => <option key={item.value} value={item.value} disabled={item.disabled}>{item.label}</option>))}
      {!options.some(item => item.value === draft.pick) && <option value={draft.pick}>{draft.pick}</option>}
    </Select>
    {refusal && options.some(item => item.disabled) && <small className="description assignment-host-refusal">{refusal}</small>}
    {draft.pick.startsWith(pickMethod) && <details className="assignment-advanced"><summary>Advanced</summary>
      <label className="assignment-state">Harness state <Select aria-label={`${label} harness state`} value={state} disabled={disabled} onChange={event => pick(draft.pick, event.target.value)}>
        {harnessStates.map(item => <option key={item} value={item === harnessStates[0] ? "" : item}>{item}</option>)}
      </Select></label>
    </details>}
  </div>;
}
export function AssignmentsTab({ revision, onChanged }: { revision: number; onChanged: () => void }) {
  const [reads, setReads] = useState(0);
  // While a login session runs the login identities are re-read every few seconds, so a state follows the
  // login as it ends.
  const [tick, setTick] = useState(0);
  const catalog = useResource<Connector[]>("/connectors", revision);
  const logins = useResource<unknown[]>("/connectors/logins", revision + reads + tick);
  const sources = useResource<Sources>("/sources", revision + reads);
  const { teams, error } = useTeams(revision + reads);
  const [drafts, setDrafts] = useState<{ harness: string; value: Drafts }>();
  const [preview, setPreview] = useState<PreviewItem[]>();
  const [pending, setPending] = useState("");
  const [failure, setFailure] = useState<Failure>();
  const [warnings, setWarnings] = useState<string[]>([]);
  const { notify } = useNotify();
  const { shown, report } = useFailureReport();
  const running = (logins.data ?? []).some(item => !!(item as { session?: unknown } | null)?.session);
  useEffect(() => {
    if (!running) return undefined;
    const timer = window.setInterval(() => setTick(value => value + 1), 3000);
    return () => window.clearInterval(timer);
  }, [running]);
  const columns = harnessConnectors(catalog.data);
  const defaults = (sources.data?.defaultForm?.connectors ?? {}) as Record<string, FormConnector>;
  const route = readScreen();
  const connector = columns.find(item => item.name === route.harness);
  const system = connector ? systemNotation(logins.data, connector) : "";
  const current = drafts && connector && drafts.harness === connector.name ? drafts.value : noDrafts;
  const changed = !!current.defaults || Object.keys(current.rows).length > 0;
  // Drafts live in memory: Review without any (after a reload) is Edit with what is stored.
  const step: Screen = !connector ? "overview" : route.step === "review" && !changed ? "edit" : route.step;
  const plan = useMemo(() => connector ? applyDrafts({ defaults, teams, connector, drafts: current, inheritedRoles: sources.data?.defaultForm?.roles }) : undefined,
    [connector, defaults, teams, current, sources.data]);
  const before = useMemo(() => connector ? roleTargets({ defaults, teams, connector, logins: logins.data, system }) : [], [connector, defaults, teams, logins.data, system]);
  const after = useMemo(() => connector && plan ? roleTargets({ defaults: plan.defaults, teams: teamsAfter(teams, plan.forms), connector, logins: logins.data, system }) : [], [connector, plan, teams, logins.data, system]);
  const changes = draftChanges(before, after);
  const loading = catalog.loading || (!teams && !error) || (sources.loading && !sources.data);
  const refresh = () => setReads(value => value + 1);
  const go = (harness?: string, next?: Screen) => { setFailure(undefined); navigate(screenLink(harness, next)); };
  const setDraft = (update: (value: Drafts) => Drafts) => { if (connector) { setPreview(undefined); setDrafts({ harness: connector.name, value: update(current) }); } };
  const cancel = () => { setDrafts(undefined); setPreview(undefined); go(); };

  // The teams a draft recomposes: each team it edits, with the form it is applied with, and — when the
  // defaults change — every team inheriting them, reapplied. A team that inherits is previewed with the
  // new defaults declared, since the stored ones are only written on Apply.
  function planned(): PreviewItem[] {
    if (!plan || !teams) return [];
    const inheriting = new Set(plan.defaultsChanged ? inheritingTeams(teams) : []);
    const out: PreviewItem[] = [];
    for (const team of teams) {
      const name = team.summary.name;
      const form = plan.forms.get(name);
      if (!form && !inheriting.has(name)) continue;
      const base = form ?? team.form!;
      const previewForm = plan.defaultsChanged && base.connectors.inherit ? { ...base, connectors: { inherit: false, items: plan.defaults } } : base;
      out.push({ team: name, form: previewForm, apply: form, reapply: !form });
    }
    return out;
  }
  // The tab's screens are routes of this one component, so a person can leave a screen and keep the tab.
  const stayed = (from: string) => shown.current && currentRoutePath() === from;
  async function review() {
    if (!connector || pending) return;
    setPending("preview"); setFailure(undefined);
    const from = currentRoutePath();
    const items = planned();
    setPreview(await Promise.all(items.map(async item => {
      try { return { ...item, outcome: await sendJSON<TeamOutcome>(teamsAPI("preview"), editBody(item.team, item.form)) }; }
      catch (caught) { return { ...item, error: toFailure(caught) }; }
    })));
    setPending("");
    if (stayed(from)) go(connector.name, "review");
  }
  async function apply() {
    if (!connector || !plan || pending) return;
    setPending("apply"); setFailure(undefined);
    const from = currentRoutePath();
    const found: string[] = [];
    const items = preview ?? planned();
    // Apply is several writes: a failure after the first leaves the earlier ones saved.
    let saved = false;
    try {
      if (plan.defaultsChanged) { await sendJSON(defaultsAPI, defaultsBody(connector.name, current.defaults?.choice)); saved = true; }
      for (const item of items) {
        const outcome = item.apply ? await sendJSON<TeamOutcome>(teamsAPI(), editBody(item.team, item.apply)) : await sendJSON<TeamOutcome>(teamsAPI(item.team, "reapply"), {});
        saved = true;
        found.push(...(outcome.result?.warnings ?? []));
      }
      notify({ key: `assignment:${connector.name}`, tone: "success", message: `${title(connector)} assignments applied: ${changes.length} ${changes.length === 1 ? "role changes" : "roles change"} identity${items.length ? `; recomposed ${items.map(item => item.team).join(", ")}` : ""}.` });
      setWarnings(found);
      setDrafts(undefined); setPreview(undefined);
      refresh();
      onChanged();
      if (stayed(from)) go();
    } catch (caught) { report(toFailure(caught), { key: `assignment:${connector.name}`, title: `${title(connector)} assignments ${saved ? "only partly applied" : "not applied"}` }, setFailure); }
    finally { setPending(""); }
  }

  // The three screens as a Stepper (#1953): done, current or to do. A screen can be revisited, and Review
  // reached, while nothing is pending; Review needs a change.
  const screens: Screen[] = ["overview", "edit", "review"];
  const stepBar = connector && <Stepper label="Steps" steps={screens.map((item, i) => ({
    label: item === "overview" ? "Overview" : item === "edit" ? `Edit ${title(connector)}` : "Review",
    state: item === step ? "current" : i < screens.indexOf(step) ? "done" : "todo",
    onSelect: pending || (item === "review" && !changed) ? undefined : () => item === "review" ? void review() : go(item === "overview" ? undefined : connector.name, item),
  }))} />;

  return <section className="identity-assignments resource-sections" aria-label="Assignments">
    <div className="assignments-body">
      {catalog.error && <ErrorNotice error={catalog.error} kind="Connector" />}
      {error && <ErrorNotice error={error} kind="Team" />}
      {sources.error && <Notice tone="warning" title="The defaults could not be read"><p>{sources.error.message}</p></Notice>}
      {loading && <CollectionState state="loading" noun="assignments" />}
      {warnings.map(item => <Notice key={item} tone="warning"><p className="connector-warning">{item}</p></Notice>)}
      {stepBar}
      {/* Review shows the failure itself; this is for a person who went to another screen of the tab. */}
      {failure && step !== "review" && <ErrorNotice error={failure} kind="Team" />}
      {teams && catalog.data && !columns.length && <p>No connector authenticates a harness.</p>}
      {teams && catalog.data && step === "overview" && columns.length > 0 && <>
        <HowAssignmentsWork />
        <div className="assignment-cards">{columns.map(item => <HarnessCard key={item.name} connector={item} summary={harnessSummary({ defaults, teams, connector: item, logins: logins.data, system: systemNotation(logins.data, item) })} onEdit={() => go(item.name, "edit")} onStarted={refresh} />)}</div>
      </>}
      {teams && connector && step === "edit" && <EditScreen connector={connector} teams={teams} defaults={defaults} logins={logins.data} system={system} drafts={current} after={after} changes={changes.length} changed={changed}
        pending={pending} onDraft={setDraft} onReview={() => void review()} onCancel={cancel} />}
      {teams && connector && step === "review" && <ReviewScreen connector={connector} changes={changes} after={after} logins={logins.data} preview={preview} drafts={current} defaultsText={defaultOf({ defaults: plan?.defaults, connector, system }).text}
        pending={pending} failure={failure} onApply={() => void apply()} onBack={() => go(connector.name, "edit")} onStarted={refresh} />}
    </div>
  </section>;
}

// HarnessCard is the Overview's card of one harness: the login every agent uses, the exceptions, the
// problems, and Change.
function HarnessCard({ connector, summary, onEdit, onStarted }: { connector: Connector; summary: ReturnType<typeof harnessSummary>; onEdit: () => void; onStarted: () => void }) {
  return <section className="assignment-card" aria-label={`${title(connector)} assignments`}>
    <div className="assignment-card-heading"><h3>{title(connector)}</h3></div>
    <p className="assignment-card-default">Agents log in with <strong>{summary.default.text}</strong>.</p>
    <p className="description">{summary.exceptions ? `${summary.exceptions} ${summary.exceptions === 1 ? "team or role chooses" : "teams or roles choose"} otherwise.` : "No team or role chooses otherwise."}</p>
    {summary.problems.length > 0 ? <ul className="assignment-problems" aria-label={`${title(connector)} logins to fix`}>{summary.problems.map(item => <li key={item.id}>
      <span>{item.roles.length} {item.roles.length === 1 ? "role uses" : "roles use"} <code>{item.label}</code>, {item.found ? "which is not logged in" : "not created yet"} <span className="description">({item.roles.join(", ")})</span></span>
      <LogIn connector={connector} item={item} onStarted={onStarted} />
    </li>)}</ul> : <p className="assignment-ok" role="status">Every role's login is logged in.</p>}
    {/* The card's one action, small, at its end (#1953). */}
    <div className="assignment-card-actions"><Button size="sm" aria-label={`Change ${title(connector)} assignments`} onClick={onEdit}>Change</Button></div>
  </section>;
}

// EditScreen edits one harness: the All teams default, the exceptions, and Add exception. Who uses what
// shows the result of the drafts, read-only.
function EditScreen({ connector, teams, defaults, logins, system, drafts, after, changes, changed, pending, onDraft, onReview, onCancel }: {
  connector: Connector; teams: TeamView[]; defaults: Record<string, FormConnector>; logins: unknown[] | undefined; system: string; drafts: Drafts; after: RoleTarget[];
  changes: number; changed: boolean; pending: string; onDraft: (update: (value: Drafts) => Drafts) => void; onReview: () => void; onCancel: () => void;
}) {
  const stored = defaultOf({ defaults, connector, system });
  const ownNames = ownLoginNames(teams, connector);
  const defaultDraft = drafts.defaults ?? { pick: stored.pick, choice: stored.choice };
  const setDefault = (draft: Draft) => onDraft(value => {
    const same = draft.pick === stored.pick && JSON.stringify(draft.choice ?? {}) === JSON.stringify(stored.choice ?? {});
    const next = { ...value };
    if (same) delete next.defaults; else next.defaults = draft;
    return next;
  });
  const labels = targetLabels(after.map(item => item.target));
  const storedExceptions = exceptionsOf({ defaults, teams, connector, system });
  // The exceptions on screen: the stored ones with their drafts, minus those removed, plus the added ones.
  const shown: Array<Exception & { draft?: Draft }> = [
    ...storedExceptions.filter(item => drafts.rows[item.key]?.pick !== pickInherit).map(item => ({ ...item, draft: drafts.rows[item.key] })),
    ...Object.entries(drafts.rows).filter(([key, draft]) => draft.pick !== pickInherit && !storedExceptions.some(item => item.key === key)).map(([key, draft]) => ({
      key, kind: key.startsWith("team:") ? "team" as const : "role" as const, team: key.slice(5).split("/")[0], role: key.startsWith("role:") ? key.slice(5).split("/")[1] : "", pick: draft.pick, choice: draft.choice ?? {}, text: "", draft,
    })),
  ];
  const setRow = (key: string, draft: Draft | undefined) => onDraft(value => {
    const rows = { ...value.rows };
    const was = storedExceptions.find(item => item.key === key);
    const back = draft === undefined || (was && draft.pick === was.pick && JSON.stringify(draft.choice ?? {}) === JSON.stringify(was.choice ?? {})) || (!was && draft.pick === pickInherit);
    if (back) delete rows[key]; else rows[key] = draft!;
    return { ...value, rows };
  });
  return <div className="assignment-edit" role="region" aria-label={`Edit ${title(connector)} assignments`}>
    <section className="assignment-section" aria-label="Default for every agent">
      <h3>Default for every agent</h3>
      <p className="description">What every team's agents log in to {title(connector)} with, unless a team or role below chooses otherwise.</p>
      <ChoiceSelect label={`${title(connector)} default for every agent`} connector={connector} system={system} options={choiceOptions(logins, connector, system, { kind: "defaults", ownNames })} draft={defaultDraft} onChange={setDefault} disabled={!!pending} />
      {drafts.defaults && <Badge tone="info">Changed</Badge>}
    </section>
    <section className="assignment-section" aria-label="Exceptions">
      <h3>Exceptions</h3>
      {shown.length ? <ul className="assignment-exceptions">{shown.map(item => {
        const label = item.kind === "team" ? `Team ${item.team}` : `${item.team} / ${item.role}`;
        const draft = item.draft ?? { pick: item.pick, choice: item.choice };
        return <li key={item.key} aria-label={label}>
          <strong>{label}</strong>
          {(() => {
            const refusal = hostRefusalOf(teams, item.team, item.role, connector);
            return <ChoiceSelect label={`${label} ${title(connector)}`} connector={connector} system={system} options={choiceOptions(logins, connector, system, { kind: item.kind, team: item.team, role: item.role, ownNames, hostRefusal: refusal })} draft={draft} onChange={next => setRow(item.key, next)} disabled={!!pending} refusal={refusal} />;
          })()}
          {item.draft && <Badge tone="info">{storedExceptions.some(stored => stored.key === item.key) ? "Changed" : "New"}</Badge>}
          <Button size="sm" aria-label={`Remove ${label}`} disabled={!!pending} onClick={() => setRow(item.key, storedExceptions.some(stored => stored.key === item.key) ? { pick: pickInherit, choice: undefined } : undefined)}>Remove</Button>
        </li>;
      })}</ul> : <p className="description">None: every team and role uses the default.</p>}
      {Object.entries(drafts.rows).filter(([, draft]) => draft.pick === pickInherit).map(([key]) => <p key={key} className="description assignment-removed">{rowLabel(key)} will follow the level above again. <button type="button" className="link-button" onClick={() => setRow(key, undefined)}>Undo</button></p>)}
      <AddException connector={connector} teams={teams} logins={logins} system={system} ownNames={ownNames} taken={new Set(shown.map(item => item.key))} disabled={!!pending} onAdd={(key, draft) => setRow(key, draft)} />
    </section>
    <details className="assignment-section assignment-effective">
      <summary>Who uses what</summary>
      <div className="table-scroll"><table className="data-table stackable" aria-label={`Who uses what for ${title(connector)}`}><thead><tr><th scope="col">Team / role</th><th scope="col">Logs in with</th></tr></thead>
        <tbody>{after.map(item => <tr key={item.key}><td><strong>{item.team} / {item.role}</strong></td><td data-label="Logs in with"><TargetText target={item.target} labels={labels} /></td></tr>)}</tbody></table></div>
    </details>
    <div className="connector-actions assignment-actions">
      <Button variant="primary" disabled={!changed || (!!pending && pending !== "preview")} busy={pending === "preview"} onClick={onReview}>{pending === "preview" ? "Preparing the review…" : changed ? `Review changes (${changes} ${changes === 1 ? "role" : "roles"})` : "Review changes"}</Button>
      <Button disabled={!!pending} onClick={onCancel}>Cancel</Button>
    </div>
  </div>;
}

// AddException adds a team or a role that chooses for itself.
function AddException({ connector, teams, logins, system, ownNames, taken, disabled, onAdd }: {
  connector: Connector; teams: TeamView[]; logins: unknown[] | undefined; system: string; ownNames: string[]; taken: Set<string>; disabled: boolean; onAdd: (key: string, draft: Draft) => void;
}) {
  const [open, setOpen] = useState(false);
  const [team, setTeam] = useState("");
  const [role, setRole] = useState("");
  const [draft, setDraft] = useState<Draft>();
  const teamView = teams.find(item => item.summary.name === team);
  const roles = (teamView?.view?.roles.items ?? []).filter(item => roleRuns(item, teamView?.view?.harnesses.items, connector)).map(item => item.name);
  const key = role ? `role:${team}/${role}` : `team:${team}`;
  const refusal = team ? hostRefusalOf(teams, team, role, connector) : "";
  const options = team ? choiceOptions(logins, connector, system, { kind: role ? "role" : "team", team, role, ownNames, hostRefusal: refusal }) : [];
  const value = draft ?? (options[0] ? { pick: options[0].value, choice: choiceOf(options[0].value, connector, system) } : undefined);
  if (!open) return <div><Button disabled={disabled} onClick={() => setOpen(true)}>Add exception</Button></div>;
  return <fieldset className="assignment-add" aria-label="Add exception" disabled={disabled}>
    <legend>Add exception</legend>
    <label>Team <Select aria-label="Exception team" value={team} onChange={event => { setTeam(event.target.value); setRole(""); setDraft(undefined); }}>
      <option value="">Choose a team…</option>
      {teams.filter(item => item.form).map(item => <option key={item.summary.name} value={item.summary.name}>{item.summary.name}</option>)}
    </Select></label>
    {team && <label>Role <Select aria-label="Exception role" value={role} onChange={event => { setRole(event.target.value); setDraft(undefined); }}>
      <option value="">All roles of the team</option>
      {roles.map(name => <option key={name} value={name}>{name}</option>)}
    </Select></label>}
    {team && value && <ChoiceSelect label="Exception identity" connector={connector} system={system} options={options} draft={value} onChange={setDraft} refusal={refusal} />}
    {team && taken.has(key) && <p className="description">{rowLabel(key)} already has an exception: change it above.</p>}
    <div className="connector-actions">
      <Button size="sm" variant="primary" disabled={!team || !value || taken.has(key)} onClick={() => { onAdd(key, value!); setOpen(false); setTeam(""); setRole(""); setDraft(undefined); }}>Add</Button>
      <Button size="sm" onClick={() => { setOpen(false); setTeam(""); setRole(""); setDraft(undefined); }}>Cancel</Button>
    </div>
  </fieldset>;
}

// ReviewScreen lists what a draft changes before anything is written.
function ReviewScreen({ connector, changes, after, logins, preview, drafts, defaultsText, pending, failure, onApply, onBack, onStarted }: {
  connector: Connector; changes: ReturnType<typeof draftChanges>; after: RoleTarget[]; logins: unknown[] | undefined; preview: PreviewItem[] | undefined; drafts: Drafts; defaultsText: string;
  pending: string; failure: Failure | undefined; onApply: () => void; onBack: () => void; onStarted: () => void;
}) {
  const shared = sharedAfter(after, changes, logins);
  const labels = targetLabels(changes.flatMap(item => [item.from, item.to]));
  const notLoggedIn = [...new Map(changes.filter(item => item.to.kind === "login" && item.to.state !== loginLoggedIn).map(item => [item.to.id, item.to])).values()];
  const failed = (preview ?? []).filter(item => item.error);
  const serverWarnings = (preview ?? []).flatMap(item => (item.outcome?.connectors ?? []).map(row => row.warning ?? "").filter(Boolean));
  return <div className="assignment-review" role="region" aria-label={`Review ${title(connector)} assignments`}>
    {drafts.defaults && <p>The default for every agent becomes <strong>{defaultsText}</strong>.</p>}
    {changes.length ? <div className="table-scroll"><table className="assignment-changes data-table stackable" aria-label="Changes"><thead><tr><th scope="col">Team / role</th><th scope="col">Now</th><th scope="col">After</th></tr></thead>
      <tbody>{changes.map(item => <tr key={item.key}><td><strong>{item.team} / {item.role}</strong></td><td data-label="Now"><TargetText target={item.from} labels={labels} /></td><td data-label="After"><TargetText target={item.to} labels={labels} /></td></tr>)}</tbody></table></div>
      : <p className="description" role="status">No role changes identity: only the stored choices change.</p>}
    <ul className="assignment-consequences" aria-label="What follows">
      {changes.length > 0 && <li>Running cells of {changes.length === 1 ? "this role keep their" : "these roles keep their"} current login until they restart.</li>}
      {shared.map(item => <li key={item.id} className="connector-warning">Login identity <code>{labels.get(item.id) ?? item.name}</code> would be shared by roles {item.roles.join(", ")}. {sharedLoginNote}</li>)}
      {notLoggedIn.map(item => <li key={item.id}><code>{labels.get(item.id) ?? item.name}</code> {item.found ? "is not logged in" : "is not created yet"}: its roles cannot start a harness until it is. <LogIn connector={connector} item={item} onStarted={onStarted} /></li>)}
      {serverWarnings.map(item => <li key={item} className="connector-warning">{item}</li>)}
    </ul>
    {failed.map(item => <Notice key={item.team} tone="danger" title={`Preview failed: ${item.team}`}><p>{item.error!.message}</p></Notice>)}
    {(preview ?? []).length > 0 && <details className="assignment-details"><summary>Show details</summary>
      <p className="description">{(preview ?? []).map(item => item.apply ? `Team ${item.team}: its connector choices are written` : `Team ${item.team}: reapplied with the new defaults`).join("; ")}.</p>
      <div className="assignment-previews">{(preview ?? []).map(item => item.outcome && <PlanView key={item.team} plan={item.outcome.plan} title={`Preview: ${item.team}`} />)}</div>
    </details>}
    <div className="connector-actions assignment-actions">
      <Button variant="primary" disabled={failed.length > 0 || (!!pending && pending !== "apply")} busy={pending === "apply"} onClick={onApply}>{pending === "apply" ? "Applying…" : "Apply"}</Button>
      <Button disabled={!!pending} onClick={onBack}>Back</Button>
    </div>
    {failure && <ErrorNotice error={failure} kind="Team" />}
  </div>;
}
