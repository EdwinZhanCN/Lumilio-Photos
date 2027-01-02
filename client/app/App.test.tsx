import { expect, open, test } from "nsh/test";

// Any origin: headless runs use localhost, --target web the test page's own.
const base = "*";
// What host/host.js answers on the web: Web Locks around the refresh.
const locks = { handlers: { "locks.acquire": "1", "locks.release": null } };
type Options = NonNullable<Parameters<typeof open>[1]>;

/** Opens the app with the lock host played headless; on --target web the real host.js serves the locks. */
async function openApp(options: Options) {
  try {
    return { app: await open("./App.tsx", { ...options, host: locks }), headless: true };
  } catch (error) {
    if ((error as { code?: string }).code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
    return { app: await open("./App.tsx", options), headless: false };
  }
}

const me = { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } };
const noPasskey = { body: { passkey: false, password: true } };
const initialized = { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } };
const loginNetwork = {
  [`GET ${base}/api/v1/auth/browser-capabilities`]: { body: { insecure_transport: true, passkey_available: false } },
  [`GET ${base}/api/v1/setup/status`]: initialized,
  [`GET ${base}/api/v1/auth/csrf`]: { status: 401, body: {} },
  [`POST ${base}/api/v1/auth/login/options`]: noPasskey,
  [`GET ${base}/api/v1/auth/me`]: me,
  [`POST ${base}/api/v1/auth/login`]: (request: { body?: string | null }) => {
    const body = JSON.parse(request.body ?? "{}");
    return body.username === "admin" && body.password === "secret"
      ? { body: { token: "t", csrfToken: "c", requires_mfa: false, requires_password_change: false } }
      : {
          status: 401,
          headers: { "content-type": "application/problem+json" },
          body: { type: "https://lumilio.org/problems/auth/invalid-credentials", status: 401, instance: "urn:lumilio:problem:" + "0".repeat(32) },
        };
  },
};

async function signIn(password: string) {
  const { app } = await openApp({ platform: "web", width: 1280, height: 800, network: loginNetwork });
  await app.waitFor("text:Enter your username to continue.");
  await app.waitFor("text:This network connection is not encrypted.");
  await app.waitFor("label:Username");
  await app.type("label:Username", "admin");
  await app.press("label:Continue");
  await app.type("label:Password", password);
  await app.press("label:Sign in");
  return app;
}

test("a wrong password shows the localized error and stays on the form", async () => {
  const app = await signIn("wrong");
  await app.waitFor("text:The username or password is incorrect.");
  expect(app.texts()).not.toContain("Assets");
});

test("the two-step form signs in and shows the main navigation", async () => {
  const app = await signIn("secret");
  await app.waitFor("label:Main");
  expect(app.texts()).toContain("Assets");
});

test("a restored cookie session opens the shell, under the host lock", async () => {
  const { app, headless } = await openApp({
    platform: "web",
    width: 1280,
    height: 800,
    network: {
      [`GET ${base}/api/v1/setup/status`]: initialized,
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/login/options`]: noPasskey,
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: me,
    },
  });
  await app.waitFor("label:Main");
  expect(app.texts()).toContain("Assets");
  if (headless) expect(app.host.calls().map((call) => call.name)).toEqual(["locks.acquire", "locks.release"]);
});

test("without lock handlers the restore still works", async () => {
  const app = await open("./App.tsx", {
    platform: "web",
    width: 1280,
    height: 800,
    network: {
      [`GET ${base}/api/v1/setup/status`]: initialized,
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/login/options`]: noPasskey,
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: me,
    },
  });
  await app.waitFor("label:Main");
});

test("saved preferences apply before the first screen", async () => {
  const signedOut = {
    [`GET ${base}/api/v1/setup/status`]: initialized,
    [`GET ${base}/api/v1/auth/csrf`]: { status: 401, body: {} },
    [`POST ${base}/api/v1/auth/login/options`]: noPasskey,
  };
  const zh = await open("./App.tsx", { platform: "web", network: signedOut, storage: { "pref:language": JSON.stringify("zh") } });
  await zh.waitFor("text:登录流明集");
  const dark = await open("./App.tsx", {
    platform: "web",
    network: signedOut,
    colorScheme: "light",
    storage: { "pref:theme": JSON.stringify({ followSystem: false, mode: "dark" }) },
  });
  const light = await open("./App.tsx", { platform: "web", network: signedOut, colorScheme: "light" });
  await dark.waitFor("label:Username");
  await light.waitFor("label:Username");
  expect(dark.spanStyle("text:Sign in to Lumilio Photos").color).not.toBe(light.spanStyle("text:Sign in to Lumilio Photos").color);
});

