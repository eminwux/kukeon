import assert from "node:assert/strict";
import test from "node:test";
import { newScopeRoute, newScopeViews, parentParam } from "./scope-route.mjs";

// What readRoute does with a create page's route.
function read(route) {
  const [path, query] = route.split("?");
  const depth = newScopeViews.indexOf(path.slice(1));
  return { depth, parent: parentParam(new URLSearchParams(query).get("parent"), depth) };
}

test("each kind has its create page", () => {
  assert.deepEqual(newScopeViews, ["new-realm", "new-space", "new-stack"]);
  assert.deepEqual([0, 1, 2].map(depth => newScopeRoute(depth)), ["/new-realm", "/new-space", "/new-stack"]);
});

test("a create page's route carries the levels its kind has above it", () => {
  const parent = ["dev", "a b/c?&"];
  assert.equal(newScopeRoute(0, parent), "/new-realm");
  assert.deepEqual(read(newScopeRoute(1, parent)), { depth: 1, parent: ["dev"] });
  assert.deepEqual(read(newScopeRoute(2, parent)), { depth: 2, parent });
  assert.deepEqual(read(newScopeRoute(2, ["dev"])), { depth: 2, parent: ["dev"] });
});

test("parentParam keeps only a list of names, cut to its limit", () => {
  assert.deepEqual(parentParam(null, 2), []);
  assert.deepEqual(parentParam('"dev"', 2), []);
  assert.deepEqual(parentParam('["dev", 1]', 2), []);
  assert.deepEqual(parentParam('["a", "b", "c"]', 2), ["a", "b"]);
  assert.deepEqual(parentParam('["a"]', 0), []);
  assert.throws(() => parentParam("[", 2));
});
