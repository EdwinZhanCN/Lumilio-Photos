// Repository names, storage layouts and storage risks: web/'s
// repositories/model (repositorySetup, storageRiskCopy) and the labels of its
// StorageStrategyPicker and repositoryNameValidation. Engine-neutral apart from
// nsh/i18n's t.
import { t } from "nsh/i18n";

export type StorageStrategy = "cas" | "date" | "flat";
export type RepositoryNameError = "required" | "leadingOrTrailingSpace" | "tooManyCharacters" | "tooManyBytes" | "controlCharacter";
export type RepositoryDirectoryNameError = RepositoryNameError | "unsupportedCharacter";

const MAX_REPOSITORY_NAME_CHARACTERS = 80;
const MAX_REPOSITORY_NAME_BYTES = 240;
const ALLOWED_REPOSITORY_NAME_CHARACTER = /^[\p{L}\p{Nd} _-]$/u;
const CONTROL_CHARACTER = /\p{Cc}/u;

export const STORAGE_STRATEGIES: readonly StorageStrategy[] = ["date", "flat", "cas"];

export function isStorageStrategy(value?: string): value is StorageStrategy {
  return value === "cas" || value === "date" || value === "flat";
}

export function validateRepositoryName(value: string): RepositoryNameError | null {
  if (value.length === 0) return "required";
  if (new TextEncoder().encode(value).length > MAX_REPOSITORY_NAME_BYTES) return "tooManyBytes";
  if (Array.from(value).length > MAX_REPOSITORY_NAME_CHARACTERS) return "tooManyCharacters";
  if (value.startsWith(" ") || value.endsWith(" ")) return "leadingOrTrailingSpace";
  if (CONTROL_CHARACTER.test(value)) return "controlCharacter";
  return null;
}

export function validateRepositoryDirectoryName(value: string): RepositoryDirectoryNameError | null {
  const displayNameError = validateRepositoryName(value);
  if (displayNameError) return displayNameError;
  for (const character of value) {
    if (!ALLOWED_REPOSITORY_NAME_CHARACTER.test(character)) return "unsupportedCharacter";
  }
  return null;
}

export function repositoryNameErrorMessage(error: RepositoryNameError): string {
  switch (error) {
    case "required":
      return t("manage.repositories.createNameRequired");
    case "leadingOrTrailingSpace":
      return t("manage.repositories.createNameEdgeSpace");
    case "tooManyCharacters":
      return t("manage.repositories.createNameTooManyCharacters");
    case "tooManyBytes":
      return t("manage.repositories.createNameTooManyBytes");
    case "controlCharacter":
      return t("manage.repositories.createNameControlCharacter");
  }
}

export function strategyLabel(strategy: StorageStrategy): string {
  switch (strategy) {
    case "date":
      return t("manage.repositories.storageStrategy.dateLabel");
    case "flat":
      return t("manage.repositories.storageStrategy.flatLabel");
    case "cas":
      return t("manage.repositories.storageStrategy.casLabel");
  }
}

export function strategyDescription(strategy: StorageStrategy): string {
  switch (strategy) {
    case "date":
      return t("manage.repositories.storageStrategy.dateDescription");
    case "flat":
      return t("manage.repositories.storageStrategy.flatDescription");
    case "cas":
      return t("manage.repositories.storageStrategy.casDescription");
  }
}

const RISK_LABELS: Record<string, () => string> = {
  removable_storage: () => t("manage.repositories.risks.removableStorage"),
  non_default_location: () => t("manage.repositories.risks.nonDefaultLocation"),
  cloud_sync_directory: () => t("manage.repositories.risks.cloudSyncDirectory"),
  network_filesystem: () => t("manage.repositories.risks.networkFilesystem"),
  mount_fingerprint_changed: () => t("manage.repositories.risks.mountChanged"),
};

/** Localized label for one risk code; an unknown code is shown as its identifier. */
export function storageRiskLabel(code: string): string {
  return Object.hasOwn(RISK_LABELS, code) ? RISK_LABELS[code]() : code;
}
