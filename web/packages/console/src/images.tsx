import { CollectionState, DataTable, Section } from "@kukeon/ui";
import { useResource, ErrorNotice } from "./request";
import { imagesLink } from "./routes";

export type RealmImage = { name: string; ref: string; digest?: string; built?: boolean };

// Lists the realm's spec.images with the reference and digest the daemon resolves (#1418).
// The Realm's registry credentials are managed on the Images page; this panel counts them and links there.
export function RealmImagesPanel({ realm, revision, credentials }: { realm: string; revision: number; credentials: number }) {
  const images = useResource<RealmImage[]>(`/realms/${encodeURIComponent(realm)}/images`, revision);
  return <Section title="Images" label="Realm images" className="realm-images" actions={<span className="count tabular-nums">{images.data ? `${images.data.length} declared` : "Realm images"}</span>}>
      {images.loading && !images.data && <CollectionState state="loading" noun="images" rows={2} />}
      {images.error && <ErrorNotice error={images.error} />}
      {!images.loading && !images.error && !images.data?.length && <p>This realm declares no images. Add <code>spec.images</code> to the realm to name images Configs can use.</p>}
      <p className="realm-registry-link">Registry credentials: {credentials} configured — <a href={imagesLink(realm)}>manage in Images</a></p>
      {!!images.data?.length && <DataTable label="Declared images" rows={images.data} rowKey={image => image.name} columns={[
        { key: "name", header: "Name", cell: image => image.name },
        { key: "ref", header: "Reference", kind: "mono", cell: image => image.ref },
        { key: "source", header: "Source", cell: image => image.built ? "Dockerfile" : "Reference" },
        { key: "digest", header: "Digest", cell: image => image.digest ? <code title={image.digest}>{image.digest.slice(0, 19)}…</code> : <span className="description">{image.built ? "Not built yet" : "Not pulled yet"}</span> },
      ]} />}
  </Section>;
}
