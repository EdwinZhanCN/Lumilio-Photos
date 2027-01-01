import { createHash, randomUUID } from "node:crypto";
import { test as base, expect } from "playwright/test";
import { provisionWorkspace, type Workspace } from "../support/workspace";

// Separate invocations against the same disposable stack must not reuse state.
const invocationIdentity = randomUUID();

const SHOWN_REQUESTS = 40;

/**
 * Every attempt gets its own admin user and repository. Including the test,
 * repeat and retry in the identity prevents a failed attempt from leaving
 * mutable server state that changes the result of the next attempt.
 */
export const test = base.extend<{ workspace: Workspace; evidence: void }>({
  // A failed attempt says in the run's own output what its page showed and what
  // the Server had answered it: the report with the trace is a download apart.
  evidence: [
    async ({ page }, use, testInfo) => {
      const started = Date.now();
      const seen: string[] = [];
      const note = (text: string) => seen.push(`${((Date.now() - started) / 1000).toFixed(2)}s ${text}`);
      const isAPI = (url: string) => new URL(url).pathname.startsWith("/api/");
      page.on("framenavigated", (frame) => {
        if (frame === page.mainFrame()) note(`at ${frame.url()}`);
      });
      page.on("request", (request) => {
        if (isAPI(request.url())) note(`${request.method()} ${new URL(request.url()).pathname}`);
      });
      page.on("response", (response) => {
        const { pathname } = new URL(response.url());
        if (isAPI(response.url())) note(`${response.status()} ${pathname}`);
      });
      page.on("requestfailed", (request) => {
        note(`failed ${new URL(request.url()).pathname} ${request.failure()?.errorText}`);
      });
      page.on("pageerror", (error) => note(`error ${error.message}`));
      await use();
      if (testInfo.status === testInfo.expectedStatus) return;
      const shown = await page
        .locator("body")
        .ariaSnapshot({ timeout: 5_000 })
        .catch((error: Error) => error.message);
      console.log(
        [`--- ${testInfo.title}`, ...seen.slice(-SHOWN_REQUESTS), `--- ${page.url()} shows`, shown, "---"].join("\n"),
      );
    },
    { auto: true },
  ],
  workspace: [
    async ({ browserName }, use, testInfo) => {
      const identity = [
        invocationIdentity,
        browserName,
        testInfo.testId,
        testInfo.repeatEachIndex,
        testInfo.retry,
      ].join(":");
      const attemptIndex = Number.parseInt(
        createHash("sha256").update(identity).digest("hex").slice(0, 10),
        16,
      );
      await use(await provisionWorkspace(attemptIndex));
    },
    { timeout: 120_000 },
  ],
});

export { expect };
export type { Workspace };
