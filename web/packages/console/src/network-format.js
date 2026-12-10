// Formatting for the Network detail panel (issue #1411). Every important
// parameter renders, so each unset state has its own label instead of an
// empty cell.
export const NOT_SET = "Not set";
export const NOT_ALLOCATED = "Not allocated";
export const NOT_RUNNING = "Not running";
export const ANY_PORT = "Any port";

export function formatFlag(value) {
  return value ? "Yes" : "No";
}

// formatEgressDefault renders the space egress fallthrough. An absent
// spec.network.egress (or an empty default) is admit-all.
export function formatEgressDefault(egress) {
  if (!egress || egress.defaultSource !== "spec") return "Allow (default, not set)";
  return egress.default === "deny" ? "Deny" : "Allow";
}

export function formatRuleTarget(rule) {
  if (rule?.host) return { kind: "Host", value: rule.host };
  if (rule?.cidr) return { kind: "CIDR", value: rule.cidr };
  return { kind: NOT_SET, value: NOT_SET };
}

export function formatRulePorts(ports) {
  return ports?.length ? ports.join(", ") : ANY_PORT;
}

export function formatSubnet(space) {
  if (!space || space.subnetSource === "unallocated" || !space.subnetCIDR) {
    return space?.parentCIDR ? `${NOT_ALLOCATED} (allocated from ${space.parentCIDR})` : NOT_ALLOCATED;
  }
  return space.subnetSource === "conflist" ? `${space.subnetCIDR} (legacy conflist)` : space.subnetCIDR;
}

export function formatBridge(name) {
  return name || NOT_ALLOCATED;
}

export function formatConfigPath(space) {
  if (!space?.configPath) return NOT_SET;
  return space.configPathSource === "spec" ? space.configPath : `${space.configPath} (default)`;
}

export function formatNetworkExists(exists) {
  return exists ? "Yes" : "No (conflist not present)";
}

// A cell is on the host network when any of its containers sets hostNetwork: the runner then puts the root
// container, and so the whole cell, on the host network.
export function isHostNetwork(cell) {
  return !!cell?.hostNetwork || cell?.ipv4State === "host-network";
}

export function formatNetworkMode(cell) {
  return isHostNetwork(cell) ? "Host network" : "Space network (bridged)";
}

// The cell's IPv4 address, or why it has none (#2029): said as what the operator sees, not as CNI internals.
export function formatIPv4(cell) {
  switch (cell?.ipv4State) {
    case "assigned": return cell.ipv4 || NOT_SET;
    case "host-network": return "Uses the host's addresses";
    case "not-assigned": return "Unknown: kukeond has no address on record for this cell";
    default: return `${NOT_RUNNING} (assigned at start)`;
  }
}

// Whether any container of the cell shares a host namespace (network or PID): only then does the
// per-container table say more than one sentence.
export function usesHostNamespaces(cell) {
  return !!cell?.containers?.some(c => c.hostNetwork || c.hostPID);
}

function plural(count, noun) {
  return `${count} ${count === 1 ? noun : `${noun}s`}`;
}

// The space's egress policy in a few words, for the cell page's path and collapsed line (#2029). An absent
// spec.network.egress, or one without a default, admits everything.
export function formatEgressState(egress) {
  if (egress?.defaultSource !== "spec" || egress.default !== "deny") return "Allowed";
  const rules = egress.allow?.length ?? 0;
  return rules ? `Denied except ${plural(rules, "rule")}` : "Denied";
}

export function summarizeEgress(egress) {
  const state = formatEgressState(egress);
  return `egress ${state[0].toLowerCase()}${state.slice(1)}`;
}

// The sentence under "Egress from space <space>".
export function describeEgress(egress) {
  if (!egress || egress.defaultSource !== "spec") return "All outbound traffic is allowed (no egress policy set).";
  if (egress.default !== "deny") return "All outbound traffic is allowed.";
  return egress.allow?.length ? "Outbound traffic is denied unless a rule allows it." : "No allow rules: all outbound traffic is denied.";
}

export function formatContainerCNIPath(container) {
  if (!container?.cniConfigPath) return "Inherited from space";
  return container.cniConfigPathSource === "container" ? container.cniConfigPath : `Inherited from space (${container.cniConfigPath})`;
}

// One-line digests for the collapsed Network disclosure on cell and container pages (#1568). A cell's line
// says where its address sits and what its space lets out (#2029); a host-network cell's says only that, since
// the space network and its egress rules do not apply to it.
export function summarizeCellNetwork(cell, space, spaceName) {
  if (isHostNetwork(cell)) {
    const count = cell?.containers?.length ?? 0;
    return ["Host network", count ? plural(count, "container") : ""].filter(Boolean).join(" · ");
  }
  const where = `space ${spaceName || space?.networkName || NOT_SET} (${formatSubnet(space)})`;
  const egress = summarizeEgress(space?.egress);
  if (cell?.ipv4State === "assigned" && cell.ipv4) return `${cell.ipv4} on ${where} · ${egress}`;
  return [cell?.ipv4State === "not-assigned" ? "Address unknown" : NOT_RUNNING, where, egress].join(" · ");
}

export function summarizeContainerNetwork(container) {
  return [container?.hostNetwork ? "Host network" : "Cell network namespace", container?.root ? "root container" : ""].filter(Boolean).join(" · ");
}
