import assert from "node:assert/strict";
import test from "node:test";
import { headingAction } from "./heading-action.mjs";

test("a list has the New button of its own kind", () => {
  assert.deepEqual(headingAction({ view: "blueprints", scope: [] }), { label: "New blueprint", route: "/new-blueprint" });
  assert.deepEqual(headingAction({ view: "configs", scope: [] }), { label: "New config", route: "/new-config" });
  assert.deepEqual(headingAction({ view: "volumes", scope: [] }), { label: "New volume", route: "/new-volume" });
  assert.deepEqual(headingAction({ view: "secrets", scope: [] }), { label: "New secret", route: "/new-secret" });
  assert.deepEqual(headingAction({ view: "teams", scope: [] }), { label: "New team", route: "/new-team" });
  assert.deepEqual(headingAction({ view: "sources", scope: [] }), { label: "New source", route: "/new-source" });
  assert.deepEqual(headingAction({ view: "cells", scope: [] }), { label: "New cell", route: "/new" });
});

test("a scope list's New button prefills the parent the list is filtered to", () => {
  const parent = ["dev", "web"];
  assert.deepEqual(headingAction({ view: "realms", scope: [] }), { label: "New realm", route: "/new-realm" });
  assert.deepEqual(headingAction({ view: "spaces", scope: [], parent: [] }), { label: "New space", route: "/new-space" });
  assert.deepEqual(headingAction({ view: "spaces", scope: [], parent: ["dev"] }), { label: "New space", route: `/new-space?parent=${encodeURIComponent('["dev"]')}` });
  assert.deepEqual(headingAction({ view: "stacks", scope: [], parent }), { label: "New stack", route: `/new-stack?parent=${encodeURIComponent(JSON.stringify(parent))}` });
});

test("the Identities list's New button opens the wizard on the connector the list is filtered to", () => {
  assert.deepEqual(headingAction({ view: "identities", scope: [] }), { label: "New identity", route: "/identities/new" });
  assert.deepEqual(headingAction({ view: "identities", scope: [], connector: "a b" }), { label: "New identity", route: "/identities/new?connector=a%20b" });
  for (const section of ["assignments", "defaults", "new"]) assert.equal(headingAction({ view: "identities", scope: [], section, connector: "github" }), undefined, section);
  for (const action of ["identity", "login", "rotate-identity", "new-identity", "new-login"]) assert.equal(headingAction({ view: "identities", scope: ["github"], action }), undefined, action);
});

test("entity pages, create pages and other views have no New button", () => {
  assert.equal(headingAction({ view: "blueprints", scope: ["dev", "web"] }), undefined);
  assert.equal(headingAction({ view: "secrets", scope: ["dev", "token"] }), undefined);
  assert.equal(headingAction({ view: "teams", scope: ["web"] }), undefined);
  assert.equal(headingAction({ view: "sources", scope: ["agents"] }), undefined);
  for (const view of ["new-blueprint", "new-config", "new-volume", "new-secret", "new-realm", "new-space", "new-stack", "new-team", "new-source", "workbench", "images", "constructor"]) assert.equal(headingAction({ view, scope: [] }), undefined, view);
});
