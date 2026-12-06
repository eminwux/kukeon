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
// This spec writes 8 of the directory's 16 images: sign-in, get-started, majordomo, new, new-shell, configs,
// config-document and team, the screens a real host can't show without account details, other people's
// cells or a change to the host. The other 8 are the live shots (#1974): workbench, the four cell-terminal-*
// images, new-agent, replay and shared-attach. They show a real kukeon host, are taken by
// live-screenshots.spec.mjs against a running kukeond, and are never written here.
import { test, expect } from "@playwright/test";
import { mkdirSync } from "node:fs";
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

// shoot writes <name>.png once the fonts are loaded and nothing is still loading: the whole page when
// no clip locators are given, else the region they cover. A request no mock answered fails the shot
// before it is written, because its 503 can show as an error state in the picture.
async function shoot(page, name, locators, options) {
  // The pointer rests on the sidebar's empty space, so no hover tooltip is in a shot.
  await page.mouse.move(8, 760);
  await page.evaluate(() => document.fonts.ready);
  await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
  await expect(page.getByRole("status").filter({ hasText: /^Loading/ })).toHaveCount(0);
  const clip = locators ? await regionOf(page, locators, options) : undefined;
  if (world) expect(world.unhandled, "API requests no mock in fixtures/demo-world.mjs answers").toEqual([]);
  await page.screenshot({ path: resolve(outDir, `${name}.png`), animations: "disabled", caret: "hide", ...(clip ? { clip } : {}) });
}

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

test("[majordomo] Majordomo panel open beside a cell", async ({ page }) => {
  await open(page, cellPath("debian-1"));
  await expect(terminalState(page)).toHaveText("Attached");
  await page.locator(".toolbar").getByRole("button", { name: "Show majordomo panel" }).click();
  const panel = page.getByRole("complementary", { name: "Majordomo panel" });
  await expect(panel).toContainText("Majordomo is kukeon's own assistant: ask it for help, and it changes things only when you ask.");
  await expect(panel.getByRole("button", { name: "Enable majordomo" })).toBeEnabled();
  // The whole page content: the panel, and beside it the whole terminal of the cell.
  await shoot(page, "majordomo", [content(page), panel], { pad: 0 });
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
