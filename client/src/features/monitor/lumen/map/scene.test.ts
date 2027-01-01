// What the map draws for a camera, and which names it puts over it.
import { expect, test } from "nsh/test";
import { around, countsIn, placeNames, readRegions, searchRegions, subjects, withInner, type Region, type RegionDTO } from "./regions";
import { density, nearest, oneByOne, Points, rowsIn, scaleLimits, SIDE, tileEdge, waitingPlaces } from "./scene";

const whole = { left: 0, top: 0, right: SIDE, bottom: SIDE };
const size = { width: 1000, height: 1000 };

/** `side` × `side` assets in a grid, the left half in region 1, the right in region 2. */
function grid(side: number) {
  const points = new Points({ ids: [], x: [], y: [], colors: [], regions: [] });
  for (let row = 0; row < side * side; row++) {
    const x = (((row % side) + 0.5) / side) * SIDE;
    points.put(`a${row}`, x, ((Math.floor(row / side) + 0.5) / side) * SIDE, row % 7 === 0 ? -1 : 0x204060, x < SIDE / 2 ? 1 : 2);
  }
  return points;
}
const region = (id: string, box: [number, number, number, number], count: number, more: Partial<RegionDTO> = {}): RegionDTO => ({
  id,
  level: 0,
  hidden: false,
  min_x: box[0],
  min_y: box[1],
  max_x: box[2],
  max_y: box[3],
  x: (box[0] + box[2]) / 2,
  y: (box[1] + box[3]) / 2,
  count,
  name: { en: id, zh: `${id}中` },
  ...more,
});
const half = SIDE / 2;
const regions = (more: Partial<RegionDTO> = {}) => [
  region("outdoors", [0, 0, SIDE, SIDE], 400),
  region("beach", [0, 0, half, SIDE], 200, { level: 1, parent_id: "outdoors", ...more }),
  region("forest", [half, 0, SIDE, SIDE], 200, { level: 1, parent_id: "outdoors" }),
];

test("assets are drawn one by one while there is room, and as density when not", () => {
  const few = grid(20);
  expect(oneByOne(few, whole, 900)).toBe(true);
  expect(rowsIn(few, { ...whole, right: half }, () => true)).toHaveLength(200);
  expect(rowsIn(few, whole, (at) => at === 2)).toHaveLength(200);
  const many = grid(200);
  expect(tileEdge(40_000, 900)).toBeLessThan(3.5);
  expect(oneByOne(many, whole, 900)).toBe(false);
  // Closer in, each has its square again.
  expect(oneByOne(many, { left: 0, top: 0, right: SIDE / 5, bottom: SIDE / 5 }, 4500)).toBe(true);
  // A tile as large as it gets ends the zoom.
  const { max } = scaleLimits(size, 40_000);
  expect(Math.round(tileEdge(40_000, max))).toBe(220);
});

test("a density cell has the mean colour of its assets, those without one left out", () => {
  const points = new Points({ ids: ["a", "b", "c", "d"], x: [100, 200, 300, 900_000], y: [100, 100, 100, 900_000], colors: [0x100000, 0x300000, -1, -1], regions: [0, 0, 0, 0] });
  const cells: { x: number; y: number; color: number; alpha: number }[] = [];
  density(points, [0, 1, 2, 3], whole, 1000, (x, y, _, color, alpha) => cells.push({ x, y, color, alpha }));
  expect(cells).toHaveLength(2);
  expect(cells[0]!.color).toBe(0x200000);
  expect(Math.abs(cells[0]!.alpha - 0.7)).toBeLessThan(1e-9);
  // One alone stands at its own place.
  expect(cells[1]).toMatchObject({ x: 900_000, y: 900_000, color: -1, alpha: 0.9 });
});

test("the nearest asset in reach is the one pointed at", () => {
  const points = grid(10);
  expect(
    nearest(
      points,
      rowsIn(points, whole, () => true),
      151_000,
      52_000,
      40_000,
    ),
  ).toBe(1);
  expect(nearest(points, [0], 900_000, 900_000, 40_000)).toBe(-1);
});

