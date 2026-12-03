import assert from "node:assert/strict";
import test from "node:test";
import {
  blueprintUseLabel, cellUpdateLabel, declaredCellLabel, declaredCellsFailed, documentLabel, projectRefChanged, updateHeadings, updateState,
  configRoute, deleteSummary, editPayload, exportAPI, inheritingNote, isDefault, listOrigin, needsForce, originLabel, pairRows, planSections, refErrors, refLabel, refOf,
  newSourceRoute, offersLabel, searchSources, searchTeams, sourceFormOf, usedByDefaults,
  repositoryFromSource, sourceErrors, sourceItems, sourcePayload, sourceTeams, sourcesAPI, sourcesRoute, taskLabel, teamConfigs, teamsAPI, teamsRoute, toggledDefaults, usesLabel, validName,
} from "./teams.mjs";

const defaults = {
  sources: [{ name: "kukeon", url: "https://github.com/eminwux/kukeon", branch: "main" }, { name: "agents", url: "https://example.test/agents", branch: "main" }],
  defaultRoles: [{ name: "dev", source: "agents", path: "dev" }],
  defaultHarnesses: [{ name: "claude", source: "kukeon", path: "team/harnesses/claude" }, { name: "codex", source: "kukeon", path: "team/harnesses/codex" }],
};

test("route and API paths encode the team and source names", () => {
  assert.equal(teamsRoute(), "/teams");
  assert.equal(teamsRoute("my team"), "/teams/my%20team");
  assert.equal(teamsRoute("web", "edit"), "/teams/web/edit");
  assert.equal(teamsRoute("web", "export"), "/teams/web/export");
  assert.equal(teamsRoute("web", "bogus"), "/teams/web");
  assert.equal(sourcesRoute(), "/sources");
  assert.equal(sourcesRoute("a b"), "/sources/a%20b");
  assert.equal(sourcesRoute("a b", "edit"), "/sources/a%20b/edit");
  assert.equal(sourcesRoute("new", "bogus"), "/sources/new");
  assert.equal(sourcesRoute(undefined, "edit"), "/sources");
  assert.equal(newSourceRoute, "/new-source");
  assert.equal(teamsAPI(), "/teams");
  assert.equal(teamsAPI("kuke", "reapply"), "/teams/kuke/reapply");
  assert.equal(sourcesAPI(), "/sources");
  assert.equal(sourcesAPI("a/b", "inspect"), "/sources/a%2Fb/inspect");
  assert.equal(exportAPI("web"), "/teams/web/export");
  assert.equal(exportAPI("web", { hostFields: true, explicit: true }), "/teams/web/export?hostFields=1&explicit=1");
  assert.equal(configRoute(["default", "web", "default"], "web-dev"), "/configs/default/web/default/web-dev");
});

test("refs read branch, tag or commit, in that order, and are checked as the server does", () => {
  assert.deepEqual(refOf({ branch: "main" }), { kind: "branch", value: "main" });
  assert.deepEqual(refOf({ tag: " v1 " }), { kind: "tag", value: "v1" });
  assert.deepEqual(refOf({}), { kind: "", value: "" });
  assert.equal(refLabel({ commit: "0123456789abcdef0123456789abcdef01234567" }), "commit 0123456789ab");
  assert.equal(refLabel({}), "default branch");
  assert.deepEqual(refErrors("commit", "abc"), ["A commit is a full commit SHA."]);
  assert.deepEqual(refErrors("commit", "0123456789abcdef0123456789abcdef01234567"), []);
  assert.equal(refErrors("branch", "a b").length, 1);
  assert.deepEqual(refErrors("branch", "feature/x"), []);
  assert.equal(validName("web.app-1"), true);
  assert.equal(validName("Bad_Name"), false);
});

test("an edit as YAML sends the whole declaration for the team", () => {
  assert.deepEqual(editPayload(" web ", "apiVersion: v1beta1\n"), { name: "web", declaration: "apiVersion: v1beta1\n" });
});

test("a stored team asks before replacing its declaration", () => {
  assert.equal(needsForce({ code: "already_exists", message: "team already exists" }), true);
  assert.equal(needsForce({ code: "team_failed" }), false);
  assert.equal(needsForce(undefined), false);
});

