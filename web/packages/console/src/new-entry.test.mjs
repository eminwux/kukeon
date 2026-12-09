import assert from "node:assert/strict";
import test from "node:test";
import { agentPayload, cellNameError, commonImages, configTarget, createdBy, defaultCommand, defaultTarget, lacksGit, initialTarget, manualSeed, nextName, optionCount, pickedSources, optionSummary, realmImages, resolveTeamAgent, samePicks, shellPrefix, shellRequest, teamAgentTree, toggleSource } from "./new-entry.mjs";

test("nextName takes the lowest unused number of its prefix", () => {
  assert.equal(nextName("claude", []), "claude-1");
  assert.equal(nextName("claude", ["claude-1", "claude-2"]), "claude-3");
  // A gap is filled first.
  assert.equal(nextName("claude", ["claude-1", "claude-3"]), "claude-2");
  // Other prefixes, the bare prefix and other spellings of a number do not count.
  assert.equal(nextName("claude", ["codex-1", "claude", "claude-01", "my-claude-1", "Claude agent", ""]), "claude-1");
});

test("the common images are the six of #1854, each with its command", () => {
  assert.deepEqual(commonImages.map(({ label, image, command }) => [label, image, command]), [
    ["Debian (slim)", "docker.io/library/debian:stable-slim", "/bin/bash"],
    ["Ubuntu", "docker.io/library/ubuntu:latest", "/bin/bash"],
    ["Alpine", "docker.io/library/alpine:latest", "/bin/sh"],
    ["BusyBox", "docker.io/library/busybox:latest", "/bin/sh"],
    ["Fedora", "docker.io/library/fedora:latest", "/bin/bash"],
    ["Kali", "docker.io/kalilinux/kali-rolling:latest", "/bin/bash"],
  ]);
  for (const { image, command } of commonImages) assert.equal(defaultCommand(image), command);
  assert.equal(defaultCommand("docker.io/library/nginx:latest"), "");
});

test("the common-image list records which images have no git (#1917)", () => {
  assert.deepEqual(commonImages.filter(item => item.git === false).map(item => item.label), ["Debian (slim)", "Alpine", "BusyBox"]);
  for (const { image, git } of commonImages) assert.equal(lacksGit(image), git === false);
  assert.equal(lacksGit(" docker.io/library/alpine:latest "), true);
  // An image the list does not know is not known to lack git.
  for (const image of ["docker.io/library/nginx:latest", "", undefined]) assert.equal(lacksGit(image), false);
});

test("shellPrefix is a valid cell name for every reference", () => {
  assert.deepEqual(commonImages.map(item => shellPrefix(item.image)), ["debian", "ubuntu", "alpine", "busybox", "fedora", "kali"]);
  // Not the common reference: the last segment, without tag or digest.
  assert.equal(shellPrefix("docker.io/kalilinux/kali-rolling:2026.1"), "kali-rolling");
  assert.equal(shellPrefix("localhost:5000/tools"), "tools");
  assert.equal(shellPrefix("ghcr.io/acme/app:v1@sha256:0123abcd"), "app");
  assert.equal(shellPrefix("alpine"), "alpine");
  // Characters an image may have and a cell name may not.
  assert.equal(shellPrefix("ghcr.io/acme/my_app.web:1"), "my-app-web");
  assert.equal(shellPrefix(""), "shell");
  for (const image of ["a__b", "x.y", "ghcr.io/a/_b_", "", "@sha256:00"]) assert.equal(cellNameError(nextName(shellPrefix(image), [])), "", image);
});

test("cellNameError follows the daemon's cell name rule", () => {
  for (const name of ["", "  ", "a", "debian-1", "1a", "a--b"]) assert.equal(cellNameError(name), "", name);
  for (const name of ["my shell", "Debian", "a_b", "a.b", "-a", "a-", "a/b"]) assert.notEqual(cellNameError(name), "", name);
});

