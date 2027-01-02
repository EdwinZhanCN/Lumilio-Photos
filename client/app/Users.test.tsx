// Users settings against stubbed facts: the directory opens a user whose role
// changes and saves; resetting access asks first, then shows the temporary
// password. The signed-in administrator cannot reset their own access.
import { expect, open, test } from "nsh/test";

const base = "*";
const locks = { handlers: { "locks.acquire": "1", "locks.release": null } };
type Options = NonNullable<Parameters<typeof open>[1]>;
async function openApp(options: Options) {
  try {
    return await open("./App.tsx", { ...options, host: locks });
  } catch (error) {
    if ((error as { code?: string }).code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
    return await open("./App.tsx", options);
  }
}
const person = (id: number, username: string, role: string) => ({
  user_id: id,
  username,
  display_name: "",
  role,
  is_active: true,
  permissions: [],
  created_at: "2025-01-01T00:00:00Z",
  updated_at: "",
});

test("a user's role saves, and resetting access shows a temporary password", async () => {
  const calls: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: { body: person(1, "admin", "admin") },
      [`GET ${base}/api/v1/auth/mfa`]: { body: { totp_enabled: false, passkey_count: 0, recovery_codes_remaining: 0 } },
      [`GET ${base}/api/v1/users*`]: { body: { users: [person(1, "admin", "admin"), person(2, "ben", "user")], total: 2 } },
      [`PATCH ${base}/api/v1/users/2`]: (request: { body?: string | null }) => {
        if (request.body?.includes('"username":"admin"')) return { status: 409, body: { type: "about:blank", title: "Conflict", status: 409, instance: `urn:lumilio:problem:${"0".repeat(32)}` } };
        calls.push(`update ${request.body}`);
        return { body: person(2, "ben", "admin") };
      },
      [`POST ${base}/api/v1/users/2/reset-access`]: () => {
        calls.push("reset");
        return { body: { temporary_password: "Temp-Pass-123", cleared_passkeys: true, cleared_totp: true } };
      },
    },
  });
  await app.press("label:Settings");
  await app.press("label:Users");
  await app.waitFor("text:ben");
  await app.press("label:ben");
  expect(app.enabled("label:Save user")).toBe(false);
  await app.press("label:Admin");
  // What is wrong with a new username is said on its field.
  await app.type("role:dialog >> label:Username", ".");
  await app.press("label:Save user");
  await app.waitFor("text:Dots, underscores and hyphens cannot be last or next to each other.");
  await app.clear("role:dialog >> label:Username");
  await app.type("role:dialog >> label:Username", "admin");
  await app.press("label:Save user");
  await app.waitFor("text:Someone already has this username.");
  expect(calls).toEqual([]);
  await app.clear("role:dialog >> label:Username");
  await app.type("role:dialog >> label:Username", "ben");
  await app.press("label:Save user");
  await app.waitUntil(() => calls.length === 1);
  expect(calls[0]).toBe('update {"username":"ben","display_name":"","avatar_asset_id":"","role":"admin","is_active":true}');

  await app.press("label:ben");
  await app.press("role:dialog >> label:Reset access");
  await app.waitFor("text:Generate a temporary password and clear every MFA factor for this user.");
  expect(calls).toEqual([calls[0]]);
  await app.press("label:Reset access for ben");
  await app.waitUntil(() => calls.includes("reset"));
  await app.waitFor("text:Temporary password");

  await app.press("role:dialog >> label:Cancel");
  await app.press("role:table >> label:admin");
  await app.waitFor("label:Save user");
  expect(app.count("role:dialog >> label:Reset access")).toBe(0);
});

test("the registration switch saves, and sign-in offers registration after signing out", async () => {
  const patches: string[] = [];
  let open = false;
  const settings = () => ({ body: { registration: { open } } });
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      [`GET ${base}/api/v1/setup/status`]: () => ({
        body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready", registration_open: open },
      }),
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`POST ${base}/api/v1/auth/logout`]: { body: {} },
      [`GET ${base}/api/v1/auth/me`]: { body: person(1, "admin", "admin") },
      [`GET ${base}/api/v1/auth/mfa`]: { body: { totp_enabled: false, passkey_count: 0, recovery_codes_remaining: 0 } },
      [`GET ${base}/api/v1/auth/browser-capabilities`]: { body: { passkey_available: false } },
      [`GET ${base}/api/v1/users*`]: { body: { users: [person(1, "admin", "admin")], total: 1 } },
      [`GET ${base}/api/v1/settings/system`]: settings,
      [`PATCH ${base}/api/v1/settings/system`]: (request: { body?: string | null }) => {
        patches.push(request.body ?? "");
        open = JSON.parse(request.body!).registration.open;
        return settings();
      },
    },
  });
  await app.press("label:Settings");
  await app.press("label:Users");
  await app.waitFor("role:switch");
  await app.waitUntil(() => app.enabled("role:switch"));
  await app.press("role:switch");
  await app.waitUntil(() => patches.length === 1);
  expect(patches).toEqual(['{"registration":{"open":true}}']);
  await app.press("label:admin >> nth=0");
  await app.press("label:Sign out");
  await app.waitFor("label:Create an account");
});
