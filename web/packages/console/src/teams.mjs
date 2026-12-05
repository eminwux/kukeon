// Pure logic of the Teams and Sources pages (#1618, #1644). The pages drive
// the same team operations as `kuke team` and `kuke create source`: the
// server composes, this module only shapes requests and reads responses. A
// declaration is a YAML string in both directions; nothing here parses it.
// The wizard's form logic is in team-form.mjs. No DOM, no network —
// unit-tested with node --test.

// The kuke system team: reset with `kuke team init --force`, never deleted. The default team (#1692) is a
// system team too; the server marks both with `system: true`.
export const systemTeam = "kuke";
// Ref kinds a repository or a source is read at.
export const refKinds = ["branch", "tag", "commit"];
// Error codes the teams API answers with that the pages branch on.
export const codeExists = "already_exists";
export const codeReserved = "reserved";
export const codeInUse = "in_use";
export const codeOutOfDate = "out_of_date";
// The origin of a draft read from the repository's kuketeam.yaml.
export const repositoryOrigin = "repository file";

const list = value => Array.isArray(value) ? value : [];
const text = value => typeof value === "string" ? value : "";
const trimmed = value => text(value).trim();

// teamsRoute is the route path of the Teams list, one team's page, or its
// edit or export screen; routes.ts turns it into a link through the router.
export function teamsRoute(name, section) {
  if (!name) return "/teams";
  return "/teams/" + encodeURIComponent(name) + (section === "edit" || section === "export" ? "/" + section : "");
}

export const newTeamRoute = "/new-team";

export const newSourceRoute = "/new-source";

// sourcesRoute is the route path of the Sources list, one Source's page or its edit form.
export function sourcesRoute(name, section) {
  if (!name) return "/sources";
  return "/sources/" + encodeURIComponent(name) + (section === "edit" ? "/edit" : "");
}

// teamsAPI is a teams API path: the list, one team, or one team's action.
export function teamsAPI(name, action) {
  if (!name) return "/teams";
  return "/teams/" + encodeURIComponent(name) + (action ? "/" + action : "");
}

// exportAPI is kuke team export NAME with its --host-fields and
// --explicit-defaults options.
export function exportAPI(name, options = {}) {
  const query = [options.hostFields ? "hostFields=1" : "", options.explicit ? "explicit=1" : ""].filter(Boolean).join("&");
  return teamsAPI(name, "export") + (query ? "?" + query : "");
}

// sourcesAPI is a Sources route: the list (and create), the inspect of an
// unstored Source, or one stored Source's action.
export function sourcesAPI(name, action) {
  if (!name) return "/sources";
  return "/sources/" + encodeURIComponent(name) + (action ? "/" + action : "");
}
export const inspectAPI = "/sources/inspect";

export const defaultsAPI = "/team-defaults";

// refOf names the ref a source is read at: its branch, tag or commit.
export function refOf(source) {
  for (const kind of refKinds) {
    if (trimmed(source?.[kind])) return { kind, value: trimmed(source[kind]) };
  }
  return { kind: "", value: "" };
}

export function refLabel(source) {
  const ref = refOf(source);
  if (!ref.kind) return "default branch";
  return ref.kind === "commit" ? `commit ${ref.value.slice(0, 12)}` : `${ref.kind} ${ref.value}`;
}

// withRef sets one ref field from a picked kind and value, as the CLI's
// --branch, --tag and --commit flags do; an empty value asks the server to
// discover the default branch.
export function withRef(out, kind, value) {
  const ref = trimmed(value);
  if (ref && refKinds.includes(kind)) out[kind] = ref;
  return out;
}

