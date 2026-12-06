// Docs screenshots (#1965): one test per image of docs/site/assets/screenshots. Each test serves the
// packaged console with `kuke serve` against a missing daemon socket, answers the API from the fake demo
// world (fixtures/demo-world.mjs), drives the page to one screen and writes <name>.png, overwriting the old
// file. Nothing reaches a daemon and no terminal session is real.
//
// Not part of `npm test`: run it with `npm run test:screenshots`, or `make docs-screenshots`, which takes
// SHOTS="<name> …" to rewrite only those images. Each title starts with its shot name in brackets, so
// `--grep "\[new\]"` matches new.png and not new-shell.png. The fonts are the host's (the console ships
// none), so a full run belongs in the fixed environment only: a kukeon dev role cell (#1965).
import { test, expect } from "@playwright/test";
import { mkdirSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { startServer, signIn, demoWorld, mockDemoAPI, attachTerminals, recording, now, scope } from "./fixtures/demo-world.mjs";

const outDir = resolve(dirname(fileURLToPath(import.meta.url)), "../../../../docs/site/assets/screenshots");
mkdirSync(outDir, { recursive: true });

// Dark is the console's only theme (#1950); the clock, the time zone and the locale are fixed so dates
// and relative times never move.
test.use({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2, colorScheme: "dark", reducedMotion: "reduce", timezoneId: "UTC", locale: "en-US" });

let server;
test.beforeEach(async ({ page }) => {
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
  const world = demoWorld(options);
  await mockDemoAPI(page, world);
  await attachTerminals(page, world);
  if (options.settings) await page.addInitScript(values => { for (const [key, value] of Object.entries(values)) localStorage.setItem(key, value); }, options.settings);
  await page.goto(`${server.url}${hash}`);
  return world;
}

// The union of the locators' boxes, grown by pad and kept inside the page; height caps it from its top.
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

// shoot writes <name>.png once the fonts are loaded and nothing is still loading: the whole page when
// no clip locators are given, else the region they cover.
async function shoot(page, name, locators, options) {
  // The pointer rests on the sidebar's empty space, so no hover tooltip is in a shot.
  await page.mouse.move(8, 760);
  await page.evaluate(() => document.fonts.ready);
  await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
  await expect(page.getByRole("status").filter({ hasText: /^Loading/ })).toHaveCount(0);
  const clip = locators ? await regionOf(page, locators, options) : undefined;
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

test("[workbench] Workbench: shell cells and agents side by side", async ({ page }) => {
  // The host is set up and the Get started card dismissed.
  await open(page, "#/", { settings: { "kukeon-get-started": "false" } });
  const grid = page.getByRole("region", { name: "Cell terminals" });
  await expect(grid.getByRole("region", { name: "Claude agent agent" })).toBeVisible();
  await expect(grid.getByRole("region", { name: "Codex agent agent" })).toBeVisible();
  await expect(grid.getByRole("region", { name: "Other cells" })).toBeVisible();
  await expect(grid.locator("pre.cell-tile-screen")).toHaveCount(4);
  await expect(grid.locator(".cell-tile").filter({ hasText: "debian-1" }).locator("pre")).toContainText("uname -sr");
  await shoot(page, "workbench");
});

test("[cell-terminal-shell] Cell terminal of the Debian (slim) Shell", async ({ page }) => {
  await open(page, cellPath("debian-1"));
  await expect(terminalState(page)).toHaveText("Attached");
  await expect(page.locator("#cell-terminal .xterm-rows")).toContainText("apt list --installed");
  await shoot(page, "cell-terminal-shell", [page.locator(".cell-page-title-row"), page.locator("#cell-terminal")], { height: 360 });
});

test("[cell-terminal-agent] Cell terminal of a Standalone agent cell", async ({ page }) => {
  await open(page, cellPath("default-agent-claude-7f3a2c-1a2b3c"));
  await expect(terminalState(page)).toHaveText("Attached");
  await expect(page.locator(".cell-page-title-row h1")).toHaveText("Claude agent #1");
  await expect(page.locator("#cell-terminal .xterm-rows")).toContainText("--dry-run");
  await shoot(page, "cell-terminal-agent", [page.locator(".cell-page-title-row"), page.locator("#cell-terminal")], { height: 360 });
});

test("[majordomo] Majordomo panel open beside a cell", async ({ page }) => {
  await open(page, cellPath("debian-1"));
  await expect(terminalState(page)).toHaveText("Attached");
  await page.locator(".toolbar").getByRole("button", { name: "Show majordomo panel" }).click();
  const panel = page.getByRole("complementary", { name: "Majordomo panel" });
  await expect(panel).toContainText("Majordomo is kukeon's own assistant: ask it for help, and it changes things only when you ask.");
  await expect(panel.getByRole("button", { name: "Enable majordomo" })).toBeEnabled();
  await shoot(page, "majordomo", [content(page), panel], { pad: 0, height: 560 });
});

test("[new] New: what to start", async ({ page }) => {
  await open(page, "#/new");
  const options = content(page).getByRole("link", { name: /^(Standalone agent|Team agent|Shell)/ });
  await expect(options).toHaveCount(3);
  await shoot(page, "new", [page.locator(".page-heading"), options.last()]);
});

test("[new-agent] New agent: the Standalone agent's Harness step", async ({ page }) => {
  await open(page, "#/new/standalone");
  const form = page.getByRole("region", { name: "Standalone agent" });
  await expect(form.locator(".agent-card")).toHaveText([/Claude.*Template ready/, /Codex.*Template ready/]);
  await shoot(page, "new-agent", [page.locator(".page-heading"), form]);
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

test("[replay] Replay of a recorded session", async ({ page }) => {
  const world = await open(page, cellPath("debian-1"));
  world.recording = recording();
  await expect(terminalState(page)).toHaveText("Attached");
  await page.locator(".cell-terminal-tools").getByRole("button", { name: "Replay" }).click();
  const panel = page.getByRole("group", { name: "Replay of shell" });
  await expect(panel.getByLabel("Position")).toBeEnabled();
  await panel.getByLabel("Position").focus();
  await page.keyboard.press("End");
  await expect(panel.locator(".xterm-rows")).toContainText("apt list --installed");
  await panel.getByLabel("Position").blur();
  await shoot(page, "replay", [page.locator(".cell-page-title-row"), panel], { height: 560 });
});

test("[shared-attach] Two clients on one terminal", async ({ page }) => {
  const world = await open(page, cellPath("debian-1"), { attachers: 1, session: "shared" });
  await expect(terminalState(page)).toHaveText("Attached");
  await expect(page.locator("#cell-terminal .xterm-rows")).toContainText("Mounted on");
  // A refresh while attached records this browser's session; on the next, another client has attached.
  const refresh = page.locator(".toolbar").getByRole("button", { name: "Refresh" });
  await refresh.click();
  await expect(refresh).not.toHaveAttribute("aria-busy", "true");
  world.setAttachers("debian-1", 2);
  await refresh.click();
  const toast = page.getByRole("region", { name: "Notifications" }).locator(".toast").filter({ hasText: "another client attached · 2 attached" });
  await expect(toast).toBeVisible();
  await shoot(page, "shared-attach", [content(page), toast], { pad: 0 });
});
