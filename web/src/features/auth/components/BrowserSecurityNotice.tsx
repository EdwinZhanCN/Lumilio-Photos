import { Alert } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { useBrowserCapabilities } from "../api/useBrowserCapabilities.ts";

export function BrowserSecurityNotice({ className }: { className?: string }) {
  const { t } = useI18n();
  const capabilities = useBrowserCapabilities();

  if (!capabilities.data?.insecure_transport) {
    return null;
  }

  return (
    <Alert
      tone="warning"
      className={className}
      title={t("auth.browserSecurity.insecureTitle", {
        defaultValue: "This network connection is not encrypted.",
      })}
    >
      {t("auth.browserSecurity.insecureBody", {
        defaultValue:
          "Passwords, authenticator codes, session cookies, and media can be read on this network. Passkeys work on localhost or over HTTPS; remote HTTP devices must use password and TOTP.",
      })}
    </Alert>
  );
}
