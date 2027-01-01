// Places against stubbed facts: named places open their assets (place_key),
// and the Map (the `lumilio.map` native component) is driven headless through
// its props and events (`app.nativeProps`, `app.nativeEvent`); with --target
// web the real host draws it and Leaflet asks for its photographs.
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

test("a named place opens its assets", async () => {
  const filters: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: me,
      [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
      [`GET ${base}/api/v1/locations/places*`]: {
        body: { places: [{ place_key: "kyoto", name: "Kyoto", region: "Kyoto Prefecture", country: "Japan", asset_count: 4, centroid_latitude: 35, centroid_longitude: 135.7 }], total: 1 },
      },
      [`POST ${base}/api/v1/assets/list`]: (request: { body?: string | null }) => {
        filters.push(JSON.stringify(JSON.parse(request.body ?? "{}").filter.place_key));
        return { body: { items: [], limit: 50, offset: 0, total_visible: 0 } };
      },
      [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [], total_visible: 0 } },
    },
  });
  await app.press("label:Places");
  await app.waitFor("text:Kyoto Prefecture, Japan");
  await app.waitFor("text:4 assets");
  await app.press("label:Kyoto");
  await app.waitFor("label:Show on map");
  await app.waitUntil(() => filters.length > 0);
  expect(filters).toContain('"kyoto"');
});

