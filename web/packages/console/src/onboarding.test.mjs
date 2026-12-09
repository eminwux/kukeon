import assert from "node:assert/strict";
import test from "node:test";
import {
  checklist, configLogin, firstRun, harnessState, loginOutcome, loginSessionEnded, nextStep, connectorSetUp, gitConnectors, gitIdentityConnector, harnessConnector, harnessConnectors, harnessLoggedIn, hasAgentCell, hostChoiceSummary, hostLoginFor, kukeonLogin, templateReady, usesHostLogin,
  kindOptional, kindRecommended, kindRequired, notSetUpText, progress, recommendedFor, requiredOpen, stepAgent, stepGit, stepInitialize, stepLogin, stepMajordomo, stepState, teamsInitialized, templateLogins,
} from "./onboarding.mjs";

// Test-only connectors, as in connectors.test.mjs: the checklist must read
// them from the catalog alone. `demo` and `other` are harness connectors,
// `repo` is delivered by git, and `forge`'s token can also serve git.
const demo = {
  name: "demo", title: "Demo", description: "How a demo harness authenticates.", harness: "demo", scopes: ["realm"], secretTypes: ["opaque"], fields: [],
  methods: [{ name: "login", component: "demo-login", delivery: "stateVolume", default: true }, { name: "key", component: "demo-key", delivery: "env", slot: "demo-key", envName: "DEMO_KEY" }],
};
const other = { name: "other", title: "Other", description: "How another harness authenticates.", harness: "other", scopes: ["realm"], secretTypes: ["opaque"], fields: [], methods: [{ name: "login", component: "other-login", delivery: "stateVolume", default: true }] };
const repo = { name: "repo", title: "Repo", description: "The identity a cell clones and signs with.", delivery: "git", optional: true, scopes: ["realm"], secretTypes: ["ssh-key"], fields: [], methods: [] };
const forge = {
  name: "forge", title: "ForgeHub", description: "ForgeHub API access for the fh CLI.", scopes: ["realm"], secretTypes: ["opaque"], fields: [],
  methods: [{ name: "token", component: "forge", delivery: "env", slot: "forge-token", envName: "FH_TOKEN", default: true }],
  tokenForGit: { connector: "repo", hosts: ["forge.test"], username: "x-access-token", name: "forge-git", tokenName: "forge-token" },
};
const plain = { name: "plain", title: "Plain", description: "A test-only connector.", scopes: ["realm"], secretTypes: ["opaque"], fields: [], methods: [{ name: "token", component: "plain", delivery: "env", slot: "plain", envName: "PLAIN", default: true }] };
const connectors = [demo, other, repo, forge, plain];

const secret = (name, connector) => ({ metadata: { name, realm: "default" }, spec: { connector, type: "opaque" } });
const login = (connector, name, state, { exists = true, usedBy = [], session } = {}) => ({
  connector, method: "login", volume: { name, realm: "default", space: "default", stack: "default" }, exists, tagged: exists,
  ...(state ? { login: { state } } : {}), usedBy, ...(session ? { session } : {}),
});
const systemTeams = [{ name: "kuke" }, { name: "default" }];
// The agent templates of demo and other, and the login identity each uses.
const templates = [{ harness: "demo", name: "default-agent-demo", realm: "default", exists: true }, { harness: "other", name: "default-agent-other", realm: "default", exists: true }];
const templateLogin = (connector, state, extra = {}) => login(connector, `default-agent-${connector}`, state, { usedBy: [{ name: `default-agent-${connector}`, realm: "default" }], ...extra });
const config = (name, annotations) => ({ metadata: { name, realm: "default", space: "default", stack: "default", ...(annotations ? { annotations } : {}) } });
const cell = (name, { provenance, label, realm = "default" } = {}) => ({
  scope: [realm, "default", "default", name],
  doc: { metadata: { name, ...(label ? { labels: { "kukeon.io/config": label } } : {}) }, spec: provenance ? { provenance: { bindingKind: "config", bindingRef: provenance } } : {} },
});
const step = (items, id) => items.find(item => item.id === id);

