import type { LumenThumbnail } from "../../../model/lumenMap";

/**
 * What one frame of the map looks like, as plain data in screen pixels. The
 * engine decides everything (what is visible, how large, how faint); a
 * renderer only paints it. A WebGL renderer that draws these same lists from a
 * thumbnail atlas can replace the Canvas 2D one without touching the engine.
 */
export interface SceneTile {
  id: string;
  /** Centre, in CSS pixels. */
  x: number;
  y: number;
  /** Edge length, in CSS pixels. */
  size: number;
  /** The asset's average colour, any CSS colour. */
  color: string;
  thumbnail: LumenThumbnail | null;
  alpha: number;
  /** How far the picture has come up over the colour, 0 to 1. */
  picture: number;
}

export interface SceneCell {
  x: number;
  y: number;
  size: number;
  color: string;
  alpha: number;
}

export interface SceneWaiting {
  x: number;
  y: number;
  color: string;
  alpha: number;
}

export interface SceneRing {
  x: number;
  y: number;
  size: number;
  /** 0 as it lands, 1 as it fades out. */
  progress: number;
}

export interface SceneLabel {
  text: string;
  x: number;
  y: number;
  alpha: number;
}

export interface SceneLine {
  x1: number;
  y1: number;
  x2: number;
  y2: number;
}

export interface MapScene {
  /** Density cells and specks, drawn first. */
  cells: SceneCell[];
  /** Assets drawn one by one. */
  tiles: SceneTile[];
  waiting: SceneWaiting[];
  /** "Not yet understood 29", over the waiting points. */
  waitingLabel: { text: string; x: number; y: number } | null;
  /** Assets in flight from their waiting point to their place. */
  flights: SceneTile[];
  rings: SceneRing[];
  /** From the hovered asset to its neighbours. */
  links: SceneLine[];
  /** The hovered asset's neighbours, enlarged. */
  neighbours: SceneTile[];
  hover: SceneTile | null;
  selected: SceneTile | null;
  labels: SceneLabel[];
}

export function emptyScene(): MapScene {
  return {
    cells: [],
    tiles: [],
    waiting: [],
    waitingLabel: null,
    flights: [],
    rings: [],
    links: [],
    neighbours: [],
    hover: null,
    selected: null,
    labels: [],
  };
}

/**
 * The seam between the engine and the pixels. `draw` paints one scene; an
 * implementation owns its own images and asks the engine for another frame
 * through the `invalidate` it was given when a picture finishes loading.
 */
export interface MapRenderer {
  resize(width: number, height: number, dpr: number): void;
  draw(scene: MapScene): void;
  dispose(): void;
}
