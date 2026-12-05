import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

// No colour literal in the console's and the UI package's scripts (#1950): every colour is a token in
// tokens.css. Stylelint (web/stylelint.config.mjs) guards the stylesheets; this guards .ts, .tsx, .js and .mjs
// (unit tests next to the sources are not UI code: their titles name issues such as "(#1733)").
const roots = ["../src", "../../ui/src"].map(path => fileURLToPath(new URL(path, import.meta.url)));
const sources = dir => readdirSync(dir, { withFileTypes: true }).flatMap(entry =>
  entry.isDirectory() ? sources(join(dir, entry.name)) : /\.(tsx?|m?js)$/.test(entry.name) && !/\.test\.m?js$/.test(entry.name) ? [join(dir, entry.name)] : []);

// Comments name issues (#1790), which read like four-digit hex colours, so they go first. Single-line strings
// are kept as they are, so a // inside one (a URL) is not taken for a comment.
const withoutComments = code => code.replace(/("(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|`(?:\\.|[^`\\])*`)|\/\/[^\n]*|\/\*[\s\S]*?\*\//g, (match, string) => string ?? " ");

const literals = [
  /(?<![\w&#])#(?:[0-9a-fA-F]{8}|[0-9a-fA-F]{6}|[0-9a-fA-F]{3,4})(?![\w-])/g,
  /\b(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch)\(/g,
  /\bcolor\(\s*(?:srgb|srgb-linear|display-p3|a98-rgb|prophoto-rgb|rec2020|xyz|xyz-d50|xyz-d65)\b/g,
];
export function colourLiterals(code) {
  const stripped = withoutComments(code);
  return literals.flatMap(re => [...stripped.matchAll(re)].map(match => match[0]));
}

test("the scanner finds hex and functional colours and skips issue numbers in comments", () => {
  assert.deepEqual(colourLiterals('const a = "#1f2328"; // issue #1790\n/* #1401 */ style={{ color: "rgb(1, 2, 3)" }} x = `#abc`;'), ["#1f2328", "#abc", "rgb("]);
  assert.deepEqual(colourLiterals('const url = "https://example.com/#top"; const b = "a#1234"; {/* #1754 */}'), []);
  assert.deepEqual(colourLiterals("const c = 'hsl(10 20% 30%)', d = \"color(display-p3 1 0 0)\";"), ["hsl(", "color(display-p3"]);
});

test("no colour literal in web/packages/console/src or web/packages/ui/src", () => {
  const files = roots.flatMap(sources);
  assert.ok(files.length > 50, "the source trees were not found");
  const found = files.flatMap(file => colourLiterals(readFileSync(file, "utf8")).map(literal => `${file}: ${literal}`));
  assert.deepEqual(found, []);
});
