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
      return {
        body: {
          points: [
            { asset_id: "a1", gps_latitude: 35.01, gps_longitude: 135.76, original_filename: "temple.jpg" },
            { asset_id: "a2", gps_latitude: 35.02, gps_longitude: 135.77, original_filename: "garden.jpg" },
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
  await app.waitUntil(() => (app.nativeProps("id:places-map")?.props as { photos: unknown[] }).photos.length === 2);
  expect(boxes).toEqual(["135,34.5,136.5,35.5"]);
  expect((app.nativeProps("id:places-map")?.props as { photos: { id: string; title: string }[] }).photos.map((p) => p.title)).toEqual(["temple.jpg", "garden.jpg"]);
  await app.waitFor("label:temple.jpg");
  // A marker selects its photographs: the panel lists only those, named by
  // the place within 0.02° of them.
  await app.nativeEvent("id:places-map", "select", { ids: ["a2"], south: 35.02, west: 135.77, north: 35.02, east: 135.77, lat: 35.02, lng: 135.77 });
  await app.waitFor("label:garden.jpg");
  await app.waitFor("label:temple.jpg", { state: "gone" });
  await app.waitFor("text:Kyoto");
  expect(app.nativeProps("id:places-map")).toMatchObject({ props: { selection: { ids: ["a2"], lat: 35.02, lng: 135.77 } } });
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
