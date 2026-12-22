// The map's arithmetic, against what Leaflet 1.9.4 answers for the same.
import { expect, test } from "nsh/test";
import { fit, project, tilesIn, unproject, wheelLevels } from "./projection";
import { freshUntil, tileUrl } from "./tiles";
import { fromGcj, toGcj } from "./shared";

const close = (a: number, b: number, within: number) => expect(Math.abs(a - b) < within).toBe(true);

test("positions become world pixels and come back", () => {
  const at = project([35.0116, 135.7681], 12);
  close(at.x, 919741.2534, 1e-3);
  close(at.y, 415297.4298, 1e-3);
  const [lat, lng] = unproject(at, 12);
  close(lat, 35.0116, 1e-9);
  close(lng, 135.7681, 1e-9);
});

test("a box is shown at the closest whole zoom that holds it", () => {
  const kyoto = fit([34.9876, 135.7593], [35.0117, 135.7682], { width: 800, height: 600 }, 48, 17);
  expect(kyoto.zoom).toBe(14);
  close(kyoto.center[0], 34.9996509, 1e-6);
  const world = fit([-40, -170], [60, 170], { width: 1200, height: 800 }, 20, 19);
  expect(world.zoom).toBe(2);
  close(world.center[0], 15.6731101, 1e-6);
  // One position: as close as it may.
  expect(fit([35, 135], [35, 135], { width: 800, height: 600 }, 20, 19).zoom).toBe(19);
  // A map smaller than its padding still shows something.
  expect(fit([34, 134], [35, 135], { width: 30, height: 30 }, 20, 19).zoom).toBe(0);
});

test("a notch of the wheel is a level, a fast turn more", () => {
  expect(wheelLevels(-1)).toBe(1);
  expect(wheelLevels(1)).toBe(-1);
  expect(wheelLevels(-0.1)).toBe(1);
  expect(wheelLevels(-3)).toBe(2);
  expect(wheelLevels(-40)).toBe(4);
  expect(wheelLevels(0)).toBe(0);
});

test("tiles start in the middle, run on across the date line and end at the poles", () => {
  const tiles = tilesIn({ left: -100, top: 0, right: 500, bottom: 500 }, 1, 0);
  expect(tiles.map(({ x, y }) => `${x}/${y}`).sort()).toEqual(["-1/0", "-1/1", "0/0", "0/1", "1/0", "1/1"]);
  expect(tiles[0].x).toBe(0);
  expect(tileUrl("other", { z: 1, x: -1, y: 0 })).toBe("https://tile.openstreetmap.org/1/1/0.png");
  expect(tileUrl("china", { z: 3, x: 6, y: 3 })).toBe("https://webrd02.is.autonavi.com/appmaptile?lang=zh_cn&size=1&scale=1&style=8&x=6&y=3&z=3");
});

test("a tile is kept as long as its server says", () => {
  const until = (headers: Record<string, string>) => freshUntil({ get: (name) => headers[name] ?? null }, 0);
  expect(until({ "cache-control": "public, max-age=600", age: "100", expires: "Thu, 01 Jan 2099 00:00:00 GMT" })).toBe(500_000);
  expect(until({ expires: "Thu, 01 Jan 1970 00:01:00 GMT" })).toBe(60_000);
  expect(until({ expires: "never" })).toBe(0);
  expect(until({ "cache-control": "no-cache" })).toBe(0);
  expect(until({ "cache-control": "no-store, max-age=600" })).toBe(null);
  expect(until({})).toBe(7 * 24 * 60 * 60 * 1000);
});

test("GCJ-02 is WGS-84 moved a few hundred metres, inside China only", () => {
  const [lat, lng] = toGcj(39.9042, 116.4074);
  close(lat, 39.9056, 1e-4);
  close(lng, 116.41364, 1e-4);
  const back = fromGcj(lat, lng);
  close(back[0], 39.9042, 1e-5);
  close(back[1], 116.4074, 1e-5);
  expect(toGcj(51.5, -0.09)).toEqual([51.5, -0.09]);
});
