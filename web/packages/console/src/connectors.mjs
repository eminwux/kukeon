// Pure logic of the connectors UI (#1548, §7). A connector is data: every
// function here works on whatever GET /api/connectors, the Secret catalog and a
// Config's status.connectors return, and none names a connector. The only
// closed sets the UI may branch on live here as constants — the delivery
// handlers, the identity field types and the Secret types — so no other module
// spells them. No DOM, no network — unit-tested with node --test.

// Delivery handlers: how an identity reaches a cell.
export const deliveryEnv = "env";
export const deliveryFile = "file";
export const deliveryStateVolume = "stateVolume";
export const deliveryGit = "git";
export const deliveryRegistry = "registry";

// Identity field types: how the string in Secret.spec.identity is read.
export const fieldString = "string";
export const fieldList = "list";
export const fieldPerson = "person";
export const fieldSecret = "secret";

// Secret types an identity is stored as.
export const secretOpaque = "opaque";
export const secretBasicAuth = "basic-auth";
export const secretSSHKey = "ssh-key";

// Levels a default may be set at, shallowest first: a deeper level wins.
export const scopeLevels = ["realm", "space", "stack"];
export const stateResolved = "resolved";
// A connector whose method a cell picked: it resolves in the preview (#1551).
export const statePending = "pending";
// The label `kuke team` stamps on the Configs it renders.
export const teamLabel = "kukeon.io/team";
// An open Config coordinate lands in the scope of this name.
export const defaultScopeName = "default";
// Login states of a login identity (#1685): whether its Volume holds a login.
// A host login identity's state is unknown when nothing here can read its
// folder (#1877): not a missing login.
export const loginLoggedIn = "logged in";
export const loginEmpty = "empty";
export const loginUnknown = "unknown";
// Where a harness keeps its state: in the state volume, or nowhere that
// outlives the cell.
export const harnessPersistent = "persistent";
export const harnessEphemeral = "ephemeral";
export const harnessStates = [harnessPersistent, harnessEphemeral];

const list = value => Array.isArray(value) ? value : [];
const text = value => typeof value === "string" ? value : "";
const trimmed = value => text(value).trim();

// takesIdentity reports whether a delivery is filled by a stored identity a
// default, a Config or a cell can choose. A login kept in the state volume has
// none, and a registry credential is bound per server on the Realm.
export function takesIdentity(delivery) {
  return delivery === deliveryEnv || delivery === deliveryFile || delivery === deliveryGit;
}

// secretRef normalizes a Secret reference to the coordinates the API accepts
// (name and realm, space and stack optional); undefined when it names nothing.
export function secretRef(value) {
  const name = trimmed(value?.name);
  const realm = trimmed(value?.realm);
  if (!name || !realm) return undefined;
  const out = { name, realm };
  if (trimmed(value.space)) out.space = trimmed(value.space);
  if (out.space && trimmed(value.stack)) out.stack = trimmed(value.stack);
  return out;
}
export function refKey(value) {
  const ref = secretRef(value);
  return ref ? JSON.stringify([ref.realm, ref.space ?? "", ref.stack ?? "", ref.name]) : "";
}
export function sameRef(a, b) { return refKey(a) === refKey(b); }
export function refScope(value) {
  const ref = secretRef(value);
  return ref ? [ref.realm, ref.space, ref.stack].filter(Boolean) : [];
}
// refLabel is how an identity is named in text: "name — realm / space / stack".
export function refLabel(value) {
  const ref = secretRef(value);
  return ref ? `${ref.name} — ${refScope(ref).join(" / ")}` : "";
}
// formatSecretReference writes a reference the way a `secret` identity field
// stores it: name[@realm[/space[/stack]]].
export function formatSecretReference(value) {
  const ref = secretRef(value);
  return ref ? `${ref.name}@${refScope(ref).join("/")}` : "";
}

// deliveryText describes a delivery handler — the closed set the UI may branch on.
export function deliveryText(item) {
  const delivery = text(item?.delivery);
  return delivery === deliveryEnv ? `environment variable ${text(item.envName)}`.trim()
    : delivery === deliveryFile ? `file ${text(item.mountPath)}`.trim()
    : delivery === deliveryStateVolume ? "login kept in a login identity (a Volume mounted as the harness state directory)"
    : delivery === deliveryGit ? "the cell's git identity (author, committer, credentials, signing)"
    : delivery === deliveryRegistry ? "image pulls of a Realm"
    : delivery;
}

// identitiesFor lists the identities of one connector: the Secrets tagged with
// its name. Only the readable part of a Secret is ever looked at.
export function identitiesFor(secrets, connector) {
  return list(secrets)
    .filter(doc => trimmed(doc?.metadata?.name) && trimmed(doc.metadata.realm) && !trimmed(doc.metadata.cell) && !!connector && text(doc.spec?.connector) === connector)
    .map(doc => ({
      name: doc.metadata.name, realm: doc.metadata.realm, space: text(doc.metadata.space), stack: text(doc.metadata.stack),
      type: text(doc.spec?.type) || secretOpaque,
      identity: Object.fromEntries(Object.entries(doc.spec?.identity ?? {}).filter(([, value]) => typeof value === "string")),
    }))
    .sort((a, b) => [a.realm, a.space, a.stack, a.name].join("/").localeCompare([b.realm, b.space, b.stack, b.name].join("/")));
}