test("a fresh host has every step open, titled from the connector catalog", () => {
  const items = checklist({ teams: [], connectors, secrets: [], logins: [], cells: [], configs: [] });
  assert.deepEqual(items.map(item => item.id), [stepInitialize, stepLogin, stepGit, stepMajordomo, stepAgent]);
  assert.deepEqual(items.map(item => item.done), [false, false, false, false, false]);
  assert.deepEqual(items.map(item => item.kind), [kindRequired, kindRequired, kindRecommended, kindOptional, kindRequired]);
  assert.equal(step(items, stepLogin).title, "Log in to Demo or Other");
  assert.equal(step(items, stepGit).title, "Set up Repo and ForgeHub");
  assert.deepEqual(items.map(stepState), ["To do", "To do", "Recommended", "Optional", "To do"]);
  // Nothing loaded yet reads the same, with titles that name no connector.
  const empty = checklist();
  assert.deepEqual(empty.map(item => item.done), [false, false, false, false, false]);
  assert.equal(step(empty, stepLogin).title, "Log in to a harness");
  assert.equal(step(empty, stepGit).title, "Set up git");
});

test("Initialize is done only with both system teams", () => {
  assert.equal(teamsInitialized(undefined), false);
  assert.equal(teamsInitialized([{ name: "kuke" }]), false);
  assert.equal(teamsInitialized([{ name: "default" }, { name: "proj" }]), false);
  assert.equal(teamsInitialized([{ name: "proj" }, ...systemTeams]), true);
  assert.equal(step(checklist({ teams: systemTeams }), stepInitialize).done, true);
});

test("Log in is done only when an agent template can use a confirmed login or token", () => {
  const done = input => step(checklist({ connectors, templates, ...input }), stepLogin).done;
  assert.equal(done({ secrets: [], logins: [templateLogin("demo", "empty")] }), false);
  assert.equal(done({ secrets: [], logins: [templateLogin("demo", "logged in")] }), true);
  assert.equal(done({ secrets: [], logins: [templateLogin("other", "logged in")] }), true);
  // A login identity no template uses does not count (#1878).
  assert.equal(done({ secrets: [], logins: [templateLogin("demo", "empty"), login("demo", "spare", "logged in")] }), false);
  // A token counts only for a template that uses a token method, which has no login identity.
  assert.equal(done({ secrets: [secret("demo-key", "demo")], logins: [templateLogin("demo", "empty")] }), false);
  assert.equal(done({ secrets: [secret("demo-key", "demo")], logins: [] }), true);
  // Unknown is not logged in.
  assert.equal(done({ secrets: [], logins: [templateLogin("demo", "unknown")] }), false);
  // Without a template, or before the login identities load, nothing counts.
  assert.equal(done({ templates: [], secrets: [secret("demo-key", "demo")], logins: [login("demo", "x", "logged in")] }), false);
  assert.equal(done({ secrets: [secret("demo-key", "demo")], logins: undefined }), false);
  // A login or a token of a connector no harness uses does not count.
  assert.equal(done({ secrets: [secret("plain-token", "plain")], logins: [login("plain", "x", "logged in")] }), false);
  assert.deepEqual(harnessConnectors(connectors).map(item => item.name), ["demo", "other"]);
  assert.equal(harnessConnector(connectors, "other"), other);
  assert.equal(harnessConnector(connectors, ""), undefined);
  assert.equal(harnessLoggedIn(undefined, [], []), false);
  assert.equal(templateReady(undefined, []), false);
});

test("git is done by an identity of the git connector or of a connector whose token serves git", () => {
  const done = secrets => step(checklist({ connectors, secrets }), stepGit).done;
  assert.equal(done([]), false);
  assert.equal(done([secret("plain-token", "plain")]), false);
  assert.equal(done([secret("key", "repo")]), true);
  assert.equal(done([secret("forge-token", "forge")]), true);
  assert.deepEqual(gitConnectors(connectors).map(item => item.name), ["repo", "forge"]);
  assert.equal(gitIdentityConnector(connectors), repo);
  assert.equal(gitIdentityConnector([forge]), undefined);
});

test("majordomo is done once a majordomo cell exists", () => {
  assert.equal(step(checklist({ majordomoCells: 0 }), stepMajordomo).done, false);
  assert.equal(step(checklist({ majordomoCells: 2 }), stepMajordomo).done, true);
});

