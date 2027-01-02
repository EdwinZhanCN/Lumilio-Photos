// What the map draws for a camera, and which names it puts over it.
import { expect, test } from "nsh/test";
import { countsIn, hiddenRegions, inside, outside, placeNames, readCovers, readRegions, stepInto, subjects, withInner, type Placing, type Region, type RegionDTO } from "./regions";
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
  // An asset is drawn square: its corner is on it.
  expect(nearest(points, [0], 50_000 + 39_000, 50_000 - 39_000, 40_000)).toBe(0);
  expect(nearest(points, [0], 50_000 + 41_000, 50_000, 40_000)).toBe(-1);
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

/** The names for a view of `points`, as a map of `screen` places them. */
function place(points: Points, regions: Region[], screen: typeof size, more: Partial<Placing> = {}) {
  const view = more.view ?? whole;
  return placeNames(regions, { totals: countsIn(points, regions, whole), counts: countsIn(points, regions, view), view, size: screen, foot: 96, shown: new Set(), covers: false, ...more });
}

test("a region gives way to the named ones inside it once it is large", () => {
  const points = grid(20);
  const all = readRegions(regions(), "en");
  expect(countsIn(points, all, whole)).toEqual([400, 200, 200]);
  const named = (screen: typeof size, list: Region[] = all, more: Partial<Placing> = {}) => place(points, list, screen, more).map(({ name }) => name);
  expect(named({ width: 400, height: 400 })).toEqual(["outdoors"]);
  expect(named(size)).toEqual(["beach", "forest"]);
  // With one of them hidden there is nothing to give way to.
  expect(named(size, readRegions(regions({ hidden: true }), "en"))).toEqual(["outdoors"]);
  // A part with few of a region's assets does not name it, unless its name already shows.
  const part = { view: { left: 0, top: SIDE * 0.4, right: SIDE * 0.3, bottom: SIDE * 0.55 } };
  expect(named(size, all, part)).toEqual([]);
  expect(named(size, all, { ...part, shown: new Set(["beach"]) })).toEqual(["beach"]);
});

test("a region without a name between two others hides neither", () => {
  const points = grid(20);
  const inner = ["beach", "forest"].map((id, at) => region(id, at ? [half, 0, SIDE, SIDE] : [0, 0, half, SIDE], 200, { level: 2, parent_id: "quiet" }));
  const nested = readRegions([region("outdoors", [0, 0, SIDE, SIDE], 400), region("quiet", [0, 0, SIDE, SIDE], 400, { level: 1, parent_id: "outdoors", name: undefined }), ...inner], "en");
  points.regions.forEach((at, row) => (points.regions[row] = at + 1));
  const named = (wide: number) => place(points, nested, { width: wide, height: wide }).map(({ name }) => name);
  expect(named(400)).toEqual(["outdoors"]);
  expect(named(1000)).toEqual(["beach", "forest"]);
  expect(inside(nested, 0, []).map(({ id }) => id)).toEqual(["beach", "forest"]);
  expect([outside(nested, 2), outside(nested, 1), outside(nested, 0), outside(nested, -1)]).toEqual([0, 0, -1, -1]);
});

test("names and covers do not lie over one another", () => {
  const points = grid(20);
  const same = readRegions([region("one", [0, 0, SIDE, SIDE], 300), region("two", [0, 0, SIDE, SIDE], 400)], "en");
  points.regions.forEach((_, row) => (points.regions[row] = row % 4 ? 1 : 0));
  expect(place(points, same, size).map(({ name }) => name)).toEqual(["two"]);
  expect(place(points, same, size, { covers: true }).map(({ name }) => name)).toEqual(["two"]);
});

