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
/** More assets than this on the screen are drawn as density, whatever the zoom. */
const MAX_ITEMS = 6000;
/** How much of the shorter side the whole map fills. */
const FIT = 0.86;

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

/** Whether the assets in `view` are drawn one by one; else only how many there are. */
export function oneByOne(points: Points, view: Box, scale: number): boolean {
  if (tileEdge(points.ids.length, scale) < DENSITY_BELOW) return false;
  let count = 0;
  for (let row = 0; row < points.ids.length; row++) if (within(points, row, view) && ++count > MAX_ITEMS) return false;
  return true;
}

/** The rows in `box` that `lit` lets through. */
export function rowsIn(points: Points, box: Box, lit: (region: number) => boolean): number[] {
  const rows: number[] = [];
  for (let row = 0; row < points.ids.length; row++) if (within(points, row, box) && lit(points.regions[row]!)) rows.push(row);
  return rows;
}

/** A square of the density; `x` and `y` are its middle, `size` is on the screen. */
export type Cell = { x: number; y: number; size: number; color: number; alpha: number };

/**
 * Assets too small or too many to tell apart, gathered into cells that hold
 * still while the scale does: the more in one, the more solid it is.
 */
export function density(points: Points, rows: number[], scale: number): Cell[] {
  const step = (CELL / scale) * SIDE;
  const columns = 1 << 20;
  const cells = new Map<number, { row: number; count: number; known: number; r: number; g: number; b: number }>();
  for (const row of rows) {
    const key = Math.floor(points.y[row]! / step + columns / 2) * columns + Math.floor(points.x[row]! / step + columns / 2);
    let cell = cells.get(key);
    if (!cell) cells.set(key, (cell = { row, count: 0, known: 0, r: 0, g: 0, b: 0 }));
    cell.count++;
    const value = points.colors[row]!;
    if (value < 0) continue;
    cell.known++;
    cell.r += value >> 16;
    cell.g += (value >> 8) & 255;
    cell.b += value & 255;
  }
  const speck = Math.max(2, tileEdge(points.ids.length, scale));
  return [...cells].map(([key, { row, count, known, r, g, b }]) => {
    const mean = known ? (Math.round(r / known) << 16) | (Math.round(g / known) << 8) | Math.round(b / known) : -1;
    if (count === 1) return { x: points.x[row]!, y: points.y[row]!, size: speck, color: mean, alpha: 0.9 };
    const middle = (index: number) => (index - columns / 2 + 0.5) * step;
    return { x: middle(key % columns), y: middle(Math.floor(key / columns)), size: CELL + 0.5, color: mean, alpha: Math.min(1, 0.3 + 0.2 * Math.log2(count + 1)) };
  });
}

/** The nearest of `rows` to a place, within `reach` millionths; -1 for none. */
export function nearest(points: Points, rows: number[], x: number, y: number, reach: number): number {
  let found = -1;
  let least = reach;
  for (const row of rows) {
    const away = Math.hypot(points.x[row]! - x, points.y[row]! - y);
    if (away > least) continue;
    found = row;
    least = away;
  }
  return found;
}

/** Waiting assets shown at most; how many there are is said in words. */
export const MAX_WAITING = 1200;
const WAITING = { spacing: 14, bottom: 64, rows: 3, side: 16 };

/** Where the waiting assets stand: rows of points along the foot of the map, centred. */
export function waitingPlaces(count: number, { width, height }: Size): { x: number; y: number }[] {
  const shown = Math.min(count, MAX_WAITING);
  const room = Math.max(1, Math.floor((width - WAITING.side * 2) / WAITING.spacing));
  const rows = Math.min(WAITING.rows, Math.ceil(shown / room));
  const columns = Math.min(room, Math.ceil(shown / Math.max(rows, 1)));
  return Array.from({ length: Math.min(shown, rows * columns) }, (_, index) => {
    const row = Math.floor(index / columns);
    const inRow = Math.min(columns, shown - row * columns);
    return { x: width / 2 + ((index % columns) - (inRow - 1) / 2) * WAITING.spacing, y: height - WAITING.bottom - (rows - 1 - row) * WAITING.spacing };
  });
}
