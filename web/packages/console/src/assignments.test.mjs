import assert from "node:assert/strict";
import test from "node:test";
import {
  cellState, choiceOf, defaultsBody, identityNotation, identityOptions, inheritingTeams,
  mergeChoice, nextDefaults, ownLoginNames, ownVolumeName, parseNotation, pickerGroups, pickInherit, pickOf, pickOwn, pickSystem, resolve, roleRuns,
  ruleText, systemNotation, targetOf, withRoleChoice, withTeamChoice,
  applyDrafts, choiceOptions, defaultOf, hostRefusalOf, draftChanges, exceptionsOf, harnessSummary, roleTargets, sharedAfter, targetLabels, teamsAfter,
} from "./assignments.mjs";
import { refKey } from "./connectors.mjs";

// A test-only harness connector with a login method and a token method — nothing the UI knows by name.
const agent = { name: "agent", title: "Agent", harness: "agent", methods: [
  { name: "login", delivery: "stateVolume", default: true },
  { name: "key", delivery: "env", slot: "AGENT_KEY" },
] };
const system = "default-agent-agent-state@default/default/default";
const logins = [
  { connector: "agent", volume: { name: "default-agent-agent-state", realm: "default", space: "default", stack: "default" }, login: { state: "empty" }, usedBy: [{ name: "default-agent-agent", realm: "default", role: "default/agent" }] },
  { connector: "agent", volume: { name: "work-max", realm: "default" }, login: { state: "logged in" }, usedBy: [] },
  { connector: "other", volume: { name: "x", realm: "default" }, usedBy: [] },
];
const form = (connectors, roles) => ({ name: "kukeon", sources: null, roles, harnesses: { inherit: true, items: [] }, connectors });
const role = (name, harnessConnectors = [{ name: "agent", set: false }]) => ({ name, source: "kukeon", path: `team/roles/${name}`, image: [], tasks: { all: true, items: [] }, connectors: [], harnessConnectors });

test("notations read and write name@realm/space/stack", () => {
  assert.equal(identityNotation({ name: "v", realm: "r", space: "s", stack: "k" }), "v@r/s/k");
  assert.equal(identityNotation({ name: "v", realm: "r" }), "v@r");
  assert.deepEqual(parseNotation("v@r/s"), { name: "v", realm: "r", space: "s" });
  assert.deepEqual(parseNotation("v", "dev"), { name: "v", realm: "dev" });
  assert.equal(parseNotation(""), undefined);
});

test("the System default is the default team's agent login identity", () => {
  assert.equal(systemNotation(logins, agent), system);
  assert.equal(systemNotation([], agent), "");
});

test("a choice maps to a picker value and back", () => {
  assert.equal(pickOf({ method: "login" }, agent, system), pickOwn);
  assert.equal(pickOf({}, agent, system), pickOwn);
  assert.equal(pickOf({ identity: system }, agent, system), pickSystem);
  assert.equal(pickOf({ identity: "work-max@default" }, agent, system), "id:work-max@default");
  assert.equal(pickOf({ method: "key", state: "ephemeral" }, agent, system), "method:key");
  assert.deepEqual(choiceOf(pickOwn, agent, system), { method: "login" });
  assert.deepEqual(choiceOf(pickSystem, agent, system), { method: "login", identity: system });
  assert.deepEqual(choiceOf("id:work-max@default", agent, system), { method: "login", identity: "work-max@default" });
  assert.deepEqual(choiceOf("method:key", agent, system, "ephemeral"), { method: "key", state: "ephemeral" });
});