test("the map shows the photographs where it looks, and a marker selects them", async () => {
  let away = false;
  const boxes: string[] = [];
  const network = {
    [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
    [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
    [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
    [`GET ${base}/api/v1/auth/me`]: me,
    [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
    [`GET ${base}/api/v1/locations/clusters*`]: {
      body: { clusters: [{ cluster_id: "c1", centroid_latitude: 35.02, centroid_longitude: 135.77, photo_count: 2, city: "Kyoto", geocode_status: "resolved" }], total: 1 },
    },
    [`GET ${base}/api/v1/assets/map-points*`]: (request: { url: string }) => {
      const query = new URL(request.url).searchParams;
      boxes.push(["west", "south", "east", "north"].map((key) => query.get(key)).join(","));
      if (away) return { body: { points: [], total: 0 } };
      return {
        body: {
          points: [
            { asset_id: "a1", gps_latitude: 35.01, gps_longitude: 135.76, original_filename: "temple.jpg" },
            { asset_id: "a2", gps_latitude: 35.02, gps_longitude: 135.77, original_filename: "garden.jpg", place_name: "Kyoto" },
          ],
          total: 2,
        },
      };
    },
  };
  let app;
  let headless = true;
  try {
    app = await open("./App.tsx", { platform: "web", width: 1400, height: 1000, host: locks, network });
  } catch (error) {
    if ((error as { code?: string }).code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
    headless = false;
    app = await open("./App.tsx", { platform: "web", width: 1400, height: 1000, network });
  }
  await app.press("label:Map");
  await app.waitFor("id:places-map");
  if (!headless) {
    // --target web: the host loads the map's module (its asset URL through
    // the player) and Leaflet reports where it looks, so the panel fills.
    await app.waitFor("label:temple.jpg", { timeout: 20000 });
    expect(boxes.length).toBeGreaterThan(0);
    return;
  }
  // It starts at the first named place and lets markers select.
  expect(app.nativeProps("id:places-map")).toMatchObject({
    name: "lumilio.map",
    props: { selectable: true, single: false, view: null, center: { lat: 35.02, lng: 135.77, zoom: 10 }, photos: [] },
  });
  // The map reports where it looks: the photographs there become its markers.
  await app.nativeEvent("id:places-map", "viewport", { west: 135, south: 34.5, east: 136.5, north: 35.5, lat: 35, lng: 135.75, zoom: 10 });
  await app.waitUntil(() => (app.nativeProps("id:places-map")!.props as { photos: unknown[] }).photos.length === 2);
  expect(boxes).toEqual(["135,34.5,136.5,35.5"]);
  expect((app.nativeProps("id:places-map")!.props as { photos: { id: string; title: string }[] }).photos.map((p) => p.title)).toEqual(["temple.jpg", "garden.jpg"]);
  await app.waitFor("label:temple.jpg");
  // A marker selects its photographs: the panel lists only those, named by
  // where they were taken.
  await app.nativeEvent("id:places-map", "select", { ids: ["a2"], south: 35.02, west: 135.77, north: 35.02, east: 135.77, lat: 35.02, lng: 135.77 });
  await app.waitFor("label:garden.jpg");
  await app.waitFor("label:temple.jpg", { state: "gone" });
  await app.waitFor("text:Kyoto");
  expect(app.nativeProps("id:places-map")).toMatchObject({ props: { selection: { ids: ["a2"], lat: 35.02, lng: 135.77 } } });
  // The name stays when the map is moved off the photographs.
  away = true;
  await app.nativeEvent("id:places-map", "viewport", { west: 10, south: 34.5, east: 11, north: 35.5, lat: 35, lng: 10.5, zoom: 10 });
  await app.waitFor("label:garden.jpg", { state: "gone" });
  await app.waitFor("text:Kyoto");
  away = false;
  await app.nativeEvent("id:places-map", "viewport", { west: 135, south: 34.5, east: 136.5, north: 35.5, lat: 35, lng: 135.75, zoom: 10 });
  await app.waitFor("label:garden.jpg");
  // A press on the bare map clears it.
  await app.nativeEvent("id:places-map", "select", null);
  await app.waitFor("label:temple.jpg");
});

test("Places loads the next page as the end nears, and a page that failed waits for Retry", async () => {
  const offsets: number[] = [];
  let failNext = true;
  const name = (n: number) => `Place ${String(n).padStart(3, "0")}`;
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 800,
    network: {
      [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: me,
      [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
      // 75 places, 60 to a page; the second page fails once.
      [`GET ${base}/api/v1/locations/places*`]: (request: { url: string }) => {
        const offset = Number(new URL(request.url).searchParams.get("offset"));
        offsets.push(offset);
        if (offset > 0 && failNext) {
          failNext = false;
          return { status: 500, body: { title: "fixture failure" } };
        }
        const count = offset === 0 ? 60 : 15;
        return { body: { places: Array.from({ length: count }, (_, i) => ({ place_key: `p${offset + i + 1}`, name: name(offset + i + 1), country: "Japan", asset_count: 1 })), total: 75 } };
      },
    },
  });
  await app.press("label:Places");
  await app.waitFor(`label:${name(1)}`);
  // Twelve rows of five: the end is far below, so only the first page is asked for, and there is no button.
  expect(offsets).toEqual([0]);
  expect(app.count("label:Load more")).toBe(0);
  // Scrolling towards the end asks for the next page by itself; it fails, and the end of the grid offers Retry.
  await app.scroll("id:places-grid", 4000);
  await app.waitFor("text:More could not be loaded.");
  expect(offsets).toEqual([0, 60]);
  expect(app.shows(`label:${name(60)}`)).toBe(true);
  // A failed page is not asked for again on its own: scrolling leaves it to Retry.
  await app.scroll("id:places-grid", -400);
  await app.scroll("id:places-grid", 4000);
  expect(offsets).toEqual([0, 60]);
  await app.press("label:Retry");
  await app.waitUntil(() => offsets.length === 3);
  await app.scroll("id:places-grid", 4000);
  await app.waitFor(`label:${name(75)}`);
  expect(app.count("text:More could not be loaded.")).toBe(0);
  expect(offsets).toEqual([0, 60, 60]);
});

// `nativeProps` exists headless only; with --target web the real host map runs.
function headless(app: { nativeProps: (selector: string) => unknown }) {
  try {
    app.nativeProps("id:places-map");
    return true;
  } catch {
    return false;
  }
}

// A wall item as the list answers it (Assets.test.tsx's photo).
function listed(n: number, extra: Record<string, unknown> = {}) {
  const id = `00000000-0000-4000-8000-${String(n).padStart(12, "0")}`;
  const taken = `2025-03-${String(28 - Math.min(27, Math.floor(n / 2))).padStart(2, "0")}T10:00:00Z`;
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
        mime_type: "image/jpeg",
        upload_time: taken,
        taken_time: taken,
        lifecycle_state: "active",
        status: { state: "completed" },
        owner_id: 1,
        width: 3000,
        height: 2000,
        duration: null,
        specific_metadata: {},
        ...extra,
      },
    },
  };
}

test("a photograph picked on the map opens in the viewer though the wall has not loaded it; one the wall lacks closes again", async () => {
  const offsets: number[] = [];
  const far = listed(52, { gps_latitude: 35.01, gps_longitude: 135.76 });
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: me,
      [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
      [`GET ${base}/api/v1/assets/*/thumbnail*`]: { status: 200, headers: { "content-type": "image/svg+xml" }, body: '<svg xmlns="http://www.w3.org/2000/svg" width="3" height="2"/>' },
      [`GET ${base}/api/v1/assets/*/tags`]: { body: { tags: [] } },
      [`GET ${base}/api/v1/locations/clusters*`]: {
        body: { clusters: [{ cluster_id: "c1", centroid_latitude: 35.02, centroid_longitude: 135.77, photo_count: 2, city: "Kyoto", geocode_status: "resolved" }], total: 1 },
      },
      [`GET ${base}/api/v1/assets/map-points*`]: {
        body: {
          points: [
            { asset_id: far.media_item.primary_asset.asset_id, gps_latitude: 35.01, gps_longitude: 135.76, original_filename: "IMG_52.jpg" },
            { asset_id: "00000000-0000-4000-8000-000000009999", gps_latitude: 35.02, gps_longitude: 135.77, original_filename: "gone.jpg" },
          ],
          total: 2,
        },
      },
      // The photo is on the wall's second page: the first 50 lack it.
      [`POST ${base}/api/v1/assets/list`]: (request: { body?: string | null }) => {
        const offset = JSON.parse(request.body ?? "{}").pagination.offset;
        offsets.push(offset);
        const items = offset === 0 ? Array.from({ length: 50 }, (_, i) => listed(i + 1)) : [listed(51), far];
        return { body: { items, limit: 50, offset, total_visible: 52 } };
      },
    },
  });
  await app.press("label:Map");
  await app.waitFor("id:places-map");
  if (headless(app)) await app.nativeEvent("id:places-map", "viewport", { west: 135, south: 34.5, east: 136.5, north: 35.5, lat: 35, lng: 135.75, zoom: 10 });
  await app.waitFor("label:IMG_52.jpg", { timeout: 20000 });
  // Its panel tile opens /assets/:id: the wall looks for it page by page, and the viewer opens on it.
  await app.press("label:IMG_52.jpg");
  await app.waitFor("id:viewer");
  await app.waitFor("text:52 of 52");
  expect(offsets).toEqual([0, 50]);
  // web/'s ThemeScope "dark": what the viewer shows is dark in the light theme (its info map here).
  await app.press("label:Toggle asset information");
  await app.waitFor("id:info-map");
  if (headless(app)) expect(app.nativeProps("id:info-map")).toMatchObject({ props: { dark: true } });
  // The bar's Close (the info panel has one too).
  await app.press("label:Close >> nth=0");
  await app.waitFor("id:viewer", { state: "gone" });
  await app.press("label:Map");
  await app.waitFor("id:places-map");
  if (headless(app)) expect(app.nativeProps("id:places-map")).toMatchObject({ props: { dark: false } });
  // A photograph the wall does not hold: Locating, then the wall again.
  await app.press("label:gone.jpg");
  await app.waitFor("id:viewer-locating");
  await app.waitFor("id:viewer-locating", { state: "gone", timeout: 5000 });
  expect(app.count("id:viewer")).toBe(0);
  await app.waitFor("label:Photo: IMG_1.jpg");
});

