// Lumi, Lumilio Agent's pixel rabbit: the six poses of the owner's final
// artwork, on its 12 × 12 icon grid (the drawing without its ground shadow).
// One character is one cell: W body, K eyes, P nose and cheeks, `.` empty.
// The colour mascot (Lumi.tsx) and the one-colour `ai` icon
// (icons/tier-one.ts) are both drawn from these rows.

export type LumiPose = "idle" | "curious" | "jump" | "surprised" | "happy" | "sleep";

/** Cells along each side of a pose. */
export const LUMI_GRID = 12;

// One row of cells a line, so the drawing can be read.
// oxfmt-ignore
export const LUMI_POSES: Record<LumiPose, readonly string[]> = {
  idle: [
    "..WW....WW..",
    "..WW....WW..",
    "..WW....WW..",
    "..WW....WW..",
    "..WW....WW..",
    ".WWWWWWWWWW.",
    "WWWWWWWWWWWW",
    "WWWKWWWWKWWW",
    "WWWWWPPWWWWW",
    "WWWWWWWWWWWW",
    ".WWWWWWWWWW.",
    ".WWW....WWW.",
  ],
  curious: [
    "..WW......WW",
    "..WW.....WW.",
    "..WW....WW..",
    "..WW....WW..",
    "..WW....WW..",
    ".WWWWWWWWWW.",
    "WWWWWWWWWWWW",
    "WWWWKWWWWKWW",
    "WWWWWPPWWWWW",
    "WWWWWWWWWWWW",
    ".WWWWWWWWWW.",
    ".WWW....WWW.",
  ],
  jump: [
    "..WW....WW..",
    "..WW....WW..",
    "..WW....WW..",
    "..WW....WW..",
    "..WW....WW..",
    ".WWWWWWWWWW.",
    "WWWWWWWWWWWW",
    "WWWKWWWWKWWW",
    "WWWWWPPWWWWW",
    "WWWWWWWWWWWW",
    ".WWWWWWWWWW.",
    "..WW....WW..",
  ],
  surprised: [
    "..WW....WW..",
    "..WW....WW..",
    "..WW....WW..",
    "..WW....WW..",
    "..WW....WW..",
    ".WWWWWWWWWW.",
    "WWWKWWWWKWWW",
    "WWWKWWWWKWWW",
    "WWWWWPPWWWWW",
    "WWWWWWWWWWWW",
    ".WWWWWWWWWW.",
    ".WWW....WWW.",
  ],
  happy: [
    "..WW....WW..",
    "..WW....WW..",
    "..WW....WW..",
    "..WW....WW..",
    "..WW....WW..",
    ".WWWWWWWWWW.",
    "WWWWWWWWWWWW",
    "WWWKWWWWKWWW",
    "WPPWWWWWWPPW",
    "WWWWWWWWWWWW",
    ".WWWWWWWWWW.",
    ".WWW....WWW.",
  ],
  sleep: [
    "..WW........",
    "..WW........",
    "..WW....WWWW",
    "..WW....WW..",
    "..WW....WW..",
    ".WWWWWWWWWW.",
    "WWWWWWWWWWWW",
    "WWKKWWWWKKWW",
    "WWWWWPPWWWWW",
    "WWWWWWWWWWWW",
    ".WWWWWWWWWW.",
    ".WWW....WWW.",
  ],
};

/** Horizontal runs of the cells `match` accepts, as [column, row, length]. */
export function lumiRuns(pose: LumiPose, match: (cell: string) => boolean): [number, number, number][] {
  const runs: [number, number, number][] = [];
  LUMI_POSES[pose].forEach((row, y) => {
    let start = -1;
    for (let x = 0; x <= LUMI_GRID; x++) {
      const inside = x < LUMI_GRID && match(row[x]!);
      if (inside && start < 0) start = x;
      if (!inside && start >= 0) {
        runs.push([start, y, x - start]);
        start = -1;
      }
    }
  });
  return runs;
}
