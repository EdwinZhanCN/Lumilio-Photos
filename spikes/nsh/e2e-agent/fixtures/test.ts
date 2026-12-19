// The probe's base for the agent specs: Playwright's test, plus a workspace
// from provisionWorkspace for specs that use the shared fixture.
import { test as base, expect } from "playwright/test";
import { provisionWorkspace, type Workspace } from "../support/workspace";

export type { Workspace };
export const test = base.extend<{ workspace: Workspace }>({
  workspace: async ({}, use, testInfo) => {
    await use(await provisionWorkspace(Date.now() % 100000 * 10 + testInfo.retry));
  },
});
export { expect };
