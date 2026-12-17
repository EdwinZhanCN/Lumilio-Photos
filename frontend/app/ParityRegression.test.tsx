// Phase 0 failing regression tests locking the systemic reactivity, scroll,
// and overflow defects before any fixes land (frontend-nsh-parity-and-ui-hardening.md).
import { expect, open, test } from "nsh/test";

const base = "*";
const locks = { handlers: { "locks.acquire": "1", "locks.release": null } };
type Options = NonNullable<Parameters<typeof open>[1]>;

async function openApp(options: Options) {
  try {
    return { app: await open("./App.tsx", { ...options, host: locks }), headless: true };
  } catch (error) {
    if ((error as { code?: string }).code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
    return { app: await open("./App.tsx", options), headless: false };
  }
}

const me = {
  body: {
    user_id: 1,
    username: "admin",
    display_name: "",
    role: "admin",
    permissions: [],
    is_active: true,
    created_at: "",
    updated_at: "",
  },
};

const signedIn = {
  [`GET ${base}/api/v1/setup/status`]: {
    body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" },
  },
  [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
  [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
  [`GET ${base}/api/v1/auth/me`]: me,
  [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
  [`GET ${base}/api/v1/assets/*/thumbnail*`]: {
    status: 200,
    headers: { "content-type": "image/svg+xml" },
    body: '<svg xmlns="http://www.w3.org/2000/svg" width="3" height="2"/>',
  },
};

function photo(n: number, taken: string) {
  const id = `00000000-0000-4000-8000-${String(n).padStart(12, "0")}`;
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
        width: n % 2 ? 3000 : 2000,
        height: 2000,
        duration: null,
        specific_metadata: {},
      },
    },
  };
}

test("Phase 0 regression: App keeps Shell and SystemStatusLine mounted across route navigation and query updates", async () => {
  let healthCalls = 0;
  let processingCalls = 0;
  const { app } = await openApp({
    platform: "web",
    width: 1400,
    height: 900,
    network: {
      ...signedIn,
      [`GET ${base}/api/v1/health`]: () => {
        healthCalls++;
        return { body: { status: "ok" } };
      },
      [`GET ${base}/api/v1/admin/processing*`]: () => {
        processingCalls++;
        return {
          body: {
            summary: { waiting_files: 0, running_files: 0, failed_files: 0, waiting_updates: 0, running_updates: 0, failed_updates: 0 },
          },
        };
      },
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
      [`POST ${base}/api/v1/assets/search`]: {
        body: { top_items: [], result_items: [], results_total_visible: 0, limit: 50, offset: 0 },
      },
      [`GET ${base}/api/v1/people*`]: { body: { people: [] } },
      [`GET ${base}/api/v1/locations/places*`]: { body: { places: [], total: 0 } },
    },
  });

  await app.waitFor("label:Main");
  await app.waitUntil(() => healthCalls >= 1);
  const initialHealthCalls = healthCalls;
  const initialProcessingCalls = processingCalls;

  // Query update on Assets: submitting search updates `?q=cat` without remounting Shell.
  await app.type("label:Search assets", "cat");
  await app.submit("label:Search assets");
  await app.waitFor("label:Remove search: cat");

  // Route switches: People -> Places.
  await app.press("label:People");
  await app.waitFor("text:No people yet");
  await app.press("label:Places");
  await app.waitFor("label:Open Map");

  expect(healthCalls).toBe(initialHealthCalls);
  expect(processingCalls).toBe(initialProcessingCalls);
});

test("Phase 0 regression: MapPage stays mounted without re-fetching clusters when zooming updates the URL query", async () => {
  let clusterCalls = 0;
  const { app, headless } = await openApp({
    platform: "web",
    width: 1400,
    height: 900,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
      [`GET ${base}/api/v1/locations/clusters*`]: () => {
        clusterCalls++;
        return {
          body: {
            clusters: [{ cluster_id: "c1", photo_count: 30, centroid_latitude: 35.0116, centroid_longitude: 135.7681, city: "Kyoto" }],
          },
        };
      },
      [`GET ${base}/api/v1/assets/map-points*`]: { body: { points: [] } },
    },
  });

  await app.waitFor("label:Main");
  await app.press("label:Map");
  await app.waitFor("id:places-map");
  await app.waitFor("text:Visible area");
  await app.waitFor("text:30");
  await app.waitUntil(() => clusterCalls >= 1);
  expect(clusterCalls).toBe(1);

  if (!headless) {
    // On --target web, zooming moves Leaflet, fires viewport -> replace-navigates `?lat=...&lng=...&zoom=...`.
    await app.waitUntil(() => app.enabled("label:Zoom in"));
    await app.press("label:Zoom in");
    await app.wait(600);
    expect(clusterCalls).toBe(1);
  }
});

