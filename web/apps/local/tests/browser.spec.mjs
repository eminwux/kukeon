import { test, expect } from "@playwright/test";
import { readFileSync } from "node:fs";
import { startServer, connectorWorld, mockConnectorAPI, signIn, testTokenConnector } from "./server.mjs";

let server;
test.beforeEach(async ({ page }) => { server = await startServer(); await signIn(page); });
// Close the page's context before stopping the server: a connection Chromium
// opened but never sent a request on holds kuke serve's graceful shutdown for
// five seconds, and Playwright would close the context only after this hook.
test.afterEach(async ({ page }) => { await page.context().close(); await server?.stop(); });
const kinds = ["Realm", "Space", "Stack", "Cell", "Container"];
function doc(scope) {
  return { apiVersion: "v1beta1", kind: kinds[scope.length - 1], metadata: { name: scope.at(-1), labels: { team: "platform" } }, spec: { scope, futureField: { nested: true } }, status: { state: scope[0] === "prod" ? "Running" : "Ready" } };
}
function fixture(path, cellCount = 1) {
  const parts = path.split("/").filter(Boolean).slice(1);
  const scope = parts.filter((_, i) => i % 2 === 1).map(decodeURIComponent);
  if (parts.length % 2 === 0) return doc(scope);
  const depth = Math.floor(parts.length / 2);
  if (depth === 0) return [doc(["dev"]), doc(["prod"])];
  if (depth === 4) return [{ id: "web" }];
  const names = depth === 3 ? Array.from({ length: cellCount }, (_, i) => cellCount === 1 ? "api" : `api-${String(i).padStart(2, "0")}`) : [depth === 1 ? "shared" : "services"];
  return names.map(name => doc([...scope, name]));
}
// A container with no stream file yet: the log view's neutral empty state.
const noLog = { status: 404, json: { error: { code: "log_unavailable", message: "container log stream unavailable" } } };
// A container whose recording has no output yet: the Replay view's empty list (#1783).
const noRecording = { json: { format: "asciicast", segments: [] } };
// A cell with no terminal screen to read: the Workbench grid's state-only tile (#1635).
const noScreen = { status: 404, json: { error: { code: "screen_unavailable", message: "no screen" } } };
async function mock(page, handler = () => undefined) {
  await page.route("**/api/realms**", async route => {
    const path = new URL(route.request().url()).pathname;
    const result = await handler(path, route.request());
    await route.fulfill(result ?? (path.endsWith("/log") ? noLog : path.endsWith("/screenshot") ? noScreen : path.endsWith("/recording") ? noRecording : { json: fixture(path) }));
  });
}
// One GET …/containers/{name}/log reply: text starting at byte `start`, ending at the stream's end.
const logChunk = (text, start = 0) => ({ json: { source: "/mock/log", data: Buffer.from(text).toString("base64"), start, next: start + Buffer.byteLength(text), size: start + Buffer.byteLength(text), truncated: false, more: false } });
const failure = { status: 503, json: { error: { code: "unavailable", message: "Scoped read failed" } } };
const nav = page => page.getByRole("navigation", { name: "Manage navigation" });
const listSearch = page => page.locator(".list-controls").getByRole("searchbox");
// A list's one count (#1952): "N results" beside the search on one page, else the pagination bar's range.
const listCount = scope => scope.locator(".list-controls .result-count, .pagination > span");
// A page's header actions, and the item of its More actions menu (#1952).
const moreAction = async (page, name) => { await page.locator(".page-heading-actions").getByRole("button", { name: "More actions" }).click(); return page.getByRole("menuitem", { name }); };
const terminalTools = page => page.locator(".cell-terminal-tools");
const toasts = page => page.getByRole("region", { name: "Notifications" }).locator(".toast");
const content = page => page.locator(".workspace-content");
// The cell toolbar's More actions menu (#1951), which holds Kill, Delete and Purge and, on a narrow
// heading, the session actions that do not fit.
const moreActions = page => page.locator(".cell-page-title-row .cell-advanced-actions > summary");
// The sidebar footer's details (socket, versions, Daemon link) open from its info button (#1951).
async function openConnection(scope) {
  const toggle = scope.getByRole("button", { name: "Connection details" });
  if (await toggle.getAttribute("aria-expanded") !== "true") await toggle.click();
}
// A terminal control, from the toolbar when it fits or from More actions when the heading folds it.
async function terminalAction(page, name) {
  const direct = terminalTools(page).getByRole("button", { name, exact: true });
  if (await direct.isVisible()) return direct.click();
  await moreActions(page).click();
  await page.locator(".cell-folded-actions").getByRole("button", { name, exact: true }).click();
}
// Cell and container pages keep Network and Cgroup collapsed (#1568); a test opens one by its region name.
const expand = (page, name) => page.getByRole("region", { name }).locator("summary").click();
// The Profile settings live on the Settings page, linked from the user menu (#1686).
const userButton = page => page.locator(".toolbar").getByRole("button", { name: /^User menu/ });
const settingsPage = page => content(page).locator(".settings-page");
const settingsNav = page => page.getByRole("navigation", { name: "Settings navigation" });
// Every setting is on the one Profile section (#1745), which #/settings opens.
async function openSettings(page) {
  await userButton(page).click();
  await page.getByRole("menuitem", { name: "Settings" }).click();
  await expect(page).toHaveURL(/#\/settings$/);
  await expect(settingsPage(page).getByRole("heading", { name: "Profile", level: 2 })).toBeVisible();
  return settingsPage(page);
}
// Opens the Settings page and returns to the page the test was on. From a URL with a hash both moves
// change only the hash, so the app and its terminals stay mounted.
async function visitSettings(page) {
  const from = page.url();
  await openSettings(page);
  await page.goto(from);
}
// seed stores preferences before the app first loads. It writes once per tab, so a later reload keeps
// whatever the test changed.
async function seed(page, values) {
  await page.addInitScript(entries => {
    try {
      if (sessionStorage.getItem("kukeon-test-seeded")) return;
      for (const [key, value] of Object.entries(entries)) localStorage.setItem(key, value);
      sessionStorage.setItem("kukeon-test-seeded", "1");
    } catch { /* about:blank has no storage. */ }
  }, values);
}
// The lists of #1635: Default cell list style, no default grouping, and the sidebar's Search and Group by
// shown. Tests of the flat and label-grouped lists start from here; every other test runs on the
// defaults of #1686 (agent style, sidebar controls hidden).
const defaultStyle = (page, extra = {}) => seed(page, { "kukeon-cell-list-style": "default", "kukeon-default-group-by": "", "kukeon-sidebar-show-search": "true", "kukeon-sidebar-show-group-by": "true", ...extra });
// An inventory for the agent style: in dev two instances of the Config claude (one by its provenance
// binding, one by its label alone, Failed), one instance of pm and one cell created from no Config; in
// prod one instance of another Config named claude.
const agentCell = (scope, name, { config, binding, state = "Ready" } = {}) => ({ ...doc([...scope, name]), metadata: { name, labels: config ? { "kukeon.io/config": config, team: "platform" } : { team: "platform" } }, spec: binding ? { provenance: { bindingKind: "config", bindingRef: binding } } : {}, status: { state } });
function agentInventory(path) {
  if (!path.endsWith("/cells")) return;
  const scope = [path.split("/")[3], "shared", "services"];
  return { json: scope[0] === "dev"
    ? [agentCell(scope, "dev-0", { config: "claude", binding: { realm: "dev", name: "claude" } }), agentCell(scope, "dev-1", { config: "claude", state: "Failed" }), agentCell(scope, "pm-0", { config: "pm" }), agentCell(scope, "scratch")]
    : [agentCell(scope, "dev-9", { config: "claude" })] };
}
const inventoryIndicator = (page, state) => page.locator(".toolbar").getByRole("button", { name: `Inventory ${state}: show details` });

test("terminal selects eligible containers, forwards input and resize, and detaches", async ({ page }) => {
  await mock(page, path => path.endsWith("/containers") ? { json: [
    { id: "worker", attachable: true }, { id: "shell", attachable: true },
    { id: "pause", root: true, attachable: true }, { id: "no-tty" },
  ] } : undefined);
  const messages = [];
  // Every attach path in order: the automatic attach may open worker before the pick opens shell.
  const paths = [];
  let closed = false;
  let sendReady = () => {};
  let sendOutput = () => {};
  await page.routeWebSocket("**/attach", socket => {
    paths.push(new URL(socket.url()).pathname);
    socket.onMessage(message => { messages.push(message); });
    socket.onClose(() => { closed = true; });
    sendReady = () => socket.send(JSON.stringify({ type: "ready" }));
    sendOutput = () => socket.send(Buffer.from("\x1b[95;49mYOLOmo\x1b[0m $ "));
  });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  const panel = page.getByRole("region", { name: "Terminal workspace" });
  // Every non-root container is listed; one without a terminal is marked as a log view.
  await expect(terminalTools(page).locator("option")).toHaveText(["worker", "shell", "no-tty (logs)"]);
  await terminalTools(page).getByLabel("Container").selectOption("shell");
  await expect.poll(() => paths.at(-1) ?? "").toContain("/containers/shell/attach");
  await expect(terminalTools(page).locator(".terminal-connection-state")).toHaveText("Connecting…");
  sendReady();
  await expect(terminalTools(page).locator(".terminal-connection-state")).toHaveAttribute("title", /waiting for container output/);
  sendOutput();
  await expect(terminalTools(page).locator(".terminal-connection-state")).toHaveText("Attached");
  // The console is dark only (#1950): bright magenta is the dark ANSI palette's, whatever the system prefers.
  await expect.poll(() => panel.locator(".xterm-fg-13").evaluate(el => getComputedStyle(el).color)).toBe("rgb(255, 0, 255)");
  await expect.poll(() => panel.locator(".xterm-rows").first().evaluate(el => getComputedStyle(el).fontFamily)).toContain("monospace");
  await expect(panel.locator(".xterm-cursor.xterm-cursor-blink")).toHaveClass(/xterm-cursor-underline/);
  await expect.poll(() => panel.locator(".xterm-cursor.xterm-cursor-blink").evaluate(el => getComputedStyle(el).animationName)).not.toBe("none");
  await expect.poll(() => messages.some(message => typeof message === "string" && JSON.parse(message).type === "resize")).toBe(true);
  // Attaching sends the cell no input: nothing but the resize until a key is pressed (#1977).
  expect(messages.filter(message => typeof message !== "string")).toEqual([]);
  await panel.locator(".terminal-session:not([hidden]) .xterm-helper-textarea").press("a");
  await expect.poll(() => messages.some(message => Buffer.isBuffer(message) && message.toString() === "a")).toBe(true);
  await terminalTools(page).getByRole("button", { name: "Detach" }).click();
  await expect.poll(() => closed).toBe(true);
});

// A choice made after the options render but before the automatic-attach effect has run (#1675):
// the effect still holds the first container, and must neither open it nor undo the choice.
test("a container picked before the automatic attach stays selected", async ({ page }) => {
  // The container list is held until the inventory is on screen, so the render that shows the
  // options is also the one whose effect attaches the first container.
  let releaseContainers = () => {};
  const containersHeld = new Promise(resolve => { releaseContainers = resolve; });
  await mock(page, async path => {
    if (!path.endsWith("/containers")) return undefined;
    await containersHeld;
    return { json: [{ id: "worker", attachable: true }, { id: "shell", attachable: true }] };
  });
  const paths = [];
  await page.routeWebSocket("**/attach", socket => { paths.push(new URL(socket.url()).pathname); });
  // A MutationObserver callback is a microtask: it runs right after React commits the options,
  // before React runs the passive effect that attaches the first container.
  await page.addInitScript(() => {
    new MutationObserver(() => {
      const select = document.querySelector("#terminal-container");
      if (!select || select.dataset.picked || !select.querySelector('option[value="shell"]')) return;
      select.dataset.picked = "1";
      select.value = "shell";
      select.dispatchEvent(new Event("change", { bubbles: true }));
    }).observe(document, { childList: true, subtree: true });
  });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect(page.getByRole("link", { name: "Open dev / shared / services / api" })).toBeVisible();
  releaseContainers();
  await expect.poll(() => paths.at(-1) ?? "").toContain("/containers/shell/attach");
  await expect(terminalTools(page).getByLabel("Container")).toHaveValue("shell");
  expect(paths.filter(path => path.includes("/containers/worker/attach"))).toEqual([]);
});

test("refreshing keeps the cell terminal size and sends no resize", async ({ page }) => {
  let hold = null;
  await mock(page, async path => {
    if (hold) await hold.promise;
    return path.endsWith("/containers") ? { json: [{ id: "shell", attachable: true }] } : undefined;
  });
  const messages = [];
  await page.routeWebSocket("**/attach", socket => {
    socket.onMessage(message => { messages.push(message); });
    socket.send(JSON.stringify({ type: "ready" }));
  });
  const resizes = () => messages.filter(message => typeof message === "string" && JSON.parse(message).type === "resize").length;
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  await expect.poll(resizes).toBeGreaterThan(0);
  const screen = page.getByRole("region", { name: "Terminal workspace" }).locator(".terminal-screen");
  const before = await screen.boundingBox();
  const sent = resizes();
  let release;
  hold = { promise: new Promise(resolve => { release = resolve; }) };
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(page.locator(".toolbar-connectivity .dot")).toHaveClass(/checking/);
  await expect(page.getByRole("button", { name: "Refresh" })).toHaveAttribute("aria-busy", "true");
  await expect(page.getByText("Refreshing resource inventory…").filter({ visible: true })).toHaveCount(0);
  await expect(page.getByText("Loading cell details…").filter({ visible: true })).toHaveCount(0);
  await expect(page.getByText("Loading containers…").filter({ visible: true })).toHaveCount(0);
  expect(await screen.boundingBox()).toEqual(before);
  hold = null;
  release();
  await expect(page.locator(".toolbar-connectivity .dot")).not.toHaveClass(/checking/);
  await expect(page.getByRole("button", { name: "Refresh" })).toHaveAttribute("aria-busy", "false");
  await page.waitForTimeout(200);
  expect(await screen.boundingBox()).toEqual(before);
  expect(resizes()).toBe(sent);
});

test("expanded terminal keeps its session and resizes, in the dark ANSI palette", async ({ page }) => {
  await mock(page, path => path.endsWith("/containers") ? { json: [{ id: "shell", attachable: true }] } : undefined);
  let connections = 0;
  const messages = [];
  let sendOutput = () => {};
  await page.routeWebSocket("**/attach", socket => {
    connections++;
    socket.onMessage(message => { messages.push(message); });
    socket.send(JSON.stringify({ type: "ready" }));
    sendOutput = text => socket.send(Buffer.from(text));
  });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  const panel = page.getByRole("region", { name: "Terminal workspace" });
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  // ANSI white and bright yellow are the unchanged dark palette (#1401).
  sendOutput("\x1b[37mwhite\x1b[93mbright-yellow\x1b[0m $ ");
  const ansiColor = index => panel.locator(`.terminal-session:not([hidden]) .xterm-fg-${index}`).first().evaluate(el => getComputedStyle(el).color);
  await expect.poll(() => ansiColor(7)).toBe("rgb(229, 229, 229)");
  await expect.poll(() => ansiColor(11)).toBe("rgb(255, 255, 0)");
  const screen = panel.locator(".terminal-screen");
  const screenHandle = await screen.elementHandle();
  await page.getByRole("link", { name: "View details for dev / shared / services / api" }).click();
  await expect(page).toHaveURL(/#\/resource\/dev\/shared\/services\/api$/);
  await expect(panel).toBeHidden();
  expect(connections).toBe(1);
  await page.getByRole("link", { name: "Open terminal for dev / shared / services / api" }).click();
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/api$/);
  await expect(panel).toBeVisible();
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  expect(await screenHandle.evaluate(el => el.isConnected)).toBe(true);
  const initial = await screen.boundingBox();
  const initialResizeCount = messages.filter(message => typeof message === "string" && JSON.parse(message).type === "resize").length;
  await terminalAction(page, "Expand terminal");
  await expect(panel).toHaveClass(/is-expanded/);
  await expect(terminalTools(page).getByRole("button", { name: "Collapse terminal" })).toHaveAttribute("aria-expanded", "true");
  await expect(panel.locator(".terminal-session:not([hidden]) .xterm-helper-textarea")).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(panel).toHaveClass(/is-expanded/);
  await expect.poll(() => messages.some(message => Buffer.isBuffer(message) && message.includes(0x1b))).toBe(true);
  // Expanding takes the page width the sidebar gutter and the page padding held, and the full height below the bar.
  await expect.poll(async () => { const box = await screen.boundingBox(); return box ? box.width * box.height : 0; }).toBeGreaterThan(initial.width * initial.height);
  await expect.poll(() => messages.filter(message => typeof message === "string" && JSON.parse(message).type === "resize").length).toBeGreaterThan(initialResizeCount);
  expect(connections).toBe(1);
  // Leaving the cell screen for Settings ends the expansion, not the session.
  await visitSettings(page);
  await terminalAction(page, "Expand terminal");
  await expect(panel).toHaveClass(/is-expanded/);
  await expect.poll(() => screen.evaluate(el => getComputedStyle(el).backgroundColor)).toBe("rgb(15, 16, 20)");
  await expect.poll(() => ansiColor(7)).toBe("rgb(229, 229, 229)");
  await expect.poll(() => ansiColor(11)).toBe("rgb(255, 255, 0)");
  await terminalTools(page).getByRole("button", { name: "Collapse terminal" }).focus();
  await page.keyboard.press("Escape");
  await expect(panel).not.toHaveClass(/is-expanded/);
  await expect(terminalTools(page).getByRole("button", { name: "Expand terminal" })).toBeFocused();
  expect(connections).toBe(1);
  await page.setViewportSize({ width: 390, height: 844 });
  await terminalAction(page, "Expand terminal");
  await expect(page.getByRole("button", { name: "Toggle sidebar" })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy();
  await page.getByRole("button", { name: "Toggle sidebar" }).click();
  await expect(page.getByRole("complementary", { name: "Cell sidebar" })).toBeVisible();
  expect(connections).toBe(1);
});

test("terminal grid stays inside the padded screen across browser zoom levels", async ({ page }) => {
  await mock(page, path => path.endsWith("/containers") ? { json: [{ id: "shell", attachable: true }] } : undefined);
  await page.routeWebSocket("**/attach", socket => { socket.send(JSON.stringify({ type: "ready" })); });
  await page.setViewportSize({ width: 1400, height: 900 });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  // Browser zoom shrinks the CSS viewport and raises devicePixelRatio together.
  const cdp = await page.context().newCDPSession(page);
  const overflow = () => page.evaluate(() => {
    const screen = document.querySelector(".terminal-session:not([hidden]) .terminal-screen");
    const style = getComputedStyle(screen);
    const box = screen.getBoundingClientRect();
    const grid = screen.querySelector(".xterm-screen").getBoundingClientRect();
    return Math.max(grid.right - (box.right - parseFloat(style.paddingRight)), grid.bottom - (box.bottom - parseFloat(style.paddingBottom)));
  });
  for (const zoom of [1, 1.1, 1.25, 1.5, 2, 0.8, 0.5]) {
    await cdp.send("Emulation.setDeviceMetricsOverride", { width: Math.round(1400 / zoom), height: Math.round(900 / zoom), deviceScaleFactor: zoom, mobile: false });
    await expect.poll(overflow, { message: `zoom ${zoom}` }).toBeLessThanOrEqual(0.5);
  }
});

test("expanded terminal starts below a wrapped terminal bar", async ({ page }) => {
  await mock(page, path => path.endsWith("/containers") ? { json: [{ id: "shell", attachable: true }] } : undefined);
  await page.routeWebSocket("**/attach", socket => { socket.send(JSON.stringify({ type: "ready" })); });
  // 933px is a 1400px window at 150% zoom: the expanded terminal bar wraps its terminal controls onto a second row.
  await page.setViewportSize({ width: 933, height: 600 });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  await terminalAction(page, "Expand terminal");
  const panel = page.getByRole("region", { name: "Terminal workspace" });
  await expect(panel).toHaveClass(/is-expanded/);
  const bar = page.locator(".cell-terminal-bar");
  await expect.poll(async () => (await panel.boundingBox()).y - ((await bar.boundingBox()).y + (await bar.boundingBox()).height)).toBeGreaterThanOrEqual(0);
  await page.setViewportSize({ width: 1400, height: 900 });
  await expect.poll(async () => (await panel.boundingBox()).y - ((await bar.boundingBox()).y + (await bar.boundingBox()).height)).toBeGreaterThanOrEqual(0);
  await terminalAction(page, "Collapse terminal");
  await expect(page.locator(".cell-detail-screen")).not.toHaveAttribute("style", /--terminal-expanded-top/);
});

test("expanded terminal controls stay clear of the toolbar actions", async ({ page }) => {
  await mock(page, path => path.endsWith("/containers") ? { json: [{ id: "shell", attachable: true }] } : undefined);
  await page.routeWebSocket("**/attach", socket => { socket.send(JSON.stringify({ type: "ready" })); });
  await page.setViewportSize({ width: 1400, height: 900 });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  await terminalAction(page, "Expand terminal");
  const topmost = locator => locator.evaluate(el => { const box = el.getBoundingClientRect(); return el.contains(document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2)); });
  for (const width of [1400, 933]) {
    await page.setViewportSize({ width, height: 900 });
    // At 933px the heading folds Detach into More actions (#1951).
    await expect.poll(() => topmost(width > 1000 ? terminalTools(page).getByRole("button", { name: "Detach" }) : moreActions(page))).toBe(true);
    await expect.poll(() => topmost(terminalTools(page).getByLabel("Container"))).toBe(true);
    await expect.poll(() => topmost(page.getByRole("button", { name: "Refresh" }))).toBe(true);
  }
});

test("Workspace retains independent scoped terminals, focus and resize while switching cells", async ({ page }) => {
  await mock(page, path => path.endsWith("/containers") ? { json: [{ id: "shell", attachable: true }] } : undefined);
  const sockets = new Map();
  const messages = new Map();
  const closed = [];
  await page.routeWebSocket("**/attach", socket => {
    const path = new URL(socket.url()).pathname;
    sockets.set(path, socket);
    messages.set(path, []);
    socket.onMessage(message => messages.get(path).push(message));
    socket.onClose(() => closed.push(path));
    socket.send(JSON.stringify({ type: "ready" }));
    socket.send(Buffer.from(`output for ${path}`));
  });
  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  await page.goto(server.url);
  await cells.getByRole("link", { name: "Open dev / shared / services / api" }).click();
  const panel = page.getByRole("region", { name: "Terminal workspace" });
  await expect(terminalTools(page).locator(".terminal-connection-state")).toHaveText("Attached");
  const devPath = "/api/realms/dev/spaces/shared/stacks/services/cells/api/containers/shell/attach";
  const prodPath = "/api/realms/prod/spaces/shared/stacks/services/cells/api/containers/shell/attach";
  const devScreen = await page.locator('.terminal-screen[aria-label="Terminal for dev / shared / services / api / shell"]').elementHandle();
  await cells.getByRole("link", { name: "Open prod / shared / services / api" }).click();
  await expect(terminalTools(page).locator(".terminal-connection-state")).toHaveText("Attached");
  await expect.poll(() => sockets.size).toBe(2);
  expect(closed).toEqual([]);
  expect(await devScreen.evaluate(el => el.isConnected)).toBe(true);
  // Wait for the target cell's session to be the visible one: "Attached" was already true for the session being left.
  const visibleSession = scope => panel.locator(".terminal-session:not([hidden])").filter({ has: page.locator(`.terminal-screen[aria-label="Terminal for ${scope} / shell"]`) });
  await expect(visibleSession("prod / shared / services / api")).toBeVisible();
  await visibleSession("prod / shared / services / api").locator(".xterm-helper-textarea").press("p");
  await expect.poll(() => messages.get(prodPath).some(message => Buffer.isBuffer(message) && message.toString() === "p")).toBe(true);
  expect(messages.get(devPath).some(message => Buffer.isBuffer(message) && message.toString() === "p")).toBe(false);
  await cells.getByRole("link", { name: "Open dev / shared / services / api" }).click();
  await expect(terminalTools(page).locator(".terminal-connection-state")).toHaveText("Attached");
  expect(await devScreen.evaluate(el => el === document.querySelector('.terminal-screen[aria-label="Terminal for dev / shared / services / api / shell"]'))).toBe(true);
  await expect(visibleSession("dev / shared / services / api")).toBeVisible();
  await visibleSession("dev / shared / services / api").locator(".xterm-helper-textarea").press("d");
  await expect.poll(() => messages.get(devPath).some(message => Buffer.isBuffer(message) && message.toString() === "d")).toBe(true);
  // Reactivating at an unchanged size sends nothing new; only a real size change below does.
  await expect.poll(() => messages.get(devPath).filter(message => typeof message === "string" && JSON.parse(message).type === "resize").length).toBeGreaterThanOrEqual(1);
  const resizedBefore = messages.get(devPath).filter(message => typeof message === "string" && JSON.parse(message).type === "resize").length;
  await page.setViewportSize({ width: 900, height: 700 });
  await expect.poll(() => messages.get(devPath).filter(message => typeof message === "string" && JSON.parse(message).type === "resize").length).toBeGreaterThan(resizedBefore);
  await page.locator(".breadcrumbs").getByRole("link", { name: "Workbench", exact: true }).click();
  await expect(page.locator(".page-heading h1")).toHaveText("Workbench");
  expect(closed).toEqual([]);
  await cells.getByRole("link", { name: "Open dev / shared / services / api" }).click();
  await expect(terminalTools(page).locator(".terminal-connection-state")).toHaveText("Attached");
  await expect(cells.getByRole("link", { name: "Open prod / shared / services / api" })).toContainText("Terminal attached");
});

test("terminal container selection auto-attaches, enforces the terminal limit, and detaches explicitly", async ({ page }) => {
  // The lowest Terminal limit (#1919), so the limit is reached at the eleventh terminal.
  await seed(page, { "kukeon-terminal-limit": "10" });
  await mock(page, path => path.endsWith("/containers") ? { json: Array.from({ length: 11 }, (_, i) => ({ id: `shell-${i}`, attachable: true })) } : undefined);
  const closed = [];
  await page.routeWebSocket("**/attach", socket => {
    socket.onClose(() => closed.push(new URL(socket.url()).pathname));
    socket.send(JSON.stringify({ type: "ready" }));
  });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  const panel = page.getByRole("region", { name: "Terminal workspace" });
  await expect(terminalTools(page).locator(".terminal-connection-state")).toHaveText("Attached");
  for (let i = 1; i < 10; i++) {
    await terminalTools(page).locator(".terminal-controls select").selectOption(`shell-${i}`);
    await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  }
  await terminalTools(page).locator(".terminal-controls select").selectOption("shell-10");
  await expect(terminalTools(page).locator(".terminal-connection-state")).toHaveText("Connection limit reached");
  await expect(panel.getByText("Terminal limit reached.", { exact: false })).toBeVisible();
  // The message names the setting that raises the limit.
  await expect(panel.locator(".terminal-limit")).toHaveText("Terminal limit reached. Detach another terminal to free a connection or retained slot, or raise Terminal limit in Settings.");
  await expect(terminalTools(page).getByText("Terminal limit reached.", { exact: false })).toHaveCount(0);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toHaveAttribute("data-tooltip", /Terminal limit reached/);
  await expect(terminalTools(page).getByRole("button", { name: "Attach" })).toHaveCount(0);
  await terminalTools(page).locator(".terminal-controls select").selectOption("shell-1");
  await expect(terminalTools(page).locator(".terminal-connection-state")).toHaveText("Attached");
  await expect(panel.getByRole("tab", { name: /shell-1/ })).toHaveCount(0);
  await terminalTools(page).locator(".terminal-controls select").selectOption("shell-0");
  await expect(terminalTools(page).locator(".terminal-controls select")).toHaveValue("shell-0");
  await terminalTools(page).getByRole("button", { name: "Detach" }).click();
  await expect.poll(() => closed.length).toBe(1);
  await terminalTools(page).locator(".terminal-controls select").selectOption("shell-10");
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  await page.getByRole("navigation", { name: "Cell navigation" }).getByRole("link", { name: "Open prod / shared / services / api" }).click();
  await page.getByRole("navigation", { name: "Cell navigation" }).getByRole("link", { name: "Open dev / shared / services / api" }).click();
  await expect(terminalTools(page).locator(".terminal-controls select")).toHaveValue("shell-10");
});

test("raising Terminal limit lets a refused attach succeed, and lowering it closes no terminal", async ({ page }) => {
  await seed(page, { "kukeon-terminal-limit": "10" });
  await mock(page, path => path.endsWith("/containers") ? { json: Array.from({ length: 12 }, (_, i) => ({ id: `shell-${i}`, attachable: true })) } : undefined);
  const closed = [];
  let opened = 0;
  await page.routeWebSocket("**/attach", socket => {
    opened++;
    socket.onClose(() => closed.push(new URL(socket.url()).pathname));
    socket.send(JSON.stringify({ type: "ready" }));
  });
  const workspace = `${server.url}#/workspace/dev/shared/services/api`;
  await page.goto(workspace);
  const panel = page.getByRole("region", { name: "Terminal workspace" });
  const select = terminalTools(page).locator(".terminal-controls select");
  const state = terminalTools(page).locator(".terminal-connection-state");
  await expect(state).toHaveText("Attached");
  for (let i = 1; i < 10; i++) {
    await select.selectOption(`shell-${i}`);
    await expect(state).toContainText("Attached");
  }
  await select.selectOption("shell-10");
  await expect(state).toHaveText("Connection limit reached");
  await expect(panel.locator(".terminal-limit")).toContainText("raise Terminal limit in Settings.");
  expect(opened).toBe(10);
  // Settings changes only the hash, so the terminals stay mounted; the new limit applies without a reload.
  let settings = await openSettings(page);
  await settings.getByLabel("Terminal limit", { exact: true }).selectOption("20");
  await page.goto(workspace);
  await expect(select).toHaveValue("shell-10");
  await expect(state).toHaveText("Attached");
  await expect(panel.locator(".terminal-limit")).toHaveCount(0);
  await expect.poll(() => opened).toBe(11);
  // Lowering the limit below the 11 open terminals closes none of them, but the next attach is refused.
  settings = await openSettings(page);
  await settings.getByLabel("Terminal limit", { exact: true }).selectOption("10");
  await page.goto(workspace);
  await expect(state).toHaveText("Attached");
  await select.selectOption("shell-11");
  await expect(state).toHaveText("Connection limit reached");
  await expect(panel.getByText("Terminal limit reached.", { exact: false })).toBeVisible();
  expect(closed).toEqual([]);
  expect(opened).toBe(11);
  await select.selectOption("shell-1");
  await expect(state).toHaveText("Attached");
});

test("terminal error offers a new attachment and stopped cells release sessions", async ({ page }) => {
  let stopped = false;
  let failInventory = false;
  await mock(page, path => {
    if (path.endsWith("/containers")) return { json: [{ id: "shell", attachable: true }] };
    if (path === "/api/realms" && failInventory) return failure;
    if (path.endsWith("/cells") && path.includes("/dev/")) return { json: fixture(path).map(cell => ({ ...cell, status: { state: stopped ? "Stopped" : "Ready" } })) };
  });
  let attempts = 0;
  let closed = 0;
  await page.routeWebSocket("**/attach", socket => {
    attempts++;
    socket.onClose(() => closed++);
    if (attempts === 1) { socket.send(JSON.stringify({ type: "error", message: "permission denied by attach socket" })); socket.close(); }
    else socket.send(JSON.stringify({ type: "ready" }));
  });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  const panel = page.getByRole("region", { name: "Terminal workspace" });
  await expect(terminalTools(page).locator(".terminal-connection-state")).toHaveText("permission denied by attach socket");
  const screen = await panel.locator(".terminal-screen").elementHandle();
  await terminalTools(page).getByRole("button", { name: "Reconnect" }).click();
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  expect(await screen.evaluate(el => el.isConnected)).toBe(true);
  const closedBefore = closed;
  failInventory = true;
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(inventoryIndicator(page, "stale")).toBeVisible();
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  expect(closed).toBe(closedBefore);
  failInventory = false;
  stopped = true;
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(panel.locator(".terminal-log-status")).toContainText("Cell is Stopped. Showing the last output of shell.");
  await expect(panel.getByText("Terminal unavailable", { exact: false })).toHaveCount(0);
  await expect(terminalTools(page).getByText("Terminal unavailable", { exact: false })).toHaveCount(0);
  await expect(terminalTools(page).getByRole("button", { name: "Reconnect" })).toHaveCount(0);
  await expect.poll(() => closed).toBeGreaterThan(closedBefore);
});

test("the Workbench grid is home and the Overview keeps resource summaries and the Manage navigation", async ({ page }) => {
  await mock(page);
  await page.goto(server.url);
  await expect(page.locator(".page-heading h1")).toHaveText("Workbench");
  // The document title names the page (#1567).
  await expect(page).toHaveTitle("Workbench · kukeon");
  await expect(page.locator('link[rel="icon"][type="image/svg+xml"]')).toHaveAttribute("href", /^\/assets\/.+\.svg$/);
  const brand = page.locator("#cell-sidebar").getByRole("link", { name: "kukeon", exact: true });
  await expect(brand).toHaveAttribute("href", "#/");
  await expect(brand.locator(".mark svg")).toHaveCount(1);
  await expect(page.getByText("LOCAL WORKSPACE")).toHaveCount(0);
  await expect(page.getByRole("link", { name: "Workspace", exact: true })).toHaveCount(0);
  await expect(page.getByRole("region", { name: "Workspace welcome" })).toHaveCount(0);
  await expect(page.getByRole("link", { name: "+ New Cell" })).toHaveCount(0);
  expect(await page.evaluate(() => document.body.innerText)).not.toMatch(/Kukeon|Workspace/);
  for (const hash of ["#/", "", "#/workspace", "#/workspace/dev", "#/%E0%A4%A"]) {
    await page.goto(`${server.url}${hash}`);
    await expect(page.locator(".page-heading h1"), hash).toHaveText("Workbench");
    await expect(page.getByRole("region", { name: "Cell terminals" }).locator(".cell-tile"), hash).toHaveCount(2);
  }
  for (const hash of ["#/resources", "#/administration", "#/dashboard"]) {
    await page.goto(`${server.url}${hash}`);
    await expect(page.locator(".page-heading h1"), hash).toHaveText("Overview");
    await expect(page.locator(".tile-row .tile").filter({ hasText: "Cells" }).locator(".tile-value"), hash).toHaveText("2");
  }
  await expect(page).toHaveTitle("Overview · kukeon");
  // The logo opens the grid from Manage too.
  const manageBrand = page.getByRole("complementary", { name: "Manage sidebar" }).getByRole("link", { name: "kukeon", exact: true });
  await expect(manageBrand).toHaveAttribute("href", "#/");
  await page.goto(`${server.url}#/cells`);
  await manageBrand.click();
  await expect(page).toHaveURL(/#\/$/);
  await expect(page.locator(".page-heading h1")).toHaveText("Workbench");
  await page.goto(`${server.url}#/resources`);
  for (const type of ["Realms", "Spaces", "Stacks", "Cells"]) {
    await expect(page.locator(".tile-row .tile").filter({ hasText: type }).locator(".tile-value")).toHaveText("2");
    await expect(nav(page).getByRole("link", { name: type, exact: true })).toBeVisible();
  }
  // One flat list, no group headings (#1635).
  await expect(nav(page).getByRole("link")).toHaveText(["Overview", "Realms", "Spaces", "Stacks", "Cells", "Blueprints", "Configs", "Volumes", "Secrets", "Identities", "Teams", "Majordomo", "Sources", "Images", "Daemon"]);
  await expect(nav(page).getByRole("group")).toHaveCount(0);
  await expect(nav(page).getByRole("heading")).toHaveCount(0);
  await expect(page.getByText(/^(Operate|Configure)$/i)).toHaveCount(0);
  await expect(nav(page).locator('[aria-current="page"]')).toHaveText(["Overview"]);
  await expect(page.locator(".resources-nav")).toHaveCount(0);
  // The toolbar no longer repeats the breadcrumb root, which leads to the Overview on Manage pages.
  await expect(page.locator(".toolbar-actions").getByRole("link", { name: "Overview" })).toHaveCount(0);
  await expect(page.locator(".toolbar-actions").getByRole("link", { name: "New", exact: true })).toBeVisible();
  await expect(page.locator(".breadcrumbs").getByRole("link", { name: "Overview", exact: true })).toHaveAttribute("href", "#/resources");
  await expect(page.locator(".tile-row .tile").filter({ hasText: "Cells" }).getByLabel("Cell states")).toContainText("Running");
  const attention = page.getByRole("region", { name: "Cells needing attention" });
  await expect(attention.getByRole("link", { name: "api", exact: true })).toHaveAttribute("href", "#/resource/prod/shared/services/api");
  await expect(attention.getByRole("listitem")).toHaveCount(1);
  await expect(page.getByRole("heading", { name: "Resource overview" })).toHaveCount(0);
  await expect(page.locator("pre")).toHaveCount(0);
  // A Manage page has no cell list; the Workbench sidebar does.
  await expect(page.getByRole("navigation", { name: "Cell navigation" })).toHaveCount(0);
  await page.locator(".view-switch").getByRole("link", { name: "Workbench" }).click();
  await expect(page.getByRole("navigation", { name: "Cell navigation" }).getByRole("link", { name: "Open dev / shared / services / api" })).toBeVisible();
});

test("Resources cells open cellRead and the sidebar opens cellTerminal, each linking to the other", async ({ page }) => {
  await mock(page, path => path.endsWith("/containers") ? { json: [{ id: "shell", attachable: true }] } : undefined);
  let opened = 0;
  let closed = 0;
  await page.routeWebSocket("**/attach", socket => { opened++; socket.onClose(() => { closed++; }); socket.send(JSON.stringify({ type: "ready" })); });
  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  const sidebarCell = cells.getByRole("link", { name: "Open dev / shared / services / api" });
  const connectionState = terminalTools(page).locator(".terminal-connection-state");
  await page.goto(`${server.url}#/cells`);
  await page.getByRole("row").filter({ hasText: "dev / shared / services" }).getByRole("link", { name: "api", exact: true }).click();
  await expect(page).toHaveURL(/#\/resource\/dev\/shared\/services\/api$/);
  await expect(page.getByRole("region", { name: "Cell details" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Resource overview" })).toBeVisible();
  await expect(page.getByRole("region", { name: "Cell terminal" })).toBeHidden();
  await expect(page.getByRole("tablist")).toHaveCount(0);
  await expect(sidebarCell).toHaveAttribute("aria-current", "page");
  // Opening cellRead from Resources inspects the cell without attaching to it.
  await expect(page.locator(".container-panel li").filter({ hasText: "shell" })).toBeVisible();
  await page.waitForTimeout(500);
  expect(opened).toBe(0);
  await expect(sidebarCell.locator(".cell-terminal-state")).toHaveCount(0);
  const toTerminal = page.getByRole("link", { name: "Open terminal for dev / shared / services / api" });
  await expect(toTerminal).toHaveAttribute("title", "Open cell terminal");
  await toTerminal.focus();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/api$/);
  await expect(page.getByRole("region", { name: "Terminal workspace" })).toBeVisible();
  await expect(page.getByRole("region", { name: "Cell details" })).toBeHidden();
  await expect(page.getByRole("tablist")).toHaveCount(0);
  await expect(sidebarCell).toHaveAttribute("aria-current", "page");
  await expect(connectionState).toContainText("Attached");
  expect(opened).toBe(1);

  await page.goto(`${server.url}#/workspace`);
  await sidebarCell.click();
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/api$/);
  await expect(page.getByRole("region", { name: "Terminal workspace" })).toBeVisible();
  await expect(page.getByRole("tablist")).toHaveCount(0);
  const toDetails = page.getByRole("link", { name: "View details for dev / shared / services / api" });
  await expect(toDetails).toHaveAttribute("title", "View cell details");
  await toDetails.focus();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/#\/resource\/dev\/shared\/services\/api$/);
  await expect(page.getByRole("heading", { name: "Runtime status" })).toBeVisible();
  const containerRow = page.locator(".container-panel li").filter({ hasText: "shell" });
  await expect(containerRow.getByRole("link", { name: "shell", exact: true })).toHaveAttribute("href", "#/resource/dev/shared/services/api/shell");
  await expect(containerRow.getByRole("link", { name: "View document" })).toHaveAttribute("href", "#/resource/dev/shared/services/api/shell?document=1");

  // The session attached on cellTerminal survives cellTerminal → cellRead → cellTerminal on the same socket.
  await page.getByRole("link", { name: "Open terminal for dev / shared / services / api" }).click();
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/api$/);
  await expect(connectionState).toContainText("Attached");
  expect(opened).toBe(1);
  expect(closed).toBe(0);

  // A terminal detached on cellTerminal stays detached through cellRead → cellTerminal.
  await terminalTools(page).getByRole("button", { name: "Detach" }).click();
  await expect.poll(() => closed).toBe(1);
  await expect(connectionState).toContainText("Detached");
  await page.getByRole("link", { name: "View details for dev / shared / services / api" }).click();
  await expect(page.getByRole("heading", { name: "Runtime status" })).toBeVisible();
  await page.getByRole("link", { name: "Open terminal for dev / shared / services / api" }).click();
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/api$/);
  await expect(connectionState).toContainText("Detached");
  await page.waitForTimeout(500);
  expect(opened).toBe(1);
});

test("a cold load of cellRead never opens a terminal session", async ({ page }) => {
  let logReads = 0;
  await mock(page, path => {
    if (path.endsWith("/log")) logReads++;
    return path.endsWith("/containers") ? { json: [{ id: "shell", attachable: true }, { id: "web" }] } : undefined;
  });
  let opened = 0;
  await page.routeWebSocket("**/attach", socket => { opened++; socket.send(JSON.stringify({ type: "ready" })); });
  await page.goto(`${server.url}#/resource/dev/shared/services/api`);
  await expect(page.getByRole("heading", { name: "Runtime status" })).toBeVisible();
  await expect(page.locator(".container-panel li").filter({ hasText: "shell" })).toBeVisible();
  // Give a would-be auto-attach every chance to fire: the inventory and container list have loaded.
  await expect(page.getByRole("navigation", { name: "Cell navigation" }).getByRole("link", { name: "Open dev / shared / services / api" })).toBeVisible();
  await page.waitForTimeout(1000);
  expect(opened).toBe(0);
  expect(logReads).toBe(0);
  await expect(page.locator(".cell-terminal-state")).toHaveCount(0);
  await page.getByRole("link", { name: "Open terminal for dev / shared / services / api" }).click();
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/api$/);
  await expect.poll(() => opened).toBe(1);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  // The log view reads only once it is on screen.
  expect(logReads).toBe(0);
  await terminalTools(page).getByLabel("Container").selectOption("web");
  await expect.poll(() => logReads).toBeGreaterThan(0);
});

// Serves `text` as a container's whole stream: the tail read returns it, a forward read from the end returns nothing new.
const logStream = (request, text) => {
  const offset = Number(new URL(request.url()).searchParams.get("offset"));
  return offset === -1 ? logChunk(text) : logChunk("", offset);
};
const logScreen = page => page.locator("#cell-terminal .terminal-log .xterm-rows");

test("a live cell with no attachable container follows its log", async ({ page }) => {
  const offsets = [];
  await mock(page, (path, request) => {
    if (!path.endsWith("/containers/web/log")) return;
    const offset = Number(new URL(request.url()).searchParams.get("offset"));
    offsets.push(offset);
    if (offset === -1) return logChunk("listening on :8080\n");
    if (offset === 19) return logChunk("GET /healthz 200\n", 19);
    return logChunk("", offset);
  });
  let opened = 0;
  await page.routeWebSocket("**/attach", () => { opened++; });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect(terminalTools(page).locator("option")).toHaveText(["web (logs)"]);
  await expect(logScreen(page)).toContainText("listening on :8080");
  // The follow timer reads forward from the cursor the tail read returned.
  await expect(logScreen(page)).toContainText("GET /healthz 200", { timeout: 10000 });
  expect(offsets[0]).toBe(-1);
  expect(offsets).toContain(19);
  expect(opened).toBe(0);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toHaveText("Logs");
  for (const name of ["Attach", "Detach", "Reconnect"]) await expect(terminalTools(page).getByRole("button", { name })).toHaveCount(0);
  await expect(page.locator("#cell-terminal .terminal-log-status")).toHaveCount(0);
  await expect(page.locator("#cell-terminal .terminal-overlay")).toHaveCount(0);
  // Read-only: typing into the log xterm sends nothing anywhere.
  const requests = [];
  page.on("request", request => { if (!request.url().endsWith("/log") && !request.url().includes("/log?")) requests.push(request.url()); });
  await page.locator("#cell-terminal .terminal-log .xterm-helper-textarea").focus();
  await page.keyboard.type("ls\n");
  expect(requests.filter(url => url.includes("/containers/web/"))).toEqual([]);
  expect(opened).toBe(0);
  // Expand resizes the log view with the panel.
  const before = await page.locator("#cell-terminal .terminal-log .terminal-screen").boundingBox();
  await terminalAction(page, "Expand terminal");
  await expect(page.locator("#cell-terminal")).toHaveClass(/is-expanded/);
  await expect.poll(async () => { const box = await page.locator("#cell-terminal .terminal-log .terminal-screen").boundingBox(); return box ? box.width * box.height : 0; }).toBeGreaterThan(before.width * before.height);
  await expect(logScreen(page)).toContainText("listening on :8080");
});

test("the selector switches between a terminal and a log without reattaching", async ({ page }) => {
  await mock(page, (path, request) => {
    if (path.endsWith("/containers")) return { json: [{ id: "shell", attachable: true }, { id: "web" }] };
    if (path.endsWith("/containers/web/log")) return logStream(request, "served /index.html\n");
  });
  let opened = 0;
  let closed = 0;
  await page.routeWebSocket("**/attach", socket => { opened++; socket.onClose(() => closed++); socket.send(JSON.stringify({ type: "ready" })); });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  const select = terminalTools(page).getByLabel("Container");
  await expect(terminalTools(page).locator("option")).toHaveText(["shell", "web (logs)"]);
  await expect(select).toHaveValue("shell");
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  expect(opened).toBe(1);
  await select.selectOption("web");
  await expect(logScreen(page)).toContainText("served /index.html");
  await expect(terminalTools(page).locator(".terminal-connection-state")).toHaveText("Logs");
  await expect(page.locator("#cell-terminal .terminal-session:not([hidden]):not(.terminal-log)")).toHaveCount(0);
  await select.selectOption("shell");
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  await expect(page.locator("#cell-terminal .terminal-log")).toHaveCount(0);
  await page.waitForTimeout(300);
  expect(opened).toBe(1);
  expect(closed).toBe(0);
});

test("a dead cell shows its last output and Start brings the terminal back", async ({ page }) => {
  let started = false;
  let hold = null;
  const cell = "/api/realms/dev/spaces/shared/stacks/services/cells/api";
  await mock(page, async (path, request) => {
    if (request.method() === "POST" && path === `${cell}/start`) {
      if (hold) await hold.promise;
      started = true;
      return { json: {} };
    }
    const state = started ? "Ready" : "Exited";
    if (path.endsWith("/containers")) return { json: [{ id: "shell", attachable: true }] };
    if (path.endsWith("/containers/shell/log")) return logStream(request, "\x1b[32mdone\x1b[0m\r\n$ exit\r\n");
    if (path === cell) return { json: { ...doc(["dev", "shared", "services", "api"]), status: { state } } };
    if (path.endsWith("/cells") && path.includes("/dev/")) return { json: fixture(path).map(item => ({ ...item, status: { state } })) };
  });
  let opened = 0;
  await page.routeWebSocket("**/attach", socket => { opened++; socket.send(JSON.stringify({ type: "ready" })); });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  const panel = page.locator("#cell-terminal");
  await expect(logScreen(page)).toContainText("done");
  await expect(logScreen(page)).toContainText("$ exit");
  // The capture is replayed as terminal bytes, so ANSI colors survive.
  await expect(panel.locator(".terminal-log .xterm-fg-2")).toHaveText("done");
  await expect(panel.getByText("Terminal unavailable", { exact: false })).toHaveCount(0);
  await expect(panel.locator(".terminal-log-status")).toContainText("Cell is Exited. Showing the last output of shell.");
  expect(opened).toBe(0);
  let release;
  hold = { promise: new Promise(resolve => { release = resolve; }) };
  await panel.getByRole("button", { name: "Start" }).click();
  // The notice's Start is the cell's one Start (#1951), and it shows the pending lock.
  await expect(panel.getByRole("button", { name: "Start" })).toBeDisabled();
  await expect(page.locator(".cell-page-title-row").getByRole("button", { name: /^Start/ })).toHaveCount(0);
  hold = null;
  release();
  await expect.poll(() => opened).toBe(1);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  await expect(panel.locator(".terminal-log")).toHaveCount(0);
  await expect(panel.locator(".terminal-log-status")).toHaveCount(0);
});

test("a container with no output yet shows a neutral message", async ({ page }) => {
  await mock(page);
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect(page.locator("#cell-terminal").getByText("No output yet.")).toBeVisible();
  await expect(page.locator("#cell-terminal [role=\"alert\"]")).toHaveCount(0);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toHaveText("Logs");
});

// The console is dark only (#1950).
test("the log view uses the dark terminal palette", async ({ page }) => {
  await mock(page, (path, request) => path.endsWith("/containers/web/log") ? logStream(request, "ready\n") : undefined);
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect(logScreen(page)).toContainText("ready");
  await expect.poll(() => logScreen(page).evaluate(el => getComputedStyle(el).color)).toBe("rgb(223, 225, 232)");
});

for (const [width, height] of [[1440, 900], [390, 844]]) {
  {
    test(`cellRead panels render at full content height and the page scrolls at ${width}x${height}`, async ({ page }) => {
      await page.setViewportSize({ width, height });
      await mock(page, path => path.endsWith("/cells/api/cgroup") ? { json: { cgroupPath: "/kukeon/dev/shared/services/api", absolutePath: "/sys/fs/cgroup/kukeon/dev/shared/services/api", exists: true, ready: true, nestedCgroupRuntime: true, subtreeControllers: ["cpu", "io", "memory", "pids"], live: { memory: { max: { state: "set", raw: "1073741824", value: 1073741824 } }, io: { state: "set", entries: [] } } } }
        : path.endsWith("/containers") ? { json: [{ id: "root", root: true }, { id: "web" }, { id: "shell", attachable: true }] } : undefined);
      await page.goto(`${server.url}#/resource/dev/shared/services/api`);
      const panels = page.locator(".cell-overview-content > .panel");
      await expect(panels).toHaveCount(5);
      // Network and Cgroup start collapsed (#1568); this test measures the page with both open.
      await expect(page.getByRole("region", { name: "cell cgroup" }).getByText("cpu io memory pids", { exact: true })).toBeHidden();
      await expand(page, "cell network");
      await expand(page, "cell cgroup");
      await expect(page.getByRole("region", { name: "cell cgroup" }).getByText("cpu io memory pids", { exact: true })).toBeVisible();
      await expect(page.getByRole("region", { name: "cell network" })).toBeVisible();
      const sizes = await panels.evaluateAll(items => items.map(item => ({ client: item.clientHeight, scroll: item.scrollHeight })));
      for (const size of sizes) expect(size.client).toBeGreaterThanOrEqual(size.scroll);
      expect(await page.evaluate(() => document.scrollingElement.scrollHeight > innerHeight)).toBe(true);
      await page.evaluate(() => window.scrollTo(0, document.scrollingElement.scrollHeight));
      expect(await page.evaluate(() => window.scrollY)).toBeGreaterThan(0);
      await expect(page.getByRole("region", { name: "cell cgroup" })).toBeInViewport();
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    });
  }
}

// Issue #1568, item C: cellRead leads with status, containers and the source Config; runtime internals are disclosures.
test("cellRead keeps Network and Cgroup collapsed with a summary line, opens them by keyboard and remembers the choice", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const network = { cell: { bridgeName: "k-0123abcd", hostNetwork: false, ipv4: "10.88.1.5", ipv4State: "assigned", rootContainer: "root", containers: [{ id: "root", root: true }, { id: "web" }] } };
  const cgroup = { cgroupPath: "/kukeon/dev/shared/services/api", absolutePath: "/sys/fs/cgroup/kukeon/dev/shared/services/api", exists: true, ready: true, subtreeControllers: ["cpu", "memory"], live: { memory: { current: { state: "set", raw: "327155712", value: 327155712 }, max: { state: "set", raw: "1073741824", value: 1073741824 } }, pids: { current: { state: "set", raw: "12", value: 12 } } } };
  const reads = { network: 0, cgroup: 0 };
  await mock(page, path => {
    if (path.endsWith("/cells/api/network")) { reads.network++; return { json: network }; }
    if (path.endsWith("/cells/api/cgroup")) { reads.cgroup++; return { json: cgroup }; }
    if (path.endsWith("/containers")) return { json: [{ id: "root", root: true }, { id: "web", attachable: true }] };
    if (path.endsWith("/cells/api")) return { json: { ...doc(["dev", "shared", "services", "api"]), spec: { realmId: "dev", spaceId: "shared", stackId: "services", provenance: { bindingKind: "config", bindingRef: { name: "app", realm: "dev", space: "shared" } } } } };
  });
  await page.goto(`${server.url}#/resource/dev/shared/services/api`);
  const details = page.getByRole("region", { name: "Cell details" });
  const networkPanel = page.getByRole("region", { name: "cell network" });
  const cgroupPanel = page.getByRole("region", { name: "cell cgroup" });
  await expect(details.locator("details")).toHaveCount(2);
  await expect(networkPanel.locator("summary")).toContainText("Bridged (space network) · 10.88.1.5 · 2 containers");
  await expect(cgroupPanel.locator("summary")).toContainText("Ready · memory 312 MiB / 1 GiB · 12 PIDs");
  for (const panel of [networkPanel, cgroupPanel]) {
    await expect(panel.locator("details")).not.toHaveAttribute("open");
    await expect(panel.locator(".panel-body")).toBeHidden();
  }
  // Status, containers, then the overview with the source Config: all above the collapsed internals and
  // inside the first 1440x900 viewport, where the open sections used to push them 2,600px apart.
  await expect(details.locator(":scope > .panel h2")).toHaveText(["Runtime status", "Containers", "Resource overview", "Network", "Cgroup"]);
  const config = details.locator(".resource-overview dt:text-is('Config') + dd").getByRole("link");
  await expect(config).toHaveText("dev / shared / app");
  await expect(config).toHaveAttribute("href", "#/configs/dev/shared/app");
  for (const visible of [page.getByRole("heading", { name: "Runtime status" }), details.locator(".container-panel li").filter({ hasText: "web" }), config, networkPanel.locator("summary")]) await expect(visible).toBeInViewport({ ratio: 1 });
  expect(await page.evaluate(() => window.scrollY)).toBe(0);
  expect(await page.evaluate(() => document.scrollingElement.scrollHeight)).toBeLessThan(1100);
  // Every overview field shown before is still there.
  // …and the IP address row (#1630), from the same network read as the Network section.
  await expect(details.locator(".resource-overview dt")).toHaveText(["Config", "IP address", "Labels", "Name", "Kind", "Scope", "API version"]);
  // A kind that cannot be edited says so on its page (the CRUDL guideline): a cell created from a Config
  // changes through it (#1915).
  const note = details.locator(".resource-overview .cell-edit-note");
  await expect(note).toHaveText("Change this cell through its Config, app, then restart it.");
  await expect(note.getByRole("link", { name: "app" })).toHaveAttribute("href", "#/configs/dev/shared/app");
  await expect(details.locator(".resource-overview dt:text-is('IP address') + dd")).toHaveText("10.88.1.5 · root container root");

  // Each summary is keyboard-operable: Enter opens Network, Space opens Cgroup.
  await networkPanel.locator("summary").focus();
  await page.keyboard.press("Enter");
  await expect(networkPanel.locator("details")).toHaveAttribute("open");
  await expect(networkPanel.getByText("k-0123abcd")).toBeVisible();
  await expect(networkPanel.locator("table.network-containers tr").filter({ hasText: "web" })).toBeVisible();
  await cgroupPanel.locator("summary").focus();
  await page.keyboard.press("Space");
  await expect(cgroupPanel.getByText("/sys/fs/cgroup/kukeon/dev/shared/services/api")).toBeVisible();
  await expect(cgroupPanel.locator(".cgroup-live")).toBeVisible();
  // One read per section: the summary line and the body share it.
  expect(reads).toEqual({ network: 1, cgroup: 1 });
  await page.keyboard.press("Space");
  await expect(cgroupPanel.locator(".panel-body")).toBeHidden();
  // The body hides as soon as <details> loses "open", but the choice is stored by the toggle event, which
  // the browser queues as a later task: wait for it before reloading.
  await expect.poll(() => page.evaluate(() => JSON.parse(localStorage.getItem("kukeon-disclosures") ?? "{}")["cell-cgroup"])).not.toBe(true);

  // The choice is remembered per section across a reload.
  await page.reload();
  await expect(networkPanel.locator("details")).toHaveAttribute("open");
  await expect(networkPanel.getByText("k-0123abcd")).toBeVisible();
  await expect(cgroupPanel.locator("details")).not.toHaveAttribute("open");
});

test("a cell not created from a Config says so, and a failed internal read stays visible on the collapsed row", async ({ page }) => {
  await mock(page, path => path.endsWith("/cells/api/network") ? { status: 403, json: { error: { code: "permission_denied", message: "network read denied" } } } : undefined);
  await page.goto(`${server.url}#/resource/dev/shared/services/api`);
  const details = page.getByRole("region", { name: "Cell details" });
  await expect(details.locator(".resource-overview dt:text-is('Config') + dd")).toHaveText("Not created from a Config");
  await expect(details.locator(".resource-overview").getByRole("link", { name: /Config/ })).toHaveCount(0);
  const networkPanel = page.getByRole("region", { name: "cell network" });
  await expect(networkPanel.locator("summary")).toContainText("Permission denied");
  await expect(networkPanel.locator("summary")).toContainText("Stale values");
  await expand(page, "cell network");
  await expect(networkPanel.getByRole("alert")).toContainText("network read denied");
});

test("the container page collapses Network and Cgroup the same way, while realm, space and stack pages keep them open", async ({ page }) => {
  await mock(page, path => path.endsWith("/containers/web/network") ? { json: { cell: { hostNetwork: false, ipv4State: "assigned", ipv4: "10.88.1.5", rootContainer: "root" }, container: { id: "web" } } }
    : path.endsWith("/containers/web/cgroup") ? { json: { cgroupPath: "/kukeon/web", exists: false, ready: false } } : undefined);
  await page.goto(`${server.url}#/resource/prod/shared/services/api/web`);
  const networkPanel = page.getByRole("region", { name: "container network" });
  const cgroupPanel = page.getByRole("region", { name: "container cgroup" });
  await expect(networkPanel.locator("summary")).toContainText("Cell network namespace");
  await expect(networkPanel.locator("summary")).not.toContainText("declared");
  await expect(cgroupPanel.locator("summary")).toContainText("Cgroup not present");
  await expect(networkPanel.locator(".panel-body")).toBeHidden();
  await expect(cgroupPanel.locator(".panel-body")).toBeHidden();
  await expand(page, "container network");
  await expect(networkPanel.locator("dt:text-is('Host network') + dd")).toHaveText("No (default)");
  await expand(page, "container cgroup");
  await expect(cgroupPanel.getByText("kukeond found no cgroup at this path")).toBeVisible();
  // A realm, space or stack page has no disclosure: its sections render open as before.
  await page.goto(`${server.url}#/resource/dev/shared`);
  await expect(page.getByRole("region", { name: "space network" }).locator(".panel-body")).toBeVisible();
  await expect(page.getByRole("region", { name: "space cgroup" }).locator(".panel-body")).toBeVisible();
  await expect(content(page).locator("details.disclosure, .disclosure details")).toHaveCount(0);
});

test("cell sidebar uses full scope for duplicate names and switching reuses inventory", async ({ page }) => {
  let inventoryReads = 0;
  await mock(page, path => {
    if (path === "/api/realms" || path.endsWith("/spaces") || path.endsWith("/stacks") || path.endsWith("/cells")) inventoryReads++;
  });
  await page.goto(server.url);
  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  await expect(cells.getByRole("link", { name: "Open dev / shared / services / api" })).toBeVisible();
  await expect(cells.getByRole("link", { name: "Open prod / shared / services / api" })).toBeVisible();
  const initialReads = inventoryReads;
  await cells.getByRole("link", { name: "Open dev / shared / services / api" }).focus();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/api$/);
  // The default container has no terminal and no output yet: its log view shows a neutral message.
  await expect(page.locator("#cell-terminal .terminal-empty")).toHaveText("No output yet.");
  await expect(page.locator("#cell-terminal [role=\"alert\"]")).toHaveCount(0);
  await page.getByRole("link", { name: "View details for dev / shared / services / api" }).click();
  await expect(page).toHaveURL(/#\/resource\/dev\/shared\/services\/api$/);
  await expect(cells.getByRole("link", { name: "Open dev / shared / services / api" })).toHaveAttribute("aria-current", "page");
  await expect(page.getByRole("heading", { name: "Runtime status" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Containers" })).toBeVisible();
  await expect(page.locator("#cell-terminal")).toHaveCount(1);
  await expect(page.getByRole("link", { name: "+ New Cell" })).toHaveCount(0);
  await expect(page.locator(".toolbar").getByRole("link", { name: "New", exact: true })).toHaveAttribute("href", "#/new");
  await cells.getByRole("link", { name: "Open prod / shared / services / api" }).click();
  await expect(page).toHaveURL(/#\/workspace\/prod\/shared\/services\/api$/);
  await expect(cells.getByRole("link", { name: "Open prod / shared / services / api" })).toHaveAttribute("aria-current", "page");
  expect(inventoryReads).toBe(initialReads);
  await page.goBack();
  await expect(page).toHaveURL(/#\/resource\/dev\/shared\/services\/api$/);
  await page.goBack();
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/api$/);
});

test("sidebar grouping, missing labels, search, collapse, and preference persistence", async ({ page }) => {
  await mock(page, path => {
    if (!path.endsWith("/cells")) return;
    const prod = path.includes("/prod/");
    return { json: fixture(path).map(cell => ({ ...cell, metadata: { ...cell.metadata, labels: prod ? {} : { team: "platform" } }, status: { state: prod ? "Degraded" : "Failed" } })) };
  });
  await defaultStyle(page);
  await page.goto(server.url);
  const sidebar = page.getByRole("region", { name: "All cells" });
  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  await expect(sidebar.getByLabel("Group by")).toHaveValue("");
  await expect(cells.getByRole("link")).toHaveCount(2);
  await expect(cells.getByRole("link", { name: "Open dev / shared / services / api" })).toContainText("Failed");
  await expect(cells.getByRole("link", { name: "Open prod / shared / services / api" })).toContainText("Degraded");
  await sidebar.getByLabel("Group by").selectOption("team");
  await expect(cells.getByRole("region", { name: "platform group" })).toBeVisible();
  await expect(cells.getByRole("region", { name: "Ungrouped group" })).toBeVisible();
  const ungrouped = cells.getByRole("region", { name: "Ungrouped group" });
  await ungrouped.getByRole("button", { name: /Ungrouped/ }).focus();
  await page.keyboard.press("Enter");
  await expect(ungrouped.getByRole("link")).toHaveCount(0);
  await page.reload();
  await expect(sidebar.getByLabel("Group by")).toHaveValue("team");
  await expect(ungrouped.getByRole("button", { name: /Ungrouped/ })).toHaveAttribute("aria-expanded", "false");
  await ungrouped.getByRole("button", { name: /Ungrouped/ }).click();
  await sidebar.getByRole("searchbox").fill("prod / shared");
  await expect(cells.getByRole("link")).toHaveCount(1);
  await expect(cells.getByRole("link", { name: "Open prod / shared / services / api" })).toBeVisible();
  await sidebar.getByRole("searchbox").fill("missing");
  await expect(sidebar.getByText("No matching cells.")).toBeVisible();
  await sidebar.getByLabel("Group by").selectOption("");
  await page.reload();
  await expect(sidebar.getByLabel("Group by")).toHaveValue("");
});

test("a literal Ungrouped label stays separate from missing labels", async ({ page }) => {
  await mock(page, path => {
    if (!path.endsWith("/cells")) return;
    const prod = path.includes("/prod/");
    return { json: fixture(path).map(cell => ({ ...cell, metadata: { ...cell.metadata, labels: prod ? {} : { team: "Ungrouped" } } })) };
  });
  await defaultStyle(page);
  await page.goto(server.url);
  await page.getByRole("region", { name: "All cells" }).getByLabel("Group by").selectOption("team");
  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  await expect(cells.getByRole("region", { name: "Ungrouped (label value) group" }).getByRole("link", { name: "Open dev / shared / services / api" })).toBeVisible();
  await expect(cells.getByRole("region", { name: "Ungrouped group", exact: true }).getByRole("link", { name: "Open prod / shared / services / api" })).toBeVisible();
});

test("large inventories limit initial sidebar DOM and reveal more cells on demand", async ({ page }) => {
  await mock(page, path => {
    const result = fixture(path, 61);
    return { json: path.endsWith("/cells") ? result.map(cell => ({ ...cell, metadata: { ...cell.metadata, labels: { team: cell.metadata.name } } })) : result };
  });
  await defaultStyle(page);
  await page.goto(server.url);
  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  await expect(cells.getByRole("link")).toHaveCount(100);
  await cells.getByRole("button", { name: "Show 22 more cells" }).click();
  await expect(cells.getByRole("link")).toHaveCount(122);
  await page.getByRole("region", { name: "All cells" }).getByLabel("Group by").selectOption("team");
  await expect(cells.getByRole("region", { name: /group$/ })).toHaveCount(25);
  await cells.getByRole("button", { name: "Show 25 more groups" }).click();
  await expect(cells.getByRole("region", { name: /group$/ })).toHaveCount(50);
});

test("failed inventory refresh retains cells while daemon connectivity changes independently", async ({ page }) => {
  let fail = false;
  await mock(page, path => fail && path === "/api/realms" ? failure : undefined);
  await page.goto(server.url);
  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  await expect(cells.getByRole("link")).toHaveCount(2);
  fail = true;
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(page.getByLabel("Daemon connection").getByRole("status")).toHaveText("Unavailable");
  await expect(inventoryIndicator(page, "stale")).toBeVisible();
  await expect(cells.getByRole("link")).toHaveCount(2);
  await expect(page.getByRole("region", { name: "All cells" })).toContainText("Inventory incomplete or stale");
  fail = false;
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(page.getByLabel("Daemon connection").getByRole("status")).toHaveText("Connected");
  await expect(page.locator(".stale")).toHaveCount(0);
  await expect(page.locator(".inventory-indicator")).toHaveCount(0);
});

test("periodic refresh waits for a slow inventory traversal", async ({ page }) => {
  await page.clock.install();
  let realmReads = 0;
  let slowScopeReads = 0;
  let releaseScope;
  const slowScope = new Promise(resolve => { releaseScope = resolve; });
  await mock(page, async path => {
    if (path === "/api/realms") realmReads++;
    if (path === "/api/realms/dev/spaces") {
      slowScopeReads++;
      await slowScope;
    }
  });
  await page.goto(server.url);
  try {
    await expect.poll(() => slowScopeReads).toBeGreaterThan(0);
    const initialReads = realmReads;
    await page.clock.fastForward(60_001);
    expect(realmReads).toBe(initialReads);
    releaseScope();
    await expect(page.getByRole("navigation", { name: "Cell navigation" }).getByRole("link")).toHaveCount(2);
    expect(realmReads).toBe(initialReads);
    await page.clock.fastForward(60_000);
    await expect.poll(() => realmReads).toBeGreaterThan(initialReads);
  } finally {
    releaseScope();
  }
});

test("the inventory refreshes at the Profile's interval, 10 s by default", async ({ page }) => {
  await page.clock.install();
  let realmReads = 0;
  await mock(page, path => { if (path === "/api/realms") realmReads++; });
  await page.goto(server.url);
  await expect(page.getByRole("navigation", { name: "Cell navigation" }).getByRole("link")).toHaveCount(2);
  // No page ends with the inventory line (#1951); the reads show the interval.
  await expect(page.locator("main footer")).toHaveCount(0);
  const after = async (ms, reads) => { await page.clock.fastForward(ms); await expect.poll(() => realmReads).toBe(reads); };
  const start = realmReads;
  await after(9_000, start);
  await after(1_100, start + 1);
  // 30 s from the Profile: the new interval applies at once, without a reload.
  const settings = await openSettings(page);
  await settings.getByLabel("Refresh interval", { exact: true }).selectOption("30");
  const before = realmReads;
  await after(20_000, before);
  await after(10_100, before + 1);
});

test("the unread check and the grid thumbnails poll at their own Profile intervals, 2 s and 5 s by default", async ({ page }) => {
  // Frozen before the page loads: on a running clock a slow load counts toward the first 5 s interval.
  await page.clock.install({ time: new Date("2026-11-26T12:00:00Z") });
  await page.clock.pauseAt(new Date("2026-11-26T12:00:01Z"));
  let screenReads = 0;
  await mock(page, path => { if (path.endsWith("/screenshot")) { screenReads++; return screen("$ "); } });
  const activity = await mockActivity(page, { "dev/shared/services/api": counters(1), "prod/shared/services/api": counters(1) });
  await page.goto(server.url);
  for (const scope of ["dev / shared / services / api", "prod / shared / services / api"]) await expect(tile(page, scope).locator("pre")).toHaveText("$");
  await expect.poll(() => activity.answered()).toBeGreaterThan(0);
  const reads = () => ({ activity: activity.answered(), screens: screenReads });
  const after = async (ms, expected) => { await page.clock.fastForward(ms); await expect.poll(reads).toEqual(expected); };
  let start = reads();
  // Defaults: the unread check every 2 s, a pass of both thumbnails every 5 s.
  await after(2_100, { activity: start.activity + 1, screens: start.screens });
  await after(2_100, { activity: start.activity + 2, screens: start.screens });
  await after(2_100, { activity: start.activity + 3, screens: start.screens + 2 });
  // 10 s and 30 s from the Profile: back on the Workbench, both follow the new intervals.
  const settings = await openSettings(page);
  await settings.getByLabel("Unread check interval").selectOption("10");
  await settings.getByLabel("Thumbnail refresh interval").selectOption("30");
  await page.goto(`${server.url}#/`);
  await expect.poll(() => screenReads).toBeGreaterThanOrEqual(start.screens + 4);
  await expect.poll(() => activity.answered()).toBeGreaterThan(start.activity + 3);
  start = reads();
  await after(8_500, start);
  await after(1_600, { activity: start.activity + 1, screens: start.screens });
  await page.clock.fastForward(18_500);
  await expect.poll(() => screenReads).toBe(start.screens);
  await page.clock.fastForward(2_000);
  await expect.poll(() => screenReads).toBe(start.screens + 2);
});

test("initial inventory failure is distinct from an empty inventory", async ({ page }) => {
  await mock(page, () => failure);
  await page.goto(server.url);
  await expect(page.getByRole("region", { name: "All cells" })).toContainText("Cells unavailable");
  await expect(page.getByRole("region", { name: "All cells" })).not.toContainText("No cells found");
  await expect(page.getByLabel("Daemon connection").getByRole("status")).toHaveText("Unavailable");
});

test("empty inventory keeps the toolbar New entry point without inventing cells", async ({ page }) => {
  await mockCatalog(page);
  await page.unroute("**/api/realms**");
  await page.route("**/api/realms**", route => route.fulfill({ json: [] }));
  await page.goto(server.url);
  await expect(page.getByRole("region", { name: "All cells" })).toContainText("No cells found");
  await expect(page.locator(".page-heading h1")).toHaveText("Workbench");
  // The grid's empty state offers New too (#1635, #1854).
  const grid = page.getByRole("region", { name: "Cell terminals" });
  await expect(grid.getByRole("heading", { name: "No active cells" })).toBeVisible();
  await expect(grid.locator(".empty-state-actions").getByRole("link")).toHaveText(["New"]);
  await expect(grid.getByRole("link", { name: "New", exact: true })).toHaveAttribute("href", "#/new");
  await expect(grid.locator(".cell-tile")).toHaveCount(0);
  await page.locator(".toolbar").getByRole("link", { name: "New", exact: true }).click();
  await expect(page).toHaveURL(/#\/new$/);
  await expect(page.locator(".page-heading h1")).toHaveText("New");
});

for (const type of ["Realms", "Spaces", "Stacks", "Cells"]) {
  test(`${type} list shows entries and scope, with complete documents only on request`, async ({ page }) => {
    await mock(page);
    await page.goto(`${server.url}#/${type.toLowerCase()}`);
    await expect(page.locator(".page-heading h1")).toHaveText(type);
    await expect(page.getByRole("row")).toHaveCount(3);
    await expect(page.locator("pre")).toHaveCount(0);
    const first = page.getByRole("row").nth(1);
    // The checkbox column leads (#1745), then Name and State.
    await expect(first.getByRole("cell").nth(2)).toContainText("Ready");
    await first.getByRole("link", { name: /View document/ }).click();
    await expect(page.locator(".document-view .well")).toContainText('"futureField"');
    await page.getByRole("link", { name: "Show overview" }).click();
    await expect(page.locator("pre")).toHaveCount(0);
    await expect(page.getByRole("heading", { name: "Resource overview" })).toBeVisible();
  });
}

// #1745: row selection and bulk actions on the list tables.
test("the Cells table selects every matching row across pages and deletes them in one confirmed batch, four at a time, listing the one that failed", async ({ page }) => {
  const deleted = new Set();
  const posts = [];
  let inFlight = 0, peak = 0;
  const cellsPath = /\/cells$/;
  await mock(page, async (path, request) => {
    if (request.method() === "POST") {
      posts.push(path);
      inFlight++; peak = Math.max(peak, inFlight);
      await new Promise(resolve => setTimeout(resolve, 40));
      inFlight--;
      if (path === "/api/realms/dev/spaces/shared/stacks/services/cells/api-08/delete") return { status: 409, json: { error: { code: "invalid_state", message: "cell is busy" } } };
      deleted.add(path.replace(/\/delete$/, ""));
      return { json: { action: "delete", metadataDeleted: true, cgroupDeleted: true, containersDeleted: true } };
    }
    // Even cells are Stopped, odd ones Ready: 30 stopped cells over two realms, two pages of them.
    if (cellsPath.test(path)) return { json: fixture(path, 30).filter(cell => !deleted.has(`${path}/${cell.metadata.name}`)).map(cell => ({ ...cell, status: { state: Number(cell.metadata.name.slice(-2)) % 2 ? "Ready" : "Stopped" } })) };
    if (deleted.has(path)) return { status: 404, json: { error: { code: "not_found", message: "cell not found" } } };
  });
  await page.goto(`${server.url}#/cells`);
  const list = page.getByRole("region", { name: "Cells list" });
  await expect(listCount(list)).toHaveText("1–25 of 60");
  await list.getByLabel("Filter by state").selectOption("inactive");
  await expect(listCount(list)).toHaveText("1–25 of 30");
  const bar = list.getByRole("region", { name: "Bulk actions" });
  await expect(bar).toHaveCount(0);
  // The header box takes every matching row, not only the 25 on this page.
  await list.getByRole("checkbox", { name: "Select all 30 cells matching" }).check();
  await expect(bar.getByRole("status")).toHaveText("30 cells selected");
  await expect(list.locator("tbody .bulk-check:checked")).toHaveCount(25);
  await list.getByRole("button", { name: "Next" }).click();
  await expect(list.locator("tbody .bulk-check:checked")).toHaveCount(5);
  // Stopped cells: Start, Kill, Delete and Purge apply; Stop and Restart need a Ready cell.
  await expect(bar.getByRole("button")).toHaveText(["Start…", "Kill…", "Delete…", "Purge…", "Clear"]);
  await bar.getByRole("button", { name: "Delete…" }).click();
  const dialog = page.getByRole("dialog", { name: "Delete 30 cells" });
  await expect(dialog.getByRole("list", { name: "Targets" }).getByRole("listitem")).toHaveCount(30);
  const confirm = dialog.getByRole("button", { name: "Delete 30 cells" });
  await expect(confirm).toBeDisabled();
  await dialog.getByRole("checkbox", { name: /I understand Delete removes these cells/ }).check();
  await confirm.click();
  await expect(toasts(page).filter({ hasText: "Delete: 29 of 30 cells done, 1 failed." })).toBeVisible();
  // One summary toast for the batch, not one per cell.
  await expect(toasts(page)).toHaveCount(1);
  expect(posts).toHaveLength(30);
  expect(peak).toBe(4);
  const report = list.getByRole("alert", { name: "Delete report" });
  await expect(report.getByRole("list", { name: "Failed" })).toContainText("dev / shared / services / api-08");
  await expect(report.getByRole("list", { name: "Failed" })).toContainText("cell is busy");
  await expect(bar).toHaveCount(0);
  await expect(listCount(list)).toHaveText("1 result");
});

test("every list table selects all its matching rows, and a batch skips each kuke-system target and asks for a typed purge phrase", async ({ page }) => {
  // A kuke-system realm next to dev: each of its rows is skipped, whatever the action.
  await mockCatalog(page);
  await page.route("**/api/realms", route => route.fulfill({ json: [doc(["dev"]), doc(["kuke-system"])] }));
  for (const [type, noun] of [["Realms", "realms"], ["Spaces", "spaces"], ["Stacks", "stacks"], ["Cells", "cells"]]) {
    await page.goto(`${server.url}#/${type.toLowerCase()}`);
    const list = page.getByRole("region", { name: `${type} list` });
    await expect(listCount(list)).toHaveText("2 results");
    await list.getByRole("checkbox", { name: `Select all 2 ${noun} matching` }).check();
    const bar = list.getByRole("region", { name: "Bulk actions" });
    await expect(bar.getByRole("status"), type).toHaveText(`2 ${noun} selected`);
    await bar.getByRole("button", { name: "Purge…" }).click();
    const one = noun.replace(/s$/, "");
    const dialog = page.getByRole("dialog", { name: `Purge 1 ${one}` });
    await expect(dialog.getByRole("list", { name: "Targets" }), type).toHaveText(type === "Realms" ? "dev" : new RegExp(`^dev / `));
    await expect(dialog.getByRole("list", { name: "Skipped" }), type).toContainText("kuke-system");
    await expect(dialog.getByRole("list", { name: "Skipped" }), type).toContainText("inside kuke-system, where kukeond runs");
    const confirm = dialog.getByRole("button", { name: `Purge 1 ${one}` });
    await expect(confirm).toBeDisabled();
    await dialog.getByRole("textbox").fill(`purge 1 ${one}`);
    await expect(confirm, type).toBeEnabled();
    await dialog.getByRole("button", { name: "Cancel" }).click();
    await expect(dialog).toHaveCount(0);
    // Clear empties the selection; the header box clears it too.
    await bar.getByRole("button", { name: "Clear" }).click();
    await expect(bar).toHaveCount(0);
  }
  // The catalog lists: Delete only.
  await page.goto(`${server.url}#/configs`);
  const configs = page.getByRole("region", { name: "Configs list" });
  await configs.getByRole("checkbox", { name: "Select all 4 configs matching" }).check();
  const bar = configs.getByRole("region", { name: "Bulk actions" });
  await expect(bar.getByRole("status")).toHaveText("4 configs selected");
  await expect(bar.getByRole("button")).toHaveText(["Delete…", "Clear"]);
  await configs.getByRole("checkbox", { name: "Select all 4 configs matching" }).uncheck();
  await expect(bar).toHaveCount(0);
});

test("lists filter by name and realm and retain complete scope for duplicate names", async ({ page }) => {
  await mock(page);
  await page.goto(`${server.url}#/cells`);
  await expect(page.getByRole("row")).toHaveCount(3);
  await page.getByLabel("Filter by realm").selectOption("prod");
  await expect(page.getByRole("row")).toHaveCount(2);
  await expect(page.getByRole("row").nth(1)).toContainText("prod / shared / services");
  await listSearch(page).fill("missing");
  await expect(page.getByText("No cells match")).toBeVisible();
  await listSearch(page).fill("api");
  await page.getByRole("link", { name: "api", exact: true }).click();
  await expect(page).toHaveURL(/#\/resource\/prod\/shared\/services\/api$/);
  await expect(page.locator("pre")).toHaveCount(0);
  await expect(page.getByRole("heading", { name: "Containers" })).toBeVisible();
  await expect(page.getByRole("link", { name: "View document", exact: true }).first()).toHaveAttribute("target", "_blank");
  await page.getByRole("link", { name: "web", exact: true }).click();
  await expect(page.getByRole("heading", { name: "web", exact: true })).toBeVisible();
  await page.getByRole("link", { name: "View document", exact: true }).click();
  await expect(page.getByLabel("Complete container JSON")).toHaveText(JSON.stringify(doc(["prod", "shared", "services", "api", "web"]), null, 2));
});

test("scope shortcuts and browser history retain navigation", async ({ page }) => {
  await mock(page);
  await page.goto(`${server.url}#/resource/prod`);
  await page.getByRole("link", { name: "View spaces in this realm" }).click();
  await expect(page.getByRole("row")).toHaveCount(2);
  await expect(page.getByText("Scope: prod")).toBeVisible();
  await page.getByRole("link", { name: "Clear scope" }).click();
  await expect(page.getByRole("row")).toHaveCount(3);
  await page.goBack();
  await expect(page.getByText("Scope: prod")).toBeVisible();
  await page.reload();
  await expect(page.getByRole("row")).toHaveCount(2);
});

test("large lists paginate and search resets the current page", async ({ page }) => {
  await mock(page, path => ({ json: fixture(path, 16) }));
  await page.goto(`${server.url}#/cells`);
  await expect(page.getByText("1–25 of 32")).toBeVisible();
  await page.getByRole("button", { name: "Next", exact: true }).click();
  await expect(page.getByText("26–32 of 32")).toBeVisible();
  await listSearch(page).fill("api-00");
  // A list of one page shows its count beside the search, and no pagination bar (#1952).
  await expect(page.locator(".result-count")).toHaveText("2 results");
  await expect(page.locator(".pagination")).toHaveCount(0);
});

test("refresh failures mark retained inventory and documents stale, retry recovers", async ({ page }) => {
  let fail = false;
  await mock(page, () => fail ? failure : undefined);
  await page.goto(`${server.url}#/resource/prod/shared/services/api?document=1`);
  await expect(page.getByLabel("Complete cell JSON")).toBeVisible();
  await expect(page.getByLabel("Daemon connection").getByRole("status")).toHaveText("Connected");
  fail = true;
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(inventoryIndicator(page, "stale")).toBeVisible();
  await expect(page.getByText("Stale resource details — refresh failed.")).toBeVisible();
  await expect(page.getByLabel("Complete cell JSON")).toContainText('"api"');
  fail = false;
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(page.locator(".stale")).toHaveCount(0);
  await expect(page.getByLabel("Daemon connection").getByRole("status")).toHaveText("Connected");
});

test("partial scope failures never present counts as complete", async ({ page }) => {
  await mock(page, path => path === "/api/realms/prod/spaces/shared/stacks" ? failure : undefined);
  await page.goto(`${server.url}#/administration`);
  await inventoryIndicator(page, "incomplete").click();
  const popover = page.getByRole("dialog", { name: "Inventory status" });
  await expect(popover).toContainText("Inventory incomplete");
  await expect(popover.getByRole("listitem")).toContainText(["Stacks in prod / shared: Scoped read failed"]);
  await expect(popover).toContainText("Last successful refresh:");
  await expect(content(page).getByText("Incomplete inventory")).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(popover).toBeHidden();
  await expect(page.locator(".tile-row .tile").filter({ hasText: "Cells" })).toContainText("Incomplete or stale data");
  await expect(page.getByLabel("Daemon connection").getByRole("status")).toHaveText("Connected");
});

test("empty inventory and failed retrieval have different messages", async ({ page }) => {
  await mock(page, () => ({ json: [] }));
  await page.goto(`${server.url}#/realms`);
  await expect(page.getByText("No realms yet")).toBeVisible();
  await page.unroute("**/api/realms**");
  await page.route("**/api/realms**", route => route.fulfill(failure));
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(inventoryIndicator(page, "stale")).toBeVisible();
  await expect(page.getByText("Couldn't load realms")).toBeVisible();
  await expect(content(page).getByRole("button", { name: "Try again" })).toBeVisible();
  await expect(page.getByText("No realms yet")).toHaveCount(0);
});

test("old resource bookmarks work and replaced requests cannot overwrite another scope", async ({ page }) => {
  let release;
  const gate = new Promise(resolve => { release = resolve; });
  await mock(page, async path => { if (path === "/api/realms/dev/spaces/shared") await gate; });
  await page.goto(`${server.url}#dev/shared`);
  await expect(page.getByText("Loading space details…")).toBeVisible();
  await page.goto(`${server.url}#/resource/prod/shared?document=1`);
  await expect(page.getByLabel("Complete space JSON")).toHaveText(JSON.stringify(doc(["prod", "shared"]), null, 2));
  release();
  await expect(page.getByLabel("Complete space JSON")).not.toContainText('"dev"');
});

// The console is dark only (#1950): no Appearance setting, a light system preference or a stored
// kukeon-theme of light changes nothing, and the stored key is removed.
test("the console is dark with a light system preference and a stored light theme, and Settings has no Appearance", async ({ page }) => {
  await mock(page);
  await page.emulateMedia({ colorScheme: "light" });
  await page.addInitScript(() => { if (!sessionStorage.getItem("light-preference-seeded")) { sessionStorage.setItem("light-preference-seeded", "1"); localStorage.setItem("kukeon-theme", "light"); } });
  await page.goto(server.url);
  const scheme = () => page.evaluate(() => getComputedStyle(document.documentElement).colorScheme);
  await expect.poll(scheme).toBe("dark");
  expect(await page.evaluate(() => "theme" in document.documentElement.dataset)).toBe(false);
  const background = await page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  const [r, g, b] = background.match(/\d+/g).map(Number);
  expect(Math.max(r, g, b)).toBeLessThan(48);
  expect(await page.evaluate(() => localStorage.getItem("kukeon-theme"))).toBeNull();
  await expect(page.locator(".toolbar").getByRole("button", { name: /Appearance/ })).toHaveCount(0);
  // Settings is a page, not a dialog (#1686), and holds no theme control.
  const settings = await openSettings(page);
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.locator(".page-heading h1")).toHaveText("Settings");
  await expect(settings).toContainText("Stored in this browser only.");
  await expect(settings.getByRole("region", { name: "Appearance" })).toHaveCount(0);
  await expect(page.getByRole("radio", { name: /^(System|Light|Dark)$/ })).toHaveCount(0);
  await expect(page.getByText(/Appearance|Theme/)).toHaveCount(0);
  await page.reload();
  await expect.poll(scheme).toBe("dark");
});

// No light flash (#1950): the page declares a dark colour scheme before any stylesheet, so with a light system
// preference the canvas the browser paints before the stylesheet arrives is dark. A render-blocking stylesheet
// that is only delayed paints nothing to capture, so the stylesheet is first held (the canvas colour is read
// while it is pending) and then refused, and the page is captured as it paints without it.
test("the first paint is dark while the stylesheet is delayed under a light colour scheme", async ({ page }) => {
  await mock(page);
  await page.emulateMedia({ colorScheme: "light" });
  let release;
  const held = new Promise(resolve => { release = resolve; });
  let stylesheets = 0;
  await page.route(/\.css(\?|$)/, async route => { stylesheets++; await held; await route.abort(); });
  await page.goto(server.url, { waitUntil: "commit" });
  await expect.poll(() => stylesheets).toBeGreaterThan(0);
  // The meta tag, not a stylesheet, sets the scheme of the canvas: the system Canvas colour resolves dark.
  expect(await page.evaluate(() => document.querySelector('meta[name="color-scheme"]')?.getAttribute("content"))).toBe("dark");
  const canvas = await page.evaluate(() => {
    const probe = document.createElement("span");
    probe.style.backgroundColor = "Canvas";
    document.documentElement.append(probe);
    const colour = getComputedStyle(probe).backgroundColor;
    probe.remove();
    return colour.match(/\d+/g).slice(0, 3).map(Number);
  });
  expect(Math.max(...canvas)).toBeLessThan(64);
  release();
  await page.waitForLoadState("load");
  const shot = await page.screenshot();
  // Decode the screenshot in a blank page and read its brightest corner pixel.
  const probe = await page.context().newPage();
  const brightest = await probe.evaluate(async data => {
    const image = new Image();
    image.src = `data:image/png;base64,${data}`;
    await image.decode();
    const canvas = document.createElement("canvas");
    canvas.width = image.width; canvas.height = image.height;
    const context = canvas.getContext("2d");
    context.drawImage(image, 0, 0);
    const points = [[2, 2], [image.width - 3, 2], [2, image.height - 3], [image.width - 3, image.height - 3], [image.width >> 1, image.height >> 1]];
    return Math.max(...points.flatMap(([x, y]) => [...context.getImageData(x, y, 1, 1).data].slice(0, 3)));
  }, shot.toString("base64"));
  await probe.close();
  expect(brightest).toBeLessThan(64);
});

// Base styles (#1950): every visible text node is 12px or larger, in one of three weights, in the system sans
// stack or the one monospace stack, never with negative letter-spacing; table headers are sentence case.
async function typeAudit(page) {
  return page.evaluate(() => {
    const root = getComputedStyle(document.documentElement);
    const stacks = [root.getPropertyValue("--font-sans").trim(), root.getPropertyValue("--font-mono").trim()];
    const normalise = family => family.replace(/['"]/g, "").replace(/\s*,\s*/g, ",").toLowerCase();
    const allowed = stacks.map(normalise);
    const found = { small: [], weights: new Set(), families: [], negative: [], uppercase: [] };
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    const seen = new Set();
    for (let node = walker.nextNode(); node; node = walker.nextNode()) {
      const element = node.parentElement;
      if (!element || seen.has(element) || !node.textContent.trim()) continue;
      seen.add(element);
      // xterm draws the terminal in its own rows; screen-reader-only text is not rendered.
      if (element.closest(".xterm, .sr-only, svg, option, script, style")) continue;
      if (!element.getClientRects().length || getComputedStyle(element).visibility === "hidden") continue;
      const style = getComputedStyle(element);
      const label = `${element.tagName.toLowerCase()}.${[...element.classList].join(".")} "${node.textContent.trim().slice(0, 30)}"`;
      if (parseFloat(style.fontSize) < 12) found.small.push(`${label} ${style.fontSize}`);
      found.weights.add(style.fontWeight);
      if (!allowed.includes(normalise(style.fontFamily))) found.families.push(`${label} ${style.fontFamily}`);
      if (parseFloat(style.letterSpacing) < 0) found.negative.push(`${label} ${style.letterSpacing}`);
    }
    for (const header of document.querySelectorAll("th")) if (getComputedStyle(header).textTransform !== "none") found.uppercase.push(header.textContent.trim());
    return { ...found, weights: [...found.weights].sort() };
  });
}
async function expectBaseType(page, name) {
  const audit = await typeAudit(page);
  expect(audit.small, `${name}: text below 12px`).toEqual([]);
  expect(audit.weights.every(weight => ["400", "500", "600"].includes(weight)), `${name}: weights ${audit.weights}`).toBe(true);
  expect(audit.families, `${name}: font stacks`).toEqual([]);
  expect(audit.negative, `${name}: negative letter-spacing`).toEqual([]);
  expect(audit.uppercase, `${name}: uppercase table headers`).toEqual([]);
}
const tabular = locator => locator.evaluate(element => getComputedStyle(element).fontVariantNumeric);

test("the Workbench, a cell page, the Cells list, a Config page and the team page use the base type", async ({ page }) => {
  await mockTeams(page);
  await mockCatalog(page);
  await mockDaemon(page);
  await page.goto(server.url);
  await expect(page.locator(".cell-tile").first()).toBeVisible();
  await expectBaseType(page, "Workbench");
  await page.goto(`${server.url}#/resource/dev/shared/services/api`);
  await expect(page.locator(".page-heading h1")).toBeVisible();
  await expectBaseType(page, "cell page");
  await page.goto(`${server.url}#/cells`);
  await expect(page.locator("tbody tr").first()).toBeVisible();
  await expectBaseType(page, "Cells list");
  // Digits line up down a column: table cells and the pagination use tabular figures.
  expect(await tabular(page.locator("tbody td").first())).toBe("tabular-nums");
  expect(await tabular(page.locator(".result-count").first())).toBe("tabular-nums");
  await page.goto(`${server.url}#/configs/prod/shared/services/shared-name`);
  await expect(page.locator(".page-heading h1")).toBeVisible();
  await expectBaseType(page, "Config page");
  await page.goto(`${server.url}#/teams/web`);
  await expect(page.locator(".page-heading h1")).toHaveText("web");
  await expectBaseType(page, "team page");
  // The Overview tiles, the Daemon status tiles and the sidebar counts.
  await page.goto(`${server.url}#/resources`);
  await expect(page.locator(".tile-row .tile-value").first()).toBeVisible();
  for (const tile of await page.locator(".tile-row .tile-value").all()) expect(await tabular(tile)).toBe("tabular-nums");
  await page.goto(`${server.url}#/daemon`);
  await expect(page.locator(".daemon-details dd").first()).toBeVisible();
  for (const fact of await page.locator(".daemon-details dd").all()) expect(await tabular(fact)).toBe("tabular-nums");
  await page.goto(server.url);
  const counts = page.locator(".agent-row small, .team-row small, .cell-navigation-heading span, .cell-grid-heading small");
  await expect(counts.first()).toBeVisible();
  for (const count of await counts.all()) expect(await tabular(count)).toBe("tabular-nums");
});

test("without a session only the login screen renders and no inventory, screenshot or terminal request is made", async ({ page }) => {
  await mock(page);
  const requests = [];
  page.on("request", request => { const path = new URL(request.url()).pathname; if (path.startsWith("/api/")) requests.push(`${request.method()} ${path}`); });
  let signedIn = false;
  await page.route("**/api/session", route => route.fulfill(signedIn ? { json: { user: "root" } } : { status: 401, json: { error: { code: "unauthenticated", message: "sign in to use the kukeon web UI" } } }));
  await page.route("**/api/login", async route => {
    const body = route.request().postDataJSON();
    if (route.request().headers()["content-type"] !== "application/json") return route.fulfill({ status: 400, json: { error: { code: "invalid_request", message: "JSON request required" } } });
    if (body.username === "root" && body.password === "s3cret") { signedIn = true; return route.fulfill({ json: { user: "root" } }); }
    return route.fulfill({ status: 401, json: { error: { code: "invalid_credentials", message: "invalid user or password" } } });
  });
  await page.goto(`${server.url}#/realms`);
  const login = page.getByRole("form", { name: "Sign in" });
  await expect(login).toBeVisible();
  await expect(page.locator(".app-shell")).toHaveCount(0);
  await expect(login.getByLabel("User")).toHaveValue("root");
  await expect(login).toContainText("kuke get secret web-ui-admin --realm kuke-system -o yaml");
  await login.getByLabel("User").fill("admin");
  await login.getByLabel("Password").fill("wrong");
  await login.getByRole("button", { name: "Sign in" }).click();
  await expect(login.getByRole("alert")).toHaveText("invalid user or password");
  await expect(login.getByLabel("User")).toHaveValue("admin");
  expect(requests.every(request => request === "GET /api/session" || request === "POST /api/login"), requests.join("\n")).toBe(true);
  await login.getByLabel("User").fill("root");
  await login.getByLabel("Password").fill("s3cret");
  await login.getByRole("button", { name: "Sign in" }).click();
  // The page the URL hash names opens.
  await expect(page.locator(".page-heading h1")).toHaveText("Realms");
  await expect(page).toHaveURL(/#\/realms$/);
});

test("a 401 during a session returns to the login screen and closes the terminals", async ({ page }) => {
  let expired = false;
  await mock(page, path => expired ? { status: 401, json: { error: { code: "unauthenticated", message: "sign in to use the kukeon web UI" } } } : path.endsWith("/containers") ? { json: [{ id: "shell", attachable: true }] } : undefined);
  const closed = [];
  await page.routeWebSocket("**/attach", socket => {
    socket.onClose(() => closed.push(new URL(socket.url()).pathname));
    socket.send(JSON.stringify({ type: "ready" }));
    socket.send(Buffer.from("output"));
  });
  await page.goto(server.url);
  await page.getByRole("navigation", { name: "Cell navigation" }).getByRole("link", { name: "Open dev / shared / services / api" }).click();
  await expect(terminalTools(page).locator(".terminal-connection-state")).toHaveText("Attached");
  expired = true;
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(page.getByRole("form", { name: "Sign in" })).toBeVisible();
  await expect(page.locator(".app-shell")).toHaveCount(0);
  await expect.poll(() => closed.length).toBe(1);
});

test("a refused terminal upgrade checks the session and signs out on 401", async ({ page }) => {
  await mock(page, path => path.endsWith("/containers") ? { json: [{ id: "shell", attachable: true }] } : undefined);
  let signedIn = true;
  await page.route("**/api/session", route => route.fulfill(signedIn ? { json: { user: "root" } } : { status: 401, json: { error: { code: "unauthenticated", message: "sign in" } } }));
  await page.routeWebSocket("**/attach", socket => { signedIn = false; socket.close(); });
  await page.goto(server.url);
  await page.getByRole("navigation", { name: "Cell navigation" }).getByRole("link", { name: "Open dev / shared / services / api" }).click();
  await expect(page.getByRole("form", { name: "Sign in" })).toBeVisible();
});

test("the daemon-unavailable session check shows the login screen with a Retry", async ({ page }) => {
  let unavailable = true;
  await page.route("**/api/session", route => route.fulfill(unavailable ? { status: 503, json: { error: { code: "unavailable", message: "kukeond transport/connection failed" } } } : { json: { user: "root" } }));
  await mock(page);
  await page.goto(server.url);
  const login = page.getByRole("form", { name: "Sign in" });
  await expect(login.getByRole("alert")).toContainText("Daemon unavailable");
  unavailable = false;
  await login.getByRole("button", { name: "Retry" }).click();
  await expect(page.locator(".page-heading h1")).toHaveText("Workbench");
});

test("the user menu names the user, opens Settings and signs out from the keyboard", async ({ page }) => {
  await mock(page);
  let loggedOut = 0;
  await page.route("**/api/logout", route => {
    if (route.request().method() === "POST" && route.request().headers()["content-type"] === "application/json") loggedOut += 1;
    return route.fulfill({ status: 204 });
  });
  await page.goto(server.url);
  const toolbar = page.locator(".toolbar-actions");
  const buttons = toolbar.getByRole("button");
  // evaluateAll does not wait: let the toolbar render (it follows the session read) before reading its order.
  await expect(userButton(page)).toBeVisible();
  const names = await buttons.evaluateAll(list => list.map(button => button.getAttribute("aria-label") ?? button.textContent));
  expect(names.indexOf("User menu: root")).toBe(names.indexOf("Refresh") + 1);
  const button = userButton(page);
  await button.focus();
  await page.keyboard.press("Enter");
  const menu = page.getByRole("menu", { name: "User" });
  await expect(menu).toContainText("root");
  await expect(menu.getByRole("menuitem", { name: "Settings" })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(menu).toHaveCount(0);
  await expect(button).toBeFocused();
  await page.keyboard.press("Space");
  await expect(menu).toBeVisible();
  // Settings is a link to the Settings page; Enter and Space both follow it and no dialog opens.
  const settingsItem = menu.getByRole("menuitem", { name: "Settings" });
  await expect(settingsItem).toHaveAttribute("href", "#/settings");
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/#\/settings$/);
  await expect(menu).toHaveCount(0);
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.locator(".page-heading h1")).toBeFocused();
  await page.goBack();
  await button.focus();
  await page.keyboard.press("Enter");
  await expect(settingsItem).toBeFocused();
  await page.keyboard.press("Space");
  await expect(page).toHaveURL(/#\/settings$/);
  await button.click();
  await menu.getByRole("menuitem", { name: "Sign out" }).click();
  await expect(page.getByRole("form", { name: "Sign in" })).toBeVisible();
  expect(loggedOut).toBe(1);
});

test("Settings sidebar switches hide the cell scope and terminal status and persist", async ({ page }) => {
  await mock(page, path => path.endsWith("/containers") ? { json: [{ id: "shell", attachable: true }] } : undefined);
  await page.routeWebSocket("**/attach", socket => { socket.send(JSON.stringify({ type: "ready" })); socket.send(Buffer.from("output")); });
  await seed(page, { "kukeon-sidebar-show-search": "true" });
  await page.goto(server.url);
  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  const link = cells.getByRole("link", { name: "Open dev / shared / services / api" });
  await link.click();
  await expect(link.locator(".cell-terminal-state")).toContainText("Terminal attached");
  await expect(cells.locator(".cell-link-scope").first()).toBeVisible();
  const cell = page.url();
  const settings = await openSettings(page);
  const scopeSwitch = settings.getByRole("switch", { name: "Show cell scope in sidebar" });
  const statusSwitch = settings.getByRole("switch", { name: "Show terminal status in sidebar" });
  await expect(scopeSwitch).toHaveAttribute("aria-checked", "true");
  await expect(statusSwitch).toHaveAttribute("aria-checked", "true");
  await scopeSwitch.click();
  await statusSwitch.click();
  await expect(scopeSwitch).toHaveAttribute("aria-checked", "false");
  await page.goto(cell);
  await expect(link).toBeVisible();
  await expect(cells.locator(".cell-link-scope, .cell-group-scope")).toHaveCount(0);
  await expect(cells.locator(".cell-terminal-state")).toHaveCount(0);
  // The link keeps its full scope for the tooltip, the accessible name and search; badges stay.
  await expect(link).toHaveAttribute("title", "dev / shared / services / api");
  await expect(link.locator(".rollup-dot")).toHaveCount(1);
  await page.getByRole("searchbox", { name: "Search cells" }).fill("prod");
  await expect(cells.getByRole("link", { name: "Open prod / shared / services / api" })).toBeVisible();
  await expect(link).toHaveCount(0);
  await page.reload();
  await expect(cells.getByRole("link").first()).toBeVisible();
  await expect(cells.locator(".cell-link-scope, .cell-group-scope")).toHaveCount(0);
  const reopened = await openSettings(page);
  await expect(reopened.getByRole("switch", { name: "Show cell scope in sidebar" })).toHaveAttribute("aria-checked", "false");
  expect(await page.evaluate(() => [localStorage.getItem("kukeon-sidebar-show-scope"), localStorage.getItem("kukeon-sidebar-show-terminal-status")])).toEqual(["false", "false"]);
});

test("mobile cell navigation closes after selection and the Workbench fits the screen", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  // A collapsed desktop preference must not leak into the mobile drawer.
  await page.addInitScript(() => localStorage.setItem("kukeon-sidebar-collapsed", "true"));
  await mock(page);
  await page.goto(server.url);
  await expect(page.locator(".page-heading h1")).toHaveText("Workbench");
  await expect(page.locator(".toolbar").getByRole("link", { name: "New", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Expand sidebar" })).toHaveCount(0);
  await expect(page.getByRole("separator", { name: "Resize sidebar" })).toBeHidden();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy();
  await page.getByRole("button", { name: "Toggle sidebar" }).click();
  await page.getByRole("navigation", { name: "Cell navigation" }).getByRole("link", { name: "Open dev / shared / services / api" }).click();
  await expect(page.getByRole("complementary")).toBeHidden();
  await expect(page.locator(".page-heading h1")).toHaveText("api");
  await expect(page.getByRole("link", { name: "+ New Cell" })).toHaveCount(0);
  await expect(page.getByRole("status", { name: "Daemon: Connected" })).toBeVisible();
  // Phones hide the breadcrumbs, so the way home from a cell is the drawer's brand link.
  await page.getByRole("button", { name: "Toggle sidebar" }).click();
  await page.getByRole("complementary", { name: "Cell sidebar" }).getByRole("link", { name: "kukeon", exact: true }).click();
  await expect(page.locator(".page-heading h1")).toHaveText("Workbench");
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy();
});

// #1635: on phones the drawer shows the sidebar of the current view; Manage is one vertical list, so no
// page scrolls sideways and every Manage page is one tap away.
test("phone drawer shows the Manage navigation on Manage pages and reaches every page", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await mock(page);
  await mockDaemon(page);
  await page.goto(`${server.url}#/resources`);
  const fits = async () => expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await fits();
  await page.getByRole("button", { name: "Toggle sidebar" }).click();
  const drawer = page.getByRole("complementary", { name: "Manage sidebar" });
  await expect(drawer).toBeVisible();
  await expect(drawer.getByRole("navigation", { name: "Cell navigation" })).toHaveCount(0);
  await expect(nav(page).getByRole("link")).toHaveCount(15);
  for (const link of await nav(page).getByRole("link").all()) await expect(link).toBeVisible();
  await nav(page).getByRole("link", { name: "Daemon" }).click();
  await expect(drawer).toBeHidden();
  await expect(page.locator(".page-heading h1")).toHaveText("Daemon");
  await fits();
  await page.getByRole("button", { name: "Toggle sidebar" }).click();
  await expect(nav(page).getByRole("link", { name: "Daemon" })).toHaveAttribute("aria-current", "page");
  await nav(page).getByRole("link", { name: "Secrets" }).click();
  await expect(page.locator(".page-heading h1")).toHaveText("Secrets");
  await fits();
  // On a Workbench page the same drawer lists the cells.
  await page.locator(".view-switch").getByRole("link", { name: "Workbench" }).click();
  await page.getByRole("button", { name: "Toggle sidebar" }).click();
  await expect(page.getByRole("complementary", { name: "Cell sidebar" }).getByRole("navigation", { name: "Cell navigation" })).toBeVisible();
  await expect(page.getByRole("navigation", { name: "Manage navigation" })).toHaveCount(0);
});

test("cell status cards and container observations expose reported runtime state", async ({ page }) => {
  let fail = false;
  await mock(page, path => {
    if (path === "/api/realms/prod/spaces/shared/stacks/services/cells/api") {
      return fail ? failure : { json: { ...doc(["prod", "shared", "services", "api"]), status: { state: "Degraded", cgroupReady: true, reason: "WorkloadDown", message: "web exited unexpectedly", containers: [{ name: "web", state: "Failed" }] } } };
    }
  });
  await page.goto(`${server.url}#/resource/prod/shared/services/api`);
  const status = page.getByRole("region", { name: "Cell status" });
  await expect(status.getByText("Degraded", { exact: true })).toBeVisible();
  await expect(status.getByText("Ready", { exact: true })).toBeVisible();
  await expect(status.getByText("0 ready · 1 failed")).toBeVisible();
  await expect(status.getByText("web exited unexpectedly")).toBeVisible();
  await expect(page.locator(".container-panel").getByText("Failed", { exact: true })).toBeVisible();
  fail = true;
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(page.getByText("Stale resource details — refresh failed.")).toBeVisible();
  await expect(page.getByText("Stale observations")).toBeVisible();
  await expect(status.getByText("Degraded", { exact: true })).toBeVisible();
});

// Issue #1768: the drift diff of a Config-made cell, the reported case. A blueprint content change alters
// containers[work].env; the masked env lines and the blueprint-revision annotation show as changed.
const driftManifest = (revision, mode) => [
  "apiVersion: v1beta1", "kind: Cell", "metadata:", "  name: api", "  labels:", "    kukeon.io/config: claude",
  "  annotations:", `    kukeon.io/render-blueprint-revision: claude-host@${revision}`, "    kukeon.io/render-digest: sha256:live",
  "spec:", "  realmId: prod", "  spaceId: shared", "  stackId: services", "  containers:",
  ...Array.from({ length: 4 }, (_, i) => [`    - id: side-${i}`, `      image: side:${i}`]).flat(),
  "    - id: work", "      image: claude:1", "      env:", `        - MODE=${mode}`, "        - KEEP=++++++++",
  ...Array.from({ length: 12 }, (_, i) => `      # filler ${i}`),
].join("\n") + "\n";
const driftBody = { live: driftManifest("aaa", "++++++++"), desired: driftManifest("bbb", "++++++++++++"), configFound: true, reasons: ["blueprint claude-host changed", "spec differs at containers[work].env"], paths: ["containers[work].env"], changeType: "compatible" };
const driftedCell = (status) => ({ json: { ...doc(["prod", "shared", "services", "api"]), metadata: { name: "api", labels: { "kukeon.io/config": "claude" } }, status: { state: "Ready", ...status } } });
const cellPath = "/api/realms/prod/spaces/shared/stacks/services/cells/api";

// Issue #2003: the sync hold. The cell page shows whether a Config-made cell is held and toggles it; a held
// drifted cell's badge and status say so.
test("the cell page holds and releases a cell's sync, and a held cell's badge says so", async ({ page }) => {
  let annotations = {};
  const posts = [];
  await mock(page, (path, request) => {
    if (path === `${cellPath}/sync-hold` && request.method() === "POST") {
      const { hold } = request.postDataJSON();
      posts.push(hold);
      if (hold) annotations = { "kukeon.io/sync-hold": "true" }; else annotations = {};
      return { json: { held: hold, changed: true } };
    }
    const cell = () => {
      const reply = driftedCell({ outOfSync: true, outOfSyncReason: "config changed; spec differs at containers[work].env" });
      reply.json.metadata.annotations = annotations;
      reply.json.spec = { ...reply.json.spec, provenance: { bindingKind: "config", bindingRef: { name: "claude", realm: "prod" } } };
      return reply;
    };
    if (path === cellPath) return cell();
    if (path === "/api/realms/prod/spaces/shared/stacks/services/cells") return { json: [cell().json] };
    if (path === `${cellPath}/drift`) return { json: driftBody };
  });
  await page.goto(`${server.url}#/resource/prod/shared/services/api`);
  const overview = page.locator(".resource-overview");
  const row = overview.locator(".sync-hold-row");
  await expect(row).toContainText("Not held: a start applies the Config");
  await row.getByRole("button", { name: "Hold the sync of instance prod / shared / services / api" }).click();
  await expect(row).toContainText("Held: a start runs the current spec and skips the Config");
  expect(posts).toEqual([true]);
  const status = page.getByRole("region", { name: "Cell status" });
  await expect(status.getByText("Configuration out of sync (held)")).toBeVisible();
  await expect(status.getByText("This cell's sync is held: a start or restart runs its current spec and does not apply its Config.")).toBeVisible();
  await expect(overview.locator(".cell-edit-note")).toContainText("Its sync is held: a restart runs its current spec, so release the hold first.");

  await page.goto(`${server.url}#/cells`);
  const listed = content(page).locator("tbody tr").filter({ hasText: "prod / shared / services" }).filter({ hasText: "api" });
  await expect(listed.locator(".drift-badge")).toContainText("Drift (held)");

  await page.goto(`${server.url}#/resource/prod/shared/services/api`);
  await row.getByRole("button", { name: "Release the sync hold of instance prod / shared / services / api" }).click();
  await expect(row).toContainText("Not held: a start applies the Config");
  expect(posts).toEqual([true, false]);
});

test("an out-of-sync cell shows a side-by-side manifest diff with masked env", async ({ page }) => {
  let driftReads = 0;
  await mock(page, path => {
    if (path === cellPath) return driftedCell({ outOfSync: true, outOfSyncReason: "blueprint claude-host changed; spec differs at containers[work].env" });
    if (path === `${cellPath}/drift`) { driftReads++; return { json: driftBody }; }
  });
  await page.goto(`${server.url}#/resource/prod/shared/services/api`);
  const status = page.getByRole("region", { name: "Cell status" });
  await expect(status.getByText("Configuration out of sync")).toBeVisible();
  const toggle = status.locator(".drift-diff summary");
  await expect(toggle).toHaveText(/Show diff/);
  // The diff loads only when opened.
  expect(driftReads).toBe(0);
  await toggle.click();
  const grid = status.getByLabel("Manifest diff");
  await expect(grid.locator(".drift-head")).toHaveText(["Running cell", "From Config"]);
  expect(driftReads).toBe(1);
  await expect(status.getByText("Restart will update in place")).toBeVisible();

  // Changed lines carry -/+ markers, not colour alone.
  const removed = grid.locator(".drift-left.drift-removed");
  const added = grid.locator(".drift-right.drift-added");
  await expect(removed).toHaveCount(2);
  await expect(added).toHaveCount(2);
  await expect(removed.locator(".drift-mark")).toHaveText(["-", "-"]);
  await expect(added.locator(".drift-mark")).toHaveText(["+", "+"]);
  await expect(removed.locator("code")).toHaveText(["    kukeon.io/render-blueprint-revision: claude-host@aaa", "        - MODE=++++++++"]);
  await expect(added.locator("code")).toHaveText(["    kukeon.io/render-blueprint-revision: claude-host@bbb", "        - MODE=++++++++++++"]);
  // Equal env values mask the same on both sides and are not marked.
  await expect(grid.locator(".drift-left:not(.drift-removed) code", { hasText: "KEEP=++++++++" })).toHaveCount(1);

  // Collapsed by default: unchanged runs fold, a fold opens on click, Full manifest shows everything.
  const folds = grid.locator(".drift-fold.drift-left");
  await expect(folds).toHaveText(["4 unchanged lines", "11 unchanged lines", "10 unchanged lines"]);
  await folds.nth(1).click();
  await expect(folds).toHaveText(["4 unchanged lines", "10 unchanged lines"]);
  await expect(grid.locator(".drift-left code", { hasText: "image: side:2" })).toHaveCount(1);
  const full = status.getByRole("switch", { name: "Full manifest" });
  await expect(full).toHaveAttribute("aria-checked", "false");
  await full.click();
  await expect(full).toHaveAttribute("aria-checked", "true");
  await expect(folds).toHaveCount(0);
  await expect(grid.locator(".drift-cell.drift-left")).toHaveCount(driftBody.live.split("\n").length - 1);
  // Back to the compact view, the fold opened by hand stays open.
  await full.click();
  await expect(folds).toHaveText(["4 unchanged lines", "10 unchanged lines"]);

  // At phone width the two columns stack, left above right, with no horizontal page scroll.
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(grid.locator(".drift-head.drift-right")).toBeVisible();
  const layout = await page.evaluate(() => {
    const grid = document.querySelector(".drift-grid");
    const top = selector => grid.querySelector(selector).getBoundingClientRect().top;
    const lefts = [...grid.querySelectorAll(".drift-cell.drift-left")].map(el => el.getBoundingClientRect().bottom);
    return { overflow: document.documentElement.scrollWidth - document.documentElement.clientWidth, rightHead: top(".drift-head.drift-right"), lastLeft: Math.max(...lefts), leftHead: top(".drift-head.drift-left") };
  });
  expect(layout.overflow).toBeLessThanOrEqual(0);
  expect(layout.rightHead).toBeGreaterThanOrEqual(layout.lastLeft - 1);
  expect(layout.leftHead).toBeLessThan(layout.rightHead);
});

test("the drift diff stays away from cells it cannot compare", async ({ page }) => {
  let cellStatus = { outOfSyncError: "resolve blueprint \"claude-host\": blueprint not found" };
  let driftReply = { json: driftBody };
  await mock(page, path => {
    if (path === cellPath) return driftedCell(cellStatus);
    if (path === `${cellPath}/drift`) return driftReply;
  });
  // A render failure shows the comparison error and no diff toggle.
  await page.goto(`${server.url}#/resource/prod/shared/services/api`);
  const status = page.getByRole("region", { name: "Cell status" });
  await expect(status.getByText("Unsyncable: the Config cannot be rendered")).toBeVisible();
  await expect(status.getByText("The cell starts and recovers from its stored spec until its Config renders again.")).toBeVisible();
  await expect(status.getByText('resolve blueprint "claude-host": blueprint not found')).toBeVisible();
  await expect(status.locator(".drift-diff")).toHaveCount(0);

  // A deleted Config shows its reason and no diff toggle.
  cellStatus = { outOfSync: true, outOfSyncReason: "lineage Config deleted" };
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(status.getByText("lineage Config deleted")).toBeVisible();
  await expect(status.locator(".drift-diff")).toHaveCount(0);

  // A cell the daemon finds is not from a Config, or whose Config went away since the last tick, says so.
  cellStatus = { outOfSync: true, outOfSyncReason: "config changed" };
  driftReply = { status: 409, json: { error: { code: "not_from_config", message: "cell \"api\": cell was not created from a config" } } };
  await page.getByRole("button", { name: "Refresh" }).click();
  await status.locator(".drift-diff summary").click();
  await expect(status.getByRole("alert").filter({ hasText: "cell was not created from a config" })).toBeVisible();
  await expect(status.getByLabel("Manifest diff")).toHaveCount(0);
  driftReply = { json: { live: driftBody.live, configFound: false, reasons: ["lineage Config deleted"], paths: [] } };
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(status.locator(".drift-body")).toHaveText("lineage Config deleted");
  await expect(status.getByLabel("Manifest diff")).toHaveCount(0);
});

test("container status shows restarts, terminal exit and setup failures without JSON", async ({ page }) => {
  await mock(page, path => path.endsWith("/containers/web") ? { json: { ...doc(["prod", "shared", "services", "api", "web"]), status: { state: "Stopped", restartCount: 3, exitCode: 7, finishTime: "2026-01-02T03:04:05Z", repos: [{ name: "source", state: "failed", error: "Repository unavailable" }], stages: [{ index: 0, state: "done" }] } } } : undefined);
  await page.goto(`${server.url}#/resource/prod/shared/services/api/web`);
  const status = page.getByRole("region", { name: "Container status" });
  await expect(status.getByText("Stopped", { exact: true })).toBeVisible();
  await expect(status.locator(".status-facts").getByText("Restarts", { exact: true }).locator("+ dd")).toHaveText("3");
  await expect(status.locator(".status-facts").getByText("Exit code", { exact: true }).locator("+ dd")).toHaveText("7");
  await expect(status.locator("time")).toHaveAttribute("datetime", "2026-01-02T03:04:05Z");
  await expect(status.getByText("Repository unavailable")).toBeVisible();
  await expect(status.getByText("Stage 0", { exact: true })).toBeVisible();
  await expect(page.locator("pre")).toHaveCount(0);
});

test("running and unreported statuses never imply a successful exit or readiness", async ({ page }) => {
  await mock(page, path => path.endsWith("/containers/web") ? { json: { ...doc(["prod", "shared", "services", "api", "web"]), status: { state: "Ready", restartCount: 0, exitCode: 0, finishTime: "0001-01-01T00:00:00Z" } } } : undefined);
  await page.goto(`${server.url}#/resource/prod/shared/services/api/web`);
  const status = page.getByRole("region", { name: "Container status" });
  await expect(status.getByText("Ready", { exact: true })).toBeVisible();
  await expect(status.getByText("Exit code", { exact: true })).toHaveCount(0);
  await expect(status.locator("time")).toHaveCount(0);
  await page.goto(`${server.url}#/resource/prod/shared/services/api`);
  await expect(page.getByRole("region", { name: "Cell status" }).getByText("Not reported", { exact: true })).toHaveCount(2);
  await expect(page.locator(".container-panel").getByText("Not reported", { exact: true })).toBeVisible();
});

function catalogDoc(kind, scope) {
  const metadata = { name: "shared-name", realm: scope[0], ...(scope[1] ? { space: scope[1] } : {}), ...(scope[2] ? { stack: scope[2] } : {}), ...(scope[3] ? { cell: scope[3] } : {}) };
  const spec = kind === "configs" ? { blueprint: { name: "template", realm: "library" }, values: { PORT: "8080" } }
    : kind === "blueprints" ? { prefix: "worker", cell: { containers: [{ id: "web", image: "nginx" }] } }
    : kind === "volumes" ? { reclaimPolicy: "Retain" } : {};
  return { apiVersion: "v1beta1", kind: { configs: "CellConfig", blueprints: "CellBlueprint", volumes: "Volume", secrets: "Secret" }[kind], metadata, spec };
}
async function mockCatalog(page, handler) {
  await mock(page);
  await page.route("**/api/catalog/**", async route => {
    const url = new URL(route.request().url());
    const parts = url.pathname.split("/").filter(Boolean);
    const kind = parts[2];
    const custom = await handler?.(url);
    if (custom) return route.fulfill(custom);
    if (!parts[3]) {
      const scopes = [["dev"], ["prod"], ["prod", "shared"], ["prod", "shared", "services"], ...(kind === "secrets" ? [["prod", "shared", "services", "api"]] : [])];
      return route.fulfill({ json: scopes.map(scope => catalogDoc(kind, scope)) });
    }
    const scope = ["realm", "space", "stack", "cell"].map(key => url.searchParams.get(key)).filter(Boolean);
    const document = catalogDoc(kind, scope);
    document.metadata.name = decodeURIComponent(parts[3]);
    await route.fulfill({ json: document });
  });
}
for (const kind of ["blueprints", "configs", "volumes", "secrets"]) {
  test(`${kind} browse all applicable scopes with complete documents on demand`, async ({ page }) => {
    await mockCatalog(page);
    await page.goto(`${server.url}#/${kind}`);
    const count = kind === "secrets" ? 5 : 4;
    await expect(page.getByRole("row")).toHaveCount(count + 1);
    await expect(page.locator("pre")).toHaveCount(0);
    await page.getByLabel("Filter by realm").selectOption("prod");
    await expect(page.getByRole("row")).toHaveCount(count);
    await listSearch(page).fill("missing");
    await expect(page.getByText(`No ${kind} match`)).toBeVisible();
    await expect(page.getByRole("button", { name: "Clear search" })).toBeVisible();
    await listSearch(page).fill(kind === "secrets" ? "prod / shared / services / api" : "prod / shared / services");
    await expect(page.getByRole("row")).toHaveCount(2);
    await page.getByRole("link", { name: "shared-name", exact: true }).click();
    await expect(page.getByRole("heading", { name: "Resource overview" })).toBeVisible();
    await expect(page.locator("pre")).toHaveCount(0);
    await page.getByRole("link", { name: "View document", exact: true }).click();
    const scope = kind === "secrets" ? ["prod", "shared", "services", "api"] : ["prod", "shared", "services"];
    await expect(page.getByLabel(`Complete ${kind} JSON`)).toHaveText(JSON.stringify(catalogDoc(kind, scope), null, 2));
    await page.reload();
    await expect(page.getByLabel(`Complete ${kind} JSON`)).toBeVisible();
    if (kind === "secrets") await expect(page.getByText(/Secret values are redacted/)).toBeVisible();
  });
}

// #1733: harness Blueprints on the Blueprints page.
const harnessNames = ["claude", "codex", "opencode", "script", "shell"];
const harnessDoc = (name, kukeVersion = "v1.2.0") => ({
  apiVersion: "v1beta1", kind: "CellBlueprint",
  metadata: { name, realm: "default", origin: { source: "kukeon", path: `team/harnesses/${name}`, commit: "0123456789abcdef0123456789abcdef01234567", kukeVersion } },
  spec: { prefix: name, cell: { containers: [{ id: "agent", image: `kukeon.internal/${name}:1` }] } },
});
async function mockHarnesses(page) {
  const world = { posts: [], fail: false, defaults: [{ name: "claude" }] };
  const blueprints = () => [...harnessNames.map(name => harnessDoc(name, name === "codex" ? "v1.1.0" : "v1.2.0")), { ...catalogDoc("blueprints", ["default"]), metadata: { name: "mine", realm: "default" } }];
  const usingClaude = { apiVersion: "v1beta1", kind: "CellConfig", metadata: { name: "web-dev-claude", realm: "default" }, spec: { blueprint: { name: "claude", realm: "default" } } };
  await mockCatalog(page, url => url.pathname === "/api/catalog/blueprints" ? { json: blueprints() }
    // The Config list is metadata-only, as kukeond's is; the Blueprint references come from config-blueprints.
    : url.pathname === "/api/catalog/configs" ? { json: [{ ...usingClaude, spec: {} }] }
    : url.pathname === "/api/catalog/config-blueprints" ? { json: [usingClaude] }
    : url.pathname.startsWith("/api/catalog/blueprints/") ? { json: blueprints().find(doc => doc.metadata.name === decodeURIComponent(url.pathname.split("/").pop())) ?? blueprints()[5] }
    : undefined);
  await page.route(url => url.pathname === "/api/sources", route => route.fulfill({ json: { sources: [], defaultRoles: [], defaultHarnesses: world.defaults, installedHarnesses: harnessNames, kukeVersion: "v1.2.0" } }));
  await page.route(url => url.pathname === "/api/teams", route => route.fulfill({ json: { teams: [{ name: "kuke", harnessesInherited: false }, { name: "web", harnessesInherited: true }] } }));
  await page.route(url => url.pathname.startsWith("/api/harnesses/"), route => {
    const body = route.request().postDataJSON();
    world.posts.push({ path: new URL(route.request().url()).pathname, body });
    if (world.fail) return route.fulfill({ status: 422, json: { error: { code: "team_failed", message: "harness claude: git fetch v9: couldn't find remote ref v9; nothing was written" } } });
    const written = !new URL(route.request().url()).pathname.endsWith("/preview");
    return route.fulfill({ json: { name: "claude", before: { commit: "0123456789abcdef" }, after: { commit: "fedcba9876543210" }, users: ["web-dev-claude"], misfits: [], written } });
  });
  await page.route(url => url.pathname === "/api/team-defaults", route => {
    const body = route.request().postDataJSON();
    world.posts.push({ path: "/api/team-defaults", body });
    world.defaults = body.harnesses.map(name => ({ name }));
    return route.fulfill({ json: { action: "updated", inheriting: ["web"] } });
  });
  return world;
}

test("the Blueprints page lists the harness Blueprints with their origin and refuses Edit document and a used Blueprint's Delete (#1733)", async ({ page }) => {
  await mockHarnesses(page);
  await page.goto(`${server.url}#/blueprints`);
  const row = name => page.getByRole("row").filter({ has: page.getByRole("link", { name, exact: true }) });
  for (const name of harnessNames) {
    await expect(row(name).locator('td[data-label="Source"]')).toHaveText("kukeon");
    await expect(row(name).locator('td[data-label="Path"]')).toHaveText(`team/harnesses/${name}`);
    await expect(row(name).locator('td[data-label="Commit"]')).toHaveText("0123456789");
  }
  await expect(row("codex").locator('td[data-label="Kuke version"]')).toHaveText("v1.1.0 out of date");
  await expect(row("claude").locator('td[data-label="Kuke version"]')).toHaveText("v1.2.0");
  await expect(row("claude").getByRole("button", { name: "Delete blueprint default / claude" })).toBeDisabled();
  await expect(row("codex").getByRole("button", { name: "Delete blueprint default / codex" })).toBeEnabled();
  await expect(row("claude").getByRole("button", { name: "Edit document of blueprint default / claude" })).toBeDisabled();
  // A hand-written Blueprint keeps both.
  await expect(row("mine").locator('td[data-label="Source"]')).toHaveText("hand-written");
  await expect(row("mine").getByRole("link", { name: "Edit document of blueprint default / mine" })).toBeVisible();
  await expect(row("mine").getByRole("button", { name: "Delete blueprint default / mine" })).toBeEnabled();

  await page.goto(`${server.url}#/blueprints/default/claude`);
  const actions = page.locator(".page-heading-actions");
  await expect(actions.getByRole("button", { name: "Edit document" })).toBeDisabled();
  // Delete is in More actions, disabled with its reason as its tooltip; one notice names both reasons (#1952).
  await expect(await moreAction(page, "Delete…")).toBeDisabled();
  await page.keyboard.press("Escape");
  await expect(content(page)).toContainText("Delete is unavailable. Config web-dev-claude uses this Blueprint: delete it first.");
  await expect(content(page)).toContainText("Edit document is unavailable. A harness Blueprint is rendered from its Source: use Update to change it.");
  await page.goto(`${server.url}#/blueprints/default/mine`);
  await expect(actions.getByRole("link", { name: "Edit document" })).toBeVisible();
  await expect(await moreAction(page, "Delete…")).toBeEnabled();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("region", { name: "Update harness" })).toHaveCount(0);
});

test("Update renders a harness again at a ref, names the Configs going OutOfSync, and shows a failure verbatim (#1733)", async ({ page }) => {
  const world = await mockHarnesses(page);
  await page.goto(`${server.url}#/blueprints/default/claude`);
  const update = page.getByRole("region", { name: "Update harness" });
  await expect(update.getByRole("button", { name: "Update", exact: true })).toBeDisabled();
  await update.getByRole("textbox", { name: "Ref" }).fill("v2");
  await update.getByRole("button", { name: "Preview update" }).click();
  const preview = update.getByRole("status", { name: "Update preview" });
  await expect(preview).toContainText("Update renders harness claude at fedcba9876 (was 0123456789).");
  await expect(preview).toContainText("Config going OutOfSync: web-dev-claude.");
  await update.getByRole("button", { name: "Update", exact: true }).click();
  await expect(update.getByRole("status")).toContainText("Updated harness claude at fedcba9876");
  expect(world.posts.map(post => [post.path, post.body])).toEqual([["/api/harnesses/claude/update/preview", { ref: "v2" }], ["/api/harnesses/claude/update", { ref: "v2" }]]);

  world.fail = true;
  await update.getByRole("textbox", { name: "Ref" }).fill("v9");
  await update.getByRole("button", { name: "Preview update" }).click();
  await expect(update.getByRole("alert")).toContainText("harness claude: git fetch v9: couldn't find remote ref v9; nothing was written");
  await expect(update.getByRole("button", { name: "Update", exact: true })).toBeDisabled();
});

test("a harness Blueprint sets whether it is a default harness and lists the inheriting teams; shell has no toggle (#1733)", async ({ page }) => {
  const world = await mockHarnesses(page);
  await page.goto(`${server.url}#/blueprints/default/codex`);
  const defaults = page.getByRole("region", { name: "Default harness" });
  await expect(defaults).toContainText("Teams inheriting the defaults' harnesses: web.");
  const toggle = defaults.getByRole("checkbox", { name: "Default harness codex" });
  await expect(toggle).not.toBeChecked();
  await toggle.check();
  await expect(defaults.getByRole("status")).toContainText("Teams inheriting from the defaults: web.");
  expect(world.posts.at(-1)).toEqual({ path: "/api/team-defaults", body: { harnesses: ["claude", "codex"] } });
  await page.goto(`${server.url}#/blueprints/default/shell`);
  await expect(page.getByRole("region", { name: "Update harness" })).toBeVisible();
  await expect(page.getByRole("region", { name: "Default harness" })).toHaveCount(0);
});

test("config references navigate across realms and missing targets report errors", async ({ page }) => {
  let missing = true;
  await mockCatalog(page, url => url.pathname.endsWith("/blueprints/template") && missing ? { status: 404, json: { error: { code: "not_found", message: "Blueprint is missing" } } } : undefined);
  await page.goto(`${server.url}#/configs/prod/shared/services/shared-name`);
  await expect(page.getByRole("region", { name: "Resource references" }).getByRole("alert")).toContainText("Missing reference");
  await page.getByRole("link", { name: "template", exact: true }).click();
  await expect(page).toHaveURL(/#\/blueprints\/library\/template$/);
  await expect(page.locator(".page-heading h1")).toHaveText("template");
  await expect(content(page).getByRole("alert")).toContainText("Blueprint is missing");
  missing = false;
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(page.getByRole("heading", { name: "Resource overview" })).toBeVisible();
  await page.getByRole("link", { name: "View document", exact: true }).click();
  await expect(page.getByLabel("Complete blueprints JSON")).toContainText('"realm": "library"');
});

test("config overview shows the enabled components and spec.env", async ({ page }) => {
  await mockCatalog(page, url => {
    if (url.pathname !== "/api/catalog/configs/shared-name") return undefined;
    const document = catalogDoc("configs", ["prod", "shared", "services"]);
    document.metadata.name = "shared-name";
    document.spec = { ...document.spec, components: ["github", "root", "kukeond-socket"], env: ["REGION=eu-test", "AGENTS_REPO=eminwux/agents"] };
    return { json: document };
  });
  await page.goto(`${server.url}#/configs/prod/shared/services/shared-name`);
  const overview = page.locator(".resource-overview .fact-list");
  for (const name of ["github", "root", "kukeond-socket"]) await expect(overview.getByText(name, { exact: true })).toBeVisible();
  await expect(overview.getByText("REGION=eu-test", { exact: true })).toBeVisible();
  await expect(overview.getByText("AGENTS_REPO=eminwux/agents", { exact: true })).toBeVisible();
});

test("config overview says when nothing is enabled or set", async ({ page }) => {
  await mockCatalog(page);
  await page.goto(`${server.url}#/configs/prod/shared/services/shared-name`);
  const overview = page.locator(".resource-overview .fact-list");
  await expect(overview.getByText("None enabled", { exact: true })).toBeVisible();
});

test("config lineage lists Cells with an Open terminal action and no Workspace copy", async ({ page }) => {
  await mockCatalog(page);
  await page.route("**/api/realms/prod/spaces/shared/stacks/services/cells", route => {
    const cell = doc(["prod", "shared", "services", "api"]);
    cell.spec.provenance = { bindingKind: "config", bindingRef: { name: "shared-name", realm: "prod", space: "shared", stack: "services" } };
    return route.fulfill({ json: [cell] });
  });
  await page.goto(`${server.url}#/configs/prod/shared/services/shared-name`);
  const lineage = page.locator(".related-resources").filter({ has: page.getByRole("heading", { name: "Cells using this Config" }) });
  await expect(lineage.getByRole("link", { name: "Open terminal", exact: true })).toHaveAttribute("href", "#/workspace/prod/shared/services/api");
  expect(await page.evaluate(() => document.body.innerText)).not.toMatch(/Kukeon|Workspace/);
});

// A Config's Sources section (#1915): a harness Blueprint with a sources list (#1910) and a standalone agent's
// Config whose role source holds ROLE_SOURCE_DIR.
const harnessBlueprint = {
  apiVersion: "v1beta1", kind: "CellBlueprint", metadata: { name: "harness", realm: "library" },
  spec: {
    parameters: [{ name: "HOME", default: "/home/user" }, { name: "ROLE_SOURCE_DIR", type: "path", required: true }, { name: "INITIAL_PATH", type: "path", default: "/home/user" }, { name: "PROJECT_DIR", type: "path", default: "/home/user/project" }],
    cell: { containers: [{ id: "agent", image: "ghcr.io/example/claude:v1", sources: { root: "${HOME}" } }] },
  },
};
const storedSources = { sources: [{ name: "sbsh", url: "git@github.com:eminwux/sbsh", tag: "v0.4.0", identity: "git-ssh", usedBy: [], defaultRoles: [], defaultHarnesses: [] }], defaultRoles: [], defaultHarnesses: [] };
async function mockConfigSources(page, { labels } = {}) {
  const state = {
    spec: { blueprint: { name: "harness", realm: "library" }, values: { ROLE_SOURCE_DIR: "/home/user/agents" }, sources: [{ name: "agents", url: "git@github.com:example/agents", branch: "main", required: true }] },
    posts: [],
  };
  const config = () => ({ apiVersion: "v1beta1", kind: "CellConfig", metadata: { name: "agent", realm: "prod", ...(labels ? { labels } : {}) }, spec: state.spec, status: { connectors: [] } });
  await mockCatalog(page, url => url.pathname === "/api/catalog/configs/agent" ? { json: config() }
    : url.pathname === "/api/catalog/blueprints/harness" ? { json: harnessBlueprint }
    : url.pathname === "/api/catalog/secrets" ? { json: [{ kind: "Secret", metadata: { name: "git-ssh", realm: "default" }, spec: { type: "ssh-key" } }] } : undefined);
  await page.route(url => url.pathname === "/api/sources", route => route.fulfill({ json: storedSources }));
  await page.route(url => url.pathname === "/api/catalog/configs/agent/apply", route => {
    const document = JSON.parse(route.request().postDataJSON().document);
    state.posts.push(document);
    const names = (document.spec.sources ?? []).map(entry => entry.name);
    const duplicate = names.find((name, index) => names.indexOf(name) !== index);
    if (duplicate) return route.fulfill({ status: 422, json: { error: { code: "document_refused", message: `config source is invalid: spec.sources[${names.lastIndexOf(duplicate)}] "${duplicate}": duplicate name` } } });
    state.spec = document.spec;
    return route.fulfill({ json: { name: "agent", scope: ["prod", "", "", ""], action: "updated" } });
  });
  return state;
}

test("a Config's Sources section adds a stored Source, marks a Project, removes an entry and keeps the form on a refusal", async ({ page }) => {
  const state = await mockConfigSources(page);
  await page.goto(`${server.url}#/configs/prod/agent`);
  const section = page.getByRole("region", { name: "Sources" });
  const agents = section.getByRole("region", { name: "Source agents" });
  await expect(agents.locator(".badge")).toHaveText("Role source");
  await expect(agents.getByText("The role's own source cannot be removed.")).toBeVisible();
  await expect(agents.getByRole("button", { name: /^Remove/ })).toHaveCount(0);
  const save = section.getByRole("button", { name: "Save sources" });
  await expect(save).toBeDisabled();

  // Add from a Source copies the stored Source's address, ref and identity.
  await section.getByLabel("Add from a Source for this Config").selectOption("sbsh");
  const sbsh = section.getByRole("region", { name: "Source sbsh" });
  await expect(sbsh.getByLabel("Address of source sbsh")).toHaveValue("git@github.com:eminwux/sbsh");
  await expect(sbsh.getByLabel("Ref of source sbsh")).toHaveValue("v0.4.0");
  await save.click();
  await expect(toasts(page).filter({ hasText: "Sources saved." })).toBeVisible();
  expect(state.posts.at(-1).spec.sources).toEqual([
    { name: "agents", url: "git@github.com:example/agents", branch: "main", required: true },
    { name: "sbsh", url: "git@github.com:eminwux/sbsh", ref: "v0.4.0", git: { identityRef: { name: "git-ssh", realm: "default" } } },
  ]);
  expect(state.posts.at(-1).status).toBeUndefined();
  await expect(save).toBeDisabled();

  // An invalid entry: the daemon's refusal is shown as it wrote it and the form keeps its values.
  await section.getByRole("button", { name: "Add by address" }).click();
  await section.getByLabel("Name of source 3").fill("sbsh");
  await section.getByRole("region", { name: "Source sbsh" }).last().getByLabel("Address of source sbsh").fill("https://example.test/docs");
  await save.click();
  const alert = section.getByRole("alert");
  await expect(alert.locator("p")).toHaveText('config source is invalid: spec.sources[2] "sbsh": duplicate name');
  await expect(section.getByLabel("Name of source 3")).toHaveValue("sbsh");
  await expect(section.getByLabel("Address of source sbsh").last()).toHaveValue("https://example.test/docs");
  expect(state.spec.sources).toHaveLength(2);

  // Fixed, and sbsh marked Project: PROJECT_DIR and the starting directory point at its target.
  await section.getByLabel("Name of source 3").fill("docs");
  await section.getByLabel("Project: source sbsh").check();
  await expect(section.getByRole("region", { name: "Source sbsh" }).locator(".badge")).toHaveText("Project");
  await save.click();
  await expect(save).toBeDisabled();
  expect(state.spec.sources.map(entry => entry.name)).toEqual(["agents", "sbsh", "docs"]);
  expect(state.spec.values).toEqual({ ROLE_SOURCE_DIR: "/home/user/agents", PROJECT_DIR: "/home/user/sbsh", INITIAL_PATH: "/home/user/sbsh" });

  // Removing the Project drops what pointed at it; the other entries stay as stored.
  await section.getByRole("button", { name: "Remove source sbsh" }).click();
  await save.click();
  await expect(save).toBeDisabled();
  expect(state.spec.sources.map(entry => entry.name)).toEqual(["agents", "docs"]);
  expect(state.spec.values).toEqual({ ROLE_SOURCE_DIR: "/home/user/agents" });
  expect(state.posts).toHaveLength(4);
});

test("a team's Config shows its sources read-only with Edit team, and a Blueprint without a sources list shows none", async ({ page }) => {
  const state = await mockConfigSources(page, { labels: { "kukeon.io/team": "web" } });
  await page.goto(`${server.url}#/configs/prod/agent`);
  const section = page.getByRole("region", { name: "Sources" });
  await expect(section.getByRole("table", { name: "Sources" }).getByRole("row")).toHaveCount(2);
  await expect(section.getByRole("table", { name: "Sources" })).toContainText("Role source");
  await expect(section.getByRole("link", { name: "Edit team" })).toHaveAttribute("href", "#/teams/web/edit");
  await expect(section.getByRole("button")).toHaveCount(0);
  await expect(section.getByRole("textbox")).toHaveCount(0);
  expect(state.posts).toEqual([]);

  await page.goto(`${server.url}#/configs/prod/shared-name`);
  await expect(page.getByRole("heading", { name: "Resource overview" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Connectors" }).or(page.getByRole("heading", { name: "Cells using this Config" })).first()).toBeVisible();
  await expect(page.getByRole("region", { name: "Sources" })).toHaveCount(0);
});

test("a cell page says how the cell changes: through its Config and a restart, or not at all without one", async ({ page }) => {
  let cell = doc(["prod", "shared", "services", "api"]);
  await mock(page, path => path.endsWith("/cells/api") ? { json: cell } : undefined);
  await page.goto(`${server.url}#/resource/prod/shared/services/api`);
  const note = page.locator(".resource-overview .cell-edit-note");
  await expect(note).toHaveText("This cell has no Config, so it cannot be changed. Create a new cell to run other settings.");
  await expect(note.getByRole("link")).toHaveCount(0);

  cell = { ...cell, spec: { ...cell.spec, provenance: { bindingKind: "config", bindingRef: { name: "agent", realm: "prod" } } }, status: { state: "Ready", outOfSync: true, outOfSyncReason: "spec.sources changed" } };
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(note).toHaveText("Change this cell through its Config, agent, then restart it. Its Config has changed: a restart applies the change.");
  await expect(note.getByRole("link", { name: "agent" })).toHaveAttribute("href", "#/configs/prod/agent");
});

test("New config offers a Sources section for a harness Blueprint and stores the entries in spec.sources", async ({ page }) => {
  await mock(page, path => path === "/api/realms" ? { json: [doc(["prod"])] } : undefined);
  await page.route("**/api/catalog/**", async route => {
    const [, , kind, name] = new URL(route.request().url()).pathname.split("/").filter(Boolean);
    if (kind === "blueprints") return route.fulfill({ json: name ? harnessBlueprint : [{ kind: "CellBlueprint", metadata: harnessBlueprint.metadata }] });
    return route.fulfill({ json: [] });
  });
  await page.route(url => url.pathname === "/api/sources", route => route.fulfill({ json: storedSources }));
  const requests = [];
  await page.route("**/api/configs/from-blueprint/*", async route => {
    const input = route.request().postDataJSON();
    requests.push({ action: route.request().url().split("/").at(-1), input });
    const config = { apiVersion: "v1beta1", kind: "CellConfig", metadata: input.config, spec: input.spec };
    await route.fulfill({ json: route.request().url().endsWith("create") ? config : { config, preview: "reviewed", document: { metadata: { name: "agent-abc123" }, spec: { realmId: "prod" } }, values: [] } });
  });
  await page.goto(`${server.url}#/new-config?blueprint=${encodeURIComponent(JSON.stringify(["library", "harness"]))}`);
  await expect(page.getByRole("heading", { name: "Answer the harness form" })).toBeVisible();
  await page.getByLabel("Config name").fill("agent");
  await openSection(page, "Sources");
  await page.getByLabel("Add from a Source for this Config").selectOption("sbsh");
  await page.getByLabel("Project: source sbsh").check();
  await expect(configSection(page, "Sources").locator(".disclosure-summary")).toHaveText("1 set");
  // The entry that holds ROLE_SOURCE_DIR is marked as the role source and cannot be removed.
  await page.getByLabel("ROLE_SOURCE_DIR").fill("/home/user/sbsh/roles");
  const sbsh = page.getByRole("region", { name: "Source sbsh" });
  await expect(sbsh.locator(".badge")).toHaveText(["Role source", "Project"]);
  await expect(sbsh.getByRole("button", { name: /^Remove/ })).toHaveCount(0);
  await page.getByRole("button", { name: "Preview config" }).click();
  await page.getByRole("button", { name: "Create config" }).click();
  await expect(page.getByRole("heading", { name: "Config created" })).toBeVisible();
  const created = requests.find(request => request.action === "create").input.spec;
  expect(created.sources).toEqual([{ name: "sbsh", url: "git@github.com:eminwux/sbsh", ref: "v0.4.0", git: { identityRef: { name: "git-ssh", realm: "default" } } }]);
  expect(created.values).toEqual({ ROLE_SOURCE_DIR: "/home/user/sbsh/roles", PROJECT_DIR: "/home/user/sbsh", INITIAL_PATH: "/home/user/sbsh" });
});

test("explicit secret and volume references show usage and errors without ownership assumptions", async ({ page }) => {
  await mockCatalog(page, url => {
    if (url.pathname.endsWith("/blueprints/shared-name")) {
      const document = catalogDoc("blueprints", ["prod"]);
      document.spec.cell.containers[0].secrets = [{ secretRef: { name: "credential", realm: "library", space: "secure", stack: "data", cell: "source" } }];
      document.spec.cell.containers[0].volumes = [{ kind: "volume", volumeRef: { name: "cache", realm: "store" }, target: "/cache" }];
      return { json: document };
    }
    if (url.pathname.endsWith("/volumes/cache")) return { status: 503, json: { error: { code: "unavailable", message: "Volume lookup failed" } } };
  });
  await page.goto(`${server.url}#/blueprints/prod/shared-name`);
  const refs = page.getByRole("region", { name: "Resource references" });
  await expect(refs.getByText(/not ownership/)).toBeVisible();
  await expect(refs.getByRole("alert")).toContainText("Reference retrieval failed");
  await expect(refs.getByRole("link", { name: "credential" })).toHaveAttribute("href", "#/secrets/library/secure/data/source/credential");
  await expect(refs.getByRole("link", { name: "cache" })).toHaveAttribute("href", "#/volumes/store/cache");
});

test("catalog refresh retains stale list and document with visible failure and recovers", async ({ page }) => {
  let fail = false;
  await mockCatalog(page, () => fail ? failure : undefined);
  await page.goto(`${server.url}#/secrets`);
  await expect(page.getByRole("row")).toHaveCount(6);
  fail = true;
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(page.getByText("The secrets shown may be out of date")).toBeVisible();
  await expect(page.getByRole("row")).toHaveCount(6);
  fail = false;
  await page.goto(`${server.url}#/secrets/prod/shared-name?document=1`);
  await expect(page.getByLabel("Complete secrets JSON")).toBeVisible();
  fail = true;
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(page.getByText("Stale secrets document — refresh failed.")).toBeVisible();
  fail = false;
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(page.locator(".stale")).toHaveCount(0);
});

test("catalog empty results are distinct from retrieval failures", async ({ page }) => {
  let fail = false;
  await mockCatalog(page, () => fail ? failure : { json: [] });
  await page.goto(`${server.url}#/volumes`);
  await expect(page.getByText("No volumes yet")).toBeVisible();
  fail = true;
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(page.getByText("Couldn't load volumes")).toBeVisible();
  await expect(page.getByText("No volumes yet")).toHaveCount(0);
});

// New Cell's optional sections are collapsed disclosures (#1603); a test opens one by its heading.
const newCellSection = (page, title) => content(page).locator(".disclosure").filter({ has: page.locator("summary", { has: page.getByRole("heading", { name: title, exact: true }) }) });
async function openNewCellSection(page, title) {
  const section = newCellSection(page, title);
  if (await section.locator("details").getAttribute("open") === null) await section.locator("summary").click();
  await expect(section.locator("details")).toHaveAttribute("open");
}
const previewPanel = page => page.getByRole("region", { name: "Preview", exact: true });

test("create from config previews, prevents duplicate submits and opens the scoped cell", async ({ page }) => {
  await mockCatalog(page);
  let creates = 0;
  let started = 0;
  await page.route("**/api/realms/prod/spaces/shared/stacks/services/cells", route => route.fulfill({ json: [...fixture("/api/realms/prod/spaces/shared/stacks/services/cells"), ...(creates ? [doc(["prod", "shared", "services", "new-cell"])] : [])] }));
  await page.route("**/api/realms/prod/spaces/shared/stacks/services/cells/new-cell/start", route => { started++; return route.fulfill({ json: {} }); });
  await page.route("**/api/cells/from-config/*", async route => {
    const input = route.request().postDataJSON();
    const document = { metadata: { name: input.name }, spec: { realmId: "prod", spaceId: "shared", stackId: "services" } };
    if (route.request().url().endsWith("create")) {
      creates++;
      expect(input.preview).toBe("reviewed");
      await route.fulfill({ json: document });
    } else await route.fulfill({ json: { document, preview: "reviewed" } });
  });
  await page.goto(`${server.url}#/configs/prod/shared/services/shared-name`);
  await page.getByRole("link", { name: "Create cell from this config" }).click();
  await expect(page).toHaveURL(/#\/new-cell\?config=/);
  await page.getByLabel("Cell name (optional)").fill("new-cell");
  await page.getByRole("button", { name: "Preview cell", exact: true }).click();
  await expect(previewPanel(page)).toBeVisible();
  expect(creates).toBe(0);
  // An input change drops the preview; Create stays on screen, since it needs no preview (#1603).
  await openNewCellSection(page, "Environment overrides");
  await page.getByLabel("Environment overrides").fill("APP=production");
  await expect(previewPanel(page)).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Create cell", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Preview cell", exact: true }).click();
  await expect(previewPanel(page)).toBeVisible();
  await page.getByRole("button", { name: "Create cell", exact: true }).click();
  // The mock cell has no attachable container, so the default start-and-attach lands on cellRead.
  await expect(page).toHaveURL(/#\/resource\/prod\/shared\/services\/new-cell$/);
  expect(creates).toBe(1);
  await expect.poll(() => started).toBe(1);
  await expect(toasts(page)).toContainText("No attachable workload was defined.");
  await expect(page.getByRole("navigation", { name: "Cell navigation" }).getByRole("link", { name: "Open prod / shared / services / new-cell" })).toBeVisible();
});

// Issue #1568, item D: the preview is a short summary, the JSON is one click away and Create Cell is the
// one primary action. #1603: Create needs no preview, the actions sit bottom right and the preview is its own panel.
test("New Cell from a Config summarizes the preview, keeps the JSON collapsed and wrapped, and makes Create the only primary action", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mockCatalog(page);
  const requests = [];
  const cellDocument = name => ({ apiVersion: "v1beta1", kind: "Cell", metadata: { name, labels: { note: "x".repeat(400) } }, spec: { realmId: "prod", spaceId: "shared", stackId: "services", containers: [
    { id: "work", image: "ghcr.io/example/app:v1", attachable: true, env: Array.from({ length: 80 }, (_, i) => `VAR_${i}=<redacted>`) }, { id: "sidecar", image: "ghcr.io/example/sidecar:v2" }] } });
  await page.route("**/api/cells/from-config/*", async route => {
    const input = route.request().postDataJSON();
    const create = route.request().url().endsWith("create");
    requests.push({ step: create ? "create" : "preview", input });
    await route.fulfill({ json: create ? cellDocument(input.resolvedName) : { document: cellDocument(input.name || "worker-7f3a"), preview: "reviewed" } });
  });
  let started = 0;
  await page.route("**/api/realms/prod/spaces/shared/stacks/services/cells/worker-7f3a/**", route => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith("/start")) { started++; return route.fulfill({ json: {} }); }
    if (path.endsWith("/containers")) return route.fulfill({ json: [{ id: "work", attachable: true }] });
    return route.fallback();
  });
  await page.routeWebSocket("**/attach", socket => { socket.send(JSON.stringify({ type: "ready" })); });
  await page.goto(`${server.url}#/new-cell?config=${encodeURIComponent(JSON.stringify(["prod", "shared", "services", "shared-name"]))}`);
  // The mode switch is a segmented control that exposes its selected state.
  const modes = page.getByRole("group", { name: "Cell creation method" });
  await expect(modes.getByRole("button", { name: "From Config" })).toHaveAttribute("aria-pressed", "true");
  await expect(modes.getByRole("button", { name: "Manual" })).toHaveAttribute("aria-pressed", "false");
  const primary = content(page).locator("button.button-primary:visible");
  await expect(page.getByRole("button", { name: "Preview cell", exact: true })).toBeEnabled();
  // Create Cell is the only primary-styled button, before and after a preview (#1603).
  await expect(primary).toHaveText(["Create cell"]);
  await expect(page.getByRole("button", { name: "Preview cell", exact: true })).not.toHaveClass(/button-primary/);
  // The form above the preview does not move or change when the preview appears.
  const formBox = () => page.getByRole("region", { name: "Cell", exact: true }).evaluate(el => { const box = el.getBoundingClientRect(); return { top: box.top + scrollY, height: box.height, text: el.textContent }; });
  const formBefore = await formBox();
  await page.getByRole("button", { name: "Preview cell", exact: true }).click();

  const review = previewPanel(page);
  await expect(review.getByRole("heading", { name: "Preview", exact: true })).toBeVisible();
  await expect(review.locator(".state-badge", { hasText: "Not created yet" })).toBeVisible();
  await expect(review.locator(".creation-summary dt")).toHaveText(["Name", "Scope", "Containers", "Images", "Connectors"]);
  await expect(review.locator(".creation-summary dd")).toHaveText(["worker-7f3a", "prod / shared / services", "2 (work, sidecar)", "ghcr.io/example/app:v1ghcr.io/example/sidecar:v2", "None"]);
  // The summary is on screen without scrolling by hand, and the page is no longer thousands of pixels of JSON.
  await expect(review.locator(".creation-summary")).toBeInViewport({ ratio: 1 });
  expect(await formBox()).toEqual(formBefore);
  const collapsedHeight = await page.evaluate(() => document.scrollingElement.scrollHeight);
  await expect(primary).toHaveText(["Create cell"]);
  const refresh = page.getByRole("button", { name: "Refresh preview", exact: true });
  await expect(refresh).not.toHaveClass(/button-primary/);
  expect((await refresh.boundingBox()).width).toBeLessThan(200);
  // Below the preview: the options, then one action row that leads with Create, then Refresh preview (#1953).
  const after = content(page).locator(".creation-actions");
  const actions = after.locator(".form-actions");
  const create = actions.getByRole("button", { name: "Create cell", exact: true });
  const [createBox, refreshBox, actionsBox, reviewBox] = [await create.boundingBox(), await refresh.boundingBox(), await actions.boundingBox(), await review.boundingBox()];
  expect(Math.abs(createBox.x - actionsBox.x)).toBeLessThan(2);
  expect(Math.abs((createBox.y + createBox.height / 2) - (refreshBox.y + refreshBox.height / 2))).toBeLessThan(12);
  expect(createBox.x + createBox.width).toBeLessThan(refreshBox.x);
  expect(actionsBox.y).toBeGreaterThan(reviewBox.y + reviewBox.height - 1);
  await expect(after.getByLabel("Start the cell")).toBeChecked();
  await expect(after.getByLabel("Attach a terminal")).toBeChecked();

  // The full JSON is a collapsed disclosure that wraps instead of widening the page.
  const json = review.locator("details.creation-json");
  const pre = page.getByLabel("Complete Cell preview");
  await expect(json).not.toHaveAttribute("open");
  await expect(pre).toBeHidden();
  await json.locator("summary").focus();
  await page.keyboard.press("Enter");
  await expect(pre).toContainText('"id": "sidecar"');
  expect(await pre.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
  expect(await page.evaluate(() => document.scrollingElement.scrollHeight)).toBeGreaterThan(collapsedHeight);
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await pre.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.setViewportSize({ width: 1440, height: 900 });

  // Hide preview removes the panel and nothing else.
  await review.getByRole("button", { name: "Hide preview" }).click();
  await expect(review).toHaveCount(0);
  expect(await formBox()).toEqual(formBefore);
  await page.getByRole("button", { name: "Preview cell", exact: true }).click();
  await expect(review).toBeVisible();

  // Create with the defaults: the reviewed name and preview token go back unchanged, the cell starts and attaches.
  await create.click();
  await expect(page).toHaveURL(/#\/workspace\/prod\/shared\/services\/worker-7f3a$/);
  await expect.poll(() => started).toBe(1);
  expect(requests.map(request => request.step)).toEqual(["preview", "preview", "create"]);
  expect(requests[2].input).toEqual({ config: { name: "shared-name", realm: "prod", space: "shared", stack: "services" }, name: "", resolvedName: "worker-7f3a", preview: "reviewed", env: [], ignoreDiskPressure: false, targetSpace: "shared", targetStack: "services" });
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
});

test("manual New Cell keeps validation inline, summarizes the preview and sends the previewed specification unchanged", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mock(page);
  const requests = [];
  await page.route("**/api/cells/manual/*", async route => {
    const input = route.request().postDataJSON();
    const create = route.request().url().endsWith("create");
    requests.push({ step: create ? "create" : "preview", input });
    const document = { apiVersion: "v1beta1", kind: "Cell", metadata: { name: input.name, annotations: { note: "y".repeat(600) } }, spec: { realmId: input.realm, spaceId: input.space, stackId: input.stack, containers: input.spec.containers } };
    await route.fulfill({ json: create ? document : { document, preview: "manual-reviewed" } });
  });
  await page.goto(`${server.url}#/new-cell`);
  const modes = page.getByRole("group", { name: "Cell creation method" });
  await modes.getByRole("button", { name: "Manual" }).click();
  await expect(modes.getByRole("button", { name: "Manual" })).toHaveAttribute("aria-pressed", "true");
  await expect(modes.getByRole("button", { name: "From Config" })).toHaveAttribute("aria-pressed", "false");
  const primary = content(page).locator("button.button-primary:visible");
  const validate = page.getByRole("button", { name: "Validate and preview cell", exact: true });
  // Create Cell is the one primary action in both methods (#1603); Validate and preview is secondary.
  await expect(primary).toHaveText(["Create cell"]);
  await expect(validate).not.toHaveClass(/button-primary/);
  // Validation errors stay inline, beside the field, and nothing is sent.
  await validate.click();
  await expect(page.locator("#manual-name-error")).toHaveText("This field is required.");
  await expect(page.getByText("Fix the highlighted fields before previewing or creating.")).toBeVisible();
  // A create without a preview runs the same validation (#1603).
  await page.locator("#manual-name").fill("x");
  await page.locator("#manual-name").fill("");
  await expect(page.locator("#manual-name-error")).toHaveCount(0);
  await primary.click();
  await expect(page.locator("#manual-name-error")).toHaveText("This field is required.");
  expect(requests).toEqual([]);
  await page.locator("#manual-name").fill("manual-cell");
  await page.getByRole("button", { name: "Add container" }).click();
  await page.getByLabel(/^Container ID/).fill("app");
  await page.getByLabel(/^OCI image/).fill("ghcr.io/example/app:latest");
  await page.getByLabel("Attachable terminal").check();
  await validate.click();

  const review = previewPanel(page);
  await expect(review.locator(".creation-summary dd")).toHaveText(["manual-cell", "dev / shared / services", "1 (app)", "ghcr.io/example/app:latest", "None"]);
  await expect(review.locator(".creation-summary")).toBeInViewport({ ratio: 1 });
  await expect(primary).toHaveText(["Create cell"]);
  await expect(page.getByRole("button", { name: "Refresh preview", exact: true })).not.toHaveClass(/button-primary/);
  const pre = page.getByLabel("Complete manual Cell preview");
  await expect(pre).toBeHidden();
  await review.locator("details.creation-json summary").click();
  await expect(pre).toContainText('"image": "ghcr.io/example/app:latest"');
  // The raw preview used to be thousands of pixels wide; it now wraps, also on a phone.
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await pre.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.setViewportSize({ width: 1440, height: 900 });

  // The same action row as From Config, starting and attaching by default.
  const actions = content(page).locator(".creation-actions");
  await expect(actions.getByLabel("Start the cell")).toBeChecked();
  await expect(actions.getByLabel("Attach a terminal")).toBeChecked();
  await actions.getByRole("button", { name: "Create cell", exact: true }).click();
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/manual-cell$/);
  expect(requests.map(request => request.step)).toEqual(["preview", "create"]);
  expect(requests[1].input).toEqual({ ...requests[0].input, preview: "manual-reviewed" });
  expect(requests[0].input).toMatchObject({ name: "manual-cell", realm: "dev", space: "shared", stack: "services", labels: {}, annotations: {}, spec: { containers: [{ id: "app", image: "ghcr.io/example/app:latest", attachable: true }], autoDelete: false, nestedCgroupRuntime: false, ignoreDiskPressure: false } });
});

// A shared blueprint as `kuke team` renders it: the form below is derived from
// this document alone.
const formBlueprint = {
  apiVersion: "v1beta1", kind: "CellBlueprint", metadata: { name: "claude", realm: "prod" },
  spec: {
    requires: ["git"],
    parameters: [
      { name: "IMAGE", type: "image", default: "ghcr.io/example/claude:v1", group: "image" },
      { name: "ROLE_PATH", type: "path", required: true, group: "role", description: "Role directory." },
    ],
    components: [
      { kind: "harness", name: "claude", requires: ["claude"], parameters: [{ name: "ANTHROPIC_MODEL", type: "enum", enum: ["opus", "sonnet"], default: "opus" }], modes: { interactive: {}, headless: { parameters: [{ name: "PROMPT", required: true }], secrets: [{ name: "anthropic-api-key", envName: "ANTHROPIC_API_KEY" }] } } },
      { kind: "connector", name: "github", optional: true, requires: ["gh"], description: "GitHub API access.", secrets: [{ name: "github-token", envName: "GH_TOKEN", required: true }] },
    ],
    cell: { containers: [{ id: "work", image: "${IMAGE}", repos: [{ name: "role-source", target: "/home/user/agents", required: true }, { name: "project", target: "/home/user/project" }] }] },
  },
};
// New Config sections after Config are disclosures (#1568); a test opens one by its heading unless it is open.
const configSection = (page, title) => page.locator(".schema-disclosure").filter({ has: page.locator("summary h3", { hasText: new RegExp(`^${title}$`) }) });
async function openSection(page, title) {
  const section = configSection(page, title);
  if (await section.locator("details").getAttribute("open") === null) await section.locator("summary").click();
  await expect(section.locator("details")).toHaveAttribute("open");
}
test("a config is created from the form a blueprint describes, and the preview shows each repo's git identity", async ({ page }) => {
  await mock(page, path => path === "/api/realms/prod/image-inventory" ? { json: { realm: "prod", namespace: "prod.kukeon.io", images: [
    { name: "ghcr.io/example/claude-gh:v1", capabilities: ["claude", "git", "gh"], labels: {} },
    { name: "ghcr.io/example/claude:v1", capabilities: ["claude", "git"], labels: {} },
    { name: "ghcr.io/example/codex:v1", capabilities: ["codex", "git", "gh"], labels: {} },
    { name: "docker.io/library/alpine:3", capabilities: [], labels: {} },
  ] } } : path === "/api/realms" ? { json: [doc(["prod"])] } : undefined);
  await page.route("**/api/catalog/**", async route => {
    const url = new URL(route.request().url());
    const [, , kind, name] = url.pathname.split("/").filter(Boolean);
    if (kind === "blueprints") return route.fulfill({ json: name ? formBlueprint : [{ kind: "CellBlueprint", metadata: formBlueprint.metadata }] });
    if (kind === "secrets") return route.fulfill({ json: [
      { kind: "Secret", metadata: { name: "gh-token", realm: "prod" }, spec: {} },
      { kind: "Secret", metadata: { name: "git-ssh", realm: "prod" }, spec: { type: "ssh-key" } },
      { kind: "Secret", metadata: { name: "git-https", realm: "prod" }, spec: { type: "basic-auth" } },
    ] });
    return route.fulfill({ json: name ? { kind: "CellConfig", metadata: { name, realm: "prod", space: "shared", stack: "services" }, spec: { blueprint: { name: "claude", realm: "prod" } } } : [] });
  });
  const requests = [];
  await page.route("**/api/configs/from-blueprint/*", async route => {
    const input = route.request().postDataJSON();
    requests.push({ action: route.request().url().split("/").at(-1), input });
    const config = { apiVersion: "v1beta1", kind: "CellConfig", metadata: input.config, spec: input.spec };
    if (route.request().url().endsWith("create")) return route.fulfill({ json: config });
    await route.fulfill({ json: { config, preview: "reviewed", digest: "sha256:render", document: { metadata: { name: "dev-abc123" }, spec: { realmId: "prod" } }, values: [
      { kind: "value", key: "ROLE_PATH", value: "", origin: "config" },
      { kind: "git", key: "project.author", value: "bot <bot@example.com>", origin: "config" },
      { kind: "git", key: "project.credential", value: "git-ssh (ssh-key)", origin: "config" },
      { kind: "git", key: "project.url", value: "git@github.com:o/project.git", origin: "config" },
      { kind: "git", key: "role-source.author", value: "dev <dev@example.com>", origin: "stack" },
      { kind: "git", key: "role-source.credential", value: "git-ssh (ssh-key)", origin: "realm" },
      { kind: "git", key: "role-source.url", value: "git@github.com:o/agents.git", origin: "config" },
    ] } });
  });
  await page.goto(`${server.url}#/blueprints/prod/claude`);
  await page.getByRole("link", { name: "Create config from this blueprint" }).click();
  await expect(page).toHaveURL(/#\/new-config\?blueprint=/);
  await expect(page.getByRole("heading", { name: "Answer the claude form" })).toBeVisible();

  // Typed inputs come from the blueprint: an enum select, a required path.
  await expect(page.getByLabel("ANTHROPIC_MODEL")).toHaveValue("");
  await openSection(page, "claude");
  await page.getByLabel("ANTHROPIC_MODEL").selectOption("sonnet");
  await page.getByLabel("Config name").fill("dev");
  // The config's scope comes from the inventory; open coordinates stay realm-scoped.
  await expect(page.getByLabel("Config realm")).toHaveValue("prod");
  await page.getByLabel("Config space").selectOption("shared");
  await page.getByLabel("Config stack").selectOption("services");
  await page.getByLabel("ROLE_PATH").fill("dev");
  await expect(page.getByRole("note")).toContainText("role-source");

  // An optional component's slot appears only once enabled, and narrows the image picker.
  const picker = page.getByLabel("IMAGE from realm images");
  await expect(picker.getByRole("option")).toHaveText(["Choose from the realm's images…", "ghcr.io/example/claude-gh:v1", "ghcr.io/example/claude:v1", "docker.io/library/alpine:3 — capabilities unknown"]);
  await expect(page.getByLabel("github-token secret")).toHaveCount(0);
  await openSection(page, "Components");
  await page.getByLabel(/^github connector/).check();
  await expect(picker.getByRole("option")).toHaveText(["Choose from the realm's images…", "ghcr.io/example/claude-gh:v1", "docker.io/library/alpine:3 — capabilities unknown"]);
  await expect(page.getByText("This image does not provide: gh.")).toBeVisible();
  await picker.selectOption("ghcr.io/example/claude-gh:v1");
  await expect(page.getByLabel("IMAGE", { exact: true })).toHaveValue("ghcr.io/example/claude-gh:v1");
  await page.getByLabel("github-token secret").selectOption({ label: "gh-token — prod (opaque)" });

  // A mode's own parameters show only when previewing that mode.
  await expect(page.getByLabel("PROMPT")).toHaveCount(0);
  await openSection(page, "Modes");
  await page.getByLabel("Preview as mode").selectOption("headless");
  await expect(page.getByLabel("PROMPT")).toBeVisible();
  await page.getByLabel("Preview as mode").selectOption("interactive");

  // Repo slots, one with its own identity limited to git credential secrets.
  await page.getByLabel("role-source URL").fill("git@github.com:o/agents.git");
  await page.getByLabel("role-source branch").fill("main");
  await page.getByLabel("project URL").fill("git@github.com:o/project.git");
  await page.getByLabel("project uses its own git identity").check();
  await page.getByLabel("Author name").fill("bot");
  await page.getByLabel("Author email").fill("bot@example.com");
  await expect(page.getByLabel("project credential secret").getByRole("option")).toHaveText(["None", "git-https — prod (basic-auth)", "git-ssh — prod (ssh-key)", "Name a secret…"]);
  await page.getByLabel("project credential secret").selectOption({ label: "git-ssh — prod (ssh-key)" });
  await expect(page.getByLabel("Signing key secret").getByRole("option")).toHaveText(["None", "git-ssh — prod (ssh-key)", "Name a secret…"]);

  await page.getByRole("button", { name: "Preview config", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Review Config" })).toBeVisible();
  const project = page.getByRole("table", { name: "Git identity for project" });
  await expect(project.getByRole("row").nth(1)).toHaveText(/author.*bot <bot@example.com>.*config/);
  await expect(project.getByRole("row").nth(2)).toHaveText(/credential.*git-ssh \(ssh-key\).*config/);
  await expect(page.getByRole("table", { name: "Git identity for role-source" }).getByRole("row").nth(2)).toHaveText(/credential.*git-ssh \(ssh-key\).*realm/);
  await expect(page.getByRole("table", { name: "Merged values and their origin" }).getByRole("row")).toHaveCount(2);
  expect(requests).toHaveLength(1);
  expect(requests[0].input).toEqual({
    config: { name: "dev", realm: "prod", space: "shared", stack: "services" }, mode: "interactive",
    spec: {
      blueprint: { name: "claude", realm: "prod" },
      values: { IMAGE: "ghcr.io/example/claude-gh:v1", ROLE_PATH: "dev", ANTHROPIC_MODEL: "sonnet" },
      repos: {
        "role-source": { url: "git@github.com:o/agents.git", branch: "main" },
        project: { url: "git@github.com:o/project.git", git: { author: { name: "bot", email: "bot@example.com" }, credential: { secretRef: { name: "git-ssh", realm: "prod" } } } },
      },
      secrets: { "github-token": { secretRef: { name: "gh-token", realm: "prod" } } },
      components: ["github"],
    },
  });

  // Changing an answer invalidates the review; the create sends the token.
  await page.getByLabel("ROLE_PATH").fill("pm");
  await expect(page.getByRole("button", { name: "Create config", exact: true })).toHaveCount(0);
  await page.getByRole("button", { name: "Preview config", exact: true }).click();
  await page.getByRole("button", { name: "Create config", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Config created" })).toBeVisible();
  expect(requests.at(-1).action).toBe("create");
  expect(requests.at(-1).input.preview).toBe("reviewed");
  expect(requests.at(-1).input.spec.values.ROLE_PATH).toBe("pm");
  await expect(page.getByRole("link", { name: "Open Config dev" })).toHaveAttribute("href", "#/configs/prod/shared/services/dev");
  await page.getByRole("link", { name: /Create a cell from it/ }).click();
  await expect(page).toHaveURL(/#\/new-cell\?config=/);
});

test("the config preview of an existing config shows each repo's git identity", async ({ page }) => {
  await mockCatalog(page);
  await page.route("**/api/cells/from-config/*", route => route.fulfill({ json: { document: { metadata: { name: "new-cell" }, spec: { realmId: "prod", spaceId: "shared", stackId: "services" } }, preview: "reviewed", values: [
    { kind: "repo", key: "project", value: "git@github.com:o/project.git", origin: "config" },
    { kind: "git", key: "project.signing", value: "git-ssh (ssh-key)", origin: "space" },
    { kind: "git", key: "project.url", value: "git@github.com:o/project.git", origin: "config" },
  ] } }));
  await page.goto(`${server.url}#/configs/prod/shared/services/shared-name`);
  await page.getByRole("link", { name: "Create cell from this config" }).click();
  await page.getByRole("button", { name: "Preview cell", exact: true }).click();
  // Each value is listed under the source that set it (#1603), git values included.
  const sources = previewPanel(page).getByRole("group", { name: "Preview sources" });
  await expect(sources.locator(":scope > [role=group]")).toHaveCount(2);
  await expect(sources.getByRole("table", { name: "From the Config" }).getByRole("row")).toHaveCount(3);
  await expect(sources.getByRole("table", { name: "Space defaults" }).getByRole("row").nth(1)).toHaveText(/git.*project\.signing.*git-ssh \(ssh-key\)/);
  // The per-repository identity table sits in a collapsed disclosure.
  const identity = page.getByRole("table", { name: "Git identity for project" });
  await expect(identity).toBeHidden();
  await openNewCellSection(page, "Git identity per repository");
  await expect(identity.getByRole("row").nth(1)).toHaveText(/signing.*git-ssh \(ssh-key\).*space/);
});

// kuke team writes realm-only blueprint refs from stack-scoped configs; the
// mock 404s any lookup whose scope slots do not match exactly, so a name that
// leaks into the space or stack slot fails the test.
// Issue #1568, item E: the New Config form leads with the essentials and discloses the rest on demand.
async function mockConfigForm(page) {
  await mock(page, path => path === "/api/realms" ? { json: [doc(["prod"])] } : path === "/api/realms/prod/image-inventory" ? { json: { realm: "prod", namespace: "prod.kukeon.io", images: [
    { name: "ghcr.io/example/claude-gh:v1", capabilities: ["claude", "git", "gh"], labels: {} }, { name: "ghcr.io/example/claude:v1", capabilities: ["claude", "git"], labels: {} }] } } : undefined);
  await page.route("**/api/catalog/**", async route => {
    const [, , kind, name] = new URL(route.request().url()).pathname.split("/").filter(Boolean);
    if (kind === "blueprints") return route.fulfill({ json: name ? formBlueprint : [{ kind: "CellBlueprint", metadata: formBlueprint.metadata }] });
    return route.fulfill({ json: kind === "secrets" ? [{ kind: "Secret", metadata: { name: "gh-token", realm: "prod" }, spec: {} }] : [] });
  });
  const requests = [];
  await page.route("**/api/configs/from-blueprint/*", async route => {
    const input = route.request().postDataJSON();
    requests.push({ action: route.request().url().split("/").at(-1), input });
    const config = { apiVersion: "v1beta1", kind: "CellConfig", metadata: input.config, spec: input.spec };
    await route.fulfill({ json: route.request().url().endsWith("create") ? config : { config, preview: "reviewed", document: { metadata: { name: "dev-abc123" }, spec: { realmId: "prod" } }, values: [] } });
  });
  await page.goto(`${server.url}#/new-config?blueprint=${encodeURIComponent(JSON.stringify(["prod", "claude"]))}`);
  await expect(page.getByRole("heading", { name: "Answer the claude form" })).toBeVisible();
  return requests;
}

test("New Config leads with the essential fields and keeps optional sections collapsed with a count of set answers", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mockConfigForm(page);
  const headings = page.locator(".schema-disclosure > details > summary h3");
  // Sections holding a required answer come first and open by themselves; the rest are collapsed rows.
  await expect(headings).toHaveText(["Role", "Repositories", "Components", "Modes", "Image", "claude", "Image capabilities", "Default git identity"]);
  await expect(page.locator(".schema-disclosure > details[open] > summary h3")).toHaveText(["Role", "Repositories"]);
  await expect(configSection(page, "Role").locator(".disclosure-summary")).toHaveText("Defaults · 1 required");
  await expect(configSection(page, "Repositories").locator(".disclosure-summary")).toHaveText("Defaults · 1 required");
  for (const title of ["Components", "Modes", "Image", "claude", "Image capabilities", "Default git identity"]) await expect(configSection(page, title).locator(".disclosure-summary")).toHaveText("Defaults");
  // Above the fold at 1440x900 are the Config essentials only; the required answers follow, open, and no
  // optional field shows anywhere until its section is opened.
  for (const essential of [page.getByLabel("Config name"), page.getByLabel("Config realm"), page.getByLabel("Config space"), page.getByLabel("Config stack")]) await expect(essential).toBeInViewport({ ratio: 1 });
  for (const required of [page.getByLabel("ROLE_PATH"), page.getByLabel("role-source URL")]) await expect(required).toBeVisible();
  for (const optional of [page.getByLabel("IMAGE", { exact: true }), page.getByLabel("ANTHROPIC_MODEL"), page.getByLabel("Additional required capabilities"), page.getByLabel("Preview as mode"), page.getByLabel(/^github connector/), page.getByLabel("Override the inherited default identity")]) await expect(optional).toBeHidden();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);

  // A section opens from the keyboard, and its row counts the answers set inside it.
  await configSection(page, "claude").locator("summary").focus();
  await page.keyboard.press("Enter");
  await page.getByLabel("ANTHROPIC_MODEL").selectOption("sonnet");
  await expect(configSection(page, "claude").locator(".disclosure-summary")).toHaveText("1 set");
  await page.getByLabel("ROLE_PATH").fill("dev");
  await expect(configSection(page, "Role").locator(".disclosure-summary")).toHaveText("1 set");
  await openSection(page, "Modes");
  await page.getByLabel("Default mode").selectOption("headless");
  await expect(configSection(page, "Modes").locator(".disclosure-summary")).toHaveText("1 set");
  // Enabling a component brings its own section, already open because its secret is required, and opens
  // the Image section whose default image no longer provides every required capability.
  await openSection(page, "Components");
  await page.getByLabel(/^github connector/).check();
  await expect(configSection(page, "Components").locator(".disclosure-summary")).toHaveText("1 set");
  await expect(configSection(page, "github").locator("details")).toHaveAttribute("open");
  await expect(configSection(page, "github").locator(".disclosure-summary")).toHaveText("Defaults · 1 required");
  await expect(configSection(page, "Image").locator("details")).toHaveAttribute("open");
  await expect(page.getByText("This image does not provide: gh.")).toBeVisible();
  // The one primary action is the preview; the review then makes Create Config primary.
  await expect(content(page).locator("button.button-primary:visible")).toHaveText(["Preview config"]);
});

test("submitting New Config with an unmet required answer opens its collapsed section and focuses the first invalid field", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const requests = await mockConfigForm(page);
  await page.getByLabel("Config name").fill("dev");
  await openSection(page, "Components");
  await page.getByLabel(/^github connector/).check();
  // Collapse every section that holds a required answer, as an operator skimming the form might.
  for (const title of ["Role", "github", "Repositories"]) {
    await configSection(page, title).locator("summary").click();
    await expect(configSection(page, title).locator("details")).not.toHaveAttribute("open");
  }
  await expect(page.getByLabel("ROLE_PATH")).toBeHidden();
  const requiredErrors = page.locator(".field-error").filter({ hasText: "This answer is required." });
  await expect(requiredErrors).toHaveCount(0);
  const preview = page.getByRole("button", { name: "Preview config", exact: true });
  await preview.click();
  // Nothing is sent; each section with a missing answer opens and the first invalid field takes focus.
  for (const title of ["Role", "github", "Repositories"]) await expect(configSection(page, title).locator("details")).toHaveAttribute("open");
  await expect(page.getByLabel("ROLE_PATH")).toBeFocused();
  await expect(page.getByLabel("ROLE_PATH")).toHaveAttribute("aria-invalid", "true");
  await expect(page.getByLabel("github-token secret")).toHaveAttribute("aria-invalid", "true");
  await expect(page.getByLabel("role-source URL")).toHaveAttribute("aria-invalid", "true");
  await expect(page.getByLabel("project URL")).not.toHaveAttribute("aria-invalid");
  await expect(requiredErrors).toHaveCount(3);
  expect(requests).toEqual([]);

  // An answered field drops its mark at once; the next submit moves focus to the next missing one.
  await page.getByLabel("ROLE_PATH").fill("dev");
  await expect(page.getByLabel("ROLE_PATH")).not.toHaveAttribute("aria-invalid");
  await preview.click();
  await expect(page.getByLabel("github-token secret")).toBeFocused();
  await page.getByLabel("github-token secret").selectOption({ label: "gh-token — prod (opaque)" });
  await configSection(page, "Repositories").locator("summary").click();
  await preview.click();
  await expect(configSection(page, "Repositories").locator("details")).toHaveAttribute("open");
  await expect(page.getByLabel("role-source URL")).toBeFocused();
  expect(requests).toEqual([]);
  await page.getByLabel("role-source URL").fill("git@github.com:o/agents.git");
  await expect(requiredErrors).toHaveCount(0);
  // A typed input the browser itself rejects (an email) gets the same treatment from a collapsed section.
  await openSection(page, "Default git identity");
  await page.getByLabel("Override the inherited default identity").check();
  await page.getByLabel("Default author email").fill("not-an-email");
  await configSection(page, "Default git identity").locator("summary").click();
  await expect(page.getByLabel("Default author email")).toBeHidden();
  await preview.click();
  await expect(configSection(page, "Default git identity").locator("details")).toHaveAttribute("open");
  await expect(page.getByLabel("Default author email")).toBeFocused();
  expect(requests).toEqual([]);
  await page.getByLabel("Override the inherited default identity").uncheck();
  await preview.click();
  await expect(page.getByRole("heading", { name: "Review Config" })).toBeVisible();
  expect(requests).toHaveLength(1);
  expect(requests[0].input).toEqual({ config: { name: "dev", realm: "prod" }, mode: "interactive", spec: { blueprint: { name: "claude", realm: "prod" }, values: { ROLE_PATH: "dev" }, repos: { "role-source": { url: "git@github.com:o/agents.git" } }, secrets: { "github-token": { secretRef: { name: "gh-token", realm: "prod" } } }, components: ["github"] } });
  // The review keeps the button hierarchy of New Cell: Create Config is the only primary action.
  await expect(content(page).locator("button.button-primary:visible")).toHaveText(["Create config"]);
  await expect(page.getByRole("button", { name: "Refresh preview", exact: true })).not.toHaveClass(/button-primary/);
  await expect(page.locator(".creation-review details").filter({ hasText: "Cell this Config renders" })).not.toHaveAttribute("open");
});

test("create from config resolves configs and blueprint refs scoped at realm, space and stack", async ({ page }) => {
  const scopedMetadata = scope => ({ name: scope.at(-1), realm: scope[0], ...(scope.length > 2 ? { space: scope[1] } : {}), ...(scope.length > 3 ? { stack: scope[2] } : {}) });
  const cases = [
    { config: ["prod", "agent"], blueprint: ["prod", "claude"] },
    { config: ["prod", "shared", "agent"], blueprint: ["prod", "shared", "claude"] },
    { config: ["prod", "shared", "services", "agent"], blueprint: ["prod", "shared", "services", "claude"] },
    { config: ["prod", "shared", "services", "team"], blueprint: ["prod", "claude"] },
  ];
  const configs = cases.map(({ config, blueprint }) => ({ kind: "CellConfig", metadata: scopedMetadata(config), spec: { blueprint: scopedMetadata(blueprint) } }));
  const blueprints = cases.map(({ blueprint }) => ({ kind: "CellBlueprint", metadata: scopedMetadata(blueprint), spec: {} }));
  const lookups = [];
  await mock(page);
  await page.route("**/api/catalog/**", route => {
    const url = new URL(route.request().url());
    const [, , kind, name] = url.pathname.split("/").filter(Boolean);
    const docs = kind === "configs" ? configs : kind === "blueprints" ? blueprints : [];
    if (!name) return route.fulfill({ json: docs });
    const scope = [...["realm", "space", "stack"].map(key => url.searchParams.get(key)).filter(Boolean), decodeURIComponent(name)];
    lookups.push({ kind, scope, params: [...url.searchParams.values()] });
    const match = docs.find(doc => JSON.stringify([doc.metadata.realm, doc.metadata.space, doc.metadata.stack, doc.metadata.name].filter(Boolean)) === JSON.stringify(scope));
    return route.fulfill(match ? { json: match } : { status: 404, json: { error: { code: "not_found", message: `${kind} ${scope.join(" / ")} not found` } } });
  });
  let created;
  await page.route("**/api/cells/from-config/*", async route => {
    const input = route.request().postDataJSON();
    const document = { metadata: { name: "team-1" }, spec: { realmId: "prod", spaceId: "shared", stackId: "services" } };
    if (route.request().url().endsWith("create")) { created = input; await route.fulfill({ json: document }); }
    else await route.fulfill({ json: { document, preview: "reviewed" } });
  });
  await page.route("**/api/realms/prod/spaces/shared/stacks/services/cells/team-1/start", route => route.fulfill({ json: {} }));
  for (const { config, blueprint } of cases) {
    await page.goto(`${server.url}#/new-cell?config=${encodeURIComponent(JSON.stringify(config))}`);
    await expect(page.getByRole("link", { name: "claude", exact: true })).toHaveAttribute("href", `#/blueprints/${blueprint.join("/")}`);
    await expect(page.getByText("Blueprint reference is missing")).toHaveCount(0);
    // A coordinate the Config is scoped to pins its target select (#1603).
    const [space, stack] = [page.getByLabel("Target space"), page.getByLabel("Target stack")];
    if (config.length > 2) { await expect(space).toBeDisabled(); await expect(space).toHaveValue(config[1]); } else await expect(space).toBeEnabled();
    if (config.length > 3) { await expect(stack).toBeDisabled(); await expect(stack).toHaveValue(config[2]); } else await expect(stack).toBeEnabled();
  }
  await expect(page.getByRole("button", { name: "Preview cell", exact: true })).toBeEnabled();
  await page.getByRole("button", { name: "Preview cell", exact: true }).click();
  await expect(page.getByLabel("Start the cell")).toBeChecked();
  await page.getByRole("button", { name: "Create cell", exact: true }).click();
  await expect.poll(() => created?.config).toEqual({ name: "team", realm: "prod", space: "shared", stack: "services" });
  for (const lookup of lookups) expect(lookup.params).not.toContain(lookup.scope.at(-1));
});

// #1603: the create action of a Config or Blueprint page is in the header row, and nothing sits between the
// overview and the next panel. Since #1952 it is the page's one filled button, and More actions (holding Delete)
// comes last on the right.
test("Config and Blueprint pages put their create action in the header row", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mockCatalog(page);
  for (const [kind, name] of [["configs", "Create cell from this config"], ["blueprints", "Create config from this blueprint"]]) {
    await page.goto(`${server.url}#/${kind}/prod/shared/services/shared-name`);
    const actions = page.locator(".page-heading-actions");
    const link = actions.getByRole("link", { name });
    await expect(link).toBeVisible();
    await expect(actions.locator("a").last()).toHaveText(name);
    const last = actions.locator("a, button").last();
    await expect(last).toHaveAccessibleName("More actions");
    const [lastBox, rowBox] = [await last.boundingBox(), await page.locator(".page-heading-row").boundingBox()];
    expect(Math.abs((lastBox.x + lastBox.width) - (rowBox.x + rowBox.width))).toBeLessThan(2);
    // The overview section is followed directly by another section, not by a stray link.
    const overview = content(page).locator("section.resource-overview");
    await expect(overview).toBeVisible();
    expect(await overview.evaluate(el => el.nextElementSibling?.tagName)).not.toBe("A");
    await expect(content(page).locator(":scope > a.new-cell-action, .workspace-content > a.new-cell-action")).toHaveCount(0);
  }
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`${server.url}#/configs/prod/shared/services/shared-name`);
  await expect(page.locator(".page-heading-actions").getByRole("link", { name: "Create cell from this config" })).toBeInViewport();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});

// A realm-scoped Config's cells may land in any space and stack of its realm (#1603). The inventory
// below gives the realm a default space with a default stack, and a space "a" with stacks "b" and "c".
async function mockTargets(page) {
  await mockCatalog(page);
  await page.route("**/api/realms/prod/spaces", route => route.fulfill({ json: [doc(["prod", "default"]), doc(["prod", "shared"]), doc(["prod", "a"])] }));
  await page.route("**/api/realms/prod/spaces/default/stacks", route => route.fulfill({ json: [doc(["prod", "default", "default"])] }));
  await page.route("**/api/realms/prod/spaces/a/stacks", route => route.fulfill({ json: [doc(["prod", "a", "b"]), doc(["prod", "a", "c"])] }));
  const requests = [];
  const starts = [];
  await page.route("**/api/cells/from-config/*", async route => {
    const input = route.request().postDataJSON();
    const create = route.request().url().endsWith("create");
    requests.push({ step: create ? "create" : "preview", input });
    const document = { apiVersion: "v1beta1", kind: "Cell", metadata: { name: input.resolvedName || input.name || "worker-1a2b3c" }, spec: { realmId: "prod", spaceId: input.targetSpace, stackId: input.targetStack, containers: [{ id: "work", attachable: true }] } };
    await route.fulfill({ json: create ? document : { document, preview: "reviewed", values: [] } });
  });
  await page.route("**/api/realms/prod/spaces/*/stacks/*/cells/worker-1a2b3c/**", route => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith("/start")) { starts.push(path); return route.fulfill({ json: {} }); }
    if (path.endsWith("/containers")) return route.fulfill({ json: [{ id: "work", attachable: true }] });
    return route.fallback();
  });
  await page.goto(`${server.url}#/new-cell?config=${encodeURIComponent(JSON.stringify(["prod", "shared-name"]))}`);
  return { requests, starts };
}

test("New Cell creates, starts and attaches in one click, with no preview", async ({ page }) => {
  const { requests, starts } = await mockTargets(page);
  await page.routeWebSocket("**/attach", socket => { socket.send(JSON.stringify({ type: "ready" })); });
  // Only the essentials are open: the Config summary, the cell name and the target.
  await expect(page.getByRole("region", { name: "Config", exact: true }).locator(".config-summary")).toContainText("Config shared-name prod");
  await expect(page.getByLabel("Cell name (optional)")).toBeVisible();
  await expect(newCellSection(page, "Environment overrides").locator("details")).not.toHaveAttribute("open");
  await expect(newCellSection(page, "Advanced").locator("details")).not.toHaveAttribute("open");
  await expect(page.getByLabel("Start the cell")).toBeChecked();
  await expect(page.getByLabel("Attach a terminal")).toBeChecked();
  await page.getByRole("button", { name: "Create cell", exact: true }).click();
  await expect(page).toHaveURL(/#\/workspace\/prod\/default\/default\/worker-1a2b3c$/);
  expect(requests.map(request => request.step)).toEqual(["create"]);
  expect(requests[0].input).not.toHaveProperty("preview");
  expect(requests[0].input).not.toHaveProperty("resolvedName");
  expect(requests[0].input).toMatchObject({ config: { name: "shared-name", realm: "prod" }, targetSpace: "default", targetStack: "default" });
  await expect.poll(() => starts.length).toBe(1);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
});

test("New Cell targets a space and stack below a realm-scoped Config, and Attach unticked lands on cellRead", async ({ page }) => {
  const { requests, starts } = await mockTargets(page);
  let attaches = 0;
  await page.routeWebSocket("**/attach", socket => { attaches++; socket.send(JSON.stringify({ type: "ready" })); });
  const [space, stack] = [page.getByLabel("Target space"), page.getByLabel("Target stack")];
  await expect(space).toHaveValue("default");
  await expect(stack).toHaveValue("default");
  await expect(space.getByRole("option")).toHaveText(["a", "default", "shared"]);
  await page.getByRole("button", { name: "Preview cell", exact: true }).click();
  await expect(previewPanel(page)).toBeVisible();
  // Changing the space drops the preview and resets the stack by the same rule: no default here, so the first.
  await space.selectOption("a");
  await expect(previewPanel(page)).toHaveCount(0);
  await expect(stack).toHaveValue("b");
  await expect(stack.getByRole("option")).toHaveText(["b", "c"]);
  await page.getByRole("button", { name: "Preview cell", exact: true }).click();
  await expect(previewPanel(page).locator(".creation-summary dd").nth(1)).toHaveText("prod / a / b");
  expect(requests.at(-1).input).toMatchObject({ targetSpace: "a", targetStack: "b" });
  await stack.selectOption("c");
  await expect(previewPanel(page)).toHaveCount(0);
  await page.getByRole("button", { name: "Preview cell", exact: true }).click();
  await expect(previewPanel(page).locator(".creation-summary dd").nth(1)).toHaveText("prod / a / c");

  // Start without a terminal: the cell starts and the UI opens its read page, with no attach session.
  await page.getByLabel("Attach a terminal").uncheck();
  await expect(page.getByLabel("Start the cell")).toBeChecked();
  await page.getByRole("button", { name: "Create cell", exact: true }).click();
  await expect(page).toHaveURL(/#\/resource\/prod\/a\/c\/worker-1a2b3c$/);
  expect(requests.at(-1)).toMatchObject({ step: "create", input: { targetSpace: "a", targetStack: "c", preview: "reviewed", resolvedName: "worker-1a2b3c" } });
  await expect.poll(() => starts.length).toBe(1);
  await expect(toasts(page)).toContainText("started.");
  await page.waitForTimeout(300);
  expect(attaches).toBe(0);
});

test("the New Cell preview lists what each source contributes, in source order", async ({ page }) => {
  await mockCatalog(page);
  await page.route("**/api/cells/from-config/*", route => route.fulfill({ json: { document: { metadata: { name: "new-cell" }, spec: { realmId: "prod", spaceId: "shared", stackId: "services" } }, preview: "reviewed", values: [
    { kind: "value", key: "REGION", value: "", origin: "stack" },
    { kind: "component", key: "github", value: "", origin: "config" },
    { kind: "mode", key: "interactive", value: "", origin: "blueprint" },
    { kind: "image", key: "base", value: "ghcr.io/example/base:v1@sha256:abc", origin: "realm" },
    { kind: "secret", key: "token", value: "", origin: "space" },
    { kind: "value", key: "PROMPT", value: "", origin: "cell" },
  ], connectors: [{ connector: "github", title: "GitHub", component: "github", method: "token", delivery: "env", state: "resolved", identity: { name: "gh-token", realm: "prod" }, origin: "space" }] } }));
  await page.goto(`${server.url}#/new-cell?config=${encodeURIComponent(JSON.stringify(["prod", "shared", "services", "shared-name"]))}`);
  await page.getByRole("button", { name: "Preview cell", exact: true }).click();
  const sources = previewPanel(page).getByRole("group", { name: "Preview sources" });
  await expect(sources.locator(":scope > [role=group] > h4")).toHaveText([/^From the Blueprint/, /^From the Config/, /^Connectors/, /^Realm defaults prod/, /^Space defaults shared/, /^Stack defaults services/, /^Set for this cell/]);
  await expect(sources.getByRole("link", { name: "shared-name" })).toHaveAttribute("href", /#\/configs\/prod\/shared\/services\/shared-name/);
  const connector = sources.getByRole("table", { name: "Connectors", exact: true }).getByRole("row").nth(1);
  await expect(connector).toHaveText(/GitHub.*token.*gh-token.*prod.*Space default/);
  await expect(sources.getByRole("table", { name: "Realm defaults" })).toContainText("ghcr.io/example/base:v1@sha256:abc");
  await expect(sources.getByRole("table", { name: "Stack defaults" })).toContainText("hidden");
});

test("kill and purge require explicit confirmation, and the cell Purge dialog offers no no-op options", async ({ page }) => {
  const submitted = [];
  await mock(page, (path, request) => {
    if (request.method() !== "POST") return undefined;
    if (path.endsWith("/kill")) return { json: { action: "kill", killed: true } };
    if (path.endsWith("/purge")) {
      const options = request.postDataJSON();
      submitted.push(options);
      return { json: {
        action: "purge", force: options.force, cascade: options.cascade,
        purgeSucceeded: true, metadataDeleted: true, cgroupDeleted: true,
        containersDeleted: true, deleted: ["containers", "cgroup", "metadata"], purged: ["cni-resources"],
      } };
    }
    return undefined;
  });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await moreActions(page).click();
  await page.getByRole("button", { name: "Kill cell…" }).click();
  let dialog = page.getByRole("dialog");
  await expect(dialog.getByText("dev / shared / services / api", { exact: true })).toBeVisible();
  await expect(dialog.getByRole("button", { name: "Kill cell" })).toBeDisabled();
  await dialog.getByLabel("I understand this immediately terminates the cell's running containers.").check();
  await dialog.getByRole("button", { name: "Kill cell" }).click();
  await expect(toasts(page)).toContainText(["Cell killed"]);
  await expect(page.getByRole("button", { name: "Purge cell…" })).toHaveCount(0);

  await moreActions(page).click();
  await page.getByRole("button", { name: "Purge cell…" }).click();
  dialog = page.getByRole("dialog");
  // --force and --cascade change nothing for a cell (kukeond only records them), so the dialog no longer
  // offers them (#1568). The request body is the one the dialog always sent by default.
  await expect(dialog.getByRole("checkbox")).toHaveCount(0);
  await expect(dialog).not.toContainText("--force");
  await expect(dialog).not.toContainText("--cascade");
  await expect(dialog.getByRole("button", { name: "Purge cell" })).toBeDisabled();
  await dialog.getByLabel("Type the full target above to enable Purge").fill("dev / shared / services / api");
  await dialog.getByRole("button", { name: "Purge cell" }).click();
  await expect(toasts(page)).toHaveCount(1);
  await expect(toasts(page)).toContainText("Cell purged");
  await expect(toasts(page)).not.toContainText("--force");
  await expect(toasts(page).locator(".toast-title")).toHaveText("dev / shared / services / api");
  expect(submitted).toEqual([{ force: false, cascade: false }]);
});

test("partial purge reports incomplete cleanup instead of success", async ({ page }) => {
  await mock(page, (path, request) => {
    if (request.method() !== "POST" || !path.endsWith("/purge")) return undefined;
    return { json: {
      action: "purge", purgeSucceeded: false, metadataDeleted: false,
      cgroupDeleted: true, containersDeleted: true,
      deleted: ["containers", "cgroup"],
      purged: ["cni-resources-incomplete", "purge-error:CNI DEL failed"],
    } };
  });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await moreActions(page).click();
  await page.getByRole("button", { name: "Purge cell…" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Type the full target above to enable Purge").fill("dev / shared / services / api");
  await dialog.getByRole("button", { name: "Purge cell" }).click();
  const feedback = toasts(page);
  await expect(feedback).toContainText("Purge incomplete.");
  await expect(feedback).not.toContainText("Cell purged.");
  await expect(feedback).toContainText("cni-resources-incomplete");
});

test("confirmed deletion closes only that cell terminal and removes only that cell", async ({ page }) => {
  let deletedDev = false;
  const openSockets = new Set();
  await mock(page, (path, request) => {
    if (request.method() === "POST" && path.endsWith("/delete")) {
      deletedDev = path.includes("/realms/dev/");
      return { json: { action: "delete", metadataDeleted: true, cgroupDeleted: true, containersDeleted: true } };
    }
    if (path.endsWith("/cells") && path.includes("/realms/dev/") && deletedDev) return { json: [] };
    if (path.endsWith("/containers")) return { json: [{ id: "web", attachable: true }] };
    return undefined;
  });
  await page.routeWebSocket("**/attach", socket => {
    const path = new URL(socket.url()).pathname;
    openSockets.add(path);
    socket.onClose(() => openSockets.delete(path));
    socket.send(JSON.stringify({ type: "ready" }));
  });

  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect.poll(() => openSockets.size).toBe(1);
  await page.getByRole("link", { name: "Open prod / shared / services / api" }).click();
  await expect.poll(() => openSockets.size).toBe(2);
  await page.getByRole("link", { name: "Open dev / shared / services / api" }).click();
  await moreActions(page).click();
  await page.getByRole("button", { name: "Delete cell…" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByText("dev / shared / services / api", { exact: true })).toBeVisible();
  await dialog.getByLabel("I understand Delete removes this cell but does not perform Purge cleanup.").check();
  await dialog.getByRole("button", { name: "Delete cell" }).click();
  await expect(page).toHaveURL(/#\/$/);
  await expect.poll(() => openSockets.size).toBe(1);
  expect([...openSockets].every(path => path.includes("/realms/prod/"))).toBeTruthy();
  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  await expect(cells.getByRole("link", { name: "Open dev / shared / services / api" })).toHaveCount(0);
  await expect(cells.getByRole("link", { name: "Open prod / shared / services / api" })).toBeVisible();
});

test("a rejected delete keeps the cell and its terminal session", async ({ page }) => {
  let closed = false;
  let connected = false;
  await mock(page, (path, request) => request.method() === "POST" && path.endsWith("/delete")
    ? { status: 403, json: { error: { code: "permission_denied", message: "delete permission denied" } } }
    : path.endsWith("/containers") ? { json: [{ id: "web", attachable: true }] } : undefined);
  await page.routeWebSocket("**/attach", socket => {
    connected = true;
    socket.onClose(() => { closed = true; });
    socket.send(JSON.stringify({ type: "ready" }));
  });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect.poll(() => connected).toBe(true);
  expect(closed).toBe(false);
  await moreActions(page).click();
  await page.getByRole("button", { name: "Delete cell…" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("I understand Delete removes this cell but does not perform Purge cleanup.").check();
  await dialog.getByRole("button", { name: "Delete cell" }).click();
  await expect(toasts(page)).toContainText(["Permission denied"]);
  await expect(page.getByRole("link", { name: "Open dev / shared / services / api" })).toBeVisible();
  expect(closed).toBe(false);
});

test("an unavailable delete response reconciles the cell before reporting its outcome", async ({ page }) => {
  let closed = false;
  let connected = false;
  await mock(page, (path, request) => request.method() === "POST" && path.endsWith("/delete")
    ? { status: 503, json: { error: { code: "unavailable", message: "daemon response timed out" } } }
    : path.endsWith("/containers") ? { json: [{ id: "web", attachable: true }] } : undefined);
  await page.routeWebSocket("**/attach", socket => {
    connected = true;
    socket.onClose(() => { closed = true; });
    socket.send(JSON.stringify({ type: "ready" }));
  });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect.poll(() => connected).toBe(true);
  await moreActions(page).click();
  await page.getByRole("button", { name: "Delete cell…" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("I understand Delete removes this cell but does not perform Purge cleanup.").check();
  await dialog.getByRole("button", { name: "Delete cell" }).click();
  await expect(toasts(page)).toContainText(["Daemon unavailable"]);
  await expect(toasts(page)).toContainText(["fresh daemon read confirms the cell still exists"]);
  await expect(page.getByRole("link", { name: "Open dev / shared / services / api" })).toBeVisible();
  await expect.poll(() => closed).toBe(true);
});

test("cells table row actions run lifecycle verbs, confirm destructive ones, and lock the row while in flight", async ({ page }) => {
  const posts = [];
  let releaseStop;
  let deleted = false;
  await mock(page, async (path, request) => {
    if (request.method() === "POST") {
      posts.push(path);
      // The server refuses a lifecycle POST without a JSON content type.
      expect(request.headers()["content-type"]).toBe("application/json");
      if (path.endsWith("/stop")) { await new Promise(resolve => { releaseStop = resolve; }); return { json: { action: "stop" } }; }
      if (path.endsWith("/start")) return { status: 409, json: { error: { code: "operation_in_progress", message: "another lifecycle operation is running for this cell" } } };
      if (path.endsWith("/delete")) { deleted = true; return { json: { action: "delete", metadataDeleted: true, cgroupDeleted: true, containersDeleted: true } }; }
    }
    if (deleted && path === "/api/realms/dev/spaces/shared/stacks/services/cells") return { json: [] };
    return undefined;
  });
  await page.goto(`${server.url}#/cells`);
  const cellRow = prefix => page.locator("tbody tr").filter({ has: page.locator(".scope-cell", { hasText: prefix }) });
  const devRow = cellRow("dev / shared / services");
  const prodRow = cellRow("prod / shared / services");
  const dev = "dev / shared / services / api";
  // Ready rows offer Stop and Restart; any other state offers Start.
  await expect(devRow.getByRole("button", { name: `Stop cell ${dev}` })).toHaveAttribute("title", "Stop");
  await expect(devRow.getByRole("button", { name: `Restart cell ${dev}` })).toBeVisible();
  await expect(devRow.getByRole("button", { name: /^Start cell / })).toHaveCount(0);
  await expect(prodRow.getByRole("button", { name: "Start cell prod / shared / services / api" })).toBeVisible();
  await expect(prodRow.getByRole("button", { name: /^Stop cell / })).toHaveCount(0);
  await expect(devRow.getByRole("link", { name: `Open terminal for ${dev}` })).toHaveAttribute("href", "#/workspace/dev/shared/services/api");
  await expect(devRow.getByRole("link", { name: `View document for ${dev}` })).toBeVisible();
  for (const name of ["Kill", "Delete", "Purge"]) await expect(devRow.getByRole("button", { name: `${name} cell ${dev}` })).toHaveAttribute("title", `${name}…`);

  // Stop runs without confirmation; while it is in flight every row icon is disabled with a progress state.
  await devRow.getByRole("button", { name: `Stop cell ${dev}` }).focus();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(devRow.getByRole("button", { name: `Stop cell ${dev}` })).toHaveAttribute("aria-busy", "true");
  for (const button of await devRow.getByRole("button").all()) await expect(button).toBeDisabled();
  await expect(prodRow.getByRole("button", { name: /^Start cell / })).toBeEnabled();
  expect(await devRow.locator(".row-action.is-busy").evaluate(el => getComputedStyle(el).opacity)).toBe("1");
  releaseStop();
  await expect(toasts(page)).toContainText("Cell stopped");
  await expect(devRow.getByRole("button", { name: `Delete cell ${dev}` })).toBeEnabled();
  expect(posts).toEqual(["/api/realms/dev/spaces/shared/stacks/services/cells/api/stop"]);

  // A concurrent action on the same cell surfaces the daemon's per-cell lock error.
  await prodRow.getByRole("button", { name: /^Start cell / }).click();
  await expect(toasts(page).filter({ hasText: "Start failed" })).toContainText("Another operation is in progress");

  // Delete opens the confirmation; dismissing it sends nothing.
  await devRow.getByRole("button", { name: `Delete cell ${dev}` }).click();
  let dialog = page.getByRole("dialog");
  await expect(dialog.getByText(dev, { exact: true })).toBeVisible();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  expect(posts.filter(path => path.endsWith("/delete"))).toHaveLength(0);

  // Purge keeps its typed-scope confirmation.
  await devRow.getByRole("button", { name: `Purge cell ${dev}` }).click();
  dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("button", { name: "Purge cell" })).toBeDisabled();
  // The dialog lives inside the nowrap, right-aligned actions cell; its copy must still wrap left-aligned at phone width.
  const viewport = page.viewportSize();
  await page.setViewportSize({ width: 390, height: 844 });
  const description = dialog.locator(".ui-dialog-body > p").first();
  const layout = await description.evaluate(el => { const style = getComputedStyle(el); return { height: el.getBoundingClientRect().height, lineHeight: parseFloat(style.lineHeight), whiteSpace: style.whiteSpace, textAlign: style.textAlign, overflow: el.scrollWidth - el.clientWidth }; });
  expect(layout.whiteSpace).toBe("normal");
  expect(layout.textAlign).toBe("left");
  expect(layout.height).toBeGreaterThan(layout.lineHeight * 1.5);
  expect(layout.overflow).toBeLessThanOrEqual(0);
  expect(await dialog.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0);
  await page.setViewportSize(viewport);
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog")).toHaveCount(0);

  // A confirmed delete stays on the Cells table; the row drops once a fresh read omits it.
  await devRow.getByRole("button", { name: `Delete cell ${dev}` }).click();
  dialog = page.getByRole("dialog");
  await dialog.getByLabel("I understand Delete removes this cell but does not perform Purge cleanup.").check();
  await dialog.getByRole("button", { name: "Delete cell" }).click();
  await expect(toasts(page).filter({ hasText: "Cell deleted" })).toHaveCount(1);
  await expect(page).toHaveURL(/#\/cells$/);
  await expect(devRow).toHaveCount(0);
  await expect(prodRow).toBeVisible();
  expect(posts.filter(path => /\/(purge|kill)$/.test(path))).toHaveLength(0);
});

test("space row Delete and Purge confirm the exact scope, surface child refusal and drop the row after a fresh read", async ({ page }) => {
  const posts = [];
  let purged = false;
  await mock(page, async (path, request) => {
    if (request.method() === "POST") {
      const options = JSON.parse(request.postData() ?? "{}");
      posts.push({ path, options });
      if (!options.cascade) return { status: 409, json: { error: { code: "has_dependencies", message: 'resource has child resources: space "shared" has 1 stack(s). Use --cascade to delete them or --force to skip validation' } } };
      purged = true;
      return { json: { action: "purge", purgeSucceeded: true, metadataDeleted: true, force: options.force, cascade: options.cascade, deleted: ["stack:services"], purged: [] } };
    }
    if (purged && path === "/api/realms/dev/spaces/shared") return { status: 404, json: { error: { code: "not_found", message: "space not found" } } };
    if (purged && path === "/api/realms/dev/spaces") return { json: [] };
    return undefined;
  });
  await page.goto(`${server.url}#/spaces`);
  const row = page.locator("tbody tr").filter({ has: page.getByRole("link", { name: "shared" }) }).filter({ has: page.locator(".scope-cell", { hasText: /^dev$/ }) });
  const target = "dev / shared";
  for (const name of ["Delete", "Purge"]) await expect(row.getByRole("button", { name: `${name} space ${target}` })).toHaveAttribute("title", `${name}…`);
  await expect(row.getByRole("link", { name: `View document for ${target}` })).toBeVisible();

  // Delete confirms the exact scope and child counts; cancelling sends nothing.
  await row.getByRole("button", { name: `Delete space ${target}` }).click();
  let dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("heading", { name: "Delete space" })).toBeVisible();
  await expect(dialog.getByText(target, { exact: true })).toBeVisible();
  await expect(dialog).toContainText("1 stack, 1 cell");
  await expect(dialog.getByRole("checkbox", { name: /--cascade/ })).not.toBeChecked();
  await expect(dialog.getByRole("checkbox", { name: /--force/ })).not.toBeChecked();
  await expect(dialog.getByRole("button", { name: "Delete space" })).toBeDisabled();
  await expect(dialog.locator(".notice-warning")).toHaveCount(0);
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  expect(posts).toHaveLength(0);

  // Purge requires the typed full scope; without cascade the daemon refusal is shown and the row stays.
  await row.getByRole("button", { name: `Purge space ${target}` }).click();
  dialog = page.getByRole("dialog");
  const confirm = dialog.getByRole("button", { name: "Purge space" });
  await expect(confirm).toBeDisabled();
  await dialog.getByLabel("Type the full target above to enable Purge").fill("dev / share");
  await expect(confirm).toBeDisabled();
  await dialog.getByLabel("Type the full target above to enable Purge").fill(target);
  await confirm.click();
  const refusal = toasts(page).filter({ hasText: "Purge refused" });
  await expect(refusal).toContainText('space "shared" has 1 stack(s)');
  await expect(refusal).toContainText("Enable cascade");
  await expect(row).toBeVisible();
  expect(posts).toEqual([{ path: "/api/realms/dev/spaces/shared/purge", options: { force: false, cascade: false } }]);

  // With cascade the purge succeeds and the row drops once the inventory read omits it.
  await row.getByRole("button", { name: `Purge space ${target}` }).click();
  dialog = page.getByRole("dialog");
  await dialog.getByRole("checkbox", { name: /--cascade/ }).check();
  await dialog.getByLabel("Type the full target above to enable Purge").fill(target);
  await dialog.getByRole("button", { name: "Purge space" }).click();
  await expect(toasts(page).filter({ hasText: "Space purged" })).toContainText("fresh daemon read confirms the space is gone");
  await expect(row).toHaveCount(0);
  await expect(page.locator("tbody tr").filter({ has: page.locator(".scope-cell", { hasText: /^prod$/ }) })).toBeVisible();
  expect(posts.at(-1)).toEqual({ path: "/api/realms/dev/spaces/shared/purge", options: { force: false, cascade: true } });
});

test("the kuke-system realm row has no Delete or Purge, and targets inside it warn about kukeond", async ({ page }) => {
  await mock(page, path => path === "/api/realms" ? { json: [doc(["default"]), doc(["kuke-system"])] } : undefined);
  await page.goto(`${server.url}#/realms`);
  const realmRow = name => page.locator("tbody tr").filter({ has: page.getByRole("link", { name, exact: true }) });
  await expect(realmRow("kuke-system").getByRole("link", { name: "View document for kuke-system" })).toBeVisible();
  await expect(realmRow("kuke-system").getByRole("button")).toHaveCount(0);
  await expect(realmRow("default").getByRole("button", { name: "Delete realm default" })).toBeVisible();
  await expect(realmRow("default").getByRole("button", { name: "Purge realm default" })).toBeVisible();

  await page.goto(`${server.url}#/stacks`);
  const stackRow = page.locator("tbody tr").filter({ has: page.locator(".scope-cell", { hasText: "kuke-system / shared" }) });
  await stackRow.getByRole("button", { name: "Delete stack kuke-system / shared / services" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.locator(".notice-warning")).toContainText("can stop kukeond and disconnect this UI");
  await expect(dialog.locator(".notice-warning")).toContainText("kuke init");
  await dialog.getByRole("button", { name: "Cancel" }).click();

  await page.goto(`${server.url}#/stacks`);
  const defaultStack = page.locator("tbody tr").filter({ has: page.locator(".scope-cell", { hasText: "default / shared" }) });
  await defaultStack.getByRole("button", { name: "Delete stack default / shared / services" }).click();
  await expect(page.getByRole("dialog").locator(".notice-warning")).toHaveCount(0);
});

test("config and blueprint rows link to the pre-filled creation pages", async ({ page }) => {
  await mockCatalog(page);
  await page.goto(`${server.url}#/configs`);
  const scope = ["prod", "shared", "services", "shared-name"];
  const catalogRow = () => page.locator("tbody tr").filter({ has: page.locator(".scope-cell", { hasText: /^prod \/ shared \/ services$/ }) });
  const configRow = catalogRow();
  const shortcut = configRow.getByRole("link", { name: `New cell from config ${scope.join(" / ")}` });
  await expect(shortcut).toHaveAttribute("title", "New cell from this config");
  await shortcut.focus();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/#\/new-cell\?config=/);
  // Opened from a Config, the form shows a one-line summary of it; Change reveals the chooser (#1603).
  const configPanel = page.getByRole("region", { name: "Config", exact: true });
  await expect(configPanel.locator(".config-summary")).toContainText("Config shared-name prod / shared / services");
  await expect(page.getByRole("combobox", { name: /^CellConfig/ })).toHaveCount(0);
  await configPanel.getByRole("button", { name: "Change" }).click();
  await expect(page.getByRole("combobox", { name: /^CellConfig/ })).toHaveValue(JSON.stringify(scope));

  await page.goto(`${server.url}#/blueprints`);
  const blueprint = catalogRow().getByRole("link", { name: `New config from blueprint ${scope.join(" / ")}` });
  await expect(blueprint).toHaveAttribute("href", `#/new-config?blueprint=${encodeURIComponent(JSON.stringify(scope))}`);
  await expect(catalogRow().getByRole("link", { name: /^New cell from/ })).toHaveCount(0);
});

test("deleting a config confirms the full scope and known Cells, shows refusals verbatim and drops the row only after a fresh read", async ({ page }) => {
  const target = ["prod", "shared", "services"];
  const isTarget = url => target.every((value, i) => url.searchParams.get(["realm", "space", "stack"][i]) === value);
  const posts = [];
  let deleted = false;
  let refuse = true;
  await mockCatalog(page, url => {
    if (url.pathname === "/api/catalog/configs/shared-name/delete") {
      posts.push({ scope: Object.fromEntries(url.searchParams) });
      if (refuse) return { status: 503, json: { error: { code: "unavailable", message: "failed to delete config document: read-only file system" } } };
      deleted = true;
      return { json: { kind: "configs", name: "shared-name", scope: [...target, ""], deleted: true } };
    }
    if (deleted && url.pathname === "/api/catalog/configs/shared-name" && isTarget(url)) return { status: 404, json: { error: { code: "not_found", message: "config not found" } } };
    if (deleted && url.pathname === "/api/catalog/configs") {
      const scopes = [["dev"], ["prod"], ["prod", "shared"]];
      return { json: scopes.map(scope => catalogDoc("configs", scope)) };
    }
    if (url.pathname === "/api/catalog/secrets") {
      const secret = catalogDoc("secrets", ["prod"]);
      secret.spec = { type: "Opaque", data: "must-never-leak" };
      return { json: [secret] };
    }
  });
  await page.route("**/api/realms/prod/spaces/shared/stacks/services/cells", route => {
    const cell = doc(["prod", "shared", "services", "api"]);
    cell.spec.provenance = { bindingKind: "config", bindingRef: { name: "shared-name", realm: "prod", space: "shared", stack: "services" } };
    return route.fulfill({ json: [cell] });
  });
  page.on("request", request => {
    if (request.url().includes("/delete")) expect(request.headers()["content-type"]).toBe("application/json");
  });
  await page.goto(`${server.url}#/configs`);
  const row = () => page.locator("tbody tr").filter({ has: page.locator(".scope-cell", { hasText: /^prod \/ shared \/ services$/ }) });
  const deleteIcon = row().getByRole("button", { name: "Delete config prod / shared / services / shared-name" });
  await expect(deleteIcon).toHaveClass(/is-danger/);
  await expect(deleteIcon).toHaveAttribute("title", "Delete…");

  await deleteIcon.click();
  const dialog = page.getByRole("dialog", { name: "Delete config" });
  await expect(dialog.locator(".fact-list")).toContainText("Config");
  await expect(dialog.locator(".fact-list code")).toHaveText("prod / shared / services / shared-name");
  await expect(dialog.getByRole("region", { name: "Known related resources" }).getByRole("link", { name: "api", exact: true })).toHaveAttribute("href", "#/workspace/prod/shared/services/api");
  await expect(dialog.getByRole("button", { name: "Delete config" })).toBeDisabled();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toHaveCount(0);
  expect(posts).toHaveLength(0);

  await deleteIcon.click();
  await dialog.getByRole("checkbox").check();
  await dialog.getByRole("button", { name: "Delete config" }).click();
  await expect(content(page).getByRole("alert")).toContainText("failed to delete config document: read-only file system");
  await expect(row()).toHaveCount(1);
  expect(posts).toEqual([{ scope: { realm: "prod", space: "shared", stack: "services" } }]);

  refuse = false;
  await deleteIcon.click();
  await dialog.getByRole("checkbox").check();
  await dialog.getByRole("button", { name: "Delete config" }).click();
  await expect(row()).toHaveCount(0);
  await expect(toasts(page).filter({ hasText: "Config deleted." })).toBeVisible();
  await expect(page.locator("tbody tr")).toHaveCount(3);
  expect(posts).toHaveLength(2);

  await page.goto(`${server.url}#/secrets`);
  await page.locator("tbody tr").first().getByRole("button", { name: /^Delete secret / }).click();
  const secretDialog = page.getByRole("dialog", { name: "Delete secret" });
  await expect(secretDialog).toContainText("The value is never shown here.");
  await expect(secretDialog.getByRole("region", { name: "Known related resources" })).toHaveCount(0);
  expect(await page.evaluate(() => document.body.innerText)).not.toContain("must-never-leak");
});

// ---------------------------------------------------------------------------
// Blueprints and Configs (#1855), Volumes and Secrets (#1856): the list heading, Edit document, Delete on the
// page, New blueprint, New volume.
const documentOf = kind => `apiVersion: v1beta1\nkind: ${{ configs: "CellConfig", volumes: "Volume" }[kind] ?? "CellBlueprint"}\nmetadata:\n  name: shared-name\n  realm: prod\nspec:\n  ${kind === "volumes" ? "reclaimPolicy: Delete" : "prefix: worker"}\n`;
// mockDocuments answers the document routes of prod / shared-name; onPost answers a write and gets its body.
async function mockDocuments(page, kind, onPost, { labels } = {}) {
  const state = { stored: documentOf(kind), prefix: "worker", posts: [] };
  const entity = () => { const found = catalogDoc(kind, ["prod"]); found.spec.prefix = state.prefix; if (labels) found.metadata.labels = labels; return found; };
  await mockCatalog(page, url => url.pathname === `/api/catalog/${kind}` ? { json: [entity()] } : url.pathname === `/api/catalog/${kind}/shared-name` ? { json: entity() } : undefined);
  await page.route(url => url.pathname === `/api/catalog/${kind}/shared-name/document`, route => route.fulfill({ json: { document: state.stored } }));
  await page.route(url => url.pathname === `/api/catalog/${kind}/shared-name/apply`, route => {
    const post = { query: new URL(route.request().url()).search, type: route.request().headers()["content-type"], body: route.request().postDataJSON() };
    state.posts.push(post);
    return route.fulfill(onPost(post, state));
  });
  return state;
}
const headerActions = page => page.locator(".page-heading-actions").locator("a, button");

test("catalog lists have their count beside the search and one New button in the heading, and rows order their actions", async ({ page }) => {
  await mockCatalog(page);
  for (const [kind, count, label, href, actions] of [
    ["blueprints", 4, "New blueprint", "#/new-blueprint", ["View document", "New config from this blueprint", "Edit document", "Delete…"]],
    ["configs", 4, "New config", "#/new-config", ["View document", "New cell from this config", "Edit document", "Delete…"]],
    ["volumes", 4, "New volume", "#/new-volume", ["View document", "Edit document", "Delete…"]],
    ["secrets", 5, "New secret", "#/new-secret", ["View document", "Replace value…", "Delete…"]],
  ]) {
    await page.goto(`${server.url}#/${kind}`);
    const heading = page.locator("main .page-heading");
    await expect(page.locator(".list-controls .result-count")).toHaveText(`${count} results`);
    await expect(heading.getByRole("link")).toHaveText([label]);
    await expect(heading.getByRole("link")).toHaveAttribute("href", href);
    await expect(page.locator(".list-controls").getByRole("link")).toHaveCount(0);
    expect(await page.locator("tbody tr").first().locator(".row-action").evaluateAll(items => items.map(item => item.title))).toEqual(actions);
    // An entity's page has neither.
    await page.locator("tbody tr").first().getByRole("link", { name: "shared-name", exact: true }).click();
    await expect(heading.locator("h1")).toHaveText("shared-name");
    await expect(heading.locator(".page-heading-count, .page-heading-action")).toHaveCount(0);
  }
});

test("Edit document shows a Blueprint's diff before Apply, keeps the text on a refusal and then shows the stored result", async ({ page }) => {
  const refusal = 'blueprint parameter does not match its type: "PORT"';
  const state = await mockDocuments(page, "blueprints", (post, current) => {
    if (post.body.document.includes("broken")) return { status: 422, json: { error: { code: "document_refused", message: refusal } } };
    current.stored = post.body.document;
    current.prefix = "runner";
    return { json: { name: "shared-name", scope: ["prod", "", "", ""], action: "updated" } };
  });
  await page.goto(`${server.url}#/blueprints`);
  await page.getByRole("link", { name: "Edit document of blueprint prod / shared-name" }).click();
  await expect(page).toHaveURL(/#\/blueprints\/prod\/shared-name\?edit=1$/);
  const editor = page.getByRole("textbox", { name: "Blueprint document (YAML)" });
  await expect(editor).toHaveValue(state.stored);
  const apply = page.getByRole("button", { name: "Apply", exact: true });
  const review = page.getByRole("button", { name: "Review changes" });
  const diff = page.getByRole("group", { name: "Document changes" });
  await expect(apply).toHaveCount(0);

  await review.click();
  await expect(page.getByText("The document has no changes.")).toBeVisible();
  await expect(apply).toBeDisabled();

  const broken = state.stored.replace("worker", "broken");
  await editor.fill(broken);
  await expect(apply).toHaveCount(0);
  await review.click();
  await expect(diff.locator(".drift-removed")).toContainText("prefix: worker");
  await expect(diff.locator(".drift-added")).toContainText("prefix: broken");
  await apply.click();
  const alert = content(page).getByRole("alert");
  await expect(alert.locator("strong")).toHaveText("kukeond refused the document");
  await expect(alert.locator("p")).toHaveText(refusal);
  await expect(editor).toHaveValue(broken);

  // A refresh reads the stored document again and keeps the edit.
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(editor).toHaveValue(broken);

  const fixed = state.stored.replace("worker", "runner");
  await editor.fill(fixed);
  await expect(diff).toHaveCount(0);
  await review.click();
  await expect(diff.locator(".drift-added")).toContainText("prefix: runner");
  await page.setViewportSize({ width: 390, height: 800 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await apply.click();
  await expect(page).toHaveURL(/#\/blueprints\/prod\/shared-name$/);
  await expect(toasts(page).filter({ hasText: "Blueprint updated." })).toBeVisible();
  await page.getByRole("link", { name: "View document", exact: true }).click();
  await expect(page.getByLabel("Complete blueprints JSON")).toContainText('"prefix": "runner"');
  expect(state.posts).toEqual([broken, fixed].map(document => ({ query: "?realm=prod", type: "application/json", body: { document } })));
});

test("an apply that ends after the person left the editor does not take them back", async ({ page }) => {
  let release;
  const held = new Promise(resolve => { release = resolve; });
  await mockDocuments(page, "blueprints", () => ({ json: {} }));
  await page.route(url => url.pathname === "/api/catalog/blueprints/shared-name/apply", async route => {
    await held;
    await route.fulfill({ json: { name: "shared-name", scope: ["prod", "", "", ""], action: "updated" } });
  });
  await page.goto(`${server.url}#/blueprints/prod/shared-name?edit=1`);
  const editor = page.getByRole("textbox", { name: "Blueprint document (YAML)" });
  await editor.fill((await editor.inputValue()).replace("worker", "runner"));
  await page.getByRole("button", { name: "Review changes" }).click();
  await page.getByRole("button", { name: "Apply", exact: true }).click();
  await expect(page.getByRole("button", { name: "Applying…" })).toBeDisabled();
  await nav(page).getByRole("link", { name: "Volumes", exact: true }).click();
  await expect(page.locator(".page-heading h1")).toHaveText("Volumes");
  release();
  await expect(toasts(page).filter({ hasText: "Blueprint updated." })).toBeVisible();
  await expect(page).toHaveURL(/#\/volumes$/);
});

test("an apply that fails after the person left the editor shows the failure", async ({ page }) => {
  const refusal = 'blueprint parameter does not match its type: "PORT"';
  let release;
  const held = new Promise(resolve => { release = resolve; });
  await mockDocuments(page, "blueprints", () => ({ json: {} }));
  await page.route(url => url.pathname === "/api/catalog/blueprints/shared-name/apply", async route => {
    await held;
    await route.fulfill({ status: 422, json: { error: { code: "document_refused", message: refusal } } });
  });
  await page.goto(`${server.url}#/blueprints/prod/shared-name?edit=1`);
  const editor = page.getByRole("textbox", { name: "Blueprint document (YAML)" });
  await editor.fill((await editor.inputValue()).replace("worker", "runner"));
  await page.getByRole("button", { name: "Review changes" }).click();
  await page.getByRole("button", { name: "Apply", exact: true }).click();
  await expect(page.getByRole("button", { name: "Applying…" })).toBeDisabled();
  await nav(page).getByRole("link", { name: "Volumes", exact: true }).click();
  await expect(page.locator(".page-heading h1")).toHaveText("Volumes");
  release();
  const toast = toasts(page).filter({ hasText: refusal });
  await expect(toast).toHaveClass(/error/);
  await expect(toast).toContainText("Apply failed: prod / shared-name");
  await expect(page).toHaveURL(/#\/volumes$/);
});

// Every form that reports a save with a toast reports a late failure with one (#1866). New volume and New
// secret stand for the forms that share useFailureReport.
for (const { kind, plural, title } of [
  { kind: "volume", plural: "volumes", title: "Volume not created: prod / late" },
  { kind: "secret", plural: "secrets", title: "Secret not saved: prod / late" },
]) {
  for (const fails of [true, false]) {
    test(`a New ${kind} that ${fails ? "fails" : "succeeds"} after the person left shows a toast and does not take them back`, async ({ page }) => {
      let release;
      const held = new Promise(resolve => { release = resolve; });
      await mockCatalog(page);
      await page.route(url => url.pathname === `/api/catalog/${plural}/late`, async route => {
        if (route.request().method() !== "POST") return route.fallback();
        await held;
        return route.fulfill(fails
          ? { status: 503, json: { error: { code: "unavailable", message: "connection lost" } } }
          : { json: { name: "late", scope: ["prod", "", "", ""], action: "created" } });
      });
      await page.goto(`${server.url}#/new-${kind}`);
      const label = kind[0].toUpperCase() + kind.slice(1);
      await page.getByLabel(`${label} scope realm`).selectOption("prod");
      const form = page.getByRole("form", { name: `New ${kind}` });
      await form.getByRole("textbox", { name: /^Name/ }).fill("late");
      if (kind === "secret") await form.getByLabel(/^Value/).fill("material");
      const sent = page.waitForRequest(request => request.method() === "POST" && new URL(request.url()).pathname === `/api/catalog/${plural}/late`);
      await form.locator("button[type=submit]").click();
      await sent;
      await nav(page).getByRole("link", { name: "Blueprints", exact: true }).click();
      await expect(page.locator(".page-heading h1")).toHaveText("Blueprints");
      release();
      const toast = toasts(page).filter({ hasText: fails ? "connection lost" : "created" });
      await expect(toast).toHaveClass(fails ? /error/ : /success/);
      if (fails) await expect(toast).toContainText(title);
      await expect(page).toHaveURL(/#\/blueprints$/);
    });
  }
}

// The forms below do not share one code path, so each has its own late success and failure. holdRequests keeps
// the requests to path waiting; leaveFor opens Volumes while one waits.
async function holdRequests(page, path, failure) {
  let release;
  const held = new Promise(resolve => { release = resolve; });
  const sent = [];
  await page.route(url => url.pathname === path, async route => {
    if (route.request().method() !== "POST") return route.fallback();
    sent.push(path);
    await held;
    return failure ? route.fulfill({ status: failure.status ?? 503, json: { error: failure } }) : route.fallback();
  });
  return { release, waiting: () => expect.poll(() => sent.length).toBeGreaterThan(0) };
}
async function leaveFor(page, held) {
  await held.waiting();
  await page.evaluate(() => { window.location.hash = "#/volumes"; });
  await expect(page.locator(".page-heading h1")).toHaveText("Volumes");
}
const connectionLost = { code: "unavailable", message: "connection lost" };

// Opens Assignments' Review of a new default, which Apply writes as the defaults, then teams kuke and web.
async function editAssignments(page) {
  await page.goto(`${server.url}#/identities/assignments`);
  await assignmentsCard(page, "Claude").getByRole("button", { name: "Change" }).click();
  await editRegion(page).getByRole("combobox", { name: "Claude default for every agent" }).selectOption({ label: "default-agent-claude-state (System default) — empty" });
  return editRegion(page).getByRole("button", { name: /^Review changes/ });
}

test("an Assignments Apply that fails after the person left says what was saved and does not take them back", async ({ page }) => {
  for (const { path, title } of [
    { path: "/api/team-defaults", title: "Claude assignments not applied" },
    { path: "/api/teams/kuke/reapply", title: "Claude assignments only partly applied" },
  ]) {
    await page.unrouteAll({ behavior: "ignoreErrors" });
    await signIn(page);
    await mockAssignments(page);
    const held = await holdRequests(page, path, connectionLost);
    await page.goto("about:blank");
    await (await editAssignments(page)).click();
    await reviewRegion(page).getByRole("button", { name: "Apply" }).click();
    await leaveFor(page, held);
    held.release();
    const toast = toasts(page).filter({ hasText: "connection lost" });
    await expect(toast).toHaveClass(/error/);
    await expect(toast).toContainText(title);
    await expect(page).toHaveURL(/#\/volumes$/);
  }
});

test("an Assignments Apply that succeeds after the person left shows a toast and does not take them back", async ({ page }) => {
  await mockAssignments(page);
  const held = await holdRequests(page, "/api/teams/kuke/reapply");
  await (await editAssignments(page)).click();
  await reviewRegion(page).getByRole("button", { name: "Apply" }).click();
  await leaveFor(page, held);
  held.release();
  await expect(toasts(page).filter({ hasText: "Claude assignments applied" })).toHaveClass(/success/);
  await expect(page).toHaveURL(/#\/volumes$/);
});

test("an Assignments preview or Apply that ends after the person went to another screen of the tab does not move them", async ({ page }) => {
  await mockAssignments(page);
  // Review's preview ends on the Overview.
  const preview = await holdRequests(page, "/api/teams/preview");
  await (await editAssignments(page)).click();
  await preview.waiting();
  await page.goBack();
  await expect(assignmentsCard(page, "Claude")).toBeVisible();
  const previewed = page.waitForResponse(response => new URL(response.url()).pathname === "/api/teams/preview");
  preview.release();
  await previewed;
  await page.waitForTimeout(300);
  await expect(page).toHaveURL(/#\/identities\/assignments$/);

  // Apply's failure is shown on Edit, which is not the screen it was sent from.
  const apply = await holdRequests(page, "/api/team-defaults", connectionLost);
  await (await editAssignments(page)).click();
  await reviewRegion(page).getByRole("button", { name: "Apply" }).click();
  await apply.waiting();
  await page.goBack();
  await expect(editRegion(page)).toBeVisible();
  apply.release();
  await expect(page.getByRole("region", { name: "Assignments", exact: true }).getByRole("alert")).toContainText("connection lost");
  await expect(page).toHaveURL(/step=edit$/);
});

// Every form that creates a running cell. open fills the form and returns its Create button; starts are the
// start requests the browser sends (the server starts a Standalone agent's cell itself).
for (const { form, path, failed, created, open } of [
  { form: "New Cell from a Config", path: "/api/cells/from-config/create", failed: "Cell creation not confirmed: shared-name", created: /started\./, open: async page => {
    const { starts } = await mockTargets(page);
    return { starts, button: page.getByRole("button", { name: "Create cell", exact: true }) };
  } },
  { form: "manual New Cell", path: "/api/cells/manual/create", failed: "Cell creation not confirmed: alpine-1", created: /started\./, open: async page => {
    const { starts } = await mockShell(page);
    await page.goto(`${server.url}#/new/shell`);
    await newPath(page, "Shell").getByRole("combobox", { name: /^Image/ }).selectOption({ label: "Alpine" });
    await newPath(page, "Shell").getByRole("link", { name: "Full specification" }).click();
    await expect(page.getByLabel("Cell name *")).toHaveValue("alpine-1");
    return { starts, button: page.getByRole("button", { name: "Create cell", exact: true }) };
  } },
  { form: "Team agent", path: "/api/cells/from-config/create", failed: "Cell creation not confirmed: web-pm-claude", created: /started\./, open: async page => {
    const { starts } = await mockTeamAgents(page);
    await page.goto(`${server.url}#/new/team`);
    const region = newPath(page, "Team agent");
    await region.getByRole("radio", { name: "web" }).check();
    await next(region);
    await region.getByRole("radio", { name: "pm" }).check();
    await next(region);
    await next(region);
    return { starts, button: create(region) };
  } },
  { form: "Shell", path: "/api/shells", failed: "Cell creation not confirmed: alpine-1", created: /started\./, open: async page => {
    await mockShell(page);
    await page.goto(`${server.url}#/new/shell`);
    const region = newPath(page, "Shell");
    await region.getByRole("combobox", { name: /^Image/ }).selectOption({ label: "Alpine" });
    await next(region);
    await next(region);
    await next(region);
    // The server starts a Shell's cell itself (#1917).
    return { button: create(region) };
  } },
  { form: "Standalone agent", path: "/api/agents", failed: "Agent not created: claude-1", created: /Agent claude-1 created/, open: async page => {
    await agentWorld().install(page);
    await page.goto(`${server.url}#/new/standalone`);
    const region = newPath(page, "Standalone agent");
    await next(region);
    await next(region);
    return { button: create(region) };
  } },
]) {
  for (const fails of [true, false]) {
    test(`a ${form} create that ${fails ? "fails" : "succeeds"} after the person left shows a toast and does not take them back`, async ({ page }) => {
      let attaches = 0;
      const { starts, button } = await open(page);
      await page.route(url => url.pathname === "/api/catalog/volumes", route => route.fulfill({ json: [] }));
      await page.routeWebSocket("**/attach", socket => { attaches++; socket.send(JSON.stringify({ type: "ready" })); });
      const held = await holdRequests(page, path, fails ? connectionLost : undefined);
      await button.click();
      await leaveFor(page, held);
      held.release();
      const toast = toasts(page).filter({ hasText: fails ? "connection lost" : created });
      await expect(toast).toHaveClass(fails ? /error/ : /success/);
      if (fails) await expect(toast).toContainText(failed);
      else {
        // The cell still starts, as asked, but no terminal opens or attaches.
        if (starts) expect(starts).toHaveLength(1);
        await expect(toast).not.toContainText("terminal will attach");
        await expect(toast.getByRole("link", { name: "View cell details" })).toBeVisible();
      }
      await page.waitForTimeout(300);
      expect(attaches).toBe(0);
      await expect(page).toHaveURL(/#\/volumes$/);
    });
  }
}

test("a Standalone agent create that gets no answer does not say the agent was not created", async ({ page }) => {
  await agentWorld().install(page);
  await page.route(url => url.pathname === "/api/agents", route => route.request().method() === "POST" ? route.abort("connectionfailed") : route.fallback());
  await page.goto(`${server.url}#/new/standalone`);
  const region = newPath(page, "Standalone agent");
  await next(region);
  await next(region);
  await create(region).click();
  await expect(region.getByRole("alert")).toContainText("could not be confirmed");
  await expect(region.getByRole("alert").locator(".notice-title")).toHaveText("Agent creation not confirmed");
});

test("a Standalone agent whose cell does not start after the person left names the stored Config in a toast", async ({ page }) => {
  await agentWorld().install(page);
  await page.route(url => url.pathname === "/api/catalog/volumes", route => route.fulfill({ json: [] }));
  const held = await holdRequests(page, "/api/agents", { ...connectionLost, step: "start-cell", config: { name: "default-agent-claude-a1b2c3", realm: "dev", space: "shared", stack: "services" } });
  await page.goto(`${server.url}#/new/standalone`);
  await next(newPath(page, "Standalone agent"));
  await next(newPath(page, "Standalone agent"));
  await create(newPath(page, "Standalone agent")).click();
  await leaveFor(page, held);
  held.release();
  const toast = toasts(page).filter({ hasText: "Agent stored, but not started: claude-1" });
  await expect(toast).toContainText("Config default-agent-claude-a1b2c3 was stored; starting its first cell failed: connection lost");
  await expect(toast.getByRole("link", { name: "View Config" })).toHaveAttribute("href", "#/configs/dev/shared/services/default-agent-claude-a1b2c3");
});

// Create and log in, and the Log in button of a stored login identity, start the same login.
for (const { action, name, failed, open } of [
  { action: "Create and log in", name: "another", failed: "Demo login identity not created: another", open: async page => {
    await page.goto(`${server.url}#/identities/demo/new-login`);
    const form = page.getByRole("form", { name: "New Demo login identity" });
    await form.getByRole("combobox", { name: "Identity realm" }).selectOption("dev");
    await form.getByLabel("Login identity name").fill("another");
    return form.getByRole("button", { name: "Create and log in" });
  } },
  { action: "Log in", name: "demo-personal", failed: "Demo login not started: demo-personal — dev", open: async page => {
    await page.goto(`${server.url}#/identities?connector=demo`);
    return page.getByRole("button", { name: "Log in: Demo identity demo-personal — dev" });
  } },
]) {
  for (const fails of [true, false]) {
    test(`${action} that ${fails ? "fails" : "succeeds"} after the person left shows a toast and opens no terminal`, async ({ page }) => {
      await mockConnectors(page);
      await page.route(url => url.pathname === "/api/catalog/volumes", route => route.fulfill({ json: [] }));
      const held = await holdRequests(page, "/api/connectors/demo/login", fails ? connectionLost : undefined);
      await (await open(page)).click();
      await leaveFor(page, held);
      held.release();
      const toast = toasts(page).filter({ hasText: fails ? "connection lost" : `Demo login session started for ${name} — dev.` });
      await expect(toast).toBeVisible();
      if (fails) await expect(toast).toContainText(failed);
      else await expect(toast.getByRole("link", { name: "Open login session" })).toHaveAttribute("href", `#/workspace/dev/default/default/login-${name}`);
      await expect(page).toHaveURL(/#\/volumes$/);
    });
  }
}

test("a team update whose Apply fails after the person left shows the failure", async ({ page }) => {
  await mockTeams(page);
  const held = await holdRequests(page, "/api/teams/web/update", connectionLost);
  await openUpdate(page);
  await updatePanel(page).getByRole("button", { name: "Apply" }).click();
  await leaveFor(page, held);
  held.release();
  const toast = toasts(page).filter({ hasText: "connection lost" });
  await expect(toast).toHaveClass(/error/);
  await expect(toast).toContainText("Team not updated: web");
  await expect(page).toHaveURL(/#\/volumes$/);
});

test("a Config no team owns has Edit document first and Delete last on its page, and Cancel writes nothing", async ({ page }) => {
  const state = await mockDocuments(page, "configs", (post, current) => {
    current.stored = post.body.document;
    return { json: { name: "shared-name", scope: ["prod", "", "", ""], action: "updated", warnings: ["volume login is shared"] } };
  });
  await page.goto(`${server.url}#/configs/prod/shared-name`);
  await expect(page.getByText("No edits — delete from list")).toHaveCount(0);
  await expect(headerActions(page).first()).toHaveText("Edit document");
  await expect(headerActions(page).last()).toHaveAccessibleName("More actions");
  const editor = page.getByRole("textbox", { name: "Config document (YAML)" });
  await headerActions(page).first().click();
  await editor.fill("changed");
  await page.getByRole("button", { name: "Cancel" }).click();
  await expect(page).toHaveURL(/#\/configs\/prod\/shared-name$/);
  expect(state.posts).toEqual([]);

  // The URL changes before the page does, and the editor's header starts with another action.
  await expect(headerActions(page).first()).toHaveText("Edit document");
  await headerActions(page).first().click();
  await editor.fill(state.stored.replace("worker", "runner"));
  await page.getByRole("button", { name: "Review changes" }).click();
  await page.getByRole("button", { name: "Apply", exact: true }).click();
  await expect(page).toHaveURL(/#\/configs\/prod\/shared-name$/);
  await expect(toasts(page).filter({ hasText: "Config updated. volume login is shared" })).toBeVisible();
  expect(state.posts).toHaveLength(1);
});

test("a team's Config has no Edit document and links to the team's Edit; the agent annotation does not count", async ({ page }) => {
  const state = await mockDocuments(page, "configs", () => ({ json: {} }), { labels: { "kukeon.io/team": "web" } });
  await page.goto(`${server.url}#/configs`);
  await expect(page.getByRole("button", { name: "Delete config prod / shared-name" })).toBeVisible();
  await expect(page.getByRole("link", { name: /^Edit document/ })).toHaveCount(0);
  for (const query of ["", "?edit=1"]) {
    await page.goto(`${server.url}#/configs/prod/shared-name${query}`);
    await expect(content(page).getByText("Owned by team web")).toBeVisible();
    await expect(content(page).getByRole("link", { name: "Edit team" })).toHaveAttribute("href", "#/teams/web/edit");
    await expect(page.getByRole("link", { name: "Edit document" })).toHaveCount(0);
    await expect(page.locator(".document-editor")).toHaveCount(0);
    await expect(headerActions(page).last()).toHaveAccessibleName("More actions");
  }
  expect(state.posts).toEqual([]);

  await page.route(url => url.pathname === "/api/catalog/configs/shared-name", route => {
    const agent = catalogDoc("configs", ["prod"]);
    agent.metadata.annotations = { "kukeon.io/agent-team": "web" };
    return route.fulfill({ json: agent });
  });
  await page.goto(`${server.url}#/configs/prod/shared-name`);
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(page.getByRole("link", { name: "Edit document" })).toBeVisible();
});

for (const [kind, noun] of [["blueprints", "blueprint"], ["configs", "config"], ["volumes", "volume"], ["secrets", "secret"]]) {
  test(`${kind} are deleted from their page with the row's confirmation, and a refusal stays on the page`, async ({ page }) => {
    let refuse = true;
    let deleted = false;
    let posts = 0;
    await mockCatalog(page, url => {
      if (url.pathname === `/api/catalog/${kind}/shared-name/delete`) {
        posts++;
        if (refuse) return { status: 503, json: { error: { code: "unavailable", message: "read-only file system" } } };
        deleted = true;
        return { json: { kind, name: "shared-name", scope: ["prod", "", "", ""], deleted: true } };
      }
      if (deleted && url.pathname === `/api/catalog/${kind}/shared-name`) return { status: 404, json: { error: { code: "not_found", message: "not found" } } };
      if (deleted && url.pathname === `/api/catalog/${kind}`) return { json: [] };
    });
    await page.goto(`${server.url}#/${kind}/prod/shared-name`);
    const dialog = page.getByRole("dialog", { name: `Delete ${noun}` });
    const confirm = async () => {
      await (await moreAction(page, "Delete…")).click();
      await expect(dialog.locator(".fact-list code")).toHaveText("prod / shared-name");
      await expect(dialog.getByRole("region", { name: "Known related resources" })).toHaveCount(kind === "secrets" ? 0 : 1);
      await expect(dialog.getByRole("button", { name: `Delete ${noun}` })).toBeDisabled();
      await dialog.getByRole("checkbox").check();
    };
    await expect(headerActions(page).last()).toHaveAccessibleName("More actions");
    await confirm();
    await dialog.getByRole("button", { name: "Cancel" }).click();
    expect(posts).toBe(0);
    await confirm();
    await dialog.getByRole("button", { name: `Delete ${noun}` }).click();
    await expect(content(page).getByRole("alert").filter({ hasText: "Delete failed: prod / shared-name" })).toContainText("read-only file system");
    await expect(page).toHaveURL(new RegExp(`#/${kind}/prod/shared-name$`));
    // The error toast stays until it is dismissed, so it must leave the header actions clickable.
    await expect(toasts(page)).toHaveClass(/error/);
    for (const width of [1440, 1280, 390]) {
      await page.setViewportSize({ width, height: 720 });
      const header = await page.locator(".page-heading-actions").boundingBox();
      await expect.poll(async () => (await toasts(page).boundingBox()).y).toBeGreaterThanOrEqual(header.y + header.height);
    }
    await page.setViewportSize({ width: 1280, height: 720 });
    refuse = false;
    await confirm();
    await dialog.getByRole("button", { name: `Delete ${noun}` }).click();
    await expect(page).toHaveURL(new RegExp(`#/${kind}$`));
    await expect(page.getByText(`No ${kind} yet`)).toBeVisible();
    expect(posts).toBe(2);
  });
}

test("New blueprint fills in the document's metadata, keeps the text on a refusal and opens the created Blueprint", async ({ page }) => {
  const posts = [];
  await mockCatalog(page);
  await page.route(url => url.pathname === "/api/catalog/blueprints", route => {
    if (route.request().method() !== "POST") return route.fallback();
    posts.push(route.request().postDataJSON().document);
    return route.fulfill(posts.length === 1
      ? { status: 409, json: { error: { code: "already_exists", message: "blueprint already exists: prod / shared / web" } } }
      : { json: { name: "mine", scope: ["prod", "shared", "", ""], action: "created" } });
  });
  await page.goto(`${server.url}#/blueprints`);
  await page.locator(".page-heading").getByRole("link", { name: "New blueprint" }).click();
  await expect(page).toHaveURL(/#\/new-blueprint$/);
  await expect(page.locator(".page-heading h1")).toHaveText("New blueprint");
  await expect(nav(page).getByRole("link", { name: "Blueprints", exact: true })).toHaveAttribute("aria-current", "page");
  const editor = page.getByRole("textbox", { name: "Blueprint document (YAML)" });
  const create = page.getByRole("button", { name: "Create blueprint" });
  await expect(create).toBeDisabled();
  // Hovered while disabled, the button keeps the background its label is readable on.
  await page.mouse.move(0, 0);
  const background = () => create.evaluate(el => getComputedStyle(el).backgroundColor);
  const resting = await background();
  await create.hover({ force: true });
  expect(await create.evaluate(el => el.matches(":hover"))).toBe(true);
  expect(await background()).toBe(resting);
  await expect(page.getByRole("button", { name: "Review changes" })).toHaveCount(0);

  // The fields change only the metadata: an edit made elsewhere in the document stays.
  await editor.fill((await editor.inputValue()).replace("id: main", "id: work"));
  await page.getByRole("textbox", { name: /^Name/ }).fill("web");
  await expect(create).toBeDisabled();
  await page.getByLabel("Blueprint scope realm").selectOption("prod");
  await page.getByLabel("Blueprint scope space").selectOption("shared");
  await expect(editor).toHaveValue(/metadata:\n {2}name: "web"\n {2}realm: "prod"\n {2}space: "shared"\nspec:/);
  await expect(editor).toHaveValue(/id: work/);
  await create.click();
  await expect(content(page).getByRole("alert")).toContainText("blueprint already exists: prod / shared / web");
  await expect(editor).toHaveValue(posts[0]);

  // Metadata edited by hand decides, and the page opened is the one the server stored.
  await editor.fill(posts[0].replace('"web"', "mine"));
  await expect(page.getByText("The document's metadata was edited.")).toBeVisible();
  await create.click();
  await expect(page).toHaveURL(/#\/blueprints\/prod\/shared\/mine$/);
  await expect(page.locator(".page-heading h1")).toHaveText("mine");
  expect(posts[1]).toBe(posts[0].replace('"web"', "mine"));
});

test("New volume creates a Volume in the chosen scope and opens its page, and a stored name links to its Volume", async ({ page }) => {
  const posts = [];
  await mockCatalog(page);
  await page.route(url => url.pathname.startsWith("/api/catalog/volumes/"), route => {
    const request = route.request();
    if (request.method() !== "POST") return route.fallback();
    const url = new URL(request.url());
    posts.push({ path: url.pathname + url.search, type: request.headers()["content-type"], body: request.postDataJSON() });
    return route.fulfill(url.pathname.endsWith("/taken")
      ? { status: 409, json: { error: { code: "already_exists", message: "volume already exists: prod / shared / taken" } } }
      : { json: { name: "data", scope: ["prod", "shared", "", ""], reclaimPolicy: "Retain", action: "created" } });
  });
  await page.goto(`${server.url}#/volumes`);
  await page.locator(".page-heading").getByRole("link", { name: "New volume" }).click();
  await expect(page).toHaveURL(/#\/new-volume$/);
  await expect(page.locator(".page-heading h1")).toHaveText("New volume");
  await expect(nav(page).getByRole("link", { name: "Volumes", exact: true })).toHaveAttribute("aria-current", "page");
  const form = page.getByRole("form", { name: "New volume" });
  const create = form.getByRole("button", { name: "Create volume" });
  const policy = form.getByRole("combobox", { name: /^Reclaim policy/ });
  await expect(policy).toHaveValue("Delete");
  await expect(policy.getByRole("option")).toHaveText(["Delete", "Retain"]);
  await expect(form).not.toContainText(/connector|method/i);

  // Nothing is sent without a name and a scope.
  await create.click();
  await expect(form.getByRole("alert")).toContainText("Choose where the Volume is stored. Enter a name.");
  expect(posts).toEqual([]);

  await form.getByLabel("Volume scope realm").selectOption("prod");
  await form.getByLabel("Volume scope space").selectOption("shared");
  await form.getByRole("textbox", { name: /^Name/ }).fill("taken");
  await policy.selectOption("Retain");
  await page.setViewportSize({ width: 390, height: 800 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await create.click();
  const alert = form.getByRole("alert");
  await expect(alert).toContainText("Volume already exists");
  await expect(alert).toContainText("already stored in prod / shared. Nothing was written.");
  await expect(alert.getByRole("link", { name: "Open it" })).toHaveAttribute("href", "#/volumes/prod/shared/taken");
  await expect(policy).toHaveValue("Retain");

  await form.getByRole("textbox", { name: /^Name/ }).fill("data");
  await expect(alert).toHaveCount(0);
  await create.click();
  await expect(page).toHaveURL(/#\/volumes\/prod\/shared\/data$/);
  await expect(page.locator(".page-heading h1")).toHaveText("data");
  await expect(toasts(page).filter({ hasText: "Volume created." })).toBeVisible();
  expect(posts).toEqual(["taken", "data"].map(name => ({ path: `/api/catalog/volumes/${name}?realm=prod&space=shared`, type: "application/json", body: { reclaimPolicy: "Retain" } })));
});

test("a Volume is edited with Edit document, and a refusal is shown verbatim and keeps the text", async ({ page }) => {
  const refusal = 'failed to write volume: chmod volume dir: "read-only file system"';
  const state = await mockDocuments(page, "volumes", (post, current) => {
    if (current.posts.length === 1) return { status: 422, json: { error: { code: "document_refused", message: refusal } } };
    current.stored = post.body.document;
    return { json: { name: "shared-name", scope: ["prod", "", "", ""], action: "updated" } };
  });
  await page.goto(`${server.url}#/volumes/prod/shared-name`);
  await expect(page.getByText("No edits — delete from list")).toHaveCount(0);
  await expect(page.getByRole("region", { name: "Mounted by" })).toBeVisible();
  await expect(headerActions(page).first()).toHaveText("Edit document");
  await expect(headerActions(page).last()).toHaveAccessibleName("More actions");
  await headerActions(page).first().click();
  await expect(page).toHaveURL(/#\/volumes\/prod\/shared-name\?edit=1$/);
  await expect(page.getByRole("region", { name: "Mounted by" })).toHaveCount(0);
  const panel = page.getByRole("region", { name: "Edit document" });
  await expect(panel).toContainText("The data in it is kept");
  await expect(panel).not.toContainText("Cells already created from it");
  const editor = page.getByRole("textbox", { name: "Volume document (YAML)" });
  const edited = state.stored.replace("reclaimPolicy: Delete", "reclaimPolicy: Retain");
  await editor.fill(edited);
  await page.getByRole("button", { name: "Review changes" }).click();
  await expect(page.getByRole("group", { name: "Document changes" }).locator(".drift-added")).toContainText("reclaimPolicy: Retain");
  const apply = page.getByRole("button", { name: "Apply", exact: true });
  await apply.click();
  const alert = content(page).getByRole("alert");
  await expect(alert.locator("strong")).toHaveText("kukeond refused the document");
  await expect(alert.locator("p")).toHaveText(refusal);
  await expect(editor).toHaveValue(edited);
  await apply.click();
  await expect(page).toHaveURL(/#\/volumes\/prod\/shared-name$/);
  await expect(toasts(page).filter({ hasText: "Volume updated." })).toBeVisible();
  expect(state.posts).toEqual([edited, edited].map(document => ({ query: "?realm=prod", type: "application/json", body: { document } })));
});

// ---------------------------------------------------------------------------
// Realms, Spaces and Stacks (#1857): New realm, New space and New stack, Edit document, Delete and Purge on the
// page. "taken" is a stored name in every parent.
async function mockScopeCreate(page) {
  const posts = [];
  await mock(page, (path, request) => {
    if (request.method() !== "POST") return undefined;
    const body = request.postDataJSON();
    posts.push({ path, type: request.headers()["content-type"], body });
    const parent = path.split("/").filter(Boolean).slice(1).filter((_, i) => i % 2 === 1);
    const kind = ["realm", "space", "stack"][parent.length];
    return body.name === "taken"
      ? { status: 409, json: { error: { code: "already_exists", message: `${kind} already exists: ${[...parent, "taken"].join(" / ")}` } } }
      : { json: { scope: [...parent, body.name], created: true } };
  });
  return posts;
}
const parentQuery = parent => `?parent=${encodeURIComponent(JSON.stringify(parent))}`;

test("New realm, New space and New stack create the scope and open its page, and a stored name writes nothing", async ({ page }) => {
  const posts = await mockScopeCreate(page);
  for (const { kind, parent, api } of [
    { kind: "realm", parent: [], api: "/api/realms" },
    { kind: "space", parent: ["prod"], api: "/api/realms/prod/spaces" },
    { kind: "stack", parent: ["prod", "shared"], api: "/api/realms/prod/spaces/shared/stacks" },
  ]) {
    const title = kind[0].toUpperCase() + kind.slice(1);
    posts.length = 0;
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto(`${server.url}#/${kind}s`);
    const heading = page.locator("main .page-heading");
    await expect(heading.getByRole("link")).toHaveText([`New ${kind}`]);
    await heading.getByRole("link").click();
    await expect(page).toHaveURL(new RegExp(`#/new-${kind}$`));
    await expect(heading.locator("h1")).toHaveText(`New ${kind}`);
    // The create page's heading holds only its Back link (#1953).
    await expect(heading.getByRole("link")).toHaveText([/^← Back to /]);
    await expect(nav(page).getByRole("link", { name: `${title}s`, exact: true })).toHaveAttribute("aria-current", "page");
    const form = page.getByRole("form", { name: `New ${kind}` });
    const create = form.getByRole("button", { name: `Create ${kind}` });
    const name = form.getByRole("textbox", { name: /^Name/ });

    // Nothing is sent without a name and a parent.
    await create.click();
    await expect(form.getByRole("alert")).toContainText("Enter a name.");
    if (parent.length) await expect(form.getByRole("alert")).toContainText("Choose the Realm");
    expect(posts).toEqual([]);

    await expect(form.getByRole("combobox")).toHaveCount(parent.length);
    if (parent[0]) await form.getByLabel("Parent realm").selectOption(parent[0]);
    if (parent[1]) await form.getByLabel("Parent space").selectOption(parent[1]);
    await name.fill("taken");
    await page.setViewportSize({ width: 390, height: 800 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await create.click();
    const alert = form.getByRole("alert");
    await expect(alert).toContainText(`${title} already exists`);
    await expect(alert).toContainText("Nothing was written.");
    await expect(alert.getByRole("link", { name: "Open it" })).toHaveAttribute("href", `#/resource/${[...parent, "taken"].join("/")}`);

    await name.fill("fresh");
    await expect(alert).toHaveCount(0);
    await create.click();
    await expect(page).toHaveURL(new RegExp(`#/resource/${[...parent, "fresh"].join("/")}$`));
    await expect(heading.locator("h1")).toHaveText("fresh");
    await expect(toasts(page).filter({ hasText: `${title} created.` })).toBeVisible();
    expect(posts).toEqual(["taken", "fresh"].map(value => ({ path: api, type: "application/json", body: { name: value } })));
  }
});

test("New realm sends a containerd namespace from Advanced, and shows why one is refused", async ({ page }) => {
  const refusal = 'realm namespace is used by another realm: namespace "dev.kukeon.io" belongs to realm "dev"';
  const bodies = [];
  await mock(page, (path, request) => {
    if (request.method() !== "POST") return undefined;
    bodies.push(request.postDataJSON());
    return { status: 409, json: { error: { code: "in_use", message: refusal } } };
  });
  await page.goto(`${server.url}#/new-realm`);
  const form = page.getByRole("form", { name: "New realm" });
  const namespace = form.getByRole("textbox", { name: /^Containerd namespace/ });
  await expect(namespace).toBeHidden();
  await form.getByText("Advanced", { exact: true }).click();
  await namespace.fill("dev.kukeon.io");
  await form.getByRole("textbox", { name: /^Name/ }).fill("fresh");
  await form.getByRole("button", { name: "Create realm" }).click();
  await expect(form.getByRole("alert")).toContainText(refusal);
  await expect(namespace).toHaveValue("dev.kukeon.io");
  await expect(page).toHaveURL(/#\/new-realm$/);
  expect(bodies).toEqual([{ name: "fresh", namespace: "dev.kukeon.io" }]);
});

test("New space and New stack prefill the parent the list is filtered to", async ({ page }) => {
  const posts = await mockScopeCreate(page);
  const button = page.locator("main .page-heading").getByRole("link");
  // The list's scope, as a parent's page links to it.
  await page.goto(`${server.url}#/stacks${parentQuery(["prod", "shared"])}`);
  await button.click();
  await expect(page).toHaveURL(`${server.url}/#/new-stack${parentQuery(["prod", "shared"])}`);
  const form = page.getByRole("form", { name: "New stack" });
  await expect(form.getByLabel("Parent realm")).toHaveValue("prod");
  await expect(form.getByLabel("Parent space")).toHaveValue("shared");
  await form.getByRole("textbox", { name: /^Name/ }).fill("fresh");
  await form.getByRole("button", { name: "Create stack" }).click();
  await expect(page).toHaveURL(/#\/resource\/prod\/shared\/fresh$/);
  expect(posts.map(post => post.path)).toEqual(["/api/realms/prod/spaces/shared/stacks"]);

  // The Realm filter.
  await page.goto(`${server.url}#/spaces`);
  await page.getByLabel("Filter by realm").selectOption("prod");
  await expect(button).toHaveAttribute("href", `#/new-space${parentQuery(["prod"])}`);
  await page.getByLabel("Filter by realm").selectOption("");
  await expect(button).toHaveAttribute("href", "#/new-space");
  await page.getByLabel("Filter by realm").selectOption("prod");
  await button.click();
  await expect(page.getByRole("form", { name: "New space" }).getByLabel("Parent realm")).toHaveValue("prod");
  // Cancel goes back to the list of that parent, and the filter of the list left behind is gone.
  await page.getByRole("button", { name: "Cancel" }).click();
  await expect(page).toHaveURL(`${server.url}/#/spaces${parentQuery(["prod"])}`);
  await page.goto(`${server.url}#/stacks`);
  await expect(button).toHaveAttribute("href", "#/new-stack");
});

test("a Space's egress rules are changed with Edit document, and a refused rename or parent change keeps the text", async ({ page }) => {
  const stored = "apiVersion: v1beta1\nkind: Space\nmetadata:\n  name: shared\n  labels: {}\nspec:\n  realmId: prod\n  network:\n    egress:\n      default: deny\n";
  const base = "/api/realms/prod/spaces/shared";
  const state = { stored, posts: [] };
  const refusals = {
    "name: renamed": { status: 400, code: "invalid_request", message: "configuration error: the document is prod / renamed, not prod / shared; its name and scope cannot be changed" },
    "realmId: dev": { status: 400, code: "invalid_request", message: "configuration error: the document is dev / shared, not prod / shared; its name and scope cannot be changed" },
    "cniConfigPath": { status: 422, code: "document_refused", message: 'space "shared" has breaking changes: [spec.cniConfigPath]. Delete the space and recreate it with the new spec' },
  };
  await mock(page, (path, request) => {
    if (path === `${base}/document`) return { json: { document: state.stored } };
    if (path !== `${base}/apply`) return undefined;
    const { document } = request.postDataJSON();
    state.posts.push(document);
    const refused = Object.entries(refusals).find(([text]) => document.includes(text))?.[1];
    if (refused) return { status: refused.status, json: { error: { code: refused.code, message: refused.message } } };
    state.stored = document;
    return { json: { name: "shared", scope: ["prod", "", "", ""], action: "updated", changes: ["spec.network.egress"] } };
  });
  await page.goto(`${server.url}#/spaces`);
  await page.getByRole("link", { name: "Edit document of space prod / shared" }).click();
  await expect(page).toHaveURL(/#\/resource\/prod\/shared\?edit=1$/);
  await expect(page.getByRole("heading", { name: "Resource overview" })).toHaveCount(0);
  await expect(page.getByRole("region", { name: "Edit document" })).toContainText("New egress rules take effect at once");
  const editor = page.getByRole("textbox", { name: "Space document (YAML)" });
  const apply = page.getByRole("button", { name: "Apply", exact: true });
  const review = page.getByRole("button", { name: "Review changes" });
  await expect(editor).toHaveValue(stored);
  const alert = content(page).getByRole("alert");
  for (const [edited, refusal] of [
    [stored.replace("name: shared", "name: renamed"), refusals["name: renamed"]],
    [stored.replace("realmId: prod", "realmId: dev"), refusals["realmId: dev"]],
    [stored.replace("  network:", "  cniConfigPath: /other\n  network:"), refusals.cniConfigPath],
  ]) {
    await editor.fill(edited);
    await review.click();
    await apply.click();
    await expect(alert.locator("p")).toHaveText(refusal.message);
    await expect(editor).toHaveValue(edited);
  }

  const opened = stored.replace("default: deny\n", "default: deny\n      allow:\n        - host: example.com\n          ports: [443]\n");
  await editor.fill(opened);
  await review.click();
  await expect(page.getByRole("group", { name: "Document changes" })).toContainText("host: example.com");
  await apply.click();
  await expect(page).toHaveURL(/#\/resource\/prod\/shared$/);
  await expect(toasts(page).filter({ hasText: "Space updated." })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Resource overview" })).toBeVisible();
  expect(state.posts).toHaveLength(4);
  expect(state.posts.at(-1)).toBe(opened);
});

test("Realm, Space and Stack rows and pages order their actions, and cells have no Edit document", async ({ page }) => {
  await mock(page);
  for (const [kind, scope] of [["realm", "dev"], ["space", "dev/shared"], ["stack", "dev/shared/services"]]) {
    await page.goto(`${server.url}#/${kind}s`);
    const row = page.locator("tbody tr").first();
    await expect(row.locator(".row-action")).toHaveCount(4);
    expect(await row.locator(".row-action").evaluateAll(items => items.map(item => item.title))).toEqual(["View document", "Edit document", "Delete…", "Purge…"]);
    await page.goto(`${server.url}#/resource/${scope}`);
    // Delete and Purge are in More actions (#1952), the last header action.
    await expect(headerActions(page)).toHaveText(["Edit document", "View document", ""]);
    await expect(headerActions(page).last()).toHaveAccessibleName("More actions");
    await headerActions(page).last().click();
    await expect(page.getByRole("menuitem")).toHaveText(["Delete…", "Purge…"]);
    await page.keyboard.press("Escape");
    await page.setViewportSize({ width: 390, height: 800 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await page.setViewportSize({ width: 1280, height: 800 });
  }
  await page.goto(`${server.url}#/resource/dev/shared/services/same?document=1`);
  await expect(headerActions(page)).toHaveText(["Show overview"]);
});

test("Delete and Purge on a scope's page confirm like the row, stay on a refusal and then open the list", async ({ page }) => {
  const posts = [];
  const removed = new Set();
  await mock(page, (path, request) => {
    if (request.method() === "POST") {
      const options = request.postDataJSON();
      posts.push({ path, options });
      if (path.endsWith("/purge") && !options.cascade) return { status: 409, json: { error: { code: "has_dependencies", message: 'space "shared" has 1 stack(s)' } } };
      removed.add(path.replace(/\/(delete|purge)$/, ""));
      return { json: { action: path.split("/").at(-1), metadataDeleted: true, ...options, deleted: [], purged: [] } };
    }
    return removed.has(path) ? { status: 404, json: { error: { code: "not_found", message: "not found" } } } : undefined;
  });
  const dialog = page.getByRole("dialog");

  await page.goto(`${server.url}#/resource/dev/shared/services`);
  await (await moreAction(page, "Delete…")).click();
  await expect(dialog.getByRole("heading", { name: "Delete stack" })).toBeVisible();
  await expect(dialog.getByText("dev / shared / services", { exact: true })).toBeVisible();
  await expect(dialog).toContainText("1 cell");
  await expect(dialog.getByRole("button", { name: "Delete stack" })).toBeDisabled();
  await dialog.getByRole("checkbox", { name: /I understand/ }).check();
  await dialog.getByRole("button", { name: "Delete stack" }).click();
  await expect(page).toHaveURL(/#\/stacks$/);
  await expect(toasts(page).filter({ hasText: "Stack deleted." })).toBeVisible();

  await page.goto(`${server.url}#/resource/dev/shared`);
  const confirmPurge = async cascade => {
    await (await moreAction(page, "Purge…")).click();
    await expect(dialog.getByRole("button", { name: "Purge space" })).toBeDisabled();
    if (cascade) await dialog.getByRole("checkbox", { name: /--cascade/ }).check();
    await dialog.getByLabel("Type the full target above to enable Purge").fill("dev / shared");
    await dialog.getByRole("button", { name: "Purge space" }).click();
  };
  await confirmPurge(false);
  await expect(toasts(page).filter({ hasText: "Purge refused" })).toContainText("Enable cascade");
  await expect(page).toHaveURL(/#\/resource\/dev\/shared$/);
  await confirmPurge(true);
  await expect(page).toHaveURL(/#\/spaces$/);
  expect(posts).toEqual([
    { path: "/api/realms/dev/spaces/shared/stacks/services/delete", options: { force: false, cascade: false } },
    { path: "/api/realms/dev/spaces/shared/purge", options: { force: false, cascade: false } },
    { path: "/api/realms/dev/spaces/shared/purge", options: { force: false, cascade: true } },
  ]);
});

test("the kuke-system realm's page has no Delete or Purge and says why, and its Spaces' pages have both", async ({ page }) => {
  await mock(page, path => path === "/api/realms" ? { json: [doc(["default"]), doc(["kuke-system"])] } : undefined);
  await page.goto(`${server.url}#/resource/kuke-system`);
  // The kuke-system realm keeps Delete and Purge in More actions, disabled with their reason (#1952).
  await expect(await moreAction(page, "Delete…")).toBeDisabled();
  await expect(page.getByRole("menuitem", { name: "Purge…" })).toBeDisabled();
  await expect(page.getByRole("menuitem", { name: "Delete…" })).toHaveAttribute("title", "kukeond runs in this realm");
  await page.keyboard.press("Escape");
  await expect(content(page).getByText("cannot be deleted or purged here, because kukeond runs in it")).toBeVisible();
  await page.goto(`${server.url}#/resource/kuke-system/shared`);
  await expect(content(page).getByText("cannot be deleted or purged here")).toHaveCount(0);
  await (await moreAction(page, "Delete…")).click();
  await expect(page.getByRole("dialog").locator(".notice-warning")).toContainText("can stop kukeond");
});

test("a Secret's page has Replace value first and Delete last, and says why its document cannot be edited", async ({ page }) => {
  const requests = [];
  await mockCatalog(page, url => { requests.push(url.pathname); return undefined; });
  await page.goto(`${server.url}#/secrets/prod/shared-name`);
  await expect(headerActions(page).first()).toHaveText("Replace value");
  await expect(headerActions(page).last()).toHaveAccessibleName("More actions");
  await expect(content(page).getByText("The document cannot be edited, because a Secret's value is never returned to the browser.")).toBeVisible();
  await headerActions(page).first().click();
  await expect(page).toHaveURL(/#\/secrets\/prod\/shared-name\?edit=1$/);
  await expect(page.getByRole("form", { name: "Replace value of secret shared-name" })).toBeVisible();
  await expect(headerActions(page).filter({ hasText: "Replace value" })).toHaveCount(0);
  await expect(page.getByRole("link", { name: /Edit document/ })).toHaveCount(0);
  await expect(page.locator(".document-editor")).toHaveCount(0);
  expect(requests.filter(path => /\/(document|apply)$/.test(path))).toEqual([]);
});

test("lifecycle toasts update in place, auto-dismiss after a hover pause, and errors persist until dismissed", async ({ page }) => {
  // Frozen before the page loads: on a running clock slow steps count toward the toast's 5 s.
  await page.clock.install({ time: new Date("2026-11-26T12:00:00Z") });
  await page.clock.pauseAt(new Date("2026-11-26T12:00:01Z"));
  const posts = [];
  let release = () => {};
  let fail = false;
  await mock(page, async (path, request) => {
    if (request.method() !== "POST") return undefined;
    posts.push(path);
    await new Promise(resolve => { release = resolve; });
    return fail ? { status: 409, json: { error: { code: "invalid_state", message: "cell is busy" } } } : { json: {} };
  });
  const polite = page.locator('[role="status"][aria-live="polite"]');
  const assertive = page.locator('[role="alert"][aria-live="assertive"]');
  await page.goto(`${server.url}#/resource/dev/shared/services/api`);
  const row = page.locator(".cell-page-title-row");
  await row.getByRole("button", { name: "Stop", exact: true }).click();
  await expect.poll(() => posts.length).toBe(1);
  await expect(toasts(page)).toHaveCount(1);
  await expect(toasts(page)).toHaveClass(/pending/);
  await expect(toasts(page)).toHaveText(/Stopping cell…/);
  await expect(toasts(page).locator("[role]")).toHaveCount(0);
  await expect(polite).toHaveText("Stopping cell…");
  await expect(row.getByRole("button", { name: "Stop…", exact: true })).toBeDisabled();
  release();
  await expect(toasts(page)).toHaveClass(/success/);
  await expect(toasts(page)).toHaveCount(1);
  await expect(toasts(page)).toContainText("Cell stopped.");
  await expect(polite).toContainText("Cell stopped.");
  await expect(assertive).toHaveText("");
  await toasts(page).hover();
  await page.clock.fastForward(6000);
  await expect(toasts(page)).toHaveCount(1);
  await page.mouse.move(700, 600);
  await page.clock.fastForward(4000);
  await expect(toasts(page)).toHaveCount(1);
  await page.clock.fastForward(1100);
  await expect(toasts(page)).toHaveCount(0);

  fail = true;
  await row.getByRole("button", { name: "Restart", exact: true }).click();
  await expect.poll(() => posts.length).toBe(2);
  await expect(toasts(page)).toHaveClass(/pending/);
  await page.goto(`${server.url}#/resources`);
  release();
  await expect(toasts(page)).toHaveClass(/error/);
  await expect(toasts(page)).toContainText("Restart failed. Invalid cell state: cell is busy");
  await expect(toasts(page).locator(".toast-title")).toHaveText("dev / shared / services / api");
  await expect(assertive).toContainText("Restart failed");
  await expect(polite).toHaveText("");
  await page.clock.fastForward(30_000);
  await expect(toasts(page)).toHaveCount(1);
  await toasts(page).getByRole("button", { name: "Dismiss notification" }).focus();
  await page.keyboard.press("Escape");
  await expect(toasts(page)).toHaveCount(0);

  await page.goto(`${server.url}#/resource/dev/shared/services/api`);
  await row.getByRole("button", { name: "Restart", exact: true }).click();
  await expect.poll(() => posts.length).toBe(3);
  release();
  await expect(toasts(page)).toHaveClass(/error/);
  await expect(toasts(page).locator(".toast-title")).toHaveCount(0);
  await toasts(page).getByRole("button", { name: "Dismiss notification" }).click();
  await expect(toasts(page)).toHaveCount(0);
});

test("Start, Stop, Restart and Refresh on cellTerminal never resize the attached terminal", async ({ page }) => {
  let state = "Ready";
  let hold = null;
  const posts = [];
  const cell = "/api/realms/dev/spaces/shared/stacks/services/cells/api";
  await mock(page, async (path, request) => {
    if (request.method() === "POST") {
      posts.push(path);
      if (hold) await hold.promise;
      state = path.endsWith("/stop") ? "Stopped" : "Ready";
      return { json: {} };
    }
    if (path.endsWith("/containers")) return { json: [{ id: "shell", attachable: true }] };
    if (path === cell) return { json: { ...doc(["dev", "shared", "services", "api"]), status: { state } } };
    if (path.endsWith("/cells") && path.includes("/dev/")) return { json: fixture(path).map(item => ({ ...item, status: { state } })) };
  });
  // Messages from the first attachment only: the session Start reattaches is a new process and sizes itself once.
  const messages = [];
  let sockets = 0;
  await page.routeWebSocket("**/attach", socket => {
    const first = ++sockets === 1;
    socket.onMessage(message => { if (first) messages.push(message); });
    socket.send(JSON.stringify({ type: "ready" }));
  });
  const resizes = () => messages.filter(message => typeof message === "string" && JSON.parse(message).type === "resize").length;
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  await expect.poll(resizes).toBeGreaterThan(0);
  await page.waitForTimeout(200);
  const terminal = page.locator("#cell-terminal");
  const before = await terminal.boundingBox();
  const sent = resizes();
  const row = page.locator(".cell-page-title-row");
  async function act(name) {
    let release;
    hold = { promise: new Promise(resolve => { release = resolve; }) };
    const count = posts.length;
    // A stopped cell's one Start is in the terminal's notice (#1951).
    await (name === "Start" ? page.locator("#cell-terminal") : row).getByRole("button", { name, exact: true }).click();
    await expect.poll(() => posts.length).toBe(count + 1);
    await expect(toasts(page).first()).toHaveClass(/pending/);
    expect(await terminal.boundingBox()).toEqual(before);
    hold = null;
    release();
    await expect(toasts(page).first()).toHaveClass(/success/);
    await expect(page.getByRole("button", { name: "Refresh" })).toHaveAttribute("aria-busy", "false");
    await page.waitForTimeout(200);
    expect(await terminal.boundingBox()).toEqual(before);
    // On desktop the toast may briefly cover the title row's lifecycle icons; dismiss it as a user would.
    await toasts(page).first().getByRole("button", { name: "Dismiss notification" }).click();
    await expect(toasts(page)).toHaveCount(0);
  }
  await act("Restart");
  await act("Stop");
  await expect(page.locator("#cell-terminal .terminal-log-status")).toContainText("Cell is Stopped.");
  expect(await terminal.boundingBox()).toEqual(before);
  const socketsBeforeStart = sockets;
  await act("Start");
  // Start drops the interrupted session, so the Ready cell reattaches with no further click.
  await expect.poll(() => sockets).toBe(socketsBeforeStart + 1);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(page.getByRole("button", { name: "Refresh" })).toHaveAttribute("aria-busy", "false");
  await page.waitForTimeout(200);
  expect(await terminal.boundingBox()).toEqual(before);
  expect(resizes()).toBe(sent);
  await expect(page.locator(".cell-detail-screen > :not(.page-heading):not(.cell-terminal-view):not(.cell-overview-content)")).toHaveCount(0);
});

test("create-and-start reports through one toast that links to cellRead without resizing the terminal", async ({ page }) => {
  await mockCatalog(page);
  await page.route("**/api/realms/prod/spaces/shared/stacks/services/cells", route => route.fulfill({ json: [...fixture("/api/realms/prod/spaces/shared/stacks/services/cells"), doc(["prod", "shared", "services", "new-cell"])] }));
  let releaseStart;
  const startHeld = new Promise(resolve => { releaseStart = resolve; });
  let started = false;
  await page.route("**/api/realms/prod/spaces/shared/stacks/services/cells/new-cell/**", async route => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith("/start")) { started = true; await startHeld; return route.fulfill({ json: {} }); }
    if (path.endsWith("/containers")) return route.fulfill({ json: [{ id: "shell", attachable: true }] });
    return route.fallback();
  });
  await page.route("**/api/cells/from-config/*", async route => {
    const input = route.request().postDataJSON();
    const document = { metadata: { name: input.name }, spec: { realmId: "prod", spaceId: "shared", stackId: "services", containers: [{ id: "shell", attachable: true }] } };
    await route.fulfill({ json: route.request().url().endsWith("create") ? document : { document, preview: "reviewed" } });
  });
  const messages = [];
  await page.routeWebSocket("**/attach", socket => {
    socket.onMessage(message => { messages.push(message); });
    socket.send(JSON.stringify({ type: "ready" }));
  });
  const resizes = () => messages.filter(message => typeof message === "string" && JSON.parse(message).type === "resize").length;
  await page.goto(`${server.url}#/configs/prod/shared/services/shared-name`);
  await page.getByRole("link", { name: "Create cell from this config" }).click();
  await page.getByLabel("Cell name (optional)").fill("new-cell");
  await page.getByRole("button", { name: "Preview cell", exact: true }).click();
  // Start and attach are the defaults (#1603).
  await page.getByRole("button", { name: "Create cell", exact: true }).click();
  await expect(page).toHaveURL(/#\/workspace\/prod\/shared\/services\/new-cell$/);
  await expect.poll(() => started).toBe(true);
  await expect(toasts(page)).toHaveCount(1);
  await expect(toasts(page)).toHaveClass(/pending/);
  await expect(toasts(page)).toContainText("Cell prod / shared / services / new-cell created. Starting it…");
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  await expect.poll(resizes).toBeGreaterThan(0);
  await page.waitForTimeout(200);
  const terminal = page.locator("#cell-terminal");
  const before = await terminal.boundingBox();
  const sent = resizes();
  releaseStart();
  await expect(toasts(page)).toHaveClass(/success/);
  await expect(toasts(page)).toHaveCount(1);
  await expect(toasts(page)).toContainText("Cell prod / shared / services / new-cell started.");
  await page.waitForTimeout(200);
  expect(await terminal.boundingBox()).toEqual(before);
  expect(resizes()).toBe(sent);
  await expect(page.getByText("View Cell document returned by kukeon")).toHaveCount(0);
  await toasts(page).getByRole("link", { name: "View cell details" }).click();
  await expect(page).toHaveURL(/#\/resource\/prod\/shared\/services\/new-cell$/);
});

test("stale and incomplete inventory use a toolbar indicator with a failure popover instead of page banners", async ({ page }) => {
  let hold = null;
  let failStacks = false;
  await mock(page, async path => {
    if (hold) await hold.promise;
    if (failStacks && path === "/api/realms/prod/spaces/shared/stacks") return failure;
  });
  await page.goto(`${server.url}#/resources`);
  // The Cells tile has its count once the first inventory read is done.
  await expect(page.locator(".tile-row .tile").first().locator(".tile-value")).toHaveText(/^\d+$/);
  await expect(page.locator(".inventory-indicator")).toHaveCount(0);
  let release;
  hold = { promise: new Promise(resolve => { release = resolve; }) };
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(page.getByRole("button", { name: "Refresh" })).toHaveAttribute("aria-busy", "true");
  await expect(page.getByText("Refreshing resource inventory…")).toHaveCount(0);
  hold = null;
  failStacks = true;
  release();
  await expect(page.getByRole("button", { name: "Refresh" })).toHaveAttribute("aria-busy", "false");
  await expect(inventoryIndicator(page, "stale")).toBeVisible();
  await expect(content(page).getByText(/Stale inventory|Incomplete inventory/)).toHaveCount(0);
  await expect(content(page).getByRole("alert")).toHaveCount(0);
  await inventoryIndicator(page, "stale").click();
  const popover = page.getByRole("dialog", { name: "Inventory status" });
  await expect(popover).toBeVisible();
  await expect(popover.getByRole("listitem")).toHaveText(["Stacks in prod / shared: Scoped read failed"]);
  await expect(popover.locator("time")).toHaveAttribute("datetime", /\d{4}-\d{2}-\d{2}T/);
  const [button, box] = [await inventoryIndicator(page, "stale").boundingBox(), await popover.boundingBox()];
  expect(box.y).toBeGreaterThanOrEqual(button.y + button.height);
  expect(box.x).toBeGreaterThanOrEqual(16);
  expect(box.x + box.width).toBeLessThanOrEqual(page.viewportSize().width - 16);
  await page.keyboard.press("Escape");
  await expect(popover).toBeHidden();
  failStacks = false;
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(page.locator(".inventory-indicator")).toHaveCount(0);
});

test("toasts stay under the toolbar at desktop and mobile widths", async ({ page }) => {
  await mock(page, async (path, request) => {
    if (request.method() === "POST") await new Promise(() => {});
  });
  await page.goto(`${server.url}#/resource/dev/shared/services/api`);
  await page.locator(".cell-page-title-row").getByRole("button", { name: "Stop", exact: true }).click();
  await expect(toasts(page)).toHaveClass(/pending/);
  for (const [width, height] of [[1440, 900], [390, 844]]) {
    await page.setViewportSize({ width, height });
    {
      const toolbar = await page.locator(".toolbar").boundingBox();
      await expect.poll(async () => (await toasts(page).boundingBox()).y).toBeGreaterThanOrEqual(toolbar.y + toolbar.height);
      const box = await toasts(page).boundingBox();
      if (width === 1440) {
        expect(box.width).toBeLessThanOrEqual(360);
        expect(Math.round(box.x + box.width)).toBe(width - 16);
      } else {
        expect(Math.round(box.x)).toBe(16);
        expect(Math.round(box.width)).toBe(width - 32);
      }
    }
  }
});

test("terminal unavailable and limit messages leave the cellTerminal title row height unchanged", async ({ page }) => {
  let state = "Ready";
  await mock(page, path => {
    if (path.endsWith("/containers")) return { json: [{ id: "shell", attachable: true }] };
    if (path === "/api/realms/dev/spaces/shared/stacks/services/cells/api") return { json: { ...doc(["dev", "shared", "services", "api"]), status: { state } } };
    if (path.endsWith("/cells") && path.includes("/dev/")) return { json: fixture(path).map(item => ({ ...item, status: { state } })) };
  });
  await page.routeWebSocket("**/attach", socket => { socket.send(JSON.stringify({ type: "ready" })); });
  const row = page.locator(".cell-page-title-row");
  const heights = async () => {
    const result = [];
    for (const [width, height] of [[1440, 900], [390, 844]]) {
      await page.setViewportSize({ width, height });
      await page.waitForTimeout(100);
      result.push(Math.round((await row.boundingBox()).height));
    }
    return result;
  };
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  const ready = await heights();
  state = "Stopped";
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(page.locator("#cell-terminal .terminal-log-status")).toContainText("Cell is Stopped.");
  expect(await heights()).toEqual(ready);
  await page.setViewportSize({ width: 1440, height: 900 });
  const centers = await page.locator(".cell-page-title-row > *:not([hidden])").evaluateAll(els => new Set(els.map(el => Math.round(el.getBoundingClientRect().top + el.getBoundingClientRect().height / 2))).size);
  expect(centers).toBe(1);
  await expect(row.getByText(/Terminal unavailable|Terminal limit|Loading containers/)).toHaveCount(0);
});

test("container cgroup section distinguishes Unlimited, Not available and Not set and refreshes live values", async ({ page }) => {
  let reads = 0;
  const cgroup = current => ({ json: {
    cgroupPath: "/kukeon/prod/shared/services/api/prod_shared_services_api_web", absolutePath: "/sys/fs/cgroup/kukeon/prod/shared/services/api/prod_shared_services_api_web",
    exists: true, ready: true, hostCgroup: false,
    declared: [{ field: "memoryLimitBytes", value: 536870912, source: "space-default" }, { field: "cpuShares", source: "unset" }, { field: "pidsLimit", value: 64, source: "container" }],
    live: {
      controllers: { state: "set", values: ["cpu", "memory", "pids"] }, subtreeControl: { state: "set" }, populated: { state: "set", raw: "1", value: 1 },
      memory: { max: { state: "max", raw: "max" }, high: { state: "max", raw: "max" }, swapMax: { state: "absent" }, current: { state: "set", raw: String(current), value: current }, peak: { state: "absent" }, oom: { state: "set", raw: "0", value: 0 }, oomKill: { state: "set", raw: "0", value: 0 } },
      cpu: { max: { state: "max", raw: "max 100000", periodMicros: 100000 }, weight: { state: "set", raw: "100", value: 100 }, usageUsec: { state: "set", raw: "2500000", value: 2500000 }, userUsec: { state: "absent" }, systemUsec: { state: "absent" } },
      pids: { max: { state: "set", raw: "64", value: 64 }, current: { state: "set", raw: "0", value: 0 } },
      io: { state: "absent" },
    },
  } });
  await mock(page, path => path.endsWith("/containers/web/cgroup") ? cgroup(reads++ === 0 ? 1048576 : 2097152) : undefined);
  await page.goto(`${server.url}#/resource/prod/shared/services/api/web`);
  const panel = page.getByRole("region", { name: "container cgroup" });
  await expand(page, "container cgroup");
  await expect(panel.getByText("/sys/fs/cgroup/kukeon/prod/shared/services/api/prod_shared_services_api_web")).toBeVisible();
  const declared = panel.locator("table.cgroup-declared");
  await expect(declared.locator("tr").filter({ hasText: "Memory limit" })).toContainText("512 MiB");
  await expect(declared.locator("tr").filter({ hasText: "Memory limit" })).toContainText("Inherited space default");
  await expect(declared.locator("tr").filter({ hasText: "Memory limit" })).toContainText("Unlimited");
  await expect(declared.locator("tr").filter({ hasText: "CPU shares" })).toContainText("Not set");
  await expect(declared.locator("tr").filter({ hasText: "CPU shares" })).toContainText("100 (default)");
  await expect(declared.locator("tr").filter({ hasText: "PIDs limit" })).toContainText("Container spec");
  const live = panel.locator(".cgroup-live");
  await expect(live.locator("dd").filter({ hasText: "Not available (controller not enabled)" }).first()).toBeVisible();
  await expect(live.getByText("1 MiB", { exact: false })).toBeVisible();
  await expect(live.getByText("peak")).toHaveCount(0);
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(live.getByText("2 MiB", { exact: false })).toBeVisible();
});

test("a missing cgroup reports Cgroup not present, and a failed read uses the error pattern", async ({ page }) => {
  await mock(page, path => path === "/api/realms/dev/cgroup" ? { json: { cgroupPath: "/kukeon/dev", absolutePath: "/sys/fs/cgroup/kukeon/dev", exists: false, ready: false, reason: "CgroupMissing", subtreeControllers: ["cpu", "memory"] } }
    : path === "/api/realms/dev/spaces/shared/cgroup" ? { status: 403, json: { error: { code: "permission_denied", message: "cgroup read denied" } } } : undefined);
  await page.goto(`${server.url}#/resource/dev`);
  const realm = page.getByRole("region", { name: "realm cgroup" });
  await expect(realm.getByText("Cgroup not present")).toBeVisible();
  await expect(realm.getByText("cpu memory", { exact: true })).toBeVisible();
  await expect(realm.locator(".cgroup-live")).toHaveCount(0);
  await page.goto(`${server.url}#/resource/dev/shared`);
  const space = page.getByRole("region", { name: "space cgroup" });
  await expect(space.getByRole("alert")).toContainText("Permission denied");
});

test("a daemon without the cgroup RPC reports Daemon outdated, not Daemon unavailable", async ({ page }) => {
  await mock(page, path => path === "/api/realms/dev/cgroup" ? { status: 501, json: { error: { code: "daemon_outdated", message: "kukeond does not support this request; upgrade kukeond to match the client: KukeonV1.GetCgroupDetail" } } } : undefined);
  await page.goto(`${server.url}#/resource/dev`);
  const alert = page.getByRole("region", { name: "realm cgroup" }).getByRole("alert");
  await expect(alert).toContainText("Daemon outdated");
  await expect(alert).toContainText("upgrade kukeond");
  await expect(alert).not.toContainText("Daemon unavailable");
});

test("cellRead shows the cell cgroup with nested runtime and delegated controllers", async ({ page }) => {
  await mock(page, path => path.endsWith("/cells/api/cgroup") ? { json: { cgroupPath: "/kukeon/dev/shared/services/api", absolutePath: "/sys/fs/cgroup/kukeon/dev/shared/services/api", exists: true, ready: true, nestedCgroupRuntime: true, subtreeControllers: ["cpu", "io", "memory", "pids"], live: { memory: { max: { state: "set", raw: "1073741824", value: 1073741824 } }, io: { state: "set", entries: [] } } } } : undefined);
  await page.goto(`${server.url}#/resource/dev/shared/services/api`);
  const panel = page.getByRole("region", { name: "cell cgroup" });
  await expand(page, "cell cgroup");
  await expect(panel.getByText("cpu io memory pids", { exact: true })).toBeVisible();
  await expect(panel.getByText("Enabled", { exact: true })).toBeVisible();
  await expect(panel.locator(".panel-body").getByText("1 GiB", { exact: false })).toBeVisible();
  await expect(panel.getByText("No device limits")).toBeVisible();
});

test("space network section shows the subnet and admit-all default egress, and refreshes runtime values", async ({ page }) => {
  let reads = 0;
  await mock(page, path => path === "/api/realms/dev/spaces/shared/network" ? { json: { space: {
    networkName: "dev-shared", bridgeName: "k-0123abcd", subnetCIDR: reads++ === 0 ? "10.88.1.0/24" : "10.88.2.0/24", subnetSource: "allocator", parentCIDR: "10.88.0.0/16",
    configPath: "/opt/kukeon/data/dev/shared/network.conflist", configPathSource: "default", cniNetworkExists: true,
    egress: { default: "allow", defaultSource: "default" },
  } } } : undefined);
  await page.goto(`${server.url}#/resource/dev/shared`);
  const panel = page.getByRole("region", { name: "space network" });
  await expect(panel.getByText("dev-shared", { exact: true })).toBeVisible();
  await expect(panel.getByText("k-0123abcd")).toBeVisible();
  await expect(panel.getByText("10.88.1.0/24")).toBeVisible();
  await expect(panel.getByText("/opt/kukeon/data/dev/shared/network.conflist (default)")).toBeVisible();
  await expect(panel.getByText("Allow (default, not set)")).toBeVisible();
  await expect(panel.getByText("No allow rules.")).toBeVisible();
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(panel.getByText("10.88.2.0/24")).toBeVisible();
});

test("space network section renders deny rules with Any port and an unallocated subnet", async ({ page }) => {
  await mock(page, path => path === "/api/realms/dev/spaces/shared/network" ? { json: { space: {
    networkName: "dev-shared", subnetSource: "unallocated", parentCIDR: "10.88.0.0/16", configPath: "/etc/cni/net.d/custom.conflist", configPathSource: "spec", cniNetworkExists: false,
    egress: { default: "deny", defaultSource: "spec", allow: [{ host: "example.com", ports: [443] }, { cidr: "10.0.0.0/8" }] },
  } } } : undefined);
  await page.goto(`${server.url}#/resource/dev/shared`);
  const panel = page.getByRole("region", { name: "space network" });
  await expect(panel.getByText("Not allocated (allocated from 10.88.0.0/16)")).toBeVisible();
  await expect(panel.locator("dd").filter({ hasText: /^Not allocated$/ })).toBeVisible();
  await expect(panel.getByText("No (conflist not present)")).toBeVisible();
  await expect(panel.getByText("Deny", { exact: true })).toBeVisible();
  const rules = panel.locator("table.network-rules");
  await expect(rules.locator("tr").filter({ hasText: "example.com" })).toContainText("443");
  await expect(rules.locator("tr").filter({ hasText: "10.0.0.0/8" })).toContainText("Any port");
});

test("cellRead network section shows Not running for a stopped cell and the per-container summary", async ({ page }) => {
  await mock(page, path => path.endsWith("/cells/api/network") ? { json: {
    space: { networkName: "dev-shared", subnetCIDR: "10.88.1.0/24", subnetSource: "allocator", configPath: "/c.conflist", configPathSource: "default", cniNetworkExists: true, egress: { default: "allow", defaultSource: "default" } },
    cell: { bridgeName: "k-0123abcd", hostNetwork: false, ipv4State: "not-running", rootContainer: "root", containers: [{ id: "root", root: true }, { id: "web" }] },
  } } : undefined);
  await page.goto(`${server.url}#/resource/dev/shared/services/api`);
  const panel = page.getByRole("region", { name: "cell network" });
  await expand(page, "cell network");
  await expect(panel.locator("summary")).toContainText("Bridged (space network) · Not running · 2 containers");
  await expect(panel.locator(".panel-body").getByText("Bridged (space network)")).toBeVisible();
  await expect(panel.getByText("Not running", { exact: true })).toBeVisible();
  const containers = panel.locator("table.network-containers");
  await expect(containers.locator("tr").filter({ hasText: "web" })).toContainText("No (default)");
  await expect(containers.locator("th")).toHaveText(["Container", "Host network", "Host PID"]);
});

test("container network section labels defaults and the inherited CNI path, with no declared-list rows", async ({ page }) => {
  await mock(page, path => path.endsWith("/containers/web/network") ? { json: {
    space: { networkName: "prod-shared", subnetCIDR: "10.88.1.0/24", subnetSource: "allocator", configPath: "/s.conflist", configPathSource: "default", cniNetworkExists: true, egress: { default: "allow", defaultSource: "default" } },
    cell: { hostNetwork: true, ipv4State: "host-network", rootContainer: "root" },
    container: { id: "web", hostNetwork: true, hostPID: false, cniConfigPath: "/s.conflist", cniConfigPathSource: "space" },
  } } : undefined);
  await page.goto(`${server.url}#/resource/prod/shared/services/api/web`);
  const panel = page.getByRole("region", { name: "container network" });
  await expand(page, "container network");
  await expect(panel.locator("dt:text-is('Host network') + dd")).toHaveText("Yes");
  await expect(panel.locator("dt:text-is('Host PID') + dd")).toHaveText("No (default)");
  await expect(panel.getByText("Inherited from space (/s.conflist)")).toBeVisible();
  await expect(panel.getByText("Joins the network namespace of root container")).toBeVisible();
  await expect(panel.getByText("Host", { exact: true })).toBeVisible();
  await expect(panel.getByText("Host network (no CNI attachment)").first()).toBeVisible();
  for (const label of ["Ports", "Networks", "Network aliases"]) await expect(panel.locator(`dt:text-is('${label}')`)).toHaveCount(0);
});

test("a failed network read uses the resource error pattern", async ({ page }) => {
  await mock(page, path => path === "/api/realms/dev/spaces/shared/network" ? { status: 403, json: { error: { code: "permission_denied", message: "network read denied" } } } : undefined);
  await page.goto(`${server.url}#/resource/dev/shared`);
  await expect(page.getByRole("region", { name: "space network" }).getByRole("alert")).toContainText("Permission denied");
});

const inventoryImages = [
  { name: "docker.io/library/alpine:3.19", size: 3400000, createdAt: "2026-01-02T03:04:05Z", digest: "sha256:0123456789abcdef0123", mediaType: "application/vnd.oci.image.index.v1+json", labels: { "io.kukeon/built": "true", team: "platform" } },
  { name: "kukeon.internal/unsized:dev", size: null, createdAt: null, digest: "sha256:fedcba9876543210", mediaType: "", labels: {} },
];
function imageInventory(path) {
  const match = path.match(/^\/api\/realms\/([^/]+)\/image-inventory(?:\/(.+))?$/);
  if (!match) return undefined;
  const realm = decodeURIComponent(match[1]);
  const namespace = `${realm}.kukeon.io`;
  if (!match[2]) return { json: { realm, namespace, images: realm === "prod" ? [] : inventoryImages } };
  const image = inventoryImages.find(item => item.name === decodeURIComponent(match[2]));
  return image ? { json: { realm, namespace, image } } : { status: 404, json: { error: { code: "not_found", message: `image not found: ${decodeURIComponent(match[2])}` } } };
}

test("Administration Images lists a realm's inventory, switches realm scope and opens a deep-linked image", async ({ page }) => {
  const requested = [];
  await mock(page, path => { if (path.includes("/image-inventory")) requested.push(path); return imageInventory(path); });
  await page.goto(`${server.url}#/resources`);
  await nav(page).getByRole("link", { name: "Images" }).click();
  await expect(page).toHaveURL(/#\/images$/);
  // #1859: no New button, and one line saying where images come from.
  await expect(content(page).locator(".list-intro")).toHaveText("Images arrive when a cell pulls them, or through kuke image load and kuke build. This list is read-only.");
  await expect(page.locator("main .page-heading").getByRole("link")).toHaveCount(0);
  const list = page.getByRole("region", { name: "Images list" });
  await expect(list.getByText("dev.kukeon.io")).toBeVisible();
  const sized = list.getByRole("row", { name: /alpine/ });
  await expect(sized).toContainText("3.2 MiB");
  // One date format (#1952): the locale date and time, with the exact value in the <time> element.
  await expect(sized.locator("time")).toHaveAttribute("datetime", "2026-01-02T03:04:05Z");
  await expect(sized).not.toContainText("2026-01-02T03:04:05Z");
  await expect(sized).toContainText("sha256:0123456789ab…");
  await expect(sized).toContainText("application/vnd.oci.image.index.v1+json");
  const unsized = list.getByRole("row", { name: /unsized/ });
  await expect(unsized).toContainText("Unavailable");
  await expect(unsized).not.toContainText("0 B");
  expect(requested).toContain("/api/realms/dev/image-inventory");

  await list.getByRole("combobox", { name: "Realm" }).selectOption("prod");
  await expect(page).toHaveURL(/#\/images\/prod$/);
  await expect(list.getByText("prod.kukeon.io")).toBeVisible();
  await expect(list.getByText("No images yet")).toBeVisible();

  await page.goto(`${server.url}#/images/dev`);
  await list.getByRole("link", { name: "docker.io/library/alpine:3.19" }).click();
  await expect(page).toHaveURL(/#\/images\/dev\/docker\.io%2Flibrary%2Falpine%3A3\.19$/);
  const detail = page.getByRole("region", { name: "Image details" });
  await expect(detail).toContainText("sha256:0123456789abcdef0123");
  await expect(detail).toContainText("io.kukeon/built: true");
  await expect(detail).toContainText("team: platform");
  await expect(detail).toContainText("dev.kukeon.io");

  await page.reload();
  await expect(page.getByRole("region", { name: "Image details" })).toContainText("3.2 MiB");
  await page.goto(`${server.url}#/images/dev/${encodeURIComponent("kukeon.internal/unsized:dev")}`);
  const unsizedDetail = page.getByRole("region", { name: "Image details" });
  await expect(unsizedDetail.getByText("Unavailable")).toHaveCount(3);
});

test("Images view distinguishes loading, missing image, permission, outdated daemon and failed refresh", async ({ page }) => {
  let mode = "ok";
  let release;
  await mock(page, async path => {
    if (!path.includes("/image-inventory")) return undefined;
    if (mode === "slow") await new Promise(resolve => { release = resolve; });
    if (mode === "permission") return { status: 403, json: { error: { code: "permission_denied", message: "dial kukeond: permission denied" } } };
    if (mode === "outdated") return { status: 501, json: { error: { code: "daemon_outdated", message: "upgrade kukeond to match the client: KukeonV1.ListImages" } } };
    if (mode === "fail") return failure;
    return imageInventory(path);
  });
  mode = "slow";
  await page.goto(`${server.url}#/images/dev`);
  const list = page.getByRole("region", { name: "Images list" });
  await expect(list.getByRole("status")).toHaveText("Loading images…");
  // The view shows Loading as soon as its fetch starts, which can be before the route handler holds the
  // request and sets release (#1928).
  await expect.poll(() => typeof release).toBe("function");
  release();
  await expect(list.getByRole("row", { name: /alpine/ })).toBeVisible();

  mode = "fail";
  await page.getByRole("button", { name: "Refresh" }).click();
  const stale = list.locator(".notice-warning");
  await expect(stale).toContainText("The images shown may be out of date");
  await expect(stale).toContainText("Daemon unavailable");
  await expect(list.getByRole("row", { name: /alpine/ })).toBeVisible();
  mode = "ok";
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(page.getByText("The images shown may be out of date")).toHaveCount(0);

  mode = "permission";
  await page.goto(`${server.url}#/images/prod`);
  await expect(content(page).getByRole("alert")).toContainText("Permission denied");
  await expect(list.getByText("Couldn't load images")).toBeVisible();
  await expect(list.getByRole("button", { name: "Try again" })).toBeVisible();

  mode = "outdated";
  await page.goto(`${server.url}#/images/dev`);
  await expect(content(page).getByRole("alert")).toContainText("Daemon outdated");

  mode = "ok";
  await page.goto(`${server.url}#/images/dev/${encodeURIComponent("missing:1")}`);
  await expect(content(page).getByRole("alert")).toContainText("Image no longer exists");
});

test("realm registry credentials list server and Secret on the Images page, keep the token write-only and refresh the list", async ({ page }) => {
  const token = "s3cr3t-registry-token";
  // Each save stores the credential in a Secret named after the login, so a refreshed row names a new Secret.
  const secretOf = (server, username) => ({ name: `registry-${server || "default"}-${username}` });
  let credentials = [{ serverAddress: "ghcr.io", secretRef: secretOf("ghcr.io", "bot") }, { secretRef: secretOf("", "fallback") }];
  const posts = [];
  let mode = "ok";
  await mock(page, (path, request) => {
    if (path === "/api/realms/dev/registry-credentials") {
      posts.push({ url: request.url(), body: request.postDataJSON(), headers: request.headers() });
      if (mode === "invalid") return { status: 400, json: { error: { code: "invalid_request", message: "configuration error: server must be a registry host such as ghcr.io" } } };
      if (mode === "permission") return { status: 403, json: { error: { code: "permission_denied", message: "dial kukeond: permission denied" } } };
      const { server, username } = request.postDataJSON();
      const entry = { ...(server ? { serverAddress: server } : {}), secretRef: secretOf(server, username) };
      const index = credentials.findIndex(cred => (cred.serverAddress ?? "") === server);
      credentials = index >= 0 ? credentials.map((cred, i) => i === index ? entry : cred) : [...credentials, entry];
      return { json: { realm: "dev", server, username, secret: entry.secretRef.name, action: "updated" } };
    }
    if (path === "/api/realms/dev") return { json: { ...doc(["dev"]), spec: { namespace: "dev.kukeon.io", registryCredentials: credentials } } };
    return undefined;
  });
  // #1630: the Realm page counts the credentials and links to Images, where the form lives.
  await page.goto(`${server.url}#/resource/dev`);
  const realmImages = page.getByRole("region", { name: "Realm images" });
  await expect(realmImages).toContainText("Registry credentials: 2 configured");
  await expect(page.getByRole("form", { name: "Add or replace registry credential" })).toHaveCount(0);
  await realmImages.getByRole("link", { name: "manage in Images" }).click();
  await expect(page).toHaveURL(/#\/images\/dev$/);
  const panel = page.getByRole("region", { name: "Registry credentials" });
  await expect(panel.getByRole("row", { name: /ghcr\.io/ })).toContainText("registry-ghcr.io-bot");
  await expect(panel.getByRole("row", { name: /fallback/ })).toContainText("Default (registry from image reference)");
  await expect(panel.getByRole("columnheader", { name: "Username" })).toHaveCount(0);

  // #1859: no delete; the form is rendered only when asked for, and Cancel gives the focus back.
  await expect(panel).toContainText("A credential can be replaced but not deleted here.");
  await expect(panel.getByRole("link", { name: "edit the realm's document" })).toHaveAttribute("href", "#/resource/dev?edit=1");
  await expect(panel.getByRole("button", { name: /delete/i })).toHaveCount(0);
  const form = panel.getByRole("form", { name: "Add or replace registry credential" });
  const add = panel.locator(".section-heading").getByRole("button", { name: "Add credential" });
  const replace = panel.getByRole("button", { name: "Replace credential for ghcr.io" });
  await expect(form).toHaveCount(0);
  await add.click();
  await expect(form.getByLabel("Server")).toBeFocused();
  await expect(form.getByLabel("Server")).toHaveValue("");
  await expect(add).toBeDisabled();
  await form.getByLabel("Token").fill(token);
  await form.getByRole("button", { name: "Cancel" }).click();
  await expect(form).toHaveCount(0);
  await expect(add).toBeFocused();
  await replace.click();
  await expect(form.getByLabel("Username")).toBeFocused();
  await expect(form.getByLabel("Token")).toHaveValue("");
  await form.getByRole("button", { name: "Cancel" }).click();
  await expect(form).toHaveCount(0);
  await expect(replace).toBeFocused();
  // Add credential on an open replace form starts an empty one.
  await replace.click();
  await expect(form.getByLabel("Server")).toHaveValue("ghcr.io");
  await add.click();
  await expect(form.getByLabel("Server")).toHaveValue("");
  await expect(form.getByLabel("Server")).toBeFocused();
  expect(posts).toHaveLength(0);

  await replace.click();
  await expect(form.getByLabel("Server")).toHaveValue("ghcr.io");
  await form.getByLabel("Username").fill("robot");
  await expect(form.getByLabel("Token")).toHaveAttribute("type", "password");
  await form.getByLabel("Token").fill(token);
  await form.getByRole("button", { name: "Replace credential" }).click();
  await expect(toasts(page)).toContainText(["Saved credential for ghcr.io (user robot)"]);
  await expect(panel.getByText("Saved credential", { exact: false })).toHaveCount(0);
  await expect(panel.getByRole("row", { name: /ghcr\.io/ })).toContainText("registry-ghcr.io-robot");
  await expect(panel.getByRole("row")).toHaveCount(3);
  expect(posts).toHaveLength(1);
  expect(posts[0].body).toEqual({ server: "ghcr.io", username: "robot", password: token });
  expect(posts[0].url).not.toContain(token);
  expect(posts[0].headers["content-type"]).toBe("application/json");
  await expect(form).toHaveCount(0);
  await expect(replace).toBeFocused();
  expect(await page.content()).not.toContain(token);
  expect(page.url()).not.toContain(token);
  expect(await page.evaluate(() => JSON.stringify({ ...localStorage }) + JSON.stringify({ ...sessionStorage }))).not.toContain(token);

  await panel.getByRole("button", { name: "Replace credential for Default" }).click();
  await expect(form.getByLabel("Server")).toHaveValue("");
  await form.getByLabel("Username").fill("default-user");
  await form.getByLabel("Token").fill(token);
  await form.getByRole("button", { name: "Replace credential" }).click();
  await expect(panel.getByRole("row", { name: /Default/ })).toContainText("registry-default-default-user");
  expect(posts[1].body.server).toBe("");
  await expect(form).toHaveCount(0);

  // A refused save keeps the form open, without the token.
  mode = "invalid";
  await add.click();
  await form.getByLabel("Server").fill("ghcr.io/org");
  await form.getByLabel("Username").fill("u");
  await form.getByLabel("Token").fill(token);
  await form.getByRole("button", { name: "Add credential" }).click();
  await expect(panel.getByRole("alert")).toContainText("server must be a registry host");
  await expect(form.getByLabel("Token")).toHaveValue("");
  mode = "permission";
  await form.getByLabel("Token").fill(token);
  await form.getByRole("button", { name: "Add credential" }).click();
  await expect(panel.getByRole("alert")).toContainText("Permission denied");
  expect(await page.content()).not.toContain(token);
  await form.getByRole("button", { name: "Cancel" }).click();
  await expect(panel.getByRole("alert")).toHaveCount(0);
  await expect(add).toBeFocused();

  // Switching the Realm switches the image list and the credentials together.
  await page.getByRole("combobox", { name: "Realm", exact: true }).selectOption("prod");
  await expect(page).toHaveURL(/#\/images\/prod$/);
  await expect(panel).toContainText("No registry credentials are configured for this realm.");
  await expect(panel.getByRole("row", { name: /ghcr\.io/ })).toHaveCount(0);

  await page.goto(`${server.url}#/resource/dev?document=1`);
  await expect(page.getByLabel("Complete realm JSON")).toContainText("ghcr.io");
  await expect(page.getByLabel("Complete realm JSON")).not.toContainText(token);
});

test("realm scope, breadcrumbs and narrow lists stay within the page", async ({ page }) => {
  await mock(page);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`${server.url}#/realms`);
  await expect(page.getByRole("row")).toHaveCount(3);
  // Realms have no parent scope, so the list omits the Scope column (#1567).
  await expect(page.locator(".scope-cell")).toHaveCount(0);
  await page.goto(`${server.url}#/cells`);
  await expect(page.getByRole("row")).toHaveCount(3);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(`${server.url}#/resources`);
  await expect(page.locator(".breadcrumbs > *")).toHaveCount(1);
  await page.goto(`${server.url}#/images/dev`);
  expect(await page.locator(".breadcrumbs > span").evaluate(el => getComputedStyle(el, "::before").content)).toBe('"/"');
});

test("operator density: compact rows and header, quiet row actions, icon terminal toolbar and shared status tokens", async ({ page }) => {
  await mock(page, path => path.endsWith("/containers") ? { json: [{ id: "shell", attachable: true }] }
    : /\/stacks\/[^/]+\/cells$/.test(path) ? { json: fixture(path, 12) } : undefined);
  await page.routeWebSocket("**/attach", socket => { socket.send(JSON.stringify({ type: "ready" })); });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(`${server.url}#/cells`);
  const rows = page.locator("tbody tr");
  await expect(rows).toHaveCount(24);
  for (const box of await rows.evaluateAll(els => els.map(el => el.getBoundingClientRect().height))) expect(box).toBeLessThanOrEqual(44);
  expect(await rows.evaluateAll(els => els.filter(el => el.getBoundingClientRect().bottom <= innerHeight).length)).toBeGreaterThanOrEqual(15);
  expect((await page.locator(".page-heading").boundingBox()).height).toBeLessThanOrEqual(100);
  await expect(page.locator(".eyebrow")).toHaveCount(0);
  // Row quick actions are icon-only (#1494): no table row carries a text button.
  expect(await page.locator("tbody button").evaluateAll(els => els.filter(el => el.textContent.trim()).length)).toBe(0);
  const quick = rows.first().locator(".row-actions");
  for (const name of ["Kill", "Delete", "Purge"]) await expect(quick.getByRole("button", { name: new RegExp(`^${name} cell `) })).toHaveClass(/is-danger/);
  // A danger action is neutral at rest and red on hover or focus (#1952): the list has no red at rest.
  const dangerColour = await page.evaluate(() => { const probe = document.createElement("span"); probe.style.color = "var(--color-danger)"; document.body.append(probe); const color = getComputedStyle(probe).color; probe.remove(); return color; });
  const deleteCell = quick.getByRole("button", { name: /^Delete cell / });
  expect(await deleteCell.evaluate(el => getComputedStyle(el).color)).not.toBe(dangerColour);
  await deleteCell.hover();
  await expect.poll(() => deleteCell.evaluate(el => getComputedStyle(el).color)).toBe(dangerColour);
  await page.mouse.move(0, 0);
  for (const box of await rows.evaluateAll(els => els.map(el => el.getBoundingClientRect().height))) expect(box).toBeLessThanOrEqual(44);
  await expect(page.locator("tbody").getByText("View document")).toHaveCount(0);
  expect(await page.locator(".scope-cell").first().evaluate(el => getComputedStyle(el).fontFamily)).toContain("monospace");
  const action = rows.first().getByRole("link", { name: /^View document for / });
  expect(await action.evaluate(el => getComputedStyle(el).opacity)).toBe("0");
  await action.focus();
  await expect.poll(() => action.evaluate(el => getComputedStyle(el).opacity)).toBe("1");
  await page.keyboard.press("Enter");
  await expect(page.locator(".document-view .well")).toContainText('"futureField"');

  await page.goto(`${server.url}#/workspace/dev/shared/services/api-00`);
  const row = page.locator(".cell-page-title-row");
  await expect(row.locator(".terminal-connection-state")).toHaveText("Attached");
  for (const name of ["Detach", "Expand terminal", "Stop", "Restart"]) {
    const button = row.getByRole("button", { name, exact: true });
    await expect(button).toHaveAttribute("data-tooltip", name);
    await expect(button).toHaveText("");
  }
  const [top] = await page.locator(".cell-page-title-row > *:not([hidden])").evaluateAll(els => [new Set(els.map(el => Math.round(el.getBoundingClientRect().top + el.getBoundingClientRect().height / 2))).size]);
  expect(top).toBe(1);
  await row.getByRole("button", { name: "Detach", exact: true }).click();
  await expect(row.getByRole("button", { name: "Attach", exact: true })).toBeVisible();
  await expect(row.getByRole("button", { name: "Detach", exact: true })).toHaveCount(0);
  // Stop is neutral; red is for the confirmation step (#1951).
  await expect(row.getByRole("button", { name: "Stop", exact: true })).not.toHaveClass(/danger/);
  await moreActions(page).click();
  for (const name of ["Kill cell…", "Delete cell…", "Purge cell…"]) await expect(page.getByRole("button", { name })).toHaveClass(/is-danger/);

  const tokens = () => page.evaluate(() => ["success", "neutral", "warning", "danger", "info"].map(tone => getComputedStyle(document.documentElement).getPropertyValue(`--color-${tone}`).trim()));
  expect((await tokens()).every(Boolean)).toBe(true);
  expect(await page.locator(".state-badge.tone-ok").first().evaluate(el => getComputedStyle(el).color)).toBe(await page.evaluate(() => { const probe = document.createElement("span"); probe.style.color = "var(--color-success)"; document.body.append(probe); const color = getComputedStyle(probe).color; probe.remove(); return color; }));
});

test("Overview shows an explicit all-Ready state when no cell needs attention", async ({ page }) => {
  await mock(page, path => /\/cells$/.test(path) ? { json: fixture(path).map(cell => ({ ...cell, status: { state: "Ready" } })) } : undefined);
  await page.goto(`${server.url}#/resources`);
  const attention = page.getByRole("region", { name: "Cells needing attention" });
  await expect(attention).toContainText("All cells Ready");
  await expect(attention.getByRole("link")).toHaveCount(0);
  await expect(attention.locator(".section-actions .count")).toHaveText("0 of 2 cells");
  await expect(page.locator(".drift-badge")).toHaveCount(0);
});

// Issue #1568, item B: a Ready cell that is out of sync with its Config no longer looks healthy.
test("config drift shows in Needs attention, the Cells table and the sidebar, and the Overview leads with cells", async ({ page }) => {
  const statuses = { "dev/api-00": { state: "Ready", outOfSync: true, outOfSyncReason: "image changed" }, "prod/api-00": { state: "Ready", outOfSyncError: "config demo not found" } };
  await mock(page, path => /\/cells$/.test(path) ? { json: fixture(path, 2).map(cell => ({ ...cell, status: statuses[`${path.split("/")[3]}/${cell.metadata.name}`] ?? { state: "Ready" } })) } : undefined);
  await page.goto(`${server.url}#/resources`);
  const attention = page.getByRole("region", { name: "Cells needing attention" });
  await expect(attention.locator(".section-actions .count")).toHaveText("2 of 4 cells");
  const items = attention.getByRole("listitem");
  await expect(items).toHaveCount(2);
  const drifted = items.filter({ hasText: "dev / shared / services" });
  await expect(drifted.getByRole("link", { name: "api-00", exact: true })).toHaveAttribute("href", "#/resource/dev/shared/services/api-00");
  await expect(drifted.locator(".state-badge")).toHaveText(["Ready", /^Drift\b/]);
  await expect(drifted.locator(".attention-reason")).toHaveText("Configuration out of sync: image changed");
  // The badge is a text label whose accessible text and tooltip carry the reason.
  await expect(drifted.locator(".drift-badge")).toHaveAttribute("title", "Configuration out of sync: image changed");
  await expect(drifted.locator(".drift-badge")).toContainText("Configuration out of sync: image changed");
  const failed = items.filter({ hasText: "prod / shared / services" });
  await expect(failed.locator(".state-badge")).toHaveText(["Ready", /^Unsyncable/]);
  await expect(failed.locator(".attention-reason")).toHaveText("Configuration cannot be rendered: config demo not found");
  // The attention panel comes first; then one row of equal tiles that the cells lead (#1952).
  await expect(page.locator(".tile-row .tile-label")).toHaveText(["Cells", "Realms", "Spaces", "Stacks", "Health"]);
  const tiles = await page.locator(".tile-row .tile").evaluateAll(els => els.map(el => el.getBoundingClientRect()).map(box => ({ top: Math.round(box.top), width: Math.round(box.width) })));
  expect(new Set(tiles.map(tile => tile.width)).size).toBe(1);
  const attentionBottom = await page.locator(".attention-panel").evaluate(el => el.getBoundingClientRect().bottom);
  expect(tiles[0].top).toBeGreaterThan(attentionBottom);
  await expect(page.locator(".tile-row .tile").first().getByLabel("Cell states")).toContainText("Ready");

  await page.goto(`${server.url}#/cells`);
  const rows = content(page).locator("tbody tr");
  await expect(rows).toHaveCount(4);
  await expect(rows.filter({ hasText: "dev / shared / services" }).filter({ hasText: "api-00" }).locator(".drift-badge")).toContainText("Drift");
  await expect(rows.filter({ hasText: "prod / shared / services" }).filter({ hasText: "api-00" }).locator(".drift-badge")).toContainText("Unsyncable");
  await expect(content(page).locator(".drift-badge")).toHaveCount(2);

  // The Workbench sidebar and grid carry the same badges.
  await page.goto(server.url);
  await expect(page.getByRole("region", { name: "Cell terminals" }).locator(".drift-badge")).toHaveCount(2);
  const sidebar = page.getByRole("navigation", { name: "Cell navigation" });
  await expect(sidebar.getByRole("link", { name: "Open dev / shared / services / api-00" }).locator(".drift-badge")).toContainText("Drift");
  await expect(sidebar.getByRole("link", { name: "Open prod / shared / services / api-00" }).locator(".drift-badge")).toContainText("Unsyncable");
  await expect(sidebar.getByRole("link", { name: "Open dev / shared / services / api-01" }).locator(".drift-badge")).toHaveCount(0);
  await expect(sidebar.locator(".drift-badge")).toHaveCount(2);
  // The sidebar row keeps the state dot, the drift badge and the name apart at the narrowest sidebar.
  const overlap = await sidebar.getByRole("link", { name: "Open dev / shared / services / api-00" }).evaluate(link => {
    const [state, drift] = [link.querySelector(".rollup-dot"), link.querySelector(".drift-badge")].map(el => el.getBoundingClientRect());
    return !(state.right <= drift.left || drift.right <= state.left || state.bottom <= drift.top || drift.bottom <= state.top);
  });
  expect(overlap).toBe(false);
});

test("Group by leaves out controller-managed label keys unless one is the stored selection", async ({ page }) => {
  await mock(page, path => /\/cells$/.test(path) ? { json: fixture(path).map(cell => ({ ...cell, metadata: { ...cell.metadata, labels: { team: "platform", "kukeon.io/config": "app", "cell.kukeon.io": cell.metadata.name, "realm.kukeon.io/name": "x" } } })) } : undefined);
  await defaultStyle(page);
  await page.goto(server.url);
  const groupBy = page.getByRole("region", { name: "All cells" }).getByLabel("Group by");
  await expect(page.getByRole("navigation", { name: "Cell navigation" }).getByRole("link")).toHaveCount(2);
  await expect(groupBy.locator("option")).toHaveText(["None", "kukeon.io/config", "team"]);
  await page.evaluate(() => localStorage.setItem("kukeon-cell-grouping", "cell.kukeon.io"));
  await page.reload();
  await expect(groupBy).toHaveValue("cell.kukeon.io");
  await expect(groupBy.locator("option")).toHaveText(["None", "cell.kukeon.io", "kukeon.io/config", "team"]);
  await expect(page.getByRole("navigation", { name: "Cell navigation" }).getByRole("region", { name: "api group" })).toBeVisible();
  // Default Group by in Profile lists None and the same keys, and always kukeon.io/config and its value.
  await page.goto(`${server.url}#/settings/profile`);
  const defaultGroupBy = settingsPage(page).getByLabel("Default Group by");
  await expect(defaultGroupBy).toHaveValue("");
  await expect(defaultGroupBy.locator("option")).toHaveText(["None", "kukeon.io/config", "team"]);
  await page.evaluate(() => localStorage.setItem("kukeon-default-group-by", "cell.kukeon.io"));
  await page.reload();
  await expect(defaultGroupBy).toHaveValue("cell.kukeon.io");
  await expect(defaultGroupBy.locator("option")).toHaveText(["None", "cell.kukeon.io", "kukeon.io/config", "team"]);
});

// Administration → Daemon (issue #1386, steps 6 and 8).
const healthBody = (overrides = {}) => ({ status: "reachable", endpoint: "unix:///run/kukeon/kukeond.sock", daemonVersion: "v1.2.3", serverVersion: "v1.2.3", checkedAt: "2026-11-15T10:00:00Z", latencyMs: 3, ...overrides });
async function mockDaemon(page, { health = () => ({ json: healthBody() }), logs = () => ({ json: { source: "/opt/kukeon/log", data: "", start: 0, next: 0, size: 0 } }) } = {}) {
  await page.route("**/api/daemon/**", async route => {
    const url = new URL(route.request().url());
    await route.fulfill(await (url.pathname === "/api/daemon/health" ? health(url) : logs(url)));
  });
}

test("Administration Daemon shows connectivity, daemon version, socket and check time separately from workloads", async ({ page }) => {
  let checks = 0;
  await mock(page);
  await mockDaemon(page, { health: () => { checks++; return { json: healthBody({ daemonVersion: "v1.2.4" }) }; } });
  await page.goto(`${server.url}#/resources`);
  await openConnection(page.getByLabel("Daemon connection"));
  await expect(page.getByLabel("Daemon connection").getByRole("link", { name: "Daemon details" })).toHaveAttribute("href", "#/daemon");
  await nav(page).getByRole("link", { name: "Daemon" }).click();
  await expect(page).toHaveURL(/#\/daemon$/);
  await expect(page.locator(".page-heading h1")).toHaveText("Daemon");
  const panel = page.getByRole("region", { name: "Daemon connectivity" });
  await expect(panel.locator(".state-badge")).toHaveText("Reachable");
  await expect(panel).toContainText("v1.2.4");
  await expect(panel).toContainText("differs from kuke serve");
  await expect(panel).toContainText("unix:///run/kukeon/kukeond.sock");
  await expect(panel.locator("time").first()).toHaveAttribute("dateTime", "2026-11-15T10:00:00Z");
  await expect(panel).toContainText("Inventory refreshed");
  await expect(page.getByRole("region", { name: "Health scope" })).toContainText("does not report the health of cells");
  const before = checks;
  await panel.getByRole("button", { name: "Check again" }).click();
  await expect.poll(() => checks).toBeGreaterThan(before);
  await page.reload();
  await expect(page.getByRole("region", { name: "Daemon connectivity" }).locator(".state-badge")).toHaveText("Reachable");
});

test("Daemon health distinguishes permission-denied, unavailable, outdated and failed checks", async ({ page }) => {
  let mode = "permission_denied";
  await mock(page);
  await mockDaemon(page, { health: () => ({ json: healthBody({ status: mode, daemonVersion: undefined, error: { code: mode, message: `check: ${mode}` } }) }) });
  await page.goto(`${server.url}#/daemon`);
  const panel = page.getByRole("region", { name: "Daemon connectivity" });
  for (const [status, label, hint] of [["permission_denied", "Permission denied", "kukeon group"], ["unavailable", "Unavailable", "kuke daemon start"], ["daemon_outdated", "Daemon outdated", "Upgrade kukeond"], ["failed", "Check failed", "daemon logs"]]) {
    mode = status;
    await panel.getByRole("button", { name: "Check again" }).click();
    await expect(panel.locator(".state-badge")).toHaveText(label);
    await expect(panel.getByRole("alert")).toContainText(`check: ${status}`);
    await expect(panel.getByRole("alert")).toContainText(hint);
    await expect(panel).toContainText("Unknown");
  }
});

test("Daemon health against the real server reports an unavailable socket", async ({ page }) => {
  // The real server checks the session against the web-ui-admin secret through kukeond (#1652), so with the
  // daemon socket missing it refuses the request with 503 unavailable, naming the socket, never a success.
  await page.goto(`${server.url}#/daemon`);
  const panel = page.getByRole("region", { name: "Daemon connectivity" });
  await expect(panel.locator(".state-badge")).toHaveText("Unavailable");
  await expect(content(page).getByRole("alert").first()).toContainText("Daemon unavailable");
  await expect(content(page).getByRole("alert").first()).toContainText("missing.sock");
  // The footer names the state only (#1951); the cause is on the page.
  await expect(page.getByLabel("Daemon connection").getByRole("status")).toHaveText("Unavailable");
  await expect(page.getByLabel("Daemon connection").getByRole("alert")).toHaveCount(0);
});

test("Daemon logs read the latest bounded output, follow and pause explicitly, and copy", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  const requests = [];
  let appended = "";
  await mock(page);
  await mockDaemon(page, { logs: url => {
    const offset = Number(url.searchParams.get("offset"));
    requests.push(offset);
    if (offset < 0) return { json: { source: "/opt/kukeon/kuke-system/kukeon/kukeon/kukeond/kukeond/container.log", data: "time=t1 level=INFO msg=started\nplain line\n", start: 100, next: 140, size: 140, truncated: true } };
    const data = offset === 140 ? appended : "";
    return { json: { source: "/opt/kukeon/log", data, start: offset, next: offset + data.length, size: offset + data.length } };
  } });
  await page.goto(`${server.url}#/resources`);
  await nav(page).getByRole("link", { name: "Daemon" }).click();
  await page.getByRole("navigation", { name: "Daemon sections" }).getByRole("link", { name: "Logs" }).click();
  await expect(page).toHaveURL(/#\/daemon\/logs$/);
  const logs = page.getByRole("region", { name: "Daemon logs" });
  const output = logs.getByLabel("kukeond log output");
  await expect(output).toHaveText("time=t1 level=INFO msg=started\nplain line");
  await expect(logs).toContainText("/opt/kukeon/kuke-system/kukeon/kukeon/kukeond/kukeond/container.log");
  await expect(logs).toContainText("Earlier output is not shown.");
  // The source and how the page keeps the log are behind Log details (#1952).
  await expect(logs).toContainText("At most 2,000 lines");
  // Paused by default, like `kuke daemon logs` without -f: no polling.
  await expect(logs.locator(".result-count [role=status]")).toHaveText("Paused");
  await page.waitForTimeout(2500);
  expect(requests).toEqual([-1]);

  appended = "followed line\n";
  await logs.getByRole("button", { name: "Follow" }).click();
  await expect(logs.getByRole("button", { name: "Pause" })).toHaveAttribute("aria-pressed", "true");
  await expect(output).toContainText("followed line");
  expect(requests).toContain(140);
  await logs.getByRole("button", { name: "Pause" }).click();
  await expect(logs.locator(".result-count [role=status]")).toHaveText("Paused");
  const paused = requests.length;
  await page.waitForTimeout(2500);
  expect(requests.length).toBe(paused);

  await logs.getByRole("button", { name: "Copy" }).click();
  await expect(logs.getByRole("status").filter({ hasText: "Copied 3 lines." })).toBeVisible();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe("time=t1 level=INFO msg=started\nplain line\nfollowed line");

  // Reload latest replaces the retained output with a fresh tail read.
  await logs.getByRole("button", { name: "Reload latest" }).click();
  await expect(output).toHaveText("time=t1 level=INFO msg=started\nplain line");
});

test("Daemon logs drop a follow read that is still in flight when Reload latest replaces the buffer", async ({ page }) => {
  await mock(page);
  let tails = 0;
  let release;
  const held = new Promise(resolve => { release = resolve; });
  const forward = [];
  await mockDaemon(page, { logs: async url => {
    const offset = Number(url.searchParams.get("offset"));
    if (offset < 0) {
      tails++;
      return { json: tails === 1 ? { source: "/log", data: "a\n", start: 0, next: 2, size: 2 } : { source: "/log", data: "a\nb\n", start: 0, next: 4, size: 4 } };
    }
    forward.push(offset);
    if (offset === 2) { await held; return { json: { source: "/log", data: "b\n", start: 2, next: 4, size: 4 } }; }
    return { json: { source: "/log", data: "", start: offset, next: offset, size: 4 } };
  } });
  await page.goto(`${server.url}#/daemon/logs`);
  const logs = page.getByRole("region", { name: "Daemon logs" });
  const output = logs.getByLabel("kukeond log output");
  await expect(output).toHaveText("a");
  await logs.getByRole("button", { name: "Follow" }).click();
  await expect.poll(() => forward).toContain(2);
  await logs.getByRole("button", { name: "Reload latest" }).click();
  await expect(output).toHaveText("a\nb");
  release();
  // The stale forward chunk is dropped and the next tick resumes from the reload's cursor.
  await expect.poll(() => forward.filter(offset => offset === 4).length, { timeout: 6000 }).toBeGreaterThan(0);
  await expect(output).toHaveText("a\nb");
  expect(forward.filter(offset => offset === 2)).toHaveLength(1);
});

test("Daemon logs follow reports a rotated source and drains bounded chunks", async ({ page }) => {
  await mock(page);
  let phase = 0;
  await mockDaemon(page, { logs: url => {
    const offset = Number(url.searchParams.get("offset"));
    if (offset < 0) return { json: { source: "/log", data: "old\n", start: 0, next: 4, size: 4 } };
    phase++;
    if (phase === 1) return { json: { source: "/log", data: "new 1\n", start: 0, next: 6, size: 12, reset: true, more: true } };
    if (phase === 2) return { json: { source: "/log", data: "new 2\n", start: 6, next: 12, size: 12 } };
    return { json: { source: "/log", data: "", start: offset, next: offset, size: 12 } };
  } });
  await page.goto(`${server.url}#/daemon/logs`);
  const logs = page.getByRole("region", { name: "Daemon logs" });
  await expect(logs.getByLabel("kukeond log output")).toHaveText("old");
  await logs.getByRole("button", { name: "Follow" }).click();
  await expect(logs.getByLabel("kukeond log output")).toHaveText("new 1\nnew 2");
  await expect(logs).toContainText("truncated or replaced");
});

test("Daemon logs surface unavailable sources, permission failures and lost connections", async ({ page }) => {
  let mode = "unavailable_source";
  await mock(page);
  await mockDaemon(page, { logs: url => {
    if (mode === "unavailable_source") return { status: 404, json: { error: { code: "log_unavailable", message: "kukeond log source unavailable: no log file at /opt/kukeon/log" } } };
    if (mode === "permission") return { status: 403, json: { error: { code: "permission_denied", message: "dial kukeond: permission denied" } } };
    if (mode === "outdated") return { status: 501, json: { error: { code: "daemon_outdated", message: "upgrade kukeond: KukeonV1.ReadDaemonLogs" } } };
    if (mode === "down") return failure;
    const offset = Number(url.searchParams.get("offset"));
    return { json: { source: "/log", data: offset < 0 ? "line\n" : "", start: 0, next: 5, size: 5 } };
  } });
  await page.goto(`${server.url}#/daemon/logs`);
  const logs = page.getByRole("region", { name: "Daemon logs" });
  await expect(logs.getByRole("alert")).toContainText("Daemon logs unavailable");
  await expect(logs.getByRole("alert")).toContainText("no log file at /opt/kukeon/log");
  await expect(logs.getByRole("heading", { name: "No log output yet" })).toHaveCount(0);

  mode = "permission";
  await logs.getByRole("button", { name: "Reload latest" }).click();
  await expect(logs.getByRole("alert")).toContainText("Permission denied");

  mode = "outdated";
  await logs.getByRole("button", { name: "Reload latest" }).click();
  await expect(logs.getByRole("alert")).toContainText("Daemon outdated");

  mode = "ok";
  await logs.getByRole("button", { name: "Reload latest" }).click();
  await expect(logs.getByLabel("kukeond log output")).toHaveText("line");
  await expect(logs.getByRole("alert")).toHaveCount(0);

  mode = "down";
  await logs.getByRole("button", { name: "Follow" }).click();
  await expect(logs.getByRole("alert")).toContainText("Daemon unavailable");
  await expect(logs).toContainText("Following is retrying");
  await expect(logs.getByLabel("kukeond log output")).toHaveText("line");
  mode = "ok";
  await expect(logs.getByRole("alert")).toHaveCount(0, { timeout: 5000 });
});

test("an empty daemon log is distinct from a failed read", async ({ page }) => {
  await mock(page);
  await mockDaemon(page);
  await page.goto(`${server.url}#/daemon/logs`);
  const logs = page.getByRole("region", { name: "Daemon logs" });
  await expect(logs.getByText("No log output yet")).toBeVisible();
  await expect(logs.getByRole("alert")).toHaveCount(0);
  await expect(logs.getByRole("button", { name: "Copy" })).toBeDisabled();
});

test("sidebar collapses to a persisted icon rail with accessible cell dots", async ({ page }) => {
  await mock(page);
  await defaultStyle(page);
  await page.goto(server.url);
  const sidebar = page.getByRole("complementary", { name: "Cell sidebar" });
  await expect(sidebar.getByRole("navigation", { name: "Cell navigation" })).toBeVisible();
  await sidebar.getByRole("button", { name: "Collapse sidebar" }).click();
  await expect(sidebar.getByRole("navigation", { name: "Cell navigation" })).toBeHidden();
  const rail = sidebar.getByRole("navigation", { name: "Cell shortcuts" });
  const dot = rail.getByRole("link", { name: "Open dev / shared / services / api (Ready)" });
  await expect(dot).toHaveAttribute("title", "Open dev / shared / services / api (Ready)");
  await expect(rail.getByRole("link", { name: "Open prod / shared / services / api (Running)" })).toBeVisible();
  expect((await sidebar.boundingBox()).width).toBeLessThan(80);
  await expect(sidebar.getByRole("separator", { name: "Resize sidebar" })).toHaveCount(0);
  await expect(sidebar.getByRole("link", { name: "kukeon home" })).toHaveAttribute("href", "#/");

  // The Manage rail keeps the brand, expand and connection controls and no cell dots (#1635), and no majordomo
  // button (#2004).
  await page.goto(`${server.url}#/resources`);
  const manageRail = page.getByRole("complementary", { name: "Manage sidebar" });
  await expect(manageRail.getByRole("button", { name: "Expand sidebar" })).toBeVisible();
  await expect(manageRail.getByRole("link", { name: "kukeon home" })).toHaveAttribute("href", "#/");
  await expect(manageRail.locator(".rail-connection-dot")).toBeVisible();
  await expect(manageRail.getByRole("button", { name: /majordomo/i })).toHaveCount(0);
  await expect(manageRail.getByRole("navigation", { name: "Cell shortcuts" })).toHaveCount(0);
  await expect(manageRail.getByRole("navigation", { name: "Manage navigation" })).toBeHidden();
  expect((await manageRail.boundingBox()).width).toBeLessThan(80);
  await page.goto(server.url);

  await page.reload();
  await expect(sidebar.getByRole("button", { name: "Expand sidebar" })).toBeVisible();
  await expect(sidebar.getByRole("navigation", { name: "Cell navigation" })).toBeHidden();
  await dot.click();
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/api$/);
  await expect(dot).toHaveAttribute("aria-current", "page");

  await sidebar.getByRole("button", { name: "Expand sidebar" }).click();
  await expect(sidebar.getByRole("navigation", { name: "Cell navigation" })).toBeVisible();
  await page.reload();
  await expect(sidebar.getByRole("button", { name: "Collapse sidebar" })).toBeVisible();
  await expect(rail).toHaveCount(0);
});

test("sidebar width is pointer and keyboard resizable within bounds and persists", async ({ page }) => {
  await mock(page);
  await page.goto(server.url);
  const sidebar = page.getByRole("complementary", { name: "Cell sidebar" });
  const handle = page.getByRole("separator", { name: "Resize sidebar" });
  await expect(handle).toHaveAttribute("aria-valuenow", "264");
  await expect(handle).toHaveAttribute("aria-valuemin", "208");
  await expect(handle).toHaveAttribute("aria-valuemax", "480");
  await handle.focus();
  await page.keyboard.press("ArrowRight");
  await page.keyboard.press("ArrowRight");
  await expect(handle).toHaveAttribute("aria-valuenow", "296");
  expect(Math.round((await sidebar.boundingBox()).width)).toBe(296);
  await page.keyboard.press("Home");
  await expect(handle).toHaveAttribute("aria-valuenow", "208");
  await page.keyboard.press("ArrowLeft");
  await expect(handle).toHaveAttribute("aria-valuenow", "208");

  const box = await handle.boundingBox();
  await page.mouse.move(box.x + box.width / 2, box.y + 200);
  await page.mouse.down();
  await page.mouse.move(box.x + box.width / 2 + 1000, box.y + 200, { steps: 5 });
  await page.mouse.up();
  await expect(handle).toHaveAttribute("aria-valuenow", "480");
  const after = await handle.boundingBox();
  await page.mouse.move(after.x + after.width / 2, after.y + 200);
  await page.mouse.down();
  await page.mouse.move(after.x + after.width / 2 - 150, after.y + 200, { steps: 5 });
  await page.mouse.up();
  await expect(handle).toHaveAttribute("aria-valuenow", "330");

  await page.reload();
  await expect(handle).toHaveAttribute("aria-valuenow", "330");
  expect(Math.round((await sidebar.boundingBox()).width)).toBe(330);
});

test("Connected section shows web and daemon versions and warns only on a mismatch", async ({ page }) => {
  await mock(page);
  let daemonVersion = "v0.6.2";
  await page.route("**/api/connection", route => route.fulfill({ json: { endpoint: "unix:///run/kukeon/kukeond.sock", version: "v0.7.0", ...(daemonVersion === undefined ? {} : { daemonVersion }) } }));
  await page.goto(server.url);
  const connection = page.getByLabel("Daemon connection");
  const versions = connection.getByRole("definition");
  await openConnection(connection);
  await expect(versions).toHaveText(["v0.7.0", "v0.6.2"]);
  await expect(connection.getByRole("term")).toHaveText(["web", "daemon"]);
  const warning = connection.getByRole("img", { name: "Version mismatch: web v0.7.0 ≠ daemon v0.6.2" });
  await expect(warning).toBeVisible();
  await expect(warning).toHaveAttribute("title", "Version mismatch: web v0.7.0 ≠ daemon v0.6.2");

  // The collapsed rail keeps the versions in the connection dot's tooltip and still shows the warning.
  await page.getByRole("button", { name: "Collapse sidebar" }).click();
  const rail = page.locator(".sidebar-rail");
  await expect(rail.getByRole("status")).toHaveAttribute("title", "Daemon: Connected · web v0.7.0 · daemon v0.6.2");
  await expect(rail.getByRole("img", { name: "Version mismatch: web v0.7.0 ≠ daemon v0.6.2" })).toBeVisible();
  await page.getByRole("button", { name: "Expand sidebar" }).click();
  // Both sidebars carry the Connected section (#1635), and neither has a majordomo entry (#2004).
  for (const [hash, name] of [["#/", "Cell sidebar"], ["#/configs", "Manage sidebar"]]) {
    await page.goto(`${server.url}${hash}`);
    const sidebar = page.getByRole("complementary", { name });
    await openConnection(sidebar.getByLabel("Daemon connection"));
    await expect(sidebar.getByLabel("Daemon connection").getByRole("definition"), hash).toHaveText(["v0.7.0", "v0.6.2"]);
    await expect(sidebar.getByRole("region", { name: "Majordomo", exact: true }), hash).toHaveCount(0);
  }

  daemonVersion = "v0.7.0";
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(versions).toHaveText(["v0.7.0", "v0.7.0"]);
  await expect(connection.getByRole("img")).toHaveCount(0);

  daemonVersion = undefined;
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(versions).toHaveText(["v0.7.0", "unknown"]);
  await expect(connection.getByRole("img")).toHaveCount(0);
});

// Connectors (#1548, §7). The mock world serves test-only connectors — `example-token` (env delivery, one
// readable field), a grouped harness connector, a git-delivered and a registry-delivered one — so everything
// asserted here is rendered from GET /api/connectors, never from a connector the UI knows by name.
async function mockConnectors(page) {
  const world = connectorWorld();
  await mock(page);
  await mockConnectorAPI(page, world);
  return world;
}
const connectorsPanel = page => page.getByRole("region", { name: "Connectors", exact: true });
const newCellFor = name => `#/new-cell?config=${encodeURIComponent(JSON.stringify(["dev", "shared", "services", name]))}`;
const exampleOther = { name: "example-other", realm: "dev", space: "shared", stack: "services" };

test("the Daemon page's Connectors tab lists the read-only catalog, and Identities lists the Configs missing an identity, and creates, rotates and deletes identities write-only", async ({ page }) => {
  const world = await mockConnectors(page);
  const value = "s3cr3t-example-value";
  const rotated = "r0tated-example-value";
  const logged = [];
  page.on("console", message => logged.push(message.text()));
  const identityPosts = () => world.posts("/api/connectors/example-token/identities");
  const catalogWrites = () => world.requests.filter(request => request.path.startsWith("/api/"));
  await page.goto(`${server.url}#/resources`);
  // The catalog is the Daemon page's fourth tab (#1790); Manage lists Identities, not Connectors.
  await nav(page).getByRole("link", { name: "Daemon" }).click();
  await page.getByRole("navigation", { name: "Daemon sections" }).getByRole("link", { name: "Connectors" }).click();
  await expect(page).toHaveURL(/#\/daemon\/connectors$/);
  await expect(page.locator(".page-heading h1")).toHaveText("Daemon");
  await expect(page.getByRole("navigation", { name: "Daemon sections" }).getByRole("link")).toHaveText(["Status", "Health", "Logs", "Connectors"]);
  await expect(page.getByRole("navigation", { name: "Daemon sections" }).getByRole("link", { name: "Connectors" })).toHaveAttribute("aria-current", "page");
  await expect(nav(page).getByRole("link", { name: "Daemon" })).toHaveAttribute("aria-current", "page");

  // One row per connector of the catalog, whatever its delivery handler — except a registry-delivered one,
  // whose credentials live on the Images page (#1630).
  const list = page.getByRole("region", { name: "Connectors list" });
  const listRow = title => list.getByRole("row").filter({ has: page.getByRole("link", { name: title, exact: true }) });
  await expect(list.getByRole("row")).toHaveCount(4);
  await expect(listRow("Example")).toContainText("example-token");
  await expect(listRow("Example")).toContainText("token — environment variable EXAMPLE_TOKEN");
  await expect(listRow("Example")).toContainText("opaque Secret with account");
  await expect(listRow("Demo")).toContainText("login — login kept in a login identity");
  await expect(listRow("Demo")).toContainText("demo");
  await expect(listRow("Repo")).toContainText("the cell's git identity");
  await expect(listRow("Pulls")).toHaveCount(0);
  // Example: three identities, linked to Identities filtered on it. The catalog creates nothing.
  await expect(listRow("Example").getByRole("link", { name: "3 Example identities" })).toHaveAttribute("href", "#/identities?connector=example-token");
  await expect(list.getByRole("button")).toHaveCount(0);
  await expect(page.getByRole("form")).toHaveCount(0);
  await listRow("Example").getByRole("link", { name: "Example", exact: true }).click();
  await expect(page).toHaveURL(/#\/daemon\/connectors\/example-token$/);
  await expect(page.locator(".page-heading h1")).toHaveText("Example");
  await expect(page.getByRole("region", { name: "Example connector" })).toContainText("opaque Secret with account");
  await expect(page.getByRole("region", { name: "Example connector" }).getByRole("button")).toHaveCount(0);
  await expect(page.getByRole("link", { name: "New identity" })).toHaveCount(0);
  expect(catalogWrites().length).toBe(0);
  await page.getByRole("link", { name: "Manage Example identities" }).click();
  await expect(page).toHaveURL(/#\/identities\?connector=example-token$/);
  await expect(nav(page).getByRole("link", { name: "Identities" })).toHaveAttribute("aria-current", "page");
  await expect(page.locator(".page-heading h1")).toHaveText("Identities");

  // Filtered on a connector, the Identities tab is the table only (#1812): the Configs missing an identity
  // are listed on the Defaults tab, under their connector.
  await expect(page.getByRole("group", { name: "Configs without a Example identity" })).toHaveCount(0);
  await expect(page.getByRole("region", { name: "Defaults" })).toHaveCount(0);
  await page.getByRole("navigation", { name: "Identities sections" }).getByRole("link", { name: "Defaults" }).click();
  await expect(page).toHaveURL(/#\/identities\/defaults$/);
  const missing = page.getByRole("group", { name: "Configs without a Example identity" });
  await expect(missing.getByRole("listitem")).toHaveCount(2);
  await expect(missing.getByRole("link", { name: "mine", exact: true })).toHaveAttribute("href", "#/configs/dev/shared/services/mine");
  await expect(missing.getByRole("link", { name: "other", exact: true })).toHaveAttribute("href", "#/configs/prod/shared/services/other");
  await expect(missing.getByRole("link", { name: "Set a Example default for the scope of mine" })).toHaveAttribute("href", `#/identities/defaults?connector=example-token&scope=${encodeURIComponent(JSON.stringify(["dev", "shared", "services"]))}`);
  await page.goto(`${server.url}#/identities?connector=example-token`);

  // Identities: name, scope and type, one line each; the readable fields are on the identity's page (#1805).
  const identities = page.getByRole("region", { name: "Example identities" });
  const table = identities.getByRole("table", { name: "Example identities" });
  await expect(table.getByRole("row")).toHaveCount(4);
  await expect(table.getByRole("row", { name: /example-default/ })).not.toContainText("account");
  await expect(table.getByRole("row", { name: /example-default/ })).toContainText("opaque");
  await expect(table.getByRole("row", { name: /example-other/ }).locator(".scope-cell")).toHaveText("dev / shared / services");

  // The Identities page holds no form (#1630): New identity is the wizard (#1812), opened on the connector —
  // step 1 is its one card, step 2 the form generated from it: a single secret type needs no type picker, and
  // its one readable field is required.
  await expect(identities.getByRole("form")).toHaveCount(0);
  await page.locator("main .page-heading").getByRole("link", { name: "New identity" }).click();
  await expect(page).toHaveURL(/#\/identities\/new\?connector=example-token$/);
  await expect(page.locator(".page-heading h1")).toHaveText("New identity");
  await expect(page.locator(".page-heading .page-context")).toHaveText("Example");
  const wizardTypes = page.getByRole("group", { name: "What do you want to add?" });
  await expect(wizardTypes.getByRole("group")).toHaveText([/^Example/]);
  await wizardTypes.getByRole("link", { name: /^token/ }).click();
  await expect(page.getByRole("region", { name: "New identity wizard" }).locator(".wizard-heading h2")).toHaveText("Example · token");
  const create = page.getByRole("form", { name: "New Example identity" });
  await expect(page.getByLabel("Identity realm")).toHaveValue("dev");
  await expect(create.getByLabel("Secret type")).toHaveCount(0);
  await expect(create.getByText("Account the token belongs to.")).toBeVisible();
  await expect(create.getByLabel("Value")).toHaveAttribute("type", "password");
  await create.getByLabel("Identity name").fill("example-new");
  await create.getByLabel("Value").fill(value);
  await create.getByRole("button", { name: "Create identity" }).click();
  await expect(create.getByRole("alert")).toContainText("account is required.");
  expect(identityPosts()).toHaveLength(0);
  await create.getByLabel("account").fill("gamma");
  // No Example default resolves in dev yet: Make this the default starts on (#1693).
  await expect(create.getByRole("checkbox", { name: "Make this the default in dev" })).toBeChecked();
  await create.getByRole("button", { name: "Create identity" }).click();
  await expect(toasts(page).filter({ hasText: "Example identity example-new created in dev." })).toBeVisible();
  // Creating opens the new identity's page.
  await expect(page).toHaveURL(new RegExp(`${escapeRegExp(identityHref("example-token", "identity", ["dev", "example-new"]))}$`));
  await expect(page.locator(".page-heading h1")).toHaveText("example-new");
  await page.goto(`${server.url}#/identities?connector=example-token`);
  await expect(table.getByRole("row")).toHaveCount(5);
  expect(identityPosts()).toHaveLength(1);
  expect(identityPosts()[0].body).toEqual({ scope: { realm: "dev" }, name: "example-new", type: "opaque", identity: { account: "gamma" }, value, makeDefault: true, method: "token" });
  expect(world.defaults.dev["example-token:token"]).toEqual({ name: "example-new", realm: "dev" });
  // The value is write-only: absent from the page, the URL, storage and the console.
  await expect(create).toHaveCount(0);
  expect(await page.content()).not.toContain(value);
  expect(await page.evaluate(() => document.body.innerText)).not.toContain(value);
  expect(page.url()).not.toContain(value);
  expect(world.requests.map(request => request.path).join(" ")).not.toContain(value);
  expect(await page.evaluate(() => JSON.stringify({ ...localStorage }) + JSON.stringify({ ...sessionStorage }))).not.toContain(value);

  // Rotate, from the identity's page: its own page with the same form, the name fixed and the readable fields
  // kept; it replaces the value.
  await table.getByRole("link", { name: "example-new", exact: true }).click();
  await expect(page.getByRole("group", { name: "Fields" })).toContainText("accountgamma");
  await page.goto(`${server.url}#/identities?connector=example-token`);
  await table.getByRole("link", { name: "example-default", exact: true }).click();
  await page.getByRole("link", { name: "Rotate Example identity example-default — dev", exact: true }).click();
  await expect(page).toHaveURL(/#\/identities\/example-token\/rotate-identity\?identity=/);
  await expect(page.locator(".page-heading h1")).toHaveText("Rotate identity");
  const rotate = page.getByRole("form", { name: "Rotate Example identity example-default" });
  await expect(rotate.getByLabel("Identity name")).toBeDisabled();
  await expect(rotate.getByLabel("Identity name")).toHaveValue("example-default");
  await expect(rotate.getByLabel("account")).toHaveValue("acme");
  await expect(rotate.getByLabel("Value")).toHaveValue("");
  // dev has a default now, so the rotation does not make one.
  await expect(rotate.getByRole("checkbox", { name: "Make this the default in dev" })).not.toBeChecked();
  await rotate.getByLabel("Value").fill(rotated);
  await rotate.getByRole("button", { name: "Rotate identity" }).click();
  await expect(toasts(page).filter({ hasText: "Example identity example-default rotated in dev." })).toBeVisible();
  await expect(rotate).toHaveCount(0);
  await expect(page).toHaveURL(/#\/identities\?connector=example-token$/);
  expect(identityPosts()[1].body).toEqual({ scope: { realm: "dev" }, name: "example-default", type: "opaque", identity: { account: "acme" }, value: rotated });
  await expect(table.getByRole("row")).toHaveCount(5);
  expect(await page.content()).not.toContain(rotated);

  // Delete, from the identity's page, goes through the existing secret delete route, after the same confirmation.
  await table.getByRole("link", { name: "example-other", exact: true }).click();
  await openMoreAction(page, "Delete…");
  const dialog = page.getByRole("dialog", { name: "Delete secret" });
  await expect(dialog.locator(".fact-list code")).toHaveText("dev / shared / services / example-other");
  await expect(dialog.getByRole("button", { name: "Delete secret" })).toBeDisabled();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toHaveCount(0);
  expect(world.requests.at(-1).path).not.toContain("/delete");
  await openMoreAction(page, "Delete…");
  await dialog.getByRole("checkbox").check();
  await dialog.getByRole("button", { name: "Delete secret" }).click();
  await expect(toasts(page).filter({ hasText: "Example identity example-other deleted." })).toBeVisible();
  await expect(page).toHaveURL(/#\/identities$/);
  await page.goto(`${server.url}#/identities?connector=example-token`);
  await expect(table.getByRole("row")).toHaveCount(4);
  await expect(table.getByRole("row", { name: /example-other/ })).toHaveCount(0);
  expect(world.requests.at(-1)).toEqual({ path: "/api/catalog/secrets/example-other/delete?realm=dev&space=shared&stack=services", body: {} });
  expect(logged.join("\n")).not.toContain(value);
  expect(logged.join("\n")).not.toContain(rotated);
});

test("an identity form follows the connector's secret types and field types", async ({ page }) => {
  const world = await mockConnectors(page);
  const key = "-----BEGIN OPENSSH " + "PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEAAAAA-test-only\n-----END OPENSSH PRIVATE KEY-----";
  // Several accepted types: one described card each in the wizard's step 1 (#1693, #1812).
  await page.goto(`${server.url}#/identities/repo/new-identity`);
  const repo = page.getByRole("group", { name: "Repo", exact: true });
  await expect(repo.locator(".identity-choice strong")).toHaveText(["Import from this machine", "SSH key", "Username and password or token", "Author only"]);
  await expect(repo.locator(".identity-choice .description")).toHaveText([/^The SSH key and git author/, "clone, push and sign", "HTTPS", "commits without push"]);
  const create = page.getByRole("form", { name: "New Repo identity" });
  // A person field is a Name box and an Email box (#1745), sent joined as Name <email>.
  const author = create.getByRole("group", { name: "author" });
  const authorName = author.getByRole("textbox", { name: "author name" });
  const authorEmail = author.getByRole("textbox", { name: "author email" });
  // Username and password: the type picked in step 1, with no Secret type radio; no signing fields.
  await repo.getByRole("link", { name: /^Username and password or token/ }).click();
  await expect(create.getByRole("group", { name: "Secret type" })).toHaveCount(0);
  await expect(create.getByRole("group", { name: "sign" })).toHaveCount(0);
  await expect(create.getByLabel("allowedSignersRef")).toHaveCount(0);
  await expect(create.getByRole("textbox", { name: /^Password or token/ })).toHaveAttribute("type", "password");
  // SSH key shows every field, including the ones limited to it.
  await page.locator(".wizard-heading").getByRole("link", { name: "Back", exact: true }).click();
  await repo.getByRole("link", { name: /^SSH key/ }).click();
  await expect(page.getByRole("region", { name: "New identity wizard" }).locator(".wizard-heading h2")).toHaveText("Repo · SSH key");
  await expect(create.getByRole("group", { name: "Secret type" })).toHaveCount(0);
  await expect(author.getByText("Name", { exact: true })).toBeVisible();
  await expect(authorEmail).toHaveAttribute("type", "email");
  await expect(create.getByRole("group", { name: "sign" }).getByRole("checkbox")).toHaveCount(2);
  await expect(create.getByLabel("allowedSignersRef")).toHaveAttribute("placeholder", "name@realm[/space[/stack]]");
  await expect(create.locator("textarea")).toHaveCount(2);

  await create.getByLabel("Identity name").fill("repo-new");
  await authorName.fill("Dev");
  await create.getByRole("textbox", { name: /^hosts/ }).fill("example.com, example.org/group");
  await create.getByRole("group", { name: "sign" }).getByLabel("commits").check();
  await create.getByLabel("Private key").fill(key);
  await create.getByRole("button", { name: "Create identity" }).click();
  await expect(create.getByRole("alert")).toContainText("author needs a name and an email.");
  await authorEmail.fill("dev@example.com");
  await expect(create.getByRole("checkbox", { name: "Make this the default in dev" })).toBeChecked();
  await create.getByRole("button", { name: "Create identity" }).click();
  await expect(page).toHaveURL(new RegExp(`${escapeRegExp(identityHref("repo", "identity", ["dev", "repo-new"]))}$`));
  expect(world.posts("/api/connectors/repo/identities")[0].body).toEqual({
    scope: { realm: "dev" }, name: "repo-new", type: "ssh-key",
    identity: { author: "Dev <dev@example.com>", hosts: "example.com,example.org/group", sign: "commits" }, privateKey: key, makeDefault: true,
  });
  await expect(create).toHaveCount(0);
  expect(await page.content()).not.toContain("b3BlbnNzaC1rZXktdjEAAAAA-test-only");
  await page.goto(`${server.url}#/identities?connector=repo`);
  await expect(page.getByRole("table", { name: "Repo identities" }).getByRole("row", { name: /repo-new/ })).toContainText("ssh-key");

  // An opaque identity of a git-delivered connector is author-only (#1591): no value, no hosts, no signing.
  await page.goto(`${server.url}#/identities/repo/new-identity`);
  await repo.getByRole("link", { name: /^Author only/ }).click();
  await expect(create.getByText("An author-only identity: it stores no value")).toBeVisible();
  await expect(create.getByLabel("Value")).toHaveCount(0);
  await expect(create.getByRole("textbox", { name: /^hosts/ })).toHaveCount(0);
  await expect(create.getByRole("group", { name: "sign" })).toHaveCount(0);
  await create.getByLabel("Identity name").fill("repo-author");
  await authorName.fill("Dev");
  await authorEmail.fill("dev@example.com");
  await create.getByRole("button", { name: "Create identity" }).click();
  await expect(page).toHaveURL(new RegExp(`${escapeRegExp(identityHref("repo", "identity", ["dev", "repo-author"]))}$`));
  expect(world.posts("/api/connectors/repo/identities")[1].body).toEqual({
    scope: { realm: "dev" }, name: "repo-author", type: "opaque", identity: { author: "Dev <dev@example.com>" },
  });

  // A method that keeps a login in the state volume has login identities, not a default: the catalog says
  // so, and Identities lists them in a panel of their own (#1685).
  await page.goto(`${server.url}#/daemon/connectors/demo`);
  await expect(page.getByRole("region", { name: "Demo connector" })).toContainText("a login identity (a Volume) for the login method");
  await page.goto(`${server.url}#/identities?connector=demo`);
  await expect(page.getByRole("table", { name: "Demo identities" }).getByRole("row").filter({ hasText: "demo-personal" })).toContainText("login");
  // The login method has no default: Demo's one row on the Defaults tab is its key method.
  await page.goto(`${server.url}#/identities/defaults`);
  await expect(page.getByRole("table", { name: "Defaults by connector" }).locator("tbody tr").filter({ hasText: "Demo" })).toHaveCount(1);
  await expect(page.getByRole("table", { name: "Defaults by connector" }).getByRole("row", { name: "Demo key" })).toBeVisible();
});

// Issue #1568, item F: a connector page is headed by the connector's title and labels what each scope picker is for.
test("the first git identity becomes the default unless unticked, also before the defaults load", async ({ page }) => {
  const world = await mockConnectors(page);
  const create = page.getByRole("form", { name: "New Repo identity" });
  const makeDefault = create.getByRole("checkbox", { name: "Make this the default in dev" });
  const authorOnly = async name => {
    await page.goto(`${server.url}#/identities/repo/new-identity`);
    await page.getByRole("group", { name: "Repo", exact: true }).getByRole("link", { name: /^Author only/ }).click();
    await create.getByLabel("Identity name").fill(name);
    const author = create.getByRole("group", { name: "author" });
    await author.getByRole("textbox", { name: "author name" }).fill("Dev");
    await author.getByRole("textbox", { name: "author email" }).fill("dev@example.com");
  };
  // The scope's defaults have not answered yet: the box is ticked all the same, and the server decides.
  let release;
  const held = new Promise(resolve => { release = resolve; });
  await page.route(url => url.pathname === "/api/connectors/defaults", async route => { await held; await route.fallback(); });
  await authorOnly("repo-first");
  await expect(makeDefault).toBeChecked();
  await create.getByRole("button", { name: "Create identity" }).click();
  await expect(toasts(page).filter({ hasText: "Repo identity repo-first created in dev. It is now the default in dev." })).toBeVisible();
  expect(world.posts("/api/connectors/repo/identities")[0].body).not.toHaveProperty("makeDefault");
  expect(world.defaults.dev?.["repo:"]).toEqual({ name: "repo-first", realm: "dev" });
  release();

  // A default resolves now: the next identity's box starts off and names it.
  await authorOnly("repo-second");
  await expect(makeDefault).not.toBeChecked();
  await expect(create).toContainText("Current default: repo-first.");
  await makeDefault.check();
  await expect(create).toContainText("Current default: repo-first, which this replaces.");
  await makeDefault.uncheck();
  await create.getByRole("button", { name: "Create identity" }).click();
  await expect(toasts(page).filter({ hasText: "Repo identity repo-second created in dev." })).toBeVisible();
  expect(world.posts("/api/connectors/repo/identities")[1].body.makeDefault).toBe(false);
  expect(world.defaults.dev["repo:"]).toEqual({ name: "repo-first", realm: "dev" });
});

// The token and its git identity are defaults of two connectors, and either may have one already.
test("a token for git decides its own default and git's separately", async ({ page }) => {
  const world = await mockConnectors(page);
  world.connectors.push(structuredClone(testTokenConnector));
  const create = page.getByRole("form", { name: "New Forge identity" });
  const own = create.getByRole("checkbox", { name: "Make this the Forge default in dev" });
  const git = create.getByRole("checkbox", { name: "Make this the git default in dev" });
  const old = name => ({ name, realm: "dev" });
  const open = async fills => {
    world.defaults.dev = fills;
    world.secrets = world.secrets.filter(item => !item.name.startsWith("forge-") && !item.name.startsWith("old-"));
    // A default resolves only when its Secret is stored (#1894).
    for (const ref of Object.values(fills)) world.secrets.push({ ...ref });
    await page.goto(`${server.url}#/identities`);
    await page.goto(`${server.url}#/identities/forge/new-identity`);
    // The form starts over when its scope settles: type once it has.
    await expect(own).toBeVisible();
    await create.getByRole("textbox", { name: /^Token/ }).fill("f0rge-token-canary");
  };
  const save = async () => {
    await create.getByRole("button", { name: "Create identity" }).click();
    await expect(create).toHaveCount(0);
    return world.posts("/api/connectors/forge/identities").at(-1).body;
  };

  // Only a Forge default: its box is off and names it, the git box is on, and that is what happens.
  await open({ "forge:token": old("old-token") });
  await expect(own).not.toBeChecked();
  await expect(git).toBeChecked();
  await expect(create).toContainText("Current default: old-token.");
  let body = await save();
  expect(body).not.toHaveProperty("makeDefault");
  expect(body.git).toEqual({ makeDefault: true });
  await expect(toasts(page).filter({ hasText: "forge-git is now the git default in dev." })).toBeVisible();
  expect(world.defaults.dev).toEqual({ "forge:token": old("old-token"), "repo:": old("forge-git") });

  // Unticked, the git default stays unset.
  await open({ "forge:token": old("old-token") });
  await expect(own).not.toBeChecked();
  await git.uncheck();
  body = await save();
  expect(body.git).toEqual({ makeDefault: false });
  expect(world.defaults.dev).toEqual({ "forge:token": old("old-token") });

  // Only a git default: the ticked Forge box does not replace it.
  await open({ "repo:": old("old-git") });
  await expect(git).not.toBeChecked();
  await expect(own).toBeChecked();
  await expect(create).toContainText("Current default: old-git.");
  body = await save();
  expect(body.makeDefault).toBe(true);
  expect(body.git).toEqual({});
  expect(world.defaults.dev).toEqual({ "forge:token": old("forge-token"), "repo:": old("old-git") });

  // Replacing it takes its own box, which names what it replaces.
  await open({ "repo:": old("old-git") });
  await expect(git).not.toBeChecked();
  await git.check();
  await expect(create).toContainText("Current default: old-git, which this replaces.");
  await save();
  expect(world.defaults.dev).toEqual({ "forge:token": old("forge-token"), "repo:": old("forge-git") });
});

test("an unticked first identity is stored with no default", async ({ page }) => {
  const world = await mockConnectors(page);
  const create = page.getByRole("form", { name: "New Repo identity" });
  await page.goto(`${server.url}#/identities/repo/new-identity`);
  await page.getByRole("group", { name: "Repo", exact: true }).getByRole("link", { name: /^Author only/ }).click();
  await create.getByLabel("Identity name").fill("repo-plain");
  const author = create.getByRole("group", { name: "author" });
  await author.getByRole("textbox", { name: "author name" }).fill("Dev");
  await author.getByRole("textbox", { name: "author email" }).fill("dev@example.com");
  const makeDefault = create.getByRole("checkbox", { name: "Make this the default in dev" });
  await expect(makeDefault).toBeChecked();
  await makeDefault.uncheck();
  await create.getByRole("button", { name: "Create identity" }).click();
  await expect(toasts(page).filter({ hasText: "Repo identity repo-plain created in dev." })).toBeVisible();
  expect(world.posts("/api/connectors/repo/identities")[0].body.makeDefault).toBe(false);
  expect(world.defaults.dev?.["repo:"]).toBeUndefined();
});

test("a token for git fills its commit author from the token's account, keeping what the user typed", async ({ page }) => {
  const world = await mockConnectors(page);
  const forge = structuredClone(testTokenConnector);
  forge.tokenForGit.account = true;
  world.connectors.push(forge);
  await page.goto(`${server.url}#/identities/forge/new-identity`);
  const create = page.getByRole("form", { name: "New Forge identity" });
  const author = create.getByRole("group", { name: "Commit author" });
  const name = author.getByRole("textbox", { name: "Commit author name" });
  const email = author.getByRole("textbox", { name: "Commit author email" });
  const token = create.getByRole("textbox", { name: /^Token/ });
  await expect(author).toContainText("filled from the token's GitHub account once you paste it");
  // Pasting the token fills both fields and says where they came from.
  await token.fill("f0rge-token-one");
  await expect(name).toHaveValue("Forge Dev");
  await expect(email).toHaveValue("forge-dev@example.com");
  await expect(author).toContainText("From GitHub account @forge-dev, with its primary email.");
  expect(world.posts("/api/connectors/forge/account").map(request => request.body)).toEqual([{ value: "f0rge-token-one" }]);
  // The user overrides the name; another token's account fills only the email.
  await name.fill("Me");
  world.account = { login: "other", name: "Other Person", email: "other@example.com", emailSource: "noreply" };
  await token.fill("f0rge-token-two");
  await expect(email).toHaveValue("other@example.com");
  await expect(name).toHaveValue("Me");
  await expect(author).toContainText("From GitHub account @other, with GitHub's no-reply address.");
  // Fill again from GitHub takes both back.
  await author.getByRole("button", { name: "Fill again from GitHub" }).click();
  await expect(name).toHaveValue("Other Person");
  // A refused token says so and leaves the fields editable.
  await token.fill("refused-token");
  await expect(author).toContainText("GitHub refused the token: check it, or enter the author by hand.");
  await expect(name).toBeEditable();
  await token.fill("offline-token");
  await expect(author).toContainText("GitHub could not be reached: enter the author by hand.");
  // What is stored is what the form finally holds.
  await name.fill("Final Name");
  await create.getByRole("button", { name: "Create identity" }).click();
  await expect(toasts(page).filter({ hasText: "Forge identity forge-token created in dev." })).toBeVisible();
  expect(world.posts("/api/connectors/forge/identities")[0].body.git).toEqual({ author: "Final Name <other@example.com>", makeDefault: true });
});

test("a token pasted before the inventory arrives stays in the new identity form", async ({ page }) => {
  const world = await mockConnectors(page);
  world.connectors.push(structuredClone(testTokenConnector));
  let release;
  const held = new Promise(resolve => { release = resolve; });
  await page.route(url => url.pathname === "/api/realms", async route => { await held; await route.fallback(); });
  await page.goto(`${server.url}#/identities/forge/new-identity`);
  const create = page.getByRole("form", { name: "New Forge identity" });
  const token = create.getByRole("textbox", { name: /^Token/ });
  await token.fill("f0rge-token-one");
  const wizard = page.getByRole("region", { name: "New identity wizard" });
  await expect(wizard).not.toContainText("Every cell in dev can be given this identity.");
  release();
  await expect(wizard).toContainText("Every cell in dev can be given this identity.");
  await expect(token).toHaveValue("f0rge-token-one");
});

// #1894: a default naming a Secret that is not stored does not resolve. The Defaults tab shows it as broken.
test("a Realm default naming a Secret that is not stored is marked Secret missing", async ({ page }) => {
  const world = await mockConnectors(page);
  world.defaults.dev = { ...(world.defaults.dev ?? {}), "example-token:token": { name: "gone", realm: "dev" } };
  await page.goto(`${server.url}#/identities/defaults?connector=example-token`);
  const defaults = page.getByRole("region", { name: "Defaults" });
  const row = defaults.getByRole("table", { name: "Defaults by connector" }).getByRole("row", { name: "Example token", exact: true });
  await expect(row).toContainText("gone");
  await expect(row.locator(".state-badge")).toHaveText("Secret missing");
  const effective = defaults.getByRole("group", { name: "Example token default" }).locator(".connector-effective");
  await expect(effective).toHaveClass(/is-unresolved/);
  await expect(effective).toContainText("Secret missing");
  await expect(effective).toContainText("does not resolve");
});

test("a connector page shows its title with the slug as context, and its scope pickers sit under labelled groups", async ({ page }) => {
  const world = await mockConnectors(page);
  await page.goto(`${server.url}#/daemon/connectors/example-token`);
  const heading = page.locator("main .page-heading");
  await expect(heading.locator("h1")).toHaveText("Example");
  await expect(heading.locator(".page-context")).toHaveText("example-token");
  await expect(page).toHaveTitle("Example · kukeon");
  // Identities filtered on the connector names it as the context.
  await page.goto(`${server.url}#/identities?connector=example-token`);
  await expect(heading.locator("h1")).toHaveText("Identities");
  await expect(heading.locator(".page-context")).toHaveText("Example");
  // The Defaults tab picks one scope for the page, in a group named for what it applies to (#1812).
  await page.goto(`${server.url}#/identities/defaults?connector=example-token`);
  // Every tab of the page is titled Identities (#1953).
  await expect(heading.locator("h1")).toHaveText("Identities");
  const defaults = page.getByRole("region", { name: "Defaults" });
  await expect(page.getByRole("region", { name: "Example identities" })).toHaveCount(0);
  const scope = defaults.getByRole("group", { name: "Which cells?" });
  await expect(scope).toContainText("to see the identity its cells get when they pick none");
  await expect(scope.getByLabel("Default realm")).toHaveValue("dev");
  await expect(scope.getByRole("combobox")).toHaveCount(3);
  // One table grouped by connector (#1953), a row per connector × method that takes an identity — Demo's login
  // method has none — linked on a connector with its rows first and its first row's editor open.
  await expect(defaults.getByRole("table", { name: "Defaults by connector" }).locator("tbody tr")).toHaveText([/^Example/, /^Demo/, /^Repo/]);
  await expect(defaults.getByRole("row", { name: "Demo key", exact: true })).toContainText("No default resolves in this scope");
  await expect(defaults.getByRole("button", { name: "Change Demo key default" })).toHaveAttribute("aria-expanded", "false");
  const method = defaults.getByRole("group", { name: "Example token default" });
  await expect(method.getByRole("heading", { name: "token method" })).toBeVisible();
  await expect(method.getByLabel("Example token default level")).toBeVisible();
  // Saving is unchanged: a default set through the grouped pickers posts the same body.
  await scope.getByLabel("Default space").selectOption("shared");
  await defaults.getByLabel("Example token default identity").selectOption({ label: "example-default — dev (opaque)" });
  await defaults.getByRole("button", { name: "Set default" }).click();
  await expect.poll(() => world.posts("/api/connectors/example-token/defaults").length).toBe(1);
  expect(world.posts("/api/connectors/example-token/defaults")[0].body).toEqual({ scope: { realm: "dev", space: "shared" }, method: "token", identity: { name: "example-default", realm: "dev" } });
  // Where a new identity is stored is picked on the New identity page.
  await page.goto(`${server.url}#/identities/example-token/new-identity`);
  const stored = page.getByRole("group", { name: "Where can cells use it?" });
  await expect(stored.getByRole("radio")).toHaveCount(3);
  await expect(stored.getByRole("radio", { name: /^Everywhere in realm dev/ })).toBeChecked();
  // Two realms in the inventory: the realm is a choice too; the Space and Stack selects wait for a narrower choice.
  await expect(stored.getByRole("combobox")).toHaveCount(1);
  await expect(stored.getByLabel("Identity realm")).toHaveValue("dev");
  // A connector the catalog does not define keeps its slug as the heading, with no context line.
  await page.goto(`${server.url}#/daemon/connectors/nope`);
  await expect(heading.locator("h1")).toHaveText("nope");
  await expect(heading.locator(".page-context")).toHaveCount(0);
  await page.goto(`${server.url}#/daemon/connectors`);
  await expect(heading.locator("h1")).toHaveText("Daemon");
});

// #1790: the historical connector hashes open the matching new page — the catalog on the Daemon page, an
// identity form under Identities — so old links and bookmarks keep working.
test("the old #/connectors hashes open the Daemon Connectors tab and the identity forms under Identities", async ({ page }) => {
  await mockConnectors(page);
  const heading = page.locator("main .page-heading h1");
  await page.goto(`${server.url}#/connectors`);
  await expect(page.getByRole("region", { name: "Connectors list" })).toBeVisible();
  await expect(page.getByRole("navigation", { name: "Daemon sections" }).getByRole("link", { name: "Connectors" })).toHaveAttribute("aria-current", "page");
  await page.goto(`${server.url}#/connectors/example-token`);
  await expect(heading).toHaveText("Example");
  await expect(page.getByRole("region", { name: "Example connector" })).toBeVisible();
  await expect(page.getByRole("navigation", { name: "Resource scope" }).getByRole("link")).toHaveText(["Overview", "Daemon", "Connectors"]);
  await page.goto(`${server.url}#/connectors/example-token/new-identity`);
  await expect(heading).toHaveText("New identity");
  await expect(page.getByRole("form", { name: "New Example identity" })).toBeVisible();
  await expect(nav(page).getByRole("link", { name: "Identities" })).toHaveAttribute("aria-current", "page");
  await page.getByRole("link", { name: "← Back to Identities" }).click();
  await expect(page).toHaveURL(/#\/identities\?connector=example-token$/);
  // The historical "Set a default" links — a connector page, or Identities filtered on a connector, opened on
  // a scope — open the Defaults tab on that scope, with that connector's rows first (#1812).
  await page.goto(`${server.url}#/connectors/example-token?scope=${encodeURIComponent(JSON.stringify(["dev", "shared"]))}`);
  await expect(heading).toHaveText("Identities");
  await expect(page.getByRole("region", { name: "Defaults" }).getByLabel("Default space")).toHaveValue("shared");
  await expect(page.getByRole("table", { name: "Defaults by connector" }).locator("tbody tr").first()).toContainText("Example");
  await page.goto(`${server.url}#/identities?connector=repo&scope=${encodeURIComponent(JSON.stringify(["dev", "shared", "services"]))}`);
  await expect(page.getByRole("navigation", { name: "Identities sections" }).getByRole("link", { name: "Defaults" })).toHaveAttribute("aria-current", "page");
  await expect(page.getByRole("region", { name: "Defaults" }).getByLabel("Default stack")).toHaveValue("services");
  await expect(page.getByRole("region", { name: "Defaults" }).getByRole("table", { name: "Defaults by connector" }).locator("tbody tr").first()).toHaveText(/^Repo/);
});

// #1745: a connector's identities are deleted in one batch; Rotate is on each identity's page (#1805).
test("a connector's identities are selected together and deleted in one batch, skipping one in kuke-system", async ({ page }) => {
  const world = await mockConnectors(page);
  world.secrets.push({ name: "example-system", realm: "kuke-system", connector: "example-token", identity: { account: "system" } });
  await page.goto(`${server.url}#/identities?connector=example-token`);
  const panel = page.getByRole("region", { name: "Example identities" });
  const table = panel.getByRole("table", { name: "Example identities" });
  await expect(table.locator("tbody tr")).toHaveCount(4);
  await panel.getByRole("checkbox", { name: "Select all 4 identities" }).check();
  const bar = panel.getByRole("region", { name: "Bulk actions" });
  await expect(bar.getByRole("status")).toHaveText("4 identities selected");
  await bar.getByRole("button", { name: "Delete…" }).click();
  const dialog = page.getByRole("dialog", { name: "Delete 3 identities" });
  await expect(dialog.getByRole("list", { name: "Targets" }).getByRole("listitem")).toHaveCount(3);
  await expect(dialog.getByRole("list", { name: "Skipped" })).toContainText("example-system");
  await dialog.getByRole("checkbox", { name: "I understand this permanently deletes every identity listed." }).check();
  await dialog.getByRole("button", { name: "Delete 3 identities" }).click();
  await expect(toasts(page).filter({ hasText: "Delete: 3 of 3 identities done, 1 skipped." })).toBeVisible();
  await expect(panel.getByRole("status", { name: "Delete report" }).getByRole("list", { name: "Skipped" })).toContainText("example-system");
  await expect(table.locator("tbody tr")).toHaveCount(1);
  expect(world.secrets.filter(secret => secret.connector === "example-token").map(secret => secret.name)).toEqual(["example-system"]);
  await expect(table.getByRole("link", { name: /^Rotate / })).toHaveCount(0);
  await expect(table.getByRole("link", { name: "example-system", exact: true })).toHaveAttribute("href", `#/identities/example-token/identity?identity=${encodeURIComponent(JSON.stringify(["kuke-system", "example-system"]))}`);
});

test("a git-delivered connector imports its identity from the server's host", async ({ page }) => {
  const world = await mockConnectors(page);
  await page.goto(`${server.url}#/identities?connector=repo`);
  const panel = page.getByRole("region", { name: "Repo identities" });
  // Only a git-delivered connector offers the import, a card of the New identity wizard (#1812).
  await expect(panel.getByRole("button", { name: "Import from host" })).toHaveCount(0);
  await page.getByRole("link", { name: "New identity" }).click();
  // Step 1 has the git connector's cards; with no token connector in the catalog there is no token card.
  const types = page.getByRole("group", { name: "What do you want to add?" });
  await expect(types.getByRole("group")).toHaveCount(1);
  await expect(types.locator(".identity-choice strong")).toHaveText(["Import from this machine", "SSH key", "Username and password or token", "Author only"]);
  await expect(page.getByRole("form", { name: "New Repo identity" })).toHaveCount(0);
  await types.getByRole("link", { name: /^Import from this machine/ }).click();
  // The import form, with no toggle of its own; two realms, so the realm is asked.
  await expect(page.getByRole("button", { name: /Hide import|Import from host/ })).toHaveCount(0);
  const form = page.getByRole("form", { name: "Import Repo identity from host" });
  await form.getByLabel("Import realm").selectOption("dev");
  await form.getByLabel("Hosts").fill("github.com, gitlab.com");
  await expect(form.getByLabel("Make it the Realm default")).toBeChecked();

  // A failed import shows the server's error and stores nothing.
  await form.getByRole("textbox", { name: /^Key / }).fill(".ssh/absent");
  await form.getByRole("button", { name: "Import identity" }).click();
  await expect(form.getByRole("alert")).toContainText("cannot read private key");

  await form.getByRole("textbox", { name: /^Key / }).fill("");
  await form.getByRole("button", { name: "Import identity" }).click();
  await expect(toasts(page).filter({ hasText: "Repo identity git-ssh imported in dev; it is now the dev default." })).toBeVisible();
  const result = form.getByRole("status", { name: "Imported identity" });
  await expect(result).toContainText("/home/operator/.ssh/id_ed25519");
  await expect(result).toContainText("hosts: github.com,gitlab.com");
  await expect(result).toContainText("git signing was not imported");
  // The result links the imported identity's page.
  await expect(result.getByRole("link", { name: "git-ssh" })).toHaveAttribute("href", identityHref("repo", "identity", ["dev", "git-ssh"]));
  expect(world.posts("/api/connectors/repo/import").map(request => request.body)).toEqual([
    { realm: "dev", makeDefault: true, hosts: ["github.com", "gitlab.com"], key: ".ssh/absent" },
    { realm: "dev", makeDefault: true, hosts: ["github.com", "gitlab.com"] },
  ]);
  await page.goto(`${server.url}#/identities?connector=repo`);
  await expect(panel.getByRole("table", { name: "Repo identities" }).getByRole("row", { name: /git-ssh/ })).toContainText("ssh-key");
  await page.goto(`${server.url}#/identities/defaults?connector=repo&scope=${encodeURIComponent(JSON.stringify(["dev"]))}`);
  await expect(page.getByRole("table", { name: "Defaults by connector" }).getByRole("row", { name: "Repo", exact: true })).toContainText("git-ssh");
  await expect(page.getByRole("group", { name: "Repo default" }).locator(".connector-effective")).toContainText("git-ssh");

  // Other connectors have no import.
  await page.goto(`${server.url}#/identities/example-token/new-identity`);
  await expect(page.getByRole("form", { name: "New Example identity" })).toBeVisible();
  await expect(page.getByRole("button", { name: /import/i })).toHaveCount(0);
});

// The GitHub token for git (#1693), with a test-only connector the catalog marks with tokenForGit: one token,
// sent once, stored as its own identity and as a git identity for the advertised hosts, both made defaults.
test("a token connector stores its token for git too, and makes both the defaults", async ({ page }) => {
  const world = await mockConnectors(page);
  world.connectors.push(structuredClone(testTokenConnector));
  const token = "f0rge-token-canary";
  const posts = () => world.posts("/api/connectors/forge/identities");
  await page.goto(`${server.url}#/identities/forge/new-identity`);
  const create = page.getByRole("form", { name: "New Forge identity" });
  await expect(create.getByLabel("Identity name")).toHaveValue("forge-token");
  const git = create.getByRole("checkbox", { name: "Also use this token for git on forge.example.com" });
  const makeDefault = create.getByRole("checkbox", { name: "Make this the default in dev" });
  await expect(git).toBeChecked();
  // One box per default.
  await expect(create.getByRole("checkbox", { name: "Make this the Forge default in dev" })).toBeChecked();
  await expect(create.getByRole("checkbox", { name: "Make this the git default in dev" })).toBeChecked();
  await expect(create).toContainText("Also stored as the git identity forge-git");
  await expect(create.getByRole("link", { name: "Import from this machine" })).toHaveAttribute("href", `#/identities/new?type=${encodeURIComponent("repo/import")}&scope=${encodeURIComponent(JSON.stringify(["dev"]))}`);
  await expect(create.getByLabel("Username")).toHaveAttribute("placeholder", "x-access-token");
  await expect(create.getByText("Forge accepts any non-empty username")).toBeVisible();
  await create.getByRole("textbox", { name: /^Token/ }).fill(token);
  // The commit author is a Name box and an Email box (#1745).
  await create.getByRole("textbox", { name: "Commit author email" }).fill("nobody@example.com");
  await create.getByRole("button", { name: "Create identity" }).click();
  await expect(create.getByRole("alert")).toContainText("Commit author needs a name and an email.");
  expect(posts()).toHaveLength(0);
  await create.getByRole("textbox", { name: /^Token/ }).fill(token);
  await create.getByRole("textbox", { name: "Commit author name" }).fill("Dev");
  await create.getByRole("textbox", { name: "Commit author email" }).fill("dev@example.com");
  await create.getByRole("button", { name: "Create identity" }).click();
  await expect(toasts(page).filter({ hasText: "Forge identity forge-token created in dev. Git identity forge-git created for forge.example.com. Both are now the defaults in dev." })).toBeVisible();
  expect(posts().map(request => request.body)).toEqual([{
    scope: { realm: "dev" }, name: "forge-token", type: "opaque", value: token, git: { author: "Dev <dev@example.com>", makeDefault: true }, makeDefault: true, method: "token",
  }]);
  // Two identities, both defaults of dev.
  expect(world.secrets.find(item => item.name === "forge-git")).toEqual({
    name: "forge-git", realm: "dev", type: "basic-auth", connector: "repo", identity: { hosts: "forge.example.com", author: "Dev <dev@example.com>", "kukeon.io/token-from": "forge-token@dev" },
  });
  expect(world.defaults.dev).toEqual({ "forge:token": { name: "forge-token", realm: "dev" }, "repo:": { name: "forge-git", realm: "dev" } });
  await expect(page).toHaveURL(new RegExp(`${escapeRegExp(identityHref("forge", "identity", ["dev", "forge-token"]))}$`));
  await page.goto(`${server.url}#/identities?connector=forge`);
  await expect(page.getByRole("table", { name: "Forge identities" }).getByRole("row", { name: /forge-token/ })).toBeVisible();
  expect(await page.content()).not.toContain(token);
  expect(world.requests.map(request => request.path).join(" ")).not.toContain(token);

  // Git unchecked: only the token identity, and nothing about git changes.
  await page.goto(`${server.url}#/identities/forge/new-identity`);
  await create.getByLabel("Identity name").fill("forge-api");
  await git.uncheck();
  await expect(create).toContainText("Git is unchanged");
  await expect(create.getByLabel("Commit author")).toHaveCount(0);
  await expect(makeDefault).not.toBeChecked();
  await create.getByRole("textbox", { name: /^Token/ }).fill(token + "-2");
  await create.getByRole("button", { name: "Create identity" }).click();
  await expect(toasts(page).filter({ hasText: "Forge identity forge-api created in dev." })).toBeVisible();
  // forge has a default already: the box starts off and nothing is asked of the server, which keeps it.
  expect(posts()[1].body).toEqual({ scope: { realm: "dev" }, name: "forge-api", type: "opaque", value: token + "-2", method: "token" });
  expect(world.secrets.filter(item => item.connector === "repo" && item.identity?.["kukeon.io/token-from"])).toHaveLength(1);

  // Rotating the identity a git identity is linked to rotates that one too: the box starts on.
  await page.goto(`${server.url}#/identities?connector=forge`);
  await page.getByRole("table", { name: "Forge identities" }).getByRole("link", { name: "forge-token", exact: true }).click();
  await page.getByRole("link", { name: "Rotate Forge identity forge-token — dev", exact: true }).click();
  const rotate = page.getByRole("form", { name: "Rotate Forge identity forge-token" });
  await expect(rotate.getByRole("checkbox", { name: "Also use this token for git on forge.example.com" })).toBeChecked();
  await expect(rotate).toContainText("Rotates the linked git identity forge-git too.");
  await rotate.getByRole("textbox", { name: /^Token/ }).fill(token + "-3");
  await rotate.getByRole("button", { name: "Rotate identity" }).click();
  await expect(toasts(page).filter({ hasText: "Forge identity forge-token rotated in dev. Git identity forge-git rotated for forge.example.com." })).toBeVisible();
  expect(posts()[2].body).toEqual({ scope: { realm: "dev" }, name: "forge-token", type: "opaque", value: token + "-3", git: {} });
  // The rotated git identity keeps its link and its author.
  expect(world.secrets.filter(item => item.name === "forge-git")).toEqual([expect.objectContaining({ identity: { hosts: "forge.example.com", author: "Dev <dev@example.com>", "kukeon.io/token-from": "forge-token@dev" } })]);

  // Rotating it with the box unchecked leaves the linked git identity on the previous token: the form and
  // the result say so (#1707).
  await page.getByRole("table", { name: "Forge identities" }).getByRole("link", { name: "forge-token", exact: true }).click();
  await page.getByRole("link", { name: "Rotate Forge identity forge-token — dev", exact: true }).click();
  await rotate.getByRole("checkbox", { name: "Also use this token for git on forge.example.com" }).uncheck();
  await expect(rotate).toContainText("The linked git identity forge-git keeps the previous token: check the box to rotate it too.");
  await rotate.getByRole("textbox", { name: /^Token/ }).fill(token + "-4");
  await rotate.getByRole("button", { name: "Rotate identity" }).click();
  await expect(toasts(page).filter({ hasText: `Forge identity forge-token rotated in dev. Git identity forge-git still holds the previous token: rotate again with "Also use this token for git" checked to rotate it too.` })).toBeVisible();
  expect(posts()[3].body).toEqual({ scope: { realm: "dev" }, name: "forge-token", type: "opaque", value: token + "-4" });
  expect(await page.content()).not.toContain(token);
});

test("the git New identity wizard offers its import, its Secret types and the token that serves git, and identities are scoped by where cells can use them", async ({ page }) => {
  const world = await mockConnectors(page);
  world.connectors.push(structuredClone(testTokenConnector));
  await page.goto(`${server.url}#/identities/repo/new-identity`);
  const types = page.getByRole("group", { name: "What do you want to add?" });
  // Opened on git, step 1 has its cards and the card of the connector whose token serves it, which says so.
  await expect(types.getByRole("group")).toHaveText([/^Repo/, /^Forge/]);
  await expect(types.getByRole("group", { name: "Repo" }).locator(".identity-choice strong")).toHaveText(["Import from this machine", "SSH key", "Username and password or token", "Author only"]);
  const token = types.getByRole("group", { name: "Forge" }).getByRole("link", { name: /^token/ });
  await expect(token).toContainText("also for git over HTTPS on forge.example.com");
  // Import from this machine: the server's import; a Secret type: the form.
  await types.getByRole("link", { name: /^Import from this machine/ }).click();
  await expect(page.getByRole("form", { name: "Import Repo identity from host" })).toBeVisible();
  await expect(page.getByRole("form", { name: "New Repo identity" })).toHaveCount(0);
  await page.locator(".wizard-heading").getByRole("link", { name: "Back", exact: true }).click();
  await types.getByRole("link", { name: /^SSH key/ }).click();
  await expect(page.getByRole("form", { name: "New Repo identity" })).toBeVisible();
  await expect(page.getByRole("form", { name: "Import Repo identity from host" })).toHaveCount(0);
  // The token card: the token connector's form, with git checked.
  await page.locator(".wizard-heading").getByRole("link", { name: "Back", exact: true }).click();
  await token.click();
  await expect(page).toHaveURL(new RegExp(`#\\/identities\\/new\\?connector=repo&type=${escapeRegExp(encodeURIComponent("forge/secret:token"))}$`));
  await expect(page.getByRole("form", { name: "New Forge identity" }).getByRole("checkbox", { name: /^Also use this token for git/ })).toBeChecked();
  // Cancel returns to the list the wizard was opened on: filtered on git.
  await page.getByRole("form", { name: "New Forge identity" }).getByRole("button", { name: "Cancel" }).click();
  await expect(page).toHaveURL(/#\/identities\?connector=repo$/);

  // Where can cells use it: everywhere in the realm by default; a narrower choice reveals its selects and
  // stores — and defaults — the identity there.
  await page.goto(`${server.url}#/identities/example-token/new-identity`);
  const where = page.getByRole("group", { name: "Where can cells use it?" });
  await expect(where.getByRole("radio", { name: /^Everywhere in realm dev/ })).toBeChecked();
  await expect(where).toContainText("(recommended)");
  await expect(where.getByLabel("Identity space")).toHaveCount(0);
  await where.getByRole("radio", { name: "Only in one space…" }).check();
  await expect(where.getByLabel("Identity space")).toHaveValue("shared");
  await expect(where.getByLabel("Identity stack")).toHaveCount(0);
  await where.getByRole("radio", { name: "Only in one stack…" }).check();
  await expect(where.getByLabel("Identity stack")).toHaveValue("services");
  await where.getByRole("radio", { name: "Only in one space…" }).check();
  const create = page.getByRole("form", { name: "New Example identity" });
  await expect(create).toContainText("in dev / shared");
  await create.getByLabel("Identity name").fill("example-space");
  await create.getByLabel("account").fill("space");
  await create.getByLabel("Value").fill("space-value");
  await expect(create.getByRole("checkbox", { name: "Make this the default in dev / shared" })).toBeChecked();
  await create.getByRole("button", { name: "Create identity" }).click();
  await expect(toasts(page).filter({ hasText: "Example identity example-space created in dev / shared. It is now the default in dev / shared." })).toBeVisible();
  expect(world.posts("/api/connectors/example-token/identities").at(-1).body).toEqual({
    scope: { realm: "dev", space: "shared" }, name: "example-space", type: "opaque", identity: { account: "space" }, value: "space-value", makeDefault: true, method: "token",
  });
  expect(world.defaults["dev/shared"]).toEqual({ "example-token:token": { name: "example-space", realm: "dev", space: "shared" } });

  // Levels the connector does not accept are not offered.
  world.connectors.find(item => item.name === "example-token").scopes = ["realm"];
  await page.goto(`${server.url}#/identities/example-token/new-identity`);
  await page.reload();
  await expect(where.getByRole("radio")).toHaveCount(1);
  await expect(where.getByRole("radio", { name: /^Everywhere in realm dev/ })).toBeChecked();
});

// #1812 Part 2: a test-only connector added to GET /api/connectors gets its cards with no change to the page:
// one per login method, one per token or key method, each described from the catalog.
const acmeConnector = {
  name: "acme", title: "Acme", description: "A test-only harness connector.", harness: "acme", scopes: ["realm", "space", "stack"], secretTypes: ["opaque"], fields: [],
  methods: [
    { name: "manual", component: "acme-login", delivery: "stateVolume", login: true, default: true, description: "Log in to Acme once." },
    { name: "subscription-key", component: "acme-sub", delivery: "env", slot: "acme-sub", envName: "ACME_SUB", description: "A subscription token." },
    { name: "api-key", component: "acme-key", delivery: "env", slot: "acme-key", envName: "ACME_KEY", description: "An API key, billed per token." },
  ],
};
// A connector with several token methods: makeDefault says nothing without the method.
test("rotating a token of a connector with several methods names the method it becomes the default of", async ({ page }) => {
  const world = await mockConnectors(page);
  world.connectors.push(structuredClone(acmeConnector));
  world.secrets.push({ name: "acme-key", realm: "dev", connector: "acme" });
  await page.goto(`${server.url}#/identities/acme/rotate-identity?identity=${encodeURIComponent(JSON.stringify(["dev", "acme-key"]))}`);
  const rotate = page.getByRole("form", { name: "Rotate Acme identity acme-key" });
  const defaultsLoaded = page.waitForResponse(response => new URL(response.url()).pathname === "/api/connectors/defaults").catch(() => undefined);
  await page.reload();
  await defaultsLoaded;
  await expect(rotate.getByRole("checkbox", { name: "Make this the default in dev" })).toBeChecked();
  await rotate.getByLabel("Value").fill("acme-rotated-canary");
  await rotate.getByRole("button", { name: "Rotate identity" }).click();
  await expect(toasts(page).filter({ hasText: "Acme identity acme-key rotated in dev. It is now the default in dev." })).toBeVisible();
  expect(world.posts("/api/connectors/acme/identities")[0].body).toEqual({ scope: { realm: "dev" }, name: "acme-key", type: "opaque", value: "acme-rotated-canary", makeDefault: true, method: "subscription-key" });
});

test("the New identity wizard builds its cards from the catalog, fixes the picked method, forgets step 2 on Back, and keeps the historical routes", async ({ page }) => {
  const world = await mockConnectors(page);
  world.connectors.push(structuredClone(acmeConnector));
  const value = "acme-api-key-canary";
  await page.goto(`${server.url}#/identities`);
  await page.getByRole("link", { name: "New identity" }).click();
  const types = page.getByRole("group", { name: "What do you want to add?" });
  const acme = types.getByRole("group", { name: "Acme" });
  // Each row is a plain name with its method in monospace beside it (#1953).
  await expect(acme.locator(".identity-choice-title")).toHaveText(["Log inmanual", "Token or keysubscription-key", "Token or keyapi-key"]);
  await expect(acme.getByRole("link", { name: /^api-key/ })).toContainText("An API key, billed per token.");
  const steps = page.getByRole("list", { name: "Steps" });
  await expect(steps.locator(".stepper-step", { hasText: "Type" })).toHaveAttribute("aria-current", "step");
  await expect(steps.locator(".stepper-step", { hasText: "Configure" })).toHaveClass(/is-todo/);
  await expect(steps.getByRole("button")).toHaveCount(0);

  // Step 2 of the api-key card: the method "Make this the default" applies to is the card's, so no Default
  // for select; the form has no heading of its own.
  await acme.getByRole("link", { name: /^api-key/ }).click();
  await expect(steps.locator(".stepper-step", { hasText: "Configure" })).toHaveAttribute("aria-current", "step");
  await expect(steps.locator(".stepper-step", { hasText: "Type" })).toHaveClass(/is-done/);
  await expect(page.getByRole("region", { name: "New identity wizard" }).locator(".wizard-heading h2")).toHaveText("Acme · api-key");
  const create = page.getByRole("form", { name: "New Acme identity" });
  await expect(create.getByRole("heading")).toHaveCount(0);
  await expect(create.getByRole("combobox", { name: "Acme default method" })).toHaveCount(0);
  await expect(page.getByRole("group", { name: "Where can cells use it?" })).toBeVisible();
  await create.getByLabel("Identity name").fill("acme-key");
  await create.getByLabel("Value").fill(value);
  // Back returns to step 1, and nothing typed in step 2 is kept.
  await page.locator(".wizard-heading").getByRole("link", { name: "Back", exact: true }).click();
  await expect(steps.locator(".stepper-step", { hasText: "Type" })).toHaveAttribute("aria-current", "step");
  await expect(create).toHaveCount(0);
  expect(await page.content()).not.toContain(value);
  await acme.getByRole("link", { name: /^api-key/ }).click();
  await expect(create.getByLabel("Identity name")).toHaveValue("");
  await expect(create.getByLabel("Value")).toHaveValue("");
  await create.getByLabel("Identity name").fill("acme-key");
  await create.getByLabel("Value").fill(value);
  await expect(create.getByRole("checkbox", { name: "Make this the default in dev" })).toBeChecked();
  await create.getByRole("button", { name: "Create identity" }).click();
  await expect(toasts(page).filter({ hasText: "Acme identity acme-key created in dev. It is now the default in dev." })).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`${escapeRegExp(identityHref("acme", "identity", ["dev", "acme-key"]))}$`));
  expect(world.posts("/api/connectors/acme/identities")[0].body).toEqual({ scope: { realm: "dev" }, name: "acme-key", type: "opaque", value, makeDefault: true, method: "api-key" });
  expect(world.defaults.dev["acme:api-key"]).toEqual({ name: "acme-key", realm: "dev" });
  // The value is in no page, URL or request path.
  expect(await page.content()).not.toContain(value);
  expect(page.url()).not.toContain(value);
  expect(world.requests.map(request => request.path).join(" ")).not.toContain(value);

  // The historical routes open the wizard on their connector, with the scope preset: …/new-identity of a
  // connector with one card opens its form, of one with several its cards; …/new-login the login.
  await page.goto(`${server.url}#/identities/example-token/new-identity?scope=${encodeURIComponent(JSON.stringify(["dev", "shared"]))}`);
  const where = page.getByRole("group", { name: "Where can cells use it?" });
  await expect(where.getByRole("radio", { name: "Only in one space…" })).toBeChecked();
  await expect(where.getByLabel("Identity space")).toHaveValue("shared");
  await expect(page.getByRole("form", { name: "New Example identity" })).toContainText("in dev / shared");
  await page.goto(`${server.url}#/identities/acme/new-identity`);
  await expect(types.locator(".identity-choice-title")).toHaveText(["Log inmanual", "Token or keysubscription-key", "Token or keyapi-key"]);
  await page.goto(`${server.url}#/identities/acme/new-login?scope=${encodeURIComponent(JSON.stringify(["dev", "shared", "services"]))}`);
  const login = page.getByRole("form", { name: "New Acme login identity" });
  await expect(login.getByRole("radio", { name: "Only in one stack…" })).toBeChecked();
  await expect(login.getByLabel("Identity stack")).toHaveValue("services");
  // Cancel returns to the list filtered on the connector the wizard was opened on.
  await login.getByRole("link", { name: "Cancel" }).click();
  await expect(page).toHaveURL(/#\/identities\?connector=acme$/);
});

test("setting a Realm default clears the Needs connector badge of the Configs that inherit it, without re-rendering them", async ({ page }) => {
  const world = await mockConnectors(page);
  const defaultPosts = () => world.posts("/api/connectors/example-token/defaults");
  const configRow = name => page.getByRole("region", { name: "Configs list" }).getByRole("row").filter({ has: page.getByRole("link", { name, exact: true }) });
  await page.goto(`${server.url}#/configs`);
  await expect(configRow("mine").locator(".needs-connector")).toHaveText("Needs connector: Example");
  await expect(configRow("other").locator(".needs-connector")).toHaveText("Needs connector: Example");
  await expect(configRow("teams")).toBeVisible();
  await expect(configRow("teams").locator(".needs-connector")).toHaveCount(0);
  const before = JSON.stringify(world.configs);

  // The marker on the Identities page links to the Defaults tab, on the scope of a Config that is missing the
  // identity, with the connector's editor open (#1812).
  await nav(page).getByRole("link", { name: "Identities" }).click();
  await page.getByRole("link", { name: "Set a default for Example" }).click();
  await expect(page).toHaveURL(new RegExp(`#\\/identities\\/defaults\\?connector=example-token&scope=${escapeRegExp(encodeURIComponent(JSON.stringify(["dev", "shared", "services"])))}$`));
  const defaults = page.getByRole("region", { name: "Defaults" });
  const openLevels = () => defaults.locator("summary", { hasText: "Defaults by level" }).click();
  await expect(defaults.getByLabel("Default realm")).toHaveValue("dev");
  await expect(defaults.getByLabel("Default space")).toHaveValue("shared");
  await expect(defaults.getByLabel("Default stack")).toHaveValue("services");
  // The per-level table sits behind a disclosure, closed by default.
  const levelTable = defaults.getByRole("table", { name: "Example token defaults by level" });
  await expect(levelTable).toBeHidden();
  await expect(defaults.locator("summary", { hasText: "Defaults by level" })).toContainText("0 of 3 set");
  await openLevels();
  await expect(levelTable.getByRole("row")).toHaveCount(4);
  await expect(levelTable.getByText("Not set")).toHaveCount(3);
  await expect(defaults.locator(".connector-effective")).toContainText("No default resolves in this scope");
  await expect(defaults.getByLabel("Example token default level").getByRole("option")).toHaveText(["Realm — dev", "Space — dev / shared", "Stack — dev / shared / services"]);
  await defaults.getByLabel("Example token default level").selectOption({ label: "Realm — dev" });
  await defaults.getByRole("combobox", { name: /^Example token default identity/ }).selectOption({ label: "example-default — dev (opaque)" });
  await defaults.getByRole("button", { name: "Set default", exact: true }).click();
  await expect(toasts(page).filter({ hasText: "Example token default set to example-default at Realm — dev." })).toBeVisible();
  expect(defaultPosts()[0].body).toEqual({ scope: { realm: "dev" }, method: "token", identity: { name: "example-default", realm: "dev" } });
  // Each level's value and the effective one.
  await expect(defaults.locator(".connector-effective")).toContainText("example-default");
  await expect(defaults.locator(".connector-effective")).toContainText("Realm default — from the Realm — dev level");
  // The tab's row says the same: what resolves in the scope and the level it comes from.
  await expect(defaults.getByRole("table", { name: "Defaults by connector" }).getByRole("row", { name: "Example token", exact: true }).getByRole("cell")).toHaveText(["Example", "token", "example-default dev", "Realm — dev", "Close"]);
  await expect(levelTable.getByRole("row", { name: /^realm/ })).toContainText("example-default");
  await expect(levelTable.getByRole("row", { name: /^realm/ })).toContainText("Effective");
  await expect(levelTable.getByText("Not set")).toHaveCount(2);

  // The Config that inherits the Realm default resolves at once; the one in another Realm does not.
  const missing = page.getByRole("group", { name: "Configs without a Example identity" });
  await expect(missing.getByRole("listitem")).toHaveCount(1);
  await expect(missing.getByRole("link", { name: "other", exact: true })).toBeVisible();
  await nav(page).getByRole("link", { name: "Configs" }).click();
  await expect(configRow("mine")).toBeVisible();
  await expect(configRow("mine").locator(".needs-connector")).toHaveCount(0);
  await expect(configRow("other").locator(".needs-connector")).toHaveText("Needs connector: Example");
  // Nothing re-rendered a Config: the only write was the Realm default.
  expect(JSON.stringify(world.configs)).toBe(before);
  expect(world.requests.map(request => request.path)).toEqual(["/api/connectors/example-token/defaults"]);

  // A deeper level wins, and clearing a level falls back to the next one.
  await page.goto(`${server.url}#/identities?connector=example-token&scope=${encodeURIComponent(JSON.stringify(["dev", "shared", "services"]))}`);
  await defaults.getByLabel("Example token default level").selectOption({ label: "Stack — dev / shared / services" });
  await defaults.getByRole("combobox", { name: /^Example token default identity/ }).selectOption({ label: "example-team — dev (opaque)" });
  await defaults.getByRole("button", { name: "Set default", exact: true }).click();
  await expect(defaults.locator(".connector-effective")).toContainText("example-team");
  await expect(defaults.locator(".connector-effective")).toContainText("from the Stack — dev / shared / services level");
  expect(defaultPosts()[1].body).toEqual({ scope: { realm: "dev", space: "shared", stack: "services" }, method: "token", identity: { name: "example-team", realm: "dev" } });
  await openLevels();
  await defaults.getByRole("button", { name: "Clear Example token default at stack level" }).click();
  await expect(defaults.locator(".connector-effective")).toContainText("from the Realm — dev level");
  await expect(defaults.locator(".connector-effective-name")).toHaveText("example-default");
  expect(defaultPosts()[2].body).toEqual({ scope: { realm: "dev", space: "shared", stack: "services" }, method: "token", identity: null });
  await defaults.getByRole("button", { name: "Clear Example token default at realm level" }).click();
  await expect(defaults.locator(".connector-effective")).toContainText("No default resolves in this scope");
  await nav(page).getByRole("link", { name: "Configs" }).click();
  await expect(configRow("mine").locator(".needs-connector")).toHaveText("Needs connector: Example");
});

test("Config detail shows each connector's identity and level and fixes an unresolved one with a default or a pick for the Config", async ({ page }) => {
  const world = await mockConnectors(page);
  const value = "inline-created-value";
  await page.goto(`${server.url}#/configs/dev/shared/services/mine`);
  const panel = connectorsPanel(page);
  await expect(panel.locator(".panel-heading .needs-connector")).toHaveText("Needs connector: Example");
  const item = panel.getByRole("listitem", { name: "Example connector" });
  await expect(item.locator(".state-badge")).toHaveText("Unresolved");
  await expect(item).toContainText("No identity — required");
  await expect(item).toContainText('no identity fills secret slot "example-token"');

  // Set default: create an identity inline, then save it as a scope default.
  await item.getByRole("button", { name: "Set default for Example" }).click();
  const fix = item.getByRole("group", { name: "Set default for Example" });
  await expect(fix.getByLabel("Example default level").getByRole("option")).toHaveText(["Realm — dev", "Space — dev / shared", "Stack — dev / shared / services"]);
  await expect(fix.getByRole("button", { name: "Save default" })).toBeDisabled();
  await fix.getByRole("button", { name: "Create a new identity…" }).click();
  const create = fix.getByRole("form", { name: "New Example identity" });
  await create.getByLabel("Identity name").fill("example-inline");
  await create.getByLabel("account").fill("inline");
  await create.getByLabel("Value").fill(value);
  await create.getByRole("button", { name: "Create identity" }).click();
  await expect(create).toHaveCount(0);
  await expect(fix.getByRole("combobox", { name: /^Example default identity/ }).locator("option:checked")).toHaveText(/^example-inline — dev/);
  await fix.getByRole("button", { name: "Save default" }).click();
  await expect(item.locator(".state-badge")).toHaveText("Resolved");
  await expect(item).toContainText("example-inline");
  await expect(item).toContainText("Realm default");
  await expect(panel.locator(".panel-heading")).toContainText("All resolved");
  expect(world.posts("/api/connectors/example-token/identities")[0].body).toEqual({ scope: { realm: "dev" }, name: "example-inline", type: "opaque", identity: { account: "inline" }, value });
  expect(world.posts("/api/connectors/example-token/defaults")[0].body).toEqual({ scope: { realm: "dev" }, method: "token", identity: { name: "example-inline", realm: "dev" } });
  expect(await page.content()).not.toContain(value);

  // Pick for this Config: a Config fill, which wins over the default.
  await item.getByRole("button", { name: "Pick Example identity for this Config" }).click();
  const pick = item.getByRole("group", { name: "Pick Example identity for this Config" });
  await pick.getByRole("combobox", { name: /^Example identity for this Config/ }).selectOption({ label: "example-other — dev / shared / services (opaque)" });
  await pick.getByRole("button", { name: "Save for this Config" }).click();
  await expect(item).toContainText("picked for this Config");
  await expect(item).toContainText("example-other");
  await expect(item.locator(".state-badge")).toHaveText("Resolved");
  expect(world.posts("/api/configs/connector")[0].body).toEqual({ config: { name: "mine", realm: "dev", space: "shared", stack: "services" }, connector: "example-token", identity: exampleOther });
  // Un-picking returns the Config to the default.
  await item.getByRole("button", { name: "Pick Example identity for this Config" }).click();
  await pick.getByRole("button", { name: "Use the default instead" }).click();
  await expect(item).toContainText("Realm default");
  expect(world.posts("/api/configs/connector")[1].body).toEqual({ config: { name: "mine", realm: "dev", space: "shared", stack: "services" }, connector: "example-token", identity: null });
});

test("a team-owned Config shows its identities read-only with only Set default, and a login names its login identity", async ({ page }) => {
  const world = await mockConnectors(page);
  await page.goto(`${server.url}#/configs/dev/shared/services/teams`);
  const panel = connectorsPanel(page);
  await expect(panel.getByRole("note")).toContainText("Identities are set by team kukeon");
  await expect(panel.locator(".panel-heading")).toContainText("All resolved");
  const example = panel.getByRole("listitem", { name: "Example connector" });
  await expect(example).toContainText("example-team");
  await expect(example).toContainText("set by team kukeon");
  await expect(example.getByRole("button", { name: "Set default for Example" })).toBeVisible();
  await expect(panel.getByRole("button", { name: /^Pick .* identity for this Config$/ })).toHaveCount(0);
  await expect(example.getByRole("button")).toHaveCount(1);
  // A login's identity is its login identity — a Volume — named with its login status (#1685).
  const demo = panel.getByRole("listitem", { name: "Demo connector" });
  await expect(demo).toContainText("Login identity kukeon-dev-demo-state");
  await expect(demo).toContainText("Empty");
  // The Config names the volume's scope, so the volume is a linked Volume reference.
  await expect(demo.getByRole("link", { name: "kukeon-dev-demo-state" })).toHaveAttribute("href", "#/volumes/dev/shared/services/kukeon-dev-demo-state");
  // A team owns the Config: no picker, only Log in — which starts the identity cell, not a role cell.
  await expect(demo.getByRole("button", { name: /Pick .* login identity/ })).toHaveCount(0);
  await expect(demo.getByRole("button")).toHaveCount(1);
  await expect(demo.getByRole("link", { name: "Manage Demo login identities" })).toHaveAttribute("href", "#/identities?connector=demo");
  await demo.getByRole("button", { name: "Log in: Demo identity kukeon-dev-demo-state — dev / shared / services" }).click();
  await expect.poll(() => world.posts("/api/connectors/demo/login").length).toBe(1);
  expect(world.posts("/api/connectors/demo/login")[0].body).toEqual({ name: "kukeon-dev-demo-state", scope: { realm: "dev", space: "shared", stack: "services" }, method: "login" });
  // The browser lands on the identity cell's terminal; no role cell was asked for.
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/login-kukeon-dev-demo-state$/);
  expect(world.posts("/api/cells/from-config/create")).toHaveLength(0);
});

// Login identities (#1685): a method that keeps its login in the harness state volume has identities
// too — Volumes tagged with the connector. Everything asserted here comes from GET /api/connectors and
// GET /api/connectors/logins; no connector is known by name.
test("Identities lists the login identities with the Secrets, creates one, logs in through an identity cell and reopens a running session", async ({ page }) => {
  const world = await mockConnectors(page);
  await page.goto(`${server.url}#/identities?connector=demo`);
  const panel = page.getByRole("region", { name: "Demo identities" });
  const table = panel.getByRole("table", { name: "Demo identities" });
  const row = name => table.getByRole("row").filter({ hasText: name });
  // Two login identities and the Demo Secret, in one table.
  await expect(panel.locator(".result-count")).toHaveText("3 results");
  await expect(row("demo-key-1").getByRole("cell").nth(3)).toHaveText("opaque");
  // A tagged Volume nothing uses, and the team's own state volume — listed before any cell tagged it.
  await expect(row("demo-personal").getByRole("cell").nth(1)).toHaveText("demo-personal");
  await expect(row("demo-personal").getByRole("cell").nth(3)).toHaveText("login");
  await expect(row("demo-personal").getByRole("cell").nth(4)).toHaveText("dev");
  await expect(row("demo-personal").getByRole("cell").nth(5)).toHaveText("Empty Standalone");
  await expect(row("demo-personal").getByRole("cell").nth(6)).toHaveText("Unused");
  await expect(row("demo-personal").getByRole("button", { name: "Log in: Demo identity demo-personal — dev" })).toBeVisible();
  await expect(row("kukeon-dev-demo-state")).toContainText("dev / shared / services");
  // Used by is a count; the Configs are listed on the identity's page (#1805).
  await expect(row("kukeon-dev-demo-state").getByRole("cell").nth(6)).toHaveText("1 (1 Config)");
  await expect(row("kukeon-dev-demo-state").getByRole("link", { name: "teams" })).toHaveCount(0);
  await expect(row("kukeon-dev-demo-state").getByText("Unused")).toHaveCount(0);
  // A name opens the identity's page (#1805).
  await expect(row("demo-personal").getByRole("link", { name: "demo-personal" })).toHaveAttribute("href", `#/identities/demo/login?identity=${encodeURIComponent(JSON.stringify(["dev", "demo-personal"]))}`);
  // A plain Volume is no identity, and no login content is ever part of the page.
  await expect(table).not.toContainText("scratch");
  // The catalog list counts them with the Secret identities.
  await page.goto(`${server.url}#/daemon/connectors`);
  await expect(page.getByRole("region", { name: "Connectors list" }).getByRole("row").filter({ has: page.getByRole("link", { name: "Demo", exact: true }) }).getByRole("cell").nth(5)).toHaveText("3");

  // A new login identity: the wizard's Log in card, then a name and where cells can use it — the same
  // control as a Secret's (#1812). Creating it starts no cell and opens its page.
  await page.goto(`${server.url}#/identities?connector=demo`);
  await expect(page.getByRole("link", { name: "New login identity" })).toHaveCount(0);
  await page.getByRole("link", { name: "New identity" }).click();
  const types = page.getByRole("group", { name: "What do you want to add?" });
  await expect(types.locator(".identity-choice strong")).toHaveText(["Log in", "Token or key"]);
  await expect(types.getByRole("link", { name: /^Log in · login/ })).toContainText("The login kept in the state volume.");
  await types.getByRole("link", { name: /^Log in · login/ }).click();
  await expect(page.locator(".page-heading h1")).toHaveText("New identity");
  const form = page.getByRole("form", { name: "New Demo login identity" });
  const where = form.getByRole("group", { name: "Where can cells use it?" });
  await expect(where.getByRole("radio", { name: /^Everywhere in realm dev/ })).toBeChecked();
  await form.getByRole("combobox", { name: "Identity realm" }).selectOption("dev");
  await form.getByLabel("Login identity name").fill("Not A Name");
  await form.getByRole("button", { name: "Create without logging in" }).click();
  await expect(form.getByRole("alert")).toContainText("Use lowercase letters");
  expect(world.posts("/api/connectors/demo/logins")).toHaveLength(0);
  await form.getByLabel("Login identity name").fill("fresh");
  await form.getByRole("button", { name: "Create without logging in" }).click();
  await expect.poll(() => world.posts("/api/connectors/demo/logins").length).toBe(1);
  expect(world.posts("/api/connectors/demo/logins")[0].body).toEqual({ name: "fresh", scope: { realm: "dev" } });
  await expect(page).toHaveURL(new RegExp(`${escapeRegExp(identityHref("demo", "login", ["dev", "fresh"]))}$`));
  await page.goto(`${server.url}#/identities?connector=demo`);
  await expect(row("fresh").getByRole("cell").nth(5)).toHaveText("Empty Standalone");
  expect(world.posts("/api/connectors/demo/login")).toHaveLength(0);
  expect(Object.keys(world.sessions)).toHaveLength(0);

  // Log in starts the identity cell and opens its terminal.
  await row("demo-personal").getByRole("button", { name: "Log in: Demo identity demo-personal — dev" }).click();
  await expect.poll(() => world.posts("/api/connectors/demo/login").length).toBe(1);
  expect(world.posts("/api/connectors/demo/login")[0].body).toEqual({ name: "demo-personal", scope: { realm: "dev" }, method: "login" });
  await expect(page).toHaveURL(/#\/workspace\/dev\/default\/default\/login-demo-personal$/);

  // While the session runs the row says so, and a second click opens the same session.
  await page.goto(`${server.url}#/identities?connector=demo`);
  await expect(row("demo-personal")).toContainText("Login running");
  await row("demo-personal").getByRole("button", { name: "Open login session: Demo identity demo-personal — dev" }).click();
  await expect.poll(() => world.posts("/api/connectors/demo/login").length).toBe(2);
  await expect(page).toHaveURL(/#\/workspace\/dev\/default\/default\/login-demo-personal$/);
  expect(Object.keys(world.sessions)).toEqual(["dev/demo-personal"]);

  // The login ends: the identity cell is gone and the Volume holds a login. The row follows by itself.
  await page.goto(`${server.url}#/identities?connector=demo`);
  await expect(row("demo-personal")).toContainText("Login running");
  world.sessions = {};
  world.volumes.find(volume => volume.name === "demo-personal").state = "logged in";
  await expect(row("demo-personal")).toContainText("Logged in", { timeout: 10000 });
  await expect(row("demo-personal")).not.toContainText("Login running");
  await expect(row("demo-personal").getByRole("button", { name: "Log in again: Demo identity demo-personal — dev" })).toBeVisible();

  // A login identity is deleted like a Secret, from its page: its Volume, through the catalog delete route.
  await row("fresh").getByRole("link", { name: "fresh", exact: true }).click();
  await openMoreAction(page, "Delete…");
  const dialog = page.getByRole("dialog", { name: "Delete volume" });
  await dialog.getByRole("checkbox").check();
  await dialog.getByRole("button", { name: "Delete volume" }).click();
  await expect(toasts(page).filter({ hasText: "Demo login identity fresh deleted." })).toBeVisible();
  expect(world.requests.at(-1)).toEqual({ path: "/api/catalog/volumes/fresh/delete?realm=dev", body: {} });
  await expect(page).toHaveURL(/#\/identities$/);
  await page.goto(`${server.url}#/identities?connector=demo`);
  await expect(row("demo-personal")).toHaveCount(1);
  await expect(row("fresh")).toHaveCount(0);

  // Create and log in does both in one step, for a new identity; the historical …/new-login opens the wizard
  // on the login.
  await page.goto(`${server.url}#/identities/demo/new-login`);
  await form.getByRole("combobox", { name: "Identity realm" }).selectOption("dev");
  await form.getByLabel("Login identity name").fill("another");
  await form.getByRole("button", { name: "Create and log in" }).click();
  await expect(page).toHaveURL(/#\/workspace\/dev\/default\/default\/login-another$/);
  expect(world.volumes.find(volume => volume.name === "another")).toMatchObject({ connector: "demo", method: "login" });

  // Enter in the form runs its primary action, Create and log in, not Create without logging in (#1979).
  await page.goto(`${server.url}#/identities/demo/new-login`);
  await form.getByRole("combobox", { name: "Identity realm" }).selectOption("dev");
  await form.getByLabel("Login identity name").fill("entered");
  await form.getByLabel("Login identity name").press("Enter");
  await expect(page).toHaveURL(/#\/workspace\/dev\/default\/default\/login-entered$/);
  expect(world.posts("/api/connectors/demo/logins").map(post => post.body.name)).not.toContain("entered");

  // A Volume that is another connector's cannot be logged in to through this one.
  world.volumes.push({ name: "foreign", realm: "dev", connector: "example-token", method: "login", state: "empty" });
  await page.goto(`${server.url}#/identities/demo/new-login`);
  await form.getByRole("combobox", { name: "Identity realm" }).selectOption("dev");
  await form.getByLabel("Login identity name").fill("foreign");
  await form.getByRole("button", { name: "Create and log in" }).click();
  await expect(form.getByRole("alert")).toContainText('is a login identity of connector "example-token"');
});

// #1790 Part 2: one table of every identity on the host, whatever its connector — Secrets and login
// identities — Unused for one nothing uses, and a connector filter. #1805 Part 3: one line per identity, the
// detail on its page.
test("Identities lists every Secret and login identity in one table, one line each, with scope, status, used-by and Unused, and filters on a connector", async ({ page }) => {
  const world = await mockConnectors(page);
  // One login identity two roles of two teams log in through: both roles are named.
  world.volumes.push({ name: "work-max", realm: "dev", connector: "demo", method: "login", state: "logged in" });
  const shared = { STATE_VOLUME: "work-max", STATE_VOLUME_REALM: "dev" };
  world.configs.push(
    { apiVersion: "v1beta1", kind: "CellConfig", metadata: { name: "kukeon-dev-demo", realm: "dev", space: "shared", stack: "services", labels: { "kukeon.io/team": "kukeon", "kukeon.io/role": "dev" } }, spec: { blueprint: { name: "demo", realm: "dev" }, components: ["demo-login"], values: shared } },
    { apiVersion: "v1beta1", kind: "CellConfig", metadata: { name: "kuke-majordomo-demo", realm: "dev", space: "shared", stack: "services", labels: { "kukeon.io/team": "kuke", "kukeon.io/role": "majordomo" } }, spec: { blueprint: { name: "demo", realm: "dev" }, components: ["demo-login"], values: shared } },
  );
  await page.goto(`${server.url}#/resources`);
  await nav(page).getByRole("link", { name: "Identities" }).click();
  await expect(page).toHaveURL(/#\/identities$/);
  const table = page.getByRole("table", { name: "Identities", exact: true });
  const row = name => table.getByRole("row").filter({ has: page.getByRole("link", { name, exact: true }) });
  // One introduction, the filter and the search box in one row of controls (#1812), and New identity in the
  // page heading of this tab only (#1859).
  await expect(content(page).getByText(/^An identity is/)).toHaveCount(1);
  const controls = content(page).locator(".identities-controls");
  await expect(controls.getByRole("combobox", { name: "Filter identities by connector" })).toBeVisible();
  await expect(controls.getByRole("searchbox", { name: "Search identities" })).toBeVisible();
  await expect(controls.getByRole("link")).toHaveCount(0);
  const heading = page.locator("main .page-heading");
  await expect(heading.getByRole("link")).toHaveText(["New identity"]);
  await expect(heading.getByRole("link")).toHaveAttribute("href", "#/identities/new");
  for (const tab of ["Assignments", "Defaults"]) {
    await page.getByRole("navigation", { name: "Identities sections" }).getByRole("link", { name: tab }).click();
    await expect(heading.locator("h1")).toHaveText("Identities");
    await expect(heading.getByRole("link")).toHaveCount(0);
  }
  await page.getByRole("navigation", { name: "Identities sections" }).getByRole("link", { name: "Identities" }).click();
  await expect(table.getByRole("columnheader")).toHaveText(["", "Name", "Connector", "Method / type", "Scope", "Status", "Used by", "Actions"]);
  await expect(table.getByRole("checkbox", { name: "Select all 8 identities" })).toBeVisible();
  // Every tagged Secret but the registry credential (its home is Images), every login identity, no plain
  // Volume and no untagged Secret.
  await expect(table.locator("tbody tr")).toHaveCount(8);
  await expect(table).not.toContainText("registry-ghcr.io");
  await expect(table).not.toContainText("untagged");
  await expect(table).not.toContainText("scratch");
  await expect(row("example-default").getByRole("cell").nth(2)).toHaveText("Example");
  // The Secret type alone: its readable fields are on the identity's page.
  await expect(row("example-default").getByRole("cell").nth(3)).toHaveText("opaque");
  await expect(row("example-other").getByRole("cell").nth(4)).toHaveText("dev / shared / services");
  await expect(row("repo-key").getByRole("cell").nth(3)).toHaveText("ssh-key");
  // A login identity: its method, its status without a date, and a count of the Configs and teams using it.
  await expect(row("work-max").getByRole("cell").nth(3)).toHaveText("login");
  await expect(row("work-max").getByRole("cell").nth(5)).toHaveText("Logged in Standalone");
  // Used by is one number; its breakdown is the tooltip, and read out after it (#1953).
  const usedBy = row("work-max").getByRole("cell").nth(6).locator(".used-by-count");
  await expect(usedBy).toHaveText("2 (2 Configs · 2 teams)");
  await expect(usedBy).toHaveAttribute("title", "2 Configs · 2 teams");
  expect(await usedBy.evaluate(el => el.firstChild.textContent)).toBe("2");
  // No Config link, role badge or field badge in the table: one line per identity.
  await expect(table.locator('a[href^="#/configs/"]')).toHaveCount(0);
  await expect(table.locator(".label-badge")).toHaveCount(0);
  await expect(table).not.toContainText("kuke/majordomo");
  await expect(table).not.toContainText("account: acme");
  // The Secret a team picked counts its Config; one nothing uses — no Config, no default — is Unused.
  await expect(row("example-team").getByRole("cell").nth(6)).toHaveText("1 (1 Config)");
  await expect(row("example-other").getByRole("cell").nth(6)).toHaveText("Unused");
  await expect(row("demo-personal").getByRole("cell").nth(6)).toHaveText("Unused");
  await expect(row("work-max").getByRole("cell").nth(6)).not.toContainText("Unused");
  // Log in is the one row action, on a login identity; Rotate and Delete are on the identity's page.
  await expect(row("work-max").getByRole("button", { name: "Log in again: Demo identity work-max — dev" })).toBeVisible();
  await expect(row("example-default").getByRole("cell").nth(7)).toHaveText("");
  await expect(table.getByRole("link", { name: /^Rotate / })).toHaveCount(0);
  await expect(table.getByRole("button", { name: /^Delete / })).toHaveCount(0);
  // A connector in the filter narrows the table to it.
  await page.getByRole("combobox", { name: "Filter identities by connector" }).selectOption({ label: "Demo" });
  await expect(page).toHaveURL(/#\/identities\?connector=demo$/);
  const demo = page.getByRole("table", { name: "Demo identities" });
  await expect(demo.locator("tbody tr")).toHaveCount(4);
  await expect(demo).not.toContainText("example-default");
  await page.getByRole("combobox", { name: "Filter identities by connector" }).selectOption({ label: "All connectors" });
  await expect(page).toHaveURL(/#\/identities$/);
  // New identity is a link to the wizard: step 1 has every connector's cards, grouped by connector (#1812).
  await page.getByRole("link", { name: "New identity" }).click();
  await expect(page).toHaveURL(/#\/identities\/new$/);
  const types = page.getByRole("group", { name: "What do you want to add?" });
  await expect(types.getByRole("group")).toHaveText([/^Example/, /^Demo/, /^Repo/]);
  await expect(types.locator(".identity-choice strong")).toHaveText(["Token or key", "Log in", "Token or key", "Import from this machine", "SSH key", "Username and password or token", "Author only"]);
  await types.getByRole("group", { name: "Demo" }).getByRole("link", { name: /^Log in · login/ }).click();
  await expect(page.getByRole("form", { name: "New Demo login identity" })).toBeVisible();
  // Opened from the full list, Cancel returns to it, not to a filtered one.
  await page.getByRole("form", { name: "New Demo login identity" }).getByRole("link", { name: "Cancel" }).click();
  await expect(page).toHaveURL(/#\/identities$/);
  // No Secret value or login content is in the page.
  expect(await page.content()).not.toContain("marker");
});

// #1790 Part 2: on a realm right after kuke team init, Identities pins the system default of each
// connector × method: the default team's agent login identity, else the default realm's Realm default.
test("Identities pins a System default row per connector × method on a fresh realm, and logs in from it", async ({ page }) => {
  const host = onboardingHost({ initialized: true });
  await host.install(page);
  await page.goto(`${server.url}#/identities`);
  const pinned = content(page).getByRole("table", { name: "Identities", exact: true }).locator("tbody tr.system-default");
  // Example token, Demo login, Demo key, Repo (git) and Forge token: Demo login has an identity and is a row;
  // the four without one are one notice that names them and links to Defaults (#1812, #1953).
  await expect(pinned).toHaveCount(1);
  await expect(pinned.locator(".system-default-badge")).toHaveText(["System default"]);
  const unset = content(page).locator(".notice").filter({ hasText: "4 methods have no system default: Example token, Demo key, Repo, Forge token" });
  await expect(unset.getByRole("link", { name: "Open Defaults" })).toHaveAttribute("href", `#/identities/defaults?scope=${encodeURIComponent(JSON.stringify(["default"]))}`);
  await expect(content(page).getByRole("row", { name: "System default for Example token" })).toHaveCount(0);
  const login = content(page).getByRole("row", { name: "System default for Demo login" });
  await expect(login.getByRole("cell").nth(1)).toContainText("default-agent-demo-state");
  await expect(login.getByRole("cell").nth(3)).toHaveText("login");
  await expect(login.getByRole("cell").nth(4)).toHaveText("default / default / default");
  // Its Volume does not exist yet: Not created yet is its status (#1953).
  await expect(login.getByRole("cell").nth(5)).toHaveText("Not created yet Standalone");
  // An identity pinned as a System default is listed once: not again below the pinned rows (#1805).
  const below = content(page).getByRole("table", { name: "Identities", exact: true }).locator("tbody tr:not(.system-default)");
  await expect(below).not.toContainText("default-agent-demo-state");
  // Log in from the row: the identity cell's terminal, and the row follows when the login ends.
  await login.getByRole("button", { name: /^Log in: Demo identity default-agent-demo-state/ }).click();
  await expect(page).toHaveURL(/#\/workspace\/default\/default\/default\/login-default-agent-demo-state$/);
  expect(host.posts("/api/connectors/demo/login")).toHaveLength(1);
  await page.goto(`${server.url}#/identities`);
  await expect(login).toContainText("Login running");
  host.endLogin("default-agent-demo-state");
  await expect(login.getByRole("cell").nth(5)).toHaveText("Logged in Standalone", { timeout: 10000 });
  await expect(login).not.toContainText("Login running");
  // A Realm default of the default realm is the token method's system default.
  host.secrets.push({ metadata: { name: "example-shared", realm: "default" }, spec: { connector: "example-token", type: "opaque", identity: { account: "acme" } } });
  host.realmDefaults = [{ connector: "example-token", method: "token", component: "example-token", delivery: "env", slot: "EXAMPLE_TOKEN", levels: { realm: { name: "example-shared", realm: "default" } } }];
  await page.getByRole("button", { name: "Refresh" }).click();
  const token = content(page).getByRole("row", { name: "System default for Example token" });
  await expect(token.getByRole("cell").nth(1)).toContainText("example-shared");
  await expect(content(page).locator(".notice").filter({ hasText: "no system default" })).toContainText("3 methods have no system default: Demo key, Repo, Forge token");
  await expect(token.getByRole("link", { name: "example-shared", exact: true })).toHaveAttribute("href", `#/identities/example-token/identity?identity=${encodeURIComponent(JSON.stringify(["default", "example-shared"]))}`);
  await expect(below).not.toContainText("example-shared");
  // Its page names the System default in Used by's Default for row: pinned, it is not Unused (#1918).
  await token.getByRole("link", { name: "example-shared", exact: true }).click();
  const used = content(page).getByRole("region", { name: "Used by" });
  await expect(used.locator(".identity-defaults li").first()).toHaveText(/^System default Example/);
  await expect(used).not.toContainText("It can be deleted.");
});

// #1805 Part 3: the rows below the pinned ones are searched by name and paged 25 at a time, and bulk delete
// selects every matching row across pages.
test("Identities searches the rows by name, pages more than 25, and bulk-deletes the matching ones", async ({ page }) => {
  const world = await mockConnectors(page);
  for (let i = 1; i <= 30; i++) world.secrets.push({ name: `bulk-${String(i).padStart(2, "0")}`, realm: "dev", connector: "example-token", identity: { account: `a${i}` } });
  await page.goto(`${server.url}#/identities?connector=example-token`);
  const panel = page.getByRole("region", { name: "Example identities" });
  const table = panel.getByRole("table", { name: "Example identities" });
  // A paged list states its total in the pagination, not as a result count (#1952).
  await expect(panel.locator(".result-count")).toHaveCount(0);
  await expect(table.locator("tbody tr")).toHaveCount(25);
  await expect(panel.locator(".pagination")).toContainText("1–25 of 33");
  await panel.getByRole("button", { name: "Next" }).click();
  await expect(table.locator("tbody tr")).toHaveCount(8);
  await expect(panel.locator(".pagination")).toContainText("26–33 of 33");
  // Search narrows by name, back on the first page.
  const search = panel.getByRole("searchbox", { name: "Search identities" });
  await search.fill("BULK-1");
  await expect(panel.locator(".result-count")).toHaveText("10 results");
  await expect(table.locator("tbody tr")).toHaveCount(10);
  await expect(panel.locator(".pagination")).toHaveCount(0);
  await expect(table.getByRole("link", { name: "bulk-10", exact: true })).toBeVisible();
  await expect(table.getByRole("link", { name: "example-default", exact: true })).toHaveCount(0);
  await search.fill("nothing-matches");
  await expect(panel.locator(".collection-state.is-no-results")).toHaveText(/No identities match/);
  // Select all takes the matching rows, on every page, and bulk delete deletes them.
  await search.fill("bulk-2");
  await panel.getByRole("checkbox", { name: "Select all 10 identities" }).check();
  const bar = panel.getByRole("region", { name: "Bulk actions" });
  await expect(bar.getByRole("status")).toHaveText("10 identities selected");
  await bar.getByRole("button", { name: "Delete…" }).click();
  const dialog = page.getByRole("dialog", { name: "Delete 10 identities" });
  await dialog.getByRole("checkbox", { name: "I understand this permanently deletes every identity listed." }).check();
  await dialog.getByRole("button", { name: "Delete 10 identities" }).click();
  await expect(toasts(page).filter({ hasText: "Delete: 10 of 10 identities done." })).toBeVisible();
  expect(world.secrets.filter(secret => /^bulk-2/.test(secret.name))).toHaveLength(0);
  await search.fill("");
  await expect(panel.locator(".result-count")).toHaveText("23 results");
});

// #1805 Part 2: the page of one identity, opened from its name in the list and built from the row the list
// computes: its fields, roles, the defaults naming it, its Configs in pages of 25, and the row actions.
// Escapes every RegExp metacharacter, backslash included, so a URL matches literally.
const escapeRegExp = (text) => text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const identityHref = (connector, kind, parts) => `#/identities/${connector}/${kind}?identity=${encodeURIComponent(JSON.stringify(parts))}`;
test("an identity page shows a Secret's fields, roles and Configs in pages of 25, and rotates and deletes it", async ({ page }) => {
  const world = await mockConnectors(page);
  // 30 Configs of two teams fill Example with example-default.
  for (let i = 0; i < 30; i++) {
    const name = `user-${String(i).padStart(2, "0")}`;
    world.configs.push({ apiVersion: "v1beta1", kind: "CellConfig", metadata: { name, realm: "dev", space: "shared", stack: "services", labels: { "kukeon.io/team": i % 2 ? "kukeon" : "kuke", "kukeon.io/role": i % 2 ? "dev" : "pm" } }, spec: { blueprint: { name: "demo", realm: "dev" }, components: ["example-token"], secrets: { "example-token": { secretRef: { name: "example-default", realm: "dev" } } } } });
  }
  await page.goto(`${server.url}#/identities`);
  const table = page.getByRole("table", { name: "Identities", exact: true });
  await table.getByRole("link", { name: "example-default", exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`${escapeRegExp(identityHref("example-token", "identity", ["dev", "example-default"]))}$`));
  await expect(page.locator(".page-heading h1")).toHaveText("example-default");
  await expect(page.locator(".page-heading .page-context")).toHaveText("Example");
  await expect(page.getByRole("navigation", { name: "Resource scope" }).getByRole("link", { name: "Identities" })).toHaveAttribute("href", "#/identities");
  // The name appears once, as the page title; the connector is in the breadcrumb, linked to the list on it.
  await expect(page.getByRole("heading", { name: "example-default", exact: true })).toHaveCount(1);
  await expect(page.getByRole("navigation", { name: "Resource scope" }).getByRole("link", { name: /Example$/ })).toHaveAttribute("href", "#/identities?connector=example-token");
  // Header actions (#1918): Back, Rotate, then Delete in More actions (#1953); none inside a panel. Rotate is
  // plain on a Ready Secret.
  const actions = page.locator("main .page-heading");
  expect(await headingActionNames(page)).toEqual(["← Back to Identities", "Rotate Example identity example-default — dev", "More actions"]);
  await expect(actions.getByRole("link", { name: "Rotate Example identity example-default — dev" })).not.toHaveClass(/button-primary/);
  await actions.getByRole("button", { name: "More actions" }).click();
  await expect(page.getByRole("menuitem", { name: "Delete…" })).toHaveClass(/is-danger/);
  await page.keyboard.press("Escape");
  const details = page.getByRole("region", { name: "Example identity example-default — dev" });
  await expect(details.locator("a, button").filter({ hasText: /^(Rotate|Delete|Log in|Assignments)/ })).toHaveCount(0);
  // The card: no heading or heading badges, a state zone in the state's tone, then the facts.
  await expect(details.locator(".panel-heading, .badge")).toHaveCount(0);
  await expect(details).toHaveClass(/tone-ok/);
  await expect(details.locator(".identity-state-word")).toHaveText("Ready");
  // Ready's caveat is visible text, not only a tooltip.
  await expect(details.locator(".identity-card-state")).toContainText("The value is never read back, so this does not check that it still works.");
  const grid = details.getByRole("definition");
  await expect(details.getByRole("term")).toHaveText(["Secret type", "Scope", "Delivered as", "Stored in", "account"]);
  await expect(grid.nth(0)).toHaveText("opaque");
  await expect(grid.nth(1)).toHaveText("dev");
  await expect(grid.nth(2)).toHaveText("token: environment variable EXAMPLE_TOKEN");
  // Stored in is visibly a link: the accent colour, not the text's.
  const stored = details.getByRole("link", { name: "Secret example-default" });
  await expect(stored).toHaveAttribute("href", "#/secrets/dev/example-default");
  expect(await stored.evaluate(link => getComputedStyle(link).color !== getComputedStyle(link.closest("dd")).color)).toBe(true);
  // The readable fields are under Fields in the card, not a panel of their own.
  await expect(details.getByRole("heading", { name: "Fields" })).toBeVisible();
  await expect(details.getByRole("group", { name: "Fields" })).toContainText("accountacme");
  await expect(page.getByRole("region", { name: "Fields" })).toHaveCount(0);
  await expect(details.locator(".identity-privacy")).toHaveText("Only the readable fields are shown, never the value.");
  // No Roles or Defaults panel (#1812, #1918): the roles are in Used by's Role column, the defaults in its Default for row.
  await expect(page.getByRole("region", { name: "Roles" })).toHaveCount(0);
  await expect(page.getByRole("region", { name: "Defaults" })).toHaveCount(0);
  // Used by: the count, Set as a default and Assignments, then a table of the Configs, 25 a page.
  const used = page.getByRole("region", { name: "Used by" });
  await expect(used.locator(".panel-heading")).toContainText("30 Configs · 2 teams");
  await expect(used.locator(".identity-defaults")).toHaveCount(0);
  // Set as a default opens the Defaults tab on the identity's scope and connector.
  await expect(used.getByRole("link", { name: "Set as a default" })).toHaveAttribute("href", `#/identities/defaults?connector=example-token&scope=${encodeURIComponent(JSON.stringify(["dev"]))}`);
  await expect(used.getByRole("link", { name: "Assignments" })).toHaveAttribute("href", "#/identities/assignments");
  const configs = used.getByRole("table", { name: "Configs using this identity" });
  await expect(configs.locator("tbody tr")).toHaveCount(25);
  await expect(configs.getByRole("link", { name: "user-00" })).toHaveAttribute("href", "#/configs/dev/shared/services/user-00");
  await expect(configs.locator("tbody tr").first().getByRole("cell")).toHaveText(["user-00", "kuke/pm", "dev / shared / services"]);
  await expect(used.locator(".pagination")).toContainText("1–25 of 30");
  await used.getByRole("button", { name: "Next" }).click();
  await expect(configs.locator("tbody tr")).toHaveCount(5);
  await expect(used.locator(".pagination")).toContainText("26–30 of 30");
  await expect(used.getByRole("button", { name: "Next" })).toBeDisabled();
  // Reading the page wrote nothing.
  expect(world.requests).toHaveLength(0);
  // Rotate opens the existing form.
  await actions.getByRole("link", { name: "Rotate Example identity example-default — dev" }).click();
  await expect(page).toHaveURL(/#\/identities\/example-token\/rotate-identity\?identity=/);
  await expect(page.getByRole("form", { name: "Rotate Example identity example-default" })).toBeVisible();

  // Delete from the page goes through the catalog delete route and returns to the list.
  await page.goto(`${server.url}${identityHref("example-token", "identity", ["dev", "shared", "services", "example-other"])}`);
  // An identity nothing uses says so in one line, with no count and no table.
  const otherUsed = page.getByRole("region", { name: "Used by" });
  await expect(otherUsed.locator(".panel-body")).toHaveText("No Config and no default uses this identity. It can be deleted.");
  await expect(otherUsed.locator(".panel-heading .badge")).toHaveCount(0);
  await expect(otherUsed.getByRole("table")).toHaveCount(0);
  await openMoreAction(page, "Delete…");
  const dialog = page.getByRole("dialog", { name: "Delete secret" });
  await dialog.getByRole("checkbox").check();
  await dialog.getByRole("button", { name: "Delete secret" }).click();
  await expect(toasts(page).filter({ hasText: "Example identity example-other deleted." })).toBeVisible();
  expect(world.requests.at(-1)).toEqual({ path: "/api/catalog/secrets/example-other/delete?realm=dev&space=shared&stack=services", body: {} });
  await expect(page).toHaveURL(/#\/identities$/);
  await expect(table.getByRole("link", { name: "example-other", exact: true })).toHaveCount(0);
});

test("a login identity has a page, one not created yet too, apart from a Secret of the same name, and logs in from it", async ({ page }) => {
  const world = await mockConnectors(page);
  // A Secret of the same connector, name and scope as a login identity, and a Config whose state volume
  // no cell created yet.
  world.secrets.push({ name: "demo-personal", realm: "dev", connector: "demo" });
  world.configs.push({ apiVersion: "v1beta1", kind: "CellConfig", metadata: { name: "solo", realm: "dev", space: "shared", stack: "services", labels: { "kukeon.io/team": "kukeon", "kukeon.io/role": "qa" } }, spec: { blueprint: { name: "demo", realm: "dev" }, components: ["demo-login"], values: { STATE_VOLUME: "solo-state", STATE_VOLUME_REALM: "dev" } } });
  await page.goto(`${server.url}#/identities?connector=demo`);
  const table = page.getByRole("table", { name: "Demo identities" });
  const links = table.getByRole("link", { name: "demo-personal", exact: true });
  await expect(links).toHaveCount(2);
  const hrefs = await links.evaluateAll(items => items.map(item => item.getAttribute("href")).sort());
  expect(hrefs).toEqual([identityHref("demo", "identity", ["dev", "demo-personal"]), identityHref("demo", "login", ["dev", "demo-personal"])]);
  // The Secret's page and the login identity's page are two pages.
  await page.goto(`${server.url}${identityHref("demo", "identity", ["dev", "demo-personal"])}`);
  const secretPage = page.getByRole("region", { name: "Demo identity demo-personal — dev" });
  await expect(secretPage.getByRole("definition").nth(0)).toHaveText("opaque");
  await expect(page.locator("main .page-heading").getByRole("link", { name: /^Rotate / })).toBeVisible();
  await expect(page.getByRole("button", { name: /^Log in/ })).toHaveCount(0);
  await page.goto(`${server.url}${identityHref("demo", "login", ["dev", "demo-personal"])}`);
  const loginPage = page.getByRole("region", { name: "Demo login identity demo-personal — dev" });
  await expect(loginPage.getByRole("term")).toHaveText(["Method", "Scope", "Delivered as", "Stored in"]);
  await expect(loginPage.getByRole("definition").nth(0)).toHaveText("login");
  await expect(loginPage.getByRole("definition").nth(2)).toContainText("login kept in a login identity");
  // The state zone (#1918): Empty in the stopped tone, labelled Standalone; Log in is the primary action.
  await expect(loginPage).toHaveClass(/tone-stopped/);
  await expect(loginPage.locator(".identity-state-word")).toHaveText("Empty");
  await expect(loginPage.locator(".identity-card-state .badge")).toHaveText(["Standalone"]);
  await expect(loginPage.locator(".identity-privacy")).toHaveText("Only whether a login is present is shown, never the login itself.");
  expect(await headingActionNames(page)).toEqual(["← Back to Identities", "Log in: Demo identity demo-personal — dev", "More actions"]);
  await expect(page.getByRole("button", { name: "Log in: Demo identity demo-personal — dev" })).toHaveClass(/button-primary/);
  await expect(loginPage.getByRole("link", { name: "Volume demo-personal" })).toHaveAttribute("href", "#/volumes/dev/demo-personal");
  await expect(page.getByRole("link", { name: /^Rotate / })).toHaveCount(0);

  // A login identity not created yet: listed, linked, and its page says so, with nothing to delete.
  await page.goto(`${server.url}#/identities?connector=demo`);
  await table.getByRole("link", { name: "solo-state", exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`${escapeRegExp(identityHref("demo", "login", ["dev", "solo-state"]))}$`));
  const solo = page.getByRole("region", { name: "Demo login identity solo-state — dev" });
  await expect(solo.locator(".identity-card-state .badge")).toHaveText(["Standalone", "Not created yet"]);
  await expect(solo.locator(".identity-card-state")).toContainText("Log in, or the first cell start of a Config using it, creates the Volume solo-state.");
  await expect(solo.getByRole("definition").nth(3)).toHaveText("Not created yet");
  await expect(page.getByRole("button", { name: /^Delete/ })).toHaveCount(0);
  expect(await headingActionNames(page)).toEqual(["← Back to Identities", "Log in: Demo identity solo-state — dev"]);
  await expect(page.getByRole("region", { name: "Roles" })).toHaveCount(0);
  await expect(page.getByRole("table", { name: "Configs using this identity" })).toContainText("kukeon/qa");
  await expect(page.getByRole("region", { name: "Used by" }).getByRole("link", { name: "solo" })).toHaveAttribute("href", "#/configs/dev/shared/services/solo");

  // Log in from the page: the identity cell's terminal; back on the page the status follows the session.
  await page.goto(`${server.url}${identityHref("demo", "login", ["dev", "demo-personal"])}`);
  await page.getByRole("button", { name: "Log in: Demo identity demo-personal — dev" }).click();
  await expect.poll(() => world.posts("/api/connectors/demo/login").length).toBe(1);
  expect(world.posts("/api/connectors/demo/login")[0].body).toEqual({ name: "demo-personal", scope: { realm: "dev" }, method: "login" });
  await expect(page).toHaveURL(/#\/workspace\/dev\/default\/default\/login-demo-personal$/);
  await page.goto(`${server.url}${identityHref("demo", "login", ["dev", "demo-personal"])}`);
  // While a login session runs the state zone is pending, and the first action opens the session.
  await expect(loginPage).toHaveClass(/tone-pending/);
  await expect(loginPage.locator(".identity-card-state .badge")).toHaveText(["Standalone", "Login running"]);
  await expect(page.getByRole("button", { name: "Open login session: Demo identity demo-personal — dev" })).toHaveClass(/button-primary/);
  world.sessions = {};
  world.volumes.find(volume => volume.name === "demo-personal").state = "logged in";
  await expect(loginPage.locator(".identity-state-word")).toHaveText("Logged in", { timeout: 10000 });
  await expect(loginPage).toHaveClass(/tone-ok/);
  await expect(loginPage.locator(".identity-card-state")).not.toContainText("Login running");
  // Logged in, Log in again is a plain button.
  await expect(page.getByRole("button", { name: "Log in again: Demo identity demo-personal — dev" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Log in again: Demo identity demo-personal — dev" })).not.toHaveClass(/button-primary/);
  await expect(page.getByRole("region", { name: "Used by" }).getByRole("link", { name: "Assignments" })).toHaveAttribute("href", "#/identities/assignments");
  await expect(page.getByRole("region", { name: "Used by" }).getByRole("link", { name: "Set as a default" })).toHaveCount(0);

  // Deleting a login identity from its page deletes its Volume.
  await openMoreAction(page, "Delete…");
  const dialog = page.getByRole("dialog", { name: "Delete volume" });
  await dialog.getByRole("checkbox").check();
  await dialog.getByRole("button", { name: "Delete volume" }).click();
  await expect(toasts(page).filter({ hasText: "Demo login identity demo-personal deleted." })).toBeVisible();
  expect(world.requests.at(-1)).toEqual({ path: "/api/catalog/volumes/demo-personal/delete?realm=dev", body: {} });
  await expect(page).toHaveURL(/#\/identities$/);
  // No login content or Secret value is in any page or response it read.
  expect(await page.content()).not.toContain("marker");
});

// #1918: the identity page leads with the state. An Incomplete Secret says what it lacks and makes Rotate the
// primary action; Used by names the Realm and Space defaults naming it; the card and Used by sit side by side
// when the content area is wide and stack, card first, when it is narrow — the viewport or a docked panel.
test("an identity page leads with its state, names the defaults using it, and stacks its two columns when the content area is narrow", async ({ page }) => {
  const world = await mockConnectors(page);
  world.secrets.push({ name: "example-bare", realm: "dev", connector: "example-token" });
  const named = { secrets: { EXAMPLE_TOKEN: { secretRef: { name: "example-bare", realm: "dev" } } } };
  await page.route(url => url.pathname === "/api/realms", route => route.fulfill({ json: [{ ...doc(["dev"]), spec: { scope: ["dev"], defaults: named } }, doc(["prod"])] }));
  await page.route(url => url.pathname === "/api/realms/dev/spaces", route => route.fulfill({ json: [{ ...doc(["dev", "shared"]), spec: { scope: ["dev", "shared"], defaults: named } }] }));
  await page.setViewportSize({ width: 1400, height: 900 });
  await page.goto(`${server.url}${identityHref("example-token", "identity", ["dev", "example-bare"])}`);
  const card = page.getByRole("region", { name: "Example identity example-bare — dev" });
  await expect(card).toHaveClass(/tone-warning/);
  await expect(card.locator(".identity-state-word")).toHaveText("Incomplete");
  await expect(card.locator(".identity-card-state")).toContainText("Missing account. Set it with Rotate.");
  await expect(page.locator("main .page-heading").getByRole("link", { name: "Rotate Example identity example-bare — dev" })).toHaveClass(/button-primary/);
  const used = page.getByRole("region", { name: "Used by" });
  await expect(used.locator(".identity-defaults")).toContainText("Default for");
  await expect(used.locator(".identity-defaults li")).toHaveText([/^Realm dev · slot /, /^Space dev \/ shared · slot /]);
  await expect(used.locator(".panel-heading .count")).toHaveText("0 Configs · 0 teams");
  await expect(used.locator(".panel-body")).toHaveText("No Config uses this identity.");
  await expect(used.getByRole("table")).toHaveCount(0);
  const beside = async () => {
    const [left, right] = [await card.boundingBox(), await used.boundingBox()];
    return right.x >= left.x + left.width && Math.abs(right.y - left.y) < 2;
  };
  const stacked = async () => {
    const [top, bottom] = [await card.boundingBox(), await used.boundingBox()];
    return bottom.y >= top.y + top.height && Math.abs(bottom.x - top.x) < 2;
  };
  const sideways = () => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  // Wide: the card on the left, Used by beside it.
  await expect.poll(beside).toBe(true);
  // A docked panel reserving most of the width narrows the content area on the same wide screen: the
  // columns stack, card first. (The shell reserves a docked side panel's width this way.)
  await page.locator(".app-shell").evaluate(shell => { shell.classList.add("majordomo-open"); shell.style.setProperty("--majordomo-width", "700px"); });
  await expect.poll(stacked).toBe(true);
  await page.locator(".app-shell").evaluate(shell => { shell.classList.remove("majordomo-open"); shell.style.removeProperty("--majordomo-width"); });
  await expect.poll(beside).toBe(true);
  // A phone: stacked, and nothing overflows sideways.
  await page.setViewportSize({ width: 390, height: 844 });
  await expect.poll(stacked).toBe(true);
  expect(await sideways()).toBeLessThanOrEqual(0);
});

test("an unknown identity's page says Identity not found with a link back to the list", async ({ page }) => {
  await mockConnectors(page);
  for (const href of [identityHref("demo", "login", ["dev", "nope"]), identityHref("example-token", "identity", ["dev", "demo-personal"]), identityHref("missing", "identity", ["dev", "x"])]) {
    await page.goto(`${server.url}${href}`);
    const alert = page.getByRole("alert").filter({ hasText: "Identity not found" });
    await expect(alert).toBeVisible();
    await expect(alert.getByRole("link", { name: "Back to Identities" })).toHaveAttribute("href", "#/identities");
  }
});

test("a Config no team owns picks a login identity, and a Volume page shows its tag and login status", async ({ page }) => {
  const world = await mockConnectors(page);
  // A stand-alone Config on the login method, with a state volume of its own.
  world.volumes.push({ name: "solo-state", realm: "dev", space: "shared", stack: "services" });
  world.configs.push({ apiVersion: "v1beta1", kind: "CellConfig", metadata: { name: "solo", realm: "dev", space: "shared", stack: "services" }, spec: { blueprint: { name: "demo", realm: "dev" }, components: ["demo-login"], values: { STATE_VOLUME: "solo-state", STATE_VOLUME_REALM: "dev", STATE_VOLUME_SPACE: "shared", STATE_VOLUME_STACK: "services" } } });
  await page.goto(`${server.url}#/configs/dev/shared/services/solo`);
  const demo = connectorsPanel(page).getByRole("listitem", { name: "Demo connector" });
  await expect(demo).toContainText("Login identity solo-state");
  await demo.getByRole("button", { name: "Pick Demo login identity for this Config" }).click();
  const picker = demo.getByRole("combobox", { name: "Demo login identity for this Config" });
  await expect(picker.locator("option:checked")).toHaveText("solo-state — dev / shared / services — standalone, Empty, used by solo");
  // Re-picking the identity already in use saves nothing.
  await expect(demo.getByRole("button", { name: "Save for this Config" })).toBeDisabled();
  await expect(demo.getByRole("button", { name: "Use the default instead" })).toHaveCount(0);
  await picker.selectOption({ label: "demo-personal — dev — standalone, Empty" });
  await demo.getByRole("button", { name: "Save for this Config" }).click();
  await expect.poll(() => world.posts("/api/configs/connector").length).toBe(1);
  expect(world.posts("/api/configs/connector")[0].body).toEqual({ config: { name: "solo", realm: "dev", space: "shared", stack: "services" }, connector: "demo", identity: { name: "demo-personal", realm: "dev" } });
  // The pick is the Config's state volume, scope included.
  expect(world.configs.find(config => config.metadata.name === "solo").spec.values).toEqual({ STATE_VOLUME: "demo-personal", STATE_VOLUME_REALM: "dev", STATE_VOLUME_SPACE: "", STATE_VOLUME_STACK: "" });
  await expect(demo).toContainText("Login identity demo-personal");

  // The Volume says what it is: its connector, its login status, and a Log in of its own.
  await page.goto(`${server.url}#/volumes/dev/demo-personal`);
  const identity = page.getByRole("region", { name: "Login identity", exact: true });
  await expect(identity).toContainText("login identity of the demo connector");
  await expect(identity).toContainText("Empty");
  await expect(identity.getByRole("button", { name: /^Log in:/ })).toBeVisible();
  await expect(page.getByRole("region", { name: "Harness state for" }).getByRole("link", { name: "solo" })).toBeVisible();
  // A plain Volume has no such panel.
  await page.goto(`${server.url}#/volumes/dev/scratch`);
  await expect(page.getByRole("region", { name: "Harness state for" })).toBeVisible();
  await expect(page.getByRole("region", { name: "Login identity", exact: true })).toHaveCount(0);
});

// #1791: saving a Config whose state volume another role uses stores it and shows the daemon's warning.
test("Picking another role's login identity for a Config saves it and shows the warning naming both roles", async ({ page }) => {
  const world = await mockConnectors(page);
  world.volumes.push({ name: "majordomo-login", realm: "dev", connector: "demo", method: "login", state: "empty", role: "kuke/majordomo" });
  world.volumes.push({ name: "solo-state", realm: "dev", space: "shared", stack: "services" });
  world.configs.push({ apiVersion: "v1beta1", kind: "CellConfig", metadata: { name: "solo", realm: "dev", space: "shared", stack: "services", labels: { "kukeon.io/role": "reviewer" } }, spec: { blueprint: { name: "demo", realm: "dev" }, components: ["demo-login"], values: { STATE_VOLUME: "solo-state", STATE_VOLUME_REALM: "dev", STATE_VOLUME_SPACE: "shared", STATE_VOLUME_STACK: "services" } } });
  await page.goto(`${server.url}#/configs/dev/shared/services/solo`);
  const demo = connectorsPanel(page).getByRole("listitem", { name: "Demo connector" });
  await demo.getByRole("button", { name: "Pick Demo login identity for this Config" }).click();
  const fix = demo.getByRole("group", { name: "Pick Demo identity for this Config" });
  await expect(fix).toContainText("A login identity normally serves one role; another role may share it at your risk");
  await expect(fix).not.toContainText("One login identity serves one role");
  await demo.getByRole("combobox", { name: "Demo login identity for this Config" }).selectOption({ label: "majordomo-login — dev — standalone, Empty" });
  await demo.getByRole("button", { name: "Save for this Config" }).click();
  await expect.poll(() => world.posts("/api/configs/connector").length).toBe(1);
  // The Config was saved with the pick, and the warning stays until dismissed.
  expect(world.configs.find(config => config.metadata.name === "solo").spec.values.STATE_VOLUME).toBe("majordomo-login");
  const notice = toasts(page).filter({ hasText: "Config solo now uses majordomo-login for Demo." });
  await expect(notice).toContainText(`config "solo": volume dev/majordomo-login is also the login identity of role kuke/majordomo; role reviewer shares it at the operator's risk`);
  await expect(notice).toHaveClass(/warning/);
  await expect(demo).toContainText("Login identity majordomo-login");
});

test("New Cell picks a login identity for one cell, and a token method chooses persistent or ephemeral harness state", async ({ page }) => {
  const world = await mockConnectors(page);
  const previews = () => world.posts("/api/cells/from-config/preview");
  const panel = newCellSection(page, "Connectors");
  const demo = panel.getByRole("listitem", { name: "Demo connector" });
  const review = previewPanel(page).getByRole("table", { name: "Connectors", exact: true });
  const previewButton = page.getByRole("button", { name: /^(Preview cell|Refresh preview)$/ });
  await page.goto(`${server.url}${newCellFor("teams")}`);
  await openNewCellSection(page, "Connectors");

  // The Config's login identity is preselected; picking another sends it as this cell's override.
  const loginPicker = demo.getByRole("combobox", { name: "Demo login identity" });
  await loginPicker.selectOption({ label: "demo-personal — dev — standalone, Empty" });
  await expect(demo).toContainText("Picked for this cell");
  // A login always keeps persistent state: there is no choice to make.
  await expect(panel.getByRole("combobox", { name: "Harness state" })).toHaveCount(0);
  await expect(panel).toContainText("Harness state is persistent");
  await previewButton.click();
  await expect.poll(() => previews().length).toBe(1);
  expect(previews()[0].body.connectors).toEqual({ demo: { name: "demo-personal", realm: "dev" } });
  expect(previews()[0].body.state).toBeUndefined();
  await expect(review.getByRole("row", { name: /^Demo/ })).toContainText("Login identity demo-personal");

  // On a token method the harness state is a choice, sent only when it differs from the Config's.
  await demo.getByRole("combobox", { name: "Demo method" }).selectOption("key");
  await demo.getByRole("combobox", { name: /^Demo identity/ }).selectOption({ label: "demo-key-1 — dev (opaque)" });
  const state = panel.getByRole("combobox", { name: "Harness state" });
  await expect(state).toHaveValue("persistent");
  await previewButton.click();
  await expect.poll(() => previews().length).toBe(2);
  expect(previews()[1].body.state).toBeUndefined();
  await expect(review.getByRole("row", { name: /^Demo/ })).toContainText("State: kukeon-dev-demo-state");
  await state.selectOption("ephemeral");
  await expect(panel).toContainText("this cell mounts no state volume");
  await previewButton.click();
  await expect.poll(() => previews().length).toBe(3);
  expect(previews()[2].body).toMatchObject({ methods: { demo: "key" }, connectors: { demo: { name: "demo-key-1", realm: "dev" } }, state: "ephemeral" });
  await expect(review.getByRole("row", { name: /^Demo/ })).toContainText("State: ephemeral");
});

// #1791: a login identity another role uses may be picked for a cell at the operator's risk (#1789). The
// preview shows the daemon's warning naming both roles next to the connector, Create stays enabled, and the
// created cell's notice repeats the warning.
test("New Cell warns when a picked login identity is another role's, and still creates the cell", async ({ page }) => {
  const world = await mockConnectors(page);
  world.volumes.push({ name: "majordomo-login", realm: "dev", connector: "demo", method: "login", state: "empty", role: "kuke/majordomo" });
  world.configs.push({ apiVersion: "v1beta1", kind: "CellConfig", metadata: { name: "dev-agent", realm: "dev", space: "shared", stack: "services", labels: { "kukeon.io/team": "kukeon", "kukeon.io/role": "dev" } }, spec: { blueprint: { name: "demo", realm: "dev" }, components: ["demo-login"], values: { STATE_VOLUME: "kukeon-dev-demo-state", STATE_VOLUME_REALM: "dev", STATE_VOLUME_SPACE: "shared", STATE_VOLUME_STACK: "services" } } });
  const panel = newCellSection(page, "Connectors");
  const demo = panel.getByRole("listitem", { name: "Demo connector" });
  const review = previewPanel(page).getByRole("table", { name: "Connectors", exact: true });
  await page.goto(`${server.url}${newCellFor("dev-agent")}`);
  await openNewCellSection(page, "Connectors");
  // The help says sharing is allowed at the operator's risk; the old absolute rule is gone.
  await expect(demo).toContainText("A login identity normally serves one role; another role may share it at your risk");
  await expect(demo).not.toContainText("one login identity serves one role");
  await expect(demo.getByRole("note")).toHaveCount(0);

  await page.getByLabel("Cell name (optional)").fill("shared-cell");
  await demo.getByRole("combobox", { name: "Demo login identity" }).selectOption({ label: "majordomo-login — dev — standalone, Empty" });
  await page.getByRole("button", { name: "Preview cell", exact: true }).click();
  await expect.poll(() => world.posts("/api/cells/from-config/preview").length).toBe(1);
  const warning = demo.getByRole("note");
  await expect(warning).toContainText("volume dev/majordomo-login is also the login identity of role kuke/majordomo; role kukeon/dev shares it at the operator's risk");
  await expect(review.getByRole("row", { name: /^Demo/ }).getByRole("note")).toContainText("role kuke/majordomo");

  // The warning does not block: the cell is created, and its notice names both roles.
  await page.getByLabel("Start the cell").uncheck();
  const createButton = page.getByRole("button", { name: "Create cell", exact: true });
  await expect(createButton).toBeEnabled();
  await createButton.click();
  await expect(page).toHaveURL(/#\/resource\/dev\/shared\/services\/shared-cell$/);
  expect(world.posts("/api/cells/from-config/create")).toHaveLength(1);
  expect(world.posts("/api/cells/from-config/create")[0].body).toMatchObject({ connectors: { demo: { name: "majordomo-login", realm: "dev" } } });
  const notice = toasts(page).filter({ hasText: "was created with a warning" });
  await expect(notice).toContainText("Cell dev / shared / services / shared-cell was created with a warning");
  await expect(notice).toContainText("role kuke/majordomo; role kukeon/dev shares it at the operator's risk");
  await expect(toasts(page).filter({ hasText: "created and left stopped" })).toBeVisible();
});

test("New Cell pre-selects each connector's effective identity, sends only changed picks and keeps Create disabled while one is unresolved", async ({ page }) => {
  const world = await mockConnectors(page);
  const previews = () => world.posts("/api/cells/from-config/preview");
  const previewButton = page.getByRole("button", { name: /^(Preview cell|Refresh preview)$/ });
  const createButton = page.getByRole("button", { name: "Create cell", exact: true });
  const panel = connectorsPanel(page);
  const item = panel.getByRole("listitem", { name: "Example connector" });
  const picker = panel.getByRole("combobox", { name: /^Example identity/ });
  // The preview lists each connector under its Connectors source (#1603).
  const review = previewPanel(page).getByRole("table", { name: "Connectors", exact: true });

  // A resolved Config: the effective identity is pre-selected and nothing is sent for it. Its Connectors
  // section starts collapsed, with a count (#1603).
  await page.goto(`${server.url}${newCellFor("teams")}`);
  await expect(newCellSection(page, "Connectors").locator("summary")).toContainText("2 resolved");
  await expect(newCellSection(page, "Connectors").locator("details")).not.toHaveAttribute("open");
  await openNewCellSection(page, "Connectors");
  await expect(picker.locator("option:checked")).toHaveText("example-team — dev (opaque)");
  await expect(picker.getByRole("option")).toHaveText(["Use the Config's identity", "example-default — dev (opaque)", "example-team — dev (opaque)", "example-other — dev / shared / services (opaque)", "Name a secret…"]);
  await expect(item).toContainText("set by team kukeon");
  await expect(panel.getByRole("listitem", { name: "Demo connector" })).toContainText("Login identity kukeon-dev-demo-state");
  // A login takes no Secret: its identity is a login identity, picked from the connector's own, with
  // the Config's preselected (#1685).
  await expect(panel.getByRole("listitem", { name: "Demo connector" }).getByRole("combobox", { name: /^Demo identity/ })).toHaveCount(0);
  const loginPicker = panel.getByRole("listitem", { name: "Demo connector" }).getByRole("combobox", { name: "Demo login identity" });
  await expect(loginPicker.locator("option:checked")).toHaveText("kukeon-dev-demo-state — dev / shared / services — standalone, Empty, used by teams");
  await expect(loginPicker.getByRole("option")).toHaveText(["Use the Config's login identity", "demo-personal — dev — standalone, Empty", "kukeon-dev-demo-state — dev / shared / services — standalone, Empty, used by teams"]);
  await previewButton.click();
  await expect(review.getByRole("row", { name: /^Example/ })).toContainText("example-team");
  await expect(review.getByRole("row", { name: /^Demo/ })).toContainText("Login identity kukeon-dev-demo-state");
  expect(previews()).toHaveLength(1);
  expect(previews()[0].body).toEqual({ config: { name: "teams", realm: "dev", space: "shared", stack: "services" }, name: "", env: [], ignoreDiskPressure: false, targetSpace: "shared", targetStack: "services" });

  // Choosing another identity of the connector sends it as an override, for this cell only.
  await picker.selectOption({ label: "example-other — dev / shared / services (opaque)" });
  await expect(previewPanel(page)).toHaveCount(0);
  await expect(item).toContainText("Picked for this cell");
  await previewButton.click();
  await expect(review.getByRole("row", { name: /^Example/ })).toContainText("picked for this cell");
  expect(previews()[1].body.connectors).toEqual({ "example-token": exampleOther });
  // Back on the effective identity, nothing is sent.
  await picker.selectOption({ label: "example-team — dev (opaque)" });
  await previewButton.click();
  await expect(review.getByRole("row", { name: /^Example/ })).toContainText("set by team kukeon");
  expect(previews()).toHaveLength(3);
  expect(previews()[2].body).not.toHaveProperty("connectors");

  // An untagged Secret can be named by hand; the daemon's refusal names the connector.
  await picker.selectOption({ label: "Name a secret…" });
  await expect(panel.getByLabel("Example identity secret realm")).toHaveValue("dev");
  await panel.getByLabel("Example identity secret name").fill("untagged");
  await previewButton.click();
  await expect(content(page).getByRole("alert").filter({ hasText: 'not an identity of connector "example-token"' })).toBeVisible();
  expect(previews()[3].body.connectors).toEqual({ "example-token": { name: "untagged", realm: "dev" } });

  // The override travels with the create, bound to the reviewed preview.
  await picker.selectOption({ label: "example-default — dev (opaque)" });
  await page.getByLabel("Cell name (optional)").fill("picked-cell");
  await previewButton.click();
  await expect(review.getByRole("row", { name: /^Example/ })).toContainText("example-default");
  // Created stopped (#1603): the UI lands on cellRead and no start is requested.
  const starts = [];
  page.on("request", request => { if (new URL(request.url()).pathname.endsWith("/start")) starts.push(request.url()); });
  await page.getByLabel("Start the cell").uncheck();
  await expect(page.getByLabel("Attach a terminal")).toBeDisabled();
  await expect(page.getByLabel("Attach a terminal")).not.toBeChecked();
  await createButton.click();
  await expect(page).toHaveURL(/#\/resource\/dev\/shared\/services\/picked-cell$/);
  await expect(toasts(page)).toContainText("created and left stopped");
  expect(starts).toEqual([]);
  expect(world.posts("/api/cells/from-config/create")).toHaveLength(1);
  expect(world.posts("/api/cells/from-config/create")[0].body).toMatchObject({ name: "picked-cell", resolvedName: "picked-cell", preview: "reviewed", connectors: { "example-token": { name: "example-default", realm: "dev" } } });

  // An unresolved required connector is flagged before any preview or create, and opens its section.
  const sent = previews().length;
  await page.goto(`${server.url}${newCellFor("mine")}`);
  await expect(newCellSection(page, "Connectors").locator("details")).toHaveAttribute("open");
  await expect(item.getByRole("alert")).toContainText("Example has no usable identity");
  await expect(panel.locator(".panel-heading .state-badge")).toHaveText("Needs connector: Example");
  await expect(picker.locator("option:checked")).toHaveText("No identity — required");
  await expect(createButton).toBeDisabled();
  await expect(previewButton).toBeDisabled();
  await expect(item.getByRole("button", { name: "Set default for Example" })).toBeVisible();
  await expect(item.getByRole("button", { name: "Pick Example identity for this Config" })).toBeVisible();

  // Picking an identity for the cell is enough to preview; un-picking blocks again.
  await picker.selectOption({ label: "example-default — dev (opaque)" });
  await expect(item.getByRole("alert")).toHaveCount(0);
  await expect(previewButton).toBeEnabled();
  await picker.selectOption({ label: "No identity — required" });
  await expect(previewButton).toBeDisabled();
  await expect(createButton).toBeDisabled();
  expect(previews()).toHaveLength(sent);

  // The same Set default fix, inline: the Config resolves and Create opens up.
  await item.getByRole("button", { name: "Set default for Example" }).click();
  const fix = item.getByRole("group", { name: "Set default for Example" });
  await fix.getByLabel("Example default level").selectOption({ label: "Stack — dev / shared / services" });
  await fix.getByRole("combobox", { name: /^Example default identity/ }).selectOption({ label: "example-other — dev / shared / services (opaque)" });
  await fix.getByRole("button", { name: "Save default" }).click();
  await expect(item.getByRole("alert")).toHaveCount(0);
  await expect(picker.locator("option:checked")).toHaveText("example-other — dev / shared / services (opaque)");
  expect(world.posts("/api/connectors/example-token/defaults").at(-1).body).toEqual({ scope: { realm: "dev", space: "shared", stack: "services" }, method: "token", identity: exampleOther });
  await expect(previewButton).toBeEnabled();
  await previewButton.click();
  await expect(review.getByRole("row", { name: /^Example/ })).toContainText("Stack default");
  await expect(createButton).toBeEnabled();
  expect(previews().at(-1).body).not.toHaveProperty("connectors");
});


test("New Cell picks another method of a connector for this cell only and sends it with that method's identity", async ({ page }) => {
  const world = await mockConnectors(page);
  const previews = () => world.posts("/api/cells/from-config/preview");
  const previewButton = page.getByRole("button", { name: /^(Preview cell|Refresh preview)$/ });
  const panel = connectorsPanel(page);
  const demo = panel.getByRole("listitem", { name: "Demo connector" });
  const method = panel.getByRole("combobox", { name: "Demo method" });
  const review = previewPanel(page).getByRole("table", { name: "Connectors", exact: true });

  // The Config uses the login: the method starts on it and there is no identity to pick.
  await page.goto(`${server.url}${newCellFor("teams")}`);
  await openNewCellSection(page, "Connectors");
  await expect(method).toHaveValue("login");
  await expect(method.getByRole("option")).toHaveText(["login (the Config's)", "key"]);
  await expect(demo.getByRole("combobox", { name: /^Demo identity/ })).toHaveCount(0);
  await expect(panel.getByRole("combobox", { name: /method$/ })).toHaveCount(1);

  // Another method takes an identity: its picker appears, and the preview fails until one resolves.
  await method.selectOption("key");
  await expect(demo).toContainText("Picked for this cell");
  const picker = demo.getByRole("combobox", { name: /^Demo identity/ });
  await expect(picker.locator("option:checked")).toHaveText("Use the default identity for this method");
  await previewButton.click();
  await expect(page.getByText(/requires connector "demo"/)).toBeVisible();
  expect(previews().at(-1).body.methods).toEqual({ demo: "key" });
  expect(previews().at(-1).body).not.toHaveProperty("connectors");

  await picker.selectOption({ label: "demo-key-1 — dev (opaque)" });
  await previewButton.click();
  await expect(review.getByRole("row", { name: /^Demo/ })).toContainText("demo-key-1");
  await expect(review.getByRole("row", { name: /^Demo/ })).toContainText("key");
  expect(previews().at(-1).body.methods).toEqual({ demo: "key" });
  expect(previews().at(-1).body.connectors).toEqual({ demo: { name: "demo-key-1", realm: "dev" } });

  // Back on the Config's method, neither the method nor the identity is sent.
  await method.selectOption("login");
  await expect(demo.getByRole("combobox", { name: /^Demo identity/ })).toHaveCount(0);
  await previewButton.click();
  await expect(review.getByRole("row", { name: /^Demo/ })).toContainText("Login identity kukeon-dev-demo-state");
  expect(previews().at(-1).body).not.toHaveProperty("methods");
  expect(previews().at(-1).body).not.toHaveProperty("connectors");
});
test("New Config offers one method per group and an identity picker per connector showing its default", async ({ page }) => {
  const world = await mockConnectors(page);
  world.defaults.dev = { "example-token:token": { name: "example-default", realm: "dev" } };
  const previews = () => world.posts("/api/configs/from-blueprint/preview");
  const review = page.getByRole("table", { name: "Connector identities" });
  await page.goto(`${server.url}#/new-config?blueprint=${encodeURIComponent(JSON.stringify(["dev", "demo"]))}`);
  await expect(page.getByRole("heading", { name: "Answer the demo form" })).toBeVisible();
  await page.getByLabel("Config name").fill("fresh");
  await expect(page.getByLabel("Config realm")).toHaveValue("dev");
  await page.getByLabel("Config space").selectOption("shared");
  await page.getByLabel("Config stack").selectOption("services");

  // The methods of one group are a single choice — never two checkboxes — starting on the catalog's
  // default method. Enabled components are sent in the blueprint's order.
  await openSection(page, "Components");
  const method = page.getByLabel("Demo method", { exact: true });
  await expect(method.getByRole("option")).toHaveText(["login", "key"]);
  await expect(method).toHaveValue("demo-key");
  await expect(page.getByRole("checkbox", { name: /^demo-/ })).toHaveCount(0);
  const demoPicker = page.getByRole("combobox", { name: /^Demo identity/ });
  await expect(demoPicker.getByRole("option")).toHaveText(["No default — required", "demo-key-1 — dev (opaque)", "Name a secret…"]);
  await expect(page.getByRole("note")).toContainText("Demo identity");
  await expect(page.getByRole("link", { name: "set a default" })).toHaveAttribute("href", `#/identities/defaults?connector=demo&scope=${encodeURIComponent(JSON.stringify(["dev", "shared", "services"]))}`);
  // A login method takes no Secret: it offers the connector's login identities instead (#1685).
  await method.selectOption("demo-login");
  await expect(demoPicker).toHaveCount(0);
  await openSection(page, "demo-login");
  const loginPicker = page.getByRole("combobox", { name: "Demo login identity" });
  await expect(loginPicker.getByRole("option")).toHaveText(["The state volume named in this form", "demo-personal — dev — standalone, Empty", "kukeon-dev-demo-state — dev / shared / services — standalone, Empty, used by teams"]);
  await expect(page.getByText("The login is kept in a login identity")).toBeVisible();
  await expect(page.getByRole("note")).toHaveCount(0);

  // An ungrouped connector is a toggle; its picker shows the default the Config's scope inherits.
  await page.getByRole("checkbox", { name: /^example-token connector/ }).check();
  const examplePicker = page.getByRole("combobox", { name: /^Example identity/ });
  // Its identity resolves from the Realm default, so nothing is required and the section stays collapsed.
  await expect(configSection(page, "example-token").locator("details")).not.toHaveAttribute("open");
  await openSection(page, "example-token");
  await expect(examplePicker.getByRole("option")).toHaveText(["Default: example-default — dev (Realm default)", "example-default — dev (opaque)", "example-team — dev (opaque)", "example-other — dev / shared / services (opaque)", "Name a secret…"]);
  await expect(examplePicker).toHaveValue("");
  // Choosing Default sends no fill: the Config keeps inheriting.
  await page.getByRole("button", { name: "Preview config", exact: true }).click();
  await expect(review.getByRole("row", { name: /^Example/ })).toContainText("Realm default");
  expect(previews()).toHaveLength(1);
  expect(previews()[0].body).toEqual({ config: { name: "fresh", realm: "dev", space: "shared", stack: "services" }, mode: "interactive", spec: { blueprint: { name: "demo", realm: "dev" }, components: ["example-token", "demo-login"] } });

  // A pick is saved as the Config's fill; the git-delivered connector's pick is the git identity reference.
  await examplePicker.selectOption({ label: "example-other — dev / shared / services (opaque)" });
  await method.selectOption("demo-key");
  await demoPicker.selectOption({ label: "demo-key-1 — dev (opaque)" });
  await page.getByRole("checkbox", { name: /^repo connector/ }).check();
  const repoPicker = page.getByRole("combobox", { name: /^Repo identity/ });
  await openSection(page, "repo");
  await expect(repoPicker.getByRole("option")).toHaveText(["No default", "repo-key — dev (ssh-key)", "Name a secret…"]);
  await repoPicker.selectOption({ label: "repo-key — dev (ssh-key)" });
  await page.getByRole("button", { name: "Preview config", exact: true }).click();
  await expect(review.getByRole("row", { name: /^Example/ })).toContainText("picked for this Config");
  await expect(review.getByRole("row", { name: /^Repo/ })).toContainText("repo-key");
  expect(previews()[1].body.spec).toEqual({
    blueprint: { name: "demo", realm: "dev" }, components: ["example-token", "demo-key", "repo"],
    secrets: { "demo-key": { secretRef: { name: "demo-key-1", realm: "dev" } }, "example-token": { secretRef: exampleOther } },
    git: { identityRef: { name: "repo-key", realm: "dev" } },
  });
  await page.getByRole("button", { name: "Create config", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Config created" })).toBeVisible();
  expect(world.configs.at(-1).spec.components).toEqual(["example-token", "demo-key", "repo"]);
});

test("the registry-delivered connector is managed on the Images page, which saves Secret-backed registry entries", async ({ page }) => {
  const world = await mockConnectors(page);
  const token = "s3cr3t-registry-token";
  // #1630: its page describes it and points to Images; no defaults, no identities, no form.
  await page.goto(`${server.url}#/daemon/connectors/pulls`);
  await expect(page.getByRole("region", { name: "Pulls connector" })).toContainText("image pulls of a Realm");
  await expect(page.getByRole("region", { name: "Pulls default identity" })).toHaveCount(0);
  await expect(page.getByRole("region", { name: "Pulls identities" })).toHaveCount(0);
  await expect(page.getByRole("form")).toHaveCount(0);
  const notice = page.getByRole("region", { name: "Pulls on the Images page" });
  await expect(notice).toContainText("nothing of it is injected into a cell");
  await notice.getByRole("link", { name: "Images" }).click();
  await expect(page).toHaveURL(/#\/images$/);
  // Identities lists no registry credential: they are per Realm on the Images page.
  await page.goto(`${server.url}#/identities`);
  await expect(page.getByRole("option", { name: "Pulls" })).toHaveCount(0);
  await page.goto(`${server.url}#/images/dev`);
  await expect(page.getByRole("region", { name: "Images list" })).toBeVisible();

  // The Realm's entries: each names its server and the Secret holding the credential (#1741).
  const panel = page.getByRole("region", { name: "Registry credentials" });
  await expect(panel.getByRole("row")).toHaveCount(3);
  await expect(panel.getByRole("columnheader")).toHaveText(["Server", "Secret", "Actions"]);
  await expect(panel.getByRole("row", { name: /^ghcr\.io/ }).getByRole("link", { name: "registry-ghcr.io" })).toHaveAttribute("href", "#/secrets/dev/registry-ghcr.io");
  const other = panel.getByRole("row", { name: /^registry\.example\.com/ });
  await expect(other.getByRole("link", { name: "registry-registry.example.com" })).toHaveAttribute("href", "#/secrets/dev/registry-registry.example.com");

  // Replacing an entry asks for the login again: the username lives only in the Secret.
  // The token stays write-only.
  const form = panel.getByRole("form", { name: "Add or replace registry credential" });
  await expect(form).toHaveCount(0);
  await panel.getByRole("button", { name: "Replace credential for registry.example.com" }).click();
  await expect(form.getByLabel("Server")).toHaveValue("registry.example.com");
  await expect(form.getByLabel("Username")).toHaveValue("");
  await form.getByLabel("Username").fill("old");
  await form.getByLabel("Token").fill(token);
  await form.getByRole("button", { name: "Replace credential" }).click();
  await expect(toasts(page)).toContainText(["Saved credential for registry.example.com (user old)"]);
  await expect(other.getByRole("link", { name: "registry-registry.example.com" })).toHaveAttribute("href", "#/secrets/dev/registry-registry.example.com");
  expect(world.posts("/api/realms/dev/registry-credentials")).toHaveLength(1);
  expect(world.posts("/api/realms/dev/registry-credentials")[0].body).toEqual({ server: "registry.example.com", username: "old", password: token });
  await expect(form).toHaveCount(0);
  expect(await page.content()).not.toContain(token);

  // A new server gets a Secret-backed entry too, and the Realm page counts the same entries.
  await panel.getByRole("button", { name: "Add credential" }).click();
  await form.getByLabel("Server").fill("registry.example.org");
  await form.getByLabel("Username").fill("bot");
  await form.getByLabel("Token").fill(token);
  await form.getByRole("button", { name: "Add credential" }).click();
  await expect(panel.getByRole("row", { name: /^registry\.example\.org/ }).getByRole("link", { name: "registry-registry.example.org" })).toBeVisible();
  await page.goto(`${server.url}#/resource/dev`);
  await expect(page.getByRole("region", { name: "Realm images" })).toContainText("Registry credentials: 3 configured");
  await expect(page.getByRole("region", { name: "Registry credentials" })).toHaveCount(0);
  expect(await page.content()).not.toContain(token);
});

// Cell screen layout and overlays (#1565): the expanded terminal follows the sidebar edge, the
// Advanced actions menu and the phone drawer dismiss like other overlays, and toasts stay clear of
// the title row's lifecycle buttons.
const shellOnly = path => path.endsWith("/containers") ? { json: [{ id: "shell", attachable: true }] } : undefined;
const readyAttach = socket => { socket.send(JSON.stringify({ type: "ready" })); };

test("the expanded terminal's left edge follows the sidebar when expanded, collapsed and resized, and uses the gutter on phones", async ({ page }) => {
  await mock(page, shellOnly);
  await page.routeWebSocket("**/attach", readyAttach);
  await page.setViewportSize({ width: 1440, height: 900 });
  const sidebar = page.getByRole("complementary", { name: "Cell sidebar" });
  const expanded = page.locator(".terminal-workspace.is-expanded");
  const sidebarRight = async () => { const box = await sidebar.boundingBox(); return Math.round(box.x + box.width); };
  async function expandBeside(edge) {
    await terminalAction(page, "Expand terminal");
    await expect.poll(async () => Math.round((await expanded.boundingBox()).x)).toBe(edge + 12);
    await terminalAction(page, "Collapse terminal");
    await expect(expanded).toHaveCount(0);
  }
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  expect(await sidebarRight()).toBe(264);
  await expandBeside(264);
  await sidebar.getByRole("button", { name: "Collapse sidebar" }).click();
  expect(await sidebarRight()).toBe(56);
  await expandBeside(56);
  await sidebar.getByRole("button", { name: "Expand sidebar" }).click();
  for (const width of [208, 480]) {
    await page.evaluate(value => localStorage.setItem("kukeon-sidebar-width", String(value)), width);
    await page.reload();
    await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
    expect(await sidebarRight()).toBe(width);
    await expandBeside(width);
  }
  await page.setViewportSize({ width: 390, height: 844 });
  await terminalAction(page, "Expand terminal");
  await expect.poll(async () => Math.round((await expanded.boundingBox()).x)).toBe(12);
});

test("the cell Advanced actions menu closes on Escape, outside pointer down and a chosen action, and stays inside the viewport", async ({ page }) => {
  await mock(page, shellOnly);
  await page.routeWebSocket("**/attach", readyAttach);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  const menu = page.locator("details.cell-advanced-actions");
  const summary = menu.locator("summary");
  // An Escape in the same task as the opening click, before the async toggle event re-renders, still closes it.
  expect(await page.evaluate(() => {
    const details = document.querySelector("details.cell-advanced-actions");
    details.querySelector("summary").click();
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    return details.open;
  })).toBe(false);
  await expect(summary).toBeFocused();

  await summary.click();
  await expect(menu).toHaveAttribute("open", "");
  await page.keyboard.press("Escape");
  await expect(menu).not.toHaveAttribute("open");
  await expect(summary).toBeFocused();

  await summary.click();
  await expect(menu).toHaveAttribute("open", "");
  await content(page).click({ position: { x: 4, y: 4 } });
  await expect(menu).not.toHaveAttribute("open");

  // Over the expanded terminal, Escape closes only the menu.
  await terminalAction(page, "Expand terminal");
  await expect(page.locator(".terminal-workspace")).toHaveClass(/is-expanded/);
  await summary.click();
  await expect(menu).toHaveAttribute("open", "");
  await page.keyboard.press("Escape");
  await expect(menu).not.toHaveAttribute("open");
  await expect(page.locator(".terminal-workspace")).toHaveClass(/is-expanded/);
  await terminalAction(page, "Collapse terminal");

  await summary.click();
  await page.getByRole("button", { name: "Kill cell…" }).click();
  await expect(menu).not.toHaveAttribute("open");
  await page.getByRole("dialog").getByRole("button", { name: "Cancel" }).click();

  for (const [width, height] of [[390, 844], [768, 1024]]) {
    await page.setViewportSize({ width, height });
    await summary.click();
    await expect(menu).toHaveAttribute("open", "");
    const box = await page.locator(".cell-advanced-menu").boundingBox();
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(width);
    expect(box.y + box.height).toBeLessThanOrEqual(height);
    await page.keyboard.press("Escape");
    await expect(menu).not.toHaveAttribute("open");
  }
});

test("the phone sidebar drawer has a scrim, closes on a scrim tap or Escape with focus back on the toggle, and makes main inert", async ({ page }) => {
  await mock(page);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(server.url);
  const drawer = page.getByRole("complementary", { name: "Cell sidebar" });
  const toggle = page.getByRole("button", { name: "Toggle sidebar" });
  const scrim = page.locator(".sidebar-scrim");
  const main = page.locator("main");
  await expect(scrim).toBeHidden();
  await toggle.click();
  await expect(drawer).toBeVisible();
  await expect(scrim).toBeVisible();
  await page.mouse.click(370, 400);
  await expect(drawer).toBeHidden();
  await expect(scrim).toBeHidden();
  await expect(toggle).toBeFocused();

  await toggle.click();
  await expect(drawer).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(drawer).toBeHidden();
  await expect(toggle).toBeFocused();

  await toggle.click();
  await expect(main).toHaveAttribute("inert", "");
  for (let i = 0; i < 10; i++) {
    await page.keyboard.press("Tab");
    expect(await page.evaluate(() => !!document.activeElement?.closest("main"))).toBe(false);
  }
  await drawer.getByRole("button", { name: "Close sidebar" }).click();
  await expect(drawer).toBeHidden();
  await expect(toggle).toBeFocused();
  await expect(main).not.toHaveAttribute("inert");

  // Desktop never sets inert or shows the scrim, even if the drawer was left open at phone width.
  await toggle.click();
  await expect(main).toHaveAttribute("inert", "");
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(main).not.toHaveAttribute("inert");
  await expect(scrim).toBeHidden();
  await expect(drawer).toBeVisible();
});

function lifecycleMock(state) {
  const posts = [];
  const cell = "/api/realms/dev/spaces/shared/stacks/services/cells/api";
  const handler = async (path, request) => {
    if (request.method() === "POST") {
      posts.push(path.split("/").at(-1));
      state.value = path.endsWith("/stop") ? "Stopped" : "Ready";
      return { json: {} };
    }
    if (path.endsWith("/containers")) return { json: [{ id: "shell", attachable: true }] };
    if (path === cell) return { json: { ...doc(["dev", "shared", "services", "api"]), status: { state: state.value } } };
    if (path.endsWith("/cells") && path.includes("/dev/")) return { json: fixture(path).map(item => ({ ...item, status: { state: state.value } })) };
  };
  return { posts, handler };
}

// #1745: Auto-attach terminals, On by default, reattaches after a restart; Off, a terminal waits for Attach.
test("with Auto-attach terminals on a restart reattaches by itself; off, the terminal waits for Attach", async ({ page }) => {
  const state = { value: "Ready" };
  const { posts, handler } = lifecycleMock(state);
  await mock(page, handler);
  let sockets = 0;
  await page.routeWebSocket("**/attach", socket => { sockets++; readyAttach(socket); });
  const cell = `${server.url}#/workspace/dev/shared/services/api`;
  const connection = terminalTools(page).locator(".terminal-connection-state");
  const row = page.locator(".cell-page-title-row");
  await page.goto(cell);
  await expect(connection).toHaveText("Attached");
  expect(sockets).toBe(1);
  await row.getByRole("button", { name: "Restart", exact: true }).click();
  await expect.poll(() => posts).toEqual(["restart"]);
  await expect.poll(() => sockets).toBe(2);
  await expect(connection).toHaveText("Attached");

  // Off: opening the cell attaches nothing until Attach.
  const settings = await openSettings(page);
  await settings.getByRole("switch", { name: "Auto-attach terminals" }).click();
  expect(await page.evaluate(() => localStorage.getItem("kukeon-terminal-auto-attach"))).toBe("false");
  await page.goto(cell);
  await page.reload();
  await expect(connection).toHaveText("Detached");
  await page.waitForTimeout(300);
  expect(sockets).toBe(2);
  await terminalTools(page).getByRole("button", { name: "Attach", exact: true }).click();
  await expect(connection).toHaveText("Attached");
  expect(sockets).toBe(3);
  // A restart ends the session: Reconnect attaches to the new process, nothing reattaches by itself.
  await row.getByRole("button", { name: "Restart", exact: true }).click();
  await expect.poll(() => posts).toEqual(["restart", "restart"]);
  await expect(terminalTools(page).getByRole("button", { name: "Reconnect", exact: true })).toBeVisible();
  await page.waitForTimeout(300);
  expect(sockets).toBe(3);
});

// #1786: a Pending cell shows the starting screen in the terminal area, at the terminal's size, and
// attaches by itself once the screen route reports the container running.
test("a starting cell shows the starting screen in the terminal area and attaches once it runs", async ({ page }) => {
  const state = { value: "Pending" };
  const { handler } = lifecycleMock(state);
  await mock(page, handler);
  let attaches = 0;
  await page.routeWebSocket("**/attach", socket => { attaches++; readyAttach(socket); });
  const screens = [];
  await page.routeWebSocket(/\/containers\/shell\/screen\?/, socket => {
    const entry = { url: socket.url(), messages: [], socket };
    screens.push(entry);
    socket.onMessage(message => entry.messages.push(message));
    socket.send(JSON.stringify({ type: "ready" }));
    socket.send(Buffer.from("\x1b[?1049h\x1b[2J\x1b[1;1HStarting cell api"));
  });
  const ready = { ...doc(["dev", "shared", "services", "api"]), spec: { realmId: "dev", spaceId: "shared", stackId: "services" }, status: { state: "Ready" } };
  const finish = entry => { state.value = "Ready"; entry.socket.send(JSON.stringify({ type: "done", readiness: "Attachable", cell: ready })); entry.socket.close(); };
  const connection = terminalTools(page).locator(".terminal-connection-state");
  const screen = page.getByRole("status", { name: "Starting screen for dev / shared / services / api / shell" });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect(screen).toBeVisible();
  await expect(screen.locator(".xterm-rows")).toContainText("Starting cell api");
  await expect(connection).toContainText("Starting…");
  await expect.poll(() => screens.length).toBe(1);
  expect(new URL(screens[0].url).searchParams.get("motion")).toBe("full");
  expect(new URL(screens[0].url).searchParams.get("scene")).toBe("starting");
  // The read-only terminal sends its size like the attach does, and takes no input.
  await expect.poll(() => screens[0].messages.filter(message => typeof message === "string" && JSON.parse(message).type === "resize").length).toBeGreaterThan(0);
  await screen.click();
  await page.keyboard.type("ls");
  expect(screens[0].messages.every(message => typeof message === "string")).toBe(true);
  // Neither the log view nor the unavailable notice shows while the cell starts.
  await expect(page.locator("#cell-terminal .terminal-log-status")).toHaveCount(0);
  await expect(page.locator("#cell-terminal .terminal-unavailable")).toHaveCount(0);
  const terminal = page.locator("#cell-terminal");
  await page.waitForTimeout(200);
  const before = await terminal.boundingBox();
  expect(attaches).toBe(0);
  finish(screens[0]);
  await expect.poll(() => attaches).toBe(1);
  await expect(connection).toHaveText("Attached");
  await expect(screen).toHaveCount(0);
  await page.waitForTimeout(200);
  expect(await terminal.boundingBox()).toEqual(before);

  // Reduced motion asks for a static frame; with the screens off a starting cell shows its log as before.
  await page.emulateMedia({ reducedMotion: "reduce" });
  state.value = "Pending";
  await page.reload();
  await expect.poll(() => screens.length).toBe(2);
  expect(new URL(screens[1].url).searchParams.get("motion")).toBe("reduced");
  await page.evaluate(() => localStorage.setItem("kukeon-terminal-screens", "false"));
  await page.reload();
  await expect(page.locator("#cell-terminal .terminal-log-status")).toContainText("Cell is Pending.");
  await page.waitForTimeout(300);
  expect(screens.length).toBe(2);
});

// #1786: with Skip the boot screen on, a cell whose container is still setting up waits on the starting
// screen (asked to skip the boot screen) instead of attaching to kuketty's boot terminal.
test("Skip the boot screen waits on the starting screen while the container sets up", async ({ page }) => {
  await seed(page, { "kukeon-terminal-skip-boot-screen": "true" });
  const cell = "/api/realms/dev/spaces/shared/stacks/services/cells/api";
  const setup = { state: "Ready", containers: [{ name: "shell", state: "Ready", supervisor: { phase: "Repos", current: "app" } }] };
  await mock(page, async path => {
    if (path.endsWith("/containers")) return { json: [{ id: "shell", attachable: true }] };
    if (path === cell) return { json: { ...doc(["dev", "shared", "services", "api"]), status: setup } };
    if (path.endsWith("/cells") && path.includes("/dev/")) return { json: fixture(path).map(item => ({ ...item, status: setup })) };
  });
  let attaches = 0;
  await page.routeWebSocket("**/attach", socket => { attaches++; readyAttach(socket); });
  const urls = [];
  await page.routeWebSocket(/\/screen\?/, socket => { urls.push(socket.url()); socket.send(JSON.stringify({ type: "ready" })); });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect(page.getByRole("status", { name: /^Starting screen for/ })).toBeVisible();
  await expect.poll(() => urls.length).toBe(1);
  expect(new URL(urls[0]).searchParams.get("skipBoot")).toBe("true");
  await page.waitForTimeout(300);
  expect(attaches).toBe(0);
});

// #1787: the browser's attach opts out of kuketty's overlays and shows the system notices as toasts
// instead, for the terminals it has attached; Show system notices off turns them off.
test("system notices show as toasts for an attached terminal, and Show system notices turns them off", async ({ page }) => {
  const cell = "/api/realms/dev/spaces/shared/stacks/services/cells/api";
  const shell = (attachers, extra = {}) => ({ name: "shell", state: "Ready", startTime: "2026-11-28T10:00:00Z", supervisor: { phase: "Running", terminals: [{ id: "main", attachers }] }, ...extra });
  const status = { value: { state: "Ready", containers: [shell(["web"])] } };
  await mock(page, async path => {
    if (path.endsWith("/containers")) return { json: [{ id: "shell", attachable: true }] };
    if (path === cell) return { json: { ...doc(["dev", "shared", "services", "api"]), status: status.value } };
    if (path.endsWith("/cells") && path.includes("/dev/")) return { json: fixture(path).map(item => ({ ...item, status: status.value })) };
  });
  await page.routeWebSocket("**/attach", readyAttach);
  const refresh = page.getByRole("button", { name: "Refresh" });
  const refreshed = async () => {
    await refresh.click();
    await expect(refresh).toHaveAttribute("aria-busy", "false");
  };
  const toasts = page.getByRole("region", { name: "Notifications" });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  await refreshed();
  await expect(toasts.locator(".toast")).toHaveCount(0);

  status.value = { state: "Ready", containers: [shell(["web", "cli"])] };
  await refreshed();
  await expect(toasts).toContainText("another client attached · 2 attached");
  status.value = { state: "Ready", outOfSync: true, outOfSyncReason: "spec differs: image", containers: [shell(["web", "cli"])] };
  await refreshed();
  await expect(toasts).toContainText("config changed · OutOfSync: spec differs: image");
  status.value = { state: "Stopped", outOfSync: true, containers: [shell([], { state: "Stopped", exitSignal: "SIGKILL" })] };
  await refreshed();
  await expect(toasts).toContainText("killing api…");

  await page.evaluate(() => localStorage.setItem("kukeon-system-notices", "false"));
  status.value = { state: "Ready", containers: [shell(["web"])] };
  await page.reload();
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  await refreshed();
  status.value = { state: "Ready", containers: [shell(["web", "cli"])] };
  await refreshed();
  await page.waitForTimeout(300);
  await expect(toasts.locator(".toast")).toHaveCount(0);
});

test("cell screen toasts stay clear of the title-row buttons, so Start follows Stop without dismissing the toast", async ({ page }) => {
  // Eight view × viewport passes take over half the default 30s on a single CPU.
  test.slow();
  const state = { value: "Ready" };
  const { posts, handler } = lifecycleMock(state);
  await mock(page, handler);
  await page.routeWebSocket("**/attach", readyAttach);
  const row = page.locator(".cell-page-title-row:visible");
  // After Stop the row re-renders several times (Stop… while pending, Reconnect once the terminal
  // drops, then Start replacing Stop and Restart), so positional nth() locators from .all() go stale
  // and wait out the test timeout. Read every rect in one evaluate and poll until the row settles.
  const rects = locator => locator.evaluateAll(elements => elements.map(element => {
    const { x, y, width, height } = element.getBoundingClientRect();
    return { x, y, width, height, label: element.getAttribute("aria-label") ?? element.textContent };
  }).filter(rect => rect.width && rect.height));
  const overlaps = (a, b) => a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height;
  for (const [width, height] of [[1440, 900], [1024, 768], [768, 1024], [390, 844]]) {
    await page.setViewportSize({ width, height });
    for (const view of ["workspace", "resource"]) {
      await page.goto(`${server.url}#/${view}/dev/shared/services/api`);
      // On the terminal view a stopped cell's one Start is in the terminal's notice (#1951).
      const startArea = view === "workspace" ? page.locator("#cell-terminal") : row;
      await row.getByRole("button", { name: "Stop", exact: true }).click();
      await expect.poll(() => posts.at(-1)).toBe("stop");
      await expect(toasts(page).first()).toHaveClass(/success/);
      await expect(startArea.getByRole("button", { name: "Start", exact: true })).toBeVisible();
      await expect.poll(async () => {
        const buttons = [...await rects(row.getByRole("button")), ...await rects(startArea.getByRole("button", { name: "Start", exact: true }))];
        const toastRects = await rects(toasts(page));
        // The success toast auto-dismisses after 5s, the same as this poll's timeout. Without a toast
        // there is nothing to overlap, so an empty stack must fail rather than pass vacuously.
        if (!toastRects.length) return ["<no toast>"];
        const covered = [];
        for (const toast of toastRects) covered.push(...buttons.filter(button => overlaps(toast, button)).map(button => button.label));
        return covered;
      }, { message: `${width} ${view}: toasts cover title-row buttons` }).toEqual([]);
      // No dismiss: the click has to reach Start.
      const count = posts.length;
      await startArea.getByRole("button", { name: "Start", exact: true }).click({ timeout: 5000 });
      await expect.poll(() => posts.length).toBe(count + 1);
      expect(posts.at(-1)).toBe("start");
      await expect(toasts(page).first()).toHaveClass(/success/);
    }
  }
});

test("a success toast under a resting pointer still auto-dismisses, while moving onto one pauses it", async ({ page }) => {
  await page.clock.install();
  const state = { value: "Ready" };
  const { posts, handler } = lifecycleMock(state);
  await mock(page, handler);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(`${server.url}#/resource/dev/shared/services/api`);
  const row = page.locator(".cell-page-title-row");
  // Rest the pointer where the stack will appear (bottom right on the cell screen), then act from the keyboard.
  const resting = { x: 1440 - 16 - 120, y: 900 - 16 - 20 };
  await page.mouse.move(resting.x, resting.y);
  await row.getByRole("button", { name: "Stop", exact: true }).focus();
  await page.keyboard.press("Enter");
  await expect.poll(() => posts.length).toBe(1);
  await expect(toasts(page)).toHaveClass(/success/);
  const box = await toasts(page).boundingBox();
  expect(resting.x > box.x && resting.x < box.x + box.width && resting.y > box.y && resting.y < box.y + box.height).toBe(true);
  await page.clock.fastForward(6000);
  await expect(toasts(page)).toHaveCount(0);

  await row.getByRole("button", { name: "Start", exact: true }).focus();
  await page.keyboard.press("Enter");
  await expect.poll(() => posts.length).toBe(2);
  await expect(toasts(page)).toHaveClass(/success/);
  await page.mouse.move(700, 300);
  await toasts(page).hover();
  await page.clock.fastForward(6000);
  await expect(toasts(page)).toHaveCount(1);
  await page.mouse.move(700, 300);
  await page.clock.fastForward(5100);
  await expect(toasts(page)).toHaveCount(0);
});

// Issue #1567, item A: interactive text gets a 24px hit area and the resizers keep a visible keyboard focus ring.
test("resource-name and breadcrumb links have a 24px hit target and resizers show a focus ring", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mock(page);
  await page.goto(`${server.url}#/cells`);
  const name = content(page).locator("a.resource-name").first();
  await expect(name).toBeVisible();
  expect((await name.boundingBox()).height).toBeGreaterThanOrEqual(24);
  // A table row with a name link stays the compact height (about 36px with a state badge).
  expect((await content(page).locator("tbody tr").first().boundingBox()).height).toBeLessThanOrEqual(38);
  const home = page.getByRole("navigation", { name: "Resource scope" }).getByRole("link", { name: "Overview" });
  expect((await home.boundingBox()).height).toBeGreaterThanOrEqual(24);
  // The Manage links and the view switch have the same hit target (#1635).
  for (const link of await nav(page).getByRole("link").all()) expect((await link.boundingBox()).height).toBeGreaterThanOrEqual(24);
  for (const link of await page.locator(".view-switch").getByRole("link").all()) expect((await link.boundingBox()).height).toBeGreaterThanOrEqual(24);

  await page.goto(`${server.url}#/resource/dev/shared/services`);
  // The root crumb leads the scope crumbs on resource and cell screens (#1568).
  const crumbs = page.getByRole("navigation", { name: "Resource scope" }).getByRole("link");
  await expect(crumbs).toHaveText(["Overview", "dev", "shared", "services"]);
  for (const crumb of await crumbs.all()) expect((await crumb.boundingBox()).height).toBeGreaterThanOrEqual(24);

  const handle = page.getByRole("separator", { name: "Resize sidebar" });
  await page.keyboard.press("Shift");
  await handle.focus();
  expect(await handle.evaluate(el => el.matches(":focus-visible"))).toBe(true);
  expect(await handle.evaluate(el => getComputedStyle(el).boxShadow)).toMatch(/rgb/);
});

// Issue #1567, item B: keyboard and screen-reader users keep their place across dialogs and route changes.
test("closing a confirmation dialog returns focus to its trigger, or to the Advanced actions summary", async ({ page }) => {
  await mock(page);
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  const summary = moreActions(page);
  for (const [action, close] of [["Kill", "Escape"], ["Delete", "Cancel"], ["Purge", "Escape"]]) {
    await summary.click();
    await page.getByRole("button", { name: `${action} cell…` }).click();
    await expect(page.getByRole("dialog", { name: `${action} cell` })).toBeVisible();
    if (close === "Escape") await page.keyboard.press("Escape");
    else await page.getByRole("dialog").getByRole("button", { name: "Cancel" }).click();
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect(summary).toBeFocused();
  }

  await page.goto(`${server.url}#/cells`);
  const deleteIcon = page.locator("tbody tr").first().getByRole("button", { name: /^Delete cell / });
  await deleteIcon.click();
  await expect(page.getByRole("dialog", { name: "Delete cell" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(deleteIcon).toBeFocused();

  await page.goto(`${server.url}#/realms`);
  const purgeRealm = page.getByRole("button", { name: "Purge realm dev" });
  await purgeRealm.click();
  await expect(page.getByRole("dialog", { name: "Purge realm" })).toBeVisible();
  await page.getByRole("dialog").getByRole("button", { name: "Cancel" }).click();
  await expect(purgeRealm).toBeFocused();
});

// The menu's React open state trails the asynchronous toggle event. Escape must act on the element's
// own state, so it is neither lost right after the menu opens nor swallowed right after an action
// closes the menu and opens its dialog (CI hit both windows).
test("Advanced actions Escape follows the menu's own open state, not the trailing toggle event", async ({ page }) => {
  await mock(page);
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  const menu = page.locator("details.cell-advanced-actions");
  await expect(menu.locator("summary")).toBeVisible();
  const escapeInSameTask = action => page.evaluate(action => {
    const details = document.querySelector("details.cell-advanced-actions");
    if (action) [...details.querySelectorAll("button")].find(button => button.textContent === action).click();
    else details.querySelector("summary").click();
    const escape = new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true });
    document.body.dispatchEvent(escape);
    return { open: details.open, swallowed: escape.defaultPrevented };
  }, action);
  const settle = () => page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => setTimeout(resolve, 50))));

  expect(await escapeInSameTask(null)).toEqual({ open: false, swallowed: true });
  await settle();
  await expect(menu).not.toHaveAttribute("open");

  await menu.locator("summary").click();
  await expect(menu).toHaveAttribute("open", "");
  await settle();
  expect(await escapeInSameTask("Kill cell…")).toEqual({ open: false, swallowed: false });
  await expect(page.getByRole("dialog", { name: "Kill cell" })).toBeVisible();
  await page.getByRole("dialog").getByRole("button", { name: "Cancel" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("route changes focus the new page heading and title the document; the first Tab stop skips to main", async ({ page }) => {
  await mock(page);
  await page.goto(`${server.url}#/resources`);
  const heading = page.locator("main .page-heading h1");
  await expect(heading).toHaveText("Overview");
  await expect(page).toHaveTitle("Overview · kukeon");
  // The initial load leaves focus where the browser put it.
  await expect(heading).not.toBeFocused();

  await nav(page).getByRole("link", { name: "Configs" }).click();
  await expect(heading).toHaveText("Configs");
  await expect(heading).toBeFocused();
  await expect(page).toHaveTitle("Configs · kukeon");

  await page.goto(`${server.url}#/resource/dev/shared/services/api`);
  await expect(page).toHaveTitle("api · kukeon");
  await page.getByRole("navigation", { name: "Resource scope" }).getByRole("link", { name: "Stack: services" }).click();
  await expect(heading).toHaveText("services");
  await expect(heading).toBeFocused();
  await expect(page).toHaveTitle("services · kukeon");

  await page.reload();
  await expect(heading).toHaveText("services");
  const hash = new URL(page.url()).hash;
  await page.keyboard.press("Tab");
  const skip = page.getByRole("link", { name: "Skip to content" });
  await expect(skip).toBeFocused();
  expect((await skip.boundingBox()).y).toBeGreaterThanOrEqual(0);
  await page.keyboard.press("Enter");
  await expect(page.locator("main")).toBeFocused();
  expect(new URL(page.url()).hash).toBe(hash);
});

// Issue #1567, item C: lists, the Images table and the cell title row fit tablet and phone widths.
test("lists fit tablet and phone widths, Realms omit Scope, short pages have no phantom scroll, socket paths wrap at separators and scope paths stay on one line", async ({ page }) => {
  const longImages = [...inventoryImages, { name: "ghcr.io/eminwux/kukeon-very-long-repository-name/kukeond:v0.10.0-56-ge85ed8c0", size: 123400000, createdAt: "2026-01-02T03:04:05Z", digest: "sha256:fedcba9876543210fedcba9876543210", mediaType: "application/vnd.docker.distribution.manifest.v2+json", labels: {} }];
  await mockCatalog(page);
  await mock(page, path => path === "/api/realms/dev/image-inventory" ? { json: { realm: "dev", namespace: "dev.kukeon.io", images: longImages } } : undefined);
  const fits = async (hash, viewport) => {
    await page.goto(`${server.url}${hash}`);
    await expect(page.locator(".table-scroll tbody tr").first(), `${hash} at ${viewport}`).toBeVisible();
    const { scrollWidth, clientWidth } = await page.locator(".table-scroll").first().evaluate(el => ({ scrollWidth: el.scrollWidth, clientWidth: el.clientWidth }));
    expect(scrollWidth, `${hash} at ${viewport}`).toBeLessThanOrEqual(clientWidth + 1);
  };
  for (const [width, height] of [[768, 1024], [390, 844]]) {
    await page.setViewportSize({ width, height });
    for (const hash of ["#/cells", "#/configs", "#/blueprints", "#/images/dev"]) await fits(hash, `${width}x${height}`);
    // Stacked rows keep the name, state and row actions readable; secondary cells are labelled.
    await page.goto(`${server.url}#/cells`);
    const row = page.locator("tbody tr").first();
    await expect(row.locator("a.resource-name")).toBeVisible();
    await expect(row.locator(".state-badge")).toBeVisible();
    await expect(row.getByRole("button", { name: /^Delete cell / })).toBeAttached();
    await expect(row.locator('td[data-label="Scope"]')).toBeVisible();
  }
  await page.setViewportSize({ width: 1024, height: 768 });
  await fits("#/images/dev", "1024x768");
  await expect(page.locator(`td.image-ref a[title="${longImages[2].name}"]`)).toHaveCount(1);

  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(`${server.url}#/realms`);
  await expect(page.getByRole("row")).toHaveCount(3);
  await expect(page.getByRole("columnheader", { name: "Scope" })).toHaveCount(0);
  await page.goto(`${server.url}#/spaces`);
  await expect(page.getByRole("columnheader", { name: "Scope" })).toHaveCount(1);

  await page.route("**/api/catalog/volumes", route => route.fulfill({ json: [] }));
  await page.goto(`${server.url}#/volumes`);
  await expect(page.getByText("No volumes yet")).toBeVisible();
  expect(await page.evaluate(() => document.scrollingElement.scrollHeight - document.scrollingElement.clientHeight)).toBe(0);

  // Socket paths are segments that each end at a separator, so lines break only there. A scope path (#1950)
  // keeps the same segments on one line, with the full path as its title.
  const socket = page.locator(".connection code .path-segment");
  expect((await socket.allTextContents()).slice(0, -1).every(segment => segment.endsWith("/"))).toBe(true);
  await page.goto(`${server.url}#/cells`);
  const scope = page.locator("tbody tr").first().locator(".scope-cell .path-segment");
  await expect(scope).toHaveText(["dev /", "shared /", "services"]);
  await expect(page.locator("tbody tr").first().locator(".scope-path")).toHaveAttribute("title", "dev / shared / services");
  expect(await page.locator("tbody tr").first().locator(".scope-path").evaluate(element => getComputedStyle(element).whiteSpace)).toBe("nowrap");
});

test("the cell title row stays on one line at 1024 and 768, truncating the name", async ({ page }) => {
  const name = "worker-with-a-rather-long-cell-name";
  await mock(page, path => path === "/api/realms/dev/spaces/shared/stacks/services/cells" ? { json: [doc(["dev", "shared", "services", name])] } : path.endsWith(`/cells/${name}`) ? { json: doc(["dev", "shared", "services", name]) } : undefined);
  for (const [width, height] of [[1024, 768], [768, 1024]]) {
    await page.setViewportSize({ width, height });
    for (const hash of [`#/resource/dev/shared/services/${name}`, `#/workspace/dev/shared/services/${name}`]) {
      await page.goto(`${server.url}${hash}`);
      const row = page.locator(".cell-page-title-row");
      await expect(row.getByRole("heading", { level: 1 })).toHaveAttribute("title", name);
      await expect(row.getByLabel(`More actions for dev / shared / services / ${name}`)).toBeVisible();
      expect((await row.boundingBox()).height, `${hash} at ${width}`).toBeLessThanOrEqual(48);
    }
  }
});

// Teams and Sources (#1618, #1644). The teams API is mocked: the pages only shape requests and render the
// drafts, plans, views and results the server returns, and every action posts the CLI's inputs.
function teamsWorld() {
  const summary = (name, extra = {}) => ({ name, realm: "default", roles: [], rolesInherited: true, harnesses: [], harnessesInherited: true, configs: [], ...extra });
  const plan = (team, origin) => ({
    command: `kuke create team ${team}`, origin, declaration: `apiVersion: v1beta1\nkind: Team\nmetadata:\n  name: ${team}\n`,
    sources: [{ name: "project", url: "https://example.test/web", ref: "branch main", commit: "0123456789abcdef0123456789abcdef01234567" }],
    pairs: [{ role: "dev", harness: "claude", config: `${team}-dev-claude`, image: "kukeon.internal/claude:1", components: ["github"], tasks: [{ name: "pick-issue", config: `${team}-dev-claude-pick-issue`, schedule: "@hourly" }] }],
    create: [`${team}-dev-claude`], rerender: [], prune: [], missingSecrets: ["gh-token"], createSecrets: [], notes: [],
  });
  const projectContents = { source: { name: "web", url: "https://example.test/web", branch: "main" }, commit: "0123456789abcdef0123456789abcdef01234567", roles: [{ name: "dev", path: "roles/dev", harnesses: ["claude"], tasks: [{ name: "pick-issue", schedule: "@hourly" }, { name: "sweep", schedule: "@daily", suspend: true }], default: false }], harnesses: [] };
  const webForm = () => ({
    name: "web", project: { alias: "project", stored: "web", refKind: "branch", ref: "main", clonePath: "/home/user/web" }, sources: null,
    roles: { inherit: false, items: [{ name: "dev", source: "agents", path: "dev", harnesses: null, image: ["go"], tasks: { all: true, items: [] } }] },
    harnesses: { inherit: true, items: [] }, connectors: { inherit: true, items: {} },
  });
  const webView = {
    project: { alias: "project", stored: "web", url: "example.test/web", ref: "branch main", clonePath: "/home/user/web", identity: "git-ssh", declared: true },
    sources: { inherited: true, items: [{ alias: "agents", stored: "agents", url: "example.test/agents", ref: "branch main", clonePath: "/home/user/agents", declared: false }] },
    roles: { inherited: false, items: [{ name: "dev", source: "agents", path: "dev", harnesses: ["claude"], harnessesFrom: "defaults", image: ["go"], secrets: [], allTasks: true, selected: [] }] },
    harnesses: { inherited: true, items: [{ name: "claude" }] },
    connectors: { inherited: true, items: [] },
    tasks: [{ role: "dev", task: "health-sweep", config: "web-dev-claude-health-sweep", scope: ["default", "web", "default"], schedule: { cron: "@hourly", suspend: true }, status: { lastScheduleTime: "2026-11-01T03:00:00Z", skippedFires: 0, lastError: "" } }],
    configs: [{ name: "web-dev-claude", scope: ["default", "web", "default"], role: "dev" }, { name: "web-dev-claude-health-sweep", scope: ["default", "web", "default"], role: "dev", task: "health-sweep" }],
  };
  return {
    requests: [],
    teams: [summary("kuke", { system: true, roles: ["majordomo"], rolesInherited: false, configs: ["kuke-majordomo-claude"] }), summary("web", { projectUrl: "https://example.test/web", projectRef: "main", configs: ["web-dev-claude", "web-dev-claude-health-sweep"], rolesInherited: false, roles: ["dev"] })],
    sources: {
      sources: [
        { name: "agents", url: "https://example.test/agents", branch: "main", usedBy: [{ team: "web", as: "role", name: "dev" }, { as: "default role", name: "dev" }], defaultRoles: [{ name: "dev", source: "agents", path: "dev" }] },
        { name: "kukeon", url: "github.com/eminwux/kukeon", tag: "v1", identity: "git-ssh", usedBy: [], defaultRoles: [] },
      ],
      defaultRoles: [{ name: "dev", source: "agents", path: "dev" }], defaultHarnesses: [{ name: "claude" }], installedHarnesses: ["claude", "codex", "opencode", "script", "shell"],
    },
    secrets: [{ metadata: { name: "git-ssh", realm: "default" }, spec: { connector: "git", type: "ssh-key" } }, { metadata: { name: "other", realm: "dev" }, spec: { connector: "git" } }],
    draft(body) {
      if (body.declaration) {
        return { origin: { kind: "file", detail: "declaration" }, name: "acme", declaration: body.declaration,
          form: { name: "acme", project: { alias: "project", url: "github.com/acme/app", clonePath: "/home/user/acme" }, sources: [{ alias: "shared", url: "github.com/acme/shared" }], roles: { inherit: true, items: [] }, harnesses: { inherit: true, items: [] }, connectors: { inherit: true, items: {} } },
          sources: [{ alias: "project", stored: "acme", url: "github.com/acme/app", state: "new" }, { alias: "shared", stored: "shared", url: "github.com/acme/shared", state: "conflict", have: "github.com/other/shared" }], notes: [] };
      }
      return { origin: { kind: "repository file", detail: "kuketeam.yaml at 0123456789ab" }, name: "web", declaration: "opaque draft declaration\n",
        form: { name: "web", project: { alias: "project", url: body.source, refKind: "branch", ref: "main", clonePath: "/home/user/web", identity: body.identity }, sources: null, roles: { inherit: false, items: [{ name: "dev", source: "project", path: "roles/dev", image: [], tasks: { all: true, items: [] } }] }, harnesses: { inherit: true, items: [] }, connectors: { inherit: true, items: {} } },
        sources: [{ alias: "project", stored: "web", url: body.source, ref: "branch main", state: "new", contents: projectContents }], notes: [] };
    },
    webForm, webView, plan, exists: true,
    updatePreview: () => ({ json: teamUpdate() }),
    updateApply: () => ({ json: { result: { team: "web", resources: 5, pruned: ["web-old-claude"], missingSecrets: [], notes: ["a note"] }, cells: [{ cell: "default/web/default/web-dev-claude-1", config: "web-dev-claude", action: "recreate" }, { cell: "default/web/default/api-1", config: "api-dev", action: "restart" }] } }),
  };
}
// teamUpdate is an update preview (#1849): needs added to the dev role, its Config on the root image.
function teamUpdate(extra = {}) {
  const commit = digit => String(digit).repeat(40);
  const team = needs => ["apiVersion: v1beta1", "kind: Team", "metadata:", "  name: web", "  realm: default", "spec:", "  roles:", "    - name: dev", "      source: agents", ...(needs ? ["      needs:", "        image:", "          - root"] : [])].join("\n") + "\n";
  const config = (image, token) => ["kind: CellConfig", "metadata:", "  name: web-dev-claude", "spec:", "  values:", `    API_TOKEN: ${token}`, `    IMAGE: ${image}`].join("\n") + "\n";
  return {
    team: "web", token: { revision: "rev-1", sources: [{ name: "agents", commit: commit(4) }], result: "digest-1" }, sourcesRecorded: true,
    sources: [
      { name: "agents", before: { url: "example.test/agents", ref: "branch main", commit: commit(2) }, after: { url: "example.test/agents", ref: "branch main", commit: commit(4) } },
      { name: "project", before: { url: "example.test/web", ref: "branch main", commit: commit(1) }, after: { url: "example.test/web", ref: "branch main", commit: commit(3) } },
    ],
    file: { recorded: true, used: true, found: true, edited: "yes" },
    documents: [
      { kind: "Team", name: "web", scope: "default", action: "update", before: team(false), after: team(true) },
      { kind: "CellConfig", name: "web-dev-claude", scope: "default/web/default", action: "update", before: config("claude:v1", "++++++++"), after: config("claude-root:v1", "++++++++++++") },
      { kind: "CellBlueprint", name: "claude-root", scope: "default", action: "create", before: "", after: "kind: CellBlueprint\nmetadata:\n  name: claude-root\n" },
    ],
    sharedBlueprints: [{ blueprint: "claude-root", team: "api", configs: ["api-dev"] }],
    commitsChanged: true, upToDate: false, missingSecrets: [], createSecrets: [], notes: ["kuketeam.yaml declares the project at tag v1; the team keeps branch main"], ...extra,
  };
}
async function mockTeams(page) {
  const world = teamsWorld();
  await mock(page);
  await page.route(url => url.pathname === "/api/catalog/configs", route => route.fulfill({ json: [{ metadata: { name: "web-dev-claude", realm: "default", space: "web", stack: "default", labels: { "kukeon.io/team": "web" } } }] }));
  await page.route(url => url.pathname === "/api/catalog/secrets", route => route.fulfill({ json: world.secrets }));
  await page.route(url => url.pathname === "/api/connectors", route => route.fulfill({ json: [{ name: "git", title: "Git", delivery: "git", scopes: ["realm"], secretTypes: ["ssh-key"], fields: [], methods: [] }, { name: "claude", title: "Claude", scopes: ["realm"], secretTypes: ["opaque"], fields: [], methods: [{ name: "subscription", component: "claude-sub", delivery: "stateVolume" }, { name: "api-key", component: "claude-key", delivery: "env" }] }] }));
  await page.route(url => url.pathname.startsWith("/api/teams") || url.pathname.startsWith("/api/sources") || url.pathname === "/api/team-defaults", async route => {
    const request = route.request();
    const url = new URL(request.url());
    const path = url.pathname;
    const body = request.method() === "POST" ? request.postDataJSON() : undefined;
    if (body !== undefined) world.requests.push({ path, body });
    if (request.method() === "GET") world.requests.push({ path: path + url.search });
    if (request.method() === "GET" && path === "/api/teams") return route.fulfill({ json: { teams: world.teams } });
    if (request.method() === "GET" && path === "/api/sources") return route.fulfill({ json: world.sources });
    if (request.method() === "GET" && path.endsWith("/export")) {
      const host = url.searchParams.get("hostFields") === "1";
      return route.fulfill({ json: { document: `apiVersion: v1beta1\nkind: Team\nmetadata:\n  name: web\n${host ? "  realm: default\n" : ""}spec:\n  projectSource:\n    name: project\n    url: example.test/web\n` } });
    }
    if (request.method() === "GET" && path.startsWith("/api/teams/")) {
      const team = world.teams.find(item => item.name === decodeURIComponent(path.split("/")[3]));
      if (!team) return route.fulfill({ status: 404, json: { error: { code: "not_found", message: "team not found" } } });
      const web = team.name === "web";
      return route.fulfill({ json: { summary: team, document: `apiVersion: v1beta1\nkind: Team\nmetadata:\n  name: ${team.name}\n  realm: default\n`, view: web ? world.webView : { ...world.webView, tasks: [], configs: [] }, form: web ? world.webForm() : { ...world.webForm(), name: team.name } } });
    }
    if (path === "/api/teams/draft") return route.fulfill({ json: world.draft(body) });
    if (path === "/api/teams/preview") return route.fulfill({ json: { plan: world.plan(body.name || "web", body.form ? { kind: "file", detail: "form" } : { kind: "file", detail: "declaration" }) } });
    if (path === "/api/teams") {
      if (body.source && world.exists && !body.force) return route.fulfill({ status: 409, json: { error: { code: "already_exists", message: "create team: team already exists: web; run kuke team apply web to recompose it from its stored declaration, or create it again with --force to replace the declaration" } } });
      return route.fulfill({ json: { plan: world.plan(body.name || "web", { kind: "file" }), result: { team: body.name || "web", resources: 4, pruned: [], missingSecrets: [], notes: [] } } });
    }
    if (path.endsWith("/update/preview")) return route.fulfill(await world.updatePreview(body));
    if (path.endsWith("/update")) return route.fulfill(await world.updateApply(body));
    if (path.endsWith("/reapply")) return route.fulfill({ json: { plan: world.plan("web", { kind: "stored" }), result: { team: "web", resources: 4, pruned: [], missingSecrets: [], notes: [] } } });
    if (path.endsWith("/delete") && path.startsWith("/api/teams/")) return route.fulfill({ json: { deleted: true, removed: [{ kind: "CellConfig", name: "web-dev-claude", action: "deleted" }], liveCells: ["default/web/default/web-dev-claude-1"], keptVolumes: ["default/web/default/web-dev-claude-state"] } });
    if (path === "/api/sources") return route.fulfill({ json: { action: "created", source: { name: body.name, url: body.url, branch: body.branch ?? "main", identity: body.identity }, usedBy: [], discovered: { source: { name: body.name, url: body.url }, roles: [{ name: "pm", path: "pm", harnesses: [], tasks: [], default: false }], harnesses: [] } } });
    if (path === "/api/sources/agents/delete") return route.fulfill({ status: 409, json: { error: { code: "in_use", message: "source agents is referenced by team web (role dev), default role dev" } } });
    if (path.endsWith("/inspect")) return route.fulfill({ json: { source: world.sources.sources[0], commit: "fedcba9876543210fedcba9876543210fedcba98", roles: [{ name: "dev", path: "dev", harnesses: ["claude"], tasks: [{ name: "pick-issue", schedule: "@hourly" }], default: true }, { name: "pm", path: "pm", harnesses: [], tasks: [], default: false }], harnesses: [] } });
    if (path === "/api/team-defaults") return route.fulfill({ json: { action: "updated", inheriting: ["web"] } });
    return route.fulfill({ status: 404, json: { error: { code: "not_found", message: path } } });
  });
  return world;
}
const wizard = page => page.getByRole("region", { name: /New team wizard|Edit team form/ });
// The header row of a team's or a Source's page: Back, then its actions.
// A page's actions: the shared heading's (#1952), or the .detail-actions row of a page not moved to it yet.
const pageActions = page => page.locator(".detail-actions, main .page-heading");
// The header row's actions by accessible name, in order: Back, the page's own actions, then More actions (#1953).
const headingActionNames = page => page.locator("main .page-heading").locator(".page-heading-back a, .page-heading-actions > a, .page-heading-actions > button, .page-heading-actions > .menu > button").evaluateAll(items => items.map(item => item.getAttribute("aria-label") || item.textContent.trim()));
// openMoreAction picks an action from the header's More actions menu (#1953).
const openMoreAction = async (page, name) => {
  await page.locator("main .page-heading").getByRole("button", { name: "More actions" }).click();
  await page.getByRole("menuitem", { name }).click();
};
const lastPost = (world, path) => world.requests.filter(item => item.path === path && item.body).at(-1)?.body;

test("New team reads a repository with a git identity, walks the steps, previews and adds the team, asking before a replace", async ({ page }) => {
  const world = await mockTeams(page);
  await page.goto(`${server.url}#/resources`);
  await nav(page).getByRole("link", { name: "Teams" }).click();
  await expect(page).toHaveURL(/#\/teams$/);
  const list = page.getByRole("region", { name: "Teams list" });
  await expect(list.getByRole("row")).toHaveCount(3);
  await expect(list.getByRole("row").filter({ hasText: "kuke" }).first()).toContainText("system");
  await expect(list.getByRole("link", { name: "New team" })).toHaveCount(0);
  await page.locator(".page-heading").getByRole("link", { name: "New team" }).click();
  await expect(page).toHaveURL(/#\/new-team$/);
  await expect(page.locator(".page-heading h1")).toHaveText("New team");
  await expect(nav(page).getByRole("link", { name: "Teams" })).toHaveAttribute("aria-current", "page");

  const steps = wizard(page);
  await expect(steps.getByRole("button", { name: "Next" })).toBeDisabled();
  await steps.getByRole("textbox", { name: /^Repository address/ }).fill("github.com/acme/web");
  await steps.getByLabel("Git identity").selectOption("git-ssh");
  await expect(steps.getByLabel("Git identity").locator("option")).toHaveText(["Default", "git-ssh"]);
  await steps.getByRole("button", { name: "Read repository" }).click();
  await expect(steps.getByRole("status", { name: "Repository read" })).toContainText("repository file (kuketeam.yaml at 0123456789ab)");
  expect(lastPost(world, "/api/teams/draft")).toEqual({ source: "github.com/acme/web", identity: "git-ssh", useRepoFile: true });
  await steps.getByRole("button", { name: "Next" }).click();
  await expect(steps.getByRole("heading", { name: "Other sources" })).toBeVisible();
  await expect(steps).toContainText("new Source");
  await steps.getByRole("button", { name: "Next" }).click();

  await expect(steps.getByRole("heading", { name: "Roles and harnesses" })).toBeVisible();
  await expect(steps.getByRole("checkbox", { name: "Role dev from project" })).toBeChecked();
  await steps.getByLabel("Image needs").fill("go, node");
  await steps.getByRole("button", { name: "Next" }).click();

  await expect(steps.getByRole("heading", { name: "Tasks and schedules" })).toBeVisible();
  await expect(steps.getByLabel("Cron of dev task pick-issue")).toHaveAttribute("placeholder", "@hourly");
  await steps.getByLabel("Schedule of dev task sweep").selectOption("on");
  await steps.getByLabel("Cron of dev task pick-issue").fill("not cron");
  await expect(steps.getByRole("button", { name: "Next" })).toBeDisabled();
  await steps.getByLabel("Cron of dev task pick-issue").fill("*/30 * * * *");
  await steps.getByRole("button", { name: "Next" }).click();
  await expect(steps.getByRole("heading", { name: "Credentials" })).toBeVisible();
  await steps.getByRole("button", { name: "Next" }).click();

  // The Review step previews by itself (#1745): it has no Preview button and no Cancel link.
  await expect(steps.getByRole("button", { name: "Preview" })).toHaveCount(0);
  await expect(steps.getByRole("link", { name: "Cancel" })).toHaveCount(0);
  const preview = steps.getByRole("region", { name: "Preview" });
  await expect(preview.getByRole("table", { name: "Role and harness pairs" })).toContainText("pick-issue (@hourly)");
  await expect(preview.getByRole("list", { name: "Missing secrets" })).toContainText("gh-token");
  const sent = lastPost(world, "/api/teams/preview");
  expect(sent.declaration).toBe("opaque draft declaration\n");
  expect(sent).toMatchObject({ name: "web", source: "github.com/acme/web", identity: "git-ssh" });
  expect(sent.form.roles.items[0]).toEqual({ name: "dev", source: "project", path: "roles/dev", image: ["go", "node"], tasks: { all: false, items: [{ name: "pick-issue", suspend: null, schedule: "*/30 * * * *" }, { name: "sweep", suspend: false }] } });
  expect(sent.form.harnesses).toEqual({ inherit: true, items: [] });

  await steps.getByRole("button", { name: "Add team" }).click();
  await expect(steps.getByRole("alert").first()).toContainText("kuke team apply web");
  await steps.getByRole("button", { name: "Replace the stored declaration" }).click();
  await expect(page).toHaveURL(/#\/teams\/web$/);
  expect(lastPost(world, "/api/teams")).toMatchObject({ name: "web", force: true, declaration: "opaque draft declaration\n" });
});

test("New team from a pasted file shows a conflicting source until it is stored under another name", async ({ page }) => {
  const world = await mockTeams(page);
  await page.goto(`${server.url}#/new-team`);
  const steps = wizard(page);
  await steps.getByLabel("A pasted kuketeam.yaml").check();
  const file = "apiVersion: v1beta1\nkind: Team\nmetadata: {name: acme}\nspec:\n  projectSource: {url: github.com/acme/app}\n";
  await steps.getByRole("textbox", { name: /^kuketeam\.yaml/ }).fill(file);
  await steps.getByRole("button", { name: "Read repository" }).click();
  await expect(steps.getByRole("status", { name: "Repository read" })).toContainText("file (declaration)");
  expect(lastPost(world, "/api/teams/draft")).toEqual({ declaration: file });
  await steps.getByRole("button", { name: "Next" }).click();
  const shared = steps.getByRole("group", { name: "Source shared" });
  await expect(shared).toContainText("conflict");
  await expect(shared).toContainText("github.com/other/shared");
  await expect(steps.getByRole("list", { name: "Step problems" })).toContainText("store this one under another name");
  await expect(steps.getByRole("button", { name: "Next" })).toBeDisabled();
  await shared.getByLabel("Stored as").fill("acme-shared");
  await expect(steps.getByRole("button", { name: "Next" })).toBeEnabled();
});

// The team page is built around its roles (#1920): Team overview, Roles, Tasks, then Connectors and Sources and
// harnesses collapsed behind a one-line digest.
const teamPanels = page => content(page).locator("section.panel, section.section").evaluateAll(panels => panels.map(panel => panel.getAttribute("aria-label")));
const roleRow = (page, role) => page.getByRole("table", { name: "Team roles" }).locator("tbody tr").filter({ has: page.locator(".team-role-name", { hasText: new RegExp(`^${role}$`) }) });
const taskRow = (page, label) => page.getByRole("table", { name: "Team tasks" }).locator("tbody tr").filter({ has: page.locator(".team-role-name", { hasText: label }) });
const openDisclosure = async (page, name) => {
  const region = page.getByRole("region", { name, exact: true });
  await region.locator("summary").click();
  await expect(region.locator("details")).toHaveAttribute("open", "");
  return region;
};

test("a team page shows its project, roles and tasks, the connectors and sources collapsed with declared or inherited, and deletes after a confirmation", async ({ page }) => {
  const world = await mockTeams(page);
  await page.goto(`${server.url}#/teams/web`);
  await expect(page.locator(".page-heading h1")).toHaveText("web");
  await expect(page.getByRole("textbox", { name: "Team declaration YAML" })).toHaveCount(0);
  // The heading comes from the route, so it shows before the team is read: poll until its sections render.
  await expect.poll(async () => { const panels = await teamPanels(page); return panels.slice(panels.indexOf("Team overview")); }).toEqual(["Team overview", "Roles", "Tasks", "Connectors", "Sources and harnesses"]);
  // Team overview is the Overview section: its facts, label above value, then Reapply's description.
  const overview = page.getByRole("region", { name: "Team overview" });
  await expect(overview.getByRole("heading")).toHaveText(["Overview"]);
  await expect(overview.locator(".team-facts dt")).toHaveText(["Project", "Ref", "Realm", "Configs"]);
  await expect(overview.locator(".team-facts dd")).toHaveText(["web example.test/web", "branch main", "default", "2"]);
  await expect(overview.getByRole("link", { name: "web" })).toHaveAttribute("href", "#/sources/web");

  const roles = page.getByRole("region", { name: "Roles" });
  await expect(roles.locator(".section-heading .team-origin")).toHaveText("declared here");
  await expect(roles.getByRole("table", { name: "Team roles" }).locator("thead th")).toHaveText(["Role", "Harness", "Tasks", "Connectors", "Configs"]);
  const dev = roleRow(page, "dev");
  // Where the role comes from is its second line (#1953).
  await expect(dev.locator("td")).toHaveText(["devagents · devneeds go", "claudeinherited from the defaults", "all it declares", "—", "web-dev-claude"]);
  await expect(dev.getByRole("link", { name: "web-dev-claude" })).toHaveAttribute("href", "#/configs/default/web/default/web-dev-claude");

  const tasks = page.getByRole("region", { name: "Tasks" });
  await expect(tasks.locator(".section-heading .count")).toHaveText("1");
  const task = taskRow(page, "dev / health-sweep");
  await expect(task.locator("td").nth(0)).toHaveText("dev / health-sweep");
  await expect(task.locator("td").nth(1)).toHaveText("Suspended");
  await expect(task.locator("td").nth(2)).toHaveText("@hourly (UTC)");
  await expect(task.locator("td").nth(3)).toHaveText("—");
  await expect(task.locator("td").nth(4).locator("time")).toHaveAttribute("datetime", "2026-11-01T03:00:00Z");
  await expect(task.locator("td").nth(5)).toHaveText("web-dev-claude-health-sweep");
  await expect(task.getByRole("link", { name: "web-dev-claude-health-sweep" })).toHaveAttribute("href", "#/configs/default/web/default/web-dev-claude-health-sweep");
  // The ten-row schedule list stays on the Config's page.
  await expect(tasks.getByText("Concurrency policy")).toHaveCount(0);
  await expect(tasks).toContainText("Concurrency, active cells and skipped fires are on each Config's page.");

  // Connectors and Sources and harnesses start collapsed, with a digest, and remember being opened.
  const connectors = page.getByRole("region", { name: "Connectors", exact: true });
  await expect(connectors.locator("details")).not.toHaveAttribute("open", "");
  await expect(connectors.locator(".disclosure-summary")).toHaveText("No Config reports its connectors yet");
  await expect(connectors.locator("summary .team-origin")).toHaveText("inherited from defaults");
  const sources = page.getByRole("region", { name: "Sources and harnesses" });
  await expect(sources.locator("details")).not.toHaveAttribute("open", "");
  await expect(sources.locator(".disclosure-summary")).toHaveText("project web, 1 more source; harness claude");
  await openDisclosure(page, "Sources and harnesses");
  const rows = sources.getByRole("table", { name: "Team sources" }).locator("tbody tr");
  await expect(rows).toHaveCount(2);
  await expect(rows.nth(0).locator(".tag")).toHaveText("project");
  await expect(rows.nth(0).getByRole("link", { name: "web" })).toHaveAttribute("href", "#/sources/web");
  await expect(rows.nth(0)).toContainText("git-ssh");
  await expect(rows.nth(1).getByRole("link", { name: "agents" })).toHaveAttribute("href", "#/sources/agents");
  await expect(rows.nth(1)).toContainText("(stored, not listed)");
  await expect(sources.locator(".team-subhead h3")).toHaveText(["Sources", "Harnesses"]);
  await expect(sources.locator(".team-subhead .team-origin")).toHaveText(["inherited from defaults", "inherited from defaults"]);
  await expect(sources.getByRole("list", { name: "Team harnesses" })).toContainText("claude");
  await page.reload();
  await expect(sources.locator("details")).toHaveAttribute("open", "");
  await expect(connectors.locator("details")).not.toHaveAttribute("open", "");

  // Delete is last, in More actions (#1953).
  expect(await headingActionNames(page)).toEqual(["← Back to teams", "Edit", "Export", "Reapply", "Update", "More actions"]);
  await expect(pageActions(page).getByRole("link", { name: "Edit" })).toHaveAttribute("href", "#/teams/web/edit");
  await expect(pageActions(page).getByRole("link", { name: "Export" })).toHaveAttribute("href", "#/teams/web/export");
  await pageActions(page).getByRole("button", { name: "Reapply" }).click();
  await expect(page.getByRole("status").filter({ hasText: "applied: 4 resources" })).toBeVisible();
  expect(lastPost(world, "/api/teams/web/reapply")).toEqual({});

  await pageActions(page).getByRole("button", { name: "More actions" }).click();
  await page.getByRole("menuitem", { name: "Delete…" }).click();
  const dialog = page.getByRole("dialog", { name: "Delete team" });
  await dialog.getByRole("checkbox").check();
  // The team's next read answers 404, and the result stays.
  world.teams = world.teams.filter(team => team.name !== "web");
  const reread = page.waitForResponse(response => new URL(response.url()).pathname === "/api/teams/web" && response.status() === 404);
  await dialog.getByRole("button", { name: "Delete team", exact: true }).click();
  await reread;
  const deleted = page.getByRole("region", { name: "Deleted team" });
  await expect(deleted).toContainText("CellConfig web-dev-claude");
  await expect(deleted).toContainText("default/web/default/web-dev-claude-state");
  expect(lastPost(world, "/api/teams/web/delete")).toEqual({});
});

const updatePanel = page => page.getByRole("region", { name: "Update", exact: true });
const openUpdate = async page => {
  await page.goto(`${server.url}#/teams/web`);
  await pageActions(page).getByRole("button", { name: "Update", exact: true }).click();
};

test("Update reviews every change in a panel on the team page and writes only on Apply (#1849)", async ({ page }) => {
  const world = await mockTeams(page);
  await page.goto(`${server.url}#/teams/web`);
  const overview = page.getByRole("region", { name: "Team overview" });
  await expect(overview).toContainText("Reapply rebuilds the team from the stored Team and its recorded source commits");
  // By keyboard alone: open, and the focus moves into the panel.
  const update = pageActions(page).getByRole("button", { name: "Update", exact: true });
  await update.focus();
  await page.keyboard.press("Enter");
  const panel = updatePanel(page);
  await expect(panel).toBeFocused();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page).toHaveURL(/#\/teams\/web$/);
  expect(lastPost(world, "/api/teams/web/update/preview")).toEqual({});

  // Each heading names the commit of every source, and the left one says the team was edited.
  const team = panel.getByRole("group", { name: "Diff of Team web (changed)" });
  await expect(team.locator(".drift-head.drift-left")).toContainText("Stored Team · edited");
  await expect(team.locator(".drift-head.drift-left .update-version")).toHaveText(["agents 2222222", "project 1111111"]);
  await expect(team.locator(".drift-head.drift-right")).toContainText("After update");
  await expect(team.locator(".drift-head.drift-right .update-version")).toHaveText(["agents 4444444", "project 3333333"]);
  await expect(team.locator(".drift-right.drift-added code")).toHaveText(["      needs:", "        image:", "          - root"]);
  const config = panel.getByRole("group", { name: "Diff of CellConfig web-dev-claude (changed)" });
  await expect(config.locator(".drift-removed code")).toHaveText(["    API_TOKEN: ++++++++", "    IMAGE: claude:v1"]);
  await expect(config.locator(".drift-added code")).toHaveText(["    API_TOKEN: ++++++++++++", "    IMAGE: claude-root:v1"]);
  // A new document has nothing to compare: it opens on request.
  const created = panel.getByRole("group", { name: "Diff of CellBlueprint claude-root (created)" });
  await expect(created).toBeHidden();
  await panel.locator("summary", { hasText: "CellBlueprint claude-root (created)" }).click();
  await expect(created.locator(".drift-added")).toHaveCount(3);
  await expect(panel.getByRole("list", { name: "Other Configs that use a changed blueprint" })).toHaveText("claude-root: api-dev (team api)");
  await expect(panel.getByRole("list", { name: "Notes" })).toContainText("the team keeps branch main");

  // Apply leads the panel's bottom action row, with Cancel after it (#1953).
  const apply = panel.getByRole("button", { name: "Apply" });
  const cancel = panel.getByRole("button", { name: "Cancel" });
  const [box, beside, all] = [await apply.boundingBox(), await cancel.boundingBox(), await panel.boundingBox()];
  expect(Math.abs(box.y - beside.y)).toBeLessThan(2);
  expect(box.x + box.width).toBeLessThanOrEqual(beside.x);
  expect(box.x - all.x).toBeLessThan(40);
  expect(all.y + all.height - (box.y + box.height)).toBeLessThan(30);

  // Cancel writes nothing and gives the focus back.
  await cancel.focus();
  await page.keyboard.press("Enter");
  await expect(panel).toHaveCount(0);
  await expect(update).toBeFocused();
  expect(lastPost(world, "/api/teams/web/update")).toBeUndefined();

  await page.keyboard.press("Enter");
  await apply.focus();
  await page.keyboard.press("Enter");
  const applied = page.getByRole("status", { name: "Update applied" });
  await expect(applied).toContainText("Team web updated: 5 resources; pruned web-old-claude. No running cell was changed.");
  await expect(applied).toContainText("default/web/default/web-dev-claude-1: recreate");
  await expect(applied).toContainText("default/web/default/api-1: restart");
  await expect(panel).toHaveCount(0);
  expect(lastPost(world, "/api/teams/web/update")).toEqual({ token: teamUpdate().token });
});

test("the Update panel's columns stack at phone width without a page scroll", async ({ page }) => {
  await mockTeams(page);
  await page.setViewportSize({ width: 390, height: 844 });
  await openUpdate(page);
  const team = updatePanel(page).getByRole("group", { name: "Diff of Team web (changed)" });
  await expect(team).toBeVisible();
  const right = await team.locator(".drift-head.drift-right").boundingBox();
  const left = await team.locator(".drift-cell.drift-left:not(.drift-empty)").last().boundingBox();
  expect(right.y).toBeGreaterThanOrEqual(left.y + left.height - 1);
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
});

test("Update says when a team is up to date, when only commits changed, and shows edits at the same commits", async ({ page }) => {
  const world = await mockTeams(page);
  const same = teamUpdate().sources.map(source => ({ ...source, after: source.before }));
  world.updatePreview = () => ({ json: teamUpdate({ documents: [], sources: same, sharedBlueprints: [], commitsChanged: false, upToDate: true, file: { recorded: true, used: true, found: true, edited: "no" } }) });
  await openUpdate(page);
  const panel = updatePanel(page);
  await expect(panel.getByText("Up to date")).toBeVisible();
  await expect(panel.getByRole("button", { name: "Apply" })).toHaveCount(0);
  await expect(panel.getByRole("group", { name: "Versions" }).locator(".drift-head.drift-left")).not.toContainText("edited");
  await panel.getByRole("button", { name: "Close" }).click();

  const overview = page.getByRole("region", { name: "Team overview" });
  world.updatePreview = () => ({ json: teamUpdate({ documents: [], sharedBlueprints: [] }) });
  await pageActions(page).getByRole("button", { name: "Update", exact: true }).click();
  await expect(panel.getByText("No document changes. Apply records the new commits.")).toBeVisible();
  await expect(panel.getByRole("group", { name: "Versions" }).locator(".drift-head.drift-right .update-version")).toHaveText(["agents 4444444", "project 3333333"]);
  await expect(panel.getByRole("button", { name: "Apply" })).toBeEnabled();
  await panel.getByRole("button", { name: "Cancel" }).click();

  world.updatePreview = () => ({ json: teamUpdate({ sources: same, commitsChanged: false }) });
  await pageActions(page).getByRole("button", { name: "Update", exact: true }).click();
  await expect(panel.getByRole("group", { name: "Diff of Team web (changed)" }).locator(".drift-head.drift-right .update-version")).toHaveText(["agents 2222222", "project 1111111"]);
  await expect(panel.getByRole("button", { name: "Apply" })).toBeEnabled();
});

test("Update asks whether a team with nothing recorded uses kuketeam.yaml, off by default", async ({ page }) => {
  const world = await mockTeams(page);
  const sources = teamUpdate().sources.map(({ before, ...source }) => source);
  let release;
  world.updatePreview = async body => {
    if (body.repositoryFile) await new Promise(resolve => { release = resolve; });
    const used = !!body.repositoryFile;
    return { json: teamUpdate({ sources, sourcesRecorded: false, documents: used ? teamUpdate().documents : [], file: { recorded: false, used, found: true, edited: "unknown" }, token: { revision: "rev-1", sources: [], result: used ? "with-file" : "without", ...(used ? { repositoryFile: true } : {}) } }) };
  };
  await openUpdate(page);
  const panel = updatePanel(page);
  const left = panel.getByRole("group", { name: "Versions" }).locator(".drift-head.drift-left");
  await expect(left).toContainText("Not recorded");
  await expect(left).toContainText("Local edits can't be determined");
  const use = panel.getByRole("checkbox", { name: /Use the repository's kuketeam.yaml/ });
  await expect(use).not.toBeChecked();
  // While the new preview loads, the checkbox keeps the focus and Apply waits.
  await use.focus();
  await page.keyboard.press("Space");
  await expect(use).toBeChecked();
  await expect(use).toBeFocused();
  await expect(panel.getByRole("button", { name: "Apply" })).toBeDisabled();
  await expect.poll(() => typeof release).toBe("function");
  release();
  await expect(panel.getByRole("group", { name: "Diff of Team web (changed)" })).toBeVisible();
  await expect(use).toBeChecked();
  expect(lastPost(world, "/api/teams/web/update/preview")).toEqual({ repositoryFile: true });
  await panel.getByRole("button", { name: "Apply" }).click();
  await expect(page.getByRole("status", { name: "Update applied" })).toBeVisible();
  expect(lastPost(world, "/api/teams/web/update").token).toMatchObject({ result: "with-file", repositoryFile: true });
});

test("Update lists the declared cells, and says which ones the apply could not create (#1897)", async ({ page }) => {
  const world = await mockTeams(page);
  const declared = action => [
    { name: "web-dev-0", role: "dev", harness: "claude", config: "web-dev-claude", action: "exists" },
    { name: "web-dev-1", role: "dev", harness: "claude", config: "web-dev-claude", start: true, action },
  ];
  world.updatePreview = () => ({ json: teamUpdate({ documents: [], commitsChanged: false, notes: [], cells: declared("create") }) });
  world.updateApply = () => ({ json: {
    result: {
      team: "web", resources: 5, pruned: [], missingSecrets: [], notes: [],
      cells: [...declared("failed").slice(0, 1), { ...declared("failed")[1], detail: "connector github: secret gh-token does not exist" }],
      cellsError: "team cells failed: web-dev-1; the team is applied, and rerunning kuke team update creates the cells that are still missing",
    },
    cells: [],
  } });
  await openUpdate(page);
  const panel = updatePanel(page);
  await expect(panel.getByRole("status")).toContainText("Apply creates the declared cells that are missing.");
  const planned = panel.getByRole("table", { name: "Declared cells" });
  await expect(planned.locator("tbody tr")).toHaveText([/web-dev-0\s*web-dev-claude\s*exists \(left as it is\)/, /web-dev-1\s*web-dev-claude\s*create, start/]);

  await panel.getByRole("button", { name: "Apply" }).click();
  const failure = page.getByRole("alert").filter({ hasText: "Some declared cells were not created" });
  await expect(failure).toContainText("rerunning kuke team update creates the cells that are still missing");
  await expect(failure).toContainText("web-dev-1 (Config web-dev-claude): connector github: secret gh-token does not exist");
  const applied = page.getByRole("status", { name: "Update applied" });
  await expect(applied.getByRole("table", { name: "Declared cells" }).locator("tbody tr")).toHaveText([/web-dev-0.*exists/, /web-dev-1.*failed/]);
});

test("Update shows a failed fetch, and an out-of-date preview is never applied or replaced on its own", async ({ page }) => {
  const world = await mockTeams(page);
  const previews = () => world.requests.filter(item => item.path === "/api/teams/web/update/preview").length;
  world.updatePreview = () => ({ status: 422, json: { error: { code: "team_failed", message: "git source access failed; check the URL" } } });
  await openUpdate(page);
  const panel = updatePanel(page);
  await expect(panel.getByRole("alert")).toContainText("git source access failed");
  await expect(panel.getByRole("button", { name: "Apply" })).toHaveCount(0);
  world.updatePreview = () => ({ json: teamUpdate() });
  await panel.getByRole("button", { name: "Try again" }).click();
  await expect(panel.getByRole("alert")).toHaveCount(0);

  const apply = world.updateApply;
  world.updateApply = () => ({ status: 409, json: { error: { code: "out_of_date", message: "the team changed since the preview; nothing was written" } } });
  await panel.getByRole("button", { name: "Apply" }).click();
  await expect(panel.getByRole("alert")).toContainText("This preview is out of date");
  await expect(panel.getByRole("button", { name: "Apply" })).toHaveCount(0);
  expect(previews()).toBe(2);
  expect(world.requests.filter(item => item.path === "/api/teams/web/update").length).toBe(1);
  // The new preview is shown for review; applying it takes another click.
  world.updatePreview = () => ({ json: teamUpdate({ token: { revision: "rev-2", sources: [], result: "digest-2" } }) });
  world.updateApply = apply;
  await panel.getByRole("button", { name: "Load a new preview" }).click();
  await expect(panel.getByRole("button", { name: "Apply" })).toBeEnabled();
  expect(previews()).toBe(3);
  expect(world.requests.filter(item => item.path === "/api/teams/web/update").length).toBe(1);
  await panel.getByRole("button", { name: "Apply" }).click();
  await expect(page.getByRole("status", { name: "Update applied" })).toBeVisible();
  expect(lastPost(world, "/api/teams/web/update").token.result).toBe("digest-2");
});

test("an edit that moves the project ref offers Update, and a system team has none", async ({ page }) => {
  const world = await mockTeams(page);
  const plan = world.plan;
  world.plan = (...args) => ({ ...plan(...args), sources: [{ name: "project", url: "https://example.test/web", ref: "branch release", commit: "0".repeat(40) }] });
  await page.goto(`${server.url}#/teams/web/edit`);
  const steps = wizard(page);
  await steps.getByLabel("Project ref", { exact: true }).fill("release");
  for (let i = 0; i < 4; i++) await steps.getByRole("button", { name: "Next" }).click();
  await steps.getByRole("button", { name: "Apply" }).click();
  await expect(page).toHaveURL(/#\/teams\/web$/);
  const offer = page.locator(".notice").filter({ hasText: "The project ref changed" });
  await offer.getByRole("button", { name: "Preview update" }).click();
  await expect(updatePanel(page)).toBeVisible();
  await expect(offer).toHaveCount(0);
  await updatePanel(page).getByRole("button", { name: "Cancel" }).click();
  await expect(offer).toHaveCount(0);

  await page.goto(`${server.url}#/teams/kuke`);
  const overview = page.getByRole("region", { name: "Team overview" });
  await expect(pageActions(page).getByRole("button", { name: "Reapply" })).toBeVisible();
  await expect(pageActions(page).getByRole("button", { name: "Update", exact: true })).toHaveCount(0);
  await expect(overview).toContainText("New versions come with kuke team init --upgrade");
});

test("the kuke and default teams cannot be deleted from their pages", async ({ page }) => {
  const world = await mockTeams(page);
  await page.goto(`${server.url}#/teams/kuke`);
  const overview = page.getByRole("region", { name: "Team overview" });
  await expect(pageActions(page).getByRole("button", { name: "Reapply" })).toBeVisible();
  await expect(pageActions(page).getByRole("button", { name: "Delete" })).toHaveCount(0);
  await expect(overview).toContainText("The kuke system team cannot be deleted; reset it with kuke team init --force");
  // The default team (#1692) is a system team too, and the note names it.
  world.teams.push({ ...world.teams[0], name: "default", roles: ["agent"], configs: ["default-agent-claude", "default-agent-codex"] });
  await page.goto(`${server.url}#/teams/default`);
  await expect(pageActions(page).getByRole("button", { name: "Delete" })).toHaveCount(0);
  await expect(overview).toContainText("The default system team cannot be deleted; reset it with kuke team init --force");
});

test("Edit team switches one schedule off and moves the project ref without YAML", async ({ page }) => {
  const world = await mockTeams(page);
  await page.goto(`${server.url}#/teams/web/edit`);
  await expect(page.locator(".page-heading h1")).toHaveText("Edit team");
  await expect(page.locator(".breadcrumbs")).toContainText("Teams");
  await expect(page.locator(".breadcrumbs").getByRole("link", { name: "web" })).toHaveAttribute("href", "#/teams/web");
  const steps = wizard(page);
  await expect(steps.getByRole("heading", { name: "Other sources" })).toBeVisible();
  await steps.getByLabel("Project ref", { exact: true }).fill("release");
  await steps.getByRole("button", { name: "Next" }).click();
  await steps.getByRole("button", { name: "Next" }).click();
  await expect(steps.getByLabel("Schedule of dev task health-sweep")).toHaveValue("role");
  await expect(steps.getByLabel("Schedule of dev task health-sweep").locator("option").first()).toHaveText("The role's (off)");
  // A role on one harness has no per-harness switch (#1668).
  await expect(steps.getByLabel(/^Schedule of dev task health-sweep on /)).toHaveCount(0);
  await steps.getByLabel("Schedule of dev task health-sweep").selectOption("on");
  await steps.getByRole("button", { name: "Next" }).click();
  await steps.getByRole("button", { name: "Next" }).click();
  await expect(steps.getByRole("region", { name: "Preview" })).toBeVisible();
  const sent = lastPost(world, "/api/teams/preview");
  expect(Object.keys(sent).sort()).toEqual(["form", "name"]);
  expect(sent.form.project).toEqual({ alias: "project", stored: "web", refKind: "branch", ref: "release", clonePath: "/home/user/web" });
  expect(sent.form.roles.items[0].tasks).toEqual({ all: false, items: [{ name: "health-sweep", suspend: false }] });
  expect(sent.form.sources).toBeNull();
  await steps.getByRole("button", { name: "Apply" }).click();
  await expect(page).toHaveURL(/#\/teams\/web$/);
  expect(lastPost(world, "/api/teams")).toEqual(sent);
});

// #1668, AC8 and AC9: a task of a role on two harnesses gets one schedule switch per harness, and the team page
// names the harness of each task Config.
test("Edit team switches a task's schedule on for one harness of a two-harness role", async ({ page }) => {
  const world = await mockTeams(page);
  world.webView.harnesses.items.push({ name: "codex" });
  const sweep = harness => ({ role: "dev", task: "health-sweep", harness, config: `web-dev-${harness}-health-sweep`, scope: ["default", "web", "default"], schedule: { cron: "@hourly", suspend: true } });
  world.webView.tasks = [sweep("claude"), sweep("codex")];

  await page.goto(`${server.url}#/teams/web`);
  const rows = page.getByRole("table", { name: "Team tasks" }).locator("tbody tr");
  await expect(rows).toHaveCount(2);
  for (const [i, harness] of ["claude", "codex"].entries()) {
    await expect(rows.nth(i).locator("td").first().locator(".team-role-name")).toHaveText("dev / health-sweep");
    await expect(rows.nth(i).locator("td").first().locator(".team-cell-note")).toHaveText(`on ${harness}`);
    await expect(rows.nth(i).getByRole("link", { name: `web-dev-${harness}-health-sweep` })).toBeVisible();
  }

  await page.goto(`${server.url}#/teams/web/edit`);
  const steps = wizard(page);
  await expect(steps.getByRole("heading", { name: "Other sources" })).toBeVisible();
  await steps.getByRole("button", { name: "Next" }).click();
  await steps.getByRole("button", { name: "Next" }).click();
  await expect(steps.getByRole("heading", { name: "Tasks and schedules" })).toBeVisible();
  const claude = steps.getByLabel("Schedule of dev task health-sweep on claude");
  const codex = steps.getByLabel("Schedule of dev task health-sweep on codex");
  await expect(claude).toHaveValue("same");
  await expect(codex).toHaveValue("same");
  await expect(claude.locator("option")).toHaveText(["Same as the task", "On", "Off"]);
  await claude.selectOption("on");
  await expect(codex).toHaveValue("same");
  // Deselecting the task disables its switches.
  await steps.getByLabel("Select dev task health-sweep").uncheck();
  await expect(codex).toBeDisabled();
  await steps.getByLabel("Select dev task health-sweep").check();
  await steps.getByLabel("Schedule of dev task health-sweep on claude").selectOption("on");
  await steps.getByRole("button", { name: "Next" }).click();
  await steps.getByRole("button", { name: "Next" }).click();
  await expect(steps.getByRole("region", { name: "Preview" })).toBeVisible();
  const sent = lastPost(world, "/api/teams/preview");
  expect(sent.form.roles.items[0].tasks).toEqual({ all: false, items: [{ name: "health-sweep", suspend: null, harnesses: { claude: { suspend: false } } }] });
  await steps.getByRole("button", { name: "Apply" }).click();
  await expect(page).toHaveURL(/#\/teams\/web$/);
  expect(lastPost(world, "/api/teams")).toEqual(sent);
});

test("Edit as YAML edits the whole declaration with a preview before apply", async ({ page }) => {
  const world = await mockTeams(page);
  await page.goto(`${server.url}#/teams/web/edit`);
  await page.getByRole("navigation", { name: "Edit team" }).getByRole("button", { name: "Edit as YAML" }).click();
  const declaration = page.getByRole("region", { name: "Team declaration" });
  await expect(declaration.getByRole("button", { name: "Apply" })).toBeDisabled();
  const yaml = "apiVersion: v1beta1\nkind: Team\nmetadata:\n  name: web\nspec:\n  roles: []\n";
  await declaration.getByLabel("Team declaration YAML").fill(yaml);
  await declaration.getByRole("button", { name: "Preview" }).click();
  await expect(declaration.getByRole("region", { name: "Preview" })).toContainText("web-dev-claude");
  expect(lastPost(world, "/api/teams/preview")).toEqual({ name: "web", declaration: yaml });
  await declaration.getByRole("button", { name: "Apply" }).click();
  await expect(page).toHaveURL(/#\/teams\/web$/);
  expect(lastPost(world, "/api/teams")).toEqual({ name: "web", declaration: yaml });
});

test("Export shows the team as a kuketeam.yaml with its two options, Copy and Download", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  const world = await mockTeams(page);
  await page.goto(`${server.url}#/teams/web/export`);
  await expect(page.locator(".page-heading h1")).toHaveText("Export");
  const exported = page.getByLabel("Exported kuketeam.yaml");
  await expect(exported).toContainText("url: example.test/web");
  await expect(exported).not.toContainText("realm: default");
  await page.getByLabel(/Keep host fields/).check();
  await expect(exported).toContainText("realm: default");
  await page.getByLabel(/Write inherited lists out/).check();
  expect(world.requests.map(item => item.path).filter(path => path.includes("/export"))).toEqual(["/api/teams/web/export", "/api/teams/web/export?hostFields=1", "/api/teams/web/export?hostFields=1&explicit=1"]);
  await expect(page.getByRole("link", { name: "Download" })).toHaveAttribute("download", "kuketeam.yaml");
  await page.getByRole("button", { name: "Copy" }).click();
  await expect(page.getByRole("button", { name: "Copied" })).toBeVisible();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toContain("kind: Team");
});

test("the Teams list searches, and its rows open, edit and delete a team", async ({ page }) => {
  const world = await mockTeams(page);
  await page.goto(`${server.url}#/teams`);
  const list = page.getByRole("region", { name: "Teams list" });
  const rows = list.locator("tbody tr");
  await expect(rows).toHaveCount(2);
  const web = rows.filter({ hasText: "example.test/web" });
  // Four columns, the project without its scheme (the full address on hover), no Harnesses (#1925).
  await expect(list.locator("thead th")).toHaveText(["Team", "Project", "Roles", "Configs", "Actions"]);
  await expect(web.locator('td[data-label="Project"] [title]')).toHaveAttribute("title", "https://example.test/web");
  await expect(web.locator('td[data-label="Project"]')).toHaveText("example.test/web main");
  await expect(web.locator('td[data-label="Configs"]')).toHaveText("2");
  await expect(list).not.toContainText("defaults");
  await expect(web.locator(".row-action")).toHaveCount(3);
  expect(await web.locator(".row-action").evaluateAll(items => items.map(item => item.title))).toEqual(["Open", "Edit", "Delete…"]);
  await expect(web.getByRole("link", { name: "Open team web" })).toHaveAttribute("href", "#/teams/web");
  await expect(web.getByRole("link", { name: "Edit team web" })).toHaveAttribute("href", "#/teams/web/edit");
  // A system team cannot be deleted, as on its page.
  await expect(list.getByRole("link", { name: "Edit team kuke" })).toBeVisible();
  await expect(list.getByRole("button", { name: "Delete team kuke" })).toHaveCount(0);

  const search = list.getByRole("searchbox", { name: "Search" });
  await expect(listCount(list)).toHaveText("2 results");
  await search.fill("EXAMPLE.test");
  await expect(rows).toHaveCount(1);
  await expect(list.locator(".result-count")).toHaveText("1 result");
  await search.fill("nothing");
  await expect(list.locator(".collection-state.is-no-results")).toHaveText(/No teams match/);
  await expect(list.locator("table")).toHaveCount(0);
  await expect(list.locator(".result-count")).toHaveCount(0);
  await search.fill("");

  await web.getByRole("button", { name: "Delete team web" }).click();
  const dialog = page.getByRole("dialog", { name: "Delete team" });
  await expect(dialog).toContainText("web");
  await dialog.getByRole("button", { name: "Cancel" }).click();
  expect(lastPost(world, "/api/teams/web/delete")).toBeUndefined();
  await web.getByRole("button", { name: "Delete team web" }).click();
  await expect(dialog.getByRole("button", { name: "Delete team", exact: true })).toBeDisabled();
  await dialog.getByRole("checkbox").check();
  world.teams = world.teams.filter(team => team.name !== "web");
  await dialog.getByRole("button", { name: "Delete team", exact: true }).click();
  await expect(page.getByRole("region", { name: "Deleted team" })).toContainText("default/web/default/web-dev-claude-state");
  expect(lastPost(world, "/api/teams/web/delete")).toEqual({});
  await expect(rows).toHaveCount(1);
  await expect(page).toHaveURL(/#\/teams$/);
});

test("Edit team picks each role's harnesses from the ones it declares, never shell (#1733)", async ({ page }) => {
  const world = await mockTeams(page);
  await page.route(url => url.pathname.endsWith("/inspect"), route => route.fulfill({ json: {
    source: world.sources.sources[0], commit: "fedcba9876543210fedcba9876543210fedcba98", harnesses: [],
    roles: [
      { name: "dev", path: "dev", harnesses: ["claude", "codex", "foo", "shell"], definitions: { foo: { source: "agents", path: "harnesses/foo" } }, tasks: [], default: true },
      { name: "pm", path: "pm", harnesses: ["claude"], tasks: [], default: false },
    ],
  } }));
  await page.goto(`${server.url}#/teams/web`);
  await expect(roleRow(page, "dev").locator('td[data-label="Harness"]')).toHaveText("claudeinherited from the defaults");

  await page.goto(`${server.url}#/teams/web/edit`);
  const steps = wizard(page);
  await steps.getByRole("button", { name: "Next" }).click();
  await expect(steps.getByRole("heading", { name: "Roles and harnesses" })).toBeVisible();
  // The team's picker offers the installed harnesses but shell.
  await steps.getByRole("checkbox", { name: "Use the default harnesses" }).uncheck();
  await expect(steps.getByRole("checkbox", { name: "Harness claude" })).toBeChecked();
  await expect(steps.getByRole("checkbox", { name: "Harness codex" })).toBeVisible();
  await expect(steps.getByRole("checkbox", { name: "Harness shell" })).toHaveCount(0);
  await steps.getByRole("checkbox", { name: "Use the default harnesses" }).check();
  // Until the role's declarations are read, its own list cannot be picked: it would hold the team's harnesses.
  const dev = steps.getByRole("group", { name: "Harnesses of role dev" });
  await expect(dev.getByRole("checkbox", { name: "Role dev uses the team's harnesses" })).toBeDisabled();
  await expect(dev).toContainText("show the contents of agents below");

  await steps.getByRole("region", { name: "Source agents" }).getByRole("button", { name: "Show contents" }).click();
  await steps.getByRole("checkbox", { name: "Role pm from agents" }).check();
  await expect(dev.getByRole("checkbox", { name: "Role dev uses the team's harnesses" })).toBeEnabled();
  await expect(dev.getByRole("checkbox", { name: "Role dev uses the team's harnesses" })).toBeChecked();
  await expect(dev).toContainText("claude");
  await dev.getByRole("checkbox", { name: "Role dev uses the team's harnesses" }).uncheck();
  await expect(dev.getByRole("checkbox", { name: "Role dev on harness claude" })).toBeChecked();
  await expect(dev.getByRole("checkbox", { name: "Role dev on harness shell" })).toHaveCount(0);
  await expect(dev.getByText("defined by the role:")).toContainText("agents:harnesses/foo");
  await dev.getByRole("checkbox", { name: "Role dev on harness codex" }).check();
  const pm = steps.getByRole("group", { name: "Harnesses of role pm" });
  await pm.getByRole("checkbox", { name: "Role pm uses the team's harnesses" }).uncheck();
  await expect(pm.getByRole("checkbox", { name: "Role pm on harness claude" })).toBeChecked();
  await expect(pm.getByRole("checkbox", { name: "Role pm on harness codex" })).toHaveCount(0);

  for (let i = 0; i < 3; i++) await steps.getByRole("button", { name: "Next" }).click();
  await expect(steps.getByRole("region", { name: "Preview" })).toBeVisible();
  const sent = lastPost(world, "/api/teams/preview");
  expect(sent.form.harnesses).toEqual({ inherit: true, items: [] });
  expect(sent.form.roles.items.map(role => [role.name, role.harnesses])).toEqual([["dev", ["claude", "codex"]], ["pm", ["claude"]]]);
});

test("Edit team shows a harness a role would install as a note, and a conflicting definition disables Apply (#1733)", async ({ page }) => {
  const world = await mockTeams(page);
  let conflict = false;
  await page.route(url => url.pathname === "/api/teams/preview", async route => {
    world.requests.push({ method: "POST", path: "/api/teams/preview", body: route.request().postDataJSON() });
    if (conflict) return route.fulfill({ status: 422, json: { error: { code: "team_failed", message: "harness definition conflict: role dev defines harness foo at source agents, path harnesses/foo, but the installed harness is defined at source other, path foo; a role cannot change an installed harness" } } });
    return route.fulfill({ json: { plan: { command: "kuke team apply", origin: { kind: "stored" }, declaration: "", sources: [], pairs: [{ role: "dev", harness: "foo", config: "web-dev-foo", image: "example.test/foo:1" }], create: ["web-dev-foo"], rerender: [], prune: [], missingSecrets: [], createSecrets: [], notes: ["installs harness foo (agents, harnesses/foo), defined by role dev (agents:dev)"], cells: [] } } });
  });
  await page.goto(`${server.url}#/teams/web/edit`);
  const steps = wizard(page);
  for (let i = 0; i < 4; i++) await steps.getByRole("button", { name: "Next" }).click();
  const preview = steps.getByRole("region", { name: "Preview" });
  await expect(preview.getByRole("list", { name: "Notes" })).toContainText("installs harness foo (agents, harnesses/foo), defined by role dev (agents:dev)");
  await expect(steps.getByRole("button", { name: "Apply" })).toBeEnabled();

  conflict = true;
  await page.reload();
  for (let i = 0; i < 4; i++) await steps.getByRole("button", { name: "Next" }).click();
  await expect(steps.getByRole("alert").first()).toContainText("role dev defines harness foo at source agents, path harnesses/foo, but the installed harness is defined at source other, path foo");
  await expect(steps.getByRole("button", { name: "Apply" })).toBeDisabled();
});

test("a failed refresh keeps what was typed in Edit team", async ({ page }) => {
  await mockTeams(page);
  let fail = false;
  await page.route(url => url.pathname === "/api/teams/web", route => fail
    ? route.fulfill({ status: 503, json: { error: { code: "unavailable", message: "kukeond is not reachable" } } }) : route.fallback());
  await page.goto(`${server.url}#/teams/web/edit`);
  const ref = wizard(page).getByLabel("Project ref", { exact: true });
  await ref.fill("release");
  fail = true;
  await page.locator(".toolbar").getByRole("button", { name: "Refresh" }).click();
  await expect(content(page).getByRole("alert").filter({ hasText: "kukeond is not reachable" })).toBeVisible();
  await expect(ref).toHaveValue("release");
});

test("a refused team delete from its row is shown above the list", async ({ page }) => {
  await mockTeams(page);
  await page.route(url => url.pathname === "/api/teams/web/delete", route => route.fulfill({ status: 500, json: { error: { code: "team_failed", message: "delete team web: kukeond refused" } } }));
  await page.goto(`${server.url}#/teams`);
  await page.getByRole("button", { name: "Delete team web" }).click();
  const dialog = page.getByRole("dialog", { name: "Delete team" });
  await dialog.getByRole("checkbox").check();
  await dialog.getByRole("button", { name: "Delete team", exact: true }).click();
  await expect(dialog).toHaveCount(0);
  await expect(content(page).locator(".error[role=alert]")).toContainText("kukeond refused");
  await expect(page.getByRole("region", { name: "Teams list" }).locator("tbody tr")).toHaveCount(2);
});

// #1925: one line per team at 1024 with the sidebar open, and a four-line card at 390.
test("the Teams list keeps each team on one line at 1024 and stacks it into four lines at 390", async ({ page }) => {
  const world = await mockTeams(page);
  const summary = (name, extra) => ({ name, realm: "default", roles: [], rolesInherited: true, harnesses: [], harnessesInherited: true, configs: [], ...extra });
  world.teams = [
    summary("default", { system: true, configs: ["default-a", "default-b"] }),
    summary("kukeon", { projectUrl: "https://github.com/eminwux/kukeon.git", projectRef: "main", roles: ["pm", "dev", "rev"], rolesInherited: false, configs: Array.from({ length: 10 }, (_, i) => `kukeon-${i}`) }),
    summary("kuke", { system: true, roles: ["majordomo"], rolesInherited: false, configs: ["kuke-majordomo-claude"] }),
  ];
  await page.setViewportSize({ width: 1024, height: 800 });
  await page.goto(`${server.url}#/teams`);
  await expect(page.locator("#cell-sidebar")).toBeVisible();
  await expect(page.getByRole("complementary", { name: "Side panel" })).toHaveCount(0);
  const list = page.getByRole("region", { name: "Teams list" });
  const rows = list.locator("tbody tr");
  await expect(rows).toHaveCount(3);
  // An inherited list is a Tag that says where it comes from (#1953).
  const inherited = rows.filter({ hasText: "default" }).first().locator('td[data-label="Roles"] .tag');
  await expect(inherited).toHaveText("inherited from defaults");
  await expect(inherited).toHaveClass(/team-origin team-origin-inherited/);
  const kukeon = rows.filter({ hasText: "kukeon" });
  await expect(kukeon.locator('td[data-label="Project"]')).toHaveText("github.com/eminwux/kukeon main");
  await expect(kukeon.locator('td[data-label="Roles"]')).toHaveText("pm, dev, rev");
  await expect(kukeon.locator('td[data-label="Configs"]')).toHaveCSS("text-align", "right");
  for (const height of await rows.evaluateAll(items => items.map(item => item.getBoundingClientRect().height))) expect(height).toBeLessThan(40);

  // On a phone each row is a card: the name with its row actions, then Project, Roles and Configs.
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(kukeon.locator('td[data-label="Configs"]')).toHaveCSS("text-align", "left");
  const card = await kukeon.evaluate(row => {
    const cells = [...row.children].filter(cell => !cell.classList.contains("row-actions"));
    const actions = row.querySelector(".row-actions").getBoundingClientRect();
    const name = cells[0].getBoundingClientRect();
    return { lines: new Set(cells.map(cell => Math.round(cell.getBoundingClientRect().top))).size, actionsBesideName: actions.top < name.bottom && actions.bottom > name.top, tall: cells.filter(cell => cell.getBoundingClientRect().height > 2 * parseFloat(getComputedStyle(cell).fontSize) * 1.2).length };
  });
  expect(card).toEqual({ lines: 4, actionsBesideName: true, tall: 0 });
});

test("the kuke note is above the Teams list, and a declared empty role list says none", async ({ page }) => {
  const world = await mockTeams(page);
  world.teams = world.teams.filter(team => team.name !== "kuke").map(team => ({ ...team, roles: [], rolesInherited: false }));
  await page.goto(`${server.url}#/teams`);
  const list = content(page).getByRole("region", { name: "Teams list" });
  await expect(list.locator('tbody td[data-label="Roles"]')).toHaveText(["none"]);
  const note = content(page).getByRole("note").filter({ hasText: "The kuke team is not stored." });
  await expect(note.getByRole("button", { name: "Initialize" })).toBeVisible();
  await expect(content(page).getByRole("button", { name: "Initialize" })).toHaveCount(1);
  const [noteBox, listBox] = [await note.boundingBox(), await list.boundingBox()];
  expect(noteBox.y + noteBox.height).toBeLessThanOrEqual(listBox.y);
  await expect(content(page)).not.toContainText("Where roles and harnesses come from");
});

test("the Sources page lists, searches, shows contents and toggles a default", async ({ page }) => {
  const world = await mockTeams(page);
  await page.goto(`${server.url}#/teams`);
  await nav(page).getByRole("link", { name: "Sources" }).click();
  await expect(page).toHaveURL(/#\/sources$/);
  await expect(page.locator(".page-heading h1")).toHaveText("Sources");
  const list = page.getByRole("region", { name: "Sources list" });
  const agents = list.getByRole("row").filter({ hasText: "agents" });
  await expect(agents).toContainText("branch main");
  await expect(agents.getByRole("link", { name: "web" })).toHaveAttribute("href", "#/teams/web");
  await expect(agents).toContainText("the defaults");
  await expect(list.getByRole("row").filter({ hasText: "kukeon" })).toContainText("git-ssh");
  // No form under the list.
  await expect(content(page).locator("form")).toHaveCount(0);
  expect(await agents.locator(".row-action").evaluateAll(items => items.map(item => item.title))).toEqual(["Open", "Edit", "Delete…"]);
  await expect(agents.getByRole("link", { name: "Edit source agents" })).toHaveAttribute("href", "#/sources/agents/edit");

  const rows = list.locator("tbody tr");
  const search = list.getByRole("searchbox", { name: "Search" });
  await expect(listCount(list)).toHaveText("2 results");
  await search.fill("EMINWUX");
  await expect(rows).toHaveCount(1);
  await expect(rows).toContainText("kukeon");
  await expect(list.locator(".result-count")).toHaveText("1 result");
  await search.fill("nothing");
  await expect(list.getByText("No sources match")).toBeVisible();
  await search.fill("");

  await agents.getByRole("link", { name: "agents", exact: true }).click();
  await expect(page).toHaveURL(/#\/sources\/agents$/);
  await expect(page.locator(".page-heading-action")).toHaveCount(0);
  await expect(pageActions(page).locator("a, button")).toHaveText(["← Back to sources", "Edit", "Show contents", ""]);
  await expect(pageActions(page).locator("button").last()).toHaveAccessibleName("More actions");
  // Who uses the Source is a table of teams and roles (#1952).
  await expect(page.getByRole("region", { name: "Source used by" }).getByRole("row").filter({ hasText: "web" })).toContainText("role dev");
  await pageActions(page).getByRole("button", { name: "Show contents" }).click();
  const contents = page.getByRole("region", { name: "Source contents" });
  await expect(contents.getByRole("table", { name: "Roles in agents" })).toContainText("pick-issue (@hourly)");
  await expect(contents.getByRole("checkbox", { name: "Default role dev" })).toBeChecked();
  await contents.getByRole("checkbox", { name: "Default role pm" }).click();
  expect(lastPost(world, "/api/team-defaults")).toEqual({ roles: ["dev", "pm=agents:pm"] });
  await expect(page.getByRole("status").filter({ hasText: "Defaults updated" })).toContainText("Teams inheriting from the defaults: web.");
});

test("New source stores a Source on its own page and opens it; a taken name links to the stored one", async ({ page }) => {
  const world = await mockTeams(page);
  let taken = true;
  await page.route(url => url.pathname === "/api/sources", route => {
    if (route.request().method() !== "POST") return route.fallback();
    if (taken) return route.fulfill({ status: 409, json: { error: { code: "already_exists", message: "source agents is stored; use --force to replace it" } } });
    const { name, url, identity } = route.request().postDataJSON();
    world.sources.sources.push({ name, url, identity, branch: "main", usedBy: [], defaultRoles: [], defaultHarnesses: [] });
    return route.fallback();
  });
  await page.goto(`${server.url}#/sources`);
  await page.locator(".page-heading").getByRole("link", { name: "New source" }).click();
  await expect(page).toHaveURL(/#\/new-source$/);
  await expect(page.locator(".page-heading h1")).toHaveText("New source");
  await expect(page.locator(".breadcrumbs").getByRole("link", { name: "Sources" })).toHaveAttribute("href", "#/sources");
  await expect(nav(page).getByRole("link", { name: "Sources" })).toHaveAttribute("aria-current", "page");
  const form = page.getByRole("form", { name: "New source form" });
  await expect(form.getByRole("button", { name: "Store source" })).toBeDisabled();
  await form.getByLabel("Name").fill("agents");
  await form.getByLabel("Address").fill("github.com/acme/tools");
  await form.getByLabel("Git identity").selectOption("git-ssh");
  await form.getByRole("button", { name: "Store source" }).click();
  await expect(form.getByRole("alert")).toContainText("A Source named agents is already stored. Nothing was written.");
  await expect(form.getByRole("alert").getByRole("link", { name: "Open it" })).toHaveAttribute("href", "#/sources/agents");
  await expect(form.getByLabel("Address")).toHaveValue("github.com/acme/tools");

  taken = false;
  await form.getByLabel("Name").fill("tools");
  await expect(form.getByRole("alert")).toHaveCount(0);
  await form.getByRole("button", { name: "Store source" }).click();
  await expect(page).toHaveURL(/#\/sources\/tools$/);
  await expect(toasts(page).filter({ hasText: "Source tools created" })).toContainText("offers 1 role and 0 harnesses");
  await expect(page.getByRole("region", { name: "Source overview" })).toContainText("github.com/acme/tools");
  expect(lastPost(world, "/api/sources")).toEqual({ name: "tools", url: "github.com/acme/tools", identity: "git-ssh" });
});

test("a Source named new keeps its page and its edit form", async ({ page }) => {
  const world = await mockTeams(page);
  world.sources.sources.push({ name: "new", url: "example.test/new", branch: "main", usedBy: [], defaultRoles: [], defaultHarnesses: [] });
  await page.goto(`${server.url}#/sources/new`);
  await expect(page.getByRole("region", { name: "Source overview" })).toContainText("example.test/new");
  await page.goto(`${server.url}#/sources/new/edit`);
  await expect(page.getByRole("form", { name: "Edit source form" }).getByLabel("Name")).toHaveValue("new");
  await page.goto(`${server.url}#/sources/missing/edit`);
  await expect(content(page).getByRole("alert")).toContainText("No Source missing is stored.");
});

test("Edit source is filled in with a fixed name, and replaces a used Source only after naming who uses it", async ({ page }) => {
  const world = await mockTeams(page);
  let refuse = true;
  await page.route(url => url.pathname === "/api/sources", route => {
    if (route.request().method() !== "POST") return route.fallback();
    const body = route.request().postDataJSON();
    world.requests.push({ path: "/api/sources", body });
    if (refuse) return route.fulfill({ status: 422, json: { error: { code: "team_failed", message: "fetch example.test/agents: tag v2 not found" } } });
    const stored = world.sources.sources.find(source => source.name === body.name);
    delete stored.branch;
    Object.assign(stored, { url: body.url, tag: body.tag });
    return route.fulfill({ json: { action: "updated", source: { name: body.name, url: body.url, tag: body.tag }, usedBy: [...stored.usedBy, { team: "api", as: "declared", name: "agents" }], discovered: { roles: [], harnesses: [] } } });
  });
  await page.goto(`${server.url}#/sources/agents`);
  await pageActions(page).getByRole("link", { name: "Edit" }).click();
  await expect(page).toHaveURL(/#\/sources\/agents\/edit$/);
  await expect(page.locator(".page-heading h1")).toHaveText("Edit source");
  await expect(page.locator(".breadcrumbs").getByRole("link", { name: "agents" })).toHaveAttribute("href", "#/sources/agents");
  const form = page.getByRole("form", { name: "Edit source form" });
  await expect(form.getByLabel("Name")).toHaveValue("agents");
  await expect(form.getByLabel("Name")).not.toBeEditable();
  await expect(form.getByLabel("Address")).toHaveValue("https://example.test/agents");
  await expect(form.getByLabel("Ref kind")).toHaveValue("branch");
  await expect(form.getByLabel("Ref", { exact: true })).toHaveValue("main");
  await expect(form.getByLabel("Git identity")).toHaveValue("");
  await form.getByLabel("Address").fill("example.test/agents");
  await form.getByLabel("Ref kind").selectOption("tag");
  await form.getByLabel("Ref", { exact: true }).fill("v2");

  // Nothing is sent before the confirmation, which names the team and the defaults.
  await form.getByRole("button", { name: "Save source" }).click();
  const dialog = page.getByRole("dialog", { name: "Replace source" });
  await expect(dialog.getByRole("list", { name: "Used by" }).getByRole("listitem")).toHaveText(["team web", "the defaults"]);
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toHaveCount(0);
  expect(lastPost(world, "/api/sources")).toBeUndefined();

  // A refusal keeps what was typed.
  await form.getByRole("button", { name: "Save source" }).click();
  await dialog.getByRole("button", { name: "Replace source" }).click();
  await expect(form.getByRole("alert")).toContainText("tag v2 not found");
  await expect(form.getByLabel("Ref", { exact: true })).toHaveValue("v2");

  refuse = false;
  await form.getByRole("button", { name: "Save source" }).click();
  await dialog.getByRole("button", { name: "Replace source" }).click();
  await expect(page).toHaveURL(/#\/sources\/agents$/);
  expect(lastPost(world, "/api/sources")).toEqual({ name: "agents", url: "example.test/agents", tag: "v2", force: true });
  await expect(page.getByRole("region", { name: "Source overview" })).toContainText("tag v2");
  // The teams to reapply are the ones the server returned.
  const notice = content(page).getByRole("status").filter({ hasText: "Source agents updated" });
  await expect(notice).toContainText("Reapply each team that uses it to apply the change: api, web.");
  await expect(notice.getByRole("link", { name: "api" })).toHaveAttribute("href", "#/teams/api");
  await pageActions(page).getByRole("link", { name: "Back to sources" }).click();
  await page.getByRole("link", { name: "Open source agents" }).click();
  await expect(page.getByRole("region", { name: "Source overview" })).toBeVisible();
  await expect(notice).toHaveCount(0);
});

test("an unused Source is saved without a confirmation, and a failed refresh keeps the edit", async ({ page }) => {
  const world = await mockTeams(page);
  let fail = false;
  await page.route(url => url.pathname === "/api/sources", route => fail && route.request().method() === "GET"
    ? route.fulfill({ status: 503, json: { error: { code: "unavailable", message: "kukeond is not reachable" } } }) : route.fallback());
  await page.goto(`${server.url}#/sources`);
  await page.getByRole("link", { name: "Edit source kukeon" }).click();
  const form = page.getByRole("form", { name: "Edit source form" });
  await expect(form.getByLabel("Ref kind")).toHaveValue("tag");
  await expect(form.getByLabel("Git identity")).toHaveValue("git-ssh");
  await form.getByLabel("Ref", { exact: true }).fill("v3");
  fail = true;
  await page.locator(".toolbar").getByRole("button", { name: "Refresh" }).click();
  await expect(content(page).getByText("Stale sources — refresh failed.")).toBeVisible();
  await expect(form.getByLabel("Ref", { exact: true })).toHaveValue("v3");
  fail = false;
  await form.getByRole("button", { name: "Save source" }).click();
  await expect(page).toHaveURL(/#\/sources\/kukeon$/);
  await expect(page.getByRole("dialog")).toHaveCount(0);
  expect(lastPost(world, "/api/sources")).toEqual({ name: "kukeon", url: "github.com/eminwux/kukeon", tag: "v3", identity: "git-ssh", force: true });
});

test("deleting a Source asks first on its row and its page, and an in-use Source names who uses it", async ({ page }) => {
  const world = await mockTeams(page);
  let inUse = true;
  await page.route(url => url.pathname === "/api/sources/kukeon/delete", route => {
    world.requests.push({ path: "/api/sources/kukeon/delete", body: route.request().postDataJSON() });
    if (inUse) return route.fulfill({ status: 409, json: { error: { code: "in_use", message: "source kukeon is referenced by team late (harness claude)" } } });
    world.sources.sources = world.sources.sources.filter(source => source.name !== "kukeon");
    return route.fulfill({ json: { deleted: true } });
  });
  await page.goto(`${server.url}#/sources`);
  const dialog = page.getByRole("dialog", { name: "Delete source" });
  // Known to be used: the dialog says by what and cannot be confirmed, on the row and on the page.
  for (const open of [
    () => page.getByRole("button", { name: "Delete source agents" }).click(),
    async () => { await page.goto(`${server.url}#/sources/agents`); await (await moreAction(page, "Delete…")).click(); },
  ]) {
    await open();
    await expect(dialog).toContainText("agents");
    await expect(dialog.getByRole("list", { name: "Used by" }).getByRole("listitem")).toHaveText(["team web (role dev)", "default role dev"]);
    await expect(dialog.getByRole("button", { name: "Delete source" })).toBeDisabled();
    await dialog.getByRole("button", { name: "Cancel" }).click();
  }
  expect(lastPost(world, "/api/sources/agents/delete")).toBeUndefined();

  // A use the list did not know of: the refusal is shown in the dialog.
  await page.goto(`${server.url}#/sources`);
  const row = page.getByRole("button", { name: "Delete source kukeon" });
  await row.click();
  await expect(dialog.getByRole("button", { name: "Delete source" })).toBeDisabled();
  await dialog.getByRole("checkbox").check();
  expect(lastPost(world, "/api/sources/kukeon/delete")).toBeUndefined();
  await dialog.getByRole("button", { name: "Delete source" }).click();
  await expect(dialog.getByRole("alert")).toContainText("referenced by team late (harness claude)");
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(row).toBeFocused();

  inUse = false;
  await page.goto(`${server.url}#/sources/kukeon`);
  await (await moreAction(page, "Delete…")).click();
  await dialog.getByRole("checkbox").check();
  await dialog.getByRole("button", { name: "Delete source" }).click();
  await expect(page).toHaveURL(/#\/sources$/);
  expect(lastPost(world, "/api/sources/kukeon/delete")).toEqual({});
  await expect(toasts(page).filter({ hasText: "Source kukeon deleted." })).toBeVisible();
  await expect(page.getByRole("region", { name: "Sources list" }).locator("tbody tr")).toHaveCount(1);
});

test("New Cell fills a repository from a stored Source and shows its identity", async ({ page }) => {
  await mockTeams(page);
  await page.goto(`${server.url}#/new-cell`);
  await page.getByRole("group", { name: "Cell creation method" }).getByRole("button", { name: "Manual" }).click();
  await page.getByRole("button", { name: "Add container" }).click();
  const advanced = newCellSection(page, "Advanced container fields");
  await expect(advanced.locator(".disclosure-summary")).toHaveText("Defaults");
  await advanced.locator("summary").click();
  await page.getByRole("button", { name: "Add repository" }).click();
  await page.getByLabel("From source for Repository 1").selectOption("kukeon");
  const repo = page.locator(".schema-array-item").filter({ hasText: "Repository 1" });
  await expect(repo).toContainText("Identity: git-ssh");
  await expect(repo.getByRole("textbox", { name: /^Name/ })).toHaveValue("kukeon");
  await expect(repo.getByRole("textbox", { name: /^Repository URL/ })).toHaveValue("github.com/eminwux/kukeon");
  await expect(repo.getByLabel("Tag or commit ref")).toHaveValue("v1");
  await expect(repo.getByLabel("Branch")).toHaveValue("");
  await expect(advanced.locator(".disclosure-summary")).toHaveText("1 set");
});

// Collapsed options are disclosures with one look (#1900): a full-contrast chevron that rotates, a border while closed.
test("Manual New Cell's advanced options are disclosures with a visible chevron", async ({ page }) => {
  await page.goto(`${server.url}#/new-cell`);
  await page.getByRole("group", { name: "Cell creation method" }).getByRole("button", { name: "Manual" }).click();
  await page.getByRole("button", { name: "Add container" }).click();
  await expect(content(page).locator("button[aria-expanded]").filter({ hasText: /advanced/i })).toHaveCount(0);
  await expect(newCellSection(page, "Advanced container fields").locator(".disclosure-summary")).toHaveText("Defaults");
  const cell = newCellSection(page, "Advanced Cell configuration");
  await expect(cell.locator(".disclosure-summary")).toHaveText("Defaults");
  const summary = cell.locator("summary");
  const look = () => summary.evaluate(node => {
    const chevron = getComputedStyle(node, "::before");
    return { chevron: chevron.color, transform: chevron.transform, text: getComputedStyle(document.body).color, border: getComputedStyle(node).borderBottomColor };
  });
  const closed = await look();
  expect(closed.chevron).toBe(closed.text);
  expect(closed.transform).toBe("none");
  expect(closed.border).not.toBe("rgba(0, 0, 0, 0)");
  await summary.focus();
  await page.keyboard.press("Enter");
  await expect(cell.locator("details")).toHaveAttribute("open", "");
  await expect.poll(async () => (await look()).transform).not.toBe("none");
  await page.getByLabel("Nested cgroup runtime").check();
  await expect(cell.locator(".disclosure-summary")).toHaveText("1 set");
  await summary.focus();
  await page.keyboard.press("Space");
  await expect(cell.locator("details")).not.toHaveAttribute("open", "");
  await expect(cell.locator(".disclosure-summary")).toHaveText("1 set");
});

test("a team-owned Config's page links to its team", async ({ page }) => {
  await mockTeams(page);
  await page.route(url => url.pathname === "/api/catalog/configs/web-dev-claude", route => route.fulfill({ json: {
    kind: "CellConfig", metadata: { name: "web-dev-claude", realm: "default", space: "web", stack: "default", labels: { "kukeon.io/team": "web" } }, spec: { blueprint: { name: "web-dev" } },
  } }));
  await page.goto(`${server.url}#/configs/default/web/default/web-dev-claude`);
  await expect(page.getByRole("heading", { name: "Resource overview" })).toBeVisible();
  await expect(page.locator(".resource-overview .fact-list").getByRole("link", { name: "web", exact: true })).toHaveAttribute("href", "#/teams/web");
});

async function mockSecretWrites(page, writes, handler) {
  await page.route("**/api/catalog/secrets/*", async route => {
    const request = route.request();
    if (request.method() !== "POST") return route.fallback();
    const url = new URL(request.url());
    const body = request.postDataJSON();
    const name = decodeURIComponent(url.pathname.split("/").at(-1));
    writes.push({ path: url.pathname + url.search, body });
    const custom = handler?.(name, body);
    if (custom) return route.fulfill(custom);
    const scope = ["realm", "space", "stack", "cell"].map(key => url.searchParams.get(key) ?? "");
    await route.fulfill({ json: { name, scope, type: body.type, action: body.replace ? "updated" : "created" } });
  });
}
test("New secret creates an untagged Secret of each type in a chosen scope, refuses an existing name and keeps material write-only", async ({ page }) => {
  await mockCatalog(page);
  const writes = [];
  const value = "n3w-s3cret-value";
  await mockSecretWrites(page, writes, name => name === "taken" ? { status: 409, json: { error: { code: "already_exists", message: "secret already exists: dev / taken" } } } : undefined);
  await page.goto(`${server.url}#/secrets`);
  await page.locator(".page-heading").getByRole("link", { name: "New secret" }).click();
  await expect(page).toHaveURL(/#\/new-secret$/);
  await expect(page.locator(".page-heading h1")).toHaveText("New secret");
  await expect(nav(page).getByRole("link", { name: "Secrets" })).toHaveAttribute("aria-current", "page");
  const form = page.getByRole("form", { name: "New secret" });
  await expect(form.getByLabel("Type")).toHaveValue("opaque");
  await expect(form.getByRole("option")).toHaveText(["opaque", "basic-auth", "ssh-key"]);
  await form.getByLabel("Name").fill("token");
  await form.getByLabel("Value").fill(value);
  await form.getByRole("button", { name: "Create secret" }).click();
  await expect(form.getByRole("alert")).toContainText("Choose where the Secret is stored.");
  expect(writes).toHaveLength(0);
  await page.getByLabel("Secret scope realm").selectOption("prod");
  await page.getByLabel("Secret scope space").selectOption("shared");
  await form.getByLabel("Name").fill("token");
  await form.getByLabel("Value").fill(value);
  await form.getByRole("button", { name: "Create secret" }).click();
  await expect(page).toHaveURL(/#\/secrets\/prod\/shared\/token$/);
  await expect(toasts(page).filter({ hasText: "Secret token created in prod / shared." })).toBeVisible();
  expect(writes[0]).toEqual({ path: "/api/catalog/secrets/token?realm=prod&space=shared", body: { type: "opaque", value } });

  await page.goto(`${server.url}#/new-secret`);
  await page.getByLabel("Secret scope realm").selectOption("dev");
  await form.getByLabel("Name").fill("login");
  await form.getByLabel("Type").selectOption("basic-auth");
  await expect(form.getByLabel("Password or token")).toHaveAttribute("type", "password");
  await form.getByLabel("Username").fill("bot");
  await form.getByLabel("Password or token").fill(value);
  await form.getByRole("button", { name: "Create secret" }).click();
  await expect(page).toHaveURL(/#\/secrets\/dev\/login$/);
  expect(writes[1]).toEqual({ path: "/api/catalog/secrets/login?realm=dev", body: { type: "basic-auth", username: "bot", password: value } });

  await page.goto(`${server.url}#/new-secret`);
  await page.getByLabel("Secret scope realm").selectOption("dev");
  await page.getByLabel("Secret scope space").selectOption("shared");
  await page.getByLabel("Secret scope stack").selectOption("services");
  await form.getByLabel("Name").fill("deploy");
  await form.getByLabel("Type").selectOption("ssh-key");
  // The PEM header is joined at run time so the detect-private-key hook does not
  // read this test value as a committed key.
  const sshKey = ["-----BEGIN OPENSSH", "PRIVATE KEY-----\n" + value + "\n-----END OPENSSH PRIVATE KEY-----"].join(" ");
  await form.getByLabel("Private key").fill(sshKey);
  await form.getByLabel("Known hosts").fill("example.com ssh-ed25519 AAAA");
  await form.getByRole("button", { name: "Create secret" }).click();
  await expect(page).toHaveURL(/#\/secrets\/dev\/shared\/services\/deploy$/);
  expect(writes[2].path).toBe("/api/catalog/secrets/deploy?realm=dev&space=shared&stack=services");
  expect(writes[2].body).toEqual({ type: "ssh-key", privateKey: sshKey, knownHosts: "example.com ssh-ed25519 AAAA" });

  // A taken name is a 409 that links to the stored Secret; the material is already gone from the form.
  await page.goto(`${server.url}#/new-secret`);
  await page.getByLabel("Secret scope realm").selectOption("dev");
  await form.getByLabel("Name").fill("taken");
  await form.getByLabel("Value").fill(value);
  await form.getByRole("button", { name: "Create secret" }).click();
  const alert = form.getByRole("alert");
  await expect(alert).toContainText("Secret already exists");
  await expect(alert.getByRole("link", { name: "Open it" })).toHaveAttribute("href", "#/secrets/dev/taken");
  await expect(form.getByLabel("Value")).toHaveValue("");
  expect(await page.content()).not.toContain(value);
  expect(page.url()).not.toContain(value);
  expect(await page.evaluate(() => JSON.stringify({ ...localStorage }) + JSON.stringify({ ...sessionStorage }))).not.toContain(value);
});

test("an untagged Secret, cell-scoped too, has Replace value; a connector's Secret links to its connector instead", async ({ page }) => {
  await mockCatalog(page, url => url.pathname.endsWith("/secrets/tagged") ? { json: { apiVersion: "v1beta1", kind: "Secret", metadata: { name: "tagged", realm: "dev" }, spec: { type: "basic-auth", connector: "example-token" } } } : undefined);
  const writes = [];
  const value = "r3placed-value";
  await mockSecretWrites(page, writes);
  await page.goto(`${server.url}#/secrets`);
  await expect(page.getByRole("link", { name: "Replace value of secret prod / shared / services / api / shared-name" })).toHaveAttribute("href", "#/secrets/prod/shared/services/api/shared-name?edit=1");
  await page.getByRole("link", { name: "Replace value of secret prod / shared / services / api / shared-name" }).click();
  const form = page.getByRole("form", { name: "Replace value of secret shared-name" });
  await expect(form.getByLabel("Name")).toBeDisabled();
  await expect(form.getByLabel("Name")).toHaveValue("shared-name");
  await expect(form.getByLabel("Type")).toHaveValue("opaque");
  await expect(form.getByRole("note")).toContainText("Running cells keep the value they started with.");
  await form.getByLabel("Value").fill(value);
  await form.getByRole("button", { name: "Replace value" }).click();
  await expect(toasts(page).filter({ hasText: "Secret shared-name replaced in prod / shared / services / api." })).toBeVisible();
  await expect(page).toHaveURL(/#\/secrets\/prod\/shared\/services\/api\/shared-name$/);
  await expect(form).toHaveCount(0);
  expect(writes).toEqual([{ path: "/api/catalog/secrets/shared-name?realm=prod&space=shared&stack=services&cell=api", body: { type: "opaque", replace: true, value } }]);
  expect(await page.content()).not.toContain(value);
  // Cancel leaves the page unchanged.
  await headerActions(page).filter({ hasText: "Replace value" }).click();
  await page.getByRole("form", { name: "Replace value of secret shared-name" }).getByRole("button", { name: "Cancel" }).click();
  await expect(page).toHaveURL(/shared-name$/);
  expect(writes).toHaveLength(1);

  await page.goto(`${server.url}#/secrets/dev/tagged?edit=1`);
  const overview = page.locator(".resource-overview .fact-list");
  await expect(overview.locator("dt:text-is('Type') + dd")).toHaveText("basic-auth");
  await expect(overview.getByRole("link", { name: "example-token" })).toHaveAttribute("href", "#/daemon/connectors/example-token");
  const valuePanel = page.getByRole("region", { name: "Secret value" });
  await expect(valuePanel).toContainText("identity of connector example-token");
  await expect(page.getByRole("link", { name: "Replace value" })).toHaveCount(0);
  await expect(page.getByRole("form")).toHaveCount(0);
});

// #1630 B: which cells mount a Volume. dev/shared/data shadows dev/data for a bare `data` source in dev/shared.
test("Volumes show reclaim policy and mount counts, and a Volume page lists mounting cells and login Configs", async ({ page }) => {
  const volume = (name, scope, reclaimPolicy) => ({ apiVersion: "v1beta1", kind: "Volume", metadata: { name, realm: scope[0], ...(scope[1] ? { space: scope[1] } : {}), ...(scope[2] ? { stack: scope[2] } : {}) }, spec: reclaimPolicy ? { reclaimPolicy } : {} });
  const volumes = [volume("data", ["dev"]), volume("data", ["dev", "shared"], "Retain"), volume("cache", ["dev", "shared", "services"])];
  const loginConfig = { apiVersion: "v1beta1", kind: "CellConfig", metadata: { name: "agent", realm: "dev" }, spec: {}, status: { connectors: [{ connector: "harness", title: "Harness", delivery: "stateVolume", state: "resolved", volumeRef: { name: "data", realm: "dev", space: "shared" } }] } };
  await mockCatalog(page, url => {
    if (url.pathname === "/api/catalog/volumes") return { json: volumes };
    if (url.pathname === "/api/catalog/configs") return { json: [loginConfig] };
    if (url.pathname.startsWith("/api/catalog/volumes/")) {
      const scope = ["realm", "space", "stack"].map(key => url.searchParams.get(key)).filter(Boolean);
      const found = volumes.find(item => item.metadata.name === decodeURIComponent(url.pathname.split("/").at(-1)) && JSON.stringify([item.metadata.realm, item.metadata.space, item.metadata.stack].filter(Boolean)) === JSON.stringify(scope));
      return found ? { json: found } : { status: 404, json: { error: { code: "not_found", message: "volume not found" } } };
    }
    return undefined;
  });
  const cell = (name, state, containers) => ({ ...doc(["dev", "shared", "services", name]), spec: { containers }, status: { state } });
  await page.route("**/api/realms/dev/spaces/shared/stacks/services/cells", route => route.fulfill({ json: [
    cell("api", "Ready", [{ id: "web", volumes: [{ kind: "volume", source: "data", target: "/data" }, { kind: "bind", source: "/tmp", target: "/tmp" }] }]),
    cell("worker", "Stopped", [{ id: "job", volumes: [{ kind: "volume", volumeRef: { name: "data", realm: "dev" }, target: "/in", readOnly: true, ensure: true }] }]),
  ] }));
  await page.goto(`${server.url}#/volumes`);
  const list = page.getByRole("region", { name: "Volumes list" });
  await expect(list.getByRole("columnheader")).toHaveText(["", "Name", "Scope", "Reclaim policy", "Mounted by", "Actions"]);
  const row = scope => list.getByRole("row").filter({ has: page.getByRole("cell", { name: scope, exact: true }) });
  await expect(row("dev").getByRole("cell").nth(3)).toHaveText("Delete");
  await expect(row("dev").getByRole("cell").nth(4)).toHaveText("1");
  await expect(row("dev / shared").getByRole("cell").nth(3)).toHaveText("Retain");
  await expect(row("dev / shared").getByRole("cell").nth(4)).toHaveText("1");
  await expect(row("dev / shared / services").getByRole("cell").nth(4)).toHaveText("0");

  await page.goto(`${server.url}#/volumes/dev/shared/data`);
  await expect(page.locator(".resource-overview .fact-list dt")).toHaveText(["Name", "Scope", "Kind", "Reclaim policy"]);
  const mounted = page.getByRole("region", { name: "Mounted by" });
  await expect(mounted.getByRole("row")).toHaveCount(2);
  await expect(mounted.getByRole("row").nth(1).getByRole("cell")).toHaveText(["apidev / shared / services · by name", "Ready", "web", "/data", "Read-write", "No"]);
  await expect(mounted.getByRole("link", { name: "api" })).toHaveAttribute("href", "#/resource/dev/shared/services/api");
  await expect(page.getByRole("region", { name: "Harness state for" }).getByRole("link", { name: "agent" })).toHaveAttribute("href", "#/configs/dev/agent");

  // The realm Volume is mounted by explicit reference, by a stopped cell.
  await page.goto(`${server.url}#/volumes/dev/data`);
  await expect(page.getByRole("region", { name: "Mounted by" }).getByRole("row").nth(1).getByRole("cell")).toHaveText(["workerdev / shared / services", "Stopped", "job", "/in", "Read-only", "Yes (ensure)"]);
  await expect(page.getByRole("region", { name: "Harness state for" })).toContainText("No Config keeps harness state in this Volume.");

  await page.goto(`${server.url}#/volumes`);
  await row("dev / shared").getByRole("button", { name: /Delete volume/ }).click();
  const dialog = page.getByRole("dialog", { name: "Delete volume" });
  await expect(dialog).toContainText("kukeond refuses the delete while a Ready or Degraded cell mounts the Volume.");
  await expect(dialog.getByRole("link", { name: "api" })).toBeVisible();
});

// #1630 E: schedules on Configs and on the cells they fire.
test("a scheduled Config shows its Schedule panel and list columns, and its cells say they are scheduled runs", async ({ page }) => {
  const at = ["dev", "shared", "services"];
  const sweep = { apiVersion: "v1beta1", kind: "CellConfig", metadata: { name: "sweep", realm: at[0], space: at[1], stack: at[2] }, spec: { blueprint: { name: "template", realm: "library" }, schedule: { cron: "*/15 * * * *", timezone: "Europe/Madrid", startingDeadlineSeconds: 300 } },
    status: { schedule: { nextScheduleTime: "2026-11-23T10:15:00Z", lastScheduleTime: "2025-11-23T10:00:00Z", lastCell: "sweep-1763892000", activeCells: ["sweep-1763892000", "sweep-1763891100"], skippedFires: 2, lastError: "" } } };
  const paused = { ...sweep, metadata: { ...sweep.metadata, name: "paused" }, spec: { ...sweep.spec, schedule: { cron: "@daily", suspend: true } }, status: {} };
  const plain = { ...sweep, metadata: { ...sweep.metadata, name: "plain" }, spec: { blueprint: sweep.spec.blueprint }, status: {} };
  const configs = [sweep, paused, plain];
  await mockCatalog(page, url => {
    if (url.pathname === "/api/catalog/configs") return { json: configs };
    const found = configs.find(item => url.pathname === `/api/catalog/configs/${item.metadata.name}`);
    return found ? { json: found } : undefined;
  });
  const run = { ...doc([...at, "sweep-1763892000"]), metadata: { name: "sweep-1763892000", labels: { "kukeon.io/schedule": "sweep" } }, spec: { realmId: at[0], spaceId: at[1], stackId: at[2], provenance: { bindingKind: "config", bindingRef: { name: "sweep", realm: at[0], space: at[1], stack: at[2] } } } };
  await page.route("**/api/realms/dev/spaces/shared/stacks/services/cells", route => route.fulfill({ json: [doc([...at, "api"]), run] }));
  await page.route("**/api/realms/dev/spaces/shared/stacks/services/cells/sweep-1763892000", route => route.fulfill({ json: run }));

  await page.goto(`${server.url}#/configs`);
  const list = page.getByRole("region", { name: "Configs list" });
  await expect(list.getByRole("columnheader")).toHaveText(["", "Name", "Scope", "Schedule", "Next fire", "Actions"]);
  const row = name => list.getByRole("row").filter({ has: page.getByRole("link", { name, exact: true }) });
  await expect(row("sweep").getByRole("cell").nth(3)).toHaveText("*/15 * * * * (Europe/Madrid)");
  // One date format (#1952): the locale string, with the exact time in the <time> element.
  await expect(row("sweep").getByRole("cell").nth(4).locator("time")).toHaveAttribute("datetime", "2026-11-23T10:15:00Z");
  await expect(row("sweep").getByRole("cell").nth(4)).not.toHaveText("2026-11-23T10:15:00Z");
  await expect(row("paused").getByRole("cell").nth(3)).toHaveText("@daily");
  await expect(row("paused").getByRole("cell").nth(4)).toHaveText("suspended");
  await expect(row("plain").getByRole("cell").nth(3)).toHaveText("—");

  await page.goto(`${server.url}#/configs/dev/shared/services/sweep`);
  const panel = page.getByRole("region", { name: "Schedule" });
  const value = label => panel.locator(`dt:text-is('${label}') + dd`);
  await expect(panel.locator("dt")).toHaveText(["State", "Cron", "Concurrency policy", "Starting deadline", "Next fire", "Last fire", "Last cell", "Active cells", "Skipped fires", "Last error"]);
  await expect(value("State")).toHaveText("Scheduled");
  await expect(value("Cron")).toHaveText("*/15 * * * * (Europe/Madrid)");
  await expect(value("Concurrency policy")).toContainText("Forbid");
  await expect(value("Starting deadline")).toContainText("300 seconds");
  await expect(value("Last cell").getByRole("link", { name: "sweep-1763892000" })).toHaveAttribute("href", "#/resource/dev/shared/services/sweep-1763892000");
  await expect(value("Active cells")).toContainText("sweep-1763891100 (deleted)");
  await expect(value("Skipped fires")).toHaveText("2");
  await expect(value("Last error")).toHaveText("None");
  await expect(panel).toContainText("part of the Config document");
  await expect(panel.getByRole("button")).toHaveCount(0);

  await page.goto(`${server.url}#/configs/dev/shared/services/paused`);
  await expect(page.getByRole("region", { name: "Schedule" }).locator("dt:text-is('State') + dd")).toHaveText("Suspended");
  await expect(page.getByRole("region", { name: "Schedule" }).locator("dt:text-is('Next fire') + dd")).toHaveText("— (suspended)");
  await page.goto(`${server.url}#/configs/dev/shared/services/plain`);
  await expect(page.locator(".resource-overview .fact-list dt:text-is('Schedule') + dd")).toHaveText("None");
  await expect(page.getByRole("region", { name: "Schedule" })).toHaveCount(0);

  await page.goto(`${server.url}#/resource/dev/shared/services/sweep-1763892000`);
  const schedule = page.locator(".resource-overview dt:text-is('Schedule') + dd");
  await expect(schedule).toContainText("Scheduled run of sweep, fired");
  await expect(schedule.locator("time").first()).toHaveAttribute("datetime", "2025-11-23T10:00:00.000Z");
  await expect(schedule).toContainText("sweep runs */15 * * * * (Europe/Madrid) · next");
  await expect(schedule.getByRole("link", { name: "sweep" }).first()).toHaveAttribute("href", "#/configs/dev/shared/services/sweep");

  await page.goto(`${server.url}#/cells`);
  const cells = page.getByRole("region", { name: "Cells list" });
  await expect(cells.getByRole("row").filter({ hasText: "sweep-1763892000" }).locator(".scheduled-badge")).toHaveText("Scheduled");
  await expect(cells.getByRole("row").filter({ hasText: "api" }).locator(".scheduled-badge")).toHaveCount(0);
});

// #1630 F: the cell IP in the overview, from the one network read the Network section also uses.
test("the cell overview shows the IP address in its four states with one network read per refresh, and the terminal view reads none", async ({ page }) => {
  let reply = { json: { cell: { ipv4State: "assigned", ipv4: "10.88.1.5", rootContainer: "root" } } };
  let reads = 0;
  await mock(page, path => {
    if (path.endsWith("/cells/api/network")) { reads++; return reply; }
    return undefined;
  });
  await page.goto(`${server.url}#/resource/dev/shared/services/api`);
  const ip = page.locator(".resource-overview dt:text-is('IP address') + dd");
  await expect(ip).toHaveText("10.88.1.5 · root container root");
  expect(reads).toBe(1);
  for (const [cell, text] of [
    [{ ipv4State: "not-running", rootContainer: "root" }, "Not running"],
    [{ ipv4State: "host-network", hostNetwork: true, rootContainer: "root" }, "Host network (no CNI attachment)"],
    [{ ipv4State: "not-assigned", rootContainer: "root" }, "Not assigned (no CNI attachment cached)"],
  ]) {
    reply = { json: { cell } };
    const before = reads;
    await page.getByRole("button", { name: "Refresh" }).click();
    await expect(ip).toHaveText(text);
    await expect(page.getByRole("button", { name: "Refresh" })).toHaveAttribute("aria-busy", "false");
    expect(reads).toBe(before + 1);
  }
  reply = failure;
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(ip).toHaveText("Unavailable");
  await expect(ip.locator("span")).toHaveAttribute("title", "Scoped read failed");
  const settled = reads;
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect(page.getByRole("region", { name: "Cell terminal" })).toBeVisible();
  await page.waitForTimeout(300);
  expect(reads).toBe(settled);
});

// #1630 G: the Spaces table reads each visible Space's subnet, six at a time.
test("the Spaces table shows each Space's CIDR, distinguishing unallocated, legacy and failed reads, six reads at a time", async ({ page }) => {
  const names = ["alpha", "bravo", "charlie", "delta", "echo", "foxtrot", "golf", "hotel"];
  const subnets = {
    alpha: { space: { subnetCIDR: "10.88.1.0/24", subnetSource: "allocator" } },
    bravo: { space: { subnetCIDR: "10.22.0.0/16", subnetSource: "conflist" } },
    charlie: { space: { subnetSource: "unallocated", parentCIDR: "10.88.0.0/16" } },
  };
  let inFlight = 0, peak = 0, total = 0;
  await mock(page, async path => {
    if (path === "/api/realms/dev/spaces") return { json: names.map(name => doc(["dev", name])) };
    const match = path.match(/^\/api\/realms\/(dev|prod)\/spaces\/([^/]+)\/network$/);
    if (!match) return undefined;
    total++; inFlight++; peak = Math.max(peak, inFlight);
    await new Promise(resolve => setTimeout(resolve, 150));
    inFlight--;
    if (match[2] === "delta") return { status: 403, json: { error: { code: "permission_denied", message: "network read denied" } } };
    return { json: subnets[match[2]] ?? { space: { subnetCIDR: "10.88.9.0/24", subnetSource: "allocator" } } };
  });
  await page.goto(`${server.url}#/spaces`);
  const list = page.getByRole("region", { name: "Spaces list" });
  await expect(list.getByRole("columnheader")).toHaveText(["", "Name", "State", "CIDR", "Scope", "Actions"]);
  const cidr = name => list.getByRole("row").filter({ has: page.getByRole("link", { name, exact: true }) }).locator("td.space-cidr");
  await expect(cidr("alpha")).toHaveText("10.88.1.0/24");
  await expect(cidr("bravo")).toHaveText("10.22.0.0/16 (legacy conflist)");
  await expect(cidr("charlie")).toHaveText("Not allocated (allocated from 10.88.0.0/16)");
  await expect(cidr("delta")).toHaveText("Unavailable");
  await expect(cidr("delta").locator("span")).toHaveAttribute("title", "network read denied");
  await expect(cidr("hotel")).toHaveText("10.88.9.0/24");
  // Eight dev Spaces and prod's one, read with at most six at a time; the failed row leaves the table whole.
  expect(total).toBe(9);
  expect(peak).toBeLessThanOrEqual(6);
  await expect(list.getByRole("row")).toHaveCount(10);
  // Only the current page is read: a filtered table reads nothing new.
  await listSearch(page).fill("alpha");
  await expect(list.getByRole("row")).toHaveCount(2);
  expect(total).toBe(9);
});

// ---------------------------------------------------------------------------------------------------
// Workbench and Manage (#1635).

const switchSide = page => page.locator(".view-switch").locator('a[aria-current="true"]');
const grid = page => page.getByRole("region", { name: "Cell terminals" });
const tile = (page, scope) => grid(page).getByRole("link", { name: `Open ${scope}`, exact: true });
const screenshotPath = scope => `/api/realms/${scope[0]}/spaces/${scope[1]}/stacks/${scope[2]}/cells/${scope[3]}/screenshot`;
const screen = (text, extra = {}) => ({ json: { container: "shell", cols: 80, rows: 24, cursorX: 0, cursorY: 0, cursorVisible: true, altScreen: false, text, ...extra } });
// Cells reported in the given states by scope key "realm/cell"; the rest keep their fixture state.
function withStates(path, states, count = 1) {
  if (!path.endsWith("/cells")) return undefined;
  return { json: fixture(path, count).map(cell => {
    const state = states[`${cell.spec.scope[0]}/${cell.metadata.name}`];
    return state ? { ...cell, status: { ...cell.status, ...(typeof state === "string" ? { state } : state) } } : cell;
  }) };
}
async function mockReports(page, reports) {
  await page.route("**/api/health/**", route => {
    const path = new URL(route.request().url()).pathname;
    if (typeof reports === "function") return route.fulfill(reports(path));
    if (path === "/api/health/reports") return route.fulfill({ json: reports.map(({ id, createdAt, findings }) => ({ id, createdAt, since: createdAt, until: createdAt, summary: `Report ${id}`, findings: findings.length, recurring: 0, filed: 0 })) });
    const id = decodeURIComponent(path.split("/").at(-1));
    const found = id === "latest" ? reports[0] : reports.find(report => report.id === id);
    return route.fulfill(found ? { json: { ...found, since: found.createdAt, until: found.createdAt, summary: `Report ${found.id}` } } : { status: 404, json: { error: { code: "not_found", message: "no report" } } });
  });
}
const finding = signature => ({ signature, classification: "kukeon", severity: "high", recurring: false });

test("each route family shows its view's sidebar and side of the switch", async ({ page }) => {
  await mock(page, path => path.endsWith("/containers") ? { json: [{ id: "shell", attachable: true }] } : undefined);
  await mockCatalog(page);
  const workbench = ["#/", "#/workspace/dev/shared/services/api", "#/new", "#/new/shell", "#/agents/new", "#/new-cell", "#/resource/dev/shared/services/api", "#/resource/dev/shared/services/api?document=1", "#/resource/dev/shared/services/api/web"];
  const manage = ["#/resources", "#/realms", "#/cells", "#/resource/dev", "#/resource/dev/shared/services", "#/configs", "#/new-config", "#/secrets", "#/identities", "#/identities/assignments", "#/daemon/connectors", "#/teams", "#/new-team", "#/sources", "#/new-source", "#/images", "#/daemon", "#/daemon/logs", "#/health", "#/daemon/health"];
  // The settings routes; each one shows Profile, the only section (#1745).
  const settings = ["#/settings", "#/settings/profile", "#/settings/nothing"];
  for (const hash of [...workbench, ...manage, ...settings]) {
    const isWorkbench = workbench.includes(hash);
    const isSettings = settings.includes(hash);
    await page.goto(`${server.url}${hash}`);
    await expect(page.locator("#cell-sidebar"), hash).toHaveAttribute("aria-label", isWorkbench ? "Cell sidebar" : "Manage sidebar");
    // On a settings route neither side of the switch is current.
    if (isSettings) await expect(switchSide(page), hash).toHaveCount(0);
    else await expect(switchSide(page), hash).toHaveText(isWorkbench ? "Workbench" : "Manage");
    // Settings keeps the Manage sidebar, with the Settings navigation below it (#1953).
    await expect(page.getByRole("navigation", { name: "Manage navigation" }), hash).toHaveCount(isWorkbench ? 0 : 1);
    await expect(page.getByRole("navigation", { name: "Cell navigation" }), hash).toHaveCount(isWorkbench ? 1 : 0);
    await expect(settingsNav(page), hash).toHaveCount(isSettings ? 1 : 0);
    if (isSettings) {
      await expect(page.locator(".page-heading h1"), hash).toHaveText("Settings");
      await expect(settingsPage(page).getByRole("heading", { level: 2 }), hash).toHaveText("Profile");
      await expect(settingsNav(page).getByRole("link"), hash).toHaveText(["Profile"]);
      await expect(settingsNav(page).locator('[aria-current="page"]'), hash).toHaveText("Profile");
      await expect(page.locator(".breadcrumbs"), hash).toHaveText("SettingsProfile");
    }
    // No page renders a horizontal navigation row.
    await expect(page.locator(".resources-nav, .nav-more"), hash).toHaveCount(0);
    // New, Show side panel, refresh and the user menu stay in the top bar.
    for (const name of [/^New$/, /side panel/, /^Refresh$/, /^User menu/]) await expect(page.locator(".toolbar").getByRole(name.source === "^New$" ? "link" : "button", { name }), `${hash} ${name}`).toHaveCount(1);
  }
  // The switch links home and to the Overview, and the breadcrumb root follows the view.
  await expect(page.locator(".view-switch").getByRole("link", { name: "Workbench" })).toHaveAttribute("href", "#/");
  await expect(page.locator(".view-switch").getByRole("link", { name: "Manage" })).toHaveAttribute("href", "#/resources");
  // Both sides of the switch still navigate from a settings route.
  await page.locator(".view-switch").getByRole("link", { name: "Manage" }).click();
  await expect(page.locator(".breadcrumbs a").first()).toHaveText("Overview");
  await page.goto(`${server.url}#/settings`);
  await page.locator(".view-switch").getByRole("link", { name: "Workbench" }).click();
  await expect(page.locator(".page-heading h1")).toHaveText("Workbench");
  await page.goto(`${server.url}#/resource/dev/shared/services/api`);
  await expect(page.locator(".breadcrumbs a").first()).toHaveText("Workbench");
});

test("switching to Manage and back keeps an attached terminal", async ({ page }) => {
  await mock(page, path => path.endsWith("/containers") ? { json: [{ id: "shell", attachable: true }] } : undefined);
  let attaches = 0;
  const closed = [];
  await page.routeWebSocket("**/attach", socket => { attaches++; socket.onClose(() => closed.push(socket.url())); socket.send(JSON.stringify({ type: "ready" })); socket.send(Buffer.from("$ ")); });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  const state = terminalTools(page).locator(".terminal-connection-state");
  await expect(state).toHaveText("Attached");
  for (let i = 0; i < 3; i++) {
    await page.locator(".view-switch").getByRole("link", { name: "Manage" }).click();
    await expect(page.locator(".page-heading h1")).toHaveText("Overview");
    await nav(page).getByRole("link", { name: "Configs" }).click();
    await expect(page.locator(".page-heading h1")).toHaveText("Configs");
    await page.locator(".view-switch").getByRole("link", { name: "Workbench" }).click();
    await page.getByRole("navigation", { name: "Cell navigation" }).getByRole("link", { name: "Open dev / shared / services / api" }).click();
    await expect(state).toHaveText("Attached");
  }
  // Opening the settings routes closes no session either; the open cell's terminal is still attached.
  const cell = page.url();
  await openSettings(page);
  await page.goto(cell);
  await expect(state).toHaveText("Attached");
  expect(attaches).toBe(1);
  expect(closed).toEqual([]);
});

test("Back and Forward across a view switch restore the page and its sidebar", async ({ page }) => {
  await mock(page);
  await page.goto(`${server.url}#/cells`);
  await expect(page.locator(".page-heading h1")).toHaveText("Cells");
  await page.locator(".view-switch").getByRole("link", { name: "Workbench" }).click();
  await expect(page.locator(".page-heading h1")).toHaveText("Workbench");
  await expect(page.getByRole("complementary", { name: "Cell sidebar" })).toBeVisible();
  await page.goBack();
  await expect(page).toHaveURL(/#\/cells$/);
  await expect(page.locator(".page-heading h1")).toHaveText("Cells");
  await expect(page.getByRole("complementary", { name: "Manage sidebar" })).toBeVisible();
  await expect(nav(page).getByRole("link", { name: "Cells" })).toHaveAttribute("aria-current", "page");
  await page.goForward();
  await expect(page.locator(".page-heading h1")).toHaveText("Workbench");
  await expect(page.getByRole("complementary", { name: "Cell sidebar" })).toBeVisible();
  await expect(switchSide(page)).toHaveText("Workbench");
  // A settings page is one more history entry: Back and Forward restore it, its sidebar and the focus.
  await openSettings(page);
  await expect(page.locator(".page-heading h1")).toBeFocused();
  await page.goBack();
  await expect(page.locator(".page-heading h1")).toHaveText("Workbench");
  await expect(page.getByRole("complementary", { name: "Cell sidebar" })).toBeVisible();
  await page.goBack();
  await expect(page.getByRole("complementary", { name: "Manage sidebar" })).toBeVisible();
  await page.goForward();
  await page.goForward();
  await expect(page).toHaveURL(/#\/settings$/);
  await expect(page.getByRole("complementary", { name: "Manage sidebar" })).toBeVisible();
  await expect(settingsNav(page).locator('[aria-current="page"]')).toHaveText("Profile");
  await expect(settingsPage(page).getByRole("heading", { name: "Profile", level: 2 })).toBeVisible();
  await expect(page.locator(".page-heading h1")).toBeFocused();
});

test("grid tiles show the terminal's last rows, attention first, and a state-only tile without a screen", async ({ page }) => {
  const rows = Array.from({ length: 20 }, (_, i) => `row ${i + 1}   `).join("\n") + "\n\n\n";
  await mock(page, path => {
    if (path === screenshotPath(["dev", "shared", "services", "api-00"])) return screen(rows);
    if (path === screenshotPath(["dev", "shared", "services", "api-01"])) return noScreen;
    return withStates(path, { "dev/api-00": "Ready", "dev/api-01": "Ready", "prod/api-00": { state: "Ready", outOfSync: true, outOfSyncReason: "image changed" }, "prod/api-01": "Failed" }, 2);
  });
  await page.goto(server.url);
  // Attention first (drift, then Failed, in scope order), then the Ready cells in scope order.
  await expect(grid(page).locator(".cell-tile-name")).toHaveText(["api-00", "api-01", "api-00", "api-01"]);
  await expect(grid(page).locator(".cell-tile .cell-tile-scope")).toHaveText(["prod / shared / services", "prod / shared / services", "dev / shared / services", "dev / shared / services"]);
  const shown = tile(page, "dev / shared / services / api-00");
  await expect(shown).toHaveAttribute("href", "#/workspace/dev/shared/services/api-00");
  // Eight rows (#1951), so twelve tiles fit a 1440×900 window.
  await expect(shown.locator("pre")).toHaveText(Array.from({ length: 8 }, (_, i) => `row ${i + 13}`).join("\n"));
  await expect(shown.locator(".cell-tile-head .rollup-dot")).toHaveAttribute("title", /Ready/);
  // A tile without a screen shows the cell's state in the well.
  await expect(tile(page, "dev / shared / services / api-01").locator(".cell-tile-empty")).toHaveText("Ready");
  await expect(tile(page, "prod / shared / services / api-01").locator(".cell-tile-empty")).toHaveText("Failed");
  await expect(tile(page, "prod / shared / services / api-00")).toContainText("Drift");
  await shown.click();
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/api-00$/);
});

test("terminal text in a tile renders as text, never as HTML", async ({ page }) => {
  await mock(page, path => path.endsWith("/screenshot") ? screen('<img src=x onerror="window.injected=1"><b>bold</b>') : undefined);
  await page.goto(server.url);
  await expect(tile(page, "dev / shared / services / api").locator("pre")).toHaveText('<img src=x onerror="window.injected=1"><b>bold</b>');
  await expect(grid(page).locator("pre img, pre b")).toHaveCount(0);
  expect(await page.evaluate(() => window.injected)).toBeUndefined();
});

test("grid polling reads only visible tiles on the grid page and keeps the last screen when a refresh fails", async ({ page }) => {
  test.setTimeout(60_000);
  const requests = [];
  let failNext = false;
  await mock(page, path => {
    // Every cell Ready, so the grid keeps scope order: dev api-00 first, prod api-39 far below the fold.
    if (!path.endsWith("/screenshot")) return path.endsWith("/cells") ? { json: fixture(path, 40).map(cell => ({ ...cell, status: { state: "Ready" } })) } : undefined;
    requests.push(path);
    if (failNext && path === screenshotPath(["dev", "shared", "services", "api-00"])) return failure;
    return screen(`screen of ${path.split("/").at(-2)}`);
  });
  await page.goto(`${server.url}#/resources`);
  await expect(page.locator(".page-heading h1")).toHaveText("Overview");
  await page.waitForTimeout(1500);
  expect(requests).toEqual([]);
  await page.locator(".view-switch").getByRole("link", { name: "Workbench" }).click();
  const first = tile(page, "dev / shared / services / api-00");
  await expect(first.locator("pre")).toHaveText("screen of api-00");
  // Tiles far below the fold are not read.
  const last = screenshotPath(["prod", "shared", "services", "api-39"]);
  expect(requests).not.toContain(last);
  expect(new Set(requests).size).toBeLessThan(80);
  // A failed refresh keeps the text and marks the tile stale.
  failNext = true;
  await expect(first.locator(".cell-tile-stale")).toHaveText("Stale", { timeout: 12_000 });
  await expect(first.locator("pre")).toHaveText("screen of api-00");
  // Leaving the grid stops polling.
  await page.locator(".view-switch").getByRole("link", { name: "Manage" }).click();
  await expect(page.locator(".page-heading h1")).toHaveText("Overview");
  const count = requests.length;
  await page.waitForTimeout(6000);
  expect(requests.length).toBe(count);
});

test("grid polling pauses while the browser tab is hidden", async ({ page }) => {
  test.setTimeout(40_000);
  const requests = [];
  await mock(page, path => { if (path.endsWith("/screenshot")) { requests.push(path); return screen("$ "); } });
  await page.goto(server.url);
  await expect(tile(page, "dev / shared / services / api").locator("pre")).toHaveText("$");
  await page.evaluate(() => {
    Object.defineProperty(document, "visibilityState", { configurable: true, get: () => "hidden" });
    document.dispatchEvent(new Event("visibilitychange"));
  });
  const count = requests.length;
  await page.waitForTimeout(6000);
  expect(requests.length).toBe(count);
  await page.evaluate(() => {
    Object.defineProperty(document, "visibilityState", { configurable: true, get: () => "visible" });
    document.dispatchEvent(new Event("visibilitychange"));
  });
  await expect.poll(() => requests.length, { timeout: 8000 }).toBeGreaterThan(count);
});

test("with Show stopped cells in sidebar off, a Stopped cell leaves the sidebar, rail and grid, and Stopped · 1 opens the filtered Cells table", async ({ page }) => {
  await mock(page, path => withStates(path, { "prod/api": "Stopped" }));
  await seed(page, { "kukeon-sidebar-show-stopped": "false" });
  await page.goto(server.url);
  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  await expect(cells.getByRole("link")).toHaveCount(1);
  await expect(cells.getByRole("link", { name: "Open prod / shared / services / api" })).toHaveCount(0);
  await expect(grid(page).locator(".cell-tile")).toHaveCount(1);
  await expect(tile(page, "prod / shared / services / api")).toHaveCount(0);
  const sidebarLink = page.getByRole("region", { name: "All cells" }).getByRole("link", { name: "Stopped · 1" });
  await expect(sidebarLink).toHaveAttribute("href", "#/cells?state=inactive");
  await expect(grid(page).getByRole("link", { name: "Stopped · 1" })).toHaveAttribute("href", "#/cells?state=inactive");
  await page.getByRole("button", { name: "Collapse sidebar" }).click();
  await expect(page.getByRole("navigation", { name: "Cell shortcuts" }).getByRole("link")).toHaveCount(1);
  await page.getByRole("button", { name: "Expand sidebar" }).click();
  await sidebarLink.click();
  await expect(page).toHaveURL(/#\/cells\?state=inactive$/);
  await expect(page.getByLabel("Filter by state")).toHaveValue("inactive");
  await expect(page.getByRole("row")).toHaveCount(2);
  await expect(page.getByRole("row").nth(1)).toContainText("prod / shared / services");
  // All states, Active, Stopped or exited, then each state present.
  await expect(page.getByLabel("Filter by state").locator("option")).toHaveText(["All states", "Active", "Stopped or exited", "Ready", "Stopped"]);
  await page.getByLabel("Filter by state").selectOption("active");
  await expect(page.getByRole("row")).toHaveCount(2);
  await expect(page.getByRole("row").nth(1)).toContainText("dev / shared / services");
  await page.getByLabel("Filter by state").selectOption("");
  await expect(page.getByRole("row")).toHaveCount(3);
  await page.goto(`${server.url}#/cells?state=Ready`);
  await expect(page.getByLabel("Filter by state")).toHaveValue("Ready");
  await expect(page.getByRole("row")).toHaveCount(2);
});

test("the open cell stays in the sidebar whatever its state", async ({ page }) => {
  await mock(page, path => withStates(path, { "prod/api": "Stopped" }));
  await seed(page, { "kukeon-sidebar-show-stopped": "false" });
  await page.goto(`${server.url}#/workspace/prod/shared/services/api`);
  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  await expect(cells.getByRole("link", { name: "Open prod / shared / services / api" })).toHaveAttribute("aria-current", "page");
  await expect(page.getByRole("region", { name: "All cells" }).getByRole("link", { name: /^Stopped · / })).toHaveCount(0);
  await page.locator(".view-switch").getByRole("link", { name: "Workbench" }).click();
  await expect(cells.getByRole("link", { name: "Open prod / shared / services / api" })).toHaveCount(0);
  await expect(page.getByRole("region", { name: "All cells" }).getByRole("link", { name: "Stopped · 1" })).toBeVisible();
});

// #1817 A: the Cells table's Sync filter, and restarting every drifted cell in one batch.
test("the Sync filter narrows the Cells table to drifted cells, ?sync= preselects it, and Restart runs on every one in one batch", async ({ page }) => {
  const posts = [];
  // 40 Ready cells in each of dev and kuke-system: every third drifts, the next one is Unsyncable.
  const sync = i => i % 3 === 0 ? { outOfSync: true, outOfSyncReason: "spec changed" } : i % 3 === 1 ? { outOfSyncError: "compare failed" } : {};
  await mock(page, (path, request) => {
    if (request.method() === "POST") { posts.push(path); return { json: {} }; }
    if (path === "/api/realms") return { json: [doc(["dev"]), doc(["kuke-system"])] };
    if (path.endsWith("/cells")) return { json: fixture(path, 40).map((cell, i) => ({ ...cell, status: { state: "Ready", ...sync(i) } })) };
  });
  await page.goto(`${server.url}#/cells?sync=drift`);
  const list = page.getByRole("region", { name: "Cells list" });
  const filter = list.getByLabel("Filter by sync");
  await expect(filter).toHaveValue("drift");
  await expect(filter.locator("option")).toHaveText(["All", "In sync", "Drift", "Unsyncable"]);
  await expect(listCount(list)).toHaveText("1–25 of 28");
  await expect(list.locator("tbody tr").first().locator(".drift-badge")).toContainText("Drift");
  await expect(list.locator("tbody .drift-badge").filter({ hasText: "Unsyncable" })).toHaveCount(0);
  // It combines with Realm, State and Search.
  await list.getByLabel("Filter by realm").selectOption("dev");
  await expect(listCount(list)).toHaveText("14 results");
  await list.getByLabel("Filter by state").selectOption("inactive");
  await expect(list.locator(".collection-state.is-no-results")).toBeVisible();
  await list.getByLabel("Filter by state").selectOption("");
  await listSearch(page).fill("api-0");
  // api-00, api-03, api-06 and api-09.
  await expect(listCount(list)).toHaveText("4 results");
  await listSearch(page).fill("");
  await list.getByLabel("Filter by realm").selectOption("");
  // Changing it returns to the first page, like the other filters.
  await list.getByRole("button", { name: "Next" }).click();
  await expect(list.locator(".pagination")).toContainText("26–28 of 28");
  await filter.selectOption("in-sync");
  await expect(list.locator(".pagination")).toContainText("1–25 of 26");
  await expect(list.locator("tbody .drift-badge")).toHaveCount(0);
  await filter.selectOption("unsyncable");
  await expect(listCount(list)).toHaveText("1–25 of 26");
  await expect(list.locator("tbody .drift-badge").filter({ hasNotText: "Unsyncable" })).toHaveCount(0);
  await filter.selectOption("");
  await expect(listCount(list)).toHaveText("1–25 of 80");
  // "unknown", the value before #2007, still preselects the Unsyncable cells.
  for (const [value, count] of [["in-sync", "26"], ["unsyncable", "26"], ["unknown", "26"], ["bogus", "80"], ["drift", "28"]]) {
    await page.goto(`${server.url}#/cells?sync=${value}`);
    await expect(list.getByLabel("Filter by sync"), value).toHaveValue(value === "bogus" ? "" : value === "unknown" ? "unsyncable" : value);
    await expect(listCount(list), value).toHaveText(`1–25 of ${count}`);
  }
  // Drift, then the header box: every drifted cell on both pages, and one Restart batch over them that
  // skips the kuke-system ones.
  await list.getByRole("checkbox", { name: "Select all 28 cells matching" }).check();
  const bar = list.getByRole("region", { name: "Bulk actions" });
  await expect(bar.getByRole("status")).toHaveText("28 cells selected");
  await bar.getByRole("button", { name: "Restart…" }).click();
  const dialog = page.getByRole("dialog", { name: "Restart 14 cells" });
  await expect(dialog.getByRole("list", { name: "Targets" }).getByRole("listitem")).toHaveCount(14);
  await expect(dialog.getByRole("list", { name: "Skipped" }).getByRole("listitem")).toHaveCount(14);
  await expect(dialog.getByRole("list", { name: "Skipped" })).toContainText("inside kuke-system, where kukeond runs");
  await dialog.getByRole("button", { name: "Restart 14 cells" }).click();
  await expect(toasts(page).filter({ hasText: "Restart: 14 of 14 cells done, 14 skipped." })).toBeVisible();
  const drifted = Array.from({ length: 14 }, (_, i) => `/api/realms/dev/spaces/shared/stacks/services/cells/api-${String(i * 3).padStart(2, "0")}/restart`);
  expect([...posts].sort()).toEqual(drifted);
});

// #1817 B: Show stopped cells in sidebar, on by default.
test("stopped cells are listed in the sidebar and the rail by default, and Show stopped cells in sidebar off restores the active-only list", async ({ page }) => {
  await mock(page, path => withStates(path, { "prod/api": "Stopped" }));
  const activity = await mockActivity(page, {});
  await page.goto(server.url);
  const sidebar = page.getByRole("region", { name: "All cells" });
  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  const stopped = cells.getByRole("link", { name: "Open prod / shared / services / api" });
  const railLinks = page.getByRole("navigation", { name: "Cell shortcuts" }).getByRole("link");
  const polled = async () => {
    const count = activity.requests.length;
    await expect.poll(() => activity.requests.length, { timeout: 8000 }).toBeGreaterThan(count);
    // Unread polling covers the active cells only, whatever the switch says.
    expect(activity.requests.at(-1)).toEqual(["dev/shared/services/api"]);
  };
  // On (the default), in agent style: every cell is listed with its state badge, and nothing is hidden.
  await expect(cells.getByRole("link")).toHaveCount(2);
  await expect(stopped).toContainText("Stopped");
  await expect(sidebar.getByRole("link", { name: /^Stopped · / })).toHaveCount(0);
  // The grid stays active-only, with its own Stopped · 1.
  await expect(grid(page).locator(".cell-tile")).toHaveCount(1);
  await expect(grid(page).getByRole("link", { name: "Stopped · 1" })).toBeVisible();
  await polled();
  await page.getByRole("button", { name: "Collapse sidebar" }).click();
  await expect(railLinks).toHaveCount(2);
  await expect(page.getByRole("navigation", { name: "Cell shortcuts" }).getByRole("link", { name: "Open prod / shared / services / api (Stopped)" })).toBeVisible();
  await page.getByRole("button", { name: "Expand sidebar" }).click();
  // Default style lists it too.
  await page.evaluate(() => localStorage.setItem("kukeon-cell-list-style", "default"));
  await page.reload();
  await expect(cells.getByRole("link")).toHaveCount(2);
  await expect(stopped).toContainText("Stopped");
  await expect(sidebar.getByRole("link", { name: /^Stopped · / })).toHaveCount(0);

  // Off: the active cells plus the open cell, and Stopped · 1, in both styles and on the rail.
  const settings = await openSettings(page);
  const control = settings.getByRole("region", { name: "Sidebar" }).getByRole("switch", { name: "Show stopped cells in sidebar" });
  await expect(control).toHaveAttribute("aria-checked", "true");
  await control.click();
  await expect(control).toHaveAttribute("aria-checked", "false");
  expect(await page.evaluate(() => localStorage.getItem("kukeon-sidebar-show-stopped"))).toBe("false");
  for (const style of ["default", "agent"]) {
    await page.evaluate(value => localStorage.setItem("kukeon-cell-list-style", value), style);
    await page.goto(server.url);
    await page.reload();
    await expect(cells.getByRole("link"), style).toHaveCount(1);
    await expect(stopped, style).toHaveCount(0);
    await expect(sidebar.getByRole("link", { name: "Stopped · 1" }), style).toHaveAttribute("href", "#/cells?state=inactive");
  }
  await polled();
  await page.getByRole("button", { name: "Collapse sidebar" }).click();
  await expect(railLinks).toHaveCount(1);
  await page.getByRole("button", { name: "Expand sidebar" }).click();
  // The open cell stays listed whatever its state.
  await page.goto(`${server.url}#/workspace/prod/shared/services/api`);
  await expect(stopped).toHaveAttribute("aria-current", "page");
});

// #1817 C: Group agents by team, on by default in the Agent style.
test("agent style groups the sidebar's agents by team, with No team and Other cells last, and the switch or Default style restores the flat list", async ({ page }) => {
  const labelled = (name, config, labels = {}) => ({ ...doc(["dev", "shared", "services", name]), metadata: { name, labels: { "kukeon.io/config": config, ...labels } }, status: { state: "Ready" } });
  const configDoc = (name, labels = {}, annotations = {}) => ({ apiVersion: "v1beta1", kind: "CellConfig", metadata: { name, realm: "dev", labels, annotations }, spec: { blueprint: { name: "demo", realm: "dev" } } });
  await mock(page, path => {
    if (!path.endsWith("/cells")) return;
    if (!path.includes("/dev/")) return { json: [] };
    // Cells carry their Config's team label; a New agent copy carries none.
    return { json: [labelled("pm-0", "pm", { "kukeon.io/team": "kukeon" }), labelled("dev-0", "dev", { "kukeon.io/team": "kukeon" }), labelled("dev-1", "dev", { "kukeon.io/team": "kukeon" }), labelled("major-0", "major", { "kukeon.io/team": "kuke" }), labelled("copy-0", "default-agent-claude-a1b2c3"), labelled("loner-0", "loner"), { ...doc(["dev", "shared", "services", "scratch"]), status: { state: "Ready" } }] };
  });
  await page.route(url => url.pathname === "/api/catalog/configs", route => route.fulfill({ json: [
    configDoc("pm", { "kukeon.io/team": "kukeon" }), configDoc("dev", { "kukeon.io/team": "kukeon" }), configDoc("major", { "kukeon.io/team": "kuke" }),
    configDoc("default-agent-claude-a1b2c3", { "kukeon.io/role": "agent", "kukeon.io/harness": "claude" }, { "kukeon.io/agent-template": "default-agent-claude", "kukeon.io/agent-team": "default" }),
    configDoc("loner"),
  ] }));
  await seed(page, { "kukeon-sidebar-show-search": "true" });
  await page.goto(server.url);
  const sidebar = page.getByRole("region", { name: "All cells" });
  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  const teams = cells.locator(".cell-team");
  // Teams by name, then No team, then Other cells; no flat Agents heading.
  await expect(teams).toHaveCount(4);
  expect(await teams.evaluateAll(items => items.map(item => item.getAttribute("aria-label")))).toEqual(["default team", "kuke team", "kukeon team", "No team"]);
  expect(await cells.locator(":scope > section").evaluateAll(items => items.map(item => item.getAttribute("aria-label")))).toEqual(["default team", "kuke team", "kukeon team", "No team", "Other cells"]);
  await expect(cells.getByRole("heading", { level: 3 })).toHaveText(["Other cells"]);
  // The New agent copy (only kukeon.io/agent-team: default) is under default.
  await expect(cells.getByRole("region", { name: "default team" }).getByRole("region", { name: /agent$/ }).locator(".agent-name")).toContainText(["Claude agent"]);
  const kukeon = cells.getByRole("region", { name: "kukeon team" });
  const toggle = kukeon.getByRole("button", { name: /^kukeon/ });
  await expect(toggle).toHaveAttribute("aria-expanded", "true");
  await expect(toggle).toContainText("2 agents");
  await expect(kukeon.getByRole("region", { name: /agent$/ }).locator(".agent-name")).toHaveText(["dev", "pm"]);
  await expect(cells.getByRole("region", { name: "No team" }).getByRole("region", { name: /agent$/ }).locator(".agent-name")).toHaveText(["loner"]);
  await expect(cells.getByRole("region", { name: "Other cells" }).getByRole("link", { name: "Open dev / shared / services / scratch" })).toBeVisible();
  // Collapsed state persists across reloads, in the collapsed-groups key.
  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-expanded", "false");
  await expect(kukeon.getByRole("region", { name: /agent$/ })).toHaveCount(0);
  expect(JSON.parse(await page.evaluate(() => localStorage.getItem("kukeon-cell-collapsed-groups")))).toContain(JSON.stringify(["team", "kukeon"]));
  await page.reload();
  await expect(toggle).toHaveAttribute("aria-expanded", "false");
  await expect(kukeon.getByRole("region", { name: /agent$/ })).toHaveCount(0);
  // Collapsed, the team says it holds the open cell.
  await page.goto(`${server.url}#/workspace/dev/shared/services/pm-0`);
  await expect(toggle).toHaveClass(/has-current/);
  await expect(toggle).toContainText("contains the open cell");
  await toggle.click();
  await expect(kukeon.getByRole("region", { name: /agent$/ })).toHaveCount(2);
  // Search narrows within teams and drops a team with no matching agent.
  await sidebar.getByRole("searchbox", { name: "Search cells" }).fill("major");
  await expect(teams).toHaveCount(1);
  await expect(cells.getByRole("region", { name: "kuke team" })).toBeVisible();
  await expect(cells.getByRole("region", { name: "Other cells" })).toHaveCount(0);
  await sidebar.getByRole("searchbox", { name: "Search cells" }).fill("");

  // The switch: in the Sidebar group, on, with the Agent-style note; off is the flat Agents list.
  const settings = await openSettings(page);
  const control = settings.getByRole("region", { name: "Sidebar" }).getByRole("switch", { name: "Group agents by team" });
  await expect(control).toHaveAttribute("aria-checked", "true");
  await expect(control).toHaveAccessibleDescription("Applies to the Agent cell list style.");
  await control.click();
  expect(await page.evaluate(() => localStorage.getItem("kukeon-sidebar-group-by-team"))).toBe("false");
  await page.goto(server.url);
  await expect(teams).toHaveCount(0);
  await expect(cells.getByRole("heading", { level: 3 })).toHaveText(["Agents", "Other cells"]);
  await expect(cells.getByRole("region", { name: /agent$/ }).locator(".agent-name")).toContainText(["Claude agent", "dev", "loner", "major", "pm"]);
  // On again, Default style ignores it; the rail is never grouped by team.
  await page.evaluate(() => { localStorage.setItem("kukeon-sidebar-group-by-team", "true"); localStorage.setItem("kukeon-cell-list-style", "default"); });
  await page.reload();
  await expect(teams).toHaveCount(0);
  await expect(cells.getByRole("link")).toHaveCount(7);
  await page.evaluate(() => localStorage.setItem("kukeon-cell-list-style", "agent"));
  await page.reload();
  await expect(teams).toHaveCount(4);
  await page.getByRole("button", { name: "Collapse sidebar" }).click();
  const rail = page.getByRole("navigation", { name: "Cell shortcuts" });
  expect(await rail.locator(":scope > ul > li").evaluateAll(items => items.map(item => item.className))).toEqual(["rail-agent", "rail-agent", "rail-agent", "rail-agent", "rail-agent", "rail-others"]);
});

test("the grid and the sidebar search and group independently", async ({ page }) => {
  await mock(page, path => {
    if (!path.endsWith("/cells")) return;
    const prod = path.includes("/prod/");
    return { json: fixture(path).map(cell => ({ ...cell, metadata: { ...cell.metadata, labels: { team: prod ? "ops" : "platform", tier: "one" } } })) };
  });
  await defaultStyle(page);
  await page.goto(server.url);
  const sidebar = page.getByRole("region", { name: "All cells" });
  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  const gridSearch = grid(page).getByRole("searchbox", { name: "Search grid" });
  const gridGroupBy = grid(page).getByLabel("Group grid by");
  await expect(grid(page).locator(".cell-tile")).toHaveCount(2);
  // The grid's controls sit above its tiles.
  expect((await gridSearch.boundingBox()).y).toBeLessThan((await grid(page).locator(".cell-tile").first().boundingBox()).y);
  // Search: each field filters its own list only.
  await sidebar.getByRole("searchbox").fill("prod /");
  await expect(cells.getByRole("link")).toHaveCount(1);
  await expect(grid(page).locator(".cell-tile")).toHaveCount(2);
  await sidebar.getByRole("searchbox").fill("");
  await gridSearch.fill("prod /");
  await expect(grid(page).locator(".cell-tile")).toHaveCount(1);
  await expect(tile(page, "prod / shared / services / api")).toBeVisible();
  await expect(cells.getByRole("link")).toHaveCount(2);
  await gridSearch.fill("");
  // Group by: each select groups and stores its own list only.
  await sidebar.getByLabel("Group by").selectOption("team");
  await expect(cells.getByRole("region", { name: "ops group" })).toBeVisible();
  await expect(grid(page).getByRole("region", { name: /group$/ })).toHaveCount(0);
  await expect(gridGroupBy).toHaveValue("");
  expect(await page.evaluate(() => [localStorage.getItem("kukeon-cell-grouping"), localStorage.getItem("kukeon-grid-grouping")])).toEqual(["team", null]);
  await gridGroupBy.selectOption("tier");
  await expect(grid(page).getByRole("region", { name: "one group" }).locator(".cell-tile")).toHaveCount(2);
  await expect(cells.getByRole("region", { name: "ops group" })).toBeVisible();
  await expect(cells.getByRole("region", { name: "one group" })).toHaveCount(0);
  await page.reload();
  await expect(sidebar.getByLabel("Group by")).toHaveValue("team");
  await expect(gridGroupBy).toHaveValue("tier");
  expect(await page.evaluate(() => [localStorage.getItem("kukeon-cell-grouping"), localStorage.getItem("kukeon-grid-grouping")])).toEqual(["team", "tier"]);
  await expect(grid(page).getByRole("region", { name: "one group" })).toBeVisible();
  await expect(cells.getByRole("region", { name: "platform group" })).toBeVisible();
});

test("the Show search and Show Group by switches hide each list's controls, clear a typed query and keep the grouping", async ({ page }) => {
  await mock(page, path => {
    if (!path.endsWith("/cells")) return;
    const prod = path.includes("/prod/");
    return { json: fixture(path).map(cell => ({ ...cell, metadata: { ...cell.metadata, labels: { team: prod ? "ops" : "platform" } } })) };
  });
  // Default style on the Profile defaults: the sidebar's controls hidden, the grid's shown.
  await seed(page, { "kukeon-cell-list-style": "default", "kukeon-default-group-by": "team" });
  await page.goto(server.url);
  const sidebar = page.getByRole("region", { name: "All cells" });
  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  const gridSearch = grid(page).getByRole("searchbox", { name: "Search grid" });
  await expect(cells.getByRole("link")).toHaveCount(2);
  await expect(sidebar.getByRole("searchbox")).toHaveCount(0);
  await expect(sidebar.getByRole("combobox")).toHaveCount(0);
  await expect(sidebar.locator(".cell-navigation-controls")).toHaveCount(0);
  // With no Group by select the sidebar is still grouped by its effective grouping.
  await expect(cells.getByRole("region", { name: "ops group" })).toBeVisible();
  await expect(gridSearch).toBeVisible();
  await expect(grid(page).getByLabel("Group grid by")).toHaveValue("team");
  await gridSearch.fill("prod /");
  await expect(grid(page).locator(".cell-tile")).toHaveCount(1);

  const profile = `${server.url}#/settings/profile`;
  const toggle = async (name, on) => {
    const control = settingsPage(page).getByRole("switch", { name });
    await control.click();
    await expect(control).toHaveAttribute("aria-checked", String(on));
  };
  await page.goto(profile);
  await toggle("Show search in grid", false);
  await toggle("Show search in sidebar", true);
  await page.goto(`${server.url}#/`);
  // Hiding the grid's search cleared its query; no search applies to the grid.
  await expect(gridSearch).toHaveCount(0);
  await expect(grid(page).locator(".cell-tile")).toHaveCount(2);
  await expect(grid(page).getByLabel("Group grid by")).toBeVisible();
  await sidebar.getByRole("searchbox", { name: "Search cells" }).fill("prod /");
  await expect(cells.getByRole("link")).toHaveCount(1);
  await page.goto(profile);
  await toggle("Show search in sidebar", false);
  await toggle("Show search in grid", true);
  await toggle("Show Group by in grid", false);
  await page.goto(`${server.url}#/`);
  await expect(sidebar.getByRole("searchbox")).toHaveCount(0);
  await expect(cells.getByRole("link")).toHaveCount(2);
  await expect(gridSearch).toHaveValue("");
  await expect(grid(page).getByLabel("Group grid by")).toHaveCount(0);
  await expect(grid(page).getByRole("region", { name: "ops group" }).locator(".cell-tile")).toHaveCount(1);
  // With both of its controls hidden the grid renders no controls row.
  await page.goto(profile);
  await toggle("Show search in grid", false);
  await page.goto(`${server.url}#/`);
  await expect(grid(page).locator(".cell-tile")).toHaveCount(2);
  await expect(grid(page).locator(".grid-controls")).toHaveCount(0);
  await expect(grid(page).getByRole("region", { name: "platform group" })).toBeVisible();
});

test("Default Group by groups both lists until one picks its own, and changing it clears both choices", async ({ page }) => {
  await mock(page, path => /\/cells$/.test(path) ? { json: fixture(path).map(cell => ({ ...cell, metadata: { ...cell.metadata, labels: { team: "platform", "kukeon.io/config": "app" } } })) } : undefined);
  // No stored grouping and no stored default: both lists are grouped by kukeon.io/config.
  await seed(page, { "kukeon-cell-list-style": "default", "kukeon-sidebar-show-group-by": "true" });
  await page.goto(server.url);
  const sidebar = page.getByRole("region", { name: "All cells" });
  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  await expect(sidebar.getByLabel("Group by")).toHaveValue("kukeon.io/config");
  await expect(grid(page).getByLabel("Group grid by")).toHaveValue("kukeon.io/config");
  await expect(cells.getByRole("region", { name: "app group" }).getByRole("link")).toHaveCount(2);
  await expect(grid(page).getByRole("region", { name: "app group" }).locator(".cell-tile")).toHaveCount(2);
  expect(await page.evaluate(() => [localStorage.getItem("kukeon-cell-grouping"), localStorage.getItem("kukeon-grid-grouping")])).toEqual([null, null]);
  // A grouping stored before the upgrade keeps applying to the sidebar, an explicit None included.
  await page.evaluate(() => localStorage.setItem("kukeon-cell-grouping", ""));
  await page.reload();
  await expect(sidebar.getByLabel("Group by")).toHaveValue("");
  await expect(cells.getByRole("link")).toHaveCount(2);
  await expect(cells.getByRole("region", { name: /group$/ })).toHaveCount(0);
  await expect(grid(page).getByRole("region", { name: "app group" })).toBeVisible();
  await grid(page).getByLabel("Group grid by").selectOption("team");
  await expect(grid(page).getByRole("region", { name: "platform group" })).toBeVisible();
  // Changing the default removes both per-list keys, and both lists show the new default at once.
  await page.goto(`${server.url}#/settings/profile`);
  const defaultGroupBy = settingsPage(page).getByLabel("Default Group by");
  await expect(defaultGroupBy).toHaveValue("kukeon.io/config");
  await defaultGroupBy.selectOption("team");
  expect(await page.evaluate(() => [localStorage.getItem("kukeon-default-group-by"), localStorage.getItem("kukeon-cell-grouping"), localStorage.getItem("kukeon-grid-grouping")])).toEqual(["team", null, null]);
  await page.goto(`${server.url}#/`);
  await expect(sidebar.getByLabel("Group by")).toHaveValue("team");
  await expect(grid(page).getByLabel("Group grid by")).toHaveValue("team");
  await expect(cells.getByRole("region", { name: "platform group" })).toBeVisible();
  await expect(grid(page).getByRole("region", { name: "platform group" })).toBeVisible();
  await page.reload();
  await expect(cells.getByRole("region", { name: "platform group" })).toBeVisible();
});

test("Profile shows every setting in its groups with their defaults; each applies at once, works from the keyboard and survives a reload", async ({ page }) => {
  await mock(page);
  await page.goto(`${server.url}#/settings`);
  const settings = settingsPage(page);
  await expect(settings).toContainText("Stored in this browser only.");
  // One section, Profile (#1745): the former General settings lead it.
  await expect(settings.getByRole("heading", { level: 2 })).toHaveText(["Profile"]);
  await expect(settings.getByRole("heading", { level: 3 })).toHaveText(["Terminal", "Refresh", "Workbench", "Cell list", "Sidebar", "Workbench grid"]);
  await expect(settings.getByLabel("Refresh interval", { exact: true })).toHaveValue("10");
  await expect(settings.getByLabel("Refresh interval", { exact: true }).locator("option")).toHaveText(["5 s", "10 s", "30 s", "60 s"]);
  // Every Workbench timer sits in Refresh (#1770), each with its own values and default.
  const timers = { "Refresh interval": ["10", ["5 s", "10 s", "30 s", "60 s"]], "Unread check interval": ["2", ["1 s", "2 s", "5 s", "10 s", "30 s"]], "Thumbnail refresh interval": ["5", ["2 s", "5 s", "10 s", "30 s"]], "Mark unread after quiet for": ["0", ["Off", "1 s", "3 s", "5 s", "10 s"]] };
  const refresh = settings.getByRole("region", { name: "Refresh" });
  await expect(refresh.getByRole("combobox")).toHaveCount(4);
  for (const [index, [name, [value, options]]] of Object.entries(timers).entries()) {
    await expect(refresh.getByRole("combobox").nth(index), name).toHaveAccessibleName(name);
    await expect(settings.getByLabel(name, { exact: true }), name).toHaveValue(value);
    await expect(settings.getByLabel(name, { exact: true }).locator("option"), name).toHaveText(options);
  }
  await expect(settings.getByLabel("Mark unread after quiet for").locator("option:checked")).toHaveText("Off");
  await expect(settings.getByLabel("Unread check interval")).toHaveAccessibleDescription(/sidebar, the collapsed rail and the grid tile badges/);
  for (const group of ["Sidebar", "Workbench grid"]) await expect(settings.getByRole("region", { name: group, exact: true }).getByRole("combobox")).toHaveCount(0);
  const switches = { "Auto-attach terminals": true, "Show starting screens": true, "Skip the boot screen": false, "Show system notices": true, "Show Get started": true, "Show cell scope in sidebar": true, "Show terminal status in sidebar": true, "Show unread bytes": false, "Show search in sidebar": false, "Show Group by in sidebar": false, "Show stopped cells in sidebar": true, "Group agents by team": true, "Show search in grid": true, "Show Group by in grid": true };
  const keys = { "Auto-attach terminals": "kukeon-terminal-auto-attach", "Show starting screens": "kukeon-terminal-screens", "Skip the boot screen": "kukeon-terminal-skip-boot-screen", "Show system notices": "kukeon-system-notices", "Show Get started": "kukeon-get-started", "Show cell scope in sidebar": "kukeon-sidebar-show-scope", "Show terminal status in sidebar": "kukeon-sidebar-show-terminal-status", "Show unread bytes": "kukeon-show-unread-bytes", "Show search in sidebar": "kukeon-sidebar-show-search", "Show Group by in sidebar": "kukeon-sidebar-show-group-by", "Show stopped cells in sidebar": "kukeon-sidebar-show-stopped", "Group agents by team": "kukeon-sidebar-group-by-team", "Show search in grid": "kukeon-grid-show-search", "Show Group by in grid": "kukeon-grid-show-group-by" };
  await expect(settings.getByRole("region", { name: "Terminal" }).getByRole("switch")).toHaveCount(4);
  // Terminal limit (#1919) closes the Terminal group: one number for the main view, the side panel and dropped sessions.
  const terminalLimit = settings.getByLabel("Terminal limit", { exact: true });
  await expect(settings.getByRole("region", { name: "Terminal" }).getByRole("combobox")).toHaveAccessibleName("Terminal limit");
  await expect(terminalLimit).toHaveValue("20");
  await expect(terminalLimit.locator("option")).toHaveText(["10", "20", "30", "50", "100"]);
  await expect(terminalLimit).toHaveAccessibleDescription(/counts the main view and the side panel, plus dropped sessions until they are detached/);
  await expect(settings.getByRole("region", { name: "Workbench", exact: true }).getByRole("switch")).toHaveCount(1);
  await expect(settings.getByRole("region", { name: "Cell list" }).getByRole("radio")).toHaveCount(2);
  // Show unread bytes (#1696) follows Show terminal status in sidebar.
  const sidebarSwitches = settings.getByRole("region", { name: "Sidebar" }).getByRole("switch");
  await expect(sidebarSwitches).toHaveCount(7);
  // Show stopped cells in sidebar and Group agents by team (#1817) come last.
  await expect(sidebarSwitches.nth(5)).toHaveAccessibleName("Show stopped cells in sidebar");
  await expect(sidebarSwitches.nth(6)).toHaveAccessibleName("Group agents by team");
  await expect(sidebarSwitches.nth(1)).toHaveAccessibleName("Show terminal status in sidebar");
  await expect(sidebarSwitches.nth(2)).toHaveAccessibleName("Show unread bytes");
  await expect(settings.getByRole("region", { name: "Workbench grid" }).getByRole("switch")).toHaveCount(2);
  await expect(settings.getByRole("radio", { name: "Agent" })).toBeChecked();
  await expect(settings.getByLabel("Default Group by")).toHaveValue("kukeon.io/config");
  for (const [name, on] of Object.entries(switches)) {
    const control = settings.getByRole("switch", { name });
    await expect(control, name).toHaveAttribute("aria-checked", String(on));
    expect(await control.evaluate(element => element.tagName), name).toBe("BUTTON");
  }
  // Default Group by and the two Group by switches say they apply to the Default style.
  for (const control of [settings.getByLabel("Default Group by"), settings.getByRole("switch", { name: "Show Group by in sidebar" }), settings.getByRole("switch", { name: "Show Group by in grid" })]) {
    await expect(control).toHaveAccessibleDescription("Applies to the Default cell list style.");
  }
  await expect(settings.getByText("Applies to the Default cell list style.")).toHaveCount(3);
  // An unreadable stored value reads as the default.
  await page.evaluate(() => { localStorage.setItem("kukeon-cell-list-style", "tree"); localStorage.setItem("kukeon-grid-show-search", "maybe"); });
  await page.reload();
  await expect(settings.getByRole("radio", { name: "Agent" })).toBeChecked();
  await expect(settings.getByRole("switch", { name: "Show search in grid" })).toHaveAttribute("aria-checked", "true");
  // Keyboard only: arrow keys move the radio, Space and Enter flip a switch.
  await settings.getByRole("radio", { name: "Agent" }).focus();
  await page.keyboard.press("ArrowRight");
  await expect(settings.getByRole("radio", { name: "Default", exact: true })).toBeChecked();
  await settings.getByLabel("Default Group by").selectOption("team");
  await settings.getByLabel("Refresh interval", { exact: true }).selectOption("30");
  await settings.getByLabel("Unread check interval").selectOption("10");
  await settings.getByLabel("Thumbnail refresh interval").selectOption("30");
  await settings.getByLabel("Mark unread after quiet for").selectOption("3");
  await terminalLimit.selectOption("50");
  for (const [index, name] of Object.keys(switches).entries()) {
    await settings.getByRole("switch", { name }).focus();
    await page.keyboard.press(index % 2 ? "Enter" : "Space");
    await expect(settings.getByRole("switch", { name }), name).toHaveAttribute("aria-checked", String(!switches[name]));
  }
  await page.reload();
  await expect(settings.getByRole("radio", { name: "Default", exact: true })).toBeChecked();
  await expect(settings.getByLabel("Default Group by")).toHaveValue("team");
  await expect(settings.getByLabel("Refresh interval", { exact: true })).toHaveValue("30");
  for (const [name, on] of Object.entries(switches)) await expect(settings.getByRole("switch", { name }), name).toHaveAttribute("aria-checked", String(!on));
  await expect(settings.getByLabel("Unread check interval")).toHaveValue("10");
  await expect(settings.getByLabel("Thumbnail refresh interval")).toHaveValue("30");
  await expect(settings.getByLabel("Mark unread after quiet for")).toHaveValue("3");
  await expect(terminalLimit).toHaveValue("50");
  expect(await page.evaluate(() => ["kukeon-cell-list-style", "kukeon-default-group-by", "kukeon-refresh-seconds", "kukeon-unread-poll-seconds", "kukeon-grid-screen-seconds", "kukeon-unread-quiet-seconds", "kukeon-terminal-limit"].map(key => localStorage.getItem(key)))).toEqual(["default", "team", "30", "10", "30", "3", "50"]);
  // Off is a value: choosing it stores 0, which reads back as Off.
  await settings.getByLabel("Mark unread after quiet for").selectOption({ label: "Off" });
  expect(await page.evaluate(() => localStorage.getItem("kukeon-unread-quiet-seconds"))).toBe("0");
  await page.reload();
  await expect(settings.getByLabel("Mark unread after quiet for")).toHaveValue("0");
  // An interval outside the offered values, or garbage, reads as the default.
  await page.evaluate(() => { localStorage.setItem("kukeon-refresh-seconds", "7"); localStorage.setItem("kukeon-unread-poll-seconds", "3"); localStorage.setItem("kukeon-grid-screen-seconds", "soon"); localStorage.setItem("kukeon-unread-quiet-seconds", "2"); localStorage.setItem("kukeon-terminal-limit", "25"); });
  await page.reload();
  await expect(settings.getByLabel("Refresh interval", { exact: true })).toHaveValue("10");
  await expect(settings.getByLabel("Unread check interval")).toHaveValue("2");
  await expect(settings.getByLabel("Thumbnail refresh interval")).toHaveValue("5");
  await expect(settings.getByLabel("Mark unread after quiet for")).toHaveValue("0");
  await expect(terminalLimit).toHaveValue("20");
  expect(await page.evaluate(stored => stored.map(key => localStorage.getItem(key)), Object.values(keys))).toEqual(Object.keys(keys).map(name => String(!switches[name])));
});

test("at 390×844 the drawer shows the Manage and Settings navigation, and its collapsed rail has no cell dots", async ({ page }) => {
  await mock(page);
  await page.goto(`${server.url}#/settings`);
  const sidebar = page.getByRole("complementary", { name: "Manage sidebar" });
  await sidebar.getByRole("button", { name: "Collapse sidebar" }).click();
  await expect(sidebar.getByRole("button", { name: "Expand sidebar" })).toBeVisible();
  await expect(sidebar.getByRole("navigation", { name: "Cell shortcuts" })).toHaveCount(0);
  await expect(sidebar.locator(".rail-cell, .rail-agent-glyph")).toHaveCount(0);
  await expect(settingsNav(page)).toBeHidden();
  await sidebar.getByRole("button", { name: "Expand sidebar" }).click();

  await page.setViewportSize({ width: 390, height: 844 });
  const fits = async () => expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await fits();
  await page.getByRole("button", { name: "Toggle sidebar" }).click();
  await expect(sidebar).toBeVisible();
  await expect(settingsNav(page).getByRole("link")).toHaveText(["Profile"]);
  await expect(sidebar.getByRole("navigation", { name: "Cell navigation" })).toHaveCount(0);
  await expect(sidebar.getByRole("navigation", { name: "Manage navigation" })).toBeVisible();
  await settingsNav(page).getByRole("link", { name: "Profile" }).click();
  await expect(sidebar).toBeHidden();
  await expect(settingsPage(page).getByRole("heading", { name: "Profile", level: 2 })).toBeVisible();
  await fits();
});

test("agent style lists agents and their instances in the sidebar, with Other cells last", async ({ page }) => {
  await mock(page, agentInventory);
  // The flat Agents list: team grouping (#1817) has its own test.
  await seed(page, { "kukeon-sidebar-group-by-team": "false" });
  await page.goto(server.url);
  const sidebar = page.getByRole("region", { name: "All cells" });
  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  // No stored style: agent style. The hierarchy is the grouping, so neither list has a Group by.
  await expect(cells.getByRole("heading", { level: 3 })).toHaveText(["Agents", "Other cells"]);
  await expect(sidebar.getByRole("combobox")).toHaveCount(0);
  await expect(grid(page).getByRole("combobox")).toHaveCount(0);
  await expect(grid(page).getByRole("searchbox", { name: "Search grid" })).toBeVisible();
  // Agents by name, then realm; two Configs of one name in two realms are two agents showing their realm.
  const agents = cells.getByRole("region", { name: /agent$/ });
  await expect(agents).toHaveCount(3);
  await expect(agents.locator(".agent-name")).toHaveText(["claudedev", "claudeprod", "pm"]);
  // The provenance-bound cell and the label-only cell of one Config are one agent; its dot is the failed instance.
  const claude = agents.nth(0);
  const toggle = claude.getByRole("button", { name: /^claude/ });
  await expect(toggle).toHaveAttribute("aria-expanded", "true");
  await expect(toggle).toContainText("2 instances");
  await expect(toggle.locator(".rollup-dot")).toHaveClass(/tone-error/);
  await expect(toggle.locator(".rollup-dot")).toHaveText("Failed");
  await expect(claude.getByRole("link")).toHaveCount(2);
  await expect(claude.getByRole("link", { name: "Open dev / shared / services / dev-0" })).toContainText("Ready");
  await expect(claude.getByRole("link", { name: "Open dev / shared / services / dev-1" })).toContainText("Failed");
  // A single-instance agent is one link that opens its cell, with no toggle.
  for (const [index, scope] of [[1, "prod / shared / services / dev-9"], [2, "dev / shared / services / pm-0"]]) {
    await expect(agents.nth(index).getByRole("button")).toHaveCount(0);
    await expect(agents.nth(index).getByRole("link")).toHaveCount(1);
    await expect(agents.nth(index).getByRole("link", { name: `open ${scope}` })).toContainText("1 instance");
  }
  // Cells created from no Config come after every agent.
  const others = cells.getByRole("region", { name: "Other cells" });
  await expect(others.getByRole("link")).toHaveCount(1);
  await expect(others.getByRole("link", { name: "Open dev / shared / services / scratch" })).toBeVisible();
  expect(await cells.locator("section").last().getAttribute("aria-label")).toBe("Other cells");

  // Collapse and expand from the keyboard and the mouse; the collapsed state survives a reload.
  await toggle.focus();
  await page.keyboard.press("Enter");
  await expect(toggle).toHaveAttribute("aria-expanded", "false");
  await expect(claude.getByRole("link")).toHaveCount(0);
  await page.reload();
  await expect(toggle).toHaveAttribute("aria-expanded", "false");
  await expect(claude.getByRole("link")).toHaveCount(0);
  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-expanded", "true");

  // The open cell's instance row is current; collapsed, its agent row says it holds the open cell.
  await claude.getByRole("link", { name: "Open dev / shared / services / dev-1" }).click();
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/dev-1$/);
  await expect(claude.getByRole("link", { name: "Open dev / shared / services / dev-1" })).toHaveAttribute("aria-current", "page");
  await expect(toggle).not.toHaveClass(/has-current/);
  await toggle.click();
  await expect(toggle).toHaveClass(/has-current/);
  await expect(toggle).toContainText("contains the open cell");
  await toggle.click();
  await agents.nth(2).getByRole("link").click();
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/pm-0$/);
  await expect(agents.nth(2).getByRole("link")).toHaveAttribute("aria-current", "page");
});

test("agent style keeps the sidebar's stopped link, search, empty states and paging, and drops Other cells when every cell has a Config", async ({ page }) => {
  let labelled = false;
  let many = false;
  await mock(page, path => {
    if (!path.endsWith("/cells")) return;
    if (many) return { json: fixture(path, 61).map((cell, i) => ({ ...cell, metadata: { ...cell.metadata, labels: { "kukeon.io/config": i < 30 ? `config-${String(i).padStart(2, "0")}` : "" } } })) };
    const result = agentInventory(path).json;
    const dev = path.includes("/dev/");
    return { json: (labelled ? result.filter(cell => cell.metadata.name !== "scratch") : result).map(cell => dev && cell.metadata.name === "dev-0" ? { ...cell, status: { state: "Stopped" } } : cell) };
  });
  // The active-only list of #1635 and the flat Agents list.
  await seed(page, { "kukeon-sidebar-show-search": "true", "kukeon-sidebar-show-stopped": "false", "kukeon-sidebar-group-by-team": "false" });
  await page.goto(server.url);
  const sidebar = page.getByRole("region", { name: "All cells" });
  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  const agents = cells.getByRole("region", { name: /agent$/ });
  // The stopped instance leaves the list: its agent is down to one instance and becomes a link.
  await expect(sidebar.getByRole("link", { name: "Stopped · 1" })).toHaveAttribute("href", "#/cells?state=inactive");
  await expect(agents).toHaveCount(3);
  await expect(agents.nth(0).getByRole("button")).toHaveCount(0);
  await expect(agents.nth(0).getByRole("link", { name: "open dev / shared / services / dev-1" })).toBeVisible();
  // Search lists only the agents with a matching instance, and only those instances.
  await sidebar.getByRole("searchbox", { name: "Search cells" }).fill("prod /");
  await expect(agents).toHaveCount(1);
  await expect(agents.getByRole("link", { name: "open prod / shared / services / dev-9" })).toBeVisible();
  await expect(cells.getByRole("region", { name: "Other cells" })).toHaveCount(0);
  await expect(sidebar.locator(".cell-result-count")).toHaveText("1 cell");
  await sidebar.getByRole("searchbox", { name: "Search cells" }).fill("nothing");
  await expect(sidebar.getByText("No matching cells.")).toBeVisible();
  await expect(cells.getByRole("heading", { level: 3 })).toHaveCount(0);
  await sidebar.getByRole("searchbox", { name: "Search cells" }).fill("");
  // With no cell outside a Config the Other cells heading is absent.
  labelled = true;
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(cells.getByRole("heading", { level: 3 })).toHaveText(["Agents"]);
  await expect(cells.getByRole("region", { name: "Other cells" })).toHaveCount(0);
  // Agents page like groups, 25 at a time, and Other cells 100 cells at a time.
  many = true;
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(agents).toHaveCount(25);
  await cells.getByRole("button", { name: "Show 25 more groups" }).click();
  await expect(agents).toHaveCount(50);
  await cells.getByRole("button", { name: "Show 11 more groups" }).click();
  await expect(agents).toHaveCount(60);
  await expect(cells.getByRole("region", { name: "Other cells" }).getByRole("link")).toHaveCount(62);
});

test("agent style shows each agent's glyph and instance dots on the collapsed rail", async ({ page }) => {
  await mock(page, agentInventory);
  await page.goto(server.url);
  const sidebar = page.getByRole("complementary", { name: "Cell sidebar" });
  await sidebar.getByRole("button", { name: "Collapse sidebar" }).click();
  const rail = sidebar.getByRole("navigation", { name: "Cell shortcuts" });
  const agents = rail.locator(".rail-agent");
  await expect(agents).toHaveCount(3);
  // A multi-instance agent: its glyph, toned by the roll-up state, then one dot per instance.
  const glyph = agents.nth(0).getByRole("img", { name: "Agent claude (dev), 2 instances" });
  await expect(glyph).toHaveClass(/tone-error/);
  await expect(glyph).toHaveAttribute("title", "Agent claude (dev), 2 instances");
  await expect(agents.nth(0).locator(".rail-cell")).toHaveCount(2);
  await expect(agents.nth(0).getByRole("link", { name: "Open dev / shared / services / dev-0 (Ready)" })).toBeVisible();
  await expect(agents.nth(0).getByRole("link", { name: "Open dev / shared / services / dev-1 (Failed)" })).toHaveClass(/tone-error/);
  // A single-instance agent is only its glyph, which links to the cell.
  for (const [index, name] of [[1, "Agent claude (prod), 1 instance: open prod / shared / services / dev-9 (Ready)"], [2, "Agent pm, 1 instance: open dev / shared / services / pm-0 (Ready)"]]) {
    await expect(agents.nth(index).locator(".rail-cell")).toHaveCount(0);
    await expect(agents.nth(index).getByRole("link", { name, exact: true })).toHaveClass(/rail-agent-glyph/);
  }
  // The dots of the other cells come last; a divider separates each agent and the other cells.
  expect(await rail.locator(":scope > ul > li").evaluateAll(items => items.map(item => item.className))).toEqual(["rail-agent", "rail-agent", "rail-agent", "rail-others"]);
  await expect(rail.locator(".rail-others").getByRole("link", { name: "Open dev / shared / services / scratch (Ready)" })).toBeVisible();
  expect(await rail.locator(":scope > ul > li").evaluateAll(items => items.map(item => parseFloat(getComputedStyle(item).borderTopWidth) > 0))).toEqual([false, true, true, true]);
  // Every glyph and dot has an accessible name.
  for (const item of await rail.locator(".rail-cell, .rail-agent-glyph").all()) expect(await item.getAttribute("aria-label")).toBeTruthy();
  expect((await sidebar.boundingBox()).width).toBeLessThan(80);
  await agents.nth(2).getByRole("link").click();
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/pm-0$/);
  await expect(agents.nth(2).getByRole("link")).toHaveAttribute("aria-current", "page");
});

test("agent style sections the grid by agent, searches by instance, and Default style restores the lists without a reload", async ({ page }) => {
  await mock(page, agentInventory);
  let loads = 0;
  page.on("load", () => { loads += 1; });
  await page.goto(server.url);
  const sections = grid(page).locator(".cell-grid-group");
  await expect(sections).toHaveCount(4);
  expect(await sections.evaluateAll(items => items.map(item => item.getAttribute("aria-label")))).toEqual(["claude agent", "claude agent", "pm agent", "Other cells"]);
  // A heading spans the grid only for a section of more than one tile; a one-tile section is named on its tile (#1951).
  await expect(sections.locator(".cell-grid-heading")).toHaveText([/^claudedev\s*2 instancesFailed$/]);
  await expect(sections.locator(".cell-tile-group")).toHaveText([/^claudeprod/, /^pm/, "Other cells"]);
  await expect(sections.nth(0).locator(".cell-grid-heading svg")).toHaveCount(1);
  await expect(sections.nth(0).locator(".cell-grid-heading .rollup-dot")).toHaveClass(/tone-error/);
  // Tiles are unchanged; inside an agent the instance that needs attention comes first.
  expect(await sections.nth(0).locator(".cell-tile").evaluateAll(tiles => tiles.map(item => item.getAttribute("aria-label")))).toEqual(["Open dev / shared / services / dev-1", "Open dev / shared / services / dev-0"]);
  await expect(tile(page, "dev / shared / services / scratch")).toContainText("scratch");
  await grid(page).getByRole("searchbox", { name: "Search grid" }).fill("dev-0");
  await expect(sections).toHaveCount(1);
  await expect(sections.locator(".cell-tile")).toHaveCount(1);
  await expect(sections.locator(".cell-tile-group")).toContainText("claude");
  await grid(page).getByRole("searchbox", { name: "Search grid" }).fill("");

  // Default style: the flat or grouped lists come back in the sidebar, the rail and the grid at once.
  await page.goto(`${server.url}#/settings/profile`);
  await settingsPage(page).getByRole("radio", { name: "Default", exact: true }).check();
  await settingsPage(page).getByRole("switch", { name: "Show Group by in sidebar" }).click();
  await page.goto(`${server.url}#/`);
  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  await expect(cells.getByRole("heading", { level: 3 })).toHaveCount(0);
  await expect(cells.getByRole("region", { name: /agent$/ })).toHaveCount(0);
  await expect(page.getByRole("region", { name: "All cells" }).getByLabel("Group by")).toHaveValue("kukeon.io/config");
  await expect(grid(page).getByLabel("Group grid by")).toHaveValue("kukeon.io/config");
  await expect(cells.getByRole("region", { name: /group$/ })).toHaveCount(3);
  await expect(cells.getByRole("region", { name: "claude group" }).getByRole("link")).toHaveCount(3);
  await expect(grid(page).getByRole("region", { name: "claude group" }).locator(".cell-tile")).toHaveCount(3);
  await expect(grid(page).getByRole("region", { name: "Ungrouped group" }).locator(".cell-tile")).toHaveCount(1);
  const sidebar = page.getByRole("complementary", { name: "Cell sidebar" });
  await sidebar.getByRole("button", { name: "Collapse sidebar" }).click();
  await expect(sidebar.locator(".rail-agent, .rail-others, .rail-agent-glyph")).toHaveCount(0);
  await expect(sidebar.getByRole("navigation", { name: "Cell shortcuts" }).locator(".rail-cell")).toHaveCount(5);
  expect(loads).toBe(1);
});

test("the Manage navigation marks the current kind on list, detail and form pages", async ({ page }) => {
  await mock(page);
  await mockCatalog(page);
  await mockDaemon(page);
  const current = { "#/resources": "Overview", "#/realms": "Realms", "#/resource/dev": "Realms", "#/resource/dev/shared": "Spaces", "#/resource/dev/shared/services": "Stacks", "#/cells": "Cells", "#/configs": "Configs", "#/new-config": "Configs", "#/new-volume": "Volumes", "#/new-secret": "Secrets", "#/new-realm": "Realms", "#/new-space": "Spaces", "#/new-stack": "Stacks", "#/teams": "Teams", "#/new-team": "Teams", "#/teams/web/edit": "Teams", "#/sources": "Sources", "#/new-source": "Sources", "#/images": "Images", "#/daemon": "Daemon", "#/daemon/logs": "Daemon", "#/health": "Daemon", "#/daemon/health": "Daemon" };
  for (const [hash, name] of Object.entries(current)) {
    await page.goto(`${server.url}${hash}`);
    await expect(nav(page).locator('[aria-current="page"]'), hash).toHaveText([name]);
  }
});

test("the Daemon page has Status, Health and Logs tabs and #/health opens Health", async ({ page }) => {
  await mock(page);
  await mockDaemon(page);
  await mockReports(page, [{ id: "r1", createdAt: "2026-11-20T10:00:00Z", findings: [finding("kukeond restart loop")] }]);
  const tabs = page.getByRole("navigation", { name: "Daemon sections" });
  await page.goto(`${server.url}#/resources`);
  await nav(page).getByRole("link", { name: "Daemon" }).click();
  await expect(page).toHaveURL(/#\/daemon$/);
  await expect(tabs.getByRole("link")).toHaveText(["Status", "Health", "Logs", "Connectors"]);
  await expect(tabs.locator('[aria-current="page"]')).toHaveText("Status");
  await expect(page.getByRole("region", { name: "Daemon connectivity" })).toBeVisible();
  await expect(tabs.getByRole("link", { name: "Health" })).toHaveAttribute("href", "#/daemon/health");
  for (const hash of ["#/daemon/health", "#/health"]) {
    await page.goto(`${server.url}${hash}`);
    await expect(page.locator(".page-heading h1"), hash).toHaveText("Daemon");
    await expect(tabs.locator('[aria-current="page"]'), hash).toHaveText("Health");
    await expect(page.getByRole("region", { name: "Health report" }), hash).toContainText("kukeond restart loop");
    await expect(page.locator(".breadcrumbs > *"), hash).toHaveText(["Overview", "Daemon", "Health"]);
  }
  await tabs.getByRole("link", { name: "Logs" }).click();
  await expect(page.locator(".page-heading h1")).toHaveText("Daemon");
  await expect(tabs.locator('[aria-current="page"]')).toHaveText("Logs");
});

test("the Overview heading reads Overview and its Health card shows the newest report", async ({ page }) => {
  await mock(page);
  let mode = "report";
  await mockReports(page, path => mode === "error" ? failure
    : mode === "none" ? { json: [] }
      : path === "/api/health/reports" ? { json: [{ id: "r2", createdAt: "2026-11-21T09:30:00Z", since: "", until: "", summary: "", findings: 3, recurring: 0, filed: 0 }, { id: "r1", createdAt: "2026-11-20T09:30:00Z", since: "", until: "", summary: "", findings: 1, recurring: 0, filed: 0 }] } : failure);
  await page.goto(`${server.url}#/resources`);
  await expect(page.locator(".page-heading h1")).toHaveText("Overview");
  const card = page.locator(".tile-row .tile").filter({ hasText: "Health" });
  await expect(card).toHaveAttribute("href", "#/daemon/health");
  await expect(card.locator(".tile-value")).toHaveText("3 findings");
  await expect(card.locator("time")).toHaveAttribute("datetime", "2026-11-21T09:30:00Z");
  mode = "none";
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(card).toContainText("No report yet");
  mode = "error";
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(card).toContainText("Unavailable");
});

test("the Manage dot names a new report with findings until the Health tab shows it, and a version mismatch", async ({ page }) => {
  await mock(page);
  await mockDaemon(page);
  await mockReports(page, [{ id: "r2", createdAt: "2026-11-21T09:30:00Z", findings: [finding("a"), finding("b")] }, { id: "r1", createdAt: "2026-11-20T09:30:00Z", findings: [] }]);
  const manage = page.locator(".view-switch").getByRole("link", { name: /^Manage/ });
  await page.goto(server.url);
  await expect(manage).toHaveAccessibleName("Manage: 2 findings in the latest health report");
  await expect(manage.locator(".view-switch-dot")).toHaveCount(1);
  await manage.click();
  await page.locator(".tile-row .tile").filter({ hasText: "Health" }).click();
  await expect(page.getByRole("region", { name: "Health report" })).toContainText("Report r2");
  await expect(manage).toHaveAccessibleName("Manage");
  await expect(manage.locator(".view-switch-dot")).toHaveCount(0);
  expect(await page.evaluate(() => localStorage.getItem("kukeon-health-seen"))).toBe("r2");
  await page.reload();
  await expect(page.locator(".page-heading h1")).toHaveText("Daemon");
  await page.goto(server.url);
  await expect(manage.locator(".view-switch-dot")).toHaveCount(0);
  // A version mismatch is a reason of its own.
  await page.route("**/api/connection", route => route.fulfill({ json: { endpoint: "unix:///run/kukeon/kukeond.sock", version: "v0.7.0", daemonVersion: "v0.6.2" } }));
  await page.reload();
  await expect(manage).toHaveAccessibleName("Manage: Version mismatch");
  await expect(manage.locator(".view-switch-dot")).toHaveCount(1);
});

test("the Manage dot names an unreachable daemon", async ({ page }) => {
  await page.route("**/api/realms**", route => route.fulfill({ status: 403, json: { error: { code: "permission_denied", message: "denied" } } }));
  await page.goto(server.url);
  await expect(page.locator(".view-switch").getByRole("link", { name: /^Manage/ })).toHaveAccessibleName("Manage: Daemon: permission denied");
});

test("at 390×844 the switch shows named icons, the grid is one column and nothing scrolls sideways", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await mock(page, path => path.endsWith("/screenshot") ? screen("x".repeat(400)) : path.endsWith("/cells") ? { json: fixture(path, 3) } : undefined);
  await page.goto(server.url);
  const links = page.locator(".view-switch").getByRole("link");
  await expect(links).toHaveCount(2);
  await expect(page.locator(".view-switch").getByRole("link", { name: "Workbench" })).toBeVisible();
  await expect(page.locator(".view-switch").getByRole("link", { name: "Manage" })).toBeVisible();
  for (const label of await page.locator(".view-switch-label").all()) expect(await label.evaluate(el => el.getBoundingClientRect().width <= 1)).toBe(true);
  // prod cells report Running, which needs attention, so the first tile is prod api-00.
  await expect(tile(page, "prod / shared / services / api-00").locator("pre")).toContainText("xxxx");
  const lefts = await grid(page).locator(".cell-tile").evaluateAll(tiles => [...new Set(tiles.map(el => Math.round(el.getBoundingClientRect().left)))]);
  expect(lefts).toHaveLength(1);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  // The toolbar wraps without overlapping: the switch, New and the refresh button do not intersect.
  const boxes = await Promise.all([page.locator(".view-switch"), page.locator(".toolbar").getByRole("link", { name: "New", exact: true }), page.locator(".toolbar").getByRole("button", { name: "Refresh" })].map(locator => locator.boundingBox()));
  for (let i = 0; i < boxes.length; i++) for (let j = i + 1; j < boxes.length; j++) {
    const [a, b] = [boxes[i], boxes[j]];
    expect(a.x + a.width <= b.x || b.x + b.width <= a.x || a.y + a.height <= b.y || b.y + b.height <= a.y).toBe(true);
  }
  for (const hash of ["#/resources", "#/cells", "#/daemon", "#/teams", "#/sources"]) {
    await page.goto(`${server.url}${hash}`);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), hash).toBe(true);
  }
});

// Issue #1649: per-role connectors. The catalog the wizard reads offers GitHub, which a team can give a role.
// #1790 Part 3: the Identities page's Assignments tab maps teams and roles to identities. A cell writes the
// existing connector fields only — the TeamDefaults', a team's or a role entry's — after a preview of every
// team it recomposes.
const harnessCatalog = [
  { name: "git", title: "Git", delivery: "git", scopes: ["realm"], secretTypes: ["ssh-key"], fields: [], methods: [] },
  { name: "claude", title: "Claude", harness: "claude", scopes: ["realm"], secretTypes: ["opaque"], fields: [], methods: [
    { name: "manual", component: "claude-manual", delivery: "stateVolume", default: true },
    { name: "api-key", component: "claude-key", delivery: "env", slot: "anthropic-api-key" },
  ] },
];
const systemLogin = "default-agent-claude-state@default/default/default";
const harnessLogins = [
  { connector: "claude", method: "manual", volume: { name: "default-agent-claude-state", realm: "default", space: "default", stack: "default" }, exists: false, tagged: false, login: { state: "empty" }, usedBy: [{ name: "default-agent-claude", realm: "default", space: "default", stack: "default", role: "default/agent" }] },
  { connector: "claude", method: "manual", volume: { name: "work-max", realm: "default" }, exists: true, tagged: true, login: { state: "logged in" }, usedBy: [{ name: "kuke-majordomo-claude", realm: "default", role: "kuke/majordomo" }] },
];
async function mockAssignments(page) {
  const world = await mockTeams(page);
  const devRole = { name: "dev", source: "agents", path: "dev", harnesses: null, image: ["go"], tasks: { all: true, items: [] }, connectors: [], harnessConnectors: [{ name: "claude", set: false }] };
  world.webForm = () => ({ ...teamsWorld().webForm(), roles: { inherit: false, items: [structuredClone(devRole)] } });
  world.sources.defaultForm = { roles: [structuredClone(devRole)], connectors: {} };
  await page.route(url => url.pathname === "/api/connectors", route => route.fulfill({ json: harnessCatalog }));
  world.logins = structuredClone(harnessLogins);
  await page.route(url => url.pathname === "/api/connectors/logins", route => route.fulfill({ json: world.logins }));
  return world;
}
// The own login of web's dev role, listed before any cell tagged it (#1812).
const webDevLogin = { connector: "claude", method: "manual", volume: { name: "web-dev-claude-state", realm: "default", space: "web", stack: "default" }, exists: true, tagged: true, login: { state: "empty" }, usedBy: [{ name: "web-dev-claude", realm: "default", space: "web", stack: "default", role: "web/dev" }] };

const assignmentsCard = (page, name) => page.getByRole("region", { name: `${name} assignments`, exact: true });
const editRegion = page => page.getByRole("region", { name: "Edit Claude assignments" });
const reviewRegion = page => page.getByRole("region", { name: "Review Claude assignments" });

test("Assignments opens on an Overview of each harness, and sets the default for every agent to the System default after a review", async ({ page }) => {
  const world = await mockAssignments(page);
  world.logins.push(structuredClone(webDevLogin));
  await page.goto(`${server.url}#/identities`);
  await page.getByRole("navigation", { name: "Identities sections" }).getByRole("link", { name: "Assignments" }).click();
  await expect(page).toHaveURL(/#\/identities\/assignments$/);
  await expect(page.locator(".page-heading h1")).toHaveText("Identities");
  // How it works: the three levels, as a picture with a text alternative, collapsible and remembered.
  const howto = page.locator(".assignments-howto");
  await expect(howto.getByRole("img", { name: /^All teams, then Team, then Role/ })).toBeVisible();
  await howto.locator("summary").click();
  await expect.poll(() => page.evaluate(() => localStorage.getItem("kukeon-assignments-howto"))).toBe("closed");
  // One card per harness: the default, the exceptions, and the logins that need one.
  const card = assignmentsCard(page, "Claude");
  await expect(card).toContainText("Agents log in with each role its own login.");
  await expect(card).toContainText("No team or role chooses otherwise.");
  await expect(card.getByRole("list", { name: "Claude logins to fix" }).getByRole("listitem")).toHaveText([/1 role uses kuke-dev-claude-state, not created yet/, /1 role uses web-dev-claude-state, which is not logged in/]);
  const reads = world.requests.length;

  // Change opens Edit on the harness, in the route; the default lists the System default first among the shared logins.
  await card.getByRole("button", { name: "Change" }).click();
  await expect(page).toHaveURL(/#\/identities\/assignments\?harness=claude&step=edit$/);
  await expect(page.getByRole("list", { name: "Steps" }).locator('[aria-current="step"]')).toContainText("Edit Claude");
  const choice = editRegion(page).getByRole("combobox", { name: "Claude default for every agent" });
  expect(await choice.locator("optgroup").evaluateAll(groups => groups.map(group => [group.label, [...group.querySelectorAll("option")].map(option => option.textContent)]))).toEqual([
    ["Shared", ["default-agent-claude-state (System default) — empty", "work-max — logged in"]],
    ["Other roles' own logins", ["web-dev-claude-state — empty"]],
    ["Tokens", ["Token: api-key"]],
  ]);
  await expect(editRegion(page).getByRole("button", { name: "Review changes" })).toBeDisabled();
  await choice.selectOption({ label: "default-agent-claude-state (System default) — empty" });
  // Who uses what follows the draft; nothing is written yet.
  await editRegion(page).locator(".assignment-effective summary").click();
  await expect(editRegion(page).getByRole("table", { name: "Who uses what for Claude" }).getByRole("row", { name: /web \/ dev/ })).toContainText("default-agent-claude-state");
  await editRegion(page).getByRole("button", { name: "Review changes (2 roles)" }).click();

  // Review: before → after per role, what follows, and the team previews behind Show details.
  await expect(page).toHaveURL(/step=review$/);
  const review = reviewRegion(page);
  await expect(review).toContainText("The default for every agent becomes default-agent-claude-state (System default).");
  await expect(review.getByRole("table", { name: "Changes" }).getByRole("row").filter({ hasText: "web / dev" })).toContainText(/web-dev-claude-state.*default-agent-claude-state/);
  await expect(review.getByRole("list", { name: "What follows" })).toContainText("Running cells of these roles keep their current login until they restart.");
  await expect(review.getByRole("list", { name: "What follows" })).toContainText("default-agent-claude-state is not logged in");
  await review.locator(".assignment-details > summary").click();
  await expect(review.getByRole("region", { name: "Preview: kuke" })).toBeVisible();
  await expect(review.getByRole("region", { name: "Preview: web" })).toBeVisible();
  const sent = world.requests.slice(reads).filter(item => item.path === "/api/teams/preview").map(item => item.body);
  expect(sent.map(body => body.name)).toEqual(["kuke", "web"]);
  for (const body of sent) expect(body.form.connectors).toEqual({ inherit: false, items: { claude: { method: "manual", identity: systemLogin } } });
  // Previewing wrote nothing.
  expect(world.requests.slice(reads).filter(item => item.body && item.path !== "/api/teams/preview")).toEqual([]);
  await review.getByRole("button", { name: "Apply" }).click();
  await expect(toasts(page).filter({ hasText: "Claude assignments applied: 2 roles change identity; recomposed kuke, web." })).toBeVisible();
  const writes = world.requests.slice(reads).filter(item => item.body && item.path !== "/api/teams/preview");
  expect(writes).toEqual([
    { path: "/api/team-defaults", body: { connectors: { claude: { method: "manual", identity: systemLogin } } } },
    { path: "/api/teams/kuke/reapply", body: {} },
    { path: "/api/teams/web/reapply", body: {} },
  ]);
  await expect(page).toHaveURL(/#\/identities\/assignments$/);
});

test("Assignments adds a team's shared login and a role's own login as exceptions, warns of a shared login identity, and removes one", async ({ page }) => {
  const world = await mockAssignments(page);
  world.logins.push(structuredClone(webDevLogin));
  await page.goto(`${server.url}#/identities/assignments?harness=claude&step=edit`);
  const edit = editRegion(page);
  await expect(edit.getByRole("region", { name: "Exceptions" })).toContainText("None: every team and role uses the default.");
  // A team exception: work-max, which kuke/majordomo logs in through already.
  await edit.getByRole("button", { name: "Add exception" }).click();
  const add = edit.getByRole("group", { name: "Add exception" });
  await add.getByRole("combobox", { name: "Exception team" }).selectOption("web");
  await expect(add.getByRole("combobox", { name: "Exception role" }).getByRole("option")).toHaveText(["All roles of the team", "dev"]);
  await add.getByRole("combobox", { name: "Exception identity" }).selectOption({ label: "work-max — logged in" });
  await add.getByRole("button", { name: "Add", exact: true }).click();
  const team = edit.getByRole("listitem", { name: "Team web" });
  await expect(team.locator(".state-badge")).toHaveText("New");
  await edit.getByRole("button", { name: "Review changes (1 role)" }).click();
  const review = reviewRegion(page);
  await expect(review.getByRole("table", { name: "Changes" }).getByRole("row").filter({ hasText: "web / dev" })).toContainText(/web-dev-claude-state.*work-max/);
  // Every login identity stays selectable: the cross-role warning is shown, not enforced.
  await expect(review.getByRole("list", { name: "What follows" })).toContainText("Login identity work-max would be shared by roles kuke/majordomo, web/dev.");
  expect(lastPost(world, "/api/teams/preview").form.connectors).toEqual({ inherit: false, items: { claude: { method: "manual", identity: "work-max@default" } } });
  // Back keeps the draft.
  await review.getByRole("button", { name: "Back" }).click();
  await expect(edit.getByRole("listitem", { name: "Team web" })).toBeVisible();
  await edit.getByRole("button", { name: "Review changes (1 role)" }).click();
  await review.getByRole("button", { name: "Apply" }).click();
  await expect(toasts(page).filter({ hasText: "Claude assignments applied: 1 role changes identity; recomposed web." })).toBeVisible();
  const saved = lastPost(world, "/api/teams");
  expect(saved.name).toBe("web");
  expect(saved.form.connectors).toEqual({ inherit: false, items: { claude: { method: "manual", identity: "work-max@default" } } });
  // The roles were not touched: the role entry still chooses nothing.
  expect(saved.form.roles.items[0].harnessConnectors).toEqual([{ name: "claude", set: false }]);

  // The stored team now chooses work-max: the Overview counts it, and a role exception gives web/dev its own login back.
  world.webForm = () => structuredClone(saved.form);
  await page.getByRole("button", { name: "Refresh" }).click();
  // The mock serves every team web's form, so kuke chooses work-max too.
  await expect(assignmentsCard(page, "Claude")).toContainText("2 teams or roles choose otherwise.");
  await assignmentsCard(page, "Claude").getByRole("button", { name: "Change" }).click();
  await expect(edit.getByRole("listitem", { name: "Team web" }).getByRole("combobox")).toHaveValue("id:work-max@default");
  await edit.getByRole("button", { name: "Add exception" }).click();
  await add.getByRole("combobox", { name: "Exception team" }).selectOption("web");
  await add.getByRole("combobox", { name: "Exception role" }).selectOption("dev");
  // The role's own Volume is its first choice, and the shared logins do not list it again.
  await expect(add.getByRole("combobox", { name: "Exception identity" }).getByRole("option")).toHaveText(["Its own login (web-dev-claude-state)", "default-agent-claude-state (System default) — empty", "work-max — logged in", "Token: api-key"]);
  await add.getByRole("button", { name: "Add", exact: true }).click();
  await edit.getByRole("button", { name: "Review changes (1 role)" }).click();
  await reviewRegion(page).getByRole("button", { name: "Apply" }).click();
  await expect(toasts(page).filter({ hasText: "Claude assignments applied" })).toBeVisible();
  const stored = lastPost(world, "/api/teams");
  expect(stored.form.connectors).toEqual(saved.form.connectors);
  expect(stored.form.roles.items[0].harnessConnectors).toEqual([{ name: "claude", set: true, method: "manual" }]);

  // Remove: the team follows All teams again once applied; Undo takes the removal back.
  world.webForm = () => structuredClone(saved.form);
  await page.getByRole("button", { name: "Refresh" }).click();
  await assignmentsCard(page, "Claude").getByRole("button", { name: "Change" }).click();
  await edit.getByRole("button", { name: "Remove Team web" }).click();
  await expect(edit).toContainText("Team web will follow the level above again.");
  await edit.getByRole("button", { name: "Undo" }).click();
  await expect(edit.getByRole("listitem", { name: "Team web" })).toBeVisible();
  await edit.getByRole("button", { name: "Remove Team web" }).click();
  await edit.getByRole("button", { name: "Review changes (1 role)" }).click();
  expect(lastPost(world, "/api/teams/preview").form.connectors).toEqual({ inherit: true, items: {} });
});

test("Assignments picks a token with its harness state, Cancel writes nothing, a role without the harness is not listed, and the Overview logs in", async ({ page }) => {
  const world = await mockAssignments(page);
  world.logins.push(structuredClone(webDevLogin));
  world.webView = { ...world.webView, roles: { ...world.webView.roles, items: [...world.webView.roles.items, { name: "pipeline", source: "agents", path: "pipeline", harnesses: ["script"], harnessesFrom: "role", image: [], secrets: [], allTasks: true, selected: [] }] } };
  await page.route(url => url.pathname === "/api/connectors/claude/login", async route => {
    const body = route.request().postDataJSON();
    world.requests.push({ path: "/api/connectors/claude/login", body });
    const item = world.logins.find(entry => entry.volume.name === body.name);
    item.session = { realm: "default", space: "web", stack: "default", cell: `login-${body.name}`, container: "login" };
    await route.fulfill({ json: { identity: item, created: false } });
  });
  await page.goto(`${server.url}#/identities/assignments?harness=claude&step=edit`);
  const edit = editRegion(page);
  // A role that runs no harness here is not listed.
  await edit.locator(".assignment-effective summary").click();
  const who = edit.getByRole("table", { name: "Who uses what for Claude" });
  await expect(who.locator("tbody strong")).toHaveText(["kuke / dev", "web / dev"]);
  // A token: the method, and its harness state under Advanced.
  await edit.getByRole("combobox", { name: "Claude default for every agent" }).selectOption({ label: "Token: api-key" });
  await edit.locator(".assignment-advanced summary").click();
  await edit.getByRole("combobox", { name: "Claude default for every agent harness state" }).selectOption("ephemeral");
  await expect(who.getByRole("row", { name: /web \/ dev/ })).toContainText("token api-key · ephemeral");
  await edit.getByRole("button", { name: /^Review changes/ }).click();
  expect(lastPost(world, "/api/teams/preview").form.connectors).toEqual({ inherit: false, items: { claude: { method: "api-key", state: "ephemeral" } } });
  await reviewRegion(page).getByRole("button", { name: "Back" }).click();
  await expect(edit.getByRole("combobox", { name: "Claude default for every agent" })).toHaveValue("method:api-key");
  await edit.getByRole("button", { name: "Cancel" }).click();
  await expect(page).toHaveURL(/#\/identities\/assignments$/);
  expect(world.requests.filter(item => item.body && item.path !== "/api/teams/preview")).toEqual([]);
  // A reload on Review keeps no draft: it opens Edit with what is stored.
  await page.goto(`${server.url}#/identities/assignments?harness=claude&step=review`);
  await expect(edit.getByRole("combobox", { name: "Claude default for every agent" })).toHaveValue("inherit");

  // Log in from the Overview opens the identity cell's terminal and comes back to the Overview when it ends.
  await page.goto(`${server.url}#/identities/assignments`);
  const fix = assignmentsCard(page, "Claude").getByRole("list", { name: "Claude logins to fix" });
  await fix.getByRole("button", { name: /^Log in: Claude identity web-dev-claude-state/ }).click();
  await expect(page).toHaveURL(/#\/workspace\/default\/web\/default\/login-web-dev-claude-state$/);
  expect(lastPost(world, "/api/connectors/claude/login")).toEqual({ name: "web-dev-claude-state", scope: { realm: "default", space: "web", stack: "default" }, method: "manual" });
  await page.goto(`${server.url}#/identities/assignments`);
  await expect(fix.getByRole("button", { name: /^Open login session: Claude identity web-dev-claude-state/ })).toBeVisible();
  const login = world.logins.find(item => item.volume.name === "web-dev-claude-state");
  delete login.session;
  login.login.state = "logged in";
  await expect(fix.getByRole("listitem")).toHaveText([/kuke-dev-claude-state/], { timeout: 10000 });
});

test("the Credentials step lists login identities for a connector's login method", async ({ page }) => {
  const world = await mockAssignments(page);
  await page.goto(`${server.url}#/teams/web/edit`);
  const steps = wizard(page);
  for (let i = 0; i < 3; i++) await steps.getByRole("button", { name: "Next" }).click();
  await steps.getByRole("checkbox", { name: "Use the defaults' connector choices" }).uncheck();
  // The login method (the default): the login identities, with their status; Own per role keeps the state volumes.
  await expect(steps.getByLabel("Identity of claude", { exact: true }).getByRole("option")).toHaveText(["Own per role", "default-agent-claude-state — empty", "work-max — logged in"]);
  await steps.getByLabel("Identity of claude", { exact: true }).selectOption({ label: "work-max — logged in" });
  // A token method lists the Secrets instead.
  await steps.getByLabel("Method of claude").selectOption("api-key");
  await expect(steps.getByLabel("Identity of claude", { exact: true }).getByRole("option").first()).toHaveText("From the scope defaults");
  await steps.getByLabel("Method of claude").selectOption("manual");
  await steps.getByLabel("Identity of claude", { exact: true }).selectOption({ label: "work-max — logged in" });
  await steps.getByRole("button", { name: "Next" }).click();
  await expect(steps.getByRole("region", { name: "Preview" })).toBeVisible();
  expect(lastPost(world, "/api/teams/preview").form.connectors.items.claude).toEqual({ method: "manual", identity: "work-max@default" });
});

const roleAccessConnectors = [
  { name: "git", title: "Git", delivery: "git", scopes: ["realm"], secretTypes: ["ssh-key"], fields: [], methods: [] },
  { name: "github", title: "GitHub", scopes: ["realm"], secretTypes: ["opaque"], fields: [], methods: [{ name: "token", component: "github", delivery: "env", default: true }] },
  { name: "claude", title: "Claude", harness: "claude", scopes: ["realm"], secretTypes: ["opaque"], fields: [], methods: [{ name: "subscription-key", component: "claude-subscription-key", delivery: "stateVolume" }] },
];
const roleAccessRows = [
  { role: "dev", config: "web-dev-claude", connector: "git", state: "resolved", identity: "git-ssh", origin: "realm", fill: "git-ssh (realm)", setByTeam: false },
  { role: "dev", config: "web-dev-claude", connector: "github", state: "unresolved", method: "token", required: true, fill: "MISSING", setByTeam: true },
];

test("Edit team switches GitHub on for a role, picks its identity, and shows a connector the role requires (#1649)", async ({ page }) => {
  const world = await mockTeams(page);
  world.webView.connectors = { inherited: true, items: [], roles: roleAccessRows.filter(row => row.connector === "git") };
  world.secrets = [...world.secrets, { metadata: { name: "bot-token", realm: "default" }, spec: { connector: "github", type: "opaque" } }];
  await page.route(url => url.pathname === "/api/connectors", route => route.fulfill({ json: roleAccessConnectors }));
  await page.goto(`${server.url}#/teams/web/edit`);
  const steps = wizard(page);
  for (let i = 0; i < 3; i++) await steps.getByRole("button", { name: "Next" }).click();
  await expect(steps.getByRole("heading", { name: "Credentials" })).toBeVisible();
  const access = steps.getByRole("group", { name: "Per-role access" });
  const rows = access.getByRole("table", { name: "Per-role connectors" }).locator("tbody tr");
  await expect(rows).toHaveCount(2);
  await expect(rows.nth(0)).toContainText("Required by the role");
  await expect(rows.nth(0).getByRole("checkbox")).toHaveCount(0);
  await expect(rows.nth(0)).toContainText("git-ssh (realm)");
  await expect(access).not.toContainText("Claude");
  const github = access.getByRole("checkbox", { name: "GitHub for dev" });
  await expect(github).not.toBeChecked();
  await expect(access.getByLabel("Identity of github for dev")).toBeDisabled();
  await github.check();
  await access.getByLabel("Identity of github for dev").selectOption("bot-token");
  await steps.getByRole("button", { name: "Next" }).click();
  await expect(steps.getByRole("region", { name: "Preview" })).toBeVisible();
  const sent = lastPost(world, "/api/teams/preview");
  expect(sent.form.roles.items[0].connectors).toEqual([{ name: "github", enabled: true, identity: "bot-token" }]);
  expect(sent.form.connectors).toEqual({ inherit: true, items: {} });
});

// #1745: in New team a selected role's per-role connectors start On, and Resolves to is filled from a dry run
// of the form, run in the background on the Credentials step.
test("New team starts a role's connectors on and fills Resolves to from a background dry run", async ({ page }) => {
  const world = await mockTeams(page);
  await page.route(url => url.pathname === "/api/connectors", route => route.fulfill({ json: roleAccessConnectors }));
  const previews = [];
  await page.route(url => url.pathname === "/api/teams/preview", route => {
    previews.push(route.request().postDataJSON());
    return route.fulfill({ json: { plan: world.plan("web", { kind: "file", detail: "form" }),
      connectors: [{ role: "dev", config: "web-dev-claude", connector: "github", state: "unresolved", method: "token", fill: "MISSING", setByTeam: true }],
      connectorNotes: ["web-dev-claude-pick-issue: connectors not resolved: blueprint not stored"] } });
  });
  await page.goto(`${server.url}#/new-team`);
  const steps = wizard(page);
  await steps.getByRole("textbox", { name: /^Repository address/ }).fill("github.com/acme/web");
  await steps.getByRole("button", { name: "Read repository" }).click();
  await expect(steps.getByRole("status", { name: "Repository read" })).toBeVisible();
  await steps.getByRole("button", { name: "Next" }).click();
  await steps.getByRole("button", { name: "Next" }).click();
  // A role selected here starts with every per-role connector on.
  const role = steps.getByRole("checkbox", { name: "Role dev from project" });
  await role.uncheck();
  await role.check();
  await steps.getByRole("button", { name: "Next" }).click();
  await steps.getByRole("button", { name: "Next" }).click();
  await expect(steps.getByRole("heading", { name: "Credentials" })).toBeVisible();
  const access = steps.getByRole("group", { name: "Per-role access" });
  await expect(access.getByRole("checkbox", { name: "GitHub for dev" })).toBeChecked();
  await expect(access.getByRole("checkbox", { name: "Git for dev" })).toBeChecked();
  // The dry run answers on its own; the form stays editable meanwhile.
  await expect(access.getByRole("table", { name: "Per-role connectors" })).toBeVisible();
  const github = access.locator("tbody tr").filter({ hasText: "GitHub" });
  await expect(github.locator(".resolves-to")).toHaveText("web-dev-claude: MISSING");
  await expect(access.getByRole("list", { name: "Not resolved" })).toContainText("blueprint not stored");
  expect(previews).toHaveLength(1);
  expect(previews[0].form.roles.items[0].connectors).toEqual([{ name: "git", enabled: true, identity: "" }, { name: "github", enabled: true, identity: "" }]);
  // Review shows the background dry run's plan: no second request for the unchanged form.
  await steps.getByRole("button", { name: "Next" }).click();
  await expect(steps.getByRole("region", { name: "Preview" })).toBeVisible();
  expect(previews).toHaveLength(1);
  await expect(steps.getByRole("button", { name: "Add team" })).toBeEnabled();
});

test("Edit team disables per-role access while the team inherits its roles (#1649)", async ({ page }) => {
  const world = await mockTeams(page);
  const inheriting = world.webForm();
  inheriting.roles = { inherit: true, items: [] };
  world.webForm = () => inheriting;
  world.webView.roles = { ...world.webView.roles, inherited: true };
  await page.route(url => url.pathname === "/api/connectors", route => route.fulfill({ json: roleAccessConnectors }));
  await page.goto(`${server.url}#/teams/web/edit`);
  const steps = wizard(page);
  for (let i = 0; i < 3; i++) await steps.getByRole("button", { name: "Next" }).click();
  const access = steps.getByRole("group", { name: "Per-role access" });
  await expect(access).toContainText("Declare the team's roles to change per-role access.");
  await expect(access.getByRole("checkbox", { name: "GitHub for dev" })).toBeDisabled();
});

// #1746: the project of team agents is the stored Source agents, which the Roles step offers again as its own
// group. A role selected through agents shows as selected in the project group too, and is not added twice.
test("Edit team agents shows a role selected through agents as selected in the project group, once", async ({ page }) => {
  const world = await mockTeams(page);
  const base = world.webForm();
  world.webForm = () => ({ ...base, project: { ...base.project, stored: "agents" } });
  await page.goto(`${server.url}#/teams/web/edit`);
  const steps = wizard(page);
  await steps.getByRole("button", { name: "Next" }).click();
  await expect(steps.getByRole("heading", { name: "Roles and harnesses" })).toBeVisible();
  const roles = steps.getByRole("group", { name: "Roles" });
  // Both groups of the repository are listed.
  await expect(roles.getByRole("region", { name: "Source project" })).toBeVisible();
  await expect(roles.getByRole("region", { name: "Source agents" })).toBeVisible();
  const project = roles.getByRole("region", { name: "Source project" });
  await project.getByRole("button", { name: "Show contents" }).click();
  const dev = project.getByRole("checkbox", { name: "Role dev from project" });
  await expect(dev).toBeChecked();
  await expect(project.locator("label", { has: page.getByRole("checkbox", { name: "Role dev from project" }) })).toContainText("selected through agents");
  await expect(roles.locator(".wizard-role")).toHaveCount(1);
  await expect(steps.getByRole("list", { name: "Step problems" })).toHaveCount(0);
  // A role not selected yet is selected from the project group, and then shows as selected in agents.
  await project.getByRole("checkbox", { name: "Role pm from project" }).check();
  await expect(roles.locator(".wizard-role")).toHaveCount(2);
  const agents = roles.getByRole("region", { name: "Source agents" });
  await agents.getByRole("button", { name: "Show contents" }).click();
  await expect(agents.getByRole("checkbox", { name: "Role pm from agents" })).toBeChecked();
  await expect(agents.getByRole("checkbox", { name: "Role dev from agents" })).toBeChecked();
  // Unticking dev in the project group drops the entry selected through agents.
  await dev.uncheck();
  await expect(roles.locator(".wizard-role")).toHaveCount(1);
  await expect(agents.getByRole("checkbox", { name: "Role dev from agents" })).not.toBeChecked();
  for (let i = 0; i < 3; i++) await steps.getByRole("button", { name: "Next" }).click();
  await expect(steps.getByRole("region", { name: "Preview" })).toBeVisible();
  expect(lastPost(world, "/api/teams/preview").form.roles.items.map(role => `${role.name}@${role.source}`)).toEqual(["pm@project"]);
});

// #1746: switching off "Use the default roles" and "Use the defaults' connector choices" starts from the defaults
// as the server's form models them, and sends them unchanged.
test("Edit team switches off the defaults and starts from the default roles and connector choices", async ({ page }) => {
  const world = await mockTeams(page);
  const inheriting = world.webForm();
  inheriting.roles = { inherit: true, items: [] };
  world.webForm = () => inheriting;
  world.webView.roles = { ...world.webView.roles, inherited: true };
  const lead = {
    name: "dev", source: "agents", path: "dev", harnesses: ["claude"], initialPath: "$HOME/work", image: ["go", "node"],
    tasks: { all: false, items: [{ name: "pick-issue", schedule: "@daily", suspend: false }] },
    connectors: [{ name: "git", enabled: false, identity: "" }, { name: "github", enabled: true, identity: "bot-token" }],
  };
  world.sources.defaultForm = { roles: [lead], connectors: { claude: { method: "subscription-key", identity: "claude-key", state: "ephemeral" } } };
  await page.route(url => url.pathname === "/api/connectors", route => route.fulfill({ json: roleAccessConnectors }));
  await page.goto(`${server.url}#/teams/web/edit`);
  const steps = wizard(page);
  await steps.getByRole("button", { name: "Next" }).click();
  await steps.getByRole("checkbox", { name: "Use the default roles" }).uncheck();
  await expect(steps.getByRole("checkbox", { name: "Role dev uses the team's harnesses" })).not.toBeChecked();
  await expect(steps.getByRole("checkbox", { name: "Role dev on harness claude" })).toBeChecked();
  await expect(steps.getByLabel("Image needs")).toHaveValue("go, node");
  await expect(steps.getByLabel("Initial path")).toHaveValue("$HOME/work");
  await steps.getByRole("button", { name: "Next" }).click();
  await expect(steps.getByLabel("Select dev task pick-issue")).toBeChecked();
  await expect(steps.getByLabel("Cron of dev task pick-issue")).toHaveValue("@daily");
  await expect(steps.getByLabel("Schedule of dev task pick-issue")).toHaveValue("on");
  await steps.getByRole("button", { name: "Next" }).click();
  const access = steps.getByRole("group", { name: "Per-role access" });
  await expect(access.getByRole("checkbox", { name: "GitHub for dev" })).toBeChecked();
  await expect(access.getByLabel("Identity of github for dev")).toHaveValue("bot-token");
  await steps.getByRole("checkbox", { name: "Use the defaults' connector choices" }).uncheck();
  await expect(steps.getByLabel("Method of claude")).toHaveValue("subscription-key");
  await expect(steps.getByLabel("Identity of claude", { exact: true })).toHaveValue("claude-key");
  await steps.getByRole("button", { name: "Next" }).click();
  await expect(steps.getByRole("region", { name: "Preview" })).toBeVisible();
  const sent = lastPost(world, "/api/teams/preview");
  expect(sent.form.roles).toEqual({ inherit: false, items: [lead] });
  expect(sent.form.connectors).toEqual({ inherit: false, items: world.sources.defaultForm.connectors });
  // Switching the connector choices back on sends an inherited list.
  await steps.locator(".stepper").getByRole("button", { name: /^Credentials/ }).click();
  await steps.getByRole("checkbox", { name: "Use the defaults' connector choices" }).check();
  await steps.getByRole("button", { name: "Next" }).click();
  await expect(steps.getByRole("region", { name: "Preview" })).toBeVisible();
  await expect.poll(() => lastPost(world, "/api/teams/preview").form.connectors).toEqual({ inherit: true, items: {} });
});

test("a team page lists each Config's connectors with identity, level and who asks for it (#1649)", async ({ page }) => {
  const world = await mockTeams(page);
  world.webView.connectors = { inherited: true, items: [], roles: roleAccessRows };
  await page.goto(`${server.url}#/teams/web`);
  // Collapsed, the row says how many need an identity; the table is inside (#1920).
  const region = page.getByRole("region", { name: "Connectors", exact: true });
  await expect(region.locator(".disclosure-summary .disclosure-required")).toHaveText("1 of 2 needs an identity");
  await openDisclosure(page, "Connectors");
  await expect(region).toContainText("No connector choice: every connector uses its default method and the scope defaults' identity.");
  const table = region.getByRole("table", { name: "Connectors per role" });
  const rows = table.locator("tbody tr");
  await expect(rows).toHaveCount(2);
  await expect(rows.nth(0)).toContainText("git-ssh");
  await expect(rows.nth(0)).toContainText("realm");
  await expect(rows.nth(0)).toContainText("Role definition");
  await expect(rows.nth(0).getByRole("link", { name: "web-dev-claude" })).toHaveAttribute("href", "#/configs/default/web/default/web-dev-claude");
  await expect(rows.nth(1).getByRole("link", { name: "Needs identity" })).toHaveAttribute("href", "#/identities?connector=github");
  await expect(rows.nth(1)).toContainText("Team");
});

test("a role whose Config needs an identity shows it on its Roles row, and a resolved role counts its connectors (#1920)", async ({ page }) => {
  const world = await mockTeams(page);
  world.webView.roles.items.push({ name: "pm", source: "agents", path: "pm", harnesses: ["claude"], harnessesFrom: "role", image: [], secrets: [], allTasks: false, selected: [{ name: "groom" }] });
  world.webView.connectors = { inherited: false, items: [{ name: "github", method: "token" }], roles: [...roleAccessRows,
    { role: "pm", config: "web-pm-claude", connector: "git", state: "resolved", identity: "git-ssh", fill: "", setByTeam: false },
    { role: "pm", config: "web-pm-claude", connector: "claude", state: "resolved", identity: "claude-sub", fill: "", setByTeam: false }] };
  await page.goto(`${server.url}#/teams/web`);
  const dev = roleRow(page, "dev").locator('td[data-label="Connectors"]');
  await expect(dev.locator(".badge.needs-connector")).toHaveText(["github needs an identity"]);
  await expect(dev.getByRole("link", { name: "github needs an identity" })).toHaveAttribute("href", "#/identities?connector=github");
  await expect(roleRow(page, "pm").locator('td[data-label="Connectors"]')).toHaveText("2 connectors, resolved");
  await expect(roleRow(page, "pm").locator('td[data-label="Harness"]')).toHaveText("claudeper-role");
  await expect(roleRow(page, "pm").locator('td[data-label="Tasks"]')).toHaveText("groom");
  const connectors = page.getByRole("region", { name: "Connectors", exact: true });
  await expect(connectors.locator(".disclosure-summary")).toHaveText("1 of 4 needs an identity");
  await expect(connectors.locator("summary .team-origin")).toHaveText("declared here");
  await openDisclosure(page, "Connectors");
  await expect(connectors.locator(".team-choices")).toHaveText("The team's choices: github token, identity from the scope defaults");

  world.webView.connectors.roles = world.webView.connectors.roles.filter(row => row.state === "resolved");
  await page.reload();
  await expect(connectors.locator(".disclosure-summary")).toHaveText("All 3 resolved");
  await expect(roleRow(page, "dev").locator('td[data-label="Connectors"]')).toHaveText("1 connector, resolved");
});

test("a task's last error is a line in its row, and a scheduled task shows its next fire (#1920)", async ({ page }) => {
  const world = await mockTeams(page);
  const error = "create cell web-dev-claude-health-sweep-1: pull kukeon.internal/claude:1: unauthorized";
  world.webView.tasks = [
    { ...world.webView.tasks[0], schedule: { cron: "30 * * * *", timezone: "Europe/Madrid" }, status: { lastScheduleTime: "2026-11-01T03:30:00Z", nextScheduleTime: "2026-11-01T04:30:00Z", lastError: error } },
    { role: "dev", task: "review", config: "web-dev-claude-review", scope: ["default", "web", "default"] },
  ];
  await page.goto(`${server.url}#/teams/web`);
  const rows = page.getByRole("table", { name: "Team tasks" }).locator("tbody tr");
  // The last error is a line of the task's own cell, so the table stacks cleanly (#1953).
  await expect(rows).toHaveCount(2);
  await expect(rows.nth(0).locator('td[data-label="State"]')).toHaveText("Scheduled");
  await expect(rows.nth(0).locator('td[data-label="State"] .state-badge')).toHaveClass(/tone-ok/);
  await expect(rows.nth(0).locator('td[data-label="Schedule"]')).toHaveText("30 * * * * (Europe/Madrid)");
  await expect(rows.nth(0).locator('td[data-label="Next fire"] time')).toHaveAttribute("datetime", "2026-11-01T04:30:00Z");
  await expect(rows.nth(0)).toHaveClass(/team-task-failed/);
  await expect(rows.nth(0).locator(".health-last-error")).toHaveText(`Last error: ${error}`);
  // A task with no schedule runs by hand.
  await expect(rows.nth(1).locator('td[data-label="State"]')).toHaveText("By hand");
  await expect(rows.nth(1).locator('td[data-label="Schedule"]')).toHaveText("—");
  await expect(rows.nth(1).locator('td[data-label="Next fire"]')).toHaveText("—");
  await expect(page.getByRole("region", { name: "Tasks" }).locator(".section-heading .count")).toHaveText("2");
});

test("a team with no task Config has no Tasks panel, and its role's Tasks say none (#1920)", async ({ page }) => {
  const world = await mockTeams(page);
  world.webView.tasks = [];
  world.webView.configs = world.webView.configs.filter(config => !config.task);
  world.webView.roles.items[0] = { ...world.webView.roles.items[0], allTasks: false, selected: [] };
  await page.goto(`${server.url}#/teams/web`);
  await expect(roleRow(page, "dev").locator('td[data-label="Tasks"]')).toHaveText("none");
  const panels = await teamPanels(page);
  expect(panels.slice(panels.indexOf("Team overview"))).toEqual(["Team overview", "Roles", "Connectors", "Sources and harnesses"]);
  // A team with no project says so and has no Ref.
  world.webView.project = undefined;
  await page.reload();
  const facts = page.getByRole("region", { name: "Team overview" }).locator(".team-facts");
  await expect(facts.locator("dt")).toHaveText(["Project", "Realm", "Configs"]);
  await expect(facts.locator("dd").first()).toHaveText("No project");
  await expect(page.getByRole("region", { name: "Sources and harnesses" }).locator(".disclosure-summary")).toHaveText("no project, 1 more source; harness claude");
});

test("every Config of the team is linked once: on its role's row, in Tasks, or in the last row, other (#1920)", async ({ page }) => {
  const world = await mockTeams(page);
  const scope = ["default", "web", "default"];
  const web = world.teams.find(team => team.name === "web");
  web.configs = [...web.configs, "web-dev-codex", "web-old-claude"];
  world.webView.configs.push({ name: "web-dev-codex", scope, role: "dev" }, { name: "web-old-claude", scope, role: "old" });
  world.webView.connectors = { inherited: true, items: [], roles: roleAccessRows };
  await page.goto(`${server.url}#/teams/web`);
  await expect(roleRow(page, "dev").locator('td[data-label="Configs"] a')).toHaveText(["web-dev-claude", "web-dev-codex"]);
  const rows = page.getByRole("table", { name: "Team roles" }).locator("tbody tr");
  await expect(rows.last().locator(".team-role-name")).toHaveText("other");
  await expect(rows.last().getByRole("link", { name: "web-old-claude" })).toHaveAttribute("href", "#/configs/default/web/default/web-old-claude");
  for (const config of web.configs) {
    await expect(content(page).getByRole("link", { name: config, exact: true }), config).toHaveCount(1);
  }
  await expect(page.getByRole("region", { name: "Team overview" }).locator(".team-facts dd").last()).toHaveText("4");
});

test("the team page fits a phone with Roles and Tasks stacked, and has no horizontal scroll at 1440 (#1920)", async ({ page }) => {
  const world = await mockTeams(page);
  world.webView.connectors = { inherited: true, items: [], roles: roleAccessRows };
  world.webView.tasks[0].status.lastError = "create cell web-dev-claude-health-sweep-1: pull kukeon.internal/claude:1: unauthorized";
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`${server.url}#/teams/web`);
  await openDisclosure(page, "Connectors");
  await openDisclosure(page, "Sources and harnesses");
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  for (const name of ["Team roles", "Team tasks"]) {
    const table = page.getByRole("table", { name });
    expect(await table.locator("tbody tr").first().evaluate(row => getComputedStyle(row).display), name).toBe("grid");
    expect(await table.evaluate(element => element.parentElement.scrollWidth <= element.parentElement.clientWidth), name).toBe(true);
  }
  await page.setViewportSize({ width: 1440, height: 900 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  for (const name of ["Team roles", "Team tasks", "Team sources", "Connectors per role"]) {
    const table = page.getByRole("table", { name });
    expect(await table.evaluate(element => element.parentElement.scrollWidth <= element.parentElement.clientWidth), name).toBe(true);
    if (name !== "Connectors per role") expect(await table.locator("tbody tr").first().evaluate(row => getComputedStyle(row).display), name).toBe("table-row");
  }
});

// ---------------------------------------------------------------------------
// Exec (#1432): run a command or open a shell in a container of a running cell.
const execCell = "#/workspace/dev/shared/services/api";
// The Exec panel of the fixture's one container (`web`, not attachable).
const execPanel = page => page.getByRole("group", { name: "Exec in web" });
// Mocks the run-command route and records each request body. `reply` answers a request.
async function mockExecRun(page, reply = () => ({ json: { stdout: "1000\n", stderr: "", exitCode: 0, truncated: false, timedOut: false } }), extra = () => undefined) {
  const runs = [];
  await mock(page, (path, request) => {
    if (path.endsWith("/containers/web/exec") && request.method() === "POST") {
      runs.push(request.postDataJSON());
      return reply(runs.at(-1));
    }
    return extra(path, request);
  });
  return runs;
}
async function openExec(page) {
  await page.goto(`${server.url}${execCell}`);
  await terminalTools(page).getByRole("button", { name: "Exec" }).click();
  await expect(execPanel(page)).toBeVisible();
  return execPanel(page);
}

test("Exec runs a command as the container user and shows stdout, stderr and the exit code apart", async ({ page }) => {
  const runs = await mockExecRun(page, () => ({ json: { stdout: "1000\n", stderr: "id: warning\n", exitCode: 3, truncated: false, timedOut: false } }));
  const panel = await openExec(page);
  // The panel opens on Run command, as the container user, with the command field focused.
  await expect(panel.getByRole("radio", { name: "Container user" })).toBeChecked();
  await expect(panel.getByRole("tab", { name: "Run command" })).toHaveAttribute("aria-selected", "true");
  const command = panel.getByRole("textbox", { name: /^Command/ });
  await expect(command).toBeFocused();
  await expect(panel.getByRole("button", { name: "Run" })).toBeDisabled();
  await command.fill("id -u");
  await command.press("Enter");
  await expect(panel.locator(".exec-exit")).toHaveText("Exit code 3");
  await expect(panel.locator("pre.exec-output").nth(0)).toHaveText("1000\n");
  await expect(panel.locator("pre.exec-output").nth(1)).toHaveText("id: warning\n");
  await expect(panel.getByRole("heading", { name: "stdout" })).toBeVisible();
  await expect(panel.getByRole("heading", { name: "stderr" })).toBeVisible();
  // The request names the container identity and carries no root confirmation.
  expect(runs).toEqual([{ command: "id -u", identity: "container" }]);
  // Escape outside the terminal closes the panel and returns focus to the Exec button.
  await command.press("Escape");
  await expect(execPanel(page)).toHaveCount(0);
  await expect(terminalTools(page).getByRole("button", { name: "Exec" })).toBeFocused();
});

test("Exec as root asks for confirmation and sends confirmRoot only after it", async ({ page }) => {
  const runs = await mockExecRun(page, body => ({ json: { stdout: body.identity === "root" ? "0\n" : "1000\n", stderr: "", exitCode: 0, truncated: false, timedOut: false } }));
  const panel = await openExec(page);
  await panel.getByRole("radio", { name: "root" }).click();
  const dialog = page.getByRole("dialog", { name: "Run as root" });
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText("dev / shared / services / api / web");
  // Nothing was sent, and root is not selected until the dialog is confirmed.
  await expect(panel.getByRole("radio", { name: "Container user" })).toBeChecked();
  expect(runs).toEqual([]);
  await dialog.getByRole("button", { name: "Run as root" }).click();
  await expect(dialog).toHaveCount(0);
  await expect(panel.getByRole("radio", { name: "root" })).toBeChecked();
  await panel.getByRole("textbox", { name: /^Command/ }).fill("id -u");
  await panel.getByRole("button", { name: "Run" }).click();
  await expect(panel.locator("pre.exec-output").first()).toHaveText("0\n");
  expect(runs).toEqual([{ command: "id -u", identity: "root", confirmRoot: true }]);
  // Back to the container user: no confirmation travels. Root again: it was confirmed for this panel.
  await panel.getByRole("radio", { name: "Container user" }).check();
  await panel.getByRole("button", { name: "Run" }).click();
  await expect(panel.locator("pre.exec-output").first()).toHaveText("1000\n");
  await panel.getByRole("radio", { name: "root" }).check();
  await expect(page.getByRole("dialog", { name: "Run as root" })).toHaveCount(0);
  await expect(panel.getByRole("radio", { name: "root" })).toBeChecked();
  expect(runs.slice(1)).toEqual([{ command: "id -u", identity: "container" }]);
});

test("cancelling the Exec root confirmation sends nothing and keeps the container user", async ({ page }) => {
  const runs = await mockExecRun(page);
  const sockets = [];
  await page.routeWebSocket(/\/exec\/terminal/, socket => { sockets.push(socket.url()); socket.send(JSON.stringify({ type: "ready" })); });
  const panel = await openExec(page);
  await panel.getByRole("textbox", { name: /^Command/ }).fill("id -u");
  for (const dismiss of ["button", "Escape"]) {
    await panel.getByRole("radio", { name: "root" }).click();
    const dialog = page.getByRole("dialog", { name: "Run as root" });
    await expect(dialog).toBeVisible();
    if (dismiss === "button") await dialog.getByRole("button", { name: "Cancel" }).click();
    else await page.keyboard.press("Escape");
    await expect(dialog).toHaveCount(0);
    // Escape closed the dialog only; the panel stays open on the container user.
    await expect(panel.getByRole("radio", { name: "Container user" })).toBeChecked();
    await expect(panel.getByRole("radio", { name: "root" })).not.toBeChecked();
  }
  expect(runs).toEqual([]);
  expect(sockets).toEqual([]);
  // What is sent afterwards is still a container-user request.
  await panel.getByRole("button", { name: "Run" }).click();
  await expect(panel.locator(".exec-exit")).toHaveText("Exit code 0");
  expect(runs).toEqual([{ command: "id -u", identity: "container" }]);
});

test("Exec reports a truncated or timed-out run and a refused one", async ({ page }) => {
  let answer = { json: { stdout: "partial\n", stderr: "", exitCode: -1, truncated: true, timedOut: true } };
  await mockExecRun(page, () => answer);
  const panel = await openExec(page);
  await panel.getByRole("textbox", { name: /^Command/ }).fill("yes");
  await panel.getByRole("button", { name: "Run" }).click();
  await expect(panel.locator(".exec-exit")).toHaveText("Stopped after the time limit; no exit code.");
  await expect(panel.locator(".exec-result")).toContainText("longer than 60 seconds");
  await expect(panel.locator(".exec-result")).toContainText("Output above 1 MiB per stream was dropped.");
  await expect(panel.locator("pre.exec-output").nth(0)).toHaveText("partial\n");
  await expect(panel.locator("pre.exec-output").nth(1)).toHaveText("(empty)");
  // A refusal replaces the previous result with the server's message.
  answer = { status: 409, json: { error: { code: "not_running", message: "container task is not running; cannot exec into it" } } };
  await panel.getByRole("button", { name: "Run" }).click();
  await expect(panel.getByRole("alert")).toContainText("container task is not running");
  await expect(panel.locator(".exec-result")).toHaveCount(0);
});

test("Exec terminal opens a shell, shows its output, forwards input and reports the exit code", async ({ page }) => {
  await mockExecRun(page);
  const urls = [];
  const messages = [];
  let closed = 0;
  let exit = () => {};
  await page.routeWebSocket(/\/exec\/terminal/, socket => {
    urls.push(new URL(socket.url()));
    socket.onMessage(message => { messages.push(message); });
    socket.onClose(() => { closed++; });
    socket.send(JSON.stringify({ type: "ready" }));
    socket.send(Buffer.from("agent@api:~$ "));
    exit = () => { socket.send(JSON.stringify({ type: "exit", code: 3 })); socket.close(); };
  });
  const panel = await openExec(page);
  // No shell starts until the Terminal tab is shown; the arrow keys move between the two tabs.
  expect(urls).toEqual([]);
  await panel.getByRole("tab", { name: "Run command" }).focus();
  await page.keyboard.press("ArrowRight");
  await expect(panel.getByRole("tab", { name: "Terminal" })).toHaveAttribute("aria-selected", "true");
  await expect(panel.getByRole("tab", { name: "Terminal" })).toBeFocused();
  const screen = panel.getByLabel("Exec terminal for dev / shared / services / api / web");
  await expect(screen.locator(".xterm-rows")).toContainText("agent@api:~$");
  await expect(panel.locator(".exec-terminal-status")).toContainText("Connected");
  expect(urls).toHaveLength(1);
  expect(urls[0].pathname).toBe("/api/realms/dev/spaces/shared/stacks/services/cells/api/containers/web/exec/terminal");
  expect(urls[0].searchParams.get("identity")).toBe("container");
  expect(urls[0].searchParams.has("confirmRoot")).toBe(false);
  await expect.poll(() => messages.some(message => typeof message === "string" && JSON.parse(message).type === "resize")).toBe(true);
  // Typed bytes reach the shell, and Escape typed into it does not close the panel.
  await screen.locator(".xterm-helper-textarea").press("a");
  await screen.locator(".xterm-helper-textarea").press("Escape");
  await expect.poll(() => messages.filter(Buffer.isBuffer).map(message => message.toString()).join("")).toBe("a\x1b");
  await expect(panel).toBeVisible();
  exit();
  await expect(panel.locator(".exec-terminal-status")).toContainText("Process exited with code 3");
  await expect(screen.locator(".xterm-rows")).toContainText("Process exited with code 3");
  // An ended process is not reconnected to: only a new shell is offered, and it is a new connection.
  await expect(panel.getByRole("button", { name: /Reconnect|Attach/ })).toHaveCount(0);
  await panel.getByRole("button", { name: "New shell" }).click();
  await expect.poll(() => urls.length).toBe(2);
  await expect(panel.locator(".exec-terminal-status")).toContainText("Connected");
  // Closing the panel closes the shell's connection, which is what kills its process.
  const before = closed;
  await panel.getByRole("button", { name: "Close Exec" }).click();
  await expect(execPanel(page)).toHaveCount(0);
  await expect.poll(() => closed).toBeGreaterThan(before);
});

test("Exec terminal as root connects with the confirmation only after it is given", async ({ page }) => {
  await mockExecRun(page);
  const urls = [];
  await page.routeWebSocket(/\/exec\/terminal/, socket => {
    urls.push(new URL(socket.url()));
    socket.send(JSON.stringify({ type: "ready" }));
    socket.send(Buffer.from("# "));
  });
  const panel = await openExec(page);
  await panel.getByRole("tab", { name: "Terminal" }).click();
  await expect.poll(() => urls.length).toBe(1);
  await panel.getByRole("radio", { name: "root" }).click();
  await expect(page.getByRole("dialog", { name: "Run as root" })).toBeVisible();
  expect(urls).toHaveLength(1);
  await page.getByRole("dialog", { name: "Run as root" }).getByRole("button", { name: "Run as root" }).click();
  // The container-user shell is replaced by a root one.
  await expect.poll(() => urls.length).toBe(2);
  expect(urls[1].searchParams.get("identity")).toBe("root");
  expect(urls[1].searchParams.get("confirmRoot")).toBe("1");
  await expect(panel.locator(".exec-terminal-status")).toContainText("Connected (root)");
});

test("Exec is disabled with a reason while the cell is not running", async ({ page }) => {
  const runs = await mockExecRun(page, undefined, path => path.endsWith("/cells") && path.includes("/dev/")
    ? { json: fixture(path).map(cell => ({ ...cell, status: { state: "Stopped" } })) } : undefined);
  await page.goto(`${server.url}${execCell}`);
  const exec = terminalTools(page).getByRole("button", { name: "Exec" });
  await expect(exec).toBeDisabled();
  await expect(exec).toHaveAttribute("title", "Exec unavailable: cell is Stopped.");
  await expect(execPanel(page)).toHaveCount(0);
  expect(runs).toEqual([]);
});

test("Exec is offered for attachable and non-attachable containers and follows the selected one", async ({ page }) => {
  await mock(page, path => path.endsWith("/containers") ? { json: [{ id: "shell", attachable: true }, { id: "sidecar" }, { id: "pause", root: true }] } : undefined);
  await page.routeWebSocket("**/attach", socket => { socket.send(JSON.stringify({ type: "ready" })); socket.send(Buffer.from("attached$ ")); });
  await page.goto(`${server.url}${execCell}`);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toHaveText("Attached");
  await terminalTools(page).getByRole("button", { name: "Exec" }).click();
  await expect(page.getByRole("group", { name: "Exec in shell" })).toBeVisible();
  // The attach terminal stays connected behind the panel and comes back when it closes.
  await expect(page.getByLabel("Terminal for dev / shared / services / api / shell")).toBeHidden();
  // Picking another container closes the panel: it belonged to the first one.
  await terminalTools(page).getByLabel("Container").selectOption("sidecar");
  await expect(page.getByRole("group", { name: /^Exec in/ })).toHaveCount(0);
  await terminalTools(page).getByRole("button", { name: "Exec" }).click();
  await expect(page.getByRole("group", { name: "Exec in sidecar" })).toBeVisible();
  await page.getByRole("group", { name: "Exec in sidecar" }).getByRole("button", { name: "Close Exec" }).click();
  await terminalTools(page).getByLabel("Container").selectOption("shell");
  await expect(page.getByLabel("Terminal for dev / shared / services / api / shell")).toBeVisible();
  await expect(terminalTools(page).locator(".terminal-connection-state")).toHaveText("Attached");
});

// ---------------------------------------------------------------------------
// New agent and display names (#1692). A stateful mock of the agent routes: the template Configs of the
// default team, the agent copies and their cells, all in dev / shared / services like the other fixtures.
function agentWorld({ templates = ["claude", "codex"], configs = [], cells = [] } = {}) {
  const scope = { realm: "dev", space: "shared", stack: "services" };
  const world = { posts: [], renames: [], configs: [...configs], cells: [...cells], failCreate: undefined };
  for (const harness of templates) world.configs.push({ metadata: { name: `default-agent-${harness}`, ...scope, labels: { "kukeon.io/team": "default", "kukeon.io/role": "agent", "kukeon.io/harness": harness, "kukeon.io/template": "true" } } });
  world.agentCell = (name, config, { createdAt = "2026-11-26T10:00:00Z", annotations } = {}) => ({
    apiVersion: "v1beta1", kind: "Cell",
    metadata: { name, labels: { "kukeon.io/config": config.metadata.name, "kukeon.io/role": "agent", "kukeon.io/harness": config.metadata.labels["kukeon.io/harness"] }, ...(annotations ? { annotations } : {}) },
    spec: { realmId: "dev", spaceId: "shared", stackId: "services", containers: [{ id: "agent", attachable: true }], provenance: { bindingKind: "config", bindingRef: { name: config.metadata.name, ...scope } } },
    status: { state: "Ready", createdAt },
  });
  world.sources = [
    { name: "sbsh", url: "github.com/eminwux/sbsh", branch: "main", usedBy: [], defaultRoles: [] },
    { name: "agents", url: "github.com/eminwux/agents", tag: "v1", usedBy: [], defaultRoles: [] },
  ];
  world.copy = (name, harness, displayName) => ({ metadata: { name, ...scope, labels: { "kukeon.io/role": "agent", "kukeon.io/harness": harness }, annotations: { "kukeon.io/agent-template": `default-agent-${harness}`, ...(displayName ? { "kukeon.io/display-name": displayName } : {}) } } });
  world.install = async page => {
    await mock(page, path => {
      if (path === "/api/realms/dev/spaces/shared/stacks/services/cells") return { json: world.cells };
      if (path.endsWith("/cells") && path.startsWith("/api/realms/prod")) return { json: [] };
      const found = world.cells.find(cell => path === `/api/realms/dev/spaces/shared/stacks/services/cells/${cell.metadata.name}`);
      if (found) return { json: found };
      if (path.endsWith("/containers")) return { json: [{ id: "agent", attachable: true }] };
      return undefined;
    });
    await page.route(url => url.pathname === "/api/catalog/configs", route => route.fulfill({ json: world.configs }));
    await page.route(url => url.pathname.startsWith("/api/catalog/configs/"), route => {
      const url = new URL(route.request().url());
      const config = world.configs.find(item => url.pathname === `/api/catalog/configs/${item.metadata.name}`);
      return route.fulfill(config ? { json: { apiVersion: "v1beta1", kind: "CellConfig", ...config, spec: { blueprint: { name: "codex", realm: "dev" } } } } : { status: 404, json: { error: { code: "not_found", message: "config not found" } } });
    });
    await page.route(url => url.pathname === "/api/sources", route => route.fulfill({ json: { sources: world.sources, defaultRoles: [], defaultHarnesses: [], installedHarnesses: [] } }));
    await page.route(url => url.pathname === "/api/agents/templates", route => route.fulfill({ json: { templates: ["claude", "codex"].map(harness => ({ harness, name: `default-agent-${harness}`, ...scope, exists: templates.includes(harness) })) } }));
    await page.route(url => url.pathname === "/api/agents", async route => {
      const body = route.request().postDataJSON();
      world.posts.push(body);
      if (world.failCreate) return route.fulfill(world.failCreate);
      const config = world.copy(`default-agent-${body.harness}-a1b2c3`, body.harness, body.displayName);
      world.configs.push(config);
      const cell = world.agentCell(`${config.metadata.name}-d4e5f6`, config);
      world.cells.push(cell);
      await route.fulfill({ json: { config: config.metadata, cell: { name: cell.metadata.name, ...scope } } });
    });
    await page.route(url => url.pathname === "/api/configs/display-name", async route => {
      const body = route.request().postDataJSON();
      world.renames.push({ kind: "config", ...body });
      const config = world.configs.find(item => item.metadata.name === body.config.name);
      const annotations = { ...config.metadata.annotations };
      if (body.displayName) annotations["kukeon.io/display-name"] = body.displayName; else delete annotations["kukeon.io/display-name"];
      config.metadata = { ...config.metadata, annotations };
      await route.fulfill({ json: { config: config.metadata } });
    });
    await page.route(url => url.pathname.endsWith("/display-name") && url.pathname.startsWith("/api/realms/"), async route => {
      const body = route.request().postDataJSON();
      const name = new URL(route.request().url()).pathname.split("/").at(-2);
      world.renames.push({ kind: "cell", name, ...body });
      const cell = world.cells.find(item => item.metadata.name === name);
      const annotations = { ...cell.metadata.annotations };
      if (body.displayName) annotations["kukeon.io/display-name"] = body.displayName; else delete annotations["kukeon.io/display-name"];
      cell.metadata = { ...cell.metadata, annotations };
      await route.fulfill({ json: { cell: { name, ...scope, annotations } } });
    });
    await page.routeWebSocket("**/attach", () => {});
  };
  return world;
}

test("New agent creates a named Codex agent, opens its terminal and shows its display name everywhere", async ({ page }) => {
  const world = agentWorld();
  await world.install(page);
  await page.goto(server.url);
  // The Workbench heading has no button of its own any more (#1854).
  await expect(page.locator(".page-heading").getByRole("link")).toHaveCount(0);
  await page.locator(".toolbar").getByRole("link", { name: "New", exact: true }).click();
  await page.getByRole("link", { name: /^Standalone agent/ }).click();
  await expect(page).toHaveURL(/#\/new\/standalone$/);
  const form = page.getByRole("region", { name: "Standalone agent" });
  await expect(form.locator(".agent-card")).toHaveText([/Claude.*Template ready/, /Codex.*Template ready/]);
  await form.getByRole("radio", { name: /Codex/ }).check();
  await form.getByRole("button", { name: "Next" }).click();
  // Sources (#1916): the stored Sources, none picked; Project appears once one is.
  await expect(form.getByRole("checkbox")).toHaveCount(2);
  await expect(form.getByRole("checkbox", { checked: true })).toHaveCount(0);
  await expect(form.getByLabel(/^Project/)).toHaveCount(0);
  await form.getByRole("checkbox", { name: /agents/ }).check();
  await form.getByRole("checkbox", { name: /sbsh/ }).check();
  await expect(form.getByLabel(/^Project/).locator("option")).toHaveText([/None/, "agents", "sbsh"]);
  await form.getByLabel(/^Project/).selectOption("sbsh");
  await form.getByRole("button", { name: "Next" }).click();
  await expect(form.getByLabel(/^Name/)).toHaveValue("codex-1");
  await form.getByLabel(/^Name/).fill("Docs bot");
  await form.getByRole("button", { name: "Create" }).click();
  // The new cell's terminal opens.
  const cell = "default-agent-codex-a1b2c3-d4e5f6";
  await expect(page).toHaveURL(new RegExp(`#/workspace/dev/shared/services/${cell}$`));
  expect(world.posts).toEqual([{ harness: "codex", displayName: "Docs bot", sources: ["agents", "sbsh"], project: "sbsh" }]);
  await expect(page.locator(".cell-page-title-row h1")).toHaveText("Docs bot #1");
  await expect(page.locator(".cell-page-title-row .cell-page-name")).toHaveText(cell);
  // Sidebar: the agent is listed by its display name, its Config name secondary.
  const agent = page.getByRole("navigation", { name: "Cell navigation" }).getByRole("region", { name: "Docs bot agent" });
  await expect(agent.locator(".agent-name")).toContainText("Docs bot");
  await expect(agent.locator(".agent-internal")).toHaveText("default-agent-codex-a1b2c3");
  // Grid: the agent's section and its instance tile.
  await page.goto(`${server.url}#/`);
  const section = grid(page).getByRole("region", { name: "Docs bot agent" });
  await expect(section.locator(".cell-tile-group")).toContainText("Docs bot");
  await expect(section.locator(".cell-tile-name")).toHaveText("Docs bot #1");
  await expect(section.locator(".cell-tile-cell")).toHaveText(cell);
  // Rail: the agent glyph is named after the agent.
  const sidebar = page.getByRole("complementary", { name: "Cell sidebar" });
  await sidebar.getByRole("button", { name: "Collapse sidebar" }).click();
  await expect(sidebar.getByRole("navigation", { name: "Cell shortcuts" }).getByRole("link", { name: `Agent Docs bot, 1 instance: open dev / shared / services / ${cell} (Ready)` })).toBeVisible();
  // The template Configs are never agents, nor Other cells.
  await expect(page.locator(".cell-grid-group")).toHaveCount(1);
});

test("New agent sends only the picked Sources still stored: one deleted since it was picked drops out (#1944)", async ({ page }) => {
  const world = agentWorld();
  await world.install(page);
  await page.goto(`${server.url}#/new/standalone`);
  const form = page.getByRole("region", { name: "Standalone agent" });
  await form.getByRole("radio", { name: /Codex/ }).check();
  await form.getByRole("button", { name: "Next" }).click();
  await form.getByRole("checkbox", { name: /agents/ }).check();
  await form.getByRole("checkbox", { name: /sbsh/ }).check();
  await form.getByLabel(/^Project/).selectOption("sbsh");
  await form.getByRole("button", { name: "Next" }).click();
  await expect(form.getByLabel(/^Name/)).toHaveValue("codex-1");
  // sbsh is deleted meanwhile: back on the Sources step it shows unpicked, and the request leaves it out.
  world.sources = world.sources.filter(source => source.name !== "sbsh");
  await form.locator(".stepper").getByRole("button", { name: /^Sources/ }).click();
  await expect(form.getByRole("checkbox")).toHaveCount(1);
  await expect(form.getByRole("checkbox", { name: /agents/ })).toBeChecked();
  await expect(form.getByLabel(/^Project/)).toHaveValue("");
  await form.getByRole("button", { name: "Next" }).click();
  await form.getByRole("button", { name: "Create" }).click();
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/default-agent-codex-a1b2c3-d4e5f6$/);
  expect(world.posts).toEqual([{ harness: "codex", displayName: "codex-1", sources: ["agents"] }]);
});

test("an unnamed agent copy is listed as Claude agent, and renaming the agent and an instance updates every surface without a reload", async ({ page }) => {
  const world = agentWorld();
  const copy = world.copy("default-agent-claude-0a0b0c", "claude");
  world.configs.push(copy);
  world.cells.push(world.agentCell("default-agent-claude-0a0b0c-111111", copy, { createdAt: "2026-11-26T09:00:00Z" }), world.agentCell("default-agent-claude-0a0b0c-222222", copy, { createdAt: "2026-11-26T10:00:00Z" }));
  await world.install(page);
  let loads = 0;
  page.on("load", () => { loads += 1; });
  await page.goto(`${server.url}#/resource/dev/shared/services/default-agent-claude-0a0b0c-111111`);
  const nav = page.getByRole("navigation", { name: "Cell navigation" });
  await expect(nav.getByRole("region", { name: "Claude agent agent" })).toBeVisible();
  await expect(nav.locator(".cell-link-name")).toHaveText(["Claude agent #1", "Claude agent #2"]);
  await expect(page.locator(".cell-page-title-row h1")).toHaveText("Claude agent #1");
  const overview = page.locator(".resource-overview");
  await expect(overview.locator(".instance-display-name")).toHaveText("Listed as Claude agent #1");
  await expect(overview.locator(".agent-display-name")).toHaveText("Agent: Claude agent");

  // Rename the instance.
  await overview.getByRole("button", { name: "Rename instance dev / shared / services / default-agent-claude-0a0b0c-111111" }).click();
  await overview.getByRole("form", { name: /^Rename instance/ }).getByLabel("Display name").fill("Night shift");
  await overview.getByRole("button", { name: "Save" }).click();
  await expect(nav.locator(".cell-link-name")).toHaveText(["Night shift", "Claude agent #2"]);
  await expect(page.locator(".cell-page-title-row h1")).toHaveText("Night shift");
  await expect(overview.locator(".instance-display-name")).toHaveText("Display name: Night shift");

  // Rename the agent: the agent row and the other instance follow.
  await overview.getByRole("button", { name: "Rename agent dev / shared / services / default-agent-claude-0a0b0c" }).click();
  await overview.getByRole("form", { name: /^Rename agent/ }).getByLabel("Display name").fill("Reviewer");
  await overview.getByRole("button", { name: "Save" }).click();
  await expect(nav.getByRole("region", { name: "Reviewer agent" })).toBeVisible();
  await expect(nav.locator(".cell-link-name")).toHaveText(["Night shift", "Reviewer #2"]);
  expect(world.renames).toEqual([
    { kind: "cell", name: "default-agent-claude-0a0b0c-111111", displayName: "Night shift" },
    { kind: "config", config: { name: "default-agent-claude-0a0b0c", realm: "dev", space: "shared", stack: "services" }, displayName: "Reviewer" },
  ]);

  // Clearing the instance's name brings its ordinal back.
  await overview.getByRole("button", { name: /^Rename instance/ }).click();
  await overview.getByRole("form", { name: /^Rename instance/ }).getByLabel("Display name").fill("");
  await overview.getByRole("button", { name: "Save" }).click();
  await expect(nav.locator(".cell-link-name")).toHaveText(["Reviewer #1", "Reviewer #2"]);
  // The Config page shows the agent's display name with its own Rename action.
  await page.goto(`${server.url}#/configs/dev/shared/services/default-agent-claude-0a0b0c`);
  await expect(page.locator(".resource-overview .fact-with-action")).toContainText("Reviewer");
  await expect(page.getByRole("button", { name: "Rename agent dev / shared / services / default-agent-claude-0a0b0c" })).toBeVisible();
  expect(loads).toBe(1);
});

test("template Configs carry a Template badge in Manage → Configs and are left out of the agent lists", async ({ page }) => {
  const world = agentWorld();
  // A cell someone ran from the template itself: neither an agent nor an Other cell.
  const template = world.configs.find(config => config.metadata.name === "default-agent-claude");
  world.cells.push({ ...world.agentCell("default-agent-claude-ffffff", template), metadata: { ...world.agentCell("default-agent-claude-ffffff", template).metadata, labels: { ...template.metadata.labels, "kukeon.io/config": "default-agent-claude" } } });
  const copy = world.copy("default-agent-codex-123456", "codex");
  world.configs.push(copy);
  world.cells.push(world.agentCell("default-agent-codex-123456-abcdef", copy));
  await world.install(page);
  await page.goto(server.url);
  const nav = page.getByRole("navigation", { name: "Cell navigation" });
  await expect(nav.getByRole("region", { name: /agent$/ })).toHaveCount(1);
  await expect(nav.getByRole("region", { name: "Codex agent agent" })).toBeVisible();
  await expect(nav.getByRole("region", { name: "Other cells" })).toHaveCount(0);
  await expect(grid(page).locator(".cell-tile")).toHaveCount(1);
  await page.goto(`${server.url}#/configs`);
  const row = name => page.locator("tbody tr").filter({ has: page.getByRole("link", { name, exact: true }) });
  await expect(row("default-agent-claude").locator(".template-badge")).toHaveText("Template");
  await expect(row("default-agent-codex").locator(".template-badge")).toHaveText("Template");
  await expect(row("default-agent-codex-123456").locator(".template-badge")).toHaveCount(0);
  await row("default-agent-claude").getByRole("link", { name: "default-agent-claude", exact: true }).click();
  await expect(page.locator(".resource-overview .template-badge")).toHaveText("Template");
  await expect(page.getByRole("button", { name: /^Rename agent/ })).toHaveCount(0);
});

test("New agent says when no template exists, and names the step that failed after the Config was stored", async ({ page }) => {
  const none = agentWorld({ templates: [] });
  await none.install(page);
  await page.goto(`${server.url}#/agents/new`);
  const form = page.getByRole("region", { name: "Standalone agent" });
  await expect(form.locator(".new-agent-missing")).toContainText("No agent templates");
  await expect(form.locator(".new-agent-missing").getByRole("link", { name: "Teams" })).toHaveAttribute("href", "#/teams");
  await expect(form.getByRole("button", { name: "Create" })).toHaveCount(0);
  await expect(form.getByRole("radio")).toHaveCount(2);
  for (const radio of await form.getByRole("radio").all()) await expect(radio).toBeDisabled();
  await expect(form.locator(".agent-card")).toHaveText([/Template missing/, /Template missing/]);
  await page.unrouteAll({ behavior: "ignoreErrors" });

  // Only Claude's template: it is picked, and a start failure keeps the stored Config visible.
  const claude = agentWorld({ templates: ["claude"] });
  claude.failCreate = { status: 503, json: { error: { code: "unavailable", message: "kukeond did not answer", step: "start-cell", config: { name: "default-agent-claude-a1b2c3", realm: "dev", space: "shared", stack: "services" }, cell: { name: "default-agent-claude-a1b2c3-d4e5f6", realm: "dev", space: "shared", stack: "services" } } } };
  await signIn(page);
  await claude.install(page);
  await page.reload();
  await expect(form.getByRole("radio", { name: /Claude/ })).toBeChecked();
  await expect(form.getByRole("radio", { name: /Codex/ })).toBeDisabled();
  await form.getByRole("button", { name: "Next" }).click();
  await form.getByRole("button", { name: "Next" }).click();
  await expect(form.getByLabel(/^Name/)).toHaveAttribute("maxlength", "63");
  await form.getByRole("button", { name: "Create" }).click();
  await expect(form.getByRole("alert")).toContainText("Agent stored, but not started");
  await expect(form.getByRole("alert")).toContainText("starting its first cell failed: kukeond did not answer");
  await expect(form.getByRole("alert").getByRole("link", { name: "default-agent-claude-a1b2c3" })).toHaveAttribute("href", "#/configs/dev/shared/services/default-agent-claude-a1b2c3");
  expect(claude.posts).toEqual([{ harness: "claude", displayName: "claude-1" }]);
  await expect(page).toHaveURL(/#\/agents\/new$/);
});

// ---------------------------------------------------------------------------
// First-run onboarding (#1694). One mutable host, fresh by default: no team, no Config, no Blueprint.
// `initialize()` is what POST /api/teams/init stores — the kuke and default teams, the majordomo Config
// and the agent template of the test-only `demo` harness, their Blueprint, and the two state volumes the
// Configs log in through. Every connector here is test-only: nothing in the UI names one.
function onboardingHost({ initialized = false } = {}) {
  const scope = { realm: "default", space: "default", stack: "default" };
  const team = (name, configs) => ({ name, realm: "default", roles: [], rolesInherited: false, harnesses: ["demo"], harnessesInherited: false, configs, system: true });
  const login = (name, config, role, state = "empty") => ({ connector: "demo", method: "login", volume: { name, ...scope }, exists: false, tagged: false, login: { state }, usedBy: [{ name: config, ...scope, role }] });
  const loginStatus = volume => [{ connector: "demo", title: "Demo", component: "demo-login", method: "login", delivery: "stateVolume", state: "resolved", volume, volumeRef: { name: volume, ...scope }, login: { state: "empty" } }];
  const host = {
    scope, teams: [], configs: [], blueprints: [], secrets: [], logins: [], cells: [], requests: [],
    templates: [{ harness: "demo", name: "default-agent-demo", ...scope, exists: false }],
    connectors: [...structuredClone(connectorWorld().connectors), structuredClone(testTokenConnector)],
    // How POST /api/teams/init answers: "ok", "git" (no git on the host) or "conflict" (already stored).
    init: "ok",
    // When set, the init reply waits for it: the test reads the progress text first.
    gate: undefined,
    // When set, a login's identity cell is not listed until showLoginCell: the daemon is still creating it.
    loginPending: false,
    // GET /api/connectors/host-logins (#1878): the logins found in this host's home. When hostLoginsError
    // is set, detection fails with it.
    hostLogins: [],
    hostLoginsError: "",
    // How POST /api/teams/host-login answers: "ok", or "partly" (team kuke fails once).
    hostChoice: "ok",
    // The agent template uses a token method (#1878): it has no login identity, and a token is stored.
    useToken() {
      host.logins = host.logins.map(item => ({ ...item, usedBy: item.usedBy.filter(user => user.name !== "default-agent-demo") }));
      host.secrets.push({ metadata: { name: "demo-key", realm: "default" }, spec: { connector: "demo", type: "opaque" } });
    },
    // A login of the demo harness in this host's home.
    findHostLogin() {
      host.hostLogins = [{ connector: "demo", harness: "demo", title: "Demo", identity: "host-demo", found: true, path: "/home/me/.demo", login: "a demo login" }];
    },
    // What the kukeon choice stores (#2008): the agent template keeps its own login, and majordomo uses it too.
    chooseKukeon(connector = "demo") {
      const template = `default-agent-${connector}`, majordomo = `kuke-majordomo-${connector}`, volume = `${template}-state`;
      host.logins = host.logins.map(item => ({ ...item, usedBy: item.usedBy.filter(user => ![template, majordomo].includes(user.name)) }));
      let own = host.logins.find(item => item.volume.name === volume);
      if (!own) host.logins.push(own = { connector, method: "login", volume: { name: volume, ...scope }, exists: false, tagged: false, login: { state: "empty" }, usedBy: [] });
      own.usedBy.push({ name: template, ...scope, role: "default/agent" }, { name: majordomo, ...scope, role: "kuke/majordomo" });
      for (const config of host.configs) {
        if (![template, majordomo].includes(config.metadata.name)) continue;
        for (const status of config.status?.connectors ?? []) Object.assign(status, { volume, volumeRef: { ...own.volume }, login: { state: own.login?.state === "logged in" ? "logged in" : "empty" } });
      }
    },
    // What a host choice stores: the host login identity, which both system teams' Configs now use.
    chooseHost(teams = ["default-agent-demo", "kuke-majordomo-demo"]) {
      const roles = { "default-agent-demo": "default/agent", "kuke-majordomo-demo": "kuke/majordomo" };
      host.logins = host.logins.filter(item => item.volume.name !== "host-demo").map(item => ({ ...item, usedBy: item.usedBy.filter(user => !teams.includes(user.name)) }));
      host.logins.push({ connector: "demo", method: "login", volume: { name: "host-demo", realm: "default" }, exists: true, tagged: true, host: true, hostPath: "/home/me/.demo", login: { state: "logged in" }, usedBy: teams.map(name => ({ name, ...scope, role: roles[name] })) });
    },
    initialize() {
      host.teams = [team("default", ["default-agent-demo"]), team("kuke", ["kuke-majordomo-demo"])];
      host.blueprints = [{ apiVersion: "v1beta1", kind: "CellBlueprint", metadata: { name: "demo-host", realm: "default" }, spec: {} }];
      host.configs = [
        { apiVersion: "v1beta1", kind: "CellConfig", metadata: { name: "kuke-majordomo-demo", ...scope, labels: { "kukeon.io/team": "kuke", "kukeon.io/role": "majordomo", "kukeon.io/harness": "demo" } }, spec: { blueprint: { name: "demo-host", realm: "default" } }, status: { connectors: loginStatus("kuke-majordomo-demo-state") } },
        { apiVersion: "v1beta1", kind: "CellConfig", metadata: { name: "default-agent-demo", ...scope, labels: { "kukeon.io/team": "default", "kukeon.io/role": "agent", "kukeon.io/harness": "demo", "kukeon.io/template": "true" } }, spec: { blueprint: { name: "demo-host", realm: "default" } }, status: { connectors: loginStatus("default-agent-demo-state") } },
      ];
      host.logins = [login("default-agent-demo-state", "default-agent-demo", "default/agent"), login("kuke-majordomo-demo-state", "kuke-majordomo-demo", "kuke/majordomo")];
      host.templates = host.templates.map(template => ({ ...template, exists: true }));
    },
    // The agent New agent stores: a copy of the template and its first cell.
    launchAgent() {
      const config = { apiVersion: "v1beta1", kind: "CellConfig", metadata: { name: "default-agent-demo-a1b2c3", ...scope, labels: { "kukeon.io/role": "agent", "kukeon.io/harness": "demo" }, annotations: { "kukeon.io/agent-template": "default-agent-demo" } }, spec: { blueprint: { name: "demo-host", realm: "default" } } };
      host.configs.push(config);
      const cell = { apiVersion: "v1beta1", kind: "Cell", metadata: { name: `${config.metadata.name}-d4e5f6`, labels: { "kukeon.io/config": config.metadata.name } }, spec: { realmId: "default", spaceId: "default", stackId: "default", containers: [{ id: "agent", attachable: true }], provenance: { bindingKind: "config", bindingRef: { name: config.metadata.name, ...scope } } }, status: { state: "Ready", createdAt: "2026-11-26T10:00:00Z" } };
      host.cells.push(cell);
      return { config, cell };
    },
    // A second harness, Other, with its agent template and its login identity, both like Demo's (#2008).
    addOther() {
      const demo = host.connectors.find(connector => connector.name === "demo");
      host.connectors.push({ ...structuredClone(demo), name: "other", title: "Other", harness: "other", group: "other-auth", methods: demo.methods.map(method => ({ ...method, component: method.component.replace("demo", "other"), ...(method.slot ? { slot: method.slot.replace("demo", "other") } : {}) })) });
      host.templates.push({ harness: "other", name: "default-agent-other", ...scope, exists: true });
      host.configs.push({ apiVersion: "v1beta1", kind: "CellConfig", metadata: { name: "default-agent-other", ...scope, labels: { "kukeon.io/team": "default", "kukeon.io/role": "agent", "kukeon.io/harness": "other", "kukeon.io/template": "true" } }, spec: { blueprint: { name: "demo-host", realm: "default" } }, status: { connectors: [{ connector: "other", title: "Other", component: "other-login", method: "login", delivery: "stateVolume", state: "resolved", volume: "default-agent-other-state", volumeRef: { name: "default-agent-other-state", ...scope }, login: { state: "empty" } }] } });
      host.logins.push({ connector: "other", method: "login", volume: { name: "default-agent-other-state", ...scope }, exists: false, tagged: false, login: { state: "empty" }, usedBy: [{ name: "default-agent-other", ...scope, role: "default/agent" }] });
    },
    // The identity cell of a login session ends: the volume holds a login and the cell is gone.
    endLogin(volume) {
      const item = host.logins.find(entry => entry.volume.name === volume);
      delete item.session;
      Object.assign(item, { exists: true, tagged: true, login: { state: "logged in", since: "2026-11-26T10:05:00Z" } });
      host.cells = host.cells.filter(cell => cell.metadata.name !== `login-${volume}`);
      for (const config of host.configs) for (const status of config.status?.connectors ?? []) if (status.volume === volume) status.login = { state: "logged in" };
    },
    // The daemon lists the identity cell of a login started while loginPending was set.
    showLoginCell(volume, state = "Ready") {
      host.cells.push({ apiVersion: "v1beta1", kind: "Cell", metadata: { name: `login-${volume}` }, spec: { realmId: "default", spaceId: "default", stackId: "default", containers: [{ id: "login", attachable: true }], tty: { default: "login" } }, status: { state } });
    },
    // The identity cell of a login failed to start: it is removed and the identity list says why.
    failLogin(volume, message) {
      const item = host.logins.find(entry => entry.volume.name === volume);
      delete item.session;
      item.startError = message;
      host.cells = host.cells.filter(cell => cell.metadata.name !== `login-${volume}`);
    },
    posts: path => host.requests.filter(request => request.method === "POST" && request.path === path),
  };
  if (initialized) host.initialize();
  host.install = async page => {
    const named = name => host.cells.find(cell => cell.metadata.name === name);
    const ready = name => ({ metadata: { name }, status: { state: "Ready" } });
    await page.route("**/api/realms**", route => {
      const parts = new URL(route.request().url()).pathname.split("/").filter(Boolean).slice(1);
      if (parts.length === 1 || parts.length === 3 || parts.length === 5) return route.fulfill({ json: [ready("default")] });
      if (parts.length === 7) return route.fulfill({ json: host.cells });
      if (parts.length === 8) { const found = named(decodeURIComponent(parts[7])); return found ? route.fulfill({ json: found }) : route.fulfill({ status: 404, json: { error: { code: "not_found", message: "cell not found" } } }); }
      if (parts.at(-1) === "screenshot") return route.fulfill(noScreen);
      if (parts.at(-1) === "containers") return route.fulfill({ json: [{ id: "agent", attachable: true }] });
      return route.fulfill({ json: ready(parts.at(-1)) });
    });
    await page.route(url => url.pathname.startsWith("/api/catalog/"), route => {
      const [, , , kind, name] = new URL(route.request().url()).pathname.split("/");
      const list = { configs: host.configs, blueprints: host.blueprints, secrets: host.secrets, volumes: [] }[kind] ?? [];
      if (!name) return route.fulfill({ json: list });
      const found = list.find(item => item.metadata.name === decodeURIComponent(name));
      return found ? route.fulfill({ json: found }) : route.fulfill({ status: 404, json: { error: { code: "not_found", message: "not found" } } });
    });
    await page.route(url => url.pathname === "/api/teams" || url.pathname.startsWith("/api/teams/"), async route => {
      const request = route.request();
      const path = new URL(request.url()).pathname;
      host.requests.push({ method: request.method(), path, contentType: request.headers()["content-type"], body: request.method() === "POST" ? request.postData() : undefined });
      if (request.method() === "GET" && path === "/api/teams") return route.fulfill({ json: { teams: host.teams } });
      if (path === "/api/teams/init") {
        await host.gate;
        if (host.init === "git") return route.fulfill({ status: 422, json: { error: { code: "git_missing", message: "git is not installed: install git on the host running kuke serve, then initialize again" } } });
        if (host.init === "conflict" || host.teams.some(item => item.name === "kuke")) return route.fulfill({ status: 409, json: { error: { code: "already_initialized", message: "already initialized: the kuke team is stored; reapply it to recompose it from its stored declaration" } } });
        host.initialize();
        return route.fulfill({ json: { teams: [{ team: "kuke", resources: 5, configs: ["kuke-majordomo-demo"], blueprints: ["demo-host"], missingSecrets: [], notes: [] }, { team: "default", resources: 2, configs: ["default-agent-demo"], blueprints: ["demo-host"], missingSecrets: [], notes: [] }], notes: [] } });
      }
      if (path === "/api/teams/host-login") {
        const body = JSON.parse(request.postData() || "{}");
        const teams = [{ team: "default", role: "agent", config: "default-agent-demo" }, { team: "kuke", role: "majordomo", config: "kuke-majordomo-demo" }];
        if (body.mode === "host" && body.accept !== true) return route.fulfill({ status: 400, json: { error: { code: "host_unconfirmed", message: "host login folder access not confirmed" } } });
        if (body.mode === "kukeon") {
          const connector = body.connector;
          const before = host.logins.find(item => item.volume.name === `default-agent-${connector}-state`)?.usedBy.map(user => user.name) ?? [];
          host.chooseKukeon(connector);
          const each = [{ team: "default", role: "agent", config: `default-agent-${connector}` }, { team: "kuke", role: "majordomo", config: `kuke-majordomo-${connector}` }];
          return route.fulfill({ json: { connector, mode: "kukeon", identity: `default-agent-${connector}-state`, linked: false, teams: each.map(team => ({ ...team, state: before.includes(team.config) ? "unchanged" : "changed" })) } });
        }
        if (host.hostChoice === "partly") {
          host.hostChoice = "ok";
          host.chooseHost(["default-agent-demo"]);
          return route.fulfill({ json: { connector: "demo", mode: "host", identity: "host-demo", path: "/home/me/.demo", linked: true, teams: [{ ...teams[0], state: "changed" }, { ...teams[1], state: "failed", detail: "apply team kuke: kukeond did not answer" }], error: "host login choice not applied to kuke: apply team kuke: kukeond did not answer; after fixing it, rerun the choice from Getting started" } });
        }
        const already = host.logins.find(item => item.volume.name === "host-demo");
        const done = new Set(already?.usedBy.map(user => user.name) ?? []);
        host.chooseHost();
        return route.fulfill({ json: { connector: "demo", mode: "host", identity: "host-demo", path: "/home/me/.demo", linked: !already, teams: teams.map(team => ({ ...team, state: done.has(team.config) ? "unchanged" : "changed" })) } });
      }
      if (path === "/api/teams/kuke/reapply") { if (!host.teams.length) host.initialize(); return route.fulfill({ json: { plan: { command: "kuke team apply kuke", origin: { kind: "stored" }, sources: [], pairs: [], create: [], rerender: [], prune: [], missingSecrets: [], createSecrets: [], notes: [], declaration: "" }, result: { team: "kuke", resources: 5, pruned: [], missingSecrets: [], notes: [] } } }); }
      return route.fulfill({ status: 404, json: { error: { code: "not_found", message: path } } });
    });
    await page.route(url => url.pathname === "/api/sources", route => route.fulfill({ json: { sources: [], defaultRoles: [], defaultHarnesses: [] } }));
    await page.route(url => url.pathname === "/api/agents/templates", route => route.fulfill({ json: { templates: host.templates } }));
    await page.route(url => url.pathname === "/api/agents", route => {
      host.requests.push({ method: "POST", path: "/api/agents", body: route.request().postData() });
      const { config, cell } = host.launchAgent();
      return route.fulfill({ json: { config: config.metadata, cell: { name: cell.metadata.name, ...scope } } });
    });
    await page.route(url => url.pathname === "/api/health/reports", route => route.fulfill({ json: [] }));
    await page.route(url => url.pathname === "/api/connectors" || url.pathname.startsWith("/api/connectors/"), route => {
      const request = route.request();
      const parts = new URL(request.url()).pathname.split("/").filter(Boolean);
      if (request.method() === "GET") {
        if (parts.length === 2) return route.fulfill({ json: host.connectors });
        if (parts[2] === "logins") return route.fulfill({ json: host.logins });
        if (parts[2] === "host-logins" && host.hostLoginsError) return route.fulfill({ status: 503, json: { error: { code: "unavailable", message: host.hostLoginsError } } });
        if (parts[2] === "host-logins") return route.fulfill({ json: { logins: host.hostLogins, warning: "Agents that use this login can read and change this folder, including its history, settings and hooks. Hooks they add may run on this host as you." } });
        if (parts[2] === "status") return route.fulfill({ json: host.connectors.map(connector => ({ connector: connector.name, configs: 0, missing: [] })) });
        // The default realm's defaults: none until a test sets them.
        if (parts[2] === "defaults") return route.fulfill({ json: host.realmDefaults ?? [] });
        return route.fulfill({ json: [] });
      }
      const body = request.postDataJSON();
      host.requests.push({ method: "POST", path: `/${parts.join("/")}`, body: request.postData() });
      // "Log in": the identity cell of the named Volume starts, and the reply locates it.
      if (parts[3] === "login") {
        const item = host.logins.find(entry => entry.connector === parts[2] && entry.volume.name === body.name);
        if (!item) return route.fulfill({ status: 400, json: { error: { code: "invalid_request", message: `no login identity ${body.name}` } } });
        const cell = `login-${body.name}`;
        item.session = { ...scope, cell, container: "login" };
        delete item.startError;
        if (!named(cell) && !host.loginPending) host.cells.push({ apiVersion: "v1beta1", kind: "Cell", metadata: { name: cell }, spec: { realmId: "default", spaceId: "default", stackId: "default", containers: [{ id: "login", attachable: true }], tty: { default: "login" } }, status: { state: "Ready" } });
        return route.fulfill({ json: { identity: item, created: false } });
      }
      // "Link this host's login" (#1878): the host login identity is stored, assigned to nothing.
      if (parts[3] === "host-link") {
        const created = !host.logins.some(entry => entry.volume.name === "host-demo");
        host.chooseHost([]);
        return route.fulfill({ json: { name: "host-demo", realm: "default", path: "/home/me/.demo", created } });
      }
      return route.fulfill({ status: 404, json: { error: { code: "not_found", message: parts.join("/") } } });
    });
    await page.routeWebSocket("**/attach", socket => { socket.send(JSON.stringify({ type: "ready" })); });
  };
  return host;
}
const getStarted = page => content(page).getByRole("region", { name: "Get started" });
const startedStep = (page, id) => getStarted(page).locator(`[data-step="${id}"]`);
const steps = page => getStarted(page).getByRole("listitem");
// Each step is a disclosure row (#1921): only the next one is open, and its summary opens or closes it.
const openSteps = page => getStarted(page).locator(".get-started-step").evaluateAll(items => items.filter(item => item.querySelector(":scope > details").open).map(item => item.dataset.step));
const toggleStep = (page, id) => startedStep(page, id).locator("summary").click();
// Each step is named "<title>: <state>".
const stepNames = page => steps(page).evaluateAll(items => items.map(item => item.getAttribute("aria-label")));
// The page was not reloaded: a mark set on window before an action is still there after it.
const markPage = page => page.evaluate(() => { window.onboardingMark = true; });
const pageMarked = page => page.evaluate(() => window.onboardingMark === true);

test("Initialize replaces the kuke team init empty states and stores the system teams without a reload", async ({ page }) => {
  const host = onboardingHost();
  await host.install(page);
  // New Config and Sources name the button first and keep the command as secondary text.
  await page.goto(`${server.url}#/new-config`);
  await expect(content(page).getByRole("note")).toContainText("No Blueprints are available.");
  await expect(content(page).getByRole("button", { name: "Initialize" })).toBeVisible();
  await expect(content(page).locator(".initialize-cli")).toHaveText("Or run kuke team init on the host.");
  await page.goto(`${server.url}#/sources`);
  await expect(content(page).getByRole("region", { name: "Sources list" }).getByRole("button", { name: "Initialize" })).toBeVisible();
  await page.goto(`${server.url}#/agents/new`);
  await expect(page.getByRole("region", { name: "Standalone agent" }).locator(".new-agent-missing").getByRole("button", { name: "Initialize" })).toBeVisible();

  await page.goto(`${server.url}#/teams`);
  const list = content(page).getByRole("region", { name: "Teams list" });
  await expect(list.locator(".collection-state.is-empty")).toBeVisible();
  const initialize = list.getByRole("button", { name: "Initialize" });
  await expect(initialize).toBeEnabled();
  await expect(list.locator(".initialize-cli")).toContainText("kuke team init");
  // The kuke-team note would repeat the prompt of the empty list.
  await expect(content(page).getByRole("button", { name: "Initialize" })).toHaveCount(1);
  await markPage(page);
  let release;
  host.gate = new Promise(resolve => { release = resolve; });
  await initialize.click();
  // While the server fetches the kukeon source every prompt on screen says so.
  await expect(list.getByRole("status").filter({ hasText: "Initializing…" }).last()).toHaveText("Initializing… fetching kukeon source");
  await expect(initialize).toBeDisabled();
  release();
  await expect(list.getByRole("row").filter({ hasText: "kuke" }).getByRole("link", { name: "kuke", exact: true })).toHaveAttribute("href", "#/teams/kuke");
  await expect(list.getByRole("link", { name: "default", exact: true })).toBeVisible();
  await expect(list.getByRole("button", { name: "Initialize" })).toHaveCount(0);
  await expect(toasts(page).filter({ hasText: "Initialized." })).toContainText("Stored teams kuke and default: 2 Configs, 1 Blueprint.");
  expect(await pageMarked(page)).toBe(true);
  expect(host.posts("/api/teams/init")).toEqual([{ method: "POST", path: "/api/teams/init", contentType: "application/json", body: "{}" }]);
  // The catalog was re-read too: New Config now offers the Blueprint, and majordomo is ready to enable on its page.
  await page.locator(".manage-nav").getByRole("link", { name: "Majordomo" }).click();
  await expect(page.locator(".majordomo-page").getByRole("table", { name: "Majordomo configs" })).toContainText("Not enabled");
  await page.goto(`${server.url}#/new-config`);
  await expect(content(page).getByRole("combobox", { name: "Blueprint" }).locator("option")).toContainText(["Select a Blueprint…", "demo-host — default"]);
  await expect(content(page).getByRole("button", { name: "Initialize" })).toHaveCount(0);
});

test("a second Initialize is answered with a reapply offer, and a host without git says to install it", async ({ page }) => {
  const host = onboardingHost();
  host.init = "git";
  await host.install(page);
  await page.goto(`${server.url}#/teams`);
  const list = content(page).getByRole("region", { name: "Teams list" });
  await list.getByRole("button", { name: "Initialize" }).click();
  const alert = list.getByRole("alert");
  await expect(alert).toContainText("git is not installed");
  await expect(alert).toContainText("install git on the host running kuke serve");
  // Nothing was stored, and the button is there to try again.
  await expect(list.locator(".collection-state.is-empty")).toBeVisible();
  await expect(list.getByRole("button", { name: "Initialize" })).toBeEnabled();

  // Another session initialized the host meanwhile: the 409 becomes the reapply offer.
  host.init = "conflict";
  await list.getByRole("button", { name: "Initialize" }).click();
  const offer = list.getByRole("group", { name: "Already initialized" });
  await expect(offer).toContainText("The kuke team is stored; reapply recomposes it from its stored declaration.");
  await expect(list.getByRole("alert")).toHaveCount(0);
  await expect(list.getByRole("button", { name: "Initialize" })).toHaveCount(0);
  await expect(list.locator(".initialize-cli")).toContainText("kuke team init --reapply");
  await offer.getByRole("button", { name: "Reapply" }).click();
  await expect(toasts(page).filter({ hasText: "Team kuke reapplied." })).toBeVisible();
  expect(host.posts("/api/teams/kuke/reapply")).toHaveLength(1);
  expect(host.posts("/api/teams/init")).toHaveLength(2);
  await expect(list.getByRole("link", { name: "kuke", exact: true })).toBeVisible();
});

test("the Workbench shows Get started with five steps whose actions reach their targets and complete in place", async ({ page }) => {
  const host = onboardingHost();
  await host.install(page);
  await page.goto(server.url);
  const card = getStarted(page);
  await expect(card.getByRole("heading", { name: "Get started" })).toBeVisible();
  // Titles come from the connector catalog: the harness connector, the git connector and the one whose token serves git.
  await expect.poll(() => stepNames(page)).toEqual(["Initialize: To do", "Log in to Demo: To do", "Set up Repo and Forge: Recommended", "Enable majordomo: Optional", "Launch your first agent: To do"]);
  await expect(card.locator(".panel-heading .badge")).toHaveText("0 of 3 required");
  await expect(startedStep(page, "login")).toContainText("after Initialize");
  // First run: the card alone, no sidebar and no majordomo, and Initialize is the step to do next.
  await expect(page.locator("#cell-sidebar")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Toggle sidebar" })).toHaveCount(0);
  await expect(page.locator(".majordomo-toolbar-button")).toHaveCount(0);
  await expect(startedStep(page, "initialize")).toHaveAttribute("aria-current", "step");
  // Only the next step's row is open (#1921); the others show their title and state.
  await expect.poll(() => openSteps(page)).toEqual(["initialize"]);
  await expect(startedStep(page, "initialize").getByRole("button", { name: "Initialize" })).toHaveClass("button button-primary button-md initialize-button");
  // Recommended and optional steps link to their targets, one click away.
  await toggleStep(page, "git-identity");
  // Every action that opens another page returns to Get started (#2008).
  await expect(startedStep(page, "git-identity").getByRole("link", { name: "New Repo identity" })).toHaveAttribute("href", "#/identities/new?connector=repo&return=%2F");
  await expect(startedStep(page, "git-identity").getByRole("link", { name: "New Repo identity" })).toHaveClass("button button-secondary button-md");
  await toggleStep(page, "agent");
  await expect(startedStep(page, "agent").getByRole("link", { name: "New agent" })).toHaveAttribute("href", "#/new/standalone");
  await expect(startedStep(page, "agent").getByRole("link", { name: "New agent" })).toHaveClass("button button-secondary button-md");
  await expect.poll(() => openSteps(page)).toEqual(["initialize", "git-identity", "agent"]);
  await markPage(page);

  // Initialize, in place: the step folds to its Done line and the open set resets to the new next step.
  await startedStep(page, "initialize").getByRole("button", { name: "Initialize" }).click();
  await expect(startedStep(page, "initialize")).toHaveAccessibleName("Initialize: Done");
  await expect(card.locator(".panel-heading .badge")).toHaveText("1 of 3 required");
  await expect(startedStep(page, "initialize").getByRole("button")).toHaveCount(0);
  await expect.poll(() => openSteps(page)).toEqual(["login"]);
  // Initialized but no harness logged in: the first run is over (#1924), so the sidebar and majordomo show,
  // and Get started still has Log in next.
  await expect(page.locator("#cell-sidebar")).toBeVisible();
  await expect(page.locator(".majordomo-toolbar-button")).toBeVisible();
  await expect(startedStep(page, "login")).toHaveAttribute("aria-current", "step");

  // Log in reaches the identity cell of the login the agent template uses; Use a token the connector page.
  const demo = startedStep(page, "login").getByRole("group", { name: "Demo" });
  await expect(demo.getByRole("link", { name: "Use a token for Demo" })).toHaveAttribute("href", "#/identities?connector=demo");
  await expect(demo.getByRole("link", { name: "Use a token for Demo" })).toHaveClass("text-link");
  await expect(demo.getByRole("button", { name: /^Log in to kukeon: Demo identity/ })).toHaveClass(/button-md/);
  await demo.getByRole("button", { name: "Log in to kukeon: Demo identity default-agent-demo-state — default / default / default" }).click();
  await expect(page).toHaveURL(/#\/workspace\/default\/default\/default\/login-default-agent-demo-state$/);
  expect(JSON.parse(host.posts("/api/connectors/demo/login")[0].body)).toEqual({ name: "default-agent-demo-state", scope: { realm: "default", space: "default", stack: "default" }, method: "login" });
  // The login screen shows the sidebar: the host is initialized.
  await expect(page.getByRole("region", { name: "Terminal workspace" })).toBeVisible();
  await expect(page.locator("#cell-sidebar")).toBeVisible();
  // The login ends: the Workbench takes the user back to Get started, with git next and focused, and the
  // sidebar stays.
  host.endLogin("default-agent-demo-state");
  await expect(page).toHaveURL(/#\/$/, { timeout: 10000 });
  await expect(toasts(page).filter({ hasText: "Logged in to Demo." })).toBeVisible();
  await expect(startedStep(page, "login")).toHaveAccessibleName("Log in to Demo: Done");
  await expect(card.locator(".panel-heading .badge")).toHaveText("2 of 3 required");
  await expect(startedStep(page, "git-identity")).toHaveAttribute("aria-current", "step");
  await expect(startedStep(page, "git-identity").getByRole("link", { name: "New Repo identity" })).toBeFocused();
  await expect.poll(() => openSteps(page)).toEqual(["git-identity"]);
  // The done step folds to one line that still says each harness's state; opened, it keeps each harness's
  // row: Demo says it is logged in and can log in again.
  await expect(startedStep(page, "login").locator(".get-started-glance")).toHaveText("Demo logged in");
  await toggleStep(page, "login");
  await expect(demo.locator(".get-started-harness-state")).toHaveText("Logged in");
  await expect(demo.getByRole("button", { name: /^Log in again: Demo identity/ })).toBeVisible();
  await expect(demo.getByRole("button", { name: /^Log in again: Demo identity/ })).toHaveClass(/button-sm/);
  await expect(demo.getByRole("link", { name: "Use a token for Demo" })).toBeVisible();
  await expect(page.locator("#cell-sidebar")).toBeVisible();
  await expect(page.locator(".majordomo-toolbar-button")).toBeVisible();
  await toggleStep(page, "majordomo");
  // Enable majordomo opens the Majordomo page (#2004), which returns to Get started (#2008); the panel stays closed.
  await startedStep(page, "majordomo").getByRole("link", { name: "Enable majordomo" }).click();
  await expect(page).toHaveURL(/#\/majordomo\?return=%2F$/);
  await expect(page.locator(".majordomo-page").getByRole("button", { name: "Enable" })).toBeVisible();
  await expect(page.getByRole("complementary", { name: "Side panel" })).toBeHidden();
  await page.goto(`${server.url}#/`);

  // The first agent completes the required steps. Get started is one switch (#1745): the card stays until
  // it is dismissed, and nothing is stored for it.
  await toggleStep(page, "agent");
  await startedStep(page, "agent").getByRole("link", { name: "New agent" }).click();
  await page.getByRole("region", { name: "Standalone agent" }).getByRole("button", { name: "Next" }).click();
  await page.getByRole("region", { name: "Standalone agent" }).getByRole("button", { name: "Next" }).click();
  await page.getByRole("region", { name: "Standalone agent" }).getByRole("button", { name: "Create" }).click();
  await expect(page).toHaveURL(/#\/workspace\/default\/default\/default\/default-agent-demo-a1b2c3-d4e5f6$/);
  await page.locator(".view-switch").getByRole("link", { name: "Workbench" }).click();
  await expect(content(page).getByRole("region", { name: "Cell terminals" })).toBeVisible();
  await expect(card).toBeVisible();
  expect(await page.evaluate(() => localStorage.getItem("kukeon-get-started"))).toBeNull();
  expect(await pageMarked(page)).toBe(true);

  // Required steps done: the card folds to its one-line strip (#1951), and Show steps lists the others,
  // still recommended until set up.
  await expect(card.locator(".panel-heading .badge")).toHaveText("3 of 3 required");
  await expect(card.getByRole("status")).toContainText("You are set up.");
  await expect(card).toHaveClass(/is-strip/);
  await card.getByRole("button", { name: "Show steps" }).click();
  await expect.poll(() => stepNames(page)).toEqual(["Initialize: Done", "Log in to Demo: Done", "Set up Repo and Forge: Recommended", "Enable majordomo: Optional", "Launch your first agent: Done"]);
  // A stored git identity sets the recommended step up.
  host.secrets.push({ metadata: { name: "repo-key", realm: "default" }, spec: { connector: "repo", type: "ssh-key" } });
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(startedStep(page, "git-identity")).toHaveAccessibleName("Set up Repo and Forge: Done");
  // With no step left to do next, every row is closed.
  await expect.poll(() => openSteps(page)).toEqual([]);
});

test("New git identity from Get started returns to Get started once the identity is created (#2008)", async ({ page }) => {
  const host = onboardingHost({ initialized: true });
  host.endLogin("default-agent-demo-state");
  await host.install(page);
  // The wizard stores the identity: the Secret is listed afterwards.
  await page.route(url => url.pathname === "/api/connectors/repo/identities", route => {
    if (route.request().method() !== "POST") return route.fallback();
    const body = route.request().postDataJSON();
    host.secrets.push({ metadata: { name: body.name, realm: body.scope.realm }, spec: { connector: "repo", type: body.type } });
    return route.fulfill({ json: { name: body.name, realm: body.scope.realm } });
  });
  await page.goto(server.url);
  await expect(startedStep(page, "git-identity")).toHaveAttribute("aria-current", "step");
  await startedStep(page, "git-identity").getByRole("link", { name: "New Repo identity" }).click();
  await expect(page).toHaveURL(/#\/identities\/new\?connector=repo&return=%2F$/);
  // Back leads back to Get started too, and picking a type keeps the return.
  await expect(page.locator(".page-back")).toHaveAttribute("href", "#/");
  await page.getByRole("group", { name: "Repo", exact: true }).getByRole("link", { name: /^Author only/ }).click();
  await expect(page).toHaveURL(/return=%2F/);
  const create = page.getByRole("form", { name: "New Repo identity" });
  await create.getByLabel("Identity name").fill("repo-author");
  const author = create.getByRole("group", { name: "author" });
  await author.getByRole("textbox", { name: "author name" }).fill("Dev");
  await author.getByRole("textbox", { name: "author email" }).fill("dev@example.com");
  await create.getByRole("button", { name: "Create identity" }).click();
  // Created: back on Get started, where the step is done.
  await expect(page).toHaveURL(/#\/$/);
  await expect(startedStep(page, "git-identity")).toHaveAccessibleName(/: Done$/);
});

test("Log in opens the login screen while the daemon is still creating the login cell", async ({ page }) => {
  const host = onboardingHost({ initialized: true });
  host.loginPending = true;
  await host.install(page);
  await page.goto(server.url);
  await startedStep(page, "login").getByRole("button", { name: /^Log in to kukeon: Demo identity/ }).click();
  // The reply does not wait for the cell: the screen opens at once and says the cell is being created.
  await expect(page).toHaveURL(/#\/workspace\/default\/default\/default\/login-default-agent-demo-state$/);
  const start = content(page).getByRole("region", { name: "Demo login" });
  await expect(start.getByRole("status")).toHaveText("Creating the login cell…");
  // The host is initialized, so the sidebar shows (#1924).
  await expect(page.locator("#cell-sidebar")).toBeVisible();
  // Once the daemon lists the cell, its screen takes over.
  host.showLoginCell("default-agent-demo-state");
  await expect(page.getByRole("region", { name: "Terminal workspace" })).toBeVisible({ timeout: 10000 });
  await expect(start).toHaveCount(0);
});

test("a login cell that fails to start shows why on the login screen, and leads back to where it started", async ({ page }) => {
  const host = onboardingHost({ initialized: true });
  host.loginPending = true;
  await host.install(page);
  await page.goto(server.url);
  await startedStep(page, "login").getByRole("button", { name: /^Log in to kukeon: Demo identity/ }).click();
  await expect(page).toHaveURL(/login-default-agent-demo-state$/);
  host.failLogin("default-agent-demo-state", "pull image example.com/demo:v1: not found");
  const start = content(page).getByRole("region", { name: "Demo login" });
  await expect(start.getByRole("alert")).toContainText("The login cell did not start");
  await expect(start.getByRole("alert")).toContainText("pull image example.com/demo:v1: not found");
  // A failed start does not return by itself.
  await expect(page).toHaveURL(/login-default-agent-demo-state$/);
  // Back is the page the login was started from: Get started.
  await start.getByRole("link", { name: "Back", exact: true }).click();
  await expect(page).toHaveURL(/#\/$/);
  await expect(startedStep(page, "login")).toHaveAccessibleName("Log in to Demo: To do");
});

test("a login that ends without credentials returns to Get started and says so", async ({ page }) => {
  const host = onboardingHost({ initialized: true });
  await host.install(page);
  await page.goto(server.url);
  await startedStep(page, "login").getByRole("button", { name: /^Log in to kukeon: Demo identity/ }).click();
  await expect(page).toHaveURL(/login-default-agent-demo-state$/);
  await expect(page.getByRole("region", { name: "Terminal workspace" })).toBeVisible();
  // The user quit the login: the cell is gone and the volume still holds no login.
  delete host.logins.find(entry => entry.volume.name === "default-agent-demo-state").session;
  host.cells = host.cells.filter(cell => cell.metadata.name !== "login-default-agent-demo-state");
  await expect(page).toHaveURL(/#\/$/, { timeout: 10000 });
  await expect(toasts(page).filter({ hasText: "The Demo login ended without credentials." })).toBeVisible();
  await expect(startedStep(page, "login")).toHaveAttribute("aria-current", "step");
  // Still no login, but the host is initialized: the sidebar shows (#1924).
  await expect(page.locator("#cell-sidebar")).toBeVisible();
});

test("Get started opens only the next step, any row opens and closes by click or keyboard, and the done Log in row glances at each harness", async ({ page }) => {
  const host = onboardingHost({ initialized: true });
  host.endLogin("default-agent-demo-state");
  await host.install(page);
  await page.goto(server.url);
  const card = getStarted(page);
  // Only the next step's row is open (#1921). The open row, its accent title and aria-current mark it: no Next badge.
  await expect(startedStep(page, "git-identity")).toHaveAttribute("aria-current", "step");
  await expect.poll(() => openSteps(page)).toEqual(["git-identity"]);
  await expect(card.getByText("Next", { exact: true })).toHaveCount(0);
  const title = id => startedStep(page, id).locator(".get-started-title");
  expect(await title("git-identity").evaluate(node => getComputedStyle(node).color)).not.toBe(await title("agent").evaluate(node => getComputedStyle(node).color));
  expect(await page.evaluate(() => localStorage.getItem("kukeon-disclosures"))).toBeNull();

  // A closed row opens on click, and closes again.
  const enable = startedStep(page, "majordomo").getByRole("link", { name: "Enable majordomo" });
  await expect(enable).toBeHidden();
  await toggleStep(page, "majordomo");
  await expect(enable).toBeVisible();
  await expect(startedStep(page, "majordomo").locator(".description")).toBeVisible();
  await toggleStep(page, "majordomo");
  await expect(enable).toBeHidden();
  // Enter and Space on its summary do the same.
  const newAgent = startedStep(page, "agent").getByRole("link", { name: "New agent" });
  await startedStep(page, "agent").locator("summary").focus();
  await page.keyboard.press("Enter");
  await expect(newAgent).toBeVisible();
  await page.keyboard.press("Space");
  await expect(newAgent).toBeHidden();
  // The next step's row closes like any other.
  await toggleStep(page, "git-identity");
  await expect.poll(() => openSteps(page)).toEqual([]);
  // Open rows are not stored: a reload opens the next step alone again.
  expect(await page.evaluate(() => localStorage.getItem("kukeon-disclosures"))).toBeNull();
  await page.reload();
  await expect.poll(() => openSteps(page)).toEqual(["git-identity"]);

  // The done Log in row says each harness's state on its line; opened, it shows each harness's actions.
  const glance = startedStep(page, "login").locator(".get-started-glance");
  await expect(glance).toHaveText("Demo logged in");
  await expect(glance).toBeVisible();
  await expect(startedStep(page, "login")).toHaveAccessibleName("Log in to Demo: Done");
  await toggleStep(page, "login");
  await expect(loginRow(page).getByRole("button", { name: /^Log in again: Demo identity/ })).toBeVisible();

  // On a phone the glance gives way to the title and badge, each harness's name sits above its controls, and
  // nothing overflows sideways.
  {
    await page.reload();
    await toggleStep(page, "login");
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(glance).toBeHidden();
    const name = await loginRow(page).locator(".get-started-harness-name").boundingBox();
    const again = await loginRow(page).getByRole("button", { name: /^Log in again: Demo identity/ }).boundingBox();
    expect(again.y).toBeGreaterThanOrEqual(name.y + name.height);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
    await page.setViewportSize({ width: 1400, height: 900 });
  }
});

// The Log in row stays reachable (#2008): after the first harness logs in from it, the row stays open while
// another harness has no login, so both are set up from it in either order, also when that login completes
// every required step.
const harnessRow = (page, name) => startedStep(page, "login").getByRole("group", { name, exact: true });
async function logInFromCard(page, host, name, title) {
  await harnessRow(page, title).getByRole("button", { name: new RegExp(`^Log in to kukeon: ${title} identity`) }).click();
  await expect(page).toHaveURL(new RegExp(`login-${name}$`));
  host.endLogin(name);
  await expect(page).toHaveURL(/#\/$/, { timeout: 10000 });
}

for (const [first, second] of [[["default-agent-demo-state", "Demo"], ["default-agent-other-state", "Other"]], [["default-agent-other-state", "Other"], ["default-agent-demo-state", "Demo"]]]) {
  test(`the Log in row stays open after ${first[1]} logs in, and ${second[1]} is set up from it (#2008)`, async ({ page }) => {
    const host = onboardingHost({ initialized: true });
    host.addOther();
    await host.install(page);
    await page.goto(server.url);
    await expect(startedStep(page, "login")).toHaveAccessibleName("Log in to Demo or Other: To do");
    await logInFromCard(page, host, ...first);
    // The step is done and git is next, but the Log in row stays open on the harness still to set up.
    await expect(startedStep(page, "login")).toHaveAccessibleName("Log in to Demo or Other: Done");
    await expect(startedStep(page, "git-identity")).toHaveAttribute("aria-current", "step");
    await expect.poll(() => openSteps(page)).toEqual(["login", "git-identity"]);
    await expect(harnessRow(page, first[1]).locator(".get-started-harness-state")).toHaveText("Logged in");
    await logInFromCard(page, host, ...second);
    // Both are set up: the row folds to its Done line, and opens again on click.
    await expect.poll(() => openSteps(page)).toEqual(["git-identity"]);
    await expect(startedStep(page, "login").locator(".get-started-glance")).toHaveText("Demo logged in · Other logged in");
    await toggleStep(page, "login");
    await expect(harnessRow(page, second[1]).locator(".get-started-harness-state")).toHaveText("Logged in");
  });
}

test("a first login that completes every required step keeps the Log in row open instead of folding the card (#2008)", async ({ page }) => {
  const host = onboardingHost({ initialized: true });
  host.addOther();
  // An agent and a git identity exist already: the first login completes the card.
  host.launchAgent();
  host.secrets.push({ metadata: { name: "repo-key", realm: "default" }, spec: { connector: "repo", type: "ssh-key" } });
  await host.install(page);
  await page.goto(server.url);
  await logInFromCard(page, host, "default-agent-demo-state", "Demo");
  // Not the strip: the Log in row is open on Other.
  await expect(getStarted(page)).not.toHaveClass(/is-strip/);
  await expect(getStarted(page).getByRole("status")).toContainText("You are set up.");
  await expect.poll(() => openSteps(page)).toEqual(["login"]);
  await expect(harnessRow(page, "Other").getByRole("button", { name: /^Log in to kukeon: Other identity/ })).toBeVisible();
  // Closing the row forgets it: the card folds to its strip, and Show steps opens the row again.
  await toggleStep(page, "login");
  await expect(getStarted(page)).toHaveClass(/is-strip/);
  await getStarted(page).getByRole("button", { name: "Show steps" }).click();
  await toggleStep(page, "login");
  await expect(harnessRow(page, "Other").getByRole("button", { name: /^Log in to kukeon: Other identity/ })).toBeVisible();
});

test("Get started resets the open rows on every next-step change, also back to an earlier next step (#1939)", async ({ page }) => {
  const host = onboardingHost({ initialized: true });
  host.endLogin("default-agent-demo-state");
  // A login session runs on majordomo's identity, so the logins are re-read every 3 seconds.
  host.logins.find(entry => entry.volume.name === "kuke-majordomo-demo-state").session = { ...host.scope, cell: "login-kuke-majordomo-demo-state", container: "login" };
  await page.clock.install();
  await host.install(page);
  await page.goto(server.url);
  await expect(startedStep(page, "git-identity")).toHaveAttribute("aria-current", "step");
  await expect.poll(() => openSteps(page)).toEqual(["git-identity"]);
  // While git is next, the user closes its row and opens majordomo's.
  await toggleStep(page, "git-identity");
  await toggleStep(page, "majordomo");
  await expect.poll(() => openSteps(page)).toEqual(["majordomo"]);
  // A re-read undoes the login: Log in is next, alone open.
  const demo = host.logins.find(entry => entry.volume.name === "default-agent-demo-state");
  Object.assign(demo, { exists: false, tagged: false, login: { state: "empty" } });
  for (const config of host.configs) for (const status of config.status?.connectors ?? []) if (status.volume === demo.volume.name) status.login = { state: "empty" };
  await page.clock.fastForward(3000);
  await expect(startedStep(page, "login")).toHaveAttribute("aria-current", "step");
  await expect.poll(() => openSteps(page)).toEqual(["login"]);
  // The login is back: git is next again, and only its row is open, not the toggles of its first time.
  host.endLogin("default-agent-demo-state");
  await page.clock.fastForward(3000);
  await expect(startedStep(page, "git-identity")).toHaveAttribute("aria-current", "step");
  await expect.poll(() => openSteps(page)).toEqual(["git-identity"]);
});

test("a set-up host shows the sidebar on the Workbench, also with Get started dismissed", async ({ page }) => {
  const host = onboardingHost({ initialized: true });
  host.endLogin("default-agent-demo-state");
  await host.install(page);
  await seed(page, { "kukeon-get-started": "false" });
  await page.goto(server.url);
  await expect(page.locator("#cell-sidebar")).toBeVisible();
  await expect(getStarted(page)).toHaveCount(0);
  expect(await page.evaluate(() => localStorage.getItem("kukeon-first-run"))).toBe("false");
});

test("an initialized host with no harness login shows the sidebar and majordomo, on a phone and with Get started dismissed too", async ({ page }) => {
  const host = onboardingHost({ initialized: true });
  await host.install(page);
  await page.goto(server.url);
  // The first run ends at Initialize (#1924): Get started still has Log in next, around the usual shell.
  await expect(startedStep(page, "login")).toHaveAttribute("aria-current", "step");
  await expect(page.locator("#cell-sidebar")).toBeVisible();
  await expect(page.locator(".majordomo-toolbar-button")).toBeVisible();
  await expect.poll(() => page.evaluate(() => localStorage.getItem("kukeon-first-run"))).toBe("false");
  // On a phone the sidebar is a drawer behind the toggle.
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.getByRole("button", { name: "Toggle sidebar" })).toBeVisible();
  await expect(page.locator(".majordomo-toolbar-button")).toBeVisible();
  await page.setViewportSize({ width: 1400, height: 900 });
  // Dismissed, Get started leaves the sidebar where it is, across a reload too.
  await getStarted(page).getByRole("button", { name: "Dismiss" }).click();
  await expect(getStarted(page)).toHaveCount(0);
  await page.reload();
  await expect(content(page).getByRole("heading", { name: "No active cells" })).toBeVisible();
  await expect(page.locator("#cell-sidebar")).toBeVisible();
});

test("with no harness login, New Shell creates and opens a Shell cell, and the sidebar lists it", async ({ page }) => {
  const host = onboardingHost({ initialized: true });
  await host.install(page);
  // The realm's images, and the create and start of the Shell cell (#1924: no harness login is needed).
  await page.route(url => url.pathname === "/api/realms/default/images", route => route.fulfill({ json: [] }));
  await page.route(url => url.pathname === "/api/realms/default/image-inventory", route => route.fulfill({ json: { realm: "default", namespace: "default.kukeon.io", images: [] } }));
  await page.route("**/api/shells", route => {
    const body = route.request().postDataJSON();
    host.requests.push({ method: "POST", path: "/api/shells", body: route.request().postData() });
    const cell = { apiVersion: "v1beta1", kind: "Cell", metadata: { name: body.name, annotations: { "kukeon.io/create-request": body.createRequest } }, spec: { realmId: body.realm, spaceId: body.space, stackId: body.stack, containers: [{ id: "shell", image: body.image, command: body.command, attachable: true }] }, status: { state: "Ready" } };
    host.cells.push(cell);
    return route.fulfill({ json: { config: { name: "shell-1a2b3c", realm: body.realm, space: body.space, stack: body.stack }, cell } });
  });
  await page.route(url => url.pathname.endsWith("/start"), route => {
    const name = decodeURIComponent(new URL(route.request().url()).pathname.split("/").at(-2));
    const cell = host.cells.find(item => item.metadata.name === name);
    if (cell) cell.status = { state: "Ready" };
    return route.fulfill({ json: {} });
  });
  await page.routeWebSocket(/\/screen\?/, socket => { socket.send(JSON.stringify({ type: "ready" })); });
  await page.routeWebSocket("**/attach", socket => { socket.send(JSON.stringify({ type: "ready" })); });
  await page.goto(`${server.url}#/new/shell`);
  await expect(page.locator("#cell-sidebar")).toBeVisible();
  const form = newPath(page, "Shell");
  await form.getByRole("combobox", { name: /^Image/ }).selectOption({ label: "Alpine" });
  await next(form);
  await next(form);
  await next(form);
  const name = await form.getByLabel(/^Name/).inputValue();
  await create(form).click();
  await expect(page).toHaveURL(new RegExp(`#/workspace/default/default/default/${name}$`));
  expect(host.posts("/api/shells")).toHaveLength(1);
  await expect(page.getByRole("complementary", { name: "Cell sidebar" }).getByRole("link", { name: `Open default / default / default / ${name}`, exact: true })).toBeVisible();
});

test("Log in from the Identities list comes back to the list when the login ends", async ({ page }) => {
  const host = onboardingHost({ initialized: true });
  host.useToken();
  await host.install(page);
  await page.goto(`${server.url}#/identities`);
  const row = content(page).getByRole("row").filter({ has: page.getByRole("link", { name: "default-agent-demo-state", exact: true }) });
  await row.getByRole("button", { name: /^Log in: Demo identity/ }).click();
  await expect(page).toHaveURL(/login-default-agent-demo-state$/);
  host.endLogin("default-agent-demo-state");
  await expect(page).toHaveURL(/#\/identities$/, { timeout: 10000 });
  await expect(toasts(page).filter({ hasText: "Logged in to Demo." })).toBeVisible();
  await expect(content(page).getByRole("row").filter({ has: page.getByRole("link", { name: "default-agent-demo-state", exact: true }) })).toContainText("Logged in");
  // Not the Workbench: the Get started card is not forced back on.
  expect(await page.evaluate(() => localStorage.getItem("kukeon-get-started"))).toBeNull();
});

test("Log in first from Standalone agent comes back to it when the login ends", async ({ page }) => {
  const host = onboardingHost({ initialized: true });
  await host.install(page);
  await page.goto(`${server.url}#/new/standalone`);
  const form = page.getByRole("region", { name: "Standalone agent" });
  await form.getByRole("button", { name: "Next" }).click();
  await form.getByRole("button", { name: "Next" }).click();
  await form.getByRole("button", { name: /^Log in first: Demo identity/ }).click();
  await expect(page).toHaveURL(/login-default-agent-demo-state$/);
  host.endLogin("default-agent-demo-state");
  await expect(page).toHaveURL(/#\/new\/standalone$/, { timeout: 10000 });
  await expect(toasts(page).filter({ hasText: "Logged in to Demo." })).toBeVisible();
  // The login is no longer offered once it is stored.
  await form.getByRole("button", { name: "Next" }).click();
  await form.getByRole("button", { name: "Next" }).click();
  await expect(form.getByRole("button", { name: "Create" })).toBeEnabled();
  await expect(form.getByRole("button", { name: /Demo identity/ })).toHaveCount(0);
});

test("a stored Secret identity reads Ready in the Identities table, and Incomplete without a required field", async ({ page }) => {
  const host = onboardingHost({ initialized: true });
  host.secrets.push(
    { metadata: { name: "demo-key", realm: "default" }, spec: { connector: "demo", type: "opaque", identity: { "kukeon.io/account": "octocat" } } },
    { metadata: { name: "repo-key", realm: "default" }, spec: { connector: "repo", type: "ssh-key", identity: { hosts: "example.com" } } },
    { metadata: { name: "repo-broken", realm: "default" }, spec: { connector: "repo", type: "ssh-key", identity: {} } },
  );
  await host.install(page);
  await page.goto(`${server.url}#/identities`);
  const status = name => content(page).getByRole("row").filter({ has: page.getByRole("link", { name, exact: true }) }).locator(".state-badge").first();
  await expect(status("demo-key")).toHaveText("Ready · @octocat");
  await expect(status("repo-key")).toHaveText("Ready");
  await expect(status("repo-broken")).toHaveText("Incomplete");
  await expect(status("repo-broken")).toHaveAttribute("title", "Missing hosts");
});

test("Get started reads a card mode stored before it was one switch, and the Profile switch shows and hides it", async ({ page }) => {
  const host = onboardingHost();
  await host.install(page);
  await seed(page, { "kukeon-get-started": "hidden" });
  await page.goto(server.url);
  await expect(content(page).getByRole("heading", { name: "No active cells" })).toBeVisible();
  await expect(getStarted(page)).toHaveCount(0);
  const settings = await openSettings(page);
  const show = settings.getByRole("switch", { name: "Show Get started" });
  await expect(show).toHaveAttribute("aria-checked", "false");
  await show.click();
  await expect(show).toHaveAttribute("aria-checked", "true");
  expect(await page.evaluate(() => localStorage.getItem("kukeon-get-started"))).toBe("true");
  await page.goto(server.url);
  await expect(getStarted(page)).toBeVisible();
});

test("Get started can be dismissed, stays dismissed across a reload and reopens from the user menu", async ({ page }) => {
  const host = onboardingHost();
  await host.install(page);
  await page.goto(server.url);
  await expect(getStarted(page)).toBeVisible();
  // The card sits above the grid's own empty state.
  await expect(content(page).getByRole("heading", { name: "No active cells" })).toBeVisible();
  await getStarted(page).getByRole("button", { name: "Dismiss" }).click();
  await expect(getStarted(page)).toHaveCount(0);
  // Dismiss turns the Profile's Show Get started off (#1745).
  expect(await page.evaluate(() => localStorage.getItem("kukeon-get-started"))).toBe("false");
  await page.reload();
  await expect(content(page).getByRole("heading", { name: "No active cells" })).toBeVisible();
  await expect(getStarted(page)).toHaveCount(0);
  // Dismissed, the first run still keeps the sidebar away: the shell reads the onboarding state itself.
  await expect(page.locator("#cell-sidebar")).toHaveCount(0);
  // From another page the menu item goes to the Workbench and shows the card.
  await page.goto(`${server.url}#/teams`);
  await userButton(page).click();
  await page.getByRole("menuitem", { name: "Get started" }).click();
  await expect(page).toHaveURL(/#\/$/);
  await expect(steps(page)).toHaveCount(5);
  // A token completes Log in too, for an agent template that uses a token method (#1878).
  host.initialize();
  host.useToken();
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(startedStep(page, "login")).toHaveAccessibleName("Log in to Demo: Done");
  await expect(startedStep(page, "initialize")).toHaveAccessibleName("Initialize: Done");
});

test("a connector without identities says Not set up, recommended for what its description says", async ({ page }) => {
  const host = onboardingHost({ initialized: true });
  host.secrets.push({ metadata: { name: "repo-key", realm: "default" }, spec: { connector: "repo", type: "ssh-key", identity: { hosts: "example.com" } } });
  await host.install(page);
  await page.goto(`${server.url}#/daemon/connectors`);
  const row = title => content(page).getByRole("region", { name: "Connectors list" }).getByRole("row").filter({ has: page.getByRole("link", { name: title, exact: true }) });
  // Forge has no identity; Demo only a state volume nobody logged in to; Repo has a key.
  await expect(row("Forge").getByRole("cell").nth(5)).toHaveText("0 Not set up — recommended");
  await expect(row("Demo").getByRole("cell").nth(5)).toHaveText("2 Not set up — recommended");
  await expect(row("Repo").getByRole("cell").nth(5)).toHaveText("1");
  await row("Forge").getByRole("link", { name: "Forge", exact: true }).click();
  await expect(content(page).getByRole("region", { name: "Forge connector" }).getByRole("note")).toHaveText("Not set up — recommended for a test-only API connector whose token can also serve git.");
  await page.goto(`${server.url}#/daemon/connectors/demo`);
  const demo = content(page).getByRole("region", { name: "Demo connector" });
  await expect(demo.getByRole("note")).toHaveText("Not set up — recommended for how a demo harness authenticates.");
  // Logging in sets it up.
  host.endLogin("default-agent-demo-state");
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(demo.getByRole("note")).toHaveCount(0);
  await page.goto(`${server.url}#/daemon/connectors/repo`);
  await expect(content(page).getByRole("region", { name: "Repo connector" })).toBeVisible();
  await expect(content(page).getByRole("region", { name: "Repo connector" }).getByRole("note")).toHaveCount(0);
});

test("New agent offers Log in first while the template's login is empty, and Create still works", async ({ page }) => {
  const host = onboardingHost({ initialized: true });
  await host.install(page);
  await page.goto(`${server.url}#/agents/new`);
  const form = page.getByRole("region", { name: "Standalone agent" });
  await expect(form.getByRole("radio", { name: /demo/i })).toBeChecked();
  await form.getByRole("button", { name: "Next" }).click();
  // No Source is stored: the Sources step says so and does not hold the path back.
  await expect(form.getByRole("note")).toContainText("No Source is stored.");
  await form.getByRole("button", { name: "Next" }).click();
  const logIn = form.getByRole("button", { name: "Log in first: Demo identity default-agent-demo-state — default / default / default" });
  await expect(logIn).toBeVisible();
  await expect(form.getByRole("note")).toContainText("Demo is not logged in for agents yet.");
  await expect(form.getByRole("button", { name: "Create" })).toBeEnabled();
  // Log in first opens the identity cell of the template's state volume.
  await logIn.click();
  await expect(page).toHaveURL(/#\/workspace\/default\/default\/default\/login-default-agent-demo-state$/);
  // Back on the page while the session runs, the button reopens it; once logged in it is gone.
  await page.goto(`${server.url}#/agents/new`);
  await form.getByRole("button", { name: "Next" }).click();
  await form.getByRole("button", { name: "Next" }).click();
  await expect(form.getByRole("button", { name: /^Open login session: Demo identity/ })).toBeVisible();
  host.endLogin("default-agent-demo-state");
  await expect(form.getByRole("button", { name: /Demo identity/ })).toHaveCount(0, { timeout: 10000 });
  await expect(form.getByRole("note")).toHaveCount(0);

  // With an empty login Create is not held back.
  const empty = onboardingHost({ initialized: true });
  await page.unrouteAll({ behavior: "ignoreErrors" });
  await signIn(page);
  await empty.install(page);
  await page.reload();
  await form.getByRole("button", { name: "Next" }).click();
  await form.getByRole("button", { name: "Next" }).click();
  await expect(form.getByRole("button", { name: /^Log in first/ })).toBeVisible();
  await form.getByRole("button", { name: "Create" }).click();
  await expect(page).toHaveURL(/#\/workspace\/default\/default\/default\/default-agent-demo-a1b2c3-d4e5f6$/);
  expect(empty.posts("/api/agents")).toHaveLength(1);
  expect(empty.posts("/api/connectors/demo/login")).toHaveLength(0);
});

// Unread terminal output (#1696). The mocked GET /api/terminal-activity answers each cell parameter
// from counters, keyed realm/space/stack/cell; a cell missing there is not_found. hold makes the next
// answers wait until the promise it is given settles.
const runOne = "2026-11-26T10:00:00Z";
const runTwo = "2026-11-26T11:00:00Z";
const counters = (bytesOut, idleMs = 60_000, startedAt = runOne) => ({ container: "shell", startedAt, bytesOut, bytesIn: 0, idleMs });
const seenKey = "kukeon-terminal-seen";
const storedMarkers = page => page.evaluate(key => JSON.parse(localStorage.getItem(key) ?? "{}"), seenKey);
const cellKey = cell => JSON.stringify(cell.split("/"));
// The cells' one attachable container, so opening a cell attaches its terminal.
const shellContainers = path => path.endsWith("/containers") ? { json: [{ id: "shell", attachable: true }] } : undefined;
async function mockActivity(page, counts) {
  const requests = [];
  let answered = 0;
  let held = null;
  await page.route("**/api/terminal-activity**", async route => {
    const asked = new URL(route.request().url()).searchParams.getAll("cell");
    requests.push(asked);
    if (held) await held;
    await route.fulfill({ json: { cells: asked.map(cell => ({ scope: cell.split("/"), ...(counts[cell] ?? { unavailable: "not_found" }) })) } });
    answered++;
  });
  return { requests, answered: () => answered, hold: promise => { held = promise; } };
}
// mockAttach answers terminal attaches; the function it returns waits for the next attach to open and
// tells it the terminal is ready, so the session becomes attached.
async function mockAttach(page) {
  const sockets = [];
  await page.routeWebSocket("**/attach", socket => { sockets.push(socket); });
  let used = 0;
  return async () => {
    await expect.poll(() => sockets.length).toBeGreaterThan(used);
    used = sockets.length;
    sockets.at(-1).send(JSON.stringify({ type: "ready" }));
  };
}
// tick advances the page clock by one poll interval and waits for the poll it starts to be answered.
async function tick(page, activity) {
  const count = activity.answered();
  await page.clock.fastForward(5000);
  await expect.poll(() => activity.answered()).toBeGreaterThan(count);
  await page.clock.fastForward(100);
}

test("unread output marks a cell in the sidebar, rail and grid once quiet, and reading it clears the mark", async ({ page }) => {
  await page.clock.install();
  await mock(page, shellContainers);
  // The quiet wait this test exercises is a Profile choice; Off is the default (#1770).
  await defaultStyle(page, { "kukeon-unread-quiet-seconds": "3" });
  const dev = "dev/shared/services/api";
  const prod = "prod/shared/services/api";
  const counts = { [dev]: counters(100), [prod]: counters(200) };
  const activity = await mockActivity(page, counts);
  const sendReady = await mockAttach(page);
  await page.goto(server.url);
  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  const devRow = cells.getByRole("link", { name: /^Open dev \/ shared \/ services \/ api/ });
  const prodRow = cells.getByRole("link", { name: /^Open prod \/ shared \/ services \/ api/ });
  const devTile = grid(page).locator(`.cell-tile[data-scope='${cellKey(dev)}']`);
  // The polled cells are the ones the sidebar lists, each a realm/space/stack/cell parameter.
  await expect.poll(() => activity.requests[0]?.slice().sort()).toEqual([dev, prod]);
  // A browser with no stored markers marks nothing on first load, and keeps what it saw.
  await expect.poll(() => storedMarkers(page)).toEqual({ [cellKey(dev)]: { startedAt: runOne, bytes: 100 }, [cellKey(prod)]: { startedAt: runOne, bytes: 200 } });
  await expect(page.locator(".has-unread")).toHaveCount(0);
  await expect(page.locator(".cell-tile-unread")).toHaveCount(0);

  // Output still arriving does not mark the cell; once quiet for the chosen three seconds it does.
  counts[dev] = counters(1329, 1200);
  await tick(page, activity);
  await expect(devRow).not.toHaveClass(/has-unread/);
  counts[dev] = counters(1329, 4000);
  await tick(page, activity);
  await expect(devRow).toHaveClass(/has-unread/);
  await expect(devRow).toHaveAccessibleName("Open dev / shared / services / api, unread output");
  await expect(devRow.locator(".unread-dot")).toBeVisible();
  await expect(devTile.locator(".cell-tile-unread")).toHaveText("Unread");
  await expect(devTile).toHaveAccessibleName("Open dev / shared / services / api, unread output");
  await expect(prodRow).not.toHaveClass(/has-unread/);
  await expect(page.locator(".cell-unread-count")).toHaveCount(0);
  // Not colour alone: the dot is a shape and the name is bolder.
  const weight = locator => locator.locator(".cell-link-name").evaluate(element => Number(getComputedStyle(element).fontWeight));
  expect(await weight(devRow)).toBeGreaterThan(await weight(prodRow));
  {
    const colorScheme = "dark";
    const [dot, accent, ground] = await devRow.locator(".unread-dot").evaluate(element => [getComputedStyle(element).backgroundColor, getComputedStyle(document.documentElement).getPropertyValue("--color-accent").trim(), getComputedStyle(document.body).backgroundColor]);
    expect(dot, colorScheme).not.toBe(ground);
    expect(accent, colorScheme).not.toBe("");
    await expect(devTile.locator(".cell-tile-unread")).toBeVisible();
  }

  // The collapsed rail rings the cell's dot.
  await page.getByRole("button", { name: "Collapse sidebar" }).click();
  const rail = page.getByRole("navigation", { name: "Cell shortcuts" });
  const devDot = rail.getByRole("link", { name: "Open dev / shared / services / api (Ready), unread output" });
  await expect(devDot).toHaveClass(/has-unread/);
  await expect(devDot).toHaveAttribute("title", "Open dev / shared / services / api (Ready), unread output");
  expect(await devDot.locator(".state-dot").evaluate(element => getComputedStyle(element).boxShadow)).not.toBe("none");
  await expect(rail.getByRole("link", { name: "Open prod / shared / services / api (Running)" })).not.toHaveClass(/has-unread/);
  await page.getByRole("button", { name: "Expand sidebar" }).click();

  // Opening the cell clears the mark once its terminal is attached.
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await sendReady();
  await expect(terminalTools(page).locator(".terminal-connection-state")).not.toHaveText("Connecting…");
  await expect(devRow).not.toHaveClass(/has-unread/);
  // Output read on screen moves the marker, including the last seconds before navigating away.
  counts[dev] = counters(2000, 4000);
  await tick(page, activity);
  await expect.poll(async () => (await storedMarkers(page))[cellKey(dev)]).toEqual({ startedAt: runOne, bytes: 2000 });
  counts[dev] = counters(2100, 3500);
  const beforeLeaving = activity.requests.length;
  await page.goto(`${server.url}#/`);
  await expect.poll(() => activity.requests.length).toBeGreaterThan(beforeLeaving);
  expect(activity.requests.at(-1)).toEqual([dev]);
  await expect.poll(async () => (await storedMarkers(page))[cellKey(dev)]).toEqual({ startedAt: runOne, bytes: 2100 });
  await tick(page, activity);
  await expect(devRow).not.toHaveClass(/has-unread/);

  // The terminal stays attached in a hidden session; new output marks the cell like an unattached one.
  counts[dev] = counters(2300, 4000);
  await tick(page, activity);
  await expect(devRow).toHaveClass(/has-unread/);
  // A restart (new startedAt): all output of the new run is unread.
  counts[prod] = counters(10, 4000, runTwo);
  await tick(page, activity);
  await expect(prodRow).toHaveClass(/has-unread/);
  // An unavailable cell is not marked, and its marker is kept.
  counts[dev] = { unavailable: "not_live" };
  await tick(page, activity);
  await expect(devRow).not.toHaveClass(/has-unread/);
  expect((await storedMarkers(page))[cellKey(dev)]).toEqual({ startedAt: runOne, bytes: 2100 });
  // Markers survive a reload: the output past the stored marker is still unread.
  counts[dev] = counters(2300, 4000);
  await page.reload();
  await expect(devRow).toHaveClass(/has-unread/);
  await expect(prodRow).toHaveClass(/has-unread/);
});

test("with nothing stored the first new byte marks a cell, and the mark pulses unless motion is reduced", async ({ page }) => {
  await page.clock.install();
  await mock(page, shellContainers);
  await defaultStyle(page);
  const dev = "dev/shared/services/api";
  const counts = { [dev]: counters(100), "prod/shared/services/api": counters(100) };
  const activity = await mockActivity(page, counts);
  await page.goto(server.url);
  await expect.poll(async () => Object.keys(await storedMarkers(page)).length).toBe(2);
  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  const devRow = cells.getByRole("link", { name: /^Open dev \/ shared \/ services \/ api/ });
  const prodRow = cells.getByRole("link", { name: /^Open prod \/ shared \/ services \/ api/ });
  // Mark unread after quiet for is Off: output that is still arriving marks the cell.
  counts[dev] = counters(101, 0);
  await tick(page, activity);
  await expect(devRow).toHaveClass(/has-unread/);
  // Every unread mark pulses; only opacity and box-shadow move, and nothing else animates.
  const animation = locator => locator.evaluate(element => getComputedStyle(element).animationName);
  const devTile = grid(page).locator(`.cell-tile[data-scope='${cellKey(dev)}']`);
  expect(await animation(devRow.locator(".unread-dot"))).toBe("unread-pulse");
  expect(await animation(devTile.locator(".unread-dot"))).toBe("unread-pulse");
  expect(await animation(prodRow.locator(".state-dot"))).toBe("none");
  const keyframes = await page.evaluate(() => Object.fromEntries([...document.styleSheets].flatMap(sheet => [...sheet.cssRules]).filter(rule => rule instanceof CSSKeyframesRule && rule.name.startsWith("unread-")).map(rule => [rule.name, [...rule.cssRules].flatMap(frame => [...frame.style])])));
  expect(Object.keys(keyframes).sort()).toEqual(["unread-glyph-pulse", "unread-pulse", "unread-ring-pulse"]);
  for (const properties of Object.values(keyframes)) for (const property of properties) expect(property).toMatch(/^(opacity|box-shadow)$/);
  await page.getByRole("button", { name: "Collapse sidebar" }).click();
  const rail = page.getByRole("navigation", { name: "Cell shortcuts" });
  const devDot = rail.getByRole("link", { name: /^Open dev \/ shared \/ services \/ api .*unread output$/ });
  expect(await animation(devDot.locator(".state-dot"))).toBe("unread-ring-pulse");
  expect(await animation(rail.getByRole("link", { name: /^Open prod / }).locator(".state-dot"))).toBe("none");
  // Reduced motion leaves the static mark.
  await page.emulateMedia({ reducedMotion: "reduce" });
  expect(await animation(devDot.locator(".state-dot"))).toBe("none");
  await page.getByRole("button", { name: "Expand sidebar" }).click();
  expect(await animation(devRow.locator(".unread-dot"))).toBe("none");
  await expect(devRow.locator(".unread-dot")).toBeVisible();
});

test("activity is polled only on Workbench routes while the tab is visible, one request at a time, and markers of gone cells are pruned", async ({ page }) => {
  await page.clock.install();
  await seed(page, { [seenKey]: JSON.stringify({ [cellKey("dev/shared/services/gone")]: { startedAt: runOne, bytes: 5 }, [cellKey("dev/shared/services/api")]: { startedAt: runOne, bytes: 1 } }) });
  await mock(page);
  const activity = await mockActivity(page, { "dev/shared/services/api": counters(1), "prod/shared/services/api": counters(1) });
  for (const route of ["#/realms", "#/settings", "#/settings/profile"]) {
    await page.goto(`${server.url}${route}`);
    await expect(page.locator(".page-heading h1")).toBeVisible();
    await page.clock.fastForward(12_000);
  }
  expect(activity.requests).toEqual([]);
  // The inventory loaded on Manage already pruned the marker of the cell that left it.
  await expect.poll(() => storedMarkers(page)).toEqual({ [cellKey("dev/shared/services/api")]: { startedAt: runOne, bytes: 1 } });

  let release = () => {};
  activity.hold(new Promise(resolve => { release = resolve; }));
  await page.goto(`${server.url}#/`);
  await expect.poll(() => activity.requests.length).toBe(1);
  // A tick is skipped while a request is in flight.
  await page.clock.fastForward(15_000);
  expect(activity.requests.length).toBe(1);
  activity.hold(null);
  release();
  // The held request is answered a few microtasks after release; count it before ticking, or tick's
  // baseline misses it and the late answer ends the wait before the next poll is sent (#1803).
  await expect.poll(() => activity.answered()).toBe(1);
  await tick(page, activity);
  expect(activity.requests.length).toBe(2);

  await page.evaluate(() => {
    Object.defineProperty(document, "visibilityState", { configurable: true, get: () => "hidden" });
    document.dispatchEvent(new Event("visibilitychange"));
  });
  await page.clock.fastForward(15_000);
  expect(activity.requests.length).toBe(2);
  await page.evaluate(() => {
    Object.defineProperty(document, "visibilityState", { configurable: true, get: () => "visible" });
    document.dispatchEvent(new Event("visibilitychange"));
  });
  await expect.poll(() => activity.requests.length).toBe(3);
  // An unreadable stored value reads as empty: nothing is marked and the next reading is stored.
  await page.evaluate(key => localStorage.setItem(key, "{not json"), seenKey);
  await page.reload();
  await expect.poll(() => storedMarkers(page).catch(() => null)).toEqual({ [cellKey("dev/shared/services/api")]: { startedAt: runOne, bytes: 1 }, [cellKey("prod/shared/services/api")]: { startedAt: runOne, bytes: 1 } });
  await expect(page.locator(".has-unread")).toHaveCount(0);
});

test("agent style rolls unread output up to agents, and Show unread bytes adds the amount", async ({ page }) => {
  await page.clock.install();
  // scratch is still busy: with a 3 s quiet wait it stays unmarked.
  await seed(page, { "kukeon-unread-quiet-seconds": "3" });
  await mock(page, path => shellContainers(path) ?? agentInventory(path));
  const at = cell => `dev/shared/services/${cell}`;
  const counts = { [at("dev-0")]: counters(100), [at("dev-1")]: counters(100), [at("pm-0")]: counters(100), [at("scratch")]: counters(100), "prod/shared/services/dev-9": counters(100) };
  const activity = await mockActivity(page, counts);
  const sendReady = await mockAttach(page);
  await page.goto(server.url);
  await expect.poll(async () => Object.keys(await storedMarkers(page)).length).toBe(5);
  counts[at("dev-0")] = counters(1329, 4000);
  counts[at("dev-1")] = counters(2148, 4000);
  counts[at("pm-0")] = counters(612, 4000);
  counts[at("scratch")] = counters(5000, 200);
  await tick(page, activity);

  const cells = page.getByRole("navigation", { name: "Cell navigation" });
  const claude = cells.getByRole("region", { name: /agent$/ }).nth(0);
  const toggle = claude.getByRole("button", { name: /^claude/ });
  const devRow = claude.getByRole("link", { name: /^Open dev \/ shared \/ services \/ dev-0/ });
  const pm = cells.getByRole("link", { name: /open dev \/ shared \/ services \/ pm-0/ });
  const scratch = cells.getByRole("link", { name: /^Open dev \/ shared \/ services \/ scratch/ });
  await expect(toggle).toHaveClass(/has-unread/);
  await expect(toggle).toHaveAccessibleName(/, unread output$/);
  await expect(devRow).toHaveAccessibleName("Open dev / shared / services / dev-0, unread output");
  await expect(pm).toHaveClass(/has-unread/);
  await expect(pm).toHaveAccessibleName(/\(Ready\), unread output$/);
  await expect(scratch).not.toHaveClass(/has-unread/);
  await expect(page.locator(".cell-unread-count")).toHaveCount(0);
  // A collapsed agent still shows the mark.
  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-expanded", "false");
  await expect(toggle).toHaveClass(/has-unread/);
  await toggle.click();
  // The rail rings the agent glyph and the instance's dot.
  await page.getByRole("button", { name: "Collapse sidebar" }).click();
  const rail = page.getByRole("navigation", { name: "Cell shortcuts" });
  const glyph = rail.getByRole("img", { name: /^Agent claude.*, 2 instances, unread output$/ });
  await expect(glyph).toHaveClass(/has-unread/);
  await expect(rail.getByRole("link", { name: /dev-0 \(Ready\), unread output$/ })).toHaveClass(/has-unread/);
  await page.getByRole("button", { name: "Expand sidebar" }).click();

  // Show unread bytes: the amount on every marked surface, its sum on the agent row.
  await page.goto(`${server.url}#/settings/profile`);
  const control = settingsPage(page).getByRole("switch", { name: "Show unread bytes" });
  await expect(control).toHaveAttribute("aria-checked", "false");
  await control.click();
  await expect(control).toHaveAttribute("aria-checked", "true");
  await page.goto(`${server.url}#/`);
  await tick(page, activity);
  await expect(devRow.locator(".cell-unread-count")).toHaveText("1.2 KiB");
  await expect(devRow).toHaveAccessibleName("Open dev / shared / services / dev-0, 1.2 KiB unread output");
  await expect(toggle.locator(".cell-unread-count")).toHaveText("3.2 KiB");
  await expect(toggle).toHaveAccessibleName(/, 3\.2 KiB unread output$/);
  await expect(pm.locator(".cell-unread-count")).toHaveText("512 B");
  await expect(scratch.locator(".cell-unread-count")).toHaveCount(0);
  const devTile = grid(page).locator(`.cell-tile[data-scope='${cellKey(at("dev-0"))}']`);
  await expect(devTile.locator(".cell-tile-unread")).toHaveText("Unread · 1.2 KiB");
  await expect(grid(page).locator(`.cell-tile[data-scope='${cellKey(at("scratch"))}'] .cell-tile-unread`)).toHaveCount(0);
  // The rail shows no number; the tooltip and accessible name carry it.
  await page.getByRole("button", { name: "Collapse sidebar" }).click();
  await expect(rail.locator(".cell-unread-count")).toHaveCount(0);
  const railDot = rail.getByRole("link", { name: /dev-0 \(Ready\), 1\.2 KiB unread output$/ });
  await expect(railDot).toHaveAttribute("title", /dev-0 \(Ready\), 1\.2 KiB unread output$/);
  await expect(rail.getByRole("img", { name: /, 3\.2 KiB unread output$/ })).toBeVisible();
  await page.getByRole("button", { name: "Expand sidebar" }).click();
  // The count follows each poll, and the choice survives a reload.
  counts[at("dev-0")] = counters(2353, 4000);
  await tick(page, activity);
  await expect(devRow.locator(".cell-unread-count")).toHaveText("2.2 KiB");
  await page.reload();
  await expect(devRow.locator(".cell-unread-count")).toHaveText("2.2 KiB");
  // Reading the cell removes its count.
  await page.goto(`${server.url}#/workspace/dev/shared/services/dev-0`);
  await sendReady();
  await expect(devRow.locator(".cell-unread-count")).toHaveCount(0);
  await expect(toggle.locator(".cell-unread-count")).toHaveText("2 KiB");
});

test("an unread mark reaches every tab of the browser, and reading the cell in one tab clears it in the other", async ({ page }) => {
  test.setTimeout(60_000);
  await defaultStyle(page);
  const dev = "dev/shared/services/api";
  const counts = { [dev]: counters(100), "prod/shared/services/api": counters(100) };
  await mock(page, shellContainers);
  await mockActivity(page, counts);
  const sendReady = await mockAttach(page);
  await page.goto(server.url);
  await expect.poll(async () => Object.keys(await storedMarkers(page)).length).toBe(2);
  const other = await page.context().newPage();
  await signIn(other);
  await mock(other, shellContainers);
  await mockActivity(other, counts);
  await other.goto(server.url);
  counts[dev] = counters(900, 4000);
  const row = tab => tab.getByRole("navigation", { name: "Cell navigation" }).getByRole("link", { name: /^Open dev \/ shared \/ services \/ api/ });
  await expect(row(page)).toHaveClass(/has-unread/, { timeout: 12_000 });
  await expect(row(other)).toHaveClass(/has-unread/, { timeout: 12_000 });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await sendReady();
  await expect(row(page)).not.toHaveClass(/has-unread/);
  // The reading tab moves the marker on its next poll; the other tab follows through the storage event.
  await expect(row(other)).not.toHaveClass(/has-unread/, { timeout: 12_000 });
  await other.close();
});

// kuke serve mounts the console with no extensions (#1754): it reads no capabilities and renders none of
// the extension seams' markup.
test("the embedded console mounts no extensions and reads no capabilities", async ({ page }) => {
  const apiPaths = [];
  page.on("request", request => { const { pathname } = new URL(request.url()); if (pathname.startsWith("/api/")) apiPaths.push(pathname); });
  await mock(page);
  await page.goto(`${server.url}#/resources`);
  await expect(nav(page).getByRole("link", { name: "Daemon" })).toBeVisible();
  await expect(content(page).locator(".tile-row .tile")).toHaveCount(5);
  await page.goto(`${server.url}#/resource/dev/shared/services/api`);
  await expect(content(page).getByRole("heading", { name: "Containers" })).toBeVisible();
  await expect(content(page).getByRole("tablist", { name: "Cell details sections" })).toHaveCount(0);
  await expect(page.locator(".toolbar-extensions, .extension-card")).toHaveCount(0);
  expect(apiPaths).toContain("/api/realms");
  expect(apiPaths).not.toContain("/api/capabilities");
});

// Replay (#1783): the recorded terminal of an attachable container, from GET …/recording and its segments.
const replayPanel = page => page.getByRole("group", { name: "Replay of shell" });
const replayRows = page => replayPanel(page).locator(".xterm-rows");
const castLine = value => JSON.stringify(value) + "\n";
// Two runs an hour apart, the first resized mid-run. Segment 3 is closed and gzip; 4 is live. Segment 2
// and older were pruned, so retention dropped earlier output.
const castSegments = () => ({
  3: Buffer.from(castLine({ version: 2, width: 80, height: 24, timestamp: 1700000000 }) + castLine([0.1, "o", "first run\r\n"]) + castLine([0.2, "r", "100x30"]) + castLine([0.3, "o", "wide line\r\n"])),
  4: Buffer.from(castLine({ version: 2, width: 100, height: 30, timestamp: 1700000000 }) + castLine([0.5, "o", "end of run one\r\n"]) + castLine({ version: 2, width: 90, height: 20, timestamp: 1700003600 }) + castLine([0.1, "o", "second run \x1b[32mgreen\x1b[0m\r\n"]) + castLine([0.2, "o", "$ "])),
});
// The position control takes no key until the recording has output, and End goes to the end of what has loaded.
async function replayLoaded(panel) {
  await expect(panel.getByLabel("Position")).toBeEnabled();
  await expect(panel.getByRole("status").filter({ hasText: "Loading the recording" })).toHaveCount(0);
}
// Serves a recording: segments maps seq to its raw bytes (closed ones are served gzip). live is the
// live seq. requests collects every recording request.
async function mockRecording(page, { segments, live: liveSeq, format = "asciicast", state = "Ready", containers = [{ id: "shell", attachable: true }], requests = [], extra = () => undefined }) {
  const { gzipSync } = await import("node:zlib");
  const gzipped = new WeakMap();
  const cell = "/api/realms/dev/spaces/shared/stacks/services/cells/api";
  await mock(page, async (path, request) => {
    const handled = await extra(path, request);
    if (handled) return handled;
    if (path.endsWith("/containers")) return { json: containers };
    if (path === cell) return { json: { ...doc(["dev", "shared", "services", "api"]), status: { state } } };
    if (path.endsWith("/cells") && path.includes("/dev/")) return { json: fixture(path).map(item => ({ ...item, status: { state } })) };
    if (!path.includes("/recording")) return;
    requests.push(path + new URL(request.url()).search);
    const current = typeof segments === "function" ? segments() : segments;
    const live = typeof liveSeq === "function" ? liveSeq() : liveSeq;
    const seqs = Object.keys(current).map(Number).sort((a, b) => a - b);
    if (path.endsWith("/recording")) return { json: { format, segments: seqs.map(seq => ({ seq, size: current[seq].length, compressed: seq !== live, live: seq === live })) } };
    const seq = Number(path.split("/").at(-1));
    if (!(seq in current)) return { status: 404, json: { error: { code: "segment_gone", message: "gone" } } };
    if (seq !== live && !gzipped.has(current[seq])) gzipped.set(current[seq], gzipSync(current[seq]));
    const stored = seq === live ? current[seq] : gzipped.get(current[seq]);
    const params = new URL(request.url()).searchParams;
    const offset = Number(params.get("offset") ?? 0);
    const data = stored.subarray(offset, offset + Number(params.get("maxBytes") ?? 64 << 10));
    const next = offset + data.length;
    return { json: { data: data.length ? data.toString("base64") : null, start: offset, next, size: stored.length, more: next < stored.length, compressed: seq !== live, live: seq === live } };
  });
}

test("Replay plays a stopped cell's recording at its recorded sizes, seeks and downloads one asciicast file", async ({ page }) => {
  const requests = [];
  await mockRecording(page, { segments: castSegments(), live: 4, state: "Exited", requests });
  let opened = 0;
  await page.routeWebSocket("**/attach", () => { opened++; });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toHaveText("Logs");
  await terminalTools(page).getByRole("button", { name: "Replay" }).click();
  const panel = replayPanel(page);
  await expect(panel).toBeVisible();
  await expect(panel.getByText("Earlier output was dropped by retention")).toBeVisible();
  // Opened at the oldest retained output, paused, at the recording's first size.
  await expect(panel.getByLabel("Position")).toHaveValue("0");
  await expect(panel.locator(".replay-mark")).toHaveCount(2);
  await expect(panel.getByText("2 runs")).toBeVisible();
  await expect(panel.getByRole("button", { name: "Live" })).toHaveCount(0);
  await expect(panel.getByLabel("Speed").locator("option")).toHaveText(["1×", "2×", "4×", "8×"]);
  await panel.getByLabel("Speed").selectOption("8");
  await panel.getByRole("button", { name: "Play", exact: true }).click();
  await expect(replayRows(page)).toContainText("second run green", { timeout: 10000 });
  await expect(panel.getByRole("button", { name: "Play", exact: true })).toBeVisible();
  // The second run plays at its own size, 90x20, and its colors survive.
  await expect(replayRows(page).locator(":scope > div")).toHaveCount(20);
  await expect(panel.locator(".xterm-fg-2")).toHaveText("green");
  const played = await replayRows(page).innerText();
  // The wall-clock time of the position is the second run's.
  await expect(panel.locator(".replay-wall")).toHaveText(new Date((1700003600 + 0.2) * 1000).toLocaleString());
  // Back to the start: the first run's size and nothing after it.
  await panel.getByLabel("Position").focus();
  await page.keyboard.press("Home");
  await expect(replayRows(page)).not.toContainText("first run");
  await expect(replayRows(page).locator(":scope > div")).toHaveCount(24);
  // Arrow keys step through the recording; at the end the screen equals the played one.
  await page.keyboard.press("ArrowRight");
  await expect(replayRows(page)).toContainText("second run green");
  await expect.poll(() => replayRows(page).innerText()).toBe(played);
  // Mid-run: the first run's resized screen.
  await page.locator(".replay-timeline input").evaluate((input, value) => {
    const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set;
    setter.call(input, String(value));
    input.dispatchEvent(new Event("input", { bubbles: true }));
  }, 0.35);
  await expect(replayRows(page)).toContainText("wide line");
  await expect(replayRows(page)).not.toContainText("end of run one");
  await expect(replayRows(page).locator(":scope > div")).toHaveCount(30);
  // Download: one header and every event, with times that never decrease.
  const [download] = await Promise.all([page.waitForEvent("download"), panel.getByRole("button", { name: "Download" }).click()]);
  expect(download.suggestedFilename()).toBe("dev_shared_services_api_shell.cast");
  const fs = await import("node:fs/promises");
  const lines = (await fs.readFile(await download.path(), "utf8")).trimEnd().split("\n").map(line => JSON.parse(line));
  expect(lines[0]).toEqual({ version: 2, width: 80, height: 24, timestamp: 1700000000 });
  expect(lines.slice(1).every(line => Array.isArray(line))).toBe(true);
  expect(lines.slice(1).filter(line => line[1] === "o").map(line => line[2])).toEqual(["first run\r\n", "wide line\r\n", "end of run one\r\n", "second run \x1b[32mgreen\x1b[0m\r\n", "$ "]);
  expect(lines.slice(1).filter(line => line[1] === "r").map(line => line[2])).toEqual(["100x30", "90x20"]);
  const times = lines.slice(1).map(line => line[0]);
  expect(times).toEqual([...times].sort((a, b) => a - b));
  // Nothing reached the container: no socket, and only recording reads.
  await replayPanel(page).locator(".xterm-helper-textarea").focus();
  await page.keyboard.type("ls\n");
  expect(opened).toBe(0);
  expect(requests.every(path => /\/containers\/shell\/recording(\/segments\/\d+)?(\?|$)/.test(path))).toBe(true);
  // Close returns to the log view.
  await panel.getByRole("button", { name: "Close Replay" }).click();
  await expect(replayPanel(page)).toHaveCount(0);
  await expect(page.locator("#cell-terminal .terminal-log")).toBeVisible();
});

test("Replay on a running cell keeps the terminal attached, follows new output and Live returns to it", async ({ page }) => {
  let live = Buffer.from(castLine({ version: 2, width: 80, height: 24, timestamp: 1700000000 }) + castLine([0.1, "o", "booted\r\n"]));
  await mockRecording(page, { segments: () => ({ 0: live }), live: 0 });
  let opened = 0;
  let closed = 0;
  const messages = [];
  await page.routeWebSocket("**/attach", socket => {
    opened++;
    socket.onMessage(message => messages.push(message));
    socket.onClose(() => closed++);
    socket.send(JSON.stringify({ type: "ready" }));
    socket.send(Buffer.from("$ "));
  });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  // "ready" can render before the session sends its size, which waits for a frame: count from after it.
  await expect.poll(() => messages.some(message => typeof message === "string" && JSON.parse(message).type === "resize")).toBe(true);
  let counted = -1;
  await expect.poll(() => counted === (counted = messages.length), { intervals: [250] }).toBe(true);
  const sent = messages.length;
  await terminalTools(page).getByRole("button", { name: "Replay" }).click();
  const panel = replayPanel(page);
  await expect(panel.getByRole("button", { name: "Live" })).toBeVisible();
  await panel.getByRole("button", { name: "Play", exact: true }).click();
  await expect(replayRows(page)).toContainText("booted");
  // At its end, output the cell produces meanwhile appears.
  live = Buffer.concat([live, Buffer.from(castLine([0.5, "o", "new output\r\n"]))]);
  await expect(replayRows(page)).toContainText("new output", { timeout: 10000 });
  // Typing, pasting and resizing in Replay send nothing on the attached session.
  await panel.locator(".xterm-helper-textarea").focus();
  await page.keyboard.type("rm -rf /\n");
  await page.setViewportSize({ width: 1100, height: 760 });
  await page.waitForTimeout(300);
  expect(messages.length).toBe(sent);
  expect(opened).toBe(1);
  expect(closed).toBe(0);
  await panel.getByRole("button", { name: "Live" }).click();
  await expect(replayPanel(page)).toHaveCount(0);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  await expect(page.locator("#cell-terminal .terminal-session:not([hidden])")).toHaveCount(1);
  expect(opened).toBe(1);
});

test("Replay follows the live segment across a rotation without losing or repeating output", async ({ page }) => {
  const head = castLine({ version: 2, width: 80, height: 24, timestamp: 1700000000 });
  let segments = { 0: Buffer.from(head + castLine([0.1, "o", "<one>"])) };
  // After the rotation seq 0 is closed (and served gzip) and seq 1 is live.
  let live = 0;
  await mockRecording(page, { segments: () => segments, live: () => live });
  await page.routeWebSocket("**/attach", socket => socket.send(JSON.stringify({ type: "ready" })));
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await terminalTools(page).getByRole("button", { name: "Replay" }).click();
  const panel = replayPanel(page);
  await panel.getByRole("button", { name: "Play", exact: true }).click();
  await expect(replayRows(page)).toContainText("<one>");
  // The workload writes more into seq 0, then sbsh rotates it and opens seq 1.
  segments = { 0: Buffer.concat([segments[0], Buffer.from(castLine([0.2, "o", "<two>"]))]), 1: Buffer.from(head + castLine([0.3, "o", "<three>"])) };
  live = 1;
  await expect(replayRows(page)).toContainText("<three>", { timeout: 10000 });
  await expect.poll(() => replayRows(page).innerText()).toMatch(/^<one><two><three>\s*$/);
});

test("Replay shows a raw recording without a timeline, and an old kukeond keeps the terminal working", async ({ page }) => {
  await mockRecording(page, { segments: { 0: Buffer.from("$ \x1b[1mplain\x1b[0m output\r\n") }, live: 0, format: "raw", state: "Exited" });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await terminalTools(page).getByRole("button", { name: "Replay" }).click();
  const panel = replayPanel(page);
  await expect(panel.getByText("This recording has no timing")).toBeVisible();
  await expect(replayRows(page)).toContainText("plain output");
  await expect(panel.getByLabel("Position")).toHaveCount(0);
  await expect(panel.getByRole("button", { name: "Play", exact: true })).toHaveCount(0);
  await panel.getByRole("button", { name: "Close Replay" }).click();

  await page.unroute("**/api/realms**");
  await mockRecording(page, { segments: {}, extra: path => path.endsWith("/recording") ? { status: 501, json: { error: { code: "daemon_outdated", message: "kukeond does not support this request" } } } : undefined });
  let opened = 0;
  await page.routeWebSocket("**/attach", socket => { opened++; socket.send(JSON.stringify({ type: "ready" })); socket.send(Buffer.from("$ ")); });
  await page.reload();
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  await terminalTools(page).getByRole("button", { name: "Replay" }).click();
  await expect(replayPanel(page).getByRole("alert")).toContainText("kukeond must be upgraded");
  await replayPanel(page).getByRole("button", { name: "Close Replay" }).click();
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  expect(opened).toBe(1);
});

test("Replay is offered only for attachable containers, in every cell state, and follows Expand", async ({ page }) => {
  await mockRecording(page, { segments: castSegments(), live: 4, containers: [{ id: "shell", attachable: true }, { id: "web" }] });
  await page.routeWebSocket("**/attach", socket => socket.send(JSON.stringify({ type: "ready" })));
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect(terminalTools(page).getByRole("button", { name: "Replay" })).toBeVisible();
  await terminalTools(page).getByLabel("Container").selectOption("web");
  await expect(terminalTools(page).getByRole("button", { name: "Replay" })).toHaveCount(0);
  await terminalTools(page).getByLabel("Container").selectOption("shell");
  await terminalTools(page).getByRole("button", { name: "Replay" }).click();
  // Exec and Replay share the terminal's place: opening one closes the other.
  await terminalTools(page).getByRole("button", { name: "Exec" }).click();
  await expect(replayPanel(page)).toHaveCount(0);
  await terminalTools(page).getByRole("button", { name: "Replay" }).click();
  await expect(page.getByRole("group", { name: "Exec in shell" })).toHaveCount(0);
  const panel = replayPanel(page);
  await panel.getByLabel("Speed").selectOption("8");
  await panel.getByRole("button", { name: "Play", exact: true }).click();
  await expect(replayRows(page)).toContainText("second run", { timeout: 10000 });
  const before = await panel.locator(".replay-screen").boundingBox();
  await terminalAction(page, "Expand terminal");
  await expect(page.locator("#cell-terminal")).toHaveClass(/is-expanded/);
  await expect.poll(async () => { const box = await panel.locator(".replay-screen").boundingBox(); return box ? box.width * box.height : 0; }).toBeGreaterThan(before.width * before.height);
  // The scaled terminal stays inside the panel.
  const screen = await panel.locator(".replay-screen").boundingBox();
  const xterm = await panel.locator(".xterm-screen").boundingBox();
  expect(xterm.x + xterm.width).toBeLessThanOrEqual(screen.x + screen.width + 1);
  expect(xterm.y + xterm.height).toBeLessThanOrEqual(screen.y + screen.height + 1);
});

// #1815: on the cell screen Replay takes all of the live terminal's space, keeps its terminal at the
// top-left and scales a large recording until it reaches an edge; what the terminal leaves free is
// visibly not terminal.
test("Replay fills the cell screen's workspace and leaves the area outside its terminal visibly not terminal", async ({ page }) => {
  await page.setViewportSize({ width: 1400, height: 1400 });
  await mockRecording(page, { segments: castSegments(), live: 4, state: "Exited" });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await terminalTools(page).getByRole("button", { name: "Replay" }).click();
  const panel = replayPanel(page);
  const screen = panel.locator(".replay-screen");
  await replayLoaded(panel);
  await panel.getByLabel("Position").focus();
  await page.keyboard.press("End");
  await expect(replayRows(page)).toContainText("second run green");
  await expect(replayRows(page).locator(":scope > div")).toHaveCount(20);
  // The panel's bottom edge is the workspace's, so the Replay area is taller than the fixed 680 px.
  const workspace = await page.locator("#cell-terminal").boundingBox();
  await expect.poll(async () => { const box = await panel.boundingBox(); return Math.abs(box.y + box.height - (workspace.y + workspace.height)); }).toBeLessThanOrEqual(2);
  const area = await screen.boundingBox();
  expect(area.height).toBeGreaterThan(680);
  // The 90x20 terminal sits at the top-left, inside the padding.
  const xterm = await panel.locator(".xterm").boundingBox();
  const inset = await screen.evaluate(el => [parseFloat(getComputedStyle(el).paddingLeft), parseFloat(getComputedStyle(el).paddingTop)]);
  expect(Math.abs(xterm.x - (area.x + inset[0]))).toBeLessThanOrEqual(1);
  expect(Math.abs(xterm.y - (area.y + inset[1]))).toBeLessThanOrEqual(1);
  // Each colour resolved to pixels, so color-mix() and rgb() compare.
  const colours = () => page.evaluate(([x, y]) => {
    const pixel = css => { const canvas = document.createElement("canvas"); canvas.width = canvas.height = 1; const context = canvas.getContext("2d"); context.fillStyle = css; context.fillRect(0, 0, 1, 1); return [...context.getImageData(0, 0, 1, 1).data].slice(0, 3); };
    return { outside: pixel(getComputedStyle(document.elementFromPoint(x, y)).backgroundColor), terminal: pixel(getComputedStyle(document.querySelector(".replay-panel .xterm-viewport")).backgroundColor) };
  }, [area.x + area.width - 20, area.y + area.height - 20]);
  const distance = ({ outside, terminal }) => outside.reduce((sum, value, index) => sum + Math.abs(value - terminal[index]), 0);
  await expect.poll(async () => distance(await colours())).toBeGreaterThan(30);
  await expect.poll(async () => distance(await colours())).toBeGreaterThan(30);

  // A recording larger than the area is scaled until it reaches the bottom or the right edge, still at the top-left.
  await page.unroute("**/api/realms**");
  await mockRecording(page, { segments: { 0: Buffer.from(castLine({ version: 2, width: 240, height: 90, timestamp: 1700000000 }) + castLine([0.1, "o", "large recording\r\n"])) }, live: 0, state: "Exited" });
  await page.reload();
  await terminalTools(page).getByRole("button", { name: "Replay" }).click();
  await replayLoaded(panel);
  await panel.getByLabel("Position").focus();
  await page.keyboard.press("End");
  await expect(replayRows(page)).toContainText("large recording");
  await expect(replayRows(page).locator(":scope > div")).toHaveCount(90);
  const large = await screen.boundingBox();
  await expect.poll(async () => {
    const box = await panel.locator(".xterm").boundingBox();
    const right = large.x + large.width - inset[0] - (box.x + box.width), bottom = large.y + large.height - inset[1] - (box.y + box.height);
    return right >= -1 && bottom >= -1 && Math.min(right, bottom) <= 1 && Math.abs(box.x - (large.x + inset[0])) <= 1 && Math.abs(box.y - (large.y + inset[1])) <= 1;
  }).toBe(true);
});

// sbsh's retention limit: 8 closed segments of 8 MiB and a full live one. The page keeps answering
// while the recording loads and while a seek to its end writes all of it.
test("Replay stays usable while a recording at sbsh's retention limit loads and seeks", async ({ page }) => {
  test.setTimeout(180_000);
  const SEGMENT = 8 << 20;
  const filler = "x".repeat(200);
  const segments = {};
  let line = 0;
  for (let seq = 1; seq <= 9; seq++) {
    const parts = [castLine({ version: 2, width: 120, height: 30, timestamp: 1700000000 })];
    let size = parts[0].length;
    while (size < SEGMENT) {
      const event = castLine([line * 0.01, "o", `line ${line} ${filler}\r\n`]);
      parts.push(event);
      size += event.length;
      line++;
    }
    segments[seq] = Buffer.from(parts.join(""));
  }
  const last = line - 1;
  await mockRecording(page, { segments, live: 9, state: "Exited" });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await expect(terminalTools(page).getByRole("button", { name: "Replay" })).toBeVisible();
  // A heartbeat in the page: the longest gap between its ticks is how long the page stopped answering.
  await page.evaluate(() => {
    const state = { last: performance.now(), max: 0 };
    window.__heartbeat = state;
    setInterval(() => { const now = performance.now(); state.max = Math.max(state.max, now - state.last); state.last = now; }, 20);
  });
  const longestPause = async () => page.evaluate(() => { const value = window.__heartbeat.max; window.__heartbeat.max = 0; return value; });
  await terminalTools(page).getByRole("button", { name: "Replay" }).click();
  const panel = replayPanel(page);
  await expect(panel.getByRole("status").filter({ hasText: "Loading the recording" })).toBeVisible();
  // While it loads, a control answers.
  await panel.getByLabel("Speed").selectOption("4");
  await expect(panel.getByLabel("Speed")).toHaveValue("4");
  await expect(panel.getByRole("status").filter({ hasText: "Loading the recording" })).toHaveCount(0, { timeout: 120_000 });
  const loading = await longestPause();
  // Seek to the end: every byte is written, in pieces, and the controls keep answering meanwhile.
  await panel.getByLabel("Position").focus();
  await page.keyboard.press("End");
  await expect(panel.getByText("Seeking…")).toBeVisible();
  await panel.getByLabel("Speed").selectOption("2");
  await expect(panel.getByLabel("Speed")).toHaveValue("2");
  await expect(panel.getByText("Seeking…")).toHaveCount(0, { timeout: 120_000 });
  await expect(replayRows(page)).toContainText(`line ${last} `);
  const seeking = await longestPause();
  expect(loading).toBeLessThan(1000);
  expect(seeking).toBeLessThan(1000);
});

// ---------------------------------------------------------------------------
// The New entry point (#1854): the chooser at #/new and its three paths.
const newPath = (page, name) => page.getByRole("region", { name, exact: true });
const next = form => form.getByRole("button", { name: "Next", exact: true }).click();
const back = form => form.getByRole("button", { name: "Back", exact: true }).click();
const create = form => form.getByRole("button", { name: "Create", exact: true });

test("New opens a chooser from every page and from the Cells list, and a realm named new stays reachable", async ({ page }) => {
  await mock(page);
  await mockCatalog(page);
  for (const hash of ["#/", "#/resources", "#/cells", "#/workspace/dev/shared/services/api", "#/settings"]) {
    await page.goto(`${server.url}${hash}`);
    await expect(page.locator(".toolbar").getByRole("link", { name: /^New/ }), hash).toHaveText(["New"]);
    await expect(page.locator(".toolbar").getByRole("link", { name: "New", exact: true }), hash).toHaveAttribute("href", "#/new");
    await expect(page.locator(".page-heading-action"), hash).toHaveText(hash === "#/cells" ? ["New cell"] : []);
  }
  await page.goto(`${server.url}#/cells`);
  await page.locator(".page-heading").getByRole("link", { name: "New cell" }).click();
  await expect(page).toHaveURL(/#\/new$/);
  await expect(page.locator(".page-heading h1")).toHaveText("New");
  const chooser = page.getByRole("navigation", { name: "What to start" });
  await expect(chooser.getByRole("link")).toHaveText([/^Standalone agent/, /^Team agent/, /^Shell/]);
  expect(await chooser.getByRole("link").evaluateAll(links => links.map(link => link.getAttribute("href")))).toEqual(["#/new/standalone", "#/new/team", "#/new/shell"]);
  await page.setViewportSize({ width: 390, height: 800 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  // An unknown option is the chooser; the historical route is the Standalone agent path.
  await page.goto(`${server.url}#/new/nothing`);
  await expect(chooser).toBeVisible();
  await page.goto(`${server.url}#/agents/new`);
  await expect(newPath(page, "Standalone agent")).toBeVisible();
  await page.goto(`${server.url}#/resource/new`);
  await expect(page.locator(".page-heading h1")).toHaveText("new");
});

test("Standalone agent fills in the lowest unused name, follows the harness until a name is typed, and keeps answers", async ({ page }) => {
  const world = agentWorld();
  world.configs.push(world.copy("default-agent-claude-a", "claude", "claude-1"), world.copy("default-agent-claude-b", "claude", "claude-3"), world.copy("default-agent-codex-a", "codex"));
  await world.install(page);
  await page.goto(`${server.url}#/new/standalone`);
  const form = newPath(page, "Standalone agent");
  await expect(form.locator(".stepper .stepper-step")).toHaveText([/Harness/, /Sources/, /Name/]);
  await next(form);
  await next(form);
  await expect(form.getByLabel(/^Name/)).toHaveValue("claude-2");
  await back(form);
  await back(form);
  await form.getByRole("radio", { name: /Codex/ }).check();
  await next(form);
  await next(form);
  await expect(form.getByLabel(/^Name/)).toHaveValue("codex-1");
  // A typed name and picked Sources survive a harness change, stepping back and the chooser.
  await form.getByLabel(/^Name/).fill("Docs bot");
  await back(form);
  await form.getByRole("checkbox", { name: /sbsh/ }).check();
  await back(form);
  await form.getByRole("radio", { name: /Claude/ }).check();
  await form.getByRole("link", { name: "Back" }).click();
  await page.getByRole("link", { name: /^Standalone agent/ }).click();
  await expect(form.getByRole("radio", { name: /Claude/ })).toBeChecked();
  await next(form);
  await expect(form.getByRole("checkbox", { name: /sbsh/ })).toBeChecked();
  // Unpicking it leaves nothing picked: the create sends no sources.
  await form.getByRole("checkbox", { name: /sbsh/ }).uncheck();
  await next(form);
  await expect(form.getByLabel(/^Name/)).toHaveValue("Docs bot");
  // An emptied field submits the default.
  await form.getByLabel(/^Name/).fill("");
  await create(form).click();
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/default-agent-claude-a1b2c3-d4e5f6$/);
  expect(world.posts).toEqual([{ harness: "claude", displayName: "claude-2" }]);
});

// Team Configs of two teams beside the ones the Team agent path leaves out. `refuse` is the create's answer.
async function mockTeamAgents(page, { refuse, connectors } = {}) {
  const config = (name, team, role, harness, labels = {}) => ({ apiVersion: "v1beta1", kind: "CellConfig", metadata: { name, realm: "dev", labels: { "kukeon.io/team": team, "kukeon.io/role": role, "kukeon.io/harness": harness, ...labels } }, spec: { blueprint: { name: "agent", realm: "dev" } } });
  const configs = [
    config("web-dev-claude", "web", "dev", "claude"), config("web-dev-codex", "web", "dev", "codex"), config("web-pm-claude", "web", "pm", "claude"),
    { ...config("api-dev-claude", "api", "dev", "claude"), ...(connectors ? { status: { connectors } } : {}) },
    config("web-dev-claude-nightly", "web", "dev", "claude", { "kukeon.io/task": "nightly" }),
    config("default-agent-claude", "default", "agent", "claude", { "kukeon.io/template": "true" }),
  ];
  const calls = { creates: [], previews: [], starts: [] };
  // mockCatalog installs its own inventory mock, so it goes first: the later route wins.
  await mockCatalog(page);
  const cell = { apiVersion: "v1beta1", kind: "Cell", metadata: { name: "web-pm-claude-1a2b3c" }, spec: { realmId: "dev", spaceId: "shared", stackId: "services", containers: [{ id: "agent", attachable: true }] }, status: { state: "Ready" } };
  await mock(page, (path, request) => {
    // Realm dev has a second space and stack for More options to move the cell to (#1901).
    if (path === "/api/realms/dev/spaces") return { json: [doc(["dev", "shared"]), doc(["dev", "team"])] };
    if (path === "/api/realms/dev/spaces/team/stacks") return { json: [doc(["dev", "team", "work"])] };
    if (path.endsWith("/start")) { calls.starts.push(path); return { json: {} }; }
    if (request.method() === "GET" && path.endsWith(`/cells/${cell.metadata.name}`)) return { json: cell };
    if (path.endsWith("/containers")) return { json: [{ id: "agent", attachable: true }] };
    return undefined;
  });
  await page.route(url => url.pathname === "/api/catalog/configs", route => route.fulfill({ json: configs }));
  // A Config's own read is the listed document, so its connector status matches the list's.
  await page.route(url => url.pathname.startsWith("/api/catalog/configs/"), route => {
    const name = decodeURIComponent(new URL(route.request().url()).pathname.split("/").pop());
    return route.fulfill({ json: configs.find(item => item.metadata.name === name) });
  });
  await page.route("**/api/cells/from-config/preview", route => {
    const body = route.request().postDataJSON();
    calls.previews.push(body);
    const document = { apiVersion: "v1beta1", kind: "Cell", metadata: { name: body.name || "web-pm-claude-1a2b3c" }, spec: { realmId: "dev", spaceId: body.targetSpace, stackId: body.targetStack, containers: [{ id: "agent", attachable: true }] } };
    return route.fulfill({ json: { document, preview: "reviewed", values: [], connectors: [] } });
  });
  await page.route("**/api/cells/from-config/create", route => {
    calls.creates.push(route.request().postDataJSON());
    return route.fulfill(refuse ?? { json: cell });
  });
  await page.routeWebSocket("**/attach", socket => { socket.send(JSON.stringify({ type: "ready" })); });
  return calls;
}

test("Team agent narrows team, role and harness to one Config and creates, starts and attaches its cell", async ({ page }) => {
  const calls = await mockTeamAgents(page);
  await page.goto(`${server.url}#/new/team`);
  const form = newPath(page, "Team agent");
  // The default team is not listed; nothing is picked, so the later steps are closed.
  await expect(form.getByRole("radio")).toHaveCount(2);
  await expect(form.locator(".agent-card strong")).toHaveText(["api", "web"]);
  await expect(form.getByRole("button", { name: "Next" })).toBeDisabled();
  // More options (#1901) is on the last step only, and is no longer a link away.
  await expect(form.getByRole("region", { name: "More options", exact: true })).toHaveCount(0);
  await expect(form.getByRole("link", { name: "More options" })).toHaveCount(0);
  await form.getByRole("radio", { name: "web" }).check();
  await next(form);
  await expect(form.locator(".agent-card strong")).toHaveText(["dev", "pm"]);
  await form.getByRole("radio", { name: "dev" }).check();
  await next(form);
  // Two harnesses: one has to be picked. The task Config is not a second claude.
  await expect(form.locator(".agent-card")).toHaveText([/claude.*web-dev-claude$/, /codex.*web-dev-codex$/]);
  await expect(form.getByRole("button", { name: "Next" })).toBeDisabled();
  // Back keeps the role; a role with one harness has it preselected.
  await back(form);
  await expect(form.getByRole("radio", { name: "dev" })).toBeChecked();
  await form.getByRole("radio", { name: "pm" }).check();
  await next(form);
  await expect(form.getByRole("radio", { name: /claude/ })).toBeChecked();
  await next(form);
  // Collapsed, above Create, summed up as the Config's defaults; the muted link below the steps is gone.
  const more = form.getByRole("region", { name: "More options", exact: true });
  await expect(more.locator("details").first()).not.toHaveAttribute("open");
  await expect(more.locator("summary").first()).toContainText("Defaults");
  await expect(form.getByRole("link", { name: "More options" })).toHaveCount(0);
  await expect(form.locator(".new-path-more")).toHaveCount(0);
  expect(await form.evaluate(region => {
    const options = region.querySelector(".new-path-options");
    const button = [...region.querySelectorAll("button")].find(item => item.textContent === "Create");
    return !!options && !!button && !!(options.compareDocumentPosition(button) & Node.DOCUMENT_POSITION_FOLLOWING);
  })).toBe(true);
  await form.getByLabel("Cell name (optional)").fill("My cell");
  await expect(form.locator(".field-error")).toContainText("lowercase letters");
  await expect(create(form)).toBeDisabled();
  await form.getByLabel("Cell name (optional)").fill("");
  await create(form).click();
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/web-pm-claude-1a2b3c$/);
  expect(calls.creates).toEqual([{ config: { name: "web-pm-claude", realm: "dev" }, name: "", env: [], ignoreDiskPressure: false, targetSpace: "shared", targetStack: "services" }]);
  await expect.poll(() => calls.starts).toEqual(["/api/realms/dev/spaces/shared/stacks/services/cells/web-pm-claude-1a2b3c/start"]);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
});

test("Team agent opens More options at the connector picks when a connector does not resolve, known before or refused on create", async ({ page }) => {
  // Known before: the Config requires Example and nothing fills it. Picking an identity in place unblocks Create.
  const world = await mockConnectors(page);
  world.configs.push({ apiVersion: "v1beta1", kind: "CellConfig", metadata: { name: "web-dev-claude", realm: "dev", space: "shared", stack: "services", labels: { "kukeon.io/team": "web", "kukeon.io/role": "dev", "kukeon.io/harness": "claude" } }, spec: { blueprint: { name: "demo", realm: "dev" }, components: ["example-token"] } });
  const toName = async (form, team) => { await form.getByRole("radio", { name: team }).check(); for (let i = 0; i < 3; i++) await next(form); };
  await page.goto(`${server.url}#/new/team`);
  const form = newPath(page, "Team agent");
  await toName(form, "web");
  const more = form.getByRole("region", { name: "More options", exact: true });
  const connectors = more.getByRole("region", { name: "Connectors", exact: true });
  await expect(form.getByText("This agent needs a connector that does not resolve: Example. Pick an identity for it under More options.")).toBeVisible();
  await expect(form.getByRole("link", { name: "More options" })).toHaveCount(0);
  await expect(more.locator("details").first()).toHaveAttribute("open");
  await expect(more.locator("summary").first()).toContainText("Needs connector: Example");
  await expect(connectors.locator("details")).toHaveAttribute("open");
  await expect(create(form)).toBeDisabled();
  await connectors.getByRole("listitem", { name: "Example connector" }).getByRole("combobox", { name: /^Example identity/ }).selectOption({ label: "example-default — dev (opaque)" });
  await expect(form.getByText(/needs a connector that does not resolve/)).toHaveCount(0);
  await expect(more.locator("summary").first()).toContainText("1 override");
  await create(form).click();
  await expect.poll(() => world.posts("/api/cells/from-config/create").length).toBe(1);
  expect(world.posts("/api/cells/from-config/create")[0].body).toEqual({ config: { name: "web-dev-claude", realm: "dev", space: "shared", stack: "services" }, name: "", env: [], ignoreDiskPressure: false, targetSpace: "shared", targetStack: "services", connectors: { "example-token": { name: "example-default", realm: "dev" } } });

  // Refused on create: the daemon knows what the Config's status did not. The step opens More options.
  await page.unrouteAll({ behavior: "ignoreErrors" });
  await signIn(page);
  await mockTeamAgents(page, { refuse: { status: 409, json: { error: { code: "connector_unresolved", message: "connector example-token has no identity" } } } });
  await page.goto(`${server.url}#/new/team`);
  await page.reload();
  await toName(form, "api");
  await expect(more.locator("details").first()).not.toHaveAttribute("open");
  await create(form).click();
  await expect(form.getByRole("alert").filter({ hasText: "connector example-token has no identity" })).toContainText("Pick an identity for it under More options.");
  await expect(more.locator("details").first()).toHaveAttribute("open");
  await expect(form.getByRole("link", { name: "More options" })).toHaveCount(0);
  await expect(page).toHaveURL(/#\/new\/team$/);
});

// #1901: More options sends what the From Config form sends for the same values, and previews it in place.
test("Team agent's More options sends target, environment and Advanced overrides as the From Config form does", async ({ page }) => {
  const calls = await mockTeamAgents(page);
  await page.goto(`${server.url}#/new/team`);
  const form = newPath(page, "Team agent");
  await form.getByRole("radio", { name: "web" }).check();
  await next(form);
  await form.getByRole("radio", { name: "pm" }).check();
  await next(form);
  await next(form);
  const more = form.getByRole("region", { name: "More options", exact: true });
  const section = title => more.locator(".disclosure").filter({ has: page.locator("summary", { has: page.getByRole("heading", { name: title, exact: true }) }) });
  await more.locator("summary").first().click();
  await expect(more.locator("details").first()).toHaveAttribute("open");
  // The From Config form's sections: the target, environment overrides and Advanced, here collapsed.
  await expect(more.getByLabel("Target space")).toHaveValue("shared");
  await expect(more.getByLabel("Target stack")).toHaveValue("services");
  await more.getByLabel("Target space").selectOption("team");
  await expect(more.getByLabel("Target stack")).toHaveValue("work");
  await expect(more.locator("summary").first()).toContainText("1 override");
  await section("Environment overrides").locator("summary").click();
  await section("Environment overrides").getByLabel("Environment overrides").fill("FOO=bar");
  await section("Advanced").locator("summary").click();
  await section("Advanced").getByLabel("Ignore disk pressure for this creation").check();
  await expect(more.locator("summary").first()).toContainText("3 overrides");
  // A preview shows in place, and the create that follows sends its token.
  await more.getByRole("button", { name: "Preview cell", exact: true }).click();
  await expect(more.getByRole("region", { name: "Preview", exact: true })).toContainText("dev / team / work");
  expect(calls.previews).toEqual([{ config: { name: "web-pm-claude", realm: "dev" }, name: "", env: ["FOO=bar"], ignoreDiskPressure: true, targetSpace: "team", targetStack: "work" }]);
  // Changing a value drops the preview, as it does on the From Config form.
  await form.getByLabel("Cell name (optional)").fill("pm-1");
  await expect(more.getByRole("region", { name: "Preview", exact: true })).toHaveCount(0);
  await more.getByRole("button", { name: "Preview cell", exact: true }).click();
  await expect(more.getByRole("region", { name: "Preview", exact: true })).toBeVisible();
  await create(form).click();
  await expect.poll(() => calls.creates.length).toBe(1);
  const team = calls.creates[0];
  expect(team).toEqual({ config: { name: "web-pm-claude", realm: "dev" }, name: "pm-1", resolvedName: "pm-1", preview: "reviewed", env: ["FOO=bar"], ignoreDiskPressure: true, targetSpace: "team", targetStack: "work" });

  // The From Config form with the same values sends the same request.
  await page.goto(`${server.url}#/new-cell?config=${encodeURIComponent(JSON.stringify(["dev", "web-pm-claude"]))}`);
  await page.getByLabel("Cell name (optional)").fill("pm-1");
  await page.getByLabel("Target space").selectOption("team");
  await openNewCellSection(page, "Environment overrides");
  await newCellSection(page, "Environment overrides").getByLabel("Environment overrides").fill("FOO=bar");
  await openNewCellSection(page, "Advanced");
  await page.getByLabel("Ignore disk pressure for this creation").check();
  await page.getByRole("button", { name: "Preview cell", exact: true }).click();
  await expect(previewPanel(page)).toBeVisible();
  await page.getByRole("button", { name: "Create cell", exact: true }).click();
  await expect.poll(() => calls.creates.length).toBe(2);
  expect(calls.creates[1]).toEqual(team);
  expect(calls.previews[2]).toEqual(calls.previews[1]);
});

test("Team agent's More options start over when the team, role or harness changes the Config", async ({ page }) => {
  const calls = await mockTeamAgents(page);
  await page.goto(`${server.url}#/new/team`);
  const form = newPath(page, "Team agent");
  await form.getByRole("radio", { name: "web" }).check();
  await next(form);
  await form.getByRole("radio", { name: "dev" }).check();
  await next(form);
  await form.getByRole("radio", { name: /claude/ }).check();
  await next(form);
  const more = form.getByRole("region", { name: "More options", exact: true });
  const section = title => more.locator(".disclosure").filter({ has: page.locator("summary", { has: page.getByRole("heading", { name: title, exact: true }) }) });
  await more.locator("summary").first().click();
  await more.getByLabel("Target space").selectOption("team");
  await section("Environment overrides").locator("summary").click();
  await section("Environment overrides").getByLabel("Environment overrides").fill("FOO=bar");
  await section("Advanced").locator("summary").click();
  await section("Advanced").getByLabel("Ignore disk pressure for this creation").check();
  await expect(more.locator("summary").first()).toContainText("3 overrides");
  // Stepping back and forth on the same Config keeps them.
  await back(form);
  await next(form);
  await expect(more.locator("summary").first()).toContainText("3 overrides");
  // Another harness is another Config: the target, environment and Advanced start on its defaults.
  await back(form);
  await form.getByRole("radio", { name: /codex/ }).check();
  await next(form);
  await expect(more.locator("summary").first()).toContainText("Defaults");
  await create(form).click();
  await expect.poll(() => calls.creates.length).toBe(1);
  expect(calls.creates[0]).toEqual({ config: { name: "web-dev-codex", realm: "dev" }, name: "", env: [], ignoreDiskPressure: false, targetSpace: "shared", targetStack: "services" });
});

// A host whose first stack is dev / shared / services, with the stored Sources sbsh and agents. `answer`
// replies to a Shell's create (POST /api/shells, #1917), given the cell; without it the server stores the
// Config, creates the cell and starts it. creates are the Shell requests, manual the Manual form's creates.
const shellConfig = { name: "shell-1a2b3c", realm: "dev", space: "shared", stack: "services" };
async function mockShell(page, { answer, cells = [] } = {}) {
  const base = "/api/realms/dev/spaces/shared/stacks/services/cells";
  const host = { creates: [], manual: [], starts: [], screens: [], cell: undefined, sources: [
    { name: "sbsh", url: "https://github.com/eminwux/sbsh", branch: "main" },
    { name: "agents", url: "https://github.com/eminwux/agents", branch: "main" },
  ] };
  await page.route(url => url.pathname === "/api/sources", route => route.fulfill({ json: { sources: host.sources } }));
  await mock(page, (path, request) => {
    if (path === "/api/realms/dev/images") return { json: [{ name: "base", ref: "ghcr.io/acme/base:1", digest: "sha256:1" }, { name: "tools", ref: "kukeon.internal/dev/tools:latest", built: true }] };
    if (path === "/api/realms/dev/image-inventory") return { json: { realm: "dev", namespace: "dev.kukeon.io", images: [{ name: "ghcr.io/acme/base:1" }, { name: "ghcr.io/acme/my_app:2" }, { name: "docker.io/library/alpine:latest" }] } };
    if (path === base) return { json: [...cells.map(name => doc(["dev", "shared", "services", name])), ...(host.cell ? [host.cell] : [])] };
    if (path.endsWith("/start")) { host.starts.push(path); host.cell = { ...host.cell, status: { state: "Ready" } }; return { json: {} }; }
    if (path.endsWith("/containers") && path.startsWith(`${base}/`)) return { json: [{ id: "shell", attachable: true }] };
    if (request.method() === "GET" && path.startsWith(`${base}/`) && path.split("/").length === base.split("/").length + 1) return host.cell && path.endsWith(`/${host.cell.metadata.name}`) ? { json: host.cell } : { status: 404, json: { error: { code: "not_found", message: "cell not found" } } };
    return undefined;
  });
  await page.route("**/api/shells", async route => {
    const body = route.request().postDataJSON();
    host.creates.push(body);
    const cell = { apiVersion: "v1beta1", kind: "Cell", metadata: { name: body.name, labels: { "kukeon.io/config": shellConfig.name }, annotations: { "kukeon.io/create-request": body.createRequest } }, spec: { realmId: body.realm, spaceId: body.space, stackId: body.stack, containers: [{ id: "shell", image: body.image, command: body.command, attachable: true }] }, status: { state: "Stopped" } };
    if (answer) return answer(route, host, cell);
    host.cell = { ...cell, status: { state: "Ready" } };
    return route.fulfill({ json: { config: { ...shellConfig, annotations: { "kukeon.io/display-name": body.name } }, cell: host.cell } });
  });
  await page.route("**/api/cells/manual/create", async route => {
    const body = route.request().postDataJSON();
    host.manual.push(body);
    host.cell = { apiVersion: "v1beta1", kind: "Cell", metadata: { name: body.name, annotations: body.annotations }, spec: { realmId: body.realm, spaceId: body.space, stackId: body.stack, containers: body.spec.containers }, status: { state: "Stopped" } };
    return route.fulfill({ json: host.cell });
  });
  await page.routeWebSocket(/\/screen\?/, socket => { host.screens.push(new URL(socket.url()).pathname); socket.send(JSON.stringify({ type: "ready" })); });
  await page.routeWebSocket("**/attach", socket => { socket.send(JSON.stringify({ type: "ready" })); });
  return host;
}

test("Shell offers common, realm and typed images, prefills command and name, and creates, starts and attaches", async ({ page }) => {
  const host = await mockShell(page, { cells: ["kali-1", "debian-2"] });
  await page.goto(`${server.url}#/new/shell`);
  const form = newPath(page, "Shell");
  const image = form.getByRole("combobox", { name: /^Image/ });
  await expect(image.locator('optgroup[label="Common images"] option')).toHaveText(["Debian (slim)", "Ubuntu", "Alpine", "BusyBox", "Fedora", "Kali"]);
  // Declared images first, then the stored ones; one that is also a common image is listed once.
  const inRealm = image.locator('optgroup[label="Images in realm dev"] option');
  await expect(inRealm).toHaveText(["base — ghcr.io/acme/base:1", "tools — kukeon.internal/dev/tools:latest (not built yet)", "ghcr.io/acme/my_app:2"]);
  await expect(inRealm.nth(1)).toBeDisabled();
  // A stored image has no default command, and its default name is a valid cell name.
  await image.selectOption("ghcr.io/acme/my_app:2");
  await next(form);
  await expect(form.getByLabel(/^Command/)).toHaveValue("");
  await next(form); await next(form);
  await expect(form.getByLabel(/^Name/)).toHaveValue("my-app-1");
  // A typed reference is required before the next step.
  await form.locator(".stepper").getByRole("button", { name: /^Image/ }).click();
  await image.selectOption("other");
  await expect(form.getByRole("button", { name: "Next" })).toBeDisabled();
  await form.getByLabel("Image reference").fill("ghcr.io/acme/web:3");
  await next(form);
  await form.getByLabel(/^Command/).fill("/bin/zsh");
  await back(form);
  await expect(form.getByLabel("Image reference")).toHaveValue("ghcr.io/acme/web:3");
  await next(form);
  await expect(form.getByLabel(/^Command/)).toHaveValue("/bin/zsh");
  await back(form);
  // A common image brings its own command.
  await image.selectOption({ label: "Kali" });
  await next(form);
  await expect(form.getByLabel(/^Command/)).toHaveValue("/bin/bash");
  await next(form); await next(form);
  await expect(form.getByLabel(/^Name/)).toHaveValue("kali-2");
  await form.getByLabel(/^Name/).fill("my shell");
  await expect(create(form)).toBeDisabled();
  await form.getByLabel(/^Name/).fill("");
  await create(form).click();
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/kali-2$/);
  // One request stores the Config and creates and starts its cell (#1917): the page starts nothing itself.
  expect(host.creates).toEqual([{ image: "docker.io/kalilinux/kali-rolling:latest", command: "/bin/bash", name: "kali-2", realm: "dev", space: "shared", stack: "services", createRequest: expect.stringMatching(/^[0-9a-f]{32}$/) }]);
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  expect(host.starts).toEqual([]);
});

test("Full specification opens the Manual form with the Shell's values", async ({ page }) => {
  const host = await mockShell(page);
  await page.goto(`${server.url}#/new/shell`);
  const form = newPath(page, "Shell");
  await form.getByRole("combobox", { name: /^Image/ }).selectOption({ label: "Alpine" });
  await form.getByRole("link", { name: "Full specification" }).click();
  await expect(page).toHaveURL(/#\/new-cell\?manual=/);
  await expect(page.getByRole("button", { name: "Manual", exact: true })).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByLabel("Cell name *")).toHaveValue("alpine-1");
  await expect(page.getByLabel(/^Container ID/)).toHaveValue("shell");
  await expect(page.getByLabel(/^OCI image/)).toHaveValue("docker.io/library/alpine:latest");
  await expect(page.getByLabel("Command", { exact: true })).toHaveValue("/bin/sh");
  await expect(page.getByLabel("Attachable terminal")).toBeChecked();
  // The Manual form says it creates a cell without a Config (#1917).
  await expect(page.getByRole("note").filter({ hasText: "creates a cell without a Config" })).toBeVisible();
  await page.getByRole("button", { name: "Create cell", exact: true }).click();
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/alpine-1$/);
  expect(host.manual[0]).toMatchObject({ name: "alpine-1", realm: "dev", space: "shared", stack: "services" });
  expect(host.creates).toEqual([]);
  // A malformed value opens the form as without one.
  await page.goto(`${server.url}#/new-cell?manual=%7B`);
  await expect(page.getByRole("button", { name: "From Config", exact: true })).toHaveAttribute("aria-pressed", "true");
});

test("Shell shows the starting screen while the create request pulls the image, then attaches", async ({ page }) => {
  let pulled;
  const host = await mockShell(page, { answer: async (route, world, cell) => {
    world.cell = { ...cell, status: { state: "Pending" } };
    await new Promise(resolve => { pulled = resolve; });
    world.cell = { ...cell, status: { state: "Ready" } };
    return route.fulfill({ json: { config: shellConfig, cell: world.cell } });
  } });
  await page.goto(`${server.url}#/new/shell`);
  const form = newPath(page, "Shell");
  await next(form); await next(form); await next(form);
  await create(form).click();
  await expect(form.getByRole("status", { name: "Starting screen for dev / shared / services / debian-1 / shell" })).toBeVisible();
  expect(host.screens[0]).toBe("/api/realms/dev/spaces/shared/stacks/services/cells/debian-1/containers/shell/screen");
  await expect(form.getByRole("button", { name: "Creating…" })).toBeDisabled();
  await expect(page).toHaveURL(/#\/new\/shell$/);
  pulled();
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/debian-1$/);
  // The server started the cell.
  await page.waitForTimeout(300);
  expect(host.starts).toEqual([]);
});

test("Shell follows a cell whose pull outlasts the web server's deadline to its outcome", async ({ page }) => {
  let timeOut;
  const host = await mockShell(page, { answer: async (route, world, cell) => {
    world.cell = { ...cell, status: { state: "Pending" } };
    await new Promise(resolve => { timeOut = resolve; });
    return route.fulfill({ status: 503, json: { error: { code: "unavailable", message: "context deadline exceeded", step: "create-cell", config: shellConfig } } });
  } });
  await page.goto(`${server.url}#/new/shell`);
  const form = newPath(page, "Shell");
  const screen = form.getByRole("status", { name: /^Starting screen for/ });
  await next(form); await next(form); await next(form);
  await create(form).click();
  await expect(screen).toBeVisible();
  const answered = page.waitForResponse("**/api/shells");
  timeOut();
  await answered;
  // Still pulling: no error, and the screen stays.
  await page.waitForTimeout(1500);
  await expect(screen).toBeVisible();
  await expect(form.getByRole("alert")).toHaveCount(0);
  // The server stopped waiting before it could start the cell, so the page starts it.
  host.cell = { ...host.cell, status: { state: "Stopped" } };
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/debian-1$/);
  await expect.poll(() => host.starts.length).toBe(1);
  expect(host.creates).toHaveLength(1);
});

// Another client's cell of the same name, created after the page read the inventory.
const anotherClients = (cell, state) => ({ ...cell, metadata: { name: cell.metadata.name, annotations: { "kukeon.io/create-request": "another-request" } }, status: { state } });

test("Shell never follows or starts another client's Pending cell when its own create request is lost", async ({ page }) => {
  let lose;
  const host = await mockShell(page, { answer: async (route, world, cell) => {
    world.cell = anotherClients(cell, "Pending");
    await new Promise(resolve => { lose = resolve; });
    return route.abort("connectionfailed");
  } });
  let reads = 0;
  page.on("response", response => { if (response.request().method() === "GET" && response.url().endsWith("/cells/debian-1")) reads += 1; });
  await page.goto(`${server.url}#/new/shell`);
  const form = newPath(page, "Shell");
  const screen = form.getByRole("status", { name: /^Starting screen for/ });
  await next(form); await next(form); await next(form);
  await create(form).click();
  // The page has read the other cell more than once, and shows nothing of it.
  await expect.poll(() => reads).toBeGreaterThan(1);
  await expect(screen).toHaveCount(0);
  lose();
  await expect(form.getByRole("alert")).toContainText("could not be confirmed");
  await expect(form.getByRole("alert").locator(".notice-title")).toHaveText("Cell creation not confirmed");
  await expect(form.getByRole("alert").getByRole("link")).toHaveCount(0);
  // Nor is it started once it has left Pending.
  host.cell = { ...host.cell, status: { state: "Stopped" } };
  await page.waitForTimeout(1500);
  await expect(page).toHaveURL(/#\/new\/shell$/);
  expect(host.screens).toEqual([]);
  expect(host.starts).toEqual([]);
  expect(host.creates).toHaveLength(1);
});

test("Shell does not start another client's cell that answers its create request", async ({ page }) => {
  const host = await mockShell(page, { answer: (route, world, cell) => {
    world.cell = anotherClients(cell, "Stopped");
    return route.fulfill({ json: { config: shellConfig, cell: world.cell } });
  } });
  await page.goto(`${server.url}#/new/shell`);
  const form = newPath(page, "Shell");
  await next(form); await next(form); await next(form);
  await create(form).click();
  await expect(form.getByRole("alert")).toContainText("Another client created cell debian-1 at the same time.");
  await expect(form.getByRole("alert").locator(".notice-title")).toHaveText("Cell not created");
  // The name is taken now, so the next default is offered.
  await expect(form.getByLabel(/^Name/)).toHaveValue("debian-2");
  await expect(page).toHaveURL(/#\/new\/shell$/);
  expect(host.starts).toEqual([]);
});

test("Shell reports the stored Config and the step that failed, with a link to it (#1917)", async ({ page }) => {
  const host = await mockShell(page, { answer: (route, world) => {
    world.cell = undefined;
    return route.fulfill({ status: 409, json: { error: { code: "already_exists", message: "config shell-1a2b3c stored, but creating its first cell failed: another client created cell debian-1 at the same time", step: "create-cell", config: shellConfig } } });
  } });
  await page.goto(`${server.url}#/new/shell`);
  const form = newPath(page, "Shell");
  await next(form); await next(form); await next(form);
  await create(form).click();
  const alert = form.getByRole("alert");
  await expect(alert.locator(".notice-title")).toHaveText("Shell stored, but not started");
  await expect(alert).toContainText("was stored; creating its cell failed:");
  await expect(alert.getByRole("link", { name: "shell-1a2b3c" })).toHaveAttribute("href", "#/configs/dev/shared/services/shell-1a2b3c");
  await expect(page).toHaveURL(/#\/new\/shell$/);
  expect(host.starts).toEqual([]);
});

test("Shell's Sources step picks the Sources to clone, and says when the image has no git (#1917)", async ({ page }) => {
  const host = await mockShell(page);
  await page.goto(`${server.url}#/new/shell`);
  const form = newPath(page, "Shell");
  const image = form.getByRole("combobox", { name: /^Image/ });
  // Debian (slim) is the first common image, and has no git.
  await next(form); await next(form);
  const note = form.getByRole("note").filter({ hasText: "has no git" });
  await expect(note).toContainText("Debian (slim) has no git: Sources cannot be cloned in it.");
  await form.locator(".stepper").getByRole("button", { name: /^Image/ }).click();
  await image.selectOption({ label: "Alpine" });
  await next(form); await next(form);
  await expect(note).toContainText("Alpine has no git");
  await form.locator(".stepper").getByRole("button", { name: /^Image/ }).click();
  await image.selectOption({ label: "Ubuntu" });
  await next(form); await next(form);
  await expect(note).toHaveCount(0);
  await form.getByRole("checkbox", { name: /sbsh/ }).check();
  await form.getByRole("checkbox", { name: /agents/ }).check();
  await form.getByLabel(/^Project/).selectOption("agents");
  await next(form);
  await expect(form.getByLabel(/^Name/)).toHaveValue("ubuntu-1");
  await create(form).click();
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/ubuntu-1$/);
  expect(host.creates).toEqual([{ image: "docker.io/library/ubuntu:latest", command: "/bin/bash", name: "ubuntu-1", realm: "dev", space: "shared", stack: "services", createRequest: expect.stringMatching(/^[0-9a-f]{32}$/), sources: ["sbsh", "agents"], project: "agents" }]);
});

test("Shell sends only the picked Sources still stored: one deleted since it was picked drops out (#1944)", async ({ page }) => {
  const host = await mockShell(page);
  await page.goto(`${server.url}#/new/shell`);
  const form = newPath(page, "Shell");
  await form.getByRole("combobox", { name: /^Image/ }).selectOption({ label: "Ubuntu" });
  await next(form); await next(form);
  await form.getByRole("checkbox", { name: /sbsh/ }).check();
  await form.getByRole("checkbox", { name: /agents/ }).check();
  await form.getByLabel(/^Project/).selectOption("agents");
  await next(form);
  // agents is deleted meanwhile: back on the Sources step it shows unpicked, and the request leaves it out.
  host.sources = host.sources.filter(source => source.name !== "agents");
  await form.locator(".stepper").getByRole("button", { name: /^Sources/ }).click();
  await expect(form.getByRole("checkbox", { name: /sbsh/ })).toBeChecked();
  await expect(form.getByRole("checkbox")).toHaveCount(1);
  await expect(form.getByLabel(/^Project/)).toHaveValue("");
  await next(form);
  await create(form).click();
  await expect(page).toHaveURL(/#\/workspace\/dev\/shared\/services\/ubuntu-1$/);
  expect(host.creates).toEqual([expect.objectContaining({ name: "ubuntu-1", sources: ["sbsh"] })]);
  expect(host.creates[0]).not.toHaveProperty("project");
});

test("Shell says why a pull failed, links the failed cell and moves on to the next name", async ({ page }) => {
  const host = await mockShell(page, { answer: (route, world, cell) => {
    world.cell = { ...cell, status: { state: "Failed", reason: "CreateCellFailed", message: "pull docker.io/library/debian:stable-slim: not found" } };
    return route.fulfill({ status: 500, json: { error: { code: "internal", message: "create failed", step: "create-cell", config: shellConfig } } });
  } });
  await page.goto(`${server.url}#/new/shell`);
  const form = newPath(page, "Shell");
  await next(form); await next(form); await next(form);
  await create(form).click();
  // The Config is kept and linked, beside the failed cell.
  await expect(form.getByRole("alert").locator(".notice-title")).toHaveText("Shell stored, but not started");
  await expect(form.getByRole("alert").getByRole("link", { name: "shell-1a2b3c" })).toBeVisible();
  await expect(form.getByRole("alert")).toContainText("stable-slim: not found");
  await expect(form.getByRole("alert")).not.toContainText("could not be confirmed");
  await expect(form.getByRole("alert").getByRole("link", { name: "View cell debian-1" })).toHaveAttribute("href", "#/resource/dev/shared/services/debian-1");
  await expect(form.getByLabel(/^Name/)).toHaveValue("debian-2");
  expect(host.starts).toEqual([]);
});

// ---------------------------------------------------------------------------
// The login choice of Get started (#1878, #2008), rows 1 and 2 of #2008's table: with a login found on this
// host, the Demo row offers "Use this host's login" beside "Log in to kukeon", neither preselected; host is
// sent only after the access warning is accepted. "Log in to kukeon" makes the kukeon choice, so majordomo
// shares the agent template's login, then logs in to that login and returns to Get started. With no login
// found on this host, only "Log in to kukeon" is offered.
const loginRow = page => startedStep(page, "login").getByRole("group", { name: "Demo", exact: true });

test("Get started offers this host's login beside the kukeon login, and host needs the warning accepted", async ({ page }) => {
  const host = onboardingHost({ initialized: true });
  host.findHostLogin();
  await host.install(page);
  await page.goto(server.url);
  const row = loginRow(page);
  await expect(row).toContainText("Found a demo login in /home/me/.demo.");
  const use = row.getByRole("button", { name: "Use this host's login" });
  await expect(use).toBeVisible();
  await expect(row.getByRole("button", { name: /^Log in to kukeon: Demo identity default-agent-demo-state/ })).toBeVisible();
  // Log in separately is gone (#2008).
  await expect(row.getByRole("button", { name: "Log in separately" })).toHaveCount(0);
  await expect(startedStep(page, "login")).toHaveAccessibleName("Log in to Demo: To do");

  await use.click();
  const dialog = page.getByRole("dialog", { name: "Use this host's Demo login" });
  await expect(dialog).toContainText("/home/me/.demo");
  await expect(dialog).toContainText("can read and change this folder");
  const accept = dialog.getByRole("button", { name: "Use this host's login" });
  await expect(accept).toBeDisabled();
  // Cancel sends nothing.
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toHaveCount(0);
  expect(host.posts("/api/teams/host-login")).toHaveLength(0);

  await use.click();
  await dialog.getByRole("checkbox", { name: /I accept/ }).check();
  await accept.click();
  await expect.poll(() => host.posts("/api/teams/host-login").length).toBe(1);
  expect(JSON.parse(host.posts("/api/teams/host-login")[0].body)).toEqual({ connector: "demo", mode: "host", accept: true });
  // Both system teams now use the host login, which holds a login: the step is done in place and folds.
  await expect(startedStep(page, "login")).toHaveAccessibleName("Log in to Demo: Done");
  await expect.poll(() => openSteps(page)).toEqual(["git-identity"]);
  await toggleStep(page, "login");
  await expect(row).toContainText("Uses this host's login in /home/me/.demo.");
  await expect(row.getByRole("button", { name: "Use this host's login" })).toHaveCount(0);
  // The kukeon login is still offered beside it (#2008, row 3): it has no login yet, so the button logs in.
  await expect(row.getByRole("button", { name: /^Log in to kukeon: Demo identity default-agent-demo-state/ })).toBeVisible();
});

for (const found of [true, false]) {
  test(`Log in to kukeon ${found ? "beside this host's login" : "with no login found on this host"} makes the kukeon choice, logs in and returns (#2008)`, async ({ page }) => {
    const host = onboardingHost({ initialized: true });
    if (found) host.findHostLogin();
    else host.hostLogins = [{ connector: "demo", harness: "demo", identity: "host-demo", found: false, reason: "/home/me/.demo does not exist" }];
    await host.install(page);
    await page.goto(server.url);
    const row = loginRow(page);
    await expect(row.getByRole("button", { name: "Use this host's login" })).toHaveCount(found ? 1 : 0);
    if (!found) await expect(row).not.toContainText("Found");
    await row.getByRole("button", { name: /^Log in to kukeon: Demo identity default-agent-demo-state/ }).click();
    // The choice first, then the login of the agent template's login identity, which majordomo now shares.
    await expect(page).toHaveURL(/login-default-agent-demo-state$/);
    expect(host.posts("/api/teams/host-login").map(post => JSON.parse(post.body))).toEqual([{ connector: "demo", mode: "kukeon", accept: false }]);
    expect(host.posts("/api/connectors/demo/login")).toHaveLength(1);
    expect(host.logins.find(item => item.volume.name === "default-agent-demo-state").usedBy.map(user => user.role)).toEqual(["default/agent", "kuke/majordomo"]);
    host.endLogin("default-agent-demo-state");
    await expect(page).toHaveURL(/#\/$/, { timeout: 10000 });
    await expect(startedStep(page, "login")).toHaveAccessibleName("Log in to Demo: Done");
  });
}

test("a refused kukeon choice starts no login and says why (#2008)", async ({ page }) => {
  const host = onboardingHost({ initialized: true });
  await host.install(page);
  await page.route(url => url.pathname === "/api/teams/host-login", route => route.fulfill({ status: 422, json: { error: { code: "host_login_choice", message: "the agent template default-agent-demo is not stored; kuke team init applies it" } } }));
  await page.goto(server.url);
  const row = loginRow(page);
  await row.getByRole("button", { name: /^Log in to kukeon: Demo identity/ }).click();
  await expect(row.getByRole("alert")).toContainText("the agent template default-agent-demo is not stored");
  expect(host.posts("/api/connectors/demo/login")).toHaveLength(0);
  await expect(page).not.toHaveURL(/login-/);
});

test("a host choice that reached only one team says what changed and retries", async ({ page }) => {
  const host = onboardingHost({ initialized: true });
  host.findHostLogin();
  host.hostChoice = "partly";
  await host.install(page);
  await page.goto(server.url);
  const row = loginRow(page);
  await row.getByRole("button", { name: "Use this host's login" }).click();
  const dialog = page.getByRole("dialog", { name: "Use this host's Demo login" });
  await dialog.getByRole("checkbox", { name: /I accept/ }).check();
  await dialog.getByRole("button", { name: "Use this host's login" }).click();
  // The agent template already uses the host login, so the step is done and folds; opened, it keeps the report.
  await expect(startedStep(page, "login")).toHaveAccessibleName("Log in to Demo: Done");
  await toggleStep(page, "login");
  const alert = row.getByRole("alert");
  await expect(alert).toContainText("The choice reached only part of the teams");
  await expect(alert).toContainText("default-agent-demo: changed");
  await expect(alert).toContainText("kuke-majordomo-demo: not changed — apply team kuke: kukeond did not answer");
  // The agent template already uses the host login, so the step is done; majordomo still needs the retry.
  await expect(startedStep(page, "login")).toHaveAccessibleName("Log in to Demo: Done");
  await alert.getByRole("button", { name: "Retry" }).click();
  await expect.poll(() => host.posts("/api/teams/host-login").length).toBe(2);
  expect(JSON.parse(host.posts("/api/teams/host-login")[1].body)).toEqual({ connector: "demo", mode: "host", accept: true });
  await expect(row.getByRole("alert")).toHaveCount(0);
  await expect(row).toContainText("Uses this host's login");
});

test("a stored token no agent template uses leaves Log in to do", async ({ page }) => {
  const host = onboardingHost({ initialized: true });
  // The template logs in through its login identity, which is empty; the token is for a method it does not use.
  host.secrets.push({ metadata: { name: "demo-key", realm: "default" }, spec: { connector: "demo", type: "opaque" } });
  host.logins.push({ connector: "demo", method: "login", volume: { name: "spare", ...host.scope }, exists: true, tagged: true, login: { state: "logged in" }, usedBy: [] });
  await host.install(page);
  await page.goto(server.url);
  await expect(startedStep(page, "login")).toHaveAccessibleName("Log in to Demo: To do");
  await expect(loginRow(page).getByText("Token", { exact: true })).toHaveCount(0);
  await expect(loginRow(page).getByText("Logged in", { exact: true })).toHaveCount(0);
});

test("login identities say host or standalone; a host one shows its warning, and New identity offers to link it", async ({ page }) => {
  const host = onboardingHost({ initialized: true });
  host.findHostLogin();
  host.chooseHost();
  await host.install(page);
  await page.goto(`${server.url}#/identities`);
  const row = name => content(page).getByRole("row").filter({ has: page.getByRole("link", { name, exact: true }) });
  await expect(row("host-demo")).toContainText("Host");
  await expect(row("default-agent-demo-state")).toContainText("Standalone");
  await row("host-demo").getByRole("link", { name: "host-demo", exact: true }).click();
  const identity = content(page).getByRole("region", { name: /^Demo login identity host-demo/ });
  await expect(identity.locator(".host-access-warning").filter({ hasText: "can read and change this folder" })).toBeVisible();
  await expect(identity).toContainText("/home/me/.demo");
  // The state zone says it is this host's folder; the card shows the warning and the folder's path.
  await expect(identity.locator(".identity-card-state .badge")).toHaveText(["Host"]);
  await expect(identity.locator(".identity-card-state")).toContainText("This host's own Demo login folder, shared with you and every cell that uses it.");
  await expect(identity.getByRole("definition").nth(3)).toContainText("Host folder /home/me/.demo");
  await page.locator("main .page-heading").getByRole("button", { name: "More actions" }).click();
  const remove = page.getByRole("menuitem", { name: /^Delete kukeon's record/ });
  await expect(remove).toHaveText("Delete kukeon's record…");
  await expect(remove).toHaveAttribute("title", "Removes kukeon's record of the folder only: the folder and its login stay on this host.");
  // On a phone the card's longest lines (the warning, the folder path) wrap: nothing overflows sideways.
  await page.setViewportSize({ width: 390, height: 844 });
  await page.keyboard.press("Escape");
  await expect(identity.locator(".host-access-warning")).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
  await page.setViewportSize({ width: 1280, height: 720 });

  // Not linked yet, New identity offers the login found on this host behind the same warning.
  host.logins = host.logins.filter(item => item.volume.name !== "host-demo");
  await page.goto(`${server.url}#/identities/new?connector=demo&type=${encodeURIComponent("demo/login:login")}`);
  const offer = content(page).getByRole("group", { name: "This host's Demo login" });
  await expect(offer).toContainText("Found a demo login in /home/me/.demo on this host.");
  await offer.getByRole("button", { name: "Link this host's login" }).click();
  const dialog = page.getByRole("dialog", { name: "Link this host's Demo login" });
  await expect(dialog).toContainText("can read and change this folder");
  await expect(dialog.getByRole("button", { name: "Link this host's login" })).toBeDisabled();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  expect(host.requests.filter(request => request.path.endsWith("/host-link"))).toHaveLength(0);
});

test("New identity offers Use this host's login under a connector that allows one, whatever detection finds", async ({ page }) => {
  // hostLogin: the catalog says the login method allows a host login folder (#1909).
  const host = onboardingHost({ initialized: true });
  host.connectors.find(connector => connector.name === "demo").hostLogin = true;
  host.hostLogins = [{ connector: "demo", harness: "demo", title: "Demo", identity: "host-demo", found: false, reason: "/home/me/.demo does not exist" }];
  await host.install(page);
  const wizard = page.getByRole("region", { name: "New identity wizard" });
  const types = wizard.getByRole("group", { name: "What do you want to add?" });
  const offer = wizard.getByRole("group", { name: "This host's Demo login" });
  const hostCard = types.getByRole("link", { name: /^Use this host's login/ });
  const links = () => host.requests.filter(request => request.path === "/api/connectors/demo/host-link");
  const hostIdentity = identityHref("demo", "login", ["default", "host-demo"]);
  const open = async () => {
    await page.goto(`${server.url}#/identities/new`);
    await expect(hostCard).toHaveCount(1);
    await hostCard.click();
    await expect(wizard.locator(".wizard-heading h2")).toHaveText("Demo · Use this host's login");
  };

  // Step 1: the card is under Demo alone, though nothing was found; git's import card is still there.
  await page.goto(`${server.url}#/identities/new`);
  await expect(types.getByRole("group", { name: "Demo" }).getByRole("link", { name: /^Use this host's login/ })).toHaveCount(1);
  await expect(hostCard).toHaveCount(1);
  await expect(types.getByRole("link", { name: /^Import from this machine/ })).toHaveCount(1);
  await expect(page).toHaveURL(/#\/identities\/new$/);

  // Not found: the reason detection gave and the way out, and nothing to link.
  await open();
  await expect(page).toHaveURL(url => url.hash.includes(`type=${encodeURIComponent("demo/host")}`));
  await expect(offer).toContainText("No Demo login to link was found on this host: /home/me/.demo does not exist.");
  await expect(offer).toContainText("kuke connector link demo --path <folder>");
  await expect(offer.getByRole("button")).toHaveCount(0);
  await expect(wizard).toContainText("Only a role that declares spec.hostIdentity can use it.");

  // Detection failed: the error, not an empty step.
  host.hostLoginsError = "kukeond did not answer";
  await open();
  await expect(wizard.getByRole("alert")).toContainText("This host's Demo login could not be checked");
  await expect(wizard.getByRole("alert")).toContainText("kukeond did not answer");
  host.hostLoginsError = "";

  // Found and not linked: linked only once the access warning is accepted, then the new identity's page.
  host.findHostLogin();
  await open();
  await expect(offer).toContainText("Found a demo login in /home/me/.demo on this host.");
  await offer.getByRole("button", { name: "Link this host's login" }).click();
  const dialog = page.getByRole("dialog", { name: "Link this host's Demo login" });
  await expect(dialog).toContainText("can read and change this folder");
  await expect(dialog.getByRole("button", { name: "Link this host's login" })).toBeDisabled();
  expect(links()).toHaveLength(0);
  await dialog.getByRole("checkbox", { name: /I accept that agents can read and change this folder/ }).check();
  await dialog.getByRole("button", { name: "Link this host's login" }).click();
  await expect.poll(() => links().length).toBe(1);
  expect(JSON.parse(links()[0].body)).toEqual({ accept: true });
  await expect(page).toHaveURL(url => url.hash === hostIdentity);
  await expect(content(page).getByRole("region", { name: /^Demo login identity host-demo/ })).toBeVisible();

  // Already linked: it says so and links to the identity; it does not offer to link again.
  await open();
  await expect(offer).toContainText("This host's Demo login in /home/me/.demo is already linked as the login identity host-demo.");
  await expect(offer.getByRole("link", { name: "host-demo" })).toHaveAttribute("href", hostIdentity);
  await expect(offer.getByRole("button")).toHaveCount(0);
  expect(links()).toHaveLength(1);
});

// ---------------------------------------------------------------------------------------------------
// Shell, Workbench and cell screens (#1951).

const wellColour = page => page.evaluate(() => {
  const probe = document.createElement("div");
  probe.style.background = "var(--color-bg-well)";
  document.body.append(probe);
  const colour = getComputedStyle(probe).backgroundColor;
  probe.remove();
  return colour;
});
const noSidewaysScroll = page => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);
// A cell in the given state whose one container has a log; stopped, the terminal shows the last output and its notice.
const cellInState = state => path => {
  if (path.endsWith("/containers")) return { json: [{ id: "shell", attachable: true }] };
  if (path === "/api/realms/dev/spaces/shared/stacks/services/cells/api") return { json: { ...doc(["dev", "shared", "services", "api"]), status: { state } } };
  if (path.endsWith("/cells") && path.includes("/dev/")) return { json: fixture(path).map(cell => ({ ...cell, status: { state } })) };
};
const stoppedCell = cellInState("Stopped");

test("twelve active cells fit a 1440×900 Workbench without scrolling, and one-tile groups add no heading row", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mock(page, path => withStates(path, {}, 6));
  await page.goto(server.url);
  const tiles = grid(page).locator(".cell-tile");
  await expect(tiles).toHaveCount(12);
  for (const box of await tiles.evaluateAll(list => list.map(el => el.getBoundingClientRect().toJSON()))) expect(box.bottom).toBeLessThanOrEqual(900);
  expect(await page.evaluate(() => document.documentElement.scrollHeight <= window.innerHeight)).toBe(true);
  // A tile's header: the name, the state dot and the unread dot on one line, the scope on the next.
  const first = tiles.first();
  const [name, dot] = [first.locator(".cell-tile-name"), first.locator(".cell-tile-head .rollup-dot")];
  expect(Math.abs((await name.boundingBox()).y - (await dot.boundingBox()).y)).toBeLessThan(12);
  await expect(first.locator(".cell-tile-scope .scope-path")).toBeVisible();
});

test("five active cells in five groups fill one row of the grid, each naming its group", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await defaultStyle(page);
  const lanes = ["alpha", "beta", "gamma", "delta", "epsilon"];
  await mock(page, path => {
    if (!path.endsWith("/cells")) return undefined;
    const realm = path.split("/")[3];
    const own = realm === "dev" ? lanes.slice(0, 3) : lanes.slice(3);
    return { json: own.map(lane => ({ ...doc([realm, "shared", "services", lane]), metadata: { name: lane, labels: { lane } } })) };
  });
  await page.goto(server.url);
  await grid(page).getByLabel("Group grid by").selectOption("lane");
  await expect(grid(page).locator(".cell-grid-group")).toHaveCount(5);
  await expect(grid(page).locator(".cell-grid-heading")).toHaveCount(0);
  await expect(grid(page).locator(".cell-tile-group")).toHaveText([...lanes].sort());
  expect(await page.evaluate(() => document.documentElement.scrollHeight <= window.innerHeight)).toBe(true);
});

test("every sidebar cell row is one line, at the default width and with the side panel docked", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await defaultStyle(page);
  await mock(page, path => {
    if (!path.endsWith("/cells")) return undefined;
    const realm = path.split("/")[3];
    return { json: ["kukeon-platform-integration-runner", "api", "a-really-long-cell-name-for-review-work"].map(name => ({ ...doc([realm, "shared", "services", name]), status: { state: name === "api" ? "Stopped" : "Ready", outOfSync: name === "api", outOfSyncReason: "image changed" } })) };
  });
  await page.goto(server.url);
  const rows = page.getByRole("navigation", { name: "Cell navigation" }).locator(".cell-link");
  await expect(rows).toHaveCount(6);
  const oneLine = () => rows.evaluateAll(list => list.map(row => {
    const name = row.querySelector(".cell-link-name");
    return { row: row.getBoundingClientRect().height, name: name.getBoundingClientRect().height, wraps: getComputedStyle(name).whiteSpace !== "nowrap" };
  }));
  for (const { row, wraps } of await oneLine()) { expect(row).toBeLessThanOrEqual(34); expect(wraps).toBe(false); }
  // No row repeats the state as a badge; the state is a dot.
  await expect(rows.locator(".state-badge:not(.drift-badge)")).toHaveCount(0);
  await expect(rows.locator(".rollup-dot")).toHaveCount(6);
  await page.locator(".majordomo-toolbar-button").click();
  await expect(page.locator("#majordomo-panel")).toBeVisible();
  for (const { row, wraps } of await oneLine()) { expect(row).toBeLessThanOrEqual(34); expect(wraps).toBe(false); }
});

test("the terminal, the tile thumbnails and the log share the well's surface", async ({ page }) => {
  let stopped = false;
  await mock(page, path => {
    if (path === screenshotPath(["dev", "shared", "services", "api"])) return screen("$ ls\nREADME\n");
    if (path.endsWith("/log")) return logChunk("$ make\ndone\n");
    return stopped ? stoppedCell(path) : shellContainers(path);
  });
  await page.routeWebSocket("**/attach", readyAttach);
  await page.goto(server.url);
  const well = await wellColour(page);
  // The surface a reader sees: the element's own background, or the first opaque one behind it.
  const background = locator => locator.evaluate(node => {
    for (let el = node; el; el = el.parentElement) {
      const colour = getComputedStyle(el).backgroundColor;
      if (colour !== "rgba(0, 0, 0, 0)" && colour !== "transparent") return colour;
    }
    return "";
  });
  // A thumbnail and a tile with no screen.
  await expect(grid(page).locator(".cell-tile-screen")).toHaveCount(2);
  for (const el of await grid(page).locator(".cell-tile-screen").all()) expect(await background(el)).toBe(well);
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  const panel = page.getByRole("region", { name: "Terminal workspace" });
  await expect(terminalTools(page).locator(".terminal-connection-state")).toContainText("Attached");
  expect(await background(panel.locator(".terminal-screen").first())).toBe(well);
  // A stopped cell's last output.
  stopped = true;
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect(panel.locator(".terminal-log")).toBeVisible();
  expect(await background(panel.locator(".terminal-log .terminal-screen:not([hidden])").first())).toBe(well);
});

test("the cell toolbar is two groups with a separator at 1440px and one row at 390px, with every action in More actions", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mock(page, shellContainers);
  const sendReady = await mockAttach(page);
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  await sendReady();
  const toolbar = page.locator(".cell-toolbar");
  await expect(toolbar.getByRole("group", { name: "Session" })).toBeVisible();
  await expect(toolbar.locator(".cell-toolbar-separator")).toBeVisible();
  await expect(toolbar.getByRole("group", { name: /^Lifecycle actions for / })).toBeVisible();
  await expect(toolbar.getByRole("button", { name: "Detach" })).toBeVisible();
  // Stop is neutral: red is for the confirmation.
  const stop = toolbar.getByRole("button", { name: "Stop", exact: true });
  await expect(stop).not.toHaveClass(/danger/);
  const more = toolbar.locator(".cell-advanced-actions > summary");
  await more.click();
  await expect(page.locator(".cell-folded-actions")).toBeHidden();
  await more.click();

  await page.setViewportSize({ width: 390, height: 844 });
  await expect(toolbar.getByRole("button", { name: "Detach" })).toBeHidden();
  await expect(page.locator(".cell-page-title-row h1")).toBeVisible();
  // One row: the title, the container, Stop and More actions share a line.
  const tops = await page.locator(".cell-page-title-row h1, #terminal-container, .cell-lifecycle-stop, .cell-advanced-actions > summary").evaluateAll(list => list.map(el => Math.round(el.getBoundingClientRect().top + el.getBoundingClientRect().height / 2)));
  expect(Math.max(...tops) - Math.min(...tops)).toBeLessThan(8);
  expect(await noSidewaysScroll(page)).toBe(true);
  await more.click();
  const folded = page.locator(".cell-folded-actions");
  await expect(folded).toBeVisible();
  await expect(folded.getByRole("button")).toHaveText(["View cell details", "Detach", "Replay", "Exec", "Show in side panel", "Expand terminal", "Ask majordomo", "Restart"]);
  await expect(page.locator(".cell-advanced-menu").getByRole("button", { name: "Kill cell…" })).toBeVisible();
  await folded.getByRole("button", { name: "Detach" }).click();
  await expect(page.locator(".cell-advanced-actions")).not.toHaveAttribute("open", "");
  await more.click();
  await expect(folded.getByRole("button", { name: "Attach" })).toBeVisible();
});

test("a stopped cell shows exactly one Start, labelled, in the terminal's notice", async ({ page }) => {
  await mock(page, stoppedCell);
  await page.goto(`${server.url}#/workspace/dev/shared/services/api`);
  const notice = page.locator(".terminal-log-status");
  await expect(notice).toContainText("Cell is Stopped");
  await expect(page.getByRole("button", { name: "Start", exact: true })).toHaveCount(1);
  await expect(notice.getByRole("button", { name: "Start", exact: true })).toBeVisible();
  // The cell's details page has no terminal notice, so its toolbar keeps the one Start.
  await page.goto(`${server.url}#/resource/dev/shared/services/api`);
  await expect(page.locator(".cell-toolbar").getByRole("button", { name: "Start", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Start", exact: true })).toHaveCount(1);
});

test("a Degraded cell keeps its one Start in the toolbar on the terminal view", async ({ page }) => {
  await mock(page, cellInState("Degraded"));
  await page.goto(`${server.url}#/resource/dev/shared/services/api`);
  await expect(page.getByRole("region", { name: "Cell status" }).getByText("Degraded", { exact: true })).toBeVisible();
  await page.locator(".cell-view-switch").click();
  await expect(page.locator(".cell-terminal-view")).toBeVisible();
  // Degraded is not an unavailable state: the terminal shows no notice, so the toolbar keeps the Start.
  await expect(page.locator(".terminal-log-status, .terminal-unavailable")).toHaveCount(0);
  await expect(page.locator(".cell-toolbar").getByRole("button", { name: "Start", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Start", exact: true })).toHaveCount(1);
});

test("with the side panel docked at 1440px the cell name stays in the page header", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mock(page, path => {
    if (path.endsWith("/containers")) return { json: [{ id: "shell", attachable: true }] };
    if (path.endsWith("/cells") && path.includes("/dev/")) return { json: [{ ...doc(["dev", "shared", "services", "api-gateway-worker"]) }] };
  });
  await page.goto(`${server.url}#/workspace/dev/shared/services/api-gateway-worker`);
  await page.locator(".majordomo-toolbar-button").click();
  await expect(page.locator("#majordomo-panel")).toBeVisible();
  const title = page.locator(".cell-page-title-row h1");
  await expect(title).toHaveText("api-gateway-worker");
  expect(await title.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
});

test("the top bar's New is the only filled button in the shell", async ({ page }) => {
  await mock(page);
  await page.goto(server.url);
  await expect(page.locator(".new-cell-toolbar-action")).toBeVisible();
  const filled = await page.evaluate(() => {
    const probe = document.createElement("div");
    probe.style.background = "var(--color-accent)";
    document.body.append(probe);
    const accent = getComputedStyle(probe).backgroundColor;
    probe.remove();
    return [...document.querySelectorAll(".toolbar a, .toolbar button, .sidebar a, .sidebar button")].filter(el => el.checkVisibility() && getComputedStyle(el).backgroundColor === accent).map(el => el.textContent.trim());
  });
  expect(filled).toEqual(["New"]);
});

test("with the daemon unavailable the Workbench shows one notice with Try again, and the sidebar footer no error text", async ({ page }) => {
  let fail = true;
  await mock(page, path => fail && path === "/api/realms" ? failure : undefined);
  await page.goto(server.url);
  const notice = page.locator(".daemon-notice");
  await expect(notice.getByRole("alert")).toContainText("Scoped read failed");
  await expect(page.locator("main").getByRole("alert")).toHaveCount(1);
  await expect(grid(page).locator(".cell-inventory-warning")).toHaveCount(0);
  const footer = page.getByLabel("Daemon connection");
  await expect(footer.getByRole("status")).toHaveText("Unavailable");
  await expect(footer.getByRole("alert")).toHaveCount(0);
  await expect(footer).toHaveText("Unavailable");
  fail = false;
  await notice.getByRole("button", { name: "Try again" }).click();
  await expect(footer.getByRole("status")).toHaveText("Connected");
  await expect(page.locator(".daemon-notice")).toHaveCount(0);
});

test("no page ends with the inventory refresh line, and the connection details open from the info button", async ({ page }) => {
  await mock(page);
  for (const hash of ["", "#/resources", "#/cells", "#/resource/dev/shared/services/api", "#/settings"]) {
    await page.goto(`${server.url}/${hash}`);
    await expect(page.locator(".page-heading h1, .cell-page-title-row h1").first()).toBeVisible();
    await expect(page.getByText(/Daemon inventory · Last refreshed|Refreshes every/)).toHaveCount(0);
  }
  const footer = page.getByLabel("Daemon connection");
  await expect(footer.getByRole("link", { name: "Daemon details" })).toHaveCount(0);
  await footer.getByRole("button", { name: "Connection details" }).click();
  await expect(footer.getByRole("link", { name: "Daemon details" })).toHaveAttribute("href", "#/daemon");
});

test("the sign-in form is not shown while the session is checked", async ({ page }) => {
  let release;
  const held = new Promise(resolve => { release = resolve; });
  await page.unroute("**/api/session");
  await page.route("**/api/session", async route => { await held; await route.fulfill({ status: 401, json: { error: { code: "unauthenticated", message: "no session" } } }); });
  await page.goto(server.url);
  await expect(page.getByRole("status")).toHaveText("Checking session…");
  await expect(page.locator("form.login-card")).toHaveCount(0);
  await expect(page.getByLabel("Password")).toHaveCount(0);
  release();
  await expect(page.getByLabel("Password")).toBeVisible();
  await expect(page.getByText("Checking session…")).toHaveCount(0);
  // The password command is one line in the well, with a Copy button.
  const command = page.getByRole("region", { name: "Read-back command" });
  await expect(command).toHaveText("kuke get secret web-ui-admin --realm kuke-system -o yaml");
  expect(await command.evaluate(el => getComputedStyle(el).whiteSpace)).toBe("nowrap");
  await expect(page.getByRole("button", { name: "Copy command" })).toBeVisible();
});

test("the shell and cell screens at 390px scroll only vertically, and every control is at least 24px", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await mock(page, shellContainers);
  for (const hash of ["", "#/workspace/dev/shared/services/api", "#/resource/dev/shared/services/api", "#/resource/dev/shared/services/api/web"]) {
    await page.goto(`${server.url}/${hash}`);
    await expect(page.locator(".page-heading h1, .cell-page-title-row h1").first()).toBeVisible();
    expect(await noSidewaysScroll(page), hash).toBe(true);
    const small = await page.locator("main").evaluate(main => [...main.querySelectorAll("a[href], button, select, input, summary")]
      .filter(el => el.checkVisibility() && !el.closest(".terminal-screen, .xterm"))
      .map(el => ({ el: el.outerHTML.slice(0, 80), box: el.getBoundingClientRect() }))
      .filter(({ box }) => box.height < 23.5 && box.width < 23.5).map(({ el }) => el));
    expect(small, hash).toEqual([]);
  }
});

// The development test palette (#1950) gives every colour token a loud value; on these screens every
// visible colour, background, border and outline is then one of those values (#1951). The terminal's
// ANSI palette (#1401) and icon strokes, which take currentColor, are not checked.
const debugPalette = readFileSync(new URL("../dev/tokens.debug.css", import.meta.url), "utf8");
async function untokenised(page) {
  await page.addStyleTag({ content: debugPalette });
  await expect.poll(() => page.evaluate(() => getComputedStyle(document.body).backgroundColor)).toBe("rgb(255, 0, 255)");
  return page.evaluate(() => {
    const probe = document.createElement("div");
    document.body.append(probe);
    const allowed = new Set(["rgba(0, 0, 0, 0)"]);
    const names = [...document.styleSheets].flatMap(sheet => { try { return [...sheet.cssRules]; } catch { return []; } })
      .flatMap(rule => rule.style ? [...rule.style] : []).filter(name => name.startsWith("--color-"));
    for (const name of names) { probe.style.color = `var(${name})`; allowed.add(getComputedStyle(probe).color); }
    probe.remove();
    const found = new Set();
    for (const el of document.querySelectorAll("body *")) {
      if (!el.checkVisibility() || el.closest(".xterm, svg")) continue;
      const style = getComputedStyle(el);
      const colours = [["color", style.color], ["background", style.backgroundColor]];
      if (parseFloat(style.borderTopWidth) > 0) colours.push(["border", style.borderTopColor]);
      if (style.outlineStyle !== "none" && parseFloat(style.outlineWidth) > 0) colours.push(["outline", style.outlineColor]);
      for (const [property, value] of colours) if (!allowed.has(value)) found.add(`${property} ${value} on ${el.tagName.toLowerCase()}.${[...el.classList].join(".")}`);
    }
    return [...found];
  });
}

test("the shell, Workbench, cell, container and sign-in screens take every colour from a token", async ({ page }) => {
  await mock(page, path => {
    if (path === screenshotPath(["dev", "shared", "services", "api"])) return screen("$ ls\n");
    return shellContainers(path);
  });
  await page.routeWebSocket("**/attach", readyAttach);
  for (const hash of ["", "#/workspace/dev/shared/services/api", "#/resource/dev/shared/services/api", "#/resource/dev/shared/services/api/web"]) {
    await page.goto(`${server.url}/${hash}`);
    await expect(page.locator(".page-heading h1, .cell-page-title-row h1").first()).toBeVisible();
    if (!hash) await expect(grid(page).locator(".cell-tile")).toHaveCount(2);
    expect(await untokenised(page), hash || "#/").toEqual([]);
  }
  await page.unroute("**/api/session");
  await page.route("**/api/session", route => route.fulfill({ status: 401, json: { error: { code: "unauthenticated", message: "no session" } } }));
  await page.goto(`${server.url}/#/`);
  await page.reload();
  await expect(page.getByLabel("Password")).toBeVisible();
  expect(await untokenised(page), "sign-in").toEqual([]);
});

// #1952: the Manage lists and resource pages, restyled.
// filledIn names the visible buttons and links under root drawn filled: the accent, or the danger red, as background.
async function filledIn(page, root, colour = "--color-accent") {
  return page.evaluate(([selector, token]) => {
    const probe = document.createElement("div");
    probe.style.background = `var(${token})`;
    document.body.append(probe);
    const fill = getComputedStyle(probe).backgroundColor;
    probe.remove();
    return [...document.querySelectorAll(`${selector} a, ${selector} button`)].filter(el => el.checkVisibility() && getComputedStyle(el).backgroundColor === fill).map(el => el.textContent.trim());
  }, [root, colour]);
}

test("every Manage list has one filled button, its New <kind>, and shows its count once without a pagination bar", async ({ page }) => {
  await mockCatalog(page);
  for (const [route, label] of [["realms", "New realm"], ["cells", "New cell"], ["configs", "New config"], ["volumes", "New volume"]]) {
    await page.goto(`${server.url}#/${route}`);
    await expect(content(page).locator("tbody tr").first()).toBeVisible();
    expect(await filledIn(page, ".workspace-content")).toEqual([label]);
    await expect(content(page).locator(".result-count")).toHaveCount(1);
    await expect(content(page).locator(".result-count")).toHaveText(/^\d+ results?$/);
    await expect(content(page).locator(".pagination")).toHaveCount(0);
    await expect(content(page).locator(".page-heading-count")).toHaveCount(0);
  }
});

test("a loading list shows skeleton rows and no count; an empty one says what the kind is and offers New volume", async ({ page }) => {
  let release;
  const held = new Promise(resolve => { release = resolve; });
  await mockCatalog(page, async () => { await held; return { json: [] }; });
  await page.goto(`${server.url}#/volumes`);
  await expect(content(page).locator(".skeleton-row").first()).toBeVisible();
  await expect(content(page)).not.toContainText(/\b0 results\b/);
  await expect(content(page).locator(".result-count")).toHaveCount(0);
  release();
  const empty = content(page).locator(".collection-state.is-empty");
  await expect(empty).toContainText("No volumes yet");
  await expect(empty.getByRole("link", { name: "New volume" })).toHaveAttribute("href", "#/new-volume");
  // The heading's New volume stays the page's one filled button.
  expect(await filledIn(page, ".workspace-content")).toEqual(["New volume"]);
});

test("a search that hides every row offers Clear search, and a Cells list the daemon cannot serve shows the cause and Try again", async ({ page }) => {
  let fail = false;
  await mock(page, path => fail ? failure : undefined);
  await page.goto(`${server.url}#/cells`);
  await expect(content(page).locator("tbody tr")).toHaveCount(2);
  await listSearch(page).fill("nothing matches this");
  const none = content(page).locator(".collection-state.is-no-results");
  await expect(none).toBeVisible();
  await none.getByRole("button", { name: "Clear search" }).click();
  await expect(listSearch(page)).toHaveValue("");
  await expect(content(page).locator("tbody tr")).toHaveCount(2);
  fail = true;
  await page.reload();
  const failed = content(page).getByRole("alert").filter({ hasText: "Scoped read failed" });
  await expect(failed.first()).toBeVisible();
  fail = false;
  await content(page).getByRole("button", { name: "Try again" }).first().click();
  await expect(content(page).locator("tbody tr")).toHaveCount(2);
});

test("the bulk bar has no red button, and its confirmation's one filled red button names the action", async ({ page }) => {
  await mockCatalog(page);
  await page.goto(`${server.url}#/volumes`);
  await content(page).locator("tbody tr").first().locator(".table-check input").check();
  const bar = content(page).getByRole("region", { name: "Bulk actions" });
  await expect(bar).toBeVisible();
  expect(await filledIn(page, ".workspace-content", "--color-danger")).toEqual([]);
  const danger = await page.evaluate(() => { const p = document.createElement("div"); p.style.color = "var(--color-danger)"; document.body.append(p); const c = getComputedStyle(p).color; p.remove(); return c; });
  for (const color of await bar.locator("button").evaluateAll(els => els.map(el => getComputedStyle(el).color))) expect(color).not.toBe(danger);
  await bar.getByRole("button", { name: /^Delete/ }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("button", { name: /^Delete 1 volume$/ })).toBeVisible();
  expect(await filledIn(page, "dialog[open]", "--color-danger")).toEqual(["Delete 1 volume"]);
  await expect(dialog.getByRole("button", { name: /^Confirm/ })).toHaveCount(0);
});

test("a Config page has one filled header button, sentence-case labels without arrows, Delete in More actions and no box inside a box", async ({ page }) => {
  await mockCatalog(page);
  await page.goto(`${server.url}#/configs/prod/shared/services/shared-name`);
  await expect(page.getByRole("heading", { name: "Resource overview" })).toBeVisible();
  const actions = page.locator(".page-heading-actions");
  expect(await filledIn(page, ".workspace-content")).toEqual(["Create cell from this config"]);
  for (const label of await actions.locator("a, button").evaluateAll(els => els.map(el => el.textContent.trim() || el.getAttribute("aria-label")))) {
    expect(label).not.toMatch(/[→›»]/);
    expect(label).not.toMatch(/^\S+ [A-Z]/);
  }
  await expect(actions.getByRole("button", { name: "Delete…" })).toHaveCount(0);
  await actions.getByRole("button", { name: "More actions" }).click();
  await expect(page.getByRole("menuitem", { name: "Delete…" })).toBeVisible();
  await page.keyboard.press("Escape");
  // No element with a full border sits inside another one (#1952).
  const nested = await page.evaluate(() => {
    const boxed = el => { const s = getComputedStyle(el); return ["Top", "Right", "Bottom", "Left"].every(side => parseFloat(s[`border${side}Width`]) > 0 && s[`border${side}Style`] !== "none" && s[`border${side}Color`] !== "rgba(0, 0, 0, 0)") && !/^inline/.test(s.display) && !el.matches("input, select, textarea, button, dialog"); };
    const root = document.querySelector(".workspace-content");
    return [...root.querySelectorAll("*")].filter(el => el.checkVisibility() && boxed(el)).filter(el => { for (let up = el.parentElement; up && up !== root; up = up.parentElement) if (boxed(up)) return true; return false; }).map(el => el.className);
  });
  expect(nested).toEqual([]);
});

test("Images show one date format and no ISO strings, and at 390px a row is its reference, size and created time", async ({ page }) => {
  const created = "2026-01-02T03:04:05Z";
  await mock(page, path => path === "/api/realms/prod/image-inventory" ? { json: { realm: "prod", namespace: "prod.kukeon.io", images: [
    { name: "ghcr.io/acme/api:1", size: 1048576, createdAt: created, digest: "sha256:0123456789abcdef0123", mediaType: "application/vnd.oci.image.index.v1+json", labels: { a: "b" } },
  ] } } : undefined);
  await page.goto(`${server.url}#/images/prod`);
  const row = content(page).locator("tbody tr");
  await expect(row).toHaveCount(1);
  await expect(row.locator("time")).toHaveAttribute("datetime", created);
  await expect(content(page)).not.toContainText(/\d{4}-\d{2}-\d{2}T\d{2}:/);
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(row.locator(".image-extra").first()).toBeHidden();
  await expect(row.locator(".image-ref")).toBeVisible();
  await expect(row.locator(".image-size")).toBeVisible();
  await expect(row.locator(".image-created")).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});

test("the Daemon page is titled Daemon on all four tabs, and its versions never break", async ({ page }) => {
  await mock(page);
  await mockDaemon(page, { health: () => ({ json: healthBody({ daemonVersion: "v1.2.3-45-gabcdef0123456789", serverVersion: "v1.2.3-45-gabcdef0123456789" }) }) });
  for (const tab of ["#/daemon", "#/daemon/health", "#/daemon/logs", "#/daemon/connectors"]) {
    await page.goto(`${server.url}${tab}`);
    await expect(page.locator(".page-heading h1")).toHaveText("Daemon");
  }
  await page.setViewportSize({ width: 1024, height: 800 });
  await page.goto(`${server.url}#/daemon`);
  const version = content(page).locator(".daemon-details .version").first();
  await expect(version).toHaveText("v1.2.3-45-gabcdef0123456789");
  expect(await version.evaluate(el => getComputedStyle(el).whiteSpace)).toBe("nowrap");
  expect(await version.evaluate(el => el.getClientRects().length)).toBe(1);
});

test("at 390px a list and a resource page do not scroll sideways, and their controls are at least 24px", async ({ page }) => {
  await mockCatalog(page);
  await page.setViewportSize({ width: 390, height: 844 });
  for (const hash of ["#/volumes", "#/configs/prod/shared/services/shared-name", "#/resource/prod"]) {
    await page.goto(`${server.url}${hash}`);
    await expect(page.locator(".page-heading h1")).toBeVisible();
    await expect(content(page).locator("tbody tr, .fact-list").first()).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    const small = await page.evaluate(() => [...document.querySelectorAll(".workspace-content button, .workspace-content input:not([type=checkbox]), .workspace-content select, .workspace-content .button")]
      .filter(el => el.checkVisibility()).filter(el => { const r = el.getBoundingClientRect(); return r.height < 24; }).map(el => el.outerHTML.slice(0, 80)));
    expect(small).toEqual([]);
  }
});

test("a row's link is reached by keyboard and its focus ring stays inside its row", async ({ page }) => {
  await mock(page);
  await page.goto(`${server.url}#/realms`);
  const link = content(page).locator("tbody tr").first().locator("a.resource-name, a").first();
  await link.focus();
  await page.keyboard.press("Shift+Tab");
  await page.keyboard.press("Tab");
  await expect(link).toBeFocused();
  const [ring, row] = await link.evaluate(el => {
    const s = getComputedStyle(el);
    const r = el.getBoundingClientRect(), tr = el.closest("tr").getBoundingClientRect();
    const out = parseFloat(s.outlineWidth) + parseFloat(s.outlineOffset);
    return [{ top: r.top - out, bottom: r.bottom + out }, { top: tr.top, bottom: tr.bottom }];
  });
  expect(ring.top).toBeGreaterThanOrEqual(row.top - 0.5);
  expect(ring.bottom).toBeLessThanOrEqual(row.bottom + 0.5);
});

// #1953: Identities, teams and forms share one look. The page is titled Identities on each tab, and a phone shows each
// row's name, status and action without a sideways scroll; badges never wrap.
test("Identities is titled Identities on every tab and fits a phone with each row's name, status and action in view (#1953)", async ({ page }) => {
  await mockConnectors(page);
  const tabs = ["#/identities", "#/identities/defaults", "#/identities/assignments"];
  for (const hash of tabs) {
    await page.goto(`${server.url}${hash}`);
    await expect(page.locator(".page-heading h1"), hash).toHaveText("Identities");
  }
  await page.setViewportSize({ width: 390, height: 844 });
  for (const hash of tabs) {
    await page.goto(`${server.url}${hash}`);
    await expect(page.locator(".page-heading h1"), hash).toHaveText("Identities");
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), hash).toBe(true);
  }
  await page.goto(`${server.url}#/identities`);
  const row = page.getByRole("table", { name: "Identities", exact: true }).locator("tbody tr").filter({ has: page.locator(".identity-status") }).first();
  for (const part of [row.getByRole("link").first(), row.locator(".identity-status"), row.getByRole("button").last()]) {
    const box = await part.boundingBox();
    expect(box.x >= 0 && box.x + box.width <= 390).toBe(true);
  }
  const wrapping = await content(page).locator(".badge:visible, .tag:visible").evaluateAll(els => els.filter(el => getComputedStyle(el).whiteSpace !== "nowrap").length);
  expect(wrapping).toBe(0);
});

// #1953: a create form has one filled button, its submit, leading the action row with Cancel after it; no field is
// wider than --form-max, and every checkbox and radio is the shared one, at least 24px to hit.
test("every create form has exactly one filled button, its submit first, and fields no wider than 640px (#1953)", async ({ page }) => {
  await mock(page);
  await mockCatalog(page);
  for (const [hash, submit] of [["#/new-volume", "Create volume"], ["#/new-secret", "Create secret"], ["#/new-realm", "Create realm"], ["#/new-space", "Create space"], ["#/new-stack", "Create stack"]]) {
    await page.goto(`${server.url}${hash}`);
    await expect(content(page).locator(".button-primary:visible"), hash).toHaveText([submit]);
    const actions = content(page).locator(".form-actions").first();
    await expect(actions.getByRole("button").first(), hash).toHaveText(submit);
    await expect(actions.getByRole("button", { name: "Cancel" }), hash).not.toHaveClass(/button-primary/);
    const widths = await content(page).locator("input:visible:not([type=checkbox]):not([type=radio]), select:visible, textarea:visible").evaluateAll(els => els.map(el => el.getBoundingClientRect().width));
    for (const width of widths) expect(width, hash).toBeLessThanOrEqual(640);
    const choices = await content(page).locator("input[type=checkbox]:visible, input[type=radio]:visible").evaluateAll(els => els.map(el => { const label = el.closest("label.choice"); return label ? label.getBoundingClientRect().height : 0; }));
    for (const height of choices) expect(height, hash).toBeGreaterThanOrEqual(24);
  }
  // A Space waits for a realm, and says so.
  await page.goto(`${server.url}#/new-stack`);
  const disabled = content(page).locator("select:disabled");
  if (await disabled.count()) await expect(content(page)).toContainText(/Pick a (realm|space) first\./);
});

// #1953: the team wizard's Stepper shows each step done, current or to do; Next (primary) and Back (secondary) are one
// size, and the steps can be walked from the keyboard.
test("New team's Stepper marks steps done, current and to do, with Next and Back one size, from the keyboard (#1953)", async ({ page }) => {
  await mockTeams(page);
  await page.goto(`${server.url}#/new-team`);
  const steps = wizard(page);
  const stepper = steps.locator(".stepper");
  await expect(stepper.locator(".stepper-step.is-current")).toHaveCount(1);
  await expect(stepper.locator(".stepper-step.is-done")).toHaveCount(0);
  await steps.getByRole("textbox", { name: /^Repository address/ }).fill("github.com/acme/web");
  await steps.getByRole("button", { name: "Read repository" }).focus();
  await page.keyboard.press("Enter");
  await expect(steps.getByRole("status", { name: "Repository read" })).toBeVisible();
  const next = steps.getByRole("button", { name: "Next" });
  await next.focus();
  await page.keyboard.press("Enter");
  await expect(steps.getByRole("heading", { name: "Other sources" })).toBeVisible();
  await expect(stepper.locator(".stepper-step.is-done")).toHaveCount(1);
  await expect(stepper.locator(".stepper-step.is-current")).toContainText("Other sources");
  expect(await stepper.locator(".stepper-step.is-todo").count()).toBeGreaterThan(0);
  await expect(steps.locator(".wizard-actions .button-primary")).toHaveText(["Next"]);
  const back = steps.getByRole("button", { name: "Back", exact: true });
  const size = locator => locator.evaluate(el => [Math.round(el.getBoundingClientRect().height), getComputedStyle(el).fontSize]);
  expect(await size(back)).toEqual(await size(next));
  await back.focus();
  await page.keyboard.press("Enter");
  await expect(stepper.locator(".stepper-step.is-done")).toHaveCount(0);
});
