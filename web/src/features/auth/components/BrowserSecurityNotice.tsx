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
          "Anyone on this network can read passwords, codes, session cookies and media. Passkeys need localhost or HTTPS; over HTTP, use a password and TOTP.",
      })}
    </Alert>
  );
}
