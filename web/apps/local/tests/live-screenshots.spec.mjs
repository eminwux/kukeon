// Live docs screenshots (#1974): the images of docs/site/assets/screenshots that show a real kukeon host.
// Each test opens a page of the running web UI and writes one PNG. Nothing is mocked and no server is
// started: the page is the operator's own `kuke serve`, on a real kukeond.
//
//   cell-terminal-claude   the Claude agent's terminal            KUKE_LIVE_CLAUDE_CELL
//   cell-terminal-codex    the Codex agent's terminal             KUKE_LIVE_CODEX_CELL
//   cell-terminal-shell    the Debian Shell's terminal            KUKE_LIVE_SHELL_CELL
//   cell-terminal-kali     the Kali Shell's terminal              KUKE_LIVE_KALI_CELL
//   workbench              the Workbench tiles of those four cells
//   new-agent              New → Standalone agent, the Harness step
//   replay                 Replay of the Claude agent's recording
//   shared-attach          two browsers on the Debian Shell, with the attach toast
//
// A terminal shot shows the whole terminal: the cell's title row and all of #cell-terminal, its frame, its
// first row and its last row. Nothing caps the height. Every terminal shot uses the same viewport
// (1440×900 at 2×), so the four cells have the same cols and rows (128 by 47 in a kukeon dev role cell) and
// the same image size (2288×1704). A test fails, and writes no PNG, when:
//   - the clip doesn't hold the whole terminal element (a taller terminal needs a larger viewport);
//   - the session's size differs from the browser's: `kuke screenshot <cell> -o json` must report the cols
//     and rows the browser sent, and the rows the browser shows;
//   - the screen is still changing: two `kuke screenshot` reads three seconds apart must be the same;
//   - the first, the last non-blank or the last row of `kuke screenshot`'s text isn't the row the browser
//     shows at that place, inside the clip.
//
// A live shot is a picture of a real host, so this spec never writes inside the repository. The PNGs go to
// KUKE_LIVE_OUT (default /tmp/kukeon-live-shots), with their text and metadata chunks removed. Each one is
// checked against the privacy checklist before it is copied into docs/site/assets/screenshots: see the
// docs-screenshots skill (.claude/skills/docs-screenshots/SKILL.md, Live procedure), which also prepares
// the four cells.
//
// Not part of `npm test` or `npm run test:screenshots`: run it with `npm run test:live-screenshots`, or
// `make docs-screenshots-live`. It reads:
//   KUKE_LIVE_URL               the web UI of the daemon's host (default http://localhost:5129)
//   KUKE_LIVE_PASSWORD          the web UI's password; unset, it is read from the web-ui-admin secret with `kuke`
//   KUKE_LIVE_CLAUDE_CELL       the Claude agent's cell, as realm/space/stack/cell
//   KUKE_LIVE_CODEX_CELL        the Codex agent's cell, as realm/space/stack/cell
//   KUKE_LIVE_SHELL_CELL        the Debian Shell's cell, as realm/space/stack/cell
//   KUKE_LIVE_KALI_CELL         the Kali Shell's cell, as realm/space/stack/cell
//   KUKE_LIVE_WORKBENCH_SEARCH  text for the Workbench grid's search, when the four tiles don't sit together
//   KUKE_LIVE_HOLD              set, each terminal test waits, attached, for KUKE_LIVE_OUT/<shot>.go
//   KUKE_LIVE_OUT               the directory the PNGs are written to, outside the repository
// It runs `kuke` (KUKE_WEB_BINARY, default the repository's build) for the password and for the screens.
import { test, expect } from "@playwright/test";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { dirname, relative, resolve, isAbsolute } from "node:path";
import { fileURLToPath } from "node:url";

const repository = resolve(dirname(fileURLToPath(import.meta.url)), "../../../..");
const url = (process.env.KUKE_LIVE_URL ?? "http://localhost:5129").replace(/\/+$/, "");
const outDir = resolve(process.env.KUKE_LIVE_OUT ?? "/tmp/kukeon-live-shots");
const kuke = resolve(process.env.KUKE_WEB_BINARY ?? "../../../kuke");
const holding = !!process.env.KUKE_LIVE_HOLD;

