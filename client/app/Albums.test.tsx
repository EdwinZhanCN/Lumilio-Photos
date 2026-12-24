// Albums against stubbed facts: the index of cover tiles, New album with a
// cover picked from the wall, and the album page's Remove from this album and
// Delete album.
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
const signedIn = {
  [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
  [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
  [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
  [`GET ${base}/api/v1/auth/me`]: me,
  [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
  [`GET ${base}/api/v1/assets/*/thumbnail*`]: { status: 200, headers: { "content-type": "image/svg+xml" }, body: '<svg xmlns="http://www.w3.org/2000/svg" width="3" height="2"/>' },
  [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [{ month: "2025-03", count: 2, offset: 0 }], total_visible: 2 } },
};
const assetId = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, "0")}`;
function photo(n: number) {
  const id = assetId(n);
  return {
    id: `media:${id}`,
    type: "media_item",
    media_item: {
      media_item_id: id,
      media_kind: "photo",
      composition: { component_count: 1, has_raw: false, has_jpeg: true, has_live_video: false },
      primary_asset: {
        asset_id: id,
        content_id: id,
        type: "PHOTO",
        original_filename: `IMG_${n}.jpg`,
        taken_time: `2025-03-1${n}T10:00:00Z`,
        width: 3,
        height: 2,
        mime_type: "image/jpeg",
        status: { state: "completed" },
        file_size: 1,
      },
    },
  };
}
const album = (id: number, name: string, extra: Record<string, unknown> = {}) => ({
  album_id: id,
  album_name: name,
  album_type: "default",
  asset_count: 2,
  cover_asset_id: assetId(1),
  created_at: "2025-03-01T10:00:00Z",
  description: null,
  updated_at: "2025-03-01T10:00:00Z",
  user_id: 1,
  ...extra,
});

test("New album picks a cover from the wall, then the album page removes assets and deletes the album", async () => {
  const calls: string[] = [];
  let albums = [album(1, "Summer")];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [photo(1), photo(2)], limit: 50, offset: 0, total_visible: 2 } },
      [`GET ${base}/api/v1/albums*`]: (request: { url: string }) => {
        const match = /\/albums\/(\d+)/.exec(request.url);
        if (match) return { body: albums.find((a) => a.album_id === Number(match[1])) ?? album(Number(match[1]), "Gone") };
        return { body: { albums, total: albums.length } };
      },
      [`POST ${base}/api/v1/albums`]: (request: { body?: string | null }) => {
        calls.push(`create ${request.body}`);
        albums = [...albums, album(2, "Winter", { cover_asset_id: assetId(2), description: "Snow" })];
        return { body: albums[1] };
      },
      [`DELETE ${base}/api/v1/albums/*`]: (request: { url: string }) => {
        calls.push(`delete ${request.url.split("/albums/")[1]}`);
        albums = albums.filter((a) => a.album_id !== 2);
        return { status: 204, body: "" };
      },
    },
  });
  await app.press("label:Albums");
  await app.waitFor("label:Summer");
  await app.waitFor("text:2 assets");

  await app.press("label:New album");
  expect(app.enabled("label:Create album")).toBe(false);
  await app.type("label:Album name", "Winter");
  await app.waitFor("text:A new album needs a cover.");
  expect(app.enabled("label:Create album")).toBe(false);
  await app.press("label:Choose a cover");
  await app.press("role:dialog >> label:Photo: IMG_2.jpg");
  await app.waitFor("label:Change cover");
  await app.press("label:Create album");
  await app.waitUntil(() => calls.length === 1);
  expect(JSON.parse(calls[0]!.slice("create ".length))).toEqual({ album_name: "Winter", description: "", cover_asset_id: assetId(2) });

  // web/ stays on the index, which lists the new album; it opens with its name, note and wall.
  await app.press("label:Winter");
  await app.waitFor("text:Snow");
  await app.waitFor("label:Photo: IMG_1.jpg");

  await app.press("label:More actions");
  await app.press("label:Delete album");
  await app.press("role:alertdialog >> label:Delete Winter");
  await app.waitUntil(() => calls.length === 2);
  expect(calls[1]).toBe("delete 2");
  await app.waitFor("text:Album deleted.");
  await app.waitFor("label:Summer");
});

test("Remove from this album asks first, then each selected asset leaves the album", async () => {
  const removed: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [photo(1), photo(2)], limit: 50, offset: 0, total_visible: 2 } },
      [`GET ${base}/api/v1/albums*`]: (request: { url: string }) => (/\/albums\/\d+/.test(request.url) ? { body: album(1, "Summer") } : { body: { albums: [album(1, "Summer")], total: 1 } }),
      [`DELETE ${base}/api/v1/albums/1/assets/*`]: (request: { url: string }) => {
        removed.push(request.url.split("/assets/")[1]!);
        return { status: 204, body: "" };
      },
    },
  });
  await app.press("label:Albums");
  await app.press("label:Summer");
  await app.waitFor("label:Photo: IMG_1.jpg");
  await app.press("label:Select");
  await app.press("label:Photo: IMG_1.jpg");
  await app.press("label:Photo: IMG_2.jpg");
  await app.press("label:Actions");
  await app.press("label:Remove from this album");
  await app.waitFor("text:Remove selected assets from this album?");
  expect(removed).toEqual([]);
  await app.press("role:alertdialog >> label:Remove from this album");
  await app.waitUntil(() => removed.length === 2);
  expect(removed.sort()).toEqual([assetId(1), assetId(2)]);
  await app.waitFor("text:Removed 2 assets from this album.");
});

test("Native back restores the album index and lets the same album open again", async () => {
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [photo(1), photo(2)], limit: 50, offset: 0, total_visible: 2 } },
      [`GET ${base}/api/v1/albums*`]: (request: { url: string }) => (/\/albums\/\d+/.test(request.url) ? { body: album(1, "Summer") } : { body: { albums: [album(1, "Summer")], total: 1 } }),
    },
  });
  await app.press("label:Albums");
  await app.press("label:Summer");
  await app.waitFor("label:Photo: IMG_1.jpg");
  await app.back();
  await app.waitFor("label:New album");
  await app.press("label:Summer");
  await app.waitFor("label:Photo: IMG_2.jpg");
});
