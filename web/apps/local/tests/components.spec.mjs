import { expect, test } from "@playwright/test";
import { fileURLToPath } from "node:url";
import { createServer } from "vite";

// The shared components of @kukeon/ui (#1950), checked in the development-only gallery (dev/components.html)
// that the Vite dev server serves: each one renders at 390px without widening the page, shows a focus ring and
// has a hit target of at least 24px, 40px on a touch screen.
const components = ["Button", "Field", "Input", "Select", "Textarea", "Checkbox", "Radio", "Switch", "Tabs", "Segmented", "Stepper", "DataTable",
  "PageHeader", "Section", "FactList", "Notice", "CollectionState", "Badge", "Tag", "Dialog", "Menu", "Toolbar", "Toast", "Well", "Tile", "Pagination", "Meter", "Sparkline", "UsageMeter"];

let server, url;
test.beforeAll(async () => {
  // createServer sets NODE_ENV to development in this worker when it is unset. Put it back once the server has
  // resolved its config: mount.spec.mjs and extension.spec.mjs build the console with Vite in the same worker
  // processes, and a development build of React runs StrictMode's effects twice.
  const nodeEnv = process.env.NODE_ENV;
  server = await createServer({ root: fileURLToPath(new URL("..", import.meta.url)), configFile: fileURLToPath(new URL("../vite.config.ts", import.meta.url)), logLevel: "error", server: { host: "127.0.0.1", port: 0 } });
  if (nodeEnv === undefined) delete process.env.NODE_ENV; else process.env.NODE_ENV = nodeEnv;
  await server.listen();
  url = server.resolvedUrls.local[0];
});
test.afterAll(async () => { await server?.close(); });

async function openGallery(page, query = "") {
  await page.goto(`${url}dev/components.html${query}`);
  await expect(page.locator('[data-component="Pagination"]')).toBeVisible();
}

// The interactive elements of the gallery, without the in-page anchor links of examples.
const controls = 'button:not(:disabled), a[href], input:not(:disabled), select:not(:disabled), textarea:not(:disabled), [tabindex="0"]';

test("every component is in @kukeon/ui and renders at 390px without widening the page", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openGallery(page);
  for (const name of components) await expect(page.locator(`[data-component="${name}"]`), name).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
});

for (const [device, min] of [["a pointer", 24], ["a touch screen", 40]]) test(`every control is at least ${min}px on ${device} and shows a focus ring`, async ({ browser }) => {
  const context = await browser.newContext({ viewport: { width: 390, height: 844 }, ...min === 40 ? { hasTouch: true, isMobile: true } : {} });
  const page = await context.newPage();
  await openGallery(page);
  expect(await page.evaluate(() => matchMedia("(pointer: coarse)").matches)).toBe(min === 40);
  const small = await page.locator(controls).evaluateAll((elements, min) => elements
    // A checkbox or radio is hit through its label, which is the target.
    .map(element => [element, element.closest(".choice, .table-check") ?? element])
    .filter(([, target]) => target.getClientRects().length)
    .map(([element, target]) => ({ element, box: target.getBoundingClientRect() }))
    .filter(({ box }) => box.width < min - .5 || box.height < min - .5)
    .map(({ element, box }) => `${element.closest("[data-component]")?.dataset.component} ${element.outerHTML.slice(0, 80)} ${box.width}x${box.height}`), min);
  expect(small).toEqual([]);
  // Tab through every control: each shows an outline or a focus box-shadow ring.
  const count = await page.locator(controls).count();
  const unringed = [], reached = new Set();
  await page.locator("body").focus();
  for (let i = 0; i < count + 5; i++) {
    await page.keyboard.press("Tab");
    const ring = await page.evaluate(() => {
      const element = document.activeElement;
      if (!element || element === document.body) return null;
      const style = getComputedStyle(element);
      return { name: `${element.closest("[data-component]")?.dataset.component} ${element.outerHTML.slice(0, 60)}`, ring: style.outlineStyle !== "none" && parseFloat(style.outlineWidth) >= 2 || style.boxShadow !== "none" };
    });
    if (ring) reached.add(ring.name);
    if (ring && !ring.ring) unringed.push(ring.name);
  }
  expect(reached.size).toBeGreaterThan(40);
  expect(unringed).toEqual([]);
  await context.close();
});

test("an icon-only button has its label as its name and its tooltip", async ({ page }) => {
  await openGallery(page);
  const kill = page.getByRole("button", { name: "Kill cell api" });
  await expect(kill).toHaveAttribute("data-tooltip", "Kill cell api");
  await kill.focus();
  await page.keyboard.press("Shift+Tab");
  await page.keyboard.press("Tab");
  expect(await kill.evaluate(element => getComputedStyle(element, "::after").content)).toBe('"Kill cell api"');
});

// Warning and danger (#2031) too: the two usage tones differ by icon as well as by word and colour.
test("kill, delete and purge, and warning and danger, have distinct glyphs", async ({ page }) => {
  await openGallery(page);
  const glyphs = await page.locator('[data-component="Icon"] svg').evaluateAll(svgs => svgs.map(svg => svg.innerHTML));
  expect(glyphs).toHaveLength(5);
  expect(new Set(glyphs).size).toBe(5);
});

