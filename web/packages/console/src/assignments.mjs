// The Identities page's Assignments tab (#1790): which identity each team and role authenticates a
// harness with. Rows are the TeamDefaults (All teams), then each team with its roles; columns are the
// connectors that authenticate a harness. A cell writes the existing fields and nothing new:
// TeamDefaults.spec.defaults.connectors.<name>, Team.spec.connectors.<name> or
// Team.spec.roles[].connectors.<name>. No DOM, no network — unit-tested with node --test.

import { deliveryStateVolume, loginIdentitiesFor, loginLoggedIn, loginMethods, loginUnknown, refKey, secretRef } from "./connectors.mjs";

const list = value => Array.isArray(value) ? value : [];
const text = value => typeof value === "string" ? value.trim() : "";
const record = value => value && typeof value === "object" && !Array.isArray(value) ? value : {};

// The values of a cell's picker. An identity value is `id:` followed by its notation.
export const pickInherit = "inherit";
export const pickOwn = "own";
export const pickSystem = "system";
export const pickIdentity = "id:";
export const pickMethod = "method:";

// harnessConnectors are the columns: the connectors that authenticate a harness.
export function harnessConnectors(connectors) { return list(connectors).filter(connector => text(connector?.harness)); }

// defaultMethod is the method a choice without one selects: the connector's default, else its first.
export function defaultMethod(connector) {
  const methods = list(connector?.methods);
  return methods.find(method => method?.default) ?? methods[0];
}
export function methodOf(connector, name) { return name ? list(connector?.methods).find(method => method?.name === name) : defaultMethod(connector); }
// keepsLoginMethod reports whether a choice's method keeps its login in the state volume.
export function keepsLoginMethod(connector, name) { return methodOf(connector, name)?.delivery === deliveryStateVolume; }

// identityNotation writes a Volume or Secret reference the way a team's connector choice names it:
// `name@realm[/space[/stack]]` (config.ParseIdentity).
export function identityNotation(ref) {
  const value = secretRef(ref);
  if (!value) return "";
  return `${value.name}@${[value.realm, value.space, value.stack].filter(Boolean).join("/")}`;
}
// parseNotation reads `name[@realm[/space[/stack]]]`; a bare name is in realm.
export function parseNotation(value, realm = "default") {
  const raw = text(value);
  if (!raw) return undefined;
  const [name, scope] = raw.split("@");
  const [r, space, stack] = (scope ?? realm).split("/");
  return secretRef({ name, realm: r, space, stack });
}
const sameIdentity = (a, b, realm) => !!a && !!b && refKey(parseNotation(a, realm)) === refKey(parseNotation(b, realm));

// normalChoice keeps the fields of a connector choice that are set.
export function normalChoice(choice) {
  const value = record(choice);
  const out = {};
  for (const key of ["method", "identity", "state"]) if (text(value[key])) out[key] = text(value[key]);
  return out;
}
export function sameChoice(a, b) { return JSON.stringify(normalChoice(a)) === JSON.stringify(normalChoice(b)); }

// mergeChoice is compose's: a role entry that names a method replaces the team's choice whole; else it
// fills its empty fields from the team's.
export function mergeChoice(team, role) {
  const t = normalChoice(team), r = normalChoice(role);
  if (r.method) return r;
  return normalChoice({ method: t.method, identity: r.identity || t.identity, state: r.state || t.state });
}

// resolve computes the choice a role ends up with, the way pairPlan.choice does: the role entry over
// the team's choices, whose map — when the team declares none — is the TeamDefaults'. found says whether
// any level chose; without one the role keeps its own state volume and the scope defaults.
// team: { inherit: boolean, items: Record<name, choice> }; role: { set, method, identity, state } | undefined.
export function resolve({ name, defaults, team, role }) {
  const teamMap = team?.inherit ? record(defaults) : record(team?.items);
  const teamChoice = teamMap[name];
  if (role?.set) return { found: true, choice: teamChoice ? mergeChoice(teamChoice, role) : normalChoice(role), from: "role" };
  if (teamChoice) return { found: true, choice: normalChoice(teamChoice), from: team?.inherit ? "defaults" : "team" };
  return { found: false, choice: {}, from: "" };
}

