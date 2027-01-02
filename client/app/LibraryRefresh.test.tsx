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
  const taken = (n > 1000 ? new Date("2025-04-02T10:00:00Z") : new Date(Date.UTC(2025, 2 - Math.floor((n - 1) / 60), 10, 10))).toISOString();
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
  const library = {
    photos: Array.from({ length: count }, (_, i) => i + 1),
    trash: [] as number[],
    working: false,
    lists: 0,
    loaded: 0,
    delay: 0,
    down: false,
    liked: [] as number[],
    activity: "2025-04-02T10:00:00Z",
  };
  const months = () => {
    const buckets: { month: string; count: number; offset: number }[] = [];
    library.photos.forEach((n, offset) => {
      const month = photo(n).media_item.primary_asset.taken_time.slice(0, 7);
      if (buckets.at(-1)?.month === month) buckets.at(-1)!.count++;
      else buckets.push({ month, count: 1, offset });
    });
    return buckets;
  };
  const listed = (n: number) => {
    const item = photo(n);
    return { ...item, media_item: { ...item.media_item, primary_asset: { ...item.media_item.primary_asset, liked: library.liked.includes(n) } } };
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
      if (library.down) return { status: 503, delay: library.delay, body: {} };
      const { filter, pagination } = JSON.parse(request.body ?? "{}");
      library.loaded = Math.max(library.loaded, pagination.offset + pagination.limit);
      const all = filter.lifecycle_state === "trashed" ? library.trash : library.photos;
      return { body: { items: all.slice(pagination.offset, pagination.offset + pagination.limit).map(listed), ...pagination, total_visible: all.length }, delay: library.delay };
    },
    [`PUT ${base}/api/v1/assets/*/like`]: { body: {} },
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
        overview: { media_total: library.photos.length, media_in_progress: library.working ? 1 : 0, running: 0, failed_media: 0, catalog_pending: 0, last_activity_at: library.activity },
      },
    }),
  };
  return { library, network };
}

type App = Awaited<ReturnType<typeof openApp>>;
type Library = ReturnType<typeof server>["library"];
const label = (n: number) => `label:Photo: IMG_${n}.jpg`;
/** The photographs wholly on the wall's screen, in order. */
function onScreen(app: App, library: Library): number[] {
  const wall = app.layout("id:assets-wall")!;
  return library.photos.filter((n) => {
    const box = app.layout(label(n));
    return box !== null && box.y >= wall.y && box.y + box.height <= wall.y + wall.height;
  });
}
const place = (app: App, n: number) => {
  const { x, y } = app.layout(label(n))!;
  return [x, y];
};
/** Changes what the Server holds, and waits for the sidebar's next question and the wall. */
async function change(app: App, library: Library, photos: number[]) {
  const lists = library.lists;
  library.photos = photos;
  library.activity = `${library.activity}.`;
  await app.waitUntil(() => library.lists > lists, { timeout: 10_000 });
  await app.waitFor(`text:${photos.length}`);
  await app.wait(500);
}
/** In a browser the sidebar's five seconds pass for real. */
const WHILE_ASKED = 60_000;
/** A wall of 300 photographs scrolled into its second month, with pages left to load. */
async function scrolled() {
  const { library, network } = server(300);
  const app = await openApp({ platform: "web", width: 1280, height: 900, clock: {}, network });
  await app.waitFor("text:MARCH 2025");
  await app.scroll("id:assets-wall", 2500);
  await app.scroll("id:assets-wall", 1500);
  await app.waitUntil(() => onScreen(app, library).some((n) => n > 60));
  expect(library.loaded).toBeLessThan(300);
  return { app, library };
}

test("a photograph the Server finds shows on the wall, in the month counts and in the total, and the wall stays where it is", async () => {
  const { library, network } = server(150);
  const app = await openApp({ platform: "web", width: 1280, height: 900, clock: {}, network });
  await app.waitFor("text:MARCH 2025");
  await app.scroll("id:assets-wall", 2500);
  await app.waitUntil(() => onScreen(app, library).length > 0 && !app.shows(label(1)));
  const chosen = onScreen(app, library)[0]!;
  await app.press("label:Select");
  await app.press(label(chosen));
  await app.waitFor("text:1 selected");
  const before = place(app, chosen);
  const lists = library.lists;
  library.photos = [1001, ...library.photos];
  // The sidebar asks every five seconds how the Server's work stands.
  await app.waitUntil(() => library.lists > lists, { timeout: 10_000 });
  await app.wait(500);
  expect(place(app, chosen)).toEqual(before);
  // The same photograph is still the one selected.
  await app.waitFor("text:1 selected");
  expect(app.accessibility(label(chosen))?.selected).toBe(true);
  // It is there above, under its month, which the time jump counts too.
  await app.press("label:Clear selection");
  await app.waitFor("text:151");
  await app.press("id:time-jump-trigger");
  await app.press("label:April 2025, 1 assets");
  await app.waitFor("label:Photo: IMG_1001.jpg");
});

