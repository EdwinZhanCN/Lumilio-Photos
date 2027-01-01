// The Assets wall against stubbed list pages: groups, tiles, paging and
// selection (Phase 3). Thumbnails come from a stub; one fails on purpose.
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
const me = { body: { user_id: 1, username: "admin", display_name: "", role: "admin", permissions: [], is_active: true, created_at: "", updated_at: "" } };
const signedIn = {
  [`GET ${base}/api/v1/setup/status`]: { body: { admin_initialized: true, primary_repository_initialized: true, runtime_state: "ready" } },
  [`GET ${base}/api/v1/auth/csrf`]: { body: { csrfToken: "p" } },
  [`POST ${base}/api/v1/auth/refresh`]: { body: { token: "t", csrfToken: "c" } },
  [`GET ${base}/api/v1/auth/me`]: me,
  [`GET ${base}/api/v1/auth/media-token`]: { body: { token: "mt1", expires_at: "2099-01-01T00:00:00Z" } },
  [`GET ${base}/api/v1/assets/*/thumbnail*`]: { status: 200, headers: { "content-type": "image/svg+xml" }, body: '<svg xmlns="http://www.w3.org/2000/svg" width="3" height="2"/>' },
};

function photo(n: number, taken: string, extra: Record<string, unknown> = {}) {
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
        ...extra,
      },
    },
  };
}

test("the wall shows month groups and tiles, and loads the next page at the end", async () => {
  const offsets: number[] = [];
  const app = await openApp({
    platform: "web",
    width: 1280,
    height: 900,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/list`]: (request: { body?: string | null }) => {
        const body = JSON.parse(request.body ?? "{}");
        offsets.push(body.pagination.offset);
        expect(body.filter).toEqual({ types: ["PHOTO", "VIDEO"] });
        expect(body.stack_mode).toBe("collapsed");
        const page =
          body.pagination.offset === 0
            ? Array.from({ length: 50 }, (_, i) => photo(i + 1, i < 30 ? "2025-03-10T10:00:00Z" : "2025-02-10T10:00:00Z"))
            : [photo(51, "2025-02-01T10:00:00Z"), photo(52, "2024-12-25T10:00:00Z", { type: "VIDEO", mime_type: "video/mp4", duration: 75 })];
        return { body: { items: page, limit: 50, offset: body.pagination.offset, total_visible: 52 } };
      },
    },
  });
  // Date headers are archive labels, drawn upper case (DESIGN.md `label`).
  await app.waitFor("text:MARCH 2025");
  await app.waitFor("text:FEBRUARY 2025");
  await app.waitFor("label:Photo: IMG_1.jpg");
  // Scrolling shows web/'s quiet date hint, then hides it once scrolling settles.
  await app.scroll("id:assets-wall", 1200);
  await app.waitFor("id:scroll-date-hint");
  await app.waitUntil(() => app.count("id:scroll-date-hint") === 0);
  // Scrolling to the end loads the second page into February (20 + 1) and opens December.
  await app.scroll("id:assets-wall", 4000);
  await app.waitFor("text:21");
  await app.scroll("id:assets-wall", 1000);
  await app.waitFor("text:DECEMBER 2024");
  await app.waitFor("label:Video: IMG_52.jpg, 1:15 duration");
  expect(offsets).toEqual([0, 50]);
});

test("a tile says Processing until its thumbnail is made, then shows it by itself; the warning is for one that failed", async () => {
  // Photo 1 is processed while the wall shows, 2 fails while it shows, and 3
  // had failed before.
  const items = [1, 2, 3].map((n) => photo(n, "2025-03-10T10:00:00Z", { status: { state: n === 3 ? "failed" : "processing" }, colors: { average: "#8a7f6b", top: "#9db4c8", bottom: "#4c4a33" } }));
  const assets = items.map((item) => item.media_item.primary_asset);
  const [made, failing, failed] = assets.map((asset) => asset.asset_id) as [string, string, string];
  const states: Record<string, string> = { [made]: "processing", [failing]: "processing", [failed]: "failed" };
  const asked: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    clock: {},
    network: {
      ...signedIn,
      // Late, so the images below fail from their first load.
      [`POST ${base}/api/v1/assets/list`]: { delay: 1000, body: { items, limit: 50, offset: 0, total_visible: 3 } },
      [`GET ${base}/api/v1/assets/00000000-*`]: ({ url }: { url: string }) => {
        const asset = assets.find(({ asset_id }) => url.includes(asset_id))!;
        asked.push(asset.asset_id);
        return { body: { ...asset, status: { state: states[asset.asset_id] } } };
      },
    },
  });
  try {
    // The first load of photo 1's thumbnail and the one after it miss.
    await app.failImages(`*/assets/${made}/thumbnail?size=small&mt=*`);
    await app.failImages(`*/assets/${made}/thumbnail?size=small&retry=1&mt=*`);
    await app.failImages(`*/assets/${failing}/thumbnail*`);
    await app.failImages(`*/assets/${failed}/thumbnail*`);
  } catch (error) {
    // --target web: real images; this test is headless only.
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return;
    throw error;
  }
  type Node = ReturnType<typeof app.layoutTree>[number];
  const inside = (nodes: Node[]): Node[] => nodes.flatMap((node) => [node, ...inside(node.children)]);
  // What a tile shows: its picture fills it, the warning is a small icon.
  const look = (id: string) => {
    const tile = inside(app.layoutTree()).find((node) => node.testID === `asset-${id}`)!;
    const views = inside(tile.children);
    return views.flatMap(({ type, frame }) => (type === "text" ? ["text"] : type === "image" ? [frame.width === tile.frame.width ? "picture" : "icon"] : []));
  };
  const looks = () => [made, failing, failed].map(look);

  await app.waitFor("text:Processing");
  expect(looks()).toEqual([["text"], ["text"], ["icon"]]);
  // A tile waits in its picture's own colours; the one that failed is neutral.
  const field = (id: string) => app.viewStyle(`id:asset-${id}`)?.backgroundColor;
  expect(field(made)).toBe("#8a7f6bff");
  expect(field(failed)).not.toBe("#8a7f6bff");
  // Two seconds on both ask again: 1 is still processed, 2 failed meanwhile.
  states[failing] = "failed";
  await app.wait(2500);
  expect(asked.toSorted()).toEqual([made, failing]);
  expect(looks()).toEqual([["text"], ["icon"], ["icon"]]);
  // Four seconds later 1's thumbnail is there, while other work on it goes on:
  // the picture is drawn over the word, which goes once the picture is loaded
  // (a headless run loads no image, so here it stays).
  await app.wait(4500);
  expect(looks()).toEqual([["text", "picture"], ["icon"], ["icon"]]);
  // Nothing asks any more.
  await app.wait(60_000);
  expect(asked.toSorted()).toEqual([made, made, failing]);
});

test("a section's page stays as it was left while another shows: back to Assets, the wall is there without loading again", async () => {
  const offsets: number[] = [];
  const app = await openApp({
    platform: "web",
    width: 1280,
    height: 900,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/list`]: (request: { body?: string | null }) => {
        offsets.push(JSON.parse(request.body ?? "{}").pagination.offset);
        return { body: { items: Array.from({ length: 3 }, (_, i) => photo(i + 1, "2025-03-10T10:00:00Z")), limit: 50, offset: 0, total_visible: 3 } };
      },
      [`GET ${base}/api/v1/people*`]: { body: { people: [] } },
    },
  });
  await app.waitFor("label:Photo: IMG_1.jpg");
  await app.press("label:Main >> label:People");
  await app.waitFor("text:No people yet");
  // The kept wall is hidden: nothing of it is on screen or pressable.
  expect(app.count("label:Photo: IMG_1.jpg")).toBe(0);
  await app.press("label:Main >> label:Assets");
  await app.waitFor("label:Photo: IMG_1.jpg");
  expect(app.count("text:No people yet")).toBe(0);
  expect(offsets).toEqual([0]);
});

