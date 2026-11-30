import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { Dialog } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";

interface PasswordDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

/** Leads into the sign-in screens' password change, which signs the person out afterwards. */
export function PasswordDialog({ open, onOpenChange }: PasswordDialogProps) {
  const { t } = useI18n();
  const navigate = useNavigate();
  const [leaving, setLeaving] = useState(false);

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      size="sm"
      title={t("settings.account.passwordTitle", "Password")}
      description={t(
        "settings.account.passwordDescription",
        "Change your account password. You will be signed out afterwards.",
      )}
      primaryAction={{
        label: t("settings.account.passwordContinue", "Change password"),
        pending: leaving,
        onClick: () => {
          setLeaving(true);
          void navigate("/change-password", {
            state: { from: { pathname: "/settings/account" } },
          });
        },
      }}
    />
  );
}