// systemNotation is the System default of a connector's login method: the login identity of the
// default team's agent role (default-agent-<harness>-state), from GET /api/connectors/logins.
export function systemNotation(logins, connector) {
  const login = list(logins).find(item => item?.connector === connector?.name && list(item.usedBy).some(user => user?.role === "default/agent"));
  return login ? identityNotation(login.volume) : "";
}

// pickOf is the picker value of a choice: own per role (a login method with no identity), the System
// default, an identity, or a token method.
export function pickOf(choice, connector, system, realm = "default") {
  const value = normalChoice(choice);
  if (!keepsLoginMethod(connector, value.method)) return `${pickMethod}${value.method ?? defaultMethod(connector)?.name ?? ""}`;
  if (!value.identity) return pickOwn;
  if (system && sameIdentity(value.identity, system, realm)) return pickSystem;
  return `${pickIdentity}${value.identity}`;
}

// choiceOf is the connector choice a picker value writes; state is the token method's harness state.
export function choiceOf(pick, connector, system, state = "") {
  const login = loginMethods(connector)[0]?.name ?? "";
  if (pick === pickOwn) return { method: login };
  if (pick === pickSystem) return { method: login, identity: system };
  if (pick.startsWith(pickIdentity)) return { method: login, identity: pick.slice(pickIdentity.length) };
  if (pick.startsWith(pickMethod)) return normalChoice({ method: pick.slice(pickMethod.length), state });
  return {};
}

// roleRuns reports whether a role runs a connector's harness: the harnesses the team page lists for the role
// (#1733), else its pinned harness, else any of the team's.
export function roleRuns(role, teamHarnesses, connector) {
  const harness = text(connector?.harness);
  if (Array.isArray(role?.harnesses)) return role.harnesses.some(name => text(name) === harness);
  return text(role?.harness) ? text(role.harness) === harness : list(teamHarnesses).some(item => text(item?.name ?? item) === harness);
}

// formRoleChoice is a role's item for a connector in the team form, as the server sends it.
export function formRoleChoice(form, role, connector) {
  const item = list(form?.roles?.items).find(entry => entry?.name === role);
  return list(item?.harnessConnectors).find(entry => entry?.name === connector);
}

// cellState is what one cell shows: its own value (the picker's), and what it resolves to.
export function cellState({ row, connector, defaults, team, system }) {
  const name = connector.name;
  if (row.kind === "defaults") {
    const own = record(defaults)[name];
    return { own: own ? normalChoice(own) : undefined, resolved: { found: !!own, choice: own ? normalChoice(own) : {}, from: own ? "defaults" : "" }, pick: own ? pickOf(own, connector, system) : pickInherit };
  }
  const form = team?.form;
  const teamConnectors = { inherit: !!form?.connectors?.inherit, items: record(form?.connectors?.items) };
  if (row.kind === "team") {
    const own = teamConnectors.inherit ? undefined : teamConnectors.items[name];
    return { own: own ? normalChoice(own) : undefined, resolved: resolve({ name, defaults, team: teamConnectors }), pick: own ? pickOf(own, connector, system) : pickInherit };
  }
  const role = formRoleChoice(form, row.role, name);
  const set = role?.set ? normalChoice(role) : undefined;
  return { own: set, resolved: resolve({ name, defaults, team: teamConnectors, role }), pick: set ? pickOf(set, connector, system) : pickInherit };
}

// withDefaultsChoice is the body of POST /api/team-defaults for one cell of the All teams row: the
// connector's new choice, or null to remove it.
export function defaultsBody(name, choice) { return { connectors: { [name]: choice && Object.keys(normalChoice(choice)).length ? normalChoice(choice) : null } }; }

// nextDefaults is the TeamDefaults' connector map after one change.
export function nextDefaults(defaults, name, choice) {
  const out = { ...record(defaults) };
  if (choice) out[name] = normalChoice(choice); else delete out[name];
  return out;
}

const sameMap = (a, b) => {
  const keys = new Set([...Object.keys(record(a)), ...Object.keys(record(b))]);
  return [...keys].every(key => record(a)[key] && record(b)[key] && sameChoice(record(a)[key], record(b)[key]));
};