test("an empty library shows the empty state", async () => {
  const app = await openApp({
    platform: "web",
    width: 1280,
    height: 900,
    network: { ...signedIn, [`POST ${base}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } } },
  } as never);
  await app.waitFor("text:No assets yet");
});

test("the header's type switch, sort and scope change the list request, and Select mode selects", async () => {
  const bodies: { filter: Record<string, unknown>; sort_by: string }[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 900,
    network: {
      ...signedIn,
      [`GET ${base}/api/v1/storage/targets`]: {
        body: {
          targets: [
            { id: "repo-p", name: "primary", role: "primary" },
            { id: "repo-f", name: "Family", role: "regular" },
          ],
        },
      },
      [`POST ${base}/api/v1/assets/list`]: (request: { body?: string | null }) => {
        bodies.push(JSON.parse(request.body ?? "{}"));
        return { body: { items: [photo(1, "2025-03-10T10:00:00Z"), photo(2, "2025-03-11T10:00:00Z")], limit: 50, offset: 0, total_visible: 2 } };
      },
    },
  });
  await app.waitFor("label:Photo: IMG_1.jpg");
  await app.press("label:Photos");
  await app.waitUntil(() => bodies.length === 2);
  expect(bodies[1].filter).toEqual({ type: "PHOTO" });
  await app.press("label:Date Captured");
  await app.press("label:Recently Added");
  await app.waitUntil(() => bodies.length === 3);
  expect(bodies[2].sort_by).toBe("recently_added");
  await app.press("label:Gallery scope");
  await app.press("label:Family");
  await app.waitUntil(() => bodies.length === 4);
  expect(bodies[3].filter).toEqual({ type: "PHOTO", repository_id: "repo-f" });
  await app.press("label:Select");
  await app.press("label:Photo: IMG_2.jpg");
  expect(app.accessibility("label:Photo: IMG_2.jpg")?.selected).toBe(true);
  expect(app.accessibility("label:Photo: IMG_1.jpg")?.selected).toBe(false);
});

test("a tile opens the viewer at /assets/:id; arrows page and the bar follows; Close returns", async () => {
  const app = await openApp({
    platform: "web",
    width: 1280,
    height: 900,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/list`]: {
        body: { items: [photo(1, "2025-03-12T10:00:00Z"), photo(2, "2025-03-11T10:00:00Z"), photo(3, "2025-03-10T10:00:00Z")], limit: 50, offset: 0, total_visible: 3 },
      },
    },
  });
  await app.press("label:Photo: IMG_2.jpg");
  await app.waitFor("id:viewer");
  await app.waitFor("text:2 of 3");
  await app.keyboard.press("right");
  await app.waitFor("text:3 of 3");
  await app.press("label:Previous");
  await app.waitFor("text:2 of 3");
  await app.press("label:Close");
  await app.waitFor("text:/^Assets$/");
  expect(app.count("id:viewer")).toBe(0);
});