test("while assets are small each subject has a cover, larger for more assets, a nameless one too", () => {
  const points = grid(20);
  const two = readRegions([region("beach", [0, 0, half, SIDE], 200), region("quiet", [half, 0, SIDE, SIDE], 200, { name: undefined })], "en");
  // The right half has a quarter of what the left has.
  points.regions.forEach((at, row) => (points.regions[row] = at === 1 || row % 4 === 0 ? 0 : row % 4 === 1 ? 1 : -1));
  const [beach, quiet] = place(points, two, size, { covers: true });
  expect([beach!.name, quiet!.name]).toEqual(["beach", ""]);
  expect(beach!.cover).toBe(92);
  expect(quiet!.cover).toBeLessThan(beach!.cover);
  expect(quiet!.cover >= 44).toBe(true);
  // Without covers only names show.
  expect(place(points, two, size).map(({ name }) => name)).toEqual(["beach"]);
  const low = (SIDE * 330) / 390;
  // All of a cover and its name stay on the map.
  const edge = place(
    points,
    readRegions([region("beach", [0, 0, 1, 1], 200), region("quiet", [SIDE, low, SIDE, low], 200)], "en"),
    { width: 390, height: 330 },
    { covers: true, foot: 0, view: { ...whole, bottom: low } },
  );
  for (const { x, y, width, cover } of edge) {
    expect(x - width / 2 >= 0 && x + width / 2 <= 390).toBe(true);
    expect(y - cover / 2 >= 0 && y + cover / 2 + 24 <= 330).toBe(true);
  }
  expect(edge).toHaveLength(2);
});

test("a region's cover is the asset nearest its middle, one of a region inside it too", () => {
  const points = grid(20);
  const all = readRegions([...regions(), region("empty", [0, 0, 1, 1], 0)], "en");
  const covers = readCovers(points, all);
  for (const at of [0, 1, 2]) {
    expect(Math.abs(points.x[covers[at]!]! - all[at]!.x) <= SIDE / 40).toBe(true);
    expect(Math.abs(points.y[covers[at]!]! - all[at]!.y) <= SIDE / 40).toBe(true);
  }
  expect(points.regions[covers[1]!]).toBe(1);
  expect(covers[3]).toBe(-1);
});

test("a press goes one region further in, and from elsewhere to the asset's subject", () => {
  const all = readRegions([...regions(), region("night", [0, 0, 1, 1], 500)], "en");
  expect(stepInto(all, 1, -1)).toBe(0);
  expect(stepInto(all, 1, 0)).toBe(1);
  expect(stepInto(all, 1, 1)).toBe(1);
  expect(stepInto(all, 1, 3)).toBe(0);
  expect(stepInto(all, -1, 0)).toBe(-1);
  // One without a name, or that is hidden, is not gone into.
  expect(stepInto(readRegions(regions({ hidden: true }), "en"), 1, 0)).toBe(0);
});

test("subjects are the top-level regions, the largest first, and a region holds those inside it", () => {
  const all = readRegions([...regions(), region("night", [0, 0, 1, 1], 500), region("quiet", [0, 0, 1, 1], 900, { name: undefined })], "en");
  expect(subjects(all, []).map(({ id }) => id)).toEqual(["quiet", "night", "outdoors"]);
  // What is counted now goes before what the Server counted.
  expect(subjects(all, [1000, 1, 1, 10, 20]).map(({ id }) => id)).toEqual(["outdoors", "quiet", "night"]);
  expect([...withInner(all, ({ id }) => id === "outdoors")]).toEqual([0, 1, 2]);
});

test("waiting assets stand in at most three centred rows", () => {
  expect(waitingPlaces(0, size, 64)).toEqual([]);
  const places = waitingPlaces(3, size, 64);
  expect(places.map(({ x }) => x)).toEqual([486, 500, 514]);
  const many = waitingPlaces(1000, size, 64);
  expect(new Set(many.map(({ y }) => y)).size).toBe(3);
  expect(Math.min(...many.map(({ x }) => x))).toBeGreaterThan(0);
});

test("what is inside a hidden region is hidden with it, and each hidden one is listed", () => {
  const points = grid(20);
  const all = readRegions([region("outdoors", [0, 0, SIDE, SIDE], 400, { hidden: true }), ...regions({ hidden: true }).slice(1)], "en");
  expect(all.map(({ covered }) => covered)).toEqual([true, true, true]);
  expect(place(points, all, size, { covers: true })).toEqual([]);
  expect(subjects(all, [])).toEqual([]);
  expect(hiddenRegions(all, []).map(({ id }) => id)).toEqual(["outdoors", "beach"]);
});