test(
  "the wall stays where it is when photographs above are gone, and when the last one loaded is",
  async () => {
    const { app, library } = await scrolled();
    const kept = onScreen(app, library)[0]!;
    const before = place(app, kept);
    await change(
      app,
      library,
      library.photos.filter((n) => n !== library.loaded),
    );
    expect(place(app, kept)).toEqual(before);
    await change(
      app,
      library,
      library.photos.filter((n) => n > 40),
    );
    expect(place(app, kept)).toEqual(before);
  },
  WHILE_ASKED,
);

test(
  "the wall stays where it is when photographs come above while others go",
  async () => {
    const { app, library } = await scrolled();
    const kept = onScreen(app, library)[0]!;
    const before = place(app, kept);
    const last = library.loaded;
    // One comes and one beyond the pages loaded goes; then two come as the last one loaded goes.
    await change(app, library, [1001, ...library.photos.filter((n) => n !== 299)]);
    expect(place(app, kept)).toEqual(before);
    await change(app, library, [1002, 1003, ...library.photos.filter((n) => n !== last)]);
    expect(place(app, kept)).toEqual(before);
    // As many come as go.
    await change(app, library, [...Array.from({ length: 60 }, (_, i) => 1100 + i), ...library.photos.filter((n) => n < 200 || n > 260)]);
    expect(place(app, kept)).toEqual(before);
  },
  WHILE_ASKED,
);

test(
  "the wall stays where it is when photographs of the month on screen come and go",
  async () => {
    const { app, library } = await scrolled();
    const all = library.photos;
    const shown = onScreen(app, library);
    const first = shown[0]!;
    const before = place(app, first)[1];
    // One below the screen, in the same month.
    await change(
      app,
      library,
      all.filter((n) => n !== 115),
    );
    expect(place(app, first)[1]).toBe(before);
    // One above it: the rows fill anew, under the first photograph on screen.
    await change(
      app,
      library,
      all.filter((n) => n !== 62),
    );
    expect(Math.abs(place(app, first)[1]! - before!)).toBeLessThan(app.layout(label(first))!.height);
    // Two on screen go: the others close up, and each opens as itself.
    const [, gone, next, goneToo] = onScreen(app, library) as [number, number, number, number];
    await change(
      app,
      library,
      library.photos.filter((n) => n !== gone && n !== goneToo),
    );
    expect(app.shows(label(gone))).toBe(false);
    await app.press(label(next));
    await app.waitFor(`text:${library.photos.indexOf(next) + 1} of 297`);
  },
  WHILE_ASKED,
);

test("a long import does not load it all into a wall at its top", async () => {
  const { library, network } = server(100);
  const app = await openApp({ platform: "web", width: 1280, height: 900, clock: {}, network });
  await app.waitFor("label:Photo: IMG_1.jpg");
  const lists = library.lists;
  for (let cycle = 1; cycle <= 3; cycle++) {
    library.photos = [...Array.from({ length: 900 }, (_, i) => 1000 * cycle + 1000 - i), ...library.photos];
    await app.wait(6000);
    await app.waitFor(`label:Photo: IMG_${1000 * cycle + 1000}.jpg`);
  }
  expect(library.lists - lists).toBeLessThan(7);
});

test("a page asked for while the wall reads again comes after it", async () => {
  const { library, network } = server(100);
  const app = await openApp({ platform: "web", width: 1280, height: 900, clock: {}, network });
  await app.waitFor("text:MARCH 2025");
  expect(library.loaded).toBe(50);
  library.delay = 3000;
  // Work that leaves every photograph where it was, such as naming a place.
  library.activity = "2025-04-02T10:05:00Z";
  const lists = library.lists;
  await app.waitUntil(() => library.lists > lists, { timeout: 10_000 });
  await app.scroll("id:assets-wall", 1500);
  await app.wait(7000);
  expect(library.loaded).toBe(100);
  await app.scroll("id:assets-wall", 2500);
  await app.waitFor("label:Photo: IMG_100.jpg");
});