// connectorStatuses is what a Config (or a preview) reports for the connectors
// it requires.
export function connectorStatuses(config) { return list(config?.status?.connectors).filter(status => text(status?.connector)); }
// blocksCells mirrors the daemon: a cell cannot be created while a required
// connector has no identity, or while a named identity cannot be used.
export function blocksCells(status) {
  return !!status && status.state !== stateResolved && (status.required === true || !!status.identity);
}
export function blockingConnectors(config) { return connectorStatuses(config).filter(blocksCells); }
export function connectorTitle(status) { return text(status?.title) || text(status?.connector); }
// originLabel says where an identity comes from: a Realm, Space or Stack
// default, the Config's own pick (a team's, for a team-owned Config) or the
// pick made for one cell.
export function originLabel(origin, team = "") {
  const level = text(origin);
  if (scopeLevels.includes(level)) return `${level[0].toUpperCase()}${level.slice(1)} default`;
  if (level === "config") return team ? `set by team ${team}` : "picked for this Config";
  if (level === "cell") return "picked for this cell";
  return level;
}
// teamOf names the team that owns a Config; `kuke create team` re-renders such a
// Config, so its identities are shown read-only.
export function teamOf(config) { return text(config?.metadata?.labels?.[teamLabel]); }

// targetScope is where cells of a Config land, and so the scope whose defaults
// it inherits: an open coordinate means the default space or stack.
export function targetScope(metadata) {
  return { realm: trimmed(metadata?.realm), space: trimmed(metadata?.space) || defaultScopeName, stack: trimmed(metadata?.stack) || defaultScopeName };
}
// scopeAt cuts a scope down to one level.
export function scopeAt(scope, level) {
  const out = { realm: trimmed(scope?.realm) };
  if (level !== scopeLevels[0] && trimmed(scope?.space)) out.space = trimmed(scope.space);
  if (level === scopeLevels[2] && out.space && trimmed(scope?.stack)) out.stack = trimmed(scope.stack);
  return out;
}
export function scopeLevel(scope) { return trimmed(scope?.stack) ? scopeLevels[2] : trimmed(scope?.space) ? scopeLevels[1] : scopeLevels[0]; }
export function scopeParts(scope) { return [trimmed(scope?.realm), trimmed(scope?.space), trimmed(scope?.stack)].filter(Boolean); }
// newIdentityRoute is the route of the New identity wizard (#1812), storing on the given scope. connector is
// the connector it is opened on — step 1 shows only its cards, and Cancel returns to the list filtered on it;
// type the card step 2 opens on (`<connector>/<card>`, see identity-types.mjs), or a bare connector name
// for that connector's cards without filtering the list.
export function newIdentityRoute(connector, scope, type, returnTo) {
  const parts = scopeParts(scope);
  const query = [connector ? `connector=${encodeURIComponent(connector)}` : "", type ? `type=${encodeURIComponent(type)}` : "", parts.length ? `scope=${encodeURIComponent(JSON.stringify(parts))}` : "", returnPath(returnTo) ? `return=${encodeURIComponent(returnTo)}` : ""].filter(Boolean).join("&");
  return "/identities/new" + (query ? `?${query}` : "");
}
// returnPath is the page a flow returns to when it is done (#2008): a route path such as "/" from a `return`
// query parameter, or undefined for anything else, so the parameter can never lead off the console.
export function returnPath(value) {
  const path = trimmed(value);
  return path.startsWith("/") && !path.startsWith("//") && !path.includes("\\") ? path : undefined;
}
// scopeFromParts reads a [realm, space, stack] path.
export function scopeFromParts(parts) {
  const [realm, space, stack] = list(parts).map(trimmed);
  return scopeAt({ realm, space, stack }, scopeLevels[2]);
}
// connectorLevels are the levels a connector accepts a default (and stores an
// identity) at; a connector that names none accepts every level.
export function connectorLevels(connector) {
  const accepted = list(connector?.scopes).length ? connector.scopes : scopeLevels;
  return scopeLevels.filter(level => accepted.includes(level));
}
// allowedLevels are the levels a default of the connector may be set at within
// a scope: the connector's own `scopes`, limited to the coordinates the scope
// names.
export function allowedLevels(connector, scope) {
  return connectorLevels(connector).filter(level => scopeLevel(scopeAt(scope, level)) === level);
}
export function scopeQuery(scope) {
  const params = new URLSearchParams();
  scopeLevels.forEach(level => { if (trimmed(scope?.[level])) params.set(level, trimmed(scope[level])); });
  return params.toString();
}

