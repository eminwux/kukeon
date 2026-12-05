// Pure logic of the team wizard and the Edit team screen (#1644). The state
// is the server's `form` (internal/webserver/team_form.go) plus, for a new
// team, the draft's declaration, which this module never reads: it is sent
// back unchanged (D3). Every list that can inherit carries its flag; the
// reducers here keep them, so nothing turns an inherited list into an empty
// one by accident. No DOM, no network — unit-tested with node --test.

import { deliveryGit, deliveryRegistry } from "./connectors.mjs";
import { inspectAPI, refErrors, refOf, repositoryOrigin, sourcesAPI, validName, withRef } from "./teams.mjs";

const list = value => Array.isArray(value) ? value : [];
const text = value => typeof value === "string" ? value : "";
const trimmed = value => text(value).trim();

export const projectAlias = "project";

const steps = {
  project: { key: "project", title: "Project" },
  sources: { key: "sources", title: "Other sources" },
  roles: { key: "roles", title: "Roles and harnesses" },
  tasks: { key: "tasks", title: "Tasks and schedules" },
  credentials: { key: "credentials", title: "Credentials" },
  review: { key: "review", title: "Review" },
};

// stepsFor lists a mode's steps: a new team starts at its project; an edit
// keeps its project and starts at the other sources, with the project ref
// at the top of that step.
export function stepsFor(mode) {
  const keys = mode === "edit" ? ["sources", "roles", "tasks", "credentials", "review"] : ["project", "sources", "roles", "tasks", "credentials", "review"];
  return keys.map(key => steps[key]);
}

// The Project step's ways to name the project.
export const projectModes = ["address", "stored", "file"];

export function emptyProject() {
  return { mode: "address", address: "", stored: "", file: "", refKind: "branch", ref: "", identity: "", name: "", useRepoFile: true };
}

// draftPayload is the POST /api/teams/draft body: create team's inputs.
export function draftPayload(project) {
  const mode = projectModes.includes(project?.mode) ? project.mode : "address";
  const out = {};
  if (trimmed(project?.name)) out.name = trimmed(project.name);
  if (mode === "file") {
    out.declaration = text(project?.file);
  } else {
    out.source = mode === "stored" ? trimmed(project?.stored) : trimmed(project?.address);
    withRef(out, project?.refKind, project?.ref);
    if (mode === "address" && trimmed(project?.identity)) out.identity = trimmed(project.identity);
    out.useRepoFile = project?.useRepoFile !== false;
  }
  return out;
}

// projectErrors lists what keeps the Project step from being read.
export function projectErrors(project) {
  const errors = [];
  const mode = project?.mode;
  if (mode === "file" && !trimmed(project?.file)) errors.push("Paste a kuketeam.yaml.");
  if (mode === "stored" && !trimmed(project?.stored)) errors.push("Choose a stored Source.");
  if ((mode === "address" || !mode) && !trimmed(project?.address)) errors.push("Repository address is required.");
  if (mode !== "file") errors.push(...refErrors(project?.refKind, project?.ref));
  if (trimmed(project?.name) && !validName(project.name)) errors.push("A team name is lowercase letters, digits, dots and hyphens.");
  return errors;
}

// sourceRef is a form source's ref as the server shows it ("branch main").
export function sourceRef(source) {
  return trimmed(source?.refKind) && trimmed(source?.ref) ? `${source.refKind} ${trimmed(source.ref)}` : "";
}

