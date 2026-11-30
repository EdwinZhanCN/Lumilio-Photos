/**
 * The expanded player takes its background from the artwork, with a contrast
 * guard: on-media text is always light, so the sampled colour is used only
 * when white text on it reaches the WCAG AA ratio for body text.
 */

export type Rgb = readonly [number, number, number];

/** WCAG AA for normal text. */
export const MIN_CONTRAST = 4.5;

/** The `scrim` token is black at 50% opacity; blending happens in sRGB, as in the browser. */
const SCRIM_ALPHA = 0.5;

function channel(value: number): number {
  const v = Math.min(255, Math.max(0, value)) / 255;
  return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
}

/** Relative luminance of an sRGB colour, 0 (black) to 1 (white). */
export function relativeLuminance([r, g, b]: Rgb): number {
  return 0.2126 * channel(r) + 0.7152 * channel(g) + 0.0722 * channel(b);
}

/** Contrast ratio of white text on the colour, 1 to 21. */
export function contrastAgainstWhite(rgb: Rgb): number {
  return 1.05 / (relativeLuminance(rgb) + 0.05);
}

/** The colour after the `scrim` layer (black at 50%) is laid over it. */
export function withScrim([r, g, b]: Rgb): Rgb {
  const keep = 1 - SCRIM_ALPHA;
  return [Math.round(r * keep), Math.round(g * keep), Math.round(b * keep)];
}

export interface ArtworkSurface {
  /** The colour to paint, or `null` when no tint can carry light text: the neutral surround is used. */
  color: Rgb | null;
  /** Lay a `bg-scrim` layer over the colour. */
  scrim: boolean;
  /** Contrast of white text on what is finally painted (the neutral surround counts as black). */
  contrast: number;
}

/**
 * Decide how light text sits on the sampled colour. Enough contrast: the colour
 * as it is. Too light: the colour under the scrim layer. Still too light under
 * the scrim (near white artwork): no tint at all.
 */
export function guardArtworkColor(rgb: Rgb): ArtworkSurface {
  const direct = contrastAgainstWhite(rgb);
  if (direct >= MIN_CONTRAST) return { color: rgb, scrim: false, contrast: direct };
  const scrimmed = contrastAgainstWhite(withScrim(rgb));
  if (scrimmed >= MIN_CONTRAST) return { color: rgb, scrim: true, contrast: scrimmed };
  return { color: null, scrim: false, contrast: contrastAgainstWhite([0, 0, 0]) };
}

/** Average colour of RGBA pixels, ignoring transparent ones. `null` when nothing is opaque. */
export function averageColor(data: ArrayLike<number>): Rgb | null {
  let r = 0;
  let g = 0;
  let b = 0;
  let weight = 0;
  for (let i = 0; i + 3 < data.length; i += 4) {
    const a = data[i + 3] / 255;
    if (a === 0) continue;
    r += data[i] * a;
    g += data[i + 1] * a;
    b += data[i + 2] * a;
    weight += a;
  }
  if (weight === 0) return null;
  return [Math.round(r / weight), Math.round(g / weight), Math.round(b / weight)];
}

/**
 * Sample the average colour of an image through a small canvas read. Resolves
 * `null` when the image cannot be decoded or the canvas is tainted (no CORS).
 */
export function sampleArtworkColor(src: string, size = 16): Promise<Rgb | null> {
  return new Promise((resolve) => {
    const image = new Image();
    image.crossOrigin = "anonymous";
    image.onload = () => {
      try {
        const canvas = document.createElement("canvas");
        canvas.width = size;
        canvas.height = size;
        const context = canvas.getContext("2d", { willReadFrequently: true });
        if (!context) return resolve(null);
        context.drawImage(image, 0, 0, size, size);
        resolve(averageColor(context.getImageData(0, 0, size, size).data));
      } catch {
        resolve(null);
      }
    };
    image.onerror = () => resolve(null);
    image.src = src;
  });
}

export function rgbCss([r, g, b]: Rgb): string {
  return `rgb(${r} ${g} ${b})`;
}
