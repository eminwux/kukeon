import { useState } from "react";
import { ErrorNotice, useResource } from "./request";
import { imagesLink } from "./routes";
import { RegistryCredentialsPanel } from "./registry-credentials";
import { registryEntries } from "./connectors.mjs";
import { UNAVAILABLE, formatImageCreated, formatImageSize, formatImageText, shortDigest, sortedLabels } from "./image-format.js";
import { navigate } from "./router";
import { CollectionState, DataTable, FactList, Input, Notice, Section, Select, Tag, type Column } from "@kukeon/ui";
import { ListPagination, ListState, ResultCount, StaleNotice, collectionState, pageRows, shownPage } from "./list-parts";
import { HeadingActions } from "./page-heading";
import { DateTime } from "./date-time";

// InventoryImage mirrors the kuke serve image-inventory response (#1406).
// size and createdAt are null when containerd cannot resolve them.
export type InventoryImage = { name: string; size: number | null; createdAt: string | null; digest: string; mediaType: string; labels: Record<string, string> };
type ImageList = { realm: string; namespace: string; images: InventoryImage[] };
type ImageDetail = { realm: string; namespace: string; image: InventoryImage };
type RealmDoc = { metadata: { name: string }; spec?: unknown };

function inventoryAPI(realm: string, ref?: string): string {
  return `/realms/${encodeURIComponent(realm)}/image-inventory` + (ref ? "/" + encodeURIComponent(ref) : "");
}
function Labels({ labels }: { labels: Record<string, string> }) {
  const entries = sortedLabels(labels);
  return entries.length ? <span className="tag-list">{entries.map(([key, value]) => <Tag key={key}>{key}: {value}</Tag>)}</span> : <>No labels</>;
}

function RealmPicker({ realm, revision }: { realm: string; revision: number }) {
  const realms = useResource<RealmDoc[]>("/realms", revision);
  const names = [...new Set([...(realms.data ?? []).map(doc => doc.metadata.name), realm].filter(Boolean))].sort();
  return <label>Realm<Select aria-label="Realm" value={realm} disabled={!names.length} onChange={e => { navigate(imagesLink(e.target.value)); }}>
    {!names.length && <option value="">{realms.loading ? "Loading realms…" : "No realms"}</option>}
    {names.map(name => <option key={name} value={name}>{name}</option>)}
  </Select></label>;
}

// RealmRegistryCredentials is the selected Realm's registry credentials, the
// pull credentials of its images (#1630): listed and added or replaced here,
// where they take effect, rather than among the connectors of a cell.
function RealmRegistryCredentials({ realm, revision }: { realm: string; revision: number }) {
  const [saved, setSaved] = useState(0);
  const doc = useResource<RealmDoc>(`/realms/${encodeURIComponent(realm)}`, revision + saved);
  if (doc.loading && !doc.data) return <p role="status">Loading registry credentials…</p>;
  if (doc.error && !doc.data) return <ErrorNotice error={doc.error} />;
  if (!doc.data) return null;
  return <>
    {doc.error && <Notice tone="warning"><p>Stale registry credentials — refresh failed.</p></Notice>}
    <RegistryCredentialsPanel realm={realm} credentials={registryEntries(doc.data).map(entry => ({ serverAddress: entry.server || undefined, secretRef: entry.secret }))} onSaved={() => setSaved(n => n + 1)} />
  </>;
}