test("the pager keeps the photo shown in place as the info panel opens and closes; Home and End go to the ends", async () => {
  const app = await openApp({
    platform: "web",
    width: 1280,
    height: 900,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/list`]: {
        body: { items: Array.from({ length: 50 }, (_, i) => photo(i + 1, "2025-03-10T10:00:00Z")), limit: 50, offset: 0, total_visible: 50 },
      },
      [`GET ${base}/api/v1/assets/*/tags`]: { body: { tags: [] } },
      [`GET ${base}/api/v1/assets/*`]: (request: { url: string }) => ({
        body: { placement: { repository_id: "r1", repository_name: "Family", is_primary: false, path: `2025/${request.url.split("/").pop()!.slice(-2)}.jpg` } },
      }),
    },
  });
  await app.press("label:Photo: IMG_2.jpg");
  await app.waitFor("text:2 of 50");
  // Deep in the pager, past pages it never laid out: their place changes
  // with the stage's width while the scroll offset stays.
  await app.keyboard.press("end");
  await app.waitFor("text:50 of 50");
  // The page shown fills the stage exactly, whatever the stage's width.
  const inPlace = () => {
    const stage = app.layout("id:viewer");
    const page = app.layout("id:viewer-page-49");
    return Boolean(stage && page && Math.abs(page.x - stage.x) < 1 && Math.abs(page.width - stage.width) < 1);
  };
  await app.waitUntil(inPlace);
  await app.press("label:Toggle asset information");
  await app.waitFor("id:viewer-info");
  await app.waitUntil(inPlace);
  // Where the file is: the Repository and the path in it.
  await app.waitFor("id:viewer-info >> text:Family");
  await app.waitUntil(() => app.texts().includes("2025/50.jpg"));
  await app.press("label:Toggle asset information");
  await app.waitUntil(() => app.count("id:viewer-info") === 0);
  await app.waitUntil(inPlace);
  await app.keyboard.press("home");
  await app.waitFor("text:1 of 50");
});

test("into an asset and back: the viewer takes the tile's shared element, and paging leaves it", async () => {
  // The move itself is native (nsh-core shared.rs) and headless frames are
  // layout frames; this holds who carries the element's key.
  const app = await openApp({
    platform: "web",
    width: 1280,
    height: 900,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/list`]: {
        body: { items: [photo(1, "2025-03-12T10:00:00Z"), photo(2, "2025-03-11T10:00:00Z"), photo(3, "2025-03-10T10:00:00Z")], limit: 50, offset: 0, total_visible: 3 },
      },
    },
  });
  await app.press("label:Photo: IMG_2.jpg");
  await app.waitFor("id:viewer");
  await app.waitFor("id:viewer-hero");
  await app.keyboard.press("right");
  await app.waitFor("text:3 of 3");
  expect(app.count("id:viewer-hero")).toBe(0);
  await app.press("label:Close");
  await app.waitFor("id:viewer", { state: "gone" });
});

test("a closing viewer fades over the wall without holding it: the next tile opens at once", async () => {
  const app = await openApp({
    platform: "web",
    width: 1280,
    height: 900,
    // A paused manual clock holds the exit fade where it stands.
    clock: {},
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/list`]: {
        body: { items: [photo(1, "2025-03-12T10:00:00Z"), photo(2, "2025-03-11T10:00:00Z"), photo(3, "2025-03-10T10:00:00Z")], limit: 50, offset: 0, total_visible: 3 },
      },
    },
  });
  await app.press("label:Photo: IMG_2.jpg");
  await app.waitFor("text:2 of 3");
  try {
    app.clock!.pause();
  } catch (error) {
    // A paused clock is headless-only under --target web for now (nsh 0.10).
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED" || /is unsupported here/.test(String(error))) return;
    throw error;
  }
  await app.press("label:Close");
  // The popped page can still be fading while the wall takes presses.
  expect(app.count("id:viewer")).toBe(0);
  await app.press("label:Photo: IMG_3.jpg");
  await app.waitFor("text:3 of 3");
  expect(app.count("id:viewer")).toBe(1);
});

test("Filters applies a draft, shows chips, and a chip removes its filter", async () => {
  const bodies: { filter: Record<string, unknown> }[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1100,
    network: {
      ...signedIn,
      [`GET ${base}/api/v1/assets/filter-options`]: { body: { camera_models: ["X-T5"], lenses: [] } },
      [`GET ${base}/api/v1/assets/tags*`]: { body: { tags: [] } },
      [`POST ${base}/api/v1/assets/list`]: (request: { body?: string | null }) => {
        bodies.push(JSON.parse(request.body ?? "{}"));
        return { body: { items: [photo(1, "2025-03-10T10:00:00Z")], limit: 50, offset: 0, total_visible: 1 } };
      },
    },
  });
  await app.waitFor("label:Photo: IMG_1.jpg");
  await app.press("label:Filters");
  await app.waitFor("id:filter-tool");
  await app.press("label:Liked");
  await app.type("label:Enter text...", "IMG");
  await app.press("label:Apply");
  await app.waitUntil(() => bodies.length === 2);
  expect(bodies[1].filter).toMatchObject({ liked: true, filename: { operator: "contains", value: "IMG" }, types: ["PHOTO", "VIDEO"] });
  await app.waitFor("label:Remove filter: IMG");
  await app.press("label:Remove filter: Liked");
  await app.waitUntil(() => bodies.length === 3);
  expect(bodies[2].filter).toEqual({ filename: { operator: "contains", value: "IMG" }, types: ["PHOTO", "VIDEO"] });
});

test("the top bar searches: ?q= runs /assets/search, a chip shows the query, and best matches lead", async () => {
  const searches: Record<string, unknown>[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [photo(1, "2025-03-10T10:00:00Z")], limit: 50, offset: 0, total_visible: 1 } },
      [`POST ${base}/api/v1/assets/search`]: (request: { body?: string | null }) => {
        searches.push(JSON.parse(request.body ?? "{}"));
        return {
          body: {
            top_items: [photo(7, "2025-01-01T10:00:00Z"), photo(8, "2025-01-01T10:00:00Z")],
            top_results_meta: { enabled: true, degraded: false, source_types: ["semantic"] },
            result_items: [photo(9, "2025-01-01T10:00:00Z")],
            results_total_visible: 1,
            limit: 50,
            offset: 0,
          },
        };
      },
    },
  });
  await app.waitFor("label:Photo: IMG_1.jpg");
  await app.type("label:Search assets", "red door");
  await app.submit("label:Search assets");
  await app.waitUntil(() => searches.length === 1);
  expect(searches[0]).toMatchObject({ query: "red door", top_results_limit: 9, enhancement_mode: "auto", filter: { types: ["PHOTO", "VIDEO"] } });
  await app.waitFor("label:Photo: IMG_7.jpg");
  await app.waitFor("label:Photo: IMG_9.jpg");
  await app.waitFor("label:Remove search: red door");
  await app.press("label:Remove search: red door");
  await app.waitFor("label:Photo: IMG_1.jpg");
});

test("Move to Trash runs at once and Undo restores; the Trash restores and deletes permanently after confirming", async () => {
  const calls: string[] = [];
  const record = (name: string) => (request: { body?: string | null }) => {
    calls.push(`${name} ${JSON.stringify(JSON.parse(request.body ?? "{}").asset_ids)}`);
    return { body: { assets: 1, files: 1 } };
  };
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      [`GET ${base}/api/v1/assets/trash-holds*`]: { body: { asset_ids: [], count: 0, retention_days: 30 } },
      ...signedIn,
      [`POST ${base}/api/v1/assets/list`]: (request: { body?: string | null }) => {
        const trashed = JSON.parse(request.body ?? "{}").filter?.lifecycle_state === "trashed";
        return {
          body: { items: trashed ? [photo(5, "2025-03-10T10:00:00Z")] : [photo(1, "2025-03-10T10:00:00Z"), photo(2, "2025-03-11T10:00:00Z")], limit: 50, offset: 0, total_visible: trashed ? 1 : 2 },
        };
      },
      [`POST ${base}/api/v1/assets/trash`]: record("trash"),
      [`POST ${base}/api/v1/assets/restore`]: record("restore"),
      [`POST ${base}/api/v1/assets/delete-permanently`]: record("delete"),
    },
  });
  await app.waitFor("label:Photo: IMG_1.jpg");
  await app.press("label:Select");
  await app.press("label:Photo: IMG_1.jpg");
  await app.waitFor("text:1 selected");
  await app.press("label:Actions");
  await app.press("label:Move to Trash");
  await app.waitFor("text:Moved 1 asset to Trash.");
  // Past the toast's entering transition, as a person's press would be.
  await app.wait(400);
  await app.press("label:Undo");
  await app.waitUntil(() => calls.length === 2);
  const id1 = '["00000000-0000-4000-8000-000000000001"]';
  expect(calls).toEqual([`trash ${id1}`, `restore ${id1}`]);

  await app.press("label:Trash");
  await app.waitFor("text:Trashed assets can be restored for 30 days, then they are deleted permanently.");
  await app.press("label:Select");
  await app.press("label:Photo: IMG_5.jpg");
  await app.press("label:Restore 1 asset");
  await app.waitFor("text:Restored 1 asset.");
  await app.press("label:Select");
  await app.press("label:Photo: IMG_5.jpg");
  await app.press("label:Delete permanently");
  await app.waitFor("text:Delete 1 asset permanently?");
  expect(calls.length).toBe(3);
  await app.press("role:alertdialog >> label:Delete permanently");
  await app.waitUntil(() => calls.length === 4);
  const id5 = '["00000000-0000-4000-8000-000000000005"]';
  expect(calls.slice(2)).toEqual([`restore ${id5}`, `delete ${id5}`]);
});

test("the time jump opens the wall at an unloaded month's offset, and Back to latest returns", async () => {
  const offsets: number[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/timeline`]: {
        body: {
          buckets: [
            { month: "2025-03", count: 50, offset: 0 },
            { month: "2024-12", count: 2, offset: 50 },
          ],
          total_visible: 52,
        },
      },
      [`POST ${base}/api/v1/assets/list`]: (request: { body?: string | null }) => {
        const offset = JSON.parse(request.body ?? "{}").pagination.offset;
        offsets.push(offset);
        const items = offset === 50 ? [photo(51, "2024-12-25T10:00:00Z"), photo(52, "2024-12-24T10:00:00Z")] : Array.from({ length: 50 }, (_, i) => photo(i + 1, "2025-03-10T10:00:00Z"));
        return { body: { items, limit: 50, offset, total_visible: 52 } };
      },
    },
  });
  await app.waitFor("label:Photo: IMG_1.jpg");
  await app.press("label:Jump to month");
  await app.waitFor("id:time-jump-matrix");
  await app.press("label:December 2024, 2 assets");
  await app.waitFor("text:Viewing from December 2024");
  await app.waitFor("label:Photo: IMG_51.jpg");
  expect(offsets).toEqual([0, 50]);
  await app.press("label:Back to latest");
  await app.waitFor("label:Photo: IMG_1.jpg");
  expect(offsets).toEqual([0, 50, 0]);
});

test("Actions → Set Rating → Rating 5 rates every selected asset", async () => {
  const puts: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [photo(1, "2025-03-10T10:00:00Z"), photo(2, "2025-03-11T10:00:00Z")], limit: 50, offset: 0, total_visible: 2 } },
      [`PUT ${base}/api/v1/assets/*/rating`]: (request: { url: string; body?: string | null }) => {
        puts.push(`${request.url.split("/assets/")[1]} ${request.body}`);
        return { body: { message: "ok" } };
      },
    },
  });
  await app.waitFor("label:Photo: IMG_1.jpg");
  await app.press("label:Select");
  await app.press("label:Photo: IMG_1.jpg");
  await app.press("label:Photo: IMG_2.jpg");
  await app.waitFor("text:2 selected");
  await app.press("label:Actions");
  await app.press("label:Set Rating");
  await app.press("label:Rating 5");
  await app.waitFor("text:Updated 2 assets.");
  expect(puts.toSorted()).toEqual(['00000000-0000-4000-8000-000000000001/rating {"rating":5}', '00000000-0000-4000-8000-000000000002/rating {"rating":5}']);
});

test("the viewer's info panel shows the facts, saves the rating, and the heart likes", async () => {
  const puts: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/list`]: {
        body: {
          items: [
            photo(1, "2025-03-10T10:00:00Z", {
              file_size: 2_400_000,
              specific_metadata: { camera_make: "FUJIFILM", camera_model: "X-T5", iso_speed: 200, f_number: 2.8, focal_length: 35 },
            }),
          ],
          limit: 50,
          offset: 0,
          total_visible: 1,
        },
      },
      [`GET ${base}/api/v1/assets/*/tags`]: {
        body: {
          tags: [
            { tag_id: 1, tag_name: "beach", source: "user" },
            { tag_id: 2, tag_name: "sea", source: "ai" },
          ],
        },
      },
      [`PUT ${base}/api/v1/assets/*`]: (request: { url: string; body?: string | null }) => {
        puts.push(`${request.url.split("/").pop()} ${request.body}`);
        return { body: { message: "ok" } };
      },
    },
  });
  await app.press("label:Photo: IMG_1.jpg");
  await app.waitFor("id:viewer");
  await app.press("label:Toggle asset information");
  await app.waitFor("id:viewer-info");
  await app.waitFor("text:FUJIFILM X-T5");
  await app.waitFor("text:6.0 MP");
  await app.waitFor("text:ƒ2.8");
  // web/'s TagList: every tag is a badge; hand-added ones are managed in its popover.
  await app.waitFor("text:beach");
  await app.waitFor("text:sea");
  await app.press("label:4 stars");
  await app.press("label:Toggle liked status");
  await app.waitUntil(() => puts.length === 2);
  expect(puts.toSorted()).toEqual(['like {"liked":true}', 'rating {"rating":4}']);
});

