/**
 * Path builders for the tier-one icon source. They only write SVG path data
 * on the 16-unit grid; nothing here is shipped to the browser.
 */

/** A number as path data: at most two decimals, no trailing zeros. */
export const n = (value: number): string => String(Math.round(value * 100) / 100);

/** One corner radius, or [top-left, top-right, bottom-right, bottom-left]. */
export type Radii = number | readonly [number, number, number, number];

function corners(r: Radii): [number, number, number, number] {
  return typeof r === "number" ? [r, r, r, r] : [r[0], r[1], r[2], r[3]];
}

/** A rounded rectangle, clockwise from the top edge. */
export function rr(x: number, y: number, w: number, h: number, r: Radii = 0): string {
  const [tl, tr, br, bl] = corners(r);
  const arc = (radius: number, toX: number, toY: number) =>
    radius > 0 ? `A${n(radius)} ${n(radius)} 0 0 1 ${n(toX)} ${n(toY)}` : "";
  return [
    `M${n(x + tl)} ${n(y)}`,
    `H${n(x + w - tr)}`,
    arc(tr, x + w, y + tr),
    `V${n(y + h - br)}`,
    arc(br, x + w - br, y + h),
    `H${n(x + bl)}`,
    arc(bl, x, y + h - bl),
    `V${n(y + tl)}`,
    arc(tl, x + tl, y),
    "Z",
  ].join("");
}

/** A rounded rectangle with a hole inset by `t`: the 0.16 rim plane (evenodd). */
export function ring(x: number, y: number, w: number, h: number, r: Radii = 0, t = 1): string {
  const inner = corners(r).map((radius) => Math.max(0, radius - t)) as [
    number,
    number,
    number,
    number,
  ];
  return `${rr(x, y, w, h, r)}${rr(x + t, y + t, w - 2 * t, h - 2 * t, inner)}`;
}

/** A circle drawn as two half arcs. */
export function circ(cx: number, cy: number, r: number): string {
  return `M${n(cx - r)} ${n(cy)}A${n(r)} ${n(r)} 0 1 1 ${n(cx + r)} ${n(cy)}A${n(r)} ${n(r)} 0 1 1 ${n(cx - r)} ${n(cy)}Z`;
}

/** An ellipse drawn as two half arcs. */
export function ellipse(cx: number, cy: number, rx: number, ry: number): string {
  return `M${n(cx - rx)} ${n(cy)}A${n(rx)} ${n(ry)} 0 1 1 ${n(cx + rx)} ${n(cy)}A${n(rx)} ${n(ry)} 0 1 1 ${n(cx - rx)} ${n(cy)}Z`;
}

/** A circle with a concentric hole inset by `t`. */
export function ringCirc(cx: number, cy: number, r: number, t = 1): string {
  return `${circ(cx, cy, r)}${circ(cx, cy, r - t)}`;
}

/** A polygon with rounded corners; `r` is one radius or one per vertex. */
export function rpoly(
  points: ReadonlyArray<readonly [number, number]>,
  r: number | number[],
): string {
  const count = points.length;
  const at = (i: number) => points[(i + count) % count]!;
  const toward = (from: readonly [number, number], to: readonly [number, number], d: number) => {
    const dx = to[0] - from[0];
    const dy = to[1] - from[1];
    const len = Math.hypot(dx, dy);
    return [from[0] + (dx / len) * d, from[1] + (dy / len) * d] as const;
  };
  const out: string[] = [];
  for (let i = 0; i < count; i += 1) {
    const v = at(i);
    const prev = at(i - 1);
    const next = at(i + 1);
    const want = typeof r === "number" ? r : (r[i] ?? 0);
    const d = Math.min(
      want,
      Math.hypot(prev[0] - v[0], prev[1] - v[1]) / 2,
      Math.hypot(next[0] - v[0], next[1] - v[1]) / 2,
    );
    const a = toward(v, prev, d);
    const b = toward(v, next, d);
    out.push(`${i === 0 ? "M" : "L"}${n(a[0])} ${n(a[1])}`);
    if (d > 0) out.push(`Q${n(v[0])} ${n(v[1])} ${n(b[0])} ${n(b[1])}`);
  }
  out.push("Z");
  return out.join("");
}

