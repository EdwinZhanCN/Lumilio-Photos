import { describe, expect, it } from "vite-plus/test";
import { nearestByPosition, placedNeighbours } from "./neighbours";
import { QuadTree, type PointStore } from "./quadtree";
import { layoutWaiting, MAX_WAITING_POINTS } from "./waiting";

describe("placedNeighbours", () => {
  const indexById = new Map([
    ["a", 0],
    ["b", 1],
    ["c", 2],
    ["d", 3],
  ]);

  it("keeps the Server's order and drops the asset itself, duplicates, and anything not on the map", () => {
    expect(placedNeighbours(["a", "waiting", "c", "c", "b", "d"], indexById, 0)).toEqual([2, 1, 3]);
  });

  it("returns at most five", () => {
    const many = new Map(Array.from({ length: 12 }, (_, i) => [`n${i}`, i + 1] as const));
    const ids = Array.from(many.keys());
    expect(placedNeighbours(ids, many, 0)).toHaveLength(5);
    expect(placedNeighbours(ids, many, 0, 2)).toEqual([1, 2]);
  });

  it("is empty when nothing it names is placed", () => {
    expect(placedNeighbours(["x", "y"], indexById, 0)).toEqual([]);
  });
});

describe("nearestByPosition", () => {
  it("finds the five nearest, nearest first, never the asset itself", () => {
    const store: PointStore = { xs: [], ys: [], rs: [], gs: [], bs: [] };
    const tree = new QuadTree(store);
    for (let i = 0; i < 40; i += 1) {
      store.xs.push(i / 40);
      store.ys.push(0.5);
      store.rs.push(0);
      store.gs.push(0);
      store.bs.push(0);
      tree.insert(i);
    }
    expect(nearestByPosition(tree, store, 10)).toEqual(
      [9, 11, 8, 12, 7].sort((a, b) => Math.abs(a - 10) - Math.abs(b - 10) || a - b),
    );
  });
});

describe("layoutWaiting", () => {
  it("centres the waiting points along the bottom edge in a few rows", () => {
    const points = layoutWaiting(29, 880, 600);
    expect(points).toHaveLength(29);
    const ys = new Set(points.map((point) => point.y));
    expect(ys.size).toBeLessThanOrEqual(3);
    expect(Math.max(...ys)).toBeLessThan(600);
    const xs = points.map((point) => point.x);
    expect((Math.min(...xs) + Math.max(...xs)) / 2).toBeCloseTo(440, 0);
  });

  it("is deterministic and keeps every point inside the width", () => {
    const a = layoutWaiting(500, 390, 700);
    const b = layoutWaiting(500, 390, 700);
    expect(a).toEqual(b);
    for (const point of a) {
      expect(point.x).toBeGreaterThanOrEqual(0);
      expect(point.x).toBeLessThanOrEqual(390);
    }
  });

  it("draws a bounded number of points however many assets wait", () => {
    expect(layoutWaiting(50_000, 1000, 700).length).toBe(MAX_WAITING_POINTS);
    expect(layoutWaiting(0, 1000, 700)).toEqual([]);
  });
});
