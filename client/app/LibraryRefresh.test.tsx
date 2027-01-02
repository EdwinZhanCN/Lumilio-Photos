// The library changes under a page: by the Server's work (a scan, another
// device) or by a command on another page. What is on screen follows, and
// stays where it is.
import { expect, open, test } from "nsh/test";

const base = "*";
const locks = { handlers: { "locks.acquire": "1", "locks.release": null } };
type Options = NonNullable<Parameters<typeof open>[1]>;
// As App.test.tsx's openApp: the lock host played headless, real on --target web.
async function openApp(options: Options) {
  try {
    return await open("./App.tsx", { ...options, host: locks });
  } catch (error) {
    if ((error as { code?: string }).code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
    return await open("./App.tsx", options);
  }
}

const idOf = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, "0")}`;
const photo = (n: number) => {
  const taken = n > 1000 ? "2025-04-02T10:00:00Z" : `2025-0${3 - Math.floor((n - 1) / 60)}-10T10:00:00Z`;
  const asset = {
    asset_id: idOf(n),
    content_id: idOf(n),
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
  };
  return {
    id: `media:${asset.asset_id}`,
    type: "media_item",
    media_item: { media_item_id: asset.asset_id, media_kind: "photo", composition: { component_count: 1, has_raw: false, has_jpeg: true, has_live_video: false }, primary_asset: asset },
  };
};

/** A Server whose library the test changes: `photos` holds the numbers of its photographs, newest first. */
function server(count: number) {
  const library = { photos: Array.from({ length: count }, (_, i) => i + 1), trash: [] as number[], working: false, lists: 0 };
  const months = () => {
    const buckets: { month: string; count: number; offset: number }[] = [];
    library.photos.forEach((n, offset) => {
      const month = photo(n).media_item.primary_asset.taken_time.slice(0, 7);
      if (buckets.at(-1)?.month === month) buckets.at(-1)!.count++;
      else buckets.push({ month, count: 1, offset });
    });
    return buckets;
  };
  const network = {
    [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
    [`GET ${base}/api/v1/health`]: { body: { status: "ok" } },
    [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
    [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
    [`GET ${base}/api/v1/auth/me`]: { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } },
    [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
    [`GET ${base}/api/v1/assets/*/thumbnail*`]: { status: 200, headers: { "content-type": "image/svg+xml" }, body: '<svg xmlns="http://www.w3.org/2000/svg" width="3" height="2"/>' },
    [`POST ${base}/api/v1/assets/list`]: (request: { body?: string | null }) => {
      library.lists++;
      const { filter, pagination } = JSON.parse(request.body ?? "{}");
      const all = filter.lifecycle_state === "trashed" ? library.trash : library.photos;
      return { body: { items: all.slice(pagination.offset, pagination.offset + pagination.limit).map(photo), ...pagination, total_visible: all.length } };
    },
    [`POST ${base}/api/v1/assets/timeline`]: () => ({ body: { buckets: months(), total_visible: library.photos.length } }),
    [`POST ${base}/api/v1/assets/restore`]: (request: { body?: string | null }) => {
      const ids: string[] = JSON.parse(request.body ?? "{}").asset_ids;
      library.photos = [...library.trash.filter((n) => ids.includes(idOf(n))), ...library.photos];
      library.trash = library.trash.filter((n) => !ids.includes(idOf(n)));
      return { body: { affected: ids.length } };
    },
    [`GET ${base}/api/v1/admin/processing`]: () => ({
      body: {
        generated_at: "2025-04-02T10:00:00Z",
        stages: [],
        overview: { media_total: library.photos.length, media_in_progress: library.working ? 1 : 0, running: 0, failed_media: 0, catalog_pending: 0 },
      },
    }),
  };
  return { library, network };
}

test("a photograph the Server finds shows on the wall, in the month counts and in the total, and the wall stays where it is", async () => {
  const { library, network } = server(150);
  const app = await openApp({ platform: "web", width: 1280, height: 900, clock: {}, network });
  await app.waitFor("text:MARCH 2025");
  await app.scroll("id:assets-wall", 2500);
  await app.waitFor("label:Photo: IMG_40.jpg");
  await app.press("label:Select");
  await app.press("label:Photo: IMG_40.jpg");
  await app.waitFor("text:1 selected");
  const before = app.layout("label:Photo: IMG_40.jpg")!;

  library.photos = [1001, ...library.photos];
  // The sidebar asks every five seconds how the Server's work stands.
  const lists = library.lists;
  await app.wait(6000);
  expect(library.lists).toBeGreaterThan(lists);
  const after = app.layout("label:Photo: IMG_40.jpg")!;
  expect([after.x, after.y]).toEqual([before.x, before.y]);
  // The same photograph is still the one selected.
  await app.waitFor("text:1 selected");
  expect(app.accessibility("label:Photo: IMG_40.jpg")?.selected).toBe(true);
  // It is there above, under its month, which the time jump counts too.
  await app.press("label:Clear selection");
  await app.waitFor("text:151");
  await app.press("id:time-jump-trigger");
  await app.press("label:April 2025, 1 assets");
  await app.waitFor("label:Photo: IMG_1001.jpg");
});

test("an open photograph stays open while the library changes", async () => {
  const { library, network } = server(5);
  const app = await openApp({ platform: "web", width: 1280, height: 900, clock: {}, network });
  await app.press("label:Photo: IMG_2.jpg");
  await app.waitFor("text:2 of 5");
  library.photos = [1001, ...library.photos];
  await app.wait(6000);
  expect(app.texts()).toContain("3 of 6");
  expect(app.shows("id:viewer-locating")).toBe(false);
});

test("what is restored from the Trash is back on the wall kept behind it", async () => {
  const { library, network } = server(3);
  library.trash = [1001];
  const app = await openApp({ platform: "web", width: 1280, height: 900, network });
  await app.waitFor("label:Photo: IMG_1.jpg");
  await app.press("label:Trash");
  await app.press("label:Select");
  await app.press("label:Photo: IMG_1001.jpg");
  await app.press("label:/Restore/");
  await app.waitFor("text:Trash is empty");
  await app.press("label:Assets");
  await app.waitFor("label:Photo: IMG_1001.jpg");
  await app.waitFor("text:4");
});

test("a scan started on the Storage page is followed to its end: the row counts what it found, and the wall shows it", async () => {
  const { library, network } = server(3);
  let scan: "none" | "queued" | "walking" | "completed" = "none";
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    clock: {},
    network: {
      ...network,
      [`GET ${base}/api/v1/storage/view`]: () => ({
        body: {
          observed_at: "2025-03-10T10:00:00Z",
          capacity_groups: [],
          storage_locations: [{ id: "loc", name: "storage", kind: "default", can_remove: false, files_preserved: false, repository_count: 1, actions: [], unavailable_actions: [] }],
          repositories: [
            {
              id: "repo-f",
              name: "Family",
              role: "regular",
              storage_location_id: "loc",
              asset_count: library.photos.length - 3,
              activity: scan === "walking" ? "scanning" : "idle",
              reachability: "active",
              actions: ["verify"],
              unavailable_actions: [],
              missing_count: 0,
              trash_count: 0,
              trash_bytes: 0,
              trash_held_count: 0,
              recovery_item_count: 0,
              last_scan_at: scan === "completed" ? "2025-03-10T10:00:00Z" : undefined,
              write_policy: { upload: { allowed: true, reasons: [] }, ingest: { allowed: true, reasons: [] } },
            },
          ],
        },
      }),
      [`POST ${base}/api/v1/storage/repositories/repo-f/verifications`]: () => {
        scan = "queued";
        return { body: { operation_id: "op1", repository_id: "repo-f", coalesced: false, inserted: true, mode: "manual", status: "queued" } };
      },
      [`GET ${base}/api/v1/storage/repositories/repo-f/verifications/op1`]: () => ({ body: { operation_id: "op1", repository_id: "repo-f", status: scan } }),
    },
  });
  await app.waitFor("label:Photo: IMG_1.jpg");
  await app.press("label:Settings");
  await app.press("label:Storage");
  await app.waitFor("id:repository-row-repo-f >> text:0");
  await app.press("id:repository-row-repo-f >> label:Scan");
  // It waits for its turn, and is followed all the same.
  await app.wait(3000);
  scan = "walking";
  await app.waitFor("id:repository-row-repo-f >> label:Cancel scan");
  scan = "completed";
  await app.waitFor("id:repository-row-repo-f >> label:Scan");
  // The Server makes assets of the files found a little later.
  library.photos = [1001, ...library.photos];
  await app.waitFor("id:repository-row-repo-f >> text:1", { timeout: 10_000 });
  await app.press("label:Assets");
  await app.waitFor("label:Photo: IMG_1001.jpg");
});