test("a plan shows the sections that have content, in the CLI's order", () => {
  const plan = { create: ["web-dev-claude"], rerender: [], prune: ["web-old"], createSecrets: null, missingSecrets: ["gh-token"], notes: ["note"] };
  assert.deepEqual(planSections(plan).map(section => section.key), ["create", "prune", "missingSecrets", "notes"]);
  assert.deepEqual(planSections(undefined), []);
  assert.equal(originLabel({ kind: "repository file", detail: "kuketeam.yaml at 0123abc" }), "repository file (kuketeam.yaml at 0123abc)");
  assert.equal(originLabel({ kind: "defaults" }), "defaults");
  assert.equal(originLabel(undefined), "");
});

test("pair rows and task labels carry schedules", () => {
  const rows = pairRows({ pairs: [{ role: "dev", harness: "claude", config: "web-dev-claude", image: "img", components: ["github"], tasks: [{ name: "pick", config: "c", schedule: "@daily", suspend: true }, { name: "fix", config: "d" }] }] });
  assert.deepEqual(rows[0].tasks, ["pick (@daily, suspended)", "fix"]);
  assert.deepEqual(rows[0].components, ["github"]);
  assert.deepEqual(pairRows(undefined), []);
  assert.equal(taskLabel({ name: "sweep", schedule: "*/5 * * * *" }), "sweep (*/5 * * * *)");
});

test("toggling a default keeps the others by name and adds the new one by path", () => {
  assert.deepEqual(toggledDefaults(defaults, "role", { name: "pm", source: "agents", path: "pm" }, true), { roles: ["dev", "pm=agents:pm"] });
  assert.deepEqual(toggledDefaults(defaults, "role", { name: "dev", source: "agents", path: "dev" }, false), { roles: [] });
  assert.deepEqual(toggledDefaults(defaults, "harness", { name: "codex", source: "kukeon", path: "team/harnesses/codex" }, false), { harnesses: ["claude"] });
  assert.equal(isDefault(defaults, "role", "agents", "dev"), true);
  assert.equal(isDefault(defaults, "harness", "agents", "dev"), false);
});

test("offered items default their flags and lists; tasks carry their schedules", () => {
  const items = sourceItems({ roles: [{ name: "dev", path: "dev", tasks: [{ name: "pick", schedule: "@hourly", suspend: true }, "old"] }], harnesses: [{ name: "claude", path: "h", default: true }] });
  assert.deepEqual(items.roles[0], { name: "dev", path: "dev", harnesses: [], default: false, tasks: [{ name: "pick", schedule: "@hourly", suspend: true, args: "" }, { name: "old" }] });
  assert.equal(items.harnesses[0].default, true);
});

test("a source create sends kuke create source's flags, with its identity", () => {
  assert.deepEqual(sourcePayload({ name: "agents", url: "https://example.test/agents", refKind: "commit", ref: "0123456789abcdef0123456789abcdef01234567", identity: " git-ssh " }), {
    name: "agents", url: "https://example.test/agents", commit: "0123456789abcdef0123456789abcdef01234567", identity: "git-ssh",
  });
  assert.equal("clonePath" in sourcePayload({ name: "a", url: "u", clonePath: " /opt/a " }), false);
  assert.equal(sourcePayload({ name: "a", url: "u", force: true }).force, true);
  assert.deepEqual(sourceErrors({ name: "", url: "" }), ["Name is required.", "Address is required."]);
  assert.equal(sourceErrors({ name: "project", url: "u" }).length, 1);
  assert.deepEqual(sourceErrors({ name: "agents", url: "u", refKind: "branch", ref: "" }), []);
});

test("a stored Source fills the edit form, and the form sends the same Source back with force", () => {
  const commit = "0123456789abcdef0123456789abcdef01234567";
  for (const [stored, refKind, ref] of [
    [{ name: "agents", url: "u", branch: "main" }, "branch", "main"],
    [{ name: "agents", url: "u", tag: "v1", identity: "git-ssh" }, "tag", "v1"],
    [{ name: "agents", url: "u", commit }, "commit", commit],
    [{ name: "agents", url: "u" }, "branch", ""],
  ]) {
    const form = sourceFormOf({ ...stored, usedBy: [], defaultRoles: [] });
    assert.deepEqual(form, { name: "agents", url: "u", refKind, ref, identity: stored.identity ?? "" });
    assert.deepEqual(sourcePayload({ ...form, force: true }), { ...stored, force: true });
  }
});

