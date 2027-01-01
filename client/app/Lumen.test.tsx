// Lumi Intelligence against stubbed facts: the foot's sentence from the
// coverage and the nodes, an unavailable node under Needs attention, and
// Reindex reading only the missing assets unless asked for all of them; then
// the map of meaning: its names, the subjects that light it, an asset chosen
// on it, names put right, and assets that join it.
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
const task = (indexed: number, total: number) => ({ indexed_count: indexed, total_count: total, coverage: total ? indexed / total : 0 });

test("Lumi Intelligence states what Lumi has read and reindexes a capability", async () => {
  const rebuilds: string[] = [];
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      ...signedIn,
      [`GET ${base}/api/v1/lumen/map`]: { body: { revision: 0, cursor: 0, regions: [], assets: { ids: [], x: [], y: [], colors: [], regions: [] } } },
      [`GET ${base}/api/v1/lumen/map/waiting*`]: { body: { total: 0, assets: [] } },
      [`GET ${base}/api/v1/assets/indexing/stats*`]: {
        body: { photo_total: 10, video_total: 0, reindex_jobs: 0, tasks: { semantic: task(4, 10), video_semantic: task(0, 0), face: task(10, 10), ocr: task(2, 10), bioclip: task(0, 10) } },
      },
      [`GET ${base}/api/v1/admin/lumen/runtime`]: {
        body: {
          discovery_state: "healthy",
          nodes: [
            {
              id: "studio",
              rate_per_minute: 12.5,
              endpoint: "studio:50051",
              transport: "ready",
              compatibility: "compatible",
              sources: [],
              tasks: [
                { task: "semantic_image_embed", model: "m" },
                { task: "face_recognition", model: "f" },
              ],
            },
            { id: "garage", endpoint: "garage:50051", transport: "unavailable", compatibility: "pending", sources: [], tasks: [], error_code: "transport_unavailable" },
          ],
        },
      },
      [`POST ${base}/api/v1/assets/indexing/rebuild`]: (request: { body?: string | null }) => {
        rebuilds.push(request.body ?? "");
        return { body: { disabled_tasks: rebuilds.length === 1 ? ["ocr"] : [] } };
      },
    },
  });
  await app.press("label:Lumi Intelligence");
  await app.waitFor("text:Lumi is reading. 4 of 10 assets are understood.");
  await app.waitFor("text:The map appears once Lumi has read enough assets.");
  await app.waitFor("text:garage is unavailable.");
  await app.waitFor("text:4 of 10");
  await app.waitFor("text:12.5 a minute");
  // OCR: no active node provides it.
  await app.waitFor("text:No connected node provides this.");

  await app.press("label:Reindex Image Semantic Analysis");
  await app.waitFor("text:Lumi will read the 6 assets it has not read yet.");
  await app.press("label:Start reindexing");
  await app.waitUntil(() => rebuilds.length === 1);
  expect(JSON.parse(rebuilds[0])).toEqual({ tasks: ["semantic"], missing_only: true });
  await app.waitFor("text:These capabilities are turned off in the settings: OCR Text Recognition.");

  await app.press("label:Reindex Image Semantic Analysis");
  await app.press("label:Read every asset again, not only the missing ones");
  await app.waitFor("text:Lumi will read all 10 assets again.");
  await app.press("label:Start reindexing");
  await app.waitUntil(() => rebuilds.length === 2);
  expect(JSON.parse(rebuilds[1])).toEqual({ tasks: ["semantic"], missing_only: false });
});

