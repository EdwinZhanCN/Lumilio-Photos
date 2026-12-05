import type { ReactNode } from "react";
import { Fingerprint } from "lucide-react";
import { Button, Field } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { OneTimeCodeInput } from "./OneTimeCodeInput.tsx";

type PasskeySetupProps = {
  code: string;
  onCodeChange: (value: string) => void;
  onCreate: () => void;
  busy?: boolean;
  error?: ReactNode;
  actionLabel: string;
  size?: "md" | "lg";
  secondary?: { label: string; onClick: () => void; disabled?: boolean };
};

/** A passkey needs a fresh authenticator code first; then one button starts the ceremony. */
export function PasskeySetup({
  code,
  onCodeChange,
  onCreate,
  busy,
  error,
  actionLabel,
  size = "md",
  secondary,
}: PasskeySetupProps) {
  const { t } = useI18n();
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        if (code.length >= 6) onCreate();
      }}
    >
      <p className="text-body text-fg-muted">
        {t("auth.register.passkeyDescription", {
          defaultValue:
            "No password to remember. Your passkey stays on this device and can’t be phished.",
        })}
      </p>
      <Field
        label={t("auth.register.passkeySecurityCode", {
          defaultValue: "Current authenticator code",
        })}
        hint={t("auth.register.passkeySecurityCodeHint", {
          defaultValue: "Enter a fresh code from your authenticator before adding this passkey.",
        })}
        error={error}
        required
      >
        <OneTimeCodeInput size={size} value={code} onValueChange={onCodeChange} />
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
          leadingIcon={<Fingerprint />}
          fullWidth={!secondary}
          className={secondary ? "ml-auto" : undefined}
        >
          {actionLabel}
        </Button>
      </div>
    </form>
  );
}
