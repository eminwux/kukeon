import { defineConfig } from "@playwright/test";
// Every test starts its own server on an ephemeral loopback port and mocks the
// API per page, so tests do not share state and can run side by side. CI runs
// four workers (one per runner CPU). A local run uses half the host's CPUs:
// each worker drives a Chromium and a kuke serve, and more workers than that
// only slow every test down. KUKE_WEB_WORKERS sets the count instead, as a
// number or a percentage of the CPUs (KUKE_WEB_WORKERS=1 runs one at a time).
// fullyParallel spreads the tests of one file over the workers: without it
// Playwright gives each file to a single worker, and browser.spec.mjs holds
// most of the suite.
const localWorkers = process.env.KUKE_WEB_WORKERS;
export default defineConfig({
  testDir: "./tests",
  timeout: 30000,
  fullyParallel: true,
  workers: process.env.CI ? 4 : localWorkers ? (localWorkers.endsWith("%") ? localWorkers : Number(localWorkers)) : "50%",
  use: { browserName: "chromium", trace: "retain-on-failure" },
});
