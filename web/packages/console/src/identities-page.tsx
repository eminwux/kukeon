import { Fragment, useEffect, useMemo, useState, type ReactNode } from "react";
import { ErrorNotice, useResource, type Failure } from "./request";
import { useFailureReport, useNotify } from "./notifications";
import type { InventoryResource } from "./inventory";
import { catalogDeleteAPI } from "./catalog-url.mjs";
import { IdentityForm, IdentitySelect, LoginButton, LoginStateBadge, SecretStateBadge, ScopeGroup, ScopePicker, connectorAPI, connectorCatalogLink, defaultsLink, identitiesLink, identityPageLink, levelLabel, newIdentityLink, sendJSON, toFailure } from "./connector-ui";
import { Disclosure } from "@kukeon/ui";
import { connectorSetUp, notSetUpText } from "./onboarding.mjs";
import {
  allowedLevels, connectorLevels, defaultRow, defaultScopeName, defaultTargets, deliveryText, identitiesFor,
  listedConnectors, refKey, refLabel, refScope, scopeAt, scopeFromParts, scopeLevel, scopeLevels, scopeParts, scopeQuery, secretRef, sharedLoginNote, targetScope, usageFor,
} from "./connectors.mjs";
import type { Connector, ConnectorDefault, ConnectorUsage, DefaultTarget, Identity, Scope, SecretRef } from "./connectors.mjs";
import { BulkActions, SelectAllBox, SelectRowBox, countNoun, useSelection, type BulkAction, type BulkRow, type Selection } from "./bulk-ui";
import { hereLink, navigate, routeHref } from "./router";
import { defaultRole, defaultTeam, filterRows, findRow, identityRows, kindLogin, loginMethodOf, markDefaults, pageKind, pageLogin, pageOf, pageSecret, pinnedFor, scopeLabel, searchRows, splitPinned, systemDefaults, unpinnedRows, unsetText, usedBySummary } from "./identities.mjs";
import type { IdentityRow, SystemDefault } from "./identities.mjs";
import { AssignmentsTab } from "./assignments-tab";
import { IdentityDetailPage } from "./identity-page";
import { NewIdentityWizard, useScope } from "./new-identity";

// The Identities page (#1790): every credential a cell uses, from the connector catalog
// (GET /api/connectors), the tagged Secrets and the login identities. A connector added as one
// connector.yaml is listed, given identities and defaulted here with no change to this file. The
// catalog itself is read-only on the Daemon page's Connectors tab.

function configLink(config: { name: string; realm?: string; space?: string; stack?: string }): string {
  return routeHref("/configs/" + [config.realm, config.space, config.stack, config.name].filter((value): value is string => !!value).map(encodeURIComponent).join("/"));
}
const identityNoun = countNoun("identity", "identities");
function deleteKind(row: IdentityRow): "secrets" | "volumes" { return row.kind === kindLogin ? "volumes" : "secrets"; }
function rowNoun(row: IdentityRow): string { return `${row.title} ${row.kind === kindLogin ? "login identity" : "identity"}`; }

// UsedBy sums up who uses an identity — "103 Configs · 5 teams", or the defaults naming it when no
// Config does — or says Unused. The Configs themselves are listed on the identity's page (#1805).
function UsedBy({ row }: { row: IdentityRow }) {
  if (row.unused) return <span className="badge identity-unused" title="No Config and no default uses it: it can be deleted.">Unused</span>;
  return <span className="description">{usedBySummary(row)}</span>;
}

// IdentityCells are the cells of one identity's row after its name: connector, method or type, scope,
// status and users. One line per identity: the detail lives on its page (#1805).
function IdentityCells({ row }: { row: IdentityRow }) {
  return <>
    <td><a href={identitiesLink(row.connector)}>{row.title}</a></td>
    <td><code>{row.kind === kindLogin ? row.method : row.type}</code></td>
    <td className="scope-cell">{scopeLabel(row)}</td>
    <td>{row.kind === kindLogin ? <LoginStateBadge state={row.status} identity={row} /> : row.secret ? <SecretStateBadge status={row.secret} /> : <span className="description">—</span>}</td>
    <td><UsedBy row={row} /></td>
  </>;
}

// IdentityName links to the identity's page (#1805), a login identity not created yet included.
function IdentityName({ row }: { row: IdentityRow }) {
  return <><a className="resource-name" href={identityPageLink(row.connector, pageKind(row), row.ref)}>{row.name}</a>
    {row.kind === kindLogin && !row.exists && <> <span className="badge">Not created yet</span></>}
    {row.session && <> <span className="badge">Login running</span></>}</>;
}

