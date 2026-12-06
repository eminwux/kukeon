import { useEffect } from "react";
import { CollectionState, DataTable, FactList, Notice, Section, buttonClass } from "@kukeon/ui";
import { HeadingActions } from "./page-heading";
import { ErrorNotice, useResource } from "./request";
import { connectorCatalogLink, identitiesLink } from "./connector-ui";
import { DaemonNav } from "./daemon";
import { imagesLink } from "./routes";
import { connectorLevels, defaultTargets, deliveryText, identitiesFor, isRegistry, listedConnectors, loginIdentitiesFor, loginMethods } from "./connectors.mjs";
import { connectorSetUp, notSetUpText } from "./onboarding.mjs";
import type { Connector } from "./connectors.mjs";

// The connector catalog (#1548, §7), the Daemon page's Connectors tab (#1790). It iterates
// GET /api/connectors: the read-only data embedded in kuke. Nothing is created, rotated or deleted here —
// each connector links to the Identities page filtered on it, where its identities are managed.

type Counts = { count: (connector: string) => number; setUp: (connector: Connector) => boolean };
// useIdentityCounts counts each connector's identities — its tagged Secrets and its login identities — and
// says whether one is set up.
function useIdentityCounts(revision: number): Counts | undefined {
  const secrets = useResource<unknown[]>("/catalog/secrets", revision);
  const logins = useResource<unknown[]>("/connectors/logins", revision);
  if (!secrets.data || !logins.data) return undefined;
  return {
    count: connector => identitiesFor(secrets.data, connector).length + loginIdentitiesFor(logins.data, connector).length,
    setUp: connector => connectorSetUp(connector, secrets.data, logins.data),
  };
}

function IdentityCount({ connector, counts }: { connector: Connector; counts: Counts | undefined }) {
  const title = connector.title || connector.name;
  if (!counts) return <>—</>;
  const n = counts.count(connector.name);
  return <><a href={identitiesLink(connector.name)} aria-label={`${n} ${title} ${n === 1 ? "identity" : "identities"}`}>{n}</a>{!counts.setUp(connector) && <> <span className="tag not-set-up" title={notSetUpText(connector)}>Not set up — recommended</span></>}</>;
}

// identityText says what fills a connector: the Secret types and fields it accepts, and a login identity
// for a method that keeps its login in the harness state directory.
function identityText(connector: Connector): string {
  const logins = loginMethods(connector);
  const secrets = isRegistry(connector) || defaultTargets(connector).length > 0
    ? `${connector.secretTypes.join(" or ")} Secret${connector.fields.length ? ` with ${connector.fields.map(field => field.name).join(", ")}` : ""}` : "";
  const login = logins.length ? `a login identity (a Volume) for the ${logins.map(method => method.name).join(", ")} method` : "";
  return [secrets, login].filter(Boolean).join(", or ") || "None";
}

// deliveredAs is how a connector reaches a cell; a connector with several methods lists them behind a
// disclosure (#1952), so its row stays one line.
function DeliveredAs({ connector }: { connector: Connector }) {
  if (!connector.methods.length) return <>{deliveryText({ delivery: connector.delivery ?? "" })}</>;
  const methods = connector.methods.map(method => <div key={method.name}><code>{method.name}</code> — {deliveryText(method)}</div>);
  if (connector.methods.length === 1) return <>{methods}</>;
  return <details className="connector-methods-disclosure"><summary>{connector.methods.length} methods</summary>{methods}</details>;
}

function ConnectorList({ connectors, counts }: { connectors: Connector[]; counts: Counts | undefined }) {
  return <section className="list-panel" aria-label="Connectors list">
    {connectors.length ? <DataTable label="Connectors table" rows={connectors} rowKey={connector => connector.name} className="connector-table" columns={[
      { key: "connector", header: "Connector", cell: connector => <><a className="resource-name" href={connectorCatalogLink(connector.name)}>{connector.title || connector.name}</a> <span className="description mono-id">{connector.name}</span>{connector.description && <p className="description">{connector.description}</p>}</> },
      { key: "delivered", header: "Delivered as", cell: connector => <DeliveredAs connector={connector} /> },
      { key: "identity", header: "Identity", cell: connector => identityText(connector) },
      { key: "scopes", header: "Default scopes", cell: connector => connectorLevels(connector).join(", ") },
      { key: "harness", header: "Harness", cell: connector => connector.harness || <span className="description">Any</span> },
      { key: "identities", header: "Identities", cell: connector => <IdentityCount connector={connector} counts={counts} /> },
    ]} /> : <CollectionState state="empty" noun="connectors" detail="No connectors are defined." />}
  </section>;
}