// withTeamChoice is the team form after one cell of a team row changes. A team that inherits the
// defaults' choices declares them once it picks — the defaults' entries are copied so nothing else
// changes — and returns to inheriting when its map equals the defaults' again. Inherit (choice
// undefined) puts back the defaults' entry for the connector.
export function withTeamChoice(form, name, choice, defaults) {
  const current = form.connectors.inherit ? { ...record(defaults) } : { ...record(form.connectors.items) };
  if (choice) current[name] = normalChoice(choice);
  else if (record(defaults)[name]) current[name] = normalChoice(record(defaults)[name]);
  else delete current[name];
  const inherit = sameMap(current, defaults);
  return { ...form, connectors: { inherit, items: inherit ? {} : current } };
}

// withRoleChoice is the team form after one cell of a role row changes: the role item's harness
// connector is set to the choice, or unset (Inherit). A team that inherits its roles declares the
// defaults' roles first (inheritedRoles, the defaults' role form items), so only this role changes.
export function withRoleChoice(form, role, name, choice, inheritedRoles) {
  const roles = form.roles.inherit ? { inherit: false, items: structuredClone(list(inheritedRoles)) } : { ...form.roles, items: list(form.roles.items) };
  const items = roles.items.map(item => {
    if (item?.name !== role) return item;
    const harness = list(item.harnessConnectors).some(entry => entry?.name === name) ? list(item.harnessConnectors) : [...list(item.harnessConnectors), { name, set: false }];
    return { ...item, harnessConnectors: harness.map(entry => entry?.name !== name ? entry : choice ? { name, set: true, ...normalChoice(choice) } : { name, set: false }) };
  });
  return { ...form, roles: { ...roles, items } };
}

// inheritingTeams are the teams a change of the defaults' connector choices recomposes: those that
// declare no connectors of their own.
export function inheritingTeams(teams) {
  return list(teams).filter(team => team?.form?.connectors?.inherit).map(team => text(team.summary?.name)).filter(Boolean);
}

// The groups of identityOptions (#1812): a login identity meant to be shared — the System default
// among them — or the own login of another stored team's role (`<team>-<role>-<harness>-state`).
export const groupShared = "shared";
export const groupSystem = "system";
export const groupOwn = "own";

// identityOptions are the identities a connector's cell offers: the login identities of a login method,
// by notation, with their status and group; the System default is offered separately. ownNames are the
// own-login Volume names of the stored teams' roles (ownLoginNames); exclude is the notation or name of
// the row's own Volume, which "Its own login" stands for and is not listed.
export function identityOptions(logins, connector, system, { ownNames = [], exclude = "" } = {}) {
  const own = new Set(list(ownNames));
  return list(logins).filter(item => item?.connector === connector?.name && secretRef(item.volume))
    .map(item => ({ value: identityNotation(item.volume), label: item.volume.name, state: text(item.login?.state), group: own.has(item.volume.name) ? groupOwn : groupShared, ...(item.host === true ? { host: true } : {}) }))
    .filter(item => item.value !== system && (!exclude || (item.value !== exclude && item.label !== exclude)))
    .sort((a, b) => a.value.localeCompare(b.value));
}

// pickerGroups are the login identity select of the Change editor (#1812): Shared first, the System
// default leading it by name, then Other roles' own logins. Every login identity of the connector but the
// row's own stays selectable: kukeon does not decide which roles may share one (#1789, #1790).
export function pickerGroups(logins, connector, system, options = {}) {
  const items = identityOptions(logins, connector, system, options);
  const ref = parseNotation(system);
  const systemItem = ref ? loginIdentitiesFor(logins, connector?.name).find(item => refKey(item.volume) === refKey(ref)) : undefined;
  const shared = [
    ...(system ? [{ value: pickSystem, label: `${ref?.name ?? system} (System default)`, state: systemItem?.state ?? "", group: groupSystem }] : []),
    ...items.filter(item => item.group === groupShared).map(item => ({ ...item, value: `${pickIdentity}${item.value}` })),
  ];
  const own = items.filter(item => item.group === groupOwn).map(item => ({ ...item, value: `${pickIdentity}${item.value}` }));
  return [{ key: groupShared, label: "Shared", items: shared }, { key: groupOwn, label: "Other roles' own logins", items: own }].filter(group => group.items.length);
}

