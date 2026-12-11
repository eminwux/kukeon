// Docs screenshots (#1965): one test per fake-data image of docs/site/assets/screenshots. Each test serves
// the packaged console with `kuke serve` against a missing daemon socket, answers the API from the fake demo
// world (fixtures/demo-world.mjs), drives the page to one screen and writes <name>.png, overwriting the old
// file. Nothing reaches a daemon and no terminal session is real.
//
// Not part of `npm test`: run it with `npm run test:screenshots`, or `make docs-screenshots`, which takes
// SHOTS="<name> …" to rewrite only those images. Each title starts with its shot name in brackets, so
// `--grep "\[new\]"` matches new.png and not new-shell.png. The fonts are the host's (the console ships
// none), so a full run belongs in the fixed environment only: a kukeon dev role cell (#1965).
//
// This spec writes 11 of the directory's 18 images. Eight are clips of one part of a screen: sign-in,
// get-started, majordomo, new, new-shell, configs, config-document and team, the screens a real host can't
// show without account details, other people's cells or a change to the host. Three are the frame shots,
// which show the console's frame (the sidebar, the top bar, the side panel) around a screen: console,
// console-narrow and manage. A real host's sidebar lists every cell of the host, so a frame shot is fake
// data only, and its test fails when a cell outside the demo world is anywhere on the page. The other 7
// images are the live shots (#1974): the four cell-terminal-* images, new-agent, replay and shared-attach.
// They show a real kukeon host, are taken by live-screenshots.spec.mjs against a running kukeond, and are
// never written here.
import { test, expect } from "@playwright/test";
import { mkdirSync } from "node:fs";
import { hostname } from "node:os";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { startServer, signIn, demoWorld, mockDemoAPI, attachTerminals, now, scope } from "./fixtures/demo-world.mjs";

const outDir = resolve(dirname(fileURLToPath(import.meta.url)), "../../../../docs/site/assets/screenshots");
mkdirSync(outDir, { recursive: true });

// Dark is the console's only theme (#1950); the clock, the time zone and the locale are fixed so dates
// and relative times never move.
test.use({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2, colorScheme: "dark", reducedMotion: "reduce", timezoneId: "UTC", locale: "en-US" });

let server;
// The demo world open() answers the API from, so shoot can check that every request had a mock.
let world;
test.beforeEach(async ({ page }) => {
  world = undefined;
  server = await startServer();
  await page.clock.setFixedTime(now);
});
// As in browser.spec.mjs: close the context before stopping the server, so its shutdown is not held open.
test.afterEach(async ({ page }) => { await page.context().close(); await server?.stop(); });

const cellPath = name => `#/workspace/${scope.realm}/${scope.space}/${scope.stack}/${name}`;
const content = page => page.locator(".workspace-content");
const terminalState = page => page.locator(".cell-terminal-tools .terminal-connection-state");

// open signs in, answers the API from a demo world and opens hash.
async function open(page, hash, options = {}) {
  await signIn(page);
  world = demoWorld(options);
  await mockDemoAPI(page, world);
  await attachTerminals(page, world);
  if (options.settings) await page.addInitScript(values => { for (const [key, value] of Object.entries(values)) localStorage.setItem(key, value); }, options.settings);
  await page.goto(`${server.url}${hash}`);
  return world;
}

// The union of the locators' boxes, grown by pad and kept inside the page. It takes no height: a shot is
// never cut, so a terminal in a shot is whole (#1974).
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

// shoot writes <name>.png once the fonts are loaded and nothing is still loading: the whole window when
// no clip locators are given, else the region they cover, or options.clip as it is. A request no mock answered fails the shot
// before it is written, because its 503 can show as an error state in the picture.
async function shoot(page, name, locators, options) {
  // The pointer rests on the sidebar's empty space, so no hover tooltip is in a shot.
  await page.mouse.move(8, 760);
  await page.evaluate(() => document.fonts.ready);
  await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
  await expect(page.getByRole("status").filter({ hasText: /^Loading/ })).toHaveCount(0);
  const clip = options?.clip ?? (locators ? await regionOf(page, locators, options) : undefined);
  if (world) expect(world.unhandled, "API requests no mock in fixtures/demo-world.mjs answers").toEqual([]);
  await page.screenshot({ path: resolve(outDir, `${name}.png`), animations: "disabled", caret: "hide", ...(clip ? { clip } : {}) });
}