function ConnectorDetail({ connector, counts }: { connector: Connector; counts: Counts | undefined }) {
  const title = connector.title || connector.name;
  return <>
    <HeadingActions back={<a className="page-back" href={connectorCatalogLink()}>← Back to connectors</a>}>
      {!isRegistry(connector) && <a className={buttonClass({})} href={identitiesLink(connector.name)}>Manage {title} identities</a>}
    </HeadingActions>
    <div className="resource-sections">
      <Section title={title} label={`${title} connector`}>
        {connector.description && <p>{connector.description}</p>}
        {counts && !counts.setUp(connector) && <p className="connector-not-set-up" role="note">{notSetUpText(connector)}</p>}
        <FactList facts={[
          { term: "Name", value: connector.name, mono: true },
          { term: "Delivered as", value: connector.methods.length ? <ul className="connector-methods">{connector.methods.map(method => <li key={method.name}><code>{method.name}</code>{method.default && <> <span className="tag">default method</span></>} — {deliveryText(method)}{method.description && <span className="description"> {method.description}</span>}</li>)}</ul> : deliveryText({ delivery: connector.delivery ?? "" }) },
          { term: "Identity", value: identityText(connector) },
          { term: "Default scopes", value: connectorLevels(connector).join(", ") },
          ...connector.harness ? [{ term: "Harness", value: connector.harness }] : [],
          ...connector.group ? [{ term: "Method group", value: `${connector.group} — a Config enables exactly one method` }] : [],
          ...connector.optional ? [{ term: "Optional", value: "A cell starts without it" }] : [],
          ...!isRegistry(connector) ? [{ term: "Identities", value: <IdentityCount connector={connector} counts={counts} /> }] : [],
        ]} />
      </Section>
      {isRegistry(connector) && <Section title="Registry credentials" label={`${title} on the Images page`} className="connector-registry-notice"><p role="note">A registry credential authenticates a Realm's image pulls; nothing of it is injected into a cell. Registry credentials are listed and added on the <a href={imagesLink()}>Images</a> page, per Realm.</p></Section>}
    </div>
  </>;
}

// ConnectorCatalogPage is #/daemon/connectors and #/daemon/connectors/<name>.
export function ConnectorCatalogPage({ name, revision, onTitle }: { name?: string; revision: number; onTitle?: (connector: { name: string; title: string }) => void }) {
  const catalog = useResource<Connector[]>("/connectors", revision);
  const counts = useIdentityCounts(revision);
  const connector = name ? catalog.data?.find(item => item.name === name) : undefined;
  // The page heading shows the connector's title, which only the catalog knows (#1568).
  const connectorName = connector?.name, connectorTitle = connector?.title;
  useEffect(() => { if (connectorName) onTitle?.({ name: connectorName, title: connectorTitle || connectorName }); }, [connectorName, connectorTitle, onTitle]);
  return <>
    <DaemonNav current="connectors" />
    {catalog.loading && !catalog.data && <CollectionState state="loading" noun="connectors" />}
    {catalog.error && <ErrorNotice error={catalog.error} kind="Connector" />}
    {catalog.error && catalog.data && <p className="stale">Stale connector catalog — refresh failed.</p>}
    {!name && <p className="description connectors-intro">A connector is a kind of access a cell needs: the catalog is built into kuke and read-only here. An identity is the stored credential that fills it; identities are listed, created and set as defaults on the <a href={identitiesLink()}>Identities</a> page.</p>}
    {catalog.data && !name && <ConnectorList connectors={listedConnectors(catalog.data)} counts={counts} />}
    {catalog.data && name && !connector && <Notice tone="danger" title="Unknown connector"><p>No connector named {name} is defined. <a href={connectorCatalogLink()}>Back to connectors</a></p></Notice>}
    {connector && <ConnectorDetail key={connector.name} connector={connector} counts={counts} />}
  </>;
}