test("the sidebar navigates to its destinations", async () => {
  const app = await open("./App.tsx", {
    platform: "web",
    width: 1280,
    height: 800,
    network: {
      [`GET ${base}/api/v1/setup/status`]: initialized,
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/login/options`]: noPasskey,
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: me,
      [`GET ${base}/api/v1/people*`]: { body: { people: [] } },
    },
  });
  await app.waitFor("label:Main");
  await app.press("label:People");
  await app.waitFor("text:No people yet");
  // /settings opens the Settings area at Account (web/'s SettingsIndexRedirect).
  await app.press("label:Settings");
  // The rail's group labels are drawn uppercase, as web/'s text-label.
  await app.waitFor("text:PERSONAL");
  // An admin sees the admin-only entries, Subjects among them.
  expect(app.texts()).toContain("Subjects");
  expect(app.texts()).toContain("Storage");
});

test("a TOTP account signs in with the code, submitted on the sixth digit", async () => {
  const verified: string[] = [];
  const app = await open("./App.tsx", {
    platform: "web",
    width: 1280,
    height: 800,
    network: {
      [`GET ${base}/api/v1/setup/status`]: initialized,
      [`GET ${base}/api/v1/auth/csrf`]: { status: 401, body: {} },
      [`POST ${base}/api/v1/auth/login/options`]: noPasskey,
      [`GET ${base}/api/v1/auth/me`]: me,
      [`POST ${base}/api/v1/auth/login`]: { body: { requires_mfa: true, mfa_token: "m", mfa_methods: ["totp", "recovery_code"], requires_password_change: false } },
      [`POST ${base}/api/v1/auth/mfa/verify`]: (request: { body?: string | null }) => {
        verified.push(request.body ?? "");
        return { body: { token: "t", csrfToken: "c", requires_mfa: false, requires_password_change: false } };
      },
    },
  });
  await app.waitFor("label:Username");
  await app.type("label:Username", "admin");
  await app.press("label:Continue");
  await app.type("label:Password", "secret");
  await app.press("label:Sign in");
  await app.waitFor("text:Two-factor authentication");
  await app.type("label:Authenticator code", "123456");
  await app.waitFor("label:Main");
  expect(JSON.parse(verified[0])).toEqual({ mfa_token: "m", code: "123456", method: "totp" });
});

test("the account menu signs out and returns to the login form", async () => {
  const calls: string[] = [];
  const app = await open("./App.tsx", {
    platform: "web",
    width: 1280,
    height: 800,
    network: {
      [`GET ${base}/api/v1/setup/status`]: { body: { ...initialized.body, registration_open: true } },
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/login/options`]: noPasskey,
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: me,
      [`POST ${base}/api/v1/auth/logout`]: () => {
        calls.push("logout");
        return { status: 204, body: "" };
      },
    },
  });
  await app.waitFor("label:admin");
  await app.press("label:admin");
  await app.press("label:Sign out");
  await app.waitFor("label:Username");
  expect(calls).toEqual(["logout"]);
  // Somebody else may make an account of their own from there.
  await app.press("label:Create an account");
  await app.waitFor("text:Create your username and password first, then secure the account.");
});

