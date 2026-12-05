import assert from "node:assert/strict";
import test from "node:test";
import { applySources, blueprintSources, cleanEntry, configDocument, entryTarget, projectIndex, resolveText, roleSourceIndex, sourceFromStored, sourcesRoot, uniqueName, withIdentity, withRevision } from "./config-sources.mjs";

// A harness Blueprint as kuke team renders it (#1910): one container with a sources list under HOME.
const harness = {
  spec: {
    parameters: [{ name: "HOME", default: "/home/user" }, { name: "ROLE_SOURCE_DIR", type: "path", required: true }, { name: "INITIAL_PATH", default: "/home/user" }, { name: "PROJECT_DIR", default: "/home/user/project" }],
    cell: { containers: [{ id: "root" }, { id: "agent", sources: { root: "${HOME}" } }] },
  },
};
const sources = blueprintSources(harness);
const values = { ROLE_SOURCE_DIR: "/home/user/agents" };
const entries = [
  { name: "agents", url: "git@github.com:example/agents", branch: "main", required: true },
  { name: "project", url: "https://github.com/example/kukeon", ref: "v1.2.0", target: "/home/user/kukeon" },
  { name: "docs", url: "https://github.com/example/docs", target: "work/docs" },
];

test("a Blueprint declares a sources list only through a container's sources", () => {
  assert.deepEqual(sources && { root: sources.root, roleSource: sources.roleSource, project: sources.project, initialPath: sources.initialPath }, { root: "${HOME}", roleSource: true, project: true, initialPath: true });
  assert.equal(blueprintSources({ spec: { cell: { containers: [{ id: "root", repos: [{ name: "x" }] }] } } }), null);
  assert.equal(blueprintSources(undefined), null);
});

test("the root and the targets resolve as kukeond places them", () => {
  const root = sourcesRoot(sources, values);
  assert.equal(root, "/home/user");
  assert.deepEqual(entries.map(entry => entryTarget(root, entry)), ["/home/user/agents", "/home/user/kukeon", "/home/user/work/docs"]);
  assert.equal(entryTarget("", { name: "x" }), "");
  assert.equal(entryTarget("", { name: "x", target: "/a/../b/" }), "/b");
  assert.equal(resolveText("${MISSING}/x", {}, {}), "");
  assert.equal(sourcesRoot(sources, { HOME: "/root" }), "/root");
});

test("the role source is the entry that holds ROLE_SOURCE_DIR", () => {
  assert.equal(roleSourceIndex(sources, values, entries), 0);
  assert.equal(roleSourceIndex(sources, { ROLE_SOURCE_DIR: "/home/user/work/docs/roles" }, entries), 2);
  assert.equal(roleSourceIndex(sources, { ROLE_SOURCE_DIR: "/elsewhere" }, entries), -1);
  assert.equal(roleSourceIndex({ ...sources, roleSource: false }, values, entries), -1);
});

test("a save that keeps the Project leaves PROJECT_DIR and INITIAL_PATH as stored", () => {
  // The Project is the entry at the default PROJECT_DIR; INITIAL_PATH was set elsewhere.
  const stored = { ...values, INITIAL_PATH: "/home/user/notes" };
  const withProject = [entries[0], { name: "project", url: "https://github.com/example/kukeon" }];
  assert.equal(projectIndex(sources, stored, withProject), 1);
  const previous = entryTarget(sourcesRoot(sources, stored), withProject[1]);
  const added = applySources(sources, { values: stored }, [...withProject, { name: "sbsh", url: "https://github.com/example/sbsh" }], 1, previous);
  assert.deepEqual(added.values, { ROLE_SOURCE_DIR: "/home/user/agents", INITIAL_PATH: "/home/user/notes" });
  assert.equal(added.sources.length, 3);
  // Moving the Project to another entry still writes both.
  const moved = applySources(sources, { values: stored }, [...withProject, entries[2]], 2, previous);
  assert.deepEqual(moved.values, { ROLE_SOURCE_DIR: "/home/user/agents", INITIAL_PATH: "/home/user/work/docs", PROJECT_DIR: "/home/user/work/docs" });
});