test("resolution follows compose: role over team, a team that declares none reads the defaults, else own per role", () => {
  const defaults = { agent: { identity: system } };
  assert.deepEqual(resolve({ name: "agent", defaults, team: { inherit: true, items: {} } }), { found: true, choice: { identity: system }, from: "defaults" });
  // A team that declares its connectors does not read the defaults' entries.
  assert.equal(resolve({ name: "agent", defaults, team: { inherit: false, items: {} } }).found, false);
  // A role entry with a method replaces the team's choice whole: own per role.
  const own = resolve({ name: "agent", defaults, team: { inherit: false, items: { agent: { identity: "work-max@default" } } }, role: { name: "agent", set: true, method: "login" } });
  assert.deepEqual(own.choice, { method: "login" });
  // A role entry without a method fills from the team's.
  assert.deepEqual(mergeChoice({ method: "key", state: "ephemeral" }, { identity: "k" }), { method: "key", identity: "k", state: "ephemeral" });
});

test("a role runs a harness it pins or the team's, and inheritingTeams are those that declare no connectors", () => {
  const teams = [{ summary: { name: "kuke", system: true }, form: form({ inherit: true, items: {} }, { inherit: false, items: [role("majordomo")] }), view: { roles: { items: [{ name: "majordomo" }] } } }, { summary: { name: "broken" } }];
  assert.equal(roleRuns({ harness: "agent" }, [], agent), true);
  assert.equal(roleRuns({ harness: "other" }, [{ name: "agent" }], agent), false);
  assert.equal(roleRuns({}, [{ name: "agent" }], agent), true);
  assert.equal(roleRuns({ harnesses: ["claude"] }, [{ name: "agent" }], agent), false, "the role's own list (#1733)");
  assert.equal(roleRuns({ harnesses: ["agent"] }, [], agent), true);
  assert.deepEqual(inheritingTeams(teams), ["kuke"]);
});

test("cell states show the cell's own value and what it resolves to", () => {
  const defaults = { agent: { identity: system } };
  const team = { summary: { name: "kukeon" }, form: form({ inherit: false, items: { agent: { identity: "work-max@default" } } }, { inherit: false, items: [role("dev"), role("pm", [{ name: "agent", set: true, method: "login" }])] }) };
  const all = cellState({ row: { kind: "defaults" }, connector: agent, defaults, team: undefined, system });
  assert.equal(all.pick, pickSystem);
  const teamCell = cellState({ row: { kind: "team", team: "kukeon" }, connector: agent, defaults, team, system });
  assert.equal(teamCell.pick, "id:work-max@default");
  const dev = cellState({ row: { kind: "role", team: "kukeon", role: "dev" }, connector: agent, defaults, team, system });
  assert.equal(dev.pick, "inherit");
  assert.equal(targetOf(dev.resolved, agent, "kukeon", "dev", logins).name, "work-max");
  const pm = cellState({ row: { kind: "role", team: "kukeon", role: "pm" }, connector: agent, defaults, team, system });
  assert.equal(pm.pick, pickOwn);
});

test("the All teams row writes connectors.<name> of the TeamDefaults and nothing else", () => {
  assert.deepEqual(defaultsBody("agent", { method: "login", identity: system }), { connectors: { agent: { method: "login", identity: system } } });
  assert.deepEqual(defaultsBody("agent", undefined), { connectors: { agent: null } });
  assert.deepEqual(nextDefaults({ other: { method: "x" } }, "agent", { identity: system }), { other: { method: "x" }, agent: { identity: system } });
  assert.deepEqual(nextDefaults({ agent: { identity: system } }, "agent", undefined), {});
});

test("a team row pick declares the defaults' choices once, and Inherit goes back to them", () => {
  const defaults = { other: { method: "x" } };
  const picked = withTeamChoice(form({ inherit: true, items: {} }, { inherit: true, items: [] }), "agent", { identity: "work-max@default" }, defaults);
  assert.deepEqual(picked.connectors, { inherit: false, items: { other: { method: "x" }, agent: { identity: "work-max@default" } } });
  const back = withTeamChoice(picked, "agent", undefined, defaults);
  assert.deepEqual(back.connectors, { inherit: true, items: {} });
});

