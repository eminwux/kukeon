import assert from "node:assert/strict";
import test from "node:test";
import {
  availableLifecycleActions,
  canConfirmDestructiveAction,
  cellRemovalConfirmed,
  cellsWithin,
  descendantCounts,
  disruptsDaemon,
  pageAfterRemoval,
  parentActionsAllowed,
  deleteOperationComplete,
  purgeOperationComplete,
  requestedPurgeOptions,
} from "../src/lifecycle-policy.js";

test("primary lifecycle actions follow the reported operational state", () => {
  assert.deepEqual(availableLifecycleActions("Ready"), ["stop", "restart"]);
  assert.deepEqual(availableLifecycleActions("Stopped"), ["start"]);
  assert.deepEqual(availableLifecycleActions(undefined), ["start"]);
});

test("destructive actions require acknowledgment or the exact full purge scope", () => {
  assert.equal(canConfirmDestructiveAction("kill", false, "", "r / s / t / c"), false);
  assert.equal(canConfirmDestructiveAction("kill", true, "", "r / s / t / c"), true);
  assert.equal(canConfirmDestructiveAction("delete", false, "", "r / s / t / c"), false);
  assert.equal(canConfirmDestructiveAction("delete", true, "", "r / s / t / c"), true);
  assert.equal(canConfirmDestructiveAction("purge", true, "r / s / t", "r / s / t / c"), false);
  assert.equal(canConfirmDestructiveAction("purge", false, "r / s / t / c", "r / s / t / c"), true);
});

test("purge flags remain opt-in", () => {
  assert.deepEqual(requestedPurgeOptions(), { force: false, cascade: false });
  assert.deepEqual(requestedPurgeOptions(true, false), { force: true, cascade: false });
  assert.deepEqual(requestedPurgeOptions(false, true), { force: false, cascade: true });
});

test("cell removal requires daemon metadata deletion or a confirming fresh read", () => {
  assert.equal(cellRemovalConfirmed(true, true), true);
  assert.equal(cellRemovalConfirmed(false, false), true);
  assert.equal(cellRemovalConfirmed(false, true), false);
  assert.equal(cellRemovalConfirmed(false, null), false);
});

test("partial Delete and Purge results are not presented as complete", () => {
  assert.equal(deleteOperationComplete({ metadataDeleted: true, cgroupDeleted: true }), true);
  assert.equal(deleteOperationComplete({ metadataDeleted: false, cgroupDeleted: true }), false);
  assert.equal(deleteOperationComplete({ metadataDeleted: true, cgroupDeleted: false }), false);
  assert.equal(purgeOperationComplete({ purgeSucceeded: true, metadataDeleted: true, cgroupDeleted: true }), true);
  assert.equal(purgeOperationComplete({ purgeSucceeded: false, metadataDeleted: true, cgroupDeleted: true }), false);
  assert.equal(purgeOperationComplete({ purgeSucceeded: true, metadataDeleted: false, cgroupDeleted: true }), false);
});

test("parent row actions are hidden only on the kuke-system realm row", () => {
  assert.equal(parentActionsAllowed(["default"]), true);
  assert.equal(parentActionsAllowed(["kuke-system"]), false);
  assert.equal(parentActionsAllowed(["kuke-system", "kukeon"]), true);
  assert.equal(parentActionsAllowed(["kuke-system", "kukeon", "kukeon"]), true);
  assert.equal(parentActionsAllowed(["r", "s", "t", "c"]), false);
  assert.equal(disruptsDaemon(["kuke-system", "kukeon"]), true);
  assert.equal(disruptsDaemon(["default", "kuke-system"]), false);
});

test("a removed scope's page opens its list, a page inside it home, and any other page stays", () => {
  const after = (view, scope, removed) => pageAfterRemoval({ view, scope }, removed);
  for (const removed of [["dev"], ["dev", "web"], ["dev", "web", "api"]]) assert.equal(after("resource", removed, removed), "list");
  assert.equal(after("resource", ["dev", "web"], ["dev"]), "home");
  assert.equal(after("workspace", ["dev", "web", "api", "cell"], ["dev", "web"]), "home");
  assert.equal(after("volumes", ["dev", "data"], ["dev"]), "home");
  assert.equal(after("images", ["dev", "example/work:v1"], ["dev"]), "home");
  // The list a row was removed from, a parent's page, and another scope's.
  assert.equal(after("spaces", [], ["dev", "web"]), "");
  assert.equal(after("resource", ["dev"], ["dev", "web"]), "");
  assert.equal(after("resource", ["prod", "web"], ["dev", "web"]), "");
  // Pages whose scope is a name, not a path: a team called like the realm, a Volume called like the space.
  for (const view of ["teams", "sources", "identities", "daemon-connectors"]) assert.equal(after(view, ["dev"], ["dev"]), "", view);
  assert.equal(after("volumes", ["dev", "web"], ["dev", "web"]), "");
});

test("descendant counts and removed cells come from the inventory beneath the scope", () => {
  const rows = [
    [{ scope: ["r"] }, { scope: ["r2"] }],
    [{ scope: ["r", "s"] }, { scope: ["r", "s2"] }, { scope: ["r2", "s"] }],
    [{ scope: ["r", "s", "t"] }, { scope: ["r", "s2", "t"] }],
    [{ scope: ["r", "s", "t", "c1"] }, { scope: ["r", "s", "t", "c2"] }, { scope: ["r2", "s", "t", "c"] }],
  ];
  assert.deepEqual(descendantCounts(rows, ["r"]), [2, 2, 2]);
  assert.deepEqual(descendantCounts(rows, ["r", "s"]), [1, 2]);
  assert.deepEqual(descendantCounts(rows, ["r", "s2", "t"]), [0]);
  assert.deepEqual(cellsWithin(rows, ["r", "s"]), [["r", "s", "t", "c1"], ["r", "s", "t", "c2"]]);
  assert.deepEqual(cellsWithin(rows, ["r2"]), [["r2", "s", "t", "c"]]);
});