// RowActions is Log in / Log in again for a login identity. Rotate and Delete are on the identity's page.
function RowActions({ row, onChanged }: { row: IdentityRow; onChanged: () => void }) {
  return <td className="connector-row-actions">
    {row.kind === kindLogin && <LoginButton connector={row.connector} title={row.title} volume={row.ref} state={row.status} running={!!row.session} method={row.method || undefined} returnTo={hereLink()} onStarted={onChanged} />}
  </td>;
}

// SystemDefaultRow is a pinned row: the identity a connector × method falls back to on a fresh realm —
// the default team's agent login identity, or the default realm's Realm default — or Not set up. An
// identity pinned here is not listed again below.
function SystemDefaultRow({ item, connector, selection, onChanged }: { item: SystemDefault; connector: Connector | undefined; selection: Selection; onChanged: () => void }) {
  const row = item.row;
  const label = `System default for ${item.title}${item.method ? ` ${item.method}` : ""}`;
  if (row) return <tr className="system-default" aria-label={label}>
    <td className="bulk-column">{row.exists && <SelectRowBox selection={selection} rowKey={row.key} label={`Select ${rowNoun(row)} ${refLabel(row.ref)}`} />}</td>
    <td><IdentityName row={row} /> <span className="badge system-default-badge">System default</span></td>
    <IdentityCells row={row} />
    <RowActions row={row} onChanged={onChanged} />
  </tr>;
  const login = item.kind === kindLogin;
  return <tr className="system-default" aria-label={label}>
    <td className="bulk-column" />
    <td>{login && connector?.harness ? <span className="resource-name">{`${defaultTeam}-${defaultRole}-${connector.harness}-state`}</span> : <span className="description">Not set up</span>} <span className="badge system-default-badge">System default</span></td>
    <td><a href={identitiesLink(item.connector)}>{item.title}</a></td>
    <td><code>{item.method || (login && loginMethodOf(connector)) || "—"}</code></td>
    <td className="scope-cell">{defaultScopeName}</td>
    <td>{login ? <span className="description">The default team is not applied: <code>kuke team init</code> applies it.</span> : <span className="description">No Realm default</span>}</td>
    <td><span className="description">—</span></td>
    <td className="connector-row-actions">{!login && <a className="subtle-button" href={newIdentityLink(undefined, { realm: defaultScopeName }, item.method ? `${item.connector}/secret:${item.method}` : item.connector)} aria-label={`Set up the ${label}`}>Create one</a>}</td>
  </tr>;
}

