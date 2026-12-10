import assert from "node:assert/strict";
import test from "node:test";
import {
  ANY_PORT, NOT_ALLOCATED, NOT_RUNNING, describeEgress, formatBridge, formatConfigPath, formatContainerCNIPath,
  formatEgressDefault, formatEgressState, formatFlag, formatIPv4, formatNetworkExists, formatNetworkMode, formatRulePorts, formatRuleTarget, formatSubnet,
  isHostNetwork, summarizeCellNetwork, summarizeContainerNetwork, summarizeEgress, usesHostNamespaces,
} from "../src/network-format.js";

test("absent egress renders as the admit-all default", () => {
  assert.equal(formatEgressDefault(undefined), "Allow (default, not set)");
  assert.equal(formatEgressDefault({ default: "allow", defaultSource: "default" }), "Allow (default, not set)");
  assert.equal(formatEgressDefault({ default: "deny", defaultSource: "spec" }), "Deny");
  assert.equal(formatEgressDefault({ default: "allow", defaultSource: "spec" }), "Allow");
});

test("egress rules: host or CIDR, empty ports read Any port", () => {
  assert.deepEqual(formatRuleTarget({ host: "example.com" }), { kind: "Host", value: "example.com" });
  assert.deepEqual(formatRuleTarget({ cidr: "10.0.0.0/8" }), { kind: "CIDR", value: "10.0.0.0/8" });
  assert.equal(formatRulePorts(undefined), ANY_PORT);
  assert.equal(formatRulePorts([]), ANY_PORT);
  assert.equal(formatRulePorts([80, 443]), "80, 443");
});

test("subnet: allocated, legacy conflist and not allocated", () => {
  assert.equal(formatSubnet({ subnetCIDR: "10.88.1.0/24", subnetSource: "allocator" }), "10.88.1.0/24");
  assert.equal(formatSubnet({ subnetCIDR: "10.88.0.0/16", subnetSource: "conflist" }), "10.88.0.0/16 (legacy conflist)");
  assert.equal(formatSubnet({ subnetSource: "unallocated", parentCIDR: "10.88.0.0/16" }), `${NOT_ALLOCATED} (allocated from 10.88.0.0/16)`);
  assert.equal(formatSubnet(undefined), NOT_ALLOCATED);
});

test("space bridge, conflist path and CNI network presence", () => {
  assert.equal(formatBridge(""), NOT_ALLOCATED);
  assert.equal(formatBridge("k-0123abcd"), "k-0123abcd");
  assert.equal(formatConfigPath({ configPath: "/a.conflist", configPathSource: "default" }), "/a.conflist (default)");
  assert.equal(formatConfigPath({ configPath: "/b.conflist", configPathSource: "spec" }), "/b.conflist");
  assert.equal(formatNetworkExists(false), "No (conflist not present)");
});

// Table C of #2029: each ipv4State says what the operator sees, not CNI internals.
test("each IPv4 state reads in the operator's terms", () => {
  assert.equal(formatIPv4({ ipv4State: "assigned", ipv4: "10.88.1.2" }), "10.88.1.2");
  assert.equal(formatIPv4({ ipv4State: "not-running" }), "Not running (assigned at start)");
  assert.equal(formatIPv4(undefined), "Not running (assigned at start)");
  assert.equal(formatIPv4({ ipv4State: "host-network" }), "Uses the host's addresses");
  assert.equal(formatIPv4({ ipv4State: "not-assigned" }), "Unknown: kukeond has no address on record for this cell");
  assert.equal(formatNetworkMode({ hostNetwork: true }), "Host network");
  assert.equal(formatNetworkMode({ hostNetwork: false }), "Space network (bridged)");
  assert.equal(isHostNetwork({ ipv4State: "host-network" }), true);
  assert.equal(isHostNetwork({ ipv4State: "assigned" }), false);
});