// The Images list (#1952): the shared list parts, one date format, and at 390px a stacked row of reference, size
// and created time; the digest, media type and labels are on the image's page.
function ImageListView({ realm, revision }: { realm: string; revision: number }) {
  const [reads, setReads] = useState(0);
  const list = useResource<ImageList>(inventoryAPI(realm), revision + reads);
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(0);
  const images = list.data?.images ?? [];
  const rows = images.filter(image => image.name.toLowerCase().includes(query.toLowerCase())).sort((a, b) => a.name.localeCompare(b.name));
  const currentPage = shownPage(page, rows.length);
  const state = collectionState({ loaded: !!list.data, error: list.error, total: images.length, matching: rows.length });
  const retry = () => setReads(n => n + 1);
  const columns: Column<InventoryImage>[] = [
    { key: "reference", header: "Reference", className: "image-ref", label: "", cell: image => <a className="resource-name" href={imagesLink(realm, image.name)} title={image.name}>{image.name}</a> },
    { key: "size", header: "Size", kind: "numeric", className: "image-size", cell: image => formatImageSize(image.size) },
    { key: "created", header: "Created", className: "image-created", cell: image => image.createdAt && formatImageCreated(image.createdAt) !== UNAVAILABLE ? <DateTime value={image.createdAt} /> : UNAVAILABLE },
    { key: "digest", header: "Digest", kind: "mono", className: "image-extra", cell: image => image.digest ? <span title={image.digest}>{shortDigest(image.digest)}</span> : UNAVAILABLE },
    { key: "media", header: "Media type", className: "image-media-type image-extra", cell: image => <span title={image.mediaType || undefined}>{formatImageText(image.mediaType)}</span> },
    { key: "labels", header: "Labels", kind: "numeric", className: "image-extra", cell: image => sortedLabels(image.labels).length || "None" },
  ];
  return <>
    <p className="description list-intro">Images arrive when a cell pulls them, or through <code>kuke image load</code> and <code>kuke build</code>. This list is read-only.</p>
    <section className="list-panel" aria-label="Images list" aria-busy={list.loading}>
      <div className="list-controls">
        <RealmPicker realm={realm} revision={revision} />
        <label className="search-field">Search<Input type="search" value={query} placeholder="Search image references…" onChange={e => { setQuery(e.target.value); setPage(0); }} /></label>
        <ResultCount count={state ? 0 : rows.length} />
      </div>
      {list.data && <p className="description image-namespace">Containerd namespace <code>{list.data.namespace}</code></p>}
      {list.data && state !== "failed" && <StaleNotice error={list.error} noun="images" onRetry={retry} />}
      {state ? <ListState state={state} noun="images" about={<>No images are installed in realm {realm}'s containerd namespace. A cell's first start pulls its images.</>} error={list.error} onClear={() => { setQuery(""); setPage(0); }} onRetry={retry} />
        : <DataTable label="Images table" className="image-table" columns={columns} rows={pageRows(rows, currentPage)} rowKey={image => image.name} />}
      <ListPagination page={currentPage} count={rows.length} label="Images pages" onPage={setPage} />
    </section>
    <RealmRegistryCredentials realm={realm} revision={revision} />
  </>;
}

function ImageDetailView({ realm, reference, revision }: { realm: string; reference: string; revision: number }) {
  const detail = useResource<ImageDetail>(inventoryAPI(realm, reference), revision);
  const image = detail.data?.image;
  return <>
    <HeadingActions back={<a className="page-back" href={imagesLink(realm)}>← Back to images in {realm}</a>} />
    {detail.loading && <p role="status">{image ? "Refreshing image…" : "Loading image…"}</p>}
    {detail.error && <ErrorNotice error={detail.error} kind={/realm not found/i.test(detail.error.message) ? "Realm" : "Image"} />}
    {detail.error && image && <p className="stale">Stale image details — refresh failed.</p>}
    {image && <Section title="Image" label="Image details" actions={<span className="source-note">Read only</span>}><FactList facts={[
      { term: "Reference", value: image.name, mono: true },
      { term: "Realm", value: detail.data?.realm },
      { term: "Namespace", value: detail.data?.namespace, mono: true },
      { term: "Size", value: formatImageSize(image.size) },
      { term: "Created", value: image.createdAt && formatImageCreated(image.createdAt) !== UNAVAILABLE ? <DateTime value={image.createdAt} /> : UNAVAILABLE },
      { term: "Digest", value: image.digest || UNAVAILABLE, mono: !!image.digest },
      { term: "Media type", value: formatImageText(image.mediaType) },
      { term: "Labels", value: <Labels labels={image.labels} /> },
    ]} /></Section>}
  </>;
}

// ImagesPage browses a realm's containerd image inventory through kukeond
// (#1406). Read-only: loading, deleting, pruning and building stay on the CLI.
export function ImagesPage({ scope, revision }: { scope: string[]; revision: number }) {
  const realms = useResource<RealmDoc[]>(scope[0] ? null : "/realms", revision);
  const names = (realms.data ?? []).map(doc => doc.metadata.name);
  const realm = scope[0] || (names.includes("default") ? "default" : names.sort()[0] ?? "");
  if (!realm) {
    if (realms.loading) return <p role="status">Loading realms…</p>;
    if (realms.error) return <ErrorNotice error={realms.error} />;
    return <CollectionState state="empty" noun="realms" detail={<>Run <code>kuke init</code> to create the default realms.</>} />;
  }
  return scope[1] ? <ImageDetailView key={realm + "\u0000" + scope[1]} realm={realm} reference={scope[1]} revision={revision} /> : <ImageListView key={realm} realm={realm} revision={revision} />;
}
