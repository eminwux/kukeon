import { useEffect, useRef, useState } from "react";
import { secretTypeOf, teamOf } from "./connectors.mjs";
import { ErrorNotice, useResource } from "./request";
import { catalogPageLink, catalogTitles, newCellLink, newConfigLink, resourceLink, sourcesLink, teamsLink, workspaceLink } from "./routes";
import { ScopePath, StateBadge } from "@kukeon/ui";
import type { InventoryResource, Row } from "./inventory";
import { cellsForBlueprint, cellsForConfig, configsForBlueprint, configsForStateVolume, volumeMounts, type ConfigDoc } from "./relationships.mjs";
import { DocumentRowLink, RowAction, RowActions } from "@kukeon/ui";
import { catalogAPI, catalogApplyAPI, catalogDeleteAPI, catalogDocumentAPI } from "./catalog-url.mjs";
import { StoredDocumentEdit } from "./document-editor";
import { useNotify, useShown } from "./notifications";
import { useModalDialog } from "@kukeon/ui";
import { AskMajordomo, catalogQuestion } from "./majordomo";
import { ConfigConnectors, LoginButton, LoginStateBadge, NeedsConnectorBadge, connectorCatalogLink, identitiesLink } from "./connector-ui";
import { SecretForm } from "./secret-form";
import { ConfigSources } from "./config-sources-ui";
import { ScheduleDetails, cellLinker } from "./schedule";
import { nextColumn, scheduleColumn, validTime, type Schedule, type ScheduleStatus } from "./schedule-format.mjs";
import { configDisplayName, isTemplate, ownDisplayName } from "./cells.mjs";
import { RenameControl, renameConfig } from "./display-name";
import { BulkActions, SelectAllBox, SelectRowBox, countNoun, useSelection, type BulkAction, type BulkRow } from "./bulk-ui";
import { apiFetch } from "@kukeon/api-client";
import { navigate, routeHref } from "./router";
import { DefaultHarnessToggle, HarnessOriginRows, HarnessUpdatePanel, OutOfDateBadge } from "./harness-blueprint";
import { deleteRefusal, editRefusal, harnessOrigin, shortCommit } from "./harnesses.mjs";
import type { Sources } from "./teams.mjs";

type Metadata = { name: string; realm?: string; space?: string; stack?: string; cell?: string; labels?: Record<string, string>; annotations?: Record<string, string> };
type CatalogDoc = { metadata: Metadata; spec?: Record<string, unknown>; [key: string]: unknown };
type Reference = { kind: string; name: string; realm: string; space?: string; stack?: string; cell?: string };
const coordinates = ["realm", "space", "stack", "cell"] as const;
function scopeOf(metadata: Metadata): string[] { return coordinates.map(key => metadata[key]).filter((value): value is string => !!value); }
export function catalogLink(kind: string, scope: string[], document = false): string { return routeHref(`/${kind}/` + scope.map(encodeURIComponent).join("/") + (document ? "?document=1" : "")); }
function referenceScope(ref: Reference): string[] { return [...scopeOf(ref), ref.name]; }
function references(doc: { [key: string]: unknown }): Reference[] {
  const result: Reference[] = [];
  const visit = (value: unknown, key: string) => {
    if (!value || typeof value !== "object") return;
    if (Array.isArray(value)) { value.forEach(item => visit(item, key)); return; }
    const object = value as Record<string, unknown>;
    const kind = key === "blueprint" ? "blueprints" : key === "secretRef" ? "secrets" : key === "volumeRef" ? "volumes" : undefined;
    if (kind && typeof object.name === "string" && typeof object.realm === "string") {
      const ref = { kind, name: object.name, realm: object.realm, space: typeof object.space === "string" ? object.space : undefined, stack: typeof object.stack === "string" ? object.stack : undefined, cell: typeof object.cell === "string" ? object.cell : undefined };
      if (!result.some(existing => JSON.stringify(existing) === JSON.stringify(ref))) result.push(ref);
    }
    Object.entries(object).forEach(([childKey, child]) => visit(child, childKey));
  };
  visit(doc.spec, "spec");
  return result;
}
function ReferenceRow({ reference, revision }: { reference: Reference; revision: number }) {
  const scope = referenceScope(reference);
  const templated = scope.some(value => value.includes("${"));
  const invalid = !reference.name || !reference.realm || (!!reference.stack && !reference.space) || (!!reference.cell && (!reference.stack || reference.kind !== "secrets"));
  const target = useResource<CatalogDoc>(templated || invalid ? null : catalogAPI(reference.kind, scope), revision);
  return <li><div><span className="badge">{catalogTitles[reference.kind]}</span> {templated || invalid ? reference.name : <a className="resource-name" href={catalogLink(reference.kind, scope)}>{reference.name}</a>}<p className="description">{scope.slice(0, -1).join(" / ")}</p></div><div>{invalid ? <span>Invalid reference scope</span> : templated ? <span>Template reference — resolved when materialized</span> : target.loading ? <span>Checking reference…</span> : target.error ? <div className="error" role="alert"><strong>{target.error.code === "not_found" ? "Missing reference" : "Reference retrieval failed"}</strong><p>{target.error.message}</p></div> : <span className="badge">Available</span>}</div></li>;
}
function scopedVolumeSources(doc: { [key: string]: unknown }): string[] {
  const found = new Set<string>();
  const visit = (value: unknown) => {
    if (!value || typeof value !== "object") return;
    if (Array.isArray(value)) { value.forEach(visit); return; }
    const object = value as Record<string, unknown>;
    if (object.kind === "volume" && typeof object.source === "string" && object.source) found.add(object.source);
    Object.values(object).forEach(visit);
  };
  visit(doc.spec);
  return [...found];
}

