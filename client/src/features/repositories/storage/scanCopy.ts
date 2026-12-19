// Copied from web/src/features/repositories/flows/storage-panel/scanCopy.ts
// (contract 1), on nsh/i18n: labels for the closed scan vocabularies the
// Server records. A code the app does not know reads as a dash in the caller,
// never as the raw identifier.
import { t } from "nsh/i18n";

const STATUS_LABELS: Record<string, () => string> = {
  queued: () => t("storagePanel.scanStatus.queued"),
  walking: () => t("storagePanel.scanStatus.walking"),
  sweeping: () => t("storagePanel.scanStatus.sweeping"),
  completed: () => t("storagePanel.scanStatus.completed"),
  failed: () => t("storagePanel.scanStatus.failed"),
  offline: () => t("storagePanel.scanStatus.offline"),
  cancelled: () => t("storagePanel.scanStatus.cancelled"),
};

const MODE_LABELS: Record<string, () => string> = {
  manual: () => t("storagePanel.scanMode.manual"),
  periodic: () => t("storagePanel.scanMode.periodic"),
  watcher: () => t("storagePanel.scanMode.watcher"),
  startup: () => t("storagePanel.scanMode.startup"),
  settle: () => t("storagePanel.scanMode.settle"),
};

export function scanStatusLabel(status: string | undefined): string | null {
  return status && Object.hasOwn(STATUS_LABELS, status) ? STATUS_LABELS[status]() : null;
}

export function scanModeLabel(mode: string | undefined): string | null {
  return mode && Object.hasOwn(MODE_LABELS, mode) ? MODE_LABELS[mode]() : null;
}
