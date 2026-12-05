import { readFileSync } from "node:fs";

// The token file's text and its :root custom properties, for the unit tests (#1950).
export const tokensCss = readFileSync(new URL("../src/tokens.css", import.meta.url), "utf8");
export const styleCss = readFileSync(new URL("../src/style.css", import.meta.url), "utf8");

// The custom properties of the first :root block, by name (without the leading --).
export function readTokens(css = tokensCss) {
  const block = css.replace(/\/\*[\s\S]*?\*\//g, "").match(/:root\s*\{([^}]*)\}/);
  if (!block) throw new Error("no :root block in tokens.css");
  return Object.fromEntries([...block[1].matchAll(/--([\w-]+)\s*:\s*([^;]+);/g)].map(([, name, value]) => [name, value.trim()]));
}

// A computed-style stand-in that resolves the token file's custom properties.
export function tokenStyle(tokens = readTokens()) {
  return { getPropertyValue: name => tokens[name.replace(/^--/, "")] ?? "" };
}

// WCAG 2.x relative luminance and contrast ratio of #rrggbb colours.
function luminance(hex) {
  const [r, g, b] = [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16) / 255)
    .map(v => v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}
export function contrast(a, b) {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}