test("an asset read again moves nobody's row", () => {
  const points = grid(2);
  points.put("a1", 5, 6, 7, 2);
  expect(points.ids).toHaveLength(4);
  expect([points.x[1], points.y[1], points.colors[1]]).toEqual([5, 6, 7]);
  points.put("new", 1, 2, 3, -1);
  expect(points.rows.get("new")).toBe(4);
});

test("names follow the language, the user's own before Lumi's", () => {
  const [, beach] = readRegions(regions({ custom_name: "Our beach" }), "en-US");
  expect(beach).toMatchObject({ name: "Our beach", given: "beach", parent: 0 });
  expect(readRegions(regions(), "zh-Hans")[2]!.name).toBe("forest中");
});

test("a region gives way to the named ones inside it once it is large", () => {
  const points = grid(20);
  const all = readRegions(regions(), "en");
  const counts = countsIn(points, all, whole);
  expect(counts).toEqual([400, 200, 200]);
  const named = (view: typeof whole, screen: typeof size, list: Region[] = all, shown = new Set<string>()) =>
    placeNames(list, countsIn(points, list, view), view, screen, 96, shown).map(({ name }) => name);
  expect(named(whole, { width: 400, height: 400 })).toEqual(["outdoors"]);
  expect(named(whole, size)).toEqual(["beach", "forest"]);
  // With one of them hidden there is nothing to give way to.
  expect(named(whole, size, readRegions(regions({ hidden: true }), "en"))).toEqual(["outdoors"]);
  // Too small, unless its name already shows.
  expect(named(whole, { width: 130, height: 130 })).toEqual([]);
  expect(named(whole, { width: 130, height: 130 }, all, new Set(["outdoors"]))).toEqual(["outdoors"]);
});

test("a region without a name between two others hides neither", () => {
  const points = grid(20);
  const inner = ["beach", "forest"].map((id, at) => region(id, at ? [half, 0, SIDE, SIDE] : [0, 0, half, SIDE], 200, { level: 2, parent_id: "quiet" }));
  const nested = readRegions([region("outdoors", [0, 0, SIDE, SIDE], 400), region("quiet", [0, 0, SIDE, SIDE], 400, { level: 1, parent_id: "outdoors", name: undefined }), ...inner], "en");
  points.regions.forEach((at, row) => (points.regions[row] = at + 1));
  const named = (wide: number) => placeNames(nested, countsIn(points, nested, whole), whole, { width: wide, height: wide }, 96, new Set()).map(({ name }) => name);
  expect(named(400)).toEqual(["outdoors"]);
  expect(named(1000)).toEqual(["beach", "forest"]);
});

test("names do not lie over one another", () => {
  const points = grid(20);
  const same = readRegions([region("one", [0, 0, SIDE, SIDE], 300), region("two", [0, 0, SIDE, SIDE], 400)], "en");
  points.regions.forEach((at, row) => (points.regions[row] = at - 1));
  expect(placeNames(same, countsIn(points, same, whole), whole, size, 96, new Set()).map(({ name }) => name)).toEqual(["two"]);
});

test("subjects are the largest named regions; a search finds hidden ones too", () => {
  const all = readRegions([...regions({ hidden: true }), region("night", [0, 0, 1, 1], 500), region("quiet", [0, 0, 1, 1], 900, { name: undefined })], "en");
  expect(subjects(all).map(({ id }) => id)).toEqual(["night", "outdoors"]);
  expect(searchRegions(all, " BEA ").map(({ id }) => id)).toEqual(["beach"]);
  expect(searchRegions(all, " ")).toEqual([]);
  expect([...withInner(all, ({ id }) => id === "outdoors")]).toEqual([0, 1, 2]);
  expect(around(all.slice(1, 3))).toEqual(whole);
});

test("waiting assets stand in at most three centred rows", () => {
  expect(waitingPlaces(0, size, 64)).toEqual([]);
  const places = waitingPlaces(3, size, 64);
  expect(places.map(({ x }) => x)).toEqual([486, 500, 514]);
  const many = waitingPlaces(1000, size, 64);
  expect(new Set(many.map(({ y }) => y)).size).toBe(3);
  expect(Math.min(...many.map(({ x }) => x))).toBeGreaterThan(0);
});
