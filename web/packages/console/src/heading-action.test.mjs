import assert from "node:assert/strict";
import test from "node:test";
import { headingAction } from "./heading-action.mjs";

test("a list has the New button of its own kind", () => {
  assert.deepEqual(headingAction({ view: "blueprints", scope: [] }), { label: "New blueprint", route: "/new-blueprint" });
  assert.deepEqual(headingAction({ view: "configs", scope: [] }), { label: "New config", route: "/new-config" });
  assert.deepEqual(headingAction({ view: "volumes", scope: [] }), { label: "New volume", route: "/new-volume" });
  assert.deepEqual(headingAction({ view: "secrets", scope: [] }), { label: "New secret", route: "/new-secret" });
  assert.deepEqual(headingAction({ view: "cells", scope: [] }), { label: "New cell", route: "/new" });
});

test("entity pages, create pages and other views have no New button", () => {
  assert.equal(headingAction({ view: "blueprints", scope: ["dev", "web"] }), undefined);
  assert.equal(headingAction({ view: "secrets", scope: ["dev", "token"] }), undefined);
  for (const view of ["new-blueprint", "new-config", "new-volume", "new-secret", "workbench", "images", "constructor"]) assert.equal(headingAction({ view, scope: [] }), undefined, view);
});