test("Sources and teams are searched by name and address", () => {
  const names = items => items.map(item => item.name);
  assert.deepEqual(names(searchSources(defaults.sources, "")), ["kukeon", "agents"]);
  assert.deepEqual(names(searchSources(defaults.sources, " EMINWUX ")), ["kukeon"]);
  assert.deepEqual(names(searchSources(defaults.sources, "agents")), ["agents"]);
  assert.deepEqual(searchSources(undefined, "x"), []);
  const teams = [{ name: "kuke" }, { name: "web", projectUrl: "https://example.test/site" }];
  assert.deepEqual(names(searchTeams(teams, "SITE")), ["web"]);
  assert.deepEqual(names(searchTeams(teams, "kuke")), ["kuke"]);
  assert.deepEqual(searchTeams(teams, "nothing"), []);
});

test("a stored Source's result counts what it offers", () => {
  assert.equal(offersLabel({ discovered: { roles: [{}], harnesses: null } }), "offers 1 role and 0 harnesses");
  assert.equal(offersLabel(undefined), "offers 0 roles and 0 harnesses");
});

test("a Source's uses name the teams once, and the defaults", () => {
  const source = { usedBy: [{ team: "web", as: "project", name: "project" }, { team: "web", as: "role", name: "dev" }, { as: "default role", name: "dev" }, { team: "api", as: "declared", name: "tools" }] };
  assert.deepEqual(sourceTeams(source), ["api", "web"]);
  assert.equal(usedByDefaults(source), true);
  assert.equal(usedByDefaults({ usedBy: [{ team: "web", as: "role", name: "dev" }] }), false);
  assert.equal(usesLabel(source.usedBy[1]), "team web (role dev)");
  assert.equal(usesLabel(source.usedBy[2]), "default role dev");
});

test("a New Cell repository copies a Source's name, address and ref", () => {
  assert.deepEqual(repositoryFromSource({ name: "agents", url: "github.com/a/agents", branch: "main" }), { name: "agents", url: "github.com/a/agents", branch: "main", ref: "" });
  assert.deepEqual(repositoryFromSource({ name: "kukeon", url: "github.com/e/kukeon", tag: "v1" }), { name: "kukeon", url: "github.com/e/kukeon", branch: "", ref: "v1" });
});

test("a list is declared or inherited", () => {
  assert.equal(listOrigin({ inherited: true }), "inherited");
  assert.equal(listOrigin({ inherited: false }), "declared");
});

test("a defaults change names the teams that need a reapply", () => {
  assert.equal(inheritingNote({ inheriting: [] }), "No stored team inherits from the defaults.");
  assert.match(inheritingNote({ inheriting: ["kuke", "web"] }), /kuke, web/);
});

test("a delete reports what it removed and left", () => {
  assert.deepEqual(deleteSummary({ deleted: true, removed: [{ kind: "CellConfig", name: "web-dev-claude", action: "deleted" }], liveCells: ["default/default/default/c1"], keptVolumes: ["default/default/default/web-dev-claude-state"] }), {
    removed: ["CellConfig web-dev-claude"], liveCells: ["default/default/default/c1"], keptVolumes: ["default/default/default/web-dev-claude-state"],
  });
  assert.deepEqual(deleteSummary(undefined), { removed: [], liveCells: [], keptVolumes: [] });
});

test("a team's Configs are found by label, with their scopes", () => {
  const configs = [
    { metadata: { name: "b", realm: "default", labels: { "kukeon.io/team": "web" } } },
    { metadata: { name: "a", realm: "default", space: "s", stack: "t", labels: { "kukeon.io/team": "web" } } },
    { metadata: { name: "c", labels: { "kukeon.io/team": "kuke" } } },
  ];
  assert.deepEqual(teamConfigs(configs, "web"), [{ name: "a", scope: ["default", "s", "t"] }, { name: "b", scope: ["default", "default", "default"] }]);
  assert.deepEqual(teamConfigs(undefined, "web"), []);
});

const updatePreview = (extra = {}) => ({
  team: "web", token: { result: "x" }, sourcesRecorded: true,
  sources: [
    { name: "agents", before: { url: "u", ref: "branch main", commit: "2222222222" }, after: { url: "u", ref: "branch main", commit: "4444444444" } },
    { name: "gone", before: { url: "u", ref: "tag v1", commit: "5555555555" } },
    { name: "kukeon", after: { url: "u", ref: "branch main", commit: "3333333333" } },
  ],
  file: { recorded: true, used: true, found: true, edited: "no" }, documents: [], sharedBlueprints: [],
  commitsChanged: false, upToDate: false, ...extra,
});

