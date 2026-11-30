export interface WaitingPoint {
  /** Index into the waiting list. */
  index: number;
  x: number;
  y: number;
}

export interface WaitingLayoutOptions {
  /** Distance between points, in pixels. */
  spacing?: number;
  /** Distance from the canvas bottom to the lowest row. */
  bottomInset?: number;
  /** The most rows the waiting points use. */
  maxRows?: number;
  /** Side margin kept free. */
  margin?: number;
}

/** Points never drawn beyond this many; the count is still said in words. */
export const MAX_WAITING_POINTS = 1200;

/**
 * Lay the waiting assets along the bottom edge: rows of evenly spaced points,
 * centred, the first rows nearest the map. Deterministic, so a point that
 * stays waiting does not move when others leave.
 */
export function layoutWaiting(
  count: number,
  width: number,
  height: number,
  options: WaitingLayoutOptions = {},
): WaitingPoint[] {
  const spacing = options.spacing ?? 14;
  const bottomInset = options.bottomInset ?? 64;
  const maxRows = options.maxRows ?? 3;
  const margin = options.margin ?? 16;
  const shown = Math.min(count, MAX_WAITING_POINTS);
  if (shown <= 0) return [];
  const perRow = Math.max(1, Math.floor((width - margin * 2) / spacing));
  const rows = Math.min(maxRows, Math.ceil(shown / perRow));
  const columns = Math.min(shown, Math.ceil(shown / rows), perRow);
  const points: WaitingPoint[] = [];
  for (let index = 0; index < shown; index += 1) {
    const row = Math.floor(index / columns);
    const column = index % columns;
    const inRow = Math.min(columns, shown - row * columns);
    points.push({
      index,
      x: width / 2 + (column - (inRow - 1) / 2) * spacing,
      y: height - bottomInset - (rows - 1 - row) * spacing,
    });
  }
  return points;
}