test("the first agent is a cell of a Config copied from an agent template", () => {
  const copy = config("agent-1a2b", { "kukeon.io/agent-template": "default-agent-demo" });
  const configs = [config("default-agent-demo"), config("kuke-majordomo-demo"), copy];
  assert.equal(hasAgentCell([], configs), false);
  // A cell of the template itself, of majordomo, or hand-built is not an agent.
  assert.equal(hasAgentCell([cell("t", { label: "default-agent-demo" }), cell("m", { label: "kuke-majordomo-demo" }), cell("plain")], configs), false);
  assert.equal(hasAgentCell([cell("a", { provenance: { name: "agent-1a2b", realm: "default", space: "default", stack: "default" } })], configs), true);
  assert.equal(hasAgentCell([cell("a", { label: "agent-1a2b" })], configs), true);
  // The label names a Config of the cell's own realm only.
  assert.equal(hasAgentCell([cell("a", { label: "agent-1a2b", realm: "elsewhere" })], configs), false);
  assert.equal(hasAgentCell([cell("a", { label: "agent-1a2b" })], undefined), false);
  assert.equal(step(checklist({ cells: [cell("a", { label: "agent-1a2b" })], configs }), stepAgent).done, true);
});

test("recommended and optional steps never keep the checklist open", () => {
  const input = { teams: systemTeams, connectors, templates, secrets: [], logins: [templateLogin("demo", "logged in")], configs: [config("agent-1", { "kukeon.io/agent-template": "default-agent-demo" })], cells: [cell("a", { label: "agent-1" })] };
  const items = checklist(input);
  assert.deepEqual(requiredOpen(items), []);
  assert.deepEqual(progress(items), { done: 3, total: 3 });
  assert.deepEqual([step(items, stepGit).done, step(items, stepMajordomo).done], [false, false]);
  assert.deepEqual([stepState(step(items, stepGit)), stepState(step(items, stepMajordomo)), stepState(step(items, stepAgent))], ["Recommended", "Optional", "Done"]);
  // One required step open keeps it open.
  const open = checklist({ ...input, cells: [] });
  assert.deepEqual(requiredOpen(open).map(item => item.id), [stepAgent]);
  assert.deepEqual(progress(open), { done: 2, total: 3 });
});

test("a connector without identities is not set up, worded from its description", () => {
  assert.equal(connectorSetUp(demo, [], []), false);
  // A team state volume no cell created yet, and one nobody logged in to, are not identities.
  assert.equal(connectorSetUp(demo, [], [login("demo", "agent-demo", "", { exists: false })]), false);
  assert.equal(connectorSetUp(demo, [], [login("demo", "agent-demo", "empty")]), false);
  assert.equal(connectorSetUp(demo, [], [login("demo", "agent-demo", "logged in")]), true);
  // A login identity whose connector declares no marker has an unknown state: it exists.
  assert.equal(connectorSetUp(demo, [], [login("demo", "agent-demo", "")]), true);
  assert.equal(connectorSetUp(demo, [secret("demo-key", "demo")], []), true);
  assert.equal(connectorSetUp(repo, [secret("demo-key", "demo")], []), false);
  assert.equal(connectorSetUp(undefined, [], []), false);
  assert.equal(recommendedFor("How a demo harness authenticates."), "how a demo harness authenticates");
  assert.equal(recommendedFor("The identity a cell clones and signs with."), "the identity a cell clones and signs with");
  assert.equal(recommendedFor("ForgeHub API access for the fh CLI."), "ForgeHub API access for the fh CLI");
  assert.equal(recommendedFor("A test-only connector."), "a test-only connector");
  assert.equal(recommendedFor(undefined), "");
  assert.equal(notSetUpText(repo), "Not set up — recommended for the identity a cell clones and signs with.");
  assert.equal(notSetUpText({}), "Not set up — recommended.");
});