test("the viewer's bar is web/'s: Download offers the original and Export photo, More offers Similar, and Export photo saves the Server's export", async () => {
  const downloads: { url?: string; filename?: string }[] = [];
  const network = {
    ...signedIn,
    [`POST ${base}/api/v1/assets/list`]: { body: { items: [photo(1, "2025-03-10T10:00:00Z")], limit: 50, offset: 0, total_visible: 1 } },
    [`GET ${base}/api/v1/assets/*/tags`]: { body: { tags: [] } },
  };
  let app;
  let headless = true;
  try {
    app = await open("./App.tsx", {
      platform: "web",
      width: 1400,
      height: 1000,
      network,
      host: { handlers: { ...locks.handlers, "download.fetch": (data: unknown) => (downloads.push(data as never), "IMG_1.jpg") } },
    });
  } catch (error) {
    if ((error as { code?: string }).code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
    headless = false;
    app = await open("./App.tsx", { platform: "web", width: 1400, height: 1000, network });
  }
  await app.press("label:Photo: IMG_1.jpg");
  await app.waitFor("id:viewer");
  // Ask, favourite, share, edit, download, info, more; Similar is in More (web/'s order).
  for (const label of ["Ask Lumi about this asset", "Toggle liked status", "Share", "Download", "Toggle asset information", "More actions"]) await app.waitFor(`label:${label}`);
  expect(app.count("id:viewer >> label:Similar")).toBe(0);
  await app.press("label:More actions");
  for (const label of ["Add to album", "Similar", "View Original in New Tab", "Retry Processing", "Move to Trash"]) await app.waitFor(`label:${label}`);
  await app.keyboard.press("escape");
  await app.waitFor("label:Add to album", { state: "gone" });
  await app.waitFor("id:viewer");
  await app.press("label:Download");
  await app.waitFor("label:Download Original");
  await app.press("label:Export photo");
  await app.waitFor("text:Exports this photo without Studio edits.");
  if (!headless) return;
  await app.press("label:Export");
  await app.waitUntil(() => downloads.length === 1);
  expect(downloads[0].url).toContain("/api/v1/assets/00000000-0000-4000-8000-000000000001/export?format=jpeg&quality=");
  expect(downloads[0].filename).toBe("IMG_1-lumilio.jpg");
  await app.waitFor("text:Exports this photo without Studio edits.", { state: "gone" });
});

test("the viewer's info shows the OCR text and the BioCLIP field guide with its reference", async () => {
  const references: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [photo(1, "2025-03-10T10:00:00Z")], limit: 50, offset: 0, total_visible: 1 } },
      [`GET ${base}/api/v1/assets/*/tags`]: { body: { tags: [] } },
      [`GET ${base}/api/v1/assets/00000000-0000-4000-8000-000000000001*`]: (request: { url: string }) =>
        request.url.includes("include_species=true")
          ? {
              body: {
                asset_id: "00000000-0000-4000-8000-000000000001",
                species_predictions: [{ label: "Animalia / Chordata / Mammalia / Artiodactyla / Cervidae / Rucervus / duvaucelii / Barasingha", score: 0.94 }],
              },
            }
          : { body: { asset_id: "00000000-0000-4000-8000-000000000001", ocr_result: { model_id: "ocr", total_count: 2, text_items: [{ text_content: "Harbour Road" }, { text_content: "Exit 4" }] } } },
      [`GET ${base}/api/v1/species/reference*`]: (request: { url: string }) => {
        references.push(request.url.split("?")[1] ?? "");
        return { body: { common_name: "Barasingha", scientific_name: "Rucervus duvaucelii", wikipedia_summary: "A deer of the Indian subcontinent." } };
      },
    },
  });
  await app.press("label:Photo: IMG_1.jpg");
  await app.waitFor("id:viewer");
  await app.press("label:Toggle asset information");
  await app.waitFor("text:Harbour Road");
  await app.waitFor("text:Exit 4");
  await app.waitFor("text:Barasingha");
  await app.waitFor("text:0.94");
  await app.waitFor("text:Cervidae");
  await app.press("label:Reference");
  await app.waitFor("text:A deer of the Indian subcontinent.");
  expect(references[0]).toContain("scientific_name=Rucervus");
});

