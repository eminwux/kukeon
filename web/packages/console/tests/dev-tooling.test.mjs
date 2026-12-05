import assert from "node:assert/strict";
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { tokensCss } from "./tokens.mjs";

// The guards are development tooling (#1950): the test palette, the component gallery and the Stylelint
// configuration never ship.
const web = fileURLToPath(new URL("../../../", import.meta.url));
const debugCss = readFileSync(join(web, "apps/local/dev/tokens.debug.css"), "utf8");
const colourTokens = css => new Set([...css.replace(/\/\*[\s\S]*?\*\//g, "").matchAll(/(--color-[\w-]+)\s*:/g)].map(match => match[1]));
const files = dir => existsSync(dir) ? readdirSync(dir, { withFileTypes: true }).flatMap(entry => entry.isDirectory() ? files(join(dir, entry.name)) : [join(dir, entry.name)]) : [];
const shipped = [join(web, "../internal/webui/dist"), join(web, "packages/console/dist"), join(web, "packages/ui/dist"), join(web, "packages/api-client/dist")];

test("the test palette overrides every colour token, and only colour tokens", () => {
  assert.deepEqual([...colourTokens(debugCss)].sort(), [...colourTokens(tokensCss)].sort());
  assert.doesNotMatch(debugCss.replace(/\/\*[\s\S]*?\*\//g, ""), /--(?!color-)[\w-]+\s*:/);
});

test("the test palette loads only under the dev server, on ?palette=debug", () => {
  const config = readFileSync(join(web, "apps/local/vite.config.ts"), "utf8");
  assert.match(config, /apply: "serve"/);
  assert.match(config, /palette"\) === "debug"/);
});

test("neither the test palette, the component gallery nor the lint configuration is in internal/webui/dist or a published package", () => {
  const embedded = files(join(web, "../internal/webui/dist"));
  assert.ok(embedded.length > 0, "internal/webui/dist is empty");
  for (const file of shipped.flatMap(files)) {
    assert.doesNotMatch(file, /tokens\.debug|stylelint|gallery|dev\/components/, file);
    const text = readFileSync(file, "latin1");
    assert.doesNotMatch(text, /tokens\.debug|palette=debug|"debug"\) \{ const link|stylelint|gallery-example|data-component|dev\/components/, file);
  }
  for (const name of ["console", "ui", "api-client"]) {
    const manifest = JSON.parse(readFileSync(join(web, `packages/${name}/package.json`), "utf8"));
    assert.deepEqual(manifest.files, ["dist"], `@kukeon/${name} publishes more than dist/`);
    assert.equal(manifest.dependencies?.stylelint ?? manifest.devDependencies?.stylelint, undefined);
  }
});