// The frame shots' settings: Get started is hidden, as on a host that has dismissed it, and the grid reads
// the usage again after two seconds, so the second read, which brings the CPU figures, comes soon.
const frameSettings = { "kukeon-get-started": "false", "kukeon-grid-screen-seconds": "2" };
// The console shot is wider than the other shots: with the side panel open the grid has three columns at
// 1600 px, and the six tiles of the console world fill two rows that fit 1000 px whole.
const consoleViewport = { width: 1600, height: 1000 };
// A phone's width, where the sidebar is behind the menu button and the grid has one column.
const narrowViewport = { width: 390, height: 844 };

// onlyDemoCells fails when the page names a cell that isn't in the demo world: a tile, a side panel tab or
// a link to a cell terminal, in the sidebar, the grid, the side panel or the top bar. With `all`, every
// cell of the world must be on the page too.
async function onlyDemoCells(page, world, { all = false } = {}) {
  const wanted = world.cells.map(cell => [scope.realm, scope.space, scope.stack, cell.metadata.name].join("/")).sort();
  const found = await page.evaluate(() => {
    const cells = new Set();
    for (const element of document.querySelectorAll("[data-scope]")) {
      try { cells.add(JSON.parse(element.dataset.scope).join("/")); } catch { cells.add(`unreadable scope: ${element.dataset.scope}`); }
    }
    for (const link of document.querySelectorAll('a[href*="#/workspace/"]')) {
      cells.add(link.getAttribute("href").split("#/workspace/")[1].split("?")[0].split("/").map(decodeURIComponent).join("/"));
    }
    return [...cells].sort();
  });
  expect(found.filter(cell => !wanted.includes(cell)), "cells on the page that are not in the demo world").toEqual([]);
  if (all) expect(found, "the cells on the page are the demo world's").toEqual(wanted);
}

// publishable fails when the page's visible text holds something no published picture may show: an email
// address, an IP address outside the documentation ranges (RFC 5737), a home directory other than a
// cell's own /home/user, this host's name, a token or key, the daemon's socket or the mocked version.
async function publishable(page) {
  const text = await page.evaluate(() => document.body.innerText);
  const leaks = [];
  const check = (what, pattern) => { const match = text.match(pattern); if (match) leaks.push(`${what}: ${match[0]}`); };
  check("an email address", /[\w.+-]+@[\w-]+\.[\w.-]+/u);
  for (const [address] of text.matchAll(/\b(?:\d{1,3}\.){3}\d{1,3}\b/gu)) {
    if (!/^(?:192\.0\.2|198\.51\.100|203\.0\.113)\./u.test(address)) leaks.push(`an IP address: ${address}`);
  }
  check("a home directory", /\/home\/(?!user\b)[\w.-]+/u);
  check("a token or a key", /\b(?:gh[pousr]_\w{8,}|github_pat_\w+|sk-[\w-]{8,}|AKIA[0-9A-Z]{12,})|-----BEGIN/u);
  check("the daemon's socket", /kukeond\.sock/u);
  check("the connection footer's version", /v0\.0\.0-demo/u);
  const host = hostname();
  if (host.length > 2 && text.includes(host)) leaks.push(`this host's name: ${host}`);
  expect(leaks, "text on the page that must not be in a published picture").toEqual([]);
}

// closedChrome fails when something that opens over the page is open: the connection footer's details (the
// socket and the versions), the user menu, or a toast.
async function closedChrome(page) {
  await expect(page.locator("#connection-details"), "the connection footer is collapsed").toBeHidden();
  await expect(page.locator("#user-menu-list"), "the user menu is closed").toBeHidden();
  await expect(page.getByRole("region", { name: "Notifications" }).locator(".toast"), "no toast is on screen").toHaveCount(0);
}