// IdentitiesTable is every identity in one table, one line each — the tagged Secrets and the login
// identities — with the system defaults pinned first and the rest searched by name and paged. Log in and
// bulk delete are the row actions; an identity's name opens its page, where Rotate and Delete are (#1805),
// and creating one is a page of its own.
function IdentitiesTable({ label, rows, pinned, connectors, error, controls, onChanged }: {
  label: string;
  rows: IdentityRow[];
  pinned: SystemDefault[];
  connectors: Connector[];
  error: string;
  controls?: ReactNode;
  onChanged: () => void;
}) {
  const [query, setQuery] = useState("");
  // Pinned rows without an identity fold into one line, collapsed by default (#1812).
  const [unsetOpen, setUnsetOpen] = useState(false);
  const { set: pinnedSet, unset: pinnedUnset } = splitPinned(pinned);
  const [page, setPage] = useState(0);
  // The identities being deleted, and the failed deletes still shown: a batch deletes several at once (#1745).
  const [pending, setPending] = useState<Set<string>>(() => new Set());
  const [failures, setFailures] = useState<{ target: string; message: string }[]>([]);
  const { notify } = useNotify();
  // remove deletes one identity and resolves to its outcome; quiet leaves the toast and the failure notice
  // to a batch, which reports every row once.
  async function remove(row: IdentityRow, quiet = false): Promise<{ ok: boolean; message: string }> {
    const target = `${rowNoun(row)} ${refLabel(row.ref)}`;
    if (pending.has(row.key)) return { ok: false, message: "A delete of it is still running." };
    setPending(old => new Set(old).add(row.key));
    setFailures(old => old.filter(item => item.target !== target));
    try {
      await sendJSON(catalogDeleteAPI(deleteKind(row), [...refScope(row.ref), row.ref.name]), "{}");
      if (!quiet) notify({ key: `identity-delete:${row.key}`, tone: "success", message: `${rowNoun(row)} ${row.name} deleted.` });
      return { ok: true, message: "" };
    } catch (caught) {
      const message = toFailure(caught).message;
      if (!quiet) setFailures(old => [...old, { target, message }]);
      return { ok: false, message };
    } finally {
      setPending(old => { const next = new Set(old); next.delete(row.key); return next; });
      onChanged();
    }
  }
  // The rows below the pinned ones: an identity pinned as a System default is listed once.
  const below = unpinnedRows(rows, pinned);
  const matching = searchRows(below, query);
  const shown = pageOf(matching, page);
  const pinnedRows = pinned.flatMap(item => item.row ? [item.row] : []);
  // Row selection and bulk delete (#1745); a login identity not created yet has nothing to delete.
  const deletable = rows.filter(row => row.exists);
  const byKey = new Map(deletable.map(row => [row.key, row]));
  const selection = useSelection([...byKey.keys()], !error);
  const selectable = [...pinnedRows, ...matching].filter(row => row.exists).map(row => row.key);
  type SelectedRow = BulkRow & { row: IdentityRow };
  const selectedRows: SelectedRow[] = deletable.filter(row => selection.has(row.key)).map(row => ({ key: row.key, scope: [...row.scope, row.name], label: refLabel(row.ref), row }));
  const bulkDelete: BulkAction<SelectedRow>[] = [{ name: "delete", verb: "Delete", danger: true,
    consequence: "Deletes each identity: a Secret, or a login identity's Volume with its login. A cell or team that uses one loses its credential.",
    reasonOf: item => pending.has(item.key) ? "a delete of it is still running" : "",
    acknowledgment: "I understand this permanently deletes every identity listed." }];
  const find = (name: string) => connectors.find(item => item.name === name);
  return <section className="panel connector-identities" aria-label={label}>
    <div className="panel-heading"><h2>{label}</h2><span className="badge">{rows.length} stored</span></div>
    <div className="panel-body">
      {error && <p className="stale">{error}</p>}
      {failures.map(failure => <div key={failure.target} className="error" role="alert"><strong>Delete failed: {failure.target}</strong><p>{failure.message}</p></div>)}
      <BulkActions rows={selectedRows} actions={bulkDelete} noun={identityNoun} selection={selection} run={item => remove(item.row, true)} />
      <div className="list-controls identities-controls">{controls}<label className="search-field">Search<input type="search" aria-label="Search identities" value={query} placeholder="Search identities…" onChange={event => { setQuery(event.target.value); setPage(0); }} /></label><span className="result-count">{matching.length} {matching.length === 1 ? "result" : "results"}</span></div>
      {rows.length || pinned.length ? <>
        <div className="table-scroll"><table aria-label={label}><thead><tr><th scope="col" className="bulk-column"><SelectAllBox selection={selection} matching={selectable} label={`Select all ${identityNoun(selectable.length)}`} /></th><th scope="col">Name</th><th scope="col">Connector</th><th scope="col">Method / type</th><th scope="col">Scope</th><th scope="col">Status</th><th scope="col">Used by</th><th scope="col"><span className="sr-only">Actions</span></th></tr></thead>
          {pinned.length > 0 && <tbody className="system-defaults" aria-label="System defaults">
            {pinnedSet.map(item => <SystemDefaultRow key={item.key} item={item} connector={find(item.connector)} selection={selection} onChanged={onChanged} />)}
            {pinnedUnset.length > 0 && <tr className="system-default-unset"><td className="bulk-column" /><td colSpan={7}><button type="button" className="text-button" aria-expanded={unsetOpen} onClick={() => setUnsetOpen(value => !value)}>{unsetText(pinnedUnset)}</button></td></tr>}
            {unsetOpen && pinnedUnset.map(item => <SystemDefaultRow key={item.key} item={item} connector={find(item.connector)} selection={selection} onChanged={onChanged} />)}
          </tbody>}
          <tbody>{shown.items.map(row => <tr key={row.key}>
            <td className="bulk-column">{row.exists && <SelectRowBox selection={selection} rowKey={row.key} label={`Select ${rowNoun(row)} ${refLabel(row.ref)}`} />}</td>
            <td><IdentityName row={row} /></td>
            <IdentityCells row={row} />
            <RowActions row={row} onChanged={onChanged} />
          </tr>)}</tbody>
        </table></div>
        {!matching.length && below.length > 0 && <div className="empty-state"><h3>No matching identities</h3></div>}
        {matching.length > shown.items.length && <div className="pagination"><span>{`${shown.first}–${shown.end} of ${shown.total}`}</span><button type="button" disabled={!shown.page} onClick={() => setPage(shown.page - 1)}>Previous</button><button type="button" disabled={shown.page >= shown.last} onClick={() => setPage(shown.page + 1)}>Next</button></div>}
      </> : <p>No identities are stored.</p>}
    </div>
  </section>;
}

