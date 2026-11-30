import type { TFunction } from "i18next";
import type { LumenCapability } from "../../model/lumenMap";

/**
 * The registered names of the Lumen capabilities (the terminology registry in
 * the frontend-i18n skill). Each entry calls `t` with a literal key so the
 * extractor sees it.
 */
export const capabilityLabel: Record<LumenCapability, (t: TFunction) => string> = {
  semantic: (t) => t("settings.aiSettings.taskNames.semantic", "Image Semantic Analysis"),
  video_semantic: (t) =>
    t("settings.aiSettings.taskNames.videoSemantic", "Image Semantic Analysis (video)"),
  face: (t) => t("settings.aiSettings.taskNames.face", "Person Recognition"),
  ocr: (t) => t("settings.aiSettings.taskNames.ocr", "OCR Text Recognition"),
  bioclip: (t) => t("settings.aiSettings.taskNames.bioclip", "BioCLIP Species Recognition"),
};

/** The capabilities Reindex applies to. BioCLIP is rebuilt with the album it feeds. */
export const reindexable: ReadonlySet<LumenCapability> = new Set([
  "semantic",
  "video_semantic",
  "face",
  "ocr",
]);