test("the Project is the entry PROJECT_DIR points at, the default included", () => {
  assert.equal(projectIndex(sources, values, entries), -1);
  assert.equal(projectIndex(sources, { ...values, PROJECT_DIR: "/home/user/kukeon" }, entries), 1);
  assert.equal(projectIndex(sources, values, [...entries, { name: "project", url: "u" }]), 3);
});

test("marking a Project sets PROJECT_DIR and INITIAL_PATH; unmarking drops what pointed at it", () => {
  const marked = applySources(sources, { blueprint: { name: "claude" }, values }, entries, 1);
  assert.deepEqual(marked.values, { ROLE_SOURCE_DIR: "/home/user/agents", PROJECT_DIR: "/home/user/kukeon", INITIAL_PATH: "/home/user/kukeon" });
  assert.equal(marked.sources.length, 3);
  const unmarked = applySources(sources, { ...marked, values: { ...marked.values, INITIAL_PATH: "/home/user/kukeon/" } }, entries, -1, "/home/user/kukeon");
  assert.deepEqual(unmarked.values, { ROLE_SOURCE_DIR: "/home/user/agents" });
  const kept = applySources(sources, { values: { PROJECT_DIR: "/somewhere" } }, entries, -1, "/home/user/kukeon");
  assert.deepEqual(kept.values, { PROJECT_DIR: "/somewhere" });
  assert.equal(applySources(sources, { values: {} }, [], -1).sources, undefined);
  const noInitial = applySources({ ...sources, initialPath: false }, {}, entries, 2);
  assert.deepEqual(noInitial.values, { PROJECT_DIR: "/home/user/work/docs" });
});

test("a stored Source is copied with its address, ref and identity", () => {
  assert.deepEqual(sourceFromStored({ name: "sbsh", url: "git@github.com:eminwux/sbsh", tag: "v1", identity: "github-key", usedBy: [] }),
    { name: "sbsh", url: "git@github.com:eminwux/sbsh", ref: "v1", git: { identityRef: { name: "github-key", realm: "default" } } });
  assert.deepEqual(sourceFromStored({ name: "a", url: "u", branch: "main" }), { name: "a", url: "u", branch: "main" });
  assert.equal(uniqueName("sbsh", [{ name: "sbsh" }, { name: "sbsh-2" }]), "sbsh-3");
  assert.equal(uniqueName("new", [{ name: "sbsh" }]), "new");
});

test("an entry is stored trimmed and keeps git settings the form does not show", () => {
  const entry = { name: " a ", url: " u ", branch: "", ref: " v1 ", target: "", required: false, git: { author: { name: "n", email: "e" }, identityRef: { name: "k", realm: "default" } } };
  assert.deepEqual(cleanEntry(entry), { name: "a", url: "u", ref: "v1", git: entry.git });
  assert.deepEqual(withIdentity(entry, undefined).git, { author: { name: "n", email: "e" } });
  assert.equal(withIdentity({ name: "a", url: "u", git: { identityRef: { name: "k", realm: "default" } } }, undefined).git, undefined);
  assert.deepEqual(withIdentity({ name: "a", url: "u" }, { name: "k", realm: "r", space: "" }).git, { identityRef: { name: "k", realm: "r" } });
  assert.deepEqual(withRevision({ name: "a", url: "u", ref: "v1" }, "branch", "main"), { name: "a", url: "u", branch: "main" });
});

test("Save applies the stored document with the new spec and without its status", () => {
  const doc = { apiVersion: "v1beta1", kind: "CellConfig", metadata: { name: "c", realm: "default" }, spec: {}, status: { connectors: [] } };
  assert.deepEqual(JSON.parse(configDocument(doc, { sources: [] })), { apiVersion: "v1beta1", kind: "CellConfig", metadata: { name: "c", realm: "default" }, spec: { sources: [] } });
});
