import { Check } from "lucide-react";
import { useMemo } from "react";
import { Badge, Dialog } from "@lumilio/ui";
import { Group, Row } from "@/components/ledger";
import { useI18n } from "@/lib/i18n.tsx";
import { PERMISSION_KEYS, getPermissionDescription, getPermissionLabel } from "./permissions";

interface PermissionsDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  permissions: string[];
  role: string;
}

/** What this account's role allows, one row per permission. */
export function PermissionsDialog({
  open,
  onOpenChange,
  permissions,
  role,
}: PermissionsDialogProps) {
  const { t } = useI18n();
  const granted = useMemo(() => new Set(permissions), [permissions]);
  const extra = useMemo(
    () => permissions.filter((key) => !(PERMISSION_KEYS as readonly string[]).includes(key)),
    [permissions],
  );

  const stateFor = (isGranted: boolean) =>
    isGranted ? (
      <Badge variant="plain" icon={<Check />}>
        {t("settings.account.permissions.granted", "Granted")}
      </Badge>
    ) : (
      <span className="text-caption text-fg-faint">
        {t("settings.account.permissions.notGranted", "Not granted")}
      </span>
    );

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t("settings.account.permissionsTitle", "Account Permissions")}
      description={t("settings.account.permissionsRole", {
        defaultValue: "Permissions assigned to your account by the {{role}} role.",
        role,
      })}
      cancelLabel={t("common.close", "Close")}
    >
      <Group>
        {PERMISSION_KEYS.map((key) => (
          <Row
            key={key}
            name={getPermissionLabel(key, t)}
            description={getPermissionDescription(key, t)}
            state={stateFor(granted.has(key))}
          />
        ))}
        {extra.map((key) => (
          <Row
            key={key}
            name={getPermissionLabel(key, t)}
            description={t("settings.account.permissions.customPermission", "Custom permission")}
            state={stateFor(true)}
          />
        ))}
      </Group>
    </Dialog>
  );
}