test("a role row pick sets that role's item only, declaring inherited roles first", () => {
  const base = form({ inherit: true, items: {} }, { inherit: true, items: [] });
  const picked = withRoleChoice(base, "pm", "agent", { method: "login" }, [role("dev"), role("pm")]);
  assert.equal(picked.roles.inherit, false);
  assert.deepEqual(picked.roles.items.map(item => item.harnessConnectors), [[{ name: "agent", set: false }], [{ name: "agent", set: true, method: "login" }]]);
  const cleared = withRoleChoice(picked, "pm", "agent", undefined, []);
  assert.deepEqual(cleared.roles.items[1].harnessConnectors, [{ name: "agent", set: false }]);
  // A role item without the connector gets one.
  const added = withRoleChoice(form({ inherit: true, items: {} }, { inherit: false, items: [role("qa", [])] }), "qa", "agent", { method: "login" }, []);
  assert.deepEqual(added.roles.items[0].harnessConnectors, [{ name: "agent", set: true, method: "login" }]);
});

test("identity options are the connector's login identities, the System default apart", () => {
  assert.deepEqual(identityOptions(logins, agent, system), [{ value: "work-max@default", label: "work-max", state: "logged in", group: "shared" }]);
});

// #1812: the grid shows what a cell resolves to, and the editor groups the login identities.
test("a role resolves to its choice's identity, else its own Volume, else a token method", () => {
  const items = [
    ...logins,
    { connector: "agent", volume: { name: "kukeon-dev-agent-state", realm: "default", space: "s" }, login: { state: "logged in" }, usedBy: [{ name: "kukeon-dev-agent", realm: "default", role: "kukeon/dev" }] },
  ];
  const none = { found: false, choice: {}, from: "" };
  const dev = targetOf(none, agent, "kukeon", "dev", items);
  assert.deepEqual([dev.kind, dev.name, dev.state, dev.own, dev.found], ["login", "kukeon-dev-agent-state", "logged in", true, true]);
  assert.deepEqual(dev.volume, { name: "kukeon-dev-agent-state", realm: "default", space: "s" });
  const pm = targetOf(none, agent, "kukeon", "pm", items);
  assert.deepEqual([pm.name, pm.found, pm.own], ["kukeon-pm-agent-state", false, true]);
  // A shared choice names its identity.
  const shared = targetOf({ found: true, choice: { identity: "work-max@default" }, from: "team" }, agent, "kukeon", "dev", items);
  assert.deepEqual([shared.name, shared.state, shared.own], ["work-max", "logged in", false]);
  // A token method has no login identity.
  assert.deepEqual(targetOf({ found: true, choice: { method: "key", state: "ephemeral" }, from: "team" }, agent, "kukeon", "dev", items), { kind: "token", id: "token key · ephemeral", name: "token key · ephemeral", state: "" });
  assert.equal(ownVolumeName("kukeon", "dev", agent), "kukeon-dev-agent-state");
});

test("the editor's login identities are grouped: shared with the System default first, then other roles' own; the row's own is left out", () => {
  const items = [...logins, { connector: "agent", volume: { name: "kukeon-pm-agent-state", realm: "default" }, login: { state: "empty" }, usedBy: [] }, { connector: "agent", volume: { name: "kukeon-dev-agent-state", realm: "default" }, usedBy: [] }];
  const teams = [{ summary: { name: "kukeon" }, view: { roles: { items: [{ name: "dev" }, { name: "pm" }] } } }];
  const ownNames = ownLoginNames(teams, agent);
  assert.deepEqual(ownNames, ["kukeon-dev-agent-state", "kukeon-pm-agent-state"]);
  const groups = pickerGroups(items, agent, system, { ownNames, exclude: "kukeon-dev-agent-state" });
  assert.deepEqual(groups.map(group => [group.label, group.items.map(item => item.label)]), [
    ["Shared", ["default-agent-agent-state (System default)", "work-max"]],
    ["Other roles' own logins", ["kukeon-pm-agent-state"]],
  ]);
  assert.equal(groups[0].items[0].value, pickSystem);
  assert.equal(groups[0].items[1].value, "id:work-max@default");
  // Without options identityOptions lists every login identity but the System default, as the team wizard reads it.
  assert.deepEqual(identityOptions(items, agent, "").map(item => item.label), ["default-agent-agent-state", "kukeon-dev-agent-state", "kukeon-pm-agent-state", "work-max"]);
});

