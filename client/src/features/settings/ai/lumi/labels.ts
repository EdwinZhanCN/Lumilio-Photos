// The words for what Lumi can do and for a node that is not in use.
import { t } from "nsh/i18n";
import type { LumenCapability, LumenNodeFact } from "./types";

export const capabilityLabel: Record<LumenCapability, () => string> = {
  semantic: () => t("settings.aiSettings.taskNames.semantic"),
  video_semantic: () => t("settings.aiSettings.taskNames.videoSemantic"),
  face: () => t("settings.aiSettings.taskNames.face"),
  ocr: () => t("settings.aiSettings.taskNames.ocr"),
  bioclip: () => t("settings.aiSettings.taskNames.bioclip"),
};

export const verdictLabel: Record<Exclude<LumenNodeFact["verdict"], "active">, () => string> = {
  connecting: () => t("settings.aiSettings.lumi.states.connecting"),
  unavailable: () => t("settings.aiSettings.lumi.states.unavailable"),
  pending: () => t("settings.aiSettings.lumi.states.pending"),
  incompatible: () => t("settings.aiSettings.lumi.states.incompatible"),
};