// RotateIdentityPage is #/identities/<name>/rotate-identity?identity=[…], the rotate form of one identity.
// Saving or cancelling returns to the Identities page filtered on the connector.
function RotateIdentityPage({ connector, identity, identities, secrets, secretsLoading, onChanged }: {
  connector: Connector;
  identity: string[] | undefined;
  identities: Identity[];
  secrets: unknown[] | undefined;
  secretsLoading: boolean;
  onChanged: () => void;
}) {
  const title = connector.title || connector.name;
  const back = identitiesLink(connector.name);
  const leave = () => { navigate(back); };
  const saved = (_: SecretRef, shown: boolean) => { onChanged(); if (shown) leave(); };
  const wanted = identity ? refKey({ name: identity.at(-1) ?? "", ...scopeFromParts(identity.slice(0, -1)) }) : "";
  const existing = identities.find(item => refKey(item) === wanted);
  return <>
    <div className="detail-actions"><a href={back}>← Back to {title}</a></div>
    <section className="panel connector-identity-page" aria-label={`Rotate ${title} identity`}><div className="panel-body">
      {existing ? <IdentityForm key={`rotate:${refKey(existing)}`} connector={connector} scope={secretRef(existing)!} existing={existing} secrets={secrets} onSaved={saved} onCancel={leave} />
        : secretsLoading ? <p role="status">Loading identities…</p>
          : <div className="error" role="alert"><strong>Identity not found</strong><p>No {title} identity {identity?.at(-1) ? <code>{identity.at(-1)}</code> : ""} is stored{identity && identity.length > 1 ? <> in {identity.slice(0, -1).join(" / ")}</> : ""}. <a href={back}>Back to {title}</a></p></div>}
    </div></section>
  </>;
}