test("Appearance switches the language and keeps the choice", async () => {
  const app = await open("./App.tsx", {
    platform: "web",
    width: 1280,
    height: 900,
    network: {
      [`GET ${base}/api/v1/setup/status`]: initialized,
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/login/options`]: noPasskey,
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: me,
    },
  });
  await app.waitFor("label:admin");
  await app.press("label:admin");
  await app.press("label:Appearance");
  await app.waitFor("label:Language");
  await app.press("label:中文");
  await app.waitFor("label:设置");
  expect(app.storage()["pref:language"]).toBe(JSON.stringify("zh"));
});

test("Appearance switches between Lumi and Light Table and keeps the choice", async () => {
  const network = {
    [`GET ${base}/api/v1/setup/status`]: initialized,
    [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
    [`POST ${base}/api/v1/auth/login/options`]: noPasskey,
    [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
    [`GET ${base}/api/v1/auth/me`]: me,
  };
  const app = await open("./App.tsx", { platform: "web", width: 1280, height: 900, network });
  await app.waitFor("label:admin");
  await app.press("label:admin");
  await app.press("label:Appearance");
  await app.waitFor("label:Light Table");
  await app.press("label:Light Table");
  expect(app.storage()["pref:look"]).toBe(JSON.stringify("light-table"));
  await app.press("label:Lumi");
  expect(app.storage()["pref:look"]).toBe(JSON.stringify("lumi"));
});

test("a fresh install opens first-run setup and walks to the library", async () => {
  const calls: string[] = [];
  const log = (name: string, body: unknown) => () => {
    calls.push(name);
    return { body };
  };
  const app = await open("./App.tsx", {
    platform: "web",
    width: 1280,
    height: 900,
    network: {
      // Fresh until the wizard has run; then initialized.
      [`GET ${base}/api/v1/setup/status`]: () => ({ body: calls.includes("enable") ? initialized.body : { admin_initialized: false } }),
      [`GET ${base}/api/v1/auth/csrf`]: { status: 401, body: {} },
      [`POST ${base}/api/v1/auth/login/options`]: noPasskey,
      [`GET ${base}/api/v1/auth/me`]: me,
      [`POST ${base}/api/v1/auth/register/start`]: log("register", { token: "t", csrfToken: "c", requires_mfa: false, requires_password_change: false }),
      [`POST ${base}/api/v1/auth/security/verify`]: log("verify", { security_token: "s", expires_at: "" }),
      [`POST ${base}/api/v1/auth/mfa/totp/setup`]: log("totpSetup", { secret: "ABC", otpauth_uri: "otpauth://totp/x?secret=ABC", setup_token: "st", account_name: "a", issuer: "i", expires_at: "" }),
      [`GET ${base}/api/v1/setup/primary-target`]: {
        body: {
          default_storage: { state: "ready", path: "/data", registered: true },
          native_host: false,
          setup_complete: false,
          target: { state: "creatable", actions: ["create"], assessment: { risks: [], can_create: true, token: "tok" } },
        },
      },
      [`GET ${base}/api/v1/auth/browser-capabilities`]: { body: { passkey_available: false } },
      [`POST ${base}/api/v1/setup/primary-repository`]: log("primary", { repository: { id: "r" } }),
      [`POST ${base}/api/v1/auth/mfa/totp/enable`]: log("enable", { status: { totp_enabled: true }, session: { token: "t2", csrfToken: "c2" }, recovery_codes: ["aaaaa-bbbbb", "ccccc-ddddd"] }),
    },
  });
  await app.waitFor("text:Create the administrator");
  await app.type("label:Admin username", "admin");
  await app.type("label:Password", "Lumilio-Setup!");
  await app.type("label:Confirm password", "Lumilio-Setup!");
  await app.press("label:Create admin & continue");
  await app.waitFor("text:Add a number.");
  expect(calls).toEqual([]);
  await app.type("label:Password", "2026");
  await app.waitFor("text:Passwords must match exactly.");
  await app.type("label:Confirm password", "2026");
  await app.press("label:Create admin & continue");
  await app.press("label:Create Primary Repository");
  await app.type("label:Enter the 6-digit code", "123456");
  await app.press("label:Verify & enable");
  await app.waitFor("text:aaaaa-bbbbb");
  await app.press("label:I’ve saved my recovery codes somewhere safe");
  await app.press("label:Continue");
  await app.press("label:Open Lumilio Photos");
  await app.waitFor("label:Main");
  expect(calls).toEqual(["register", "verify", "totpSetup", "primary", "enable"]);
});

test("a required password change is completed before the library opens", async () => {
  const completed: string[] = [];
  const app = await open("./App.tsx", {
    platform: "web",
    width: 1280,
    height: 800,
    network: {
      [`GET ${base}/api/v1/setup/status`]: initialized,
      [`GET ${base}/api/v1/auth/csrf`]: { status: 401, body: {} },
      [`POST ${base}/api/v1/auth/login/options`]: noPasskey,
      [`GET ${base}/api/v1/auth/me`]: me,
      [`POST ${base}/api/v1/auth/login`]: { body: { requires_mfa: false, requires_password_change: true, password_change_token: "pct" } },
      [`POST ${base}/api/v1/auth/password-change/complete`]: (request: { body?: string | null }) => {
        completed.push(request.body ?? "");
        return { body: { token: "t", csrfToken: "c", requires_mfa: false, requires_password_change: false } };
      },
    },
  });
  await app.waitFor("label:Username");
  await app.type("label:Username", "admin");
  await app.press("label:Continue");
  await app.type("label:Password", "temporary");
  await app.press("label:Sign in");
  await app.waitFor("text:Choose a new password");
  await app.type("label:New password", "lumilio-new");
  await app.type("label:Confirm new password", "lumilio-new");
  await app.press("label:Set password and continue");
  await app.waitFor("text:Add an uppercase letter. Add a number.");
  expect(completed).toEqual([]);
  await app.clear("label:New password");
  await app.clear("label:Confirm new password");
  await app.type("label:New password", "Lumilio-New-2026!");
  await app.type("label:Confirm new password", "Lumilio-New-2026!");
  await app.press("label:Set password and continue");
  await app.waitFor("label:Main");
  expect(JSON.parse(completed[0])).toEqual({ password_change_token: "pct", new_password: "Lumilio-New-2026!" });
});

test("an exhausted session returns to the login form with the notice", async () => {
  let refreshes = 0;
  const app = await open("./App.tsx", {
    platform: "web",
    width: 1280,
    height: 800,
    network: {
      [`GET ${base}/api/v1/setup/status`]: initialized,
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/login/options`]: noPasskey,
      // The restore succeeds; the next refresh is refused (revoked elsewhere).
      [`POST ${base}/api/v1/auth/refresh`]: () => (++refreshes === 1 ? { body: { token: "t", csrfToken: "c" } } : { status: 401, body: {} }),
      [`GET ${base}/api/v1/auth/me`]: { status: 401, body: {} },
    },
  });
  await app.waitFor("text:Your session expired. Sign in again.");
  await app.waitFor("label:Username");
});

