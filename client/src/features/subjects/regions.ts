// The regions of the map and the names drawn over them.
import type { components } from "lumilio-api";
import type { Box, Points, Size } from "./scene";

export type RegionDTO = components["schemas"]["LumenRegionDTO"];

export interface Region extends Box {
  id: string;
  /** The index of the region around it, -1 for none; parents come before their children. */
  parent: number;
  level: number;
  x: number;
  y: number;
  count: number;
  /** What the user called it, else what Lumi did; null when neither did. */
  name: string | null;
  /** What Lumi called it. */
  given: string | null;
  /** The person hid it. */
  hidden: boolean;
  /** It is hidden, or inside one that is: it shows nowhere but in the list of hidden ones. */
  covered: boolean;
}

/** A region shows by its name or cover while this many of its assets are in view, or half of a smaller one's. */
const MIN_VISIBLE = 20;
/** Names on the screen at once. */
const MAX_NAMES = 20;
/** A name that shows stays until it falls this far under that. */
const KEEP = 0.85;
/** From this length on a region gives way to the named ones inside it. */
const EXPAND_SPAN = 480;
/** Kept clear around the names, and between two of them. */
const MARGIN = { top: 12, side: 8, between: 4 };
/** A cover's edge on a wide map, by how large its region is beside the largest. */
const COVER = { least: 44, most: 92 };
/** Kept for the name under a cover. */
export const NAME_HEIGHT = 24;

export function readRegions(regions: RegionDTO[], locale: string): Region[] {
  const index = new Map(regions.map((region, at) => [region.id, at]));
  const language = locale.toLowerCase().startsWith("zh") ? "zh" : "en";
  const read: Region[] = [];
  for (const region of regions) {
    const parent = region.parent_id ? (index.get(region.parent_id) ?? -1) : -1;
    read.push({
      id: region.id,
      parent,
      level: region.level,
      x: region.x,
      y: region.y,
      left: region.min_x,
      top: region.min_y,
      right: region.max_x,
      bottom: region.max_y,
      count: region.count,
      name: region.custom_name ?? region.name?.[language] ?? null,
      given: region.name?.[language] ?? null,
      hidden: region.hidden,
      covered: region.hidden || Boolean(read[parent]?.covered),
    });
  }
  return read;
}

/** The largest first, by `totals` of `all` regions. */
const bySize = (found: Region[], all: Region[], totals: number[]) => {
  const size = new Map(all.map((region, at) => [region, totals[at] ?? region.count]));
  return found.sort((a, b) => size.get(b)! - size.get(a)! || a.id.localeCompare(b.id));
};

/** The subjects: the top-level regions, the largest first. */
export const subjects = (regions: Region[], totals: number[]) =>
  bySize(
    regions.filter((region) => region.level === 0 && !region.hidden),
    regions,
    totals,
  );

/** Every region the person hid, on whichever level. */
export const hiddenRegions = (regions: Region[], totals: number[]) =>
  bySize(
    regions.filter((region) => region.hidden),
    regions,
    totals,
  );

/** The named regions right inside the one at `index`, past those without a name; the largest first. */
export function inside(regions: Region[], index: number, totals: number[]): Region[] {
  const open = new Set([index]);
  const found: Region[] = [];
  regions.forEach((region, at) => {
    if (!open.has(region.parent) || region.hidden) return;
    if (region.name) found.push(region);
    else open.add(at);
  });
  return bySize(found, regions, totals);
}

/** The nearest region around the one at `index` that has a name; -1 for none. */
export function outside(regions: Region[], index: number): number {
  let at = regions[index]?.parent ?? -1;
  while (at >= 0 && !regions[at]!.name) at = regions[at]!.parent;
  return at;
}

/**
 * The region a press on an asset chooses: one step further in than the
 * `chosen` one when the asset is in it, else the asset's subject. -1 for an
 * asset in none.
 */
export function stepInto(regions: Region[], deepest: number, chosen: number): number {
  const way: number[] = [];
  for (let at = deepest; at >= 0; at = regions[at]!.parent) way.unshift(at);
  const reached = chosen < 0 ? -1 : way.indexOf(chosen);
  if (reached < 0) return way[0] ?? -1;
  return way.slice(reached + 1).find((at) => regions[at]!.name && !regions[at]!.covered) ?? chosen;
}

/** The regions `seed` says yes to and every one inside them, by index. */
export function withInner(regions: Region[], seed: (region: Region) => boolean): Set<number> {
  const found = new Set<number>();
  regions.forEach((region, at) => {
    if (found.has(region.parent) || seed(region)) found.add(at);
  });
  return found;
}

