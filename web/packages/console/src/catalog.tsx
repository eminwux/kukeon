import { useState } from "react";
import { secretTypeOf, teamOf } from "./connectors.mjs";
import { ErrorNotice, useResource } from "./request";
import { catalogPageLink, catalogTitles, newCellLink, newConfigLink, resourceLink, sourcesLink, teamsLink, workspaceLink } from "./routes";
import { Button, Checkbox, ConfirmDialog, DataTable, FactList, Input, Menu, Notice, ScopePath, Section, Select, StateBadge, Tag, Well, buttonClass, type Column, type Fact } from "@kukeon/ui";
import type { InventoryResource, Row } from "./inventory";
import { cellsForBlueprint, cellsForConfig, configsForBlueprint, configsForStateVolume, volumeMounts, type ConfigDoc } from "./relationships.mjs";
import { DocumentRowLink, RowAction, RowActions } from "@kukeon/ui";
import { catalogAPI, catalogApplyAPI, catalogDeleteAPI, catalogDocumentAPI } from "./catalog-url.mjs";
import { StoredDocumentEdit } from "./document-editor";
import { useNotify, useShown } from "./notifications";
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
import { DefaultHarnessToggle, HarnessUpdatePanel, OutOfDateBadge, harnessOriginFacts } from "./harness-blueprint";
import { deleteRefusal, editRefusal, harnessOrigin, shortCommit } from "./harnesses.mjs";
import type { Sources } from "./teams.mjs";
import { CreateLink, ListPagination, ListState, ResultCount, StaleNotice, collectionState, pageRows, shownPage } from "./list-parts";
import { headingAction } from "./heading-action.mjs";
import { HeadingActions } from "./page-heading";
import { DateTime } from "./date-time";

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
  return <li><div><Tag>{catalogTitles[reference.kind]}</Tag> {templated || invalid ? reference.name : <a className="resource-name" href={catalogLink(reference.kind, scope)}>{reference.name}</a>}<p className="description">{scope.slice(0, -1).join(" / ")}</p></div><div>{invalid ? <span>Invalid reference scope</span> : templated ? <span>Template reference — resolved when materialized</span> : target.loading ? <span>Checking reference…</span> : target.error ? <p className="reference-error" role="alert"><strong>{target.error.code === "not_found" ? "Missing reference" : "Reference retrieval failed"}</strong>: {target.error.message}</p> : <Tag>Available</Tag>}</div></li>;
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
    {!inventory.data && !inventory.loading && !inventory.error && <p className="description">Cell inventory has not been retrieved.</p>}
  </>;
}
function RelatedCellList({ rows, inventory, configLabel }: { rows: Array<Row & { config?: RelatedCatalogDoc }>; inventory: InventoryResource; configLabel?: boolean }) {
  return <>
    <InventoryNotices inventory={inventory} />
    {rows.length > 0 && <ul className="state-list related-cell-list">{rows.map(row => {
      const scope = cellScope(row);
      return <li key={JSON.stringify(scope)}><div><a className="resource-name" href={workspaceLink(scope)}>{row.doc.metadata.name}</a><p className="description">{scopeLabel(scope.slice(0, -1))}</p>{configLabel && row.config && <p className="description">Config: <a href={relationResourceLink("configs", [...scopeOf(row.config.metadata), row.config.metadata.name])}>{row.config.metadata.name}</a> · {scopeLabel(scopeOf(row.config.metadata))}</p>}</div><StateBadge state={row.doc.status?.state} /><a className={buttonClass({ size: "sm" })} href={workspaceLink(scope)}>Open terminal</a></li>;
    })}</ul>}
    {inventory.data && !rows.length && !inventory.loading && !inventory.error && !inventory.data.failures.length && <p className="description">No related Cells found.</p>}
  </>;
}
// VolumeMountTable lists the cells that mount a Volume: one row per mount, so a cell mounting it in two
// containers shows twice.
function VolumeMountTable({ mounts, inventory }: { mounts: ReturnType<typeof volumeMounts<Row>>; inventory: InventoryResource }) {
  return <>
    <InventoryNotices inventory={inventory} />
    {mounts.length > 0 && <DataTable label="Cells mounting this Volume" className="volume-mounts" rows={mounts} rowKey={use => `${JSON.stringify(use.row.scope)}:${use.container}:${use.target}`} columns={[
      { key: "cell", header: "Cell", cell: use => <><a className="resource-name" href={resourceLink(use.row.scope)}>{use.row.doc.metadata.name}</a><p className="description">{scopeLabel(use.row.scope.slice(0, -1))}{use.by === "source" ? " · by name" : ""}</p></> },
      { key: "state", header: "State", cell: use => <StateBadge state={use.row.doc.status?.state} /> },
      { key: "container", header: "Container", kind: "mono", cell: use => use.container || "—" },
      { key: "target", header: "Mount path", kind: "mono", cell: use => use.target || "—" },
      { key: "access", header: "Access", cell: use => use.readOnly ? "Read-only" : "Read-write" },
      { key: "ensure", header: "Created with the cell", cell: use => use.ensure ? "Yes (ensure)" : "No" },
    ]} />}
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
    <Section title="Mounted by" className="related-resources volume-mounted-by" actions={<span className="count tabular-nums">{inventory.data && volumes.data ? `${mounts.length} mount${mounts.length === 1 ? "" : "s"}` : "Resolving…"}</span>}>
      <p className="description">Every cell in the inventory whose spec mounts this Volume, whatever its state. A mount by name resolves like kukeond does: the Volume of that name in the cell's Stack, else its Space, else its Realm.</p>
      {volumes.error && <ErrorNotice error={volumes.error} kind="Volume" />}
      <VolumeMountTable mounts={mounts} inventory={inventory} />
    </Section>
    {tag.connector && <Section title="Login identity" className="related-resources volume-login-identity" actions={<Tag>{tag.connector}</Tag>}>
      <p className="description">This Volume is a login identity of the <a href={identitiesLink(tag.connector)}><code>{tag.connector}</code></a> connector{tag.method && <> (<code>{tag.method}</code> method)</>}: the harness keeps its login here. Only whether a login is present is shown — never the login itself.</p>
      <FactList facts={[{ term: "Login", value: <><LoginStateBadge state={login?.state} />{login?.since && <span className="description"> since <DateTime value={login.since} /></span>}</> }]} />
      <div className="connector-actions"><LoginButton connector={tag.connector} title={tag.connector} volume={{ name: doc.metadata.name, realm: doc.metadata.realm ?? "", space: doc.metadata.space, stack: doc.metadata.stack }} state={login?.state} method={tag.method || undefined} /></div>
    </Section>}
    <Section title="Harness state for" className="related-resources">
      <p className="description">Configs whose harness keeps its state in this Volume: the login of a connector's login method, or the sessions and settings of a token method.</p>
      {configs.loading && !configs.data && <p role="status">Loading CellConfigs…</p>}{configs.error && <ErrorNotice error={configs.error} kind="CellConfig" />}
      {logins.length > 0 && <ul className="state-list">{logins.map(({ config, connectors }) => { const scope = [...scopeOf(config.metadata), config.metadata.name]; return <li key={JSON.stringify(scope)}><div><a className="resource-name" href={catalogLink("configs", scope)}>{config.metadata.name}</a><p className="description">{scopeLabel(scope.slice(0, -1))} · {connectors.join(", ")}</p></div></li>; })}</ul>}
      {configs.data && !logins.length && !configs.error && <p className="description">No Config keeps harness state in this Volume.</p>}
    </Section>
  </div>;
}
function ConfigRelationships({ doc, revision, inventory }: { doc: CatalogDoc; revision: number; inventory: InventoryResource }) {
  const ref = doc.spec?.blueprint as Reference | undefined;
  const valid = !!ref && !!ref.name && !!ref.realm && !(ref.stack && !ref.space);
  const scope = ref ? referenceScope(ref) : [];
  const target = useResource<CatalogDoc>(valid ? catalogAPI("blueprints", scope) : null, revision);
  const cells = inventory.data ? cellsForConfig(inventory.data.rows[3], lineageReference(doc.metadata)) as Row[] : [];
  return <div className="relationship-grid">
    <Section title="Referenced Blueprint" className="related-resources">
      {!ref ? <Notice tone="danger" title="Blueprint reference missing"><p>This CellConfig has no Blueprint reference.</p></Notice> : !valid ? <Notice tone="danger" title="Blueprint reference is incomplete"><p>Reference: {scopeLabel(scope)}</p></Notice> : target.loading && !target.data ? <p role="status">Loading referenced Blueprint…</p> : target.error ? <><ErrorNotice error={target.error} kind="Blueprint" />{target.data && <p className="stale">Showing stale Blueprint details.</p>}</> : target.data ? <p><a className="resource-name" href={catalogLink("blueprints", scope)}>{target.data.metadata.name}</a><span className="description"> {scopeLabel(scope.slice(0, -1))}</span></p> : <p className="description">Blueprint details are unavailable.</p>}
    </Section>
    <Section title="Cells using this Config" className="related-resources" actions={<span className="source-note">Lineage</span>}><p className="description">Resolved from each Cell’s scoped Config provenance.</p><RelatedCellList rows={cells} inventory={inventory} /></Section>
  </div>;
}
function BlueprintRelationships({ doc, revision, inventory }: { doc: CatalogDoc; revision: number; inventory: InventoryResource }) {
  const configs = useResource<RelatedCatalogDoc[]>(configBlueprints, revision);
  const blueprint: Reference = { kind: "blueprints", name: doc.metadata.name, realm: doc.metadata.realm ?? "", space: doc.metadata.space, stack: doc.metadata.stack };
  const matches = configs.data ? configsForBlueprint(configs.data, blueprint) : [];
  const cellRows = inventory.data ? cellsForBlueprint(inventory.data.rows[3], matches) as Array<Row & { config: RelatedCatalogDoc }> : [];
  return <div className="relationship-grid">
    <Section title="Configs using this Blueprint" className="related-resources" actions={<span className="source-note">Scoped references</span>}>
      {configs.loading && <p role="status">{configs.data ? "Refreshing CellConfigs…" : "Loading CellConfigs…"}</p>}{configs.error && <ErrorNotice error={configs.error} kind="CellConfig" />}{configs.error && configs.data && <p className="stale">Showing stale CellConfig results.</p>}
      {configs.data && matches.length > 0 && <ul className="state-list">{matches.map(config => { const scope = [...scopeOf(config.metadata), config.metadata.name]; return <li key={JSON.stringify(scope)}><div><a className="resource-name" href={catalogLink("configs", scope)}>{config.metadata.name}</a><p className="description">{scopeLabel(scope.slice(0, -1))}</p></div><a className={buttonClass({ size: "sm" })} href={catalogLink("configs", scope)}>Open Config</a></li>; })}</ul>}
      {configs.data && !matches.length && !configs.error && <p className="description">No CellConfigs reference this Blueprint.</p>}
    </Section>
    <Section title="Cells using this Blueprint through Configs" className="related-resources" actions={<span className="source-note">Lineage</span>}><p className="description">Cells are matched by their scoped Config provenance, not by generated names.</p>{configs.error && !configs.data ? <Notice tone="danger"><p>Cannot resolve indirect Cell relationships because the CellConfig inventory failed.</p></Notice> : <RelatedCellList rows={cellRows} inventory={inventory} configLabel />}</Section>
  </div>;
}
export function RelatedResources({ doc, revision }: { doc: { [key: string]: unknown }; revision: number }) {
  const refs = references(doc);
  const sources = scopedVolumeSources(doc);
  if (!refs.length && !sources.length) return null;
  return <Section title="References" label="Resource references" className="related-resources"><p className="description">Explicit references from this document. References describe usage, not ownership.</p><ul className="state-list">{refs.map(ref => <ReferenceRow key={JSON.stringify(ref)} reference={ref} revision={revision} />)}{sources.map(source => <li key={source}><div><Tag>Volume source</Tag> {source}<p className="description">Scope is resolved by the daemon at create/start; no ownership is inferred.</p></div></li>)}</ul></Section>;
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
// The delete confirmation of a catalog document (#1952): its facts, what uses it, and Delete <kind> as the one
// filled, red button.
export function CatalogDeleteConfirmation({ kind, doc, revision, inventory, onCancel, onConfirm }: { kind: string; doc: CatalogDoc; revision: number; inventory: InventoryResource; onCancel: () => void; onConfirm: () => void }) {
  const [acknowledged, setAcknowledged] = useState(false);
  const scope = [...scopeOf(doc.metadata), doc.metadata.name];
  const label = singular[kind].toLowerCase();
  return <ConfirmDialog title={`Delete ${label}`} className="catalog-delete-dialog" description={deleteConsequence[kind]}
    facts={[{ term: "Kind", value: singular[kind] }, { term: "Exact target", value: <code>{scope.join(" / ")}</code> }]}
    confirm={`Delete ${label}`} enabled={acknowledged} onCancel={onCancel} onConfirm={onConfirm}>
    <DeleteDependents kind={kind} doc={doc} revision={revision} inventory={inventory} />
    <Checkbox checked={acknowledged} onChange={event => setAcknowledged(event.target.checked)} label={`I understand this permanently deletes the ${label} ${kind === "volumes" ? "and its data" : "document"}.`} />
  </ConfirmDialog>;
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
// What each catalog kind is: its empty list says so (#1952).
const catalogAbout: Record<string, string> = {
  blueprints: "A Blueprint is the template Configs are made from: its containers and the form a Config fills in.",
  configs: "A Config is a Blueprint filled in: the cells created from it share its settings.",
  volumes: "A volume is a directory kukeond provisions and keeps; cells mount it to keep data across restarts.",
  secrets: "A Secret is a credential kukeond stores and hands to the cells that reference it. Its value is never shown.",
};
function CatalogList({ kind, revision, inventory, onChanged }: { kind: string; revision: number; inventory: InventoryResource; onChanged: () => void }) {
  // Try again reads the list once more.
  const [reads, setReads] = useState(0);
  const list = useResource<CatalogDoc[]>(`/catalog/${kind}`, revision + reads);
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
  const currentPage = shownPage(page, rows.length);
  // Row selection and bulk delete (#1745). A row deleted here leaves the list, so it leaves the selection.
  const keyOf = (doc: CatalogDoc) => JSON.stringify([...scopeOf(doc.metadata), doc.metadata.name]);
  const listed = (list.data ?? []).filter(doc => !removed.has(keyOf(doc)));
  const selection = useSelection(listed.map(keyOf), !!list.data);
  const selectedRows: BulkRow[] = listed.filter(doc => selection.has(keyOf(doc))).map(doc => { const scope = [...scopeOf(doc.metadata), doc.metadata.name]; return { key: keyOf(doc), scope, label: scope.join(" / ") }; });
  const noun = countNoun(singular[kind].toLowerCase());
  const bulkDelete: BulkAction<BulkRow>[] = [{ name: "delete", verb: "Delete", danger: true, consequence: deleteConsequence[kind],
    reasonOf: row => pending.has(row.key) ? "a delete of it is still running" : refusalOf(listed.find(doc => keyOf(doc) === row.key) ?? { metadata: { name: "" } }),
    acknowledgment: `I understand this permanently deletes every ${singular[kind].toLowerCase()} listed${kind === "volumes" ? " and its data" : ""}.` }];
  const shownState = collectionState({ loaded: !!list.data, error: list.error, total: listed.length, matching: rows.length });
  const clear = () => { setQuery(""); setRealm(""); setPage(0); };
  const create = headingAction({ view: kind, scope: [] });
  const label = singular[kind].toLowerCase();
  const columns: Column<CatalogDoc>[] = [
    { key: "select", header: <SelectAllBox selection={selection} matching={rows.map(keyOf)} label={`Select all ${noun(rows.length)} matching`} />, label: "", className: "bulk-column",
      cell: doc => <SelectRowBox selection={selection} rowKey={keyOf(doc)} label={`Select ${label} ${[...scopeOf(doc.metadata), doc.metadata.name].join(" / ")}`} /> },
    { key: "name", header: "Name", cell: doc => <><a className="resource-name" href={catalogLink(kind, [...scopeOf(doc.metadata), doc.metadata.name])}>{doc.metadata.name}</a>{kind === "configs" && isTemplate(doc) && <> <TemplateBadge /></>}{kind === "configs" && <> <NeedsConnectorBadge config={doc} /></>}</> },
    { key: "scope", header: "Scope", className: "scope-cell", cell: doc => <ScopePath parts={scopeOf(doc.metadata)} /> },
    ...kind === "volumes" ? [
      { key: "reclaim", header: "Reclaim policy", cell: (doc: CatalogDoc) => doc.spec?.reclaimPolicy as string || "Delete" },
      { key: "mounted", header: "Mounted by", kind: "numeric" as const, cell: (doc: CatalogDoc) => <span title="Cells in the inventory that mount this Volume">{mountedBy(doc)}</span> },
    ] : kind === "configs" ? [
      { key: "schedule", header: "Schedule", kind: "mono" as const, cell: (doc: CatalogDoc) => scheduleColumn(doc) || "—" },
      { key: "next", header: "Next fire", cell: (doc: CatalogDoc) => nextColumn(doc) === "suspended" ? "suspended" : validTime(nextColumn(doc)) ? <DateTime value={nextColumn(doc)} /> : "—" },
    ] : kind === "blueprints" ? blueprintColumns(sources.data?.kukeVersion) : [
      { key: "type", header: "Type", cell: (doc: CatalogDoc) => doc.kind as string || catalogTitles[kind] },
    ],
  ];
  const actions = (doc: CatalogDoc) => { const scope = [...scopeOf(doc.metadata), doc.metadata.name]; return <RowActions><DocumentRowLink href={catalogLink(kind, scope, true)} label={scope.join(" / ")} />{kind === "configs" && <RowAction icon="create" href={newCellLink(scope)} label={`New cell from config ${scope.join(" / ")}`} title="New cell from this config" />}{kind === "blueprints" && <RowAction icon="create" href={newConfigLink(scope)} label={`New config from blueprint ${scope.join(" / ")}`} title="New config from this blueprint" />}{kind === "secrets" && !secretConnector(doc) && <RowAction icon="edit" href={catalogPageLink(kind, scope, { edit: true })} label={`Replace value of secret ${scope.join(" / ")}`} title="Replace value…" />}{documentKinds.has(kind) && !owningTeam(kind, doc) && (kind === "blueprints" && harnessOrigin(doc) ? <RowAction icon="edit" label={`Edit document of ${label} ${scope.join(" / ")}`} title={editRefusal} disabled /> : <RowAction icon="edit" href={catalogPageLink(kind, scope, { edit: true })} label={`Edit document of ${label} ${scope.join(" / ")}`} title="Edit document" />)}<RowAction icon="delete" danger label={`Delete ${label} ${scope.join(" / ")}`} title={refusalOf(doc) || "Delete…"} disabled={pending.has(JSON.stringify(scope)) || !!refusalOf(doc)} busy={pending.has(JSON.stringify(scope))} onClick={() => setConfirming(doc)} /></RowActions>; };
  return <>
    {kind === "secrets" && <p className="description list-intro">Metadata only. Secret values are never returned by this browser.</p>}
    {failures.map(failure => <Notice key={failure.target} tone="danger" title={`Delete failed: ${failure.target}`}><p>{failure.message}</p></Notice>)}
    <section className="list-panel" aria-label={`${catalogTitles[kind]} list`} aria-busy={list.loading}>
      <div className="list-controls"><label className="search-field">Search<Input type="search" value={query} placeholder={`Search ${kind}…`} onChange={e => { setQuery(e.target.value); setPage(0); }} /></label><label>Realm<Select aria-label="Filter by realm" value={realm} onChange={e => { setRealm(e.target.value); setPage(0); }}><option value="">All realms</option>{[...new Set(list.data?.map(doc => doc.metadata.realm))].sort().map(name => <option key={name}>{name}</option>)}</Select></label><ResultCount count={shownState ? 0 : rows.length} /></div>
      {list.data && shownState !== "failed" && <StaleNotice error={list.error} noun={kind} onRetry={() => setReads(n => n + 1)} />}
      <BulkActions rows={selectedRows} actions={bulkDelete} noun={noun} selection={selection} run={row => runDelete(row.scope, true)} />
      {shownState ? <ListState state={shownState} noun={kind} about={catalogAbout[kind]} create={create && <CreateLink label={create.label} route={create.route} />} error={list.error} onClear={clear} onRetry={() => setReads(n => n + 1)} />
        : <DataTable label={`${catalogTitles[kind]} table`} className="bulk-table" columns={columns} rows={pageRows(rows, currentPage)} rowKey={keyOf} actions={actions} />}
      <ListPagination page={currentPage} count={rows.length} label={`${catalogTitles[kind]} pages`} onPage={setPage} />
    </section>
    {confirming && <CatalogDeleteConfirmation kind={kind} doc={confirming} revision={revision} inventory={inventory} onCancel={() => setConfirming(null)} onConfirm={() => { const scope = [...scopeOf(confirming.metadata), confirming.metadata.name]; setConfirming(null); void runDelete(scope); }} />}
  </>;
}
// secretConnector names the connector a Secret is an identity of: such a Secret
// is rotated on the connector's page, never replaced from the catalog.
// A Blueprint row's Type and origin columns: a harness Blueprint's Source, path, commit (10 characters, the full
// hash as its title) and the kuke version that rendered it; a hand-written one has none.
function blueprintColumns(running?: string): Column<CatalogDoc>[] {
  const origin = (doc: CatalogDoc) => harnessOrigin(doc);
  return [
    { key: "type", header: "Type", cell: doc => origin(doc) ? "Harness" : doc.kind as string || "CellBlueprint" },
    { key: "source", header: "Source", cell: doc => { const o = origin(doc); return o ? <a href={sourcesLink(o.source)}>{o.source}</a> : <span className="description">hand-written</span>; } },
    { key: "path", header: "Path", kind: "mono", cell: doc => origin(doc)?.path || "—" },
    { key: "commit", header: "Commit", kind: "mono", cell: doc => { const o = origin(doc); return o?.commit ? <span title={o.commit}>{shortCommit(o.commit)}</span> : "—"; } },
    { key: "version", header: "Kuke version", cell: doc => { const o = origin(doc); return o ? <>{o.kukeVersion || "—"} <OutOfDateBadge origin={o} running={running} /></> : "—"; } },
  ];
}
function secretConnector(doc: CatalogDoc): string { return typeof doc.spec?.connector === "string" ? doc.spec.connector : ""; }
// SecretValue is a Secret page's write side: the Replace value form for an untagged
// Secret, which the page's header opens, and a link to its connector for an identity.
function SecretValue({ doc, scope, edit, onChanged }: { doc: CatalogDoc; scope: string[]; edit: boolean; onChanged: () => void }) {
  const connector = secretConnector(doc);
  const plain = catalogPageLink("secrets", scope);
  if (connector) return <Section title="Value" label="Secret value" className="secret-value"><p className="description">This Secret is an identity of connector <a className="resource-name" href={identitiesLink(connector)}><code>{connector}</code></a>. Rotate it on the Identities page, which checks it against the connector; it is not replaced here.</p></Section>;
  return <Section title="Value" label="Secret value" className="secret-value">
    {edit ? <SecretForm scope={scope.slice(0, -1)} existing={doc as { metadata: Metadata; spec?: { type?: string } }} onSaved={(_, shown) => { onChanged(); if (shown) navigate(plain); }} onCancel={() => { navigate(plain); }} />
      : <p className="description">The value is write-only and never shown. Replace value stores new material under the same name, scope and type.</p>}
  </Section>;
}
// ConfigSchedule is a scheduled Config's Schedule panel: what spec.schedule defines and what kukeond's
// scheduler reports. The schedule is part of the Config document.
function ConfigSchedule({ doc, inventory }: { doc: CatalogDoc; inventory: InventoryResource }) {
  const schedule = doc.spec?.schedule as Schedule;
  const status = (doc as { status?: { schedule?: ScheduleStatus } }).status?.schedule;
  return <Section title="Schedule" className="config-schedule" actions={<span className="source-note">From spec.schedule</span>}>
    <p className="description">Each fire creates and starts the cell <code>{doc.metadata.name}-&lt;unix time&gt;</code>, which deletes itself when it ends; only this status remains after a run. The schedule is part of the Config document.</p>
    {!status && <p className="description" role="status">kukeond's scheduler has not visited this Config yet; it fills the status within a minute of the apply.</p>}
    <ScheduleDetails schedule={schedule} status={status} cellLink={cellLinker(inventory.data, doc)} />
  </Section>;
}
// ConfigComponentsAndEnv shows what a Config decides for its cells beyond the Blueprint's form (#1911): the optional
// components it enables — connectors and its security posture among them — and the spec.env entries set on the
// attachable container.
function configComponentsAndEnv(doc: CatalogDoc): Fact[] {
  const spec = (doc.spec ?? {}) as { components?: unknown; env?: unknown };
  const components = Array.isArray(spec.components) ? spec.components.filter((item): item is string => typeof item === "string") : [];
  const env = Array.isArray(spec.env) ? spec.env.filter((item): item is string => typeof item === "string") : [];
  return [
    { term: "Components", value: components.length ? <span className="tag-list">{components.map(name => <Tag key={name}>{name}</Tag>)}</span> : "None enabled" },
    { term: "Environment", value: env.length ? <ul className="config-env">{env.map(entry => <li key={entry}><code>{entry}</code></li>)}</ul> : "None" },
  ];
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
  return <span className="tag template-badge" title="Agent template: New agent copies it; it is not listed as an agent">Template</span>;
}

// The Config's display name (#1692): the name its agent is listed with, and its Rename action, aligned right.
function configDisplayNameFact(doc: CatalogDoc, inventory: InventoryResource, onChanged: () => void): Fact {
  const own = ownDisplayName(doc);
  const shown = configDisplayName(doc).name;
  const ref = { name: doc.metadata.name, realm: doc.metadata.realm ?? "", space: doc.metadata.space, stack: doc.metadata.stack };
  return { term: "Display name", value: <span className="fact-with-action"><span>{own || <span className="description">None — listed as {shown || doc.metadata.name}</span>}</span>{!isTemplate(doc) && <RenameControl subject={`agent ${scopeOf(doc.metadata).concat(doc.metadata.name).join(" / ")}`} current={own} onSave={async value => { inventory.setConfigAnnotations(ref, await renameConfig(ref, value)); onChanged(); }} />}</span> };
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
  // Delete is in the header's More actions; a refused or impossible action says why in its tooltip and in
  // the page's one notice (#1952).
  const unavailable = [refusal && `Delete is unavailable. ${refusal}`, origin && `Edit document is unavailable. ${editRefusal}`].filter(Boolean) as string[];
  const labels = Object.entries(doc?.metadata.labels ?? {});
  const facts: Fact[] = doc ? [
    { term: "Name", value: <>{doc.metadata.name}{kind === "configs" && isTemplate(doc) && <> <TemplateBadge /></>}</> },
    ...kind === "configs" ? [configDisplayNameFact(doc, inventory, onChanged)] : [],
    { term: "Scope", value: scopeOf(doc.metadata).join(" / ") },
    { term: "Kind", value: doc.kind as string },
    ...origin ? harnessOriginFacts(origin, sources.data?.kukeVersion) : [],
    ...kind === "secrets" ? [{ term: "Type", value: secretTypeOf(doc) }, ...secretConnector(doc) ? [{ term: "Identity of connector", value: <a className="resource-name" href={connectorCatalogLink(secretConnector(doc))}><code>{secretConnector(doc)}</code></a> }] : []] : [],
    ...kind !== "volumes" ? [{ term: "Labels", value: labels.length ? <span className="tag-list">{labels.map(([key, value]) => <Tag key={key}>{key}: {value}</Tag>)}</span> : "No labels" }] : [],
    ...team ? [{ term: "Team", value: <span className="fact-with-action"><span>Owned by team <a className="resource-name" href={teamsLink(team)}>{team}</a>. <span className="description">The team's next apply replaces this Config, so its document is not edited here.</span></span><a className={buttonClass({ size: "sm" })} href={teamsLink(team, "edit")}>Edit team</a></span> }] : [],
    ...kind === "configs" ? configComponentsAndEnv(doc) : [],
    ...kind === "configs" && !doc.spec?.schedule ? [{ term: "Schedule", value: "None" }] : [],
    ...kind === "volumes" ? [{ term: "Reclaim policy", value: doc.spec?.reclaimPolicy as string || "Default (Delete)" }] : [],
  ] : [];
  return <>
    {/* The page's actions share the heading, in the guideline's order: Back, Edit, the kind's own, Delete (in More actions). */}
    <HeadingActions back={<a className="page-back" href={routeHref(`/${kind}`)}>← Back to {kind}</a>}>
      {editable && !editing && <a className={buttonClass({})} href={catalogPageLink(kind, scope, { edit: true })}>Edit document</a>}
      {origin && <Button disabled title={editRefusal}>Edit document</Button>}
      {replaceable && <a className={buttonClass({})} href={catalogPageLink(kind, scope, { edit: true })}>Replace value</a>}
      {doc && askKinds[kind] && <AskMajordomo question={catalogQuestion(askKinds[kind], scope, catalogState(kind, doc))} subject={`${askKinds[kind]} ${scope.join(" / ")}`} />}
      <a className={buttonClass({})} href={catalogLink(kind, scope, !document)}>{document ? "Show overview" : "View document"}</a>
      {doc && kind === "configs" && !document && !editing && <a className={buttonClass({ variant: "primary", className: "new-cell-action" })} href={newCellLink(scope)}>Create cell from this config</a>}
      {doc && kind === "blueprints" && !document && !editing && <a className={buttonClass({ variant: "primary", className: "new-cell-action" })} href={newConfigLink(scope)}>Create config from this blueprint</a>}
      {doc && <Menu label="More actions" icon="more" items={[{ label: deleting ? "Deleting…" : "Delete…", danger: true, disabled: deleting || !!refusal, title: refusal || undefined, onSelect: () => setConfirming(true) }]} />}
    </HeadingActions>
    {unavailable.length > 0 && <Notice title={unavailable.length === 1 ? "An action is unavailable" : "Some actions are unavailable"}>{unavailable.map(text => <p key={text}>{text}</p>)}</Notice>}
    {deleteFailure && <Notice tone="danger" title={`Delete failed: ${scope.join(" / ")}`}><p>{deleteFailure}</p></Notice>}
    {detail.loading && <p role="status">Loading {kind} document…</p>}
    {detail.error && <ErrorNotice error={detail.error} kind={catalogTitles[kind].replace(/s$/, "")} />}
    {detail.error && doc && <p className="stale">Stale {kind} document — refresh failed.</p>}
    {kind === "secrets" && <p className="description">Secret values are redacted: they are never shown. The document cannot be edited, because a Secret's value is never returned to the browser.</p>}
    {editing && <StoredDocumentEdit kind={singular[kind]} scope={scope} documentAPI={catalogDocumentAPI(kind, scope)} applyAPI={catalogApplyAPI(kind, scope)} page={catalogPageLink(kind, scope)} description={`Its name and scope cannot be changed. ${applyKeeps[kind]}`} revision={revision} onChanged={onChanged} />}
    {doc && !editing && <div className="resource-sections">
      {document ? <div className="document-view"><h2>API document</h2><Well label={`Complete ${kind} JSON`}>{JSON.stringify(doc, null, 2)}</Well></div>
        : <Section title="Resource overview" className="resource-overview"><FactList facts={facts} /><p className="description">Use View document for every API-exposed field.</p></Section>}
      {kind === "secrets" && !document && <SecretValue doc={doc} scope={scope} edit={edit} onChanged={onChanged} />}
      {kind === "configs" && !document && !!doc.spec?.schedule && <ConfigSchedule doc={doc} inventory={inventory} />}
      {kind === "configs" && !document && <ConfigConnectors doc={doc} scope={scope} revision={revision} onChanged={onChanged} />}
      {kind === "configs" && !document && <ConfigSources doc={doc} scope={scope} revision={revision} onChanged={onChanged} />}
      {!document && <RelatedResources doc={doc} revision={revision} />}
      {kind === "configs" && !document && <ConfigRelationships doc={doc} revision={revision} inventory={inventory} />}
      {origin && !document && <HarnessUpdatePanel name={doc.metadata.name} onChanged={onChanged} />}
      {origin && !document && <DefaultHarnessToggle name={doc.metadata.name} sources={sources.data} revision={revision} onChanged={onChanged} />}
      {kind === "blueprints" && !document && <BlueprintRelationships doc={doc} revision={revision} inventory={inventory} />}
      {kind === "volumes" && !document && <VolumeRelationships doc={doc} revision={revision} inventory={inventory} />}
    </div>}
    {doc && confirming && <CatalogDeleteConfirmation kind={kind} doc={doc} revision={revision} inventory={inventory} onCancel={() => setConfirming(false)} onConfirm={() => void runDelete()} />}
  </>;
}
export function CatalogPage(props: { kind: string; scope: string[]; document: boolean; edit?: boolean; revision: number; inventory: InventoryResource; onChanged: () => void }) {
  return props.scope.length ? <CatalogDetails key={props.kind + JSON.stringify(props.scope)} {...props} /> : <CatalogList key={props.kind} kind={props.kind} revision={props.revision} inventory={props.inventory} onChanged={props.onChanged} />;
}
