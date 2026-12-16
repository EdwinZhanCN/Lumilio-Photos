// web/'s Account Permissions dialog and permissions.ts: what this account's
// role allows, one row per stock permission (Granted or Not granted), then any
// custom permission the Server reports.
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Badge, Button } from "lumilio-ui";
import { Dialog } from "lumilio-ui/overlays";

export const PERMISSION_KEYS = ["manage_users", "manage_settings", "view_all_assets", "manage_all_assets", "view_own_assets", "manage_own_assets", "manage_own_profile"] as const;
type Stock = (typeof PERMISSION_KEYS)[number];

const LABELS: Record<Stock, () => [string, string]> = {
  manage_users: () => [t("settings.account.permissions.manage_users.label"), t("settings.account.permissions.manage_users.description")],
  manage_settings: () => [t("settings.account.permissions.manage_settings.label"), t("settings.account.permissions.manage_settings.description")],
  view_all_assets: () => [t("settings.account.permissions.view_all_assets.label"), t("settings.account.permissions.view_all_assets.description")],
  manage_all_assets: () => [t("settings.account.permissions.manage_all_assets.label"), t("settings.account.permissions.manage_all_assets.description")],
  view_own_assets: () => [t("settings.account.permissions.view_own_assets.label"), t("settings.account.permissions.view_own_assets.description")],
  manage_own_assets: () => [t("settings.account.permissions.manage_own_assets.label"), t("settings.account.permissions.manage_own_assets.description")],
  manage_own_profile: () => [t("settings.account.permissions.manage_own_profile.label"), t("settings.account.permissions.manage_own_profile.description")],
};
const titleCase = (key: string) => key.replace(/_/g, " ").replace(/\b\w/g, (c) => c.toUpperCase());

export function PermissionsDialog(props: { permissions: string[]; role: string; onClose: () => void }) {
  const granted = new Set(props.permissions);
  const custom = props.permissions.filter((key) => !(PERMISSION_KEYS as readonly string[]).includes(key));
  const row = (name: string, description: string, state: boolean) => (
    <View web={{ element: "li" }} class="flex-row items-center gap-3 border-t border-border py-2">
      <View class="min-w-0 flex-1">
        <Text class="text-sm font-medium text-fg">{name}</Text>
        {description ? <Text class="text-xs text-fg-muted">{description}</Text> : null}
      </View>
      {state ? <Badge>{t("settings.account.permissions.granted")}</Badge> : <Text class="text-xs text-fg-muted">{t("settings.account.permissions.notGranted")}</Text>}
    </View>
  );
  return (
    <Dialog
      open
      onClose={props.onClose}
      title={t("settings.account.permissionsTitle")}
      description={t("settings.account.permissionsRole", { role: props.role })}
      footer={[<Button variant="ghost" label={t("common.close")} onPress={props.onClose} />]}
    >
      <View web={{ element: "ul" }} accessibilityLabel={t("settings.account.permissionsTitle")}>
        {PERMISSION_KEYS.map((key) => {
          const [name, description] = LABELS[key]();
          return row(name, description, granted.has(key));
        })}
        {custom.map((key) => row(titleCase(key), t("settings.account.permissions.customPermission"), true))}
      </View>
    </Dialog>
  );
}
