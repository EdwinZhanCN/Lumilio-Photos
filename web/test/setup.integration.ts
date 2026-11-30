import { afterAll, afterEach, beforeAll, vi } from "vite-plus/test";
import { cleanup } from "vitest-browser-react";
import { worker } from "./msw";
// Component tests render the real tokens: positioning, stacking and sizes are
// part of what they assert.
import "../src/styles/App.css";

// Integration tests run in real Chromium, so localStorage, CSS and browser APIs
// are the real implementations — no polyfills. vitest-browser-react cleans up
// rendered components on its own; this only resets state that persists within a
// browser context across tests in the same file, and the MSW handlers.

beforeAll(async () => {
  await worker.start({
    quiet: true,
    // Guard the API surface only: Vite still has to serve modules and assets, so
    // erroring on every unhandled request would break the page itself.
    onUnhandledRequest(request, print) {
      if (new URL(request.url).pathname.startsWith("/api/")) print.error();
    },
  });
});

afterEach(async () => {
  // Unmount first. A tree left mounted would watch its session storage being
  // cleared and its handlers reset, and start requests that land in the next test.
  await cleanup();
  worker.resetHandlers();
  localStorage.clear();
  sessionStorage.clear();
  vi.clearAllMocks();
});

afterAll(() => worker.stop());
