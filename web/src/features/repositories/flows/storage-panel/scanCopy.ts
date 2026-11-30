import type { TFunction } from "i18next";

/**
 * Labels for the closed scan vocabularies the Server records. Each entry calls
 * `t` with a literal key; a code the Web does not know reads as a dash in the
 * caller, never as the raw identifier.
 */
const STATUS_LABELS: Record<string, (t: TFunction) => string> = {
  queued: (t) => t("storagePanel.scanStatus.queued", "Queued"),
  walking: (t) => t("storagePanel.scanStatus.walking", "Reading folders"),
  sweeping: (t) => t("storagePanel.scanStatus.sweeping", "Checking for missing files"),
  completed: (t) => t("storagePanel.scanStatus.completed", "Completed"),
  failed: (t) => t("storagePanel.scanStatus.failed", "Failed"),
  offline: (t) => t("storagePanel.scanStatus.offline", "Stopped, the Repository was offline"),
  cancelled: (t) => t("storagePanel.scanStatus.cancelled", "Cancelled"),
};

const MODE_LABELS: Record<string, (t: TFunction) => string> = {
  manual: (t) => t("storagePanel.scanMode.manual", "Started by you"),
  periodic: (t) => t("storagePanel.scanMode.periodic", "Scheduled"),
  watcher: (t) => t("storagePanel.scanMode.watcher", "A change was noticed"),
  startup: (t) => t("storagePanel.scanMode.startup", "At startup"),
  settle: (t) => t("storagePanel.scanMode.settle", "After a change settled"),
};

export function scanStatusLabel(t: TFunction, status: string | undefined): string | null {
  return status && Object.hasOwn(STATUS_LABELS, status) ? STATUS_LABELS[status](t) : null;
}

export function scanModeLabel(t: TFunction, mode: string | undefined): string | null {
  return mode && Object.hasOwn(MODE_LABELS, mode) ? MODE_LABELS[mode](t) : null;
}