// defaultTargets lists the places a connector keeps a default identity: one
// per method delivered through a secret slot, one for a git-delivered
// connector. A state-volume login has none.
export function defaultTargets(connector) {
  const methods = list(connector?.methods);
  if (!methods.length) return connector?.delivery === deliveryGit ? [{ method: "", component: text(connector.name), delivery: deliveryGit, slot: "", description: "" }] : [];
  return methods.filter(method => (method?.delivery === deliveryEnv || method?.delivery === deliveryFile) && text(method.slot))
    .map(method => ({ method: text(method.name), component: text(method.component), delivery: method.delivery, slot: method.slot, description: text(method.description) }));
}
// defaultRow finds the row of GET /api/connectors/defaults for one target.
export function defaultRow(defaults, target) {
  return list(defaults).find(row => row?.connector === target?.connector && (target.component ? row.component === target.component : text(row.method) === text(target.method)));
}
// loginMethods are the methods that keep a login in the state volume.
export function loginMethods(connector) { return list(connector?.methods).filter(method => method?.delivery === deliveryStateVolume); }
// isRegistry reports a connector bound per registry server on the Realm.
export function isRegistry(connector) { return !list(connector?.methods).length && connector?.delivery === deliveryRegistry; }

// usageFor reads one connector's row of GET /api/connectors/status.
export function usageFor(usage, connector) {
  const row = list(usage).find(item => item?.connector === connector);
  return { configs: Number(row?.configs) || 0, missing: list(row?.missing) };
}

// groupComponents splits a blueprint form's optional components into the
// mutually exclusive groups (exactly one member is enabled, shown as a single
// choice) and the ones toggled on their own.
export function groupComponents(components) {
  const groups = [];
  const ungrouped = [];
  for (const component of list(components)) {
    if (!component?.optional) continue;
    if (!text(component.group)) { ungrouped.push(component); continue; }
    let group = groups.find(entry => entry.group === component.group);
    if (!group) groups.push(group = { group: component.group, members: [] });
    group.members.push(component);
  }
  return { groups, ungrouped };
}
// defaultGroupChoices picks the member each group starts on: the method the
// connector catalog marks default, else the first member.
export function defaultGroupChoices(components, connectors) {
  const out = {};
  for (const { group, members } of groupComponents(components).groups) {
    const preferred = members.find(member => {
      const catalog = list(connectors).find(connector => connector?.name === member.connector?.name);
      return list(catalog?.methods).some(method => method?.default === true && (method.component === member.name || (text(method.name) && method.name === member.connector?.method)));
    });
    out[group] = (preferred ?? members[0]).name;
  }
  return out;
}

// Login identities (#1685). A method that keeps its login in the harness state
// volume has identities too: Volumes tagged with the connector. They come from
// GET /api/connectors/logins; a status names the one a Config uses in
// volumeRef. Like a Secret identity, a login identity is named by coordinates
// only — nothing of the login is ever read.