// ownVolumeName is the Volume a role keeps its harness state in when nothing chooses another:
// `<team>-<role>-<harness>-state` (pairPlan.stateVolume, pkg/team/compose/bind.go).
export function ownVolumeName(team, role, connector) {
  const harness = text(connector?.harness);
  return text(team) && text(role) && harness ? `${text(team)}-${text(role)}-${harness}-state` : "";
}
// ownLoginNames are the own Volume names of every role of the stored teams, for one connector.
export function ownLoginNames(teams, connector) {
  return list(teams).flatMap(team => list(team?.view?.roles?.items).map(role => ownVolumeName(team?.summary?.name, role?.name, connector))).filter(Boolean);
}

// ruleText words a cell's own value — the rule it sets — for a team or All teams row (#1812): the level
// above, each role its own, the System default, a login identity's name, or a token method.
export function ruleText(pick, choice, connector, system, kind) {
  if (pick === pickInherit) return kind === "defaults" ? "each role its own" : kind === "team" ? "same as All teams" : "same as the team";
  if (pick === pickOwn) return kind === "role" ? "its own login" : "each role its own";
  if (pick === pickSystem) return `${parseNotation(system)?.name ?? "System default"} (System default)`;
  if (pick.startsWith(pickIdentity)) return pick.slice(pickIdentity.length).split("@")[0];
  const value = normalChoice(choice);
  return `${pick.slice(pickMethod.length)}${value.state ? ` · ${value.state}` : ""}`;
}

// The Assignments screens (Overview · Edit · Review): one harness connector at a time. A draft is the
// Edit screen's pending choices for one connector — defaults, the All teams choice, and rows, the team
// (`team:<team>`) and role (`role:<team>/<role>`) exceptions — each { pick, choice }, choice undefined for
// pickInherit (the row follows the level above again). Nothing is written until Review applies it.

// applyDrafts is what a draft writes: the TeamDefaults' connector map after it, whether it changed, and
// the form of each team the draft edits (forms: team name → form). A team exception is computed against
// the new defaults, so a team that inherits them keeps inheriting when it picks the same thing.
export function applyDrafts({ defaults, teams, connector, drafts, inheritedRoles }) {
  const name = connector?.name;
  const defaultsChanged = !!drafts?.defaults;
  const next = defaultsChanged ? nextDefaults(defaults, name, drafts.defaults.choice) : { ...record(defaults) };
  const forms = new Map();
  const keys = Object.keys(record(drafts?.rows)).sort((a, b) => (a.startsWith("team:") ? 0 : 1) - (b.startsWith("team:") ? 0 : 1));
  for (const key of keys) {
    const draft = drafts.rows[key];
    const path = key.slice(key.indexOf(":") + 1);
    const [teamName, roleName] = path.split("/");
    const team = list(teams).find(item => text(item?.summary?.name) === teamName);
    if (!team?.form) continue;
    const form = forms.get(teamName) ?? team.form;
    forms.set(teamName, key.startsWith("team:") ? withTeamChoice(form, name, draft.choice, next) : withRoleChoice(form, roleName, name, draft.choice, inheritedRoles));
  }
  return { defaults: next, defaultsChanged, forms };
}

// teamsAfter are the teams with the forms a draft writes.
export function teamsAfter(teams, forms) {
  return list(teams).map(team => forms?.has?.(text(team?.summary?.name)) ? { ...team, form: forms.get(team.summary.name) } : team);
}

// targetOf is what a role resolves to, in words the screens show: a login identity — named, with its
// state and Volume when GET /api/connectors/logins lists it — or a token method. id tells targets apart:
// the same name in two scopes is two login identities, so a login's id is its full reference. An own login
// not created yet has no scope to read: its id is its name, which holds its team and role.
export function targetOf(resolved, connector, team, role, logins, realm = "default") {
  const choice = normalChoice(resolved?.choice);
  if (!keepsLoginMethod(connector, choice.method)) {
    const name = `token ${choice.method ?? ""}${choice.state ? ` · ${choice.state}` : ""}`.trim();
    return { kind: "token", id: name, name, state: "" };
  }
  const items = loginIdentitiesFor(logins, connector?.name);
  const ref = choice.identity ? parseNotation(choice.identity, realm) : undefined;
  const name = ref?.name ?? ownVolumeName(team, role, connector);
  const item = ref ? items.find(entry => refKey(entry.volume) === refKey(ref)) : items.find(entry => entry.volume.name === name);
  return { kind: "login", id: refKey(item?.volume ?? ref) || name, name, notation: identityNotation(item?.volume ?? ref), own: !ref, state: item?.state ?? "", found: !!item, volume: item?.volume, method: item?.method ?? "", session: item?.session, ...(item?.host ? { host: true, hostPath: item.hostPath } : {}) };
}

