import { Fragment, useEffect, useId, useMemo, useState, type ReactNode } from "react";
import { ErrorNotice, useResource, type Failure } from "./request";
import { useNotify } from "./notifications";
import { apiFetch } from "@kukeon/api-client";
import { LoginButton, LoginStateBadge, identitiesLink, sendJSON, toFailure } from "./connector-ui";
import { PlanView } from "./team-plan";
import { editBody } from "./team-form.mjs";
import { defaultsAPI, teamsAPI } from "./teams.mjs";
import { teamsLink } from "./routes";
import type { Sources, TeamForm, TeamOutcome, TeamSummary, TeamView } from "./teams.mjs";
import { harnessStates, loginLoggedIn, loginMethods, sharedLoginNote } from "./connectors.mjs";
import type { Connector } from "./connectors.mjs";
import {
  affectedRoles, cellState, cellText, choiceOf, defaultsBody, foldedRoles, gridRows, harnessConnectors, inheritingTeams, keepRows, keepsLoginMethod, loginSummary,
  nextDefaults, ownLoginNames, ownVolumeName, pickIdentity, pickInherit, pickMethod, pickOf, pickOwn, pickSystem, pickerGroups, resolve, roleLogin, roleRuns, ruleText,
  runsAny, sameChoice, sharedRoles, systemNotation, withRoleChoice, withTeamChoice,
} from "./assignments.mjs";
import type { CellState, Choice, GridRow, RoleLogin, RowFlags } from "./assignments.mjs";

// The Assignments tab of the Identities page (#1790, #1812): which identity each team and role authenticates
// a harness with. Rows are All teams (the TeamDefaults), then each team with its roles indented under it;
// columns are the connectors that authenticate a harness. A role cell shows the login identity the role ends
// up with and whether it holds a login; Change opens an editor that writes the existing connector fields only,
// and a change is previewed — every team it recomposes — before it is applied.

type Change = { row: GridRow; connector: Connector; pick: string; choice: Choice | undefined; text: string };
type PreviewItem = { team: string; form?: TeamForm; outcome?: TeamOutcome; error?: Failure };
type Editing = { row: string; connector: string; mode?: string };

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

function rowName(row: GridRow): string { return row.kind === "defaults" ? "All teams" : row.kind === "team" ? row.label : `${row.team}/${row.role}`; }
function title(connector: Connector): string { return connector.title || connector.name; }

// Context is what every cell reads: the defaults' choices, the stored teams, the login identities and the
// System default of a connector.
type Context = { defaults: Record<string, Choice>; byName: Map<string, TeamView>; logins: unknown[] | undefined; system: (connector: Connector) => string; teams: TeamView[] };

function roleOf(team: TeamView | undefined, role: string | undefined) { return team?.view?.roles.items.find(item => item.name === role); }
function runs(row: GridRow, connector: Connector, ctx: Context): boolean {
  if (row.kind !== "role") return true;
  const team = ctx.byName.get(row.team ?? "");
  return roleRuns(roleOf(team, row.role), team?.view?.harnesses.items, connector);
}
function stateOf(row: GridRow, connector: Connector, ctx: Context): CellState {
  return cellState({ row, connector, defaults: ctx.defaults, team: row.team ? ctx.byName.get(row.team) : undefined, system: ctx.system(connector) });
}
function loginOf(row: GridRow, connector: Connector, ctx: Context, state = stateOf(row, connector, ctx)): RoleLogin | undefined {
  return row.kind === "role" ? roleLogin({ logins: ctx.logins, connector, team: row.team, role: row.role, resolved: state.resolved }) : undefined;
}
// teamCount is how many of a team's roles that run the connector's harness resolve to a login identity
// holding a login, of those resolving to a login identity at all.
function teamCount(team: TeamView | undefined, connector: Connector, ctx: Context): { loggedIn: number; total: number } {
  const name = team?.summary.name ?? "";
  let loggedIn = 0, total = 0;
  for (const role of team?.view?.roles.items ?? []) {
    if (!roleRuns(role, team?.view?.harnesses.items, connector)) continue;
    const login = loginOf({ key: `role:${name}/${role.name}`, kind: "role", team: name, role: role.name, label: role.name }, connector, ctx);
    if (!login) continue;
    total++;
    if (login.state === loginLoggedIn) loggedIn++;
  }
  return { loggedIn, total };
}
// aboveText words what Inherit means on a row: the rule of the level above, as compose resolves it.
function aboveText(row: GridRow, connector: Connector, ctx: Context): string {
  const system = ctx.system(connector);
  if (row.kind === "team") {
    const own = ctx.defaults[connector.name];
    return own ? ruleText(pickOf(own, connector, system), own, connector, system, "defaults") : "each role its own";
  }
  const team = ctx.byName.get(row.team ?? "");
  const above = resolve({ name: connector.name, defaults: ctx.defaults, team: { inherit: !!team?.form?.connectors.inherit, items: team?.form?.connectors.items ?? {} } });
  return above.found ? ruleText(pickOf(above.choice, connector, system), above.choice, connector, system, "team") : "each role its own";
}
// describe words a pick the way the cell shows it once picked.
function describe(row: GridRow, connector: Connector, pick: string, choice: Choice | undefined, ctx: Context): string {
  const system = ctx.system(connector);
  if (pick === pickInherit) return row.kind === "defaults" ? "Not set — each role its own" : row.kind === "team" ? `same as All teams → ${aboveText(row, connector, ctx)}` : `same as team ${row.team} → ${aboveText(row, connector, ctx)}`;
  if (pick === pickOwn && row.kind === "role") return `its own login ${ownVolumeName(row.team, row.role, connector)}`;
  return ruleText(pick, choice, connector, system, row.kind);
}

