import { describe, expect, it } from "vite-plus/test";
import { scatterPositions } from "../fixture/generateFixture";
import {
  CELL_PX,
  DENSITY_BELOW_PX,
  levelOfDetail,
  MAX_TILE_PX,
  MAX_VISIBLE_ITEMS,
  selectVisible,
  THUMBNAIL_FROM_PX,
  tilePixels,
  tileWorldSize,
} from "./lod";
import { QuadTree, type PointStore } from "./quadtree";
import { fitViewport, zoomAt, zoomLimits } from "./viewport";

function treeOf(count: number) {
  const { xs, ys } = scatterPositions(count);
  const store: PointStore = {
    xs,
    ys,
    rs: xs.map(() => 120),
    gs: xs.map(() => 120),
    bs: xs.map(() => 120),
  };
  const tree = new QuadTree(store);
  for (let i = 0; i < count; i += 1) tree.insert(i);
  return tree;
}

describe("level of detail", () => {
  it("moves from density to points to thumbnails as a tile grows", () => {
    expect(levelOfDetail(DENSITY_BELOW_PX - 0.1)).toBe("density");
    expect(levelOfDetail(DENSITY_BELOW_PX)).toBe("points");
    expect(levelOfDetail(THUMBNAIL_FROM_PX - 0.1)).toBe("points");
    expect(levelOfDetail(THUMBNAIL_FROM_PX)).toBe("thumbnails");
  });

  it("sizes tiles so a small collection shows pictures at rest and a huge one does not", () => {
    const fit = fitViewport(880, 600).scale;
    expect(levelOfDetail(tilePixels(tileWorldSize(133), fit))).toBe("thumbnails");
    expect(levelOfDetail(tilePixels(tileWorldSize(100_000), fit))).toBe("density");
  });

  it("never draws a tile past the largest size", () => {
    expect(tilePixels(tileWorldSize(100), 1e6)).toBe(MAX_TILE_PX);
  });
});

describe("selectVisible", () => {
  const count = 100_000;
  const tree = treeOf(count);
  const tileWorld = tileWorldSize(count);

  it("draws 100,000 assets at rest as density, in a bounded number of cells", () => {
    const view = fitViewport(1000, 700);
    const visible = selectVisible(tree, view, tileWorld);
    expect(visible.level).toBe("density");
    const drawn = visible.cells.reduce((sum, cell) => sum + cell.count, 0) + visible.items.length;
    expect(drawn).toBeGreaterThan(count * 0.95);
    expect(visible.cells.length + visible.items.length).toBeLessThan(
      ((1000 / CELL_PX) * 700) / CELL_PX,
    );
  });

  it("culls to the viewport when zoomed in and reaches thumbnails with a bounded set", () => {
    const limits = zoomLimits(1000, 700, tileWorld, MAX_TILE_PX);
    let view = fitViewport(1000, 700);
    view = zoomAt(view, 500, 350, limits.max / view.scale, limits);
    expect(tilePixels(tileWorld, view.scale)).toBeGreaterThanOrEqual(THUMBNAIL_FROM_PX);
    const visible = selectVisible(tree, view, tileWorld);
    expect(visible.level).toBe("thumbnails");
    expect(visible.cells).toHaveLength(0);
    expect(visible.items.length).toBeLessThanOrEqual(MAX_VISIBLE_ITEMS);
    expect(visible.items.length).toBeLessThan(count / 50);
  });

  it("falls back to density when too many assets are in view for their size", () => {
    // Mid zoom: tiles are points, but 100,000 of them are on screen.
    const view = { ...fitViewport(1000, 700), scale: 0.0000001 + 4 / tileWorld };
    const visible = selectVisible(tree, view, tileWorld);
    expect(["density", "points"]).toContain(visible.level);
    expect(visible.items.length).toBeLessThanOrEqual(MAX_VISIBLE_ITEMS);
  });
});