// roleTargets are the roles that run a connector's harness, each with what it resolves to.
export function roleTargets({ defaults, teams, connector, logins, system }) {
  const out = [];
  for (const team of list(teams)) {
    const teamName = text(team?.summary?.name);
    if (!teamName || !team.form) continue;
    for (const role of list(team.view?.roles?.items)) {
      if (!roleRuns(role, team.view?.harnesses?.items, connector)) continue;
      const row = { key: `role:${teamName}/${role.name}`, kind: "role", team: teamName, role: text(role.name), label: text(role.name) };
      const state = cellState({ row, connector, defaults, team, system });
      out.push({ key: row.key, team: teamName, role: row.role, target: targetOf(state.resolved, connector, teamName, row.role, logins) });
    }
  }
  return out;
}

// exceptionsOf are the teams and roles that choose for a connector themselves, instead of following the
// level above: their row key, what they set (pick, choice) and that rule in words.
export function exceptionsOf({ defaults, teams, connector, system }) {
  const out = [];
  for (const team of list(teams)) {
    const teamName = text(team?.summary?.name);
    if (!teamName || !team.form) continue;
    const teamRow = { key: `team:${teamName}`, kind: "team", team: teamName, label: teamName };
    const own = cellState({ row: teamRow, connector, defaults, team, system });
    if (own.own) out.push({ key: teamRow.key, kind: "team", team: teamName, role: "", pick: own.pick, choice: own.own, text: ruleText(own.pick, own.own, connector, system, "team") });
    for (const role of list(team.view?.roles?.items)) {
      if (!roleRuns(role, team.view?.harnesses?.items, connector)) continue;
      const row = { key: `role:${teamName}/${role.name}`, kind: "role", team: teamName, role: text(role.name), label: text(role.name) };
      const state = cellState({ row, connector, defaults, team, system });
      if (state.own) out.push({ key: row.key, kind: "role", team: teamName, role: row.role, pick: state.pick, choice: state.own, text: ruleText(state.pick, state.own, connector, system, "role") });
    }
  }
  return out;
}

// defaultOf is the All teams choice of a connector: its pick and that rule in words.
export function defaultOf({ defaults, connector, system }) {
  const own = record(defaults)[connector?.name];
  const pick = own ? pickOf(own, connector, system) : pickInherit;
  return { pick, choice: own ? normalChoice(own) : undefined, text: own ? ruleText(pick, own, connector, system, "defaults") : "each role its own login" };
}

// targetLabels are how a screen names each login identity it shows, by target id: its name, or its notation
// (`name@realm/space/stack`) when another one shown has the same name.
export function targetLabels(targets) {
  const shown = new Map(list(targets).filter(target => target?.kind === "login").map(target => [target.id, target]));
  const names = [...shown.values()].map(target => target.name);
  return new Map([...shown].map(([id, target]) => [id, names.filter(name => name === target.name).length > 1 && target.notation ? target.notation : target.name]));
}

// harnessSummary is the Overview card of a connector: the default every agent uses, how many teams and
// roles choose otherwise, and the problems — login identities roles use that hold no login, each with the
// roles using it. A login whose state is unknown (a host login folder nothing here can read) is no problem.
export function harnessSummary({ defaults, teams, connector, logins, system }) {
  const targets = roleTargets({ defaults, teams, connector, logins, system });
  const labels = targetLabels(targets.map(item => item.target));
  const problems = new Map();
  for (const item of targets) {
    if (item.target.kind !== "login" || item.target.state === loginLoggedIn || item.target.state === loginUnknown) continue;
    const entry = problems.get(item.target.id) ?? { id: item.target.id, name: item.target.name, label: labels.get(item.target.id), state: item.target.state, found: item.target.found, volume: item.target.volume, method: item.target.method, session: item.target.session, roles: [] };
    entry.roles.push(`${item.team}/${item.role}`);
    problems.set(item.target.id, entry);
  }
  return { default: defaultOf({ defaults, connector, system }), exceptions: exceptionsOf({ defaults, teams, connector, system }).length, problems: [...problems.values()].sort((a, b) => a.label.localeCompare(b.label)) };
}

