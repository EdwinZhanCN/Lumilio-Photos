import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { Dialog } from "@lumilio/ui";
import { DefinitionList } from "@/components/ledger";
import { useI18n } from "@/lib/i18n.tsx";
import { useMFAStatus } from "@/features/auth";

interface AuthenticatorDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

/** The authenticator app (TOTP) state, and the way into enabling or disabling it. */
export function AuthenticatorDialog({ open, onOpenChange }: AuthenticatorDialogProps) {
  const { t } = useI18n();
  const navigate = useNavigate();
  const status = useMFAStatus().data;
  const enabled = Boolean(status?.totp_enabled);
  const [leaving, setLeaving] = useState(false);

  const go = () => {
    setLeaving(true);
    void navigate(`/mfa${enabled ? "?action=disable" : "?mfa=setup"}`, {
      state: { from: { pathname: "/settings/account" } },
    });
  };

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      size="sm"
      title={t("settings.account.mfa.authenticatorAppTitle", "Authenticator App")}
      description={
        enabled
          ? t(
              "settings.account.mfa.enabledDescription",
              "A code from your authenticator app is asked for at every sign-in.",
            )
          : t(
              "settings.account.mfa.notConfigured",
              "Not configured yet. Secure your account with TOTP.",
            )
      }
      primaryAction={{
        label: enabled
          ? t("settings.account.mfa.disableButton", "Disable TOTP")
          : t("settings.account.mfa.enableButton", "Enable TOTP"),
        variant: enabled ? "danger" : "ink",
        pending: leaving,
        disabled: !status,
        onClick: go,
      }}
    >
      {enabled ? (
        <DefinitionList
          labelWidth={160}
          items={[
            {
              label: t("settings.account.mfa.recoveryCodesTitle", "Recovery codes"),
              value: t("settings.account.mfa.remainingCodes", {
                defaultValue: "{{count}} recovery codes remaining",
                count: status?.recovery_codes_remaining ?? 0,
              }),
            },
          ]}
        />
      ) : null}
    </Dialog>
  );
}