// sourceErrors lists the problems of the Other sources step: names, clone
// paths, and conflicts the draft found that the user has not resolved by
// storing the definition under another name.
export function sourcesErrors(form, draftSources) {
  const errors = [];
  const seen = new Set([projectAlias]);
  list(form?.sources).forEach((source, i) => {
    const alias = trimmed(source.alias);
    const label = alias || `source ${i + 1}`;
    if (!alias) errors.push(`Source ${i + 1} needs a name.`);
    else if (!validName(alias)) errors.push(`Source ${label}: a name is lowercase letters, digits, dots and hyphens.`);
    else if (seen.has(alias)) errors.push(`Source ${label} is listed twice.`);
    seen.add(alias);
    if (source.url !== undefined && !trimmed(source.url)) errors.push(`Source ${label} needs an address.`);
    if (trimmed(source.clonePath) && !trimmed(source.clonePath).startsWith("/")) errors.push(`Source ${label}: a clone path is absolute.`);
    if (trimmed(source.stored) && !validName(source.stored)) errors.push(`Source ${label}: the stored name is lowercase letters, digits, dots and hyphens.`);
    errors.push(...refErrors(source.refKind, source.ref).map(message => `Source ${label}: ${message}`));
    const drafted = list(draftSources).find(item => item.alias === alias);
    if (drafted?.state === "conflict" && trimmed(source.url) && storedName(source) === drafted.stored) {
      errors.push(`Source ${label}: a stored Source ${drafted.stored} holds another repository (${drafted.have}); store this one under another name.`);
    }
  });
  return errors;
}

// storedName is the stored Source an entry is, or will be stored as.
export function storedName(source) {
  return trimmed(source?.stored) || trimmed(source?.alias);
}

// emptySource is a new entry: an address, or a stored Source by its name.
export function emptySource(stored) {
  return stored ? { alias: trimmed(stored.name), stored: "", refKind: "", ref: "", clonePath: "" }
    : { alias: "", stored: "", url: "", refKind: "branch", ref: "", clonePath: "", identity: "" };
}

// withSource adds (index undefined), changes or (patch null) removes a
// source entry. The first change of an undeclared list declares it.
export function withSource(form, index, patch) {
  const sources = [...list(form?.sources)];
  if (index === undefined) sources.push({ ...emptySource(), ...patch });
  else if (patch === null) sources.splice(index, 1);
  else sources[index] = { ...sources[index], ...patch };
  return { ...form, sources };
}

// withProject changes the project entry (an edit's ref).
export function withProject(form, patch) {
  return { ...form, project: { ...(form?.project ?? { alias: projectAlias }), ...patch } };
}

// available lists the sources a role or harness can name: the project, the
// team's entries, then every stored Source no entry shadows.
export function availableSources(form, stored) {
  const out = [];
  const taken = new Set();
  if (form?.project) {
    // A project that refers to a stored Source carries that Source's address, so it matches the Source's own
    // group (#1746).
    const backing = trimmed(form.project.stored) ? list(stored).find(item => item.name === trimmed(form.project.stored)) : undefined;
    out.push({ alias: projectAlias, stored: trimmed(form.project.stored), url: trimmed(form.project.url) || text(backing?.url), refKind: text(form.project.refKind), ref: text(form.project.ref), identity: text(form.project.identity), declared: true });
    taken.add(projectAlias);
  }
  for (const source of list(form?.sources)) {
    const alias = trimmed(source.alias);
    if (!alias || taken.has(alias)) continue;
    taken.add(alias);
    const backing = list(stored).find(item => item.name === storedName(source));
    out.push({ alias, stored: trimmed(source.url) ? "" : storedName(source), url: trimmed(source.url) || text(backing?.url), refKind: text(source.refKind), ref: text(source.ref), identity: trimmed(source.url) ? text(source.identity) : text(backing?.identity), declared: true });
  }
  for (const source of list(stored)) {
    if (taken.has(source.name)) continue;
    taken.add(source.name);
    const ref = refOf(source);
    out.push({ alias: source.name, stored: source.name, url: text(source.url), refKind: ref.kind, ref: ref.value, identity: text(source.identity), declared: false });
  }
  return out;
}

// inspectRequest is how a source's contents are read: a stored Source by its
// name, an entry with an address by that address, its ref and identity.
export function inspectRequest(source) {
  if (!trimmed(source?.stored) && trimmed(source?.url)) {
    const body = withRef({ url: trimmed(source.url) }, source.refKind, source.ref);
    if (trimmed(source.identity)) body.identity = trimmed(source.identity);
    return { path: inspectAPI, body };
  }
  return { path: sourcesAPI(trimmed(source?.stored) || trimmed(source?.alias), "inspect"), body: {} };
}