// DefaultTargetEditor leads with the identity that resolves for one connector
// method in the chosen scope and the level it comes from, then lets the user
// choose another at any level the connector allows. The per-level table, with
// its Clear buttons, sits behind a disclosure.
function DefaultTargetEditor({ connector, target, scope, row, identities, onChanged }: { connector: Connector; target: DefaultTarget; scope: Scope; row: ConnectorDefault | undefined; identities: Identity[]; onChanged: () => void }) {
  const title = connector.title || connector.name;
  const name = target.method ? `${title} ${target.method}` : title;
  const allowed = allowedLevels(connector, scope);
  const shown = scopeLevels.filter(level => scopeLevel(scopeAt(scope, level)) === level);
  const [level, setLevel] = useState("");
  const [choice, setChoice] = useState<Partial<SecretRef>>();
  const [levelsOpen, setLevelsOpen] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<Failure>();
  const { notify } = useNotify();
  const { report } = useFailureReport();
  // Default to the deepest level the scope names: the one the picker points at.
  const picked = allowed.includes(level) ? level : allowed.at(-1) ?? "";
  const ref = secretRef(choice);
  async function save(at: string, identity: SecretRef | null) {
    if (pending || !at) return;
    setPending(true); setError(undefined);
    try {
      await sendJSON(connectorAPI(connector.name, "defaults"), { scope: scopeAt(scope, at), ...(target.method ? { method: target.method } : {}), identity });
      notify({ key: `connector-default:${connector.name}:${target.method}`, tone: "success", message: identity ? `${name} default set to ${identity.name} at ${levelLabel(at, scope)}.` : `${name} default cleared at ${levelLabel(at, scope)}.` });
      setChoice(undefined);
      onChanged();
    } catch (caught) { report(toFailure(caught), { key: `connector-default:${connector.name}:${target.method}`, title: `${name} default not changed` }, setError); }
    finally { setPending(false); }
  }
  const setLevels = shown.filter(item => row?.levels?.[item]).length;
  return <div className="connector-default" role="group" aria-label={`${name} default`}>
    <h3>{target.method ? <><code>{target.method}</code> method</> : "Resolves to"}</h3>
    <p className={`connector-effective${row?.effective && !row.missing ? "" : " is-unresolved"}`} role="status">{row?.effective
      ? <><strong className="connector-effective-name">{row.effective.name}</strong> <span className="description">{refScope(row.effective).join(" / ")}</span> <span className="badge">{row.origin ? `${row.origin[0].toUpperCase()}${row.origin.slice(1)} default` : "Default"}</span>{row.origin && <span className="description"> — from the {levelLabel(row.origin, scope)} level</span>}{row.missing && <> <span className="badge needs-connector">Secret missing</span> <span className="description">This default names a Secret that is not stored, so it does not resolve: a Config here that picks no identity cannot create cells.</span></>}</>
      : <><strong className="connector-effective-name">No default resolves in this scope.</strong> <span className="description">A Config here that picks no identity cannot create cells.</span></>}</p>
    <p className="description">Delivered as {deliveryText({ delivery: target.delivery, ...connector.methods.find(method => method.name === target.method) })}.{target.description && <> {target.description}</>}</p>
    <div className="schema-fields">
      <label className="schema-field"><span>Level</span><select aria-label={`${name} default level`} value={picked} disabled={pending || !allowed.length} onChange={event => setLevel(event.target.value)}>{allowed.map(item => <option key={item} value={item}>{levelLabel(item, scope)}</option>)}</select></label>
      {identities.length ? <IdentitySelect label={`${name} default identity`} identities={identities} value={choice} emptyLabel="Select an identity…" disabled={pending} realm={scope.realm} onChange={setChoice} />
        : <div className="schema-field"><span>Identity</span><p className="description">No {title} identity is stored. <a href={newIdentityLink(connector.name, scope)}>Create an identity</a> to set it as the default.</p></div>}
    </div>
    {identities.length > 0 && <div className="connector-actions"><button type="button" disabled={!ref || !picked || pending} onClick={() => void save(picked, ref ?? null)}>{pending ? "Saving…" : "Set default"}</button></div>}
    {error && <ErrorNotice error={error} kind="Scope" />}
    <Disclosure level={3} className="connector-default-levels" title="Defaults by level" summary={`${setLevels} of ${shown.length} set`} label={`${name} defaults by level`} open={levelsOpen} onToggle={setLevelsOpen}>
      <div className="table-scroll"><table aria-label={`${name} defaults by level`}><thead><tr><th scope="col">Level</th><th scope="col">Scope</th><th scope="col">Default identity</th><th scope="col"><span className="sr-only">Actions</span></th></tr></thead><tbody>
        {shown.map(item => {
          const set = row?.levels?.[item];
          return <tr key={item}>
            <td>{item}</td>
            <td className="scope-cell">{scopeParts(scopeAt(scope, item)).join(" / ")}</td>
            <td>{set ? <><code>{set.name}</code> <span className="description">{refScope(set).join(" / ")}</span></> : allowed.includes(item) ? <span className="description">Not set</span> : <span className="description">Not available: {title} defaults are set at {connectorLevels(connector).join(" or ")} level</span>}{row?.origin === item && <> <span className="badge">Effective</span></>}</td>
            <td className="connector-row-actions">{set && allowed.includes(item) && <button type="button" className="subtle-button" aria-label={`Clear ${name} default at ${item} level`} disabled={pending} onClick={() => void save(item, null)}>Clear</button>}</td>
          </tr>;
        })}
      </tbody></table></div>
    </Disclosure>
  </div>;
}

// NeedsDefault lists the Configs of a connector that have no identity, each with a link that opens the
// Defaults tab on the Config's scope.
function NeedsDefault({ connector, missing }: { connector: Connector; missing: ConnectorUsage["missing"] }) {
  const title = connector.title || connector.name;
  if (!missing.length) return null;
  return <div className="connector-missing" role="group" aria-label={`Configs without a ${title} identity`}>
    <h4>Needs a default <span className="badge needs-connector">{missing.length} {missing.length === 1 ? "Config" : "Configs"} without a {title} identity</span></h4>
    <p className="description">No cell can be created from these Configs until {title} has an identity. Set a default for their scope, or pick one in the Config.</p>
    <ul className="state-list">{missing.map(item => <li key={`${configLink(item.config)}:${item.component}`}><div><a className="resource-name" href={configLink(item.config)}>{item.config.name}</a><p className="description">{[item.config.realm, item.config.space, item.config.stack].filter(Boolean).join(" / ")}{item.method && <> · {item.method} method</>}</p>{item.message && <p className="setup-error">{item.message}</p>}</div><a className="document-action" href={defaultsLink(connector.name, targetScope(item.config))} aria-label={`Set a ${title} default for the scope of ${item.config.name}`}>Set a default for its scope</a></li>)}</ul>
  </div>;
}

