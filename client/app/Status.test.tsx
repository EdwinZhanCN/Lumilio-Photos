// The sidebar's status line against stubbed facts: an administrator sees the
// processing count (a link to Processing) or how many files wait for a Lumi
// node (a link to the AI settings), anyone else their own files' (no
// link); when the health check fails, the
// line says the Server is not reachable, whoever is signed in.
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
const person = (role: string) => ({ user_id: 1, username: "ana", display_name: "", role, is_active: true, permissions: [], created_at: "2025-01-01T00:00:00Z", updated_at: "" });
const signedIn = (role: string, healthy: boolean) => ({
  [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
  [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
  [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
  [`GET ${base}/api/v1/auth/me`]: { body: person(role) },
  [`GET ${base}/api/v1/health`]: healthy ? { body: { status: "ok" } } : { status: 503, body: { status: "down" } },
  [`GET ${base}/api/v1/admin/processing`]: { body: { overview: { failed_media: 0, media_in_progress: 12, catalog_pending: 0, running: 2, media_total: 40 }, stages: [] } },
  [`GET ${base}/api/v1/processing`]: { body: { state: "busy", waiting: 3, failed: 0 } },
});

test("an administrator sees processing, and opens Processing from the line", async () => {
  const app = await openApp({ platform: "web", width: 1400, height: 900, network: signedIn("admin", true) });
  await app.waitFor("label:Processing 12 assets");
  await app.press("label:Processing 12 assets");
  await app.waitFor("text:12 files are in progress.");
});

test("files that only wait for a Lumi node lead an administrator to the AI settings", async () => {
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 900,
    network: {
      ...signedIn("admin", true),
      [`GET ${base}/api/v1/admin/processing`]: { body: { overview: { failed_media: 0, media_in_progress: 12, awaiting_node: 9, catalog_pending: 0, running: 2, media_total: 40 }, stages: [] } },
    },
  });
  await app.press("label:9 assets wait for Lumi");
  await app.waitFor("text:What Lumi has read could not be checked."); // the AI settings, whose facts are not stubbed
  await app.press("label:Processing");
  await app.waitFor("text:3 files are in progress and 9 files wait for Lumi.");
  await app.press("label:AI settings");
  await app.waitFor("text:What Lumi has read could not be checked."); // the AI settings, whose facts are not stubbed
});

test("anyone else sees how their own files stand, and no way to Processing", async () => {
  const app = await openApp({ platform: "web", width: 1400, height: 900, network: signedIn("user", true) });
  await app.waitFor("text:Processing 3 assets");
  expect(app.count("label:Processing 3 assets")).toBe(0);
});

test("a failed health check says the Server is not reachable", async () => {
  const app = await openApp({ platform: "web", width: 1400, height: 900, network: signedIn("user", false) });
  await app.waitFor("text:Server not reachable");
  expect(app.count("text:Processing 3 assets")).toBe(0);
});
