import test from "node:test";
import assert from "node:assert/strict";
import {
  defaultTogglable, deleteRefusal, harnessOrigin, harnessUpdateAPI, harnessUpdateBody, inheritingHarnessTeams,
  outOfDate, outOfSyncNote, shortCommit, updateSummary,
} from "./harnesses.mjs";

const origin = { source: "kukeon", path: "team/harnesses/claude", commit: "0123456789abcdef0123", kukeVersion: "v1.2.0" };

test("a Blueprint with an origin is a harness Blueprint; a hand-written one is not", () => {
  assert.deepEqual(harnessOrigin({ metadata: { name: "claude", origin } }), origin);
  assert.equal(harnessOrigin({ metadata: { name: "mine" } }), null);
  assert.equal(harnessOrigin({ metadata: { origin: { path: "x" } } }), null);
  assert.equal(shortCommit(origin.commit), "0123456789ab");
});

test("another kuke version's Blueprint is out of date", () => {
  assert.equal(outOfDate(harnessOrigin({ metadata: { origin } }), "v1.2.0"), false);
  assert.equal(outOfDate(harnessOrigin({ metadata: { origin } }), "v1.3.0"), true);
  assert.equal(outOfDate(harnessOrigin({ metadata: { origin } }), ""), false);
  assert.equal(outOfDate(null, "v1.3.0"), false);
});

test("Update's route and body", () => {
  assert.equal(harnessUpdateAPI("claude", true), "/harnesses/claude/update/preview");
  assert.equal(harnessUpdateAPI("a b"), "/harnesses/a%20b/update");
  assert.deepEqual(harnessUpdateBody("  v2 "), { ref: "v2" });
  assert.deepEqual(harnessUpdateBody(""), {});
});

test("Delete names the Configs that use the Blueprint", () => {
  assert.equal(deleteRefusal([]), "");
  assert.equal(deleteRefusal(["web-dev-claude"]), "Config web-dev-claude uses this Blueprint: delete it first.");
  assert.equal(deleteRefusal(["a", "b"]), "Configs a, b use this Blueprint: delete them first.");
});

test("shell has no default toggle; inheriting teams are those without their own harnesses", () => {
  assert.equal(defaultTogglable("claude"), true);
  assert.equal(defaultTogglable("shell"), false);
  assert.deepEqual(inheritingHarnessTeams([{ name: "kuke", harnessesInherited: false }, { name: "web", harnessesInherited: true }]), ["web"]);
});

test("an Update's summary and the Configs it puts OutOfSync", () => {
  const preview = { name: "claude", before: { commit: "aaaaaaaaaaaaaaaa" }, after: { commit: "bbbbbbbbbbbbbbbb" }, users: ["web-dev-claude"], written: false };
  assert.equal(updateSummary(preview), "Update renders harness claude at bbbbbbbbbbbb (was aaaaaaaaaaaa).");
  assert.equal(updateSummary({ ...preview, written: true }), "Updated harness claude at bbbbbbbbbbbb (was aaaaaaaaaaaa).");
  assert.equal(updateSummary({ ...preview, after: preview.before }), "Update renders harness claude at aaaaaaaaaaaa, unchanged.");
  assert.equal(outOfSyncNote(preview), "Config going OutOfSync: web-dev-claude. Each takes the new Blueprint when its cells restart.");
  assert.equal(outOfSyncNote({ users: [] }), "No Config uses this harness.");
});
