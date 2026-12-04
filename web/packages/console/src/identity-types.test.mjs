import assert from "node:assert/strict";
import test from "node:test";
import { cardsOf, findCard, typeGroups, wizardStart } from "./identity-types.mjs";

// Test-only connectors — nothing the wizard knows by name: one with a login and two token methods, a
// git-delivered one without methods, one whose token also serves git, and a registry connector.
const agent = { name: "agent", title: "Agent", harness: "agent", secretTypes: ["opaque"], methods: [
  { name: "login", delivery: "stateVolume", default: true, description: "Log in once." },
  { name: "sub", delivery: "env", slot: "agent-sub", description: "A subscription token." },
  { name: "key", delivery: "env", slot: "agent-key", description: "An API key." },
] };
const repo = { name: "repo", title: "Repo", delivery: "git", secretTypes: ["ssh-key", "basic-auth", "opaque"], methods: [] };
const forge = { name: "forge", title: "Forge", secretTypes: ["opaque"], methods: [{ name: "token", delivery: "env", slot: "forge-token", description: "A token." }], tokenForGit: { connector: "repo", hosts: ["forge.example.com"] } };
const pulls = { name: "pulls", delivery: "registry", methods: [] };
const catalog = [agent, repo, forge, pulls];

test("each connector's cards come from its catalog entry: login methods, token methods, and Secret types with the import", () => {
  assert.deepEqual(cardsOf(agent).map(card => [card.id, card.kind, card.heading, card.description]), [
    ["agent/login:login", "login", "Log in · login", "Log in once."],
    ["agent/secret:sub", "secret", "sub", "A subscription token."],
    ["agent/secret:key", "secret", "key", "An API key."],
  ]);
  assert.deepEqual(cardsOf(repo).map(card => [card.key, card.heading]), [["import", "Import from this machine"], ["type:ssh-key", "SSH key"], ["type:basic-auth", "Username and password or token"], ["type:opaque", "Author only"]]);
  assert.equal(cardsOf(repo)[1].secretType, "ssh-key");
  assert.equal(cardsOf(forge)[0].note, "also for git over HTTPS on forge.example.com");
  assert.deepEqual(cardsOf(pulls), []);
});

test("step 1 groups the cards by connector; opened on one, its cards and the token cards that serve it", () => {
  assert.deepEqual(typeGroups(catalog).map(group => [group.title, group.cards.length]), [["Agent", 3], ["Repo", 4], ["Forge", 1]]);
  assert.deepEqual(typeGroups(catalog, "repo").map(group => [group.connector, group.cards.map(card => card.key)]), [["repo", ["import", "type:ssh-key", "type:basic-auth", "type:opaque"]], ["forge", ["secret:token"]]]);
  assert.deepEqual(typeGroups(catalog, "agent").map(group => group.connector), ["agent"]);
});

test("a wizard route opens step 2 on a named card, a historical route with a single card, else step 1", () => {
  assert.equal(findCard(catalog, "agent/secret:key").method, "key");
  assert.equal(findCard(catalog, "agent/login").key, "login:login");
  assert.equal(findCard(catalog, "nope/login"), undefined);
  const named = wizardStart(catalog, { type: "agent/secret:key" });
  assert.deepEqual([named.step, named.card.id, named.connector], [2, "agent/secret:key", "agent"]);
  // Filtered on a connector, New identity opens step 1 with its cards, even a single one.
  assert.deepEqual([wizardStart(catalog, { filter: "forge" }).step, wizardStart(catalog, { filter: "forge" }).groups.length], [1, 1]);
  // …/new-identity on a connector with one token card opens it; on one with several, step 1.
  assert.equal(wizardStart(catalog, { filter: "forge", action: "new-identity" }).card.id, "forge/secret:token");
  assert.equal(wizardStart(catalog, { filter: "agent", action: "new-identity" }).step, 1);
  assert.equal(wizardStart(catalog, { filter: "repo", action: "new-identity" }).step, 1);
  // …/new-login names the login.
  assert.equal(wizardStart(catalog, { filter: "agent", action: "new-login" }).card.id, "agent/login:login");
  // A bare connector as the type: its cards, without filtering the list Cancel returns to.
  const bare = wizardStart(catalog, { type: "repo" });
  assert.deepEqual([bare.step, bare.connector, bare.groups.map(group => group.connector)], [1, "repo", ["repo", "forge"]]);
  assert.equal(wizardStart(catalog, {}).groups.length, 3);
});

test("a connector whose login allows a host folder gets a Use this host's login card, with a stable route; others do not", () => {
  // hostLogin is what GET /api/connectors says of a login method with a host: block (#1909).
  const hosted = { ...agent, hostLogin: true };
  assert.deepEqual(cardsOf(hosted).map(card => [card.id, card.kind, card.heading]), [
    ["agent/login:login", "login", "Log in · login"],
    ["agent/host", "host", "Use this host's login"],
    ["agent/secret:sub", "secret", "sub"],
    ["agent/secret:key", "secret", "key"],
  ]);
  assert.equal(cardsOf(hosted)[1].description, "Link the Agent login folder of the account running kuke serve instead of logging in again.");
  for (const connector of catalog) assert.equal(cardsOf(connector).some(card => card.kind === "host"), false, connector.name);
  // The git import card is not a host login card, and stays as it is.
  assert.deepEqual(cardsOf(repo).map(card => card.kind), ["import", "type", "type", "type"]);
  const withHost = [hosted, repo, forge, pulls];
  assert.equal(findCard(withHost, "agent/host").kind, "host");
  assert.equal(findCard(catalog, "agent/host"), undefined);
  const named = wizardStart(withHost, { type: "agent/host" });
  assert.deepEqual([named.step, named.card.id, named.connector], [2, "agent/host", "agent"]);
  assert.deepEqual(typeGroups(withHost, "agent")[0].cards.map(card => card.key), ["login:login", "host", "secret:sub", "secret:key"]);
  // The historical routes are unchanged: …/new-identity still opens a single token card, …/new-login the login.
  const solo = { name: "solo", title: "Solo", hostLogin: true, secretTypes: ["opaque"], methods: [
    { name: "login", delivery: "stateVolume", default: true },
    { name: "key", delivery: "env", slot: "solo-key" },
  ] };
  assert.equal(wizardStart([solo], { filter: "solo", action: "new-identity" }).card.id, "solo/secret:key");
  assert.equal(wizardStart([solo], { filter: "solo", action: "new-login" }).card.id, "solo/login:login");
});
