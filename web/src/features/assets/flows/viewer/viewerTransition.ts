/**
 * "Into an asset and back": the thumbnail itself grows to its place in the
 * viewer while the page falls to black, and on closing returns to its own tile.
 * One animation per open and per close, transform, clip and opacity only.
 * Without a tile (direct URL, virtualised away) or under reduced motion it is
 * an opacity change.
 *
 * The tile is the one the person activated, not the first element that shows
 * the same asset: in search an asset can sit in Best Matches and in All
 * Results at once, and the picture must return to where it came from.
 *
 * The open movement starts at once from the tile's own, already loaded
 * picture (a ghost), the way PhotoSwipe and iOS Photos do. Waiting for the
 * full-size image would leave the page black for as long as the network takes
 * and then jump.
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
  return document.querySelector<HTMLElement>(`[data-asset-id="${escapeId(assetId)}"]`);
}

let origin: { assetId: string; element: HTMLElement } | null = null;

/** Records the tile the person activated to open the viewer. */
export function rememberViewerOrigin(assetId: string, element: Element | null): void {
  const tile = element?.closest<HTMLElement>("[data-asset-id]") ?? null;
  origin = tile ? { assetId, element: tile } : null;
}

function escapeId(assetId: string): string {
  return typeof CSS !== "undefined" && typeof CSS.escape === "function"
    ? CSS.escape(assetId)
    : assetId.replace(/"/g, '\\"');
}

/**
 * The tile an asset's picture flies to or from: the activated tile while it
 * still shows that asset, then the asset's tile in the activated tile's group,
 * then the first tile anywhere.
 */
export function tileFor(assetId: string | undefined): HTMLElement | null {
  if (!assetId) return null;
  if (origin?.element.isConnected) {
    if (origin.assetId === assetId && origin.element.dataset.assetId === assetId) {
      return origin.element;
    }
    const group = origin.element.closest("[data-group-key]");
    const scoped = group?.querySelector<HTMLElement>(`[data-asset-id="${escapeId(assetId)}"]`);
    if (scoped) return scoped;
  }
  return findTile(assetId);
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

/** Where a picture of `aspect` sits when contained in `box`. */
export function containBox(box: Box, aspect: number): Box {
  const w = Math.min(box.w, box.h * aspect);
  const h = w / aspect;
  return { x: box.x + (box.w - w) / 2, y: box.y + (box.h - h) / 2, w, h };
}

/**
 * Where the viewer draws a picture: contained in the stage, never larger than
 * its original. The same rule as MediaViewer's image (`h-full w-full
 * object-contain` with the original size as its maximum).
 */
export function containedPictureBox(
  stage: Box,
  aspect: number,
  original?: { width?: number; height?: number },
): Box {
  const w = original?.width ? Math.min(stage.w, original.width) : stage.w;
  const h = original?.height ? Math.min(stage.h, original.height) : stage.h;
  return containBox(
    { x: stage.x + (stage.w - w) / 2, y: stage.y + (stage.h - h) / 2, w, h },
    aspect,
  );
}

export interface OpenGhost {
  /** Settles when the picture has arrived. */
  arrived: Promise<void>;
  /** Hands over to the real image: the ghost fades out and is removed. */
  release: () => void;
}

/**
 * The tile's own picture flies from the tile (cropped, as the wall shows it)
 * to where the full image will be (whole), uncropping on the way. Returns null
 * when there is nothing to fly: no tile, no loaded picture in it, no known
 * proportions, or reduced motion.
 */
export function playOpenGhost(options: {
  /** The viewer root; the ghost is placed just after it, on the same layer. */
  root: HTMLElement;
  /** The box the image is contained in. */
  stage: Box;
  tile: HTMLElement | null;
  /** Width over height of the asset, when known. */
  aspect: number | undefined;
  /** The original's size: the picture is never drawn larger. */
  original?: { width?: number; height?: number };
  reducedMotion: boolean;
}): OpenGhost | null {
  const { root, stage, tile, reducedMotion } = options;
  if (!tile || reducedMotion || !root.parentElement) return null;
  const picture = tile.querySelector("img");
  if (!picture || !picture.complete || picture.naturalWidth === 0) return null;
  // The thumbnail is already turned upright; stored dimensions may not be.
  const aspect =
    picture.naturalHeight > 0
      ? picture.naturalWidth / picture.naturalHeight
      : (options.aspect ?? 1);
  const from = boxOf(tile);
  const to = containedPictureBox(stage, aspect, options.original);
  if (from.w <= 0 || to.w <= 0 || to.h <= 0) return null;

  const ghost = document.createElement("img");
  ghost.src = picture.currentSrc || picture.src;
  ghost.alt = "";
  ghost.setAttribute("aria-hidden", "true");
  ghost.dataset.viewerGhost = "";
  // Same layer as the viewer root and later in the document, so it is above it.
  ghost.className = "pointer-events-none fixed z-lightbox select-none";
  Object.assign(ghost.style, {
    left: `${to.x}px`,
    top: `${to.y}px`,
    width: `${to.w}px`,
    height: `${to.h}px`,
    transformOrigin: "0 0",
  });
  root.parentElement.insertBefore(ghost, root.nextSibling);

  // Covering scale: the whole tile is filled, and the clip crops the rest away.
  const scale = Math.max(from.w / to.w, from.h / to.h);
  const clipX = Math.max(0, (to.w - from.w / scale) / 2);
  const clipY = Math.max(0, (to.h - from.h / scale) / 2);
  const dx = from.x + from.w / 2 - (to.x + (to.w * scale) / 2);
  const dy = from.y + from.h / 2 - (to.y + (to.h * scale) / 2);

  const previousVisibility = tile.style.visibility;
  tile.style.visibility = "hidden";
  const flight = ghost.animate(
    [
      {
        transform: `translate(${dx}px, ${dy}px) scale(${scale})`,
        clipPath: `inset(${clipY}px ${clipX}px)`,
      },
      { transform: "none", clipPath: "inset(0px 0px)" },
    ],
    { duration: VIEWER_TRANSITION_MS, easing: EASE_ENTER, fill: "both" },
  );
  const arrived = flight.finished.then(
    () => undefined,
    () => undefined,
  );
  void arrived.then(() => {
    tile.style.visibility = previousVisibility;
  });

  let released = false;
  return {
    arrived,
    release: () => {
      if (released) return;
      released = true;
      const out = ghost.animate([{ opacity: 1 }, { opacity: 0 }], {
        duration: 120,
        easing: EASE_EXIT,
        fill: "both",
      });
      const remove = () => ghost.remove();
      out.finished.then(remove, remove);
    },
  };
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