test("Add tags creates and applies a tag to the selection, and Add to Album adds it", async () => {
  const posts: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [photo(1, "2025-03-10T10:00:00Z"), photo(2, "2025-03-11T10:00:00Z")], limit: 50, offset: 0, total_visible: 2 } },
      [`GET ${base}/api/v1/assets/tags*`]: { body: { tags: [{ tag_id: 3, tag_name: "beach" }] } },
      [`GET ${base}/api/v1/albums*`]: { body: { albums: [{ album_id: 7, album_name: "Holiday", asset_count: 4 }], limit: 100, offset: 0 } },
      [`POST ${base}/api/v1/assets/*/tags`]: (request: { url: string; body?: string | null }) => {
        posts.push(`tag ${request.url.split("/assets/")[1].split("/")[0].slice(-1)} ${request.body}`);
        return { body: {} };
      },
      [`POST ${base}/api/v1/albums/*/assets/*`]: (request: { url: string }) => {
        posts.push(`album ${request.url.split("/albums/")[1]}`.replace(/00000000-0000-4000-8000-0+/, ""));
        return { body: {} };
      },
    },
  });
  await app.waitFor("label:Photo: IMG_1.jpg");
  await app.press("label:Select");
  await app.press("label:Photo: IMG_1.jpg");
  await app.press("label:Photo: IMG_2.jpg");
  await app.press("label:Actions");
  await app.press("label:Add tags");
  await app.waitFor("text:Add tags to 2 selected assets.");
  await app.type("label:Search or create tags…", "trip");
  await app.press('label:Create "trip"');
  await app.press("label:Apply 1 tags");
  await app.waitFor("text:Added tags to 2 assets.");
  expect(posts.toSorted()).toEqual(['tag 1 {"tag_name":"trip"}', 'tag 2 {"tag_name":"trip"}']);

  await app.press("label:Select");
  await app.press("label:Photo: IMG_1.jpg");
  await app.press("label:Actions");
  await app.press("label:Add to Album");
  await app.waitFor("text:Holiday");
  await app.press("label:Add");
  await app.waitFor("text:Added 1 asset to album.");
  expect(posts.filter((entry) => entry.startsWith("album"))).toEqual(["album 7/assets/1"]);
});

