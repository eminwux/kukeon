import { agentTemplateAnnotation, configLabel, isActiveCell } from "./cells.mjs";
import { identitiesFor, importsFromHost, loginEmpty, loginIdentitiesFor, loginLoggedIn, sameRef, tokenForGit } from "./connectors.mjs";
import { configForCell } from "./relationships.mjs";
import { systemTeam } from "./teams.mjs";

// Pure logic of first-run onboarding (#1694): the Get started checklist of
// the Workbench and the wording of a connector that is not set up. Whether
// the card shows is one per-browser setting (showGetStarted, settings.ts). Every state is derived from data the web UI already reads —
// GET /api/teams, the connector catalog, the Secret catalog, the login
// identities, the Config catalog and the cell inventory — and nothing is
// stored in kukeond. No connector is named here: a harness connector is one
// with `harness`, a git connector one delivered by git or whose token can
// serve git. No DOM, no network — unit-tested with node --test.

// The system team that holds the agent templates (#1692).
export const defaultTeam = "default";

// Checklist steps, in order.
export const stepInitialize = "initialize";
export const stepLogin = "login";
export const stepGit = "git-identity";
export const stepMajordomo = "majordomo";
export const stepAgent = "agent";

// What a step asks of the user: a required step keeps the checklist open;
// a recommended or an optional one never does.
export const kindRequired = "required";
export const kindRecommended = "recommended";
export const kindOptional = "optional";

const list = value => Array.isArray(value) ? value : [];
const text = value => typeof value === "string" ? value.trim() : "";
const titleOf = connector => text(connector?.title) || text(connector?.name);

// teamsInitialized reports what `kuke team init` stores: the kuke team and
// the system default team.
export function teamsInitialized(teams) {
  const names = list(teams).map(team => text(team?.name));
  return names.includes(systemTeam) && names.includes(defaultTeam);
}

// harnessConnectors are the connectors a harness authenticates with.
export function harnessConnectors(connectors) { return list(connectors).filter(connector => !!text(connector?.harness)); }
// gitConnectors are the connectors that give a cell git: the git-delivered
// one, and one whose token can also be stored as a git identity (#1693).
export function gitConnectors(connectors) { return list(connectors).filter(connector => importsFromHost(connector) || !!tokenForGit(connector)); }
// gitIdentityConnector is the connector whose New identity page offers every
// way to set git up: the git-delivered one.
export function gitIdentityConnector(connectors) { return gitConnectors(connectors).find(importsFromHost); }

// connectorSetUp reports a connector that has an identity to use: a stored
// Secret tagged with it, or a login identity that exists and is not empty. A
// team's state volume that no cell created yet, or one nobody logged in to,
// is not one.
export function connectorSetUp(connector, secrets, logins) {
  const name = text(connector?.name);
  if (!name) return false;
  return identitiesFor(secrets, name).length > 0 || loginIdentitiesFor(logins, name).some(login => login.exists && login.state !== loginEmpty);
}

// recommendedFor words what a connector that is not set up is recommended
// for, from its catalog description: the sentence without its full stop, its
// first word lowered unless that word has capitals of its own (GitHub).
export function recommendedFor(description) {
  const sentence = text(description).replace(/\.$/, "");
  return /^[A-Z][a-z]*(\s|$)/.test(sentence) ? sentence[0].toLowerCase() + sentence.slice(1) : sentence;
}
// notSetUpText is the note of a connector without identities.
export function notSetUpText(connector) {
  const purpose = recommendedFor(connector?.description);
  return purpose ? `Not set up — recommended for ${purpose}.` : "Not set up — recommended.";
}

// harnessLoggedIn reports a harness connector a cell can authenticate with:
// one of its login identities holds a login, or a token is stored for it. It
// says nothing of whether an agent template uses that credential; the Log in
// step reads templateReady instead (#1878).
export function harnessLoggedIn(connector, secrets, logins) {
  const name = text(connector?.name);
  if (!name) return false;
  return loginIdentitiesFor(logins, name).some(login => login.state === loginLoggedIn) || identitiesFor(secrets, name).length > 0;
}

