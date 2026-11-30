import type { PointStore } from "./quadtree";
import { QuadTree } from "./quadtree";

/** The neighbours an asset sits beside: the five nearest. */
export const NEIGHBOUR_COUNT = 5;

/**
 * Map the Server's neighbour ids to placed assets, in order, dropping the
 * asset itself, duplicates, and any neighbour that is not on the map yet
 * (still waiting or in flight).
 */
export function placedNeighbours(
  neighbourIds: readonly string[],
  indexById: ReadonlyMap<string, number>,
  self: number,
  limit = NEIGHBOUR_COUNT,
): number[] {
  const out: number[] = [];
  for (const id of neighbourIds) {
    const index = indexById.get(id);
    if (index === undefined || index === self || out.includes(index)) continue;
    out.push(index);
    if (out.length === limit) break;
  }
  return out;
}

/** Nearest neighbours by position: how a fixture or a test derives a neighbour table. */
export function nearestByPosition(
  tree: QuadTree,
  store: PointStore,
  index: number,
  k = NEIGHBOUR_COUNT,
): number[] {
  return tree
    .nearestK(store.xs[index], store.ys[index], k + 1, Infinity, (candidate) => candidate !== index)
    .slice(0, k);
}
