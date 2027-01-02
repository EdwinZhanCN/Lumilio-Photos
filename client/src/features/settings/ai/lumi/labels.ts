// The words for what Lumi can do and for what a node says of itself.
import { t } from "nsh/i18n";
import type { LumenCapability } from "./types";

export const capabilityLabel: Record<LumenCapability, () => string> = {
  semantic: () => t("settings.aiSettings.taskNames.semantic"),
  video_semantic: () => t("settings.aiSettings.taskNames.videoSemantic"),
  face: () => t("settings.aiSettings.taskNames.face"),
  ocr: () => t("settings.aiSettings.taskNames.ocr"),
  bioclip: () => t("settings.aiSettings.taskNames.bioclip"),
};

const STATE_LABELS: Record<string, () => string> = {
  connecting: () => t("settings.aiSettings.lumi.states.connecting"),
  unavailable: () => t("settings.aiSettings.lumi.states.unavailable"),
  pending: () => t("settings.aiSettings.lumi.states.pending"),
  incompatible: () => t("settings.aiSettings.lumi.states.incompatible"),
};
export const stateLabel = (state: string) => (STATE_LABELS[state] ?? (() => t("settings.aiSettings.lumi.states.unknown")))();

/** A typed discovery failure, or the raw code made readable. */
const ERROR_LABELS: Record<string, () => string> = {
  query_timed_out: () => t("settings.aiSettings.lumi.errors.queryTimedOut"),
  query_failed: () => t("settings.aiSettings.lumi.errors.queryFailed"),
  socket_open_failed: () => t("settings.aiSettings.lumi.errors.socketOpenFailed"),
  socket_send_failed: () => t("settings.aiSettings.lumi.errors.socketSendFailed"),
  socket_read_failed: () => t("settings.aiSettings.lumi.errors.socketReadFailed"),
  resolve_failed: () => t("settings.aiSettings.lumi.errors.resolveFailed"),
  watch_start_failed: () => t("settings.aiSettings.lumi.errors.watchStartFailed"),
  watch_closed: () => t("settings.aiSettings.lumi.errors.watchClosed"),
  transport_unavailable: () => t("settings.aiSettings.lumi.errors.transportUnavailable"),
  capability_rpc_unimplemented: () => t("settings.aiSettings.lumi.errors.capabilityUnimplemented"),
  protocol_incompatible: () => t("settings.aiSettings.lumi.errors.protocolIncompatible"),
  incompatible: () => t("settings.aiSettings.lumi.errors.incompatible"),
};
export const errorCodeLabel = (code: string) => ERROR_LABELS[code]?.() ?? code.replaceAll("_", " ");