test("realmImages lists declared images, then the stored ones not declared", () => {
  const declared = [
    { name: "base", ref: "ghcr.io/acme/base:1", digest: "sha256:1" },
    { name: "tools", ref: "kukeon.internal/dev/tools:latest", built: true },
    { name: "remote", ref: "ghcr.io/acme/remote:1" },
  ];
  assert.deepEqual(realmImages(declared, [{ name: "z:1" }, { name: "ghcr.io/acme/base:1" }, { name: "a:1" }]), [
    { image: "ghcr.io/acme/base:1", label: "base — ghcr.io/acme/base:1", disabled: false },
    // Not built: kukeond never pulls it. A declared reference that is not stored is pulled.
    { image: "kukeon.internal/dev/tools:latest", label: "tools — kukeon.internal/dev/tools:latest (not built yet)", disabled: true },
    { image: "ghcr.io/acme/remote:1", label: "remote — ghcr.io/acme/remote:1", disabled: false },
    { image: "a:1", label: "a:1", disabled: false },
    { image: "z:1", label: "z:1", disabled: false },
  ]);
  assert.deepEqual(realmImages(undefined, undefined), []);
});

const config = (name, team, role, harness, labels = {}, scope = {}) => ({
  metadata: { name, realm: "default", ...scope, labels: { ...(team ? { "kukeon.io/team": team } : {}), ...(role ? { "kukeon.io/role": role } : {}), ...(harness ? { "kukeon.io/harness": harness } : {}), ...labels } },
});
const teamConfigs = [
  config("web-dev-codex", "web", "dev", "codex"),
  config("web-dev-claude", "web", "dev", "claude"),
  config("web-pm-claude", "web", "pm", "claude"),
  config("api-dev-claude", "api", "dev", "claude"),
];
const shape = tree => tree.map(({ team, roles }) => [team, roles.map(({ role, harnesses }) => [role, harnesses.map(item => [item.harness, item.config.metadata.name])])]);

test("teamAgentTree groups Configs by team, role and harness", () => {
  assert.deepEqual(shape(teamAgentTree(teamConfigs)), [
    ["api", [["dev", [["claude", "api-dev-claude"]]]]],
    ["web", [["dev", [["claude", "web-dev-claude"], ["codex", "web-dev-codex"]]], ["pm", [["claude", "web-pm-claude"]]]]],
  ]);
  assert.deepEqual(teamAgentTree(undefined), []);
});

test("teamAgentTree leaves out tasks, templates, the default team and Configs missing a label", () => {
  assert.deepEqual(teamAgentTree([
    config("web-dev-claude-nightly", "web", "dev", "claude", { "kukeon.io/task": "nightly" }),
    config("web-template", "web", "dev", "claude", { "kukeon.io/template": "true" }),
    config("default-agent-claude", "default", "agent", "claude"),
    config("no-team", "", "dev", "claude"),
    config("no-role", "web", "", "claude"),
    config("no-harness", "web", "dev", ""),
    { metadata: { name: "no-labels", realm: "default" } },
  ]), []);
});

test("teamAgentTree keeps one Config per team, role and harness, whatever the catalog order", () => {
  const twins = [config("b", "web", "dev", "claude"), config("a", "web", "dev", "claude")];
  for (const list of [twins, [...twins].reverse()]) assert.deepEqual(shape(teamAgentTree(list)), [["web", [["dev", [["claude", "a"]]]]]]);
});

test("resolveTeamAgent narrows to one Config and preselects a single choice", () => {
  const tree = teamAgentTree(teamConfigs);
  const resolve = (team = "", role = "", harness = "") => {
    const found = resolveTeamAgent(tree, { team, role, harness });
    return [found.team, found.role, found.harness, found.config?.metadata.name];
  };
  assert.deepEqual(resolve(), ["", "", "", undefined]);
  assert.deepEqual(resolve("web"), ["web", "", "", undefined]);
  assert.deepEqual(resolve("web", "dev"), ["web", "dev", "", undefined]);
  assert.deepEqual(resolve("web", "dev", "codex"), ["web", "dev", "codex", "web-dev-codex"]);
  // A role with one harness has it preselected, also over a pick made for another role.
  assert.deepEqual(resolve("web", "pm"), ["web", "pm", "claude", "web-pm-claude"]);
  assert.deepEqual(resolve("web", "pm", "codex"), ["web", "pm", "claude", "web-pm-claude"]);
  assert.deepEqual(resolve("api"), ["api", "dev", "claude", "api-dev-claude"]);
});

