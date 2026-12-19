// Copied from web/'s share/model/justifiedRows (contract 1): the public
// share's justified rows, and a media length as m:ss.
export interface JustifiedBox {
  width?: number;
  height?: number;
}

export interface JustifiedTile {
  index: number;
  width: number;
  height: number;
}

/**
 * Packs boxes into rows of equal height that fill `containerWidth` exactly.
 * The last row keeps the target height instead of stretching when it is short.
 * Missing dimensions count as 3:2.
 */
export function justifiedRows(
  boxes: JustifiedBox[],
  containerWidth: number,
  targetHeight: number,
  gap: number,
): JustifiedTile[][] {
  if (containerWidth <= 0) return [];
  const ratios = boxes.map((box) =>
    box.width && box.height && box.width > 0 && box.height > 0 ? box.width / box.height : 1.5,
  );
  const rows: JustifiedTile[][] = [];
  let start = 0;
  let sum = 0;
  for (let i = 0; i < ratios.length; i += 1) {
    sum += ratios[i];
    const count = i - start + 1;
    const rowWidth = sum * targetHeight + gap * (count - 1);
    if (rowWidth >= containerWidth) {
      rows.push(fitRow(ratios, start, i + 1, containerWidth, gap));
      start = i + 1;
      sum = 0;
    }
  }
  if (start < ratios.length) {
    rows.push(
      ratios.slice(start).map((ratio, offset) => ({
        index: start + offset,
        width: Math.min(ratio * targetHeight, containerWidth),
        height: targetHeight,
      })),
    );
  }
  return rows;
}

function fitRow(
  ratios: number[],
  from: number,
  to: number,
  containerWidth: number,
  gap: number,
): JustifiedTile[] {
  const sum = ratios.slice(from, to).reduce((a, b) => a + b, 0);
  const height = (containerWidth - gap * (to - from - 1)) / sum;
  const tiles: JustifiedTile[] = [];
  let used = 0;
  for (let i = from; i < to; i += 1) {
    const last = i === to - 1;
    const width = last
      ? containerWidth - used - gap * (to - from - 1)
      : Math.floor(ratios[i] * height);
    tiles.push({ index: i, width, height: Math.floor(height) });
    used += width;
  }
  return tiles;
}

/** `m:ss` for a media length in seconds; empty when there is none. */
export function formatMediaDuration(seconds?: number): string {
  if (!seconds || seconds <= 0) return "";
  const minutes = Math.floor(seconds / 60);
  const rest = Math.floor(seconds % 60);
  return `${minutes}:${rest.toString().padStart(2, "0")}`;
}