type RelatedCatalogDoc = CatalogDoc & ConfigDoc;
// configBlueprints lists every Config with its Blueprint reference. /catalog/configs is metadata-only, so a
// Blueprint's users are read from here (#1733).
const configBlueprints = "/catalog/config-blueprints";
function lineageReference(metadata: Metadata): Reference {
  return { kind: "configs", name: metadata.name, realm: metadata.realm ?? "", space: metadata.space, stack: metadata.stack };
}
function relationResourceLink(kind: string, scope: string[]): string { return catalogLink(kind, scope); }
function scopeLabel(scope: string[]): string { return scope.join(" / "); }
function cellScope(row: Row): string[] { return row.scope.length === 4 ? row.scope : [...row.scope.slice(0, 3), row.doc.metadata.name]; }
// InventoryNotices says how far a list derived from the shared Cell inventory can be trusted.
function InventoryNotices({ inventory }: { inventory: InventoryResource }) {
  return <>
    {inventory.loading && !inventory.data && <p role="status">Loading shared Cell inventory…</p>}
    {inventory.loading && inventory.data && <p role="status">Refreshing Cell inventory; displayed Cells come from the last completed retrieval.</p>}
    {inventory.error && <p className="stale">Cell inventory could not be refreshed: {inventory.error.message}</p>}
    {!!inventory.data?.failures.length && <p className="stale">Cell inventory is incomplete; this relationship list may be partial.</p>}
    {!inventory.data && !inventory.loading && !inventory.error && <p className="empty-state">Cell inventory has not been retrieved.</p>}
  </>;
}
function RelatedCellList({ rows, inventory, configLabel }: { rows: Array<Row & { config?: RelatedCatalogDoc }>; inventory: InventoryResource; configLabel?: boolean }) {
  return <>
    <InventoryNotices inventory={inventory} />
    {rows.length > 0 && <ul className="state-list related-cell-list">{rows.map(row => {
      const scope = cellScope(row);
      return <li key={JSON.stringify(scope)}><div><a className="resource-name" href={workspaceLink(scope)}>{row.doc.metadata.name}</a><p className="description">{scopeLabel(scope.slice(0, -1))}</p>{configLabel && row.config && <p className="description">Config: <a href={relationResourceLink("configs", [...scopeOf(row.config.metadata), row.config.metadata.name])}>{row.config.metadata.name}</a> · {scopeLabel(scopeOf(row.config.metadata))}</p>}</div><StateBadge state={row.doc.status?.state} /><a className="document-action" href={workspaceLink(scope)}>Open terminal</a></li>;
    })}</ul>}
    {inventory.data && !rows.length && !inventory.loading && !inventory.error && !inventory.data.failures.length && <p className="description">No related Cells found.</p>}
  </>;
}
// VolumeMountTable lists the cells that mount a Volume: one row per mount, so a cell mounting it in two
// containers shows twice.
function VolumeMountTable({ mounts, inventory }: { mounts: ReturnType<typeof volumeMounts<Row>>; inventory: InventoryResource }) {
  return <>
    <InventoryNotices inventory={inventory} />
    {mounts.length > 0 && <div className="table-scroll"><table className="stackable volume-mounts" aria-label="Cells mounting this Volume"><thead><tr><th>Cell</th><th>State</th><th>Container</th><th>Mount path</th><th>Access</th><th>Created with the cell</th></tr></thead><tbody>{mounts.map((use, i) => <tr key={i}>
      <td data-label="Cell"><a className="resource-name" href={resourceLink(use.row.scope)}>{use.row.doc.metadata.name}</a><p className="description">{scopeLabel(use.row.scope.slice(0, -1))}{use.by === "source" ? " · by name" : ""}</p></td>
      <td data-label="State"><StateBadge state={use.row.doc.status?.state} /></td>
      <td data-label="Container"><code>{use.container || "—"}</code></td>
      <td data-label="Mount path"><code>{use.target || "—"}</code></td>
      <td data-label="Access">{use.readOnly ? "Read-only" : "Read-write"}</td>
      <td data-label="Created with the cell">{use.ensure ? "Yes (ensure)" : "No"}</td>
    </tr>)}</tbody></table></div>}
    {inventory.data && !mounts.length && !inventory.loading && !inventory.error && !inventory.data.failures.length && <p className="description">No cell in the inventory mounts this Volume.</p>}
  </>;
}
function VolumeRelationships({ doc, revision, inventory }: { doc: CatalogDoc; revision: number; inventory: InventoryResource }) {
  const volumes = useResource<CatalogDoc[]>("/catalog/volumes", revision);
  const configs = useResource<RelatedCatalogDoc[]>("/catalog/configs", revision);
  const mounts = inventory.data && volumes.data ? volumeMounts(inventory.data.rows[3], volumes.data, doc) : [];
  const logins = configsForStateVolume(configs.data, doc);
  // A Volume tagged with a connector is a login identity (#1685).
  const spec = doc.spec as { connector?: unknown; method?: unknown } | undefined;
  const tag = { connector: typeof spec?.connector === "string" ? spec.connector : "", method: typeof spec?.method === "string" ? spec.method : "" };
  const login = (doc.status as { login?: { state?: string; since?: string } } | undefined)?.login;
  return <div className="relationship-grid">
    <section className="panel related-resources volume-mounted-by" aria-label="Mounted by"><div className="panel-heading"><h2>Mounted by</h2><span className="badge">{inventory.data && volumes.data ? `${mounts.length} mount${mounts.length === 1 ? "" : "s"}` : "Resolving…"}</span></div><div className="panel-body">
      <p className="description">Every cell in the inventory whose spec mounts this Volume, whatever its state. A mount by name resolves like kukeond does: the Volume of that name in the cell's Stack, else its Space, else its Realm.</p>
      {volumes.error && <ErrorNotice error={volumes.error} kind="Volume" />}
      <VolumeMountTable mounts={mounts} inventory={inventory} />
    </div></section>
    {tag.connector && <section className="panel related-resources volume-login-identity" aria-label="Login identity"><div className="panel-heading"><h2>Login identity</h2><span className="badge">{tag.connector}</span></div><div className="panel-body">
      <p className="description">This Volume is a login identity of the <a href={identitiesLink(tag.connector)}><code>{tag.connector}</code></a> connector{tag.method && <> (<code>{tag.method}</code> method)</>}: the harness keeps its login here. Only whether a login is present is shown — never the login itself.</p>
      <dl className="details-grid"><dt>Login</dt><dd><LoginStateBadge state={login?.state} />{login?.since && <span className="description"> since {new Date(login.since).toLocaleString()}</span>}</dd></dl>
      <div className="connector-actions"><LoginButton connector={tag.connector} title={tag.connector} volume={{ name: doc.metadata.name, realm: doc.metadata.realm ?? "", space: doc.metadata.space, stack: doc.metadata.stack }} state={login?.state} method={tag.method || undefined} /></div>
    </div></section>}
    <section className="panel related-resources" aria-label="Harness state for"><div className="panel-heading"><h2>Harness state for</h2></div><div className="panel-body">
      <p className="description">Configs whose harness keeps its state in this Volume: the login of a connector's login method, or the sessions and settings of a token method.</p>
      {configs.loading && !configs.data && <p role="status">Loading CellConfigs…</p>}{configs.error && <ErrorNotice error={configs.error} kind="CellConfig" />}
      {logins.length > 0 && <ul className="state-list">{logins.map(({ config, connectors }) => { const scope = [...scopeOf(config.metadata), config.metadata.name]; return <li key={JSON.stringify(scope)}><div><a className="resource-name" href={catalogLink("configs", scope)}>{config.metadata.name}</a><p className="description">{scopeLabel(scope.slice(0, -1))} · {connectors.join(", ")}</p></div></li>; })}</ul>}
      {configs.data && !logins.length && !configs.error && <p className="description">No Config keeps harness state in this Volume.</p>}
    </div></section>
  </div>;
}
function ConfigRelationships({ doc, revision, inventory }: { doc: CatalogDoc; revision: number; inventory: InventoryResource }) {
  const ref = doc.spec?.blueprint as Reference | undefined;
  const valid = !!ref && !!ref.name && !!ref.realm && !(ref.stack && !ref.space);
  const scope = ref ? referenceScope(ref) : [];
  const target = useResource<CatalogDoc>(valid ? catalogAPI("blueprints", scope) : null, revision);
  const cells = inventory.data ? cellsForConfig(inventory.data.rows[3], lineageReference(doc.metadata)) as Row[] : [];
  return <div className="relationship-grid">
    <section className="panel related-resources"><div className="panel-heading"><h2>Referenced Blueprint</h2></div><div className="panel-body">
      {!ref ? <div className="error" role="alert"><strong>Blueprint reference missing</strong><p>This CellConfig has no Blueprint reference.</p></div> : !valid ? <div className="error" role="alert"><strong>Blueprint reference is incomplete</strong><p>Reference: {scopeLabel(scope)}</p></div> : target.loading && !target.data ? <p role="status">Loading referenced Blueprint…</p> : target.error ? <><ErrorNotice error={target.error} kind="Blueprint" />{target.data && <p className="stale">Showing stale Blueprint details.</p>}</> : target.data ? <p><a className="resource-name" href={catalogLink("blueprints", scope)}>{target.data.metadata.name}</a><span className="description"> {scopeLabel(scope.slice(0, -1))}</span></p> : <p className="description">Blueprint details are unavailable.</p>}
    </div></section>
    <section className="panel related-resources"><div className="panel-heading"><h2>Cells using this Config</h2><span className="badge">Lineage</span></div><div className="panel-body"><p className="description">Resolved from each Cell’s scoped Config provenance.</p><RelatedCellList rows={cells} inventory={inventory} /></div></section>
  </div>;
}
function BlueprintRelationships({ doc, revision, inventory }: { doc: CatalogDoc; revision: number; inventory: InventoryResource }) {
  const configs = useResource<RelatedCatalogDoc[]>(configBlueprints, revision);
  const blueprint: Reference = { kind: "blueprints", name: doc.metadata.name, realm: doc.metadata.realm ?? "", space: doc.metadata.space, stack: doc.metadata.stack };
  const matches = configs.data ? configsForBlueprint(configs.data, blueprint) : [];
  const cellRows = inventory.data ? cellsForBlueprint(inventory.data.rows[3], matches) as Array<Row & { config: RelatedCatalogDoc }> : [];
  return <div className="relationship-grid">
    <section className="panel related-resources"><div className="panel-heading"><h2>Configs using this Blueprint</h2><span className="badge">Scoped references</span></div><div className="panel-body">
      {configs.loading && <p role="status">{configs.data ? "Refreshing CellConfigs…" : "Loading CellConfigs…"}</p>}{configs.error && <ErrorNotice error={configs.error} kind="CellConfig" />}{configs.error && configs.data && <p className="stale">Showing stale CellConfig results.</p>}
      {configs.data && matches.length > 0 && <ul className="state-list">{matches.map(config => { const scope = [...scopeOf(config.metadata), config.metadata.name]; return <li key={JSON.stringify(scope)}><div><a className="resource-name" href={catalogLink("configs", scope)}>{config.metadata.name}</a><p className="description">{scopeLabel(scope.slice(0, -1))}</p></div><a className="document-action" href={catalogLink("configs", scope)}>Open Config</a></li>; })}</ul>}
      {configs.data && !matches.length && !configs.error && <p className="description">No CellConfigs reference this Blueprint.</p>}
    </div></section>
    <section className="panel related-resources"><div className="panel-heading"><h2>Cells using this Blueprint through Configs</h2><span className="badge">Lineage</span></div><div className="panel-body"><p className="description">Cells are matched by their scoped Config provenance, not by generated names.</p>{configs.error && !configs.data ? <p className="error" role="alert">Cannot resolve indirect Cell relationships because the CellConfig inventory failed.</p> : <RelatedCellList rows={cellRows} inventory={inventory} configLabel />}</div></section>
  </div>;
}
export function RelatedResources({ doc, revision }: { doc: { [key: string]: unknown }; revision: number }) {
  const refs = references(doc);
  const sources = scopedVolumeSources(doc);
  if (!refs.length && !sources.length) return null;
  return <section className="panel related-resources" aria-label="Resource references"><div className="panel-heading"><h2>References</h2></div><div className="panel-body"><p className="description">Explicit references from this document. References describe usage, not ownership.</p><ul className="state-list">{refs.map(ref => <ReferenceRow key={JSON.stringify(ref)} reference={ref} revision={revision} />)}{sources.map(source => <li key={source}><div><span className="badge">Volume source</span> {source}<p className="description">Scope is resolved by the daemon at create/start; no ownership is inferred.</p></div></li>)}</ul></div></section>;
}
const singular: Record<string, string> = { blueprints: "Blueprint", configs: "Config", volumes: "Volume", secrets: "Secret" };
// The kinds with Edit document (#1855, #1856). A Secret has none: its value is never returned to the browser.
const documentKinds = new Set(["blueprints", "configs", "volumes"]);
// What Apply leaves as it is, by kind.
const applyKeeps: Record<string, string> = {
  blueprints: "Cells already created from it do not change.",
  configs: "Cells already created from it do not change.",
  volumes: "The data in it is kept; kukeond sets its directory's mode and owner again.",
};
// blueprintUsers names the Configs that reference a Blueprint: while any does, Delete is refused (#1733).
function blueprintUsers(configs: RelatedCatalogDoc[] | undefined, doc: CatalogDoc): string[] {
  if (kindOfDoc(doc) !== "blueprints" || !configs) return [];
  const blueprint: Reference = { kind: "blueprints", name: doc.metadata.name, realm: doc.metadata.realm ?? "", space: doc.metadata.space, stack: doc.metadata.stack };
  return configsForBlueprint(configs, blueprint).map(config => config.metadata.name);
}
function kindOfDoc(doc: CatalogDoc): string { return doc.kind === "CellBlueprint" ? "blueprints" : ""; }
// owningTeam names the team a Config's document is edited through, by its kukeon.io/team label; "" for none.
function owningTeam(kind: string, doc: CatalogDoc): string { return kind === "configs" ? teamOf(doc) : ""; }
const deleteConsequence: Record<string, string> = {
  configs: "Delete removes this CellConfig document from kukeond. Cells created from it are not deleted; they keep running and lose only their Config lineage.",
  blueprints: "Delete removes this CellBlueprint document from kukeond. Configs created from it are independent copies and are not deleted.",
  volumes: "Delete removes this Volume and its daemon-provisioned directory, including the data stored in it. kukeond refuses while a Ready or Degraded cell mounts the Volume.",
  secrets: "Delete removes this Secret's daemon-stored value. kukeond refuses while a cell references it through secretRef. The value is never shown here.",
};
// Dependents the catalog already loads elsewhere: Cells by Config lineage, and Configs (plus their Cells)
// by Blueprint reference. Nothing else is inferred.
function DeleteDependents({ kind, doc, revision, inventory }: { kind: string; doc: CatalogDoc; revision: number; inventory: InventoryResource }) {
  const configs = useResource<RelatedCatalogDoc[]>(kind === "blueprints" ? configBlueprints : null, revision);
  const volumes = useResource<CatalogDoc[]>(kind === "volumes" ? "/catalog/volumes" : null, revision);
  if (kind === "volumes") {
    const mounts = inventory.data && volumes.data ? volumeMounts(inventory.data.rows[3], volumes.data, doc) : [];
    return <section className="catalog-delete-dependents" aria-label="Known related resources"><h3>Cells mounting this Volume</h3>
      <p className="description">kukeond refuses the delete while a Ready or Degraded cell mounts the Volume. Stopped cells keep their mount in the spec and fail to start once it is gone.</p>
      {volumes.error && <ErrorNotice error={volumes.error} kind="Volume" />}
      <VolumeMountTable mounts={mounts} inventory={inventory} />
    </section>;
  }
  if (kind === "configs") {
    const cells = inventory.data ? cellsForConfig(inventory.data.rows[3], lineageReference(doc.metadata)) as Row[] : [];
    return <section className="catalog-delete-dependents" aria-label="Known related resources"><h3>Cells created from this Config</h3><RelatedCellList rows={cells} inventory={inventory} /></section>;
  }
  if (kind !== "blueprints") return null;
  const blueprint: Reference = { kind: "blueprints", name: doc.metadata.name, realm: doc.metadata.realm ?? "", space: doc.metadata.space, stack: doc.metadata.stack };
  const matches = configs.data ? configsForBlueprint(configs.data, blueprint) : [];
  const cellRows = inventory.data ? cellsForBlueprint(inventory.data.rows[3], matches) as Array<Row & { config: RelatedCatalogDoc }> : [];
  return <section className="catalog-delete-dependents" aria-label="Known related resources">
    <h3>Configs created from this Blueprint</h3>
    {configs.loading && <p role="status">Loading CellConfigs…</p>}
    {configs.error && <ErrorNotice error={configs.error} kind="CellConfig" />}
    {configs.data && matches.length > 0 && <ul className="state-list">{matches.map(config => { const scope = [...scopeOf(config.metadata), config.metadata.name]; return <li key={JSON.stringify(scope)}><div><a className="resource-name" href={catalogLink("configs", scope)}>{config.metadata.name}</a><p className="description">{scopeLabel(scope.slice(0, -1))}</p></div></li>; })}</ul>}
    {configs.data && !matches.length && !configs.error && <p className="description">No CellConfigs reference this Blueprint.</p>}
    {matches.length > 0 && <><h3>Cells created through those Configs</h3><RelatedCellList rows={cellRows} inventory={inventory} configLabel /></>}
  </section>;
}
export function CatalogDeleteConfirmation({ kind, doc, revision, inventory, onCancel, onConfirm }: { kind: string; doc: CatalogDoc; revision: number; inventory: InventoryResource; onCancel: () => void; onConfirm: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [acknowledged, setAcknowledged] = useState(false);
  const scope = [...scopeOf(doc.metadata), doc.metadata.name];
  useModalDialog(dialog);
  return <dialog className="cell-action-dialog catalog-delete-dialog" ref={dialog} aria-labelledby="catalog-delete-title" aria-describedby="catalog-delete-description" onCancel={event => { event.preventDefault(); onCancel(); }} onClick={event => { if (event.target === event.currentTarget) onCancel(); }}>
    <form onSubmit={event => { event.preventDefault(); if (acknowledged) onConfirm(); }}>
      <h2 id="catalog-delete-title">Delete {singular[kind].toLowerCase()}</h2>
      <p id="catalog-delete-description">{deleteConsequence[kind]}</p>
      <dl className="cell-action-target"><dt>Kind</dt><dd>{singular[kind]}</dd><dt>Exact target</dt><dd><code>{scope.join(" / ")}</code></dd></dl>
      <DeleteDependents kind={kind} doc={doc} revision={revision} inventory={inventory} />
      <label className="cell-action-acknowledgment">
        <input type="checkbox" checked={acknowledged} onChange={event => setAcknowledged(event.target.checked)} />
        I understand this permanently deletes the {singular[kind].toLowerCase()} {kind === "volumes" ? "and its data" : "document"}.
      </label>
      <div className="cell-action-dialog-buttons">
        <button type="button" onClick={onCancel}>Cancel</button>
        <button className="danger-action" type="submit" disabled={!acknowledged}>Confirm Delete</button>
      </div>
    </form>
  </dialog>;
}
// Asks kukeond whether the document still exists: true, false, or null when the read itself failed.
async function readCatalogPresence(kind: string, scope: string[]): Promise<boolean | null> {
  try {
    const response = await apiFetch(catalogAPI(kind, scope), { headers: { Accept: "application/json" } });
    if (response.ok) return true;
    const body = await response.json().catch(() => ({}));
    return body.error?.code === "not_found" ? false : null;
  } catch { return null; }
}
// deleteCatalogDocument deletes one document. Only a fresh read decides whether it is gone: a refusal or a lost
// response may still have deleted it. Otherwise message says why, and refused whether the request itself failed.
async function deleteCatalogDocument(kind: string, scope: string[]): Promise<{ ok: boolean; message: string; refused: boolean }> {
  let message: string | null = null;
  try {
    const response = await apiFetch(catalogDeleteAPI(kind, scope), { method: "POST", headers: { Accept: "application/json", "Content-Type": "application/json" }, body: "{}" });
    if (!response.ok) {
      const body = await response.json().catch(() => ({}));
      message = body.error?.message ?? `HTTP ${response.status}`;
    }
  } catch (error) { message = error instanceof Error ? error.message : "Request failed"; }
  const present = await readCatalogPresence(kind, scope);
  if (present === false) return { ok: true, message: "", refused: false };
  return { ok: false, refused: message !== null, message: message ?? (present === null ? "Deleted, but the follow-up read failed; refresh to confirm." : "kukeond reported success, but the resource is still listed.") };
}
export type CatalogCount = { kind: string; count: number };
function CatalogList({ kind, revision, inventory, onChanged, onCount }: { kind: string; revision: number; inventory: InventoryResource; onChanged: () => void; onCount: (count?: CatalogCount) => void }) {
  const list = useResource<CatalogDoc[]>(`/catalog/${kind}`, revision);
  // A harness Blueprint's origin and the Configs that keep a Blueprint from being deleted (#1733).
  const configs = useResource<RelatedCatalogDoc[]>(kind === "blueprints" ? configBlueprints : null, revision);
  const sources = useResource<Sources>(kind === "blueprints" ? "/sources" : null, revision);
  const refusalOf = (doc: CatalogDoc) => deleteRefusal(blueprintUsers(configs.data, doc));
  // A mount count is shown only from a complete inventory: a partial one would undercount.
  const mountedBy = (doc: CatalogDoc) => kind !== "volumes" || !inventory.data || inventory.data.failures.length || !list.data ? "—" : String(volumeMounts(inventory.data.rows[3], list.data, doc).length);
  const { notify } = useNotify();
  const [confirming, setConfirming] = useState<CatalogDoc | null>(null);
  const [pending, setPending] = useState<Set<string>>(() => new Set());
  const [removed, setRemoved] = useState<Set<string>>(() => new Set());
  // The failed deletes still shown, one per target: several can run at once (#1745).
  const [failures, setFailures] = useState<{ target: string; message: string }[]>([]);
  // runDelete deletes one document and resolves to its outcome. quiet leaves the toast and the failure
  // notice to a batch, which reports every row once.
  async function runDelete(scope: string[], quiet = false): Promise<{ ok: boolean; message: string }> {
    const key = JSON.stringify(scope);
    const target = scope.join(" / ");
    if (pending.has(key)) return { ok: false, message: "A delete of it is still running." };
    setPending(old => new Set(old).add(key));
    setFailures(old => old.filter(item => item.target !== target));
    if (!quiet) notify({ key: `catalog-delete:${kind}:${key}`, tone: "pending", title: target, message: `Deleting ${singular[kind].toLowerCase()}…` });
    const outcome = await deleteCatalogDocument(kind, scope);
    if (outcome.ok) {
      setRemoved(old => new Set(old).add(key));
      if (!quiet) notify({ key: `catalog-delete:${kind}:${key}`, tone: "success", title: target, message: `${singular[kind]} deleted.` });
    } else if (!quiet) {
      setFailures(old => [...old.filter(item => item.target !== target), { target, message: outcome.message }]);
      notify({ key: `catalog-delete:${kind}:${key}`, tone: outcome.refused ? "error" : "warning", title: target, message: outcome.message });
    }
    setPending(old => { const next = new Set(old); next.delete(key); return next; });
    onChanged();
    return outcome;
  }
  const [query, setQuery] = useState("");
  const [realm, setRealm] = useState("");
  const [page, setPage] = useState(0);
  const rows = (list.data ?? []).filter(doc => !removed.has(JSON.stringify([...scopeOf(doc.metadata), doc.metadata.name]))).filter(doc => (!realm || doc.metadata.realm === realm) && [...scopeOf(doc.metadata), doc.metadata.name].join(" / ").toLowerCase().includes(query.toLowerCase())).sort((a, b) => [...scopeOf(a.metadata), a.metadata.name].join("/").localeCompare([...scopeOf(b.metadata), b.metadata.name].join("/")));
  const currentPage = Math.min(page, Math.max(0, Math.ceil(rows.length / 25) - 1));
  // Row selection and bulk delete (#1745). A row deleted here leaves the list, so it leaves the selection.
  const keyOf = (doc: CatalogDoc) => JSON.stringify([...scopeOf(doc.metadata), doc.metadata.name]);
  const listed = (list.data ?? []).filter(doc => !removed.has(keyOf(doc)));
  const count = list.data && listed.length;
  useEffect(() => { onCount(count === undefined ? undefined : { kind, count }); }, [kind, count, onCount]);
  const selection = useSelection(listed.map(keyOf), !!list.data);
  const selectedRows: BulkRow[] = listed.filter(doc => selection.has(keyOf(doc))).map(doc => { const scope = [...scopeOf(doc.metadata), doc.metadata.name]; return { key: keyOf(doc), scope, label: scope.join(" / ") }; });
  const noun = countNoun(singular[kind].toLowerCase());
  const bulkDelete: BulkAction<BulkRow>[] = [{ name: "delete", verb: "Delete", danger: true, consequence: deleteConsequence[kind],
    reasonOf: row => pending.has(row.key) ? "a delete of it is still running" : refusalOf(listed.find(doc => keyOf(doc) === row.key) ?? { metadata: { name: "" } }),
    acknowledgment: `I understand this permanently deletes every ${singular[kind].toLowerCase()} listed${kind === "volumes" ? " and its data" : ""}.` }];
  return <>
    {list.error && <ErrorNotice error={list.error} kind={catalogTitles[kind].replace(/s$/, "")} />}
    {list.error && list.data && <p className="stale">Stale {kind} list — refresh failed.</p>}
    {kind === "secrets" && <p className="description">Metadata only. Secret values are never returned by this browser.</p>}
    {failures.map(failure => <div key={failure.target} className="error" role="alert"><strong>Delete failed: {failure.target}</strong><p>{failure.message}</p></div>)}
    <section className="panel" aria-label={`${catalogTitles[kind]} list`} aria-busy={list.loading}>
      <div className="list-controls"><label className="search-field">Search<input type="search" value={query} placeholder={`Search ${kind}…`} onChange={e => { setQuery(e.target.value); setPage(0); }} /></label><label>Realm<select aria-label="Filter by realm" value={realm} onChange={e => { setRealm(e.target.value); setPage(0); }}><option value="">All realms</option>{[...new Set(list.data?.map(doc => doc.metadata.realm))].sort().map(name => <option key={name}>{name}</option>)}</select></label><span className="result-count">{rows.length} results</span></div>
      {list.loading && <p className="scope-filter" role="status">Loading {kind}…</p>}
      <BulkActions rows={selectedRows} actions={bulkDelete} noun={noun} selection={selection} run={row => runDelete(row.scope, true)} />
      <div className="table-scroll"><table className="stackable bulk-table"><thead><tr><th className="bulk-column"><SelectAllBox selection={selection} matching={rows.map(keyOf)} label={`Select all ${noun(rows.length)} matching`} /></th><th>Name</th><th>Scope</th>{kind === "volumes" ? <><th>Reclaim policy</th><th>Mounted by</th></> : kind === "configs" ? <><th>Schedule</th><th>Next fire</th></> : kind === "blueprints" ? <><th>Type</th><th>Source</th><th>Path</th><th>Commit</th><th>Kuke version</th></> : <th>Type</th>}<th><span className="sr-only">Actions</span></th></tr></thead><tbody>{rows.slice(currentPage * 25, (currentPage + 1) * 25).map(doc => { const scope = [...scopeOf(doc.metadata), doc.metadata.name]; return <tr key={JSON.stringify(scope)}><td className="bulk-column" data-label="Select"><SelectRowBox selection={selection} rowKey={keyOf(doc)} label={`Select ${singular[kind].toLowerCase()} ${scope.join(" / ")}`} /></td><td data-label="Name"><a className="resource-name" href={catalogLink(kind, scope)}>{doc.metadata.name}</a>{kind === "configs" && isTemplate(doc) && <> <TemplateBadge /></>}{kind === "configs" && <> <NeedsConnectorBadge config={doc} /></>}</td><td className="scope-cell" data-label="Scope"><ScopePath parts={scope.slice(0, -1)} /></td>{kind === "volumes" ? <><td data-label="Reclaim policy">{doc.spec?.reclaimPolicy as string || "Delete"}</td><td data-label="Mounted by" title="Cells in the inventory that mount this Volume">{mountedBy(doc)}</td></> : kind === "configs" ? <><td className="mono-id" data-label="Schedule">{scheduleColumn(doc) || "—"}</td><td className="mono-id" data-label="Next fire">{nextColumn(doc) === "suspended" ? "suspended" : nextColumn(doc) ? <time dateTime={nextColumn(doc)} title={validTime(nextColumn(doc)) ? new Date(nextColumn(doc)).toLocaleString() : undefined}>{nextColumn(doc)}</time> : "—"}</td></> : kind === "blueprints" ? <BlueprintOriginCells doc={doc} running={sources.data?.kukeVersion} /> : <td data-label="Type">{doc.kind as string || catalogTitles[kind]}</td>}<td className="row-actions"><RowActions><DocumentRowLink href={catalogLink(kind, scope, true)} label={scope.join(" / ")} />{kind === "configs" && <RowAction icon="create" href={newCellLink(scope)} label={`New cell from config ${scope.join(" / ")}`} title="New cell from this config" />}{kind === "blueprints" && <RowAction icon="create" href={newConfigLink(scope)} label={`New config from blueprint ${scope.join(" / ")}`} title="New config from this blueprint" />}{kind === "secrets" && !secretConnector(doc) && <RowAction icon="edit" href={catalogPageLink(kind, scope, { edit: true })} label={`Replace value of secret ${scope.join(" / ")}`} title="Replace value…" />}{documentKinds.has(kind) && !owningTeam(kind, doc) && (kind === "blueprints" && harnessOrigin(doc) ? <RowAction icon="edit" label={`Edit document of ${singular[kind].toLowerCase()} ${scope.join(" / ")}`} title={editRefusal} disabled /> : <RowAction icon="edit" href={catalogPageLink(kind, scope, { edit: true })} label={`Edit document of ${singular[kind].toLowerCase()} ${scope.join(" / ")}`} title="Edit document" />)}<RowAction icon="delete" danger label={`Delete ${singular[kind].toLowerCase()} ${scope.join(" / ")}`} title={refusalOf(doc) || "Delete…"} disabled={pending.has(JSON.stringify(scope)) || !!refusalOf(doc)} busy={pending.has(JSON.stringify(scope))} onClick={() => setConfirming(doc)} /></RowActions></td></tr>; })}</tbody></table></div>
      {!list.loading && !rows.length && <div className="empty-state"><h3>{list.error ? "Resources could not be loaded" : list.data?.length ? "No matching resources" : `No ${kind} found`}</h3></div>}
      <div className="pagination"><span>{rows.length ? `${currentPage * 25 + 1}–${Math.min((currentPage + 1) * 25, rows.length)} of ${rows.length}` : "0 results"}</span><button disabled={!currentPage} onClick={() => setPage(currentPage - 1)}>Previous</button><button disabled={(currentPage + 1) * 25 >= rows.length} onClick={() => setPage(currentPage + 1)}>Next</button></div>
    </section>
    {confirming && <CatalogDeleteConfirmation kind={kind} doc={confirming} revision={revision} inventory={inventory} onCancel={() => setConfirming(null)} onConfirm={() => { const scope = [...scopeOf(confirming.metadata), confirming.metadata.name]; setConfirming(null); void runDelete(scope); }} />}
  </>;
}
// secretConnector names the connector a Secret is an identity of: such a Secret
// is rotated on the connector's page, never replaced from the catalog.
// BlueprintOriginCells are a Blueprint row's Type and origin: a harness Blueprint's Source, path,
// commit and the kuke version that rendered it; a hand-written one has none.
function BlueprintOriginCells({ doc, running }: { doc: CatalogDoc; running?: string }) {
  const origin = harnessOrigin(doc);
  if (!origin) return <><td data-label="Type">{doc.kind as string || "CellBlueprint"}</td><td data-label="Source" className="description">hand-written</td><td data-label="Path">—</td><td data-label="Commit">—</td><td data-label="Kuke version">—</td></>;
  return <><td data-label="Type">Harness</td><td data-label="Source"><a href={sourcesLink(origin.source)}>{origin.source}</a></td><td className="mono-id" data-label="Path">{origin.path}</td><td className="mono-id" data-label="Commit" title={origin.commit}>{shortCommit(origin.commit) || "—"}</td><td data-label="Kuke version">{origin.kukeVersion || "—"} <OutOfDateBadge origin={origin} running={running} /></td></>;
}
function secretConnector(doc: CatalogDoc): string { return typeof doc.spec?.connector === "string" ? doc.spec.connector : ""; }
// SecretValue is a Secret page's write side: the Replace value form for an untagged
// Secret, which the page's header opens, and a link to its connector for an identity.
function SecretValue({ doc, scope, edit, onChanged }: { doc: CatalogDoc; scope: string[]; edit: boolean; onChanged: () => void }) {
  const connector = secretConnector(doc);
  const plain = catalogPageLink("secrets", scope);
  if (connector) return <section className="panel secret-value" aria-label="Secret value"><div className="panel-heading"><h2>Value</h2></div><div className="panel-body"><p className="description">This Secret is an identity of connector <a className="resource-name" href={identitiesLink(connector)}><code>{connector}</code></a>. Rotate it on the Identities page, which checks it against the connector; it is not replaced here.</p></div></section>;
  return <section className="panel secret-value" aria-label="Secret value"><div className="panel-heading"><h2>Value</h2></div><div className="panel-body">
    {edit ? <SecretForm scope={scope.slice(0, -1)} existing={doc as { metadata: Metadata; spec?: { type?: string } }} onSaved={(_, shown) => { onChanged(); if (shown) navigate(plain); }} onCancel={() => { navigate(plain); }} />
      : <p className="description">The value is write-only and never shown. Replace value stores new material under the same name, scope and type.</p>}
  </div></section>;
}
// ConfigSchedule is a scheduled Config's Schedule panel: what spec.schedule defines and what kukeond's
// scheduler reports. The schedule is part of the Config document.
function ConfigSchedule({ doc, inventory }: { doc: CatalogDoc; inventory: InventoryResource }) {
  const schedule = doc.spec?.schedule as Schedule;
  const status = (doc as { status?: { schedule?: ScheduleStatus } }).status?.schedule;
  return <section className="panel config-schedule" aria-label="Schedule"><div className="panel-heading"><h2>Schedule</h2><span className="badge">From spec.schedule</span></div><div className="panel-body">
    <p className="description">Each fire creates and starts the cell <code>{doc.metadata.name}-&lt;unix time&gt;</code>, which deletes itself when it ends; only this status remains after a run. The schedule is part of the Config document.</p>
    {!status && <p className="description" role="status">kukeond's scheduler has not visited this Config yet; it fills the status within a minute of the apply.</p>}
    <ScheduleDetails schedule={schedule} status={status} cellLink={cellLinker(inventory.data, doc)} />
  </div></section>;
}
// ConfigComponentsAndEnv shows what a Config decides for its cells beyond the Blueprint's form (#1911): the optional
// components it enables — connectors and its security posture among them — and the spec.env entries set on the
// attachable container.
function ConfigComponentsAndEnv({ doc }: { doc: CatalogDoc }) {
  const spec = (doc.spec ?? {}) as { components?: unknown; env?: unknown };
  const components = Array.isArray(spec.components) ? spec.components.filter((item): item is string => typeof item === "string") : [];
  const env = Array.isArray(spec.env) ? spec.env.filter((item): item is string => typeof item === "string") : [];
  return <>
    <dt>Components</dt><dd>{components.length ? components.map(name => <span className="badge" key={name}>{name}</span>) : "None enabled"}</dd>
    <dt>Environment</dt><dd>{env.length ? <ul className="config-env">{env.map(entry => <li key={entry}><code>{entry}</code></li>)}</ul> : "None"}</dd>
  </>;
}
// The catalog kinds majordomo can be asked about, and what each is called in a question.
const askKinds: Record<string, string> = { configs: "CellConfig", blueprints: "CellBlueprint", volumes: "volume" };
function catalogState(kind: string, doc: CatalogDoc): string {
  const spec = (doc.spec ?? {}) as { blueprint?: { name?: string }; schedule?: { cron?: string; suspend?: boolean }; reclaimPolicy?: string };
  const status = (doc as { status?: { schedule?: { lastError?: string } } }).status;
  if (kind === "configs") return [`stored, blueprint ${spec.blueprint?.name ?? "not set"}`, spec.schedule ? `schedule ${spec.schedule.cron}${spec.schedule.suspend ? " (suspended)" : ""}` : "", status?.schedule?.lastError ? `last schedule error: ${status.schedule.lastError}` : ""].filter(Boolean).join(", ");
  if (kind === "volumes") return `stored${spec.reclaimPolicy ? `, reclaim policy ${spec.reclaimPolicy}` : ""}`;
  return "stored";
}
// A template Config (#1692) is the default team's hidden agent template: New agent copies it, and it is
// never listed as an agent itself.
function TemplateBadge() {
  return <span className="badge template-badge" title="Agent template: New agent copies it; it is not listed as an agent">Template</span>;
}

// The Config's display name (#1692): the name its agent is listed with, and its Rename action.
function ConfigDisplayName({ doc, inventory, onChanged }: { doc: CatalogDoc; inventory: InventoryResource; onChanged: () => void }) {
  const own = ownDisplayName(doc);
  const shown = configDisplayName(doc).name;
  const ref = { name: doc.metadata.name, realm: doc.metadata.realm ?? "", space: doc.metadata.space, stack: doc.metadata.stack };
  return <><dt>Display name</dt><dd className="display-name-row"><span>{own || <span className="description">None — listed as {shown || doc.metadata.name}</span>}</span>{!isTemplate(doc) && <RenameControl subject={`agent ${scopeOf(doc.metadata).concat(doc.metadata.name).join(" / ")}`} current={own} onSave={async value => { inventory.setConfigAnnotations(ref, await renameConfig(ref, value)); onChanged(); }} />}</dd></>;
}

function CatalogDetails({ kind, scope, document, edit = false, revision, inventory, onChanged }: { kind: string; scope: string[]; document: boolean; edit?: boolean; revision: number; inventory: InventoryResource; onChanged: () => void }) {
  const detail = useResource<CatalogDoc>(catalogAPI(kind, scope), revision);
  const doc = detail.data;
  const { notify } = useNotify();
  const [confirming, setConfirming] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [deleteFailure, setDeleteFailure] = useState("");
  // A delete that ends after the person left this page does not navigate.
  const shown = useShown();
  const team = doc ? owningTeam(kind, doc) : "";
  // A harness Blueprint is written by Update, not Edit document; any Blueprint keeps Delete only while no
  // Config uses it (#1733).
  const origin = doc && kind === "blueprints" ? harnessOrigin(doc) : null;
  const configs = useResource<RelatedCatalogDoc[]>(kind === "blueprints" ? configBlueprints : null, revision);
  const sources = useResource<Sources>(origin ? "/sources" : null, revision);
  const refusal = doc ? deleteRefusal(blueprintUsers(configs.data, doc)) : "";
  const editable = !!doc && documentKinds.has(kind) && !team && !origin;
  const editing = editable && edit && !document;
  // Replace value is a Secret's Edit.
  const replaceable = !!doc && kind === "secrets" && !secretConnector(doc) && !(edit && !document);
  async function runDelete() {
    const toast = { key: `catalog-delete:${kind}:${JSON.stringify(scope)}`, title: scope.join(" / ") };
    setConfirming(false); setDeleting(true); setDeleteFailure("");
    notify({ ...toast, tone: "pending", message: `Deleting ${singular[kind].toLowerCase()}…` });
    const outcome = await deleteCatalogDocument(kind, scope);
    setDeleting(false);
    if (outcome.ok) {
      notify({ ...toast, tone: "success", message: `${singular[kind]} deleted.` });
      if (shown.current) navigate(routeHref(`/${kind}`));
    } else {
      setDeleteFailure(outcome.message);
      notify({ ...toast, tone: outcome.refused ? "error" : "warning", message: outcome.message });
    }
    onChanged();
  }
  return <>
    {/* The page's actions share one header row, in the guideline's order: Back, Edit, the kind's own, Delete. */}
    <div className="detail-actions"><a href={routeHref(`/${kind}`)}>← Back to {kind}</a><div>{editable && !editing && <a className="document-action" href={catalogPageLink(kind, scope, { edit: true })}>Edit document</a>}{origin && <button type="button" className="document-action" disabled title={editRefusal}>Edit document</button>}{replaceable && <a className="document-action" href={catalogPageLink(kind, scope, { edit: true })}>Replace value</a>}{doc && askKinds[kind] && <AskMajordomo question={catalogQuestion(askKinds[kind], scope, catalogState(kind, doc))} subject={`${askKinds[kind]} ${scope.join(" / ")}`} />}<a className="document-action" href={catalogLink(kind, scope, !document)}>{document ? "Show overview" : "View document"}</a>
      {doc && kind === "configs" && !document && <a className="new-cell-action" href={newCellLink(scope)}>Create Cell from this Config <span aria-hidden="true">→</span></a>}
      {doc && kind === "blueprints" && !document && <a className="new-cell-action" href={newConfigLink(scope)}>Create Config from this Blueprint <span aria-hidden="true">→</span></a>}
      {doc && <button type="button" className="danger-action" disabled={deleting || !!refusal} title={refusal || undefined} onClick={() => setConfirming(true)}>{deleting ? "Deleting…" : "Delete"}</button>}</div></div>
    {refusal && <p className="description" role="note">Delete is unavailable. {refusal}</p>}
    {origin && <p className="description" role="note">Edit document is unavailable. {editRefusal}</p>}
    {deleteFailure && <div className="error" role="alert"><strong>Delete failed: {scope.join(" / ")}</strong><p>{deleteFailure}</p></div>}
    {detail.loading && <p role="status">Loading {kind} document…</p>}
    {detail.error && <ErrorNotice error={detail.error} kind={catalogTitles[kind].replace(/s$/, "")} />}
    {detail.error && doc && <p className="stale">Stale {kind} document — refresh failed.</p>}
    {kind === "secrets" && <p className="description">Secret values are redacted: they are never shown. The document cannot be edited, because a Secret's value is never returned to the browser.</p>}
    {editing && <StoredDocumentEdit kind={singular[kind]} scope={scope} documentAPI={catalogDocumentAPI(kind, scope)} applyAPI={catalogApplyAPI(kind, scope)} page={catalogPageLink(kind, scope)} description={`Its name and scope cannot be changed. ${applyKeeps[kind]}`} revision={revision} onChanged={onChanged} />}
    {doc && !editing && <section className="panel"><div className="panel-heading"><h2>{document ? "API document" : "Resource overview"}</h2></div>{document ? <pre tabIndex={0} aria-label={`Complete ${kind} JSON`}>{JSON.stringify(doc, null, 2)}</pre> : <div className="panel-body"><dl className="details-grid"><dt>Name</dt><dd>{doc.metadata.name}{kind === "configs" && isTemplate(doc) && <> <TemplateBadge /></>}</dd>{kind === "configs" && <ConfigDisplayName doc={doc} inventory={inventory} onChanged={onChanged} />}<dt>Scope</dt><dd>{scopeOf(doc.metadata).join(" / ")}</dd><dt>Kind</dt><dd>{doc.kind as string}</dd>{origin && <HarnessOriginRows origin={origin} running={sources.data?.kukeVersion} />}{kind === "secrets" && <><dt>Type</dt><dd>{secretTypeOf(doc)}</dd>{secretConnector(doc) && <><dt>Identity of connector</dt><dd><a className="resource-name" href={connectorCatalogLink(secretConnector(doc))}><code>{secretConnector(doc)}</code></a></dd></>}</>}{kind !== "volumes" && <><dt>Labels</dt><dd>{Object.entries(doc.metadata.labels ?? {}).map(([key, value]) => <span className="badge label-badge" key={key}>{key}: {value}</span>)}{!Object.keys(doc.metadata.labels ?? {}).length && "No labels"}</dd></>}{team && <><dt>Team</dt><dd>Owned by team <a className="resource-name" href={teamsLink(team)}>{team}</a>. <span className="description">The team's next apply replaces this Config, so its document is not edited here.</span> <a className="document-action" href={teamsLink(team, "edit")}>Edit team</a></dd></>}{kind === "configs" && <ConfigComponentsAndEnv doc={doc} />}{kind === "configs" && !doc.spec?.schedule && <><dt>Schedule</dt><dd>None</dd></>}{kind === "volumes" && <><dt>Reclaim policy</dt><dd>{doc.spec?.reclaimPolicy as string || "Default (Delete)"}</dd></>}</dl><p className="description">Use View document for every API-exposed field.</p></div>}</section>}
    {doc && kind === "secrets" && !document && <SecretValue doc={doc} scope={scope} edit={edit} onChanged={onChanged} />}
    {doc && kind === "configs" && !document && !editing && !!doc.spec?.schedule && <ConfigSchedule doc={doc} inventory={inventory} />}
    {doc && kind === "configs" && !document && !editing && <ConfigConnectors doc={doc} scope={scope} revision={revision} onChanged={onChanged} />}
    {doc && kind === "configs" && !document && !editing && <ConfigSources doc={doc} scope={scope} revision={revision} onChanged={onChanged} />}
    {doc && !document && !editing && <RelatedResources doc={doc} revision={revision} />}
    {doc && kind === "configs" && !document && !editing && <ConfigRelationships doc={doc} revision={revision} inventory={inventory} />}
    {doc && origin && !document && <HarnessUpdatePanel name={doc.metadata.name} onChanged={onChanged} />}
    {doc && origin && !document && <DefaultHarnessToggle name={doc.metadata.name} sources={sources.data} revision={revision} onChanged={onChanged} />}
    {doc && kind === "blueprints" && !document && !editing && <BlueprintRelationships doc={doc} revision={revision} inventory={inventory} />}
    {doc && kind === "volumes" && !document && !editing && <VolumeRelationships doc={doc} revision={revision} inventory={inventory} />}
    {doc && confirming && <CatalogDeleteConfirmation kind={kind} doc={doc} revision={revision} inventory={inventory} onCancel={() => setConfirming(false)} onConfirm={() => void runDelete()} />}
  </>;
}
export function CatalogPage(props: { kind: string; scope: string[]; document: boolean; edit?: boolean; revision: number; inventory: InventoryResource; onChanged: () => void; onCount: (count?: CatalogCount) => void }) {
  return props.scope.length ? <CatalogDetails key={props.kind + JSON.stringify(props.scope)} {...props} /> : <CatalogList key={props.kind} kind={props.kind} revision={props.revision} inventory={props.inventory} onChanged={props.onChanged} onCount={props.onCount} />;
}
