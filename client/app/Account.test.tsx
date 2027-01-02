// Account settings against stubbed facts: the display name saves through the
// profile endpoint, Security shows the MFA state, and Change opens the
// password dialog, which leads to the password change, which signs out to the
// login screen.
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

test("the profile saves, Security shows MFA, and a password change signs out", async () => {
  const calls: string[] = [];
  let displayName = "";
  const me = () => ({ body: { user_id: 1, username: "admin", display_name: displayName, role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } });
  let signedIn = true;
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
      [`GET ${base}/api/v1/auth/csrf`]: () => (signedIn ? { body: { csrfToken: "p" } } : { status: 401, body: {} }),
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: me,
      [`POST ${base}/api/v1/auth/login/options`]: { body: { passkey: false, password: true } },
      [`POST ${base}/api/v1/auth/logout`]: () => {
        signedIn = false;
        return { status: 204, body: "" };
      },
      [`GET ${base}/api/v1/auth/mfa`]: { body: { totp_enabled: true, passkey_count: 0, recovery_codes_remaining: 8 } },
      [`PATCH ${base}/api/v1/users/me/profile`]: (request: { body?: string | null }) => {
        calls.push(`profile ${request.body}`);
        displayName = JSON.parse(request.body ?? "{}").display_name;
        return me();
      },
      [`PATCH ${base}/api/v1/users/me/password`]: (request: { body?: string | null }) => {
        if (!request.body?.includes("old-Password1")) return { status: 401, body: { type: "about:blank", title: "Unauthorized", status: 401, instance: `urn:lumilio:problem:${"0".repeat(32)}` } };
        calls.push(`password ${request.body}`);
        return { status: 204, body: "" };
      },
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
      [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [], total_visible: 0 } },
    },
  });
  await app.press("label:Settings");
  await app.waitFor("text:Security");
  await app.waitFor("text:8 recovery codes remaining");
  await app.waitFor("text:Not enrolled");
  await app.type("label:Display name", "Ana");
  await app.press("label:Save");
  await app.waitUntil(() => calls.length === 1);
  expect(calls[0]).toBe('profile {"display_name":"Ana","avatar_asset_id":""}');

  // web/'s PasswordDialog: Change opens it, and it leads to the change.
  await app.press("label:Change");
  await app.press("role:dialog >> label:Change password");
  // The dialog goes away first, then the page changes.
  await app.waitFor("label:Current password");
  await app.type("label:Current password", "old-Password");
  await app.type("label:New password", "new-password");
  await app.type("label:Confirm new password", "new-password");
  await app.press("label:Update password");
  await app.waitFor("text:Add an uppercase letter. Add a number.");
  expect(calls.length).toBe(1);
  await app.clear("label:New password");
  await app.type("label:New password", "New-Password-2");
  await app.clear("label:Confirm new password");
  await app.type("label:Confirm new password", "New-Password-3");
  await app.waitFor("text:Passwords must match exactly.");
  expect(app.enabled("label:Update password")).toBe(false);
  await app.clear("label:Confirm new password");
  await app.type("label:Confirm new password", "New-Password-2");
  await app.press("label:Update password");
  await app.waitFor("text:This is not your current password.");
  await app.type("label:Current password", "1");
  await app.press("label:Update password");
  await app.waitUntil(() => calls.length === 2);
  expect(calls[1]).toBe('password {"current_password":"old-Password1","new_password":"New-Password-2"}');
  await app.waitFor("label:Username");
});

test("Security shows two-factor on after it is turned on from the two-factor page", async () => {
  // The Shell keeps Settings mounted while /mfa shows; coming back reads the
  // Server's status again.
  let totp = false;
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } },
      [`GET ${base}/api/v1/auth/browser-capabilities`]: { body: { passkey_available: false } },
      [`GET ${base}/api/v1/auth/mfa`]: () => ({ body: { totp_enabled: totp, passkey_count: 0, recovery_codes_remaining: totp ? 2 : 0 } }),
      [`POST ${base}/api/v1/auth/security/verify`]: { body: { security_token: "s", expires_at: "" } },
      [`POST ${base}/api/v1/auth/mfa/totp/setup`]: { body: { secret: "ABC", otpauth_uri: "otpauth://totp/x?secret=ABC", setup_token: "st", account_name: "a", issuer: "i", expires_at: "" } },
      [`POST ${base}/api/v1/auth/mfa/totp/enable`]: () => {
        totp = true;
        return { body: { status: { totp_enabled: true }, session: { token: "t2", csrfToken: "c2" }, recovery_codes: ["aaaaa-bbbbb", "ccccc-ddddd"] } };
      },
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
      [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [], total_visible: 0 } },
    },
  });
  await app.press("label:Settings");
  await app.waitFor("text:Not configured yet. Secure your account with TOTP.");
  await app.waitFor("text:Disabled");
  await app.press("label:Manage >> nth=0");
  await app.press("role:dialog >> label:Enable TOTP");
  await app.waitFor("text:Confirm account security");
  await app.type("label:Current password", "secret");
  await app.press("label:Continue");
  await app.type("label:Enter the 6-digit code", "123456");
  await app.press("label:Enable TOTP");
  await app.waitFor("text:aaaaa-bbbbb");
  await app.press("label:I’ve saved my recovery codes somewhere safe");
  await app.press("label:Done");
  await app.waitFor("text:2 recovery codes remaining");
  await app.waitFor("text:Enabled");
  expect(app.texts()).not.toContain("Disabled");
});

test("About names the product and the Server's version, and links the licences", async () => {
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      [`GET ${base}/api/server`]: { body: { product: "lumilio-photos", product_version: "2.4.0", contract_version: "1.3", oldest_compatible_contract_version: "1.0" } },
      [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } },
      [`GET ${base}/api/v1/auth/mfa`]: { body: { totp_enabled: false, passkey_count: 0, recovery_codes_remaining: 0 } },
    },
  });
  await app.press("label:Settings");
  await app.press("label:About");
  await app.waitFor("text:2.4.0");
  await app.waitFor("label:View license");
  await app.waitFor("label:Open Repository");
});