test("a photograph picked on the map while the wall's first page is still on its way opens once that page lands", async () => {
  const offsets: number[] = [];
  const far = listed(52);
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
      [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
      [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
      [`GET ${base}/api/v1/auth/me`]: me,
      [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
      [`GET ${base}/api/v1/assets/*/thumbnail*`]: { status: 200, headers: { "content-type": "image/svg+xml" }, body: '<svg xmlns="http://www.w3.org/2000/svg" width="3" height="2"/>' },
      [`GET ${base}/api/v1/locations/clusters*`]: {
        body: { clusters: [{ cluster_id: "c1", centroid_latitude: 35.02, centroid_longitude: 135.77, photo_count: 1, city: "Kyoto", geocode_status: "resolved" }], total: 1 },
      },
      [`GET ${base}/api/v1/assets/map-points*`]: {
        body: { points: [{ asset_id: far.media_item.primary_asset.asset_id, gps_latitude: 35.01, gps_longitude: 135.76, original_filename: "IMG_52.jpg" }], total: 1 },
      },
      // The wall's first page is slow: the photo is picked before it lands.
      [`POST ${base}/api/v1/assets/list`]: (request: { body?: string | null }) => {
        const offset = JSON.parse(request.body ?? "{}").pagination.offset;
        offsets.push(offset);
        return offset === 0
          ? { body: { items: Array.from({ length: 50 }, (_, i) => listed(i + 1)), limit: 50, offset, total_visible: 52 }, delay: 3000 }
          : { body: { items: [listed(51), far], limit: 50, offset, total_visible: 52 } };
      },
    },
  });
  await app.press("label:Map");
  await app.waitFor("id:places-map");
  if (headless(app)) await app.nativeEvent("id:places-map", "viewport", { west: 135, south: 34.5, east: 136.5, north: 35.5, lat: 35, lng: 135.75, zoom: 10 });
  await app.waitFor("label:IMG_52.jpg", { timeout: 20000 });
  expect(offsets).toEqual([0]);
  await app.press("label:IMG_52.jpg");
  // The first page lands while the viewer looks for the photo: the next is asked for at once.
  await app.waitFor("id:viewer", { timeout: 8000 });
  await app.waitFor("text:52 of 52");
  expect(offsets).toEqual([0, 50]);
});
