// The map outside the web (src/platform/tile-map): its tiles, moves and
// markers, against stubbed tile servers. With --target web MapView is the
// host's Leaflet, which Places.test.tsx covers, so these have nothing to check.
import { expect, open, test, type App } from "nsh/test";

const svg = '<svg xmlns="http://www.w3.org/2000/svg" width="256" height="256"/>';
type Request = { url: string; headers: Record<string, string> };

type Opened = { app: App; tiles: Request[] };

async function openMap(answer: (request: Request) => object = () => ({ body: svg, headers: { "content-type": "image/svg+xml", "cache-control": "max-age=3600" } })) {
  const tiles: Request[] = [];
  const route = (request: unknown) => {
    tiles.push(request as Request);
    return answer(request as Request);
  };
  const app = await open("./Map.fixture.tsx", {
    platform: "macos",
    width: 1200,
    height: 640,
    network: { "GET https://tile.openstreetmap.org/*": route, "GET https://webrd0*": route },
  });
  if (read(app, "os") === "web") return null;
  await app.waitUntil(() => viewport(app) !== null);
  return { app, tiles };
}
/** What the fixture last heard, from the line it writes it in. */
const read = (app: App, name: string) =>
  JSON.parse(
    app
      .texts()
      .find((text) => text.startsWith(`${name}=`))!
      .slice(name.length + 1),
  );
const viewport = (app: App) => read(app, "viewport") as { west: number; south: number; east: number; north: number; lat: number; lng: number; zoom: number } | null;

function mapTest(name: string, body: (opened: Opened) => Promise<void>, answer?: Parameters<typeof openMap>[0]) {
  test(name, async () => {
    const opened = await openMap(answer);
    if (opened) await body(opened);
  });
}
const near = (a: number, b: number, within: number) => expect(Math.abs(a - b) < within).toBe(true);
const settled = async (app: App, zoom: number) => {
  await app.waitUntil(() => viewport(app)!.zoom === zoom);
};

/** Turns the wheel over the map; false with --target, where nsh has none. */
async function wheel(app: App, by: { x?: number; y?: number }) {
  try {
    await app.wheel("id:map", by);
    return true;
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return false;
    throw error;
  }
}

mapTest("the map asks for the tiles it shows as the app, and names their source", async ({ app, tiles }) => {
  await app.waitUntil(() => tiles.length >= 20);
  // 800 x 600 points at zoom 12, and one tile around.
  const urls = tiles.map((tile) => tile.url);
  expect(urls).toContain("https://tile.openstreetmap.org/12/3592/1622.png");
  expect(new Set(urls).size).toBe(urls.length);
  expect(urls.length <= 42).toBe(true);
  for (const { headers } of tiles) {
    const names = Object.fromEntries(Object.entries(headers).map(([name, value]) => [name.toLowerCase(), value]));
    expect(names["user-agent"]).toContain("LumilioPhotos/");
    expect(names["referer"]).toBe(undefined);
    expect(names["cache-control"]).toBe(undefined);
  }
  expect(app.texts().join(" ")).toContain("OpenStreetMap");
  await app.press("label:OpenStreetMap");
  expect(app.openedUrls()).toEqual(["https://www.openstreetmap.org/copyright"]);
});

mapTest("a drag moves the map, and its tiles follow", async ({ app, tiles }) => {
  const before = viewport(app)!;
  await app.waitUntil(() => tiles.length >= 20);
  const asked = tiles.length;
  await app.drag("id:map", { x: -300, y: 0 });
  await app.waitUntil(() => viewport(app)!.lng !== before.lng);
  const after = viewport(app)!;
  // At least as far as the hand went, then as far as it coasts.
  expect(after.lng - before.lng >= (299 / 2 ** 20) * 360).toBe(true);
  near(after.lat, before.lat, 1e-3);
  expect(after.zoom).toBe(12);
  expect(tiles.length > asked).toBe(true);
});

mapTest("a button zooms about the centre", async ({ app }) => {
  const before = viewport(app)!;
  await app.press("label:In");
  await settled(app, 13);
  near(viewport(app)!.lng, before.lng, 1e-3);
  near(viewport(app)!.lat, before.lat, 1e-3);
});

mapTest("a touchpad's scroll pans, and with Control (Windows' pinch) it zooms to whole zooms", async ({ app }) => {
  const before = viewport(app)!;
  if (!(await wheel(app, { x: 100 }))) return;
  await app.waitUntil(() => viewport(app)!.lng > before.lng);
  near(viewport(app)!.lng - before.lng, (100 / 2 ** 20) * 360, 1e-3);
  await app.keyboard.down("ctrl");
  await wheel(app, { y: 60 });
  await app.keyboard.up("ctrl");
  await settled(app, 11);
});

mapTest("photographs cluster and select as on the web", async ({ app }) => {
  await app.press("label:2 assets");
  await app.waitUntil(() => read(app, "selection") !== null);
  const picked = read(app, "selection") as { ids: string[]; south: number; east: number; lat: number };
  expect(picked.ids.sort()).toEqual(["garden", "gate"]);
  expect([picked.south, picked.east]).toEqual([35.0116, 135.7682]);
  near(picked.lat, 35.01165, 1e-6);
  await app.press("label:tower.jpg");
  await app.waitUntil(() => read(app, "selection")?.ids[0] === "tower");
  // The bare map clears it.
  await app.press("id:map", { position: { x: 20, y: 20 } });
  await app.waitUntil(() => read(app, "selection") === null);
  // Without selection a photograph opens and a cluster is zoomed into.
  await app.press("label:Open");
  await app.press("label:tower.jpg");
  expect(read(app, "opened")).toBe("tower");
  await app.press("label:2 assets");
  await app.waitUntil(() => viewport(app)!.zoom > 12);
  near(viewport(app)!.lat, 35.01165, 1e-3);
});

mapTest("the app moves the map: a box fits, and the date line is no edge", async ({ app, tiles }) => {
  await app.press("label:Fit");
  await settled(app, 14);
  near(viewport(app)!.lat, 34.99965, 1e-3);
  await app.press("label:Fiji");
  await settled(app, 8);
  const fiji = viewport(app)!;
  near(fiji.lng, 179.9, 0.01);
  expect(fiji.east > 180).toBe(true);
  expect(tiles.some((tile) => tile.url.includes("/8/0/"))).toBe(true);
});

mapTest("past the date line the centre is on the other side", async ({ app }) => {
  await app.press("label:Fiji");
  await settled(app, 8);
  const fiji = viewport(app)!;
  if (!(await wheel(app, { x: 200 }))) return;
  await app.waitUntil(() => viewport(app)!.lng !== fiji.lng);
  near(viewport(app)!.lng, 179.9 + (200 / 2 ** 16) * 360 - 360, 0.01);
});

mapTest("in China the map is Gaode's, and reports WGS-84 all the same", async ({ app, tiles }) => {
  tiles.length = 0;
  await app.press("label:China");
  await app.waitFor("label:高德地图");
  await app.waitUntil(() => tiles.length > 0);
  expect(tiles.every((tile) => tile.url.includes("autonavi.com"))).toBe(true);
  near(viewport(app)!.lat, 35, 1e-3);
  near(viewport(app)!.lng, 135.76, 1e-3);
});

mapTest(
  "a tile that does not come leaves the map working",
  async ({ app }) => {
    await app.press("label:In");
    await settled(app, 13);
    expect(app.shows("label:tower.jpg")).toBe(true);
  },
  () => ({ error: "offline" }),
);