// keepsLogin reports a connector status whose identity is a login identity.
export function keepsLogin(status) { return status?.delivery === deliveryStateVolume; }
// picksIdentity reports a status whose identity a Config or a cell can choose:
// a stored Secret, or a login identity.
export function picksIdentity(status) { return takesIdentity(status?.delivery) || keepsLogin(status); }
// statusIdentity is the identity a status resolves to, whatever its kind: the
// Secret, or the Volume of a login method.
export function statusIdentity(status) { return keepsLogin(status) ? secretRef(status?.volumeRef) : secretRef(status?.identity); }
// loginIdentitiesFor lists the login identities of one connector, normalized.
export function loginIdentitiesFor(logins, connector) {
  return list(logins).filter(item => item?.connector === connector && secretRef(item.volume)).map(item => {
    const out = { connector, method: text(item.method), volume: secretRef(item.volume), exists: item.exists === true, tagged: item.tagged === true, state: text(item.login?.state), since: text(item.login?.since), usedBy: list(item.usedBy).filter(config => text(config?.name)) };
    // Why the last login the web UI started for the identity failed to start.
    const startError = text(item.startError);
    if (startError) out.startError = startError;
    // A host login identity is the harness's own login folder on the host (#1877).
    if (item.host === true && text(item.hostPath)) { out.host = true; out.hostPath = text(item.hostPath); }
    const session = item.session;
    if (text(session?.cell) && text(session.realm) && text(session.space) && text(session.stack)) out.session = { realm: session.realm, space: session.space, stack: session.stack, cell: session.cell, container: text(session.container) };
    return out;
  });
}
// loginStateText words a login state for a row: Logged in, Empty, or Unknown
// when the connector declares no marker to look for.
export function loginStateText(state) { return state === loginLoggedIn ? "Logged in" : state === loginEmpty ? "Empty" : "Unknown"; }
// hostAccessWarning is the access warning of a host login identity, as
// `kuke connector link` shows it (loginidentity.HostAccessWarning, #1877).
export const hostAccessWarning = "Agents that use this login can read and change this folder, including its history, settings and hooks. Hooks they add may run on this host as you.";
// CLEAN_SKILLS for one cell (#1876, #1878): cleanSkillsParam is the
// parameter; cleanSkillsDefault the value a cell gets when it sets none — the
// Config's, else false on a host login identity (a folder other roles and the
// user share) and true on a standalone one; cleanSkillsWarning the risk of
// true on a host login folder, empty otherwise.
export const cleanSkillsParam = "CLEAN_SKILLS";
export function cleanSkillsDefault({ configValue = "", host = false } = {}) {
  const value = text(configValue).trim();
  if (value === "true" || value === "false") return value;
  return host ? "false" : "true";
}
export function cleanSkillsWarning(value, host, path = "") {
  return host && value === "true" ? `This cell logs in through this host's login folder${path ? ` ${path}` : ""}: true removes every role's kuke-* skills from it at each start, the host's own included.` : "";
}
// isSharedLogin reports the kukeon login of a harness (#2008): default-agent-<harness>-state in realm default,
// the login identity of the default team's agent template, which every New agent and majordomo may share.
// kukeond defaults CLEAN_SKILLS to false on it, as on a host login identity.
export function isSharedLogin(ref) {
  return text(ref?.realm) === "default" && /^default-agent-.+-state$/.test(text(ref?.name));
}
// loginPick is the choice of login a new cell of a harness offers (#2008) when that harness has both kinds:
// the kukeon login holding a login, and this host's login identity (linked, not known to be empty). The kukeon
// login comes first and is preselected. Undefined with one kind or none: nothing asks.
export function loginPick(logins, connector) {
  const items = loginIdentitiesFor(logins, connector);
  const kukeon = items.find(item => isSharedLogin(item.volume) && item.state === loginLoggedIn);
  const host = items.find(item => item.host === true && item.state !== loginEmpty);
  return kukeon && host ? [kukeon, host] : undefined;
}
// loginPickLabel words one login of a loginPick.
export function loginPickLabel(item) {
  return item?.host === true ? `This host's login (${text(item.volume?.name)})` : `The kukeon login (${text(item?.volume?.name)})`;
}
// identityMode words what a login identity is (#1878): "host" for the login
// folder this host keeps for the harness, "standalone" for a login kukeon
// keeps itself.
export function identityMode(identity) { return identity?.host === true ? "host" : "standalone"; }
// hostIdentityLabel marks a Config whose role declares spec.hostIdentity
// (#1876): only such a Config may use a host login identity.
export const hostIdentityLabel = "kukeon.io/host-identity";
const roleLabel = "kukeon.io/role";
// hostSupport tells whether a Config, by its labels, may use a host login
// identity, and why not: the reason kukeond would give.
export function hostSupport(labels) {
  const role = text(labels?.[roleLabel]).trim();
  if (!role) return { allowed: false, reason: "This Config has no team role, and only a role that declares spec.hostIdentity can use a host login identity." };
  if (text(labels?.[hostIdentityLabel]).trim() !== "true") return { allowed: false, reason: `Role ${role} does not declare spec.hostIdentity, so it cannot use a host login identity.` };
  return { allowed: true, reason: "" };
}
// loginTone is the badge tone of a login state.
export function loginTone(state) { return state === loginLoggedIn ? "ok" : state === loginEmpty ? "stopped" : "unknown"; }
// sessionScope is the cell scope of a running login session: where its
// terminal opens.
export function sessionScope(session) { return session ? [session.realm, session.space, session.stack, session.cell] : []; }
// loginBody is the body of a login-identity request: its name and scope, and
// the method when the connector has more than one that keeps a login.
export function loginBody(name, scope, method) {
  const body = { name: trimmed(name), scope: scopeAt(scope, scopeLevel(scope)) };
  if (trimmed(method)) body.method = trimmed(method);
  return body;
}
// loginNameError says why a name cannot be a login identity's, or "".
export function loginNameError(name) {
  const value = trimmed(name);
  if (!value) return "Name the login identity.";
  return /^[a-z0-9]([a-z0-9._-]*[a-z0-9])?$/.test(value) ? "" : "Use lowercase letters, digits, dots, dashes and underscores.";
}
// stateText says where a connector's harness keeps its state: the state volume
// of a token method, "ephemeral", or "" for a connector that keeps none.
export function stateText(status) {
  if (keepsLogin(status) || !text(status?.harnessState)) return "";
  return status.harnessState === harnessEphemeral ? harnessEphemeral : text(status.volume);
}

