import type { QuadTree, TreeCell } from "./quadtree";
import type { Rect, Viewport } from "./viewport";

/** How much of the mean spacing between assets a tile fills at rest. */
const TILE_FILL = 0.65;
/** A tile is never drawn larger than this, in pixels. */
export const MAX_TILE_PX = 220;
/** Below this a tile is a speck: only density is drawn. */
export const DENSITY_BELOW_PX = 3.5;
/** From this a tile shows its picture; between the two it is a point of colour. */
export const THUMBNAIL_FROM_PX = 14;
/** A density cell is this many pixels across. */
export const CELL_PX = 7;
/** More visible assets than this fall back to density, whatever the zoom. */
export const MAX_VISIBLE_ITEMS = 6000;

export type LevelOfDetail = "density" | "points" | "thumbnails";

/** Tile edge in world units: it shrinks with the collection so a dense map stays legible. */
export function tileWorldSize(assetCount: number): number {
  return TILE_FILL / Math.sqrt(Math.max(assetCount, 16));
}

export function tilePixels(tileWorld: number, scale: number): number {
  return Math.min(MAX_TILE_PX, tileWorld * scale);
}

export function levelOfDetail(tilePx: number): LevelOfDetail {
  if (tilePx < DENSITY_BELOW_PX) return "density";
  if (tilePx < THUMBNAIL_FROM_PX) return "points";
  return "thumbnails";
}

export interface VisibleSet {
  level: LevelOfDetail;
  /** Aggregated nodes, drawn as density cells. */
  cells: TreeCell[];
  /** Asset indices to draw one by one. */
  items: number[];
}

/**
 * Choose what to draw for a viewport: culled to the screen, aggregated when the
 * assets are specks or too many to draw, individual otherwise.
 */
export function selectVisible(
  tree: QuadTree,
  viewport: Viewport,
  tileWorld: number,
  marginPx = 24,
): VisibleSet {
  const rect: Rect = {
    minX: (0 - marginPx - viewport.width / 2) / viewport.scale + viewport.cx,
    minY: (0 - marginPx - viewport.height / 2) / viewport.scale + viewport.cy,
    maxX: (viewport.width + marginPx - viewport.width / 2) / viewport.scale + viewport.cx,
    maxY: (viewport.height + marginPx - viewport.height / 2) / viewport.scale + viewport.cy,
  };
  const tilePx = tilePixels(tileWorld, viewport.scale);
  let level = levelOfDetail(tilePx);
  if (level !== "density" && tree.countInRect(rect) > MAX_VISIBLE_ITEMS) level = "density";

  const cells: TreeCell[] = [];
  const items: number[] = [];
  const cellWorld = level === "density" ? CELL_PX / viewport.scale : 0;
  tree.collect(
    rect,
    cellWorld,
    (cell) => cells.push(cell),
    (index) => items.push(index),
  );
  if (level === "density" && items.length > MAX_VISIBLE_ITEMS) {
    // Specks in sparse areas are sampled, not all drawn: the cells carry the density.
    const every = Math.ceil(items.length / MAX_VISIBLE_ITEMS);
    return { level, cells, items: items.filter((_, k) => k % every === 0) };
  }
  return { level, cells, items };
}
