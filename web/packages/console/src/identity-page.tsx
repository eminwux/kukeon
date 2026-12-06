import { useState } from "react";
import { DataTable, FactList, Menu, Notice, ScopePath, Tag, buttonClass } from "@kukeon/ui";
import { HeadingActions } from "./page-heading";
import { ListPagination, pageRows, shownPage } from "./list-parts";
import { useFailureReport, useNotify } from "./notifications";
import type { InventoryResource } from "./inventory";
import { CatalogDeleteConfirmation } from "./catalog";
import { catalogDeleteAPI } from "./catalog-url.mjs";
import { IdentityModeBadge, LoginButton, defaultsLink, identitiesLink, rotateIdentityLink, sendJSON, toFailure, volumeLink } from "./connector-ui";
import { defaultTargets, deliveryText, hostAccessWarning, loginStateText, refLabel, refScope, scopeFromParts } from "./connectors.mjs";
import type { Connector } from "./connectors.mjs";
import { hereLink, navigate, routeHref } from "./router";
import { catalogPageLink, configPageLink } from "./routes";
import { identityNeedsAction, identityTone, identityUnused, kindLogin, secretReady, usedByCount } from "./identities.mjs";
import type { DefaultUse, IdentityRow, IdentityUser, SystemDefault } from "./identities.mjs";

// The identity page (#1805, #1812, #1918): one identity of the Identities list — a Secret tagged with a
// connector or a login identity — built from the row the list computes, with no request of its own. Only
// names, scopes, types, readable fields and whether a login is present are shown, as on the list.
//
// It answers the two questions the page is opened for (#1918): is this identity working — the card, led by
// its state in the state's tone — and what depends on it — Used by. The page title names the identity and
// the header row holds its actions, so neither repeats inside the panels.

function userScope(user: IdentityUser): string[] { return [user.realm, user.space, user.stack].filter((value): value is string => !!value); }

// deliveries words how the identity reaches a cell: the login method's delivery, or one line per method
// of the connector that takes a Secret.
function deliveries(connector: Connector | undefined, row: IdentityRow): { method: string; text: string }[] {
  const methods = connector?.methods ?? [];
  if (row.kind === kindLogin) {
    const method = methods.find(item => item.name === row.method);
    return [{ method: row.method, text: deliveryText(method ?? { delivery: "stateVolume" }) }];
  }
  return defaultTargets(connector).map(target => ({ method: target.method, text: deliveryText({ delivery: target.delivery, ...methods.find(method => method.name === target.method) }) }));
}

// IdentityState is the card's state zone: the state word with its dot, the Host or Standalone label of a
// login identity, at most one of Login running and Not created yet, the login date or checked account, and
// one line saying what the state means.
function IdentityState({ row }: { row: IdentityRow }) {
  const login = row.kind === kindLogin;
  const ready = row.secret?.state === secretReady;
  const word = login ? loginStateText(row.status) : row.secret ? ready ? "Ready" : "Incomplete" : "Unknown";
  const qualifier = login ? row.session ? "Login running" : !row.exists ? "Not created yet" : "" : "";
  const detail = login ? row.since ? `since ${new Date(row.since).toLocaleString()}` : "" : ready && row.secret?.account ? `Checked against @${row.secret.account}` : "";
  const missing = row.secret?.missing ?? [];
  const meaning = login
    ? !row.exists ? <>Log in, or the first cell start of a Config using it, creates the Volume <code>{row.ref.name}</code>.</>
      : row.host ? `This host's own ${row.title} login folder, shared with you and every cell that uses it. Its login is read only when this console runs on the daemon's host.`
      : null
    : !row.secret ? null
      : ready ? "Stored and complete. The value is never read back, so this does not check that it still works."
      : `Missing ${missing.join(", ")}. Set ${missing.length > 1 ? "them" : "it"} with Rotate.`;
  return <div className="identity-card-state">
    <p className="identity-state-line"><strong className="identity-state-word"><span className="state-dot" aria-hidden="true" />{word}</strong>{login && <IdentityModeBadge identity={row} />}{qualifier && <span className="badge identity-qualifier">{qualifier}</span>}</p>
    {detail && <p>{detail}</p>}
    {meaning && <p>{meaning}</p>}
  </div>;
}

