// The sign-in a browser kept, at the app's start.
import { expect, open, test, type StubResponse } from "nsh/test";

const ROUTES = {
  "GET */api/v1/setup/status": { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
  "GET */api/v1/auth/browser-capabilities": { body: { insecure_transport: false, passkey_available: false } },
  "GET */api/v1/auth/csrf": { body: { csrfToken: "p" } },
  "GET */api/v1/auth/me": {
    body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" },
  },
  "GET */api/v1/auth/media-token": { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
  "GET */api/v1/health": { body: { status: "ok" } },
  "POST */api/v1/assets/list": { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
};
const TOKEN: StubResponse = { body: { token: "t", csrfToken: "c" } };

/** Opens the app in front of a Server that gives `answers` to a refresh, the last one from then on. */
async function start(answers: StubResponse[]) {
  let asked = 0;
  const network = { ...ROUTES, "POST */api/v1/auth/refresh": () => answers[Math.min(asked++, answers.length - 1)] };
  const options = { platform: "web" as const, width: 1280, height: 800, network };
  const app = await open("./App.tsx", { ...options, host: { handlers: { "locks.acquire": "1", "locks.release": null } } }).catch((error: { code?: string }) => {
    if (error.code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
    return open("./App.tsx", options);
  });
  return { app, asked: () => asked };
}

test("a Server that is busy for a moment does not sign the user out", async () => {
  const { app, asked } = await start([{ status: 503, body: {} }, { status: 502, body: "" }, TOKEN]);
  await app.waitFor("text:No assets yet");
  expect(asked()).toBe(3);
});

test("a refused sign-in is not asked about again", async () => {
  const { app, asked } = await start([{ status: 401, body: {} }]);
  await app.waitFor("text:Enter your username to continue.");
  expect(asked()).toBe(1);
});

test("a Server that stays away leaves the sign-in page", async () => {
  const { app, asked } = await start([{ status: 503, body: {} }]);
  await app.waitFor("text:Enter your username to continue.");
  expect(asked()).toBe(3);
});