test("a scope path stays on one line, loses its left end when it is too long, and has the full path as its title", async ({ page }) => {
  await openGallery(page);
  const path = page.locator('[data-component="ScopePath"] .scope-path');
  await expect(path).toHaveAttribute("title", "kuke-system / a-very-long-space-name / a-very-long-stack-name");
  const box = await path.evaluate(element => {
    const range = document.createRange();
    range.selectNodeContents(element);
    const text = range.getBoundingClientRect(), own = element.getBoundingClientRect();
    return { lines: element.getClientRects().length, height: own.height, lineHeight: parseFloat(getComputedStyle(element).lineHeight) || parseFloat(getComputedStyle(element).fontSize) * 1.5, overflows: element.scrollWidth > element.clientWidth, textRight: text.right, ownRight: own.right, textLeft: text.left, ownLeft: own.left };
  });
  expect(box.overflows).toBe(true);
  expect(box.height).toBeLessThanOrEqual(box.lineHeight + 1);
  // The right end (the stack) stays in view; the left end (the realm) is cut.
  expect(box.textRight).toBeLessThanOrEqual(box.ownRight + 1);
  expect(box.textLeft).toBeLessThan(box.ownLeft);
  // In a stacked table at 390px the path shares the Scope label's line and fits the row.
  await page.setViewportSize({ width: 390, height: 844 });
  const cell = page.locator('[data-component="DataTable"] td[data-label="Scope"]').nth(1);
  const scope = cell.locator(".scope-path");
  expect(await scope.evaluate(element => element.scrollWidth > element.clientWidth)).toBe(true);
  expect((await cell.boundingBox()).height).toBeLessThanOrEqual(32);
});

for (const [device, touch] of [["a pointer", false], ["a touch screen", true]]) test(`a stacked DataTable cell grows to fit content that wraps on ${device}`, async ({ browser }) => {
  const context = await browser.newContext({ viewport: { width: 390, height: 844 }, ...touch ? { hasTouch: true, isMobile: true } : {} });
  const page = await context.newPage();
  await openGallery(page);
  const name = page.locator('[data-component="DataTable"] .resource-name', { hasText: "a-cell-name-long-enough-to-wrap" });
  // The name wraps onto more than one line.
  expect(await name.evaluate(element => element.getBoundingClientRect().height > parseFloat(getComputedStyle(element).lineHeight) * 1.5)).toBe(true);
  // No stacked cell, the wrapped name's or a 40px touch checkbox's, spills out of its box. Content is measured by
  // its margin box: a link's negative margin lets its hit target overlap the line on purpose.
  const spilled = await page.locator('[data-component="DataTable"] tbody td').evaluateAll(cells => cells.map(cell => {
    const bottoms = [...cell.querySelectorAll("*")].map(element => element.getBoundingClientRect().bottom + parseFloat(getComputedStyle(element).marginBottom));
    const range = document.createRange();
    for (const walker = document.createTreeWalker(cell, NodeFilter.SHOW_TEXT); walker.nextNode();) { range.selectNodeContents(walker.currentNode); bottoms.push(range.getBoundingClientRect().bottom); }
    const box = cell.getBoundingClientRect();
    return { cell: `${cell.dataset.label ?? cell.className} ${cell.textContent}`, over: Math.max(box.bottom, ...bottoms) - box.bottom };
  }).filter(({ over }) => over > .5).map(({ cell, over }) => `${cell} +${over}px`));
  expect(spilled).toEqual([]);
  await context.close();
});

test("a disclosure summary row is one size",async ({ page }) => {
  await openGallery(page);
  const sizes = await page.locator('[data-component="Disclosure"] summary, [data-component="Disclosure"] summary *').evaluateAll(elements => [...new Set(elements.filter(element => element.textContent.trim()).map(element => getComputedStyle(element).fontSize))]);
  expect(sizes).toEqual(["13px"]);
});

// #2029 E: the control is named by its title and described by its digest and badge, not one run-on string.
test("a disclosure's accessible name is its title, with the digest and badge as its description", async ({ page }) => {
  await openGallery(page);
  const summary = page.locator('[data-component="Disclosure"] summary');
  await expect(summary).toHaveAccessibleName("Network");
  await expect(summary).toHaveAccessibleDescription("10.88.0.4, 2 ports Stale");
  // The same in Chromium's own accessibility tree, which is what a screen reader reads.
  const cdp = await page.context().newCDPSession(page);
  const { nodes } = await cdp.send("Accessibility.getFullAXTree");
  const node = nodes.find(item => item.name?.value === "Network" && item.description?.value?.includes("10.88.0.4"));
  expect(node, "no accessibility node named Network described by its digest").toBeTruthy();
  expect(node.description.value).toBe("10.88.0.4, 2 ports Stale");
  expect(nodes.some(item => item.name?.value?.startsWith("Network10.88"))).toBe(false);
});

