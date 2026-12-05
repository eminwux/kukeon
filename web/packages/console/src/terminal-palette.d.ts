export type AnsiKey = "black" | "red" | "green" | "yellow" | "blue" | "magenta" | "cyan" | "white"
  | "brightBlack" | "brightRed" | "brightGreen" | "brightYellow" | "brightBlue" | "brightMagenta" | "brightCyan" | "brightWhite";
export type TerminalPalette = { [K in AnsiKey]: string } & {
  background: string; foreground: string; cursor: string; cursorAccent: string; selectionBackground: string;
};
type ComputedStyle = { getPropertyValue(name: string): string };
export const ansiKeys: readonly AnsiKey[];
export function ansiToken(key: AnsiKey): string;
export function terminalPalette(style: ComputedStyle): TerminalPalette;
export function terminalFont(style: ComputedStyle): string;
