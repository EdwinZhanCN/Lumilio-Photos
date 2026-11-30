import { useState } from "react";
import { LedgerPage, PageHeader } from "@/components/page";
import { useAuth } from "@/features/auth";
import { useI18n } from "@/lib/i18n.tsx";
import { AuthenticatorDialog } from "./AuthenticatorDialog";
import { PasskeysDialog } from "./PasskeysDialog";
import { PasswordDialog } from "./PasswordDialog";
import { PermissionsDialog } from "./PermissionsDialog";
import { ProfileSection } from "./ProfileSection";
import { SecuritySection, type SecurityDialogKind } from "./SecuritySection";

type OpenDialog = SecurityDialogKind | "permissions" | null;

/** Settings, Account: the profile, then the security rows that open dialogs. */
export default function AccountSection() {
  const { t } = useI18n();
  const { user } = useAuth();
  const [open, setOpen] = useState<OpenDialog>(null);
  const close = (next: boolean) => {
    if (!next) setOpen(null);
  };

  return (
    <LedgerPage header={<PageHeader title={t("settings.nav.account", "Account")} />}>
      {user ? (
        <>
          <ProfileSection onViewPermissions={() => setOpen("permissions")} />
          <SecuritySection onOpen={setOpen} />
          <PermissionsDialog
            open={open === "permissions"}
            onOpenChange={close}
            permissions={user.permissions ?? []}
            role={user.role ?? "user"}
          />
          <PasswordDialog open={open === "password"} onOpenChange={close} />
          <AuthenticatorDialog open={open === "authenticator"} onOpenChange={close} />
          <PasskeysDialog open={open === "passkeys"} onOpenChange={close} />
        </>
      ) : (
        <p className="text-body text-fg-muted">{t("common.loading", "Loading...")}</p>
      )}
    </LedgerPage>
  );
}
