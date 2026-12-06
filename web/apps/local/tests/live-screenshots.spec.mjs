// Live docs screenshots (#1974): cell-terminal-claude.png and cell-terminal-codex.png, the two images of
// docs/site/assets/screenshots that show real sessions. Each test opens a cell of the running web UI, a
// Claude or a Codex agent that has just finished the demo task, and writes one PNG. Nothing is mocked and no
// server is started: the page is the operator's own `kuke serve`, on a real kukeond.
//
// A live shot is a picture of a logged-in session, so this spec never writes inside the repository. The
// PNGs go to KUKE_LIVE_OUT (default /tmp/kukeon-live-shots). Each one is checked against the privacy
// checklist before it is copied into docs/site/assets/screenshots: see the docs-screenshots skill
// (.claude/skills/docs-screenshots/SKILL.md, Live procedure), which also sets up the two agents.
//
// Not part of `npm test` or `npm run test:screenshots`: run it with `npm run test:live-screenshots`, or
// `make docs-screenshots-live`. It reads:
//   KUKE_LIVE_URL          the web UI of the daemon's host (default http://localhost:5129)
//   KUKE_LIVE_PASSWORD     the web UI's password; unset, it is read from the web-ui-admin secret with `kuke`
//   KUKE_LIVE_CLAUDE_CELL  the Claude demo cell, as realm/space/stack/cell
//   KUKE_LIVE_CODEX_CELL   the Codex demo cell, as realm/space/stack/cell
//   KUKE_LIVE_OUT          the directory the PNGs are written to, outside the repository
import { test, expect } from "@playwright/test";
import { execFileSync } from "node:child_process";
import { mkdirSync } from "node:fs";
import { dirname, relative, resolve, isAbsolute } from "node:path";
import { fileURLToPath } from "node:url";

const repository = resolve(dirname(fileURLToPath(import.meta.url)), "../../../..");
const url = (process.env.KUKE_LIVE_URL ?? "http://localhost:5129").replace(/\/+$/, "");
const outDir = resolve(process.env.KUKE_LIVE_OUT ?? "/tmp/kukeon-live-shots");

// The same frame as the fake-data shots (screenshots.spec.mjs). Dark is the console's only theme (#1950).
// Nothing of a failed run is kept either: a trace, a failure screenshot or a video would hold pictures of
// the live session. What Playwright still writes for a failed test, a text snapshot of the page, goes to
// KUKE_LIVE_OUT/test-results and not to this checkout: the npm script passes that directory as --output.
test.use({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2, colorScheme: "dark", reducedMotion: "reduce", locale: "en-US", trace: "off", screenshot: "off", video: "off" });
// One at a time, in order, each on its own: a failed shot doesn't skip the other.
test.describe.configure({ mode: "default" });

// The output directory, refused when it is the repository or inside it.
function outputDirectory() {
  const inside = relative(repository, outDir);
  if (inside === "" || (!inside.startsWith("..") && !isAbsolute(inside)))
    throw new Error(`KUKE_LIVE_OUT (${outDir}) is inside the repository. A live shot is checked before it is copied in: write it elsewhere.`);
  mkdirSync(outDir, { recursive: true });
  return outDir;
}

// The web UI login (#1652), as in daemon.spec.mjs: KUKE_LIVE_PASSWORD, or read back from the web-ui-admin
// secret of the daemon `kuke` reaches by default.
function loginPassword() {
  if (process.env.KUKE_LIVE_PASSWORD) return process.env.KUKE_LIVE_PASSWORD;
  const binary = resolve(process.env.KUKE_WEB_BINARY ?? "../../../kuke");
  const out = execFileSync(binary, ["get", "secret", "web-ui-admin", "--realm", "kuke-system", "-o", "json"], { encoding: "utf8" });
  const password = JSON.parse(out).spec?.basicAuth?.password;
  if (!password) throw new Error("web-ui-admin has no password; set KUKE_LIVE_PASSWORD, or run `sudo kuke init` once (see docs/web-ui-development.md).");
  return password;
}

