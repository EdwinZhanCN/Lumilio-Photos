import { Check, TriangleAlert } from "lucide-react";
import { useMemo } from "react";
import { Badge, Button } from "@lumilio/ui";
import { Section } from "@/components/page";
import { Group, Row } from "@/components/ledger";
import { useI18n } from "@/lib/i18n.tsx";
import {
  getPasskeySupport,
  getPasskeySupportMessage,
  useMFAStatus,
  usePasskeys,
} from "@/features/auth";

export type SecurityDialogKind = "password" | "authenticator" | "passkeys";

interface SecuritySectionProps {
  onOpen: (dialog: SecurityDialogKind) => void;
}

/** Password, authenticator app, and passkeys: each row opens its own dialog. */
export function SecuritySection({ onOpen }: SecuritySectionProps) {
  const { t } = useI18n();
  const mfa = useMFAStatus();
  const passkeysQuery = usePasskeys();
  const support = useMemo(() => getPasskeySupport(), []);

  const mfaLoading = mfa.isLoading;
  const mfaFailed = mfa.isError;
  const totpEnabled = Boolean(mfa.data?.totp_enabled);
  const passkeys = passkeysQuery.passkeys;

  const failed = (
    <Badge tone="danger" variant="plain" icon={<TriangleAlert />}>
      {t("common.error", "Error")}
    </Badge>
  );
  const enabled = (
    <Badge variant="plain" icon={<Check />}>
      {t("settings.account.mfa.enabledBadge", "Enabled")}
    </Badge>
  );
  const quiet = (text: string) => <span className="text-caption text-fg-muted">{text}</span>;

  return (
    <Section
      label={t("settings.account.securityTitle", "Security")}
      description={t(
        "settings.account.securityDescription",
        "Manage your password, authentication methods, and sign-in factors.",
      )}
    >
      <Group>
        <Row
          name={t("settings.account.passwordTitle", "Password")}
          description={t(
            "settings.account.passwordDescription",
            "Change your account password. You will be signed out afterwards.",
          )}
          state={<span aria-hidden />}
          action={
            <Button size="sm" onClick={() => onOpen("password")}>
              {t("settings.account.change", "Change")}
            </Button>
          }
        />
        <Row
          name={t("settings.account.mfa.authenticatorAppTitle", "Authenticator App")}
          description={
            mfaLoading
              ? t("common.loading", "Loading...")
              : mfaFailed
                ? t(
                    "settings.account.mfa.statusLoadError",
                    "MFA status is temporarily unavailable.",
                  )
                : totpEnabled
                  ? t("settings.account.mfa.remainingCodes", {
                      defaultValue: "{{count}} recovery codes remaining",
                      count: mfa.data?.recovery_codes_remaining ?? 0,
                    })
                  : t(
                      "settings.account.mfa.notConfigured",
                      "Not configured yet. Secure your account with TOTP.",
                    )
          }
          state={
            mfaFailed
              ? failed
              : mfaLoading
                ? undefined
                : totpEnabled
                  ? enabled
                  : quiet(t("settings.account.mfa.disabledBadge", "Disabled"))
          }
          action={
            <Button
              size="sm"
              disabled={mfaLoading || mfaFailed}
              onClick={() => onOpen("authenticator")}
            >
              {t("settings.account.manage", "Manage")}
            </Button>
          }
        />
        <Row
          name={t("settings.account.mfa.passkeyTitle", "Passkeys")}
          description={
            passkeysQuery.isLoading
              ? t("common.loading", "Loading...")
              : passkeysQuery.isError
                ? t(
                    "settings.account.mfa.passkeyLoadError",
                    "Passkeys are temporarily unavailable.",
                  )
                : support.supported
                  ? t(
                      "settings.account.mfa.passkeyDescription",
                      "Use your device's native passkey flow for sign-in.",
                    )
                  : getPasskeySupportMessage(t, support.reasonKey)
          }
          state={
            passkeysQuery.isError
              ? failed
              : passkeysQuery.isLoading
                ? undefined
                : passkeys.length > 0
                  ? enabled
                  : quiet(t("settings.account.mfa.notEnrolled", "Not enrolled"))
          }
          action={
            <Button
              size="sm"
              disabled={passkeysQuery.isLoading || passkeysQuery.isError}
              onClick={() => onOpen("passkeys")}
            >
              {t("settings.account.manage", "Manage")}
            </Button>
          }
        />
      </Group>
    </Section>
  );
}