// The frame of every terminal shot, and of the fake-data shots (screenshots.spec.mjs). Dark is the
// console's only theme (#1950). Change the viewport here only, so every terminal keeps one size.
const frame = { viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2, colorScheme: "dark", reducedMotion: "reduce", locale: "en-US" };
// The Workbench shot is narrower: its grid then has two columns, and the four tiles make one block.
const workbenchViewport = { width: 1000, height: 900 };
// Nothing of a failed run is kept: a trace, a failure screenshot or a video would hold pictures of the live
// session. What Playwright still writes for a failed test, a text snapshot of the page, goes to
// KUKE_LIVE_OUT/test-results and not to this checkout: the npm script passes that directory as --output.
test.use({ ...frame, trace: "off", screenshot: "off", video: "off" });
// One at a time, in order, each on its own: a failed shot doesn't skip the others. A held test waits for
// whoever prepares the screen, so it gets an hour.
test.describe.configure({ mode: "default", timeout: holding ? 60 * 60 * 1000 : 3 * 60 * 1000 });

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
  const out = execFileSync(kuke, ["get", "secret", "web-ui-admin", "--realm", "kuke-system", "-o", "json"], { encoding: "utf8" });
  const password = JSON.parse(out).spec?.basicAuth?.password;
  if (!password) throw new Error("web-ui-admin has no password; set KUKE_LIVE_PASSWORD, or run `sudo kuke init` once (see docs/web-ui-development.md).");
  return password;
}

// The realm, space, stack and cell in the named variable. A missing or malformed variable fails the test:
// an explicit capture must not pass without its picture.
function scopeOf(variable) {
  const value = process.env[variable];
  if (!value) throw new Error(`Set ${variable} to the cell, as realm/space/stack/cell (see .claude/skills/docs-screenshots/SKILL.md, Live procedure).`);
  const parts = value.split("/");
  if (parts.length !== 4 || parts.some(part => !part)) throw new Error(`${variable} must be realm/space/stack/cell, got "${value}".`);
  return parts;
}
const cellHash = scope => `#/workspace/${scope.map(encodeURIComponent).join("/")}`;

// The session's own view of a cell's terminal, through `kuke screenshot`: its size and its rows of text.
// kuke leaves the blank rows at the end out, so lines is filled up to rows.
function screenOf([realm, space, stack, cell]) {
  const out = execFileSync(kuke, ["screenshot", cell, "--realm", realm, "--space", space, "--stack", stack, "-o", "json"], { encoding: "utf8" });
  const { cols, rows, text } = JSON.parse(out);
  const lines = String(text ?? "").split("\n").slice(0, rows);
  while (lines.length < rows) lines.push("");
  return { cols, rows, lines };
}
// Row text as it compares between kuke and the browser: xterm.js pads with no-break spaces.
const flat = text => String(text ?? "").replace(/\s+/gu, " ").trim();
const lastNonBlank = lines => lines.reduce((found, line, index) => flat(line) ? index : found, -1);

// A fresh browser has no session, so the web UI asks for the login.
async function signIn(page) {
  await page.goto(url);
  const login = page.getByRole("form", { name: "Sign in" });
  await login.getByLabel("Password").fill(loginPassword());
  await login.getByRole("button", { name: "Sign in" }).click();
  await expect(login).toHaveCount(0);
}

// The size the page's terminal sends to the cell: the last resize message on its attach socket.
function watchResize(page) {
  const sent = { size: null };
  page.on("websocket", socket => {
    if (!new URL(socket.url()).pathname.endsWith("/attach")) return;
    socket.on("framesent", ({ payload }) => {
      if (typeof payload !== "string") return;
      try {
        const message = JSON.parse(payload);
        if (message.type === "resize") sent.size = { cols: message.cols, rows: message.rows };
      } catch { /* Not a control message. */ }
    });
  });
  return sent;
}

// openCell opens a cell's page and waits until its terminal is attached and has text.
async function openCell(page, scope) {
  await page.goto(`${url}${cellHash(scope)}`);
  await expect(page.locator(".cell-terminal-tools .terminal-connection-state")).toHaveText("Attached", { timeout: 20000 });
  await expect(page.locator("#cell-terminal .xterm-rows")).toHaveText(/\S/);
}

const terminalRows = page => page.locator("#cell-terminal .xterm-rows > div");

