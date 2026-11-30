import { useState, type ReactNode } from "react";
import { Button, Field } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { AuthQr } from "./AuthQr.tsx";
import { CopyButton } from "./CopyButton.tsx";
import { OneTimeCodeInput } from "./OneTimeCodeInput.tsx";

type TotpSetupProps = {
  otpauthUri: string;
  secret: string;
  code: string;
  onCodeChange: (value: string) => void;
  onVerify: () => void;
  busy?: boolean;
  /** The failure in words, shown on the code field. */
  error?: ReactNode;
  verifyLabel?: string;
  /** First-run screens use 40 px controls and a quiet way out. */
  size?: "md" | "lg";
  secondary?: { label: string; onClick: () => void; disabled?: boolean };
};

/** Scan the QR code (or type the key), then confirm with one code. */
export function TotpSetup({
  otpauthUri,
  secret,
  code,
  onCodeChange,
  onVerify,
  busy,
  error,
  verifyLabel,
  size = "md",
  secondary,
}: TotpSetupProps) {
  const { t } = useI18n();
  const [reveal, setReveal] = useState(false);
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        if (code.length >= 6) onVerify();
      }}
    >
      <p className="text-body text-fg-muted">
        {t("auth.bootstrap.totp.setup.openAppSub", {
          defaultValue: "Google Authenticator, 1Password, Authy, or similar.",
        })}
      </p>
      <div className="flex flex-col items-start gap-2">
        <AuthQr value={otpauthUri} />
        <Button type="button" variant="link" size="sm" onClick={() => setReveal((r) => !r)}>
          {reveal
            ? t("auth.bootstrap.totp.setup.hideKey", { defaultValue: "Hide setup key" })
            : t("auth.bootstrap.totp.setup.showKey", {
                defaultValue: "Can’t scan? Enter key manually",
              })}
        </Button>
        {reveal ? (
          <div className="flex items-center gap-1">
            <code className="font-mono text-mono text-fg">{secret}</code>
            <CopyButton text={secret.replace(/ /g, "")} />
          </div>
        ) : null}
      </div>
      <Field
        label={t("auth.bootstrap.totp.setup.enterCode", { defaultValue: "Enter the 6-digit code" })}
        error={error}
      >
        <OneTimeCodeInput
          size={size}
          value={code}
          onValueChange={onCodeChange}
          invalid={Boolean(error)}
        />
      </Field>
      <div className="flex items-center gap-2">
        {secondary ? (
          <Button
            type="button"
            variant="ghost"
            size={size}
            disabled={secondary.disabled}
            onClick={secondary.onClick}
          >
            {secondary.label}
          </Button>
        ) : null}
        <Button
          type="submit"
          variant="ink"
          size={size}
          pending={busy}
          disabled={code.length < 6}
          fullWidth={!secondary}
          className={secondary ? "ml-auto" : undefined}
        >
          {verifyLabel ??
            t("auth.bootstrap.totp.setup.verifyButton", { defaultValue: "Verify & enable" })}
        </Button>
      </div>
    </form>
  );
}