test("rules read in words", () => {
  assert.equal(ruleText(pickInherit, undefined, agent, system, "defaults"), "each role its own");
  assert.equal(ruleText(pickInherit, undefined, agent, system, "team"), "same as All teams");
  assert.equal(ruleText(pickOwn, { method: "login" }, agent, system, "team"), "each role its own");
  assert.equal(ruleText(pickSystem, { identity: system }, agent, system, "defaults"), "default-agent-agent-state (System default)");
  assert.equal(ruleText("id:work-max@default", {}, agent, system, "team"), "work-max");
  assert.equal(ruleText("method:key", { method: "key", state: "ephemeral" }, agent, system, "team"), "key · ephemeral");
});

// Two stored teams for the screens: web, which inherits the defaults, and api, which declares its own.
const screenTeam = (name, connectors, roles = [role("dev")]) => ({
  summary: { name },
  view: { roles: { items: roles.map(item => ({ name: item.name })) }, harnesses: { items: [{ name: "agent" }] } },
  form: { ...form(connectors, { inherit: false, items: roles }), name },
});
const screenTeams = () => [screenTeam("web", { inherit: true, items: {} }), screenTeam("api", { inherit: false, items: { agent: { method: "login", identity: "work-max@default" } } })];

test("the Overview summary names the default, counts the exceptions and lists logins not logged in", () => {
  const teams = screenTeams();
  const summary = harnessSummary({ defaults: {}, teams, connector: agent, logins, system });
  assert.equal(summary.default.text, "each role its own login");
  assert.equal(summary.exceptions, 1);
  // web/dev keeps its own login, which is not listed: it holds no login.
  assert.deepEqual(summary.problems.map(item => [item.name, item.roles]), [["web-dev-agent-state", ["web/dev"]]]);
  const shared = harnessSummary({ defaults: { agent: { method: "login", identity: system } }, teams, connector: agent, logins, system });
  assert.equal(shared.default.text, "default-agent-agent-state (System default)");
  assert.deepEqual(shared.problems.map(item => [item.name, item.state, item.roles]), [["default-agent-agent-state", "empty", ["web/dev"]]]);
  assert.deepEqual(defaultOf({ defaults: {}, connector: agent, system }).pick, pickInherit);
});

test("a login whose state is unknown is not listed as a problem", () => {
  const teams = screenTeams();
  const unknown = logins.map(item => item.volume.name === "default-agent-agent-state" ? { ...item, login: { state: "unknown" } } : item);
  const shared = harnessSummary({ defaults: { agent: { method: "login", identity: system } }, teams, connector: agent, logins: unknown, system });
  assert.deepEqual(shared.problems, []);
});

test("exceptionsOf lists only the teams and roles that choose themselves", () => {
  const teams = screenTeams();
  teams[0].form.roles.items[0].harnessConnectors = [{ name: "agent", set: true, method: "key" }];
  assert.deepEqual(exceptionsOf({ defaults: {}, teams, connector: agent, system }).map(item => [item.key, item.text]), [
    ["role:web/dev", "key"],
    ["team:api", "work-max"],
  ]);
});