// sizeMatches waits until the session has the size of the browser's grid: the cols and rows the terminal
// sent, the rows it shows, and what `kuke screenshot` reports. While they differ it refocuses the terminal,
// which sends the size again and types nothing.
async function sizeMatches(page, scope, sent) {
  await expect(async () => {
    const shown = await terminalRows(page).count();
    expect(sent.size, "the terminal sent no size").not.toBeNull();
    expect(sent.size.rows, "the rows the terminal sent are the rows it shows").toBe(shown);
    const screen = screenOf(scope);
    if (screen.cols !== sent.size.cols || screen.rows !== sent.size.rows) {
      await page.locator("#cell-terminal").evaluate(terminal => {
        if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
        terminal.querySelector("textarea")?.focus();
      });
    }
    expect(`${screen.cols}x${screen.rows}`, `kuke screenshot's size for ${scope.join("/")} is the browser's: close every other client of the cell`).toBe(`${sent.size.cols}x${sent.size.rows}`);
  }).toPass({ timeout: 30000, intervals: [1000] });
  return sent.size;
}

// settled waits until two reads of the session's screen, three seconds apart, are the same.
async function settled(page, scope) {
  let last = screenOf(scope);
  for (let attempt = 0; attempt < 20; attempt++) {
    await page.waitForTimeout(3000);
    const next = screenOf(scope);
    if (JSON.stringify(next) === JSON.stringify(last)) return next;
    last = next;
  }
  throw new Error(`the screen of ${scope.join("/")} is still changing after a minute: shoot when the cell is idle`);
}

// The union of the locators' boxes, grown by pad and kept inside the viewport. Keep it the same as regionOf
// in screenshots.spec.mjs. It takes no height: a shot is never cut.
async function regionOf(page, locators, { pad = 16 } = {}) {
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
  const bottom = Math.min(viewport.height, Math.max(...boxes.map(box => box.y + box.height)) + pad);
  return { x: Math.round(x), y: Math.round(y), width: Math.round(right - x), height: Math.round(bottom - y) };
}

// holds fails unless the clip holds the whole box of the element: no side of it is cut.
async function holds(clip, locator, what) {
  const box = await locator.boundingBox();
  expect(box, `${what} is on screen`).not.toBeNull();
  expect(clip.y, `the clip's top is above ${what}`).toBeLessThanOrEqual(box.y);
  expect(clip.x, `the clip's left edge is left of ${what}`).toBeLessThanOrEqual(box.x);
  expect(clip.x + clip.width, `the clip's right edge is right of ${what}`).toBeGreaterThanOrEqual(box.x + box.width);
  expect(clip.y + clip.height, `the clip's bottom is below ${what}: it doesn't fit, use a larger viewport`).toBeGreaterThanOrEqual(box.y + box.height);
}

// wholeTerminal fails unless the clip shows the session's whole screen: the terminal element, and the
// first, the last non-blank and the last row of `kuke screenshot`'s text, each where the browser shows it.
async function wholeTerminal(page, scope, clip) {
  await holds(clip, page.locator("#cell-terminal"), "the terminal");
  let screen;
  await expect(async () => {
    screen = await settled(page, scope);
    const shown = await terminalRows(page).evaluateAll(rows => rows.map(row => {
      const box = row.getBoundingClientRect();
      return { text: row.textContent, top: box.top, bottom: box.bottom };
    }));
    expect(shown.length, "the rows the browser shows are the session's").toBe(screen.rows);
    for (const index of new Set([0, lastNonBlank(screen.lines), screen.rows - 1])) {
      if (index < 0) continue;
      // A Shell's browser terminal starts with the attach banner ("To detach, press ^] twice"), which is not
      // on the session's screen, so every row sits one lower until the Shell clears its screen.
      const hint = index === 0 ? " (a Shell shows the attach banner there until its screen is cleared: hold the test and run `clear` in the cell)" : "";
      expect(flat(shown[index].text), `row ${index + 1} of kuke screenshot is row ${index + 1} in the browser${hint}`).toBe(flat(screen.lines[index]));
      expect(shown[index].top, `row ${index + 1} is below the clip's top`).toBeGreaterThanOrEqual(clip.y);
      expect(shown[index].bottom, `row ${index + 1} is above the clip's bottom`).toBeLessThanOrEqual(clip.y + clip.height);
    }
  }).toPass({ timeout: 90000, intervals: [1000] });
  return screen;
}

