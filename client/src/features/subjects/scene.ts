// What the map of meaning draws for a camera: pure functions over the assets'
// columns. A place is in millionths of the map's side, as the Server sends it;
// a scale is how many points that side is long on the screen.
import type { components } from "lumilio-api";

type Assets = components["schemas"]["LumenMapAssetsDTO"];

/** One side of the map in the Server's units. */
export const SIDE = 1_000_000;
/** How much of the mean spacing between assets a tile fills. */
const TILE_FILL = 0.55;
/** A tile is never drawn larger than this. */
export const MAX_TILE = 220;
/** Below this a tile is a speck, and only how many there are is drawn. */
const DENSITY_BELOW = 3.5;
/** A cell of the density is this wide. */
const CELL = 7;
/** More assets than this in one drawing are drawn as density, whatever the zoom. */
const MAX_ITEMS = 8000;
/** How much of the shorter side the whole map fills. */
export const FIT = 0.86;

export type Size = { width: number; height: number };
/** A part of the map, in millionths. */
export type Box = { left: number; top: number; right: number; bottom: number };

/** The assets of the map, in columns; one is known by its row. */
export class Points {
  readonly ids: string[];
  readonly x: number[];
  readonly y: number[];
  /** 0xRRGGBB, -1 while it is not known. */
  readonly colors: number[];
  /** The index of the deepest region, -1 for none. */
  readonly regions: number[];
  readonly rows: Map<string, number>;

  constructor(assets: Assets) {
    this.ids = assets.ids;
    this.x = assets.x;
    this.y = assets.y;
    this.colors = assets.colors;
    this.regions = assets.regions;
    this.rows = new Map(assets.ids.map((id, row) => [id, row]));
  }

  put(id: string, x: number, y: number, color: number, region: number): void {
    const row = this.rows.get(id) ?? this.ids.length;
    this.rows.set(id, row);
    this.ids[row] = id;
    this.x[row] = x;
    this.y[row] = y;
    this.colors[row] = color;
    this.regions[row] = region;
  }
}

export const fitScale = ({ width, height }: Size) => Math.max(1, Math.min(width, height) * FIT);

/** A tile's edge at a scale: the more assets, the smaller, so a dense map stays legible. */
export const tileEdge = (count: number, scale: number) => Math.min(MAX_TILE, (TILE_FILL / Math.sqrt(Math.max(count, 16))) * scale);

/** The scales the camera stays within: a little wider than the whole map, to a tile at its largest. */
export function scaleLimits(size: Size, count: number): { min: number; max: number } {
  const fit = fitScale(size);
  return { min: fit * 0.6, max: Math.max(fit * 2, MAX_TILE / tileEdge(count, 1)) };
}

/** An asset's colour for the screen; `unknown` while it has none. */
export const color = (value: number, unknown: string) => (value < 0 ? unknown : `#${value.toString(16).padStart(6, "0")}`);

const within = (points: Points, row: number, box: Box) => points.x[row]! >= box.left && points.x[row]! <= box.right && points.y[row]! >= box.top && points.y[row]! <= box.bottom;

export function grow(box: Box, by: number): Box {
  const x = (box.right - box.left) * by;
  const y = (box.bottom - box.top) * by;
  return { left: box.left - x, top: box.top - y, right: box.right + x, bottom: box.bottom + y };
}
export const contains = (outer: Box, inner: Box) => outer.left <= inner.left && outer.top <= inner.top && outer.right >= inner.right && outer.bottom >= inner.bottom;

/** Whether the assets in `box` are drawn one by one; else only how many there are. */
export function oneByOne(points: Points, box: Box, scale: number): boolean {
  if (tileEdge(points.ids.length, scale) < DENSITY_BELOW) return false;
  let count = 0;
  for (let row = 0; row < points.ids.length; row++) if (within(points, row, box) && ++count > MAX_ITEMS) return false;
  return true;
}