test("a stack's badge opens its members in the viewer, with a filmstrip to move between them", async () => {
  const cover = photo(10, "2025-03-12T10:00:00Z").media_item;
  const member = (n: number) => ({ ...photo(n, "2025-03-12T10:00:00Z").media_item.primary_asset, original_filename: `BURST_${n}.jpg` });
  const stack = {
    id: "stack:s1",
    type: "stack",
    stack: { stack_id: "s1", stack_kind: "burst", cover, members: [10, 11, 12].map((n) => ({ media_item_id: `m${n}`, primary_asset_id: `00000000-0000-4000-8000-0000000000${n}` })) },
  };
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [stack], limit: 50, offset: 0, total_visible: 1 } },
      [`GET ${base}/api/v1/assets/*/stack`]: {
        body: { stack: { stack_id: "s1", members: [12, 10, 11].map((n, i) => ({ media_item_id: `m${n}`, primary_asset_id: `00000000-0000-4000-8000-0000000000${n}`, position: [2, 0, 1][i] })) } },
      },
      [`GET ${base}/api/v1/assets/00000000-0000-4000-8000-000000000011`]: { body: member(11) },
      [`GET ${base}/api/v1/assets/00000000-0000-4000-8000-000000000012`]: { body: member(12) },
      [`GET ${base}/api/v1/assets/*/tags`]: { body: { tags: [] } },
    },
  });
  await app.press("label:View 3 related assets");
  await app.waitFor("id:viewer");
  // The members in their positions: the cover first, then 11, then 12.
  expect(app.count("label:Stack >> role:button")).toBe(3);
  await app.waitFor("text:1 of 3");
  await app.press("label:Stack >> label:BURST_12.jpg");
  await app.waitFor("text:3 of 3");
  // The stack is a Carousel: the arrows step through its members too.
  await app.keyboard.press("left");
  await app.waitFor("text:2 of 3");
  await app.press("label:Close");
  expect(app.count("id:viewer")).toBe(0);
});

test("a stack tile shows its member count, and Stack selected stacks the selection", async () => {
  const stacked: string[] = [];
  const cover = photo(10, "2025-03-12T10:00:00Z").media_item;
  const stack = {
    id: "stack:s1",
    type: "stack",
    stack: {
      stack_id: "s1",
      stack_kind: "burst",
      cover,
      members: [10, 11, 12].map((n) => ({ media_item_id: `m${n}`, primary_asset_id: `00000000-0000-4000-8000-0000000000${n}` })),
    },
  };
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [stack, photo(1, "2025-03-10T10:00:00Z"), photo(2, "2025-03-11T10:00:00Z")], limit: 50, offset: 0, total_visible: 3 } },
      [`POST ${base}/api/v1/assets/stacks`]: (request: { body?: string | null }) => {
        stacked.push(request.body ?? "");
        return { body: {} };
      },
    },
  });
  await app.waitFor("label:View 3 related assets");
  await app.press("label:Select");
  await app.press("label:Photo: IMG_1.jpg");
  await app.press("label:Photo: IMG_2.jpg");
  await app.press("label:Actions");
  await app.press("label:Stack selected");
  await app.waitFor("text:Stacked 2 assets.");
  expect(JSON.parse(stacked[0]).asset_ids.toSorted()).toEqual(["00000000-0000-4000-8000-000000000001", "00000000-0000-4000-8000-000000000002"]);
});