// DefaultsTab is #/identities/defaults (#1812): one scope, picked once for the page, and one row per
// connector × method that takes an identity — what resolves in that scope and the level it comes from.
// Change opens the editor of that row; the Configs of a connector that resolve to no identity are listed
// under it. GET /api/connectors/defaults returns every connector's rows, so it is read once per scope.
function DefaultsTab({ connectors, first, secrets, usage, revision, inventory, initialScope, onChanged }: { connectors: Connector[]; first: string | undefined; secrets: unknown[] | undefined; usage: ConnectorUsage[] | undefined; revision: number; inventory: InventoryResource; initialScope: Scope | undefined; onChanged: () => void }) {
  const [scope, setScope] = useScope(inventory, initialScope);
  const listed = connectors.filter(item => defaultTargets(item).length > 0);
  const ordered = [...listed.filter(item => item.name === first), ...listed.filter(item => item.name !== first)];
  const linked = listed.find(item => item.name === first);
  const targetKey = (connector: Connector, target: DefaultTarget) => `${connector.name}:${target.method}`;
  // A link naming a connector opens its first row's editor.
  const [open, setOpen] = useState(linked ? targetKey(linked, defaultTargets(linked)[0]) : "");
  const defaults = useResource<ConnectorDefault[]>(scope.realm ? `/connectors/defaults?${scopeQuery(scope)}` : null, revision);
  return <section className="panel connector-defaults" aria-label="Defaults">
    <div className="panel-heading"><h2>Defaults</h2><span className="badge">{ordered.reduce((sum, item) => sum + defaultTargets(item).length, 0)} methods</span></div>
    <div className="panel-body">
      <p className="description">A default fills a connector for every Config in the scope that picked no identity. The deepest level wins: Stack over Space over Realm. Changing one takes effect at once — no Config is re-rendered. A method that keeps its login in the harness state volume has no default: which login identity a team's roles use is set on <a href={routeHref("/identities/assignments")}>Assignments</a>.</p>
      <ScopeGroup title="Which cells?" description={<>Pick a Realm, or a Space or Stack in it, to see the identity its cells get when they pick none, and to change it.</>}><ScopePicker label="Default" inventory={inventory} levels={scopeLevels} value={scope} onChange={setScope} /></ScopeGroup>
      {!scope.realm ? <p className="description">Choose a Realm to see and set its defaults.</p> : <>
        {defaults.loading && !defaults.data && <p role="status">Loading defaults…</p>}
        {defaults.error && <ErrorNotice error={defaults.error} kind="Scope" />}
        {defaults.error && defaults.data && <p className="stale">Showing stale defaults — refresh failed.</p>}
        {ordered.map(connector => {
          const title = connector.title || connector.name;
          return <section key={connector.name} className="defaults-connector" aria-label={`${title} defaults`}>
            <h3>{title}</h3>
            <div className="table-scroll"><table aria-label={`${title} defaults`}><thead><tr><th scope="col">Method</th><th scope="col">Resolves to</th><th scope="col">From</th><th scope="col"><span className="sr-only">Actions</span></th></tr></thead><tbody>
              {defaultTargets(connector).map(target => {
                const row = defaultRow(defaults.data, { connector: connector.name, component: target.component, method: target.method });
                const name = target.method ? `${title} ${target.method}` : title;
                const key = targetKey(connector, target);
                return <Fragment key={key}>
                  <tr aria-label={name}>
                    <td>{target.method ? <code>{target.method}</code> : <span className="description">git identity</span>}</td>
                    <td>{row?.effective ? <><strong>{row.effective.name}</strong> <span className="description">{refScope(row.effective).join(" / ")}</span>{row.missing && <> <span className="badge needs-connector">Secret missing</span></>}</> : <span className="description">No default resolves in this scope</span>}</td>
                    <td>{row?.origin ? levelLabel(row.origin, scope) : <span className="description">—</span>}</td>
                    <td className="connector-row-actions"><button type="button" className="subtle-button" aria-expanded={open === key} aria-label={`Change ${name} default`} onClick={() => setOpen(open === key ? "" : key)}>{open === key ? "Close" : "Change"}</button></td>
                  </tr>
                  {open === key && <tr className="defaults-editor"><td colSpan={4}><DefaultTargetEditor key={`${key}:${scopeParts(scope).join("/")}`} connector={connector} target={target} scope={scope} row={row} identities={identitiesFor(secrets, connector.name)} onChanged={onChanged} /></td></tr>}
                </Fragment>;
              })}
            </tbody></table></div>
            <NeedsDefault connector={connector} missing={usageFor(usage, connector.name).missing} />
          </section>;
        })}
      </>}
    </div>
  </section>;
}

