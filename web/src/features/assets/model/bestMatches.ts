import type { BrowseGroup } from "../types";

/** Taller than the normal row: the best matches are shown larger, never labelled. */
export const BEST_MATCH_ROW_SCALE = 1.5;

/**
 * How many items fill one row at a given height, so the best matches form
 * exactly one taller row. Items are added while their natural widths still fit
 * the row; there is always at least one.
 */
export function bestMatchRowCount(
  aspectRatios: readonly number[],
  rowWidth: number,
  rowHeight: number,
  spacing: number,
): number {
  if (aspectRatios.length === 0 || rowWidth <= 0) return aspectRatios.length;
  let used = 0;
  let count = 0;
  for (const ratio of aspectRatios) {
    const width = rowHeight * (ratio > 0 ? ratio : 1.5);
    const next = used + (count > 0 ? spacing : 0) + width;
    if (count > 0 && next > rowWidth) break;
    used = next;
    count += 1;
  }
  return count;
}

/**
 * Splits the best-match group in two: the first `count` items stay under the
 * original key (the taller row) and the rest follow as an ordinary group, so
 * the wall continues at the normal height.
 */
export function splitBestMatches(
  groups: readonly BrowseGroup[],
  key: string,
  count: number,
): BrowseGroup[] {
  return groups.flatMap((group) => {
    if (group.key !== key || group.items.length <= count) return [group];
    return [
      { key, items: group.items.slice(0, count) },
      { key: `${key}:rest`, items: group.items.slice(count) },
    ];
  });
}