const rows = (...scopes) => [1, 2, 3].map(depth => scopes.filter(scope => scope.length === depth).map(scope => ({ scope, doc: { metadata: { name: scope.at(-1) } } })));

test("initialTarget and configTarget start where the From Config form does", () => {
  assert.equal(initialTarget("own", ["default"]), "own");
  assert.equal(initialTarget("", ["a", "default"]), "default");
  assert.equal(initialTarget(undefined, ["a", "b"]), "a");
  assert.equal(initialTarget("", []), "default");
  const inventory = rows(["prod"], ["prod", "shared"], ["prod", "shared", "services"], ["dev"], ["dev", "default"], ["dev", "default", "x"]);
  assert.deepEqual(configTarget({ realm: "prod" }, inventory), { realm: "prod", space: "shared", stack: "services" });
  assert.deepEqual(configTarget({ realm: "prod", space: "s", stack: "k" }, inventory), { realm: "prod", space: "s", stack: "k" });
  assert.deepEqual(configTarget({}, rows()), { realm: "default", space: "default", stack: "default" });
});

test("optionCount counts what differs from the Config's defaults and optionSummary says it", () => {
  assert.equal(optionCount({}), 0);
  assert.equal(optionSummary(optionCount({})), "Defaults");
  assert.equal(optionCount({ picked: 2, env: 3, ignoreDiskPressure: true, cleanSkills: true, target: true }), 8);
  // Unset flags and an unmoved target do not count.
  assert.equal(optionCount({ picked: 0, env: 1, ignoreDiskPressure: false, cleanSkills: false, target: false }), 1);
  assert.equal(optionSummary(1), "1 override");
  assert.equal(optionSummary(2), "2 overrides");
});

test("defaultTarget prefers default at each level, else the first", () => {
  assert.deepEqual(defaultTarget(rows(["a"], ["default"], ["default", "x"], ["default", "default"], ["default", "default", "k"])), { realm: "default", space: "default", stack: "k" });
  assert.deepEqual(defaultTarget(rows(["a"], ["b", "default"], ["a", "s"])), { realm: "a", space: "s", stack: "" });
  assert.deepEqual(defaultTarget(rows(["a"])), { realm: "a", space: "", stack: "" });
  assert.equal(defaultTarget(rows()), undefined);
});

test("shellRequest is the Config and first cell of a Shell, with its request ID (#1917)", () => {
  const base = { image: "alpine", command: "/bin/sh", name: "alpine-1", realm: "r", space: "s", stack: "k", request: "1a2b" };
  assert.deepEqual(shellRequest(base), { image: "alpine", command: "/bin/sh", name: "alpine-1", realm: "r", space: "s", stack: "k", createRequest: "1a2b" });
  // Sources only when picked; a project only when it is one of them.
  assert.deepEqual(shellRequest({ ...base, sources: ["sbsh", "agents"], project: "agents" }),
    { image: "alpine", command: "/bin/sh", name: "alpine-1", realm: "r", space: "s", stack: "k", createRequest: "1a2b", sources: ["sbsh", "agents"], project: "agents" });
  assert.equal("project" in shellRequest({ ...base, sources: ["sbsh"], project: "agents" }), false);
  assert.equal("sources" in shellRequest({ ...base, sources: [], project: "" }), false);
});

test("createdBy takes only a cell with the request's ID", () => {
  const cell = annotations => ({ metadata: { name: "alpine-1", annotations } });
  assert.equal(createdBy(cell({ "kukeon.io/create-request": "1a2b" }), "1a2b"), true);
  for (const other of [cell({ "kukeon.io/create-request": "3c4d" }), cell({}), cell(undefined), undefined]) assert.equal(createdBy(other, "1a2b"), false);
  // Without an ID no cell matches, not even one without the annotation.
  for (const request of ["", undefined]) assert.equal(createdBy(cell({ "kukeon.io/create-request": request }), request), false);
});