// LoginResult names a role's login identity with its login state, and offers Log in when the identity is
// listed (its scope is known).
function LoginResult({ login, connector, onStarted }: { login: RoleLogin; connector: Connector; onStarted: () => void }) {
  return <>
    <code className="assignment-identity">{login.name}</code>{" "}
    {login.found ? <LoginStateBadge state={login.state} /> : <span className="badge">Not created yet</span>}
    {login.session && <> <span className="badge">Login running</span></>}
    {login.found && login.volume && <> <LoginButton connector={connector.name} title={title(connector)} volume={login.volume} state={login.state} running={!!login.session} method={login.method || undefined} className="subtle-button assignment-login" onStarted={onStarted} /></>}
  </>;
}

// CellResult is what one cell shows: on a role row the identity the role resolves to; on a team row the
// rule in words and how many of its roles are logged in; on the All teams row the rule.
function CellResult({ row, connector, state, ctx, onStarted }: { row: GridRow; connector: Connector; state: CellState; ctx: Context; onStarted: () => void }) {
  const system = ctx.system(connector);
  if (row.kind === "role") {
    const login = loginOf(row, connector, ctx, state);
    return login ? <LoginResult login={login} connector={connector} onStarted={onStarted} /> : <span className="assignment-rule">{cellText(state.resolved, connector, system)}</span>;
  }
  const rule = state.own ? ruleText(state.pick, state.own, connector, system, row.kind) : row.kind === "team" ? "same as All teams" : "each role its own";
  if (row.kind === "defaults") return <span className="assignment-rule">{rule}</span>;
  const count = teamCount(ctx.byName.get(row.team ?? ""), connector, ctx);
  return <span className="assignment-rule">{rule}{count.total > 0 && <span className="description assignment-count"> · {count.loggedIn} of {count.total} logged in</span>}</span>;
}

