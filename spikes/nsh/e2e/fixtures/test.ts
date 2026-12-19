// Stand-in for web/e2e/fixtures/test.ts: the frozen fixture provisions a
// workspace on the Compose stack; the probe's global setup seeded one admin.
import { test as base, expect } from "playwright/test";

export type Workspace = { username: string; password: string };

export const test = base.extend<{ workspace: Workspace }>({
  workspace: async ({}, use) => {
    await use({ username: process.env.PROBE_USERNAME!, password: process.env.PROBE_PASSWORD! });
  },
});

export { expect };
