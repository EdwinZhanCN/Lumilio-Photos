import { useState } from "react";
import { Check, Copy } from "lucide-react";
import { Button } from "@lumilio/ui";
import { copyText } from "@/lib/clipboard";
import { useI18n } from "@/lib/i18n.tsx";

export function CopyButton({
  text,
  label,
  fullWidth = false,
}: {
  text: string;
  label?: string;
  fullWidth?: boolean;
}) {
  const { t } = useI18n();
  const resolvedLabel = label ?? t("common.copy", { defaultValue: "Copy" });
  const [done, setDone] = useState(false);
  const [failed, setFailed] = useState(false);
  const copy = async () => {
    try {
      await copyText(text);
      setDone(true);
      setFailed(false);
    } catch {
      setDone(false);
      setFailed(true);
    }
    window.setTimeout(() => {
      setDone(false);
      setFailed(false);
    }, 1600);
  };
  const statusLabel = failed
    ? t("common.copyFailed", { defaultValue: "Copy failed." })
    : done
      ? t("common.copied", { defaultValue: "Copied" })
      : resolvedLabel;
  return (
    <Button
      variant={fullWidth ? "outline" : "ghost"}
      size={fullWidth ? "md" : "sm"}
      fullWidth={fullWidth}
      aria-live="polite"
      leadingIcon={done ? <Check /> : <Copy />}
      onClick={() => void copy()}
    >
      {statusLabel}
    </Button>
  );
}