test("the wall stays when it cannot be read again", async () => {
  const { library, network } = server(5);
  const app = await openApp({ platform: "web", width: 1280, height: 900, clock: {}, network });
  await app.waitFor("label:Photo: IMG_5.jpg");
  library.down = true;
  library.photos = [1001, ...library.photos];
  const lists = library.lists;
  await app.wait(6000);
  expect(library.lists).toBeGreaterThan(lists);
  expect(app.shows("label:Photo: IMG_5.jpg")).toBe(true);
  library.down = false;
  library.photos = [1002, ...library.photos];
  await app.wait(6000);
  await app.waitFor("label:Photo: IMG_1002.jpg");
});

test("a month jumped to stays the one on screen when photographs come above it", async () => {
  const { library, network } = server(170);
  const app = await openApp({ platform: "web", width: 1280, height: 900, clock: {}, network });
  await app.waitFor("text:MARCH 2025");
  await app.press("id:time-jump-trigger");
  await app.press("label:January 2025, 50 assets");
  await app.waitFor("label:Photo: IMG_121.jpg");
  const before = app.layout("label:Photo: IMG_125.jpg")!;
  library.photos = [1001, 1002, ...library.photos];
  await app.wait(6000);
  await app.waitFor("text:172");
  expect(app.layout("label:Photo: IMG_125.jpg")).toEqual(before);
  expect(app.shows("label:Photo: IMG_120.jpg")).toBe(false);
  await app.waitFor("id:time-jump-banner");
});

test("a like stays with its photograph while the library changes under the viewer", async () => {
  const { library, network } = server(5);
  const app = await openApp({ platform: "web", width: 1280, height: 900, clock: {}, network });
  await app.press("label:Photo: IMG_2.jpg");
  const liked = () => app.accessibility("label:Toggle liked status")?.pressed === "true";
  await app.press("label:Toggle liked status");
  await app.waitUntil(liked);
  library.liked = [2];
  library.photos = [1001, ...library.photos];
  await app.wait(6000);
  expect(app.texts()).toContain("3 of 6");
  expect(liked()).toBe(true);
  await app.keyboard.press("ArrowLeft");
  await app.waitUntil(() => app.texts().includes("2 of 6"));
  expect(liked()).toBe(false);
});

test("an album keeps its name and its wall when it cannot be read again", async () => {
  const { library, network } = server(3);
  let down = false;
  let reads = 0;
  const album = { album_id: 7, album_name: "Trip", asset_count: 3, created_at: "2025-01-01T00:00:00Z" };
  const app = await openApp({
    platform: "web",
    width: 1280,
    height: 900,
    clock: {},
    network: {
      ...network,
      [`GET ${base}/api/v1/albums*`]: (request: { url: string }) => {
        if (!request.url.includes("/albums/7")) return { body: { albums: [album], total: 1 } };
        reads++;
        return down ? { status: 503, body: {} } : { body: album };
      },
    },
  });
  await app.press("label:Albums");
  await app.press("label:Trip");
  await app.waitFor("label:Photo: IMG_1.jpg");
  down = true;
  library.photos = [1001, ...library.photos];
  const before = reads;
  await app.wait(6000);
  expect(reads).toBeGreaterThan(before);
  await app.waitFor("text:Trip");
  await app.waitFor("label:Photo: IMG_1001.jpg");
});

test("every album loaded is still there after the library changed", async () => {
  const { library, network } = server(3);
  const albums = Array.from({ length: 130 }, (_, i) => ({ album_id: i + 1, album_name: `Album ${i + 1}`, asset_count: 1, created_at: "2025-01-01T00:00:00Z" }));
  const asked: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1280,
    height: 900,
    clock: {},
    network: {
      ...network,
      [`GET ${base}/api/v1/albums*`]: (request: { url: string }) => {
        const query = new URL(request.url, "http://localhost").searchParams;
        const offset = Number(query.get("offset"));
        const limit = Number(query.get("limit"));
        asked.push(`${offset}+${limit}`);
        return { body: { albums: albums.slice(offset, offset + limit), total: albums.length } };
      },
    },
  });
  await app.press("label:Albums");
  await app.waitFor("text:Album 1");
  await app.scroll("id:albums-grid", 2500);
  await app.scroll("id:albums-grid", 2500);
  await app.scroll("id:albums-grid", 2500);
  await app.waitFor("text:Album 130");
  asked.length = 0;
  library.photos = [1001, ...library.photos];
  await app.wait(6000);
  expect(asked).toEqual(["0+100", "100+30"]);
  await app.waitFor("text:Album 130");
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
