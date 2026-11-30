import { useState } from "react";
import { Download } from "lucide-react";
import { Alert, Button, Checkbox } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { CopyButton } from "./CopyButton.tsx";

type RecoveryCodesProps = {
  codes: string[];
  confirmLabel: string;
  checkboxLabel?: string;
  onConfirm: () => void;
  busy?: boolean;
  size?: "md" | "lg";
};

/** The codes, a warning in an Alert, and one confirmation before moving on. */
export function RecoveryCodes({
  codes,
  confirmLabel,
  checkboxLabel,
  onConfirm,
  busy,
  size = "md",
}: RecoveryCodesProps) {
  const { t } = useI18n();
  const [saved, setSaved] = useState(false);
  const download = () => {
    try {
      const blob = new Blob(
        [
          `Lumilio Photos recovery codes\nGenerated ${new Date().toLocaleString()}\n\n${codes.join("\n")}\n`,
        ],
        { type: "text/plain" },
      );
      const a = document.createElement("a");
      a.href = URL.createObjectURL(blob);
      a.download = "lumilio-recovery-codes.txt";
      a.click();
      URL.revokeObjectURL(a.href);
    } catch {
      /* Blob or object URLs unavailable: the codes stay on screen and can be copied. */
    }
  };
  return (
    <div className="flex flex-col gap-4">
      <Alert tone="warning">
        {t("auth.bootstrap.recovery.warning", {
          defaultValue:
            "Each code works once. Store them somewhere safe. They’re the only way back in if you lose your passkey and authenticator.",
        })}
      </Alert>
      <ol className="grid grid-cols-2 gap-x-4 gap-y-2 rounded-lg border border-border bg-bg-sunken p-4 font-mono text-mono tabular-nums text-fg">
        {codes.map((code) => (
          <li key={code}>{code}</li>
        ))}
      </ol>
      <div className="flex gap-2">
        <Button
          variant="outline"
          fullWidth
          leadingIcon={<Download />}
          className="flex-1"
          onClick={download}
        >
          {t("auth.bootstrap.recovery.download", { defaultValue: "Download" })}
        </Button>
        <div className="flex-1">
          <CopyButton
            text={codes.join("\n")}
            label={t("auth.bootstrap.recovery.copyAll", { defaultValue: "Copy all" })}
            fullWidth
          />
        </div>
      </div>
      <Checkbox
        checked={saved}
        onCheckedChange={setSaved}
        label={
          checkboxLabel ??
          t("auth.bootstrap.recovery.savedConfirm", {
            defaultValue: "I’ve saved my recovery codes somewhere safe",
          })
        }
      />
      <Button
        variant="ink"
        size={size}
        fullWidth
        pending={busy}
        disabled={!saved}
        onClick={onConfirm}
      >
        {confirmLabel}
      </Button>
    </div>
  );
}
