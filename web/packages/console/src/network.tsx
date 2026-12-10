import type { ReactNode } from "react";
import { useResource, type Resource } from "./request";
import { DataTable, FactList, StoredDisclosure, disclosedKinds, type Column, type Fact } from "@kukeon/ui";
import { apiPath, kinds, resourceLink } from "./routes";
import { ReadFailure, ReadState, readStatus, readSummary, staleClass } from "./read-state";
import {
  describeEgress, formatBridge, formatConfigPath, formatContainerCNIPath, formatEgressDefault, formatEgressState, formatFlag,
  formatIPv4, formatNetworkExists, formatNetworkMode, formatRulePorts, formatRuleTarget, formatSubnet, isHostNetwork,
  summarizeCellNetwork, summarizeContainerNetwork, usesHostNamespaces,
  type CellNetwork, type ContainerNetwork, type ContainerNetworkSummary, type NetworkEgressRule, type SpaceNetwork,
} from "./network-format.js";

// NetworkDetail mirrors kukeonv1.GetNetworkDetailResult (issue #1411).
export type NetworkDetail = { space?: SpaceNetwork; cell?: CellNetwork; container?: ContainerNetwork };

// networkKinds are the resource kinds with networking fields; realms and
// stacks have none.
export const networkKinds = ["space", "cell", "container"];

const ruleColumns: Column<NetworkEgressRule>[] = [
  { key: "destination", header: "Destination", kind: "mono", cell: rule => formatRuleTarget(rule).value },
  { key: "type", header: "Type", cell: rule => formatRuleTarget(rule).kind },
  { key: "ports", header: "Ports", cell: rule => formatRulePorts(rule.ports) },
];

function EgressRules({ rules, label }: { rules: NetworkEgressRule[]; label: string }) {
  return <DataTable label={label} className="network-rules" columns={ruleColumns} rows={rules} rowKey={rule => JSON.stringify(rule)} />;
}

const containerColumns: Column<ContainerNetworkSummary>[] = [
  { key: "container", header: "Container", cell: c => <>{c.id}{c.root && <small className="network-note"> (root)</small>}</> },
  { key: "hostNetwork", header: "Host network", cell: c => formatFlag(c.hostNetwork) },
  { key: "hostPID", header: "Host PID", cell: c => formatFlag(c.hostPID) },
];

function ContainersTable({ cell }: { cell: CellNetwork }) {
  return <DataTable label="Host namespaces by container" className="network-containers" columns={containerColumns} rows={cell.containers ?? []} rowKey={c => c.id} />;
}

// The space page's section, and the container page's space block: every space parameter.
function SpaceSection({ space }: { space: SpaceNetwork }) {
  const rules = space.egress?.allow ?? [];
  return <>
    <h3>Space network</h3>
    <FactList facts={[
      { term: "Network name", value: space.networkName ?? "Not reported", mono: true },
      { term: "Bridge", value: formatBridge(space.bridgeName) },
      { term: "Subnet", value: formatSubnet(space) },
      { term: "CNI config path", value: formatConfigPath(space), mono: true },
      { term: "CNI network present", value: formatNetworkExists(space.cniNetworkExists) },
    ]} />
    <h3>Egress</h3>
    <FactList facts={[{ term: "Default", value: formatEgressDefault(space.egress) }]} />
    {rules.length ? <EgressRules rules={rules} label="Egress allow rules" /> : <p className="network-empty">No allow rules.</p>}
  </>;
}

// The steps a bridged cell's traffic takes (#2029): the containers that join the root container's network
// namespace, the root container with the address, the space's bridge, the space network and its egress policy.
// An ordered list, not a drawing.
function CellPath({ cell, space, spaceName, spaceHref }: { cell: CellNetwork; space?: SpaceNetwork; spaceName: string; spaceHref: string }) {
  const joining = (cell.containers ?? []).filter(c => !c.root).map(c => c.id);
  const steps: [string, ReactNode][] = [
    ["Containers that join", joining.length ? joining.join(", ") : "None"],
    ["Root container, owns the network namespace", <><code>{cell.rootContainer || "Not reported"}</code> · {cell.ipv4State === "assigned" ? <code>{formatIPv4(cell)}</code> : formatIPv4(cell)}</>],
    ["Bridge", <code>{formatBridge(cell.bridgeName || space?.bridgeName)}</code>],
    ["Space network", <><a className="resource-name" href={spaceHref}>{spaceName}</a> · {formatSubnet(space)}</>],
    ["Egress", formatEgressState(space?.egress)],
  ];
  return <ol className="network-path" aria-label="How this cell reaches the network">
    {steps.map(([label, value]) => <li key={label}><span className="network-step-label">{label}</span><span className="network-step-value">{value}</span></li>)}
  </ol>;
}

// The egress block stays on the cell page: it answers "why can't my cell reach X". The policy is the space's.
function CellEgress({ space, spaceName }: { space?: SpaceNetwork; spaceName: string }) {
  const rules = space?.egress?.allow ?? [];
  return <>
    <h3>Egress from space <code>{spaceName}</code></h3>
    <p className="network-sentence">{describeEgress(space?.egress)}{space?.egress?.defaultSource === "spec" ? " The policy belongs to the space and applies to every cell in it." : ""}</p>
    {rules.length > 0 && <EgressRules rules={rules} label={`Egress allow rules of space ${spaceName}`} />}
  </>;
}

