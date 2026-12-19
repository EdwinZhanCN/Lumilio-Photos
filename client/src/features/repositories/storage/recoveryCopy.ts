// Copied from web/src/features/repositories/flows/storage-panel/recoveryCopy.ts
// (contract 1), on nsh/i18n.
import { t } from "nsh/i18n";

export type RecoveryItemClass =
  | "trash"
  | "studio"
  | "asset_sidecars"
  | "staging"
  | "temp"
  | "logs"
  | "derived"
  | "unknown";
export type RecoveryDisposition =
  | "preserved"
  | "moved"
  | "reassociated"
  | "ambiguous"
  | "unreadable"
  | "deleted";

/**
 * Labels for the closed recovery vocabularies. Explicit records, each entry
 * calling `t` with a literal key so `i18next-cli extract` keeps the key and
 * a missing entry fails the type check instead of showing a raw enum.
 */
const CLASS_LABELS: Record<RecoveryItemClass, () => string> = {
  trash: () => t("storagePanel.recovery.class.trash"),
  studio: () => t("storagePanel.recovery.class.studio"),
  asset_sidecars: () => t("storagePanel.recovery.class.assetSidecars"),
  staging: () => t("storagePanel.recovery.class.staging"),
  temp: () => t("storagePanel.recovery.class.temp"),
  logs: () => t("storagePanel.recovery.class.logs"),
  derived: () => t("storagePanel.recovery.class.derived"),
  unknown: () => t("storagePanel.recovery.class.unknown"),
};

const DISPOSITION_LABELS: Record<RecoveryDisposition, () => string> = {
  preserved: () => t("storagePanel.recovery.disposition.preserved"),
  moved: () => t("storagePanel.recovery.disposition.moved"),
  reassociated: () => t("storagePanel.recovery.disposition.reassociated"),
  ambiguous: () => t("storagePanel.recovery.disposition.ambiguous"),
  unreadable: () => t("storagePanel.recovery.disposition.unreadable"),
  deleted: () => t("storagePanel.recovery.disposition.deleted"),
};

export function isRecoveryItemClass(value: string | undefined): value is RecoveryItemClass {
  return value != null && Object.hasOwn(CLASS_LABELS, value);
}

export function isRecoveryDisposition(value: string | undefined): value is RecoveryDisposition {
  return value != null && Object.hasOwn(DISPOSITION_LABELS, value);
}

export function recoveryClassLabel(value: string | undefined): string {
  return isRecoveryItemClass(value) ? CLASS_LABELS[value]() : CLASS_LABELS.unknown();
}

export function recoveryDispositionLabel(value: string | undefined): string {
  return isRecoveryDisposition(value)
    ? DISPOSITION_LABELS[value]()
    : DISPOSITION_LABELS.preserved();
}
