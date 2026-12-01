import assert from "node:assert/strict";
import test from "node:test";
import { hasTarget, newBlueprintDocument, retarget } from "./blueprint-document.mjs";

test("the starting document names the Blueprint and only the scope levels that are set", () => {
  const text = newBlueprintDocument("web", ["dev", "shared"]);
  assert.match(text, /^apiVersion: v1beta1\nkind: CellBlueprint\nmetadata:\n  name: "web"\n  realm: "dev"\n  space: "shared"\nspec:\n/);
  assert.doesNotMatch(text, /stack:/);
});

test("a new name or scope replaces the metadata and keeps the other edits", () => {
  const from = { name: "", scope: [] };
  const to = { name: "$&", scope: ["dev", "shared", "services"] };
  const edited = newBlueprintDocument("", []).replace("id: main", "id: work");
  const text = retarget(edited, from, to);
  assert.equal(text, newBlueprintDocument("$&", to.scope).replace("id: main", "id: work"));
  assert.ok(hasTarget(text, to));
  assert.ok(!hasTarget(text, from));
});

test("metadata edited by hand is left alone", () => {
  const from = { name: "web", scope: ["dev"] };
  const text = newBlueprintDocument("web", ["dev"]).replace('name: "web"', "name: mine");
  assert.equal(retarget(text, from, { name: "other", scope: ["prod"] }), text);
  assert.ok(!hasTarget(text, from));
});