test("Phase 0 regression: AssetsWall preserves non-zero scroll position across loadMore pagination", async () => {
  const offsets: number[] = [];
  const { app } = await openApp({
    platform: "web",
    width: 1280,
    height: 900,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/list`]: (request: { body?: string | null }) => {
        const offset = JSON.parse(request.body ?? "{}").pagination.offset;
        offsets.push(offset);
        const items =
          offset === 0
            ? Array.from({ length: 50 }, (_, i) =>
                photo(i + 1, i < 30 ? "2025-03-10T10:00:00Z" : "2025-02-10T10:00:00Z"),
              )
            : [
                photo(51, "2025-02-01T10:00:00Z"),
                ...Array.from({ length: 19 }, (_, i) => photo(52 + i, "2024-12-25T10:00:00Z")),
              ];
        return { body: { items, limit: 50, offset, total_visible: 70 } };
      },
    },
  });

  await app.waitFor("label:Photo: IMG_1.jpg");
  const initialFirst = app.layout("label:Photo: IMG_1.jpg");
  expect(initialFirst).not.toBeNull();
  expect(initialFirst!.clipped).toBe(false);

  // Scroll down to trigger page 2 loadMore().
  await app.scroll("id:assets-wall", 4000);
  await app.waitUntil(() => offsets.length === 2);
  await app.waitFor("text:21");
  expect(offsets).toEqual([0, 50]);

  // After loadMore settles, the list must stay scrolled down (IMG_1.jpg remains off-screen/clipped, not snapped back to y >= 0).
  await app.wait(200);
  const afterLoadMoreFirst = app.layout("label:Photo: IMG_1.jpg");
  const firstScrolledOff =
    afterLoadMoreFirst === null || afterLoadMoreFirst.clipped || afterLoadMoreFirst.y < 0;
  expect(firstScrolledOff).toBe(true);
});

test("Phase 0 regression: TimeJumpControl constrains and scrolls its year matrix inside the popover bounds", async () => {
  const buckets = Array.from({ length: 20 }, (_, i) => {
    const year = 2026 - i;
    return { month: `${year}-12`, count: 10 + i, offset: i * 10 };
  });

  const { app } = await openApp({
    platform: "web",
    width: 1280,
    height: 900,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets, total_visible: 390 } },
      [`POST ${base}/api/v1/assets/list`]: {
        body: { items: [photo(1, "2026-12-01T10:00:00Z")], limit: 50, offset: 0, total_visible: 390 },
      },
    },
  });

  await app.waitFor("label:Photo: IMG_1.jpg");
  await app.press("label:Jump to month");
  await app.waitFor("id:time-jump-matrix");

  const matrix = app.layout("id:time-jump-matrix")!;
  const oldest = app.layout("label:December 2007, 29 assets");
  expect(matrix).not.toBeNull();
  expect(oldest).not.toBeNull();

  // With 20 years (~480 px of rows) inside max-h-56 (224 px), the matrix card must
  // constrain its height (~<= 340 px) and clip/scroll the oldest row within its bounds.
  expect(matrix.height).toBeLessThanOrEqual(360);
  const withinBoundsOrClipped =
    oldest!.clipped || oldest!.y + oldest!.height <= matrix.y + matrix.height + 1;
  expect(withinBoundsOrClipped).toBe(true);
});
