// The terminal's colours and font (#1566, #1950). They live in tokens.css with every other colour; a terminal
// reads them from the document's computed style when it starts, so this file holds no colour literal. The 16 ANSI
// values are the palette restored in #1401 and must stay unchanged (tests/terminal-palette.test.mjs).
export const ansiKeys = ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white",
  "brightBlack", "brightRed", "brightGreen", "brightYellow", "brightBlue", "brightMagenta", "brightCyan", "brightWhite"];

// brightBlack -> --color-ansi-bright-black
export const ansiToken = key => `--color-ansi-${key.replace(/[A-Z]/g, letter => `-${letter.toLowerCase()}`)}`;

// The xterm theme from a computed style (getComputedStyle(document.documentElement) in the browser).
export function terminalPalette(style) {
  const read = name => style.getPropertyValue(name).trim();
  return {
    background: read("--color-bg-well"),
    foreground: read("--color-terminal-fg"),
    cursor: read("--color-terminal-cursor"),
    cursorAccent: read("--color-bg-well"),
    selectionBackground: read("--color-terminal-selection"),
    ...Object.fromEntries(ansiKeys.map(key => [key, read(ansiToken(key))])),
  };
}

// The one monospace stack, --font-mono.
export function terminalFont(style) {
  return style.getPropertyValue("--font-mono").trim();
}