test("manualSeed reads an object of strings only", () => {
  assert.deepEqual(manualSeed('{"image":"alpine","command":"/bin/sh","name":"alpine-1"}'), { image: "alpine", command: "/bin/sh", name: "alpine-1" });
  assert.deepEqual(manualSeed('{"image":"alpine","other":1}'), { image: "alpine", command: "", name: "" });
  for (const raw of [null, undefined, "", "{", "null", "[]", '"x"', '{"image":1}']) assert.equal(manualSeed(raw), undefined, String(raw));
});

test("pickedSources keeps stored picks once, in order, and a picked project", () => {
  const stored = [{ name: "sbsh" }, { name: "agents" }, { name: "kukeon" }];
  assert.deepEqual(pickedSources(["agents", "sbsh", "agents"], "sbsh", stored), { sources: ["agents", "sbsh"], project: "sbsh" });
  // A Source no longer stored drops out, and with it the project.
  assert.deepEqual(pickedSources(["gone", "kukeon"], "gone", stored), { sources: ["kukeon"], project: "" });
  assert.deepEqual(pickedSources(undefined, undefined, undefined), { sources: [], project: "" });
});

test("samePicks compares the picked Sources in order and the project", () => {
  assert.equal(samePicks({ sources: ["sbsh", "agents"], project: "sbsh" }, { sources: ["sbsh", "agents"], project: "sbsh" }), true);
  assert.equal(samePicks({ sources: [], project: "" }, undefined), true);
  assert.equal(samePicks({ sources: ["sbsh", "agents"], project: "" }, { sources: ["agents", "sbsh"], project: "" }), false);
  // A Source deleted since it was picked: the stored answers still name it.
  const stored = [{ name: "kukeon" }];
  assert.equal(samePicks(pickedSources(["gone", "kukeon"], "gone", stored), { sources: ["gone", "kukeon"], project: "gone" }), false);
  assert.equal(samePicks({ sources: ["sbsh"], project: "sbsh" }, { sources: ["sbsh"], project: "" }), false);
});

test("toggleSource adds and removes a pick, and removing the project unmarks it", () => {
  assert.deepEqual(toggleSource([], "", "sbsh"), { sources: ["sbsh"], project: "" });
  assert.deepEqual(toggleSource(["sbsh", "agents"], "sbsh", "agents"), { sources: ["sbsh"], project: "sbsh" });
  assert.deepEqual(toggleSource(["sbsh", "agents"], "sbsh", "sbsh"), { sources: ["agents"], project: "" });
});

test("agentPayload sends sources and a project only when picked", () => {
  assert.deepEqual(agentPayload({ harness: "claude", displayName: "claude-1" }), { harness: "claude", displayName: "claude-1" });
  assert.deepEqual(agentPayload({ harness: "claude", displayName: "a", sources: ["sbsh", "agents"], project: "sbsh" }),
    { harness: "claude", displayName: "a", sources: ["sbsh", "agents"], project: "sbsh" });
  assert.deepEqual(agentPayload({ harness: "claude", displayName: "a", sources: ["sbsh"], project: "agents" }),
    { harness: "claude", displayName: "a", sources: ["sbsh"] });
});

test("agentPayload sends a login pick only when there is one (#2008)", () => {
  const pick = { claude: { name: "host-claude", realm: "default" } };
  assert.deepEqual(agentPayload({ harness: "claude", displayName: "claude-1", connectors: pick }), { harness: "claude", displayName: "claude-1", connectors: pick });
  assert.deepEqual(agentPayload({ harness: "claude", displayName: "claude-1", connectors: {} }), { harness: "claude", displayName: "claude-1" });
  assert.deepEqual(agentPayload({ harness: "claude", displayName: "claude-1", connectors: undefined }), { harness: "claude", displayName: "claude-1" });
});
