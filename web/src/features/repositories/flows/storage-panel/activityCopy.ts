import type { TFunction } from "i18next";

/**
 * One sentence per lifecycle action code the Server records. History never
 * shows a code or an actor identifier: a code the Web does not know reads as a
 * generic sentence. The Server does not name the actor or the object in an
 * event, so a name is added only when the target is still registered and the
 * caller resolved it from the storage view; otherwise the sentence is written
 * without it. Each entry calls `t` with a literal key so the extractor keeps it.
 */
export function activitySentence(t: TFunction, action: string, name: string | null): string {
  switch (action) {
    case "create_repository":
      return name
        ? t("storagePanel.activity.createRepository", "Created the Repository {{name}}.", { name })
        : t("storagePanel.activity.createRepositoryPlain", "Created a Repository.");
    case "create_storage_location":
      return name
        ? t("storagePanel.activity.createStorageLocation", "Added the Storage Location {{name}}.", {
            name,
          })
        : t("storagePanel.activity.createStorageLocationPlain", "Added a Storage Location.");
    case "authorize_storage_location":
      return name
        ? t(
            "storagePanel.activity.authorizeStorageLocation",
            "Authorized the Storage Location {{name}}.",
            { name },
          )
        : t(
            "storagePanel.activity.authorizeStorageLocationPlain",
            "Authorized a Storage Location.",
          );
    case "open_repository":
      return name
        ? t("storagePanel.activity.openRepository", "Opened the existing Repository {{name}}.", {
            name,
          })
        : t("storagePanel.activity.openRepositoryPlain", "Opened an existing Repository.");
    case "register_repository_copy":
      return name
        ? t(
            "storagePanel.activity.registerRepositoryCopy",
            "Added {{name}} as a separate Repository.",
            { name },
          )
        : t(
            "storagePanel.activity.registerRepositoryCopyPlain",
            "Added a folder as a separate Repository.",
          );
    case "update_repository_location":
      return name
        ? t(
            "storagePanel.activity.updateRepositoryLocation",
            "Updated the folder of the Repository {{name}}.",
            { name },
          )
        : t(
            "storagePanel.activity.updateRepositoryLocationPlain",
            "Updated the folder of a Repository.",
          );
    case "switch_default_storage_location":
      return name
        ? t(
            "storagePanel.activity.switchDefaultStorageLocation",
            "Changed the Default Storage Location to {{name}}.",
            { name },
          )
        : t(
            "storagePanel.activity.switchDefaultStorageLocationPlain",
            "Changed the Default Storage Location.",
          );
    case "reconnect_storage_location":
    case "locate_storage_location":
      return name
        ? t(
            "storagePanel.activity.reconnectStorageLocation",
            "Reconnected the Storage Location {{name}}.",
            { name },
          )
        : t(
            "storagePanel.activity.reconnectStorageLocationPlain",
            "Reconnected a Storage Location.",
          );
    case "reconnect_repository":
    case "locate_repository":
      return name
        ? t("storagePanel.activity.reconnectRepository", "Reconnected the Repository {{name}}.", {
            name,
          })
        : t("storagePanel.activity.reconnectRepositoryPlain", "Reconnected a Repository.");
    case "rename_repository":
      return name
        ? t("storagePanel.activity.renameRepository", "Renamed a Repository to {{name}}.", { name })
        : t("storagePanel.activity.renameRepositoryPlain", "Renamed a Repository.");
    case "detach_repository":
    case "remove_repository":
      return name
        ? t(
            "storagePanel.activity.removeRepository",
            "Removed the Repository {{name}} from Lumilio.",
            { name },
          )
        : t("storagePanel.activity.removeRepositoryPlain", "Removed a Repository from Lumilio.");
    case "remove_storage_location":
      return name
        ? t(
            "storagePanel.activity.removeStorageLocation",
            "Removed the Storage Location {{name}}.",
            { name },
          )
        : t("storagePanel.activity.removeStorageLocationPlain", "Removed a Storage Location.");
    case "adopt_primary_repository":
      return name
        ? t(
            "storagePanel.activity.adoptPrimaryRepository",
            "Adopted the Primary Repository {{name}}.",
            { name },
          )
        : t("storagePanel.activity.adoptPrimaryRepositoryPlain", "Adopted the Primary Repository.");
    case "trash_assets":
      return t("storagePanel.activity.trashAssets", "Moved assets to Trash.");
    case "restore_assets":
      return t("storagePanel.activity.restoreAssets", "Restored assets from Trash.");
    case "remove_missing":
      return t("storagePanel.activity.removeMissing", "Removed missing assets.");
    case "empty_trash":
      return t("storagePanel.activity.emptyTrash", "Deleted trashed files permanently.");
    case "trash_hold_released":
      return t("storagePanel.activity.trashHoldReleased", "Released held files in Trash.");
    case "studio_reassociated":
      return t(
        "storagePanel.activity.studioReassociated",
        "Reattached a Studio edit to its asset.",
      );
    case "recovery_item_deleted":
      return t(
        "storagePanel.activity.recoveryItemDeleted",
        "Deleted a preserved file from a recovery inventory.",
      );
    default:
      return t("storagePanel.activity.unknown", "A storage change was recorded.");
  }
}
