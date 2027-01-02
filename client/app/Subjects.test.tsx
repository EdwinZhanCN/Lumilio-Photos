// Subjects against a stubbed Server: the list beside the map, a subject
// chosen on either, its name put right, hidden, saved as an album, its wall,
// an asset opened from the map and closed back to it, assets that join the
// map, and what the page says while there is no map.
import { expect, open, test } from "nsh/test";

const base = "*";
type Options = NonNullable<Parameters<typeof open>[1]>;
async function openApp(options: Options) {
  try {
    return await open("./App.tsx", { ...options, host: { handlers: { "locks.acquire": "1", "locks.release": null } } });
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
  [`POST ${base}/api/v1/assets/list`]: { body: { items: [], limit: 50, offset: 0, total_visible: 0 } },
};
const id = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, "0")}`;

/** `side` × `side` assets in a grid: the left of it is the beach, with the waves at its top, the right has no name. */
function meaningMap(side = 11) {
  const place = (at: number) => Math.round(((at + 0.5) / side) * 1_000_000);
  const assets = Array.from({ length: side * side }, (_, n) => ({ x: place(n % side), y: place(Math.floor(n / side)) }));
  const box = (min_x: number, max_x: number, max_y = 1_000_000) => ({ min_x, max_x, min_y: 0, max_y, x: (min_x + max_x) / 2, y: max_y / 2, count: max_x === 1_000_000 ? 55 : 66, level: 0 });
  return {
    revision: 3,
    cursor: 121,
    regions: [
      { id: id(901), hidden: false, name: { en: "Beach", zh: "海滩" }, ...box(0, 545_000) },
      { id: id(902), hidden: false, ...box(545_000, 1_000_000) },
      { id: id(903), parent_id: id(901), hidden: false, name: { en: "Waves", zh: "海浪" }, ...box(0, 545_000, 450_000), level: 1, count: 30 },
    ],
    assets: {
      ids: assets.map((_, n) => id(n)),
      x: assets.map(({ x }) => x),
      y: assets.map(({ y }) => y),
      colors: assets.map((_, n) => (n ? 0x336699 : -1)),
      regions: assets.map(({ x, y }) => (x > 550_000 ? 1 : y < 450_000 ? 2 : 0)),
    },
  };
}

/** An asset as a wall lists it. */
function listed(n: number) {
  const taken = "2025-03-01T10:00:00Z";
  return {
    id: `media:${id(n)}`,
    type: "media_item",
    media_item: {
      media_item_id: id(n),
      media_kind: "photo",
      composition: { component_count: 1, has_raw: false, has_jpeg: true, has_live_video: false },
      primary_asset: {
        asset_id: id(n),
        content_id: id(n),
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
      },
    },
  };
}

/** The page over `map`, signed in as an administrator. */
const openMap = async (map: object, options: Options = {}, network: Record<string, unknown> = {}) =>
  await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    reducedMotion: true,
    ...options,
    network: {
      ...signedIn,
      [`GET ${base}/api/v1/lumen/map`]: { body: map },
      [`GET ${base}/api/v1/lumen/map/waiting*`]: { body: { total: 0, assets: [] } },
      [`GET ${base}/api/v1/lumen/map/arrivals*`]: { body: { revision: 3, cursor: 121, assets: [] } },
      ...network,
    } as Options["network"],
  });

/** The Server's list of a wall: every asset of a subject, or what `of` holds. */
function wall(filters: unknown[], of: number[]) {
  return {
    [`POST ${base}/api/v1/assets/list`]: ({ body }: { body?: string | null }) => {
      const { filter } = JSON.parse(body ?? "{}");
      if (!filter?.region_id) return { body: { items: [], limit: 50, offset: 0, total_visible: 0 } };
      filters.push(filter.region_id);
      return { body: { items: of.map(listed), limit: 200, offset: 0, total_visible: of.length } };
    },
    [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [], total_visible: 0 } },
  };
}

test("the list chooses a subject, whose name can be put right, and which can be hidden and found again", async () => {
  const corrections: [string, unknown][] = [];
  let custom: string | undefined;
  const app = await openMap(
    meaningMap(),
    {},
    {
      [`PATCH ${base}/api/v1/lumen/map/regions/*`]: ({ url, body }: { url: string; body?: string | null }) => {
        const change = JSON.parse(body ?? "{}");
        corrections.push([url.split("/").at(-1)!, change]);
        custom = change.name ?? custom;
        return { body: { id: id(901), hidden: change.hidden ?? false, custom_name: custom } };
      },
    },
  );
  await app.press("label:Subjects");
  await app.waitFor("label:Map of subjects. Assets that mean the same sit together.");
  // Both subjects, one without a name; what is inside the beach under its name.
  await app.waitFor("label:/^Unnamed subject, /");
  await app.waitFor("text:Waves");
  await app.press("label:/^Beach, /");
  await app.waitFor("label:All subjects");
  await app.waitFor("text:66");
  await app.press("label:Subject name");
  await app.keyboard.press("mod+a");
  await app.type("label:Subject name", "Our beach");
  await app.keyboard.press("enter");
  await app.waitUntil(() => corrections.length === 1);
  // The subject inside it, whose way back is its parent.
  await app.press("label:Waves");
  await app.press("label:Our beach");
  await app.waitFor("label:Waves");
  await app.press("label:More actions");
  await app.press("label:Hide this subject");
  await app.press("label:All subjects");
  await app.waitFor("text:/^hidden$/i");
  await app.press("label:/^Our beach, /");
  await app.press("label:More actions");
  await app.press("label:Show this subject");
  await app.waitUntil(() => corrections.length === 3);
  expect(corrections).toEqual([
    [id(901), { name: "Our beach" }],
    [id(901), { hidden: true }],
    [id(901), { hidden: false }],
  ]);
});

test("a name typed for one subject never goes to another", async () => {
  const sent: string[] = [];
  const app = await openMap(
    meaningMap(),
    { width: 390, height: 844 },
    {
      [`PATCH ${base}/api/v1/lumen/map/regions/*`]: ({ url }: { url: string }) => {
        sent.push(url.split("/").at(-1)!);
        return { status: 500, body: {} };
      },
    },
  );
  await app.press("label:Open menu");
  await app.press("label:Subjects");
  await app.press("label:/^Beach, /");
  await app.press("label:Subject name");
  await app.type("label:Subject name", " day");
  await app.keyboard.press("enter");
  await app.waitUntil(() => sent.length === 1);
  await app.press("label:Waves");
  await app.press("label:Subject name");
  await app.keyboard.press("enter");
  await app.wait(300);
  expect(sent).toEqual([id(901)]);
});

test("a subject is saved as an album and opens as a wall", async () => {
  const filters: unknown[] = [];
  const joined: string[] = [];
  let album: { album_name?: string; cover_asset_id?: string } = {};
  const app = await openMap(
    meaningMap(),
    {},
    {
      ...wall(filters, [0, 1]),
      [`POST ${base}/api/v1/albums`]: ({ body }: { body?: string | null }) => {
        album = JSON.parse(body ?? "{}");
        return { body: { album_id: 7, album_name: album.album_name } };
      },
      [`POST ${base}/api/v1/albums/7/assets/*`]: ({ url }: { url: string }) => {
        joined.push(url.split("/").at(-1)!);
        return { body: {} };
      },
    },
  );
  await app.press("label:Subjects");
  await app.press("label:/^Beach, /");
  await app.press("label:More actions");
  await app.press("label:Save as album");
  await app.waitFor("text:Saved as the album “Beach”.");
  expect(album.album_name).toBe("Beach");
  expect(new Set(joined).size).toBe(66);
  // The asset nearest the middle of the subject stands for it.
  expect(joined).toContain(album.cover_asset_id!);

  // The message lies over the end of the panel until it is closed.
  await app.waitFor("text:Saving “Beach” as an album", { state: "gone" });
  await app.press("label:Close");
  await app.waitFor("text:Saved as the album “Beach”.", { state: "gone" });
  await app.press("label:All 66");
  await app.waitFor("label:Show on the map");
  await app.waitUntil(() => filters.length > 0);
  expect(new Set(filters)).toEqual(new Set([id(901)]));
  await app.press("label:Show on the map");
  await app.waitFor("label:All subjects");
});

test("an album says how much of the subject it holds when some assets cannot be added, or it is stopped", async () => {
  let asked = 0;
  let refuse = true;
  let away = false;
  const app = await openMap(
    meaningMap(),
    {},
    {
      [`POST ${base}/api/v1/albums`]: { body: { album_id: 7, album_name: "Beach" } },
      [`POST ${base}/api/v1/albums/7/assets/*`]: () =>
        ++asked && away ? { status: 503, body: { status: 503 } } : asked % 10 === 0 && refuse ? { status: 404, body: { status: 404 } } : { body: {}, delay: refuse ? 0 : 200 },
    },
  );
  await app.press("label:Subjects");
  await app.press("label:/^Beach, /");
  await app.press("label:More actions");
  await app.press("label:Save as album");
  await app.waitFor("text:“Beach” now has 60 of 66 assets.");
  expect(asked).toBe(66);
  refuse = false;
  await app.press("label:More actions");
  await app.press("label:Save as album");
  await app.press("label:Cancel");
  await app.waitFor("text:/now has [1-5]?\\d of 66 assets/");
  const then = asked;
  await app.wait(500);
  expect(asked).toBe(then);
  // With the Server away it does not ask for each of them.
  away = true;
  asked = 0;
  await app.press("label:More actions");
  await app.press("label:Save as album");
  await app.waitFor("text:“Beach” now has 0 of 66 assets.");
  expect(asked < 10).toBe(true);
});

test("a subject inside another that is hidden is found again at the end of the list", async () => {
  const app = await openMap(
    meaningMap(),
    {},
    { [`PATCH ${base}/api/v1/lumen/map/regions/*`]: ({ url, body }: { url: string; body?: string | null }) => ({ body: { id: url.split("/").at(-1)!, hidden: JSON.parse(body ?? "{}").hidden } }) },
  );
  await app.press("label:Subjects");
  await app.press("label:/^Beach, /");
  await app.press("label:Waves");
  await app.press("label:More actions");
  await app.press("label:Hide this subject");
  await app.press("label:Beach");
  expect(app.count("label:Waves")).toBe(0);
  await app.press("label:All subjects");
  await app.press("label:/^Waves, /");
  await app.press("label:More actions");
  await app.waitFor("label:Show this subject");
});

test("another revision of the map keeps the list right", async () => {
  const before = meaningMap();
  let computed = false;
  const after = {
    ...before,
    revision: 4,
    regions: [{ ...before.regions[1]!, id: id(904), name: { en: "City", zh: "城市" } }, { ...before.regions[0]!, name: { en: "Seaside", zh: "海边" } }, before.regions[2]!],
    // The right half is the city, the left the seaside.
    assets: { ...before.assets, regions: before.assets.regions.map((at) => (at === 1 ? 0 : 1)) },
  };
  const app = await openMap(
    before,
    {},
    {
      [`GET ${base}/api/v1/lumen/map`]: () => ({ body: computed ? after : before }),
      [`GET ${base}/api/v1/lumen/map/arrivals*`]: () => ({ body: { revision: computed ? 4 : 3, cursor: 121, assets: [] } }),
    },
  );
  await app.press("label:Subjects");
  await app.waitFor("label:Beach, 66 assets");
  computed = true;
  await app.waitFor("label:Seaside, 66 assets", { timeout: 15_000 });
  await app.waitFor("label:City, 55 assets");
  expect(app.count("label:/^Beach/")).toBe(0);
});

test("a press on a cover chooses its subject, one on a picture opens it, and closing goes back to the map", async () => {
  const filters: unknown[] = [];
  const side = 41;
  // One right under the middle of the beach.
  const [column, row] = [11, 21];
  const app = await openMap(meaningMap(side), {}, wall(filters, [row * side + column]));
  await app.press("label:Subjects");
  await app.waitFor("id:subjects-map");
  // So many assets are too small for pictures: each subject has a cover.
  await app.waitUntil(() => app.count("id:subject-cover") === 2);
  const { width, height } = (await app.layout("id:subjects-map"))!;
  const fit = 0.86 * Math.min(width, height);
  await app.press("id:subjects-map", { position: { x: width / 2 + (0.2725 - 0.5) * fit, y: height / 2 } });
  await app.waitFor("label:All subjects");
  // Closer in its assets are pictures; the middle of the chosen subject is in the middle, under its name.
  await app.press("label:Zoom in");
  await app.waitUntil(() => app.count("id:subject-cover") === 0);
  await app.press("id:subjects-map", { position: { x: width / 2 + ((column + 0.5) / side - 0.2725) * 2 * fit, y: height / 2 + ((row + 0.5) / side - 0.5) * 2 * fit } });
  await app.waitFor("id:viewer", { timeout: 8000 });
  expect(new Set(filters)).toEqual(new Set([id(901)]));
  await app.press("label:Close >> nth=0");
  await app.waitFor("label:All subjects");
  // Between two pictures a press does nothing: the next one still opens what was there.
  const picture = { x: width / 2 + ((column + 0.5) / side - 0.2725) * 2 * fit, y: height / 2 + ((row + 0.5) / side - 0.5) * 2 * fit };
  await app.press("id:subjects-map", { position: { x: picture.x + fit / side, y: picture.y + fit / side } });
  await app.wait(300);
  expect(app.count("label:All subjects")).toBe(1);
  await app.press("id:subjects-map", { position: picture });
  await app.waitFor("id:viewer", { timeout: 8000 });
  await app.press("label:Close >> nth=0");
  await app.press("label:Show the whole map");
  await app.waitFor("label:/^Unnamed subject, /");
});

test("the viewer names the subjects an asset is in, up to one that is hidden, and leads to them", async () => {
  const beach = { id: id(901), hidden: false, name: { en: "Beach", zh: "海滩" } };
  const waves = { id: id(903), hidden: false, name: { en: "Waves", zh: "海浪" } };
  let regions: object[] = [beach, waves];
  const app = await openMap(meaningMap(), {}, { ...wall([], [0, 1]), [`GET ${base}/api/v1/lumen/map/assets/*/regions`]: () => ({ body: { regions } }) });
  await app.press("label:Subjects");
  await app.press("label:/^Beach, /");
  await app.press("label:Waves");
  await app.press("label:Open");
  await app.press("label:Photo: IMG_0.jpg");
  await app.waitFor("id:viewer", { timeout: 8000 });
  await app.press("label:Toggle asset information");
  await app.waitFor("id:viewer-info >> label:Waves");
  regions = [beach, { ...waves, hidden: true }];
  await app.press("label:Next");
  await app.waitFor("text:2 of 2");
  await app.waitFor("id:viewer-info >> label:Waves", { state: "gone" });
  await app.press("id:viewer-info >> label:Beach");
  await app.waitFor("id:subjects-map");
  await app.waitFor("label:All subjects");
});

test("a subject named in a stack's viewer opens over it", async () => {
  const cover = listed(0).media_item;
  const stack = { id: "stack:s1", type: "stack", stack: { stack_id: "s1", stack_kind: "burst", cover, members: [0, 1].map((n) => ({ media_item_id: id(n), primary_asset_id: id(n) })) } };
  const app = await openMap(
    meaningMap(),
    {},
    {
      [`POST ${base}/api/v1/assets/list`]: { body: { items: [stack], limit: 50, offset: 0, total_visible: 1 } },
      [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [], total_visible: 0 } },
      [`GET ${base}/api/v1/assets/*/stack`]: { body: { stack: { stack_id: "s1", members: [0, 1].map((n) => ({ media_item_id: id(n), primary_asset_id: id(n), position: n })) } } },
      [`GET ${base}/api/v1/assets/*`]: ({ url }: { url: string }) => ({ body: listed(Number(url.split("/").at(-1)!.slice(-3))).media_item.primary_asset }),
      [`GET ${base}/api/v1/lumen/map/assets/*/regions`]: { body: { regions: [{ id: id(901), hidden: false, name: { en: "Beach", zh: "海滩" } }] } },
    },
  );
  await app.press("label:View 2 related assets");
  await app.waitFor("id:viewer", { timeout: 8000 });
  await app.press("label:Toggle asset information");
  await app.press("id:viewer-info >> label:Beach");
  await app.waitFor("id:viewer", { state: "gone" });
  await app.waitFor("id:subjects-map");
  await app.waitFor("label:All subjects");
});

test("assets that are read join the map and the counts", async () => {
  const looks: string[] = [];
  let read = false;
  const app = await openMap(
    meaningMap(),
    { reducedMotion: false },
    {
      [`GET ${base}/api/v1/lumen/map/waiting*`]: () => {
        const waiting = read ? [201, 202] : [200, 201, 202];
        return { body: { total: waiting.length, assets: waiting.map((n) => ({ asset_id: id(n), color: 0x884422 })) } };
      },
      [`GET ${base}/api/v1/lumen/map/arrivals*`]: ({ url }: { url: string }) => {
        looks.push(new URL(url, "http://x").search);
        return {
          body:
            read && looks.at(-1) === "?revision=3&after=121"
              ? { revision: 3, cursor: 122, assets: [{ asset_id: id(200), x: 500_000, y: 540_000, color: 0x884422, region_id: id(901) }] }
              : { revision: 3, cursor: read ? 122 : 121, assets: [] },
        };
      },
    },
  );
  await app.press("label:Subjects");
  await app.waitFor("text:Lumi has read 121 of your 124 assets.");
  read = true;
  await app.waitFor("text:Lumi has read 122 of your 124 assets.", { timeout: 15_000 });
  await app.waitFor("text:67", { timeout: 15_000 });
  await app.waitUntil(() => looks.at(-1) === "?revision=3&after=122", { timeout: 15_000 });
});

test("the map renews the media token its pictures need", async () => {
  let given = 0;
  const app = await openMap(
    meaningMap(),
    {},
    {
      // Each is over by the time it comes, so whoever needs one asks again.
      [`GET ${base}/api/v1/auth/media-token`]: () => ({ body: { token: `mt${++given}`, expires_at: "2020-01-01T00:00:00Z" } }),
    },
  );
  await app.waitFor("label:Subjects");
  const before = given;
  await app.press("label:Subjects");
  await app.waitFor("id:subjects-map");
  expect(given).toBeGreaterThan(before);
});

test("a hand, the wheel and the buttons move the map", async () => {
  const filters: unknown[] = [];
  const app = await openMap(
    meaningMap(),
    {},
    wall(
      filters,
      Array.from({ length: 121 }, (_, n) => n),
    ),
  );
  await app.press("label:Subjects");
  await app.waitFor("id:subjects-map");
  const { width, height } = (await app.layout("id:subjects-map"))!;
  // How far apart the assets of the grid are when the whole map shows.
  const cell = (0.86 * Math.min(width, height)) / 11;
  const at = (right: number, down: number) => ({ position: { x: width / 2 + right, y: height / 2 + down } });
  const opens = async (n: number, right = 0, down = 0) => {
    await app.press("id:subjects-map", at(right, down));
    await app.waitFor("id:viewer", { timeout: 8000 });
    await app.waitFor(`text:${n + 1} of 121`);
    await app.press("label:Close >> nth=0");
    await app.waitFor("id:viewer", { state: "gone" });
  };
  await opens(72, cell, cell);
  await app.drag("id:subjects-map", { x: cell, y: -2 * cell });
  await opens(81);
  await app.press("label:Zoom in");
  await opens(81);
  await opens(82, 2 * cell);
  // The wheel keeps what is under the pointer where it is.
  try {
    await app.wheel("id:subjects-map", { y: 120 });
  } catch (error) {
    // A wheel is headless-only under --target web for now (nsh 0.10).
    if (!/is unsupported here/.test(String(error))) throw error;
  }
  await app.wait(300);
  await opens(81);
  await app.press("label:Show the whole map");
  await opens(72, cell, cell);
});

test("the squares of a hidden subject choose nothing", async () => {
  const map = meaningMap(41);
  const app = await openMap({ ...map, regions: map.regions.map((region) => ({ ...region, hidden: region.id === id(901) })) });
  await app.press("label:Subjects");
  await app.waitUntil(() => app.count("id:subject-cover") === 1);
  const { width, height } = (await app.layout("id:subjects-map"))!;
  await app.press("id:subjects-map", { position: { x: width / 2 - 0.2275 * 0.86 * Math.min(width, height), y: height / 2 } });
  await app.wait(300);
  expect(app.count("label:All subjects")).toBe(0);
});

test("too few assets for subjects are still shown, and the page says from when there are some", async () => {
  const map = meaningMap(4);
  const app = await openMap(
    { ...map, regions: [], assets: { ...map.assets, regions: map.assets.regions.map(() => -1) } },
    {},
    {
      [`POST ${base}/api/v1/assets/list`]: { body: { items: Array.from({ length: 16 }, (_, n) => listed(n)), limit: 50, offset: 0, total_visible: 16 } },
      [`POST ${base}/api/v1/assets/timeline`]: { body: { buckets: [], total_visible: 0 } },
    },
  );
  await app.press("label:Subjects");
  await app.waitFor("text:From about 150 assets on, Lumi divides them into subjects. There are 16 now.");
  await app.waitFor("label:Asset 16");
  // One in no subject opens among all assets, and closes back to the map too.
  await app.press("label:Asset 16");
  await app.waitFor("id:viewer", { timeout: 8000 });
  await app.press("label:Close >> nth=0");
  await app.waitFor("label:Asset 16");
});

test("without a map the page says what it will be, and sends an administrator to the AI settings", async () => {
  const app = await openMap({ revision: 0, cursor: 0, regions: [], assets: { ids: [], x: [], y: [], colors: [], regions: [] } });
  await app.press("label:Subjects");
  await app.waitFor("text:No subjects yet");
  await app.waitFor("label:Go to Settings, AI");
  expect(app.count("id:subjects-map")).toBe(0);
});