// stripMetadata rewrites a PNG with its image chunks only, so no text, time or EXIF chunk leaves the host,
// and returns its size in pixels.
function stripMetadata(path) {
  const image = new Set(["IHDR", "PLTE", "tRNS", "IDAT", "IEND", "sRGB", "gAMA", "cHRM", "pHYs"]);
  const data = readFileSync(path);
  const parts = [data.subarray(0, 8)];
  for (let offset = 8; offset < data.length;) {
    const end = offset + 12 + data.readUInt32BE(offset);
    if (image.has(data.toString("latin1", offset + 4, offset + 8))) parts.push(data.subarray(offset, end));
    offset = end;
  }
  writeFileSync(path, Buffer.concat(parts));
  return { width: data.readUInt32BE(16), height: data.readUInt32BE(20) };
}

// noToast fails when a toast is on screen. A toast names what happens on the host ("another client
// attached · 2 attached", another cell's state). Close every other tab on the cell and run the capture again.
async function noToast(page) {
  await expect(page.getByRole("region", { name: "Notifications" }).locator(".toast"), "a toast is on screen").toHaveCount(0);
}

// shoot writes <name>.png, the clip of the page, once the fonts are loaded and nothing is loading.
async function shoot(page, name, clip, note = "") {
  // The pointer rests on the sidebar's empty space, so no hover tooltip is in the shot.
  await page.mouse.move(8, 760);
  await page.evaluate(() => document.fonts.ready);
  await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
  const path = resolve(outputDirectory(), `${name}.png`);
  await page.screenshot({ path, animations: "disabled", caret: "hide", clip });
  const { width, height } = stripMetadata(path);
  console.log(`[${name}] ${width}x${height} px${note ? `, ${note}` : ""}`);
}

// hold keeps a terminal test waiting, attached and at the capture size, until KUKE_LIVE_OUT/<name>.go
// exists: the time to type into the cell and read its screen with `kuke`, as the browser will show it.
// <name>.attached, with the terminal's size, says the wait has begun. Without KUKE_LIVE_HOLD it doesn't wait.
async function hold(page, name, size) {
  if (!holding) return;
  const directory = outputDirectory();
  const go = resolve(directory, `${name}.go`);
  const attached = resolve(directory, `${name}.attached`);
  writeFileSync(attached, `${size.cols}x${size.rows}\n`);
  while (!existsSync(go)) await page.waitForTimeout(1000);
  rmSync(go);
  rmSync(attached);
}

// terminalShot writes <name>.png: the title row and the whole terminal of the cell named in variable.
async function terminalShot(page, name, variable) {
  const scope = scopeOf(variable);
  outputDirectory();
  const sent = watchResize(page);
  await signIn(page);
  await openCell(page, scope);
  await hold(page, name, await sizeMatches(page, scope, sent));
  const size = await sizeMatches(page, scope, sent);
  await noToast(page);
  const clip = await regionOf(page, [page.locator(".cell-page-title-row"), page.locator("#cell-terminal")]);
  await holds(clip, page.locator(".cell-page-title-row"), "the title row");
  await wholeTerminal(page, scope, clip);
  await noToast(page);
  await shoot(page, name, clip, `${size.cols}x${size.rows} terminal`);
}

test("[cell-terminal-claude] Cell terminal of the Claude agent", async ({ page }) => {
  await terminalShot(page, "cell-terminal-claude", "KUKE_LIVE_CLAUDE_CELL");
});

test("[cell-terminal-codex] Cell terminal of the Codex agent", async ({ page }) => {
  await terminalShot(page, "cell-terminal-codex", "KUKE_LIVE_CODEX_CELL");
});

test("[cell-terminal-shell] Cell terminal of the Debian Shell", async ({ page }) => {
  await terminalShot(page, "cell-terminal-shell", "KUKE_LIVE_SHELL_CELL");
});

test("[cell-terminal-kali] Cell terminal of the Kali Shell", async ({ page }) => {
  await terminalShot(page, "cell-terminal-kali", "KUKE_LIVE_KALI_CELL");
});