// The hash of a cell's page, from the realm/space/stack/cell in the named variable. A missing or malformed
// variable fails the test: an explicit capture must not pass without its picture.
function cellHash(variable) {
  const value = process.env[variable];
  if (!value) throw new Error(`Set ${variable} to the demo cell, as realm/space/stack/cell (see .claude/skills/docs-screenshots/SKILL.md, Live procedure).`);
  const parts = value.split("/");
  if (parts.length !== 4 || parts.some(part => !part)) throw new Error(`${variable} must be realm/space/stack/cell, got "${value}".`);
  return `#/workspace/${parts.map(encodeURIComponent).join("/")}`;
}

// The union of the locators' boxes, grown by pad and kept inside the page; height caps it from its top.
// Keep it the same as regionOf in screenshots.spec.mjs: the live shots are framed like [cell-terminal-shell].
async function regionOf(page, locators, { pad = 16, height } = {}) {
  const boxes = [];
  for (const locator of locators) {
    const box = await locator.boundingBox();
    if (!box) throw new Error(`clip region not on screen: ${locator}`);
    boxes.push(box);
  }
  const viewport = page.viewportSize();
  const x = Math.max(0, Math.min(...boxes.map(box => box.x)) - pad);
  const y = Math.max(0, Math.min(...boxes.map(box => box.y)) - pad);
  const right = Math.min(viewport.width, Math.max(...boxes.map(box => box.x + box.width)) + pad);
  let bottom = Math.min(viewport.height, Math.max(...boxes.map(box => box.y + box.height)) + pad);
  if (height) bottom = Math.min(bottom, y + height);
  return { x: Math.round(x), y: Math.round(y), width: Math.round(right - x), height: Math.round(bottom - y) };
}

// capture signs in, opens the cell named in variable and writes <name>.png: the cell's title row and its
// terminal, clipped exactly like [cell-terminal-shell].
async function capture(page, name, variable) {
  const hash = cellHash(variable);
  const directory = outputDirectory();
  await page.goto(url);
  // A fresh browser has no session, so the web UI asks for the login.
  const login = page.getByRole("form", { name: "Sign in" });
  await login.getByLabel("Password").fill(loginPassword());
  await login.getByRole("button", { name: "Sign in" }).click();
  await expect(login).toHaveCount(0);
  await page.goto(`${url}${hash}`);
  await expect(page.locator(".cell-terminal-tools .terminal-connection-state")).toHaveText("Attached", { timeout: 20000 });
  // Attached, and the session's screen has arrived: the agent waits at its prompt, so the terminal has text.
  await expect(page.locator("#cell-terminal .xterm-rows")).toHaveText(/\S/);
  // The pointer rests on the sidebar's empty space, so no hover tooltip is in the shot.
  await page.mouse.move(8, 760);
  await page.evaluate(() => document.fonts.ready);
  await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
  // A toast names what happens on the host ("another client attached · 2 attached", another cell's state):
  // none may be on screen. Close every other tab on the cell and run the capture again.
  await expect(page.getByRole("region", { name: "Notifications" }).locator(".toast"), "a toast is on screen").toHaveCount(0);
  const clip = await regionOf(page, [page.locator(".cell-page-title-row"), page.locator("#cell-terminal")], { height: 360 });
  await page.screenshot({ path: resolve(directory, `${name}.png`), animations: "disabled", caret: "hide", clip });
}

test("[cell-terminal-claude] Cell terminal of the Claude demo agent", async ({ page }) => {
  await capture(page, "cell-terminal-claude", "KUKE_LIVE_CLAUDE_CELL");
});

test("[cell-terminal-codex] Cell terminal of the Codex demo agent", async ({ page }) => {
  await capture(page, "cell-terminal-codex", "KUKE_LIVE_CODEX_CELL");
});