test("the per-container table is needed only when a container uses a host namespace", () => {
  assert.equal(usesHostNamespaces({ containers: [{ id: "root", root: true }, { id: "web" }] }), false);
  assert.equal(usesHostNamespaces({ containers: [{ id: "root", root: true }, { id: "web", hostPID: true }] }), true);
  assert.equal(usesHostNamespaces({ containers: [{ id: "root", hostNetwork: true }] }), true);
  assert.equal(usesHostNamespaces(undefined), false);
});

// Table A of #2029: the four egress states, as a digest and as a sentence.
test("egress: digest and sentence for each of the four states", () => {
  const cases = [
    [undefined, "Allowed", "egress allowed", "All outbound traffic is allowed (no egress policy set)."],
    [{ default: "allow", defaultSource: "default" }, "Allowed", "egress allowed", "All outbound traffic is allowed (no egress policy set)."],
    [{ default: "allow", defaultSource: "spec", allow: [{ host: "example.com" }] }, "Allowed", "egress allowed", "All outbound traffic is allowed."],
    [{ default: "deny", defaultSource: "spec", allow: [{ host: "a" }, { host: "b" }, { cidr: "10.0.0.0/8" }, { cidr: "10.1.0.0/16" }] }, "Denied except 4 rules", "egress denied except 4 rules", "Outbound traffic is denied unless a rule allows it."],
    [{ default: "deny", defaultSource: "spec", allow: [{ host: "a" }] }, "Denied except 1 rule", "egress denied except 1 rule", "Outbound traffic is denied unless a rule allows it."],
    [{ default: "deny", defaultSource: "spec" }, "Denied", "egress denied", "No allow rules: all outbound traffic is denied."],
  ];
  for (const [egress, state, digest, sentence] of cases) {
    assert.equal(formatEgressState(egress), state);
    assert.equal(summarizeEgress(egress), digest);
    assert.equal(describeEgress(egress), sentence);
  }
});

test("container flags read Yes or No, CNI path inherited", () => {
  assert.equal(formatFlag(undefined), "No");
  assert.equal(formatFlag(false), "No");
  assert.equal(formatFlag(true), "Yes");
  assert.equal(formatContainerCNIPath({ id: "a", cniConfigPath: "/s.conflist", cniConfigPathSource: "space" }), "Inherited from space (/s.conflist)");
  assert.equal(formatContainerCNIPath({ id: "a", cniConfigPath: "/own.conflist", cniConfigPathSource: "container" }), "/own.conflist");
});

// The collapsed lines of table C (#2029).
test("the collapsed Network row says where the cell's address sits and what its space lets out", () => {
  const space = { subnetCIDR: "10.88.4.0/24", subnetSource: "allocator", egress: { default: "deny", defaultSource: "spec", allow: [{ host: "a" }, { host: "b" }, { host: "c" }, { host: "d" }] } };
  const containers = [{ id: "root", root: true }, { id: "web" }];
  assert.equal(summarizeCellNetwork({ ipv4State: "assigned", ipv4: "10.88.4.17", containers }, space, "restricted"), "10.88.4.17 on space restricted (10.88.4.0/24) · egress denied except 4 rules");
  assert.equal(summarizeCellNetwork({ ipv4State: "not-running", containers }, space, "restricted"), `${NOT_RUNNING} · space restricted (10.88.4.0/24) · egress denied except 4 rules`);
  assert.equal(summarizeCellNetwork({ ipv4State: "not-assigned", containers }, { subnetCIDR: "10.88.4.0/24", subnetSource: "allocator" }, "shared"), "Address unknown · space shared (10.88.4.0/24) · egress allowed");
  assert.equal(summarizeCellNetwork({ hostNetwork: true, ipv4State: "host-network", containers }, space, "restricted"), "Host network · 2 containers");
  assert.equal(summarizeCellNetwork({ hostNetwork: true, ipv4State: "host-network" }, space, "restricted"), "Host network");
  assert.equal(summarizeContainerNetwork({ id: "web" }), "Cell network namespace");
  assert.equal(summarizeContainerNetwork({ id: "root", root: true, hostNetwork: true }), "Host network · root container");
});