test("a draft writes the defaults and each team it edits, and Review lists the roles whose identity changes", () => {
  const teams = screenTeams();
  const drafts = {
    defaults: { pick: pickSystem, choice: { method: "login", identity: system } },
    rows: { "team:api": { pick: pickInherit, choice: undefined }, "role:web/dev": { pick: pickOwn, choice: { method: "login" } } },
  };
  const plan = applyDrafts({ defaults: {}, teams, connector: agent, drafts, inheritedRoles: [] });
  assert.equal(plan.defaultsChanged, true);
  assert.deepEqual(plan.defaults, { agent: { method: "login", identity: system } });
  // api follows the defaults again; web/dev keeps its own login as an explicit role choice.
  assert.deepEqual(plan.forms.get("api").connectors, { inherit: true, items: {} });
  assert.deepEqual(plan.forms.get("web").roles.items[0].harnessConnectors, [{ name: "agent", set: true, method: "login" }]);
  const before = roleTargets({ defaults: {}, teams, connector: agent, logins, system });
  const after = roleTargets({ defaults: plan.defaults, teams: teamsAfter(teams, plan.forms), connector: agent, logins, system });
  assert.deepEqual(draftChanges(before, after).map(item => [item.key, item.from.name, item.to.name]), [["role:api/dev", "work-max", "default-agent-agent-state"]]);
  assert.deepEqual(sharedAfter(after, draftChanges(before, after)), []);
  // Pointing both teams at one login identity: Review names the roles sharing it.
  const both = applyDrafts({ defaults: {}, teams, connector: agent, drafts: { rows: { "team:web": { pick: "id:work-max@default", choice: { method: "login", identity: "work-max@default" } } } }, inheritedRoles: [] });
  const shared = roleTargets({ defaults: both.defaults, teams: teamsAfter(teams, both.forms), connector: agent, logins, system });
  const workId = refKey({ name: "work-max", realm: "default" });
  assert.deepEqual(sharedAfter(shared, draftChanges(before, shared)), [{ id: workId, name: "work-max", roles: ["api/dev", "web/dev"] }]);
  // A role no team lists that already uses it counts too.
  const used = logins.map(item => item.volume.name === "work-max" ? { ...item, usedBy: [{ name: "m", realm: "default", role: "kuke/majordomo" }] } : item);
  const withUsed = roleTargets({ defaults: both.defaults, teams: teamsAfter(teams, both.forms), connector: agent, logins: used, system });
  assert.deepEqual(sharedAfter(withUsed, draftChanges(before, withUsed), used), [{ id: workId, name: "work-max", roles: ["api/dev", "kuke/majordomo", "web/dev"] }]);
});

test("login identities of the same name in two scopes are told apart", () => {
  const at = (realm, state) => ({ connector: "agent", volume: { name: "work", realm }, login: { state }, usedBy: realm === "other" ? [{ name: "m", realm, role: "kuke/majordomo" }] : [] });
  const twins = [at("default", "empty"), at("other", "empty")];
  const pick = identity => ({ pick: `id:${identity}`, choice: { method: "login", identity } });
  const targets = rows => {
    const teams = screenTeams();
    const plan = applyDrafts({ defaults: {}, teams, connector: agent, drafts: { rows }, inheritedRoles: [] });
    return { teams: teamsAfter(teams, plan.forms), after: roleTargets({ defaults: plan.defaults, teams: teamsAfter(teams, plan.forms), connector: agent, logins: twins, system }) };
  };
  // Both teams on work@default, then web moves to work@other: Review lists the move, naming both in full.
  const { after: before } = targets({ "team:web": pick("work@default"), "team:api": pick("work@default") });
  const { teams, after } = targets({ "team:web": pick("work@other"), "team:api": pick("work@default") });
  const changes = draftChanges(before, after);
  assert.deepEqual(changes.map(item => [item.key, item.from.notation, item.to.notation]), [["role:web/dev", "work@default", "work@other"]]);
  assert.deepEqual([...targetLabels(changes.flatMap(item => [item.from, item.to])).values()].sort(), ["work@default", "work@other"]);
  // Only the roles of the same identity share it: api/dev is on the other one.
  assert.deepEqual(sharedAfter(after, changes, twins), [{ id: refKey({ name: "work", realm: "other" }), name: "work", roles: ["kuke/majordomo", "web/dev"] }]);
  assert.deepEqual(sharedAfter(after, changes), []);
  // The Overview keeps a problem per identity, each with its own Volume to log in to.
  assert.deepEqual(harnessSummary({ defaults: {}, teams, connector: agent, logins: twins, system }).problems.map(item => [item.label, item.volume.realm, item.roles]), [
    ["work@default", "default", ["api/dev"]], ["work@other", "other", ["web/dev"]],
  ]);
  // A name shown once stays a plain name.
  assert.deepEqual([...targetLabels(before.map(item => item.target)).values()], ["work"]);
});

