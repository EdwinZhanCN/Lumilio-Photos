// Copied from web/src/features/repositories/flows/storage-panel/activityCopy.ts
// (contract 1), on nsh/i18n (the defaults live in the locale files).
import { t } from "nsh/i18n";

/**
 * One sentence per lifecycle action code the Server records. History never
 * shows a code or an actor identifier: a code the Web does not know reads as a
 * generic sentence. The Server does not name the actor or the object in an
 * event, so a name is added only when the target is still registered and the
 * caller resolved it from the storage view; otherwise the sentence is written
 * without it. Each entry calls `t` with a literal key so the extractor keeps it.
 */
export function activitySentence(action: string, name: string | null): string {
  switch (action) {
    case "create_repository":
      return name
        ? t("storagePanel.activity.createRepository", { name })
        : t("storagePanel.activity.createRepositoryPlain");
    case "create_storage_location":
      return name
        ? t("storagePanel.activity.createStorageLocation", {
            name,
          })
        : t("storagePanel.activity.createStorageLocationPlain");
    case "authorize_storage_location":
      return name
        ? t("storagePanel.activity.authorizeStorageLocation", { name })
        : t("storagePanel.activity.authorizeStorageLocationPlain");
    case "open_repository":
      return name
        ? t("storagePanel.activity.openRepository", {
            name,
          })
        : t("storagePanel.activity.openRepositoryPlain");
    case "register_repository_copy":
      return name
        ? t("storagePanel.activity.registerRepositoryCopy", { name })
        : t("storagePanel.activity.registerRepositoryCopyPlain");
    case "update_repository_location":
      return name
        ? t("storagePanel.activity.updateRepositoryLocation", { name })
        : t("storagePanel.activity.updateRepositoryLocationPlain");
    case "switch_default_storage_location":
      return name
        ? t("storagePanel.activity.switchDefaultStorageLocation", { name })
        : t("storagePanel.activity.switchDefaultStorageLocationPlain");
    case "reconnect_storage_location":
    case "locate_storage_location":
      return name
        ? t("storagePanel.activity.reconnectStorageLocation", { name })
        : t("storagePanel.activity.reconnectStorageLocationPlain");
    case "reconnect_repository":
    case "locate_repository":
      return name
        ? t("storagePanel.activity.reconnectRepository", {
            name,
          })
        : t("storagePanel.activity.reconnectRepositoryPlain");
    case "rename_repository":
      return name
        ? t("storagePanel.activity.renameRepository", { name })
        : t("storagePanel.activity.renameRepositoryPlain");
    case "detach_repository":
    case "remove_repository":
      return name
        ? t("storagePanel.activity.removeRepository", { name })
        : t("storagePanel.activity.removeRepositoryPlain");
    case "remove_storage_location":
      return name
        ? t("storagePanel.activity.removeStorageLocation", { name })
        : t("storagePanel.activity.removeStorageLocationPlain");
    case "adopt_primary_repository":
      return name
        ? t("storagePanel.activity.adoptPrimaryRepository", { name })
        : t("storagePanel.activity.adoptPrimaryRepositoryPlain");
    case "trash_assets":
      return t("storagePanel.activity.trashAssets");
    case "restore_assets":
      return t("storagePanel.activity.restoreAssets");
    case "remove_missing":
      return t("storagePanel.activity.removeMissing");
    case "empty_trash":
      return t("storagePanel.activity.emptyTrash");
    case "trash_hold_released":
      return t("storagePanel.activity.trashHoldReleased");
    case "studio_reassociated":
      return t("storagePanel.activity.studioReassociated");
    case "recovery_item_deleted":
      return t("storagePanel.activity.recoveryItemDeleted");
    default:
      return t("storagePanel.activity.unknown");
  }
}
