// Which sheet each asset's picture is on, and the address it is asked for at.
import { expect, test } from "nsh/test";
import { assetUrls } from "../../../../lib/assets";
import { Points, SIDE } from "./scene";
import { PICTURE, SHEET, Shelf, Sheets } from "./sheets";

const uuid = (n: number) => `00000000-0000-7000-8000-${n.toString(16).padStart(12, "0")}`;
/** `count` assets along the rows of a grid that is `side` wide. */
function grid(count: number, side: number) {
  const points = new Points({ ids: [], x: [], y: [], colors: [], regions: [] });
  for (let row = 0; row < count; row++) points.put(uuid(row), (((row % side) + 0.5) / side) * SIDE, ((Math.floor(row / side) + 0.5) / side) * SIDE, -1, -1);
  return points;
}

test("every asset has a picture of its own, on a sheet with its neighbours", () => {
  const points = grid(1024, 32);
  const sheets = new Sheets(points);
  const taken = new Set<string>();
  for (const [row, id] of points.ids.entries()) {
    const { x, y } = sheets.corner(row);
    taken.add(`${sheets.sheet(row)} ${x} ${y}`);
    expect(sheets.ids(sheets.sheet(row))[(y / PICTURE) * 8 + x / PICTURE]).toBe(id);
  }
  expect(taken.size).toBe(1024);
  // A sixteenth of the map is one sheet.
  const corner = points.ids.flatMap((_, row) => (row % 32 < 8 && row < 32 * 8 ? [sheets.sheet(row)] : []));
  expect([corner.length, new Set(corner).size]).toEqual([SHEET, 1]);
});

test("assets that join the map get a sheet once they fill one, and leave the others as they were", () => {
  const points = grid(100, 10);
  const sheets = new Sheets(points);
  const before = [sheets.ids(0), sheets.ids(1)];
  expect(before.map((ids) => ids.length)).toEqual([64, 36]);
  for (let n = 100; n < 163; n++) points.put(uuid(n), 0, 0, -1, -1);
  expect([sheets.sheet(99) >= 0, sheets.sheet(100), sheets.sheet(162)]).toEqual([true, -1, -1]);
  points.put(uuid(163), 0, 0, -1, -1);
  expect([sheets.sheet(100), sheets.sheet(163)]).toEqual([2, 2]);
  expect(sheets.ids(2)).toEqual(Array.from({ length: 64 }, (_, n) => uuid(100 + n)));
  expect(sheets.corner(163)).toEqual({ x: 7 * PICTURE, y: 7 * PICTURE });
  expect([sheets.ids(0), sheets.ids(1)]).toEqual(before);
});

test("a map without assets has no sheets to name", () => {
  const points = grid(0, 1);
  const sheets = new Sheets(points);
  points.put(uuid(1), 0, 0, -1, -1);
  expect(sheets.sheet(0)).toBe(-1);
});

test("a sheet's address holds the bytes of its assets' ids", () => {
  const address = (ids: string[]) => assetUrls.thumbnailSheet(ids).replace(/.*\?assets=/, "");
  expect(address(["550e8400-e29b-41d4-a716-446655440000"])).toBe("VQ6EAOKbQdSnFkRmVUQAAA");
  expect(address(["ffffffff-ffff-ffff-ffff-ffffffffffff", "00000000-0000-0000-0000-000000000001"])).toBe("_____________________wAAAAAAAAAAAAAAAAAAAAE");
  expect(address(["550e8400-e29b-41d4-a716-446655440000", "550e8400-e29b-41d4-a716-446655440000", "550e8400-e29b-41d4-a716-446655440000"]).length).toBe(64);
});

/** A shelf over `count` assets whose loads the test ends itself. */
function shelf(count: number) {
  const loads: { address: string; end: (loaded: boolean) => Promise<void> }[] = [];
  const came: number[] = [];
  const of = new Shelf(
    new Sheets(grid(count, 128)),
    (address) =>
      new Promise((resolve, reject) => {
        const end = async (loaded: boolean) => {
          loads.splice(loads.indexOf(entry), 1);
          if (loaded) resolve();
          else reject(new Error("no image"));
          await new Promise((next) => setTimeout(next, 0));
        };
        const entry = { address, end };
        loads.push(entry);
      }),
    () => came.push(1),
  );
  const rows = Array.from({ length: count }, (_, row) => row);
  const all = async () => {
    while (loads.length) await loads[0]!.end(true);
  };
  return { of, loads, came, rows, all };
}
const named = (token: string) => (ids: string[]) => `${token} ${ids[0]}`;

test("a few sheets are asked for at once, no more than 64, and each is drawn from once it is loaded", async () => {
  const { of, loads, came, rows, all } = shelf(128 * 128);
  of.want(rows, named("a"));
  expect([loads.length, of.of(0)]).toEqual([4, undefined]);
  const first = loads[0]!.address;
  await loads[0]!.end(true);
  expect([of.of(0), came.length, loads.length]).toEqual([first, 1, 4]);
  await all();
  expect(came.length).toBe(64);
  // What is no longer wanted is let go.
  of.want([], null);
  expect(of.of(0)).toBe(undefined);
});

test("a loaded sheet keeps its address under a new token, until that no longer answers", async () => {
  const { of, loads, rows, all } = shelf(64);
  of.want(rows, named("a"));
  await all();
  const first = of.of(0);
  of.want(rows, named("b"));
  expect([loads.length, of.of(0)]).toEqual([0, first]);
  of.want([], null);
  of.want(rows, named("b"));
  expect(loads.map(({ address }) => address)).toEqual([first]);
  await loads[0]!.end(false);
  expect(loads.map(({ address }) => address.slice(0, 1))).toEqual(["b"]);
  await all();
  expect(of.of(0)?.slice(0, 1)).toBe("b");
});

test("a sheet that failed is asked for again with the next drawing, and without a token none is", async () => {
  const { of, loads, came, rows } = shelf(64);
  of.want(rows, null);
  expect(loads.length).toBe(0);
  of.want(rows, named("a"));
  await loads[0]!.end(false);
  expect([loads.length, came.length, of.of(0)]).toEqual([0, 0, undefined]);
  of.want(rows, named("a"));
  expect(loads.length).toBe(1);
});