const id = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, "0")}`;

/** 121 assets in an 11 by 11 grid: the left of it is the beach, the right has no name. */
function meaningMap() {
  const place = (at: number) => Math.round(((at + 0.5) / 11) * 1_000_000);
  const assets = Array.from({ length: 121 }, (_, n) => ({ x: place(n % 11), y: place(Math.floor(n / 11)) }));
  const box = (min_x: number, max_x: number) => ({ min_x, max_x, min_y: 0, max_y: 1_000_000, x: (min_x + max_x) / 2, y: 500_000, count: 50, level: 0 });
  return {
    revision: 3,
    cursor: 121,
    regions: [
      { id: id(901), hidden: false, name: { en: "Beach", zh: "海滩" }, ...box(0, 500_000) },
      { id: id(902), hidden: false, ...box(500_000, 1_000_000) },
    ],
    assets: {
      ids: assets.map((_, n) => id(n)),
      x: assets.map(({ x }) => x),
      y: assets.map(({ y }) => y),
      colors: assets.map((_, n) => (n ? 0x336699 : -1)),
      regions: assets.map(({ x }) => (x < 550_000 ? 0 : 1)),
    },
  };
}

test("the map names its regions, lights a subject, opens an asset and takes new ones in", async () => {
  const corrections: [string, unknown][] = [];
  const looks: string[] = [];
  const opened: string[] = [];
  let read = false;
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    network: {
      ...signedIn,
      [`GET ${base}/api/v1/assets/indexing/stats*`]: { body: { photo_total: 124, video_total: 0, reindex_jobs: 0, tasks: { semantic: task(121, 124) } } },
      [`GET ${base}/api/v1/admin/lumen/runtime`]: { body: { discovery_state: "healthy", nodes: [] } },
      [`GET ${base}/api/v1/lumen/map`]: { body: meaningMap() },
      [`GET ${base}/api/v1/lumen/map/waiting*`]: { body: { total: 3, assets: [200, 201, 202].map((n) => ({ asset_id: id(n), color: 0x884422 })) } },
      [`GET ${base}/api/v1/lumen/map/arrivals*`]: ({ url }: { url: string }) => {
        looks.push(new URL(url, "http://x").search);
        return {
          body:
            read && looks.at(-1) === "?revision=3&after=121"
              ? { revision: 3, cursor: 122, assets: [{ asset_id: id(200), x: 500_000, y: 540_000, color: 0x884422, region_id: id(901) }] }
              : { revision: 3, cursor: read ? 122 : 121, assets: [] },
        };
      },
      [`GET ${base}/api/v1/lumen/map/assets/*`]: ({ url }: { url: string }) => {
        const asked = new URL(url, "http://x").pathname.split("/").at(-1)!;
        opened.push(asked);
        return { body: { asset_id: asked, name: `IMG_${Number(asked.slice(-3))}.jpg`, faces: 2, species: [], text: "SURF SCHOOL", neighbours: [{ asset_id: id(54), name: "IMG_54.jpg" }] } };
      },
      [`PATCH ${base}/api/v1/lumen/map/regions/*`]: ({ url, body }: { url: string; body?: string | null }) => {
        const change = JSON.parse(body ?? "{}");
        const region = url.split("/").at(-1)!;
        corrections.push([region, change]);
        return {
          body: {
            id: region,
            hidden: change.hidden ?? false,
            custom_name: corrections.findLast(([, { name }]: any) => name)?.[1] && (corrections.findLast(([, { name }]: any) => name)![1] as { name: string }).name,
          },
        };
      },
    },
  });
  await app.press("label:Lumi Intelligence");
  await app.waitFor("label:Map of meaning. Assets that mean the same sit together.");
  await app.waitFor("text:/Not yet understood 3/i");
  await app.waitFor("text:Choose a subject to rename it or hide its name.");

  // The region's name over the map, and its chip, which lights it.
  await app.press("role:group >> label:Beach");
  await app.press("label:Subject name");
  await app.keyboard.press("mod+a");
  await app.type("label:Subject name", "Our beach");
  await app.keyboard.press("enter");
  await app.waitFor("role:group >> label:Our beach");
  expect(corrections).toEqual([[id(901), { name: "Our beach" }]]);
  await app.press("label:Hide name");
  // Its chip stays while it is lit, so the name can be shown again.
  await app.press("label:Show name");
  await app.waitFor("label:Hide name");
  expect(corrections.slice(1)).toEqual([
    [id(901), { hidden: true }],
    [id(901), { hidden: false }],
  ]);
  await app.press("role:group >> label:Our beach");

  await app.type("label:Search subjects", "forest");
  await app.waitFor("text:No subject matches that.");
  await app.clear("label:Search subjects");

  // The asset in the middle: what it sits beside is read while the pointer rests on it.
  await app.hover("id:lumen-map");
  await app.waitUntil(() => opened.length === 1);
  await app.press("id:lumen-map");
  await app.waitFor("text:IMG_60.jpg");
  await app.waitFor("text:SURF SCHOOL");
  await app.press("label:IMG_54.jpg");
  await app.waitFor("text:IMG_54.jpg");
  await app.press("label:Back to summary");

  // An asset that was read leaves the waiting ones and joins the map.
  read = true;
  await app.waitFor("text:/Not yet understood 2/i", { timeout: 15_000 });
  await app.waitUntil(() => looks.at(-1) === "?revision=3&after=122", { timeout: 15_000 });

  await app.press("label:Zoom in");
  await app.press("label:Show the whole map");
});

/** The page over a map, with what Lumi knows of an asset being its number. */
const openMap = async (map: object, options: Options = {}, network: Record<string, unknown> = {}) => {
  const app = await openApp({
    platform: "web",
    width: 1400,
    height: 1000,
    reducedMotion: true,
    ...options,
    network: {
      ...signedIn,
      [`GET ${base}/api/v1/assets/indexing/stats*`]: { body: { photo_total: 121, video_total: 0, reindex_jobs: 0, tasks: { semantic: task(100, 121) } } },
      [`GET ${base}/api/v1/admin/lumen/runtime`]: { body: { discovery_state: "healthy", nodes: [] } },
      [`GET ${base}/api/v1/lumen/map`]: { body: map },
      [`GET ${base}/api/v1/lumen/map/waiting*`]: { body: { total: 0, assets: [] } },
      [`GET ${base}/api/v1/lumen/map/arrivals*`]: { body: { revision: 3, cursor: 121, assets: [] } },
      [`GET ${base}/api/v1/lumen/map/assets/*`]: ({ url }: { url: string }) => {
        const asked = new URL(url, "http://x").pathname.split("/").at(-1)!;
        return { body: { asset_id: asked, name: `IMG_${Number(asked.slice(-3))}.jpg`, faces: 0, species: [], neighbours: [] } };
      },
      ...network,
    } as Options["network"],
  });
  return app;
};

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
  await app.waitFor("label:Lumi Intelligence");
  const before = given;
  await app.press("label:Lumi Intelligence");
  await app.waitFor("id:lumen-map");
  expect(given).toBeGreaterThan(before);
});