/** The rows in `box` that `lit` lets through. */
export function rowsIn(points: Points, box: Box, lit: (region: number) => boolean): number[] {
  const rows: number[] = [];
  for (let row = 0; row < points.ids.length; row++) if (within(points, row, box) && lit(points.regions[row]!)) rows.push(row);
  return rows;
}

/** Draws a square of the density: its middle, its size on the screen, its colour (-1 for none known) and how solid it is. */
export type Square = (x: number, y: number, size: number, color: number, alpha: number) => void;

/**
 * Assets too small or too many to tell apart, gathered into cells that hold
 * still while the scale does: the more in one, the more solid it is. `rows`
 * are in `box`.
 */
export function density(points: Points, rows: number[], box: Box, scale: number, draw: Square): void {
  const step = (CELL / scale) * SIDE;
  const left = Math.floor(box.left / step);
  const top = Math.floor(box.top / step);
  const columns = Math.floor(box.right / step) - left + 1;
  const length = columns * (Math.floor(box.bottom / step) - top + 1);
  const counts = new Int32Array(length);
  const last = new Int32Array(length);
  // How many of a cell's assets have a colour, and the sums of its parts.
  const known = new Int32Array(length);
  const sums = [new Int32Array(length), new Int32Array(length), new Int32Array(length)] as const;
  for (const row of rows) {
    const at = (Math.floor(points.y[row]! / step) - top) * columns + Math.floor(points.x[row]! / step) - left;
    counts[at]!++;
    last[at] = row;
    const value = points.colors[row]!;
    if (value < 0) continue;
    known[at]!++;
    sums[0][at]! += value >> 16;
    sums[1][at]! += (value >> 8) & 255;
    sums[2][at]! += value & 255;
  }
  const speck = Math.max(2, tileEdge(points.ids.length, scale));
  for (let at = 0; at < length; at++) {
    const count = counts[at]!;
    if (!count) continue;
    const mean = (sum: Int32Array) => Math.round(sum[at]! / known[at]!);
    const color = known[at] ? (mean(sums[0]) << 16) | (mean(sums[1]) << 8) | mean(sums[2]) : -1;
    if (count === 1) draw(points.x[last[at]!]!, points.y[last[at]!]!, speck, color, 0.9);
    else draw((left + (at % columns) + 0.5) * step, (top + Math.floor(at / columns) + 0.5) * step, CELL + 0.5, color, Math.min(1, 0.3 + 0.2 * Math.log2(count + 1)));
  }
}

/** The nearest of `rows` to a place, within a square `reach` millionths around it, as assets are squares; -1 for none. */
export function nearest(points: Points, rows: number[], x: number, y: number, reach: number): number {
  let found = -1;
  let least = reach;
  for (const row of rows) {
    const away = Math.max(Math.abs(points.x[row]! - x), Math.abs(points.y[row]! - y));
    if (away > least) continue;
    found = row;
    least = away;
  }
  return found;
}

/** Waiting assets shown at most; how many there are is said in words. */
export const MAX_WAITING = 1200;
const WAITING = { spacing: 14, rows: 3, side: 16 };
/** Kept for them above the foot. */
export const WAITING_HEIGHT = 64;

/** Where the waiting assets stand: centred rows of points, the last of them `foot` above the lower edge. */
export function waitingPlaces(count: number, { width, height }: Size, foot: number): { x: number; y: number }[] {
  const shown = Math.min(count, MAX_WAITING);
  const room = Math.max(1, Math.floor((width - WAITING.side * 2) / WAITING.spacing));
  const rows = Math.min(WAITING.rows, Math.ceil(shown / room));
  const columns = Math.min(room, Math.ceil(shown / Math.max(rows, 1)));
  return Array.from({ length: Math.min(shown, rows * columns) }, (_, index) => {
    const row = Math.floor(index / columns);
    const inRow = Math.min(columns, shown - row * columns);
    return { x: width / 2 + ((index % columns) - (inRow - 1) / 2) * WAITING.spacing, y: height - foot - (rows - 1 - row) * WAITING.spacing };
  });
}