// refErrors checks a ref kind and value the way the server will.
export function refErrors(kind, value) {
  const ref = trimmed(value);
  if (kind === "commit" && ref && !/^([0-9a-f]{40}|[0-9a-f]{64})$/i.test(ref)) return ["A commit is a full commit SHA."];
  if (ref && /[\s~^:?*[\\]|\.\.|@\{/.test(ref)) return ["A branch or tag name has no spaces or special characters."];
  return [];
}

// validName is a team or Source name: lowercase letters, digits, dots and
// hyphens.
export function validName(value) {
  return /^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$/.test(trimmed(value));
}

// editPayload is the body of an edit as YAML: the whole declaration, kept to
// the team being edited (kuke team apply -f).
export function editPayload(name, declaration) {
  return { name: trimmed(name), declaration: text(declaration) };
}

// needsForce reports an add refused because the team is stored: the page then
// asks before replacing its declaration (AC8a).
export function needsForce(failure) {
  return failure?.code === codeExists;
}

// planSections are the parts of a preview, in the order the CLI prints them,
// with only the ones that have content.
export function planSections(plan) {
  if (!plan) return [];
  const sections = [
    { key: "create", title: "Configs to create", items: list(plan.create) },
    { key: "rerender", title: "Configs to re-render", items: list(plan.rerender) },
    { key: "prune", title: "Configs to prune", items: list(plan.prune) },
    { key: "createSecrets", title: "Secrets to create", items: list(plan.createSecrets) },
    { key: "missingSecrets", title: "Missing secrets", items: list(plan.missingSecrets) },
    { key: "notes", title: "Notes", items: list(plan.notes) },
  ];
  return sections.filter(section => section.items.length);
}

// originLabel says where a plan's declaration came from (AC10).
export function originLabel(origin) {
  const kind = text(origin?.kind);
  if (!kind) return "";
  return trimmed(origin.detail) ? `${kind} (${trimmed(origin.detail)})` : kind;
}

// taskLabel names a task with its schedule: "pick (@hourly)", "sweep
// (@daily, suspended)".
export function taskLabel(task) {
  const name = text(task?.name);
  if (!trimmed(task?.schedule)) return name;
  return `${name} (${trimmed(task.schedule)}${task.suspend ? ", suspended" : ""})`;
}

// pairRows flattens a plan's role × harness pairs for a table.
// harnessesFromLabels say where a role's harnesses come from (#1733): its
// own list, the team's, or the defaults' the team inherits.
const harnessesFromLabels = { role: "per-role", team: "team", defaults: "inherited from the defaults" };

// roleHarnessesCell is a role's Harness cell on the team page: the names and
// where they come from.
export function roleHarnessesCell(role) {
  const names = list(role?.harnesses).map(text).filter(Boolean);
  return { names: names.join(", ") || "none", from: harnessesFromLabels[text(role?.harnessesFrom)] ?? "" };
}

export function pairRows(plan) {
  return list(plan?.pairs).map(pair => ({
    key: `${text(pair.role)}:${text(pair.harness)}`,
    role: text(pair.role), harness: text(pair.harness), config: text(pair.config), image: text(pair.image),
    components: list(pair.components),
    tasks: list(pair.tasks).map(taskLabel),
  }));
}

// sourceItems defaults the lists and flags of what a source offers.
export function sourceItems(contents) {
  return {
    roles: list(contents?.roles).map(role => ({
      ...role, harnesses: list(role.harnesses), default: !!role.default,
      tasks: list(role.tasks).map(task => typeof task === "string" ? { name: task } : { name: text(task?.name), schedule: text(task?.schedule), suspend: !!task?.suspend, args: text(task?.args) }),
    })),
    harnesses: list(contents?.harnesses).map(harness => ({ ...harness, default: !!harness.default })),
  };
}

// toggledDefaults is the defaults set body that turns one offered role or
// installed harness on or off, keeping the other defaults: the current
// defaults by name, a newly selected role as NAME=SOURCE:PATH and a harness
// by its name, since a harness is an installed one (#1731).
export function toggledDefaults(current, kind, item, on) {
  const field = kind === "harness" ? "defaultHarnesses" : "defaultRoles";
  const name = trimmed(item?.name);
  const kept = list(current?.[field]).filter(entry => text(entry.name) !== name).map(entry => text(entry.name));
  const added = kind === "harness" ? name : `${name}=${trimmed(item?.source)}:${trimmed(item?.path)}`;
  const entries = on ? [...kept, added] : kept;
  return kind === "harness" ? { harnesses: entries } : { roles: entries };
}

// isDefault reports whether the defaults select a source's role.
export function isDefault(current, kind, source, path) {
  if (kind === "harness") return false;
  return list(current?.defaultRoles).some(entry => entry.source === source && entry.path === path);
}

// isDefaultHarness reports whether the defaults select an installed harness,
// by name (#1731).
export function isDefaultHarness(current, name) {
  return list(current?.defaultHarnesses).some(entry => text(entry.name) === name);
}

// isInstalledHarness reports whether a harness of that name is installed.
export function isInstalledHarness(current, name) {
  return list(current?.installedHarnesses).includes(name);
}

// sourcePayload is the POST /api/sources body: kuke create source NAME --url
// with its ref, --identity and --force. A Source has no clone path; a team's
// entry for it does (#1643).
export function sourcePayload(form) {
  const out = withRef({ name: trimmed(form?.name), url: trimmed(form?.url) }, form?.refKind, form?.ref);
  if (trimmed(form?.identity)) out.identity = trimmed(form.identity);
  if (form?.force) out.force = true;
  return out;
}

// sourceFormOf is the form of a stored Source, the inverse of sourcePayload. Without a ref it is an empty
// branch, which discovers the remote's default.
export function sourceFormOf(source) {
  const ref = refOf(source);
  return { name: text(source?.name), url: text(source?.url), refKind: ref.kind || "branch", ref: ref.value, identity: text(source?.identity) };
}

// sourceErrors lists what keeps a Source form from being sent.
export function sourceErrors(form) {
  const errors = [];
  if (!trimmed(form?.name)) errors.push("Name is required.");
  else if (!validName(form.name) || trimmed(form.name) === "project") errors.push("A Source name is lowercase letters, digits, dots and hyphens, and not project.");
  if (!trimmed(form?.url)) errors.push("Address is required.");
  return [...errors, ...refErrors(form?.refKind, form?.ref)];
}

// usesLabel says how one team or the defaults use a Source.
export function usesLabel(use) {
  const how = `${text(use?.as)} ${text(use?.name)}`.trim();
  return trimmed(use?.team) ? `team ${use.team} (${how})` : how;
}

// sourceTeams lists the teams that use a Source, once each.
export function sourceTeams(source) {
  return [...new Set(list(source?.usedBy).map(use => trimmed(use?.team)).filter(Boolean))].sort();
}

// usedByDefaults reports whether the defaults use a Source: a default role.
// A use without a team can also be a harness Blueprint rendered from it
// (#1731), which usedByHarnesses lists.
export function usedByDefaults(source) {
  return list(source?.usedBy).some(use => !trimmed(use?.team) && text(use?.as) !== "harness blueprint");
}

// usedByHarnesses lists the installed harnesses rendered from a Source.
export function usedByHarnesses(source) {
  return list(source?.usedBy).filter(use => !trimmed(use?.team) && text(use?.as) === "harness blueprint").map(use => text(use.name));
}

// offersLabel says what a stored Source was found to offer.
export function offersLabel(change) {
  const count = (items, one, many) => `${list(items).length} ${list(items).length === 1 ? one : many}`;
  return `offers ${count(change?.discovered?.roles, "role", "roles")} and ${count(change?.discovered?.harnesses, "harness", "harnesses")}`;
}

const matching = (items, query, fields) => {
  const wanted = trimmed(query).toLowerCase();
  return list(items).filter(item => fields.some(field => text(item?.[field]).toLowerCase().includes(wanted)));
};

// searchSources and searchTeams filter a list by name and by address.
export function searchSources(sources, query) {
  return matching(sources, query, ["name", "url"]);
}
export function searchTeams(teams, query) {
  return matching(teams, query, ["name", "projectUrl"]);
}

// projectLabel is a team's project address as the Teams list shows it
// (#1925): without its scheme, its user, a trailing slash and its .git. The
// list keeps the full address in the cell's title, and search matches it.
export function projectLabel(url) {
  return String(url ?? "").replace(/^[a-z][a-z0-9+.-]*:\/\//i, "").replace(/^[^@/]+@/, "").replace(/\/$/, "").replace(/\.git$/, "");
}

// inheritingNote tells the user which teams a defaults change reaches only
// once reapplied (AC14, G4).
export function inheritingNote(change) {
  const teams = list(change?.inheriting);
  if (!teams.length) return "No stored team inherits from the defaults.";
  return `Teams inheriting from the defaults: ${teams.join(", ")}. A change reaches each only when it is reapplied.`;
}

// deleteSummary describes what a delete removed and left (AC6).
export function deleteSummary(result) {
  const removed = list(result?.removed).map(item => `${text(item.kind)} ${text(item.name)}`);
  return {
    removed,
    liveCells: list(result?.liveCells),
    keptVolumes: list(result?.keptVolumes),
  };
}

// teamConfigs lists a team's Configs with their scopes, from the catalog of
// Configs, for links to their pages.
export function teamConfigs(configs, team) {
  return list(configs)
    .filter(doc => text(doc?.metadata?.labels?.["kukeon.io/team"]) === team)
    .map(doc => ({ name: text(doc.metadata.name), scope: [doc.metadata.realm || "default", doc.metadata.space || "default", doc.metadata.stack || "default"] }))
    .sort((a, b) => a.name.localeCompare(b.name));
}

// listOrigin is the badge of a list on a team's page: the team declares it,
// or inherits it from the defaults.
export function listOrigin(list) {
  return list?.inherited ? "inherited" : "declared";
}

// configRoute is the route path of a Config's page.
export function configRoute(scope, name) {
  return "/configs/" + [...list(scope), name].map(encodeURIComponent).join("/");
}

// repositoryFromSource is the New Cell repository entry a stored Source
// fills (AC7): its name, address and ref — a branch, else a tag or commit as
// the entry's ref.
export function repositoryFromSource(source) {
  const out = { name: text(source?.name), url: text(source?.url), branch: "", ref: "" };
  const ref = refOf(source);
  if (ref.kind === "branch") out.branch = ref.value;
  else if (ref.kind) out.ref = ref.value;
  return out;
}

// Update (#1849).

// updateState is what a preview asks of the user: "up-to-date" (nothing to apply), "commits", "cells" or
// "choice" (no document changes, but the new commits can be recorded, declared cells that are missing can be
// created, or the kuketeam.yaml choice can be recorded), or "changes".
export function updateState(preview) {
  if (!preview || preview.upToDate) return "up-to-date";
  if (list(preview.documents).length) return "changes";
  if (preview.commitsChanged) return "commits";
  return list(preview.cells).some(cell => cell?.action === "create") ? "cells" : "choice";
}

// updateHeadings are the two column headings of a preview's diffs: each with the commit of every source the
// team reads on that side, never one commit for the team. The left one says whether the Team was edited since
// its last import, or that this is not known.
export function updateHeadings(preview) {
  const versions = side => list(preview?.sources).filter(source => source?.[side]).map(source => ({
    name: text(source.name), commit: text(source[side].commit), ref: text(source[side].ref), url: text(source[side].url),
  }));
  const edited = preview?.file?.edited;
  return {
    left: {
      title: edited === "yes" ? "Stored Team · edited" : "Stored Team",
      note: edited === "unknown" ? "Local edits can't be determined: no import is recorded." : "",
      recorded: !!preview?.sourcesRecorded,
      versions: preview?.sourcesRecorded ? versions("before") : [],
    },
    right: { title: "After update", note: "", recorded: true, versions: versions("after") },
  };
}

// documentLabel names a changed document and what the update does to it.
export function documentLabel(doc) {
  const verb = { create: "created", update: "changed", delete: "deleted" }[doc?.action] ?? text(doc?.action);
  return `${text(doc?.kind)} ${text(doc?.name)} (${verb})`;
}

// blueprintUseLabel names the other Configs that use a blueprint the update changes.
export function blueprintUseLabel(use) {
  const owner = trimmed(use?.team) ? `team ${use.team}` : "no team";
  return `${text(use?.blueprint)}: ${list(use?.configs).join(", ")} (${owner})`;
}

// declaredCellLabel says what an apply would do, or did, with a cell a team's role declares (#1888, #1897),
// in the words the CLI prints.
export function declaredCellLabel(cell) {
  const started = cell?.start ? ", start" : "";
  switch (cell?.action) {
    case "create": return `create${started}`;
    case "created": return cell?.started ? "created, started" : "created";
    case "exists": return "exists (left as it is)";
    case "taken": return "taken by another cell (left as it is)";
    case "failed": return "failed";
    default: return text(cell?.action);
  }
}

// declaredCellsFailed lists the declared cells an apply could not create or start.
export function declaredCellsFailed(cells) {
  return list(cells).filter(cell => cell?.action === "failed");
}

// cellUpdateLabel says what a running cell needs to get the update.
export function cellUpdateLabel(cell) {
  switch (cell?.action) {
    case "recreate": return "recreate (restarting it recreates it)";
    case "orphaned": return `its Config ${text(cell.config)} was removed; delete it when it is no longer needed`;
    default: return "restart";
  }
}

// projectRefChanged reports whether an applied edit moved the team's project to another ref: the
// kuketeam.yaml there is only read by an update.
export function projectRefChanged(team, outcome) {
  const before = trimmed(team?.view?.project?.ref);
  const after = trimmed(list(outcome?.plan?.sources).find(source => source?.name === "project")?.ref);
  return !!before && !!after && before !== after && !team?.summary?.system;
}

// The team page (#1920) is built around its roles. These shape TeamView for it; the page only renders.

const resolvedState = "resolved"; // connectors.mjs stateResolved: a row whose identity resolves.
const plural = (count, one, many = `${one}s`) => `${count} ${count === 1 ? one : many}`;
// andList joins names as a sentence does: "a", "a and b", "a, b and c".
const andList = names => names.length < 2 ? names.join("") : `${names.slice(0, -1).join(", ")} and ${names.at(-1)}`;

// sourceAddress is a source's address as the team page shows it: without the https:// scheme and the .git
// suffix, which every address shares.
export function sourceAddress(url) {
  return trimmed(url).replace(/^https:\/\//, "").replace(/\.git$/, "");
}

// roleConnectors is what one role's Configs resolve, from the rows of kuke team connector list: the
// connectors with a row that does not resolve, each once, and how many connectors the role has. rows is
// false when no Config of the role reports its connectors.
export function roleConnectors(rows, role) {
  const mine = list(rows).filter(row => row?.role === role);
  const names = [...new Set(mine.map(row => text(row.connector)))];
  const needs = [...new Set(mine.filter(row => row.state !== resolvedState).map(row => text(row.connector)))];
  return { rows: mine.length > 0, count: names.length, needs };
}

// connectorsDigest is the collapsed Connectors row: how many of the rows need an identity.
export function connectorsDigest(rows) {
  const all = list(rows);
  const needs = all.filter(row => row?.state !== resolvedState).length;
  if (!all.length) return { text: "No Config reports its connectors yet", needs: false };
  if (!needs) return { text: `All ${all.length} resolved`, needs: false };
  return { text: `${needs} of ${all.length} ${needs === 1 ? "needs" : "need"} an identity`, needs: true };
}

// sourcesDigest is the collapsed Sources and harnesses row: the project, how many sources besides it,
// and the harnesses.
export function sourcesDigest(view) {
  const project = view?.project ? `project ${trimmed(view.project.stored) || trimmed(view.project.alias)}` : "no project";
  const count = list(view?.sources?.items).length;
  const sources = count ? `${plural(count, "more source", "more sources")}` : "no other source";
  const names = list(view?.harnesses?.items).map(item => text(item?.name));
  const harnesses = !names.length ? "no harness" : `${names.length === 1 ? "harness" : "harnesses"} ${andList(names)}`;
  return `${project}, ${sources}; ${harnesses}`;
}

// teamConfigLinks places each Config of the team where the page links it, once: a role's own Configs on its
// row of Roles, the task Configs in Tasks, and every other Config of summary.configs on Roles' last row,
// "other". A role's Config is one with that role and no task that is not a task Config; scope is the
// Config's, absent when the view does not have it.
export function teamConfigLinks(summary, view) {
  const tasks = new Set(list(view?.tasks).map(task => text(task?.config)));
  const roles = new Set(list(view?.roles?.items).map(role => text(role?.name)));
  const byRole = {};
  const placed = new Set(tasks);
  for (const config of list(view?.configs)) {
    const name = text(config?.name);
    if (!name || placed.has(name) || trimmed(config?.task) || !roles.has(text(config?.role))) continue;
    (byRole[config.role] ??= []).push({ name, scope: list(config.scope) });
    placed.add(name);
  }
  const scopeOf = name => list(view?.configs).find(config => config?.name === name)?.scope;
  const other = list(summary?.configs).filter(name => !placed.has(name)).map(name => ({ name, scope: scopeOf(name) }));
  return { byRole, other };
}

// taskState is a task Config's state on the team page: Scheduled, Suspended, or By hand without a schedule.
export function taskState(task) {
  if (!task?.schedule) return { label: "By hand", tone: "" };
  return task.schedule.suspend ? { label: "Suspended", tone: "stopped" } : { label: "Scheduled", tone: "ok" };
}