// harnessState is what the agent template of one harness can use, for its
// row of the Log in step (#1878): "logged-in" when the login identity the
// template uses (login) holds a login; "unknown" when that login cannot be
// read, such as a host login folder another account owns; "token" when the
// template uses a token method (it has no login identity) and a token is
// stored; "none" otherwise. A login identity or a token no template uses does
// not count, and unknown is never logged in nor empty.
export function harnessState(connector, secrets, login, template) {
  const name = text(connector?.name);
  if (!name) return "none";
  if (login) return login.state === loginLoggedIn ? "logged-in" : login.state === loginEmpty || !login.exists ? "none" : "unknown";
  return template?.exists === true && identitiesFor(secrets, name).length > 0 ? "token" : "none";
}

// templateReady reports an agent template that can start without another
// login (#1878): it exists and uses a login identity that holds a login, or
// it uses a token method and a token is stored. entry is one templateLogins
// pair.
export function templateReady(entry, secrets) {
  if (entry?.template?.exists !== true) return false;
  const state = harnessState(entry.connector, secrets, entry.login, entry.template);
  return state === "logged-in" || state === "token";
}

// configLogin is the login identity a Config logs in through for a connector:
// the one whose usedBy names the Config. Undefined when the Config uses a
// token method, or is not stored.
export function configLogin(logins, connector, config) {
  const name = text(connector?.name);
  const wanted = text(config?.name);
  if (!name || !wanted) return undefined;
  return loginIdentitiesFor(logins, name).find(login => login.usedBy.some(user => text(user.name) === wanted && (!text(config.realm) || !text(user.realm) || user.realm === config.realm)));
}

// harnessConnector is the connector of one harness.
export function harnessConnector(connectors, harness) {
  return text(harness) ? harnessConnectors(connectors).find(connector => connector.harness === harness) : undefined;
}

// templateLogins pairs each harness connector with the login identity its
// agent template logs in through (templates: GET /api/agents/templates), so
// the checklist's Log in reaches the identity New agent uses.
// A pair's template is undefined before Initialize, and while the login
// identities are not loaded its login is undefined too.
export function templateLogins(connectors, logins, templates) {
  return harnessConnectors(connectors).map(connector => {
    const template = list(templates).find(item => item?.harness === connector.harness && item.exists === true);
    return { connector, template, login: template ? configLogin(logins, connector, template) : undefined };
  });
}

// hostLoginFor is the usable login detection found on this host for a
// connector (GET /api/connectors/host-logins, #1878), or undefined.
export function hostLoginFor(hostLogins, connector) {
  const name = text(connector?.name);
  return name ? list(hostLogins).find(item => item?.connector === name && item.found === true && text(item.path)) : undefined;
}

// usesHostLogin reports an agent template that logs in through a host login
// identity (#1877).
export function usesHostLogin(entry) { return entry?.login?.host === true; }

// kukeonLogin is the kukeon login of a harness (#2008): the agent template's
// own state volume, <template>-state at the template's scope, which every New
// agent shares and the kukeon choice points majordomo at; identity is that
// login identity when it is listed. Undefined without a stored template.
export function kukeonLogin(entry, logins) {
  const template = entry?.template;
  const name = text(entry?.connector?.name);
  if (template?.exists !== true || !text(template.name) || !name) return undefined;
  const volume = { name: `${text(template.name)}-state`, realm: text(template.realm) };
  if (text(template.space)) volume.space = text(template.space);
  if (text(template.space) && text(template.stack)) volume.stack = text(template.stack);
  return { volume, identity: loginIdentitiesFor(logins, name).find(item => sameRef(item.volume, volume)) };
}

// hostChoiceSummary words what a host login choice did to each team
// (POST /api/teams/host-login): one line per team, and whether any failed.
export function hostChoiceSummary(result) {
  const teams = list(result?.teams);
  const what = state => state === "changed" ? "changed" : state === "unchanged" ? "already set" : state === "skipped" ? "skipped" : "not changed";
  return {
    lines: teams.map(team => `${text(team?.config) || text(team?.team)}: ${what(team?.state)}${text(team?.detail) ? ` — ${text(team.detail)}` : ""}`),
    failed: teams.some(team => team?.state === "failed") || !!text(result?.error),
    changed: teams.some(team => team?.state === "changed"),
  };
}

