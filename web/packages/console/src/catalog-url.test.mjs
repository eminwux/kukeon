import assert from "node:assert/strict";
import test from "node:test";
import { catalogAPI, catalogApplyAPI, catalogCreateAPI, catalogDeleteAPI, catalogDocumentAPI, referenceScope } from "./catalog-url.mjs";

function parse(url) {
  const parsed = new URL(url, "http://kukeon.invalid");
  return { path: parsed.pathname, params: Object.fromEntries(parsed.searchParams) };
}

const refs = {
  realm: { name: "claude", realm: "default" },
  space: { name: "claude", realm: "default", space: "team" },
  stack: { name: "claude", realm: "default", space: "team", stack: "agents" },
};

for (const kind of ["blueprints", "configs"]) {
  test(`${kind} URLs keep the name out of every scope slot`, () => {
    assert.deepEqual(parse(catalogAPI(kind, referenceScope(refs.realm))), { path: `/catalog/${kind}/claude`, params: { realm: "default" } });
    assert.deepEqual(parse(catalogAPI(kind, referenceScope(refs.space))), { path: `/catalog/${kind}/claude`, params: { realm: "default", space: "team" } });
    assert.deepEqual(parse(catalogAPI(kind, referenceScope(refs.stack))), { path: `/catalog/${kind}/claude`, params: { realm: "default", space: "team", stack: "agents" } });
    for (const ref of Object.values(refs)) {
      assert.ok(!Object.values(parse(catalogAPI(kind, referenceScope(ref))).params).includes(ref.name));
    }
  });
}

test("reference scope ignores non-string and empty coordinates", () => {
  assert.deepEqual(referenceScope({ name: "claude", realm: "default", space: "", stack: undefined }), ["default", "claude"]);
  assert.deepEqual(referenceScope(undefined), []);
});

test("names are path-encoded", () => {
  assert.equal(catalogAPI("configs", ["default", "a b"]), "/catalog/configs/a%20b?realm=default");
});

test("delete URLs append /delete to the path and keep the scope query", () => {
  assert.deepEqual(parse(catalogDeleteAPI("secrets", ["default", "team", "agents", "cell", "token"])), { path: "/catalog/secrets/token/delete", params: { realm: "default", space: "team", stack: "agents", cell: "cell" } });
  assert.equal(catalogDeleteAPI("configs", ["default", "a b"]), "/catalog/configs/a%20b/delete?realm=default");
});

test("document and apply URLs append their action to the path and keep the scope query", () => {
  const scope = ["default", "team", "agents", "claude"];
  const params = { realm: "default", space: "team", stack: "agents" };
  assert.deepEqual(parse(catalogDocumentAPI("blueprints", scope)), { path: "/catalog/blueprints/claude/document", params });
  assert.deepEqual(parse(catalogApplyAPI("configs", scope)), { path: "/catalog/configs/claude/apply", params });
  assert.equal(catalogApplyAPI("configs", ["default", "a b"]), "/catalog/configs/a%20b/apply?realm=default");
});

test("the create URL of a document has no name and no scope", () => {
  assert.equal(catalogCreateAPI("blueprints"), "/catalog/blueprints");
});

test("the create URL of a form names the entity and its scope", () => {
  assert.equal(catalogCreateAPI("volumes", ["default", "data"]), "/catalog/volumes/data?realm=default");
  assert.deepEqual(parse(catalogCreateAPI("volumes", ["default", "team", "agents", "data"])), { path: "/catalog/volumes/data", params: { realm: "default", space: "team", stack: "agents" } });
});