// cleanPath mirrors Go's path.Clean, which the server compares a declared
// path with a discovered one by (Discover): "./dev" and "dev/" are "dev".
export function cleanPath(value) {
  const raw = text(value);
  if (!raw) return ".";
  const rooted = raw.startsWith("/");
  const parts = [];
  for (const part of raw.split("/")) {
    if (!part || part === ".") continue;
    if (part !== "..") parts.push(part);
    else if (parts.length && parts[parts.length - 1] !== "..") parts.pop();
    else if (!rooted) parts.push("..");
  }
  const joined = parts.join("/");
  return rooted ? `/${joined}` : joined || ".";
}

const other = raw => ({ transport: "other", host: "", path: raw });
const unsafeHost = value => /[\s\p{Cc}]/u.test(value);

// shortHost mirrors gitcred's: "github.com/o/r" is an https address.
function shortHost(raw) {
  if (!raw || raw.includes("://") || raw.startsWith(".")) return "";
  const slash = raw.indexOf("/");
  if (slash < 0) return "";
  const host = raw.slice(0, slash);
  if (!raw.slice(slash + 1).replace(/^\/+|\/+$/g, "") || !host.includes(".") || /[:@]/.test(host) || unsafeHost(raw)) return "";
  return host;
}

// parseRemote mirrors gitcred.ParseRemote, for its transport, host and path.
function parseRemote(value) {
  const raw = trimmed(shortHost(text(value)) ? `https://${text(value)}` : value);
  const scheme = raw.indexOf("://");
  if (scheme >= 0) {
    const kind = raw.slice(0, scheme).toLowerCase();
    const transport = { ssh: "ssh", "git+ssh": "ssh", "ssh+git": "ssh", https: "https", http: "http" }[kind];
    if (!transport) return other(raw);
    let url;
    try { url = new URL(raw); } catch { return other(raw); }
    const host = url.hostname.replace(/^\[|\]$/g, "").toLowerCase();
    if (!host) return other(raw);
    let path = url.pathname;
    try { path = decodeURIComponent(path); } catch { /* keep it encoded */ }
    return { transport, host, path: path.replace(/^\//, "") };
  }
  // scp-like: a colon before any slash, and not a relative path.
  const colon = raw.indexOf(":");
  const slash = raw.indexOf("/");
  if (colon <= 0 || (slash >= 0 && slash < colon) || raw.startsWith(".")) return other(raw);
  let host = raw.slice(0, colon);
  const at = host.lastIndexOf("@");
  const user = at >= 0 ? host.slice(0, at) : "";
  if (at >= 0) host = host.slice(at + 1);
  if (!host || unsafeHost(user + host)) return other(raw);
  return { transport: "ssh", host: host.toLowerCase(), path: raw.slice(colon + 1).replace(/^\//, "") };
}

const repositoryPath = path => path.replace(/^\/+|\/+$/g, "").replace(/\.git$/, "");

// sameAddress mirrors gitcred.SameRepository: two addresses name one
// repository whatever their transport, user and .git suffix.
export function sameAddress(a, b) {
  const ra = parseRemote(a);
  const rb = parseRemote(b);
  if (ra.transport === "other" || rb.transport === "other") return trimmed(a) === trimmed(b);
  return ra.host === rb.host && repositoryPath(ra.path) === repositoryPath(rb.path);
}

// sameRepository reports whether two offered sources (availableSources) are
// one repository: the same stored Source, else the same address (#1746).
export function sameRepository(a, b) {
  if (!a || !b) return false;
  if (a.alias === b.alias) return true;
  if (trimmed(a.stored) && trimmed(a.stored) === trimmed(b.stored)) return true;
  return !!trimmed(a.url) && !!trimmed(b.url) && sameAddress(a.url, b.url);
}

// selectedIndex finds the item that selects a role or harness of a source:
// by the source's alias, or, given available (availableSources), by any
// alias of the same repository (#1746); paths compare cleaned.
export function selectedIndex(items, source, path, available = []) {
  const offered = list(available).find(item => item.alias === source);
  const want = cleanPath(path);
  return list(items).findIndex(item => cleanPath(item.path) === want && (item.source === source || (!!offered && sameRepository(offered, list(available).find(entry => entry.alias === item.source)))));
}

// withInherit switches a list between inheriting the defaults and listing
// its own items. Turning inheritance off starts from the inherited items, so
// nothing changes until the user picks.
// seed, for roles, is the connector catalog of a new team (#1745): a role it
// declares this way starts with every per-role connector on.
export function withInherit(form, field, inherit, inherited = [], seed) {
  const current = form?.[field] ?? { inherit: true, items: [] };
  if (inherit) return { ...form, [field]: { inherit: true, items: [] } };
  const items = current.inherit ? list(inherited).map(item => field === "roles" ? seededRole(roleItem(item), seed) : { name: text(item.name) }) : list(current.items);
  return { ...form, [field]: { inherit: false, items } };
}

function roleItem(role) {
  return {
    name: text(role?.name), source: text(role?.source), path: text(role?.path), harnesses: picksOf(role),
    initialPath: text(role?.initialPath), image: list(role?.image), tasks: role?.tasks ?? { all: true, items: [] },
    connectors: list(role?.connectors).map(item => ({ name: text(item?.name), enabled: !!item?.enabled, identity: text(item?.identity) })),
  };
}

// seededRole gives a role every togglable connector of seed it has no switch
// for, switched on: a role added to a new team starts with all of them
// (#1745), as the server's draft starts its roles. Without seed — an edit,
// or the catalog not read yet — the role is unchanged, so a stored role
// entry keeps what it has.
export function seededRole(role, seed) {
  if (!seed) return role;
  const have = list(role?.connectors);
  const added = list(seed).filter(togglable).map(connector => text(connector.name)).filter(name => name && !have.some(item => item.name === name));
  return added.length ? { ...role, connectors: [...have, ...added.map(name => ({ name, enabled: true, identity: "" }))] } : role;
}

// withRole selects or drops one offered role. A selected role starts with
// every task it declares and, with seed, every per-role connector on.
// available, when given, makes a role selected through another alias of the
// same repository count as selected (#1746): it is not added twice, and
// dropping it drops that entry.
export function withRole(form, role, on, inherited = [], seed, available = []) {
  const next = withInherit(form, "roles", false, inherited, seed);
  const items = [...next.roles.items];
  const at = selectedIndex(items, role.source, role.path, available);
  if (on && at < 0) items.push(seededRole(roleItem({ name: role.name, source: role.source, path: role.path }), seed));
  if (!on && at >= 0) items.splice(at, 1);
  return { ...next, roles: { inherit: false, items } };
}

// withRolePatch changes one selected role's fields.
export function withRolePatch(form, index, patch) {
  const items = list(form?.roles?.items).map((role, i) => i === index ? { ...role, ...patch } : role);
  return { ...form, roles: { ...form.roles, items } };
}

// shellHarness runs a Shell, never a role: no team, role or default picker
// offers it (#1731, #1733).
export const shellHarness = "shell";

// picksOf is a role entry's own harness list (#1733): its harnesses, or the
// one harness a legacy row names; null composes with the team's list.
function picksOf(role) {
  if (Array.isArray(role?.harnesses)) return role.harnesses.map(text).filter(Boolean);
  return text(role?.harness) ? [text(role.harness)] : null;
}

// teamHarnessChoices are the names the team harness picker offers: the
// installed harnesses but shell, and any the form selects already.
export function teamHarnessChoices(installed, selected = []) {
  const names = list(installed).map(text).filter(name => name && name !== shellHarness);
  for (const item of list(selected)) if (text(item?.name) && !names.includes(text(item.name))) names.push(text(item.name));
  return names;
}

// roleHarnessChoices are the harnesses a role row's selector offers (#1733):
// the ones the offered role declares but shell, each with the definition the
// role gives for it, plus any the row selects already. A harness the role
// defines shows its Source and path.
export function roleHarnessChoices(role, offeredRole) {
  const definitions = offeredRole?.definitions ?? {};
  const names = list(offeredRole?.harnesses).map(text).filter(name => name && name !== shellHarness);
  for (const name of list(role?.harnesses)) if (text(name) && !names.includes(text(name))) names.push(text(name));
  return names.map(name => {
    const definition = definitions[name];
    return definition ? { name, definition: { source: text(definition.source), path: text(definition.path) } } : { name };
  });
}

// withRoleHarnessesInherit switches a role row between the team's harnesses
// (null) and its own list. Its own list starts from the harnesses the row
// composes with now (start), so nothing changes until the user picks.
export function withRoleHarnessesInherit(form, index, inherit, start = []) {
  return withRolePatch(form, index, { harnesses: inherit ? null : [...new Set(list(start).map(text).filter(Boolean))] });
}

// withRoleHarness selects or drops one harness of a role row's own list.
export function withRoleHarness(form, index, name, on) {
  const role = list(form?.roles?.items)[index];
  const items = list(role?.harnesses).filter(item => item !== name);
  if (on) items.push(name);
  return withRolePatch(form, index, { harnesses: items });
}

// withHarness selects or drops one installed harness, by name (#1731).
export function withHarness(form, name, on, inherited = []) {
  const next = withInherit(form, "harnesses", false, inherited);
  const items = [...next.harnesses.items];
  const at = items.findIndex(item => text(item?.name) === name);
  if (on && at < 0) items.push({ name });
  if (!on && at >= 0) items.splice(at, 1);
  return { ...next, harnesses: { inherit: false, items } };
}

// imageList reads a comma list of image capabilities.
export function imageList(value) {
  return text(value).split(",").map(item => item.trim()).filter(Boolean);
}

// Schedule switch states: on (suspend false), off (suspend true), or the
// role's own (suspend null).
export function switchOf(task) {
  if (task?.suspend === true) return "off";
  if (task?.suspend === false) return "on";
  return "role";
}
export function suspendOf(state) {
  if (state === "off") return true;
  if (state === "on") return false;
  return null;
}

// roleHarnesses are the harnesses a role's tasks render a Config on, for the
// per-harness schedule switches (#1668): the role row's own list when it has
// one (#1733); else the team's harnesses (the form's, or the inherited ones),
// narrowed to the harnesses the offered role declares when that list is known,
// or else to the harnesses of the role's task Configs (configured, by label). A harness that already
// has an override on one of the role's tasks is always listed, so an override
// is never hidden.
export function roleHarnesses(form, role, offeredRole, inherited = [], configured = []) {
  let names;
  const picks = picksOf(role);
  if (picks) names = picks;
  else {
    const items = form?.harnesses?.inherit ? list(inherited) : list(form?.harnesses?.items);
    names = items.map(item => text(item?.name)).filter(Boolean);
    const offered = list(offeredRole?.harnesses).map(text).filter(Boolean);
    const rendered = list(configured).filter(task => !task?.role || task.role === role?.name).map(task => text(task?.harness)).filter(Boolean);
    const narrow = offered.length ? offered : rendered;
    if (narrow.length) names = names.filter(name => narrow.includes(name));
  }
  for (const task of list(role?.tasks?.items)) {
    for (const name of Object.keys(task?.harnesses ?? {})) if (!names.includes(name)) names.push(name);
  }
  return [...new Set(names)];
}

// harnessSwitchOf is a per-harness switch: same (the task's), on or off.
function harnessSwitchOf(override) {
  const state = switchOf(override);
  return state === "role" ? "same" : state;
}

// taskRows lists a role's tasks for the Tasks step: every task the role
// declares (from an inspected source, else the team's task Configs), and any
// the form selects that neither names. Each row carries the role's defaults
// as placeholders, and one entry per harness (roleHarnesses) with that
// harness's switch and override schedule.
export function taskRows(role, offered, configured, harnesses = []) {
  const names = [];
  const add = name => { if (name && !names.includes(name)) names.push(name); };
  list(offered).forEach(task => add(text(task?.name)));
  list(configured).forEach(task => add(text(task?.task ?? task?.name)));
  const items = list(role?.tasks?.items);
  items.forEach(task => add(text(task.name)));
  const all = role?.tasks?.all !== false;
  return names.map(name => {
    const defaults = list(offered).find(task => task.name === name) ?? {};
    const configuredTask = list(configured).find(task => text(task?.task ?? task?.name) === name);
    const item = items.find(task => task.name === name);
    return {
      name, selected: all || !!item,
      schedule: text(item?.schedule), switch: switchOf(item), args: text(item?.args),
      roleSchedule: text(defaults.schedule) || text(configuredTask?.schedule?.cron), roleSuspend: defaults.schedule ? !!defaults.suspend : !!configuredTask?.schedule?.suspend,
      roleArgs: text(defaults.args),
      harnesses: list(harnesses).map(harness => ({ name: harness, switch: harnessSwitchOf(item?.harnesses?.[harness]), schedule: text(item?.harnesses?.[harness]?.schedule) })),
    };
  });
}

// withTask changes one task of a role: patch.selected selects or drops it,
// other fields set its overrides. patch.harness with patch.switch (same, on
// or off) sets that harness's override instead (#1668): its schedule is
// kept, and an override left with neither is removed. A role that selected
// every task lists them all first (known), so changing one keeps the others
// selected.
export function withTask(form, roleIndex, name, patch, known) {
  return withRolePatch(form, roleIndex, { tasks: taskSelection(form.roles.items[roleIndex].tasks, name, patch, known) });
}

function taskSelection(tasks, name, patch, known) {
  let items = tasks?.all !== false ? list(known).map(task => ({ name: text(task), suspend: null })) : list(tasks?.items).map(task => ({ ...task }));
  const at = items.findIndex(task => task.name === name);
  if (patch.selected === false) {
    items = items.filter(task => task.name !== name);
    return { all: false, items };
  }
  const current = at >= 0 ? items[at] : { name, suspend: null };
  const next = { ...current };
  if ("schedule" in patch) next.schedule = text(patch.schedule);
  if ("args" in patch) next.args = text(patch.args);
  if ("harness" in patch) Object.assign(next, harnessOverride(next.harnesses, patch.harness, patch.switch));
  else if ("switch" in patch) next.suspend = suspendOf(patch.switch);
  if (at >= 0) items[at] = next; else items.push(next);
  return { all: false, items };
}

// harnessOverride is a task's harnesses map with one harness's switch set;
// harnesses is undefined when no override is left.
function harnessOverride(overrides, harness, state) {
  const out = { ...(overrides ?? {}) };
  const schedule = text(out[harness]?.schedule);
  const suspend = suspendOf(state === "same" ? "role" : state);
  if (suspend === null && !schedule) delete out[harness];
  else out[harness] = schedule ? { schedule, suspend } : { suspend };
  return { harnesses: Object.keys(out).length ? out : undefined };
}

// withAllTasks selects every task the role declares again.
export function withAllTasks(form, roleIndex) {
  return withRolePatch(form, roleIndex, { tasks: { all: true, items: [] } });
}

const cronWords = ["@hourly", "@daily", "@weekly", "@monthly"];
// cronErrors checks a schedule the way kukeond reads one: five fields, or
// @hourly, @daily, @weekly, @monthly.
export function cronErrors(value) {
  const cron = trimmed(value);
  if (!cron || cronWords.includes(cron)) return [];
  const fields = cron.split(/\s+/);
  if (fields.length !== 5 || !fields.every(field => /^[0-9*,/\-A-Za-z?]+$/.test(field))) return [`"${cron}" is not a five-field cron expression or @hourly, @daily, @weekly, @monthly.`];
  return [];
}

// rolesErrors lists the problems of the Roles step.
export function rolesErrors(form) {
  const errors = [];
  if (form?.roles && !form.roles.inherit && !list(form.roles.items).length) errors.push("Select at least one role, or use the default roles.");
  if (form?.harnesses && !form.harnesses.inherit && !list(form.harnesses.items).length) errors.push("Select at least one harness, or use the default harnesses.");
  const names = new Set();
  for (const role of list(form?.roles?.items)) {
    if (!validName(role.name)) errors.push(`Role ${role.name || role.path}: a name is lowercase letters, digits, dots and hyphens.`);
    else if (names.has(role.name)) errors.push(`Role ${role.name} is selected twice; rename one.`);
    names.add(role.name);
    if (!initialPathValid(trimmed(role.initialPath))) errors.push(`Role ${role.name}: the initial path is $HOME, $HOME/<directory> or a clean absolute path (letters, digits, _, ., / and -).`);
    if (Array.isArray(role.harnesses) && !role.harnesses.length) errors.push(`Role ${role.name}: select at least one harness, or use the team's harnesses.`);
  }
  // The server refuses two harnesses of one name too (validate.go, unique).
  const harnesses = new Set();
  for (const harness of list(form?.harnesses?.items)) {
    if (harnesses.has(harness.name)) errors.push(`Harness ${harness.name} is selected twice; remove one.`);
    harnesses.add(harness.name);
  }
  return errors;
}

// safePath mirrors config.SafePath: a clean absolute Unix path of letters,
// digits, _, ., / and -.
function safePath(value) {
  return /^\/[A-Za-z0-9_./-]+$/.test(value) && value.slice(1).split("/").every(part => part && part !== "." && part !== "..");
}

// initialPathValid mirrors config.validateInitialPath: empty, $HOME,
// $HOME/<subdirectory>, / or a clean absolute path. kukeond expands $HOME.
export function initialPathValid(value) {
  if (value === "" || value === "$HOME" || value === "/") return true;
  return safePath(value.startsWith("$HOME/") ? value.slice("$HOME".length) : value);
}

// tasksErrors lists the problems of the Tasks step.
export function tasksErrors(form) {
  const errors = [];
  for (const role of list(form?.roles?.items)) {
    for (const task of list(role.tasks?.items)) {
      errors.push(...cronErrors(task.schedule).map(message => `${role.name} / ${task.name}: ${message}`));
      for (const [harness, override] of Object.entries(task.harnesses ?? {})) errors.push(...cronErrors(override?.schedule).map(message => `${role.name} / ${task.name} on ${harness}: ${message}`));
    }
  }
  return errors;
}

// stepErrors lists what keeps a step's Next disabled.
export function stepErrors(key, state) {
  switch (key) {
    case "project": return [...projectErrors(state?.project), ...(state?.draft ? [] : ["Read the repository first."])];
    case "sources": return [...(state?.form?.project ? refErrors(state.form.project.refKind, state.form.project.ref) : []), ...sourcesErrors(state?.form, state?.draft?.sources)];
    case "roles": return rolesErrors(state?.form);
    case "tasks": return tasksErrors(state?.form);
    default: return [];
  }
}

// withConnector sets one connector choice; an empty method and identity
// drop it. The first change declares the list. A harness state choice the
// definition carries (`state`, #1685) is kept: this form does not edit it.
export function withConnector(form, name, patch, inherited = {}) {
  const current = form?.connectors ?? { inherit: true, items: {} };
  const items = { ...(current.inherit ? inherited : current.items ?? {}) };
  const next = { ...(items[name] ?? {}), ...patch };
  if (!trimmed(next.method) && !trimmed(next.identity) && !trimmed(next.state)) delete items[name];
  else items[name] = { method: trimmed(next.method), identity: trimmed(next.identity), ...(trimmed(next.state) ? { state: trimmed(next.state) } : {}) };
  return { ...form, connectors: { inherit: false, items } };
}

// togglable reports whether a team can give a role the connector (#1649,
// D3): it authenticates no harness and is not a registry credential.
export function togglable(connector) {
  return !!connector && !trimmed(connector.harness) && connector.delivery !== deliveryRegistry;
}

// roleConnectorRows lists one role's per-role access rows for the
// Credentials step: one per connector a team can give a role, with the
// form's switch and identity. A connector the role's Configs resolve while
// the team does not ask for it (the team view's rows, setByTeam false) is
// required: the role's definition or harness asks for it, and it has no
// switch.
export function roleConnectorRows(role, connectors, viewRows = []) {
  const items = list(role?.connectors);
  return list(connectors).filter(togglable).map(connector => {
    const name = text(connector.name);
    const item = items.find(entry => entry.name === name);
    const rows = list(viewRows).filter(row => row.role === text(role?.name) && row.connector === name);
    return {
      name, title: text(connector.title) || name, enabled: !!item?.enabled, identity: text(item?.identity),
      required: !item?.enabled && rows.some(row => !row.setByTeam),
      states: rows.map(row => ({ config: text(row.config), state: text(row.state), fill: text(row.fill) })),
    };
  });
}

// withRoleConnector switches a connector on or off for one selected role,
// or sets its identity ("" is the scope defaults). The request body is the
// form: the server changes the role entry only where an item differs from
// the stored team.
export function withRoleConnector(form, roleIndex, name, patch) {
  const items = list(form?.roles?.items);
  const role = items[roleIndex];
  if (!role) return form;
  const connectors = list(role.connectors).map(item => ({ ...item }));
  const at = connectors.findIndex(item => item.name === name);
  const current = at >= 0 ? connectors[at] : { name, enabled: false, identity: "" };
  const next = { ...current };
  if ("enabled" in patch) next.enabled = !!patch.enabled;
  if ("identity" in patch) next.identity = trimmed(patch.identity);
  if (at >= 0) connectors[at] = next; else connectors.push(next);
  return withRolePatch(form, roleIndex, { connectors });
}

// withConnectorsInherit switches the connector choices between the
// defaults' and the team's own. Turning inheritance off starts from
// inherited, the defaults' choices (#1746), so nothing changes until the
// user picks.
export function withConnectorsInherit(form, inherit, inherited = {}) {
  if (inherit) return { ...form, connectors: { inherit: true, items: {} } };
  const current = form?.connectors ?? { inherit: true, items: {} };
  const items = current.inherit ? Object.fromEntries(Object.entries(inherited ?? {}).map(([name, choice]) => [name, { ...choice }])) : { ...(current.items ?? {}) };
  return { ...form, connectors: { inherit: false, items } };
}

// createBody is the POST /api/teams{,/preview} body of a new team: the
// Project step's inputs, the form, and the draft's declaration unchanged.
export function createBody(project, draft, form, force = false) {
  const out = draftPayload(project);
  delete out.useRepoFile;
  delete out.declaration;
  out.name = trimmed(form?.name) || trimmed(draft?.name);
  out.form = { ...form, name: out.name };
  out.declaration = text(draft?.declaration);
  // The team then uses the repository's kuketeam.yaml, which an update reads (#1849).
  if (draft?.origin?.kind === repositoryOrigin) out.fromRepository = true;
  if (force) out.force = true;
  return out;
}

// editBody is the body of an edit through the form (kuke team apply -f).
export function editBody(name, form) {
  return { name: trimmed(name), form: { ...form, name: trimmed(name) } };
}

// gitIdentities lists the stored git identities a source can be fetched
// with: in realm default, by name, the Secrets of the connectors the catalog
// delivers as git.
export function gitIdentities(secrets, connectors) {
  const git = list(connectors).filter(connector => connector?.delivery === deliveryGit).map(connector => text(connector.name));
  return list(secrets)
    .filter(doc => git.includes(text(doc?.spec?.connector)) && text(doc?.metadata?.realm) === "default" && !trimmed(doc?.metadata?.space) && !trimmed(doc?.metadata?.cell) && trimmed(doc?.metadata?.name))
    .map(doc => doc.metadata.name)
    .sort();
}

// stateLabel is a draft source's state as a badge.
export function stateLabel(state) {
  return { stored: "stored", new: "new Source", conflict: "conflict", missing: "not stored" }[state] ?? text(state);
}