// hasAgentCell reports a cell of an agent: a Config copied from an agent
// template (kukeon.io/agent-template). Rows are inventory cell rows; configs
// is the Config catalog. A cell names its Config in spec.provenance, else in
// its kukeon.io/config label within the Config's realm.
export function hasAgentCell(rows, configs) {
  const agents = list(configs).filter(config => text(config?.metadata?.annotations?.[agentTemplateAnnotation]) && text(config.metadata.name));
  if (!agents.length) return false;
  return list(rows).some(row => {
    const ref = configForCell(row?.doc);
    const realm = text(ref?.realm) || text(row?.scope?.[0]);
    const name = ref ? text(ref.name) : text(row?.doc?.metadata?.labels?.[configLabel]);
    return !!name && agents.some(config => config.metadata.name === name && (text(config.metadata.realm) || realm) === realm);
  });
}

const joined = (titles, word) => titles.length > 1 ? `${titles.slice(0, -1).join(", ")} ${word} ${titles.at(-1)}` : titles[0] ?? "";

// checklist builds the Get started items from what the page read. An input
// that is not loaded yet reads as not done.
export function checklist({ teams, connectors, secrets, logins, templates, cells, configs, majordomoCells = 0 } = {}) {
  const harnesses = harnessConnectors(connectors);
  // Log in is done when an agent template can use a confirmed login or token
  // (#1878); until the login identities load, a template's login is not known.
  const loginDone = Array.isArray(logins) && templateLogins(connectors, logins, templates).some(entry => templateReady(entry, secrets));
  const git = gitConnectors(connectors);
  return [
    { id: stepInitialize, kind: kindRequired, title: "Initialize", done: teamsInitialized(teams),
      description: "Store the kuke team (majordomo) and the default team (the agent templates)." },
    { id: stepLogin, kind: kindRequired, title: harnesses.length ? `Log in to ${joined(harnesses.map(titleOf), "or")}` : "Log in to a harness", done: loginDone,
      description: "An agent needs a login, or a token, its agent template uses." },
    { id: stepGit, kind: kindRecommended, title: git.length ? `Set up ${joined(git.map(titleOf), "and")}` : "Set up git", done: git.some(connector => identitiesFor(secrets, connector.name).length > 0),
      description: "Give cells an identity to clone, push and sign with." },
    { id: stepMajordomo, kind: kindOptional, title: "Enable majordomo", done: majordomoCells > 0,
      description: "Majordomo is kukeon's own assistant, docked beside every page." },
    { id: stepAgent, kind: kindRequired, title: "Launch your first agent", done: hasAgentCell(cells, configs),
      description: "A Claude or Codex cell with a terminal of its own." },
  ];
}

// requiredOpen are the required steps still to do.
export function requiredOpen(items) { return list(items).filter(item => item.kind === kindRequired && !item.done); }
// progress counts the required steps: the card's "N of M done".
export function progress(items) {
  const required = list(items).filter(item => item.kind === kindRequired);
  return { done: required.filter(item => item.done).length, total: required.length };
}
// stepState words a step for its badge: Done, or what it asks.
export function stepState(item) {
  return item?.done ? "Done" : item?.kind === kindRecommended ? "Recommended" : item?.kind === kindOptional ? "Optional" : "To do";
}

// firstRun reports a host still being set up: Initialize is not done. The
// Workbench then shows the Get started card alone, without the sidebar or
// majordomo, until it is. The harness login does not take part (#1924): it is
// an agent's prerequisite, and the agent paths offer it themselves.
export function firstRun(items) {
  return !list(items).some(item => item.id === stepInitialize && item.done);
}

// nextStep is the id of the step to do next: the first one not done that is
// required or recommended, in list order; empty when none is open.
export function nextStep(items) {
  return list(items).find(item => !item.done && (item.kind === kindRequired || item.kind === kindRecommended))?.id ?? "";
}

// loginSessionEnded reports that the identity cell of a login the user
// watches has ended: it was seen (listed, or attached) and now is gone or no
// longer active. A cell not seen yet is still being created, never ended.
export function loginSessionEnded({ seen, found, state } = {}) {
  return !!seen && (!found || !isActiveCell(state));
}

// loginOutcome reads what a login session left on its identity: "failed"
// with the reason when its cell failed to start, "logged-in" when the
// identity now holds a login, "empty" otherwise (the user quit the login).
export function loginOutcome(logins, connector, volume) {
  const identity = loginIdentitiesFor(logins, connector).find(item => sameRef(item.volume, volume));
  if (identity?.startError) return { kind: "failed", message: identity.startError };
  return { kind: identity?.state === loginLoggedIn ? "logged-in" : "empty", message: "" };
}
