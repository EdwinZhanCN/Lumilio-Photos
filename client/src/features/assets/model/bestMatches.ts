import type { BrowseGroup } from "../types";

/** Taller than the normal row: the best matches are shown larger, never labelled. */
export const BEST_MATCH_ROW_SCALE = 1.5;

/**
 * How many items make the best matches one taller row. Justified rows are
 * scaled to fill the width, so the count whose scaled height comes closest to
 * the target height is the one that keeps the row "about" as tall as asked;
 * there is always at least one.
 */
export function bestMatchRowCount(
  aspectRatios: readonly number[],
  rowWidth: number,
  rowHeight: number,
  spacing: number,
): number {
  if (aspectRatios.length === 0 || rowWidth <= 0) return aspectRatios.length;
  let natural = 0;
  let best = 1;
  let bestDeviation = Number.POSITIVE_INFINITY;
  for (let count = 1; count <= aspectRatios.length; count += 1) {
    const ratio = aspectRatios[count - 1];
    natural += rowHeight * (ratio > 0 ? ratio : 1.5);
    const scaledHeight = (rowHeight * (rowWidth - spacing * (count - 1))) / natural;
    const deviation = Math.abs(Math.log(scaledHeight / rowHeight));
    if (deviation < bestDeviation) {
      bestDeviation = deviation;
      best = count;
    }
    // Once the row is full, more items only shrink it further from the target.
    if (natural + spacing * (count - 1) >= rowWidth) break;
  }
  return best;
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