// pickableStatuses are the connectors of a Config whose identity can be chosen:
// a stored Secret, or the login identity of a method that keeps a login.
export function pickableStatuses(statuses) { return list(statuses).filter(picksIdentity); }
// changedPicks keeps only the picks that differ from the identity the Config
// resolves on its own: those are the per-cell overrides a create sends.
export function changedPicks(statuses, picks) {
  const out = {};
  for (const status of pickableStatuses(statuses)) {
    const ref = secretRef(picks?.[status.connector]);
    if (ref && !sameRef(ref, statusIdentity(status))) out[status.connector] = ref;
  }
  return out;
}
// methodChoices are the methods a cell may pick for a connector (#1551): its
// catalog methods, offered only when there is more than one to choose from.
export function methodChoices(connector) {
  const methods = list(connector?.methods).filter(method => text(method?.name));
  return methods.length > 1 ? methods : [];
}
// changedMethods keeps only the method picks that differ from the method the
// Config uses: those are the per-cell methods a create sends.
export function changedMethods(statuses, picks) {
  const out = {};
  for (const status of list(statuses)) {
    const method = trimmed(picks?.[status.connector]);
    if (method && text(status.method) && method !== status.method) out[status.connector] = method;
  }
  return out;
}
// methodStatuses applies the per-cell method picks to a Config's connector
// statuses: a connector on a picked method shows that method's delivery and
// slot. Which identity fills it is the daemon's to resolve (cell pick, Config,
// scope defaults), so it stays "pending" until the preview reports it; it
// does not block a preview, which fails by itself when nothing resolves.
export function methodStatuses(statuses, connectors, picks) {
  const changed = changedMethods(statuses, picks);
  return list(statuses).map(status => {
    const name = changed[status.connector];
    const catalog = list(connectors).find(connector => connector?.name === status.connector);
    const method = name ? list(catalog?.methods).find(item => item?.name === name) : undefined;
    if (!method) return status;
    const out = { connector: status.connector, component: text(method.component) || `${status.connector}-${name}`, method: name, delivery: text(method.delivery), state: statePending };
    if (status.title) out.title = status.title;
    if (text(method.slot)) out.slot = method.slot;
    return out;
  });
}
// unresolvedConnectors are the connectors that still keep a cell from being
// created once the picks are applied: a blocking one nothing was picked for.
export function unresolvedConnectors(statuses, picks) {
  const changed = changedPicks(statuses, picks);
  return list(statuses).filter(status => blocksCells(status) && !changed[status.connector]);
}

// identityFields are the readable fields an identity of the given Secret type
// carries: a field limited to some types shows only for those.
export function identityFields(connector, type) {
  return list(connector?.fields).filter(field => text(field?.name) && (!list(field.secretTypes).length || field.secretTypes.includes(type)))
    .map(field => ({ name: field.name, type: [fieldList, fieldPerson, fieldSecret].includes(field.type) ? field.type : fieldString, required: field.required === true, help: text(field.help), enum: list(field.enum).filter(value => typeof value === "string") }));
}
export function secretTypesOf(connector) {
  const types = list(connector?.secretTypes).filter(type => [secretOpaque, secretBasicAuth, secretSSHKey].includes(type));
  return types.length ? types : [secretOpaque];
}
// storesNoValue reports an identity type that carries no material: an opaque
// identity of a git-delivered connector is author-only (#1591) — it gives a
// cell its author and committer and authenticates nothing, so the form asks
// for no value and the server stores a placeholder.
export function storesNoValue(connector, type) {
  return !list(connector?.methods).length && connector?.delivery === deliveryGit && type === secretOpaque;
}
// importsFromHost reports a connector whose identity the server can discover
// on its own host (#1591): a git-delivered one — its SSH key and git
// configuration.
export function importsFromHost(connector) { return !list(connector?.methods).length && connector?.delivery === deliveryGit; }
// importPayload builds the body of POST /api/connectors/{name}/import. The key
// and passphrase file are paths in the server account's home directory; no
// material is ever part of it.
export function importPayload(form) {
  // makeDefault is sent only when the user chose: unsent, the server makes the first git identity the default.
  const body = { realm: trimmed(form?.realm) || defaultScopeName };
  if (typeof form?.makeDefault === "boolean") body.makeDefault = form.makeDefault;
  const hosts = parseList(form?.hosts);
  if (hosts.length) body.hosts = hosts;
  for (const key of ["name", "key", "passphraseFile"]) if (trimmed(form?.[key])) body[key] = trimmed(form[key]);
  return body;
}
// emptyIdentityForm is a blank create form; given an existing identity it is
// the rotate form: same name, type and readable fields, material blank. A
// connector whose token can serve git (#1693) starts on its default name.
export function emptyIdentityForm(connector, existing) {
  const types = secretTypesOf(connector);
  return {
    name: text(existing?.name) || (existing ? "" : tokenForGit(connector)?.tokenName ?? ""), type: types.includes(existing?.type) ? existing.type : types[0], fields: { ...(existing?.identity ?? {}) },
    value: "", username: "", password: "", privateKey: "", passphrase: "", publicKey: "", certificate: "", knownHosts: "",
  };
}

// Identity keys kukeon reserves (#1693): written by kukeon, accepted on every
// connector without a field declaration, kept when an identity is rotated.
export const reservedIdentityPrefix = "kukeon.io/";
export const identityTokenFrom = `${reservedIdentityPrefix}token-from`;

