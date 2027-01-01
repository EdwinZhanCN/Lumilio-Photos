// Share links against stubbed facts: Share from a selection shows the
// link, with a password when one is set; the Shared links page lists links,
// copies an active one's address and revokes one after confirming.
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
const me = { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } };
const setup = { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } };
const signedIn = {
  [`GET ${base}/api/v1/setup/status`]: setup,
  [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
  [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
  [`GET ${base}/api/v1/auth/me`]: me,
  [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
  [`GET ${base}/api/v1/assets/*/thumbnail*`]: { status: 200, headers: { "content-type": "image/svg+xml" }, body: '<svg xmlns="http://www.w3.org/2000/svg" width="3" height="2"/>' },
};
const id1 = "00000000-0000-4000-8000-000000000001";
const photo = {
  id: `media:${id1}`,
  type: "media_item",
  media_item: {
    media_item_id: id1,
    media_kind: "photo",
    composition: { component_count: 1, has_raw: false, has_jpeg: true, has_live_video: false },
    primary_asset: {
      asset_id: id1,
      content_id: id1,
      type: "PHOTO",
      original_filename: "IMG_1.jpg",
      taken_time: "2025-03-10T10:00:00Z",
      width: 3,
      height: 2,
      mime_type: "image/jpeg",
      file_size: 1,
      status: { state: "completed" },
    },
  },
};

test("Share from a selection creates a link behind a password", async () => {
  const bodies: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 900,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [photo], limit: 50, offset: 0, total_visible: 1 } },
      [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [{ month: "2025-03", count: 1, offset: 0 }], total_visible: 1 } },
      [`POST ${base}/api/v1/share-links`]: (request: { body?: string | null }) => {
        bodies.push(request.body ?? "");
        return { body: { share_id: "s1", token: "tok123", asset_count: 1, title: "Family", expires_at: "2099-01-01T00:00:00Z" } };
      },
    },
  });
  await app.waitFor("label:Photo: IMG_1.jpg");
  await app.press("label:Select");
  await app.press("label:Photo: IMG_1.jpg");
  await app.press("label:Actions");
  await app.press("label:Share");
  await app.waitFor("role:dialog >> label:Title");
  expect(app.enabled("label:Create link")).toBe(false);
  await app.type("label:Title", "Family");
  await app.press("label:Allow download");
  await app.type("label:Password", "abcde");
  await app.waitFor("text:Use at least 6 characters.");
  expect(app.enabled("label:Create link")).toBe(false);
  await app.type("label:Password", "f");
  await app.press("label:Create link");
  await app.waitFor("text:Link created");
  const sent = JSON.parse(bodies[0]!);
  expect(sent).toEqual({ title: "Family", source_kind: "asset_snapshot", asset_ids: [id1], expires_in_days: 30, password: "abcdef", allow_download: true, include_originals: false });
  await app.waitFor("text:People with the link also need the password. Lumilio cannot show it to you again.");
  expect(app.value("label:Link")?.endsWith("/s/tok123")).toBe(true);
  await app.press("label:Done");
  await app.waitUntil(() => app.count("text:Link created") === 0);
});

test("Shared links lists links by state and revokes one after confirming", async () => {
  const calls: string[] = [];
  const extended: string[] = [];
  let status = "active";
  let signedIn = false;
  const link = (extra: Record<string, unknown>) => ({
    allow_download: false,
    asset_count: 1,
    created_at: "2025-03-01T00:00:00Z",
    include_originals: false,
    source_kind: "asset_snapshot",
    updated_at: "2025-03-01T00:00:00Z",
    view_count: 0,
    ...extra,
  });
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 900,
    // A signed-out visit to Shared links returns there after sign-in.
    storage: { "pref:returnTo": JSON.stringify("/collections/shared-links") },
    network: {
      [`GET ${base}/api/v1/setup/status`]: setup,
      // No session until the sign-in below.
      [`GET ${base}/api/v1/auth/csrf`]: () => (signedIn ? { body: { csrfToken: "p" } } : { status: 401, body: {} }),
      [`POST ${base}/api/v1/auth/refresh`]: () => (signedIn ? { body: { token: "t", csrfToken: "c" } } : { status: 401, body: {} }),
      [`POST ${base}/api/v1/auth/login/options`]: { body: { passkey: false, password: true } },
      [`POST ${base}/api/v1/auth/login`]: () => {
        signedIn = true;
        return { body: { token: "t", csrfToken: "c", requires_mfa: false, requires_password_change: false } };
      },
      [`GET ${base}/api/v1/auth/me`]: me,
      [`GET ${base}/api/v1/share-links`]: () => ({
        body: {
          items: [
            link({ share_id: "s1", title: "Family trip", status, token: status === "active" ? "tok1" : undefined, password_set: true, expires_at: "2099-01-01T00:00:00Z" }),
            link({ share_id: "s2", title: "Old one", status: "active", expires_at: "2020-01-01T00:00:00Z" }),
          ],
        },
      }),
      [`PATCH ${base}/api/v1/share-links/s2`]: (request: { body?: string | null }) => {
        extended.push(request.body ?? "");
        return { body: link({ share_id: "s2", title: "Old one", status: "active", expires_at: "2020-01-01T00:00:00Z" }) };
      },
      [`POST ${base}/api/v1/share-links/*/revoke`]: (request: { url: string }) => {
        calls.push(request.url.split("/share-links/")[1]!);
        status = "revoked";
        return { body: link({ share_id: "s1", title: "Family trip", status: "revoked", expires_at: "2099-01-01T00:00:00Z" }) };
      },
    },
  });
  await app.waitFor("label:Username");
  await app.type("label:Username", "admin");
  await app.press("label:Continue");
  await app.type("label:Password", "secret");
  await app.press("label:Sign in");
  await app.waitFor("text:Family trip");
  await app.waitFor("text:Old one");
  await app.waitFor("text:Expired");
  // An active link has an address and Copy; an expired one has neither.
  await app.waitFor("text:/^\\/s\\/tok1$/");
  expect(app.count("label:Copy link")).toBe(1);
  await app.press("label:Copy link");
  await app.waitUntil(() => (app.clipboard() ?? "").endsWith("/s/tok1"));
  expect(app.count("id:share-link-s1 >> text:Password")).toBe(1);

  // The owner can give an expired link its address back.
  await app.press("id:share-link-s2 >> label:More actions");
  await app.press("label:Extend by 30 days");
  await app.waitUntil(() => extended.length === 1);

  await app.press("id:share-link-s1 >> label:More actions");
  await app.press("label:Revoke");
  await app.waitFor("text:People with the link will no longer be able to open it.");
  await app.press("label:Revoke link");
  await app.waitUntil(() => calls.length === 1);
  expect(calls).toEqual(["s1/revoke"]);
  await app.waitFor("text:Share link revoked.");
  await app.waitFor("text:Revoked");
  expect(app.count("label:Copy link")).toBe(0);

  // The message is kept in the top bar's Notifications, unread until shown.
  await app.press("label:Notifications, 3 unread");
  await app.waitFor("label:Mark all as read");
  expect(app.count("text:Share link revoked.")).toBeGreaterThan(0);
  await app.press("label:Notifications, 3 unread");
  await app.waitFor("label:Notifications");

  // web/'s Tabs name a tab by its title; a count of zero is not drawn.
  await app.press("label:Active");
  await app.waitFor("text:No links in this state");
});
