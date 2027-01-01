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

/** Opens the app in front of a Server that gives these answers in turn, each last one from then on. */
async function start(refresh: StubResponse[], proof: StubResponse[] = [ROUTES["GET */api/v1/auth/csrf"]]) {
  const asked = { refresh: 0, proof: 0 };
  const next = (answers: StubResponse[], of: keyof typeof asked) => () => answers[Math.min(asked[of]++, answers.length - 1)];
  const network = { ...ROUTES, "GET */api/v1/auth/csrf": next(proof, "proof"), "POST */api/v1/auth/refresh": next(refresh, "refresh") };
  const options = { platform: "web" as const, width: 1280, height: 800, network };
  const app = await open("./App.tsx", { ...options, host: { handlers: { "locks.acquire": "1", "locks.release": null } } }).catch((error: { code?: string }) => {
    if (error.code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
    return open("./App.tsx", options);
  });
  return { app, asked };
}

test("a Server that is busy for a moment does not sign the user out", async () => {
  const { app, asked } = await start([{ status: 503, body: {} }, TOKEN], [{ status: 502, body: "" }, { body: { csrfToken: "p" } }]);
  await app.waitFor("text:No assets yet");
  expect(asked.refresh).toBe(2);
});

test("a refused sign-in is not asked about again", async () => {
  const { app, asked } = await start([{ status: 401, body: {} }]);
  await app.waitFor("text:Enter your username to continue.");
  expect(asked.refresh).toBe(1);
});

// The Server may have rotated the cookie, and the old one presented again ends every session of the user.
test("a refresh that failed on its way is not sent again", async () => {
  const { app, asked } = await start([{ status: 500, body: {} }, TOKEN]);
  await app.waitFor("text:Enter your username to continue.");
  expect(asked.refresh).toBe(1);
});

test("a Server that stays busy leaves the sign-in page", async () => {
  const { app, asked } = await start([{ status: 503, body: {} }]);
  await app.waitFor("text:Enter your username to continue.");
  expect(asked.refresh).toBe(3);
});