/** A straight bar between two points, with rounded ends. */
export function bar(x1: number, y1: number, x2: number, y2: number, w: number, r = 0.5): string {
  const len = Math.hypot(x2 - x1, y2 - y1);
  const nx = (-(y2 - y1) / len) * (w / 2);
  const ny = ((x2 - x1) / len) * (w / 2);
  return rpoly(
    [
      [x1 + nx, y1 + ny],
      [x2 + nx, y2 + ny],
      [x2 - nx, y2 - ny],
      [x1 - nx, y1 - ny],
    ],
    r,
  );
}

/** A four-pointed star with concave sides; `k` is how far the sides pinch in. */
export function star4(cx: number, cy: number, r: number, k: number): string {
  return [
    `M${n(cx)} ${n(cy - r)}`,
    `Q${n(cx + k)} ${n(cy - k)} ${n(cx + r)} ${n(cy)}`,
    `Q${n(cx + k)} ${n(cy + k)} ${n(cx)} ${n(cy + r)}`,
    `Q${n(cx - k)} ${n(cy + k)} ${n(cx - r)} ${n(cy)}`,
    `Q${n(cx - k)} ${n(cy - k)} ${n(cx)} ${n(cy - r)}`,
    "Z",
  ].join("");
}

/** The product heart, scaled by `s` about (cx, cy). */
export function heart(cx: number, cy: number, s: number): string {
  const X = (x: number) => n(cx + (x - 8) * s);
  const Y = (y: number) => n(cy + (y - 9.25) * s);
  const R = n(3.5 * s);
  return [
    `M${X(8)} ${Y(14)}`,
    `C${X(4)} ${Y(11.5)} ${X(1.5)} ${Y(9)} ${X(1.5)} ${Y(6)}`,
    `A${R} ${R} 0 0 1 ${X(8)} ${Y(4.5)}`,
    `A${R} ${R} 0 0 1 ${X(14.5)} ${Y(6)}`,
    `C${X(14.5)} ${Y(9)} ${X(12)} ${Y(11.5)} ${X(8)} ${Y(14)}`,
    "Z",
  ].join("");
}

/**
 * One corner bracket of a viewfinder. (ox, oy) is the outer corner; (sx, sy)
 * is the direction the arms run (1 or -1 on each axis).
 */
export function bracket(
  ox: number,
  oy: number,
  sx: 1 | -1,
  sy: 1 | -1,
  len = 4,
  t = 1.5,
  r = 2.5,
): string {
  const flip = sx * sy < 0 ? 0 : 1;
  const X = (d: number) => n(ox + sx * d);
  const Y = (d: number) => n(oy + sy * d);
  const ri = Math.max(0, r - t);
  return [
    `M${X(0)} ${Y(len)}`,
    `V${Y(r)}`,
    `A${n(r)} ${n(r)} 0 0 ${flip} ${X(r)} ${Y(0)}`,
    `H${X(len)}`,
    `V${Y(t)}`,
    `H${X(r)}`,
    ri > 0 ? `A${n(ri)} ${n(ri)} 0 0 ${1 - flip} ${X(t)} ${Y(r)}` : `L${X(t)} ${Y(r)}`,
    `V${Y(len)}`,
    "Z",
  ].join("");
}

/**
 * An open band along a circle, `w` wide with round ends, from angle `a0` to
 * `a1` in degrees (0 points right, angles grow clockwise as in SVG): a stroke
 * drawn as a filled silhouette.
 */
export function arcBand(
  cx: number,
  cy: number,
  r: number,
  w: number,
  a0: number,
  a1: number,
): string {
  const at = (radius: number, deg: number) => {
    const rad = (deg * Math.PI) / 180;
    return `${n(cx + radius * Math.cos(rad))} ${n(cy + radius * Math.sin(rad))}`;
  };
  const outer = r + w / 2;
  const inner = r - w / 2;
  const cap = w / 2;
  const large = Math.abs(a1 - a0) > 180 ? 1 : 0;
  return [
    `M${at(outer, a0)}`,
    `A${n(outer)} ${n(outer)} 0 ${large} 1 ${at(outer, a1)}`,
    `A${n(cap)} ${n(cap)} 0 0 1 ${at(inner, a1)}`,
    `A${n(inner)} ${n(inner)} 0 ${large} 0 ${at(inner, a0)}`,
    `A${n(cap)} ${n(cap)} 0 0 1 ${at(outer, a0)}`,
    "Z",
  ].join("");
}
