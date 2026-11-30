import type { LumenRegion } from "../../../model/lumenMap";
import type { Viewport } from "./viewport";

/** A name is drawn only when its region spans at least this many pixels... */
export const MIN_SPAN_PX = 140;
/** ...and holds at least this many visible assets. */
export const MIN_VISIBLE = 20;
/** At most this many names are on screen at once. */
export const MAX_LABELS = 9;
/** A name that is already shown stays until it falls this far under the thresholds. */
const HYSTERESIS = 0.85;
/** A parent gives way to its named children once it spans this many pixels. */
export const EXPAND_SPAN_PX = 480;

export interface LabelCandidate {
  region: LumenRegion;
  /** Longest side of the region's extent on screen. */
  spanPx: number;
  /** Assets of the region inside the viewport. */
  visible: number;
  x: number;
  y: number;
}

export interface PlacedLabel {
  id: string;
  text: string;
  x: number;
  y: number;
}

/** Approximate width of a name in the 11 px label face. */
export function textWidth(text: string): number {
  let width = 0;
  for (const char of text) width += char.charCodeAt(0) > 0x2e80 ? 12 : 7.2;
  return width;
}

/** Screen position, span and visible count of every named region. */
export function labelCandidates(
  regions: readonly LumenRegion[],
  viewport: Viewport,
  visibleCounts: ReadonlyMap<string, number>,
): LabelCandidate[] {
  const left = viewport.cx - viewport.width / 2 / viewport.scale;
  const top = viewport.cy - viewport.height / 2 / viewport.scale;
  const out: LabelCandidate[] = [];
  for (const region of regions) {
    if (!region.name || region.hidden) continue;
    const spanPx =
      Math.max(region.extent.maxX - region.extent.minX, region.extent.maxY - region.extent.minY) *
      viewport.scale;
    out.push({
      region,
      spanPx,
      visible: visibleCounts.get(region.id) ?? 0,
      x: (region.centroid.x - left) * viewport.scale,
      y: (region.centroid.y - top) * viewport.scale,
    });
  }
  return out;
}

export interface SelectOptions {
  /** Names drawn in the previous frame, so a shown name is not dropped by a hair. */
  previous?: ReadonlySet<string>;
  max?: number;
  /** Space kept clear at the top and bottom for the bar and the sentence. */
  margin?: { top: number; bottom: number; side: number };
}

/**
 * Choose the names to draw: regions that are wide enough and hold enough
 * visible assets, the larger and already-shown first, none overlapping, at
 * most nine. A pure function of its inputs, so names hold still while the
 * camera is still.
 */
export function selectLabels(
  candidates: readonly LabelCandidate[],
  viewport: Viewport,
  options: SelectOptions = {},
): PlacedLabel[] {
  const previous = options.previous ?? new Set<string>();
  const max = options.max ?? MAX_LABELS;
  const margin = options.margin ?? { top: 52, bottom: 96, side: 12 };

  const passes = (candidate: LabelCandidate): boolean => {
    if (!candidate.region.name || candidate.region.hidden) return false;
    const shown = previous.has(candidate.region.id);
    const factor = shown ? HYSTERESIS : 1;
    return candidate.spanPx >= MIN_SPAN_PX * factor && candidate.visible >= MIN_VISIBLE * factor;
  };

  const passing = candidates.filter(passes);
  const passingIds = new Set(passing.map((candidate) => candidate.region.id));

  // A parent that is wide on screen gives way to its children that pass.
  const childrenPassing = new Map<string, number>();
  for (const candidate of passing) {
    const parentId = candidate.region.parentId;
    if (parentId) childrenPassing.set(parentId, (childrenPassing.get(parentId) ?? 0) + 1);
  }
  const gaveWay = new Set(
    passing
      .filter(
        (candidate) =>
          candidate.spanPx >= EXPAND_SPAN_PX &&
          (childrenPassing.get(candidate.region.id) ?? 0) >= 2,
      )
      .map((candidate) => candidate.region.id),
  );
  // A child is drawn only when its parent gave way or has no name on screen.
  const named = passing.filter((candidate) => {
    if (gaveWay.has(candidate.region.id)) return false;
    const parentId = candidate.region.parentId;
    return !parentId || gaveWay.has(parentId) || !passingIds.has(parentId);
  });

  const ranked = [...named].sort((a, b) => {
    const shownA = previous.has(a.region.id) ? 1 : 0;
    const shownB = previous.has(b.region.id) ? 1 : 0;
    if (shownA !== shownB) return shownB - shownA;
    if (a.region.count !== b.region.count) return b.region.count - a.region.count;
    return a.region.id.localeCompare(b.region.id);
  });

  const placed: (PlacedLabel & { w: number })[] = [];
  const boxes: { x0: number; x1: number; y0: number; y1: number }[] = [];
  for (const candidate of ranked) {
    if (placed.length >= max) break;
    const text = candidate.region.name ?? "";
    const w = textWidth(text.toLocaleUpperCase()) + 8;
    const x = Math.min(
      viewport.width - margin.side - w / 2,
      Math.max(margin.side + w / 2, candidate.x),
    );
    const y = Math.min(viewport.height - margin.bottom, Math.max(margin.top, candidate.y));
    if (candidate.x < -w || candidate.x > viewport.width + w) continue;
    if (candidate.y < 0 || candidate.y > viewport.height) continue;
    const box = { x0: x - w / 2, x1: x + w / 2, y0: y - 10, y1: y + 10 };
    if (
      boxes.some(
        (other) => box.x0 < other.x1 && box.x1 > other.x0 && box.y0 < other.y1 && box.y1 > other.y0,
      )
    ) {
      continue;
    }
    boxes.push(box);
    placed.push({ id: candidate.region.id, text, x, y, w });
  }
  return placed.map(({ id, text, x, y }) => ({ id, text, x, y }));
}

/**
 * How many assets of each region are inside the viewport. `regionOf` holds
 * each asset's deepest region index, -1 for none; parents are counted through
 * `parentOf`.
 */
export function visibleCountsByRegion(
  xs: readonly number[],
  ys: readonly number[],
  regionOf: readonly number[],
  regionIds: readonly string[],
  parentOf: readonly number[],
  viewport: Viewport,
): Map<string, number> {
  const counts = Array.from({ length: regionIds.length }, () => 0);
  const left = viewport.cx - viewport.width / 2 / viewport.scale;
  const right = viewport.cx + viewport.width / 2 / viewport.scale;
  const top = viewport.cy - viewport.height / 2 / viewport.scale;
  const bottom = viewport.cy + viewport.height / 2 / viewport.scale;
  for (let i = 0; i < xs.length; i += 1) {
    const x = xs[i];
    const y = ys[i];
    if (x < left || x > right || y < top || y > bottom) continue;
    let region = regionOf[i];
    while (region >= 0) {
      counts[region] += 1;
      region = parentOf[region];
    }
  }
  return new Map(regionIds.map((id, index) => [id, counts[index]]));
}