// Editor is the Change editor of one cell (#1812): four choices that write the same values as the old
// picker — Inherit, own per role, a login identity (the System default among them), a token method.
function Editor({ row, connector, state, value, mode: initialMode, ctx, ownNames, disabled, onPick, onClose }: {
  row: GridRow; connector: Connector; state: CellState; value: { pick: string; choice: Choice | undefined } | undefined; mode?: string; ctx: Context; ownNames: string[]; disabled: boolean;
  onPick: (pick: string, choice: Choice | undefined) => void; onClose: () => void;
}) {
  const name = useId();
  const system = ctx.system(connector);
  const pick = value?.pick ?? state.pick;
  const current = value ? value.choice : state.own;
  const modeOf = (item: string) => item === pickInherit ? "inherit" : item === pickOwn ? "own" : item.startsWith(pickMethod) ? "token" : "shared";
  const [mode, setMode] = useState(initialMode ?? modeOf(pick));
  const login = loginMethods(connector).length > 0;
  const tokens = connector.methods.filter(method => !keepsLoginMethod(connector, method.name));
  const own = row.kind === "role" ? ownVolumeName(row.team, row.role, connector) : "";
  const groups = pickerGroups(ctx.logins, connector, system, { ownNames, exclude: own });
  const sharedPick = mode === "shared" && (pick === pickSystem || pick.startsWith(pickIdentity)) ? pick : "";
  const listed = groups.some(group => group.items.some(item => item.value === sharedPick));
  const method = pick.startsWith(pickMethod) ? pick.slice(pickMethod.length) : tokens[0]?.name ?? "";
  const stateValue = pick.startsWith(pickMethod) ? current?.state ?? "" : "";
  const choose = (next: string, harness = "") => onPick(next, next === pickInherit ? undefined : choiceOf(next, connector, system, harness));
  const label = `${title(connector)} for ${row.kind === "defaults" ? "All teams" : row.kind === "team" ? row.team : `${row.team} / ${row.role}`}`;
  const inheritLabel = row.kind === "defaults" ? "Not set — each role its own" : row.kind === "team" ? "Same as All teams" : `Same as team ${row.team}`;
  const radio = (id: string, text: ReactNode, onSelect: () => void, enabled = true) => <label className="schema-check"><input type="radio" name={name} checked={mode === id} disabled={disabled || !enabled} onChange={() => { setMode(id); onSelect(); }} /><span>{text}</span></label>;
  return <fieldset className="assignment-editor" disabled={disabled} aria-label={label}>
    <legend>{label}</legend>
    <div className="assignment-choice">{radio("inherit", <>{inheritLabel}{row.kind !== "defaults" && <span className="description"> → {aboveText(row, connector, ctx)}</span>}</>, () => choose(pickInherit))}</div>
    {login && <div className="assignment-choice">{radio("own", row.kind === "role" ? <>Its own login <code>{own}</code></> : <>Each role its own login</>, () => choose(pickOwn))}</div>}
    {login && <div className="assignment-choice">
      {radio("shared", "A shared login", () => { if (sharedPick) choose(sharedPick); }, groups.length > 0)}
      {mode === "shared" && <select aria-label={`${label} login identity`} value={sharedPick} onChange={event => { if (event.target.value) choose(event.target.value); }}>
        <option value="">Choose a login identity…</option>
        {groups.map(group => <optgroup key={group.key} label={group.label}>{group.items.map(item => <option key={item.value} value={item.value}>{item.label}{item.state ? ` — ${item.state}` : ""}</option>)}</optgroup>)}
        {sharedPick && !listed && <option value={sharedPick}>{sharedPick.slice(pickIdentity.length)}</option>}
      </select>}
    </div>}
    {tokens.length > 0 && <div className="assignment-choice">
      {radio("token", login ? "A token instead of a login" : "A token", () => choose(`${pickMethod}${method}`))}
      {mode === "token" && <>
        <select aria-label={`${label} method`} value={method} onChange={event => choose(`${pickMethod}${event.target.value}`, stateValue)}>{tokens.map(item => <option key={item.name} value={item.name}>{item.name}</option>)}</select>
        <label className="assignment-state">state <select aria-label={`${label} harness state`} value={stateValue} onChange={event => choose(`${pickMethod}${method}`, event.target.value)}>
          {harnessStates.map(item => <option key={item} value={item === harnessStates[0] ? "" : item}>{item}</option>)}
        </select></label>
      </>}
    </div>}
    <div className="connector-actions"><button type="button" className="subtle-button" onClick={onClose}>Close</button></div>
  </fieldset>;
}

