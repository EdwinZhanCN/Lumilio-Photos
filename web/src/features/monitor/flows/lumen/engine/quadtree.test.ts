import { describe, expect, it } from "vite-plus/test";
import { mulberry32 } from "../fixture/generateFixture";
import { QuadTree, type PointStore, type TreeCell } from "./quadtree";

function build(count: number, seed = 1): { store: PointStore; tree: QuadTree } {
  const random = mulberry32(seed);
  const store: PointStore = { xs: [], ys: [], rs: [], gs: [], bs: [] };
  const tree = new QuadTree(store);
  for (let i = 0; i < count; i += 1) {
    store.xs.push(random());
    store.ys.push(random());
    store.rs.push(200);
    store.gs.push(100);
    store.bs.push(50);
    tree.insert(i);
  }
  return { store, tree };
}

const brute = (
  store: PointStore,
  rect: { minX: number; minY: number; maxX: number; maxY: number },
) =>
  store.xs
    .map((x, i) => i)
    .filter(
      (i) =>
        store.xs[i] >= rect.minX &&
        store.xs[i] <= rect.maxX &&
        store.ys[i] >= rect.minY &&
        store.ys[i] <= rect.maxY,
    );

describe("QuadTree", () => {
  it("answers a rectangle query exactly", () => {
    const { store, tree } = build(2000);
    const rect = { minX: 0.2, minY: 0.3, maxX: 0.55, maxY: 0.6 };
    const found: number[] = [];
    tree.query(rect, (index) => found.push(index));
    expect(found.sort((a, b) => a - b)).toEqual(brute(store, rect));
  });

  it("counts a rectangle without visiting what it contains", () => {
    const { store, tree } = build(5000, 4);
    const rect = { minX: 0.1, minY: 0.1, maxX: 0.9, maxY: 0.7 };
    expect(tree.countInRect(rect)).toBe(brute(store, rect).length);
    expect(tree.size).toBe(5000);
  });

  it("finds the k nearest in order, honouring a filter and a radius", () => {
    const { store, tree } = build(1500, 9);
    const near = tree.nearestK(0.5, 0.5, 5);
    const expected = store.xs
      .map((x, i) => ({ i, d: (x - 0.5) ** 2 + (store.ys[i] - 0.5) ** 2 }))
      .sort((a, b) => a.d - b.d)
      .slice(0, 5)
      .map((entry) => entry.i);
    expect(near).toEqual(expected);

    const skipped = tree.nearestK(0.5, 0.5, 5, Infinity, (index) => index !== expected[0]);
    expect(skipped).not.toContain(expected[0]);
    expect(skipped[0]).toBe(expected[1]);

    expect(tree.nearest(0.5, 0.5, 0.0000001)).toBe(-1);
  });

  it("keeps every asset when many share one position", () => {
    const store: PointStore = { xs: [], ys: [], rs: [], gs: [], bs: [] };
    const tree = new QuadTree(store);
    for (let i = 0; i < 200; i += 1) {
      store.xs.push(0.25);
      store.ys.push(0.25);
      store.rs.push(0);
      store.gs.push(0);
      store.bs.push(0);
      tree.insert(i);
    }
    expect(tree.countInRect({ minX: 0, minY: 0, maxX: 1, maxY: 1 })).toBe(200);
  });

  describe("collect", () => {
    it("reports every asset in view when no cell size is asked for", () => {
      const { store, tree } = build(3000, 2);
      const rect = { minX: 0, minY: 0, maxX: 0.5, maxY: 0.5 };
      const items: number[] = [];
      const cells: TreeCell[] = [];
      tree.collect(
        rect,
        0,
        (cell) => cells.push(cell),
        (index) => items.push(index),
      );
      expect(cells).toHaveLength(0);
      expect(items.sort((a, b) => a - b)).toEqual(brute(store, rect));
    });

    it("aggregates into cells and loses no asset: cells plus items cover what is inside", () => {
      const { tree } = build(4000, 5);
      const rect = { minX: 0, minY: 0, maxX: 1, maxY: 1 };
      const cells: TreeCell[] = [];
      const items: number[] = [];
      tree.collect(
        rect,
        0.05,
        (cell) => cells.push(cell),
        (index) => items.push(index),
      );
      const total = cells.reduce((sum, cell) => sum + cell.count, 0) + items.length;
      expect(total).toBe(4000);
      expect(cells.length).toBeLessThan(4000 / 4);
      // The mean colour of a cell is the mean of what it holds.
      expect(cells[0].r).toBeCloseTo(200);
      expect(cells[0].g).toBeCloseTo(100);
    });

    it("culls nodes outside the rectangle", () => {
      const { tree } = build(4000, 6);
      const cells: TreeCell[] = [];
      tree.collect(
        { minX: 0.9, minY: 0.9, maxX: 0.95, maxY: 0.95 },
        0.02,
        (c) => cells.push(c),
        () => {},
      );
      for (const cell of cells) {
        expect(cell.x).toBeLessThanOrEqual(0.95);
        expect(cell.y).toBeLessThanOrEqual(0.95);
        expect(cell.x + cell.size).toBeGreaterThanOrEqual(0.9);
      }
    });
  });
});
