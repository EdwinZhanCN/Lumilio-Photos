// The Lumi look's drawings, as SVG for <Image>: blank prints on a part's tile
// with Lumi in front of them. The tile's own ground is the theme's
// (`partClass`); the shades here belong to the drawing, like Lumi's own.
import { LUMI_GRID, lumiRuns, type LumiPose } from "./agent/lumiSprites";
import type { Part } from "./look";

/** The parts whose tile has a drawing. */
export type TilePart = Exclude<Part, "system" | "lumi">;

/** A darker step of the part's colour for the floor, a lighter one for the prints, and its ink for their shadow. */
const SHADES: Record<TilePart, { floor: string; print: string; ink: string }> = {
  assets: { floor: "#e9ae1c", print: "#ffe98f", ink: "#4a2e00" },
  explore: { floor: "#e3602c", print: "#ffb797", ink: "#4a1204" },
  collections: { floor: "#38a6dd", print: "#b5e5fd", ink: "#063a55" },
  music: { floor: "#f06cc8", print: "#ffd0f2", ink: "#5a0b49" },
};

const svg = (width: number, height: number, body: string) =>
  "data:image/svg+xml;utf8," + encodeURIComponent(`<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}">${body}</svg>`);

/** Lumi with a one-cell outline, its grid's corner at (x, y). */
function lumi(pose: LumiPose, x: number, y: number, cell: number): string {
  const rect = (column: number, row: number, w: number, h: number) => `M${x + column * cell} ${y + row * cell}h${w * cell}v${h * cell}h${-w * cell}Z`;
  const fill = (colour: string, kind: string) =>
    `<path fill="${colour}" d="${lumiRuns(pose, (c) => c === kind)
      .map(([column, row, length]) => rect(column, row, length, 1))
      .join("")}"/>`;
  const outline = lumiRuns(pose, (c) => c !== ".")
    .map(([column, row, length]) => rect(column - 1, row, length + 2, 1) + rect(column, row - 1, length, 3))
    .join("");
  return `<g shape-rendering="crispEdges"><path fill="#2b2140" d="${outline}"/>${fill("#eeebe3", "W")}${fill("#15171d", "K")}${fill("#f2a7a0", "P")}</g>`;
}

/** One blank print centred on (x, y). */
function print(part: TilePart, x: number, y: number, w: number, h: number, tilt: number): string {
  const { ink, print: paper } = SHADES[part];
  const box = (dx: number, dy: number, inset: number, rest: string) => `<rect x="${inset - w / 2 + dx}" y="${inset - h / 2 + dy}" width="${w - 2 * inset}" height="${h - 2 * inset}" ${rest}/>`;
  return `<g transform="translate(${x} ${y}) rotate(${tilt})">${box(4, 6, 0, `rx="5" fill="${ink}" opacity=".18"`)}${box(0, 0, 0, 'rx="5" fill="#fff"')}${box(0, 0, 7, `rx="1.5" fill="${paper}"`)}</g>`;
}

/** Two blank prints and Lumi, for a wide tile. Below 150 px high everything shrinks with it. */
export function printsArt(part: TilePart, pose: LumiPose, width: number, height: number): string {
  const scale = Math.min(1, height / 150);
  const floor = height - 26 * scale;
  const cell = Math.round(5 * scale);
  return svg(
    width,
    height,
    [
      `<rect y="${floor}" width="${width}" height="${height - floor}" fill="${SHADES[part].floor}"/>`,
      print(part, width * 0.3, floor - 44 * scale, 108 * scale, 84 * scale, -7),
      print(part, width * (0.3 + 0.26 * scale), floor - 52 * scale, 92 * scale, 100 * scale, 5),
      lumi(pose, width - LUMI_GRID * cell - 34 * scale, floor - LUMI_GRID * cell + 4 * scale, cell),
    ].join(""),
  );
}

/** A loose pile of larger prints and Lumi, for a tall tile. */
export function pileArt(part: TilePart, pose: LumiPose, width: number, height: number): string {
  const floor = height - 64;
  const cell = 9;
  return svg(
    width,
    height,
    [
      `<rect y="${floor}" width="${width}" height="64" fill="${SHADES[part].floor}"/>`,
      print(part, width * 0.66, floor - 268, 176, 136, 8),
      print(part, width * 0.3, floor - 212, 170, 200, -8),
      print(part, width * 0.4, floor - 66, 216, 160, 4),
      lumi(pose, width - LUMI_GRID * cell - 40, floor - LUMI_GRID * cell + 10, cell),
    ].join(""),
  );
}

/** Lumi alone, outline included, for the foot of a page: `(LUMI_GRID + 2) * cell` px square. */
export function lumiArt(pose: LumiPose, cell: number): string {
  const size = (LUMI_GRID + 2) * cell;
  return svg(size, size, lumi(pose, cell, cell, cell));
}