test("Upload sends the chosen files to the chosen Repository, the tray reports them, and the wall reloads", async () => {
  const forms: unknown[] = [];
  let lists = 0;
  let operationsAsked = 0;
  const handlers = {
    "locks.acquire": "1",
    "locks.release": null,
    "files.pick": {
      files: [
        { id: "f1", name: "beach.jpg", path: "beach.jpg", size: 2048, type: "image/jpeg" },
        { id: "f2", name: "notes.txt", path: "notes.txt", size: 10, type: "text/plain" },
      ],
    },
    "files.release": null,
    "files.hash": "hash-f1",
    "upload.form": (data: unknown) => {
      forms.push(data);
      const part = (data as { parts: { name: string }[] }).parts[0].name;
      return { status: 200, body: { results: [{ success: true, receipt_id: "r1", session_id: part.slice("single_".length), file_name: "beach.jpg", content_hash: "hash-f1", status: "processing" }] } };
    },
  };
  let app;
  try {
    app = await open("./App.tsx", {
      platform: "web",
      width: 1400,
      height: 1000,
      host: { handlers },
      network: {
        ...signedIn,
        // A reachable Server: an unreachable one blocks the upload (web/'s offline reason).
        [`GET ${base}/api/v1/health`]: { body: { status: "ok" } },
        // The Server admits uploads to both (web/'s upload gate reads its decision).
        [`GET ${base}/api/v1/storage/targets`]: {
          body: {
            targets: [
              { id: "repo-p", name: "primary", role: "primary", upload: { allowed: true, reasons: [] } },
              { id: "repo-f", name: "Family", role: "regular", upload: { allowed: true, reasons: [] } },
            ],
          },
        },
        [`GET ${base}/api/v1/assets/batch/config`]: { body: { chunk_size: 5242880, max_concurrent: 2, max_in_flight_requests: 3, memory_buffer: 0, merge_concurrency: 1 } },
        [`GET ${base}/api/v1/assets/batch/operations*`]: () => {
          operationsAsked++;
          return { body: { operations: [{ receipt_id: "r1", terminal: true, success: true, status: "completed" }] } };
        },
        [`POST ${base}/api/v1/assets/list`]: () => {
          lists++;
          return { body: { items: [photo(1, "2025-03-10T10:00:00Z")], limit: 50, offset: 0, total_visible: 1 } };
        },
      },
    });
  } catch (error) {
    // --target web: the real host.js picks and sends; this test is headless only.
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return;
    throw error;
  }
  await app.waitFor("label:Photo: IMG_1.jpg");
  await app.press("label:Upload");
  await app.press("label:Repository");
  await app.press("label:Family");
  await app.press("label:Choose files");
  await app.waitFor("text:1 file, 2 KB, is ready to upload.");
  await app.waitFor("text:1 file was left out because its format is not supported.");
  await app.press("role:dialog >> label:Upload");
  await app.waitFor("text:/^1 file uploaded in /");
  expect(forms).toHaveLength(1);
  expect((forms[0] as { fields: unknown }).fields).toEqual({ repository_id: "repo-f" });
  expect(operationsAsked).toBeGreaterThan(0);
  await app.waitUntil(() => lists === 2);
});

test("the viewer's More actions moves the photo to Trash after confirming over the deletion preview", async () => {
  const deleted: string[] = [];
  const previewed: string[] = [];
  let failNext = true;
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      ...signedIn,
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [photo(1, "2025-03-10T10:00:00Z")], limit: 50, offset: 0, total_visible: 1 } },
      [`POST ${base}/api/v1/assets/delete-impact`]: (request: { body?: string | null }) => {
        previewed.push(request.body ?? "");
        return { body: { assets: 1, files: 2, bytes: 2048, repositories: [{ name: "Family" }], retention_days: 30 } };
      },
      [`DELETE ${base}/api/v1/assets/*`]: (request: { url: string }) => {
        // web/'s test: a failure stays in the dialog; the second try goes through.
        if (failNext) {
          failNext = false;
          return { status: 500, body: { title: "fixture failure" } };
        }
        deleted.push(request.url.split("/").pop()!);
        return { body: { message: "ok" } };
      },
    },
  });
  await app.press("label:Photo: IMG_1.jpg");
  await app.waitFor("label:Asset viewer");
  await app.press("label:More actions");
  await app.press("label:Move to Trash");
  await app.waitFor('text:Move "IMG_1.jpg" to Trash?');
  // The preview: two files, 2 KB, in Family, kept 30 days.
  await app.waitFor("text:2 KB");
  await app.waitFor("text:Family");
  await app.waitFor("text:Files move to the Trash and can be restored for 30 days. After that they are permanently deleted.");
  expect(JSON.parse(previewed[0]).asset_ids).toEqual(["00000000-0000-4000-8000-000000000001"]);
  expect(deleted).toEqual([]);
  await app.press("role:alertdialog >> label:Move to Trash");
  await app.waitFor("role:alertdialog >> role:alert");
  expect(app.count("role:alertdialog")).toBe(1);
  await app.press("role:alertdialog >> label:Move to Trash");
  await app.waitUntil(() => deleted.length === 1);
  expect(deleted).toEqual(["00000000-0000-4000-8000-000000000001"]);
  await app.waitFor("id:viewer", { state: "gone" });
});