test.describe("the Workbench", () => {
  test.use({ viewport: workbenchViewport });

  test("[workbench] Workbench tiles of the two agents and the two Shells", async ({ page }) => {
    const scopes = ["KUKE_LIVE_CLAUDE_CELL", "KUKE_LIVE_CODEX_CELL", "KUKE_LIVE_SHELL_CELL", "KUKE_LIVE_KALI_CELL"].map(scopeOf);
    const keys = scopes.map(scope => JSON.stringify(scope));
    outputDirectory();
    await signIn(page);
    await page.goto(`${url}#/`);
    const grid = page.getByRole("region", { name: "Cell terminals" });
    await expect(grid.locator(".cell-tile").first()).toBeVisible();
    // A real host has other cells. The grid's search can bring the four tiles next to each other.
    if (process.env.KUKE_LIVE_WORKBENCH_SEARCH) await grid.getByLabel("Search grid").fill(process.env.KUKE_LIVE_WORKBENCH_SEARCH);
    const tile = key => grid.locator(`.cell-tile[data-scope=${JSON.stringify(key)}]`);
    for (const key of keys) await expect(tile(key), `the tile of ${key} is in the grid`).toHaveCount(1);
    // Bring the four tiles to the middle of the window; the grid then reads the screens of the tiles in view.
    const center = () => page.evaluate(wanted => {
      const boxes = [...document.querySelectorAll(".cell-tile[data-scope]")].filter(tile => wanted.includes(tile.dataset.scope)).map(tile => tile.getBoundingClientRect());
      const top = Math.min(...boxes.map(box => box.top)), bottom = Math.max(...boxes.map(box => box.bottom));
      window.scrollBy(0, (top + bottom) / 2 - window.innerHeight / 2);
    }, keys);
    await center();
    // Each thumbnail ends with the last text row of the session's screen.
    for (const [index, key] of keys.entries()) {
      await expect(async () => {
        const screen = await settled(page, scopes[index]);
        const rows = (await tile(key).locator("pre.cell-tile-screen").innerText()).split("\n");
        expect(flat(rows[lastNonBlank(rows)]), `the thumbnail of ${key} shows the session's last row`).toBe(flat(screen.lines[lastNonBlank(screen.lines)]));
      }).toPass({ timeout: 60000, intervals: [1000] });
    }
    // The thumbnails made the tiles taller: center them again.
    await center();
    await noToast(page);
    // The pad is half the grid's gap, so the clip stops short of the next tile.
    const clip = await regionOf(page, keys.map(tile), { pad: 6 });
    for (const key of keys) await holds(clip, tile(key), `the tile of ${key}`);
    // Nothing but the four tiles is in the clip: no other cell's tile, no group heading, and no part of
    // the sidebar or the top bar.
    const others = await page.evaluate(({ clip, wanted }) => {
      const inClip = box => box.left < clip.x + clip.width && box.right > clip.x && box.top < clip.y + clip.height && box.bottom > clip.y;
      const found = [...document.querySelectorAll(".cell-tile[data-scope], .cell-grid-heading")]
        .filter(element => !wanted.includes(element.dataset.scope) && inClip(element.getBoundingClientRect())).map(element => element.textContent.slice(0, 60));
      for (const [x, y] of [[clip.x + 1, clip.y + 1], [clip.x + clip.width - 2, clip.y + 1], [clip.x + 1, clip.y + clip.height - 2], [clip.x + clip.width - 2, clip.y + clip.height - 2]])
        if (!document.elementFromPoint(x, y)?.closest(".workspace-content")) found.push(`not the page's content at ${x},${y}`);
      return found;
    }, { clip, wanted: keys });
    expect(others, "the clip holds something else than the four tiles: set KUKE_LIVE_WORKBENCH_SEARCH so the four sit together").toEqual([]);
    await shoot(page, "workbench", clip, `${workbenchViewport.width}x${workbenchViewport.height} viewport`);
  });
});

test("[new-agent] New agent: the Standalone agent's Harness step", async ({ page }) => {
  outputDirectory();
  await signIn(page);
  await page.goto(`${url}#/new/standalone`);
  const form = page.getByRole("region", { name: "Standalone agent" });
  await expect(form.locator(".agent-card")).toHaveText([/Claude.*Template ready/, /Codex.*Template ready/]);
  await noToast(page);
  const clip = await regionOf(page, [page.locator(".page-heading"), form]);
  await holds(clip, form, "the form");
  await shoot(page, "new-agent", clip);
});