// IdentityCard is the identity itself: its state, then its facts — the label above the value — and the
// readable fields of a Secret.
function IdentityCard({ connector, row, label }: { connector: Connector | undefined; row: IdentityRow; label: string }) {
  const login = row.kind === kindLogin;
  const fields = Object.entries(row.fields);
  const tone = identityTone(row);
  return <section className={`panel identity-card${tone ? ` tone-${tone}` : ""}`} aria-label={label}>
    <IdentityState row={row} />
    <div className="panel-body">
      {row.host && <div className="host-access-warning"><Notice tone="warning"><p>{hostAccessWarning}</p></Notice></div>}
      <div aria-label="Identity details" role="group"><FactList className="identity-facts" facts={[
        { term: login ? "Method" : "Secret type", value: <code>{login ? row.method || "—" : row.type}</code> },
        { term: "Scope", value: <span className="scope-cell">{row.scope.join(" / ")}</span> },
        { term: "Delivered as", value: deliveries(connector, row).map(item => <div key={item.method || "-"}>{!login && item.method && <><code>{item.method}</code>: </>}{item.text}</div>) },
        { term: "Stored in", value: row.host ? <>Host folder <code>{row.hostPath}</code> (Volume <a className="identity-link" href={volumeLink(row.ref)}><code>{row.ref.name}</code></a>)</>
          : login ? row.exists ? <a className="identity-link" href={volumeLink(row.ref)}>Volume <code>{row.ref.name}</code></a> : <span className="identity-muted">Not created yet</span>
          : <a className="identity-link" href={catalogPageLink("secrets", [...refScope(row.ref), row.ref.name])}>Secret <code>{row.ref.name}</code></a> },
      ]} /></div>
      {fields.length > 0 && <>
        <h3>Fields</h3>
        <div aria-label="Fields" role="group"><FactList className="identity-facts" facts={fields.map(([name, value]) => ({ term: name, value: <code>{value}</code> }))} /></div>
      </>}
      <p className="identity-privacy">{login ? "Only whether a login is present is shown, never the login itself." : "Only the readable fields are shown, never the value."}</p>
    </div>
  </section>;
}

// defaultNote is what a scope default adds to its level and scope: the slot it fills, or that it is the
// git identity.
function defaultNote(item: DefaultUse) {
  return item.slot ? <span className="description"> · slot <code>{item.slot}</code></span> : item.git ? <span className="description"> · git identity</span> : null;
}

// UsedBy is what depends on an identity: the System default and each Realm, Space or Stack default naming
// it, then the Configs using it, linked, in pages of 25. An identity nothing uses says so in one line.
function UsedBy({ connector, row, pinned }: { connector: Connector | undefined; row: IdentityRow; pinned: SystemDefault[] }) {
  const [page, setPage] = useState(0);
  const { configs, teams } = usedByCount(row);
  const current = shownPage(page, row.usedBy.length);
  const unused = identityUnused(row, pinned);
  const settable = row.kind !== kindLogin && defaultTargets(connector).length > 0;
  return <section className="panel identity-used" aria-label="Used by">
    <div className="panel-heading">
      <h2>Used by{!unused && <span className="count">{configs} {configs === 1 ? "Config" : "Configs"} · {teams.length} {teams.length === 1 ? "team" : "teams"}</span>}</h2>
      <div className="identity-used-links">
        {settable && <a className={buttonClass({ size: "sm" })} href={defaultsLink(row.connector, scopeFromParts(row.scope))}>Set as a default</a>}
        <a className={buttonClass({ size: "sm" })} href={routeHref("/identities/assignments")}>Assignments</a>
      </div>
    </div>
    {unused ? <div className="panel-body"><p className="identity-unused-line">No Config and no default uses this identity. It can be deleted.</p></div> : <>
      {(pinned.length > 0 || row.defaults.length > 0) && <div className="identity-defaults">
        <span className="identity-defaults-label">Default for</span>
        <ul aria-label="Defaults naming this identity">
          {pinned.map(item => <li key={item.key}><Tag className="system-default-badge">System default</Tag> {item.title}{item.method && <> <code>{item.method}</code></>}</li>)}
          {row.defaults.map(item => <li key={`${item.level}:${item.scope.join("/")}:${item.slot}`}>{item.level ? item.level[0].toUpperCase() + item.level.slice(1) : "Scope"} <span className="scope-cell">{item.scope.join(" / ")}</span>{defaultNote(item)}</li>)}
        </ul>
      </div>}
      {configs ? <>
        <DataTable label="Configs using this identity" rows={pageRows(row.usedBy, current)} rowKey={user => [...userScope(user), user.name].join("/")} columns={[
          { key: "config", header: "Config", cell: user => <a className="resource-name" href={configPageLink(userScope(user), user.name)}>{user.name}</a> },
          { key: "role", header: "Role", cell: user => user.role ? <code>{user.role}</code> : <span className="description">—</span> },
          { key: "scope", header: "Scope", className: "scope-cell", cell: user => <ScopePath parts={userScope(user)} /> },
        ]} />
        <ListPagination page={current} count={row.usedBy.length} label="Configs using this identity, pages" onPage={setPage} />
      </> : <div className="panel-body"><p className="identity-unused-line">No Config uses this identity.</p></div>}
    </>}
  </section>;
}