// IdentitiesNav is the Identities page's tabs (#1790, #1812): every identity, the Assignments of teams and
// roles to identities, and the scope Defaults.
function IdentitiesNav({ current }: { current: "identities" | "assignments" | "defaults" }) {
  return <nav className="daemon-tabs" aria-label="Identities sections">
    <a href={identitiesLink()} aria-current={current === "identities" ? "page" : undefined}>Identities</a>
    <a href={routeHref("/identities/assignments")} aria-current={current === "assignments" ? "page" : undefined}>Assignments</a>
    <a href={defaultsLink()} aria-current={current === "defaults" ? "page" : undefined}>Defaults</a>
  </nav>;
}

// IdentitiesPage is #/identities, filtered on a connector with ?connector=, its Assignments tab
// #/identities/assignments, its Defaults tab #/identities/defaults (#1812), the New identity wizard #/identities/new (#1812) — also opened by the historical
// #/identities/<name>/new-identity and …/new-login — the rotate form …/rotate-identity, and the page of one
// identity …/identity and …/login (#1805).
export function IdentitiesPage({ connector: filter, section, target, action, identity, identityType, revision, inventory, onChanged, onTitle }: { connector?: string; section?: string; target?: string[]; action?: string; identity?: string[]; identityType?: string; revision: number; inventory: InventoryResource; onChanged: () => void; onTitle?: (connector: { name: string; title: string }) => void }) {
  const catalog = useResource<Connector[]>("/connectors", revision);
  const usage = useResource<ConnectorUsage[]>("/connectors/status", revision);
  const secrets = useResource<unknown[]>("/catalog/secrets", revision);
  // Login identities (#1685). While a login session runs the list is re-read
  // every few seconds, so a row's status follows the login as it ends.
  const [tick, setTick] = useState(0);
  const logins = useResource<unknown[]>("/connectors/logins", revision + tick);
  const running = (logins.data ?? []).some(item => !!(item as { session?: unknown } | null)?.session);
  useEffect(() => {
    if (!running) return undefined;
    const timer = window.setInterval(() => setTick(value => value + 1), 3000);
    return () => window.clearInterval(timer);
  }, [running]);
  // The system defaults are the default realm's: kuke init always creates it.
  const hasDefaultRealm = (inventory.data?.rows[0] ?? []).some(row => row.scope[0] === defaultScopeName);
  const realmDefaults = useResource<unknown[]>(hasDefaultRealm ? `/connectors/defaults?realm=${encodeURIComponent(defaultScopeName)}` : null, revision);
  const connectors = listedConnectors(catalog.data ?? []);
  const connector = filter ? connectors.find(item => item.name === filter) : undefined;
  const scope: Scope | undefined = target?.length ? scopeFromParts(target) : undefined;
  // An identity form's heading shows the connector's title, which only the catalog knows (#1568).
  const connectorName = connector?.name, connectorTitle = connector?.title;
  useEffect(() => { if (connectorName) onTitle?.({ name: connectorName, title: connectorTitle || connectorName }); }, [connectorName, connectorTitle, onTitle]);
  const scopes = inventory.data?.rows.slice(0, 3);
  const configs = inventory.data?.configs;
  const rows = useMemo(() => markDefaults(identityRows({ connectors, secrets: secrets.data, logins: logins.data, configs, scopes }), realmDefaults.data), [connectors, secrets.data, logins.data, configs, scopes, realmDefaults.data]);
  const unknown = catalog.data && filter && !connector;
  if (section === "assignments") return <><IdentitiesNav current="assignments" /><AssignmentsTab revision={revision} onChanged={onChanged} /></>;
  if (section === "defaults") return <><IdentitiesNav current="defaults" />
    {catalog.error && <ErrorNotice error={catalog.error} kind="Connector" />}
    {usage.error && <p className="stale">Config usage could not be loaded: {usage.error.message}</p>}
    {catalog.data ? <DefaultsTab key={`${filter ?? ""}:${scopeParts(scope).join("/")}`} connectors={connectors} first={filter} secrets={secrets.data} usage={usage.data} revision={revision} inventory={inventory} initialScope={scope} onChanged={onChanged} /> : !catalog.error && <p role="status">Loading defaults…</p>}
  </>;
  if (action === pageSecret || action === pageLogin) {
    const row = findRow(rows, action, filter, identity);
    const loading = (catalog.loading && !catalog.data) || (secrets.loading && !secrets.data) || (logins.loading && !logins.data) || (inventory.loading && !inventory.data);
    const pinned = hasDefaultRealm ? pinnedFor(systemDefaults({ connectors, rows, realmDefaults: realmDefaults.data }), row) : [];
    return <IdentityDetailPage key={`${action}:${filter}:${JSON.stringify(identity ?? [])}`} connector={connector} row={row} pinned={pinned} loading={!!loading} wanted={identity} revision={revision} inventory={inventory} onChanged={onChanged} />;
  }
  // The New identity wizard (#1812), and the historical …/new-identity and …/new-login routes it replaces.
  if (section === "new" || action === "new-identity" || action === "new-login") {
    if (!catalog.data) return catalog.error ? <ErrorNotice error={catalog.error} kind="Connector" /> : <p role="status">Loading identities…</p>;
    return <NewIdentityWizard key={`${filter ?? ""}:${identityType ?? ""}:${action ?? ""}`} connectors={connectors} filter={filter} type={identityType} action={action} target={target} logins={logins.data} secrets={secrets.data} inventory={inventory} onChanged={onChanged} />;
  }
  if (action === "rotate-identity" && connector && defaultTargets(connector).length > 0) return <RotateIdentityPage key={connector.name} connector={connector} identity={identity} identities={identitiesFor(secrets.data, connector.name)} secrets={secrets.data} secretsLoading={secrets.loading && !secrets.data} onChanged={onChanged} />;
  const shown = connector ? [connector] : filter ? [] : connectors;
  const pinned = hasDefaultRealm ? systemDefaults({ connectors: shown, rows, realmDefaults: realmDefaults.data }) : [];
  const needing = shown.map(item => ({ connector: item, missing: usageFor(usage.data, item.name).missing })).filter(item => item.missing.length);
  const errors = [secrets.error && `Identities could not be listed: ${secrets.error.message}`, logins.error && `Login identities could not be listed: ${logins.error.message}`].filter(Boolean).join(" ");
  const title = connector ? connector.title || connector.name : "";
  return <>
    <IdentitiesNav current="identities" />
    {catalog.loading && !catalog.data && <p role="status">Loading identities…</p>}
    {catalog.error && <ErrorNotice error={catalog.error} kind="Connector" />}
    {catalog.error && catalog.data && <p className="stale">Stale connector catalog — refresh failed.</p>}
    {usage.error && <p className="stale">Config usage could not be loaded: {usage.error.message}</p>}
    <p className="description connectors-intro">An identity is a stored credential a cell uses: a Secret tagged with a connector, or a login identity — the Volume a harness keeps its login in. A Config picks one, or inherits a Realm, Space or Stack default (set on the <a href={defaultsLink()}>Defaults</a> tab). Only names, scopes, types, readable fields and whether a login is present are shown: values and logins are never returned to the browser. {sharedLoginNote} What each connector accepts is listed in the <a href={connectorCatalogLink()}>connector catalog</a>.</p>
    {unknown && <div className="error" role="alert"><strong>Unknown connector</strong><p>No connector named {filter} is defined. <a href={identitiesLink()}>Show every identity</a></p></div>}
    {connector && secrets.data && logins.data && !connectorSetUp(connector, secrets.data, logins.data) && <p className="connector-not-set-up" role="note">{notSetUpText(connector)}</p>}
    {catalog.data && !unknown && <IdentitiesTable label={connector ? `${title} identities` : "Identities"} rows={filterRows(rows, connector?.name)} pinned={pinned} connectors={connectors} error={errors} onChanged={onChanged}
      controls={<label className="schema-field"><span>Connector</span><select aria-label="Filter identities by connector" value={filter ?? ""} onChange={event => navigate(identitiesLink(event.target.value || undefined))}><option value="">All connectors</option>{connectors.map(item => <option key={item.name} value={item.name}>{item.title || item.name}</option>)}</select></label>} />}
    {!connector && needing.length > 0 && <section className="panel connector-missing" aria-label="Connectors without a default">
      <div className="panel-heading"><h2>Needs a default</h2><span className="badge needs-connector">{needing.length} {needing.length === 1 ? "connector" : "connectors"}</span></div>
      <div className="panel-body">
        <p className="description">Configs that require these connectors resolve to no identity, so no cell can be created from them. Set a default for their scope, or pick one in the Config.</p>
        <ul className="state-list">{needing.map(({ connector: item, missing }) => <li key={item.name}><div><a className="resource-name" href={identitiesLink(item.name)}>{item.title || item.name}</a> <span className="badge needs-connector">Needs a default</span><p className="description">{missing.length} {missing.length === 1 ? "Config" : "Configs"} without an identity</p></div><a className="document-action" href={defaultsLink(item.name, targetScope(missing[0].config))} aria-label={`Set a default for ${item.title || item.name}`}>Set a default</a></li>)}</ul>
      </div>
    </section>}
  </>;
}