// The GitHub token for git (#1693). A connector that advertises tokenForGit
// can store its token, from the same request, as a git identity limited to
// the advertised hosts. Only the catalog says which connector does.
export function tokenForGit(connector) {
  const offer = connector?.tokenForGit;
  if (!offer || typeof offer !== "object") return undefined;
  return { connector: text(offer.connector), hosts: list(offer.hosts).filter(host => typeof host === "string"), username: text(offer.username), name: text(offer.name), tokenName: text(offer.tokenName), account: offer.account === true };
}
// tokenConnectors are the connectors whose token can serve git: the git
// connector's New identity page offers them as "Use a GitHub token".
export function tokenConnectors(connectors) { return list(connectors).filter(connector => !!tokenForGit(connector)); }
// linkedGitIdentity is the git identity whose token-from key names the given
// identity: the one rotating it rotates too.
export function linkedGitIdentity(secrets, connector, identity) {
  const offer = tokenForGit(connector);
  const ref = secretRef(identity);
  if (!offer || !ref) return undefined;
  return identitiesFor(secrets, offer.connector).find(item => item.identity[identityTokenFrom] === formatSecretReference(ref));
}
// sharedLoginNote is how a login identity relates to roles (#1789): each role
// has its own by default, and another role may share one at the operator's
// risk. The daemon warns, naming both roles, when that happens.
export const sharedLoginNote = "A login identity normally serves one role; another role may share it at your risk (its start rewrites role content in the state directory, and a Codex refresh token is single-use).";
// responseWarnings are the warnings a save or create response carries beside
// its document (#1791): risks the daemon accepted, such as a login identity
// another role uses. Anything that is not a non-empty string is dropped.
export function responseWarnings(result) {
  return Array.isArray(result?.warnings) ? result.warnings.filter(item => typeof item === "string" && item.trim() !== "") : [];
}
// connectorWarnings are the warnings of a render's connector statuses, one
// per connector that has one (#1791).
export function connectorWarnings(statuses) {
  return list(statuses).map(status => text(status?.warning)).filter(item => item.trim() !== "");
}
// staleGitNotice is the warning for a token stored with git off while a git
// identity is linked to it (#1707): the server names that git identity in the
// result's staleGit, and it still holds the previous token.
export function staleGitNotice(result) {
  const name = text(result?.staleGit?.name);
  return name ? `Git identity ${name} still holds the previous token: rotate again with "Also use this token for git" checked to rotate it too.` : undefined;
}
// emptyGitForm is the "Also use this token for git" part of a form: on by
// default for a new identity, and for a rotation when a git identity is
// linked to it. The commit author is typed as a name and an email (#1745).
export function emptyGitForm(on) { return { git: on === true, gitAuthorName: "", gitAuthorEmail: "", gitUsername: "" }; }
// tokenGitPayload is the git block of an identity request: only what the
// user typed — the server applies the defaults it advertises. The author
// goes out as one `Name <email>` string, as before.
export function tokenGitPayload(form) {
  const git = {};
  const author = joinPerson(form?.gitAuthorName, form?.gitAuthorEmail);
  if (author) git.author = author;
  if (trimmed(form?.gitUsername)) git.username = trimmed(form.gitUsername);
  return git;
}
// fillAuthor fills the commit author of a git form from the account a token
// belongs to (POST /api/connectors/{name}/account). A field the user typed in
// (touched) keeps its value unless force (Fill again from GitHub) is set; an
// empty one is always filled.
export function fillAuthor(form, account, touched = {}, force = false) {
  if (!account) return form;
  const keep = (field, value) => !force && touched[field] && trimmed(value);
  return {
    ...form,
    gitAuthorName: keep("name", form?.gitAuthorName) ? form.gitAuthorName : text(account.name) || text(account.login),
    gitAuthorEmail: keep("email", form?.gitAuthorEmail) ? form.gitAuthorEmail : text(account.email),
  };
}
// accountNote says where a filled-in commit author came from.
export function accountNote(account) {
  if (!account?.login) return "";
  const source = account.emailSource === "public" ? "its public email" : account.emailSource === "primary" ? "its primary email" : "GitHub's no-reply address";
  return `From GitHub account @${account.login}, with ${source}.`;
}
export function tokenGitErrors(form) {
  const problem = form?.git ? personError("Commit author", joinPerson(form.gitAuthorName, form.gitAuthorEmail)) : undefined;
  return problem ? [problem] : [];
}

// Secret types as a described choice (#1693). A git-delivered connector says
// what each type gives a cell; any other connector names the material.
const gitTypeText = {
  [secretSSHKey]: { label: "SSH key", description: "clone, push and sign" },
  [secretBasicAuth]: { label: "Username and password or token", description: "HTTPS" },
  [secretOpaque]: { label: "Author only", description: "commits without push" },
};
const typeText = {
  [secretSSHKey]: { label: "SSH key", description: "a private key" },
  [secretBasicAuth]: { label: "Username and password or token", description: "basic auth" },
  [secretOpaque]: { label: "Value", description: "a single secret value" },
};
export function secretTypeChoices(connector) {
  const words = importsFromHost(connector) ? gitTypeText : typeText;
  return secretTypesOf(connector).map(type => ({ type, ...words[type] }));
}

