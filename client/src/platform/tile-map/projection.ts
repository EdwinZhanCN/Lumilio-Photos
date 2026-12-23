// The map's plane: Web Mercator in world pixels, where zoom z is
// 256 · 2^z pixels wide, and the steps Leaflet takes on it (the web's map),
// so both maps look at the same place. Pure, without nsh.
import { TILE_SIZE, type Position } from "./shared";

export type Point = { x: number; y: number };
export type Size = { width: number; height: number };

const MAX_LATITUDE = 85.0511287798;

export const worldSize = (zoom: number) => TILE_SIZE * 2 ** zoom;
export const clamp = (value: number, min: number, max: number) => Math.max(min, Math.min(max, value));
/** Modulo that is never negative. */
export const mod = (value: number, size: number) => ((value % size) + size) % size;

export function project([lat, lng]: Position, zoom: number): Point {
  const world = worldSize(zoom);
  const sin = Math.sin((clamp(lat, -MAX_LATITUDE, MAX_LATITUDE) * Math.PI) / 180);
  return { x: world * (lng / 360 + 0.5), y: world * (0.5 - Math.log((1 + sin) / (1 - sin)) / (4 * Math.PI)) };
}

export function unproject({ x, y }: Point, zoom: number): Position {
  const world = worldSize(zoom);
  return [(Math.atan(Math.sinh(Math.PI * (1 - (2 * y) / world))) * 180) / Math.PI, (x / world - 0.5) * 360];
}

/** The closest whole zoom that shows the box with `padding` on every side, and the box's middle (Leaflet's fitBounds). */
export function fit(southWest: Position, northEast: Position, size: Size, padding: number, maxZoom: number): { center: Position; zoom: number } {
  const a = project(southWest, 0);
  const b = project(northEast, 0);
  const scale = Math.min((size.width - 2 * padding) / Math.abs(b.x - a.x), (size.height - 2 * padding) / Math.abs(b.y - a.y));
  // The epsilon keeps a box that fits exactly from losing a level to rounding.
  const zoom = scale > 0 ? clamp(Math.floor(Math.log2(scale) + 1e-6), 0, maxZoom) : 0;
  return { center: unproject({ x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }, 0), zoom };
}

/** How many levels a turn of the mouse wheel zooms, over the notches turned together: Leaflet's curve, at least one. */
export function wheelLevels(lines: number): number {
  if (!lines) return 0;
  const turned = Math.abs(lines * 50) / 240;
  return -Math.sign(lines) * Math.ceil((4 * Math.log(2 / (1 + Math.exp(-turned)))) / Math.LN2);
}

export type TileId = { z: number; x: number; y: number };

/**
 * The tiles under a box of world pixels at zoom `z`, with `ring` more around
 * it, nearest its middle first. `x` runs on past the world's edge (the map
 * repeats); there is nothing above or below it.
 */
export function tilesIn(box: { left: number; top: number; right: number; bottom: number }, z: number, ring: number): TileId[] {
  const middle = { x: (box.left + box.right) / 2 / TILE_SIZE - 0.5, y: (box.top + box.bottom) / 2 / TILE_SIZE - 0.5 };
  const tiles: TileId[] = [];
  for (let y = Math.max(0, Math.floor(box.top / TILE_SIZE) - ring); y <= Math.min(2 ** z - 1, Math.ceil(box.bottom / TILE_SIZE) - 1 + ring); y++)
    for (let x = Math.floor(box.left / TILE_SIZE) - ring; x <= Math.ceil(box.right / TILE_SIZE) - 1 + ring; x++) tiles.push({ z, x, y });
  const distance = (tile: TileId) => (tile.x - middle.x) ** 2 + (tile.y - middle.y) ** 2;
  return tiles.sort((a, b) => distance(a) - distance(b));
}
