import type { TFunction } from "i18next";

/** The permissions a stock account can carry, in the order they are listed. */
export const PERMISSION_KEYS = [
  "manage_users",
  "manage_settings",
  "view_all_assets",
  "manage_all_assets",
  "view_own_assets",
  "manage_own_assets",
  "manage_own_profile",
] as const;

export function getPermissionLabel(key: string, t: TFunction): string {
  const labels: Record<string, string> = {
    manage_users: t("settings.account.permissions.manage_users.label", "Manage Users"),
    manage_settings: t("settings.account.permissions.manage_settings.label", "Manage Settings"),
    view_all_assets: t("settings.account.permissions.view_all_assets.label", "View All Assets"),
    manage_all_assets: t(
      "settings.account.permissions.manage_all_assets.label",
      "Manage All Assets",
    ),
    view_own_assets: t("settings.account.permissions.view_own_assets.label", "View Own Assets"),
    manage_own_assets: t(
      "settings.account.permissions.manage_own_assets.label",
      "Manage Own Assets",
    ),
    manage_own_profile: t(
      "settings.account.permissions.manage_own_profile.label",
      "Manage Own Profile",
    ),
  };
  return labels[key] ?? key.replace(/_/g, " ").replace(/\b\w/g, (c: string) => c.toUpperCase());
}

export function getPermissionDescription(key: string, t: TFunction): string {
  const descriptions: Record<string, string> = {
    manage_users: t(
      "settings.account.permissions.manage_users.description",
      "Create, edit, and deactivate user accounts.",
    ),
    manage_settings: t(
      "settings.account.permissions.manage_settings.description",
      "Modify global application settings.",
    ),
    view_all_assets: t(
      "settings.account.permissions.view_all_assets.description",
      "Browse all photos and media across Repositories.",
    ),
    manage_all_assets: t(
      "settings.account.permissions.manage_all_assets.description",
      "Edit, delete, and modify metadata for any asset.",
    ),
    view_own_assets: t(
      "settings.account.permissions.view_own_assets.description",
      "Browse your own uploaded photos and media.",
    ),
    manage_own_assets: t(
      "settings.account.permissions.manage_own_assets.description",
      "Edit, delete, and modify metadata on your own assets.",
    ),
    manage_own_profile: t(
      "settings.account.permissions.manage_own_profile.description",
      "Update your display name, avatar, and security settings.",
    ),
  };
  return descriptions[key] ?? "";
}