// Scope as a plain-language choice (#1693): "Where can cells use it?". Each
// level the connector accepts is one choice; the realm itself is picked only
// when there is more than one.
export function scopeChoices(connector, realm) {
  const words = { [scopeLevels[0]]: `Everywhere in realm ${trimmed(realm) || defaultScopeName}`, [scopeLevels[1]]: "Only in one space…", [scopeLevels[2]]: "Only in one stack…" };
  return connectorLevels(connector).map(level => ({ level, label: words[level], recommended: level === scopeLevels[0] }));
}
// scopeAtLevel moves a scope to a level, filling the coordinates it needs from
// the inventory's names: the `default` Space or Stack when there is one, else
// the first. It returns undefined when the realm has none to offer.
export function scopeAtLevel(scope, level, spaces, stacks) {
  const realm = trimmed(scope?.realm);
  if (!realm) return undefined;
  if (level === scopeLevels[0]) return { realm };
  const pick = (names, current) => { const all = list(names); return all.includes(current) ? current : all.includes(defaultScopeName) ? defaultScopeName : all[0]; };
  const space = pick(spaces?.(realm), trimmed(scope?.space));
  if (!space) return undefined;
  if (level === scopeLevels[1]) return { realm, space };
  const stack = pick(stacks?.(realm, space), trimmed(scope?.stack));
  return stack ? { realm, space, stack } : undefined;
}
// identityDefaults are the "Make this the default" boxes of the identity form,
// one per default a save can set: own is the connector's, at target, and git
// the one of the git connector (named by git) its token is also stored for.
// Each is { on, current, makeDefault }: whether it shows ticked, the default
// that resolves now, and what the request says. A box starts ticked — also
// while the scope's defaults load — unless a default already resolves (one
// naming a missing Secret does not), until the user sets it (chosen). An
// untouched box sends true when it shows ticked over loaded defaults, and
// nothing otherwise: the server then sets the default
// only where none resolves, so a box ticked before the defaults loaded never
// replaces one. method is the one the connector's default is of. A rotation
// names it only when it asks something of that default: unasked, the server
// leaves the defaults of a connector with several methods alone.
export function identityDefaults({ connector, target, git, defaults, chosen = {}, rotating = false } = {}) {
  if (!target) return {};
  const box = (name, place, set) => {
    // A default naming a Secret that does not exist (missing) resolves to nothing: the box starts ticked (#1894).
    const row = defaults ? defaultRow(defaults, { connector: name, component: place.component, method: place.method }) : undefined;
    const current = row?.missing ? undefined : secretRef(row?.effective);
    const on = set ?? !current;
    return { on, current, makeDefault: set ?? (defaults && on ? true : undefined) };
  };
  const own = box(connector?.name, target, chosen.own);
  return {
    own, ...(git ? { git: box(git, { component: git, method: "" }, chosen.git) } : {}),
    ...(rotating && own.makeDefault === undefined ? {} : { method: target.method }),
  };
}
// parseList reads a comma-separated list field.
export function parseList(value) { return text(value).split(",").map(item => item.trim()).filter(Boolean); }
const personPattern = /^[^<>]+<[^<>\s@]+@[^<>\s@]+>$/;

// A person (a commit author) is one `Name <email>` string in requests and
// identities (connector.ParsePerson), and a name and an email in forms
// (#1745). splitPerson reads a stored value into the two: a value without
// `<…>` is all name. joinPerson writes them back, "" when both are empty.
export function splitPerson(value) {
  const raw = text(value);
  const match = /^([^<>]*)<([^<>]*)>\s*$/.exec(raw);
  return match ? { name: match[1].trim(), email: match[2].trim() } : { name: raw.trim(), email: "" };
}
export function joinPerson(name, email) {
  const who = trimmed(name), address = trimmed(email);
  if (!who && !address) return "";
  return who ? `${who} <${address}>` : `<${address}>`;
}
// personError words what is wrong with a person value: empty is fine (the
// caller checks required fields), one half without the other is not, and the
// email must look like one.
export function personError(label, value) {
  const person = trimmed(value);
  if (!person) return undefined;
  const { name, email } = splitPerson(person);
  if (!name || !email) return `${label} needs a name and an email.`;
  return personPattern.test(person) ? undefined : `${label} needs a valid email.`;
}