// usageRead waits for the second usage read: the strip then shows the host's CPUs, and each tile its own.
async function usageRead(page, world) {
  const strip = page.getByRole("region", { name: "Resource usage" });
  await expect(strip).toContainText("3.4 GiB / 32 GiB");
  await expect(strip).toContainText("1.2 / 8 CPU");
  await expect(page.locator(".cell-tile").filter({ hasText: "CPU" })).toHaveCount(world.cells.length);
}

test.describe("the whole console", () => {
  test.use({ viewport: consoleViewport });

  test("[console] The whole console: sidebar, top bar, Workbench grid and side panel", async ({ page }) => {
    const world = await open(page, "#/", { console: true, settings: frameSettings });
    const grid = page.getByRole("region", { name: "Cell terminals" });
    await expect(grid.locator(".cell-tile")).toHaveCount(world.cells.length);
    await expect(page.locator("#cell-sidebar")).toContainText(`${world.cells.length} cells`);
    // The side panel holds the Debian Shell: its terminal stays open beside the grid.
    await page.getByRole("button", { name: /^Show .*debian-1 in side panel$/ }).click();
    const panel = page.getByRole("complementary", { name: "Side panel" });
    await expect(panel).toContainText("debian-1");
    await expect(panel.locator(".xterm-rows")).toContainText("wc -l docs/guide.md");
    await usageRead(page, world);
    // Nothing is cut: the six tiles and the side panel's terminal are inside the window, and the page
    // doesn't scroll.
    const { width, height } = page.viewportSize();
    for (const part of [...await grid.locator(".cell-tile").all(), panel.locator(".xterm-rows")]) {
      const box = await part.boundingBox();
      expect(box && box.x >= 0 && box.y >= 0 && box.x + box.width <= width && box.y + box.height <= height, `inside the window: ${part}`).toBe(true);
    }
    expect(await page.evaluate(() => document.documentElement.scrollHeight), "the page doesn't scroll: use a taller viewport").toBeLessThanOrEqual(height);
    await onlyDemoCells(page, world, { all: true });
    await closedChrome(page);
    await publishable(page);
    await shoot(page, "console");
  });
});

test.describe("the console at a phone's width", () => {
  test.use({ viewport: narrowViewport });

  test("[console-narrow] The Workbench in a narrow window", async ({ page }) => {
    const world = await open(page, "#/", { console: true, settings: frameSettings });
    const grid = page.getByRole("region", { name: "Cell terminals" });
    await expect(grid.locator(".cell-tile")).toHaveCount(world.cells.length);
    await usageRead(page, world);
    // The sidebar is behind the menu button, and the side panel is closed.
    await expect(page.getByRole("complementary", { name: "Side panel" })).toBeHidden();
    await onlyDemoCells(page, world, { all: true });
    await closedChrome(page);
    await publishable(page);
    await shoot(page, "console-narrow");
  });
});

test("[manage] Manage: its sidebar and the Overview", async ({ page }) => {
  const world = await open(page, "#/resources", { console: true, settings: frameSettings });
  const nav = page.getByRole("navigation", { name: "Manage navigation" });
  await expect(nav.getByRole("link")).toHaveText(["Overview", "Realms", "Spaces", "Stacks", "Cells", "Blueprints", "Configs", "Volumes", "Secrets", "Identities", "Teams", "Majordomo", "Sources", "Images", "Daemon"]);
  await expect(content(page).getByRole("region", { name: "Cells needing attention" })).toContainText(`0 of ${world.cells.length} cells`);
  await onlyDemoCells(page, world);
  await closedChrome(page);
  await publishable(page);
  // From the window's top edge down to the lower of the Manage list's last link and the Overview's cards,
  // at the window's whole width: the top bar and the sidebar are in, the connection footer is not.
  const lowest = Math.max(...await Promise.all([nav.getByRole("link").last(), content(page).locator(".tile-row")].map(async part => { const box = await part.boundingBox(); return box.y + box.height; })));
  const clip = { x: 0, y: 0, width: page.viewportSize().width, height: Math.round(lowest) + 16 };
  const footer = await page.getByRole("region", { name: "Daemon connection" }).boundingBox();
  expect(footer.y, "the connection footer is below the clip").toBeGreaterThan(clip.height);
  await shoot(page, "manage", undefined, { clip });
});

