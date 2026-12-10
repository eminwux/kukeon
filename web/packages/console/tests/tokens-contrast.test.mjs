import assert from "node:assert/strict";
import test from "node:test";
import { contrast, readTokens, styleCss, tokensCss } from "./tokens.mjs";

// Comfortable dark and contrast (#1950; #1567 before it). Every pair is read from tokens.css.
const tokens = readTokens();
const colour = name => {
  const value = tokens[name];
  assert.match(value ?? "", /^#[0-9a-f]{6}$/, `--${name} is not a #rrggbb token`);
  return value;
};
const check = (fore, back, min) => {
  const ratio = contrast(colour(fore), colour(back));
  assert.ok(ratio >= min, `--${fore} is ${ratio.toFixed(2)}:1 on --${back}, below ${min}:1`);
};

const backgrounds = ["color-bg", "color-bg-well", "color-surface", "color-surface-raised", "color-fill-hover", "color-fill-selected"];
const texts = ["color-text", "color-text-muted", "color-text-subtle", "color-accent", "color-success", "color-neutral", "color-warning", "color-danger", "color-info"];
const states = ["success", "neutral", "warning", "danger", "info"];

test("every colour is a --color-* token defined once, in one :root block", () => {
  assert.equal((tokensCss.match(/^:root\s*\{/gm) ?? []).length, 1);
  const names = [...tokensCss.matchAll(/(--color-[\w-]+)\s*:/g)].map(match => match[1]);
  assert.equal(new Set(names).size, names.length, "a colour token is defined twice");
  for (const name of names) assert.equal((styleCss.match(new RegExp(`${name}\\s*:`, "g")) ?? []).length, 0, `${name} is also defined in style.css`);
});

test("no old token name remains in the stylesheet or the token file", () => {
  for (const old of ["canvas", "sidebar", "panel", "code", "terminal-bg", "line", "hover", "selected", "muted", "text", "accent", "mono", "scrim", "error", "error-bg", "warning", "font-xs", "font-sm", "font-md", "font-lg"]) {
    for (const [file, css] of [["style.css", styleCss], ["tokens.css", tokensCss]]) assert.doesNotMatch(css, new RegExp(`--${old}(?![\\w-])`), `--${old} in ${file}`);
  }
  for (const css of [styleCss, tokensCss]) assert.doesNotMatch(css, /--status-/);
});

test("no background token is pure black and no text token is pure white", () => {
  for (const name of backgrounds) assert.notEqual(colour(name), "#000000", `--${name}`);
  for (const name of ["color-text", "color-text-muted", "color-text-subtle", "color-text-on-accent", "color-terminal-fg"]) assert.notEqual(colour(name), "#ffffff", `--${name}`);
});

test("body and muted text reach 7:1 on the page, the well and the surface", () => {
  for (const fore of ["color-text", "color-text-muted"]) for (const back of ["color-bg", "color-bg-well", "color-surface"]) check(fore, back, 7);
});

test("every text token reaches 4.5:1 on every surface it is used on, and on-accent text on the accent", () => {
  for (const fore of texts) for (const back of backgrounds) check(fore, back, 4.5);
  for (const state of states) {
    check(`color-${state}`, `color-${state}-bg`, 4.5);
    check("color-text", `color-${state}-bg`, 4.5);
    check("color-text-muted", `color-${state}-bg`, 4.5);
  }
  check("color-text-on-accent", "color-accent", 4.5);
  check("color-bg", "color-text", 4.5); // the tooltip and the brand mark invert the text and the page
});

test("the strong border reaches 3:1 on the page, the surface and the raised surface", () => {
  for (const back of ["color-bg", "color-surface", "color-surface-raised"]) check("color-border-strong", back, 3);
});

// The Meter's fill against its track (#2021): a graphic, so 3:1, and in practice 5.9:1, 8.0:1 and 7.3:1.
test("each meter fill reaches 3:1 on its track", () => {
  check("color-accent", "color-fill-selected", 3);
  check("color-warning", "color-warning-bg", 3);
  check("color-danger", "color-danger-bg", 3);
});

// A stale meter or sparkline (#2029) is drawn at --opacity-stale over the section surface: a graphic, so 3:1.
// At .45 the accent and danger fills fell to 2.67:1 and 2.82:1.
test("each meter fill reaches 3:1 on the surface at the stale opacity", () => {
  const opacity = Number(tokens["opacity-stale"]);
  assert.ok(opacity > 0 && opacity <= 1, `--opacity-stale is ${tokens["opacity-stale"]}`);
  const rgb = hex => [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16));
  const over = (fore, back) => `#${rgb(fore).map((v, i) => Math.round(v * opacity + rgb(back)[i] * (1 - opacity)).toString(16).padStart(2, "0")).join("")}`;
  for (const fill of ["color-accent", "color-warning", "color-danger"]) {
    const ratio = contrast(over(colour(fill), colour("color-surface")), colour("color-surface"));
    assert.ok(ratio >= 3, `--${fill} at --opacity-stale is ${ratio.toFixed(2)}:1 on --color-surface, below 3:1`);
  }
});

test("the token file says how future themes are added and there is no theme switcher", () => {
  assert.match(tokensCss, /Future themes supply alternative values for these tokens\./);
  assert.doesNotMatch(styleCss, /data-theme|prefers-color-scheme/);
});