test("an account with a passkey is offered passkey sign-in, with password as the fallback", async () => {
  const app = await open("./App.tsx", {
    platform: "web",
    width: 1280,
    height: 800,
    network: {
      [`GET ${base}/api/v1/setup/status`]: initialized,
      [`GET ${base}/api/v1/auth/csrf`]: { status: 401, body: {} },
      [`POST ${base}/api/v1/auth/login/options`]: { body: { passkey: true, password: true } },
      [`GET ${base}/api/v1/auth/browser-capabilities`]: { body: { passkey_available: true } },
    },
  });
  await app.waitFor("label:Username");
  await app.type("label:Username", "admin");
  await app.press("label:Continue");
  await app.waitFor("label:Sign in with a passkey");
  await app.waitFor("text:Continue as admin with a passkey.");
  await app.press("label:Use password instead");
  await app.waitFor("label:Password");
});

const signedIn = {
  [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
  [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
  [`GET ${base}/api/v1/auth/me`]: me,
};
const defaultStorage = { state: "ready", path: "/data/storage", registered: true };

test("a signed-in install without a Primary Repository stays behind the gate until one is created", async () => {
  const created: string[] = [];
  const app = await open("./App.tsx", {
    platform: "web",
    width: 1280,
    height: 1000,
    network: {
      ...signedIn,
      [`GET ${base}/api/v1/setup/status`]: () => ({ body: { admin_initialized: true, primary_repository_initialized: created.length > 0, runtime_state: "ready" } }),
      [`GET ${base}/api/v1/setup/primary-target`]: {
        body: {
          default_storage: defaultStorage,
          native_host: false,
          setup_complete: false,
          target: { state: "creatable", actions: ["create"], assessment: { risks: ["removable_storage"], can_create: true, token: "tok" } },
        },
      },
      [`POST ${base}/api/v1/setup/primary-repository`]: (request: { body?: string | null }) => {
        created.push(request.body ?? "");
        return { body: {} };
      },
    },
  });
  await app.waitFor("text:Set up the Primary Repository");
  await app.waitFor("text:/data.storage/");
  // A reported risk must be acknowledged before the create button works.
  expect(await app.enabled("label:Create Primary Repository")).toBe(false);
  await app.press("label:Acknowledge storage risks");
  await app.press("label:Single folder");
  await app.press("label:Create Primary Repository");
  await app.waitFor("label:Main");
  expect(JSON.parse(created[0])).toEqual({ name: "Primary Storage", storage_strategy: "flat", assessment_token: "tok", acknowledged_risks: ["removable_storage"] });
});

test("the gate offers to adopt a Primary Repository already in the folder", async () => {
  const adopted: string[] = [];
  const app = await open("./App.tsx", {
    platform: "web",
    width: 1280,
    height: 1000,
    network: {
      ...signedIn,
      [`GET ${base}/api/v1/setup/status`]: () => ({ body: { admin_initialized: true, primary_repository_initialized: adopted.length > 0, runtime_state: "ready" } }),
      [`GET ${base}/api/v1/setup/primary-target`]: {
        body: {
          default_storage: defaultStorage,
          native_host: false,
          setup_complete: false,
          target: {
            state: "adoptable",
            actions: ["adopt", "fresh_elsewhere"],
            assessment: { risks: [], can_create: false, token: "tok" },
            existing: { repository_id: "repo-1", name: "Family" },
            recovery: { trash_files: 1, trash_bytes: 2048, studio_records: 2, asset_sidecar_files: 3, staging_files: 0, unknown_files: 0, derived_files: 0, log_files: 0, receipts: 0 },
          },
        },
      },
      [`POST ${base}/api/v1/setup/primary-repository/adopt`]: (request: { body?: string | null }) => {
        adopted.push(request.body ?? "");
        return { body: {} };
      },
    },
  });
  await app.waitFor("text:A Primary Repository is already here");
  await app.waitFor("text:repo-1");
  await app.waitFor("text:1 files (2 KB)");
  await app.press("label:Adopt Primary Repository");
  await app.waitFor("label:Main");
  expect(JSON.parse(adopted[0])).toEqual({ expected_repository_id: "repo-1", assessment_token: "tok" });
});

test("a degraded install stays usable under the storage recovery banner", async () => {
  const app = await open("./App.tsx", {
    platform: "web",
    width: 1280,
    height: 900,
    network: {
      ...signedIn,
      [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "degraded" } },
    },
  });
  await app.waitFor("role:alert >> text:Storage recovery is required");
  await app.waitFor("label:Main");
  await app.waitFor("label:Check Again");
});

test("sign-in offers no registration while it is closed", async () => {
  const { app } = await openApp({ platform: "web", width: 1280, height: 900, network: loginNetwork });
  await app.waitFor("text:Enter your username to continue.");
  expect(app.count("label:Create an account")).toBe(0);
});

test("Create an account registers from the sign-in screen, offers TOTP, and opens the library when skipped", async () => {
  const calls: string[] = [];
  const log = (name: string, body: unknown) => (request: { body?: string | null }) => {
    calls.push(`${name} ${request.body ?? ""}`);
    return { body };
  };
  const { app } = await openApp({
    platform: "web",
    width: 1280,
    height: 900,
    network: {
      ...loginNetwork,
      [`GET ${base}/api/v1/setup/status`]: { body: { ...initialized.body, registration_open: true } },
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
      [`POST ${base}/api/v1/auth/register/start`]: log("register", { token: "t", csrfToken: "c", requires_mfa: false, requires_password_change: false }),
      [`POST ${base}/api/v1/auth/security/verify`]: log("verify", { security_token: "s", expires_at: "" }),
      [`POST ${base}/api/v1/auth/mfa/totp/setup`]: log("totpSetup", { secret: "ABC", otpauth_uri: "otpauth://totp/x?secret=ABC", setup_token: "st", account_name: "a", issuer: "i", expires_at: "" }),
      [`GET ${base}/api/v1/auth/browser-capabilities`]: { body: { passkey_available: false } },
    },
  });
  await app.waitFor("text:New to Lumilio Photos?");
  await app.press("label:Create an account");
  await app.waitFor("text:Create your username and password first, then secure the account.");
  // web/ labels it "Admin username" here too (one key with first-run setup).
  await app.type("label:Admin username", "Ana");
  await app.type("label:Password", "Correct horse 1");
  await app.type("label:Confirm password", "Correct horse 2");
  await app.press("label:Continue");
  await app.waitFor("text:Passwords must match exactly.");
  expect(calls).toEqual([]);
  await app.clear("label:Confirm password");
  await app.type("label:Confirm password", "Correct horse 1");
  await app.press("label:Continue");
  await app.waitFor("text:Add your authenticator");
  expect(JSON.parse(calls[0].slice("register ".length))).toEqual({ username: "ana", password: "Correct horse 1" });
  expect(calls.map((call) => call.split(" ")[0])).toEqual(["register", "verify", "totpSetup"]);
  await app.press("label:Skip for now");
  await app.waitFor("label:Main");
});

test("registration says what is wrong with the username and the password, and whose the username is", async () => {
  const calls: string[] = [];
  const { app } = await openApp({
    platform: "web",
    width: 1280,
    height: 900,
    network: {
      ...loginNetwork,
      [`GET ${base}/api/v1/setup/status`]: { body: { ...initialized.body, registration_open: true } },
      [`POST ${base}/api/v1/auth/register/start`]: (request: { body?: string | null }) => {
        calls.push(JSON.parse(request.body ?? "{}").username);
        return { status: 409, body: { type: "about:blank", title: "Conflict", status: 409, instance: "urn:lumilio:problem:00000000000000000000000000000000" } };
      },
    },
  });
  await app.waitFor("text:New to Lumilio Photos?");
  await app.press("label:Create an account");
  await app.type("label:Admin username", "ana.");
  await app.type("label:Password", "horse");
  await app.type("label:Confirm password", "horse");
  // Nothing is wrong before it is submitted.
  expect(app.texts().join(" ")).not.toContain("Use at least 10 characters.");
  await app.press("label:Continue");
  await app.waitFor("text:Use at least 10 characters. Add an uppercase letter. Add a number.");
  await app.waitFor("text:Dots, underscores and hyphens cannot be last or next to each other.");
  expect(calls).toEqual([]);
  // Each reason goes as it is put right.
  await app.clear("label:Password");
  await app.type("label:Password", "Correct horse");
  await app.waitFor("text:Add a number.");
  await app.type("label:Password", " 1");
  await app.waitUntil(() => !app.shows("text:Add a number."));
  await app.type("label:Admin username", "b");
  await app.clear("label:Confirm password");
  await app.type("label:Confirm password", "Correct horse 1");
  await app.press("label:Continue");
  await app.waitFor("text:This username is already in use. If it is yours, sign in instead.");
  await app.type("label:Admin username", "c");
  await app.waitUntil(() => !app.texts().join(" ").includes("already in use"));
  expect(calls).toEqual(["ana.b"]);
});

test("signing out is not told as an expired session, on the way to registration or from an earlier one", async () => {
  const expired = "text:Your session expired. Sign in again.";
  let inside = true;
  let refused = 0;
  // Answers while signed in; afterwards every request is refused, as the Server does.
  const member = (answer: object) => () => {
    if (inside) return answer;
    refused++;
    return { status: 401, body: { type: "https://lumilio.org/problems/auth/session-expired", title: "Unauthorized", status: 401, instance: "urn:lumilio:problem:1" } };
  };
  const signOut = async () => {
    await app.press("label:admin");
    await app.press("label:Sign out");
    await app.waitFor("text:Enter your username to continue.");
  };
  const app = await open("./App.tsx", {
    platform: "web",
    width: 1280,
    height: 900,
    network: {
      ...loginNetwork,
      [`GET ${base}/api/v1/setup/status`]: { body: { ...initialized.body, registration_open: true } },
      [`GET ${base}/api/v1/auth/csrf`]: member({ body: { csrfToken: "p" } }),
      [`POST ${base}/api/v1/auth/refresh`]: member({ body: { token: "t", csrfToken: "c" } }),
      [`GET ${base}/api/v1/auth/me`]: member(me),
      [`POST ${base}/api/v1/assets/list`]: member({ body: { items: [], limit: 50, offset: 0, total_visible: 0 } }),
      [`GET ${base}/api/v1/auth/browser-capabilities`]: { body: { passkey_available: false } },
      [`POST ${base}/api/v1/auth/logout`]: () => {
        inside = false;
        return { status: 204, body: "" };
      },
      [`POST ${base}/api/v1/auth/register/start`]: () => {
        inside = true;
        return { body: { token: "t", csrfToken: "c", requires_mfa: false, requires_password_change: false } };
      },
      [`POST ${base}/api/v1/auth/security/verify`]: { body: { security_token: "s", expires_at: "" } },
      [`POST ${base}/api/v1/auth/mfa/totp/setup`]: { body: { secret: "ABC", otpauth_uri: "otpauth://totp/x?secret=ABC", setup_token: "st", account_name: "a", issuer: "i", expires_at: "" } },
    },
  });
  await app.waitFor("text:No assets yet");
  await signOut();
  // A session that does expire says so, until somebody is signed in again.
  const register = async () => {
    refused = 0;
    await app.press("label:Create an account");
    await app.type("label:Admin username", "ana");
    await app.type("label:Password", "Correct horse 1");
    await app.type("label:Confirm password", "Correct horse 1");
    await app.press("label:Continue");
    await app.press("label:Skip for now");
    await app.waitFor("text:No assets yet");
  };
  await register();
  // The library behind the sign-in screen asked for nothing meanwhile.
  expect(refused).toBe(0);
  inside = false;
  await app.press("label:Trash");
  await app.waitFor(expired);
  await register();
  await signOut();
  expect(app.count(expired)).toBe(0);
});
