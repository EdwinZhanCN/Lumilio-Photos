/**
 * "Into an asset and back": the thumbnail itself grows to its place in the
 * viewer while the page falls to black, and on closing returns to its own tile.
 * One FLIP animation per open and per close, transform and opacity only.
 * Without a tile (direct URL, virtualised away) or under reduced motion it is
 * an opacity change.
 */

export const VIEWER_TRANSITION_MS = 240;
const EASE_ENTER = "cubic-bezier(0.2, 0, 0, 1)";
const EASE_EXIT = "cubic-bezier(0.4, 0, 1, 1)";

export interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
}

/** The wall's tile for an asset, found by the `data-asset-id` attribute the gallery puts on it. */
export function findTile(assetId: string | undefined): HTMLElement | null {
  if (!assetId || typeof document === "undefined") return null;
  const escaped =
    typeof CSS !== "undefined" && typeof CSS.escape === "function"
      ? CSS.escape(assetId)
      : assetId.replace(/"/g, '\\"');
  return document.querySelector<HTMLElement>(`[data-asset-id="${escaped}"]`);
}

export function boxOf(element: Element): Box {
  const rect = element.getBoundingClientRect();
  return { x: rect.left, y: rect.top, w: rect.width, h: rect.height };
}

/**
 * The transform that draws an element laid out at `to` as if it were at `from`:
 * one uniform scale (a tile is cropped, the picture is not stretched), centred on `from`.
 */
export function flipTransform(from: Box, to: Box): string {
  const scale = to.w > 0 ? from.w / to.w : 1;
  const x = from.x + from.w / 2 - (to.x + (to.w * scale) / 2);
  const y = from.y + from.h / 2 - (to.y + (to.h * scale) / 2);
  return `translate(${x}px, ${y}px) scale(${scale})`;
}

function fade(root: HTMLElement, direction: "in" | "out"): Animation {
  return root.animate(
    direction === "in" ? [{ opacity: 0 }, { opacity: 1 }] : [{ opacity: 1 }, { opacity: 0 }],
    {
      duration: VIEWER_TRANSITION_MS,
      easing: direction === "in" ? EASE_ENTER : EASE_EXIT,
      fill: "both",
    },
  );
}

/** The page falls to black. Always plays; it is the whole effect without a tile. */
export function playOpenFade(root: HTMLElement): Animation {
  const animation = fade(root, "in");
  animation.finished.then(
    () => animation.cancel(),
    () => {},
  );
  return animation;
}

/**
 * The thumbnail grows to the image's place. Returns false when there is
 * nothing to move (no tile, reduced motion), and then nothing is drawn.
 */
export function playOpenFlight(options: {
  image: HTMLElement;
  tile: HTMLElement | null;
  reducedMotion: boolean;
}): boolean {
  const { image, tile, reducedMotion } = options;
  if (!tile || reducedMotion) return false;
  const from = boxOf(tile);
  const to = boxOf(image);
  if (from.w <= 0 || to.w <= 0) return false;
  const previousVisibility = tile.style.visibility;
  tile.style.visibility = "hidden";
  image.style.transformOrigin = "0 0";
  const animation = image.animate([{ transform: flipTransform(from, to) }, { transform: "none" }], {
    duration: VIEWER_TRANSITION_MS,
    easing: EASE_ENTER,
    fill: "both",
  });
  const settle = () => {
    tile.style.visibility = previousVisibility;
    animation.cancel();
    image.style.transformOrigin = "";
  };
  animation.finished.then(settle, settle);
  return true;
}

/**
 * The image returns to its own tile while the page leaves. Resolves when the
 * movement is over. The wall is scrolled to the tile first.
 */
export async function playClose(options: {
  root: HTMLElement;
  image: HTMLElement | null;
  tile: HTMLElement | null;
  reducedMotion: boolean;
}): Promise<void> {
  const { root, image, tile, reducedMotion } = options;
  const animations: Animation[] = [fade(root, "out")];
  if (tile && image && !reducedMotion) {
    tile.scrollIntoView?.({ block: "nearest", inline: "nearest" });
    const from = boxOf(image);
    const to = boxOf(tile);
    if (from.w > 0 && to.w > 0) {
      tile.style.visibility = "hidden";
      image.style.transformOrigin = "0 0";
      animations.push(
        image.animate([{ transform: "none" }, { transform: flipTransform(to, from) }], {
          duration: VIEWER_TRANSITION_MS,
          easing: EASE_EXIT,
          fill: "both",
        }),
      );
    }
  }
  try {
    await Promise.all(animations.map((animation) => animation.finished));
  } catch {
    /* an interrupted animation still ends the close */
  } finally {
    if (tile) tile.style.visibility = "";
  }
}