/** How many assets of each region are in `box`, those of the regions inside it included. */
export function countsIn(points: Points, regions: Region[], box: Box): number[] {
  const counts = regions.map(() => 0);
  for (let row = 0; row < points.ids.length; row++) {
    const region = points.regions[row]!;
    const x = points.x[row]!;
    const y = points.y[row]!;
    if (region >= 0 && region < counts.length && x >= box.left && x <= box.right && y >= box.top && y <= box.bottom) counts[region]!++;
  }
  for (let at = regions.length - 1; at >= 0; at--) if (regions[at]!.parent >= 0) counts[regions[at]!.parent]! += counts[at]!;
  return counts;
}

/** About as wide as `text` is as a label. */
const labelWidth = (text: string) => [...text].reduce((width, char) => width + (char.charCodeAt(0) > 0x2e80 ? 12 : 7.6), 20);

/** The row that stands for each region, by index: of its assets, those of the regions inside it included, the nearest to its middle; -1 for a region without any. */
export function readCovers(points: Points, regions: Region[]): number[] {
  const covers = regions.map(() => -1);
  const least = regions.map(() => Infinity);
  for (let row = 0; row < points.ids.length; row++) {
    for (let at = points.regions[row]!; at >= 0; at = regions[at]!.parent) {
      const away = Math.hypot(points.x[row]! - regions[at]!.x, points.y[row]! - regions[at]!.y);
      if (away >= least[at]!) continue;
      least[at] = away;
      covers[at] = row;
    }
  }
  return covers;
}

/** A name on the screen: its middle, or that of the cover of `cover` points it stands under. */
export type PlacedName = { region: number; name: string; count: string; x: number; y: number; width: number; cover: number };

export type Placing = {
  /** How many assets each region has in all, and how many in `view`. */
  totals: number[];
  counts: number[];
  view: Box;
  size: Size;
  /** Left free at the lower edge. */
  foot: number;
  /** The ids of those that showed before: they come first. */
  shown: ReadonlySet<string>;
  /** Draws covers, which a subject without a name has too. */
  covers: boolean;
};

/**
 * The names for what shows: of regions with enough assets in view, those
 * already `shown` and the larger first, none over another.
 */
export function placeNames(regions: Region[], { totals, counts, view, size, foot, shown, covers }: Placing): PlacedName[] {
  const scale = size.width / (view.right - view.left);
  const span = (region: Region) => Math.max(region.right - region.left, region.bottom - region.top) * scale;
  const passes = regions.map((region, at) => {
    const ease = shown.has(region.id) ? KEEP : 1;
    return Boolean(region.name || (covers && region.level === 0)) && !region.covered && counts[at]! > 0 && counts[at]! >= Math.min(MIN_VISIBLE, totals[at]! / 2) * ease;
  });
  /** The nearest region around one whose name could show, past those without a name. */
  const outer = regions.map(() => -1);
  const inner = regions.map(() => 0);
  regions.forEach((region, at) => {
    if (region.parent >= 0) outer[at] = passes[region.parent] ? region.parent : outer[region.parent]!;
    if (passes[at] && outer[at]! >= 0) inner[outer[at]!]!++;
  });
  const gaveWay = regions.map((region, at) => passes[at]! && span(region) >= EXPAND_SPAN && inner[at]! >= 2);
  const named = regions
    .map((region, at) => ({ region, at }))
    .filter(({ at }) => passes[at] && !gaveWay[at] && (outer[at]! < 0 || gaveWay[outer[at]!]))
    .sort((a, b) => Number(shown.has(b.region.id)) - Number(shown.has(a.region.id)) || totals[b.at]! - totals[a.at]! || a.region.id.localeCompare(b.region.id));
  const largest = Math.max(1, ...totals);
  const most = COVER.most * Math.min(1, size.width / 780 + 0.12);
  const placed: PlacedName[] = [];
  const taken: Box[] = [];
  for (const { region, at } of named) {
    if (placed.length === MAX_NAMES) break;
    const name = region.name ?? "";
    const count = totals[at]!.toLocaleString();
    const cover = covers ? Math.round(Math.max(COVER.least, most * Math.sqrt(totals[at]! / largest))) : 0;
    const width = Math.max(cover, labelWidth(name ? `${name} ${count}` : count));
    const px = (region.x - view.left) * scale;
    const py = (region.y - view.top) * scale;
    if (px < 0 || px > size.width || py < 0 || py > size.height) continue;
    const above = cover ? cover / 2 : NAME_HEIGHT / 2;
    const below = cover ? cover / 2 + NAME_HEIGHT : NAME_HEIGHT / 2;
    const x = Math.min(size.width - MARGIN.side - width / 2, Math.max(MARGIN.side + width / 2, px));
    const y = Math.max(MARGIN.top + above, Math.min(size.height - foot - below, py));
    const box = { left: x - width / 2, top: y - above, right: x + width / 2, bottom: y + below };
    if (taken.some((other) => box.left < other.right + MARGIN.between && other.left < box.right + MARGIN.between && box.top < other.bottom + MARGIN.between && other.top < box.bottom + MARGIN.between))
      continue;
    taken.push(box);
    placed.push({ region: at, name, count, x, y, width, cover });
  }
  return placed;
}
