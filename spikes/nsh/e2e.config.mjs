// The frozen web/playwright.config.ts `use` block, pointed at the probe.
import { defineConfig } from "playwright/test";

export default defineConfig({
  testDir: process.env.E2E_DIR ?? "./e2e/specs",
  globalSetup: "./e2e/setup.mjs",
  workers: 1,
  reporter: "list",
  outputDir: "/tmp/lumilio-probe-e2e",
  use: {
    baseURL: process.env.LUMILIO_E2E_BASE_URL,
    browserName: "chromium",
    headless: true,
    locale: "en-US",
    testIdAttribute: "data-testid",
    screenshot: "only-on-failure",
  },
});