test("a Config's login identity is the one that names it", () => {
  const logins = [
    login("demo", "kuke-majordomo-demo", "empty", { usedBy: [{ name: "kuke-majordomo-demo", realm: "default" }] }),
    login("demo", "default-agent-demo", "logged in", { usedBy: [{ name: "default-agent-demo", realm: "default" }, { name: "agent-1", realm: "default" }] }),
    login("other", "default-agent-other", "empty", { exists: false, usedBy: [{ name: "default-agent-other", realm: "default" }] }),
  ];
  assert.equal(configLogin(logins, demo, { name: "kuke-majordomo-demo", realm: "default" }).volume.name, "kuke-majordomo-demo");
  assert.equal(configLogin(logins, demo, { name: "agent-1" }).volume.name, "default-agent-demo");
  assert.equal(configLogin(logins, demo, { name: "agent-1", realm: "elsewhere" }), undefined);
  assert.equal(configLogin(logins, other, { name: "default-agent-demo" }), undefined);
  assert.equal(configLogin(logins, demo, undefined), undefined);
  const templates = [{ harness: "demo", name: "default-agent-demo", realm: "default", exists: true }, { harness: "other", name: "default-agent-other", realm: "default", exists: false }];
  const pairs = templateLogins([demo, other, repo], logins, templates);
  assert.deepEqual(pairs.map(pair => [pair.connector.name, pair.login?.volume.name, pair.login?.state, pair.template?.name]), [["demo", "default-agent-demo", "logged in", "default-agent-demo"], ["other", undefined, undefined, undefined]]);
  // Before Initialize there is no template, so no login to reach.
  assert.deepEqual(templateLogins([demo], [], []).map(pair => pair.login), [undefined]);
});

test("firstRun holds until Initialize is done, whether or not a harness is logged in", () => {
  const items = done => checklist({ teams: done.init ? systemTeams : [], connectors, templates, secrets: [], logins: done.login ? [templateLogin("demo", "logged in")] : [] });
  assert.equal(firstRun(items({})), true);
  assert.equal(firstRun(items({ init: true })), false);
  assert.equal(firstRun(items({ login: true })), true);
  assert.equal(firstRun(items({ init: true, login: true })), false);
  // A token does not end it either: only Initialize does.
  assert.equal(firstRun(checklist({ teams: [], connectors, templates, secrets: [secret("demo-key", "demo")], logins: [] })), true);
  assert.equal(firstRun(undefined), true);
});

test("nextStep is the first open required or recommended step", () => {
  assert.equal(nextStep(checklist({ teams: [], connectors })), stepInitialize);
  assert.equal(nextStep(checklist({ teams: systemTeams, connectors, secrets: [], logins: [] })), stepLogin);
  assert.equal(nextStep(checklist({ teams: systemTeams, connectors, templates, secrets: [], logins: [templateLogin("demo", "logged in")] })), stepGit);
  // The optional majordomo step is skipped: the agent step is next once git is set up.
  assert.equal(nextStep(checklist({ teams: systemTeams, connectors, templates, secrets: [secret("repo-key", "repo")], logins: [templateLogin("demo", "logged in")] })), stepAgent);
  assert.equal(nextStep([]), "");
});

test("loginSessionEnded waits until the cell was seen", () => {
  assert.equal(loginSessionEnded({ seen: false, found: false }), false);
  assert.equal(loginSessionEnded({ seen: true, found: true, state: "Pending" }), false);
  assert.equal(loginSessionEnded({ seen: true, found: true, state: "Ready" }), false);
  assert.equal(loginSessionEnded({ seen: true, found: true, state: "Stopped" }), true);
  assert.equal(loginSessionEnded({ seen: true, found: true, state: "Exited" }), true);
  assert.equal(loginSessionEnded({ seen: true, found: false }), true);
  assert.equal(loginSessionEnded(), false);
});

test("loginOutcome reads the identity a login session left", () => {
  const volume = { name: "demo", realm: "default", space: "default", stack: "default" };
  assert.deepEqual(loginOutcome([login("demo", "demo", "logged in")], "demo", volume), { kind: "logged-in", message: "" });
  assert.deepEqual(loginOutcome([login("demo", "demo", "empty")], "demo", volume), { kind: "empty", message: "" });
  assert.deepEqual(loginOutcome([{ ...login("demo", "demo", "empty"), startError: "image pull failed" }], "demo", volume), { kind: "failed", message: "image pull failed" });
  assert.deepEqual(loginOutcome([login("other", "demo", "logged in")], "demo", volume), { kind: "empty", message: "" });
  assert.deepEqual(loginOutcome(undefined, "demo", volume), { kind: "empty", message: "" });
});