// A cell page's Network section. A bridged cell shows its path, its facts and its space's egress, and links to
// the space page for the space's own parameters. A host-network cell is on the host's network namespace: its
// traffic never crosses the space bridge, where egress rules are dispatched (internal/netpolicy/rules.go,
// DispatchRule: -i <bridge>), so neither the space network nor its rules apply to it.
function CellNetworkBody({ cell, space, scope }: { cell: CellNetwork; space?: SpaceNetwork; scope: string[] }) {
  if (isHostNetwork(cell)) return <>
    <p className="network-sentence">This cell uses the host's network namespace. The space network and its egress rules do not apply to it.</p>
    {!!cell.containers?.length && <ContainersTable cell={cell} />}
  </>;
  const spaceName = scope[1] ?? "";
  const spaceHref = resourceLink(scope.slice(0, 2));
  const hostNamespaces = usesHostNamespaces(cell);
  const facts: Fact[] = [
    { term: "IPv4 address", value: cell.ipv4State === "assigned" ? <code>{formatIPv4(cell)}</code> : formatIPv4(cell) },
    { term: "Network mode", value: formatNetworkMode(cell) },
    ...hostNamespaces ? [] : [{ term: "Host namespaces", value: "No container uses the host network or the host PID namespace." }],
  ];
  return <>
    <CellPath cell={cell} space={space} spaceName={spaceName} spaceHref={spaceHref} />
    <FactList className="network-facts" facts={facts} />
    {hostNamespaces && <><h3>Host namespaces</h3><ContainersTable cell={cell} /></>}
    <CellEgress space={space} spaceName={spaceName} />
    <a className="text-link network-space-link" href={spaceHref}>Space network details</a>
  </>;
}

// A container page's section: the container's own parameters, its cell's and, unless the cell is on the host
// network, its space's.
function ContainerNetworkBody({ container, cell, space }: { container: ContainerNetwork; cell?: CellNetwork; space?: SpaceNetwork }) {
  return <>
    <h3>Container network</h3>
    <FactList facts={[
      { term: "Host network", value: formatFlag(container.hostNetwork) },
      { term: "Host PID", value: formatFlag(container.hostPID) },
      { term: "CNI config path", value: formatContainerCNIPath(container), mono: true },
      { term: "Shared namespaces", value: container.root ? "Owns the cell network namespace" : <>Joins the network namespace of root container <code>{cell?.rootContainer}</code></> },
    ]} />
    {cell && <>
      <h3>Cell network</h3>
      <FactList facts={[
        { term: "Network mode", value: formatNetworkMode(cell) },
        ...isHostNetwork(cell) ? [] : [{ term: "Bridge", value: formatBridge(cell.bridgeName) }],
        { term: "IPv4 address", value: formatIPv4(cell) },
      ]} />
    </>}
    {cell && isHostNetwork(cell)
      ? <p className="network-sentence">This cell uses the host's network namespace. The space network and its egress rules do not apply to it.</p>
      : space && <SpaceSection space={space} />}
  </>;
}

// NetworkPanel reads the scope's network detail itself, unless the page already read it and passes it in
// (the cell page shares one read with its overview's IP address row). It shows the read the way table D of
// #2029 says (read-state.tsx): a failed refresh keeps the last values muted under a Stale badge and inserts
// nothing, and a read that never succeeded shows one Notice with Try again, which runs the page's refresh.
export function NetworkPanel({ scope, revision, detail: shared, onRetry }: { scope: string[]; revision: number; detail?: Resource<NetworkDetail>; onRetry?: () => void }) {
  const kind = kinds[scope.length - 1];
  const own = useResource<NetworkDetail>(shared ? null : `${apiPath(scope)}/network`, revision);
  const detail = shared ?? own;
  const data = detail.data && !Array.isArray(detail.data) ? detail.data : undefined;
  const read = { error: detail.error, loading: detail.loading, hasData: !!data };
  const status = readStatus(read);
  const badge = <ReadState {...read} kind={kind} />;
  const body = <div className={`panel-body${staleClass(read)}`}>
    {status === "loading" && <p role="status">Loading network details…</p>}
    {status === "failed" && <ReadFailure what="The network details could not be read." error={detail.error!} kind={kind} onRetry={onRetry} />}
    {data && (data.container ? <ContainerNetworkBody container={data.container} cell={data.cell} space={data.space} />
      : data.cell ? <CellNetworkBody cell={data.cell} space={data.space} scope={scope} />
      : data.space && <SpaceSection space={data.space} />)}
  </div>;
  if (!disclosedKinds.includes(kind)) return <section className="panel network-panel" aria-label={`${kind} network`}><div className="panel-heading"><h2>Network</h2>{badge}</div>{body}</section>;
  // Collapsed, the heading row still says what the section holds; a failed read stays visible there.
  const digest = data?.container ? summarizeContainerNetwork(data.container) : data?.cell ? summarizeCellNetwork(data.cell, data.space, scope[1]) : undefined;
  return <StoredDisclosure id={`${kind}-network`} title="Network" summary={readSummary(read, digest, kind)} badge={badge} className="network-panel" label={`${kind} network`}>{body}</StoredDisclosure>;
}