export function AssignmentsTab({ revision, onChanged }: { revision: number; onChanged: () => void }) {
  const [reads, setReads] = useState(0);
  // While a login session runs the login identities are re-read every few seconds, so a cell's state
  // follows the login as it ends.
  const [tick, setTick] = useState(0);
  const catalog = useResource<Connector[]>("/connectors", revision);
  const logins = useResource<unknown[]>("/connectors/logins", revision + reads + tick);
  const sources = useResource<Sources>("/sources", revision + reads);
  const { teams, error } = useTeams(revision + reads);
  const [change, setChange] = useState<Change>();
  const [editing, setEditing] = useState<Editing>();
  const [preview, setPreview] = useState<PreviewItem[]>();
  const [pending, setPending] = useState("");
  const [failure, setFailure] = useState<Failure>();
  const [warnings, setWarnings] = useState<string[]>([]);
  const [overrides, setOverrides] = useState(false);
  const [notLoggedIn, setNotLoggedIn] = useState(false);
  const { notify } = useNotify();
  const running = (logins.data ?? []).some(item => !!(item as { session?: unknown } | null)?.session);
  useEffect(() => {
    if (!running) return undefined;
    const timer = window.setInterval(() => setTick(value => value + 1), 3000);
    return () => window.clearInterval(timer);
  }, [running]);
  const columns = harnessConnectors(catalog.data);
  const defaults = (sources.data?.defaultForm?.connectors ?? {}) as Record<string, Choice>;
  const rows = useMemo(() => gridRows(defaults, teams), [defaults, teams]);
  const byName = new Map((teams ?? []).map(team => [team.summary.name, team]));
  const ctx: Context = { defaults, byName, logins: logins.data, system: connector => systemNotation(logins.data, connector), teams: teams ?? [] };
  const reset = () => { setChange(undefined); setPreview(undefined); setFailure(undefined); setEditing(undefined); };

  // The teams a change recomposes, each with the form it is previewed and applied with.
  function planned(next: Change): PreviewItem[] {
    if (next.row.kind === "defaults") {
      const items = nextDefaults(defaults, next.connector.name, next.choice);
      return inheritingTeams(teams).map(name => ({ team: name, form: { ...byName.get(name)!.form!, connectors: { inherit: false, items } } }));
    }
    const team = byName.get(next.row.team ?? "");
    if (!team?.form) return [];
    const form = next.row.kind === "team" ? withTeamChoice(team.form, next.connector.name, next.choice, defaults)
      : withRoleChoice(team.form, next.row.role ?? "", next.connector.name, next.choice, sources.data?.defaultForm?.roles);
    return [{ team: team.summary.name, form }];
  }
  async function runPreview() {
    if (!change || pending) return;
    setPending("preview"); setFailure(undefined);
    const items = planned(change);
    const out = await Promise.all(items.map(async item => {
      try { return { ...item, outcome: await sendJSON<TeamOutcome>(teamsAPI("preview"), editBody(item.team, item.form!)) }; }
      catch (caught) { return { ...item, error: toFailure(caught) }; }
    }));
    setPreview(out);
    setPending("");
  }
  async function apply() {
    if (!change || !preview || pending) return;
    setPending("apply"); setFailure(undefined);
    const found: string[] = [];
    try {
      if (change.row.kind === "defaults") {
        await sendJSON(defaultsAPI, defaultsBody(change.connector.name, change.choice));
        for (const item of preview) {
          const outcome = await sendJSON<TeamOutcome>(teamsAPI(item.team, "reapply"), {});
          found.push(...(outcome.result?.warnings ?? []));
        }
      } else {
        for (const item of preview) {
          const outcome = await sendJSON<TeamOutcome>(teamsAPI(), editBody(item.team, item.form!));
          found.push(...(outcome.result?.warnings ?? []));
        }
      }
      notify({ key: `assignment:${change.row.key}:${change.connector.name}`, tone: "success", message: `${title(change.connector)} for ${rowName(change.row)} set to ${change.text}${preview.length ? `; recomposed ${preview.map(item => item.team).join(", ")}` : ""}.` });
      setWarnings(found);
      reset();
      setReads(value => value + 1);
      onChanged();
    } catch (caught) { setFailure(toFailure(caught)); }
    finally { setPending(""); }
  }
  // pick holds one pending change; picking the stored value again drops it.
  function pick(row: GridRow, connector: Connector, value: string, choice: Choice | undefined) {
    const stored = stateOf(row, connector, ctx);
    const same = value === stored.pick && (value === pickInherit || sameChoice(choice, stored.own));
    setPreview(undefined); setFailure(undefined);
    setChange(same ? undefined : { row, connector, pick: value, choice, text: describe(row, connector, value, choice, ctx) });
  }

  // The rows the filters keep, roles that run no harness of any column folded into their team's line.
  const flags: Record<string, RowFlags> = {};
  for (const row of rows) {
    flags[row.key] = {
      own: columns.some(connector => runs(row, connector, ctx) && !!stateOf(row, connector, ctx).own),
      empty: row.kind === "role" && columns.some(connector => { if (!runs(row, connector, ctx)) return false; const login = loginOf(row, connector, ctx); return !!login && login.state !== loginLoggedIn; }),
    };
  }
  const shown = keepRows(rows.filter(row => {
    if (row.kind !== "role") return true;
    const team = byName.get(row.team ?? "");
    return runsAny(roleOf(team, row.role), team?.view?.harnesses.items, columns);
  }), flags, { overrides, notLoggedIn });
  const affected = change ? affectedRoles(teams, change.row, change.connector) : [];
  const identity = change?.choice?.identity ?? "";
  const shared = change && identity ? sharedRoles(logins.data, identity, affected) : [];
  const serverWarnings = (preview ?? []).flatMap(item => (item.outcome?.connectors ?? []).map(row => row.warning ?? "").filter(Boolean));
  const loading = catalog.loading || (!teams && !error) || (sources.loading && !sources.data);
  const isEditing = (row: GridRow, connector: Connector) => editing?.row === row.key && editing.connector === connector.name;
  const allTeams = rows.find(row => row.kind === "defaults");
  const refresh = () => setReads(value => value + 1);

  function cell(row: GridRow, connector: Connector) {
    const label = `${rowName(row)} ${title(connector)}`;
    if (!runs(row, connector, ctx)) return <td key={connector.name} className="assignment-cell" aria-label={label}><span className="description">—</span></td>;
    const state = stateOf(row, connector, ctx);
    const mine = change && change.row.key === row.key && change.connector.name === connector.name ? change : undefined;
    return <td key={connector.name} className={`assignment-cell${mine ? " is-pending" : ""}`} aria-label={label}>
      <div className="assignment-result">
        {mine ? <><span className="assignment-rule">{mine.text}</span> <span className="badge assignment-pending">Pending</span></> : <CellResult row={row} connector={connector} state={state} ctx={ctx} onStarted={refresh} />}
        {!isEditing(row, connector) && <button type="button" className="subtle-button assignment-change-button" aria-label={`Change ${label}`} disabled={!!pending || (!!change && !mine)} onClick={() => { setEditing({ row: row.key, connector: connector.name }); }}>Change</button>}
      </div>
      {isEditing(row, connector) && <Editor key={`${row.key}:${connector.name}:${editing?.mode ?? ""}`} row={row} connector={connector} state={state} value={mine ? { pick: mine.pick, choice: mine.choice } : undefined} mode={editing?.mode} ctx={ctx} ownNames={ownLoginNames(teams, connector)} disabled={!!pending}
        onPick={(value, choice) => pick(row, connector, value, choice)} onClose={() => setEditing(undefined)} />}
    </td>;
  }

  return <section className="panel identity-assignments" aria-label="Assignments">
    <div className="panel-heading"><h2>Assignments</h2><span className="badge">{teams?.length ?? 0} teams</span></div>
    <div className="panel-body">
      <p className="description">Which login identity — or token — each team and role authenticates a harness with. A team that sets nothing gives each role its own, <code>{"<team>-<role>-<harness>-state"}</code>; a role takes its team's choice, and a team All teams'. The System default is the login identity of the <code>default</code> team's <code>agent</code> role. Running cells keep their identity until they are restarted. Login identities are listed on the <a href={identitiesLink()}>Identities</a> tab; Git and GitHub identities per role are set in Edit team › Credentials, on the <a href={teamsLink()}>Teams</a> page.</p>
      {catalog.error && <ErrorNotice error={catalog.error} kind="Connector" />}
      {error && <ErrorNotice error={error} kind="Team" />}
      {sources.error && <p className="stale">The defaults could not be read: {sources.error.message}</p>}
      {loading && <p role="status">Loading assignments…</p>}
      {warnings.map(item => <p key={item} className="connector-warning" role="note">{item}</p>)}
      {teams && catalog.data && (columns.length ? <>
        <div className="assignment-summary" role="group" aria-label="Login identities">{columns.map(connector => {
          const sum = loginSummary(logins.data, connector);
          const sharing = connector.methods.some(method => keepsLoginMethod(connector, method.name));
          return <p key={connector.name} className="assignment-summary-line"><strong>{title(connector)}:</strong> <span>{sum.total} {sum.total === 1 ? "login identity" : "login identities"} · {sum.loggedIn} logged in</span>
            {sharing && allTeams && <> <button type="button" className="subtle-button" disabled={!!pending || (!!change && !(change.row.kind === "defaults" && change.connector.name === connector.name))} onClick={() => setEditing({ row: allTeams.key, connector: connector.name, mode: "shared" })}>Share one login…</button></>}</p>;
        })}</div>
        <div className="list-controls assignment-filters">
          <label className="schema-check"><input type="checkbox" checked={overrides} onChange={event => setOverrides(event.target.checked)} />Only overrides</label>
          <label className="schema-check"><input type="checkbox" checked={notLoggedIn} onChange={event => setNotLoggedIn(event.target.checked)} />Not logged in</label>
        </div>
        <div className="table-scroll"><table className="assignment-grid" aria-label="Team identity assignments"><thead><tr><th scope="col">Team / role</th>{columns.map(connector => <th scope="col" key={connector.name}>{title(connector)}</th>)}</tr></thead><tbody>
          {shown.map((row, i) => {
            const next = shown[i + 1];
            const team = row.team ? byName.get(row.team) : undefined;
            const folded = row.kind !== "defaults" && (!next || next.kind !== "role" || next.team !== row.team) ? foldedRoles(team, columns) : [];
            return <Fragment key={row.key}>
              <tr className={`assignment-${row.kind}`} aria-label={rowName(row)}>
                <th scope="row">{row.kind === "role" ? <span className="assignment-role">{row.label}</span> : <strong className="assignment-team-name">{row.kind === "defaults" ? "All teams" : row.label}</strong>}{row.system && <> <span className="badge">system</span></>}</th>
                {columns.map(connector => cell(row, connector))}
              </tr>
              {folded.length > 0 && <tr className="assignment-folded"><td colSpan={columns.length + 1}><span className="description">{folded.length} {folded.length === 1 ? "role runs" : "roles run"} no harness here: {folded.join(", ")}</span></td></tr>}
            </Fragment>;
          })}
        </tbody></table></div>
      </> : <p>No connector authenticates a harness.</p>)}
      {change && <div className="assignment-change" role="region" aria-label="Pending change">
        <>
          <p><strong>{title(change.connector)}</strong> for <strong>{rowName(change.row)}</strong> → {change.text}.{" "}
            {change.row.kind === "defaults" ? <>Writes <code>connectors.{change.connector.name}</code> of the TeamDefaults and recomposes the teams that inherit it: {inheritingTeams(teams).join(", ") || "none"}.</> : change.row.kind === "team" ? <>Writes <code>spec.connectors.{change.connector.name}</code> of team {change.row.team}.</> : <>Writes <code>connectors.{change.connector.name}</code> of role {change.row.role} in team {change.row.team}.</>}</p>
          {shared.length > 1 && <p className="connector-warning" role="note">Login identity <code>{identity.split("@")[0]}</code> would be shared by roles {shared.join(", ")}. {sharedLoginNote}</p>}
          <div className="connector-actions">
            <button type="button" disabled={!!pending} onClick={() => void runPreview()}>{pending === "preview" ? "Previewing…" : "Preview"}</button>
            <button type="button" className="primary-action" disabled={!!pending || !preview || preview.some(item => item.error)} onClick={() => void apply()}>{pending === "apply" ? "Applying…" : "Apply"}</button>
            <button type="button" className="subtle-button" disabled={!!pending} onClick={reset}>Cancel</button>
          </div>
          {failure && <ErrorNotice error={failure} kind="Team" />}
        </>
      </div>}
      {change && preview && <div className="assignment-previews" role="region" aria-label="Previews">
        {!preview.length && <p className="description" role="status">No team inherits it: only the defaults change.</p>}
        {serverWarnings.map(item => <p key={item} className="connector-warning" role="note">{item}</p>)}
        {preview.map(item => item.error ? <div key={item.team} className="error" role="alert"><strong>Preview failed: {item.team}</strong><p>{item.error.message}</p></div>
          : item.outcome && <PlanView key={item.team} plan={item.outcome.plan} title={`Preview: ${item.team}`} />)}
      </div>}
    </div>
  </section>;
}
