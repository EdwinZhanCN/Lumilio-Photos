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
  hidden: boolean;
}

/** A name is drawn when its region is at least this long on the screen and shows this many assets. */
const MIN_SPAN = 140;
const MIN_VISIBLE = 20;
/** Names on the screen at once. */
const MAX_NAMES = 9;
/** A name that shows stays until it falls this far under those. */
const KEEP = 0.85;
/** From this length on a region gives way to the named ones inside it. */
const EXPAND_SPAN = 480;
/** Kept clear around the names. */
const MARGIN = { top: 20, side: 12 };

export function readRegions(regions: RegionDTO[], locale: string): Region[] {
  const index = new Map(regions.map((region, at) => [region.id, at]));
  const language = locale.toLowerCase().startsWith("zh") ? "zh" : "en";
  return regions.map((region) => ({
    id: region.id,
    parent: region.parent_id ? (index.get(region.parent_id) ?? -1) : -1,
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
  }));
}

/** The subjects offered over the map: the largest regions that have a name. */
export const subjects = (regions: Region[]) =>
  regions
    .filter((region) => region.level === 0 && region.name && !region.hidden)
    .sort((a, b) => b.count - a.count || a.id.localeCompare(b.id))
    .slice(0, MAX_NAMES);

/** The regions `seed` says yes to and every one inside them, by index. */
export function withInner(regions: Region[], seed: (region: Region) => boolean): Set<number> {
  const found = new Set<number>();
  regions.forEach((region, at) => {
    if (found.has(region.parent) || seed(region)) found.add(at);
  });
  return found;
}

/** The regions a search finds by name: a hidden one too, which is how its name is found again. */
export function searchRegions(regions: Region[], query: string): Region[] {
  const wanted = query.trim().toLocaleLowerCase();
  return wanted ? regions.filter((region) => region.name?.toLocaleLowerCase().includes(wanted)) : [];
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

export type PlacedName = { region: number; name: string; x: number; y: number; width: number };

/**
 * The names for what shows: of regions long enough and with enough assets in
 * view, those already `shown` and the larger first, none over another and none
 * in the `foot` points at the lower edge. Places are on the screen.
 */
export function placeNames(regions: Region[], counts: number[], view: Box, size: Size, foot: number, shown: ReadonlySet<string>): PlacedName[] {
  const scale = size.width / (view.right - view.left);
  const span = (region: Region) => Math.max(region.right - region.left, region.bottom - region.top) * scale;
  const passes = regions.map((region, at) => {
    const ease = shown.has(region.id) ? KEEP : 1;
    return Boolean(region.name) && !region.hidden && span(region) >= MIN_SPAN * ease && counts[at]! >= MIN_VISIBLE * ease;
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
    .sort((a, b) => Number(shown.has(b.region.id)) - Number(shown.has(a.region.id)) || b.region.count - a.region.count || a.region.id.localeCompare(b.region.id));
  const placed: PlacedName[] = [];
  for (const { region, at } of named) {
    if (placed.length === MAX_NAMES) break;
    const name = region.name!;
    const width = labelWidth(name);
    const px = (region.x - view.left) * scale;
    const py = (region.y - view.top) * scale;
    if (px < -width || px > size.width + width || py < 0 || py > size.height) continue;
    const x = Math.min(size.width - MARGIN.side - width / 2, Math.max(MARGIN.side + width / 2, px));
    const y = Math.min(size.height - foot, Math.max(MARGIN.top, py));
    if (placed.some((other) => Math.abs(other.x - x) < (other.width + width) / 2 && Math.abs(other.y - y) < 24)) continue;
    placed.push({ region: at, name, x, y, width });
  }
  return placed;
}

/** The box around several regions. */
export const around = (regions: Region[]): Box => ({
  left: Math.min(...regions.map((region) => region.left)),
  top: Math.min(...regions.map((region) => region.top)),
  right: Math.max(...regions.map((region) => region.right)),
  bottom: Math.max(...regions.map((region) => region.bottom)),
});