test("a Menu opens with its button, moves with the arrow keys and closes on Escape back to its button", async ({ page }) => {
  await openGallery(page);
  const trigger = page.locator('[data-component="Menu"]').getByRole("button", { name: "Cell menu" });
  await trigger.click();
  await expect(trigger).toHaveAttribute("aria-expanded", "true");
  await expect(page.getByRole("menuitem", { name: "Attach" })).toBeFocused();
  await page.keyboard.press("ArrowDown");
  await expect(page.getByRole("menuitem", { name: "Delete" })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("menu")).toHaveCount(0);
  await expect(trigger).toBeFocused();
});

test("a Dialog is modal, named by its title, and closes on Escape", async ({ page }) => {
  await openGallery(page);
  await page.locator('[data-component="Dialog"]').getByRole("button", { name: "Delete…" }).click();
  const dialog = page.getByRole("dialog", { name: "Delete cell api?" });
  await expect(dialog).toBeVisible();
  expect(await dialog.evaluate(element => element.matches(":modal"))).toBe(true);
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
});

test("a Field's control is labelled, described by its hint and error, and marked invalid and required", async ({ page }) => {
  await openGallery(page);
  const name = page.getByRole("textbox", { name: /^Name/ });
  await expect(name).toHaveAttribute("required", "");
  await expect(name).toHaveAccessibleDescription("Lowercase letters, digits and dashes.");
  const port = page.getByRole("textbox", { name: "Port" });
  await expect(port).toHaveAttribute("aria-invalid", "true");
  await expect(port).toHaveAccessibleDescription("Enter a port between 1 and 65535.");
});

test("the gallery takes the test palette like the console", async ({ page }) => {
  await openGallery(page, "?palette=debug");
  await expect.poll(() => page.evaluate(() => getComputedStyle(document.body).backgroundColor)).toBe("rgb(255, 0, 255)");
});

// The usage meter row (#2030): one component in three sizes and three tones. Each tone carries its icon and word, a
// limit draws a role="meter" with its value text, no ratio draws no bar, and a stale fact dims its bar.
test("the usage meter row renders every size and tone", async ({ page }) => {
  await openGallery(page);
  const example = page.locator('[data-component="UsageMeter"]');
  for (const [size, count] of [["usage-row", 6], ["usage-fact", 5], ["usage-strip-item", 3]]) await expect(example.locator(`.${size}`), size).toHaveCount(count);
  for (const size of ["usage-row", "usage-fact", "usage-strip-item"]) {
    const items = example.locator(`.${size}`);
    await expect(items.nth(0).getByRole("meter")).toHaveAttribute("aria-valuetext", /30%$/);
    await expect(items.nth(0).locator(".meter-state")).toHaveCount(0);
    await expect(items.nth(1).locator(".meter-state")).toHaveText("Near limit");
    await expect(items.nth(2).locator(".meter-state")).toHaveText("At limit");
  }
  // The Cgroup row (#2031): the state's word beside the name, the amounts under it, the percentage alone at the end;
  // warning and danger each with an icon of its own.
  const rows = example.locator(".usage-row");
  await expect(rows.nth(1).locator(".usage-name")).toHaveText("CPUNear limit");
  await expect(rows.nth(1).locator(".usage-amounts")).toHaveText("1.6 of 2 CPU");
  await expect(rows.nth(1).locator(".usage-figure")).toHaveText("80%");
  const glyph = row => row.locator(".meter-state svg").innerHTML();
  expect(await glyph(rows.nth(1))).not.toBe(await glyph(rows.nth(2)));
  await expect(rows.nth(3).getByRole("meter")).toHaveCount(0);
  await expect(rows.nth(3).locator(".usage-amounts")).toHaveText("No limit · peak 16.9 GiB");
  await expect(rows.nth(3).locator(".usage-figure")).toHaveText("2.64 GiB");
  // Measuring: the empty track, no value; unreadable: the label under the name and no figure.
  await expect(rows.nth(4).locator(".meter.is-empty")).toHaveCount(1);
  await expect(rows.nth(4).locator(".usage-figure")).toHaveText("Measuring…");
  await expect(rows.nth(5).locator(".usage-amounts")).toHaveText("Unreadable");
  // A trend below its minimum keeps its slot and draws nothing; every trend wears the accent colour.
  await expect(rows.nth(3).locator(".sparkline")).toHaveCount(1);
  await expect(rows.nth(3).locator(".sparkline polyline")).toHaveCount(0);
  await expect(rows.nth(0).locator(".sparkline polyline")).toHaveCount(1);
  await expect(page.locator('[data-component="Sparkline"] .sparkline').nth(3).locator("polyline")).toHaveCount(0);
  await expect(example.locator(".sparkline[class*='tone-']")).toHaveCount(0);
  await expect(example.locator(".usage-fact").nth(3)).toContainText("No limit · peak 16.9 GiB");
  await expect(example.locator(".usage-strip-item").first().getByRole("meter")).toHaveAccessibleName("Memory, all realms");
  const stale = example.locator(".usage-fact.is-stale");
  expect(Number(await stale.locator(".meter").evaluate(element => getComputedStyle(element).opacity))).toBeLessThan(1);
});
