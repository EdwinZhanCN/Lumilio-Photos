// Copied from web/src/features/studio/model/developConfig.ts (contract 1),
// without the icons: the develop sliders, whose ranges mirror the shader's
// contract (`value / 100`, exposure in stops, 0 = no change).
import { isCanvasActive, type CanvasSpec } from "./canvasSpec";
import type { Layer } from "./layers";

export type AdjustmentKey = "exposure" | "contrast" | "highlights" | "shadows" | "whites" | "blacks" | "temperature" | "tint" | "vibrance" | "saturation" | "clarity" | "sharpness" | "noiseReduction";

export type Crop = { x: number; y: number; width: number; height: number };
export type Adjustments = Record<AdjustmentKey, number> & { rotation: number; flipHorizontal: boolean; flipVertical: boolean; crop: Crop | null };

export const DEFAULT_ADJUSTMENTS: Adjustments = {
  exposure: 0,
  contrast: 0,
  highlights: 0,
  shadows: 0,
  whites: 0,
  blacks: 0,
  temperature: 0,
  tint: 0,
  vibrance: 0,
  saturation: 0,
  clarity: 0,
  sharpness: 0,
  noiseReduction: 0,
  rotation: 0,
  flipHorizontal: false,
  flipVertical: false,
  crop: null,
};

export interface AdjustmentControl {
  key: AdjustmentKey;
  min: number;
  max: number;
  step: number;
}

export const DEVELOP_GROUPS: { id: "light" | "color" | "detail"; controls: AdjustmentControl[] }[] = [
  {
    id: "light",
    controls: [
      { key: "exposure", min: -3, max: 3, step: 0.05 },
      { key: "contrast", min: -100, max: 100, step: 1 },
      { key: "highlights", min: -100, max: 100, step: 1 },
      { key: "shadows", min: -100, max: 100, step: 1 },
      { key: "whites", min: -100, max: 100, step: 1 },
      { key: "blacks", min: -100, max: 100, step: 1 },
    ],
  },
  {
    id: "color",
    controls: [
      { key: "temperature", min: -100, max: 100, step: 1 },
      { key: "tint", min: -100, max: 100, step: 1 },
      { key: "vibrance", min: -100, max: 100, step: 1 },
      { key: "saturation", min: -100, max: 100, step: 1 },
    ],
  },
  {
    id: "detail",
    controls: [
      { key: "clarity", min: -100, max: 100, step: 1 },
      { key: "sharpness", min: 0, max: 100, step: 1 },
      { key: "noiseReduction", min: 0, max: 100, step: 1 },
    ],
  },
];

/** The shader's uniforms (its struct's field names) for the adjustments. */
export function developUniforms(a: Adjustments): Record<string, number> {
  return {
    exposure: a.exposure,
    contrast: a.contrast,
    highlights: a.highlights,
    shadows: a.shadows,
    whites: a.whites,
    blacks: a.blacks,
    temperature: a.temperature,
    tint: a.tint,
    vibrance: a.vibrance,
    saturation: a.saturation,
    clarity: a.clarity,
    sharpness: a.sharpness,
    noise_reduction: a.noiseReduction,
  };
}

/** web/'s isControlModified: differs from its zero default within a step's tolerance. */
export function isModified(control: AdjustmentControl, value: number): boolean {
  return Math.abs(value) > (control.step < 1 ? 0.0001 : 0.5);
}

/** The known adjustments of a stored sidecar (others are ignored). */
export function pickAdjustments(stored: Partial<Record<string, unknown>>): Partial<Adjustments> {
  const out: Record<string, unknown> = {};
  for (const key of Object.keys(DEFAULT_ADJUSTMENTS) as (keyof Adjustments)[]) {
    const value = stored[key];
    if (key === "crop") {
      const crop = value as Crop | null | undefined;
      out.crop = crop && [crop.x, crop.y, crop.width, crop.height].every((n) => typeof n === "number") ? crop : null;
    } else if (typeof value === typeof DEFAULT_ADJUSTMENTS[key]) out[key] = value;
  }
  return out as Partial<Adjustments>;
}

/**
 * web/'s createSidecar + toSidecarRequest (a Lumilio sidecar, version 1) for
 * the developed photo and its frame. Optional fields are omitted on the
 * wire. The Server fills the storage path from the active Location.
 */
export function sidecarRequest(
  asset: { asset_id: string; original_filename?: string | null; mime_type?: string | null; file_size?: number | null; hash?: string | null; width?: number | null; height?: number | null },
  adjustments: Adjustments,
  layers: readonly Layer[],
  canvas: CanvasSpec | null,
) {
  return {
    version: 1,
    asset_id: asset.asset_id,
    source: {
      original_filename: asset.original_filename ?? "",
      storage_path: "",
      mime_type: asset.mime_type ?? "",
      file_size: asset.file_size ?? 0,
      hash: asset.hash ?? undefined,
      width: asset.width ?? undefined,
      height: asset.height ?? undefined,
    },
    adjustments: { ...adjustments, crop: adjustments.crop ?? undefined },
    layers: layers.map((layer) => {
      const shadow = layer.shadow ?? undefined;
      return layer.type === "logo" ? { ...layer, shadow, color: layer.color ?? undefined } : { ...layer, shadow, stroke: layer.stroke ?? undefined, background: layer.background ?? undefined };
    }),
    canvas: canvas && isCanvasActive(canvas) ? { ...canvas, scrim: canvas.scrim ?? undefined } : undefined,
    updated_at: new Date().toISOString(),
  };
}