test("an update preview asks to apply only when there is something to record", () => {
  assert.equal(updateState(undefined), "up-to-date");
  assert.equal(updateState(updatePreview({ upToDate: true })), "up-to-date");
  assert.equal(updateState(updatePreview({ commitsChanged: true })), "commits");
  assert.equal(updateState(updatePreview()), "choice");
  // Missing declared cells are something to apply (#1888, #1897).
  assert.equal(updateState(updatePreview({ cells: [{ name: "web-dev-1", action: "create" }] })), "cells");
  assert.equal(updateState(updatePreview({ cells: [{ name: "web-dev-0", action: "exists" }] })), "choice");
  // The same commits with an edited team still show the differences.
  assert.equal(updateState(updatePreview({ documents: [{ kind: "Team" }] })), "changes");
});

test("update headings name every source's commit on the side that reads it, and what is known of edits", () => {
  const names = heading => heading.versions.map(source => `${source.name} ${source.commit}`);
  let { left, right } = updateHeadings(updatePreview());
  assert.deepEqual(names(left), ["agents 2222222222", "gone 5555555555"]);
  assert.deepEqual(names(right), ["agents 4444444444", "kukeon 3333333333"]);
  assert.deepEqual([left.title, left.note, right.title], ["Stored Team", "", "After update"]);
  ({ left } = updateHeadings(updatePreview({ file: { edited: "yes" } })));
  assert.equal(left.title, "Stored Team · edited");
  ({ left, right } = updateHeadings(updatePreview({ sourcesRecorded: false, file: { edited: "unknown" } })));
  assert.equal(left.recorded, false);
  assert.deepEqual(left.versions, []);
  assert.match(left.note, /can't be determined/);
  assert.equal(right.versions.length, 2);
});

test("update labels name documents, shared blueprints and what each cell needs", () => {
  assert.equal(documentLabel({ kind: "CellConfig", name: "web-dev", action: "update" }), "CellConfig web-dev (changed)");
  assert.equal(documentLabel({ kind: "CellBlueprint", name: "codex", action: "delete" }), "CellBlueprint codex (deleted)");
  assert.equal(blueprintUseLabel({ blueprint: "codex", team: "api", configs: ["api-dev", "api-pm"] }), "codex: api-dev, api-pm (team api)");
  assert.equal(blueprintUseLabel({ blueprint: "codex", team: "", configs: ["mine"] }), "codex: mine (no team)");
  assert.equal(cellUpdateLabel({ action: "restart" }), "restart");
  assert.match(cellUpdateLabel({ action: "recreate" }), /^recreate/);
  assert.match(cellUpdateLabel({ action: "orphaned", config: "web-old" }), /web-old was removed/);
});

test("only an edit that moves a project team's ref offers an update", () => {
  const team = { summary: {}, view: { project: { ref: "branch main" } } };
  const outcome = ref => ({ plan: { sources: [{ name: "agents", ref: "branch x" }, { name: "project", ref }] } });
  assert.equal(projectRefChanged(team, outcome("branch release")), true);
  assert.equal(projectRefChanged(team, outcome("branch main")), false);
  assert.equal(projectRefChanged({ ...team, summary: { system: true } }, outcome("branch release")), false);
  assert.equal(projectRefChanged({ summary: {} }, outcome("branch release")), false);
  assert.equal(projectRefChanged(team, { plan: { sources: null } }), false);
});

test("declared cells read as the CLI prints them, and the failed ones are picked out (#1897)", () => {
  assert.equal(declaredCellLabel({ action: "create", start: true }), "create, start");
  assert.equal(declaredCellLabel({ action: "create" }), "create");
  assert.equal(declaredCellLabel({ action: "created", started: true }), "created, started");
  assert.equal(declaredCellLabel({ action: "exists" }), "exists (left as it is)");
  assert.equal(declaredCellLabel({ action: "taken" }), "taken by another cell (left as it is)");
  assert.equal(declaredCellLabel({ action: "failed" }), "failed");
  const cells = [{ name: "a", action: "created" }, { name: "b", action: "failed", detail: "connector github" }];
  assert.deepEqual(declaredCellsFailed(cells).map(cell => cell.name), ["b"]);
  assert.deepEqual(declaredCellsFailed(undefined), []);
});
