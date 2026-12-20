// web/'s Account Permissions dialog and permissions.ts: what this account's
// role allows, one Group row per stock permission (Granted or Not granted),
// then any custom permission the Server reports.
import { Text } from "nsh";
import { t } from "nsh/i18n";
import { Badge, Button } from "lumilio-ui";
import { Dialog } from "lumilio-ui/overlays";
import { Group, Row } from "../../../components/ledger";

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

/** `role` is the role's localized name (web/ interpolates the raw enum, "admin"). */
export function PermissionsDialog(props: { permissions: string[]; role: string; onClose: () => void }) {
  const granted = () => new Set(props.permissions);
  const custom = () => props.permissions.filter((key) => !(PERMISSION_KEYS as readonly string[]).includes(key));
  const state = (isGranted: boolean) =>
    isGranted ? (
      <Badge variant="plain" icon="lucide/check">
        {t("settings.account.permissions.granted")}
      </Badge>
    ) : (
      <Text class="text-xs text-fg-faint">{t("settings.account.permissions.notGranted")}</Text>
    );
  return (
    <Dialog
      open
      onClose={props.onClose}
      closeLabel={t("common.close")}
      title={t("settings.account.permissionsTitle")}
      description={t("settings.account.permissionsRole", { role: props.role })}
      footer={<Button label={t("common.close")} onPress={props.onClose} />}
    >
      <Group label={t("settings.account.permissionsTitle")}>
        <Each of={[...PERMISSION_KEYS]} key={(key) => key}>
          {(key) => <Row name={LABELS[key()]()[0]} description={LABELS[key()]()[1]} state={state(granted().has(key()))} />}
        </Each>
        <Each of={custom()} key={(key) => key}>
          {(key) => <Row name={titleCase(key())} description={t("settings.account.permissions.customPermission")} state={state(true)} />}
        </Each>
      </Group>
    </Dialog>
  );
}
