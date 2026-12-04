// The New identity wizard's step 1 (#1812): the types of identity there are to add, as cards, built
// from the connector catalog (GET /api/connectors) alone. No connector is named here: a connector added
// as one connector.yaml gets its cards with no change to this file. No DOM, no network — unit-tested with
// node --test.

import { defaultTargets, importsFromHost, listedConnectors, loginMethods, secretTypeChoices, tokenForGit } from "./connectors.mjs";

const list = value => Array.isArray(value) ? value : [];
const text = value => typeof value === "string" ? value.trim() : "";

// The kinds of card, and the key of each: login:<method> (a login identity), host (the login folder this
// host keeps for a connector that allows one, linked as a host login identity — #1909), secret:<method> (a
// token or key a method delivers), type:<secretType> (a Secret type of a connector without methods — git)
// and import (that connector's import from the server's host).
export const kindLogin = "login";
export const kindHost = "host";
export const kindSecret = "secret";
export const kindType = "type";
export const kindImport = "import";

const importText = "The SSH key and git author of the account running kuke serve: clone, push and sign.";
const hostText = title => `Link the ${title} login folder of the account running kuke serve instead of logging in again.`;

// cardsOf are one connector's cards, in the order step 1 shows them.
export function cardsOf(connector) {
  const name = text(connector?.name);
  if (!name) return [];
  const card = (kind, key, heading, description, extra = {}) => ({ id: `${name}/${key}`, key, kind, connector: name, heading, description: text(description), ...extra });
  const out = [];
  for (const method of loginMethods(connector)) out.push(card(kindLogin, `${kindLogin}:${text(method.name)}`, `Log in · ${text(method.name)}`, method.description, { method: text(method.name) }));
  // Offered whatever detection finds: step 2 says what it found, and why not.
  if (connector?.hostLogin === true) out.push(card(kindHost, kindHost, "Use this host's login", hostText(text(connector.title) || name)));
  const offer = tokenForGit(connector);
  for (const target of defaultTargets(connector).filter(item => item.method)) {
    out.push(card(kindSecret, `${kindSecret}:${target.method}`, target.method, target.description, { method: target.method, ...(offer ? { note: `also for git over HTTPS on ${offer.hosts.join(", ")}` } : {}) }));
  }
  if (!list(connector?.methods).length && defaultTargets(connector).length) {
    if (importsFromHost(connector)) out.push(card(kindImport, kindImport, "Import from this machine", importText));
    for (const choice of secretTypeChoices(connector)) out.push(card(kindType, `${kindType}:${choice.type}`, choice.label, choice.description, { secretType: choice.type }));
  }
  return out;
}

// typeGroups are step 1: the cards of each connector, grouped by connector. Opened on a connector, only its
// cards — plus the card of each connector whose token can serve it (tokenForGit), with its note.
export function typeGroups(connectors, connector = "") {
  const listed = listedConnectors(list(connectors));
  const group = item => ({ connector: item.name, title: text(item.title) || item.name, cards: cardsOf(item) });
  if (!connector) return listed.map(group).filter(item => item.cards.length);
  const own = listed.find(item => item.name === connector);
  const serving = listed.filter(item => item.name !== connector && tokenForGit(item)?.connector === connector);
  return [...(own ? [group(own)] : []), ...serving.map(item => ({ ...group(item), cards: cardsOf(item).filter(card => card.kind === kindSecret) }))].filter(item => item.cards.length);
}

// findCard finds a card by its id, `<connector>/<key>`. `<connector>/login` is the connector's first login
// card, the target of the historical …/new-login route.
export function findCard(connectors, id) {
  const raw = text(id);
  const at = raw.indexOf("/");
  if (at < 1) return undefined;
  const name = raw.slice(0, at), key = raw.slice(at + 1);
  const cards = cardsOf(listedConnectors(list(connectors)).find(item => item.name === name));
  return key === kindLogin ? cards.find(card => card.kind === kindLogin) : cards.find(card => card.key === key);
}

// wizardStart resolves a wizard route to the step to open and its card (#1812). filter is the connector the
// wizard was opened on (Cancel returns to the list filtered on it); type a card id, or a bare connector name
// for that connector's cards; action the historical …/new-identity or …/new-login. A named card opens step 2;
// so does a historical route with a single card of its kind. Otherwise step 1, with the cards of the
// connector in question, or of every connector.
export function wizardStart(connectors, { filter = "", type = "", action = "" } = {}) {
  const raw = text(type);
  const card = raw.includes("/") ? findCard(connectors, raw) : action === "new-login" && filter ? findCard(connectors, `${filter}/${kindLogin}`) : undefined;
  const connector = raw ? raw.split("/")[0] : text(filter);
  if (card) return { step: 2, card, connector: card.connector, groups: typeGroups(connectors, connector) };
  const groups = typeGroups(connectors, connector);
  if (connector && action) {
    const own = groups.find(item => item.connector === connector)?.cards ?? [];
    // The host card stores a login identity: …/new-identity, the route of the other kinds, does not count it.
    const eligible = action === "new-login" ? own.filter(item => item.kind === kindLogin) : action === "new-identity" ? own.filter(item => item.kind !== kindLogin && item.kind !== kindHost) : own;
    if (eligible.length === 1) return { step: 2, card: eligible[0], connector, groups };
  }
  return { step: 1, card: undefined, connector, groups };
}