test("[replay] Replay of the Claude agent's recorded session", async ({ page }) => {
  const scope = scopeOf("KUKE_LIVE_CLAUDE_CELL");
  outputDirectory();
  await signIn(page);
  await openCell(page, scope);
  const screen = await settled(page, scope);
  await page.locator(".cell-terminal-tools").getByRole("button", { name: "Replay" }).click();
  const panel = page.getByRole("group", { name: /^Replay of / });
  const position = panel.getByLabel("Position");
  await expect(position).toBeEnabled({ timeout: 60000 });
  // The picture shows the latest position of the recording whose screen is the session's present one. That
  // is the end, or a little before it: a harness can show a notice for a few seconds when a client leaves
  // (#1977), and the recording then ends on the notice. Left steps back five seconds.
  const present = async () => {
    const rows = await panel.locator(".xterm-rows > div").evaluateAll(rows => rows.map(row => row.textContent));
    return rows.length === screen.rows && rows.every((text, index) => flat(text) === flat(screen.lines[index]));
  };
  await position.focus();
  await page.keyboard.press("End");
  for (let steps = 0; ; steps++) {
    const found = await expect.poll(present, { timeout: 2000 }).toBe(true).then(() => true, () => false);
    if (found) break;
    if (steps === 24) throw new Error("no position in the last two minutes of the recording shows the session's present screen");
    await page.keyboard.press("ArrowLeft");
  }
  await position.blur();
  await noToast(page);
  const clip = await regionOf(page, [page.locator(".cell-page-title-row"), panel]);
  await holds(clip, panel, "the Replay panel");
  await holds(clip, panel.locator(".replay-screen"), "the Replay screen");
  await shoot(page, "replay", clip, `${screen.cols}x${screen.rows} recording`);
});

test("[shared-attach] Two browsers on the Debian Shell's terminal", async ({ page, browser }) => {
  const scope = scopeOf("KUKE_LIVE_SHELL_CELL");
  outputDirectory();
  const sent = watchResize(page);
  await signIn(page);
  await openCell(page, scope);
  await hold(page, "shared-attach", await sizeMatches(page, scope, sent));
  // A refresh while attached records this browser's own session; a later one sees the other client.
  const refresh = page.locator(".toolbar").getByRole("button", { name: "Refresh" });
  await refresh.click();
  await expect(refresh).not.toHaveAttribute("aria-busy", "true");
  await noToast(page);
  // The whole terminal is checked before the second client comes: its toast stays four seconds, less than
  // the check takes.
  const terminal = [page.locator(".cell-page-title-row"), page.locator("#cell-terminal")];
  await wholeTerminal(page, scope, await regionOf(page, terminal));
  // The second client is a second browser with the same frame, so the terminal keeps its size.
  const context = await browser.newContext(frame);
  try {
    const other = await context.newPage();
    const otherSent = watchResize(other);
    await signIn(other);
    await openCell(other, scope);
    const toast = page.getByRole("region", { name: "Notifications" }).locator(".toast");
    const attached = toast.filter({ hasText: "another client attached · 2 attached" });
    await expect(async () => {
      if (!await attached.isVisible()) await refresh.click();
      await expect(attached).toBeVisible({ timeout: 3000 });
    }).toPass({ timeout: 60000 });
    // The pointer on the toast stops its countdown until shoot moves it away.
    await attached.hover();
    // This shot alone shows a toast, and only that one.
    await expect(toast).toHaveCount(1);
    await sizeMatches(other, scope, otherSent);
    const size = await sizeMatches(page, scope, sent);
    const clip = await regionOf(page, [...terminal, attached]);
    await holds(clip, page.locator(".cell-page-title-row"), "the title row");
    await holds(clip, page.locator("#cell-terminal"), "the terminal");
    await holds(clip, attached, "the toast");
    await shoot(page, "shared-attach", clip, `${size.cols}x${size.rows} terminal`);
    await expect(attached, "the toast was on screen when the picture was taken").toBeVisible();
  } finally {
    await context.close();
  }
});