test("files dropped onto the app upload to the Repository used last", async () => {
  const forms: { fields: Record<string, string> }[] = [];
  const handlers = {
    "locks.acquire": "1",
    "locks.release": null,
    "files.release": null,
    "files.hash": "h",
    "upload.form": (data: unknown) => {
      forms.push(data as { fields: Record<string, string> });
      const part = (data as { parts: { name: string }[] }).parts[0].name;
      return { status: 200, body: { results: [{ success: true, receipt_id: "r9", session_id: part.slice("single_".length), file_name: "drop.jpg", content_hash: "h", status: "processing" }] } };
    },
  };
  let app;
  try {
    app = await open("./App.tsx", {
      platform: "web",
      width: 1400,
      height: 1000,
      host: { handlers },
      // The Repository the person uploaded to last.
      storage: { "pref:uploadRepositoryId": JSON.stringify("repo-f") },
      network: {
        ...signedIn,
        // A reachable Server: a drop while it does not answer is kept as blocked (web/'s offline reason).
        [`GET ${base}/api/v1/health`]: { body: { status: "ok" } },
        [`GET ${base}/api/v1/assets/batch/config`]: { body: { chunk_size: 5242880, max_concurrent: 2, max_in_flight_requests: 3, memory_buffer: 0, merge_concurrency: 1 } },
        [`GET ${base}/api/v1/assets/batch/operations*`]: { body: { operations: [{ receipt_id: "r9", terminal: true, success: true, status: "completed" }] } },
        [`POST ${base}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
      },
    });
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return;
    throw error;
  }
  await app.waitFor("text:No assets yet");
  await app.host.send("files.dropped", { files: [{ id: "d1", name: "drop.jpg", path: "drop.jpg", size: 100, type: "image/jpeg" }] });
  await app.waitFor("text:/^1 file uploaded in /");
  expect(forms[0].fields).toEqual({ repository_id: "repo-f" });
});

test("Agent selection chips exclude one send and return in the panel", async () => {
  const bodies: string[] = [];
  const items = [1, 2].map((n) => photo(n, "2025-03-10T10:00:00Z"));
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 900,
    network: {
      ...signedIn,
      // The island offers the Agent only when the Server says it is ready (web/'s capability gate).
      [`GET ${base}/api/v1/capabilities`]: { body: { llm: { availability: "ready", agent_enabled: true, configured: true }, ml: { tasks: {} } } },
      [`POST ${base}/api/v1/assets/list`]: { body: { items, total_visible: 2, offset: 0, limit: 50 } },
      [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [], total_visible: 2 } },
      [`POST ${base}/api/v1/agent/chat`]: (request: { body?: string | null }) => {
        bodies.push(request.body ?? "");
        return { status: 200, headers: { "content-type": "text/event-stream" }, body: 'event: message\ndata: {"output":"Received"}\n\nevent: done\ndata: {}\n\n' };
      },
    },
  });
  await app.waitFor("label:Photo: IMG_1.jpg");
  await app.press("label:Select");
  await app.press("label:Photo: IMG_1.jpg");
  await app.press("label:Ask Lumi");
  await app.press("label:Remove 1 selected");
  await app.type("label:Ask Lumi", "no context");
  await app.press("label:Send");
  await app.waitUntil(() => bodies.length === 1);
  expect(JSON.parse(bodies[0]!).context).toBe(undefined);
  await app.press("label:Show the steps");
  await app.press("label:Open in the Agent panel");
  await app.waitFor("label:Remove 1 selected");
  await app.type("label:Message to Lumi Agent", "selection");
  await app.press("label:Send");
  await app.waitUntil(() => bodies.length === 2);
  expect(JSON.parse(bodies[1]!).context).toEqual([{ type: "selection", label: "1 selected", asset_ids: [items[0]!.media_item.primary_asset.asset_id] }]);
});

test("the open viewer contributes the current photo until it closes", async () => {
  const bodies: string[] = [];
  const items = [1, 2].map((n) => photo(n, "2025-03-10T10:00:00Z"));
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 900,
    network: {
      ...signedIn,
      // The island offers the Agent only when the Server says it is ready (web/'s capability gate).
      [`GET ${base}/api/v1/capabilities`]: { body: { llm: { availability: "ready", agent_enabled: true, configured: true }, ml: { tasks: {} } } },
      [`POST ${base}/api/v1/assets/list`]: { body: { items, total_visible: 2, offset: 0, limit: 50 } },
      [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [], total_visible: 2 } },
      [`POST ${base}/api/v1/agent/chat`]: (request: { body?: string | null }) => {
        bodies.push(request.body ?? "");
        return { status: 200, headers: { "content-type": "text/event-stream" }, body: 'event: message\ndata: {"output":"Received"}\n\nevent: done\ndata: {}\n\n' };
      },
    },
  });
  await app.press("label:Photo: IMG_1.jpg");
  await app.press("label:Ask Lumi about this asset");
  await app.waitFor("label:Remove Viewing asset");
  await app.keyboard.press("right");
  await app.waitFor("text:2 of 2");
  await app.type("label:Message to Lumi Agent", "describe");
  await app.press("label:Send");
  await app.waitUntil(() => bodies.length === 1);
  expect(JSON.parse(bodies[0]!).context).toEqual([{ type: "viewing", label: "Viewing asset", asset_ids: [items[1]!.media_item.primary_asset.asset_id] }]);
  await app.press("label:Lumi Agent >> label:Close");
  await app.press("label:Close");
  await app.waitFor("id:viewer", { state: "gone" });
  await app.press("label:Ask Lumi");
  await app.waitFor("label:Remove Viewing asset", { state: "gone" });
});