// draftChanges are the roles whose identity a draft changes, before → after, for Review: another
// identity of the same name, in another scope, is a change too.
export function draftChanges(before, after) {
  const was = new Map(list(before).map(item => [item.key, item]));
  return list(after).filter(item => was.get(item.key)?.target.id !== item.target.id)
    .map(item => ({ key: item.key, team: item.team, role: item.role, from: was.get(item.key)?.target, to: item.target }));
}

// sharedAfter are the login identities several roles would use after a draft, among those it changes:
// the roles of the stored teams that resolve to one, and the other roles already using it (usedBy in GET
// /api/connectors/logins, which names roles no team lists, such as kuke/majordomo).
export function sharedAfter(after, changes, logins) {
  const changed = new Map(list(changes).filter(item => item.to?.kind === "login").map(item => [item.to.id, item.to]));
  const listed = new Set(list(after).map(item => `${item.team}/${item.role}`));
  const out = [];
  for (const [id, target] of changed) {
    const roles = new Set(list(after).filter(item => item.target.kind === "login" && item.target.id === id).map(item => `${item.team}/${item.role}`));
    const login = target.volume ? list(logins).find(item => refKey(item?.volume) === refKey(target.volume)) : undefined;
    for (const user of list(login?.usedBy)) if (text(user?.role) && !listed.has(text(user.role))) roles.add(text(user.role));
    if (roles.size > 1) out.push({ id, name: target.name, roles: [...roles].sort() });
  }
  return out;
}

// choiceOptions are the choices of one select of the Edit screen, for the All teams default, a team or
// a role: following the level above or each role its own, the login identities (the System default
// first), and the token methods. Each is { value: a pick, label, group }.
// Each login identity says whether it is this host's login folder or a standalone login (#1878); with
// hostRefusal (hostRefusalOf) a host one is listed disabled, since the team or role cannot use it.
export function choiceOptions(logins, connector, system, { kind, team = "", role = "", ownNames = [], hostRefusal = "" } = {}) {
  const own = kind === "role" ? ownVolumeName(team, role, connector) : "";
  const first = kind === "defaults" ? [{ value: pickInherit, label: "Each role its own login", group: "" }]
    : kind === "team" ? [{ value: pickOwn, label: "Each role its own login", group: "" }]
      : [{ value: pickOwn, label: `Its own login (${own})`, group: "" }];
  const hosts = new Set(loginIdentitiesFor(logins, connector?.name).filter(item => item.host).map(item => refKey(item.volume)));
  // The System default item names its identity by the system notation.
  const isHost = item => item.host === true || (item.value === pickSystem && hosts.has(refKey(parseNotation(system) ?? {})));
  const identities = loginMethods(connector).length ? pickerGroups(logins, connector, system, { ownNames, exclude: own }).flatMap(group => group.items.map(item => {
    const host = isHost(item);
    const refused = host && !!text(hostRefusal);
    return { value: item.value, label: `${item.label}${host ? " (host)" : ""}${item.state ? ` — ${item.state}` : ""}${refused ? " — not for this role" : ""}`, group: group.label, ...(refused ? { disabled: true } : {}) };
  })) : [];
  const tokens = list(connector?.methods).filter(method => !keepsLoginMethod(connector, method?.name)).map(method => ({ value: `${pickMethod}${method.name}`, label: `Token: ${method.name}`, group: "Tokens" }));
  return [...(loginMethods(connector).length ? first : []), ...identities, ...tokens];
}

// hostRefusalOf says why a team, or one of its roles, cannot use a host login identity (#1878): a role
// that runs the connector's harness and does not declare spec.hostIdentity (the team view's
// roles[].hostIdentity). Empty when it can, and for the All teams default, which kukeon checks per team when
// it is applied.
export function hostRefusalOf(teams, team, role, connector) {
  const view = list(teams).find(item => item?.summary?.name === team);
  if (!view) return "";
  const roles = list(view?.view?.roles?.items).filter(item => (!role || item?.name === role) && roleRuns(item, view?.view?.harnesses?.items, connector));
  const refused = roles.filter(item => item?.hostIdentity !== true).map(item => item.name);
  if (!refused.length) return "";
  return refused.length === 1 ? `Role ${refused[0]} does not declare spec.hostIdentity, so it cannot use a host login identity.`
    : `Roles ${refused.join(", ")} do not declare spec.hostIdentity, so they cannot use a host login identity.`;
}
