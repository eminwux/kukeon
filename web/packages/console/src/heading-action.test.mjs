import assert from "node:assert/strict";
import test from "node:test";
import { headingAction } from "./heading-action.mjs";

test("a list has the New button of its own kind", () => {
  assert.deepEqual(headingAction({ view: "blueprints", scope: [] }), { label: "New blueprint", route: "/new-blueprint" });
  assert.deepEqual(headingAction({ view: "configs", scope: [] }), { label: "New config", route: "/new-config" });
  assert.deepEqual(headingAction({ view: "cells", scope: [] }), { label: "New cell", route: "/new" });
});

test("entity pages, create pages and other views have no New button", () => {
  assert.equal(headingAction({ view: "blueprints", scope: ["dev", "web"] }), undefined);
  for (const view of ["new-blueprint", "new-config", "workbench", "images", "constructor"]) assert.equal(headingAction({ view, scope: [] }), undefined, view);
});
