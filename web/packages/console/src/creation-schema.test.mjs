import assert from "node:assert/strict";
import test from "node:test";
import { cellAdvanced, containerFields, setSummary } from "./creation-schema.mjs";

const keys = fields => fields.flatMap(field => [field.key, ...(field.fields ? keys(field.fields) : [])]);

test("manual schema covers every authorable ContainerSpec field", () => {
  const authored = new Set(containerFields.map(field => field.key));
  const expected = [
    "id", "root", "image", "command", "args", "workingDir", "env", "volumes",
    "privileged", "hostNetwork", "hostPID", "hostCgroup", "user", "readOnlyRootFilesystem", "capabilities", "securityOpts",
    "devices", "tmpfs", "resources", "secrets", "repos", "git", "cniConfigPath", "restartPolicy", "restartBackoffSeconds",
    "restartMaxRetries", "attachable", "tty",
  ];
  assert.deepEqual([...authored].sort(), [...expected].sort());
});

test("nested configuration covers scoped refs, resource controls, Git, TTY, and mounts", () => {
  const nested = new Set(keys(containerFields));
  for (const key of ["volumeRef", "secretRef", "sizeBytes", "mode", "ensure", "add", "drop", "memoryLimitBytes", "cpuShares", "pidsLimit", "fromFile", "fromEnv", "mountPath", "branch", "ref", "required", "author", "committer", "signingKey", "allowedSigners", "prompt", "logFile", "logLevel", "onInit", "runOn", "options"]) {
    assert.ok(nested.has(key), `missing nested field ${key}`);
  }
});

test("Cell advanced schema keeps root handling explicit and exposes runtime options", () => {
  assert.deepEqual(cellAdvanced.map(field => field.key), ["rootContainerId", "tty", "nestedCgroupRuntime", "ignoreDiskPressure"]);
});

test("setSummary counts the fields that differ from the empty form value", () => {
  const fields = [{ key: "a", kind: "text" }, { key: "b", kind: "boolean" }, { key: "c", kind: "strings" }, { key: "d", kind: "object" }, { key: "e", kind: "number" }];
  assert.equal(setSummary(fields, undefined), "Defaults");
  assert.equal(setSummary(fields, { a: "", b: false, c: [], d: { x: "", y: [] }, e: undefined }), "Defaults");
  assert.equal(setSummary(fields, { a: "x", b: true, c: ["1"], d: { x: "1" }, e: 0 }), "5 set");
  assert.equal(setSummary(fields, { b: true, other: "ignored" }), "1 set");
});