test("choiceOptions offer following the level above, the login identities and the token methods", () => {
  assert.deepEqual(choiceOptions(logins, agent, system, { kind: "defaults" }).map(item => [item.value, item.label, item.group]), [
    [pickInherit, "Each role its own login", ""],
    [pickSystem, "default-agent-agent-state (System default) — empty", "Shared"],
    ["id:work-max@default", "work-max — logged in", "Shared"],
    ["method:key", "Token: key", "Tokens"],
  ]);
  assert.equal(choiceOptions(logins, agent, system, { kind: "role", team: "web", role: "dev" })[0].label, "Its own login (web-dev-agent-state)");
  assert.equal(choiceOptions(logins, agent, system, { kind: "team" })[0].value, pickOwn);
});

test("a host login identity is labelled, and refused for a role without spec.hostIdentity (#1878)", () => {
  const host = { connector: "agent", volume: { name: "host-agent", realm: "default" }, login: { state: "logged in" }, usedBy: [], host: true, hostPath: "/home/me/.agent" };
  const all = [...logins, host];
  const label = options => options.find(item => item.value === "id:host-agent@default");
  assert.equal(label(choiceOptions(all, agent, system, { kind: "role", team: "web", role: "dev" })).label, "host-agent (host) — logged in");
  assert.equal(label(choiceOptions(all, agent, system, { kind: "role", team: "web", role: "dev" })).disabled, undefined);
  const refused = label(choiceOptions(all, agent, system, { kind: "role", team: "web", role: "dev", hostRefusal: "Role dev does not declare spec.hostIdentity." }));
  assert.equal(refused.disabled, true);
  assert.match(refused.label, /not for this role/);
  // A standalone login identity is never refused.
  assert.equal(choiceOptions(all, agent, system, { kind: "role", team: "web", role: "dev", hostRefusal: "no" }).find(item => item.value === "id:work-max@default").disabled, undefined);
  const target = targetOf({ choice: { method: "login", identity: "host-agent@default" } }, agent, "web", "dev", all);
  assert.deepEqual([target.host, target.hostPath], [true, "/home/me/.agent"]);

  const view = (name, roles) => ({ summary: { name }, view: { roles: { items: roles }, harnesses: { items: [{ name: "agent" }] } } });
  const teams = [view("web", [{ name: "dev", hostIdentity: true }, { name: "ops" }]), view("kuke", [{ name: "majordomo", hostIdentity: true }])];
  assert.equal(hostRefusalOf(teams, "web", "dev", agent), "");
  assert.equal(hostRefusalOf(teams, "web", "ops", agent), "Role ops does not declare spec.hostIdentity, so it cannot use a host login identity.");
  assert.match(hostRefusalOf(teams, "web", "", agent), /^Role ops does not/);
  assert.equal(hostRefusalOf(teams, "kuke", "", agent), "");
  assert.equal(hostRefusalOf(teams, "missing", "", agent), "");
  // A role on another harness does not count.
  assert.equal(hostRefusalOf([view("web", [{ name: "ops", harness: "other" }])], "web", "", agent), "");
});
