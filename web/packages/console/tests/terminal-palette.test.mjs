import assert from "node:assert/strict";
import test from "node:test";
import { ansiKeys, ansiToken, terminalFont, terminalPalette } from "../src/terminal-palette.js";
import { readTokens, tokenStyle } from "./tokens.mjs";

const keys = ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white",
  "brightBlack", "brightRed", "brightGreen", "brightYellow", "brightBlue", "brightMagenta", "brightCyan", "brightWhite"];

test("the palette names exactly the 16 ANSI colours, each a --color-ansi-* token", () => {
  assert.deepEqual([...ansiKeys], keys);
  assert.equal(ansiToken("brightBlack"), "--color-ansi-bright-black");
  const tokens = readTokens();
  for (const key of keys) assert.match(tokens[ansiToken(key).slice(2)] ?? "", /^#[0-9a-f]{6}$/, `${ansiToken(key)} is not a token`);
});

test("the ANSI tokens are the palette restored in #1401, unchanged", () => {
  const palette = terminalPalette(tokenStyle());
  assert.deepEqual(Object.fromEntries(keys.map(key => [key, palette[key]])), {
    black: "#000000", red: "#cd0000", green: "#00cd00", yellow: "#cdcd00", blue: "#0000ee", magenta: "#cd00cd", cyan: "#00cdcd", white: "#e5e5e5",
    brightBlack: "#7f7f7f", brightRed: "#ff0000", brightGreen: "#00ff00", brightYellow: "#ffff00", brightBlue: "#5c5cff", brightMagenta: "#ff00ff", brightCyan: "#00ffff", brightWhite: "#ffffff",
  });
});

test("the terminal sits in the well and takes its foreground, cursor, selection and font from the tokens", () => {
  const tokens = readTokens();
  const palette = terminalPalette(tokenStyle());
  assert.equal(palette.background, tokens["color-bg-well"]);
  assert.equal(palette.cursorAccent, tokens["color-bg-well"]);
  assert.equal(palette.foreground, tokens["color-terminal-fg"]);
  assert.equal(palette.cursor, tokens["color-terminal-cursor"]);
  assert.equal(palette.selectionBackground, tokens["color-terminal-selection"]);
  assert.equal(terminalFont(tokenStyle()), tokens["font-mono"]);
  // Not the navy of before #1950.
  assert.notEqual(palette.background, "#0d1421");
});