test("[sign-in] Sign in, shown when the session check fails", async ({ page }) => {
  await page.route("**/api/session", route => route.fulfill({ status: 401, json: { error: { code: "unauthorized", message: "sign in" } } }));
  await page.goto(server.url);
  const card = page.locator(".login-card");
  await expect(card.getByRole("heading", { name: "Sign in" })).toBeVisible();
  await expect(card.getByLabel("User")).toHaveValue("root");
  await expect(card.getByLabel("Password")).toHaveValue("");
  await expect(card).toContainText("Print the password on the host with:");
  await shoot(page, "sign-in", [card], { pad: 32 });
});

test("[get-started] Workbench with the Get started card: Initialize done, the next step open", async ({ page }) => {
  await open(page, "#/", { onboarding: "login" });
  const card = content(page).getByRole("region", { name: "Get started" });
  await expect(card.getByRole("listitem").first()).toHaveAttribute("aria-label", "Initialize: Done");
  await expect(card).toContainText("1 of 3 required");
  await expect(card.getByRole("button", { name: "Log in" })).toHaveCount(2);
  await shoot(page, "get-started", [page.locator(".page-heading"), card]);
});

test("[majordomo] The Majordomo page: one row per harness Config, ready to enable", async ({ page }) => {
  await open(page, "#/majordomo");
  const configs = content(page).getByRole("table", { name: "Majordomo configs" });
  await expect(configs.getByRole("row", { name: "kuke-majordomo-claude", exact: true })).toContainText("Not enabled");
  await expect(configs.getByRole("button", { name: "Enable" })).toHaveCount(2);
  await shoot(page, "majordomo", [page.locator(".page-heading"), content(page).locator(".majordomo-page")]);
});

test("[new] New: what to start", async ({ page }) => {
  await open(page, "#/new");
  const options = content(page).getByRole("link", { name: /^(Standalone agent|Team agent|Shell)/ });
  await expect(options).toHaveCount(3);
  await shoot(page, "new", [page.locator(".page-heading"), options.last()]);
});

test("[new-shell] New Shell: the Image step", async ({ page }) => {
  await open(page, "#/new/shell");
  const image = content(page).getByRole("combobox", { name: "Image" });
  await expect(image).toHaveValue("docker.io/library/debian:stable-slim");
  await expect(image.locator("optgroup").first()).toHaveAttribute("label", "Common images");
  await shoot(page, "new-shell", [page.locator(".page-heading"), content(page).getByRole("button", { name: "Next" })]);
});

test("[configs] Configs with their Schedule and Next fire", async ({ page }) => {
  await open(page, "#/configs");
  const row = page.locator("tbody tr").filter({ has: page.getByRole("link", { name: "docs-writer-claude-link-check", exact: true }) });
  await expect(row).toContainText("0 6 * * *");
  await expect(row).toContainText("12/2/2026, 6:00:00 AM");
  await shoot(page, "configs", [page.locator(".page-heading"), page.locator("table")]);
});

test("[config-document] A Config's page with its document", async ({ page }) => {
  await open(page, `#/configs/${scope.realm}/${scope.space}/${scope.stack}/docs-writer-claude-link-check?document=1`);
  const document = content(page).locator(".document-view");
  await expect(document).toContainText("docs-writer-claude");
  await expect(document).toContainText("0 6 * * *");
  await expect(document).toContainText("nextScheduleTime");
  await shoot(page, "config-document", [page.locator(".page-heading"), document]);
});

test("[team] A team's Roles and Tasks", async ({ page }) => {
  await open(page, "#/teams/docs");
  const roles = page.getByRole("table", { name: "Team roles" });
  const tasks = page.getByRole("table", { name: "Team tasks" });
  await expect(roles.locator("tbody tr")).toHaveCount(2);
  await expect(tasks.locator("tbody tr").first()).toContainText("link-check");
  const panel = table => content(page).locator("section").filter({ has: table }).last();
  await shoot(page, "team", [panel(roles), panel(tasks)]);
});