test("harnessState tells each harness of the Log in step apart by what its template uses", () => {
  const template = templates[0];
  assert.equal(harnessState(demo, [], { state: "logged in", exists: true }, template), "logged-in");
  assert.equal(harnessState(demo, [], { state: "empty", exists: true }, template), "none");
  assert.equal(harnessState(demo, [], { state: "unknown", exists: true }, template), "unknown");
  assert.equal(harnessState(demo, [], { state: "", exists: false }, template), "none");
  // A token counts for a template with no login identity: one that uses a token method.
  assert.equal(harnessState(demo, [secret("demo-key", "demo")], undefined, template), "token");
  assert.equal(harnessState(demo, [secret("demo-key", "demo")], { state: "empty", exists: true }, template), "none");
  assert.equal(harnessState(demo, [secret("demo-key", "demo")], undefined, undefined), "none");
  assert.equal(harnessState(other, [secret("demo-key", "demo")], undefined, templates[1]), "none");
  assert.equal(harnessState(undefined, [], undefined, template), "none");
});

test("hostLoginFor finds the login this host keeps for a harness, and usesHostLogin a template on it (#1878)", () => {
  const found = { connector: "demo", harness: "demo", identity: "host-demo", found: true, path: "/home/me/.demo", login: "a demo login" };
  const hostLogins = [found, { connector: "other", harness: "other", identity: "host-other", found: false, reason: "missing" }];
  assert.equal(hostLoginFor(hostLogins, demo), found);
  assert.equal(hostLoginFor(hostLogins, other), undefined);
  assert.equal(hostLoginFor(undefined, demo), undefined);
  const entry = (state, host = false) => ({ connector: demo, template: templates[0], login: { ...templateLogin("demo", state), ...(host ? { host: true, hostPath: found.path } : {}) } });
  assert.equal(usesHostLogin(entry("logged in")), false);
  assert.equal(usesHostLogin(entry("logged in", true)), true);
});

test("hostChoiceSummary words what a choice did to each team", () => {
  const partly = hostChoiceSummary({ teams: [{ team: "default", config: "default-agent-demo", state: "changed" }, { team: "kuke", config: "kuke-majordomo-demo", state: "failed", detail: "apply failed" }], error: "host login choice not applied" });
  assert.deepEqual(partly, { lines: ["default-agent-demo: changed", "kuke-majordomo-demo: not changed — apply failed"], failed: true, changed: true });
  const again = hostChoiceSummary({ teams: [{ team: "default", config: "default-agent-demo", state: "unchanged" }, { team: "kuke", config: "kuke-majordomo-demo", state: "skipped", detail: "not stored" }] });
  assert.deepEqual(again, { lines: ["default-agent-demo: already set", "kuke-majordomo-demo: skipped — not stored"], failed: false, changed: false });
  assert.deepEqual(hostChoiceSummary(undefined), { lines: [], failed: false, changed: false });
});

test("kukeonLogin is the agent template's own login, at the template's scope (#2008)", () => {
  const demo = { name: "demo", title: "Demo" };
  const template = { harness: "demo", name: "default-agent-demo", realm: "default", space: "default", stack: "default", exists: true };
  const volume = { name: "default-agent-demo-state", realm: "default", space: "default", stack: "default" };
  const listed = { connector: "demo", method: "login", volume, login: { state: "logged in" }, usedBy: [] };
  const other = { connector: "demo", method: "login", volume: { ...volume, name: "kuke-majordomo-demo-state" }, login: { state: "empty" }, usedBy: [] };
  const got = kukeonLogin({ connector: demo, template }, [other, listed]);
  assert.deepEqual(got.volume, volume);
  assert.equal(got.identity.volume.name, "default-agent-demo-state");
  // Not listed yet: the ref still names it, with no identity.
  assert.deepEqual(kukeonLogin({ connector: demo, template }, [other]), { volume, identity: undefined });
  // A stack is kept only under a space.
  assert.deepEqual(kukeonLogin({ connector: demo, template: { ...template, space: "", stack: "x" } }, []).volume, { name: "default-agent-demo-state", realm: "default" });
  // No stored template, no kukeon login.
  assert.equal(kukeonLogin({ connector: demo, template: { ...template, exists: false } }, [listed]), undefined);
  assert.equal(kukeonLogin({ connector: demo }, [listed]), undefined);
  assert.equal(kukeonLogin(undefined, [listed]), undefined);
});