export function IdentityDetailPage({ connector, row, pinned, loading, wanted, revision, inventory, onChanged }: {
  connector: Connector | undefined;
  row: IdentityRow | undefined;
  pinned: SystemDefault[];
  loading: boolean;
  wanted: string[] | undefined;
  revision: number;
  inventory: InventoryResource;
  onChanged: () => void;
}) {
  const [confirming, setConfirming] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const { notify } = useNotify();
  const { shown, report } = useFailureReport();
  const back = identitiesLink();
  if (!row) {
    if (loading) return <p role="status">Loading identity…</p>;
    const name = wanted?.at(-1);
    return <>
      <HeadingActions back={<a className="page-back" href={back}>← Back to Identities</a>} />
      <Notice tone="danger" title="Identity not found"><p>No {connector?.title || connector?.name || ""} identity {name ? <code>{name}</code> : ""} is stored{wanted && wanted.length > 1 ? <> in {wanted.slice(0, -1).join(" / ")}</> : ""}. <a className="text-link" href={back}>Back to Identities</a></p></Notice>
    </>;
  }
  const login = row.kind === kindLogin;
  const noun = `${row.title} ${login ? "login identity" : "identity"}`;
  const label = `${noun} ${refLabel(row.ref)}`;
  // The first action is the primary one when the identity needs it (#1918), otherwise a plain button.
  const first = identityNeedsAction(row) ? "primary" : "secondary";
  async function remove() {
    if (!row || pending) return;
    setPending(true); setError("");
    try {
      await sendJSON(catalogDeleteAPI(login ? "volumes" : "secrets", [...refScope(row.ref), row.ref.name]), "{}");
      notify({ key: `identity-delete:${row.key}`, tone: "success", message: row.host ? `${noun} ${row.name} deleted; the folder ${row.hostPath} and its login stay on this host.` : `${noun} ${row.name} deleted.` });
      onChanged();
      if (shown.current) navigate(back);
    } catch (caught) { report(toFailure(caught), { key: `identity-delete:${row.key}`, title: `Delete failed: ${label}` }, failure => setError(failure.message)); onChanged(); }
    finally { setPending(false); }
  }
  // Header actions keep the guideline's order (docs/web-ui-design.md § Read): Back, the kind-specific action,
  // Delete last.
  return <>
    <HeadingActions back={<a className="page-back" href={back}>← Back to Identities</a>}>
      {login ? <LoginButton connector={row.connector} title={row.title} volume={row.ref} state={row.status} running={!!row.session} method={row.method || undefined} variant={first} size="md" returnTo={hereLink()} onStarted={onChanged} />
        : <a className={buttonClass({ variant: first })} href={rotateIdentityLink(row.connector, row.ref)} aria-label={`Rotate ${label}`}>Rotate</a>}
      {row.exists && <Menu label="More actions" icon="more" items={[{ label: pending ? "Deleting…" : row.host ? "Delete kukeon's record…" : "Delete…", danger: true, disabled: pending,
        title: row.host ? "Removes kukeon's record of the folder only: the folder and its login stay on this host." : undefined, onSelect: () => setConfirming(true) }]} />}
    </HeadingActions>
    {error && <Notice tone="danger" title={`Delete failed: ${label}`}><p>{error}</p></Notice>}
    <div className="identity-page-body"><div className="identity-layout">
      <IdentityCard connector={connector} row={row} label={label} />
      <UsedBy connector={connector} row={row} pinned={pinned} />
    </div></div>
    {confirming && <CatalogDeleteConfirmation kind={login ? "volumes" : "secrets"} doc={{ metadata: { name: row.ref.name, realm: row.ref.realm, ...(row.ref.space ? { space: row.ref.space } : {}), ...(row.ref.stack ? { stack: row.ref.stack } : {}) } }} revision={revision} inventory={inventory} onCancel={() => setConfirming(false)} onConfirm={() => { setConfirming(false); void remove(); }} />}
  </>;
}
