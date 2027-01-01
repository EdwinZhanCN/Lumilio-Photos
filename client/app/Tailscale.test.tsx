// Settings → Server → Remote access against stubbed facts: the switch, each
// step that is left until the address, and the question before the page cuts
// its own connection.
import { expect, open, test } from "nsh/test";

const base = "*";
const me = { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } };
const address = "https://lumilio.tail1234.ts.net";

async function openServer(facts: {
  available?: boolean;
  enabled: boolean | (() => boolean);
  status: () => Record<string, string>;
  origin?: string;
  patches?: string[];
  refuse?: boolean;
  capabilitiesFail?: () => boolean;
}) {
  let enabled = facts.enabled;
  const settings = () => ({ body: { tailscale: { enabled: typeof enabled === "function" ? enabled() : enabled }, backup: { enabled: true, interval_hours: 24, keep_last: 14 } } });
  const options = {
    platform: "web" as const,
    width: 1400,
    height: 1000,
    network: {
      [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: me,
      [`GET ${base}/api/v1/auth/browser-capabilities`]: { body: { current_origin: facts.origin ?? "http://localhost:6680" } },
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
      [`GET ${base}/api/v1/capabilities`]: () => (facts.capabilitiesFail?.() ? { status: 500, body: {} } : { body: facts.available === false ? {} : { tailscale: { available: true } } }),
      [`GET ${base}/api/v1/settings/system`]: settings,
      [`PATCH ${base}/api/v1/settings/system`]: (request: { body?: string | null }) => {
        facts.patches?.push(request.body ?? "");
        if (facts.refuse) return { status: 500, body: {} };
        enabled = JSON.parse(request.body!).tailscale.enabled;
        return settings();
      },
      [`GET ${base}/api/v1/settings/tailscale`]: () => ({ body: facts.status() }),
      [`GET ${base}/api/v1/settings/backups`]: { body: { backups: [] } },
      [`GET ${base}/api/v1/settings/backup-restores/latest`]: { status: 404, body: {} },
    },
  };
  let app;
  try {
    app = await open("./App.tsx", { ...options, host: { handlers: { "locks.acquire": "1", "locks.release": null } } });
  } catch (error) {
    if ((error as { code?: string }).code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
    app = await open("./App.tsx", options);
  }
  await app.press("label:Settings");
  await app.press("label:Server");
  await app.waitFor("text:Database backups");
  return app;
}

test("turning Tailscale on leads through the sign-in to the address", async () => {
  const patches: string[] = [];
  let status: Record<string, string> = { state: "needs_sign_in", sign_in_url: "https://login.tailscale.com/a/1" };
  const app = await openServer({ enabled: false, status: () => status, patches });
  await app.waitUntil(() => app.count("label:Tailscale") > 0 && app.enabled("label:Tailscale"));
  expect(app.count("text:Connecting to Tailscale. The first time takes up to a few minutes.")).toBe(0);
  await app.press("label:Tailscale");
  await app.waitFor("text:Sign in to Tailscale to add this server to your tailnet.");
  expect(patches).toEqual(['{"tailscale":{"enabled":true}}']);
  expect(app.count("label:Sign in")).toBe(1);

  status = { state: "needs_https" };
  await app.waitFor("text:Turn on MagicDNS and HTTPS certificates in Tailscale's DNS settings.");
  expect(app.count("label:Open Tailscale")).toBe(1);

  status = { state: "on", url: address };
  await app.waitFor(`text:${address}`);
  expect(app.count("label:Copy address")).toBe(1);

  // Elsewhere than at that address, off needs no question.
  await app.press("label:Tailscale");
  await app.waitUntil(() => patches.length === 2);
  expect(patches[1]).toBe('{"tailscale":{"enabled":false}}');
  await app.waitUntil(() => app.count(`text:${address}`) === 0);
});

test("turning Tailscale off at its own address asks first", async () => {
  const patches: string[] = [];
  const app = await openServer({ enabled: true, status: () => ({ state: "on", url: address }), origin: address, patches });
  await app.waitFor(`text:${address}`);
  await app.press("label:Tailscale");
  await app.waitFor("text:Turn Tailscale off?");
  expect(patches).toEqual([]);
  await app.press("role:alertdialog >> label:Turn off");
  await app.waitUntil(() => patches.length === 1);
});

test("a Server that has no Tailscale shows no section", async () => {
  const app = await openServer({ available: false, enabled: false, status: () => ({ state: "off" }) });
  expect(app.count("text:Remote access")).toBe(0);
});

test("somebody else turning Tailscale off shows", async () => {
  let off = false;
  const app = await openServer({ enabled: () => !off, status: () => (off ? { state: "off" } : { state: "needs_https" }) });
  await app.waitFor("text:Turn on MagicDNS and HTTPS certificates in Tailscale's DNS settings.");
  off = true;
  await app.waitUntil(() => app.count("label:Open Tailscale") === 0);
  await app.waitUntil(() => app.count("text:Connecting to Tailscale. The first time takes up to a few minutes.") === 0);
});

test("a refused switch says so and stays where it was", async () => {
  const app = await openServer({ enabled: false, status: () => ({ state: "off" }), refuse: true });
  await app.waitUntil(() => app.count("label:Tailscale") > 0 && app.enabled("label:Tailscale"));
  await app.press("label:Tailscale");
  await app.waitUntil(() => app.count("role:alert") > 0);
  expect(app.count("text:Connecting to Tailscale. The first time takes up to a few minutes.")).toBe(0);
});

test("a section that could not be loaded can be loaded again", async () => {
  let fails = true;
  const app = await openServer({ enabled: true, status: () => ({ state: "on", url: address }), capabilitiesFail: () => fails });
  await app.waitFor("text:The Tailscale setting is temporarily unavailable.");
  // The sections below it that are not stubbed offer the same.
  fails = false;
  await app.press("label:Retry >> nth=0");
  await app.waitFor(`text:${address}`);
});