// identityErrors names what still keeps an identity form from being sent. The
// daemon validates again; this only spares a round trip.
export function identityErrors(connector, form) {
  const errors = [];
  if (!trimmed(form?.name)) errors.push("Name is required.");
  for (const field of identityFields(connector, form?.type)) {
    const value = trimmed(form?.fields?.[field.name]);
    if (!value) { if (field.required) errors.push(`${field.name} is required.`); continue; }
    if (field.type === fieldPerson) { const problem = personError(field.name, value); if (problem) errors.push(problem); }
    const values = field.type === fieldList ? parseList(value) : [value];
    if (field.enum.length && values.some(item => !field.enum.includes(item))) errors.push(`${field.name} must be one of: ${field.enum.join(", ")}.`);
  }
  if (form?.type === secretBasicAuth) { if (!trimmed(form.username)) errors.push("Username is required."); if (!text(form.password)) errors.push("Password or token is required."); }
  else if (form?.type === secretSSHKey) { if (!trimmed(form.privateKey)) errors.push("Private key is required."); }
  else if (!storesNoValue(connector, form?.type) && !text(form?.value)) errors.push("Value is required.");
  return errors;
}
// identityPayload builds the body of POST /api/connectors/{name}/identities.
// Material is only ever placed here — never in a URL, a log or the page.
// options.makeDefault and options.method make it the connector's default at
// its scope; options.git (#1693) also stores the token for git, and
// options.git.makeDefault is that git identity's own choice. A reserved
// identity key the identity already carries is kept.
export function identityPayload(connector, scope, form, options = {}) {
  const type = secretTypesOf(connector).includes(form?.type) ? form.type : secretTypesOf(connector)[0];
  const body = { scope: scopeAt(scope, scopeLevel(scope)), name: trimmed(form?.name), type };
  const identity = {};
  for (const field of identityFields(connector, type)) {
    const value = field.type === fieldList ? parseList(form?.fields?.[field.name]).join(",") : trimmed(form?.fields?.[field.name]);
    if (value) identity[field.name] = value;
  }
  for (const [key, value] of Object.entries(form?.fields ?? {})) if (key.startsWith(reservedIdentityPrefix) && trimmed(value)) identity[key] = trimmed(value);
  if (Object.keys(identity).length) body.identity = identity;
  if (type === secretBasicAuth) { body.username = trimmed(form.username); body.password = text(form.password); }
  else if (type === secretSSHKey) {
    body.privateKey = text(form.privateKey);
    for (const key of ["passphrase", "publicKey", "certificate", "knownHosts"]) if (text(form[key])) body[key] = text(form[key]);
  } else if (!storesNoValue(connector, type)) body.value = text(form?.value);
  if (options.git && tokenForGit(connector) && type === secretOpaque) body.git = options.git;
  // makeDefault is sent only when the user chose; unsent, the server makes the identity the default
  // only where none resolves yet. The method is the one a default would be of.
  if (typeof options.makeDefault === "boolean") body.makeDefault = options.makeDefault;
  if (options.makeDefault !== false && trimmed(options.method)) body.method = trimmed(options.method);
  return body;
}
// clearMaterial blanks every write-only input of a form once it was sent.
export function clearMaterial(form) {
  return { ...form, value: "", password: "", privateKey: "", passphrase: "", publicKey: "", certificate: "", knownHosts: "" };
}

// Untagged Secrets (#1630): New secret and Replace value write any of the
// three Secret types without a connector. The material is the identity form's.
export const secretTypes = [secretOpaque, secretBasicAuth, secretSSHKey];
// secretTypeOf is a stored Secret's type: an opaque Secret reads back empty.
export function secretTypeOf(doc) { return text(doc?.spec?.type) || secretOpaque; }
// emptySecretForm is a blank New secret form, or the Replace form of a stored
// Secret: its name and type, material blank.
export function emptySecretForm(existing) {
  const type = existing ? secretTypeOf(existing) : secretOpaque;
  return { ...emptyIdentityForm({ secretTypes: [type] }), name: text(existing?.metadata?.name) };
}
// secretErrors names what keeps a New secret or Replace form from being sent.
export function secretErrors(form, replace = false) {
  const errors = [];
  if (!replace && !trimmed(form?.name)) errors.push("Name is required.");
  if (!replace && trimmed(form?.name).startsWith(".")) errors.push("A name cannot start with a dot.");
  if (!secretTypes.includes(form?.type)) errors.push(`Type must be one of: ${secretTypes.join(", ")}.`);
  if (form?.type === secretBasicAuth) { if (!trimmed(form.username)) errors.push("Username is required."); if (!text(form.password)) errors.push("Password or token is required."); }
  else if (form?.type === secretSSHKey) { if (!trimmed(form.privateKey)) errors.push("Private key is required."); }
  // kukeond trims only trailing newlines from an opaque value (identityMaterial).
  else if (!text(form?.value).replace(/[\r\n]+$/, "")) errors.push("Value is required.");
  return errors;
}
// secretPayload builds the body of POST /api/catalog/secrets/{name}: the type,
// replace for Replace value, and the material of that type. The name and scope
// travel in the URL; material only ever in this body.
export function secretPayload(form, replace = false) {
  const type = secretTypes.includes(form?.type) ? form.type : secretOpaque;
  const body = { type };
  if (replace) body.replace = true;
  if (type === secretBasicAuth) { body.username = trimmed(form.username); body.password = text(form.password); }
  else if (type === secretSSHKey) {
    body.privateKey = text(form.privateKey);
    for (const key of ["passphrase", "publicKey", "certificate", "knownHosts"]) if (text(form[key])) body[key] = text(form[key]);
  } else body.value = text(form?.value);
  return body;
}

// listedConnectors are the connectors the Connectors page lists: a registry
// credential authenticates a Realm's image pulls, injects nothing into a cell
// and is managed on the Images page (#1630). Only the delivery handler decides.
export function listedConnectors(connectors) { return list(connectors).filter(connector => !isRegistry(connector)); }

// registryEntries reads a Realm's registry credentials: each entry is a server
// and the realm Secret holding its credential (#1741).
export function registryEntries(realm) {
  return list(realm?.spec?.registryCredentials).map(entry => {
    const ref = entry?.secretRef && trimmed(entry.secretRef.name) ? { name: trimmed(entry.secretRef.name), realm: trimmed(entry.secretRef.realm) || trimmed(realm?.metadata?.name) } : undefined;
    return { server: text(entry?.serverAddress), ...(ref ? { secret: ref } : {}) };
  });
}