test("a hand, the wheel and the buttons move the map, and a press opens what is under it", async () => {
  const app = await openMap(meaningMap());
  await app.press("label:Lumi Intelligence");
  await app.waitFor("id:lumen-map");
  const { width, height } = (await app.layout("id:lumen-map"))!;
  // How far apart the assets of the grid are when the whole map shows.
  const cell = (0.86 * Math.min(width, height)) / 11;
  const at = (right: number, down: number) => ({ position: { x: width / 2 + right, y: height / 2 + down } });
  const opens = async (n: number, right = 0, down = 0) => {
    await app.press("id:lumen-map", at(right, down));
    await app.waitFor(`text:IMG_${n}.jpg`);
  };
  await opens(60);
  await opens(72, cell, cell);
  // Between them there is nothing: the summary is back.
  await app.press("id:lumen-map", at(cell / 2, cell / 2));
  await app.waitFor("text:Choose a subject to rename it or hide its name.");

  await app.drag("id:lumen-map", { x: cell, y: -2 * cell });
  await opens(81);
  await app.press("label:Zoom in");
  await opens(81);
  await opens(82, 2 * cell);
  // The wheel keeps what is under the pointer where it is.
  try {
    await app.wheel("id:lumen-map", { y: 120 });
  } catch (error) {
    // A wheel is headless-only under --target web for now (nsh 0.10).
    if (!/is unsupported here/.test(String(error))) throw error;
  }
  await app.wait(300);
  await opens(81);
  await app.press("label:Show the whole map");
  await opens(60);
});

test("on a phone every subject can be reached, and a name typed for one never goes to another", async () => {
  const sent: string[] = [];
  const map = meaningMap();
  const [beach] = map.regions;
  const subjects = ["Beach", "City at night", "Weddings", "Mountains", "Concerts", "Flowers", "Documents", "Museums", "Trains"];
  const app = await openMap(
    { ...map, regions: subjects.map((en, n) => ({ ...beach, id: id(901 + n), count: 100 - n, name: { en, zh: en } })) },
    { width: 390, height: 844 },
    {
      [`PATCH ${base}/api/v1/lumen/map/regions/*`]: ({ url }: { url: string }) => {
        sent.push(url.split("/").at(-1)!);
        return { status: 500, body: {} };
      },
    },
  );
  await app.press("label:Open menu");
  await app.press("label:Lumi Intelligence");
  await app.press("role:group >> label:Beach");
  await app.press("label:Subject name");
  await app.type("label:Subject name", " day");
  await app.keyboard.press("enter");
  await app.waitUntil(() => sent.length === 1);
  await app.press("role:group >> label:Trains");
  await app.press("label:Subject name");
  await app.keyboard.press("enter");
  await app.wait(300);
  expect(sent).toEqual([id(901)]);
  await app.press("label:Show the whole map");
});
