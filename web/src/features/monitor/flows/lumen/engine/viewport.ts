/**
 * The camera over the unit-square world. `scale` is pixels per world unit and
 * `cx`, `cy` is the world point at the centre of the canvas.
 */
export interface Viewport {
  width: number;
  height: number;
  scale: number;
  cx: number;
  cy: number;
}

export interface Rect {
  minX: number;
  minY: number;
  maxX: number;
  maxY: number;
}

/** How much of the shorter side the whole map fills at rest. */
const FIT = 0.86;
/** How far past the map's edge the camera centre may pan, in world units. */
const PAN_MARGIN = 0.25;

export function fitScale(width: number, height: number): number {
  return Math.max(1, Math.min(width, height) * FIT);
}

export function fitViewport(width: number, height: number): Viewport {
  return { width, height, scale: fitScale(width, height), cx: 0.5, cy: 0.5 };
}

export function worldToScreen(vp: Viewport, x: number, y: number): { x: number; y: number } {
  return {
    x: (x - vp.cx) * vp.scale + vp.width / 2,
    y: (y - vp.cy) * vp.scale + vp.height / 2,
  };
}

export function screenToWorld(vp: Viewport, sx: number, sy: number): { x: number; y: number } {
  return {
    x: (sx - vp.width / 2) / vp.scale + vp.cx,
    y: (sy - vp.height / 2) / vp.scale + vp.cy,
  };
}

export function visibleWorldRect(vp: Viewport, marginPx = 0): Rect {
  const a = screenToWorld(vp, -marginPx, -marginPx);
  const b = screenToWorld(vp, vp.width + marginPx, vp.height + marginPx);
  return { minX: a.x, minY: a.y, maxX: b.x, maxY: b.y };
}

export interface ZoomLimits {
  min: number;
  max: number;
}

/**
 * Zooming out stops a little short of the fitted map; zooming in stops when a
 * tile reaches `maxTilePx` so a thumbnail is never enlarged past its source.
 */
export function zoomLimits(
  width: number,
  height: number,
  tileWorld: number,
  maxTilePx: number,
): ZoomLimits {
  const fit = fitScale(width, height);
  const min = fit * 0.6;
  const max = Math.max(fit * 2, tileWorld > 0 ? maxTilePx / tileWorld : fit * 8);
  return { min, max };
}

/** The centre stays within the map plus a margin, so the collection is never lost off screen. */
function clampCentre(vp: Viewport): Viewport {
  const clamp = (value: number) => Math.min(1 + PAN_MARGIN, Math.max(-PAN_MARGIN, value));
  return { ...vp, cx: clamp(vp.cx), cy: clamp(vp.cy) };
}

export function panBy(vp: Viewport, dxPx: number, dyPx: number): Viewport {
  return clampCentre({ ...vp, cx: vp.cx - dxPx / vp.scale, cy: vp.cy - dyPx / vp.scale });
}

/** Zoom by `factor` keeping the world point under (`sx`, `sy`) where it is. */
export function zoomAt(
  vp: Viewport,
  sx: number,
  sy: number,
  factor: number,
  limits: ZoomLimits,
): Viewport {
  const scale = Math.min(limits.max, Math.max(limits.min, vp.scale * factor));
  if (scale === vp.scale) return vp;
  const anchor = screenToWorld(vp, sx, sy);
  return clampCentre({
    ...vp,
    scale,
    cx: anchor.x - (sx - vp.width / 2) / scale,
    cy: anchor.y - (sy - vp.height / 2) / scale,
  });
}

/** A resized canvas keeps the world point at its centre and the zoom relative to a fitted map. */
export function resizeViewport(vp: Viewport, width: number, height: number): Viewport {
  const ratio = fitScale(width, height) / fitScale(vp.width, vp.height);
  return clampCentre({ ...vp, width, height, scale: vp.scale * ratio });
}
